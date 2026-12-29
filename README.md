# gantry

A software factory remote protocol for worktree-isolated agents.

`gantry` runs coding agents on a server or workstation and lets a human
attach, watch, and steer them through Herdr (`hc`). A **supervisor** agent
coordinates GitHub issues; each **implementer** works in its own git worktree
on its own branch; **reviewers** are read-only. GitHub Issues and PRs are the
durable record. Merges require human approval; implementers never merge.

## Where to go next

- **Agents:** `gantry --skill` — the self-contained, version-matched agent
  manual printed by the binary. It is root-only, takes no arguments, and
  needs no workspace, `git`, `hc`, or `gh`. For per-command flags use
  `gantry <command> --help`.
- **Humans:** the [gantry wiki](https://github.com/vibed-coded/gantry/wiki)
  for deeper reference.

## Workspace model

`gantry init` creates a workspace root that is distinct from any single git
clone. Run the supervisor and workspace commands from the root, never inside
`main/`:

```text
<project>/
├── main/                       # canonical clone, clean and detached
├── worktrees/
│   └── feat-123-example/       # added on demand, not by init
├── wiki/                       # optional separate <repo>.wiki.git clone
├── scripts/                    # compatibility and verification scripts
├── docs/COVERAGE.md            # coverage contract
├── .gitignore
├── AGENTS.md
├── Makefile
└── .gantry/manifest.json       # scaffold provenance
```

Invariants:

- **`main/` is read-only and detached.** Agents never edit, commit, or check
  out a branch in `main/`; worktrees are added from it.
- **One writer per worktree.** Branch `<type>/<issue>-<slug>` lives in
  `worktrees/<type>-<issue>-<slug>/`. Reviewers are strictly read-only.
- **Wiki isolation.** Wiki edits happen only in `wiki/`, never in `main/` or
  a code worktree.
- **GitHub is the durable schedule.** Issue/PR state, dependencies, and file
  ownership are tracked on GitHub, not only in live terminals.

The gantry source repository is separate from this workspace layout. Its
[baseline manifest](docs/BASELINE.md) lists files protected from deletion or
renaming; [role templates](hc/templates/) are installed separately, not copied
into the workspace.

## Quick start

On the host that will run the agents, install Git, Herdr (`hc`), and GitHub CLI
(`gh`), and authenticate for the target repo. The bundled templates run `pi`;
make sure it and its runtime are on Herdr’s `PATH`. To build from source, use
Go (see [go.mod](go.mod) for the version).

```bash
# From the gantry source checkout, install into your Go bin directory.
go install ./cmd/gantry
# Ensure GOBIN (or GOPATH/bin when GOBIN is unset) is on PATH.

# 2. Install Herdr role templates explicitly (copies embedded templates as
#    regular files; installing does not activate a role)
gantry hc install

# 3. Initialize a workspace: main/, worktrees/, optional wiki/, scaffold
#    files, and .gantry/manifest.json. Never overwrites existing files and
#    never touches Herdr templates. Add --dry-run to preview, --no-wiki to skip.
gantry init 'git@github.com:<owner>/<repo>.git' ../my-project

# 4. Preflight, then launch the supervisor from the workspace root
gantry doctor --dir ../my-project
gantry status --dir ../my-project
gantry supervisor launch --dir ../my-project "Plan and coordinate <project goal>. Create GitHub issues before implementing."

# 5. Attach, watch, or steer (Ctrl+\ detaches without stopping the agent)
hc attach supervisor
hc read supervisor --lines 80
hc send supervisor "Report progress and blockers."
```

`gantry supervisor launch` verifies that `main/` is clean and detached and
that Herdr sees the `supervisor` template, then starts it in the workspace
root with `--bg --outlive-parent`. If delivery of the initial goal cannot be
confirmed, inspect the reported terminal (`hc ls --all`) before retrying or
sending the goal again — a terminal may already exist.

From a connected Herdr client, use the remote address shown by `hc ls`
(e.g. `hc attach machine/t7`) in place of the local name. To switch harnesses,
edit `command:` in the installed role templates. `gantry hc install` copies
regular files to `${XDG_CONFIG_HOME:-~/.config}/herdr-core/templates/` and
refuses to overwrite local changes or symlinks without `--force`.
`--config-dir` changes the copy destination, not Herdr’s discovery settings.

## Worktree lifecycle

`gantry wt new` and `gantry wt clean` run natively in Go: they do not invoke
Bash, Python, or workspace scripts. Worktree operations use Git; terminal
operations use `hc`, and `--stale` uses `gh` for PR status. Use
`gantry wt --help` for current usage: the top-level help and embedded manual
at this revision still describe the old script-backed implementation.

Run from the workspace root or pass `--dir <project-dir>`:

```sh
gantry wt new feat 123 example
gantry wt list
gantry wt clean --stale feat-123-example
# Only after confirming the PR is merged and the worktree is clean:
gantry wt clean feat-123-example
```

- `wt new <type> <issue-num> <slug> [base-ref]` checks that `main/` is clean
  and detached, fetches `origin`, then uses the existing issue branch or
  creates it from the supplied base (default: `origin/HEAD`, with
  `origin/main` as fallback).
- `wt clean --stale` only lists candidates; it does not stop terminals or
  remove worktrees. `--terminals-only` retires terminals but keeps the
  worktree, for example when a PR closed unmerged. The flags are mutually
  exclusive. Normal cleanup refuses dirty worktrees and does not verify merge
  status for you.
- Automatic discovery runs from the owning supervisor’s terminal: it matches
  the worktree cwd, parent, and `owner`, `issue`, and `role` labels. Appending
  explicit terminal names to normal or `--terminals-only` cleanup bypasses
  discovery; only name terminals you own and have verified are safe to stop.

## Compatibility

The bundled [workspace scripts](scripts/) remain available for existing
workflows (including the bundled supervisor template). `scripts/project-init.sh`,
`scripts/wt-new.sh`, and `scripts/wt-clean.sh` still require Bash; cleanup
with label discovery or `--stale` also requires Python 3. In the source checkout,
`make hc-install` remains a symlink-based alternative to the CLI template install.

New workspaces use `.gantry/manifest.json`. If it is absent, `gantry doctor`
can read `.agent-template/manifest.json`. Re-running `gantry init` preserves
local scaffold edits and their prior managed hashes, writes the current
manifest, and leaves the legacy directory untouched.

## Contributing

Follow [AGENTS.md](AGENTS.md) and the [coverage contract](docs/COVERAGE.md).
For prompt changes, aim for no more than 160 words in `AGENTS.md` and 110
words per role template (including frontmatter); explain exceptions in the PR
rather than dropping safeguards to meet the budget.
