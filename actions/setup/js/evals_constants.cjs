"use strict";

const EVALS_OUTPUT_PATH = "/tmp/gh-aw/evals.jsonl";
// A not-evaluated marker rules out workflow answers, not a routing verdict.
const EVALS_STATUS_FILENAME = "evals_status.json";
const EVALS_STATUS_PATH = `/tmp/gh-aw/${EVALS_STATUS_FILENAME}`;
const EVALS_EXECUTION_EVIDENCE_PATH = "/tmp/gh-aw/evals/execution.json";
const EVALS_USAGE_PATH = "/tmp/gh-aw/evals_token_usage.jsonl";
const ROUTING_JUDGE_IDS = /** @type {const} */ ["routing_quality", "routing_environment"];

module.exports = { EVALS_OUTPUT_PATH, EVALS_STATUS_FILENAME, EVALS_STATUS_PATH, EVALS_EXECUTION_EVIDENCE_PATH, EVALS_USAGE_PATH, ROUTING_JUDGE_IDS };
