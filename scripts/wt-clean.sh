#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
Usage: wt-clean.sh [--terminals-only | --stale] <worktree-name> [hc-terminal ...]

Without terminal names, discover this supervisor's labeled children. --stale
only lists candidates; --terminals-only preserves the worktree. Explicit names
retain the legacy cleanup behavior and bypass discovery.
EOF
  exit 1
}

mode=clean
case "${1:-}" in
  --terminals-only) mode=terminals; shift ;;
  --stale) mode=stale; shift ;;
esac
[[ $# -ge 1 ]] || usage
WT_NAME="$1"
shift
[[ "$WT_NAME" != . && "$WT_NAME" != .. && "$WT_NAME" != */* && -n "$WT_NAME" ]] || {
  echo "ERROR: expected a worktree name, not a path." >&2
  exit 1
}
[[ "$mode" != stale || $# -eq 0 ]] || usage

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd -P)"
MAIN_DIR="$PROJECT_DIR/main"
WT_PATH="$PROJECT_DIR/worktrees/$WT_NAME"

# Never follow a worktree symlink or kill terminals before checking dirty work.
if [[ -L "$PROJECT_DIR/worktrees" || -L "$WT_PATH" ]]; then
  echo "ERROR: worktree paths must not be symlinks." >&2
  exit 1
fi
if [[ "$mode" == clean && -e "$WT_PATH" ]]; then
  [[ -d "$WT_PATH" && "$(git -C "$WT_PATH" rev-parse --show-toplevel)" == "$WT_PATH" ]] || {
    echo "ERROR: not the expected worktree: $WT_PATH" >&2
    exit 1
  }
  status="$(git -C "$WT_PATH" status --porcelain --untracked-files=all)" || {
    echo "ERROR: cannot inspect worktree status: $WT_PATH" >&2
    exit 1
  }
  if [[ -n "$status" ]]; then
    echo "ERROR: worktree has uncommitted or untracked changes: $WT_PATH" >&2
    exit 1
  fi
fi

if [[ $# -gt 0 ]]; then
  # Explicit names are an operator assertion of ownership, as in the original interface.
  for term in "$@"; do
    if command -v hc >/dev/null 2>&1; then
      echo "Stopping hc terminal: $term"
      hc kill "$term" 2>/dev/null || true
      hc rm "$term" 2>/dev/null || true
    fi
  done
else
  command -v python3 >/dev/null 2>&1 && [[ -f "$SCRIPT_DIR/wt-terminals.py" ]] || {
    echo "ERROR: discovery needs Python 3 and scripts/wt-terminals.py; install them or use explicit terminal names." >&2
    exit 1
  }
  python3 "$SCRIPT_DIR/wt-terminals.py" "$mode" "$WT_NAME" "$WT_PATH" "$MAIN_DIR"
fi

[[ "$mode" == clean ]] || exit 0
if [[ -d "$WT_PATH" ]]; then
  echo "Removing worktree: $WT_PATH"
  git -C "$MAIN_DIR" worktree remove "$WT_PATH"
else
  echo "Worktree path not present: $WT_PATH (metadata not pruned)."
fi
"$SCRIPT_DIR/check-main-clean.sh" "$PROJECT_DIR"
