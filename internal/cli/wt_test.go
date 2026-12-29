package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const lifecycleName = "feat-123-example"

func lifecycleWorkspace(t *testing.T) (h *testHarness, ws, path, data, log string) {
	t.Helper()
	h = newHarness(t)
	data, log = filepath.Join(h.root, "mock.json"), filepath.Join(h.root, "mock.log")
	h.installMockHCAndGH(data, log)
	repo := h.createBareRepo("origin.git")
	ws = filepath.Join(h.root, "workspace with spaces")
	if code, _, errOut := h.run(h.root, "init", "--no-wiki", repo, ws); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}
	code, out, errOut := h.run(ws, "wt", "new", "--json", "feat", "123", "example")
	if code != 0 {
		t.Fatalf("wt new failed (%d): %s %s", code, out, errOut)
	}
	path = readJSON[wtNewResult](t, out).Path
	return h, ws, path, data, log
}

func lifecycleTerm(path, address string) mockTerminal {
	return mockTerminal{Address: address, Parent: "t1", CWD: path, State: "live",
		Labels: map[string]string{"owner": "t1", "issue": "123", "role": "implementer"}}
}

func TestWTCleanTerminalsOnlyPreservesDirtyWorktree(t *testing.T) {
	h, ws, path, data, log := lifecycleWorkspace(t)
	dirty := filepath.Join(path, "unmerged-work")
	if err := os.WriteFile(dirty, []byte("preserve me"), 0o644); err != nil {
		t.Fatal(err)
	}
	live := lifecycleTerm(path, "t2")
	finished := lifecycleTerm(path, "t3")
	finished.State, finished.Labels["role"] = "finished", "reviewer"
	otherOwner := lifecycleTerm(path, "t4")
	otherOwner.Parent, otherOwner.Labels["owner"] = "t9", "t9"
	otherWorkspace := lifecycleTerm("/another/project/worktrees/"+lifecycleName, "t5")
	otherWorkspace.Parent, otherWorkspace.Labels["owner"] = "t9", "t9"
	h.saveMock(data, mockState{Terminals: []mockTerminal{otherWorkspace, finished, live, otherOwner}})
	if code, out, errOut := h.run(ws, "wt", "clean", "--terminals-only", lifecycleName); code != 0 {
		t.Fatalf("terminals-only failed (%d): %s %s", code, out, errOut)
	}
	want := [][]string{{"hc", "kill", "t2"}, {"hc", "rm", "t2"}, {"hc", "rm", "t3"}}
	if got := mutationCalls(t, log); !reflect.DeepEqual(got, want) {
		t.Fatalf("mutations = %v, want %v", got, want)
	}
	if raw, err := os.ReadFile(dirty); err != nil || string(raw) != "preserve me" {
		t.Fatalf("dirty work not preserved: %q, %v", raw, err)
	}
}

func TestWTCleanAmbiguousOwnership(t *testing.T) {
	h, ws, path, data, log := lifecycleWorkspace(t)
	for _, tc := range []struct {
		name   string
		change func(*mockTerminal)
	}{
		{"missing owner", func(term *mockTerminal) { delete(term.Labels, "owner") }},
		{"unowned, no parent", func(term *mockTerminal) { delete(term.Labels, "owner"); term.Parent = "" }},
		{"wrong owner", func(term *mockTerminal) { term.Labels["owner"] = "t9" }},
		{"wrong issue", func(term *mockTerminal) { term.Labels["issue"] = "999" }},
		{"missing role", func(term *mockTerminal) { delete(term.Labels, "role") }},
		{"wrong role", func(term *mockTerminal) { term.Labels["role"] = "supervisor" }},
		{"wrong parent", func(term *mockTerminal) { term.Parent = "t9" }},
		{"wrong cwd", func(term *mockTerminal) { term.CWD = "/other/project/worktrees/" + lifecycleName }},
		{"invalid state", func(term *mockTerminal) { term.State = "unknown" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ambiguous := lifecycleTerm(path, "t3")
			tc.change(&ambiguous)
			h.saveMock(data, mockState{Terminals: []mockTerminal{lifecycleTerm(path, "t2"), ambiguous}})
			if code, out, _ := h.run(ws, "wt", "clean", "--json", "--terminals-only", lifecycleName); code == 0 || !strings.Contains(out, "ambiguous") {
				t.Fatalf("expected ambiguous ownership error, got (%d) %s", code, out)
			}
			if muts := mutationCalls(t, log); len(muts) != 0 {
				t.Fatalf("ownership failure mutated terminals: %v", muts)
			}
		})
	}
}

func TestWTCleanRechecksOwnershipBeforeRetiring(t *testing.T) {
	h, ws, path, data, log := lifecycleWorkspace(t)
	h.saveMock(data, mockState{Terminals: []mockTerminal{lifecycleTerm(path, "t2")}})
	shim := filepath.Join(h.binDir, "hc")
	original := shim + "-original"
	if err := os.Rename(shim, original); err != nil {
		t.Fatal(err)
	}
	// Simulate a terminal whose get response changes after discovery.
	wrapper := `#!/bin/sh
if [ "$1" = get ]; then
    if [ -f "$MOCK_DATA.seen" ]; then
        printf '%s\n' '{"address":"t2","state":"finished","labels":{"owner":"t9"}}'
        exit 0
    fi
    : > "$MOCK_DATA.seen"
fi
exec "$0-original" "$@"
`
	if err := os.WriteFile(shim, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := h.run(ws, "wt", "clean", "--json", lifecycleName); code == 0 || !strings.Contains(out, "changed since discovery") {
		t.Fatalf("expected ownership recheck failure, got (%d) %s", code, out)
	}
	if muts := mutationCalls(t, log); len(muts) != 0 {
		t.Fatalf("ownership changed, but cleanup mutated terminal: %v", muts)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("worktree not preserved: %v", err)
	}
}

func TestWTCleanStalePRStatus(t *testing.T) {
	h, ws, path, data, log := lifecycleWorkspace(t)
	finished := lifecycleTerm(path, "t3")
	finished.State = "finished"
	closed := mockPR{HeadRefName: "feat/123-example", State: "CLOSED", Number: 12, URL: "https://example.invalid/12"}
	open, merged, fork, unrelated, unknown := closed, closed, closed, closed, closed
	open.State, merged.State, unknown.State = "OPEN", "MERGED", "UNKNOWN"
	fork.IsCrossRepository, unrelated.HeadRefName = true, "feat/124-other"
	const closedReason = "PR #12 closed https://example.invalid/12"
	const mergedReason = "PR #12 merged https://example.invalid/12"
	for _, tc := range []struct {
		name string
		prs  []mockPR
		fail bool
		want []string
	}{
		{"closed without merge", []mockPR{closed}, false, []string{closedReason, "finished; " + closedReason}},
		{"open overrides closed", []mockPR{closed, open}, false, []string{"finished"}},
		{"merged", []mockPR{merged}, false, []string{mergedReason, "finished; " + mergedReason}},
		{"fork ignored", []mockPR{fork}, false, []string{"finished"}},
		{"other branch ignored", []mockPR{unrelated}, false, []string{"finished"}},
		{"invalid PR state", []mockPR{unknown}, false, nil},
		{"gh failure", nil, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h.saveMock(data, mockState{Terminals: []mockTerminal{lifecycleTerm(path, "t2"), finished}, PRs: tc.prs, GHError: tc.fail})
			code, out, errOut := h.run(ws, "wt", "clean", "--stale", "--json", lifecycleName)
			if tc.want == nil {
				if code == 0 {
					t.Fatalf("expected stale inspection failure: %s", out)
				}
			} else {
				if code != 0 {
					t.Fatalf("stale inspection failed (%d): %s %s", code, out, errOut)
				}
				res := readJSON[wtCleanResult](t, out)
				var got []string
				for _, item := range res.Stale {
					got = append(got, item.Reason)
				}
				if !reflect.DeepEqual(got, tc.want) || res.Stale[len(got)-1].Address != "t3" {
					t.Fatalf("stale candidates = %+v, want reasons %v with t3 last", res.Stale, tc.want)
				}
			}
			if muts := mutationCalls(t, log); len(muts) != 0 {
				t.Fatalf("stale inspection mutated terminals: %v", muts)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("stale inspection did not preserve worktree: %v", err)
			}
		})
	}
}

func TestWTCleanSafetyAndLegacyNames(t *testing.T) {
	h, ws, path, data, log := lifecycleWorkspace(t)
	legacy := mockTerminal{Address: "old-reviewer", State: "live"}
	h.saveMock(data, mockState{Terminals: []mockTerminal{legacy}})
	h.env["HC_TERMINAL_ID"] = ""
	reject := func(want string, args ...string) {
		t.Helper()
		code, out, _ := h.run(ws, append([]string{"wt", "clean", "--json"}, args...)...)
		if code == 0 || !strings.Contains(out, want) {
			t.Fatalf("expected %q for %v, got (%d) %s", want, args, code, out)
		}
		if calls := readCalls(t, log); len(calls) != 0 {
			t.Fatalf("preflight failure invoked hc or gh: %v", calls)
		}
	}
	reject("HC_TERMINAL_ID", "--terminals-only", lifecycleName)
	reject("expected a worktree name", "../main", legacy.Address)
	reject("invalid worktree name", "--", "--force", legacy.Address)
	reject("invalid terminal name", "--", lifecycleName, "--help")
	reject("does not accept explicit", "--stale", lifecycleName, legacy.Address)

	tracked := filepath.Join(path, "README.md")
	if err := os.WriteFile(tracked, []byte("tracked edits"), 0o644); err != nil {
		t.Fatal(err)
	}
	reject("uncommitted or untracked", lifecycleName, legacy.Address)
	h.git(path, "restore", "README.md")

	root := filepath.Dir(path)
	moved := filepath.Join(ws, "moved")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, root); err != nil {
		t.Fatal(err)
	}
	reject("symlink", lifecycleName, legacy.Address)
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(moved, root); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := h.run(ws, "wt", "clean", "--json", lifecycleName, legacy.Address)
	if code != 0 || !reflect.DeepEqual(readJSON[wtCleanResult](t, out).Explicit, []string{legacy.Address}) {
		t.Fatalf("legacy cleanup failed (%d): %s %s", code, out, errOut)
	}
	if want := [][]string{{"hc", "kill", legacy.Address}, {"hc", "rm", legacy.Address}}; !reflect.DeepEqual(readCalls(t, log), want) {
		t.Fatalf("expected legacy kill/rm without discovery, got %v", readCalls(t, log))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("legacy cleanup left worktree: %v", err)
	}
}

func TestWTNewRefsAndCollisions(t *testing.T) {
	h, ws, path, _, _ := lifecycleWorkspace(t)
	mainDir := filepath.Join(ws, "main")
	seed := filepath.Join(h.root, "origin.git-seed")
	oldHead := h.git(mainDir, "rev-parse", "HEAD")
	h.git(seed, "branch", "obsolete")
	h.git(seed, "push", "origin", "obsolete")
	h.git(mainDir, "fetch", "origin")
	h.git(seed, "push", "origin", ":obsolete")
	h.git(seed, "commit", "--allow-empty", "-m", "new origin commit")
	h.git(seed, "push", "origin", "HEAD:alternate")
	h.git(mainDir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/alternate")

	create := func(args ...string) wtNewResult {
		t.Helper()
		code, out, errOut := h.run(ws, append([]string{"wt", "new", "--json"}, args...)...)
		if code != 0 {
			t.Fatalf("wt new failed (%d): %s %s", code, out, errOut)
		}
		return readJSON[wtNewResult](t, out)
	}
	res := create("fix", "2", "default")
	if res.BaseRef != "origin/alternate" || h.git(res.Path, "rev-parse", "HEAD") != h.git(seed, "rev-parse", "HEAD") {
		t.Fatalf("did not use fetched origin/HEAD: %+v", res)
	}
	if refs := h.git(mainDir, "branch", "-r", "--list", "origin/obsolete"); refs != "" {
		t.Fatalf("did not prune removed remote branch: %s", refs)
	}
	h.git(mainDir, "symbolic-ref", "--delete", "refs/remotes/origin/HEAD")
	res = create("fix", "3", "fallback")
	if res.BaseRef != "origin/main" || h.git(res.Path, "rev-parse", "HEAD") != oldHead {
		t.Fatalf("did not fall back to origin/main: %+v", res)
	}
	res = create("fix", "4", "explicit", "origin/alternate")
	if res.BaseRef != "origin/alternate" || h.git(res.Path, "rev-parse", "HEAD") != h.git(seed, "rev-parse", "HEAD") {
		t.Fatalf("did not use explicit base: %+v", res)
	}
	h.git(mainDir, "worktree", "remove", path)
	res = create("feat", "123", "example", "origin/alternate")
	if !strings.Contains(res.Output, "Checking out existing branch") || h.git(res.Path, "rev-parse", "HEAD") != oldHead {
		t.Fatalf("did not reuse existing branch: %+v", res)
	}
	if h.git(mainDir, "rev-parse", "HEAD") != oldHead {
		t.Fatal("wt new moved main/ HEAD")
	}

	reject := func(want string, args ...string) {
		t.Helper()
		code, out, _ := h.run(ws, append([]string{"wt", "new", "--json"}, args...)...)
		if code == 0 || !strings.Contains(out, want) {
			t.Fatalf("expected %q for %v, got (%d) %s", want, args, code, out)
		}
	}
	reject("already exists", "feat", "123", "example")
	reject("expected a worktree name", "feat", "123", "../example")
	reject("invalid worktree name", "--", "-feat", "123", "example")
	reject("base ref must not start", "--", "feat", "999", "example", "--force")
	reject("resolve base ref", "feat", "999", "example", "missing-ref")
	h.git(mainDir, "worktree", "move", path, path+"-moved")
	reject("git worktree add", "feat", "123", "example")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("branch collision left a worktree path: %v", err)
	}
	if err := os.Symlink(filepath.Join(ws, "missing"), path); err != nil {
		t.Fatal(err)
	}
	reject("symlink", "feat", "123", "example")
}
