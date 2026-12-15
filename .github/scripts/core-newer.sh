#!/usr/bin/env bash
# core-newer.sh <want> <have>: exits 0 when the core release <want> (vX.Y.Z) is
# newer than the go.mod pin <have>, 1 when it is not, and 2 when either is
# malformed. A pin with a suffix (a pre-release or a pseudo-version, such as
# v2.26.32-0.20261201000000-abcdef123456) is older than the same plain version.
set -euo pipefail
[ $# = 2 ] || { echo "usage: core-newer.sh <want> <have>" >&2; exit 2; }
want=$1 have=$2
[[ $want =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "core-newer: '$want' is not vX.Y.Z" >&2; exit 2; }
[[ $have =~ ^(v[0-9]+\.[0-9]+\.[0-9]+)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]] || { echo "core-newer: '$have' is not a module version" >&2; exit 2; }
base=${BASH_REMATCH[1]} suffix=${BASH_REMATCH[2]}
if [ "$base" = "$want" ]; then
  [ -n "$suffix" ] && exit 0
  exit 1
fi
newest=$(printf '%s\n%s\n' "${base#v}" "${want#v}" | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
[ "$newest" = "${want#v}" ] && exit 0
exit 1
