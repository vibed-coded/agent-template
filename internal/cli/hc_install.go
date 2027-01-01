package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	scaffold "github.com/vibed-coded/gantry"
)

type hcInstallResult struct {
	OK                bool              `json:"ok"`
	DryRun            bool              `json:"dry_run"`
	Force             bool              `json:"force"`
	ConfigDir         string            `json:"config_dir"`
	Commands          map[string]string `json:"commands,omitempty"`
	Files             []filePlan        `json:"files"`
	Conflicts         []string          `json:"conflicts,omitempty"`
	StateManifestPath string            `json:"state_manifest_path,omitempty"`
	Error             string            `json:"error,omitempty"`
}

func (a *App) runHC(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(a.Stdout, `Usage: gantry hc install [--config-dir <path>] [--command <cmd>] [--role-command <role=cmd>] [--force] [--dry-run] [--json]

Explicitly install embedded Herdr role templates (implementer, reviewer, supervisor, wiki)
as regular files into ${XDG_CONFIG_HOME:-~/.config}/herdr-core/templates/.
Use --command to set the default agent command for all roles and repeatable
--role-command <role=cmd> to override individual roles (e.g. pi, claude, codex --no-daemon).
Herdr discovers templates in its configuration directory; --config-dir copies
elsewhere but does not configure Herdr to discover that directory.
Refuses to overwrite locally modified files or symlinks unless --force is passed.
`)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] != "install" {
		return a.fail(false, fmt.Sprintf("unknown hc subcommand %q (expected: install)", args[0]))
	}
	return a.runHCInstall(args[1:])
}

func (a *App) runHCInstall(args []string) int {
	flags, multiFlags, pos, err := parseArgsMulti(args, []flagDef{
		{name: "config-dir", takesValue: true},
		{name: "command", takesValue: true},
		{name: "role-command", takesValue: true, repeatable: true},
		{name: "force", takesValue: false},
		{name: "dry-run", takesValue: false},
		{name: "json", takesValue: false},
	})
	jsonOut := boolFlag(flags, "json")
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}
	if boolFlag(flags, "help") {
		return a.runHC([]string{"--help"})
	}
	if len(pos) > 0 {
		return a.fail(jsonOut, "hc install takes no positional arguments")
	}

	var defaultCmd string
	hasDefaultCmd := false
	if rawCmd, ok := flags["command"]; ok {
		validated, err := validateTemplateCommand(rawCmd)
		if err != nil {
			return a.fail(jsonOut, fmt.Sprintf("invalid --command: %v", err))
		}
		defaultCmd = validated
		hasDefaultCmd = true
	}
	roleCmds, err := parseRoleCommandFlags(multiFlags["role-command"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}

	force := boolFlag(flags, "force")
	dryRun := boolFlag(flags, "dry-run")

	destDir, isolated, err := a.resolveHerdrTemplatesDir(flags["config-dir"])
	if err != nil {
		return a.fail(jsonOut, err.Error())
	}

	var resolvedCmds map[string]string
	if hasDefaultCmd || len(roleCmds) > 0 {
		resolvedCmds = make(map[string]string, len(scaffold.HerdrTemplates))
	}
	hasPlaceholder := false

	plans := make([]filePlan, 0, len(scaffold.HerdrTemplates))
	var conflicts []string
	for _, spec := range scaffold.HerdrTemplates {
		content, err := fs.ReadFile(scaffold.Assets, spec.SourcePath())
		if err != nil {
			return a.fail(jsonOut, fmt.Sprintf("read embedded template %s: %v", spec.Path, err))
		}
		name := path.Base(spec.Path)
		role := strings.TrimSuffix(name, ".md")
		if cmd, ok := roleCmds[role]; ok {
			content, err = renderTemplateCommand(content, cmd)
			if err != nil {
				return a.fail(jsonOut, fmt.Sprintf("render template %s: %v", spec.Path, err))
			}
			resolvedCmds[role] = cmd
		} else if hasDefaultCmd {
			content, err = renderTemplateCommand(content, defaultCmd)
			if err != nil {
				return a.fail(jsonOut, fmt.Sprintf("render template %s: %v", spec.Path, err))
			}
			resolvedCmds[role] = defaultCmd
		} else {
			if cmd, found, parseErr := parseTemplateCommand(content); parseErr == nil && found && cmd == placeholderTemplateCommand {
				hasPlaceholder = true
			}
			if resolvedCmds != nil {
				if cmd, found, parseErr := parseTemplateCommand(content); parseErr == nil && found {
					resolvedCmds[role] = cmd
				}
			}
		}

		dest := filepath.Join(destDir, name)
		embeddedHash := sha256Hex(content)
		fp := filePlan{
			Path:     name,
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
			fp.Status = ternary(dryRun, "would_create", "created")
		} else if info.Mode()&os.ModeSymlink != 0 {
			if force {
				fp.Status = ternary(dryRun, "would_overwrite", "overwritten")
				fp.Reason = "replaced existing symlink"
			} else {
				fp.Status = "conflict"
				fp.Reason = "existing symlink; pass --force to replace with embedded file"
				conflicts = append(conflicts, name)
			}
		} else if !info.Mode().IsRegular() {
			return a.fail(jsonOut, fmt.Sprintf("%s exists and is not a regular file", dest))
		} else {
			existing, readErr := os.ReadFile(dest)
			if readErr != nil {
				return a.fail(jsonOut, fmt.Sprintf("read existing template %s: %v", dest, readErr))
			}
			if sha256Hex(existing) == embeddedHash {
				fp.Status = "unchanged"
			} else if force {
				fp.Status = ternary(dryRun, "would_overwrite", "overwritten")
				fp.Reason = "overwrote locally modified template (--force)"
			} else {
				fp.Status = "conflict"
				fp.Reason = "local template differs from embedded default; pass --force to overwrite"
				conflicts = append(conflicts, name)
			}
		}
		plans = append(plans, fp)
	}

	res := hcInstallResult{
		OK:        len(conflicts) == 0,
		DryRun:    dryRun,
		Force:     force,
		ConfigDir: destDir,
		Commands:  resolvedCmds,
		Files:     plans,
		Conflicts: conflicts,
	}

	if len(conflicts) > 0 {
		res.Error = fmt.Sprintf("%d template(s) have local modifications or symlinks; no files were overwritten (pass --force to overwrite)", len(conflicts))
		if jsonOut {
			_ = a.writeJSON(res)
			return 1
		}
		for _, fp := range plans {
			if fp.Status == "conflict" {
				fmt.Fprintf(a.Stderr, "CONFLICT: %s (%s)\n", filepath.Join(destDir, fp.Path), fp.Reason)
			}
		}
		fmt.Fprintf(a.Stderr, "ERROR: %s\n", res.Error)
		return 1
	}

	if dryRun {
		if jsonOut {
			return a.writeJSON(res)
		}
		fmt.Fprintf(a.Stdout, "DRY RUN: planned Herdr template install in %s\n", destDir)
		for _, fp := range plans {
			fmt.Fprintf(a.Stdout, "  %-16s %s\n", fp.Status, filepath.Join(destDir, fp.Path))
		}
		return 0
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return a.fail(jsonOut, fmt.Sprintf("create %s: %v", destDir, err))
	}
	for _, fp := range plans {
		dest := filepath.Join(destDir, fp.Path)
		switch fp.Status {
		case "created":
			if err := writeFileExclusive(dest, fp.content, fp.modeBits); err != nil {
				return a.fail(jsonOut, fmt.Sprintf("write %s: %v", dest, err))
			}
		case "overwritten":
			// Remove symlink first so we never write through a symlink target.
			if info, err := os.Lstat(dest); err == nil && info.Mode()&os.ModeSymlink != 0 {
				if err := os.Remove(dest); err != nil {
					return a.fail(jsonOut, fmt.Sprintf("remove symlink %s: %v", dest, err))
				}
			}
			if err := os.WriteFile(dest, fp.content, fp.modeBits); err != nil {
				return a.fail(jsonOut, fmt.Sprintf("overwrite %s: %v", dest, err))
			}
		}
	}

	if statePath := a.templateStateManifestPath(isolated); statePath != "" {
		m := &Manifest{
			SchemaVersion:   manifestSchema,
			ScaffoldVersion: ScaffoldVersion(),
			InstalledAt:     formatTimestamp(a.Now()),
			Files:           make(map[string]ManifestEntry, len(plans)),
		}
		for _, fp := range plans {
			m.Files[fp.Path] = ManifestEntry{
				SHA256: fp.SHA256,
				Mode:   fp.Mode,
				Status: "managed",
			}
		}
		if err := writeManifest(statePath, m); err == nil {
			res.StateManifestPath = statePath
		}
	}

	if jsonOut {
		return a.writeJSON(res)
	}
	for _, fp := range plans {
		fmt.Fprintf(a.Stdout, "%-12s %s\n", fp.Status, filepath.Join(destDir, fp.Path))
	}
	fmt.Fprintln(a.Stdout, "")
	fmt.Fprintln(a.Stdout, "Installed templates. Verify with: hc templates")
	fmt.Fprintln(a.Stdout, "Note: Installing templates does not activate a role (starting an agent outside a template is not a supervisor).")
	fmt.Fprintln(a.Stdout, "      Launch from an initialized project root with:")
	fmt.Fprintln(a.Stdout, "      hc run --bg --outlive-parent --name supervisor --cwd \"$PWD\" supervisor \"<goal>\"")
	if hasPlaceholder {
		fmt.Fprintf(a.Stdout, "      Action required: one or more templates still use '%s'.\n", placeholderTemplateCommand)
		fmt.Fprintf(a.Stdout, "      Re-run with --command <cmd> [--role-command <role=cmd>] --force, or edit 'command:' in %s/*.md.\n", destDir)
	} else {
		fmt.Fprintf(a.Stdout, "      To change harnesses later, re-run with --command <cmd> [--role-command <role=cmd>] --force or edit %s/*.md.\n", destDir)
	}
	fmt.Fprintln(a.Stdout, "      Examples of Herdr-supported harnesses: pi, claude, codex, opencode, aider.")
	fmt.Fprintln(a.Stdout, "      If wrapping PATH in 'command:', use 'exec' (e.g. PATH=\"...\" exec <agent-command>).")
	fmt.Fprintln(a.Stdout, "      If using codex, include --no-daemon so commands execute inside hc.")
	return 0
}
