// @ts-check
"use strict";

// Entry point of every compiled work queue step: main("<step>", options) runs
// one STEPS entry with the github-script runtime.

const { createRuntime } = require("./work_queue_runtime.cjs");

/**
 * @typedef {{requireAssignment?: boolean, projectIssues?: boolean, snapshot?: string, visibleWorkIdsFile?: string}} StepOptions
 * @typedef {{options: string[], run(runtime: any, options: StepOptions): Promise<unknown>}} Step
 */

/**
 * A step running exported function name of module with (runtime, options).
 * @param {string} module
 * @param {string} name
 * @param {string[]} [options]
 * @returns {Step}
 */
function step(module, name, options = []) {
  return { options, run: (runtime, values) => require(module)[name](runtime, values) };
}

/** @type {Readonly<Record<string, Step>>} */
const STEPS = Object.freeze({
  backoff: step("./work_queue_backoff.cjs", "runBackoffStep"),
  "collect-intents": step("./work_queue_intents.cjs", "runCollectIntentsStep"),
  controls: step("./work_queue_control.cjs", "runControlsStep", ["requireAssignment"]),
  dispatch: step("./work_queue_dispatcher.cjs", "runDispatcherTick"),
  finish: step("./work_queue_finish.cjs", "runFinishStep", ["requireAssignment"]),
  "issue-event": step("./work_queue_issues.cjs", "handleIssueEvent"),
  maintain: step("./work_queue_reconcile.cjs", "runMaintainStep", ["projectIssues"]),
  "prepare-claim-adapter": step("./work_queue_adapters.cjs", "runPrepareClaimAdapter"),
  schedule: step("./work_queue_dispatcher.cjs", "runScheduleStep"),
  snapshot: step("./work_queue_snapshot.cjs", "runSnapshotStep", ["requireAssignment", "visibleWorkIdsFile"]),
  summary: step("./work_queue_summary.cjs", "runSummaryStep", ["snapshot"]),
  terminate: step("./work_queue_reconcile.cjs", "runTerminateStep"),
});

/**
 * Runs step name; a failure is reported with core.setFailed and resolves 1, as
 * does a step resolving 1 after reporting its own errors.
 * @param {string} name
 * @param {StepOptions} [options]
 * @param {ReturnType<typeof createRuntime>} [runtime]
 * @returns {Promise<0 | 1>}
 */
async function main(name, options = {}, runtime = createRuntime()) {
  try {
    const spec = Object.hasOwn(STEPS, name) ? STEPS[name] : undefined;
    if (!spec) {
      throw new Error(`unknown work queue step "${name}"`);
    }
    const unknown = Object.keys(options).find(key => !spec.options.includes(key));
    if (unknown !== undefined) {
      throw new Error(`unknown work queue step option "${unknown}"`);
    }
    // A step that reported its own errors resolves 1 (Go ExitError).
    return (await spec.run(runtime, options)) === 1 ? 1 : 0;
  } catch (error) {
    runtime.core.setFailed(error instanceof Error ? error.message : String(error));
    return 1;
  } finally {
    runtime.close();
  }
}

module.exports = { STEPS, main };
