// @ts-check

// Allowlisted, bounded projection of the triggering GitHub event. Free-form
// bodies, titles, inputs and the raw payload are never retained.

const MAX_STRING_BYTES = 256;
const MAX_LIST_ITEMS = 100;

/** @param {unknown} value @returns {string | undefined} */
function boundedString(value) {
  return typeof value === "string" && value.length > 0 && Buffer.byteLength(value, "utf8") <= MAX_STRING_BYTES && !/[\x00-\x1f\x7f]/.test(value) ? value : undefined;
}

/** @param {unknown} value @returns {number | undefined} */
function positiveInteger(value) {
  return typeof value === "number" && Number.isSafeInteger(value) && value > 0 ? value : undefined;
}

/** @param {unknown} value @returns {string | undefined} */
function sha(value) {
  return typeof value === "string" && /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/.test(value) ? value : undefined;
}

/** @param {unknown} value @returns {string | undefined} */
function httpUrl(value) {
  const text = boundedString(value);
  if (!text) return undefined;
  try {
    const url = new URL(text);
    if ((url.protocol !== "https:" && url.protocol !== "http:") || url.username || url.password || url.search) return undefined;
    return text;
  } catch {
    return undefined;
  }
}

/** @param {Record<string, unknown>} target @param {string} key @param {unknown} value */
function set(target, key, value) {
  if (value !== undefined) target[key] = value;
}

/** @param {unknown} value @returns {value is Record<string, any>} */
function isRecord(value) {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

/**
 * @param {unknown} source
 * @param {Record<string, (value: unknown) => unknown>} fields
 * @returns {Record<string, unknown> | undefined}
 */
function pick(source, fields) {
  if (!isRecord(source)) return undefined;
  /** @type {Record<string, unknown>} */
  const result = {};
  for (const [key, validate] of Object.entries(fields)) set(result, key, validate(source[key]));
  return Object.keys(result).length ? result : undefined;
}

/** @param {unknown} value @returns {string | undefined} */
function identifier(value) {
  return typeof value === "string" && /^[A-Za-z_][A-Za-z0-9_.-]{0,99}$/.test(value) ? value : undefined;
}

/** @param {unknown} value @returns {string | undefined} */
function numericString(value) {
  if (typeof value === "number") return positiveInteger(value) === undefined ? undefined : String(value);
  return typeof value === "string" && /^[1-9]\d{0,19}$/.test(value) ? value : undefined;
}

/** @param {unknown} value @returns {string | undefined} */
function nonEmptyBoundedString(value) {
  return typeof value === "string" && value.trim() ? boundedString(value) : undefined;
}

/**
 * @template T
 * @param {unknown} value
 * @param {(item: unknown) => T | undefined} project
 * @returns {T[] | undefined}
 */
function boundedList(value, project) {
  if (!Array.isArray(value)) return undefined;
  const result = [];
  const seen = new Set();
  for (const item of value) {
    const projected = project(item);
    if (projected === undefined) continue;
    const key = JSON.stringify(projected);
    if (seen.has(key)) continue;
    seen.add(key);
    result.push(projected);
    if (result.length === MAX_LIST_ITEMS) break;
  }
  return result.length ? result : undefined;
}

const ITEM_FIELDS = { number: positiveInteger, url: httpUrl };
const PULL_REQUEST_FIELDS = { ...ITEM_FIELDS, headSha: sha, headRef: boundedString, baseRef: boundedString };
const COMMENT_FIELDS = { id: positiveInteger, url: httpUrl };
const WORKFLOW_RUN_FIELDS = { id: positiveInteger, conclusion: boundedString, event: boundedString, headSha: sha };
// Caller-supplied claims relayed through aw_context, not authenticated identity.
const CALLER_METADATA_FIELDS = {
  eventType: nonEmptyBoundedString,
  originEvent: nonEmptyBoundedString,
  repo: nonEmptyBoundedString,
  runId: numericString,
  workflowId: nonEmptyBoundedString,
  itemType: nonEmptyBoundedString,
  itemNumber: nonEmptyBoundedString,
  commentId: numericString,
  actor: nonEmptyBoundedString,
};
const WEBHOOK_ITEM_FIELDS = { itemType: nonEmptyBoundedString, itemNumber: nonEmptyBoundedString, repo: nonEmptyBoundedString, source: httpUrl, url: httpUrl };

/** @param {unknown} value @returns {Record<string, unknown> | undefined} */
function sanitizeDispatch(value) {
  if (!isRecord(value)) return undefined;
  /** @type {Record<string, unknown>} */
  const result = {};
  set(result, "eventType", boundedString(value.eventType));
  const inputs = boundedList(Array.isArray(value.inputs) ? value.inputs.filter(key => identifier(key) && key !== "aw_context").sort() : value.inputs, identifier);
  set(result, "inputs", inputs);
  if (value.awContext === true) result.awContext = true;
  return Object.keys(result).length ? result : undefined;
}

/** @param {unknown} value @returns {Record<string, unknown> | undefined} */
function sanitizeWebhook(value) {
  if (!isRecord(value)) return undefined;
  /** @type {Record<string, unknown>} */
  const result = {};
  set(result, "event", identifier(value.event));
  set(result, "deliveryIds", boundedList(value.deliveryIds, nonEmptyBoundedString));
  set(
    result,
    "items",
    boundedList(value.items, item => pick(item, WEBHOOK_ITEM_FIELDS))
  );
  return result.event ? result : undefined;
}

/**
 * Validate an already-projected GitHub event object, dropping unknown or invalid fields.
 * @param {unknown} value
 * @returns {Record<string, unknown> | undefined}
 */
function sanitizeGithubEventInfo(value) {
  if (!isRecord(value)) return undefined;
  /** @type {Record<string, unknown>} */
  const result = {};
  for (const key of ["name", "action", "sender", "schedule"]) set(result, key, boundedString(value[key]));
  set(result, "issue", pick(value.issue, ITEM_FIELDS));
  set(result, "pullRequest", pick(value.pullRequest, PULL_REQUEST_FIELDS));
  set(result, "discussion", pick(value.discussion, ITEM_FIELDS));
  set(result, "comment", pick(value.comment, COMMENT_FIELDS));
  set(result, "review", pick(value.review, COMMENT_FIELDS));
  set(result, "workflowRun", pick(value.workflowRun, WORKFLOW_RUN_FIELDS));
  set(result, "release", pick(value.release, { tagName: boundedString }));
  set(result, "before", sha(value.before));
  set(result, "after", sha(value.after));
  set(result, "dispatch", sanitizeDispatch(value.dispatch));
  set(result, "callerMetadata", pick(value.callerMetadata, CALLER_METADATA_FIELDS));
  set(result, "webhook", sanitizeWebhook(value.webhook));
  return Object.keys(result).length ? result : undefined;
}

/**
 * @param {unknown} eventName
 * @param {Record<string, any>} event
 * @param {Record<string, any> | undefined} invocationInputs
 * @returns {Record<string, unknown> | undefined}
 */
function projectDispatch(eventName, event, invocationInputs) {
  if (invocationInputs) {
    return {
      eventType: eventName === "repository_dispatch" ? event.action : undefined,
      inputs: Object.keys(invocationInputs)
        .filter(key => key !== "aw_context")
        .sort(),
      awContext: invocationInputs.aw_context != null && invocationInputs.aw_context !== "",
    };
  }
  if (eventName === "repository_dispatch") {
    const clientPayload = isRecord(event.client_payload) ? event.client_payload : {};
    return {
      eventType: event.action,
      inputs: Object.keys(clientPayload)
        .filter(key => key !== "aw_context")
        .sort(),
      awContext: clientPayload.aw_context != null,
    };
  }
  if (isRecord(event.inputs)) {
    return {
      inputs: Object.keys(event.inputs)
        .filter(key => key !== "aw_context")
        .sort(),
      awContext: event.inputs.aw_context != null && event.inputs.aw_context !== "",
    };
  }
  return undefined;
}

/**
 * Project the triggering event and shape-validated inbound aw_context into
 * identifiers only. Caller metadata remains an untrusted claim; raw aw_context
 * and webhook delivery payloads never survive.
 * @param {unknown} eventName
 * @param {unknown} payload
 * @param {unknown} [awContext] aw_context checked for an allowed shape by the caller
 * @param {Record<string, any>} [invocationInputs] immediate reusable-workflow inputs
 * @returns {Record<string, unknown> | undefined}
 */
function projectGithubEvent(eventName, payload, awContext, invocationInputs) {
  const event = isRecord(payload) ? payload : {};
  const context = isRecord(awContext) ? awContext : undefined;
  const webhook = context && isRecord(context.webhook) ? context.webhook : undefined;
  const pr = event.pull_request;
  return sanitizeGithubEventInfo({
    name: eventName,
    action: event.action,
    sender: event.sender?.login,
    schedule: event.schedule,
    issue: isRecord(event.issue) ? { number: event.issue.number, url: event.issue.html_url } : undefined,
    pullRequest: isRecord(pr) ? { number: pr.number, url: pr.html_url, headSha: pr.head?.sha, headRef: pr.head?.ref, baseRef: pr.base?.ref } : undefined,
    discussion: isRecord(event.discussion) ? { number: event.discussion.number, url: event.discussion.html_url } : undefined,
    comment: isRecord(event.comment) ? { id: event.comment.id, url: event.comment.html_url } : undefined,
    review: isRecord(event.review) ? { id: event.review.id, url: event.review.html_url } : undefined,
    workflowRun: isRecord(event.workflow_run) ? { id: event.workflow_run.id, conclusion: event.workflow_run.conclusion, event: event.workflow_run.event, headSha: event.workflow_run.head_sha } : undefined,
    release: isRecord(event.release) ? { tagName: event.release.tag_name } : undefined,
    before: event.before,
    after: event.after,
    dispatch: projectDispatch(eventName, event, invocationInputs),
    callerMetadata: context
      ? {
          eventType: context.event_type,
          originEvent: context.origin_event,
          repo: context.repo,
          runId: context.run_id,
          workflowId: context.workflow_id,
          itemType: context.item_type,
          itemNumber: context.item_number,
          commentId: context.comment_id,
          actor: context.actor,
        }
      : undefined,
    webhook: webhook
      ? {
          event: webhook.event,
          deliveryIds: Array.isArray(webhook.deliveries) ? webhook.deliveries.map(delivery => delivery?.delivery_id) : undefined,
          items: Array.isArray(context?.items) ? context.items.map(item => (isRecord(item) ? { itemType: item.item_type, itemNumber: item.item_number, repo: item.repo, source: item.source, url: item.url } : undefined)) : undefined,
        }
      : undefined,
  });
}

module.exports = { projectGithubEvent, sanitizeGithubEventInfo };
