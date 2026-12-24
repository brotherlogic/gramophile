package selfupdate

import (
	"fmt"
	"regexp"
	"runtime/debug"
	"strings"

	"golang.org/x/mod/semver"
)

var semverRegex = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

func isValidSemver(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || v == "(devel)" {
		return false
	}
	return semverRegex.MatchString(v)
}

func normalizeSemver(v string) string {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return v
}

// ResolveVersion resolves the binary version from an injected -ldflags value,
// debug.BuildInfo.Main.Version (when valid semver), or a vcs.revision build
// setting formatted as v0.0.0-dev+<short_sha>, falling back to "dev".
func ResolveVersion(injected string, readBuildInfo func() (*debug.BuildInfo, bool)) string {
	injected = strings.TrimSpace(injected)
	if injected != "" && injected != "dev" {
		return injected
	}

	if readBuildInfo != nil {
		if info, ok := readBuildInfo(); ok && info != nil {
			if isValidSemver(info.Main.Version) {
				return strings.TrimSpace(info.Main.Version)
			}
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" && setting.Value != "" {
					commit := setting.Value
					if len(commit) > 7 {
						commit = commit[:7]
					}
					return fmt.Sprintf("v0.0.0-dev+%s", commit)
				}
			}
		}
	}

	return "dev"
}

// IsDevVersion reports whether v represents a development/unversioned build,
// including "", "dev", "(devel)", or any semver prerelease containing "-dev"
// (such as "v0.0.0-dev+abc1234").
func IsDevVersion(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "dev") || v == "(devel)" {
		return true
	}
	norm := normalizeSemver(v)
	if semver.IsValid(norm) {
		return strings.Contains(strings.ToLower(semver.Prerelease(norm)), "-dev")
	}
	return false
}
