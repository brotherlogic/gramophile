package main

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/brotherlogic/gramophile/selfupdate"
)

func TestNoInsecureDialInTUI(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob failed: %v", err)
	}

	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("unable to read %v: %v", f, err)
		}
		content := string(data)
		if strings.Contains(content, "insecure.NewCredentials") {
			t.Errorf("%v uses insecure.NewCredentials; use gramclient.NewClient() for the public host", f)
		}
		if strings.Contains(content, "brotherlogic-backend.com:80") {
			t.Errorf("%v references plaintext brotherlogic-backend.com:80; use gramclient.NewClient()", f)
		}
	}
}

func TestMainUsesGramclient(t *testing.T) {
	data, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("unable to read main.go: %v", err)
	}
	content := string(data)
	for _, want := range []string{"gramclient.NewClient()", "defer conn.Close()", "m.host ="} {
		if !strings.Contains(content, want) {
			t.Errorf("main.go should contain %q", want)
		}
	}
}

func TestMainStartupCleanupAndDelegation(t *testing.T) {
	data, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("unable to read main.go: %v", err)
	}
	content := string(data)
	for _, want := range []string{`selfupdate.CleanupOldBinary("")`, "selfupdate.ResolveVersion("} {
		if !strings.Contains(content, want) {
			t.Errorf("main.go should contain %q", want)
		}
	}
	for _, forbidden := range []string{"isValidSemver", "semverRegex"} {
		if strings.Contains(content, forbidden) {
			t.Errorf("main.go should not contain %q after delegating to selfupdate", forbidden)
		}
	}
}

func TestResolveVersion_BuildFlag(t *testing.T) {
	oldVersion := Version
	defer func() { Version = oldVersion }()

	Version = "v1.2.3"
	got := resolveVersion()
	if got != "v1.2.3" {
		t.Errorf("Expected stamped version %q, got %q", "v1.2.3", got)
	}

	Version = "v0.1.0"
	got = resolveVersion()
	if got != "v0.1.0" {
		t.Errorf("Expected stamped version %q, got %q", "v0.1.0", got)
	}
}

func TestResolveVersion_Fallback(t *testing.T) {
	oldVersion := Version
	oldReadBuildInfo := readBuildInfo
	defer func() {
		Version = oldVersion
		readBuildInfo = oldReadBuildInfo
	}()

	Version = "dev"

	t.Run("ValidMainVersion", func(t *testing.T) {
		readBuildInfo = func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{
				Main: debug.Module{
					Version: "v1.0.0",
				},
			}, true
		}
		if got := resolveVersion(); got != "v1.0.0" {
			t.Errorf("Expected 'v1.0.0', got %q", got)
		}
	})

	t.Run("VCSRevisionFallback", func(t *testing.T) {
		readBuildInfo = func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{
				Main: debug.Module{
					Version: "(devel)",
				},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "1234567890abcdef"},
				},
			}, true
		}
		expected := "v0.0.0-dev+1234567"
		got := resolveVersion()
		if got != expected {
			t.Errorf("Expected %q, got %q", expected, got)
		}
		if !selfupdate.IsDevVersion(got) {
			t.Errorf("Expected selfupdate.IsDevVersion(%q) to be true", got)
		}
	})

	t.Run("DevelNoRevisionFallback", func(t *testing.T) {
		readBuildInfo = func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{
				Main: debug.Module{
					Version: "(devel)",
				},
			}, true
		}
		if got := resolveVersion(); got != "dev" {
			t.Errorf("Expected 'dev', got %q", got)
		}
	})

	t.Run("EmptyVersionFallback", func(t *testing.T) {
		Version = ""
		readBuildInfo = func() (*debug.BuildInfo, bool) {
			return nil, false
		}
		if got := resolveVersion(); got != "dev" {
			t.Errorf("Expected 'dev', got %q", got)
		}
	})

	t.Run("NoBuildInfoFallback", func(t *testing.T) {
		Version = "dev"
		readBuildInfo = func() (*debug.BuildInfo, bool) {
			return nil, false
		}
		if got := resolveVersion(); got != "dev" {
			t.Errorf("Expected 'dev', got %q", got)
		}
	})
}
