# Coverage

## Target-project contract

From the assigned worktree root, run:

```sh
make coverage
```

Target projects should wrap their existing coverage tooling in this command and
document project-specific policy in `AGENTS.md`. Keep local checks deterministic
and independent of CI or deployed services.

For this Go repository, `make coverage` recreates `coverage/`, runs:

```sh
go test -count=1 -race -coverprofile=coverage/coverage.out ./...
go tool cover -func=coverage/coverage.out
```

It prints the function report and fails when the report's total statement
coverage is below `COVERAGE_MIN`, which defaults to 80. The profile and other
coverage artifacts are worktree-local and gitignored. A different threshold can
be selected explicitly, for example `make coverage COVERAGE_MIN=85`; CI uses the
repository default.

This is overall statement coverage, not per-change or diff-line coverage. A
passing threshold does not prove that every changed behavior is tested; add
focused tests for important uncovered behavior.

## Implementer and reviewer loop

For slow suites, start a background program in the worktree, not another agent:

```sh
hc run --bg --rm --name cov-123 --cwd "$PWD" 'make coverage > coverage-run.log 2>&1'
hc wait cov-123
```

Check the exit status and report the exact measured total, enforced floor, and
accessible log path in the PR. A test failure or total below the floor is a
failure or blocker, not a skip. Do not commit generated coverage artifacts or
logs.

Reviewers stay read-only: confirm that the latest PR head has a successful
coverage check, that the reported total and floor match the result, and that
important new behavior has focused tests. Implementers promptly send results or
blockers to `$HC_SUPERVISOR_ID` or the assigned terminal with `hc send`.
