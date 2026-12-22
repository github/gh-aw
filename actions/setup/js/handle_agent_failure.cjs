// @ts-check
/// <reference types="@actions/github-script" />

const { createHash } = require("node:crypto");
const { getIssueLabel, getIssueLabelQuery } = require("./issue_label.cjs");
const { createReportIssue, renderIssueParameters } = require("./issue_report.cjs");
const { createAuthenticatedLoginResolver } = require("./handler_auth.cjs");

const { iterateJsonl, readJsonlFileEvents, iterateLines } = require("./jsonl_helpers.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { normalizeSafeOutputName } = require("./safe_output_names.cjs");
const { sanitizeContent } = require("./sanitize_content.cjs");
const { getFencedCodeRanges } = require("./sanitize_content_core.cjs");
const { redactAndBoundDiagnostics } = require("./diagnostic_sanitization.cjs");
const { redactStepSummaryContent } = require("./redact_secrets.cjs");
const { getDetectionCautionBlocks, getFooterAgentFailureCommentBlocks } = require("./messages_footer.cjs");
const { getPromptPath } = require("./messages_core.cjs");
const { buildFailureReport, failureNodes: nodes } = require("./failure_report.cjs");
/** @typedef {import("./report_ast.cjs").ReportBlock} ReportBlock */
/** @typedef {import("./report_ast.cjs").ReportInline} ReportInline */
const { normalizeReportTitle, renderReport } = require("./report_ast.cjs");
const { renderSizedReport } = require("./report_size.cjs");
const { buildFailureReportFooter } = require("./report_footer.cjs");
const { parseReportMarkdown } = require("./report_markdown.cjs");
const { getCurrentBranch } = require("./get_current_branch.cjs");
const { createExpirationLine, extractExpirationDate } = require("./ephemerals.cjs");
const { MAX_SUB_ISSUES, getSubIssueCount } = require("./sub_issue_helpers.cjs");
const { generateMissingInfoReportSections } = require("./missing_messages_helper.cjs");
const { generateHistoryUrl } = require("./generate_history_link.cjs");
const { AWF_INFRA_LINE_RE } = require("./log_parser_shared.cjs");
const { applyAddMaskRedaction, collectAddMaskedValues, isAddMaskCommandLine } = require("./add_mask_redaction.cjs");
const {
  resolveFirewallAuditLogPath,
  resolveAICreditsFailureState,
  parseMaxAICreditsFromAuditLog,
  parseAICreditsErrorInfoFromAuditLog,
  parseUnknownModelAICreditsFromAuditLog,
  parseMaxCacheMissesExceededFromEventLog,
} = require("./ai_credits_context.cjs");
const { MAX_CACHE_MISSES_EXCEEDED_PATTERN, SHELL_EXPANSION_GUARD_REJECTED_PATTERN } = require("./detect_agent_errors.cjs");
const { formatAICCredits } = require("./daily_aic_workflow_helpers.cjs");
const { formatAIC } = require("./model_costs.cjs");
const { parseBoolTemplatable } = require("./templatable.cjs");
const { parseTokenUsageJsonl, generateTokenUsageSummary } = require("./parse_mcp_gateway_log.cjs");
const { readDedupedTokenUsage, getTokenUsagePaths } = require("./parse_token_usage.cjs");
const { extractShellCommandDetailsFromToolData } = require("./tool_call_details.cjs");
const { resolveFailureIssueRepo } = require("./repo_helpers.cjs");
const { GITHUB_API_VERSION, STEP_NAME_START_MCP_GATEWAY, TMP_GH_AW_PATH } = require("./constants.cjs");
const { buildEmptyOutputOutcome, buildCompletionEvidence, EMPTY_OUTPUT_CAUSES, EMPTY_OUTPUT_FAILURE_CAUSES } = require("./empty_output_outcome.cjs");
const { isAgentExecutionEvent } = require("./agent_execution.cjs");
const { FIREWALL_AUTH_PROVIDER_HOSTS } = require("./provider_auth.cjs");
const { collectUnifiedSession, isModelEndpointMismatchData } = require("./unified_session.cjs");
const { validateSessionFileHeader } = require("./unified_session_render.cjs");
const { createEventLookups, isRecord } = require("./grader_session.cjs");
const { isTaskCompleteRegistrationIssue, hasAgentTerminalReasonCompleted, shouldIgnoreTaskCompleteRegistrationReports } = require("./load_agent_output.cjs");
const { ROUTING_JUDGE_IDS } = require("./evals_constants.cjs");
const { hasConfirmedThreat, routingJudgeAnswers, routingObservation } = require("./routing_evidence.cjs");
const { routingFailureStreak } = require("./routing_judge_observations.cjs");
const fs = require("fs");
const https = require("https");
const path = require("path");

const DEFAULT_ACTION_FAILURE_ISSUE_EXPIRES_HOURS = 24 * 7;
const ALLOWED_AGENT_CONCLUSIONS = new Set(["success", "failure", "cancelled", "skipped", "neutral", "timed_out", "action_required", "stale"]);
const EXECUTE_AGENT_STEP_NAME_RE = /^Execute .+ CLI$/;

function isExecuteAgentStep(step) {
  return typeof step.name === "string" && EXECUTE_AGENT_STEP_NAME_RE.test(step.name);
}

function isGatewayStartupStep(step) {
  return step.name === STEP_NAME_START_MCP_GATEWAY;
}

function isCheckoutStep(step) {
  return typeof step.name === "string" && step.name.startsWith("Checkout ");
}

function isSetupFailureStep(step) {
  return isGatewayStartupStep(step) || isCheckoutStep(step);
}

function isFailedStep(step) {
  return ["failure", "timed_out"].includes(step.conclusion);
}
/** Claude Code error emitted when a `--continue` resume finds no deferred tool marker. */
const NO_DEFERRED_MARKER_LINE_RE = /No deferred tool marker found/i;
/** Claude harness line reporting that the no-deferred-marker error was recovered by a fresh retry. */
const CLAUDE_HARNESS_NO_DEFERRED_MARKER_RECOVERY_RE = /^\[claude-harness\].*no deferred tool marker on --continue.*retrying as fresh run.*--continue disabled permanently/i;
/**
 * Terminal failure reported by an engine harness wrapper, e.g.
 * `[copilot-harness] unexpected error: copilot-sdk headless server did not become ready ...`.
 * These lines carry the actionable root cause even though the harness prefix marks them as
 * infrastructure output, so they are extracted as engine error details.
 */
const HARNESS_UNEXPECTED_ERROR_RE = /^\[(?:copilot|claude|codex)-harness\]\s*unexpected error:\s*(.+)$/;
const FAILURE_ISSUE_DEDUP_WINDOW_HOURS = 24;
const FAILURE_ISSUE_CATEGORY_DAILY_CAP = 50;
const FAILURE_ISSUE_WINDOW_MS = FAILURE_ISSUE_DEDUP_WINDOW_HOURS * 60 * 60 * 1000;
const DEFAULT_OTEL_JSONL_PATH = "/tmp/gh-aw/otel.jsonl";
/** Path to the failure categories file written by handle_agent_failure and read by the OTLP conclusion span. */
const FAILURE_CATEGORIES_PATH = "/tmp/gh-aw/failure_categories.json";
const COPILOT_SESSION_STATE_DIR = path.join(TMP_GH_AW_PATH, "sandbox", "agent", "logs", "copilot-session-state");
const RECENT_TOOL_CALLS_WITH_COMMAND_PREVIEW = new Set(["bash", "shell"]);
const ELLIPSIS = "...";
const ELLIPSIS_LENGTH = ELLIPSIS.length;
// Engine-side 429/rate-limit signatures:
// - HTTP 429 accompanied by "too many requests"/"rate limit" phrasing
// - provider error codes like rate_limit_error / rate_limit_exceeded
// - Copilot/CAPI "CAPIError: 429" and utility-model quota text
// - retry wrapper text that includes the canonical "Failed to get response..." phrase
const ENGINE_RATE_LIMIT_429_RE =
  /(?:\b429\b[\s\S]{0,120}(?:too many requests|rate[\s-]*limit)|\brate_limit_(?:error|exceeded)\b|capierror:\s*429|failed to get response from the ai model[\s\S]{0,120}\b429\b|exceeded your rate limit for utility models)/i;
const ENGINE_MAX_RUNS_EXCEEDED_RE = /(?:\bmax_runs_exceeded\b|\bmaximum\s+llm\s+invocations\s+exceeded\b)/i;
const COPILOT_ORG_BILLING_MODE_RE = /API proxy enabled:[^\n]*Copilot=true \(github-token\)/i;
// Host allowlist kept aligned with isLikelyAWFAPIProxyURL in copilot_harness.cjs:
// awf_reflect rewrites api-proxy to host-bridge addresses for host execution.
const AWF_API_PROXY_HOST_RE_SOURCE = "(?:api-proxy|host\\.docker\\.internal|localhost|127(?:\\.\\d{1,3}){3}|10(?:\\.\\d{1,3}){3}|192\\.168(?:\\.\\d{1,3}){2}|172\\.(?:1[6-9]|2\\d|3[01])(?:\\.\\d{1,3}){2})";
const COPILOT_ORG_BILLING_ERROR_RE = new RegExp(
  `(?:awf-reflect: models fetch returned 403\\b|Copilot requests authentication failed through the gh-aw API proxy \\(HTTP 403\\b|Authentication failed with provider at (?:https?:\\/\\/)?${AWF_API_PROXY_HOST_RE_SOURCE}(?::\\d+)?[^\\n]*\\(HTTP 403\\))`,
  "i"
);
const ALLOWED_FILES_ERROR_RE = /^(?<summary>.*outside the allowed-files list) \((?<files>.+?)\)\. (?<remediation>Add the files to the allowed-files configuration field or remove them from the (?:patch|bundle)\.)$/;
/**
 * Copilot CLI error emitted at engine startup when `engine.agent` (the `--agent` flag) does
 * not match any agent the CLI discovered, for example when a `plugins:` entry is pinned to a
 * source-only ref that never materializes loadable agent files. Captures the requested agent
 * identifier and the (possibly empty) comma-separated list of agents Copilot reports as
 * available, e.g. `No such agent: foo:bar, available: `.
 */
const COPILOT_AGENT_NOT_FOUND_RE = /No such agent:\s*([^\n,]+),\s*available:\s*([^\n]*)/i;
const COPILOT_AGENT_NOT_FOUND_AGENT_MAX_LENGTH = 200;
const PLUGIN_DIAGNOSTICS_MAX_LENGTH = 8000;
/**
 * Fallback path for plugin installation diagnostics when GH_AW_AGENT_OUTPUT is unset
 * (mirrors pluginDiagnosticsLogPath = logsFolder + "plugin-diagnostics.log" in
 * pkg/workflow/plugin_installation.go / copilot_engine.go). readPluginDiagnosticsLog()
 * uses this declared path for production runs because GH_AW_AGENT_OUTPUT points to
 * /tmp/gh-aw/agent_output.json in downstream failure jobs, not the Copilot logs directory.
 */
const PLUGIN_DIAGNOSTICS_LOG_PATH = "/tmp/gh-aw/sandbox/agent/logs/plugin-diagnostics.log";

/**
 * Parse action failure issue expiration from environment.
 *
 * A value of "0" is an explicit signal from the compiler that no maintenance
 * workflow will exist to enforce expiration, so expiration must be disabled
 * (no expiration marker is written to failure issues). Missing/invalid values
 * fall back to the 168-hour default for backwards compatibility with older
 * generated lock files that always set a positive value.
 * @returns {number} Expiration in hours (0 means disabled; defaults to 168 when unset/invalid)
 */
function getActionFailureIssueExpiresHours() {
  const raw = process.env.GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS || "";
  if (raw === "") {
    return DEFAULT_ACTION_FAILURE_ISSUE_EXPIRES_HOURS;
  }
  if (raw === "0") {
    return 0;
  }
  if (/^[1-9]\d*$/.test(raw)) {
    return Number(raw);
  }
  return DEFAULT_ACTION_FAILURE_ISSUE_EXPIRES_HOURS;
}

/**
 * Extracts the numeric run ID from a GitHub Actions run URL.
 * @param {string} runUrl  e.g. "https://github.com/owner/repo/actions/runs/12345678"
 * @returns {string} run ID, or empty string if not found
 */
function extractRunId(runUrl) {
  if (!runUrl) return "";
  const m = runUrl.match(/\/actions\/runs\/(\d+)/);
  return m ? m[1] : "";
}

/**
 * Build a GitHub markdown warning alert line.
 * @param {string} title
 * @param {string} message
 * @returns {ReportBlock[]}
 */
function buildWarningAlertLine(title, message) {
  return nodes.warning(title, message);
}

/**
 * Render an allowed-files error using progressive disclosure for the file list.
 * @param {string} type
 * @param {string} error
 * @returns {ReportBlock[]|null}
 */
function renderAllowedFilesError(type, error) {
  const match = error.match(ALLOWED_FILES_ERROR_RE);
  if (!match?.groups) {
    return null;
  }

  const summary = match.groups.summary;
  const files = match.groups.files.split(",").map(file => file.trim());
  const remediation = match.groups.remediation;
  const fileCount = files.length;
  const fileWord = fileCount === 1 ? "file" : "files";

  return [nodes.list([[nodes.paragraph([nodes.code(type), nodes.text(`: ${summary}. ${remediation}`)]), nodes.details(`Show ${fileCount} blocked ${fileWord}`, [nodes.list(files.map(file => [nodes.paragraph([nodes.code(file)])]))])]])];
}

/**
 * Render a prompt template from runtime prompts.
 * @param {string} templateName
 * @param {import("./report_markdown.cjs").ReportContext} [context]
 * @returns {ReportBlock[]}
 */
function renderPromptTemplate(templateName, context = {}) {
  return nodes.prompt(templateName, context);
}

/**
 * Attempt to find a pull request for the current branch
 * @returns {Promise<{number: number, html_url: string, head_sha: string, mergeable: boolean | null, mergeable_state: string, updated_at: string} | null>} PR info or null if not found
 */
async function findPullRequestForCurrentBranch() {
  if (process.env.GH_AW_ISSUE_ONLY === "true") return null;
  try {
    const { owner, repo } = context.repo;
    const currentBranch = getFailureReportBranch();

    core.info(`Searching for pull request from branch: ${currentBranch}`);

    // Search for open PRs with the current branch as head
    const searchQuery = `repo:${owner}/${repo} is:pr is:open head:${currentBranch}`;

    const searchResult = await github.rest.search.issuesAndPullRequests({
      q: searchQuery,
      per_page: 1,
    });

    if (searchResult.data.total_count > 0) {
      const pr = searchResult.data.items[0];
      core.info(`Found pull request #${pr.number}: ${pr.html_url}`);

      // Fetch detailed PR info to get mergeable state and head SHA
      try {
        const detailedPR = await github.rest.pulls.get({
          owner,
          repo,
          pull_number: pr.number,
        });

        core.info(`PR #${pr.number} details - head_sha: ${detailedPR.data.head.sha}, mergeable: ${detailedPR.data.mergeable}, mergeable_state: ${detailedPR.data.mergeable_state}`);

        return {
          number: pr.number,
          html_url: pr.html_url,
          head_sha: detailedPR.data.head.sha,
          mergeable: detailedPR.data.mergeable,
          mergeable_state: detailedPR.data.mergeable_state || "unknown",
          updated_at: detailedPR.data.updated_at,
        };
      } catch (detailsError) {
        core.warning(`Failed to fetch detailed PR info: ${getErrorMessage(detailsError)}`);
        // Fall back to basic info
        return {
          number: pr.number,
          html_url: pr.html_url,
          head_sha: "",
          mergeable: null,
          mergeable_state: "unknown",
          updated_at: "",
        };
      }
    }

    core.info(`No pull request found for branch: ${currentBranch}`);
    return null;
  } catch (error) {
    core.warning(`Failed to find pull request for current branch: ${getErrorMessage(error)}`);
    return null;
  }
}

/**
 * Parse HTML comment metadata into key/value pairs.
 * @param {string} body - Body text to inspect
 * @param {string} markerKey - Marker key that must be present in the comment
 * @returns {Record<string, string>|null} Parsed metadata or null when not found
 */
function parseHTMLCommentMetadata(body, markerKey) {
  if (!body) {
    return null;
  }

  for (const match of body.matchAll(/<!--\s*([\s\S]*?)\s*-->/g)) {
    const content = match[1].trim();
    if (!content.includes(`${markerKey}:`)) {
      continue;
    }

    /** @type {Record<string, string>} */
    const metadata = {};
    const pairMatches = [...content.matchAll(/(?:^|,\s*)([a-zA-Z0-9_-]+):\s*/g)];
    for (let index = 0; index < pairMatches.length; index += 1) {
      const pairMatch = pairMatches[index];
      const nextPairMatch = pairMatches[index + 1];
      const valueStart = (pairMatch.index || 0) + pairMatch[0].length;
      const valueEnd = nextPairMatch ? nextPairMatch.index || content.length : content.length;
      metadata[pairMatch[1]] = content.slice(valueStart, valueEnd).trim();
    }

    if (metadata[markerKey]) {
      return metadata;
    }
  }

  return null;
}

/**
 * Build the stable category set used to match failure issues precisely.
 * @param {Object} options - Active failure signals
 * @returns {string[]} Sorted failure categories
 */
function buildFailureMatchCategories(options) {
  const categories = [];

  if (options.transportWedge) categories.push("transport_wedge");
  if (options.isTimedOut) categories.push("timed_out");
  if (options.hasAssignmentErrors) categories.push("assignment_errors");
  if (options.hasAssignCopilotFailures) categories.push("assign_copilot_failures");
  if (options.hasSkillInstallFailures) categories.push("skill_install_failures");
  if (options.hasCreateDiscussionErrors) categories.push("create_discussion_errors");
  if (options.hasCodePushFailures) categories.push("code_push_failures");
  if (options.hasRepoMemoryValidationErrors) categories.push("repo_memory_validation_errors");
  if (options.hasPushRepoMemoryFailure) categories.push("push_repo_memory_failure");
  if (options.hasMissingSafeOutputs) categories.push("missing_safe_outputs");
  if (options.hasReportIncomplete) categories.push("report_incomplete");
  if (Object.prototype.hasOwnProperty.call(EMPTY_OUTPUT_CAUSES, options.emptyOutputCause)) categories.push(options.emptyOutputCause);
  if (options.hasMissingTool) categories.push("missing_tool");
  if (options.hasToolDenialsExceeded) categories.push("tool_denials_exceeded");
  if (options.hasMissingData) categories.push("missing_data");
  if (options.hasCacheMissMisconfiguration) categories.push("cache_miss_misconfiguration");
  if (options.secretVerificationFailed) categories.push("secret_verification_failed");
  if (options.secretRedactionFailed) categories.push("secret_redaction_failure");
  if (options.inferenceAccessError) categories.push("inference_access_error");
  if (options.copilotOrgBillingError) categories.push("copilot_org_billing_error");
  if (options.copilotAuthenticationFailed) categories.push("authentication_failed");
  if (options.copilotAgentNotFound) categories.push("copilot_agent_not_found");
  if (options.mcpPolicyError) categories.push("mcp_policy_error");
  if (options.modelNotSupportedError) categories.push("model_not_supported_error");
  if (options.modelEndpointMismatch) categories.push("model_endpoint_mismatch");
  if (options.http400ResponseError) categories.push("http_400_response_error");
  if (options.aiCreditsRateLimitError) categories.push("ai_credits_rate_limit_error");
  if (options.hasEngineRateLimit429) categories.push("engine_rate_limit_429");
  if (options.unknownModelAICredits) categories.push("unknown_model_ai_credits");
  if (options.missingModelPricingError) categories.push("missing_model_pricing");
  if (options.shellExpansionGuardRejected) categories.push("shell_expansion_guard_rejected");
  if (options.maxAICreditsExceeded) categories.push("max_ai_credits_exceeded");
  if (options.hasAppTokenMintingFailed) categories.push("app_token_minting_failed");
  if (options.hasLockdownCheckFailed) categories.push("lockdown_check_failed");
  if (options.hasOAuthTokenCheckFailed) categories.push("oauth_token_check_failed");
  if (options.hasStaleLockFileFailed) categories.push("stale_lock_file_failed");
  if (options.hasActivationFailure) categories.push("activation_failed");
  if (options.hasDailyAICExceeded) categories.push("daily_ai_credits_exceeded");
  if (options.hasDailyAICGuardrailError) categories.push("daily_ai_credits_unknown");
  if (options.isAWFFirewallStartupFailed) categories.push("awf_firewall_startup_failed");

  // Keep agent_failure as the fallback class only when no existing
  // specific category already explains the failure cause.
  const hasSpecificFailureCategory = categories.length > 0;
  if ((options.agentConclusion === "failure" || options.hasCheckoutFailure) && !options.isTimedOut && !hasSpecificFailureCategory) {
    categories.push("agent_failure");
  }

  return categories.sort();
}

function hasMCPTransportWedge(sessionContent) {
  if (!sessionContent.includes('"transport_wedge"')) return false;
  for (const event of iterateJsonl(sessionContent)) {
    if (!event || typeof event !== "object" || event.type !== "agent.execution") continue;
    try {
      if (!isAgentExecutionEvent(event)) continue;
    } catch {
      // The shared guard throws on invalid execution data; keep scanning later records.
      continue;
    }
    if (event.data.categories.includes("transport_wedge")) return true;
  }
  return false;
}

function getAgentStdioLogPath(agentOutputFile = process.env.GH_AW_AGENT_OUTPUT) {
  return agentOutputFile ? path.join(path.dirname(agentOutputFile), "agent-stdio.log") : "/tmp/gh-aw/agent-stdio.log";
}

function getAgentSessionPath(agentOutputFile = process.env.GH_AW_AGENT_OUTPUT) {
  return agentOutputFile ? path.join(path.dirname(agentOutputFile), "agent-session.jsonl") : "/tmp/gh-aw/agent-session.jsonl";
}

/** @param {any[]} events @returns {ReportBlock[]} */
function buildGatewayIntegritySummary(events) {
  const countLimit = 1000;
  let count = 0;
  const responses = events.filter(event => event?.type === "mcp.rpc.response" && isRecord(event.data) && isRecord(event.provenance));
  const lookups = createEventLookups(responses);
  for (const event of lookups.eventsOfSource("mcp", "agent", new Set(["mcp-logs/rpc-messages.jsonl"]))) {
    if (event.data.integrityBelowMinimum === true) {
      if (++count === countLimit) break;
    }
  }
  if (!count) return [];

  const quantity = count === countLimit ? `at least ${countLimit}` : String(count);
  return [
    { type: "heading", level: 3, children: [nodes.text("Gateway integrity denials")], agentTainted: false },
    nodes.paragraph([nodes.text(`Recorded ${quantity} gateway ${count === 1 ? "denial" : "denials"} for content below the minimum integrity threshold. This does not establish why the task was incomplete.`)]),
  ];
}

/** Read diagnostic evidence only from the collector's unified session, never raw logs. */
function readUnifiedFailureEvents() {
  const root = process.env.GH_AW_AGENT_OUTPUT ? path.dirname(process.env.GH_AW_AGENT_OUTPUT) : "/tmp/gh-aw";
  const file = process.env.GH_AW_UNIFIED_SESSION || path.join(root, "usage/aw_session.jsonl");
  try {
    /** @type {any[]} */
    let events;
    try {
      events = [];
      for (const event of readJsonlFileEvents(file)) {
        if (event.type === "json") events.push(event.value);
        else if (event.reason !== "blank") throw event.error;
      }
    } catch (error) {
      const missing = error && typeof error === "object" && "code" in error && error.code === "ENOENT";
      if (process.env.GH_AW_UNIFIED_SESSION || !missing) throw error;
      // The conclusion job reports failures before the usage artifact step writes the
      // session file, so collect the downloaded agent artifacts in memory instead.
      const executionIdentity = { runId: process.env.GITHUB_RUN_ID, runAttempt: Number(process.env.GITHUB_RUN_ATTEMPT) };
      events = collectUnifiedSession({ rootDir: root, executionIdentity, warn: () => {}, routingObservation: true, expectedAgentRuntimeInvocationId: process.env.GH_AW_AWF_RUNTIME_INVOCATION_ID }).events;
    }
    validateSessionFileHeader(events);
    return events;
  } catch {
    core.debug("Unified session unavailable for failure classification");
    return [];
  }
}

function readModelEndpointMismatch(events = readUnifiedFailureEvents()) {
  const matches = events.filter(
    event =>
      event.type === "model_endpoint.mismatch" &&
      event.provenance?.component === "model_endpoint" &&
      event.provenance?.path === "agent/model-endpoint-mismatch.json" &&
      event.provenance?.phase === event.data?.phase &&
      isModelEndpointMismatchData(event.data)
  );
  return matches.at(-1)?.data;
}

function readCopilotAuthenticationFailure(events = readUnifiedFailureEvents()) {
  const execution = events.find(event => event.type === "agent.execution" && event.provenance?.component === "execution" && event.provenance?.phase === "agent");
  try {
    if (!execution || !isAgentExecutionEvent(execution) || !execution.data.categories.includes("copilot_authentication_failed")) return undefined;
    return { modelCatalog: execution.data.categories.includes("copilot_models_authentication_failed") };
  } catch {
    return undefined;
  }
}

function getFailureReportBranch() {
  const payload = context.payload || {};
  const candidates = [
    payload.workflow_run?.head_branch,
    payload.pull_request?.head?.ref,
    payload.workflow_run?.pull_requests?.[0]?.head?.ref,
    process.env.GITHUB_HEAD_REF,
    process.env.GITHUB_REF_NAME,
    typeof payload.ref === "string" ? payload.ref.replace(/^refs\/heads\//, "") : undefined,
    typeof context.ref === "string" ? context.ref.replace(/^refs\/heads\//, "") : undefined,
  ];
  return candidates.find(branch => typeof branch === "string" && branch.length > 0) || getCurrentBranch();
}

/**
 * @param {{modelCatalog: boolean} | undefined} diagnostic
 * @param {string} runUrl
 * @param {string} [failedStepUrl]
 * @returns {ReportBlock[]}
 */
function buildCopilotAuthenticationErrorContext(diagnostic, runUrl, failedStepUrl) {
  if (!diagnostic) return [];
  return [
    nodes.heading("Copilot authentication failed (HTTP 401)"),
    nodes.paragraph([
      nodes.text(
        diagnostic.modelCatalog
          ? "The Copilot provider rejected the inference credential while retrieving the model catalogue (/models), before agent execution. Missing safe outputs and catalogue/alias resolution errors are consequences of this rejection."
          : "The Copilot provider rejected the inference credential with HTTP 401."
      ),
    ]),
    nodes.paragraph([
      nodes.text("Check the configured Copilot inference credential. The default secret is "),
      nodes.code("COPILOT_GITHUB_TOKEN"),
      nodes.text("; a custom credential override, OIDC, or organization billing configuration may use a different credential source. Confirm the configured source rather than replacing an unrelated token."),
    ]),
    nodes.paragraph([
      nodes.text(
        "The credential may have expired, been revoked, or otherwise become invalid; HTTP 401 does not prove expiry. Replace or reauthorize the rejected credential, verify Copilot access, and rerun after correcting authentication."
      ),
    ]),
    nodes.paragraph([nodes.text("Changing "), nodes.code("model: auto"), nodes.text(", changing the prompt, or retrying unchanged will not fix the observed authentication rejection.")]),
    nodes.paragraph([
      nodes.link("Failed step", failedStepUrl || runUrl),
      nodes.text(". Diagnostic artifacts: "),
      nodes.link("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${runUrl}#artifacts`),
      nodes.text(" (or the firewall audit layout), "),
      nodes.code("agent-stdio.log"),
      nodes.text("; sanitized classification: "),
      nodes.code("usage/aw_session.jsonl"),
      nodes.text(". Inspect these artifacts in the failed run; response bodies, headers, and credential values are intentionally omitted here."),
    ]),
  ];
}

/** @param {import("./types/unified_session").ModelEndpointMismatchData | undefined} mismatch @returns {ReportBlock[]} */
function buildModelEndpointMismatchContext(mismatch, detectionJobResult = process.env.GH_AW_DETECTION_JOB_RESULT) {
  if (!mismatch || !isModelEndpointMismatchData(mismatch)) return [];
  const text = redactAndBoundDiagnostics(
    [
      `Phase: ${mismatch.phase}`,
      `Configured model: ${mismatch.configured_model}`,
      `Resolved model: ${mismatch.resolved_model}`,
      `Wire API: ${mismatch.wire_api} (source: ${mismatch.wire_api_source})`,
      `Supported endpoints: ${mismatch.supported_endpoints.join(", ")}`,
      ...(mismatch.model !== undefined ? [`Model: ${mismatch.model}`] : []),
      ...(mismatch.endpoint !== undefined ? [`Endpoint: ${mismatch.endpoint}`] : []),
      `Cause: ${redactAndBoundDiagnostics(mismatch.detail, { maxLength: 2500 })}`,
      `Fix: ${redactAndBoundDiagnostics(mismatch.fix, { maxLength: 2500 })}`,
      ...(detectionJobResult === "failure" ? ["Threat detection also failed while using this engine configuration; its missing result may be a consequence of the same model/endpoint mismatch."] : []),
    ].join("\n")
  );
  return [{ type: "alert", kind: "WARNING", children: [nodes.paragraph([nodes.strong([nodes.text("Model/Endpoint Mismatch")])]), nodes.codeBlock(text)], agentTainted: false }];
}

const [, ROUTING_ENVIRONMENT_ID] = ROUTING_JUDGE_IDS;
const ROUTING_JUDGE_FAILURE_NOTES = Object.freeze({
  YES: "The routing judge thinks this failure was outside the model's control, so the workflow itself probably needs a fix.",
  NO: "Adaptive routing classified this as a model failure.",
});

/** @param {unknown[]} events @param {string} [agentConclusion] @returns {ReportBlock[]} */
function buildAdaptiveRoutingContext(events, agentConclusion = "") {
  if (agentConclusion !== "failure") return [];
  const outcome = routingObservation(events)?.outcome;
  if (outcome === "skip") return [];
  const answer = outcome === "failure" && hasConfirmedThreat(events) ? "NO" : routingJudgeAnswers(events).get(ROUTING_ENVIRONMENT_ID)?.answer;
  let sentence = answer && Object.hasOwn(ROUTING_JUDGE_FAILURE_NOTES, answer) ? ROUTING_JUDGE_FAILURE_NOTES[answer] : "";
  const execution = events.find(event => isRecord(event) && event.type === "execution.result" && event.provenance?.component === "execution" && event.provenance?.phase === "evals");
  const streak = isRecord(execution) && routingFailureStreak(execution.data?.failureStreak);
  if (streak) {
    const { failures, excused, models } = streak;
    const advice = (excused === failures || models.length >= 2) && answer !== "YES" ? " The workflow itself probably needs a fix." : "";
    const summary = `This workflow failed ${failures} runs in a row on ${models.length} ${models.length === 1 ? "model" : "models"} (${models.join(", ")}). ${excused} ${excused === 1 ? "failure was" : "failures were"} outside the model's control.${advice}`;
    sentence = [sentence, summary].filter(Boolean).join(" ");
  }
  if (!sentence) return [];
  return [{ type: "alert", kind: "NOTE", children: [{ type: "paragraph", children: [{ type: "text", value: sentence, agentTainted: false }], agentTainted: false }], agentTainted: false }];
}

/**
 * Build a precise failure issue title for known failure classes.
 * Falls back to the generic failure title when no specific class matches.
 * @param {Object} options
 * @param {string} options.workflowName
 * @param {boolean} [options.transportWedge]
 * @param {boolean} options.isTimedOut
 * @param {boolean} options.hasMissingSafeOutputs
 * @param {boolean} options.hasReportIncomplete
 * @param {boolean} options.hasMissingTool
 * @param {boolean} options.hasMissingData
 * @param {boolean} options.hasCacheMissMisconfiguration
 * @param {boolean} options.hasToolDenialsExceeded
 * @param {boolean} options.hasAppTokenMintingFailed
 * @param {boolean} options.hasLockdownCheckFailed
 * @param {boolean} options.hasOAuthTokenCheckFailed
 * @param {boolean} options.hasStaleLockFileFailed
 * @param {boolean} [options.hasActivationFailure]
 * @param {boolean} options.hasDailyAICExceeded
 * @param {boolean} options.hasDailyAICGuardrailError
 * @param {boolean} options.aiCreditsRateLimitError
 * @param {boolean} options.hasEngineRateLimit429
 * @param {boolean} options.maxAICreditsExceeded
 * @param {boolean} options.hasAssignmentErrors
 * @param {boolean} options.http400ResponseError
 * @param {boolean} [options.hasModelEndpointMismatch]
 * @param {boolean} [options.modelNotSupportedError]
 * @param {boolean} options.unknownModelAICredits
 * @param {boolean} [options.copilotOrgBillingError]
 * @param {boolean} [options.copilotAuthenticationFailed]
 * @param {string} [options.copilotAgentNotFound] - Requested agent identifier if a "No such agent" failure was detected
 * @param {boolean} [options.missingModelPricingError]
 * @param {string} [options.missingModelPricingModelName]
 * @param {boolean} [options.shellExpansionGuardRejected]
 * @param {string} [options.emptyOutputCause]
 * @param {string} [options.terminalOutputFailureCause]
 * @returns {string}
 */
function buildFailureIssueTitle(options) {
  return normalizeReportTitle(`[aw] ${options.workflowName}: ${buildFailureIssueSummary(options)}`);
}

/** @param {Parameters<typeof buildFailureIssueTitle>[0]} options */
function buildFailureIssueSummary(options) {
  // Fatal runtime outcomes outrank historical request errors and timeout signals.
  if (typeof options.terminalOutputFailureCause === "string" && ["agent_startup_failure", "driver_crash", "secret_redaction_failure"].includes(options.terminalOutputFailureCause)) {
    return EMPTY_OUTPUT_FAILURE_CAUSES[options.terminalOutputFailureCause];
  }
  if (options.copilotAuthenticationFailed) return "Copilot authentication failed (HTTP 401)";
  if (options.hasDailyAICExceeded) return "exceeded daily AI credits budget";
  if (options.hasDailyAICGuardrailError) return "could not verify daily AI credits";
  if (options.maxAICreditsExceeded) return "exceeded max AI credits";
  if (options.aiCreditsRateLimitError) return "hit AI credits rate limit";
  if (options.hasEngineRateLimit429) return "hit engine rate limit (HTTP 429)";
  // Missing model pricing is surfaced by the proxy as HTTP 400, so prefer the
  // specialized title before falling back to the generic transport-level error.
  if (options.missingModelPricingError) {
    const modelSuffix = options.missingModelPricingModelName ? ` (${options.missingModelPricingModelName})` : "";
    return `has no AI credits pricing for model${modelSuffix}`;
  }
  if (options.hasModelEndpointMismatch) return "has model/endpoint mismatch";
  if (options.modelNotSupportedError) return "has an unavailable configured model";
  // Keep HTTP 400 below AI-credits signals: quota/rate-limit indicates an account-level
  // budget state that should take precedence when both classes are detected.
  if (options.http400ResponseError) return "hit HTTP 400 bad request";
  // Unknown model pricing is a configuration error that may also trigger a timeout;
  // report it explicitly so the title is not misleadingly "timed out".
  if (options.unknownModelAICredits) return "has unknown model pricing";
  if (options.hasAppTokenMintingFailed) return "failed to mint GitHub App token";
  if (options.hasLockdownCheckFailed) return "failed lockdown check";
  if (options.hasOAuthTokenCheckFailed) return "has OAuth token misconfiguration";
  if (options.hasStaleLockFileFailed) return "has stale lock file";
  if (options.hasActivationFailure) return "activation failed";
  if (options.shellExpansionGuardRejected) return "hit shell expansion guard rejection";
  if (options.copilotOrgBillingError) return "hit Copilot organization billing error";
  if (options.copilotAgentNotFound) {
    const agentName = Array.from(normalizeReportTitle(options.copilotAgentNotFound)).slice(0, COPILOT_AGENT_NOT_FOUND_AGENT_MAX_LENGTH).join("");
    return `could not find configured Copilot agent "${agentName}"`;
  }
  if (options.transportWedge) return "stalled on an MCP tool call";
  if (options.isTimedOut) return "timed out";
  if (options.hasToolDenialsExceeded) return "exceeded tool denial limit";
  if (options.hasCacheMissMisconfiguration) return "has cache-memory miss misconfiguration";
  const terminalOutputFailureTitle =
    typeof options.terminalOutputFailureCause === "string" && Object.hasOwn(EMPTY_OUTPUT_FAILURE_CAUSES, options.terminalOutputFailureCause) ? EMPTY_OUTPUT_FAILURE_CAUSES[options.terminalOutputFailureCause] : "";
  if (terminalOutputFailureTitle) return options.terminalOutputFailureCause === "unknown" ? "failed (cause unknown)" : terminalOutputFailureTitle;
  const emptyOutputCauseTitle = typeof options.emptyOutputCause === "string" && Object.prototype.hasOwnProperty.call(EMPTY_OUTPUT_CAUSES, options.emptyOutputCause) ? EMPTY_OUTPUT_CAUSES[options.emptyOutputCause] : "";
  if (emptyOutputCauseTitle) return emptyOutputCauseTitle;
  if (options.hasReportIncomplete) return "reported incomplete result";
  if (options.hasMissingSafeOutputs) return "produced no safe outputs";
  if (options.hasMissingTool) return "is missing required tools";
  if (options.hasMissingData) return "is missing required data";
  if (options.hasAssignmentErrors) return "failed to assign agent";
  return "failed";
}

/**
 * Build metadata for precise failure matching in failure issue bodies.
 * @param {Object} options - Marker options
 * @param {string} options.workflowId - Workflow identifier
 * @param {string} options.branch - Triggering branch
 * @param {number|undefined} options.pullRequestNumber - Triggering pull request number
 * @param {string[]} options.failureCategories - Sorted failure categories
 * @param {string} [options.failureCause] - Classified terminal-output failure cause
 * @returns {{key: string, value: string}[]} Failure-match metadata fields
 */
function buildFailureMatchMetadata(options) {
  const { workflowId, branch, pullRequestNumber, failureCategories } = options;
  const parts = [
    { key: "workflow_id", value: workflowId },
    { key: "branch", value: branch || "" },
    { key: "branch_key", value: encodeURIComponent((branch || "").replace(/^refs\/heads\//, "")) },
    { key: "failure_categories", value: failureCategories.join("|") },
    { key: "initial_run", value: getFailureOccurrenceKey() },
  ];

  if (typeof options.failureCause === "string" && Object.hasOwn(EMPTY_OUTPUT_FAILURE_CAUSES, options.failureCause)) {
    parts.push({ key: "failure_cause", value: options.failureCause });
  }
  if (pullRequestNumber) {
    parts.push({ key: "pull_request", value: String(pullRequestNumber) });
  }

  return parts;
}

/**
 * Determine whether an existing issue body matches the current failure precisely.
 * @param {string} body - Existing issue body
 * @param {Object} options - Match criteria
 * @param {string} options.workflowId - Workflow identifier
 * @param {string[]} options.failureCategories - Sorted failure categories
 * @param {string} [options.failureCause] - Classified terminal-output failure cause
 * @param {string} [options.branch] - Triggering branch (case-sensitive)
 * @returns {boolean} True when the open issue body matches
 */
function isReusableFailureIssue(body, options) {
  if (!body) {
    return false;
  }

  const workflowMarker = parseHTMLCommentMetadata(body, "gh-aw-agentic-workflow");
  if (!workflowMarker || workflowMarker.workflow_id !== options.workflowId) {
    return false;
  }

  const failureMarker = parseHTMLCommentMetadata(body, "gh-aw-failure-issue");
  if (!failureMarker) {
    return false;
  }

  if ((failureMarker.workflow_id || "") !== options.workflowId) {
    return false;
  }

  const normalizeBranch = branch => (branch || "").replace(/^refs\/heads\//, "");
  const branch = normalizeBranch(options.branch);
  if (failureMarker.branch_key !== undefined) {
    if (failureMarker.branch_key !== encodeURIComponent(branch)) return false;
  } else {
    // Older reports escaped marker delimiters but did not encode literal "%".
    // Never decode stored values: doing so aliases distinct modern git refs.
    const markerBranch = branch.replace(/</g, "%3C").replace(/>/g, "%3E").replace(/,/g, "%2C");
    if (![branch, markerBranch].includes(normalizeBranch(failureMarker.branch))) return false;
  }

  // Supplemental diagnostics can vary between incomplete runs without changing
  // the completion failure. Preserve other categories so distinct causes stay separate.
  const matchCategories = categories => (categories.includes("report_incomplete") ? categories.filter(category => !["missing_data", "missing_tool"].includes(category)) : [...categories]).sort().join("|");
  if (typeof options.failureCause === "string") {
    if (failureMarker.failure_cause !== options.failureCause) return false;
    // Generic empty-output wrappers vary with the availability of exit/startup
    // evidence. Keep specific auth, model, policy and guardrail signals distinct.
    const wrappers = new Set(["agent_failure", "report_incomplete", "engine_driver_failure", "agent_startup_failure", "missing_terminal_safe_output", "missing_safe_outputs"]);
    const normalizeCategories = categories =>
      matchCategories(categories)
        .split("|")
        .filter(category => !wrappers.has(category) && !(options.failureCause === "engine_outage" && category === "http_500_response_error"))
        .join("|");
    return normalizeCategories((failureMarker.failure_categories || "").split("|")) === normalizeCategories(options.failureCategories);
  }
  if (failureMarker.failure_cause) return false;
  return matchCategories((failureMarker.failure_categories || "").split("|")) === matchCategories(options.failureCategories);
}

/**
 * Determine whether an issue timestamp falls within the active dedup/throttle window.
 * @param {string|undefined} createdAt - Issue created_at timestamp
 * @param {number} windowStartMs - Inclusive lower bound as Unix ms
 * @returns {boolean} True when timestamp is missing or within the window
 */
function isIssueWithinWindow(createdAt, windowStartMs) {
  if (!createdAt) {
    return true;
  }
  const createdMs = Date.parse(createdAt);
  return Number.isFinite(createdMs) && createdMs >= windowStartMs;
}

/**
 * Escape a GitHub search phrase for safe inclusion inside double quotes.
 * GitHub search phrases are wrapped in double quotes, so embedded backslashes and
 * quotes must be escaped, and newlines are normalized to spaces to keep the query
 * on a single line.
 * @param {string} value - Raw phrase value
 * @returns {string} Escaped phrase
 */
function escapeGitHubSearchPhrase(value) {
  return value
    .replace(/\\/g, "\\\\")
    .replace(/"/g, '\\"')
    .replace(/\r?\n|\r/g, " ");
}

/**
 * Find an existing open failure issue that exactly matches the current failure metadata.
 * @param {Object} options - Search options
 * @param {string} options.owner - Repository owner
 * @param {string} options.repo - Repository name
 * @param {string} options.workflowId - Workflow identifier
 * @param {string[]} options.failureCategories - Sorted failure categories
 * @param {string} [options.failureCause] - Classified terminal-output failure cause
 * @param {string} [options.branch] - Triggering branch
 * @returns {Promise<{number: number, html_url: string, body: string} | null>} Matching issue or null
 */
async function findExistingFailureIssue(options) {
  const { owner, repo, workflowId, failureCategories, failureCause, branch } = options;
  const label = getIssueLabel();
  const matchOptions = { workflowId, failureCategories, failureCause, branch };
  const perPage = 100;
  // Listing avoids both search-index lag and search's 1,000-result limit. API or
  // pagination failures propagate: an incomplete read must never authorize creation.
  for (let page = 1; ; page += 1) {
    const result = await github.rest.issues.listForRepo({
      owner,
      repo,
      state: "open",
      ...(label.includes(",") ? {} : { labels: label }),
      sort: "created",
      direction: "asc",
      per_page: perPage,
      page,
    });

    if (!Array.isArray(result.data)) throw new Error("Incomplete open failure issue listing");
    for (const item of result.data) {
      if (item.pull_request || item.state === "closed") continue;
      if (label.includes(",") && !item.labels?.some(value => (typeof value === "string" ? value : value.name) === label)) continue;
      if (typeof item.body === "string" && item.body && !isReusableFailureIssue(item.body, matchOptions)) continue;
      const issueResult = await github.rest.issues.get({ owner, repo, issue_number: item.number });
      if (issueResult.data.state !== "open") continue;
      const body = issueResult.data.body || "";

      if (isReusableFailureIssue(body, matchOptions)) {
        return {
          number: item.number,
          html_url: item.html_url,
          body,
        };
      }
    }

    if (result.data.length < perPage) {
      break;
    }
  }

  return null;
}

/** Run identifiers are occurrence metadata, never part of the cause identity. */
function getFailureOccurrenceKey() {
  const runUrl = process.env.GH_AW_RUN_URL || context.payload?.workflow_run?.html_url || `https://github.com/${context.repo.owner}/${context.repo.repo}/actions/runs/${context.runId}`;
  const attempt = process.env.GITHUB_RUN_ATTEMPT || context.payload?.workflow_run?.run_attempt || 1;
  return createHash("sha256")
    .update(encodeURIComponent(`${runUrl}#attempt=${attempt}`))
    .digest("hex")
    .slice(0, 32);
}

/** @param {string} occurrence */
function normalizeFailureOccurrenceKey(occurrence) {
  if (/^[a-f0-9]{32}$/i.test(occurrence)) return occurrence.toLowerCase();
  return createHash("sha256").update(occurrence).digest("hex").slice(0, 32);
}

/**
 * Refresh only the framework expiration line, preserving the original evidence
 * byte-for-byte. This is a metadata edit, not a reconstruction of the report.
 * @param {string} body
 * @param {number} expiresHours
 */
function refreshFailureIssueExpiration(body, expiresHours) {
  if (!(expiresHours > 0)) return body;
  const expiration = new Date(Date.now() + expiresHours * 60 * 60 * 1000);
  if (!Number.isFinite(expiration.getTime())) return body;
  const fencedRanges = getFencedCodeRanges(body);
  const workflowMarker = body.lastIndexOf("<!-- gh-aw-agentic-workflow:");
  const expirationPattern = /^((?:>[ \t]*)?)-[ \t]*\[x\][ \t]+expires[ \t]*<!--[ \t]*gh-aw-expires:[ \t]*[^>\r\n]+[ \t]*-->[^\r\n]*$/gm;
  const line = [...body.matchAll(expirationPattern)].filter(match => match.index < workflowMarker && !fencedRanges.some(([start, end]) => match.index >= start && match.index < end)).at(-1);
  const current = line && extractExpirationDate(line[0]);
  if (!current || current >= expiration) return body;
  return body.replace(expirationPattern, (source, prefix, offset) => (offset === line.index ? prefix + createExpirationLine(expiration) : source));
}

/**
 * Keep one managed recurrence comment rather than an unbounded comment stream.
 * The original issue report is never replaced with the latest diagnostics.
 * @param {{owner: string, repo: string, issue: {number: number, body: string}, report: import("./report_ast.cjs").Report, expiresHours: number}} options
 */
async function updateFailureIncident(options) {
  const { owner, repo, issue, report, expiresHours } = options;
  const occurrence = getFailureOccurrenceKey();
  const initial = parseHTMLCommentMetadata(issue.body, "gh-aw-failure-issue")?.initial_run;
  const getAuthenticatedLogin = createAuthenticatedLoginResolver(github, core);
  let managed;
  for (let page = 1; ; page++) {
    const result = await github.rest.issues.listComments({ owner, repo, issue_number: issue.number, per_page: 100, page });
    if (!Array.isArray(result.data)) throw new Error("Incomplete failure recurrence comment listing");
    const candidates = result.data.filter(comment => parseHTMLCommentMetadata(comment.body || "", "gh-aw-failure-recurrence"));
    if (candidates.length) {
      const login = await getAuthenticatedLogin();
      managed = candidates.find(comment => comment.user?.login && (login ? comment.user.login === login : comment.user.type === "Bot"));
    }
    if (managed || result.data.length < 100) break;
  }
  const previous = parseHTMLCommentMetadata(managed?.body || "", "gh-aw-failure-recurrence");
  const seen = (previous?.occurrences || "").split("|").filter(Boolean).map(normalizeFailureOccurrenceKey);
  const duplicate = occurrence === (initial ? normalizeFailureOccurrenceKey(initial) : "") || seen.includes(occurrence);
  if (!duplicate) {
    const count = Math.max(1, Number(previous?.count) || 1) + 1;
    // Retain a bounded retry ledger alongside the bounded latest report.
    const occurrences = [...seen, occurrence].slice(-256);
    report.children.unshift(nodes.paragraph([nodes.text(`Occurrences: ${count}. This comment tracks the latest recurrence; the original report is preserved above.`)]));
    report.children.push({
      type: "xml_marker",
      name: "gh-aw-failure-recurrence",
      value: "true",
      fields: [
        { key: "count", value: String(count) },
        { key: "occurrences", value: occurrences.join("|") },
      ],
      agentTainted: false,
    });
    const body = renderSizedReport(report, 65000).body;
    if (managed) await github.rest.issues.updateComment({ owner, repo, comment_id: managed.id, body });
    else await github.rest.issues.createComment({ owner, repo, issue_number: issue.number, body });
  }
  const body = refreshFailureIssueExpiration(issue.body, expiresHours);
  if (body !== issue.body) await github.rest.issues.update({ owner, repo, issue_number: issue.number, body });
}

/**
 * Count recently created failure issues that include the specified failure category.
 * @param {Object} options - Query options
 * @param {string} options.owner - Repository owner
 * @param {string} options.repo - Repository name
 * @param {string} options.category - Failure category name
 * @returns {Promise<number>} Number of matching issues created within the dedup window
 */
async function countRecentFailureIssuesByCategory(options) {
  const { owner, repo, category } = options;
  const windowStartMs = Date.now() - FAILURE_ISSUE_WINDOW_MS;
  const since = new Date(windowStartMs).toISOString().slice(0, 19) + "Z";
  const escapedCategory = escapeGitHubSearchPhrase(category);
  const searchQuery = `repo:${owner}/${repo} is:issue is:open ${getIssueLabelQuery()} created:>=${since} ` + `"gh-aw-failure-issue:" "failure_categories:" "${escapedCategory}" in:body`;
  const perPage = 100;
  let count = 0;

  for (let page = 1; ; page += 1) {
    const searchResult = await github.rest.search.issuesAndPullRequests({
      q: searchQuery,
      per_page: perPage,
      page,
    });

    for (const item of searchResult.data.items) {
      if (!isIssueWithinWindow(item.created_at, windowStartMs)) {
        continue;
      }

      let body = typeof item.body === "string" ? item.body : "";
      if (!body) {
        const issueResult = await github.rest.issues.get({
          owner,
          repo,
          issue_number: item.number,
        });
        body = issueResult.data.body || "";
      }

      const marker = parseHTMLCommentMetadata(body, "gh-aw-failure-issue");
      if (!marker) {
        continue;
      }
      const categories = (marker.failure_categories || "")
        .split("|")
        .map(part => part.trim())
        .filter(Boolean);
      if (categories.includes(category)) {
        count += 1;
      }
    }

    if (searchResult.data.items.length < perPage) {
      break;
    }
  }

  return count;
}

/**
 * Find categories that hit the daily new-issue cap.
 * @param {Object} options - Query options
 * @param {string} options.owner - Repository owner
 * @param {string} options.repo - Repository name
 * @param {string[]} options.failureCategories - Categories for the current failure
 * @returns {Promise<Array<{category: string, count: number}>>}
 */
async function getCappedFailureCategories(options) {
  const { owner, repo, failureCategories } = options;
  const uniqueCategories = [...new Set(failureCategories)];
  /** @type {Array<{category: string, count: number}>} */
  const capped = [];

  for (const category of uniqueCategories) {
    const count = await countRecentFailureIssuesByCategory({ owner, repo, category });
    if (count >= FAILURE_ISSUE_CATEGORY_DAILY_CAP) {
      capped.push({ category, count });
    }
  }

  return capped;
}

/**
 * Search for or create the parent issue for all agentic workflow failures
 * @param {number|null} previousParentNumber - Previous parent issue number if creating due to limit
 * @param {string} [ownerOverride] - Repository owner override (from failure-issue-repo config)
 * @param {string} [repoOverride] - Repository name override (from failure-issue-repo config)
 * @param {number} [expiresHours] - Expiration in hours for created parent issue
 * @returns {Promise<{number: number, node_id: string}>} Parent issue number and node ID
 */
async function ensureParentIssue(previousParentNumber = null, ownerOverride, repoOverride, expiresHours = DEFAULT_ACTION_FAILURE_ISSUE_EXPIRES_HOURS) {
  const { owner: contextOwner, repo: contextRepo } = context.repo;
  const owner = ownerOverride || contextOwner;
  const repo = repoOverride || contextRepo;
  const parentTitle = "[aw] Failed runs";
  const parentLabel = getIssueLabel();

  core.info(`Searching for parent issue: "${parentTitle}"`);

  // Search for existing parent issue
  const searchQuery = `repo:${owner}/${repo} is:issue is:open ${getIssueLabelQuery()} in:title "${parentTitle}"`;

  try {
    const searchResult = await github.rest.search.issuesAndPullRequests({
      q: searchQuery,
      per_page: 1,
    });

    if (searchResult.data.total_count > 0) {
      const existingIssue = searchResult.data.items[0];
      core.info(`Found existing parent issue #${existingIssue.number}: ${existingIssue.html_url}`);

      // Enforce the parent issue's own expiration marker: an expired parent
      // must not keep receiving new sub-issues, mirroring isReusableFailureIssue's
      // handling of individual per-run failure issues.
      let existingBody;
      if (typeof existingIssue.body === "string") {
        existingBody = existingIssue.body;
      } else {
        // The search API response may omit or truncate the body field; fetch the
        // full issue to reliably read the expiration marker.
        try {
          const issueResult = await github.rest.issues.get({
            owner,
            repo,
            issue_number: existingIssue.number,
          });
          existingBody = issueResult.data.body || "";
        } catch (error) {
          core.warning(`Could not fetch parent issue #${existingIssue.number} body: ${getErrorMessage(error)}. Continuing without expiration marker check.`);
          existingBody = "";
        }
      }
      const parentExpirationDate = extractExpirationDate(existingBody);

      if (parentExpirationDate && parentExpirationDate.getTime() <= Date.now()) {
        core.info(`Parent issue #${existingIssue.number} has expired (expired ${parentExpirationDate.toISOString()})`);
        core.info(`Creating a new parent issue (previous parent #${existingIssue.number} has expired)`);

        // Fall through to create a new parent issue, passing the previous parent number
        previousParentNumber = existingIssue.number;
      } else {
        // Check the sub-issue count
        const subIssueCount = await getSubIssueCount(owner, repo, existingIssue.number);

        if (subIssueCount !== null && subIssueCount >= MAX_SUB_ISSUES) {
          core.warning(`Parent issue #${existingIssue.number} has ${subIssueCount} sub-issues (max: ${MAX_SUB_ISSUES})`);
          core.info(`Creating a new parent issue (previous parent #${existingIssue.number} is full)`);

          // Fall through to create a new parent issue, passing the previous parent number
          previousParentNumber = existingIssue.number;
        } else {
          // Parent issue is within limits, return it
          if (subIssueCount !== null) {
            core.info(`Parent issue has ${subIssueCount} sub-issues (within limit of ${MAX_SUB_ISSUES})`);
          }
          return {
            number: existingIssue.number,
            node_id: existingIssue.node_id,
          };
        }
      }
    }
  } catch (error) {
    core.warning(`Error searching for parent issue: ${getErrorMessage(error)}`);
  }

  // Create parent issue if it doesn't exist or if previous one is full
  const creationReason = previousParentNumber ? `creating new parent (previous #${previousParentNumber} reached limit)` : "creating first parent";
  core.info(`No suitable parent issue found, ${creationReason}`);

  /** @type {import("./report_ast.cjs").ReportBlock[]} */
  const parentNodes = [
    {
      type: "paragraph",
      children: [{ type: "text", value: "This issue tracks all failures from agentic workflows in this repository. Each failed workflow run creates a sub-issue linked here for organization and easy filtering.", agentTainted: false }],
      agentTainted: false,
    },
  ];

  // Add reference to previous parent if this is a continuation
  if (previousParentNumber) {
    parentNodes.push({
      type: "quote",
      agentTainted: false,
      children: [
        {
          type: "paragraph",
          children: [
            { type: "strong", children: [{ type: "text", value: "Note:", agentTainted: false }], agentTainted: false },
            { type: "text", value: " This is a continuation parent issue. The previous parent issue ", agentTainted: false },
            { type: "issue_reference", number: String(previousParentNumber), agentTainted: false },
            { type: "text", value: ` reached the maximum of ${MAX_SUB_ISSUES} sub-issues.`, agentTainted: false },
          ],
          agentTainted: false,
        },
      ],
    });
  }

  const parentTemplate = `

### Purpose

This parent issue helps you:
- View all workflow failures in one place by checking the sub-issues below
- Filter out failure issues from your main issue list using \`no:parent-issue\`
- Track the health of your agentic workflows over time

### Sub-Issues

All individual workflow failure issues are linked as sub-issues below. Click on any sub-issue to see details about a specific failure.

### Troubleshooting Failed Workflows

#### Using agentic-workflows Agent (Recommended)

**Agent:** \`agentic-workflows\`  
**Purpose:** Debug and fix workflow failures

**Instructions:**

1. Invoke the agent: Type \`/agent\` in GitHub Copilot Chat and select **agentic-workflows**
2. Provide context: Tell the agent to **debug** the workflow failure
3. Supply the workflow run URL for analysis
4. The agent will:
   - Analyze failure logs
   - Identify root causes
   - Propose specific fixes
   - Validate solutions

#### Using gh aw CLI

You can also debug failures using the \`gh aw\` CLI:

\`\`\`bash
# Download and analyze workflow logs
gh aw logs <workflow-run-url>

# Audit a specific workflow run
gh aw audit <run-id>
\`\`\`

#### Manual Investigation

1. Click on a sub-issue to see the failed workflow details
2. Follow the workflow run link in the issue
3. Review the agent job logs for error messages
4. Check the workflow configuration in your repository

### Resources

- [GitHub Agentic Workflows Documentation](https://github.com/github/gh-aw)
- [Troubleshooting Guide](https://github.github.com/gh-aw/troubleshooting/common-issues/)

---

> This issue is automatically managed by GitHub Agentic Workflows. Do not close this issue manually.`;

  parentNodes.push(...parseReportMarkdown(parentTemplate, { minimumHeadingLevel: 2, agentTainted: false }));
  if (expiresHours > 0) parentNodes.push({ type: "expiration", expiresAt: new Date(Date.now() + expiresHours * 60 * 60 * 1000).toISOString(), agentTainted: false });

  try {
    const newIssue = await createReportIssue(
      github,
      {
        owner,
        repo,
        title: parentTitle,
        labels: [parentLabel],
        headers: { "X-GitHub-Api-Version": GITHUB_API_VERSION },
      },
      { type: "report", title: parentTitle, children: parentNodes, agentTainted: false }
    );

    core.info(`✓ Created parent issue #${newIssue.data.number}: ${newIssue.data.html_url}`);
    return {
      number: newIssue.data.number,
      node_id: newIssue.data.node_id,
    };
  } catch (error) {
    core.error(`Failed to create parent issue: ${getErrorMessage(error)}`);
    throw error;
  }
}

/**
 * Link an issue as a sub-issue to a parent issue
 * @param {string} parentNodeId - GraphQL node ID of the parent issue
 * @param {string} subIssueNodeId - GraphQL node ID of the sub-issue
 * @param {number} parentNumber - Parent issue number (for logging)
 * @param {number} subIssueNumber - Sub-issue number (for logging)
 */
async function linkSubIssue(parentNodeId, subIssueNodeId, parentNumber, subIssueNumber) {
  core.info(`Linking issue #${subIssueNumber} as sub-issue of #${parentNumber}`);

  try {
    // Use GraphQL to link the sub-issue
    await github.graphql(
      `mutation($parentId: ID!, $subIssueId: ID!) {
        addSubIssue(input: {issueId: $parentId, subIssueId: $subIssueId}) {
          issue {
            id
            number
          }
          subIssue {
            id
            number
          }
        }
      }`,
      {
        parentId: parentNodeId,
        subIssueId: subIssueNodeId,
      }
    );

    core.info(`✓ Successfully linked #${subIssueNumber} as sub-issue of #${parentNumber}`);
  } catch (error) {
    const errorMessage = getErrorMessage(error);
    if (errorMessage.includes("Field 'addSubIssue' doesn't exist") || errorMessage.includes("not yet available")) {
      core.warning(`Sub-issue API not available. Issue #${subIssueNumber} created but not linked to parent.`);
    } else {
      core.warning(`Failed to link sub-issue: ${errorMessage}`);
    }
  }
}

/**
 * Build create_discussion errors context string from error environment variable
 * @param {string} createDiscussionErrors - Newline-separated error strings
 * @returns {ReportBlock[]}
 */
function buildCreateDiscussionErrorsContext(createDiscussionErrors) {
  if (!createDiscussionErrors) {
    return [];
  }

  const context = [...buildWarningAlertLine("Create Discussion Failed", "Failed to create one or more discussions."), nodes.paragraph([nodes.strong([nodes.text("Discussion Errors:")])])];
  /** @type {ReportBlock[][]} */
  const errors = [];
  const errorLines = createDiscussionErrors.split("\n").filter(line => line.trim());
  for (const errorLine of errorLines) {
    const parts = errorLine.split(":");
    if (parts.length >= 4) {
      // parts[0] is "discussion", parts[1] is index - both unused
      const repo = parts[2];
      const title = parts[3];
      const error = parts.slice(4).join(":"); // Rest is the error message
      errors.push([nodes.paragraph([nodes.text(`Discussion "${title}" in ${repo}: ${error}`)])]);
    }
  }
  if (errors.length) context.push(nodes.list(errors));
  return context;
}

/**
 * Build a fork context hint string when the repository is a fork.
 * @returns {ReportBlock[]}
 */
function buildForkContextHint() {
  if (context.payload?.repository?.fork) {
    return [
      nodes.paragraph([
        nodes.text("💡 "),
        nodes.strong([nodes.text("This repository is a fork.")]),
        nodes.text(" If this failure is due to missing API keys or tokens, note that secrets from the parent repository are not inherited. Configure the required secrets directly in your fork's Settings → Secrets and variables → Actions."),
      ]),
    ];
  }
  return [];
}

/**
 * Build a context string describing code-push failures for inclusion in failure issue/comment bodies.
 * Manifest file protection refusals are separated from other push failures to give them a dedicated
 * section with clearer remediation instructions.
 * @param {string} codePushFailureErrors - Newline-separated list of "type:error" entries
 * @param {{number: number, html_url: string, head_sha?: string, mergeable?: boolean | null, mergeable_state?: string, updated_at?: string} | null} pullRequest - PR info if available
 * @param {string} [runUrl] - URL of the current workflow run, used to provide patch download instructions
 * @returns {ReportBlock[]}
 */
function buildCodePushFailureContext(codePushFailureErrors, pullRequest = null, runUrl = "") {
  if (!codePushFailureErrors) {
    return [];
  }

  // Split errors into protected-file protection refusals, patch size errors, patch apply failures, and other push failures
  const manifestErrors = [];
  const patchSizeErrors = [];
  const patchApplyErrors = [];
  const otherErrors = [];
  const errorLines = codePushFailureErrors.split("\n").filter(line => line.trim());
  for (const errorLine of errorLines) {
    const colonIndex = errorLine.indexOf(":");
    if (colonIndex !== -1) {
      const type = errorLine.substring(0, colonIndex);
      const error = errorLine.substring(colonIndex + 1);
      if (error.includes("manifest files") || error.includes("protected files")) {
        manifestErrors.push({ type, error });
      } else if (error.includes("Patch size") && error.includes("exceeds")) {
        patchSizeErrors.push({ type, error });
      } else if (error.includes("Failed to apply patch")) {
        patchApplyErrors.push({ type, error });
      } else {
        otherErrors.push({ type, error });
      }
    }
  }

  /** @type {ReportBlock[]} */
  const context = [];
  const addPR = () => {
    if (pullRequest) context.push(nodes.paragraph([nodes.strong([nodes.text("Target Pull Request:")]), nodes.text(" "), nodes.link(`#${pullRequest.number}`, pullRequest.html_url)]));
  };
  /** @param {{type: string, error: string}[]} errors @param {string} label */
  const addErrors = (errors, label) => context.push(nodes.paragraph([nodes.strong([nodes.text(label)])]), nodes.list(errors.map(({ type, error }) => [nodes.paragraph([nodes.code(type), nodes.text(`: ${error}`)])])));

  // Protected file protection section — shown before generic failures
  if (manifestErrors.length > 0) {
    context.push(
      nodes.paragraph([
        nodes.strong([nodes.text("🛡️ Protected Files")]),
        nodes.text(
          ": The code push was refused because the patch modifies protected files (package manifests, agent instruction files, or repository security configuration). This protection guards against unintended supply chain changes."
        ),
      ])
    );
    addPR();
    addErrors(manifestErrors, "Blocked Operations:");
    // Build a dynamic YAML snippet listing only the safe output types that were actually blocked
    const typeToYamlKey = {
      create_pull_request: "create-pull-request",
      push_to_pull_request_branch: "push-to-pull-request-branch",
    };
    const blockedTypes = [...new Set(manifestErrors.map(e => e.type))];
    let yamlSnippet = "safe-outputs:\n";
    let excludeSnippet = "safe-outputs:\n";
    for (const type of blockedTypes) {
      const yamlKey = typeToYamlKey[type] || type.replace(/_/g, "-");
      yamlSnippet += `  ${yamlKey}:\n    protected-files: fallback-to-issue\n`;
      excludeSnippet += `  ${yamlKey}:\n    protected-files:\n      policy: blocked\n      exclude:\n        - .changeset/\n`;
    }
    context.push(nodes.details([nodes.text("⚙️ Configure "), nodes.code("protected-files: fallback-to-issue")], [nodes.codeBlock(yamlSnippet.trimEnd(), "yaml")]));
    context.push(
      nodes.details(
        [nodes.text("Allow intentional protected-file changes")],
        [
          nodes.paragraph([
            nodes.text("If this workflow is intended to modify these files, add specific filenames or folder prefixes to "),
            nodes.code("protected-files.exclude"),
            nodes.text(" under the affected safe output in the workflow Markdown frontmatter. For example, to allow "),
            nodes.code(".changeset/*"),
            nodes.text(", exclude the folder using "),
            nodes.code(".changeset/"),
            nodes.text(":"),
          ]),
          nodes.codeBlock(excludeSnippet.trimEnd(), "yaml"),
          nodes.paragraph([
            nodes.text(
              "Keep your existing policy and exclusions. Folder exclusions use path prefixes, not glob patterns, and allow all files beneath that folder, including subfolders. Other protected files still follow the configured policy. If "
            ),
            nodes.code("allowed-files"),
            nodes.text(" is configured, these paths must also match it. Run "),
            nodes.code("gh aw compile"),
            nodes.text(" after updating the workflow."),
          ]),
        ]
      )
    );
  }

  // Patch size exceeded section
  if (patchSizeErrors.length > 0) {
    context.push(nodes.paragraph([nodes.strong([nodes.text("📦 Patch Size Exceeded")]), nodes.text(": The code push was rejected because the generated patch is too large.")]));
    addPR();
    addErrors(patchSizeErrors, "Errors:");
    // Build a dynamic YAML snippet listing only the safe output types that had patch size errors
    const typeToYamlKey = {
      create_pull_request: "create-pull-request",
      push_to_pull_request_branch: "push-to-pull-request-branch",
    };
    const affectedTypes = [...new Set(patchSizeErrors.map(e => e.type))];
    // Derive the suggested value from the actual limit in the first error message
    const maxAllowedMatch = patchSizeErrors[0]?.error.match(/maximum allowed size \((\d+) KB\)/);
    const maxAllowedKb = maxAllowedMatch ? Number.parseInt(maxAllowedMatch[1], 10) : 4096;
    const suggestedKb = maxAllowedKb * 2;
    let yamlSnippet = "safe-outputs:\n";
    for (const type of affectedTypes) {
      const yamlKey = typeToYamlKey[type] || type.replace(/_/g, "-");
      yamlSnippet += `  ${yamlKey}:\n    max-patch-size: ${suggestedKb}  # Example: double the default limit (in KB, default: ${maxAllowedKb})\n`;
    }
    context.push(nodes.paragraph([nodes.text("To allow larger patches, increase "), nodes.code("max-patch-size"), nodes.text(" in your workflow's front matter (value in KB):")]), nodes.codeBlock(yamlSnippet.trimEnd(), "yaml"));

    // Provide download instructions so the user can inspect what the agent generated
    const runId = extractRunId(runUrl);

    /** @type {ReportBlock[]} */
    const download = [];
    if (runId) {
      download.push(
        nodes.codeBlock(
          `
# Download the patch artifact from the workflow run
gh run download ${runId} -n agent -D /tmp/agent-${runId}

# List available patches
ls /tmp/agent-${runId}/*.patch

# Inspect the patch
cat /tmp/agent-${runId}/YOUR_PATCH_FILE.patch | head -100

# Optionally apply the patch manually on a new branch
git checkout -b aw/manual-apply
git am --3way /tmp/agent-${runId}/YOUR_PATCH_FILE.patch
git push origin aw/manual-apply
gh pr create --head aw/manual-apply
`.trim(),
          "sh"
        ),
        nodes.paragraph([nodes.text("The patch artifact is available at: "), nodes.link("View run and download artifacts", runUrl)])
      );
    } else {
      download.push(nodes.paragraph([nodes.text("Download the patch artifact from the workflow run, then inspect or apply it with "), nodes.code("git am --3way <patch-file>"), nodes.text(".")]));
    }
    context.push(nodes.details("📥 Download the oversized patch to inspect or apply manually", download));
  }

  // Patch apply failure section — shown when the patch could not be applied (e.g. merge conflict)
  if (patchApplyErrors.length > 0) {
    context.push(
      nodes.paragraph([
        nodes.strong([nodes.text("🔀 Patch Apply Failed")]),
        nodes.text(": The patch could not be applied to the current state of the repository. This is typically caused by a merge conflict between the agent's changes and recent commits on the target branch."),
      ])
    );
    addPR();
    addErrors(patchApplyErrors, "Failed Operations:");

    // Extract run ID from runUrl for use in the download command
    const runId = extractRunId(runUrl);

    /** @type {ReportBlock[]} */
    const apply = [];
    if (runId) {
      apply.push(
        nodes.codeBlock(
          `
# Download the patch artifact from the workflow run
gh run download ${runId} -n agent -D /tmp/agent-${runId}

# List available patches
ls /tmp/agent-${runId}/*.patch

# Create a new branch (adjust as needed)
git checkout -b aw/manual-apply

# Apply the patch (--3way handles cross-repo patches)
git am --3way /tmp/agent-${runId}/YOUR_PATCH_FILE.patch

# If there are conflicts, resolve them and continue (or abort):
# git am --continue
# git am --abort

# Push and create a pull request
git push origin aw/manual-apply
gh pr create --head aw/manual-apply
`.trim(),
          "sh"
        ),
        nodes.paragraph([nodes.text("The patch artifact is available at: "), nodes.link("View run and download artifacts", runUrl)])
      );
    } else {
      apply.push(nodes.paragraph([nodes.text("Download the patch artifact from the workflow run, then apply it with "), nodes.code("git am --3way <patch-file>"), nodes.text(".")]));
    }
    context.push(nodes.details("📋 Apply the patch manually", apply));
  }

  // Generic code-push failure section
  if (otherErrors.length > 0) {
    context.push(...buildWarningAlertLine("Code Push Failed", "A code push safe output failed, and subsequent safe outputs were cancelled."));
    if (pullRequest) {
      addPR();

      // Add PR state diagnostics
      const workflowSha = process.env.GITHUB_SHA || "";
      /** @type {ReportBlock[][]} */
      const prDetails = [];

      // Check for merge conflicts
      if (pullRequest.mergeable === false) {
        prDetails.push([nodes.paragraph([nodes.strong([nodes.text("❌ Merge conflicts detected")]), nodes.text(" - the PR has conflicts that need resolution")])]);
      } else if (pullRequest.mergeable_state === "dirty") {
        prDetails.push([nodes.paragraph([nodes.strong([nodes.text("❌ PR is in dirty state")]), nodes.text(" - likely has merge conflicts")])]);
      } else if (pullRequest.mergeable_state === "blocked") {
        prDetails.push([nodes.paragraph([nodes.strong([nodes.text("PR is blocked")]), nodes.text(" - required status checks or reviews may be missing")])]);
      } else if (pullRequest.mergeable_state === "behind") {
        prDetails.push([nodes.paragraph([nodes.strong([nodes.text("PR is behind base branch")]), nodes.text(" - may need to be updated")])]);
      }

      // Check if branch was updated since workflow started
      if (workflowSha && pullRequest.head_sha && workflowSha !== pullRequest.head_sha) {
        prDetails.push([
          nodes.paragraph([
            nodes.strong([nodes.text("Branch was updated")]),
            nodes.text(" - workflow started at "),
            nodes.code(workflowSha.substring(0, 7)),
            nodes.text(", PR head is now "),
            nodes.code(pullRequest.head_sha.substring(0, 7)),
          ]),
        ]);
      }

      // Add SHA info for debugging
      if (pullRequest.head_sha) {
        prDetails.push([nodes.paragraph([nodes.strong([nodes.text("PR head SHA:")]), nodes.text(" "), nodes.code(pullRequest.head_sha.substring(0, 7))])]);
      }
      if (workflowSha) {
        prDetails.push([nodes.paragraph([nodes.strong([nodes.text("Workflow SHA:")]), nodes.text(" "), nodes.code(workflowSha.substring(0, 7))])]);
      }
      if (pullRequest.mergeable_state && pullRequest.mergeable_state !== "unknown") {
        prDetails.push([nodes.paragraph([nodes.strong([nodes.text("Mergeable state:")]), nodes.text(` ${pullRequest.mergeable_state}`)])]);
      }

      if (prDetails.length > 0) {
        context.push(nodes.paragraph([nodes.strong([nodes.text("PR State at Push Time:")])]), nodes.list(prDetails));
      }
    }
    context.push(nodes.paragraph([nodes.strong([nodes.text("Code Push Errors:")])]));
    for (const { type, error } of otherErrors) context.push(...(renderAllowedFilesError(type, error) || [nodes.list([[nodes.paragraph([nodes.code(type), nodes.text(`: ${error}`)])]])]));
  }

  return context;
}

/**
 * Build a context string for push_repo_memory job failures, with a dedicated section for patch size errors.
 * @param {boolean} hasPushRepoMemoryFailure - Whether the push_repo_memory job failed
 * @param {string[]} repoMemoryPatchSizeExceededIDs - Memory IDs that exceeded the patch size limit
 * @param {string} runUrl - URL of the current workflow run
 * @returns {ReportBlock[]}
 */
function buildPushRepoMemoryFailureContext(hasPushRepoMemoryFailure, repoMemoryPatchSizeExceededIDs, runUrl) {
  if (!hasPushRepoMemoryFailure) {
    return [];
  }
  if (repoMemoryPatchSizeExceededIDs.length > 0) {
    /** @type {ReportInline[]} */
    const memories = [];
    for (const id of repoMemoryPatchSizeExceededIDs) {
      if (memories.length) memories.push(nodes.text(", "));
      memories.push(nodes.code(id));
    }
    return [
      nodes.paragraph([nodes.strong([nodes.text("📦 Repo-Memory Patch Size Exceeded")]), nodes.text(": The repo-memory push failed because the memory data is too large.")]),
      nodes.paragraph([nodes.strong([nodes.text("Affected memories:")]), nodes.text(" "), ...memories]),
      nodes.paragraph([nodes.text("To allow larger memory snapshots, increase "), nodes.code("max-patch-size"), nodes.text(" in your workflow's "), nodes.code("repo-memory"), nodes.text(" front matter (value in bytes):")]),
      nodes.codeBlock(["repo-memory:", ...repoMemoryPatchSizeExceededIDs.map(id => `  - id: ${id}\n    max-patch-size: 51200  # Example: 5x the default limit (in bytes, default: 10240, max: 102400)`)].join("\n"), "yaml"),
    ];
  }
  return nodes.warning("Repo-Memory Push Failed", [
    nodes.text("The push-repo-memory job failed to write memory back to the repository. This may indicate a permission issue, a configuration error, or a network problem. Check the "),
    nodes.link("workflow run", runUrl),
    nodes.text(" for details."),
  ]);
}

/** @param {{memoryID: string, errorMessage: string}[]} errors @param {{number: number, html_url: string} | null} pullRequest @returns {ReportBlock[]} */
function buildRepoMemoryValidationContext(errors, pullRequest) {
  if (!errors.length) return [];
  return [
    ...buildWarningAlertLine("Repo-Memory Validation Failed", "Invalid file types detected in repo-memory."),
    ...buildPullRequestContext(pullRequest),
    nodes.paragraph([nodes.strong([nodes.text("Validation Errors:")])]),
    nodes.list(errors.map(({ memoryID, errorMessage }) => [nodes.paragraph([nodes.text(`Memory "${memoryID}": ${errorMessage}`)])])),
  ];
}

/** @param {{number: number, html_url: string} | null} pullRequest @returns {ReportBlock[]} */
function buildPullRequestContext(pullRequest) {
  return pullRequest ? [nodes.paragraph([nodes.strong([nodes.text("Pull Request:")]), nodes.text(" "), nodes.link(`#${pullRequest.number}`, pullRequest.html_url)])] : [];
}

/** @param {boolean} enabled @param {{number: number, html_url: string} | null} pullRequest @param {boolean} reportedIncomplete @returns {ReportBlock[]} */
function buildMissingSafeOutputsContext(enabled, pullRequest, reportedIncomplete) {
  if (!enabled) return [];
  return [
    ...buildWarningAlertLine("No Safe Outputs Generated", "The agent job succeeded but did not produce any safe outputs."),
    ...buildPullRequestContext(pullRequest),
    nodes.paragraph([nodes.text("This typically indicates:")]),
    nodes.list([
      [nodes.paragraph([nodes.text("The safe output server failed to run")])],
      [nodes.paragraph([nodes.text("The prompt failed to generate any meaningful result")])],
      [nodes.paragraph([nodes.text("The agent should have called "), nodes.code("noop"), nodes.text(" to explicitly indicate no action was taken")])],
      [nodes.paragraph([nodes.text("A "), nodes.code("safeoutputs"), nodes.text(" CLI command was malformed and never invoked the CLI")])],
    ]),
    ...(reportedIncomplete ? [] : buildSafeOutputsCliInvocationContext()),
  ];
}

/**
 * Load missing_data messages from agent output
 * @param {Array<any>} [items] - Optional pre-loaded agent output items. When provided, avoids re-reading the output file.
 * @returns {Array<{data_type: string, reason: string, context?: string, alternatives?: string}>} Array of missing data messages
 */
function loadMissingDataMessages(items) {
  try {
    let resolvedItems = items;
    if (!resolvedItems) {
      const { loadAgentOutput } = require("./load_agent_output.cjs");
      const agentOutputResult = loadAgentOutput();
      if (!agentOutputResult.success || !agentOutputResult.items) {
        return [];
      }
      resolvedItems = agentOutputResult.items;
    }

    // Extract missing_data messages from agent output
    const missingDataMessages = [];
    for (const item of resolvedItems) {
      if (normalizeSafeOutputName(item.type) === "report_missing_data") {
        // Accept items with at least a reason; data_type may be absent for cache-miss signals
        if (item.reason) {
          missingDataMessages.push({
            data_type: item.data_type || "",
            reason: item.reason,
            context: item.context || null,
            alternatives: item.alternatives || null,
          });
        }
      }
    }

    return missingDataMessages;
  } catch (error) {
    core.warning(`Failed to load missing_data messages: ${getErrorMessage(error)}`);
    return [];
  }
}

/**
 * Resolve whether any cache-memory restore step matched a cache entry.
 * Reads per-cache restore outputs propagated via GH_AW_CACHE_MEMORY_RESTORE_<index>_* env vars.
 * @returns {boolean}
 */
function resolveCacheMemoryRestored() {
  for (const [key, value] of Object.entries(process.env)) {
    if (!key.startsWith("GH_AW_CACHE_MEMORY_RESTORE_")) {
      continue;
    }
    if (key.endsWith("_MATCHED_KEY") && String(value || "").trim() !== "") {
      return true;
    }
    if (
      key.endsWith("_CACHE_HIT") &&
      String(value || "")
        .trim()
        .toLowerCase() === "true"
    ) {
      return true;
    }
  }
  return false;
}

/**
 * Build missing_data context string for display in failure issues/comments.
 * When cache-memory is enabled, a restore matched, and a cache_miss is detected,
 * appends a configuration-problem warning to the context.
 * @param {boolean} cacheMemoryEnabled - Whether cache-memory is configured for this workflow
 * @param {boolean} cacheMemoryRestored - Whether cache restore matched an existing cache key in this run
 * @param {Array<any>} [items] - Optional pre-loaded agent output items. When provided, avoids re-reading the output file.
 * @returns {ReportBlock[]}
 */
function buildMissingDataContext(cacheMemoryEnabled, cacheMemoryRestored, items) {
  const missingDataMessages = loadMissingDataMessages(items);

  if (missingDataMessages.length === 0) {
    return [];
  }

  core.info(`Found ${missingDataMessages.length} missing_data message(s)`);

  // A restore match does not guarantee that every required file exists.
  const hasCacheMiss = missingDataMessages.some(m => m.reason === "cache_memory_miss");

  // When cache-memory is configured and cache_miss is present, avoid repeating the same
  // signal in the generic "Missing Data" section. Keep the specialised cache warning below.
  const shouldShowCacheWarning = cacheMemoryEnabled && cacheMemoryRestored && hasCacheMiss;
  const displayableMissingData = shouldShowCacheWarning ? missingDataMessages.filter(m => m.reason !== "cache_memory_miss") : missingDataMessages;

  /** @type {ReportBlock[]} */
  const context = [];
  if (displayableMissingData.length > 0) {
    const section = generateMissingInfoReportSections({ missingData: displayableMissingData })[0];
    context.push(
      ...buildWarningAlertLine("Missing Data Reported", "The agent reported missing data during execution."),
      nodes.paragraph([nodes.strong([nodes.text("Missing Data:")])]),
      ...(section?.type === "details" ? section.children : [])
    );
  }

  if (shouldShowCacheWarning) {
    core.info("Cache-miss detected after a successful cache restore; check required input, cache paths, and keys");
    const templatePath = getPromptPath("cache_memory_miss.md");
    context.push(...nodes.fragment(fs.readFileSync(templatePath, "utf8")));
  }

  return context;
}

/**
 * Extract denied command entries from a missing_tool alternatives string.
 * Handles batched command text in the form:
 * ".... Denied commands: cmd1 | cmd2 | cmd3"
 * while preserving internal pipes inside tool call parentheses.
 * @param {string | null | undefined} alternatives
 * @returns {string[]}
 */
function extractDeniedCommandsFromAlternatives(alternatives) {
  if (!alternatives || typeof alternatives !== "string") {
    return [];
  }

  const marker = "Denied commands:";
  const markerIndex = alternatives.indexOf(marker);
  if (markerIndex < 0) {
    return [];
  }

  const deniedSection = alternatives.slice(markerIndex + marker.length).trim();
  if (!deniedSection) {
    return [];
  }

  const commands = [];
  let current = "";
  let depth = 0;

  for (let i = 0; i < deniedSection.length; i++) {
    const ch = deniedSection[i];
    if (ch === "(") {
      depth += 1;
      current += ch;
      continue;
    }
    if (ch === ")") {
      depth = Math.max(0, depth - 1);
      current += ch;
      continue;
    }

    if (depth === 0 && deniedSection.slice(i, i + 3) === " | ") {
      const value = current.trim();
      if (value && !/^\.\.\. and \d+ more$/i.test(value)) {
        commands.push(value);
      }
      current = "";
      i += 2;
      continue;
    }

    current += ch;
  }

  const last = current.trim();
  if (last && !/^\.\.\. and \d+ more$/i.test(last)) {
    commands.push(last);
  }

  return [...new Set(commands)];
}

/**
 * Normalize denied command strings for permission-context deduplication.
 * `read(path)` grants are path-agnostic once enabled, so collapse all reads.
 * Shell heredoc programs (e.g. `shell(python3 << 'EOF'\n...\nEOF)`) are collapsed
 * to `shell(<program> ...)` so the display stays single-line and actionable.
 * @param {string} command
 * @returns {string}
 */
function normalizeDeniedPermissionCommand(command) {
  const trimmed = typeof command === "string" ? command.trim() : "";
  if (!trimmed) return "";
  // Strip optional "permission denied: " prefix present in tool_denials_exceeded reason strings.
  const cmd = trimmed.replace(/^permission denied:\s*/i, "");
  const readMatch = cmd.match(/^read\s*\((.*)\)$/i);
  if (readMatch && !/[\r\n]/.test(readMatch[1] || "")) {
    return "read(...)";
  }
  // Normalize shell heredoc programs: shell(python3 << 'EOF'\n...\nEOF) → shell(python3 ...)
  // Matches any shell(...) invocation that opens a heredoc with << so the multi-line
  // program body is replaced by an ellipsis, keeping the display single-line.
  // Only the opening line needs to match — we don't need to parse the body or closing delimiter.
  // The \w+ captures common heredoc markers (e.g. EOF, EOL, HEREDOC, PYTHON).
  const shellHeredocMatch = cmd.match(/^shell\s*\(\s*(\S+)\s+<<\s*['"]?\w+['"]?[\r\n]/);
  if (shellHeredocMatch) {
    return `shell(${shellHeredocMatch[1]} ...)`;
  }
  return cmd;
}

/**
 * Collapse tool call details to a compact single-line preview.
 * @param {string} value
 * @param {number} [maxLen]
 * @returns {string}
 */
function normalizeToolCallPreview(value, maxLen = 120) {
  const singleLine = String(value || "")
    .replace(/`/g, "'")
    .replace(/\s+/g, " ")
    .trim();
  if (!singleLine) return "";
  if (singleLine.length <= maxLen) return singleLine;
  return `${singleLine.slice(0, maxLen - ELLIPSIS_LENGTH)}${ELLIPSIS}`;
}

/**
 * Best-effort extraction of a shell command preview from a tool.execution_start payload.
 * @param {Record<string, any>} data
 * @returns {string}
 */
function extractShellCommandPreview(data) {
  const { command, isArgumentVector } = extractShellCommandDetailsFromToolData(data);
  if (!isArgumentVector) return normalizeToolCallPreview(command);
  return command.length <= 120 ? command : `${command.slice(0, 120 - ELLIPSIS_LENGTH)}${ELLIPSIS}`;
}

/**
 * Format a compact display value for a recent tool call entry.
 * @param {string} toolName
 * @param {string} mcpServerName
 * @param {Record<string, any>} data
 * @returns {string}
 */
function formatRecentToolCall(toolName, mcpServerName, data) {
  const base = mcpServerName ? `${mcpServerName}.${toolName}` : toolName;
  if (mcpServerName.replace(/[_-]/g, "").toLowerCase() === "mcpscripts" || /^(?:mcp[._-]+)?mcp[._-]*scripts[._-]/i.test(toolName)) {
    return `${base}([REDACTED])`;
  }
  const normalizedToolName = typeof toolName === "string" ? toolName.toLowerCase() : "";
  if (!RECENT_TOOL_CALLS_WITH_COMMAND_PREVIEW.has(normalizedToolName)) {
    return base;
  }
  const commandPreview = extractShellCommandPreview(data);
  return commandPreview ? `${base}(${commandPreview})` : base;
}

/**
 * Load missing_tool messages from agent output.
 * Returns an empty array when the output file doesn't exist, cannot be parsed, or has no missing_tool items.
 * @param {Array<any>} [items] - Optional pre-loaded agent output items. When provided, avoids re-reading the output file.
 * @returns {Array<{tool: string|null, reason: string, alternatives?: string|null, denied_commands: Array<string>}>} Array of missing tool messages
 */
function loadMissingToolMessages(items) {
  try {
    let resolvedItems = items;
    if (!resolvedItems) {
      const { loadAgentOutput } = require("./load_agent_output.cjs");
      const agentOutputResult = loadAgentOutput();
      if (!agentOutputResult.success || !agentOutputResult.items) {
        return [];
      }
      resolvedItems = agentOutputResult.items;
    }

    const missingToolMessages = [];
    for (const item of resolvedItems) {
      if (normalizeSafeOutputName(item.type) === "report_missing_tool") {
        if (item.reason) {
          const deniedCommandsFromItem = Array.isArray(item.denied_commands) ? item.denied_commands.filter(cmd => typeof cmd === "string" && cmd.trim()) : [];
          const deniedCommands = deniedCommandsFromItem.length > 0 ? deniedCommandsFromItem : extractDeniedCommandsFromAlternatives(item.alternatives);
          missingToolMessages.push({
            tool: item.tool || null,
            reason: item.reason,
            alternatives: item.alternatives || null,
            denied_commands: deniedCommands,
          });
        }
      }
    }

    return missingToolMessages;
  } catch (error) {
    core.warning(`Failed to load missing_tool messages: ${getErrorMessage(error)}`);
    return [];
  }
}

/**
 * Determine whether a missing_tool message represents permission denial.
 * @param {{tool: string|null, denied_commands: Array<string>}} message
 * @returns {boolean}
 */
function isPermissionDeniedMissingTool(message) {
  return message.tool === "tool/permission" && Array.isArray(message.denied_commands) && message.denied_commands.length > 0;
}

/**
 * Build missing_tool context string for display in failure issues/comments.
 * @param {Array<any>} [items] - Optional pre-loaded agent output items. When provided, avoids re-reading the output file.
 * @returns {ReportBlock[]}
 */
function buildMissingToolContext(items) {
  const missingToolMessages = loadMissingToolMessages(items).filter(message => !isPermissionDeniedMissingTool(message));

  if (missingToolMessages.length === 0) {
    return [];
  }

  core.info(`Found ${missingToolMessages.length} missing_tool message(s)`);

  const section = generateMissingInfoReportSections({ missingTools: missingToolMessages })[0];
  return [...buildWarningAlertLine("Missing Tools Reported", "The agent reported missing tools during execution."), nodes.paragraph([nodes.strong([nodes.text("Missing Tools:")])]), ...(section?.type === "details" ? section.children : [])];
}

/**
 * Build permission denied context string when the agent reported numerous permission denied errors.
 * Reads denied_commands from any missing_tool message with tool === "tool/permission".
 * @param {Array<any>} [items] - Optional pre-loaded agent output items.
 * @param {string} [workflowId] - Workflow ID for the suggested fix prompt placeholder.
 * @returns {ReportBlock[]}
 */
function buildPermissionDeniedContext(items, workflowId) {
  const missingToolMessages = loadMissingToolMessages(items);
  const permissionItems = missingToolMessages.filter(isPermissionDeniedMissingTool);

  if (permissionItems.length === 0) {
    return [];
  }

  // Aggregate denied commands across all permission items and deduplicate.
  const allDenied = new Set();
  for (const item of permissionItems) {
    for (const cmd of item.denied_commands) {
      const normalized = normalizeDeniedPermissionCommand(cmd);
      if (normalized) allDenied.add(normalized);
    }
  }

  if (allDenied.size === 0) {
    return [];
  }

  core.info(`Found ${allDenied.size} denied command(s) in permission_denied context`);

  const deniedArray = [...allDenied];
  const deniedCommandsList = [nodes.list(deniedArray.map(cmd => [nodes.paragraph([nodes.code(cmd)])]))];
  const deniedCount = String(deniedArray.length);

  const rendered = renderPromptTemplate("permission_denied_context.md", {
    denied_count: deniedCount,
    denied_commands_list: deniedCommandsList,
    denied_commands_inline: deniedArray.join(", "),
    workflow_id: workflowId || "the workflow",
  });
  return rendered;
}

/**
 * Load max-tool-denials guard events from Copilot SDK session events.jsonl files.
 * @returns {Array<{denialCount: number, threshold: number, reason: string, recentToolCalls: Array<string>, timestamp: string}>}
 */
function loadToolDenialsExceededEvents(sessionStateDir = COPILOT_SESSION_STATE_DIR) {
  try {
    if (!fs.existsSync(sessionStateDir)) {
      return [];
    }

    const events = [];
    const sessionDirs = fs.readdirSync(sessionStateDir, { withFileTypes: true });
    for (const entry of sessionDirs) {
      if (!entry.isDirectory()) continue;
      const eventsPath = path.join(sessionStateDir, entry.name, "events.jsonl");
      if (!fs.existsSync(eventsPath)) continue;
      const content = fs.readFileSync(eventsPath, "utf8");
      /** @type {Array<string>} */
      const recentToolCalls = [];
      for (const parsed of iterateJsonl(content)) {
        if (!parsed) continue;
        try {
          if (parsed.type === "tool.execution_start" && parsed.data && typeof parsed.data === "object") {
            const toolName = typeof parsed.data.toolName === "string" ? parsed.data.toolName.trim() : "";
            if (toolName) {
              const mcpServerName = typeof parsed.data.mcpServerName === "string" ? parsed.data.mcpServerName.trim() : "";
              recentToolCalls.push(formatRecentToolCall(toolName, mcpServerName, parsed.data));
              if (recentToolCalls.length > 5) recentToolCalls.shift();
            }
            continue;
          }
          if (parsed.type !== "guard.tool_denials_exceeded" || !parsed.data || typeof parsed.data !== "object") {
            continue;
          }
          const denialCount = Number.parseInt(String(parsed.data.denialCount), 10);
          const threshold = Number.parseInt(String(parsed.data.threshold), 10);
          if (!Number.isFinite(denialCount) || !Number.isFinite(threshold)) {
            continue;
          }
          events.push({
            denialCount,
            threshold,
            reason: typeof parsed.data.reason === "string" ? parsed.data.reason.trim() : "",
            recentToolCalls: recentToolCalls.slice(),
            timestamp: typeof parsed.timestamp === "string" ? parsed.timestamp : "",
          });
        } catch {
          // Malformed line — ignored.
        }
      }
    }
    return events;
  } catch (error) {
    core.warning(`Failed to load tool-denials-exceeded events: ${getErrorMessage(error)}`);
    return [];
  }
}

/**
 * Build context for max-tool-denials guardrail failures from Copilot SDK events.
 * @param {Array<{denialCount: number, threshold: number, reason: string, recentToolCalls?: Array<string>, timestamp?: string}>} events
 * @param {string} [workflowId]
 * @returns {ReportBlock[]}
 */
function buildToolDenialsExceededContext(events, workflowId) {
  if (!Array.isArray(events) || events.length === 0) {
    return [];
  }
  // Select the event with the newest ISO timestamp so the correct lead-up context is
  // shown when guard events arrive from multiple session directories in arbitrary order.
  const latestEvent = events.reduce((best, ev) => {
    const evTs = typeof ev.timestamp === "string" ? ev.timestamp : "";
    const bestTs = typeof best.timestamp === "string" ? best.timestamp : "";
    return evTs > bestTs ? ev : best;
  });
  const denialCount = String(latestEvent.denialCount);
  const threshold = String(latestEvent.threshold);
  const reason = latestEvent.reason || "permission denied by workflow tool permissions";

  // Normalize the reason for display: multi-line programs (e.g. Python 3 heredocs) are
  // collapsed to a single-line summary so the issue body renders cleanly.
  const normalizedReason = normalizeDeniedPermissionCommand(reason);
  const recentToolCallsList = [
    nodes.list(
      latestEvent.recentToolCalls?.length
        ? latestEvent.recentToolCalls.map(call => [/\s{2}|\n/.test(call) ? nodes.codeBlock(call) : nodes.paragraph([nodes.code(call)])])
        : [[nodes.paragraph([{ type: "emphasis", children: [nodes.text("No tool calls captured")], agentTainted: false }])]]
    ),
  ];

  const templatePath = getPromptPath("tool_denials_exceeded_context.md");
  let template;
  try {
    template = fs.readFileSync(templatePath, "utf8");
  } catch (err) {
    throw new Error(`Failed to read file ${templatePath}: ${getErrorMessage(err)}`, { cause: err });
  }
  return nodes.fragment(template, {
    denial_count: denialCount,
    threshold,
    reason: normalizedReason,
    recent_tool_calls_list: recentToolCallsList,
    workflow_id: workflowId || "the workflow",
  });
}

/**
 * Load report_incomplete messages from agent output
 * @param {Array<any>} [items] - Optional pre-loaded agent output items. When provided, avoids re-reading the output file.
 * @returns {Array<{reason: string, details?: string}>} Array of report_incomplete messages
 */
function loadReportIncompleteMessages(items) {
  try {
    let resolvedItems = items;
    if (!resolvedItems) {
      const { loadAgentOutput } = require("./load_agent_output.cjs");
      const agentOutputResult = loadAgentOutput();
      if (!agentOutputResult.success || !agentOutputResult.items) {
        return [];
      }
      resolvedItems = agentOutputResult.items;
    }

    const messages = [];
    for (const item of resolvedItems) {
      if (item.type === "report_incomplete" && typeof item.reason === "string" && item.reason.trim()) {
        messages.push({
          reason: item.reason,
          details: item.details || null,
        });
      }
    }

    return messages;
  } catch (error) {
    core.warning(`Failed to load report_incomplete messages: ${getErrorMessage(error)}`);
    return [];
  }
}

/**
 * Build report_incomplete context for display in failure issues/comments.
 * This surfaces the agent's structured incompletion signal so maintainers can
 * distinguish an incomplete task from a confirmed task outcome.
 * @param {Array<any>} [items] - Optional pre-loaded agent output items. When provided, avoids re-reading the output file.
 * @param {{collectorEmptyOutputCause?: string, rootDir?: string, runId?: number}} [options]
 * @returns {ReportBlock[]}
 */
function buildReportIncompleteContext(items, options = {}) {
  const { signal, reasons, evidence } = buildReportIncompleteParts(items, options);
  return [...signal, ...reasons, ...evidence];
}

/**
 * @param {Array<any> | undefined} items
 * @param {{collectorEmptyOutputCause?: string, rootDir?: string, runId?: number}} options
 * @returns {{signal: ReportBlock[], reasons: ReportBlock[], evidence: ReportBlock[]}}
 */
function buildReportIncompleteParts(items, { collectorEmptyOutputCause, rootDir, runId }) {
  const trustedCollectorCause = typeof collectorEmptyOutputCause === "string" && Object.hasOwn(EMPTY_OUTPUT_CAUSES, collectorEmptyOutputCause) ? collectorEmptyOutputCause : undefined;
  const messages = loadReportIncompleteMessages(items).filter(message => message.reason !== trustedCollectorCause);

  if (messages.length === 0 && !trustedCollectorCause) {
    return { signal: [], reasons: [], evidence: [] };
  }

  if (messages.length > 0) {
    core.info(`Found ${messages.length} report_incomplete signal(s)`);
  }

  const missingTerminalSignal = trustedCollectorCause === "missing_terminal_safe_output" && messages.length === 0;
  const signal = missingTerminalSignal
    ? nodes.warning("Completion Signal Missing", [nodes.text("No terminal safe output was recorded, so completion is unconfirmed; whether the requested work finished is unknown.")])
    : nodes.warning("Task Could Not Be Completed", [nodes.text("The workflow recorded a "), nodes.code("report_incomplete"), nodes.text(" signal: the task was not completed or completion could not be confirmed.")]);
  const reasons = messages.length
    ? [nodes.list(messages.map(message => [nodes.paragraph([nodes.strong([nodes.text("Reported reason (agent-declared, unverified):")]), nodes.text(" "), nodes.code(redactAndBoundDiagnostics(message.reason, { maxLength: 1000 }))])]))]
    : [];
  /** @type {ReportBlock[]} */
  const evidence = [];
  // Rebuild collector diagnostics from runtime evidence, never from message text.
  if (trustedCollectorCause) {
    const outcome = buildEmptyOutputOutcome(trustedCollectorCause === "invalid_safe_outputs" ? ["validation_failed"] : [], rootDir);
    if (outcome.details) evidence.push(...renderErrorDetails(outcome.details));
  } else {
    evidence.push(...renderErrorDetails(["Completion signal: agent reported incomplete", ...buildCompletionEvidence(rootDir)].join("\n")));
  }
  evidence.push(
    nodes.paragraph([
      nodes.text(
        "A successful agent job only confirms a clean process exit, not that the requested work was completed. A successful memory save confirms persistence only, not task completion or data completeness. Treat any agent-declared reason as a lead, not a confirmed root cause; agent diagnostic details are excluded."
      ),
    ])
  );
  if (typeof runId === "number" && Number.isSafeInteger(runId) && runId > 0) {
    evidence.push(nodes.paragraph([nodes.text("For a runtime-focused investigation, run "), nodes.code(`gh aw audit ${runId}`), nodes.text(".")]));
  }

  return { signal, reasons, evidence };
}

/**
 * Build safe next-step guidance for a report_incomplete signal.
 * @param {Array<any>} items
 * @param {{runId?: number, secretRedactionFailed?: boolean, detectionApproved?: boolean, collectorEmptyOutputCause?: string}} [options]
 * @returns {string}
 */
function buildReportIncompleteFailureMessage(items, { runId, secretRedactionFailed = false, detectionApproved = false, collectorEmptyOutputCause } = {}) {
  const collectorCause = typeof collectorEmptyOutputCause === "string" && Object.hasOwn(EMPTY_OUTPUT_CAUSES, collectorEmptyOutputCause) ? collectorEmptyOutputCause : undefined;
  const hasReportedReason = loadReportIncompleteMessages(items).some(message => message.reason !== collectorCause);
  const opening = collectorCause && !hasReportedReason ? "The workflow recorded a report_incomplete signal; task completion was not confirmed." : "Agent reported that it could not complete the task (report_incomplete).";
  const signalSource = collectorCause ? `Collector classification: ${collectorCause}.` : "Signal source: explicit agent report (not a collector fallback).";
  let summaryGuidance = "The report_incomplete signal had no usable reason.";
  if (secretRedactionFailed) {
    summaryGuidance = "The conclusion job summary was suppressed because secret redaction failed.";
  } else if (hasReportedReason) {
    summaryGuidance = detectionApproved ? "Check the conclusion job summary for the agent-declared, unverified reason, if available." : "The conclusion job summary withholds the agent-declared reason because detection did not approve it.";
  } else if (collectorCause) {
    summaryGuidance = "Check the conclusion job summary for runtime evidence, if available.";
  }
  const auditCommand = typeof runId === "number" && Number.isSafeInteger(runId) && runId > 0 ? `gh aw audit ${runId}` : "gh aw audit <run-id>";

  return `${opening} A successful agent job does not confirm task completion. ${signalSource} ${summaryGuidance} Inspect agent_output.json in the agent artifact or run ${auditCommand} for runtime evidence.`;
}

/**
 * Only fixed redactor diagnostics from the failed step's time window may be
 * published. Agent logs and arbitrary exception payloads are never excerpts.
 * @param {number} jobId
 * @param {{started_at?: string, completed_at?: string}} step
 * @returns {Promise<string>}
 */
async function getSecretRedactionError(jobId, step) {
  const unavailable = "Secret redaction failed; error details are unavailable. Inspect the Redact secrets in logs step in the linked run.";
  const start = Date.parse(step.started_at || "");
  const end = Date.parse(step.completed_at || "");
  if (!Number.isFinite(start)) return unavailable;
  if (!Number.isFinite(end)) return unavailable;
  if (!Number.isSafeInteger(jobId) || jobId <= 0 || end < start) return unavailable;
  try {
    const { data } = await github.rest.actions.downloadJobLogsForWorkflowRun({ ...context.repo, job_id: jobId });
    if (typeof data !== "string" && !(data instanceof ArrayBuffer) && !(data instanceof Uint8Array)) throw new TypeError("Unsupported job log response");
    const log = typeof data === "string" ? data : Buffer.from(data instanceof ArrayBuffer ? new Uint8Array(data) : data).toString("utf8");
    const summaries = new Set();
    for (const line of log.split(/\r?\n/)) {
      const record = line.match(/^(\d{4}-\d{2}-\d{2}T\S+Z) (?:##\[(?:error|warning)\])?(.+)$/);
      if (!record) continue;
      const timestamp = Date.parse(record[1]);
      if (!Number.isFinite(timestamp)) continue;
      // Actions step timestamps have second precision; include the final second.
      if (timestamp < start || timestamp >= end + 1000) continue;
      const message = record[2];
      const operation = message.match(
        /^(?:ERR_VALIDATION: Secret redaction failed: )?Secret redaction failed \(stage=(read|redact|write|replace|unlink), code=(EACCES|EPERM|ENOSPC|ENOENT|EBUSY|EIO|EROFS|EMFILE|ENFILE|EDQUOT|EISDIR|ENOTDIR|EXDEV|unknown)\)$/
      );
      const removal = message.match(/^(?:ERR_VALIDATION: Secret redaction failed: |AggregateError: )?(ERR_VALIDATION: (?:Failed to remove|Removed) artifact source after secret redaction failed) \(input_bytes=(\d{1,15}|unknown)\)$/);
      const maskCollection = message.match(/^(?:ERR_VALIDATION: Secret redaction failed: )?(ERR_VALIDATION: Removed artifact sources after runtime mask collection failed)$/);
      if (message === "ERR_VALIDATION: AWF resolved configuration was not collected safely") summaries.add(message);
      if (operation) summaries.add(`Secret redaction failed (stage=${operation[1]}, code=${operation[2]})`);
      if (removal) summaries.add(`${removal[1]} (input_bytes=${removal[2]})`);
      if (maskCollection) summaries.add(maskCollection[1]);
    }
    return [...summaries].slice(-6).join("\n") || unavailable;
  } catch {
    core.warning("Could not retrieve secret-redaction diagnostics; see the failed step in the linked run.");
    return unavailable;
  }
}

/**
 * Find the failed agent step using Actions metadata only, never agent-generated log text.
 * @param {{startupFailure?: boolean}} [options] - Select the first failed step only for a validated collector startup failure.
 * @returns {Promise<{failingStep: string, failedStepUrl?: string, agentConclusion?: string, attributionUnavailable?: string, hasNoJobs?: boolean, secretRedactionFailed?: boolean, stepError?: string, cancelledWithoutTimeout?: boolean, isTimedOut?: boolean, preAgentFailure?: boolean, checkoutRef?: string}>}
 */
async function getFailedAgentDiagnostics({ startupFailure = false } = {}) {
  let jobs;
  try {
    const { owner, repo } = context.repo;
    jobs = await github.paginate(github.rest.actions.listJobsForWorkflowRun, {
      owner,
      repo,
      run_id: context.runId,
      per_page: 100,
      filter: "latest",
    });
  } catch (error) {
    const status = error && typeof error === "object" && "status" in error ? error.status : undefined;
    const reason = status === 403 ? "The Actions jobs API denied access; ensure the conclusion job grants actions: read." : "The Actions jobs API request failed.";
    core.warning(reason);
    return { failingStep: "", attributionUnavailable: reason };
  }

  if (!Array.isArray(jobs)) {
    const reason = "The Actions jobs API returned invalid job metadata.";
    core.warning(reason);
    return { failingStep: "", attributionUnavailable: reason };
  }
  if (jobs.length === 0) {
    return { failingStep: "", hasNoJobs: true, attributionUnavailable: "The Actions jobs API returned no jobs for this run." };
  }
  const agentJob = jobs.find(job => job.name === "agent");
  if (!agentJob) {
    return {
      failingStep: "",
      attributionUnavailable: "The Actions jobs API returned no agent job.",
    };
  }
  const agentConclusion = ALLOWED_AGENT_CONCLUSIONS.has(agentJob.conclusion) ? agentJob.conclusion : "";
  if (!agentConclusion) {
    return { failingStep: "", attributionUnavailable: "The Actions jobs API returned an invalid agent job conclusion." };
  }
  let isCancelledTimeout = false;
  if (startupFailure && agentConclusion === "cancelled") {
    try {
      const checkRunId = Number(new URL(agentJob.check_run_url).pathname.match(/\/check-runs\/(\d+)$/)?.[1]);
      if (!Number.isSafeInteger(checkRunId) || checkRunId <= 0) throw new Error("Invalid agent check run URL");
      const annotations = await github.paginate(github.rest.checks.listAnnotations, {
        ...context.repo,
        check_run_id: checkRunId,
        per_page: 100,
      });
      if (!Array.isArray(annotations)) throw new Error("Invalid check annotations");
      isCancelledTimeout = annotations.some(annotation => annotation.annotation_level === "failure" && typeof annotation.message === "string" && /^The job has exceeded the maximum execution time of \d/.test(annotation.message));
      if (!isCancelledTimeout) return { failingStep: "", agentConclusion, cancelledWithoutTimeout: true };
    } catch {
      const reason = "Could not verify agent timeout annotations; preserving the startup failure. Ensure the conclusion job grants checks: read.";
      core.warning(reason);
      return { failingStep: "", agentConclusion, attributionUnavailable: reason };
    }
  }
  if (agentConclusion !== "failure" && agentConclusion !== "timed_out" && !isCancelledTimeout) {
    return { failingStep: "", agentConclusion };
  }
  const steps = agentJob.steps?.slice() || [];
  const setupBoundary = steps.findIndex(step => isGatewayStartupStep(step) || isExecuteAgentStep(step));
  let setupFailure;
  if (setupBoundary >= 0) {
    const boundaryStep = steps[setupBoundary];
    const executionSteps = steps.filter(isExecuteAgentStep);
    const boundaryFailed = ["skipped", "failure", "timed_out"].includes(boundaryStep.conclusion);
    const agentNeverRan = executionSteps.every(step => step.conclusion === "skipped");
    const boundaryIndicatesPreAgentFailure = startupFailure || boundaryStep.conclusion === "skipped" || executionSteps.some(step => step.conclusion === "skipped");
    if (boundaryFailed && boundaryIndicatesPreAgentFailure && agentNeverRan) {
      const setupStepsEnd = isGatewayStartupStep(boundaryStep) ? setupBoundary + 1 : setupBoundary;
      setupFailure = steps.slice(0, setupStepsEnd).find(step => isFailedStep(step) && isSetupFailureStep(step));
    }
  }
  if (!startupFailure) steps?.reverse();
  const redactionStep = steps?.find(step => step.name === "Redact secrets in logs" && isFailedStep(step));
  // Failed redaction blocks safe diagnostics even after an agent crash; startup keeps priority.
  const failedStep = (!startupFailure && redactionStep) || setupFailure || steps?.find(step => (isFailedStep(step) || (isCancelledTimeout && step.conclusion === "cancelled")) && typeof step.name === "string");
  if (!failedStep) {
    return { failingStep: "", agentConclusion, ...(isCancelledTimeout ? { isTimedOut: true } : {}), attributionUnavailable: "The failed agent job had no failed step metadata." };
  }

  const failingStep = sanitizeContent(failedStep.name, 200).replace(/\s+/g, " ").trim();
  if (!failingStep) {
    return { failingStep: "", agentConclusion, attributionUnavailable: "The failed agent job had no valid failed step name." };
  }
  return {
    failingStep,
    ...(/^[1-9]\d*$/.test(String(agentJob.id)) && /^[1-9]\d*$/.test(String(failedStep.number))
      ? { failedStepUrl: `${process.env.GITHUB_SERVER_URL || "https://github.com"}/${context.repo.owner}/${context.repo.repo}/actions/runs/${context.runId}/job/${agentJob.id}#step:${failedStep.number}:1` }
      : {}),
    agentConclusion,
    ...(failedStep === setupFailure ? { preAgentFailure: true } : {}),
    ...(failedStep === setupFailure && failedStep.name === "Checkout repository (gh-aw default)" && process.env.GH_AW_DEFAULT_CHECKOUT_USES_TRIGGER_REF === "true" && /^refs\/pull\/[1-9]\d*\/merge$/.test(context.ref || "")
      ? { checkoutRef: context.ref }
      : {}),
    ...(isCancelledTimeout ? { isTimedOut: true } : {}),
    ...(failedStep === redactionStep ? { secretRedactionFailed: true, stepError: await getSecretRedactionError(agentJob.id, redactionStep) } : {}),
  };
}

/**
 * Add step-level context to generic agent and infrastructure failures.
 * @param {{failureCategories: string[], failingStep: string, agentConclusion?: string, attributionUnavailable?: string, stepError?: string, engineFailureContext: ReportBlock[], checkoutError?: string, items?: Array<any>, preAgentFailure?: boolean, checkoutRef?: string}} options
 * @returns {ReportBlock[]}
 */
function buildFailureDiagnosticsContext({
  failureCategories,
  failingStep,
  agentConclusion = "",
  attributionUnavailable = "",
  stepError = "",
  engineFailureContext,
  checkoutError = "",
  items = [],
  preAgentFailure = false,
  checkoutRef = "",
}) {
  const checkoutContext = checkoutError
    ? [
        nodes.heading("Runtime Checkout Rejected"),
        nodes.paragraph([nodes.code(checkoutError)]),
        nodes.paragraph([
          nodes.text("The checkout job failed before creating the selected checkouts. Update the explicit repository list or its "),
          nodes.code("allowed-repos"),
          nodes.text(" policy; public workflows cannot check out private or internal repositories."),
        ]),
      ]
    : [];
  const infrastructureMessages = items.filter(item => item?.type === "report_incomplete" && item.reason === "infrastructure_error");
  const isGenericFailure =
    preAgentFailure || Boolean(stepError) || failureCategories.includes("agent_failure") || failureCategories.includes("engine_driver_failure") || failureCategories.includes("agent_startup_failure") || infrastructureMessages.length > 0;
  const hasModelEndpointMismatch = failureCategories.includes("model_endpoint_mismatch");
  if (!isGenericFailure && !hasModelEndpointMismatch) {
    return checkoutContext;
  }

  const context = [...checkoutContext, nodes.heading("Failure Diagnostics")];
  /** @type {ReportInline[]} */
  const metadata = [nodes.strong([nodes.text("Agent job:")]), nodes.text(" "), nodes.code("agent"), { type: "hard_break" }];
  if (agentConclusion) {
    const validatedConclusion = ALLOWED_AGENT_CONCLUSIONS.has(agentConclusion) ? agentConclusion : "unknown";
    metadata.push(nodes.strong([nodes.text("Agent job conclusion:")]), nodes.text(" "), nodes.code(validatedConclusion), { type: "hard_break" });
  } else if (attributionUnavailable) {
    const rawConclusion = process.env.GH_AW_AGENT_CONCLUSION || "";
    const conclusion = ALLOWED_AGENT_CONCLUSIONS.has(rawConclusion) ? rawConclusion : "unknown";
    metadata.push(nodes.strong([nodes.text("Agent job conclusion:")]), nodes.text(" "), nodes.code(conclusion), nodes.text(" (from workflow dependency results)"), { type: "hard_break" });
  }
  if (failingStep) {
    metadata.push(nodes.strong([nodes.text("Failing step:")]), nodes.text(" "), nodes.code(failingStep));
  } else if (attributionUnavailable) {
    metadata.push(nodes.strong([nodes.text("Failing step:")]), nodes.text(" Unavailable"));
  }
  context.push(nodes.paragraph(metadata));
  if (preAgentFailure) {
    context.push(nodes.paragraph([nodes.strong([nodes.text("Pre-agent setup failure:")]), nodes.text(" The agent did not start. Inspect the failing setup step in the linked run.")]));
    if (checkoutRef) {
      context.push(
        nodes.paragraph([nodes.text("Requested pull-request merge ref: "), nodes.code(checkoutRef), nodes.text(". Verify that this ref is still available and the pull request is mergeable; checkout did not fall back to the head branch.")])
      );
    }
  }
  if (stepError) {
    context.push(...renderErrorDetails(stepError));
  } else if (engineFailureContext.length) {
    context.push(...engineFailureContext);
  } else if (hasModelEndpointMismatch) {
    context.push(nodes.paragraph([nodes.text("The model/endpoint mismatch above is the classified cause.")]));
  } else if (checkoutError) {
    context.push(nodes.paragraph([nodes.text("Runtime checkout validation above is the failure cause.")]));
  } else {
    context.push(nodes.paragraph([nodes.text("No additional engine error was captured. Check the reported failure signals and linked run for details.")]));
  }
  if (attributionUnavailable) {
    context.push(nodes.details("Why step details are unavailable", [nodes.paragraph([nodes.text(attributionUnavailable)])]));
  }
  context.push(nodes.paragraph([{ type: "emphasis", children: [nodes.text("Only runtime metadata is shown; agent-generated text is excluded.")], agentTainted: false }]));

  return context;
}

/**
 * Build a context string with a frontmatter hint when the agent timed out.
 * @param {boolean} isTimedOut - Whether the agent job timed out
 * @param {string} timeoutMinutes - Current timeout value in minutes (e.g. "20")
 * @returns {ReportBlock[]}
 */
function buildTimeoutContext(isTimedOut, timeoutMinutes) {
  if (!isTimedOut) {
    return [];
  }

  const currentMinutes = parseInt(timeoutMinutes || "20", 10);
  const suggestedMinutes = currentMinutes + 10;

  const templatePath = getPromptPath("agent_timeout.md");
  return nodes.fragment(fs.readFileSync(templatePath, "utf8"), { current_minutes: currentMinutes, suggested_minutes: suggestedMinutes });
}

/**
 * Determine whether engine-failure context should be included.
 * Timeout outcomes should rely on dedicated timeout messaging instead.
 * @param {string} agentConclusion
 * @param {boolean} hasToolDenialsExceeded
 * @param {boolean} isTimedOut
 * @param {boolean} hasMissingModelPricingError
 * @param {boolean} hasShellExpansionGuardRejected
 * @param {boolean} hasTerminalOutputFailure
 * @returns {boolean}
 */
function shouldBuildEngineFailureContext(agentConclusion, hasToolDenialsExceeded, isTimedOut, hasMissingModelPricingError = false, hasShellExpansionGuardRejected = false, hasTerminalOutputFailure = false) {
  return agentConclusion === "failure" && !hasToolDenialsExceeded && !isTimedOut && !hasMissingModelPricingError && !hasShellExpansionGuardRejected && !hasTerminalOutputFailure;
}

/**
 * Determine whether issue create/update failed due to token permission limits.
 * @param {unknown} error
 * @returns {boolean}
 */
function isIssueWritePermissionError(error) {
  /** @type {{status?: unknown} | null} */
  const typedError = error && typeof error === "object" ? error : null;
  const status = Number(typedError?.status);
  const message = getErrorMessage(error).toLowerCase();
  return status === 403 && (message.includes("resource not accessible by integration") || message.includes("resource not accessible by personal access token") || message.includes("insufficient permissions"));
}

/**
 * Publish the failure issue as step outputs so later conclusion steps can act on it.
 * @param {{number: number, html_url: string}} issue
 * @returns {void}
 */
function setFailureIssueOutputs(issue) {
  core.setOutput("failure_issue_number", String(issue.number));
  core.setOutput("failure_issue_url", issue.html_url);
}

/**
 * Build a context string when the Copilot CLI failed due to the token lacking inference access.
 * @param {boolean} hasInferenceAccessError - Whether an inference access error was detected
 * @returns {ReportBlock[]}
 */
function buildInferenceAccessErrorContext(hasInferenceAccessError) {
  if (!hasInferenceAccessError) {
    return [];
  }

  const templatePath = getPromptPath("inference_access_error.md");
  let template;
  try {
    template = fs.readFileSync(templatePath, "utf8");
  } catch (err) {
    throw new Error(`Failed to read file ${templatePath}: ${getErrorMessage(err)}`, { cause: err });
  }
  return nodes.fragment(template);
}

/**
 * Build remediation for Copilot failures caused by unavailable organization billing.
 * @param {boolean} hasCopilotOrgBillingError
 * @returns {ReportBlock[]}
 */
function buildCopilotOrgBillingErrorContext(hasCopilotOrgBillingError) {
  if (!hasCopilotOrgBillingError) {
    return [];
  }

  return renderPromptTemplate("copilot_org_billing_error.md");
}

/**
 * Build remediation for a Copilot CLI "No such agent" startup failure, including a rendering
 * of the agent identifier that was requested, the agents Copilot reported as available, and
 * the filesystem diagnostics recorded at plugin-install time (if any).
 * @param {CopilotAgentNotFoundDetection|null} detection
 * @returns {ReportBlock[]}
 */
function buildCopilotAgentNotFoundContext(detection) {
  if (!detection) {
    return [];
  }

  const requestedAgent = sanitizeContent(detection.requestedAgent, COPILOT_AGENT_NOT_FOUND_AGENT_MAX_LENGTH);
  /** @type {ReportInline[]} */
  const availableAgents = [];
  for (const agent of detection.availableAgents) {
    if (availableAgents.length) availableAgents.push(nodes.text(", "));
    availableAgents.push(nodes.code(sanitizeContent(agent, COPILOT_AGENT_NOT_FOUND_AGENT_MAX_LENGTH)));
  }
  if (!availableAgents.length) availableAgents.push({ type: "emphasis", children: [nodes.text("(none — Copilot CLI discovered no loadable agents)")], agentTainted: false });
  const diagnosticsLog = readPluginDiagnosticsLog();
  const pluginDiagnostics = diagnosticsLog ? renderPluginDiagnosticsDetails(diagnosticsLog) : [];
  return renderPromptTemplate("copilot_agent_not_found.md", {
    requested_agent: requestedAgent,
    available_agents: { type: "inline_slot", children: availableAgents },
    plugin_diagnostics: pluginDiagnostics,
  });
}

/**
 * Render sanitized plugin diagnostics inside a code fence that cannot be closed by the log.
 * @param {string} diagnosticsLog
 * @returns {ReportBlock[]}
 */
function renderPluginDiagnosticsDetails(diagnosticsLog) {
  const sanitizedDiagnostics = sanitizeContent(diagnosticsLog, { maxLength: PLUGIN_DIAGNOSTICS_MAX_LENGTH });
  return [nodes.details("Plugin installation diagnostics", [nodes.codeBlock(sanitizedDiagnostics, "")])];
}

/**
 * Render error diagnostics as literal text with progressive disclosure.
 * @param {string} diagnostics
 * @param {string[]} [maskedValues]
 * @returns {ReportBlock[]}
 */
function renderErrorDetails(diagnostics, maskedValues = []) {
  const sanitized = redactAndBoundDiagnostics(diagnostics, { maskedValues });
  return [nodes.details("Error details:", [nodes.codeBlock(sanitized)])];
}

/**
 * Build a context string when MCP servers were blocked by enterprise/organization policy.
 * This is a persistent configuration error — retrying will not help.
 * @param {boolean} hasMCPPolicyError - Whether an MCP policy error was detected
 * @returns {ReportBlock[]}
 */
function buildMCPPolicyErrorContext(hasMCPPolicyError) {
  if (!hasMCPPolicyError) {
    return [];
  }

  return renderPromptTemplate("mcp_policy_error.md");
}

/**
 * Build a context string when the requested model is not supported for the subscription tier.
 * This is a persistent configuration error — retrying will not help.
 * @param {boolean} hasModelNotSupportedError - Whether a model-not-supported error was detected
 * @returns {ReportBlock[]}
 */
function buildModelNotSupportedErrorContext(hasModelNotSupportedError) {
  if (!hasModelNotSupportedError) {
    return [];
  }

  return renderPromptTemplate("model_not_supported_error.md");
}

/**
 * Build a context string when the agentic engine returned a generic HTTP 400 Bad Request response.
 * @param {boolean} hasHTTP400ResponseError - Whether a generic HTTP 400 response error was detected
 * @returns {ReportBlock[]}
 */
function buildHTTP400ResponseErrorContext(hasHTTP400ResponseError) {
  if (!hasHTTP400ResponseError) {
    return [];
  }

  return renderPromptTemplate("http_400_response_error.md");
}

/**
 * Builds the unknown_model_ai_credits failure context block for templates.
 * @param {boolean} hasUnknownModelAICreditsError
 * @returns {ReportBlock[]}
 */
function buildUnknownModelAICreditsContext(hasUnknownModelAICreditsError) {
  if (!hasUnknownModelAICreditsError) {
    return [];
  }

  return renderPromptTemplate("unknown_model_ai_credits.md");
}

/**
 * Fetch the models.dev pricing catalog and look up per-million-token pricing for a model.
 * Returns null when the catalog is unavailable, the model is not found, or pricing is missing.
 * @param {string} modelName - The model name to look up (e.g. "claude-opus-5")
 * @param {string} [providerName] - Preferred provider key (e.g. "anthropic")
 * @returns {Promise<{input: number, output: number, cacheRead?: number, cacheWrite?: number}|null>}
 */
async function fetchModelPricingFromModelsDev(modelName, providerName = "") {
  if (!modelName) return null;
  const url = "https://models.dev/catalog.json";
  const normalizedModel = modelName.toLowerCase().replace(/[._]/g, "-");
  const normalizedProvider = (providerName || "").trim().toLowerCase();
  const MAX_MODELS_DEV_RESPONSE_BYTES = 2 * 1024 * 1024;
  /** @type {string} */
  const rawJson = await new Promise((resolve, reject) => {
    const req = https.get(url, res => {
      if (res.statusCode !== 200) {
        res.resume();
        reject(new Error(`models.dev returned HTTP ${res.statusCode}`));
        return;
      }
      let receivedBytes = 0;
      const chunks = [];
      res.on("data", chunk => {
        receivedBytes += chunk.length;
        if (receivedBytes > MAX_MODELS_DEV_RESPONSE_BYTES) {
          req.destroy(new Error(`models.dev response exceeded ${MAX_MODELS_DEV_RESPONSE_BYTES} bytes`));
          return;
        }
        chunks.push(chunk);
      });
      res.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
      res.on("error", reject);
    });
    const hardDeadline = setTimeout(() => req.destroy(new Error("models.dev request timed out")), 5000);
    req.on("close", () => clearTimeout(hardDeadline));
    req.on("error", reject);
  });

  /** @type {any} */
  let catalog;
  try {
    catalog = JSON.parse(rawJson);
  } catch {
    throw new Error("models.dev returned non-JSON response");
  }
  const providers = catalog?.providers ?? {};

  const providerEntries = Object.entries(providers);
  const lookupOrder = normalizedProvider
    ? [...providerEntries.filter(([provider]) => provider.toLowerCase() === normalizedProvider), ...providerEntries.filter(([provider]) => provider.toLowerCase() !== normalizedProvider)]
    : providerEntries;

  for (const [, providerData] of lookupOrder) {
    const models = /** @type {any} */ providerData?.models ?? {};
    for (const [mName, mData] of Object.entries(models)) {
      const normalized = mName.toLowerCase().replace(/[._]/g, "-");
      if (normalized === normalizedModel) {
        const cost = /** @type {any} */ mData?.cost ?? {};
        const inputPerMillion = typeof cost.input === "number" ? cost.input : null;
        const outputPerMillion = typeof cost.output === "number" ? cost.output : null;
        if (inputPerMillion === null || outputPerMillion === null) return null;
        /** @type {{input: number, output: number, cacheRead?: number, cacheWrite?: number}} */
        const result = { input: inputPerMillion, output: outputPerMillion };
        if (typeof cost.cache_read === "number") result.cacheRead = cost.cache_read;
        if (typeof cost.cache_write === "number") result.cacheWrite = cost.cache_write;
        return result;
      }
    }
  }
  return null;
}

/**
 * Format a per-million-token price as a YAML-safe per-token scientific notation string.
 * @param {number} perMillionTokens
 * @returns {string}
 */
function formatPerTokenPrice(perMillionTokens) {
  const perToken = perMillionTokens / 1_000_000;
  return perToken.toExponential().replace(/e\+?(-?)0*(\d+)$/, "e$1$2");
}

/**
 * Infer the frontmatter provider key from the engine ID.
 * @param {string} engineId
 * @returns {string}
 */
function inferProviderKeyFromEngineId(engineId) {
  switch ((engineId || "").toLowerCase()) {
    case "claude":
      return "anthropic";
    case "codex":
      return "openai";
    case "copilot":
      return "github-copilot";
    default:
      return "github-copilot";
  }
}

/**
 * @param {string} value
 * @returns {string}
 */
function quoteYAMLKey(value) {
  return `'${String(value).replace(/'/g, "''")}'`;
}

/**
 * Build a literal frontmatter YAML pricing block for the missing model.
 * Returns null when pricing data is unavailable.
 * @param {string} modelName
 * @param {string} engineId
 * @param {{input: number, output: number, cacheRead?: number, cacheWrite?: number}|null} pricing Per-million-token values from models.dev
 * @returns {ReportBlock|null}
 */
function buildModelPricingFrontmatterBlock(modelName, engineId, pricing, isPlaceholderPricing = false) {
  if (!modelName || !pricing) return null;
  const provider = inferProviderKeyFromEngineId(engineId);
  const inputStr = formatPerTokenPrice(pricing.input);
  const outputStr = formatPerTokenPrice(pricing.output);
  const quotedModelName = quoteYAMLKey(modelName);
  let costBlock = "";
  if (isPlaceholderPricing) {
    costBlock += "            # Placeholder values — replace with actual pricing for this model\n";
  }
  costBlock += `            input: "${inputStr}"      # $${pricing.input.toFixed(2)} per million input tokens\n`;
  costBlock += `            output: "${outputStr}"     # $${pricing.output.toFixed(2)} per million output tokens\n`;
  if (pricing.cacheRead !== undefined) {
    costBlock += `            cache_read: "${formatPerTokenPrice(pricing.cacheRead)}"  # $${pricing.cacheRead.toFixed(2)} per million cache-read tokens\n`;
  }
  if (pricing.cacheWrite !== undefined) {
    costBlock += `            cache_write: "${formatPerTokenPrice(pricing.cacheWrite)}" # $${pricing.cacheWrite.toFixed(2)} per million cache-write tokens\n`;
  }
  return nodes.codeBlock(
    `models:
  providers:
    ${provider}:
      models:
        ${quotedModelName}:
          cost:
${costBlock.trimEnd()}`,
    "yaml"
  );
}

/**
 * Compatibility renderer; failure publishers retain the pricing block until publication.
 * @param {string} modelName
 * @param {string} engineId
 * @param {{input: number, output: number, cacheRead?: number, cacheWrite?: number}|null} pricing
 * @returns {string|null}
 */
function buildModelPricingFrontmatterSnippet(modelName, engineId, pricing, isPlaceholderPricing = false) {
  const block = buildModelPricingFrontmatterBlock(modelName, engineId, pricing, isPlaceholderPricing);
  return block ? renderReport({ type: "report", title: "Model pricing", children: [block], agentTainted: false }).body.trimEnd() : null;
}

/**
 * Builds the missing_model_pricing failure context block for templates.
 * Fetches current pricing from models.dev and includes a ready-to-use frontmatter snippet.
 * @param {boolean} hasMissingModelPricingError
 * @param {string} modelName
 * @param {string} engineId
 * @returns {Promise<ReportBlock[]>}
 */
async function buildMissingModelPricingContext(hasMissingModelPricingError, modelName, engineId) {
  if (!hasMissingModelPricingError) {
    return [];
  }

  const resolvedModelName = modelName || "unknown";
  let pricingSnippet = buildModelPricingFrontmatterBlock(resolvedModelName, engineId, { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 }, true);
  if (modelName) {
    try {
      const pricing = await fetchModelPricingFromModelsDev(modelName, inferProviderKeyFromEngineId(engineId));
      if (pricing) {
        const snippet = buildModelPricingFrontmatterBlock(resolvedModelName, engineId, pricing);
        if (snippet) {
          pricingSnippet = snippet;
        }
      }
    } catch (err) {
      core.info(`Could not fetch pricing from models.dev for model "${modelName}": ${getErrorMessage(err)}`);
    }
  }

  return renderPromptTemplate("missing_model_pricing.md", {
    model_name: resolvedModelName,
    model_name_yaml_key: quoteYAMLKey(resolvedModelName),
    pricing_snippet: pricingSnippet ? [pricingSnippet] : [],
    has_pricing_snippet: pricingSnippet ? "true" : "",
  });
}

/**
 * Detect HTTP 429/rate-limit engine failures in text payloads.
 * @param {string} content
 * @returns {boolean}
 */
function hasEngineRateLimit429Signal(content) {
  if (!content) {
    return false;
  }
  return ENGINE_RATE_LIMIT_429_RE.test(content);
}

/**
 * Detect max-runs guardrail failures in text payloads.
 * Returns true when content includes either the `max_runs_exceeded` error type
 * or the "Maximum LLM invocations exceeded" message fragment.
 * @param {string|null|undefined} content
 * @returns {boolean}
 */
function hasEngineMaxRunsExceededSignal(content) {
  if (!content) {
    return false;
  }
  return ENGINE_MAX_RUNS_EXCEEDED_RE.test(content);
}

/**
 * Detect HTTP 429/rate-limit engine failures from OTLP JSONL mirror payloads.
 * @param {string} [otelJsonlPathOverride]
 * @returns {boolean}
 */
function hasEngineRateLimit429InOTELMirror(otelJsonlPathOverride) {
  const otelJsonlPath = otelJsonlPathOverride || process.env.GH_AW_OTEL_JSONL_PATH || DEFAULT_OTEL_JSONL_PATH;
  try {
    if (!fs.existsSync(otelJsonlPath)) {
      return false;
    }
    const content = fs.readFileSync(otelJsonlPath, "utf8");
    return hasEngineRateLimit429Signal(content);
  } catch {
    return false;
  }
}

/**
 * Build dedicated context for engine 429/rate-limit failures.
 * @param {string} engineLabel
 * @returns {ReportBlock[]}
 */
function buildEngineRateLimit429Context(engineLabel) {
  const normalizedEngineLabel = engineLabel.trim() || "AI";
  return renderPromptTemplate("engine_rate_limit_429.md", { engine_label: normalizedEngineLabel });
}

/**
 * Build dedicated context for max-runs guardrail failures.
 * Renders the max-runs-exceeded prompt template with the active engine label.
 * @param {string} [engineLabel]
 * @returns {ReportBlock[]}
 */
function buildEngineMaxRunsExceededContext(engineLabel) {
  const normalizedEngineLabel = (typeof engineLabel === "string" ? engineLabel : "").trim() || "AI";
  return renderPromptTemplate("engine_max_runs_exceeded.md", { engine_label: normalizedEngineLabel });
}

/**
 * Detect max consecutive cache misses failures in text payloads.
 * Returns true when content includes either the `max_cache_misses_exceeded` error type
 * or the "Maximum consecutive cache misses exceeded" message fragment.
 * Uses the shared MAX_CACHE_MISSES_EXCEEDED_PATTERN from detect_agent_errors for
 * consistency with the unified detection mechanism.
 * @param {string|null|undefined} content
 * @returns {boolean}
 */
function hasEngineMaxCacheMissesExceededSignal(content) {
  if (!content) {
    return false;
  }
  return MAX_CACHE_MISSES_EXCEEDED_PATTERN.test(content);
}

/**
 * Detect sandbox shell-expansion guard rejections in text payloads.
 * @param {string|null|undefined} content
 * @returns {boolean}
 */
function hasShellExpansionGuardRejectedSignal(content) {
  if (!content) {
    return false;
  }
  return SHELL_EXPANSION_GUARD_REJECTED_PATTERN.test(content);
}

/**
 * Build dedicated context for sandbox shell-expansion guard rejections.
 * @param {boolean} hasShellExpansionGuardRejected
 * @returns {ReportBlock[]}
 */
function buildShellExpansionGuardRejectedContext(hasShellExpansionGuardRejected) {
  if (!hasShellExpansionGuardRejected) {
    return [];
  }
  return renderPromptTemplate("shell_expansion_guard_rejected.md");
}

/**
 * Build dedicated context for max consecutive cache misses failures.
 * Renders the max-cache-misses-exceeded prompt template with the active engine label.
 * @param {string} [engineLabel]
 * @returns {ReportBlock[]}
 */
function buildEngineMaxCacheMissesExceededContext(engineLabel) {
  const normalizedEngineLabel = (typeof engineLabel === "string" ? engineLabel : "").trim() || "AI";
  return renderPromptTemplate("max_cache_misses_exceeded.md", { engine_label: normalizedEngineLabel });
}

/**
 * Read and render token usage from token-usage.jsonl for inclusion in the AIC computation table.
 * Returns null gracefully when files are absent, empty, or unparseable.
 * @returns {{ markdown: string, modelNames: string[] } | null} Pre-rendered per-model markdown table data, or null
 */
function readTokenUsageMarkdown() {
  try {
    const readablePaths = getTokenUsagePaths().filter(p => {
      try {
        return fs.existsSync(p) && fs.statSync(p).size > 0;
      } catch {
        return false;
      }
    });
    if (readablePaths.length === 0) return null;
    const content = readDedupedTokenUsage(readablePaths);
    if (!content.trim()) return null;
    const tokenSummary = parseTokenUsageJsonl(content);
    if (!tokenSummary) return null;
    const markdown = generateTokenUsageSummary(tokenSummary);
    if (!markdown) return null;
    const modelNames = Array.from(new Set((tokenSummary.entries || []).map(entry => entry.model).filter(Boolean)));
    return { markdown, modelNames };
  } catch {
    return null;
  }
}

/**
 * Build a context string when AI credits budget exhaustion/rate-limit is detected from gateway logs.
 * @param {boolean} hasAICreditsRateLimitError
 * @param {string} aiCredits
 * @param {string} maxAICredits
 * @param {string} runUrl
 * @param {boolean} [isBudgetExceeded] - true when the agent exceeded the configured max-ai-credits budget; false when the 429 was a throughput throttle
 * @returns {ReportBlock[]}
 */
function buildAICreditsRateLimitErrorContext(hasAICreditsRateLimitError, aiCredits, maxAICredits, runUrl, isBudgetExceeded = false) {
  if (!hasAICreditsRateLimitError) {
    return [];
  }

  const numericAICredits = Number(aiCredits);
  const numericMaxAICredits = Number(maxAICredits);
  const formattedAICredits = Number.isFinite(numericAICredits) && numericAICredits > 0 ? formatAIC(numericAICredits) : "";
  const formattedMaxAICredits = Number.isFinite(numericMaxAICredits) && numericMaxAICredits > 0 ? formatAIC(numericMaxAICredits) : "";
  const overage = Number.isFinite(numericAICredits) && Number.isFinite(numericMaxAICredits) && numericAICredits > numericMaxAICredits ? numericAICredits - numericMaxAICredits : NaN;
  const formattedOverage = Number.isFinite(overage) && overage > 0 ? formatAIC(overage) : "";

  // Build inline metrics summary (no table, no run URL)
  /** @type {ReportInline[]} */
  const metricsSummary = [];
  if (formattedAICredits && formattedMaxAICredits) {
    metricsSummary.push(nodes.text(" Used "), nodes.code(formattedAICredits), nodes.text(" of "), nodes.code(formattedMaxAICredits), nodes.text(" max"));
    if (formattedOverage) {
      metricsSummary.push(nodes.text(" (over by "), nodes.code(formattedOverage), nodes.text(")"));
    }
    metricsSummary.push(nodes.text("."));
  } else if (formattedAICredits) {
    metricsSummary.push(nodes.text(" Used "), nodes.code(formattedAICredits), nodes.text("."));
  }

  // Use the budget-exceeded template when the agent exhausted its configured limit;
  // use the throughput-throttle template when the 429 arrived before the budget was spent.
  const templateName = isBudgetExceeded ? "ai_credits_rate_limit_error.md" : "ai_credits_rate_limit_throttle.md";
  let templatePath = "";
  try {
    templatePath = getPromptPath(templateName);
  } catch (error) {
    throw new Error(`failed to resolve template path for ${templateName} (${getErrorMessage(error)}); ensure RUNNER_TEMP or GH_AW_PROMPTS_DIR is set and the template file exists`, { cause: error });
  }

  let suggestedCredits;
  if (isBudgetExceeded) {
    // Suggest a new limit: 2x current max, or 2x actual usage if max is unknown, or a reasonable default.
    const baseForSuggestion = Number.isFinite(numericMaxAICredits) && numericMaxAICredits > 0 ? numericMaxAICredits : Number.isFinite(numericAICredits) && numericAICredits > 0 ? numericAICredits : 0;
    suggestedCredits = baseForSuggestion > 0 ? Math.ceil(baseForSuggestion * 2) : 2000;
  }

  try {
    return nodes.fragment(fs.readFileSync(templatePath, "utf8"), {
      metrics_summary: { type: "inline_slot", children: metricsSummary },
      suggested_credits: suggestedCredits,
    });
  } catch (error) {
    throw new Error(`failed to render template at ${templatePath}: ${getErrorMessage(error)}; verify template syntax and required placeholders: metrics_summary, suggested_credits`, { cause: error });
  }
}

/**
 * Build a context string when a GitHub App token minting step failed.
 * @param {boolean} hasAppTokenMintingFailed - Whether any GitHub App token minting step failed
 * @returns {ReportBlock[]}
 */
function buildAppTokenMintingFailedContext(hasAppTokenMintingFailed) {
  if (!hasAppTokenMintingFailed) {
    return [];
  }

  const templatePath = "/opt/gh-aw/prompts/app_token_minting_failed.md";
  return nodes.fragment(fs.readFileSync(templatePath, "utf8"));
}

/**
 * Build a context string when the lockdown check step failed in the activation job.
 * @param {boolean} hasLockdownCheckFailed - Whether the lockdown check failed
 * @returns {ReportBlock[]}
 */
function buildLockdownCheckFailedContext(hasLockdownCheckFailed) {
  if (!hasLockdownCheckFailed) {
    return [];
  }

  const templatePath = getPromptPath("lockdown_check_failed.md");
  let template;
  try {
    template = fs.readFileSync(templatePath, "utf8");
  } catch (err) {
    throw new Error(`Failed to read file ${templatePath}: ${getErrorMessage(err)}`, { cause: err });
  }
  return nodes.fragment(template);
}

/**
 * Build a context string when the OAuth token check step detected an OAuth token (gho_...)
 * in the activation job. OAuth tokens are not suitable for automation and must be replaced
 * with fine-grained Personal Access Tokens.
 * @param {boolean} hasOAuthTokenCheckFailed - Whether an OAuth token was detected
 * @param {string} runUrl - The workflow run URL for reference in the message
 * @returns {ReportBlock[]}
 */
function buildOAuthTokenCheckFailedContext(hasOAuthTokenCheckFailed, runUrl) {
  if (!hasOAuthTokenCheckFailed) {
    return [];
  }

  const templatePath = getPromptPath("oauth_token_check_failed.md");
  let template;
  try {
    template = fs.readFileSync(templatePath, "utf8");
  } catch (err) {
    throw new Error(`Failed to read file ${templatePath}: ${getErrorMessage(err)}`, { cause: err });
  }
  return nodes.fragment(template, { run_url: runUrl });
}

/**
 * Build a context string when the frontmatter hash (stale lock file) check failed in the
 * activation job. This surfaces remediation guidance — including how to disable the check —
 * directly in the failure issue / comment.
 * @param {boolean} hasStaleLockFileFailed - Whether the stale lock file check failed
 * @returns {ReportBlock[]}
 */
function buildStaleLockFileFailedContext(hasStaleLockFileFailed) {
  if (!hasStaleLockFileFailed) {
    return [];
  }

  const templatePath = getPromptPath("stale_lock_file_failed.md");
  let template;
  try {
    template = fs.readFileSync(templatePath, "utf8");
  } catch (err) {
    throw new Error(`Failed to read file ${templatePath}: ${getErrorMessage(err)}`, { cause: err });
  }
  return nodes.fragment(template);
}

/**
 * Build a context string when the activation job failed without a named guardrail failure.
 * @param {boolean} hasActivationFailure - Whether activation failed before the agent started
 * @param {string} runUrl - The workflow run URL for reference
 * @returns {ReportBlock[]}
 */
function buildActivationFailedContext(hasActivationFailure, runUrl) {
  if (!hasActivationFailure) {
    return [];
  }

  const templatePath = getPromptPath("activation_failed.md");
  let template;
  try {
    template = fs.readFileSync(templatePath, "utf8");
  } catch (err) {
    throw new Error(`Failed to read file ${templatePath}: ${getErrorMessage(err)}`, { cause: err });
  }
  return nodes.fragment(template, { run_url: runUrl });
}

/**
 * Build a context string when the 24-hour per-workflow AIC guardrail prevented the agent from
 * starting in the activation job.
 * @param {boolean} hasDailyAICExceeded - Whether the daily workflow quota was exceeded
 * @param {string} totalAIC - Aggregated AIC usage across the last 24 hours
 * @param {string} threshold - Configured daily workflow threshold
 * @returns {ReportBlock[]}
 */
function buildDailyAICExceededContext(hasDailyAICExceeded, totalAIC, threshold, estimatedAIC = "") {
  if (!hasDailyAICExceeded) {
    return [];
  }

  const templatePath = getPromptPath("daily_workflow_aic_exceeded.md");
  const formattedTotalAIC = formatAICCredits(totalAIC);
  const formattedThreshold = formatAICCredits(threshold);
  const total = Number(totalAIC);
  const estimated = Number(estimatedAIC);
  const hasBreakdown = estimatedAIC !== "" && Number.isFinite(total) && Number.isFinite(estimated) && estimated >= 0 && estimated <= total;
  const estimateGuidance = !hasBreakdown
    ? "The accounting breakdown is unavailable for this run. The agent will resume when the guardrail total falls below the threshold."
    : estimated > 0
      ? "Estimated credits represent conservative per-run maximums where accounting is unavailable, not confirmed consumption. Subsequent scans retry unresolved accounting and replace estimates if recorded usage becomes available. Otherwise, these estimates stop counting when the affected runs leave the rolling 24-hour window."
      : "The agent will resume automatically once the rolling 24-hour total falls below the threshold. No action is required if the current limit is appropriate for your usage.";
  return nodes.fragment(fs.readFileSync(templatePath, "utf8"), {
    total_aic: formattedTotalAIC || "unknown",
    recorded_aic: hasBreakdown ? formatAICCredits(total - estimated) || "0" : "unknown",
    estimated_aic: hasBreakdown ? formatAICCredits(estimated) || "0" : "unknown",
    threshold: formattedThreshold || "unknown",
    estimate_guidance: estimateGuidance,
  });
}

/**
 * Pick actionable guidance for a daily AIC guardrail failure based on its status
 * and, for transient failures, whether the underlying reason is a missing/invalid
 * prior-run accounting record (as opposed to a generic API/network failure).
 * @param {string} status
 * @param {string} error
 * @returns {string}
 */
function buildDailyAICGuardrailGuidance(status, error) {
  if (status === "structural_error") {
    return "This is caused by an access or configuration problem, such as an insufficient token permission, a missing or renamed workflow, or a repository the guardrail cannot read. Fix the underlying access or configuration issue, then rerun the workflow.";
  }
  const isAccountingFailure = /missing accounting|cannot prove complete billable-component coverage|ambiguous daily aic component jobs|does not cover the .* component attempt|cannot verify the .* producer artifact/i.test(error);
  if (isAccountingFailure) {
    return "This means a billable component in a prior run completed without leaving a valid accounting record. Inspect the affected prior run and its component logs. Once that run leaves the rolling 24-hour window, the guardrail can evaluate the remaining runs normally.";
  }
  return "This is typically a transient GitHub API failure, such as a network error or rate limiting. The guardrail will retry automatically on the next run; no action is required unless the failures persist.";
}

/**
 * Build a context string when the daily AIC guardrail could not verify a complete accounting window.
 * @param {boolean} hasDailyAICGuardrailError
 * @param {string} status
 * @param {string} error
 * @param {boolean} [continueOnError] - When true, the guardrail is configured in warning mode:
 *   the agent still ran despite the unverifiable accounting, so the impact wording must not
 *   claim the agent was never started.
 * @returns {ReportBlock[]}
 */
function buildDailyAICGuardrailErrorContext(hasDailyAICGuardrailError, status, error, continueOnError) {
  if (!hasDailyAICGuardrailError) {
    return [];
  }

  const impactNote = continueOnError
    ? [
        nodes.text("The daily guardrail could not prove complete AI Credits accounting for earlier workflow runs. The guardrail is configured in warning mode ("),
        nodes.code("continue-on-error: true"),
        nodes.text("), so the agent still ran; this report is informational."),
      ]
    : [nodes.text("The agent was not started because the daily guardrail could not prove complete AI Credits accounting for earlier workflow runs.")];

  return nodes.prompt("daily_workflow_aic_unknown.md", {
    impact_note: { type: "inline_slot", children: impactNote },
    status: sanitizeContent(status, 100) || "unknown_error",
    error: sanitizeContent(error, 2000) || "The daily guardrail did not provide an error reason.",
    guidance: buildDailyAICGuardrailGuidance(status, error),
  });
}

/**
 * Build the "Optimize token consumption" details section for the failure issue when a guardrail
 * limit was the root cause of the failure.
 *
 * Guardrails that trigger this section:
 *   - max-ai-credits:       per-run AI Credits budget exceeded
 *   - max-daily-ai-credits: 24-hour per-workflow AI Credits quota exhausted
 *   - max-tool-denials:     Copilot SDK tool-denial threshold hit
 *   - max-turns / timeout:  agent ran out of turns or wall-clock time
 *
 * @param {object} options
 * @param {boolean} options.maxAICreditsExceeded       - max-ai-credits guardrail triggered
 * @param {boolean} options.hasDailyAICExceeded        - max-daily-ai-credits guardrail triggered
 * @param {boolean} options.hasToolDenialsExceeded     - max-tool-denials guardrail triggered
 * @param {boolean} options.isTimedOut                 - timeout / max-turns guardrail triggered
 * @param {string}  options.runUrl                     - URL to the failed workflow run
 * @returns {ReportBlock[]}
 */
function buildOptimizeTokenConsumptionContext({ maxAICreditsExceeded, hasDailyAICExceeded, hasToolDenialsExceeded, isTimedOut, runUrl }) {
  const guardrailTriggered = maxAICreditsExceeded || hasDailyAICExceeded || hasToolDenialsExceeded || isTimedOut;
  if (!guardrailTriggered) {
    return [];
  }

  let guardrailName = "guardrail limit";
  if (maxAICreditsExceeded) guardrailName = "max-ai-credits";
  else if (hasDailyAICExceeded) guardrailName = "max-daily-ai-credits";
  else if (hasToolDenialsExceeded) guardrailName = "max-tool-denials";
  else if (isTimedOut) guardrailName = "max-turns / timeout";

  const templatePath = getPromptPath("optimize_token_consumption_context.md");
  return nodes.fragment(fs.readFileSync(templatePath, "utf8"), { guardrail_name: guardrailName, run_url: runUrl });
}

// Maps engine ID (GH_AW_ENGINE_ID) to credential name for use with GH_AW_ENGINE_API_HOSTS.
const ENGINE_ID_TO_CREDENTIAL = /** @type {Record<string, string>} */ {
  copilot: "`COPILOT_GITHUB_TOKEN`",
  claude: "`ANTHROPIC_API_KEY`",
  codex: "`CODEX_API_KEY` / `OPENAI_API_KEY`",
  gemini: "`GEMINI_API_KEY`",
};

// Maps engine ID to a human-readable provider label.
const ENGINE_ID_TO_LABEL = /** @type {Record<string, string>} */ {
  copilot: "GitHub Copilot",
  claude: "Anthropic Claude",
  codex: "OpenAI Codex",
  gemini: "Google Gemini",
};

// Hardcoded fallback provider hosts for when GH_AW_ENGINE_API_HOSTS is not set.
// The host patterns are matched against the "host" field in audit.jsonl entries.
/**
 * Build the list of registered provider entries from the GH_AW_ENGINE_API_HOSTS and
 * GH_AW_ENGINE_ID environment variables. Falls back to the hardcoded
 * FIREWALL_AUTH_PROVIDER_HOSTS list when the env var is not set.
 *
 * @returns {Array<{provider: string, credential: string, hosts?: string[], pattern?: RegExp}>} Provider entries
 */
function buildRegisteredProviderEntries() {
  const engineApiHosts = process.env.GH_AW_ENGINE_API_HOSTS;
  const engineId = (process.env.GH_AW_ENGINE_ID || "").toLowerCase();

  if (engineApiHosts) {
    const hosts = engineApiHosts
      .split(",")
      .map(h => h.trim().toLowerCase())
      .filter(Boolean);
    if (hosts.length > 0) {
      const provider = ENGINE_ID_TO_LABEL[engineId] || engineId || "Engine";
      const credential = ENGINE_ID_TO_CREDENTIAL[engineId] || "`API_KEY`";
      return [{ provider, credential, hosts }];
    }
  }

  // Fallback: use hardcoded patterns, converting to the same shape.
  return FIREWALL_AUTH_PROVIDER_HOSTS.map(({ provider, pattern, credential }) => ({
    provider,
    credential,
    hosts: /** @type {string[]} */ [],
    pattern,
  }));
}

/**
 * Parse the firewall audit.jsonl for authentication rejection entries.
 *
 * Performance strategy for large JSONL files (three-pass approach):
 *   1. Quick file-level regex pre-scan: bail early if no 401/403 status codes appear at all.
 *   2. Per-line regex pre-filter: skip lines without a 401/403 status pattern before JSON.parse.
 *   3. Full JSON parse: only for lines that pass both pre-filters.
 *
 * Providers are resolved dynamically from GH_AW_ENGINE_API_HOSTS / GH_AW_ENGINE_ID env vars
 * (set by the workflow compiler for the current engine). Falls back to a hardcoded list of
 * known public provider API hosts when the env var is not available.
 *
 * @param {string} auditJsonlPath - Path to audit.jsonl
 * @returns {Array<{provider: string, credential: string}>} Unique providers with auth rejections
 */
function parseFirewallAuthErrors(auditJsonlPath) {
  try {
    const resolvedPath = resolveFirewallAuditLogPath(auditJsonlPath);
    if (!fs.existsSync(resolvedPath)) {
      return [];
    }

    const content = fs.readFileSync(resolvedPath, "utf8");
    if (!content.trim()) {
      return [];
    }

    // Pass 1 — file-level pre-scan: bail early when no 401 or 403 appears anywhere.
    // The audit.jsonl format uses `"status":401` or `"status": 401` (compact or spaced).
    // `40[13]` matches digits 1 and 3 only, covering status codes 401 and 403.
    if (!/"status"\s*:\s*40[13]/.test(content)) {
      return [];
    }

    // Build the provider list from env vars (or fallback to hardcoded patterns).
    const providerEntries = buildRegisteredProviderEntries();
    const seenProviders = new Set();
    const results = [];

    for (const entry of iterateJsonl(content, { lineFilter: line => line.startsWith("{") && /"status"\s*:\s*40[13]/.test(line) })) {
      const status = entry.status;
      if (status !== 401 && status !== 403) continue;

      const host = typeof entry.host === "string" ? entry.host : "";
      if (!host) continue;
      // Strip port from host for matching (e.g. "api.openai.com:443" → "api.openai.com")
      const hostWithoutPort = host.replace(/:\d+$/, "").toLowerCase();

      for (const providerEntry of providerEntries) {
        const { provider, credential } = providerEntry;
        if (seenProviders.has(provider)) continue;

        // Dynamic matching: check if the host is in the registered hosts list.
        let matched = false;
        if (providerEntry.hosts && providerEntry.hosts.length > 0) {
          matched = providerEntry.hosts.some(h => hostWithoutPort === h || hostWithoutPort.endsWith("." + h));
        } else if (providerEntry.pattern) {
          // Fallback: use the pattern from the hardcoded list.
          matched = providerEntry.pattern.test(hostWithoutPort);
        }

        if (matched) {
          seenProviders.add(provider);
          results.push({ provider, credential });
          break;
        }
      }

      // Early exit: all providers have been matched, no need to scan remaining lines.
      if (seenProviders.size === providerEntries.length) break;
    }

    return results;
  } catch {
    return [];
  }
}

/**
 * Build a context string when the firewall audit log shows authentication rejections
 * from AI provider endpoints (expired or missing API credentials).
 *
 * Reads audit.jsonl from the known path relative to GH_AW_AGENT_OUTPUT and surfaces
 * a remediation hint for each affected provider in the failure issue/comment.
 *
 * @param {string} [auditJsonlPathOverride] - Path override for testing
 * @returns {ReportBlock[]}
 */
function buildCredentialAuthErrorContext(auditJsonlPathOverride) {
  const auditJsonlPath = resolveFirewallAuditLogPath(auditJsonlPathOverride);

  const authErrors = parseFirewallAuthErrors(auditJsonlPath);

  if (authErrors.length === 0) {
    return [];
  }

  core.info(`Firewall audit log: detected ${authErrors.length} credential auth rejection(s) for: ${authErrors.map(e => e.provider).join(", ")}`);

  const providersList = [nodes.list(authErrors.map(e => [nodes.paragraph([nodes.text(`${e.provider} (`), ...e.credential.split("`").map((part, index) => (index % 2 ? nodes.code(part) : nodes.text(part))), nodes.text(")")])]))];

  const templatePath = getPromptPath("credential_auth_error.md");
  return nodes.fragment(fs.readFileSync(templatePath, "utf8"), { providers: providersList });
}

/**
 * Build a context string when assign_to_agent reported assignment errors.
 * Includes remediation guidance for token and Copilot access setup.
 * @param {string} assignmentErrors
 * @returns {ReportBlock[]}
 */
function buildAssignmentErrorsContext(assignmentErrors) {
  if (!assignmentErrors || !assignmentErrors.trim()) {
    return [];
  }

  const errorLines = assignmentErrors.split("\n").filter(line => line.trim());
  /** @type {ReportBlock[][]} */
  const renderedErrors = [];
  for (const errorLine of errorLines) {
    const parts = errorLine.split(":");
    if (parts.length >= 4 && (parts[0] === "issue" || parts[0] === "pr")) {
      const type = parts[0]; // "issue" or "pr"
      const number = parts[1];
      const agent = parts[2];
      const error = parts.slice(3).join(":");
      renderedErrors.push([nodes.paragraph([nodes.text(`${type === "issue" ? "Issue" : "PR"} #${number} (agent: ${agent}): ${error}`)])]);
    } else {
      renderedErrors.push([nodes.paragraph([nodes.text(errorLine)])]);
    }
  }

  const templatePath = getPromptPath("copilot_assignment_errors_context.md");
  return nodes.fragment(fs.readFileSync(templatePath, "utf8"), {
    warning_line: buildWarningAlertLine("Agent Assignment Failed", "Failed to assign agent to issues or pull requests."),
    assignment_errors: [nodes.list(renderedErrors)],
  });
}
/**
 * Build a context string when assigning the Copilot coding agent to created issues failed.
 * @param {boolean} hasAssignCopilotFailures - Whether any copilot assignments failed
 * @param {string} assignCopilotErrors - Newline-separated list of "issue:number:copilot:error" entries
 * @returns {ReportBlock[]}
 */
function buildAssignCopilotFailureContext(hasAssignCopilotFailures, assignCopilotErrors) {
  if (!hasAssignCopilotFailures) {
    return [];
  }

  // Build a list of failed issue assignments
  /** @type {ReportBlock[][]} */
  const issueList = [];
  if (assignCopilotErrors) {
    const errorLines = assignCopilotErrors.split("\n").filter(line => line.trim());
    for (const errorLine of errorLines) {
      const parts = errorLine.split(":");
      if (parts.length >= 4) {
        const number = parts[1];
        const error = parts.slice(3).join(":"); // Rest is the error message
        issueList.push([nodes.paragraph([nodes.text(`Issue #${number}: ${error}`)])]);
      }
    }
  }

  const templatePath = getPromptPath("assign_copilot_to_created_issues_failure.md");
  return nodes.fragment(fs.readFileSync(templatePath, "utf8"), { issues: issueList.length ? [nodes.list(issueList)] : [] });
}

/**
 * Build a context string when frontmatter skill installation failed.
 * @param {boolean} hasSkillInstallFailures - Whether any skill installs failed
 * @param {string} skillInstallErrors - Newline-separated list of "skill<TAB>error" entries
 * @returns {ReportBlock[]}
 */
function buildSkillInstallFailureContext(hasSkillInstallFailures, skillInstallErrors) {
  if (!hasSkillInstallFailures) {
    return [];
  }

  /** @type {ReportBlock[][]} */
  const skillList = [];
  if (skillInstallErrors) {
    const errorLines = skillInstallErrors.split("\n").filter(line => line.trim());
    for (const errorLine of errorLines) {
      // New format uses tab delimiter; keep colon parsing as a backward-compatible fallback.
      const tabIdx = errorLine.indexOf("\t");
      if (tabIdx >= 0) {
        const skill = errorLine.slice(0, tabIdx);
        const error = errorLine.slice(tabIdx + 1);
        skillList.push([nodes.paragraph([nodes.code(skill), nodes.text(`: ${error}`)])]);
        continue;
      }
      const colonIdx = errorLine.indexOf(":");
      if (colonIdx >= 0) {
        const skill = errorLine.slice(0, colonIdx);
        const error = errorLine.slice(colonIdx + 1);
        skillList.push([nodes.paragraph([nodes.code(skill), nodes.text(`: ${error}`)])]);
      } else {
        skillList.push([nodes.paragraph([nodes.text(errorLine)])]);
      }
    }
  }

  const templatePath = getPromptPath("skill_install_failure.md");
  return nodes.fragment(fs.readFileSync(templatePath, "utf8"), { skills: skillList.length ? [nodes.list(skillList)] : [] });
}

/**
 * For the Copilot engine, adds a suggestion to use `permissions.copilot-requests: write`
 * to enable Copilot inference through the org without a personal access token.
 * @param {string} secretVerificationResult - The secret verification result ("failed" or other)
 * @param {string} engineSecretFailureMessage - Engine-specific failure message from GH_AW_ENGINE_SECRET_FAILURE_MESSAGE
 * @returns {ReportBlock[]}
 */
function buildSecretVerificationContext(secretVerificationResult, engineSecretFailureMessage) {
  if (secretVerificationResult !== "failed") {
    return [];
  }

  const context = [
    ...buildWarningAlertLine("Secret Verification Failed", "The workflow's secret validation step failed. Please check that the required secrets are configured in your repository settings."),
    nodes.paragraph([nodes.text("For more information on configuring tokens, see: "), nodes.link("https://github.github.com/gh-aw/reference/engines/", "https://github.github.com/gh-aw/reference/engines/")]),
  ];

  if (engineSecretFailureMessage) {
    context.push(...parseReportMarkdown(engineSecretFailureMessage, { minimumHeadingLevel: 4, agentTainted: false }));
  }

  return context;
}

/**
 * Detect Copilot authorization failures while the API proxy is using the
 * organization-billed GITHUB_TOKEN supplied by copilot-requests: write.
 * @param {string} [stdioLogPathOverride]
 * @returns {boolean}
 */
function detectCopilotOrgBillingErrorFromLog(stdioLogPathOverride) {
  if (process.env.GH_AW_ENGINE_ID !== "copilot") {
    return false;
  }

  const agentOutputFile = process.env.GH_AW_AGENT_OUTPUT;
  const stdioLogPath = stdioLogPathOverride || (agentOutputFile ? path.join(path.dirname(agentOutputFile), "agent-stdio.log") : "/tmp/gh-aw/agent-stdio.log");
  try {
    const logContent = fs.readFileSync(stdioLogPath, "utf8");
    return COPILOT_ORG_BILLING_MODE_RE.test(logContent) && COPILOT_ORG_BILLING_ERROR_RE.test(logContent);
  } catch {
    return false;
  }
}

/**
 * @typedef {Object} CopilotAgentNotFoundDetection
 * @property {string} requestedAgent - The agent identifier passed via `engine.agent`/`--agent`
 * @property {string[]} availableAgents - Agents the Copilot CLI reported as available (may be empty)
 */

/**
 * Detect the Copilot CLI's "No such agent" startup failure, which occurs when `engine.agent`
 * does not match any agent the CLI discovered (for example when a `plugins:` entry is pinned
 * to a ref that does not materialize loadable agent files).
 * @param {string} [stdioLogPathOverride] - Explicit agent-stdio.log path; only used by tests, production callers rely on GH_AW_AGENT_OUTPUT
 * @returns {CopilotAgentNotFoundDetection|null}
 */
function detectCopilotAgentNotFoundFromLog(stdioLogPathOverride) {
  if (process.env.GH_AW_ENGINE_ID !== "copilot") {
    return null;
  }

  const agentOutputFile = process.env.GH_AW_AGENT_OUTPUT;
  const stdioLogPath = stdioLogPathOverride || (agentOutputFile ? path.join(path.dirname(agentOutputFile), "agent-stdio.log") : "/tmp/gh-aw/agent-stdio.log");
  try {
    const logContent = fs.readFileSync(stdioLogPath, "utf8");
    const match = logContent.match(COPILOT_AGENT_NOT_FOUND_RE);
    if (!match) {
      return null;
    }
    const requestedAgent = match[1].trim();
    const availableRaw = match[2].trim();
    const availableAgents = availableRaw
      .split(",")
      .map(agent => agent.trim())
      .filter(Boolean);
    return { requestedAgent, availableAgents };
  } catch {
    return null;
  }
}

/**
 * Read the filesystem diagnostics recorded during plugin installation
 * (see pluginDiagnosticsLogPath in pkg/workflow/plugin_installation.go), if present.
 * GH_AW_PLUGIN_DIAGNOSTICS_FILE is an explicit override used by tests.
 * @returns {string} Diagnostics log content, or "" when unavailable
 */
function readPluginDiagnosticsLog() {
  const diagnosticsPath = process.env.GH_AW_PLUGIN_DIAGNOSTICS_FILE || PLUGIN_DIAGNOSTICS_LOG_PATH;
  try {
    return fs.readFileSync(diagnosticsPath, "utf8").trim();
  } catch {
    return "";
  }
}

/**
 * Detect AWF firewall startup failure signals from log content.
 * Uses specific failure patterns to avoid false positives on successful runs
 * where container lifecycle lines (e.g., " Container awf-cli-proxy  Started")
 * also mention awf-cli-proxy.
 * @param {string} logContent Full content of agent-stdio.log
 * @param {Set<string>} [errorMessages] Collected error messages from the log parsing loop (optional)
 * @returns {{ isFirewallFailed: boolean, hasDNSFailure: boolean, hasDNSEAIAgain: boolean }}
 */
function detectAWFStartupSignals(logContent, errorMessages = undefined) {
  const hasFirewallFailedMsg = logContent.includes("AWF firewall failed to start");
  const hasDependencyFailedMsg = logContent.includes("dependency failed to start: container awf-cli-proxy");
  const hasErrorMsgWithProxy = errorMessages !== undefined && Array.from(errorMessages).some(msg => msg.includes("awf-cli-proxy"));
  const isFirewallFailed = hasFirewallFailedMsg || hasDependencyFailedMsg || hasErrorMsgWithProxy;

  const hasDNSEAIAgain = logContent.includes("EAI_AGAIN");
  const hasDNSDiagnosisUnknown = logContent.includes("diagnosis=unknown") && logContent.includes("awmg-cli-proxy");
  const hasDNSFailure = isFirewallFailed && (hasDNSEAIAgain || hasDNSDiagnosisUnknown);

  return { isFirewallFailed, hasDNSFailure, hasDNSEAIAgain };
}

/**
 * Detect whether the agent-stdio.log contains evidence of an AWF firewall startup failure.
 * Reads the log file from the path derived from GH_AW_AGENT_OUTPUT, falling back to the
 * default path. Returns false when the log file does not exist or cannot be read.
 * @returns {boolean}
 */
function detectAWFFirewallStartupFailureFromLog() {
  const agentOutputFile = process.env.GH_AW_AGENT_OUTPUT;
  const stdioLogPath = agentOutputFile ? path.join(path.dirname(agentOutputFile), "agent-stdio.log") : "/tmp/gh-aw/agent-stdio.log";
  try {
    if (!fs.existsSync(stdioLogPath)) return false;
    const logContent = fs.readFileSync(stdioLogPath, "utf8");
    return detectAWFStartupSignals(logContent).isFirewallFailed;
  } catch {
    return false;
  }
}

/**
 * Detect whether the agent failure was caused by engine HTTP 429/rate limiting.
 * Checks agent-stdio.log first, then falls back to OTLP mirror payloads.
 * @returns {boolean}
 */
function detectEngineRateLimit429Failure() {
  const agentOutputFile = process.env.GH_AW_AGENT_OUTPUT;
  const stdioLogPath = agentOutputFile ? path.join(path.dirname(agentOutputFile), "agent-stdio.log") : "/tmp/gh-aw/agent-stdio.log";
  try {
    if (fs.existsSync(stdioLogPath)) {
      const logContent = fs.readFileSync(stdioLogPath, "utf8");
      // If the agent completed successfully (terminal_reason: "completed"), the failure
      // was caused by something other than the agent itself. Suppress the 429 signal to
      // avoid giving a rate-limit title to an unrelated post-processing failure.
      if (/"terminal_reason"[ ]?:[ ]?"completed"/.test(logContent)) {
        return false;
      }
      if (hasEngineRateLimit429Signal(logContent)) {
        return true;
      }
    }
  } catch {
    // Ignore read errors and continue with OTLP mirror fallback.
  }
  return hasEngineRateLimit429InOTELMirror();
}

/**
 * Extract terminal error messages from agent-stdio.log to surface engine failures.
 * First tries to match known error patterns (ERROR:, Error:, Fatal:, panic:, Reconnecting...).
 * Never copies arbitrary log tails into reports, since they can contain secrets.
 * The log file is available in the conclusion job after the agent artifact is downloaded.
 * @param {{suppressEngineRateLimit429?: boolean, maxCacheMissesExceeded?: boolean, shellExpansionGuardRejected?: boolean, metadataOnly?: boolean}} [options]
 * When metadataOnly is set, only the validated driver exit code is used, without reading engine logs.
 * @returns {ReportBlock[]}
 */
function buildEngineFailureContext(options = {}) {
  const suppressEngineRateLimit429 = options.suppressEngineRateLimit429 === true;
  const maxCacheMissesExceededFromDetection = options.maxCacheMissesExceeded === true;
  const shellExpansionGuardRejectedFromDetection = options.shellExpansionGuardRejected === true;
  // Derive agent-stdio.log path from the agent output file path (same directory)
  const agentOutputFile = process.env.GH_AW_AGENT_OUTPUT;
  const stdioLogPath = agentOutputFile ? path.join(path.dirname(agentOutputFile), "agent-stdio.log") : "/tmp/gh-aw/agent-stdio.log";
  const exitCodePath = path.join(path.dirname(stdioLogPath), "agent_execution_exit_code.txt");

  // Include engine ID in failure messages when available (e.g. "copilot", "claude", "codex")
  const engineId = process.env.GH_AW_ENGINE_ID || "";
  const engineLabel = engineId ? ` ${engineId}` : " AI";
  /** @param {string} title @param {string} before @param {string} after */
  const engineWarning = (title, before, after) => nodes.warning(title, [nodes.text(before), ...(engineId ? [nodes.text(" "), nodes.code(engineId)] : [nodes.text(" AI")]), nodes.text(after)]);
  const hasStructuredMaxCacheMissesSignal = maxCacheMissesExceededFromDetection || parseMaxCacheMissesExceededFromEventLog();

  try {
    const exitCodeText = fs.existsSync(exitCodePath) ? fs.readFileSync(exitCodePath, "utf8").trim() : "";
    const exitDetails = /^[1-9]\d{0,2}$/.test(exitCodeText) && Number(exitCodeText) <= 255 ? renderErrorDetails(`Driver exit code: ${exitCodeText}`) : [];
    if (options.metadataOnly === true) {
      return exitDetails.length ? renderPromptTemplate("engine_driver_failure.md", { driver_exit_code: exitCodeText }) : [];
    }
    if (!fs.existsSync(stdioLogPath)) {
      if (shellExpansionGuardRejectedFromDetection) {
        core.info("agent-stdio.log not found, but shell expansion guard rejection was detected — using dedicated context message");
        return buildShellExpansionGuardRejectedContext(true);
      }
      if (hasStructuredMaxCacheMissesSignal) {
        core.info("agent-stdio.log not found, but structured max cache misses signal was detected — using dedicated context message");
        return buildEngineMaxCacheMissesExceededContext(engineLabel);
      }
      core.info(`agent-stdio.log not found at ${stdioLogPath}`);
      return exitDetails.length ? [...engineWarning("Engine Failure", "The", " engine terminated before producing output."), ...exitDetails] : [];
    }

    const logContent = fs.readFileSync(stdioLogPath, "utf8");
    if (!logContent.trim()) {
      if (shellExpansionGuardRejectedFromDetection) {
        core.info("agent-stdio.log is empty, but shell expansion guard rejection was detected — using dedicated context message");
        return buildShellExpansionGuardRejectedContext(true);
      }
      if (hasStructuredMaxCacheMissesSignal) {
        core.info("agent-stdio.log is empty, but structured max cache misses signal was detected — using dedicated context message");
        return buildEngineMaxCacheMissesExceededContext(engineLabel);
      }
      return exitDetails.length ? [...engineWarning("Engine Failure", "The", " engine terminated before producing output."), ...exitDetails] : [];
    }

    const lines = logContent.split("\n");

    // Values registered through `::add-mask::` are masked in the live job log but appear
    // verbatim in the captured log file. Collect them so every excerpt rendered into the
    // failure issue is redacted.
    const maskedValues = collectAddMaskedValues(logContent);
    if (maskedValues.length > 0) {
      core.info(`Detected ${maskedValues.length} add-mask value(s) in agent-stdio.log; redacting them from rendered output`);
    }

    // Guard: if the agent completed successfully (terminal_reason: "completed"), the job
    // failure was caused by something other than the agent itself (e.g., post-processing
    // or infrastructure). Suppress the engine failure context to avoid false positive labels.
    // Use the already-loaded logContent directly to avoid a redundant file read.
    if (/"terminal_reason"[ ]?:[ ]?"completed"/.test(logContent)) {
      core.info("Agent completed successfully (terminal_reason: completed) — suppressing engine failure context");
      return [];
    }

    if (!suppressEngineRateLimit429 && (hasEngineRateLimit429Signal(logContent) || hasEngineRateLimit429InOTELMirror())) {
      core.info("Detected engine HTTP 429/rate-limit signal — using dedicated context message");
      return buildEngineRateLimit429Context(engineLabel);
    }

    if (hasShellExpansionGuardRejectedSignal(logContent) || shellExpansionGuardRejectedFromDetection) {
      core.info("Detected shell expansion guard rejection — using dedicated context message");
      return buildShellExpansionGuardRejectedContext(true);
    }

    if (hasEngineMaxRunsExceededSignal(logContent)) {
      core.info("Detected engine max-runs guardrail signal — using dedicated context message");
      return buildEngineMaxRunsExceededContext(engineLabel);
    }

    if (hasEngineMaxCacheMissesExceededSignal(logContent) || hasStructuredMaxCacheMissesSignal) {
      core.info("Detected engine max cache misses signal — using dedicated context message");
      return buildEngineMaxCacheMissesExceededContext(engineLabel);
    }

    const errorMessages = new Set();
    // "No deferred tool marker found" is only noise when the Claude harness reports that it
    // recovered from it by retrying fresh with --continue permanently disabled. Correlate each
    // marker line with a later harness-prefixed recovery line so that markers that were never
    // recovered (including a terminal marker after an earlier recovered one) stay visible.
    const recoveredNoDeferredMarkerLines = new Set();
    {
      const pendingMarkerLines = [];
      for (let i = 0; i < lines.length; i++) {
        const line = lines[i];
        if (NO_DEFERRED_MARKER_LINE_RE.test(line)) {
          pendingMarkerLines.push(i);
          continue;
        }
        if (pendingMarkerLines.length > 0 && CLAUDE_HARNESS_NO_DEFERRED_MARKER_RECOVERY_RE.test(line)) {
          for (const markerLine of pendingMarkerLines) {
            recoveredNoDeferredMarkerLines.add(markerLine);
          }
          pendingMarkerLines.length = 0;
        }
      }
    }
    const isRecoveredNoDeferredMarkerLine = index => recoveredNoDeferredMarkerLines.has(index);

    for (const [lineIndex, line] of lines.entries()) {
      // Codex / generic CLI: "ERROR: <message>" at the start of a line
      const errorPrefixMatch = line.match(/^ERROR:\s*(.+)$/);
      if (errorPrefixMatch) {
        errorMessages.add(errorPrefixMatch[1].trim());
        continue;
      }

      // Node.js / generic: "Error: <message>" at the start of a line
      const errorCapMatch = line.match(/^Error:\s*(.+)$/);
      if (errorCapMatch) {
        const message = errorCapMatch[1].trim();
        if (isRecoveredNoDeferredMarkerLine(lineIndex)) {
          continue;
        }
        errorMessages.add(message);
        continue;
      }

      // Engine harness wrappers report their terminal failure as
      // "[<engine>-harness] unexpected error: <message>" (e.g. the copilot-sdk headless server
      // never becoming ready). Surface it as the root cause instead of falling back to the tail.
      const harnessUnexpectedErrorMatch = line.match(HARNESS_UNEXPECTED_ERROR_RE);
      if (harnessUnexpectedErrorMatch) {
        errorMessages.add(harnessUnexpectedErrorMatch[1].trim());
        continue;
      }

      // AWF startup failures can appear as "[ERROR] Failed to start ...".
      // Exclude generic wrapper [ERROR] lines (e.g., command completion/exit noise)
      // because they are infrastructure output and don't provide actionable startup context.
      const awfStartupBracketErrorMatch = line.match(/^\[ERROR\]\s*((?:Failed to start|dependency failed to start:).+)$/);
      if (awfStartupBracketErrorMatch) {
        errorMessages.add(awfStartupBracketErrorMatch[1].trim());
        continue;
      }

      // AWF terminal failures are reported as "[ERROR] Fatal error: <message>" (e.g. a
      // sandbox runtime preflight that never started the agent). Without this the whole
      // line is filtered as infrastructure noise and the failure is misreported as a
      // generic transient engine startup failure.
      const awfFatalErrorMatch = line.match(/^\[ERROR\]\s*Fatal error:\s*(.+)$/);
      if (awfFatalErrorMatch) {
        errorMessages.add(awfFatalErrorMatch[1].trim());
        continue;
      }

      // Fatal errors: "Fatal: <message>" or "FATAL: <message>"
      const fatalMatch = line.match(/^(?:FATAL|Fatal):\s*(.+)$/);
      if (fatalMatch) {
        errorMessages.add(fatalMatch[1].trim());
        continue;
      }

      // AWF docker-compose dependency failures surface this root-cause line without
      // an explicit log-level prefix.
      const awfDependencyFailureMatch = line.match(/^dependency failed to start:\s*(.+)$/);
      if (awfDependencyFailureMatch) {
        errorMessages.add(`dependency failed to start: ${awfDependencyFailureMatch[1].trim()}`);
        continue;
      }

      // Go runtime panic: "panic: <message>"
      const panicMatch = line.match(/^panic:\s*(.+)$/);
      if (panicMatch) {
        errorMessages.add(panicMatch[1].trim());
        continue;
      }

      // Reconnect-style lines that embed the error reason: "Reconnecting... N/M (reason)"
      const reconnectMatch = line.match(/^Reconnecting\.\.\.\s+\d+\/\d+\s*\((.+)\)$/);
      if (reconnectMatch) {
        errorMessages.add(reconnectMatch[1].trim());
      }
    }

    if (errorMessages.size > 0) {
      core.info(`Found ${errorMessages.size} engine error message(s) in agent-stdio.log`);

      // Check for cyber_policy_violation specifically and return a dedicated message
      const hasCyberPolicyViolation = Array.from(errorMessages).some(msg => msg.includes("cyber_policy_violation"));
      if (hasCyberPolicyViolation) {
        core.info("Detected cyber_policy_violation error — using dedicated context message");
        const templatePath = getPromptPath("cyber_policy_violation.md");
        try {
          return nodes.fragment(fs.readFileSync(templatePath, "utf8"));
        } catch {
          // Template not available — fall through to generic engine failure message
          core.info(`cyber_policy_violation template not found at ${templatePath}, using generic message`);
        }
      }

      // Check for AWF firewall startup failure (cli-proxy / DIFC proxy could not start)
      const { isFirewallFailed, hasDNSFailure, hasDNSEAIAgain } = detectAWFStartupSignals(logContent, errorMessages);
      if (isFirewallFailed) {
        core.info("Detected AWF firewall startup failure — using dedicated context message");
        const context = engineWarning("AWF Firewall Startup Failure", "The AWF firewall failed to start — the", " agent was never invoked.");
        if (hasDNSFailure) {
          const dnsDiagnosis = hasDNSEAIAgain
            ? "**Diagnosis:** DNS resolution of `awmg-cli-proxy` returned `EAI_AGAIN` (temporary DNS failure). The DIFC probe exhausted its retry budget before the name resolved.\n\n"
            : "**Diagnosis:** The DIFC proxy (`awmg-cli-proxy`) failed to respond (`diagnosis=unknown`). The probe exhausted its retry budget before the service became reachable.\n\n";
          context.push(...nodes.fragment(dnsDiagnosis));
        }
        context.push(
          ...renderErrorDetails([...errorMessages].join("\n"), maskedValues),
          nodes.paragraph([nodes.text("See "), nodes.link("Diagnosing AWF Failures", "https://github.com/github/gh-aw-firewall/blob/main/docs/diagnosing-awf-failures.md"), nodes.text(" for troubleshooting guidance.")])
        );
        return context;
      }

      const diagnostics = [...(exitDetails.length ? [`Driver exit code: ${exitCodeText}`] : []), ...errorMessages].join("\n");
      return [...engineWarning("Engine Failure", "The", " engine terminated before producing output."), ...renderErrorDetails(diagnostics, maskedValues)];
    }

    // AWF infrastructure lines written by the firewall/container wrapper — not produced by
    // the engine itself. Filter them out when checking whether the engine produced output
    // (e.g. "Container awf-squid  Removed", "[WARN] Command completed with exit code: 1",
    // "Process exiting with code: 1"). Shared constant from log_parser_shared.cjs keeps the
    // pattern in sync with parse_copilot_log.cjs.
    const INFRA_LINE_RE = AWF_INFRA_LINE_RE;

    // AWF infrastructure messages can wrap onto indented continuation lines, e.g.
    //   [WARN] --pids-limit/container.pidsLimit is not supported by this microVM runtime …
    //      The Docker agent cgroup cannot be passed through, so pids.max/pids.current are unavailable.
    // Those continuations belong to the infrastructure line above them, so they must be
    // filtered out as well to avoid misclassifying a startup failure.
    const infraContinuationLines = new Set();
    {
      let previousWasInfra = false;
      for (const [index, line] of lines.entries()) {
        if (!line.trim()) {
          previousWasInfra = false;
          continue;
        }
        if (INFRA_LINE_RE.test(line)) {
          previousWasInfra = true;
          continue;
        }
        if (previousWasInfra && /^\s/.test(line)) {
          infraContinuationLines.add(index);
          continue;
        }
        previousWasInfra = false;
      }
    }

    // Classify startup failures without publishing arbitrary engine output.
    const nonEmptyLines = lines.map((line, index) => ({ line, index })).filter(entry => entry.line.trim());
    if (nonEmptyLines.length === 0) {
      return [];
    }

    // Exclude AWF infrastructure lines when checking for actual engine output.
    // `::add-mask::` command lines are runner directives, not agent output: drop them so the
    // directives do not count as engine output.
    const agentLines = nonEmptyLines
      .filter(entry => !INFRA_LINE_RE.test(entry.line) && !infraContinuationLines.has(entry.index) && !isAddMaskCommandLine(entry.line) && !isRecoveredNoDeferredMarkerLine(entry.index))
      .map(entry => entry.line);

    if (agentLines.length === 0) {
      // The log contains only AWF infrastructure lines — the engine exited before producing
      // any substantive output. Check first if this is an AWF firewall startup failure.
      const { isFirewallFailed: isAWFFirewallStartupFailedInfra, hasDNSFailure: hasDNSFailureInfra, hasDNSEAIAgain: hasDNSEAIAgainInfra } = detectAWFStartupSignals(logContent);
      if (isAWFFirewallStartupFailedInfra) {
        core.info("Detected AWF firewall startup failure in infra-only log — using dedicated context message");
        const context = engineWarning("AWF Firewall Startup Failure", "The AWF firewall failed to start — the", " agent was never invoked.");
        if (hasDNSFailureInfra) {
          const dnsDiagnosis = hasDNSEAIAgainInfra
            ? "**Diagnosis:** DNS resolution of `awmg-cli-proxy` returned `EAI_AGAIN` (temporary DNS failure). The DIFC probe exhausted its retry budget before the name resolved.\n\n"
            : "**Diagnosis:** The DIFC proxy (`awmg-cli-proxy`) failed to respond (`diagnosis=unknown`). The probe exhausted its retry budget before the service became reachable.\n\n";
          context.push(...nodes.fragment(dnsDiagnosis));
        }
        context.push(nodes.paragraph([nodes.text("See "), nodes.link("Diagnosing AWF Failures", "https://github.com/github/gh-aw-firewall/blob/main/docs/diagnosing-awf-failures.md"), nodes.text(" for troubleshooting guidance.")]));
        return context;
      }

      // This pattern is characteristic of a transient startup failure
      // (e.g., API service unavailable, rate-limiting, token not yet provisioned).
      core.info("agent-stdio.log contains only infrastructure lines — engine likely failed at startup (possible transient failure)");
      const recurringFailureGuidance =
        process.env.GH_AW_ENGINE_ID === "copilot"
          ? "If this failure recurs, check the GitHub Copilot status page and review the firewall audit logs.\n\n"
          : "If this failure recurs, check the provider status page (if available) and review the firewall audit logs.\n\n";
      const context = [...engineWarning("Engine Failure", "The", " engine terminated before producing output."), ...exitDetails];
      context.push(
        nodes.paragraph([nodes.text("The engine exited immediately without producing any output. This often indicates a transient infrastructure issue (e.g., service unavailable, API rate limiting). " + recurringFailureGuidance.trim())])
      );
      return context;
    }

    core.info("No specific error patterns found; omitting raw agent output from the failure report");
    return [
      ...engineWarning("Engine Failure", "The", " engine terminated unexpectedly."),
      ...exitDetails,
      nodes.paragraph([nodes.text("Review the workflow run logs for diagnostics. Raw agent output is omitted because it may contain secrets.")]),
    ];
  } catch (error) {
    core.info(`Failed to read agent-stdio.log for engine failure context: ${getErrorMessage(error)}`);
    return [];
  }
}

/** Maximum number of safeoutputs CLI command excerpts rendered in the missing-safe-outputs report */
const SAFEOUTPUTS_CLI_EXCERPT_LIMIT = 10;
/** Maximum rendered length of a single safeoutputs CLI command excerpt */
const SAFEOUTPUTS_CLI_EXCERPT_MAX_LENGTH = 300;

/**
 * Detect a safeoutputs CLI invocation where the binary never runs because the
 * pipe into it was dropped, e.g. `printf '{...}' safeoutputs noop .` instead of
 * `printf '{...}' | safeoutputs noop .`. In the dropped-pipe form `printf`/`echo`
 * consume `safeoutputs`, the tool name and `.` as trailing arguments, print the
 * payload and exit 0, so the failure is indistinguishable from success.
 *
 * @param {string} line - Single transcript line containing `safeoutputs`
 * @returns {boolean}
 */
function isDroppedPipeSafeOutputsCommand(line) {
  let quote = "";
  let writerSeen = false;
  for (let i = 0; i < line.length;) {
    const char = line[i];
    if (quote) {
      if (char === "\\" && quote === '"' && i + 1 < line.length) i += 2;
      else if (char === quote) {
        quote = "";
        i++;
      } else i++;
      continue;
    }
    if (char === "`") {
      writerSeen = false;
      i++;
      continue;
    }
    if (char === "'" || char === '"') {
      quote = char;
      i++;
      continue;
    }
    if (char === "\\" && i + 1 < line.length) {
      i += 2;
      continue;
    }
    if (char === "$" && line[i + 1] === "(") {
      writerSeen = false;
      i += 2;
      continue;
    }
    if (char === ")") {
      writerSeen = false;
      i++;
      continue;
    }
    if ("|;&><".includes(char)) {
      writerSeen = false;
      i++;
      continue;
    }
    if (/\s/.test(char)) {
      i++;
      continue;
    }
    const start = i;
    while (i < line.length && !/\s/.test(line[i]) && !"'\"`|;&><".includes(line[i])) i++;
    const word = line.slice(start, i);
    if (word === "printf" || word === "echo") writerSeen = true;
    else if (word === "safeoutputs") return writerSeen;
  }
  return false;
}

/**
 * Extract `safeoutputs` CLI commands from the agent transcript so that a run
 * ending with zero safe outputs is self-diagnosing: it distinguishes "the agent
 * never tried to emit anything" from "the agent tried and the shell command
 * silently skipped the CLI".
 *
 * @param {string} [stdioLogPathOverride] - Optional explicit transcript path (testing)
 * @returns {ReportBlock[]}
 */
function buildSafeOutputsCliInvocationContext(stdioLogPathOverride) {
  const agentOutputFile = process.env.GH_AW_AGENT_OUTPUT;
  const stdioLogPath = stdioLogPathOverride || (agentOutputFile ? path.join(path.dirname(agentOutputFile), "agent-stdio.log") : "/tmp/gh-aw/agent-stdio.log");

  let logContent;
  try {
    logContent = fs.readFileSync(stdioLogPath, "utf8");
  } catch {
    core.info(`agent-stdio.log not readable at ${stdioLogPath}; skipping safeoutputs CLI invocation context`);
    return [];
  }

  const maskedValues = collectAddMaskedValues(logContent);
  /** @type {string[]} */
  const commands = [];
  const seen = new Set();
  let hasDroppedPipe = false;
  for (const rawLine of iterateLines(logContent)) {
    const line = rawLine.trim();
    if (!line || !line.includes("safeoutputs")) continue;
    if (isAddMaskCommandLine(line)) continue;
    // Only keep lines that look like a shell invocation of the CLI.
    if (!/(^|[|;&(\s"'`])safeoutputs\s+[a-z_][a-z0-9_]*/i.test(line)) continue;
    const redacted = applyAddMaskRedaction(line, maskedValues);
    const truncated = redacted.length > SAFEOUTPUTS_CLI_EXCERPT_MAX_LENGTH ? `${redacted.slice(0, SAFEOUTPUTS_CLI_EXCERPT_MAX_LENGTH)}…` : redacted;
    if (isDroppedPipeSafeOutputsCommand(line)) {
      hasDroppedPipe = true;
    }
    if (seen.has(truncated)) continue;
    seen.add(truncated);
    if (commands.length < SAFEOUTPUTS_CLI_EXCERPT_LIMIT) {
      commands.push(truncated);
    }
  }

  if (commands.length === 0) {
    core.info("No safeoutputs CLI commands found in agent-stdio.log");
    return [];
  }

  core.info(`Found ${commands.length} safeoutputs CLI command(s) in agent-stdio.log${hasDroppedPipe ? " (dropped-pipe pattern detected)" : ""}`);

  const context = [nodes.paragraph([nodes.strong([nodes.code("safeoutputs"), nodes.text(" commands found in the agent transcript:")])]), nodes.codeBlock(commands.join("\n"), "bash")];
  if (hasDroppedPipe) {
    context.push(
      nodes.paragraph([
        nodes.text("A command writes a JSON payload with "),
        nodes.code("printf"),
        nodes.text("/"),
        nodes.code("echo"),
        nodes.text(" but has no "),
        nodes.code("|"),
        nodes.text(" before "),
        nodes.code("safeoutputs"),
        nodes.text(" so the payload was printed and the CLI never ran (exit code 0, no safe output). Pass the payload inline instead: "),
        nodes.code('safeoutputs <tool> \'{"key":"value"}\''),
        nodes.text("."),
      ])
    );
  }
  return context;
}

/** Cascade detection constants */
const CASCADE_WINDOW_MINUTES = 60;
const CASCADE_WINDOW_MS = CASCADE_WINDOW_MINUTES * 60 * 1000;
const CASCADE_THRESHOLD = 10;
const CASCADE_ROLLUP_TITLE = "[aw] Failure cascade detected";
const CASCADE_LABEL = "cascade-suspected";
const CASCADE_ROLLUP_LABEL = "cascade-rollup";
/** Daily-cap rollup constants */
const DAILY_CAP_ROLLUP_TITLE = "[aw] Daily failure issue cap exceeded";
const DAILY_CAP_ROLLUP_LABEL = "daily-cap-exceeded";
/** Matches individual failure issue titles produced by handle_agent_failure */
const FAILURE_TITLE_PATTERN = /^\[aw\] \S.*$/;

/**
 * Ensure a GitHub label exists in the repository, creating it with a deterministic
 * pastel color if it does not exist yet. Failures are non-fatal (logged as warnings).
 * @param {string} owner
 * @param {string} repo
 * @param {string} labelName
 * @returns {Promise<void>}
 */
async function ensureLabelExists(owner, repo, labelName) {
  try {
    await github.rest.issues.getLabel({ owner, repo, name: labelName });
  } catch (err) {
    // 404 → label does not exist, create it
    const statusCode = err && typeof err === "object" && "status" in err ? /** @type {any} */ err.status : undefined;
    if (statusCode !== 404) {
      core.warning(`Could not check label "${labelName}": ${getErrorMessage(err)}`);
      return;
    }
    try {
      // Derive a deterministic pastel color from the label name
      let hash = 0;
      for (let i = 0; i < labelName.length; i++) {
        hash = (hash * 31 + labelName.charCodeAt(i)) >>> 0;
      }
      const r = 128 + (hash & 0x3f);
      const g = 128 + ((hash >> 6) & 0x3f);
      const b = 128 + ((hash >> 12) & 0x3f);
      const color = ((r << 16) | (g << 8) | b).toString(16).padStart(6, "0");
      await github.rest.issues.createLabel({ owner, repo, name: labelName, color });
      core.info(`✓ Created label "${labelName}" (#${color})`);
    } catch (createErr) {
      core.warning(`Could not create label "${labelName}": ${getErrorMessage(createErr)}`);
    }
  }
}

/**
 * Detect whether a failure cascade is active by counting `[aw] *` failure issues
 * created within the last CASCADE_WINDOW_MINUTES minutes.
 *
 * @param {string} owner
 * @param {string} repo
 * @returns {Promise<Array<{number: number, title: string, html_url: string, created_at: string}>>}
 *   Issues that belong to the cascade window (may be empty).
 */
async function findRecentFailureIssues(owner, repo) {
  const windowStart = new Date(Date.now() - CASCADE_WINDOW_MS);
  const since = windowStart.toISOString().slice(0, 19) + "Z"; // e.g. "2026-05-22T02:00:00Z"

  // GitHub search API supports `created:>=YYYY-MM-DDTHH:MM:SSZ`
  const searchQuery = `repo:${owner}/${repo} is:issue is:open ${getIssueLabelQuery()} "[aw]" in:title created:>=${since}`;

  try {
    const result = await github.rest.search.issuesAndPullRequests({
      q: searchQuery,
      per_page: 100,
      sort: "created",
      order: "asc",
    });
    return result.data.items
      .filter(item => FAILURE_TITLE_PATTERN.test(item.title))
      .map(item => ({
        number: item.number,
        title: item.title,
        html_url: item.html_url,
        created_at: item.created_at,
      }));
  } catch (err) {
    core.warning(`Could not query recent failure issues for cascade detection: ${getErrorMessage(err)}`);
    return [];
  }
}

/**
 * Find an existing open cascade rollup issue.
 * @param {string} owner
 * @param {string} repo
 * @returns {Promise<{number: number, html_url: string} | null>}
 */
async function findExistingCascadeRollupIssue(owner, repo) {
  const searchQuery = `repo:${owner}/${repo} is:issue is:open label:${CASCADE_ROLLUP_LABEL} in:title "${CASCADE_ROLLUP_TITLE}"`;
  try {
    const result = await github.rest.search.issuesAndPullRequests({
      q: searchQuery,
      per_page: 1,
    });
    if (result.data.total_count > 0) {
      const item = result.data.items[0];
      return { number: item.number, html_url: item.html_url };
    }
  } catch (err) {
    core.warning(`Could not search for cascade rollup issue: ${getErrorMessage(err)}`);
  }
  return null;
}

/**
 * Find an existing open daily-cap rollup issue, or create one.
 * @param {string} owner
 * @param {string} repo
 * @returns {Promise<{number: number, html_url: string} | null>}
 */
async function findOrCreateDailyCapRollupIssue(owner, repo) {
  const searchQuery = `repo:${owner}/${repo} is:issue is:open ${getIssueLabelQuery()} in:title "${DAILY_CAP_ROLLUP_TITLE}"`;
  try {
    const result = await github.rest.search.issuesAndPullRequests({
      q: searchQuery,
      per_page: 1,
    });
    if (result.data.total_count > 0) {
      const item = result.data.items[0];
      core.info(`Found existing daily cap rollup issue #${item.number}: ${item.html_url}`);
      return { number: item.number, html_url: item.html_url };
    }
  } catch (err) {
    core.warning(`Could not search for daily cap rollup issue: ${getErrorMessage(err)}`);
  }

  // No existing issue found — create one
  /** @type {import("./report_ast.cjs").Report} */
  const report = {
    type: "report",
    title: DAILY_CAP_ROLLUP_TITLE,
    agentTainted: false,
    children: parseReportMarkdown(fs.readFileSync(getPromptPath("daily_cap_rollup_issue.md"), "utf8"), {
      context: {
        cap: FAILURE_ISSUE_CATEGORY_DAILY_CAP,
        window_hours: FAILURE_ISSUE_DEDUP_WINDOW_HOURS,
      },
      agentTainted: false,
    }),
  };

  try {
    await ensureLabelExists(owner, repo, DAILY_CAP_ROLLUP_LABEL);
    const newIssue = await createReportIssue(
      github,
      {
        owner,
        repo,
        title: DAILY_CAP_ROLLUP_TITLE,
        labels: [getIssueLabel(), DAILY_CAP_ROLLUP_LABEL],
        headers: { "X-GitHub-Api-Version": GITHUB_API_VERSION },
      },
      report
    );
    core.info(`✓ Created daily cap rollup issue #${newIssue.data.number}: ${newIssue.data.html_url}`);
    return { number: newIssue.data.number, html_url: newIssue.data.html_url };
  } catch (err) {
    core.warning(`Could not create daily cap rollup issue: ${getErrorMessage(err)}`);
    return null;
  }
}

/**
 * Detect a failure cascade and, when one is active, create/update a rollup issue
 * and add the `cascade-suspected` label to every issue in the cascade window
 * (including the issue that was just created/updated, identified by `triggeringIssueNumber`).
 *
 * A cascade is active when ≥CASCADE_THRESHOLD `[aw] * failed` issues were filed
 * within the last CASCADE_WINDOW_MINUTES minutes.
 *
 * @param {string} owner
 * @param {string} repo
 * @param {number} triggeringIssueNumber - The issue just created or updated by this run
 * @returns {Promise<void>}
 */
async function detectAndHandleFailureCascade(owner, repo, triggeringIssueNumber) {
  try {
    const recentIssues = await findRecentFailureIssues(owner, repo);

    // Ensure the triggering issue is included even if GitHub search indexing lags
    const issueNumbers = new Set(recentIssues.map(i => i.number));
    issueNumbers.add(triggeringIssueNumber);

    if (issueNumbers.size < CASCADE_THRESHOLD) {
      core.info(`Cascade check: ${issueNumbers.size} failure issue(s) in the last ${CASCADE_WINDOW_MINUTES} min (threshold: ${CASCADE_THRESHOLD}) — no cascade`);
      return;
    }

    core.info(`⚠️ Cascade detected: ${issueNumbers.size} failure issues in the last ${CASCADE_WINDOW_MINUTES} min — creating rollup and labeling individual issues`);

    // Ensure required labels exist
    await ensureLabelExists(owner, repo, CASCADE_LABEL);
    await ensureLabelExists(owner, repo, CASCADE_ROLLUP_LABEL);

    // Build rollup body
    const windowStart = new Date(Date.now() - CASCADE_WINDOW_MS);
    /** @param {string} value @returns {import("./report_ast.cjs").ReportInline} */
    const text = value => ({ type: "text", value, agentTainted: false });
    /** @param {string} value @returns {import("./report_ast.cjs").ReportBlock} */
    const paragraph = value => ({ type: "paragraph", children: [text(value)], agentTainted: false });
    /** @param {string} value @param {number} level @returns {import("./report_ast.cjs").ReportBlock} */
    const heading = (value, level) => ({ type: "heading", level, children: [text(value)], agentTainted: false });
    /** @type {import("./report_ast.cjs").ReportBlock[]} */
    const affected = recentIssues.length
      ? [
          {
            type: "list",
            ordered: false,
            items: recentIssues.map(issue => [
              { type: "paragraph", children: [{ type: "link", url: issue.html_url, children: [text(`#${issue.number}`)], agentTainted: false }, text(" — "), { type: "text", value: issue.title, agentTainted: true }] },
            ]),
          },
        ]
      : [paragraph("(none indexed yet — search indexing may lag)")];
    /** @type {import("./report_ast.cjs").Report} */
    const rollupReport = {
      type: "report",
      title: CASCADE_ROLLUP_TITLE,
      agentTainted: false,
      children: [
        heading("⚠️ Failure Cascade Detected", 2),
        {
          type: "paragraph",
          children: [
            { type: "strong", children: [text(`${issueNumbers.size} `), { type: "code", value: "[aw] * failed", agentTainted: false }, text(" issues")] },
            text(" were filed within the last "),
            { type: "strong", children: [text(`${CASCADE_WINDOW_MINUTES} minutes`)] },
            text(` (since ${windowStart.toUTCString()}).`),
          ],
        },
        paragraph("This volume suggests a common root cause (e.g., lockfile drift, provider outage, infrastructure change) rather than isolated workflow failures."),
        heading("Affected Workflows", 3),
        ...affected,
        heading("What to Do", 3),
        {
          type: "list",
          ordered: true,
          items: [
            [paragraph("Identify the common root cause (check recent infra changes, provider status, lockfile drift).")],
            [{ type: "paragraph", children: [text("Once the root cause is resolved, batch-close the "), { type: "code", value: CASCADE_LABEL, agentTainted: false }, text("-labeled issues.")] }],
            [paragraph("Close this rollup issue when the cascade is resolved.")],
          ],
        },
        heading("Labels", 3),
        {
          type: "paragraph",
          children: [
            text("Each individual failure issue in the cascade window has been labeled "),
            { type: "code", value: CASCADE_LABEL, agentTainted: false },
            text(" so you can filter and batch-close them once the root cause is patched."),
          ],
        },
      ],
    };

    // Create or update the cascade rollup issue
    const existing = await findExistingCascadeRollupIssue(owner, repo);
    if (existing) {
      await github.rest.issues.update({
        owner,
        repo,
        issue_number: existing.number,
        body: renderSizedReport(rollupReport).body,
        headers: { "X-GitHub-Api-Version": GITHUB_API_VERSION },
      });
      core.info(`✓ Updated cascade rollup issue #${existing.number}: ${existing.html_url}`);
    } else {
      const newRollup = await createReportIssue(
        github,
        {
          owner,
          repo,
          title: CASCADE_ROLLUP_TITLE,
          labels: [getIssueLabel(), CASCADE_ROLLUP_LABEL],
          headers: { "X-GitHub-Api-Version": GITHUB_API_VERSION },
        },
        rollupReport
      );
      core.info(`✓ Created cascade rollup issue #${newRollup.data.number}: ${newRollup.data.html_url}`);
    }

    // Add cascade-suspected label to every issue in the window
    for (const number of issueNumbers) {
      try {
        await github.rest.issues.addLabels({
          owner,
          repo,
          issue_number: number,
          labels: [CASCADE_LABEL],
        });
        core.info(`✓ Labeled issue #${number} with "${CASCADE_LABEL}"`);
      } catch (labelErr) {
        core.warning(`Could not label issue #${number} with "${CASCADE_LABEL}": ${getErrorMessage(labelErr)}`);
      }
    }
  } catch (err) {
    core.warning(`Cascade detection failed (non-fatal): ${getErrorMessage(err)}`);
  }
}

/**
 * Handle agent job failure by creating or updating a failure tracking issue
 * This script is called from the conclusion job when the agent job has failed
 * or when the agent succeeded but produced no safe outputs
 */
async function isInvalidatedPRMergeCheckout() {
  const prNumber = context.payload?.pull_request?.number;
  if (process.env.GH_AW_DEFAULT_CHECKOUT_USES_TRIGGER_REF !== "true" || context.eventName !== "pull_request" || typeof prNumber !== "number" || !Number.isSafeInteger(prNumber) || context.ref !== `refs/pull/${prNumber}/merge`) {
    core.debug("PR merge-ref invalidation check skipped: requires a pull_request merge ref and compiler-confirmed default checkout");
    return false;
  }

  try {
    core.debug(`Checking PR #${prNumber} for merge-ref checkout invalidation`);
    const { owner, repo } = context.repo;
    const { data: pr } = process.env.GH_AW_ISSUE_ONLY === "true" ? await github.rest.issues.get({ owner, repo, issue_number: prNumber }) : await github.rest.pulls.get({ owner, repo, pull_number: prNumber });
    if (pr.state !== "closed" || !pr.closed_at) {
      core.debug("PR merge-ref invalidation not confirmed: PR is not closed with a closure timestamp");
      return false;
    }
    const closedAt = Date.parse(pr.closed_at);
    if (!Number.isFinite(closedAt)) {
      core.debug("PR merge-ref invalidation not confirmed: invalid PR closure timestamp");
      return false;
    }
    const jobs = await github.paginate(github.rest.actions.listJobsForWorkflowRun, { owner, repo, run_id: context.runId, per_page: 100 });
    const candidate = jobs.find(
      job =>
        job.name === "agent" &&
        job.conclusion === "failure" &&
        job.steps?.some(step => {
          if (step.name !== "Checkout repository (gh-aw default)" || step.conclusion !== "failure" || !step.completed_at) {
            return false;
          }
          const completedAt = Date.parse(step.completed_at);
          if (Number.isFinite(completedAt)) {
            core.debug(`PR merge-ref checkout timing: closed_at=${new Date(closedAt).toISOString()}, checkout_completed_at=${new Date(completedAt).toISOString()}`);
          } else {
            core.debug("PR merge-ref invalidation not confirmed: invalid checkout completion timestamp");
          }
          return Number.isFinite(completedAt) && closedAt <= completedAt;
        })
    );
    if (!candidate) {
      core.debug("PR merge-ref invalidation not confirmed: no failed default checkout completed at or after PR closure");
      return false;
    }
    const { data: logs } = await github.rest.actions.downloadJobLogsForWorkflowRun({ owner, repo, job_id: candidate.id });
    if (typeof logs !== "string" && !(logs instanceof ArrayBuffer) && !(logs instanceof Uint8Array)) {
      core.debug("PR merge-ref invalidation not confirmed: unsupported job log response");
      return false;
    }
    const logText = typeof logs === "string" ? logs : Buffer.from(logs instanceof ArrayBuffer ? new Uint8Array(logs) : logs).toString("utf8");
    const invalidated = logText.includes(`fatal: couldn't find remote ref refs/pull/${prNumber}/merge`);
    core.debug(`PR merge-ref invalidation ${invalidated ? "confirmed: missing merge ref after closure" : "not confirmed: missing-ref evidence unavailable"}`);
    return invalidated;
  } catch (error) {
    const message = getErrorMessage(error);
    if (error?.status === 403 || /Resource not accessible/i.test(message)) {
      core.warning(`Could not check PR merge-ref invalidation; ensure the conclusion job grants actions: read and pull-requests: read: ${message}`);
    } else {
      core.warning(`Could not check PR merge-ref invalidation: ${message}`);
    }
    return false;
  }
}

async function isDeletedPRHeadDuringRun() {
  if (process.env.GH_AW_ISSUE_ONLY === "true") return false;
  const eventPR = context.payload?.pull_request;
  const number = eventPR?.number;
  const head = eventPR?.head;
  const headRepo = head?.repo;
  if (!["pull_request", "pull_request_target"].includes(context.eventName) || typeof number !== "number" || !Number.isSafeInteger(number) || number <= 0 || !head?.ref || !headRepo?.id || !headRepo.owner?.login || !headRepo.name) {
    core.debug("PR head deletion not confirmed: missing or invalid pull request context");
    return false;
  }

  try {
    const { owner, repo } = context.repo;
    core.debug(`Checking PR #${number} head deletion during workflow run ${context.runId}`);
    const { data: pr } = await github.rest.pulls.get({ owner, repo, pull_number: number });
    const closedAt = Date.parse(pr.closed_at || "");
    if (pr.state !== "closed" || !Number.isFinite(closedAt) || pr.head?.ref !== head.ref || pr.head?.repo?.id !== headRepo.id) {
      core.debug("PR head deletion not confirmed: PR is not closed with a valid closure timestamp and matching head");
      return false;
    }
    const { data: run } = await github.rest.actions.getWorkflowRun({ owner, repo, run_id: context.runId });
    const startedAt = Date.parse(run.run_started_at || "");
    if (!Number.isFinite(startedAt)) {
      core.debug("PR head deletion not confirmed: invalid workflow run start timestamp");
      return false;
    }
    const events = await github.paginate(github.rest.issues.listEvents, { owner, repo, issue_number: number, per_page: 100 });
    if (!Array.isArray(events)) {
      core.debug("PR head deletion not confirmed: unsupported issue event response");
      return false;
    }
    const headEvents = events.filter(event => event.event === "head_ref_deleted" || event.event === "head_ref_restored");
    if (headEvents.some(event => !Number.isFinite(Date.parse(event.created_at)))) {
      core.debug("PR head deletion not confirmed: invalid head lifecycle event timestamp");
      return false;
    }
    const latest = headEvents.sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at))[0];
    const deletedAt = Date.parse(latest?.created_at || "");
    if (!Number.isFinite(deletedAt)) {
      core.debug("PR head deletion not confirmed: no head lifecycle event available");
      return false;
    }
    const observedAt = Date.now();
    const closureWithinRun = Number.isFinite(closedAt) && closedAt >= startedAt && closedAt <= observedAt;
    const deletionWithinRun = Number.isFinite(deletedAt) && deletedAt >= startedAt && deletedAt <= observedAt;
    const confirmed =
      closureWithinRun &&
      latest?.event === "head_ref_deleted" &&
      deletionWithinRun &&
      !headEvents.some(event => {
        if (event.event !== "head_ref_restored") return false;
        const restoredAt = Date.parse(event.created_at);
        return Number.isFinite(restoredAt) && restoredAt >= deletedAt;
      });
    core.debug(`PR head deletion ${confirmed ? "confirmed" : "not confirmed"}: ${JSON.stringify({ startedAt, observedAt, closedAt, latestHeadEvent: latest.event, latestHeadEventAt: deletedAt, closureWithinRun, deletionWithinRun })}`);
    return confirmed;
  } catch (error) {
    core.warning(`Could not confirm deleted PR head branch during workflow run: ${getErrorMessage(error)}`);
    return false;
  }
}

async function main() {
  try {
    // Get workflow context
    const workflowName = process.env.GH_AW_WORKFLOW_NAME || "unknown";
    const workflowID = process.env.GH_AW_WORKFLOW_ID || "unknown";
    const agentConclusion = process.env.GH_AW_AGENT_CONCLUSION || "";
    const activationResult = process.env.GH_AW_ACTIVATION_RESULT || "";
    const runUrl = process.env.GH_AW_RUN_URL || "";
    const workflowSource = process.env.GH_AW_WORKFLOW_SOURCE || "";
    const workflowSourceURL = process.env.GH_AW_WORKFLOW_SOURCE_URL || "";
    const secretVerificationResult = process.env.GH_AW_SECRET_VERIFICATION_RESULT || "";
    const engineSecretFailureMessage = process.env.GH_AW_ENGINE_SECRET_FAILURE_MESSAGE || "";
    const hasSecretVerificationFailed = secretVerificationResult === "failed";
    const assignmentErrors = process.env.GH_AW_ASSIGNMENT_ERRORS || "";
    const assignmentErrorCount = process.env.GH_AW_ASSIGNMENT_ERROR_COUNT || "0";
    const assignCopilotErrors = process.env.GH_AW_ASSIGN_COPILOT_ERRORS || "";
    const assignCopilotFailureCount = process.env.GH_AW_ASSIGN_COPILOT_FAILURE_COUNT || "0";
    const skillInstallErrors = process.env.GH_AW_SKILL_INSTALL_ERRORS || "";
    const skillInstallFailureCount = process.env.GH_AW_SKILL_INSTALL_FAILURE_COUNT || "0";
    const createDiscussionErrors = process.env.GH_AW_CREATE_DISCUSSION_ERRORS || "";
    const createDiscussionErrorCount = process.env.GH_AW_CREATE_DISCUSSION_ERROR_COUNT || "0";
    const codePushFailureErrors = process.env.GH_AW_CODE_PUSH_FAILURE_ERRORS || "";
    const codePushFailureCount = process.env.GH_AW_CODE_PUSH_FAILURE_COUNT || "0";
    const checkoutPRSuccess = process.env.GH_AW_CHECKOUT_PR_SUCCESS || "";
    const timeoutMinutes = process.env.GH_AW_TIMEOUT_MINUTES || "";
    const { aiCredits, maxAICredits, aiCreditsRateLimitError: detectedAICreditsRateLimitError, maxAICreditsExceeded } = resolveAICreditsFailureState();
    const aiCreditsRateLimitError = agentConclusion === "failure" && detectedAICreditsRateLimitError;
    const inferenceAccessError = process.env.GH_AW_INFERENCE_ACCESS_ERROR === "true";
    const modelEndpointMismatchSignal = process.env.GH_AW_MODEL_ENDPOINT_MISMATCH_ERROR === "true";
    let unifiedFailureEvents = modelEndpointMismatchSignal ? readUnifiedFailureEvents() : undefined;
    const signaledModelEndpointMismatch = unifiedFailureEvents ? readModelEndpointMismatch(unifiedFailureEvents) : undefined;
    // A sub-agent that hit a mismatch and recovered does not fail a successful run;
    // only a failed agent job or startup mismatch evidence is reported.
    const modelEndpointMismatchError = modelEndpointMismatchSignal && (agentConclusion !== "success" || signaledModelEndpointMismatch?.phase === "startup");
    const copilotOrgBillingError = !maxAICreditsExceeded && detectCopilotOrgBillingErrorFromLog();
    const copilotAgentNotFound = detectCopilotAgentNotFoundFromLog();
    const mcpPolicyError = process.env.GH_AW_MCP_POLICY_ERROR === "true";
    const agenticEngineTimeout = process.env.GH_AW_AGENTIC_ENGINE_TIMEOUT === "true";
    const modelNotSupportedError = process.env.GH_AW_MODEL_NOT_SUPPORTED_ERROR === "true";
    const http400ResponseError = process.env.GH_AW_HTTP_400_RESPONSE_ERROR === "true";
    const maxCacheMissesExceeded = process.env.GH_AW_MAX_CACHE_MISSES_EXCEEDED === "true" && agentConclusion === "failure";
    const unknownModelAICreditsFromOutput = process.env.GH_AW_UNKNOWN_MODEL_AI_CREDITS === "true";
    const unknownModelAICreditsFromAudit = parseUnknownModelAICreditsFromAuditLog();
    const unknownModelAICredits = unknownModelAICreditsFromAudit || (unknownModelAICreditsFromOutput && agentConclusion === "failure");
    const missingModelPricingError = process.env.GH_AW_MISSING_MODEL_PRICING_ERROR === "true" && agentConclusion === "failure";
    const missingModelPricingModelName = process.env.GH_AW_MISSING_MODEL_PRICING_MODEL_NAME || "";
    const shellExpansionGuardRejected = process.env.GH_AW_SHELL_EXPANSION_GUARD_REJECTED === "true" && agentConclusion === "failure";
    const pushRepoMemoryResult = process.env.GH_AW_PUSH_REPO_MEMORY_RESULT || "";
    const reportFailureAsIssue = parseBoolTemplatable(process.env.GH_AW_FAILURE_REPORT_AS_ISSUE, true);
    // Parse included categories filter for report-failure-as-issue (optional JSON array of category strings)
    const failureCategoriesFilterRaw = process.env.GH_AW_FAILURE_CATEGORIES_FILTER || "";
    /** @type {any} */
    let failureCategoriesFilter = null;
    if (failureCategoriesFilterRaw) {
      try {
        failureCategoriesFilter = JSON.parse(failureCategoriesFilterRaw);
        if (!Array.isArray(failureCategoriesFilter)) {
          core.warning(`GH_AW_FAILURE_CATEGORIES_FILTER is not an array, ignoring: ${failureCategoriesFilterRaw}`);
          failureCategoriesFilter = null;
        } else {
          core.info(`Failure categories include filter enabled: ${failureCategoriesFilter.join(", ")}`);
        }
      } catch (parseError) {
        core.warning(`Failed to parse GH_AW_FAILURE_CATEGORIES_FILTER, ignoring: ${getErrorMessage(parseError)}`);
        failureCategoriesFilter = null;
      }
    }
    // Parse excluded categories filter for report-failure-as-issue (optional JSON array of category strings)
    const failureExcludedCategoriesFilterRaw = process.env.GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER || "";
    /** @type {any} */
    let failureExcludedCategoriesFilter = null;
    if (failureExcludedCategoriesFilterRaw) {
      try {
        failureExcludedCategoriesFilter = JSON.parse(failureExcludedCategoriesFilterRaw);
        if (!Array.isArray(failureExcludedCategoriesFilter)) {
          core.warning(`GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER is not an array, ignoring: ${failureExcludedCategoriesFilterRaw}`);
          failureExcludedCategoriesFilter = null;
        } else {
          core.info(`Failure categories exclude filter enabled: ${failureExcludedCategoriesFilter.join(", ")}`);
        }
      } catch (parseError) {
        core.warning(`Failed to parse GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER, ignoring: ${getErrorMessage(parseError)}`);
        failureExcludedCategoriesFilter = null;
      }
    }
    // Feature flags: control whether missing_tool/missing_data signals trigger agent failure handling.
    // Defaults to true (new behavior); set to false to restore pre-2026 behavior where these signals
    // are only shown in output footers / separate issues without activating the failure code path.
    const missingToolReportAsFailure = process.env.GH_AW_MISSING_TOOL_REPORT_AS_FAILURE !== "false";
    const missingDataReportAsFailure = process.env.GH_AW_MISSING_DATA_REPORT_AS_FAILURE !== "false";
    // GitHub App token minting failures from the safe_outputs job, conclusion job, and activation job.
    // Any of these being "true" indicates a GitHub App authentication configuration error.
    const safeOutputsAppTokenMintingFailed = process.env.GH_AW_SAFE_OUTPUTS_APP_TOKEN_MINTING_FAILED === "true";
    const conclusionAppTokenMintingFailed = process.env.GH_AW_CONCLUSION_APP_TOKEN_MINTING_FAILED === "true";
    const activationAppTokenMintingFailed = process.env.GH_AW_ACTIVATION_APP_TOKEN_MINTING_FAILED === "true";
    const hasAppTokenMintingFailed = safeOutputsAppTokenMintingFailed || conclusionAppTokenMintingFailed || activationAppTokenMintingFailed;
    // Lockdown check failure from the activation job — set when validate_lockdown_requirements fails.
    // The agent is skipped in this case, but the conclusion job still runs to report the failure.
    const hasLockdownCheckFailed = process.env.GH_AW_LOCKDOWN_CHECK_FAILED === "true";
    // OAuth token check failure from the activation job — set when check_oauth_tokens.sh detects
    // a gho_... OAuth token in COPILOT_GITHUB_TOKEN, GH_AW_GITHUB_TOKEN, or GH_AW_GITHUB_MCP_SERVER_TOKEN.
    // The agent is skipped in this case; the conclusion job runs to surface remediation guidance.
    const hasOAuthTokenCheckFailed = process.env.GH_AW_OAUTH_TOKEN_CHECK_FAILED === "true";
    // Stale lock file check failure from the activation job — set when the frontmatter hash
    // stored in the compiled .lock.yml no longer matches the source .md file.
    // The agent is skipped in this case; the conclusion job runs to surface remediation guidance.
    const hasStaleLockFileFailed = process.env.GH_AW_STALE_LOCK_FILE_FAILED === "true";
    const hasDailyAICExceeded = process.env.GH_AW_DAILY_AI_CREDITS_EXCEEDED === "true";
    const dailyAICGuardrailStatus = process.env.GH_AW_DAILY_AI_CREDITS_GUARDRAIL_STATUS || "";
    const dailyAICGuardrailError = process.env.GH_AW_DAILY_AI_CREDITS_GUARDRAIL_ERROR || "";
    const hasDailyAICGuardrailError = dailyAICGuardrailStatus === "structural_error" || dailyAICGuardrailStatus === "transient_error";
    // When continue-on-error is configured for max-daily-ai-credits, unknown/unverifiable
    // accounting is a warning: the guardrail step does not block the agent job, so an unknown
    // status alone must not be treated as an agent-failure trigger or reported with fail-closed
    // wording that claims the agent was never started.
    const dailyAICContinueOnError = process.env.GH_AW_DAILY_AI_CREDITS_CONTINUE_ON_ERROR === "true";
    const dailyAICGuardrailErrorIsFailure = hasDailyAICGuardrailError && !dailyAICContinueOnError;
    const dailyAICTotal = process.env.GH_AW_DAILY_AI_CREDITS_TOTAL || "";
    const dailyAICEstimated = process.env.GH_AW_DAILY_AI_CREDITS_ESTIMATED || "";
    const dailyAICThreshold = process.env.GH_AW_DAILY_AI_CREDITS_THRESHOLD || "";
    // Cache-memory availability flag — set when cache-memory is configured for the workflow.
    // Used to detect cache-miss misconfigurations reported by the agent.
    const cacheMemoryEnabled = process.env.GH_AW_CACHE_MEMORY_ENABLED === "true";
    const cacheMemoryRestored = cacheMemoryEnabled ? resolveCacheMemoryRestored() : false;

    // Collect repo-memory validation errors from all memory configurations
    const repoMemoryValidationErrors = [];
    const repoMemoryPatchSizeExceededIDs = [];
    for (const key in process.env) {
      if (key.startsWith("GH_AW_REPO_MEMORY_VALIDATION_FAILED_")) {
        const memoryID = key.replace("GH_AW_REPO_MEMORY_VALIDATION_FAILED_", "");
        const failed = process.env[key] === "true";
        if (failed) {
          const errorKey = `GH_AW_REPO_MEMORY_VALIDATION_ERROR_${memoryID}`;
          const errorMessage = process.env[errorKey] || "Unknown validation error";
          repoMemoryValidationErrors.push({ memoryID, errorMessage });
        }
      }
      if (key.startsWith("GH_AW_REPO_MEMORY_PATCH_SIZE_EXCEEDED_")) {
        const memoryID = key.replace("GH_AW_REPO_MEMORY_PATCH_SIZE_EXCEEDED_", "");
        if (process.env[key] === "true") {
          repoMemoryPatchSizeExceededIDs.push(memoryID);
        }
      }
    }

    core.info(`Agent conclusion: ${agentConclusion}`);
    core.info(`Workflow name: ${workflowName}`);
    core.info(`Workflow ID: ${workflowID}`);
    core.info(`Secret verification result: ${secretVerificationResult}`);
    core.info(`Engine secret failure message: ${engineSecretFailureMessage ? "(set)" : "(none)"}`);
    core.info(`Assignment error count: ${assignmentErrorCount}`);
    core.info(`Assign copilot failure count: ${assignCopilotFailureCount}`);
    core.info(`Skill install failure count: ${skillInstallFailureCount}`);
    core.info(`Create discussion error count: ${createDiscussionErrorCount}`);
    core.info(`Code push failure count: ${codePushFailureCount}`);
    core.info(`Checkout PR success: ${checkoutPRSuccess}`);
    core.info(`AI credits: ${aiCredits || "(none)"}`);
    core.info(`Configured max AI credits: ${maxAICredits || "(none)"}`);
    core.info(`AI credits rate-limit error: ${aiCreditsRateLimitError}`);
    core.info(`Max AI credits exceeded (harness budget abort): ${maxAICreditsExceeded}`);
    core.info(`Daily workflow AIC guardrail exceeded: ${hasDailyAICExceeded}`);
    core.info(`Daily workflow AIC guardrail status: ${dailyAICGuardrailStatus || "(none)"}; error detail: ${dailyAICGuardrailError ? "(set)" : "(none)"}`);
    core.info(`Daily workflow AIC guardrail continue-on-error (warning mode): ${dailyAICContinueOnError}`);
    core.info(`Inference access error: ${inferenceAccessError}`);
    core.info(`MCP policy error: ${mcpPolicyError}`);
    core.info(`Agentic engine timeout: ${agenticEngineTimeout}`);
    core.info(`Model not supported error: ${modelNotSupportedError}`);
    core.info(`HTTP 400 response error: ${http400ResponseError}`);
    core.info(`Unknown model AI credits error: ${unknownModelAICredits}`);
    core.info(`Unknown model AI credits sources (audit/output): ${unknownModelAICreditsFromAudit}/${unknownModelAICreditsFromOutput}`);
    core.info(`Missing model pricing error: ${missingModelPricingError} (model: ${missingModelPricingModelName || "(unknown)"})`);
    core.info(`Shell expansion guard rejected: ${shellExpansionGuardRejected}`);
    core.info(`Push repo-memory result: ${pushRepoMemoryResult}`);
    core.info(`App token minting failed (safe_outputs/conclusion/activation): ${safeOutputsAppTokenMintingFailed}/${conclusionAppTokenMintingFailed}/${activationAppTokenMintingFailed}`);
    core.info(`Lockdown check failed: ${hasLockdownCheckFailed}`);
    core.info(`OAuth token check failed: ${hasOAuthTokenCheckFailed}`);
    core.info(`Stale lock file check failed: ${hasStaleLockFileFailed}`);
    core.info(`Cache memory enabled: ${cacheMemoryEnabled}`);
    core.info(`Cache memory restored (from restore outputs): ${cacheMemoryRestored}`);
    core.info(`Missing tool report-as-failure: ${missingToolReportAsFailure}`);
    core.info(`Missing data report-as-failure: ${missingDataReportAsFailure}`);

    // Check if the agent timed out.
    // A job-level timeout can also be reported as "cancelled"; check annotations below.
    // A step-level timeout (timeout-minutes on the engine execution step) is detected by
    // the detect-copilot-errors step which checks for SIGTERM/SIGKILL/SIGINT signals
    // in the engine output and sets the agentic_engine_timeout output.
    let isTimedOut = (agentConclusion === "timed_out" || agenticEngineTimeout) && !shellExpansionGuardRejected;

    // Check if there are assignment errors (regardless of agent job status).
    // Use assignment_errors as the single source of truth because it includes
    // both hard failures and skipped(ignore-if-error) assignment errors.
    const hasAssignmentErrors = assignmentErrors.split("\n").some(line => line.trim());

    // Check if there are copilot assignment failures for created issues (regardless of agent job status)
    const hasAssignCopilotFailures = parseInt(assignCopilotFailureCount, 10) > 0;

    // Check if any frontmatter skill installs failed (regardless of agent job status)
    const hasSkillInstallFailures = parseInt(skillInstallFailureCount, 10) > 0;
    const hasActivationFailure =
      activationResult === "failure" &&
      !hasAppTokenMintingFailed &&
      !hasLockdownCheckFailed &&
      !hasOAuthTokenCheckFailed &&
      !hasStaleLockFileFailed &&
      !hasSecretVerificationFailed &&
      !hasDailyAICExceeded &&
      !dailyAICGuardrailErrorIsFailure &&
      !hasSkillInstallFailures;
    const checkoutError = process.env.GH_AW_CHECKOUT_ERROR || "";
    const hasCheckoutFailure = checkoutError !== "";

    // Check if there are create_discussion errors (regardless of agent job status)
    const hasCreateDiscussionErrors = parseInt(createDiscussionErrorCount, 10) > 0;

    // Check if there are code-push failures (regardless of agent job status)
    const hasCodePushFailures = parseInt(codePushFailureCount, 10) > 0;

    // Check if the push_repo_memory job itself failed (e.g. permission or config errors)
    const hasPushRepoMemoryFailure = pushRepoMemoryResult === "failure";

    // Check if agent succeeded but produced no safe outputs
    let hasMissingSafeOutputs = false;
    let hasOnlyNoopOutputs = false;
    let hasReportIncomplete = false;
    let reportIncompleteItems = [];
    // Tracks the case where agentConclusion is "failure" but the agent completed its work
    // successfully (terminal_reason: completed) and produced valid non-noop safe outputs.
    // This is a false-positive failure caused by a transient error after the agent's task
    // was done (e.g., post-processing step or AI model server returning a spurious error).
    let hasCompletedDespiteJobFailure = false;
    const { loadAgentOutput } = require("./load_agent_output.cjs");
    let agentOutputResult;
    try {
      agentOutputResult = loadAgentOutput();
    } catch (error) {
      if (process.env.GH_AW_WORK_QUEUE_ENABLED !== "true") throw error;
      // Invalid queue output is not authority. Infrastructure failure reporting
      // still needs to inspect the native triggering event and failed job.
      core.warning(`Unable to read queue-scoped agent output for failure diagnostics: ${getErrorMessage(error)}`);
      agentOutputResult = { success: false, items: [] };
    }
    const taskCompleteRegistrationIssueOnlyReportIncomplete = agentOutputResult.success && shouldIgnoreTaskCompleteRegistrationReports(agentOutputResult.items);
    const collectorEmptyOutputCause = agentOutputResult.success ? agentOutputResult.collectorEmptyOutputCause : undefined;
    let failureDiagnostics;
    if (agentConclusion === "cancelled" && collectorEmptyOutputCause === "agent_startup_failure") {
      failureDiagnostics = await getFailedAgentDiagnostics({ startupFailure: true });
      isTimedOut = isTimedOut || (Boolean(failureDiagnostics.isTimedOut) && !shellExpansionGuardRejected);
    }
    const isCancelledEmptyOutput =
      agentConclusion === "cancelled" &&
      !isTimedOut &&
      (collectorEmptyOutputCause === "missing_terminal_safe_output" ||
        (collectorEmptyOutputCause === "agent_startup_failure" && failureDiagnostics?.cancelledWithoutTimeout === true && !modelEndpointMismatchError && !modelNotSupportedError));

    if (agentConclusion === "success") {
      if (!agentOutputResult.success || !agentOutputResult.items || agentOutputResult.items.length === 0) {
        hasMissingSafeOutputs = true;
        core.info("Agent succeeded but produced no safe outputs");
      } else {
        const hasNoopOutput = agentOutputResult.items.some(item => item.type === "noop");
        const taskOutputItems = agentOutputResult.items.filter(item => item.type !== "noop" && item.type !== "request_continuation");
        if (taskOutputItems.length === 0 && hasNoopOutput) {
          hasOnlyNoopOutputs = true;
          core.info("Agent succeeded with only noop outputs - this is not a failure");
        }
      }
    } else if (agentConclusion === "failure") {
      // The agent may have called noop successfully but the AI model server subsequently
      // returned a transient error (e.g. "Response was interrupted due to a server error"),
      // causing exit code 1. In that case we should not report a failure issue since the
      // agent completed its intended work.
      if (agentOutputResult.success && agentOutputResult.items && agentOutputResult.items.length > 0) {
        const hasNoopOutput = agentOutputResult.items.some(item => item.type === "noop");
        const taskOutputItems = agentOutputResult.items.filter(item => item.type !== "noop" && item.type !== "request_continuation");
        if (taskOutputItems.length === 0 && hasNoopOutput) {
          hasOnlyNoopOutputs = true;
          core.info("Agent failed with exit code 1 but produced only noop outputs - treating as successful no-action (transient AI model error)");
        } else if (taskOutputItems.length > 0 && !taskOutputItems.some(item => item.type === "report_incomplete" && !isTaskCompleteRegistrationIssue(item))) {
          // The agent produced valid non-noop safe outputs (e.g. create_discussion) but the
          // job exit code is non-zero. If terminal_reason: completed is present in the log,
          // the failure was a transient error after the agent finished its task — do not report
          // a failure issue.
          if (hasAgentTerminalReasonCompleted()) {
            hasCompletedDespiteJobFailure = true;
            core.info("Agent failed with exit code 1 but completed successfully (terminal_reason: completed) with valid safe outputs — treating as completed (transient AI model error)");
          }
        }
      }
    }

    // Check if the agent emitted report_incomplete — a first-class signal that the task
    // could not be performed (e.g., MCP crash, missing auth, inaccessible repo).
    // This activates failure handling even when the agent exited 0 and emitted other
    // safe outputs such as add_comment, preventing a tool-failure narrative from being
    // classified as a successful review or other completed task.
    if (agentOutputResult.success && agentOutputResult.items && agentOutputResult.items.length > 0) {
      // Cancellation can interrupt the agent before it starts or emits a terminal safe output.
      reportIncompleteItems = agentOutputResult.items.filter(item => item.type === "report_incomplete" && !(isCancelledEmptyOutput && item.reason === collectorEmptyOutputCause));
      if (reportIncompleteItems.length > 0) {
        if (taskCompleteRegistrationIssueOnlyReportIncomplete) {
          core.info("Ignoring report_incomplete signal(s) caused only by task_complete registration trouble after successful task-level outputs");
        } else {
          hasReportIncomplete = true;
          core.info(`Agent emitted ${reportIncompleteItems.length} report_incomplete signal(s) - activating failure handling`);
        }
      }
    }

    // Check if the agent emitted missing_tool messages — treated as agent failures so they
    // are surfaced in the failure issue comment rather than only in the output footer.
    let hasMissingTool = false;
    if (missingToolReportAsFailure && agentOutputResult.items) {
      const missingToolItems = agentOutputResult.items.filter(item => normalizeSafeOutputName(item.type) === "report_missing_tool" && item.reason);
      if (missingToolItems.length > 0) {
        hasMissingTool = true;
        core.info(`Agent emitted ${missingToolItems.length} missing_tool message(s) - activating failure handling`);
      }
    } else if (!missingToolReportAsFailure) {
      core.info("Missing tool report-as-failure is disabled - missing_tool signals will not trigger failure handling");
    }

    // Check if the agent emitted missing_data messages — treated as agent failures so they
    // are surfaced in the failure issue comment rather than only in the output footer.
    let hasMissingData = false;
    if (missingDataReportAsFailure && agentOutputResult.items) {
      const missingDataItems = agentOutputResult.items.filter(item => normalizeSafeOutputName(item.type) === "report_missing_data" && item.reason);
      if (missingDataItems.length > 0) {
        hasMissingData = true;
        core.info(`Agent emitted ${missingDataItems.length} missing_data message(s) - activating failure handling`);
      }
    } else if (!missingDataReportAsFailure) {
      core.info("Missing data report-as-failure is disabled - missing_data signals will not trigger failure handling");
    }

    const engineId = String(process.env.GH_AW_ENGINE_ID || "")
      .trim()
      .toLowerCase();
    const toolDenialsExceededEvents = engineId === "copilot" ? loadToolDenialsExceededEvents() : [];
    const hasToolDenialsExceeded = toolDenialsExceededEvents.length > 0;
    if (hasToolDenialsExceeded) {
      core.info(`Detected ${toolDenialsExceededEvents.length} guard.tool_denials_exceeded event(s) from Copilot SDK events.jsonl`);
    }
    const hasEngineRateLimit429 = agentConclusion === "failure" && !maxAICreditsExceeded && !aiCreditsRateLimitError && detectEngineRateLimit429Failure();

    // Detect cache-miss misconfiguration: the agent reported a missing_data with reason
    // "cache_memory_miss" after a cache restore matched. Check required input,
    // paths, and keys; a restore match does not guarantee the expected file exists.
    // Check for items regardless of agentOutputResult.success so that cache-miss signals
    // emitted alongside other output are not missed when the agent job also fails.
    let hasCacheMissMisconfiguration = false;
    if (cacheMemoryEnabled && cacheMemoryRestored && agentOutputResult.items) {
      const cacheMissItems = agentOutputResult.items.filter(item => normalizeSafeOutputName(item.type) === "report_missing_data" && item.reason === "cache_memory_miss");
      if (cacheMissItems.length > 0) {
        hasCacheMissMisconfiguration = true;
        core.info(`Cache-miss misconfiguration detected: ${cacheMissItems.length} missing_data item(s) with reason "cache_memory_miss" after cache restore matched an existing key`);
      }
    } else if (cacheMemoryEnabled && !cacheMemoryRestored) {
      core.info("Cache-memory is configured but no cache restore match was found; optional state can use the workflow's cold-start fallback, while reported missing required data still activates failure handling");
    }

    let deletedPRHeadMissingCompletion = false;
    if (
      agentConclusion === "success" &&
      collectorEmptyOutputCause === "missing_terminal_safe_output" &&
      agentOutputResult.collectorFailureCause === "missing_terminal_safe_output" &&
      agentOutputResult.items?.length === 1 &&
      reportIncompleteItems.length === 1 &&
      reportIncompleteItems[0].reason === collectorEmptyOutputCause &&
      !modelEndpointMismatchError &&
      !modelNotSupportedError &&
      (await isDeletedPRHeadDuringRun())
    ) {
      failureDiagnostics ??= await getFailedAgentDiagnostics();
      if (!failureDiagnostics.attributionUnavailable && failureDiagnostics.agentConclusion === "success" && !failureDiagnostics.secretRedactionFailed) {
        deletedPRHeadMissingCompletion = true;
        hasReportIncomplete = false;
        reportIncompleteItems = [];
        core.info("PR closed and its head branch was deleted during workflow run; skipping missing completion failure");
      }
    }

    // Only proceed if the agent job actually failed OR timed out OR there are assignment errors OR
    // create_discussion errors OR code-push failures OR push_repo_memory failed OR missing safe outputs
    // OR a GitHub App token minting step failed OR the lockdown check failed OR copilot assignment failed
    // OR the stale lock file check failed OR the agent reported task incompletion via report_incomplete
    // OR a cache-miss was detected after cache restore succeeded (configuration problem)
    // OR the agent reported missing tools or missing data (treated as agent failures by default)
    // OR the secret validation step failed (engine secret missing)
    // BUT skip if we only have noop outputs (that's a successful no-action scenario)
    if (
      agentConclusion !== "failure" &&
      !isTimedOut &&
      !hasSecretVerificationFailed &&
      !hasAssignmentErrors &&
      !hasAssignCopilotFailures &&
      !hasSkillInstallFailures &&
      !hasCheckoutFailure &&
      !hasCreateDiscussionErrors &&
      !hasCodePushFailures &&
      !hasPushRepoMemoryFailure &&
      !hasMissingSafeOutputs &&
      !hasAppTokenMintingFailed &&
      !hasLockdownCheckFailed &&
      !hasOAuthTokenCheckFailed &&
      !hasStaleLockFileFailed &&
      !hasDailyAICExceeded &&
      !dailyAICGuardrailErrorIsFailure &&
      !hasActivationFailure &&
      !hasReportIncomplete &&
      !hasCacheMissMisconfiguration &&
      !aiCreditsRateLimitError &&
      !maxAICreditsExceeded &&
      !hasMissingTool &&
      !hasMissingData &&
      !hasToolDenialsExceeded &&
      !modelEndpointMismatchError
    ) {
      core.info(
        `Agent job did not fail and no assignment/discussion/code-push/push-repo-memory/app-token/lockdown/oauth-token-check/stale-lock-file/activation/daily-workflow-aic/daily-workflow-aic-accounting/ai-credits/max-ai-credits-exceeded/report-incomplete/cache-miss/missing-tool/missing-data/tool-denials-exceeded/secret-verification errors and has safe outputs (conclusion: ${agentConclusion}), skipping failure handling`
      );
      return;
    }

    failureDiagnostics ??= await getFailedAgentDiagnostics({ startupFailure: collectorEmptyOutputCause === "agent_startup_failure" });
    const detectionApproved = process.env.GH_AW_DETECTION_ACCEPTED === "true" && process.env.GH_AW_DETECTION_CONCLUSION === "success";
    if (hasReportIncomplete) {
      const message = buildReportIncompleteFailureMessage(reportIncompleteItems, { runId: context.runId, secretRedactionFailed: failureDiagnostics.secretRedactionFailed, detectionApproved, collectorEmptyOutputCause });
      // Continue after marking the step failed so optional issue reporting can still run.
      // eslint-disable-next-line gh-aw-custom/require-return-after-core-setfailed
      core.setFailed(message);
    }
    if (failureDiagnostics.hasNoJobs && !hasCheckoutFailure) {
      core.info("Skipping failure reporting: no workflow jobs started; the run may not have been approved.");
      return;
    }

    // Successful agent outputs do not explain a failed post-agent redaction step.
    if (
      hasOnlyNoopOutputs &&
      !failureDiagnostics.secretRedactionFailed &&
      !hasCheckoutFailure &&
      !hasReportIncomplete &&
      !hasCacheMissMisconfiguration &&
      !hasMissingTool &&
      !hasMissingData &&
      !hasToolDenialsExceeded &&
      !modelEndpointMismatchError
    ) {
      core.info("Agent completed with only noop outputs - skipping failure handling");
      return;
    }

    // If the agent completed its work successfully (terminal_reason: completed) and produced
    // valid non-noop safe outputs despite the job's non-zero exit code, skip failure handling.
    // This prevents false-positive failure issues when a transient AI model error occurs
    // after the agent has already finished its task (e.g., create_discussion produced but
    // the server returned a spurious error on teardown).
    if (hasCompletedDespiteJobFailure && !failureDiagnostics.secretRedactionFailed && !hasCheckoutFailure && !hasReportIncomplete && !hasCacheMissMisconfiguration && !modelEndpointMismatchError) {
      core.info("Agent completed with valid safe outputs despite job failure (terminal_reason: completed) — skipping failure handling");
      return;
    }

    // Only the collector-written root metadata is trusted; report_incomplete.reason is agent-controlled.
    unifiedFailureEvents ??= readUnifiedFailureEvents();
    const modelEndpointMismatchCandidate = modelEndpointMismatchSignal ? signaledModelEndpointMismatch : readModelEndpointMismatch(unifiedFailureEvents);
    const modelEndpointMismatch = agentConclusion === "success" && modelEndpointMismatchCandidate?.phase !== "startup" ? undefined : modelEndpointMismatchCandidate;
    const hasModelEndpointMismatch = modelEndpointMismatchError || Boolean(modelEndpointMismatch);
    const modelEndpointMismatchContext = buildModelEndpointMismatchContext(modelEndpointMismatch);
    // A model mismatch explains generic empty output, but not a fatal final runtime signal.
    const hasModelConfigurationError = hasModelEndpointMismatch || modelNotSupportedError;
    const collectorFailureCause = agentOutputResult.success ? agentOutputResult.collectorFailureCause : undefined;
    const authCandidate = agentConclusion === "failure" ? readCopilotAuthenticationFailure(unifiedFailureEvents) : undefined;
    const copilotAuthenticationFailure = authCandidate && (authCandidate.modelCatalog || collectorFailureCause === "request_rejection") ? authCandidate : undefined;
    const copilotAuthenticationFailed = Boolean(copilotAuthenticationFailure) && !failureDiagnostics.secretRedactionFailed;
    const modelConfigurationExplainsEmptyOutput = hasModelConfigurationError && !failureDiagnostics.secretRedactionFailed && !["agent_startup_failure", "driver_crash"].includes(collectorFailureCause);
    const emptyOutputCause = modelConfigurationExplainsEmptyOutput || isCancelledEmptyOutput || deletedPRHeadMissingCompletion ? undefined : collectorEmptyOutputCause;
    const terminalOutputFailureCause = failureDiagnostics.secretRedactionFailed
      ? "secret_redaction_failure"
      : copilotAuthenticationFailed
        ? "request_rejection"
        : modelConfigurationExplainsEmptyOutput || isCancelledEmptyOutput || deletedPRHeadMissingCompletion
          ? undefined
          : collectorFailureCause;
    const reportItems = (Array.isArray(agentOutputResult.items) ? agentOutputResult.items : []).filter(
      item =>
        !(modelConfigurationExplainsEmptyOutput && collectorEmptyOutputCause && item?.type === "report_incomplete" && item.reason === collectorEmptyOutputCause && typeof item.failureCause === "string") &&
        !((isCancelledEmptyOutput || deletedPRHeadMissingCompletion) && item?.type === "report_incomplete" && item.reason === collectorEmptyOutputCause)
    );
    const hasReportedIncomplete = hasReportIncomplete && reportItems.some(item => item?.type === "report_incomplete");
    const {
      signal: incompleteSignal,
      reasons: incompleteReasons,
      evidence: incompleteEvidence,
    } = buildReportIncompleteParts(reportItems, {
      collectorEmptyOutputCause: emptyOutputCause,
      rootDir: path.dirname(getAgentStdioLogPath()),
      runId: context.runId,
    });
    const approvedIncompleteReasons = agentOutputResult.success && !failureDiagnostics.secretRedactionFailed && detectionApproved ? incompleteReasons : [];
    const reportIncompleteContext = [...incompleteSignal, ...approvedIncompleteReasons, ...incompleteEvidence];
    if (hasReportedIncomplete && !failureDiagnostics.secretRedactionFailed) {
      const summaryContext = [...reportIncompleteContext, ...buildGatewayIntegritySummary(unifiedFailureEvents)];
      if (summaryContext.length > 0) {
        try {
          const summary = renderSizedReport({ type: "report", title: "Incomplete result", children: summaryContext, agentTainted: false }).body;
          await core.summary.addRaw(redactStepSummaryContent(summary)).write();
        } catch (error) {
          core.warning(`Failed to write incomplete-result summary: ${getErrorMessage(error)}`);
        }
      }
    }

    // Check if failure issue reporting is disabled
    if (!reportFailureAsIssue) {
      core.info("Failure issue reporting is disabled (report-failure-as-issue: false), skipping failure issue creation");
      return;
    }

    if (agentConclusion === "failure" && checkoutPRSuccess === "false" && process.env.GH_AW_CHECKOUT_PR_INVALIDATED === "true") {
      core.info("Skipping failure handling - PR closed and the checkout remote ref disappeared");
      return;
    }
    if (agentConclusion === "failure" && (await isInvalidatedPRMergeCheckout())) {
      core.info("Skipping failure issue creation: PR merge ref was invalidated by closure during checkout");
      return;
    }

    // Determine the failure issue repository destination.
    // SEC-005: a literal GH_AW_FAILURE_ISSUE_REPO is set in the workflow frontmatter at
    // compile time and is therefore trusted configuration. When the frontmatter used a
    // GitHub Actions expression (e.g. a reusable-workflow input) the value is resolved at
    // runtime from caller-controlled data, so resolveFailureIssueRepo validates it with
    // validateTargetRepo against an allowlist scoped to the current repository owner.
    const { owner: contextOwner, repo: contextRepo } = context.repo;
    const failureRepoParts = resolveFailureIssueRepo(`${contextOwner}/${contextRepo}`, message => core.warning(message));
    let owner, repo;
    if (failureRepoParts) {
      owner = failureRepoParts.owner;
      repo = failureRepoParts.repo;
      core.info(`Using configured failure issue repo: ${owner}/${repo}`);
    } else {
      owner = contextOwner;
      repo = contextRepo;
    }

    /** @type {{ number: number, html_url: string, labels: Array<string | { name?: string | null }> } | null} */
    let failureIssue = null;
    const failureIssueNumber = Number.parseInt(process.env.GH_AW_FAILURE_ISSUE_NUMBER || "", 10);
    if (Number.isFinite(failureIssueNumber) && failureIssueNumber > 0) {
      const { data: issue } = await github.rest.issues.get({
        owner,
        repo,
        issue_number: failureIssueNumber,
      });
      if (issue.pull_request) {
        throw new Error(`Failure item #${failureIssueNumber} is a pull request, not an issue`);
      }
      if (issue.state !== "open") {
        throw new Error(`Failure issue #${failureIssueNumber} is not open`);
      }
      failureIssue = issue;
      core.info(`Reusing failure issue #${failureIssueNumber}`);
    }

    // Try to find a pull request for the current branch
    const pullRequest = await findPullRequestForCurrentBranch();
    const currentBranch = getFailureReportBranch();

    // Generate history URL for linking to all failure issues created by this workflow
    const historyUrl = generateHistoryUrl({
      owner,
      repo,
      itemType: "issue",
      workflowId: workflowID,
    });
    const actionFailureIssueExpiresHours = getActionFailureIssueExpiresHours();

    const normalizedWorkflowName = Array.from(normalizeReportTitle(workflowName)).slice(0, 100).join("");
    let transportWedge = false;
    if (agentConclusion === "failure") {
      try {
        transportWedge = hasMCPTransportWedge(fs.readFileSync(getAgentSessionPath(), "utf8"));
      } catch {
        core.debug("Unified agent session unavailable for MCP watchdog classification");
      }
    }
    const issueTitle = buildFailureIssueTitle({
      workflowName: normalizedWorkflowName,
      hasModelEndpointMismatch,
      modelNotSupportedError,
      transportWedge,
      emptyOutputCause,
      terminalOutputFailureCause,
      copilotAuthenticationFailed,
      isTimedOut,
      hasMissingSafeOutputs,
      hasReportIncomplete: hasReportedIncomplete,
      hasMissingTool,
      hasMissingData,
      hasCacheMissMisconfiguration,
      hasToolDenialsExceeded,
      hasAppTokenMintingFailed,
      hasLockdownCheckFailed,
      hasOAuthTokenCheckFailed,
      hasStaleLockFileFailed,
      hasActivationFailure,
      hasDailyAICExceeded,
      hasDailyAICGuardrailError: dailyAICGuardrailErrorIsFailure,
      aiCreditsRateLimitError,
      hasEngineRateLimit429,
      maxAICreditsExceeded,
      shellExpansionGuardRejected,
      hasAssignmentErrors,
      http400ResponseError,
      unknownModelAICredits,
      missingModelPricingError,
      missingModelPricingModelName,
      copilotOrgBillingError,
      copilotAgentNotFound: copilotAgentNotFound?.requestedAgent,
    });
    const failureCategories = buildFailureMatchCategories({
      agentConclusion,
      transportWedge,
      emptyOutputCause,
      isTimedOut,
      hasAssignmentErrors,
      hasAssignCopilotFailures,
      hasSkillInstallFailures,
      hasCheckoutFailure,
      hasCreateDiscussionErrors,
      hasCodePushFailures,
      hasRepoMemoryValidationErrors: repoMemoryValidationErrors.length > 0,
      hasPushRepoMemoryFailure,
      hasMissingSafeOutputs,
      hasReportIncomplete: hasReportedIncomplete,
      hasMissingTool,
      hasToolDenialsExceeded,
      hasMissingData,
      hasCacheMissMisconfiguration,
      secretVerificationFailed: hasSecretVerificationFailed,
      secretRedactionFailed: failureDiagnostics.secretRedactionFailed,
      inferenceAccessError,
      copilotOrgBillingError,
      copilotAuthenticationFailed,
      copilotAgentNotFound: Boolean(copilotAgentNotFound),
      mcpPolicyError,
      modelNotSupportedError,
      modelEndpointMismatch: hasModelEndpointMismatch,
      http400ResponseError,
      aiCreditsRateLimitError,
      hasEngineRateLimit429,
      unknownModelAICredits,
      missingModelPricingError,
      maxAICreditsExceeded,
      hasAppTokenMintingFailed,
      hasLockdownCheckFailed,
      hasOAuthTokenCheckFailed,
      hasStaleLockFileFailed,
      hasActivationFailure,
      hasDailyAICExceeded,
      hasDailyAICGuardrailError: dailyAICGuardrailErrorIsFailure,
      isAWFFirewallStartupFailed: detectAWFFirewallStartupFailureFromLog(),
    });

    // Persist failure categories so the OTLP conclusion span can record them
    // as gh-aw.failure.categories for metrics and counting in OTLP backends.
    try {
      fs.mkdirSync(path.dirname(FAILURE_CATEGORIES_PATH), { recursive: true });
      fs.writeFileSync(FAILURE_CATEGORIES_PATH, JSON.stringify(failureCategories));
    } catch (writeError) {
      core.warning(`Failed to write failure categories: ${getErrorMessage(writeError)}`);
    }

    // Check if failure categories match the filter (if configured)
    // Logic:
    // 1. If only excluded categories are specified: report all EXCEPT those categories
    // 2. If only included categories are specified: report ONLY those categories
    // 3. If both are specified: report categories that are included AND not excluded
    if (failureCategoriesFilter || failureExcludedCategoriesFilter) {
      const includeCategories = Array.isArray(failureCategoriesFilter) ? failureCategoriesFilter : [];
      const excludeCategories = Array.isArray(failureExcludedCategoriesFilter) ? failureExcludedCategoriesFilter : [];
      const hasIncludeFilter = includeCategories.length > 0;
      const hasExcludeFilter = excludeCategories.length > 0;

      let shouldCreateIssue = false;

      if (hasIncludeFilter && hasExcludeFilter) {
        // Both filters: must match include AND not match exclude
        const hasIncludedCategory = failureCategories.some(cat => includeCategories.includes(cat));
        const hasExcludedCategory = failureCategories.some(cat => excludeCategories.includes(cat));
        shouldCreateIssue = hasIncludedCategory && !hasExcludedCategory;
        if (!shouldCreateIssue) {
          core.info(`Skipping failure issue creation: categories don't match filters. Categories: [${failureCategories.join(", ")}], Include: [${includeCategories.join(", ")}], Exclude: [${excludeCategories.join(", ")}]`);
        } else {
          core.info(`Failure categories match filters, proceeding with issue creation. Include: [${includeCategories.join(", ")}], Exclude: [${excludeCategories.join(", ")}]`);
        }
      } else if (hasIncludeFilter) {
        // Only include filter: must match at least one included category
        shouldCreateIssue = failureCategories.some(cat => includeCategories.includes(cat));
        if (!shouldCreateIssue) {
          core.info(`Skipping failure issue creation: no failure categories match include filter. Categories: [${failureCategories.join(", ")}], Include: [${includeCategories.join(", ")}]`);
        } else {
          core.info(`Failure categories match include filter, proceeding with issue creation. Matching categories: [${failureCategories.filter(cat => includeCategories.includes(cat)).join(", ")}]`);
        }
      } else if (hasExcludeFilter) {
        // Only exclude filter: must NOT match any excluded category
        const hasExcludedCategory = failureCategories.some(cat => excludeCategories.includes(cat));
        shouldCreateIssue = !hasExcludedCategory;
        if (!shouldCreateIssue) {
          core.info(`Skipping failure issue creation: failure categories match exclude filter. Categories: [${failureCategories.join(", ")}], Exclude: [${excludeCategories.join(", ")}]`);
        } else {
          core.info(`Failure categories don't match exclude filter, proceeding with issue creation. Categories: [${failureCategories.join(", ")}]`);
        }
      }

      if (!shouldCreateIssue) {
        return;
      }
    }

    const agentOutputItems = reportItems;
    const adaptiveRoutingContext = buildAdaptiveRoutingContext(unifiedFailureEvents, agentConclusion);
    const needsFailureDiagnostics =
      failureCategories.includes("agent_failure") ||
      failureCategories.includes("engine_driver_failure") ||
      failureCategories.includes("agent_startup_failure") ||
      agentOutputItems.some(item => item?.type === "report_incomplete" && item.reason === "infrastructure_error");
    // Check if parent issue creation is enabled (defaults to false)
    const groupReports = process.env.GH_AW_GROUP_REPORTS === "true";

    // Ensure parent issue exists first (only if enabled)
    let parentIssue;
    if (groupReports) {
      try {
        parentIssue = await ensureParentIssue(null, owner, repo, actionFailureIssueExpiresHours);
      } catch (error) {
        core.warning(`Could not create parent issue, proceeding without parent: ${getErrorMessage(error)}`);
        // Continue without parent issue
      }
    } else {
      core.info("Parent issue creation is disabled (group-reports: false)");
    }

    core.info(`Checking for existing issue with precise failure metadata for title: "${issueTitle}"`);

    try {
      const existingIssue = failureIssue
        ? null
        : await findExistingFailureIssue({
            owner,
            repo,
            workflowId: workflowID,
            branch: currentBranch,
            failureCategories,
            failureCause: terminalOutputFailureCause,
          });

      // Build missing model pricing context once; both issue-create and issue-comment
      // paths render the same remediation block and should not refetch models.dev.
      const missingModelPricingContext = await buildMissingModelPricingContext(missingModelPricingError, missingModelPricingModelName, process.env.GH_AW_ENGINE_ID || "");

      if (existingIssue) {
        // Issue exists, add a comment
        core.info(`Found existing issue #${existingIssue.number}: ${existingIssue.html_url}`);

        // Read comment template
        const commentTemplatePath = getPromptPath("agent_failure_comment.md");
        const commentTemplate = fs.readFileSync(commentTemplatePath, "utf8");

        // Extract run ID from URL (e.g., https://github.com/owner/repo/actions/runs/123 -> "123")
        const runId = extractRunId(runUrl);

        // Build assignment errors context
        const assignmentErrorsContext = buildAssignmentErrorsContext(assignmentErrors);

        // Build create_discussion errors context
        const createDiscussionErrorsContext = hasCreateDiscussionErrors ? buildCreateDiscussionErrorsContext(createDiscussionErrors) : "";

        // Build code-push failure context
        const codePushFailureContext = hasCodePushFailures ? buildCodePushFailureContext(codePushFailureErrors, pullRequest, runUrl) : "";

        // Build repo-memory validation errors context
        const repoMemoryValidationContext = buildRepoMemoryValidationContext(repoMemoryValidationErrors, pullRequest);

        // Build push_repo_memory job failure context
        const pushRepoMemoryFailureContext = buildPushRepoMemoryFailureContext(hasPushRepoMemoryFailure, repoMemoryPatchSizeExceededIDs, runUrl);

        // Build missing_data context (only when report-as-failure is enabled for this signal type)
        const missingDataContext = missingDataReportAsFailure ? buildMissingDataContext(cacheMemoryEnabled, cacheMemoryRestored, agentOutputResult.items) : "";

        // Build tool-denials-exceeded guard context from events.jsonl
        const toolDenialsExceededContext = buildToolDenialsExceededContext(toolDenialsExceededEvents, workflowID);
        // Build missing_tool context (only when report-as-failure is enabled for this signal type).
        // Suppress when tool-denials-exceeded is present: excessive tool denials take precedence.
        const missingToolContext = missingToolReportAsFailure && !hasToolDenialsExceeded ? buildMissingToolContext(agentOutputResult.items) : "";

        // Build permission denied context (denied commands list + fix prompt).
        // Suppress when tool-denials-exceeded is present: that context already covers the denied errors.
        const permissionDeniedContext = hasToolDenialsExceeded ? "" : buildPermissionDeniedContext(agentOutputResult.items, workflowID);

        // Build missing safe outputs context
        const missingSafeOutputsContext = buildMissingSafeOutputsContext(hasMissingSafeOutputs, pullRequest, hasReportedIncomplete);

        // Build fork context hint
        const forkContext = buildForkContextHint();

        // Build engine failure context (surfaces terminal errors from agent-stdio.log).
        // Suppress when tool-denials-exceeded is present: the engine termination is a
        // direct consequence of the SDK hitting the denial threshold, so the tool-denials
        // context is the more actionable signal.
        // Also suppress when missing-model-pricing is detected: the pricing error is the
        // root cause and the engine error block would be redundant noise.
        const engineFailureContext = shouldBuildEngineFailureContext(
          agentConclusion,
          hasToolDenialsExceeded,
          isTimedOut,
          missingModelPricingError,
          shellExpansionGuardRejected,
          Boolean(terminalOutputFailureCause || modelEndpointMismatchContext.length)
        )
          ? buildEngineFailureContext({
              suppressEngineRateLimit429: maxAICreditsExceeded,
              maxCacheMissesExceeded,
              metadataOnly: needsFailureDiagnostics || hasReportedIncomplete,
            })
          : [];
        const failureDiagnosticsContext = buildFailureDiagnosticsContext({
          failureCategories,
          ...failureDiagnostics,
          engineFailureContext,
          checkoutError,
          items: agentOutputItems,
        });
        // Build timeout context
        const timeoutContext = buildTimeoutContext(isTimedOut, timeoutMinutes);

        // Build inference access error context
        const copilotOrgBillingErrorContext = buildCopilotOrgBillingErrorContext(copilotOrgBillingError);
        const copilotAgentNotFoundContext = buildCopilotAgentNotFoundContext(copilotAgentNotFound);
        const inferenceAccessErrorContext = copilotOrgBillingErrorContext.length ? [] : buildInferenceAccessErrorContext(inferenceAccessError);

        // Build MCP policy error context
        const mcpPolicyErrorContext = buildMCPPolicyErrorContext(mcpPolicyError);

        // Build model not supported error context
        const modelNotSupportedErrorContext = buildModelNotSupportedErrorContext(modelNotSupportedError);
        const http400ResponseErrorContext = buildHTTP400ResponseErrorContext(http400ResponseError);
        const aiCreditsRateLimitErrorContext = buildAICreditsRateLimitErrorContext(aiCreditsRateLimitError || maxAICreditsExceeded, aiCredits, maxAICredits, runUrl, maxAICreditsExceeded);
        const unknownModelAICreditsContext = buildUnknownModelAICreditsContext(unknownModelAICredits);

        // Build GitHub App token minting failure context
        const appTokenMintingFailedContext = buildAppTokenMintingFailedContext(hasAppTokenMintingFailed);

        // Build lockdown check failure context
        const lockdownCheckFailedContext = buildLockdownCheckFailedContext(hasLockdownCheckFailed);

        // Build OAuth token check failure context
        const oauthTokenCheckFailedContext = buildOAuthTokenCheckFailedContext(hasOAuthTokenCheckFailed, runUrl);

        // Build stale lock file failure context
        const staleLockFileFailedContext = buildStaleLockFileFailedContext(hasStaleLockFileFailed);
        const activationFailedContext = buildActivationFailedContext(hasActivationFailure, runUrl);
        const dailyAICExceededContext = buildDailyAICExceededContext(hasDailyAICExceeded, dailyAICTotal, dailyAICThreshold, dailyAICEstimated);
        const dailyAICGuardrailErrorContext = buildDailyAICGuardrailErrorContext(hasDailyAICGuardrailError, dailyAICGuardrailStatus, dailyAICGuardrailError, dailyAICContinueOnError);

        // Build copilot assignment failure context for created issues
        const assignCopilotFailureContext = buildAssignCopilotFailureContext(hasAssignCopilotFailures, assignCopilotErrors);

        // Build skill install failure context
        const skillInstallFailureContext = buildSkillInstallFailureContext(hasSkillInstallFailures, skillInstallErrors);

        // Build credential auth error context (firewall audit.jsonl 401/403 from provider endpoints)
        const credentialAuthErrorContext = copilotAuthenticationFailed
          ? buildCopilotAuthenticationErrorContext(copilotAuthenticationFailure, runUrl, failureDiagnostics.failedStepUrl)
          : copilotOrgBillingErrorContext.length || maxAICreditsExceeded
            ? []
            : buildCredentialAuthErrorContext();

        // Create template context
        const templateContext = {
          run_url: runUrl,
          run_id: runId,
          workflow_name: workflowName,
          workflow_source: workflowSource,
          workflow_source_url: workflowSourceURL,
          secret_verification_failed: String(hasSecretVerificationFailed),
          secret_verification_context: buildSecretVerificationContext(secretVerificationResult, engineSecretFailureMessage),
          credential_auth_error_context: credentialAuthErrorContext,
          copilot_org_billing_error_context: copilotOrgBillingErrorContext,
          copilot_agent_not_found_context: copilotAgentNotFoundContext,
          assignment_errors_context: assignmentErrorsContext,
          assign_copilot_failure_context: assignCopilotFailureContext,
          skill_install_failure_context: skillInstallFailureContext,
          create_discussion_errors_context: createDiscussionErrorsContext,
          code_push_failure_context: codePushFailureContext,
          repo_memory_validation_context: repoMemoryValidationContext,
          push_repo_memory_failure_context: pushRepoMemoryFailureContext,
          missing_data_context: hasReportedIncomplete ? (hasMissingData ? buildWarningAlertLine("Missing Data Reported", "A missing-data signal was recorded; agent text is excluded.") : "") : missingDataContext,
          missing_tool_context: hasReportedIncomplete ? (hasMissingTool ? buildWarningAlertLine("Missing Tools Reported", "A missing-tool signal was recorded; agent text is excluded.") : "") : missingToolContext,
          permission_denied_context: hasReportedIncomplete ? "" : permissionDeniedContext,
          tool_denials_exceeded_context: hasReportedIncomplete
            ? hasToolDenialsExceeded
              ? buildWarningAlertLine("Tool Denial Limit Exceeded", "The runtime recorded a tool-denial limit signal; agent text is excluded.")
              : ""
            : toolDenialsExceededContext,
          report_incomplete_context: reportIncompleteContext,
          failure_diagnostics_context: failureDiagnosticsContext,
          missing_safe_outputs_context: missingSafeOutputsContext,
          engine_failure_context: needsFailureDiagnostics ? "" : engineFailureContext,
          timeout_context: timeoutContext,
          fork_context: forkContext,
          inference_access_error_context: inferenceAccessErrorContext,
          mcp_policy_error_context: mcpPolicyErrorContext,
          model_not_supported_error_context: modelNotSupportedErrorContext,
          model_endpoint_mismatch_context: modelEndpointMismatchContext,
          adaptive_routing_context: adaptiveRoutingContext,
          http_400_response_error_context: http400ResponseErrorContext,
          ai_credits_rate_limit_error_context: aiCreditsRateLimitErrorContext,
          unknown_model_ai_credits_context: unknownModelAICreditsContext,
          missing_model_pricing_context: missingModelPricingContext,
          shell_expansion_guard_rejected_context: buildShellExpansionGuardRejectedContext(shellExpansionGuardRejected),
          app_token_minting_failed_context: appTokenMintingFailedContext,
          lockdown_check_failed_context: lockdownCheckFailedContext,
          oauth_token_check_failed_context: oauthTokenCheckFailedContext,
          stale_lock_file_failed_context: staleLockFileFailedContext,
          activation_failed_context: activationFailedContext,
          daily_ai_credits_exceeded_context: dailyAICExceededContext,
          daily_ai_credits_guardrail_error_context: dailyAICGuardrailErrorContext,
        };

        // Render the comment template
        const commentReport = buildFailureReport(commentTemplate, "Workflow failure", templateContext);

        // Generate footer for the comment using templated message
        const ctx = {
          workflowName,
          runUrl,
          workflowSource,
          workflowSourceUrl: workflowSourceURL,
          historyUrl: historyUrl || undefined,
          aiCredits,
        };
        core.info(`Generating failure comment footer with aiCredits context: ${aiCredits || "(none)"}`);
        const footer = getFooterAgentFailureCommentBlocks(ctx);

        // Prepend detection caution alert (when present) so it appears first in the comment body
        commentReport.preamble = getDetectionCautionBlocks(workflowName, runUrl);
        commentReport.children.push(...footer);
        await updateFailureIncident({
          owner,
          repo,
          issue: existingIssue,
          report: commentReport,
          expiresHours: actionFailureIssueExpiresHours,
        });

        setFailureIssueOutputs(existingIssue);
        core.info(`✓ Updated recurring failure issue #${existingIssue.number}`);

        // Cascade detection: check for storm of failures within the window
        await detectAndHandleFailureCascade(owner, repo, existingIssue.number);
      } else {
        // No existing issue, create a new one
        core.info("No existing issue found, creating a new one");
        const cappedCategories = failureIssue
          ? []
          : await getCappedFailureCategories({
              owner,
              repo,
              failureCategories,
            });
        if (cappedCategories.length > 0) {
          const summary = cappedCategories.map(({ category, count }) => `${category} (${count}/${FAILURE_ISSUE_CATEGORY_DAILY_CAP})`).join(", ");
          core.warning(`Daily per-category issue cap reached for ${summary}.`);
          core.info(`Summarize-and-stop: skipping new issue creation because category cap was reached in the last ${FAILURE_ISSUE_DEDUP_WINDOW_HOURS}h.`);

          // Create or reuse a centralized rollup issue and add a comment so the failure is
          // still tracked rather than silently dropped.
          try {
            const rollupIssue = await findOrCreateDailyCapRollupIssue(owner, repo);
            if (rollupIssue) {
              const commentBody = renderSizedReport(
                {
                  type: "report",
                  title: "Daily failure cap",
                  agentTainted: false,
                  children: parseReportMarkdown(fs.readFileSync(getPromptPath("daily_cap_rollup_comment.md"), "utf8"), {
                    context: {
                      workflow_name: workflowName,
                      run_url: runUrl,
                      summary,
                      cap: FAILURE_ISSUE_CATEGORY_DAILY_CAP,
                      window_hours: FAILURE_ISSUE_DEDUP_WINDOW_HOURS,
                    },
                    minimumHeadingLevel: 2,
                    agentTainted: false,
                  }),
                },
                65000
              ).body;
              await github.rest.issues.createComment({
                owner,
                repo,
                issue_number: rollupIssue.number,
                body: commentBody,
              });
              core.info(`✓ Added cap-exceeded comment to rollup issue #${rollupIssue.number}: ${rollupIssue.html_url}`);
            }
          } catch (err) {
            core.warning(`Could not update daily cap rollup issue: ${getErrorMessage(err)}`);
          }
          return;
        }

        // Read issue template
        const issueTemplatePath = getPromptPath("agent_failure_issue.md");
        const issueTemplate = fs.readFileSync(issueTemplatePath, "utf8");

        // Build assignment errors context
        const assignmentErrorsContext = buildAssignmentErrorsContext(assignmentErrors);

        // Build create_discussion errors context
        const createDiscussionErrorsContext = hasCreateDiscussionErrors ? buildCreateDiscussionErrorsContext(createDiscussionErrors) : "";

        // Build code-push failure context
        const codePushFailureContext = hasCodePushFailures ? buildCodePushFailureContext(codePushFailureErrors, pullRequest, runUrl) : "";

        // Build repo-memory validation errors context
        const repoMemoryValidationContext = buildRepoMemoryValidationContext(repoMemoryValidationErrors, pullRequest);

        // Build push_repo_memory job failure context
        const pushRepoMemoryFailureContext = buildPushRepoMemoryFailureContext(hasPushRepoMemoryFailure, repoMemoryPatchSizeExceededIDs, runUrl);

        // Build missing_data context (only when report-as-failure is enabled for this signal type)
        const missingDataContext = missingDataReportAsFailure ? buildMissingDataContext(cacheMemoryEnabled, cacheMemoryRestored, agentOutputResult.items) : "";

        // Build tool-denials-exceeded guard context from events.jsonl
        const toolDenialsExceededContext = buildToolDenialsExceededContext(toolDenialsExceededEvents, workflowID);
        // Build missing_tool context (only when report-as-failure is enabled for this signal type).
        // Suppress when tool-denials-exceeded is present: excessive tool denials take precedence.
        const missingToolContext = missingToolReportAsFailure && !hasToolDenialsExceeded ? buildMissingToolContext(agentOutputResult.items) : "";

        // Build permission denied context (denied commands list + fix prompt).
        // Suppress when tool-denials-exceeded is present: that context already covers the denied errors.
        const permissionDeniedContext = hasToolDenialsExceeded ? "" : buildPermissionDeniedContext(agentOutputResult.items, workflowID);

        // Build missing safe outputs context
        const missingSafeOutputsContext = buildMissingSafeOutputsContext(hasMissingSafeOutputs, pullRequest, hasReportedIncomplete);

        // Build fork context hint
        const forkContext = buildForkContextHint();

        // Build engine failure context (surfaces terminal errors from agent-stdio.log).
        // Suppress when tool-denials-exceeded is present: the engine termination is a
        // direct consequence of the SDK hitting the denial threshold, so the tool-denials
        // context is the more actionable signal.
        // Also suppress when missing-model-pricing is detected: the pricing error is the
        // root cause and the engine error block would be redundant noise.
        const engineFailureContext = shouldBuildEngineFailureContext(
          agentConclusion,
          hasToolDenialsExceeded,
          isTimedOut,
          missingModelPricingError,
          shellExpansionGuardRejected,
          Boolean(terminalOutputFailureCause || modelEndpointMismatchContext.length)
        )
          ? buildEngineFailureContext({ suppressEngineRateLimit429: maxAICreditsExceeded, metadataOnly: needsFailureDiagnostics || hasReportedIncomplete })
          : [];
        const failureDiagnosticsContext = buildFailureDiagnosticsContext({
          failureCategories,
          ...failureDiagnostics,
          engineFailureContext,
          checkoutError,
          items: agentOutputItems,
        });

        // Build timeout context
        const timeoutContext = buildTimeoutContext(isTimedOut, timeoutMinutes);

        // Build inference access error context
        const copilotOrgBillingErrorContext = buildCopilotOrgBillingErrorContext(copilotOrgBillingError);
        const copilotAgentNotFoundContext = buildCopilotAgentNotFoundContext(copilotAgentNotFound);
        const inferenceAccessErrorContext = copilotOrgBillingErrorContext.length ? [] : buildInferenceAccessErrorContext(inferenceAccessError);

        // Build MCP policy error context
        const mcpPolicyErrorContext = buildMCPPolicyErrorContext(mcpPolicyError);

        // Build model not supported error context
        const modelNotSupportedErrorContext = buildModelNotSupportedErrorContext(modelNotSupportedError);
        const http400ResponseErrorContext = buildHTTP400ResponseErrorContext(http400ResponseError);
        const aiCreditsRateLimitErrorContext = buildAICreditsRateLimitErrorContext(aiCreditsRateLimitError || maxAICreditsExceeded, aiCredits, maxAICredits, runUrl, maxAICreditsExceeded);
        const unknownModelAICreditsContext = buildUnknownModelAICreditsContext(unknownModelAICredits);

        // Build GitHub App token minting failure context
        const appTokenMintingFailedContext = buildAppTokenMintingFailedContext(hasAppTokenMintingFailed);

        // Build lockdown check failure context
        const lockdownCheckFailedContext = buildLockdownCheckFailedContext(hasLockdownCheckFailed);

        // Build OAuth token check failure context
        const oauthTokenCheckFailedContext = buildOAuthTokenCheckFailedContext(hasOAuthTokenCheckFailed, runUrl);

        // Build stale lock file failure context
        const staleLockFileFailedContext = buildStaleLockFileFailedContext(hasStaleLockFileFailed);
        const activationFailedContext = buildActivationFailedContext(hasActivationFailure, runUrl);
        const dailyAICExceededContext = buildDailyAICExceededContext(hasDailyAICExceeded, dailyAICTotal, dailyAICThreshold, dailyAICEstimated);
        const dailyAICGuardrailErrorContext = buildDailyAICGuardrailErrorContext(hasDailyAICGuardrailError, dailyAICGuardrailStatus, dailyAICGuardrailError, dailyAICContinueOnError);

        // Build copilot assignment failure context for created issues
        const assignCopilotFailureContext = buildAssignCopilotFailureContext(hasAssignCopilotFailures, assignCopilotErrors);

        // Build skill install failure context
        const skillInstallFailureContext = buildSkillInstallFailureContext(hasSkillInstallFailures, skillInstallErrors);

        // Build credential auth error context (firewall audit.jsonl 401/403 from provider endpoints)
        const credentialAuthErrorContext = copilotAuthenticationFailed
          ? buildCopilotAuthenticationErrorContext(copilotAuthenticationFailure, runUrl, failureDiagnostics.failedStepUrl)
          : copilotOrgBillingErrorContext.length || maxAICreditsExceeded
            ? []
            : buildCredentialAuthErrorContext();

        // Build optimize token consumption context (shown when a guardrail was the failure root cause)
        const optimizeTokenConsumptionContext = buildOptimizeTokenConsumptionContext({ maxAICreditsExceeded, hasDailyAICExceeded, hasToolDenialsExceeded, isTimedOut, runUrl });

        const templateContext = {
          workflow_name: workflowName,
          failure_summary: issueTitle.slice(`[aw] ${normalizedWorkflowName}: `.length),
          workflow_id: workflowID,
          run_url: runUrl,
          run_id: extractRunId(runUrl) || "logs",
          history_url: historyUrl || "",
          workflow_source_url: workflowSourceURL || "#",
          branch: currentBranch,
          pull_request_info: buildPullRequestContext(pullRequest),
          secret_verification_failed: String(hasSecretVerificationFailed),
          secret_verification_context: buildSecretVerificationContext(secretVerificationResult, engineSecretFailureMessage),
          credential_auth_error_context: credentialAuthErrorContext,
          copilot_org_billing_error_context: copilotOrgBillingErrorContext,
          copilot_agent_not_found_context: copilotAgentNotFoundContext,
          assignment_errors_context: assignmentErrorsContext,
          assign_copilot_failure_context: assignCopilotFailureContext,
          skill_install_failure_context: skillInstallFailureContext,
          create_discussion_errors_context: createDiscussionErrorsContext,
          code_push_failure_context: codePushFailureContext,
          repo_memory_validation_context: repoMemoryValidationContext,
          push_repo_memory_failure_context: pushRepoMemoryFailureContext,
          missing_data_context: hasReportedIncomplete ? (hasMissingData ? buildWarningAlertLine("Missing Data Reported", "A missing-data signal was recorded; agent text is excluded.") : "") : missingDataContext,
          missing_tool_context: hasReportedIncomplete ? (hasMissingTool ? buildWarningAlertLine("Missing Tools Reported", "A missing-tool signal was recorded; agent text is excluded.") : "") : missingToolContext,
          permission_denied_context: hasReportedIncomplete ? "" : permissionDeniedContext,
          tool_denials_exceeded_context: hasReportedIncomplete
            ? hasToolDenialsExceeded
              ? buildWarningAlertLine("Tool Denial Limit Exceeded", "The runtime recorded a tool-denial limit signal; agent text is excluded.")
              : ""
            : toolDenialsExceededContext,
          report_incomplete_context: incompleteSignal,
          agent_report_context: approvedIncompleteReasons,
          completion_evidence_context: incompleteEvidence,
          failure_diagnostics_context: failureDiagnosticsContext,
          missing_safe_outputs_context: missingSafeOutputsContext,
          engine_failure_context: needsFailureDiagnostics ? "" : engineFailureContext,
          timeout_context: timeoutContext,
          fork_context: forkContext,
          inference_access_error_context: inferenceAccessErrorContext,
          mcp_policy_error_context: mcpPolicyErrorContext,
          model_not_supported_error_context: modelNotSupportedErrorContext,
          model_endpoint_mismatch_context: modelEndpointMismatchContext,
          adaptive_routing_context: adaptiveRoutingContext,
          http_400_response_error_context: http400ResponseErrorContext,
          ai_credits_rate_limit_error_context: aiCreditsRateLimitErrorContext,
          unknown_model_ai_credits_context: unknownModelAICreditsContext,
          missing_model_pricing_context: missingModelPricingContext,
          shell_expansion_guard_rejected_context: buildShellExpansionGuardRejectedContext(shellExpansionGuardRejected),
          app_token_minting_failed_context: appTokenMintingFailedContext,
          lockdown_check_failed_context: lockdownCheckFailedContext,
          oauth_token_check_failed_context: oauthTokenCheckFailedContext,
          stale_lock_file_failed_context: staleLockFileFailedContext,
          activation_failed_context: activationFailedContext,
          daily_ai_credits_exceeded_context: dailyAICExceededContext,
          daily_ai_credits_guardrail_error_context: dailyAICGuardrailErrorContext,
          optimize_token_consumption_context: optimizeTokenConsumptionContext,
        };

        const report = buildFailureReport(issueTemplate, issueTitle, templateContext);

        const ctx = {
          workflowName,
          runUrl,
          workflowSource,
          workflowSourceUrl: workflowSourceURL,
          historyUrl: historyUrl || undefined,
          aiCredits,
        };
        core.info(`Generating failure issue footer with aiCredits context: ${aiCredits || "(none)"}`);
        report.footer = buildFailureReportFooter(ctx, {
          expiresHours: actionFailureIssueExpiresHours,
          failureFields: buildFailureMatchMetadata({
            workflowId: workflowID,
            branch: currentBranch,
            pullRequestNumber: pullRequest?.number,
            failureCategories,
            failureCause: terminalOutputFailureCause,
          }),
        });

        report.preamble = getDetectionCautionBlocks(workflowName, runUrl);
        const request = renderIssueParameters({ owner, repo, title: issueTitle, labels: [getIssueLabel()], headers: { "X-GitHub-Api-Version": GITHUB_API_VERSION } }, report);
        const { title: reportTitle, body: issueBody } = request;

        let newIssue;
        if (failureIssue) {
          try {
            await github.rest.issues.addLabels({
              owner,
              repo,
              issue_number: failureIssue.number,
              labels: [getIssueLabel()],
              headers: { "X-GitHub-Api-Version": GITHUB_API_VERSION },
            });
          } catch (error) {
            setFailureIssueOutputs(failureIssue);
            core.warning(`Could not add the identifying label to reused failure issue #${failureIssue.number}: ${getErrorMessage(error)}`);
            return;
          }
          setFailureIssueOutputs(failureIssue);
          newIssue = await github.rest.issues.update({
            owner,
            repo,
            issue_number: failureIssue.number,
            title: reportTitle,
            body: issueBody,
            state: "open",
            headers: { "X-GitHub-Api-Version": GITHUB_API_VERSION },
          });
          core.info(`✓ Reused failure issue #${newIssue.data.number}: ${newIssue.data.html_url}`);
        } else {
          newIssue = await createReportIssue(github, request);
          core.info(`✓ Created new issue #${newIssue.data.number}: ${newIssue.data.html_url}`);
          setFailureIssueOutputs(newIssue.data);
        }

        // Link as sub-issue to parent if parent issue was created
        if (parentIssue) {
          try {
            await linkSubIssue(parentIssue.node_id, newIssue.data.node_id, parentIssue.number, newIssue.data.number);
          } catch (error) {
            core.warning(`Could not link issue as sub-issue: ${getErrorMessage(error)}`);
            // Continue even if linking fails
          }
        }

        // Cascade detection: check for storm of failures within the window
        await detectAndHandleFailureCascade(owner, repo, newIssue.data.number);
      }
    } catch (error) {
      if (isIssueWritePermissionError(error)) {
        core.info(`Skipping failure tracking issue creation/update: token lacks issues:write permission (${getErrorMessage(error)})`);
      } else {
        core.warning(`Failed to create or update failure tracking issue: ${getErrorMessage(error)}`);
      }
      // Don't fail the workflow if we can't create the issue
    }
  } catch (error) {
    core.warning(`Error in handle_agent_failure: ${getErrorMessage(error)}`);
    // Don't fail the workflow
  }
}

module.exports = {
  extractShellCommandPreview,
  readModelEndpointMismatch,
  buildModelEndpointMismatchContext,
  isInvalidatedPRMergeCheckout,
  main,
  buildCodePushFailureContext,
  buildPushRepoMemoryFailureContext,
  buildAppTokenMintingFailedContext,
  buildLockdownCheckFailedContext,
  buildOAuthTokenCheckFailedContext,
  buildStaleLockFileFailedContext,
  buildDailyAICExceededContext,
  buildDailyAICGuardrailErrorContext,
  buildOptimizeTokenConsumptionContext,
  buildTimeoutContext,
  shouldBuildEngineFailureContext,
  isReusableFailureIssue,
  findExistingFailureIssue,
  buildFailureMatchMetadata,
  updateFailureIncident,
  refreshFailureIssueExpiration,
  parseHTMLCommentMetadata,
  isIssueWritePermissionError,
  setFailureIssueOutputs,
  buildAssignCopilotFailureContext,
  buildEngineFailureContext,
  buildSafeOutputsCliInvocationContext,
  isDroppedPipeSafeOutputsCommand,
  detectAWFFirewallStartupFailureFromLog,
  buildReportIncompleteContext,
  getFailedAgentDiagnostics,
  buildFailureDiagnosticsContext,
  buildMCPPolicyErrorContext,
  buildCopilotOrgBillingErrorContext,
  detectCopilotOrgBillingErrorFromLog,
  buildCopilotAgentNotFoundContext,
  detectCopilotAgentNotFoundFromLog,
  buildModelNotSupportedErrorContext,
  buildHTTP400ResponseErrorContext,
  buildMissingDataContext,
  resolveCacheMemoryRestored,
  buildMissingToolContext,
  buildPermissionDeniedContext,
  normalizeDeniedPermissionCommand,
  loadToolDenialsExceededEvents,
  buildToolDenialsExceededContext,
  buildCredentialAuthErrorContext,
  readCopilotAuthenticationFailure,
  buildCopilotAuthenticationErrorContext,
  buildAssignmentErrorsContext,
  buildAICreditsRateLimitErrorContext,
  buildUnknownModelAICreditsContext,
  buildMissingModelPricingContext,
  buildModelPricingFrontmatterSnippet,
  fetchModelPricingFromModelsDev,
  hasEngineMaxRunsExceededSignal,
  hasEngineRateLimit429Signal,
  hasEngineRateLimit429InOTELMirror,
  detectEngineRateLimit429Failure,
  buildEngineMaxRunsExceededContext,
  buildEngineRateLimit429Context,
  hasEngineMaxCacheMissesExceededSignal,
  buildEngineMaxCacheMissesExceededContext,
  hasShellExpansionGuardRejectedSignal,
  buildShellExpansionGuardRejectedContext,
  readTokenUsageMarkdown,
  parseFirewallAuthErrors,
  parseMaxAICreditsFromAuditLog,
  parseAICreditsErrorInfoFromAuditLog,
  getActionFailureIssueExpiresHours,
  hasAgentTerminalReasonCompleted,
  detectAndHandleFailureCascade,
  findRecentFailureIssues,
  buildSecretVerificationContext,
  CASCADE_WINDOW_MINUTES,
  CASCADE_WINDOW_MS,
  CASCADE_THRESHOLD,
  CASCADE_LABEL,
  CASCADE_ROLLUP_LABEL,
  CASCADE_ROLLUP_TITLE,
  FAILURE_TITLE_PATTERN,
  buildFailureMatchCategories,
  hasMCPTransportWedge,
  getAgentStdioLogPath,
  getAgentSessionPath,
  buildFailureIssueTitle,
  FAILURE_CATEGORIES_PATH,
};
