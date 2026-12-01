---
private: true
emoji: "🧪"
name: Smoke Program
description: Smoke test that runs a deterministic program in the experimental program engine, dispatches one of two work-queue tasks through the WorkQueue SDK and launches its program worker
intent: Detect failures in program-engine credential isolation, the WorkQueue program SDK, work queue admission and dispatch without changing repository resources, allowing framework queue tracking mutations.
on:
  workflow_dispatch:
  pull_request:
    types: [labeled]
    names: ["smoke-program"]
if: github.run_attempt == 1
concurrency:
  group: smoke-program-producer
  cancel-in-progress: false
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
tools:
  work-queue: true
safe-outputs:
  require-agent-success: true
  dispatch-workflow:
    workflows: [smoke-program-worker]
    max: 1
    target-ref: ${{ github.event.repository.default_branch }}
jobs:
  verify_smoke_dispatch:
    needs: [activation, agent, safe_outputs]
    # Every first-attempt manual run; label events only when activation ran (the smoke label).
    if: always() && github.run_attempt == 1 && (github.event_name == 'workflow_dispatch' || needs.activation.result != 'skipped')
    runs-on: ubuntu-slim
    timeout-minutes: 3
    permissions: {}
    steps:
      - name: Require one committed submit and one started worker launch
        env:
          SMOKE_ACTIVATION_RESULT: ${{ needs.activation.result }}
          SMOKE_AGENT_RESULT: ${{ needs.agent.result }}
          SMOKE_SAFE_OUTPUTS_RESULT: ${{ needs.safe_outputs.result }}
          SMOKE_DISPATCH_RECEIPT: ${{ needs.safe_outputs.outputs.work_queue_requests }}
        run: |
          set -euo pipefail
          node <<'JS'
          const assert = require("node:assert/strict");
          assert.equal(process.env.SMOKE_ACTIVATION_RESULT, "success", "Smoke activation must succeed");
          assert.equal(process.env.SMOKE_AGENT_RESULT, "success", "Smoke program job must run and succeed");
          assert.equal(process.env.SMOKE_SAFE_OUTPUTS_RESULT, "success", "Trusted smoke queue processing must succeed");
          const result = JSON.parse(process.env.SMOKE_DISPATCH_RECEIPT);
          assert.equal(result.version, 4);
          assert.equal(result.success, true, "Trusted queue controls must succeed");
          assert.equal(result.receipts.length, 2, "Smoke requires exactly one submit and one dispatch receipt");
          const [submit, dispatch] = result.receipts;
          assert.equal(submit.status, "committed", "Smoke requires a committed submit");
          assert.ok(submit.commit_id, "Smoke submit must have a ledger commit");
          assert.ok(!Object.hasOwn(submit, "dispatches"), "The first receipt must be the submit");
          assert.equal(dispatch.status, "committed", "Smoke requires a committed dispatch request");
          assert.equal(dispatch.dispatches, 1, "Smoke requires exactly one worker dispatch");
          assert.equal(dispatch.launches.length, 1);
          const [launch] = dispatch.launches;
          assert.equal(launch.state, "started", "Smoke requires an accepted worker launch, not launch_failed");
          assert.equal(typeof launch.dispatch_id, "string");
          assert.ok(launch.dispatch_id, "Smoke launch must name its Dispatch");
          console.log(`Program smoke launch: dispatch=${launch.dispatch_id}`);
          JS
---

# Program smoke

This body is not read by the program; it documents the run for humans.

The program `programs/smoke-program.mts` checks that it runs without gh-aw
credentials and that the `safeoutputs` CLI is on PATH. It then picks one of two
tasks at random (`square` or `cube` of 3) and calls `wq.dispatch(task)` on a
`WorkQueue` from `gh-aw/workqueue`: one Work for the `smoke-program-worker`
profile in the `program-smoke` pool and one bounded dispatch request.

`verify_smoke_dispatch` passes only when the trusted safe-output job committed
the submit and started exactly one worker launch. The launched worker takes the
pool's oldest Work, computes its result and finishes its Claim. Reruns are
disabled so a retry never dispatches again.
