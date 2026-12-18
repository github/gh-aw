// @ts-check
const { normalizeSafeOutputName } = require("./safe_output_names.cjs");

const fs = require("fs");
const nodePath = require("path");
const { getErrorMessage } = require("./error_helpers.cjs");
const { ERR_SYSTEM } = require("./error_codes.cjs");
const { buildSafeOutputExecutions, projectSafeOutputData, projectPullRequestArtifact, projectPullRequestArtifactResults, canonicalSafeOutputUrl } = require("./safe_output_execution.cjs");
const { MANIFEST_FILE_PATH, TEMPORARY_ID_MAP_FILE_PATH, SAFE_OUTPUT_ERRORS_FILE_PATH } = require("./constants.cjs");
const { redactArtifactContent, extractMCPGatewayTokens, MCP_GATEWAY_CONFIG_PATHS } = require("./redact_secrets.cjs");
const { currentClaimHandle, claimArtifactPath, claimIdentity, assertClaimIdentity, assertClaimArtifactDirectory, assertClaimArtifactFile } = require("./work_queue_client.cjs");

const SAFE_OUTPUT_EXECUTIONS_FILE_NAME = "safe-output-executions.jsonl";
const MERGE_DECISIONS_FILE_NAME = "merge-pull-request-decisions.jsonl";
const MERGE_PRODUCER_FAILURE_CODES = new Set(["required_check_producer_missing", "required_check_producer_mismatch", "required_check_producer_ambiguous"]);
const MERGE_FAILURE_CODES = new Set([
  ...MERGE_PRODUCER_FAILURE_CODES,
  "merge_limit_reached",
  "repository_validation_failed",
  "pull_request_number_invalid",
  "target_resolution_failed",
  "source_branch_invalid",
  "target_base_branch_invalid",
  "pr_is_draft",
  "pr_not_open",
  "merge_conflicts",
  "not_mergeable",
  "missing_required_labels",
  "title_prefix_mismatch",
  "branch_not_allowed",
  "base_branch_not_allowed",
  "target_branch_protected",
  "target_branch_default",
  "target_branch_has_no_open_pr",
  "required_checks_missing",
  "required_checks_failing",
  "pending_reviewers",
  "blocking_individual_review",
  "required_approval_missing",
  "manual_review_caution",
  "protected_files_modified",
  "blocking_review_state",
  "unresolved_review_threads",
  "merge_not_completed",
  "merge_operation_error",
  "merge_outcome_indeterminate",
]);

/** @param {unknown} value @param {(value: any) => boolean} valid @param {string} field */
function mergeAuditIdentity(value, valid, field) {
  if (value === undefined) return undefined;
  if ((typeof value === "string" && value.trim() !== value) || !valid(value)) throw new Error(`${ERR_SYSTEM}: Invalid merge decision audit field: ${field}`);
  return value;
}

/** @param {unknown} value */
function isAuditTimestamp(value) {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/.test(value) && Number.isFinite(Date.parse(value)) && new Date(value).toISOString() === value;
}

/** @param {any} value */
function projectMergeAuthorization(value) {
  if (value === undefined) return undefined;
  if (!value || typeof value !== "object" || Array.isArray(value) || value.policy_version !== 1 || typeof value.policy_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(value.policy_sha256)) {
    throw new Error(`${ERR_SYSTEM}: Invalid merge authorization evidence`);
  }
  const result = { policy_version: 1, policy_sha256: value.policy_sha256 };
  for (const gate of ["required_checks", "independent_approval", "protected_files", "final_revalidation"]) {
    if (!["passed", "failed", "not_required", "not_evaluated"].includes(value[gate])) throw new Error(`${ERR_SYSTEM}: Invalid merge authorization gate`);
    result[gate] = value[gate];
  }
  return result;
}

/**
 * @param {Record<string, any>} result
 * @param {number} messageIndex
 * @param {string} [filePath]
 */
function writeMergePullRequestDecision(result, messageIndex, filePath = nodePath.join(nodePath.dirname(MANIFEST_FILE_PATH), MERGE_DECISIONS_FILE_NAME)) {
  try {
    const evidence = result.decision_evidence === undefined ? {} : result.decision_evidence;
    if (!evidence || typeof evidence !== "object" || Array.isArray(evidence)) {
      throw new Error(`${ERR_SYSTEM}: Invalid merge decision audit evidence`);
    }
    const failureReasons = result.failure_reasons === undefined ? [] : result.failure_reasons;
    if (!Array.isArray(failureReasons) || failureReasons.length > 100 || failureReasons.some(reason => !reason || typeof reason.code !== "string" || !MERGE_FAILURE_CODES.has(reason.code))) {
      throw new Error(`${ERR_SYSTEM}: Invalid merge decision audit failure codes`);
    }
    const isPositiveInteger = value => Number.isSafeInteger(value) && value > 0;
    const isRunIdentity = value => typeof value === "string" && /^[1-9]\d{0,19}$/.test(value);
    const isCommitSHA = value => typeof value === "string" && /^(?:[a-fA-F0-9]{40}|[a-fA-F0-9]{64})$/.test(value);
    const producerRejections = [];
    for (const [phase, checks] of [
      ["initial", evidence.checks],
      ["revalidation", evidence.revalidation?.checks],
    ]) {
      if (checks?.producer_rejections === undefined) continue;
      if (!Array.isArray(checks.producer_rejections) || checks.producer_rejections.length > 100) {
        throw new Error(`${ERR_SYSTEM}: Invalid merge decision producer rejections`);
      }
      for (const rejection of checks.producer_rejections) {
        if (!rejection || !MERGE_PRODUCER_FAILURE_CODES.has(rejection.code)) {
          throw new Error(`${ERR_SYSTEM}: Invalid merge decision producer rejection code`);
        }
        producerRejections.push({
          phase,
          code: rejection.code,
          check_run_id: mergeAuditIdentity(rejection.check_run_id, isPositiveInteger, "check_run_id"),
          expected_app_id: mergeAuditIdentity(rejection.expected_app_id, isPositiveInteger, "expected_app_id"),
          observed_app_id: mergeAuditIdentity(rejection.observed_app_id, isPositiveInteger, "observed_app_id"),
        });
      }
    }
    const entry = {
      timestamp: new Date().toISOString(),
      data_trust: "untrusted",
      run_id: mergeAuditIdentity(process.env.GITHUB_RUN_ID, isRunIdentity, "run_id"),
      run_attempt: mergeAuditIdentity(process.env.GITHUB_RUN_ATTEMPT, isRunIdentity, "run_attempt"),
      messageIndex: mergeAuditIdentity(messageIndex, value => Number.isSafeInteger(value) && value >= 0, "messageIndex"),
      success: result.success === true,
      merged: result.operation_outcome === "indeterminate" ? null : result.merged === true,
      ...(result.operation_outcome === "indeterminate" ? { operation_outcome: "indeterminate" } : {}),
      ...(result.reconciled === true ? { reconciled: true } : {}),
      staged: result.staged === true,
      already_merged: result.alreadyMerged === true,
      failure_codes: failureReasons.map(reason => reason.code),
      decision_evidence: {
        repository: mergeAuditIdentity(evidence.repository, value => typeof value === "string" && /^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,37}[a-zA-Z0-9])?\/[a-zA-Z0-9_.-]{1,100}$/.test(value), "repository"),
        pull_request_number: mergeAuditIdentity(evidence.pull_request_number, isPositiveInteger, "pull_request_number"),
        head_sha: mergeAuditIdentity(evidence.head_sha, isCommitSHA, "head_sha"),
        base_sha: mergeAuditIdentity(evidence.base_sha, isCommitSHA, "base_sha"),
        evaluated_at: mergeAuditIdentity(evidence.evaluated_at, isAuditTimestamp, "evaluated_at"),
        revalidated_at: mergeAuditIdentity(evidence.revalidated_at, isAuditTimestamp, "revalidated_at"),
        reconciled_at: mergeAuditIdentity(evidence.reconciled_at, isAuditTimestamp, "reconciled_at"),
        authorization: projectMergeAuthorization(evidence.authorization),
        check_producer_rejections: producerRejections.length > 0 ? producerRejections : undefined,
      },
    };
    const secretValues = collectArtifactSecretValues();
    const content = JSON.stringify(redactManifestValue(entry, secretValues));
    if (Buffer.byteLength(content, "utf8") > 65536) {
      throw new Error(`${ERR_SYSTEM}: Merge decision identity exceeds the 64 KiB audit limit`);
    }
    const destination = scopedArtifactFile(filePath);
    fs.mkdirSync(nodePath.dirname(destination), { recursive: true });
    fs.appendFileSync(destination, content + "\n", { mode: 0o600 });
  } catch (error) {
    throw new Error(`${ERR_SYSTEM}: Failed to persist merge pull request decision`, { cause: error });
  }
}

/** @param {any[]} results @param {boolean} staged @param {string} [filePath] */
function writeSafeOutputExecutions(results, staged, filePath = nodePath.join(nodePath.dirname(MANIFEST_FILE_PATH), SAFE_OUTPUT_EXECUTIONS_FILE_NAME)) {
  try {
    const destination = scopedArtifactFile(filePath);
    fs.mkdirSync(nodePath.dirname(destination), { recursive: true });
    const secretValues = collectArtifactSecretValues();
    const entries = buildSafeOutputExecutions(results, staged).map(entry => redactManifestValue(entry, secretValues));
    fs.appendFileSync(destination, entries.map(entry => JSON.stringify(entry)).join("\n") + (entries.length ? "\n" : ""), { mode: 0o600 });
  } catch (error) {
    throw new Error(`${ERR_SYSTEM}: Failed to persist safe-output application outcomes`, { cause: error });
  }
}

/** @param {string} filename @returns {string} */
function scopedArtifactFile(filename) {
  const handle = currentClaimHandle();
  if (!handle) return filename;
  const scoped = nodePath.basename(nodePath.dirname(filename)) === nodePath.basename(claimArtifactPath("", handle)) && nodePath.basename(nodePath.dirname(nodePath.dirname(filename))) === "claims";
  const directory = scoped ? nodePath.dirname(filename) : claimArtifactPath(nodePath.dirname(filename), handle);
  fs.mkdirSync(directory, { recursive: true, mode: 0o700 });
  assertClaimArtifactDirectory(directory);
  fs.chmodSync(directory, 0o700);
  const destination = nodePath.join(directory, nodePath.basename(filename));
  const existing = fs.lstatSync(destination, { throwIfNoEntry: false });
  if (existing) {
    assertClaimArtifactFile(destination, directory);
    if (!existing.isFile() || existing.nlink !== 1) throw new Error(`${ERR_SYSTEM}: Claim diagnostic must be a private regular file`);
    fs.chmodSync(destination, 0o600);
  }
  return destination;
}

/**
 * Collect custom secret values for artifact redaction.
 *
 * Mirrors the redaction inputs used by redact_secrets.cjs:
 * - workflow-configured secrets from GH_AW_SECRET_NAMES / SECRET_*
 * - dynamically minted MCP gateway bearer tokens discovered from config files
 *
 * @returns {string[]} Unique secret values suitable for redactSecrets()
 */
function collectArtifactSecretValues() {
  /** @type {Set<string>} */
  const secretValues = new Set();

  const secretNames = (process.env.GH_AW_SECRET_NAMES || "")
    .split(",")
    .map(name => name.trim())
    .filter(Boolean);
  for (const secretName of secretNames) {
    const secretValue = process.env[`SECRET_${secretName}`];
    if (typeof secretValue === "string" && secretValue.trim() !== "") {
      secretValues.add(secretValue.trim());
    }
  }

  for (const gatewayToken of extractMCPGatewayTokens(MCP_GATEWAY_CONFIG_PATHS)) {
    if (typeof gatewayToken === "string" && gatewayToken.trim() !== "") {
      secretValues.add(gatewayToken.trim());
    }
  }

  return [...secretValues];
}

/**
 * Safe output types that create new items in GitHub (these typically return a URL,
 * but the URL may be omitted in some cases).
 * Kept for backward compatibility.
 * @type {Set<string>}
 */
const CREATE_ITEM_TYPES = new Set([
  "create_issue",
  "add_comment",
  "create_discussion",
  "create_pull_request",
  "create_pull_request_artifact",
  "create_project",
  "create_project_status_update",
  "create_pull_request_review_comment",
  "submit_pull_request_review",
  "reply_to_pull_request_review_comment",
  "create_code_scanning_alert",
  "autofix_code_scanning_alert",
]);

/**
 * Safe output types that should NEVER be logged to the manifest.
 * These types represent metadata signals rather than GitHub state changes:
 * - noop: no-op message, produces no GitHub side effects
 * - report_missing_tool: records a missing tool capability (metadata only)
 * - report_missing_data: records missing required data (metadata only)
 * - report_incomplete: signals that the task could not be completed (metadata only)
 * - request_continuation: records requested follow-up, not resumed work (metadata only)
 *
 * All other types — built-in handler types, custom safe job types, and
 * any future types — are logged automatically without needing to update this list.
 * @type {Set<string>}
 */
const NOT_LOGGED_TYPES = new Set(["noop", "report_missing_tool", "report_missing_data", "report_incomplete", "request_continuation"]);

/**
 * @typedef {Object} ManifestEntry
 * @property {string} type - The safe output type (e.g., "create_issue")
 * @property {"success"} [status] - Execution outcome, present only for explicit successful handler results
 * @property {string} [url] - Canonical resource URI returned by the handler (not inferred from the request)
 * @property {number} [number] - Issue/PR/discussion number if applicable
 * @property {string} [repo] - Repository slug (owner/repo) if applicable
 * @property {string} [provider] - Backing service (for example github, jira, or linear)
 * @property {string|number} [id] - Provider-specific database or node ID
 * @property {string} [identifier] - Provider-specific human-readable identifier
 * @property {import("./types/unified_session").PullRequestArtifactEvidence} [artifact]
 * @property {Array<{name?: string, success: boolean, url?: string, number?: number, error?: string}>} [artifacts]
 * @property {Object} [target] - Entity associated with this operation
 * @property {Array<{name: string, database_id?: number, node_id?: string}>} [labels] - Labels added by this operation
 * @property {string} [temporaryId] - Temporary ID assigned to this item, if any
 * @property {string} [head_repo] - Repository containing the published branch, if available
 * @property {string} [commit_sha] - Full commit SHA produced by a code safe output, when available
 * @property {string} [head_sha] - Full final remote branch head SHA, when confirmed
 * @property {"confirmed"|"unavailable"} [revision_status] - Whether the final remote branch head was confirmed
 * @property {Record<string, any>} [metadata] - Persisted outcome metadata captured at execution time
 * @property {Object} [before_state] - Execution-time state snapshot captured before mutation
 * @property {Object} [after_state] - Execution-time state snapshot captured after mutation
 * @property {string[]} [labelsAdded] - Labels added by add_labels handler
 * @property {string[]} [labelsSuggested] - Labels suggested but not applied by add_labels handler
 * @property {string[]} [labelsBefore]
 * @property {string} timestamp - ISO 8601 timestamp of creation
 */

/**
 * Recursively redacts secrets from every string leaf of a value.
 *
 * Redaction must happen before JSON.stringify: once a value containing a
 * quote, backslash, or newline is serialized, its JSON-escaped form no
 * longer matches the raw secret value, which could then be persisted recoverably.
 *
 * @param {unknown} value - Value to sanitize (object, array, string, or primitive)
 * @param {string[]} secretValues - Secret values to redact
 * @param {{maskedValues?: string[], maskKeys?: boolean}} [options]
 * @returns {unknown} Sanitized value safe to JSON.stringify
 */
function redactManifestValue(value, secretValues, options = {}) {
  if (typeof value === "string") {
    return redactArtifactContent(value, secretValues, options.maskedValues ?? [], { decodedText: true, literalText: true }).content;
  }
  if (Array.isArray(value)) {
    return value.map(entry => redactManifestValue(entry, secretValues, options));
  }
  if (value && typeof value === "object") {
    const keyOptions = options.maskKeys === false ? { ...options, maskedValues: [] } : options;
    return Object.fromEntries(Object.entries(value).map(([key, nestedValue]) => [redactManifestValue(key, secretValues, keyOptions), redactManifestValue(nestedValue, secretValues, options)]));
  }
  return value;
}

/**
 * Create a manifest logger function for recording executed safe output items.
 *
 * The logger writes JSONL entries to the specified manifest file.
 * It is designed to be easily testable by accepting the file path as a parameter.
 *
 * @param {string} [manifestFile] - Path to the manifest file (defaults to MANIFEST_FILE_PATH)
 * @returns {(item: {type: string, status?: "success", url?: string, number?: number, repo?: string, provider?: string, id?: string|number, identifier?: string, target?: Object, labels?: Array<{name: string, database_id?: number, node_id?: string}>, temporaryId?: string, head_repo?: string, commit_sha?: string, head_sha?: string, revision_status?: "confirmed"|"unavailable", metadata?: Record<string, any>, before_state?: Object, after_state?: Object, labelsAdded?: string[], labelsSuggested?: string[], labelsBefore?: string[]}) => void} Logger function
 */
function createManifestLogger(manifestFile = MANIFEST_FILE_PATH) {
  const identity = currentClaimHandle() ? claimIdentity(currentClaimHandle()) : null;
  const destination = scopedArtifactFile(manifestFile);
  // Touch the file immediately so it exists for artifact upload
  // even if no items are created during this run.
  ensureManifestExists(destination);

  /**
   * Log an executed safe output item to the manifest file.
   *
   * @param {Omit<ManifestEntry, "timestamp">} item - Executed item details
   */
  return function logCreatedItem(item) {
    if (identity) assertClaimIdentity(identity);
    else if (currentClaimHandle()) throw new Error("Manifest logger cannot borrow a queue Claim after factory creation");
    if (!item) return;

    /** @type {ManifestEntry} */
    const entry = {
      type: item.type,
      ...(item.status === "success" ? { status: item.status } : {}),
      ...(identity || {}),
      ...(item.url ? { url: item.url } : {}),
      ...(item.number != null ? { number: item.number } : {}),
      ...(item.repo ? { repo: item.repo } : {}),
      ...(item.provider ? { provider: item.provider } : {}),
      ...(item.id != null ? { id: item.id } : {}),
      ...(item.identifier ? { identifier: item.identifier } : {}),
      ...(item.type === "create_pull_request_artifact" ? { artifact: projectPullRequestArtifact(item.artifact) } : {}),
      ...(Array.isArray(item.artifacts) ? { artifacts: projectPullRequestArtifactResults(item.artifacts) } : {}),
      ...(item.target ? { target: item.target } : {}),
      ...(Array.isArray(item.labels) ? { labels: item.labels } : {}),
      ...(item.temporaryId ? { temporaryId: item.temporaryId } : {}),
      ...(item.head_repo ? { head_repo: item.head_repo } : {}),
      ...(item.commit_sha ? { commit_sha: item.commit_sha } : {}),
      ...(item.head_sha ? { head_sha: item.head_sha } : {}),
      ...(item.revision_status ? { revision_status: item.revision_status } : {}),
      ...(item.metadata && Object.keys(item.metadata).length > 0 ? { metadata: item.metadata } : {}),
      ...(item.before_state ? { before_state: item.before_state } : {}),
      ...(item.after_state ? { after_state: item.after_state } : {}),
      ...(Array.isArray(item.labelsAdded) ? { labelsAdded: item.labelsAdded } : {}),
      ...(Array.isArray(item.labelsSuggested) ? { labelsSuggested: item.labelsSuggested } : {}),
      ...(Array.isArray(item.labelsBefore) ? { labelsBefore: item.labelsBefore } : {}),
      timestamp: new Date().toISOString(),
    };

    let jsonLine;
    try {
      const secretValues = collectArtifactSecretValues();
      const redactedEntry = /** @type {ManifestEntry} */ redactManifestValue(entry, secretValues);
      jsonLine = JSON.stringify(redactedEntry);
    } catch (error) {
      if (identity) throw new Error(`${ERR_SYSTEM}: Failed to redact Claim manifest entry`, { cause: error });
      if (typeof core !== "undefined" && typeof core.warning === "function") {
        core.warning(`Failed to redact safe-output manifest entry (type=${entry.type}); recording minimal fields only to avoid persisting unredacted data: ${getErrorMessage(error)}`);
      }
      jsonLine = JSON.stringify({
        type: entry.type,
        ...(entry.status ? { status: entry.status } : {}),
        ...(identity || {}),
        ...(entry.provider ? { provider: entry.provider } : {}),
        ...(entry.number != null ? { number: entry.number } : {}),
        timestamp: entry.timestamp,
      });
    }
    try {
      fs.appendFileSync(destination, jsonLine + "\n", identity ? { mode: 0o600 } : undefined);
    } catch (error) {
      throw new Error(`${ERR_SYSTEM}: Failed to write to manifest file: ${getErrorMessage(error)}`, { cause: error });
    }
  };
}

/**
 * Ensure the manifest file exists, creating an empty file if it does not.
 * This should be called at the end of safe output processing to guarantee
 * the artifact upload always has a file to upload.
 *
 * @param {string} [manifestFile] - Path to the manifest file (defaults to MANIFEST_FILE_PATH)
 */
function ensureManifestExists(manifestFile = MANIFEST_FILE_PATH) {
  manifestFile = scopedArtifactFile(manifestFile);
  if (!fs.existsSync(manifestFile)) {
    try {
      fs.writeFileSync(manifestFile, "", currentClaimHandle() ? { mode: 0o600 } : undefined);
    } catch (error) {
      throw new Error(`${ERR_SYSTEM}: Failed to create manifest file: ${getErrorMessage(error)}`, { cause: error });
    }
  }
}

/**
 * Extract executed item details from a handler result for manifest logging.
 * Returns null if the type is explicitly excluded (NOT_LOGGED_TYPES) or if the
 * result did not apply an operation (failed, skipped, deferred, cancelled, or staged).
 * Only explicit success:true adds status:"success"; legacy results retain their shape.
 *
 * All other types — built-in handlers, custom safe job types, and future types —
 * are logged automatically. For creation types (CREATE_ITEM_TYPES), the result
 * URL is included when present. For modification types (e.g. add_labels,
 * close_issue), the URL is optional.
 *
 * @param {string} type - The handler type (e.g., "create_issue")
 * @param {any} result - The handler result object
 * @returns {Omit<ManifestEntry, "timestamp"> | null}
 */
function extractCreatedItemFromResult(type, result) {
  if (!result || typeof result !== "object" || NOT_LOGGED_TYPES.has(normalizeSafeOutputName(type))) return null;

  // Custom action results only prepare inputs; the generated action step applies them.
  if (typeof result.action_name === "string" && typeof result.payload === "string") return null;

  // PR reviews are buffered first and only gain durable identity fields after the
  // final submitReview() call, so skip logging placeholder buffer results here.
  if (type === "submit_pull_request_review" && !result.review_url && !result.pull_request_number && !result.repo) {
    return null;
  }

  // Non-applied outcomes must not be counted as created resources, even with a URL.
  if (
    result.success === false ||
    result.staged === true ||
    result.skipped === true ||
    result.dropped_duplicate === true ||
    result.deferred === true ||
    result.cancelled === true ||
    result.deferred_manifest === true ||
    result.delegated === true
  )
    return null;

  if (type === "create_pull_request_artifact") {
    const artifact = projectPullRequestArtifact(result.artifact);
    if (result.success !== true || !artifact?.identifier) return null;
    const url = canonicalSafeOutputUrl(result.url);
    return { type, status: "success", provider: "github", id: artifact.identifier, repo: artifact.repository, number: artifact.pull_request_number, ...(url ? { url } : {}), artifact };
  }

  // Normalize URL from different result shapes (present for creation types)
  const url =
    result.grouped === true ? result.commentUrl : result.reply_url || result.url || result.projectUrl || result.html_url || result.pull_request_url || result.review_url || result.issue_url || result.autofixUrl || result.commentUrl;
  const number = result.number ?? result.pull_request_number ?? result.prNumber ?? result.issue_number ?? result.itemNumber ?? result.alertNumber;
  const repo = result.repo || result._repo;
  const connector = typeof result.connector === "string" && result.connector ? result.connector : undefined;
  const provider = result.provider || result.metadata?.provider || connector || "github";
  const id = result.reply_id ?? result.id ?? result.commentId ?? result.comment_id ?? result.review_id ?? result.issue_id ?? result.status_update_id;
  const identifier = result.identifier ?? result.issue_key;
  // result.target may be a scalar provider-specific identifier (e.g. Linear issue key "ENG-123")
  // rather than a structured object. Normalize it to a provider-neutral object so downstream
  // consumers (CreatedItemReport.Target, logs schema) always receive an object.
  const rawTarget = result.target;
  const target =
    (rawTarget && typeof rawTarget === "object" ? rawTarget : undefined) ||
    (typeof rawTarget === "string" && rawTarget ? { provider, identifier: rawTarget } : undefined) ||
    (repo || number != null
      ? {
          provider,
          ...(repo ? { repository: repo } : {}),
          ...(number != null ? { number } : {}),
          ...(result.contextType ? { kind: result.contextType } : {}),
        }
      : undefined);
  const { commitSha, headSha, headRepo, revisionStatus } = projectSafeOutputData(result, true);
  const labels = Array.isArray(result.labels) ? result.labels : Array.isArray(result.labelsAdded) ? result.labelsAdded.map(name => ({ name })) : undefined;
  const artifacts = type === "create_pull_request" ? projectPullRequestArtifactResults(result.artifacts) : [];
  const metadata = {
    ...(result.metadata || {}),
    ...(type === "dispatch_workflow" && result.run_id != null ? { run_id: result.run_id } : {}),
    ...(type === "assign_milestone" && result.milestone_number != null ? { milestone_number: result.milestone_number } : {}),
  };
  if (type === "create_pull_request") {
    delete metadata.fallback_used;
    if (result.fallback_used === true) metadata.fallback_used = true;
  }
  if (result.commit_sha_unconfirmed === true) delete metadata.commit_sha;
  else if (type === "push_to_pull_request_branch" && result.commit_sha) metadata.commit_sha = result.commit_sha;

  return {
    type,
    ...(result.success === true ? { status: /** @type {const} */ "success" } : {}),
    ...(url ? { url } : {}),
    ...(number != null ? { number } : {}),
    ...(repo ? { repo } : {}),
    provider,
    ...(id != null ? { id } : {}),
    ...(identifier ? { identifier } : {}),
    ...(target ? { target } : {}),
    ...(labels ? { labels } : {}),
    ...(artifacts.length ? { artifacts } : {}),
    ...(result.temporaryId ? { temporaryId: result.temporaryId } : {}),
    ...(headRepo ? { head_repo: headRepo } : {}),
    ...(revisionStatus && commitSha ? { commit_sha: commitSha } : {}),
    ...(revisionStatus === "confirmed" ? { head_sha: headSha } : {}),
    ...(revisionStatus ? { revision_status: revisionStatus } : {}),
    ...(Object.keys(metadata).length > 0 ? { metadata } : {}),
    ...(result.before_state ? { before_state: result.before_state } : {}),
    ...(result.after_state ? { after_state: result.after_state } : {}),
    ...(Array.isArray(result.labelsAdded) ? { labelsAdded: result.labelsAdded } : {}),
    ...(Array.isArray(result.labelsSuggested) ? { labelsSuggested: result.labelsSuggested } : {}),
    ...(Array.isArray(result.labelsBefore) ? { labelsBefore: result.labelsBefore } : {}),
  };
}

/**
 * Write the temporary ID map to a JSON file for inclusion in the safe-outputs-items artifact.
 *
 * The file contains a pretty-printed JSON object mapping temporary IDs to their resolved
 * GitHub resource references for review and audit purposes.
 *
 * @param {Object} temporaryIdMap - The temporary ID map object (keys are temp IDs, values are {repo, number})
 * @param {string} [filePath] - Path to the output file (defaults to TEMPORARY_ID_MAP_FILE_PATH)
 */
function writeTemporaryIdMapFile(temporaryIdMap, filePath = TEMPORARY_ID_MAP_FILE_PATH) {
  filePath = scopedArtifactFile(filePath);
  try {
    const dir = nodePath.dirname(filePath);
    if (!fs.existsSync(dir)) {
      fs.mkdirSync(dir, { recursive: true });
    }
    const exported = currentClaimHandle() ? redactManifestValue(temporaryIdMap, collectArtifactSecretValues()) : temporaryIdMap;
    fs.writeFileSync(filePath, JSON.stringify(exported, null, 2) + "\n", currentClaimHandle() ? { mode: 0o600 } : undefined);
  } catch (error) {
    if (currentClaimHandle()) throw new Error(`${ERR_SYSTEM}: Failed to safely export Claim temporary ID map`, { cause: error });
    throw new Error(`${ERR_SYSTEM}: Failed to write temporary ID map file: ${getErrorMessage(error)}`, { cause: error });
  }
}

const DIAGNOSTIC_IDENTIFIER = /^[a-z0-9_.:-]{1,64}$/;

function safeFailureDiagnostics(value) {
  if (!value || typeof value !== "object" || Array.isArray(value) || Object.getPrototypeOf(value) !== Object.prototype) return false;
  return Object.values(value).every(item => {
    if (typeof item === "boolean" || Number.isSafeInteger(item)) return true;
    if (typeof item === "string") return DIAGNOSTIC_IDENTIFIER.test(item);
    return Array.isArray(item) && item.length <= 32 && item.every(entry => typeof entry === "string" && DIAGNOSTIC_IDENTIFIER.test(entry));
  });
}

/**
 * Write a structured safe-output error report for artifact upload.
 *
 * The report captures *structured* failure metadata only (error code, error
 * message produced by gh-aw itself, and the list of failing safe-output types).
 * Raw handler stdout/stderr is never captured. Built-in credential patterns are
 * redacted from decoded fields before JSON serialization.
 *
 * The file is uploaded with the safe-outputs-items artifact (which is uploaded
 * after redaction succeeds for Claim workers), so failures of the "Process
 * Safe Outputs" step remain diagnosable without uploading raw error text.
 *
 * @param {{status?: string, errorCode?: string, message?: string, failures?: Array<{type?: string, messageIndex?: number, errorCode?: string, error?: string, verifier?: string, diagnostics?: Record<string, boolean | number | string | string[]>}>}} report - Failure diagnostics
 * @param {string} [filePath] - Path to the output file (defaults to SAFE_OUTPUT_ERRORS_FILE_PATH)
 */
function writeSafeOutputErrorReport(report, filePath = SAFE_OUTPUT_ERRORS_FILE_PATH) {
  filePath = scopedArtifactFile(filePath);
  /** @type {Record<string, any>} */
  const entry = {
    timestamp: new Date().toISOString(),
    ...(currentClaimHandle() ? { claim_handle: currentClaimHandle() } : {}),
    status: report?.status || "failure",
    ...(report?.errorCode ? { errorCode: report.errorCode } : {}),
    ...(report?.message ? { message: report.message } : {}),
    ...(process.env.GITHUB_WORKFLOW ? { workflow: process.env.GITHUB_WORKFLOW } : {}),
    ...(process.env.GITHUB_RUN_ID ? { run_id: process.env.GITHUB_RUN_ID } : {}),
    failures: Array.isArray(report?.failures)
      ? report.failures.map(f => ({
          ...(f?.type ? { type: f.type } : {}),
          ...(typeof f?.messageIndex === "number" && Number.isSafeInteger(f.messageIndex) && f.messageIndex >= 0 ? { messageIndex: f.messageIndex } : {}),
          ...(f?.errorCode ? { errorCode: f.errorCode } : {}),
          ...(f?.error ? { error: f.error } : {}),
          ...(typeof f?.verifier === "string" && /^[a-z0-9_.-]{1,64}$/.test(f.verifier) ? { verifier: f.verifier } : {}),
          ...(safeFailureDiagnostics(f?.diagnostics) ? { diagnostics: f.diagnostics } : {}),
        }))
      : [],
  };

  let content;
  try {
    content = JSON.stringify(redactManifestValue(entry, collectArtifactSecretValues()), null, 2) + "\n";
  } catch {
    if (typeof core !== "undefined" && typeof core.warning === "function") core.warning("Safe-output diagnostic redaction failed; free-form diagnostics omitted");
    content = JSON.stringify({ timestamp: entry.timestamp, status: "failure", message: "<redaction unavailable: diagnostics omitted>" }, null, 2) + "\n";
  }

  try {
    const dir = nodePath.dirname(filePath);
    if (!fs.existsSync(dir)) {
      fs.mkdirSync(dir, { recursive: true });
    }
    fs.writeFileSync(filePath, content, currentClaimHandle() ? { mode: 0o600 } : undefined);
  } catch (error) {
    throw new Error(`${ERR_SYSTEM}: Failed to write safe output error report: ${getErrorMessage(error)}`, { cause: error });
  }
}

module.exports = {
  collectArtifactSecretValues,
  redactManifestValue,
  MANIFEST_FILE_PATH,
  TEMPORARY_ID_MAP_FILE_PATH,
  SAFE_OUTPUT_ERRORS_FILE_PATH,
  CREATE_ITEM_TYPES,
  NOT_LOGGED_TYPES,
  createManifestLogger,
  ensureManifestExists,
  extractCreatedItemFromResult,
  writeTemporaryIdMapFile,
  writeSafeOutputErrorReport,
  writeSafeOutputExecutions,
  writeMergePullRequestDecision,
};
