#!/usr/bin/env bash
# Tests alert.sh against a stub gh that records its arguments.
# Run: bash .github/scripts/alert_test.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

cat > "$tmp/gh" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$GH_LOG"
if [ "$1 $2" = "issue list" ]; then printf '%s' "$GH_ISSUES"; fi
EOF
chmod +x "$tmp/gh"
export PATH="$tmp:$PATH" GH_LOG="$tmp/log"

fail=0
run() { # <name> <open issues json>
  : > "$GH_LOG"
  GH_ISSUES=$2 bash "$here/alert.sh" "skill-drift is failing" "run failed: https://example/run/1" \
    || { echo "FAIL $1: alert.sh exited non-zero"; fail=1; }
}
has() { grep -qF -- "$2" "$GH_LOG" || { echo "FAIL $1: gh never called with '$2':"; cat "$GH_LOG"; fail=1; }; }
lacks() { ! grep -qF -- "$2" "$GH_LOG" || { echo "FAIL $1: gh called with '$2':"; cat "$GH_LOG"; fail=1; }; }

run "no open issue" '[]'
has "no open issue" "label create provider-alert"
has "no open issue" "issue create --title skill-drift is failing --label provider-alert --body run failed: https://example/run/1"
lacks "no open issue" "issue comment"

run "open issue" '[{"number":7,"title":"skill-drift is failing"}]'
has "open issue" "issue comment 7 --body run failed: https://example/run/1"
lacks "open issue" "issue create"

run "only a similar title" '[{"number":8,"title":"skill-drift is failing again"}]'
has "only a similar title" "issue create --title skill-drift is failing"
lacks "only a similar title" "issue comment"

[ "$fail" = 0 ] && echo "PASS alert.sh"
exit $fail
