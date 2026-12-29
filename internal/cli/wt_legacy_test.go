package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The former Python suite's ten cases map to the native tests as follows:
// scoped discovery -> TestWTCleanTerminalsOnlyPreservesDirtyWorktree;
// ambiguous metadata -> TestWTCleanAmbiguousOwnership; stale PRs ->
// TestWTCleanStalePRStatus; dirty/clean cleanup and worktree symlinks ->
// TestWorktreeLifecycleStatusAndScriptCompatibility; explicit names and missing
// identity/path traversal -> TestWTCleanSafetyAndLegacyNames; missing helper ->
// TestWTLifecycleWithoutBashPythonOrScripts (native cleanup needs no helper);
// init/backfill -> TestInitIdempotenceNoOverwriteAndBackfill. The tests below
// also exercise every original case against the legacy scripts while they exist.

type legacyFixture struct {
	h                   *testHarness
	ws, path, data, log string
}

func newLegacyFixture(t *testing.T) legacyFixture {
	t.Helper()
	for _, tool := range []string{"bash", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("legacy script tests require %s", tool)
		}
	}
	h, ws, path, data, log := lifecycleWorkspace(t)
	return legacyFixture{h, ws, path, data, log}
}

// Run with isolated Git configuration and explicit mock paths. Never inherit
// Git repository overrides, or contact real hc/gh through the PATH.
func (f legacyFixture) run(t *testing.T, script string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Dir = f.ws
	cmd.Env = []string{
		"PATH=" + f.h.env["PATH"], "HOME=" + f.h.homeDir,
		"HC_TERMINAL_ID=" + f.h.env["HC_TERMINAL_ID"], "MOCK_DATA=" + f.data, "MOCK_LOG=" + f.log,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GORACE=atexit_sleep_ms=0",
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), stdout.String(), stderr.String()
	}
	t.Fatalf("run %s: %v", script, err)
	return -1, "", ""
}

func (f legacyFixture) clean(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	return f.run(t, filepath.Join(f.ws, "scripts", "wt-clean.sh"), args...)
}

func (f legacyFixture) save(terms []mockTerminal, prs []mockPR, ghError bool) {
	f.h.saveMock(f.data, mockState{Terminals: terms, PRs: prs, GHError: ghError})
}

func (f legacyFixture) noMutations(t *testing.T) {
	t.Helper()
	if got := mutationCalls(t, f.log); len(got) != 0 {
		t.Fatalf("unexpected mutations: %v", got)
	}
}

func (f legacyFixture) exists(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(f.path); err != nil {
		t.Fatalf("worktree not preserved: %v", err)
	}
}

func TestLegacyWTCleanScopedDiscovery(t *testing.T) {
	f := newLegacyFixture(t)
	dirty := filepath.Join(f.path, "unmerged-work")
	if err := os.WriteFile(dirty, []byte("preserve me"), 0o644); err != nil {
		t.Fatal(err)
	}
	live := lifecycleTerm(f.path, "t2")
	finished := lifecycleTerm(f.path, "t3")
	finished.State, finished.Labels["role"] = "finished", "reviewer"
	other := lifecycleTerm(f.path, "t4")
	other.Parent, other.Labels["owner"] = "t9", "t9"
	elsewhere := lifecycleTerm("/another/project/worktrees/"+lifecycleName, "t5")
	elsewhere.Parent, elsewhere.Labels["owner"] = "t9", "t9"
	f.save([]mockTerminal{live, finished, other, elsewhere}, nil, false)
	if code, out, errOut := f.clean(t, "--terminals-only", lifecycleName); code != 0 {
		t.Fatalf("cleanup failed (%d): %s %s", code, out, errOut)
	}
	want := [][]string{{"hc", "kill", "t2"}, {"hc", "rm", "t2"}, {"hc", "rm", "t3"}}
	if got := mutationCalls(t, f.log); !reflect.DeepEqual(got, want) {
		t.Fatalf("mutations = %v, want %v", got, want)
	}
	if raw, err := os.ReadFile(dirty); err != nil || string(raw) != "preserve me" {
		t.Fatalf("dirty work not preserved: %q, %v", raw, err)
	}
}

func TestLegacyWTCleanAmbiguousMetadata(t *testing.T) {
	f := newLegacyFixture(t)
	for _, tc := range []struct {
		name   string
		change func(*mockTerminal)
	}{
		{"missing owner", func(term *mockTerminal) { delete(term.Labels, "owner") }},
		{"missing role", func(term *mockTerminal) { delete(term.Labels, "role") }},
		{"wrong parent", func(term *mockTerminal) { term.Parent = "t9" }},
		{"wrong cwd", func(term *mockTerminal) { term.CWD = "/other/project/worktrees/" + lifecycleName }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ambiguous := lifecycleTerm(f.path, "t3")
			tc.change(&ambiguous)
			f.save([]mockTerminal{lifecycleTerm(f.path, "t2"), ambiguous}, nil, false)
			if code, out, errOut := f.clean(t, "--terminals-only", lifecycleName); code == 0 || !strings.Contains(errOut, "ambiguous") {
				t.Fatalf("expected ambiguous metadata error (%d): %s %s", code, out, errOut)
			}
			f.noMutations(t)
			f.exists(t)
		})
	}
}

func TestLegacyWTCleanStalePRStatus(t *testing.T) {
	f := newLegacyFixture(t)
	live := lifecycleTerm(f.path, "t2")
	finished := lifecycleTerm(f.path, "t3")
	finished.State = "finished"
	closed := mockPR{HeadRefName: "feat/123-example", State: "CLOSED", Number: 12, URL: "https://example.invalid/12"}
	open, merged, fork := closed, closed, closed
	open.State, merged.State, fork.IsCrossRepository = "OPEN", "MERGED", true
	for _, tc := range []struct {
		name string
		prs  []mockPR
		fail bool
		want []string
		omit []string
	}{
		{"closed", []mockPR{closed}, false, []string{"t2\timplementer\tlive\tPR #12 closed", "t3\timplementer\tfinished\tfinished; PR #12 closed"}, nil},
		{"open overrides closed", []mockPR{closed, open}, false, []string{"t3\timplementer\tfinished\tfinished"}, []string{"t2\t", "PR #12"}},
		{"merged", []mockPR{merged}, false, []string{"t2\timplementer\tlive\tPR #12 merged", "t3\timplementer\tfinished\tfinished; PR #12 merged"}, nil},
		{"fork ignored", []mockPR{fork}, false, []string{"t3\timplementer\tfinished\tfinished"}, []string{"t2\t", "PR #12"}},
		{"gh failure", nil, true, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.save([]mockTerminal{live, finished}, tc.prs, tc.fail)
			code, out, errOut := f.clean(t, "--stale", lifecycleName)
			if (code != 0) != tc.fail {
				t.Fatalf("stale inspection (%d): %s %s", code, out, errOut)
			}
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q in %q", want, out)
				}
			}
			for _, omit := range tc.omit {
				if strings.Contains(out, omit) {
					t.Errorf("unexpected %q in %q", omit, out)
				}
			}
			f.noMutations(t)
			f.exists(t)
		})
	}
}

func TestLegacyWTCleanDirtyWorktree(t *testing.T) {
	f := newLegacyFixture(t)
	f.save([]mockTerminal{lifecycleTerm(f.path, "t2")}, nil, false)
	dirty := filepath.Join(f.path, "untracked")
	if err := os.WriteFile(dirty, []byte("save me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := f.clean(t, lifecycleName); code == 0 || !strings.Contains(errOut, "uncommitted or untracked") {
		t.Fatalf("expected dirty worktree rejection (%d): %s %s", code, out, errOut)
	}
	f.noMutations(t)
	if raw, err := os.ReadFile(dirty); err != nil || string(raw) != "save me" {
		t.Fatalf("dirty work not preserved: %q, %v", raw, err)
	}
}

func TestLegacyWTCleanRemovesWorktree(t *testing.T) {
	for _, name := range []string{"discovered", "explicit without helper"} {
		t.Run(name, func(t *testing.T) {
			f := newLegacyFixture(t)
			term := lifecycleTerm(f.path, "t2")
			args := []string{lifecycleName}
			if name == "explicit without helper" {
				term.Labels = map[string]string{}
				f.h.env["HC_TERMINAL_ID"] = ""
				if err := os.Remove(filepath.Join(f.ws, "scripts", "wt-terminals.py")); err != nil {
					t.Fatal(err)
				}
				args = append(args, "t2")
			}
			f.save([]mockTerminal{term}, nil, false)
			if code, out, errOut := f.clean(t, args...); code != 0 {
				t.Fatalf("cleanup failed (%d): %s %s", code, out, errOut)
			}
			if _, err := os.Lstat(f.path); !os.IsNotExist(err) {
				t.Fatalf("worktree not removed: %v", err)
			}
			want := [][]string{{"hc", "kill", "t2"}, {"hc", "rm", "t2"}}
			if got := mutationCalls(t, f.log); !reflect.DeepEqual(got, want) {
				t.Fatalf("mutations = %v, want %v", got, want)
			}
		})
	}
}

func TestLegacyWTCleanRejectsMissingIdentityAndTraversal(t *testing.T) {
	f := newLegacyFixture(t)
	f.save([]mockTerminal{lifecycleTerm(f.path, "t2")}, nil, false)
	f.h.env["HC_TERMINAL_ID"] = ""
	for _, args := range [][]string{{"--terminals-only", lifecycleName}, {"../main", "t2"}} {
		if code, out, errOut := f.clean(t, args...); code == 0 {
			t.Fatalf("expected %v to fail (%d): %s %s", args, code, out, errOut)
		}
		f.noMutations(t)
		f.exists(t)
	}
}

func TestLegacyWTCleanMissingHelper(t *testing.T) {
	f := newLegacyFixture(t)
	f.save([]mockTerminal{lifecycleTerm(f.path, "t2")}, nil, false)
	if err := os.Remove(filepath.Join(f.ws, "scripts", "wt-terminals.py")); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := f.clean(t, "--terminals-only", lifecycleName); code == 0 || !strings.Contains(errOut, "install them or use explicit terminal names") {
		t.Fatalf("expected actionable missing helper error (%d): %s %s", code, out, errOut)
	}
	f.noMutations(t)
	f.exists(t)
}

func TestLegacyWTCleanRejectsSymlink(t *testing.T) {
	f := newLegacyFixture(t)
	f.save([]mockTerminal{lifecycleTerm(f.path, "t2")}, nil, false)
	f.h.git(filepath.Join(f.ws, "main"), "worktree", "remove", f.path)
	if err := os.Symlink(filepath.Join(f.ws, "main"), f.path); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := f.clean(t, "--terminals-only", lifecycleName); code == 0 || !strings.Contains(errOut, "symlink") {
		t.Fatalf("expected symlink rejection (%d): %s %s", code, out, errOut)
	}
	f.noMutations(t)
	if info, err := os.Lstat(f.path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink not preserved: %v", err)
	}
}

func TestLegacyProjectInitBackfillsHelperWithoutClobbering(t *testing.T) {
	f := newLegacyFixture(t)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	init := filepath.Join(repoRoot, "scripts", "project-init.sh")
	target := filepath.Join(f.h.root, "initialized")
	repo := f.h.createBareRepo("init-legacy.git")
	runInit := func() {
		t.Helper()
		if code, out, errOut := f.run(t, init, repo, target); code != 0 {
			t.Fatalf("project-init failed (%d): %s %s", code, out, errOut)
		}
	}
	canonical, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "wt-terminals.py"))
	if err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(target, "scripts", "wt-terminals.py")
	checkCanonical := func() {
		t.Helper()
		if raw, err := os.ReadFile(helper); err != nil || !bytes.Equal(raw, canonical) {
			t.Fatalf("helper not installed/backfilled with canonical content: %v", err)
		}
	}
	runInit()
	checkCanonical()
	if err := os.Remove(helper); err != nil {
		t.Fatal(err)
	}
	runInit()
	checkCanonical()
	if err := os.WriteFile(helper, []byte("local customization"), 0o644); err != nil {
		t.Fatal(err)
	}
	runInit()
	if raw, err := os.ReadFile(helper); err != nil || string(raw) != "local customization" {
		t.Fatalf("local helper not preserved: %q, %v", raw, err)
	}
}
