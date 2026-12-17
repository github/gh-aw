// @ts-check
// Host preparation only. Capture immutable checkout identities before the agent
// starts; transport them as step/job outputs, never through agent-owned artifacts.
const fs = require("node:fs");
const path = require("node:path");
const { execGitFileSync } = require("./git_helpers.cjs");
const { workspacePath, validateSingleRepository } = require("./checkout_dynamic.cjs");
const { PR_HEAD_BASE_REF } = require("./constants.cjs");

/** @typedef {{name: string, sha: string}} CheckoutRef */
/** @typedef {{repository: string, path: string, sha: string, refs?: CheckoutRef[]}} CheckoutState */

const MAX_STATE_BYTES = 128 * 1024;
const MAX_STATE_ERROR = "Pre-agent checkout state exceeds 128 KiB; reduce checkout.fetch or split the repository selection across workflows";
const VALID_REF_NAME = /^refs\/(remotes|tags)\//;
const INVALID_REF_CHARS = /[\s\x00-\x1f\x7f:]/;
const COMMIT_SHA = /^[a-f0-9]{40}$/;
const PULL_REF_PREFIX = "refs/remotes/origin/pull/";

/** @param {string | undefined} input
 * @returns {Record<string, CheckoutState[]>}
 */
function validate(input) {
  if (!input) throw new Error("Missing pre-agent checkout state");
  if (Buffer.byteLength(input) > MAX_STATE_BYTES) throw new Error(MAX_STATE_ERROR);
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

/** @param {unknown} error
 * @returns {boolean}
 */
function isBufferOverflow(error) {
  return Boolean(error && typeof error === "object" && "code" in error && error.code === "ENOBUFS");
}

/** Trim refs only when detection is configured for full-history replay (fetch-depth: 0)
 * and the local checkout is non-shallow.
 * @param {(args: string[]) => string} git
 * @param {string} configuredDepth
 * @returns {boolean}
 */
function canTrimFullHistoryRefs(git, configuredDepth) {
  if (configuredDepth !== "0") return false;
  try {
    return git(["rev-parse", "--is-shallow-repository"]) === "false";
  } catch {
    return false;
  }
}

/** @param {CheckoutRef} ref */
function isRequiredPullRef(ref) {
  return ref.name === PR_HEAD_BASE_REF || ref.name.startsWith(PULL_REF_PREFIX);
}

/** Collect unrecoverable PR refs (e.g. from checkout.fetch: ["refs/pulls/open/*"]) plus
 * default/active workflow context refs when a full-history checkout exceeds 128 KiB.
 * Detection replays fetch-depth: 0 with full branch and tag history; PR head refs are
 * never dropped because full branch/tag fetch does not recover fork PR commits.
 * @param {(args: string[]) => string} git
 * @param {CheckoutRef[] | null} allRefs
 * @returns {CheckoutRef[]}
 */
function selectRetainedFullHistoryRefs(git, allRefs) {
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
    return allRefs.filter(ref => isRequiredPullRef(ref) || wanted.has(ref.name));
  }
  /** @type {CheckoutRef[]} */
  let pullRefs;
  try {
    pullRefs = parseRefLines(git(["for-each-ref", "--format=%(refname) %(objectname)", PULL_REF_PREFIX]));
    const prHead = parseRefLines(git(["for-each-ref", "--count=1", "--format=%(refname) %(objectname)", PR_HEAD_BASE_REF]))[0];
    if (prHead?.name === PR_HEAD_BASE_REF) pullRefs.push(prHead);
  } catch (error) {
    if (isBufferOverflow(error)) throw new Error(MAX_STATE_ERROR, { cause: error });
    throw error;
  }
  const seen = new Set(pullRefs.map(ref => ref.name));
  /** @type {CheckoutRef[]} */
  const resolved = [...pullRefs];
  for (const name of wanted) {
    if (seen.has(name) || !VALID_REF_NAME.test(name) || INVALID_REF_CHARS.test(name)) continue;
    try {
      const sha = git(["rev-parse", "--verify", "--quiet", `${name}^{object}`]);
      if (COMMIT_SHA.test(sha)) {
        seen.add(name);
        resolved.push({ name, sha });
      }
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
  /** @type {Map<string, { key: string, repository: string, git: (args: string[]) => string, configuredDepth: string }>} */
  const occupants = new Map();
  for (let i = 0; i < count; i++) {
    const prefix = `GH_AW_CHECKOUT_STATE_${i}_`;
    const key = process.env[`${prefix}KEY`] || "";
    state[key] = [];
    const outcome = process.env[`${prefix}OUTCOME`];
    if (outcome !== undefined && outcome !== "success") continue;
    const dynamic = process.env[`${prefix}DYNAMIC`] || "";
    if (dynamic && !/^\d+$/.test(dynamic)) throw new Error("Invalid dynamic checkout index");
    const configuredDepth = process.env[`${prefix}FETCH_DEPTH`] || "";
    try {
      const entries = dynamic ? JSON.parse(fs.readFileSync(path.join(runnerTemp, "gh-aw", "dynamic-checkouts", `${dynamic}.json`), "utf8")) : [{ repository: process.env[`${prefix}REPOSITORY`], path: process.env[`${prefix}PATH`] || "." }];
      if (!Array.isArray(entries)) throw new Error("Invalid dynamic checkout manifest");
      for (const entry of entries) {
        const relative = path.posix.normalize(entry.path || ".");
        const checkoutPath = relative === "./" ? "." : relative;
        const dir = checkoutPath === "." ? fs.realpathSync(workspace) : workspacePath(workspace, entry.path);
        // A workflow with no local repository may still produce non-patch outputs.
        if (!fs.existsSync(path.join(dir, ".git"))) continue;
        /** @type {import('child_process').ExecFileSyncOptionsWithStringEncoding} */
        const options = {
          encoding: "utf8",
          timeout: 10000,
          maxBuffer: MAX_STATE_BYTES,
          env: { PATH: process.env.PATH, HOME: runnerTemp, GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null", GIT_NO_LAZY_FETCH: "1", GIT_TERMINAL_PROMPT: "0", GIT_NO_REPLACE_OBJECTS: "1" },
        };
        const git = (/** @type {string[]} */ args) => execGitFileSync(["-C", dir, ...args], options).trim();
        // A later authored checkout may have replaced a configured repository at
        // the same path. Only its matching descriptor can supply replay credentials.
        let origin = "";
        try {
          origin = git(["config", "--get", "remote.origin.url"]);
        } catch {
          /* A local-only checkout may have no origin. */
        }
        const originRepo = origin.match(/[:/]([^/:]+\/[^/]+?)(?:\.git)?$/)?.[1];
        if (originRepo && originRepo.toLowerCase() !== entry.repository.toLowerCase()) continue;
        occupants.delete(checkoutPath);
        occupants.set(checkoutPath, { key, repository: entry.repository, git, configuredDepth });
      }
    } catch (cause) {
      throw new Error(`Unable to record prepared checkout ${key} for detection`, { cause });
    }
  }

  /** @type {{ recorded: CheckoutState, git: (args: string[]) => string, configuredDepth: string }[]} */
  const checkoutMeta = [];
  // Apply the depth guard only after identifying the final checkout at each destination.
  for (const [checkoutPath, { key, repository, git, configuredDepth }] of occupants) {
    try {
      const sha = git(["rev-parse", "--verify", "HEAD^{commit}"]);
      let refs;
      try {
        refs = parseRefLines(git(["for-each-ref", "--format=%(refname) %(objectname)", "refs/remotes/", "refs/tags/"]));
      } catch (error) {
        if (!isBufferOverflow(error)) throw error;
        if (!canTrimFullHistoryRefs(git, configuredDepth)) throw new Error(MAX_STATE_ERROR, { cause: error });
        refs = selectRetainedFullHistoryRefs(git, null);
      }
      const recorded = { repository, path: checkoutPath, sha, refs };
      state[key].push(recorded);
      checkoutMeta.push({ recorded, git, configuredDepth });
    } catch (cause) {
      if (cause instanceof Error && cause.message === MAX_STATE_ERROR) throw cause;
      throw new Error(`Unable to record prepared checkout ${key} for detection`, { cause });
    }
  }
  let serialized = JSON.stringify(state);
  if (Buffer.byteLength(serialized) > MAX_STATE_BYTES) {
    /** @type {CheckoutState[]} */
    const fullHistoryEntries = [];
    for (const { recorded, git, configuredDepth } of checkoutMeta) {
      if (!recorded.refs || recorded.refs.length === 0) continue;
      if (!canTrimFullHistoryRefs(git, configuredDepth)) continue;
      fullHistoryEntries.push(recorded);
      recorded.refs = selectRetainedFullHistoryRefs(git, recorded.refs);
    }
    serialized = JSON.stringify(state);
    if (Buffer.byteLength(serialized) > MAX_STATE_BYTES) {
      // Never drop PR head refs that full-history branch/tag replay cannot recover.
      for (const recorded of fullHistoryEntries) {
        recorded.refs = (recorded.refs || []).filter(isRequiredPullRef);
      }
      serialized = JSON.stringify(state);
    }
  }
  return validate(serialized);
}

module.exports = { capture, validate, restoreRefs: require("./checkout_state_restore.cjs").restoreRefs };
