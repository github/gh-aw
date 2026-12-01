---
private: true
emoji: "🎲"
name: Smoke Program Worker
description: Program-engine queue worker that squares or cubes one smoke task value through the WorkQueue SDK and finishes its Claim
intent: Return the result of the assigned program smoke task without changing repository resources, allowing framework queue tracking mutations.
on:
  workflow_dispatch:
permissions:
  contents: read
engine:
  id: program
program: programs/smoke-program-worker.mts
imports:
  - shared/program.md
strict: true
timeout-minutes: 10
tools:
  work-queue:
    worker: true
    require-assignment: true
safe-outputs:
  # The program prompts no model and stages only a noop. Without detection the verifier
  # below keeps `if: always()` and fails a run whose activation or program was skipped.
  threat-detection: false
  # Built-in-only safe outputs would otherwise get a default create_issue; the worker changes no resources.
  create-issue: false
  noop:
    report-as-issue: false
jobs:
  verify_smoke_completion:
    needs: [activation, agent, safe_outputs]
    if: always()
    runs-on: ubuntu-slim
    timeout-minutes: 3
    permissions: {}
    steps:
      - name: Require the committed smoke Completion
        env:
          SMOKE_ACTIVATION_RESULT: ${{ needs.activation.result }}
          SMOKE_AGENT_RESULT: ${{ needs.agent.result }}
          SMOKE_SAFE_OUTPUTS_RESULT: ${{ needs.safe_outputs.result }}
          SMOKE_QUEUE_OUTCOME: ${{ needs.safe_outputs.outputs.work_queue_outcome }}
        run: |
          set -euo pipefail
          node <<'JS'
          const assert = require("node:assert/strict");
          assert.equal(process.env.SMOKE_ACTIVATION_RESULT, "success", "Smoke requires trusted worker activation and binding");
          assert.equal(process.env.SMOKE_AGENT_RESULT, "success", "Smoke program job must run and succeed");
          assert.equal(process.env.SMOKE_SAFE_OUTPUTS_RESULT, "success", "Trusted Claim processing must run and succeed");
          assert.equal(process.env.SMOKE_QUEUE_OUTCOME, "completed", "Smoke requires a committed completed Claim, not a failure, cancellation or staged finish");
          JS
---

# Program smoke worker

This body is not read by the program; it documents the run for humans.

The program `programs/smoke-program-worker.mts` runs only with the compiler-provided
`work_queue_assignment` input. It takes its Claim with `wq.claim()`, whose payload is
`{task, value, effect_contract: {kind: "none"}}`, squares or cubes the value, records
the result in a `noop` and calls `wq.finish()`. An invalid payload finishes the Claim
as `failed`. The worker submits no Work and changes no repository resources.

`verify_smoke_completion` always runs and passes only when activation, the program and
the trusted safe-output job succeed and the committed queue outcome is `completed`.
