#!/usr/bin/env bash
# Tests sync-push.sh with throwaway repos (a bare origin, a bot clone, a human
# clone) and a stub gh that logs its arguments.
# Run: bash .github/scripts/sync-push_test.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

cat > "$tmp/gh" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$GH_LOG"
STUB
chmod +x "$tmp/gh"
: > "$tmp/gitconfig"
export PATH="$tmp:$PATH" GH_LOG="$tmp/log" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL="$tmp/gitconfig"
bot='fianu-dev-bot[bot]'

git init -q --bare -b main "$tmp/origin.git"
git clone -q "$tmp/origin.git" "$tmp/bot" 2>/dev/null
git clone -q "$tmp/origin.git" "$tmp/human" 2>/dev/null
git -C "$tmp/bot" config user.name "$bot"
git -C "$tmp/bot" config user.email "bot@example.com"
git -C "$tmp/human" config user.name "Human"
git -C "$tmp/human" config user.email "human@example.com"
git -C "$tmp/human" commit -q --allow-empty -m init
git -C "$tmp/human" push -q origin HEAD:main

n=0
head=
bot_sync() { # Commits a fresh sync on top of origin/main, runs sync-push.sh, and sets head.
  n=$((n + 1))
  git -C "$tmp/bot" fetch -q origin
  git -C "$tmp/bot" checkout -q -B work origin/main
  echo "$n" > "$tmp/bot/go.mod"
  git -C "$tmp/bot" add go.mod
  git -C "$tmp/bot" commit -q -m "sync $n"
  : > "$GH_LOG"
  (cd "$tmp/bot" && bash "$here/sync-push.sh" "$bot" "v2.26.$n")
  head=$(git -C "$tmp/bot" rev-parse HEAD)
}
remote_sync() { git -C "$tmp/origin.git" rev-parse refs/heads/sync/core; }

fail=0
bot_sync
[ "$(remote_sync)" = "$head" ] || { echo "FAIL no branch: origin sync/core is not the bot HEAD"; fail=1; }
[ ! -s "$GH_LOG" ] || { echo "FAIL no branch: gh called: $(cat "$GH_LOG")"; fail=1; }

bot_sync
[ "$(remote_sync)" = "$head" ] || { echo "FAIL only bot commits: origin sync/core was not force-pushed"; fail=1; }
[ ! -s "$GH_LOG" ] || { echo "FAIL only bot commits: gh called: $(cat "$GH_LOG")"; fail=1; }

# People's commits on main are not commits on the branch.
git -C "$tmp/human" pull -q origin main
git -C "$tmp/human" commit -q --allow-empty -m "fix on main"
git -C "$tmp/human" push -q origin HEAD:main
bot_sync
[ "$(remote_sync)" = "$head" ] || { echo "FAIL main moved: origin sync/core was not force-pushed"; fail=1; }

git -C "$tmp/human" fetch -q origin
git -C "$tmp/human" checkout -q -B sync/core origin/sync/core
git -C "$tmp/human" commit -q --allow-empty -m "expose a new key"
git -C "$tmp/human" push -q origin sync/core
human=$(remote_sync)
bot_sync
[ "$(remote_sync)" = "$human" ] || { echo "FAIL human commit: origin sync/core changed"; fail=1; }
want="pr comment sync/core --body Production now runs v2.26.$n. This branch has commits from people, so the bot left it alone. Merge it, and the next run syncs."
grep -qxF -- "$want" "$GH_LOG" || { echo "FAIL human commit: gh log: $(cat "$GH_LOG")"; fail=1; }

[ "$fail" = 0 ] && echo "PASS sync-push.sh"
exit $fail
