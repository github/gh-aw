// Run impacted Vitest files in statistical priority order within a wall-clock budget.
//
// Usage: node scripts/run_impacted_tests.mjs [--max-seconds N] [--min-probability P] [--history-commits N]
//          [--cache-dir DIR] [--] <changed files...>
// Changed files may be relative to this package or to the repository root (actions/setup/js/...).
// Test files whose estimated detection probability is below --min-probability are not candidates.
// --cache-dir relocates Vite's cache (and Vitest's results.json duration history) so CI can persist it.
//
// Budget semantics: files are admitted only while their estimated duration fits the remaining
// budget minus a reserve for the in-flight test; at the soft deadline the current run is cancelled
// gracefully, and at the hard deadline the process exits. Files that did not run are reported as
// deferred and do not fail the run; the full sharded suite still covers them.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { createVitest } from "vitest/node";

const require = createRequire(import.meta.url);
const priority = require("./impacted_test_priority.cjs");

const PACKAGE_ROOT = path.resolve(import.meta.dirname, "..");
const REPO_PREFIX = "actions/setup/js/";
const EXCLUDED_TESTS = [/\.integration\.test\.cjs$/, /(^|\/)frontmatter_hash_github_api\.test\.cjs$/, /(^|\/)git_simulator_memory_helpers\.test\.cjs$/];
const GLOBAL_CONFIG_FILES = ["vitest.config.mjs"];
const SKIPPED_DIRECTORIES = new Set(["node_modules", "dist", "coverage"]);
const BATCH_TARGET_MS = 15_000;
const PLAN_PREVIEW = 15;

function parseArgs(argv) {
  const options = { maxSeconds: 120, minProbability: 0.02, historyCommits: 500, cacheDir: "", changed: [] };
  const numericOptions = { "--max-seconds": "maxSeconds", "--min-probability": "minProbability", "--history-commits": "historyCommits" };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--") {
      options.changed.push(...argv.slice(i + 1));
      break;
    }
    if (arg in numericOptions) {
      const value = Number(argv[++i]);
      if (!Number.isFinite(value) || value <= 0) throw new Error(`${arg} requires a positive number`);
      options[numericOptions[arg]] = value;
    } else if (arg === "--cache-dir") {
      options.cacheDir = argv[++i] ?? "";
      if (!options.cacheDir) throw new Error("--cache-dir requires a directory");
    } else if (arg.startsWith("--")) {
      throw new Error(`Unknown option: ${arg}`);
    } else {
      options.changed.push(arg);
    }
  }
  options.changed = [...new Set(options.changed.filter(Boolean).map(file => priority.toPosix(file).replace(REPO_PREFIX, "")))];
  return options;
}

function listModuleFiles(dir = PACKAGE_ROOT, prefix = "") {
  const files = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name.startsWith(".") || SKIPPED_DIRECTORIES.has(entry.name)) continue;
    const relative = prefix ? `${prefix}/${entry.name}` : entry.name;
    if (entry.isDirectory()) files.push(...listModuleFiles(path.join(dir, entry.name), relative));
    else if (priority.MODULE_FILE_PATTERN.test(entry.name)) files.push(relative);
  }
  return files;
}

function readCoChangeHistory(maxCommits) {
  try {
    const output = execFileSync("git", ["log", "--no-merges", "--relative", "--name-only", "--format=%x00%H", "-n", String(maxCommits), "--", "."], {
      cwd: PACKAGE_ROOT,
      encoding: "utf8",
      maxBuffer: 64 * 1024 * 1024,
      stdio: ["ignore", "pipe", "ignore"],
      timeout: 10_000,
    });
    return priority.computeCoChangeStats(priority.parseGitLogNameOnly(output));
  } catch {
    return undefined;
  }
}

function moduleCostMs(testModule) {
  const d = testModule.diagnostic();
  return d.environmentSetupDuration + d.prepareDuration + d.collectDuration + d.setupDuration + d.duration;
}

function formatSeconds(ms) {
  return `${(ms / 1000).toFixed(1)}s`;
}

function writeStepSummary(lines) {
  const summaryFile = process.env.GITHUB_STEP_SUMMARY;
  if (summaryFile) fs.appendFileSync(summaryFile, `${lines.join("\n")}\n`);
}

async function main() {
  const startedAt = Date.now();
  const options = parseArgs(process.argv.slice(2));
  const budgetMs = options.maxSeconds * 1000;
  // Reserve time for the in-flight test to finish after a graceful cancellation.
  const reserveMs = Math.min(15_000, budgetMs / 4);
  const softDeadline = startedAt + budgetMs - reserveMs;
  const hardDeadline = startedAt + budgetMs;

  const viteOverrides = options.cacheDir ? { cacheDir: path.resolve(options.cacheDir) } : {};
  const vitest = await createVitest({ watch: false, run: true, fileParallelism: false, passWithNoTests: true }, viteOverrides);
  const outcome = { ran: [], failed: [], unhandledErrors: 0, cancelled: false };
  let scheduled = [];
  // Residual probability that a regression in each target is still undetected.
  const residual = new Map();

  const report = () => {
    const elapsed = Date.now() - startedAt;
    const coverage = scheduled.length > 0 ? priority.expectedCoverage(scheduled, residual) : 1;
    const lines = [
      `### Impacted JavaScript tests (budget ${options.maxSeconds}s)`,
      "",
      `- Ran ${outcome.ran.length} of ${scheduled.length} candidate files (p ≥ ${options.minProbability}) in ${formatSeconds(elapsed)}${outcome.cancelled ? " (cancelled at deadline)" : ""}.`,
      `- Failed files: ${outcome.failed.length}${outcome.failed.length ? ` (${outcome.failed.join(", ")})` : ""}.`,
      `- Deferred ${scheduled.length - outcome.ran.length} files beyond the budget.`,
      `- Expected regression coverage: ${(coverage * 100).toFixed(1)}% of what all candidates could detect.`,
    ];
    console.log(`\n${lines.slice(2).join("\n")}`);
    writeStepSummary(lines);
  };

  const hardTimer = setTimeout(() => {
    console.error(`Hard time budget of ${options.maxSeconds}s reached; stopping impacted JavaScript tests.`);
    outcome.cancelled = true;
    report();
    process.exit(outcome.failed.length > 0 || outcome.unhandledErrors > 0 ? 1 : 0);
  }, hardDeadline - Date.now());
  hardTimer.unref();

  try {
    await vitest.standalone();
    const specs = (await vitest.globTestSpecifications()).filter(spec => {
      const file = priority.toPosix(path.relative(PACKAGE_ROOT, spec.moduleId));
      return !EXCLUDED_TESTS.some(pattern => pattern.test(file));
    });
    const specByFile = new Map(specs.map(spec => [priority.toPosix(path.relative(PACKAGE_ROOT, spec.moduleId)), spec]));
    const tests = [...specByFile.keys()];
    if (tests.length === 0 || options.changed.length === 0) {
      console.log("No impacted JavaScript test candidates.");
      return 0;
    }

    const moduleFiles = listModuleFiles();
    const sources = new Map();
    const sizes = new Map();
    for (const file of moduleFiles) {
      const source = fs.readFileSync(path.join(PACKAGE_ROOT, file), "utf8");
      sources.set(file, source);
      sizes.set(file, Buffer.byteLength(source));
    }
    const cachedMs = new Map();
    const knownFailures = new Set();
    for (const [file, spec] of specByFile) {
      const cached = vitest.cache.getTestSpecificationResult(spec);
      if (cached?.duration) cachedMs.set(file, cached.duration);
      if (cached?.failed) knownFailures.add(file);
    }
    const setupFiles = (vitest.config.setupFiles ?? []).map(file => priority.toPosix(path.relative(PACKAGE_ROOT, file)));
    const coChange = readCoChangeHistory(options.historyCommits);
    const scored = priority.scoreTests({
      tests,
      changedFiles: options.changed,
      graph: priority.buildDependencyGraph(sources, options.changed),
      coChange,
      globalFiles: new Set([...GLOBAL_CONFIG_FILES, ...setupFiles]),
      knownFailures,
    });

    const observedMs = new Map();
    let estimate = priority.createDurationEstimator({ sizes, observedMs, cachedMs });
    const candidates = scored.filter(item => item.probability >= options.minProbability);
    let queue = candidates;
    scheduled = candidates;
    if (queue.length === 0) {
      console.log(`No test files reach p ≥ ${options.minProbability} for ${options.changed.length} changed files; nothing to run.`);
      return 0;
    }
    console.log(
      `Prioritized ${queue.length} of ${scored.length} test files (p ≥ ${options.minProbability}) for ${options.changed.length} changed files ` +
        `(co-change history: ${coChange ? `${coChange.commits} commits` : "unavailable"}, cached durations: ${cachedMs.size}).`
    );
    const preview = priority.takeBatch(queue, estimate, Number.POSITIVE_INFINITY, Number.POSITIVE_INFINITY, residual).batch.slice(0, PLAN_PREVIEW);
    for (const item of preview) {
      console.log(`  p=${item.probability.toFixed(3)} est=${formatSeconds(estimate(item.file))} ${item.file}${item.reasons.length ? ` [${item.reasons.join("; ")}]` : ""}`);
    }

    const softTimer = setTimeout(() => {
      outcome.cancelled = true;
      vitest.cancelCurrentRun("time-budget").catch(() => {});
    }, softDeadline - Date.now());
    softTimer.unref();

    while (queue.length > 0 && !outcome.cancelled) {
      const { batch, rest } = priority.takeBatch(queue, estimate, softDeadline - Date.now(), BATCH_TARGET_MS, residual);
      if (batch.length === 0) break;
      queue = rest;
      const batchByFile = new Map(batch.map(item => [item.file, item]));
      const result = await vitest.runTestSpecifications(batch.map(item => specByFile.get(item.file)));
      outcome.unhandledErrors += result.unhandledErrors.length;
      for (const testModule of result.testModules) {
        const file = priority.toPosix(path.relative(PACKAGE_ROOT, testModule.moduleId));
        const item = batchByFile.get(file);
        // Vitest accumulates modules across runs; only account for this batch.
        if (!item) continue;
        batchByFile.delete(file);
        const state = testModule.state();
        if (state === "failed") outcome.failed.push(file);
        if (state === "passed" || state === "failed" || state === "skipped") {
          outcome.ran.push(file);
          observedMs.set(file, moduleCostMs(testModule));
          priority.recordRun(residual, item);
        }
      }
      estimate = priority.createDurationEstimator({ sizes, observedMs, cachedMs });
    }
    clearTimeout(softTimer);
    report();
    return outcome.failed.length > 0 || outcome.unhandledErrors > 0 ? 1 : 0;
  } finally {
    await vitest.close();
  }
}

main().then(
  code => process.exit(code),
  error => {
    console.error(error);
    process.exit(1);
  }
);
