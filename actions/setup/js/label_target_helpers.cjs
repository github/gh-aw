// @ts-check
/// <reference types="@actions/github-script" />

/**
 * Shared target selection for the label handlers (add_labels, remove_labels, replace_label).
 * The configured target decides which issue or pull request is mutated:
 * - "*": the first populated alias in ISSUE_TARGET_ALIASES, falling back to the triggering item
 * - "triggering": the item that triggered the workflow
 * - a number: that fixed item number
 */

const { resolveSafeOutputIssueTarget, ISSUE_TARGET_ALIASES } = require("./temporary_id.cjs");
const { resolveTarget } = require("./safe_output_helpers.cjs");
const { resolveInvocationContext } = require("./invocation_context_helpers.cjs");

/**
 * @typedef {{success: true, number: number, contextType: string}} LabelTargetSelection
 * @typedef {{success: false, error: string, deferred?: boolean, skipped?: boolean, reason?: string, shouldFail?: boolean}} LabelTargetFailure
 */

/**
 * Select the issue or pull request that a label handler mutates.
 *
 * On failure the returned object is the handler result to report unchanged, including
 * `deferred` for unresolved temporary IDs (so the manager can wait for their producer) and
 * `skipped` for triggering contexts that do not apply.
 *
 * @param {Object} options
 * @param {string} options.target - Configured target: "*", "triggering", or a fixed item number
 * @param {Object} options.message - The label safe-output message
 * @param {any} options.context - GitHub Actions context
 * @param {Object|null|undefined} options.resolvedTemporaryIds - Resolved temporary IDs
 * @param {{owner: string, repo: string}} options.repoParts - Parsed target repository
 * @param {string} options.handlerType - Handler name for log messages and errors
 * @returns {LabelTargetSelection | LabelTargetFailure}
 */
function resolveLabelTarget({ target, message, context, resolvedTemporaryIds, repoParts, handlerType }) {
  let itemNumber;
  let contextType;

  if (target === "*") {
    const effectiveContext = resolveInvocationContext(context);
    const triggeringItemNumber = effectiveContext.eventPayload?.issue?.number ?? effectiveContext.eventPayload?.pull_request?.number;
    const targetResult = resolveSafeOutputIssueTarget({ message, resolvedTemporaryIds, repoParts, handlerType, aliases: ISSUE_TARGET_ALIASES });
    if (!targetResult.success) return targetResult;
    itemNumber = targetResult.number ?? triggeringItemNumber;
    contextType = effectiveContext.eventPayload?.pull_request ? "pull request" : "issue";
  } else if (target === "triggering") {
    const targetResult = resolveTarget({ targetConfig: target, item: message, context, itemType: handlerType, supportsPR: true });
    if (!targetResult.success) {
      if (targetResult.shouldFail === false) {
        core.warning(targetResult.error);
        return { success: false, skipped: true, reason: targetResult.error, error: targetResult.error };
      }
      return targetResult;
    }
    itemNumber = targetResult.number;
    contextType = targetResult.contextType;
  } else {
    const effectiveContext = resolveInvocationContext(context);
    itemNumber = Number(target);
    contextType = effectiveContext.eventPayload?.pull_request ? "pull request" : "issue";
  }

  itemNumber = Number(itemNumber);
  if (!Number.isInteger(itemNumber) || itemNumber <= 0) {
    const error = target !== "*" && target !== "triggering" ? "Invalid issue/PR number" : "No issue/PR number available";
    core.warning(error);
    return { success: false, error };
  }

  return { success: true, number: itemNumber, contextType };
}

module.exports = { resolveLabelTarget };
