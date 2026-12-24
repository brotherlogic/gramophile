package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/brotherlogic/gramophile/gramclient"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRunCLIInvalidHostExitsNonZeroBeforeModuleRuns(t *testing.T) {
	t.Setenv(gramclient.EnvHost, "https://example.com:443")

	buildCtxCalled := false
	buildCtx := func() (context.Context, context.CancelFunc, error) {
		buildCtxCalled = true
		return context.Background(), func() {}, nil
	}

	executeCalled := false
	modules := []*CLIModule{
		{
			Command: "testcmd",
			Help:    "test help",
			Execute: func(ctx context.Context, args []string) error {
				executeCalled = true
				return nil
			},
		},
	}

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"gram", "testcmd"}, modules, buildCtx, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("runCLI returned 0, want non-zero for invalid %s", gramclient.EnvHost)
	}
	if !strings.Contains(stderr.String(), gramclient.EnvHost) {
		t.Errorf("stderr = %q, want it to mention %s", stderr.String(), gramclient.EnvHost)
	}
	if buildCtxCalled {
		t.Errorf("buildCtx was called despite invalid %s", gramclient.EnvHost)
	}
	if executeCalled {
		t.Errorf("module Execute was called despite invalid %s", gramclient.EnvHost)
	}
}

func TestRunCLIDescribesTLSError(t *testing.T) {
	t.Setenv(gramclient.EnvHost, "example.com:443")

	buildCtx := func() (context.Context, context.CancelFunc, error) {
		return context.Background(), func() {}, nil
	}

	tlsErr := status.Error(codes.Unavailable, `connection error: desc = "transport: authentication handshake failed: x509: certificate signed by unknown authority"`)
	modules := []*CLIModule{
		{
			Command: "testcmd",
			Help:    "test help",
			Execute: func(ctx context.Context, args []string) error {
				return tlsErr
			},
		},
	}

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"gram", "testcmd"}, modules, buildCtx, &stdout, &stderr)
	if code != 1 {
		t.Errorf("runCLI returned %d, want 1", code)
	}
	want := "TLS handshake with example.com:443 failed"
	if !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
	if !strings.HasSuffix(stderr.String(), "\n") {
		t.Errorf("stderr = %q, want trailing newline", stderr.String())
	}
	if stdout.String() != "" {
		t.Errorf("stdout = %q, want empty on error", stdout.String())
	}
}

func TestRunCLINonTLSErrorUnchanged(t *testing.T) {
	t.Setenv(gramclient.EnvHost, "example.com:443")

	buildCtx := func() (context.Context, context.CancelFunc, error) {
		return context.Background(), func() {}, nil
	}

	modules := []*CLIModule{
		{
			Command: "testcmd",
			Help:    "test help",
			Execute: func(ctx context.Context, args []string) error {
				return errors.New("boom")
			},
		},
	}

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"gram", "testcmd"}, modules, buildCtx, &stdout, &stderr)
	if code != 1 {
		t.Errorf("runCLI returned %d, want 1", code)
	}
	want := "Error running testcmd -> boom\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
	if strings.Contains(stderr.String(), "TLS handshake") {
		t.Errorf("stderr = %q, should not contain TLS handshake message", stderr.String())
	}
	if stdout.String() != "" {
		t.Errorf("stdout = %q, want empty on error", stdout.String())
	}
}

func TestRunCLILocalHelpCommands(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "empty args", args: []string{}},
		{name: "no args", args: []string{"gram"}},
		{name: "help", args: []string{"gram", "help"}},
		{name: "-h", args: []string{"gram", "-h"}},
		{name: "--help", args: []string{"gram", "--help"}},
	}

	modules := []*CLIModule{
		{Command: "login", Help: "Log in"},
		{Command: "get", Help: "Get a record", Experimental: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(gramclient.EnvHost, "https://invalid.example.com:443")

			buildCtxCalled := false
			buildCtx := func() (context.Context, context.CancelFunc, error) {
				buildCtxCalled = true
				return nil, nil, errors.New("should not be called")
			}

			var stdout, stderr bytes.Buffer
			code := runCLI(tc.args, modules, buildCtx, &stdout, &stderr)
			if code != 0 {
				t.Errorf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
			}
			if buildCtxCalled {
				t.Errorf("buildCtx was called for local help invocation")
			}
			if stderr.String() != "" {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			if !strings.Contains(stdout.String(), "Blessed v1") {
				t.Errorf("stdout = %q, want Blessed v1 section", stdout.String())
			}
			if !strings.Contains(stdout.String(), "Experimental") {
				t.Errorf("stdout = %q, want Experimental section", stdout.String())
			}
		})
	}
}

func TestRunCLILocalVersionCommands(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "version", args: []string{"gram", "version"}},
		{name: "-v", args: []string{"gram", "-v"}},
		{name: "--version", args: []string{"gram", "--version"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(gramclient.EnvHost, "https://invalid.example.com:443")

			buildCtxCalled := false
			buildCtx := func() (context.Context, context.CancelFunc, error) {
				buildCtxCalled = true
				return nil, nil, errors.New("should not be called")
			}

			var stdout, stderr bytes.Buffer
			code := runCLI(tc.args, nil, buildCtx, &stdout, &stderr)
			if code != 0 {
				t.Errorf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
			}
			if buildCtxCalled {
				t.Errorf("buildCtx was called for local version invocation")
			}
			if stderr.String() != "" {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			if !strings.HasPrefix(stdout.String(), "gram ") || !strings.HasSuffix(stdout.String(), "\n") {
				t.Errorf("stdout = %q, want 'gram <version>\\n'", stdout.String())
			}
		})
	}
}

func TestRunCLICommandSpecificHelp(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "cmd help", args: []string{"gram", "locate", "help"}},
		{name: "cmd -h", args: []string{"gram", "locate", "-h"}},
		{name: "cmd --help", args: []string{"gram", "locate", "--help"}},
		{name: "help cmd", args: []string{"gram", "help", "locate"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(gramclient.EnvHost, "https://invalid.example.com:443")

			buildCtxCalled := false
			buildCtx := func() (context.Context, context.CancelFunc, error) {
				buildCtxCalled = true
				return nil, nil, errors.New("should not be called")
			}

			executeCalled := false
			modules := []*CLIModule{
				{
					Command: "locate",
					Help:    "Locate a record by ID",
					Execute: func(ctx context.Context, args []string) error {
						executeCalled = true
						return nil
					},
				},
			}

			var stdout, stderr bytes.Buffer
			code := runCLI(tc.args, modules, buildCtx, &stdout, &stderr)
			if code != 0 {
				t.Errorf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
			}
			if buildCtxCalled {
				t.Errorf("buildCtx was called for command help")
			}
			if executeCalled {
				t.Errorf("module.Execute was called for command help")
			}
			if stderr.String() != "" {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			if stdout.String() != "Locate a record by ID\n" {
				t.Errorf("stdout = %q, want %q", stdout.String(), "Locate a record by ID\n")
			}
		})
	}
}

func TestRunCLIUnknownCommand(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "unknown cmd", args: []string{"gram", "boguscmd"}},
		{name: "help unknown cmd", args: []string{"gram", "help", "boguscmd"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(gramclient.EnvHost, "https://invalid.example.com:443")

			buildCtxCalled := false
			buildCtx := func() (context.Context, context.CancelFunc, error) {
				buildCtxCalled = true
				return nil, nil, errors.New("should not be called")
			}

			modules := []*CLIModule{
				{Command: "locate", Help: "Locate a record by ID"},
			}

			var stdout, stderr bytes.Buffer
			code := runCLI(tc.args, modules, buildCtx, &stdout, &stderr)
			if code != 1 {
				t.Errorf("runCLI returned %d, want 1", code)
			}
			if buildCtxCalled {
				t.Errorf("buildCtx was called for unknown command")
			}
			if stdout.String() != "" {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
			want := "Unknown command \"boguscmd\". Run 'gram help' for available commands.\n"
			if stderr.String() != want {
				t.Errorf("stderr = %q, want %q", stderr.String(), want)
			}
		})
	}
}

func TestRunCLIMissingAuthWarningGoesToStderr(t *testing.T) {
	t.Setenv(gramclient.EnvHost, "example.com:443")

	buildCtx := func() (context.Context, context.CancelFunc, error) {
		return nil, nil, errors.New("no such file")
	}

	executeCalled := false
	modules := []*CLIModule{
		{
			Command: "testcmd",
			Help:    "test help",
			Execute: func(ctx context.Context, args []string) error {
				executeCalled = true
				return nil
			},
		},
	}

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"gram", "testcmd"}, modules, buildCtx, &stdout, &stderr)
	if code != 0 {
		t.Errorf("runCLI returned %d, want 0", code)
	}
	if !executeCalled {
		t.Errorf("module.Execute was not called")
	}
	if !strings.Contains(stderr.String(), "Failure to read gramophile settings") {
		t.Errorf("stderr = %q, want missing-auth warning", stderr.String())
	}
	if strings.Contains(stdout.String(), "Failure to read gramophile settings") {
		t.Errorf("stdout = %q, must not contain missing-auth warning", stdout.String())
	}
}

func TestRunCLIValidHostAndNonTTYOmitsFooter(t *testing.T) {
	for _, host := range []string{"", "example.com:443"} {
		name := "default host"
		if host != "" {
			name = host
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv(gramclient.EnvHost, host)

			buildCtx := func() (context.Context, context.CancelFunc, error) {
				return context.Background(), func() {}, nil
			}

			modules := []*CLIModule{
				{
					Command: "testcmd",
					Help:    "test help",
					Execute: func(ctx context.Context, args []string) error {
						return nil
					},
				},
			}

			var stdout, stderr bytes.Buffer
			code := runCLI([]string{"gram", "testcmd"}, modules, buildCtx, &stdout, &stderr)
			if code != 0 {
				t.Errorf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
			}
			if stderr.String() != "" {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			if strings.Contains(stdout.String(), "Complete in") {
				t.Errorf("stdout = %q, non-TTY stdout must omit 'Complete in' footer", stdout.String())
			}
		})
	}
}

func TestResolveVersion(t *testing.T) {
	origVersion := Version
	origReadBuildInfo := readBuildInfo
	t.Cleanup(func() {
		Version = origVersion
		readBuildInfo = origReadBuildInfo
	})

	t.Run("injected version", func(t *testing.T) {
		Version = "v1.2.3"
		readBuildInfo = func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Version: "v9.9.9"}}, true
		}
		if got := resolveVersion(); got != "v1.2.3" {
			t.Errorf("resolveVersion() = %q, want %q", got, "v1.2.3")
		}
	})

	t.Run("build info semver", func(t *testing.T) {
		Version = "dev"
		readBuildInfo = func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Version: "v2.0.1"}}, true
		}
		if got := resolveVersion(); got != "v2.0.1" {
			t.Errorf("resolveVersion() = %q, want %q", got, "v2.0.1")
		}
	})

	t.Run("vcs revision", func(t *testing.T) {
		Version = "dev"
		readBuildInfo = func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "abcdef1234567890"},
				},
			}, true
		}
		if got := resolveVersion(); got != "v0.0.0-dev+abcdef1" {
			t.Errorf("resolveVersion() = %q, want %q", got, "v0.0.0-dev+abcdef1")
		}
	})

	t.Run("fallback dev", func(t *testing.T) {
		Version = "dev"
		readBuildInfo = func() (*debug.BuildInfo, bool) {
			return nil, false
		}
		if got := resolveVersion(); got != "dev" {
			t.Errorf("resolveVersion() = %q, want %q", got, "dev")
		}
	})
}

func TestRunCLITTYFooterOnlyOnSuccess(t *testing.T) {
	origIsTerminal := isTerminalWriter
	isTerminalWriter = func(w io.Writer) bool { return true }
	t.Cleanup(func() {
		isTerminalWriter = origIsTerminal
	})

	t.Setenv(gramclient.EnvHost, "example.com:443")
	buildCtx := func() (context.Context, context.CancelFunc, error) {
		return context.Background(), func() {}, nil
	}

	t.Run("success includes footer", func(t *testing.T) {
		modules := []*CLIModule{
			{
				Command: "okcmd",
				Help:    "ok help",
				Execute: func(ctx context.Context, args []string) error { return nil },
			},
		}
		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"gram", "okcmd"}, modules, buildCtx, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "\nComplete in ") {
			t.Errorf("stdout = %q, want TTY footer '\\nComplete in ' on success", stdout.String())
		}
		if stderr.String() != "" {
			t.Errorf("stderr = %q, want empty", stderr.String())
		}
	})

	t.Run("failure omits footer", func(t *testing.T) {
		modules := []*CLIModule{
			{
				Command: "failcmd",
				Help:    "fail help",
				Execute: func(ctx context.Context, args []string) error { return errors.New("boom") },
			},
		}
		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"gram", "failcmd"}, modules, buildCtx, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("runCLI returned %d, want 1", code)
		}
		if strings.Contains(stdout.String(), "Complete in") {
			t.Errorf("stdout = %q, must omit 'Complete in' on failure", stdout.String())
		}
		want := "Error running failcmd -> boom\n"
		if stderr.String() != want {
			t.Errorf("stderr = %q, want %q", stderr.String(), want)
		}
	})
}

func TestDefaultModulesCategorizationAndHelp(t *testing.T) {
	modules := defaultModules()

	wantBlessed := []string{"login", "user", "state", "config", "org", "locate", "update"}
	wantExperimental := []string{
		"get", "want", "wantlist", "sales", "salecandidate",
		"clean", "listen", "score", "packagescore", "keep",
		"sleeve", "width", "weight", "arrived", "folder",
		"goalfolder", "add", "stats", "issue",
	}

	var gotBlessed, gotExperimental []string
	for _, m := range modules {
		if m.Experimental {
			gotExperimental = append(gotExperimental, m.Command)
		} else {
			gotBlessed = append(gotBlessed, m.Command)
		}
	}

	if !reflect.DeepEqual(gotBlessed, wantBlessed) {
		t.Errorf("blessed modules = %v, want %v", gotBlessed, wantBlessed)
	}
	if !reflect.DeepEqual(gotExperimental, wantExperimental) {
		t.Errorf("experimental modules = %v, want %v", gotExperimental, wantExperimental)
	}

	t.Setenv(gramclient.EnvHost, "https://invalid.example.com:443")
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"gram", "help"}, modules, func() (context.Context, context.CancelFunc, error) {
		return nil, nil, errors.New("should not be called")
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI returned %d, want 0 (stderr=%q)", code, stderr.String())
	}

	out := stdout.String()
	blessedIdx := strings.Index(out, "Blessed v1 commands:")
	expIdx := strings.Index(out, "Experimental commands:")
	if blessedIdx < 0 || expIdx < 0 || blessedIdx >= expIdx {
		t.Fatalf("help output missing or misordered sections:\n%s", out)
	}

	blessedSection := out[blessedIdx:expIdx]
	expSection := out[expIdx:]

	for _, cmd := range append(wantBlessed, "version", "help") {
		if !strings.Contains(blessedSection, "  "+cmd+" ") {
			t.Errorf("Blessed v1 section missing command %q:\n%s", cmd, blessedSection)
		}
	}
	for _, cmd := range wantExperimental {
		if !strings.Contains(expSection, "  "+cmd+" ") {
			t.Errorf("Experimental section missing command %q:\n%s", cmd, expSection)
		}
	}
}
