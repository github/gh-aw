---
private: true
emoji: "📚"
description: Posts a daily poetic verse about the gh-aw project to a discussion thread
on:
  schedule:
    - cron: "daily around 14:00 on weekdays"  # ~2 PM UTC, weekdays only
  workflow_dispatch:
max-daily-ai-credits: 10000
permissions:
  contents: read
  issues: read
  pull-requests: read
  actions: read
  discussions: read
tracker-id: daily-fact-thread
model: openai/gpt-5.6-terra
engine:
  id: codex
  model-provider: openai
strict: true
experiments:
  reasoning_depth:
    variants: [single_pass, multi_candidate]
    description: "Tests whether deliberating over multiple candidate facts before writing improves verse novelty and engagement."
    hypothesis: "H0: no change in discussion engagement rate. H1: multi_candidate produces more novel verses with higher reaction counts (expected +20% reactions)."
    metric: discussion_reaction_count
    secondary_metrics: [output_length_chars, run_duration_ms]
    guardrail_metrics:
      - name: empty_output_rate
        threshold: "<0.05"
      - name: run_success_rate
        threshold: ">=0.95"
    min_samples: 30
    weight: [50, 50]
    start_date: "2026-05-11"
    issue: 31324
timeout-minutes: 15
runs-on: ubuntu-latest
runtimes:
  node:
    version: "22"
inlined-imports: true
network:
  allowed:
    - defaults

sandbox:
  agent:
    id: awf
    runtime: cloud-hypervisor
tools:
  cli-proxy: true
  github:
    mode: local
    toolsets:
      - default
      - discussions
safe-outputs:
  add-comment:
    target: "4750"
  messages:
    footer: "> 🪶 *Penned with care by [{workflow_name}]({run_url})*{ai_credits_suffix}{history_link}"
    run-started: "📜 Hark! The muse awakens — [{workflow_name}]({run_url}) begins its verse upon this {event_type}..."
    run-success: "✨ Lo! [{workflow_name}]({run_url}) hath woven its tale to completion, like a sonnet finding its final rhyme. 🌟"
    run-failure: "🌧️ Alas! [{workflow_name}]({run_url}) {status}, its quill fallen mid-verse. The poem remains unfinished..."
imports:
  - shared/otlp.md
  - shared/reporting.md
features:
  gh-aw-detection: true
evals:
  - id: verse_posted
    question: Did the agent post a daily poetic verse about the gh-aw project to a discussion thread?
---

{{#runtime-import? .github/shared-instructions.md}}

### Daily Fact About gh-aw

Post one whimsical fact about ${{ github.repository }} to discussion #4750. Mine PRs merged and issues resolved in the last 1-2 weeks for features, fixes, refactors, performance improvements, or community contributions. Also check recent releases for highlights and breaking changes.

#### Guidelines

{{#if experiments.reasoning_depth == 'multi_candidate'}}
- **Multi-candidate deliberation**: Before writing, identify exactly **3 distinct candidate facts** (one PR, one issue or release, one contributor or pattern). For each candidate write one sentence on why it is interesting today. Then score each candidate 1–5 on: (a) timeliness, (b) intrinsic poetic potential. Select the highest-scoring candidate and write the verse for that one only.
{{#else}}
- **Favor recent updates** but include variety - pick something interesting, not just the most recent
{{/if}}
- Write one or two lyrical, whimsical sentences celebrating code or collaboration, with optional brief context. Link specific PRs, issues, or release tags where relevant. Vary fact types across days (PRs, issues, releases, contributors, or code patterns).

#### Output Format

Create a single comment with this structure:

```
🌅 **A Verse from the gh-aw Chronicles**

[Your poetic fact here, referencing specific PRs, issues, or releases with links]

---
*Whispered to you by the Poet of Workflows 🪶*
```

#### Examples

Prefer "From the forge of v0.45.0 emerges `cache-memory`, a keeper of thoughts that transcends the fleeting runs of workflows!" to a vague update or a long paragraph.