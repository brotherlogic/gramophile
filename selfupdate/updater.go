package selfupdate

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	defaultBaseURL     = "https://api.github.com"
	maxChecksumsBytes  = 1 << 20 // 1 MiB
	releaseCheckTimeout = 10 * time.Second
)

// Release describes a newer GitHub Release asset available for self-updating.
type Release struct {
	Version     string
	DownloadURL string
	AssetName   string
	Size        int64
	ChecksumURL string
}

type gitHubRelease struct {
	TagName string        `json:"tag_name"`
	Assets  []gitHubAsset `json:"assets"`
}

type gitHubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// GitHubUpdater checks GitHub Releases, verifies downloads with SHA-256, and
// replaces the running binary across Linux, macOS, and Windows.
type GitHubUpdater struct {
	BinaryName  string
	UserAgent   string
	BaseURL     string
	HTTPClient  *http.Client
	GOOS        string
	GOARCH      string
	RestartFunc func(targetPath string) error
}

// NewGitHubUpdater returns a GitHubUpdater configured for the given binary
// name and HTTP User-Agent header.
func NewGitHubUpdater(binaryName, userAgent string) *GitHubUpdater {
	return &GitHubUpdater{
		BinaryName: binaryName,
		UserAgent:  userAgent,
		BaseURL:    defaultBaseURL,
		HTTPClient: &http.Client{
			Timeout: 60 * time.Second,
		},
		GOOS:   runtime.GOOS,
		GOARCH: runtime.GOARCH,
	}
}

func (u *GitHubUpdater) getBaseURL() string {
	if u.BaseURL != "" {
		return strings.TrimSuffix(u.BaseURL, "/")
	}
	return defaultBaseURL
}

func (u *GitHubUpdater) getHTTPClient() *http.Client {
	if u.HTTPClient != nil {
		return u.HTTPClient
	}
	return &http.Client{
		Timeout: 60 * time.Second,
	}
}

func (u *GitHubUpdater) getGOOS() string {
	if u.GOOS != "" {
		return u.GOOS
	}
	return runtime.GOOS
}

func (u *GitHubUpdater) getGOARCH() string {
	if u.GOARCH != "" {
		return u.GOARCH
	}
	return runtime.GOARCH
}

func (u *GitHubUpdater) setUserAgent(req *http.Request) {
	if u.UserAgent != "" {
		req.Header.Set("User-Agent", u.UserAgent)
	}
}

// CheckForUpdate queries the latest GitHub Release for brotherlogic/gramophile
// and returns the matching platform asset if it is newer than currentVersion.
// Returns (nil, nil) when currentVersion is already equal to or newer than the
// latest release.
func (u *GitHubUpdater) CheckForUpdate(ctx context.Context, currentVersion string) (*Release, error) {
	binaryName := strings.TrimSpace(u.BinaryName)
	if binaryName == "" {
		return nil, fmt.Errorf("binary name must not be empty")
	}

	ctx, cancel := context.WithTimeout(ctx, releaseCheckTimeout)
	defer cancel()

	url := fmt.Sprintf("%s/repos/brotherlogic/gramophile/releases/latest", u.getBaseURL())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create update request: %w", err)
	}
	u.setUserAgent(req)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := u.getHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to check for updates: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github api returned status %d", resp.StatusCode)
	}

	var release gitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, fmt.Errorf("failed to decode release response: %w", err)
	}

	latestVersion := normalizeSemver(release.TagName)
	if !semver.IsValid(latestVersion) {
		return nil, fmt.Errorf("release tag %q is not valid semver", release.TagName)
	}

	if strings.TrimSpace(currentVersion) != "" {
		normCurrent := normalizeSemver(currentVersion)
		if semver.IsValid(normCurrent) && semver.Compare(latestVersion, normCurrent) <= 0 {
			return nil, nil
		}
	}

	goos := u.getGOOS()
	goarch := u.getGOARCH()
	expectedAssetName := fmt.Sprintf("%s_%s_%s", binaryName, goos, goarch)
	if goos == "windows" {
		expectedAssetName += ".exe"
	}

	var matched *gitHubAsset
	var checksumURL string
	for i := range release.Assets {
		asset := &release.Assets[i]
		switch asset.Name {
		case expectedAssetName:
			matched = asset
		case "checksums.txt":
			checksumURL = asset.BrowserDownloadURL
		}
	}

	if matched == nil {
		return nil, fmt.Errorf("no asset matching %s found for release %s", expectedAssetName, latestVersion)
	}

	return &Release{
		Version:     latestVersion,
		DownloadURL: matched.BrowserDownloadURL,
		AssetName:   matched.Name,
		Size:        matched.Size,
		ChecksumURL: checksumURL,
	}, nil
}

// DownloadAndApply downloads release, optionally verifies its SHA-256 checksum
// against release.ChecksumURL, and replaces targetPath (or the current
// executable when targetPath is empty).
func (u *GitHubUpdater) DownloadAndApply(ctx context.Context, release *Release, targetPath string) error {
	if release == nil || strings.TrimSpace(release.DownloadURL) == "" {
		return fmt.Errorf("release download URL must not be empty")
	}

	var err error
	if targetPath == "" {
		targetPath, err = os.Executable()
		if err != nil {
			return fmt.Errorf("failed to determine executable path: %w", err)
		}
		targetPath, err = filepath.EvalSymlinks(targetPath)
		if err != nil {
			return fmt.Errorf("failed to resolve symlink for executable: %w", err)
		}
	}

	dir := filepath.Dir(targetPath)
	filename := filepath.Base(targetPath)

	// Probe write permissions before downloading.
	probeFile, err := os.CreateTemp(dir, fmt.Sprintf(".perm_check_%d_*", os.Getpid()))
	if err != nil {
		return fmt.Errorf("target directory is not writable: %w", err)
	}
	probeName := probeFile.Name()
	probeFile.Close()
	_ = os.Remove(probeName)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, release.DownloadURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create download request: %w", err)
	}
	u.setUserAgent(req)

	resp, err := u.getHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to download release binary: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d while downloading update", resp.StatusCode)
	}

	tmpPath := filepath.Join(dir, fmt.Sprintf(".%s.tmp.%d", filename, os.Getpid()))
	tmpFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return fmt.Errorf("failed to create temporary file: %w", err)
	}

	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmpFile, hasher), resp.Body)
	closeErr := tmpFile.Close()
	if err != nil {
		return fmt.Errorf("failed to write update binary: %w", err)
	}
	if closeErr != nil {
		return fmt.Errorf("failed to close temporary file: %w", closeErr)
	}

	if resp.ContentLength > 0 && n != resp.ContentLength {
		return fmt.Errorf("download size mismatch: got %d bytes, expected %d", n, resp.ContentLength)
	}

	if release.ChecksumURL != "" {
		expected, err := u.fetchExpectedChecksum(ctx, release.ChecksumURL, release.AssetName)
		if err != nil {
			return err
		}
		actual := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(actual, expected) {
			return fmt.Errorf("checksum mismatch for %s: got %s, expected %s", release.AssetName, actual, expected)
		}
	}

	if err := replaceBinary(tmpPath, targetPath); err != nil {
		return err
	}

	success = true
	return nil
}

func (u *GitHubUpdater) fetchExpectedChecksum(ctx context.Context, checksumURL, assetName string) (string, error) {
	if strings.TrimSpace(assetName) == "" {
		return "", fmt.Errorf("asset name must not be empty when verifying checksums")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create checksum request: %w", err)
	}
	u.setUserAgent(req)

	resp, err := u.getHTTPClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to download checksums: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %d while downloading checksums", resp.StatusCode)
	}

	scanner := bufio.NewScanner(io.LimitReader(resp.Body, maxChecksumsBytes))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		hash := fields[0]
		name := strings.TrimPrefix(fields[1], "*")
		normalizedName := strings.ReplaceAll(name, `\`, "/")
		if name == assetName || path.Base(normalizedName) == assetName {
			if len(hash) != sha256.Size*2 {
				return "", fmt.Errorf("invalid sha256 digest length for %s", assetName)
			}
			if _, err := hex.DecodeString(hash); err != nil {
				return "", fmt.Errorf("invalid sha256 digest for %s: %w", assetName, err)
			}
			return strings.ToLower(hash), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("failed to read checksums: %w", err)
	}

	return "", fmt.Errorf("checksum entry for %s not found in checksums.txt", assetName)
}

func replaceBinaryRenameAside(tmpPath, targetPath string) error {
	oldPath := targetPath + ".old"
	_ = os.Remove(oldPath)

	movedOld := false
	if _, err := os.Stat(targetPath); err == nil {
		if err := os.Rename(targetPath, oldPath); err != nil {
			return fmt.Errorf("failed to move existing binary aside: %w", err)
		}
		movedOld = true
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("failed to stat existing binary: %w", err)
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		if movedOld {
			_ = os.Rename(oldPath, targetPath)
		}
		return fmt.Errorf("failed to replace binary: %w", err)
	}
	return nil
}

// CleanupOldBinary performs a best-effort removal of a leftover
// <targetPath>.old binary created by a prior Windows self-update.
func CleanupOldBinary(targetPath string) {
	if targetPath == "" {
		exe, err := os.Executable()
		if err != nil {
			return
		}
		resolved, err := filepath.EvalSymlinks(exe)
		if err != nil {
			return
		}
		targetPath = resolved
	}
	_ = os.Remove(targetPath + ".old")
}

// Restart re-executes the updated binary at targetPath (or the current
// executable when targetPath is empty), delegating to RestartFunc when set.
func (u *GitHubUpdater) Restart(targetPath string) error {
	if u.RestartFunc != nil {
		return u.RestartFunc(targetPath)
	}
	if targetPath == "" {
		var err error
		targetPath, err = os.Executable()
		if err != nil {
			return fmt.Errorf("failed to determine executable path: %w", err)
		}
	}
	return restartBinary(targetPath)
}
