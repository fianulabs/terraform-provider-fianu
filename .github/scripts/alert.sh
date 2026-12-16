#!/usr/bin/env bash
# Raises a workflow failure as a GitHub issue in the current repo.
# Usage: alert.sh <title> <body>
# Comments on the open issue with exactly this title; otherwise opens one
# labelled provider-alert. Needs GH_TOKEN with issues: write.
set -euo pipefail
title=$1 body=$2

number=$(gh issue list --state open --search "\"$title\" in:title" --json number,title \
  | jq -r --arg t "$title" 'map(select(.title == $t))[0].number // empty')
if [ -n "$number" ]; then
  gh issue comment "$number" --body "$body"
else
  gh label create provider-alert --force --color B60205 --description "A provider workflow is failing"
  gh issue create --title "$title" --label provider-alert --body "$body"
fi
