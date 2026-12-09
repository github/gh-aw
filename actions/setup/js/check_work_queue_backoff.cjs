// @ts-check
/// <reference types="@actions/github-script" />
// @safe-outputs-exempt USE-001 — errors are raised via queueError(code, message) from work_queue_codec.cjs and carry stable work-queue protocol codes, not the E/ERR_ catalog codes.
"use strict";

const { queueError } = require("./work_queue_codec.cjs");
const { parseBackoffConfig, producerBackoff } = require("./work_queue_backoff.cjs");
const { writeDenialSummary } = require("./pre_activation_summary.cjs");

/**
 * Pre-activation gate of a scheduled work-queue dispatcher: a backed-off scheduled
 * run skips activation until its doubled schedule fires.
 */
async function main() {
  const config = parseBackoffConfig(process.env.GH_AW_WORK_QUEUE_BACKOFF);
  if (!config) throw queueError("backoff_invalid", "GH_AW_WORK_QUEUE_BACKOFF is missing; recompile the workflow");
  const decision = await producerBackoff({ githubClient: github, context, core, config });
  core.setOutput("work_queue_backoff_ok", decision.produce ? "true" : "false");
  if (!decision.produce) {
    await writeDenialSummary(
      `Work queue backoff: ${decision.pending} pending Work submitted by this workflow (backoff-size ${config.size}).`,
      "Wait for the queue to drain, or raise `tools.work-queue.backoff-size` in the workflow frontmatter."
    );
  }
}

module.exports = { main };
