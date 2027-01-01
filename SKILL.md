---
name: gantry
description: Self-contained operational manual for gantry workspace, worktree, and Herdr agent orchestration.
---

# gantry manual

`gantry` initializes and operates isolated project workspaces for multi-agent software development with Git worktrees and Herdr (`hc`).

Use `gantry --skill` to print this manual from the running binary. The `--skill` flag is **root-only** and takes no arguments; for subcommand-specific flags and usage, run `gantry <command> --help` (for example, `gantry wt --help` or `gantry init --help`).

`gantry --skill` requires no project workspace and no `git`, `hc`, or `gh` on `PATH`. Its output ends with a version stamp matching `gantry version`.

## Directory layout and invariants

A `gantry` workspace root is distinct from any regular Git clone or bare repository:

```text
<project-dir>/
├── main/                   # Canonical clone (detached HEAD, read-only)
├── worktrees/              # Isolated agent worktrees (<type>-<issue>-<slug>/)
├── wiki/                   # Optional <repo>.wiki.git clone (if available)
├── docs/                   # Workspace scaffold docs (e.g. COVERAGE.md)
├── .gantry/manifest.json   # Provenance manifest with SHA-256 checksums
└── AGENTS.md               # Workspace guardrails
```

Key invariants:

- **Workspace root vs `main/` vs `worktrees/`**: Run `supervisor` and workspace-level commands from `<project-dir>/`, not inside `main/`.
- **`main/` is read-only and detached**: Agents must never edit files, switch branches, or commit inside `main/`.
- **One writer per worktree**: Each active implementer operates in its own `worktrees/<type>-<issue>-<slug>/` on branch `<type>/<issue>-<slug>`. Reviewers are strictly read-only.
- **Wiki isolation**: Wiki updates happen only in `wiki/` (`<repo>.wiki.git`), never inside `main/` or `worktrees/`.
- **No nesting inside Git repos**: `gantry init` refuses targets inside an existing working tree, `.git` directory, or bare repository.
- **No symlinks on scaffold paths**: `gantry init` checks workspace subpaths and rejects symlinks or unexpected file types before mutating disk.

## Core commands

### Initialize a workspace

```sh
gantry init <repo-url> [dir] [--no-wiki] [--dry-run] [--json]
```

- Creates `<dir>/main/` (detached HEAD), `<dir>/worktrees/`, optional `<dir>/wiki/`, scaffold files, and `<dir>/.gantry/manifest.json`.
- Never overwrites existing local files (conflicts are kept local and recorded).
- Never modifies Herdr templates (`~/.config/herdr-core/templates/`).
- Use `--dry-run` to preview planned actions without modifying disk.

### Update workspace scaffold files

```sh
gantry update [--dir <project-dir>] [--dry-run] [--json]
```

- Requires an existing schema v1 `.gantry/manifest.json`; fails closed if absent, invalid, unsupported, or referencing unsafe paths/symlinks.
- Fast-forwards unmodified `managed` files and backfills missing `managed` files; keeps local edits (preserving prior baseline checksums) and skips `user_owned` files.
- Never touches `main/`, `worktrees/`, `wiki/`, removed managed files, or Herdr templates.

### Install Herdr role templates (explicit)

```sh
gantry hc install [--config-dir <path>] [--command <cmd>] [--role-command <role=cmd>] [--force] [--dry-run] [--json]
```

- Explicitly installs embedded Herdr role templates (`implementer`, `reviewer`, `supervisor`, `wiki`) as regular files into `${XDG_CONFIG_HOME:-~/.config}/herdr-core/templates/`.
- Gantry is agent-harness agnostic: pass `--command <cmd>` for a default harness (e.g. `pi`, `claude`, `codex`, `opencode`, `aider`) and repeatable `--role-command <role=cmd>` to mix harnesses across roles.
- Harness caveats: when wrapping `PATH` in `command:`, use `exec` (e.g. `PATH="...:$PATH" exec <agent-command>`); when using `codex`, include `--no-daemon` so commands execute inside `hc`; pass any harness-specific read-only flags for `reviewer` via `--role-command`.
- Refuses to overwrite locally modified files or symlinks unless `--force` is passed.
- Installing templates does not activate a role; launch explicitly via `gantry supervisor launch` or `hc run`.
- `--config-dir` writes elsewhere for inspection/testing, but does not configure Herdr to discover that path.

### Launch a supervisor

```sh
gantry supervisor launch [--dir <project-dir>] [--name <name>] [--json] <goal>
```

- Verifies `main/` is clean and detached, and that Herdr reports the `supervisor` template in `hc templates --json`.
- Starts the supervisor in the workspace root (`--cwd <project-dir>`) with `--bg --outlive-parent`.
- `--name` defaults to `supervisor` and must be 1–32 characters (`a-z`, `0-9`, `-`, or `_`).
- Requires one non-empty `<goal>` argument.

### Manage worktrees

```sh
gantry wt new [--dir <project-dir>] [--json] <type> <issue-num> <slug> [base-ref]
gantry wt list [--dir <project-dir>] [--json]
gantry wt clean [--dir <project-dir>] [--terminals-only | --stale] [--json] <worktree-name> [hc-terminal ...]
```

- `wt new`: Uses Git to create `worktrees/<type>-<issue-num>-<slug>/` on branch `<type>/<issue-num>-<slug>` after verifying `main/` is clean and detached. Fetches `origin`; the optional base defaults to `origin/HEAD`, with `origin/main` as fallback.
- `wt list`: Lists active Git worktrees registered under `<project-dir>/main/`.
- `wt clean`: Uses Git and `hc` to inspect or retire owned terminals and remove clean worktrees; `--stale` uses `gh` for PR status. No Bash, Python, or workspace scripts are required. `--terminals-only` and `--stale` are mutually exclusive; `--stale` does not accept explicit terminal names.

### Verification, preflight, and status

```sh
gantry check-main-clean [project-dir]
gantry check-baseline
gantry doctor [--dir <project-dir>] [--config-dir <path>] [--json]
gantry status [--dir <project-dir>] [--json]
gantry version
gantry help [command]
```

- `check-main-clean`: Returns 1 for a missing clone or dirty `main/`, 2 for an attached branch, and 0 only for a clean, detached clone.
- `check-baseline`: Run in a source repository. Detects deletion or renaming of backtick-quoted paths from `docs/BASELINE.md` in both `BASE_REF` (default `origin/main`) and the working tree. `ALLOW_BASELINE_CHANGES=1` downgrades detected changes to a warning for authorized PRs.
- `doctor`: Checks `git`, `hc`, and `gh` availability, Herdr templates, configured agent command(s) in installed templates, `hc templates` responsiveness, and (inside a workspace root) `main/` cleanliness and `.gantry/manifest.json` drift.
- `status`: Shows `main/` health, active worktrees, and live `hc` terminals.
- `version` (also `--version`): Prints CLI and Go runtime version.

## Output flags (`--json`, `--dry-run`)

- **`--json`**: Supported on `init`, `update`, `hc install`, `supervisor launch`, `wt new`, `wt list`, `wt clean`, `doctor`, and `status`. Emits structured JSON on stdout; failures return JSON `{"ok": false, "error": "..."}` with non-zero exit code.
- **`--dry-run`**: Supported on `init`, `update`, and `hc install`. Previews planned file operations (`would_create`, `would_update`, `would_overwrite`, `unchanged`, `conflict`, `skipped_user_owned`) without mutating disk.

## Safety rules

1. **Clean, detached `main/`**: Never edit, commit, or check out a branch in `main/`. If `main/` is dirty or attached, fix it before running `init`, `wt new`, `supervisor launch`, or `status`.
2. **One writer per worktree**: Never run two concurrent writers in the same worktree. Reviewer agents are strictly read-only.
3. **Fail-closed `wt clean`**: Never bypass dirty/safety checks. Prefer inspecting `--stale` or running `--terminals-only` when diagnosing leftover terminals.
4. **Explicit `hc install`**: `init` never touches Herdr templates. `hc install` refuses to clobber local template edits or symlinks without `--force`.
5. **No auto-retry on unconfirmed `supervisor launch`**: If `supervisor launch` fails or cannot confirm the initial goal was delivered, a terminal may already exist. Inspect `hc ls --all` and terminal readiness before sending or retrying.
6. **Human-approved merges**: Implementer agents open PRs linking the issue (`Closes #<issue>`) and never merge them.
7. **Canonical source**: This manual is embedded from `SKILL.md` in the `gantry` repository via `go:embed`. Automated tests verify the embedded copy matches `SKILL.md` and that core commands and the CLI version stamp are present.
