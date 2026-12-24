package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brotherlogic/gramophile/gramclient"
	"github.com/brotherlogic/gramophile/selfupdate"
)

func saveUpdateHooks(t *testing.T) {
	t.Helper()
	origVersion := Version
	origReadBuildInfo := readBuildInfo
	origIsTerminal := isTerminalWriter
	origNewUpdater := newGramUpdater
	origTargetPath := updateTargetPath
	origNow := updateCheckNow
	origTimeout := passiveUpdateTimeout
	origCachePath := updateCheckCachePath

	t.Cleanup(func() {
		Version = origVersion
		readBuildInfo = origReadBuildInfo
		isTerminalWriter = origIsTerminal
		newGramUpdater = origNewUpdater
		updateTargetPath = origTargetPath
		updateCheckNow = origNow
		passiveUpdateTimeout = origTimeout
		updateCheckCachePath = origCachePath
	})
}

func expectedGramAssetName() string {
	name := fmt.Sprintf("gram_%s_%s", runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

func newMockReleaseServer(t *testing.T, tag string, binaryPayload []byte, hitCount *atomic.Int32) *httptest.Server {
	t.Helper()
	assetName := expectedGramAssetName()
	sum := sha256.Sum256(binaryPayload)
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/brotherlogic/gramophile/releases/latest":
			if hitCount != nil {
				hitCount.Add(1)
			}
			w.Header().Set("Content-Type", "application/json")
			resp := map[string]any{
				"tag_name": tag,
				"assets": []map[string]any{
					{
						"name":                 assetName,
						"browser_download_url": srv.URL + "/download/" + assetName,
						"size":                 len(binaryPayload),
					},
					{
						"name":                 "checksums.txt",
						"browser_download_url": srv.URL + "/download/checksums.txt",
						"size":                 len(checksums),
					},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		case "/download/" + assetName:
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(binaryPayload)
		case "/download/checksums.txt":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(checksums))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGramUpdateAlreadyUpToDate(t *testing.T) {
	saveUpdateHooks(t)
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, ".gramophile_update_check")
	targetPath := filepath.Join(tmpDir, "gram")
	if err := os.WriteFile(targetPath, []byte("old-binary"), 0755); err != nil {
		t.Fatal(err)
	}

	var hits atomic.Int32
	srv := newMockReleaseServer(t, "v1.0.0", []byte("new-binary"), &hits)
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	Version = "v1.0.0"
	updateTargetPath = targetPath
	updateCheckCachePath = func() (string, error) { return cachePath, nil }
	updateCheckNow = func() time.Time { return now }
	newGramUpdater = func() *selfupdate.GitHubUpdater {
		u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
		u.BaseURL = srv.URL
		u.HTTPClient = srv.Client()
		return u
	}

	// Pre-populate a fresh cache to verify `gram update` bypasses the 24h TTL.
	freshCache, _ := json.Marshal(updateCheckCache{CheckedAt: now.Add(-10 * time.Minute), LatestVersion: "v1.0.0"})
	if err := os.WriteFile(cachePath, freshCache, 0600); err != nil {
		t.Fatal(err)
	}

	t.Setenv(gramclient.EnvHost, "https://invalid.example.com:443")
	buildCtxCalled := false
	buildCtx := func() (context.Context, context.CancelFunc, error) {
		buildCtxCalled = true
		return nil, nil, errors.New("should not be called")
	}

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"gram", "update"}, defaultModules(), buildCtx, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
	}
	if buildCtxCalled {
		t.Errorf("buildCtx was called for local update command")
	}
	if hits.Load() != 1 {
		t.Errorf("HTTP hits = %d, want 1 (update must bypass 24h TTL)", hits.Load())
	}
	if want := "gram is already up to date (v1.0.0)\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
	if stderr.String() != "" {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

func TestGramUpdateUpgradeApplied(t *testing.T) {
	saveUpdateHooks(t)
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, ".gramophile_update_check")
	targetPath := filepath.Join(tmpDir, "gram")
	if err := os.WriteFile(targetPath, []byte("old-binary"), 0755); err != nil {
		t.Fatal(err)
	}

	newPayload := []byte("new-gram-v1.1.0-binary-contents")
	srv := newMockReleaseServer(t, "v1.1.0", newPayload, nil)
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	Version = "v1.0.0"
	updateTargetPath = targetPath
	updateCheckCachePath = func() (string, error) { return cachePath, nil }
	updateCheckNow = func() time.Time { return now }
	newGramUpdater = func() *selfupdate.GitHubUpdater {
		u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
		u.BaseURL = srv.URL
		u.HTTPClient = srv.Client()
		return u
	}

	t.Setenv(gramclient.EnvHost, "https://invalid.example.com:443")
	buildCtxCalled := false
	buildCtx := func() (context.Context, context.CancelFunc, error) {
		buildCtxCalled = true
		return nil, nil, errors.New("should not be called")
	}

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"gram", "update"}, defaultModules(), buildCtx, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
	}
	if buildCtxCalled {
		t.Errorf("buildCtx was called for local update command")
	}
	if want := "Updated gram from v1.0.0 to v1.1.0\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
	if stderr.String() != "" {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}

	gotBin, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("reading updated binary: %v", err)
	}
	if !bytes.Equal(gotBin, newPayload) {
		t.Errorf("updated binary = %q, want %q", gotBin, newPayload)
	}

	info, err := os.Stat(cachePath)
	if err != nil {
		t.Fatalf("stat cache file: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("cache file mode = %o, want 0600", info.Mode().Perm())
	}
	cacheBytes, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("read cache file: %v", err)
	}
	var gotCache updateCheckCache
	if err := json.Unmarshal(cacheBytes, &gotCache); err != nil {
		t.Fatalf("unmarshal cache file: %v", err)
	}
	if gotCache.LatestVersion != "v1.1.0" {
		t.Errorf("cache latest_version = %q, want %q", gotCache.LatestVersion, "v1.1.0")
	}
	if !gotCache.CheckedAt.Equal(now) {
		t.Errorf("cache checked_at = %v, want %v", gotCache.CheckedAt, now)
	}
}

func TestGramUpdateOfflineAndHTTPError(t *testing.T) {
	saveUpdateHooks(t)
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, ".gramophile_update_check")
	targetPath := filepath.Join(tmpDir, "gram")
	origBin := []byte("original-binary")
	if err := os.WriteFile(targetPath, origBin, 0755); err != nil {
		t.Fatal(err)
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	}))
	t.Cleanup(errSrv.Close)

	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()

	for _, tc := range []struct {
		name    string
		baseURL string
	}{
		{name: "http 500", baseURL: errSrv.URL},
		{name: "offline", baseURL: closedURL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			Version = "v1.0.0"
			updateTargetPath = targetPath
			updateCheckCachePath = func() (string, error) { return cachePath, nil }
			newGramUpdater = func() *selfupdate.GitHubUpdater {
				u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
				u.BaseURL = tc.baseURL
				u.HTTPClient = errSrv.Client()
				return u
			}

			var stdout, stderr bytes.Buffer
			code := runCLI([]string{"gram", "update"}, defaultModules(), func() (context.Context, context.CancelFunc, error) {
				return nil, nil, errors.New("should not be called")
			}, &stdout, &stderr)
			if code != 1 {
				t.Fatalf("runCLI returned %d, want 1", code)
			}
			if stdout.String() != "" {
				t.Errorf("stdout = %q, want empty on error", stdout.String())
			}
			if strings.TrimSpace(stderr.String()) == "" || !strings.HasSuffix(stderr.String(), "\n") {
				t.Errorf("stderr = %q, want non-empty newline-terminated error", stderr.String())
			}

			gotBin, err := os.ReadFile(targetPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(gotBin, origBin) {
				t.Errorf("existing binary modified on error: got %q, want %q", gotBin, origBin)
			}
		})
	}
}

func TestGramUpdateDevBuildRefusedAndForced(t *testing.T) {
	cases := []struct {
		name        string
		version     string
		vcsRevision string
		wantVersion string
	}{
		{name: "literal dev", version: "dev", wantVersion: "dev"},
		{name: "vcs dev build", version: "dev", vcsRevision: "abc1234567890", wantVersion: "v0.0.0-dev+abc1234"},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/refused without force", func(t *testing.T) {
			saveUpdateHooks(t)
			tmpDir := t.TempDir()
			cachePath := filepath.Join(tmpDir, ".gramophile_update_check")
			targetPath := filepath.Join(tmpDir, "gram")
			origBin := []byte("dev-binary")
			if err := os.WriteFile(targetPath, origBin, 0755); err != nil {
				t.Fatal(err)
			}

			var hits atomic.Int32
			srv := newMockReleaseServer(t, "v1.1.0", []byte("release-binary"), &hits)

			Version = tc.version
			readBuildInfo = func() (*debug.BuildInfo, bool) {
				if tc.vcsRevision == "" {
					return nil, false
				}
				return &debug.BuildInfo{
					Main:     debug.Module{Version: "(devel)"},
					Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: tc.vcsRevision}},
				}, true
			}
			updateTargetPath = targetPath
			updateCheckCachePath = func() (string, error) { return cachePath, nil }
			newGramUpdater = func() *selfupdate.GitHubUpdater {
				u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
				u.BaseURL = srv.URL
				u.HTTPClient = srv.Client()
				return u
			}

			var stdout, stderr bytes.Buffer
			code := runCLI([]string{"gram", "update"}, defaultModules(), func() (context.Context, context.CancelFunc, error) {
				return nil, nil, errors.New("should not be called")
			}, &stdout, &stderr)
			if code != 1 {
				t.Fatalf("runCLI returned %d, want 1", code)
			}
			if !strings.Contains(stderr.String(), "--force") {
				t.Errorf("stderr = %q, want guidance mentioning --force", stderr.String())
			}
			if hits.Load() != 0 {
				t.Errorf("HTTP hits = %d, want 0 when refusing dev build", hits.Load())
			}
			gotBin, _ := os.ReadFile(targetPath)
			if !bytes.Equal(gotBin, origBin) {
				t.Errorf("dev binary was modified: got %q, want %q", gotBin, origBin)
			}
		})

		t.Run(tc.name+"/allowed with force", func(t *testing.T) {
			saveUpdateHooks(t)
			tmpDir := t.TempDir()
			cachePath := filepath.Join(tmpDir, ".gramophile_update_check")
			targetPath := filepath.Join(tmpDir, "gram")
			if err := os.WriteFile(targetPath, []byte("dev-binary"), 0755); err != nil {
				t.Fatal(err)
			}

			newPayload := []byte("release-v1.1.0-binary")
			srv := newMockReleaseServer(t, "v1.1.0", newPayload, nil)

			Version = tc.version
			readBuildInfo = func() (*debug.BuildInfo, bool) {
				if tc.vcsRevision == "" {
					return nil, false
				}
				return &debug.BuildInfo{
					Main:     debug.Module{Version: "(devel)"},
					Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: tc.vcsRevision}},
				}, true
			}
			updateTargetPath = targetPath
			updateCheckCachePath = func() (string, error) { return cachePath, nil }
			newGramUpdater = func() *selfupdate.GitHubUpdater {
				u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
				u.BaseURL = srv.URL
				u.HTTPClient = srv.Client()
				return u
			}

			var stdout, stderr bytes.Buffer
			code := runCLI([]string{"gram", "update", "--force"}, defaultModules(), func() (context.Context, context.CancelFunc, error) {
				return nil, nil, errors.New("should not be called")
			}, &stdout, &stderr)
			if code != 0 {
				t.Fatalf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
			}
			want := fmt.Sprintf("Updated gram from %s to v1.1.0\n", tc.wantVersion)
			if stdout.String() != want {
				t.Errorf("stdout = %q, want %q", stdout.String(), want)
			}
			gotBin, _ := os.ReadFile(targetPath)
			if !bytes.Equal(gotBin, newPayload) {
				t.Errorf("updated binary = %q, want %q", gotBin, newPayload)
			}
		})
	}
}

func TestGramUpdateHelp(t *testing.T) {
	saveUpdateHooks(t)
	var hits atomic.Int32
	srv := newMockReleaseServer(t, "v1.1.0", []byte("x"), &hits)
	newGramUpdater = func() *selfupdate.GitHubUpdater {
		u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
		u.BaseURL = srv.URL
		u.HTTPClient = srv.Client()
		return u
	}

	for _, args := range [][]string{
		{"gram", "update", "--help"},
		{"gram", "help", "update"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Setenv(gramclient.EnvHost, "https://invalid.example.com:443")
			var stdout, stderr bytes.Buffer
			code := runCLI(args, defaultModules(), func() (context.Context, context.CancelFunc, error) {
				return nil, nil, errors.New("should not be called")
			}, &stdout, &stderr)
			if code != 0 {
				t.Fatalf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
			}
			if !strings.Contains(stdout.String(), "update") {
				t.Errorf("stdout = %q, want update help text", stdout.String())
			}
			if stderr.String() != "" {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			if hits.Load() != 0 {
				t.Errorf("HTTP hits = %d, want 0 for help", hits.Load())
			}
		})
	}
}

func TestPassiveUpdateNoticeTTYEmitsToStderr(t *testing.T) {
	saveUpdateHooks(t)
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, ".gramophile_update_check")
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	var hits atomic.Int32
	srv := newMockReleaseServer(t, "v1.1.0", []byte("new"), &hits)

	var stdout, stderr bytes.Buffer
	Version = "v1.0.0"
	isTerminalWriter = func(w io.Writer) bool { return w == &stderr }
	updateCheckCachePath = func() (string, error) { return cachePath, nil }
	updateCheckNow = func() time.Time { return now }
	newGramUpdater = func() *selfupdate.GitHubUpdater {
		u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
		u.BaseURL = srv.URL
		u.HTTPClient = srv.Client()
		return u
	}

	t.Setenv(gramclient.EnvHost, "example.com:443")
	modules := []*CLIModule{
		{
			Command: "locate",
			Help:    "Locate a record",
			Execute: func(ctx context.Context, args []string) error { return nil },
		},
	}
	code := runCLI([]string{"gram", "locate"}, modules, func() (context.Context, context.CancelFunc, error) {
		return context.Background(), func() {}, nil
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
	}
	if stdout.String() != "" {
		t.Errorf("stdout = %q, want clean stdout", stdout.String())
	}
	wantNotice := "Update available: v1.1.0 (run 'gram update' to upgrade)\n"
	if stderr.String() != wantNotice {
		t.Errorf("stderr = %q, want %q", stderr.String(), wantNotice)
	}
	if hits.Load() != 1 {
		t.Errorf("HTTP hits = %d, want 1", hits.Load())
	}

	info, err := os.Stat(cachePath)
	if err != nil {
		t.Fatalf("stat cache file: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("cache mode = %o, want 0600", info.Mode().Perm())
	}
}

func TestPassiveUpdateNoticeSuppressions(t *testing.T) {
	cases := []struct {
		name        string
		version     string
		vcsRevision string
		cmd         string
		isTTY       bool
	}{
		{name: "non-TTY stderr", version: "v1.0.0", cmd: "locate", isTTY: false},
		{name: "dev build", version: "dev", cmd: "locate", isTTY: true},
		{name: "vcs dev build", version: "dev", vcsRevision: "abcdef123456", cmd: "locate", isTTY: true},
		{name: "update command", version: "v1.0.0", cmd: "update", isTTY: true},
		{name: "help command", version: "v1.0.0", cmd: "help", isTTY: true},
		{name: "version command", version: "v1.0.0", cmd: "version", isTTY: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			saveUpdateHooks(t)
			tmpDir := t.TempDir()
			cachePath := filepath.Join(tmpDir, ".gramophile_update_check")

			var hits atomic.Int32
			srv := newMockReleaseServer(t, "v1.1.0", []byte("new"), &hits)

			Version = tc.version
			readBuildInfo = func() (*debug.BuildInfo, bool) {
				if tc.vcsRevision == "" {
					return nil, false
				}
				return &debug.BuildInfo{
					Main:     debug.Module{Version: "(devel)"},
					Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: tc.vcsRevision}},
				}, true
			}
			isTerminalWriter = func(w io.Writer) bool { return tc.isTTY }
			updateCheckCachePath = func() (string, error) { return cachePath, nil }
			newGramUpdater = func() *selfupdate.GitHubUpdater {
				u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
				u.BaseURL = srv.URL
				u.HTTPClient = srv.Client()
				return u
			}

			var stderr bytes.Buffer
			done := checkUpdateNotice(tc.cmd, resolveVersion(), &stderr)
			done()

			if hits.Load() != 0 {
				t.Errorf("HTTP hits = %d, want 0", hits.Load())
			}
			if stderr.String() != "" {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
		})
	}
}

func TestPassiveUpdateNoticeTTLCacheBehavior(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	t.Run("fresh cache hit with newer version emits without network", func(t *testing.T) {
		saveUpdateHooks(t)
		tmpDir := t.TempDir()
		cachePath := filepath.Join(tmpDir, ".gramophile_update_check")
		data, _ := json.Marshal(updateCheckCache{
			CheckedAt:     now.Add(-1 * time.Hour),
			LatestVersion: "v1.2.0",
		})
		if err := os.WriteFile(cachePath, data, 0600); err != nil {
			t.Fatal(err)
		}

		var hits atomic.Int32
		srv := newMockReleaseServer(t, "v9.9.9", []byte("new"), &hits)

		isTerminalWriter = func(w io.Writer) bool { return true }
		updateCheckCachePath = func() (string, error) { return cachePath, nil }
		updateCheckNow = func() time.Time { return now }
		newGramUpdater = func() *selfupdate.GitHubUpdater {
			u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
			u.BaseURL = srv.URL
			u.HTTPClient = srv.Client()
			return u
		}

		var stderr bytes.Buffer
		done := checkUpdateNotice("locate", "v1.0.0", &stderr)
		done()

		if hits.Load() != 0 {
			t.Errorf("HTTP hits = %d, want 0 on fresh cache hit", hits.Load())
		}
		want := "Update available: v1.2.0 (run 'gram update' to upgrade)\n"
		if stderr.String() != want {
			t.Errorf("stderr = %q, want %q", stderr.String(), want)
		}
	})

	t.Run("fresh cache hit when up to date emits nothing", func(t *testing.T) {
		saveUpdateHooks(t)
		tmpDir := t.TempDir()
		cachePath := filepath.Join(tmpDir, ".gramophile_update_check")
		data, _ := json.Marshal(updateCheckCache{
			CheckedAt:     now.Add(-1 * time.Hour),
			LatestVersion: "v1.0.0",
		})
		if err := os.WriteFile(cachePath, data, 0600); err != nil {
			t.Fatal(err)
		}

		var hits atomic.Int32
		srv := newMockReleaseServer(t, "v9.9.9", []byte("new"), &hits)

		isTerminalWriter = func(w io.Writer) bool { return true }
		updateCheckCachePath = func() (string, error) { return cachePath, nil }
		updateCheckNow = func() time.Time { return now }
		newGramUpdater = func() *selfupdate.GitHubUpdater {
			u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
			u.BaseURL = srv.URL
			u.HTTPClient = srv.Client()
			return u
		}

		var stderr bytes.Buffer
		done := checkUpdateNotice("locate", "v1.0.0", &stderr)
		done()

		if hits.Load() != 0 {
			t.Errorf("HTTP hits = %d, want 0 on fresh cache hit", hits.Load())
		}
		if stderr.String() != "" {
			t.Errorf("stderr = %q, want empty", stderr.String())
		}
	})

	t.Run("expired cache fetches and rewrites 0600 json", func(t *testing.T) {
		saveUpdateHooks(t)
		tmpDir := t.TempDir()
		cachePath := filepath.Join(tmpDir, ".gramophile_update_check")
		data, _ := json.Marshal(updateCheckCache{
			CheckedAt:     now.Add(-25 * time.Hour),
			LatestVersion: "v1.0.0",
		})
		if err := os.WriteFile(cachePath, data, 0644); err != nil {
			t.Fatal(err)
		}

		var hits atomic.Int32
		srv := newMockReleaseServer(t, "v1.3.0", []byte("new"), &hits)

		isTerminalWriter = func(w io.Writer) bool { return true }
		updateCheckCachePath = func() (string, error) { return cachePath, nil }
		updateCheckNow = func() time.Time { return now }
		newGramUpdater = func() *selfupdate.GitHubUpdater {
			u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
			u.BaseURL = srv.URL
			u.HTTPClient = srv.Client()
			return u
		}

		var stderr bytes.Buffer
		done := checkUpdateNotice("locate", "v1.0.0", &stderr)
		done()

		if hits.Load() != 1 {
			t.Errorf("HTTP hits = %d, want 1 on expired cache", hits.Load())
		}
		want := "Update available: v1.3.0 (run 'gram update' to upgrade)\n"
		if stderr.String() != want {
			t.Errorf("stderr = %q, want %q", stderr.String(), want)
		}

		info, err := os.Stat(cachePath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Errorf("cache mode = %o, want 0600", info.Mode().Perm())
		}
		raw, _ := os.ReadFile(cachePath)
		var got updateCheckCache
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("unmarshal cache: %v", err)
		}
		if got.LatestVersion != "v1.3.0" || !got.CheckedAt.Equal(now) {
			t.Errorf("cache = %+v, want latest=v1.3.0 checked_at=%v", got, now)
		}
	})

	t.Run("corrupt cache ignored and recreated", func(t *testing.T) {
		saveUpdateHooks(t)
		tmpDir := t.TempDir()
		cachePath := filepath.Join(tmpDir, ".gramophile_update_check")
		if err := os.WriteFile(cachePath, []byte("{not valid json"), 0600); err != nil {
			t.Fatal(err)
		}

		var hits atomic.Int32
		srv := newMockReleaseServer(t, "v1.4.0", []byte("new"), &hits)

		isTerminalWriter = func(w io.Writer) bool { return true }
		updateCheckCachePath = func() (string, error) { return cachePath, nil }
		updateCheckNow = func() time.Time { return now }
		newGramUpdater = func() *selfupdate.GitHubUpdater {
			u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
			u.BaseURL = srv.URL
			u.HTTPClient = srv.Client()
			return u
		}

		var stderr bytes.Buffer
		done := checkUpdateNotice("locate", "v1.0.0", &stderr)
		done()

		if hits.Load() != 1 {
			t.Errorf("HTTP hits = %d, want 1 after corrupt cache", hits.Load())
		}
		want := "Update available: v1.4.0 (run 'gram update' to upgrade)\n"
		if stderr.String() != want {
			t.Errorf("stderr = %q, want %q", stderr.String(), want)
		}
		raw, _ := os.ReadFile(cachePath)
		var got updateCheckCache
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("recreated cache invalid JSON: %v", err)
		}
		if got.LatestVersion != "v1.4.0" {
			t.Errorf("cache latest_version = %q, want v1.4.0", got.LatestVersion)
		}
	})
}

func TestPassiveUpdateNoticeSilentDegradation(t *testing.T) {
	t.Run("http 500 ignored silently", func(t *testing.T) {
		saveUpdateHooks(t)
		tmpDir := t.TempDir()
		cachePath := filepath.Join(tmpDir, ".gramophile_update_check")

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}))
		t.Cleanup(srv.Close)

		isTerminalWriter = func(w io.Writer) bool { return true }
		updateCheckCachePath = func() (string, error) { return cachePath, nil }
		newGramUpdater = func() *selfupdate.GitHubUpdater {
			u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
			u.BaseURL = srv.URL
			u.HTTPClient = srv.Client()
			return u
		}

		var stderr bytes.Buffer
		done := checkUpdateNotice("locate", "v1.0.0", &stderr)
		done()

		if stderr.String() != "" {
			t.Errorf("stderr = %q, want empty on HTTP error", stderr.String())
		}
	})

	t.Run("timeout ignored silently", func(t *testing.T) {
		saveUpdateHooks(t)
		tmpDir := t.TempDir()
		cachePath := filepath.Join(tmpDir, ".gramophile_update_check")

		unblock := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-unblock
		}))
		t.Cleanup(func() {
			close(unblock)
			srv.Close()
		})

		isTerminalWriter = func(w io.Writer) bool { return true }
		updateCheckCachePath = func() (string, error) { return cachePath, nil }
		passiveUpdateTimeout = 50 * time.Millisecond
		newGramUpdater = func() *selfupdate.GitHubUpdater {
			u := selfupdate.NewGitHubUpdater("gram", "gram-cli")
			u.BaseURL = srv.URL
			u.HTTPClient = srv.Client()
			return u
		}

		var stderr bytes.Buffer
		start := time.Now()
		done := checkUpdateNotice("locate", "v1.0.0", &stderr)
		done()

		if elapsed := time.Since(start); elapsed > time.Second {
			t.Errorf("checkUpdateNotice took %v, expected prompt timeout", elapsed)
		}
		if stderr.String() != "" {
			t.Errorf("stderr = %q, want empty on timeout", stderr.String())
		}
	})
}
