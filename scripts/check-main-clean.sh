#!/usr/bin/env bash
set -euo pipefail

PROJECT_DIR="${1:-.}"
MAIN_DIR="$PROJECT_DIR/main"

if [[ ! -d "$MAIN_DIR/.git" ]]; then
  echo "ERROR: $MAIN_DIR is not a git clone. Run scripts/project-init.sh first." >&2
  exit 1
fi

if [[ -n "$(git -C "$MAIN_DIR" status --porcelain)" ]]; then
  echo "ERROR: $MAIN_DIR has uncommitted changes. Agents must never edit main/." >&2
  git -C "$MAIN_DIR" status --short >&2
  exit 1
fi

if git -C "$MAIN_DIR" symbolic-ref -q HEAD >/dev/null 2>&1; then
  branch="$(git -C "$MAIN_DIR" symbolic-ref --short HEAD)"
  echo "WARN: $MAIN_DIR is on branch '$branch' instead of detached HEAD." >&2
  echo "      Run: git -C \"$MAIN_DIR\" checkout --detach" >&2
  exit 2
fi

echo "OK: $MAIN_DIR is clean and detached at $(git -C "$MAIN_DIR" rev-parse --short HEAD)."
