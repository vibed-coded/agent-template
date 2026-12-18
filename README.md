# agent-template

Reusable scaffold for a worktree-isolated agent pipeline using:

- **`hc` (herdr-core)** — local persistent, watchable, steerable agent terminals (`pi`, `claude`, `codex`, etc.)
- **`git worktree`** — strict isolation off a read-only `main/` clone
- **`gh`** — GitHub Issues, PRs, checks, and Wiki as durable state
- **`ax` (google/ax)** — optional Kubernetes / Agent Substrate backend for sandboxed, credential-isolated, cluster-scale execution

## Directory layout

```text
<project>/
├── main/                       # canonical clone (detached HEAD, fetch-only, never edited)
├── worktrees/
│   └── feat-123-slug/          # 1 issue = 1 worktree = 1 branch = 1 writer agent
├── wiki/                       # separate clone of <repo>.wiki.git
├── scripts/                    # init, worktree lifecycle, main/ clean check
├── hc/templates/               # role templates -> ~/.config/herdr-core/templates/
├── ax/                         # google/ax manifests (Gateway, Workspace, Task)
├── AGENTS.md                   # shared guardrails for all agents
└── Makefile                    # shortcuts
```

## Architecture

```mermaid
flowchart TD
    H[Human] --> S[Supervisor<br/>project root]
    S -->|gh issue create| GH[(GitHub<br/>Issues / PRs / Wiki)]

    subgraph Local["Local tier (hc + git worktree)"]
        M[main/<br/>detached, read-only] -->|git worktree add| WT[worktrees/type-id-slug/]
        S -->|hc run --bg| I[Implementer<br/>cwd = worktree]
        I -->|tests + gh pr create| GH
        S -->|hc run --bg| R[Reviewer<br/>read-only]
        R -->|gh pr review| GH
    end

    subgraph Cluster["Sandboxed tier (google/ax)"]
        GW[Gateway<br/>egress + header secrets]
        WS[Workspace<br/>repo + AGENTS.md snapshot]
        T[Task sandbox<br/>ax create / resume / ssh]
        GW --> T
        WS --> T
        T -->|PR / diff| GH
    end

    S -. optional .-> T
    GH -->|approved| Gate{Human / Lead merges}
    Gate -->|gh pr merge| Clean[wt-clean + hc kill/rm]
    Gate -->|hc run --bg| WK[Wiki agent<br/>edits wiki/, pushes]
    WK --> GH
```

## `hc` vs `ax`

| Need | `hc` (local) | `ax` (Google Agent Executor) |
|---|---|---|
| Startup | Instant, zero cluster | Kind (`ax local start`) or K8s + Agent Substrate |
| Isolation | Git worktree + directory discipline | Container/VM sandbox + egress allowlist |
| Secrets | Local env / `gh auth` | `Gateway` injects headers from K8s Secrets (never inside sandbox) |
| Supervision | `hc attach`, `hc send`, `hc wait --children` | `ax describe`, `ax ssh`, `ax suspend`/`resume`, `ax promote` |
| Best for | Interactive dev, fast iteration, steering | Untrusted code, parallel fan-out, CI/cluster scale |

## Quick start (local `hc` flow)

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

## Quick start (`google/ax` flow)

See [`ax/README.md`](ax/README.md) for installing `ax`, starting a local Kind cluster (`ax local start`), storing API/GitHub secrets, and applying `ax/gateway.yaml`, `ax/workspace.yaml`, and `ax/task-implement.yaml`.
