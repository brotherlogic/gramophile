package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoInsecureDialInGram guards against dialing the public Gramophile gRPC
// host directly or over plaintext; gram/ must use gramclient.NewClient().
func TestNoInsecureDialInGram(t *testing.T) {
	forbidden := []string{
		"insecure.NewCredentials",
		"brotherlogic-backend.com:80",
		"grpc.Dial(",
	}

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
		src := string(data)
		for _, pattern := range forbidden {
			if strings.Contains(src, pattern) {
				t.Errorf("%v contains forbidden %q; use gramclient.NewClient()", f, pattern)
			}
		}
	}
}
