// @ts-check
// Statistical prioritization of impacted Vitest files under a wall-clock budget.
//
// Each test file gets an estimated probability of detecting a regression introduced by the
// changed files. Independent evidence sources are combined with a noisy-OR model:
//   P(detect) = 1 - Π (1 - p_i)
// Evidence sources:
//   - the test file itself changed (certain),
//   - static import distance from the test to a changed module (geometric decay),
//   - historical co-change: Beta-Binomial posterior mean of P(test changes | source changes),
//     shrunk toward the test's base churn rate (empirical Bayes),
//   - basename token similarity (Jaccard),
//   - changes to global test configuration,
//   - a known failure recorded in the Vitest results cache.
// Detection probabilities are kept per target (each changed source file, the changed test itself,
// global configuration, a known failure), so tests that would only re-detect an already covered
// regression are discounted. Files are scheduled by cost-benefit greedy for budgeted submodular
// coverage: Smith's rule (marginal expected detections per expected millisecond) with residual
// miss probabilities updated after every pick, admitted while they fit the budget.

const path = require("node:path");

const TEST_FILE_PATTERN = /\.test\.(?:c|m)?js$/;
const MODULE_FILE_PATTERN = /\.(?:c|m)?js$/;
const SPECIFIER_PATTERN = /(?:require\s*\(\s*|import\s*\(\s*|from\s+|import\s+)(["'`])([^"'`\s]+)\1/g;
const LOCAL_FILENAME_LITERAL_PATTERN = /(["'`])([\w.-]+\.(?:c|m)?js)\1/g;
const RESOLVE_EXTENSIONS = ["", ".cjs", ".js", ".mjs", "/index.cjs", "/index.js"];

const PRIOR = Object.freeze({
  base: 0.001,
  dependencyFirstHop: 0.9,
  dependencyDecay: 0.5,
  dependencyMaxDepth: 6,
  nameSimilarityWeight: 0.5,
  globalConfig: 0.25,
  knownFailure: 0.5,
  coChangePriorStrength: 2,
  coChangeMaxCommitFiles: 40,
});

const DURATION_MODEL = Object.freeze({
  // Fallback when there are too few observed durations to fit a per-byte rate: the 75th
  // percentile of test-time per KiB measured across 452 setup test files on ubuntu-latest CI.
  defaultMsPerKiB: 20,
  // Per-file worker startup, import and collection on top of test time.
  defaultOverheadMs: 150,
  minimumMs: 50,
  // Unseen files use an upper quantile of the observed rate as a conservative estimate.
  unseenRateQuantile: 0.75,
  minimumSamples: 5,
});

/** @param {string} file */
function toPosix(file) {
  return file.split(path.sep).join("/");
}

/** @param {string} file */
function isTestFile(file) {
  return TEST_FILE_PATTERN.test(file);
}

/**
 * Extract the local modules a file references. Besides require/import specifiers this also keeps
 * bare filename literals such as path.join(__dirname, "foo.cjs"), which tests use to load sources.
 * @param {string} file
 * @param {string} source
 * @param {Set<string>} knownFiles
 * @returns {Set<string>}
 */
function extractLocalDependencies(file, source, knownFiles) {
  const dir = path.posix.dirname(file);
  /** @type {Set<string>} */
  const dependencies = new Set();
  /** @param {string} candidate */
  const add = candidate => {
    const normalized = path.posix.normalize(candidate);
    for (const extension of RESOLVE_EXTENSIONS) {
      if (knownFiles.has(normalized + extension)) {
        if (normalized + extension !== file) dependencies.add(normalized + extension);
        return;
      }
    }
  };
  for (const match of source.matchAll(SPECIFIER_PATTERN)) {
    const specifier = match[2];
    if (specifier.startsWith(".")) add(path.posix.join(dir, specifier));
  }
  for (const match of source.matchAll(LOCAL_FILENAME_LITERAL_PATTERN)) {
    add(path.posix.join(dir, match[2]));
  }
  return dependencies;
}

/**
 * @param {Map<string, string>} sources relative POSIX path -> file contents
 * @param {Iterable<string>} [extraKnownFiles] files that may be referenced but no longer exist (deletions)
 * @returns {Map<string, Set<string>>} file -> local dependencies
 */
function buildDependencyGraph(sources, extraKnownFiles = []) {
  const knownFiles = new Set([...sources.keys(), ...extraKnownFiles]);
  /** @type {Map<string, Set<string>>} */
  const graph = new Map();
  for (const [file, source] of sources) {
    graph.set(file, extractLocalDependencies(file, source, knownFiles));
  }
  return graph;
}

/**
 * Multi-source BFS over reverse edges: distance from each importer to its nearest changed module.
 * @param {Map<string, Set<string>>} graph
 * @param {Iterable<string>} changedFiles
 * @param {number} [maxDepth]
 * @returns {Map<string, number>}
 */
function dependencyDistances(graph, changedFiles, maxDepth = PRIOR.dependencyMaxDepth) {
  /** @type {Map<string, Set<string>>} */
  const importers = new Map();
  for (const [file, dependencies] of graph) {
    for (const dependency of dependencies) {
      let set = importers.get(dependency);
      if (!set) importers.set(dependency, (set = new Set()));
      set.add(file);
    }
  }
  /** @type {Map<string, number>} */
  const distances = new Map();
  let frontier = [...new Set(changedFiles)];
  for (const file of frontier) distances.set(file, 0);
  for (let depth = 1; depth <= maxDepth && frontier.length > 0; depth++) {
    /** @type {string[]} */
    const next = [];
    for (const file of frontier) {
      for (const importer of importers.get(file) ?? []) {
        if (!distances.has(importer)) {
          distances.set(importer, depth);
          next.push(importer);
        }
      }
    }
    frontier = next;
  }
  return distances;
}

/**
 * Parse `git log --name-only --format=%x00%H` output into per-commit file lists.
 * @param {string} output
 * @returns {string[][]}
 */
function parseGitLogNameOnly(output) {
  return output
    .split("\0")
    .map(chunk =>
      chunk
        .split("\n")
        .slice(1)
        .map(line => line.trim())
        .filter(Boolean)
        .map(toPosix)
    )
    .filter(files => files.length > 0);
}

/**
 * @typedef {{ commits: number, fileCounts: Map<string, number>, pairCounts: Map<string, Map<string, number>> }} CoChangeStats
 */

/**
 * Count how often files change, and how often changed sources co-change with tests.
 * Very large commits (mass refactors, formatting) carry little coupling information and are skipped.
 * @param {string[][]} commits
 * @param {{ maxCommitFiles?: number }} [options]
 * @returns {CoChangeStats}
 */
function computeCoChangeStats(commits, options = {}) {
  const maxCommitFiles = options.maxCommitFiles ?? PRIOR.coChangeMaxCommitFiles;
  /** @type {Map<string, number>} */
  const fileCounts = new Map();
  /** @type {Map<string, Map<string, number>>} */
  const pairCounts = new Map();
  let used = 0;
  for (const files of commits) {
    const unique = [...new Set(files)];
    if (unique.length > maxCommitFiles) continue;
    used++;
    for (const file of unique) fileCounts.set(file, (fileCounts.get(file) ?? 0) + 1);
    const tests = unique.filter(isTestFile);
    for (const file of unique) {
      for (const test of tests) {
        if (test === file) continue;
        let row = pairCounts.get(file);
        if (!row) pairCounts.set(file, (row = new Map()));
        row.set(test, (row.get(test) ?? 0) + 1);
      }
    }
  }
  return { commits: used, fileCounts, pairCounts };
}

/**
 * Beta-Binomial posterior mean of P(test changes | changed file changes), with a Beta prior centred
 * on the test's base churn rate (empirical Bayes) so sparse histories shrink toward that rate.
 * @param {CoChangeStats} stats
 * @param {string} changedFile
 * @param {string} testFile
 * @param {number} [priorStrength]
 */
function coChangeProbability(stats, changedFile, testFile, priorStrength = PRIOR.coChangePriorStrength) {
  if (stats.commits === 0) return 0;
  const baseRate = (stats.fileCounts.get(testFile) ?? 0) / stats.commits;
  const together = stats.pairCounts.get(changedFile)?.get(testFile) ?? 0;
  const trials = stats.fileCounts.get(changedFile) ?? 0;
  return (together + priorStrength * baseRate) / (trials + priorStrength);
}

/** @param {string} file */
function nameTokens(file) {
  const base = path.posix
    .basename(file)
    .replace(/\.(?:c|m)?js$/, "")
    .replace(/\.test$/, "");
  return new Set(base.split(/[_\-.]+/).filter(token => token.length > 1));
}

/** @param {Set<string>} a @param {Set<string>} b */
function jaccard(a, b) {
  if (a.size === 0 || b.size === 0) return 0;
  let intersection = 0;
  for (const token of a) if (b.has(token)) intersection++;
  return intersection / (a.size + b.size - intersection);
}

/** @param {number[]} values @param {number} q */
function quantile(values, q) {
  const sorted = [...values].sort((a, b) => a - b);
  const position = (sorted.length - 1) * q;
  const lower = Math.floor(position);
  const upper = Math.ceil(position);
  return sorted[lower] + (sorted[upper] - sorted[lower]) * (position - lower);
}

/**
 * Build a duration estimator, in priority order:
 *   1. durations measured in this session (actual per-file cost, including import and setup),
 *   2. durations from the Vitest results cache plus a per-file overhead calibrated as the median
 *      residual between measured and cached durations (the cache records test time only),
 *   3. per-file overhead plus file size times a per-byte test-time rate fitted from 1-2; unseen
 *      files use an upper quantile of the fitted rates so the estimate errs on the conservative side.
 * @param {{ sizes: Map<string, number>, observedMs?: Map<string, number>, cachedMs?: Map<string, number> }} input
 * @returns {(file: string) => number}
 */
function createDurationEstimator({ sizes, observedMs = new Map(), cachedMs = new Map() }) {
  /** @type {number[]} */
  const residuals = [];
  for (const [file, observed] of observedMs) {
    const cached = cachedMs.get(file);
    if (cached !== undefined) residuals.push(observed - cached);
  }
  const overheadMs = residuals.length > 0 ? Math.max(quantile(residuals, 0.5), 0) : DURATION_MODEL.defaultOverheadMs;
  /** @type {number[]} */
  const rates = [];
  for (const file of new Set([...observedMs.keys(), ...cachedMs.keys()])) {
    const size = sizes.get(file);
    const cached = cachedMs.get(file);
    const observed = observedMs.get(file);
    const testMs = cached ?? Math.max((observed ?? 0) - overheadMs, 0);
    if (size) rates.push(testMs / size);
  }
  const unseenRate = rates.length >= DURATION_MODEL.minimumSamples ? quantile(rates, DURATION_MODEL.unseenRateQuantile) : DURATION_MODEL.defaultMsPerKiB / 1024;
  return file => {
    const observed = observedMs.get(file);
    if (observed !== undefined) return Math.max(observed, DURATION_MODEL.minimumMs);
    const cached = cachedMs.get(file);
    const testMs = cached ?? (sizes.get(file) ?? 0) * unseenRate;
    return Math.max(testMs + overheadMs, DURATION_MODEL.minimumMs);
  };
}

/** @param {Array<{ p: number }>} evidence */
function noisyOr(evidence) {
  return 1 - evidence.reduce((miss, { p }) => miss * (1 - Math.min(Math.max(p, 0), 1)), 1);
}

/**
 * A scored test file. `targets` maps each potential regression the test can reveal (a changed
 * source file, the test itself, global configuration, ...) to the probability that the test
 * detects it; `probability` is the noisy-OR over all targets.
 * @typedef {{ file: string, probability: number, reasons: string[], targets: Map<string, number> }} ScoredTest
 */

/**
 * @param {{
 *   tests: string[],
 *   changedFiles: string[],
 *   graph: Map<string, Set<string>>,
 *   coChange?: CoChangeStats,
 *   globalFiles?: Set<string>,
 *   knownFailures?: Set<string>,
 * }} input
 * @returns {ScoredTest[]}
 */
function scoreTests({ tests, changedFiles, graph, coChange, globalFiles = new Set(), knownFailures = new Set() }) {
  const changed = new Set(changedFiles);
  // A changed test file is direct evidence only for itself; it does not make other tests suspect.
  const changedSources = [...changed].filter(file => !isTestFile(file));
  const distancesBySource = new Map(changedSources.map(file => [file, dependencyDistances(graph, [file])]));
  const tokensBySource = new Map(changedSources.map(file => [file, nameTokens(file)]));
  const globalChanged = changedFiles.filter(file => globalFiles.has(file));
  return tests.map(test => {
    /** @type {Map<string, number>} */
    const targets = new Map([[`base:${test}`, PRIOR.base]]);
    /** @type {string[]} */
    const reasons = [];
    if (changed.has(test)) {
      targets.set(`test:${test}`, 1);
      reasons.push("test changed");
    }
    const testTokens = nameTokens(test);
    /** @type {{ distance: number, source: string } | undefined} */
    let nearest;
    let bestCoChange = { p: 0, source: "" };
    let bestName = { score: 0, source: "" };
    for (const source of changedSources) {
      /** @type {{ p: number }[]} */
      const evidence = [];
      const distance = distancesBySource.get(source)?.get(test);
      if (distance !== undefined && distance > 0) {
        evidence.push({ p: PRIOR.dependencyFirstHop * PRIOR.dependencyDecay ** (distance - 1) });
        if (!nearest || distance < nearest.distance) nearest = { distance, source };
      }
      if (coChange) {
        const p = coChangeProbability(coChange, source, test);
        evidence.push({ p });
        if (p > bestCoChange.p) bestCoChange = { p, source };
      }
      const score = jaccard(testTokens, tokensBySource.get(source) ?? new Set());
      if (score > 0) {
        evidence.push({ p: PRIOR.nameSimilarityWeight * score });
        if (score > bestName.score) bestName = { score, source };
      }
      const p = noisyOr(evidence);
      if (p > 0) targets.set(`source:${source}`, p);
    }
    if (nearest) reasons.push(`imports ${nearest.source} (depth ${nearest.distance})`);
    if (bestCoChange.p >= 0.05) reasons.push(`co-changes with ${bestCoChange.source}`);
    if (bestName.score > 0) reasons.push(`name matches ${bestName.source}`);
    if (globalChanged.length > 0) {
      targets.set("global-config", PRIOR.globalConfig);
      reasons.push(`global config ${globalChanged[0]} changed`);
    }
    if (knownFailures.has(test)) {
      targets.set(`failure:${test}`, PRIOR.knownFailure);
      reasons.push("failed previously");
    }
    const probability = noisyOr([...targets.values()].map(p => ({ p })));
    return { file: test, probability, reasons, targets };
  });
}

/**
 * Expected number of not-yet-detected regressions a test would reveal, given the residual miss
 * probability of each target after the tests already run (absent targets have residual 1).
 * @param {{ targets: Map<string, number> }} item
 * @param {Map<string, number>} residual
 */
function marginalGain(item, residual) {
  let gain = 0;
  for (const [target, p] of item.targets) gain += (residual.get(target) ?? 1) * p;
  return gain;
}

/**
 * Update residual miss probabilities after a test ran (independent detection per target).
 * @param {Map<string, number>} residual
 * @param {{ targets: Map<string, number> }} item
 */
function recordRun(residual, item) {
  for (const [target, p] of item.targets) residual.set(target, (residual.get(target) ?? 1) * (1 - p));
}

/**
 * Expected regression coverage: the fraction of detectable regressions (summed over targets) that
 * the tests already run are expected to reveal.
 * @param {Array<{ targets: Map<string, number> }>} items all candidate tests
 * @param {Map<string, number>} residual
 */
function expectedCoverage(items, residual) {
  /** @type {Map<string, number>} */
  const allMiss = new Map();
  for (const item of items) for (const [target, p] of item.targets) allMiss.set(target, (allMiss.get(target) ?? 1) * (1 - p));
  let detectable = 0;
  let detected = 0;
  for (const [target, miss] of allMiss) {
    detectable += 1 - miss;
    detected += 1 - (residual.get(target) ?? 1);
  }
  return detectable > 0 ? Math.min(detected / detectable, 1) : 1;
}

/**
 * Order by Smith's rule on marginal gain: expected newly detected regressions per millisecond,
 * breaking ties by probability then path.
 * @template {ScoredTest} T
 * @param {T[]} scored
 * @param {(file: string) => number} estimateMs
 * @param {Map<string, number>} [residual]
 * @returns {T[]}
 */
function orderByExpectedValue(scored, estimateMs, residual = new Map()) {
  const value = new Map(scored.map(item => [item.file, marginalGain(item, residual) / estimateMs(item.file)]));
  return [...scored].sort((a, b) => (value.get(b.file) ?? 0) - (value.get(a.file) ?? 0) || b.probability - a.probability || a.file.localeCompare(b.file));
}

/**
 * Greedily take the next batch (cost-benefit greedy for budgeted submodular coverage): repeatedly
 * admit the file with the highest marginal gain per estimated millisecond among those that fit the
 * remaining budget, discounting targets already covered by earlier picks. The batch closes when the
 * best remaining file would push it past its target size. Files that do not fit stay queued.
 * @template {ScoredTest} T
 * @param {T[]} queue
 * @param {(file: string) => number} estimateMs
 * @param {number} remainingMs
 * @param {number} batchTargetMs
 * @param {Map<string, number>} [residual] residual miss probabilities; not modified
 * @returns {{ batch: T[], rest: T[] }}
 */
function takeBatch(queue, estimateMs, remainingMs, batchTargetMs, residual = new Map()) {
  const pending = [...queue];
  const planningResidual = new Map(residual);
  /** @type {T[]} */
  const batch = [];
  let planned = 0;
  for (;;) {
    let bestIndex = -1;
    let bestValue = -1;
    for (let i = 0; i < pending.length; i++) {
      const estimate = estimateMs(pending[i].file);
      if (planned + estimate > remainingMs) continue;
      const value = marginalGain(pending[i], planningResidual) / estimate;
      if (value > bestValue || (value === bestValue && bestIndex >= 0 && pending[i].probability > pending[bestIndex].probability)) {
        bestIndex = i;
        bestValue = value;
      }
    }
    if (bestIndex < 0) break;
    const best = pending[bestIndex];
    const estimate = estimateMs(best.file);
    if (batch.length > 0 && planned + estimate > batchTargetMs) break;
    pending.splice(bestIndex, 1);
    batch.push(best);
    planned += estimate;
    recordRun(planningResidual, best);
  }
  return { batch, rest: pending };
}

module.exports = {
  DURATION_MODEL,
  MODULE_FILE_PATTERN,
  PRIOR,
  buildDependencyGraph,
  coChangeProbability,
  computeCoChangeStats,
  createDurationEstimator,
  dependencyDistances,
  expectedCoverage,
  extractLocalDependencies,
  isTestFile,
  jaccard,
  marginalGain,
  nameTokens,
  orderByExpectedValue,
  parseGitLogNameOnly,
  quantile,
  recordRun,
  scoreTests,
  takeBatch,
  toPosix,
};
