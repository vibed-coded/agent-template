package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	scaffold "github.com/vibed-coded/gantry"
)

type doctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // "ok", "warn", "fail", "info"
	Detail string `json:"detail"`
	Hint   string `json:"hint,omitempty"`
}

type doctorResult struct {
	OK          bool          `json:"ok"`
	ProjectDir  string        `json:"project_dir,omitempty"`
	IsWorkspace bool          `json:"is_workspace"`
	Checks      []doctorCheck `json:"checks"`
}

func (a *App) runDoctor(args []string) int {
	flags, pos, err := parseArgs(args, []flagDef{
		{name: "dir", takesValue: true},
		{name: "config-dir", takesValue: true},
		{name: "json", takesValue: false},
	})
	jsonOut := boolFlag(flags, "json")
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if boolFlag(flags, "help") {
		fmt.Fprint(a.Stdout, `Usage: gantry doctor [--dir <project-dir>] [--config-dir <path>] [--json]

Verify preflight tool availability (git, hc, gh), Herdr role templates,
and—when run inside a project workspace root—main/ cleanliness and manifest drift.
`)
		return 0
	}
	if len(pos) > 0 {
		return a.fail(jsonOut, "doctor takes no positional arguments")
	}

	projectDir, err := a.resolveDir(flags["dir"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}

	var checks []doctorCheck
	failed := false
	add := func(c doctorCheck) {
		if c.Status == "fail" {
			failed = true
		}
		checks = append(checks, c)
	}

	// 1. Required CLI dependencies.
	checkTool := func(name, requiredLevel, purpose, hint string) bool {
		p, err := a.lookPath(name)
		if err != nil {
			add(doctorCheck{
				Name:   "tool:" + name,
				Status: requiredLevel,
				Detail: fmt.Sprintf("%s not found on PATH (%s)", name, purpose),
				Hint:   hint,
			})
			return false
		}
		add(doctorCheck{
			Name:   "tool:" + name,
			Status: "ok",
			Detail: fmt.Sprintf("%s (%s)", p, purpose),
		})
		return true
	}

	hasGit := checkTool("git", "fail", "required for init, worktrees, and main/ verification", "Install Git and ensure it is on PATH.")
	hasHC := checkTool("hc", "fail", "required for Herdr terminals, status, and wt clean", "Install herdr-core (hc) and ensure it is on PATH.")
	checkTool("gh", "fail", "required for GitHub issues/PRs and wt clean --stale", "Install GitHub CLI (gh) and authenticate with `gh auth login`.")

	// 2. Herdr templates presence and configured agent command validation.
	tplDir, _, tplErr := a.resolveHerdrTemplatesDir(flags["config-dir"])
	if tplErr != nil {
		add(doctorCheck{
			Name:   "herdr:templates",
			Status: "warn",
			Detail: tplErr.Error(),
		})
	} else {
		var missing []string
		var broken []string
		var symlinks []string
		var installed []string
		for _, spec := range scaffold.HerdrTemplates {
			name := path.Base(spec.Path)
			full := filepath.Join(tplDir, name)
			info, err := os.Lstat(full)
			if err != nil {
				missing = append(missing, name)
				continue
			}
			if info.Mode()&os.ModeSymlink != 0 {
				targetInfo, statErr := os.Stat(full)
				if statErr != nil || !targetInfo.Mode().IsRegular() {
					broken = append(broken, name)
					continue
				}
				symlinks = append(symlinks, name)
				installed = append(installed, name)
				continue
			}
			if !info.Mode().IsRegular() {
				broken = append(broken, name)
				continue
			}
			installed = append(installed, name)
		}
		if len(broken) > 0 {
			var parts []string
			parts = append(parts, fmt.Sprintf("broken/dangling template(s): %s", strings.Join(broken, ", ")))
			if len(missing) > 0 {
				parts = append(parts, fmt.Sprintf("missing: %s", strings.Join(missing, ", ")))
			}
			add(doctorCheck{
				Name:   "herdr:templates",
				Status: "fail",
				Detail: fmt.Sprintf("invalid template(s) in %s (%s)", tplDir, strings.Join(parts, "; ")),
				Hint:   "Run `gantry hc install --force` to replace broken symlinks with embedded templates.",
			})
		} else if len(missing) > 0 {
			add(doctorCheck{
				Name:   "herdr:templates",
				Status: "warn",
				Detail: fmt.Sprintf("missing template(s) in %s: %s", tplDir, strings.Join(missing, ", ")),
				Hint:   "Run `gantry hc install --command <cmd>` explicitly (note: installing templates does not activate a role).",
			})
		} else if len(symlinks) > 0 {
			add(doctorCheck{
				Name:   "herdr:templates",
				Status: "ok",
				Detail: fmt.Sprintf("all %d templates present in %s (%d symlinked)", len(scaffold.HerdrTemplates), tplDir, len(symlinks)),
			})
		} else {
			add(doctorCheck{
				Name:   "herdr:templates",
				Status: "ok",
				Detail: fmt.Sprintf("all %d templates installed in %s", len(scaffold.HerdrTemplates), tplDir),
			})
		}
		if len(installed) > 0 {
			add(a.checkTemplateCommands(tplDir, installed))
		}
	}

	// 3. Read-only Herdr CLI responsiveness check (never launches terminals/agents).
	if hasHC {
		if out, err := a.runCmd(projectDir, "hc", "templates"); err != nil {
			detail := strings.TrimSpace(out.Stderr)
			if detail == "" {
				detail = err.Error()
			}
			add(doctorCheck{
				Name:   "herdr:cli",
				Status: "warn",
				Detail: fmt.Sprintf("`hc templates` returned non-zero: %s", detail),
				Hint:   "Ensure Herdr is configured and `PATH` includes your harness (e.g., `hc server restart --fresh`).",
			})
		} else {
			add(doctorCheck{
				Name:   "herdr:cli",
				Status: "ok",
				Detail: "`hc templates` succeeded",
			})
		}
	}

	// 4. Workspace checks if projectDir looks like an initialized workspace root.
	isWorkspace := looksLikeWorkspace(projectDir)
	if isWorkspace {
		if hasGit {
			mc := a.checkMainClean(projectDir)
			if mc.OK {
				add(doctorCheck{
					Name:   "workspace:main",
					Status: "ok",
					Detail: fmt.Sprintf("%s is clean and detached at %s", mc.Path, mc.Commit),
				})
			} else {
				add(doctorCheck{
					Name:   "workspace:main",
					Status: "fail",
					Detail: mc.Error,
				})
			}
		}

		drift := inspectManifestDrift(projectDir)
		switch {
		case !drift.Exists:
			add(doctorCheck{
				Name:   "workspace:manifest",
				Status: "info",
				Detail: "no .gantry/manifest.json found (pre-existing workspace; no migration required)",
			})
		case drift.Error != "":
			add(doctorCheck{
				Name:   "workspace:manifest",
				Status: "fail",
				Detail: drift.Error,
			})
		case len(drift.Modified) > 0 || len(drift.Missing) > 0:
			var parts []string
			if len(drift.Modified) > 0 {
				parts = append(parts, "modified: "+strings.Join(drift.Modified, ", "))
			}
			if len(drift.Missing) > 0 {
				parts = append(parts, "missing: "+strings.Join(drift.Missing, ", "))
			}
			detail := "managed scaffold drift detected (" + strings.Join(parts, "; ") + ")"
			if drift.Legacy {
				detail = fmt.Sprintf("managed scaffold drift detected against legacy %s (%s)", drift.Path, strings.Join(parts, "; "))
			}
			add(doctorCheck{
				Name:   "workspace:manifest",
				Status: "warn",
				Detail: detail,
				Hint:   "Re-run `gantry init` to backfill missing files without overwriting local edits.",
			})
		default:
			detail := fmt.Sprintf("all managed scaffold files match %s", drift.Path)
			if drift.Legacy {
				detail = fmt.Sprintf("all managed scaffold files match legacy %s (read-only; next init writes .gantry/manifest.json)", drift.Path)
			}
			add(doctorCheck{
				Name:   "workspace:manifest",
				Status: "ok",
				Detail: detail,
			})
		}
	} else {
		add(doctorCheck{
			Name:   "workspace",
			Status: "info",
			Detail: fmt.Sprintf("%s is not an initialized project workspace root (no main/, .gantry/manifest.json, or legacy .agent-template/manifest.json)", projectDir),
			Hint:   "Run from a workspace root or pass --dir <project-dir> to check main/ and manifest drift.",
		})
	}

	res := doctorResult{
		OK:          !failed,
		ProjectDir:  projectDir,
		IsWorkspace: isWorkspace,
		Checks:      checks,
	}
	if jsonOut {
		_ = a.writeJSON(res)
		if failed {
			return 1
		}
		return 0
	}

	for _, c := range checks {
		fmt.Fprintf(a.Stdout, "[%-4s] %-20s %s\n", strings.ToUpper(c.Status), c.Name, c.Detail)
		if c.Hint != "" {
			fmt.Fprintf(a.Stdout, "       hint: %s\n", c.Hint)
		}
	}
	if failed {
		return 1
	}
	return 0
}

func (a *App) checkTemplateCommands(tplDir string, installed []string) doctorCheck {
	status := "ok"
	escalate := func(level string) {
		if level == "fail" || (level == "warn" && status == "ok") {
			status = level
		}
	}

	var details []string
	var hints []string
	addHint := func(h string) {
		for _, existing := range hints {
			if existing == h {
				return
			}
		}
		hints = append(hints, h)
	}

	for _, name := range installed {
		role := strings.TrimSuffix(name, ".md")
		full := filepath.Join(tplDir, name)
		data, err := os.ReadFile(full)
		if err != nil {
			escalate("fail")
			details = append(details, fmt.Sprintf("%s: unreadable (%v)", role, err))
			continue
		}
		cmd, found, err := parseTemplateCommand(data)
		if err != nil {
			escalate("warn")
			details = append(details, fmt.Sprintf("%s: invalid frontmatter (%v)", role, err))
			addHint("Fix frontmatter or re-run `gantry hc install --command <cmd> --force`.")
			continue
		}
		if !found || cmd == "" {
			escalate("warn")
			details = append(details, fmt.Sprintf("%s: missing command", role))
			addHint("Configure `command:` with `gantry hc install --command <cmd> --force` or edit the template.")
			continue
		}
		if cmd == placeholderTemplateCommand {
			escalate("warn")
			details = append(details, fmt.Sprintf("%s: unconfigured (%s)", role, placeholderTemplateCommand))
			addHint("Run `gantry hc install --command <cmd> [--role-command <role=cmd>] --force` or edit `command:` in the installed templates.")
			continue
		}
		pc, err := parseCommandLine(cmd)
		if err != nil {
			escalate("fail")
			details = append(details, fmt.Sprintf("%s: invalid command %q (%v)", role, cmd, err))
			addHint("Fix the `command:` value in the template frontmatter.")
			continue
		}
		if pc.Executable == "" {
			escalate("warn")
			details = append(details, fmt.Sprintf("%s: empty executable in %q", role, cmd))
			continue
		}

		var resolved string
		if strings.ContainsRune(pc.Executable, '/') {
			resolved, err = isExecutablePath(pc.Executable)
			if err != nil {
				escalate("fail")
				details = append(details, fmt.Sprintf("%s: %s", role, err.Error()))
				addHint("Install the configured agent harness or update `command:` in the template.")
				continue
			}
		} else if pc.HasPATH {
			resolved, err = lookPathIn(pc.Executable, expandInlinePATH(pc.InlinePATH, a.Getenv("PATH")))
			if err != nil {
				escalate("warn")
				details = append(details, fmt.Sprintf("%s: %s not found using inline PATH", role, pc.Executable))
				addHint("Verify the inline `PATH=` in `command:` points to your agent harness.")
				continue
			}
		} else {
			resolved, err = a.lookPath(pc.Executable)
			if err != nil {
				escalate("fail")
				details = append(details, fmt.Sprintf("%s: %s not found on PATH", role, pc.Executable))
				addHint("Install the configured agent harness on PATH or update `command:` with `gantry hc install --command <cmd> --force`.")
				continue
			}
		}

		if filepath.Base(pc.Executable) == "codex" && !hasArg(pc.Args, "--no-daemon") {
			escalate("warn")
			details = append(details, fmt.Sprintf("%s: %s (%s; missing --no-daemon)", role, pc.Executable, resolved))
			addHint("For codex, include `--no-daemon` so commands execute inside hc.")
			continue
		}
		details = append(details, fmt.Sprintf("%s: %s (%s)", role, pc.Executable, resolved))
	}

	return doctorCheck{
		Name:   "herdr:commands",
		Status: status,
		Detail: strings.Join(details, "; "),
		Hint:   strings.Join(hints, " "),
	}
}

func looksLikeWorkspace(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "main")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(manifestRelPath))); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(legacyManifestRelPath))); err == nil {
		return true
	}
	return false
}
