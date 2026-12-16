#!/usr/bin/env bash
# Tests sync-check-patch.sh against patches staged in a scratch repo.
# Run: bash .github/scripts/sync-check-patch_test.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/repo" && cd "$tmp/repo"
git init -q && git config user.email t@t && git config user.name t
mkdir -p internal docs schema
cat > go.mod <<'EOF'
module example.com/p

go 1.26.3

require (
	github.com/fianulabs/core/v2 v2.24.29
	google.golang.org/grpc v1.70.0
)
EOF
echo 'x' > go.sum; echo 'package p' > internal/a.go; echo '{}' > schema/provider.json; echo '# r' > docs/r.md
git add -A && git commit -qm base

fail=0
case_() { # <name> <want exit> <want stdout> <want stderr substring> [want version]
  local code=0
  bash "$here/sync-check-patch.sh" "${5:-v2.26.31}" >"$tmp/out" 2>"$tmp/err" || code=$?
  [ "$code" = "$2" ] || { echo "FAIL $1: exit $code, want $2; stderr: $(cat "$tmp/err")"; fail=1; }
  [ "$(cat "$tmp/out")" = "$3" ] || { echo "FAIL $1: stdout '$(cat "$tmp/out")', want '$3'"; fail=1; }
  [ -z "$4" ] || grep -qF -- "$4" "$tmp/err" || { echo "FAIL $1: stderr lacks '$4': $(cat "$tmp/err")"; fail=1; }
  git reset -q --hard
}

sed -i.bak -e 's/core\/v2 v2.24.29/core\/v2 v2.26.31/' -e 's/^go 1.26.3/go 1.26.11/' go.mod && rm go.mod.bak
echo 'y' >> go.sum; echo '{"a":1}' > schema/provider.json; echo '# new' > docs/new.md
git add -A
case_ "core pin, go line, schema and docs only" 0 auto ""

sed -i.bak -e 's/core\/v2 v2.24.29/core\/v2 v2.26.31/' -e 's/^go 1.26.3/go 1.26.11/' go.mod && rm go.mod.bak
printf '\ntoolchain go1.26.12\n' >> go.mod; git add -A
case_ "core pin with a toolchain line" 0 auto ""

sed -i.bak -e 's/core\/v2 v2.24.29/core\/v2 v2.26.31/' -e 's/grpc v1.70.0/grpc v1.99.0/' go.mod && rm go.mod.bak
printf '// \000\n' >> go.mod; git add -A
case_ "NUL byte hides go.mod changes" 1 "" "go.mod holds a NUL byte"

printf '\000' >> docs/r.md; git add -A
case_ "NUL byte in a docs file" 1 "" "docs/r.md holds a NUL byte"

sed -i.bak 's/grpc v1.70.0/grpc v1.75.0/' go.mod && rm go.mod.bak; git add -A
case_ "another module upgraded" 0 review ""

sed -i.bak -e 's/core\/v2 v2.24.29/core\/v2 v2.26.31/' go.mod && rm go.mod.bak; git add -A
case_ "core at a version other than want" 0 review "" v2.26.30

sed -i.bak -e 's/core\/v2 v2.24.29/core\/v2 v2.26.311/' go.mod && rm go.mod.bak; git add -A
case_ "core at a longer version than want" 0 review ""

case_ "want is not a version" 1 "" "is not v2.X.Y" "v2.26.31 x"

printf '\nreplace github.com/fianulabs/core/v2 => example.com/evil v1.0.0\n' >> go.mod; git add -A
case_ "replace directive" 1 "" "adds a replace directive"

echo 'package p // changed' > internal/a.go; git add -A
case_ "file outside the allowlist" 1 "" "internal/a.go"

git mv internal/a.go docs/a.go
case_ "rename out of internal" 1 "" "internal/a.go"

chmod +x docs/r.md; git add -A
case_ "mode change" 1 "" "file mode"

ln -s ../internal/a.go docs/link.md; git add -A
case_ "symlink" 1 "" "file mode"

[ "$fail" = 0 ] && echo "PASS sync-check-patch.sh"
exit $fail
