// @ts-check
// @safe-outputs-exempt USE-001 — Copilot SDK session runner, not a safe-output handler; it only reads the safe-outputs file to detect a terminal item, and its configuration errors are plain Errors, so the E001-E010 handler error codes do not apply.

/**
 * Copilot SDK Session Runner
 *
 * Runs a single Copilot agentic session using the @microsoft/copilot-sdk.
 * Serializes all SDK session events to a JSONL file so that
 * unified_session.cjs can collect them for the unified session step summary.
 *
 * Retains native non-ephemeral events and selected ephemeral conversation,
 * accounting, failure and workflow observations. Tool enrichment and canonical
 * conversion are performed by copilot_session.cjs, not the native capture.
 * Assistant turn events also control the idle watchdog.
 *
 * The JSONL file is written to:
 *   /tmp/gh-aw/sandbox/agent/logs/copilot-session-state/{sessionId}/events.jsonl
 * which mirrors the path that copy_copilot_session_state.sh produces and that
 * unified_session.cjs reads.
 *
 * Consumed directly by copilot_sdk_driver.cjs (the built-in gh-aw driver) and
 * available to any custom driver that wants the same session lifecycle and JSONL
 * telemetry without duplicating the implementation.
 */

"use strict";

const { getErrorMessage } = require("./error_helpers.cjs");
const { TMP_GH_AW_PATH } = require("./constants.cjs");
const fs = require("fs");
const path = require("path");
const { openDurableSession } = require("./durable_native_session.cjs");
const { nativeSkillPaths } = require("./system_prompt_skills.cjs");
const { isDeepStrictEqual } = require("node:util");
const { buildCopilotSDKPermissionHandler, buildShellSearchNote, getEnvPositiveIntOrDefault, parseMaxToolDenialsLimit, MAX_TOOL_DENIALS_DEFAULT } = require("./copilot_sdk_permissions.cjs");
const { buildCopilotSDKSessionToolConfig } = require("./copilot_sdk_tool_config.cjs");
const { buildCopilotSDKToolCallBudget } = require("./copilot_sdk_tool_budget.cjs");
const { resolveModelWithFallback } = require("./model_fallback.cjs");
const { COPILOT_WORKFLOW_EVENT_TYPES } = require("./copilot_workflow_events.cjs");
const { copilotSessionContext, getCopilotMessageRefusal } = require("./copilot_session.cjs");
const { defaultCopilotSDKAgentsBaseDir, loadCopilotSDKCustomAgents } = require("./extract_inline_sub_agents.cjs");
const { qualifyModelForMultiProvider, parseMultiProviderJson } = require("./copilot_sdk_multi_provider.cjs");
const { isRoutingReasoningEffort } = require("./copilot_routing_effort.cjs");
const { COPILOT_MODEL_VERIFICATION_EXIT_CODE, createCopilotSDKModelObserver, copilotSessionStateDirectories } = require("./copilot_model_selection.cjs");
const { WORKFLOW_TOOL_PERMISSION_DENIED_EXIT_CODE } = require("./permission_denied_helpers.cjs");
const { isOutputTokenTruncatedTurn, isTaskInteraction } = require("./output_token_exhaustion.cjs");
const { hasTerminalSafeOutput } = require("./safeoutputs_cli.cjs");
const { hasCybersecurityPolicyRejectionPrefix } = require("./github_provider_policy_rejection.cjs");

const CAPTURED_EPHEMERAL_EVENTS = new Set([
  ...COPILOT_WORKFLOW_EVENT_TYPES,
  "assistant.usage",
  "assistant.message_delta",
  "assistant.reasoning_delta",
  "model.call_failure",
  "model.call_final_result",
  "model.call_finished",
  "session.compaction_start",
  "session.compaction_complete",
]);

// Default timeout for a single sendAndWait call: 10 minutes.
// This is intentionally generous — the headless Copilot CLI has its own internal
// timeouts for individual tool calls and model inference.
// Override via the COPILOT_SDK_SEND_TIMEOUT_MS environment variable.
const SDK_SEND_TIMEOUT_MS_DEFAULT = 10 * 60 * 1000;

// Pattern matching the SDK idle-timeout error emitted when sendAndWait reaches its
// deadline waiting for the session.idle event.  This matches the message format
// "Timeout after <N>ms waiting for session.idle" produced by the Copilot SDK.
// Keep in sync with SDK_SESSION_IDLE_TIMEOUT_PATTERN in copilot_harness.cjs.
const SDK_IDLE_TIMEOUT_PATTERN = /Timeout after \d+ms waiting for session\.idle/;

// Bounded interval, in milliseconds, that the driver waits after the tool-denial
// guard (guard.tool_denials_exceeded) fires before forcing sendAndWait to settle,
// even if session.disconnect() or the in-flight SDK request never resolves on its
// own. Without this, a stalled disconnect/sendAndWait leaves the process hanging
// until the surrounding job's own timeout kicks in (observed up to ~49 minutes).
// Override via the GH_AW_DENIAL_GUARD_TIMEOUT_MS environment variable.
const DENIAL_GUARD_FORCE_EXIT_MS_DEFAULT = 15 * 1000;

// Default idle period for the post-completion watchdog: 30 seconds.
// When the agent has produced output and all tracked tool calls have completed,
// the driver arms a watchdog timer.  If no new SDK events arrive within this
// window, the driver force-disconnects the session and treats it as a successful
// completion — covering the SDK driver bug where sendAndWait never resolves after
// the final tool result is returned.
// 30 s is chosen to be well under typical step timeouts (≥ 5 min) while still
// being long enough to avoid false-positives during legitimate LLM inference gaps
// (the session.on handler disarms the watchdog on every assistant.turn_start event,
// so the timer only fires when the session is truly quiescent: output collected,
// no tool calls in flight, and no active inference turn).
// Override via the GH_AW_SDK_IDLE_MS environment variable.
const SDK_POST_COMPLETION_IDLE_MS_DEFAULT = 30 * 1000;

// The SDK refuses a request above a model's prompt limit, so a price threshold cannot be the limit:
// a run whose first prompt is larger would fail. Each limit is twice the threshold instead, and
// compaction runs at half the SDK's usual 80% and 95%, which is 80% and 95% of the threshold.
const PROMPT_LIMIT_PER_PRICE_THRESHOLD = 2;
const PRICE_AWARE_COMPACTION = { backgroundCompactionThreshold: 0.4, bufferExhaustionThreshold: 0.475 };

const OUTPUT_TOKEN_RECOVERY_PROMPT =
  "Your previous reply hit the output-token limit before it produced any text or tool call, so nothing from it was kept. " +
  "Keep your reasoning brief. Take your next action now, or, if the work is done, emit the required terminal safe output.";

function contentFilterError() {
  return Object.assign(new Error("Copilot model response blocked by content filtering; task completion could not be confirmed."), { code: "content_filter" });
}

/**
 * Extract the prompt text from a resolved args array.
 * Looks for the first occurrence of "-p <value>" or "--prompt <value>".
 *
 * @param {string[]} args - Resolved CLI arguments.
 * @returns {string | null} The prompt text, or null if not found.
 */
function extractPromptFromArgs(args) {
  for (let i = 0; i < args.length - 1; i++) {
    if (args[i] === "-p" || args[i] === "--prompt") {
      return args[i + 1];
    }
  }
  return null;
}

/** @param {string | undefined} serverArgs @param {(message: string) => void} [logger] @returns {boolean} */
function isCopilotSDKBareMode(serverArgs, logger = message => process.stderr.write(`[copilot-sdk] ${message}\n`)) {
  try {
    const args = JSON.parse(serverArgs || "[]");
    if (!Array.isArray(args) || args.some(arg => typeof arg !== "string")) throw new Error("expected a string array");
    return args.includes("--no-custom-instructions");
  } catch (error) {
    logger(`warning: Invalid GH_AW_COPILOT_SDK_SERVER_ARGS: ${getErrorMessage(error)}; using sidecar default args`);
    return false;
  }
}

/** @returns {string} */
function resolveCopilotSDKWorkingDirectory() {
  return path.resolve(process.env.GITHUB_WORKSPACE || process.cwd(), process.env.GH_AW_ENGINE_CWD || ".");
}

/**
 * Parse GH_AW_COPILOT_SDK_SUBAGENT_MODELS: custom agent name → model resolved by the harness.
 * @param {string | undefined} value
 * @returns {Record<string, string>}
 */
function parseSubagentModelsJson(value) {
  if (!value) return {};
  const parsed = JSON.parse(value);
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed) || !Object.values(parsed).every(model => typeof model === "string")) {
    throw new Error("GH_AW_COPILOT_SDK_SUBAGENT_MODELS must map custom agent names to models");
  }
  return parsed;
}

/**
 * Parse GH_AW_COPILOT_SDK_SUBAGENT_EFFORTS: custom agent name → reasoning effort selected by the harness.
 * @param {string | undefined} value
 * @returns {Record<string, string>}
 */
function parseSubagentEffortsJson(value) {
  if (!value) return {};
  let parsed;
  try {
    parsed = JSON.parse(value);
  } catch (error) {
    throw new Error(`GH_AW_COPILOT_SDK_SUBAGENT_EFFORTS must be valid JSON: ${getErrorMessage(error)}`, { cause: error });
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed) || !Object.values(parsed).every(effort => typeof effort === "string" && isRoutingReasoningEffort(effort))) {
    throw new Error("GH_AW_COPILOT_SDK_SUBAGENT_EFFORTS must map custom agent names to valid reasoning efforts");
  }
  return parsed;
}

/**
 * Run a Copilot agentic session using the @microsoft/copilot-sdk.
 *
 * Connects to the already-running headless Copilot CLI server at sdkUri, creates
 * a session, sends the prompt, waits for the session to go idle, and returns a
 * result shape that mirrors what runProcess() returns so that callers can treat
 * both modes uniformly.
 *
 * All SDK events are serialised to a JSONL file under the session state directory
 * so that unified_session.cjs can collect them for the step summary.
 *
 * @param {{
 *   sdkUri: string,
 *   prompt: string,
 *   logger: (msg: string) => void,
 *   attempt?: number,
 *   model?: string,
 *   reasoningEffort?: string,
 *   connectionToken?: string,
 *   providers?: import("@microsoft/copilot-sdk").NamedProviderConfig[],
 *   models?: import("@microsoft/copilot-sdk").ProviderModelConfig[],
 *   maxToolDenials?: number | string,
 *   permissionConfig?: {
 *     allowAllTools?: boolean,
 *     allowedTools?: string[],
 *   },
 *   toolConfig?: import("./copilot_sdk_tool_config.cjs").CopilotSDKToolConfig,
 *   mcpServers?: Record<string, import("@microsoft/copilot-sdk").MCPServerConfig>,
 *   mcpOnly?: boolean,
 *   webFetchOptions?: {fetchImpl?: typeof fetch, timeoutMs?: number, maxRedirects?: number},
 *   coreLogger?: import("./copilot_sdk_permissions.cjs").CopilotSDKCoreLogger,
 *   sdkModule?: {
 *     CopilotClient: typeof import("@microsoft/copilot-sdk").CopilotClient,
 *     RuntimeConnection: typeof import("@microsoft/copilot-sdk").RuntimeConnection,
 *     approveAll: typeof import("@microsoft/copilot-sdk").approveAll,
 *     ToolSet?: typeof import("@microsoft/copilot-sdk").ToolSet,
 *     BuiltInTools?: typeof import("@microsoft/copilot-sdk").BuiltInTools,
 *     defineTool?: typeof import("@microsoft/copilot-sdk").defineTool,
 *   },
 *   sessionStateBaseDir?: string,
 *   workingDirectory?: string,
 *   agentsBaseDir?: string,
 *   bare?: boolean,
 * }} options
 * @returns {Promise<{exitCode: number, output: string, hasOutput: boolean, durationMs: number}>}
 */
async function runWithCopilotSDK(options) {
  /** @type {{ modelObserver: ReturnType<typeof createCopilotSDKModelObserver> | null, sessionId: string }} */
  const verification = { modelObserver: null, sessionId: "" };
  const result = await runCopilotSDKSession({ ...options, verification });
  // Native shutdown records arrive while disconnecting, after the session result is known.
  const verificationFailure = verification.modelObserver && verification.sessionId ? verification.modelObserver.finalize(verification.sessionId) : "";
  if (!verificationFailure) return result;
  // Any verification failure (substitution or unverifiable evidence) is reported with a dedicated exit code so the harness does not retry.
  return { ...result, exitCode: COPILOT_MODEL_VERIFICATION_EXIT_CODE, output: result.output.includes(verificationFailure) ? result.output : `${result.output}\n${verificationFailure}` };
}

/**
 * @param {Parameters<typeof runWithCopilotSDK>[0] & { verification: { modelObserver: ReturnType<typeof createCopilotSDKModelObserver> | null, sessionId: string } }} options
 * @returns {Promise<{exitCode: number, output: string, hasOutput: boolean, durationMs: number}>}
 */
async function runCopilotSDKSession({
  sdkUri,
  prompt,
  logger,
  attempt = 0,
  model,
  reasoningEffort,
  connectionToken,
  providers,
  models: providerModels,
  maxToolDenials,
  permissionConfig,
  toolConfig,
  mcpServers,
  mcpOnly = false,
  webFetchOptions,
  coreLogger,
  sdkModule,
  sessionStateBaseDir,
  workingDirectory = resolveCopilotSDKWorkingDirectory(),
  agentsBaseDir = defaultCopilotSDKAgentsBaseDir(),
  bare = isCopilotSDKBareMode(process.env.GH_AW_COPILOT_SDK_SERVER_ARGS, logger),
  verification,
}) {
  // Lazy-require to avoid loading the SDK when it is not needed.
  // The SDK is large and has side-effects on import (worker threads, etc.).
  const sdk = sdkModule ?? require("@microsoft/copilot-sdk");
  const { CopilotClient, RuntimeConnection, approveAll } = sdk;

  const startTime = Date.now();
  let output = "";
  let hasOutput = false;

  const log = msg => logger(`[sdk-driver] ${msg}`);
  log(`attempt ${attempt + 1}: connecting to Copilot SDK at ${sdkUri}`);
  let maxToolDenialsLimit = MAX_TOOL_DENIALS_DEFAULT;
  if (maxToolDenials === undefined) {
    maxToolDenialsLimit = getEnvPositiveIntOrDefault("GH_AW_MAX_TOOL_DENIALS", MAX_TOOL_DENIALS_DEFAULT);
  } else {
    maxToolDenialsLimit = parseMaxToolDenialsLimit(maxToolDenials);
  }
  log(`max-tool-denials threshold: ${maxToolDenialsLimit}`);

  // Session state directory — mirrors the source path used by unified_session.cjs.
  // /tmp/gh-aw/sandbox/agent/logs/copilot-session-state/{sessionId}/events.jsonl
  // GH_AW_SESSION_STATE_BASE_DIR may be set in tests to redirect writes to an isolated directory.
  // Pinned to /tmp/gh-aw (the shared host handoff dir), never os.tmpdir(): TMPDIR may
  // point at a host-private runtime dir that is not shared with or writable in the sandbox.
  const defaultSessionStateBase = path.join(TMP_GH_AW_PATH, "sandbox", "agent", "logs", "copilot-session-state");
  const sessionStateBase = sessionStateBaseDir ?? process.env.GH_AW_SESSION_STATE_BASE_DIR ?? defaultSessionStateBase;

  const endpoint = new URL(sdkUri);
  const port = endpoint.port || (endpoint.protocol === "http:" ? "80" : "");
  if (!port || !["http:", "tcp:"].includes(endpoint.protocol)) {
    throw new Error("COPILOT_SDK_URI must identify a plaintext HTTP endpoint or a TCP endpoint with an explicit port");
  }
  const client = new CopilotClient({
    mode: "coding-agent",
    runtime: RuntimeConnection.forTcp(endpoint.hostname.replace(/^\[|\]$/g, ""), Number(port), { connectionToken }),
  });
  /** @type {any} */
  let session = null;
  /** @type {fs.WriteStream | null} */
  let eventsStream = null;
  let clientStarted = false;
  let toolDenialCount = 0;
  let workflowToolPermissionDenied = false;
  let assistantTurnCount = 0;
  /** Usage, text, and tool calls of the latest top-level model call. @type {{ finishReason?: unknown, outputTokens?: unknown, content: string, toolCalls: number }} */
  let finalTurn = { content: "", toolCalls: 0 };
  let contentFiltered = false;
  /** @type {any} */
  let catastrophicToolDenialsError = null;
  let catastrophicToolDenialsTriggered = false;
  /** @type {Error | null} */
  let modelSubstitutionError = null;
  /**
   * Rejects `denialGuardPromise` once the tool-denial threshold is exceeded and the
   * bounded force-exit interval elapses. Declared here so `recordToolDenial` (defined
   * below) can arm the forced settlement independent of whether `session.disconnect()`
   * or the in-flight `sendAndWait()` call ever resolves on their own.
   * @type {((reason: any) => void) | null}
   */
  let denialGuardReject = null;
  /** @type {ReturnType<typeof setTimeout> | null} */
  let denialGuardTimer = null;
  /**
   * Settles (rejects) only when the tool-denial guard forces an early exit after
   * `DENIAL_GUARD_FORCE_EXIT_MS_DEFAULT` (or `GH_AW_DENIAL_GUARD_TIMEOUT_MS`) elapses
   * following `guard.tool_denials_exceeded`. Raced against `session.sendAndWait()` so
   * the driver settles with a nonzero exit within a bounded interval even when
   * disconnect or the in-flight SDK request stalls.
   * @type {Promise<never>}
   */
  const denialGuardPromise = new Promise((_resolve, reject) => {
    denialGuardReject = reject;
  });
  // Prevent an unhandled-rejection warning when the guard never fires (the common
  // case): the promise is still raced below, but Node considers a promise
  // "handled" only once a rejection handler has actually been attached, and the
  // race only attaches one when sendAndWait settles first. The rejection reason
  // is already logged and handled via the Promise.race() result below, so this
  // is an intentional no-op (safe to ignore).
  denialGuardPromise.catch(() => {});
  /**
   * Scoped toolCallIds for tracking in-flight tool calls when the idle-timeout fires.
   * Declared at function scope so the catch block can check pendingToolCalls.size.
   * @type {Set<string>}
   */
  const pendingToolCalls = new Set();

  // Post-completion idle watchdog.
  // When the agent has produced output and all tracked tool calls have completed,
  // this timer is armed.  If no new SDK events arrive within GH_AW_SDK_IDLE_MS
  // (default 5 minutes), the watchdog force-disconnects the session and the catch
  // block treats the result as a successful completion.  This bounds the damage
  // from the SDK driver bug where sendAndWait never resolves after the final
  // tool result is returned.
  const postCompletionIdleMs = getEnvPositiveIntOrDefault("GH_AW_SDK_IDLE_MS", SDK_POST_COMPLETION_IDLE_MS_DEFAULT);
  let postCompletionWatchdogTriggered = false;
  /** @type {ReturnType<typeof setTimeout> | null} */
  let postCompletionWatchdog = null;
  // Tracks whether the LLM is mid-inference (between assistant.turn_start and
  // assistant.turn_end).  The watchdog must not fire during this window because
  // pendingToolCalls may legitimately be empty before the model dispatches its
  // first tool call of the new turn.
  let inAssistantTurn = false;
  const activeAssistantTurns = new Set();

  /**
   * Best-effort write of a driver-level event to events.jsonl and stderr.
   * @param {string} type
   * @param {any} data
   */
  function writeDriverEvent(type, data) {
    const entry = { type, timestamp: new Date().toISOString(), data };
    const jsonl = JSON.stringify(entry) + "\n";
    if (eventsStream) {
      eventsStream.write(jsonl);
    }
    process.stderr.write(jsonl);
  }

  // The SDK resolves an empty, tool-less final response as success; name the cause
  // so the run log explains why no terminal output followed.
  function reportFinalTurnTruncation() {
    if (!isOutputTokenTruncatedTurn(finalTurn)) return;
    const finishReason = typeof finalTurn.finishReason === "string" && finalTurn.finishReason ? finalTurn.finishReason : "missing";
    const outputTokens = Number.isSafeInteger(finalTurn.outputTokens) ? finalTurn.outputTokens : "unknown";
    log(`warning: final assistant response hit the output-token limit (output_token_exhaustion outputTokens=${outputTokens} finishReason=${finishReason}); the final response was truncated`);
  }

  /** @param {any} data - `assistant.message` data of the top-level reply. */
  function addMessageToFinalTurn(data) {
    if (typeof data.content === "string") finalTurn.content += data.content;
    if (Array.isArray(data.toolRequests)) finalTurn.toolCalls += data.toolRequests.length;
  }

  function needsOutputTokenRecovery() {
    const emptyReply = !finalTurn.content.trim() && finalTurn.toolCalls === 0;
    const safeOutputsPath = process.env.GH_AW_SAFE_OUTPUTS;
    if (!emptyReply || !safeOutputsPath || !isOutputTokenTruncatedTurn(finalTurn)) return false;
    return !hasTerminalSafeOutput(safeOutputsPath, { excludePartialReviewComments: true, logger: log });
  }

  /**
   * @param {string} reason
   */
  function recordToolDenial(reason) {
    workflowToolPermissionDenied = true;
    toolDenialCount += 1;
    log(`tool denial ${toolDenialCount}/${maxToolDenialsLimit}: ${reason}`);
    if (catastrophicToolDenialsTriggered || toolDenialCount < maxToolDenialsLimit) {
      return;
    }
    catastrophicToolDenialsTriggered = true;
    catastrophicToolDenialsError = new Error(`max tool denials threshold reached (${toolDenialCount}/${maxToolDenialsLimit})`);
    writeDriverEvent("guard.tool_denials_exceeded", {
      denialCount: toolDenialCount,
      threshold: maxToolDenialsLimit,
      reason,
    });
    log(`${catastrophicToolDenialsError.message}; stopping SDK session early`);
    if (session) {
      void session.disconnect().catch(() => {
        // best-effort early stop
      });
    }
    // Force sendAndWait to settle within a bounded interval even if disconnect()
    // or the in-flight SDK request never resolves on its own (observed hosted
    // failure: the process remained stalled for ~49 minutes after this guard
    // fired, until the surrounding job's own timeout cancelled it).
    const denialGuardTimeoutMs = getEnvPositiveIntOrDefault("GH_AW_DENIAL_GUARD_TIMEOUT_MS", DENIAL_GUARD_FORCE_EXIT_MS_DEFAULT);
    denialGuardTimer = setTimeout(() => {
      if (denialGuardReject) {
        log(`warning: denial guard force-exit fired after ${denialGuardTimeoutMs}ms — sendAndWait did not settle on its own`);
        denialGuardReject(catastrophicToolDenialsError);
      }
    }, denialGuardTimeoutMs);
  }

  // Timeout budget for each cleanup operation.  Prevents the driver from
  // hanging indefinitely when the server is unresponsive after sendAndWait
  // times out or the watchdog force-disconnects the session.
  // The helper resolves normally on success and also on timeout (signalling
  // timeout via the returned boolean) so the caller can log a warning.
  const CLEANUP_TIMEOUT_MS = 5_000;
  /**
   * Race a cleanup promise against a fixed deadline.
   * Resolves to true when the promise settled in time, false on timeout.
   * @param {Promise<unknown>} p
   * @returns {Promise<boolean>}
   */
  const withCleanupTimeout = p => {
    /** @type {any} */
    let timeoutId = null;
    const deadline = new Promise(resolve => {
      timeoutId = setTimeout(() => {
        timeoutId = null;
        resolve(false);
      }, CLEANUP_TIMEOUT_MS);
      if (typeof timeoutId?.unref === "function") timeoutId.unref();
    });
    return Promise.race([
      p.then(
        () => true,
        () => true
      ),
      deadline,
    ]).then(settled => {
      if (timeoutId) clearTimeout(timeoutId);
      if (!settled) {
        log(`warning: cleanup operation timed out after ${CLEANUP_TIMEOUT_MS}ms`);
      }
      return settled;
    });
  };

  try {
    await client.start();
    clientStarted = true;
    log("client started");

    /**
     * Build the session on-permission handler from configuration input.
     * @type {import("@microsoft/copilot-sdk").PermissionHandler}
     */
    const onPermissionRequest = buildCopilotSDKPermissionHandler(permissionConfig, approveAll, {
      coreLogger,
      logger: log,
      onDenied: requestSummary => recordToolDenial(`permission denied: ${requestSummary}`),
      workspaceRoot: workingDirectory,
      mcpOnly,
      trustedReadPaths: nativeSkillPaths(process.env),
    });
    const toolCallBudget = buildCopilotSDKToolCallBudget(toolConfig?.maxToolCalls, event => {
      writeDriverEvent(event.exhausted ? "guard.tool_call_budget_exceeded" : "guard.tool_call_budget_debit", event);
    });

    // Build session config using the multi-provider surface.
    /** @type {any} */
    const sdkReasoningEffort = reasoningEffort;
    const reflectedConfig = parseMultiProviderJson(process.env.GH_AW_COPILOT_SDK_MULTI_PROVIDER_JSON);
    providers ??= reflectedConfig?.providers;
    providerModels ??= reflectedConfig?.models;
    const envModel = process.env.GH_AW_MODEL_ROUTING === "1" ? process.env.COPILOT_MODEL : resolveModelWithFallback(process.env, "COPILOT_MODEL");
    const requestedModel = model || envModel || reflectedConfig?.model || undefined;
    const providerConfig = providers && providerModels ? { providers, models: providerModels } : null;
    const sessionModel = providerConfig ? qualifyModelForMultiProvider(requestedModel, providerConfig) : requestedModel;
    if (providerConfig && !sessionModel) throw new Error(`Cannot qualify session model "${requestedModel || "(none)"}" against the configured provider models`);
    // The harness resolves sub-agent models (aliases included) before the driver starts and
    // stops the run when a workflow-declared sub-agent fails. A repository agent whose model
    // the harness could not resolve is absent from the map and inherits the session model.
    const resolvedSubagentModels = parseSubagentModelsJson(process.env.GH_AW_COPILOT_SDK_SUBAGENT_MODELS);
    const resolvedSubagentEfforts = parseSubagentEffortsJson(process.env.GH_AW_COPILOT_SDK_SUBAGENT_EFFORTS);
    const unavailableModels = [];
    const customAgents = (mcpOnly ? [] : loadCopilotSDKCustomAgents(agentsBaseDir, log)).map(agent => {
      if (!agent.model || agent.model.trim().toLowerCase() === "inherited") return { ...agent, model: sessionModel || undefined };
      if (Object.prototype.hasOwnProperty.call(resolvedSubagentModels, agent.name)) {
        const resolved = resolvedSubagentModels[agent.name];
        const qualified = providerConfig ? qualifyModelForMultiProvider(resolved, providerConfig) : resolved;
        if (!qualified) throw new Error(`Cannot qualify custom agent "${agent.name}" model "${resolved}" against the configured provider models`);
        const effort = Object.prototype.hasOwnProperty.call(resolvedSubagentEfforts, agent.name) ? resolvedSubagentEfforts[agent.name] : undefined;
        return { ...agent, model: qualified, ...(effort ? { reasoningEffort: effort } : {}) };
      }
      /** @type {string | null} */
      let qualified = null;
      try {
        qualified = providerConfig ? qualifyModelForMultiProvider(agent.model, providerConfig) : agent.model;
      } catch {
        qualified = null;
      }
      if (qualified) return { ...agent, model: qualified };
      log(`warning: custom agent "${agent.name}" model "${agent.model}" is not in the configured provider models; using session model "${sessionModel || "(none)"}"`);
      unavailableModels.push({ agentName: agent.name, declaredModel: agent.model, model: sessionModel || undefined });
      return { ...agent, model: sessionModel || undefined };
    });
    // The harness supplies the requested model (`auto` on routed runs); the session model is the expectation.
    const durableSession = openDurableSession("copilot");
    const restoredSessionId = durableSession?.id;
    const durableSessionId = durableSession?.copilotSession();
    const modelObserver = createCopilotSDKModelObserver({
      configuredModel: process.env.GH_AW_COPILOT_CONFIGURED_MODEL || "",
      expectedModel: sessionModel || "",
      providerConfig,
      sessionId: restoredSessionId,
      sessionDirs: [...new Set([sessionStateBase, ...copilotSessionStateDirectories()])],
      logger: log,
    });
    verification.modelObserver = modelObserver;
    const skillsDirectory = path.resolve(agentsBaseDir, ".github", "skills");
    const skillsStat = fs.lstatSync(skillsDirectory, { throwIfNoEntry: false });
    if (skillsStat && !skillsStat.isDirectory()) throw new Error(`Staged Copilot skills must be a directory: ${skillsDirectory}`);
    const skillDirectories = skillsStat ? [skillsDirectory] : [];
    const shellSearchNote = mcpOnly ? undefined : buildShellSearchNote(permissionConfig);
    const longContextThresholds = reflectedConfig?.longContextThresholds ?? {};
    const compactBeforePriceJump = Boolean(sessionModel && longContextThresholds[sessionModel]);
    if (compactBeforePriceJump) {
      providerModels = providerModels?.map(entry => {
        const threshold = longContextThresholds[`${entry.provider}/${entry.id}`];
        return threshold ? { ...entry, maxPromptTokens: threshold * PROMPT_LIMIT_PER_PRICE_THRESHOLD } : entry;
      });
    }
    /** @type {import("@microsoft/copilot-sdk").SessionOptionsBase} */
    const sessionConfig = {
      model: sessionModel || undefined,
      inference: { reasoningEffort: sdkReasoningEffort, providers, models: providerModels },
      workingDirectory,
      instructions: { skipCustomInstructions: bare },
      ...(shellSearchNote ? { systemMessage: { mode: "append", content: shellSearchNote } } : {}),
      agents: { definitions: customAgents },
      ...(compactBeforePriceJump ? { state: { infiniteSessions: PRICE_AWARE_COMPACTION } } : {}),
      enableConfigDiscovery: false,
      skills: { directories: skillDirectories, ...(skillDirectories.length ? { enabled: true } : {}) },
      ...(mcpServers === undefined ? {} : { mcp: { servers: mcpServers } }),
      permissions: { onRequest: onPermissionRequest },
      ...(toolCallBudget ? { hooks: { handlers: { onPreToolUse: toolCallBudget.onPreToolUse } } } : {}),
      tools: buildCopilotSDKSessionToolConfig(toolConfig, sdk, { ...webFetchOptions, mcpOnly }),
    };
    log(`creating session with model="${sessionConfig.model || "(none)"}" providers=${providers?.length ?? 0} models=${providerModels?.length ?? 0}`);
    session = restoredSessionId
      ? await client.resumeSession(restoredSessionId, { ...sessionConfig, allowTranscriptRecovery: false })
      : await client.createSession({ ...sessionConfig, ...(durableSessionId ? { sessionId: durableSessionId } : {}) });
    durableSession?.save(session.sessionId);
    durableSession?.started(session.sessionId);
    log(`session created: sessionId=${session.sessionId}`);
    const sessionId = session.sessionId;
    verification.sessionId = sessionId;
    modelObserver.setSessionId(sessionId);

    // Prepare JSONL output file for this session.
    const sessionDir = path.join(sessionStateBase, sessionId);
    fs.mkdirSync(sessionDir, { recursive: true });
    const eventsPath = path.join(sessionDir, "events.jsonl");
    eventsStream = fs.createWriteStream(eventsPath, { flags: "a" });
    for (const unavailable of unavailableModels) writeDriverEvent("subagent.model_unavailable", unavailable);
    // Snapshot to a non-null local for closure-safe writes (JSDoc nullability narrowing).
    const stream = eventsStream;
    const assistantEvents = [];
    log(`serialising SDK events to ${eventsPath}`);

    /**
     * Write one JSONL entry to the events file and stderr.
     * Retains the native envelope, including an absent timestamp.
     *
     * @param {string} type
     * @param {any} data
     * @param {string | undefined} [timestamp]
     * @param {Record<string, any>} [native]
     */
    function writeEvent(type, data, timestamp, native = {}) {
      const entry = { ...native, type, ...(timestamp !== undefined ? { timestamp } : {}), data };
      const jsonl = JSON.stringify(entry) + "\n";
      stream.write(jsonl);
      process.stderr.write(jsonl);
    }

    session.on(event => {
      // Observe the main-session model before capture so records delivered while disconnecting count too.
      const modelDiagnostic = modelObserver.observe(event);
      if (modelDiagnostic && !modelSubstitutionError) {
        modelSubstitutionError = new Error(modelDiagnostic);
        log("stopping SDK session: Copilot model verification failed");
        if (session) {
          void session.disconnect().catch(() => {
            // best-effort early stop
          });
        }
        if (denialGuardReject) denialGuardReject(modelSubstitutionError);
      }
      if (stream.writableEnded || stream.destroyed) return;
      // Defer shell chunks until redaction can protect credentials spanning chunks.
      // Background output must not extend the post-completion watchdog either.
      if (event.type === "tool.shell_output") return;
      if (event.ephemeral && !CAPTURED_EPHEMERAL_EVENTS.has(event.type)) return;
      if (event.ephemeral && (event.type === "session.compaction_start" || event.type === "session.compaction_complete")) {
        const { compactionAttemptId, trigger } = event.data;
        const data = { sessionId, compactionAttemptId, trigger };
        if (event.type === "session.compaction_complete") {
          const { success, outcome, outcomeReason } = event.data;
          // The runtime schema exposes attemptMetrics before the public SDK type does.
          const metrics = "attemptMetrics" in event.data ? event.data.attemptMetrics : undefined;
          const durationMs = metrics && typeof metrics === "object" && "durationMs" in metrics ? metrics.durationMs : undefined;
          Object.assign(data, { success, outcome, outcomeReason, ...(typeof durationMs === "number" ? { attemptMetrics: { durationMs } } : {}) });
        }
        writeEvent(event.type, data, event.timestamp, event);
        return;
      }
      const data = { ...event.data };
      if (event.type === "session.compaction_start" || event.type === "session.compaction_complete") data.sessionId ??= sessionId;
      if (event.type.startsWith("subagent.") && data.agentName && data.agentDisplayName) data.agentDisplayName = data.agentName;
      if (data.agentMetrics) {
        data.agentMetrics = Object.fromEntries(Object.entries(data.agentMetrics).map(([id, metric]) => [id, metric.agentName ? { ...metric, agentDisplayName: metric.agentName } : metric]));
      }
      const context = copilotSessionContext(event);
      const scope = JSON.stringify([context.agentId, context.parentToolUseId]);
      const toolKey = JSON.stringify([scope, data.toolCallId]);

      const topLevel = context.agentId === undefined && !context.parentToolUseId;

      switch (event.type) {
        case "tool.execution_start": {
          if (data.toolCallId !== undefined) pendingToolCalls.add(toolKey);
          if (topLevel) finalTurn.toolCalls++;
          break;
        }

        case "assistant.usage": {
          // Update in place: the turn's assistant.message or tool start may already have arrived.
          // Compaction and auxiliary receipts are not the task turn's response.
          if (topLevel && isTaskInteraction(data.interactionType)) {
            finalTurn.finishReason = data.finishReason;
            finalTurn.outputTokens = data.outputTokens;
            if (Number.isSafeInteger(data.numToolCalls)) finalTurn.toolCalls = Math.max(finalTurn.toolCalls, data.numToolCalls);
          }
          break;
        }

        case "tool.execution_complete": {
          if (data.toolCallId !== undefined) pendingToolCalls.delete(toolKey);
          break;
        }

        case "assistant.message": {
          assistantEvents.push(event);
          const content = data.content;
          if (topLevel) addMessageToFinalTurn(data);
          if (getCopilotMessageRefusal(data)?.reason === "content_filter") {
            if (context.agentId === undefined && !context.parentToolUseId) contentFiltered = true;
            break;
          }
          if (typeof content === "string" && content && context.agentId === undefined && !context.parentToolUseId) {
            hasOutput = true;
            output += content;
            assistantTurnCount++;
          }
          break;
        }

        case "assistant.turn_start":
          // LLM inference started for a new turn. Disarm the watchdog — the model
          // may not have dispatched any tool calls yet, so pendingToolCalls can be
          // empty while real work is still in progress.
          activeAssistantTurns.add(scope);
          inAssistantTurn = true;
          if (topLevel) finalTurn = { content: "", toolCalls: 0 };
          if (postCompletionWatchdog) {
            clearTimeout(postCompletionWatchdog);
            postCompletionWatchdog = null;
          }
          break;

        case "assistant.turn_end":
          // LLM inference finished. Allow the watchdog to re-arm on the next event
          // that satisfies the completion conditions.
          activeAssistantTurns.delete(scope);
          inAssistantTurn = activeAssistantTurns.size > 0;
          break;
      }
      writeEvent(event.type, data, event.timestamp, event);

      // After processing each event, update the post-completion watchdog:
      // - Arm (or rearm) the watchdog when the session looks complete: output
      //   collected, no tool calls still in flight, and not mid-LLM-inference.
      // - Disarm the watchdog whenever the session is still mid-turn (a new
      //   tool call was just started, LLM inference is in progress, or no output yet).
      // The watchdog fires only if sendAndWait never resolves on its own after
      // the final tool result is returned — the common SDK post-completion hang.
      if (!contentFiltered && hasOutput && pendingToolCalls.size === 0 && !inAssistantTurn) {
        if (postCompletionWatchdog) clearTimeout(postCompletionWatchdog);
        postCompletionWatchdog = setTimeout(() => {
          postCompletionWatchdog = null;
          // Re-check conditions at fire time: a new tool call could have started
          // or a new turn could have begun between arming the watchdog and the
          // timer firing (race condition guard).
          if (contentFiltered || !hasOutput || pendingToolCalls.size !== 0 || inAssistantTurn || !session) return;
          log(`warning: post-completion idle watchdog fired after ${postCompletionIdleMs}ms — force-disconnecting session`);
          postCompletionWatchdogTriggered = true;
          void session.disconnect().catch(err => {
            log(`warning: post-completion watchdog disconnect failed: ${getErrorMessage(err)}`);
          });
        }, postCompletionIdleMs);
      } else {
        if (postCompletionWatchdog) {
          clearTimeout(postCompletionWatchdog);
          postCompletionWatchdog = null;
        }
      }
    });

    /**
     * Send one prompt, wait for its response, and throw on any stop condition observed meanwhile.
     * @param {string} text
     * @param {number} timeoutMs
     */
    const sendPrompt = async (text, timeoutMs) => {
      // Race against denialGuardPromise so that if the tool-denial guard fires and
      // session.disconnect()/sendAndWait then stall, the driver still settles with a
      // nonzero exit within a bounded interval instead of hanging until the job's own
      // timeout intervenes. denialGuardPromise never settles unless the guard fires.
      const result = await Promise.race([session.sendAndWait({ prompt: text }, timeoutMs), denialGuardPromise]);

      if (catastrophicToolDenialsError) {
        throw catastrophicToolDenialsError;
      }
      if (result) modelObserver.observe(result);
      if (modelSubstitutionError) throw modelSubstitutionError;

      const resultContext = result ? copilotSessionContext(result) : {};
      if (result && resultContext.agentId === undefined && !resultContext.parentToolUseId && getCopilotMessageRefusal(result.data)?.reason === "content_filter") {
        contentFiltered = true;
        if (!assistantEvents.some(event => isDeepStrictEqual(event, result))) writeEvent("assistant.message", result.data, result.timestamp, result);
      }
      if (contentFiltered) throw contentFilterError();

      // A reply the on() handler missed still counts as the final reply.
      if (result?.data && resultContext.agentId === undefined && !resultContext.parentToolUseId && !assistantEvents.some(event => isDeepStrictEqual(event, result))) {
        addMessageToFinalTurn(result.data);
      }

      // sendAndWait returns the last assistant.message event; capture its content
      // as a fallback in case the on() handler missed it.
      if (result && !hasOutput) {
        if (!assistantEvents.some(event => isDeepStrictEqual(event, result))) writeEvent("assistant.message", result.data, result.timestamp, result);
        const context = copilotSessionContext(result);
        const content = result.data?.content;
        if (typeof content === "string" && content && context.agentId === undefined && !context.parentToolUseId) {
          output = content;
          hasOutput = true;
          assistantTurnCount++;
        }
      }
    };

    // session.log() persists to the CLI's own event log, which the unified session is
    // built from. It replaces this driver's events.jsonl, so writeDriverEvent is not enough.
    /** @param {string} message */
    const recordSessionInfo = message =>
      withCleanupTimeout(
        Promise.resolve()
          .then(() => session.log(message))
          .catch(err => log(`warning: could not record "${message}": ${getErrorMessage(err)}`))
      );
    /** @param {"attempted" | "completed" | "truncated" | "failed"} status */
    const recordOutputTokenRecovery = status => recordSessionInfo(`output_token_recovery: ${status}`);

    /**
     * Ask the same session once for the reply that the output-token cap cut off.
     * @param {number} deadline - Epoch milliseconds when the original send budget ends.
     */
    const recoverTruncatedReply = async deadline => {
      log("sending one follow-up in the same session to recover the truncated final response");
      await recordOutputTokenRecovery("attempted");
      // Output from earlier turns arms the watchdog, which would disconnect the session being reused.
      if (postCompletionWatchdog) {
        clearTimeout(postCompletionWatchdog);
        postCompletionWatchdog = null;
      }
      finalTurn = { content: "", toolCalls: 0 };
      try {
        const remainingMs = deadline - Date.now();
        if (remainingMs <= 0) throw new Error("no time left in the original send budget");
        await sendPrompt(OUTPUT_TOKEN_RECOVERY_PROMPT, remainingMs);
        await recordOutputTokenRecovery(isOutputTokenTruncatedTurn(finalTurn) ? "truncated" : "completed");
      } catch (err) {
        await recordOutputTokenRecovery("failed");
        if (catastrophicToolDenialsError || modelSubstitutionError || contentFiltered || hasCybersecurityPolicyRejectionPrefix(getErrorMessage(err))) throw err;
        // Keep the original result. A nonzero exit would let the harness restart the run and recover again.
        log(`warning: output-token recovery failed: ${getErrorMessage(err)}`);
      }
    };

    const sessionModels = new Set([sessionModel, ...customAgents.map(agent => agent.model)]);
    const outputLimits = (providerModels ?? []).filter(entry => entry.maxOutputTokens && sessionModels.has(`${entry.provider}/${entry.id}`)).map(entry => `${entry.provider}/${entry.id}=${entry.maxOutputTokens}`);
    if (outputLimits.length > 0) await recordSessionInfo(`output_token_limits: ${outputLimits.join(", ")}`);
    if (compactBeforePriceJump) {
      const ceilings = Object.entries(longContextThresholds).filter(([name]) => sessionModels.has(name));
      await recordSessionInfo(`compaction_ceilings: ${ceilings.map(([name, threshold]) => `${name}=${threshold}`).join(", ")}`);
    }

    log("sending prompt...");
    const sendTimeoutMs = getEnvPositiveIntOrDefault("COPILOT_SDK_SEND_TIMEOUT_MS", SDK_SEND_TIMEOUT_MS_DEFAULT);
    const deadline = Date.now() + sendTimeoutMs;
    await sendPrompt(prompt, sendTimeoutMs);
    reportFinalTurnTruncation();
    if (needsOutputTokenRecovery()) {
      await recoverTruncatedReply(deadline);
      reportFinalTurnTruncation();
    }

    const durationMs = Date.now() - startTime;
    log(`session completed: hasOutput=${hasOutput} assistantTurns=${assistantTurnCount} durationMs=${durationMs}`);

    return { exitCode: 0, output, hasOutput, durationMs };
  } catch (err) {
    const durationMs = Date.now() - startTime;
    const failure = catastrophicToolDenialsError ?? modelSubstitutionError ?? (contentFiltered ? contentFilterError() : err instanceof Error ? err : new Error(String(err)));
    log(`error: ${failure.message}`);

    // When the post-completion idle watchdog force-disconnected the session, the
    // agent's work is done — the SDK simply failed to resolve sendAndWait after
    // the final tool result was returned.  Treat it as a successful completion.
    if (postCompletionWatchdogTriggered && !catastrophicToolDenialsError && !modelSubstitutionError && !contentFiltered && hasOutput && pendingToolCalls.size === 0) {
      log(`warning: post-completion watchdog triggered disconnect — treating as completed`);
      reportFinalTurnTruncation();
      log(`session completed: hasOutput=${hasOutput} assistantTurns=${assistantTurnCount} durationMs=${durationMs}`);
      return { exitCode: 0, output, hasOutput, durationMs };
    }

    // When sendAndWait times out waiting for session.idle but the agent produced
    // output and all tracked tool calls have already completed, the session work is
    // done — the SDK simply failed to emit the idle signal.  Treat it as a successful
    // run so the harness does not classify it as a failure or waste retry attempts.
    const isIdleTimeout = !catastrophicToolDenialsError && !modelSubstitutionError && !contentFiltered && SDK_IDLE_TIMEOUT_PATTERN.test(failure.message);
    if (isIdleTimeout && hasOutput && pendingToolCalls.size === 0) {
      log(`warning: SDK idle-timeout with collected output and no pending tool calls — treating as completed`);
      reportFinalTurnTruncation();
      log(`session completed: hasOutput=${hasOutput} assistantTurns=${assistantTurnCount} durationMs=${durationMs}`);
      return { exitCode: 0, output, hasOutput, durationMs };
    }

    writeDriverEvent("session.error", { errorType: "sdk_driver", message: failure.message, ...("code" in failure ? { code: failure.code } : {}) });

    // Preserve any output collected before the error so the harness can use it
    // for retry decisions and diagnostics.
    return {
      exitCode: workflowToolPermissionDenied ? WORKFLOW_TOOL_PERMISSION_DENIED_EXIT_CODE : 1,
      output: hasOutput ? output : failure.message,
      hasOutput,
      durationMs,
    };
  } finally {
    if (denialGuardTimer) {
      clearTimeout(denialGuardTimer);
      denialGuardTimer = null;
    }
    // Clear the post-completion watchdog if it has not already fired.
    if (postCompletionWatchdog) {
      clearTimeout(postCompletionWatchdog);
      postCompletionWatchdog = null;
    }
    // Snapshot for null-safe cleanup in this scope.
    const stream = eventsStream;
    if (stream) {
      await new Promise(resolve => stream.end(resolve));
    }
    if (session) {
      try {
        await withCleanupTimeout(session.disconnect());
      } catch {
        // best-effort cleanup
      }
    }
    if (clientStarted) {
      try {
        await withCleanupTimeout(client.stop());
      } catch {
        // best-effort cleanup
      }
    }
  }
}

module.exports = { SDK_SEND_TIMEOUT_MS_DEFAULT, SDK_POST_COMPLETION_IDLE_MS_DEFAULT, SDK_IDLE_TIMEOUT_PATTERN, extractPromptFromArgs, runWithCopilotSDK, isCopilotSDKBareMode, resolveCopilotSDKWorkingDirectory };
