---
private: true
emoji: "🧪"
description: Smoke test workflow that validates DeepSeek Harness engine functionality
on:
  schedule: every 2 days
  slash_command:
    name: smoke-deepseek-harness
    strategy: centralized
    events: [issues, issue_comment, pull_request, pull_request_comment]
  workflow_dispatch:
  pull_request:
    types: [labeled]
    names: ["water"]
  reaction: "eyes"
  status-comment: true
permissions:
  contents: read
  issues: read
  pull-requests: read
  copilot-requests: write
name: Smoke DeepSeek Harness
model: copilot/claude-haiku-5.5
engine:
  id: deepseek-harness
strict: true
imports:
  - shared/deepseek-harness.md
  - shared/gh.md
  - shared/reporting-otlp.md
  - shared/otlp.md
  - shared/token-telemetry-check.md
  - shared/smoke-test-brevity.md
network:
  allowed:
    - defaults
    - github
    - go
tools:
  cache-memory: true
  github:
    mode: gh-proxy
    toolsets: [repos, pull_requests]
  edit:
  bash:
    - "*"
evals:
  - id: github_cli_probe
    question: Does the output show the prescribed gh pr list command returning exactly two merged PR titles and numbers?
  - id: shell_web_fetch
    question: Does the output show a shell curl request to github.com returning content containing GitHub rather than substituting a native MCP client?
  - id: evidence_based_report
    question: Does the requested DeepSeek Harness issue's overall PASS or FAIL agree with all five required test results, including file readback and the build?
safe-outputs:
  allowed-domains: [default-safe-outputs]
  add-comment:
    hide-older-comments: true
    max: 2
  create-issue:
    expires: 2h
    close-older-issues: true
    close-older-key: "smoke-deepseek-harness"
    labels: [automation, testing, "backlog:smoke-tests"]
  add-labels:
    allowed: [smoke-deepseek-harness]
  messages:
    footer: "> *[{workflow_name}]({run_url}) — Powered by DeepSeek Harness*{ai_credits_suffix}{history_link}"
    run-started: "DeepSeek Harness initializing... [{workflow_name}]({run_url}) begins on this {event_type}..."
    run-success: "[{workflow_name}]({run_url}) DeepSeek Harness delivered."
    run-failure: "[{workflow_name}]({run_url}) {status}. DeepSeek Harness encountered an unexpected failure."
timeout-minutes: 15
features:
  gh-aw-detection: false
sandbox:
  agent:
    id: awf
---

# Smoke Test: DeepSeek Harness Engine Validation

## Test Requirements

DeepSeek Harness uses native shell/file tools and gh-aw's CLI proxies, not a
native MCP client. Invoke configured CLI tools through the shell.

1. **GitHub API Testing**: Run `gh pr list --repo ${{ github.repository }} --state merged --limit 2 --json title,number` and verify exactly 2 merged pull requests are returned (title and number only).
2. **Web Fetch Testing**: Run `curl --fail --silent --show-error --location https://github.com` through the shell and verify the response contains "GitHub".
3. **File Writing Testing**: Create a test file `/tmp/gh-aw/agent/smoke-test-deepseek-harness-${{ github.run_id }}.txt` with content "Smoke test passed for DeepSeek Harness at $(date)" (create the directory if it doesn't exist)
4. **Bash Tool Testing**: Execute bash commands to verify file creation was successful (use `cat` to read the file back)
5. **Build gh-aw**: Run `GOCACHE=/tmp/gh-aw/agent/go-cache GOMODCACHE=/tmp/gh-aw/agent/go-mod make build` to verify the agent can successfully build the gh-aw project. If the command fails, mark this test as failed and report the failure.

## Output

**ALWAYS create an issue** with a summary of the smoke test run using
`safeoutputs create_issue --title "..." --body "..."`:
- Title: "Smoke Test: DeepSeek Harness - ${{ github.run_id }}"
- Body should include:
  - Test results for each test
  - Overall status: PASS or FAIL
  - Run URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}
  - Timestamp

**Only if this workflow was triggered by a pull_request event**: Run
`safeoutputs add_comment --body "..."` to add a **very brief** comment (max
5-10 lines) with each test result and the overall PASS or FAIL status.

If all tests pass and this workflow was triggered by a pull_request event, run
`safeoutputs add_labels --labels "smoke-deepseek-harness"`.