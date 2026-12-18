# Google AX (`google/ax`) Backend

[AX (Agent Executor)](https://github.com/google/ax) is Google's declarative orchestrator for sandboxed AI agent workloads on Kubernetes / [Agent Substrate](https://github.com/agent-substrate/substrate).

## How AX fits this pipeline

Instead of running agents directly on your host in local worktrees, AX runs each `Task` inside an isolated sandbox backed by immutable `ax.io/v1alpha1` primitives:

```mermaid
flowchart LR
    S[K8s Secrets<br/>ax.io/credential=true] -. header injection .-> GW[Gateway<br/>egress allowlist]
    Repo[GitHub Repo + AGENTS.md] --> WS[Workspace<br/>warm snapshot]
    GW --> T[Task Sandbox<br/>implement / review]
    WS --> T
    T -->|ax ssh / ax describe| H[Human or hc supervisor]
    T -->|HTTPS via Gateway| GH[GitHub Issues / PRs]
```

- **`Gateway`** (`gateway.yaml`) — default-deny egress allowlist + outbound header injection (`replaceHeaders`), so LLM API keys and GitHub tokens never enter the sandbox environment.
- **`Workspace`** (`workspace.yaml`) — clones the repo and writes `AGENTS.md` once, snapshots it, and gives every `Task` its own isolated copy.
- **`Task`** (`task-implement.yaml`) — binds a `Workspace`, `Gateway`, pinned agent image (`@sha256:...`), and `goal.text`. Supports `ax suspend`, `ax resume`, `ax ssh`, and `ax promote --to <cluster>`.

## Prerequisites

- Linux/macOS with ~4 CPUs, 8 GB free RAM, rootful Docker/OrbStack/Colima (Linux kernel >= 6.8).
- `ax` CLI:
  ```bash
  curl -fsSL https://github.com/google/ax/releases/latest/download/install.sh | sh
  export PATH="$HOME/.ax/bin:$PATH"
  ax version
  ```

## Quick start (local Kind cluster)

```bash
# 1. Boot local Kind + Agent Substrate + AX server
ax local start
ax local status

# 2. Store API key as a labeled K8s Secret (never put real keys in YAML)
printf "Gemini API key: "; read -rs KEY; echo
printf "%s" "$KEY" | kubectl --context ax-local create secret generic gemini-api -n default --from-file=api-key=/dev/stdin
kubectl --context ax-local label secret gemini-api -n default ax.io/credential=true
unset KEY

# Optional: store a fine-grained GitHub PAT for gh / git push via Gateway
printf "GitHub PAT: "; read -rs GH_PAT; echo
printf "Bearer %s" "$GH_PAT" | kubectl --context ax-local create secret generic github-pat -n default --from-file=auth-header=/dev/stdin
kubectl --context ax-local label secret github-pat -n default ax.io/credential=true
unset GH_PAT

# 3. Edit placeholders in gateway.yaml, workspace.yaml, task-implement.yaml
#    (repo URL, pinned @sha256 image digest from github.com/agentexecutor/images, issue goal)

# 4. Apply resources (Note: v0.4.0 uses `ax apply`; newer main builds use `ax create`)
ax apply -f ax/gateway.yaml
ax apply -f ax/workspace.yaml
ax apply -f ax/task-implement.yaml

# 5. Start and inspect
ax resume task impl-issue-123
ax get tasks
ax describe task impl-issue-123
ax ssh impl-issue-123 -- ls -la /workspace
```

## Notes

- Resources are **immutable** once created: to update a `Gateway` or `Workspace`, create a versioned name (e.g., `repo-gw-v2`) or delete and recreate it.
- Prebuilt agent images (e.g., Antigravity `agy-cli`) live at [github.com/agentexecutor/images](https://github.com/agentexecutor/images).
- AX is in active pre-1.0 development; check `ax --help` and [google/ax docs](https://github.com/google/ax/tree/main/docs) for version-specific changes.
