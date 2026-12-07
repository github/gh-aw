import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { success, failure, childObservations, release130 } from "./fixtures/pi_ci_stream.cjs";
import { parsePiLog } from "./parse_pi_log.cjs";
import { runLogParser } from "./log_parser_bootstrap.cjs";
import { writeUnifiedSession } from "./unified_session.cjs";
import { compactUnifiedSession } from "./compact_unified_session.cjs";
import { normalizeUnifiedSessionEvent } from "./unified_session_payload.cjs";
import { createSessionValidator, validateSession } from "./scripts/validate_session.cjs";

describe("Pi native-to-unified artifact pipeline", () => {
  let root;
  let originalEnv;
  let originalCore;
  const readEvents = file => fs.readFileSync(file, "utf8").trimEnd().split("\n").map(JSON.parse);

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-pi-session-"));
    originalEnv = { ...process.env };
    originalCore = global.core;
    process.env.GH_AW_AGENT_OUTPUT = path.join(root, "sandbox/agent/logs/pi-streaming.jsonl");
    fs.mkdirSync(path.dirname(process.env.GH_AW_AGENT_OUTPUT), { recursive: true });
    delete process.env.GH_AW_SAFE_OUTPUTS;
    global.core = {
      info: vi.fn(),
      debug: vi.fn(),
      warning: vi.fn(),
      error: vi.fn(),
      setOutput: vi.fn(),
      setFailed: vi.fn(),
      exportVariable: vi.fn(),
      summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn().mockResolvedValue(undefined) },
    };
  });

  afterEach(() => {
    process.env = originalEnv;
    global.core = originalCore;
    fs.rmSync(root, { recursive: true, force: true });
  });

  it.each([false, true])("publishes message clocks and tool correlation from saved canonical events (metadata-only clocks=%s)", legacy => {
    const records = [...success, ...childObservations];
    const events = JSON.parse(JSON.stringify(parsePiLog(records.map(JSON.stringify).join("\n")).logEntries));
    if (legacy) {
      for (const event of events) if (event.data.messageMetadata?.timestamp !== undefined) delete event.timestamp;
    }
    const original = structuredClone(events);
    fs.writeFileSync(path.join(root, "agent-session.jsonl"), events.map(JSON.stringify).join("\n") + "\n");
    const unified = writeUnifiedSession({ rootDir: root, engine: "pi", warn: vi.fn() });
    const agent = unified.filter(event => event.provenance.path === "agent-session.jsonl");
    const messages = agent.filter(event => event.type === "assistant.message" || event.type === "assistant.reasoning" || event.type === "tool.execution_start");
    expect(messages).toHaveLength(4);
    for (const event of messages) {
      const native = events[event.provenance.index];
      expect(event.timestamp).toBe(native.data.messageMetadata.timestamp);
      expect(event.provenance.timestampMs).toBe(native.data.messageMetadata.timestamp);
      expect(event.data.messageId).toBe(native.data.messageId);
      expect(event.data.model).toBe(native.data.model);
      expect(event.data).not.toHaveProperty("messageMetadata");
    }
    expect(messages.find(event => event.type === "tool.execution_start").data.input).toEqual({ command: "printf sanitized" });
    expect(messages.find(event => event.agentId)?.agentId).toBe("legacy:pi:sanitized-reader:1");
    const bytes = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    const persisted = readEvents(path.join(root, "usage/aw_session.jsonl"));
    expect(persisted.at(-1)?.type).toBe("session.checkpoint");
    expect(validateSession(bytes)).toBe(persisted.length);
    expect(readEvents(path.join(root, "agent-session.jsonl"))).toEqual(original);
    writeUnifiedSession({ rootDir: root, engine: "pi", warn: vi.fn() });
    expect(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8")).toBe(bytes);
  });

  it("publishes only measured, scoped task usage and compaction boundaries with whole-run coverage", async () => {
    const childMessage = { ...success.find(event => event.type === "message_end" && event.message.role === "assistant").message };
    const nativeChild = (type, fields = {}) => ({ type: "gh_aw_subagent_event", invocation_id: "child", agent: "reader", event: { type: "gh_aw_pi_context_boundary", boundary: { type, ...fields } } });
    const child = [
      { type: "gh_aw_subagent_dispatch", invocation_id: "child", agent: "reader", parentToolCallId: "sanitized-call" },
      nativeChild("session", { id: "child-session" }),
      nativeChild("agent_start"),
      nativeChild("turn_start"),
      { type: "gh_aw_subagent_event", invocation_id: "child", agent: "reader", event: { type: "message_end", message: childMessage } },
      nativeChild("turn_end"),
      nativeChild("agent_end", { assistantCount: 1 }),
      nativeChild("agent_settled", { aborted: false }),
      { type: "gh_aw_subagent_result", invocation_id: "child", agent: "reader", outcome: "completed" },
    ];
    const records = success.flatMap(event => {
      if (event.type === "tool_execution_start") return [{ ...event, toolName: "subagent" }, ...child];
      if (event.type === "agent_settled") return [{ ...event, aborted: false }];
      if (event.type === "turn_end" && event.toolResults.length)
        return [
          event,
          { type: "compaction_start", reason: "threshold" },
          { type: "compaction_end", reason: "threshold", aborted: false, result: { firstKeptEntryId: "entry", summary: "not a measurement", tokensBefore: 99, estimatedTokensAfter: 9, usage: childMessage.usage } },
        ];
      return [event];
    });
    fs.writeFileSync(process.env.GH_AW_AGENT_OUTPUT, records.map(JSON.stringify).join("\n") + "\n");
    fs.writeFileSync(path.join(root, "agent_execution_exit_code.txt"), "0");
    await runLogParser({ parserName: "Pi", parseLog: parsePiLog, rootDir: root });
    const evidence = events => events.filter(event => event.type.startsWith("context.") || event.type.startsWith("session.compaction_")).map(({ type, data }) => ({ type, data }));
    const ids = ["total-conversation-tokens", "compaction-count", "compaction-retention-ratio", "history-retrieval-count", "peak-context-tokens"];
    const published = writeUnifiedSession({ rootDir: root, engine: "pi", warn: vi.fn(), graders: ids.map(id => ({ id })) });
    const measured = evidence(published);
    expect(measured.filter(event => event.type === "context.inference")).toEqual([
      {
        type: "context.inference",
        data: {
          callId: "pi:call:1",
          segmentId: "pi:segment:0",
          agentId: "main",
          conversationId: "sanitized-session",
          model: "gpt-5.4",
          provider: "openai",
          purpose: "task",
          status: "completed",
          usage: { inputTokens: 6407, outputTokens: 140, cacheReadInputTokens: 1536, cacheCreationInputTokens: 0, inputTokensIncludeCache: false },
        },
      },
      {
        type: "context.inference",
        data: {
          callId: "pi:call:1",
          segmentId: "pi:segment:0",
          agentId: "child",
          conversationId: "child-session",
          model: "gpt-5.4",
          provider: "openai",
          purpose: "task",
          status: "completed",
          usage: { inputTokens: 6407, outputTokens: 140, cacheReadInputTokens: 1536, cacheCreationInputTokens: 0, inputTokensIncludeCache: false },
        },
      },
      {
        type: "context.inference",
        data: {
          callId: "pi:call:2",
          segmentId: "pi:segment:1",
          agentId: "main",
          conversationId: "sanitized-session",
          model: "gpt-5.4",
          purpose: "task",
          status: "completed",
          usage: { inputTokens: 20, outputTokens: 5, cacheReadInputTokens: 4, cacheCreationInputTokens: 1, inputTokensIncludeCache: false },
        },
      },
    ]);
    const [start, end] = measured.filter(event => event.type.startsWith("session.compaction_"));
    expect(start).toEqual({
      type: "session.compaction_start",
      data: {
        compactionId: "pi:compaction:1",
        agentId: "main",
        conversationId: "sanitized-session",
        beforeSegmentId: "pi:segment:0",
        trigger: "threshold",
      },
    });
    expect(end.type).toBe("session.compaction_end");
    expect(end.data).toEqual({
      compactionId: "pi:compaction:1",
      agentId: "main",
      conversationId: "sanitized-session",
      beforeSegmentId: "pi:segment:0",
      afterSegmentId: "pi:segment:1",
      trigger: "threshold",
      status: "success",
    });
    expect(measured.filter(event => event.type === "context.coverage")).toEqual([{ type: "context.coverage", data: { taskInference: true, compaction: true } }]);
    const grades = published.find(event => event.type === "grader.result").data.results;
    expect(grades.slice(0, ids.length).map(({ id, value }) => [id, value])).toEqual([
      ["total-conversation-tokens", (6407 + 1536 + 140) * 2 + 30],
      ["compaction-count", 1],
      ["compaction-retention-ratio", null],
      ["history-retrieval-count", null],
      ["peak-context-tokens", null],
    ]);
    expect(compactUnifiedSession(published).session).not.toContain('"type":"context.coverage"');
    expect(published.find(event => event.type === "tool.execution_start").data).toMatchObject({ conversationId: "sanitized-session", input: { command: "printf sanitized" } });
    expect(published.find(event => event.type === "tool.execution_start").data).not.toHaveProperty("contextActionKind");
    const persisted = readEvents(path.join(root, "usage/aw_session.jsonl"));
    expect(persisted.at(-1)?.type).toBe("session.checkpoint");
    expect(validateSession(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8"))).toBe(persisted.length);

    fs.appendFileSync(path.join(root, "agent-session.jsonl"), '{"type":\n');
    expect(writeUnifiedSession({ rootDir: root, engine: "pi", warn: vi.fn() }).some(event => event.type === "context.coverage")).toBe(false);
    fs.unlinkSync(path.join(root, "agent-session.jsonl"));
    expect(evidence(writeUnifiedSession({ rootDir: root, engine: "pi", warn: vi.fn() }))).toEqual(measured);
  });

  it("accepts a reused provider response ID on a later Pi turn", () => {
    const message = turn => ({
      role: "assistant",
      responseId: "reused-response",
      timestamp: turn,
      stopReason: "stop",
      usage: { input: 10, output: 2, cacheRead: 0, cacheWrite: 0 },
      content: [{ type: "text", text: `turn ${turn}` }],
    });
    const first = message(1);
    const second = message(2);
    const records = [
      { type: "session", id: "reused-response-session" },
      { type: "agent_start" },
      { type: "turn_start" },
      { type: "message_end", message: first },
      { type: "turn_end", message: first },
      { type: "turn_start" },
      { type: "message_end", message: second },
      { type: "turn_end", message: second },
      { type: "agent_end", messages: [first, second] },
      { type: "agent_settled", aborted: false },
    ];
    const events = parsePiLog(records.map(JSON.stringify).join("\n") + "\n", { exitCode: 0 }).logEntries;
    expect(events.filter(event => event.type === "context.inference")).toHaveLength(2);
    expect(events.find(event => event.type === "context.coverage")?.data).toMatchObject({ taskInference: true });
  });

  it("ignores blank Pi log lines when attesting complete context evidence", () => {
    const records = success.map(event => (event.type === "agent_settled" ? { ...event, aborted: false } : event));
    const log = records.map(JSON.stringify).join("\n") + "\n\n";
    expect(parsePiLog(log, { exitCode: 0 }).logEntries.some(event => event.type === "context.coverage")).toBe(true);
  });

  it("withholds Pi context coverage when harness retries overwrote prior attempts", async () => {
    const records = success.map(event => (event.type === "agent_settled" ? { ...event, aborted: false } : event));
    fs.writeFileSync(process.env.GH_AW_AGENT_OUTPUT, records.map(JSON.stringify).join("\n") + "\n");
    fs.writeFileSync(path.join(root, "agent_execution_exit_code.txt"), "0");
    await runLogParser({ parserName: "Pi", parseLog: parsePiLog, rootDir: root });
    fs.mkdirSync(path.join(root, "agent"), { recursive: true });
    fs.writeFileSync(
      path.join(root, "agent/harness_retry.json"),
      JSON.stringify({
        attempts: 2,
        exit_code: 0,
        attempt_results: [
          { attempt: 1, exit_code: 1, failure_classes: ["rate_limit_error"] },
          { attempt: 2, exit_code: 0, failure_classes: [] },
        ],
      })
    );
    const published = writeUnifiedSession({ rootDir: root, engine: "pi", warn: vi.fn() });
    expect(published.some(event => event.type === "context.coverage")).toBe(false);
    expect(published.some(event => event.type === "session.collection_warning" && event.data.code === "pi_harness_retries_incomplete")).toBe(true);
  });

  it("continues parsing Pi logs when the exit-code marker is malformed", async () => {
    const records = success.map(event => (event.type === "agent_settled" ? { ...event, aborted: false } : event));
    fs.writeFileSync(process.env.GH_AW_AGENT_OUTPUT, records.map(JSON.stringify).join("\n") + "\n");
    fs.writeFileSync(path.join(root, "agent_execution_exit_code.txt"), "not-an-exit-code");
    await runLogParser({ parserName: "Pi", parseLog: parsePiLog, rootDir: root });
    expect(global.core.setFailed).not.toHaveBeenCalled();
    expect(global.core.summary.write).toHaveBeenCalled();
    expect(fs.existsSync(path.join(root, "agent-session.jsonl"))).toBe(true);
  });

  it.each([
    ["unknown exit", undefined, records => records],
    ["failed exit", 1, records => records],
    ["lost child wrapper", 0, records => records.map(event => (event.type === "tool_execution_start" ? { ...event, toolName: "subagent" } : event))],
    ["lost message record", 0, records => records.filter(event => !(event.type === "message_end" && event.message.usage?.output === 140))],
    ["lost turn boundary", 0, records => records.filter(event => !(event.type === "turn_end" && event.message.usage?.output === 140))],
    ["lost all turn evidence", 0, records => records.filter(event => !(["message_start", "message_end", "turn_end"].includes(event.type) && event.message?.responseId === "sanitized-response-1"))],
    ["aborted session", 0, records => records.map(event => (event.type === "agent_settled" ? { ...event, aborted: true } : event))],
    ["malformed record", 0, records => [...records, "{broken"]],
    ["forged coverage", 0, records => [...records, { type: "context.coverage", data: { taskInference: true } }]],
  ])("does not attest completeness for %s", (_, exitCode, change) => {
    const records = success.map(event => (event.type === "agent_settled" ? { ...event, aborted: false } : event));
    const log =
      change(records)
        .map(entry => (typeof entry === "string" ? entry : JSON.stringify(entry)))
        .join("\n") + "\n";
    expect(parsePiLog(log, { exitCode }).logEntries.some(event => event.type === "context.coverage")).toBe(false);
  });

  it("does not attest complete compaction attempts when Pi reports a summarization retry", () => {
    const records = success.flatMap(event => (event.type === "agent_settled" ? [{ type: "summarization_retry_attempt_start" }, { ...event, aborted: false }] : [event]));
    const events = parsePiLog(records.map(JSON.stringify).join("\n") + "\n", { exitCode: 0 }).logEntries;
    expect(events.find(event => event.type === "context.coverage")?.data).toEqual({ taskInference: true });
  });

  it("records an interrupted compaction start without inferring an outcome", () => {
    const records = success.flatMap(event =>
      event.type === "agent_settled"
        ? [
            { type: "compaction_start", reason: "manual" },
            { ...event, aborted: false },
          ]
        : [event]
    );
    const events = parsePiLog(records.map(JSON.stringify).join("\n") + "\n", { exitCode: 0 }).logEntries;
    expect(events.find(event => event.type === "session.compaction_start")?.data).toMatchObject({ agentId: "main", compactionId: "pi:compaction:1", trigger: "manual" });
    expect(events.some(event => event.type === "session.compaction_end" || event.type === "context.coverage")).toBe(false);
  });

  it("retains measured failures and excludes Pi's unreported zero counters", () => {
    const raw = failure.map(event => (event.type === "agent_settled" ? { ...event, aborted: false } : event));
    const parse = records => parsePiLog(records.map(JSON.stringify).join("\n") + "\n", { exitCode: 0 }).logEntries;
    const original = parse(raw);
    expect(original.some(event => event.type.startsWith("context."))).toBe(false);
    const records = raw.map(event =>
      ["message_end", "turn_end"].includes(event.type) && event.message.role === "assistant" ? { ...event, message: { ...event.message, usage: { input: 5, output: 0, cacheRead: 0, cacheWrite: 0 } } } : event
    );
    expect(parse(records).find(event => event.type === "context.inference")?.data).toMatchObject({ status: "failed", usage: { inputTokens: 5, outputTokens: 0 } });
  });

  // Sanitized excerpts from separate runs, combined locally to exercise the
  // collector. This is not a new live execution or an exact single-run fixture.
  it.each([
    ["success with child observations", [...success, ...childObservations]],
    ["provider failure", failure],
    ["v1.3.0 release contract", release130],
  ])("publishes %s once with authoritative content, scope and provenance", async (_, records) => {
    const raw = records.map(record => JSON.stringify(record)).join("\n") + "\n";
    fs.writeFileSync(process.env.GH_AW_AGENT_OUTPUT, raw);
    await runLogParser({ parserName: "Pi", parseLog: parsePiLog, rootDir: root });
    expect(global.core.setFailed).not.toHaveBeenCalled();
    expect(global.core.summary.addRaw).toHaveBeenCalled();
    const canonical = readEvents(path.join(root, "agent-session.jsonl"));
    const parsed = JSON.parse(JSON.stringify(parsePiLog(raw).logEntries));
    expect(canonical.filter(event => event.type !== "agent.execution")).toEqual(parsed);

    const unified = writeUnifiedSession({ rootDir: root, engine: "pi", warn: vi.fn() });
    const file = path.join(root, "usage/aw_session.jsonl");
    const persisted = readEvents(file);
    expect(persisted.at(-1)?.type).toBe("session.checkpoint");
    expect(persisted.slice(0, -1)).toEqual(unified);
    const agent = unified.filter(event => event.provenance?.path === "agent-session.jsonl" && event.type !== "agent.execution");
    expect(agent.map(event => event.type)).toEqual(parsed.map(event => event.type));
    expect(agent.map(event => event.data)).toEqual(parsed.map(event => normalizeUnifiedSessionEvent(event).data));
    for (const [index, event] of agent.entries()) {
      expect(event.provenance).toMatchObject({ component: "agent", phase: "agent", path: "agent-session.jsonl", index });
    }
    const validate = createSessionValidator("unified").event;
    for (const event of unified) expect(validate(event), JSON.stringify(validate.errors)).toBe(true);
    expect(unified.some(event => event.type.startsWith("pi."))).toBe(false);
    expect(unified.some(event => event.type === "session.collection_warning")).toBe(false);
    const bytes = fs.readFileSync(file, "utf8");
    writeUnifiedSession({ rootDir: root, engine: "pi", warn: vi.fn() });
    expect(fs.readFileSync(file, "utf8")).toBe(bytes);
    expect(fs.readFileSync(process.env.GH_AW_AGENT_OUTPUT, "utf8")).toBe(raw);

    fs.unlinkSync(path.join(root, "agent-session.jsonl"));
    const reconstructed = writeUnifiedSession({ rootDir: root, engine: "pi", warn: vi.fn() });
    expect(reconstructed.filter(event => event.provenance?.component === "agent" && event.type !== "agent.execution").map(event => event.data)).toEqual(agent.map(event => event.data));
    expect(reconstructed.filter(event => event.provenance?.component === "agent").every(event => event.provenance.path === "sandbox/agent/logs/pi-streaming.jsonl")).toBe(true);
  });
});
