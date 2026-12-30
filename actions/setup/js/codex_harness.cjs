// @ts-check

/**
 * OpenAI Codex CLI Harness with Retry Logic
 *
 * Wraps the OpenAI Codex CLI command with retry logic for failures that occur after the
 * session has been partially executed.  Passes all arguments to the codex subprocess,
 * forwarding stdout/stderr and delivering --prompt-file contents through stdin.
 *
 * Retry policy:
 *   - If the process produced any output (hasOutput) and exits with a non-zero code, the
 *     session is considered partially executed. Eligible retries resume the exact observed
 *     thread; failures after staged task output are never replayed.
 *   - Rate-limit errors (HTTP 429 / "rate_limit_exceeded") and server errors (HTTP 500,
 *     503) are well-known transient failure modes and are logged explicitly, but
 *     any partial-execution failure is retried — not just those specific errors.
 *   - If the process produced no output (failed to start / auth error before any work), the
 *     driver does not retry because there is nothing to resume.
 *   - Retries use exponential backoff: 5s → 10s → 20s (capped at 60s) by default.
 *   - Maximum 3 retry attempts after the initial run by default.
 *   - Override via GH_AW_HARNESS_MAX_RETRIES, GH_AW_HARNESS_INITIAL_DELAY_MS,
 *     GH_AW_HARNESS_BACKOFF_MULTIPLIER, GH_AW_HARNESS_MAX_DELAY_MS.
 *
 * Prompt handling:
 *   - The harness expects a `--prompt-file <path>` argument in the args list.
 *   - It reads the file and supplies `-` as the prompt argument, passing contents through stdin.
 *   - The `--prompt-file` flag is a harness-only argument and is not forwarded to codex.
 *
 * Usage: node codex_harness.cjs <command> [args...]
 * Example: node codex_harness.cjs codex exec --dangerously-bypass-approvals-and-sandbox --skip-git-repo-check --prompt-file /tmp/gh-aw/aw-prompts/prompt.txt
 */

"use strict";

const { mergeTerminalRetryAfterMs } = require("./copilot_retry_after.cjs");
const { iterateJsonl, JsonlParser } = require("./jsonl_helpers.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { sessionToolSuccess } = require("./agent_session.cjs");
const { isGitHubProviderCybersecurityPolicyRejection } = require("./github_provider_policy_rejection.cjs");
const fs = require("fs");
const { openDurableSession, observeDurableSession } = require("./durable_native_session.cjs");
const path = require("node:path");
const { DEFAULT_MCP_CALL_WATCHDOG_MS, MCP_CALL_TRANSPORT_GRACE_MS, TMP_GH_AW_PATH } = require("./constants.cjs");
const { loadCompiledConfig, mergeConfig } = require("./codex_config.cjs");
const { parseJsonPrefix } = require("./parse_json_prefix.cjs");
const { runProcess, sleep, MIN_POST_RESULT_WATCHDOG_TIMEOUT_MS, DEFAULT_POST_RESULT_WATCHDOG_IDLE_TIMEOUT_MS, MAX_POST_RESULT_WATCHDOG_TIMEOUT_MS, resolvePostResultWatchdogIdleTimeoutMs } = require("./process_runner.cjs");
const { selectedHarnessStrategy, shouldStopForNoopSafeOutputs, stripExecutionEvidenceEnv } = require("./harness_retry_runner.cjs");
const { formatAttemptFailure, recordFailureClasses, resolveNonRetryableGuardDecision, startEngineHarness, stopAfterUnrecoverableFailure } = require("./harness_engine.cjs");
const {
  AWF_API_PROXY_REFLECT_URL,
  AWF_REFLECT_OUTPUT_PATH,
  AWF_MODELS_URL_TIMEOUT_MS,
  GEMINI_MODEL_NAME_PREFIX,
  enrichReflectModels,
  extractModelIds,
  fetchAWFReflect,
  fetchModelsFromUrl,
  canonicalProviderName,
  normalizeReflectProviderName,
  reflectProviderAliases,
  resolveProviderEndpointFromReflect,
  hasOIDCProviderEndpoint,
} = require("./awf_reflect.cjs");
const { emitInfrastructureIncomplete, emitMissingToolPermissionIssue, hasExpectedSafeOutputs, hasNoopInSafeOutputs } = require("./safeoutputs_cli.cjs");
const { countPermissionDeniedIssues, hasNumerousPermissionDeniedIssues, extractDeniedCommands, buildMissingToolPermissionIssuePayload } = require("./permission_denied_helpers.cjs");
const { createOutputPatternMatcher, emitSoftTimeoutSignal, isAuthenticationFailedError, isHTMLResponseError } = require("./harness_retry_guard.cjs");
const { MODEL_NOT_SUPPORTED_PATTERN: INVALID_MODEL_ERROR_PATTERN } = require("./detect_agent_errors.cjs");
const { resolveRetryConfig } = require("./harness_retry_config.cjs");
const { stopForPermissionDenied } = require("./harness_failure_handling.cjs");
const { hasAttemptTerminalSafeOutput } = require("./harness_safe_outputs.cjs");
const { resolveHarnessPromptFileArgs } = require("./harness_prompt_input.cjs");
const { applyModelFallback, injectModelFlagAfterExec, modelFlagPrefix, normalizeCodexModel, normalizeCodexModelArgs } = require("./model_fallback.cjs");
const { recordRoutedBaseline } = require("./routing_analytics.cjs");
const { ModelAliasResolutionError, hasAuthoredDefaultAlias, isModelCatalogDisabled, loadModelAliasMap, recordModelResolution, resolveConfiguredModel, resolveEngineModel, splitModelIdentifier } = require("./resolve_model_alias.cjs");
const { applyCodexSubagentModels, isDetectionPhase, modelEndpointSupport, restrictReflectToEndpoint } = require("./engine_subagent_models.cjs");
const { calculateWorkingSetFromJSONL } = require("./working_set_metrics.cjs");
const {
  resolveFixedEndpointAWFModelRouting,
  mapAWFRoutingEffort,
  recordAWFModelRoutingOutcome,
  getAWFModelRoutingFailureCode,
  getAWFModelRoutingPolicy,
  canUseAWFMainModelSelector,
  getAWFMainModelIntent,
  selectModelFromAWF,
} = require("./awf_model_routing.cjs");

// Pattern to detect OpenAI rate-limit errors.
// Matches the JSON error type field ("rate_limit_exceeded"), the HTTP status code
// ("429 Too Many Requests"), the client-side exception class ("RateLimitError"), and
// the human-readable message Codex emits inside "Reconnecting..." / error lines:
// "Rate limit reached for <model> in organization <org> on tokens per min (TPM): ..."
const RATE_LIMIT_ERROR_PATTERN = /rate_limit_exceeded|429 Too Many Requests|RateLimitError|Rate limit reached for [^\s]+(?: in organization [^\s]+)? on tokens per min/i;
const TOKEN_PER_MIN_RATE_LIMIT_PATTERN = /Rate limit reached for [^\s]+(?: in organization [^\s]+)? on tokens per min/i;

// Pattern to detect when Codex's internal stream-reconnect budget is fully spent.
// Codex emits "Reconnecting... N/N (reason)" where both numbers are the same when
// the reconnect is the last allowed attempt.  Seeing this pattern together with a
// rate-limit error means the session cannot make forward progress: every reconnect
// attempt immediately fails with the same rate-limit, and a fresh harness run will
// re-encounter the same limit since the same work pattern consumes the same TPM budget.
//
// The backreference \1 requires the two numeric parts of "N/N" to be identical —
// "5/5" matches (exhausted) but "1/5", "3/5", "4/5" do not (still retrying).
const RECONNECT_EXHAUSTED_PATTERN = /Reconnecting\.\.\.\s+(\d+)\/\1\b/;

// Pattern to detect a missing API key at startup — Codex emits this before making any API
// calls when neither CODEX_API_KEY nor OPENAI_API_KEY is available in the environment.
// Example: "ERROR: Missing environment variable: `OPENAI_API_KEY`"
const MISSING_API_KEY_PATTERN = /Missing environment variable:\s*`?(?:CODEX_API_KEY|OPENAI_API_KEY)\b`?/i;

// Pattern to detect OpenAI server-side errors (HTTP 500, 503).
// These are transient infrastructure failures that may resolve on retry.
const SERVER_ERROR_PATTERN = /InternalServerError|ServiceUnavailableError|500 Internal Server Error|503 Service Unavailable/i;

// Pattern to detect deterministic request-validation failures (HTTP 400 `invalid_request_error`
// or `invalid_request_body`, including invalid replayed item IDs during resume)
// within Codex's outer `turn.failed` event. The provider rejects the serialized request itself
// (e.g. `"code": "empty_array"` on `messages[N].content`), so an identical fresh run produces
// an identical rejection: retrying only re-bills the turns that succeeded before the failure point.
const INVALID_REQUEST_ERROR_PATTERN = /invalid_request_(?:error|body)/i;

function isCodexSessionProgress(event) {
  // Cross-engine progress means confirmed successful main-session model/tool work,
  // not session creation, user input, diagnostics, or subagent activity.
  if (event?.parent_thread_id || event?.parentId || event?.agentId) return false;
  if (event?.type === "turn.completed") return true;
  if (event?.type !== "item.completed") return false;
  const item = event.item;
  if (!item || sessionToolSuccess(item) === false || sessionToolSuccess(item.result ?? {}) === false || ["declined", "pending", "in_progress"].includes(item.status) || (typeof item.exit_code === "number" && item.exit_code !== 0))
    return false;
  if (item.type === "agent_message" || item.type === "reasoning") return true;
  if (!["mcp_tool_call", "command_execution", "file_change", "web_search"].includes(item.type)) return false;
  return item.success === true || ["completed", "succeeded", "success"].includes(item.status) || item.exit_code === 0 || (item.type === "web_search" && item.status === undefined);
}

function resolveMCPServerToolTimeouts(config, runtimeToolTimeoutSeconds) {
  const configuredServers = config.defaults?.mcp_servers && typeof config.defaults.mcp_servers === "object" ? config.defaults.mcp_servers : {};
  const defaults = {
    ...config.defaults,
    mcp_servers: Object.fromEntries(
      Object.entries(configuredServers).map(([name, value]) => [
        name,
        typeof value === "object" && value !== null && !Array.isArray(value)
          ? { ...value, ...(Number.isSafeInteger(runtimeToolTimeoutSeconds) && runtimeToolTimeoutSeconds > 0 ? { tool_timeout_sec: runtimeToolTimeoutSeconds } : {}) }
          : value,
      ])
    ),
  };
  const effectiveServers = mergeConfig(defaults, config.overrides || {}).mcp_servers || {};
  return Object.fromEntries(
    Object.entries(effectiveServers).flatMap(([name, value]) => (typeof value?.tool_timeout_sec === "number" && Number.isSafeInteger(value.tool_timeout_sec) && value.tool_timeout_sec > 0 ? [[name, value.tool_timeout_sec]] : []))
  );
}

function createMCPCallWatchdog(timeoutMs, now = Date.now) {
  const pending = new Map();
  const parser = new JsonlParser();
  function track(eventType, item) {
    if (item?.type !== "mcp_tool_call" || typeof item.id !== "string") return;
    if (eventType === "item.started") {
      const callTimeoutMs = typeof timeoutMs === "function" ? timeoutMs(item) : timeoutMs;
      pending.set(item.id, { startedAt: now(), timeoutMs: Number.isSafeInteger(callTimeoutMs) && callTimeoutMs > 0 ? callTimeoutMs : DEFAULT_MCP_CALL_WATCHDOG_MS });
    }
    if (eventType === "item.completed" || eventType === "item.failed") pending.delete(item.id);
  }
  return {
    observe(line) {
      let observed;
      for (const entry of parser.push(line + "\n")) {
        if (entry.type !== "json") continue;
        const event = entry.value;
        track(event?.type, event?.item);
        observed = event;
      }
      return observed;
    },
    observePrefix(prefix) {
      const event = parseJsonPrefix(prefix);
      track(event?.type, event?.item);
      return event;
    },
    expiredTimeoutMs() {
      const current = now();
      for (const call of pending.values()) {
        if (current - call.startedAt >= call.timeoutMs) return call.timeoutMs;
      }
      return null;
    },
    expired() {
      return this.expiredTimeoutMs() !== null;
    },
  };
}

// Codex's `turn.failed` event nests the actual provider error as a JSON string inside
// `error.message` (sometimes doubly-nested, e.g. `error.message` -> `{"error": {...}}`).
// This is a specific, common form of "unsupported model" failure: the configured model does
// not support the `custom` tool type Codex uses for its `apply_patch`/freeform tool schema.
// The provider rejects the whole request before any work happens, surfacing as:
//   {"error": {"message": "Invalid value: 'custom'", "type": "invalid_request_error",
//              "param": "tools", "code": "unknown_parameter"}}
// This is a model-capability mismatch, not a malformed request, so it warrants a dedicated,
// more actionable message than the generic invalid_request_error handling below.

/**
 * Unwraps up to a few levels of Codex's nested provider error payload to find the
 * innermost object that carries string `param`/`code` fields.
 * @param {unknown} error
 * @returns {{ param?: string, code?: string } | null}
 */
function extractNestedProviderErrorDetails(error) {
  const candidates = [error];
  for (let visited = 0; visited < 8 && candidates.length > 0; visited++) {
    const current = candidates.shift();
    if (!current || typeof current !== "object") continue;
    /** @type {{ param?: unknown, code?: unknown, error?: unknown, message?: unknown, metadata?: unknown }} */
    const candidate = current;
    if (typeof candidate.param === "string" && typeof candidate.code === "string") {
      return { param: candidate.param, code: candidate.code };
    }
    if (candidate.error && typeof candidate.error === "object") candidates.push(candidate.error);
    if (typeof candidate.message === "string") {
      const parsed = parseJsonOrUndefined(candidate.message);
      if (parsed !== undefined) candidates.push(parsed);
    }
    if (candidate.metadata && typeof candidate.metadata === "object") {
      /** @type {{ raw?: unknown }} */
      const metadata = candidate.metadata;
      if (typeof metadata.raw === "string") {
        const parsed = parseJsonOrUndefined(metadata.raw);
        if (parsed !== undefined) candidates.push(parsed);
      }
    }
  }
  return null;
}

/**
 * @param {string} value
 * @returns {unknown}
 */
function parseJsonOrUndefined(value) {
  try {
    return JSON.parse(value);
  } catch {
    return undefined;
  }
}

// Post-result watchdog: once the agent writes a terminal safe-output the harness
// arms a watchdog timer and kills the Codex process if it is still running after
// POST_RESULT_WATCHDOG_IDLE_TIMEOUT_MS of inactivity.  This prevents the step from
// hitting its hard timeout when Codex hangs on exit after completing its work.
// Constants and resolvePostResultWatchdogIdleTimeoutMs are imported from process_runner.cjs.
const POST_RESULT_WATCHDOG_IDLE_TIMEOUT_MS = resolvePostResultWatchdogIdleTimeoutMs();
// Codex treats missing_data and report_incomplete as terminal: either ends the agent's useful work.
const CODEX_TERMINAL_SAFE_OUTPUT_OPTIONS = Object.freeze({ includeMissingData: true, includeReportIncomplete: true });

const TOKEN_USAGE_AUDIT_PATH = "/tmp/gh-aw/sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl";
const TOKEN_USAGE_AWF_AUDIT_PATH = "/tmp/gh-aw/sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl";
const TOKEN_USAGE_PATH = "/tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl";
const TOKEN_USAGE_PATHS = [TOKEN_USAGE_AUDIT_PATH, TOKEN_USAGE_AWF_AUDIT_PATH, TOKEN_USAGE_PATH];

const DEFAULT_CONTEXT_REBUILD_FACTOR_LIMIT = 25;
const DEFAULT_CONTEXT_REBUILD_MIN_CUMULATIVE_INPUT_TOKENS = 1000000;
const DEFAULT_CONTEXT_REBUILD_POLL_INTERVAL_MS = 15000;
const DEFAULT_CONTEXT_REBUILD_TERM_GRACE_MS = 5000;

/**
 * Emit a timestamped diagnostic log line to stderr.
 * All driver messages are prefixed with "[codex-harness]" so they are easy to
 * grep out of the combined agent-stdio.log.
 * @param {string} message
 */
function log(message) {
  const ts = new Date().toISOString();
  process.stderr.write(`[codex-harness] ${ts} ${message}\n`);
}

/**
 * Determines if the collected output contains an OpenAI rate-limit error.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
const isRateLimitError = createOutputPatternMatcher(RATE_LIMIT_ERROR_PATTERN);

/**
 * Determines if the collected output indicates OpenAI token-per-minute exhaustion.
 * This limit is workload-dependent and immediate fresh-run retries can consume
 * additional budget without making progress.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
function isTokenPerMinuteRateLimitError(output) {
  return TOKEN_PER_MIN_RATE_LIMIT_PATTERN.test(output);
}

/**
 * Determines if the collected output indicates a missing API key at startup.
 * Codex exits before producing any agent output in this case, so retrying is futile.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
function isMissingApiKeyError(output) {
  return MISSING_API_KEY_PATTERN.test(output);
}

/**
 * Determines if the collected output contains an OpenAI server error.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
function isServerError(output) {
  return SERVER_ERROR_PATTERN.test(output);
}

/**
 * Determines if the collected output indicates an invalid or unavailable model name.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
const isInvalidModelError = createOutputPatternMatcher(INVALID_MODEL_ERROR_PATTERN);

/**
 * Determines if Codex emitted a `turn.failed` provider event containing a deterministic
 * request-validation failure (HTTP 400 `invalid_request_error` or `invalid_request_body`).
 * Such schema-level rejections cannot succeed by replaying the same request or session.
 * Tokens in agent transcripts and tool responses are intentionally ignored.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
function isInvalidRequestError(output) {
  return extractInvalidRequestErrorCode(output) !== null;
}

/**
 * @param {string} output
 * @returns {string | null}
 */
function extractInvalidRequestErrorCode(output) {
  for (const event of iterateJsonl(output)) {
    if (event?.type !== "turn.failed" || !event.error) continue;
    const match = JSON.stringify(event.error).match(INVALID_REQUEST_ERROR_PATTERN);
    if (match) return match[0].toLowerCase();
  }
  return null;
}

/**
 * Determines if Codex emitted a `turn.failed` provider event indicating the configured model
 * does not support Codex's required `custom` tool-calling schema (the provider rejects the
 * `tools` request parameter with code `unknown_parameter`). This is a model-capability mismatch
 * — the model itself is valid but incompatible with Codex — so it is surfaced as a dedicated,
 * non-retryable condition with actionable guidance rather than the generic invalid-request message.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
function isUnsupportedModelToolsError(output) {
  for (const event of iterateJsonl(output)) {
    if (event?.type !== "turn.failed" || !event.error) continue;
    const details = extractNestedProviderErrorDetails(event.error);
    if (details?.param === "tools" && details.code === "unknown_parameter") return true;
  }
  return false;
}

/**
 * Determines if the collected output shows that Codex's internal stream-reconnect
 * retries are exhausted (i.e., the output contains "Reconnecting... N/N" where both
 * numbers are the same, indicating the last reconnect attempt).
 *
 * When this is true together with a rate-limit error, retrying from scratch would
 * immediately encounter the same rate limit and drain the token budget further.
 * @param {string} output - Collected stdout+stderr from the process
 * @returns {boolean}
 */
function isReconnectExhaustedError(output) {
  return RECONNECT_EXHAUSTED_PATTERN.test(output);
}

/**
 * Resolve --prompt-file arguments for the Codex run.
 * Strips the --prompt-file <path> pair from args and appends the file content
 * as the last positional argument, which is where `codex exec` expects the prompt.
 *
 * @param {string[]} args
 * @returns {string[]} Args with --prompt-file resolved to inline prompt content
 */
function resolveCodexPromptFileArgs(args) {
  const { args: filteredArgs, prompt: promptContent } = resolveHarnessPromptFileArgs(args, { logger: log, allowMissingPath: true });

  // Append the prompt content as the last positional argument (codex exec convention).
  if (promptContent !== null) {
    filteredArgs.push(promptContent);
  }

  return filteredArgs;
}

/**
 * Keep prompt contents out of argv. `-` is Codex's explicit stdin prompt.
 * @param {string[]} args
 * @returns {{ args: string[], stdin?: string }}
 */
function resolveCodexPromptInput(args) {
  if (!args.includes("--prompt-file")) return { args };
  if (args.at(-1) === "--prompt-file") throw new Error("--prompt-file requires a readable file path");
  const resolved = resolveCodexPromptFileArgs(args);
  const stdin = resolved.pop();
  return { args: [...resolved, "-"], stdin };
}

/**
 * Resume only an exact, observed thread that was allowed to persist.
 * @param {string[]} args
 * @param {string} threadId
 * @returns {string[] | null}
 */
function buildCodexResumeArgs(args, threadId) {
  if (args[0] !== "exec" || args.at(-1) !== "-" || args.some(arg => ["resume", "fork", "review", "--", "--ephemeral", "--last"].includes(arg)) || !/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(threadId))
    return null;
  // Exec-only options remain before the subcommand, preserving permissions and configuration.
  return [...args.slice(0, -1), "resume", threadId, "-"];
}

/**
 * Inject `--json` after `exec` in the args list so that Codex streams structured
 * JSON Lines (JSONL) to stdout.  This enables machine-readable output for CI
 * pipelines without changing how stderr progress output works.
 *
 * No-op when the subcommand is not `exec` or when `--json` is already present.
 *
 * @param {string[]} args
 * @returns {string[]}
 */
function injectJsonFlag(args) {
  if (args.length === 0 || args[0] !== "exec") return args;
  if (args.includes("--json")) return args;
  return ["exec", "--json", ...args.slice(1)];
}

function getCodexModelEnvVar(env = process.env) {
  if ("GH_AW_MODEL_EVALS_CODEX" in env) {
    return "GH_AW_MODEL_EVALS_CODEX";
  }
  if ("GH_AW_MODEL_DETECTION_CODEX" in env) {
    return "GH_AW_MODEL_DETECTION_CODEX";
  }
  if ("GH_AW_MODEL_AGENT_CODEX" in env) {
    return "GH_AW_MODEL_AGENT_CODEX";
  }
  return "";
}

/**
 * Remove fixed model and reasoning-effort settings before applying a routed selection.
 * @param {string[]} args
 * @returns {string[]}
 */
function removeCodexRoutingOverrides(args) {
  const result = [];
  for (let i = 0; i < args.length; i++) {
    const arg = args[i];
    if (arg === "--model" || arg === "-m") {
      i++;
      continue;
    }
    if (arg.startsWith("--model=") || arg.startsWith("-m=")) continue;
    if ((arg === "-c" || arg === "--config") && /^model_reasoning_effort\s*=/.test(args[i + 1] || "")) {
      i++;
      continue;
    }
    if (/^--config=model_reasoning_effort\s*=/.test(arg)) continue;
    result.push(arg);
  }
  return result;
}

/**
 * Inject the router-selected Codex reasoning effort as a CLI config override.
 * @param {string[]} args
 * @param {string} effort
 * @returns {string[]}
 */
function applyCodexRoutingEffort(args, effort) {
  const execIndex = args.indexOf("exec");
  const index = execIndex < 0 ? args.length : execIndex + 1;
  return [...args.slice(0, index), "-c", `model_reasoning_effort="${effort}"`, ...args.slice(index)];
}

/**
 * Find the index of an unescaped closing TOML triple-quote delimiter (`"""` or `'''`).
 * Basic strings (`"""`) respect backslash escapes; literal strings (`'''`) have no escapes.
 * @param {string} text
 * @param {'"""' | "'''"} delimiter
 * @param {number} [startIndex]
 * @returns {number}
 */
function findUnescapedTomlTripleQuote(text, delimiter, startIndex = 0) {
  const basic = delimiter === '"""';
  for (let i = startIndex; i <= text.length - 3; i++) {
    if (basic && text[i] === "\\") {
      i++;
      continue;
    }
    if (text.startsWith(delimiter, i)) return i;
  }
  return -1;
}

/**
 * Parse a single-line or multiline TOML string value (basic, literal, triple-quoted, or bare token),
 * ignoring trailing `#` comments outside quotes.
 * @param {string} rawValue
 * @returns {string}
 */
function parseTomlScalarString(rawValue) {
  const trimmed = String(rawValue || "").trim();
  if (!trimmed) return "";
  if (trimmed.startsWith('"""')) {
    const match = /^"""\r?\n?([\s\S]*?)"""(?:\s*(?:#.*)?)?$/.exec(trimmed);
    if (!match) return "";
    try {
      return JSON.parse(`"${match[1].replace(/\r?\n/g, "\\n").replace(/(?<!\\)"/g, '\\"')}"`).trim();
    } catch {
      return match[1].trim();
    }
  }
  if (trimmed.startsWith("'''")) {
    const match = /^'''\r?\n?([\s\S]*?)'''(?:\s*(?:#.*)?)?$/.exec(trimmed);
    return match ? match[1].trim() : "";
  }
  if (trimmed.startsWith('"')) {
    const match = /^"((?:\\.|[^"\\])*)"(?:\s*(?:#.*)?)?$/.exec(trimmed);
    if (!match) return "";
    try {
      return JSON.parse(`"${match[1]}"`).trim();
    } catch {
      return match[1].trim();
    }
  }
  if (trimmed.startsWith("'")) {
    const match = /^'([^']*)'(?:\s*(?:#.*)?)?$/.exec(trimmed);
    return match ? match[1].trim() : "";
  }
  return trimmed.replace(/\s*#.*$/, "").trim();
}

/**
 * Extract a `-c` / `--config` key=value assignment when the key matches `keyName`.
 * @param {string} expression
 * @param {string} keyName
 * @returns {string | null}
 */
function parseCodexConfigOverride(expression, keyName) {
  const match = new RegExp(`^${keyName}\\s*=\\s*(.+)$`).exec(String(expression || "").trim());
  if (!match) return null;
  return parseTomlScalarString(match[1]);
}

/**
 * @typedef {{ index: number, prefix: string, isConfig: boolean, value: string }} CodexCliModelMatch
 */

/**
 * Extract top-level `model` and `model_reasoning_effort` overrides from Codex CLI args
 * (`-m`/`--model`, `-c`/`--config model=...`, `-c`/`--config model_reasoning_effort=...`)
 * and config.toml so concrete pins are preserved and runtime efforts feed POST /select-model.
 * @param {string[]} args
 * @param {string} [codexHome]
 * @returns {{ hasCliModel: boolean, cliModel: string, cliModelMatch: CodexCliModelMatch | null, cliModelMatches: CodexCliModelMatch[], hasCliEffort: boolean, cliEffort: string, tomlModel: string, tomlEffort: string, hasCompactionSetting: boolean }}
 */
function extractCodexRuntimeOverrides(args, codexHome = "") {
  let hasCompactionSetting = false;
  /** @type {CodexCliModelMatch | null} */
  let modelFlagMatch = null;
  /** @type {CodexCliModelMatch | null} */
  let modelConfigMatch = null;
  /** @type {CodexCliModelMatch[]} */
  const cliModelMatches = [];
  let hasCliEffort = false;
  let cliEffort = "";
  for (let i = 0; i < args.length; i++) {
    const arg = args[i];
    if (arg === "--") break;
    if ((arg === "--model" || arg === "-m") && i + 1 < args.length) {
      const value = String(args[++i] || "").trim();
      modelFlagMatch = { index: i, prefix: "", isConfig: false, value };
      cliModelMatches.push(modelFlagMatch);
      continue;
    }
    const prefix = modelFlagPrefix(arg);
    if (prefix) {
      const value = arg.slice(prefix.length).trim();
      modelFlagMatch = { index: i, prefix, isConfig: false, value };
      cliModelMatches.push(modelFlagMatch);
      continue;
    }
    let configIndex = i;
    let configPrefix = "";
    let configExpr = "";
    if ((arg === "-c" || arg === "--config") && i + 1 < args.length) {
      configIndex = ++i;
      configPrefix = "model=";
      configExpr = String(args[i] || "");
    } else if (arg.startsWith("--config=")) {
      configPrefix = "--config=model=";
      configExpr = arg.slice("--config=".length);
    } else if (arg.startsWith("-c=")) {
      configPrefix = "-c=model=";
      configExpr = arg.slice("-c=".length);
    }
    if (/^\s*["']?model_(?:auto_compact_token_limit|context_window)["']?\s*=/.test(configExpr || (arg.startsWith("-c") ? arg.slice(2) : ""))) hasCompactionSetting = true;
    if (!configExpr) continue;
    const configModel = parseCodexConfigOverride(configExpr, "model");
    if (configModel !== null) {
      modelConfigMatch = { index: configIndex, prefix: configPrefix, isConfig: true, value: configModel };
      cliModelMatches.push(modelConfigMatch);
      continue;
    }
    const configEffort = parseCodexConfigOverride(configExpr, "model_reasoning_effort");
    if (configEffort !== null) {
      hasCliEffort = true;
      cliEffort = configEffort;
    }
  }
  let tomlModel = "";
  let tomlEffort = "";
  const configPath = codexHome ? path.join(codexHome, "config.toml") : "";
  if (configPath && fs.existsSync(configPath)) {
    try {
      const raw = fs.readFileSync(configPath, "utf8");
      // Walk top-level TOML keys while tracking multiline """ / ''' string boundaries so
      // [headers] or key = value lines inside multiline strings are never misclassified.
      const lines = raw.split(/\r?\n/);
      /** @type {'"""' | "'''" | null} */
      let multiline = null;
      for (let i = 0; i < lines.length; i++) {
        const trimmed = lines[i].trim();
        if (multiline) {
          if (findUnescapedTomlTripleQuote(lines[i], multiline, 0) >= 0) multiline = null;
          continue;
        }
        if (/^\[\[?(?:"(?:[^"\\]|\\.)*"|'[^']*'|[^\]])+\]\]?\s*(?:#.*)?$/.test(trimmed)) break;
        const assignment = /^((?:"(?:[^"\\]|\\.)*"|'[^']*'|[A-Za-z0-9_.\s-])+?)\s*=\s*(.*)$/.exec(trimmed);
        if (!assignment) continue;
        const rawKey = assignment[1].trim();
        const keyName = rawKey.replace(/^["']|["']$/g, "");
        if (keyName === "model_auto_compact_token_limit" || keyName === "model_context_window") hasCompactionSetting = true;
        let value = assignment[2];
        /** @type {'"""' | "'''" | null} */
        const delimiter = value.startsWith('"""') ? '"""' : value.startsWith("'''") ? "'''" : null;
        if (delimiter && findUnescapedTomlTripleQuote(value, delimiter, 3) < 0) {
          if (keyName === "model" || keyName === "model_reasoning_effort") {
            while (i + 1 < lines.length) {
              const nextLine = lines[++i];
              value += "\n" + nextLine;
              if (findUnescapedTomlTripleQuote(nextLine, delimiter, 0) >= 0) break;
            }
          } else {
            multiline = delimiter;
            continue;
          }
        }
        if (keyName !== "model" && keyName !== "model_reasoning_effort") continue;
        const parsed = parseTomlScalarString(value);
        if (!parsed) continue;
        if (keyName === "model") tomlModel = parsed;
        else tomlEffort = parsed;
      }
    } catch {
      // Ignore unreadable TOML; downstream validation handles config errors.
    }
  }
  // Codex applies its dedicated model flag after generic -c overrides.
  const cliModelMatch = modelFlagMatch ?? modelConfigMatch;
  return { hasCliModel: cliModelMatch !== null, cliModel: cliModelMatch?.value ?? "", cliModelMatch, cliModelMatches, hasCliEffort, cliEffort, tomlModel, tomlEffort, hasCompactionSetting };
}

/**
 * Replace captured CLI model argument positions in place with the concrete wire model.
 * @param {string[]} args
 * @param {CodexCliModelMatch[]} matches
 * @param {string} wireModel
 * @returns {string[]}
 */
function applyCodexModelReplacement(args, matches, wireModel) {
  const updated = [...args];
  for (const match of matches) {
    updated[match.index] = match.isConfig ? `${match.prefix}${JSON.stringify(wireModel)}` : `${match.prefix}${wireModel}`;
  }
  return updated;
}

/**
 * Replace all `-m` / `--model` / `-c model=...` flags in place with the concrete wire model.
 * @param {string[]} args
 * @param {string} wireModel
 * @returns {string[]}
 */
function replaceCodexModelArgInPlace(args, wireModel) {
  return applyCodexModelReplacement(args, extractCodexRuntimeOverrides(args).cliModelMatches, wireModel);
}

/**
 * Resolve Codex non-routed model selection: preserve concrete pins (env, CLI -m/--model/-c model=,
 * TOML model, authored default alias), resolve authored auto aliases, and use AWF
 * POST /select-model for unshadowed automatic selection when supported.
 * @param {{
 *   args: string[],
 *   overrides?: ReturnType<typeof extractCodexRuntimeOverrides>,
 *   env?: NodeJS.ProcessEnv,
 *   reflectData?: any,
 *   codexHome?: string,
 *   refetchReflectData?: () => Promise<any>,
 *   fetchImpl?: typeof fetch,
 *   logger?: (message: string) => void,
 * }} options
 * @returns {Promise<{ resolvedModel: string, args: string[], tierSelected: boolean }>}
 */
async function resolveCodexNonRoutedModelSelection(options) {
  const env = options.env || process.env;
  const logger = options.logger || log;
  const provider = env.GH_AW_LLM_PROVIDER || "openai";
  const codexModelEnvVar = getCodexModelEnvVar(env);
  const envModel = codexModelEnvVar ? applyModelFallback(env, codexModelEnvVar, logger) : "";
  const overrides = options.overrides ?? extractCodexRuntimeOverrides(options.args, options.codexHome ?? env.CODEX_HOME ?? "");
  const effectiveModel = overrides.hasCliModel ? overrides.cliModel : envModel || overrides.tomlModel || "";
  const isMainLaunch = !isDetectionPhase(env.GH_AW_PHASE);
  const selectorEnabled = canUseAWFMainModelSelector(options.reflectData, env);
  const aliasMap = selectorEnabled ? loadModelAliasMap({ reflectData: options.reflectData, env }) : undefined;

  const intent = getAWFMainModelIntent({ configuredModel: effectiveModel, provider, aliasMap, selectorEnabled, isMainLaunch });
  if (intent.kind === "selector") {
    if (effectiveModel) {
      // Preserve existing provider-prefix mismatch check (e.g. copilot/auto on native openai).
      normalizeCodexModel(effectiveModel, provider, { env, logger });
    }
    const effortOverride = overrides.cliEffort || overrides.tomlEffort || intent.effortOverride || null;
    const selected = await selectModelFromAWF({
      engine: "codex",
      provider,
      effortOverride,
      configuredModel: effectiveModel,
      reflectData: options.reflectData,
      env,
      logger,
      fetchImpl: options.fetchImpl,
    });
    if (selected.status === "selected") {
      let nextArgs = overrides.hasCliModel ? replaceCodexModelArgInPlace(options.args, selected.selection.wire_model) : injectModelFlagAfterExec(options.args, selected.selection.wire_model);
      if (!overrides.hasCliEffort && !overrides.tomlEffort && selected.mappedEffort) {
        nextArgs = applyCodexRoutingEffort(nextArgs, selected.mappedEffort);
      }
      logger(`inference routing: mode=awf-tier-selector model=${selected.selection.wire_model} effort=${selected.selection.effort || "(unset)"} endpoint=${selected.selection.endpoint}`);
      return { resolvedModel: selected.selection.wire_model, args: nextArgs, tierSelected: true };
    }
  }

  const authoredAuto = intent.kind === "authored_auto";
  const useDefaultAlias = isMainLaunch && !effectiveModel && !overrides.hasCliModel && hasAuthoredDefaultAlias(aliasMap);
  let resolvedModel = "";
  if (authoredAuto || effectiveModel || useDefaultAlias) {
    resolvedModel = await resolveCodexConfiguredModel({
      model: effectiveModel,
      provider,
      aliasMap,
      preserveAuto: !authoredAuto,
      reflectData: options.reflectData,
      refetchReflectData: options.refetchReflectData,
      env,
      logger,
    });
  }
  if (overrides.cliModelMatch) {
    if (resolvedModel && (authoredAuto || resolvedModel !== overrides.cliModel)) {
      return { resolvedModel, args: applyCodexModelReplacement(options.args, [overrides.cliModelMatch], resolvedModel), tierSelected: false };
    }
    return { resolvedModel, args: normalizeCodexModelArgs(options.args, provider, { env, logger }), tierSelected: false };
  }
  let nextArgs = normalizeCodexModelArgs(options.args, provider, { env, logger });
  if (envModel || useDefaultAlias || authoredAuto || (overrides.tomlModel && resolvedModel && resolvedModel !== overrides.tomlModel)) {
    nextArgs = injectModelFlagAfterExec(nextArgs, resolvedModel);
  }
  return { resolvedModel, args: nextArgs, tierSelected: false };
}

/**
 * Run the shared "resolve configured model" step for the Codex main or detection model,
 * filtering alias candidates to `/responses`-capable models when live per-model endpoint
 * metadata is published and failing closed with `unsupported_endpoint` when complete
 * metadata confirms the resolved or exact model lacks `/responses`. Legacy `auto` keeps
 * its Copilot gateway meaning.
 * @param {Pick<Parameters<typeof resolveEngineModel>[0], "aliasMap" | "preserveAuto" | "reflectData" | "refetchReflectData" | "env" | "logger"> & { model: string, provider: string }} options
 * @returns {Promise<string>}
 */
async function resolveCodexConfiguredModel(options) {
  const env = options.env || process.env;
  const logger = options.logger || log;
  const configuredModel = String(options.model || "").trim();
  const preserveAuto = options.preserveAuto ?? true;
  const normalize = (/** @type {{ resolvedModel: string }} */ resolution) => normalizeCodexModel(resolution.resolvedModel, options.provider, { env, logger });
  if (isModelCatalogDisabled(env)) {
    const verbatim = await resolveEngineModel({
      engine: "codex",
      role: "main",
      configuredModel,
      provider: options.provider,
      aliasMap: null,
      reflectData: options.reflectData,
      preserveAuto,
      normalize,
      logger,
      env,
    });
    return verbatim.engineModel;
  }

  const wireApi = getAWFModelRoutingPolicy("codex").endpoints[0] || "";
  const normalizedProvider = normalizeReflectProviderName(options.provider);
  const providers = reflectProviderAliases(normalizedProvider) || new Set([normalizedProvider]);
  const aliasMap = options.aliasMap !== undefined ? options.aliasMap : loadModelAliasMap({ reflectData: options.reflectData, env });
  // Apply an explicit provider override before catalogue lookup so a mismatched prefix
  // (for example copilot/gpt-5.4 on an explicitly configured openai provider) checks
  // the active provider's catalogue instead of an unconfigured prefix provider.
  let lookupModel = configuredModel;
  if (env.GH_AW_LLM_PROVIDER_EXPLICIT === "1" && configuredModel) {
    const slash = configuredModel.indexOf("/");
    if (slash > 0 && canonicalProviderName(configuredModel.slice(0, slash)) !== canonicalProviderName(options.provider)) {
      lookupModel = normalizeCodexModel(configuredModel, options.provider, { env, logger });
    }
  }
  let reflectData = options.reflectData;
  /** @type {Promise<any> | null} */
  let refresh = null;
  const refreshOnce = () => {
    refresh ??= Promise.resolve()
      .then(() => (options.refetchReflectData ? options.refetchReflectData() : null))
      .then(
        refreshed => {
          if (refreshed) reflectData = refreshed;
          return refreshed || null;
        },
        error => {
          logger(`warning: codex model resolution: cannot refresh the awf-reflect catalogue: ${getErrorMessage(error)}`);
          return null;
        }
      );
    return refresh;
  };
  const resolveSnapshot = (/** @type {any} */ data) => {
    const baseOptions = {
      configuredModel: lookupModel,
      aliasMap,
      reflectData: data,
      provider: options.provider,
      preserveAuto,
      noCatalog: env.AWF_REFLECT_ENABLED !== "1" && !data,
      logger,
    };
    const exactOrAlias = resolveConfiguredModel({ ...baseOptions, logger: () => {} });
    if (!wireApi || exactOrAlias.status === "exact") {
      const engineModel = normalize(exactOrAlias);
      const isPreservedAuto = preserveAuto && splitModelIdentifier(engineModel).base.toLowerCase() === "auto";
      const support = wireApi && !isPreservedAuto ? modelEndpointSupport(engineModel, data, providers, wireApi) : null;
      return { resolution: exactOrAlias, engineModel, support };
    }
    const restricted = restrictReflectToEndpoint(data, providers, wireApi);
    try {
      const resolution = resolveConfiguredModel({ ...baseOptions, reflectData: restricted });
      const engineModel = normalize(resolution);
      return { resolution, engineModel, support: modelEndpointSupport(engineModel, data, providers, wireApi) };
    } catch (err) {
      if (err instanceof ModelAliasResolutionError) {
        const unconstrainedModel = normalize(exactOrAlias);
        if (modelEndpointSupport(unconstrainedModel, data, providers, wireApi) === "unsupported") {
          return { resolution: exactOrAlias, engineModel: unconstrainedModel, support: /** @type {const} */ "unsupported" };
        }
      }
      throw err;
    }
  };
  const recordFailure = (/** @type {InstanceType<typeof ModelAliasResolutionError>} */ err, /** @type {string} */ detail = "") => {
    const authoredError = err.configuredModel === configuredModel ? err : new ModelAliasResolutionError(configuredModel, err.reason, { provider: err.provider || options.provider, reflectData: err.reflectData });
    logger(`model resolution: engine=codex role=main configured=${configuredModel} failed cause=${authoredError.reason}: ${authoredError.message}${detail}`);
    recordModelResolution(
      {
        engine: "codex",
        role: "main",
        configured_model: configuredModel,
        resolved_model: null,
        provider: authoredError.provider || canonicalProviderName(options.provider) || null,
        status: "failed",
        cause: authoredError.reason,
      },
      env
    );
    return authoredError;
  };

  let outcome;
  try {
    outcome = resolveSnapshot(reflectData);
  } catch (err) {
    if (!(err instanceof ModelAliasResolutionError)) throw err;
    const initialReflect = reflectData;
    logger(`model alias resolution: retrying awf-reflect model-catalog fetch once before failing for '${configuredModel}'`);
    const refreshed = await refreshOnce();
    if (!refreshed) throw recordFailure(err);
    try {
      outcome = resolveSnapshot(refreshed);
    } catch (retryErr) {
      if (!(retryErr instanceof ModelAliasResolutionError)) throw retryErr;
      const keepInitial = err.reason === "model_unavailable" && (retryErr.reason !== "model_unavailable" || (initialReflect?.models_fetch_complete === true && refreshed?.models_fetch_complete !== true));
      throw recordFailure(keepInitial ? err : retryErr);
    }
  }

  const needsEndpointRefresh = outcome.support === "unknown" || (reflectData?.models_fetch_complete === false && (outcome.support === "unsupported" || outcome.support === null));
  if (needsEndpointRefresh && !refresh && (await refreshOnce())) {
    try {
      outcome = resolveSnapshot(reflectData);
    } catch (retryErr) {
      if (retryErr instanceof ModelAliasResolutionError) throw recordFailure(retryErr);
      throw retryErr;
    }
  }

  if (outcome.support === "unsupported") {
    const resolvedNote = outcome.engineModel && outcome.engineModel !== configuredModel ? ` (resolved to '${outcome.engineModel}')` : "";
    throw recordFailure(new ModelAliasResolutionError(configuredModel, "unsupported_endpoint", { provider: options.provider, reflectData }), `${resolvedNote} (does not list ${wireApi} in supported_endpoints)`);
  }

  logger(`model resolution: engine=codex role=main configured=${configuredModel} resolved=${outcome.engineModel} provider=${outcome.resolution.provider || "(unscoped)"} status=${outcome.resolution.status}`);
  recordModelResolution(
    {
      engine: "codex",
      role: "main",
      configured_model: configuredModel,
      resolved_model: outcome.engineModel,
      provider: outcome.resolution.provider || null,
      status: outcome.resolution.status,
      cause: null,
    },
    env
  );
  return outcome.engineModel;
}

/**
 * Classify a Codex routing selection error. An effort outside the routing contract
 * (for example Codex-native "ultra") is rejected by the shared selection validator
 * before the Codex effort mapper runs; report it as unsupported_effort, like a mapper
 * rejection. Every other error keeps the shared classification.
 * @param {string|null|undefined} error
 * @returns {string}
 */
function getCodexRoutingFailureCode(error) {
  return /^AWF \/reflect returned unsupported reasoning effort /.test(error || "") ? "unsupported_effort" : getAWFModelRoutingFailureCode(error);
}

/**
 * Resolve and apply AWF's selection to a Codex invocation. Codex routes on GitHub
 * Copilot (model-provider: github) or natively on OpenAI, matching the engine's
 * resolved GH_AW_LLM_PROVIDER.
 * @param {any} reflectData
 * @param {string[]} args
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {{selection: any, model: string, args: string[], error: string|null}}
 */
function resolveCodexModelRouting(reflectData, args, env = process.env) {
  const result = resolveFixedEndpointAWFModelRouting({ engine: "Codex", reflectData, env, logger: log });
  if (result.error || !result.selection) {
    recordAWFModelRoutingOutcome({
      status: reflectData?.routing?.status === "failed" ? "failed" : "rejected",
      failure_code: reflectData?.routing?.failure_code || getCodexRoutingFailureCode(result.error),
      detail: result.error,
    });
    return { selection: null, model: "", args, error: result.error || "AWF model routing selection is missing" };
  }
  const mappedEffort = mapAWFRoutingEffort("codex", result.selection.effort);
  if (mappedEffort.error) {
    recordAWFModelRoutingOutcome({ status: "rejected", failure_code: "unsupported_effort", detail: mappedEffort.error });
    return { selection: null, model: "", args, error: mappedEffort.error };
  }
  let routedArgs = removeCodexRoutingOverrides(args);
  routedArgs = injectModelFlagAfterExec(routedArgs, result.selection.wire_model);
  if (mappedEffort.effort) routedArgs = applyCodexRoutingEffort(routedArgs, mappedEffort.effort);
  recordAWFModelRoutingOutcome({
    status: "selected",
    wire_model: result.selection.wire_model,
    endpoint: result.selection.endpoint,
    selected_endpoint: result.selection.selected_endpoint,
    effort: result.selection.effort,
    applied_effort: mappedEffort.effort,
  });
  return { selection: result.selection, model: result.selection.wire_model, args: routedArgs, error: null };
}

/**
 * Build child process environment for Codex execution.
 * Preserve API keys captured at harness startup, even if the parent environment
 * is sanitized later in the run.
 *
 * @param {NodeJS.ProcessEnv} baseEnv
 * @param {string|undefined} codexApiKey
 * @param {string|undefined} openaiApiKey
 * @returns {NodeJS.ProcessEnv}
 */
function buildCodexChildEnv(baseEnv, codexApiKey, openaiApiKey) {
  const childEnv = { ...baseEnv };
  if (codexApiKey) {
    childEnv.CODEX_API_KEY = codexApiKey;
  }
  if (openaiApiKey) {
    childEnv.OPENAI_API_KEY = openaiApiKey;
  }
  return stripExecutionEvidenceEnv(childEnv);
}

/**
 * Keyless Codex may only use the configured OIDC-authenticated AWF endpoint.
 * Reflection is fetched in this run, not accepted from a previous run's file.
 * @param {any} reflectData
 * @param {NodeJS.ProcessEnv} env
 * @param {string} authProvider
 * @returns {boolean}
 */
function hasCodexOIDCProxy(reflectData, env, authProvider) {
  if (env.GH_AW_CODEX_OIDC_AUTH !== authProvider || env.AWF_REFLECT_ENABLED !== "1" || normalizeReflectProviderName(env.GH_AW_LLM_PROVIDER, "openai") !== "openai") return false;
  return hasOIDCProviderEndpoint(reflectData, "openai", authProvider);
}

/**
 * Extract numeric port from a URL string.
 * @param {string} urlString
 * @returns {number|null}
 */
function extractPortFromURL(urlString) {
  if (!urlString || typeof urlString !== "string") return null;
  try {
    const parsed = new URL(urlString);
    if (!parsed.port) return null;
    return Number(parsed.port);
  } catch {
    return null;
  }
}

/**
 * Read Codex openai-proxy base_url from config.toml content.
 * @param {string} tomlContent
 * @returns {string|null}
 */
function extractOpenAIProxyBaseURLFromToml(tomlContent) {
  if (!tomlContent || typeof tomlContent !== "string") return null;
  const providerSection = tomlContent.match(/\[model_providers\.openai-proxy\]([\s\S]*?)(?:\n\[|$)/);
  if (!providerSection) return null;
  const baseURLMatch = providerSection[1].match(/(?:^|\n)\s*base_url\s*=\s*"([^"]+)"/);
  return baseURLMatch && baseURLMatch[1] ? baseURLMatch[1].trim() : null;
}

/**
 * Determine a configured provider endpoint port from AWF /reflect payload.
 * @param {any} reflectData
 * @param {string} [provider]
 * @returns {number|null}
 */
function getConfiguredProviderPortFromReflect(reflectData, provider = "openai") {
  const resolved = resolveProviderEndpointFromReflect({ provider, reflectData, logger: () => {} });
  if (canonicalProviderName(resolved?.endpointProvider) !== canonicalProviderName(provider, "openai")) return null;
  return resolved && resolved.port != null ? resolved.port : null;
}

/**
 * Determine whether AWF /reflect advertises at least one configured endpoint for the
 * selected provider. Used to distinguish "no endpoints configured at all" (best-effort,
 * cannot validate) from "endpoints configured but none for the selected provider"
 * (validation should fail strictly rather than silently pass).
 * @param {any} reflectData
 * @param {string} provider
 * @returns {boolean}
 */
function reflectHasMatchingProviderEndpoint(reflectData, provider) {
  const endpoints = Array.isArray(reflectData?.endpoints) ? reflectData.endpoints.filter(ep => ep && ep.configured === true) : [];
  if (endpoints.length === 0) return true;
  const canonical = canonicalProviderName(provider, "openai");
  return endpoints.some(ep => canonicalProviderName(ep.provider) === canonical);
}

function resolveSafeCodexConfigPath(codexConfigPath, managedRoot = TMP_GH_AW_PATH) {
  try {
    if (!path.isAbsolute(codexConfigPath) || path.resolve(codexConfigPath) !== codexConfigPath) return "";
    const lexicalRoot = path.resolve(managedRoot);
    const relativePath = path.relative(lexicalRoot, codexConfigPath);
    const isWithinRoot = relative => relative !== ".." && !relative.startsWith(`..${path.sep}`) && !path.isAbsolute(relative);
    if (path.basename(codexConfigPath) !== "config.toml" || !isWithinRoot(relativePath)) return "";

    const root = fs.realpathSync(lexicalRoot);
    const expectedRoot = path.join(fs.realpathSync(path.dirname(lexicalRoot)), path.basename(lexicalRoot));
    if (root !== expectedRoot) return "";
    const resolvedPath = path.resolve(codexConfigPath);
    let resolvedDirectory;
    try {
      resolvedDirectory = fs.realpathSync(path.dirname(resolvedPath));
    } catch (error) {
      if (/** @type {NodeJS.ErrnoException} */ error.code === "ENOENT") return resolvedPath;
      return "";
    }
    const relativeDirectory = path.relative(root, resolvedDirectory);
    if (!isWithinRoot(relativeDirectory)) return "";
    const canonicalPath = path.join(resolvedDirectory, path.basename(resolvedPath));
    let stat;
    try {
      stat = fs.lstatSync(canonicalPath);
    } catch (error) {
      if (/** @type {NodeJS.ErrnoException} */ error.code === "ENOENT") return canonicalPath;
      return "";
    }
    return stat.isFile() && !stat.isSymbolicLink() ? canonicalPath : "";
  } catch {
    return "";
  }
}

function resolveRuntimeCodexConfigPath(codexConfigPath) {
  const managedPath = resolveSafeCodexConfigPath(codexConfigPath);
  if (managedPath) return managedPath;
  if (isDetectionPhase(process.env.GH_AW_PHASE) && process.env.RUNNER_TEMP) {
    return (
      resolveSafeCodexConfigPath(codexConfigPath, path.join(process.env.RUNNER_TEMP, "gh-aw", "threat-detection-candidate", "codex-home")) ||
      resolveSafeCodexConfigPath(codexConfigPath, path.join(process.env.RUNNER_TEMP, "gh-aw", "threat-detection"))
    );
  }
  return "";
}

/**
 * Validate that Codex openai-proxy base_url matches the configured provider endpoint from /reflect.
 * @param {{
 *   codexConfigPath: string,
 *   reflectPath: string,
 *   provider?: string,
 *   readFileSync?: (path: import("node:fs").PathOrFileDescriptor, options?: import("node:fs").ObjectEncodingOptions & { flag?: string } | BufferEncoding | null) => string
 * }} options
 * @returns {{ ok: boolean, reason?: string }}
 */
function validateCodexOpenAIBaseURLFromReflect(options) {
  const readFileSync = (options && options.readFileSync) || fs.readFileSync;
  const requestedConfigPath = options && options.codexConfigPath;
  const codexConfigPath = requestedConfigPath ? resolveRuntimeCodexConfigPath(requestedConfigPath) : "";
  const reflectPath = options && options.reflectPath;
  const provider = normalizeReflectProviderName(options?.provider || "openai", "openai");
  if (!requestedConfigPath || !reflectPath) return { ok: true };
  if (!codexConfigPath) return { ok: false, reason: "Codex config path is outside a managed temporary directory" };

  let tomlContent;
  let reflectContent;
  try {
    tomlContent = readFileSync(codexConfigPath, "utf8");
    reflectContent = readFileSync(reflectPath, "utf8");
  } catch {
    return { ok: true };
  }

  const baseURL = extractOpenAIProxyBaseURLFromToml(tomlContent);
  if (!baseURL) return { ok: true };
  const baseURLPort = extractPortFromURL(baseURL);
  if (baseURLPort == null) return { ok: true };

  let reflectData;
  try {
    reflectData = JSON.parse(reflectContent);
  } catch {
    return { ok: true };
  }
  if (!reflectHasMatchingProviderEndpoint(reflectData, provider)) {
    return {
      ok: false,
      reason: `Codex openai-proxy provider mismatch: /reflect has no configured endpoint for provider "${provider}"`,
    };
  }
  const providerPort = getConfiguredProviderPortFromReflect(reflectData, provider);
  if (providerPort == null) return { ok: true };
  if (providerPort !== baseURLPort) {
    return {
      ok: false,
      reason: `Codex openai-proxy base_url port mismatch: config.toml uses ${baseURLPort}, but /reflect reports ${provider} on port ${providerPort}`,
    };
  }
  return { ok: true };
}

/**
 * Configure Codex openai-proxy base_url from /reflect and return env overrides.
 *
 * @param {{ codexConfigPath?: string, reflectPath?: string, provider?: string, reflectData?: any }} options
 * @returns {{ env: NodeJS.ProcessEnv, configured: boolean }}
 */
function configureCodexProviderFromReflect(options) {
  const env = { ...process.env };
  const requestedConfigPath = options && options.codexConfigPath;
  let codexConfigPath = requestedConfigPath || "";
  const reflectPath = (options && options.reflectPath) || AWF_REFLECT_OUTPUT_PATH;
  const provider = normalizeReflectProviderName(options?.provider || process.env.GH_AW_LLM_PROVIDER, "openai");
  if (!reflectPath) return { env, configured: false };
  if (codexConfigPath) codexConfigPath = resolveRuntimeCodexConfigPath(codexConfigPath);
  if (requestedConfigPath && !codexConfigPath) {
    log("warning: refusing to update Codex config outside the managed temporary directory");
    return { env, configured: false };
  }
  try {
    const reflectData = options?.reflectData || JSON.parse(fs.readFileSync(reflectPath, "utf8"));
    const resolved = resolveProviderEndpointFromReflect({ provider, reflectData, logger: log });
    if (!resolved || !resolved.baseUrl) return { env, configured: false };
    env.OPENAI_BASE_URL = resolved.baseUrl;
    log(`configured OPENAI_BASE_URL from /reflect for provider=${provider}: ${resolved.baseUrl}`);
    if (codexConfigPath) {
      const tomlContent = fs.readFileSync(codexConfigPath, "utf8");
      const providerSectionPattern = /\[model_providers\.openai-proxy\][\s\S]*?(?=\n\[|$)/;
      const baseLine = `base_url = "${resolved.baseUrl}"`;
      if (!providerSectionPattern.test(tomlContent)) return { env, configured: false };
      const rewritten = tomlContent.replace(providerSectionPattern, section => {
        if (/(?:^|\n)\s*base_url\s*=/.test(section)) {
          return section.replace(/(?:^|\n)\s*base_url\s*=\s*(?:"[^"]*"|'[^']*'|[^\n]+)/, `\n${baseLine}`);
        }
        return `${section.trimEnd()}\n${baseLine}\n`;
      });
      fs.writeFileSync(codexConfigPath, rewritten, "utf8");
    }
    return { env, configured: true };
  } catch (error) {
    const err = /** @type {Error} */ error;
    log(`warning: unable to configure provider endpoint from /reflect: ${err.message}`);
    return { env, configured: false };
  }
}

/**
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {{ enabled: boolean, maxRebuildFactor: number, minCumulativeInputTokens: number, pollIntervalMs: number, termGraceMs: number }}
 */
function resolveContextRebuildCircuitBreakerConfig(env = process.env) {
  const enabledValue = env.GH_AW_CODEX_CONTEXT_REBUILD_CIRCUIT_BREAKER;
  const enabled = enabledValue == null || !/^(0|false|off|no)$/i.test(String(enabledValue).trim());
  const maxRebuildFactorRaw = Number(env.GH_AW_CODEX_MAX_REBUILD_FACTOR);
  const minCumulativeInputTokensRaw = Number(env.GH_AW_CODEX_REBUILD_MIN_CUMULATIVE_INPUT_TOKENS);
  const pollIntervalRaw = Number(env.GH_AW_CODEX_REBUILD_GUARD_POLL_MS);
  const termGraceRaw = Number(env.GH_AW_CODEX_REBUILD_GUARD_TERM_GRACE_MS);
  return {
    enabled,
    // A rebuild factor of exactly 1 means "no rebuild at all", so it is accepted as the
    // most aggressive valid threshold; anything below 1 is not a reachable factor.
    maxRebuildFactor: Number.isFinite(maxRebuildFactorRaw) && maxRebuildFactorRaw >= 1 ? maxRebuildFactorRaw : DEFAULT_CONTEXT_REBUILD_FACTOR_LIMIT,
    minCumulativeInputTokens: Number.isFinite(minCumulativeInputTokensRaw) && Math.floor(minCumulativeInputTokensRaw) >= 1 ? Math.floor(minCumulativeInputTokensRaw) : DEFAULT_CONTEXT_REBUILD_MIN_CUMULATIVE_INPUT_TOKENS,
    pollIntervalMs: Number.isFinite(pollIntervalRaw) && pollIntervalRaw > 0 ? Math.max(1000, Math.floor(pollIntervalRaw)) : DEFAULT_CONTEXT_REBUILD_POLL_INTERVAL_MS,
    termGraceMs: Number.isFinite(termGraceRaw) && termGraceRaw > 0 ? Math.max(250, Math.floor(termGraceRaw)) : DEFAULT_CONTEXT_REBUILD_TERM_GRACE_MS,
  };
}

/**
 * Returns the working set from the most recently written candidate that yields usable
 * measurements. Candidates are ordered by modification time (newest first) so the breaker
 * tracks the active run rather than whichever path happens to be listed first, and
 * candidates that are missing, empty, or unparseable (`measurement_state` of
 * `"unavailable"`) are skipped so a stale or malformed file cannot silently disable it.
 * File access is asynchronous to avoid blocking the driver's event loop while polling.
 * @param {string[]} paths
 * @returns {Promise<ReturnType<typeof calculateWorkingSetFromJSONL>["workingSet"] | null>}
 */
async function readWorkingSetFromTokenUsage(paths = TOKEN_USAGE_PATHS) {
  /** @type {{ path: string, mtimeMs: number }[]} */
  const candidates = [];
  for (const candidate of paths) {
    if (!candidate) continue;
    try {
      const stat = await fs.promises.stat(candidate);
      if (!stat.isFile() || stat.size <= 0) continue;
      candidates.push({ path: candidate, mtimeMs: stat.mtimeMs });
    } catch {
      continue;
    }
  }
  candidates.sort((a, b) => b.mtimeMs - a.mtimeMs);
  for (const candidate of candidates) {
    try {
      const content = await fs.promises.readFile(candidate.path, "utf8");
      if (!content.trim()) continue;
      const workingSet = calculateWorkingSetFromJSONL(content).workingSet;
      if (!workingSet || workingSet.measurement_state === "unavailable") continue;
      return workingSet;
    } catch {
      continue;
    }
  }
  return null;
}

/**
 * @param {ReturnType<typeof calculateWorkingSetFromJSONL>["workingSet"] | null} workingSet
 * @param {{ maxRebuildFactor: number, minCumulativeInputTokens: number }} config
 * @returns {{ terminate: boolean, reason: string }}
 */
function evaluateContextRebuildCircuitBreaker(workingSet, config) {
  if (!workingSet || typeof workingSet !== "object") {
    return { terminate: false, reason: "" };
  }
  const rebuildFactor = typeof workingSet.rebuild_factor === "number" && Number.isFinite(workingSet.rebuild_factor) ? workingSet.rebuild_factor : null;
  const cumulativeInputTokens = Number.isFinite(workingSet.cumulative_input_tokens) ? Number(workingSet.cumulative_input_tokens) : 0;
  if (rebuildFactor == null || rebuildFactor < config.maxRebuildFactor) {
    return { terminate: false, reason: "" };
  }
  if (!Number.isFinite(cumulativeInputTokens) || cumulativeInputTokens < config.minCumulativeInputTokens) {
    return { terminate: false, reason: "" };
  }
  return {
    terminate: true,
    reason: `context-rebuild circuit breaker tripped: rebuild_factor=${rebuildFactor.toFixed(2)} cumulative_input_tokens=${Math.round(cumulativeInputTokens)} thresholds=${config.maxRebuildFactor}/${config.minCumulativeInputTokens}`,
  };
}

/**
 * Evaluate the context-rebuild circuit breaker for a single Codex attempt. Once the
 * agent has emitted a terminal safe-output for this attempt, the breaker must not
 * preempt it with a synthetic report_incomplete; the post-result watchdog handles
 * any slow Codex shutdown separately.
 * @param {ReturnType<typeof calculateWorkingSetFromJSONL>["workingSet"] | null} workingSet
 * @param {{ maxRebuildFactor: number, minCumulativeInputTokens: number }} config
 * @param {{ safeOutputsPath?: string, safeOutputsByteOffset?: number, logger?: (msg: string) => void }=} options
 * @returns {{ terminate: boolean, reason: string }}
 */
function evaluateContextRebuildCircuitBreakerForAttempt(workingSet, config, options) {
  const decision = evaluateContextRebuildCircuitBreaker(workingSet, config);
  if (!decision.terminate) return decision;

  const safeOutputsPath = options && typeof options.safeOutputsPath === "string" ? options.safeOutputsPath : "";
  const safeOutputsByteOffset = options?.safeOutputsByteOffset ?? 0;
  const logger = options && options.logger ? options.logger : () => {};
  if (hasAttemptTerminalSafeOutput(safeOutputsPath, safeOutputsByteOffset, { ...CODEX_TERMINAL_SAFE_OUTPUT_OPTIONS, logger })) {
    logger(`context-rebuild circuit breaker threshold exceeded after terminal safe-output was emitted — allowing Codex to exit normally`);
    return { terminate: false, reason: "" };
  }

  return decision;
}

/**
 * Main entry point: run codex with retry logic for transient API failures.
 * Eligible retries use Codex's native exact-session resume command.
 */
async function main() {
  const harness = startEngineHarness({ engine: "codex", harnessName: "Codex harness", log, resolveRetryConfig });
  if (!harness) return;
  const { command, args, safeOutputsPath, softTimeoutGuard } = harness;
  const { maxRetries: MAX_RETRIES } = harness.retryConfig;

  // Pre-flight: skip the agent entirely when a noop has already been written by a prior step.
  // This check runs before API key validation so that a noop can be honoured even when credentials are absent.
  if (harness.shouldSkipForPreexistingNoop()) {
    process.exit(0);
  }

  // Diagnose API key presence so CI failures can be triaged without exposing secret values.
  const codexApiKey = process.env.CODEX_API_KEY;
  const openaiApiKey = process.env.OPENAI_API_KEY;
  const codexChildEnv = buildCodexChildEnv(process.env, codexApiKey, openaiApiKey);
  log(`secrets: CODEX_API_KEY=${codexApiKey ? `set (length=${codexApiKey.length})` : "not set"}` + ` OPENAI_API_KEY=${openaiApiKey ? `set (length=${openaiApiKey.length})` : "not set"}`);

  const azureOIDC = process.env.GH_AW_CODEX_OIDC_AUTH === "azure";
  const openaiWIF = process.env.GH_AW_CODEX_OIDC_AUTH === "openai";
  const oidcAuth = azureOIDC || openaiWIF;
  // Pre-flight: require a key unless the compiler selected sidecar-owned OIDC.
  // Without a key, codex exits immediately with "Missing environment variable" and every
  // retry attempt fails the same way. Failing here avoids burning the retry budget and
  // surfaces a clear, actionable message in CI logs.
  if (!codexApiKey && !openaiApiKey && !oidcAuth) {
    log("fatal: no API key available - set CODEX_API_KEY or OPENAI_API_KEY and retry");
    process.exit(1);
  }

  // Resolve the prompt for the initial run (reads --prompt-file content).
  // A missing or unreadable prompt file is treated as a fatal startup error.
  let resolvedArgs;
  let promptInput;
  try {
    promptInput = resolveCodexPromptInput(args);
    resolvedArgs = promptInput.args;
  } catch (err) {
    const e = /** @type {Error} */ err;
    log(`fatal: ${e.message}`);
    process.exit(1);
  }

  const codexModelEnvVar = getCodexModelEnvVar(process.env);
  const modelRoutingRequired = process.env.GH_AW_MODEL_ROUTING === "1";
  /** @type {any} */
  let reflectData = null;
  if (process.env.AWF_REFLECT_ENABLED === "1" || modelRoutingRequired) {
    const reflectResult = await fetchAWFReflect({ logger: log });
    if (reflectResult.ok && reflectResult.reflectData) reflectData = reflectResult.reflectData;
  }
  if (azureOIDC && !hasCodexOIDCProxy(reflectData, process.env, "azure")) {
    log("fatal: Azure OIDC requires a configured OpenAI AWF proxy with github-oidc/azure authentication; refusing to start Codex");
    process.exit(1);
    return;
  }
  if (openaiWIF && !hasCodexOIDCProxy(reflectData, process.env, "openai")) {
    log("fatal: OpenAI WIF requires a configured OpenAI AWF proxy with github-oidc/openai authentication; refusing to start Codex");
    process.exit(1);
    return;
  }
  let resolvedModel;
  let mainModelReflectData = reflectData;
  const overrides = extractCodexRuntimeOverrides(resolvedArgs, process.env.CODEX_HOME);
  if (modelRoutingRequired) {
    const result = resolveCodexModelRouting(reflectData, resolvedArgs);
    if (result.error || !result.selection) {
      log(`fatal: ${result.error || "AWF model routing selection is missing"}; refusing to start Codex`);
      process.exit(1);
      return;
    }
    const provider = process.env.GH_AW_LLM_PROVIDER || "openai";
    await recordRoutedBaseline({
      engine: "codex",
      provider,
      runtimeModel: overrides.hasCliModel ? overrides.cliModel : (codexModelEnvVar ? process.env[codexModelEnvVar]?.trim() : "") || overrides.tomlModel || "",
      effortOverride: overrides.cliEffort || overrides.tomlEffort,
      reflectData: restrictReflectToEndpoint(reflectData, reflectProviderAliases(provider) || new Set([provider]), getAWFModelRoutingPolicy("codex").endpoints[0]),
      logger: log,
    });
    resolvedModel = result.model;
    resolvedArgs = result.args;
    const endpointOverride = result.selection.selected_endpoint && result.selection.selected_endpoint !== result.selection.endpoint ? ` selected_endpoint=${result.selection.selected_endpoint}` : "";
    log(`inference routing: mode=awf-routed model=${resolvedModel} effort=${result.selection.effort || "(unset)"} endpoint=${result.selection.endpoint}${endpointOverride}`);
  } else {
    try {
      const nonRouted = await resolveCodexNonRoutedModelSelection({
        args: resolvedArgs,
        overrides,
        env: process.env,
        reflectData,
        codexHome: process.env.CODEX_HOME || "",
        refetchReflectData: async () => {
          if (process.env.AWF_REFLECT_ENABLED !== "1") return null;
          const refreshed = await fetchAWFReflect({ logger: log });
          if (!refreshed.ok || !refreshed.reflectData) return null;
          mainModelReflectData = refreshed.reflectData;
          return mainModelReflectData;
        },
        logger: log,
      });
      resolvedModel = nonRouted.resolvedModel;
      resolvedArgs = nonRouted.args;
    } catch (err) {
      log(`fatal: ${getErrorMessage(err)}`);
      process.exit(1);
      return;
    }
  }
  if (codexModelEnvVar && resolvedModel) {
    process.env[codexModelEnvVar] = resolvedModel;
    codexChildEnv[codexModelEnvVar] = resolvedModel;
  }

  // Workflow-declared sub-agents become native Codex TOML roles in $CODEX_HOME/agents with
  // their resolved models before Codex starts; any failure stops the run before spawn.
  // Threat detection uses no sub-agents.
  if (!isDetectionPhase(process.env.GH_AW_PHASE)) {
    if (resolvedArgs[0] === "exec" && resolvedModel && !overrides.hasCompactionSetting) {
      const provider = canonicalProviderName(normalizeReflectProviderName(process.env.GH_AW_LLM_PROVIDER, "openai"));
      const model = splitModelIdentifier(resolvedModel).base;
      const endpoints = (mainModelReflectData?.endpoints ?? []).filter(endpoint => endpoint?.configured === true && canonicalProviderName(endpoint.provider) === provider);
      const metadata = endpoints.flatMap(endpoint => endpoint.model_metadata ?? []).find(entry => typeof entry?.id === "string" && entry.id.toLowerCase() === model.toLowerCase());
      const { default: base, long_context: long } = metadata?.pricing ?? {};
      if (base?.threshold > 0 && long?.input > base.input) {
        // Leave room for tool output and the summary request itself.
        const limit = Math.floor(base.threshold * 0.8);
        resolvedArgs = ["exec", "-c", `model_auto_compact_token_limit=${limit}`, ...resolvedArgs.slice(1)];
        const message = `compaction_ceilings: ${provider}/${model}=${base.threshold}`;
        process.stdout.write(`${JSON.stringify({ type: "session.info", data: { message } })}\n`);
      }
    }
    const subagents = await applyCodexSubagentModels({
      reflectData,
      refetchReflectData: async () => {
        if (process.env.AWF_REFLECT_ENABLED !== "1") return null;
        const refreshed = await fetchAWFReflect({ logger: log });
        return refreshed.ok && refreshed.reflectData ? refreshed.reflectData : null;
      },
      provider: process.env.GH_AW_LLM_PROVIDER || "openai",
      codexHome: process.env.CODEX_HOME || "",
      env: process.env,
      logger: log,
    });
    if (subagents && subagents.ok === false) {
      process.exit(1);
      return;
    }
  }

  // Prompts remain on stdin; use a placeholder in the argument diagnostic.
  const hadPromptFile = args.includes("--prompt-file");
  const safeArgs = hadPromptFile && resolvedArgs.length > 0 ? [...resolvedArgs.slice(0, -1), "<prompt via stdin>"] : resolvedArgs;

  // Inject --json after `exec` to stream structured JSONL events to stdout, making
  // Codex output machine-readable in CI without affecting the stderr progress stream.
  resolvedArgs = injectJsonFlag(resolvedArgs);

  const codexHome = process.env.CODEX_HOME || "";
  let codexEnv = codexChildEnv;
  const providerConfig = configureCodexProviderFromReflect({
    codexConfigPath: codexHome ? `${codexHome}/config.toml` : "",
    reflectPath: AWF_REFLECT_OUTPUT_PATH,
    provider: process.env.GH_AW_LLM_PROVIDER || "openai",
    reflectData: oidcAuth ? reflectData : undefined,
  });
  if (providerConfig.configured) {
    codexEnv = { ...codexEnv, ...providerConfig.env };
  }
  if (oidcAuth && (!codexHome || !providerConfig.configured)) {
    const oidcProvider = process.env.GH_AW_CODEX_OIDC_AUTH === "azure" ? "Azure" : "OpenAI";
    log(`fatal: unable to configure Codex for the ${oidcProvider} OIDC AWF proxy; refusing to start Codex`);
    process.exit(1);
    return;
  }
  if (codexHome) {
    const validation = validateCodexOpenAIBaseURLFromReflect({
      codexConfigPath: `${codexHome}/config.toml`,
      reflectPath: AWF_REFLECT_OUTPUT_PATH,
      provider: process.env.GH_AW_LLM_PROVIDER || "openai",
    });
    if (!validation.ok) {
      log(`fatal: ${validation.reason}`);
      process.exit(1);
    }
  }

  let lastExitCode = 1;
  // The shared soft deadline includes preflight time and is checked both between and during attempts.
  const contextRebuildCircuitBreaker = resolveContextRebuildCircuitBreakerConfig(process.env);
  const configuredToolTimeout = Number(codexEnv.GH_AW_TOOL_TIMEOUT);
  const fallbackToolTimeoutMs = Number.isSafeInteger(configuredToolTimeout) && configuredToolTimeout > 0 ? configuredToolTimeout * 1000 + MCP_CALL_TRANSPORT_GRACE_MS : DEFAULT_MCP_CALL_WATCHDOG_MS;
  const serverToolTimeouts = resolveMCPServerToolTimeouts(loadCompiledConfig(), configuredToolTimeout);
  const durableSession = openDurableSession("codex");
  let lastThreadId = durableSession?.id || "";
  let sessionHasProgress = false;
  /** @type {string[] | null} */
  let resumeArgs = lastThreadId ? buildCodexResumeArgs(resolvedArgs, lastThreadId) : null;
  if (lastThreadId && !resumeArgs) throw new Error("Cannot resume the restored durable Codex session with these arguments");
  const tokenUsagePaths = process.env.GH_AW_CODEX_TOKEN_USAGE_PATH ? [process.env.GH_AW_CODEX_TOKEN_USAGE_PATH] : TOKEN_USAGE_PATHS;
  const resumePrompt = "Continue the interrupted task using the existing session. Preserve previously staged safe outputs; do not emit them again. Complete only unfinished work.";
  log(
    `context-rebuild circuit breaker: enabled=${contextRebuildCircuitBreaker.enabled}` +
      ` maxRebuildFactor=${contextRebuildCircuitBreaker.maxRebuildFactor}` +
      ` minCumulativeInputTokens=${contextRebuildCircuitBreaker.minCumulativeInputTokens}` +
      ` pollIntervalMs=${contextRebuildCircuitBreaker.pollIntervalMs}`
  );
  let attemptGuardEvidence = "";
  let softDeadlineTriggered = false;
  const retryRun = await harness.run({
    getRetryMode: () => (resumeArgs ? `resume ${lastThreadId}` : "fresh run"),
    runAttempt: async (attempt, observeStrategy, { safeOutputsByteOffset }) => {
      attemptGuardEvidence = "";
      softDeadlineTriggered = false;
      if (durableSession?.id && !resumeArgs && attempt > 0) throw new Error("Durable Codex continuation cannot restart a recorded session as a fresh conversation");
      const strategy = selectedHarnessStrategy(resumeArgs || resolvedArgs, "codex");
      observeStrategy(strategy);
      const terminalErrors = [];
      /** @type {number | null} */
      let retryAfterMs = null;
      let nativeStderrRateLimitError = false;
      const recordTerminalError = line => {
        terminalErrors.push(line);
        if (terminalErrors.length > 8) terminalErrors.shift();
      };
      const mcpWatchdog = createMCPCallWatchdog(item => {
        const server = item.server ?? item.server_name ?? item.serverName;
        return serverToolTimeouts[server] ? serverToolTimeouts[server] * 1000 + MCP_CALL_TRANSPORT_GRACE_MS : fallbackToolTimeoutMs;
      });
      let nextContextCheckAt = Date.now() + contextRebuildCircuitBreaker.pollIntervalMs;

      const result = await runProcess({
        command,
        args: resumeArgs || resolvedArgs,
        attempt,
        log,
        logArgs: resumeArgs ? [...resumeArgs.slice(0, -1), "<resume prompt via stdin>"] : safeArgs,
        env: codexEnv,
        stdin: resumeArgs && attempt > 0 ? resumePrompt : promptInput.stdin,
        maxCollectedOutputBytes: 4 * 1024 * 1024,
        onStdoutLine: line => {
          observeDurableSession(durableSession, "codex", line);
          const event = mcpWatchdog.observe(line);
          if (!event) return;
          if (event.type === "thread.started" && typeof event.thread_id === "string") lastThreadId = event.thread_id;
          if ((!event.thread_id || event.thread_id === lastThreadId) && isCodexSessionProgress(event)) sessionHasProgress = true;
          if (event.type === "turn.failed" || event.type === "error" || (event.type === "item.completed" && event.item?.type === "error")) recordTerminalError(line);
          retryAfterMs = mergeTerminalRetryAfterMs(retryAfterMs, line, "codex");
        },
        onStdoutLinePrefix: prefix => {
          const event = mcpWatchdog.observePrefix(prefix);
          if (event?.type === "turn.failed" || event?.type === "error" || (event?.type === "item.completed" && event.item?.type === "error")) recordTerminalError(prefix);
        },
        onStderrLine: line => {
          if (isRateLimitError(line)) nativeStderrRateLimitError = true;
        },
        runtimeGuard: {
          pollIntervalMs: Math.min(contextRebuildCircuitBreaker.pollIntervalMs, 1000),
          termGraceMs: contextRebuildCircuitBreaker.termGraceMs,
          onTriggered: decision => {
            if (decision.event) process.stdout.write(`${JSON.stringify(decision.event)}\n`);
          },
          shouldTerminate: async () => {
            if (softTimeoutGuard && Date.now() >= softTimeoutGuard.softDeadlineMs) {
              softDeadlineTriggered = true;
              return { terminate: true, reason: "Codex reached the soft execution deadline; stopping to preserve structured output before the step timeout." };
            }
            const expiredMCPCallTimeoutMs = mcpWatchdog.expiredTimeoutMs();
            if (expiredMCPCallTimeoutMs !== null) {
              return {
                terminate: true,
                reason: `transport_wedge: MCP tool call timed out after ${Math.round(expiredMCPCallTimeoutMs / 1000)}s`,
                event: { type: "agent.execution", data: { categories: ["transport_wedge"], errorCodes: [], errorTypes: [] } },
              };
            }
            if (!contextRebuildCircuitBreaker.enabled) return false;
            if (Date.now() < nextContextCheckAt) return false;
            nextContextCheckAt = Date.now() + contextRebuildCircuitBreaker.pollIntervalMs;
            return evaluateContextRebuildCircuitBreakerForAttempt(
              await readWorkingSetFromTokenUsage(tokenUsagePaths),
              {
                maxRebuildFactor: contextRebuildCircuitBreaker.maxRebuildFactor,
                minCumulativeInputTokens: contextRebuildCircuitBreaker.minCumulativeInputTokens,
              },
              { safeOutputsPath, safeOutputsByteOffset, logger: log }
            );
          },
        },
        postResultWatchdog: harness.postResultWatchdog(safeOutputsByteOffset, CODEX_TERMINAL_SAFE_OUTPUT_OPTIONS),
      });
      const missingErrors = terminalErrors.filter(line => !result.output.includes(line));
      if (missingErrors.length) result.output = `${missingErrors.join("\n")}\n${result.output}`;
      attemptGuardEvidence = [...terminalErrors, result.stderr || ""].filter(Boolean).join("\n");
      return {
        ...result,
        strategy,
        nativeTerminalRateLimitError: nativeStderrRateLimitError || isRateLimitError(terminalErrors.join("\n")),
        retryAfterMs,
      };
    },
    handleFailure: async ({ attempt, result }) => {
      /** @param {string} evidence */
      const classifyCodexPlatformClasses = evidence => ({
        content_filter: isGitHubProviderCybersecurityPolicyRejection(evidence, process.env.GH_AW_LLM_PROVIDER, "codex"),
        rate_limit_error: isRateLimitError(evidence),
        token_per_minute_rate_limit: isTokenPerMinuteRateLimitError(evidence),
        authentication_failed: isAuthenticationFailedError(evidence),
        transient_error: isHTMLResponseError(evidence),
        missing_api_key: isMissingApiKeyError(evidence),
        server_error: isServerError(evidence),
        invalid_model: isInvalidModelError(evidence),
        unsupported_model_tools: isUnsupportedModelToolsError(evidence),
      });
      if (result.runtimeGuardFired) {
        // Use attributed error events and stderr only so tool output (e.g. command_execution
        // printing a 503) cannot turn a confirmed soft-deadline timeout into a platform outage.
        const guardClasses = classifyCodexPlatformClasses(attemptGuardEvidence);
        if (softDeadlineTriggered || Object.values(guardClasses).some(Boolean)) {
          recordFailureClasses(result, { runtime_guard: true, agent_time_limit_exceeded: softDeadlineTriggered, ...guardClasses });
        }
        const details = result.runtimeGuardReason || "Codex runtime guard terminated the run after context rebuild thresholds were exceeded.";
        emitInfrastructureIncomplete(`Codex run stopped by a runtime guard. ${details}`, { logger: log });
        log(`attempt ${attempt + 1}: ${details} — not retrying (circuit breaker)`);
        return { action: "stop" };
      }

      // When the post-result watchdog fired (SIGTERM sent to a hanging Codex process) and the
      // safe-outputs file contains a terminal result written during this attempt, treat the run
      // as a success.  The agent completed its work and wrote its output — the hang on exit is
      // a cosmetic failure, not a task failure.  Check this before logging "attempt failed" so
      // the log stream does not contradict itself for what is ultimately a successful run.
      if (result.watchdogFired === true && harness.attemptWroteTerminalSafeOutput(result, CODEX_TERMINAL_SAFE_OUTPUT_OPTIONS)) {
        log(`attempt ${attempt + 1}: post-result watchdog fired after terminal safe-output was emitted — treating as success (late-activity exit suppressed)`);
        return { action: "stop", exitCode: 0 };
      }

      const platformClasses = classifyCodexPlatformClasses(result.output);
      const {
        content_filter: isCybersecurityPolicyRejection,
        rate_limit_error: isRateLimit,
        token_per_minute_rate_limit: isTokenPerMinuteRateLimit,
        authentication_failed: isAuthenticationFailed,
        transient_error: isTransientHTMLResponse,
        missing_api_key: isMissingApiKey,
        server_error: isServer,
        invalid_model: isInvalidModel,
        unsupported_model_tools: isUnsupportedModelTools,
      } = platformClasses;
      const invalidRequestErrorCode = extractInvalidRequestErrorCode(result.output);
      const isInvalidRequest = invalidRequestErrorCode !== null;
      const permissionDeniedCount = countPermissionDeniedIssues(result.output);
      const hasNumerousPermissionDenied = hasNumerousPermissionDeniedIssues(result.output);
      recordFailureClasses(result, {
        ...platformClasses,
        invalid_request: isInvalidRequest,
        permission_denied: hasNumerousPermissionDenied,
      });
      log(
        formatAttemptFailure(attempt, {
          exitCode: result.exitCode,
          watchdogFired: result.watchdogFired,
          runtimeGuardFired: result.runtimeGuardFired,
          isRateLimitError: isRateLimit,
          isCybersecurityPolicyRejection,
          isTokenPerMinuteRateLimitError: isTokenPerMinuteRateLimit,
          isAuthenticationFailedError: isAuthenticationFailed,
          isMissingApiKeyError: isMissingApiKey,
          isServerError: isServer,
          isInvalidModelError: isInvalidModel,
          isUnsupportedModelToolsError: isUnsupportedModelTools,
          isInvalidRequestError: isInvalidRequest,
          permissionDeniedCount,
          hasNumerousPermissionDenied,
          hasOutput: result.hasOutput,
          retriesRemaining: MAX_RETRIES - attempt,
        })
      );

      if (isCybersecurityPolicyRejection) {
        log(`attempt ${attempt + 1}: GitHub provider blocked the request for cybersecurity policy — not retrying; task completion could not be confirmed`);
        return { action: "stop" };
      }

      if (shouldStopForNoopSafeOutputs({ attempt, safeOutputsPath, hasNoopInSafeOutputs, log })) {
        return { action: "stop", exitCode: 0 };
      }

      // Codex can omit the proxy error body and expose only a generic terminal 429.
      const guardDecision = await resolveNonRetryableGuardDecision({
        attempt,
        result,
        log,
        safeOutputsPath,
        isAuthenticationFailed,
        vetoAICreditsSuccess: isMissingApiKey,
        stopOnGoalAlreadyActive: true,
        requireTerminalSafeOutputForInvocationCap: true,
        invocationCapIncompleteReason: "AWF shared per-run invocation budget exhausted, including sub-agents, before a completed task output was staged. Partial findings are preserved. Retrying cannot restore this budget.",
      });
      if (guardDecision) return guardDecision;

      if (attempt === 0 && isAuthenticationFailed && !sessionHasProgress) {
        log(`attempt ${attempt + 1}: authentication failed — not retrying (first-attempt auth failure is non-retryable)`);
        return { action: "stop" };
      }

      if (isMissingApiKey) {
        log(`attempt ${attempt + 1}: missing API key — not retrying (configure CODEX_API_KEY or OPENAI_API_KEY)`);
        return { action: "stop" };
      }

      if (result.exitCode === 2 && /^error:/m.test(result.output) && /\bUsage:\s*codex\b/i.test(result.output)) {
        log(`attempt ${attempt + 1}: Codex rejected command-line arguments — not retrying (startup configuration error)`);
        return { action: "stop" };
      }

      if (isInvalidModel) {
        log(`attempt ${attempt + 1}: invalid/unsupported model configuration — not retrying (specify a valid engine model name in workflow frontmatter)`);
        return { action: "stop" };
      }

      if (isUnsupportedModelTools) {
        log(
          `attempt ${attempt + 1}: configured model does not support Codex's required tool-calling schema` +
            ` ("tools" param rejected with code "unknown_parameter") — not retrying` +
            ` (pick a model documented as compatible with Codex CLI, or remove the \`model:\` override in workflow frontmatter to use the engine default)`
        );
        return { action: "stop" };
      }

      if (isInvalidRequest) {
        emitInfrastructureIncomplete(`Codex request-body rejection (${invalidRequestErrorCode}): the provider rejected the request payload; not retrying because replaying the same request or session would fail identically.`, {
          logger: log,
        });
        log(`attempt ${attempt + 1}: ${invalidRequestErrorCode} (HTTP 400) — not retrying (the provider rejected the request payload; replaying the same request or session would fail the same way)`);
        return { action: "stop" };
      }

      if (hasNumerousPermissionDenied) {
        return stopForPermissionDenied({ attempt, output: result.output, safeOutputsPath, log, deniedCommands: extractDeniedCommands(result.output) });
      }

      if (isTokenPerMinuteRateLimit) {
        log(`attempt ${attempt + 1}: token-per-minute rate limit detected — not retrying (fresh runs can further drain token budget)`);
        return { action: "stop" };
      }

      if (isRateLimit && isReconnectExhaustedError(result.output)) {
        log(`attempt ${attempt + 1}: rate-limit with exhausted reconnects — not retrying (fresh run would hit the same rate limit)`);
        return { action: "stop" };
      }

      const isTransient = isRateLimit || isServer || isTransientHTMLResponse;
      // An interrupted run may already have staged irreversible work. Neither a fresh
      // prompt nor a model continuation can guarantee that those outputs are not repeated.
      if (safeOutputsPath && hasExpectedSafeOutputs(safeOutputsPath, { logger: log })) {
        emitInfrastructureIncomplete("Codex failed after staging task output. Preserving existing outputs and stopping to avoid replaying completed work.", { logger: log });
        log(`attempt ${attempt + 1}: task output already staged — preserving output and not retrying`);
        return { action: "stop" };
      }
      if (attempt < MAX_RETRIES && (result.hasOutput || isTransient)) {
        resumeArgs = lastThreadId ? buildCodexResumeArgs(resolvedArgs, lastThreadId) : null;
        const reason = isRateLimit ? "rate_limit_exceeded (transient)" : isServer ? "server_error (transient)" : isTransientHTMLResponse ? "HTML API response (transient)" : "partial execution";
        log(`attempt ${attempt + 1}: ${reason} — will retry as ${resumeArgs ? `resume ${lastThreadId}` : "fresh run"} (attempt ${attempt + 2}/${MAX_RETRIES + 1})`);
        return { action: "retry" };
      }

      return stopAfterUnrecoverableFailure({ attempt, maxRetries: MAX_RETRIES, exitCode: result.exitCode, log });
    },
  });
  lastExitCode = retryRun.exitCode;

  // Fetch AWF API proxy reflection data and persist to disk for post-run step summary.
  // Skip when AWF_REFLECT_ENABLED is not "1" (e.g. no api-proxy running in sandbox or test mode).
  if (!retryRun.lastResult?.cancelled && process.env.AWF_REFLECT_ENABLED === "1") {
    await fetchAWFReflect({ logger: log });
  }

  // Let queued parent stdout/stderr writes drain instead of truncating large transcripts.
  process.exitCode = harness.finish(lastExitCode);
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = {
    resolveCodexPromptFileArgs,
    resolveCodexPromptInput,
    buildCodexResumeArgs,
    injectJsonFlag,
    isRateLimitError,
    isTokenPerMinuteRateLimitError,
    isAuthenticationFailedError,
    isCodexSessionProgress,
    isMissingApiKeyError,
    isServerError,
    isInvalidModelError,
    isUnsupportedModelToolsError,
    isInvalidRequestError,
    extractInvalidRequestErrorCode,
    isReconnectExhaustedError,
    countPermissionDeniedIssues,
    hasNumerousPermissionDeniedIssues,
    extractDeniedCommands,
    buildMissingToolPermissionIssuePayload,
    emitMissingToolPermissionIssue,
    buildCodexChildEnv,
    extractCodexRuntimeOverrides,
    replaceCodexModelArgInPlace,
    resolveCodexNonRoutedModelSelection,
    resolveCodexConfiguredModel,
    resolveSafeCodexConfigPath,
    hasCodexOIDCProxy,
    extractPortFromURL,
    extractOpenAIProxyBaseURLFromToml,
    getConfiguredProviderPortFromReflect,
    validateCodexOpenAIBaseURLFromReflect,
    configureCodexProviderFromReflect,
    resolveContextRebuildCircuitBreakerConfig,
    readWorkingSetFromTokenUsage,
    evaluateContextRebuildCircuitBreaker,
    evaluateContextRebuildCircuitBreakerForAttempt,
    TOKEN_USAGE_PATHS,
    DEFAULT_CONTEXT_REBUILD_FACTOR_LIMIT,
    DEFAULT_CONTEXT_REBUILD_MIN_CUMULATIVE_INPUT_TOKENS,
    DEFAULT_CONTEXT_REBUILD_POLL_INTERVAL_MS,
    DEFAULT_CONTEXT_REBUILD_TERM_GRACE_MS,
    hasNoopInSafeOutputs,
    hasExpectedSafeOutputs,
    resolveRetryConfig,
    applyModelFallback,
    injectModelFlagAfterExec,
    removeCodexRoutingOverrides,
    applyCodexRoutingEffort,
    resolveCodexModelRouting,
    getCodexRoutingFailureCode,
    getCodexModelEnvVar,
    resolvePostResultWatchdogIdleTimeoutMs,
    createMCPCallWatchdog,
    resolveMCPServerToolTimeouts,
    POST_RESULT_WATCHDOG_IDLE_TIMEOUT_MS,
    DEFAULT_POST_RESULT_WATCHDOG_IDLE_TIMEOUT_MS,
    MIN_POST_RESULT_WATCHDOG_TIMEOUT_MS,
    MAX_POST_RESULT_WATCHDOG_TIMEOUT_MS,
  };
}

if (require.main === module) {
  main().catch(err => {
    log(`unexpected error: ${getErrorMessage(err)}`);
    process.exit(1);
  });
}
