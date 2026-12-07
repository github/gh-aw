import { describe, expect, it } from "vitest";
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const { detectOutputTokenExhaustion, isOutputTokenTruncatedTurn } = require("./output_token_exhaustion.cjs");

const agent = { component: "agent", phase: "agent" };
const inference = (callId, outputTokens, extra = {}) => ({
  type: "context.inference",
  provenance: agent,
  data: { callId, agentId: "main", model: "claude-haiku-5.5", purpose: "task", status: "completed", usage: { inputTokens: 80000, outputTokens }, ...extra },
});
const message = (apiCallId, content, data = {}) => ({ type: "assistant.message", provenance: agent, data: { apiCallId, content, ...data } });
const toolStart = (data = {}) => ({ type: "tool.execution_start", provenance: agent, data: { toolCallId: "t1", toolName: "bash", ...data } });

describe("output token exhaustion", () => {
  it.each([
    ["explicit length finish reason with partial text", { finishReason: "length", outputTokens: 100, content: "partial" }, true],
    ["explicit max_tokens finish reason", { finishReason: "MAX_TOKENS", outputTokens: 100 }, true],
    ["missing finish reason, empty and tool-less at a large budget", { outputTokens: 16000, content: "", toolCalls: 0 }, true],
    ["normal tool call", { finishReason: "tool_calls", outputTokens: 16000, toolCalls: 1 }, false],
    ["normal stop", { finishReason: "stop", outputTokens: 16000 }, false],
    ["missing finish reason with text", { outputTokens: 16000, content: "done" }, false],
    ["missing finish reason with a tool call", { outputTokens: 16000, toolCalls: 1 }, false],
    ["small empty response", { outputTokens: 200, content: "" }, false],
  ])("classifies a live turn: %s", (_name, turn, expected) => {
    expect(isOutputTokenTruncatedTurn(turn)).toBe(expected);
  });

  it("detects a final empty main-agent call that consumed the output budget", () => {
    const events = [inference("a", 900), message("a", "Writing the post"), toolStart(), inference("b", 16000), message("b", ""), { type: "assistant.turn_end", provenance: agent, data: {} }];
    expect(detectOutputTokenExhaustion(events)).toEqual({ outputTokens: 16000, model: "claude-haiku-5.5" });
  });

  it("still detects a later empty call whose message precedes its usage record", () => {
    const events = [inference("a", 900), message("a", "Writing the post"), toolStart(), message("b", ""), inference("b", 16000)];
    expect(detectOutputTokenExhaustion(events)).toEqual({ outputTokens: 16000, model: "claude-haiku-5.5" });
  });

  it("honors an explicit truncation finish reason on native usage records", () => {
    const events = [{ type: "assistant.usage", provenance: agent, data: { apiCallId: "a", model: "m", outputTokens: 300, finishReason: "length", numToolCalls: 0 } }, message("a", "half an answ")];
    expect(detectOutputTokenExhaustion(events)).toEqual({ outputTokens: 300, finishReason: "length", model: "m" });
  });

  it.each([
    ["the final call dispatched a tool", [inference("b", 16000), message("b", ""), toolStart()]],
    ["the final call answered", [inference("b", 16000), message("b", "All done.")]],
    ["the final call was small", [inference("b", 1200), message("b", "")]],
    ["only a sub-agent call was empty", [inference("a", 900), message("a", "Done."), inference("c", 16000, { agentId: "researcher" }), message("c", "", { agentId: "researcher" })]],
    ["a native usage record reports a normal stop", [{ type: "assistant.usage", provenance: agent, data: { apiCallId: "b", outputTokens: 16000, finishReason: "stop" } }, message("b", "")]],
    ["no model calls were recorded", [message("x", "")]],
    ["the final answer precedes its usage record", [inference("a", 900), message("a", "Working"), toolStart(), message("b", "All done."), inference("b", 16000)]],
    ["the final answer precedes its id-less native usage record", [message(undefined, "All done."), { type: "assistant.usage", provenance: agent, data: { outputTokens: 16000 } }]],
    ["the final tool start precedes its usage record", [inference("a", 900), message("a", "Working"), { type: "assistant.turn_start", provenance: agent, data: {} }, toolStart(), inference("b", 16000)]],
    ["a later turn has not reported usage", [inference("b", 16000), message("b", ""), { type: "assistant.turn_start", provenance: agent, data: {} }]],
  ])("does not report exhaustion when %s", (_name, events) => {
    expect(detectOutputTokenExhaustion(events)).toBeNull();
  });
});
