import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
const fs = require("node:fs");
const path = require("node:path");
const { createHash } = require("node:crypto");
const { collectUnifiedSession } = require("./unified_session.cjs");
const { serializeSessionArtifact } = require("./session_artifact.cjs");
const { normalizeUnifiedSessionEvent } = require("./unified_session_payload.cjs");
const { computeGraders, DEFAULT_GRADER_IDS } = require("./trace_graders.cjs");
const {
  compactUnifiedSession,
  readCompactUnifiedSession,
  sessionEventPriority,
  leastEssentialSessionEventIndex,
  MAX_COMPACT_SESSION_BYTES,
  MAX_COMPACT_SESSION_EVENTS,
  MAX_COMPACT_STRING_BYTES,
  MAX_SOURCE_LINE_BYTES,
  MAX_SOURCE_SCAN_BYTES,
} = require("./compact_unified_session.cjs");
const event = (type, data) => ({ type, data, timestamp: "2026-10-20T19:00:00Z", provenance: { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 0 } });
const parse = result => (result.session.trim() ? result.session.trim().split("\n").map(JSON.parse) : []);

describe("compact unified session projection", () => {
  it("retains configuration and registry manifest container digests as unverified telemetry", () => {
    const data = { component: "mcp-gateway", imageId: `sha256:${"a".repeat(64)}`, repoDigests: [`ghcr.io/github/gateway@sha256:${"b".repeat(64)}`], runId: "123", runAttempt: "2", evidenceIntegrity: "unverified" };
    expect(parse(compactUnifiedSession([event("runtime.container", { ...data, token: "private-token" })]))[0].data).toEqual(data);
  });

  it("rejects invalid container identities and filters untrusted repo digests", () => {
    const data = { component: "mcp-gateway", imageId: `sha256:${"a".repeat(64)}`, repoDigests: [`ghcr.io/a@sha256:${"b".repeat(64)}`, "private-token", `ghcr.io/a@sha256:${"b".repeat(64)}\n`], runId: "123", runAttempt: "2" };
    for (const invalid of [
      { component: "private-token" },
      { imageId: "private-token" },
      { imageId: `${data.imageId}\n` },
      { component: null },
      { runId: "private-token" },
      { runAttempt: "0" },
      { runAttempt: 2 },
      { runId: undefined },
      { runAttempt: undefined },
    ]) {
      expect(parse(compactUnifiedSession([event("runtime.container", { ...data, ...invalid })]))).toEqual([]);
    }
    const result = compactUnifiedSession([event("runtime.container", data)]);
    expect(parse(result)[0].data).toEqual({
      component: data.component,
      imageId: data.imageId,
      runId: data.runId,
      runAttempt: data.runAttempt,
      repoDigests: [data.repoDigests[0]],
      evidenceIntegrity: "unverified",
    });
    expect(result.session).not.toContain("private-token");
  });

  it("retains executing workflow and allowlisted runtime environment without promoting configured versions", () => {
    const workflowRef = "org/platform/.github/workflows/worker.lock.yml@refs/tags/v1";
    const split = { callerWorkflowRef: "org/app/.github/workflows/caller.yml@refs/heads/main", splitSignature: `sha256:${"a".repeat(64)}`, splitFormatVersion: 1, splitCalleeVersion: "v1.2.3" };
    const result = compactUnifiedSession([
      event("workflow.info", {
        ...split,
        workflowRef,
        workflowSha: "a".repeat(40),
        agentVersion: "configured",
        executionEnvironment: { os: "Linux", architecture: "X64", imageOS: "ubuntu24", imageVersion: "20261201.1", name: "private-name", token: "private-token" },
      }),
    ]);
    expect(parse(result)[0].data).toEqual({
      ...split,
      workflowRef,
      workflowSha: "a".repeat(40),
      agentVersion: "configured",
      executionEnvironment: { os: "Linux", architecture: "X64", imageOS: "ubuntu24", imageVersion: "20261201.1" },
    });
    expect(result.session).not.toContain("private");
  });

  it("preserves invocation decision evidence without retaining question content", () => {
    const data = {
      proposedAttempt: 1,
      outcome: "deny",
      questions: [{ question: 1, outcome: "deny", instructions: "private contents" }],
      latencyMs: 1,
      timestamp: 1000,
      avoidedInvocation: true,
      providerBody: "private body",
    };
    const result = compactUnifiedSession([event("harness.decision", data)]);
    expect(parse(result)[0].data).toMatchObject({ proposedAttempt: 1, outcome: "deny", latencyMs: 1, avoidedInvocation: true, questions: [{ question: 1, outcome: "deny" }] });
    expect(result.session).not.toContain("private");
    expect(sessionEventPriority(event("harness.decision", data))).toBe(4);
  });

  it("preserves durable lineage but excludes historical content", () => {
    const events = [
      event("durable.restore", { engine: "codex", storage: "artifact", status: "restored", runId: "200", runAttempt: "1", parentRunId: "100", artifactId: "999", transcript: "private history" }),
      event("durable.session", { engine: "codex", storage: "artifact", status: "resumed", runId: "200", runAttempt: "1", parentRunId: "100", sessionId: "native-id" }),
    ];
    const result = compactUnifiedSession(events);
    expect(parse(result)).toHaveLength(2);
    expect(parse(result)[1].data).toMatchObject({ status: "resumed", sessionId: "native-id" });
    expect(result.session).not.toContain("private history");
    expect(sessionEventPriority(events[0])).toBe(2);
  });

  it("retains bounded accounting and outcome metadata without mutating the source", () => {
    const events = [
      event("session.format", { version: 1 }),
      event("workflow.info", { engineId: "copilot", model: "auto", awContext: { content: "private context" } }),
      event("usage.report", { aic: 1.5, model: "model", usage: { inputTokens: 10, outputTokens: 3, inputTokensIncludeCache: false, raw: "private usage" }, path: "private path" }),
      event("session.result", { status: "success", numTurns: 2, usage: { totalTokens: 13 }, errors: ["private error"], agentMetrics: { unbounded: "private metrics" } }),
      event("guardrail.admission", { status: "admitted", maxAiCredits: 100 }),
      event("guardrail.daily_aic", { status: "under_budget", exceeded: false, total: 2 }),
      event("workflow.job_result", { jobId: "agent", result: "success", durationMs: 42 }),
      event("execution.result", { outcome: "success", exitCode: 0 }),
      event("safe_output.execution", { type: "create_issue", messageIndex: 2, status: "success", staged: false, operation_outcome: "indeterminate", url: "https://github.com/org/repo/issues/1", body: "private" }),
      event("harness.retry", {
        attempts: 2,
        exitCode: 0,
        attemptResults: [
          { attempt: 1, exitCode: 1, failureClasses: ["rate_limit_error"] },
          { attempt: 2, exitCode: 0, failureClasses: [] },
        ],
        privateOutput: "private retry output",
      }),
      event("grader.result", { value: 1, run: { passed: 1, errors: 0, unbounded: "private run" }, results: ["private results"] }),
      event("memory.push", {
        memoryId: "default",
        jobResult: "failure",
        outcome: "success",
        status: "saved",
        branch: "memory/default",
        commit: "b".repeat(40),
        content: "private memory",
        error: "private error",
      }),
    ];
    const original = JSON.stringify(events);
    const result = compactUnifiedSession(events);
    expect(result.version).toBe(1);
    expect(result.includedEvents).toBe(events.length);
    expect(result.omittedEvents).toBe(0);
    expect(result.truncated).toBe(false);
    const projected = parse(result);
    expect(projected[2].data).toEqual({ aic: 1.5, model: "model", usage: { inputTokens: 10, outputTokens: 3, inputTokensIncludeCache: false } });
    expect(projected[3].data).toEqual({ status: "success", numTurns: 2, usage: { totalTokens: 13 } });
    expect(projected[8].data).toEqual({ type: "create_issue", messageIndex: 2, status: "success", staged: false, operation_outcome: "indeterminate" });
    expect(projected[9].data).toEqual({
      attempts: 2,
      exitCode: 0,
      attemptResults: [
        { attempt: 1, exitCode: 1, failureClasses: ["rate_limit_error"] },
        { attempt: 2, exitCode: 0, failureClasses: [] },
      ],
    });
    expect(projected[10].data).toEqual({ value: 1, run: { passed: 1, errors: 0 } });
    expect(projected[11].data).toEqual({
      memoryId: "default",
      jobResult: "failure",
      outcome: "success",
      status: "saved",
      branch: "memory/default",
      commit: "b".repeat(40),
    });
    expect(result.session).not.toContain("private");
    expect(result.session).not.toContain("github.com");
    expect(JSON.stringify(events)).toBe(original);
  });

  it("drops retry records with unrecognized failure classes", () => {
    const result = compactUnifiedSession([
      event("harness.retry", {
        attempts: 1,
        exitCode: 1,
        attemptResults: [{ attempt: 1, exitCode: 1, failureClasses: ["secret_736563726574"] }],
      }),
    ]);
    expect(result.session).toBe("");
    expect(result.omittedEvents).toBe(1);
  });

  it("preserves safe per-attempt metadata, startup attempts and incomplete evidence", () => {
    const attempt = {
      attempt: 1,
      exitCode: null,
      failureClasses: [],
      attemptId: "startup:1:harness:1",
      startupAttemptId: "startup:1",
      startedAt: 1700000000000,
      strategy: "restart",
      backoffMs: 0,
      outcome: "interrupted",
      reason: "watchdog",
    };
    const startup = { ...attempt, attemptId: "startup:1", exitCode: 0, finishedAt: 1700000000100, outcome: "success" };
    delete startup.startupAttemptId;
    const summary = { attempts: 1, exitCode: null, attemptResults: [attempt], startupAttemptResults: [startup] };
    const events = [event("harness.retry", { ...summary, payload: "PRIVATE" }), event("harness.attempt", { ...attempt, layer: "harness", output: "PRIVATE" }), event("harness.attempt", { ...startup, layer: "startup" })];
    const original = JSON.stringify(events);
    expect(parse(compactUnifiedSession(events)).map(item => item.data)).toEqual([summary, { ...attempt, layer: "harness" }, { ...startup, layer: "startup" }]);
    expect(compactUnifiedSession(events).session).not.toContain("PRIVATE");
    expect(JSON.stringify(events)).toBe(original);
  });

  it("drops malformed attempt events and unsafe optional metadata", () => {
    const attempt = { attempt: 1, exitCode: null, failureClasses: [] };
    const events = [
      event("harness.attempt", { ...attempt, layer: "startup", attemptId: "harness:1" }),
      event("harness.attempt", { ...attempt, layer: "PRIVATE" }),
      event("harness.retry", { attempts: 1, exitCode: null, attemptResults: [{ ...attempt, reason: "PRIVATE" }] }),
    ];
    expect(compactUnifiedSession(events).omittedEvents).toBe(3);
    expect(compactUnifiedSession(events).session).toBe("");
  });

  it("preserves only bounded provenance attempt correlation identifiers", () => {
    const events = ["harness:2", "startup:1", "PRIVATE", "harness:102", "startup:2:harness:3", "startup:102:harness:1", "startup:1:harness:102"].map(attemptId => ({
      ...event("usage.report", { aic: 1 }),
      provenance: { component: "agent", phase: "agent", path: "agent.jsonl", index: 0, attemptId, startupAttemptId: "startup:1" },
    }));
    const projected = parse(compactUnifiedSession(events));
    expect(projected.map(item => item.provenance.attemptId)).toEqual(["harness:2", "startup:1", undefined, undefined, "startup:2:harness:3", undefined, undefined]);
    expect(projected.every(item => item.provenance.startupAttemptId === "startup:1")).toBe(true);
    expect(compactUnifiedSession(events).session).not.toContain("PRIVATE");
  });

  it("preserves only finite source-normalized provenance clocks", () => {
    const clocks = [0, 1700000000123.5, NaN, Infinity, "PRIVATE", { content: "PRIVATE" }];
    const inputs = clocks.map(timestampMs => ({ ...event("usage.report", { aic: 1 }), provenance: { timestampMs } }));
    expect(parse(compactUnifiedSession(inputs)).map(item => item.provenance.timestampMs)).toEqual([0, 1700000000123.5, undefined, undefined, undefined, undefined]);
    expect(compactUnifiedSession(inputs).session).not.toContain("PRIVATE");
  });

  it("preserves bounded native reconnect counters without creating harness events", () => {
    const events = [
      event("engine.retry", { attempt: 2, maxRetries: 5, backoffMs: 1000, output: "PRIVATE", errors: ["PRIVATE"] }),
      event("engine.retry", { attempt: -1, maxRetries: "PRIVATE" }),
      event("engine.retry", { attempt: 1, backoffMs: -1 }),
    ];
    const result = parse(compactUnifiedSession(events));
    expect(result.map(item => item.type)).toEqual(["engine.retry", "engine.retry"]);
    expect(result.map(item => item.data)).toEqual([{ attempt: 2, maxRetries: 5, backoffMs: 1000 }, { attempt: 1 }]);
  });

  it("drops all conversation, reasoning, prompt, tool and unknown event kinds", () => {
    const types = [
      "user.message",
      "assistant.message",
      "assistant.reasoning",
      "assistant.refusal",
      "assistant.message_update",
      "prompt.system",
      "prompt.user",
      "tool.execution_start",
      "tool.execution_complete",
      "session.init",
      "session.info",
      "session.error",
      "native.extension",
      "__proto__",
      "constructor",
    ];
    const result = compactUnifiedSession(types.map(type => event(type, { content: "private agent content", output: "private tool output" })));
    expect(result.session).toBe("");
    expect(result.omittedEvents).toBe(types.length);
    expect(result.truncated).toBe(false);
  });

  it("retains firewall usage as a distinct observation without summing overlapping accounting", () => {
    const report = event("usage.report", { aic: 1, usage: { totalTokens: 100 } });
    const firewall = event("firewall.token_usage", { aic: 1, usage: { totalTokens: 100 }, path: "private request path" });
    const result = parse(compactUnifiedSession([report, firewall]));
    expect(result.map(item => item.type)).toEqual(["usage.report", "firewall.token_usage"]);
    expect(result.map(item => item.data)).toEqual([
      { aic: 1, usage: { totalTokens: 100 } },
      { aic: 1, usage: { totalTokens: 100 } },
    ]);
  });

  it("omits unbounded strings, arrays, objects and nonfinite scalar values", () => {
    const input = event("usage.report", {
      model: "x".repeat(MAX_COMPACT_STRING_BYTES + 1),
      provider: "🦊".repeat(MAX_COMPACT_STRING_BYTES / 4),
      purpose: "\ud800",
      aic: Infinity,
      totalAic: NaN,
      premiumRequests: { nested: 1 },
      durationMs: [1, 2],
      status: "ok",
    });
    input.timestamp = { private: "metadata" };
    input.provenance.path = "x".repeat(MAX_COMPACT_STRING_BYTES + 1);
    input.raw = "private raw";
    const projected = parse(compactUnifiedSession([input]))[0];
    expect(projected.data).toEqual({ provider: "🦊".repeat(MAX_COMPACT_STRING_BYTES / 4), status: "ok" });
    expect(projected.timestamp).toBeUndefined();
    expect(projected.provenance.path).toBeUndefined();
    expect(projected.raw).toBeUndefined();
  });

  it("has an exact event-count ceiling and deterministic source ordering", () => {
    const events = Array.from({ length: MAX_COMPACT_SESSION_EVENTS + 1 }, (_, index) => ({ type: "session.format", data: { version: index } }));
    const result = compactUnifiedSession(events);
    expect(result.includedEvents).toBe(MAX_COMPACT_SESSION_EVENTS);
    expect(result.omittedEvents).toBe(1);
    expect(result.truncated).toBe(true);
    expect(parse(result).map(item => item.data.version)).toEqual(events.slice(0, MAX_COMPACT_SESSION_EVENTS).map(item => item.data.version));
    expect(compactUnifiedSession(events)).toEqual(result);
  });

  it("prioritizes metadata, outcomes, guardrails/graders, retries, usage, then memory", () => {
    const types = ["session.format", "workflow.info", "execution.result", "safe_output.execution", "grader.result", "engine.retry", "usage.report", "memory.push"];
    expect(types.map(type => sessionEventPriority({ type, data: {} }))).toEqual([0, 1, 2, 2, 3, 4, 5, 6]);
    expect(leastEssentialSessionEventIndex(types.map(type => ({ type, data: {} })))).toBe(7);
  });

  it.each([
    ["grader.result", { passed: false }],
    ["grader.result", { run: { errors: 1 } }],
    ["guardrail.admission", { status: "denied" }],
    ["guardrail.daily_aic", { exceeded: true }],
    ["guardrail.daily_aic", { status: "structural_error" }],
    ["guardrail.daily_aic", { status: "transient_error" }],
    ["guardrail.daily_aic", { status: "quota_blocked", exceeded: false }],
    ["memory.push", { jobResult: "failure" }],
    ["harness.attempt", { exitCode: 1 }],
    ["workflow.job_result", { result: "timed_out" }],
  ])("promotes failure evidence for %s", (type, data) => {
    expect(sessionEventPriority({ type, data })).toBe(2);
  });

  it.each(["structural_error", "transient_error", "quota_blocked"])("retains a late daily-AIC %s ahead of successful guardrails and graders", status => {
    const successes = Array.from({ length: MAX_COMPACT_SESSION_EVENTS }, (_, index) =>
      index % 2 === 0 ? { type: "guardrail.daily_aic", data: { status: "under_budget", exceeded: false } } : { type: "grader.result", data: { id: String(index), passed: true } }
    );
    const failure = { type: "guardrail.daily_aic", data: { status, exceeded: false } };
    const result = compactUnifiedSession([...successes, failure]);
    expect(parse(result)).toEqual([...successes.slice(0, -1), failure]);
    expect(result.includedEvents).toBe(MAX_COMPACT_SESSION_EVENTS);
    expect(result.omittedEvents).toBe(1);
    expect(result.truncated).toBe(true);
  });

  it("evicts early low-priority records for late outcomes without reordering or mutating input", () => {
    const events = [
      { type: "session.format", data: { version: 1 } },
      ...Array.from({ length: 200 }, (_, stepIndex) => ({ type: "usage.report", data: { stepIndex, aic: 1 } })),
      { type: "execution.result", data: { outcome: "failure", exitCode: 1 } },
      { type: "grader.result", data: { id: "quality", passed: false } },
    ];
    const original = structuredClone(events);
    const result = compactUnifiedSession(events);
    const retained = parse(result);
    expect(result.includedEvents).toBe(128);
    expect(result.omittedEvents).toBe(events.length - 128);
    expect(result.truncated).toBe(true);
    expect(retained[0].type).toBe("session.format");
    expect(retained.at(-2)).toEqual(events.at(-2));
    expect(retained.at(-1)).toEqual(events.at(-1));
    expect(retained.filter(item => item.type === "usage.report").map(item => item.data.stepIndex)).toEqual(Array.from({ length: 125 }, (_, i) => i));
    expect(events).toEqual(original);
    expect(compactUnifiedSession(events)).toEqual(result);
  });

  it("reclaims byte budget from several low-priority records for later essential evidence", () => {
    const usage = { type: "usage.report", data: { model: "x".repeat(256), provider: "x".repeat(256) } };
    const events = [
      ...Array.from({ length: 100 }, () => usage),
      { type: "workflow.info", data: { engineId: "x".repeat(256), agentVersion: "x".repeat(256), cliVersion: "x".repeat(256) } },
      { type: "session.result", data: { status: "failure", usage: { inputTokens: 10 } } },
    ];
    const result = compactUnifiedSession(events);
    expect(Buffer.byteLength(result.session)).toBeLessThanOrEqual(MAX_COMPACT_SESSION_BYTES);
    expect(parse(result).slice(-2)).toEqual(events.slice(-2));
    expect(result.truncated).toBe(true);
  });

  it("preserves lower-priority evidence when a candidate cannot fit beside earlier equal-priority records", () => {
    const usage = { type: "usage.report", data: { model: "x".repeat(256), provider: "x".repeat(256) } };
    const memory = { type: "memory.push", data: { memoryId: "abc" } };
    const candidate = { type: "usage.report", data: { ...usage.data, purpose: "xxx" } };
    expect([usage, memory, candidate].map(item => Buffer.byteLength(JSON.stringify(item) + "\n"))).toEqual([570, 49, 586]);
    const events = [...Array(28).fill(usage), memory];
    const original = structuredClone(events);
    const baseline = compactUnifiedSession(events);
    expect(baseline.includedEvents).toBe(29);
    expect(baseline.truncated).toBe(false);
    const result = compactUnifiedSession([...events, candidate]);
    expect(result.session).toBe(baseline.session);
    expect(parse(result)).toEqual(events);
    expect(result.includedEvents).toBe(29);
    expect(result.omittedEvents).toBe(1);
    expect(result.truncated).toBe(true);
    expect(events).toEqual(original);
    expect(compactUnifiedSession([...events, candidate])).toEqual(result);
  });

  it.each(["🦊", '"', "\\", "\u0000"])("bounds UTF-8 JSONL bytes after serialization with %j", character => {
    const value = character.repeat(Math.floor(MAX_COMPACT_STRING_BYTES / Buffer.byteLength(character)));
    const events = Array.from({ length: 1000 }, () => event("workflow.info", { engineId: value, agentVersion: value, cliVersion: value, model: value, repository: value }));
    const result = compactUnifiedSession(events);
    expect(Buffer.byteLength(result.session)).toBeLessThanOrEqual(MAX_COMPACT_SESSION_BYTES);
    expect(Buffer.byteLength(JSON.stringify(result.session))).toBeLessThanOrEqual(2 * MAX_COMPACT_SESSION_BYTES + 2);
    expect(result.includedEvents).toBeLessThan(MAX_COMPACT_SESSION_EVENTS);
    expect(result.omittedEvents).toBe(1000 - result.includedEvents);
    expect(result.truncated).toBe(true);
  });

  it("admits exactly 16 KiB and drops a candidate that would exceed it by one byte", () => {
    const prefix = { type: "usage.report", data: { provider: "x".repeat(200), model: "x".repeat(200) } };
    const last = { type: "usage.report", data: { provider: "", model: "" } };
    const prefixBytes = Buffer.byteLength(JSON.stringify(prefix) + "\n");
    const lastBytes = Buffer.byteLength(JSON.stringify(last) + "\n");
    const count = Math.floor((MAX_COMPACT_SESSION_BYTES - lastBytes) / prefixBytes);
    const padding = MAX_COMPACT_SESSION_BYTES - count * prefixBytes - lastBytes;
    last.data.provider = "x".repeat(Math.min(MAX_COMPACT_STRING_BYTES, padding));
    last.data.model = "x".repeat(padding - last.data.provider.length);
    const events = [...Array(count).fill(prefix), last];
    const exact = compactUnifiedSession(events);
    expect(Buffer.byteLength(exact.session)).toBe(MAX_COMPACT_SESSION_BYTES);
    expect(exact.includedEvents).toBe(count + 1);
    expect(exact.truncated).toBe(false);
    last.data.model += "x";
    const overflow = compactUnifiedSession(events);
    expect(overflow.includedEvents).toBe(count);
    expect(overflow.omittedEvents).toBe(1);
    expect(overflow.truncated).toBe(true);
  });
});

describe("bounded compact session file reader", () => {
  let directory;
  let file;
  beforeEach(() => {
    directory = fs.mkdtempSync(path.resolve(".gh-aw-compact-session-"));
    file = path.join(directory, "aw_session.jsonl");
  });
  afterEach(() => {
    vi.restoreAllMocks();
    fs.rmSync(directory, { recursive: true, force: true });
  });

  it("verifies the source checkpoint before projecting and keeps checkpoint-free files compatible", () => {
    const activity = [event("session.format", { version: 1 }), event("usage.report", { aic: 2 })];
    fs.writeFileSync(file, serializeSessionArtifact(activity, [], { checkpoint: true }));
    expect(parse(readCompactUnifiedSession(file))).toEqual(activity);

    fs.writeFileSync(file, serializeSessionArtifact(activity, [], { checkpoint: true }).replace('"aic":2', '"aic":3'));
    expect(() => readCompactUnifiedSession(file)).toThrow("Session checkpoint integrity mismatch");

    fs.writeFileSync(file, activity.map(JSON.stringify).join("\n") + "\n");
    expect(parse(readCompactUnifiedSession(file))).toEqual(activity);
    const footer = {
      ...event("session.checkpoint", {}),
      provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 2 },
    };
    expect(parse({ session: compactUnifiedSession([footer]).session })).toEqual([]);
    const legacy = { ...event("session.checkpoint", { step_type: "checkpoint", step_index: 1 }), provenance: { component: "agent", phase: "agent", path: "agent-stdio.log", index: 0 } };
    expect(parse(compactUnifiedSession([legacy])).map(item => item.type)).toEqual(["agy.checkpoint"]);

    const header = { ...event("session.format", { version: 1 }), provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 0 } };
    const prefix = `${JSON.stringify(header)}\n${JSON.stringify(legacy)}\n`;
    const digest = createHash("sha256").update(prefix).digest("hex");
    const nativeFooter = {
      type: "session.checkpoint",
      data: { algorithm: "sha256", digest, eventCount: 2, version: 1 },
      provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 2 },
    };
    fs.writeFileSync(file, `${prefix}${JSON.stringify(nativeFooter)}\n`);
    expect(parse(readCompactUnifiedSession(file)).map(item => item.type)).toEqual(["session.format", "agy.checkpoint"]);

    fs.writeFileSync(file, `${JSON.stringify(header)}\n${JSON.stringify(legacy)}\n`);
    expect(parse(readCompactUnifiedSession(file)).map(item => item.type)).toEqual(["session.format", "agy.checkpoint"]);
  });

  it("verifies bytes beyond the projection scan limit", () => {
    const header = Buffer.from('{"type":"session.format","data":{"version":1}}\n');
    const fillerSize = MAX_SOURCE_SCAN_BYTES + 1024;
    const zeros = Buffer.alloc(64 * 1024);
    const hash = createHash("sha256").update(header);
    for (let remaining = fillerSize; remaining > 0; remaining -= zeros.length) hash.update(zeros.subarray(0, Math.min(remaining, zeros.length)));
    hash.update("\n");
    const eventCount = 2;
    const footer = Buffer.from(
      JSON.stringify({
        type: "session.checkpoint",
        data: { algorithm: "sha256", digest: hash.digest("hex"), eventCount, version: 1 },
        provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: eventCount },
      }) + "\n"
    );
    const fd = fs.openSync(file, "w");
    try {
      fs.writeSync(fd, header, 0, header.length, 0);
      fs.ftruncateSync(fd, header.length + fillerSize + 1 + footer.length);
      fs.writeSync(fd, Buffer.from("\n"), 0, 1, header.length + fillerSize);
      fs.writeSync(fd, footer, 0, footer.length, header.length + fillerSize + 1);
      fs.writeSync(fd, Buffer.from([1]), 0, 1, MAX_SOURCE_SCAN_BYTES + 1);
    } finally {
      fs.closeSync(fd);
    }
    expect(() => readCompactUnifiedSession(file)).toThrow("Session checkpoint integrity mismatch");
  });

  it("preserves retry and final execution metadata with three evaluations of 100 errored questions", () => {
    const decisions = Array.from({ length: 3 }, (_, index) => ({
      proposedAttempt: index + 1,
      outcome: "unknown",
      questions: Array.from({ length: 100 }, (_, question) => ({ question: question + 1, outcome: "unknown", error: "evaluation_failed" })),
      latencyMs: 25,
      timestamp: 1000 + index * 100,
      avoidedInvocation: false,
    }));
    const attempts = Array.from({ length: 3 }, (_, index) => ({
      attempt: index + 1,
      exitCode: index === 2 ? 0 : 1,
      failureClasses: index === 2 ? [] : ["rate_limit_error"],
      outcome: index === 2 ? "success" : "failure",
    }));
    const record = { attempts: 3, exitCode: 0, attemptResults: attempts, decisionResults: decisions };
    fs.mkdirSync(path.join(directory, "agent"));
    fs.writeFileSync(path.join(directory, "agent/harness_retry.json"), JSON.stringify(record));
    fs.writeFileSync(path.join(directory, "agent_execution.json"), JSON.stringify({ outcome: "success", exitCode: 0 }));
    const { events } = collectUnifiedSession({ rootDir: directory });
    const original = JSON.stringify(events);
    const fullRetry = events.find(item => item.type === "harness.retry");
    const fullDecisions = events.filter(item => item.type === "harness.decision");
    expect(fullRetry.data).toEqual(record);
    expect(Buffer.byteLength(JSON.stringify(fullRetry))).toBeGreaterThan(MAX_SOURCE_LINE_BYTES);
    expect(fullDecisions.map(item => item.data)).toEqual(decisions);
    for (const decision of fullDecisions) {
      expect(Buffer.byteLength(JSON.stringify(decision))).toBeLessThan(MAX_SOURCE_LINE_BYTES);
      const projected = compactUnifiedSession([decision]);
      expect(parse(projected)[0].data).toEqual(decision.data);
      expect(Buffer.byteLength(projected.session)).toBeLessThan(MAX_SOURCE_LINE_BYTES);
      expect(projected.truncated).toBe(false);
    }
    const result = compactUnifiedSession(events);
    const projected = parse(result);
    expect(projected.find(item => item.type === "harness.retry").data).toEqual({ attempts: 3, exitCode: 0, attemptResults: attempts });
    expect(projected.filter(item => item.type === "harness.attempt").map(item => item.data)).toEqual(attempts.map(attempt => ({ ...attempt, attemptId: `harness:${attempt.attempt}`, layer: "harness" })));
    expect(projected.find(item => item.type === "execution.result").data).toEqual({ outcome: "success", exitCode: 0 });
    expect(projected.filter(item => item.type === "harness.decision").length).toBeGreaterThan(0);
    expect(result.session).not.toContain("decisionResults");
    expect(Buffer.byteLength(result.session)).toBeLessThanOrEqual(MAX_COMPACT_SESSION_BYTES);
    expect(JSON.stringify(events)).toBe(original);
    fs.writeFileSync(file, result.session);
    const reread = readCompactUnifiedSession(file);
    expect(reread.oversizedLines).toBe(0);
    expect(parse(reread)).toEqual(projected);
    expect(JSON.parse(fs.readFileSync(path.join(directory, "agent/harness_retry.json"), "utf8"))).toEqual(record);
  });

  it("skips multi-chunk oversized agent messages and retains subsequent accounting", () => {
    const header = { type: "session.format", data: { version: 1 } };
    const usage = event("usage.report", { aic: 2, usage: { inputTokens: 100 } });
    fs.writeFileSync(file, JSON.stringify(header) + "\n" + JSON.stringify(event("assistant.message", { content: "private".repeat(200000) })) + "\n" + JSON.stringify(usage));
    const original = fs.readFileSync(file);
    const readFile = vi.spyOn(fs, "readFileSync");
    const result = readCompactUnifiedSession(file);
    expect(readFile).not.toHaveBeenCalled();
    expect(parse(result).map(item => item.type)).toEqual(["session.format", "usage.report"]);
    expect(result.oversizedLines).toBe(1);
    expect(result.omittedEvents).toBe(1);
    expect(result.truncated).toBe(true);
    expect(fs.readFileSync(file)).toEqual(original);
  });

  it.each(["legacy", "canonical"])("recovers workflow metadata from an oversized %s batched webhook record", encoding => {
    const workflowInfo = normalizeUnifiedSessionEvent({
      type: "workflow.info",
      data: {
        engine_id: "copilot",
        event_name: "issues",
        run_id: "123456",
        run_attempt: "2",
        github_event: {
          name: "issues",
          action: "opened",
          webhook: {
            event: "issues",
            deliveryIds: Array.from({ length: 60 }, (_, index) => `delivery-${String(index).padStart(3, "0")}-${"d".repeat(90)}`),
            items: Array.from({ length: 60 }, (_, index) => ({
              itemType: "project_item",
              itemNumber: String(index + 1),
              repo: "org/repo",
              source: `https://github.com/org/repo/issues/${index + 1}`,
              url: `https://example.com/${"x".repeat(150)}/${index + 1}`,
            })),
          },
        },
      },
    });
    const sourceLine = encoding === "canonical" ? serializeSessionArtifact([workflowInfo], [], { secretValues: [] }) : `${JSON.stringify(workflowInfo)}\n`;
    expect(Buffer.byteLength(sourceLine)).toBeGreaterThan(MAX_SOURCE_LINE_BYTES);
    fs.writeFileSync(file, sourceLine);

    const result = readCompactUnifiedSession(file);
    expect(parse(result)).toEqual([
      {
        type: "workflow.info",
        data: {
          engineId: "copilot",
          triggerType: "issues",
          runId: "123456",
          runAttempt: "2",
          githubEvent: { name: "issues", action: "opened" },
        },
      },
    ]);
    expect(result.oversizedLines).toBe(1);
    expect(result.truncated).toBe(true);
    expect(result.session).toBe('{"data":{"engineId":"copilot","githubEvent":{"action":"opened","name":"issues"},"runAttempt":"2","runId":"123456","triggerType":"issues"},"type":"workflow.info"}\n');
  });

  it.each([
    ["legacy", false],
    ["canonical", false],
    ["legacy", true],
    ["canonical", true],
  ])("preserves expanded default grader summaries in oversized %s records (diagnostics: %s)", (encoding, diagnostics) => {
    const { output } = computeGraders([event("workflow.info", { runId: "123" })]);
    expect(output.results).toHaveLength(DEFAULT_GRADER_IDS.length);
    if (diagnostics) output.results[0].diagnostics = { nested: [{ text: 'private \\" } ] 🦊'.repeat(10000) }] };
    const grader = event("grader.result", output);
    const following = event("execution.result", { outcome: "success", exitCode: 0 });
    const events = [grader, following];
    const source = encoding === "canonical" ? serializeSessionArtifact(events, [], { checkpoint: true, secretValues: [] }) : events.map(JSON.stringify).join("\n") + "\n";
    expect(Buffer.byteLength(source.split("\n")[0])).toBeGreaterThan(MAX_SOURCE_LINE_BYTES);
    fs.writeFileSync(file, source);
    const readFile = vi.spyOn(fs, "readFileSync");
    const compact = readCompactUnifiedSession(file);
    expect(readFile).not.toHaveBeenCalled();
    expect(compact).toEqual(compactUnifiedSession(events));
    expect(parse(compact)[0]).toEqual({ ...grader, data: { version: output.version, run: output.run } });
    expect(parse(compact)[1]).toEqual(following);
    expect(compact.truncated).toBe(false);
    expect(compact.oversizedLines).toBe(0);
    expect(compact.session).not.toContain('"results"');
    expect(compact.session).not.toContain("private");
  });

  it.each(["assistant.message", "grader.result"])("still marks oversized %s records without a recoverable run as truncated", type => {
    fs.writeFileSync(file, JSON.stringify(event(type, { results: ["private".repeat(20000)] })) + "\n");
    const compact = readCompactUnifiedSession(file);
    expect(compact.includedEvents).toBe(0);
    expect(compact.oversizedLines).toBe(1);
    expect(compact.truncated).toBe(true);
  });

  it("accepts a record at the byte limit and skips the one-byte overflow", () => {
    const record = JSON.stringify(event("session.format", { version: 1 }));
    fs.writeFileSync(file, record + " ".repeat(MAX_SOURCE_LINE_BYTES - Buffer.byteLength(record)) + "\n" + record + " ".repeat(MAX_SOURCE_LINE_BYTES - Buffer.byteLength(record) + 1) + "\n");
    const result = readCompactUnifiedSession(file);
    expect(result.includedEvents).toBe(1);
    expect(result.oversizedLines).toBe(1);
  });

  it("continues scanning after compact output fills to retain late failures", () => {
    const events = [...Array.from({ length: 300 }, (_, stepIndex) => ({ type: "usage.report", data: { stepIndex } })), { type: "execution.result", data: { exitCode: 1, outcome: "failure" } }];
    fs.writeFileSync(file, events.map(JSON.stringify).join("\n") + "\n");
    const result = readCompactUnifiedSession(file);
    expect(parse(result).at(-1)).toEqual(events.at(-1));
    expect(result.includedEvents).toBe(128);
    expect(result.omittedEvents).toBe(173);
    expect(result.truncated).toBe(true);
  });

  it("bounds source scanning even for a huge file and marks incomplete coverage", () => {
    fs.writeFileSync(file, '{"type":"session.format","data":{"version":1}}\n');
    fs.truncateSync(file, MAX_SOURCE_SCAN_BYTES + 1024);
    const result = readCompactUnifiedSession(file);
    expect(result.includedEvents).toBe(1);
    expect(result.scanTruncated).toBe(true);
    expect(result.truncated).toBe(true);
    expect(Buffer.byteLength(result.session)).toBeLessThanOrEqual(MAX_COMPACT_SESSION_BYTES);
  });

  it("does not chase data appended after the source-size snapshot", () => {
    fs.writeFileSync(file, '{"type":"session.format","data":{"version":1}}\n');
    const read = fs.readSync;
    vi.spyOn(fs, "readSync").mockImplementationOnce((...args) => {
      fs.appendFileSync(file, '{"type":"usage.report","data":{"aic":999}}\n');
      return read(...args);
    });
    expect(parse(readCompactUnifiedSession(file))).toEqual([{ type: "session.format", data: { version: 1 } }]);
  });

  it.each(["invalid UTF-8", "invalid JSON", "empty", "directory", "symlink"])("rejects %s source files", kind => {
    fs.writeFileSync(file, kind === "invalid UTF-8" ? Buffer.from([0xff]) : "{");
    if (kind === "empty") fs.writeFileSync(file, "");
    if (kind === "directory") file = directory;
    if (kind === "symlink") {
      const target = path.join(directory, "target");
      fs.renameSync(file, target);
      fs.symlinkSync(target, file);
    }
    expect(() => readCompactUnifiedSession(file)).toThrow();
  });

  it("does not expose rejected record contents through parser diagnostics", () => {
    fs.writeFileSync(file, '{"type":"private-sensitive-record" invalid JSON}');
    expect(() => readCompactUnifiedSession(file)).toThrow("Invalid UTF-8 or JSON in compact unified session source.");
    try {
      readCompactUnifiedSession(file);
    } catch (error) {
      expect(String(error)).not.toContain("private-sensitive-record");
      expect(error.cause).toBeUndefined();
    }
  });
});
