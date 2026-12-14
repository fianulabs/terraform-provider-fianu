#!/usr/bin/env bash
# Checks the staged sync patch, which came from a job that ran module code.
# Usage: sync-check-patch.sh <want>   (run after `git apply --index <patch>`,
#        from a copy of this script that the patch cannot change)
# Exits 1 when the patch touches a file outside go.mod, go.sum,
# schema/provider.json and docs/, sets a file mode other than 100644, or adds
# a replace directive. Otherwise prints "auto" when the only go.mod lines that
# change are core moving to <want> and the go and toolchain lines, and "review"
# otherwise, so a person reviews it.
set -euo pipefail
fail() { echo "sync-check-patch: $*" >&2; exit 1; }
[ $# -eq 1 ] || fail "usage: sync-check-patch.sh <want>"
want=$1
[[ $want =~ ^v2\.[0-9]+\.[0-9]+$ ]] || fail "want '$want' is not v2.X.Y"

# --no-renames lists both sides of a rename, so a moved file cannot hide.
extra=$(git diff --cached --no-renames --name-only | grep -vE '^(go\.mod|go\.sum|schema/provider\.json|docs/.*)$' || true)
[ -z "$extra" ] || fail "changes files outside go.mod, go.sum, schema/provider.json and docs/: $(tr '\n' ' ' <<<"$extra")"

# --raw starts each entry with ":<old mode> <new mode> "; 000000 is a missing side.
modes=$(git diff --cached --no-renames --raw | cut -f1 | awk '{m=substr($1,2); n=$2; if ((m!="100644" && m!="000000") || (n!="100644" && n!="000000")) print m" "n}')
[ -z "$modes" ] || fail "sets a file mode other than 100644: $(tr '\n' ' ' <<<"$modes")"

if git show :go.mod | grep -qE '^[[:space:]]*replace([[:space:]]|\()'; then
  fail "adds a replace directive to go.mod"
fi

core_re="^[[:space:]]*github\\.com/fianulabs/core/v2 ${want//./\\.}[[:space:]]*$"
git show :go.mod | grep -qE "$core_re" || { echo review; exit 0; }
other=$(git diff --cached --no-renames -U0 -- go.mod | grep -E '^[-+]' | grep -vE '^(\+\+\+|---) ' \
  | grep -vE '^-[[:space:]]*github\.com/fianulabs/core/v2 v[^ ]+[[:space:]]*$' \
  | grep -vE "^\+${core_re#^}" \
  | grep -vE '^[-+](go [0-9.]+|toolchain go[0-9.]+)[[:space:]]*$' || true)
if [ -z "$other" ]; then echo auto; else echo review; fi
