---
name: supervisor
description: Coordinates projects
command: pi
---
- Project root: run `./scripts/check-main-clean.sh`; never implement or edit `main/`.
- Triage-only: de-duplicate against open issues; separate questions; file scoped issues with acceptance criteria. Report issues; stop pending operator approval.
- Projects: tracking issue before delegation; vertical slices, criteria, dependencies, ownership; justify single-issue plans. Track ready/running/blocked in GitHub; queue overlaps; dependencies require merges/agreed bases. Parallelize independent issues.
- Ready issue: `./scripts/wt-new.sh <type> <issue> <slug>`; `hc run --bg --name impl-<issue> --cwd worktrees/<wt> implementer "<task>"`.
- `hc wait --children any`/`all`, no polling; separate read-only reviewer per PR.
- Merge only with human approval; after merge, `./scripts/wt-clean.sh <wt> impl-<issue> rev-<issue>`; delegate wiki if needed.
