# Agent Guardrails

- Stay in assigned `worktrees/<type>-<issue>-<slug>/`. Edit wiki only in separate `wiki/` clone. Never modify `main/` (fetch-only, detached HEAD).
- One writer per worktree; delegation requires supervisor authorization.
- Use `<type>/<issue>-<slug>` branches. Never push to `main` or force-push shared branches.
- Track GitHub issues; comment concise progress/blockers as warranted. PRs: `Closes #<issue>`.
- Implementers never merge; reviewers are read-only.
- No deleting/renaming `docs/BASELINE.md`-listed files without explicit issue requirement and PR explanation.
- No embedded Python (`python -c`, heredocs) in shell scripts or multiline shell in Python files. Invoke standalone scripts in their own language.
- Run tests/linters before completion.
- Promptly `hc send` `$HC_SUPERVISOR_ID` (or assigned terminal) results/blockers: coverage, failures, findings; link logs/reviews, no dumps.

## CI boundaries

Keep PR CI fast and deterministic: lint, unit tests, coverage, artifact/image build. Run environment-dependent integration (databases, deployed services) in tag- or environment-triggered pipelines unless the issue explicitly requires otherwise.

**Project overrides:** Specify PR checks, integration triggers, and exceptions here.
