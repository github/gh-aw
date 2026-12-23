// @ts-check
const fs = require("node:fs");
const { execGitFileSync } = require("./git_helpers.cjs");

/** Restore the exact refs whose objects were available before agent execution.
 * Authentication is scoped to these host preparation commands and is never persisted.
 * @param {import('./checkout_state.cjs').CheckoutState} entry
 * @param {string | undefined} token
 * @param {number} depth
 * @param {string} [eventRepository] when set, bind replay to the event checkout
 */
function restoreRefs(entry, token, depth, eventRepository) {
  if (eventRepository !== undefined && (entry.path !== "." || !eventRepository || entry.repository.toLowerCase() !== eventRepository.toLowerCase())) {
    throw new Error("Recorded default checkout does not match the workflow repository and workspace root");
  }
  const { workspacePath } = require("./checkout_dynamic.cjs");
  const workspace = process.env.GITHUB_WORKSPACE;
  const runnerTemp = process.env.RUNNER_TEMP;
  if (!workspace || !runnerTemp) throw new Error("Checkout replay requires workspace and runner temp");
  if (!Number.isSafeInteger(depth) || depth < 0) throw new Error("Invalid recorded checkout fetch depth");
  let dir, server;
  try {
    dir = entry.path === "." ? fs.realpathSync(workspace) : workspacePath(workspace, entry.path);
    server = new URL(process.env.GITHUB_SERVER_URL || "https://github.com");
  } catch {
    throw new Error("Unable to resolve checkout replay directory or GitHub server URL");
  }
  if (server.protocol !== "https:" || server.username || server.password) throw new Error("Checkout replay requires an HTTPS GitHub server");
  /** @type {NodeJS.ProcessEnv} */
  const env = {
    PATH: process.env.PATH,
    HOME: runnerTemp,
    GIT_CONFIG_NOSYSTEM: "1",
    GIT_CONFIG_GLOBAL: "/dev/null",
    GIT_NO_LAZY_FETCH: "1",
    GIT_TERMINAL_PROMPT: "0",
    GIT_NO_REPLACE_OBJECTS: "1",
    GIT_CONFIG_COUNT: "2",
    GIT_CONFIG_KEY_0: `http.${server.origin}/.extraheader`,
    GIT_CONFIG_VALUE_0: "",
    GIT_CONFIG_KEY_1: `http.${server.origin}/.extraheader`,
    GIT_CONFIG_VALUE_1: token ? `AUTHORIZATION: basic ${Buffer.from(`x-access-token:${token}`).toString("base64")}` : "",
  };
  const git = (/** @type {string[]} */ args) =>
    execGitFileSync(["-C", dir, "-c", "core.hooksPath=/dev/null", ...args], {
      encoding: "utf8",
      env,
      timeout: 120000,
      maxBuffer: 128 * 1024,
      stdio: ["ignore", "pipe", "pipe"],
    });
  const remote = `${server.origin}/${eventRepository ?? entry.repository}.git`;
  /** @param {string} sha @param {"commit" | "object"} type */
  function ensureObject(sha, type) {
    try {
      git(["cat-file", "-e", `${sha}^{${type}}`]);
    } catch {
      git(["fetch", "--no-tags", "--no-recurse-submodules", ...(depth ? [`--depth=${depth}`] : []), remote, sha]);
      git(["cat-file", "-e", `${sha}^{${type}}`]);
    }
  }
  try {
    // Sparse checkout must stay usable offline; do not allow later lazy fetches.
    for (const key of ["remote.origin.promisor", "remote.origin.partialclonefilter"]) {
      try {
        git(["config", "--local", "--unset-all", key]);
      } catch (error) {
        if (!(error instanceof Error && "status" in error && error.status === 5)) throw error;
      }
    }
    // The detector only needs objects for offline bundle inspection. Preserve
    // the event worktree even if trusted agent preparation switched its HEAD.
    if (eventRepository !== undefined) ensureObject(entry.sha, "commit");
    for (const ref of entry.refs || []) {
      git(["check-ref-format", ref.name]);
      // A detached checkout may already contain the object. Update locally when
      // possible, and fetch only immutable missing objects at the configured depth.
      ensureObject(ref.sha, "object");
      if (eventRepository === undefined) git(["update-ref", "--no-deref", ref.name, ref.sha]);
    }
  } catch {
    // Git failures can contain headers; leave details to missing-input diagnostics.
    throw new Error(`Unable to restore recorded refs for ${entry.repository}; detection will report unavailable bundle prerequisites`);
  }
}

module.exports = { restoreRefs };
