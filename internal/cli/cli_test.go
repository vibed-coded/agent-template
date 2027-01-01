package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	scaffold "github.com/vibed-coded/gantry"
)

type mockState struct {
	Terminals             []mockTerminal `json:"terminals"`
	PRs                   []mockPR       `json:"prs,omitempty"`
	GHError               bool           `json:"gh_error,omitempty"`
	MissingSupervisor     bool           `json:"missing_supervisor,omitempty"`
	SupervisorUnsent      bool           `json:"supervisor_unsent,omitempty"`
	SupervisorWrongRole   bool           `json:"supervisor_wrong_role,omitempty"`
	SupervisorLaunchError bool           `json:"supervisor_launch_error,omitempty"`
}

type mockTerminal struct {
	Address string            `json:"address"`
	CWD     string            `json:"cwd"`
	Parent  string            `json:"parent"`
	State   string            `json:"state"`
	Labels  map[string]string `json:"labels"`
}

type mockPR struct {
	HeadRefName       string `json:"headRefName"`
	IsCrossRepository bool   `json:"isCrossRepository"`
	State             string `json:"state"`
	Number            int    `json:"number"`
	URL               string `json:"url"`
}

// TestMockCLIHelper implements mocked `hc` and `gh` binaries using the standard
// Go os/exec test helper pattern (no embedded Python, zero real terminals/network).
func TestMockCLIHelper(t *testing.T) {
	if os.Getenv("GO_WANT_MOCK_CLI") != "1" {
		return
	}
	idx := -1
	for i, arg := range os.Args {
		if arg == "--" {
			idx = i
			break
		}
	}
	if idx < 0 || idx+1 >= len(os.Args) {
		os.Exit(2)
	}
	tool := os.Args[idx+1]
	args := os.Args[idx+2:]
	os.Exit(runMockCLI(tool, args, os.Getenv("MOCK_DATA"), os.Getenv("MOCK_LOG"), os.Stdout, os.Stderr))
}

func runMockCLI(tool string, args []string, dataPath, logPath string, stdout, stderr io.Writer) int {

	if logPath != "" {
		entry := append([]string{tool}, args...)
		line, _ := json.Marshal(entry)
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = f.Write(append(line, '\n'))
			_ = f.Close()
		}
	}

	var st mockState
	if raw, err := os.ReadFile(dataPath); err == nil {
		_ = json.Unmarshal(raw, &st)
	}

	if tool == "gh" {
		if st.GHError {
			return 1
		}
		if st.PRs == nil {
			st.PRs = []mockPR{}
		}
		_ = json.NewEncoder(stdout).Encode(st.PRs)
		return 0
	}

	if tool != "hc" || len(args) == 0 {
		return 2
	}

	switch args[0] {
	case "templates":
		if len(args) > 1 && args[1] == "--json" {
			templates := []map[string]string{{"name": "implementer"}}
			if !st.MissingSupervisor {
				templates = append(templates, map[string]string{"name": "supervisor"})
			}
			_ = json.NewEncoder(stdout).Encode(map[string]any{"templates": templates})
		} else {
			fmt.Fprintln(stdout, "implementer\nreviewer\nsupervisor\nwiki")
		}
		return 0
	case "run":
		if st.SupervisorLaunchError {
			fmt.Fprintln(stderr, "launch failed")
			return 1
		}
		role := "supervisor"
		if st.SupervisorWrongRole {
			role = ""
		}
		_ = json.NewEncoder(stdout).Encode(map[string]any{
			"address": "t42", "template": role,
			"first_message": map[string]any{"sent": !st.SupervisorUnsent, "reason": "not ready"},
		})
		return 0
	case "ls":
		for _, a := range args {
			if a == "--table" {
				fmt.Fprintln(stdout, "ADDRESS\tSTATE\tROLE")
				for _, term := range st.Terminals {
					role := term.Labels["role"]
					if role == "" {
						role = "-"
					}
					fmt.Fprintf(stdout, "%s\t%s\t%s\n", term.Address, term.State, role)
				}
				return 0
			}
		}
		terms := st.Terminals
		for i := 0; i < len(args); i++ {
			if args[i] == "--label" && i+1 < len(args) {
				k, v, ok := strings.Cut(args[i+1], "=")
				i++
				if !ok {
					continue
				}
				var filtered []mockTerminal
				for _, term := range terms {
					if term.Labels[k] == v {
						filtered = append(filtered, term)
					}
				}
				terms = filtered
			}
		}
		// Match real `hc ls`: labels live in `hc get`, not necessarily in `hc ls`.
		type lsTerm struct {
			Address string `json:"address"`
			CWD     string `json:"cwd"`
			Parent  string `json:"parent"`
			State   string `json:"state"`
		}
		out := make([]lsTerm, 0, len(terms))
		for _, term := range terms {
			out = append(out, lsTerm{
				Address: term.Address,
				CWD:     term.CWD,
				Parent:  term.Parent,
				State:   term.State,
			})
		}
		_ = json.NewEncoder(stdout).Encode(map[string]any{"terminals": out})
		return 0
	case "get":
		addr := args[len(args)-1]
		for _, term := range st.Terminals {
			if term.Address == addr {
				if term.Labels == nil {
					term.Labels = map[string]string{}
				}
				_ = json.NewEncoder(stdout).Encode(term)
				return 0
			}
		}
		return 3
	case "kill", "rm":
		if len(args) < 2 {
			return 2
		}
		addr := args[1]
		found := -1
		for i, term := range st.Terminals {
			if term.Address == addr {
				found = i
				break
			}
		}
		if found < 0 {
			return 3
		}
		if args[0] == "kill" {
			st.Terminals[found].State = "finished"
		} else {
			st.Terminals = append(st.Terminals[:found], st.Terminals[found+1:]...)
		}
		raw, _ := json.Marshal(st)
		_ = os.WriteFile(dataPath, raw, 0o644)
		return 0
	default:
		return 2
	}
}

type testHarness struct {
	t           *testing.T
	root        string
	binDir      string
	xdgConfig   string
	xdgState    string
	homeDir     string
	env         map[string]string
	runExternal func(dir, name string, args ...string) (cmdResult, error)
}

func newHarness(t *testing.T) *testHarness {
	t.Helper()
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	xdgConfig := filepath.Join(root, "xdg-config")
	xdgState := filepath.Join(root, "xdg-state")
	homeDir := filepath.Join(root, "home")
	for _, d := range []string{binDir, xdgConfig, xdgState, homeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	return &testHarness{
		t:         t,
		root:      root,
		binDir:    binDir,
		xdgConfig: xdgConfig,
		xdgState:  xdgState,
		homeDir:   homeDir,
		env: map[string]string{
			"PATH":            binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME":            homeDir,
			"XDG_CONFIG_HOME": xdgConfig,
			"XDG_STATE_HOME":  xdgState,
			"HC_TERMINAL_ID":  "t1",
		},
	}
}

func (h *testHarness) run(cwd string, args ...string) (int, string, string) {
	h.t.Helper()
	var stdout, stderr bytes.Buffer
	app := &App{
		Stdout:      &stdout,
		Stderr:      &stderr,
		Getenv:      func(k string) string { return h.env[k] },
		Getwd:       func() (string, error) { return cwd, nil },
		Now:         func() time.Time { return time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC) },
		runExternal: h.runExternal,
	}
	code := app.Run(args)
	return code, stdout.String(), stderr.String()
}

func (h *testHarness) git(dir string, args ...string) string {
	h.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + h.homeDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Test User",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test User",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		h.t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return string(out)
}

func (h *testHarness) createBareRepo(name string) string {
	h.t.Helper()
	bare := filepath.Join(h.root, name)
	seed := filepath.Join(h.root, name+"-seed")
	if err := os.MkdirAll(seed, 0o755); err != nil {
		h.t.Fatalf("mkdir seed: %v", err)
	}
	h.git(h.root, "init", "--bare", "-b", "main", bare)
	h.git(seed, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(seed, "README.md"), []byte("# "+name+"\n"), 0o644); err != nil {
		h.t.Fatalf("write seed README: %v", err)
	}
	h.git(seed, "add", "README.md")
	h.git(seed, "commit", "-m", "initial commit")
	h.git(seed, "remote", "add", "origin", bare)
	h.git(seed, "push", "-u", "origin", "main")
	h.git(bare, "symbolic-ref", "HEAD", "refs/heads/main")
	return bare
}

func (h *testHarness) installMockHCAndGH(mockDataPath, mockLogPath string) {
	h.t.Helper()
	testBin, err := os.Executable()
	if err != nil {
		h.t.Fatalf("os.Executable: %v", err)
	}
	for _, name := range []string{"hc", "gh"} {
		dest := filepath.Join(h.binDir, name)
		wrapper := fmt.Sprintf("#!/bin/sh\nGO_WANT_MOCK_CLI=1 exec %q -test.run=^TestMockCLIHelper$ -- %s \"$@\"\n", testBin, name)
		if err := os.WriteFile(dest, []byte(wrapper), 0o755); err != nil {
			h.t.Fatalf("write wrapper %s: %v", dest, err)
		}
	}
	h.runExternal = func(dir, name string, args ...string) (cmdResult, error) {
		var stdout, stderr bytes.Buffer
		code := runMockCLI(name, args, mockDataPath, mockLogPath, &stdout, &stderr)
		result := cmdResult{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: code}
		if code != 0 {
			return result, fmt.Errorf("%s exited with status %d", name, code)
		}
		return result, nil
	}
}

func (h *testHarness) saveMock(path string, st mockState) {
	h.t.Helper()
	raw, err := json.Marshal(st)
	if err != nil {
		h.t.Fatalf("marshal mock state: %v", err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		h.t.Fatalf("write mock state: %v", err)
	}
}

func readJSON[T any](t *testing.T, raw string) T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("invalid JSON output: %v\nraw:\n%s", err, raw)
	}
	return out
}

func readCalls(t *testing.T, logPath string) [][]string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read mock log: %v", err)
	}
	var calls [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var row []string
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("decode call line %q: %v", line, err)
		}
		calls = append(calls, row)
	}
	return calls
}

func mutationCalls(t *testing.T, logPath string) [][]string {
	t.Helper()
	var out [][]string
	for _, call := range readCalls(t, logPath) {
		if len(call) >= 2 && call[0] == "hc" && (call[1] == "kill" || call[1] == "rm") {
			out = append(out, call)
		}
	}
	return out
}

func TestEmbeddedAssetsMatchCanonicalRootFiles(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs repo root: %v", err)
	}
	all := append(append([]scaffold.FileSpec{}, scaffold.ProjectFiles...), scaffold.HerdrTemplates...)
	for _, spec := range all {
		embedded, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
		if err != nil {
			t.Fatalf("read embedded %s: %v", spec.SourcePath(), err)
		}
		disk, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(spec.SourcePath())))
		if err != nil {
			t.Fatalf("read disk %s: %v", spec.SourcePath(), err)
		}
		if !bytes.Equal(embedded, disk) {
			t.Errorf("embedded asset %s (%s) does not match canonical file on disk", spec.Path, spec.SourcePath())
		}
	}
}

func TestInjectedVersionAndWorkspaceMakefile(t *testing.T) {
	old := releaseVersion
	t.Cleanup(func() { releaseVersion = old })
	releaseVersion = "v9.8.7"
	h := newHarness(t)
	for _, args := range [][]string{{"version"}, {"--version"}, {"--skill"}} {
		code, out, errOut := h.run(h.root, args...)
		if code != 0 || !strings.Contains(out, "gantry v9.8.7") {
			t.Fatalf("%v: code=%d out=%q err=%q", args, code, out, errOut)
		}
	}
	releaseVersion = ""
	if got := ScaffoldVersion(); got == "" || got == "v9.8.7" {
		t.Fatalf("invalid development fallback: %q", got)
	}
	repo := h.createBareRepo("workspace-makefile.git")
	target := filepath.Join(h.root, "workspace-makefile")
	if code, out, errOut := h.run(h.root, "init", repo, target, "--no-wiki"); code != 0 {
		t.Fatalf("init: code=%d out=%q err=%q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(target, "Makefile")); !os.IsNotExist(err) {
		t.Fatalf("source Makefile should not be copied into workspace: %v", err)
	}
}

func TestTopLevelUsageAndVersion(t *testing.T) {
	h := newHarness(t)
	if code, _, _ := h.run(h.root); code != 2 {
		t.Fatalf("expected exit 2 on empty args, got %d", code)
	}
	if code, out, _ := h.run(h.root, "--help"); code != 0 || !strings.Contains(out, "Usage: gantry") {
		t.Fatalf("expected usage on --help, got code=%d out=%s", code, out)
	}
	if code, out, _ := h.run(h.root, "version"); code != 0 || !strings.Contains(out, "gantry ") {
		t.Fatalf("expected version string, got code=%d out=%s", code, out)
	}
	if code, _, errOut := h.run(h.root, "nonexistent"); code != 2 || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("expected unknown command exit 2, got code=%d err=%s", code, errOut)
	}
}

func TestInitDryRunMakesNoMutations(t *testing.T) {
	h := newHarness(t)
	repo := h.createBareRepo("demo.git")
	target := filepath.Join(h.root, "dry-workspace")

	// Human dry-run
	code, out, errOut := h.run(h.root, "init", repo, target, "--dry-run")
	if code != 0 || !strings.Contains(out, "DRY RUN") || !strings.Contains(out, "Herdr templates were NOT modified") {
		t.Fatalf("human init --dry-run unexpected (%d): %s %s", code, out, errOut)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("human dry-run must not create target directory %s", target)
	}

	// JSON dry-run
	code, out, errOut = h.run(h.root, "init", repo, target, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("init --dry-run --json failed (%d): %s %s", code, out, errOut)
	}
	res := readJSON[initResult](t, out)
	if !res.OK || !res.DryRun || res.HerdrTemplatesTouched {
		t.Fatalf("unexpected dry-run envelope: %+v", res)
	}
	if res.Wiki.Status != "planned_if_available" {
		t.Fatalf("expected planned_if_available wiki status, got %q", res.Wiki.Status)
	}
	for _, f := range res.Files {
		if f.Status != "would_create" {
			t.Fatalf("expected would_create for %s, got %s", f.Path, f.Status)
		}
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create target directory %s", target)
	}
	if _, err := os.Stat(filepath.Join(h.xdgConfig, "herdr-core")); !os.IsNotExist(err) {
		t.Fatalf("init --dry-run must not touch XDG_CONFIG_HOME/herdr-core")
	}
}

func TestInitIdempotenceNoOverwriteAndBackfill(t *testing.T) {
	h := newHarness(t)
	repo := h.createBareRepo("app.git")
	target := filepath.Join(h.root, "app-work")

	// 1. Fresh init
	code, out, errOut := h.run(h.root, "init", repo, target, "--json")
	if code != 0 {
		t.Fatalf("first init failed (%d): %s %s", code, out, errOut)
	}
	first := readJSON[initResult](t, out)
	if !first.OK || first.DryRun || !first.Main.Detached || !first.Main.Clean {
		t.Fatalf("unexpected first init result: %+v", first)
	}
	if first.Wiki.Status != "skipped_unavailable" {
		t.Fatalf("expected skipped_unavailable wiki, got %q", first.Wiki.Status)
	}
	if first.HerdrTemplatesTouched {
		t.Fatalf("init must never touch Herdr templates")
	}
	if _, err := os.Stat(filepath.Join(h.xdgConfig, "herdr-core")); !os.IsNotExist(err) {
		t.Fatalf("init created herdr-core directory unexpectedly")
	}
	if _, err := os.Stat(first.ManifestPath); err != nil {
		t.Fatalf("expected manifest at %s: %v", first.ManifestPath, err)
	}

	// 2. Second init is completely idempotent
	code, out, errOut = h.run(h.root, "init", repo, target, "--json")
	if code != 0 {
		t.Fatalf("second init failed (%d): %s %s", code, out, errOut)
	}
	second := readJSON[initResult](t, out)
	if len(second.Conflicts) != 0 {
		t.Fatalf("expected zero conflicts on idempotent re-init, got %v", second.Conflicts)
	}
	for _, f := range second.Files {
		if f.Status != "unchanged" {
			t.Fatalf("expected unchanged for %s, got %s", f.Path, f.Status)
		}
	}

	// A managed document is backfilled with the original content if missing.
	docPath := filepath.Join(target, "docs", "COVERAGE.md")
	docBefore, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(docPath); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = h.run(h.root, "init", repo, target, "--json")
	if code != 0 {
		t.Fatalf("init document backfill failed (%d): %s %s", code, out, errOut)
	}
	if docAfter, err := os.ReadFile(docPath); err != nil || !bytes.Equal(docAfter, docBefore) {
		t.Fatalf("document not backfilled with original content: %v", err)
	}

	// 3. Local edit preserved and reported as conflict; missing file backfilled
	agentsPath := filepath.Join(target, "AGENTS.md")
	covPath := filepath.Join(target, "docs", "COVERAGE.md")
	if err := os.WriteFile(agentsPath, []byte("# local agents\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ignorePath := filepath.Join(target, ".gitignore")
	if err := os.WriteFile(ignorePath, []byte("# local ignore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(covPath); err != nil {
		t.Fatal(err)
	}

	code, out, errOut = h.run(h.root, "init", repo, target, "--json")
	if code != 0 {
		t.Fatalf("third init failed (%d): %s %s", code, out, errOut)
	}
	third := readJSON[initResult](t, out)
	if len(third.Conflicts) != 2 {
		t.Fatalf("expected 2 conflicts, got %v", third.Conflicts)
	}
	statusByPath := map[string]string{}
	for _, f := range third.Files {
		statusByPath[f.Path] = f.Status
	}
	if statusByPath["AGENTS.md"] != "conflict" || statusByPath[".gitignore"] != "conflict" {
		t.Fatalf("expected conflict statuses, got %+v", statusByPath)
	}
	if statusByPath["docs/COVERAGE.md"] != "created" {
		t.Fatalf("expected docs/COVERAGE.md backfilled as created, got %s", statusByPath["docs/COVERAGE.md"])
	}
	if b, _ := os.ReadFile(agentsPath); string(b) != "# local agents\n" {
		t.Fatalf("AGENTS.md local edit was overwritten")
	}
	if b, _ := os.ReadFile(ignorePath); string(b) != "# local ignore\n" {
		t.Fatalf(".gitignore local edit was overwritten")
	}

	// Human output reports conflict explicitly too.
	code, out, errOut = h.run(h.root, "init", repo, target)
	if code != 0 || !strings.Contains(out, "CONFLICT (kept local): AGENTS.md") {
		t.Fatalf("expected human conflict notice, got code=%d out=%s err=%s", code, out, errOut)
	}

	// 4. Doctor detects managed drift from preserved manifest hashes
	mockData := filepath.Join(h.root, "mock.json")
	mockLog := filepath.Join(h.root, "mock.log")
	h.installMockHCAndGH(mockData, mockLog)
	code, out, errOut = h.run(target, "doctor", "--json")
	if code != 0 {
		t.Fatalf("doctor failed (%d): %s %s", code, out, errOut)
	}
	doc := readJSON[doctorResult](t, out)
	foundDrift := false
	for _, c := range doc.Checks {
		if c.Name == "workspace:manifest" && c.Status == "warn" && strings.Contains(c.Detail, "AGENTS.md") {
			foundDrift = true
		}
	}
	if !foundDrift {
		t.Fatalf("expected doctor manifest drift warning for AGENTS.md, got %+v", doc.Checks)
	}
}

func TestLegacyManifestFallbackAndNonDestructiveMigration(t *testing.T) {
	h := newHarness(t)
	repo := h.createBareRepo("legacy.git")
	target := filepath.Join(h.root, "legacy-work")
	if code, out, errOut := h.run(h.root, "init", repo, target, "--no-wiki", "--json"); code != 0 {
		t.Fatalf("init failed (%d): %s %s", code, out, errOut)
	}

	currentDir := filepath.Join(target, ".gantry")
	legacyDir := filepath.Join(target, ".agent-template")
	if err := os.Rename(currentDir, legacyDir); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(legacyDir, "manifest.json")
	legacyBefore, err := os.ReadFile(legacyPath)
	if err != nil {
		t.Fatal(err)
	}

	mockData := filepath.Join(h.root, "legacy-mock.json")
	mockLog := filepath.Join(h.root, "legacy-mock.log")
	h.installMockHCAndGH(mockData, mockLog)
	code, out, errOut := h.run(target, "doctor", "--json")
	if code != 0 {
		t.Fatalf("doctor with legacy manifest failed (%d): %s %s", code, out, errOut)
	}
	doc := readJSON[doctorResult](t, out)
	foundLegacy := false
	for _, check := range doc.Checks {
		if check.Name == "workspace:manifest" && check.Status == "ok" && strings.Contains(check.Detail, "legacy") && strings.Contains(check.Detail, legacyPath) {
			foundLegacy = true
		}
	}
	if !foundLegacy {
		t.Fatalf("expected doctor to read legacy manifest, got %+v", doc.Checks)
	}

	// A local conflict must retain its original managed hash from the legacy manifest.
	agentsPath := filepath.Join(target, "AGENTS.md")
	if err := os.WriteFile(agentsPath, []byte("# local legacy edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = h.run(h.root, "init", repo, target, "--no-wiki", "--json")
	if code != 0 {
		t.Fatalf("legacy workspace re-init failed (%d): %s %s", code, out, errOut)
	}
	res := readJSON[initResult](t, out)
	currentPath := filepath.Join(currentDir, "manifest.json")
	if res.ManifestPath != currentPath {
		t.Fatalf("expected new manifest path %s, got %s", currentPath, res.ManifestPath)
	}
	currentManifest, err := loadManifest(currentPath)
	if err != nil {
		t.Fatal(err)
	}
	legacyManifest, err := loadManifest(legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if currentManifest.Files["AGENTS.md"] != legacyManifest.Files["AGENTS.md"] {
		t.Fatalf("legacy managed hash was not preserved: current=%+v legacy=%+v", currentManifest.Files["AGENTS.md"], legacyManifest.Files["AGENTS.md"])
	}
	legacyAfter, err := os.ReadFile(legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(legacyAfter, legacyBefore) {
		t.Fatalf("legacy manifest was modified during migration")
	}
	if content, err := os.ReadFile(agentsPath); err != nil || string(content) != "# local legacy edit\n" {
		t.Fatalf("local edit was not preserved: %q, %v", content, err)
	}

	// Once both manifests exist, the current path takes precedence.
	if path, legacy := resolveManifestReadPath(target); path != currentPath || legacy {
		t.Fatalf("expected current manifest precedence, got path=%s legacy=%v", path, legacy)
	}
}

func TestLooksLikeWorkspaceWithLegacyManifest(t *testing.T) {
	root := t.TempDir()
	legacyDir := filepath.Join(root, ".agent-template")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "manifest.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !looksLikeWorkspace(root) {
		t.Fatalf("legacy manifest should identify an existing workspace")
	}
}

func TestTemplateStateManifestPath(t *testing.T) {
	env := map[string]string{
		"HOME":           "/home/test",
		"XDG_STATE_HOME": "/state",
	}
	app := &App{Getenv: func(key string) string { return env[key] }}
	if got, want := app.templateStateManifestPath(false), filepath.Join("/state", "gantry", "templates-manifest.json"); got != want {
		t.Fatalf("XDG state path: got %s want %s", got, want)
	}
	env["XDG_STATE_HOME"] = ""
	if got, want := app.templateStateManifestPath(false), filepath.Join("/home/test", ".local", "state", "gantry", "templates-manifest.json"); got != want {
		t.Fatalf("home state path: got %s want %s", got, want)
	}
	if got := app.templateStateManifestPath(true); got != "" {
		t.Fatalf("isolated config must not write home state, got %s", got)
	}
}

func TestInitWikiOptionalAndNoWikiFlag(t *testing.T) {
	h := newHarness(t)
	repo := h.createBareRepo("service.git")
	_ = h.createBareRepo("service.wiki.git")

	// With --no-wiki, skip cloning wiki even though it exists.
	targetNoWiki := filepath.Join(h.root, "service-no-wiki")
	code, out, errOut := h.run(h.root, "init", repo, targetNoWiki, "--no-wiki", "--json")
	if code != 0 {
		t.Fatalf("init --no-wiki failed (%d): %s %s", code, out, errOut)
	}
	resNoWiki := readJSON[initResult](t, out)
	if resNoWiki.Wiki.Status != "skipped_by_flag" {
		t.Fatalf("expected skipped_by_flag, got %q", resNoWiki.Wiki.Status)
	}
	if _, err := os.Stat(filepath.Join(targetNoWiki, "wiki")); !os.IsNotExist(err) {
		t.Fatalf("wiki/ should not exist when --no-wiki is passed")
	}

	// Without --no-wiki, clone wiki/ and keep it on re-init.
	targetWithWiki := filepath.Join(h.root, "service-with-wiki")
	code, out, errOut = h.run(h.root, "init", repo, targetWithWiki, "--json")
	if code != 0 {
		t.Fatalf("init with wiki failed (%d): %s %s", code, out, errOut)
	}
	resWithWiki := readJSON[initResult](t, out)
	if resWithWiki.Wiki.Status != "cloned" {
		t.Fatalf("expected wiki cloned, got %q", resWithWiki.Wiki.Status)
	}
	if _, err := os.Stat(filepath.Join(targetWithWiki, "wiki", ".git")); err != nil {
		t.Fatalf("expected wiki/.git to exist: %v", err)
	}
	code, out, errOut = h.run(h.root, "init", repo, targetWithWiki, "--json")
	if code != 0 {
		t.Fatalf("re-init with wiki failed (%d): %s %s", code, out, errOut)
	}
	if got := readJSON[initResult](t, out).Wiki.Status; got != "exists" {
		t.Fatalf("expected wiki exists on re-init, got %q", got)
	}
}

func TestInitDualUseAndOriginMismatchErrors(t *testing.T) {
	h := newHarness(t)
	repoA := h.createBareRepo("alpha.git")
	repoB := h.createBareRepo("beta.git")

	// Refuse initializing inside an existing git working tree.
	existingClone := filepath.Join(h.root, "alpha-clone")
	h.git(h.root, "clone", repoA, existingClone)
	code, out, errOut := h.run(existingClone, "init", repoA, "--json")
	if code == 0 {
		t.Fatalf("expected init inside git clone to fail")
	}
	e := readJSON[errorEnvelope](t, out)
	if e.OK || !strings.Contains(e.Error, "existing git repository") || !strings.Contains(e.Error, "workspace root") {
		t.Fatalf("expected actionable dual-use error, got %+v (stderr: %s)", e, errOut)
	}

	// Refuse initializing a nested non-existent subdir inside an existing git repo too.
	code, out, _ = h.run(h.root, "init", repoA, filepath.Join(existingClone, "nested-ws"), "--json")
	if code == 0 || !strings.Contains(out, "existing git repository") {
		t.Fatalf("expected nested dir inside git repo to be refused, got code=%d out=%s", code, out)
	}

	// Refuse re-init with mismatched origin URL.
	ws := filepath.Join(h.root, "alpha-work")
	if code, _, errOut := h.run(h.root, "init", repoA, ws); code != 0 {
		t.Fatalf("init alpha failed: %s", errOut)
	}
	code, out, _ = h.run(h.root, "init", repoB, ws, "--json")
	if code == 0 {
		t.Fatalf("expected mismatched origin init to fail")
	}
	e = readJSON[errorEnvelope](t, out)
	if !strings.Contains(e.Error, "does not match requested repo") {
		t.Fatalf("expected origin mismatch error, got %+v", e)
	}
}

func TestHCInstallExplicitConflictForceAndSymlinkSafety(t *testing.T) {
	h := newHarness(t)
	tplDir := filepath.Join(h.xdgConfig, "herdr-core", "templates")

	// Dry run creates nothing.
	code, out, errOut := h.run(h.root, "hc", "install", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("hc install --dry-run failed: %s %s", out, errOut)
	}
	if _, err := os.Stat(tplDir); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create template dir")
	}

	// First explicit install creates regular files + state manifest.
	code, out, errOut = h.run(h.root, "hc", "install", "--json")
	if code != 0 {
		t.Fatalf("hc install failed: %s %s", out, errOut)
	}
	inst := readJSON[hcInstallResult](t, out)
	if !inst.OK || inst.ConfigDir != tplDir || len(inst.Files) != len(scaffold.HerdrTemplates) {
		t.Fatalf("unexpected hc install result: %+v", inst)
	}
	wantStatePath := filepath.Join(h.xdgState, "gantry", "templates-manifest.json")
	if inst.StateManifestPath != wantStatePath {
		t.Fatalf("state manifest path: got %q want %q", inst.StateManifestPath, wantStatePath)
	}
	if _, err := os.Stat(inst.StateManifestPath); err != nil {
		t.Fatalf("expected state manifest file: %v", err)
	}

	// Second install is unchanged (human mode includes role-activation note).
	code, out, errOut = h.run(h.root, "hc", "install")
	if code != 0 || !strings.Contains(out, "Installing templates does not activate a role") {
		t.Fatalf("second hc install human mode failed (%d): %s %s", code, out, errOut)
	}

	// Modify one template and symlink another; install without --force must refuse.
	supPath := filepath.Join(tplDir, "supervisor.md")
	if err := os.WriteFile(supPath, []byte("custom supervisor\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	extTarget := filepath.Join(h.root, "external-reviewer.md")
	if err := os.WriteFile(extTarget, []byte("keep external untouched\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	revPath := filepath.Join(tplDir, "reviewer.md")
	if err := os.Remove(revPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(extTarget, revPath); err != nil {
		t.Fatal(err)
	}

	code, out, _ = h.run(h.root, "hc", "install", "--json")
	if code == 0 {
		t.Fatalf("expected hc install to refuse overwriting local edit and symlink")
	}
	conflictRes := readJSON[hcInstallResult](t, out)
	if conflictRes.OK || len(conflictRes.Conflicts) != 2 {
		t.Fatalf("expected 2 conflicts, got %+v", conflictRes)
	}
	if b, _ := os.ReadFile(supPath); string(b) != "custom supervisor\n" {
		t.Fatalf("local supervisor.md was overwritten without --force")
	}

	// With --force, replaces both and leaves external symlink target untouched.
	code, out, errOut = h.run(h.root, "hc", "install", "--force", "--json")
	if code != 0 {
		t.Fatalf("hc install --force failed: %s %s", out, errOut)
	}
	if info, err := os.Lstat(revPath); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("expected reviewer.md to become a regular file after --force")
	}
	if b, _ := os.ReadFile(extTarget); string(b) != "keep external untouched\n" {
		t.Fatalf("symlink target file must never be mutated by hc install --force")
	}

	// Explicit --config-dir isolation must not write state manifest.
	customDir := filepath.Join(h.root, "isolated-tpls")
	h.env["XDG_STATE_HOME"] = ""
	code, out, errOut = h.run(h.root, "hc", "install", "--config-dir", customDir, "--json")
	if code != 0 {
		t.Fatalf("hc install --config-dir failed: %s %s", out, errOut)
	}
	if res := readJSON[hcInstallResult](t, out); res.StateManifestPath != "" {
		t.Fatalf("expected no state manifest when config-dir is isolated without XDG_STATE_HOME")
	}
}

func TestDoctorMissingToolsAndDirtyOrAttachedMain(t *testing.T) {
	// Missing git/hc/gh on PATH.
	hMissing := newHarness(t)
	emptyBin := filepath.Join(hMissing.root, "empty-bin")
	if err := os.MkdirAll(emptyBin, 0o755); err != nil {
		t.Fatal(err)
	}
	hMissing.env["PATH"] = emptyBin

	code, out, _ := hMissing.run(hMissing.root, "doctor", "--json")
	if code == 0 {
		t.Fatalf("expected doctor to fail when git/hc/gh missing")
	}
	doc := readJSON[doctorResult](t, out)
	missing := map[string]bool{}
	for _, c := range doc.Checks {
		if c.Status == "fail" {
			missing[c.Name] = true
		}
	}
	for _, req := range []string{"tool:git", "tool:hc", "tool:gh"} {
		if !missing[req] {
			t.Errorf("expected doctor fail for %s, got %+v", req, doc.Checks)
		}
	}
	for _, check := range doc.Checks {
		if check.Name == "tool:bash" || check.Name == "tool:python3" {
			t.Errorf("native doctor must not check legacy interpreter %q", check.Name)
		}
	}
	if code, out, _ := hMissing.run(hMissing.root, "init", "https://example.invalid/r.git", filepath.Join(hMissing.root, "x"), "--json"); code == 0 || !strings.Contains(out, "git not found") {
		t.Fatalf("expected actionable missing git error from init, got code=%d out=%s", code, out)
	}

	// Dirty / attached main/ detected by doctor and wt new.
	h := newHarness(t)
	mockData := filepath.Join(h.root, "mock.json")
	mockLog := filepath.Join(h.root, "mock.log")
	h.installMockHCAndGH(mockData, mockLog)
	repo := h.createBareRepo("maincheck.git")
	ws := filepath.Join(h.root, "ws")
	if code, _, errOut := h.run(h.root, "init", repo, ws); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}

	// Human doctor works from outside via --dir.
	if code, out, errOut := h.run(h.root, "doctor", "--dir", ws); code != 0 || !strings.Contains(out, "workspace:main") {
		t.Fatalf("expected human doctor --dir pass, got code=%d out=%s err=%s", code, out, errOut)
	}

	mainDir := filepath.Join(ws, "main")
	// Attach branch
	h.git(mainDir, "checkout", "-b", "accidental-branch")
	code, out, _ = h.run(ws, "doctor", "--json")
	if code == 0 || !strings.Contains(out, "checkout --detach") {
		t.Fatalf("expected doctor failure with detach hint, got code=%d out=%s", code, out)
	}
	if code, out, _ = h.run(ws, "wt", "new", "--json", "feat", "1", "test"); code == 0 || !strings.Contains(out, "checkout --detach") {
		t.Fatalf("expected wt new to fail on attached branch, got code=%d out=%s", code, out)
	}

	// Detach then dirty main/
	h.git(mainDir, "checkout", "--detach")
	if err := os.WriteFile(filepath.Join(mainDir, "dirty.txt"), []byte("oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = h.run(ws, "doctor", "--json")
	if code == 0 || !strings.Contains(out, "uncommitted changes") {
		t.Fatalf("expected doctor failure on dirty main/, got code=%d out=%s", code, out)
	}
}

func TestWorktreeLifecycleAndStatus(t *testing.T) {
	h := newHarness(t)
	mockData := filepath.Join(h.root, "mock.json")
	mockLog := filepath.Join(h.root, "mock.log")
	h.installMockHCAndGH(mockData, mockLog)
	repo := h.createBareRepo("lifecycle.git")
	ws := filepath.Join(h.root, "ws")

	if code, _, errOut := h.run(h.root, "init", repo, ws); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}

	// The dedicated native check accepts a clean, detached canonical clone.
	if code, out, errOut := h.run(ws, "check-main-clean"); code != 0 || !strings.Contains(out, "clean and detached") {
		t.Fatalf("check-main-clean failed (%d): %s %s", code, out, errOut)
	}

	// Create worktree via the native CLI.
	code, out, errOut := h.run(ws, "wt", "new", "--json", "feat", "42", "demo")
	if code != 0 {
		t.Fatalf("wt new failed (%d): %s %s", code, out, errOut)
	}
	created := readJSON[wtNewResult](t, out)
	if !created.OK || created.Branch != "feat/42-demo" || created.WorktreeName != "feat-42-demo" {
		t.Fatalf("unexpected wt new result: %+v", created)
	}

	// List worktrees via CLI (JSON + human).
	code, out, errOut = h.run(ws, "wt", "list", "--json")
	if code != 0 {
		t.Fatalf("wt list failed (%d): %s %s", code, out, errOut)
	}
	list := readJSON[wtListResult](t, out)
	if len(list.Worktrees) != 2 {
		t.Fatalf("expected 2 worktrees (main + feat-42-demo), got %+v", list.Worktrees)
	}
	if code, out, _ := h.run(ws, "wt", "list"); code != 0 || !strings.Contains(out, "[feat/42-demo]") {
		t.Fatalf("expected human wt list output, got code=%d out=%s", code, out)
	}

	// Resolve symlinks to match the physical workspace path used by cleanup.
	wtPath := created.Path
	if resolved, err := filepath.EvalSymlinks(wtPath); err == nil {
		wtPath = resolved
	}

	// Ambiguous terminal ownership fails closed before any mutation.
	h.saveMock(mockData, mockState{
		Terminals: []mockTerminal{
			{Address: "t2", CWD: wtPath, Parent: "t1", State: "live", Labels: map[string]string{"owner": "t1", "issue": "42", "role": "implementer"}},
			{Address: "t3", CWD: wtPath, Parent: "t1", State: "live", Labels: map[string]string{"issue": "42", "role": "reviewer"}},
		},
	})
	code, out, _ = h.run(ws, "wt", "clean", "--terminals-only", "--json", "feat-42-demo")
	if code == 0 || !strings.Contains(out, "ambiguous") {
		t.Fatalf("expected ambiguous ownership rejection, got code=%d out=%s", code, out)
	}
	if muts := mutationCalls(t, mockLog); len(muts) != 0 {
		t.Fatalf("ambiguous ownership must not mutate terminals, saw %v", muts)
	}

	// Seed clean ownership: t2 owned by t1, t3 owned by another supervisor t9.
	h.saveMock(mockData, mockState{
		Terminals: []mockTerminal{
			{Address: "t2", CWD: wtPath, Parent: "t1", State: "live", Labels: map[string]string{"owner": "t1", "issue": "42", "role": "implementer"}},
			{Address: "t3", CWD: wtPath, Parent: "t9", State: "live", Labels: map[string]string{"owner": "t9", "issue": "42", "role": "reviewer"}},
		},
		PRs: []mockPR{
			{HeadRefName: "feat/42-demo", IsCrossRepository: false, State: "MERGED", Number: 7, URL: "https://example.invalid/7"},
		},
	})

	// status --json and human mode include main, worktrees, and hc terminals.
	code, out, errOut = h.run(ws, "status", "--json")
	if code != 0 {
		t.Fatalf("status --json failed (%d): %s %s", code, out, errOut)
	}
	st := readJSON[statusResult](t, out)
	if !st.OK || !st.HC.Available || len(st.Worktrees) != 2 {
		t.Fatalf("unexpected status result: %+v", st)
	}
	if code, out, _ := h.run(ws, "status"); code != 0 || !strings.Contains(out, "--- hc terminals ---") {
		t.Fatalf("expected human status output, got code=%d out=%s", code, out)
	}

	// wt clean --stale --json discovers only t2, makes no mutations.
	code, out, errOut = h.run(ws, "wt", "clean", "--stale", "--json", "feat-42-demo")
	if code != 0 {
		t.Fatalf("wt clean --stale failed (%d): %s %s", code, out, errOut)
	}
	staleRes := readJSON[wtCleanResult](t, out)
	if len(staleRes.Stale) != 1 || staleRes.Stale[0].Address != "t2" {
		t.Fatalf("expected only t2 stale candidate, got %+v", staleRes.Stale)
	}

	// Path traversal fails closed.
	code, out, _ = h.run(ws, "wt", "clean", "--json", "../main", "t2")
	if code == 0 || !strings.Contains(out, "expected a worktree name") {
		t.Fatalf("expected path traversal rejection, got code=%d out=%s", code, out)
	}

	// Dirty worktree fails closed before any kill/rm.
	dirtyFile := filepath.Join(created.Path, "untracked.txt")
	if err := os.WriteFile(dirtyFile, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = h.run(ws, "wt", "clean", "--json", "feat-42-demo")
	if code == 0 || !strings.Contains(out, "uncommitted or untracked") {
		t.Fatalf("expected dirty worktree rejection, got code=%d out=%s", code, out)
	}
	if muts := mutationCalls(t, mockLog); len(muts) != 0 {
		t.Fatalf("dirty worktree must not mutate terminals, saw %v", muts)
	}
	if err := os.Remove(dirtyFile); err != nil {
		t.Fatal(err)
	}

	// Clean worktree retires t2 (not t9-owned t3) and removes worktree.
	code, out, errOut = h.run(ws, "wt", "clean", "--json", "feat-42-demo")
	if code != 0 {
		t.Fatalf("wt clean failed (%d): %s %s", code, out, errOut)
	}
	if _, err := os.Stat(created.Path); !os.IsNotExist(err) {
		t.Fatalf("expected worktree %s to be removed", created.Path)
	}
	muts := mutationCalls(t, mockLog)
	if len(muts) != 2 || muts[0][2] != "t2" || muts[1][2] != "t2" {
		t.Fatalf("expected kill/rm only for t2, got %v", muts)
	}

	// Symlinked worktree path is never followed.
	symWT := filepath.Join(ws, "worktrees", "feat-43-sym")
	if err := os.Symlink(filepath.Join(ws, "main"), symWT); err != nil {
		t.Fatal(err)
	}
	code, out, _ = h.run(ws, "wt", "clean", "--terminals-only", "--json", "feat-43-sym")
	if code == 0 || !strings.Contains(out, "symlink") {
		t.Fatalf("expected symlink rejection, got code=%d out=%s", code, out)
	}

	// Removing manifest still works cleanly in doctor (no migration required).
	if err := os.Remove(filepath.Join(ws, ".gantry", "manifest.json")); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = h.run(ws, "doctor", "--json")
	if code != 0 {
		t.Fatalf("doctor without manifest failed (%d): %s %s", code, out, errOut)
	}
	if !strings.Contains(out, "no migration required") {
		t.Fatalf("expected no-migration info message, got %s", out)
	}
}

func TestWTLifecycleWithoutBashPythonOrScripts(t *testing.T) {
	h := newHarness(t)
	mockData := filepath.Join(h.root, "mock.json")
	mockLog := filepath.Join(h.root, "mock.log")
	h.installMockHCAndGH(mockData, mockLog)
	repo := h.createBareRepo("nopy.git")
	ws := filepath.Join(h.root, "ws")
	if code, _, errOut := h.run(h.root, "init", repo, ws); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}
	if err := os.RemoveAll(filepath.Join(ws, "scripts")); err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(git, filepath.Join(h.binDir, "git")); err != nil {
		t.Fatal(err)
	}
	// PATH has only Git and our hc/gh test shims; the workspace has no scripts.
	h.env["PATH"] = h.binDir
	code, out, errOut := h.run(ws, "wt", "new", "--json", "feat", "9", "native")
	if code != 0 {
		t.Fatalf("wt new failed: %s %s", out, errOut)
	}
	created := readJSON[wtNewResult](t, out)
	h.saveMock(mockData, mockState{Terminals: []mockTerminal{
		{Address: "t5", CWD: created.Path, Parent: "t1", State: "live", Labels: map[string]string{
			"owner": "t1", "issue": "9", "role": "implementer",
		}},
	}, PRs: []mockPR{{HeadRefName: created.Branch, State: "CLOSED", Number: 1, URL: "https://example.invalid/1"}}})
	if code, out, errOut := h.run(ws, "wt", "clean", "--stale", "feat-9-native"); code != 0 || !strings.Contains(out, "PR #1 closed") {
		t.Fatalf("wt clean --stale failed (%d): %s %s", code, out, errOut)
	}
	if code, out, errOut := h.run(ws, "wt", "clean", "--json", "feat-9-native"); code != 0 {
		t.Fatalf("wt clean failed (%d): %s %s", code, out, errOut)
	}
	if _, err := os.Stat(created.Path); !os.IsNotExist(err) {
		t.Fatalf("expected worktree %s removed", created.Path)
	}
	if muts := mutationCalls(t, mockLog); len(muts) != 2 || muts[0][2] != "t5" || muts[1][2] != "t5" {
		t.Fatalf("expected kill/rm for discovered t5, got %v", muts)
	}
}

func TestCobraRoutingAndFlagCompatibility(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		args     []string
		code     int
		contains string
	}{
		{[]string{"wt", "--help"}, 0, "wt clean"},
		{[]string{"hc", "install", "--help"}, 0, "hc install"},
		{[]string{"supervisor", "launch", "--help"}, 0, "supervisor launch"},
		{[]string{"wt", "clean", "--json", "--", "--stale"}, 1, "worktree"},
		{[]string{"init", "--json", "--bogus"}, 1, "unknown flag"},
	} {
		code, out, errOut := h.run(h.root, tc.args...)
		if code != tc.code || !strings.Contains(strings.ToLower(out+errOut), strings.ToLower(tc.contains)) {
			t.Errorf("%v: code=%d out=%q err=%q", tc.args, code, out, errOut)
		}
		if tc.code == 1 {
			readJSON[errorEnvelope](t, out)
		}
	}
}

func TestHelpTopics(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		topic    []string
		contains string
	}{
		{[]string{"init"}, "init <repo-url>"},
		{[]string{"update"}, "update [--dir"},
		{[]string{"doctor"}, "doctor [--dir"},
		{[]string{"check-main-clean"}, "check-main-clean [project-dir]"},
		{[]string{"check-baseline"}, "check-baseline"},
		{[]string{"status"}, "status [--dir"},
		{[]string{"hc"}, "hc install"},
		{[]string{"hc", "install"}, "--config-dir"},
		{[]string{"wt"}, "wt clean"},
		{[]string{"wt", "new"}, "wt new"},
		{[]string{"wt", "list"}, "wt list"},
		{[]string{"wt", "clean"}, "--terminals-only"},
		{[]string{"supervisor"}, "supervisor launch"},
		{[]string{"supervisor", "launch"}, "--name"},
		{[]string{"version"}, "Print CLI and Go runtime version"},
		{[]string{"help"}, "Show help for a command or subcommand"},
	} {
		t.Run(strings.Join(tc.topic, "/"), func(t *testing.T) {
			helpArgs := append([]string{"help"}, tc.topic...)
			code, out, errOut := h.run(h.root, helpArgs...)
			if code != 0 || errOut != "" || !strings.Contains(out, tc.contains) {
				t.Fatalf("%v: code=%d out=%q err=%q", helpArgs, code, out, errOut)
			}
			directArgs := append(append([]string{}, tc.topic...), "--help")
			directCode, directOut, directErr := h.run(h.root, directArgs...)
			if code != directCode || out != directOut || errOut != directErr {
				t.Fatalf("%v differs from %v: code=%d out=%q err=%q", helpArgs, directArgs, directCode, directOut, directErr)
			}
		})
	}
	for _, args := range [][]string{
		{"help", "nonexistent"}, {"help", "wt", "nonexistent"},
		{"help", "init", "extra"}, {"help", "version", "extra"},
	} {
		code, out, errOut := h.run(h.root, args...)
		if code != 2 || out != "" || !strings.Contains(errOut, "unknown help topic") {
			t.Errorf("%v: code=%d out=%q err=%q", args, code, out, errOut)
		}
	}
	code, out, errOut := h.run(h.root, "help")
	if code != 0 || errOut != "" || !strings.Contains(out, "Usage: gantry <command>") {
		t.Fatalf("help: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = h.run(h.root, "version")
	if code != 0 || errOut != "" || !strings.HasPrefix(out, "gantry ") {
		t.Fatalf("version: code=%d out=%q err=%q", code, out, errOut)
	}
	versionOut := out
	code, out, errOut = h.run(h.root, "--version")
	if code != 0 || errOut != "" || out != versionOut {
		t.Fatalf("--version: code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestFlagParsingAndSubcommandValidation(t *testing.T) {
	// parseArgs edge cases
	flags, pos, err := parseArgs([]string{"--json=true", "--dry-run=false", "--dir=/tmp/x", "--", "--not-a-flag"}, []flagDef{
		{name: "json"},
		{name: "dry-run"},
		{name: "dir", takesValue: true},
	})
	if err != nil {
		t.Fatalf("unexpected parseArgs error: %v", err)
	}
	if !boolFlag(flags, "json") || boolFlag(flags, "dry-run") || flags["dir"] != "/tmp/x" || len(pos) != 1 || pos[0] != "--not-a-flag" {
		t.Fatalf("unexpected parseArgs result: flags=%v pos=%v", flags, pos)
	}
	for _, bad := range [][]string{
		{"--json=maybe"},
		{"--dir"},
		{"--unknown"},
		{"-x"},
	} {
		if _, _, err := parseArgs(bad, []flagDef{{name: "json"}, {name: "dir", takesValue: true}}); err == nil {
			t.Errorf("expected parseArgs error for %v", bad)
		}
	}

	h := newHarness(t)
	if app := DefaultApp(); app.Stdout == nil || app.Stderr == nil || app.Getenv == nil || app.Getwd == nil || app.Now == nil {
		t.Fatal("DefaultApp returned nil dependency")
	}

	// Subcommand help and invalid usage paths
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"init", "--help"}, 0},
		{[]string{"init"}, 1},
		{[]string{"hc"}, 2},
		{[]string{"hc", "--help"}, 0},
		{[]string{"hc", "bogus"}, 1},
		{[]string{"hc", "install", "extra"}, 1},
		{[]string{"wt"}, 2},
		{[]string{"wt", "--help"}, 0},
		{[]string{"wt", "bogus"}, 1},
		{[]string{"wt", "list", "extra"}, 1},
		{[]string{"wt", "new", "feat"}, 1},
		{[]string{"wt", "clean"}, 1},
		{[]string{"wt", "clean", "--terminals-only", "--stale", "feat-1-a"}, 1},
		{[]string{"wt", "clean", "--stale", "feat-1-a", "t2"}, 1},
		{[]string{"doctor", "--help"}, 0},
		{[]string{"doctor", "extra"}, 1},
		{[]string{"status", "--help"}, 0},
		{[]string{"status", "extra"}, 1},
	} {
		if code, _, _ := h.run(h.root, tc.args...); code != tc.code {
			t.Errorf("args %v: expected exit %d, got %d", tc.args, tc.code, code)
		}
	}
}

func TestEdgeCasesSymlinkDestNonWorkspaceAndHCUnavailable(t *testing.T) {
	h := newHarness(t)
	repo := h.createBareRepo("edges.git")

	// Refuse symlink at a scaffold file destination.
	wsSym := filepath.Join(h.root, "ws-sym")
	if err := os.MkdirAll(wsSym, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(h.root, "nowhere"), filepath.Join(wsSym, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(h.root, "init", repo, wsSym, "--json"); code == 0 || !strings.Contains(out, "not a regular file") {
		t.Fatalf("expected symlink scaffold file rejection, got code=%d out=%s", code, out)
	}

	// Refuse non-git main/ directory.
	wsBadMain := filepath.Join(h.root, "ws-bad-main")
	if err := os.MkdirAll(filepath.Join(wsBadMain, "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(h.root, "init", repo, wsBadMain, "--json"); code == 0 || !strings.Contains(out, "not a git clone") {
		t.Fatalf("expected non-git main/ rejection, got code=%d out=%s", code, out)
	}

	// Normal init then test doctor with corrupt manifest, missing managed file, non-workspace dir, and status without hc.
	ws := filepath.Join(h.root, "ws-ok")
	if code, _, errOut := h.run(h.root, "init", repo, ws); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}

	// Dirty main/ refused on re-init.
	if err := os.WriteFile(filepath.Join(ws, "main", "dirty"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(h.root, "init", repo, ws, "--json"); code == 0 || !strings.Contains(out, "uncommitted changes") {
		t.Fatalf("expected dirty main/ rejection on re-init, got code=%d out=%s", code, out)
	}
	if err := os.Remove(filepath.Join(ws, "main", "dirty")); err != nil {
		t.Fatal(err)
	}

	// Status when hc is absent from PATH degrades gracefully.
	onlyGitBin := filepath.Join(h.root, "only-git-bin")
	if err := os.MkdirAll(onlyGitBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if gitPath, err := exec.LookPath("git"); err == nil {
		_ = os.Symlink(gitPath, filepath.Join(onlyGitBin, "git"))
	}
	origPath := h.env["PATH"]
	h.env["PATH"] = onlyGitBin
	code, out, errOut := h.run(ws, "status", "--json")
	if code != 0 {
		t.Fatalf("status without hc failed (%d): %s %s", code, out, errOut)
	}
	st := readJSON[statusResult](t, out)
	if !st.OK || st.HC.Available || st.HC.Note != "(hc not on PATH)" {
		t.Fatalf("unexpected status without hc: %+v", st)
	}
	if code, out, _ := h.run(ws, "status"); code != 0 || !strings.Contains(out, "(hc not on PATH)") {
		t.Fatalf("expected human status note without hc, got code=%d out=%s", code, out)
	}

	// Doctor outside a workspace reports info and detects missing manifest file when inside workspace.
	h.env["PATH"] = origPath
	mockData := filepath.Join(h.root, "edge-mock.json")
	mockLog := filepath.Join(h.root, "edge-mock.log")
	h.installMockHCAndGH(mockData, mockLog)

	nonWS := filepath.Join(h.root, "not-a-ws")
	if err := os.MkdirAll(nonWS, 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, _ = h.run(nonWS, "doctor", "--json")
	if code != 0 {
		t.Fatalf("doctor outside workspace failed (%d): %s", code, out)
	}
	doc := readJSON[doctorResult](t, out)
	if doc.IsWorkspace {
		t.Fatalf("expected IsWorkspace=false for %s", nonWS)
	}

	// Missing managed file triggers manifest warn; corrupted manifest triggers manifest fail.
	if err := os.Remove(filepath.Join(ws, "docs", "COVERAGE.md")); err != nil {
		t.Fatal(err)
	}
	code, out, _ = h.run(ws, "doctor", "--json")
	if code != 0 || !strings.Contains(out, "missing: docs/COVERAGE.md") {
		t.Fatalf("expected missing managed file warning, got code=%d out=%s", code, out)
	}
	if err := os.WriteFile(filepath.Join(ws, ".gantry", "manifest.json"), []byte("{bad-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(ws, "doctor", "--json"); code == 0 || !strings.Contains(out, "parse manifest") {
		t.Fatalf("expected corrupt manifest fail, got code=%d out=%s", code, out)
	}
}

func TestInitConfinesWritesAndRejectsGitMetadataTargets(t *testing.T) {
	h := newHarness(t)
	repo := h.createBareRepo("confined.git")

	// 1. Symlinked .gantry/manifest.json must not overwrite external target.
	wsManifestSym := filepath.Join(h.root, "ws-manifest-sym")
	if err := os.MkdirAll(filepath.Join(wsManifestSym, ".gantry"), 0o755); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(h.root, "victim.txt")
	if err := os.WriteFile(victim, []byte("do not touch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(wsManifestSym, ".gantry", "manifest.json")); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(h.root, "init", repo, wsManifestSym, "--json"); code == 0 || !strings.Contains(out, "not a regular file") {
		t.Fatalf("expected symlinked manifest rejection, got code=%d out=%s", code, out)
	}
	if b, _ := os.ReadFile(victim); string(b) != "do not touch\n" {
		t.Fatalf("external symlink target was overwritten: %q", string(b))
	}

	// 2. Symlinked intermediate directories must fail closed.
	for _, sub := range []string{"docs", "worktrees", ".gantry"} {
		t.Run("symlink_"+sub, func(t *testing.T) {
			ws := filepath.Join(h.root, "ws-sym-"+sub)
			extDir := filepath.Join(h.root, "ext-"+sub)
			if err := os.MkdirAll(ws, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(extDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(extDir, filepath.Join(ws, sub)); err != nil {
				t.Fatal(err)
			}
			if code, out, _ := h.run(h.root, "init", repo, ws, "--json"); code == 0 || !strings.Contains(out, "real directory") {
				t.Fatalf("expected symlinked %s/ rejection, got code=%d out=%s", sub, code, out)
			}
			entries, err := os.ReadDir(extDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatalf("init wrote into external symlinked %s/ directory: %v", sub, entries)
			}
		})
	}

	// 3. Bare repo and .git metadata directory targets must be refused (including --dry-run).
	cloneDir := filepath.Join(h.root, "regular-clone")
	h.git(h.root, "clone", repo, cloneDir)
	for _, target := range []string{
		repo,
		filepath.Join(repo, "hooks"),
		filepath.Join(cloneDir, ".git"),
		filepath.Join(cloneDir, ".git", "hooks"),
	} {
		code, out, _ := h.run(h.root, "init", repo, target, "--dry-run", "--json")
		if code == 0 || !strings.Contains(out, "existing git repository or metadata directory") {
			t.Fatalf("expected git metadata target %s to be refused, got code=%d out=%s", target, code, out)
		}
	}
}

func TestInitRelativeLocalRepoAndCleanCloneFailure(t *testing.T) {
	h := newHarness(t)
	_ = h.createBareRepo("myrepo.git")
	_ = h.createBareRepo("myrepo.wiki.git")

	// Relative local repo path + relative target dir resolved against caller cwd (h.root).
	code, out, errOut := h.run(h.root, "init", "./myrepo.git", "./ws-rel", "--json")
	if code != 0 {
		t.Fatalf("init with relative local repo failed (%d): %s %s", code, out, errOut)
	}
	res := readJSON[initResult](t, out)
	if !res.OK || !res.Main.Clean || !res.Main.Detached {
		t.Fatalf("unexpected relative init result: %+v", res)
	}
	if res.Wiki.Status != "cloned" {
		t.Fatalf("expected relative wiki to be cloned, got %+v", res.Wiki)
	}

	// Re-running init with the same relative paths succeeds idempotently.
	code, out, errOut = h.run(h.root, "init", "./myrepo.git", "./ws-rel", "--json")
	if code != 0 {
		t.Fatalf("re-init with relative local repo failed (%d): %s %s", code, out, errOut)
	}
	if got := readJSON[initResult](t, out).Wiki.Status; got != "exists" {
		t.Fatalf("expected wiki exists on re-init, got %q", got)
	}

	// Failed clone against a brand-new directory leaves no directory and no scaffold files.
	badNew := filepath.Join(h.root, "nested", "ws-bad")
	code, out, _ = h.run(h.root, "init", "./does-not-exist.git", "./nested/ws-bad", "--json")
	if code == 0 || !strings.Contains(out, "git clone") {
		t.Fatalf("expected clone failure, got code=%d out=%s", code, out)
	}
	if _, err := os.Stat(badNew); !os.IsNotExist(err) {
		t.Fatalf("failed clone must not leave newly created directory %s behind", badNew)
	}
	if _, err := os.Stat(filepath.Join(h.root, "nested")); !os.IsNotExist(err) {
		t.Fatalf("failed clone must not leave newly created parent directory behind")
	}

	// Failed clone against an existing empty directory leaves it completely empty.
	emptyExisting := filepath.Join(h.root, "ws-empty")
	if err := os.MkdirAll(emptyExisting, 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, _ = h.run(h.root, "init", "./does-not-exist.git", "./ws-empty", "--json")
	if code == 0 || !strings.Contains(out, "git clone") {
		t.Fatalf("expected clone failure on empty dir, got code=%d out=%s", code, out)
	}
	entries, err := os.ReadDir(emptyExisting)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed clone left partial scaffold files in %s: %v", emptyExisting, entries)
	}
}

func TestWTCleanRejectsFlagShapedAndInvalidWorktreeNames(t *testing.T) {
	h := newHarness(t)
	mockData := filepath.Join(h.root, "flag-mock.json")
	mockLog := filepath.Join(h.root, "flag-mock.log")
	h.installMockHCAndGH(mockData, mockLog)
	repo := h.createBareRepo("flagguard.git")
	ws := filepath.Join(h.root, "ws")
	if code, _, errOut := h.run(h.root, "init", repo, ws); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}
	if code, _, errOut := h.run(ws, "wt", "new", "feat", "102", "flagtest"); code != 0 {
		t.Fatalf("wt new failed: %s", errOut)
	}
	wtPath := filepath.Join(ws, "worktrees", "feat-102-flagtest")
	if resolved, err := filepath.EvalSymlinks(wtPath); err == nil {
		wtPath = resolved
	}
	h.saveMock(mockData, mockState{
		Terminals: []mockTerminal{
			{Address: "t2", CWD: wtPath, Parent: "t1", State: "live", Labels: map[string]string{"owner": "t1", "issue": "102", "role": "implementer"}},
		},
	})

	for _, args := range [][]string{
		{"wt", "clean", "--json", "--", "--terminals-only", "feat-102-flagtest"},
		{"wt", "clean", "--json", "--", "--stale", "feat-102-flagtest"},
		{"wt", "clean", "--json", "--", "-x"},
		{"wt", "clean", "--json", "."},
		{"wt", "clean", "--json", ".."},
		{"wt", "clean", "--json", "sub/name"},
	} {
		code, out, _ := h.run(ws, args...)
		if code == 0 {
			t.Fatalf("expected invalid worktree name rejection for %v, got code=0 out=%s", args, out)
		}
		env := readJSON[errorEnvelope](t, out)
		if env.OK {
			t.Fatalf("expected ok=false for %v, got %+v", args, env)
		}
	}
	if calls := readCalls(t, mockLog); len(calls) != 0 {
		t.Fatalf("invalid worktree names must fail before invoking hc/gh, saw %v", calls)
	}
}

func TestDoctorDetectsDanglingTemplateSymlinks(t *testing.T) {
	h := newHarness(t)
	mockData := filepath.Join(h.root, "doc-mock.json")
	mockLog := filepath.Join(h.root, "doc-mock.log")
	h.installMockHCAndGH(mockData, mockLog)

	tplDir := filepath.Join(h.xdgConfig, "herdr-core", "templates")
	if err := os.MkdirAll(tplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, spec := range scaffold.HerdrTemplates {
		name := filepath.Base(spec.Path)
		if err := os.Symlink(filepath.Join(h.root, "deleted-clone", name), filepath.Join(tplDir, name)); err != nil {
			t.Fatal(err)
		}
	}

	// Dangling symlinks must fail doctor with an actionable hc install --force hint.
	code, out, _ := h.run(h.root, "doctor", "--json")
	if code == 0 {
		t.Fatalf("expected doctor to fail on dangling template symlinks, got code=0 out=%s", out)
	}
	doc := readJSON[doctorResult](t, out)
	var tplCheck *doctorCheck
	for i := range doc.Checks {
		if doc.Checks[i].Name == "herdr:templates" {
			tplCheck = &doc.Checks[i]
			break
		}
	}
	if tplCheck == nil || tplCheck.Status != "fail" || !strings.Contains(tplCheck.Detail, "broken/dangling") || !strings.Contains(tplCheck.Hint, "hc install --force") {
		t.Fatalf("expected broken/dangling herdr:templates fail with --force hint, got %+v", tplCheck)
	}

	// Replacing dangling symlinks via hc install --force fixes doctor.
	if code, _, errOut := h.run(h.root, "hc", "install", "--force"); code != 0 {
		t.Fatalf("hc install --force failed: %s", errOut)
	}
	code, out, errOut := h.run(h.root, "doctor", "--json")
	if code != 0 {
		t.Fatalf("doctor after hc install --force failed (%d): %s %s", code, out, errOut)
	}

	// Valid symlinks to real files still report ok (symlinked).
	realDir := filepath.Join(h.root, "real-tpls")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, spec := range scaffold.HerdrTemplates {
		name := filepath.Base(spec.Path)
		realFile := filepath.Join(realDir, name)
		if err := os.WriteFile(realFile, []byte("# valid\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(tplDir, name)
		if err := os.Remove(dest); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realFile, dest); err != nil {
			t.Fatal(err)
		}
	}
	code, out, errOut = h.run(h.root, "doctor", "--json")
	if code != 0 || !strings.Contains(out, "4 symlinked") {
		t.Fatalf("expected doctor ok with 4 symlinked valid templates, got code=%d out=%s err=%s", code, out, errOut)
	}
}
