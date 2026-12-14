#!/usr/bin/env bash
# Checks the staged sync patch, which came from a job that ran module code.
# Usage: sync-check-patch.sh   (run after `git apply --index <patch>`)
# Exits 1 when the patch touches a file outside go.mod, go.sum,
# schema/provider.json and docs/, sets a file mode other than 100644, or adds
# a replace directive. Otherwise prints "auto" when the only go.mod lines that
# change are the core require, go and toolchain lines, and "review" when any
# other module changes, so a person reviews it.
set -euo pipefail
fail() { echo "sync-check-patch: $*" >&2; exit 1; }

# --no-renames lists both sides of a rename, so a moved file cannot hide.
extra=$(git diff --cached --no-renames --name-only | grep -vE '^(go\.mod|go\.sum|schema/provider\.json|docs/.*)$' || true)
[ -z "$extra" ] || fail "changes files outside go.mod, go.sum, schema/provider.json and docs/: $(tr '\n' ' ' <<<"$extra")"

modes=$(git diff --cached --no-renames --summary | grep -E 'mode' | grep -vE ' mode 100644 ' || true)
[ -z "$modes" ] || fail "sets a file mode other than 100644: $(tr '\n' ' ' <<<"$modes")"

if git show :go.mod | grep -qE '^[[:space:]]*replace([[:space:]]|\()'; then
  fail "adds a replace directive to go.mod"
fi

other=$(git diff --cached --no-renames -U0 -- go.mod | grep -E '^[-+]' | grep -vE '^(\+\+\+|---) ' \
  | grep -vE '^[-+]([[:space:]]*github\.com/fianulabs/core/v2 v[^ ]+|go [0-9.]+|toolchain go[0-9.]+)[[:space:]]*$' || true)
if [ -z "$other" ]; then echo auto; else echo review; fi
