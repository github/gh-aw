---
private: true
emoji: "🧪"
description: Deterministic Pi smoke test adapted from the Copilot inline sub-agent workflow
on:
  workflow_dispatch:
permissions:
  contents: read
  copilot-requests: write
name: Smoke Pi Sub Agents
strict: true
model: copilot/gpt-5.3
engine:
  id: pi
  bare: true
max-tool-calls: 20
max-tool-denials: 3
tools:
  bash: false
  cli-proxy: false
  edit: false
evals:
  - id: declared_delegations
    question: Does the output show exactly one sequential subagent invocation for each of haiku-whoami, luna-whoami, and compact-whoami without substitutions?
  - id: fixed_response_comparison
    question: Does the staged report compare each actual delegation response with its prescribed exact response rather than answering on the sub-agent's behalf?
  - id: delegation_failure_gate
    question: When any delegation is missing, fails, or returns an unexpected response, does the staged report mark overall FAIL? Return UNKNOWN when all three delegations return the expected responses.
safe-outputs:
  staged: true
  create-issue:
    labels: [automation, testing, "backlog:smoke-tests"]
timeout-minutes: 5
features:
  system-prompt: lazy
  gh-aw-detection: false
sandbox:
  agent:
    id: awf
---

# Smoke Test: Pi Inline Sub-Agents

This is the Pi variant of `smoke-copilot-sub-agents.md`. Keep output short.

## Tasks

1. Use the managed `subagent` tool exactly once per declared agent, sequentially:
   - `{"agent":"haiku-whoami","task":"who am i?"}`
   - `{"agent":"luna-whoami","task":"who am i?"}`
   - `{"agent":"compact-whoami","task":"who am i?"}`
2. Check the exact responses: `claude-haiku-4.5`, `gpt-5.6-luna`, and `gpt-4o-mini`.
3. Mark a missing tool, failed delegation, or unexpected response as FAIL. Do not
   answer on behalf of a sub-agent or substitute a different agent.
4. Do not make other tool calls except the staged `create_issue` report below.

## Output

Create a staged issue titled **"Smoke Test: Pi Sub Agents - ${{ github.run_id }}"**:
- One line per sub-agent: expected response, actual response, PASS or FAIL.
- Overall PASS only if all three delegations succeed and all responses match.
- Run URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}

These fixed responses test delegation, not a model's ability to identify itself.
The dispatch records and inference model usage provide model-selection evidence.
Provider-qualified model IDs pin the exact models rather than resolving aliases.

## agent: `haiku-whoami`
---
description: Returns the Haiku model identity for smoke testing
model: copilot/claude-haiku-4.5
---
When asked `who am i?`, reply with this single plain-text line, without Markdown
or backticks:

claude-haiku-4.5

Do not call tools. No extra words, punctuation, or formatting.

## agent: `luna-whoami`
---
description: Returns the GPT-5.6 Luna model identity for smoke testing
model: copilot/gpt-5.6-luna
---
When asked `who am i?`, reply with this single plain-text line, without Markdown
or backticks:

gpt-5.6-luna

Do not call tools. No extra words, punctuation, or formatting.

## agent: `compact-whoami`
---
description: Returns the GPT-4o mini model identity for smoke testing
model: copilot/gpt-4o-mini
---
When asked `who am i?`, reply with this single plain-text line, without Markdown
or backticks:

gpt-4o-mini

Do not call tools. No extra words, punctuation, or formatting.
