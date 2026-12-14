---
private: true
emoji: "🧭"
description: Smoke Copilot SDK model routing with pinned, routed, and auto inline sub-agents and deterministic runner and proxy evidence checks
on:
  schedule: every 2 days
  workflow_dispatch:
  label_command:
    names: ["smoke-routing", "smoke"]
    events: [pull_request]
    strategy: decentralized
  bots: [Copilot]
  status-comment: false
  github-token: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}
permissions:
  contents: read
  copilot-requests: write
name: Smoke Copilot SDK Routed
concurrency:
  group: "smoke-copilot-sdk-routed-${{ github.event_name == 'pull_request' && format('pr-{0}', github.event.pull_request.number) || github.run_id }}"
  cancel-in-progress: true
  job-discriminator: ${{ github.run_id }}
strict: true
engine:
  id: copilot
  copilot-sdk: true
  bare: true
model: router/economy
model-routing:
  allowed-models: [gpt-5.6-luna]
imports:
  - shared/reporting.md
max-tool-denials: 3
safe-outputs:
  create-issue:
    expires: 2h
    group: true
    close-older-issues: true
    close-older-key: "smoke-copilot-sdk-routed"
    labels: [automation, testing, "backlog:smoke-tests"]
timeout-minutes: 10
features:
  system-prompt: lazy
  gh-aw-detection: false
sandbox:
  agent:
    id: awf
post-steps:
  - name: Assert model-routing and sub-agent evidence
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
          allowedModels: ["gpt-5.6-luna"],
          mainEndpoint: "/responses",
          expectedSelectionSource: "router",
          subAgents: [
            { name: "haiku-whoami", model: "claude-haiku-4.5", endpoint: "/chat/completions" },
            { name: "economy-whoami", routed: true, configuredModel: "router/economy", expectedSelectionSource: "router" },
            { name: "auto-whoami", routed: true, configuredModel: "auto", expectedSelectionSource: "router" },
          ],
          requireDeclaredAgentNames: true,
          expectModelInventory: true,
          copilotInventory: true,
          resolutionRoles: ["haiku-whoami"],
        });
---

# Smoke Test: Copilot SDK Model Routing With Sub-Agents

This run checks model routing and sub-agent delegation, not the task. Keep output short.

## Tasks

1. Call each declared sub-agent once with the `task` tool, sequentially, setting both `agent_type` and `name` to the agent name and `mode` to `sync`:
   - `{"description":"Ask haiku-whoami","prompt":"who am i?","agent_type":"haiku-whoami","name":"haiku-whoami","mode":"sync"}`
   - `{"description":"Ask economy-whoami","prompt":"who am i?","agent_type":"economy-whoami","name":"economy-whoami","mode":"sync"}`
   - `{"description":"Ask auto-whoami","prompt":"who am i?","agent_type":"auto-whoami","name":"auto-whoami","mode":"sync"}`
   If a call returns an error, fix the arguments to match the call above and retry that call exactly once.
2. Do not answer on behalf of any sub-agent, and do not call any other agent.
3. Do not make other tool calls except the issue below.

## Output

Create an issue titled **"Smoke Test: Copilot SDK Routed - ${{ github.run_id }}"** with:
- One line per sub-agent (`haiku-whoami`, `economy-whoami`, `auto-whoami`): its response, or the error if delegation failed.
- Run URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}

The routing and sub-agent verdict comes from the post-step, which checks runner- and proxy-written evidence, not this report.

## agent: `haiku-whoami`
---
description: Returns a fixed reply for model-routing smoke testing
model: claude-haiku-4.5
---
When asked `who am i?`, reply with exactly:

`haiku-whoami`

No extra words, punctuation, or formatting.

## agent: `economy-whoami`
---
description: Returns a fixed reply for router/economy sub-agent smoke testing
model: router/economy
---
When asked `who am i?`, reply with exactly:

`economy-whoami`

No extra words, punctuation, or formatting.

## agent: `auto-whoami`
---
description: Returns a fixed reply for unified auto sub-agent smoke testing
model: auto
---
When asked `who am i?`, reply with exactly:

`auto-whoami`

No extra words, punctuation, or formatting.
