const { analyzeInvocationEvidence } = require("./invocation_evidence_graders.cjs");
const { createSessionLookups } = require("./grader_session.cjs");
const { normalizeUnifiedSessionEvent } = require("./unified_session_payload.cjs");
const { normalizeClaudeSession } = require("./claude_session.cjs");
const { normalizeCopilotSession } = require("./copilot_session.cjs");
const { parsePrettyPrintFormat } = require("./parse_copilot_log.cjs");
const { transformPiV3Entries } = require("./pi_session.cjs");
const { subagents } = require("./fixtures/claude_ci_subagents.cjs");
const { mergeSessionSources } = require("./unified_session.cjs");
const { serializeSessionArtifact } = require("./session_artifact.cjs");
const { createSessionValidator } = require("./scripts/validate_session.cjs");

const source = { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 0 };
const event = (type, data, envelope = {}, provenance = {}) => ({ ...envelope, type, data, provenance: { ...source, ...provenance } });
const normalized = events => events.map((e, index) => ({ ...normalizeUnifiedSessionEvent(e), provenance: { ...source, index } }));
const analyze = events => analyzeInvocationEvidence(createSessionLookups(events));
const start = (id, fields = {}) => event("tool.execution_start", { toolCallId: id, ...fields });
const end = (id, fields = {}) => event("tool.execution_complete", { toolCallId: id, ...fields });
const launch = (target, fields = {}, envelope = {}) => event("subagent.started", fields, { agentId: target, ...envelope });
const terminal = (target, fields = {}, type = "subagent.completed") => event(type, fields, { agentId: target });

describe("native invocation evidence", () => {
  it("measures result-bearing completions over distinct identifiable starts, not successful calls", () => {
    const records = [
      start("failed"),
      end("failed", { success: false, error: "PRIVATE_FAILURE" }),
      start("empty"),
      end("empty", { success: true, output: "" }),
      start("false"),
      end("false", { result: false }),
      start("code"),
      end("code", { exitCode: 0 }),
      start("status"),
      end("status", { success: true, durationMs: 2 }),
      start("pending"),
      event("tool.execution_update", { toolCallId: "pending", output: "partial" }),
      start("empty"),
      end("empty", { success: true, output: "" }),
      end("orphan", { result: "orphan" }),
      end(null, { toolName: "read", result: "no ID" }),
      start("   ", { toolName: "read" }),
      start("***REDACTED***", { toolName: "read" }),
      event("mcp.tool_call", { toolCallId: "pending", toolName: "read" }),
      event("tool.execution_start", { toolCallId: "other" }, {}, { phase: "detection" }),
      event("tool.execution_complete", { toolCallId: "pending", output: "cross-component" }, {}, { component: "gateway" }),
    ];
    const grade = analyze(records)["tool-result-coverage"];
    expect(grade).toMatchObject({
      value: 4 / 6,
      diagnostics: { numerator: 4, denominator: 6, duplicateStarts: 1, duplicateTerminals: 1, orphanTerminals: 1, unidentifiedStarts: 2, unidentifiedTerminals: 1, missingTerminals: 1, missingResults: 1 },
    });

    expect(JSON.stringify(grade)).not.toContain("PRIVATE_FAILURE");
  });

  describe("root-agent-turns", () => {
    const sessionStart = id => ({ type: "session.start", data: { sessionId: id } });
    const turn = (id, fields = {}, metadata = {}) => ({ type: "assistant.turn_end", data: { turnId: id, ...fields }, ...metadata });
    const copilot = (records, extra = {}) => ({ ...source, ...extra, events: normalizeCopilotSession(records) });
    const validate = createSessionValidator("unified").event;
    function fromSources(...sources) {
      const text = serializeSessionArtifact(mergeSessionSources(sources, "copilot"), [], { secretValues: [] });
      const events = text
        .trimEnd()
        .split("\n")
        .map(line => JSON.parse(line));
      for (const e of events) expect(validate(e), JSON.stringify(validate.errors)).toBe(true);
      return analyze(events)["root-agent-turns"];
    }

    it("counts distinct finalized root turns from the serialized Copilot producer, not children or aggregates", () => {
      const end = turn("0", {}, { id: "final-0" });
      const grade = fromSources(
        copilot([
          sessionStart("root"),
          { type: "assistant.turn_start", data: { turnId: "0" } },
          end,
          end,
          turn("0", {}, { agentId: "child" }),
          turn("child-only", { parentToolCallId: "launcher" }),
          turn("1"),
          { type: "assistant.message", data: { content: "prose", turnId: "not-an-end" } },
          { type: "session.result", data: { numTurns: 99 } },
        ])
      );
      expect(grade).toMatchObject({ value: 2, diagnostics: { finalizedRootTurns: 2, duplicateEnds: 1, excludedChildEnds: 2 } });
      expect(fromSources(copilot([sessionStart("root"), turn("child-only", {}, { agentId: "child" })])).value).toBeNull();
      expect(fromSources(copilot([sessionStart("root"), { type: "session.result", data: { numTurns: 7 } }])).value).toBeNull();
    });

    it("counts reused turn IDs across independent fresh session/attempt scopes but rejects overlapping sessions", () => {
      const first = copilot([sessionStart("first"), turn("0")], { attemptId: "harness:1" });
      expect(fromSources(first, copilot([sessionStart("second"), turn("0")], { attemptId: "harness:2" })).value).toBe(2);
      expect(fromSources(first, copilot([sessionStart("first"), turn("0")], { attemptId: "harness:2" }))).toMatchObject({ value: null, message: /colliding/ });
      expect(fromSources(first, copilot([sessionStart("first"), turn("0")], { path: "other.jsonl" }))).toMatchObject({ value: null, message: /colliding/ });
    });

    it.each([
      ["no start", [turn("0")]],
      ["missing turn ID despite an event ID", [sessionStart("s"), turn(undefined, {}, { id: "event-not-turn" })]],
      ["wrong session ID", [sessionStart("s"), turn("0", { sessionId: "other" })]],
      ["end before root anchor", [turn("0"), sessionStart("s")]],
      ["two roots for one source", [sessionStart("s"), sessionStart("other"), turn("0")]],
      ["resume", [sessionStart("s"), { type: "session.resume", data: { sessionId: "s" } }, turn("0")]],
      ["conflicting end identities", [sessionStart("s"), turn("0", {}, { id: "one" }), turn("0", {}, { id: "two" })]],
      ["colliding event identity", [sessionStart("s"), turn("0", {}, { id: "one" }), turn("1", {}, { id: "one" })]],
      ["conflicting actor", [sessionStart("s"), turn("0"), turn("1", { agentId: "something" }, { agentId: "other" })]],
      ["partial turn", [sessionStart("s"), turn("0"), { type: "assistant.turn_start", data: { turnId: "1" } }]],
      ["collector warning", [sessionStart("s"), turn("0"), { type: "session.collection_warning", data: { code: "malformed_jsonl" } }]],
    ])("returns unavailable rather than a guessed count on %s", (_label, records) => {
      expect(fromSources(copilot(records))).toMatchObject({ value: null, message: /unavailable/ });
    });

    it("does not adopt Copilot actor semantics for unknown native producers", () => {
      expect(fromSources({ ...source, events: [sessionStart("s"), { type: "session.init", data: { sourceEngine: "custom", sessionId: "s" } }, turn("0")] })).toMatchObject({ value: null, message: /not bound/ });
    });
  });

  it("separates parallel sibling calls and a grandchild using real normalized Claude scope", () => {
    const session = normalized(normalizeClaudeSession(subagents));
    const omitSiblingResult = session.filter(e => !(e.type === "tool.execution_complete" && e.data.agentId === "agent-b" && e.data.toolCallId === "reused-tool"));
    expect(analyze(omitSiblingResult)).toMatchObject({
      "tool-result-coverage": { value: 6 / 7, diagnostics: { numerator: 6, denominator: 7 } },
      "subagent-trace-coverage": { value: 2 / 3, diagnostics: { numerator: 2, denominator: 3 } },
      "recursion-depth": { value: 2 },
      "subagent-fanout": { value: 2 },
    });
  });

  it("does not correlate across a different path, attempt, startup, session, actor or parent call", () => {
    const base = { toolCallId: "same", toolName: "read", sessionId: "s1", parentToolCallId: "p1", agentId: "a1" };
    const scope = { attemptId: "harness:1", startupAttemptId: "startup:1" };
    const pairs = [
      [{}, {}],
      [{ sessionId: "s2" }, {}],
      [{ agentId: "a2" }, {}],
      [{ parentToolCallId: "p2" }, {}],
      [{ parentToolUseId: "u" }, {}],
      [{}, { path: "other.log" }],
      [{}, { attemptId: "harness:2" }],
      [{}, { startupAttemptId: "startup:2" }],
    ];
    const records = pairs.map(([fields, scopeFields]) => event("tool.execution_start", { ...base, ...fields }, {}, { ...scope, ...scopeFields }));
    records.push(event("tool.execution_complete", { ...base, output: 0 }, {}, scope));
    expect(analyze(records)["tool-result-coverage"]).toMatchObject({ value: 1 / 8, diagnostics: { denominator: 8, missingTerminals: 7 } });
    expect(analyze([start("x"), end("x", { parentToolUseId: null, result: 0 })])["tool-result-coverage"]).toMatchObject({ value: 0, diagnostics: { orphanTerminals: 1 } });
    expect(analyze(normalized([end("x", { output: 1 }), start("x")]))["tool-result-coverage"]).toMatchObject({ value: 0, diagnostics: { orphanTerminals: 1 } });
  });

  it("recognizes CLI target envelopes and invocation IDs, not payload caller or same-name siblings", () => {
    const session = normalized(
      normalizeCopilotSession([
        launch("parent", { agentName: "reader", parentId: null }),
        launch("child-a", { invocationId: "invoke-a", agentName: "reader", agentId: "parent", parentId: "parent" }),
        launch("child-b", { invocationId: "invoke-b", agentName: "reader", agentId: "parent", parentId: "parent" }),
        terminal("parent", { agentName: "reader", cancelled: true }),
        terminal("child-b", { agentId: "parent", agentName: "reader" }, "subagent.failed"),
        terminal("new", { agentId: "parent", agentName: "reader" }),
      ])
    );
    expect(analyze(session)).toMatchObject({
      "subagent-trace-coverage": { value: 2 / 3, diagnostics: { numerator: 2, denominator: 3, orphanTerminals: 1 } },
      "subagent-fanout": { value: 1 },
      "recursion-depth": { value: null },
    });
  });

  it("keeps child invocation IDs scoped to the caller, location, and retry", () => {
    const spawn = (type, caller, path, attemptId) => event(type, { agentId: caller, invocationId: "same-invocation" }, { agentId: "same-target" }, { path, attemptId });
    const launches = [
      ["a", "log-1", "harness:1"],
      ["b", "log-1", "harness:1"],
      ["a", "log-2", "harness:1"],
      ["a", "log-1", "harness:2"],
    ];
    const grade = analyze([...launches.map(args => spawn("subagent.started", ...args)), spawn("subagent.completed", ...launches[2])])["subagent-trace-coverage"];
    expect(grade).toMatchObject({ value: 1 / 4, diagnostics: { denominator: 4, numerator: 1 } });
  });

  it("distinguishes no observed population from anonymous, legacy, and orphan records", () => {
    const pretty = normalized(parsePrettyPrintFormat("● Bash\n    └ observed output"));
    expect(analyze([])["tool-result-coverage"]).toMatchObject({ value: null, message: /not applicable/ });
    const absent = event("session.collection", { absentComponents: ["agent"] }, {}, { component: "collector", phase: "conclusion" });
    expect(analyze([absent])["subagent-fanout"]).toMatchObject({ value: null, message: /not collected/ });
    expect(analyze(pretty)["tool-result-coverage"]).toMatchObject({ value: null, message: /unavailable/, diagnostics: { denominator: 0, unidentifiedStarts: 1 } });
    expect(analyze([terminal("orphan")])["subagent-trace-coverage"]).toMatchObject({ value: null, message: /unavailable/, diagnostics: { denominator: 0, orphanTerminals: 1 } });
    const pi = normalized(
      transformPiV3Entries([
        { type: "gh_aw_subagent_dispatch", agent: "reader" },
        { type: "gh_aw_subagent_result", agent: "reader", outcome: "completed" },
        { type: "gh_aw_subagent_dispatch", agent: "reader", invocation_id: "native" },
        { type: "gh_aw_subagent_result", agent: "reader", invocation_id: "native", outcome: "failed" },
      ])
    );
    expect(analyze(pi)).toMatchObject({
      "subagent-trace-coverage": { value: 1, diagnostics: { denominator: 1, unidentifiedStarts: 1, unidentifiedTerminals: 1 } },
      "recursion-depth": { value: null },
      "subagent-fanout": { value: null },
    });
  });

  it("refuses conflicting starts, contradictory results and ambiguous target-only terminals", () => {
    expect(analyze([start("x", { input: 1 }), start("x", { input: 2 }), end("x", { output: 0 })])["tool-result-coverage"]).toMatchObject({ value: null, diagnostics: { denominator: 1, conflictingStarts: 1 } });
    expect(analyze([start("x"), end("x", { output: 0 }), end("x", { output: 1 })])["tool-result-coverage"]).toMatchObject({ value: null, diagnostics: { conflictingTerminals: 1 } });
    const starts = [launch("one-actor", { invocationId: "first", spawnDepth: 1 }), launch("one-actor", { invocationId: "second", spawnDepth: 1 })];
    expect(analyze([...starts, terminal("one-actor", { invocationId: "second" }), terminal("one-actor", { invocationId: "second" })])["subagent-trace-coverage"]).toMatchObject({
      value: 0.5,
      diagnostics: { duplicateTerminals: 1, denominator: 2 },
    });
    expect(analyze([...starts, terminal("one-actor")])["subagent-trace-coverage"]).toMatchObject({ value: null, diagnostics: { conflictingTerminals: 1 } });
    expect(analyze([launch("child"), terminal("child", { invocationId: "a" }), terminal("child", { invocationId: "b" })])["subagent-trace-coverage"]).toMatchObject({ value: null, diagnostics: { conflictingTerminals: 1 } });
    expect(analyze([launch("child", { spawnDepth: 1 }), terminal("child"), terminal("child", { cancelled: true })])).toMatchObject({
      "subagent-trace-coverage": { value: null, diagnostics: { conflictingTerminals: 1 } },
      "recursion-depth": { value: 1 },
      "subagent-fanout": { value: 1 },
    });
  });

  it("requires explicit topology for every start; envelope parentId is an event edge", () => {
    const known = launch("a", { spawnDepth: 1 });
    for (const ambiguous of [launch("b", {}, { parentId: "a" }), launch("b", { parentId: "unknown" }), launch("b", { spawnDepth: -1 }), launch("b", { spawnDepth: 1, parentId: "a" })]) {
      expect(analyze([known, ambiguous])).toMatchObject({ "subagent-fanout": { value: null }, "recursion-depth": { value: null } });
    }
    expect(analyze([launch("a", { parentToolUseId: null }), launch("b", { parentId: "a" })])).toMatchObject({ "subagent-fanout": { value: 1 }, "recursion-depth": { value: null } });
  });
});
