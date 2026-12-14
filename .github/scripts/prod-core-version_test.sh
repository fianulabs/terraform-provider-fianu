#!/usr/bin/env bash
# Tests prod-core-version.sh against a stub gh that logs its arguments and
# serves canned runs, jobs and values files from $GH_DIR.
# Run: bash .github/scripts/prod-core-version_test.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

cat > "$tmp/gh" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$GH_LOG"
if [ -n "${GH_FAIL:-}" ]; then echo "HTTP 403: Resource not accessible by integration" >&2; exit 1; fi
case "$1 $2" in
  "run list") cat "$GH_DIR/runs.json" ;;
  "api "*/jobs*)
    id=${2#repos/fianulabs/core-deploy/actions/runs/}; id=${id%%/*}
    q=; while [ $# -gt 0 ]; do if [ "$1" = --jq ]; then q=$2; fi; shift; done
    jq -r "$q" "$GH_DIR/jobs-$id.json" ;;
  "api "*/contents/*) cat "$GH_DIR/values-${2##*ref=}.yaml" ;;
  *) echo "stub gh: unexpected call: $*" >&2; exit 1 ;;
esac
STUB
chmod +x "$tmp/gh"
export PATH="$tmp:$PATH" GH_LOG="$tmp/log" GH_DIR="$tmp/data"
mkdir "$GH_DIR"

jobs() { # <run id> <name=conclusion>...
  local id=$1; shift
  printf '%s\n' "$@" | jq -R 'split("=") | {name: .[0], conclusion: .[1]}' | jq -s '{total_count: length, jobs: .}' > "$GH_DIR/jobs-$id.json"
}
values() { printf 'console:\n  service:\n    image:\n      repository: console\n      tag: %s\n' "$2" > "$GH_DIR/values-$1.yaml"; }
runs() { printf '%s\n' "$@" | jq -R 'split(" ") | {databaseId: (.[0] | tonumber), headSha: .[1]}' | jq -s . > "$GH_DIR/runs.json"; }

# A promotion: some Deploy PROD jobs skip on every rollout.
jobs 300 "Package Charts / Package Core=success" "Deploy PROD / Check Promotion PR=success" \
  "Deploy PROD / Skipped (Promotion PR)=skipped" "Deploy PROD / Deploy Dependencies [\${{ matrix.cloud }}]=skipped" \
  "Deploy PROD / Deploy Core [0] gke=success" "Deploy PROD / Deploy Core [0] aks=success"
values sha300 v2.26.31
# Not a promotion: the reusable workflow is skipped as a whole.
jobs 400 "Deployment Summary=success" "Deploy PROD=skipped" "Package Charts=skipped"
values sha400 v2.99.0
# A promotion whose rollout failed.
jobs 500 "Deploy PROD / Check Promotion PR=success" "Deploy PROD / Deploy Core [0] gke=failure" "Deploy PROD / Deploy Core [0] aks=success"
values sha500 v2.27.0
# A promotion whose values file holds a floating tag.
jobs 600 "Deploy PROD / Check Promotion PR=success" "Deploy PROD / Deploy Core [0] gke=success"
values sha600 latest

fail=0
case_() { # <name> <want exit> <want stdout> <want stderr substring> [GH_FAIL]
  : > "$GH_LOG"
  local code=0
  GH_FAIL=${5:-} bash "$here/prod-core-version.sh" >"$tmp/out" 2>"$tmp/err" || code=$?
  [ "$code" = "$2" ] || { echo "FAIL $1: exit $code, want $2; stderr: $(cat "$tmp/err")"; fail=1; }
  [ "$(cat "$tmp/out")" = "$3" ] || { echo "FAIL $1: stdout '$(cat "$tmp/out")', want '$3'"; fail=1; }
  [ -z "$4" ] || grep -qF -- "$4" "$tmp/err" || { echo "FAIL $1: stderr lacks '$4': $(cat "$tmp/err")"; fail=1; }
}

runs "300 sha300" "400 sha400"
case_ "newest run rolled out" 0 v2.26.31 ""
grep -qF -- "run list -R fianulabs/core-deploy -w deploy-prod.yaml -s success --json databaseId,headSha -L 50" "$GH_LOG" \
  || { echo "FAIL newest run rolled out: run list args: $(cat "$GH_LOG")"; fail=1; }
grep -qF -- "repos/fianulabs/core-deploy/contents/envs/prod/values-image.yaml?ref=sha300" "$GH_LOG" \
  || { echo "FAIL newest run rolled out: values read: $(cat "$GH_LOG")"; fail=1; }

runs "400 sha400" "300 sha300"
case_ "newest run was not a promotion" 0 v2.26.31 ""

runs "500 sha500" "400 sha400" "300 sha300"
case_ "newest rollout failed" 0 v2.26.31 ""

runs "300 sha300"
case_ "gh fails" 1 "" "cannot read fianulabs/core-deploy: gh run list: HTTP 403" 1

runs "600 sha600" "300 sha300"
case_ "tag is latest" 1 "" "has console tag 'latest'"

runs "400 sha400" "500 sha500"
case_ "no rollout" 1 "" "cannot read fianulabs/core-deploy: no successful Deploy PROD rollout"

echo '[]' > "$GH_DIR/runs.json"
case_ "no runs" 1 "" "no successful Deploy PROD rollout"

[ "$fail" = 0 ] && echo "PASS prod-core-version.sh"
exit $fail
