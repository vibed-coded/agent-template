#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC_DIR="$SCRIPT_DIR/templates"
DEST_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/herdr-core/templates"

mkdir -p "$DEST_DIR"

for src in "$SRC_DIR"/*.md; do
  name="$(basename "$src")"
  ln -sfn "$src" "$DEST_DIR/$name"
  echo "Linked $DEST_DIR/$name -> $src"
done

echo ""
echo "Installed templates. Verify with: hc templates"
echo "Note: Edit 'command:' in $SRC_DIR/*.md to match your preferred harness/model."
echo "      If using codex, include --no-daemon so commands execute inside hc."
