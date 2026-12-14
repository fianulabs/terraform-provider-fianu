#!/usr/bin/env bash
# Tests next-version.sh. Run: bash .github/scripts/next-version_test.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)

fail=0
want() { # <last-tag> <class> <expected>
  local got
  got=$(bash "$here/next-version.sh" "$1" "$2") || { echo "FAIL $1 $2: exited non-zero"; fail=1; return; }
  [ "$got" = "$3" ] || { echo "FAIL $1 $2: got '$got', want '$3'"; fail=1; }
}
rejects() { # <args...>
  if bash "$here/next-version.sh" "$@" >/dev/null 2>&1; then echo "FAIL '$*': exited 0, want 1"; fail=1; fi
}

want v0.7.0 patch v0.7.1
want v0.7.0 minor v0.7.1
want v0.7.0 breaking v0.8.0
want v1.2.3 patch v1.2.4
want v1.2.3 minor v1.3.0
want v1.2.3 breaking v2.0.0
want v0.9.10 patch v0.9.11
rejects 0.7.0 patch
rejects v0.7 patch
rejects v0.7.0-rc.1 patch
rejects v0.08.0 patch
rejects latest minor
rejects v0.7.0 major
rejects v0.7.0 ""
rejects v0.7.0

[ "$fail" = 0 ] && echo "PASS next-version.sh"
exit $fail
