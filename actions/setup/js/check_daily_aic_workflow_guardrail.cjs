// @ts-check
/// <reference types="@actions/github-script" />

const { iterateJsonl } = require("./jsonl_helpers.cjs");
const fs = require("fs");
const os = require("os");
const path = require("path");
const { DefaultArtifactClient } = require("./artifact_client.cjs");

const { calculateDailyAICStats, findJSONLFiles, formatAICCredits, sumAICFromUsageJSONLFiles } = require("./daily_aic_workflow_helpers.cjs");
const { AIC_USAGE_CACHE_FILE_PATH, CACHE_RETENTION_MS, pruneStaleJSONLCacheLines } = require("./daily_aic_cache_helpers.cjs");
const { parsePositiveCompactNumber } = require("./numeric_limits.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { createRateLimitAwareGithub } = require("./github_rate_limit_logger.cjs");
const { scanDailyAIC } = require("./daily_aic_scan.cjs");
const { DAILY_AIC_QUOTA_BLOCKED_ENV, API_READ_OPERATIONS, createAPIBudget, retryNotBefore, safeResponseHeaders, isQuotaError, getAPIReadFailure, getErrorStatus } = require("./daily_aic_api_budget.cjs");
const { GITHUB_API_QUOTA_EXHAUSTED, getGitHubAPIQuotaExhaustion, formatGitHubAPIQuotaDetails, writeGitHubAPIQuotaSummary } = require("./github_api_quota.cjs");
const { getGitHubAPIDiagnostic } = require("./github_api_diagnostics.cjs");
const { loadBillableJobs, allBillableJobsNotStarted, allBillableJobsSkipped, invocationUsageArtifactName, sumCoveredComponents } = require("./daily_aic_component_coverage.cjs");
const { readLedgerEntries, readLedgerCoverageStart, WINDOW_MS } = require("./daily_aic_repo_memory_ledger.cjs");

const PRIMARY_GUARDRAIL_ARTIFACT_NAMES = ["usage"];
const MAX_WORKFLOW_RUN_PAGES = 10;
const RATE_LIMIT_RESERVE = 100;
const REQUEST_OVERHEAD_BUDGET = 2 * MAX_WORKFLOW_RUN_PAGES + 4;
const ESTIMATED_API_OPERATIONS_PER_RUN = 2;
const INTEGER_FORMATTER = new Intl.NumberFormat("en-US");
const MAX_LEGACY_AGENT_LOG_BYTES = 10 * 1024 * 1024;
const ENGINE_HARNESS_MARKER = /\[[^\]\r\n]+-harness\]/i;
const AWF_STARTUP_FAILURE_MARKER = /Fatal error:|Process exiting with code:|Refusing to use symlink as bind mountpoint|mcp gateway[^\r\n]{0,80}(?:startup failed|failed to start|startup error)/i;
const REPO_MEMORY_BACKEND = "repo-memory";

/**
 * @returns {Promise<any>}
 */
async function getArtifactClient(onResponse, request) {
  return new DefaultArtifactClient({ onResponse, request });
}

/**
 * @param {string} message
 * @param {Record<string, unknown>} [details]
 * @returns {string}
 */
function formatDailyGuardrailLogMessage(message, details) {
  if (!details || Object.keys(details).length === 0) {
    return `[daily-workflow-aic] ${message}`;
  }
  let serializedDetails = "";
  try {
    serializedDetails = JSON.stringify(details);
  } catch {
    serializedDetails = JSON.stringify({ error: "failed to serialize log details" });
  }
  return `[daily-workflow-aic] ${message}: ${serializedDetails}`;
}

/**
 * Emit a consistently prefixed daily workflow AI Credits diagnostic log line.
 *
 * @param {string} message
 * @param {Record<string, unknown>} [details]
 * @returns {void}
 */
function logDailyGuardrail(message, details) {
  core.info(formatDailyGuardrailLogMessage(message, details));
}

/**
 * Event types that indicate a user-initiated slash command trigger.
 * When aw_context.event_type is one of these, the workflow was triggered by a user
 * typing a slash command in a comment, and the daily guardrail should not be skipped.
 */
const SLASH_COMMAND_EVENT_TYPES = ["issue_comment", "pull_request_review_comment", "discussion_comment"];
const SLASH_COMMAND_TRIGGERING_EVENTS = ["issues", "issue_comment", "pull_request", "pull_request_review_comment", "discussion", "discussion_comment"];
const LABEL_COMMAND_TRIGGERING_EVENTS = ["issues", "pull_request", "discussion"];

/**
 * @param {string | undefined} value
 * @returns {boolean}
 */
function envFlagEnabled(value) {
  if (typeof value !== "string") {
    return false;
  }
  const normalized = value.trim().toLowerCase();
  return normalized === "true" || normalized === "1" || normalized === "yes";
}

function dailyAICBackend() {
  return (process.env.GH_AW_MAX_DAILY_AI_CREDITS_BACKEND || "").trim().toLowerCase();
}

/**
 * @returns {boolean}
 */
function shouldSkipDailyAICGuardrail() {
  const eventName = process.env.GITHUB_EVENT_NAME || "";
  const isWorkflowCall = eventName === "workflow_call";
  const isRepositoryDispatch = eventName === "repository_dispatch";
  const hasSlashCommand = envFlagEnabled(process.env.GH_AW_HAS_SLASH_COMMAND);
  const hasLabelCommand = envFlagEnabled(process.env.GH_AW_HAS_LABEL_COMMAND);
  const rawContext = (process.env.GH_AW_WORKFLOW_DISPATCH_AW_CONTEXT || "").trim();
  const hasDispatchContext = rawContext !== "";
  if (isWorkflowCall || isRepositoryDispatch) {
    return true;
  }
  if (eventName === "workflow_dispatch") {
    // Manual user-triggered runs intentionally bypass the daily guardrail.
    if (!hasDispatchContext) {
      return true;
    }
    // Dispatch-routed slash/label commands intentionally bypass the daily guardrail.
    try {
      const awContext = JSON.parse(rawContext);
      const isLabelCommand = typeof awContext.trigger_label === "string" && awContext.trigger_label.trim() !== "";
      const isSlashCommand = SLASH_COMMAND_EVENT_TYPES.includes(awContext.event_type);
      if (isLabelCommand || isSlashCommand) {
        return true;
      }
    } catch {
      // Malformed aw_context is ignored: skip the guardrail as a safe fallback for manual dispatch.
    }
    // Existing behavior: dispatch-routed runs with aw_context bypass the guardrail.
    return true;
  }
  if (hasSlashCommand && SLASH_COMMAND_TRIGGERING_EVENTS.includes(eventName)) {
    return true;
  }
  if (hasLabelCommand && LABEL_COMMAND_TRIGGERING_EVENTS.includes(eventName)) {
    return true;
  }
  return false;
}

/**
 * Loads the per-workflow usage cache from the JSONL file restored by the activation job's
 * cache-restore step.  Each line is a JSON object `{ run_id: number, aic: number, timestamp?: string }`.
 *
 * Entries with a `timestamp` older than {@link CACHE_RETENTION_MS} (48 h) are skipped so that
 * stale data cannot inflate the daily-AIC total.  Entries without a `timestamp` (written by an
 * older version of the write script) are kept for backward compatibility.
 *
 * Returns a `Map<runId, aic>` so that callers can check whether a prior run's AIC is already
 * known without downloading the run's artifact from the GitHub API.
 *
 * @param {string} [filePath]
 * @returns {Map<number, number>}
 */
function loadAICUsageCache(filePath) {
  const cachePath = filePath || AIC_USAGE_CACHE_FILE_PATH;
  /** @type {Map<number, number>} */
  const cache = new Map();
  try {
    if (!fs.existsSync(cachePath)) {
      logDailyGuardrail("No usage cache file found; all runs will be resolved via API", { path: cachePath });
      return cache;
    }
    const content = fs.readFileSync(cachePath, "utf8");
    const cutoff = Date.now() - CACHE_RETENTION_MS;
    const { keptLines, prunedCount: skippedStale } = pruneStaleJSONLCacheLines(content, cutoff);
    let loaded = 0;
    for (const entry of iterateJsonl(keptLines)) {
      try {
        const runId = Number(entry?.run_id);
        const rawAic = entry?.aic;
        const aic = typeof rawAic === "number" ? rawAic : NaN;
        if (Number.isFinite(runId) && runId > 0 && Number.isFinite(aic) && aic >= 0) {
          cache.set(runId, aic);
          loaded++;
        }
      } catch {
        // Ignore malformed lines.
      }
    }
    logDailyGuardrail("Loaded usage cache", { path: cachePath, entriesLoaded: loaded, skippedStale });
  } catch (err) {
    logDailyGuardrail("Failed to load usage cache; proceeding without it", {
      path: cachePath,
      error: typeof err === "object" && err !== null && "message" in err ? String(err.message) : String(err),
    });
  }
  return cache;
}

/**
 * Appends confirmed-zero-AIC run entries to the usage cache file so that
 * subsequent activations can skip re-querying them via the GitHub API.
 * Each entry is written as a JSONL line: `{ run_id, aic: 0, timestamp }`.
 *
 * @param {number[]} runIds  IDs of runs confirmed to have no AIC usage artifact.
 * @param {string} [filePath]  Destination cache file (defaults to {@link AIC_USAGE_CACHE_FILE_PATH}).
 * @returns {void}
 */
function appendZeroAICEntriesToCache(runIds, filePath) {
  if (!Array.isArray(runIds) || runIds.length === 0) {
    return;
  }
  const cachePath = filePath || AIC_USAGE_CACHE_FILE_PATH;
  try {
    const dir = path.dirname(cachePath);
    if (!fs.existsSync(dir)) {
      fs.mkdirSync(dir, { recursive: true });
    }
    const timestamp = new Date().toISOString();
    const validIds = runIds.filter(id => typeof id === "number" && Number.isFinite(id) && id > 0);
    const lines = validIds.map(id => JSON.stringify({ run_id: id, aic: 0, timestamp })).join("\n");
    if (!lines) {
      return;
    }
    fs.appendFileSync(cachePath, lines + "\n", "utf8");
    logDailyGuardrail("Appended zero-AIC run entries to usage cache", {
      path: cachePath,
      count: validIds.length,
      runIds: validIds,
    });
  } catch (err) {
    logDailyGuardrail("Failed to append zero-AIC entries to usage cache", {
      path: cachePath,
      error: typeof err === "object" && err !== null && "message" in err ? String(err.message) : String(err),
    });
  }
}

/**
 * @param {string} artifactName
 * @returns {boolean}
 */
function matchesGuardrailArtifactName(artifactName) {
  if (!artifactName) {
    return false;
  }
  return PRIMARY_GUARDRAIL_ARTIFACT_NAMES.some(name => artifactName === name || artifactName.endsWith(`-${name}`));
}

function inspectLegacyAgentLog(logText) {
  return {
    artifactInspected: true,
    preHarnessFailure: AWF_STARTUP_FAILURE_MARKER.test(logText) && !ENGINE_HARNESS_MARKER.test(logText),
    sampleReplay: /"driver"\s*:\s*"apply_samples"/.test(logText),
  };
}

async function inspectLegacyAgentArtifact(artifactClient, artifacts, downloadRoot, token, owner, repo, run, components, usageArtifactName) {
  const job = components.get("agent");
  const noEvidence = { artifactInspected: false, preHarnessFailure: false, sampleReplay: false };
  if (!job) return noEvidence;
  for (const file of ["agent/token_usage.jsonl", "agent_usage.jsonl", "agent_usage.json"]) {
    const accountingPath = path.join(downloadRoot, file);
    if (!fs.existsSync(accountingPath)) continue;
    try {
      if (fs.readFileSync(accountingPath, "utf8").trim()) return noEvidence;
    } catch {
      return noEvidence;
    }
  }

  const artifact = artifacts.find(item => item?.name === usageArtifactName.slice(0, -"usage".length) + "agent");
  const createdAt = artifact?.createdAt?.getTime();
  const startedAt = Date.parse(job.started_at);
  const completedAt = Date.parse(job.completed_at);
  if (!artifact?.id || artifact.expired || !Number.isFinite(createdAt)) return noEvidence;
  if (!Number.isFinite(startedAt)) return noEvidence;
  if (!Number.isFinite(completedAt)) return noEvidence;
  if (createdAt < startedAt || createdAt >= completedAt + 1000) {
    return noEvidence;
  }

  const agentRoot = path.join(downloadRoot, "legacy-agent-artifact");
  const download = await artifactClient.downloadArtifact(artifact.id, {
    path: agentRoot,
    findBy: {
      token,
      workflowRunId: run.id,
      repositoryOwner: owner,
      repositoryName: repo,
    },
  });
  const logPath = path.join(download.downloadPath || agentRoot, "agent-stdio.log");
  let stat;
  try {
    stat = fs.statSync(logPath);
  } catch {
    return noEvidence;
  }
  if (!stat.isFile() || stat.size > MAX_LEGACY_AGENT_LOG_BYTES) return noEvidence;

  try {
    return inspectLegacyAgentLog(fs.readFileSync(logPath, "utf8"));
  } catch {
    return noEvidence;
  }
}

/**
 * @param {{ listArtifacts: Function, downloadArtifact: Function }} artifactClient
 * @param {number} runId
 * @param {string} token
 * @param {string} owner
 * @param {string} repo
 * @returns {Promise<number>}
 */
async function getRunAIC(artifactClient, runId, token, owner, repo, run, inspection) {
  if (run?.status === "completed" && run.conclusion === "skipped" && run.run_attempt === 1) {
    inspection.accountingReason = "confirmed_zero";
    return 0;
  }
  const invocations = run ? await loadBillableJobs(inspection, owner, repo, run) : null;
  const executed = invocations?.filter(({ components }) => !allBillableJobsNotStarted(components));
  if (invocations && executed?.length === 0) {
    inspection.accountingReason = "confirmed_zero";
    for (const { components, label } of invocations) {
      for (const [component, job] of components) {
        core.info(
          `[daily-workflow-aic] Computed component AIC: ${JSON.stringify({
            runId,
            component,
            invocation: label,
            jobId: job.id,
            runAttempt: job.run_attempt,
            conclusion: job.conclusion,
            aic: 0,
            reason: job.conclusion === "skipped" ? "job_skipped" : "runner_not_assigned",
          })}`
        );
      }
    }
    logDailyGuardrail("Computed run AIC", {
      runId,
      aic: 0,
      reason: invocations.length === 0 ? "no_billable_jobs" : invocations.every(({ components }) => allBillableJobsSkipped(components)) ? "all_billable_jobs_skipped" : "all_billable_jobs_not_started",
    });
    return 0;
  }
  let artifacts;
  try {
    ({ artifacts } = await artifactClient.listArtifacts({
      latest: false,
      findBy: {
        token,
        workflowRunId: runId,
        repositoryOwner: owner,
        repositoryName: repo,
      },
    }));
  } catch (error) {
    logDailyGuardrail("Artifact discovery failed", { runId, operation: "listArtifacts", error: getErrorMessage(error), hint: "Check Actions read permissions, artifact retention, and GitHub API availability." });
    throw error;
  }
  // Artifact IDs do not follow upload order across reruns. Use creation time
  // for the usage archive and its producers, then verify their job timestamps.
  artifacts = artifacts.toSorted((a, b) => (b?.createdAt?.getTime() || 0) - (a?.createdAt?.getTime() || 0));
  const artifactSummaries = artifacts.map(item => ({ id: item?.id ?? null, name: item?.name || "", expired: !!item?.expired }));
  logDailyGuardrail("Listed workflow artifacts", {
    runId,
    artifactCount: artifacts.length,
    artifacts: artifactSummaries,
  });

  if (!invocations) {
    const artifact = artifacts.find(item => item?.name && matchesGuardrailArtifactName(item.name));
    return readUsageArtifactAIC(artifactClient, artifact, artifacts, runId, token, owner, repo, null, null, artifactSummaries);
  }

  let total = 0;
  const usedArtifacts = new Set();
  // An old hash-based artifact has no invocation identity. Only use that
  // format with a single recognized invocation, never to fill a missing call.
  const legacyArtifact = invocations.length === 1 ? artifacts.find(item => item?.name && !/^call-[1-9]\d*-usage$/.test(item.name) && matchesGuardrailArtifactName(item.name)) : null;
  for (const invocation of executed || []) {
    try {
      const name = invocationUsageArtifactName(invocation);
      const artifact = (name && artifacts.find(item => item?.name === name)) || (invocation.prefix ? legacyArtifact : artifacts.find(item => item?.name === "usage") || legacyArtifact);
      if (artifact?.id && usedArtifacts.has(artifact.id)) throw new Error(`Usage artifact ${artifact.id} is already assigned to another call`);
      total += await readUsageArtifactAIC(artifactClient, artifact, artifacts, runId, token, owner, repo, run, invocation, artifactSummaries);
      if (artifact?.id) usedArtifacts.add(artifact.id);
    } catch (error) {
      if (getErrorStatus(error) || isQuotaError(error) || getAPIReadFailure(error) || safeResponseHeaders(error?.response?.headers)["retry-after"] != null) {
        logDailyGuardrail("Invocation accounting unresolved", { runId, invocation: invocation.label, error: getErrorMessage(error) });
        throw error;
      }
      throw new Error(`Daily AIC unresolved for ${invocation.label}: ${getErrorMessage(error)}`, { cause: error });
    }
  }
  if (!Number.isFinite(total)) throw new Error("Daily AIC invocation total is not finite");
  return total;
}

async function readUsageArtifactAIC(artifactClient, artifact, artifacts, runId, token, owner, repo, run, invocation, artifactSummaries) {
  if (!artifact) {
    if (run) {
      throw new Error(`No usage artifact proves AIC for completed run ${runId}; check artifact upload and retention`);
    }
    logDailyGuardrail("No matching guardrail artifact found", {
      runId,
      availableArtifacts: artifactSummaries,
    });
    logDailyGuardrail("Computed run AIC", { runId, aic: 0, reason: "no_usage_artifact" });
    return 0;
  }
  if (!artifact.id) {
    if (run) throw new Error(`Usage artifact has no identity for completed run ${runId}`);
    logDailyGuardrail("Skipping guardrail artifact without an id", {
      runId,
      artifactName: artifact.name,
    });
    logDailyGuardrail("Computed run AIC", { runId, aic: 0, reason: "usage_artifact_without_id" });
    return 0;
  }
  if (run && (artifact.expired || !artifact.createdAt || !Number.isFinite(artifact.createdAt.getTime()))) {
    throw new Error(`Usage artifact ${artifact.id} does not cover the completed attempt for run ${runId} (expired: ${!!artifact.expired}); check artifact retention and attempt timestamps`);
  }

  logDailyGuardrail("Selected guardrail artifact", {
    runId,
    artifactId: artifact.id,
    artifactName: artifact.name,
  });
  let downloadRoot;
  try {
    downloadRoot = fs.mkdtempSync(path.join(os.tmpdir(), `gh-aw-daily-guardrail-${runId}-`));
  } catch (error) {
    throw new Error(`Failed to create temporary artifact directory for run ${runId}: ${getErrorMessage(error)}`, { cause: error });
  }
  try {
    const download = await artifactClient.downloadArtifact(artifact.id, {
      path: downloadRoot,
      findBy: {
        token,
        workflowRunId: runId,
        repositoryOwner: owner,
        repositoryName: repo,
      },
    });

    const usageJSONLFiles = findJSONLFiles(download.downloadPath || downloadRoot);
    logDailyGuardrail("Downloaded guardrail artifact", {
      runId,
      artifactId: artifact.id,
      artifactName: artifact.name,
      downloadPath: download.downloadPath || downloadRoot,
      usageJSONLFiles,
    });
    const artifactRoot = download.downloadPath || downloadRoot;
    const legacyAgentEvidence = invocation ? await inspectLegacyAgentArtifact(artifactClient, artifacts, artifactRoot, token, owner, repo, run, invocation.components, artifact.name) : null;
    const aic = invocation
      ? sumCoveredComponents(artifactRoot, invocation.components, artifact.createdAt.getTime(), artifacts, artifact.name, run.run_attempt, run.id, legacyAgentEvidence, invocation.priorJobs)
      : sumAICFromUsageJSONLFiles(usageJSONLFiles);
    logDailyGuardrail("Computed run AIC from artifact", {
      runId,
      artifactId: artifact.id,
      aic,
      reason: invocation ? "covered_components" : "usage_files",
    });
    return aic;
  } catch (error) {
    logDailyGuardrail("Artifact accounting failed", { runId, artifactId: artifact.id, artifactName: artifact.name, error: getErrorMessage(error), hint: "Check Actions read permissions, artifact retention, and accounting file coverage." });
    throw error;
  } finally {
    fs.rmSync(downloadRoot, { recursive: true, force: true });
  }
}

/**
 * @param {number | undefined} value
 * @returns {string}
 */
function formatInteger(value) {
  const safeValue = typeof value === "number" && Number.isFinite(value) ? Math.round(value) : 0;
  return INTEGER_FORMATTER.format(safeValue);
}

/**
 * @param {string} raw
 * @returns {string}
 */
function escapeMarkdownCell(raw) {
  return String(raw || "")
    .replace(/\|/g, "\\|")
    .replace(/\n/g, " ");
}

/**
 * @param {number} remaining
 * @returns {number}
 */
function computeMaxInspectableRuns(remaining) {
  if (!Number.isFinite(remaining) || remaining <= 0) {
    return 0;
  }
  // Reserve headroom for the primary and empty-history workflow-run listings
  // plus a conservative estimate of two API operations per inspected run
  // (artifact lookup and artifact download). Adjust ESTIMATED_API_OPERATIONS_PER_RUN
  // if observed usage changes.
  return Math.max(0, Math.floor((remaining - RATE_LIMIT_RESERVE - REQUEST_OVERHEAD_BUDGET) / ESTIMATED_API_OPERATIONS_PER_RUN));
}

/**
 * @param {unknown} error
 * @param {number} status
 * @returns {boolean}
 */
function hasHttpStatus(error, status) {
  if (!error || typeof error !== "object") {
    return false;
  }
  const directStatus = "status" in error ? Number(error.status) : NaN;
  if (directStatus === status) {
    return true;
  }
  const responseStatus = "response" in error && error.response && typeof error.response === "object" && "status" in error.response ? Number(error.response.status) : NaN;
  return responseStatus === status;
}

/**
 * Missing resources and invalid permissions need configuration repair.
 * A quota rejection is distinct: its safe headers may specify a retry deadline.
 *
 * @param {unknown} error
 * @returns {boolean}
 */
function isStructuralGuardrailError(error) {
  if (isQuotaError(error)) return false;
  const response = error && typeof error === "object" && "response" in error ? error.response : null;
  const headers = safeResponseHeaders(response && typeof response === "object" && "headers" in response ? response.headers : null);
  return hasHttpStatus(error, 404) || hasHttpStatus(error, 401) || (hasHttpStatus(error, 403) && headers["x-ratelimit-remaining"] !== "0" && !headers["retry-after"]);
}

/**
 * @typedef {'workflow_id' | 'repo_workflow_id_fallback'} WorkflowRunLookupMode
 */

/**
 * @param {any} githubClient
 * @param {{ owner: string, repo: string, workflowId: number, created: string, page: number, perPage: number, lookupMode: WorkflowRunLookupMode }} params
 * @param {{ request: Function }} [budget]
 * @returns {Promise<{ response: any, lookupMode: WorkflowRunLookupMode, sourceRunCount: number, oldestUnfilteredCreatedAt?: string | null }>}
 */
async function listCompletedWorkflowRunsPage(githubClient, params, budget = createAPIBudget()) {
  const { owner, repo, workflowId, created, page, perPage, lookupMode } = params;
  if (lookupMode === "repo_workflow_id_fallback") {
    const response = await budget.request(
      () =>
        githubClient.rest.actions.listWorkflowRunsForRepo({
          owner,
          repo,
          status: "completed",
          created,
          per_page: perPage,
          page,
        }),
      true,
      API_READ_OPERATIONS.REPOSITORY_HISTORY
    );
    const allRuns = response.data?.workflow_runs;
    if (!Array.isArray(allRuns) || allRuns.some(run => !Number.isSafeInteger(run?.workflow_id) || run.workflow_id <= 0)) {
      throw new Error("Incomplete daily AIC repository workflow history");
    }
    const filteredRuns = allRuns.filter(run => run?.workflow_id === workflowId);
    logDailyGuardrail("Filtered repository workflow runs by workflow ID fallback", {
      workflowId,
      page,
      totalRunsInPage: allRuns.length,
      matchedRunsInPage: filteredRuns.length,
    });
    // Return the oldest unfiltered run's timestamp so the outer pagination loop
    // can stop early when all remaining runs predate the 24h window, even when
    // none of the runs on this page match the workflow ID.
    const lastUnfilteredRun = allRuns[allRuns.length - 1];
    return {
      response: {
        ...response,
        data: {
          ...response.data,
          workflow_runs: filteredRuns,
        },
      },
      lookupMode,
      sourceRunCount: allRuns.length,
      oldestUnfilteredCreatedAt: lastUnfilteredRun?.created_at ?? null,
    };
  }

  try {
    const response = await budget.request(
      () =>
        githubClient.rest.actions.listWorkflowRuns({
          owner,
          repo,
          workflow_id: workflowId,
          status: "completed",
          per_page: perPage,
          page,
        }),
      true,
      API_READ_OPERATIONS.WORKFLOW_HISTORY
    );
    if (!Array.isArray(response.data?.workflow_runs)) throw new Error("Incomplete daily AIC workflow history");
    return {
      response,
      lookupMode,
      sourceRunCount: response?.data?.workflow_runs?.length || 0,
    };
  } catch (error) {
    if (!hasHttpStatus(error, 404) || isQuotaError(error) || safeResponseHeaders(error?.response?.headers)["retry-after"] != null) {
      throw error;
    }
    logDailyGuardrail("Workflow-specific run history query returned 404; falling back to repository run listing by workflow ID", {
      workflowId,
      page,
    });
    return listCompletedWorkflowRunsPage(
      githubClient,
      {
        owner,
        repo,
        workflowId,
        created,
        page,
        perPage,
        lookupMode: "repo_workflow_id_fallback",
      },
      budget
    );
  }
}

/**
 * @param {string} workflowName
 * @param {string} actorLogin
 * @param {number} threshold
 * @param {Array<{id:number, html_url:string, created_at:string, conclusion:string, aic:number, source?:string, accountingReason?:string}>} countedRuns
 * @param {{remaining:number,limit:number,used:number,reset:string} | null} rateLimit
 * @param {{candidateRunsCount:number,inspectedRunsCount:number,truncatedByRateLimit:boolean}} meta
 * @returns {string}
 */
function renderDailyAICSummary(workflowName, actorLogin, threshold, countedRuns, rateLimit, meta) {
  const stats = calculateDailyAICStats(countedRuns);
  const estimatedAIC = countedRuns.reduce((sum, run) => sum + (run.source === "estimated" ? run.aic : 0), 0);
  const confirmedZeroRuns = countedRuns.filter(run => run.accountingReason === "confirmed_zero").length;
  const remainingBudget = Math.max(0, threshold - stats.total);
  const usagePercent = threshold > 0 ? ((stats.total / threshold) * 100).toFixed(2) : "0.00";
  const runRows =
    countedRuns.length > 0
      ? countedRuns
          .slice()
          .sort((a, b) => Date.parse(b.created_at || "") - Date.parse(a.created_at || ""))
          .map(
            run =>
              `| [#${run.id}](${run.html_url || ""}) | ${escapeMarkdownCell(run.created_at || "")} | ${escapeMarkdownCell(run.conclusion || "unknown")} | ${formatAICCredits(run.aic) || "0"} | ${run.accountingReason === "confirmed_zero" ? "Confirmed zero (no AI jobs ran)" : run.source === "estimated" ? "Estimated" : "Recorded"} |`
          )
          .join("\n")
      : "| _none_ | — | — | 0 | — |";

  const noRunData = stats.count === 0;
  const totalAICFormatted = formatAICCredits(stats.total) || "0";
  const avgAICFormatted = noRunData ? "—" : formatAICCredits(stats.average) || "0";
  const stddevAICFormatted = noRunData ? "—" : formatAICCredits(stats.stddev) || "0";
  const minMaxAICFormatted = noRunData ? "— / —" : `${formatAICCredits(stats.min) || "0"} / ${formatAICCredits(stats.max) || "0"}`;

  const noteLines = [];
  if (meta.truncatedByRateLimit && rateLimit) {
    noteLines.push(`- Stopped early to preserve GitHub API rate limit headroom (${rateLimit.remaining} remaining, reserve ${RATE_LIMIT_RESERVE}).`);
  }
  if (meta.candidateRunsCount > meta.inspectedRunsCount) {
    noteLines.push(`- Considered ${meta.candidateRunsCount} prior runs in the 24h window and inspected ${meta.inspectedRunsCount}.`);
  }
  const apiRows = rateLimit ? [`| API remaining | ${formatInteger(rateLimit.remaining)} / ${formatInteger(rateLimit.limit)} |`, `| API used | ${formatInteger(rateLimit.used)} |`, `| API reset | ${rateLimit.reset || "unknown"} |`] : [];
  return [
    `**Workflow:** ${workflowName || "workflow"}`,
    `**Actor:** ${actorLogin || "unknown"}`,
    "",
    "| Statistic | Value |",
    "| --- | ---: |",
    `| 24h total AIC | ${totalAICFormatted} |`,
    `| Recorded AIC | ${formatAICCredits(stats.total - estimatedAIC) || "0"} |`,
    `| Confirmed-zero runs (no AI jobs ran) | ${confirmedZeroRuns} |`,
    `| Estimated AIC (unresolved accounting) | ${formatAICCredits(estimatedAIC) || "0"} |`,
    `| Threshold | ${formatAICCredits(threshold)} |`,
    `| Threshold used | ${usagePercent}% |`,
    `| Remaining headroom | ${formatAICCredits(remainingBudget) || "0"} |`,
    `| Runs counted | ${formatInteger(stats.count)} |`,
    `| Avg AIC / run | ${avgAICFormatted} |`,
    `| Std dev AIC | ${stddevAICFormatted} |`,
    `| Min / Max AIC | ${minMaxAICFormatted} |`,
    ...apiRows,
    "",
    "Previous runs counted in the last 24 hours:",
    "",
    "| Run | Created | Conclusion | AIC | Source |",
    "| --- | --- | --- | ---: | --- |",
    runRows,
    "",
    "Guardrail accounting is not provider billing; reconcile billing with the provider.",
    ...(estimatedAIC > 0
      ? [
          "",
          "Estimated credits are conservative per-run maximums, not measured consumption. Subsequent scans retry unresolved accounting; if it remains unavailable, estimates stop counting when their runs leave the rolling 24-hour window.",
        ]
      : []),
    ...(noteLines.length > 0 ? ["", ...noteLines] : []),
  ].join("\n");
}

/**
 * @param {string} workflowName
 * @param {string} actorLogin
 * @param {number} threshold
 * @param {Array<{id:number, html_url:string, created_at:string, conclusion:string, aic:number, source?:string, accountingReason?:string}>} countedRuns
 * @param {{remaining:number,limit:number,used:number,reset:string} | null} rateLimit
 * @param {{candidateRunsCount:number,inspectedRunsCount:number,truncatedByRateLimit:boolean}} meta
 * @returns {Promise<void>}
 */
async function appendDailyAICSummary(workflowName, actorLogin, threshold, countedRuns, rateLimit, meta) {
  const markdown = renderDailyAICSummary(workflowName, actorLogin, threshold, countedRuns, rateLimit, meta);
  core.summary.addDetails("Daily AI Credits Usage (24h)", "\n\n" + markdown);
  await core.summary.write();
}

/**
 * @param {string | undefined} value
 * @returns {(import("./github_api_quota.cjs").GitHubAPIQuotaExhaustion & {operation?: string}) | null}
 */
function parseRestoreQuotaBlocked(value) {
  if (!value) return null;
  try {
    const parsed = JSON.parse(value);
    if (parsed && typeof parsed === "object") return parsed;
  } catch {
    // Fall through: presence alone still means the restore was quota-blocked.
  }
  return { status: null, resource: "unknown", limit: null, remaining: null, used: null, reset: "", retryNotBefore: "", operation: "unknown" };
}

/**
 * Publish a typed quota-blocked outcome. It never reports verified accounting,
 * under_budget, or a zero total, and it is not an activation failure: the
 * compiled agent job condition skips agent startup on this status.
 * @param {import("./github_api_quota.cjs").GitHubAPIQuotaExhaustion} quota
 * @param {string} operation
 */
function reportQuotaBlocked(quota, operation) {
  const message = `Daily workflow AI Credits are unknown: ${GITHUB_API_QUOTA_EXHAUSTED} at ${operation} (${formatGitHubAPIQuotaDetails(quota)}). Accounting remains unverified; agent startup is blocked until a later run after the reset.`;
  core.setOutput("daily_ai_credits_guardrail_status", "quota_blocked");
  core.setOutput("daily_ai_credits_guardrail_error", message);
  logDailyGuardrail("AIC inspection deferred", { status: "quota_blocked", operation, retryNotBefore: quota.retryNotBefore || null });
  if (quota.retryNotBefore) core.info(`Daily AIC inspection must not retry before ${quota.retryNotBefore}`);
  core.warning(message);
}

/**
 * @returns {Promise<void>}
 *
 * Requires github-script globals (`core`, `github`, `context`) provided by setupGlobals().
 *
 * Incomplete accounting fails activation. Only a complete window may produce an
 * under_budget result; an exceeded budget keeps the existing graceful skip.
 */
async function main(options = {}) {
  core.setOutput("daily_ai_credits_exceeded", "false");
  core.setOutput("daily_ai_credits_total", "");
  core.setOutput("daily_ai_credits_estimated", "");
  core.setOutput("daily_ai_credits_threshold", "");
  core.setOutput("daily_ai_credits_guardrail_status", "not_run");
  core.setOutput("daily_ai_credits_guardrail_error", "");
  const threshold = parsePositiveCompactNumber(process.env.GH_AW_MAX_DAILY_AI_CREDITS);
  const maxAICredits = parsePositiveCompactNumber(process.env.GH_AW_MAX_AI_CREDITS);
  logDailyGuardrail("Resolved daily AIC guardrail limits", {
    dailyAICThreshold: threshold,
    perRunMaxAICredits: maxAICredits > 0 ? maxAICredits : null,
    perRunFallbackAvailable: maxAICredits > 0,
  });
  if (threshold <= 0) {
    core.setOutput("daily_ai_credits_guardrail_status", "disabled");
    return;
  }
  if (shouldSkipDailyAICGuardrail()) {
    core.setOutput("daily_ai_credits_guardrail_status", "skipped");
    core.info("Skipping daily workflow AI Credits guardrail for manual or command-driven runs.");
    return;
  }

  const token = process.env.GH_AW_GITHUB_TOKEN || process.env.GITHUB_TOKEN || process.env.GH_TOKEN || "";
  const backend = dailyAICBackend();

  // Quota and permanent API failures stop the scan; transient historical reads
  // may use conservative per-run estimates after bounded retries.
  try {
    const workflowName = process.env.GH_AW_WORKFLOW_NAME || process.env.GH_AW_WORKFLOW_ID || "workflow";
    let actorLogin = process.env.GITHUB_TRIGGERING_ACTOR || process.env.GITHUB_ACTOR || "";
    const repository = `${context.repo.owner}/${context.repo.repo}`;
    const workflowId = process.env.GH_AW_WORKFLOW_ID || workflowName;
    const repoMemoryDir = options.repoMemoryDir || process.env.GH_AW_DAILY_AIC_REPO_MEMORY_DIR;
    let useLedger = false;
    if (backend === REPO_MEMORY_BACKEND) {
      const trustedLedger = process.env.GH_AW_DAILY_AIC_REPO_MEMORY_TRUSTED === "true";
      const branchMissing = process.env.GH_AW_DAILY_AIC_REPO_MEMORY_BRANCH_MISSING === "true";
      const allowInsecureLedger = process.env.GH_AW_ALLOW_INSECURE_REPO_MEMORY_AIC === "true";
      if (!trustedLedger && !branchMissing && !allowInsecureLedger) {
        const message = "Daily workflow AI Credits repo-memory ledger is untrusted; restore a trusted ledger branch or verify that the branch is absent before artifact-backed bootstrap.";
        core.setOutput("daily_ai_credits_guardrail_status", "structural_error");
        core.setOutput("daily_ai_credits_guardrail_error", message);
        core.setFailed(message);
        return;
      }
      const coverageStart = trustedLedger && !allowInsecureLedger ? readLedgerCoverageStart({ repoMemoryDir, repository, workflowId }) : null;
      useLedger = allowInsecureLedger || (trustedLedger && coverageStart !== null && coverageStart <= Date.now() - WINDOW_MS);
      if (!useLedger) {
        logDailyGuardrail("Bootstrapping repo-memory AIC with authoritative artifact accounting", {
          reason: branchMissing ? "branch_missing" : coverageStart === null ? "coverage_unavailable" : "coverage_warming",
          requiredCoverageHours: 24,
        });
      }
    }
    if (!token && !useLedger) {
      const message = "Daily workflow AI Credits are unknown: no artifact lookup token.";
      core.setOutput("daily_ai_credits_guardrail_status", "structural_error");
      core.setOutput("daily_ai_credits_guardrail_error", message);
      core.setFailed(message);
      return;
    }
    if (useLedger) {
      const countedRuns = readLedgerEntries({
        repoMemoryDir,
        repository,
        workflowId,
      }).map(entry => ({
        id: entry.run_id,
        html_url: entry.run_url || "",
        created_at: entry.timestamp,
        conclusion: "completed",
        aic: entry.aic,
      }));
      const totalAIC = calculateDailyAICStats(countedRuns).total;
      const rateLimit = null;
      const summaryMeta = {
        candidateRunsCount: countedRuns.length,
        inspectedRunsCount: countedRuns.length,
        truncatedByRateLimit: false,
      };
      core.setOutput("daily_ai_credits_total", String(totalAIC));
      core.setOutput("daily_ai_credits_estimated", "0");
      core.setOutput("daily_ai_credits_threshold", String(threshold));
      logDailyGuardrail("Completed repo-memory AIC ledger read", {
        countedRuns: countedRuns.length,
        currentAIC: totalAIC,
        threshold,
        exceeded: totalAIC >= threshold,
      });
      if (totalAIC < threshold) {
        core.setOutput("daily_ai_credits_guardrail_status", "under_budget");
        await appendDailyAICSummary(workflowName, actorLogin, threshold, countedRuns, rateLimit, summaryMeta);
        core.info(`Daily workflow AIC guardrail not exceeded (${totalAIC}/${threshold}).`);
        return;
      }
      core.setOutput("daily_ai_credits_exceeded", "true");
      core.setOutput("daily_ai_credits_guardrail_status", "exceeded");
      await appendDailyAICSummary(workflowName, actorLogin, threshold, countedRuns, rateLimit, summaryMeta);
      core.info(`Daily workflow AIC guardrail exceeded for ${workflowName}: ${totalAIC}/${threshold}.`);
      return;
    }
    const restoreQuotaBlocked = parseRestoreQuotaBlocked(process.env[DAILY_AIC_QUOTA_BLOCKED_ENV]);
    if (restoreQuotaBlocked) {
      // The restore already observed genuine quota exhaustion that bounded
      // recovery could not resume. Spend no further reads on the same quota.
      reportQuotaBlocked(restoreQuotaBlocked, `restore ${restoreQuotaBlocked.operation || "unknown"}`);
      return;
    }
    const githubClient = createRateLimitAwareGithub(github);
    const budget = createAPIBudget();
    const artifactClient = await module.exports.getArtifactClient(undefined, budget.request);
    const { countedRuns, candidateRunsCount, cacheHits, current } = await scanDailyAIC({
      github: githubClient,
      context,
      budget,
      artifactClient,
      getRunAIC: module.exports.getRunAIC,
      listPage: listCompletedWorkflowRunsPage,
      token,
      fallbackAIC: maxAICredits,
      cachePath: options.cachePath,
      recovery: options.recovery,
    });
    const totalAIC = calculateDailyAICStats(countedRuns).total;
    const estimatedAIC = countedRuns.reduce((sum, run) => sum + (run.source === "estimated" ? run.aic : 0), 0);
    const confirmedZeroRuns = countedRuns.filter(run => run.accountingReason === "confirmed_zero").length;
    actorLogin = process.env.GITHUB_TRIGGERING_ACTOR || current.triggering_actor?.login || current.actor?.login || process.env.GITHUB_ACTOR || "";
    const rateLimit = budget.snapshot();

    core.setOutput("daily_ai_credits_total", String(totalAIC));
    core.setOutput("daily_ai_credits_estimated", String(estimatedAIC));
    core.setOutput("daily_ai_credits_threshold", String(threshold));

    /** @type {{candidateRunsCount:number,inspectedRunsCount:number,truncatedByRateLimit:boolean}} */
    const summaryMeta = {
      candidateRunsCount,
      inspectedRunsCount: countedRuns.length,
      truncatedByRateLimit: false,
    };
    logDailyGuardrail("Completed AIC inspection window", {
      // Keep these explicit to preserve existing log shape (exclude truncatedByRateLimit).
      candidateRunsCount: summaryMeta.candidateRunsCount,
      inspectedRunsCount: summaryMeta.inspectedRunsCount,
      countedRunIds: countedRuns.map(run => run.id),
      currentAIC: totalAIC,
      threshold,
      exceeded: totalAIC >= threshold,
    });

    logDailyGuardrail("Daily AIC business API requests", { requests: rateLimit.requests, cacheHits });

    if (totalAIC < threshold) {
      core.setOutput("daily_ai_credits_guardrail_status", "under_budget");
      await appendDailyAICSummary(workflowName, actorLogin, threshold, countedRuns, rateLimit, summaryMeta);
      core.info(`Daily workflow AIC guardrail not exceeded (${totalAIC}/${threshold}).`);
      return;
    }

    core.setOutput("daily_ai_credits_exceeded", "true");
    core.setOutput("daily_ai_credits_guardrail_status", "exceeded");
    try {
      await appendDailyAICSummary(workflowName, actorLogin, threshold, countedRuns, rateLimit, summaryMeta);
    } catch (summaryError) {
      core.warning(`Failed to write daily AIC summary: ${getErrorMessage(summaryError)}`);
    }
    // Log as info so the activation job succeeds. The daily_ai_credits_exceeded output
    // is already set to "true"; the agent job's condition (daily_ai_credits_exceeded != 'true')
    // will skip the agent, and the conclusion job will handle reporting via the
    // daily_ai_credits_exceeded flag. Failing the activation job here causes the overall
    // workflow to fail even though hitting the daily limit is an expected, graceful outcome.
    core.info(
      `Daily workflow AIC guardrail exceeded for ${workflowName}: ${totalAIC}/${threshold} (measured AIC: ${totalAIC - estimatedAIC}, confirmed-zero runs: ${confirmedZeroRuns}, assumed AIC: ${estimatedAIC}). Guardrail accounting is not provider billing.`
    );
  } catch (error) {
    const quota = isStructuralGuardrailError(error) ? null : getGitHubAPIQuotaExhaustion(error);
    if (quota) {
      const readFailure = getAPIReadFailure(error);
      reportQuotaBlocked(quota, readFailure?.operation || "accounting");
      await writeGitHubAPIQuotaSummary({
        stage: "Activation: Check daily workflow token guardrail",
        quota,
        impact: "Daily AIC accounting remains unverified; agent startup is blocked. This is not an under-budget result. Check existing scheduled runs after the reset before retrying; do not queue simultaneous reruns.",
      });
      return;
    }
    const status = isStructuralGuardrailError(error) ? "structural_error" : "transient_error";
    const readFailure = getAPIReadFailure(error);
    const reason = readFailure
      ? `${readFailure.operation} read stopped (${readFailure.status ? `HTTP ${readFailure.status}` : "transport or read error"}; attempts: ${readFailure.attempts}; reason: ${readFailure.reason}). Accounting remains unverified; agent startup is blocked.`
      : getErrorMessage(error);
    const diagnostic = getGitHubAPIDiagnostic(error);
    const message = `Daily workflow AI Credits are unknown: ${reason}${diagnostic ? ` ${diagnostic.message}` : ""}`;
    core.setOutput("daily_ai_credits_guardrail_status", status);
    core.setOutput("daily_ai_credits_guardrail_error", message);
    logDailyGuardrail("AIC inspection failed", { status, error: readFailure || getErrorMessage(error) });
    const retryAt = retryNotBefore(error?.response?.headers, Date.now(), isQuotaError(error));
    if (retryAt) core.info(`Daily AIC inspection must not retry before ${retryAt}`);
    core.setFailed(message);
  }
}

module.exports = {
  main,
  getArtifactClient,
  getRunAIC,
  loadAICUsageCache,
  appendZeroAICEntriesToCache,
  shouldSkipDailyAICGuardrail,
  matchesGuardrailArtifactName,
  findJSONLFiles,
  sumAICFromUsageJSONLFiles,
  calculateDailyAICStats,
  computeMaxInspectableRuns,
  renderDailyAICSummary,
  formatDailyGuardrailLogMessage,
  hasHttpStatus,
  isStructuralGuardrailError,
  listCompletedWorkflowRunsPage,
};
