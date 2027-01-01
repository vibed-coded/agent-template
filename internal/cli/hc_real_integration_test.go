//go:build realhc

package cli

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func hasSession(env []byte, session string) bool {
	for _, entry := range bytes.Split(env, []byte{0}) {
		if string(entry) == "HC_SESSION="+session {
			return true
		}
	}
	return false
}

func TestRealHCWorktreeCleanup(t *testing.T) {
	if os.Getenv("GANTRY_TEST_REAL_HC") != "1" {
		t.Skip("set GANTRY_TEST_REAL_HC=1 to run the isolated real-hc test")
	}
	if runtime.GOOS != "linux" {
		t.Skip("real-hc cleanup verification requires Linux /proc")
	}
	if _, err := exec.LookPath("hc"); err != nil {
		t.Skip("real-hc test requires hc on PATH")
	}
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("real-hc test requires sleep on PATH")
	}
	h := newHarness(t)
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	// No inherited Herdr routing or terminal context may reach the test core.
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "HC_") {
			t.Setenv(key, "")
		}
	}
	for key, value := range map[string]string{
		"HOME": h.homeDir, "XDG_CONFIG_HOME": h.xdgConfig, "XDG_STATE_HOME": h.xdgState,
		"XDG_CACHE_HOME": filepath.Join(h.root, "cache"), "XDG_DATA_HOME": filepath.Join(h.root, "data"),
		"XDG_RUNTIME_DIR": filepath.Join(h.root, "runtime"), "HC_SESSION": "g" + hex.EncodeToString(random[:]),
		"HC_SOCKET": "", "HC_TERMINAL_ID": "", "HC_SCOPE": "", "HC_TERMINAL_SOCKET": "", "HC_RUNTIME": "",
	} {
		t.Setenv(key, value)
	}
	if err := os.MkdirAll(os.Getenv("XDG_RUNTIME_DIR"), 0o700); err != nil {
		t.Fatal(err)
	}
	// Register cleanup before the first hc command; this session and all its
	// state directories are unique to this test, even after a partial launch.
	session := os.Getenv("HC_SESSION")
	var corePID int
	t.Cleanup(func() {
		cmd := exec.Command("hc", "server", "stop")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("stop isolated hc session: %v: %s", err, out)
		}
		if corePID == 0 {
			return
		}
		// Status after stop can start a new core. A reused PID with a different
		// session is not the core we started and must never be signalled.
		deadline := time.Now().Add(5 * time.Second)
		for {
			env, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(corePID), "environ"))
			if os.IsNotExist(err) || (err == nil && !hasSession(env, session)) {
				t.Logf("isolated core pid %d exited", corePID)
				break
			}
			if err != nil || time.Now().After(deadline) {
				t.Errorf("cannot verify isolated core pid %d stopped: %v", corePID, err)
				break
			}
			time.Sleep(20 * time.Millisecond)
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
	var initial struct {
		Terminals []wtTerminal `json:"terminals"`
	}
	if err := json.Unmarshal(hc("ls", "--all", "--json"), &initial); err != nil || len(initial.Terminals) != 0 {
		t.Fatalf("isolated session must start empty: %+v, %v", initial, err)
	}
	var status struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(hc("server", "status", "--json"), &status); err != nil || status.PID <= 0 {
		t.Fatalf("isolated core status: %+v, %v", status, err)
	}
	corePID = status.PID
	coreEnv, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(corePID), "environ"))
	if err != nil || !hasSession(coreEnv, session) {
		t.Fatalf("core pid does not belong to isolated session: %v", err)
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
	if code != 0 || !strings.Contains(out, child) || strings.Contains(out, unrelated) {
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
	if err := json.Unmarshal(hc("get", "--json", unrelated), &got); err != nil || got.Labels["owner"] != "tother" || got.State != "live" {
		t.Fatalf("unrelated terminal changed: %+v, %v", got, err)
	}
}
