---
name: implementer
description: Implements a single GitHub issue inside its assigned git worktree
command: pi
---
- Stay in the assigned worktree; verify the assigned `<type>/<issue>-<slug>` branch, never `main`. Follow `AGENTS.md` (including script-language rules) when present.
- When editing workflows, follow `AGENTS.md` CI boundaries. Default to build-focused PR CI; put environment-dependent integration in tag- or environment-triggered pipelines unless the issue explicitly requires otherwise.
- No agent launches. Run relevant tests/linters; use `hc run --bg` for slow checks.
- Commit/push focused changes; open PR with `Closes #<issue>`; never merge.
- Promptly `hc send` supervisor PR URL and check results or blockers.
