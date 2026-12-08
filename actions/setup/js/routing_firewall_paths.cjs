// @ts-check
"use strict";

// AWF masks these directories; the legacy sandbox/firewall-audit-logs sibling is agent-writable.
/** @param {string} file */
const protectedPaths = file => Object.freeze([`sandbox/firewall/logs/api-proxy-logs/${file}`, `sandbox/firewall/audit/api-proxy-logs/${file}`]);

module.exports = {
  PROTECTED_RECEIPT_PATHS: protectedPaths("adaptive-selection.jsonl"),
  PROTECTED_MODEL_ROUTING_LOG_PATHS: protectedPaths("model-routing.jsonl"),
  PROTECTED_TOKEN_USAGE_PATHS: protectedPaths("token-usage.jsonl"),
};
