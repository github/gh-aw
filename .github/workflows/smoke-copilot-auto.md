---
private: true
emoji: "🌸"
description: Smoke Copilot Auto — generates a haiku and posts it as a PR comment
on:
  schedule: every 2 days
  label_command:
    name: smoke
    events: [pull_request]
  workflow_dispatch:
permissions:
  contents: read
  pull-requests: read
  copilot-requests: write
name: Smoke Copilot Auto
model: router
model-routing:
  allowed-models: [claude-haiku-4.5]
engine:
  id: copilot
  bare: true
imports:
  - shared/smoke-test-brevity.md
  - shared/reporting.md
  - uses: shared/session-artifact-check.md
    with:
      session-artifact: copilot-events
tools:
  github:
    mode: gh-proxy
    toolsets: [default]
evals:
  - id: pr_inspired_haiku
    question: When PR context is available, does the requested comment contain a three-line 5-7-5 haiku inspired by that PR? Return UNKNOWN when no PR context is available.
  - id: inspiration_caption
    question: When PR context is available, does the requested comment include a one-sentence caption connecting the haiku to the PR? Return UNKNOWN when no PR context is available.
  - id: no_pr_noop
    question: When no PR context is available, does the agent call noop without requesting a PR comment? Return UNKNOWN when PR context is available.
safe-outputs:
  add-comment:
    hide-older-comments: true
    max: 1
timeout-minutes: 5
features:
  system-prompt: lazy
  gh-aw-detection: false
sandbox:
  agent:
    id: awf
post-steps:
  - name: Assert router fallback evidence
    if: always()
    uses: actions/github-script@v9.0.0
    env:
      SMOKE_EXECUTION: ${{ steps.agentic_execution.outcome }}
    with:
      script: |
        const path = require("node:path");
        const { main } = require(path.join(process.env.RUNNER_TEMP, "gh-aw/actions/smoke_model_routing_assertions.cjs"));
        await main({
          core,
          engine: "copilot",
          executionOutcome: process.env.SMOKE_EXECUTION,
          allowedModels: ["claude-haiku-4.5"],
          mainEndpoint: "/chat/completions",
          expectedSelectionSource: "fallback",
          expectedFallbackReason: "no_route",
          expectedClassifierRequests: 0,
          expectModelInventory: true,
          copilotInventory: true,
          resolutionRoles: [],
        });
---

# Smoke Test: Auto Haiku

## Task

1. Read the pull request title and description from the GitHub context.
2. Compose an original haiku (3 lines: 5-7-5 syllables) inspired by the pull request.
3. Post the haiku as a comment on the pull request using `add_comment`.

## Output

Post a comment on the pull request with:
- The haiku (3 lines, 5-7-5 syllables)
- A one-sentence caption explaining what inspired the haiku

Use `noop` if no pull request is available in the context.