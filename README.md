# agent-template

Reusable scaffold for a worktree-isolated agent pipeline using:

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

```bash
# 1. Install hc role templates (edit command/model in hc/templates/*.md first)
make hc-install

# 2. Initialize a project directory with main/, worktrees/, and wiki/
./scripts/project-init.sh git@github.com:<owner>/<repo>.git ../my-project

# 3. Create an issue and worktree
gh -R <owner>/<repo> issue create --title "feat: example"
./scripts/wt-new.sh feat 123 example

# 4. Launch an implementer in that worktree
hc run --bg --name impl-123 --cwd worktrees/feat-123-example implementer \
  "Implement #123. Run tests and open a PR with 'Closes #123'."

# 5. Wait for completion without polling
hc wait --children any

# 6. Review in a separate read-only agent
hc run --bg --name rev-123 --cwd worktrees/feat-123-example reviewer \
  "Review the PR for #123. Read-only."

# 7. After merge, clean up worktree + terminals
./scripts/wt-clean.sh feat-123-example impl-123 rev-123
```

## Context budgets and PR review

Agents load the shared rules in `AGENTS.md` and the instructions for their role
from `hc/templates/*.md`. Put rationale, examples, and long procedures here or in
on-demand topic docs, not in these prompts. Avoid repeating shared rules in each
template; preserve essential safeguards where the shared file may not be available
(such as the separate wiki clone).

Contributors and reviewers of PRs touching these files should:

1. Run `wc -w AGENTS.md hc/templates/*.md` from the scaffold root. Aim for
   **at most 160 words in `AGENTS.md`** and **110 words per template**, including
   frontmatter. Word counts are a simple stand-in for token counts.
2. Check the diff for repeated rules, avoidable prose, and examples or procedures
   that belong in on-demand docs. Don't remove safeguards just to hit a number.
3. Explain any prompt growth or budget exception in the PR, and link to any
   guidance moved out of the prompts.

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
The supervisor should retire the terminal when context grows large (for example,
when the harness compacts repeatedly) or work shifts to a new issue. Start fresh
with a short handoff and links to the issue, PR, and relevant logs. After merge,
the supervisor cleans up the worktree and the terminals it started by passing
their names to `wt-clean.sh` as shown above.
