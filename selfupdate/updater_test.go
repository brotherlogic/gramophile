package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func expectedAssetName(binaryName, goos, goarch string) string {
	name := fmt.Sprintf("%s_%s_%s", binaryName, goos, goarch)
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

func assertNoLeftoverTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("failed to read dir %s: %v", dir, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.Contains(name, ".tmp.") || strings.HasPrefix(name, ".perm_check_") {
			t.Errorf("unexpected leftover temp file in %s: %s", dir, name)
		}
	}
}

func TestCheckForUpdate_SemverComparison(t *testing.T) {
	asset := expectedAssetName("gramophile", runtime.GOOS, runtime.GOARCH)

	t.Run("NewerAvailableWithChecksumsAfterAsset", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/repos/brotherlogic/gramophile/releases/latest" {
				http.NotFound(w, r)
				return
			}
			if got := r.Header.Get("User-Agent"); got != "gramophile-tui" {
				t.Errorf("expected User-Agent %q, got %q", "gramophile-tui", got)
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v1.2.0",
				"assets": []map[string]any{
					{
						"name":                 asset,
						"browser_download_url": "https://example.com/download/" + asset,
						"size":                 2048,
					},
					{
						"name":                 "checksums.txt",
						"browser_download_url": "https://example.com/download/checksums.txt",
						"size":                 128,
					},
				},
			})
		}))
		defer server.Close()

		u := NewGitHubUpdater("gramophile", "gramophile-tui")
		u.BaseURL = server.URL
		u.HTTPClient = server.Client()

		rel, err := u.CheckForUpdate(context.Background(), "v1.1.0")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rel == nil {
			t.Fatal("expected release, got nil")
		}
		if rel.Version != "v1.2.0" {
			t.Errorf("Version = %q, want %q", rel.Version, "v1.2.0")
		}
		if rel.AssetName != asset {
			t.Errorf("AssetName = %q, want %q", rel.AssetName, asset)
		}
		if rel.DownloadURL != "https://example.com/download/"+asset {
			t.Errorf("DownloadURL = %q, want %q", rel.DownloadURL, "https://example.com/download/"+asset)
		}
		if rel.Size != 2048 {
			t.Errorf("Size = %d, want %d", rel.Size, 2048)
		}
		if rel.ChecksumURL != "https://example.com/download/checksums.txt" {
			t.Errorf("ChecksumURL = %q, want %q", rel.ChecksumURL, "https://example.com/download/checksums.txt")
		}
	})

	t.Run("NewerAvailableWithChecksumsBeforeAsset", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v1.2.0",
				"assets": []map[string]any{
					{
						"name":                 "checksums.txt",
						"browser_download_url": "https://example.com/download/checksums.txt",
						"size":                 128,
					},
					{
						"name":                 asset,
						"browser_download_url": "https://example.com/download/" + asset,
						"size":                 1024,
					},
				},
			})
		}))
		defer server.Close()

		u := NewGitHubUpdater("gramophile", "gramophile-tui")
		u.BaseURL = server.URL
		u.HTTPClient = server.Client()

		rel, err := u.CheckForUpdate(context.Background(), "v1.0.0")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rel == nil {
			t.Fatal("expected release, got nil")
		}
		if rel.ChecksumURL != "https://example.com/download/checksums.txt" {
			t.Errorf("ChecksumURL = %q, want %q", rel.ChecksumURL, "https://example.com/download/checksums.txt")
		}
	})

	t.Run("NewerAvailableWithoutChecksums", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v1.2.0",
				"assets": []map[string]any{
					{
						"name":                 asset,
						"browser_download_url": "https://example.com/download/" + asset,
						"size":                 512,
					},
				},
			})
		}))
		defer server.Close()

		u := NewGitHubUpdater("gramophile", "gramophile-tui")
		u.BaseURL = server.URL
		u.HTTPClient = server.Client()

		rel, err := u.CheckForUpdate(context.Background(), "v1.0.0")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rel == nil {
			t.Fatal("expected release, got nil")
		}
		if rel.ChecksumURL != "" {
			t.Errorf("expected empty ChecksumURL, got %q", rel.ChecksumURL)
		}
	})

	t.Run("EqualOrNewerCurrentVersion", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v1.2.0",
				"assets":   []map[string]any{},
			})
		}))
		defer server.Close()

		u := NewGitHubUpdater("gramophile", "gramophile-tui")
		u.BaseURL = server.URL
		u.HTTPClient = server.Client()

		for _, current := range []string{"v1.2.0", "1.2.0", "v1.3.0"} {
			rel, err := u.CheckForUpdate(context.Background(), current)
			if err != nil {
				t.Errorf("CheckForUpdate(%q) unexpected error: %v", current, err)
			}
			if rel != nil {
				t.Errorf("CheckForUpdate(%q) = %+v, want nil", current, rel)
			}
		}
	})

	t.Run("InvalidReleaseTag", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "not-a-version",
				"assets":   []map[string]any{},
			})
		}))
		defer server.Close()

		u := NewGitHubUpdater("gramophile", "gramophile-tui")
		u.BaseURL = server.URL
		u.HTTPClient = server.Client()

		rel, err := u.CheckForUpdate(context.Background(), "v1.0.0")
		if err == nil {
			t.Fatal("expected error for invalid release tag, got nil")
		}
		if rel != nil {
			t.Errorf("expected nil release, got %+v", rel)
		}
	})

	t.Run("EmptyBinaryName", func(t *testing.T) {
		u := NewGitHubUpdater("", "test-agent")
		rel, err := u.CheckForUpdate(context.Background(), "v1.0.0")
		if err == nil {
			t.Fatal("expected error for empty BinaryName, got nil")
		}
		if rel != nil {
			t.Errorf("expected nil release, got %+v", rel)
		}
	})
}

func TestCheckForUpdate_AssetMatching(t *testing.T) {
	binaries := []string{"gramophile", "gram"}
	platforms := []struct {
		goos   string
		goarch string
	}{
		{"linux", "amd64"},
		{"linux", "arm64"},
		{"darwin", "amd64"},
		{"darwin", "arm64"},
		{"windows", "amd64"},
		{"windows", "arm64"},
	}

	var assets []map[string]any
	for _, bin := range binaries {
		for _, p := range platforms {
			name := expectedAssetName(bin, p.goos, p.goarch)
			assets = append(assets, map[string]any{
				"name":                 name,
				"browser_download_url": "https://example.com/" + name,
				"size":                 100,
			})
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v2.0.0",
			"assets":   assets,
		})
	}))
	defer server.Close()

	for _, bin := range binaries {
		for _, p := range platforms {
			name := fmt.Sprintf("%s_%s_%s", bin, p.goos, p.goarch)
			t.Run(name, func(t *testing.T) {
				u := NewGitHubUpdater(bin, bin+"-agent")
				u.BaseURL = server.URL
				u.HTTPClient = server.Client()
				u.GOOS = p.goos
				u.GOARCH = p.goarch

				want := expectedAssetName(bin, p.goos, p.goarch)
				rel, err := u.CheckForUpdate(context.Background(), "v1.0.0")
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if rel == nil {
					t.Fatal("expected release, got nil")
				}
				if rel.AssetName != want {
					t.Errorf("AssetName = %q, want %q", rel.AssetName, want)
				}
			})
		}
	}

	t.Run("MissingAsset", func(t *testing.T) {
		u := NewGitHubUpdater("gram", "gram-cli")
		u.BaseURL = server.URL
		u.HTTPClient = server.Client()
		u.GOOS = "freebsd"
		u.GOARCH = "riscv64"

		rel, err := u.CheckForUpdate(context.Background(), "v1.0.0")
		if err == nil {
			t.Fatal("expected error for missing asset, got nil")
		}
		if !strings.Contains(err.Error(), "gram_freebsd_riscv64") {
			t.Errorf("error %q should mention expected asset name", err.Error())
		}
		if rel != nil {
			t.Errorf("expected nil release, got %+v", rel)
		}
	})
}

func TestCheckForUpdate_HTTPErrors(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(fmt.Sprintf("status_%d", code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "error", code)
			}))
			defer server.Close()

			u := NewGitHubUpdater("gramophile", "gramophile-tui")
			u.BaseURL = server.URL
			u.HTTPClient = server.Client()

			rel, err := u.CheckForUpdate(context.Background(), "v1.0.0")
			if err == nil {
				t.Fatalf("expected error on HTTP %d, got nil", code)
			}
			if rel != nil {
				t.Errorf("expected nil release, got %+v", rel)
			}
		})
	}

	t.Run("OfflineServer", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		url := server.URL
		client := server.Client()
		server.Close()

		u := NewGitHubUpdater("gramophile", "gramophile-tui")
		u.BaseURL = url
		u.HTTPClient = client

		rel, err := u.CheckForUpdate(context.Background(), "v1.0.0")
		if err == nil {
			t.Fatal("expected error for closed server, got nil")
		}
		if rel != nil {
			t.Errorf("expected nil release, got %+v", rel)
		}
	})
}

func TestDownloadAndApply_ChecksumPass(t *testing.T) {
	payload := []byte("#!/bin/sh\necho updated binary\n")
	digest := sha256Hex(payload)
	asset := expectedAssetName("gram", runtime.GOOS, runtime.GOARCH)

	formats := []struct {
		name string
		line string
	}{
		{"StandardDoubleSpace", fmt.Sprintf("%s  %s\n", digest, asset)},
		{"BinaryStar", fmt.Sprintf("%s *%s\n", digest, asset)},
		{"DistPrefix", fmt.Sprintf("%s  dist/%s\n", strings.ToUpper(digest), asset)},
	}

	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/bin":
					w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
					w.Write(payload)
				case "/checksums.txt":
					fmt.Fprintf(w, "%s  unrelated_file\n%s", strings.Repeat("0", 64), tc.line)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			dir := t.TempDir()
			targetPath := filepath.Join(dir, "gram")
			if err := os.WriteFile(targetPath, []byte("old-binary"), 0755); err != nil {
				t.Fatalf("failed to seed target: %v", err)
			}

			u := NewGitHubUpdater("gram", "gram-cli")
			u.HTTPClient = server.Client()

			rel := &Release{
				Version:     "v1.2.0",
				DownloadURL: server.URL + "/bin",
				AssetName:   asset,
				Size:        int64(len(payload)),
				ChecksumURL: server.URL + "/checksums.txt",
			}

			if err := u.DownloadAndApply(context.Background(), rel, targetPath); err != nil {
				t.Fatalf("DownloadAndApply failed: %v", err)
			}

			got, err := os.ReadFile(targetPath)
			if err != nil {
				t.Fatalf("failed to read target: %v", err)
			}
			if string(got) != string(payload) {
				t.Errorf("content = %q, want %q", got, payload)
			}
			if runtime.GOOS != "windows" {
				info, err := os.Stat(targetPath)
				if err != nil {
					t.Fatalf("failed to stat target: %v", err)
				}
				if info.Mode().Perm() != 0755 {
					t.Errorf("perm = %v, want 0755", info.Mode().Perm())
				}
			}
			assertNoLeftoverTempFiles(t, dir)
		})
	}
}

func TestDownloadAndApply_ChecksumMismatch(t *testing.T) {
	payload := []byte("new-binary-payload")
	asset := "gram_linux_amd64"
	wrongDigest := strings.Repeat("a", 64)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bin":
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.Write(payload)
		case "/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n", wrongDigest, asset)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	targetPath := filepath.Join(dir, "gram")
	original := []byte("original-binary")
	if err := os.WriteFile(targetPath, original, 0755); err != nil {
		t.Fatalf("failed to seed target: %v", err)
	}

	u := NewGitHubUpdater("gram", "gram-cli")
	u.HTTPClient = server.Client()

	rel := &Release{
		Version:     "v1.2.0",
		DownloadURL: server.URL + "/bin",
		AssetName:   asset,
		Size:        int64(len(payload)),
		ChecksumURL: server.URL + "/checksums.txt",
	}

	err := u.DownloadAndApply(context.Background(), rel, targetPath)
	if err == nil {
		t.Fatal("expected error on checksum mismatch, got nil")
	}

	got, readErr := os.ReadFile(targetPath)
	if readErr != nil {
		t.Fatalf("failed to read target: %v", readErr)
	}
	if string(got) != string(original) {
		t.Errorf("original binary modified: got %q, want %q", got, original)
	}
	assertNoLeftoverTempFiles(t, dir)
}

func TestDownloadAndApply_ChecksumMissingEntryAndHTTPError(t *testing.T) {
	payload := []byte("new-binary-payload")

	tests := []struct {
		name           string
		checksumStatus int
		checksumBody   string
	}{
		{"MissingEntry", http.StatusOK, fmt.Sprintf("%s  other_asset\n", sha256Hex(payload))},
		{"Checksum404", http.StatusNotFound, "not found"},
		{"Checksum500", http.StatusInternalServerError, "server error"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/bin":
					w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
					w.Write(payload)
				case "/checksums.txt":
					w.WriteHeader(tc.checksumStatus)
					w.Write([]byte(tc.checksumBody))
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			dir := t.TempDir()
			targetPath := filepath.Join(dir, "gram")
			original := []byte("keep-me")
			if err := os.WriteFile(targetPath, original, 0755); err != nil {
				t.Fatalf("failed to seed target: %v", err)
			}

			u := NewGitHubUpdater("gram", "gram-cli")
			u.HTTPClient = server.Client()

			rel := &Release{
				Version:     "v1.2.0",
				DownloadURL: server.URL + "/bin",
				AssetName:   "gram_linux_amd64",
				Size:        int64(len(payload)),
				ChecksumURL: server.URL + "/checksums.txt",
			}

			if err := u.DownloadAndApply(context.Background(), rel, targetPath); err == nil {
				t.Fatal("expected error, got nil")
			}

			got, err := os.ReadFile(targetPath)
			if err != nil {
				t.Fatalf("failed to read target: %v", err)
			}
			if string(got) != string(original) {
				t.Errorf("original binary modified: got %q, want %q", got, original)
			}
			assertNoLeftoverTempFiles(t, dir)
		})
	}
}

func TestDownloadAndApply_NoChecksumURL(t *testing.T) {
	payload := []byte("binary-without-checksum")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		w.Write(payload)
	}))
	defer server.Close()

	dir := t.TempDir()
	targetPath := filepath.Join(dir, "gramophile")
	if err := os.WriteFile(targetPath, []byte("old"), 0755); err != nil {
		t.Fatalf("failed to seed target: %v", err)
	}

	u := NewGitHubUpdater("gramophile", "gramophile-tui")
	u.HTTPClient = server.Client()

	rel := &Release{
		Version:     "v1.2.0",
		DownloadURL: server.URL,
		AssetName:   "gramophile_linux_amd64",
		Size:        int64(len(payload)),
	}

	if err := u.DownloadAndApply(context.Background(), rel, targetPath); err != nil {
		t.Fatalf("DownloadAndApply failed: %v", err)
	}

	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("failed to read target: %v", err)
	}
	if string(got) != string(payload) {
		t.Errorf("content = %q, want %q", got, payload)
	}
	assertNoLeftoverTempFiles(t, dir)
}

func TestDownloadAndApply_TruncatedDownload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.Write([]byte("short"))
	}))
	defer server.Close()

	dir := t.TempDir()
	targetPath := filepath.Join(dir, "gramophile")
	original := []byte("original-content")
	if err := os.WriteFile(targetPath, original, 0755); err != nil {
		t.Fatalf("failed to seed target: %v", err)
	}

	u := NewGitHubUpdater("gramophile", "gramophile-tui")
	u.HTTPClient = server.Client()

	rel := &Release{
		Version:     "v1.2.0",
		DownloadURL: server.URL,
		AssetName:   "gramophile_linux_amd64",
		Size:        100,
	}

	if err := u.DownloadAndApply(context.Background(), rel, targetPath); err == nil {
		t.Fatal("expected error on truncated download, got nil")
	}

	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("failed to read target: %v", err)
	}
	if string(got) != string(original) {
		t.Errorf("original binary modified: got %q, want %q", got, original)
	}
	assertNoLeftoverTempFiles(t, dir)
}

func TestDownloadAndApply_ReadOnlyDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("read-only directory permissions differ on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses read-only directory checks")
	}

	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("binary"))
	}))
	defer server.Close()

	tempDir := t.TempDir()
	roDir := filepath.Join(tempDir, "readonly")
	if err := os.Mkdir(roDir, 0555); err != nil {
		t.Fatalf("failed to create readonly dir: %v", err)
	}
	defer os.Chmod(roDir, 0755)

	u := NewGitHubUpdater("gramophile", "gramophile-tui")
	u.HTTPClient = server.Client()

	rel := &Release{
		Version:     "v1.2.0",
		DownloadURL: server.URL,
		AssetName:   "gramophile_linux_amd64",
	}

	err := u.DownloadAndApply(context.Background(), rel, filepath.Join(roDir, "gramophile"))
	if err == nil {
		t.Fatal("expected error for read-only dir, got nil")
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("expected HTTP server not to be called before permission probe failed, got %d calls", got)
	}
}

func TestDownloadAndApply_HTTPError(t *testing.T) {
	for _, code := range []int{http.StatusNotFound, http.StatusInternalServerError} {
		t.Run(fmt.Sprintf("status_%d", code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "download error", code)
			}))
			defer server.Close()

			dir := t.TempDir()
			targetPath := filepath.Join(dir, "gramophile")
			original := []byte("original")
			if err := os.WriteFile(targetPath, original, 0755); err != nil {
				t.Fatalf("failed to seed target: %v", err)
			}

			u := NewGitHubUpdater("gramophile", "gramophile-tui")
			u.HTTPClient = server.Client()

			rel := &Release{
				Version:     "v1.2.0",
				DownloadURL: server.URL,
				AssetName:   "gramophile_linux_amd64",
			}

			if err := u.DownloadAndApply(context.Background(), rel, targetPath); err == nil {
				t.Fatalf("expected error on HTTP %d, got nil", code)
			}
			got, err := os.ReadFile(targetPath)
			if err != nil {
				t.Fatalf("failed to read target: %v", err)
			}
			if string(got) != string(original) {
				t.Errorf("original binary modified: got %q, want %q", got, original)
			}
			assertNoLeftoverTempFiles(t, dir)
		})
	}

	t.Run("OfflineServer", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		url := server.URL
		client := server.Client()
		server.Close()

		dir := t.TempDir()
		targetPath := filepath.Join(dir, "gramophile")
		original := []byte("original")
		if err := os.WriteFile(targetPath, original, 0755); err != nil {
			t.Fatalf("failed to seed target: %v", err)
		}

		u := NewGitHubUpdater("gramophile", "gramophile-tui")
		u.HTTPClient = client

		rel := &Release{
			Version:     "v1.2.0",
			DownloadURL: url,
			AssetName:   "gramophile_linux_amd64",
		}

		if err := u.DownloadAndApply(context.Background(), rel, targetPath); err == nil {
			t.Fatal("expected error for closed server, got nil")
		}
		got, err := os.ReadFile(targetPath)
		if err != nil {
			t.Fatalf("failed to read target: %v", err)
		}
		if string(got) != string(original) {
			t.Errorf("original binary modified: got %q, want %q", got, original)
		}
		assertNoLeftoverTempFiles(t, dir)
	})
}

func TestDownloadAndApply_NilOrEmptyRelease(t *testing.T) {
	dir := t.TempDir()
	targetPath := filepath.Join(dir, "gramophile")
	u := NewGitHubUpdater("gramophile", "gramophile-tui")

	if err := u.DownloadAndApply(context.Background(), nil, targetPath); err == nil {
		t.Error("expected error for nil release, got nil")
	}
	if err := u.DownloadAndApply(context.Background(), &Release{}, targetPath); err == nil {
		t.Error("expected error for empty DownloadURL, got nil")
	}
}

func TestReplaceBinaryRenameAside(t *testing.T) {
	t.Run("ExistingTargetMovedToOld", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "app.exe")
		tmp := filepath.Join(dir, ".app.exe.tmp")
		if err := os.WriteFile(target, []byte("old-bin"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tmp, []byte("new-bin"), 0755); err != nil {
			t.Fatal(err)
		}

		if err := replaceBinaryRenameAside(tmp, target); err != nil {
			t.Fatalf("replaceBinaryRenameAside failed: %v", err)
		}

		gotTarget, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("failed to read target: %v", err)
		}
		if string(gotTarget) != "new-bin" {
			t.Errorf("target = %q, want %q", gotTarget, "new-bin")
		}
		gotOld, err := os.ReadFile(target + ".old")
		if err != nil {
			t.Fatalf("failed to read .old: %v", err)
		}
		if string(gotOld) != "old-bin" {
			t.Errorf("old = %q, want %q", gotOld, "old-bin")
		}
	})

	t.Run("ReplacesStaleOldFile", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "app.exe")
		tmp := filepath.Join(dir, ".app.exe.tmp")
		if err := os.WriteFile(target+".old", []byte("stale-old"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("current-bin"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tmp, []byte("next-bin"), 0755); err != nil {
			t.Fatal(err)
		}

		if err := replaceBinaryRenameAside(tmp, target); err != nil {
			t.Fatalf("replaceBinaryRenameAside failed: %v", err)
		}

		gotTarget, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotTarget) != "next-bin" {
			t.Errorf("target = %q, want %q", gotTarget, "next-bin")
		}
		gotOld, err := os.ReadFile(target + ".old")
		if err != nil {
			t.Fatal(err)
		}
		if string(gotOld) != "current-bin" {
			t.Errorf("old = %q, want %q", gotOld, "current-bin")
		}
	})

	t.Run("NonExistentTarget", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "app.exe")
		tmp := filepath.Join(dir, ".app.exe.tmp")
		if err := os.WriteFile(tmp, []byte("fresh-bin"), 0755); err != nil {
			t.Fatal(err)
		}

		if err := replaceBinaryRenameAside(tmp, target); err != nil {
			t.Fatalf("replaceBinaryRenameAside failed: %v", err)
		}

		gotTarget, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotTarget) != "fresh-bin" {
			t.Errorf("target = %q, want %q", gotTarget, "fresh-bin")
		}
	})

	t.Run("RollbackOnSecondRenameFailure", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "app.exe")
		missingTmp := filepath.Join(dir, "does-not-exist.tmp")
		if err := os.WriteFile(target, []byte("safe-bin"), 0755); err != nil {
			t.Fatal(err)
		}

		if err := replaceBinaryRenameAside(missingTmp, target); err == nil {
			t.Fatal("expected error when tmpPath does not exist, got nil")
		}

		gotTarget, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("target should have been restored: %v", err)
		}
		if string(gotTarget) != "safe-bin" {
			t.Errorf("restored target = %q, want %q", gotTarget, "safe-bin")
		}
		if _, err := os.Stat(target + ".old"); !os.IsNotExist(err) {
			t.Errorf("expected .old to be renamed back, stat err = %v", err)
		}
	})
}

func TestCleanupOldBinary(t *testing.T) {
	t.Run("RemovesOldFilePreservingTarget", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "gram.exe")
		oldFile := target + ".old"
		if err := os.WriteFile(target, []byte("current"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(oldFile, []byte("previous"), 0755); err != nil {
			t.Fatal(err)
		}

		CleanupOldBinary(target)

		if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
			t.Errorf("expected %s to be removed, stat err = %v", oldFile, err)
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("target should remain intact: %v", err)
		}
		if string(got) != "current" {
			t.Errorf("target = %q, want %q", got, "current")
		}
	})

	t.Run("MissingOldFileIsNoOp", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "gram.exe")
		CleanupOldBinary(target)
	})
}

func TestRestart_CustomHook(t *testing.T) {
	var calledWith string
	u := NewGitHubUpdater("gram", "gram-cli")
	u.RestartFunc = func(targetPath string) error {
		calledWith = targetPath
		return nil
	}

	if err := u.Restart("/usr/local/bin/gram"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calledWith != "/usr/local/bin/gram" {
		t.Errorf("RestartFunc called with %q, want %q", calledWith, "/usr/local/bin/gram")
	}
}
