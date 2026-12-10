// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { computeGraders, BUILTIN_META } = require("./trace_graders.cjs");

// Regression guards for the pure built-in grading boundary. They exercise
// concrete purity properties; they do not prove purity.

const OBSERVED_IDS = ["peak-context-tokens", "mean-context-tokens", "compaction-count", "history-retrieval-count"];

function event(type, data, phase = "agent", source = "agent-session.jsonl", index = 0) {
  return { type, data, provenance: { component: "agent", phase, path: source, index } };
}

function session(runId, scale = 1) {
  const root = { agentId: "root", conversationId: "main" };
  return [
    event("workflow.info", { runId, runAttempt: 1 }, "activation"),
    event("experiment.assignment", { assignments: { model: { variant: `fast-${runId}` } } }, "activation"),
    event("eval.result", { id: "goal", answer: "YES" }, "evals"),
    event("context.coverage", { inference: true, compaction: true, history: true, actions: true }),
    event("context.inference", { ...root, callId: "c1", segmentId: "s0", purpose: "task", status: "completed", usage: { inputTokens: 100 * scale, outputTokens: 10, inputTokensIncludeCache: true } }),
    event("session.compaction_end", { ...root, compactionId: "k1", beforeSegmentId: "s0", afterSegmentId: "s1", status: "success" }),
    event("context.inference", { ...root, callId: "c2", segmentId: "s1", purpose: "task", status: "completed", usage: { inputTokens: 40 * scale, outputTokens: 5, inputTokensIncludeCache: true } }),
    event("history.retrieval", { ...root, retrievalId: "h1", mechanism: "native", status: "success" }),
    event("tool.execution_start", { ...root, toolCallId: "a", toolName: "view", input: { path: "a" } }),
    event("tool.execution_complete", { ...root, toolCallId: "a", toolName: "view", success: true }),
    event("tool.execution_start", { ...root, toolCallId: "b", toolName: "view", input: { path: "a" } }),
    event("tool.execution_complete", { ...root, toolCallId: "b", toolName: "view", success: false }),
    event("firewall.token_usage", { requestId: "r1", usage: { inputTokens: 10 * scale, outputTokens: 5 }, durationMs: 100 }),
    event("mcp.event", { event: "retry" }),
    event("safe_output.result", { type: "create_issue", number: runId }, "safe_outputs"),
    event("trajectory.ir", {
      states: ["a", "a", "b", "b", "a", "a"].slice(0, 4 + scale),
      events: [
        { kind: "observation", ref: "root" },
        { kind: "safe_output", ref: "action" },
      ],
      actions: [{ id: "action", consequential: true }],
      toolCalls: [
        { name: "run_lint", arguments: { fix: true }, success: true, eventIndex: 0 },
        { name: "comment", arguments: {}, success: true, eventIndex: 1 },
      ],
      observations: [{ id: "root" }],
      provenanceEdges: [{ from: "root", to: "action" }],
    }),
  ];
}

function declarations() {
  return [
    ...Object.keys(BUILTIN_META)
      .filter(id => !OBSERVED_IDS.includes(id) && !["skill-constraint-coverage", "process-alignment-fitness"].includes(id))
      .map(id => ({ id })),
    ...OBSERVED_IDS.map(id => ({ id, config: { "evidence-mode": "observed" } })),
    { id: "skill-constraint-coverage", config: { constraints: [{ id: "lints", pattern: "run_lint" }] } },
    { id: "process-alignment-fitness", config: { model: { start: "run_lint", end: "comment", transitions: { run_lint: ["comment"] } } } },
  ].filter((grader, index, all) => all.findIndex(other => other.id === grader.id) === index);
}

/** @param {any} value */
function deepFreeze(value) {
  if (value && typeof value === "object" && !Object.isFrozen(value)) {
    Object.values(value).forEach(deepFreeze);
    Object.freeze(value);
  }
  return value;
}

/** @param {any} value @returns {Set<object>} */
function objectsOf(value, seen = new Set()) {
  if (value && typeof value === "object" && !seen.has(value)) {
    seen.add(value);
    Object.values(value).forEach(item => objectsOf(item, seen));
  }
  return seen;
}

describe("built-in grader purity", () => {
  it("grades deeply frozen sessions and configuration identically without mutating them", () => {
    const expected = computeGraders(session(1), declarations());
    const frozenSession = deepFreeze(session(1));
    const frozenGraders = deepFreeze(declarations());
    const actual = computeGraders(frozenSession, frozenGraders);
    expect(actual).toEqual(expected);
    expect(frozenSession).toEqual(session(1));
    expect(frozenGraders).toEqual(declarations());
    expect(actual.output.results.filter(result => result.status === "error")).toEqual([]);
    expect(actual.output.results.filter(result => result.status === "observed").length).toBeGreaterThan(0);
    for (const id of ["skill-constraint-coverage", "process-alignment-fitness"]) {
      expect(actual.output.results.find(result => result.id === id)?.value).toEqual(expect.any(Number));
    }
  });

  it("keeps repeated and interleaved sessions independent", () => {
    const a = computeGraders(session(1), declarations());
    const b = computeGraders(session(2, 2), declarations());
    expect(b).not.toEqual(a);
    expect(computeGraders(session(1), declarations())).toEqual(a);
    expect(computeGraders(session(2, 2), declarations())).toEqual(b);
  });

  it("returns results that share no objects with the session, configuration or module metadata", () => {
    const input = session(1);
    const graders = declarations();
    const before = structuredClone(BUILTIN_META);
    const result = computeGraders(input, graders);
    const forbidden = new Set([...objectsOf(input), ...objectsOf(graders), ...objectsOf(BUILTIN_META)]);
    expect([...objectsOf(result)].filter(object => forbidden.has(object))).toEqual([]);

    // Mutating a returned result must not leak into later calls.
    for (const object of objectsOf(result)) if (!Array.isArray(object)) object.leaked = true;
    expect(BUILTIN_META).toEqual(before);
    expect(computeGraders(session(1), declarations())).toEqual(computeGraders(input, graders));
    expect(JSON.stringify(computeGraders(input, graders))).not.toContain("leaked");
  });

  it("replays in a realm without process, I/O, timers, clocks or randomness", () => {
    const accessed = [];
    const context = vm.createContext({});
    const record = name => {
      accessed.push(name);
      throw new Error(`forbidden access: ${name}`);
    };
    for (const name of ["process", "require", "Buffer", "global", "setTimeout", "setInterval", "setImmediate", "queueMicrotask", "fetch", "performance", "crypto", "console", "WebAssembly", "Atomics", "SharedArrayBuffer", "eval"]) {
      Object.defineProperty(context, name, { get: () => record(name) });
    }
    vm.runInContext("Object.defineProperty(this, 'Date', { value: undefined }); Math.random = undefined; Function.prototype.constructor = undefined;", context);
    context.structuredClone = value => vm.runInContext("JSON.parse", context)(JSON.stringify(value));

    const cache = new Map();
    const util = { isDeepStrictEqual: require("node:util").isDeepStrictEqual };
    const load = file => {
      if (cache.has(file)) return cache.get(file).exports;
      const source = fs.readFileSync(file, "utf8");
      if (file.endsWith(".json")) return vm.runInContext("JSON.parse", context)(source);
      const module = { exports: vm.runInContext("({})", context) };
      cache.set(file, module);
      const wrapper = vm.runInContext(`(function (exports, require, module) {${source}\n})`, context, { filename: file });
      wrapper(
        module.exports,
        specifier => {
          if (specifier === "node:util") return util;
          if (!specifier.startsWith("./")) record(`require(${specifier})`);
          return load(path.join(__dirname, specifier));
        },
        module
      );
      return module.exports;
    };
    const restricted = load(path.join(__dirname, "trace_graders.cjs"));
    const parse = vm.runInContext("JSON.parse", context);
    const replayed = JSON.parse(vm.runInContext("JSON.stringify", context)(restricted.computeGraders(parse(JSON.stringify(session(1))), parse(JSON.stringify(declarations())))));

    expect(accessed).toEqual([]);
    expect(replayed).toEqual(JSON.parse(JSON.stringify(computeGraders(session(1), declarations()))));
  });
});
