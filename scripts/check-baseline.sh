#!/usr/bin/env bash
set -euo pipefail

BASE_REF="${BASE_REF:-origin/main}"
MANIFEST="docs/BASELINE.md"

if [[ ! -f "$MANIFEST" && "${ALLOW_BASELINE_CHANGES:-0}" != "1" ]]; then
  echo "ERROR: baseline manifest is missing or renamed: $MANIFEST" >&2
  exit 1
fi

if ! BASE_COMMIT="$(git rev-parse --verify "${BASE_REF}^{commit}")"; then
  echo "ERROR: cannot resolve BASE_REF: $BASE_REF" >&2
  exit 1
fi

mapfile -t baseline_files < <(
  {
    if git cat-file -e "$BASE_COMMIT:$MANIFEST" 2>/dev/null; then
      git show "$BASE_COMMIT:$MANIFEST"
    fi
    if [[ -f "$MANIFEST" ]]; then
      cat "$MANIFEST"
    fi
  } | grep -E '^- `[^`]+`' | cut -d '`' -f 2 | sort -u
)

if [[ ${#baseline_files[@]} -eq 0 ]]; then
  echo "ERROR: no baseline documents listed in $MANIFEST" >&2
  exit 1
fi

declare -A protected_paths=()
for path in "${baseline_files[@]}"; do
  protected_paths["$path"]=1
done

failed=0
# With -z, Git emits a status and raw path(s) as separate NUL-delimited fields.
while IFS= read -r -d '' status && IFS= read -r -d '' old_path; do
  case "$status" in
    R*|C*) IFS= read -r -d '' new_path ;;
  esac
  [[ -n "${protected_paths[$old_path]:-}" ]] || continue
  case "$status" in
    D*)
      printf 'ERROR: baseline document deleted: %s\n' "$old_path" >&2
      failed=1
      ;;
    R*)
      printf 'ERROR: baseline document renamed: %s -> %s\n' "$old_path" "$new_path" >&2
      failed=1
      ;;
  esac
done < <(git diff --name-status -z --find-renames "$BASE_COMMIT" --)

if [[ "$failed" -ne 0 ]]; then
  if [[ "${ALLOW_BASELINE_CHANGES:-0}" == "1" ]]; then
    echo "WARNING: baseline changes allowed; PR must cite explicit issue authorization." >&2
    exit 0
  fi
  echo "Restore the files or obtain explicit issue authorization and document it in the PR." >&2
  exit 1
fi

echo "OK: no baseline documents deleted or renamed relative to $BASE_REF."
