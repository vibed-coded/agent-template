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
echo "Note: Installing templates does not activate a role (starting an agent outside a template is not a supervisor)."
echo "      Launch from an initialized project root with:"
echo "      hc run --bg --outlive-parent --name supervisor --cwd \"\$PWD\" supervisor \"<goal>\""
echo "      Set 'command:' in $SRC_DIR/*.md (or use 'gantry hc install --command <cmd> [--role-command <role=cmd>]')"
echo "      for your Herdr-supported harness (e.g. pi, claude, codex, opencode, aider)."
echo "      If wrapping PATH in 'command:', use 'exec' (e.g. PATH=\"...\" exec <agent-command>)."
echo "      If using codex, include --no-daemon so commands execute inside hc."
