import { describe, expect, it } from "vitest";
import {
  buildDependencyGraph,
  coChangeProbability,
  computeCoChangeStats,
  createDurationEstimator,
  dependencyDistances,
  expectedCoverage,
  marginalGain,
  orderByExpectedValue,
  parseGitLogNameOnly,
  recordRun,
  scoreTests,
  takeBatch,
} from "./impacted_test_priority.cjs";

const sources = new Map([
  ["leaf.cjs", "module.exports = 1;"],
  ["mid.cjs", 'const leaf = require("./leaf");'],
  ["esm_user.mjs", 'import leaf from "./leaf.cjs";'],
  ["leaf.test.cjs", 'const leaf = require("./leaf.cjs");'],
  ["mid.test.cjs", 'const mid = require("./mid.cjs");'],
  ["literal.test.cjs", 'const script = fs.readFileSync(path.join(__dirname, "leaf.cjs"), "utf8");'],
  ["other.test.cjs", 'const other = require("./other.cjs");'],
  ["other.cjs", "module.exports = 2;"],
]);

describe("dependency graph", () => {
  it("resolves require, import, extensionless and filename-literal references transitively", () => {
    const graph = buildDependencyGraph(sources);
    expect([...graph.get("mid.cjs")]).toEqual(["leaf.cjs"]);
    expect([...graph.get("esm_user.mjs")]).toEqual(["leaf.cjs"]);
    expect([...graph.get("literal.test.cjs")]).toEqual(["leaf.cjs"]);
    const distances = dependencyDistances(graph, ["leaf.cjs"]);
    expect(distances.get("leaf.test.cjs")).toBe(1);
    expect(distances.get("mid.test.cjs")).toBe(2);
    expect(distances.has("other.test.cjs")).toBe(false);
  });

  it("keeps edges to deleted modules so their importers stay impacted", () => {
    const withoutLeaf = new Map([...sources].filter(([file]) => file !== "leaf.cjs"));
    expect(dependencyDistances(buildDependencyGraph(withoutLeaf), ["leaf.cjs"]).has("leaf.test.cjs")).toBe(false);
    expect(dependencyDistances(buildDependencyGraph(withoutLeaf, ["leaf.cjs"]), ["leaf.cjs"]).get("leaf.test.cjs")).toBe(1);
  });
});

describe("co-change statistics", () => {
  it("shrinks sparse evidence toward the test's base churn rate and ignores mass commits", () => {
    const commits = parseGitLogNameOnly(["\0aaa", "a.cjs", "a.test.cjs", "\0bbb", "a.cjs", "a.test.cjs", "\0ccc", "b.cjs", "\0ddd", "b.cjs", ""].join("\n"));
    expect(commits).toEqual([["a.cjs", "a.test.cjs"], ["a.cjs", "a.test.cjs"], ["b.cjs"], ["b.cjs"]]);
    const stats = computeCoChangeStats([...commits, Array.from({ length: 50 }, (_, i) => `bulk_${i}.cjs`).concat("b.cjs", "a.test.cjs")]);
    expect(stats.commits).toBe(4);
    // Coupled: (2 + 2 * 0.5) / (2 + 2). Never co-changed: (0 + 1) / (2 + 2). No history: the base rate.
    expect(coChangeProbability(stats, "a.cjs", "a.test.cjs")).toBeCloseTo(0.75);
    expect(coChangeProbability(stats, "b.cjs", "a.test.cjs")).toBeCloseTo(0.25);
    expect(coChangeProbability(stats, "never.cjs", "a.test.cjs")).toBeCloseTo(0.5);
  });
});

describe("scoreTests", () => {
  const graph = buildDependencyGraph(sources);
  const tests = ["leaf.test.cjs", "mid.test.cjs", "literal.test.cjs", "other.test.cjs"];
  const byFile = scored => Object.fromEntries(scored.map(item => [item.file, item.probability]));

  it("ranks changed tests, direct importers, then transitive importers above unrelated tests", () => {
    const p = byFile(scoreTests({ tests, changedFiles: ["leaf.cjs", "other.test.cjs"], graph }));
    expect(p["other.test.cjs"]).toBe(1);
    expect(p["leaf.test.cjs"]).toBeGreaterThan(p["mid.test.cjs"]);
    expect(p["literal.test.cjs"]).toBeGreaterThan(p["mid.test.cjs"]);
    const unrelated = byFile(scoreTests({ tests, changedFiles: ["leaf.cjs"], graph }))["other.test.cjs"];
    expect(p["mid.test.cjs"]).toBeGreaterThan(unrelated);
  });

  it("does not implicate other tests through name or co-change evidence from a changed test", () => {
    const coChange = computeCoChangeStats([["leaf.test.cjs", "other.test.cjs"]]);
    const p = byFile(scoreTests({ tests: [...tests, "leaf_extra.test.cjs"], changedFiles: ["leaf.test.cjs"], graph, coChange }));
    expect(p["leaf.test.cjs"]).toBe(1);
    expect(p["leaf_extra.test.cjs"]).toBeCloseTo(0.001);
    expect(p["other.test.cjs"]).toBeCloseTo(0.001);
  });

  it("combines independent evidence with noisy-OR", () => {
    const base = byFile(scoreTests({ tests, changedFiles: ["unrelated.cjs"], graph }))["other.test.cjs"];
    const p = byFile(scoreTests({ tests, changedFiles: ["vitest.config.mjs"], graph, globalFiles: new Set(["vitest.config.mjs"]), knownFailures: new Set(["other.test.cjs"]) }));
    expect(p["other.test.cjs"]).toBeCloseTo(1 - (1 - base) * 0.75 * 0.5);
    expect(p["leaf.test.cjs"]).toBeCloseTo(1 - (1 - base) * 0.75);
  });
});

describe("duration model and scheduling", () => {
  const item = (file, targets, probability = Math.max(...Object.values(targets))) => ({ file, probability, reasons: [], targets: new Map(Object.entries(targets)) });

  it("prefers measured, then calibrated cached, then conservative size-based estimates", () => {
    const sizes = new Map(Array.from({ length: 6 }, (_, i) => [`f${i}.test.cjs`, 1000]));
    sizes.set("unseen.test.cjs", 2000);
    const cachedMs = new Map([...sizes.keys()].filter(file => file !== "unseen.test.cjs").map(file => [file, 100]));
    const observedMs = new Map([
      ["f0.test.cjs", 400],
      ["f1.test.cjs", 300],
    ]);
    const estimate = createDurationEstimator({ sizes, observedMs, cachedMs });
    expect(estimate("f0.test.cjs")).toBe(400);
    // Median residual of (300, 200) is 250ms of per-file overhead on top of the cached 100ms.
    expect(estimate("f5.test.cjs")).toBe(350);
    // Overhead plus the 75th percentile test-time rate of 0.1ms/byte.
    expect(estimate("unseen.test.cjs")).toBeCloseTo(450);
  });

  it("orders by expected detections per millisecond (Smith's rule)", () => {
    const durations = { "slow.test.cjs": 10_000, "fast.test.cjs": 500 };
    const ordered = orderByExpectedValue([item("slow.test.cjs", { "source:a": 0.9 }), item("fast.test.cjs", { "source:b": 0.3 })], file => durations[file]);
    expect(ordered.map(({ file }) => file)).toEqual(["fast.test.cjs", "slow.test.cjs"]);
  });

  it("discounts tests that would only re-detect an already covered regression", () => {
    const queue = [item("hub_a.test.cjs", { "source:hub.cjs": 0.9 }), item("hub_b.test.cjs", { "source:hub.cjs": 0.9 }), item("leaf.test.cjs", { "source:leaf.cjs": 0.6 })];
    const estimate = () => 100;
    expect(orderByExpectedValue(queue, estimate).map(({ file }) => file)).toEqual(["hub_a.test.cjs", "hub_b.test.cjs", "leaf.test.cjs"]);
    const { batch } = takeBatch(queue, estimate, 1000, 1000);
    expect(batch.map(({ file }) => file)).toEqual(["hub_a.test.cjs", "leaf.test.cjs", "hub_b.test.cjs"]);

    const residual = new Map();
    recordRun(residual, queue[0]);
    expect(residual.get("source:hub.cjs")).toBeCloseTo(0.1);
    expect(marginalGain(queue[1], residual)).toBeCloseTo(0.09);
    // Detectable: hub 1 - 0.1^2 = 0.99, leaf 0.6; detected so far: hub 0.9.
    expect(expectedCoverage(queue, residual)).toBeCloseTo(0.9 / 1.59);
  });

  it("fills batches by priority and skips only files that exceed the remaining budget", () => {
    const durations = { a: 4000, big: 50_000, b: 4000, c: 4000, d: 4000 };
    const queue = Object.keys(durations).map(file => item(file, { [`source:${file}`]: 0.5 }));
    const estimate = file => durations[file];
    const first = takeBatch(queue, estimate, 20_000, 10_000);
    expect(first.batch.map(({ file }) => file)).toEqual(["a", "b"]);
    expect(first.rest.map(({ file }) => file)).toEqual(["big", "c", "d"]);
    const last = takeBatch(first.rest, estimate, 5000, 10_000);
    expect(last.batch.map(({ file }) => file)).toEqual(["c"]);
    expect(takeBatch([item("big", { x: 0.5 })], estimate, 5000, 10_000).batch).toEqual([]);
  });
});
