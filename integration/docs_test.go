package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocsFilesExist(t *testing.T) {
	// We are running in the workspace directory. We can check paths relative to the root.
	// But tests might run in different directories depending on go test invocation, so let's locate the workspace root.
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}

	// Traverse up to find the root containing go.mod
	root := dir
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			t.Fatalf("Failed to locate workspace root starting from %s", dir)
		}
		root = parent
	}

	// Define required files
	requiredFiles := []string{
		"mkdocs.yml",
		"nginx.conf",
		"Dockerfile.docs",
		filepath.Join("docs", "index.md"),
		filepath.Join("docs", "onboarding.md"),
		filepath.Join("docs", "syncing.md"),
		filepath.Join("docs", "organisations.md"),
	}

	for _, file := range requiredFiles {
		path := filepath.Join(root, file)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			t.Errorf("Required file %s does not exist", file)
		}
	}
}

func TestNginxConfig(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}

	root := dir
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			t.Fatalf("Failed to locate workspace root starting from %s", dir)
		}
		root = parent
	}

	nginxPath := filepath.Join(root, "nginx.conf")
	data, err := os.ReadFile(nginxPath)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("nginx.conf not found, handled by TestDocsFilesExist")
		}
		t.Fatalf("Failed to read nginx.conf: %v", err)
	}

	content := string(data)
	if !strings.Contains(content, "listen 8080;") {
		t.Errorf("nginx.conf does not configure listening on port 8080")
	}
	if !strings.Contains(content, "error_page 404 /404.html;") {
		t.Errorf("nginx.conf does not configure custom 404 page fallback")
	}
}

func TestDocsFilesArePopulated(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}

	root := dir
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			t.Fatalf("Failed to locate workspace root starting from %s", dir)
		}
		root = parent
	}

	requiredFiles := []string{
		filepath.Join("docs", "index.md"),
		filepath.Join("docs", "onboarding.md"),
		filepath.Join("docs", "syncing.md"),
		filepath.Join("docs", "organisations.md"),
	}

	for _, file := range requiredFiles {
		path := filepath.Join(root, file)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("Failed to read %s: %v", file, err)
		}
		content := string(data)
		lines := strings.Split(content, "\n")
		if len(lines) < 15 {
			t.Errorf("File %s seems to be a placeholder (only has %d lines, expected at least 15)", file, len(lines))
		}
		if strings.Contains(content, "placeholder") || strings.Contains(content, "This page will provide") {
			t.Errorf("File %s still contains placeholder/intro text", file)
		}
	}
}

func TestOrganisationsDocV1Scope(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}

	root := dir
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			t.Fatalf("Failed to locate workspace root starting from %s", dir)
		}
		root = parent
	}

	docPath := filepath.Join(root, "docs", "organisations.md")
	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("Failed to read %s: %v", docPath, err)
	}

	content := string(data)
	lowerContent := strings.ToLower(content)

	forbiddenPhrases := []string{
		"generating reorganization instructions",
		"rearranging your physical collection",
		"take a snapshot",
		"compare layouts",
		"move instructions",
		"layout diff",
	}
	for _, phrase := range forbiddenPhrases {
		if strings.Contains(lowerContent, phrase) {
			t.Errorf("docs/organisations.md contains out-of-scope v1.1 phrase %q", phrase)
		}
	}

	requiredSections := []string{
		"## Settings Overview",
		"## Spaces (Physical Shelves & Boxes)",
		"## Virtual Folders",
		"## Record Thickness & Capacity",
		"## Grouping and Overflow Rules",
	}
	for _, section := range requiredSections {
		if !strings.Contains(content, section) {
			t.Errorf("docs/organisations.md is missing required v1.0 section %q", section)
		}
	}
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get working directory: %v", err)
	}
	root := dir
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			return root
		}
		parent := filepath.Dir(root)
		if parent == root {
			t.Fatalf("Failed to locate workspace root starting from %s", dir)
		}
		root = parent
	}
}

func TestIndexDocV1Scope(t *testing.T) {
	root := findRepoRoot(t)
	docPath := filepath.Join(root, "docs", "index.md")
	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("Failed to read %s: %v", docPath, err)
	}

	lowerContent := strings.ToLower(string(data))

	requiredPhrases := []string{
		"gramophile",
		"discogs",
		"organisations",
		"onboarding",
	}
	for _, phrase := range requiredPhrases {
		if !strings.Contains(lowerContent, phrase) {
			t.Errorf("docs/index.md is missing required v1.0 phrase %q", phrase)
		}
	}

	forbiddenPhrases := []string{
		"sales & pricing automation",
		"advanced wantlist management",
		"automate pricing when selling records",
		"generate instructions for rearranging",
	}
	for _, phrase := range forbiddenPhrases {
		if strings.Contains(lowerContent, phrase) {
			t.Errorf("docs/index.md promotes out-of-scope non-v1 phrase %q", phrase)
		}
	}
}

func TestOnboardingDocV1Scope(t *testing.T) {
	root := findRepoRoot(t)
	docPath := filepath.Join(root, "docs", "onboarding.md")
	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("Failed to read %s: %v", docPath, err)
	}

	lowerContent := strings.ToLower(string(data))

	requiredPhrases := []string{
		"gramophile",
		"oauth",
		"manual",
		"waitlist",
		"initial",
		"sync",
	}
	for _, phrase := range requiredPhrases {
		if !strings.Contains(lowerContent, phrase) {
			t.Errorf("docs/onboarding.md is missing required v1.0 onboarding phrase %q", phrase)
		}
	}

	forbiddenPhrases := []string{
		"wants tracking",
	}
	for _, phrase := range forbiddenPhrases {
		if strings.Contains(lowerContent, phrase) {
			t.Errorf("docs/onboarding.md promotes out-of-scope non-v1 phrase %q", phrase)
		}
	}
}

func TestSyncingDocV1Scope(t *testing.T) {
	root := findRepoRoot(t)
	docPath := filepath.Join(root, "docs", "syncing.md")
	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("Failed to read %s: %v", docPath, err)
	}

	lowerContent := strings.ToLower(string(data))

	forbiddenPhrases := []string{
		"updating a record's price",
		"instant price updates",
		"checking all wants",
	}
	for _, phrase := range forbiddenPhrases {
		if strings.Contains(lowerContent, phrase) {
			t.Errorf("docs/syncing.md promotes out-of-scope non-v1 phrase %q", phrase)
		}
	}
}

func TestReadmeV1EndUser(t *testing.T) {
	root := findRepoRoot(t)
	readmePath := filepath.Join(root, "README.md")
	data, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatalf("Failed to read %s: %v", readmePath, err)
	}

	content := string(data)
	lowerContent := strings.ToLower(content)

	requiredExact := []string{
		"gramophile_<os>_<arch>",
		"gram_<os>_<arch>",
		"checksums.txt",
		"go install",
		"configure org",
		"GRAMOPHILE_HOST",
		"gram update",
		"gram help",
	}
	for _, token := range requiredExact {
		if !strings.Contains(content, token) {
			t.Errorf("README.md is missing required v1.0 end-user content %q", token)
		}
	}

	requiredLower := []string{
		"login",
		"waitlist",
		"locate",
		"experimental",
	}
	for _, phrase := range requiredLower {
		if !strings.Contains(lowerContent, phrase) {
			t.Errorf("README.md is missing required v1.0 phrase %q", phrase)
		}
	}

	forbiddenPhrases := []string{
		"AdjustSales Queue Task Handler",
		"ReconcileSales Protobuf Schema",
	}
	for _, phrase := range forbiddenPhrases {
		if strings.Contains(content, phrase) {
			t.Errorf("README.md still contains internal developer feature log entry %q", phrase)
		}
	}
}
