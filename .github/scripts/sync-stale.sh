#!/usr/bin/env bash
# Prints one reason per line why the provider may be behind production core,
# and exits 1 when it finds any. Exits 0 with no output when all is well.
# Usage: sync-stale.sh   (in a checkout of the provider repo, or with GH_REPO set)
# NOW (Unix seconds) overrides the clock.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
now=${NOW:-$(date +%s)}
limit=$((48 * 3600))
reasons=
add() { reasons="$reasons$1"$'\n'; }

synced=$(gh run list -w core-sync.yaml -s success -L 1 --json createdAt | jq -r '.[0].createdAt // empty | fromdateiso8601')
if [ $((now - ${synced:-0})) -gt "$limit" ]; then add "no core-sync run succeeded in the last 48 hours"; fi

pr=$(gh pr list --head sync/core --state open --json number,createdAt \
  | jq -r --argjson now "$now" --argjson limit "$limit" '.[] | select($now - (.createdAt | fromdateiso8601) > $limit) | .number')
if [ -n "$pr" ]; then add "sync/core PR #$pr has been open for more than 48 hours"; fi

tag=$(gh api 'repos/{owner}/{repo}/git/matching-refs/tags/v' --paginate \
  | jq -r '.[].ref | ltrimstr("refs/tags/") | select(test("^v[0-9]+\\.[0-9]+\\.[0-9]+$"))' | sort -V | tail -n 1)
if [ -z "$tag" ]; then
  add "no vX.Y.Z tag exists"
else
  released=$(gh run list -w pipeline.yaml -b "$tag" -s success -L 1 --json databaseId | jq length)
  if [ "$released" = 0 ]; then add "$tag has no successful release run"; fi
  if ! bash "$here/registry-has.sh" "${tag#v}" 1 0; then add "the Terraform Registry does not list $tag"; fi
fi

printf '%s' "$reasons"
[ -z "$reasons" ]
