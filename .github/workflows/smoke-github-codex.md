---
private: true
name: Smoke GitHub Codex
description: Canary for routed Codex inference through GitHub Copilot.
intent: Detect whether Codex can complete routed inference through GitHub Copilot.
on:
  workflow_dispatch:
permissions:
  contents: read
  copilot-requests: write
engine:
  id: codex
  model-provider: github
model: router
checkout: false
tools:
  github: false
evals:
  - id: codex_copilot_auto_marker
    question: Does the output contain exactly one noop safe-output request with the exact message CODEX_COPILOT_AUTO_OK?
  - id: inference_only_scope
    question: Does the output show no repository inspection, command execution, or additional task beyond the required noop?
safe-outputs:
  noop:
  threat-detection: false
timeout-minutes: 5
features:
  system-prompt: lazy
---

# Codex Copilot Auto Canary

Call the `noop` safe-output tool once with message `CODEX_COPILOT_AUTO_OK`.
Do not inspect the repository, run commands, or perform any other task.
