// @ts-check
// Host preparation only. Capture immutable checkout identities before the agent
// starts; transport them as step/job outputs, never through agent-owned artifacts.
const fs = require("node:fs");
const path = require("node:path");
const { execGitFileSync } = require("./git_helpers.cjs");
const { workspacePath, validateSingleRepository } = require("./checkout_dynamic.cjs");

/** @typedef {{name: string, sha: string}} CheckoutRef */
/** @typedef {{repository: string, path: string, sha: string, refs?: CheckoutRef[]}} CheckoutState */

const MAX_STATE_BYTES = 128 * 1024;
const MAX_REF_LIST_BYTES = 64 * 1024 * 1024;
const VALID_REF_NAME = /^refs\/(remotes|tags)\//;
const INVALID_REF_CHARS = /[\s\x00-\x1f\x7f:]/;
const COMMIT_SHA = /^[a-f0-9]{40}$/;

/** @param {string | undefined} input
 * @returns {Record<string, CheckoutState[]>}
 */
function validate(input) {
  if (!input) throw new Error("Missing pre-agent checkout state");
  if (Buffer.byteLength(input) > MAX_STATE_BYTES) throw new Error("Pre-agent checkout state exceeds 128 KiB; reduce checkout.fetch or split the repository selection across workflows");
  let state;
  try {
    state = JSON.parse(input);
  } catch (cause) {
    throw new Error("Invalid pre-agent checkout JSON", { cause });
  }
  if (!state || typeof state !== "object" || Array.isArray(state)) throw new Error("Invalid pre-agent checkout state");
  for (const [key, entries] of Object.entries(state)) {
    if (!/^(root|checkout_\d+)$/.test(key) || !Array.isArray(entries)) throw new Error("Invalid checkout state entry");
    for (const entry of entries) {
      if (!entry || typeof entry !== "object") throw new Error("Invalid checkout state entry");
      validateSingleRepository(entry.repository);
      if (entry.refs !== undefined && (!Array.isArray(entry.refs) || entry.refs.some(ref => !ref || typeof ref.name !== "string" || !VALID_REF_NAME.test(ref.name) || INVALID_REF_CHARS.test(ref.name) || !COMMIT_SHA.test(ref.sha)))) {
        throw new Error("Invalid recorded checkout refs");
      }
      if (typeof entry.sha !== "string" || !COMMIT_SHA.test(entry.sha)) throw new Error("Checkout state requires an immutable commit SHA");
      if (
        typeof entry.path !== "string" ||
        path.isAbsolute(entry.path) ||
        entry.path.includes("\\") ||
        entry.path.includes("${{") ||
        entry.path.split("/").some(part => part === ".." || part === ".git") ||
        /[\x00-\x1f\x7f]/.test(entry.path)
      ) {
        throw new Error("Checkout state path must stay inside the workspace");
      }
    }
  }
  return state;
}

/** @param {string} output
 * @returns {CheckoutRef[]}
 */
function parseRefLines(output) {
  return output
    .split("\n")
    .filter(Boolean)
    .map(line => {
      const [name, sha] = line.split(" ");
      return { name, sha };
    });
}

/** @param {(args: string[], overrides?: Partial<import('child_process').ExecFileSyncOptionsWithStringEncoding>) => string} git
 * @returns {boolean}
 */
function isFullHistoryCheckout(git) {
  try {
    return git(["rev-parse", "--is-shallow-repository"]) === "false";
  } catch {
    return false;
  }
}

/** Keep only default/active workflow refs when a full-history checkout has too many refs
 * to serialize into a 128 KiB job output. Detection replays fetch-depth: 0 with full
 * history, so its object store already contains all branch ancestors; threat_bundle_diff
 * still fails closed if any bundle prerequisite is missing.
 * @param {(args: string[], overrides?: Partial<import('child_process').ExecFileSyncOptionsWithStringEncoding>) => string} git
 * @param {CheckoutRef[] | null} allRefs
 * @returns {CheckoutRef[]}
 */
function selectPriorityRefs(git, allRefs) {
  /** @type {Set<string>} */
  const wanted = new Set(["refs/remotes/origin/HEAD"]);
  try {
    const headTarget = git(["symbolic-ref", "-q", "refs/remotes/origin/HEAD"]);
    if (headTarget) wanted.add(headTarget);
  } catch {
    /* Checkout may not have origin/HEAD configured. */
  }
  for (const name of [process.env.GITHUB_BASE_REF, process.env.GITHUB_HEAD_REF, process.env.GITHUB_REF_NAME]) {
    if (!name || INVALID_REF_CHARS.test(name)) continue;
    wanted.add(`refs/remotes/origin/${name}`);
    wanted.add(`refs/tags/${name}`);
  }
  if (allRefs !== null) {
    return allRefs.filter(ref => wanted.has(ref.name));
  }
  /** @type {CheckoutRef[]} */
  const resolved = [];
  for (const name of wanted) {
    if (!VALID_REF_NAME.test(name) || INVALID_REF_CHARS.test(name)) continue;
    try {
      const sha = git(["rev-parse", "--verify", "--quiet", `${name}^{object}`]);
      if (COMMIT_SHA.test(sha)) resolved.push({ name, sha });
    } catch {
      /* Candidate ref does not exist in this checkout. */
    }
  }
  return resolved;
}

function capture() {
  const workspace = process.env.GITHUB_WORKSPACE;
  const runnerTemp = process.env.RUNNER_TEMP;
  if (!workspace || !runnerTemp) throw new Error("Checkout capture requires GITHUB_WORKSPACE and RUNNER_TEMP");
  const count = Number(process.env.GH_AW_CHECKOUT_STATE_COUNT);
  if (!Number.isSafeInteger(count) || count < 0) throw new Error("Invalid checkout capture count");
  /** @type {Record<string, CheckoutState[]>} */
  const state = {};
  /** @type {Map<CheckoutState, (args: string[], overrides?: Partial<import('child_process').ExecFileSyncOptionsWithStringEncoding>) => string>} */
  const checkoutGit = new Map();
  for (let i = 0; i < count; i++) {
    const prefix = `GH_AW_CHECKOUT_STATE_${i}_`;
    const key = process.env[`${prefix}KEY`] || "";
    const outcome = process.env[`${prefix}OUTCOME`];
    if (outcome !== undefined && outcome !== "success") {
      state[key] = [];
      continue;
    }
    const dynamic = process.env[`${prefix}DYNAMIC`] || "";
    if (dynamic && !/^\d+$/.test(dynamic)) throw new Error("Invalid dynamic checkout index");
    try {
      const entries = dynamic ? JSON.parse(fs.readFileSync(path.join(runnerTemp, "gh-aw", "dynamic-checkouts", `${dynamic}.json`), "utf8")) : [{ repository: process.env[`${prefix}REPOSITORY`], path: process.env[`${prefix}PATH`] || "." }];
      state[key] = entries
        .map(entry => {
          const relative = path.posix.normalize(entry.path || ".");
          const dir = relative === "." || relative === "./" ? fs.realpathSync(workspace) : workspacePath(workspace, entry.path);
          // A workflow with no local repository may still produce non-patch outputs.
          // Record no checkout instead of manufacturing an unrelated default checkout.
          if (!fs.existsSync(path.join(dir, ".git"))) return null;
          /** @type {import('child_process').ExecFileSyncOptionsWithStringEncoding} */
          const options = {
            encoding: "utf8",
            timeout: 10000,
            maxBuffer: MAX_STATE_BYTES,
            env: { PATH: process.env.PATH, HOME: runnerTemp, GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null", GIT_NO_LAZY_FETCH: "1", GIT_TERMINAL_PROMPT: "0", GIT_NO_REPLACE_OBJECTS: "1" },
          };
          const git = (/** @type {string[]} */ args, /** @type {Partial<import('child_process').ExecFileSyncOptionsWithStringEncoding>} */ overrides = {}) => execGitFileSync(["-C", dir, ...args], { ...options, ...overrides }).trim();
          // A later authored checkout may have replaced a configured repository at
          // the same path. Only its matching descriptor can supply replay credentials.
          let origin = "";
          try {
            origin = git(["config", "--get", "remote.origin.url"]);
          } catch {
            /* A local-only checkout may have no origin. */
          }
          const originRepo = origin.match(/[:/]([^/:]+\/[^/]+?)(?:\.git)?$/)?.[1];
          if (originRepo && originRepo.toLowerCase() !== entry.repository.toLowerCase()) return null;
          const sha = git(["rev-parse", "--verify", "HEAD^{commit}"]);
          /** @type {CheckoutRef[]} */
          let refs;
          try {
            refs = parseRefLines(git(["for-each-ref", "--format=%(refname) %(objectname)", "refs/remotes/", "refs/tags/"], { maxBuffer: MAX_REF_LIST_BYTES }));
          } catch (error) {
            if (error && typeof error === "object" && "code" in error && error.code === "ENOBUFS" && isFullHistoryCheckout(git)) {
              refs = selectPriorityRefs(git, null);
            } else {
              throw error;
            }
          }
          const checkoutPath = relative === "./" ? "." : relative;
          // Keep only the final occupant of each destination, including root aliases.
          for (const entries of Object.values(state)) {
            for (let n = entries.length - 1; n >= 0; n--) {
              if (entries[n].path === checkoutPath) {
                checkoutGit.delete(entries[n]);
                entries.splice(n, 1);
              }
            }
          }
          /** @type {CheckoutState} */
          const recorded = { repository: entry.repository, path: checkoutPath, sha, refs };
          checkoutGit.set(recorded, git);
          return recorded;
        })
        .filter(Boolean);
    } catch (cause) {
      throw new Error(`Unable to record prepared checkout ${key} for detection`, { cause });
    }
  }
  let serialized = JSON.stringify(state);
  if (Buffer.byteLength(serialized) > MAX_STATE_BYTES) {
    /** @type {CheckoutState[]} */
    const fullHistoryEntries = [];
    for (const [recorded, git] of checkoutGit.entries()) {
      if (!recorded.refs || recorded.refs.length === 0) continue;
      if (!isFullHistoryCheckout(git)) continue;
      fullHistoryEntries.push(recorded);
      recorded.refs = selectPriorityRefs(git, recorded.refs);
    }
    serialized = JSON.stringify(state);
    if (Buffer.byteLength(serialized) > MAX_STATE_BYTES) {
      for (const recorded of fullHistoryEntries) recorded.refs = [];
      serialized = JSON.stringify(state);
    }
  }
  return validate(serialized);
}

module.exports = { capture, validate, restoreRefs: require("./checkout_state_restore.cjs").restoreRefs };
