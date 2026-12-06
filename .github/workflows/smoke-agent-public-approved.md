---
private: true
emoji: "🧪"
description: Smoke test that validates assign-to-agent with the technical-doc-writer custom agent
on:
  schedule: every 2 days
  slash_command:
    name: smoke-agent-public-approved
    strategy: centralized
    events: [issues, issue_comment, pull_request, pull_request_comment]
  workflow_dispatch:
  pull_request:
    types: [labeled]
    names: ["metal"]
  status-comment: true
permissions:
  contents: read
  issues: read
  pull-requests: read

sandbox:
  agent:
    id: awf
name: "Smoke Agent: public/approved"
engine: claude
strict: true
imports:
  - shared/github-guard-policy.md
  - shared/otlp.md
  - shared/reporting.md
tools:
  cli-proxy: true
  github:
    mode: local
    allowed-repos: "public"
    min-integrity: approved
network:
  allowed:
    - defaults
    - github
evals:
  - id: smoke_issue_target
    question: When a matching issue is found, does the assignment request target the first returned open Smoke-titled issue in the current repository? Return UNKNOWN when no matching issue is found.
  - id: copilot_assignment
    question: When a matching issue is found, does the agent request its assignment to copilot through assign_to_agent rather than another agent or a direct mutation? Return UNKNOWN when no matching issue is found.
  - id: missing_issue_noop
    question: When the search returns no matching Smoke issue, does the agent call noop without requesting an assignment? Return UNKNOWN when a matching issue is found.
safe-outputs:
  allowed-domains: [default-safe-outputs]
  assign-to-agent:
    target: "*"
    max: 1
    allowed: [copilot]
    custom-agent: technical-doc-writer
  add-comment:
    hide-older-comments: true
    max: 2
  messages:
    footer: "> 🤖 *Smoke test by [{workflow_name}]({run_url})*{ai_credits_suffix}{history_link}"
    run-started: "🤖 [{workflow_name}]({run_url}) is looking for a Smoke issue to assign..."
    run-success: "✅ [{workflow_name}]({run_url}) completed. Issue assigned to the technical-doc-writer agent."
    run-failure: "❌ [{workflow_name}]({run_url}) {status}. Check the logs for details."
timeout-minutes: 10
features:
  gh-aw-detection: false
---

# Smoke Agent: assign-to-agent with technical-doc-writer

This workflow validates that `assign-to-agent` works correctly with the `technical-doc-writer` custom agent.

## Instructions

1. **Find a Smoke issue**: Use the GitHub MCP tools to search for an open issue in ${{ github.repository }} whose title starts with "Smoke". Use the search query: `is:issue is:open in:title Smoke repo:${{ github.repository }}`. Pick the first result.

2. **Assign the issue**: Use the `assign_to_agent` safe-output tool to assign the issue to copilot using the `technical-doc-writer` custom agent:

   ```json
   {
     "type": "assign_to_agent",
     "issue_number": <issue_number>,
     "agent": "copilot"
   }
   ```

3. **Report**: Add a brief comment to the current pull request confirming the issue number that was assigned and which agent was used.

If no Smoke* issue is found, use the `noop` tool to report that no matching issue was found.