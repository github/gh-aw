// @ts-check
/// <reference types="@actions/github-script" />

/**
 * Shared context helper functions for update workflows (issues, pull requests, etc.)
 *
 * This module provides reusable functions for determining if we're in a valid
 * context for updating a specific entity type and extracting entity numbers
 * from GitHub event payloads.
 *
 * @module update_context_helpers
 */

/**
 * Check if the current context is a valid issue context
 * @param {string} eventName - GitHub event name
 * @param {any} _payload - GitHub event payload (unused but kept for interface consistency)
 * @returns {boolean} Whether context is valid for issue updates
 */
function isIssueContext(eventName, _payload) {
  return eventName === "issues" || eventName === "issue_comment";
}

/**
 * Get issue number from the context payload
 * @param {any} payload - GitHub event payload
 * @returns {number|undefined} Issue number or undefined
 */
function getIssueNumber(payload) {
  return payload?.issue?.number;
}

/** Event names that are always considered pull request context */
const PR_EVENTS = ["pull_request", "pull_request_review", "pull_request_review_comment", "pull_request_target"];

/**
 * Check if the current context is a valid pull request context
 * @param {string} eventName - GitHub event name
 * @param {any} payload - GitHub event payload
 * @returns {boolean} Whether context is valid for PR updates
 */
function isPRContext(eventName, payload) {
  return PR_EVENTS.includes(eventName) || (eventName === "issue_comment" && payload?.issue?.pull_request != null);
}

/**
 * Get pull request number from the context payload
 * @param {any} payload - GitHub event payload
 * @returns {number|undefined} PR number or undefined
 */
function getPRNumber(payload) {
  if (payload?.pull_request) {
    return payload.pull_request.number;
  }
  // For issue_comment events on PRs, the PR number is in issue.number
  if (payload?.issue?.pull_request) {
    return payload.issue.number;
  }
  return undefined;
}

/**
 * Check if the current context is a valid discussion context
 * @param {string} eventName - GitHub event name
 * @param {any} _payload - GitHub event payload (unused but kept for interface consistency)
 * @returns {boolean} Whether context is valid for discussion updates
 */
function isDiscussionContext(eventName, _payload) {
  return eventName === "discussion" || eventName === "discussion_comment";
}

/**
 * Get discussion number from the context payload
 * @param {any} payload - GitHub event payload
 * @returns {number|undefined} Discussion number or undefined
 */
function getDiscussionNumber(payload) {
  return payload?.discussion?.number;
}

/**
 * Resolve a discussion target using the configured selector.
 * @param {any} item
 * @param {string} target
 * @param {any} context
 * @param {any} resolvedTemporaryIds
 * @returns {{success: true, number: number} | {success: false, error: string}}
 */
function resolveDiscussionTarget(item, target, context, resolvedTemporaryIds) {
  if (target === "*") {
    if (item.discussion_number === undefined) return { success: false, error: 'Target is "*" but no discussion_number specified' };
    const resolution = require("./temporary_id.cjs").resolveNumberFromTemporaryId(item.discussion_number, resolvedTemporaryIds);
    if (resolution.errorMessage || resolution.resolved === null) return { success: false, error: resolution.errorMessage ?? "Failed to resolve discussion number" };
    if (resolution.wasTemporaryId) core.info(`Resolved temporary ID '${item.discussion_number}' to discussion #${resolution.resolved}`);
    return { success: true, number: resolution.resolved };
  }
  if (target !== "triggering") {
    const number = parseInt(target, 10);
    return Number.isNaN(number) || number <= 0 ? { success: false, error: `Invalid discussion number in target: ${target}` } : { success: true, number };
  }
  const state = require("./safe_output_execution.cjs").currentSafeOutputInvocation();
  if (state?.discussionTarget) return state.discussionTarget;
  const invocation = require("./invocation_context_helpers.cjs").resolveInvocationContext(context);
  if (!isDiscussionContext(invocation.eventName, invocation.eventPayload)) return { success: false, error: "Not in discussion context" };
  const number = getDiscussionNumber(invocation.eventPayload);
  return number ? { success: true, number } : { success: false, error: "No discussion number available" };
}

module.exports = {
  isIssueContext,
  getIssueNumber,
  isPRContext,
  getPRNumber,
  isDiscussionContext,
  getDiscussionNumber,
  resolveDiscussionTarget,
};
