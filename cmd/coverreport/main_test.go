package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestChangedLines(t *testing.T) {
	diff := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -2,2 +2,3 @@\n-old\n+new\n+newer\n same\n@@ -9 +10 @@\n-x\n+y\n\\ No newline at end of file\n"
	got, err := changedLines(diff)
	if err != nil || !reflect.DeepEqual(got, map[int]bool{2: true, 3: true, 10: true}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := changedLines("@@ bad @@\n"); err == nil {
		t.Fatal("accepted bad hunk")
	}
	if _, err := changedLines("@@ -1 +1 @@\n?bad\n"); err == nil {
		t.Fatal("accepted bad diff line")
	}
}

func TestProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("mode: count\nexample.com/repo/file.go:3.1,5.2 2 1\n")
	blocks, err := readProfile(path, "example.com/repo")
	if err != nil || !reflect.DeepEqual(blocks["file.go"], []block{{3, 1, 5, 2, 1}}) {
		t.Fatalf("got %v, %v", blocks, err)
	}
	for _, bad := range []string{"wrong\n", "mode: set\nnope\n", "mode: set\nother/file.go:1.1,2.3 1 0\n"} {
		write(bad)
		if _, err := readProfile(path, "example.com/repo"); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if _, err := readProfile(path+"missing", "example.com/repo"); err == nil {
		t.Fatal("accepted missing profile")
	}
}

func TestMeasured(t *testing.T) {
	src := []byte("package p\nfunc f(x bool) {\n if x {\n  println(1) // comment\n } else {\n  println(2)\n }\n}\n")
	blocks := []block{{2, 16, 3, 7, 1}, {3, 7, 5, 3, 1}, {5, 9, 7, 3, 0}}
	lines, err := measured("x.go", src, blocks, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !lines[3] || !lines[4] || lines[6] {
		t.Fatalf("unexpected lines %v", lines)
	}
	if _, ok := lines[7]; ok {
		t.Fatalf("brace counted: %v", lines)
	}
	if _, err := measured("x.go", src, nil, nil); err == nil {
		t.Fatal("missing coverage accepted")
	}
	if _, err := measured("x.go", []byte("not go"), nil, nil); err == nil {
		t.Fatal("invalid Go accepted")
	}
	if lines, err := measured("x.go", []byte("package p\ntype X int\n"), nil, nil); err != nil || len(lines) != 0 {
		t.Fatalf("type-only file: %v, %v", lines, err)
	}
	init := []byte("package p\nvar x = calculate()\nfunc calculate() int { return 1 }\n")
	if _, err := measured("x.go", init, blocks, map[int]bool{2: true}); err == nil {
		t.Fatal("initializer silently omitted")
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func TestReport(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/repo\n")
	write("a.go", "package p\nfunc f() {\n println(1)\n}\n")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-qm", "base")
	write("a.go", "package p\nfunc f() {\n println(1)\n println(2)\n}\n")
	write("profile", "mode: set\nexample.com/repo/a.go:2.10,5.2 2 0\n")
	if err := os.Mkdir(filepath.Join(dir, "coverage"), 0o755); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := report("HEAD", "profile", "coverage"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("coverage/summary.json")
	if err != nil {
		t.Fatal(err)
	}
	var s summary
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	if !s.Dirty || s.Total != 1 || s.Covered != 0 || s.Percent == nil || *s.Percent != 0 || s.HeadSHA != s.MergeBaseSHA {
		t.Fatalf("summary: %+v", s)
	}
	data, err = os.ReadFile("coverage/diff.txt")
	if err != nil || !strings.Contains(string(data), "a.go:4") {
		t.Fatalf("diff: %s, %v", data, err)
	}
	if err := report("not-a-ref", "profile", "coverage"); err == nil {
		t.Fatal("invalid base accepted")
	}
	if err := report("HEAD", "missing", "coverage"); err == nil {
		t.Fatal("missing profile accepted")
	}
}
