package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const baselineManifestPath = "docs/BASELINE.md"

// Match the script's manifest syntax: an unordered bullet with one non-empty backtick-quoted path.
var baselinePathPattern = regexp.MustCompile("^- `([^`]+)`")

func parseBaselinePaths(contents ...string) map[string]struct{} {
	paths := make(map[string]struct{})
	for _, content := range contents {
		for _, line := range strings.Split(content, "\n") {
			if match := baselinePathPattern.FindStringSubmatch(line); match != nil {
				paths[match[1]] = struct{}{}
			}
		}
	}
	return paths
}

func (a *App) runCheckBaseline(args []string) int {
	flags, pos, err := parseArgs(args, nil)
	if err != nil {
		return a.fail(false, err.Error())
	}
	if boolFlag(flags, "help") {
		fmt.Fprint(a.Stdout, `Usage: gantry check-baseline

Check that paths listed in docs/BASELINE.md have not been deleted or renamed
relative to BASE_REF (default: origin/main). Set ALLOW_BASELINE_CHANGES=1 to
turn detected deletions or renames into a warning for explicitly authorized PRs.
Run from the repository working tree to check.
`)
		return 0
	}
	if len(pos) != 0 {
		return a.fail(false, "check-baseline takes no positional arguments")
	}
	cwd, err := a.Getwd()
	if err != nil {
		return a.fail(false, fmt.Sprintf("resolve current working directory: %v", err))
	}
	return a.checkBaseline(cwd)
}

func (a *App) checkBaseline(dir string) int {
	return a.checkBaselineWithGit(dir, a.runGit)
}

func (a *App) checkBaselineWithGit(dir string, runGit func(string, ...string) (cmdResult, error)) int {
	baseRef := a.Getenv("BASE_REF")
	if baseRef == "" {
		baseRef = "origin/main"
	}
	allowChanges := a.Getenv("ALLOW_BASELINE_CHANGES") == "1"
	manifestPath := filepath.Join(dir, filepath.FromSlash(baselineManifestPath))
	info, err := os.Stat(manifestPath)
	if err != nil && !os.IsNotExist(err) {
		return a.fail(false, fmt.Sprintf("cannot inspect %s: %v", baselineManifestPath, err))
	}
	hasLocalManifest := err == nil && info.Mode().IsRegular()
	if !hasLocalManifest && !allowChanges {
		return a.fail(false, "baseline manifest is missing or renamed: "+baselineManifestPath)
	}

	base, err := runGit(dir, "rev-parse", "--verify", "--end-of-options", baseRef+"^{commit}")
	if err != nil {
		return a.fail(false, "cannot resolve BASE_REF: "+baseRef)
	}
	baseCommit := strings.TrimSpace(base.Stdout)

	// Use both manifests so dropping an entry locally cannot unprotect a file.
	var contents []string
	listed, err := runGit(dir, "ls-tree", "--full-tree", baseCommit, "--", baselineManifestPath)
	if err != nil {
		return a.fail(false, commandFailure("locate baseline manifest in "+baseRef, listed, err).Error())
	}
	if listed.Stdout != "" {
		manifest, err := runGit(dir, "show", baseCommit+":"+baselineManifestPath)
		if err != nil {
			return a.fail(false, commandFailure("read baseline manifest from "+baseRef, manifest, err).Error())
		}
		contents = append(contents, manifest.Stdout)
	}
	if hasLocalManifest {
		localManifest, err := os.ReadFile(manifestPath)
		if err != nil {
			return a.fail(false, fmt.Sprintf("cannot read %s: %v", baselineManifestPath, err))
		}
		contents = append(contents, string(localManifest))
	}
	protected := parseBaselinePaths(contents...)
	if len(protected) == 0 {
		return a.fail(false, "no baseline documents listed in "+baselineManifestPath)
	}

	diff, err := runGit(dir, "diff", "--name-status", "-z", "--find-renames", baseCommit, "--")
	if err != nil {
		return a.fail(false, commandFailure("compare baseline with "+baseRef, diff, err).Error())
	}
	// Git emits status and raw paths as separate NUL-delimited fields, even for renames.
	fields := strings.Split(diff.Stdout, "\x00")
	failed := false
	for i := 0; i < len(fields) && fields[i] != ""; {
		status := fields[i]
		if i+1 >= len(fields) {
			return a.fail(false, "cannot parse git diff name-status output")
		}
		oldPath := fields[i+1]
		i += 2
		newPath := ""
		if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
			if i >= len(fields) {
				return a.fail(false, "cannot parse git diff rename output")
			}
			newPath = fields[i]
			i++
		}
		if _, ok := protected[oldPath]; !ok {
			continue
		}
		switch {
		case strings.HasPrefix(status, "D"):
			fmt.Fprintf(a.Stderr, "ERROR: baseline document deleted: %s\n", oldPath)
			failed = true
		case strings.HasPrefix(status, "R"):
			fmt.Fprintf(a.Stderr, "ERROR: baseline document renamed: %s -> %s\n", oldPath, newPath)
			failed = true
		}
	}
	if failed {
		if allowChanges {
			fmt.Fprintln(a.Stderr, "WARNING: baseline changes allowed; PR must cite explicit issue authorization.")
			return 0
		}
		fmt.Fprintln(a.Stderr, "Restore the files or obtain explicit issue authorization and document it in the PR.")
		return 1
	}
	fmt.Fprintf(a.Stdout, "OK: no baseline documents deleted or renamed relative to %s.\n", baseRef)
	return 0
}

func (a *App) runCheckMainClean(args []string) int {
	flags, pos, err := parseArgs(args, nil)
	if err != nil {
		return a.fail(false, err.Error())
	}
	if boolFlag(flags, "help") {
		fmt.Fprint(a.Stdout, `Usage: gantry check-main-clean [project-dir]

Verify that <project-dir>/main (default: ./main) is a clean Git clone with a
detached HEAD. Returns 1 for a missing clone or uncommitted changes, and 2 for
an attached branch.
`)
		return 0
	}
	if len(pos) > 1 {
		return a.fail(false, "usage: gantry check-main-clean [project-dir]")
	}
	var dir string
	if len(pos) == 1 {
		dir = pos[0]
	}
	projectDir, err := a.resolveDir(dir)
	if err != nil {
		return a.fail(false, err.Error())
	}
	status := a.checkMainClean(projectDir)
	if status.OK {
		fmt.Fprintf(a.Stdout, "OK: %s is clean and detached at %s.\n", status.Path, status.Commit)
		return 0
	}
	if status.ExitCode == 2 {
		fmt.Fprintf(a.Stderr, "WARN: %s is on branch '%s' instead of detached HEAD.\n", status.Path, status.Branch)
		fmt.Fprintf(a.Stderr, "      Run: git -C %q checkout --detach\n", status.Path)
		return 2
	}
	if status.statusOutput != "" {
		fmt.Fprintf(a.Stderr, "ERROR: %s has uncommitted changes. Agents must never edit main/.\n", status.Path)
		fmt.Fprint(a.Stderr, status.statusOutput)
		return 1
	}
	return a.fail(false, status.Error)
}
