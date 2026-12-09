// @ts-check
// Host preparation only. Capture immutable checkout identities before the agent
// starts; transport them as step/job outputs, never through agent-owned artifacts.
const fs = require("node:fs");
const path = require("node:path");
const { execGitFileSync } = require("./git_helpers.cjs");
const { workspacePath, validateSingleRepository } = require("./checkout_dynamic.cjs");

/** @typedef {{name: string, sha: string}} CheckoutRef */
/** @typedef {{repository: string, path: string, sha: string, refs?: CheckoutRef[]}} CheckoutState */

/** @param {string | undefined} input
 * @returns {Record<string, CheckoutState[]>}
 */
function validate(input) {
  if (!input) throw new Error("Missing pre-agent checkout state");
  if (Buffer.byteLength(input) > 128 * 1024) throw new Error("Pre-agent checkout state exceeds 128 KiB; reduce checkout.fetch or split the repository selection across workflows");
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
      if (
        entry.refs !== undefined &&
        (!Array.isArray(entry.refs) || entry.refs.some(ref => !ref || typeof ref.name !== "string" || !/^refs\/(remotes|tags)\//.test(ref.name) || /[\s\x00-\x1f\x7f:]/.test(ref.name) || !/^[a-f0-9]{40}$/.test(ref.sha)))
      ) {
        throw new Error("Invalid recorded checkout refs");
      }
      if (typeof entry.sha !== "string" || !/^[a-f0-9]{40}$/.test(entry.sha)) throw new Error("Checkout state requires an immutable commit SHA");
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

function capture() {
  const workspace = process.env.GITHUB_WORKSPACE;
  const runnerTemp = process.env.RUNNER_TEMP;
  if (!workspace || !runnerTemp) throw new Error("Checkout capture requires GITHUB_WORKSPACE and RUNNER_TEMP");
  const count = Number(process.env.GH_AW_CHECKOUT_STATE_COUNT);
  if (!Number.isSafeInteger(count) || count < 0) throw new Error("Invalid checkout capture count");
  /** @type {Record<string, CheckoutState[]>} */
  const state = {};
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
            maxBuffer: 128 * 1024,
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
          if (originRepo && originRepo.toLowerCase() !== entry.repository.toLowerCase()) return null;
          const sha = git(["rev-parse", "--verify", "HEAD^{commit}"]);
          const refs = git(["for-each-ref", "--format=%(refname) %(objectname)", "refs/remotes/", "refs/tags/"])
            .split("\n")
            .filter(Boolean)
            .map(line => {
              const [name, sha] = line.split(" ");
              return { name, sha };
            });
          const checkoutPath = relative === "./" ? "." : relative;
          // Keep only the final occupant of each destination, including root aliases.
          for (const entries of Object.values(state)) {
            for (let n = entries.length - 1; n >= 0; n--) if (entries[n].path === checkoutPath) entries.splice(n, 1);
          }
          return { repository: entry.repository, path: checkoutPath, sha, refs };
        })
        .filter(Boolean);
    } catch (cause) {
      throw new Error(`Unable to record prepared checkout ${key} for detection`, { cause });
    }
  }
  return validate(JSON.stringify(state));
}

module.exports = { capture, validate, restoreRefs: require("./checkout_state_restore.cjs").restoreRefs };
