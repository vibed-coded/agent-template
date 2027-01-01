package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type cmdResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

func (a *App) lookPath(tool string) (string, error) {
	pathEnv := a.Getenv("PATH")
	if pathEnv == "" {
		return "", fmt.Errorf("%s not found on PATH", tool)
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			dir = "."
		}
		candidate := filepath.Join(dir, tool)
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			continue
		}
		if info.Mode()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s not found on PATH", tool)
}

func (a *App) envList() []string {
	// Start from os.Environ() and override keys if App.Getenv returns different values
	// for commonly isolated variables (PATH, HOME, XDG_*, HC_TERMINAL_ID).
	base := os.Environ()
	overrides := []string{"PATH", "HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "HC_TERMINAL_ID"}
	overMap := make(map[string]string, len(overrides))
	for _, k := range overrides {
		overMap[k] = a.Getenv(k)
	}

	out := make([]string, 0, len(base)+len(overrides))
	seen := make(map[string]bool, len(overrides))
	for _, entry := range base {
		k, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if v, exists := overMap[k]; exists {
			seen[k] = true
			if v != "" {
				out = append(out, k+"="+v)
			}
			continue
		}
		out = append(out, entry)
	}
	for _, k := range overrides {
		if !seen[k] && overMap[k] != "" {
			out = append(out, k+"="+overMap[k])
		}
	}
	return out
}

func (a *App) runCmd(dir string, name string, args ...string) (cmdResult, error) {
	if a.runExternal != nil {
		return a.runExternal(dir, name, args...)
	}
	binPath := name
	if !strings.Contains(name, string(filepath.Separator)) {
		p, err := a.lookPath(name)
		if err != nil {
			return cmdResult{ExitCode: -1}, err
		}
		binPath = p
	}
	cmd := exec.Command(binPath, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = a.envList()

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := cmdResult{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
		return res, err
	}
	return res, nil
}

// runGitSanitized runs git without inheriting GIT_DIR/GIT_WORK_TREE overrides
// so checks inspect the exact directory requested.
func (a *App) runGit(dir string, args ...string) (cmdResult, error) {
	binPath, err := a.lookPath("git")
	if err != nil {
		return cmdResult{ExitCode: -1}, err
	}
	cmd := exec.Command(binPath, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	rawEnv := a.envList()
	filtered := make([]string, 0, len(rawEnv))
	for _, entry := range rawEnv {
		k, _, _ := strings.Cut(entry, "=")
		if k == "GIT_DIR" || k == "GIT_WORK_TREE" || k == "GIT_INDEX_FILE" || k == "GIT_COMMON_DIR" {
			continue
		}
		filtered = append(filtered, entry)
	}
	cmd.Env = filtered

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	res := cmdResult{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
		return res, err
	}
	return res, nil
}

// findContainingGitDir walks up from targetDir to the nearest existing directory
// and checks whether it is inside a git working tree or a git metadata directory
// (such as a bare repository or a .git/ directory).
// Returns (gitLocation, true, nil) when inside any git repo or metadata directory.
func (a *App) findContainingGitDir(targetDir string) (string, bool, error) {
	probe := targetDir
	for {
		info, err := os.Lstat(probe)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return "", false, fmt.Errorf("path %q is a symlink; use a concrete workspace directory", probe)
			}
			if !info.IsDir() {
				return "", false, fmt.Errorf("path %q exists and is not a directory", probe)
			}
			break
		}
		if !os.IsNotExist(err) {
			return "", false, fmt.Errorf("inspect %q: %w", probe, err)
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", false, nil
		}
		probe = parent
	}

	inWorkTree, wtErr := a.runGit(probe, "rev-parse", "--is-inside-work-tree")
	if wtErr == nil && strings.TrimSpace(inWorkTree.Stdout) == "true" {
		topRes, err := a.runGit(probe, "rev-parse", "--show-toplevel")
		if err != nil {
			return probe, true, nil
		}
		return strings.TrimSpace(topRes.Stdout), true, nil
	}

	inGitDir, gdErr := a.runGit(probe, "rev-parse", "--is-inside-git-dir")
	if gdErr == nil && strings.TrimSpace(inGitDir.Stdout) == "true" {
		gdRes, err := a.runGit(probe, "rev-parse", "--absolute-git-dir")
		if err != nil {
			return probe, true, nil
		}
		return strings.TrimSpace(gdRes.Stdout), true, nil
	}

	// Also guard bare repositories explicitly in case rev-parse output differs.
	isBare, bareErr := a.runGit(probe, "rev-parse", "--is-bare-repository")
	if bareErr == nil && strings.TrimSpace(isBare.Stdout) == "true" {
		gdRes, err := a.runGit(probe, "rev-parse", "--absolute-git-dir")
		if err != nil {
			return probe, true, nil
		}
		return strings.TrimSpace(gdRes.Stdout), true, nil
	}

	return "", false, nil
}

// isRemoteRepoURL reports whether raw looks like a URL or scp-like SSH remote
// rather than a local filesystem path.
func isRemoteRepoURL(raw string) bool {
	if strings.Contains(raw, "://") {
		return true
	}
	beforeSlash, _, _ := strings.Cut(raw, "/")
	return strings.Contains(beforeSlash, ":")
}

// resolveRepoURL resolves local relative repository paths against caller cwd (a.Getwd)
// while preserving remote URLs and scp-like remotes unchanged.
func (a *App) resolveRepoURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || isRemoteRepoURL(s) || filepath.IsAbs(s) {
		return s, nil
	}
	wd, err := a.Getwd()
	if err != nil {
		return "", fmt.Errorf("resolve current working directory for repo path %q: %w", s, err)
	}
	return filepath.Abs(filepath.Join(wd, s))
}

type mainStatus struct {
	Path     string `json:"path"`
	Exists   bool   `json:"exists"`
	Clean    bool   `json:"clean"`
	Detached bool   `json:"detached"`
	Branch   string `json:"branch,omitempty"`
	Commit   string `json:"commit,omitempty"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
	Action   string `json:"action,omitempty"`
	ExitCode int    `json:"-"`

	statusOutput string
}

// checkMainClean verifies the workspace's canonical clone without modifying its index.
func (a *App) checkMainClean(projectDir string) mainStatus {
	mainDir := filepath.Join(projectDir, "main")
	st := mainStatus{Path: mainDir}

	if info, err := os.Lstat(mainDir); err != nil {
		st.Error = fmt.Sprintf("%s is not a git clone; run `gantry init` first", mainDir)
		st.ExitCode = 1
		return st
	} else if info.Mode()&os.ModeSymlink != 0 {
		st.Error = fmt.Sprintf("%s must not be a symlink", mainDir)
		st.ExitCode = 1
		return st
	}

	if info, err := os.Stat(filepath.Join(mainDir, ".git")); err != nil || !info.IsDir() {
		st.Error = fmt.Sprintf("%s is not a git clone; run `gantry init` first", mainDir)
		st.ExitCode = 1
		return st
	}
	st.Exists = true

	porcelain, err := a.runGit(mainDir, "--no-optional-locks", "status", "--porcelain")
	if err != nil {
		st.Error = commandFailure("cannot inspect "+mainDir+" status", porcelain, err).Error()
		st.ExitCode = 1
		return st
	}
	if porcelain.Stdout != "" {
		st.statusOutput = porcelain.Stdout
		st.Error = fmt.Sprintf("%s has uncommitted changes; agents must never edit main/", mainDir)
		st.ExitCode = 1
		return st
	}
	st.Clean = true

	sym, err := a.runGit(mainDir, "symbolic-ref", "-q", "--short", "HEAD")
	if err == nil {
		st.Branch = strings.TrimSpace(sym.Stdout)
		st.Error = fmt.Sprintf("%s is on branch %q instead of detached HEAD; run: git -C %q checkout --detach", mainDir, st.Branch, mainDir)
		st.ExitCode = 2
		return st
	}
	if sym.ExitCode != 1 {
		st.Error = commandFailure("cannot inspect "+mainDir+" HEAD", sym, err).Error()
		st.ExitCode = 1
		return st
	}
	st.Detached = true

	rev, err := a.runGit(mainDir, "rev-parse", "--short", "HEAD")
	if err != nil {
		st.Error = commandFailure("cannot resolve "+mainDir+" HEAD", rev, err).Error()
		st.ExitCode = 1
		return st
	}
	st.Commit = strings.TrimSpace(rev.Stdout)
	st.OK = true
	return st
}

// normalizeRepoURL normalizes minor URL formatting differences (trailing slash / .git)
// so re-running init with equivalent URLs succeeds while different repos fail closed.
// Relative local paths are resolved against wd.
func normalizeRepoURL(raw, wd string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimRight(s, "/")
	if !isRemoteRepoURL(s) {
		if !filepath.IsAbs(s) && wd != "" {
			s = filepath.Join(wd, s)
		}
		if abs, err := filepath.Abs(s); err == nil {
			s = abs
		}
	}
	s = strings.TrimSuffix(s, ".git")
	return s
}

func computeWikiURL(repoURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(repoURL), "/")
	base := strings.TrimSuffix(trimmed, ".git")
	return base + ".wiki.git"
}
