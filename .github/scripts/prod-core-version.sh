#!/usr/bin/env bash
# Prints the core tag of the last successful production rollout: the console
# image tag in envs/prod/values-image.yaml at the head of the newest successful
# deploy-prod.yaml run in fianulabs/core-deploy that deployed and closed the release.
# Usage: prod-core-version.sh   (needs GH_TOKEN with contents and actions read on fianulabs/core-deploy)
set -euo pipefail
repo=fianulabs/core-deploy
err=$(mktemp)
trap 'rm -f "$err"' EXIT
die() { echo "cannot read $repo: $*" >&2; exit 1; }
call() { gh "$@" 2>"$err" || die "gh $1 $2: $(tr '\n' ' ' <"$err")"; }

# deploy-prod.yaml runs on every PR closed against main, so most runs are not
# rollouts. Only a merged qa-to-prod PR or a manual dispatch can roll out.
limit=500
runs=$(call run list -R "$repo" -w deploy-prod.yaml -s success --json databaseId,headSha,event,headBranch -L "$limit" \
  | jq -r '.[] | select(.event == "workflow_dispatch" or .headBranch == "qa-to-prod") | "\(.databaseId) \(.headSha)"')
while read -r id sha; do
  [ -n "$id" ] || continue
  jobs=$(call api "repos/$repo/actions/runs/$id/jobs?per_page=100" --paginate \
    --jq '.jobs[] | select(.name | startswith("Deploy PROD / ") or startswith("Close Fianu Release")) | "\(.name | split(" / ")[0])=\(.conclusion)"')
  # A rollout has a successful Deploy PROD job and no other outcome than success
  # or skipped (matrix legs and the promotion-check stub skip on every rollout).
  # A run that was not a promotion has no "Deploy PROD / " jobs at all.
  grep -qx 'Deploy PROD=success' <<<"$jobs" || continue
  if grep -qvxE '(Deploy PROD|Close Fianu Release)=(success|skipped)' <<<"$jobs"; then continue; fi
  # A dry run keeps the Deploy PROD job names but skips closing the release.
  grep -qx 'Close Fianu Release=success' <<<"$jobs" || continue

  tag=$(call api "repos/$repo/contents/envs/prod/values-image.yaml?ref=$sha" -H 'Accept: application/vnd.github.raw' \
    | yq '.console.service.image.tag')
  [[ $tag =~ ^v2\.[0-9]+\.[0-9]+$ ]] || die "envs/prod/values-image.yaml at $sha has console tag '$tag', want v2.X.Y"
  echo "$tag"
  exit 0
done <<<"$runs"
die "no successful Deploy PROD rollout among the last $limit successful deploy-prod.yaml runs"
