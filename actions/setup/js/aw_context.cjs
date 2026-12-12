// @ts-check
/// <reference types="@actions/github-script" />

const { readExperimentAssignments } = require("./experiment_helpers.cjs");
const { normalizeWebhookContext } = require("./webhook_context.cjs");

/**
 * Resolves the item type, item number, and comment id from the GitHub Actions
 * event payload, covering issues, pull requests, discussions, check runs,
 * check suites, PR reviews, and comment variants.
 *
 * | Event family                              | item_type     | item_number              | comment_id              |
 * |-------------------------------------------|---------------|--------------------------|-------------------------|
 * | issues, issue_comment (on issue)          | issue         | payload.issue.number     | payload.comment.id      |
 * | issue_comment (on PR), pull_request,      | pull_request  | payload.pull_request.    | payload.review.id or    |
 * | pull_request_review, pull_request_review_ |               | number or                | payload.comment.id      |
 * | comment                                   |               | payload.issue.number     |                         |
 * | discussion, discussion_comment            | discussion    | payload.discussion.      | payload.comment.id      |
 * |                                           |               | number                   |                         |
 * | check_run                                 | check_run     | payload.check_run.id     |                         |
 * | check_suite                               | check_suite   | payload.check_suite.id   |                         |
 * | push, workflow_dispatch, …                | (empty)       | (empty)                  |                         |
 *
 * Note: for `issue_comment` events GitHub places the PR data in `payload.issue`
 * with a `payload.issue.pull_request` marker.  Those events are classified as
 * `pull_request` rather than `issue`.
 *
 * @param {any} payload - GitHub Actions context.payload
 * @returns {{ item_type: string, item_number: string, comment_id: string, comment_node_id: string }}
 *   comment_node_id is only populated for discussion/discussion_comment events where
 *   payload.comment.node_id is present (GraphQL node ID needed for reply threading).
 *   It is intentionally empty for all other event types (issues, PRs, checks).
 */
function resolveItemContext(payload) {
  if (payload?.issue != null) {
    // GitHub sends `issue_comment` events for PR comments with the PR data in
    // `payload.issue` and a `payload.issue.pull_request` marker.  Detect this
    // case and classify as pull_request so callers get the correct item type.
    if (payload.issue.pull_request != null) {
      return {
        item_type: "pull_request",
        item_number: payload.issue.number != null ? String(payload.issue.number) : "",
        comment_id: payload.comment?.id != null ? String(payload.comment.id) : "",
        comment_node_id: "",
      };
    }
    return {
      item_type: "issue",
      item_number: payload.issue.number != null ? String(payload.issue.number) : "",
      comment_id: payload.comment?.id != null ? String(payload.comment.id) : "",
      comment_node_id: "",
    };
  }
  if (payload?.pull_request != null) {
    return {
      item_type: "pull_request",
      item_number: payload.pull_request.number != null ? String(payload.pull_request.number) : "",
      // pull_request_review events carry a review object; pull_request_review_comment
      // events carry a comment object.  Both are reported as comment_id.
      comment_id: payload.comment?.id != null ? String(payload.comment.id) : payload.review?.id != null ? String(payload.review.id) : "",
      comment_node_id: "",
    };
  }
  if (payload?.discussion != null) {
    return {
      item_type: "discussion",
      item_number: payload.discussion.number != null ? String(payload.discussion.number) : "",
      comment_id: payload.comment?.id != null ? String(payload.comment.id) : "",
      // comment_node_id is the GraphQL node ID of the triggering discussion comment.
      // It can be used as reply_to_id in add_comment to thread responses under
      // the triggering comment when dispatching specialist workflows.
      comment_node_id: payload.comment?.node_id != null ? String(payload.comment.node_id) : "",
    };
  }
  if (payload?.check_run != null) {
    return {
      item_type: "check_run",
      item_number: payload.check_run.id != null ? String(payload.check_run.id) : "",
      comment_id: "",
      comment_node_id: "",
    };
  }
  if (payload?.check_suite != null) {
    return {
      item_type: "check_suite",
      item_number: payload.check_suite.id != null ? String(payload.check_suite.id) : "",
      comment_id: "",
      comment_node_id: "",
    };
  }
  return { item_type: "", item_number: "", comment_id: "", comment_node_id: "" };
}

/**
 * Builds a workflow-call identifier for the current workflow invocation.
 *
 * GitHub reusable workflows share the same run ID as their caller, so the
 * workflow ref is appended when available to distinguish parent and child
 * workflow invocations inside a single run.
 *
 * @param {string | number | null | undefined} runId
 * @param {string | number | null | undefined} runAttempt
 * @param {string | null | undefined} workflowRef
 * @returns {string}
 */
function buildWorkflowCallId(runId, runAttempt, workflowRef) {
  const normalizedRunId = String(runId ?? "").trim();
  if (!normalizedRunId) {
    return "";
  }

  const normalizedRunAttempt = String(runAttempt ?? "").trim() || "1";
  const normalizedWorkflowRef = typeof workflowRef === "string" ? workflowRef.trim() : "";
  const baseId = `${normalizedRunId}-${normalizedRunAttempt}`;

  return normalizedWorkflowRef ? `${baseId}:${normalizedWorkflowRef}` : baseId;
}

/**
 * @param {Record<string, unknown> | null | undefined} awContext
 * @returns {string}
 */
function readHopId(awContext) {
  const hopId = typeof awContext?.hop_id === "string" ? awContext.hop_id.trim() : "";
  return hopId || (typeof awContext?.workflow_call_id === "string" ? awContext.workflow_call_id.trim() : "");
}

/**
 * Inbound context describes the caller. Context already describing this hop
 * retains its recorded parent instead of creating a self-parent relationship.
 *
 * @param {Record<string, unknown> | null | undefined} awContext
 * @param {string} currentHopId
 * @returns {string}
 */
function resolveParentHopId(awContext, currentHopId) {
  const inheritedHopId = readHopId(awContext);
  const recordedParent = typeof awContext?.parent_hop_id === "string" ? awContext.parent_hop_id.trim() : "";
  const parentHopId = inheritedHopId && inheritedHopId !== currentHopId ? inheritedHopId : recordedParent;
  return parentHopId !== currentHopId ? parentHopId : "";
}

/**
 * @param {unknown} value
 * @returns {value is Record<string, unknown>}
 */
function isRecord(value) {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * Parse inbound aw_context from workflow inputs or repository_dispatch payload.
 *
 * Callers may deliver aw_context as a JSON string (workflow_call/workflow_dispatch)
 * or as a plain object (repository_dispatch client_payload).
 *
 * @param {unknown} raw
 * @returns {Record<string, unknown> | null}
 */
function parseInboundAwContext(raw) {
  if (raw == null) {
    return null;
  }
  if (typeof raw === "string") {
    const trimmed = raw.trim();
    if (!trimmed) {
      return null;
    }
    try {
      const parsed = JSON.parse(trimmed);
      if (isRecord(parsed)) {
        return parsed;
      }
    } catch {
      return null;
    }
    return null;
  }
  if (isRecord(raw)) {
    return raw;
  }
  return null;
}

/**
 * Resolve inbound aw_context from the current GitHub payload, if any.
 *
 * @param {any} payload
 * @returns {Record<string, unknown> | null}
 */
function readInboundAwContext(payload) {
  return parseInboundAwContext(payload?.inputs?.aw_context) || parseInboundAwContext(payload?.client_payload?.aw_context);
}

/**
 * The dispatched worker input `work_queue_assignment` is exactly `{"version":5,"dispatch_id":"d_…"}`;
 * the worker loads its Claims from the ledger by `dispatch_id`.
 * @returns {{version: 5, dispatch_id: string}}
 */
function parseWorkQueueAssignment(raw) {
  const { identity, parseStrictJSON } = require("./work_queue_codec.cjs");
  let value;
  try {
    value = typeof raw === "string" ? parseStrictJSON(raw) : raw;
    if (!isRecord(value) || Object.keys(value).length !== 2 || value.version !== 5 || !Object.hasOwn(value, "dispatch_id")) throw new Error("shape");
    identity(value.dispatch_id, "dispatch_id");
  } catch {
    throw new TypeError("work_queue_assignment_invalid");
  }
  // prettier-ignore
  return Object.freeze({ version: /** @type {const} */ (5), dispatch_id: /** @type {string} */ (value.dispatch_id) });
}

function readInboundWorkQueueAssignment(payload) {
  const { parseStrictJSON } = require("./work_queue_codec.cjs");
  const assignments = [];
  for (const source of [payload?.inputs, payload?.client_payload]) {
    if (!source) continue;
    if (!isRecord(source)) throw new TypeError("work queue input context must be an object");
    if (["work_queue_claim", "work_claim", "work_queue"].some(key => Object.hasOwn(source, key))) throw new TypeError("legacy scalar work queue assignments are unsupported");
    if (Object.hasOwn(source, "work_queue_assignment")) assignments.push(parseWorkQueueAssignment(source.work_queue_assignment));
    if (source.aw_context !== undefined && source.aw_context !== null && source.aw_context !== "") {
      const embeddedContext = typeof source.aw_context === "string" ? parseStrictJSON(source.aw_context) : source.aw_context;
      if (!isRecord(embeddedContext)) throw new TypeError("work queue input context must be an object");
      const embedded = readWorkQueueAssignment(embeddedContext);
      if (embedded) assignments.push(embedded);
    }
  }
  if (assignments.length > 1) throw new TypeError("work_queue_assignment must have exactly one source");
  return assignments[0] || null;
}

function resolveWorkQueueRuntime(payload, { role = process.env.GH_AW_WORK_QUEUE_ROLE, requireAssignment = false } = {}) {
  const assignment = readInboundWorkQueueAssignment(payload);
  if (role !== undefined && !["observer", "dispatcher", "worker"].includes(role)) throw new TypeError("work_queue_runtime_role_invalid");
  if (requireAssignment && role !== undefined && role !== "worker") throw new Error("work_queue_runtime_role_conflict");
  if (role === "observer" && assignment) throw new Error("work_queue_observer_assignment_forbidden");
  if (role === "dispatcher" && assignment) throw new Error("work_queue_runtime_role_conflict");
  const resolvedRole = role ?? (assignment || requireAssignment ? "worker" : "dispatcher");
  if (resolvedRole === "worker" && !assignment) throw new Error("work_queue_assignment_required");
  return { role: resolvedRole, assignment };
}

function readWorkQueueAssignment(awContext) {
  if (!awContext) return null;
  if (["work_queue", "work_claim", "work_queue_claim"].some(key => Object.hasOwn(awContext, key))) throw new TypeError("legacy scalar work queue assignments are unsupported");
  return Object.hasOwn(awContext, "work_queue_assignment") ? parseWorkQueueAssignment(awContext.work_queue_assignment) : null;
}

function normalizeWorkQueueContext(awContext, rawWorkQueueAssignment) {
  let assignment = readWorkQueueAssignment(awContext);
  if (rawWorkQueueAssignment !== undefined) {
    if (assignment) throw new TypeError("work_queue_assignment must have exactly one source");
    assignment = parseWorkQueueAssignment(rawWorkQueueAssignment);
  }
  return assignment ? { ...awContext, work_queue_assignment: assignment } : { ...awContext };
}

// Preserve pre-queue metadata normalization only for workflows without the
// compiler-managed queue. This data never supplies current Claim authority.
function normalizeLegacyWorkQueueContext(awContext, rawClaim) {
  const readAssignment = value => {
    const hasCurrent = Object.hasOwn(value, "work_queue");
    const hasLegacy = Object.hasOwn(value, "work_claim");
    if (hasCurrent && hasLegacy) throw new TypeError("aw_context cannot contain both work_queue and the legacy work_claim assignment");
    if (!hasCurrent && !hasLegacy) return null;
    const assignment = hasCurrent ? value.work_queue : value.work_claim;
    if (!isRecord(assignment) || Object.keys(assignment).length !== 3 || typeof assignment.work_id !== "string" || !assignment.work_id || typeof assignment.claim_id !== "string" || !assignment.claim_id || !isRecord(assignment.work))
      throw new TypeError("work queue assignment has an invalid shape");
    return { work_id: assignment.work_id, claim_id: assignment.claim_id, work: assignment.work };
  };
  let assignment = readAssignment(awContext);
  if (rawClaim != null && rawClaim !== "") {
    const claim = parseInboundAwContext(rawClaim);
    if (!claim) throw new TypeError("work_queue_claim must be a JSON object");
    if (assignment) throw new TypeError("work_queue_claim cannot be combined with an assignment in aw_context");
    assignment = readAssignment({ work_queue: claim });
  }
  const normalized = { ...awContext };
  delete normalized.work_claim;
  if (assignment) normalized.work_queue = assignment;
  return normalized;
}

/**
 * Builds the aw_context object that identifies the calling workflow run.
 * This metadata is injected into compiler-managed dispatched workflows,
 * allowing them to trace back to their caller and
 * resolve the current item (issue, pull request, discussion, check, etc.)
 * that triggered the calling workflow.
 *
 * @param {any} [ctx] - Event context of the calling run. Defaults to the github-script
 *   global; callers that are handed a context (the work-queue dispatcher) pass theirs.
 * @returns {{
 *   repo: string,
 *   run_id: string,
 *   run_attempt: string,
 *   workflow_id: string,
 *   episode_id: string,
 *   hop_id: string,
 *   parent_hop_id: string,
 *   parent_run_id: string,
 *   origin_event: string,
 *   root_repo: string,
 *   root_workflow_id: string,
 *   root_run_id: string,
 *   workflow_call_id: string,
 *   time: string,
 *   actor: string,
 *   event_type: string,
 *   item_type: string,
 *   item_number: string,
 *   comment_id: string,
 *   comment_node_id: string,
 *   issue_status?: {snapshot: any, event?: any, previous?: any},
 *   pr_head_sha: string,
 *   comment_updated_at: string,
 *   deployment_state: string,
 *   workflow_run_conclusion: string,
 *   otel_trace_id: string,
 *   otel_parent_span_id: string,
 *   trigger_label: string,
 *   experiments: string,
 *   allow_bot_authored_trigger_comment: boolean,
 *   webhook?: {event: string, deliveries: {delivery_id: string, payload: any}[]},
 *   items?: {item_type: string, item_number: string, repo: string, project_id?: string, url?: string, source?: string}[]
 * }}
 * Properties:
 *   - item_type: Kind of entity that triggered the workflow (issue, pull_request,
 *     discussion, check_run, check_suite). Empty string for events with no item
 *     (e.g. push, workflow_dispatch).
 *   - item_number: Sequential number of the item (issue/PR/discussion) or database
 *     id (check_run/check_suite). Empty string when item_type is empty.
 *   - comment_id: ID of the triggering comment or review. Empty string when the
 *     event is not a comment/review event.
 *   - comment_node_id: GraphQL node ID of the triggering discussion comment.
 *     Only populated for discussion/discussion_comment events. Can be passed
 *     as reply_to_id in add_comment to thread responses under the triggering
 *     comment when a dispatched specialist workflow replies to a discussion.
 *   - pr_head_sha: Event-recorded PR head or review commit SHA, never a later
 *     API resolution. Empty when the event has no immutable revision evidence.
 *   - comment_updated_at: Triggering comment edit/creation time, not dispatch time.
 *   - deployment_state: The deployment status state value (e.g. "failure", "error",
 *     "success") when the workflow was triggered by a deployment_status event.
 *     Empty string for all other event types. Propagated to child workflows via
 *     workflow_call so they can identify which state triggered the parent.
 *   - workflow_run_conclusion: The conclusion of the triggering workflow_run
 *     (e.g. "failure", "success", "cancelled", "timed_out") when the workflow was
 *     triggered by a workflow_run event. Empty string for all other event types.
 *     Propagated to child workflows via workflow_call.
 *   - otel_trace_id: OTLP trace ID from the parent workflow's setup span.
 *     Empty string when OTLP is not configured or the parent setup step has
 *     not yet run.  Used by child workflow setup steps to continue the same
 *     trace as the parent (composite-action trace propagation).
 *   - otel_parent_span_id: OTLP span ID of the parent workflow's setup span.
 *     Empty string when OTLP is not configured or the parent setup step has
 *     not yet run.  Used by child workflow setup steps to link their setup
 *     span as a child of the parent's setup span for proper trace hierarchy.
 *   - trigger_label: Name of the label that triggered the workflow for labeled/unlabeled
 *     events (e.g. pull_request_target, issues, pull_request with labeled type).
 *     Empty string for events that do not carry label information.
 *   - experiments: Compact JSON string of the experiment variant assignments picked by
 *     pick_experiment.cjs for the current workflow run (e.g. `{"caveman":"yes"}`).
 *     Empty string when no experiments are declared or the assignments file cannot be read.
 *     Propagated to dispatched child workflows so they can identify which variants the
 *     parent workflow was running.
 *   - allow_bot_authored_trigger_comment: Set to `true` when the triggering event is
 *     an `issue_comment` with action `edited` and the comment was authored by a
 *     different account than `github.actor` (the bot-posted-menu / user-checks-box
 *     pattern).  Propagated to child workflows so their confused-deputy check can
 *     skip the actor-vs-comment-author mismatch guard for this known-safe scenario.
 *     `false` in all other cases.
 *
 * Not produced here: `continuation_run_id` names the run whose durable checkpoint
 * a dispatched run should resume. Only continuation dispatchers set it, and it is
 * never relayed, so it applies to exactly one hop.
 */
function buildAwContext(ctx = context) {
  const { item_type, item_number, comment_id, comment_node_id } = resolveItemContext(ctx.payload);
  const workflowRef = process.env.GITHUB_WORKFLOW_REF ?? "";
  const currentRepo = `${ctx.repo.owner}/${ctx.repo.repo}`;
  const currentRunId = String(process.env.GITHUB_RUN_ID ?? ctx.runId ?? "");
  const currentRunAttempt = String(process.env.GITHUB_RUN_ATTEMPT ?? "1");
  const currentHopId = buildWorkflowCallId(currentRunId, currentRunAttempt, workflowRef);
  const inheritedContext = readInboundAwContext(ctx.payload);
  const inheritedHopId = readHopId(inheritedContext);
  const parentHopId = resolveParentHopId(inheritedContext, currentHopId);
  const episodeId = typeof inheritedContext?.episode_id === "string" && inheritedContext.episode_id.trim() ? inheritedContext.episode_id.trim() : inheritedHopId || currentHopId;
  const originEvent =
    typeof inheritedContext?.origin_event === "string" && inheritedContext.origin_event.trim()
      ? inheritedContext.origin_event.trim()
      : typeof inheritedContext?.event_type === "string" && inheritedContext.event_type.trim()
        ? inheritedContext.event_type.trim()
        : (ctx.eventName ?? "");
  const rootRepo =
    typeof inheritedContext?.root_repo === "string" && inheritedContext.root_repo.trim()
      ? inheritedContext.root_repo.trim()
      : typeof inheritedContext?.repo === "string" && inheritedContext.repo.trim()
        ? inheritedContext.repo.trim()
        : currentRepo;
  const rootWorkflowId =
    typeof inheritedContext?.root_workflow_id === "string" && inheritedContext.root_workflow_id.trim()
      ? inheritedContext.root_workflow_id.trim()
      : typeof inheritedContext?.workflow_id === "string" && inheritedContext.workflow_id.trim()
        ? inheritedContext.workflow_id.trim()
        : workflowRef;
  const rootRunId =
    typeof inheritedContext?.root_run_id === "string" && inheritedContext.root_run_id.trim()
      ? inheritedContext.root_run_id.trim()
      : typeof inheritedContext?.run_id === "string" && inheritedContext.run_id.trim()
        ? inheritedContext.run_id.trim()
        : currentRunId;
  const assignments = readExperimentAssignments();
  const experimentAssignments = assignments ? JSON.stringify(assignments) : "";

  // Compute allow_bot_authored_trigger_comment ahead of the object.
  // True when the triggering event is issue_comment:edited, the comment was authored
  // by a GitHub App bot (login ends with "[bot]"), and the editor (actor) differs from
  // the comment author — the bot-posted-menu / user-checks-box pattern.
  const isIssueCommentEdited = ctx.eventName === "issue_comment" && ctx.payload?.action === "edited";
  const triggerCommentAuthor = ctx.payload?.comment?.user?.login;
  const triggerCommentByBot = typeof triggerCommentAuthor === "string" && triggerCommentAuthor.endsWith("[bot]");
  const allowBotAuthoredTriggerComment = isIssueCommentEdited && triggerCommentByBot && triggerCommentAuthor !== (ctx.actor ?? "");

  return {
    ...normalizeWebhookContext(inheritedContext),
    repo: currentRepo,
    run_id: String(ctx.runId ?? ""),
    run_attempt: currentRunAttempt,
    // GITHUB_WORKFLOW_REF provides the full workflow file path including the ref,
    // e.g. "owner/repo/.github/workflows/dispatcher.yml@refs/heads/main"
    workflow_id: workflowRef,
    // episode_id identifies the full automation session across workflow hops.
    episode_id: episodeId,
    // hop_id uniquely identifies this specific workflow invocation.
    hop_id: currentHopId,
    // parent_hop_id identifies the immediate caller when a workflow was spawned
    // by a previous automation hop.
    parent_hop_id: parentHopId,
    parent_run_id: parentHopId.match(/^([1-9]\d*)-/)?.[1] || "",
    // origin_event captures the original GitHub event that started the episode.
    origin_event: originEvent,
    // root_* fields stay stable across all child workflow hops in the episode.
    root_repo: rootRepo,
    root_workflow_id: rootWorkflowId,
    root_run_id: rootRunId,
    // workflow_call_id uniquely identifies this specific workflow invocation,
    // including the workflow file when GitHub reuses a single run for caller
    // and callee workflow_call executions. Kept as a legacy alias of hop_id.
    workflow_call_id: currentHopId,
    time: new Date().toISOString(),
    actor: ctx.actor ?? "",
    event_type: ctx.eventName ?? "",
    item_type,
    item_number,
    comment_id,
    comment_node_id,
    // Both are delivery-time evidence, never a claim about the latest API state.
    ...(ctx.payload?.issue && !ctx.payload.issue.pull_request
      ? {
          issue_status: {
            snapshot: ctx.payload.issue.status ?? null,
            ...(ctx.eventName === "issues" && ctx.payload.action === "status_changed" ? { event: ctx.payload.status ?? null, previous: ctx.payload.changes?.status?.from ?? null } : {}),
          },
        }
      : isRecord(inheritedContext?.issue_status)
        ? {
            issue_status: {
              snapshot: inheritedContext.issue_status.snapshot ?? null,
              ...(Object.hasOwn(inheritedContext.issue_status, "event") ? { event: inheritedContext.issue_status.event ?? null, previous: inheritedContext.issue_status.previous ?? null } : {}),
            },
          }
        : {}),
    // Only event-recorded revisions are propagated; an API read of today's head
    // cannot reconstruct the revision when an earlier issue comment was posted.
    pr_head_sha: ctx.eventName === "pull_request_review" ? (ctx.payload?.review?.commit_id ?? "") : ctx.eventName === "pull_request_review_comment" ? (ctx.payload?.comment?.commit_id ?? "") : (ctx.payload?.pull_request?.head?.sha ?? ""),
    comment_updated_at: ctx.payload?.comment?.updated_at ?? ctx.payload?.comment?.created_at ?? "",
    // deployment_state carries the GitHub deployment_status state value when the
    // triggering event is deployment_status. Empty string for all other events.
    // Propagated to called workflows so they can access the deployment state.
    deployment_state: ctx.eventName === "deployment_status" ? (ctx.payload?.deployment_status?.state ?? "") : "",
    // workflow_run_conclusion carries the conclusion of the triggering workflow_run
    // when the event is workflow_run. Empty string for all other events.
    // Propagated to called workflows so they can access the workflow run conclusion.
    workflow_run_conclusion: ctx.eventName === "workflow_run" ? (ctx.payload?.workflow_run?.conclusion ?? "") : "",
    // Propagate the current OTLP trace ID to dispatched child workflows so that
    // composite actions share the same trace as their parent.  Empty string when
    // OTLP is not configured or the parent setup step has not run yet.
    otel_trace_id: process.env.GITHUB_AW_OTEL_TRACE_ID || "",
    // Propagate the current job's setup span ID so dispatched child workflows
    // can link their setup span as a child of this span for proper trace hierarchy.
    // Empty string when OTLP is not configured or the parent setup step has not run yet.
    otel_parent_span_id: process.env.GITHUB_AW_OTEL_PARENT_SPAN_ID || "",
    // trigger_label is the label name from labeled/unlabeled events (pull_request_target,
    // issues, pull_request, etc.). Empty string for events without label data such as
    // workflow_dispatch, push, or schedule.
    trigger_label: ctx.payload?.label?.name ?? "",
    // experiments is a compact JSON string of the A/B experiment variant assignments
    // picked by pick_experiment.cjs for the current workflow run (e.g. {"caveman":"yes"}).
    // Empty string when no experiments are declared or the assignments file cannot be read.
    // Propagated to dispatched child workflows for experiment context continuity.
    experiments: experimentAssignments,
    // allow_bot_authored_trigger_comment is set to true when the triggering event is
    // issue_comment:edited, the comment was authored by a GitHub App bot (login ends
    // with "[bot]"), and the editor (actor) differs from the comment author — the
    // bot-posted-menu / user-checks-box pattern described in gh-aw issue #29480.
    // Propagated as metadata to child workflows so they can identify the trigger context.
    allow_bot_authored_trigger_comment: allowBotAuthoredTriggerComment,
  };
}

module.exports = {
  buildAwContext,
  buildWorkflowCallId,
  resolveParentHopId,
  resolveItemContext,
  parseInboundAwContext,
  readInboundAwContext,
  readInboundWorkQueueAssignment,
  readWorkQueueAssignment,
  normalizeWorkQueueContext,
  normalizeLegacyWorkQueueContext,
  resolveWorkQueueRuntime,
};
