---
private: true
emoji: "✂️"
name: "Ponytail Reviewer"
description: Reviews pull requests for unnecessary complexity using Ponytail
on:
  pull_request:
    types: [ready_for_review]
    paths-ignore:
      - '*.md'
      - 'docs/**'
      - '.changeset/**'
  slash_command:
    strategy: centralized
    name: [ponytail, review]
    events: [pull_request_comment, pull_request_review_comment]
model: router/economy
engine:
  id: codex
  model-provider: github
permissions:
  contents: read
  pull-requests: read
  copilot-requests: write
tools:
  cli-proxy: true
  github:
    mode: gh-proxy
features:
  gh-aw-detection: true
imports:
  - shared/reporting.md
  - uses: shared/pr-review-base.md
    with:
      min-integrity: approved
  - shared/otlp.md
  - shared/pr-diff-data-fetch.md
skills:
  - DietrichGebert/ponytail/skills/ponytail-review@96608e078b2d5ea607c5c3b8b5a54d1c1fba6846
cache:
  key: pr-prefetch-v2-${{ github.event.pull_request.number || github.event.issue.number || (fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_type == 'pull_request' && fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_number) }}-${{ github.event.pull_request.head.sha || 'unknown' }}-${{ github.run_id }}-${{ github.run_attempt }}
  path: /tmp/gh-aw/agent
  restore-keys:
    - pr-prefetch-v2-${{ github.event.pull_request.number || github.event.issue.number || (fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_type == 'pull_request' && fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_number) }}-${{ github.event.pull_request.head.sha && format('{0}-', github.event.pull_request.head.sha) || '' }}
pre-agent-steps:
  - name: Prepare complete review diff
    env:
      GH_TOKEN: ${{ github.token }}
      PR_NUMBER: ${{ github.event.issue.number || github.event.pull_request.number || (fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_type == 'pull_request' && fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_number) }}
      PR_HEAD_SHA: ${{ github.event.pull_request.head.sha }}
    run: |
      set -uo pipefail
      mkdir -p /tmp/gh-aw/agent
      rm -f /tmp/gh-aw/agent/ponytail-diff.patch /tmp/gh-aw/agent/ponytail-diff-unavailable.txt
      if [[ ! "$PR_NUMBER" =~ ^[0-9]+$ ]] || \
         ! PR_REFS=$(gh pr view "$PR_NUMBER" --json baseRefOid,headRefOid) || \
         ! BASE_SHA=$(jq -er '.baseRefOid' <<< "$PR_REFS") || \
         ! HEAD_SHA=$(jq -er '.headRefOid' <<< "$PR_REFS") || \
         { [ -n "$PR_HEAD_SHA" ] && [ "$PR_HEAD_SHA" != "$HEAD_SHA" ]; } || \
         [ "$(git rev-parse HEAD)" != "$HEAD_SHA" ]; then
        echo "PR refs or checkout are unavailable or stale" > /tmp/gh-aw/agent/ponytail-diff-unavailable.txt
        exit 0
      fi
      if ! git diff --no-ext-diff --no-color "$BASE_SHA...$HEAD_SHA" -- . \
        ':(exclude,glob)**/*.lock.yml' ':(exclude,glob).changeset/**' \
        ':(exclude,glob)**/generated/**' ':(exclude,glob)**/dist/**' ':(exclude,glob)**/build/**' \
        ':(exclude).github/aw/actions-lock.json' \
        > /tmp/gh-aw/agent/ponytail-diff.patch; then
        echo "PR diff is unavailable from local base history" > /tmp/gh-aw/agent/ponytail-diff-unavailable.txt
      elif [ "$(wc -l < /tmp/gh-aw/agent/ponytail-diff.patch)" -gt 2000 ]; then
        echo "PR diff exceeds the 2000-line review limit" > /tmp/gh-aw/agent/ponytail-diff-unavailable.txt
      elif ! FINAL_HEAD_SHA=$(gh pr view "$PR_NUMBER" --json headRefOid --jq '.headRefOid') || \
           [ "$FINAL_HEAD_SHA" != "$HEAD_SHA" ]; then
        echo "PR head changed or became unavailable while preparing the diff" > /tmp/gh-aw/agent/ponytail-diff-unavailable.txt
      fi
      if [ -f /tmp/gh-aw/agent/ponytail-diff-unavailable.txt ]; then
        rm -f /tmp/gh-aw/agent/ponytail-diff.patch
      fi
safe-outputs:
  create-pull-request-review-comment:
    max: 10
  submit-pull-request-review:
    max: 1
    allowed-events: [COMMENT]
timeout-minutes: 10
evals:
  - id: complexity-only-findings
    question: Are proposed inline findings limited to unnecessary complexity on changed, non-generated lines? Return UNKNOWN when no inline findings are proposed.
  - id: existing-comments-respected
    question: Do proposed findings avoid duplicating the pre-fetched review comments? Return UNKNOWN when no findings are proposed or prior comments are unavailable.
  - id: lean-noop
    question: When the review finds nothing to cut, does the agent request noop with 'Lean already. Ship.'? Return UNKNOWN when simplification findings exist.
---

# Ponytail Reviewer

Review the pull request exclusively for unnecessary complexity and over-engineering by applying the installed `ponytail-review` skill.

## Context

- Repository: `${{ github.repository }}`
- Pull request: `#${{ github.event.issue.number || github.event.pull_request.number }}`

## Process

1. If `/tmp/gh-aw/agent/ponytail-diff-unavailable.txt` exists, call `report_incomplete` with its reason and stop. If metadata or `/tmp/gh-aw/agent/ponytail-diff.patch` is missing, call `report_incomplete` and stop. If the diff is empty, call `noop` with `Lean already. Ship.` and stop.
2. Read `/tmp/gh-aw/agent/pr-meta.json`, `/tmp/gh-aw/agent/ponytail-diff.patch`, and `/tmp/gh-aw/agent/pr-review-comments.json`. Do not fetch the pull request again.
3. Locate and read the installed `ponytail-review` skill's `SKILL.md`, then follow it exactly.
4. Review changed lines only. Skip generated files, lock files, correctness bugs, security issues, and performance issues.
5. Avoid duplicating existing review comments.
6. For each high-signal finding, add one inline `create-pull-request-review-comment` using Ponytail's one-line format. Limit the review to the 10 most impactful opportunities.
7. If findings exist, submit one `COMMENT` review whose body ends with the skill's required net-lines metric.
8. If nothing should be cut, call `noop` with `Lean already. Ship.` and stop.