package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type worktreeEntry struct {
	Path     string `json:"path"`
	HEAD     string `json:"head,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Detached bool   `json:"detached,omitempty"`
	Bare     bool   `json:"bare,omitempty"`
	Locked   bool   `json:"locked,omitempty"`
	Prunable bool   `json:"prunable,omitempty"`
}

type wtListResult struct {
	OK         bool            `json:"ok"`
	ProjectDir string          `json:"project_dir"`
	Worktrees  []worktreeEntry `json:"worktrees"`
}

type wtNewResult struct {
	OK           bool   `json:"ok"`
	ProjectDir   string `json:"project_dir"`
	WorktreeName string `json:"worktree_name"`
	Branch       string `json:"branch"`
	Path         string `json:"path"`
	BaseRef      string `json:"base_ref,omitempty"`
	Output       string `json:"output,omitempty"`
}

type staleCandidate struct {
	Address string `json:"address"`
	Role    string `json:"role"`
	State   string `json:"state"`
	Reason  string `json:"reason"`
}

type wtCleanResult struct {
	OK           bool             `json:"ok"`
	ProjectDir   string           `json:"project_dir"`
	Mode         string           `json:"mode"` // "clean", "terminals-only", "stale"
	WorktreeName string           `json:"worktree_name"`
	Path         string           `json:"path"`
	Explicit     []string         `json:"explicit_terminals,omitempty"`
	Stale        []staleCandidate `json:"stale,omitempty"`
	Output       string           `json:"output,omitempty"`
}

func (a *App) runWT(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(a.Stdout, `Usage: agent-template wt <new|list|clean> [args]

Subcommands:
  wt new [--dir <project-dir>] [--json] <type> <issue-num> <slug> [base-ref]
      Delegates to <project-dir>/scripts/wt-new.sh (requires git and bash).

  wt list [--dir <project-dir>] [--json]
      Lists git worktrees registered under <project-dir>/main.

  wt clean [--dir <project-dir>] [--terminals-only | --stale] [--json] <worktree-name> [hc-terminal ...]
      Delegates to <project-dir>/scripts/wt-clean.sh, preserving #10 safety checks
      (requires bash; label discovery/--stale require python3 and scripts/wt-terminals.py).
`)
		if len(args) == 0 {
			return 2
		}
		return 0
	}

	switch args[0] {
	case "new":
		return a.runWTNew(args[1:])
	case "list":
		return a.runWTList(args[1:])
	case "clean":
		return a.runWTClean(args[1:])
	default:
		return a.fail(false, fmt.Sprintf("unknown wt subcommand %q (expected: new, list, clean)", args[0]))
	}
}

func (a *App) listWorktrees(projectDir string) ([]worktreeEntry, error) {
	mainDir := filepath.Join(projectDir, "main")
	if _, err := os.Stat(filepath.Join(mainDir, ".git")); err != nil {
		return nil, fmt.Errorf("%s is not a git clone; run `agent-template init` first", mainDir)
	}
	res, err := a.runGit(mainDir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("git worktree list failed: %s", strings.TrimSpace(res.Stderr))
	}
	return parseWorktreePorcelain(res.Stdout), nil
}

func parseWorktreePorcelain(out string) []worktreeEntry {
	var entries []worktreeEntry
	var cur *worktreeEntry
	flush := func() {
		if cur != nil && cur.Path != "" {
			entries = append(entries, *cur)
		}
		cur = nil
	}
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "worktree ") {
			flush()
			cur = &worktreeEntry{Path: strings.TrimPrefix(line, "worktree ")}
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case strings.HasPrefix(line, "HEAD "):
			cur.HEAD = strings.TrimPrefix(line, "HEAD ")
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimPrefix(line, "branch ")
			cur.Branch = strings.TrimPrefix(ref, "refs/heads/")
		case line == "detached":
			cur.Detached = true
		case line == "bare":
			cur.Bare = true
		case line == "locked" || strings.HasPrefix(line, "locked "):
			cur.Locked = true
		case line == "prunable" || strings.HasPrefix(line, "prunable "):
			cur.Prunable = true
		}
	}
	flush()
	return entries
}

func (a *App) runWTList(args []string) int {
	flags, pos, err := parseArgs(args, []flagDef{
		{name: "dir", takesValue: true},
		{name: "json", takesValue: false},
	})
	jsonOut := boolFlag(flags, "json")
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if boolFlag(flags, "help") {
		return a.runWT([]string{"--help"})
	}
	if len(pos) > 0 {
		return a.fail(jsonOut, "wt list takes no positional arguments")
	}

	if _, err := a.lookPath("git"); err != nil {
		return a.fail(jsonOut, "git not found on PATH; install Git and retry")
	}
	projectDir, err := a.resolveDir(flags["dir"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	entries, err := a.listWorktrees(projectDir)
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	res := wtListResult{
		OK:         true,
		ProjectDir: projectDir,
		Worktrees:  entries,
	}
	if jsonOut {
		return a.writeJSON(res)
	}
	for _, wt := range entries {
		headShort := wt.HEAD
		if len(headShort) > 7 {
			headShort = headShort[:7]
		}
		ref := "(detached HEAD)"
		if wt.Branch != "" {
			ref = "[" + wt.Branch + "]"
		} else if wt.Bare {
			ref = "(bare)"
		}
		fmt.Fprintf(a.Stdout, "%s  %s %s\n", wt.Path, headShort, ref)
	}
	return 0
}

func (a *App) runWTNew(args []string) int {
	flags, pos, err := parseArgs(args, []flagDef{
		{name: "dir", takesValue: true},
		{name: "json", takesValue: false},
	})
	jsonOut := boolFlag(flags, "json")
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if boolFlag(flags, "help") {
		return a.runWT([]string{"--help"})
	}
	if len(pos) < 3 || len(pos) > 4 {
		return a.fail(jsonOut, "usage: agent-template wt new [--dir <project-dir>] [--json] <type> <issue-num> <slug> [base-ref]")
	}

	if _, err := a.lookPath("git"); err != nil {
		return a.fail(jsonOut, "git not found on PATH; install Git and retry")
	}
	if _, err := a.lookPath("bash"); err != nil {
		return a.fail(jsonOut, "bash not found on PATH; wt new reuses scripts/wt-new.sh which requires bash")
	}

	projectDir, err := a.resolveDir(flags["dir"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	mainCheck := a.checkMainClean(projectDir)
	if !mainCheck.OK {
		return a.fail(jsonOut, mainCheck.Error)
	}

	scriptPath := filepath.Join(projectDir, "scripts", "wt-new.sh")
	if _, err := os.Stat(scriptPath); err != nil {
		return a.fail(jsonOut, fmt.Sprintf("missing %s; initialize this project workspace first", scriptPath))
	}

	cmdArgs := append([]string{scriptPath}, pos...)
	out, err := a.runCmd(projectDir, "bash", cmdArgs...)
	if err != nil {
		msg := strings.TrimSpace(out.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(out.Stdout)
		}
		if msg == "" {
			msg = err.Error()
		}
		return a.fail(jsonOut, msg)
	}

	wtType, issue, slug := pos[0], pos[1], pos[2]
	baseRef := ""
	if len(pos) == 4 {
		baseRef = pos[3]
	}
	wtName := fmt.Sprintf("%s-%s-%s", wtType, issue, slug)
	res := wtNewResult{
		OK:           true,
		ProjectDir:   projectDir,
		WorktreeName: wtName,
		Branch:       fmt.Sprintf("%s/%s-%s", wtType, issue, slug),
		Path:         filepath.Join(projectDir, "worktrees", wtName),
		BaseRef:      baseRef,
		Output:       strings.TrimSpace(out.Stdout),
	}
	if jsonOut {
		return a.writeJSON(res)
	}
	if out.Stdout != "" {
		fmt.Fprint(a.Stdout, out.Stdout)
	}
	return 0
}

func (a *App) runWTClean(args []string) int {
	flags, pos, err := parseArgs(args, []flagDef{
		{name: "dir", takesValue: true},
		{name: "terminals-only", takesValue: false},
		{name: "stale", takesValue: false},
		{name: "json", takesValue: false},
	})
	jsonOut := boolFlag(flags, "json")
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if boolFlag(flags, "help") {
		return a.runWT([]string{"--help"})
	}

	terminalsOnly := boolFlag(flags, "terminals-only")
	stale := boolFlag(flags, "stale")
	if terminalsOnly && stale {
		return a.fail(jsonOut, "--terminals-only and --stale are mutually exclusive")
	}
	if len(pos) < 1 {
		return a.fail(jsonOut, "usage: agent-template wt clean [--dir <project-dir>] [--terminals-only | --stale] [--json] <worktree-name> [hc-terminal ...]")
	}
	wtName := pos[0]
	if err := validateWorktreeName(wtName); err != nil {
		return a.fail(jsonOut, err.Error())
	}
	explicit := pos[1:]
	if stale && len(explicit) > 0 {
		return a.fail(jsonOut, "--stale does not accept explicit terminal names")
	}

	if _, err := a.lookPath("bash"); err != nil {
		return a.fail(jsonOut, "bash not found on PATH; wt clean reuses scripts/wt-clean.sh which requires bash")
	}

	projectDir, err := a.resolveDir(flags["dir"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	scriptPath := filepath.Join(projectDir, "scripts", "wt-clean.sh")
	if _, err := os.Stat(scriptPath); err != nil {
		return a.fail(jsonOut, fmt.Sprintf("missing %s; initialize this project workspace first", scriptPath))
	}

	// Provide actionable preflight if label discovery / --stale needs python3 or wt-terminals.py.
	if len(explicit) == 0 {
		helperPath := filepath.Join(projectDir, "scripts", "wt-terminals.py")
		if _, err := a.lookPath("python3"); err != nil {
			return a.fail(jsonOut, "label discovery/--stale requires python3 and scripts/wt-terminals.py; install python3 or pass explicit terminal names")
		}
		if _, err := os.Stat(helperPath); err != nil {
			return a.fail(jsonOut, fmt.Sprintf("label discovery/--stale requires %s; backfill with init or pass explicit terminal names", helperPath))
		}
	}

	mode := "clean"
	scriptArgs := []string{scriptPath}
	if terminalsOnly {
		mode = "terminals-only"
		scriptArgs = append(scriptArgs, "--terminals-only")
	} else if stale {
		mode = "stale"
		scriptArgs = append(scriptArgs, "--stale")
	}
	scriptArgs = append(scriptArgs, wtName)
	scriptArgs = append(scriptArgs, explicit...)

	out, err := a.runCmd(projectDir, "bash", scriptArgs...)
	if err != nil {
		msg := strings.TrimSpace(out.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(out.Stdout)
		}
		if msg == "" {
			msg = err.Error()
		}
		return a.fail(jsonOut, msg)
	}

	res := wtCleanResult{
		OK:           true,
		ProjectDir:   projectDir,
		Mode:         mode,
		WorktreeName: wtName,
		Path:         filepath.Join(projectDir, "worktrees", wtName),
		Explicit:     explicit,
		Output:       strings.TrimSpace(out.Stdout),
	}
	if stale {
		res.Stale = parseStaleTSV(out.Stdout)
	}
	if jsonOut {
		return a.writeJSON(res)
	}
	if out.Stdout != "" {
		fmt.Fprint(a.Stdout, out.Stdout)
	}
	return 0
}

func validateWorktreeName(name string) error {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return fmt.Errorf("expected a worktree name, not a path: %q", name)
	}
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid worktree name %q: must not start with '-'", name)
	}
	return nil
}

func parseStaleTSV(output string) []staleCandidate {
	var items []staleCandidate
	for i, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if i == 0 && strings.HasPrefix(line, "ADDRESS\t") {
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 4)
		if len(parts) < 4 {
			continue
		}
		items = append(items, staleCandidate{
			Address: parts[0],
			Role:    parts[1],
			State:   parts[2],
			Reason:  parts[3],
		})
	}
	return items
}
