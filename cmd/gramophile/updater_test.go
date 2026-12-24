package main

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
	"testing"
)

func TestUpdater_CheckForUpdate_NewerAvailable(t *testing.T) {
	expectedAsset := fmt.Sprintf("gramophile_%s_%s", runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" {
		expectedAsset += ".exe"
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "gramophile-tui" {
			t.Errorf("expected User-Agent gramophile-tui, got %s", r.Header.Get("User-Agent"))
		}
		if r.URL.Path != "/repos/brotherlogic/gramophile/releases/latest" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v1.2.0",
			"assets": []map[string]any{
				{
					"name":                 expectedAsset,
					"browser_download_url": "https://example.com/download/" + expectedAsset,
					"size":                 1024,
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

	updater := &GitHubUpdater{
		BaseURL:    server.URL,
		HTTPClient: server.Client(),
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
	}

	rel, err := updater.CheckForUpdate(context.Background(), "v1.1.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rel == nil {
		t.Fatal("expected update release, got nil")
	}
	if rel.Version != "v1.2.0" {
		t.Errorf("expected version v1.2.0, got %s", rel.Version)
	}
	if rel.AssetName != expectedAsset {
		t.Errorf("expected asset name %s, got %s", expectedAsset, rel.AssetName)
	}
	if rel.DownloadURL != "https://example.com/download/"+expectedAsset {
		t.Errorf("expected download URL https://example.com/download/%s, got %s", expectedAsset, rel.DownloadURL)
	}
	if rel.Size != 1024 {
		t.Errorf("expected size 1024, got %d", rel.Size)
	}
	if rel.ChecksumURL != "https://example.com/download/checksums.txt" {
		t.Errorf("expected checksum URL https://example.com/download/checksums.txt, got %s", rel.ChecksumURL)
	}
}

func TestUpdater_CheckForUpdate_AlreadyLatest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v1.2.0",
			"assets":   []map[string]any{},
		})
	}))
	defer server.Close()

	updater := &GitHubUpdater{
		BaseURL:    server.URL,
		HTTPClient: server.Client(),
	}

	// Test with equal version
	rel, err := updater.CheckForUpdate(context.Background(), "v1.2.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rel != nil {
		t.Fatalf("expected nil when already at latest version, got %+v", rel)
	}

	// Test with newer current version (e.g. ahead of release)
	rel, err = updater.CheckForUpdate(context.Background(), "v1.3.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rel != nil {
		t.Fatalf("expected nil when current version is ahead, got %+v", rel)
	}
}

func TestUpdater_CheckForUpdate_RateLimited(t *testing.T) {
	for _, statusCode := range []int{http.StatusForbidden, http.StatusTooManyRequests} {
		t.Run(fmt.Sprintf("status_%d", statusCode), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "rate limit exceeded", statusCode)
			}))
			defer server.Close()

			updater := &GitHubUpdater{
				BaseURL:    server.URL,
				HTTPClient: server.Client(),
			}

			rel, err := updater.CheckForUpdate(context.Background(), "v1.0.0")
			if err == nil {
				t.Fatalf("expected error on HTTP %d, got nil", statusCode)
			}
			if rel != nil {
				t.Fatalf("expected nil release on rate limit, got %+v", rel)
			}
		})
	}
}

func TestUpdater_DownloadAndApply_Success(t *testing.T) {
	payload := []byte("#!/bin/sh\necho updated\n")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		w.WriteHeader(http.StatusOK)
		w.Write(payload)
	}))
	defer server.Close()

	tempDir := t.TempDir()
	targetPath := filepath.Join(tempDir, "gramophile")
	if err := os.WriteFile(targetPath, []byte("old"), 0755); err != nil {
		t.Fatalf("failed to write initial file: %v", err)
	}

	updater := &GitHubUpdater{
		HTTPClient: server.Client(),
	}

	err := updater.DownloadAndApply(context.Background(), &UpdateRelease{
		DownloadURL: server.URL,
		AssetName:   "gramophile",
	}, targetPath)
	if err != nil {
		t.Fatalf("DownloadAndApply failed: %v", err)
	}

	content, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("failed to read target file: %v", err)
	}
	if string(content) != string(payload) {
		t.Errorf("expected content %q, got %q", string(payload), string(content))
	}

	info, err := os.Stat(targetPath)
	if err != nil {
		t.Fatalf("failed to stat target file: %v", err)
	}
	if info.Mode().Perm() != 0755 {
		t.Errorf("expected permissions 0755, got %v", info.Mode().Perm())
	}
}

func TestUpdater_DownloadAndApply_ReadOnlyDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("read-only directory permissions differ on Windows")
	}

	payload := []byte("new-binary")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		w.Write(payload)
	}))
	defer server.Close()

	tempDir := t.TempDir()
	readOnlyDir := filepath.Join(tempDir, "readonly")
	if err := os.Mkdir(readOnlyDir, 0555); err != nil {
		t.Fatalf("failed to create read-only dir: %v", err)
	}
	defer os.Chmod(readOnlyDir, 0755)

	targetPath := filepath.Join(readOnlyDir, "gramophile")

	updater := &GitHubUpdater{
		HTTPClient: server.Client(),
	}

	err := updater.DownloadAndApply(context.Background(), &UpdateRelease{
		DownloadURL: server.URL,
		AssetName:   "gramophile",
	}, targetPath)
	if err == nil {
		t.Fatal("expected error when downloading into read-only directory, got nil")
	}
}

func TestUpdater_DownloadAndApply_SizeMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.Write([]byte("short"))
	}))
	defer server.Close()

	tempDir := t.TempDir()
	targetPath := filepath.Join(tempDir, "gramophile")

	updater := &GitHubUpdater{
		HTTPClient: server.Client(),
	}

	err := updater.DownloadAndApply(context.Background(), &UpdateRelease{
		DownloadURL: server.URL,
		AssetName:   "gramophile",
	}, targetPath)
	if err == nil {
		t.Fatal("expected error on size mismatch, got nil")
	}
}

func TestUpdater_DownloadAndApply_ChecksumVerification(t *testing.T) {
	payload := []byte("#!/bin/sh\necho verified\n")
	sum := sha256.Sum256(payload)
	validHash := hex.EncodeToString(sum[:])

	t.Run("ValidChecksum", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/binary", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.WriteHeader(http.StatusOK)
			w.Write(payload)
		})
		mux.HandleFunc("/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "%s  gramophile_linux_amd64\n", validHash)
		})
		server := httptest.NewServer(mux)
		defer server.Close()

		tempDir := t.TempDir()
		targetPath := filepath.Join(tempDir, "gramophile")
		if err := os.WriteFile(targetPath, []byte("old"), 0755); err != nil {
			t.Fatalf("failed to write initial file: %v", err)
		}

		updater := NewGitHubUpdater()
		updater.HTTPClient = server.Client()

		err := updater.DownloadAndApply(context.Background(), &UpdateRelease{
			DownloadURL: server.URL + "/binary",
			AssetName:   "gramophile_linux_amd64",
			ChecksumURL: server.URL + "/checksums.txt",
		}, targetPath)
		if err != nil {
			t.Fatalf("expected valid checksum download to succeed, got: %v", err)
		}

		got, err := os.ReadFile(targetPath)
		if err != nil {
			t.Fatalf("failed to read target file: %v", err)
		}
		if string(got) != string(payload) {
			t.Errorf("expected content %q, got %q", string(payload), string(got))
		}
	})

	t.Run("ChecksumMismatch", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/binary", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.WriteHeader(http.StatusOK)
			w.Write(payload)
		})
		mux.HandleFunc("/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "%s  gramophile_linux_amd64\n", strings.Repeat("0", 64))
		})
		server := httptest.NewServer(mux)
		defer server.Close()

		tempDir := t.TempDir()
		targetPath := filepath.Join(tempDir, "gramophile")
		if err := os.WriteFile(targetPath, []byte("old"), 0755); err != nil {
			t.Fatalf("failed to write initial file: %v", err)
		}

		updater := NewGitHubUpdater()
		updater.HTTPClient = server.Client()

		err := updater.DownloadAndApply(context.Background(), &UpdateRelease{
			DownloadURL: server.URL + "/binary",
			AssetName:   "gramophile_linux_amd64",
			ChecksumURL: server.URL + "/checksums.txt",
		}, targetPath)
		if err == nil {
			t.Fatal("expected checksum mismatch error, got nil")
		}
		if !strings.Contains(err.Error(), "checksum mismatch") {
			t.Errorf("expected error mentioning checksum mismatch, got: %v", err)
		}

		got, err := os.ReadFile(targetPath)
		if err != nil {
			t.Fatalf("failed to read target file: %v", err)
		}
		if string(got) != "old" {
			t.Errorf("expected original binary %q to remain intact, got %q", "old", string(got))
		}

		entries, err := os.ReadDir(tempDir)
		if err != nil {
			t.Fatalf("failed to read temp dir: %v", err)
		}
		for _, entry := range entries {
			if strings.Contains(entry.Name(), ".tmp.") {
				t.Errorf("expected temp file to be cleaned up, found %q", entry.Name())
			}
		}
	})
}

func TestUpdater_Restart_CustomFunc(t *testing.T) {
	restarted := false
	updater := &GitHubUpdater{
		restartFunc: func(targetPath string) error {
			restarted = true
			return nil
		},
	}
	err := updater.Restart("/some/path")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !restarted {
		t.Fatal("expected restartFunc to be called")
	}
}
