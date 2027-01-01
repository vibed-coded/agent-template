package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunCmdProcessContract(t *testing.T) {
	h := newHarness(t)
	app := &App{Getenv: func(k string) string { return h.env[k] }}
	result, err := app.runCmd(h.root, "sh", "-c", `printf '%s|%s' "$PWD" "$HOME"; printf problem >&2; exit 7`)
	if err == nil || result.ExitCode != 7 || result.Stdout != h.root+"|"+h.homeDir || result.Stderr != "problem" {
		t.Fatalf("exit contract: %+v, %v", result, err)
	}
	result, err = app.runCmd(h.root, "sh", "-c", "printf success")
	if err != nil || result.Stdout != "success" || result.ExitCode != 0 {
		t.Fatalf("success: %+v, %v", result, err)
	}
	result, err = app.runCmd(h.root, "no-such-gantry-tool")
	if err == nil || result.ExitCode != -1 {
		t.Fatalf("missing: %+v, %v", result, err)
	}
	bad := filepath.Join(h.root, "bad-executable")
	if err := os.WriteFile(bad, []byte("invalid executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	result, err = app.runCmd(h.root, bad)
	if err == nil || result.ExitCode != -1 {
		t.Fatalf("spawn error: %+v, %v", result, err)
	}
	result, err = app.runCmd(filepath.Join(h.root, "missing-directory"), "sh", "-c", "true")
	if err == nil || result.ExitCode != -1 || strings.Contains(result.Stdout, "success") {
		t.Fatalf("directory error: %+v, %v", result, err)
	}
}
