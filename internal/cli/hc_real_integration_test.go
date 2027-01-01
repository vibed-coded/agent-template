//go:build realhc

package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRealHCWorktreeCleanup(t *testing.T) {
	if os.Getenv("GANTRY_TEST_REAL_HC") != "1" {
		t.Skip("set GANTRY_TEST_REAL_HC=1 to run the isolated real-hc test")
	}
	if _, err := exec.LookPath("hc"); err != nil {
		t.Skip("real-hc test requires hc on PATH")
	}
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("real-hc test requires sleep on PATH")
	}
	h := newHarness(t)
	for key, value := range map[string]string{
		"HOME": h.homeDir, "XDG_CONFIG_HOME": h.xdgConfig, "XDG_STATE_HOME": h.xdgState,
		"XDG_CACHE_HOME": filepath.Join(h.root, "cache"), "XDG_DATA_HOME": filepath.Join(h.root, "data"),
		"XDG_RUNTIME_DIR": filepath.Join(h.root, "runtime"), "HC_SESSION": "gantry-" + filepath.Base(h.root),
		"HC_SOCKET": "", "HC_TERMINAL_ID": "",
	} {
		t.Setenv(key, value)
	}
	if err := os.MkdirAll(os.Getenv("XDG_RUNTIME_DIR"), 0o700); err != nil {
		t.Fatal(err)
	}
	// Register cleanup before the first hc command; this session and all its
	// state directories are unique to this test, even after a partial launch.
	t.Cleanup(func() {
		cmd := exec.Command("hc", "server", "stop")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("stop isolated hc session: %v: %s", err, out)
		}
	})
	hc := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command("hc", args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("hc %v: %v: %s", args, err, out)
		}
		return out
	}
	repo := h.createBareRepo("real-hc.git")
	ws := filepath.Join(h.root, "workspace")
	if code, out, errOut := h.run(h.root, "init", "--no-wiki", repo, ws); code != 0 {
		t.Fatalf("init (%d): %s %s", code, out, errOut)
	}
	code, out, errOut := h.run(ws, "wt", "new", "--json", "feat", "123", "example")
	if code != 0 {
		t.Fatalf("wt new (%d): %s %s", code, out, errOut)
	}
	path := readJSON[wtNewResult](t, out).Path
	launch := func(args ...string) string {
		t.Helper()
		args = append([]string{"run", "--json", "--bg"}, args...)
		args = append(args, "--", "sleep", "300")
		var result struct {
			Address string `json:"address"`
		}
		if err := json.Unmarshal(hc(args...), &result); err != nil || result.Address == "" {
			t.Fatalf("invalid launch result: %+v, %v", result, err)
		}
		return result.Address
	}
	parent := launch("--no-parent", "--cwd", ws)
	child := launch("--parent", parent, "--cwd", path, "--label", "owner="+parent, "--label", "issue=123", "--label", "role=implementer")
	unrelated := launch("--no-parent", "--cwd", path, "--label", "owner=tother", "--label", "issue=123", "--label", "role=reviewer")
	h.env["HC_TERMINAL_ID"] = parent
	code, out, errOut = h.run(ws, "wt", "clean", "--terminals-only", "--json", lifecycleName)
	if code != 0 || !strings.Contains(out, child) {
		t.Fatalf("real hc cleanup (%d): %s %s", code, out, errOut)
	}
	var remaining struct {
		Terminals []wtTerminal `json:"terminals"`
	}
	if err := json.Unmarshal(hc("ls", "--all", "--json"), &remaining); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, term := range remaining.Terminals {
		if term.Address == child {
			t.Fatalf("owned terminal still listed: %+v", term)
		}
		if term.Address == unrelated {
			found = true
		}
	}
	if !found {
		t.Fatal("unrelated terminal was removed")
	}
	var got wtTerminal
	if err := json.Unmarshal(hc("get", "--json", unrelated), &got); err != nil || got.Labels["owner"] != "tother" {
		t.Fatalf("unrelated terminal changed: %+v, %v", got, err)
	}
}
