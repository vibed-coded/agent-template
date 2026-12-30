package cli

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	scaffold "github.com/vibed-coded/gantry"
)

func TestEmbeddedAssetsAreAgnostic(t *testing.T) {
	forbidden := []string{
		"go test",
		"go tool",
		"-coverprofile",
		"coverage.out",
		"for this go repository",
		"gantry",
		"golang",
		"embedded python",
		"multiline shell",
		"readme",
	}
	dirRe := regexp.MustCompile("(^|[\\s`\"'(])/?(?:bin|coverage)/([\\s`\"')]|$)")

	all := append(append([]scaffold.FileSpec{}, scaffold.ProjectFiles...), scaffold.HerdrTemplates...)
	for _, spec := range all {
		raw, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
		if err != nil {
			t.Fatalf("read embedded %s: %v", spec.SourcePath(), err)
		}
		lower := strings.ToLower(string(raw))
		for _, needle := range forbidden {
			if strings.Contains(lower, needle) {
				t.Errorf("embedded asset %s (%s) contains forbidden repo/language reference %q", spec.Path, spec.SourcePath(), needle)
			}
		}
		if strings.HasSuffix(spec.Path, ".md") {
			if m := dirRe.FindString(string(raw)); m != "" {
				t.Errorf("embedded markdown %s contains repo-specific build directory reference %q", spec.Path, strings.TrimSpace(m))
			}
		}
	}

	// Workspace .gitignore must contain only workspace-pattern defaults, not repo build outputs.
	embeddedIgnore, err := fs.ReadFile(scaffold.Assets, "scaffold/.gitignore")
	if err != nil {
		t.Fatalf("read embedded scaffold/.gitignore: %v", err)
	}
	ignoreLines := make(map[string]bool)
	for _, line := range strings.Split(string(embeddedIgnore), "\n") {
		ignoreLines[strings.TrimSpace(line)] = true
	}
	for _, want := range []string{"main/", "worktrees/", "wiki/", ".env", ".env.*", "*.log"} {
		if !ignoreLines[want] {
			t.Errorf("embedded .gitignore missing workspace-pattern entry %q", want)
		}
	}
	for _, unwanted := range []string{"/coverage/", "/bin/", "coverage/", "bin/"} {
		if ignoreLines[unwanted] {
			t.Errorf("embedded .gitignore must not include repo artifact entry %q", unwanted)
		}
	}

	// Root .gitignore retains Gantry's own build/coverage ignores.
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	rootIgnore, err := os.ReadFile(filepath.Join(repoRoot, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/coverage/", "/bin/"} {
		if !strings.Contains(string(rootIgnore), want) {
			t.Errorf("root .gitignore missing repo artifact entry %q", want)
		}
	}
}

func TestRootAgentsMatchesScaffoldOutsideOverrides(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	rootRaw, err := os.ReadFile(filepath.Join(repoRoot, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	scaffoldRaw, err := fs.ReadFile(scaffold.Assets, "scaffold/AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}

	const overridesPrefix = "**Project overrides:**"
	rootLines := strings.Split(strings.TrimRight(string(rootRaw), "\n"), "\n")
	scaffoldLines := strings.Split(strings.TrimRight(string(scaffoldRaw), "\n"), "\n")
	if len(rootLines) != len(scaffoldLines) {
		t.Fatalf("AGENTS.md line count (%d) differs from scaffold/AGENTS.md (%d)", len(rootLines), len(scaffoldLines))
	}

	overrideCount := 0
	for i := range rootLines {
		isRootOverride := strings.HasPrefix(rootLines[i], overridesPrefix)
		isScaffoldOverride := strings.HasPrefix(scaffoldLines[i], overridesPrefix)
		if isRootOverride && isScaffoldOverride {
			overrideCount++
			if !strings.Contains(rootLines[i], "README.md#contributing") {
				t.Errorf("root AGENTS.md overrides line must link README.md#contributing: %q", rootLines[i])
			}
			lower := strings.ToLower(rootLines[i])
			if !strings.Contains(lower, "python") || !strings.Contains(lower, "shell") {
				t.Errorf("root AGENTS.md overrides line must state script-hygiene rule directly: %q", rootLines[i])
			}
			continue
		}
		if rootLines[i] != scaffoldLines[i] {
			t.Errorf("AGENTS.md drifted from scaffold/AGENTS.md at line %d:\n  root:     %q\n  scaffold: %q", i+1, rootLines[i], scaffoldLines[i])
		}
	}
	if overrideCount != 1 {
		t.Fatalf("expected exactly 1 %q line in AGENTS.md and scaffold/AGENTS.md, got %d", overridesPrefix, overrideCount)
	}
}

func TestEmbeddedDocReferencesValidOrOptional(t *testing.T) {
	projectPaths := make(map[string]bool)
	projectBaseNames := make(map[string]bool)
	for _, spec := range scaffold.ProjectFiles {
		projectPaths[spec.Path] = true
		projectBaseNames[path.Base(spec.Path)] = true
	}

	mdLinkRe := regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)
	refPathRe := regexp.MustCompile("`((?:\\./)?(?:docs|scripts|hc)/[A-Za-z0-9._/-]+|AGENTS\\.md|README(?:\\.md)?|[a-z0-9-]+\\.(?:sh|py))`")

	var docs []scaffold.FileSpec
	for _, spec := range append(append([]scaffold.FileSpec{}, scaffold.ProjectFiles...), scaffold.HerdrTemplates...) {
		if strings.HasSuffix(spec.Path, ".md") {
			docs = append(docs, spec)
		}
	}

	for _, spec := range docs {
		raw, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
		if err != nil {
			t.Fatalf("read embedded %s: %v", spec.SourcePath(), err)
		}
		text := string(raw)

		for _, m := range mdLinkRe.FindAllStringSubmatch(text, -1) {
			target := strings.TrimSpace(m[1])
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "#") {
				continue
			}
			resolved := path.Clean(path.Join(path.Dir(spec.Path), target))
			if !projectPaths[resolved] {
				t.Errorf("%s has markdown link %q resolving to %q, which is not in scaffold.ProjectFiles", spec.Path, target, resolved)
			}
		}

		for idx, line := range strings.Split(text, "\n") {
			lowerLine := strings.ToLower(line)
			markedOptional := strings.Contains(lowerLine, "optional") || strings.Contains(lowerLine, "if present")
			for _, m := range refPathRe.FindAllStringSubmatch(line, -1) {
				ref := strings.TrimPrefix(m[1], "./")
				if projectPaths[ref] || projectBaseNames[ref] {
					continue
				}
				if !markedOptional {
					t.Errorf("%s:%d references non-embedded path %q without marking it optional", spec.Path, idx+1, m[1])
				}
			}
		}
	}
}

func TestEmbeddedCoverageContractIsAgnostic(t *testing.T) {
	raw, err := fs.ReadFile(scaffold.Assets, "docs/COVERAGE.md")
	if err != nil {
		t.Fatalf("read embedded docs/COVERAGE.md: %v", err)
	}
	doc := string(raw)

	for _, want := range []string{
		"make coverage",
		"COVERAGE_MIN",
		"AGENTS.md",
		"overall statement coverage",
		"hc run --bg",
		"hc wait",
		"hc send",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("docs/COVERAGE.md missing required contract element %q", want)
		}
	}
	if regexp.MustCompile(`(?i)defaults?\s+to\s+\d+`).MatchString(doc) {
		t.Errorf("docs/COVERAGE.md must delegate the default COVERAGE_MIN value to target projects")
	}
}

func TestEmbeddedPromptBudgetsAndFrontmatter(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	rootAgentsRaw, err := os.ReadFile(filepath.Join(repoRoot, "AGENTS.md"))
	if err != nil {
		t.Fatalf("read root AGENTS.md: %v", err)
	}
	if got := len(strings.Fields(string(rootAgentsRaw))); got > 160 {
		t.Errorf("root AGENTS.md exceeds 160-word prompt budget: got %d words", got)
	}

	scaffoldAgentsRaw, err := fs.ReadFile(scaffold.Assets, "scaffold/AGENTS.md")
	if err != nil {
		t.Fatalf("read embedded scaffold/AGENTS.md: %v", err)
	}
	if got := len(strings.Fields(string(scaffoldAgentsRaw))); got > 160 {
		t.Errorf("scaffold/AGENTS.md exceeds 160-word prompt budget: got %d words", got)
	}

	expectedTemplates := map[string]string{
		"hc/templates/implementer.md": "implementer",
		"hc/templates/reviewer.md":    "reviewer",
		"hc/templates/supervisor.md":  "supervisor",
		"hc/templates/wiki.md":        "wiki",
	}
	for _, spec := range scaffold.HerdrTemplates {
		raw, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
		if err != nil {
			t.Fatalf("read embedded %s: %v", spec.SourcePath(), err)
		}
		text := string(raw)
		if got := len(strings.Fields(text)); got > 110 {
			t.Errorf("%s exceeds 110-word prompt budget: got %d words", spec.Path, got)
		}
		if !strings.HasPrefix(text, "---\n") {
			t.Errorf("%s missing YAML frontmatter start", spec.Path)
			continue
		}
		parts := strings.SplitN(text[4:], "\n---\n", 2)
		if len(parts) != 2 {
			t.Errorf("%s missing YAML frontmatter terminator", spec.Path)
			continue
		}
		fm := parts[0]
		wantName := expectedTemplates[spec.Path]
		if !strings.Contains(fm, "name: "+wantName) {
			t.Errorf("%s frontmatter missing name: %s", spec.Path, wantName)
		}
		if !strings.Contains(fm, "description: ") {
			t.Errorf("%s frontmatter missing description field", spec.Path)
		}
		if !strings.Contains(fm, "command: ") {
			t.Errorf("%s frontmatter missing command field", spec.Path)
		}
	}
}

func TestFreshWorkspaceInitAndIsolatedTemplateInstall(t *testing.T) {
	h := newHarness(t)
	repo := h.createBareRepo("agnostic-scaffold.git")
	target := filepath.Join(h.root, "fresh-ws")
	tplDir := filepath.Join(h.root, "isolated-templates")

	if code, out, errOut := h.run(h.root, "init", repo, target, "--no-wiki"); code != 0 {
		t.Fatalf("gantry init failed (%d): out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := h.run(h.root, "hc", "install", "--config-dir", tplDir); code != 0 {
		t.Fatalf("gantry hc install failed (%d): out=%q err=%q", code, out, errOut)
	}

	// Verify initialized workspace files match embedded assets (including workspace .gitignore and AGENTS.md).
	for _, spec := range scaffold.ProjectFiles {
		want, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
		if err != nil {
			t.Fatalf("read embedded %s: %v", spec.SourcePath(), err)
		}
		got, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(spec.Path)))
		if err != nil {
			t.Fatalf("read installed %s: %v", spec.Path, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("installed %s does not match embedded %s", spec.Path, spec.SourcePath())
		}
	}
	gotIgnore, err := os.ReadFile(filepath.Join(target, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(gotIgnore), "/bin/") || strings.Contains(string(gotIgnore), "/coverage/") {
		t.Errorf("initialized workspace .gitignore leaked repo build ignores: %q", string(gotIgnore))
	}

	// Verify isolated template install wrote regular files matching embedded templates.
	for _, spec := range scaffold.HerdrTemplates {
		want, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
		if err != nil {
			t.Fatalf("read embedded %s: %v", spec.SourcePath(), err)
		}
		dest := filepath.Join(tplDir, path.Base(spec.Path))
		info, err := os.Lstat(dest)
		if err != nil {
			t.Fatalf("stat installed template %s: %v", dest, err)
		}
		if !info.Mode().IsRegular() {
			t.Errorf("installed template %s is not a regular file", dest)
		}
		got, err := os.ReadFile(dest)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("installed template %s does not match embedded asset", dest)
		}
	}
}

func TestManifestKeysAndReinitPreservesOverrides(t *testing.T) {
	h := newHarness(t)
	repo := h.createBareRepo("manifest-keys.git")
	target := filepath.Join(h.root, "manifest-ws")

	if code, out, errOut := h.run(h.root, "init", repo, target, "--no-wiki"); code != 0 {
		t.Fatalf("gantry init failed (%d): out=%q err=%q", code, out, errOut)
	}

	readManifest := func() Manifest {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(target, ".gantry", "manifest.json"))
		if err != nil {
			t.Fatalf("read manifest: %v", err)
		}
		var m Manifest
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("parse manifest: %v", err)
		}
		return m
	}

	initial := readManifest()
	for _, mapped := range []struct {
		key    string
		source string
	}{
		{key: "AGENTS.md", source: "scaffold/AGENTS.md"},
		{key: ".gitignore", source: "scaffold/.gitignore"},
	} {
		if _, leaked := initial.Files[mapped.source]; leaked {
			t.Errorf("manifest leaked embedded source key %q", mapped.source)
		}
		wantBytes, err := fs.ReadFile(scaffold.Assets, mapped.source)
		if err != nil {
			t.Fatal(err)
		}
		entry, ok := initial.Files[mapped.key]
		if !ok {
			t.Fatalf("manifest missing target key %q", mapped.key)
		}
		if gotHash, wantHash := entry.SHA256, sha256Hex(wantBytes); gotHash != wantHash {
			t.Errorf("manifest hash for %q = %s, want %s", mapped.key, gotHash, wantHash)
		}
	}

	// Customize both mapped files and verify re-init preserves local content and prior managed hashes.
	customAgents := "# local AGENTS override\n"
	customIgnore := "main/\nworktrees/\n# local ignore override\n"
	if err := os.WriteFile(filepath.Join(target, "AGENTS.md"), []byte(customAgents), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, ".gitignore"), []byte(customIgnore), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := h.run(h.root, "init", repo, target, "--no-wiki")
	if code != 0 {
		t.Fatalf("re-init failed (%d): out=%q err=%q", code, out, errOut)
	}
	for _, want := range []string{"CONFLICT (kept local): AGENTS.md", "CONFLICT (kept local): .gitignore"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected re-init output to contain %q, got %q", want, out)
		}
	}
	if raw, err := os.ReadFile(filepath.Join(target, "AGENTS.md")); err != nil || string(raw) != customAgents {
		t.Fatalf("AGENTS.md local override was not preserved: %q, %v", raw, err)
	}
	if raw, err := os.ReadFile(filepath.Join(target, ".gitignore")); err != nil || string(raw) != customIgnore {
		t.Fatalf(".gitignore local override was not preserved: %q, %v", raw, err)
	}
	after := readManifest()
	for _, key := range []string{"AGENTS.md", ".gitignore"} {
		if after.Files[key].SHA256 != initial.Files[key].SHA256 {
			t.Errorf("re-init changed prior managed hash for %q: got %s, want %s", key, after.Files[key].SHA256, initial.Files[key].SHA256)
		}
	}
}

func TestScriptProjectInitUsesScaffoldOverridesAndFallback(t *testing.T) {
	f := newScriptFixture(t)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	repo := f.h.createBareRepo("script-agnostic.git")

	// Run from Gantry repo checkout: copies scaffold/AGENTS.md and scaffold/.gitignore.
	fromRepo := filepath.Join(f.h.root, "from-repo-ws")
	if code, out, errOut := f.run(t, filepath.Join(repoRoot, "scripts", "project-init.sh"), repo, fromRepo); code != 0 {
		t.Fatalf("project-init.sh from repo failed (%d): %s %s", code, out, errOut)
	}
	for _, mapped := range []struct {
		target string
		source string
	}{
		{target: "AGENTS.md", source: filepath.Join(repoRoot, "scaffold", "AGENTS.md")},
		{target: ".gitignore", source: filepath.Join(repoRoot, "scaffold", ".gitignore")},
	} {
		want, err := os.ReadFile(mapped.source)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(fromRepo, mapped.target))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("project-init.sh from repo installed wrong %s:\ngot:\n%s\nwant:\n%s", mapped.target, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(fromRepo, "scaffold")); !os.IsNotExist(err) {
		t.Fatalf("initialized workspace must not contain scaffold/ directory: %v", err)
	}

	// Run from the initialized workspace (no scaffold/ directory): falls back to workspace root files.
	fromWS := filepath.Join(f.h.root, "from-ws-ws")
	if code, out, errOut := f.run(t, filepath.Join(fromRepo, "scripts", "project-init.sh"), repo, fromWS); code != 0 {
		t.Fatalf("project-init.sh fallback failed (%d): %s %s", code, out, errOut)
	}
	for _, name := range []string{"AGENTS.md", ".gitignore"} {
		want, err := os.ReadFile(filepath.Join(fromRepo, name))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(fromWS, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("project-init.sh fallback installed wrong %s:\ngot:\n%s\nwant:\n%s", name, got, want)
		}
	}
}
