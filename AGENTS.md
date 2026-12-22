# Guardrails

- Assigned worktree only; wiki in `wiki/`; never modify fetch-only detached `main/`.
- One writer/worktree; supervisor authorizes delegation. Branch `<type>/<issue>-<slug>`; no `main` pushes or shared-branch force-pushes.
- Track issues; comment progress/blockers. PR: `Closes #<issue>`; implementers never merge; reviewers read-only.
- `docs/BASELINE.md`-listed deletions/renames require explicit issue requirement and PR explanation.
- No embedded Python in shell scripts or multiline shell in Python files; invoke standalone scripts in their own language.
- No unapproved tool, CLI, service, major dependency additions. Open dedicated exploration issue (or ask supervisor): problem, candidate, trade-offs. If needed to proceed, `gh issue comment` current issue linking blocker; stop dependent work, report supervisor.
- Test/lint; promptly `hc send` `$HC_SUPERVISOR_ID` results/blockers; link logs/reviews, no dumps.

## CI boundaries

PR CI: fast, deterministic lint, unit tests, coverage, artifact/image build. Environment-dependent integration (databases, deployed services): tag/environment-triggered unless explicitly issue-required.

**Project overrides:** Specify PR checks, integration triggers, exceptions.

## Coverage

Code: target projects provide `make coverage BASE_REF=<PR-base-ref>`, worktree-local `coverage/summary.json`, `coverage/diff.txt`; [fields/exceptions/handoff](docs/COVERAGE.md).
