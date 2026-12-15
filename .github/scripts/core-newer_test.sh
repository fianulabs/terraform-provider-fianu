#!/usr/bin/env bash
# Tests core-newer.sh. Run: bash .github/scripts/core-newer_test.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)

fail=0
expect() { # <exit code> <want> <have>
  local got=0
  bash "$here/core-newer.sh" "$2" "$3" 2>/dev/null || got=$?
  [ "$got" = "$1" ] || { echo "FAIL $2 vs $3: exit $got, want $1"; fail=1; }
}

expect 0 v2.26.31 v2.24.29
expect 0 v2.26.10 v2.26.9
expect 0 v2.27.0 v2.26.31
expect 0 v3.0.0 v2.99.99
expect 0 v2.26.32 v2.26.32-0.20261201000000-abcdef123456
expect 0 v2.26.32 v2.26.32-rc.1
expect 1 v2.26.31 v2.26.31
expect 1 v2.24.29 v2.26.31
expect 1 v2.26.9 v2.26.10
expect 1 v2.26.31 v2.26.32-0.20261201000000-abcdef123456
expect 2 2.26.31 v2.24.29
expect 2 v2.26.31-rc.1 v2.24.29
expect 2 v2.26.31 latest
expect 2 v2.26.31 ""

[ "$fail" = 0 ] && echo "PASS core-newer.sh"
exit $fail
