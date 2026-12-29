// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { findPiDoubleDash, loadPiSDK, resolvePiPackageFile, preparePiRuntime, nativePiProvider, PI_VALUE_FLAGS } = require("./pi_runtime.cjs");
const { skillArgs } = require("./pi_workflow_skills.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");

/** @param {string[]} args @returns {string[]} */
function rpcArgs(args) {
  const stopIndex = findPiDoubleDash(args);
  const limit = stopIndex >= 0 ? stopIndex : args.length;
  const result = [];
  for (let i = 0; i < limit; i++) {
    const arg = args[i];
    if (arg === "--print" || arg === "-p") continue;
    if (arg === "--mode") {
      if (i + 1 < limit && !args[i + 1].startsWith("-")) i++;
      continue;
    }
    if (arg.startsWith("--mode=")) continue;
    if (PI_VALUE_FLAGS.has(arg) && i + 1 < limit) {
      result.push(arg, args[++i]);
      continue;
    }
    result.push(arg);
  }
  if (stopIndex >= 0) result.push(...args.slice(stopIndex));
  return result;
}

/** @param {{ sdk?: any, cliPath?: string, emit?: (event: any) => void }} [options] */
async function main(options = {}) {
  const sdk = options.sdk || (await loadPiSDK());
  const emit = options.emit || (event => process.stdout.write(JSON.stringify(event) + "\n"));
  const { agentDir, config, routingSelection, skillPaths, durableSession } = preparePiRuntime();
  const cwd = process.env.GH_AW_ENGINE_CWD || process.env.GITHUB_WORKSPACE || process.cwd();
  const promptPath = process.env.GH_AW_PI_USER_PROMPT || process.env.GH_AW_PROMPT;
  if (!promptPath) throw new Error("GH_AW_PROMPT is required");
  if (routingSelection) {
    process.env.GH_AW_PI_MODEL = `aw-gateway/${routingSelection.wire_model}`;
    process.env.GH_AW_PI_NATIVE_PROVIDER = "aw-gateway";
  }
  const configuredModel = process.env.GH_AW_PI_MODEL || "";
  const slash = configuredModel.indexOf("/");
  const provider = process.env.GH_AW_PI_NATIVE_PROVIDER || nativePiProvider(slash >= 0 ? configuredModel.slice(0, slash) : "copilot");
  const modelId = slash >= 0 ? configuredModel.slice(slash + 1) : configuredModel;
  const hasGatewayModels = fs.existsSync(path.join(agentDir, "models.json"));
  const model = hasGatewayModels ? `aw-gateway/${modelId}` : `${provider}/${modelId}`;
  const args = rpcArgs(JSON.parse(process.env.GH_AW_PI_ARGS || '["--no-session","--no-approve"]'));
  if (durableSession) {
    const dashIndex = findPiDoubleDash(args);
    const optionEnd = dashIndex >= 0 ? dashIndex : args.length;
    const ephemeral = args.slice(0, optionEnd).indexOf("--no-session");
    if (ephemeral >= 0) args.splice(ephemeral, 1);
    const updatedDash = findPiDoubleDash(args);
    const insertAt = updatedDash >= 0 ? updatedDash : args.length;
    if (!args.slice(0, insertAt).includes("--session")) {
      args.splice(insertAt, 0, "--session-dir", durableSession.directory, "--session", durableSession.file);
    }
  }
  const stopIndex = findPiDoubleDash(args);
  const limit = stopIndex >= 0 ? stopIndex : args.length;
  const stripGatewayOverrides = Boolean(routingSelection || (configuredModel && hasGatewayModels));
  /** @type {string[]} */
  const normalizedArgs = [];
  for (let i = 0; i < limit; i++) {
    const arg = args[i];
    if (stripGatewayOverrides && (arg === "--model" || arg === "-m" || arg === "--provider") && i + 1 < limit) {
      i++;
      continue;
    }
    if (stripGatewayOverrides && (arg.startsWith("--model=") || arg.startsWith("-m=") || arg.startsWith("--provider="))) {
      continue;
    }
    if (arg.startsWith("--thinking=")) {
      normalizedArgs.push("--thinking", arg.slice("--thinking=".length));
      continue;
    }
    if (PI_VALUE_FLAGS.has(arg) && i + 1 < limit) {
      normalizedArgs.push(arg, args[++i]);
      continue;
    }
    normalizedArgs.push(arg);
  }
  const managedArgs = [...skillArgs(skillPaths)];
  const actionsDir = process.env.RUNNER_TEMP ? path.join(process.env.RUNNER_TEMP, "gh-aw/actions") : __dirname;
  for (const file of ["pi_provider.cjs", "pi_steering_extension.cjs", "pi_tool_policy.cjs", "pi_subagent_extension.cjs"]) managedArgs.push("--extension", path.join(actionsDir, file));
  for (const builtin of ["mcp", "codemode", "tool-search"]) managedArgs.push("--extension", `builtin:${builtin}`);
  if (process.env.GH_AW_PI_SYSTEM_PROMPT) managedArgs.push("--append-system-prompt", process.env.GH_AW_PI_SYSTEM_PROMPT);
  const finalArgs = [...normalizedArgs, ...managedArgs, ...(stopIndex >= 0 ? args.slice(stopIndex) : [])];
  const client = new sdk.RpcClient({ cliPath: options.cliPath || resolvePiPackageFile("dist/bundle/cli.js"), cwd, args: finalArgs, ...(configuredModel ? { model } : {}) });
  let settled = false;
  let terminalFailure = false;
  const unsubscribe = client.onEvent(event => {
    emit(event);
    if (event.type === "agent_settled") settled = true;
    if (event.type === "message_end" && event.message?.role === "assistant") terminalFailure = ["error", "aborted"].includes(event.message.stopReason);
    if (event.type === "extension_error") terminalFailure = true;
  });
  try {
    await client.start();
    const state = await client.getState();
    if (durableSession?.id && state.sessionId !== durableSession.id) throw new Error("Pi RPC did not resume the exact durable session");
    emit({ type: "session", version: 3, id: state.sessionId, cwd });
    const disposition = await client.prompt(fs.readFileSync(promptPath, "utf8"));
    if (disposition !== "handled" && !settled) {
      const minutes = Number(process.env.GH_AW_TIMEOUT_MINUTES || "30");
      if (!Number.isFinite(minutes) || minutes <= 0) throw new Error("GH_AW_TIMEOUT_MINUTES must be positive");
      await client.waitForIdle(minutes * 60_000);
    }
    if (terminalFailure) throw new Error("Pi RPC inference ended with an error; see the streaming log");
    if (config.session?.export) await client.exportHtml(path.join(agentDir, "session.html"));
  } finally {
    unsubscribe();
    await client.stop();
    const diagnostics = client.getStderr();
    if (diagnostics) process.stderr.write(diagnostics);
  }
}

if (require.main === module) {
  main().catch(error => {
    process.stderr.write(`[pi-rpc-driver] ${getErrorMessage(error)}\n`);
    process.exitCode = 1;
  });
}

module.exports = { main, rpcArgs };
