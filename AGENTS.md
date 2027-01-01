# Guardrails

- Assigned worktree only; wiki in `wiki/`; never modify fetch-only detached `main/`.
- One writer/worktree; supervisor authorizes delegation. Branch `<type>/<issue>-<slug>`; no `main` pushes or shared-branch force-pushes.
- Track issues; comment progress/blockers. PR: `Closes #<issue>`; implementers never merge; reviewers read-only.
- If present, baseline deletions/renames (optional `docs/BASELINE.md`): explicit issue requirement plus PR explanation.
- Before adding unapproved tools/CLIs, services, major dependencies or hand-rolling nontrivial replacements, stop; open a dedicated exploration issue (problem, candidates, trade-offs, simpler scope, recommendation), link blocker in issue comments; await decision.
- Name files/tests for current behavior; comments explain non-obvious invariants/decisions, not completed migrations.
- Test/lint; promptly `hc send` `$HC_SUPERVISOR_ID` results/blockers; link logs/reviews, no dumps.

## CI boundaries

PR CI: fast, deterministic lint, unit tests, coverage, artifact/image builds. Environment-dependent integration: tag/environment-triggered unless explicitly issue-required.

**Project overrides:** Checks: `make coverage`, `gantry check-baseline`; no embedded Python in shell or multiline shell in Python; comment regexes; budgets: [Contributing](README.md#contributing).

## Coverage

`make coverage`: overall statement coverage ≥ `COVERAGE_MIN`; [contract](docs/COVERAGE.md).
