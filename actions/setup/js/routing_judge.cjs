// @ts-check
/// <reference types="@actions/github-script" />
"use strict";

const fs = require("node:fs");
const { isAgentExecutionEvent, isKnownAgentErrorCategory } = require("./agent_execution.cjs");
const { DecisionsModelUnavailableError } = require("./decisions_client.cjs");
const { EVALS_OUTPUT_PATH, EVALS_STATUS_PATH, EVALS_USAGE_PATH, ROUTING_JUDGE_IDS } = require("./evals_constants.cjs");
const { EVALS_REASON_CODES } = require("./evals_status.cjs");
const { iterateJsonl } = require("./jsonl_helpers.cjs");
const { resolveModelWithFallback } = require("./model_fallback.cjs");
const { BRANCH_PREFIX, RUNS_FILE } = require("./push_routing_history.cjs");
const { classifyJudgeExecution, evalsChoiceQuestion, requestEvalsDecisions, writeEvalsExecutionEvidence, writeNotEvaluatedStatus } = require("./run_evals.cjs");
const { stripFrameworkSystemBlock } = require("./setup_threat_detection.cjs");

const [QUALITY_ID, ENVIRONMENT_ID] = ROUTING_JUDGE_IDS;
const QUALITY = "Did the run do what the instructions asked, correctly and within their rules? Answer NO only for a clear mistake or omission a maintainer would have to fix.";
const ENVIRONMENT =
  "Was this failure caused by something no model could get past, such as the code, the setup, permissions or a limit too low for the task? A limit such as the call or credit cap is too low only if no model has recently finished within it: if a different model passed recently under the same limits, answer NO.";

/** @param {string} relative */
function readAgentFile(relative) {
  try {
    return fs.readFileSync(`/tmp/gh-aw/${relative}`, "utf8");
  } catch (error) {
    if (error && typeof error === "object" && "code" in error && error.code === "ENOENT") return "";
    throw error;
  }
}

async function readRecentRuns() {
  const generation = process.env.GH_AW_ROUTING_GENERATION;
  if (!generation) {
    core.warning("Cannot compare routing history without the current workflow generation");
    return [];
  }
  try {
    const { data } = await github.rest.repos.getContent({
      ...context.repo,
      path: RUNS_FILE,
      ref: BRANCH_PREFIX + process.env.GH_AW_ROUTING_WORKFLOW,
    });
    if (!("content" in data) || typeof data.content !== "string") throw new Error("Missing routing history content");
    const text = Buffer.from(data.content, data.encoding === "base64" ? "base64" : "utf8").toString("utf8");
    return [...iterateJsonl(text, { strict: true })]
      .filter(row => row.generation === generation)
      .slice(-20)
      .map(({ number, pair, outcome, counted, note, errors }) => ({
        number,
        pair: typeof pair === "string" ? pair.slice(pair.lastIndexOf("/") + 1) : null,
        outcome,
        counted,
        note: typeof note === "string" ? note : null,
        errors: Array.isArray(errors) ? errors.filter(isKnownAgentErrorCategory) : undefined,
      }));
  } catch (error) {
    if (error && typeof error === "object" && "status" in error && error.status === 404) {
      core.info("No prior routing history for the judge");
    } else {
      core.warning("Could not read recent routing history for the judge");
    }
    return [];
  }
}

/** @param {unknown} pair */
function baseModel(pair) {
  return typeof pair === "string"
    ? pair
        .slice(pair.lastIndexOf("/") + 1)
        .split("@", 1)[0]
        .toLowerCase()
    : "";
}

/** @param {Array<string | null>} pairs @param {unknown} wireModel */
function modelLabels(pairs, wireModel) {
  const current = baseModel(wireModel);
  const models = [...new Set([...pairs.map(baseModel), current].filter(Boolean))];
  const labels = new Map(models.map((model, index) => [model, `Model ${String.fromCharCode(65 + index)}`]));
  const pattern = models
    .sort((a, b) => b.length - a.length)
    .map(name => name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))
    .join("|");
  const matchingNames = pattern ? new RegExp(pattern, "gi") : null;
  return {
    current: labels.get(current) ?? null,
    /** @param {string} text */
    anonymous: text => (matchingNames ? text.replace(matchingNames, "the model") : text),
    /** @param {string} text */
    labeled: text => (matchingNames ? text.replace(matchingNames, name => labels.get(name.toLowerCase()) ?? name) : text),
  };
}

function readErrorCategories() {
  try {
    const execution = [...iterateJsonl(readAgentFile("agent-errors.jsonl"), { strict: true })].filter(isAgentExecutionEvent).at(-1);
    return execution?.data.categories.filter(isKnownAgentErrorCategory) ?? [];
  } catch {
    core.warning("Could not read agent error categories for the routing judge");
    return [];
  }
}

async function buildEvidence() {
  const outcome = JSON.parse(readAgentFile("agent/awf-routing-outcome.json") || "null");
  if (!baseModel(outcome?.wire_model)) {
    core.warning("Skipping the routing judge because the current model identity is unavailable for evidence anonymization");
    return null;
  }
  const prompt = readAgentFile("aw-prompts/prompt.txt");
  const instructions = stripFrameworkSystemBlock(prompt) ?? prompt;
  const outputs = readAgentFile("agent_output.json");
  const log = readAgentFile("agent-stdio.log")
    .replace(/\r?\n$/, "")
    .split(/\r?\n/)
    .slice(-100)
    .join("\n");
  const runs = await readRecentRuns();
  const labels = modelLabels(
    runs.map(run => run.pair),
    outcome?.wire_model
  );
  return {
    quality: { instructions: labels.anonymous(instructions).slice(0, 20_000), proposed_outputs: labels.anonymous(outputs).slice(0, 20_000) },
    environment: {
      instructions: labels.labeled(instructions).slice(0, 20_000),
      agent_job_result: process.env.GH_AW_AGENT_RESULT,
      error_categories: readErrorCategories().map(labels.labeled),
      log_tail: labels.labeled(log).slice(-16_000),
      this_run_model: labels.current,
      recent_runs: runs.map(run => ({ ...run, pair: run.pair && labels.labeled(run.pair), note: run.note && labels.labeled(run.note), errors: run.errors?.map(labels.labeled) })),
    },
  };
}

async function main() {
  try {
    if (fs.existsSync(EVALS_STATUS_PATH)) {
      core.info("Skipping the routing judge because workflow evals were not evaluated");
      return;
    }
    if (JSON.parse(readAgentFile("agent_execution.json") || "null")?.state !== "started") {
      core.info("Skipping the routing judge because the agent did not start");
      return;
    }
    const inputs = await buildEvidence();
    if (!inputs) return;
    const { quality, environment } = inputs;
    const questions = [
      { id: QUALITY_ID, text: QUALITY, input: quality, fields: "instructions and proposed_outputs" },
      { id: ENVIRONMENT_ID, text: ENVIRONMENT, input: environment, fields: "instructions, agent_job_result, error_categories, log_tail, this_run_model and recent_runs" },
    ];
    let evidence = writeEvalsExecutionEvidence("started");
    const model = resolveModelWithFallback(process.env, "GH_AW_EVALS_MODEL") || "";
    let unavailable = 0;
    for (const { id, text, input, fields } of questions) {
      try {
        const response = await requestEvalsDecisions([evalsChoiceQuestion(id, text, fields)], input);
        const answer = response.answers[0];
        if (answer.type === "refusal") core.warning(`Decisions refused eval '${id}'; recording UNKNOWN`);
        fs.appendFileSync(
          EVALS_OUTPUT_PATH,
          JSON.stringify({ id, question: text, answer: answer.type === "choice" ? answer.choice : "UNKNOWN", model: response.model || model, timestamp: new Date().toISOString(), runid: evidence.run_id }) + "\n"
        );
      } catch (error) {
        if (error instanceof DecisionsModelUnavailableError) unavailable++;
        // JSON errors can quote the response body; never print evidence or responses.
        core.warning(`Routing judge did not record '${id}'${error instanceof DecisionsModelUnavailableError ? ": Decisions model unavailable" : ""}`);
      }
    }
    if (!fs.existsSync(EVALS_OUTPUT_PATH) && !fs.existsSync(EVALS_USAGE_PATH) && !fs.existsSync(EVALS_STATUS_PATH)) {
      const allUnavailable = unavailable === questions.length;
      if (allUnavailable) evidence = writeEvalsExecutionEvidence(EVALS_REASON_CODES.MODEL_UNAVAILABLE);
      writeNotEvaluatedStatus({ model, runID: evidence.run_id, runAttempt: evidence.run_attempt, ...classifyJudgeExecution(allUnavailable ? "success" : "failure", evidence) });
    }
  } catch {
    core.warning("Routing judge could not prepare evidence or record its status");
  }
}

module.exports = { main };
