#!/usr/bin/env bash
# Tests sync-stale.sh against stub gh and curl that log their arguments and
# print canned JSON from files in $STUB_DIR.
# Run: bash .github/scripts/sync-stale_test.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

cat > "$tmp/gh" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$GH_LOG"
case "$1 $2 $3 $4" in
  "run list -w core-sync.yaml"*) cat "$STUB_DIR/sync_runs" ;;
  "run list -w pipeline.yaml"*) cat "$STUB_DIR/release_runs" ;;
  "pr list"*) cat "$STUB_DIR/prs" ;;
  "api repos/{owner}/{repo}/git/matching-refs/tags/v"*) cat "$STUB_DIR/tags" ;;
  *) echo "stub gh: unexpected call: $*" >&2; exit 1 ;;
esac
STUB
cat > "$tmp/curl" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$GH_LOG"
cat "$STUB_DIR/registry"
STUB
chmod +x "$tmp/gh" "$tmp/curl"
export PATH="$tmp:$PATH" GH_LOG="$tmp/log" STUB_DIR="$tmp/data" NOW
mkdir "$STUB_DIR"
NOW=$(jq -n '"2026-12-14T12:00:00Z" | fromdateiso8601')

fresh=2026-12-14T11:00:00Z stale=2026-12-12T11:00:00Z
put() { printf '%s' "$2" > "$STUB_DIR/$1"; }
clear() {
  put sync_runs "[{\"createdAt\":\"$fresh\"}]"
  put prs '[]'
  put tags '[{"ref":"refs/tags/v0.6.0"},{"ref":"refs/tags/v0.10.0"},{"ref":"refs/tags/v0.9.0"},{"ref":"refs/tags/v0.11.0-rc.1"}]'
  put release_runs '[{"databaseId":1}]'
  put registry '{"versions":[{"version":"0.9.0"},{"version":"0.10.0"}]}'
}

fail=0
case_() { # <name> <want exit> <want stdout>
  : > "$GH_LOG"
  local code=0
  bash "$here/sync-stale.sh" >"$tmp/out" 2>"$tmp/err" || code=$?
  [ "$code" = "$2" ] || { echo "FAIL $1: exit $code, want $2; stderr: $(cat "$tmp/err")"; fail=1; }
  [ "$(cat "$tmp/out")" = "$3" ] || { echo "FAIL $1: stdout '$(cat "$tmp/out")', want '$3'"; fail=1; }
}
has() { grep -qF -- "$2" "$GH_LOG" || { echo "FAIL $1: never called with '$2': $(cat "$GH_LOG")"; fail=1; }; }

clear
case_ "all clear" 0 ""
has "all clear" "run list -w core-sync.yaml -s success -L 1"
has "all clear" "pr list --head sync/core --state open"
has "all clear" "run list -w pipeline.yaml -b v0.10.0 -s success"
has "all clear" "registry.terraform.io/v1/providers/fianulabs/fianu/versions"

clear; put prs "[{\"number\":42,\"createdAt\":\"$fresh\"}]"
case_ "young PR" 0 ""

clear; put sync_runs "[{\"createdAt\":\"$stale\"}]"
case_ "core-sync stale" 1 "no core-sync run succeeded in the last 48 hours"

clear; put sync_runs '[]'
case_ "core-sync never succeeded" 1 "no core-sync run succeeded in the last 48 hours"

clear; put prs "[{\"number\":42,\"createdAt\":\"$stale\"}]"
case_ "old PR" 1 "sync/core PR #42 has been open for more than 48 hours"

clear; put release_runs '[]'
case_ "release failed" 1 "v0.10.0 has no successful release run"

clear; put registry '{"versions":[{"version":"0.9.0"}]}'
case_ "not on the Registry" 1 "the Terraform Registry does not list v0.10.0"

clear; put sync_runs '[]'; put release_runs '[]'
case_ "two reasons" 1 "no core-sync run succeeded in the last 48 hours
v0.10.0 has no successful release run"

[ "$fail" = 0 ] && echo "PASS sync-stale.sh"
exit $fail
