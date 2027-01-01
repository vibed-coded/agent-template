package cli

import (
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
		"golang",
		"embedded python",
		"multiline shell",
		"readme",
	}
	// Match standalone bin/ or coverage/ directory tokens without false-matching prose like "coverage/threshold".
	dirRe := regexp.MustCompile("(^|[\\s`\"'(])/?(?:bin|coverage)/([\\s`\"')]|$)")

	all := append(append([]scaffold.FileSpec{}, scaffold.ProjectFiles...), scaffold.HerdrTemplates...)
	for _, spec := range all {
		raw, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
		if err != nil {
			t.Fatalf("read embedded %s: %v", spec.SourcePath(), err)
		}
		lower := strings.ToLower(string(raw))
		if !strings.HasPrefix(spec.Path, "hc/templates/") && strings.Contains(lower, "gantry") {
			t.Errorf("workspace asset %s contains a Gantry-specific tooling assumption", spec.Path)
		}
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

	// Capture Markdown link targets `[text](target)` so relative doc links can be resolved against embedded files.
	mdLinkRe := regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)
	// Capture backtick-quoted repo paths and script names so unembedded references must be marked optional.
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
	// Reject any hardcoded numeric default threshold so target projects supply their own COVERAGE_MIN.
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
