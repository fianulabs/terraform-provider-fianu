#!/usr/bin/env bash
# Exits 0 when the Terraform Registry lists fianulabs/fianu <version>.
# Usage: registry-has.sh <version-without-v> [tries=30] [sleep-seconds=60]
# Exits 1 after <tries> misses. A failed request counts as a miss.
# REGISTRY_URL overrides the versions endpoint.
set -euo pipefail
version=$1 tries=${2:-30} wait=${3:-60}
url=${REGISTRY_URL:-https://registry.terraform.io/v1/providers/fianulabs/fianu/versions}

for ((i = 1; i <= tries; i++)); do
  if curl -fsS "$url" | jq -e --arg v "$version" 'any(.versions[]; .version == $v)' >/dev/null; then
    exit 0
  fi
  if [ "$i" -lt "$tries" ]; then sleep "$wait"; fi
done
echo "$url does not list $version after $tries tries" >&2
exit 1
