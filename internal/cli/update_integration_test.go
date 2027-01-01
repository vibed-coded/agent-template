//go:build integration

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIntegrationUpdateIsolatedWorkspaceFlow(t *testing.T) {
	h := newHarness(t)
	mockData := filepath.Join(h.root, "update-mock.json")
	mockLog := filepath.Join(h.root, "update-mock.log")
	h.installMockHCAndGH(mockData, mockLog)

	repo := h.createBareRepo("update-flow.git")
	ws := filepath.Join(h.root, "ws")
	if code, out, errOut := h.run(h.root, "init", repo, ws, "--no-wiki", "--json"); code != 0 {
		t.Fatalf("init failed (%d): out=%s err=%s", code, out, errOut)
	}

	// Capture initial main/ commit so we can verify update never mutates main/.
	headBefore := strings.TrimSpace(h.git(filepath.Join(ws, "main"), "rev-parse", "HEAD"))
	manifestPath := filepath.Join(ws, filepath.FromSlash(manifestRelPath))
	m, err := loadManifest(manifestPath)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate an older scaffold version for .gitignore (clean fast-forward),
	// a local edit on AGENTS.md (conflict preserving baseline),
	// and a deleted docs/COVERAGE.md (backfill).
	oldIgnore := []byte("# old scaffold ignore\n")
	m.ScaffoldVersion = "0.0.1-prev"
	m.Files[".gitignore"] = ManifestEntry{SHA256: sha256Hex(oldIgnore), Mode: "0644", Status: "managed"}
	if err := writeManifest(manifestPath, m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".gitignore"), oldIgnore, 0o644); err != nil {
		t.Fatal(err)
	}
	localAgents := []byte("# local customized AGENTS.md\n")
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), localAgents, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(ws, "docs", "COVERAGE.md")); err != nil {
		t.Fatal(err)
	}

	agentsBaseline := m.Files["AGENTS.md"]

	// Dry-run leaves workspace unchanged.
	code, out, errOut := h.run(ws, "update", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("update --dry-run failed (%d): out=%s err=%s", code, out, errOut)
	}
	dry := readJSON[updateResult](t, out)
	if dry.ManifestUpdated || len(dry.Conflicts) != 1 {
		t.Fatalf("unexpected dry-run envelope: %+v", dry)
	}

	// Real update fast-forwards .gitignore, backfills docs/COVERAGE.md, keeps AGENTS.md.
	code, out, errOut = h.run(ws, "update", "--json")
	if code != 0 {
		t.Fatalf("update failed (%d): out=%s err=%s", code, out, errOut)
	}
	res := readJSON[updateResult](t, out)
	if !res.OK || !res.ManifestUpdated || res.HerdrTemplatesTouched {
		t.Fatalf("unexpected update result: %+v", res)
	}
	byPath := map[string]string{}
	for _, f := range res.Files {
		byPath[f.Path] = f.Disposition
	}
	if byPath[".gitignore"] != "updated" || byPath["AGENTS.md"] != "conflict" || byPath["docs/COVERAGE.md"] != "created" {
		t.Fatalf("unexpected dispositions: %+v", byPath)
	}
	if got, _ := os.ReadFile(filepath.Join(ws, ".gitignore")); !bytes.Equal(got, readEmbeddedFile(t, ".gitignore")) {
		t.Fatalf(".gitignore was not fast-forwarded")
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "AGENTS.md")); !bytes.Equal(got, localAgents) {
		t.Fatalf("local AGENTS.md edit was overwritten")
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "docs", "COVERAGE.md")); !bytes.Equal(got, readEmbeddedFile(t, "docs/COVERAGE.md")) {
		t.Fatalf("docs/COVERAGE.md was not backfilled")
	}

	// Verify main/ is untouched and doctor still detects AGENTS.md drift from preserved baseline.
	headAfter := strings.TrimSpace(h.git(filepath.Join(ws, "main"), "rev-parse", "HEAD"))
	if headAfter != headBefore {
		t.Fatalf("main/ HEAD changed during update: before=%s after=%s", headBefore, headAfter)
	}
	afterManifest, err := loadManifest(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if afterManifest.Files["AGENTS.md"] != agentsBaseline {
		t.Fatalf("AGENTS.md baseline changed across conflict: got=%+v want=%+v", afterManifest.Files["AGENTS.md"], agentsBaseline)
	}
	code, out, errOut = h.run(ws, "doctor", "--json")
	if code != 0 {
		t.Fatalf("doctor failed (%d): out=%s err=%s", code, out, errOut)
	}
	doc := readJSON[doctorResult](t, out)
	foundAgentsDrift := false
	for _, c := range doc.Checks {
		if c.Name == "workspace:manifest" && c.Status == "warn" && strings.Contains(c.Detail, "modified: AGENTS.md") && !strings.Contains(c.Detail, "COVERAGE.md") && !strings.Contains(c.Detail, ".gitignore") {
			foundAgentsDrift = true
		}
	}
	if !foundAgentsDrift {
		t.Fatalf("expected doctor drift solely on AGENTS.md, got %+v", doc.Checks)
	}
}
