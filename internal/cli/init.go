package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	scaffold "github.com/vibed-coded/gantry"
)

type filePlan struct {
	Path         string `json:"path"`
	Status       string `json:"status"` // "created", "would_create", "unchanged", "conflict"
	Reason       string `json:"reason,omitempty"`
	Mode         string `json:"mode"`
	SHA256       string `json:"sha256,omitempty"`
	content      []byte
	modeBits     fs.FileMode
	existingHash string
}

type wikiResult struct {
	Path   string `json:"path"`
	URL    string `json:"url"`
	Status string `json:"status"` // "cloned", "exists", "skipped_by_flag", "skipped_unavailable", "planned_if_available"
	Note   string `json:"note,omitempty"`
}

type initResult struct {
	OK                    bool       `json:"ok"`
	DryRun                bool       `json:"dry_run"`
	ProjectDir            string     `json:"project_dir"`
	RepoURL               string     `json:"repo_url"`
	Main                  mainStatus `json:"main"`
	Wiki                  wikiResult `json:"wiki"`
	Files                 []filePlan `json:"files"`
	Conflicts             []string   `json:"conflicts,omitempty"`
	ManifestPath          string     `json:"manifest_path"`
	HerdrTemplatesTouched bool       `json:"herdr_templates_touched"`
}

func (a *App) runInit(args []string) int {
	flags, pos, err := parseArgs(args, []flagDef{
		{name: "no-wiki", takesValue: false},
		{name: "dry-run", takesValue: false},
		{name: "json", takesValue: false},
	})
	jsonOut := boolFlag(flags, "json")
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if boolFlag(flags, "help") {
		fmt.Fprint(a.Stdout, `Usage: gantry init <repo-url> [dir] [--no-wiki] [--dry-run] [--json]

Initialize a distinct project workspace root containing:
  <dir>/main/               canonical clone (detached HEAD, read-only)
  <dir>/worktrees/          agent worktrees directory
  <dir>/wiki/               optional <repo>.wiki.git clone
  <dir>/AGENTS.md, docs/    scaffold files (never overwrites existing files)
  <dir>/.gantry/            provenance manifest with per-file SHA-256 checksums

Herdr templates (~/.config/herdr-core/templates/) are NEVER modified by init;
run 'gantry hc install' explicitly if needed.
`)
		return 0
	}
	if len(pos) < 1 || len(pos) > 2 {
		return a.fail(jsonOut, "usage: gantry init <repo-url> [dir] [--no-wiki] [--dry-run] [--json]")
	}

	rawRepoURL := strings.TrimSpace(pos[0])
	if rawRepoURL == "" {
		return a.fail(jsonOut, "repo-url must not be empty")
	}
	repoURL, err := a.resolveRepoURL(rawRepoURL)
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	callerWD, _ := a.Getwd()

	dirArg := "."
	if len(pos) == 2 {
		dirArg = pos[1]
	}
	dryRun := boolFlag(flags, "dry-run")
	noWiki := boolFlag(flags, "no-wiki")

	if _, err := a.lookPath("git"); err != nil {
		return a.fail(jsonOut, "git not found on PATH; install Git and retry")
	}

	targetAbs, err := a.resolveDir(dirArg)
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}

	// Dual-use guard: refuse initializing inside any git working tree, .git dir, or bare repo.
	gitLoc, insideGit, err := a.findContainingGitDir(targetAbs)
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if insideGit {
		repoHint := strings.TrimSuffix(filepath.Base(strings.TrimRight(rawRepoURL, "/")), ".git")
		if repoHint == "" || repoHint == "." || repoHint == string(filepath.Separator) {
			repoHint = "project"
		}
		return a.fail(jsonOut, fmt.Sprintf(
			"target directory %q is inside an existing git repository or metadata directory (%q). "+
				"gantry init creates a separate workspace root containing main/ and worktrees/, distinct from a repo clone or bare repo. "+
				"Choose a directory outside any git repository, e.g.: gantry init %s ../%s-work",
			targetAbs, gitLoc, rawRepoURL, repoHint,
		))
	}

	// Confine all workspace filesystem operations: reject symlinks or non-directory/non-regular entries
	// on intermediate directories, scaffold files, and the manifest path before touching disk.
	for _, relDir := range []string{"worktrees", "docs", ".gantry"} {
		if err := ensureWorkspaceSubpathSafe(targetAbs, relDir, true); err != nil {
			return a.fail(jsonOut, err.Error())
		}
	}
	if err := ensureWorkspaceSubpathSafe(targetAbs, manifestRelPath, false); err != nil {
		return a.fail(jsonOut, err.Error())
	}

	// Plan scaffold files without overwriting any existing file.
	plans := make([]filePlan, 0, len(scaffold.ProjectFiles))
	var conflicts []string
	for _, spec := range scaffold.ProjectFiles {
		if err := ensureWorkspaceSubpathSafe(targetAbs, spec.Path, false); err != nil {
			return a.fail(jsonOut, err.Error())
		}
		content, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
		if err != nil {
			return a.fail(jsonOut, fmt.Sprintf("read embedded asset %s: %v", spec.Path, err))
		}
		embeddedHash := sha256Hex(content)
		dest := filepath.Join(targetAbs, filepath.FromSlash(spec.Path))
		fp := filePlan{
			Path:     spec.Path,
			Mode:     fmt.Sprintf("%04o", spec.Mode),
			SHA256:   embeddedHash,
			content:  content,
			modeBits: spec.Mode,
		}

		info, statErr := os.Lstat(dest)
		if statErr != nil {
			if !os.IsNotExist(statErr) {
				return a.fail(jsonOut, fmt.Sprintf("inspect %s: %v", dest, statErr))
			}
			if dryRun {
				fp.Status = "would_create"
			} else {
				fp.Status = "created"
			}
		} else {
			if !info.Mode().IsRegular() {
				return a.fail(jsonOut, fmt.Sprintf("%s exists and is not a regular file (symlink or directory); remove or move it before init", dest))
			}
			existing, readErr := os.ReadFile(dest)
			if readErr != nil {
				return a.fail(jsonOut, fmt.Sprintf("read existing file %s: %v", dest, readErr))
			}
			fp.existingHash = sha256Hex(existing)
			if fp.existingHash == embeddedHash {
				fp.Status = "unchanged"
			} else {
				fp.Status = "conflict"
				fp.Reason = "local file differs from embedded scaffold; kept local file"
				conflicts = append(conflicts, spec.Path)
			}
		}
		plans = append(plans, fp)
	}

	// Plan main/ state and enforce origin/cleanliness checks before mutating anything.
	mainDir := filepath.Join(targetAbs, "main")
	mainRes := mainStatus{Path: mainDir}
	mainExists := false
	if info, statErr := os.Lstat(mainDir); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return a.fail(jsonOut, fmt.Sprintf("%s must not be a symlink", mainDir))
		}
		if _, gitErr := os.Stat(filepath.Join(mainDir, ".git")); gitErr != nil {
			return a.fail(jsonOut, fmt.Sprintf("%s already exists and is not a git clone", mainDir))
		}
		mainExists = true
		mainRes.Exists = true

		originRes, err := a.runGit(mainDir, "remote", "get-url", "origin")
		if err != nil {
			return a.fail(jsonOut, fmt.Sprintf("cannot inspect origin remote in %s: %s", mainDir, strings.TrimSpace(originRes.Stderr)))
		}
		actualOrigin := strings.TrimSpace(originRes.Stdout)
		if normalizeRepoURL(actualOrigin, mainDir) != normalizeRepoURL(repoURL, callerWD) {
			return a.fail(jsonOut, fmt.Sprintf(
				"existing main/ remote origin (%q) does not match requested repo (%q); choose a different project directory",
				actualOrigin, repoURL,
			))
		}

		porcelain, err := a.runGit(mainDir, "status", "--porcelain")
		if err != nil {
			return a.fail(jsonOut, fmt.Sprintf("cannot inspect %s status: %s", mainDir, strings.TrimSpace(porcelain.Stderr)))
		}
		if strings.TrimSpace(porcelain.Stdout) != "" {
			return a.fail(jsonOut, fmt.Sprintf("%s has uncommitted changes; agents must never edit main/", mainDir))
		}
		mainRes.Clean = true
		mainRes.Action = "fetch_and_detach"
	} else if !os.IsNotExist(statErr) {
		return a.fail(jsonOut, fmt.Sprintf("inspect %s: %v", mainDir, statErr))
	} else {
		mainRes.Action = "clone_and_detach"
	}

	// Plan wiki/ state.
	wikiDir := filepath.Join(targetAbs, "wiki")
	wikiURL := computeWikiURL(repoURL)
	wikiRes := wikiResult{Path: wikiDir, URL: wikiURL}
	wikiExists := false
	if noWiki {
		wikiRes.Status = "skipped_by_flag"
		wikiRes.Note = "--no-wiki set"
	} else if info, statErr := os.Lstat(wikiDir); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return a.fail(jsonOut, fmt.Sprintf("%s must not be a symlink", wikiDir))
		}
		if _, gitErr := os.Stat(filepath.Join(wikiDir, ".git")); gitErr != nil {
			return a.fail(jsonOut, fmt.Sprintf("%s exists and is not a git clone", wikiDir))
		}
		wikiExists = true
		wikiRes.Status = "exists"
		wikiRes.Note = "wiki/ already exists; skipping clone"
	} else if !os.IsNotExist(statErr) {
		return a.fail(jsonOut, fmt.Sprintf("inspect %s: %v", wikiDir, statErr))
	} else if dryRun {
		wikiRes.Status = "planned_if_available"
		wikiRes.Note = "would probe wiki remote and clone if available"
	}

	manifestPath := filepath.Join(targetAbs, filepath.FromSlash(manifestRelPath))

	if dryRun {
		mainRes.OK = true
		res := initResult{
			OK:                    true,
			DryRun:                true,
			ProjectDir:            targetAbs,
			RepoURL:               repoURL,
			Main:                  mainRes,
			Wiki:                  wikiRes,
			Files:                 plans,
			Conflicts:             conflicts,
			ManifestPath:          manifestPath,
			HerdrTemplatesTouched: false,
		}
		if jsonOut {
			return a.writeJSON(res)
		}
		a.printInitHuman(res)
		return 0
	}

	// Clone or fetch main/ BEFORE writing scaffold files so a failed clone
	// never leaves partial scaffold files or worktrees/ behind.
	var createdDirs []string
	if !mainExists {
		for cur := targetAbs; ; {
			if _, err := os.Lstat(cur); err == nil {
				break
			}
			createdDirs = append(createdDirs, cur)
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}

	if mainExists {
		if out, err := a.runGit(mainDir, "fetch", "--prune", "origin"); err != nil {
			return a.fail(jsonOut, fmt.Sprintf("git fetch in %s failed: %s", mainDir, strings.TrimSpace(out.Stderr)))
		}
	} else {
		if err := os.MkdirAll(targetAbs, 0o755); err != nil {
			return a.fail(jsonOut, fmt.Sprintf("create project directory %s: %v", targetAbs, err))
		}
		if out, err := a.runGit(targetAbs, "clone", repoURL, mainDir); err != nil {
			for _, d := range createdDirs {
				_ = os.Remove(d)
			}
			return a.fail(jsonOut, fmt.Sprintf("git clone %s failed: %s", repoURL, strings.TrimSpace(out.Stderr)))
		}
	}

	defaultRef := "HEAD"
	if sym, err := a.runGit(mainDir, "symbolic-ref", "-q", "refs/remotes/origin/HEAD"); err == nil {
		if trimmed := strings.TrimSpace(sym.Stdout); trimmed != "" {
			defaultRef = trimmed
		}
	}
	if out, err := a.runGit(mainDir, "checkout", "--detach", defaultRef); err != nil {
		return a.fail(jsonOut, fmt.Sprintf("git checkout --detach %s failed: %s", defaultRef, strings.TrimSpace(out.Stderr)))
	}

	mainChecked := a.checkMainClean(targetAbs)
	mainChecked.Action = mainRes.Action
	if !mainChecked.OK {
		return a.fail(jsonOut, mainChecked.Error)
	}

	// Apply workspace scaffold files safely only after main/ is ready.
	if err := os.MkdirAll(filepath.Join(targetAbs, "worktrees"), 0o755); err != nil {
		return a.fail(jsonOut, fmt.Sprintf("create worktrees directory: %v", err))
	}

	for _, fp := range plans {
		if fp.Status != "created" {
			continue
		}
		dest := filepath.Join(targetAbs, filepath.FromSlash(fp.Path))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return a.fail(jsonOut, fmt.Sprintf("create parent directory for %s: %v", dest, err))
		}
		if err := writeFileExclusive(dest, fp.content, fp.modeBits); err != nil {
			return a.fail(jsonOut, fmt.Sprintf("write %s: %v", dest, err))
		}
	}

	// Optional wiki clone.
	if !noWiki && !wikiExists {
		if _, err := a.runGit(targetAbs, "ls-remote", wikiURL, "HEAD"); err == nil {
			if out, cloneErr := a.runGit(targetAbs, "clone", wikiURL, wikiDir); cloneErr != nil {
				return a.fail(jsonOut, fmt.Sprintf("git clone wiki %s failed: %s", wikiURL, strings.TrimSpace(out.Stderr)))
			}
			wikiRes.Status = "cloned"
		} else {
			wikiRes.Status = "skipped_unavailable"
			wikiRes.Note = fmt.Sprintf("wiki repo not found or not initialized (%s); skipped", wikiURL)
		}
	}

	// Write/update provenance manifest while preserving prior managed hashes on local conflicts.
	// If only a legacy .agent-template/manifest.json exists, read it non-destructively (never write/remove it).
	priorPath, priorIsLegacy := resolveManifestReadPath(targetAbs)
	var prior *Manifest
	if !priorIsLegacy || ensureWorkspaceSubpathSafe(targetAbs, legacyManifestRelPath, false) == nil {
		prior, _ = loadManifest(priorPath)
	}
	m := &Manifest{
		SchemaVersion:   manifestSchema,
		ScaffoldVersion: ScaffoldVersion(),
		InstalledAt:     formatTimestamp(a.Now()),
		RepoURL:         repoURL,
		Files:           make(map[string]ManifestEntry, len(plans)),
	}
	for _, fp := range plans {
		switch fp.Status {
		case "created", "unchanged":
			m.Files[fp.Path] = ManifestEntry{
				SHA256: fp.SHA256,
				Mode:   fp.Mode,
				Status: "managed",
			}
		case "conflict":
			if prior != nil {
				if prev, ok := prior.Files[fp.Path]; ok {
					m.Files[fp.Path] = prev
					continue
				}
			}
			m.Files[fp.Path] = ManifestEntry{
				SHA256: fp.existingHash,
				Mode:   fp.Mode,
				Status: "user_owned",
			}
		}
	}
	if err := writeManifest(manifestPath, m); err != nil {
		return a.fail(jsonOut, err.Error())
	}

	res := initResult{
		OK:                    true,
		DryRun:                false,
		ProjectDir:            targetAbs,
		RepoURL:               repoURL,
		Main:                  mainChecked,
		Wiki:                  wikiRes,
		Files:                 plans,
		Conflicts:             conflicts,
		ManifestPath:          manifestPath,
		HerdrTemplatesTouched: false,
	}
	if jsonOut {
		return a.writeJSON(res)
	}
	a.printInitHuman(res)
	return 0
}

// ensureWorkspaceSubpathSafe verifies that every existing path component from root
// down to relPath is confined within root (no symlinks on intermediate directories
// or final entry, and directories/files match the expected kind).
func ensureWorkspaceSubpathSafe(root, relPath string, expectDir bool) error {
	return ensureWorkspaceSubpathSafeFor(root, relPath, expectDir, "init")
}

func ensureWorkspaceSubpathSafeFor(root, relPath string, expectDir bool, action string) error {
	parts := strings.Split(filepath.ToSlash(relPath), "/")
	cur := root
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("inspect %s: %w", cur, err)
		}
		isLast := i == len(parts)-1
		if !isLast || expectDir {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return fmt.Errorf("%s must be a real directory inside the workspace (not a symlink or file); remove or move it before %s", cur, action)
			}
			continue
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s exists and is not a regular file (symlink or directory); remove or move it before %s", cur, action)
		}
	}
	return nil
}

func writeFileExclusive(path string, data []byte, mode fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		_ = os.Remove(path)
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Chmod(path, mode)
}

func (a *App) printInitHuman(res initResult) {
	if res.DryRun {
		fmt.Fprintf(a.Stdout, "DRY RUN: planned project initialization in %s\n", res.ProjectDir)
	} else {
		fmt.Fprintf(a.Stdout, "Initialized project workspace in %s\n", res.ProjectDir)
	}
	fmt.Fprintf(a.Stdout, "  Workspace root (run supervisor here): %s\n", res.ProjectDir)
	if res.DryRun {
		fmt.Fprintf(a.Stdout, "  Canonical clone (read-only):          %s (%s)\n", res.Main.Path, res.Main.Action)
	} else {
		fmt.Fprintf(a.Stdout, "  Canonical clone (detached, read-only): %s @ %s\n", res.Main.Path, res.Main.Commit)
	}
	fmt.Fprintf(a.Stdout, "  Wiki:                                 %s", res.Wiki.Status)
	if res.Wiki.Note != "" {
		fmt.Fprintf(a.Stdout, " (%s)", res.Wiki.Note)
	}
	fmt.Fprintln(a.Stdout)

	var created, unchanged, conflict int
	for _, f := range res.Files {
		switch f.Status {
		case "created", "would_create":
			created++
		case "unchanged":
			unchanged++
		case "conflict":
			conflict++
		}
	}
	fmt.Fprintf(a.Stdout, "  Scaffold files: %d %s, %d unchanged, %d conflict(s) kept local\n",
		created, ternary(res.DryRun, "would create", "created"), unchanged, conflict)
	for _, f := range res.Files {
		if f.Status == "conflict" {
			fmt.Fprintf(a.Stdout, "    CONFLICT (kept local): %s\n", f.Path)
		}
	}
	if !res.DryRun {
		fmt.Fprintf(a.Stdout, "  Manifest: %s\n", res.ManifestPath)
	}
	fmt.Fprintln(a.Stdout, "")
	fmt.Fprintln(a.Stdout, "Next steps:")
	fmt.Fprintln(a.Stdout, "  1. Herdr templates were NOT modified. To install/check them explicitly, run:")
	fmt.Fprintln(a.Stdout, "     gantry hc install")
	fmt.Fprintln(a.Stdout, "     (Installing templates does not activate a role; launch via hc run ... supervisor.)")
	fmt.Fprintf(a.Stdout, "  2. Launch supervisor from the workspace root (not main/):\n")
	fmt.Fprintf(a.Stdout, "     gantry supervisor launch --dir %q \"<goal>\"\n", res.ProjectDir)
}

func ternary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}
