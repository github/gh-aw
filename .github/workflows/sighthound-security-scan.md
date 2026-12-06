---
private: true
emoji: "🛡️"
name: Sighthound Security Scan
description: Daily security scan using Sighthound; runs agent only when actionable findings are detected and opens one issue with the top violations
on:
  schedule: daily on weekdays
  workflow_dispatch:
permissions:
  contents: read
  issues: read
  actions: read
  copilot-requests: write
model: router/economy
engine:
  id: codex
  model-provider: github
strict: true
if: needs.sighthound_scan.outputs.actionable_findings_detected == 'true'
jobs:
  sighthound_scan:
    runs-on: ubuntu-latest
    permissions:
      contents: read
    env:
      SCAN_ROOT: /tmp/gh-aw/sighthound/repo
    outputs:
      findings_detected: ${{ steps.scan.outputs.findings_detected }}
      findings_count: ${{ steps.scan.outputs.findings_count }}
      actionable_findings_detected: ${{ steps.prefilter.outputs.actionable_findings_detected }}
      artifact_name: ${{ steps.artifact_name.outputs.value }}
    steps:
      - name: Checkout repository
        uses: actions/checkout@v7.0.1
        with:
          persist-credentials: false

      - name: Restore Sighthound binary cache
        id: cache-sighthound
        uses: actions/cache@v6.1.0
        with:
          path: ~/.cargo/bin/sighthound
          key: sighthound-${{ runner.os }}-v1
          # Bump the 'v1' suffix in the key above to force a rebuild
          # (e.g., when a newer Sighthound release is needed).
          restore-keys: sighthound-${{ runner.os }}-

      - name: Add cargo bin to PATH
        run: echo "$HOME/.cargo/bin" >> "$GITHUB_PATH"

      - name: Install Sighthound
        if: steps.cache-sighthound.outputs.cache-hit != 'true'
        run: |
          cargo install --locked --git https://github.com/Corgea/Sighthound --bin sighthound
          sighthound --help >/dev/null

      - name: Prepare clean scan root
        run: |
          set -euo pipefail
          rm -rf "$SCAN_ROOT"
          mkdir -p "$SCAN_ROOT"
          git archive --format=tar HEAD | tar -xf - -C "$SCAN_ROOT"

      - name: Run Sighthound scan
        id: scan
        run: |
          set -euo pipefail
          RESULTS_DIR="/tmp/gh-aw/agent/sighthound"
          RESULTS_JSON="$RESULTS_DIR/results.json"
          mkdir -p "$RESULTS_DIR"

          set +e
          sighthound --output-format json "$SCAN_ROOT" > "$RESULTS_JSON"
          SCAN_EXIT=$?
          set -e

          if [ ! -s "$RESULTS_JSON" ]; then
            echo "[]" > "$RESULTS_JSON"
          fi

          FINDINGS_COUNT="$(jq 'if type=="array" then length else 0 end' "$RESULTS_JSON" 2>/dev/null || echo 0)"
          echo "findings_count=$FINDINGS_COUNT" >> "$GITHUB_OUTPUT"

          if [ "$SCAN_EXIT" -ne 0 ] && [ "$FINDINGS_COUNT" -eq 0 ]; then
            echo "::error::Sighthound failed with exit code $SCAN_EXIT before producing any findings."
            exit "$SCAN_EXIT"
          fi

          if [ "$FINDINGS_COUNT" -gt 0 ]; then
            echo "findings_detected=true" >> "$GITHUB_OUTPUT"
          else
            echo "findings_detected=false" >> "$GITHUB_OUTPUT"
          fi

          {
            echo "# Sighthound scan summary"
            echo ""
            echo "- Exit code: $SCAN_EXIT"
            echo "- Scan root: $SCAN_ROOT"
            echo "- Findings count: $FINDINGS_COUNT"
          } > "$RESULTS_DIR/summary.md"

      - name: Pre-filter findings
        id: prefilter
        run: |
          set -euo pipefail
          RESULTS_JSON="/tmp/gh-aw/agent/sighthound/results.json"
          ACTIONABLE_JSON="/tmp/gh-aw/agent/sighthound/actionable.json"

          # Remove findings whose file path is under a known test-only directory.
          # Sighthound uses a 'file' field for the path; fall back to 'path' if absent.
          jq '[.[] | select(
            ((.file // .path // "") | test("testdata/|/testdata$|_test\\.go")) | not
          )]' "$RESULTS_JSON" > "$ACTIONABLE_JSON"

          ACTIONABLE_COUNT="$(jq 'length' "$ACTIONABLE_JSON" 2>/dev/null || echo 0)"
          echo "actionable_count=$ACTIONABLE_COUNT" >> "$GITHUB_OUTPUT"
          if [ "$ACTIONABLE_COUNT" -gt 0 ]; then
            echo "actionable_findings_detected=true" >> "$GITHUB_OUTPUT"
          else
            echo "actionable_findings_detected=false" >> "$GITHUB_OUTPUT"
          fi
          echo "Pre-filter: $(jq 'length' "$RESULTS_JSON") total → $ACTIONABLE_COUNT potentially actionable"

      - name: Compute artifact name
        id: artifact_name
        run: |
          echo "value=sighthound-results-${{ github.run_id }}" >> "$GITHUB_OUTPUT"

      - name: Upload Sighthound results artifact
        uses: actions/upload-artifact@v7.0.2
        with:
          name: ${{ steps.artifact_name.outputs.value }}
          path: /tmp/gh-aw/agent/sighthound
          if-no-files-found: error
          retention-days: 7

steps:
  - name: Download Sighthound artifact
    uses: actions/download-artifact@v8.0.2
    with:
      name: ${{ needs.sighthound_scan.outputs.artifact_name }}
      path: /tmp/gh-aw/agent/sighthound

tools:
  work-queue:
    worker: true
    require-assignment: true
    schedule-pool: daily
  bash: false
  cli-proxy: false
mcp-scripts:
  read-sighthound-findings:
    description: Read the five highest-severity pre-filtered Sighthound findings.
    run: |
      jq -c '
        def rank:
          if type != "string" then error("Missing finding severity")
          else ascii_downcase |
            if . == "critical" then 5
            elif . == "high" then 4
            elif . == "medium" then 3
            elif . == "low" then 2
            elif . == "info" or . == "informational" then 1
            else error("Unknown finding severity")
            end
          end;
        def text($limit):
          if type == "string" then
            .[0:$limit] as $prefix
            | ($prefix | explode
               | reduce .[] as $codepoint
                   ({bytes: 0, chars: 0};
                    ($codepoint | [.] | implode | utf8bytelength) as $size
                    | if .bytes + $size <= $limit then
                        {bytes: (.bytes + $size), chars: (.chars + 1)}
                      else .
                      end)
               | .chars) as $length
            | $prefix[:$length]
          else null
          end;
        sort_by(-(.severity | rank))[:5] | map({
          file: ((.file // .path) | text(4096)),
          line: (if (.line | type) == "number" then .line else null end),
          severity: (.severity | text(64)),
          finding_type: (.finding_type | text(512)),
          cwe_id: (.cwe_id | text(128)),
          description: (.description | text(4096)),
          snippet: (.snippet | text(2048))
        })
      ' /tmp/gh-aw/agent/sighthound/actionable.json
  read-sighthound-summary:
    description: Read the Sighthound scan summary.
    run: cat /tmp/gh-aw/agent/sighthound/summary.md
safe-outputs:
  create-issue:
    expires: 2d
    max: 1
    labels: [security, sighthound, cookie, "backlog:security"]
    close-older-issues: true
    title-prefix: "[sighthound] "
  noop:
imports:
  - shared/reporting.md
---

# Sighthound Security Scan Triage

The `sighthound_scan` job ran Sighthound and pre-filtered findings. Read the inputs:
- `read-sighthound-findings` — compact details for the five highest-severity findings outside test/testdata paths; long fields are truncated
- `/tmp/gh-aw/agent/sighthound/summary.md` — scan summary

## Task

1. Call `mcp__mcpscripts__read-sighthound-findings` and `mcp__mcpscripts__read-sighthound-summary` to read the scan inputs. GitHub-backed Codex has no shell tool; use these file-specific MCP tools instead.
2. Use the returned highest-severity findings. If there are no findings, call `noop`.
3. Call `create_issue` with:
   - title: `Security findings in ${{ github.repository }}`
   - body: concise summary listing the selected findings with file path, severity, and remediation guidance for each.

Keep the issue body concise. Only report findings returned by `read-sighthound-findings`.
