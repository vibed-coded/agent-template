#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
Usage: project-init.sh <repo-url> [target-dir]

Initializes a project folder with:
  <target-dir>/main/       canonical clone (detached HEAD, read-only)
  <target-dir>/worktrees/  agent worktrees directory
  <target-dir>/wiki/       optional <repo>.wiki.git clone
EOF
  exit 1
}

[[ $# -lt 1 || $# -gt 2 ]] && usage

REPO_URL="$1"
TARGET_DIR="${2:-.}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TEMPLATE_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

mkdir -p "$TARGET_DIR/worktrees"
TARGET_ABS="$(cd "$TARGET_DIR" && pwd)"

# Copy scaffold files when initializing a separate target directory
if [[ "$TARGET_ABS" != "$TEMPLATE_ROOT" ]]; then
  agents_src="$TEMPLATE_ROOT/AGENTS.md"
  if [[ -f "$TEMPLATE_ROOT/scaffold/AGENTS.md" ]]; then
    agents_src="$TEMPLATE_ROOT/scaffold/AGENTS.md"
  fi
  cp -n "$agents_src" "$TARGET_ABS/AGENTS.md" 2>/dev/null || true
  gitignore_src="$TEMPLATE_ROOT/.gitignore"
  if [[ -f "$TEMPLATE_ROOT/scaffold/.gitignore" ]]; then
    gitignore_src="$TEMPLATE_ROOT/scaffold/.gitignore"
  fi
  cp -n "$gitignore_src" "$TARGET_ABS/.gitignore" 2>/dev/null || true
  mkdir -p "$TARGET_ABS/docs"
  coverage_doc="$TARGET_ABS/docs/COVERAGE.md"
  if [[ ! -f "$coverage_doc" ]]; then
    if [[ -e "$coverage_doc" || -L "$coverage_doc" ]]; then
      printf 'ERROR: %s exists but is not a regular file.\n' "$coverage_doc" >&2
      exit 1
    fi
    cp "$TEMPLATE_ROOT/docs/COVERAGE.md" "$coverage_doc"
  fi
  mkdir -p "$TARGET_ABS/scripts"
  cp -n "$TEMPLATE_ROOT"/scripts/*.sh "$TARGET_ABS/scripts/" 2>/dev/null || true
  # Backfill the discovery helper for existing initialized projects too.
  cp -n "$TEMPLATE_ROOT/scripts/wt-terminals.py" "$TARGET_ABS/scripts/"
  chmod +x "$TARGET_ABS"/scripts/*.sh
fi

if [[ -d "$TARGET_ABS/main/.git" ]]; then
  echo "main/ already exists; fetching origin..."
  git -C "$TARGET_ABS/main" fetch --prune origin
else
  echo "Cloning $REPO_URL -> $TARGET_ABS/main ..."
  git clone "$REPO_URL" "$TARGET_ABS/main"
fi

# Detach HEAD so main/ cannot be accidentally committed to or block branch checkouts
default_ref="$(git -C "$TARGET_ABS/main" symbolic-ref -q refs/remotes/origin/HEAD || true)"
if [[ -n "$default_ref" ]]; then
  git -C "$TARGET_ABS/main" checkout --detach "$default_ref"
else
  git -C "$TARGET_ABS/main" checkout --detach HEAD
fi

# Attempt wiki clone (<repo>.wiki.git)
WIKI_URL="${REPO_URL%.git}.wiki.git"
if [[ -d "$TARGET_ABS/wiki/.git" ]]; then
  echo "wiki/ already exists; skipping clone."
else
  echo "Checking for GitHub wiki at $WIKI_URL ..."
  if git ls-remote "$WIKI_URL" HEAD >/dev/null 2>&1; then
    git clone "$WIKI_URL" "$TARGET_ABS/wiki"
  else
    echo "NOTE: Wiki repo not found or not initialized on GitHub yet ($WIKI_URL). Skipping wiki/."
  fi
fi

"$TARGET_ABS/scripts/check-main-clean.sh" "$TARGET_ABS"
echo "Project initialized in $TARGET_ABS"
