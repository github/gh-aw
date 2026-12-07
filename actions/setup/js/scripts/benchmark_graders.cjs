const { join } = require("node:path");
const { performance } = require("node:perf_hooks");
const { gzipSync } = require("node:zlib");
const { readJsonlFile } = require("../jsonl_helpers.cjs");
const { computeGraders, BUILTIN_GRADERS, DEFAULT_GRADER_IDS } = require("../trace_graders.cjs");

const all = Object.keys(BUILTIN_GRADERS);
const original = ["tool-success-rate", "tool-failure-count", "retries", "loops", "trajectory-efficiency", "execution-step-count", "execution-duration", "working-set-rebuild-factor", "context-growth", "artifact-production"];
const sets = { original, defaults: DEFAULT_GRADER_IDS, all };
const event = (type, data) => ({ type, data, provenance: { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 0 } });

function recorded(name) {
  const file = join(__dirname, "../../../../pkg/cli/testdata/model_routing_golden", name, "usage/aw_session.jsonl");
  return Array.from(readJsonlFile(file, { strict: true })).filter(({ type }) => !type.startsWith("grader."));
}

function contextSession(calls) {
  const scope = { agentId: "root", conversationId: "main" };
  const session = [event("context.coverage", { inference: true, compaction: true, actions: true, history: true })];
  for (let i = 0; i < calls; i++) {
    const id = String(i);
    const segment = Math.floor(i / 20);
    if (i > 0 && i % 20 === 0) {
      session.push(event("session.compaction_end", { ...scope, compactionId: id, beforeSegmentId: `s${segment - 1}`, afterSegmentId: `s${segment}`, status: "success", preContextTokens: 2000, postContextTokens: 500 }));
    }
    session.push(
      event("context.inference", { ...scope, callId: id, segmentId: `s${segment}`, purpose: "task", status: "completed", usage: { inputTokens: 100 + (i % 1700), outputTokens: 50, inputTokensIncludeCache: true } }),
      event("tool.execution_start", { ...scope, toolCallId: id, toolName: "view", contextActionKind: "task", input: { path: `file-${i % 70}` } }),
      event("tool.execution_complete", { ...scope, toolCallId: id, toolName: "view", contextActionKind: "task", success: true })
    );
  }
  return session;
}

function lineageSession(size) {
  const ids = Array.from({ length: size }, (_, i) => `node${i}`);
  return [
    event("trajectory.ir", {
      events: ids.map((ref, index) => ({ kind: "safe_output", ref, index })),
      actions: ids.map(id => ({ id, consequential: true })),
      provenanceEdges: ids.slice(1).map((to, i) => ({ from: ids[i], to })),
      observations: [{ id: ids[0] }],
      toolCalls: [],
    }),
  ];
}

function recurrenceSession(size) {
  const states = Array.from({ length: size }, (_, i) => `s${Math.floor(i / 2) % 7}`);
  return [event("trajectory.ir", { states, events: states.map((ref, index) => ({ kind: "state_change", ref, index })), reference: { states: [...states].reverse() } })];
}

function combinedSession(size) {
  const graph = lineageSession(size)[0].data;
  const states = Array.from({ length: size }, (_, i) => `s${Math.floor(i / 2) % 2}`);
  const events = graph.events.map((output, index) => (index % 2 === 0 ? output : { kind: "tool_call", ref: `tool-${index}`, index }));
  return [...contextSession(20000), event("trajectory.ir", { ...graph, events, states })];
}

function sharedBudgetSession() {
  const states = Array.from({ length: 3000 }, (_, i) => (i % 4 < 2 ? "a" : "b"));
  const events = Array.from({ length: 4000 }, (_, index) => ({ kind: "tool_call", ref: `tool-${index}`, index }));
  return [event("trajectory.ir", { states, events })];
}

function benchmark(session, enabled, samples) {
  const selected = new Set(enabled);
  const implicit = new Set(DEFAULT_GRADER_IDS);
  const declarations = all.filter(id => selected.has(id) !== implicit.has(id)).map(id => ({ id, enabled: selected.has(id) }));
  const times = [];
  let result;
  for (let i = 0; i < samples + 3; i++) {
    const start = performance.now();
    result = computeGraders(session, declarations);
    if (i >= 3) times.push(performance.now() - start);
  }
  if (result.output.run.errors) throw new Error(JSON.stringify(result.output.results.filter(({ status }) => status === "error")));
  times.sort((a, b) => a - b);
  const manifest = { ...result.manifest, graders: result.manifest.graders.filter(({ enabled }) => enabled) };
  const artifacts = JSON.stringify(manifest) + "\n" + JSON.stringify(result.output);
  return {
    graders: result.output.run.graderCount,
    medianMs: Number(times[Math.floor(times.length / 2)].toFixed(2)),
    p95Ms: Number(times[Math.ceil(times.length * 0.95) - 1].toFixed(2)),
    measured: result.output.results.filter(({ value }) => value !== null).length,
    budgetLimited: result.output.results.filter(({ status, message }) => status === "unavailable" && message?.endsWith("comparison budget")).length,
    graderJsonBytes: Buffer.byteLength(artifacts),
    graderGzipBytes: gzipSync(artifacts).length,
  };
}

/** @type {[string, any[], number][]} */
const workloads = [
  ["recorded (legacy)", recorded("legacy-no-session-routing"), 30],
  ["recorded (subagents)", recorded("copilot-cli-builtin-subagents"), 30],
  ["context (1,000 calls)", contextSession(1000), 30],
  ["context (20,000 calls)", contextSession(20000), 10],
  ["lineage (5,000 nodes)", lineageSession(5000), 5],
  ["recurrence and nDTW (5,000 states)", recurrenceSession(5000), 5],
  ["LZ76 (5,000 distinct symbols)", [event("trajectory.ir", { events: Array.from({ length: 5000 }, (_, index) => ({ kind: `kind${index}`, index })) })], 5],
  ["shared budget (3,000 dense states and 4,000 distinct symbols)", sharedBudgetSession(), 5],
  ["combined context and trajectory (20,000 calls, 2,500 IR items)", combinedSession(2500), 5],
  ["combined context and trajectory (20,000 calls, 5,000 IR items)", combinedSession(5000), 5],
];
for (const [name, session, samples] of workloads) {
  console.log(`${name}: ${session.length} UAS events`);
  console.table(Object.fromEntries(Object.entries(sets).map(([set, enabled]) => [set, benchmark(session, enabled, samples)])));
}
