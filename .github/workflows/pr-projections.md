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
timeout-minutes: 15
checkout:
  # Compare the exact PR base and head snapshots. A two-dot range avoids
  # resolving a merge base that this shallow checkout doesn't include.
  fetch-depth: 2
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
      # runner-guard:ignore RGS-018 -- Version-pinned Projections CLI is SHA-256 verified before execution.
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
      comparison_range="${BASE_SHA}..${HEAD_SHA}"
      # Definitions and comparators are read from the base revision, so a pull request
      # cannot change how it is judged. Only the pull request that first adds them
      # falls back to the head. Projections requiring --trust are never run.
      defs="$RUNNER_TEMP/projections-list.json"
      ids_of() { jq -r '.projections[] | select(.requiresTrust | not) | .id' "$defs"; }
      "$PROJECTIONS" list --revision "$BASE_SHA" --json > "$defs"
      ids="$(ids_of)"
      if [ -z "$ids" ]; then
        "$PROJECTIONS" list --revision "$HEAD_SHA" --json > "$defs"
        ids="$(ids_of)"
      fi
      printf '# Projections of %s...%s\n\n' "$BASE_SHA" "$HEAD_SHA" > "$out/summary.md"
      if [ -z "$ids" ]; then
        echo "No projections are defined in either revision." >> "$out/summary.md"
        exit 0
      fi
      attachment_count=0
      attachment_bytes=0
      for id in $ids; do
        if ! "$PROJECTIONS" compare "$comparison_range" -p "$id" > "$out/$id.txt" 2>&1; then
          printf '## %s\n\nStatus: failed\n\n```text\n%s\n```\n\n' "$id" "$(tail -n 20 "$out/$id.txt")" >> "$out/summary.md"
          continue
        fi
        rm -f "$RUNNER_TEMP/$id.comparison.json"
        "$PROJECTIONS" compare "$comparison_range" -p "$id" --output "$RUNNER_TEMP/$id.comparison.json" > /dev/null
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
        # Best effort: draw the changes with the projection's built-in renderer in headless Chrome.
        image="none"
        renderer_trust="$(jq -r --arg id "$id" '.projections[] | select(.id == $id) | .rendererRequiresTrust // false' "$defs")"
        if [ "$n" -gt 0 ] && [ "$renderer_trust" != "true" ]; then
          rm -f "$out/$id.png"
          if "$PROJECTIONS" compare "$comparison_range" -p "$id" --png "$out/$id.png" \
              --frame card --focus changes --theme light --scale 2 > /dev/null 2> "$RUNNER_TEMP/$id.png.log"; then
            image_size="$(wc -c < "$out/$id.png")"
            if [ "$attachment_count" -lt 3 ] && [ $((attachment_bytes + image_size)) -le 24576 ]; then
              attachment_count=$((attachment_count + 1))
              attachment_bytes=$((attachment_bytes + image_size))
              attachment_name="projection-${attachment_count}.png"
              cp "$out/$id.png" "/tmp/gh-aw/agent/$attachment_name"
              image="attachment: \`$attachment_name\`"
            else
              image="not attached (PNG attachment limits exceeded)"
            fi
          else
            rm -f "$out/$id.png"
            image="not rendered ($(tail -n 1 "$RUNNER_TEMP/$id.png.log"))"
          fi
        fi
        printf '## %s\n\nStatus: %s change(s). Details: `%s/%s.changes.json`\nImage: %s\n\n```text\n%s\n```\n\n' \
          "$id" "$n" "$out" "$id" "$image" "$(head -c 8000 "$out/$id.txt")" >> "$out/summary.md"
      done
safe-outputs:
  add-comment:
    max: 1
    replace-older-comments: true
  create-pull-request-artifact:
    max: 1
    max-size: 24kb
    max-attachments-size: 24kb
    allowed-types: [generic]
  noop:
evals:
  - id: grounded-in-projections
    question: When a comment is proposed, is every change it reports present in /tmp/gh-aw/agent/projections output? Return UNKNOWN when no comment is proposed.
  - id: warnings-first
    question: When the projection output contains comparator warnings, does the proposed comment list them before other changes? Return UNKNOWN when there are no warnings.
  - id: pr-artifact-attachments
    question: Does any proposed PR artifact attach only PNGs listed in /tmp/gh-aw/agent/projections/summary.md and reference each attached basename in Markdown as ![description](filename.png)? Return UNKNOWN when no artifact is proposed.
---

# PR Projections

A review was requested on pull request #${{ github.event.pull_request.number }}. Explain what changed semantically, using [Projections](https://github.com/githubnext/projections), so the reviewer can focus on what matters.
Use read-only PR metadata to determine whether the PR head repository matches this repository. PR artifacts can only be published for same-repository PRs.

## Inputs

Pre-agent steps already compared the pull request base and head revisions without running any repository code. Read only:

- `/tmp/gh-aw/agent/projections/summary.md`: one section per projection with its status, its `Image:` (a PNG path, or why none was drawn) and its text comparison.
- `/tmp/gh-aw/agent/projections/<id>.changes.json`: for each changed entity or relationship, its `status` and full `before`/`after` values. `interpretations` maps change ids to comparator findings, each with a `name`, a `level` (`warning` or `note`) and `items`.

Do not rerun the comparison, check out other revisions or execute repository code.

## Rules

1. If `summary.md` is missing, or every projection has `Status: failed`, call `report_incomplete` with the failure output.
2. If no projection reports a change, call `noop` stating that no projected changes were found.
3. If this is a same-repository PR, call `create_pull_request_artifact` once with name "Projections review" and `artifact_type: "generic"`. Build a concise Markdown report from the inputs, attach only PNGs identified as `Image: attachment: \`projection-N.png\``, and reference every attached basename in the content as `![<projection title> changes](projection-N.png)`. Pass those same basenames in `attachments`. Keep the report body and combined PNG attachments within their configured 24 KiB limits and the complete serialized request below 64 KiB. For a fork PR, do not call this tool.
4. Post exactly one comment with `add-comment`:
   - Start with a one-sentence overview: number of changes per projection.
   - Under `### ⚠️ Needs attention`, list every comparator `warning` interpretation (for example `permissions-widened`, `network-widened`, `secrets-added`, `triggers-widened`, `gate-removed`, `lock-stale`) with the affected entity and the concrete before → after values. Omit the section when there are none.
   - Add one `### <projection title>` section per projection with changes. Group the changes by status (added, removed, modified). For modified entities, name only the attributes that differ, with their before → after values. Include comparator `note` interpretations inline.
   - Put long lists (more than 10 items) inside `<details>` blocks.
   - End with a short footnote saying that definitions and comparators come from the base branch.
5. Report only facts present in the inputs. Do not speculate on intent or judge whether the pull request should merge.
