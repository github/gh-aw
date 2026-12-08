#!/usr/bin/env bash
# Read-only data pull for the cracktro "Instructions Janitor" slide (ij- measured rows).
# Lists pull requests the instructions-janitor workflow opened (title prefix "[instructions] ",
# author app/github-actions) and prints one JSON object on stdout: totals, monthly merged counts,
# median churn and the latest merged run.
# Usage: instructions-janitor.sh [END]   (UTC date YYYY-MM-DD, inclusive; default today)
# Env: REPO (default: the current repository, see repo.sh).
set -euo pipefail
END="${1:-$(date -u +%F)}"
. "$(dirname "${BASH_SOURCE[0]}")/../../../../.github/skills/cracktro/refresh/repo.sh" # REPO from context (env, gh, origin)

gh pr list -R "$REPO" --state all --limit 1000 \
  --search "\"[instructions]\" in:title created:<=$END" \
  --json number,title,state,author,createdAt,mergedAt,additions,deletions |
jq --arg end "$END" --arg snap "$(date -u +%F)" '
  [ .[] | select((.title | startswith("[instructions] ")) and .author.login == "app/github-actions") ] as $a
  | [ $a[] | select(.state == "MERGED") ] as $m
  | def median: sort | .[length / 2 | floor];
  {
    window: { start: ($a | map(.createdAt[:10]) | min), end: ($a | map(.createdAt[:10]) | max) },
    end: $end,
    snapshot: $snap,
    opened: ($a | length),
    merged: ($m | length),
    closed: ([ $a[] | select(.state == "CLOSED") ] | length),
    open: ([ $a[] | select(.state == "OPEN") ] | length),
    additions: ([ $m[].additions ] | add),
    deletions: ([ $m[].deletions ] | add),
    median_lines: ([ $m[] | .additions + .deletions ] | median),
    merged_per_month: ([ $m[] | .mergedAt[:7] ] | group_by(.) | map({ (.[0]): length }) | add),
    latest: ($m | max_by(.mergedAt) | { number, title, mergedAt, additions, deletions })
  }'
