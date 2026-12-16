#!/usr/bin/env bash
# Tests registry-has.sh against a local python3 http.server.
# Run: bash .github/scripts/registry-has_test.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
server=
trap 'if [ -n "$server" ]; then kill "$server" 2>/dev/null; wait "$server" 2>/dev/null || true; fi; rm -rf "$tmp"' EXIT

mkdir "$tmp/www"
printf '%s' '{"id":"fianulabs/fianu","versions":[{"version":"0.6.0"},{"version":"0.7.0"}]}' > "$tmp/www/versions"
port=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
python3 -m http.server --bind 127.0.0.1 --directory "$tmp/www" "$port" >/dev/null 2>&1 &
server=$!
export REGISTRY_URL="http://127.0.0.1:$port/versions"
for _ in $(seq 50); do curl -fsS "$REGISTRY_URL" >/dev/null 2>&1 && break; sleep 0.1; done

fail=0
bash "$here/registry-has.sh" 0.7.0 2 0 || { echo "FAIL listed version: exited non-zero"; fail=1; }
if bash "$here/registry-has.sh" 0.7.1 2 0 2>"$tmp/err"; then echo "FAIL missing version: exited 0"; fail=1; fi
grep -qF "does not list 0.7.1 after 2 tries" "$tmp/err" || { echo "FAIL missing version: stderr:"; cat "$tmp/err"; fail=1; }
if bash "$here/registry-has.sh" 0.7 1 0 2>/dev/null; then echo "FAIL prefix version: exited 0"; fail=1; fi
if REGISTRY_URL="http://127.0.0.1:$port/nope" bash "$here/registry-has.sh" 0.7.0 2 0 2>/dev/null; then
  echo "FAIL unreachable endpoint: exited 0"; fail=1
fi

[ "$fail" = 0 ] && echo "PASS registry-has.sh"
exit $fail
