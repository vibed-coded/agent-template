package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

// App encapsulates I/O and environment dependencies for the CLI.
type App struct {
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
	Getwd  func() (string, error)
	Now    func() time.Time
}

// DefaultApp constructs an App bound to standard OS streams and environment.
func DefaultApp() *App {
	return &App{
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Getenv: os.Getenv,
		Getwd:  os.Getwd,
		Now:    func() time.Time { return time.Now().UTC() },
	}
}

// Run dispatches CLI subcommands and returns a process exit code.
func (a *App) Run(args []string) int {
	if len(args) == 0 {
		a.printUsage(a.Stderr)
		return 2
	}

	switch args[0] {
	case "-h", "--help", "help":
		a.printUsage(a.Stdout)
		return 0
	case "--version", "version":
		fmt.Fprintf(a.Stdout, "agent-template %s (%s)\n", ScaffoldVersion(), runtime.Version())
		return 0
	case "init":
		return a.runInit(args[1:])
	case "hc":
		return a.runHC(args[1:])
	case "supervisor":
		return a.runSupervisor(args[1:])
	case "wt":
		return a.runWT(args[1:])
	case "doctor":
		return a.runDoctor(args[1:])
	case "status":
		return a.runStatus(args[1:])
	default:
		fmt.Fprintf(a.Stderr, "ERROR: unknown command %q\n\n", args[0])
		a.printUsage(a.Stderr)
		return 2
	}
}

func (a *App) printUsage(w io.Writer) {
	fmt.Fprint(w, `Usage: agent-template <command> [args]

Commands:
  init <repo-url> [dir] [--no-wiki] [--dry-run] [--json]
      Initialize a distinct project workspace root with main/ (detached, read-only),
      worktrees/, optional wiki/, scaffold files, and .agent-template/manifest.json.
      Never overwrites existing files and never modifies Herdr templates.

  hc install [--config-dir <path>] [--force] [--dry-run] [--json]
      Explicitly install embedded Herdr role templates into
      ${XDG_CONFIG_HOME:-~/.config}/herdr-core/templates/ (refuses local overwrites
      unless --force is passed).

  supervisor launch [--dir <project-dir>] [--name <name>] [--json] <goal>
      Start the installed supervisor template in the workspace root with an initial goal.

  wt new [--dir <project-dir>] [--json] <type> <issue-num> <slug> [base-ref]
      Create a worktree via the workspace's scripts/wt-new.sh (requires git and bash).

  wt list [--dir <project-dir>] [--json]
      List active git worktrees from main/.

  wt clean [--dir <project-dir>] [--terminals-only | --stale] [--json] <worktree-name> [hc-terminal ...]
      Inspect or retire owned terminals and remove clean worktrees via scripts/wt-clean.sh
      (requires bash; label discovery/--stale also require python3 and scripts/wt-terminals.py).

  doctor [--dir <project-dir>] [--json]
      Check git/hc/gh/bash/python3 availability, Herdr templates, main/ cleanliness,
      and manifest drift when inside a workspace root.

  status [--dir <project-dir>] [--json]
      Show main/ health, active worktrees, and live hc terminals.

  version
      Print CLI and Go runtime version.
`)
}

// ScaffoldVersion returns a deterministic version identifier derived from Go build info.
func ScaffoldVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "0.1.0-dev"
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	var rev string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
			if len(rev) > 7 {
				rev = rev[:7]
			}
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "0.1.0-dev"
	}
	if dirty {
		return "0.1.0-dev+" + rev + "-dirty"
	}
	return "0.1.0-dev+" + rev
}

func (a *App) writeJSON(v any) int {
	enc := json.NewEncoder(a.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(a.Stderr, "ERROR: encoding json output: %v\n", err)
		return 1
	}
	return 0
}

type errorEnvelope struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

func (a *App) fail(jsonOut bool, msg string) int {
	if jsonOut {
		_ = a.writeJSON(errorEnvelope{OK: false, Error: msg})
		return 1
	}
	fmt.Fprintf(a.Stderr, "ERROR: %s\n", msg)
	return 1
}

// flagDef describes a single CLI flag for interspersed parsing.
type flagDef struct {
	name       string
	takesValue bool
}

// parseArgs parses flags interspersed with positional arguments so users can write
// flags either before or after positional arguments (e.g. `init <url> <dir> --dry-run`).
func parseArgs(args []string, defs []flagDef) (map[string]string, []string, error) {
	byName := make(map[string]flagDef, len(defs))
	for _, d := range defs {
		byName[d.name] = d
	}

	flags := make(map[string]string)
	var positionals []string
	stopFlags := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if stopFlags {
			positionals = append(positionals, arg)
			continue
		}
		if arg == "--" {
			stopFlags = true
			continue
		}
		if arg == "-h" || arg == "--help" {
			flags["help"] = "true"
			continue
		}
		if !strings.HasPrefix(arg, "--") || arg == "--" {
			if strings.HasPrefix(arg, "-") && len(arg) > 1 {
				return nil, nil, fmt.Errorf("unknown flag %q", arg)
			}
			positionals = append(positionals, arg)
			continue
		}

		trimmed := strings.TrimPrefix(arg, "--")
		name, val, hasEq := strings.Cut(trimmed, "=")
		def, ok := byName[name]
		if !ok {
			return nil, nil, fmt.Errorf("unknown flag --%s", name)
		}
		if !def.takesValue {
			if hasEq {
				switch val {
				case "true", "1":
					flags[name] = "true"
				case "false", "0":
					flags[name] = "false"
				default:
					return nil, nil, fmt.Errorf("invalid boolean value %q for --%s", val, name)
				}
			} else {
				flags[name] = "true"
			}
			continue
		}
		if hasEq {
			flags[name] = val
			continue
		}
		if i+1 >= len(args) {
			return nil, nil, fmt.Errorf("flag --%s requires a value", name)
		}
		i++
		flags[name] = args[i]
	}

	return flags, positionals, nil
}

func boolFlag(flags map[string]string, name string) bool {
	return flags[name] == "true"
}

func (a *App) resolveDir(dirFlag string) (string, error) {
	dir := dirFlag
	if dir == "" || !filepath.IsAbs(dir) {
		wd, err := a.Getwd()
		if err != nil {
			return "", fmt.Errorf("resolve current working directory: %w", err)
		}
		if dir == "" {
			dir = wd
		} else {
			dir = filepath.Join(wd, dir)
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve directory %q: %w", dir, err)
	}
	return abs, nil
}

func (a *App) resolveHerdrTemplatesDir(configDirFlag string) (string, bool, error) {
	if configDirFlag != "" {
		abs, err := filepath.Abs(configDirFlag)
		if err != nil {
			return "", false, fmt.Errorf("resolve --config-dir %q: %w", configDirFlag, err)
		}
		return abs, true, nil
	}
	if xdg := strings.TrimSpace(a.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		abs, err := filepath.Abs(filepath.Join(xdg, "herdr-core", "templates"))
		if err != nil {
			return "", false, fmt.Errorf("resolve XDG_CONFIG_HOME: %w", err)
		}
		return abs, true, nil
	}
	home := strings.TrimSpace(a.Getenv("HOME"))
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", false, errors.New("cannot determine HOME or XDG_CONFIG_HOME; pass --config-dir explicitly")
		}
	}
	return filepath.Join(home, ".config", "herdr-core", "templates"), false, nil
}
