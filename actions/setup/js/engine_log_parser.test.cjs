import { afterEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import vm from "node:vm";
import { loadEngineLogParser, normalizeEngineLogEntries, normalizeEngineSessionEvents, parseBehaviorLog } from "./engine_log_parser.cjs";
import { mergeSessionSources, parseEngineSession } from "./unified_session.cjs";
import { parseCustomLog } from "./parse_custom_log.cjs";

function mockDeclaredParser(engine, parse) {
  vi.spyOn(fs, "existsSync").mockImplementation(filename => !String(filename).endsWith("_log_parser.cjs"));
  vi.spyOn(fs, "realpathSync").mockImplementation(filename => String(filename));
  vi.spyOn(fs, "readFileSync").mockImplementation(filename =>
    String(filename).endsWith("engines.json")
      ? JSON.stringify({ engines: [{ id: engine, import: `github/gh-aw/.github/workflows/shared/${engine}.md@v1` }] })
      : `---\nengine:\n  id: ${engine}\n  behavior:\n    log-parser: |\n      function parseLog() {}\n---\n`
  );
  vi.spyOn(vm, "compileFunction").mockReturnValue(() => parse);
}

describe("Declared custom engine log parsers", () => {
  afterEach(() => vi.restoreAllMocks());

  it("rejects physically escaping definitions before compiling their parser code", () => {
    vi.spyOn(fs, "realpathSync").mockReturnValue("/untrusted-artifacts/cursor.md");
    const compile = vi.spyOn(vm, "compileFunction");
    expect(loadEngineLogParser("cursor")).toBeUndefined();
    expect(compile).not.toHaveBeenCalled();
  });

  it("surfaces catalog read and JSON errors with context and preserves their causes", () => {
    vi.spyOn(fs, "existsSync").mockImplementation(filename => String(filename).endsWith("engines.json"));
    const read = vi.spyOn(fs, "readFileSync").mockReturnValue("not JSON");
    expect(() => loadEngineLogParser("cursor")).toThrow("Invalid engine parser catalog");
    const cause = new Error("read denied");
    read.mockImplementation(() => {
      throw cause;
    });
    try {
      loadEngineLogParser("cursor");
      throw new Error("Expected read failure");
    } catch (error) {
      expect(error.message).toContain("Failed to read engine parser definition");
      expect(error.cause).toBe(cause);
    }
  });

  it("reports malformed optional terminal JSON without dropping the captured engine text", () => {
    const warning = vi.fn();
    if (global.core?.warning) vi.spyOn(global.core, "warning").mockImplementation(warning);
    else vi.spyOn(console, "error").mockImplementation(warning);
    vi.spyOn(vm, "compileFunction").mockReturnValue(() => content => ({ logEntries: [{ type: "assistant", message: { content } }] }));
    const parsed = parseBehaviorLog('Assistant: Captured answer\n{"malformed":', "crush");
    expect(parsed.logEntries.some(event => event.type === "assistant.message" && event.data.content.includes("Captured answer"))).toBe(true);
    expect(warning).toHaveBeenCalledWith(expect.stringContaining("Malformed terminal JSON"));
  });

  it.each(["cursor", "crush"])("dispatches %s plaintext through its catalogued behavior and normalizes the result", engine => {
    const content = '[INFO] infrastructure\nAssistant: First answer\nSecond line\n{"type":"result","num_turns":1,"usage":{"output_tokens":0}}\n';
    expect(loadEngineLogParser(engine)).toBeTypeOf("function");
    const events = parseEngineSession(content, engine);
    expect(events.filter(event => event.type === "assistant.message")).toHaveLength(1);
    expect(events.find(event => event.type === "assistant.message").data.content).toMatch(/^Assistant: First answer\nSecond line\n?$/);
    expect(events.filter(event => event.type === "session.result")).toMatchObject([{ data: { numTurns: 1, usage: { output_tokens: 0 } } }]);
    expect(JSON.stringify(events.filter(event => event.type === "assistant.message"))).not.toContain("num_turns");
    expect(events.some(event => event.type.startsWith("tool."))).toBe(false);
    expect(parseCustomLog(content, engine).logEntries).toEqual(parseBehaviorLog(content, engine).logEntries);
  });

  it("preserves Crush assistant statements instead of accepting only a synthetic Claude result", () => {
    const text = "I'll execute the smoke tests efficiently.Smoke test completed. Overall status: **FAIL**.";
    const events = parseEngineSession(`[crush-harness] resolved executable\n${text}\n{"type":"result","num_turns":1,"usage":{"input_tokens":0,"output_tokens":0}}\n`, "crush");
    expect(events.filter(event => event.type === "assistant.message")).toHaveLength(1);
    expect(events.find(event => event.type === "assistant.message").data.content.replace(/\n$/, "")).toBe(text);
  });

  it("retains Cursor plaintext attribution through unified session compaction", () => {
    const content = "Assistant: Real answer\nSecond line\n";
    const events = parseEngineSession(content + '{"type":"result","num_turns":1}\n', "cursor");
    const answer = events.find(event => event.type === "assistant.message");
    expect(answer.data).toEqual({ sourceEngine: "cursor", content });
    const unified = mergeSessionSources([{ component: "agent", phase: "agent", path: "agent-stdio.log", events }]);
    expect(unified.find(event => event.type === "assistant.message").data).toEqual(answer.data);
    expect(unified.find(event => event.type === "session.result").data).toEqual({ numTurns: 1 });
    expect(unified.some(event => event.type === "session.init")).toBe(false);
  });

  it("retains failed Cursor startup output as diagnostics, not an assistant answer", () => {
    const content = "2026.10.14-941492e\nAPI key is invalid.\n[cursor-harness] Cursor Agent execution failed with exit code 1\n";
    const events = parseEngineSession(content, "cursor");
    expect(events.some(event => event.type === "assistant.message")).toBe(false);
    expect(events.filter(event => event.type === "cursor.diagnostic")).toEqual([{ type: "cursor.diagnostic", data: { sourceEngine: "cursor", content } }]);
    expect(events.some(event => event.type === "session.init" || event.type.startsWith("tool."))).toBe(false);
    const unified = mergeSessionSources([{ component: "agent", phase: "agent", path: "agent-stdio.log", events }], "cursor");
    expect(unified.find(event => event.type === "cursor.diagnostic").data).toEqual(events[0].data);
    expect(parseEngineSession("Assistant: The harness failed with exit code 1.\n", "cursor").some(event => event.type === "assistant.message")).toBe(true);
    expect(parseEngineSession("Example:\n```\n[cursor-harness] Cursor Agent execution failed with exit code 1\n```\n", "cursor").some(event => event.type === "assistant.message")).toBe(true);
  });

  it("preserves a framed Cursor answer before a later harness failure", () => {
    const content = 'Assistant: Real answer\n{"type":"result","num_turns":1}\n[cursor-harness] spawnSync cursor-agent ENOENT\n';
    const events = parseEngineSession(content, "cursor");
    // Startup prose alone is not evidence of an answer; the earlier result is.
    expect(events.filter(event => event.type === "assistant.message")).toEqual([{ type: "assistant.message", data: { sourceEngine: "cursor", content: "Assistant: Real answer\n" } }]);
    expect(events.filter(event => event.type === "session.result")).toMatchObject([{ data: { numTurns: 1 } }]);
    expect(events.filter(event => event.type === "cursor.diagnostic")).toEqual([{ type: "cursor.diagnostic", data: { sourceEngine: "cursor", content: "[cursor-harness] spawnSync cursor-agent ENOENT\n" } }]);
    const unified = mergeSessionSources([{ component: "agent", phase: "agent", path: "agent-stdio.log", events }], "cursor");
    expect(unified.find(event => event.type === "assistant.message").data.content).toBe("Assistant: Real answer\n");
  });

  it.each([
    "GH_AW_PROMPT is required",
    "ENOENT: no such file or directory, open '/workspace/prompt.md'",
    "EACCES: permission denied, open '/workspace/prompt.md'",
    "spawnSync cursor-agent ENOENT",
    "Unsupported Cursor Agent architecture: riscv64",
    "Cursor Agent download checksum did not match",
    "Cursor Agent executable was not found in the release archive",
    "Cursor Agent download failed with exit code 22",
    "Cursor Agent extraction failed with exit code 2",
    "Cursor Agent verification failed with exit code unknown",
    "Cursor Agent execution failed with exit code 1",
  ])("retains the actual Cursor harness failure diagnostic: %s", failure => {
    const content = `2026.10.14-941492e\n[cursor-harness] ${failure}\n`;
    const events = parseEngineSession(content, "cursor");
    expect(events).toEqual([{ type: "cursor.diagnostic", data: { sourceEngine: "cursor", content } }]);
    expect(parseEngineSession(`[cursor-harness] ${failure}\n`, "cursor")).toEqual([{ type: "cursor.diagnostic", data: { sourceEngine: "cursor", content: `[cursor-harness] ${failure}\n` } }]);
  });

  it.each(["```", "~~~"])("preserves fenced Cursor harness failures as literal answer text (%s)", fence => {
    const content = `Example:\n${fence}\n[cursor-harness] ENOENT: no such file or directory, open '/workspace/prompt.md'\n[cursor-harness] Cursor Agent execution failed with exit code 1\n${fence}\n`;
    expect(parseEngineSession(content, "cursor")).toEqual([{ type: "assistant.message", data: { sourceEngine: "cursor", content } }]);
  });

  it("does not let an earlier Cursor harness failure demote a later framed answer", () => {
    const content = '2026.10.14-941492e\n[cursor-harness] GH_AW_PROMPT is required\nAssistant: Recovered answer\n{"type":"result","num_turns":1}\n';
    const events = parseEngineSession(content, "cursor");
    expect(events.find(event => event.type === "cursor.diagnostic").data.content).toBe("2026.10.14-941492e\n[cursor-harness] GH_AW_PROMPT is required\n");
    expect(events.filter(event => event.type === "assistant.message")).toEqual([{ type: "assistant.message", data: { sourceEngine: "cursor", content: "Assistant: Recovered answer\n" } }]);
  });

  it("preserves native Cursor answers and reports a later harness failure", () => {
    const records = [
      { type: "system", subtype: "init", session_id: "session" },
      { type: "assistant", message: { content: [{ type: "text", text: "Native answer" }] } },
      { type: "result", subtype: "success", session_id: "session", result: "Native answer" },
    ];
    const events = parseEngineSession(records.map(JSON.stringify).join("\n") + "\n[cursor-harness] Cursor Agent execution failed with exit code 1\n", "cursor");
    expect(events.find(event => event.type === "assistant.message").data.content).toBe("Native answer");
    expect(events.find(event => event.type === "session.result")).toBeDefined();
    expect(events.find(event => event.type === "cursor.diagnostic").data.content).toBe("[cursor-harness] Cursor Agent execution failed with exit code 1\n");
  });

  it("does not turn arbitrary unknown plaintext into assistant output", () => {
    expect(loadEngineLogParser("../cursor")).toBeUndefined();
    expect(loadEngineLogParser("unknown-engine")).toBeUndefined();
    expect(parseBehaviorLog("PRIVATE_PROMPT", "unknown-engine")).toBeUndefined();
    expect(parseEngineSession("PRIVATE_PROMPT", "unknown-engine")).toEqual([]);
  });

  it("does not expose a parser for the withdrawn Atomic engine", () => {
    expect(loadEngineLogParser("atomic")).toBeUndefined();
  });

  it("recognizes persisted mixed transcripts before selecting a plaintext behavior", () => {
    const entries = [
      { type: "system", subtype: "init", model: "model" },
      { type: "assistant", message: { content: [{ type: "text", text: "saved answer" }] } },
      { type: "agent.execution", data: { categories: [], errorCodes: [], errorTypes: [], exitCode: 0 } },
    ];
    const events = parseEngineSession(entries.map(JSON.stringify).join("\n"), "cursor");
    expect(events.filter(event => event.type === "assistant.message")).toMatchObject([{ data: { content: "saved answer" } }]);
    expect(events.find(event => event.type === "session.init").data.sourceEngine).toBe("cursor");
    expect(events.filter(event => event.type === "agent.execution")).toHaveLength(1);
    expect(events.find(event => event.type === "agent.execution")).toEqual(entries[2]);
    expect(events.find(event => event.type === "assistant.message").data.content).not.toContain('{"type"');
  });

  it("preserves canonical observations and correlates legacy tools without inventing success", () => {
    const canonical = { type: "assistant.message", id: "canonical", data: { content: "canonical", refusal: true } };
    const input = [
      canonical,
      { type: "assistant", message: { content: [{ type: "tool_use", id: "call", name: "bash", input: { command: "pwd" } }] } },
      { type: "user", message: { content: [{ type: "tool_result", tool_use_id: "call", content: "output" }] } },
      { type: "user", message: { content: [{ type: "tool_result", tool_use_id: "failed", content: "error", is_error: true }] } },
    ];
    const original = structuredClone(input);
    const events = normalizeEngineLogEntries(input, "cursor");
    expect(events[0]).toEqual(canonical);
    expect(events.find(event => event.type === "tool.execution_complete" && event.data.toolCallId === "call").data).toMatchObject({ toolName: "bash", output: "output" });
    expect(events.find(event => event.type === "tool.execution_complete" && event.data.toolCallId === "call").data.success).toBeUndefined();
    expect(events.find(event => event.type === "tool.execution_complete" && event.data.toolCallId === "failed").data.success).toBe(false);
    expect(input).toEqual(original);
  });

  it("routes saved-observation migration and projection through the selected adapter only", () => {
    const canonical = { type: "assistant.message", data: { content: "exact answer", nativeExtra: [false, 0, null] } };
    const records = [{ type: "pi.agent_settled", data: {} }, canonical];
    const project = vi.fn(event => ({ ...event, data: { observed: true } }));
    expect(normalizeEngineSessionEvents(records, "pi", project)).toEqual([{ type: "session.idle", data: { observed: true } }, canonical]);
    expect(project).toHaveBeenCalledTimes(1);
    for (const engine of ["claude", "copilot", "gemini", "aider", "custom", "unknown-engine"]) {
      expect(normalizeEngineSessionEvents(records, engine, project)).toBe(records);
    }
    expect(project).toHaveBeenCalledTimes(1);
    expect(records[0].type).toBe("pi.agent_settled");
  });

  it("keeps engine-owned modules out of shared collector and CLI imports", () => {
    for (const file of ["unified_session.cjs", "session_cli.cjs", "engine_log_parser.cjs"]) {
      const source = fs.readFileSync(new URL(`./${file}`, import.meta.url), "utf8");
      expect(source).not.toMatch(/require\s*\(\s*["']\.\/(?:pi_session|parse_pi_log)\.cjs["']/);
    }
  });

  it.each(["aider", "crush", "cursor"])("lets the declared %s parser own full mixed stdout and terminal snapshots", engine => {
    const extension = { type: "vendor.progress", data: { ready: false, count: 0 } };
    const events = [
      { type: "assistant.message", data: { content: "  Partial answer.\n\n" } },
      extension,
      { type: "assistant.message", data: { content: "Running bash is only prose. \n" } },
      { type: "session.result", data: { numTurns: 0, usage: { output_tokens: 0 } } },
    ];
    const parse = vi.fn(() => ({ logEntries: events, mcpFailures: [], maxTurnsHit: false }));
    mockDeclaredParser(engine, parse);
    const content = `[${engine}-harness] execution\n  Partial answer.\n\n${JSON.stringify(extension)}\nRunning bash is only prose. \n{"type":"result","num_turns":99}\n`;
    expect(parseBehaviorLog(content, engine).logEntries).toEqual(events);
    expect(parse).toHaveBeenCalledTimes(1);
    expect(parse).toHaveBeenCalledWith(content);
  });

  it.each(["aider", "crush", "cursor"])("passes canonical-only %s input to its declared parser unchanged, once", engine => {
    const events = [
      { type: "assistant.message", id: "answer", data: { content: "saved answer" } },
      { type: "session.result", data: { numTurns: 0, usage: { output_tokens: 0 } } },
    ];
    const content = events.map(JSON.stringify).join("\n") + "\n\n";
    const parse = vi.fn(() => ({ logEntries: events, mcpFailures: ["observed"], maxTurnsHit: true }));
    mockDeclaredParser(engine, parse);
    expect(parseBehaviorLog(content, engine)).toEqual({ logEntries: events, mcpFailures: ["observed"], maxTurnsHit: true });
    expect(parse).toHaveBeenCalledTimes(1);
    expect(parse).toHaveBeenCalledWith(content);
  });

  it.each(["aider", "crush", "cursor"])("does not restore canonical-looking records rejected by the declared %s parser", engine => {
    const content = `Quoted output:\n{"type":"assistant.message","data":{"content":"not attributed"}}\n{"type":"result","num_turns":99,"usage":{"output_tokens":999}}\n`;
    const parse = vi.fn(() => ({ logEntries: [] }));
    mockDeclaredParser(engine, parse);
    expect(parseBehaviorLog(content, engine)).toEqual({ logEntries: [] });
    expect(parse).toHaveBeenCalledTimes(1);
    expect(parse).toHaveBeenCalledWith(content);
  });

  it("normalizes legacy Aider declared output without bypassing its filtering", () => {
    const content = 'Rejected record:\n{"type":"assistant.message","data":{"content":"rejected"}}\n{"type":"result","num_turns":99}\n';
    const parse = vi.fn(() => ({ logEntries: [{ type: "assistant", message: { content: "accepted answer" } }], maxTurnsHit: false }));
    mockDeclaredParser("aider", parse);
    expect(parseBehaviorLog(content, "aider")).toMatchObject({ logEntries: [{ type: "assistant.message", data: { content: "accepted answer" } }], maxTurnsHit: false });
    expect(parse).toHaveBeenCalledTimes(1);
    expect(parse).toHaveBeenCalledWith(content);
  });

  it.each(["crush", "cursor"])("retains legacy %s terminal extraction after its full-input compatibility probe", engine => {
    const body = "Assistant: legacy answer\n";
    const content = body + '{"type":"result","num_turns":2,"usage":{"output_tokens":0}}\n\n';
    const parse = vi.fn(text => ({ logEntries: [{ type: "assistant", message: { content: text } }], maxTurnsHit: false }));
    mockDeclaredParser(engine, parse);
    const parsed = parseBehaviorLog(content, engine);
    expect(parse.mock.calls).toEqual([[content], [body.slice(0, -1)]]);
    expect(parsed.logEntries).toMatchObject([
      { type: "assistant.message", data: { content: body.slice(0, -1) } },
      { type: "session.result", data: { numTurns: 2, usage: { output_tokens: 0 } } },
    ]);
    expect(parsed.maxTurnsHit).toBe(false);
  });

  it.each(["custom-engine"])("keeps generic %s parsing after canonical preflight and terminal extraction", engine => {
    const parse = vi.fn(text => ({ logEntries: [{ type: "assistant", message: { content: text } }] }));
    mockDeclaredParser(engine, parse);
    const saved = { type: "assistant.message", data: { content: "saved answer" } };
    expect(parseBehaviorLog(JSON.stringify(saved), engine).logEntries).toEqual([saved]);
    expect(parse).not.toHaveBeenCalled();
    expect(parseBehaviorLog('Assistant: answer\n{"type":"result","num_turns":3,"usage":{"output_tokens":0}}\n', engine).logEntries).toMatchObject([
      { type: "assistant.message", data: { content: "Assistant: answer" } },
      { type: "session.result", data: { numTurns: 3, usage: { output_tokens: 0 } } },
    ]);
    expect(parse).toHaveBeenCalledTimes(1);
    expect(parse).toHaveBeenCalledWith("Assistant: answer");
  });

  it("routes mixed Cursor stream records through the declared parser before generic message preflight", () => {
    // Synthetic routing fixture: the engine-owned parser defines native payload mappings.
    const records = [
      { type: "assistant", message: { content: [{ type: "text", text: "Checking.\n" }] } },
      { type: "tool_call", subtype: "started", call_id: "call" },
      { type: "tool_call", subtype: "completed", call_id: "call" },
      { type: "result", num_turns: 99, usage: { output_tokens: 999 } },
    ];
    const events = [
      { type: "assistant.message", data: { content: "Checking.\n" } },
      { type: "tool.execution_start", data: { toolCallId: "call", input: false } },
      { type: "tool.execution_complete", data: { toolCallId: "call", output: 0 } },
    ];
    const content = records.map(JSON.stringify).join("\n");
    const parse = vi.fn(() => ({ logEntries: events, mcpFailures: [], maxTurnsHit: false }));
    mockDeclaredParser("cursor", parse);
    expect(parseEngineSession(content, "cursor")).toEqual(events);
    expect(parse).toHaveBeenCalledExactlyOnceWith(content);
    expect(records.at(-1).usage.output_tokens).toBe(999);
  });

  it("does not mistake quoted canonical JSON inside attributed Kiro commands for the transcript", () => {
    const raw = `kiro-cli 2.27.1\n[kiro-harness] Kiro CLI execution started\n[tool] Running: cat <<'EOF'\n{"type":"assistant.message","data":{"content":false}}\nEOF\n[tool] status: Completed\nObserved answer.`;
    const parser = require("./parse_kiro_log.cjs");
    const expected = [
      { type: "tool.execution_start", data: { input: { command: 'cat <<\'EOF\'\n{"type":"assistant.message","data":{"content":false}}\nEOF' } } },
      { type: "assistant.message", data: { content: "Observed answer." } },
    ];
    const parse = vi.spyOn(parser, "parseKiroLog").mockReturnValue({ logEntries: expected, mcpFailures: [], maxTurnsHit: false, markdown: "" });
    expect(parseBehaviorLog(raw, "kiro").logEntries).toEqual(expected);
    expect(parse).toHaveBeenCalledWith(raw);
  });
});
