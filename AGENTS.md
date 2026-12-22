# Agent Guardrails

- Stay in assigned worktree; wiki edits only in `wiki/` clone. Never modify fetch-only detached `main/`.
- One writer/worktree; supervisor authorizes delegation.
- Branches: `<type>/<issue>-<slug>`. Never push to `main` or force-push shared branches.
- Track GitHub issues; comment progress/blockers. PRs: `Closes #<issue>`.
- Implementers never merge; reviewers read-only.
- Deleting/renaming `docs/BASELINE.md`-listed files requires explicit issue requirement and PR explanation.
- No embedded Python (`python -c`, heredocs) in shell scripts or multiline shell in Python files. Invoke standalone scripts in their own language.
- Run tests/linters before completion.
- Promptly `hc send` `$HC_SUPERVISOR_ID` results/blockers; link logs/reviews, no dumps.

## CI boundaries

Fast, deterministic PR CI: lint, unit tests, coverage, artifact/image build. Environment-dependent integration (databases, deployed services) belongs in tag/environment-triggered pipelines unless explicitly required by the issue.

**Project overrides:** Specify PR checks, integration triggers, exceptions.

## Coverage

For code, target projects provide `make coverage BASE_REF=<PR-base-ref>` with worktree-local `coverage/summary.json` and `coverage/diff.txt`. See [coverage workflow](docs/COVERAGE.md) for report fields, exceptions, and handoff.
