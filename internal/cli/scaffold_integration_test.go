//go:build integration

package cli

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	scaffold "github.com/vibed-coded/gantry"
)

func TestIntegrationFreshWorkspaceInitAndIsolatedTemplateInstall(t *testing.T) {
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

func TestIntegrationManifestKeysAndReinitPreservesOverrides(t *testing.T) {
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

func TestIntegrationScriptProjectInitUsesScaffoldOverridesAndFallback(t *testing.T) {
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
