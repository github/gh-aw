#!/usr/bin/env bash
# Read-only: prints the go-fan.md git lineage used by the cracktro "Workflows evolve. Runs select." slide as JSON.
# Usage: workflows-evolve-runs-select.sh [YYYY-MM-DD]   (snapshot day, UTC; default today)
set -euo pipefail
snapshot="${1:-$(date -u +%F)}"
ref="origin/main"
file=".github/workflows/go-fan.md"
commit="$(git rev-list -1 --first-parent --before="${snapshot}T23:59:59Z" "$ref")"
git log --follow --format='%cd%x09%s' --date=short "$commit" -- "$file" |
  jq -R -s --arg snapshot "$snapshot" --arg ref "$ref" --arg commit "$commit" --arg file "$file" '
    [split("\n")[] | select(length > 0) | split("\t") | {date: .[0], subject: (.[1] | sub(" \\(#[0-9]+\\)$"; ""))}] | reverse as $c
    | { snapshot: $snapshot, ref: $ref, commit: $commit, file: $file,
        total: ($c | length), first: $c[0].date, last: $c[-1].date, commits: $c }'
