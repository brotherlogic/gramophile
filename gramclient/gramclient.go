// Package gramclient is the single source of truth for how Gramophile clients
// (the TUI and the gram CLI) locate and securely dial the public gRPC endpoint.
//
// All connections use verified TLS: there is no plaintext fallback, no
// InsecureSkipVerify and no localhost exemption.
package gramclient

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

const (
	// DefaultHost is the public Gramophile gRPC endpoint.
	DefaultHost = "gramophile-grpc.brotherlogic-backend.com:443"
	// EnvHost is the environment variable used to override DefaultHost.
	EnvHost = "GRAMOPHILE_HOST"

	defaultPort = "443"
)

// rootCAs is the set of root CAs used to verify the server. It is nil in
// production, which means the system roots are used. Only tests set it.
var rootCAs *x509.CertPool

// Host returns the normalised dial target.
//   - surrounding whitespace is trimmed; an empty value yields DefaultHost
//   - a value containing "://" is rejected (no scheme guessing)
//   - a host without a port gets ":443" appended (IPv6 safe)
//   - otherwise the value is validated as host:port and returned as-is
func Host() (string, error) {
	v := strings.TrimSpace(os.Getenv(EnvHost))
	if v == "" {
		return DefaultHost, nil
	}

	if strings.Contains(v, "://") {
		return "", fmt.Errorf("invalid %s %q: URL schemes are not supported, use host or host:port (TLS is always used)", EnvHost, v)
	}

	// Bracketed IPv6 literal without a port, e.g. "[::1]".
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		inner := v[1 : len(v)-1]
		if ip := net.ParseIP(inner); ip != nil && strings.Contains(inner, ":") {
			return net.JoinHostPort(inner, defaultPort), nil
		}
		return "", fmt.Errorf("invalid %s %q: bad IPv6 address", EnvHost, v)
	}

	// Bare IPv6 literal, e.g. "::1".
	if ip := net.ParseIP(v); ip != nil && strings.Contains(v, ":") {
		return net.JoinHostPort(v, defaultPort), nil
	}

	// Host without a port.
	if !strings.Contains(v, ":") {
		return net.JoinHostPort(v, defaultPort), nil
	}

	host, port, err := net.SplitHostPort(v)
	if err != nil {
		return "", fmt.Errorf("invalid %s %q: %w", EnvHost, v, err)
	}
	if host == "" || port == "" {
		return "", fmt.Errorf("invalid %s %q: host and port must both be non-empty", EnvHost, v)
	}
	return v, nil
}

// transportCredentials returns verified-TLS credentials. With rootCAs unset
// the system roots are used.
func transportCredentials() credentials.TransportCredentials {
	return credentials.NewTLS(&tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    rootCAs,
	})
}

// NewClient returns a verified-TLS *grpc.ClientConn to Host(), along with the
// resolved host for use in error messages. The caller must Close() the
// connection.
func NewClient() (*grpc.ClientConn, string, error) {
	host, err := Host()
	if err != nil {
		return nil, "", err
	}
	conn, err := grpc.NewClient(host, grpc.WithTransportCredentials(transportCredentials()))
	if err != nil {
		return nil, host, fmt.Errorf("unable to create client for %s: %w", host, err)
	}
	return conn, host, nil
}

var tlsFailureMarkers = []string{
	"x509:",
	"tls:",
	"authentication handshake failed",
	"first record does not look like a TLS handshake",
}

// DescribeError wraps errors whose gRPC status is codes.Unavailable and whose
// message indicates a TLS/x509/handshake failure as
// "TLS handshake with <host> failed: <err>". All other errors are returned
// unchanged.
func DescribeError(host string, err error) error {
	if err == nil {
		return nil
	}
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.Unavailable {
		return err
	}
	msg := st.Message()
	for _, m := range tlsFailureMarkers {
		if strings.Contains(msg, m) {
			return fmt.Errorf("TLS handshake with %s failed: %w", host, err)
		}
	}
	return err
}
