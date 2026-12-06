// @ts-check
// @safe-outputs-exempt SEC-005: the job writes only its own workflow's history branch in the current repository, taken from the GitHub Actions context.
"use strict";

/**
 * The push_routing_history job: records one finished run in its workflow's adaptive-routing history,
 * state.json and runs.jsonl on memory/adaptive-routing/<workflow> (routing_history.cjs).
 *
 * The job runs after the conclusion job has published the run's unified session. It reads the
 * routing verdict, the pair AWF selected and what the run cost from that session, charges earlier
 * runs whose own save never landed, and saves through repo-memory's save loop. When another run
 * moved the branch first, the loop re-applies this run to the newest files, so concurrent runs all
 * land and none counts twice.
 */

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { isAgentExecutionEvent, isKnownAgentErrorCategory } = require("./agent_execution.cjs");
const { ERR_API, ERR_CONFIG, ERR_SYSTEM, ERR_VALIDATION } = require("./error_codes.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { ROUTING_JUDGE_IDS } = require("./evals_constants.cjs");
const { getGitAuthEnv } = require("./git_auth_helpers.cjs");
const { execGitSync } = require("./git_helpers.cjs");
const { readJsonlFile } = require("./jsonl_helpers.cjs");
const { pushRepoMemoryChangesWithRetry } = require("./push_repo_memory.cjs");
const { renderReport } = require("./report_ast.cjs");
const { attributeRequest, routedRequests } = require("./routing_analytics.cjs");
const { BOUNDS, applyRun, emptyState, receiptBound, trimRuns } = require("./routing_history.cjs");
const { fetchRecentWorkflowRuns, isEligibleRun, isSavedConclusion, settledMinRunNumber } = require("./routing_save_guard.cjs");

/** @typedef {import("./routing_history.cjs").HistoryState} HistoryState */

const BRANCH_PREFIX = "memory/adaptive-routing/";
const [QUALITY_ID, ENVIRONMENT_ID] = ROUTING_JUDGE_IDS;
const STATE_FILE = "state.json";
const RUNS_FILE = "runs.jsonl";
const DEFAULT_SESSION_FILE = "/tmp/gh-aw/usage/aw_session.jsonl";
const EMPTY_TREE = "4b825dc642cb6eb9a060e54bf8d69288fbee4904";
const CLASSIFIER_PURPOSE = "routing_classification";
// The job that runs this script, as the jobs API names it.
const WRITER_JOB = "push_routing_history";
// Hard ceiling on listWorkflowRuns calls across an entire save invocation (including reapply retries).
const MAX_LIST_CALLS = 2;
// Cap distinct workflow-definition revision reads per reconciliation scan.
const MAX_DEFINITION_LOOKUPS = 16;
// Gaps whose higher listed neighbour is within 5 minutes of the scan can still reflect GitHub
// Actions run-list lag; older gaps bracketed by an atomic unfiltered page are treated as deleted.
const RECENT_GAP_MS = 5 * 60 * 1000;
const LEVELS = new Set(["economy", "balanced", "robust"]);
const MODES = new Set(["observe", "live"]);
const OUTCOMES = new Set(["success", "failure", "skip"]);
const SKIP_REASONS = new Set(["cancelled", "infrastructure", "rate_limited", "pair_mismatch", "unknown_evidence"]);
// AWF's provider keys, written as contract 1 names them.
/** @type {Record<string, string>} */
const PROVIDER_NAMES = { copilot: "github-copilot" };
const WORKFLOW_ID = /^[A-Za-z0-9][A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+)*$/;
const SCOPE_PART = /^[a-z0-9][a-z0-9-]*$/;
const BOT_IDENTITY = ["-c", "user.name=github-actions[bot]", "-c", "user.email=41898282+github-actions[bot]@users.noreply.github.com"];

/** @param {unknown} value @returns {value is Record<string, any>} */
const isRecord = value => value !== null && typeof value === "object" && !Array.isArray(value);

/** Seconds precision, as the history's examples show. */
const timestamp = () => new Date().toISOString().replace(/\.\d{3}Z$/, "Z");

/**
 * The job's compiled configuration.
 * @param {Record<string, string | undefined>} env
 */
function readConfig(env) {
  const workflow = env.GH_AW_ROUTING_WORKFLOW || "";
  if (!WORKFLOW_ID.test(workflow) || workflow.length > 100 || workflow.endsWith(".lock")) throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_WORKFLOW is not a workflow ID: ${JSON.stringify(workflow)}`);
  const generation = env.GH_AW_ROUTING_GENERATION || "";
  if (!/^[0-9a-f]{64}:[0-9a-f]{64}$/.test(generation)) throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_GENERATION is not a workflow definition hash`);
  const mode = env.GH_AW_ROUTING_MODE || "";
  if (!MODES.has(mode)) throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_MODE must be observe or live, not ${JSON.stringify(mode)}`);
  const engine = env.GH_AW_ROUTING_ENGINE || "";
  const goal = env.GH_AW_ROUTING_GOAL || "";
  if (!SCOPE_PART.test(engine) || !SCOPE_PART.test(goal)) throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_ENGINE and GH_AW_ROUTING_GOAL must name the routing scope`);
  // A level chosen at run time arrives resolved; anything else shares records across levels.
  const requestedLevel = env.GH_AW_ROUTING_LEVEL || "";
  const level = LEVELS.has(requestedLevel) ? requestedLevel : "shared";
  let subAgentModels;
  if (env.GH_AW_INFO_SUB_AGENT_MODELS) {
    try {
      subAgentModels = JSON.parse(env.GH_AW_INFO_SUB_AGENT_MODELS);
    } catch (error) {
      throw new Error(`${ERR_CONFIG}: GH_AW_INFO_SUB_AGENT_MODELS is not JSON: ${getErrorMessage(error)}`, { cause: error });
    }
    if (!Array.isArray(subAgentModels)) throw new Error(`${ERR_CONFIG}: GH_AW_INFO_SUB_AGENT_MODELS must be an array`);
  }
  const exploreAllowedRaw = (env.GH_AW_ROUTING_EXPLORE_ALLOWED || "").trim();
  const prepare = exploreAllowedRaw === "true" ? { explore_allowed: true } : exploreAllowedRaw === "false" ? { explore_allowed: false } : null;
  const exploreReason = (env.GH_AW_ROUTING_EXPLORE_REASON || "").trim() || null;
  return {
    workflow,
    generation,
    mode,
    scope: `${engine}/${goal}/${level}`,
    branch: BRANCH_PREFIX + workflow,
    sessionFile: env.GH_AW_ROUTING_SESSION_FILE || DEFAULT_SESSION_FILE,
    subAgentModels,
    prepare,
    exploreReason,
  };
}

/**
 * Why this run must not update the history, or "" when it may: only first attempts of eligible
 * events (excluding non-target pull_request events) whose workflow definition comes from the
 * default branch are recorded.
 * @param {{attempt: number, workflowRef: string, defaultBranch: string, eventName?: string}} run
 */
function ineligibility({ attempt, workflowRef, defaultBranch, eventName = "" }) {
  if (attempt !== 1) return `attempt ${attempt} is a re-run; only first attempts are recorded`;
  const ref = workflowRef.slice(workflowRef.lastIndexOf("@") + 1);
  if (!defaultBranch || ref !== `refs/heads/${defaultBranch}`) return `the workflow definition comes from ${ref || "an unknown ref"}, not the default branch`;
  if (eventName && !isEligibleRun({ event: eventName, head_branch: defaultBranch }, defaultBranch)) {
    return `event ${eventName} is not eligible for routing history`;
  }
  return "";
}

/**
 * The run's unified session. A missing file means the usage artifact never arrived, which fails the
 * job, so the next save can charge the run as unsaved.
 * @param {string} file
 */
function readSession(file) {
  if (!fs.existsSync(file)) throw new Error(`${ERR_SYSTEM}: The run's unified session is missing (${file}); the usage artifact was not published`);
  return [...readJsonlFile(file, { strict: true })];
}

// Only canonical AWF-masked firewall log/audit directories are trusted for selection receipts
// and positive pre-selection failure proofs; legacy sibling directories are agent-writable.
const PROTECTED_FIREWALL_DIRS = ["sandbox/firewall/logs/api-proxy-logs/", "sandbox/firewall/audit/api-proxy-logs/"];
const PROTECTED_ROUTING_FILES = PROTECTED_FIREWALL_DIRS.flatMap(dir => ["adaptive-selection.jsonl", "model-routing.jsonl", "token-usage.jsonl"].map(file => `${dir}${file}`));

/**
 * @param {unknown} p
 * @param {string} file
 */
function isProtectedFirewallPath(p, file) {
  if (typeof p !== "string") return false;
  const normalized = p.replace(/\\/g, "/");
  return PROTECTED_FIREWALL_DIRS.some(dir => normalized === `${dir}${file}`);
}

/** @param {unknown[]} events */
function selectionReceipt(events) {
  for (let i = events.length - 1; i >= 0; i--) {
    const event = events[i];
    if (
      isRecord(event) &&
      event.type === "firewall.routing_learning" &&
      isRecord(event.data) &&
      event.provenance?.component === "firewall" &&
      event.provenance?.phase === "agent" &&
      isProtectedFirewallPath(event.provenance?.path, "adaptive-selection.jsonl")
    ) {
      return event.data;
    }
  }
  return null;
}

/** @param {string} provider */
const mapProviderName = provider => (Object.hasOwn(PROVIDER_NAMES, provider) ? PROVIDER_NAMES[provider] : provider);

/**
 * Derive served request evidence for run summaries: the first served deviated primary pair (if any)
 * and whether at least one main request was served as selected. Requires a matching usage requestId
 * so guard-rejected or unserved requests are never reported as the model that ran.
 * @param {Record<string, any>[]} routing
 * @param {Record<string, any>[]} usage
 * @param {unknown} subAgentModels
 */
function servedPrimaryEvidence(routing, usage, subAgentModels) {
  const served = new Set(usage.flatMap(u => (typeof u.requestId === "string" && u.requestId ? [u.requestId] : [])));
  if (served.size === 0) return { actualPair: null, servedMain: false };
  let servedMain = false;
  /** @type {string | null} */
  let actualPair = null;
  for (const r of routing) {
    if (r.stage !== "request" || r.purpose === CLASSIFIER_PURPOSE) continue;
    if (typeof r.requestId !== "string" || !served.has(r.requestId)) continue;
    if (r.errorSource === "awf" || r.outcome === "failed" || (typeof r.status === "number" && r.status >= 400)) continue;
    const role = attributeRequest(r, r.provider, subAgentModels);
    if (role === "main") {
      servedMain = true;
    } else if (role === "deviated" && actualPair === null && typeof r.requestedModel === "string" && r.requestedModel) {
      const effort = typeof r.requestedEffort === "string" && r.requestedEffort ? r.requestedEffort : "none";
      actualPair = typeof r.provider === "string" && r.provider ? `${mapProviderName(r.provider)}/${r.requestedModel}@${effort}` : `${r.requestedModel}@${effort}`;
    }
  }
  return { actualPair, servedMain };
}

/** @param {unknown[]} events */
function routingJudgeAnswers(events) {
  const answers = new Map();
  for (const event of events) {
    if (!isRecord(event) || event.type !== "eval.result" || event.provenance?.component !== "eval" || event.provenance?.phase !== "evals") continue;
    const { id, answer } = event.data ?? {};
    if (ROUTING_JUDGE_IDS.includes(id) && ["YES", "NO", "UNKNOWN"].includes(answer)) answers.set(id, answer);
  }
  return answers;
}

/**
 * Request IDs whose agent-phase routing record identifies them as classifier calls.
 * @param {Map<string, Record<string, any> | null>} routes
 */
const classifierIds = routes => new Set([...routes].flatMap(([id, route]) => (route?.purpose === CLASSIFIER_PURPOSE ? [id] : [])));

/**
 * Positive proof from protected AWF logs that routing failed before selecting a model.
 * Reject unrecognized records and collector warnings that could hide routing evidence.
 * @param {unknown[]} events
 * @param {Record<string, any>[]} routingEvents
 * @param {Record<string, any>[]} usageEvents
 */
function isPreSelectionFailure(events, routingEvents, usageEvents) {
  let hasFailure = false;
  for (const event of routingEvents) {
    if (!isProtectedFirewallPath(event.provenance?.path, "model-routing.jsonl")) return false;
    const { stage, phase, purpose } = event.data;
    if (stage === "failure" && phase !== "primary") {
      hasFailure = true;
      continue;
    }
    if ((stage !== "classification" && stage !== "request") || purpose !== CLASSIFIER_PURPOSE) return false;
  }
  if (!hasFailure) return false;
  const hasReceiptOrIncompleteLogs = events.some(event => {
    if (!isRecord(event)) return false;
    const { component, phase, path } = event.provenance ?? {};
    if (component === "firewall" && phase === "agent") {
      // The collector can preserve unrecognized rows as generic firewall events.
      if (isProtectedFirewallPath(path, "adaptive-selection.jsonl")) return true;
      if (isProtectedFirewallPath(path, "model-routing.jsonl")) return event.type !== "firewall.model_routing" || !isRecord(event.data);
      if (isProtectedFirewallPath(path, "token-usage.jsonl")) return event.type !== "firewall.token_usage" || !isRecord(event.data);
    }
    if (event.type !== "session.collection_warning" || component !== "collector" || phase !== "conclusion") return false;
    const source = event.data?.path;
    if (typeof source !== "string" || !source.trim()) return true;
    // The collector can report a skipped directory rather than the file within it.
    const normalized = source.replace(/\\/g, "/").replace(/\/+$/, "");
    return PROTECTED_ROUTING_FILES.some(file => file === normalized || file.startsWith(`${normalized}/`));
  });
  if (hasReceiptOrIncompleteLogs) return false;
  const routing = routingEvents.map(event => ({ ...event.data, request_id: event.data.requestId, requested_model: event.data.requestedModel }));
  const classifier = classifierIds(routedRequests(routing));
  return usageEvents.every(event => {
    if (!isProtectedFirewallPath(event.provenance?.path, "token-usage.jsonl")) return false;
    const { purpose, requestId } = event.data;
    if (purpose !== undefined && purpose !== null) return purpose === CLASSIFIER_PURPOSE;
    return typeof requestId === "string" && classifier.has(requestId);
  });
}

/**
 * What the run's session says about it: the routing verdict (contract 4), the pair AWF selected
 * (contract 1) and the run's cost from AWF's records. Only agent-phase AWF records count; threat
 * detection's are not the agent's.
 * @param {unknown[]} events
 * @param {unknown} [subAgentModels] the compiled sub-agent model declarations, as aw_info records them
 */
function sessionEvidence(events, subAgentModels) {
  /**
   * @param {string} type
   * @returns {Record<string, any>[]}
   */
  const agentFirewallEvents = type => events.flatMap(event => (isRecord(event) && event.type === type && isRecord(event.data) && event.provenance?.component === "firewall" && event.provenance?.phase === "agent" ? [event] : []));
  // T-UAS-094: only the conclusion job's collector emits the verdict; any other source is dropped.
  const verdict = events.filter(event => isRecord(event) && event.type === "routing.observation" && isRecord(event.data) && event.provenance?.component === "collector" && event.provenance?.phase === "conclusion").at(-1);
  // routing_analytics attributes AWF's records by their raw field names.
  const routingEvents = agentFirewallEvents("firewall.model_routing");
  const usageEvents = agentFirewallEvents("firewall.token_usage");
  /** @type {Record<string, any>[]} */
  const routing = routingEvents.map(event => ({ ...event.data, request_id: event.data.requestId, requested_model: event.data.requestedModel }));
  const usage = usageEvents.map(event => event.data);
  const rawReceipt = selectionReceipt(events);
  /** @type {Record<string, any> | null} */
  const receipt = rawReceipt
    ? {
        ...rawReceipt,
        explore_allowed: rawReceipt.explore_allowed ?? rawReceipt.exploreAllowed,
        ...(isRecord(rawReceipt.concurrency) ? { concurrency: { ...rawReceipt.concurrency, in_flight: rawReceipt.concurrency.in_flight ?? rawReceipt.concurrency.inFlight } } : {}),
      }
    : null;
  const selection = routing.filter(record => record.stage === "selection").at(-1);
  const preSelectionFailure = isPreSelectionFailure(events, routingEvents, usageEvents);
  let observation = isRecord(verdict) ? validObservation(verdict.data) : null;
  const pair = selection ? pairName(selection) : null;
  const { actualPair, servedMain } = servedPrimaryEvidence(routing, usage, subAgentModels);
  // A verdict on a pair the records do not name cannot count for any pair.
  if (observation && !pair) observation = { outcome: "skip", reason: "unknown_evidence" };
  const selectionSource = typeof selection?.selectionSource === "string" ? selection.selectionSource : null;
  const fallbackReason = typeof selection?.fallbackReason === "string" ? selection.fallbackReason : null;
  const fallbackTier = typeof selection?.fallbackTier === "string" ? selection.fallbackTier : null;
  const answers = routingJudgeAnswers(events);
  const execution = events.filter(event => isRecord(event) && event.type === "agent.execution" && event.provenance?.component === "execution" && event.provenance?.phase === "agent").at(-1);
  let errors;
  try {
    if (isAgentExecutionEvent(execution)) errors = execution.data.categories.filter(isKnownAgentErrorCategory);
  } catch {
    core.warning("Ignoring invalid agent execution categories in the routing history");
  }
  return {
    observation,
    pair,
    cost: runCost(usage, routing, subAgentModels),
    ...(actualPair ? { actualPair } : {}),
    ...(receipt && servedMain ? { servedMain: true } : {}),
    ...(receipt ? { receipt } : {}),
    ...(preSelectionFailure ? { preSelectionFailure: true } : {}),
    ...(selectionSource ? { selectionSource } : {}),
    ...(fallbackReason ? { fallbackReason } : {}),
    ...(fallbackTier ? { fallbackTier } : {}),
    ...(answers.has(QUALITY_ID) ? { quality: answers.get(QUALITY_ID) } : {}),
    ...(answers.has(ENVIRONMENT_ID) ? { environment: answers.get(ENVIRONMENT_ID) } : {}),
    ...(errors?.length ? { errors } : {}),
  };
}

/** @param {unknown} data */
function validObservation(data) {
  if (!isRecord(data) || !OUTCOMES.has(data.outcome)) return { outcome: "skip", reason: "unknown_evidence" };
  if (data.outcome !== "skip") return { outcome: data.outcome };
  return { outcome: "skip", reason: SKIP_REASONS.has(data.reason) ? data.reason : "unknown_evidence" };
}

/**
 * `<provider>/<wire model>@<effort>`, as AWF names the pair it selected.
 * @param {Record<string, any>} selection
 */
function pairName(selection) {
  const provider = typeof selection.selectedProvider === "string" && selection.selectedProvider ? selection.selectedProvider : selection.provider;
  const model = selection.wireModel;
  if (typeof provider !== "string" || !provider || typeof model !== "string" || !model) return null;
  const effort = typeof selection.selectedEffort === "string" && selection.selectedEffort ? selection.selectedEffort : "none";
  return `${mapProviderName(provider)}/${model}@${effort}`;
}

/** @param {unknown} value @returns {number | null} */
const count = value => (typeof value === "number" && Number.isFinite(value) && value >= 0 ? value : null);

/**
 * One main request's counts as contract 4 defines them: input excluding cache, cache read, cache
 * write and output. AWF's records keep each provider's own input count, which includes cache for
 * some responses and not others. The record's flag says which when AWF provides it. Otherwise
 * Anthropic counts exclude cache, OpenAI counts include cache, and for Copilot (or any other
 * provider) an input count smaller than the cache cannot include it while any other count is taken
 * to include it, which undercounts only a request whose new input exceeds its cached input.
 * @param {Record<string, any>} used the record's usage
 * @param {unknown} [provider] the record's provider
 * @returns {number[] | null}
 */
function requestTokens(used, provider) {
  const input = count(used.inputTokens);
  const cacheRead = count(used.cacheReadInputTokens);
  const cacheWrite = count(used.cacheCreationInputTokens);
  const output = count(used.outputTokens);
  if (input === null || cacheRead === null || cacheWrite === null || output === null) return null;
  const cached = cacheRead + cacheWrite;
  const includesCache = typeof used.inputTokensIncludeCache === "boolean" ? used.inputTokensIncludeCache : provider === "anthropic" ? false : provider === "openai" ? true : input >= cached;
  // As AWF's credit meter reads an input count that includes cache.
  return [includesCache ? Math.max(0, input - cached) : input, cacheRead, cacheWrite, output];
}

/**
 * The run's cost from AWF's records (contract 4): `credits` over every agent request except the
 * router's classifier call, and `model_credits` and token counts over the main conversation's
 * requests. `credits` is null when any covered request lacks a price, `model_credits` is null
 * whenever `credits` is null or there are no main requests, and `tokens` is null when a main
 * request lacks a count.
 * @param {Record<string, any>[]} usage firewall.token_usage data
 * @param {Record<string, any>[]} routing firewall.model_routing data with raw request fields
 * @param {unknown} subAgentModels
 */
function runCost(usage, routing, subAgentModels) {
  const routes = routedRequests(routing);
  const classifier = classifierIds(routes);
  const seen = new Set();
  /** @type {number | null} */
  let credits = 0;
  /** @type {number | null} */
  let modelCredits = 0;
  /** @type {number[] | null} */
  let tokens = [0, 0, 0, 0];
  /** @type {number | null} */
  let reasoning = 0;
  let requests = 0;
  let main = 0;
  for (const record of usage) {
    const id = typeof record.requestId === "string" && record.requestId ? record.requestId : null;
    if (record.purpose === CLASSIFIER_PURPOSE || (id && classifier.has(id))) continue;
    // Count each proxy request once, even when it appears in replicated logs.
    if (id && seen.has(id)) continue;
    if (id) seen.add(id);
    requests++;
    const aic = count(record.aic);
    credits = credits === null || aic === null ? null : credits + aic;
    if (!id || attributeRequest(routes.get(id), record.provider, subAgentModels) !== "main") continue;
    main++;
    modelCredits = modelCredits === null || aic === null ? null : modelCredits + aic;
    const used = isRecord(record.usage) ? record.usage : {};
    const counts = requestTokens(used, record.provider);
    if (tokens === null || counts === null) {
      tokens = null;
      continue;
    }
    const totals = tokens;
    tokens = counts.map((value, index) => totals[index] + value);
    const reasoned = count(used.reasoningOutputTokens);
    reasoning = reasoning === null || reasoned === null ? null : reasoning + reasoned;
  }
  const round = (/** @type {number | null} */ value) => (value === null ? null : Number(value.toFixed(6)));
  const totalCredits = requests > 0 ? round(credits) : null;
  return {
    credits: totalCredits,
    model_credits: totalCredits !== null && main > 0 ? round(modelCredits) : null,
    tokens: main > 0 && tokens !== null ? [...tokens, reasoning] : null,
  };
}

/**
 * A missing branch is an empty history (contract 5).
 * @param {string} workspaceDir
 * @param {string} workflow
 * @returns {{state: HistoryState, runs: any[]}}
 */
function readHistory(workspaceDir, workflow) {
  const statePath = path.join(workspaceDir, STATE_FILE);
  const runsPath = path.join(workspaceDir, RUNS_FILE);
  /** @type {HistoryState} */
  let state = emptyState(workflow);
  if (fs.existsSync(statePath)) {
    try {
      state = JSON.parse(fs.readFileSync(statePath, "utf8"));
    } catch (error) {
      throw new Error(`${ERR_VALIDATION}: ${STATE_FILE} is not readable JSON: ${getErrorMessage(error)}`, { cause: error });
    }
  }
  if (!isRecord(state) || state.v !== 2 || state.workflow !== workflow || !isRecord(state.scopes)) {
    throw new Error(`${ERR_VALIDATION}: ${STATE_FILE} is not a version 2 routing history for ${workflow}`);
  }
  if (
    state.generation !== null &&
    (!isRecord(state.generation) || typeof state.generation.hash !== "string" || !/^[0-9a-f]{64}:[0-9a-f]{64}$/.test(state.generation.hash) || !Number.isSafeInteger(state.generation.since_run) || state.generation.since_run < 1)
  ) {
    throw new Error(`${ERR_VALIDATION}: ${STATE_FILE} has an invalid generation fence`);
  }
  const runs = fs.existsSync(runsPath) ? [...readJsonlFile(runsPath, { strict: true })] : [];
  return { state, runs };
}

/**
 * @param {string} workspaceDir
 * @param {HistoryState} state
 * @param {any[]} runs
 * @param {string} runId
 */
function commitHistory(workspaceDir, state, runs, runId) {
  try {
    fs.writeFileSync(path.join(workspaceDir, STATE_FILE), `${JSON.stringify(state)}\n`);
    fs.writeFileSync(path.join(workspaceDir, RUNS_FILE), runs.map(line => `${JSON.stringify(line)}\n`).join(""));
  } catch (error) {
    throw new Error(`${ERR_SYSTEM}: Could not write the routing history: ${getErrorMessage(error)}`, { cause: error });
  }
  execGitSync(["add", "--", STATE_FILE, RUNS_FILE], { cwd: workspaceDir, stdio: "pipe" });
  execGitSync([...BOT_IDENTITY, "commit", "-m", `Record workflow run ${runId} in the routing history`], { cwd: workspaceDir, stdio: "pipe" });
}

/**
 * Check out the history branch in a fresh repository, creating it on the first write with a root
 * commit made through the API, which GitHub signs. If another run creates it first, use theirs.
 * @param {{githubClient: any, owner: string, repo: string, branch: string, workspaceDir: string, token: string, serverHost: string, remoteUrl?: string}} options
 * @returns {Promise<string>} the head the save builds on
 */
async function checkoutHistoryBranch({ githubClient, owner, repo, branch, workspaceDir, token, serverHost, remoteUrl }) {
  const env = { ...process.env, ...getGitAuthEnv(token) };
  execGitSync(["init", "--quiet"], { cwd: workspaceDir, stdio: "pipe" });
  execGitSync(["remote", "add", "origin", remoteUrl || `https://${serverHost}/${owner}/${repo}.git`], { cwd: workspaceDir, stdio: "pipe" });
  for (let attempt = 0; attempt < 2; attempt++) {
    try {
      execGitSync(["fetch", "--quiet", "--no-tags", "--depth=1", "origin", `+refs/heads/${branch}:refs/remotes/origin/history`], { cwd: workspaceDir, env, stdio: "pipe", suppressLogs: true });
      execGitSync(["checkout", "--quiet", "-B", branch, "refs/remotes/origin/history"], { cwd: workspaceDir, stdio: "pipe" });
      return execGitSync(["rev-parse", "HEAD"], { cwd: workspaceDir, stdio: "pipe" }).trim();
    } catch (error) {
      if (attempt > 0 || !/couldn't find remote ref|remote branch .* not found/i.test(getErrorMessage(error))) throw error;
    }
    const { data: root } = await githubClient.rest.git.createCommit({ owner, repo, message: `Initialize ${branch}`, tree: EMPTY_TREE, parents: [] });
    core.info(`Created the history's root commit ${root.sha} (signature verified: ${root.verification?.verified === true})`);
    try {
      await githubClient.rest.git.createRef({ owner, repo, ref: `refs/heads/${branch}`, sha: root.sha });
    } catch (error) {
      if (!/422|Reference already exists/i.test(getErrorMessage(error))) throw error;
      core.info(`Another run created ${branch} first; recording on top of it`);
    }
  }
  throw new Error(`${ERR_API}: Could not check out ${branch}`);
}

/** A run's creation time in whole seconds, or null. */
function createdSecond(run) {
  const ms = typeof run?.created_at === "string" ? Date.parse(run.created_at) : NaN;
  return Number.isFinite(ms) ? Math.floor(ms / 1000) : null;
}

/**
 * Deduplicate and sort unfiltered runs ascending by `run_number` for gap and boundary checks.
 * @param {any[]} items
 * @param {boolean} reachedStart
 */
function indexRuns(items, reachedStart) {
  /** @type {Map<number, any>} */
  const byNumber = new Map();
  for (const item of items) {
    if (Number.isInteger(item?.run_number) && !byNumber.has(item.run_number)) {
      byNumber.set(item.run_number, item);
    }
  }
  const sorted = [...byNumber.values()].sort((a, b) => a.run_number - b.run_number);
  return {
    reachedStart,
    sorted,
    minNum: sorted.length > 0 ? sorted[0].run_number : Infinity,
    maxNum: sorted.length > 0 ? sorted[sorted.length - 1].run_number : -Infinity,
  };
}

/**
 * Inspect whether `indexed` brackets both sides of an absent `[startNum, endNum]` range with a
 * higher listed neighbour strictly older than `RECENT_GAP_MS` (5 minutes), returning both
 * neighbours' creation seconds when confirmed or `null` otherwise.
 * @param {ReturnType<typeof indexRuns>} indexed
 * @param {number} startNum
 * @param {number} endNum
 * @param {number} nowMs
 * @returns {{ higherSec: number, lowerSec: number | null } | null}
 */
function oldGapNeighbours(indexed, startNum, endNum, nowMs) {
  if (!indexed || indexed.sorted.length === 0 || !(indexed.minNum < startNum)) return null;
  const higherIdx = indexed.sorted.findIndex(item => item.run_number > endNum);
  if (higherIdx <= 0) return null;
  const lower = indexed.sorted[higherIdx - 1];
  if (lower.run_number >= startNum) return null;
  const higher = indexed.sorted[higherIdx];
  const neighbourCreatedMs = Date.parse(higher.created_at);
  if (!Number.isFinite(neighbourCreatedMs) || nowMs - neighbourCreatedMs <= RECENT_GAP_MS) return null;
  const higherSec = createdSecond(higher);
  if (higherSec === null) return null;
  return { higherSec, lowerSec: createdSecond(lower) };
}

/**
 * An unseen gap `[startNum, endNum]` is confirmed deleted only when a single atomic unfiltered
 * page brackets both sides, its higher listed neighbour is older than `RECENT_GAP_MS`, and neither
 * neighbour sits on an open same-second page edge where tied runs could spill onto an adjacent page.
 * @param {number} startNum
 * @param {number} endNum
 * @param {Array<ReturnType<typeof indexRuns> & { page: number, timed: boolean, oldest: number, newest: number }>} atomicPages
 * @param {number} nowMs
 */
function isConfirmedDeletedGap(startNum, endNum, atomicPages, nowMs) {
  for (const page of atomicPages) {
    const gap = oldGapNeighbours(page, startNum, endNum, nowMs);
    if (!gap) continue;
    const bottomSafe = page.reachedStart || (page.timed && gap.higherSec > page.oldest && gap.lowerSec !== null && gap.lowerSec > page.oldest);
    if (!bottomSafe) continue;
    const topSafe = page.page === 1 || (page.timed && gap.higherSec < page.newest && (gap.lowerSec === null || gap.lowerSec < page.newest));
    if (topSafe) return true;
  }
  return false;
}

/**
 * Read the compiled `GH_AW_ROUTING_GENERATION` hash from the workflow lock file at `ref` so
 * failed saves straddling a generation edit on the default branch can be attributed to their true
 * definition. Never called for `pull_request_target` runs whose REST `head_sha` is the PR head.
 * Returns `null` when unavailable so the reducer fails closed.
 * @param {{githubClient: any, owner: string, repo: string, workflowPath: string, ref: string}} options
 */
async function readRunGeneration({ githubClient, owner, repo, workflowPath, ref }) {
  if (!workflowPath || !ref || typeof githubClient?.rest?.repos?.getContent !== "function") return null;
  try {
    const { data } = await githubClient.rest.repos.getContent({ owner, repo, path: workflowPath, ref });
    if (!data || typeof data.content !== "string") return null;
    const text = Buffer.from(data.content, data.encoding === "base64" ? "base64" : "utf8").toString("utf8");
    const match = /\bGH_AW_ROUTING_GENERATION:\s*["']?([0-9a-f]{64}:[0-9a-f]{64})["']?/.exec(text);
    return match ? match[1] : null;
  } catch (error) {
    if (error && typeof error === "object" && "status" in error && error.status === 404) return null;
    throw error;
  }
}

/**
 * Reconcile earlier eligible first attempts whose own save never landed (contract 5) using at most
 * 2 unfiltered `listWorkflowRuns` pages per invocation.
 *
 * - Empty history (`state.generation === null`): returns immediately with 0 REST calls so the first
 *   writer establishes `reconciled_through = runNumber`.
 * - Sequential runs (`runNumber <= floor + 1` and no pending `unresolved_runs`): returns immediately
 *   with 0 REST calls.
 * - Gaps or pending obligations: fetches 1 to 2 unfiltered pages (covering default-branch,
 *   `pull_request_target`, and ineligible runs together), inspects jobs only for eligible non-success
 *   runs, and fails closed (`verified: false`) when the gap exceeds 200 runs or the 2-call budget is
 *   exhausted.
 * @param {{githubClient: any, owner: string, repo: string, workflowFile: string, workflowPath?: string, defaultBranch: string, runId: string, runNumber: number, state: HistoryState, runs: any[], generation: string, listBudget?: {remaining: number}, definitionCache?: Map<string, string>, definitionBudget?: {remaining: number}}} options
 * @returns {Promise<{listing: any[], reconciliation: import("./routing_history.cjs").ReconciliationCoverage}>}
 */
async function listRuns({
  githubClient,
  owner,
  repo,
  workflowFile,
  workflowPath = "",
  defaultBranch,
  runId,
  runNumber,
  state,
  runs,
  generation,
  listBudget = { remaining: MAX_LIST_CALLS },
  definitionCache = new Map(),
  definitionBudget = { remaining: MAX_DEFINITION_LOOKUPS },
}) {
  if (state.generation === null || runNumber <= state.reset_after_run + 1 || (state.generation.hash !== generation && runNumber <= state.generation.since_run)) {
    return { listing: [], reconciliation: { verified: true, unresolved: [], resolved: [] } };
  }

  const nowMs = Date.now();
  const baseReconciled = typeof state.reconciled_through === "number" ? state.reconciled_through : 0;
  const floor = Math.max(baseReconciled, state.reset_after_run || 0);
  // Leave tracked unresolved runs at or above this writer's number for a later writer to handle.
  const prevUnresolved = new Set((Array.isArray(state.unresolved_runs) ? state.unresolved_runs : []).filter(n => Number.isInteger(n) && n > state.reset_after_run && n < runNumber));
  const written = new Set(runs.map(line => line.run));
  const writtenNumbers = new Set(runs.map(line => line.number));
  writtenNumbers.add(runNumber);

  // Advance past contiguous runs already recorded in runs.jsonl (e.g. upgrading a legacy state).
  let scanFloor = floor;
  while (scanFloor + 1 < runNumber && writtenNumbers.has(scanFloor + 1)) scanFloor += 1;

  if (runNumber <= scanFloor + 1 && prevUnresolved.size === 0) {
    return { listing: [], reconciliation: { verified: true, unresolved: [], resolved: [] } };
  }

  const needsInterval = runNumber > scanFloor + 1;
  /** @param {any[]} page1Runs */
  const needsPage2 = page1Runs => {
    const settled = settledMinRunNumber(page1Runs);
    if (needsInterval && settled > scanFloor) return true;
    if (prevUnresolved.size === 0) return false;
    const page1Nums = new Set(page1Runs.map(r => r.run_number));
    return [...prevUnresolved].some(n => !page1Nums.has(n) && !(settled < n));
  };

  const fetched = await fetchRecentWorkflowRuns({
    githubClient,
    owner,
    repo,
    workflowFile,
    needsPage2,
    budget: listBudget,
  });
  if (fetched.page2Error !== undefined) {
    core.warning(`Could not list page 2 of earlier runs: ${getErrorMessage(fetched.page2Error)}`);
  }
  if (fetched.pages.length === 0) {
    return { listing: [], reconciliation: { verified: false } };
  }

  /** @type {Map<number, any>} */
  const eligibleByNumber = new Map();
  /** @type {Set<number>} */
  const ineligibleNumbers = new Set();
  for (const run of fetched.runs) {
    const num = run.run_number;
    if (!Number.isInteger(num) || num <= state.reset_after_run || num >= runNumber) continue;
    if (!isEligibleRun(run, defaultBranch)) {
      ineligibleNumbers.add(num);
      continue;
    }
    if (!eligibleByNumber.has(num)) eligibleByNumber.set(num, run);
  }

  const upperNeeded = runNumber - 1;
  /** @type {Set<number>} */
  const coveredInInterval = new Set();
  if (needsInterval) {
    for (const num of writtenNumbers) if (num > scanFloor && num <= upperNeeded) coveredInInterval.add(num);
    for (const num of eligibleByNumber.keys()) if (num > scanFloor && num <= upperNeeded) coveredInInterval.add(num);
    for (const num of ineligibleNumbers) if (num > scanFloor && num <= upperNeeded) coveredInInterval.add(num);
  }
  const intervalComplete = needsInterval && coveredInInterval.size === upperNeeded - scanFloor;

  let verified = fetched.pagesVerified;
  if (verified && needsInterval && !fetched.reachesStart && !intervalComplete && settledMinRunNumber(fetched.runs) > scanFloor) {
    verified = false;
  }

  const atomicPages = fetched.pages
    .filter(p => p.valid && p.runs.length > 0)
    .map(p => {
      let oldest = Infinity;
      let newest = -Infinity;
      let timed = true;
      for (const run of p.runs) {
        const sec = createdSecond(run);
        if (sec === null) {
          timed = false;
        } else {
          if (sec < oldest) oldest = sec;
          if (sec > newest) newest = sec;
        }
      }
      return { ...indexRuns(p.runs, p.reachesStart), page: p.page, timed, oldest, newest };
    });

  let reconciliationCeiling = verified ? runNumber : floor;
  /** @type {number[]} */
  const unresolvedGaps = [];
  if (verified && needsInterval && !intervalComplete) {
    let prev = scanFloor;
    for (const next of [...[...coveredInInterval].sort((a, b) => a - b), upperNeeded + 1]) {
      const gapStart = prev + 1;
      const gapEnd = next - 1;
      prev = next;
      if (gapStart > gapEnd) continue;
      if (isConfirmedDeletedGap(gapStart, gapEnd, atomicPages, nowMs)) continue;
      if (unresolvedGaps.length + (gapEnd - gapStart + 1) > BOUNDS.unresolved_runs) {
        if (gapStart - 1 > floor) {
          reconciliationCeiling = gapStart - 1;
        } else {
          verified = false;
          reconciliationCeiling = floor;
          unresolvedGaps.length = 0;
        }
        break;
      }
      for (let num = gapStart; num <= gapEnd; num++) unresolvedGaps.push(num);
    }
  }

  const listing = [];
  /** @type {Set<number>} */
  const unresolved = new Set(verified ? unresolvedGaps : []);
  /** @type {Set<number>} */
  const resolved = new Set();
  /** @type {Map<string, string | null | undefined>} */
  const attemptedDefinitions = new Map();
  // When the verified window is already full for this generation, clean runs strictly below its
  // oldest tracked run cannot enter the window or emit a log line, so skip definition reads for them.
  let cleanWindowCutoff = 0;
  if (state.generation.hash === generation && Array.isArray(state.unexplained_window?.runs)) {
    const tracked = state.unexplained_window.runs.filter(n => Number.isSafeInteger(n) && n > state.reset_after_run).sort((a, b) => a - b);
    if (tracked.length >= BOUNDS.unexplained_window) cleanWindowCutoff = tracked[tracked.length - BOUNDS.unexplained_window];
  }
  const hasVerifiableHeadSha = (/** @type {any} */ run) => run.event !== "pull_request_target" && run.head_branch === defaultBranch && typeof run.head_sha === "string" && Boolean(run.head_sha);
  // A pull_request_target head SHA belongs to the PR, not the base commit that supplied the workflow.
  const definitionOf = async (/** @type {any} */ run) => {
    if (!hasVerifiableHeadSha(run)) return null;
    if (definitionCache.has(run.head_sha)) return definitionCache.get(run.head_sha);
    if (attemptedDefinitions.has(run.head_sha)) return attemptedDefinitions.get(run.head_sha);
    if (definitionBudget.remaining <= 0) return undefined;
    definitionBudget.remaining -= 1;
    /** @type {string | null | undefined} */
    let found;
    try {
      found = await readRunGeneration({ githubClient, owner, repo, workflowPath, ref: run.head_sha });
    } catch (error) {
      core.warning(`Could not read the workflow definition for earlier run ${run.run_number}: ${getErrorMessage(error)}`);
    }
    attemptedDefinitions.set(run.head_sha, found);
    // Cache only positive reads across retries so transient API failures remain retryable within budget.
    if (found) definitionCache.set(run.head_sha, found);
    return found;
  };

  for (const num of [...eligibleByNumber.keys()].sort((a, b) => a - b)) {
    const isTrackedUnresolved = prevUnresolved.has(num);
    // Defer runs above reconciliationCeiling so no charge lands outside persisted verified coverage.
    if (!isTrackedUnresolved && (!verified || num <= floor || num > reconciliationCeiling)) continue;
    const run = eligibleByNumber.get(num);
    const id = String(run.id);
    if (id === runId || written.has(id) || writtenNumbers.has(num)) {
      if (isTrackedUnresolved) resolved.add(num);
      continue;
    }
    try {
      let { status, conclusion } = run;
      // The listing describes the latest attempt. Only the first attempt can owe a save.
      if ((run.run_attempt || 1) > 1) {
        const { data: firstAttempt } = await githubClient.rest.actions.getWorkflowRunAttempt({ owner, repo, run_id: run.id, attempt_number: 1 });
        conclusion = firstAttempt.conclusion;
        status = firstAttempt.status ?? (conclusion ? "completed" : null);
      }
      if (status !== "completed") {
        unresolved.add(num);
        continue;
      }
      /** @type {import("./routing_history.cjs").ListedRun} */
      const listed = { id, number: num, conclusion: conclusion || "unknown" };
      const savedConclusion = isSavedConclusion(listed.conclusion);
      let include = true;
      if (!savedConclusion) {
        const jobs = await githubClient.paginate(githubClient.rest.actions.listJobsForWorkflowRunAttempt, { owner, repo, run_id: run.id, attempt_number: 1, per_page: 100 });
        listed.agent_ran = jobs.some((/** @type {any} */ job) => job?.name === "agent" && job.conclusion !== "skipped" && Boolean(job.started_at));
        const writer = jobs.find((/** @type {any} */ job) => job?.name === WRITER_JOB);
        // Nothing is owed by a run compiled while adaptive routing was off or for a dry run
        // (both omit the history job), or by a run whose history job succeeded. A zero-job
        // startup failure is recorded as no_agent.
        if (jobs.length > 0 && (!writer || writer.conclusion === "success")) include = false;
      }
      if (include) {
        if (!savedConclusion || num >= cleanWindowCutoff) {
          const runGeneration = await definitionOf(run);
          // Clean runs owe no save. A best-effort definition lookup must not create a
          // coverage obligation that can outlive the Actions listing.
          if (runGeneration === undefined && !savedConclusion) {
            unresolved.add(num);
            continue;
          }
          if (runGeneration) listed.generation = runGeneration;
        }
        listing.push(listed);
      }
      if (isTrackedUnresolved) resolved.add(num);
    } catch (error) {
      // Keep this run unresolved so a per-run API failure does not discard other resolved runs or verified coverage.
      core.warning(`Could not inspect earlier run ${num} (${id}): ${getErrorMessage(error)}`);
      unresolved.add(num);
    }
  }

  for (const num of prevUnresolved) {
    if (eligibleByNumber.has(num) || resolved.has(num)) continue;
    if (writtenNumbers.has(num) || ineligibleNumbers.has(num)) {
      resolved.add(num);
    } else if (isConfirmedDeletedGap(num, num, atomicPages, nowMs)) {
      // Expire confirmed old gap-only entries once a single atomic unfiltered page covering both sides shows them absent.
      resolved.add(num);
    } else {
      unresolved.add(num);
    }
  }

  return {
    listing,
    reconciliation: {
      verified,
      ...(verified && reconciliationCeiling < runNumber ? { ceiling: reconciliationCeiling } : {}),
      unresolved: [...unresolved].sort((a, b) => a - b),
      resolved: [...resolved].sort((a, b) => a - b),
    },
  };
}

/** @param {string} serverUrl */
function hostOf(serverUrl) {
  try {
    return new URL(serverUrl).host;
  } catch (error) {
    throw new Error(`${ERR_CONFIG}: GITHUB_SERVER_URL is not a URL: ${getErrorMessage(error)}`, { cause: error });
  }
}

/** @param {string} parent */
function makeWorkspace(parent) {
  try {
    return fs.mkdtempSync(path.join(parent, "gh-aw-routing-history-"));
  } catch (error) {
    throw new Error(`${ERR_SYSTEM}: Could not create a directory for the history branch: ${getErrorMessage(error)}`, { cause: error });
  }
}

/**
 * @param {{github?: any, context?: any, env?: Record<string, string | undefined>, workspaceDir?: string, remoteUrl?: string, pushSignedCommitsFn?: any, execGetExecOutput?: any, sleepFn?: (delay: number) => Promise<void>}} [options]
 *   Tests replace the API client, the remote and the signed push.
 */
async function main(options = {}) {
  const githubClient = options.github || github;
  const ctx = options.context || context;
  const env = options.env || process.env;
  const config = readConfig(env);
  const { owner, repo } = ctx.repo;
  const runId = String(ctx.runId);
  if (env.GH_AW_ROUTING_ENABLED === "false") {
    core.info(`Not recording run ${runId} in the routing history: model routing was bypassed for this run`);
    return;
  }
  const attempt = Number(env.GITHUB_RUN_ATTEMPT || "1");
  const workflowRef = env.GITHUB_WORKFLOW_REF || "";
  const defaultBranch = ctx.payload?.repository?.default_branch || (await githubClient.rest.repos.get({ owner, repo })).data.default_branch;
  const eventName = env.GITHUB_EVENT_NAME || ctx.eventName || "";
  const skipped = ineligibility({ attempt, workflowRef, defaultBranch, eventName });
  if (skipped) {
    core.info(`Not recording run ${runId} in the routing history: ${skipped}`);
    return;
  }

  const evidence = sessionEvidence(readSession(config.sessionFile), config.subAgentModels);
  const token = env.GH_TOKEN || "";
  const serverHost = hostOf(env.GITHUB_SERVER_URL || "https://github.com");
  const workspaceDir = options.workspaceDir || makeWorkspace(env.RUNNER_TEMP || os.tmpdir());
  const baseRef = await checkoutHistoryBranch({ githubClient, owner, repo, branch: config.branch, workspaceDir, token, serverHost, remoteUrl: options.remoteUrl });
  const initial = readHistory(workspaceDir, config.workflow);
  const workflowSpec = workflowRef.slice(0, workflowRef.lastIndexOf("@"));
  const workflowFile = path.posix.basename(workflowSpec);
  const repoPrefix = `${owner}/${repo}/`;
  const workflowPath = workflowSpec.startsWith(repoPrefix) ? workflowSpec.slice(repoPrefix.length) : "";
  const run = { id: runId, number: Number(ctx.runNumber), attempt };
  const listBudget = { remaining: MAX_LIST_CALLS };
  /** @type {Map<string, string>} */
  const definitionCache = new Map();
  const definitionBudget = { remaining: MAX_DEFINITION_LOOKUPS };
  /** @type {any[]} */
  let recorded = [];
  /** @type {string[]} */
  let committedAnomalies = [];
  /** @param {{state: HistoryState, runs: any[]}} history */
  const record = async history => {
    if (history.runs.some(entry => entry.run === runId)) {
      recorded = [];
      committedAnomalies = [];
      return false;
    }
    /** @type {any[]} */
    let listing = [];
    /** @type {import("./routing_history.cjs").ReconciliationCoverage} */
    let reconciliation = { verified: false };
    try {
      ({ listing, reconciliation } = await listRuns({
        githubClient,
        owner,
        repo,
        workflowFile,
        workflowPath,
        defaultBranch,
        runId,
        runNumber: run.number,
        state: history.state,
        runs: history.runs,
        generation: config.generation,
        listBudget,
        definitionCache,
        definitionBudget,
      }));
    } catch (error) {
      // Runs this save cannot charge stay unreconciled for the next save.
      core.warning(`Could not list earlier runs to charge unsaved ones: ${getErrorMessage(error)}`);
    }
    /** @type {Array<[string, string]>} */
    const outcomeEvents = [];
    const runEvidence = {
      workflow: config.workflow,
      run,
      at: timestamp(),
      generation: config.generation,
      mode: config.mode,
      scope: config.scope,
      observation: evidence.observation,
      pair: evidence.pair,
      cost: evidence.cost,
      receipt: evidence.receipt ?? null,
      prepare: config.prepare,
      quality: evidence.quality ?? null,
      environment: evidence.environment ?? null,
      pre_selection_failure: Boolean(evidence.preSelectionFailure),
      listing,
      reconciliation,
    };
    const result = applyRun(history.state, history.runs, runEvidence, { events: outcomeEvents });
    const ownLine = result.lines.find(entry => entry.run === runId);
    const receipt = evidence.receipt ?? null;
    if (ownLine && ownLine.note !== "before_reset" && ownLine.note !== "older_definition") {
      const isBound = receiptBound(receipt, runEvidence) || (config.mode === "observe" && isRecord(receipt) && receipt.role === "ordinary" && receiptBound({ ...receipt, role: "observe" }, runEvidence));
      const scopeRecord = result.state.scopes[config.scope];
      const isPreSelectionNoAgent = ownLine.note === "no_agent" && runEvidence.pre_selection_failure && !receipt && !runEvidence.pair;
      if (scopeRecord && config.mode === "live" && scopeRecord.last_role !== null && !isPreSelectionNoAgent) scopeRecord.last_live_role = scopeRecord.last_role;
      if (isBound && isRecord(receipt) && typeof receipt.reason === "string" && receipt.reason) {
        ownLine.reason = receipt.reason;
        const cap = receipt.concurrency?.capacity;
        if (typeof cap === "number" && Number.isInteger(cap) && cap >= 0) ownLine.capacity = cap;
        if (scopeRecord) scopeRecord.last_reason = receipt.reason;
      } else if (scopeRecord) {
        delete scopeRecord.last_reason;
      }
      if (ownLine.outcome === "success" && evidence.quality) ownLine.quality = evidence.quality;
      if (ownLine.outcome === "failure") {
        if (evidence.environment) ownLine.environment = evidence.environment;
        if (evidence.errors) ownLine.errors = evidence.errors;
      }
    }
    const anomalies = [];
    if (reconciliation.verified === false) anomalies.push("reconciliation_unverified");
    const unsavedCount = result.lines.filter(entry => entry.note === "unsaved" && entry.unexplained === true).length;
    if (unsavedCount > 0) anomalies.push(`charged ${unsavedCount} unsaved run(s)`);
    if (history.state.unexplained < 2 && result.state.unexplained >= 2) anomalies.push(`unexplained reached ${result.state.unexplained} (exploration paused)`);
    else if (history.state.unexplained >= 2 && result.state.unexplained < 2 && history.state.generation?.hash === result.state.generation?.hash) {
      anomalies.push(`unexplained dropped to ${result.state.unexplained} (unexplained-run pause cleared; exploration still requires verified save coverage)`);
    }
    const prevIncumbent = history.state.scopes[config.scope]?.incumbent ?? null;
    const nextIncumbent = result.state.scopes[config.scope]?.incumbent ?? null;
    if (prevIncumbent && nextIncumbent && prevIncumbent !== nextIncumbent) anomalies.push(`incumbent switched ${prevIncumbent} -> ${nextIncumbent}`);
    for (const [evPair, evKind] of outcomeEvents) anomalies.push(`${evPair} ${evKind}`);
    recorded = result.lines;
    if (result.lines.length > 0) {
      committedAnomalies = anomalies;
      commitHistory(workspaceDir, result.state, trimRuns([...history.runs, ...result.lines]), runId);
      return true;
    }
    committedAnomalies = [];
    return false;
  };
  if (!(await record(initial))) {
    core.info(`Run ${runId} is already in the routing history`);
    return;
  }
  const pushed = await pushRepoMemoryChangesWithRetry({
    githubClient,
    targetOwner: owner,
    targetRepoName: repo,
    targetRepo: `${owner}/${repo}`,
    branchName: config.branch,
    baseRef,
    workspaceDir,
    ghToken: token,
    serverHost,
    reapply: () => record(readHistory(workspaceDir, config.workflow)),
    ...(options.remoteUrl ? { originUrlForPush: options.remoteUrl, repoUrlForRetry: options.remoteUrl } : {}),
    ...(options.pushSignedCommitsFn ? { pushSignedCommitsFn: options.pushSignedCommitsFn } : {}),
    ...(options.execGetExecOutput ? { execGetExecOutput: options.execGetExecOutput } : {}),
    ...(options.sleepFn ? { sleepFn: options.sleepFn } : {}),
  });
  if (pushed === false) return;
  if (pushed === undefined) {
    core.info(`Run ${runId} was already in the routing history when this save re-read it`);
    return;
  }
  const own = recorded.find(line => line.run === runId);
  const counted = own?.counted ? "counted" : `not counted${own?.note ? ` (${own.note})` : ""}`;
  const anomalySuffix = committedAnomalies.length > 0 ? `; transitions/anomalies: ${committedAnomalies.join(", ")}` : "";
  core.info(`Recorded run ${runId} in ${config.branch}: ${own?.pair ?? "no pair"}, ${own?.outcome ?? "no outcome"}, ${counted}${anomalySuffix}`);
  await core.summary.addRaw(formatRunSummary({ runId, branch: config.branch, mode: config.mode, own, evidence, config, anomalies: committedAnomalies })).write();
}

/**
 * @param {ReturnType<typeof selectionReceipt> | undefined} receipt
 * @param {string} workflow
 * @returns {import("./report_ast.cjs").ReportBlock | null}
 */
function holdNotice(receipt, workflow) {
  if (receipt?.reason !== "all_suspended" || (receipt.role !== "serve" && receipt.role !== "observe")) return null;
  const live = receipt.role === "serve";
  const pair = live ? receipt.selected : receipt.would;
  if (typeof pair !== "string" || !pair.trim()) return null;
  const opening = live ? "Adaptive routing is holding this workflow on " : "With live learning, adaptive routing would be holding this workflow on ";
  const cause = "because the models it would try have all failed since the workflow last succeeded. This usually means the workflow itself is broken rather than the models.";
  const next = live ? "The hold ends after the next successful run or when the workflow is edited." : "Observe mode doesn't change which model runs.";
  return {
    type: "paragraph",
    children: [
      { type: "text", value: opening, agentTainted: false },
      { type: "code", value: pair },
      { type: "text", value: `${live ? ", its best-known model," : ","} ${cause} ${next} See `, agentTainted: false },
      { type: "code", value: `gh aw routing status ${workflow}` },
      { type: "text", value: ".", agentTainted: false },
    ],
    agentTainted: false,
  };
}

/**
 * Render the Markdown run summary for `push_routing_history`.
 * @param {{ runId: string, branch: string, mode: string, own: any, evidence: ReturnType<typeof sessionEvidence>, config: ReturnType<typeof readConfig>, anomalies: string[] }} info
 */
function formatRunSummary({ runId, branch, mode, own, evidence, config, anomalies }) {
  const counted = own?.counted ? "counted" : `not counted${own?.note ? ` (${own.note})` : ""}`;
  const lines = [`### Routing history`, ``, `Recorded run ${runId} in \`${branch}\` (${mode}): ${own?.pair ? `\`${own.pair}\`` : "no pair"}, ${own?.outcome ?? "no outcome"}, ${counted}.`];
  if (own?.quality) {
    const qualityNote = own.counted && own.outcome === "success" && own.quality === "NO" ? " (counted as a failure)" : "";
    lines.push("", `Routing judge: quality ${own.quality}${qualityNote}.`);
  }
  if (own?.environment) lines.push("", `Routing judge: environment ${own.environment}${own.errors?.length ? ` (${own.errors.join(", ")})` : ""}.`);
  const receipt = evidence.receipt;
  const actualCredits = typeof evidence.cost?.credits === "number" ? `${evidence.cost.credits} actually spent` : null;
  if (isRecord(receipt)) {
    const details = [];
    if (typeof receipt.ordinary === "string") details.push(`ordinary: \`${receipt.ordinary}\``);
    if (typeof receipt.selected === "string") details.push(`selected: \`${receipt.selected}\``);
    const observedPair = evidence.actualPair || (evidence.servedMain && own?.pair ? own.pair : null);
    details.push(`actual: ${observedPair ? `\`${observedPair}\`` : "unknown"}`);
    if (typeof receipt.would === "string" && receipt.would) details.push(`would: \`${receipt.would}\``);
    if (typeof receipt.role === "string") details.push(`role: \`${receipt.role}\``);
    if (typeof receipt.reason === "string") details.push(`reason: \`${receipt.reason}\``);
    if (config.exploreReason) details.push(`explore: \`${config.exploreReason}\``);
    if (details.length > 0) lines.push(``, details.join(", ") + ".");
    const notice = holdNotice(receipt, config.workflow);
    if (notice) {
      const { body } = renderReport({ type: "report", title: "Routing history", children: [notice], agentTainted: false });
      lines.push(``, `> **Warning:** ${body.trimEnd()}`);
    } else if (receipt.reason === "selection_rejected") {
      lines.push(``, `Routing learning selection was rejected by a per-model guard (\`selection_rejected\`); AWF served ordinary routing.`);
    } else if (receipt.reason === "router_fallback") {
      lines.push(``, `The router could not select a model (\`router_fallback\`); AWF served an eligible fallback pair${evidence.fallbackReason ? ` (${evidence.fallbackReason})` : ""}.`);
    }
    const costParts = isRecord(receipt.costs)
      ? Object.entries(receipt.costs)
          .filter(([, entry]) => isRecord(entry) && typeof entry.credits === "number" && (entry.basis === "measured" || entry.basis === "estimated"))
          .map(([pair, entry]) => `\`${pair}\`: ${entry.basis} ${entry.credits} credits at selection`)
      : [];
    if (costParts.length > 0) {
      lines.push(``, `Selection costs: ${costParts.join("; ")}${actualCredits ? `; ${actualCredits}` : ""}.`);
    } else if (actualCredits) {
      lines.push(``, `Actual bill: ${actualCredits}.`);
    }
  } else {
    if (config.exploreReason) lines.push(``, `Prepare exploration: \`${config.exploreReason}\`.`);
    if (evidence.actualPair) lines.push(``, `Actual observed pair: \`${evidence.actualPair}\`.`);
    if (evidence.selectionSource === "fallback") {
      lines.push(``, `Served by router fallback${evidence.fallbackReason ? ` (\`${evidence.fallbackReason}\`)` : ""}${evidence.fallbackTier ? ` in tier \`${evidence.fallbackTier}\`` : ""}.`);
    }
    if (actualCredits) lines.push(``, `Actual bill: ${actualCredits}.`);
  }
  if (anomalies.length > 0) {
    lines.push(``, `Transitions and anomalies: ${anomalies.join("; ")}.`);
  }
  return lines.join("\n") + "\n";
}

module.exports = { BRANCH_PREFIX, RUNS_FILE, checkoutHistoryBranch, formatRunSummary, holdNotice, ineligibility, listRuns, main, pairName, readConfig, readHistory, routingJudgeAnswers, runCost, selectionReceipt, sessionEvidence };
