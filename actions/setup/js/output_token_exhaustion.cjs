// @ts-check

"use strict";

const { sessionContext, isTokenCount } = require("./agent_session.cjs");
const { CONTEXT_PURPOSES } = require("./copilot_session.cjs");

/** Provider finish reasons that mean the response stopped at the output-token cap. */
const TRUNCATION_FINISH_REASONS = new Set(["length", "max_tokens", "max_output_tokens", "model_length"]);

// Without an explicit finish reason, an empty final response with no tool call is
// attributed to the output cap only when it consumed at least this many output
// tokens (all of them spent on hidden reasoning). Smaller caps are not configured
// by any supported engine, and small empty responses are ordinary model behavior.
const MIN_UNREPORTED_TRUNCATION_OUTPUT_TOKENS = 4000;

/**
 * @param {unknown} interactionType
 * @returns {boolean}
 */
function isTaskInteraction(interactionType) {
  // Absent or unknown Copilot interaction types count as task calls.
  return typeof interactionType !== "string" || (CONTEXT_PURPOSES.get(interactionType) ?? "task") === "task";
}

/**
 * @param {unknown} finishReason
 * @returns {boolean}
 */
function isTruncationFinishReason(finishReason) {
  return typeof finishReason === "string" && TRUNCATION_FINISH_REASONS.has(finishReason.trim().toLowerCase());
}

/**
 * Decide whether one model call stopped at the output-token cap.
 * An explicit truncation finish reason is authoritative. Otherwise the call must
 * have produced no text and no tool call while consuming a large output budget.
 * @param {{ finishReason?: unknown, outputTokens?: unknown, content?: unknown, toolCalls?: unknown }} turn
 * @returns {boolean}
 */
function isOutputTokenTruncatedTurn(turn) {
  if (isTruncationFinishReason(turn.finishReason)) return true;
  if (typeof turn.finishReason === "string" && turn.finishReason) return false;
  if (typeof turn.content === "string" && turn.content.trim()) return false;
  if (Number.isSafeInteger(turn.toolCalls) && Number(turn.toolCalls) > 0) return false;
  return isTokenCount(turn.outputTokens) && Number(turn.outputTokens) >= MIN_UNREPORTED_TRUNCATION_OUTPUT_TOKENS;
}

/**
 * @param {any} event
 * @returns {boolean}
 */
function isTopLevel(event) {
  const context = sessionContext(event);
  return context.agentId === undefined && !context.parentToolUseId;
}

/** @typedef {{ callId?: string, usageId?: string, outputTokens?: number, finishReason?: string, model?: string, toolCalls?: number }} ModelCall */

/**
 * @param {ModelCall} record
 * @returns {string[]}
 */
function callIds(record) {
  return [record.callId, record.usageId].filter(/** @returns {id is string} */ id => typeof id === "string" && id.length > 0);
}

/**
 * Detect a session whose final main-agent model call ran out of output tokens.
 * Reads normalized unified-session events: `context.inference` (or native
 * `assistant.usage`) for usage, `assistant.message` for the response text, and
 * top-level `tool.execution_start` to prove the call dispatched a tool.
 * @param {Iterable<any>} events
 * @returns {{ outputTokens?: number, finishReason?: string, model?: string } | null}
 */
function detectOutputTokenExhaustion(events) {
  /** @type {ModelCall | null} */
  let call = null;
  let content = "";
  let toolStarted = false;
  // Response evidence (content, tool starts) may arrive before or after the usage
  // record of its call. `claimed` marks evidence already attributed to `call`;
  // unclaimed evidence belongs to the next usage record (or to `evidenceCallId`).
  let claimed = false;
  /** @type {string | undefined} */
  let evidenceCallId;
  let turnAwaitingUsage = false;
  const resetEvidence = () => {
    content = "";
    toolStarted = false;
    claimed = false;
    evidenceCallId = undefined;
  };
  /**
   * @param {ModelCall} next
   * @returns {ModelCall}
   */
  const recordCall = next => {
    turnAwaitingUsage = false;
    const current = call;
    if (current && callIds(next).some(id => callIds(current).includes(id))) {
      // Copilot sessions project assistant.usage into context.inference (keyed by
      // accounting.usageId when present); merge rather than reset. The usage
      // record's apiCallId stays the call id that assistant.message refers to.
      const { callId, ...fields } = next;
      Object.assign(current, Object.fromEntries(Object.entries(fields).filter(([, value]) => value !== undefined)));
      if (callId && (next.usageId !== undefined || !current.callId)) current.callId = callId;
      return current;
    }
    const sameCall = !claimed && (!evidenceCallId || !next.callId || evidenceCallId === next.callId);
    if (!sameCall) resetEvidence();
    claimed = true;
    evidenceCallId = next.callId;
    return next;
  };
  for (const event of events ?? []) {
    if (!event || typeof event.type !== "string" || !event.data || typeof event.data !== "object") continue;
    if (event.provenance && event.provenance.component !== "agent") continue;
    const data = event.data;
    if (event.type === "context.inference") {
      if ((data.agentId !== undefined && data.agentId !== "main") || (data.purpose !== undefined && data.purpose !== "task")) continue;
      call = recordCall({
        callId: typeof data.callId === "string" ? data.callId : undefined,
        outputTokens: isTokenCount(data.usage?.outputTokens) ? data.usage.outputTokens : undefined,
        finishReason: typeof data.finishReason === "string" ? data.finishReason : undefined,
        model: typeof data.model === "string" ? data.model : undefined,
      });
    } else if (event.type === "assistant.usage" && isTopLevel(event)) {
      // Compaction and auxiliary calls are not the agent's task response.
      if (!isTaskInteraction(data.interactionType)) continue;
      call = recordCall({
        callId: typeof data.apiCallId === "string" ? data.apiCallId : undefined,
        usageId: typeof data.accounting?.usageId === "string" ? data.accounting.usageId : undefined,
        outputTokens: isTokenCount(data.outputTokens) ? data.outputTokens : undefined,
        finishReason: typeof data.finishReason === "string" ? data.finishReason : undefined,
        model: typeof data.model === "string" ? data.model : undefined,
        toolCalls: Number.isSafeInteger(data.numToolCalls) ? data.numToolCalls : undefined,
      });
    } else if (event.type === "assistant.turn_start" && isTopLevel(event)) {
      resetEvidence();
      turnAwaitingUsage = true;
    } else if (event.type === "assistant.message" && isTopLevel(event)) {
      const callId = typeof data.apiCallId === "string" ? data.apiCallId : undefined;
      // A message for a call whose usage has not been seen yet starts that call's evidence.
      if (callId && claimed && call?.callId && call.callId !== callId) {
        resetEvidence();
        turnAwaitingUsage = true;
      }
      if (callId && !claimed) evidenceCallId ??= callId;
      if (!content && typeof data.content === "string" && data.content.trim()) content = data.content;
      if (Array.isArray(data.toolRequests) && data.toolRequests.length) toolStarted = true;
    } else if (event.type === "tool.execution_start" && isTopLevel(event)) {
      toolStarted = true;
    }
  }
  // A call started after the last usage record: the final call's usage is unknown.
  if (turnAwaitingUsage) return null;
  if (!call || toolStarted) return null;
  if (!isOutputTokenTruncatedTurn({ ...call, content })) return null;
  return {
    ...(call.outputTokens !== undefined ? { outputTokens: call.outputTokens } : {}),
    ...(call.finishReason ? { finishReason: call.finishReason } : {}),
    ...(call.model ? { model: call.model } : {}),
  };
}

/**
 * Fixed, payload-free diagnostic for a detected exhaustion.
 * @param {{ outputTokens?: number, finishReason?: string }} exhaustion
 * @returns {string}
 */
function outputTokenExhaustionDiagnostic(exhaustion) {
  const tokens = exhaustion.outputTokens !== undefined ? `${exhaustion.outputTokens} output tokens` : "output-token limit";
  const reason = exhaustion.finishReason && isTruncationFinishReason(exhaustion.finishReason) ? `finish reason ${exhaustion.finishReason.trim().toLowerCase()}` : "no finish reason";
  return `The final model response hit the output-token limit (${tokens}, ${reason}) before producing text or a tool call. Lower reasoning effort, write large content in smaller tool calls, or use a model with a larger output limit.`;
}

module.exports = {
  TRUNCATION_FINISH_REASONS,
  MIN_UNREPORTED_TRUNCATION_OUTPUT_TOKENS,
  isTaskInteraction,
  isTruncationFinishReason,
  isOutputTokenTruncatedTurn,
  detectOutputTokenExhaustion,
  outputTokenExhaustionDiagnostic,
};
