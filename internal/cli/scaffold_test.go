package cli

import (
	"bytes"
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
			dirRe := regexp.MustCompile("(^|[\\s`\"'(])/?(?:bin|coverage)/([\\s`\"')]|$)")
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
		"Reviewers stay read-only",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("docs/COVERAGE.md missing required contract wording %q", want)
		}
	}

	if strings.Contains(doc, "defaults to 80") {
		t.Errorf("docs/COVERAGE.md must delegate the default COVERAGE_MIN value to target projects")
	}
}

func TestEmbeddedPromptBudgetsAndFrontmatter(t *testing.T) {
	agentsRaw, err := fs.ReadFile(scaffold.Assets, "AGENTS.md")
	if err != nil {
		t.Fatalf("read embedded AGENTS.md: %v", err)
	}
	if got := len(strings.Fields(string(agentsRaw))); got > 160 {
		t.Errorf("AGENTS.md exceeds 160-word prompt budget: got %d words", got)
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

func TestEmbeddedAssetsPreserveSafeguards(t *testing.T) {
	read := func(p string) string {
		t.Helper()
		raw, err := fs.ReadFile(scaffold.Assets, p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		return string(raw)
	}

	agents := read("AGENTS.md")
	for _, want := range []string{
		"exploration issue",
		"simpler scope",
		"recommendation",
		"Name files/tests for current behavior",
		"non-obvious invariants/decisions",
		"optional `docs/BASELINE.md`",
	} {
		if !strings.Contains(agents, want) {
			t.Errorf("AGENTS.md missing safeguard %q", want)
		}
	}

	impl := read("hc/templates/implementer.md")
	for _, want := range []string{
		"exploration checkpoint",
		"Audit diff against issue",
		"fresh target workspace",
		"make coverage",
		"never merge",
	} {
		if !strings.Contains(impl, want) {
			t.Errorf("implementer.md missing safeguard %q", want)
		}
	}

	rev := read("hc/templates/reviewer.md")
	for _, want := range []string{
		"Read-only",
		"metadata/frontmatter",
		"custom tool we now have to maintain",
		"overall coverage/threshold",
		"optional `docs/BASELINE.md`",
	} {
		if !strings.Contains(rev, want) {
			t.Errorf("reviewer.md missing safeguard %q", want)
		}
	}

	sup := read("hc/templates/supervisor.md")
	for _, want := range []string{
		"flag likely solved problems",
		"exploration blockers",
		"Human-approved merges only",
		"wt-clean.sh",
	} {
		if !strings.Contains(sup, want) {
			t.Errorf("supervisor.md missing safeguard %q", want)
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

	// Verify initialized workspace files match embedded assets (including workspace .gitignore).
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

func TestScriptProjectInitUsesWorkspaceGitignore(t *testing.T) {
	f := newScriptFixture(t)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	initScript := filepath.Join(repoRoot, "scripts", "project-init.sh")
	target := filepath.Join(f.h.root, "script-ws")
	repo := f.h.createBareRepo("script-agnostic.git")

	if code, out, errOut := f.run(t, initScript, repo, target); code != 0 {
		t.Fatalf("project-init.sh failed (%d): %s %s", code, out, errOut)
	}
	wantIgnore, err := os.ReadFile(filepath.Join(repoRoot, "scaffold", ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	gotIgnore, err := os.ReadFile(filepath.Join(target, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotIgnore, wantIgnore) {
		t.Fatalf("project-init.sh installed wrong .gitignore:\ngot:\n%s\nwant:\n%s", gotIgnore, wantIgnore)
	}
	if strings.Contains(string(gotIgnore), "/bin/") || strings.Contains(string(gotIgnore), "/coverage/") {
		t.Fatalf("project-init.sh leaked repo build ignores: %q", string(gotIgnore))
	}
}
