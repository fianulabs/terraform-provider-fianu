#!/usr/bin/env bash
# Prints the tag that follows <last-tag> for a schema change of class <class>.
# Usage: next-version.sh <last-tag> <patch|minor|breaking>
# Before v1, breaking bumps the minor and everything else bumps the patch.
set -euo pipefail
[ $# -eq 2 ] || { echo "usage: next-version.sh <last-tag> <patch|minor|breaking>" >&2; exit 1; }
[[ $1 =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || { echo "not a vX.Y.Z tag: $1" >&2; exit 1; }
major=${BASH_REMATCH[1]} minor=${BASH_REMATCH[2]} patch=${BASH_REMATCH[3]}

case "$2:$major" in
  patch:*|minor:0) echo "v$major.$minor.$((patch + 1))" ;;
  minor:*|breaking:0) echo "v$major.$((minor + 1)).0" ;;
  breaking:*) echo "v$((major + 1)).0.0" ;;
  *) echo "unknown class: $2 (want patch, minor or breaking)" >&2; exit 1 ;;
esac
