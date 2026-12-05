// @ts-check

const { isMetric, isTokenCount } = require("./agent_session.cjs");

const COMPACTION_REASONS = new Set(["manual", "threshold", "overflow"]);
const STOP_REASONS = new Set(["stop", "length", "toolUse", "error", "aborted"]);
const BOUNDARIES = new Set(["session", "agent_start", "turn_start", "turn_end", "agent_end", "agent_settled", "compaction_start", "compaction_end", "summarization_retry_attempt_start"]);

/** @typedef {{agentId: string, conversationId?: string, complete: boolean, active: boolean, unsettled: boolean, settled: boolean, outcome?: string, turn?: number, loopTurns: number, calls: number, segment: number, compactions: number, compaction?: {reason: string, index: number}, responses: Set<string>}} PiContextScope */

/** @param {any} value @returns {value is string} */
const identifier = value => typeof value === "string" && value.trim() !== "";

/** Forward lifecycle evidence for child scopes without repeating their transcripts. @param {any} event */
function piChildContextBoundary(event) {
  if (!BOUNDARIES.has(event.type)) return undefined;
  const { type } = event;
  const data = { type };
  if (type === "session") data.id = event.id;
  if (type === "agent_end" && Array.isArray(event.messages)) data.assistantCount = event.messages.filter(message => message?.role === "assistant").length;
  if (["agent_settled", "compaction_end"].includes(type)) data.aborted = event.aborted;
  if (["compaction_start", "compaction_end"].includes(type) && (typeof event.timestamp === "number" || typeof event.timestamp === "string")) data.timestamp = event.timestamp;
  if (type === "compaction_start" || type === "compaction_end") data.reason = event.reason;
  if (type === "compaction_end" && identifier(event.result?.firstKeptEntryId)) data.result = { firstKeptEntryId: event.result.firstKeptEntryId };
  return { type: "gh_aw_pi_context_boundary", boundary: data };
}

/** @param {any} message @returns {import("./types/agent_session").ContextInferenceUsage | undefined} */
function measuredUsage(message) {
  const { input, output, cacheRead, cacheWrite } = message.usage ?? {};
  if (!isTokenCount(input) || !isTokenCount(output)) return undefined;
  // Pi initializes usage to zero before receiving provider usage, including in error responses.
  if (![input, output, cacheRead, cacheWrite].some(value => isTokenCount(value) && value > 0)) return undefined;
  return {
    inputTokens: input,
    outputTokens: output,
    ...(isTokenCount(cacheRead) ? { cacheReadInputTokens: cacheRead } : {}),
    ...(isTokenCount(cacheWrite) ? { cacheCreationInputTokens: cacheWrite } : {}),
    inputTokensIncludeCache: false,
  };
}

/** @param {string} agentId @returns {PiContextScope} */
function newScope(agentId) {
  return {
    agentId,
    conversationId: undefined,
    complete: true,
    active: false,
    unsettled: false,
    settled: false,
    outcome: undefined,
    turn: undefined,
    loopTurns: 0,
    calls: 0,
    segment: 0,
    compactions: 0,
    compaction: undefined,
    responses: new Set(),
  };
}

/**
 * Native message_end is a response observation; turn_end and agent_end are
 * lifecycle checks only. Never count usage from their repeated snapshots.
 * @param {any[]} records
 */
function collectPiContext(records) {
  const main = newScope("main");
  let compactionComplete = true;
  /** @type {Map<string, PiContextScope>} */
  const children = new Map();
  const delegatedTools = new Set();
  const observedDispatches = new Set();
  /** @type {Map<any, import("./types/agent_session").SessionEvent>} */
  const events = new Map();
  for (const envelope of records) {
    let scope = main;
    let raw = envelope;
    if (envelope.type === "gh_aw_subagent_dispatch") {
      const { invocation_id: invocationId, parentToolCallId } = envelope;
      if (!identifier(invocationId) || children.has(invocationId)) main.complete = false;
      else children.set(invocationId, newScope(invocationId));
      if (!identifier(parentToolCallId) || observedDispatches.has(parentToolCallId)) main.complete = false;
      else observedDispatches.add(parentToolCallId);
      continue;
    }
    if (envelope.type === "gh_aw_subagent_result" || envelope.type === "gh_aw_subagent_event") {
      const child = children.get(envelope.invocation_id);
      if (!child) {
        main.complete = false;
        continue;
      }
      scope = child;
      if (envelope.type === "gh_aw_subagent_result") {
        if (scope.outcome !== undefined) scope.complete = false;
        scope.outcome = envelope.outcome;
        continue;
      }
      if (scope.outcome !== undefined) scope.complete = false;
      raw = envelope.event?.type === "gh_aw_pi_context_boundary" ? envelope.event.boundary : envelope.event;
      if (!raw) {
        scope.complete = false;
        continue;
      }
    }
    const { agentId, conversationId } = scope;
    switch (raw.type) {
      case "context.coverage":
      case "context.inference":
      case "history.retrieval":
        scope.complete = false;
        break;
      case "session.compaction_start":
      case "session.compaction_end":
      case "summarization_retry_attempt_start":
        compactionComplete = false;
        break;
      case "session":
        if (!identifier(raw.id) || conversationId !== undefined || scope.active) scope.complete = false;
        else scope.conversationId = raw.id;
        break;
      case "agent_start":
        if (scope.active || !conversationId) scope.complete = false;
        scope.active = scope.unsettled = true;
        scope.loopTurns = 0;
        break;
      case "turn_start":
        if (!scope.active || scope.turn !== undefined) scope.complete = false;
        scope.turn = 0;
        break;
      case "message_end": {
        const message = raw.message;
        if (message?.role !== "assistant") break;
        const response = identifier(message.responseId) ? JSON.stringify([message.provider, message.responseId]) : undefined;
        if (!scope.active || scope.turn === undefined) scope.complete = false;
        if (scope.turn !== undefined && ++scope.turn !== 1) {
          scope.complete = false;
          break;
        }
        if (response && scope.responses.has(response)) {
          scope.complete = false;
          break;
        }
        if (response) scope.responses.add(response);
        const usage = measuredUsage(message);
        if (!conversationId || !usage || !STOP_REASONS.has(message.stopReason) || (!response && scope.turn === undefined)) {
          scope.complete = false;
          break;
        }
        if (usage.cacheReadInputTokens === undefined || usage.cacheCreationInputTokens === undefined) scope.complete = false;
        const model = message.responseModel ?? message.model;
        events.set(envelope, {
          type: "context.inference",
          ...(typeof message.timestamp === "number" && Number.isFinite(message.timestamp) ? { timestamp: message.timestamp } : {}),
          data: {
            callId: `pi:call:${++scope.calls}`,
            agentId,
            conversationId,
            segmentId: `pi:segment:${scope.segment}`,
            usage,
            ...(identifier(model) ? { model } : {}),
            ...(identifier(message.provider) ? { provider: message.provider } : {}),
            purpose: "task",
            status: message.stopReason === "error" || message.stopReason === "aborted" ? "failed" : "completed",
            ...(isMetric(message.durationMs) ? { durationMs: message.durationMs } : {}),
          },
        });
        break;
      }
      case "turn_end":
        if (!scope.active || scope.turn !== 1 || (scope === main && raw.message?.role !== "assistant")) scope.complete = false;
        scope.loopTurns++;
        scope.turn = undefined;
        break;
      case "agent_end": {
        const snapshotCount = scope === main ? (Array.isArray(raw.messages) ? raw.messages.filter(message => message?.role === "assistant").length : undefined) : raw.assistantCount;
        if (!scope.active || scope.turn !== undefined || snapshotCount !== scope.loopTurns) scope.complete = false;
        scope.active = false;
        break;
      }
      case "agent_settled":
        if (scope.active || !scope.unsettled || raw.aborted !== false) scope.complete = false;
        scope.unsettled = false;
        scope.settled = true;
        break;
      case "compaction_start":
        if (scope.compaction || !conversationId || !COMPACTION_REASONS.has(raw.reason)) {
          scope.complete = false;
          break;
        }
        scope.compaction = { reason: raw.reason, index: ++scope.compactions };
        events.set(envelope, {
          type: "session.compaction_start",
          ...(typeof raw.timestamp === "number" || typeof raw.timestamp === "string" ? { timestamp: raw.timestamp } : {}),
          data: {
            compactionId: `pi:compaction:${scope.compaction.index}`,
            agentId,
            conversationId,
            beforeSegmentId: `pi:segment:${scope.segment}`,
            trigger: scope.compaction.reason,
          },
        });
        break;
      case "compaction_end": {
        const attempt = scope.compaction;
        scope.compaction = undefined;
        // Pi also emits a failed recovery notification without a compaction start.
        if (!attempt && raw.reason === "overflow" && raw.result === undefined) {
          compactionComplete = false;
          break;
        }
        if (!attempt || attempt.reason !== raw.reason || !conversationId || typeof raw.aborted !== "boolean" || (raw.result !== undefined && !identifier(raw.result?.firstKeptEntryId))) {
          scope.complete = false;
          break;
        }
        const success = raw.aborted === false && identifier(raw.result?.firstKeptEntryId);
        const beforeSegmentId = `pi:segment:${scope.segment}`;
        // Pi's tokensBefore and estimatedTokensAfter are estimates, and native
        // summary usage can combine multiple requests. Neither is measured here.
        events.set(envelope, {
          type: "session.compaction_end",
          ...(typeof raw.timestamp === "number" || typeof raw.timestamp === "string" ? { timestamp: raw.timestamp } : {}),
          data: {
            compactionId: `pi:compaction:${attempt.index}`,
            agentId,
            conversationId,
            beforeSegmentId,
            ...(success ? { afterSegmentId: `pi:segment:${++scope.segment}` } : {}),
            trigger: attempt.reason,
            status: success ? "success" : "failed",
          },
        });
        break;
      }
      case "extension_error":
      case "error":
        scope.complete = false;
        break;
      case "tool_execution_start":
        // gh-aw's own registered tool is the only managed entry to child Pi.
        if (scope === main && raw.toolName === "subagent" && identifier(raw.toolCallId)) delegatedTools.add(raw.toolCallId);
        break;
    }
  }
  const scopes = [main, ...children.values()];
  const taskInference =
    scopes.every(scope => scope.complete && scope.conversationId && scope.settled && !scope.active && !scope.unsettled && !scope.compaction && scope.calls > 0) &&
    [...children.values()].every(scope => scope.outcome === "completed") &&
    [...delegatedTools].every(id => observedDispatches.has(id)) &&
    [...observedDispatches].every(id => delegatedTools.has(id));
  return { events, taskInference, compaction: taskInference && compactionComplete };
}

module.exports = { collectPiContext, piChildContextBoundary };
