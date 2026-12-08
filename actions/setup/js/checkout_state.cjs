// @ts-check
// Host preparation only. Capture immutable checkout identities before the agent
// starts; transport them as step/job outputs, never through agent-owned artifacts.
const fs = require("node:fs");
const path = require("node:path");
const { execGitFileSync } = require("./git_helpers.cjs");
const { workspacePath, validateSingleRepository } = require("./checkout_dynamic.cjs");

/** @typedef {{repository: string, path: string, sha: string}} CheckoutState */

/** @param {string | undefined} input
 * @returns {Record<string, CheckoutState[]>}
 */
function validate(input) {
  if (!input || Buffer.byteLength(input) > 128 * 1024) throw new Error("Missing or oversized pre-agent checkout state");
  let state;
  try {
    state = JSON.parse(input);
  } catch (cause) {
    throw new Error("Invalid pre-agent checkout JSON", { cause });
  }
  if (!state || typeof state !== "object" || Array.isArray(state)) throw new Error("Invalid pre-agent checkout state");
  let count = 0;
  for (const [key, entries] of Object.entries(state)) {
    if (!/^(root|checkout_\d+)$/.test(key) || !Array.isArray(entries)) throw new Error("Invalid checkout state entry");
    for (const entry of entries) {
      if (++count > 100 || !entry || typeof entry !== "object") throw new Error("Invalid checkout state entry");
      validateSingleRepository(entry.repository);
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
  if (!Number.isSafeInteger(count) || count < 0 || count > 100) throw new Error("Invalid checkout capture count");
  /** @type {Record<string, CheckoutState[]>} */
  const state = {};
  for (let i = 0; i < count; i++) {
    const prefix = `GH_AW_CHECKOUT_STATE_${i}_`;
    const key = process.env[`${prefix}KEY`] || "";
    const dynamic = process.env[`${prefix}DYNAMIC`] || "";
    if (dynamic && !/^\d+$/.test(dynamic)) throw new Error("Invalid dynamic checkout index");
    try {
      const entries = dynamic ? JSON.parse(fs.readFileSync(path.join(runnerTemp, "gh-aw", "dynamic-checkouts", `${dynamic}.json`), "utf8")) : [{ repository: process.env[`${prefix}REPOSITORY`], path: process.env[`${prefix}PATH`] || "." }];
      state[key] = entries
        .map(entry => {
          const dir = entry.path === "." || !entry.path ? fs.realpathSync(workspace) : workspacePath(workspace, entry.path);
          // A workflow with no local repository may still produce non-patch outputs.
          // Record no checkout instead of manufacturing an unrelated default checkout.
          if (!fs.existsSync(path.join(dir, ".git"))) return null;
          const sha = execGitFileSync(["-C", dir, "rev-parse", "--verify", "HEAD^{commit}"], {
            encoding: "utf8",
            timeout: 10000,
            maxBuffer: 1024,
            env: { PATH: process.env.PATH, HOME: runnerTemp, GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null", GIT_NO_LAZY_FETCH: "1", GIT_TERMINAL_PROMPT: "0", GIT_NO_REPLACE_OBJECTS: "1" },
          }).trim();
          return { repository: entry.repository, path: entry.path || ".", sha };
        })
        .filter(Boolean);
    } catch (cause) {
      throw new Error(`Unable to record prepared checkout ${key} for detection`, { cause });
    }
  }
  return validate(JSON.stringify(state));
}

module.exports = { capture, validate };
