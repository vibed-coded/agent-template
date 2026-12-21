#!/usr/bin/env bash
set -euo pipefail

checker="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)/scripts/check-baseline.sh"
fixture="$(mktemp -d "$PWD/.tmp-baseline-test.XXXXXX")"
trap 'rm -rf -- "$fixture"' EXIT
cd "$fixture"

# Do not inherit repository overrides if the test runs from a Git hook.
while IFS= read -r name; do
  unset "$name"
done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null
git -c init.defaultBranch=main init -q --template=
git config user.name 'Baseline Test'
git config user.email 'baseline-test@example.invalid'

ascii_path='docs/ascii.md'
unicode_path='docs/café notes.md'
whitespace_path=$'docs/ white space\tfixture.md'
unlisted_path='00-unlisted.md'
protected_paths=("$ascii_path" "$unicode_path" "$whitespace_path")
mkdir docs
printf -- '- `%s`\n' "${protected_paths[@]}" > docs/BASELINE.md
for path in "${protected_paths[@]}" "$unlisted_path"; do
  printf 'Content for %s\n' "$path" > "$path"
done
git add -- .
git commit -qm 'Add baseline fixtures'

expect_check() {
  local expected_status="$1" expected_line="$2" allow="${3:-0}"
  local output status=0
  output=$(BASE_REF=HEAD ALLOW_BASELINE_CHANGES="$allow" bash "$checker" 2>&1) || status=$?
  if [[ "$status" != "$expected_status" ]] || ! grep -Fxq -- "$expected_line" <<< "$output"; then
    printf 'FAIL (core.quotePath=%s, override=%s): expected exit %s and line:\n%s\nGot exit %s and output:\n%s\n' \
      "$quote_path" "$allow" "$expected_status" "$expected_line" "$status" "$output" >&2
    exit 1
  fi
}

ok='OK: no baseline documents deleted or renamed relative to HEAD.'
warning='WARNING: baseline changes allowed; PR must cite explicit issue authorization.'
for quote_path in default false; do
  if [[ "$quote_path" == false ]]; then
    git config core.quotePath false
  fi
  expect_check 0 "$ok"

  for path in "${protected_paths[@]}"; do
    rm -- "$path"
    expect_check 1 "ERROR: baseline document deleted: $path"
    expect_check 0 "$warning" 1
    git checkout -- "$path"
  done

  # Keep an unlisted rename before the protected renames in the diff stream.
  git mv -- "$unlisted_path" '01-renamed unlisted.md'
  expect_check 0 "$ok"
  for path in "${protected_paths[@]}"; do
    destination="${path%.md} renamed.md"
    git mv -- "$path" "$destination"
    expect_check 1 "ERROR: baseline document renamed: $path -> $destination"
    expect_check 0 "$warning" 1
    git mv -- "$destination" "$path"
  done
  git mv -- '01-renamed unlisted.md' "$unlisted_path"

  printf 'PASS: baseline deletion and rename checks (core.quotePath=%s)\n' "$quote_path"
done
