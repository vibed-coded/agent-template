# Agent Guardrails

These rules apply to every agent operating in this workspace, regardless of harness (`pi`, `claude`, `codex`, `agy`, etc.).

## Workspace isolation

- **Never modify `main/`.** It is a fetch-only canonical clone kept on a detached `HEAD`.
- **Work only inside your assigned `cwd`** (a `worktrees/<type>-<issue>-<slug>/` directory, or `wiki/` for wiki agents).
- **One writer per worktree.** Never launch nested subagents unless explicitly instructed by the supervisor.

## Git & GitHub (`gh`)

- Branch naming: `<type>/<issue>-<slug>` (e.g., `feat/123-login-rate-limit`, `fix/45-null-check`).
- Never push to `main` or force-push shared branches.
- GitHub Issues are the source of truth: post concise progress/blockers on the issue (`gh issue comment`) when warranted.
- Link PRs to issues with `Closes #<issue>` in the PR body (`gh pr create`).
- **Separation of duties:** the agent that implements code never merges it. Reviewers are strictly read-only.
- Wiki updates happen only in `wiki/` (separate `<repo>.wiki.git` clone), never inside the code repo.

## Verification & reporting

- Run the project's test/lint suite before reporting completion.
- If running inside `hc`, report completion or blockers back to the supervisor via:
  ```sh
  hc send "$HC_SUPERVISOR_ID" "<summary, PR URL, test results, or blocker>"
  ```
  (or the supervisor terminal ID given in your launch prompt).
- Put long outputs/logs in a file and send its path instead of dumping them into a message.
