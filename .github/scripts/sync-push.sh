#!/usr/bin/env bash
# Pushes HEAD to origin sync/core unless people have committed to that branch.
# Usage: sync-push.sh <bot-login> <want>
# Force-pushes when origin has no sync/core, or when every commit on it since
# origin/main has <bot-login> as both author and committer name. Otherwise it
# comments on the sync/core PR and leaves the branch alone. Both paths exit 0.
# Run from a full-history checkout whose remote is origin.
set -euo pipefail
[ $# -eq 2 ] || { echo "usage: sync-push.sh <bot-login> <want>" >&2; exit 1; }
bot=$1 want=$2
branch=sync/core

lease=
if [ -n "$(git ls-remote --heads origin "refs/heads/$branch")" ]; then
  git fetch -q origin "+refs/heads/main:refs/remotes/origin/main" "+refs/heads/$branch:refs/remotes/origin/$branch"
  lease=$(git rev-parse "refs/remotes/origin/$branch")
  names=$(git log --format='%an%n%cn' "refs/remotes/origin/main..$lease")
  if [ -n "$names" ] && grep -qvxF -- "$bot" <<<"$names"; then
    gh pr comment "$branch" --body "Production now runs $want. This branch has commits from people, so the bot left it alone. Merge it, and the next run syncs."
    exit 0
  fi
fi
# The lease fails the push if someone pushed after the check above.
git push -q --force-with-lease="refs/heads/$branch:$lease" origin "HEAD:refs/heads/$branch"
