package integration

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func findWorkspaceRoot(t *testing.T) string {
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

func readWorkflowFile(t *testing.T, relPath string) string {
	t.Helper()
	root := findWorkspaceRoot(t)
	fullPath := filepath.Join(root, relPath)
	data, err := os.ReadFile(fullPath)
	if err != nil {
		t.Fatalf("Failed to read %s: %v", relPath, err)
	}
	return string(data)
}

// extractTopLevelSection returns the lines belonging to a top-level YAML key (e.g. "on:").
func extractTopLevelSection(content, key string) string {
	lines := strings.Split(content, "\n")
	var out []string
	inSection := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inSection {
			if strings.HasPrefix(line, key) {
				inSection = true
				out = append(out, line)
			}
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			out = append(out, line)
			continue
		}
		if !strings.HasPrefix(line, " ") {
			break
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// extractRunBlocks returns the concatenated body of all `run:` blocks in a workflow file.
func extractRunBlocks(content string) []string {
	lines := strings.Split(content, "\n")
	var blocks []string
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "run:") {
			indent := len(line) - len(strings.TrimLeft(line, " "))
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "run:"))
			var b strings.Builder
			if rest != "" && rest != "|" && rest != ">" && rest != "|-" && rest != ">-" {
				b.WriteString(rest)
				b.WriteByte('\n')
			} else {
				for j := i + 1; j < len(lines); j++ {
					l := lines[j]
					if strings.TrimSpace(l) == "" {
						b.WriteByte('\n')
						continue
					}
					lIndent := len(l) - len(strings.TrimLeft(l, " "))
					if lIndent <= indent {
						i = j - 1
						break
					}
					b.WriteString(l)
					b.WriteByte('\n')
					if j == len(lines)-1 {
						i = j
					}
				}
			}
			blocks = append(blocks, b.String())
		}
	}
	return blocks
}

func TestReleaseWorkflowConfig(t *testing.T) {
	content := readWorkflowFile(t, filepath.Join(".github", "workflows", "release.yml"))

	onSection := extractTopLevelSection(content, "on:")
	if !strings.Contains(onSection, "workflow_dispatch:") {
		t.Errorf("release.yml must trigger on workflow_dispatch")
	}
	if strings.Contains(onSection, "push:") {
		t.Errorf("release.yml must not have a push trigger; got:\n%s", onSection)
	}

	// Verify inputs: version (required string) and prerelease (default false boolean)
	for _, want := range []string{
		"version:",
		"required: true",
		"type: string",
		"prerelease:",
		"default: false",
		"type: boolean",
	} {
		if !strings.Contains(onSection, want) {
			t.Errorf("release.yml on: section missing %q:\n%s", want, onSection)
		}
	}

	// Verify permissions: contents: write
	permSection := extractTopLevelSection(content, "permissions:")
	if !strings.Contains(permSection, "contents: write") {
		t.Errorf("release.yml permissions must include 'contents: write'; got:\n%s", permSection)
	}

	// Verify VERSION passed via env and ${{ inputs.version }} never interpolated in run:
	if !strings.Contains(content, "VERSION: ${{ inputs.version }}") {
		t.Errorf("release.yml must pass inputs.version via env VERSION")
	}
	for idx, block := range extractRunBlocks(content) {
		if strings.Contains(block, "${{ inputs.version }}") {
			t.Errorf("release.yml run block %d directly interpolates ${{ inputs.version }}; use env VERSION instead", idx)
		}
	}

	// Verify strict semver POSIX ERE regex presence and behavior
	const semverPattern = `^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$`
	if !strings.Contains(content, semverPattern) {
		t.Errorf("release.yml must validate version against POSIX ERE regex %q", semverPattern)
	}
	re, err := regexp.Compile(semverPattern)
	if err != nil {
		t.Fatalf("Failed to compile semver regex: %v", err)
	}
	validTags := []string{"v0.1.0", "v1.0.0", "v1.2.3-rc.1", "v10.20.30-alpha.1"}
	for _, tag := range validTags {
		if !re.MatchString(tag) {
			t.Errorf("Expected semver regex to accept %q", tag)
		}
	}
	invalidTags := []string{"1.0.0", "v01.0.0", "v1.0", "v1.0.0+build", "v1.0.0; echo pwned", "main", ""}
	for _, tag := range invalidTags {
		if re.MatchString(tag) {
			t.Errorf("Expected semver regex to reject %q", tag)
		}
	}

	// Verify cross-compile targets, flags, checksums, tag, and release creation
	requiredSnippets := []string{
		"CGO_ENABLED=0",
		"linux",
		"darwin",
		"windows",
		"amd64",
		"arm64",
		".exe",
		"-trimpath",
		"-X main.Version=",
		"./cmd/gramophile",
		"./gram",
		"dist/gramophile_",
		"dist/gram_",
		"sha256sum",
		"checksums.txt",
		"git tag -a",
		"gh release create",
		"--prerelease",
	}
	for _, snippet := range requiredSnippets {
		if !strings.Contains(content, snippet) {
			t.Errorf("release.yml missing required snippet %q", snippet)
		}
	}
}

func TestReleaseWorkflowBoundedNotes(t *testing.T) {
	content := readWorkflowFile(t, filepath.Join(".github", "workflows", "release.yml"))

	if strings.Contains(content, "--generate-notes") {
		t.Errorf("release.yml must not pass --generate-notes directly to gh release create (exceeds GitHub 125k char limit when no prior releases exist)")
	}

	requiredSnippets := []string{
		"--notes-file",
		"releases/generate-notes",
		"previous_tag_name",
		"MAX_NOTES_BYTES=",
		"Release %s",
	}
	for _, snippet := range requiredSnippets {
		if !strings.Contains(content, snippet) {
			t.Errorf("release.yml missing required bounded-notes snippet %q", snippet)
		}
	}

	re := regexp.MustCompile(`MAX_NOTES_BYTES=(\d+)`)
	match := re.FindStringSubmatch(content)
	if len(match) != 2 {
		t.Fatalf("release.yml must define numeric MAX_NOTES_BYTES=<bytes>")
	}
	maxBytes, err := strconv.Atoi(match[1])
	if err != nil {
		t.Fatalf("Failed to parse MAX_NOTES_BYTES=%q: %v", match[1], err)
	}
	if maxBytes <= 0 || maxBytes > 125000 {
		t.Errorf("MAX_NOTES_BYTES=%d must be in (0, 125000]", maxBytes)
	}
}

func TestTagWorkflowDecoupledFromMain(t *testing.T) {
	content := readWorkflowFile(t, filepath.Join(".github", "workflows", "tag.yml"))
	onSection := extractTopLevelSection(content, "on:")

	if strings.Contains(onSection, "push:") {
		t.Errorf("tag.yml must not have a push trigger; got:\n%s", onSection)
	}
	if strings.Contains(onSection, "main") {
		t.Errorf("tag.yml must not trigger on main; got:\n%s", onSection)
	}
	if strings.Contains(content, "anothrNick/github-tag-action") {
		t.Errorf("tag.yml must not reference anothrNick/github-tag-action")
	}
}

func TestDockerUploadWorkflows(t *testing.T) {
	files := []string{
		filepath.Join(".github", "workflows", "upload.yml"),
		filepath.Join(".github", "workflows", "upload-docs.yml"),
		filepath.Join(".github", "workflows", "upload-overseer.yml"),
		filepath.Join(".github", "workflows", "upload-prober.yaml"),
		filepath.Join(".github", "workflows", "upload-queue.yml"),
		filepath.Join(".github", "workflows", "upload-validator.yml"),
	}

	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			content := readWorkflowFile(t, file)
			onSection := extractTopLevelSection(content, "on:")

			for _, want := range []string{
				"push:",
				"branches:",
				"- main",
				"paths-ignore:",
				"**.yml",
				"**.yaml",
				"tags:",
				"'v*'",
			} {
				if !strings.Contains(onSection, want) {
					t.Errorf("%s on: section missing %q:\n%s", file, want, onSection)
				}
			}

			for _, line := range strings.Split(onSection, "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "- '*'" || trimmed == `- "*"` || trimmed == "- *" {
					t.Errorf("%s on: section still contains wildcard tag trigger %q", file, trimmed)
				}
			}

			for _, want := range []string{
				"type=sha",
				"type=semver,pattern={{version}}",
			} {
				if !strings.Contains(content, want) {
					t.Errorf("%s missing docker/metadata-action tag rule %q", file, want)
				}
			}

			if !strings.Contains(content, "${{ secrets.REGISTRY_URL }}/brotherlogic/") {
				t.Errorf("%s docker/metadata-action images must prefix ${{ secrets.REGISTRY_URL }}/", file)
			}

			if strings.Contains(content, `tags: "${{ secrets.REGISTRY_URL }}/${{ steps.meta.outputs.tags }}"`) {
				t.Errorf("%s docker/build-push-action must pass tags: ${{ steps.meta.outputs.tags }} directly", file)
			}
			if !strings.Contains(content, "tags: ${{ steps.meta.outputs.tags }}") {
				t.Errorf("%s missing direct tags: ${{ steps.meta.outputs.tags }} in docker/build-push-action", file)
			}
		})
	}
}

func TestWorkflowYAMLBasicSanity(t *testing.T) {
	files := []string{
		filepath.Join(".github", "workflows", "release.yml"),
		filepath.Join(".github", "workflows", "tag.yml"),
		filepath.Join(".github", "workflows", "upload.yml"),
		filepath.Join(".github", "workflows", "upload-docs.yml"),
		filepath.Join(".github", "workflows", "upload-overseer.yml"),
		filepath.Join(".github", "workflows", "upload-prober.yaml"),
		filepath.Join(".github", "workflows", "upload-queue.yml"),
		filepath.Join(".github", "workflows", "upload-validator.yml"),
	}

	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			content := readWorkflowFile(t, file)
			if strings.Contains(content, "\t") {
				t.Errorf("%s contains tab characters", file)
			}
			for _, key := range []string{"name:", "on:", "jobs:"} {
				found := false
				for _, line := range strings.Split(content, "\n") {
					if strings.HasPrefix(line, key) {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("%s missing top-level key %q", file, key)
				}
			}
		})
	}
}
