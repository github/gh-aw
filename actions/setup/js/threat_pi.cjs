// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { getErrorMessage } = require("./error_helpers.cjs");
const { parsePiConfig } = require("./pi_runtime.cjs");

// Reuse Pi's gateway model resolution and SDK execution. The detector gets a
// fresh runtime directory, its own prompt, and no main-agent session or skills.
async function main({ prepareModels = require("./pi_models_json.cjs").main, runAgent = require("./pi_agent_core_driver.cjs").main } = {}) {
  const env = process.env;
  if (!env.GH_AW_PROMPT || !env.GH_AW_ENGINE_CWD) throw new Error("Missing Pi detector prompt or working directory");
  if (!env.THREAT_DETECTION_REASONS_FILE) throw new Error("Missing Pi detector reasons file");
  const { model } = parsePiConfig();
  const agentDir = fs.mkdtempSync(path.join(env.GH_AW_ENGINE_CWD, "pi-"));
  Object.assign(env, {
    PI_CODING_AGENT_DIR: agentDir,
    GH_AW_PI_STAGING_DIR: path.join(agentDir, "staging"),
    GH_AW_PI_MODEL_FILE: path.join(agentDir, "model"),
    GH_AW_PI_MODELS_JSON_PATH: path.join(agentDir, "models.json"),
    GH_AW_PI_TOOL_BUDGET_DIR: path.join(agentDir, "tool-budget"),
    GH_AW_PI_BARE: "true",
    GH_AW_PI_CONFIG: JSON.stringify({ model }),
    GH_AW_PI_TOOL_POLICY: JSON.stringify({ bash: ["threat_detection_result"], edit: [env.THREAT_DETECTION_REASONS_FILE] }),
    GH_AW_PI_USER_PROMPT: env.GH_AW_PROMPT,
    GH_AW_PI_SYSTEM_PROMPT: "",
    GH_AW_PI_ARGS: "[]",
    GH_AW_PI_SUBAGENT_ARGS: "[]",
    GH_AW_MODEL_ROUTING: "",
  });
  delete env.GH_AW_SYSTEM_PROMPT_MODE;
  delete env.GH_AW_DURABLE_STORAGE;
  await prepareModels();
  // Model setup reports some configuration errors via exitCode instead of a
  // throw. Never let the SDK silently choose a different model after failure.
  if (process.exitCode || !fs.existsSync(path.join(agentDir, "models.json"))) throw new Error("Pi detector provider configuration failed");
  await runAgent();
}

if (require.main === module) {
  main().catch(error => {
    process.stderr.write(`[pi-detector] ${getErrorMessage(error)}\n`);
    process.exitCode = 1;
  });
}

module.exports = { main };
