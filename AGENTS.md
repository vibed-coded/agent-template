# Agent Guardrails

- Work only in your assigned directory (`worktrees/<type>-<issue>-<slug>/` for issue agents, `wiki/` for wiki agents). Never modify `main/` (fetch-only, detached HEAD).
- One writer per worktree. Delegate only with supervisor authorization.
- Use `<type>/<issue>-<slug>` branches; never push to `main` or force-push shared branches.
- Track work in GitHub issues; post concise progress or blockers when warranted. Link PRs with `Closes #<issue>`.
- Implementers never merge; reviewers are read-only. Update the wiki only in its separate `wiki/` clone, never inside the code repo.
- Do not delete or rename files listed in `docs/BASELINE.md` unless the issue explicitly requires it; state the reason in the PR.
- Run the project's test/lint suite before reporting completion.
- Report results or blockers promptly via `hc send` to `$HC_SUPERVISOR_ID` or the assigned supervisor terminal. Summarize coverage, failures and review findings inline; send paths to detailed logs or review URLs, not dumps.
