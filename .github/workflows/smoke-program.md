---
private: true
emoji: "🧪"
name: Smoke Program
description: Smoke test workflow that validates the experimental program engine
on:
  workflow_dispatch:
  pull_request:
    types: [labeled]
    names: ["smoke-program"]
permissions:
  contents: read
  copilot-requests: write # threat-detection job (detection-engine: copilot)
engine:
  id: program
program: programs/smoke-program.mts
imports:
  - shared/program.md
strict: true
timeout-minutes: 10
safe-outputs:
  noop:
---

# Program smoke

This body is not read by the program; it documents the run for humans.

The program `programs/smoke-program.mts` checks that it runs without gh-aw
credentials, that the `safeoutputs` CLI is on PATH, and records a `noop`.
