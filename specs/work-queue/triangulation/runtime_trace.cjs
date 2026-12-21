// @ts-check
"use strict";

// The runtime_trace op of js_driver.cjs, the refinement leg of spec
// triangulation: replays a WorkQueueV6Trace behavior, concretized by
// plugin.cjs concretizeRuntime, through the work queue Actions runtime
// (actions/setup/js/work_queue_step.cjs steps and the control module) against
// one fake GitHub per case. Before each step the fake's workflow runs follow
// the TLA+ variables run and dispatcher of the state before that step.
//
// Result {steps: [{ok, code?, dispatches, state, artifacts}]}: dispatches are
// the Dispatch IDs a plan minted, state the serialized ledger projection after
// the step, artifacts the records {model, value} the step exchanged with other
// processes (runtime.tsp models).

const crypto = require("node:crypto");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const JS = "../../../actions/setup/js";
const { DEFAULT_BRANCH } = require(`${JS}/work_queue_schema.cjs`);
const { goJSON } = require(`${JS}/work_queue_codec.cjs`);
const { serializeProjection } = require(`${JS}/work_queue_checkpoint.cjs`);
const { createQueueStore } = require(`${JS}/work_queue_store.cjs`);
const { openQueue } = require(`${JS}/work_queue.cjs`);
const { createFakeGitHub } = require(`${JS}/work_queue_fake_github.test_helpers.cjs`);
const { SCENARIO_ENTRIES, runScenarioStep } = require(`${JS}/work_queue_scenario.test_helpers.cjs`);
const { main } = require(`${JS}/work_queue_step.cjs`);
const { stageIntent, stageFinishIntent } = require(`${JS}/work_queue_intents.cjs`);
const { newControlOptions, newCompilerDependencyResolver, reserveDispatches, launchDispatch } = require(`${JS}/work_queue_control.cjs`);
const { POOL, PROFILE, WORKER_WORKFLOW, DISPATCHER_WORKFLOW } = require("./plugin.cjs");
const { errorKey } = require("./js_driver.cjs");

const ENTRY = "runtime_trace";
const HEAD_SHA = "c".repeat(40);
/** Launch allowlist of a generated dispatcher of the one worker (Go dispatcherWorkflowConfig). */
const DISPATCHER_CONFIG = Object.freeze({ workflows: [PROFILE], work_queue_workflows: [PROFILE], aw_context_workflows: [PROFILE], workflow_files: { [PROFILE]: ".lock.yml" } });
const CONTINUATION_MESSAGE = "next";
const CONTINUATION_MAX_DEPTH = 16;
/** The finish summary template of the continuation scenario fixture. */
const PROMPT = "runner/gh-aw/prompts/work_queue_reconciliation_summary.md";

// A runtime_trace step runs as a scenario entry: the scenario helper installs
// the step's environment, globals and clock, then calls step.run(scope).
SCENARIO_ENTRIES[ENTRY] = (step, scope) => /** @type {any} */ step.run(scope);

const sha256 = (/** @type {string} */ text) => crypto.createHash("sha256").update(text).digest("hex");

/** @type {string | undefined} */
let promptTemplate;
function finishPrompt() {
  if (promptTemplate === undefined) {
    const fixture = JSON.parse(fs.readFileSync(path.join(__dirname, "../fixtures/scenarios/S9.json"), "utf8"));
    promptTemplate = /** @type {string} */ fixture.scenario.steps[0].files[PROMPT];
  }
  return promptTemplate;
}

/**
 * A client of the fake whose worker launch POST answers HTTP 500.
 * @param {ReturnType<typeof createFakeGitHub>} fake
 */
function failingLaunchClient(fake) {
  const client = fake.getOctokit("launch-failure");
  if (!client.failingLaunch) {
    client.failingLaunch = true;
    client.hook.wrap("request", (/** @type {any} */ request, /** @type {any} */ options) => {
      if (options.method !== "POST" || !String(options.url).endsWith("/dispatches")) return request(options);
      // The members of Octokit's RequestError the runtime reads.
      const response = { status: 500, url: options.url, headers: {}, data: { message: "injected failure" } };
      throw Object.assign(new Error("injected failure"), { name: "HttpError", status: 500, response });
    });
  }
  return client;
}

/**
 * Replays one runtime_trace case.
 * @param {any} input {repository, constants, steps} of plugin.cjs concretizeRuntime
 */
async function runtimeTrace(input) {
  const { repository, constants, steps } = input;
  const policy = {
    version: 6,
    pending_limit: 4096,
    issues: false,
    effect_scope: repository,
    workers: [PROFILE],
    pools: { [POOL]: { concurrency: constants.Concurrency, max_attempts: constants.MaxAttempts } },
  };
  const attempts = { default: constants.MaxAttempts, pools: {} };
  const fake = createFakeGitHub({ repository, branch: DEFAULT_BRANCH, data: {}, scope: "control" });
  const queueStore = createQueueStore({ store: fake.store(), repository });
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-wq-runtime-trace-")));
  /** @type {string[]} Dispatch IDs by slot */
  const slots = [];
  /** @type {number[]} k of the Plan that reserved each slot */
  const reservedBy = [];
  /** @type {Map<number, {policy: any, allowed: Set<string>, receipt: any}>} reserveDispatches of Plan k */
  const plans = new Map();
  let projection = JSON.parse(serializeProjection((await queueStore.read()).state));

  const dispatchId = (/** @type {number} */ d) => slots[d - 1] ?? `slot:${d}`;
  /** The worker run of slot d: the run its launch recorded, else 2000+d. */
  const workerRun = (/** @type {number} */ d) => projection.dispatches[dispatchId(d)]?.launch?.run_id ?? String(2000 + d);
  const workerEnv = (/** @type {number} */ d, /** @type {number} */ runAttempt) => ({
    GITHUB_RUN_ID: workerRun(d),
    GITHUB_RUN_ATTEMPT: String(runAttempt),
    GITHUB_EVENT_NAME: "workflow_dispatch",
    GITHUB_WORKFLOW_REF: `${repository}/${WORKER_WORKFLOW}@refs/heads/main`,
  });
  const dispatcherEnv = (/** @type {number} */ k) => ({
    GITHUB_RUN_ID: String(1000 + k),
    GITHUB_RUN_ATTEMPT: "1",
    GITHUB_EVENT_NAME: "schedule",
    GITHUB_WORKFLOW_REF: `${repository}/${DISPATCHER_WORKFLOW}@refs/heads/main`,
  });
  const assignment = (/** @type {number} */ d) => ({ inputs: { work_queue_assignment: JSON.stringify({ version: 6, dispatch_id: dispatchId(d) }) } });

  /**
   * The fake's runs before step: worker run of slot d absent (phase none),
   * completed or in progress; the reserving dispatcher attempt completed or
   * in progress. A maintain step judges only its own slot by the TLA+ state.
   * @param {any} step
   */
  function installRuns(step) {
    const runs = fake.object("runs");
    const runAttempts = fake.object("run_attempts");
    for (let d = 1; d <= step.github.run.length; d++) {
      const judged = step.op !== "maintain" || step.slot === d;
      const run = step.github.run[d - 1];
      const id = workerRun(d);
      if (judged && run.phase === "none") delete runs[id];
      else {
        const status = !judged ? "in_progress" : run.phase === "completed" ? "completed" : run.phase === "queued" ? "queued" : "in_progress";
        runs[id] = { id: Number(id), repository: { full_name: repository }, path: WORKER_WORKFLOW, event: "workflow_dispatch", head_sha: HEAD_SHA, status, run_attempt: run.attempt };
      }
      const k = reservedBy[d - 1];
      if (k !== undefined) {
        const status = judged && step.github.dispatcher[d - 1] === "completed" ? "completed" : "in_progress";
        runAttempts[`${1000 + k}/1`] = { id: 1000 + k, run_attempt: 1, status };
      }
    }
  }

  /**
   * Runs fn as a scenario step in its own directory with the policy, env, event and files.
   * @param {string} stepDir
   * @param {any} step
   * @param {{env?: Record<string, string>, event?: any, files?: Record<string, string>}} job
   * @param {(scope: any) => Promise<void>} fn
   */
  async function scenarioStep(stepDir, step, job, fn) {
    await runScenarioStep(fake, { entry: ENTRY, now: step.at, env: { GITHUB_REPOSITORY: repository, ...job.env }, event: job.event, files: job.files, run: fn }, { dir: stepDir, policy });
  }

  /**
   * Runs work_queue_step.cjs main(name) in a scenario step; a failure is the step's code.
   * @param {any} outcome
   */
  const stepMain = (outcome, /** @type {string} */ name, /** @type {Record<string, any>} */ options) => async (/** @type {any} */ scope) => {
    const exit = await main(name, options, scope.runtime());
    if (exit !== 0) fail(outcome, scope.core.records.failed[0] ?? `${name} failed`);
  };

  /** Runs fn with the scope's runtime; a thrown error is the step's code. */
  const direct = (/** @type {any} */ outcome, /** @type {(runtime: any) => Promise<void>} */ fn) => async (/** @type {any} */ scope) => {
    const runtime = scope.runtime();
    try {
      await fn(runtime);
    } catch (error) {
      fail(outcome, errorKey(error));
    } finally {
      runtime.close();
    }
  };

  /** Dispatcher control options of Plan k (Go dispatchPoolTick). */
  async function dispatcherOptions(/** @type {any} */ runtime, /** @type {any} */ dispatchClient) {
    const resolver = await newCompilerDependencyResolver(runtime, runtime.github("queue"));
    return newControlOptions(runtime, { config: DISPATCHER_CONFIG, policy: runtime.policy(), role: "dispatcher", roleSet: true, resolver, dispatchClient });
  }

  /**
   * @param {number} index
   * @param {any} step
   * @param {{ok: boolean, code?: string, dispatches: string[], artifacts: {model: string, value: any}[]}} outcome
   */
  async function runStep(index, step, outcome) {
    const d = step.slot;
    const stepDir = path.join(dir, String(index));
    fs.mkdirSync(stepDir);
    switch (step.op) {
      case "submit": {
        const file = path.join(stepDir, "intents.jsonl");
        const env = { GH_AW_WORK_QUEUE_INTENTS: file, GH_AW_WORK_QUEUE_ROLE: "dispatcher", GH_AW_WORK_QUEUE_CONTROL_CONFIG: goJSON(DISPATCHER_CONFIG), GH_AW_WORK_QUEUE_DISPATCH_BUDGET: "0" };
        stageIntent(file, { version: 6, intent_id: `intent:submit-${index}`, kind: "submit", parameters: { nodes: [step.node] } });
        outcome.artifacts.push(...stagedLines(file, "ControlIntent"));
        await scenarioStep(stepDir, step, { env }, stepMain(outcome, "controls", {}));
        return;
      }
      case "cancel": {
        // An operator action; the operator command stays in Go.
        const queue = openQueue({ store: fake.store(), repository, branch: DEFAULT_BRANCH, actor: { role: "administrator", repository }, attempts, pendingLimit: policy.pending_limit, now: () => step.at });
        await queue.cancelWork([step.work_id], "operator");
        return;
      }
      case "garbage":
        await scenarioStep(
          stepDir,
          step,
          {},
          direct(outcome, async runtime => {
            await runtime.queue("reconciler").collectGarbage(step.pool, step.at);
          })
        );
        return;
      case "plan":
        await scenarioStep(
          stepDir,
          step,
          { env: dispatcherEnv(step.k) },
          direct(outcome, async runtime => {
            const options = await dispatcherOptions(runtime, fake.getOctokit("dispatch"));
            const reserved = await reserveDispatches(options, { pool: POOL, max_claims: 1, max_dispatches: 1 }, 1);
            plans.set(step.k, { policy: reserved.policy, allowed: reserved.allowed, receipt: reserved.receipt });
            outcome.dispatches = reserved.dispatches.map((/** @type {any} */ dispatch) => dispatch.dispatch_id);
            outcome.artifacts.push({ model: "ControlReceipt", value: reserved.receipt });
          })
        );
        return;
      case "launch":
        await scenarioStep(
          stepDir,
          step,
          { env: dispatcherEnv(step.k) },
          direct(outcome, async runtime => {
            const plan = plans.get(step.k);
            if (!plan) throw new Error(`no plan ${step.k} reserved slot ${d}`);
            const options = await dispatcherOptions(runtime, step.outcome === "failed" ? failingLaunchClient(fake) : fake.getOctokit("dispatch"));
            const dispatch = (await runtime.queue("dispatcher").read()).state.dispatches[dispatchId(d)];
            const launch = await launchDispatch(options, plan.policy, dispatch, plan.allowed);
            outcome.artifacts.push({ model: "ControlReceipt", value: { ...plan.receipt, launches: [launch] } });
          })
        );
        return;
      case "bind": {
        const snapshot = path.join(stepDir, "snapshot.json");
        const env = { ...workerEnv(d, step.run_attempt), GH_AW_WORK_QUEUE_SNAPSHOT: snapshot };
        await scenarioStep(stepDir, step, { env, event: assignment(d) }, stepMain(outcome, "snapshot", { requireAssignment: true }));
        if (fs.existsSync(snapshot)) outcome.artifacts.push({ model: "SnapshotEnvelope", value: JSON.parse(fs.readFileSync(snapshot, "utf8")) });
        return;
      }
      case "finish": {
        const dispatch = projection.dispatches[dispatchId(d)];
        const claim = dispatch ? projection.claims[dispatch.claims[0]] : null;
        const intents = path.join(stepDir, "finish.jsonl");
        stageFinishIntent(intents, claim?.handle ?? "", step.outcome);
        outcome.artifacts.push(...stagedLines(intents, "FinishIntent"));
        /** @type {Record<string, string>} */
        const env = {
          ...workerEnv(d, step.run_attempt),
          GH_AW_WORK_QUEUE_FINISH_INTENT: intents,
          GH_AW_WORK_QUEUE_EFFECTS: "$DIR/effects.jsonl",
          GH_AW_WORK_QUEUE_FAILURE_NOTES: "$DIR/notes.jsonl",
        };
        /** @type {Record<string, string>} */
        const files = { [PROMPT]: finishPrompt() };
        if (step.continuation && claim) {
          // The agent requested a continuation and the manager accepted it (receipt).
          const output = JSON.stringify({ items: [{ type: "request_continuation", message: CONTINUATION_MESSAGE }], errors: [] });
          const inbound = projection.works[claim.work_id]?.continuation;
          const available = inbound ? Math.min(CONTINUATION_MAX_DEPTH, inbound.remaining) : CONTINUATION_MAX_DEPTH;
          const receipt = { claim_handle: claim.handle, claim_id: claim.claim_id, message_sha256: sha256(CONTINUATION_MESSAGE), status: available > 0 ? "ready" : "depth_limit" };
          files["agent_output.json"] = output;
          Object.assign(env, {
            GH_AW_AGENT_OUTPUT: "$DIR/agent_output.json",
            GH_AW_CONTINUATION_EVIDENCE: `${env.GITHUB_RUN_ID}:${step.run_attempt}:${sha256(output)}`,
            GH_AW_CONTINUATION_ROUTE: "workqueue",
            GH_AW_CONTINUATION_MAX_DEPTH: String(CONTINUATION_MAX_DEPTH),
            GH_AW_WORK_QUEUE_CONTINUATIONS: JSON.stringify([receipt]),
          });
        }
        await scenarioStep(stepDir, step, { env, event: assignment(d), files }, stepMain(outcome, "finish", { requireAssignment: true }));
        return;
      }
      case "terminate":
        await scenarioStep(stepDir, step, { env: workerEnv(d, step.run_attempt), event: assignment(d) }, stepMain(outcome, "terminate", {}));
        return;
      case "maintain":
        await scenarioStep(stepDir, step, {}, stepMain(outcome, "maintain", {}));
        return;
      default:
        throw new Error(`unknown runtime_trace step ${JSON.stringify(step.op)}`);
    }
  }

  try {
    const results = [];
    for (const [index, step] of steps.entries()) {
      installRuns(step);
      /** @type {{ok: boolean, code?: string, dispatches: string[], artifacts: {model: string, value: any}[]}} */
      const outcome = { ok: true, dispatches: [], artifacts: [] };
      try {
        await runStep(index, step, outcome);
      } catch (error) {
        fail(outcome, errorKey(error));
      }
      for (const id of outcome.dispatches) {
        slots.push(id);
        reservedBy.push(step.k);
      }
      const state = serializeProjection((await queueStore.read()).state);
      projection = JSON.parse(state);
      // Records cross a process boundary as JSON.
      const artifacts = outcome.artifacts.map(artifact => ({ model: artifact.model, value: JSON.parse(JSON.stringify(artifact.value)) }));
      results.push({ ok: outcome.ok, ...(outcome.code === undefined ? {} : { code: outcome.code }), dispatches: outcome.dispatches, state, artifacts });
    }
    return { steps: results };
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

/**
 * The records of a staged JSONL file as artifacts of model.
 * @param {string} file
 * @param {string} model
 */
function stagedLines(file, model) {
  return fs
    .readFileSync(file, "utf8")
    .split("\n")
    .filter(line => line !== "")
    .map(line => ({ model, value: JSON.parse(line) }));
}

/**
 * Marks a step failed with code (its first failure wins).
 * @param {{ok: boolean, code?: string}} outcome
 * @param {string} code
 */
function fail(outcome, code) {
  if (!outcome.ok) return;
  outcome.ok = false;
  outcome.code = code;
}

module.exports = { runtimeTrace };
