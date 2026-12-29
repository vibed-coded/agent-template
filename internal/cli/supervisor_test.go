package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSupervisorLaunch(t *testing.T) {
	h := newHarness(t)
	repo := h.createBareRepo("remote.git")
	workspace := filepath.Join(h.root, "workspace with spaces")
	if code, out, errOut := h.run(h.root, "init", repo, workspace, "--no-wiki"); code != 0 {
		t.Fatalf("init: code=%d out=%s err=%s", code, out, errOut)
	}
	data := filepath.Join(h.root, "mock.json")
	log := filepath.Join(h.root, "calls.jsonl")
	h.installMockHCAndGH(data, log)
	h.saveMock(data, mockState{})

	goal := "Plan safely; $(not-a-shell)"
	for _, name := range []string{"supervisor", "a", "--json", "team_" + strings.Repeat("9", 27)} {
		t.Run("valid name "+name, func(t *testing.T) {
			if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			args := []string{"supervisor", "launch", goal, "--dir", workspace, "--json"}
			if name != "supervisor" {
				args = append(args, "--name", name)
			}
			code, out, errOut := h.run(h.root, args...)
			if code != 0 || errOut != "" {
				t.Fatalf("launch: code=%d out=%s err=%s", code, out, errOut)
			}
			result := readJSON[supervisorResult](t, out)
			if !result.OK || result.Address != "t42" || result.ProjectDir != workspace {
				t.Fatalf("unexpected result: %+v", result)
			}
			want := [][]string{
				{"hc", "templates", "--json"},
				{"hc", "run", "--json", "--bg", "--outlive-parent", "--name=" + name, "--cwd", workspace, "--", "supervisor", goal},
			}
			if calls := readCalls(t, log); !reflect.DeepEqual(calls, want) {
				t.Fatalf("unexpected hc calls: got %#v want %#v", calls, want)
			}
		})
	}

	for _, tc := range []struct {
		name      string
		state     mockState
		wantError string
		wantCalls int
		wantAddr  string
	}{
		{"missing template", mockState{MissingSupervisor: true}, "template not found", 1, ""},
		{"goal not delivered", mockState{SupervisorUnsent: true}, "not confirmed delivered", 2, "t42"},
		{"wrong role", mockState{SupervisorWrongRole: true}, "did not report the supervisor template", 2, "t42"},
		{"launch failed", mockState{SupervisorLaunchError: true}, "may have been created", 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h.saveMock(data, tc.state)
			if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			code, out, errOut := h.run(h.root, "supervisor", "launch", "goal", "--dir", workspace, "--json")
			if code == 0 {
				t.Fatalf("unexpected success: out=%s err=%s", out, errOut)
			}
			result := readJSON[supervisorResult](t, out)
			if result.OK || result.Address != tc.wantAddr || !strings.Contains(result.Error, tc.wantError) {
				t.Fatalf("unexpected result: %+v", result)
			}
			if calls := readCalls(t, log); len(calls) != tc.wantCalls {
				t.Fatalf("unexpected hc calls: %#v", calls)
			}
		})
	}

	if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, name := range []string{"", "bad name", "bad\n", "UPPER", "café", "--name=other", strings.Repeat("a", 33)} {
		code, out, errOut := h.run(h.root, "supervisor", "launch", "--json", "--dir", workspace, "--name", name, "goal")
		if code != 1 || errOut != "" {
			t.Fatalf("name %q: code=%d out=%q err=%q", name, code, out, errOut)
		}
		result := readJSON[errorEnvelope](t, out)
		if result.OK || !strings.Contains(result.Error, "--name must be 1-32 characters") {
			t.Errorf("name %q: unexpected result: %+v", name, result)
		}
	}
	for _, args := range [][]string{
		{"supervisor", "launch", "--dir", workspace},
		{"supervisor", "launch", "--dir", workspace, "   "},
		{"supervisor", "launch", "--dir", filepath.Join(workspace, "main"), "goal"},
	} {
		if code, out, errOut := h.run(h.root, args...); code == 0 {
			t.Fatalf("unexpected success %v: %s %s", args, out, errOut)
		}
	}
	if calls := readCalls(t, log); len(calls) != 0 {
		t.Fatalf("invalid arguments ran hc: %#v", calls)
	}
	if err := os.WriteFile(filepath.Join(workspace, "main", "untracked"), []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := h.run(h.root, "supervisor", "launch", "--dir", workspace, "goal"); code == 0 || !strings.Contains(errOut, "uncommitted") {
		t.Fatalf("dirty main not rejected: code=%d out=%s err=%s", code, out, errOut)
	}
	if calls := readCalls(t, log); len(calls) != 0 {
		t.Fatalf("dirty main ran hc: %#v", calls)
	}
}
