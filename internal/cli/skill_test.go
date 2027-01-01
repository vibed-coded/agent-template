package cli

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	scaffold "github.com/vibed-coded/gantry"
)

func TestSkillFlag(t *testing.T) {
	emptyDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	app := &App{
		Stdout: &stdout,
		Stderr: &stderr,
		Getenv: func(key string) string {
			if key == "PATH" {
				return ""
			}
			return ""
		},
		Getwd: func() (string, error) {
			return emptyDir, nil
		},
	}

	code := app.Run([]string{"--skill"})
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %q)", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected clean stderr, got %q", stderr.String())
	}

	out := stdout.String()
	// Canonical embedded match against SKILL.md on disk (frontmatter preserved at byte 0).
	canonicalPath := filepath.Join("..", "..", "SKILL.md")
	canonicalBytes, err := os.ReadFile(canonicalPath)
	if err != nil {
		t.Fatalf("read canonical %s: %v", canonicalPath, err)
	}
	if scaffold.SkillDoc != string(canonicalBytes) {
		t.Fatalf("embedded scaffold.SkillDoc does not match canonical %s", canonicalPath)
	}
	if !strings.HasPrefix(out, scaffold.SkillDoc) {
		t.Fatalf("gantry --skill output does not start with canonical SKILL.md content")
	}

	// Version stamp must match `gantry version`.
	wantVersion := fmt.Sprintf("gantry %s (%s)", ScaffoldVersion(), runtime.Version())
	if !strings.Contains(out, wantVersion) {
		t.Fatalf("expected --skill output to contain version stamp %q", wantVersion)
	}

	var verOut, verErr bytes.Buffer
	verApp := &App{Stdout: &verOut, Stderr: &verErr, Getenv: app.Getenv, Getwd: app.Getwd}
	if got := verApp.Run([]string{"version"}); got != 0 {
		t.Fatalf("gantry version failed with exit %d", got)
	}
	versionLine := strings.TrimSpace(verOut.String())
	if !strings.Contains(out, versionLine) {
		t.Fatalf("expected --skill output to match gantry version output %q", versionLine)
	}

	// Core commands and flags must be documented.
	for _, needle := range []string{
		"main/",
		"worktrees/",
		"init",
		"update",
		"hc install",
		"supervisor launch",
		"wt new",
		"wt list",
		"wt clean",
		"doctor",
		"check-main-clean",
		"check-baseline",
		"BASE_REF",
		"ALLOW_BASELINE_CHANGES",
		"status",
		"version",
		"--json",
		"--dry-run",
		"--skill",
		"root-only",
		"detached",
		"One writer per worktree",
		"Fail-closed",
		"No auto-retry",
		"Human-approved merges",
	} {
		if !strings.Contains(out, needle) {
			t.Errorf("expected --skill output to contain %q", needle)
		}
	}
}

func TestSkillFlagRejectsExtraArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	app := &App{
		Stdout: &stdout,
		Stderr: &stderr,
		Getenv: func(string) string { return "" },
		Getwd:  func() (string, error) { return t.TempDir(), nil },
	}

	code := app.Run([]string{"--skill", "wt"})
	if code != 2 {
		t.Fatalf("expected exit 2, got %d", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected empty stdout, got %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "root-only") {
		t.Fatalf("expected stderr to explain root-only behavior, got %q", stderr.String())
	}
}

func TestHelpDocumentsSkill(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"help"}} {
		var stdout, stderr bytes.Buffer
		app := &App{
			Stdout: &stdout,
			Stderr: &stderr,
			Getenv: func(string) string { return "" },
			Getwd:  func() (string, error) { return t.TempDir(), nil },
		}
		if code := app.Run(args); code != 0 {
			t.Fatalf("gantry %v exited %d (stderr: %q)", args, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "--skill") {
			t.Errorf("gantry %v output missing --skill documentation", args)
		}
		if !strings.Contains(stdout.String(), "root-only") {
			t.Errorf("gantry %v output missing root-only note for --skill", args)
		}
	}
}

func TestSkillBinaryWorksWithoutWorkspaceOrTools(t *testing.T) {
	binPath := filepath.Join(t.TempDir(), "gantry")
	build := exec.Command("go", "build", "-o", binPath, "../../cmd/gantry")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}

	emptyDir := t.TempDir()
	env := []string{
		"PATH=",
		"HOME=" + t.TempDir(),
	}

	skillCmd := exec.Command(binPath, "--skill")
	skillCmd.Dir = emptyDir
	skillCmd.Env = env
	var skillOut, skillErr bytes.Buffer
	skillCmd.Stdout = &skillOut
	skillCmd.Stderr = &skillErr
	if err := skillCmd.Run(); err != nil {
		t.Fatalf("gantry --skill failed without tools/workspace: %v (stderr: %q)", err, skillErr.String())
	}
	if skillErr.Len() != 0 {
		t.Fatalf("expected no stderr from gantry --skill, got %q", skillErr.String())
	}

	verCmd := exec.Command(binPath, "version")
	verCmd.Dir = emptyDir
	verCmd.Env = env
	verOut, err := verCmd.Output()
	if err != nil {
		t.Fatalf("gantry version failed: %v", err)
	}
	wantVer := strings.TrimSpace(string(verOut))
	if !strings.Contains(skillOut.String(), wantVer) {
		t.Fatalf("expected binary --skill output to contain %q", wantVer)
	}
}
