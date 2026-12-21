# Agent Guardrails

- Work only in assigned `worktrees/<type>-<issue>-<slug>/` (issue agents) or `wiki/` (wiki agents); never modify `main/` (fetch-only, detached HEAD).
- One writer per worktree; delegation requires supervisor authorization.
- Use `<type>/<issue>-<slug>` branches; never push to `main` or force-push shared branches.
- Track work in GitHub issues; post concise progress/blockers when warranted. Link PRs with `Closes #<issue>`.
- Implementers never merge; reviewers are read-only. Wiki updates only in separate `wiki/` clone, never code repo.
- Do not delete or rename `docs/BASELINE.md`-listed files unless explicitly required by issue; explain why in PR.
- Never embed Python (`python -c`, heredocs) in shell scripts or multi-line shell scripts in Python files. Cleanly invoke standalone scripts in their own language so linters, formatters, and tests apply normally.
- Run project test/lint suite before completion.
- Promptly report results/blockers via `hc send` to `$HC_SUPERVISOR_ID` or assigned supervisor terminal. Summarize coverage, failures and review findings inline; send paths to logs or review URLs, not dumps.
