package selfupdate

import (
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	t.Run("InjectedVersionTakesPrecedence", func(t *testing.T) {
		buildInfo := func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{
				Main: debug.Module{Version: "v9.9.9"},
			}, true
		}
		for _, injected := range []string{"v1.2.3", "v0.1.0"} {
			if got := ResolveVersion(injected, buildInfo); got != injected {
				t.Errorf("ResolveVersion(%q) = %q, want %q", injected, got, injected)
			}
		}
	})

	t.Run("BuildInfoValidSemver", func(t *testing.T) {
		for _, modVer := range []string{"v1.0.0", "1.2.3"} {
			buildInfo := func() (*debug.BuildInfo, bool) {
				return &debug.BuildInfo{
					Main: debug.Module{Version: modVer},
				}, true
			}
			if got := ResolveVersion("dev", buildInfo); got != modVer {
				t.Errorf("ResolveVersion(\"dev\", %q) = %q, want %q", modVer, got, modVer)
			}
		}
	})

	t.Run("VCSRevisionLongSHATruncated", func(t *testing.T) {
		buildInfo := func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "1234567890abcdef"},
				},
			}, true
		}
		want := "v0.0.0-dev+1234567"
		if got := ResolveVersion("dev", buildInfo); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("VCSRevisionShortSHAKept", func(t *testing.T) {
		buildInfo := func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "abc12"},
				},
			}, true
		}
		want := "v0.0.0-dev+abc12"
		if got := ResolveVersion("", buildInfo); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("DevelWithoutRevisionFallback", func(t *testing.T) {
		buildInfo := func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
			}, true
		}
		if got := ResolveVersion("dev", buildInfo); got != "dev" {
			t.Errorf("got %q, want %q", got, "dev")
		}
	})

	t.Run("EmptyInjectedNoBuildInfo", func(t *testing.T) {
		buildInfo := func() (*debug.BuildInfo, bool) {
			return nil, false
		}
		if got := ResolveVersion("", buildInfo); got != "dev" {
			t.Errorf("got %q, want %q", got, "dev")
		}
	})

	t.Run("NilReadBuildInfo", func(t *testing.T) {
		if got := ResolveVersion("dev", nil); got != "dev" {
			t.Errorf("got %q, want %q", got, "dev")
		}
	})
}

func TestIsDevVersion(t *testing.T) {
	tests := []struct {
		version string
		want    bool
	}{
		{"", true},
		{"dev", true},
		{"DEV", true},
		{"(devel)", true},
		{"v0.0.0-dev+abc1234", true},
		{"v1.0.0-dev", true},
		{"v1.0.0-dev.1", true},
		{"0.0.0-dev+1234567", true},
		{"v1.0.0", false},
		{"1.0.0", false},
		{"v1.0.0-rc.1", false},
		{"v2.3.4+build.5", false},
	}

	for _, tc := range tests {
		t.Run(tc.version, func(t *testing.T) {
			if got := IsDevVersion(tc.version); got != tc.want {
				t.Errorf("IsDevVersion(%q) = %v, want %v", tc.version, got, tc.want)
			}
		})
	}
}
