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
		fmt.Fprint(a.Stdout, `Usage: gantry wt <new|list|clean> [args]

Subcommands:
  wt new [--dir <project-dir>] [--json] <type> <issue-num> <slug> [base-ref]
      Fetches origin and creates a worktree from detached, clean main/ (requires git).

  wt list [--dir <project-dir>] [--json]
      Lists git worktrees registered under <project-dir>/main.

  wt clean [--dir <project-dir>] [--terminals-only | --stale] [--json] <worktree-name> [hc-terminal ...]
      Removes a clean worktree and retires owned hc terminals. --terminals-only preserves
      the worktree; --stale reports candidates without changes (uses gh for PR status).
      Explicit terminal names bypass ownership discovery.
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
		return nil, fmt.Errorf("%s is not a git clone; run `gantry init` first", mainDir)
	}
	res, err := a.runGit(mainDir, "worktree", "list", "--porcelain", "-z")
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
	for _, line := range strings.Split(out, "\x00") {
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
		return a.fail(jsonOut, "usage: gantry wt new [--dir <project-dir>] [--json] <type> <issue-num> <slug> [base-ref]")
	}

	if _, err := a.lookPath("git"); err != nil {
		return a.fail(jsonOut, "git not found on PATH; install Git and retry")
	}
	for _, part := range pos[:3] {
		if err := validateWorktreeName(part); err != nil {
			return a.fail(jsonOut, err.Error())
		}
	}
	wtType, issue, slug := pos[0], pos[1], pos[2]
	wtName := fmt.Sprintf("%s-%s-%s", wtType, issue, slug)
	branch := fmt.Sprintf("%s/%s-%s", wtType, issue, slug)
	baseRef := ""
	if len(pos) == 4 {
		baseRef = pos[3]
		if strings.HasPrefix(baseRef, "-") {
			return a.fail(jsonOut, "base ref must not start with '-'")
		}
	}

	projectDir, err := a.resolveWTProject(flags["dir"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	wtPath, exists, err := inspectWTPath(projectDir, wtName)
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if exists {
		return a.fail(jsonOut, fmt.Sprintf("worktree path already exists: %s", wtPath))
	}
	main := a.checkMainClean(projectDir)
	if !main.OK {
		return a.fail(jsonOut, main.Error)
	}
	branchRef := "refs/heads/" + branch
	if _, err := a.runGit(main.Path, "check-ref-format", branchRef); err != nil {
		return a.fail(jsonOut, fmt.Sprintf("invalid branch %q", branch))
	}
	var output strings.Builder
	fmt.Fprintf(&output, "Fetching origin in %s...\n", main.Path)
	if out, err := a.runGit(main.Path, "fetch", "--prune", "origin"); err != nil {
		return a.fail(jsonOut, commandFailure("git fetch --prune origin", out, err).Error())
	}
	if baseRef == "" {
		out, err := a.runGit(main.Path, "symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD")
		baseRef = "origin/main"
		if err == nil {
			baseRef = strings.TrimSpace(out.Stdout)
		} else if out.ExitCode != 1 {
			return a.fail(jsonOut, commandFailure("resolve origin/HEAD", out, err).Error())
		}
	}

	var addArgs []string
	out, err := a.runGit(main.Path, "show-ref", "--verify", "--quiet", branchRef)
	switch {
	case err == nil:
		fmt.Fprintf(&output, "Checking out existing branch %s -> %s\n", branch, wtPath)
		addArgs = []string{"worktree", "add", "--", wtPath, branch}
	case out.ExitCode == 1:
		base, err := a.runGit(main.Path, "rev-parse", "--verify", "--end-of-options", baseRef+"^{commit}")
		if err != nil {
			return a.fail(jsonOut, commandFailure(fmt.Sprintf("resolve base ref %q", baseRef), base, err).Error())
		}
		fmt.Fprintf(&output, "Creating branch %s from %s -> %s\n", branch, baseRef, wtPath)
		addArgs = []string{"worktree", "add", "-b", branch, "--", wtPath, strings.TrimSpace(base.Stdout)}
	default:
		return a.fail(jsonOut, commandFailure("check existing branch", out, err).Error())
	}
	if out, err := a.runGit(main.Path, addArgs...); err != nil {
		return a.fail(jsonOut, commandFailure("git worktree add", out, err).Error())
	} else {
		output.WriteString(out.Stdout)
	}
	fmt.Fprintf(&output, "Ready: %s (branch: %s)\n", wtPath, branch)
	if jsonOut {
		return a.writeJSON(wtNewResult{OK: true, ProjectDir: projectDir, WorktreeName: wtName,
			Branch: branch, Path: wtPath, BaseRef: baseRef, Output: strings.TrimSpace(output.String())})
	}
	fmt.Fprint(a.Stdout, output.String())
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
		return a.fail(jsonOut, "usage: gantry wt clean [--dir <project-dir>] [--terminals-only | --stale] [--json] <worktree-name> [hc-terminal ...]")
	}
	wtName := pos[0]
	if err := validateWorktreeName(wtName); err != nil {
		return a.fail(jsonOut, err.Error())
	}
	explicit := pos[1:]
	if stale && len(explicit) > 0 {
		return a.fail(jsonOut, "--stale does not accept explicit terminal names")
	}

	for _, term := range explicit {
		if term == "" || strings.HasPrefix(term, "-") {
			return a.fail(jsonOut, fmt.Sprintf("invalid terminal name %q", term))
		}
	}
	projectDir, err := a.resolveWTProject(flags["dir"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	wtPath, exists, err := inspectWTPath(projectDir, wtName)
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	mainDir := filepath.Join(projectDir, "main")
	mode := "clean"
	switch {
	case stale:
		mode = "stale"
	case terminalsOnly:
		mode = "terminals-only"
	default:
		if main := a.checkMainClean(projectDir); !main.OK {
			return a.fail(jsonOut, main.Error)
		}
		if exists {
			if err := a.checkWTRemovable(projectDir, wtPath); err != nil {
				return a.fail(jsonOut, err.Error())
			}
		}
	}

	res := wtCleanResult{OK: true, ProjectDir: projectDir, Mode: mode,
		WorktreeName: wtName, Path: wtPath, Explicit: explicit}
	var output strings.Builder
	if len(explicit) > 0 {
		// Explicit names remain an operator assertion, with best-effort kill/rm.
		if _, err := a.lookPath("hc"); err == nil {
			for _, term := range explicit {
				fmt.Fprintf(&output, "Stopping hc terminal: %s\n", term)
				_, _ = a.runCmd(projectDir, "hc", "kill", term)
				_, _ = a.runCmd(projectDir, "hc", "rm", term)
			}
		}
	} else {
		scope, err := a.wtTerminalScope(projectDir, wtName, wtPath)
		if err != nil {
			return a.fail(jsonOut, err.Error())
		}
		candidates, err := scope.discover(a)
		if err != nil {
			return a.fail(jsonOut, err.Error())
		}
		if stale {
			res.Stale, err = a.staleWTTerminals(mainDir, scope.branch, candidates)
			if err != nil {
				return a.fail(jsonOut, err.Error())
			}
			fmt.Fprintln(&output, "ADDRESS\tROLE\tSTATE\tREASON")
			for _, term := range res.Stale {
				fmt.Fprintf(&output, "%s\t%s\t%s\t%s\n", term.Address, term.Role, term.State, term.Reason)
			}
		} else if err := scope.retire(a, candidates, &output); err != nil {
			return a.fail(jsonOut, err.Error())
		}
	}

	if mode == "clean" {
		if exists {
			fmt.Fprintf(&output, "Removing worktree: %s\n", wtPath)
			if out, err := a.runGit(mainDir, "worktree", "remove", "--", wtPath); err != nil {
				return a.fail(jsonOut, commandFailure("git worktree remove", out, err).Error())
			}
		} else {
			fmt.Fprintf(&output, "Worktree path not present: %s (metadata not pruned).\n", wtPath)
		}
	}
	if jsonOut {
		res.Output = strings.TrimSpace(output.String())
		return a.writeJSON(res)
	}
	fmt.Fprint(a.Stdout, output.String())
	return 0
}

func validateWorktreeName(name string) error {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return fmt.Errorf("expected a worktree name, not a path: %q", name)
	}
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid worktree name %q: must not start with '-'", name)
	}
	if strings.ContainsAny(name, "\x00\r\n\t") || filepath.VolumeName(name) != "" {
		return fmt.Errorf("invalid worktree name %q", name)
	}
	return nil
}

func (a *App) resolveWTProject(dir string) (string, error) {
	projectDir, err := a.resolveDir(dir)
	if err != nil {
		return "", err
	}
	// Match the physical workspace path used by git and the legacy scripts.
	return filepath.EvalSymlinks(projectDir)
}

func inspectWTPath(projectDir, name string) (path string, exists bool, err error) {
	root := filepath.Join(projectDir, "worktrees")
	path = filepath.Join(root, name)
	for _, dir := range []string{root, path} {
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			return path, false, nil
		}
		if err != nil {
			return path, false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return path, false, fmt.Errorf("worktree paths must not be symlinks: %s", dir)
		}
		if !info.IsDir() {
			return path, false, fmt.Errorf("not a worktree directory: %s", dir)
		}
	}
	return path, true, nil
}

func (a *App) checkWTRemovable(projectDir, path string) error {
	top, err := a.runGit(path, "rev-parse", "--show-toplevel")
	if err != nil || strings.TrimSuffix(top.Stdout, "\n") != path {
		return fmt.Errorf("not the expected worktree: %s", path)
	}
	status, err := a.runGit(path, "--no-optional-locks", "status", "--porcelain", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return commandFailure("inspect worktree status", status, err)
	}
	if status.Stdout != "" {
		return fmt.Errorf("worktree has uncommitted or untracked changes: %s", path)
	}
	worktrees, err := a.listWorktrees(projectDir)
	if err != nil {
		return err
	}
	for _, wt := range worktrees {
		if wt.Path == path && !wt.Bare && !wt.Locked && !wt.Prunable {
			return nil
		}
	}
	return fmt.Errorf("worktree is not registered in main/ or is locked or prunable: %s", path)
}

func commandFailure(action string, out cmdResult, err error) error {
	for _, text := range []string{out.Stderr, out.Stdout} {
		if text = strings.TrimSpace(text); text != "" {
			return fmt.Errorf("%s: %s", action, text)
		}
	}
	return fmt.Errorf("%s: %w", action, err)
}
