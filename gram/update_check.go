package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/brotherlogic/gramophile/selfupdate"
	"golang.org/x/mod/semver"
)

const (
	updateCheckTTL       = 24 * time.Hour
	updateCheckCacheFile = ".gramophile_update_check"
)

var (
	updateCheckNow       = time.Now
	passiveUpdateTimeout = 1500 * time.Millisecond
	updateCheckCachePath = defaultUpdateCheckCachePath
)

type updateCheckCache struct {
	CheckedAt     time.Time `json:"checked_at"`
	LatestVersion string    `json:"latest_version"`
}

func defaultUpdateCheckCachePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, updateCheckCacheFile), nil
}

func readUpdateCheckCache() (updateCheckCache, error) {
	path, err := updateCheckCachePath()
	if err != nil {
		return updateCheckCache{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return updateCheckCache{}, err
	}
	var c updateCheckCache
	if err := json.Unmarshal(data, &c); err != nil {
		return updateCheckCache{}, err
	}
	return c, nil
}

func writeUpdateCheckCache(c updateCheckCache) error {
	path, err := updateCheckCachePath()
	if err != nil {
		return err
	}
	return writeUpdateCheckCacheTo(path, c)
}

func writeUpdateCheckCacheTo(path string, c updateCheckCache) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".gramophile_update_check.tmp.*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := os.Chmod(tmpPath, 0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	success = true
	return nil
}

func normalizeVersionTag(v string) string {
	v = strings.TrimSpace(v)
	if v != "" && !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return v
}

func isNewerVersion(latest, current string) bool {
	normLatest := normalizeVersionTag(latest)
	normCurrent := normalizeVersionTag(current)
	if !semver.IsValid(normLatest) || !semver.IsValid(normCurrent) {
		return false
	}
	return semver.Compare(normLatest, normCurrent) > 0
}

// checkUpdateNotice starts a non-disruptive passive update check when running
// a released build on an interactive stderr TTY for a command other than
// update, help, or version. The returned function emits a single-line notice
// to stderr after the main command finishes if a newer version is available.
func checkUpdateNotice(cmd, currentVersion string, stderr io.Writer) func() {
	if selfupdate.IsDevVersion(currentVersion) || !isTerminalWriter(stderr) {
		return func() {}
	}
	if cmd == "" || cmd == "update" || isHelpFlag(cmd) || isVersionFlag(cmd) {
		return func() {}
	}

	now := updateCheckNow()
	if cache, err := readUpdateCheckCache(); err == nil && !cache.CheckedAt.IsZero() {
		age := now.Sub(cache.CheckedAt)
		if age >= 0 && age < updateCheckTTL {
			latest := normalizeVersionTag(cache.LatestVersion)
			return func() {
				if isNewerVersion(latest, currentVersion) {
					fmt.Fprintf(stderr, "Update available: %s (run 'gram update' to upgrade)\n", latest)
				}
			}
		}
	}

	updater := newGramUpdater()
	cachePath, cachePathErr := updateCheckCachePath()
	nowFn := updateCheckNow
	timeout := passiveUpdateTimeout

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	done := make(chan string, 1)

	go func() {
		defer close(done)
		release, err := updater.CheckForUpdate(ctx, currentVersion)
		if err != nil {
			return
		}
		latest := normalizeVersionTag(currentVersion)
		if release != nil {
			latest = normalizeVersionTag(release.Version)
		}
		if cachePathErr == nil {
			_ = writeUpdateCheckCacheTo(cachePath, updateCheckCache{
				CheckedAt:     nowFn().UTC(),
				LatestVersion: latest,
			})
		}
		if release != nil && isNewerVersion(release.Version, currentVersion) {
			done <- latest
		}
	}()

	return func() {
		defer cancel()
		select {
		case latest := <-done:
			if latest != "" {
				fmt.Fprintf(stderr, "Update available: %s (run 'gram update' to upgrade)\n", latest)
			}
		case <-ctx.Done():
		}
	}
}
