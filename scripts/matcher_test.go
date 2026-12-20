package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoInsecureCredentialsInScripts guards against dialing the public
// Gramophile gRPC host over plaintext; scripts must use gramclient.NewClient().
func TestNoInsecureCredentialsInScripts(t *testing.T) {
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
		if strings.Contains(string(data), "insecure.NewCredentials") {
			t.Errorf("%v uses insecure.NewCredentials; use gramclient.NewClient() for the public host", f)
		}
	}
}

func TestMatcherUsesGramclient(t *testing.T) {
	data, err := os.ReadFile("matcher.go")
	if err != nil {
		t.Fatalf("unable to read matcher.go: %v", err)
	}
	if !strings.Contains(string(data), "gramclient.NewClient()") {
		t.Errorf("matcher.go should dial gramophile via gramclient.NewClient()")
	}
}
