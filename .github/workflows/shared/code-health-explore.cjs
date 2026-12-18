const { execFileSync, spawnSync } = require("node:child_process");
const { closeSync, existsSync, mkdirSync, openSync, readFileSync, readSync, renameSync, writeFileSync } = require("node:fs");
const { extname, join, relative, resolve } = require("node:path");

const ROOT = process.env.GH_AW_CACHE_DIR || "/tmp/gh-aw/cache-memory";
const STATE_FILE = join(ROOT, "checked.json");
const TMP_FILE = join(ROOT, "checked.tmp.json");
const OUTCOMES = new Set(["clean", "known", "proposed"]);
const DAY_MS = 24 * 60 * 60 * 1000;
const PICK_COUNT = 2;
const LENSES = ["Encapsulation", "Cohesion", "Coupling", "State ownership", "Abstraction"];
const MAX_COCHANGE_PATHS = 25;

const CODE_EXTS = new Set([
  ".go",
  ".ts",
  ".tsx",
  ".mts",
  ".cts",
  ".js",
  ".jsx",
  ".mjs",
  ".cjs",
  ".py",
  ".rs",
  ".java",
  ".kt",
  ".kts",
  ".cs",
  ".fs",
  ".rb",
  ".php",
  ".c",
  ".cc",
  ".cpp",
  ".h",
  ".hpp",
  ".m",
  ".mm",
  ".swift",
  ".scala",
  ".dart",
  ".ex",
  ".exs",
  ".lua",
  ".groovy",
  ".hs",
  ".clj",
  ".zig",
  ".vue",
  ".svelte",
  ".sh",
]);

// High-confidence exclusions only: never drop common source names like bin/, build/, target/, or out/.
const EXCLUDE_ANY_DEPTH = /(^|\/)(?:\.[^/]+|vendor|third_party|node_modules|testdata|test_data|fixtures|__mocks__|__fixtures__|testFixtures)\//i;
const EXCLUDE_ROOT_DIR = /^(?:docs|docs[-_]?site|website|public|examples|e2e|benches|migrations)\//i;
const TEST_FILE = /(^|\/)(?:tests?|spec|__tests__)\/|[._](?:test|spec|stories)\.|(^|\/)(?:test_|tests\.[^/]+$|conftest\.py$)|Tests?\.(?:java|kt|cs|swift|php|rb|scala)$|\.min\.js$/i;
const GENERATED_MARKER = /DO NOT EDIT|@generated|Code generated/;

const REPO_ROOT = resolve(execFileSync("git", ["rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim());

function normalizeTarget(raw) {
  if (typeof raw !== "string") return "";
  const trimmed = raw.trim();
  if (!trimmed || trimmed.includes("\0") || trimmed.length > 400) return "";
  const rel = relative(REPO_ROOT, resolve(REPO_ROOT, trimmed)).replace(/\\/g, "/");
  if (!rel || rel.startsWith("../") || rel === ".." || rel.includes("\0")) return "";
  return rel;
}

function loadState() {
  if (!existsSync(STATE_FILE)) return {};
  try {
    const data = JSON.parse(readFileSync(STATE_FILE, "utf8"));
    if (!data || typeof data !== "object" || Array.isArray(data)) throw new Error("not an object");
    const clean = {};
    for (const [key, entry] of Object.entries(data)) {
      const norm = normalizeTarget(key);
      if (norm && entry && typeof entry === "object" && typeof entry.ts === "number" && Number.isFinite(entry.ts) && OUTCOMES.has(entry.outcome)) {
        clean[norm] = { ts: entry.ts, outcome: entry.outcome };
      }
    }
    return clean;
  } catch (err) {
    console.error(`Warning: resetting corrupt ${STATE_FILE}: ${err.message}`);
    return {};
  }
}

function parseCooldownDays(args) {
  for (const arg of args) {
    if (arg.startsWith("--cooldown-days=")) {
      const days = Number(arg.slice("--cooldown-days=".length));
      if (Number.isFinite(days) && days >= 0) return days;
    }
  }
  return 30;
}

function isReadableNonGenerated(relPath) {
  try {
    const fd = openSync(join(REPO_ROOT, relPath), "r");
    try {
      const buf = Buffer.alloc(512);
      const n = readSync(fd, buf, 0, 512, 0);
      return !GENERATED_MARKER.test(buf.toString("utf8", 0, n));
    } finally {
      closeSync(fd);
    }
  } catch {
    return false;
  }
}

function listTrackedFiles() {
  const raw = execFileSync("git", ["ls-files", "-z"], {
    cwd: REPO_ROOT,
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
  });
  return raw.split("\0").filter(Boolean);
}

function isSourceCandidate(path) {
  if (!CODE_EXTS.has(extname(path).toLowerCase())) return false;
  if (path.endsWith(".pb.go") || path.endsWith(".d.ts")) return false;
  if (EXCLUDE_ANY_DEPTH.test(path) || EXCLUDE_ROOT_DIR.test(path) || TEST_FILE.test(path)) return false;
  return true;
}

function recentCommitCounts(target) {
  // Rename detection can require uncached blobs in the credential-free checkout.
  // -m includes merges; the extra NUL separates commits from NUL-delimited filenames.
  const log = spawnSync("git", ["log", "--first-parent", "-m", "-z", "--no-renames", "--min-parents=1", "-200", "--since=30 days ago", "--name-only", "--format=%x00"], {
    cwd: REPO_ROOT,
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
    stdio: ["ignore", "pipe", "ignore"],
  });
  // History is a hint. Discard partial output on failure or overflow and keep reviewing current source.
  if (log.error || log.status !== 0) {
    const reason = log.error?.message ?? log.signal ?? `exit ${log.status}`;
    console.error(`Recent history unavailable (git log): ${reason}`);
    return null;
  }
  const counts = new Map();
  for (const commit of log.stdout.split("\0\0\n")) {
    const paths = commit.split("\0").filter(Boolean);
    // Bulk edits still count for sampling but are weak evidence of a shared responsibility.
    if (target && (paths.length > MAX_COCHANGE_PATHS || !paths.includes(target))) continue;
    for (const path of paths) counts.set(path, (counts.get(path) || 0) + 1);
  }
  return counts;
}

function changedTogether(target, tracked) {
  const counts = recentCommitCounts(target);
  if (!counts) return null;

  const peers = [];
  for (const [path, commits] of [...counts].sort((a, b) => b[1] - a[1])) {
    if (commits < 2 || peers.length === 3) break;
    if (path !== target && tracked.has(path) && isSourceCandidate(path) && isReadableNonGenerated(path)) {
      peers.push({ path, commits });
    }
  }
  return peers;
}

const [cmd, ...rest] = process.argv.slice(2);
const cooldownDays = parseCooldownDays(rest);
const positional = rest.filter(a => !a.startsWith("--"));
const now = Date.now();
const cooldownMs = cooldownDays * DAY_MS;

if (cmd === "pick") {
  const checked = loadState();
  const candidates = listTrackedFiles().filter(isSourceCandidate);
  const commits = recentCommitCounts();

  const eligible = [];
  let skippedCooldown = 0;
  for (const target of candidates) {
    const prev = checked[target];
    if (prev && now - prev.ts < cooldownMs) {
      skippedCooldown++;
      continue;
    }
    const recentCommits = commits ? commits.get(target) || 0 : null;
    // Efraimidis-Spirakis single-pass weighted shuffle: weight = sqrt(1 + recentCommits).
    const weight = Math.sqrt(1 + (recentCommits ?? 0));
    const key = Math.pow(Math.random() || Number.MIN_VALUE, 1 / weight);
    eligible.push({ target, recentCommits, key });
  }

  eligible.sort((a, b) => b.key - a.key);
  const picked = [];
  for (const item of eligible) {
    if (picked.length >= PICK_COUNT) break;
    if (!isReadableNonGenerated(item.target)) continue;
    picked.push({ target: item.target, recentCommits: item.recentCommits });
  }

  console.log(
    JSON.stringify(
      {
        totalCandidates: candidates.length,
        eligibleCount: eligible.length,
        skippedCooldown,
        picked,
      },
      null,
      2
    )
  );
} else if (cmd === "focus") {
  const run = Number(positional[0]);
  const target = normalizeTarget(positional[1]);
  if (!Number.isSafeInteger(run) || run < 1 || !target || positional.length !== 2) {
    throw new Error("Usage: code-health-explore.cjs focus <run-number> <path>");
  }
  const tracked = new Set(listTrackedFiles());
  if (!tracked.has(target)) throw new Error(`Target is not a tracked repository file: "${target}"`);

  const startingLens = LENSES[(run - 1) % LENSES.length];
  console.log(JSON.stringify({ startingLens, changedTogether: changedTogether(target, tracked) }, null, 2));
} else if (cmd === "record") {
  const [outcome, rawTarget] = positional;
  const target = normalizeTarget(rawTarget);
  if (!OUTCOMES.has(outcome) || !target) {
    throw new Error("Usage: code-health-explore.cjs record <clean|known|proposed> <path> [--cooldown-days=N]");
  }
  const tracked = new Set(listTrackedFiles());
  if (!tracked.has(target)) {
    throw new Error(`Target is not a tracked repository file: "${target}"`);
  }

  const checked = loadState();
  checked[target] = { ts: now, outcome };

  const pruned = Object.fromEntries(Object.entries(checked).filter(([, e]) => now - e.ts < cooldownMs));

  mkdirSync(ROOT, { recursive: true });
  writeFileSync(TMP_FILE, JSON.stringify(pruned, null, 2));
  renameSync(TMP_FILE, STATE_FILE);
  console.log(JSON.stringify({ recorded: target, outcome, activeCooldowns: Object.keys(pruned).length }, null, 2));
} else {
  throw new Error("Usage: code-health-explore.cjs <pick|focus|record> [options]");
}
