package main

import (
	"bytes"
	"context"
	"errors"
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
	runCLI([]string{"gram", "testcmd"}, modules, buildCtx, &stdout, &stderr)
	want := "TLS handshake with example.com:443 failed"
	if !strings.Contains(stdout.String(), want) {
		t.Errorf("stdout = %q, want it to contain %q", stdout.String(), want)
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
	runCLI([]string{"gram", "testcmd"}, modules, buildCtx, &stdout, &stderr)
	if !strings.Contains(stdout.String(), "Error running testcmd -> boom") {
		t.Errorf("stdout = %q, want Error running testcmd -> boom", stdout.String())
	}
	if strings.Contains(stdout.String(), "TLS handshake") {
		t.Errorf("stdout = %q, should not contain TLS handshake message", stdout.String())
	}
}
