#!/usr/bin/env bash
# Read-only: recompute the measured strip of the cracktro "Chaos PR Bundle Fuzzer" slide.
# Usage: chaos-pr-bundle-fuzzer.sh [SNAPSHOT_DATE]   (default: today, UTC). Needs gh and jq. Prints JSON.
# PR titles are untrusted: they are read only by the jq strategy regexes below and never emitted.
# The output holds numbers, dates and fixed strategy keys only.
set -euo pipefail
. "$(dirname "${BASH_SOURCE[0]}")/../../../../.github/skills/cracktro/refresh/repo.sh" # REPO from context (env, gh, origin)
END="${1:-$(date -u +%F)}"
WF="chaos-pr-bundle-fuzzer.lock.yml"
# Merge date of the PR that cut the cadence from every 4 hours to every 7 days.
WEEKLY="${WEEKLY:-2026-06-02T02:00:01Z}"

# 1. Test PRs: title prefix "[chaos-test]" and a chaos/ branch (the search also matches a triage PR).
# Do not request `commits`: with --limit 1000 it exceeds the GraphQL node limit.
prs=$(gh pr list -R "$REPO" --state all --limit 1000 \
  --search "\"[chaos-test]\" in:title created:<=$END" \
  --json number,title,state,createdAt,closedAt,mergedAt,headRefName,additions,deletions,changedFiles |
  jq --arg end "$END" '[.[] | select(.title | startswith("[chaos-test]")) | select(.headRefName | startswith("chaos/")) | select(.createdAt[0:10] <= $end)] | sort_by(.createdAt)')

# 2. Runs of the compiled workflow, up to the snapshot date.
runs=$(gh run list -R "$REPO" --workflow "$WF" --limit 1000 --json conclusion,createdAt |
  jq --arg end "$END" '[.[] | select(.createdAt[0:10] <= $end)]')

jq -n --arg end "$END" --arg weekly "$WEEKLY" --argjson p "$prs" --argjson runs "$runs" '
  def median: sort | if length == 0 then null elif length % 2 == 1 then .[length / 2 | floor] else (.[length / 2 - 1] + .[length / 2]) / 2 end;
  def text: (.title + " " + .headRefName);
  # One PR can name several strategies ("staged-subset+amend"), so the tallies overlap.
  def tally(r): [ $p[] | select(text | test(r; "i")) ] | length;
  ($p[0].createdAt[0:10]) as $start
  | {
      snapshot: $end,
      window: [$start, ($p[-1].createdAt[0:10])],
      days: ((((($p[-1].createdAt[0:10]) + "T00:00:00Z") | fromdateiso8601) - (($start + "T00:00:00Z") | fromdateiso8601)) / 86400 | floor),
      prs: ($p | length),
      merged: ($p | map(select(.mergedAt)) | length),
      open: ($p | map(select(.state == "OPEN")) | length),
      every4h: ($p | map(select(.createdAt < $weekly)) | length),
      weekly: ($p | map(select(.createdAt >= $weekly)) | length),
      medianFiles: ($p | map(.changedFiles) | median),
      medianLines: ($p | map(.additions + .deletions) | median),
      strategies: {
        "amend": tally("amend"),
        "staged subset": tally("staged"),
        "two commits": tally("two[- ]?commits?|2[- ]commits"),
        "line endings": tally("line[- ]?ending|crlf|eol"),
        "rename": tally("rename"),
        "single commit": tally("single[- ]?commit"),
        "diverged history": tally("diverg|reconcil|rebase"),
        "octopus merge": tally("octopus"),
        "merge commit": tally("multi[- ]?parent|merge[- ]?commit|merge bundle")
      },
      unclassified: ([ $p[] | select(text | test("amend|staged|two[- ]?commits?|2[- ]commits|line[- ]?ending|crlf|eol|rename|single[- ]?commit|diverg|reconcil|rebase|octopus|multi[- ]?parent|merge"; "i") | not) ] | length),
      byMonth: ($p | group_by(.createdAt[0:7]) | map({key: .[0].createdAt[0:7], value: length}) | from_entries),
      runs: {
        total: ($runs | length),
        success: ($runs | map(select(.conclusion == "success")) | length)
      }
    }'
