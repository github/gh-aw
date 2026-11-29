// @ts-check

const STEERING_ISSUE_TITLE_PREFIX = "[WIP] ";
const WIP_SUFFIX = ": work in progress";
const MAX_ISSUE_TITLE_LENGTH = 256;
const MAX_STEERING_WORKFLOW_NAME_LENGTH = MAX_ISSUE_TITLE_LENGTH - STEERING_ISSUE_TITLE_PREFIX.length - WIP_SUFFIX.length;

/** @param {string} sanitizedWorkflowName */
function buildWipSteeringIssueTitle(sanitizedWorkflowName) {
  const name = sanitizedWorkflowName.replace(/[\uD800-\uDBFF]$/, "");
  return `${STEERING_ISSUE_TITLE_PREFIX}${name || "Agentic workflow"}${WIP_SUFFIX}`;
}

/**
 * Replace only the generated WIP markers, preserving the rest of the current title.
 * @param {string} title
 * @param {"completed" | "failed" | "cancelled"} status
 * @returns {string | undefined}
 */
function getClosedSteeringIssueTitle(title, status) {
  if (!title.startsWith(STEERING_ISSUE_TITLE_PREFIX)) {
    return undefined;
  }

  const suffix = `: ${status}`;
  const name = title.slice(STEERING_ISSUE_TITLE_PREFIX.length, title.endsWith(WIP_SUFFIX) ? -WIP_SUFFIX.length : undefined).trim();
  return `${
    name
      .slice(0, MAX_ISSUE_TITLE_LENGTH - suffix.length)
      .replace(/[\uD800-\uDBFF]$/, "")
      .trimEnd() || "Agentic workflow"
  }${suffix}`;
}

module.exports = {
  STEERING_ISSUE_TITLE_PREFIX,
  MAX_STEERING_WORKFLOW_NAME_LENGTH,
  buildWipSteeringIssueTitle,
  getClosedSteeringIssueTitle,
};
