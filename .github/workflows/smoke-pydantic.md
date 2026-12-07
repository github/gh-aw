---
private: true
emoji: "🐍"
description: Smoke test workflow that validates Pydantic AI engine functionality
on:
  schedule: every 2 days
  slash_command:
    name: smoke-pydantic
    strategy: centralized
    events: [issues, issue_comment, pull_request, pull_request_comment]
  workflow_dispatch:
  pull_request:
    types: [labeled]
    names: ["water"]
  reaction: "rocket"
  status-comment: true
permissions:
  contents: read
  issues: read
  pull-requests: read
name: Smoke Pydantic AI
model: copilot/claude-haiku-5.5
engine:
  id: pydantic-ai
strict: true
imports:
  - pydantic/pydantic-ai/src/pydantic_ai_harness/gh-aw/pydantic.md@4f6799896fcb386cc5d0af7e84b4b17c17dd14c3
  - shared/smoke-test-brevity.md
  - shared/reporting.md
network:
  allowed: []
evals:
  - id: readme_file_tool
    question: Does the output quote README.md's first line from a successful read_file result rather than a shell command or a guess?
  - id: file_write_readback
    question: Does the output show write_file completing before read_file verifies the exact line Pydantic AI smoke file write passed in the prescribed generated_reports file?
  - id: file_failure_handling
    question: When either file tool fails, does the agent report the concrete error through report_incomplete after submitting the summary rather than claiming success? Return UNKNOWN when both file tools succeed.
safe-outputs:
  allowed-domains: [default-safe-outputs]
  add-comment:
    hide-older-comments: true
    max: 2
  create-issue:
    expires: 2h
    close-older-issues: true
    close-older-key: "smoke-pydantic"
    labels: [automation, testing, "backlog:smoke-tests"]
  add-labels:
    allowed: [smoke-pydantic]
  messages:
    footer: "> 🐍 *[{workflow_name}]({run_url}) — Powered by Pydantic AI*{ai_credits_suffix}{history_link}"
    run-started: "🐍 Pydantic AI initializing... [{workflow_name}]({run_url}) begins on this {event_type}..."
    run-success: "🐍 [{workflow_name}]({run_url}) Pydantic AI delivered."
    run-failure: "⚠️ [{workflow_name}]({run_url}) {status}. Pydantic AI encountered unexpected challenges..."
timeout-minutes: 10
features:
  gh-aw-detection: false
sandbox:
  agent:
    id: awf
steps:
  - name: Prepare smoke report directory
    network:
      allowed: []
    run: mkdir -p generated_reports
---

# Smoke Test: Pydantic AI Engine Validation

## Test Requirements

Run each check once. After a successful tool call, use its result and move to the next check; do not repeat it or create extra report files. If a required tool is unavailable or fails, record the error and continue to the summary.

1. **Model Connectivity Testing**: Answer the question "What is 2 + 2?" in a single short line.
2. **MCP Tool Testing**: Confirm that the `safeoutputs` MCP tools are available to you.
3. **Coder Toolset Testing**: Use your `read_file` tool to read `README.md` from the repository root and quote its first line verbatim. Do not shell out and do not guess the content — this test only passes when the file tool returns it.
4. **File Writing Testing**: The setup step already created `generated_reports` in the repository root. Use `write_file` to write the single line `Pydantic AI smoke file write passed` to `generated_reports/smoke-pydantic-${{ github.run_id }}.txt`. Wait for success, then use `read_file` to verify that exact line. Do not read before the write finishes or use a different, nonexistent parent directory. If either file tool fails, mark this test as failed and report the concrete error; do not repeatedly retry the same failing call. After submitting the required summary, call `report_incomplete` with that error so an unavailable or failed file check cannot be reported as a successful run.

## Output

**ALWAYS create an issue** using the `create_issue` safe-output tool:
- Title: "Smoke Test: Pydantic AI - ${{ github.run_id }}"
- Body should include:
  - Test results (✅ or ❌ for each test), including the quoted first line of `README.md` and file readback
  - Overall status: PASS or FAIL
  - Run URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}

**Only if this workflow was triggered by a pull_request event**: Use the `add_comment` safe-output tool to add a **very brief** comment (max 5-10 lines) to the triggering pull request (omit the `item_number` parameter to auto-target the triggering PR) containing:
- ✅ or ❌ for each test result
- Overall status: PASS or FAIL

If all tests pass and this workflow was triggered by a pull_request event, use the `add_labels` safe-output tool to add the label `smoke-pydantic` to the pull request (omit the `item_number` parameter to auto-target the triggering PR).
