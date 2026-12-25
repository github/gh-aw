// @ts-check
"use strict";

const fs = require("fs");
const path = require("path");
const { readBoundedRegularFile } = require("./validate_recovery_envelopes.cjs");

// Trust depends on AWF masking both parent directories inside the agent runtime
// (see src/sensitive-paths.ts in AWF v0.29.24). The legacy sibling is agent-writable.
const PROTECTED_PROXY_LOG_DIR = "sandbox/firewall/logs/api-proxy-logs";
const PROTECTED_AUDIT_LOG_DIR = "sandbox/firewall/audit/api-proxy-logs";

// The session and the job span read the same protected AWF selection receipt.
const ADAPTIVE_ROUTING_ROLES = new Set(["serve", "test", "ordinary"]);
const ADAPTIVE_ROUTING_REASONS = new Set([
  "summary_missing",
  "invalid_evidence",
  "selection_rejected",
  "router_fallback",
  "incumbent_chosen",
  "incumbent_switched",
  "no_challenger",
  "explore_denied",
  "attempt_not_first",
  "no_turn",
  "challenger_hopeful_clears_need",
  "lower_effort",
  "go_down",
  "go_up",
  "next_model",
]);

/** @param {string} file */
const protectedPaths = file => Object.freeze([`${PROTECTED_PROXY_LOG_DIR}/${file}`, `${PROTECTED_AUDIT_LOG_DIR}/${file}`]);

const PROXY_TOKEN_USAGE_PATH = `${PROTECTED_PROXY_LOG_DIR}/token-usage.jsonl`;
const AUDIT_TOKEN_USAGE_PATH = `${PROTECTED_AUDIT_LOG_DIR}/token-usage.jsonl`;
const PROTECTED_AGENT_RUNTIME_OUTCOME_PATHS = protectedPaths("agent-runtime/host-outcome.json");
const AGENT_RUNTIME_INVOCATION_ID_PATTERN = /^[A-Za-z0-9._:-]{1,128}$/;
const AGENT_RUNTIME_RECORDED_AT_PATTERN = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,6})?(?:Z|[+-]\d{2}:\d{2})$/;
const MAX_AGENT_RUNTIME_OUTCOME_BYTES = 16 * 1024;

/**
 * @param {unknown} source
 * @param {readonly string[]} paths
 * @returns {boolean}
 */
function isProtectedFirewallPath(source, paths) {
  return typeof source === "string" && paths.includes(source.replace(/\\/g, "/"));
}

/** @param {unknown} source @param {readonly string[]} paths */
function warningAffectsFirewallPaths(source, paths) {
  if (typeof source !== "string" || !source.trim()) return true;
  const normalized = source.replace(/\\/g, "/").replace(/\/+$/, "");
  return paths.some(file => file === normalized || file.startsWith(`${normalized}/`));
}

/**
 * Validate and project AWF's host-owned agent runtime termination outcome record.
 * @param {any} record
 * @returns {import("./types/unified_session").FirewallAgentRuntimeOutcomeData | undefined}
 */
function normalizeAgentRuntimeOutcome(record) {
  if (!record || typeof record !== "object" || Array.isArray(record)) return undefined;
  if (record.schemaVersion !== 1) return undefined;
  if (typeof record.invocationId !== "string" || !AGENT_RUNTIME_INVOCATION_ID_PATTERN.test(record.invocationId)) return undefined;
  const outcome = record.outcome;
  if (outcome !== "exited" && outcome !== "timed_out" && outcome !== "cancelled") return undefined;
  if (typeof record.exitCode !== "number" || !Number.isInteger(record.exitCode) || record.exitCode < 0 || record.exitCode > 255) return undefined;
  if (record.agentTimeoutMinutes !== undefined && (typeof record.agentTimeoutMinutes !== "number" || !Number.isFinite(record.agentTimeoutMinutes) || record.agentTimeoutMinutes <= 0)) return undefined;
  if (typeof record.recordedAt !== "string" || !AGENT_RUNTIME_RECORDED_AT_PATTERN.test(record.recordedAt) || !Number.isFinite(Date.parse(record.recordedAt))) return undefined;
  return {
    schemaVersion: 1,
    invocationId: record.invocationId,
    outcome,
    exitCode: record.exitCode,
    ...(record.agentTimeoutMinutes !== undefined ? { agentTimeoutMinutes: record.agentTimeoutMinutes } : {}),
    recordedAt: record.recordedAt,
  };
}

/**
 * Read a bounded regular file without following symlinks along any path segment
 * beneath `rootDir`. Returns `undefined` when the path does not exist, or `null`
 * when a symlink, non-regular file, or read error makes the path untrusted.
 * @param {string} rootDir
 * @param {string} relativePath
 * @returns {string | null | undefined}
 */
function readProtectedRegularFile(rootDir, relativePath) {
  let current = rootDir;
  try {
    const rootStat = fs.lstatSync(current);
    if (rootStat.isSymbolicLink() || !rootStat.isDirectory()) return null;
  } catch (error) {
    if (error && typeof error === "object" && "code" in error && error.code === "ENOENT") return undefined;
    return null;
  }
  const parts = relativePath.split("/");
  for (let i = 0; i < parts.length; i++) {
    current = path.join(current, parts[i]);
    let stat;
    try {
      stat = fs.lstatSync(current);
    } catch (error) {
      if (error && typeof error === "object" && "code" in error && error.code === "ENOENT") return undefined;
      return null;
    }
    if (stat.isSymbolicLink()) return null;
    if (i < parts.length - 1 ? !stat.isDirectory() : !stat.isFile()) return null;
  }
  return readBoundedRegularFile(current, MAX_AGENT_RUNTIME_OUTCOME_BYTES);
}

/**
 * Read AWF's protected host-owned agent runtime termination outcome from
 * agent-masked firewall directories (`logs` > `audit` precedence). Fails closed
 * on symlinks, malformed records, or invocation-ID mismatches.
 * @param {string} rootDir
 * @param {{ expectedInvocationId?: string }} [options]
 * @returns {import("./types/unified_session").FirewallAgentRuntimeOutcomeData | null}
 */
function readProtectedAgentRuntimeOutcome(rootDir, options = {}) {
  for (const relativePath of PROTECTED_AGENT_RUNTIME_OUTCOME_PATHS) {
    const content = readProtectedRegularFile(rootDir, relativePath);
    if (content === undefined) continue;
    if (content === null) return null;
    let parsed;
    try {
      parsed = JSON.parse(content);
    } catch {
      return null;
    }
    const normalized = normalizeAgentRuntimeOutcome(parsed);
    if (!normalized) return null;
    if (options.expectedInvocationId !== undefined && (typeof options.expectedInvocationId !== "string" || !options.expectedInvocationId || normalized.invocationId !== options.expectedInvocationId)) {
      return null;
    }
    return normalized;
  }
  return null;
}

module.exports = {
  ADAPTIVE_ROUTING_ROLES,
  ADAPTIVE_ROUTING_REASONS,
  PROTECTED_RECEIPT_PATHS: protectedPaths("adaptive-selection.jsonl"),
  PROTECTED_MODEL_ROUTING_LOG_PATHS: protectedPaths("model-routing.jsonl"),
  PROTECTED_TOKEN_USAGE_PATHS: Object.freeze([PROXY_TOKEN_USAGE_PATH, AUDIT_TOKEN_USAGE_PATH]),
  PROTECTED_AGENT_RUNTIME_OUTCOME_PATHS,
  AGENT_RUNTIME_INVOCATION_ID_PATTERN,
  // Artifact lookup retains the legacy candidate and its original precedence.
  TOKEN_USAGE_ARTIFACT_PATHS: Object.freeze([PROXY_TOKEN_USAGE_PATH, "sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl", AUDIT_TOKEN_USAGE_PATH]),
  isProtectedFirewallPath,
  warningAffectsFirewallPaths,
  normalizeAgentRuntimeOutcome,
  readProtectedAgentRuntimeOutcome,
};
