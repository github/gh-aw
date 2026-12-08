// @ts-check

/**
 * Standardized error codes for safe-outputs handlers.
 *
 * These codes provide machine-readable prefixes for error messages,
 * enabling structured logging, monitoring dashboards, and alerting rules.
 *
 * Usage:
 *   const { ERR_VALIDATION } = require("./error_codes.cjs");
 *   throw new Error(`${ERR_VALIDATION}: Missing required field: title`);
 *   core.setFailed(`${ERR_CONFIG}: GH_AW_PROMPT environment variable is not set`);
 *
 * Error code categories:
 *   ERR_VALIDATION  - Input validation failures (missing fields, invalid format, limits exceeded)
 *   ERR_PERMISSION  - Authorization and permission check failures
 *   ERR_API         - GitHub API call failures
 *   ERR_CONFIG      - Configuration errors (missing env vars, bad setup)
 *   ERR_NOT_FOUND   - Resource not found (issues, discussions, PRs)
 *   ERR_PARSE       - Parsing failures (JSON, NDJSON, log formats)
 *   ERR_SYSTEM      - System and I/O errors (file access, git operations)
 */

/** @type {string} Input validation failures */
const ERR_VALIDATION = "ERR_VALIDATION";

/** @type {string} Authorization and permission check failures */
const ERR_PERMISSION = "ERR_PERMISSION";

/** @type {string} GitHub API call failures */
const ERR_API = "ERR_API";

/** @type {string} Configuration errors (missing env vars, bad setup) */
const ERR_CONFIG = "ERR_CONFIG";

/** @type {string} Resource not found */
const ERR_NOT_FOUND = "ERR_NOT_FOUND";

/** @type {string} Parsing failures (JSON, NDJSON, log formats) */
const ERR_PARSE = "ERR_PARSE";

/** @type {string} System and I/O errors */
const ERR_SYSTEM = "ERR_SYSTEM";

/** @type {string} Admission failures (diagnostics must not expose remote details) */
const ERR_ADMISSION = "ERR_ADMISSION";

/** @type {string} Compiled workflows missing required execution provenance */
const ERR_COMPILED_WORKFLOW_PROVENANCE_REQUIRED = "ERR_COMPILED_WORKFLOW_PROVENANCE_REQUIRED";

/** @type {string} Blocked compile-agentic versions */
const ERR_COMPILE_AGENTIC_VERSION_BLOCKED = "ERR_COMPILE_AGENTIC_VERSION_BLOCKED";

/** @type {string} Outdated compile-agentic versions */
const ERR_COMPILE_AGENTIC_VERSION_OUTDATED = "ERR_COMPILE_AGENTIC_VERSION_OUTDATED";

/** @type {string} Invalid grader session input */
const ERR_GRADER_SESSION_INVALID = "ERR_GRADER_SESSION_INVALID";

/** @type {string} Model pin checks missing required reflection input */
const ERR_MODEL_PIN_REFLECT_REQUIRED = "ERR_MODEL_PIN_REFLECT_REQUIRED";

/** @type {string} Work-queue Claim scope validation failures */
const ERR_WORK_QUEUE_CLAIM_SCOPE = "ERR_WORK_QUEUE_CLAIM_SCOPE";

/** @type {string} Safe-output tool deep-copy failures */
const ERR_SAFE_OUTPUT_TOOL_COPY_FAILED = "ERR_SAFE_OUTPUT_TOOL_COPY_FAILED";

/** @type {string} Safe-output MCP gateway configuration failures */
const ERR_SAFE_OUTPUTS_GATEWAY_CONFIG = "ERR_SAFE_OUTPUTS_GATEWAY_CONFIG";

/** @type {string} Safe output validation/input errors (legacy numeric taxonomy) */
const SAFE_OUTPUT_E001 = "E001";

/** @type {string} Safe output limit violations (legacy numeric taxonomy) */
const SAFE_OUTPUT_E002 = "E002";

/** @type {string} Safe output API/operation guard failures (legacy numeric taxonomy) */
const SAFE_OUTPUT_E007 = "E007";

/** @type {string} Safe output lock file frontmatter hash mismatch (legacy numeric taxonomy) */
const SAFE_OUTPUT_E009 = "E009";

/** @type {string} Safe output retry exhaustion due to rate limiting (legacy numeric taxonomy) */
const SAFE_OUTPUT_E010 = "E010";

/** @type {string} Safe output operation/runtime failures (legacy numeric taxonomy) */
const SAFE_OUTPUT_E099 = "E099";

/** @type {string} Named code for lock file frontmatter hash mismatch */
const CONFIG_HASH_MISMATCH = "CONFIG_HASH_MISMATCH";

/** @type {string} Named code for rate limit retry exhaustion */
const RATE_LIMIT_EXCEEDED = "RATE_LIMIT_EXCEEDED";

const SAFE_OUTPUT_CONTRACT = Object.freeze({
  FILE_PROTECTION: "contract_file_protection",
  PATCH_SIZE: "contract_patch_size",
  PATCH_FILES: "contract_patch_files",
  EMPTY_PATCH: "contract_empty_patch",
  TARGET_REPO: "contract_target_repo",
  TARGET_BRANCH: "contract_target_branch",
});

/** @type {Set<string>} */
const safeOutputContractCodes = new Set(Object.values(SAFE_OUTPUT_CONTRACT));

/** @param {unknown} code @returns {code is string} */
function isSafeOutputContractError(code) {
  return typeof code === "string" && safeOutputContractCodes.has(code);
}

/**
 * Named code for handler results that are skipped because a policy-driven
 * file-protection check (allowed-files allowlist or protected-files policy) denied
 * the operation. Used by push_to_pull_request_branch.cjs and approve_workflow_run.cjs
 * so that these declines are surfaced consistently as skips, not hard failures.
 */
const POLICY_FILE_PROTECTION_DENIED_REASON_CODE = "POLICY_FILE_PROTECTION_DENIED";

module.exports = {
  ERR_VALIDATION,
  ERR_PERMISSION,
  ERR_API,
  ERR_CONFIG,
  ERR_NOT_FOUND,
  ERR_PARSE,
  ERR_SYSTEM,
  ERR_ADMISSION,
  ERR_COMPILED_WORKFLOW_PROVENANCE_REQUIRED,
  ERR_COMPILE_AGENTIC_VERSION_BLOCKED,
  ERR_COMPILE_AGENTIC_VERSION_OUTDATED,
  ERR_GRADER_SESSION_INVALID,
  ERR_MODEL_PIN_REFLECT_REQUIRED,
  ERR_WORK_QUEUE_CLAIM_SCOPE,
  ERR_SAFE_OUTPUT_TOOL_COPY_FAILED,
  ERR_SAFE_OUTPUTS_GATEWAY_CONFIG,
  SAFE_OUTPUT_E001,
  SAFE_OUTPUT_E002,
  SAFE_OUTPUT_E007,
  SAFE_OUTPUT_E009,
  SAFE_OUTPUT_E010,
  SAFE_OUTPUT_E099,
  CONFIG_HASH_MISMATCH,
  RATE_LIMIT_EXCEEDED,
  SAFE_OUTPUT_CONTRACT,
  isSafeOutputContractError,
  POLICY_FILE_PROTECTION_DENIED_REASON_CODE,
};
