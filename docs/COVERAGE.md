# Coverage feedback

## Target-project contract

From the assigned worktree root, run the project's local test suite with
coverage. Use the PR's actual base ref, usually `origin/main`:

```sh
make coverage BASE_REF=origin/main
```

Target projects should wrap their existing tooling in this command, or document
an equivalent command and any project-specific policy in `AGENTS.md`. The
scaffold does not ship a coverage runner. Keep local checks deterministic and
independent of CI or deployed services.

Measure coverage on executable source lines added or modified since the merge
base of `BASE_REF` and `HEAD`, using current worktree line numbers. Don't count
deletions or non-executable lines. Count executable lines with zero hits as
uncovered; don't silently drop files the tool couldn't measure. Stage new files
before local previews so Git sees them. For the PR result, rerun from the clean
worktree at the final PR head, including any added tests.

Refresh both reports on each run and keep them gitignored in that worktree:

- `coverage/summary.json`: base and head SHAs, whether the run included
  uncommitted changes (`dirty`), and changed-line counts and percentage:

  ```json
  {
    "merge_base_sha": "<merge-base SHA>",
    "head_sha": "<HEAD SHA>",
    "dirty": false,
    "changed_lines_covered": 9,
    "changed_lines_total": 10,
    "changed_lines_percent": 90.0
  }
  ```

  Percentage is `100 × covered / total`, or `null` when the total is zero.
- `coverage/diff.txt`: changed-line counts and uncovered `path:line` entries
  with repository-relative paths. Explain any documented exclusions.

Exit nonzero when tests or report generation fail; do not reuse earlier reports.
A successful measurement can still reveal gaps that need tests.

## Implementer and reviewer loop

For slow suites, start a background program in the worktree (not another agent):

```sh
hc run --bg --rm --name cov-123 --cwd "$PWD" 'make coverage BASE_REF=origin/main > coverage-run.log 2>&1'
hc wait cov-123
```

Check the exit status and reports. Keep the log local and out of commits; share
its path, not its contents.

- **Measured code:** Add tests for uncovered changed lines and rerun. In the
  PR body, record the base/head, percentage and covered/total, and an accessible
  report path (or artifact link if the worktree isn't shared). Explain any
  remaining gaps instead of marking the PR ready with untested code.
- **Non-code or no executable lines in the diff:** Record `Coverage: N/A` with
  the reason and list validation run instead. Deletion-only changes may still
  warrant behavior tests even with no lines to measure.
- **Unsupported code:** If the project has no local changed-line coverage
  command or cannot measure the changed code, record `Coverage: unavailable`
  and why. Run existing tests, describe how changed behavior was exercised, and
  flag the tooling gap to the supervisor. A failed configured check is a
  failure or blocker, not a skip.

Reviewers stay read-only: compare the reported base/head and uncovered lines
with the latest PR diff. Request current evidence if the report is missing or
stale, and tests for untested new behavior. When measurement is unavailable,
check the reason and inspect the fallback test evidence; unavailable coverage
is not a pass. Implementers report the result and report path (or blocker) to
`$HC_SUPERVISOR_ID` or the assigned terminal with `hc send`.

## Supervisor handoff

If review, a local rerun, or CI finds uncovered new code or a coverage
regression, send the gap and accessible report path to the existing implementer:

```sh
hc send impl-123 'PR #456: changed-line coverage fell from 100% to 90% (9/10). Add a test for src/billing.py:42; see coverage/diff.txt in your worktree. Rerun coverage locally and update the PR body with the new result.'
```
