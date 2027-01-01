package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseBaselinePaths(t *testing.T) {
	base := "- `docs/ascii.md`\n- `docs/café notes.md`\n- `docs/ white space\tfixture.md`\n"
	local := "- `docs/café notes.md`\n- `docs/local.md`\n  - `docs/indented.md`\n- ``\n- `docs/extra.md` trailing\n"
	got := parseBaselinePaths(base, local)
	want := map[string]struct{}{
		"docs/ascii.md":                 {},
		"docs/café notes.md":            {},
		"docs/ white space\tfixture.md": {},
		"docs/local.md":                 {},
		"docs/extra.md":                 {},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("paths = %#v, want %#v", got, want)
	}
	if paths := parseBaselinePaths("no listed paths\n"); len(paths) != 0 {
		t.Fatalf("unexpected paths: %#v", paths)
	}
}

func TestBaselineDecisions(t *testing.T) {
	for _, tc := range []struct {
		name, base, diff, allow, want string
		code                          int
	}{
		{"clean", "- `doc.md`", "", "", "origin/main", 0},
		{"empty", "", "", "1", "no baseline documents listed", 1},
		{"delete", "- `café.md`", "D\x00café.md\x00", "true", "deleted: café.md", 1},
		{"allowed rename", "- `doc.md`", "R100\x00doc.md\x00other.md\x00", "1", "WARNING: baseline changes allowed", 0},
		{"copy", "- `doc.md`", "C100\x00doc.md\x00copy.md\x00", "1", "no baseline documents deleted", 0},
		{"diff failure", "- `doc.md`", "", "1", "cannot read Git data", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			a := &App{Stdout: &out, Stderr: &errOut, Getenv: func(key string) string {
				if key == "ALLOW_BASELINE_CHANGES" {
					return tc.allow
				}
				return ""
			}}
			dir := t.TempDir()
			// A missing local manifest requires the override, even with a base manifest.
			if tc.allow != "1" {
				writeCheckFile(t, dir, baselineManifestPath, "# Manifest\n")
			}
			git := func(_ string, args ...string) (cmdResult, error) {
				switch args[0] {
				case "rev-parse":
					if args[len(args)-1] != "origin/main^{commit}" {
						t.Fatalf("unexpected base arguments: %v", args)
					}
					return cmdResult{Stdout: "deadbeef\n"}, nil
				case "ls-tree":
					if tc.base != "" {
						return cmdResult{Stdout: baselineManifestPath}, nil
					}
					return cmdResult{}, nil
				case "show":
					return cmdResult{Stdout: tc.base}, nil
				case "diff":
					if tc.name == "diff failure" {
						return cmdResult{}, errors.New("cannot read Git data")
					}
					return cmdResult{Stdout: tc.diff}, nil
				}
				t.Fatalf("unexpected Git command: %v", args)
				return cmdResult{}, nil
			}
			if code := a.checkBaselineWithGit(dir, git); code != tc.code || !strings.Contains(out.String()+errOut.String(), tc.want) {
				t.Fatalf("code=%d out=%q err=%q, want %d and %q", code, out.String(), errOut.String(), tc.code, tc.want)
			}
		})
	}
}

func TestCheckCommandValidation(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{{"check-main-clean", "--help"}, {"check-baseline", "--help"}} {
		if code, out, errOut := h.run(h.root, args...); code != 0 || !strings.Contains(out, "Usage:") || errOut != "" {
			t.Fatalf("%v: code=%d out=%q err=%q", args, code, out, errOut)
		}
	}
	for _, args := range [][]string{{"check-main-clean", "one", "two"}, {"check-baseline", "extra"}, {"check-baseline", "--bogus"}} {
		if code, _, errOut := h.run(h.root, args...); code != 1 || !strings.Contains(errOut, "ERROR:") {
			t.Fatalf("%v: code=%d err=%q", args, code, errOut)
		}
	}
	if code, _, errOut := h.run(h.root, "check-main-clean"); code != 1 || !strings.Contains(errOut, "not a git clone") {
		t.Fatalf("missing main: code=%d err=%q", code, errOut)
	}
	if code, _, errOut := h.run(h.root, "check-baseline"); code != 1 || !strings.Contains(errOut, "baseline manifest is missing") {
		t.Fatalf("missing baseline: code=%d err=%q", code, errOut)
	}
}

func TestNativeHelpOmitsLegacyScriptClaims(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{{"--help"}, {"wt", "--help"}, {"doctor", "--help"}, {"--skill"}} {
		code, out, errOut := h.run(h.root, args...)
		if code != 0 || errOut != "" {
			t.Fatalf("%v: code=%d err=%q", args, code, errOut)
		}
		for _, stale := range []string{"scripts/wt-new.sh", "scripts/wt-clean.sh", "scripts/wt-terminals.py", "git/hc/gh/bash/python3"} {
			if strings.Contains(out, stale) {
				t.Errorf("%v contains stale legacy reference %q", args, stale)
			}
		}
	}
}

func writeCheckFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
