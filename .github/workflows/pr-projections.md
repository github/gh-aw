---
private: true
emoji: "🔭"
name: PR Projections
description: When a review is requested on a pull request, compares Projections of the base and head revisions and posts the semantic changes as a review aid comment
on:
  pull_request:
    types: [review_requested]
    paths:
      - '.github/workflows/**'
      - '.github/projections/**'
      - 'go.mod'
permissions:
  contents: read
  pull-requests: read
  copilot-requests: write
model: router/economy
engine:
  id: pi
  model-provider: github
features:
  gh-aw-detection: true
timeout-minutes: 15
checkout:
  fetch-depth: 0
  pull-request: false
imports:
  - shared/otlp.md
  - shared/reporting.md
tools:
  cli-proxy: true
  github:
    mode: gh-proxy
    toolsets: [repos, pull_requests]
steps:
  - name: Install Projections CLI
    continue-on-error: true
    env:
      PROJECTIONS_VERSION: v0.5.0
      PROJECTIONS_SHA256: 10a70abe6e93da11cfcf962b85ef47d0c66a97b707838c57f0158e4fc46dd6c1
    run: |
      set -euo pipefail
      dir="${RUNNER_TEMP}/projections"
      mkdir -p "$dir"
      curl --fail --silent --show-error --location --retry 3 \
        --output "$dir/projections" \
        "https://github.com/githubnext/projections/releases/download/${PROJECTIONS_VERSION}/gh-projections-linux-amd64"
      echo "${PROJECTIONS_SHA256}  $dir/projections" | sha256sum -c -
      chmod +x "$dir/projections"
      "$dir/projections" --version
      echo "PROJECTIONS=$dir/projections" >> "$GITHUB_ENV"
  - name: Compare projections
    continue-on-error: true
    env:
      BASE_SHA: ${{ github.event.pull_request.base.sha }}
      HEAD_SHA: ${{ github.event.pull_request.head.sha }}
    run: |
      set -euo pipefail
      out=/tmp/gh-aw/agent/projections
      mkdir -p "$out"
      git cat-file -e "${BASE_SHA}^{commit}"
      git cat-file -e "${HEAD_SHA}^{commit}"
      # Definitions and comparators are read from the base revision, so a pull request
      # cannot change how it is judged. Only the pull request that first adds them
      # falls back to the head. Projections requiring --trust are never run.
      list() { "$PROJECTIONS" list --revision "$1" --json | jq -r '.projections[] | select(.requiresTrust | not) | .id'; }
      ids="$(list "$BASE_SHA")"
      [ -n "$ids" ] || ids="$(list "$HEAD_SHA")"
      printf '# Projections of %s...%s\n\n' "$BASE_SHA" "$HEAD_SHA" > "$out/summary.md"
      if [ -z "$ids" ]; then
        echo "No projections are defined in either revision." >> "$out/summary.md"
        exit 0
      fi
      for id in $ids; do
        if ! "$PROJECTIONS" compare "$BASE_SHA...$HEAD_SHA" -p "$id" > "$out/$id.txt" 2>&1; then
          printf '## %s\n\nStatus: failed\n\n```text\n%s\n```\n\n' "$id" "$(tail -n 20 "$out/$id.txt")" >> "$out/summary.md"
          continue
        fi
        rm -f "$RUNNER_TEMP/$id.comparison.json"
        "$PROJECTIONS" compare "$BASE_SHA...$HEAD_SHA" -p "$id" --output "$RUNNER_TEMP/$id.comparison.json" > /dev/null
        # Keep only the changed entities and relationships with their before/after values.
        jq --arg id "$id" '. as $d | {
            projection: $id,
            title: ($d.before.projection.title // $d.after.projection.title // $id),
            steps: ($d.comparison.steps // []),
            notices: ($d.notices // []),
            interpretations: ($d.comparison.metadata.agenticWorkflows.interpretations // {}),
            changes: [ ($d.comparison.changes // [])[] as $c | {
              id: $c.id, status: $c.status, collection: $c.collection,
              before: [ ($d.before.extraction[$c.collection] // [])[] | select(.id as $i | ($c.before // []) | index($i)) ],
              after:  [ ($d.after.extraction[$c.collection]  // [])[] | select(.id as $i | ($c.after  // []) | index($i)) ]
            } ]
          }' "$RUNNER_TEMP/$id.comparison.json" > "$out/$id.changes.json"
        n="$(jq '.changes | length' "$out/$id.changes.json")"
        printf '## %s\n\nStatus: %s change(s). Details: `%s/%s.changes.json`\n\n```text\n%s\n```\n\n' \
          "$id" "$n" "$out" "$id" "$(head -c 8000 "$out/$id.txt")" >> "$out/summary.md"
      done
safe-outputs:
  add-comment:
    max: 1
    replace-older-comments: true
  noop:
evals:
  - id: grounded-in-projections
    question: When a comment is proposed, is every change it reports present in /tmp/gh-aw/agent/projections output? Return UNKNOWN when no comment is proposed.
  - id: warnings-first
    question: When the projection output contains comparator warnings, does the proposed comment list them before other changes? Return UNKNOWN when there are no warnings.
---

# PR Projections

A review was requested on pull request #${{ github.event.pull_request.number }}. Explain what changed semantically, using [Projections](https://github.com/githubnext/projections), so the reviewer can focus on what matters.

## Inputs

Pre-agent steps already compared the pull request base and head revisions without running any repository code. Read only:

- `/tmp/gh-aw/agent/projections/summary.md`: one section per projection with its status and text comparison.
- `/tmp/gh-aw/agent/projections/<id>.changes.json`: for each changed entity or relationship, its `status` and full `before`/`after` values. `interpretations` maps change ids to comparator findings, each with a `name`, a `level` (`warning` or `note`) and `items`.

Do not rerun the comparison, check out other revisions or execute repository code.

## Rules

1. If `summary.md` is missing, or every projection has `Status: failed`, call `report_incomplete` with the failure output.
2. If no projection reports a change, call `noop` stating that no projected changes were found.
3. Otherwise post exactly one comment with `add-comment`:
   - Start with a one-sentence overview: number of changes per projection.
   - Under `### ⚠️ Needs attention`, list every comparator `warning` interpretation (for example `permissions-widened`, `network-widened`, `secrets-added`, `triggers-widened`, `gate-removed`, `lock-stale`) with the affected entity and the concrete before → after values. Omit the section when there are none.
   - Add one `### <projection title>` section per projection with changes. Group the changes by status (added, removed, modified). For modified entities, name only the attributes that differ, with their before → after values. Include comparator `note` interpretations inline.
   - Put long lists (more than 10 items) inside `<details>` blocks.
   - End with a short footnote saying that definitions and comparators come from the base branch.
4. Report only facts present in the inputs. Do not speculate on intent or judge whether the pull request should merge.
