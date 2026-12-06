---
cache:
  key: pr-prefetch-v2-${{ github.event.pull_request.number || github.event.issue.number || (fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_type == 'pull_request' && fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_number) }}-${{ github.event.pull_request.head.sha || 'unknown' }}-${{ github.run_id }}-${{ github.run_attempt }}
  path: /tmp/gh-aw/agent
  restore-keys:
  - pr-prefetch-v2-${{ github.event.pull_request.number || github.event.issue.number || (fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_type == 'pull_request' && fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_number) }}-${{ github.event.pull_request.head.sha && format('{0}-', github.event.pull_request.head.sha) || '' }}
description: Reviews pull requests using Matt Pocock's engineering skills to provide targeted, high-quality improvement suggestions based on the type of changes
emoji: 🔍
model: router/economy
engine:
  id: pi
  model-provider: github
features:
  gh-aw-detection: true
max-tool-denials: 5

network:
  allowed: [defaults, go]

imports:
- uses: shared/pr-review-base.md
  with:
    min-integrity: approved
- shared/otlp.md
- shared/pr-diff-data-fetch.md
- shared/reporting.md
max-daily-ai-credits: 10000
"on":
  pull_request:
    paths-ignore:
    - "*.md"
    - docs/**
    - .changeset/**
    - scratchpad/**
    types:
    - ready_for_review
  slash_command:
    events:
    - pull_request_comment
    - pull_request_review_comment
    name: [matt, review]
    strategy: centralized
permissions:
  contents: read
  copilot-requests: write
  pull-requests: read
private: true
safe-outputs:
  request-continuation:
    max: 1
  add-comment:
    hide-older-comments: true
    max: 1
  create-pull-request-review-comment:
    max: 10
  mentions:
    allowed:
    - "@copilot"
  messages:
    footer: "> 🧠 *Reviewed using Matt Pocock's skills by [{workflow_name}]({run_url})*{ai_credits_suffix}{history_link}"
    run-failure: 🧠 [{workflow_name}]({run_url}) {status} during the skills-based review.
    run-started: 🧠 [{workflow_name}]({run_url}) is reviewing this {event_type} using Matt Pocock's engineering skills...
    run-success: 🧠 [{workflow_name}]({run_url}) has completed the skills-based review. ✅
  submit-pull-request-review:
    max: 1
skills:
- mattpocock/skills/diagnosing-bugs@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d
- mattpocock/skills/tdd@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d
- mattpocock/skills/improve-codebase-architecture@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d
- mattpocock/skills/grill-with-docs@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d
- mattpocock/skills/codebase-design@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d
# Raised from 15m: skill-driven PR reviews on larger diffs were hitting the
# engine step's hard timeout mid-review (not a hang) - see #66819.
timeout-minutes: 30
tools:
  cli-proxy: true
  github:
    mode: gh-proxy
---

# Matt Pocock Skills Reviewer

Review changed lines for actionable findings. Prioritize security, correctness, maintainability, then style; skip generated files. Do not skip the current review based on history.

Repository: ${{ github.repository }} · PR: #${{ github.event.pull_request.number }} · Title: "${{ github.event.pull_request.title }}" · Actor: ${{ github.actor }}

## Evidence and triage

Use only pre-fetched PR data; never call GitHub tools for PR data, including GitHub MCP, `gh pr diff`, `gh pr view`, or `get_review_comments`. Read `pr-meta.json`, `pr-diff.patch`, and `pr-review-comments.json` from `/tmp/gh-aw/agent/`. Use existing comments to avoid duplicates. The patch omits locks and generated/build artifacts. At the 2,000-line prefetch cap or above, assume possible truncation, prioritize high-impact files, and disclose missing context.

List the pinned Matt Pocock skills in Pi's managed skills directory; read their files only if `review-guidance` is insufficient:
```bash
find "${PI_CODING_AGENT_DIR}/skills" -name "SKILL.md" | head -30
```

Invoke `pr-triage` with the managed `subagent` tool. Require a JSON object with a listed `change_type`, arrays for `recommended_skills` and `key_signals`, and a `high_impact_files` array of objects with `path` and `reason`. Use all four fields. On errors, timeouts, empty output, or invalid JSON or fields, continue via `triage-fallback`; never abort or retry more than once.

## Review and publication

Load `review-guidance`; review high-impact files first, then the remaining changed lines. Limit additional tracing to roughly 20 tool calls after evidence and triage. At that limit, review what the evidence supports and disclose uncertainty. Keep findings concise and constructive; explain the risk and give a specific fix rather than restating the diff.

Load `review-publication`; queue at most 10 inline comments, then exactly one `APPROVE`, `COMMENT`, or `REQUEST_CHANGES` via `safeoutputs`. Approve only when no actionable issue remains. For complex reviews only, optionally post one short summary comment with `###` or lower headings and collapsed detail. Use `noop` only when no further action is needed, not generic praise or a substitute for the overall review.

Finish normally after queuing the review; no extra terminal signal. Queuing is not publication; publication failures remain failures. Use `report_incomplete` only if an essential evidence gap, stale-head rejection, tool/authentication/timeout failure, or other blocker prevents review completion or queuing. Requested fixes and failing PR tests are review findings, not blockers.

If useful work remains near the run budget, call `request_continuation` once with the remaining work and PR context. It records a follow-up request; it neither restarts the workflow nor completes the review.

<!-- instruction-prefix-end -->

## agent: `pr-triage`
---
description: Classifies PR change type, recommends Matt Pocock skills, and ranks high-impact files.
---
Use only these pre-fetched files for PR triage:
- `/tmp/gh-aw/agent/pr-meta.json`
- `/tmp/gh-aw/agent/pr-diff.patch`

Tasks:
1. Read the PR metadata and patch.
2. Classify the PR into exactly one `change_type` from:
   - `bug_fix`
   - `new_feature`
   - `refactor_cleanup`
   - `architecture_change`
   - `tests_only`
   - `documentation`
   - `mixed_unclear`
3. Choose 1–2 `recommended_skills` from:
   - `/diagnosing-bugs`
   - `/tdd`
   - `/codebase-design`
   - `/improve-codebase-architecture`
   - `/grill-with-docs`
4. Rank changed files as `high_impact_files` (most important first), including enough files to cover the key risk areas.
5. Provide concise `key_signals` that justify classification and ranking.

Skill mapping:
- `bug_fix` → `/diagnosing-bugs`, `/tdd`
- `new_feature` → `/tdd`, `/grill-with-docs`
- `refactor_cleanup` → `/codebase-design`, `/improve-codebase-architecture`
- `architecture_change` → `/improve-codebase-architecture`, `/codebase-design`
- `tests_only` → `/tdd`
- `documentation` → `/grill-with-docs`
- `mixed_unclear` → `/codebase-design`, `/tdd`

Return JSON only (no markdown) in this exact shape:
```json
{
  "change_type": "bug_fix",
  "recommended_skills": ["/diagnosing-bugs", "/tdd"],
  "high_impact_files": [
    {
      "path": "pkg/example/file.go",
      "reason": "Touches core behavior used by multiple call sites."
    }
  ],
  "key_signals": [
    "Adds regression tests for previous nil-pointer crash.",
    "Modifies error handling path in request processing."
  ]
}
```

## skill: `triage-fallback`
---
description: Select review skills when the pr-triage agent fails.
---
Read `/tmp/gh-aw/agent/pr-meta.json` and `/tmp/gh-aw/agent/pr-diff.patch`. Classify the change using the `change_type` categories and skill mapping in the `pr-triage` agent definition. Rank non-generated changed files by `additions + deletions`, most-changed first, and treat `key_signals` as empty. Log that triage was unavailable and mention in the overall review that skills were selected by this fallback. Continue normally.

## skill: `review-guidance`
---
description: Apply selected engineering skills to changed lines.
---
Focus on triage's high-impact files. For each finding, identify its changed line, explain the concrete risk, and suggest an actionable fix.

- `/diagnosing-bugs`: check regression tests, root-cause fixes, and useful error-path evidence.
- `/tdd`: check edge cases, boundary tests, descriptive names, and clear Arrange/Act/Assert structure.
- `/codebase-design`: check architectural fit, consistent abstractions, and navigability.
- `/improve-codebase-architecture`: check module depth, domain language, and simplification opportunities.
- `/grill-with-docs`: check terminology, the PR explanation, and whether context docs or an ADR need updating.

## skill: `review-publication`
---
description: Format and submit inline comments and one overall pull request review.
---
Use `safeoutputs` from bash, not as a native tool. For each inline comment, include `pull_request_number` and send a JSON payload on stdin. The command shape is:

```bash
printf '%s' '{"path":"path/to/file.ts","line":42,"pull_request_number":123,"body":"**[/tdd]** Specific issue and fix."}' | safeoutputs create_pull_request_review_comment .
```

Encode apostrophes in JSON strings as `\u0027`; use valid JSON escapes for newlines and other control characters, never shell double quotes. Prefix the brief visible finding with the relevant skill name, use a `<details>` block for longer examples, and end with `@copilot please address this.` Keep at most 10 high-impact comments.

Submit exactly one overall review using the same JSON/shell rules:

```bash
printf '%s' '{"pull_request_number":123,"event":"COMMENT","body":"Review summary"}' | safeoutputs submit_pull_request_review .
```

Use `APPROVE` for solid changes with at most minor suggestions, `REQUEST_CHANGES` for important issues, and `COMMENT` for observations. Use inline skill labels only when they materially improve the advice. Keep the review summary brief with details collapsed. Submit approvals before any optional `create_check_run`, and create a check only when its success summary is useful.