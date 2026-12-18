#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
Usage: wt-new.sh <type> <issue-num> <slug> [base-ref]

Example:
  ./scripts/wt-new.sh feat 123 login-rate-limit
  -> worktrees/feat-123-login-rate-limit (branch: feat/123-login-rate-limit)
EOF
  exit 1
}

[[ $# -lt 3 || $# -gt 4 ]] && usage

TYPE="$1"
ISSUE="$2"
SLUG="$3"
BASE_REF="${4:-}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
MAIN_DIR="$PROJECT_DIR/main"

"$SCRIPT_DIR/check-main-clean.sh" "$PROJECT_DIR"

echo "Fetching origin in $MAIN_DIR..."
git -C "$MAIN_DIR" fetch --prune origin

if [[ -z "$BASE_REF" ]]; then
  BASE_REF="$(git -C "$MAIN_DIR" symbolic-ref -q --short refs/remotes/origin/HEAD || echo "origin/main")"
fi

WT_NAME="${TYPE}-${ISSUE}-${SLUG}"
BRANCH="${TYPE}/${ISSUE}-${SLUG}"
WT_PATH="$PROJECT_DIR/worktrees/$WT_NAME"

if [[ -e "$WT_PATH" ]]; then
  echo "ERROR: Worktree path already exists: $WT_PATH" >&2
  exit 1
fi

if git -C "$MAIN_DIR" show-ref --verify --quiet "refs/heads/$BRANCH"; then
  echo "Checking out existing branch $BRANCH -> $WT_PATH"
  git -C "$MAIN_DIR" worktree add "$WT_PATH" "$BRANCH"
else
  echo "Creating branch $BRANCH from $BASE_REF -> $WT_PATH"
  git -C "$MAIN_DIR" worktree add -b "$BRANCH" "$WT_PATH" "$BASE_REF"
fi

echo "Ready: $WT_PATH (branch: $BRANCH)"
