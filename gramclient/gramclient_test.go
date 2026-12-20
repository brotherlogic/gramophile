package gramclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

var (
	testCert tls.Certificate
	testPool *x509.CertPool
)

func TestMain(m *testing.M) {
	var err error
	testCert, testPool, err = selfSigned()
	if err != nil {
		fmt.Fprintf(os.Stderr, "unable to generate test cert: %v\n", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func selfSigned() (tls.Certificate, *x509.CertPool, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return cert, pool, nil
}

func TestHost(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		set     bool
		want    string
		wantErr bool
	}{
		{name: "unset", want: DefaultHost},
		{name: "empty", env: "", set: true, want: DefaultHost},
		{name: "whitespace", env: "  \t ", set: true, want: DefaultHost},
		{name: "host without port", env: "example.com", set: true, want: "example.com:443"},
		{name: "host with port", env: "example.com:8443", set: true, want: "example.com:8443"},
		{name: "trims whitespace", env: "  example.com:8443 ", set: true, want: "example.com:8443"},
		{name: "ipv4 without port", env: "127.0.0.1", set: true, want: "127.0.0.1:443"},
		{name: "ipv6 bracketed without port", env: "[::1]", set: true, want: "[::1]:443"},
		{name: "ipv6 bare without port", env: "::1", set: true, want: "[::1]:443"},
		{name: "ipv6 with port", env: "[::1]:8443", set: true, want: "[::1]:8443"},
		{name: "http scheme", env: "http://x", set: true, wantErr: true},
		{name: "https scheme with port", env: "https://x:443", set: true, wantErr: true},
		{name: "dns scheme", env: "dns:///x", set: true, wantErr: true},
		{name: "malformed", env: "a:b:c", set: true, wantErr: true},
		{name: "empty port", env: "example.com:", set: true, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.set {
				t.Setenv(EnvHost, tc.env)
			} else {
				// Ensure it is unset for the duration of this test.
				t.Setenv(EnvHost, "")
				os.Unsetenv(EnvHost)
			}
			got, err := Host()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Host() = %q, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Host() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("Host() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHostSchemeErrorIsDescriptive(t *testing.T) {
	t.Setenv(EnvHost, "https://x:443")
	_, err := Host()
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "://") || !strings.Contains(err.Error(), EnvHost) {
		t.Errorf("error %q should mention %s and the offending scheme", err, EnvHost)
	}
}

// startServer starts an in-process gRPC server (health service) on a random
// localhost port, optionally with TLS, and returns its address.
func startServer(t *testing.T, useTLS bool) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	var opts []grpc.ServerOption
	if useTLS {
		opts = append(opts, grpc.Creds(credentials.NewTLS(&tls.Config{
			Certificates: []tls.Certificate{testCert},
			MinVersion:   tls.VersionTLS12,
		})))
	}
	srv := grpc.NewServer(opts...)
	healthpb.RegisterHealthServer(srv, health.NewServer())
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
	return lis.Addr().String()
}

func check(conn *grpc.ClientConn) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	return err
}

func TestNewClientRejectsBadHost(t *testing.T) {
	t.Setenv(EnvHost, "https://x:443")
	conn, host, err := NewClient()
	if err == nil {
		conn.Close()
		t.Fatalf("NewClient() succeeded with host %q, want error", host)
	}
}

func TestProductionCredsRejectSelfSignedServer(t *testing.T) {
	addr := startServer(t, true)
	t.Setenv(EnvHost, addr)

	// rootCAs is nil: system roots only, so the self-signed cert must be rejected.
	conn, host, err := NewClient()
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer conn.Close()
	if host != addr {
		t.Errorf("host = %q, want %q", host, addr)
	}

	err = check(conn)
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("RPC error = %v (code %v), want Unavailable", err, status.Code(err))
	}
	described := DescribeError(host, err)
	want := fmt.Sprintf("TLS handshake with %s failed", host)
	if !strings.Contains(described.Error(), want) {
		t.Errorf("DescribeError = %q, want it to contain %q", described, want)
	}
	if !errors.Is(described, err) {
		t.Errorf("DescribeError should wrap the original error")
	}
}

func TestTestRootCAsAllowsTLSServer(t *testing.T) {
	addr := startServer(t, true)
	t.Setenv(EnvHost, addr)

	old := rootCAs
	rootCAs = testPool
	t.Cleanup(func() { rootCAs = old })

	conn, _, err := NewClient()
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer conn.Close()
	if err := check(conn); err != nil {
		t.Fatalf("RPC over verified TLS failed: %v", err)
	}
}

func TestPlaintextServerFailsCleanly(t *testing.T) {
	addr := startServer(t, false)
	t.Setenv(EnvHost, addr)

	old := rootCAs
	rootCAs = testPool
	t.Cleanup(func() { rootCAs = old })

	conn, _, err := NewClient()
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer conn.Close()

	start := time.Now()
	err = check(conn)
	if err == nil {
		t.Fatal("RPC to plaintext server unexpectedly succeeded")
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("RPC took %v, expected a bounded failure", time.Since(start))
	}
	if c := status.Code(err); c != codes.Unavailable && c != codes.DeadlineExceeded {
		t.Errorf("code = %v, want Unavailable or DeadlineExceeded", c)
	}
}

func TestDescribeError(t *testing.T) {
	host := "example.com:443"
	tlsMsgs := []string{
		"x509: certificate signed by unknown authority",
		"tls: failed to verify certificate",
		"authentication handshake failed: boom",
		"first record does not look like a TLS handshake",
	}
	for _, m := range tlsMsgs {
		t.Run("wraps "+m, func(t *testing.T) {
			err := status.Error(codes.Unavailable, "connection error: desc = \"transport: "+m+"\"")
			got := DescribeError(host, err)
			if !strings.Contains(got.Error(), "TLS handshake with example.com:443 failed") {
				t.Errorf("got %q, want TLS handshake wrapper", got)
			}
			if !errors.Is(got, err) {
				t.Errorf("wrapped error should unwrap to original")
			}
		})
	}

	unchanged := []struct {
		name string
		err  error
	}{
		{"nil", nil},
		{"unavailable non-tls", status.Error(codes.Unavailable, "connection refused")},
		{"tls message wrong code", status.Error(codes.Internal, "x509: bad")},
		{"plain error", errors.New("x509: not a grpc status")},
	}
	for _, tc := range unchanged {
		t.Run(tc.name, func(t *testing.T) {
			if got := DescribeError(host, tc.err); got != tc.err {
				t.Errorf("DescribeError(%v) = %v, want unchanged", tc.err, got)
			}
		})
	}
}
