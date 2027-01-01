package cli

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	scaffold "github.com/vibed-coded/gantry"
)

func readEmbeddedFile(t *testing.T, specPath string) []byte {
	t.Helper()
	for _, spec := range scaffold.ProjectFiles {
		if spec.Path == specPath {
			data, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
			if err != nil {
				t.Fatalf("read embedded %s: %v", spec.SourcePath(), err)
			}
			return data
		}
	}
	t.Fatalf("unknown scaffold path %q", specPath)
	return nil
}

func setupUpdateWorkspace(t *testing.T, m *Manifest) string {
	t.Helper()
	ws := t.TempDir()
	for _, d := range []string{"main", "worktrees", "wiki", "docs", ".gantry"} {
		if err := os.MkdirAll(filepath.Join(ws, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(ws, "main", "keep.txt"), []byte("main sentinel\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "worktrees", "keep.txt"), []byte("worktrees sentinel\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "wiki", "keep.txt"), []byte("wiki sentinel\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m != nil {
		if err := writeManifest(filepath.Join(ws, filepath.FromSlash(manifestRelPath)), m); err != nil {
			t.Fatal(err)
		}
	}
	return ws
}

func assertSentinelsUntouched(t *testing.T, ws string) {
	t.Helper()
	for rel, want := range map[string]string{
		"main/keep.txt":      "main sentinel\n",
		"worktrees/keep.txt": "worktrees sentinel\n",
		"wiki/keep.txt":      "wiki sentinel\n",
	} {
		got, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Fatalf("protected file %s changed: got=%q err=%v", rel, string(got), err)
		}
	}
}

func TestUpdateCleanUpgradeAndIdempotentRerun(t *testing.T) {
	h := newHarness(t)
	oldAgents := []byte("# old agents\n")
	oldIgnore := []byte("main/\n")
	oldCov := []byte("# old coverage\n")
	removedScript := []byte("# old removed script\n")

	m := &Manifest{
		SchemaVersion:   manifestSchema,
		ScaffoldVersion: "0.0.1-old",
		InstalledAt:     "2026-01-01T00:00:00Z",
		RepoURL:         "https://example.invalid/repo.git",
		Files: map[string]ManifestEntry{
			"AGENTS.md":         {SHA256: sha256Hex(oldAgents), Mode: "0644", Status: "managed"},
			".gitignore":        {SHA256: sha256Hex(oldIgnore), Mode: "0644", Status: "managed"},
			"docs/COVERAGE.md":  {SHA256: sha256Hex(oldCov), Mode: "0644", Status: "managed"},
			"scripts/wt-new.sh": {SHA256: sha256Hex(removedScript), Mode: "0755", Status: "managed"},
		},
	}
	ws := setupUpdateWorkspace(t, m)
	for rel, content := range map[string][]byte{
		"AGENTS.md":         oldAgents,
		".gitignore":        oldIgnore,
		"docs/COVERAGE.md":  oldCov,
		"scripts/wt-new.sh": removedScript,
	} {
		full := filepath.Join(ws, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	code, out, errOut := h.run(h.root, "update", "--dir", ws, "--json")
	if code != 0 {
		t.Fatalf("update failed (%d): out=%s err=%s", code, out, errOut)
	}
	res := readJSON[updateResult](t, out)
	if !res.OK || res.DryRun || !res.ManifestUpdated || res.HerdrTemplatesTouched {
		t.Fatalf("unexpected update result: %+v", res)
	}
	if res.PreviousVersion != "0.0.1-old" || len(res.Conflicts) != 0 || res.Remediation != "" {
		t.Fatalf("unexpected version/conflict metadata: %+v", res)
	}
	// Deterministic sorted order across scaffold.ProjectFiles.
	wantPaths := []string{".gitignore", "AGENTS.md", "docs/COVERAGE.md"}
	if len(res.Files) != len(wantPaths) {
		t.Fatalf("expected %d files, got %+v", len(wantPaths), res.Files)
	}
	for i, want := range wantPaths {
		if res.Files[i].Path != want || res.Files[i].Disposition != "updated" {
			t.Fatalf("file[%d]: got %+v, want path=%s updated", i, res.Files[i], want)
		}
		disk, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(want)))
		if err != nil || !bytes.Equal(disk, readEmbeddedFile(t, want)) {
			t.Fatalf("file %s not updated to embedded content: err=%v", want, err)
		}
	}

	// Removed managed file, protected dirs, and Herdr templates are untouched.
	if got, err := os.ReadFile(filepath.Join(ws, "scripts", "wt-new.sh")); err != nil || !bytes.Equal(got, removedScript) {
		t.Fatalf("removed managed file was modified or deleted: err=%v", err)
	}
	assertSentinelsUntouched(t, ws)
	if _, err := os.Stat(filepath.Join(h.xdgConfig, "herdr-core")); !os.IsNotExist(err) {
		t.Fatalf("update must not touch Herdr config directory")
	}

	// Manifest preserves RepoURL and removed entry, updates managed hashes.
	manifestPath := filepath.Join(ws, filepath.FromSlash(manifestRelPath))
	updatedManifest, err := loadManifest(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if updatedManifest.RepoURL != m.RepoURL || updatedManifest.Files["scripts/wt-new.sh"] != m.Files["scripts/wt-new.sh"] {
		t.Fatalf("manifest dropped repo_url or removed entry: %+v", updatedManifest)
	}
	for _, want := range wantPaths {
		if updatedManifest.Files[want].SHA256 != sha256Hex(readEmbeddedFile(t, want)) {
			t.Fatalf("manifest hash for %s not updated: %+v", want, updatedManifest.Files[want])
		}
	}

	manifestBeforeRerun, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	// Re-run is completely idempotent and does not rewrite the manifest.
	code, out, errOut = h.run(ws, "update", "--json")
	if code != 0 {
		t.Fatalf("rerun update failed (%d): out=%s err=%s", code, out, errOut)
	}
	rerun := readJSON[updateResult](t, out)
	if rerun.ManifestUpdated || len(rerun.Conflicts) != 0 {
		t.Fatalf("expected no manifest update or conflicts on rerun: %+v", rerun)
	}
	for _, f := range rerun.Files {
		if f.Disposition != "unchanged" {
			t.Fatalf("expected unchanged on rerun, got %+v", f)
		}
	}
	manifestAfterRerun, err := os.ReadFile(manifestPath)
	if err != nil || !bytes.Equal(manifestAfterRerun, manifestBeforeRerun) {
		t.Fatalf("manifest changed on idempotent rerun: err=%v", err)
	}
}

func TestUpdateConflictsBackfillUserOwnedAndHumanOutput(t *testing.T) {
	h := newHarness(t)
	oldAgents := []byte("# old agents\n")
	localAgents := []byte("# custom local agents\n")
	oldIgnore := []byte("main/\n# user-owned ignore\n")
	oldCov := []byte("# old coverage\n")

	m := &Manifest{
		SchemaVersion:   manifestSchema,
		ScaffoldVersion: "0.0.1-old",
		InstalledAt:     "2026-01-01T00:00:00Z",
		Files: map[string]ManifestEntry{
			"AGENTS.md":        {SHA256: sha256Hex(oldAgents), Mode: "0644", Status: "managed"},
			".gitignore":       {SHA256: sha256Hex(oldIgnore), Mode: "0644", Status: "user_owned"},
			"docs/COVERAGE.md": {SHA256: sha256Hex(oldCov), Mode: "0644", Status: "managed"},
		},
	}
	ws := setupUpdateWorkspace(t, m)
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), localAgents, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".gitignore"), []byte("# user modified ignore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// docs/COVERAGE.md intentionally omitted to test missing-file backfill.

	// Dry-run first: zero mutations, reports would_create / conflict / skipped_user_owned.
	manifestPath := filepath.Join(ws, filepath.FromSlash(manifestRelPath))
	manifestBefore, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	code, out, errOut := h.run(ws, "update", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run failed (%d): out=%s err=%s", code, out, errOut)
	}
	dry := readJSON[updateResult](t, out)
	if !dry.OK || !dry.DryRun || dry.ManifestUpdated || len(dry.Conflicts) != 1 || dry.Conflicts[0] != "AGENTS.md" {
		t.Fatalf("unexpected dry-run result: %+v", dry)
	}
	byPath := map[string]string{}
	for _, f := range dry.Files {
		byPath[f.Path] = f.Disposition
	}
	if byPath["AGENTS.md"] != "conflict" || byPath[".gitignore"] != "skipped_user_owned" || byPath["docs/COVERAGE.md"] != "would_create" {
		t.Fatalf("unexpected dry-run dispositions: %+v", byPath)
	}
	if _, err := os.Stat(filepath.Join(ws, "docs", "COVERAGE.md")); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not backfill missing file")
	}
	if after, _ := os.ReadFile(manifestPath); !bytes.Equal(after, manifestBefore) {
		t.Fatalf("dry-run must not mutate manifest")
	}

	// Real update in human mode.
	code, out, errOut = h.run(ws, "update")
	if code != 0 {
		t.Fatalf("update failed (%d): out=%s err=%s", code, out, errOut)
	}
	for _, want := range []string{
		"CONFLICT (kept local): AGENTS.md",
		"SKIPPED_USER_OWNED:    .gitignore",
		"CREATED:               docs/COVERAGE.md",
		"Remediation:",
		"Manifest updated:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("human update output missing %q:\n%s", want, out)
		}
	}

	// Verify local edit, user_owned file, backfill, and preserved baseline hash.
	if got, _ := os.ReadFile(filepath.Join(ws, "AGENTS.md")); !bytes.Equal(got, localAgents) {
		t.Fatalf("local AGENTS.md edit was overwritten: %q", string(got))
	}
	if got, _ := os.ReadFile(filepath.Join(ws, ".gitignore")); string(got) != "# user modified ignore\n" {
		t.Fatalf("user_owned .gitignore was overwritten: %q", string(got))
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "docs", "COVERAGE.md")); !bytes.Equal(got, readEmbeddedFile(t, "docs/COVERAGE.md")) {
		t.Fatalf("docs/COVERAGE.md was not backfilled with embedded content")
	}
	updatedManifest, err := loadManifest(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if updatedManifest.ScaffoldVersion != m.ScaffoldVersion {
		t.Fatalf("partial upgrade with unresolved conflict bumped scaffold_version: got=%q want=%q", updatedManifest.ScaffoldVersion, m.ScaffoldVersion)
	}
	if updatedManifest.Files["AGENTS.md"] != m.Files["AGENTS.md"] {
		t.Fatalf("prior managed baseline for AGENTS.md was not preserved: got=%+v want=%+v", updatedManifest.Files["AGENTS.md"], m.Files["AGENTS.md"])
	}
	if updatedManifest.Files[".gitignore"] != m.Files[".gitignore"] {
		t.Fatalf("user_owned entry for .gitignore changed: got=%+v want=%+v", updatedManifest.Files[".gitignore"], m.Files[".gitignore"])
	}
	if updatedManifest.Files["docs/COVERAGE.md"].SHA256 != sha256Hex(readEmbeddedFile(t, "docs/COVERAGE.md")) {
		t.Fatalf("backfilled docs/COVERAGE.md hash not updated")
	}

	// Re-run keeps conflict and does not mutate manifest.
	manifestAfterUpdate, _ := os.ReadFile(manifestPath)
	code, out, errOut = h.run(ws, "update")
	if code != 0 || !strings.Contains(out, "Manifest unchanged:") || !strings.Contains(out, "CONFLICT (kept local): AGENTS.md") {
		t.Fatalf("rerun with unresolved conflict unexpected (%d): out=%s err=%s", code, out, errOut)
	}
	if got, _ := os.ReadFile(manifestPath); !bytes.Equal(got, manifestAfterUpdate) {
		t.Fatalf("rerun with unresolved conflict mutated manifest")
	}

	// Manual resolution (user adopts embedded AGENTS.md) reconciles baseline hash and advances version.
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), readEmbeddedFile(t, "AGENTS.md"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = h.run(ws, "update", "--json")
	if code != 0 {
		t.Fatalf("post-resolution update failed (%d): out=%s err=%s", code, out, errOut)
	}
	resolved := readJSON[updateResult](t, out)
	if !resolved.ManifestUpdated || len(resolved.Conflicts) != 0 {
		t.Fatalf("expected clean baseline reconciliation, got %+v", resolved)
	}
	reconciled, _ := loadManifest(manifestPath)
	if reconciled.ScaffoldVersion != ScaffoldVersion() {
		t.Fatalf("expected scaffold_version to advance after conflict resolution: got=%q want=%q", reconciled.ScaffoldVersion, ScaffoldVersion())
	}
	if reconciled.Files["AGENTS.md"].SHA256 != sha256Hex(readEmbeddedFile(t, "AGENTS.md")) {
		t.Fatalf("expected reconciled hash for AGENTS.md, got %+v", reconciled.Files["AGENTS.md"])
	}
	assertSentinelsUntouched(t, ws)
}

func TestUpdatePartialUpgradePreservesScaffoldVersion(t *testing.T) {
	h := newHarness(t)
	oldAgents := []byte("# old agents\n")
	localAgents := []byte("# customized agents\n")
	oldIgnore := []byte("# old ignore\n")
	oldCov := []byte("# old coverage\n")

	m := &Manifest{
		SchemaVersion:   manifestSchema,
		ScaffoldVersion: "0.0.1-old",
		InstalledAt:     "2026-01-01T00:00:00Z",
		Files: map[string]ManifestEntry{
			"AGENTS.md":        {SHA256: sha256Hex(oldAgents), Mode: "0644", Status: "managed"},
			".gitignore":       {SHA256: sha256Hex(oldIgnore), Mode: "0644", Status: "managed"},
			"docs/COVERAGE.md": {SHA256: sha256Hex(oldCov), Mode: "0644", Status: "managed"},
		},
	}
	ws := setupUpdateWorkspace(t, m)
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), localAgents, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".gitignore"), oldIgnore, 0o644); err != nil {
		t.Fatal(err)
	}
	// docs/COVERAGE.md left missing to verify backfill alongside an updated file and conflict.

	code, out, errOut := h.run(ws, "update", "--json")
	if code != 0 {
		t.Fatalf("partial update failed (%d): out=%s err=%s", code, out, errOut)
	}
	res := readJSON[updateResult](t, out)
	if !res.OK || !res.ManifestUpdated || len(res.Conflicts) != 1 || res.Conflicts[0] != "AGENTS.md" {
		t.Fatalf("unexpected partial update result: %+v", res)
	}
	byPath := map[string]string{}
	for _, f := range res.Files {
		byPath[f.Path] = f.Disposition
	}
	if byPath[".gitignore"] != "updated" || byPath["docs/COVERAGE.md"] != "created" || byPath["AGENTS.md"] != "conflict" {
		t.Fatalf("unexpected partial update dispositions: %+v", byPath)
	}

	manifestPath := filepath.Join(ws, filepath.FromSlash(manifestRelPath))
	after, err := loadManifest(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if after.ScaffoldVersion != m.ScaffoldVersion {
		t.Fatalf("partial upgrade must not bump scaffold_version while conflicts remain: got=%q want=%q", after.ScaffoldVersion, m.ScaffoldVersion)
	}
	if after.Files["AGENTS.md"] != m.Files["AGENTS.md"] {
		t.Fatalf("AGENTS.md baseline changed across conflict: got=%+v want=%+v", after.Files["AGENTS.md"], m.Files["AGENTS.md"])
	}
	if after.Files[".gitignore"].SHA256 != sha256Hex(readEmbeddedFile(t, ".gitignore")) {
		t.Fatalf(".gitignore hash not updated")
	}
	if after.Files["docs/COVERAGE.md"].SHA256 != sha256Hex(readEmbeddedFile(t, "docs/COVERAGE.md")) {
		t.Fatalf("docs/COVERAGE.md hash not updated")
	}
}

func TestUpdateDryRunReportsWouldUpdateAndMissingUserOwnedSkipped(t *testing.T) {
	h := newHarness(t)
	oldAgents := []byte("# old agents\n")
	m := &Manifest{
		SchemaVersion:   manifestSchema,
		ScaffoldVersion: "0.0.1-old",
		InstalledAt:     "2026-01-01T00:00:00Z",
		Files: map[string]ManifestEntry{
			"AGENTS.md":  {SHA256: sha256Hex(oldAgents), Mode: "0644", Status: "managed"},
			".gitignore": {SHA256: sha256Hex([]byte("x")), Mode: "0644", Status: "user_owned"},
		},
	}
	ws := setupUpdateWorkspace(t, m)
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), oldAgents, 0o644); err != nil {
		t.Fatal(err)
	}
	// .gitignore is user_owned and missing -> must not be recreated.
	// docs/COVERAGE.md is untracked and missing -> would_create.

	code, out, errOut := h.run(ws, "update", "--dry-run")
	if code != 0 {
		t.Fatalf("dry-run human failed (%d): out=%s err=%s", code, out, errOut)
	}
	for _, want := range []string{"DRY RUN:", "WOULD_UPDATE:", "WOULD_CREATE:", "SKIPPED_USER_OWNED:", "1 would update, 1 would create, 0 unchanged, 0 conflict(s), 1 skipped (user-owned)"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry-run human output missing %q:\n%s", want, out)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "AGENTS.md")); !bytes.Equal(got, oldAgents) {
		t.Fatalf("dry-run modified AGENTS.md")
	}
	if _, err := os.Stat(filepath.Join(ws, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("dry-run recreated missing user_owned .gitignore")
	}

	// Real update still skips missing user_owned file.
	code, out, errOut = h.run(ws, "update", "--json")
	if code != 0 {
		t.Fatalf("update failed (%d): out=%s err=%s", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(ws, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("update recreated missing user_owned .gitignore")
	}
}

func TestUpdateUntrackedLocalFiles(t *testing.T) {
	h := newHarness(t)
	m := &Manifest{
		SchemaVersion:   manifestSchema,
		ScaffoldVersion: "0.0.1",
		InstalledAt:     "2026-01-01T00:00:00Z",
		Files:           map[string]ManifestEntry{},
	}
	ws := setupUpdateWorkspace(t, m)
	customIgnore := []byte("# my untracked gitignore\n")
	if err := os.WriteFile(filepath.Join(ws, ".gitignore"), customIgnore, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), readEmbeddedFile(t, "AGENTS.md"), 0o644); err != nil {
		t.Fatal(err)
	}
	// docs/COVERAGE.md missing and untracked -> created.

	code, out, errOut := h.run(ws, "update", "--json")
	if code != 0 {
		t.Fatalf("update failed (%d): out=%s err=%s", code, out, errOut)
	}
	res := readJSON[updateResult](t, out)
	byPath := map[string]string{}
	for _, f := range res.Files {
		byPath[f.Path] = f.Disposition
	}
	if byPath[".gitignore"] != "conflict" || byPath["AGENTS.md"] != "unchanged" || byPath["docs/COVERAGE.md"] != "created" {
		t.Fatalf("unexpected untracked dispositions: %+v", byPath)
	}
	if got, _ := os.ReadFile(filepath.Join(ws, ".gitignore")); !bytes.Equal(got, customIgnore) {
		t.Fatalf("untracked .gitignore was overwritten")
	}
	updated, err := loadManifest(filepath.Join(ws, filepath.FromSlash(manifestRelPath)))
	if err != nil {
		t.Fatal(err)
	}
	if _, guessed := updated.Files[".gitignore"]; guessed {
		t.Fatalf("update must not guess ownership for conflicting untracked file")
	}
	if updated.Files["AGENTS.md"].Status != "managed" || updated.Files["docs/COVERAGE.md"].Status != "managed" {
		t.Fatalf("expected matching and created untracked files recorded as managed: %+v", updated.Files)
	}
}

func TestUpdateFailsClosedOnInvalidUnsupportedAndAbsentManifests(t *testing.T) {
	h := newHarness(t)

	// Absent manifest without legacy manifest.
	emptyWS := setupUpdateWorkspace(t, nil)
	code, out, _ := h.run(emptyWS, "update", "--json")
	if code == 0 || !strings.Contains(out, "not found") || !strings.Contains(out, "will not guess ownership") {
		t.Fatalf("expected absent manifest failure, got code=%d out=%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(emptyWS, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("absent manifest update must not create scaffold files")
	}

	// Absent primary manifest with legacy manifest present: refuse without migrating or modifying legacy.
	legacyWS := setupUpdateWorkspace(t, nil)
	legacyDir := filepath.Join(legacyWS, ".agent-template")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyBody := []byte(`{"schema_version":1,"files":{}}` + "\n")
	legacyPath := filepath.Join(legacyDir, "manifest.json")
	if err := os.WriteFile(legacyPath, legacyBody, 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = h.run(legacyWS, "update", "--json")
	if code == 0 || !strings.Contains(out, "legacy") || !strings.Contains(out, "not performed") {
		t.Fatalf("expected legacy manifest refusal, got code=%d out=%s", code, out)
	}
	if got, _ := os.ReadFile(legacyPath); !bytes.Equal(got, legacyBody) {
		t.Fatalf("legacy manifest was mutated")
	}

	cases := []struct {
		name string
		body string
		want string
	}{
		{"invalid_json", "{bad-json", "parse manifest"},
		{"trailing_garbage", `{"schema_version":1,"files":{}}{"extra":true}`, "after top-level value"},
		{"missing_schema", `{"files":{}}`, "missing schema_version"},
		{"schema_zero", `{"schema_version":0,"files":{}}`, "unsupported manifest schema_version 0"},
		{"schema_two_with_unknown_field", `{"schema_version":2,"future":true,"files":{}}`, "unsupported manifest schema_version 2"},
		{"unknown_field_v1", `{"schema_version":1,"future":true,"files":{}}`, "unknown field"},
		{"missing_files", `{"schema_version":1}`, "files must be a JSON object"},
		{"null_files", `{"schema_version":1,"files":null}`, "files must be a JSON object"},
		{"invalid_status", `{"schema_version":1,"files":{"AGENTS.md":{"sha256":"abc","mode":"0644","status":"deprecated"}}}`, "unsupported status"},
		{"missing_managed_sha", `{"schema_version":1,"files":{"AGENTS.md":{"sha256":"","mode":"0644","status":"managed"}}}`, "missing sha256"},
		{"traversal_path", `{"schema_version":1,"files":{"../evil.txt":{"sha256":"abc","mode":"0644","status":"managed"}}}`, "unsafe scaffold path"},
		{"absolute_path", `{"schema_version":1,"files":{"/etc/passwd":{"sha256":"abc","mode":"0644","status":"managed"}}}`, "unsafe scaffold path"},
		{"dot_clean_mismatch", `{"schema_version":1,"files":{"docs/../AGENTS.md":{"sha256":"abc","mode":"0644","status":"managed"}}}`, "unsafe scaffold path"},
		{"backslash_path", `{"schema_version":1,"files":{"docs\\COVERAGE.md":{"sha256":"abc","mode":"0644","status":"managed"}}}`, "unsafe scaffold path"},
		{"main_path", `{"schema_version":1,"files":{"main/README.md":{"sha256":"abc","mode":"0644","status":"managed"}}}`, "protected directory main/"},
		{"worktrees_path", `{"schema_version":1,"files":{"worktrees/a/b":{"sha256":"abc","mode":"0644","status":"managed"}}}`, "protected directory worktrees/"},
		{"wiki_path", `{"schema_version":1,"files":{"wiki/Home.md":{"sha256":"abc","mode":"0644","status":"managed"}}}`, "protected directory wiki/"},
		{"gantry_path", `{"schema_version":1,"files":{".gantry/manifest.json":{"sha256":"abc","mode":"0644","status":"managed"}}}`, "protected directory .gantry/"},
		{"legacy_dir_path", `{"schema_version":1,"files":{".agent-template/manifest.json":{"sha256":"abc","mode":"0644","status":"managed"}}}`, "protected directory .agent-template/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := setupUpdateWorkspace(t, nil)
			if err := os.WriteFile(filepath.Join(ws, filepath.FromSlash(manifestRelPath)), []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
			code, out, _ := h.run(ws, "update", "--json")
			if code == 0 {
				t.Fatalf("expected failure for %s, got code=0 out=%s", tc.name, out)
			}
			env := readJSON[errorEnvelope](t, out)
			if env.OK || !strings.Contains(env.Error, tc.want) {
				t.Fatalf("%s: expected error containing %q, got %+v", tc.name, tc.want, env)
			}
			if _, err := os.Stat(filepath.Join(ws, "AGENTS.md")); !os.IsNotExist(err) {
				t.Fatalf("%s: failed update created scaffold files", tc.name)
			}
			assertSentinelsUntouched(t, ws)
		})
	}
}

func TestUpdateRejectsSymlinksAndNonRegularPaths(t *testing.T) {
	h := newHarness(t)
	oldAgents := []byte("# old agents\n")
	validManifest := &Manifest{
		SchemaVersion:   manifestSchema,
		ScaffoldVersion: "0.0.1-old",
		InstalledAt:     "2026-01-01T00:00:00Z",
		Files: map[string]ManifestEntry{
			"AGENTS.md":        {SHA256: sha256Hex(oldAgents), Mode: "0644", Status: "managed"},
			".gitignore":       {SHA256: sha256Hex([]byte("old")), Mode: "0644", Status: "managed"},
			"docs/COVERAGE.md": {SHA256: sha256Hex([]byte("old")), Mode: "0644", Status: "managed"},
		},
	}

	// 1. Symlinked .gantry/ directory.
	wsGantrySym := t.TempDir()
	extGantry := t.TempDir()
	if err := os.Symlink(extGantry, filepath.Join(wsGantrySym, ".gantry")); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(wsGantrySym, "update", "--json"); code == 0 || !strings.Contains(out, "real directory") {
		t.Fatalf("expected symlinked .gantry/ rejection, got code=%d out=%s", code, out)
	}

	// 2. Symlinked .gantry/manifest.json.
	wsManSym := setupUpdateWorkspace(t, nil)
	victim := filepath.Join(h.root, "manifest-victim.txt")
	if err := os.WriteFile(victim, []byte("untouched\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(wsManSym, filepath.FromSlash(manifestRelPath))); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(wsManSym, "update", "--json"); code == 0 || !strings.Contains(out, "not a regular file") {
		t.Fatalf("expected symlinked manifest rejection, got code=%d out=%s", code, out)
	}
	if got, _ := os.ReadFile(victim); string(got) != "untouched\n" {
		t.Fatalf("external manifest victim modified: %q", string(got))
	}

	// 3. Symlinked docs/ parent directory.
	wsDocsSym := setupUpdateWorkspace(t, validManifest)
	if err := os.RemoveAll(filepath.Join(wsDocsSym, "docs")); err != nil {
		t.Fatal(err)
	}
	extDocs := t.TempDir()
	if err := os.Symlink(extDocs, filepath.Join(wsDocsSym, "docs")); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(wsDocsSym, "update", "--json"); code == 0 || !strings.Contains(out, "real directory") {
		t.Fatalf("expected symlinked docs/ rejection, got code=%d out=%s", code, out)
	}
	if entries, err := os.ReadDir(extDocs); err != nil || len(entries) != 0 {
		t.Fatalf("external docs/ directory was mutated: entries=%v err=%v", entries, err)
	}

	// 4. Symlinked target file docs/COVERAGE.md must fail before mutating earlier AGENTS.md.
	wsTargetSym := setupUpdateWorkspace(t, validManifest)
	if err := os.WriteFile(filepath.Join(wsTargetSym, "AGENTS.md"), oldAgents, 0o644); err != nil {
		t.Fatal(err)
	}
	targetVictim := filepath.Join(h.root, "target-victim.md")
	if err := os.WriteFile(targetVictim, []byte("keep external\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(targetVictim, filepath.Join(wsTargetSym, "docs", "COVERAGE.md")); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(wsTargetSym, "update", "--json"); code == 0 || !strings.Contains(out, "not a regular file") {
		t.Fatalf("expected symlinked target rejection, got code=%d out=%s", code, out)
	}
	if got, _ := os.ReadFile(targetVictim); string(got) != "keep external\n" {
		t.Fatalf("external target victim modified: %q", string(got))
	}
	if got, _ := os.ReadFile(filepath.Join(wsTargetSym, "AGENTS.md")); !bytes.Equal(got, oldAgents) {
		t.Fatalf("AGENTS.md was mutated despite later symlink failure")
	}

	// 5. Directory where a regular scaffold file is expected.
	wsDirAtFile := setupUpdateWorkspace(t, validManifest)
	if err := os.MkdirAll(filepath.Join(wsDirAtFile, "AGENTS.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(wsDirAtFile, "update", "--json"); code == 0 || !strings.Contains(out, "not a regular file") {
		t.Fatalf("expected directory-at-file rejection, got code=%d out=%s", code, out)
	}
}

func TestUpdateUsageValidationAndPathHelper(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"update", "--help"}, 0},
		{[]string{"update", "extra"}, 1},
		{[]string{"update", "--unknown"}, 1},
		{[]string{"update", "--dir", filepath.Join(h.root, "missing"), "--json"}, 1},
	} {
		if code, _, _ := h.run(h.root, tc.args...); code != tc.code {
			t.Errorf("args %v: got exit %d, want %d", tc.args, code, tc.code)
		}
	}

	filePath := filepath.Join(h.root, "not-a-dir")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(h.root, "update", "--dir", filePath, "--json"); code == 0 || !strings.Contains(out, "not a directory") {
		t.Fatalf("expected not-a-directory error, got code=%d out=%s", code, out)
	}

	for _, bad := range []string{"", "docs\x00x", ".", "..", "docs/"} {
		if err := validateScaffoldRelPath(bad); err == nil {
			t.Errorf("expected validateScaffoldRelPath(%q) to fail", bad)
		}
	}
	if err := validateScaffoldRelPath("scripts/wt-new.sh"); err != nil {
		t.Errorf("expected removed script relative path to be valid, got %v", err)
	}
}
