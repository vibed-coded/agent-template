//go:build integration

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIntegrationCheckBaselineMatchesScriptBehavior(t *testing.T) {
	h := newHarness(t)
	repo := filepath.Join(h.root, "baseline-repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	h.git(h.root, "init", "-b", "main", repo)
	protected := []string{"docs/ascii.md", "docs/café notes.md", "docs/ white space\tfixture.md", baselineManifestPath}
	var manifest strings.Builder
	for _, path := range protected {
		fmt.Fprintf(&manifest, "- `%s`\n", path)
		if path != baselineManifestPath {
			writeCheckFile(t, repo, path, "protected content\n")
		}
	}
	writeCheckFile(t, repo, baselineManifestPath, manifest.String())
	writeCheckFile(t, repo, "00-unlisted.md", "unlisted\n")
	h.git(repo, "add", "--", ".")
	h.git(repo, "commit", "-m", "add baseline fixtures")
	h.env["BASE_REF"] = "HEAD"

	for _, quotePath := range []string{"default", "false"} {
		t.Run("quotePath_"+quotePath, func(t *testing.T) {
			if quotePath == "false" {
				h.git(repo, "config", "core.quotePath", "false")
			}
			h.env["ALLOW_BASELINE_CHANGES"] = "0"
			code, out, errOut := h.run(repo, "check-baseline")
			if code != 0 || out != "OK: no baseline documents deleted or renamed relative to HEAD.\n" || errOut != "" {
				t.Fatalf("clean baseline: code=%d out=%q err=%q", code, out, errOut)
			}

			for _, path := range protected[:3] {
				if err := os.Remove(filepath.Join(repo, filepath.FromSlash(path))); err != nil {
					t.Fatal(err)
				}
				code, out, errOut = h.run(repo, "check-baseline")
				want := "ERROR: baseline document deleted: " + path + "\n"
				if code != 1 || out != "" || !strings.Contains(errOut, want) {
					t.Fatalf("delete %q: code=%d out=%q err=%q", path, code, out, errOut)
				}
				h.env["ALLOW_BASELINE_CHANGES"] = "1"
				code, out, errOut = h.run(repo, "check-baseline")
				if code != 0 || out != "" || !strings.Contains(errOut, "WARNING: baseline changes allowed") {
					t.Fatalf("allowed delete %q: code=%d out=%q err=%q", path, code, out, errOut)
				}
				h.env["ALLOW_BASELINE_CHANGES"] = "0"
				h.git(repo, "checkout", "--", path)
			}

			// An unlisted rename must not consume the following protected rename fields.
			h.git(repo, "mv", "--", "00-unlisted.md", "01-renamed unlisted.md")
			if code, out, errOut := h.run(repo, "check-baseline"); code != 0 || out == "" || errOut != "" {
				t.Fatalf("unlisted rename: code=%d out=%q err=%q", code, out, errOut)
			}
			for _, path := range protected[:3] {
				destination := strings.TrimSuffix(path, ".md") + " renamed.md"
				h.git(repo, "mv", "--", path, destination)
				code, out, errOut = h.run(repo, "check-baseline")
				want := "ERROR: baseline document renamed: " + path + " -> " + destination + "\n"
				if code != 1 || out != "" || !strings.Contains(errOut, want) {
					t.Fatalf("rename %q: code=%d out=%q err=%q", path, code, out, errOut)
				}
				h.env["ALLOW_BASELINE_CHANGES"] = "1"
				code, out, errOut = h.run(repo, "check-baseline")
				if code != 0 || !strings.Contains(errOut, "WARNING: baseline changes allowed") {
					t.Fatalf("allowed rename %q: code=%d out=%q err=%q", path, code, out, errOut)
				}
				h.env["ALLOW_BASELINE_CHANGES"] = "0"
				h.git(repo, "mv", "--", destination, path)
			}
			h.git(repo, "mv", "--", "01-renamed unlisted.md", "00-unlisted.md")
		})
	}

	// Entries present only in BASE_REF remain protected after local manifest edits.
	writeCheckFile(t, repo, baselineManifestPath, "- `docs/local-only.md`\n")
	if err := os.Remove(filepath.Join(repo, "docs", "ascii.md")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := h.run(repo, "check-baseline"); code != 1 || !strings.Contains(errOut, "docs/ascii.md") {
		t.Fatalf("base-only entry was not protected: code=%d err=%q", code, errOut)
	}
	h.git(repo, "checkout", "--", ".")
	h.env["BASE_REF"] = "refs/heads/does-not-exist"
	if code, out, errOut := h.run(repo, "check-baseline"); code != 1 || out != "" || !strings.Contains(errOut, "cannot resolve BASE_REF") {
		t.Fatalf("invalid BASE_REF: code=%d out=%q err=%q", code, out, errOut)
	}
	h.env["BASE_REF"] = "HEAD"
	if err := os.Remove(filepath.Join(repo, filepath.FromSlash(baselineManifestPath))); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := h.run(repo, "check-baseline"); code != 1 || !strings.Contains(errOut, "baseline manifest is missing or renamed") {
		t.Fatalf("missing manifest: code=%d err=%q", code, errOut)
	}
	h.env["ALLOW_BASELINE_CHANGES"] = "1"
	if code, _, errOut := h.run(repo, "check-baseline"); code != 0 || !strings.Contains(errOut, "WARNING: baseline changes allowed") {
		t.Fatalf("allowed missing manifest: code=%d err=%q", code, errOut)
	}
}

func TestIntegrationCheckMainCleanExitCodes(t *testing.T) {
	h := newHarness(t)
	if code, _, errOut := h.run(h.root, "check-main-clean"); code != 1 || !strings.Contains(errOut, "not a git clone") {
		t.Fatalf("missing main: code=%d err=%q", code, errOut)
	}
	repo := h.createBareRepo("native-main-check.git")
	workspace := filepath.Join(h.root, "native-main-workspace")
	if code, out, errOut := h.run(h.root, "init", repo, workspace, "--no-wiki"); code != 0 {
		t.Fatalf("init: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := h.run(workspace, "check-main-clean"); code != 0 || !strings.Contains(out, "clean and detached") || errOut != "" {
		t.Fatalf("detached main: code=%d out=%q err=%q", code, out, errOut)
	}
	mainDir := filepath.Join(workspace, "main")
	h.git(mainDir, "checkout", "-b", "accidental-branch")
	if code, out, errOut := h.run(workspace, "check-main-clean", "."); code != 2 || out != "" || !strings.Contains(errOut, "WARN:") || !strings.Contains(errOut, "checkout --detach") {
		t.Fatalf("attached main: code=%d out=%q err=%q", code, out, errOut)
	}
	h.git(mainDir, "checkout", "--detach")
	writeCheckFile(t, mainDir, "dirty.txt", "preserve me\n")
	if code, out, errOut := h.run(h.root, "check-main-clean", workspace); code != 1 || out != "" || !strings.Contains(errOut, "uncommitted changes") || !strings.Contains(errOut, "?? dirty.txt") {
		t.Fatalf("dirty main: code=%d out=%q err=%q", code, out, errOut)
	}
}
