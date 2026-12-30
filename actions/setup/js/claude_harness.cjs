// @ts-check

/**
 * Claude Code CLI Harness with Retry Logic
 *
 * Wraps the Claude Code CLI command with retry logic for failures that occur after the session
 * has been partially executed.  Passes all arguments to the claude subprocess, forwarding
 * stdout/stderr; the initial prompt is delivered through stdin.
 *
 * Retry policy:
 *   - If the process produced any output (hasOutput) and exits with a non-zero code, the
 *     driver resumes the captured session ID after genuine assistant progress.
 *   - Overloaded API errors (HTTP 529 / "overloaded_error") and rate-limit errors (HTTP 429 /
 *     "rate_limit_error") are well-known transient failure modes and are logged explicitly, but
 *     any partial-execution failure is retried — not just those specific errors.
 *   - "The request body is not valid JSON" (HTTP 400) is a transport-level serialization bug,
 *     observed immediately after a `permission_denied` tool-result on a compound Bash command.
 *     Fresh restarts after partial work require GH_AW_CLAUDE_ALLOW_FRESH_RESTART=true;
 *     otherwise the harness fails explicitly instead of replaying side effects.
 *   - Connection-refused failures before the first assistant response are retried as fresh
 *     runs because there is no session state to resume.
 *   - Other failures that produce no output use a separate bounded startup retry budget.
 *   - On a `--resume <id>` retry a short continuation prompt replaces the original task.
 *     Empty-input resume only works for deferred sessions, not ordinary API failures.
 *   - Retries use exponential backoff: 5s → 10s → 20s (capped at 60s) by default.
 *   - Maximum 3 retry attempts after the initial run by default.
 *
 * Prompt handling:
 *   - The harness expects a `--prompt-file <path>` argument in the args list.
 *   - For the initial run it reads the file and sends the content through stdin.
 *   - For resume retries stdin contains only the continuation prompt.
 *
 * Usage: node claude_harness.cjs <command> [args...]
 * Example: node claude_harness.cjs claude --print --prompt-file /tmp/gh-aw/aw-prompts/prompt.txt
 */

"use strict";

const { mergeTerminalRetryAfterMs } = require("./copilot_retry_after.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { isGitHubProviderCybersecurityPolicyRejection } = require("./github_provider_policy_rejection.cjs");
const fs = require("fs");
const path = require("path");
const { openDurableSession, observeDurableSession } = require("./durable_native_session.cjs");
const { runProcess } = require("./process_runner.cjs");
const { applyClaudeRuntimeTimeouts } = require("./tool_timeouts.cjs");
const {
  CLAUDE_RESUME_PROMPT,
  claudeFailureEvidence,
  hasClaudeSessionProgress,
  claudeSessionId,
  claudePermissionDenials,
  claudeBareCapabilities,
  claudeRepositoryEditPolicy,
  claudeSafeOutputsOffset,
  removeClaudePlugin,
} = require("./claude_runtime.cjs");
const { selectedHarnessStrategy, shouldStopForNoopSafeOutputs, stripExecutionEvidenceEnv } = require("./harness_retry_runner.cjs");
const { formatAttemptFailure, recordFailureClasses, resolveNonRetryableGuardDecision, startEngineHarness } = require("./harness_engine.cjs");
const { resolveRetryConfig: resolveSharedRetryConfig } = require("./harness_retry_config.cjs");
const { stopForPermissionDenied } = require("./harness_failure_handling.cjs");
const { resolveHarnessPromptFileArgs } = require("./harness_prompt_input.cjs");
const {
  AWF_API_PROXY_REFLECT_URL,
  AWF_REFLECT_TIMEOUT_MS,
  AWF_MODELS_URL_TIMEOUT_MS,
  GEMINI_MODEL_NAME_PREFIX,
  enrichReflectModels,
  extractModelIds,
  fetchAWFReflect,
  fetchModelsFromUrl,
  canonicalProviderName,
  normalizeReflectProviderName,
  resolveProviderEndpointFromReflect,
} = require("./awf_reflect.cjs");
const { emitMissingToolPermissionIssue, emitInfrastructureIncomplete, hasExpectedSafeOutputs, hasNoopInSafeOutputs } = require("./safeoutputs_cli.cjs");
const { countPermissionDeniedIssues, hasNumerousPermissionDeniedIssues, extractDeniedCommands, buildMissingToolPermissionIssuePayload } = require("./permission_denied_helpers.cjs");
const { createOutputPatternMatcher, emitSoftTimeoutSignal, isAuthenticationFailedError, isHTMLResponseError } = require("./harness_retry_guard.cjs");
const { isCrashSignalExitCode, crashSignalNameForExitCode } = require("./harness_crash_signals.cjs");
const { MODEL_NOT_SUPPORTED_PATTERN: INVALID_MODEL_ERROR_PATTERN } = require("./detect_agent_errors.cjs");
const { applyModelFallback, normalizeClaudeModel, resolveModelWithFallback } = require("./model_fallback.cjs");
const { recordRoutedBaseline } = require("./routing_analytics.cjs");
const { buildCatalogFromReflect, hasAuthoredDefaultAlias, isModelCatalogDisabled, loadModelAliasMap, resolveEngineModel, splitModelIdentifier } = require("./resolve_model_alias.cjs");
const { applyClaudeSubagentModels, isDetectionPhase } = require("./engine_subagent_models.cjs");
const { resolveFixedEndpointAWFModelRouting, mapAWFRoutingEffort, recordAWFModelRoutingOutcome, getAWFModelRoutingFailureCode, canUseAWFMainModelSelector, getAWFMainModelIntent, selectModelFromAWF } = require("./awf_model_routing.cjs");
const CLAUDE_DISCOVERY_REFRESH_TIMEOUT_MS = 3000;
// Claude Code compacts this far below its compaction window, to leave room for the summary.
// Measured on 2.1.348 with a fake model server; a later CLI may move the point.
const CLAUDE_COMPACTION_RESERVE_TOKENS = 33000;

// Pattern to detect Anthropic API overload errors (HTTP 529).
// Matches "overloaded_error" from the Anthropic error type field, and the
// "Overloaded" human-readable message that Claude Code emits in its stream-json output.
const OVERLOADED_ERROR_PATTERN = /overloaded_error|"overloaded"/i;

// Pattern to detect Anthropic rate-limit errors (HTTP 429).
// Claude CLI may surface this as:
//   - transport-style text (e.g. "429 Too Many Requests")
//   - embedded stream-json result fields (e.g. "api_error_status":429)
//   - human-readable message text ("rate limit")
const RATE_LIMIT_ERROR_PATTERN = /rate_limit_error|429 Too Many Requests|"api_error_status"\s*:\s*429|request rejected \(429\)|rate limit/i;

// Pattern to detect the transport-level "invalid JSON request body" error.
// Observed after a `permission_denied` tool-result on a compound Bash command: the
// CLI appears to re-serialize the conversation for the next turn incorrectly,
// producing an empty/malformed body that the Anthropic API rejects with HTTP 400
// before any model logic runs. This is a serialization glitch, not a real
// application-level 400 from the model, so it should be retried — but as a fresh
// run rather than --continue, since resuming would resend the same corrupted
// session state and reproduce the identical error.
const INVALID_JSON_BODY_ERROR_PATTERN = /request body is not valid JSON/i;
const CONNECTION_REFUSED_ERROR_PATTERN = /connection refused|ECONNREFUSED/i;

// Pattern to detect a clean max-turns exit from Claude Code.
// Claude Code emits a JSON result object with "subtype":"error_max_turns" when the
// session ends because the turn limit was reached.  This is a deterministic terminal
// condition — --continue cannot recover it because no deferred tool marker was written.
const MAX_TURNS_EXIT_PATTERN = /"subtype"\s*:\s*"error_max_turns"/;

// Pattern to detect a "no deferred tool marker" error from Claude Code.
// This occurs when --continue is attempted but the session either was never deferred,
// the deferred marker is stale (tool already ran), or it falls outside the tail-scan
// window.  Retrying with --continue will always produce the same instant failure, so
// this path must not be retried via --continue (fall back to a fresh run if budget remains).
const NO_DEFERRED_MARKER_PATTERN = /No deferred tool marker found/i;
const SIGNAL_TERMINATION_EXIT_CODES = new Set([137, 143]);
const MAX_STARTUP_RETRIES = 2;

/**
 * Emit a timestamped diagnostic log line to stderr.
 * All driver messages are prefixed with "[claude-harness]" so they are easy to
 * grep out of the combined agent-stdio.log.
 * @param {string} message
 */
function log(message) {
  const ts = new Date().toISOString();
  process.stderr.write(`[claude-harness] ${ts} ${message}\n`);
}

/**
 * @param {NodeJS.ProcessEnv} [env]
 * @param {(message: string) => void} [logger]
 * @returns {{maxRetries: number, initialDelayMs: number, backoffMultiplier: number, maxDelayMs: number}}
 */
function resolveRetryConfig(env = process.env, logger = log) {
  return resolveSharedRetryConfig(env, logger);
}

/**
 * Parse bounded startup retries for zero-output startup failures.
 * Retries are always fresh runs (never --continue).
 *
 * @param {NodeJS.ProcessEnv} [env]
 * @param {(message: string) => void} [logger]
 * @returns {number}
 */
function resolveStartupRetryLimit(env = process.env, logger = log) {
  const envVar = env.GH_AW_HARNESS_STARTUP_RETRIES == null || env.GH_AW_HARNESS_STARTUP_RETRIES === "" ? "GH_AW_CLAUDE_STARTUP_RETRIES" : "GH_AW_HARNESS_STARTUP_RETRIES";
  const raw = env[envVar];
  if (raw == null || raw === "") {
    return 1;
  }
  if (!/^[+-]?\d+$/.test(raw)) {
    logger(`invalid ${envVar}='${raw}' (expected integer); using default startup retries=1`);
    return 1;
  }
  const parsed = Number.parseInt(raw, 10);
  if (!Number.isFinite(parsed)) {
    logger(`invalid ${envVar}='${raw}' (not finite); using default startup retries=1`);
    return 1;
  }
  const clamped = Math.min(Math.max(parsed, 0), MAX_STARTUP_RETRIES);
  if (clamped !== parsed) {
    logger(`${envVar}=${parsed} out of range; clamped to ${clamped}`);
  }
  return clamped;
}

/**
 * Determines if the collected output contains an Anthropic overload error.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
function isOverloadedError(output) {
  return OVERLOADED_ERROR_PATTERN.test(output);
}

/**
 * Determines if the collected output contains an Anthropic rate-limit error.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
const isRateLimitError = createOutputPatternMatcher(RATE_LIMIT_ERROR_PATTERN);

/**
 * Remove stream-JSON user events, which contain tool results, from output used
 * by failure classifiers.
 *
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {string}
 */
function classifiableOutput(output) {
  return claudeFailureEvidence(output);
}

/**
 * Determines if the collected output signals a clean max-turns exit.
 * When Claude Code hits its turn limit it emits a result object with
 * "subtype":"error_max_turns".  This is not a transient error — retrying
 * with --continue will always fail because no deferred tool marker was written.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
function isMaxTurnsExit(output) {
  return MAX_TURNS_EXIT_PATTERN.test(output);
}

/**
 * Determines if the collected output contains the transport-level "invalid JSON
 * request body" error (HTTP 400 "The request body is not valid JSON"). This has
 * been observed immediately following a `permission_denied` tool-result on a
 * compound Bash command, where the CLI appears to re-serialize the conversation
 * incorrectly for the next turn. It is a serialization bug, not a genuine
 * application-level 400 from the model.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
function isInvalidJsonBodyError(output) {
  return INVALID_JSON_BODY_ERROR_PATTERN.test(output);
}

/**
 * Determines if the collected output contains a refused network connection.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
const isConnectionRefusedError = createOutputPatternMatcher(CONNECTION_REFUSED_ERROR_PATTERN);

/**
 * Determines whether Claude produced an assistant response before failing.
 * System initialization and transport-error events do not represent resumable work.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
/**
 * Determines if the collected output contains a "no deferred tool marker" error.
 * This occurs when Claude Code is invoked with --continue but the session was never
 * deferred, the deferred marker is stale (tool already ran), or it falls outside the
 * tail-scan window.  Each retry with --continue will instantly produce the same error,
 * so this should not be retried via --continue (fall back to fresh run retries).
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
function isNoDeferredMarkerError(output) {
  return NO_DEFERRED_MARKER_PATTERN.test(output);
}

/**
 * Determines if the collected output indicates an invalid or unavailable model name.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
const isInvalidModelError = createOutputPatternMatcher(INVALID_MODEL_ERROR_PATTERN);

/**
 * Determines whether the exit code corresponds to signal-style termination
 * (SIGKILL=137 / SIGTERM=143), typically from timeout/cancellation.
 * @param {number} exitCode
 * @returns {boolean}
 */
function isSignalTerminationExitCode(exitCode) {
  return SIGNAL_TERMINATION_EXIT_CODES.has(exitCode);
}

/**
 * Decide whether the next retry should use --continue.
 * @param {{
 *   attempt: number,
 *   maxRetries: number,
 *   exitCode: number,
 *   hasOutput: boolean,
 *   isNoDeferredMarker: boolean,
 *   continueDisabledPermanently: boolean
 * }} input
 * @returns {boolean}
 */
function shouldRetryWithContinue({ attempt, maxRetries, exitCode, hasOutput, isNoDeferredMarker, continueDisabledPermanently }) {
  if (attempt >= maxRetries || !hasOutput || continueDisabledPermanently) {
    return false;
  }
  if (isSignalTerminationExitCode(exitCode) || isCrashSignalExitCode(exitCode)) {
    return false;
  }
  if (isNoDeferredMarker) {
    return false;
  }
  return true;
}

/**
 * Resolve --prompt-file arguments for the initial Claude run.
 * Separate --prompt-file content from argv for stdin delivery. This avoids
 * argument-size limits and Claude's variadic --mcp-config parsing.
 *
 * @param {string[]} args
 * @returns {{args: string[], prompt: string | null}}
 */
function resolveClaudePromptFileArgs(args) {
  return resolveHarnessPromptFileArgs(args, { logger: log });
}

/**
 * Strip --prompt-file and its path argument from args.
 * Used for --continue retries where Claude resumes from on-disk session state
 * and should not be given the original prompt again.
 *
 * @param {string[]} args
 * @returns {string[]} Args with --prompt-file pair removed
 */
function stripPromptFileArgs(args) {
  /** @type {string[]} */
  const filteredArgs = [];
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--prompt-file" && i + 1 < args.length) {
      i++; // Skip path too
      continue;
    }
    filteredArgs.push(args[i]);
  }
  return filteredArgs;
}

/**
 * Strip any user-supplied --continue flags from args.
 * The harness decides when --continue should be used on retries.
 *
 * @param {string[]} args
 * @returns {string[]}
 */
function stripContinueArgs(args) {
  return args.filter(arg => arg !== "--continue");
}

/**
 * Resolve, validate, and record the routing decision for Claude. Claude routes on
 * GitHub Copilot (model-provider: github) or natively on Anthropic, matching the
 * engine's resolved GH_AW_LLM_PROVIDER.
 * @param {any} reflectData
 * @param {NodeJS.ProcessEnv} [env]
 * @param {(message: string) => void} [logger]
 * @returns {{selection: any, effort: string|null, error: string|null}}
 */
function resolveClaudeModelRouting(reflectData, env = process.env, logger = log) {
  const result = resolveFixedEndpointAWFModelRouting({ engine: "Claude", reflectData, env, logger });
  if (result.error || !result.selection) {
    const error = result.error || "AWF model routing selection is missing";
    recordAWFModelRoutingOutcome(
      {
        status: reflectData?.routing?.status === "failed" ? "failed" : "rejected",
        failure_code: reflectData?.routing?.failure_code || getAWFModelRoutingFailureCode(error),
        detail: error,
      },
      env
    );
    return { selection: null, effort: null, error };
  }
  const mappedEffort = mapAWFRoutingEffort("claude", result.selection.effort);
  if (mappedEffort.error) {
    recordAWFModelRoutingOutcome({ status: "rejected", failure_code: "unsupported_effort", detail: mappedEffort.error }, env);
    return { selection: null, effort: null, error: mappedEffort.error };
  }
  recordAWFModelRoutingOutcome(
    {
      status: "selected",
      wire_model: result.selection.wire_model,
      endpoint: result.selection.endpoint,
      selected_endpoint: result.selection.selected_endpoint,
      effort: result.selection.effort,
      applied_effort: mappedEffort.effort,
    },
    env
  );
  return { selection: result.selection, effort: mappedEffort.effort, error: null };
}

/**
 * Build Claude child process env with provider endpoint overrides resolved from /reflect.
 * Automatic non-routed selection delegates to AWF POST /select-model when sandboxed and
 * supported; legacy auto selection stays behind compatibility branches.
 * @param {import("./awf_reflect.cjs").ReflectData | null | undefined} reflectData
 * @param {NodeJS.ProcessEnv} [env]
 * @param {(message: string) => void} [logger]
 * @param {{ refetchReflectData?: () => Promise<any>, cliEffort?: string | null, fetchImpl?: typeof fetch }} [options]
 * @returns {Promise<NodeJS.ProcessEnv>}
 */
async function buildClaudeChildEnv(reflectData, env = process.env, logger = log, options = {}) {
  const childEnv = { ...env };
  applyClaudeRuntimeTimeouts(childEnv);
  const provider = normalizeReflectProviderName(env.GH_AW_LLM_PROVIDER, "anthropic");
  const copilotProvider = canonicalProviderName(provider) === "copilot";
  const isMainLaunch = !isDetectionPhase(env.GH_AW_PHASE);
  const envEffortOverride = (env.CLAUDE_CODE_EFFORT_LEVEL || "").trim();
  const omitEffortOnly = isMainLaunch && !options.cliEffort && envEffortOverride.toLowerCase() === "unset";
  const selectorOptions = {
    engine: "claude",
    provider: copilotProvider ? "copilot" : provider,
    supportedEfforts: omitEffortOnly ? [] : undefined,
    effortOverride: omitEffortOnly ? null : options.cliEffort || envEffortOverride || null,
    reflectData,
    env,
    logger,
    fetchImpl: options.fetchImpl,
  };
  if (env.GH_AW_MODEL_ROUTING === "1") {
    const result = resolveClaudeModelRouting(reflectData, env, logger);
    if (result.error || !result.selection) throw new Error(`${result.error || "AWF model routing selection is missing"}; refusing to start Claude`);
    await recordRoutedBaseline({ ...selectorOptions, runtimeModel: env.ANTHROPIC_MODEL || "" });
    childEnv.ANTHROPIC_MODEL = result.selection.wire_model;
    delete childEnv.GH_AW_MODEL_FALLBACK;
    if (result.effort) childEnv.CLAUDE_CODE_EFFORT_LEVEL = result.effort;
    else delete childEnv.CLAUDE_CODE_EFFORT_LEVEL;
    const endpointOverride = result.selection.selected_endpoint && result.selection.selected_endpoint !== result.selection.endpoint ? ` selected_endpoint=${result.selection.selected_endpoint}` : "";
    logger(`inference routing: mode=awf-routed model=${result.selection.wire_model} effort=${result.selection.effort || "(unset)"} endpoint=${result.selection.endpoint}${endpointOverride}`);
  } else {
    applyModelFallback(childEnv, "ANTHROPIC_MODEL", logger);
  }
  if (env.GH_AW_MODEL_ROUTING !== "1" && env.GH_AW_LLM_PROVIDER_EXPLICIT === "1" && !copilotProvider) {
    const overriddenModel = /^copilot\/(.+)$/i.exec(String(childEnv.ANTHROPIC_MODEL || "").trim());
    if (overriddenModel) childEnv.ANTHROPIC_MODEL = overriddenModel[1];
  }
  let selectedViaTierSelector = false;
  if (env.GH_AW_MODEL_ROUTING !== "1") {
    const catalogDisabled = isModelCatalogDisabled(env);
    const effectiveModel = String(childEnv.ANTHROPIC_MODEL || "").trim();
    const selectorEnabled = canUseAWFMainModelSelector(reflectData, env);
    // An authored default needs the catalogue, not the selector. The resolver can refresh a failed read.
    const canResolveDefault = !effectiveModel && canResolveOmittedClaudeModel(env);
    const deferredDefault = !effectiveModel && env.GH_AW_MODEL_AGENT_CLAUDE === "";
    const aliasMap = selectorEnabled || canResolveDefault || deferredDefault ? loadModelAliasMap({ reflectData, env }) : undefined;
    const hasDefault = hasAuthoredDefaultAlias(aliasMap);
    if (deferredDefault && hasDefault && !canResolveDefault) {
      throw new Error("Claude cannot resolve the authored default model in this launch; enable AWF reflection and the model catalogue for the main agent, or set an explicit model");
    }
    const intent = getAWFMainModelIntent({ configuredModel: effectiveModel, provider, aliasMap, selectorEnabled, isMainLaunch });
    if (intent.kind === "authored_auto" && intent.providerPrefix) {
      // Resolve the authored alias against the configured endpoint, not the selector prefix.
      childEnv.ANTHROPIC_MODEL = effectiveModel.slice(effectiveModel.indexOf("/") + 1);
    }
    if (intent.kind === "selector") {
      if (intent.providerPrefix === "copilot" && !copilotProvider && env.GH_AW_LLM_PROVIDER_EXPLICIT !== "1") {
        throw new Error("A copilot/ Claude model requires engine.model-provider: github when the model is selected dynamically; configure the provider and its credentials before running Claude");
      }
      const selected = await selectModelFromAWF({
        ...selectorOptions,
        effortOverride: omitEffortOnly ? null : selectorOptions.effortOverride || intent.effortOverride,
        configuredModel: effectiveModel,
      });
      if (selected.status === "selected") {
        selectedViaTierSelector = true;
        childEnv.ANTHROPIC_MODEL = selected.selection.wire_model;
        if (!options.cliEffort) {
          if (selected.mappedEffort) childEnv.CLAUDE_CODE_EFFORT_LEVEL = selected.mappedEffort;
          else if (!envEffortOverride) delete childEnv.CLAUDE_CODE_EFFORT_LEVEL;
        }
        logger(`inference routing: mode=awf-tier-selector model=${selected.selection.wire_model} effort=${selected.selection.effort || "(unset)"} endpoint=${selected.selection.endpoint}`);
      }
    }
    if (!selectedViaTierSelector && (effectiveModel || (canResolveDefault && hasDefault))) {
      const resolution = await resolveEngineModel({
        engine: "claude",
        role: "main",
        configuredModel: String(childEnv.ANTHROPIC_MODEL || "").trim(),
        provider,
        aliasMap,
        reflectData,
        refetchReflectData: options.refetchReflectData,
        preserveAuto: intent.kind !== "authored_auto",
        normalize: catalogDisabled ? result => result.resolvedModel : result => normalizeClaudeModel(result.resolvedModel, provider, childEnv, { reflectData: result.reflectData, logger }),
        logger,
        env,
      });
      if (resolution.reflectData) reflectData = resolution.reflectData;
      childEnv.ANTHROPIC_MODEL = resolution.engineModel;
    }
  }
  const resolved = reflectData ? resolveProviderEndpointFromReflect({ provider: copilotProvider ? "github" : provider, reflectData, logger }) : null;
  if (copilotProvider && (!resolved || canonicalProviderName(resolved.endpointProvider) !== "copilot")) {
    throw new Error("Claude GitHub Copilot inference requires a configured Copilot endpoint from AWF /reflect; keep the agent sandbox enabled and configure permissions.copilot-requests: write or COPILOT_GITHUB_TOKEN");
  }
  if (env.GH_AW_MODEL_ROUTING === "1" && !copilotProvider && (!resolved?.baseUrl || canonicalProviderName(resolved.endpointProvider) !== "anthropic")) {
    throw new Error("Claude native Anthropic model routing requires the configured Anthropic endpoint from AWF /reflect; refusing to start Claude");
  }
  if (resolved?.baseUrl) {
    childEnv.ANTHROPIC_BASE_URL = resolved.baseUrl;
    logger(`configured ANTHROPIC_BASE_URL from /reflect for provider=${provider}: ${resolved.baseUrl}`);
  }
  return stripExecutionEvidenceEnv(childEnv);
}

/**
 * Remove fixed model and effort options so routing cannot be overridden by caller arguments.
 * @param {string[]} args
 * @returns {string[]}
 */
function removeClaudeRoutingOverrides(args) {
  const result = [];
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--model" || args[i] === "--effort") {
      i++;
      continue;
    }
    if (args[i].startsWith("--model=") || args[i].startsWith("--effort=")) continue;
    result.push(args[i]);
  }
  return result;
}

/**
 * Read inline JSON, or a file relative to the directory Claude Code starts in.
 * @param {string} settings
 * @returns {Record<string, any>}
 */
function readClaudeSettings(settings) {
  const claudeCwd = process.env.GH_AW_ENGINE_CWD || process.env.GITHUB_WORKSPACE || "";
  try {
    const value = JSON.parse(settings.trim().startsWith("{") ? settings : fs.readFileSync(path.resolve(claudeCwd, settings), "utf8"));
    if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("Expected settings object");
    return value;
  } catch {
    throw new Error("Cannot compose Claude detection settings: expected a JSON object or a readable JSON settings file");
  }
}

/**
 * Claude Code uses the last --settings.
 * @param {string[]} args
 * @returns {number}
 */
function findClaudeSettingsIndex(args) {
  return args.map(arg => arg === "--settings" || arg.startsWith("--settings=")).lastIndexOf(true);
}

/**
 * @param {string[]} args
 * @returns {string | null} the inline JSON or file path passed to --settings
 */
function getClaudeSettingsArg(args) {
  const index = findClaudeSettingsIndex(args);
  if (index < 0) return null;
  return args[index] === "--settings" ? args[index + 1] : args[index].slice("--settings=".length);
}

/**
 * Preserve user settings, otherwise supply Copilot Claude ID mappings from the live
 * inventory and resolved models. Detector-owned settings take precedence during detection.
 * @param {string[]} args
 * @param {NodeJS.ProcessEnv} [env]
 * @param {any} [reflectData]
 * @param {string[]} [resolvedModels]
 * @returns {string[]}
 */
function applyClaudeSettingsEnv(args, env = process.env, reflectData, resolvedModels = []) {
  const settingsIndex = findClaudeSettingsIndex(args);
  if (settingsIndex >= 0 && !isDetectionPhase(env.GH_AW_PHASE)) return args;
  const detectorSettings = settingsIndex >= 0 ? readClaudeSettings(getClaudeSettingsArg(args) ?? "") : null;
  const applySettings = settings => {
    if (!detectorSettings) return settings ? [...args, "--settings", settings] : args;
    // Replace the entire permissions object; configured allow rules or modes
    // must not broaden the detector's narrowly scoped tool permissions.
    const composed = { ...(settings ? readClaudeSettings(settings) : {}), ...detectorSettings };
    // Configured hooks execute independently of tool permissions.
    delete composed.hooks;
    const merged = JSON.stringify(composed);
    return args.map((arg, index) => {
      if (args[settingsIndex] === "--settings") return index === settingsIndex + 1 ? merged : arg;
      return index === settingsIndex ? `--settings=${merged}` : arg;
    });
  };
  const settings = (env.GH_AW_CLAUDE_SETTINGS || "").trim();
  if (settings) return applySettings(settings);
  if (canonicalProviderName(env.GH_AW_LLM_PROVIDER, "anthropic") !== "copilot") return applySettings("");
  const endpoints = reflectData?.endpoints?.filter(endpoint => endpoint?.configured === true && canonicalProviderName(endpoint.provider) === "copilot") || [];
  /** @type {Record<string, string>} */
  const modelOverrides = {};
  for (const value of [...buildCatalogFromReflect({ endpoints }), env.ANTHROPIC_MODEL || "", ...resolvedModels]) {
    const { base } = splitModelIdentifier(value);
    const slash = base.indexOf("/");
    const id = slash > 0 && canonicalProviderName(base.slice(0, slash)) === "copilot" ? base.slice(slash + 1) : base;
    if (id.startsWith("claude-") && id.includes(".")) modelOverrides[id.replaceAll(".", "-")] = id;
  }
  return applySettings(Object.keys(modelOverrides).length ? JSON.stringify({ modelOverrides }) : "");
}

/**
 * The compaction window variable outranks --settings, so look for a workflow's choice in both.
 * @param {NodeJS.ProcessEnv} env
 * @param {string[]} args
 * @returns {boolean}
 */
function hasOwnCompactionSetting(env, args) {
  if (env.CLAUDE_CODE_AUTO_COMPACT_WINDOW || env.CLAUDE_AUTOCOMPACT_PCT_OVERRIDE) return true;
  const settings = getClaudeSettingsArg(args);
  if (!settings) return false;
  try {
    return readClaudeSettings(settings).autoCompactWindow !== undefined;
  } catch {
    return false; // Claude Code reports unreadable settings itself.
  }
}

/**
 * Make Claude Code compact at 80% of the prompt size where the session's model starts to cost
 * more per token. AWF also lists a threshold for models whose price does not rise there; they
 * keep Claude Code's default, as do threat detection and a workflow with its own setting.
 * @param {NodeJS.ProcessEnv} childEnv
 * @param {any} reflectData
 * @param {string[]} args the final Claude arguments, including --settings
 * @returns {string} the threshold record for the session file, or "" when nothing was set
 */
function applyPriceAwareCompaction(childEnv, reflectData, args) {
  if (isDetectionPhase(childEnv.GH_AW_PHASE) || hasOwnCompactionSetting(childEnv, args)) return "";
  const provider = canonicalProviderName(normalizeReflectProviderName(childEnv.GH_AW_LLM_PROVIDER, "anthropic"));
  const dashed = id => String(id || "").replaceAll(".", "-");
  const model = dashed(splitModelIdentifier(childEnv.ANTHROPIC_MODEL || "").base);
  const endpoints = (reflectData?.endpoints ?? []).filter(endpoint => endpoint?.configured === true && canonicalProviderName(endpoint.provider) === provider);
  const metadata = endpoints.flatMap(endpoint => endpoint.model_metadata ?? []).find(entry => dashed(entry?.id) === model);
  const { default: base, long_context: long } = metadata?.pricing ?? {};
  if (!base?.threshold || !(long?.input > base.input)) return "";
  childEnv.CLAUDE_CODE_AUTO_COMPACT_WINDOW = String(Math.round(base.threshold * 0.8) + CLAUDE_COMPACTION_RESERVE_TOKENS);
  return `compaction_ceilings: ${provider}/${metadata.id}=${base.threshold}`;
}

/** @param {NodeJS.ProcessEnv} env */
function canResolveOmittedClaudeModel(env) {
  const phase = (env.GH_AW_PHASE || "").trim().toLowerCase();
  return (!phase || phase === "agent") && env.GH_AW_MODEL_ROUTING !== "1" && env.AWF_REFLECT_ENABLED === "1" && !isModelCatalogDisabled(env);
}

/** @param {NodeJS.ProcessEnv} env */
function shouldRefreshClaudeModelDiscovery(env) {
  return canResolveOmittedClaudeModel(env) && canonicalProviderName(env.GH_AW_LLM_PROVIDER, "anthropic") === "anthropic" && !resolveModelWithFallback(env, "ANTHROPIC_MODEL") && !hasAuthoredDefaultAlias(loadModelAliasMap({ env }));
}

/**
 * Main entry point: run claude with retry logic for transient API failures.
 */
async function main() {
  // Claude inspects safe outputs strictly: an unreadable file fails the attempt instead of disabling attempt-scoped checks.
  const harness = startEngineHarness({ engine: "claude", harnessName: "Claude harness", log, resolveRetryConfig, safeOutputsOffset: claudeSafeOutputsOffset, softDeadlineStart: "run" });
  if (!harness) return;
  const { command, args, safeOutputsPath, softTimeoutGuard } = harness;
  const { maxRetries, initialDelayMs } = harness.retryConfig;
  const startupRetryLimit = resolveStartupRetryLimit(process.env, log);

  // Resolve the prompt for the initial run (reads --prompt-file content).
  // A missing or unreadable prompt file is treated as a fatal startup error.
  let initialArgs;
  let prompt;
  let pluginDir;
  try {
    const resolved = resolveClaudePromptFileArgs(args);
    prompt = resolved.prompt;
    const capabilities = claudeBareCapabilities(claudeRepositoryEditPolicy(stripContinueArgs(resolved.args), process.env));
    initialArgs = capabilities.args;
    pluginDir = capabilities.pluginDir;
  } catch (err) {
    const e = /** @type {Error} */ err;
    log(`fatal: ${e.message}`);
    process.exit(1);
  }
  // Pre-flight: skip the agent entirely when a noop has already been written by a prior step.
  // Run before /reflect and model selection so a terminal noop exits cleanly without
  // depending on live selector/catalog availability.
  if (harness.shouldSkipForPreexistingNoop()) {
    removeClaudePlugin(pluginDir);
    process.exit(0);
  }
  // Auto model selection needs the configured provider's live inventory.
  const reflection = await fetchAWFReflect({ logger: log });
  let reflectData = reflection.reflectData;
  const refetchReflectData = async () => {
    const { reflectData: refreshedData } = await fetchAWFReflect({ logger: log });
    if (refreshedData) reflectData = refreshedData;
    return refreshedData;
  };
  let childEnv;
  /** @type {string | null} */
  let cliEffort = null;
  try {
    let modelEnv = process.env;
    // Capture the non-routed overrides before replacing them for the actual routed launch.
    for (let i = 0; i < initialArgs.length; i++) {
      if (initialArgs[i] === "--") break;
      if (initialArgs[i] === "--model" && i + 1 < initialArgs.length) {
        modelEnv = { ...modelEnv, ANTHROPIC_MODEL: initialArgs[++i] };
      } else if (initialArgs[i].startsWith("--model=")) {
        modelEnv = { ...modelEnv, ANTHROPIC_MODEL: initialArgs[i].slice("--model=".length) };
      } else if (initialArgs[i] === "--effort" && i + 1 < initialArgs.length) {
        cliEffort = initialArgs[++i].trim();
      } else if (initialArgs[i].startsWith("--effort=")) {
        cliEffort = initialArgs[i].slice("--effort=".length).trim();
      }
    }
    if (!reflection.ok && reflection.reason !== "disabled" && shouldRefreshClaudeModelDiscovery(modelEnv)) {
      log("awf-reflect: retrying once before native Claude automatic model selection");
      const { reflectData: refreshedData } = await fetchAWFReflect({ logger: log, timeoutMs: Math.min(AWF_REFLECT_TIMEOUT_MS, CLAUDE_DISCOVERY_REFRESH_TIMEOUT_MS) });
      reflectData = refreshedData;
      if (!reflectData) log("awf-reflect: native Claude selector discovery failed after one refresh; using compatibility path");
    }
    childEnv = await buildClaudeChildEnv(reflectData, modelEnv, log, { cliEffort, refetchReflectData });
    if (process.env.GH_AW_MODEL_ROUTING === "1") {
      initialArgs = removeClaudeRoutingOverrides(initialArgs);
      cliEffort = null;
    }
    for (let i = 0; i < initialArgs.length; i++) {
      if (initialArgs[i] === "--") break;
      if (initialArgs[i] === "--model" && i + 1 < initialArgs.length) {
        initialArgs[++i] = childEnv.ANTHROPIC_MODEL;
      } else if (initialArgs[i].startsWith("--model=")) {
        initialArgs[i] = `--model=${childEnv.ANTHROPIC_MODEL}`;
      }
    }
  } catch (error) {
    removeClaudePlugin(pluginDir);
    throw error;
  }

  // A catalogue refresh for sub-agents may no longer list the session's model or its price.
  const mainModelReflectData = reflectData;
  // Sub-agent models are resolved on routed runs too, but a pre-existing noop must not
  // make startup depend on sub-agent model availability. Threat detection uses no
  // sub-agents, so it neither reads, resolves, records nor writes agent files.
  const resolvedSubagentModels = [];
  if (!isDetectionPhase(process.env.GH_AW_PHASE)) {
    let subagents;
    try {
      subagents = await applyClaudeSubagentModels({
        reflectData,
        refetchReflectData,
        provider: normalizeReflectProviderName(process.env.GH_AW_LLM_PROVIDER, "anthropic"),
        pluginDir,
        claudeCommand: command,
        cliEffort,
        env: childEnv,
        logger: log,
      });
    } catch (error) {
      log(`fatal: unexpected error while resolving Claude sub-agent models: ${getErrorMessage(error)}. Refusing to start Claude with unresolved sub-agent models.`);
      subagents = { ok: false };
    }
    if (!subagents.ok) {
      removeClaudePlugin(pluginDir);
      process.exit(1);
    }
    resolvedSubagentModels.push(...subagents.resolutions.map(resolution => resolution.model));
  }

  initialArgs = applyClaudeSettingsEnv(initialArgs, childEnv, reflectData, resolvedSubagentModels);
  const compactionRecord = applyPriceAwareCompaction(childEnv, mainModelReflectData, initialArgs);
  // Claude's own status records reach the unified session, so this one does too.
  if (compactionRecord) process.stdout.write(`${JSON.stringify({ type: "system", subtype: "status", message: compactionRecord })}\n`);
  const freshRetryArgs = stripContinueArgs(initialArgs);
  const continueBaseArgs = freshRetryArgs;
  const safeInitialArgs = initialArgs;
  const safeFreshRetryArgs = freshRetryArgs;

  let lastExitCode = 1;
  let useContinueOnRetry = false;
  let continueDisabledPermanently = false;
  let startupRetriesUsed = 0;
  // Tracks whether the *active session* (the run currently being resumed via --continue)
  // has ever produced an assistant response. Progress means successful model/tool work,
  // not session creation, user messages, or error diagnostics. This must persist across attempts — a later
  // --continue attempt can fail during its own startup (e.g. connection refused before it
  // emits anything) even though earlier attempts in the same session already made progress.
  // Reset only when a genuinely fresh run begins (see below), never on a --continue attempt.
  let sessionHasProgress = false;
  const durableSession = openDurableSession("claude");
  let sessionId = durableSession?.id || undefined;

  // The same soft deadline guards both the retry loop and each active child process.
  const retryRun = await harness.run({
    getRetryMode: () => (useContinueOnRetry ? `--resume ${sessionId}` : "fresh run"),
    runAttempt: async (attempt, observeStrategy, { safeOutputsByteOffset }) => {
      let nativeTerminalRateLimitError = false;
      /** @type {number | null} */
      let retryAfterMs = null;
      // Resume only the captured session; never select the latest unrelated conversation.
      // Claude Code resumes the session from on-disk state; re-sending the original
      // instructions would re-execute the full task from scratch.
      let currentArgs;
      if ((attempt === 0 && durableSession?.id) || (attempt > 0 && useContinueOnRetry)) {
        currentArgs = [...continueBaseArgs, "--resume", sessionId];
      } else {
        if (durableSession?.id && attempt > 0) throw new Error("Durable Claude continuation cannot restart a recorded session as a fresh conversation");
        currentArgs = attempt === 0 ? initialArgs : freshRetryArgs;
        // This attempt starts a brand-new session (either attempt 0, or a fresh
        // retry that discards prior on-disk state) — no assistant progress can carry
        // forward from any earlier attempt, so reset the tracker.
        sessionHasProgress = false;
        sessionId = undefined;
      }

      // Use redacted args for logging when the run carries the prompt text.
      const strategy = selectedHarnessStrategy(currentArgs, "claude");
      observeStrategy(strategy);
      const logArgs = attempt === 0 ? safeInitialArgs : useContinueOnRetry ? currentArgs : safeFreshRetryArgs;
      const result = await runProcess({
        command,
        args: currentArgs,
        attempt,
        log,
        logArgs,
        env: childEnv,
        onStdoutLine: line => {
          observeDurableSession(durableSession, "claude", line);
          if (isRateLimitError(classifiableOutput(line))) nativeTerminalRateLimitError = true;
          retryAfterMs = mergeTerminalRetryAfterMs(retryAfterMs, line, "claude");
        },
        onStderrLine: line => {
          if (isRateLimitError(line)) nativeTerminalRateLimitError = true;
        },
        stdin: attempt > 0 && useContinueOnRetry ? CLAUDE_RESUME_PROMPT : (prompt ?? undefined),
        postResultWatchdog: harness.postResultWatchdog(safeOutputsByteOffset),
        runtimeGuard: softTimeoutGuard
          ? {
              shouldTerminate: () => (Date.now() >= softTimeoutGuard.softDeadlineMs ? { terminate: true, reason: "Claude execution reached its soft deadline" } : false),
            }
          : undefined,
      });
      sessionId = claudeSessionId(result.output) || sessionId;
      return {
        ...result,
        strategy,
        nativeTerminalRateLimitError,
        retryAfterMs,
      };
    },
    handleFailure: async ({ attempt, result }) => {
      const classifierOutput = claudeFailureEvidence(result.output);
      const platformClasses = {
        content_filter: isGitHubProviderCybersecurityPolicyRejection(result.output, process.env.GH_AW_LLM_PROVIDER, "claude"),
        overloaded_error: isOverloadedError(classifierOutput),
        rate_limit_error: isRateLimitError(classifierOutput),
        authentication_failed: isAuthenticationFailedError(classifierOutput),
        transient_error: isHTMLResponseError(classifierOutput),
        invalid_model: isInvalidModelError(classifierOutput),
        connection_refused: isConnectionRefusedError(classifierOutput),
      };
      if (result.runtimeGuardFired && softTimeoutGuard) {
        recordFailureClasses(result, { runtime_guard: true, agent_time_limit_exceeded: true, ...platformClasses });
        emitSoftTimeoutSignal(softTimeoutGuard, "during execution", "Claude harness", log);
        return { action: "stop" };
      }
      if (result.watchdogFired === true && harness.attemptWroteTerminalSafeOutput(result)) {
        log("post-result watchdog stopped an idle process after terminal safe-output — treating as success");
        return { action: "stop", exitCode: 0 };
      }
      const {
        content_filter: isCybersecurityPolicyRejection,
        overloaded_error: isOverloaded,
        rate_limit_error: isRateLimit,
        authentication_failed: isAuthenticationFailed,
        transient_error: isTransientHTMLResponse,
        invalid_model: isInvalidModel,
        connection_refused: isConnectionRefused,
      } = platformClasses;
      const isMaxTurns = isMaxTurnsExit(classifierOutput);
      const isNoDeferredMarker = isNoDeferredMarkerError(classifierOutput);
      const isInvalidJsonBody = isInvalidJsonBodyError(classifierOutput);
      // Accumulate across attempts of the same session: once an assistant response has been
      // observed, it stays true for the remainder of this session's --continue attempts, even
      // if a later attempt's own output contains nothing but startup/transport errors.
      sessionHasProgress = sessionHasProgress || hasClaudeSessionProgress(result.output);
      const denials = claudePermissionDenials(result.output);
      const permissionDeniedCount = denials.count;
      const hasNumerousPermissionDenied = permissionDeniedCount >= 3;
      const crashSignalName = crashSignalNameForExitCode(result.exitCode);
      recordFailureClasses(result, {
        ...platformClasses,
        max_turns: isMaxTurns,
        no_deferred_marker: isNoDeferredMarker,
        invalid_json_body: isInvalidJsonBody,
        permission_denied: hasNumerousPermissionDenied,
        sandbox_runtime_crash: !!crashSignalName,
        cancelled_or_timed_out: isSignalTerminationExitCode(result.exitCode),
      });
      log(
        formatAttemptFailure(attempt, {
          exitCode: result.exitCode,
          crashSignal: crashSignalName || undefined,
          isOverloadedError: isOverloaded,
          isRateLimitError: isRateLimit,
          isAuthenticationFailedError: isAuthenticationFailed,
          isMaxTurnsExit: isMaxTurns,
          isNoDeferredMarkerError: isNoDeferredMarker,
          isInvalidModelError: isInvalidModel,
          isInvalidJsonBodyError: isInvalidJsonBody,
          isConnectionRefusedError: isConnectionRefused,
          isCybersecurityPolicyRejection,
          sessionHasProgress,
          permissionDeniedCount,
          hasNumerousPermissionDenied,
          hasOutput: result.hasOutput,
          retriesRemaining: maxRetries - attempt,
        })
      );

      if (isCybersecurityPolicyRejection) {
        log(`attempt ${attempt + 1}: GitHub provider blocked the request for cybersecurity policy — not retrying; task completion could not be confirmed`);
        return { action: "stop" };
      }

      if (shouldStopForNoopSafeOutputs({ attempt, safeOutputsPath, hasNoopInSafeOutputs, log })) {
        return { action: "stop", exitCode: 0 };
      }

      const guardDecision = await resolveNonRetryableGuardDecision({ attempt, result, log, safeOutputsPath, guardOutput: classifierOutput, isAuthenticationFailed });
      if (guardDecision) return guardDecision;

      const isSignalTermination = isSignalTerminationExitCode(result.exitCode);
      const isCrashSignal = isCrashSignalExitCode(result.exitCode);
      if (sessionHasProgress && (isSignalTermination || isCrashSignal || isNoDeferredMarker || isInvalidJsonBody) && process.env.GH_AW_CLAUDE_ALLOW_FRESH_RESTART !== "true") {
        const reason = "Claude cannot safely resume completed work; refusing to replay the original task. Set GH_AW_CLAUDE_ALLOW_FRESH_RESTART=true only for replay-safe workflows.";
        emitInfrastructureIncomplete(reason, { logger: log });
        log(reason);
        return { action: "stop" };
      }
      if (attempt < maxRetries && result.hasOutput && (isSignalTermination || isCrashSignal)) {
        continueDisabledPermanently = true;
        useContinueOnRetry = false;
        const reason = isCrashSignal
          ? `fatal-signal crash exitCode=${result.exitCode} (signal=${crashSignalName}, failure_reason=sandbox_runtime_crash)`
          : `signal-style termination exitCode=${result.exitCode} (failure_reason=cancelled_or_timed_out)`;
        log(`attempt ${attempt + 1}: ${reason} — will retry with fresh run (--continue disabled permanently) (attempt ${attempt + 2}/${maxRetries + 1})`);
        return { action: "retry" };
      }

      if (attempt === 0 && isAuthenticationFailed && !sessionHasProgress) {
        log(`attempt ${attempt + 1}: authentication failed — not retrying (first-attempt auth failure is non-retryable)`);
        return { action: "stop" };
      }

      if (isInvalidModel) {
        log(`attempt ${attempt + 1}: invalid/unsupported model configuration — not retrying (specify a valid engine model name in workflow frontmatter)`);
        return { action: "stop" };
      }

      if (hasNumerousPermissionDenied) {
        return stopForPermissionDenied({ attempt, output: result.output, safeOutputsPath, log, deniedCommands: denials.commands });
      }

      if (isMaxTurns) {
        log(`attempt ${attempt + 1}: max_turns exit — not retriable via --continue`);
        return { action: "stop" };
      }

      if (isNoDeferredMarker) {
        if (attempt < maxRetries && result.hasOutput) {
          if (!continueDisabledPermanently && !sessionId) {
            log("partial execution produced no session ID — not retrying to avoid resuming an unrelated conversation");
            return { action: "stop" };
          }
          useContinueOnRetry = false;
          continueDisabledPermanently = true;
          log(`attempt ${attempt + 1}: no deferred tool marker on --continue — retrying as fresh run (failure_reason=harness_retry_path_invalid, --continue disabled permanently, attempt ${attempt + 2}/${maxRetries + 1})`);
          return { action: "retry" };
        }
        log(`attempt ${attempt + 1}: no deferred tool marker — not retriable via --continue (failure_reason=harness_retry_path_invalid)`);
        return { action: "stop" };
      }

      if (isInvalidJsonBody) {
        if (attempt < maxRetries && result.hasOutput) {
          useContinueOnRetry = false;
          continueDisabledPermanently = true;
          log(
            `attempt ${attempt + 1}: invalid JSON request body (transport-level serialization bug, likely following a permission_denied) — retrying as fresh run (--continue disabled permanently, attempt ${attempt + 2}/${maxRetries + 1})`
          );
          return { action: "retry" };
        }
        log(`attempt ${attempt + 1}: invalid JSON request body — not retriable via --continue (failure_reason=harness_retry_path_invalid)`);
        return { action: "stop" };
      }

      if (isConnectionRefused && !sessionHasProgress && attempt < maxRetries) {
        useContinueOnRetry = false;
        log(`attempt ${attempt + 1}: connection refused before first assistant response — retrying as fresh run with backoff (attempt ${attempt + 2}/${maxRetries + 1})`);
        return { action: "retry" };
      }

      const isNoProgressOutputFailure = !sessionHasProgress && result.hasOutput && !isSignalTerminationExitCode(result.exitCode) && !isCrashSignalExitCode(result.exitCode);
      if (isNoProgressOutputFailure && attempt < maxRetries && startupRetriesUsed < startupRetryLimit) {
        startupRetriesUsed++;
        useContinueOnRetry = false;
        log(`attempt ${attempt + 1}: output produced but no Claude session progress — retrying startup as fresh run ` + `(startup retry ${startupRetriesUsed}/${startupRetryLimit}, next attempt ${attempt + 2}/${maxRetries + 1})`);
        return { action: "retry", nextDelayMs: initialDelayMs };
      }
      if (isNoProgressOutputFailure) {
        log(`attempt ${attempt + 1}: output produced but no Claude session progress — not retrying (startup retry budget exhausted: ${startupRetriesUsed}/${startupRetryLimit})`);
        return { action: "stop" };
      }

      if (attempt < maxRetries && result.hasOutput) {
        if (!continueDisabledPermanently && !sessionId) {
          log("partial execution produced no session ID — not retrying to avoid resuming an unrelated conversation");
          return { action: "stop" };
        }
        const retryWithContinue = shouldRetryWithContinue({
          attempt,
          maxRetries,
          exitCode: result.exitCode,
          hasOutput: result.hasOutput,
          isNoDeferredMarker,
          continueDisabledPermanently,
        });
        const reason = isTransientHTMLResponse ? "HTML API response (transient)" : isOverloaded ? "overloaded_error (transient)" : isRateLimit ? "rate_limit_error (transient)" : "partial execution";
        useContinueOnRetry = retryWithContinue;
        const retryMode = retryWithContinue ? `--resume ${sessionId}` : "fresh run (session resume disabled permanently)";
        log(`attempt ${attempt + 1}: ${reason} — will retry with ${retryMode} (attempt ${attempt + 2}/${maxRetries + 1})`);
        return { action: "retry" };
      }

      if (attempt >= maxRetries) {
        log(`all ${maxRetries} retries exhausted — giving up (exitCode=${result.exitCode})`);
      } else {
        if (startupRetriesUsed < startupRetryLimit) {
          startupRetriesUsed++;
          useContinueOnRetry = false;
          const nextAttemptNumber = attempt + 2;
          const totalAttempts = maxRetries + 1;
          log(`attempt ${attempt + 1}: no output produced — retrying startup as fresh run ` + `(startup retry ${startupRetriesUsed}/${startupRetryLimit}, next attempt ${nextAttemptNumber} of ${totalAttempts} total attempts)`);
          return { action: "retry", nextDelayMs: initialDelayMs };
        }
        log(
          `attempt ${attempt + 1}: no output produced — not retrying (startup retry budget exhausted: ${startupRetriesUsed}/${startupRetryLimit}; possible causes: binary not found, permission denied, auth failure, or silent startup crash)`
        );
      }

      return { action: "stop" };
    },
  });
  lastExitCode = retryRun.exitCode;

  // Fetch AWF API proxy reflection data and persist to disk for post-run step summary.
  await fetchAWFReflect({ logger: log });

  harness.finish(lastExitCode);
  removeClaudePlugin(pluginDir);
  process.exit(lastExitCode);
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = {
    resolveClaudePromptFileArgs,
    stripPromptFileArgs,
    classifiableOutput,
    isRateLimitError,
    isAuthenticationFailedError,
    isMaxTurnsExit,
    isNoDeferredMarkerError,
    isInvalidModelError,
    isInvalidJsonBodyError,
    isConnectionRefusedError,
    hasClaudeSessionProgress,
    isSignalTerminationExitCode,
    isCrashSignalExitCode,
    crashSignalNameForExitCode,
    shouldRetryWithContinue,
    countPermissionDeniedIssues,
    hasNumerousPermissionDeniedIssues,
    extractDeniedCommands,
    buildMissingToolPermissionIssuePayload,
    emitMissingToolPermissionIssue,
    hasNoopInSafeOutputs,
    hasExpectedSafeOutputs,
    resolveRetryConfig,
    resolveStartupRetryLimit,
    applyModelFallback,
    resolveClaudeModelRouting,
    buildClaudeChildEnv,
    removeClaudeRoutingOverrides,
    applyClaudeSettingsEnv,
  };
}

if (require.main === module) {
  main().catch(err => {
    log(`unexpected error: ${getErrorMessage(err)}`);
    process.exit(1);
  });
}
