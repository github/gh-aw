// @ts-check
"use strict";

// Trust depends on AWF masking both parent directories inside the agent runtime
// (see src/sensitive-paths.ts in AWF v0.29.24). The legacy sibling is agent-writable.
const PROTECTED_PROXY_LOG_DIR = "sandbox/firewall/logs/api-proxy-logs";
const PROTECTED_AUDIT_LOG_DIR = "sandbox/firewall/audit/api-proxy-logs";

/** @param {string} file */
const protectedPaths = file => Object.freeze([`${PROTECTED_PROXY_LOG_DIR}/${file}`, `${PROTECTED_AUDIT_LOG_DIR}/${file}`]);

const PROXY_TOKEN_USAGE_PATH = `${PROTECTED_PROXY_LOG_DIR}/token-usage.jsonl`;
const AUDIT_TOKEN_USAGE_PATH = `${PROTECTED_AUDIT_LOG_DIR}/token-usage.jsonl`;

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

module.exports = {
  PROTECTED_RECEIPT_PATHS: protectedPaths("adaptive-selection.jsonl"),
  PROTECTED_MODEL_ROUTING_LOG_PATHS: protectedPaths("model-routing.jsonl"),
  PROTECTED_TOKEN_USAGE_PATHS: Object.freeze([PROXY_TOKEN_USAGE_PATH, AUDIT_TOKEN_USAGE_PATH]),
  // Artifact lookup retains the legacy candidate and its original precedence.
  TOKEN_USAGE_ARTIFACT_PATHS: Object.freeze([PROXY_TOKEN_USAGE_PATH, "sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl", AUDIT_TOKEN_USAGE_PATH]),
  isProtectedFirewallPath,
  warningAffectsFirewallPaths,
};
