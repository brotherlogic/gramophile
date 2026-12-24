package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brotherlogic/discogs"
	pbd "github.com/brotherlogic/discogs/proto"
	"github.com/brotherlogic/gramophile/background"
	"github.com/brotherlogic/gramophile/db"
	"github.com/brotherlogic/gramophile/gramclient"
	"github.com/brotherlogic/gramophile/localcache"
	pb "github.com/brotherlogic/gramophile/proto"
	queuelogic "github.com/brotherlogic/gramophile/queuelogic"
	"github.com/brotherlogic/gramophile/server"
	pstore_client "github.com/brotherlogic/pstore/client"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/golang/protobuf/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/prototext"
)

const (
	coexistLiveToken     = "coexist-live-token"
	coexistSecondToken   = "coexist-second-token"
	coexistWaitlistToken = "coexist-waitlist-token"
	coexistOrgName       = "Living Room Kallax"
	coexistUserID        = int32(123)
)

type rpcCounter struct {
	mu     sync.Mutex
	counts map[string]int64
}

func newRPCCounter() *rpcCounter {
	return &rpcCounter{counts: make(map[string]int64)}
}

func (c *rpcCounter) inc(method string) {
	c.mu.Lock()
	c.counts[method]++
	c.mu.Unlock()
}

func (c *rpcCounter) get(method string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[method]
}

func (c *rpcCounter) reset(method string) {
	c.mu.Lock()
	c.counts[method] = 0
	c.mu.Unlock()
}

type coexistenceHarness struct {
	t         *testing.T
	ctx       context.Context
	gramBin   string
	homeDir   string
	addr      string
	caPemPath string
	certPool  *x509.CertPool
	d         db.Database
	s         *server.Server
	client    pb.GramophileEServiceClient
	counter   *rpcCounter
}

func generateCoexistSelfSignedCert(t *testing.T) (tls.Certificate, *x509.CertPool, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ecdsa key: %v", err)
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
		t.Fatalf("create certificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal ecdsa key: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("build key pair: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(certPEM) {
		t.Fatalf("append cert to pool failed")
	}
	return cert, pool, certPEM
}

func setupCoexistenceHarness(t *testing.T, gramBin string) *coexistenceHarness {
	t.Helper()
	ctx := context.Background()

	cert, certPool, certPEM := generateCoexistSelfSignedCert(t)
	caPemPath := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caPemPath, certPEM, 0600); err != nil {
		t.Fatalf("write ca.pem: %v", err)
	}

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{
		UserId: coexistUserID,
		Fields: []*pbd.Field{
			{Id: 10, Name: "Goal Folder"},
			{Id: 11, Name: "Width"},
		},
	}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	s := server.BuildServer(d, di, qc)
	counter := newRPCCounter()

	countInterceptor := func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		counter.inc(info.FullMethod)
		return handler(ctx, req)
	}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	grpcServer := grpc.NewServer(
		grpc.Creds(credentials.NewTLS(&tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		})),
		grpc.ChainUnaryInterceptor(countInterceptor, s.AuthCheck),
	)
	pb.RegisterGramophileEServiceServer(grpcServer, s)
	go func() {
		_ = grpcServer.Serve(lis)
	}()
	t.Cleanup(func() {
		grpcServer.Stop()
		_ = lis.Close()
	})

	addr := lis.Addr().String()
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv(gramclient.EnvHost, addr)

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    certPool,
	})))
	if err != nil {
		t.Fatalf("dial coexistence tls server: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
	})

	h := &coexistenceHarness{
		t:         t,
		ctx:       ctx,
		gramBin:   gramBin,
		homeDir:   homeDir,
		addr:      addr,
		caPemPath: caPemPath,
		certPool:  certPool,
		d:         d,
		s:         s,
		client:    pb.NewGramophileEServiceClient(conn),
		counter:   counter,
	}

	h.seedDefaultData()
	return h
}

func (h *coexistenceHarness) seedDefaultData() {
	h.t.Helper()
	user := &pb.StoredUser{
		User: &pbd.User{
			DiscogsUserId: coexistUserID,
			Username:      "coexistuser",
			UserToken:     "tok",
			UserSecret:    "sec",
		},
		Auth:  &pb.GramophileAuth{Token: coexistLiveToken},
		State: pb.StoredUser_USER_STATE_LIVE,
		Folders: []*pbd.Folder{
			{Id: 10, Name: "LP Shelf"},
		},
		Config: &pb.GramophileConfig{
			OrganisationConfig: &pb.OrganisationConfig{
				Organisations: []*pb.Organisation{
					{
						Name: coexistOrgName,
						Spaces: []*pb.Space{
							{Name: "Cube A", Units: 2, Width: 50},
						},
						Foldersets: []*pb.FolderSet{
							{Name: "LP Shelf", Folder: 10, Sort: pb.Sort_RELEASE_YEAR},
						},
					},
				},
			},
		},
	}
	if err := h.d.SaveUser(h.ctx, user); err != nil {
		h.t.Fatalf("seed live user: %v", err)
	}

	records := []*pb.Record{
		{
			Release: &pbd.Release{
				Id:          701,
				InstanceId:  7001,
				FolderId:    10,
				Title:       "Unknown Pleasures",
				ReleaseDate: 1979,
				Artists:     []*pbd.Artist{{Name: "Joy Division"}},
			},
		},
		{
			Release: &pbd.Release{
				Id:          702,
				InstanceId:  7002,
				FolderId:    10,
				Title:       "Closer",
				ReleaseDate: 1980,
				Artists:     []*pbd.Artist{{Name: "Joy Division"}},
			},
		},
		{
			Release: &pbd.Release{
				Id:          703,
				InstanceId:  7003,
				FolderId:    10,
				Title:       "Movement",
				ReleaseDate: 1981,
				Artists:     []*pbd.Artist{{Name: "New Order"}},
			},
		},
	}
	for _, rec := range records {
		if err := h.d.SaveRecord(h.ctx, coexistUserID, rec, &db.SaveOptions{}); err != nil {
			h.t.Fatalf("seed record %d: %v", rec.GetRelease().GetId(), err)
		}
	}

	h.rebuildOrgSnapshot()
}

func (h *coexistenceHarness) rebuildOrgSnapshot() {
	h.t.Helper()
	authCtx := metadata.AppendToOutgoingContext(h.ctx, "auth-token", coexistLiveToken)
	if _, err := h.client.GetOrg(authCtx, &pb.GetOrgRequest{OrgName: coexistOrgName}); err != nil {
		h.t.Fatalf("rebuild org snapshot via GetOrg: %v", err)
	}
}

func (h *coexistenceHarness) newTUIModel() Model {
	m := InitialModel(h.client, h.client, h.client)
	m.host = h.addr
	m.cacheManager = NewCacheManager("")
	return m
}

func (h *coexistenceHarness) runGram(extraEnv map[string]string, args ...string) (string, string, int) {
	ctx, cancel := context.WithTimeout(h.ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, h.gramBin, args...)
	env := make([]string, 0, len(os.Environ())+4+len(extraEnv))
	skip := map[string]bool{
		"HOME":            true,
		gramclient.EnvHost: true,
		"SSL_CERT_FILE":   true,
		"SSL_CERT_DIR":    true,
	}
	for k := range extraEnv {
		skip[k] = true
	}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !skip[key] {
			env = append(env, entry)
		}
	}
	env = append(env,
		"HOME="+h.homeDir,
		gramclient.EnvHost+"="+h.addr,
		"SSL_CERT_FILE="+h.caPemPath,
	)
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
			stderr.WriteString("\nexec error: " + err.Error())
		}
	}
	return stdout.String(), stderr.String(), exitCode
}

func writeCLITokenFile(homeDir, token string) error {
	tmpFile := filepath.Join(homeDir, ".gramophile.tmp")
	finalFile := filepath.Join(homeDir, ".gramophile")

	f, err := os.OpenFile(tmpFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(tmpFile)

	auth := &pb.GramophileAuth{Token: token}
	if err := proto.MarshalText(f, auth); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmpFile, finalFile)
}

func drainTUICmd(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	const maxSteps = 32
	queue := []tea.Cmd{}
	if cmd != nil {
		queue = append(queue, cmd)
	}

	steps := 0
	for len(queue) > 0 {
		if steps >= maxSteps {
			t.Fatalf("drainTUICmd exceeded %d iterations without settling", maxSteps)
		}
		steps++
		curr := queue[0]
		queue = queue[1:]
		if curr == nil {
			continue
		}
		msg := curr()
		if msg == nil {
			continue
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				if sub != nil {
					queue = append(queue, sub)
				}
			}
			continue
		}
		next, nextCmd := m.Update(msg)
		m = next.(Model)
		if nextCmd != nil {
			queue = append(queue, nextCmd)
		}
	}
	return m
}

func TestCoexistence_CLIAndTUI(t *testing.T) {
	gramBin := filepath.Join(t.TempDir(), "gram")
	buildCmd := exec.Command("go", "build", "-ldflags", "-X main.Version=v1.0.0", "-o", gramBin, "../../gram")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build gram binary: %v\n%s", err, string(out))
	}

	t.Run("AuthTokenSharedWithoutCorruption", func(t *testing.T) {
		h := setupCoexistenceHarness(t, gramBin)
		tokenPath := filepath.Join(h.homeDir, ".gramophile")

		// 1. TUI manual token login writes ~/.gramophile with mode 0600
		m := h.newTUIModel()
		m.state = StateLogin
		m.loginInput.Focus()
		m, syncCmd := sendCommandString(m, coexistLiveToken)
		if m.state != StateLoadingSync {
			t.Fatalf("expected StateLoadingSync after manual token login, got %v", m.state)
		}
		if syncCmd != nil {
			next, _ := m.Update(syncCmd())
			m = next.(Model)
		}
		if m.state != StateMainApp {
			t.Fatalf("expected StateMainApp for live user, got %v (err=%v)", m.state, m.err)
		}

		info, err := os.Stat(tokenPath)
		if err != nil {
			t.Fatalf("expected ~/.gramophile to exist: %v", err)
		}
		if info.Mode().Perm() != 0600 {
			t.Errorf("~/.gramophile mode = %o, want 0600", info.Mode().Perm())
		}
		raw, err := os.ReadFile(tokenPath)
		if err != nil {
			t.Fatalf("read ~/.gramophile: %v", err)
		}
		var parsed pb.GramophileAuth
		if err := prototext.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("prototext.Unmarshal ~/.gramophile: %v", err)
		}
		if parsed.GetToken() != coexistLiveToken {
			t.Errorf("parsed token = %q, want %q", parsed.GetToken(), coexistLiveToken)
		}

		// 2. gram CLI reads token written by TUI and passes AuthCheck
		stdout, stderr, code := h.runGram(nil, "user")
		if code != 0 || stderr != "" {
			t.Fatalf("gram user failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		stdout, stderr, code = h.runGram(nil, "state")
		if code != 0 || stderr != "" {
			t.Fatalf("gram state failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		loaded, err := defaultTokenLoader()
		if err != nil || loaded != coexistLiveToken {
			t.Fatalf("defaultTokenLoader() = (%q, %v), want (%q, nil)", loaded, err, coexistLiveToken)
		}

		// 3. CLI-written token file (exact gram/login.go atomic format) is loaded cleanly by TUI
		secondUser := &pb.StoredUser{
			User:  &pbd.User{DiscogsUserId: 456, Username: "seconduser", UserToken: "t2", UserSecret: "s2"},
			Auth:  &pb.GramophileAuth{Token: coexistSecondToken},
			State: pb.StoredUser_USER_STATE_LIVE,
		}
		if err := h.d.SaveUser(h.ctx, secondUser); err != nil {
			t.Fatalf("seed second user: %v", err)
		}
		if err := writeCLITokenFile(h.homeDir, coexistSecondToken); err != nil {
			t.Fatalf("writeCLITokenFile: %v", err)
		}
		m2 := h.newTUIModel()
		next2, cmd2 := m2.Update(timeoutMsg{})
		m2 = drainTUICmd(t, next2.(Model), cmd2)
		if m2.state != StateMainApp {
			t.Fatalf("expected StateMainApp for seconduser, got %v", m2.state)
		}
		if m2.user == nil || m2.user.GetUser().GetUsername() != "seconduser" {
			t.Fatalf("expected loaded user 'seconduser', got %+v", m2.user)
		}

		// 4. Waitlisted user AuthCheck gating works identically across CLI and TUI
		waitlistUser := &pb.StoredUser{
			User:                   &pbd.User{DiscogsUserId: 789, Username: "waitlistuser", UserToken: "tw", UserSecret: "sw"},
			Auth:                   &pb.GramophileAuth{Token: coexistWaitlistToken},
			State:                  pb.StoredUser_USER_STATE_IN_WAITLIST,
			ExpectedCollectionSize: 4,
		}
		if err := h.d.SaveUser(h.ctx, waitlistUser); err != nil {
			t.Fatalf("seed waitlist user: %v", err)
		}
		if err := defaultTokenSaver(coexistWaitlistToken); err != nil {
			t.Fatalf("defaultTokenSaver waitlist: %v", err)
		}

		stdout, stderr, code = h.runGram(nil, "state")
		if code != 0 || stderr != "" {
			t.Fatalf("waitlisted gram state failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		stdout, stderr, code = h.runGram(nil, "locate", "--id", "702")
		if code != 1 {
			t.Fatalf("waitlisted gram locate exit code = %d, want 1 (stdout=%q stderr=%q)", code, stdout, stderr)
		}
		if !strings.Contains(stderr, "waitlist") && !strings.Contains(stderr, "Unauthenticated") {
			t.Errorf("waitlisted gram locate stderr = %q, expected waitlist/Unauthenticated message", stderr)
		}

		m3 := h.newTUIModel()
		m3.state = StateLogin
		m3.loginInput.Focus()
		m3, wCmd := sendCommandString(m3, coexistWaitlistToken)
		if wCmd == nil {
			t.Fatalf("expected pollSync cmd for waitlisted user login")
		}
		next3, _ := m3.Update(wCmd())
		m3 = next3.(Model)
		if m3.state != StateWaitlist {
			t.Fatalf("expected StateWaitlist for waitlisted user, got %v (err=%v)", m3.state, m3.err)
		}
		loaded, err = defaultTokenLoader()
		if err != nil || loaded != coexistWaitlistToken {
			t.Fatalf("defaultTokenLoader() after waitlist = (%q, %v), want (%q, nil)", loaded, err, coexistWaitlistToken)
		}
	})

	t.Run("CachePopulatedByTUIReadByCLIAndBack", func(t *testing.T) {
		h := setupCoexistenceHarness(t, gramBin)
		cachePath := filepath.Join(h.homeDir, ".gramophile_cache")

		if err := defaultTokenSaver(coexistLiveToken); err != nil {
			t.Fatalf("save live token: %v", err)
		}

		// 1. TUI startup sync populates ~/.gramophile_cache with GRMC\x01 and 0600 mode
		m := h.newTUIModel()
		next, startupCmd := m.Update(timeoutMsg{})
		m = drainTUICmd(t, next.(Model), startupCmd)
		if m.cacheStatus != CacheStatusReady {
			t.Fatalf("expected CacheStatusReady after TUI sync, got %v", m.cacheStatus)
		}
		info, err := os.Stat(cachePath)
		if err != nil {
			t.Fatalf("expected ~/.gramophile_cache to exist: %v", err)
		}
		if info.Mode().Perm() != 0600 {
			t.Errorf("~/.gramophile_cache mode = %o, want 0600", info.Mode().Perm())
		}
		rawCache, err := os.ReadFile(cachePath)
		if err != nil {
			t.Fatalf("read ~/.gramophile_cache: %v", err)
		}
		wantMagic := "GRMC\x01"
		if len(rawCache) < len(wantMagic) || string(rawCache[:len(wantMagic)]) != wantMagic {
			t.Fatalf("~/.gramophile_cache header = %q, want %q", rawCache[:min(len(rawCache), 5)], wantMagic)
		}

		// 2. gram locate and gram org hit the TUI-populated cache with zero GetRecord RPCs
		h.counter.reset(pb.GramophileEService_GetRecord_FullMethodName)

		stdout, stderr, code := h.runGram(nil, "locate", "--id", "702")
		if code != 0 || stderr != "" {
			t.Fatalf("gram locate failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		for _, want := range []string{
			"Joy Division - Closer is in Living Room Kallax, Slot 1",
			"Joy Division - Unknown Pleasures",
			"New Order - Movement",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("gram locate stdout missing %q:\n%s", want, stdout)
			}
		}
		if got := h.counter.get(pb.GramophileEService_GetRecord_FullMethodName); got != 0 {
			t.Errorf("GetRecord count after cached gram locate = %d, want 0", got)
		}

		stdout, stderr, code = h.runGram(nil, "org", "--org", coexistOrgName, "--slot", "1")
		if code != 0 || stderr != "" {
			t.Fatalf("gram org failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		for _, want := range []string{
			"Joy Division - Unknown Pleasures",
			"Joy Division - Closer",
			"New Order - Movement",
			"Total Width =",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("gram org stdout missing %q:\n%s", want, stdout)
			}
		}
		if got := h.counter.get(pb.GramophileEService_GetRecord_FullMethodName); got != 0 {
			t.Errorf("GetRecord count after cached gram org = %d, want 0", got)
		}

		// 3. Seed a 4th record and let gram locate populate it into the shared cache
		fourthRec := &pb.Record{
			Release: &pbd.Release{
				Id:          704,
				InstanceId:  7004,
				FolderId:    10,
				Title:       "Disintegration",
				ReleaseDate: 1989,
				Artists:     []*pbd.Artist{{Name: "The Cure"}},
			},
		}
		if err := h.d.SaveRecord(h.ctx, coexistUserID, fourthRec, &db.SaveOptions{}); err != nil {
			t.Fatalf("seed 4th record: %v", err)
		}
		h.rebuildOrgSnapshot()

		stdout, stderr, code = h.runGram(nil, "locate", "--id", "704")
		if code != 0 || stderr != "" {
			t.Fatalf("gram locate 704 failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		if !strings.Contains(stdout, "The Cure - Disintegration") {
			t.Errorf("gram locate 704 stdout missing 'The Cure - Disintegration':\n%s", stdout)
		}
		if got := h.counter.get(pb.GramophileEService_GetRecord_FullMethodName); got == 0 {
			t.Errorf("expected GetRecord RPCs for uncached record 704, got 0")
		}

		// 4. Fresh TUI Model loads the CLI-updated cache cleanly without losing full-sync state
		m2 := h.newTUIModel()
		if err := m2.cacheManager.LoadFromDisk(); err != nil {
			t.Fatalf("m2.cacheManager.LoadFromDisk failed: %v", err)
		}
		if m2.cacheManager.GetStatus() != CacheStatusReady {
			t.Errorf("m2 cache status = %v, want CacheStatusReady", m2.cacheManager.GetStatus())
		}
		if !m2.cacheManager.HasCompletedFullSync() {
			t.Errorf("expected HasCompletedFullSync() == true after CLI cache write")
		}
		if got := len(m2.cacheManager.GetCachedRecords()); got != 3 {
			t.Errorf("expected 3 original collection records preserved, got %d", got)
		}

		store := localcache.NewStore(cachePath)
		status, err := store.Load()
		if status != localcache.LoadOK || err != nil {
			t.Fatalf("localcache.Load() = (%v, %v), want (LoadOK, nil)", status, err)
		}
		formatted, fresh, found := store.LookupRelease(704, localcache.DefaultTTL)
		if !found || !fresh || formatted != "The Cure - Disintegration" {
			t.Errorf("LookupRelease(704) = (%q, fresh=%v, found=%v), want ('The Cure - Disintegration', true, true)", formatted, fresh, found)
		}

		// 5. Exercise TUI org view and locate view against the shared cache and server
		m2.authToken = coexistLiveToken
		m2.state = StateMainApp
		m2.user = m.user

		m2, orgCmd := sendCommandString(m2, "org "+coexistOrgName)
		if m2.state != StateOrgView {
			t.Fatalf("expected StateOrgView, got %v", m2.state)
		}
		m2 = drainTUICmd(t, m2, orgCmd)
		if !strings.Contains(m2.View(), "The Cure - Disintegration") {
			t.Errorf("TUI StateOrgView missing 'The Cure - Disintegration':\n%s", m2.View())
		}

		next2, _ := m2.Update(tea.KeyMsg{Type: tea.KeyEsc})
		m2 = next2.(Model)
		m2, locCmd := sendCommandString(m2, "locate 704")
		if m2.state != StateLocateView {
			t.Fatalf("expected StateLocateView, got %v", m2.state)
		}
		m2 = drainTUICmd(t, m2, locCmd)
		if !strings.Contains(m2.View(), "The Cure - Disintegration") {
			t.Errorf("TUI StateLocateView missing 'The Cure - Disintegration':\n%s", m2.View())
		}
	})

	t.Run("CachePopulatedByCLIThenSyncedByTUI", func(t *testing.T) {
		h := setupCoexistenceHarness(t, gramBin)
		cachePath := filepath.Join(h.homeDir, ".gramophile_cache")

		if err := defaultTokenSaver(coexistLiveToken); err != nil {
			t.Fatalf("save live token: %v", err)
		}

		// 1. CLI populates ~/.gramophile_cache with no prior TUI sync
		stdout, stderr, code := h.runGram(nil, "locate", "--id", "702")
		if code != 0 || stderr != "" {
			t.Fatalf("gram locate failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		stdout, stderr, code = h.runGram(nil, "org", "--org", coexistOrgName, "--slot", "1")
		if code != 0 || stderr != "" {
			t.Fatalf("gram org failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}

		store := localcache.NewStore(cachePath)
		status, err := store.Load()
		if status != localcache.LoadOK || err != nil {
			t.Fatalf("localcache.Load() = (%v, %v), want (LoadOK, nil)", status, err)
		}
		if store.HasCompletedFullSync() {
			t.Fatalf("expected HasCompletedFullSync() == false after CLI-only writes")
		}

		// 2. TUI startup does NOT treat CLI-created cache as corrupt/rebuilding; syncs to Ready
		m := h.newTUIModel()
		next, startupCmd := m.Update(timeoutMsg{})
		m = next.(Model)
		if m.cacheStatus == CacheStatusRebuilding {
			t.Fatalf("expected TUI NOT to enter CacheStatusRebuilding on valid CLI-populated cache")
		}
		m = drainTUICmd(t, m, startupCmd)
		if m.cacheStatus != CacheStatusReady {
			t.Fatalf("expected CacheStatusReady after TUI sync, got %v", m.cacheStatus)
		}
		if !m.cacheManager.HasCompletedFullSync() {
			t.Fatalf("expected HasCompletedFullSync() == true after TUI sync")
		}

		// 3. Subsequent CLI reads hit cache with zero GetRecord RPCs
		h.counter.reset(pb.GramophileEService_GetRecord_FullMethodName)
		stdout, stderr, code = h.runGram(nil, "locate", "--id", "702")
		if code != 0 || stderr != "" {
			t.Fatalf("gram locate after TUI sync failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		stdout, stderr, code = h.runGram(nil, "org", "--org", coexistOrgName, "--slot", "1")
		if code != 0 || stderr != "" {
			t.Fatalf("gram org after TUI sync failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		if got := h.counter.get(pb.GramophileEService_GetRecord_FullMethodName); got != 0 {
			t.Errorf("GetRecord count after TUI sync = %d, want 0", got)
		}
	})

	t.Run("ConcurrentInterleavedCacheAndAuthAccess", func(t *testing.T) {
		h := setupCoexistenceHarness(t, gramBin)
		cachePath := filepath.Join(h.homeDir, ".gramophile_cache")

		if err := defaultTokenSaver(coexistLiveToken); err != nil {
			t.Fatalf("save live token: %v", err)
		}
		m := h.newTUIModel()
		next, startupCmd := m.Update(timeoutMsg{})
		m = drainTUICmd(t, next.(Model), startupCmd)
		if m.cacheStatus != CacheStatusReady {
			t.Fatalf("expected initial CacheStatusReady, got %v", m.cacheStatus)
		}

		var wg sync.WaitGroup
		errCh := make(chan error, 64)

		// 3 TUI CacheManager goroutines
		for i := 0; i < 3; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				cm := NewCacheManager(cachePath)
				for j := 0; j < 5; j++ {
					if err := cm.LoadFromDisk(); err != nil {
						errCh <- err
						return
					}
					cm.UpsertRecord(&pb.Record{
						Release: &pbd.Release{
							Id:         702,
							InstanceId: 7002,
							FolderId:   10,
							Title:      "Closer",
							Artists:    []*pbd.Artist{{Name: "Joy Division"}},
						},
					})
					_ = cm.GetCachedRecords()
					if err := cm.SaveToDisk(); err != nil {
						errCh <- err
						return
					}
				}
			}(i)
		}

		// 3 gram CLI subprocess goroutines
		var cliFailures atomic.Int32
		for i := 0; i < 3; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for j := 0; j < 3; j++ {
					var args []string
					if (id+j)%2 == 0 {
						args = []string{"locate", "--id", "702"}
					} else {
						args = []string{"org", "--org", coexistOrgName, "--slot", "1"}
					}
					stdout, stderr, code := h.runGram(nil, args...)
					if code != 0 || strings.Contains(stderr, "legacy or corrupted cache") {
						cliFailures.Add(1)
						errCh <- errors.New("gram " + strings.Join(args, " ") + " failed: stdout=" + stdout + " stderr=" + stderr)
						return
					}
				}
			}(i)
		}

		// 2 auth token reader goroutines
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < 10; j++ {
					tok, err := defaultTokenLoader()
					if err != nil {
						errCh <- err
						return
					}
					if tok != coexistLiveToken {
						errCh <- errors.New("unexpected token: " + tok)
						return
					}
				}
			}()
		}

		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Errorf("concurrent coexistence error: %v", err)
		}
		if cliFailures.Load() != 0 {
			t.Errorf("cliFailures = %d, want 0", cliFailures.Load())
		}

		store := localcache.NewStore(cachePath)
		status, err := store.Load()
		if status != localcache.LoadOK || err != nil {
			t.Fatalf("final localcache.Load() = (%v, %v), want (LoadOK, nil)", status, err)
		}
		if tok, err := defaultTokenLoader(); err != nil || tok != coexistLiveToken {
			t.Fatalf("final defaultTokenLoader() = (%q, %v), want (%q, nil)", tok, err, coexistLiveToken)
		}
	})

	t.Run("GramophileHostParityAndErrorReporting", func(t *testing.T) {
		h := setupCoexistenceHarness(t, gramBin)
		if err := defaultTokenSaver(coexistLiveToken); err != nil {
			t.Fatalf("save live token: %v", err)
		}

		// 1. Normalization parity via gramclient.Host()
		cases := []struct {
			env     string
			want    string
			wantErr bool
		}{
			{env: "example.com:8443", want: "example.com:8443"},
			{env: "example.com", want: "example.com:443"},
			{env: "  example.com:9443  ", want: "example.com:9443"},
			{env: "::1", want: "[::1]:443"},
			{env: "https://example.com:443", wantErr: true},
		}
		for _, tc := range cases {
			t.Setenv(gramclient.EnvHost, tc.env)
			got, err := gramclient.Host()
			if tc.wantErr {
				if err == nil {
					t.Errorf("Host(%q) succeeded (%q), want error", tc.env, got)
				}
				continue
			}
			if err != nil || got != tc.want {
				t.Errorf("Host(%q) = (%q, %v), want (%q, nil)", tc.env, got, err, tc.want)
			}
		}

		// 2. Invalid scheme rejected identically by gramclient and gram CLI
		invalidHost := "https://example.com:443"
		t.Setenv(gramclient.EnvHost, invalidHost)
		if _, _, err := gramclient.NewClient(); err == nil || !strings.Contains(err.Error(), gramclient.EnvHost) || !strings.Contains(err.Error(), "://") {
			t.Errorf("gramclient.NewClient() err = %v, want error mentioning %s and '://'", err, gramclient.EnvHost)
		}
		stdout, stderr, code := h.runGram(map[string]string{gramclient.EnvHost: invalidHost}, "locate", "--id", "702")
		if code != 1 || stdout != "" || !strings.Contains(stderr, gramclient.EnvHost) || !strings.Contains(stderr, "://") {
			t.Errorf("gram with invalid host: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}

		// 3. Unreachable host fails cleanly in both gram CLI and TUI
		tmpLis, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen ephemeral port: %v", err)
		}
		closedAddr := tmpLis.Addr().String()
		_ = tmpLis.Close()

		stdout, stderr, code = h.runGram(map[string]string{gramclient.EnvHost: closedAddr}, "locate", "--id", "702")
		if code != 1 || stdout != "" || strings.TrimSpace(stderr) == "" {
			t.Errorf("gram with closed host: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}

		badConn, err := grpc.NewClient(closedAddr, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    h.certPool,
		})))
		if err != nil {
			t.Fatalf("dial closed host client: %v", err)
		}
		t.Cleanup(func() { _ = badConn.Close() })
		badClient := pb.NewGramophileEServiceClient(badConn)
		mBad := InitialModel(badClient, badClient, badClient)
		mBad.host = closedAddr
		mBad.authToken = coexistLiveToken
		mBad.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache"))
		mBad.state = StateMainApp
		mBad, locCmd := sendCommandString(mBad, "locate 702")
		mBad = drainTUICmd(t, mBad, locCmd)
		if mBad.inlineErrMsg == "" {
			t.Errorf("expected non-empty inlineErrMsg for unreachable host in TUI")
		}

		// 4. Plaintext TLS mismatch reported cleanly by both gram CLI and gramclient.DescribeError
		plainLis, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen plaintext: %v", err)
		}
		plainSrv := grpc.NewServer()
		pb.RegisterGramophileEServiceServer(plainSrv, h.s)
		go func() {
			_ = plainSrv.Serve(plainLis)
		}()
		t.Cleanup(func() {
			plainSrv.Stop()
			_ = plainLis.Close()
		})
		plainAddr := plainLis.Addr().String()

		stdout, stderr, code = h.runGram(map[string]string{gramclient.EnvHost: plainAddr}, "locate", "--id", "702")
		wantTLS := "TLS handshake with " + plainAddr + " failed"
		if code != 1 || stdout != "" || !strings.Contains(stderr, wantTLS) {
			t.Errorf("gram with plaintext host: code=%d stdout=%q stderr=%q (want %q)", code, stdout, stderr, wantTLS)
		}

		plainConn, err := grpc.NewClient(plainAddr, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    h.certPool,
		})))
		if err != nil {
			t.Fatalf("dial plaintext tls client: %v", err)
		}
		t.Cleanup(func() { _ = plainConn.Close() })
		ctx, cancel := context.WithTimeout(h.ctx, 3*time.Second)
		defer cancel()
		_, rpcErr := pb.NewGramophileEServiceClient(plainConn).LocateRecord(ctx, &pb.LocateRecordRequest{ReleaseId: 702})
		if rpcErr == nil {
			t.Fatalf("expected TLS error when dialing plaintext server")
		}
		described := gramclient.DescribeError(plainAddr, rpcErr)
		if !strings.Contains(described.Error(), wantTLS) {
			t.Errorf("DescribeError = %q, want %q", described.Error(), wantTLS)
		}
	})

	t.Run("CleanPipedOutputFromGramLocateAndOrg", func(t *testing.T) {
		h := setupCoexistenceHarness(t, gramBin)
		if err := defaultTokenSaver(coexistLiveToken); err != nil {
			t.Fatalf("save live token: %v", err)
		}

		updateCache, err := json.Marshal(map[string]string{
			"checked_at":     time.Now().UTC().Format(time.RFC3339),
			"latest_version": "v9.9.9",
		})
		if err != nil {
			t.Fatalf("marshal update cache: %v", err)
		}
		updateCachePath := filepath.Join(h.homeDir, ".gramophile_update_check")
		if err := os.WriteFile(updateCachePath, updateCache, 0600); err != nil {
			t.Fatalf("write update cache: %v", err)
		}

		for _, args := range [][]string{
			{"locate", "--id", "702"},
			{"org", "--org", coexistOrgName, "--slot", "1"},
		} {
			stdout, stderr, code := h.runGram(nil, args...)
			if code != 0 {
				t.Fatalf("gram %v failed: code=%d stdout=%q stderr=%q", args, code, stdout, stderr)
			}
			if strings.Contains(stdout, "Update available:") {
				t.Errorf("gram %v stdout leaked update notice:\n%s", args, stdout)
			}
			if strings.Contains(stdout, "Complete in ") {
				t.Errorf("gram %v stdout leaked TTY footer:\n%s", args, stdout)
			}
			if stderr != "" {
				t.Errorf("gram %v non-empty piped stderr: %q", args, stderr)
			}
		}
	})
}
