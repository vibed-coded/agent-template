# Baseline documents

These files define the scaffold's operating and acceptance contract. Target projects should add their own performance guides, rubrics, and other acceptance references to this list. Keep one backtick-quoted repository-relative path per bullet; `scripts/check-baseline.sh` reads entries from both the base revision and the working tree.

- `AGENTS.md`
- `README.md`
- `docs/BASELINE.md`

Do not delete or rename a listed file unless the issue explicitly requires it. Explain the reason in the PR and update this manifest when the baseline itself changes.

Before opening a PR, run:

```sh
./scripts/check-baseline.sh
```

The check compares `BASE_REF` (default `origin/main`) with the working tree, including committed and uncommitted changes, and fails when a listed file is deleted or renamed. For an explicitly authorized removal or rename, use `ALLOW_BASELINE_CHANGES=1` and include the issue justification in the PR; reviewers must still verify it.
