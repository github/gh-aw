---
name: Smoke Work Queue Dispatcher
description: Admit three synthetic smoke tasks whenever the smoke pool has drained, checked every six hours; the agentics-maintenance work queue dispatcher claims them and launches native smoke workers
intent: Detect failures in native work queue admission without changing source content, allowing framework queue tracking mutations.
on:
  schedule: every 6 hours
  permissions:
    contents: read
  steps:
    - name: Check that the smoke pool has drained
      id: pool
      uses: actions/github-script@v9.0.0
      with:
        script: |
          const path = require("node:path");
          const { loadQueue } = require(path.join(process.env.RUNNER_TEMP, "gh-aw/actions/work_queue_binding.cjs"));
          const { eligibleWork } = require(path.join(process.env.RUNNER_TEMP, "gh-aw/actions/work_queue_scheduler.cjs"));
          const { sha, state } = await loadQueue({ githubClient: github, context, role: "observer", core });
          const pending = [...state.works.values()].filter(work => work.pool === "smoke-work-queue" && (work.state === "available" || work.state === "claimed")).length;
          const ready = eligibleWork(state, "smoke-work-queue", { "smoke-work-queue-worker": true }).length;
          const occupied = [...state.claims.values()].filter(claim => claim.state === "open" && state.works.get(claim.work_id)?.pool === "smoke-work-queue").length;
          // Keep this in sync with the smoke pool in aw.json; the workflow test checks it.
          const concurrency = 3;
          core.info(`SMOKE_QUEUE_GATE_V1 ${JSON.stringify({ sha, ready, occupied, concurrency })}`);
          core.info(`Smoke pool holds ${pending} available or claimed Work`);
          core.setOutput("idle", pending === 0 ? "true" : "false");
if: github.run_attempt == 1 && needs.pre_activation.outputs.pool_idle == 'true'
imports:
  - shared/work-queue-staged-plan.md
permissions:
  contents: read
  copilot-requests: write
engine: copilot
network:
  allowed: []
tools:
  work-queue: true
  cli-proxy: true
  bash:
    - cat /tmp/gh-aw/agent/smoke-work-queue-plan.json
safe-outputs:
  # No agent-authored effects; keep verification runnable even when the agent is skipped.
  threat-detection: false
  # Approves the smoke worker and grants the dispatcher queue role; this workflow only submits.
  dispatch-workflow:
    workflows: [smoke-work-queue-worker]
    target-ref: ${{ github.event.repository.default_branch }}
    max: 1
jobs:
  pre-activation:
    outputs:
      pool_idle: ${{ steps.pool.outputs.idle }}
  verify_smoke_admission:
    needs: [pre_activation, activation, agent, safe_outputs]
    # A busy-pool skip or rerun skips activation after a successful gate; a failed gate is verified.
    if: always() && (needs.pre_activation.result != 'success' || needs.activation.result != 'skipped')
    runs-on: ubuntu-slim
    timeout-minutes: 3
    permissions: {}
    steps:
      - name: Require accepted smoke admission
        env:
          SMOKE_PRE_ACTIVATION_RESULT: ${{ needs.pre_activation.result }}
          SMOKE_AGENT_RESULT: ${{ needs.agent.result }}
          SMOKE_SAFE_OUTPUTS_RESULT: ${{ needs.safe_outputs.result }}
          SMOKE_ADMISSION_RECEIPT: ${{ needs.safe_outputs.outputs.work_queue_requests }}
        run: |
          set -euo pipefail
          node <<'JS'
          const assert = require("node:assert/strict");
          assert.equal(process.env.SMOKE_PRE_ACTIVATION_RESULT, "success", "Smoke pool gate must read the queue ledger");
          assert.equal(process.env.SMOKE_AGENT_RESULT, "success", "Smoke agent job must run and succeed");
          assert.equal(process.env.SMOKE_SAFE_OUTPUTS_RESULT, "success", "Trusted smoke admission processing must succeed");
          const result = JSON.parse(process.env.SMOKE_ADMISSION_RECEIPT);
          assert.equal(result.version, 5);
          assert.equal(result.success, true, "Trusted queue controls must succeed");
          assert.ok(result.receipts.every(receipt => !Object.hasOwn(receipt, "dispatches")), "Admission-only smoke must not dispatch");
          assert.equal(result.receipts.length, 1, "Smoke requires exactly one trusted admission receipt");
          const [receipt] = result.receipts;
          assert.match(receipt.intent_id, /^plan:[0-9a-f]{64}:submit$/, "Smoke requires the staged plan submission");
          assert.equal(receipt.status, "committed", "Smoke requires a committed admission");
          JS
  report_smoke_failure:
    needs: [agent, safe_outputs, verify_smoke_admission]
    # failure() is required: without a status function the implicit success() would skip this job.
    # Reruns (run_attempt > 1) are not smoke evidence; do not alert on them.
    if: failure() && needs.verify_smoke_admission.result == 'failure' && github.run_attempt == 1
    runs-on: ubuntu-slim
    timeout-minutes: 3
    permissions:
      contents: read
      issues: write
    steps:
      # Custom jobs get no compiler setup; install the report helpers that the alert script requires.
      - name: Checkout actions folder
        uses: actions/checkout@v7.0.1
        with:
          sparse-checkout: |
            actions
          persist-credentials: false
      - name: Setup Scripts
        uses: ./actions/setup
        with:
          destination: ${{ runner.temp }}/gh-aw/actions
      - name: Open smoke failure issue for Scooby Doo
        uses: actions/github-script@v9.0.0
        env:
          SMOKE_AGENT_RESULT: ${{ needs.agent.result }}
          SMOKE_SAFE_OUTPUTS_RESULT: ${{ needs.safe_outputs.result }}
          SMOKE_VERIFY_RESULT: ${{ needs.verify_smoke_admission.result }}
        with:
          script: |
            const path = require("node:path");
            const { buildIssueReport, createReportIssue } = require(path.join(process.env.RUNNER_TEMP, "gh-aw/actions/issue_report.cjs"));
            const text = value => ({ type: "text", value: String(value), agentTainted: false });
            const { owner, repo } = context.repo;
            const runUrl = `${context.serverUrl}/${owner}/${repo}/actions/runs/${context.runId}/attempts/${context.runAttempt ?? process.env.GITHUB_RUN_ATTEMPT}`;
            const title = `[WorkQueue Health] Smoke Work Queue admission failed - run ${context.runId}`;
            const report = buildIssueReport(title, [
              { type: "heading", level: 2, children: [text("Smoke Work Queue admission failure")], agentTainted: false },
              {
                type: "paragraph",
                children: [
                  text("Workflow run: "),
                  { type: "link", url: runUrl, children: [text(runUrl)], agentTainted: false },
                ],
                agentTainted: false,
              },
              {
                type: "table",
                headers: [[text("Job")], [text("Result")]],
                rows: [
                  [[text("agent")], [text(process.env.SMOKE_AGENT_RESULT)]],
                  [[text("safe_outputs")], [text(process.env.SMOKE_SAFE_OUTPUTS_RESULT)]],
                  [[text("verify_smoke_admission")], [text(process.env.SMOKE_VERIFY_RESULT)]],
                ],
                agentTainted: false,
              },
              {
                type: "paragraph",
                children: [
                  text("The "),
                  { type: "code", value: "verify_smoke_admission", agentTainted: false },
                  text(" check requires successful agent and safe_outputs jobs plus exactly one committed submission of the staged "),
                  { type: "code", value: "smoke-work-queue", agentTainted: false },
                  text(" plan and no dispatch. Check the "),
                  { type: "code", value: "verify_smoke_admission", agentTainted: false },
                  text(" log for the failed assertion, then inspect the queue ledger."),
                ],
                agentTainted: false,
              },
            ], { agentTainted: false });
            const issue = await createReportIssue(github, {
              owner,
              repo,
              title,
              // Unassigned on purpose: Scooby Doo skips issues that already have an assignee.
              labels: ["automation", "testing", "backlog:run-alerts", "scooby-snack"],
            }, report);
            core.info(`Opened issue #${issue.data.number}`);
steps:
  - name: Prepare synthetic work
    uses: actions/github-script@v9.0.0
    with:
      script: |
        const fs = require("node:fs");
        const path = require("node:path");
        const { stagePlanIntents } = require(path.join(process.env.RUNNER_TEMP, "gh-aw/actions/work_queue_intents.cjs"));
        const node = (node_key, extra = {}) => ({
          graph_id: `smoke-work-queue:${context.runId}`,
          node_key,
          pool: "smoke-work-queue",
          worker_profile: "smoke-work-queue-worker",
          payload: {
            task: "Complete the synthetic work queue smoke task.",
            smoke: "work-queue-v1",
            resource_scope: {
              version: 1,
              resources: [{
                host: "github.com",
                repository: `${context.repo.owner}/${context.repo.repo}`,
                repository_id: String(context.payload.repository.id),
              }],
            },
            effect_contract: { kind: "none" },
            ...extra,
          },
          depends_on: [],
        });
        // smoke-1 fails its first attempt on purpose; its successors inherit the payload and do the same.
        const plan = { version: 1, nodes: [node("smoke-1", { smoke_mode: "fail-once" }), node("smoke-2"), node("smoke-3")] };
        fs.mkdirSync("/tmp/gh-aw/agent", { recursive: true });
        fs.writeFileSync("/tmp/gh-aw/agent/smoke-work-queue-plan.json", JSON.stringify(plan));
        stagePlanIntents(path.join(process.env.RUNNER_TEMP, "gh-aw/safeoutputs/work-queue/work-queue.intents.jsonl"), plan);
        core.info("Staged three synthetic smoke Work for admission; the agentics-maintenance work queue dispatcher launches their workers");
timeout-minutes: 10
strict: true
features:
  system-prompt: lazy
---

# Work Queue Admission Smoke

Read `/tmp/gh-aw/agent/smoke-work-queue-plan.json`, then call `work_queue_read`
with `{"pool":"smoke-work-queue","limit":8}`. An absent queue is empty. A tool
error is a failure, not an empty backlog.

The trusted preparation step stages the submission of three fresh synthetic
Work (`node_key` `smoke-1` to `smoke-3`, identical payloads except that
`smoke-1` carries `smoke_mode: "fail-once"`). This run only admits Work: it
never claims Work or launches workers. Explain the staged plan; do not submit
again, choose a winner, dispatch, or emit `noop`. Work identity is stable for
this activation, and whole-run reruns are disabled. Never release capacity or
modify other pools.

The scheduled `work_queue_dispatch_smoke_work_queue` job in
`agentics-maintenance.yml` claims the oldest available smoke Work and launches
`smoke-work-queue-worker` runs, at the pool frequency and concurrency from
`.github/workflows/aw.json`. Completed smoke Claims admit queue-routed
continuation successors (two hops per root) and a failed fail-once attempt
returns its Work for one retry, so one admission needs twelve Claims over
several ticks. A pre-activation step reads the ledger and skips this run
while the pool still holds available or claimed smoke Work, so at most one
admission is in flight whatever the dispatch cadence; the pool's pending
limit is only a backstop. The assignment-only smoke worker checks the
synthetic payload and finishes its Claim without resource effects.

Trusted admission verification rejects a missing or blocked submission and any
dispatch; a downstream check that runs whenever activation ran or the pool
gate failed also rejects skipped or failed jobs. A failed check opens an
unassigned `[WorkQueue Health]` issue labelled `scooby-snack`, which the Scooby
Doo work queue hands to the Copilot coding agent. The companion
`smoke-work-queue-monitor` workflow judges dispatch and worker health from the
maintenance dispatcher's Claims; do not wait for workers in this run.

`effect_contract: {kind: "none"}` forbids Claim resource effects, not framework
queue bookkeeping. Queue ledger commits, tracking Issues, labels, and Claim
comments produced by the repository's enabled Issue projection are permitted
smoke effects. Neither agent may create or modify source content or request
other Issue mutations. Never reset or reseed an existing queue.
