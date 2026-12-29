# gantry

A software factory remote protocol for worktree-isolated agents.

Built on:

- **`hc` (herdr-core)** — persistent, watchable, steerable agent terminals (`pi`, `claude`, `codex`, etc.)
- **`git worktree`** — strict isolation off a read-only `main/` clone
- **`gh`** — GitHub Issues, PRs, checks, and Wiki as durable state

## Directory layout

```text
<project>/
├── main/                       # canonical clone (detached HEAD, fetch-only, never edited)
├── worktrees/
│   └── feat-123-slug/          # 1 issue = 1 worktree = 1 branch = 1 writer agent
├── wiki/                       # separate clone of <repo>.wiki.git
├── scripts/                    # init, worktree lifecycle, main/ clean check
├── hc/templates/               # role templates -> ~/.config/herdr-core/templates/
├── docs/BASELINE.md            # protected acceptance documents manifest
├── AGENTS.md                   # shared guardrails for all agents
└── Makefile                    # shortcuts
```

## Architecture

```mermaid
flowchart TD
    H[Human] --> S[Supervisor<br/>project root]
    S -->|gh issue create| GH[(GitHub<br/>Issues / PRs / Wiki)]
    M[main/<br/>detached, read-only] -->|git worktree add| WT[worktrees/type-id-slug/]
    S -->|hc run --bg| I[Implementer<br/>cwd = worktree]
    I -->|tests + gh pr create| GH
    S -->|hc run --bg| R[Reviewer<br/>read-only]
    R -->|gh pr review| GH
    GH -->|approved| Gate{Human / Lead merges}
    Gate -->|gh pr merge| Clean[wt-clean + hc kill/rm]
    Gate -->|hc run --bg| WK[Wiki agent<br/>edits wiki/, pushes]
    WK --> GH
```

## Quick start

Start project work through a Herdr **`supervisor`** terminal in your initialized
project root. Keeping `hc` templates as the entry point ensures switching
harnesses (`pi`, `claude`, `codex`) only changes `command:` in the template,
not your workflow commands.

> **Installing templates does not activate a role.** `make hc-install` only
> symlinks files into `~/.config/herdr-core/templates/`. Opening plain `pi` in
> a folder starts a normal coding session with no supervisor instructions—launch
> the role through `hc run ... supervisor`.

```bash
# 1. Install hc role templates (edit command/model in hc/templates/*.md first)
make hc-install

# 2. Preflight: verify templates and that Herdr's environment can start pi/node
hc templates
hc exec -- sh -c 'command -v node && command -v pi && pi --version'

# 3. Initialize a project directory with main/, worktrees/, and wiki/
./scripts/project-init.sh git@github.com:<owner>/<repo>.git ../my-project

# 4. Launch the supervisor from a Herdr tab in the initialized project root
cd ../my-project
hc run --bg --outlive-parent --name supervisor --cwd "$PWD" supervisor \
  "Plan and coordinate <project goal>. Create GitHub issues before implementing."

# 5. Watch or steer the supervisor (Ctrl+\ detaches without stopping it)
hc attach supervisor
# or non-interactively:
hc read supervisor --lines 80
hc send supervisor "Approve PR #123 for merge."
```

The experimental Go CLI can also launch the installed role from an initialized
workspace: `gantry supervisor launch --dir ../my-project "<project goal>"`.
It checks that `main/` is clean and detached and that Herdr sees the supervisor
template before starting it. If initial delivery cannot be confirmed, inspect
the reported terminal before retrying or sending the goal again.

The CLI's `hc install` copies embedded templates as regular files into Herdr's
configuration directory; unlike the repo-managed symlinks, they survive moving
the scaffold clone. Herdr discovers roles in its configuration directory, not
an arbitrary project's `.gantry/` directory (existing `.agent-template/`
manifests are still read non-destructively for legacy workspaces). `--config-dir` only chooses
where to copy files; it does not configure Herdr's template discovery. Project-
local templates would require a separate discovery/configuration design.

### Upgrading from agent-template

Build the renamed CLI with `go build ./cmd/gantry`. New workspaces use
`.gantry/manifest.json`; template-install state uses
`${XDG_STATE_HOME:-~/.local/state}/gantry/templates-manifest.json`. `gantry doctor`
continues to read `.agent-template/manifest.json` when the current manifest is
absent. Re-running `gantry init` preserves local edits and legacy managed hashes,
writes the current manifest, and leaves the legacy directory untouched.

After an operator completes the GitHub repository rename, update existing clones
(the old remote redirects during the transition):

```bash
git remote set-url origin https://github.com/vibed-coded/gantry.git
git remote -v
```

- **Why `--outlive-parent` (not `--no-parent`):** launched from a Herdr tab,
  `supervisor` and its child `impl-*` / `rev-*` terminals inherit the tab's
  `where` label and tree nesting while surviving if the launcher tab closes.
- **Detaching vs. exiting:** inside `hc attach supervisor`, press **`Ctrl+\`**
  to detach. Exiting the agent (`Ctrl+D` / `/exit`) stops the supervisor and
  ends its child terminals.

### Preflight troubleshooting (missing `node` / `pi` on Herdr `PATH`)

If `hc exec -- sh -c 'command -v node && command -v pi && pi --version'` exits
non-zero (common with `nvm`, `fnm`, or `volta`, where Node is only added in an
interactive `.bashrc`/`.zshrc`):

1. Add your Node/harness `bin` directory to your login shell profile
   (`~/.profile`, `~/.bash_profile`, or `~/.zprofile`), then refresh Herdr's
   core environment from a shell with the working `PATH`:
   ```bash
   hc server restart --fresh
   ```
   (Only run this when convenient—it refreshes the environment for new
   terminals without stopping existing ones.)
2. Or, if you set `PATH` inline in `hc/templates/*.md`, use **`exec`** so `sh`
   does not remain as the root process (`AGENT = sh` in `hc ls`):
   ```yaml
   command: PATH="$HOME/.nvm/versions/node/<version>/bin:$PATH" exec pi
   ```

### Triage raw notes without launching implementation

Use **triage only** when findings, retrospectives, or rough specs should become
tracked issues before any code is written. Inline notes can be included in the
initial supervisor launch:

```bash
cd ../my-project
hc run --bg --outlive-parent --name supervisor --cwd "$PWD" supervisor \
  "Triage only: turn these notes into issues and stop for my approval.
- SSO login redirects to a blank page after callback.
- CSV export timestamps should use the account timezone, or UTC if none is set.
- Does the mobile app support SSO?"
```

For an existing supervisor, send additional inline notes instead of launching a
second terminal:

```bash
hc send supervisor "Triage only: turn these notes into issues and stop for my approval. Notes: <notes>"
```

For a local file, either pass its absolute path directly or transfer it beside
the supervisor terminal with `hc put` and use the path that command prints:

```bash
# Same-machine file: pass its path in the request.
hc send supervisor "Triage only: read $PWD/intake-notes.md, create or update issues, then stop and report for approval."

# Transfer a file the supervisor cannot already read.
hc put supervisor ./intake-notes.md
hc send supervisor "Triage only: read <path printed by hc put>, create or update issues, then stop and report for approval."
```

For a remote supervisor, use its `machine/t7` address in place of `supervisor`
in both transfer commands.

Before creating anything, the supervisor inspects the target repository's open
issues using `gh issue list` with `--state open` and targeted `--search` queries. It adds new evidence to a matching open issue rather than creating a
duplicate. Direct questions are answered or listed for clarification separately
from actionable work. New or updated work issues have a reviewable outcome,
acceptance criteria, dependencies (or "none"), and likely file ownership;
project-scale intake also gets the tracking-issue plan described below.

The supervisor must **stop after creating or updating issues**. Its report lists
created issues, updated existing issues, and separated questions. It does not
create worktrees or launch implementers until the operator approves the issue
list; approval returns to the normal dependency and ownership scheduling flow.

The inline notes above could produce this triage report (issue numbers are illustrative):

| Input | Tracked result |
| --- | --- |
| Blank SSO callback | Updated existing **#398** with the callback evidence; no duplicate created. |
| CSV account timezone | Created **#417**: export timestamps in the account timezone, fall back to UTC, and test both cases. No dependencies; likely files: `server/export/`, `tests/export/`. |
| Mobile SSO question | Listed separately as a question for an answer or clarification; no work issue created. |

### Plan project-scale work before implementation

The supervisor coordinates work; it does not implement application code. A
small, well-scoped change can go directly into one issue. For a project-scale
request (for example, multiple independently reviewable user-facing outcomes),
the supervisor first records a plan in a GitHub tracking issue, before launching
any implementer. If the project is to remain a single issue, use the tracking
issue as the work issue and explain why one issue is the right boundary, rather
than silently treating the whole project as one task.

For multi-issue projects, break the plan into linked issues, each describing an
independently reviewable outcome with acceptance criteria, dependencies (or
"none"), and likely file ownership. Prefer vertical slices that deliver usable
behavior; include the tests and documentation needed for each outcome in that
issue instead of creating separate implementation, test, and docs tickets.
Record issue links and their relationships in the tracking issue so the plan is
visible before work starts.
A single-issue project plan still needs these details and its rationale.

#### Worked example: threads, replies, and browser UI

Suppose a project needs a message board. Its tracking issue links the following
planned issues (paths are illustrative ownership, not a prescribed layout):

| Issue and reviewable outcome | Acceptance criteria | Dependencies | Likely files |
| --- | --- | --- | --- |
| Threads API | Persist threads; create and list them via HTTP, retrieve a thread by ID, and expose a reusable lookup for replies. Verify success and missing-thread behavior with tests; document the API. | None | `server/threads/`, `tests/threads/`, `docs/threads-api.md` |
| Replies | Persist replies to an existing thread; create and list them via HTTP. Verify reply round trips and rejection of an unknown thread; document the API. | Threads API: uses its thread lookup to validate the parent. | `server/replies/`, `tests/replies/`, `docs/replies-api.md` |
| Browser UI | List and create threads, then view and add replies using the APIs. Test these flows, including error feedback, and document usage. | Threads API and Replies: consumes both endpoints. | `web/`, `tests/browser/`, `docs/browser-ui.md` |

Each API issue delivers a usable, tested capability rather than just a storage
or test layer; the browser issue delivers an end-to-end interface. The tracking
issue should link the actual issues and retain these criteria and dependencies,
not just the example names. These boundaries can change when the project's real
layout or requirements are known.

### Schedule issues by dependencies and file ownership

Treat both the dependency graph and declared write ownership as scheduling
constraints. Disjoint files do not remove a dependency, and satisfied
dependencies do not make overlapping writes safe. Ownership includes every
file an issue may create, edit, rename, or delete, including tests, docs,
migrations, and generated files. Assign a shared file to one issue or serialize
the issues that need it.

1. **Build the ready queue.** An open issue is **ready** when its dependencies
   are merged (or an integration basis is explicitly agreed as below) and its
   scope does not overlap a running issue. It is **blocked** while a dependency
   or ownership conflict remains, and **running** from implementer launch
   through review and merge. Check off its tracking issue entry only after its
   PR merges. When two ready issues overlap, select one and queue the other.
2. **Make GitHub the durable schedule.** Keep dependency, ownership, and
   ready/running/blocked status in the tracking issue or individual issue
   labels/comments. Use `gh issue edit` for tracking issue transitions and
   `gh issue comment` to record the worktree, terminal, PR, or blocker. Update
   the record at every transition; live `hc` terminals are not the only queue.
   If a writer discovers new files, stop before editing them, update ownership,
   and reschedule any affected work before continuing.
3. **Launch only ready issues.** Create one dedicated worktree and branch, then
   one implementer, per issue. Independent issues may run concurrently. Queue
   issues with unmet dependencies or any overlapping write scope instead of
   asking concurrent writers to avoid each other.
4. **Make integration bases explicit.** The default base is the updated
   `origin/main` after prerequisites merge. A dependent may start earlier only
   when the tracking and dependent issues record agreement on the source PR,
   exact base commit/ref, required merge order, and ownership handoff. Resolve
   overlapping writes separately; an agreed base does not permit concurrent
   writers. Pass the fetched ref to `wt-new.sh` as its optional `base-ref`;
   it uses an existing branch as-is, so verify that branch's base first. Agree
   on the dependent PR's base and update it after the prerequisite merges;
   rerun checks and review against the resulting diff. Never silently use
   another worktree's unmerged files.
5. **Review, merge, then clean up.** Send every completed PR to a separate
   read-only reviewer and address its findings. Checks and review do not replace
   the human merge gate: require human approval before the human/lead merges,
   following the configured policy. After merge, update GitHub, recompute the
   ready queue, and clean up that issue's worktree and terminals. Verify the PR
   is merged and the worktree is clean before removal; do not force removal or
   remove active, queued, or unmerged work. If a PR is closed unmerged, retire
   its terminals but preserve the worktree until the human decides its fate.

Use `hc wait --children any` (or `all` when draining completions) to react to
implementer and reviewer reports without polling. The supervisor owns cleanup
of its own children; see the lifecycle and inspection instructions below.

#### Explore new tools before adoption

Do not introduce unapproved tools, CLIs, services, or major dependencies as an
ad-hoc part of unrelated work. An implementer who sees a need should check for
an existing dedicated exploration issue, or open one (or ask the supervisor to
open it). Describe the problem, candidate, and trade-offs, including alternatives
and costs or risks. Opening an issue does not itself approve adoption. Continue
independent, in-scope work only if it does not depend on the decision.

When the current issue cannot proceed without the tool, stop dependent work,
comment on that issue with a link to the exploration issue as its blocker, and
report it to the supervisor. For example:

```bash
gh issue comment 123 --body 'Blocked on #456: tool exploration must be resolved before implementation can continue.'
hc send "$HC_SUPERVISOR_ID" 'Issue #123 is blocked on tool exploration #456.'
```

The supervisor records and tracks this dependency in GitHub, arranges the
exploration and required approval, and keeps dependent implementation blocked
until the decision is resolved and approved. If adoption is approved, make it an
explicit requirement of the appropriate issue; satisfy the usual prerequisite
merge or agreed-base and ownership rules before resuming. If rejected, replan
without it. Reviewers flag unapproved additions or additions without an explicit
issue requirement. These steps do not bypass intake, review, or merge gates.

#### Worked scheduling example: catalog, cart, and checkout

A tracking issue starts with this schedule; each scope is exclusive:

| Issue | Dependencies | Write ownership | Initial status |
| --- | --- | --- | --- |
| #301 Catalog API | None | `server/catalog/`, `tests/catalog/` | **ready** |
| #302 Cart API | None | `server/cart/`, `tests/cart/` | **ready** |
| #303 Checkout flow | #301 and #302 | `server/checkout/`, `tests/checkout/` | **blocked: dependencies** |

Launch the two independent workstreams concurrently:

```bash
./scripts/wt-new.sh feat 301 catalog-api
./scripts/wt-new.sh feat 302 cart-api
hc run --bg --name impl-301 --cwd "$PWD/worktrees/feat-301-catalog-api" \
  --label "owner=$HC_TERMINAL_ID" --label issue=301 --label role=implementer implementer \
  "Implement #301. Own only its declared files; test and open a PR with Closes #301."
hc run --bg --name impl-302 --cwd "$PWD/worktrees/feat-302-cart-api" \
  --label "owner=$HC_TERMINAL_ID" --label issue=302 --label role=implementer implementer \
  "Implement #302. Own only its declared files; test and open a PR with Closes #302."
```

Mark #301 and #302 **running** in GitHub. For example, record their launches
and #303's blocker on their issues (and keep the tracking issue in sync):

```bash
gh -R <owner>/<repo> issue comment 301 --body 'Running: worktree feat-301-catalog-api, terminal impl-301.'
gh -R <owner>/<repo> issue comment 302 --body 'Running: worktree feat-302-cart-api, terminal impl-302.'
gh -R <owner>/<repo> issue comment 303 --body 'Blocked: waiting for #301 and #302 to merge.'
```

Keep #303 queued: do not create its worktree yet, even though its files are
disjoint. Merging #301 alone does not unblock it. After both prerequisite PRs
merge, mark #303 **ready** and create its worktree from the updated default
base. If #301 and #302 both needed `server/routes.md`, they would also have an
ownership conflict; assign that file to one issue or run them sequentially
rather than launching both.

### Supervisor steps / manual fallback

Normally the supervisor runs these steps from its own Herdr terminal in the
project root. Manual operators need to be in that owning terminal too for
label discovery (`$HC_TERMINAL_ID` identifies the owner):

```bash
# Create an issue and isolated worktree
gh -R <owner>/<repo> issue create --title "feat: example"
./scripts/wt-new.sh feat 123 example

# Launch an implementer in that worktree
hc run --bg --name impl-123 --cwd "$PWD/worktrees/feat-123-example" \
  --label "owner=$HC_TERMINAL_ID" --label issue=123 --label role=implementer implementer \
  "Implement #123. Run tests and open a PR with 'Closes #123'."

hc ls --table
hc wait --children any

# Review in a separate read-only agent
hc run --bg --name rev-123 --cwd "$PWD/worktrees/feat-123-example" \
  --label "owner=$HC_TERMINAL_ID" --label issue=123 --label role=reviewer reviewer \
  "Review the PR for #123. Read-only."
hc wait --children any

# When the reviewer has reported and no further review turns are needed:
hc kill rev-123
hc rm rev-123

# Inspect without killing; after confirming merge and a clean worktree, retire the rest
./scripts/wt-clean.sh --stale feat-123-example
./scripts/wt-clean.sh feat-123-example

# Instead, if the PR closed unmerged, preserve the worktree:
./scripts/wt-clean.sh --terminals-only feat-123-example
```

## Context budgets and PR review

Agents load the shared rules in `AGENTS.md` and the instructions for their role
from `hc/templates/*.md`. Put rationale, examples, and long procedures here or in
on-demand topic docs, not in these prompts. Avoid repeating shared rules in each
template. The templates intentionally repeat a few critical role safeguards
(isolation, review-only access, reporting, tests, and PR linkage): a target
worktree or the separate wiki clone may not have the scaffold's `AGENTS.md`.
Keep these fallbacks concise rather than copying all shared rules.

Contributors and reviewers of PRs touching these files should:

1. Run `wc -w AGENTS.md hc/templates/*.md` from the scaffold root. Aim for
   **at most 160 words in `AGENTS.md`** and **110 words per template**, including
   frontmatter. Word counts are a simple stand-in for token counts.
2. Check the diff for repeated rules, avoidable prose, and examples or procedures
   that belong in on-demand docs. Don't remove safeguards just to hit a number.
3. Explain any prompt growth or budget exception in the PR, and link to any
   guidance moved out of the prompts.

To reproduce this scaffold's prompt and installer checks from its root (the
installer uses an isolated config directory, not `~/.config`):

```bash
(
  set -eu
  git diff --check origin/main
  for script in scripts/*.sh hc/install-templates.sh; do bash -n "$script"; done
  make help
  ./scripts/check-baseline.sh
  ./tests/check-baseline.sh
  python3 tests/test-wt-clean.py
  python3 - <<'PY'
from pathlib import Path

agents = Path('AGENTS.md')
templates = sorted(Path('hc/templates').glob('*.md'))
assert templates, 'no templates found'
for path in [agents, *templates]:
    text = path.read_text()
    limit = 160 if path == agents else 110
    assert len(text.split()) <= limit, f'{path}: review budget exceeded'
    if path != agents:
        parts = text.split('---\n', 2)
        assert len(parts) == 3 and not parts[0], f'{path}: missing frontmatter'
        metadata = dict(line.split(': ', 1) for line in parts[1].splitlines())
        assert metadata['name'] == path.stem and metadata['command'] and metadata['description']
        assert parts[2].strip(), f'{path}: empty prompt'
    print(f'{path}: {len(text.split())}/{limit} words')
PY
  tmpdir=$(mktemp -d "$PWD/.tmp-validation.XXXXXX")
  trap 'rm -rf "$tmpdir"' EXIT
  XDG_CONFIG_HOME="$tmpdir/config" ./hc/install-templates.sh
  for src in "$PWD"/hc/templates/*.md; do
    dest="$tmpdir/config/herdr-core/templates/${src##*/}"
    test -L "$dest"
    test "$(readlink "$dest")" = "$src"
  done
  echo 'Installer links verified'
)
```

The Python assertion flags budget exceptions for review; explain any necessary
exception in the PR rather than removing safeguards solely to pass it.

## Compact agent reports

- **Tests and lint:** Report pass/fail, counts when available, and the first
  actionable failure. Capture the full command output in a log file.
- **Coverage:** Report the changed-line percentage and covered/total lines when
  available; point to the full report file.
- **Reviews:** Report the verdict and key findings with `file:line` references.
  Where workspace rules permit, save lengthy notes in a supervisor-approved
  report file outside the reviewed worktree. Otherwise link to the full PR review.

Share paths that the recipient can access, not raw logs in tool output, prompts,
PR summaries, or `hc send`. Don't include secrets in shared artifacts. For example:

```sh
hc send "$HC_SUPERVISOR_ID" "Tests: 1 failed, 32 passed; retry limit regression. Log: /path/to/tests.log"
```

## Persistent terminal context

Reuse a persistent terminal for focused follow-ups on the same issue: it retains
useful context, but a growing history can increase token spend on later turns.
Retire it when context grows large or work shifts to a new issue, and start fresh
with links to the issue, PR, and logs. The supervisor owns its children's cleanup:
a reviewer can be killed and removed once its final report is collected and no
more turns are needed; keep an implementer available for review fixes, then
retire it after merge or closure without merge. `hc kill` then `hc rm` is the
sequence (a finished terminal only needs `hc rm`). Children normally end when
the supervisor ends unless launched with `--outlive-parent`.

Reviewers can be launched with `--rm` to remove their terminal on **process
exit**, not when an interactive agent merely reports done. This loses the saved
screen/history and makes follow-up turns impossible after exit; keep the default
if review evidence or further turns may be needed. Collect the report first.

`wt-clean.sh --stale <worktree>` is a **non-destructive**, per-worktree inventory
of the current supervisor's labeled children that are finished or whose same-repo
PR for the worktree branch is merged/closed (an open PR suppresses the latter
classification). It queries `hc` and `gh` and requires GitHub access; it does not
prove a live terminal is safe to stop. Inspect status with `hc ls --table` and
`hc get <address>`, verify the PR and worktree, then decide. It never kills.

Discovery and inspection require Python 3, `hc`, a local supervisor's
`HC_TERMINAL_ID`, and a worktree named `<type>-<issue>-<slug>`. Each candidate
must have the exact worktree launch cwd, that supervisor as parent, and matching
`owner`, `issue`, and `role=implementer` or `role=reviewer` labels. Ambiguous
metadata fails closed; other supervisors' or projects' terminals are not claimed.
If discovery fails, inspect the terminal metadata and resolve it first. For old
unlabeled terminals, `./scripts/wt-clean.sh <worktree> <terminal> ...` retains
the explicit-name interface without Python; supplying names is an operator
assertion that those terminals are owned and safe to stop. `--terminals-only`
also accepts explicit names. Never name another supervisor's or unowned terminal.
Neither mode verifies merge status: the supervisor must do so before worktree
removal. Dirty/untracked worktrees are not force-removed. Missing worktrees are
not globally pruned, to avoid touching unrelated worktree metadata.
