#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
Usage: wt-clean.sh <worktree-name> [hc-terminal ...]

Example:
  ./scripts/wt-clean.sh feat-123-login-rate-limit impl-123 rev-123
EOF
  exit 1
}

[[ $# -lt 1 ]] && usage

WT_NAME="$1"
shift

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
MAIN_DIR="$PROJECT_DIR/main"
WT_PATH="$PROJECT_DIR/worktrees/$WT_NAME"

for term in "$@"; do
  if command -v hc >/dev/null 2>&1; then
    echo "Stopping hc terminal: $term"
    hc kill "$term" 2>/dev/null || true
    hc rm "$term" 2>/dev/null || true
  fi
done

if [[ -d "$WT_PATH" ]]; then
  echo "Removing worktree: $WT_PATH"
  git -C "$MAIN_DIR" worktree remove "$WT_PATH"
else
  echo "Worktree path not present: $WT_PATH (pruning stale metadata)"
fi

git -C "$MAIN_DIR" worktree prune
"$SCRIPT_DIR/check-main-clean.sh" "$PROJECT_DIR"
