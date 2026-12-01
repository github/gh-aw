// @ts-check
"use strict";

/**
 * Runner of the experimental `program` engine (.github/workflows/shared/program.md),
 * required by the engine's inline harness (written as program_harness.cjs, hence the
 * different name here).
 *
 * Runs the workflow's `program:` file (GH_AW_PROGRAM, repository-relative) inside the
 * agent sandbox instead of prompting a model. The program inherits the agent
 * environment unchanged and reaches gh-aw only through the `safeoutputs`,
 * `work-queue` and `gh` CLIs on PATH, directly or through the `gh-aw/workqueue` SDK
 * preloaded here. The runner reads no prompt, opens no network connection and
 * preserves the program's exit code.
 */

const fs = require("fs");
const path = require("path");
const { runProcess } = require("./process_runner.cjs");

const PROGRAM_EXTENSIONS = new Set([".ts", ".mts", ".cts", ".js", ".mjs", ".cjs"]);
const TYPESCRIPT_EXTENSIONS = new Set([".ts", ".mts", ".cts"]);
const MODULE_RESOLUTION = path.join(__dirname, "program_module_resolution.cjs");

/**
 * @param {string} code
 * @param {string} message
 * @param {unknown} [cause]
 */
function programError(code, message, cause) {
  return Object.assign(new Error(`${code}: ${message}`, cause === undefined ? undefined : { cause }), { code });
}

/**
 * Resolve GH_AW_PROGRAM to a regular file inside GITHUB_WORKSPACE, following symlinks
 * before the containment check so a link cannot escape the checkout.
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {string}
 */
function resolveProgramPath(env = process.env) {
  const relative = env.GH_AW_PROGRAM;
  if (!env.GITHUB_WORKSPACE || !relative) throw programError("program_unconfigured", "GH_AW_PROGRAM and GITHUB_WORKSPACE are required");
  if (path.isAbsolute(relative)) throw programError("program_path_invalid", "GH_AW_PROGRAM must be relative to the workspace");
  if (!PROGRAM_EXTENSIONS.has(path.extname(relative))) throw programError("program_path_invalid", `${relative} must end in ${[...PROGRAM_EXTENSIONS].join(", ")}`);
  /** @type {string} */
  let root;
  try {
    root = fs.realpathSync(env.GITHUB_WORKSPACE);
  } catch (error) {
    throw programError("program_unconfigured", "GITHUB_WORKSPACE cannot be resolved", error);
  }
  /** @type {string} */
  let resolved;
  try {
    resolved = fs.realpathSync(path.resolve(root, relative));
  } catch (error) {
    throw programError("program_missing", `${relative} was not found in the checked-out repository`, error);
  }
  if (!resolved.startsWith(root + path.sep)) throw programError("program_path_invalid", `${relative} resolves outside the workspace`);
  /** @type {boolean} */
  let isFile;
  try {
    isFile = fs.statSync(resolved).isFile();
  } catch (error) {
    throw programError("program_missing", `${relative} cannot be read`, error);
  }
  if (!isFile) throw programError("program_missing", `${relative} is not a regular file`);
  return resolved;
}

/**
 * @param {string[]} [argv] - [command, ...commandArgs] from the engine definition's command-name and args
 * @param {NodeJS.ProcessEnv} [env]
 */
async function main(argv = process.argv.slice(2), env = process.env) {
  const [command = "node", ...commandArgs] = argv;
  const programPath = resolveProgramPath(env);
  if (TYPESCRIPT_EXTENSIONS.has(path.extname(programPath)) && command === "node" && !process.features?.typescript) {
    throw programError("program_typescript_unsupported", `Node ${process.versions.node} cannot strip TypeScript types; use Node 22.18+ or 24, or a .js program`);
  }
  const log = (/** @type {string} */ message) => process.stderr.write(`[program-harness] ${message}\n`);
  const result = await runProcess({
    command: command === "node" ? process.execPath : command,
    args: [...(command === "node" ? ["--require", MODULE_RESOLUTION] : []), ...commandArgs, programPath],
    attempt: 0,
    log,
    env,
    maxCollectedOutputBytes: 1024 * 1024,
  });
  if (result.exitCode !== 0) {
    process.exitCode = result.exitCode;
    throw new Error(`Program exited with code ${result.exitCode}`);
  }
}

function run() {
  return main().catch(error => {
    process.stderr.write(`[program-harness] ${error instanceof Error ? error.message : String(error)}\n`);
    if (!process.exitCode) process.exitCode = 1;
  });
}

module.exports = { PROGRAM_EXTENSIONS, resolveProgramPath, main, run };
