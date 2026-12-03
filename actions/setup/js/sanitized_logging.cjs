// @ts-check
/// <reference types="@actions/github-script" />

/**
 * Sanitized Logging Helpers
 *
 * The runner recognizes modern "::" commands after leading whitespace and
 * legacy "##[" commands anywhere in a line. Neutralize both when logging
 * untrusted text, without changing the source text or intentional commands.
 */

/**
 * Neutralizes GitHub Actions workflow command prefixes in log text.
 * @param {string} message - The message to neutralize
 * @returns {string} The neutralized message
 */
function neutralizeWorkflowCommands(message) {
  if (typeof message !== "string") {
    return message;
  }

  return message.replace(/^([\p{Zs}\t\v\f\u0085]*)::/gmu, "$1: :").replaceAll("##[", "##\\[");
}

/**
 * Safe wrapper for core.info that neutralizes workflow commands
 * @param {string} message - The message to log
 */
function safeInfo(message) {
  core.info(neutralizeWorkflowCommands(message));
}

/**
 * Safe wrapper for core.debug that neutralizes workflow commands
 * @param {string} message - The message to log
 */
function safeDebug(message) {
  core.debug(neutralizeWorkflowCommands(message));
}

/**
 * Safe wrapper for core.warning that neutralizes workflow commands
 * @param {string} message - The message to log
 */
function safeWarning(message) {
  core.warning(neutralizeWorkflowCommands(message));
}

/**
 * Safe wrapper for core.error that neutralizes workflow commands
 * @param {string} message - The message to log
 */
function safeError(message) {
  core.error(neutralizeWorkflowCommands(message));
}

module.exports = {
  neutralizeWorkflowCommands,
  safeInfo,
  safeDebug,
  safeWarning,
  safeError,
};
