package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/brotherlogic/gramophile/gramclient"
)

func TestCoexistence_PipedStdoutCleanWhenStderrIsTTY(t *testing.T) {
	saveUpdateHooks(t)

	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv(gramclient.EnvHost, "example.com:443")

	Version = "v1.0.0"
	updateCheckCachePath = func() (string, error) {
		return filepath.Join(homeDir, ".gramophile_update_check"), nil
	}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	updateCheckNow = func() time.Time { return now }

	cacheBytes, err := json.Marshal(updateCheckCache{
		CheckedAt:     now,
		LatestVersion: "v9.9.9",
	})
	if err != nil {
		t.Fatalf("marshal update check cache: %v", err)
	}
	if err := os.WriteFile(filepath.Join(homeDir, ".gramophile_update_check"), cacheBytes, 0600); err != nil {
		t.Fatalf("write update check cache: %v", err)
	}

	buildCtx := func() (context.Context, context.CancelFunc, error) {
		ctx, cancel := context.WithCancel(context.Background())
		return ctx, cancel, nil
	}

	for _, tc := range []struct {
		cmd    string
		sample string
	}{
		{cmd: "locate", sample: "Joy Division - Closer is in Living Room Kallax / Cube A, Slot 1 (50 %):\n"},
		{cmd: "org", sample: "0. [Cube A-1] Joy Division - Closer\nTotal Width = 1.0\n"},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			isTerminalWriter = func(w io.Writer) bool {
				return w == &stderr
			}

			modules := []*CLIModule{
				{
					Command: tc.cmd,
					Help:    tc.cmd + " help",
					Execute: func(ctx context.Context, args []string) error {
						fmt.Fprint(&stdout, tc.sample)
						return nil
					},
				},
			}

			code := runCLI([]string{"gram", tc.cmd}, modules, buildCtx, &stdout, &stderr)
			if code != 0 {
				t.Fatalf("runCLI(%q) returned %d, want 0 (stderr=%q)", tc.cmd, code, stderr.String())
			}
			if stdout.String() != tc.sample {
				t.Errorf("stdout = %q, want exact %q (no update notice or TTY footer)", stdout.String(), tc.sample)
			}
			wantStderr := "Update available: v9.9.9 (run 'gram update' to upgrade)\n"
			if stderr.String() != wantStderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), wantStderr)
			}
		})
	}
}
