const { spawnSync } = require("node:child_process");
const { readFileSync } = require("node:fs");
const path = require("node:path");
const { buildGradersSummaryBody, computeGraders } = require("./trace_graders.cjs");

const root = { agentId: "root", conversationId: "main" };
const event = (type, data) => ({ type, data, provenance: { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 0 } });
const coverage = (fields = {}) => event("context.coverage", { inference: true, compaction: true, history: true, actions: true, ...fields });
const inference = (callId, inputTokens, outputTokens, { usage, ...fields } = {}) =>
  event("context.inference", {
    ...root,
    callId,
    segmentId: "s0",
    purpose: "task",
    status: "completed",
    usage: { inputTokens, outputTokens, inputTokensIncludeCache: true, ...usage },
    ...fields,
  });
const compaction = (compactionId, beforeSegmentId, afterSegmentId, fields = {}) => event("session.compaction_end", { ...root, compactionId, beforeSegmentId, afterSegmentId, status: "success", ...fields });
const retrieval = (retrievalId, fields) => event("history.retrieval", { ...root, retrievalId, mechanism: "native", status: "success", ...fields });
const action = (toolCallId, toolName, input, fields = {}, success = true) => [
  event("tool.execution_start", { ...root, toolCallId, toolName, contextActionKind: "task", input, ...fields }),
  event("tool.execution_complete", { ...root, toolCallId, toolName, contextActionKind: "task", success, ...fields }),
];

const allGraders = [
  "peak-context-tokens",
  "mean-context-tokens",
  "p95-context-tokens",
  "total-conversation-tokens",
  "context-depth-work",
  "output-weighted-context-depth",
  "context-window-utilization",
  "context-growth-rate",
  "compaction-count",
  "compaction-failure-rate",
  "compaction-overhead-ratio",
  "compaction-retention-ratio",
  "compaction-tokens-reclaimed",
  "actions-per-compaction",
  "compaction-summary-tokens",
  "post-compaction-repetition-rate",
  "compaction-latency",
  "history-retrieval-count",
  "history-retrieval-hit-rate",
  "history-retrieval-failure-rate",
  "history-retrieval-tokens",
  "history-retrieval-overhead",
  "history-retrieval-redundancy-rate",
  "history-retrieval-latency",
  "history-retrieval-truncation-rate",
  "post-compaction-recall-rate",
  "history-retrieval-depth",
];

function expectGrades(session, expected, configById = {}) {
  const declarations = Object.keys(expected).map(id => ({ id, ...(configById[id] ? { config: configById[id] } : {}) }));
  const { manifest, output } = computeGraders(session, declarations);
  const results = output.results.filter(result => Object.hasOwn(expected, result.id));
  expect(results.map(result => result.id)).toEqual(Object.keys(expected));
  for (const result of results) {
    const value = expected[result.id];
    expect(result, result.id).toMatchObject({ status: value === null ? "unavailable" : "pass", source: "builtin" });
    if (value === null) expect(result.value, result.id).toBeNull();
    else expect(result.value, result.id).toBeCloseTo(value, 12);
  }
  return { manifest, results };
}

const fullHistory = [
  inference("one", 100, 10, { model: "openai-test", provider: "openai", contextWindowTokens: 1000, usage: { cacheReadInputTokens: 40 } }),
  inference("two", 20, 20, {
    model: "anthropic-test",
    provider: "anthropic",
    contextWindowTokens: 500,
    usage: { cacheReadInputTokens: 100, cacheCreationInputTokens: 20, inputTokensIncludeCache: false },
  }),
  inference("three", 130, 5, {
    model: "gemini-test",
    provider: "google",
    contextWindowTokens: 600,
    usage: { cacheReadInputTokens: 0, cacheCreationInputTokens: 0, inputTokensIncludeCache: undefined },
  }),
];

const fullHistoryGrades = {
  "peak-context-tokens": 160,
  "mean-context-tokens": 370 / 3,
  "p95-context-tokens": 140,
  "total-conversation-tokens": 135,
  // (100*10 + 45) + (140*20 + 190) + (130*5 + 10).
  "context-depth-work": 4695,
  "output-weighted-context-depth": 4695 / 35,
  "context-window-utilization": 160 / 500,
  "context-growth-rate": (40 - 10) / 2,
};

const singleActionCompaction = [
  inference("task-0", 40, 10),
  ...action("read-0", "read", { path: "a" }),
  inference("summary-0", 55, 10, { purpose: "compaction" }),
  compaction("c0", "s0", "s1", { preContextTokens: 50, postContextTokens: 20, summaryTokens: 10, inferenceCallIds: ["summary-0"], durationMs: 40 }),
  inference("task-1", 25, 5, { segmentId: "s1" }),
  ...action("read-1", "read", { path: "b" }),
  inference("summary-1", 35, 5, { purpose: "compaction", segmentId: "s1" }),
  compaction("c1", "s1", "s2", { preContextTokens: 30, postContextTokens: 35, summaryTokens: 5, inferenceCallIds: ["summary-1"], durationMs: 50 }),
  inference("task-2", 40, 2, { segmentId: "s2" }),
  ...action("read-2", "read", { path: "c" }),
  compaction("c2", "s2", "s2", { status: "failed", summaryTokens: 0, durationMs: 10 }),
  inference("aux", 30, 3, { purpose: "auxiliary", segmentId: "s2" }),
];

const singleActionGrades = {
  "peak-context-tokens": 65,
  "mean-context-tokens": 225 / 6,
  "total-conversation-tokens": 50 + 30 + 42,
  "context-growth-rate": null,
  "compaction-count": 2,
  "compaction-failure-rate": 1 / 3,
  // Compaction processed 65 + 40 tokens; task and auxiliary processed 50 + 30 + 42 + 33.
  "compaction-overhead-ratio": 105 / 260,
  "compaction-retention-ratio": (20 + 35) / (50 + 30),
  "compaction-tokens-reclaimed": 30,
  "actions-per-compaction": 3 / 2,
  "compaction-summary-tokens": 15,
  "compaction-latency": 100,
};

const history = [
  retrieval("hit", {
    matchCount: 2,
    returnedTokens: 12,
    truncated: false,
    durationMs: 11,
    sourceId: "history",
    sourceSequence: 10,
    evidence: [
      { id: "event-a", sourceId: "history", sequence: 2 },
      { id: "event-b", sourceId: "history", sequence: 4 },
    ],
    attributions: [{ callId: "first", tokens: 7 }],
  }),
  inference("first", 100, 4),
  retrieval("empty", { matchCount: 0, returnedTokens: 0, truncated: false, durationMs: 3, evidence: [], attributions: [] }),
  retrieval("failed", { status: "failed", matchCount: 0, returnedTokens: 0, truncated: false, durationMs: 7, evidence: [], attributions: [] }),
  retrieval("truncated-hit", {
    matchCount: 1,
    returnedTokens: 8,
    truncated: true,
    durationMs: 19,
    sourceId: "history",
    sourceSequence: 20,
    evidence: [{ id: "event-a", sourceId: "history", sequence: 2 }],
    attributions: [{ callId: "second", tokens: 5 }],
  }),
  inference("second", 50, 5),
  inference("history-aux", 10, 10, { purpose: "auxiliary" }),
];

const historyGrades = {
  "history-retrieval-count": 4,
  "history-retrieval-hit-rate": 2 / 4,
  "history-retrieval-failure-rate": 1 / 4,
  "history-retrieval-tokens": 20,
  "history-retrieval-overhead": 12 / 160,
  "history-retrieval-redundancy-rate": 1 / 3,
  "history-retrieval-latency": 40,
  "history-retrieval-truncation-rate": 1 / 4,
  "history-retrieval-depth": (8 + 6 + 18) / 3,
};

describe("context research graders", () => {
  it("computes observed bounds and sample statistics from eligible receipts only", () => {
    const first = inference("first", 100, 2);
    const session = [
      first,
      structuredClone(first),
      inference("missing-output", 40, undefined),
      inference("conflicting", 1000, 5),
      inference("conflicting", 2000, 5),
      compaction("ok", "s0", "s1", { durationMs: 12 }),
      compaction("failed", "s1", undefined, { status: "failed" }),
      event("session.compaction_start", { ...root, compactionId: "interrupted" }),
    ];
    const expected = {
      "peak-context-tokens": [102, 1, "lower-bound"],
      "context-depth-work": [201, 1, "lower-bound"],
      "mean-context-tokens": [70, 2, "sample-statistic"],
      "compaction-count": [1, 2, "lower-bound"],
      "compaction-latency": [12, 1, "lower-bound"],
      "compaction-failure-rate": [0.5, 2, "sample-statistic"],
      "history-retrieval-count": [null, 0, "lower-bound"],
    };
    const declarations = Object.keys(expected).map(id => ({ id, config: { "evidence-mode": "observed" } }));
    const results = computeGraders(session, declarations).output.results.slice(0, declarations.length);
    for (const { id, ...result } of results) {
      const [value, sampleSize, interpretation] = expected[id];
      expect(result).toMatchObject({ value, status: value === null ? "unavailable" : "observed", passed: null, evidence: { mode: "observed", sampleSize, interpretation } });
    }
    expect(buildGradersSummaryBody(results)).toContain("Observed (lower-bound, n=1)");
    expectGrades(session, { "peak-context-tokens": null, "compaction-count": null });
    expect(
      computeGraders([], declarations)
        .output.results.slice(0, declarations.length)
        .every(result => result.status === "unavailable")
    ).toBe(true);
  });

  it("keeps paired measurements on the same attempt and rejects unsupported or thresholded observed grades", () => {
    const config = { "evidence-mode": "observed" };
    const declarations = [
      { id: "compaction-retention-ratio", config },
      { id: "context-growth-rate", config },
      { id: "peak-context-tokens", config, threshold: 50 },
    ];
    const start = event("session.compaction_start", { ...root, compactionId: "paired", preContextTokens: 100 });
    const conflict = event("session.compaction_start", { ...root, compactionId: "conflicting", preContextTokens: 100 });
    const records = [
      start,
      compaction("paired", "s0", "s1", { postContextTokens: 40 }),
      compaction("unpaired", "s1", "s2", { postContextTokens: 80 }),
      conflict,
      event(conflict.type, { ...conflict.data, preContextTokens: 200 }),
      compaction("conflicting", "s2", "s3", { preContextTokens: 100, postContextTokens: 90 }),
      compaction("reversed", "s3", "s4", { preContextTokens: 100, postContextTokens: 90 }),
      event("session.compaction_start", { ...root, compactionId: "reversed" }),
    ];
    expect(computeGraders(records, declarations).output.results.slice(0, 3)).toMatchObject([{ value: 0.4, status: "observed", evidence: { sampleSize: 1 } }, { status: "error" }, { status: "error" }]);
  });

  it("uses metric-specific populations for partial historical retrieval evidence", () => {
    const hit = retrieval("hit", { matchCount: 2, returnedTokens: 12, truncated: true });
    const session = [hit, structuredClone(hit), retrieval("unknown-hit", { durationMs: 3 }), retrieval("failed", { status: "failed", durationMs: 7 })];
    const expected = {
      "history-retrieval-count": [3, 3],
      "history-retrieval-hit-rate": [0.5, 2],
      "history-retrieval-failure-rate": [1 / 3, 3],
      "history-retrieval-tokens": [12, 1],
      "history-retrieval-latency": [10, 2],
      "history-retrieval-truncation-rate": [1, 1],
    };
    const declarations = Object.keys(expected).map(id => ({ id, config: { "evidence-mode": "observed" } }));
    const results = computeGraders(session, declarations).output.results.slice(0, declarations.length);
    for (const { id, ...result } of results) {
      const [value, sampleSize] = expected[id];
      expect(result).toMatchObject({ value, status: "observed", evidence: { sampleSize } });
    }
    const failuresOnly = computeGraders([compaction("failed", "s0", undefined, { status: "failed" })], [{ id: "compaction-count", config: { "evidence-mode": "observed" } }]);
    expect(failuresOnly.output.results[0]).toMatchObject({ value: 0, status: "observed", evidence: { sampleSize: 1, interpretation: "lower-bound" } });
  });

  it("measures observed cache-inclusive context and separates compaction inference from all recorded calls", () => {
    const expected = {
      "p95-context-tokens": [fullHistory, 140, 3, "sample-statistic"],
      "output-weighted-context-depth": [fullHistory, 4695 / 35, 3, "sample-statistic"],
      "context-window-utilization": [fullHistory, 160 / 500, 3, "lower-bound"],
      "compaction-overhead-ratio": [singleActionCompaction, 105 / 260, 6, "sample-statistic"],
      "compaction-tokens-reclaimed": [singleActionCompaction, 30, 2, "lower-bound"],
      "compaction-summary-tokens": [singleActionCompaction, 15, 3, "lower-bound"],
    };
    for (const [id, [session, value, sampleSize, interpretation]] of Object.entries(expected)) {
      const { output } = computeGraders(session, [{ id, config: { "evidence-mode": "observed" } }]);
      const [result] = output.results;
      expect(result).toMatchObject({ value, status: "observed", evidence: { sampleSize, interpretation } });
    }
  });

  it("measures full-history execution with mixed provider cache accounting and no compaction", () => {
    expectGrades([coverage(), ...fullHistory], {
      ...fullHistoryGrades,
      "compaction-count": 0,
      "compaction-overhead-ratio": 0,
      "history-retrieval-count": 0,
      "history-retrieval-overhead": 0,
    });
  });

  it("uses the nearest rank for p95 rather than interpolating or measuring final context", () => {
    const observations = Array.from({ length: 21 }, (_, i) => inference(`call-${i}`, i + 1, i === 0 ? 99 : 1));
    expectGrades([coverage(), ...observations], { "peak-context-tokens": 100, "p95-context-tokens": 20 });
  });

  it("counts successful single-action compactions, charges the failed attempt, and keeps token ratios distinct", () => {
    expectGrades([coverage(), ...singleActionCompaction], singleActionGrades);
  });

  it("does not count a compaction as complete when a scoped start has no matching outcome", () => {
    const start = event("session.compaction_start", { ...root, compactionId: "split" });
    const end = compaction("split", "s0", "s1");
    expectGrades([coverage(), start, end], { "compaction-count": 1, "compaction-failure-rate": 0 });
    expectGrades([coverage(), start, compaction("split", "s0", "s1", { agentId: "child" })], { "compaction-count": null, "compaction-failure-rate": null });
  });

  it("uses task-only coverage for conversation and growth, not whole-inference measurements", () => {
    expectGrades([coverage({ inference: false, taskInference: true }), ...fullHistory], {
      "total-conversation-tokens": 135,
      "context-growth-rate": 15,
      "peak-context-tokens": null,
      "context-depth-work": null,
      "compaction-overhead-ratio": null,
      "history-retrieval-overhead": null,
    });
  });

  it("keeps local inference IDs and segment boundaries separate for interleaved nested agents and conversations", () => {
    const child = { agentId: "child", conversationId: "main" };
    const grandchild = { agentId: "grandchild", conversationId: "main" };
    const otherConversation = { ...child, conversationId: "other" };
    const observations = [
      inference("one", 100, 2),
      inference("one", 20, 2, child),
      inference("one", 60, 2, grandchild),
      inference("one", 30, 2, otherConversation),
      inference("two", 120, 2),
      compaction("split", "s0", "s1"),
      inference("three", 15, 2, { segmentId: "s1" }),
      inference("two", 10, 2, child),
      inference("two", 80, 2, otherConversation),
    ];
    expectGrades([coverage(), ...observations], {
      "peak-context-tokens": 122,
      "total-conversation-tokens": 122 + 17 + 12 + 62 + 82,
      "context-growth-rate": (20 - 10 + 50) / 3,
    });
  });

  it("rejects task segment reuse after a successful scoped compaction", () => {
    const records = [coverage(), inference("before", 100, 2, { segmentId: "s0" }), compaction("split", "s0", "s1"), inference("reused", 20, 2, { segmentId: "s0" })];
    expectGrades(records, { "total-conversation-tokens": null, "context-growth-rate": null });
  });

  it("merges scoped compaction start sizes and preserves attempts when sizes conflict", () => {
    const start = event("session.compaction_start", { ...root, compactionId: "paired", preContextTokens: 100 });
    expectGrades([coverage(), start, compaction("paired", "s0", "s1", { postContextTokens: 20 })], {
      "compaction-count": 1,
      "compaction-retention-ratio": 0.2,
      "compaction-tokens-reclaimed": 80,
    });

    const conflictingStart = event("session.compaction_start", { ...root, compactionId: "conflicting", preContextTokens: 100 });
    expectGrades([coverage(), conflictingStart, compaction("conflicting", "s0", "s1", { preContextTokens: 101, postContextTokens: 20 })], {
      "compaction-count": 1,
      "compaction-retention-ratio": null,
      "compaction-tokens-reclaimed": null,
    });
  });

  it("does not add duplicate canonical usage or provider snapshots to observed calls", () => {
    const [first, second, third] = fullHistory;
    const duplicates = [
      { ...first, provenance: { ...first.provenance, index: 2 } },
      { ...second, provenance: { ...second.provenance, index: 5 } },
      event("firewall.token_usage", { requestId: "two", usage: { inputTokens: 140, outputTokens: 20 } }),
      event("session.result", { usage: { inputTokens: 370, outputTokens: 35 } }),
    ];
    expectGrades([coverage(), first, duplicates[0], second, ...duplicates.slice(1), third], fullHistoryGrades);
  });

  it("separates hits, empty results, failures, truncated hits, returned tokens, and attributable tokens", () => {
    const grep = action("grep", "grep", { pattern: "TODO", path: "." });
    expectGrades([coverage(), ...history, ...grep], historyGrades);
  });

  it("compares equivalent scoped task actions and counts recall using the configurable action window", () => {
    const child = { agentId: "child", conversationId: "main" };
    const sameTree = { path: "tree", options: { depth: 2, limit: 3 } };
    const reorderedTree = { options: { limit: 3, depth: 2 }, path: "tree" };
    const session = [
      coverage(),
      ...action("previous", "read", sameTree),
      ...action("nearest", "write", { path: "a" }),
      compaction("split", "s0", "s1"),
      ...action("after-1", "read", sameTree, child),
      ...action("poll", "read", sameTree, { contextActionKind: "polling" }),
      ...action("retry", "read", sameTree, { contextActionKind: "retry" }),
      ...action("after-1", "write", { path: "b" }),
      ...action("after-2", "read", reorderedTree),
      ...action("history", "history_search", { query: "prior evidence" }, { contextActionKind: "history" }),
      retrieval("recall", { toolCallId: "history", matchCount: 0 }),
      ...action("after-3", "write", { path: "c" }),
      ...action("after-4", "write", { path: "d" }),
      ...action("after-5", "write", { path: "e" }),
      ...action("after-6", "read", reorderedTree),
    ];
    const repetition = "post-compaction-repetition-rate";
    const recall = "post-compaction-recall-rate";
    expectGrades(session, { [repetition]: 1 / 5, [recall]: 1 });
    expectGrades(session, { [repetition]: 0, [recall]: 0 }, { [repetition]: { "action-window": 1 }, [recall]: { "action-window": 1 } });
    expectGrades(session, { [repetition]: 2 / 6, [recall]: 1 }, { [repetition]: { "action-window": 6 }, [recall]: { "action-window": 6 } });
  });

  it("requires task starts and correlates retrieval recall to its scoped call start", () => {
    const recall = "post-compaction-recall-rate";
    const historyStart = toolCallId => event("tool.execution_start", { ...root, toolCallId, toolName: "history_search", contextActionKind: "history", input: { query: "prior work" } });
    const orphanedTask = [coverage(), compaction("c0", "s0", "s1"), event("tool.execution_complete", { ...root, toolCallId: "orphan", toolName: "read", contextActionKind: "task", success: true }), retrieval("lookup", { matchCount: 1 })];
    expectGrades(orphanedTask, { [recall]: null }, { [recall]: { "action-window": 1 } });

    const actionAfterCompaction = action("task", "read", { path: "file" });
    expectGrades([coverage(), compaction("c1", "s0", "s1"), ...actionAfterCompaction, historyStart("late"), retrieval("late", { toolCallId: "late", matchCount: 1 })], { [recall]: 0 }, { [recall]: { "action-window": 1 } });

    const completedAfterBoundary = [coverage(), historyStart("before"), compaction("c2", "s0", "s1"), ...action("task-before-result", "read", { path: "file" }), retrieval("before-result", { toolCallId: "before", matchCount: 1 })];
    expectGrades(completedAfterBoundary, { [recall]: 0 }, { [recall]: { "action-window": 1 } });

    const startedInWindow = [coverage(), compaction("c3", "s0", "s1"), historyStart("inside"), ...action("task-after-start", "read", { path: "file" }), retrieval("inside-result", { toolCallId: "inside", matchCount: 1 })];
    expectGrades(startedInWindow, { [recall]: 1 }, { [recall]: { "action-window": 1 } });

    const unlocatedRetrieval = [coverage(), compaction("c4", "s0", "s1"), ...action("task-unlocated", "read", { path: "file" }), retrieval("unlocated", { toolCallId: "missing", matchCount: 1 })];
    expectGrades(unlocatedRetrieval, { [recall]: null }, { [recall]: { "action-window": 1 } });

    const retrievalWithoutStart = [coverage(), compaction("c5", "s0", "s1"), ...action("task-no-retrieval-start", "read", { path: "file" }), retrieval("no-start", { matchCount: 1 })];
    expectGrades(retrievalWithoutStart, { [recall]: null }, { [recall]: { "action-window": 1 } });
  });

  it.each(["sandbox/agent/logs/pi-streaming.jsonl", "pi-streaming.jsonl"])("withholds observed metrics when the Pi source inventory is incomplete (%s)", path => {
    const records = [
      { ...coverage(), provenance: { component: "agent", phase: "agent", path, index: 0 } },
      { ...inference("one", 100, 2), provenance: { component: "agent", phase: "agent", path, index: 1 } },
      { ...compaction("c0", "s0", "s1"), provenance: { component: "agent", phase: "agent", path, index: 2 } },
      {
        type: "session.collection",
        data: { sources: [{ component: "agent", phase: "agent", path, events: 4 }] },
        provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 0 },
      },
    ];
    const observed = [
      { id: "peak-context-tokens", config: { "evidence-mode": "observed" } },
      { id: "compaction-count", config: { "evidence-mode": "observed" } },
    ];
    expect(computeGraders(records, [{ id: "peak-context-tokens" }]).output.results[0].value).toBeNull();
    expect(
      computeGraders(records, observed)
        .output.results.slice(0, observed.length)
        .map(result => result.value)
    ).toEqual([null, null]);
  });

  it("does not infer complete telemetry from historical proxies, partial rows, or false coverage", () => {
    const historical = [event("session.result", { usage: { inputTokens: 100, outputTokens: 10 } }), event("session.compaction_end", { summary: "old native event" }), ...action("grep", "grep", { pattern: "previous", path: "." })];
    const unavailable = Object.fromEntries(allGraders.map(id => [id, null]));
    expectGrades(historical, unavailable);
    expectGrades([coverage({ inference: false, compaction: false, history: false, actions: false }), ...fullHistory, ...singleActionCompaction, ...history], unavailable);
    expectGrades([coverage({ inference: undefined }), ...fullHistory], { "mean-context-tokens": null, "compaction-count": 0 });
    expectGrades([coverage(), ...fullHistory, event("session.collection_warning", { path: "agent-session.jsonl" })], unavailable);
  });

  it("rejects historical attribution to a previous inference and scopes repeated evidence by consumer", () => {
    const previous = inference("prior", 100, 1);
    const hit = retrieval("hit", {
      matchCount: 1,
      evidence: [{ id: "event", sourceId: "history", sequence: 2 }],
      attributions: [{ callId: "prior", tokens: 2 }],
    });
    const child = retrieval("hit", {
      ...hit.data,
      agentId: "child",
    });
    expectGrades([coverage(), previous, hit, child], {
      "history-retrieval-overhead": null,
      "history-retrieval-redundancy-rate": 0,
    });
  });

  it("reports measured zero totals without inventing rates with a zero denominator", () => {
    expectGrades([coverage()], {
      "context-depth-work": 0,
      "total-conversation-tokens": 0,
      "peak-context-tokens": null,
      "mean-context-tokens": null,
    });
    expectGrades([coverage(), inference("zero", 0, 0, { contextWindowTokens: 500 })], {
      "context-depth-work": 0,
      "output-weighted-context-depth": null,
      "context-window-utilization": 0,
      "context-growth-rate": null,
      "compaction-count": 0,
      "compaction-failure-rate": null,
      "compaction-overhead-ratio": null,
      "compaction-retention-ratio": null,
      "actions-per-compaction": null,
      "post-compaction-repetition-rate": null,
      "history-retrieval-count": 0,
      "history-retrieval-hit-rate": null,
      "history-retrieval-failure-rate": null,
      "history-retrieval-overhead": null,
      "history-retrieval-redundancy-rate": null,
      "history-retrieval-truncation-rate": null,
      "post-compaction-recall-rate": null,
      "history-retrieval-depth": null,
    });
  });

  it("does not infer cache semantics from the provider or context capacity from the model name", () => {
    const ambiguous = inference("ambiguous", 100, 10, { provider: "openai", usage: { cacheReadInputTokens: 20, inputTokensIncludeCache: undefined } });
    expectGrades([coverage(), fullHistory[0], ambiguous], { "mean-context-tokens": null, "context-depth-work": null });
    const noCapacity = inference("no-capacity", 1000, 1, { provider: "openai", model: "gpt-4.1" });
    expectGrades([coverage(), fullHistory[0], noCapacity], { "context-window-utilization": null, "peak-context-tokens": 1001 });
  });

  it("measures context evidence by default when coverage is complete", () => {
    const { output } = computeGraders([coverage(), ...fullHistory]);
    expect(output.results.find(result => result.id === "peak-context-tokens")).toMatchObject({ value: 160, status: "pass" });
    expect(output.results.find(result => result.id === "compaction-count")).toMatchObject({ value: 0, status: "pass" });
  });

  it("shows observations without a threshold as measured, separately from unavailable telemetry", () => {
    const { output } = computeGraders([coverage(), inference("one", 100, 1)], [{ id: "compaction-count" }, { id: "context-window-utilization" }]);
    const summary = buildGradersSummaryBody(output.results, new Set(["context-window-utilization"]));
    expect(summary).toContain("| Measured | Compaction Count | builtin | 0 | events |");
    expect(summary).toContain("| Unavailable | Context Window Utilization | builtin | — | ratio |");
    expect(summary).not.toContain("| Unavailable | Post-Compaction Recall Rate |");
  });

  it("replays identical canonical evidence through the portable CLI runner", () => {
    const session = [coverage(), ...singleActionCompaction, ...history];
    const declarations = ["context-depth-work", "compaction-overhead-ratio", "history-retrieval-overhead", "context-window-utilization"].map(id => ({ id }));
    const { manifest, output } = computeGraders(session, declarations);
    const runner = readFileSync(path.join(__dirname, "../../../pkg/cli/graders_run.cjs"), "utf8");
    for (const { id } of declarations) {
      const grader = manifest.graders.find(grader => grader.id === id);
      // Resolve the CLI runner's staged relative imports from the checkout's runtime modules.
      const replay = spawnSync(process.execPath, ["-e", runner], { cwd: __dirname, encoding: "utf8", input: JSON.stringify({ grader, payload: session }), timeout: 5000 });
      expect(replay.error, id).toBeUndefined();
      expect(replay.status, replay.stderr).toBe(0);
      const live = output.results.find(result => result.id === id);
      expect(live.status, id).toBe(id === "context-window-utilization" ? "unavailable" : "pass");
      expect(JSON.parse(replay.stdout), id).toEqual(live);
    }
  });
});
