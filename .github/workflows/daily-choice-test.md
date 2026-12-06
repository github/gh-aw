---
private: true
emoji: "🧪"
description: Daily test workflow using Pi with custom safe-output job containing choice inputs
on:
  schedule:
    - cron: "daily around 12:00 on weekdays"  # ~12 PM UTC, weekdays only
  workflow_dispatch:
max-daily-ai-credits: 10000
permissions:
  copilot-requests: write
  contents: read
  issues: read
  pull-requests: read
tracker-id: daily-choice-test
model: router
engine:
  id: pi
  model-provider: github
strict: true
timeout-minutes: 10

network:
  allowed:
    - defaults

sandbox:
  agent:
    id: awf
tools:
  cli-proxy: true
  github:
    mode: local
    toolsets:
      - default

evals:
  - id: weekday_environment
    question: Does the test_environment request select staging on Monday, Wednesday, or Friday and production on Tuesday or Thursday? Return UNKNOWN when the run day is unavailable or is a weekend.
  - id: weekday_test_type
    question: Does the test_environment request select smoke on Monday, Wednesday, or Friday and integration on Tuesday or Thursday? Return UNKNOWN when the run day is unavailable or is a weekend.
  - id: selection_rationale
    question: Does the agent explain the selected configuration using the run's day of the week rather than claiming a staged deployment actually executed?
safe-outputs:
  staged: true
  jobs:
    test_environment:
      name: test_environment
      description: "A test job with choice input"
      runs-on: ubuntu-latest
      inputs:
        environment:
          description: "Target environment"
          required: true
          type: choice
          options: ["staging", "production"]
        test_type:
          description: "Type of test to run"
          required: true
          type: choice
          options: ["smoke", "integration", "e2e"]
      output: "Environment test completed successfully"
      steps:
        - name: Display Test Config
          run: |
            if [ -f "$GH_AW_AGENT_OUTPUT" ]; then
              ENVIRONMENT=$(cat "$GH_AW_AGENT_OUTPUT" | jq -r '.items[] | select(.type == "test_environment") | .environment')
              TEST_TYPE=$(cat "$GH_AW_AGENT_OUTPUT" | jq -r '.items[] | select(.type == "test_environment") | .test_type')
              {
                echo "### Test Configuration"
                echo "- Environment: $ENVIRONMENT"
                echo "- Test Type: $TEST_TYPE"
              } >> "$GITHUB_STEP_SUMMARY"
              echo "Test would be executed on $ENVIRONMENT environment with $TEST_TYPE tests"
            else
              echo "No agent output found"
            fi
imports:
  - shared/otlp.md
features:
  system-prompt: eager
  gh-aw-detection: true
---

# Daily Choice Type Test

This workflow tests the choice type functionality in safe-output jobs with Claude.

## Task

Use the `test_environment` tool to configure a test deployment. Choose:
1. An environment: staging or production
2. A test type: smoke, integration, or e2e

Call the tool with only the `environment` and `test_type` inputs.

Make your selection based on the day of the week:
- Monday/Wednesday/Friday: Use "staging" environment with "smoke" tests
- Tuesday/Thursday: Use "production" environment with "integration" tests

In your final response, briefly explain why you chose this configuration.

### Output Format

Respond with a single short paragraph explaining the chosen environment, test type, and day-based rationale.