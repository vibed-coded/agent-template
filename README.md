# gantry

A remote software factory pattern for worktree-isolated agents.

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
├── docs/COVERAGE.md            # coverage contract
├── .gitignore
├── AGENTS.md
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

## Install

With Go (see [go.mod](go.mod) for the required version):

```sh
go install github.com/vibed-coded/gantry/cmd/gantry@latest
# Or replace latest with a release tag, e.g. @v1.0.0.
# Add GOBIN (or GOPATH/bin if GOBIN is unset) to PATH.
```

Alternatively, download `gantry_<os>_<arch>` and `SHA256SUMS` from the
[GitHub Release](https://github.com/vibed-coded/gantry/releases) for your tag.
Binaries are available for Linux and macOS (`darwin`) on `amd64` and `arm64`.
For example, from the directory containing the downloaded files:

```sh
# On Linux amd64:
grep '  gantry_linux_amd64$' SHA256SUMS | sha256sum -c -
# On macOS arm64, use instead:
# grep '  gantry_darwin_arm64$' SHA256SUMS | shasum -a 256 -c -
mkdir -p ~/.local/bin
install -m 0755 gantry_linux_amd64 ~/.local/bin/gantry # ensure ~/.local/bin is on PATH
```

Select the file for your platform and check that its checksum reports `OK`.
Release builds report their tag in `gantry version`. A non-release build uses
the Go module version when available; otherwise it reports `0.1.0-dev`, with
an abbreviated Git revision and optional `-dirty` suffix when available.

## Quick start

On the host that will run the agents, install Git, Herdr (`hc`), and GitHub CLI
(`gh`), and authenticate for the target repo. Herdr supports most coding agent
harnesses (e.g., `pi`, `claude`, `codex`, `opencode`, `aider`, or custom
wrappers). Make sure the harness you configure is on Herdr’s `PATH`.

```bash
# 1. Install gantry using one of the methods above.

# 2. Install Herdr role templates explicitly (copies embedded templates as
#    regular files; installing does not activate a role). Pass --command for a
#    default harness and repeatable --role-command to mix harnesses per role.
gantry hc install --command <agent-command>
# Example mixing harnesses:
# gantry hc install --command claude --role-command 'implementer=codex --no-daemon'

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
re-run `gantry hc install --command <cmd> [--role-command <role=cmd>] --force`
or edit `command:` in the installed role templates. Harness caveats:

- If wrapping `PATH` in `command:`, use `exec` (e.g., `PATH="...:$PATH" exec <agent-command>`).
- If using `codex`, include `--no-daemon` so commands execute inside `hc`.
- Optional read-only flags for the `reviewer` role depend on your harness; pass
  them via `--role-command 'reviewer=<cmd>'`.

`gantry hc install` copies regular files to
`${XDG_CONFIG_HOME:-~/.config}/herdr-core/templates/` and refuses to overwrite
local changes or symlinks without `--force`. `--config-dir` changes the copy
destination, not Herdr’s discovery settings.

## Worktree lifecycle

`gantry wt new` and `gantry wt clean` run natively in Go: they do not invoke
Bash, Python, or workspace scripts. Worktree operations use Git; terminal
operations use `hc`, and `--stale` uses `gh` for PR status. Use
`gantry wt --help` for current usage: the top-level help and embedded manual
describe the native commands and their safety checks.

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

The bundled [workspace scripts](scripts/) remain in the Gantry source
repository for existing workspaces, but `gantry init` no longer installs them.
`gantry check-main-clean` and `gantry check-baseline` replace the verification
scripts; `gantry doctor` requires only Git, `hc`, and `gh`, not Bash or Python.
Existing workspace files are not removed or overwritten. New workspaces do not
include the source repository's Go-specific Makefile; use `gantry status`,
`gantry wt list`, and `gantry hc install` instead of the old workspace make
targets.

New workspaces use `.gantry/manifest.json`. If it is absent, `gantry doctor`
can read `.agent-template/manifest.json`. Re-running `gantry init` preserves
local scaffold edits and their prior managed hashes, writes the current
manifest, and leaves the legacy directory untouched.

## Contributing

Follow [AGENTS.md](AGENTS.md) and the [coverage contract](docs/COVERAGE.md).
These conventions apply specifically to the gantry source repository (they are
not copied into initialized target workspaces):

- **Checks:** `make build`, `make test`, `make test-integration`, `make vet`,
  `make fmt-check`, `make coverage`, and `make check-baseline` run local
  checks. `make test` and `make coverage` run untagged fast checks;
  workspace-creating scaffold tests carry `//go:build integration`, use the
  `TestIntegration` name prefix, and run via `make test-integration` (and in a
  separate PR CI step). `make vet` checks both untagged and `integration`-tagged
  code.
- Native Git/workspace integration tests run locally in the integration step.
  Script compatibility tests no longer run because scripts are not installed in
  new workspaces. The scripts remain in this repository for existing workspaces.
- **Go coverage:** `make coverage` recreates `coverage/`, runs
  `go test -count=1 -race -coverprofile=coverage/coverage.out ./...` and
  `go tool cover -func=coverage/coverage.out`, and fails when total statement
  coverage is below `COVERAGE_MIN` (default `80`; override explicitly with e.g.
  `make coverage COVERAGE_MIN=85`; CI uses the repository default).
- **Build artifacts:** `bin/` and `coverage/` are worktree-local build and
  coverage directories ignored in this repository's root `.gitignore`. The
  workspace scaffold uses [`scaffold/AGENTS.md`](scaffold/AGENTS.md) and
  [`scaffold/.gitignore`](scaffold/.gitignore), which contain only generic
  workspace-pattern defaults.
- **Baseline manifest:** [docs/BASELINE.md](docs/BASELINE.md) lists files
  protected from deletion or renaming. Changes require an explicit issue
  requirement and PR explanation; verify with `make check-baseline`.
- **Script hygiene:** Do not embed Python in shell scripts or multiline shell
  in Python files; invoke standalone scripts directly in their own language.
- **Regex comments:** For new code, add a concise comment on every regular
  expression describing its goal.
- **Prompt budgets:** Aim for no more than 160 words in `AGENTS.md` and 110
  words per role template (including frontmatter); explain exceptions in the
  PR rather than dropping safeguards to meet the budget.

### External-tool tests

Normal PR CI uses deterministic fakes and local Git; it needs neither credentials
nor external services. `make test-integration` remains a separate PR step and
includes scaffold and native-check cases. Both `make test` and `make coverage` use
`-race` with the standard Go race settings. To compare revisions locally, use the
same machine, Go version, caches and load, unset `GORACE`, and record the output
and wall time of `/usr/bin/time -p make test` and `/usr/bin/time -p make coverage`
on each revision; measurements are not portable performance guarantees.

To exercise Gantry cleanup against a real Herdr Core on Linux, install an
approved `hc` and `sleep`, then run:

```sh
GANTRY_TEST_REAL_HC=1 go test -count=1 -race -tags=realhc -run '^TestRealHC' -v ./internal/cli
```

The test creates a unique session and temporary HOME, XDG paths and config,
launches non-agent sleep processes with `hc run --label`, checks list/get
responses and Gantry's scoped cleanup, then stops only that isolated core. It
does not exercise `hc label`, `gantry status`, or `gantry doctor`. It skips without the opt-in or
prerequisites. It does not install templates or use an LLM. This test is not in
PR CI because `hc` is not provisioned there.

Real GitHub PR lookup is not covered by CI. To check it manually, explicitly
obtain authorization for a disposable test repository and use a least-privilege,
read-only token with pull-request read access. In a temporary local clone of
that repository, create or arrange known open and closed PRs with distinct head
branches using the repository's authorized process. With that clone as `main/`
in a disposable Gantry workspace, and only isolated Herdr terminals owned by a
supervisor in that session, run `gantry wt clean --stale <worktree-name>` for
those branches. Check that closed/merged PRs appear, open PRs do not, and fork
heads are ignored; the command is read-only. Do not use production repositories
or credentials. This manual plan is not an executed integration test.

For future providers (see #46), add fast contract and failure tests around the
small command seam, including arguments, malformed output and ownership safety;
add opt-in isolated real-tool tests only for selected interoperability contracts.
Do not assume the current seam defines the future provider architecture.
