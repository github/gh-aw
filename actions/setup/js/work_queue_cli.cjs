// @ts-check
"use strict";

// JSON command line of the work queue: `node work_queue_cli.cjs <command>`
// reads one JSON request object from stdin and prints one line,
// {"ok":true,"result":…} (exit 0), {"ok":false,"error":{"code","message"}}
// (exit 1), or a usage error (exit 2). The queue is the work-queue branch of
// the repository, reached through the GitHub Git Data REST API.

const path = require("node:path");
const { VERSION, DEFAULT_BRANCH, LIMITS } = require("./work_queue_schema.cjs");
const { queueError, plainError, errorCode, decodeStrict } = require("./work_queue_codec.cjs");
const { DECIMAL_PATTERN, plainObject, scalarText, parseSafeInteger } = require("./work_queue_validate.cjs");
const { trustedGitHubAPIURL } = require("./work_queue_host.cjs");
const { openClaim } = require("./work_queue_projection.cjs");
const { projectionRecord } = require("./work_queue_checkpoint.cjs");
const { createGitHubStore, fetchRequest } = require("./work_queue_github_store.cjs");
const { LAUNCH_UNVERIFIED, MAX_INPUT_JSON_BYTES, openQueue } = require("./work_queue.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 * @typedef {import("./work_queue_store.cjs").Publication} Publication
 * @typedef {import("./work_queue_github_store.cjs").GitHubRequest} GitHubRequest
 * @typedef {Record<string, string | undefined>} Env
 * @typedef {{write(text: string): unknown}} Output
 * @typedef {{
 *   env?: Env,
 *   stdin?: string | Buffer | AsyncIterable<string | Buffer> | Iterable<string | Buffer> | null,
 *   stdout?: Output,
 *   request?: GitHubRequest,
 *   sleep?: (ms: number) => Promise<void>,
 * }} MainOptions
 * @typedef {{
 *   env: Env,
 *   input: Record<string, any>,
 *   owner: string,
 *   repo: string,
 *   request: GitHubRequest,
 *   queue: ReturnType<typeof openQueue>,
 *   sleep: (ms: number) => Promise<void>,
 * }} CommandContext
 */

/** Default role of each command's actor. */
const COMMAND_ROLES = Object.freeze({
  read: "observer",
  submit: "producer",
  "dispatch-next": "dispatcher",
  launch: "dispatcher",
  bind: "worker",
  finish: "worker",
  release: "reconciler",
  "cancel-work": "producer",
  maintain: "reconciler",
});

const USAGE = `usage: node work_queue_cli.cjs <${Object.keys(COMMAND_ROLES).join("|")}> < request.json`;
/** Bounds one stdin request: the largest payload or graph plus its envelope. */
const MAX_REQUEST_BYTES = 2 * MAX_INPUT_JSON_BYTES;
/** Waits before re-reading a just-created run the Actions API does not show yet. */
const LAUNCH_READ_RETRY_DELAYS = Object.freeze([1000, 2000, 4000]);
// A full Git commit revision (SHA-1 or SHA-256).
const GIT_REVISION_PATTERN = /^(?:[a-f0-9]{40}|[a-f0-9]{64})$/;
// The workflow_dispatch input carrying the assignment, unless launch names another.
const ASSIGNMENT_INPUT = "work_queue_assignment";
const INPUT_NAME = /^[A-Za-z_][A-Za-z0-9_-]*$/;

/** An invalid command line or request shape (exit 2). */
class UsageError extends Error {
  /** @param {string} message */
  constructor(message) {
    super(message);
    this.name = "UsageError";
  }
}

/**
 * @param {Record<string, any>} input
 * @param {string} name
 * @returns {string}
 */
function requiredString(input, name) {
  const value = input[name];
  if (typeof value !== "string" || value === "") {
    throw new UsageError(`request requires the string field ${name}`);
  }
  return value;
}

/**
 * Reads all of stdin.
 * @param {MainOptions["stdin"]} stdin
 * @returns {Promise<Buffer>}
 */
async function readInput(stdin) {
  if (stdin === undefined || stdin === null) {
    return Buffer.alloc(0);
  }
  if (typeof stdin === "string" || Buffer.isBuffer(stdin)) {
    return readInput([stdin]);
  }
  const chunks = [];
  let length = 0;
  for await (const chunk of stdin) {
    const bytes = typeof chunk === "string" ? Buffer.from(chunk, "utf8") : Buffer.from(chunk);
    length += bytes.length;
    if (length > MAX_REQUEST_BYTES) {
      throw queueError("resource_limit", `request exceeds ${MAX_REQUEST_BYTES} bytes`);
    }
    chunks.push(bytes);
  }
  return Buffer.concat(chunks);
}

/**
 * GITHUB_RUN_ID, a positive canonical decimal.
 * @param {string} text
 * @returns {string}
 */
function runIdOf(text) {
  if (parseSafeInteger(text) === null || !DECIMAL_PATTERN.test(text)) {
    throw queueError("request_invalid", "GITHUB_RUN_ID must be a positive decimal integer");
  }
  return text;
}

/**
 * GITHUB_RUN_ATTEMPT, a positive decimal.
 * @param {string} text
 * @returns {number}
 */
function runAttemptOf(text) {
  const attempt = parseSafeInteger(text);
  if (attempt === null || !DECIMAL_PATTERN.test(text)) {
    throw queueError("request_invalid", "GITHUB_RUN_ATTEMPT must be a positive decimal integer");
  }
  return attempt;
}

/**
 * The actor of this job: role, repository, the workflow path of
 * GITHUB_WORKFLOW_REF and the run when its variables are set.
 * @param {string} role
 * @param {string} repository
 * @param {Env} env
 * @returns {WireRecord}
 */
function defaultActor(role, repository, env) {
  /** @type {WireRecord} */
  const actor = { role, repository };
  const prefix = `${repository}/`;
  const ref = env.GITHUB_WORKFLOW_REF;
  if (typeof ref === "string" && ref.length >= prefix.length && ref.slice(0, prefix.length).toLowerCase() === prefix.toLowerCase()) {
    actor.workflow = ref.slice(prefix.length).split("@")[0];
  }
  if (env.GITHUB_RUN_ID && env.GITHUB_RUN_ATTEMPT) {
    actor.run_id = runIdOf(env.GITHUB_RUN_ID);
    actor.run_attempt = runAttemptOf(env.GITHUB_RUN_ATTEMPT);
  }
  return actor;
}

/**
 * The JSON form of a publication plus command-specific members.
 * @param {Publication} publication
 * @param {Record<string, unknown>} [extra]
 * @returns {Record<string, unknown>}
 */
function publicationResult(publication, extra = {}) {
  const { committed, recovered, head, request_id, commit_id, operations, work_ids } = publication;
  return { committed, recovered, head, request_id, commit_id, operations, work_ids, ...extra };
}

/**
 * @param {number} status
 * @returns {boolean}
 */
function success(status) {
  return status >= 200 && status < 300;
}

/**
 * An error for an unexpected GitHub response, carrying its status.
 * @param {string} action
 * @param {{status: number}} response
 * @returns {Error}
 */
function httpError(action, response) {
  return Object.assign(plainError(`${action} failed with HTTP ${response.status}`), { status: response.status });
}

/**
 * A lossless positive canonical integer identity as a string.
 * @param {unknown} value
 * @param {string} name
 * @returns {string}
 */
function nativeId(value, name) {
  if (typeof value === "number" && Number.isSafeInteger(value) && value > 0) {
    return String(value);
  }
  if (typeof value === "string" && value.length <= 256 && DECIMAL_PATTERN.test(value)) {
    return value;
  }
  throw plainError(`${name} must be a lossless positive canonical integer`);
}

/**
 * The provenance mismatch of a launched run.
 * @param {string} field
 * @returns {Error}
 */
function launchMismatch(field) {
  return queueError(LAUNCH_UNVERIFIED, `the workflow run's ${field} does not match the dispatcher's launch`);
}

/**
 * Checks a run against launch provenance and returns its head revision: the
 * exact run, in this repository, of the workflow, started by
 * workflow_dispatch at a full commit revision ("" revision accepts any).
 * @param {any} run
 * @param {{owner: string, repo: string, runId: string, workflow: string, revision: string}} expected
 * @returns {string}
 */
function verifyLaunchedRun(run, expected) {
  if (!plainObject(run) || scalarText(run.id) !== expected.runId) {
    throw launchMismatch("identity");
  }
  const fullName = plainObject(run.repository) ? run.repository.full_name : undefined;
  if (typeof fullName !== "string" || fullName.toLowerCase() !== `${expected.owner}/${expected.repo}`.toLowerCase()) {
    throw launchMismatch("repository");
  }
  if (typeof run.path !== "string" || run.path.split("@")[0] !== expected.workflow) {
    throw launchMismatch("workflow");
  }
  if (run.event !== "workflow_dispatch") {
    throw launchMismatch("event");
  }
  const head = run.head_sha;
  if (typeof head !== "string" || !GIT_REVISION_PATTERN.test(head) || (expected.revision !== "" && head !== expected.revision)) {
    throw launchMismatch("revision");
  }
  return head;
}

/**
 * The receipt reason of a failed launch.
 * @param {unknown} error
 * @returns {string}
 */
function launchFailureReason(error) {
  if (errorCode(error) === LAUNCH_UNVERIFIED) {
    return "unverified";
  }
  const status = error && typeof error === "object" && "status" in error ? Number(error.status) : 0;
  if (status >= 400 && status < 500) {
    return "http_4xx";
  }
  if (status >= 500 && status < 600) {
    return "http_5xx";
  }
  return "transport";
}

/**
 * The runs route of the repository.
 * @param {CommandContext} context
 * @returns {string}
 */
function runsRoute(context) {
  return `/repos/${encodeURIComponent(context.owner)}/${encodeURIComponent(context.repo)}/actions/runs/`;
}

/**
 * Reads one workflow run of the repository.
 * @param {CommandContext} context
 * @param {string} runId
 * @returns {Promise<{status: number, data: any}>}
 */
async function getWorkflowRun(context, runId) {
  return context.request("GET", `${runsRoute(context)}${nativeId(runId, "workflow run ID")}`);
}

/**
 * Posts the worker launch of a reserved Dispatch as workflow_dispatch and reads
 * back the created run; only a 404 on that read is retried.
 * @param {CommandContext} context
 * @param {WireRecord} dispatch
 * @returns {Promise<{run_id: string, revision: string}>}
 */
async function postLaunch(context, dispatch) {
  const { input, env } = context;
  const ref = input.ref ?? env.GITHUB_REF ?? "";
  if (typeof ref !== "string" || ref === "") {
    throw plainError("work_queue_dispatch_ref_missing");
  }
  const workflow = encodeURIComponent(path.posix.basename(dispatch.workflow));
  const inputs = { ...(input.inputs ?? {}), [input.assignment_input ?? ASSIGNMENT_INPUT]: JSON.stringify({ version: VERSION, dispatch_id: dispatch.dispatch_id }) };
  const route = `/repos/${encodeURIComponent(context.owner)}/${encodeURIComponent(context.repo)}/actions/workflows/${workflow}/dispatches`;
  const posted = await context.request("POST", route, { ref, inputs, return_run_details: true });
  if (!success(posted.status)) {
    throw httpError("work queue: dispatching the worker", posted);
  }
  let runId;
  try {
    runId = nativeId(posted.data && posted.data.workflow_run_id, "workflow_run_id");
  } catch {
    throw queueError(LAUNCH_UNVERIFIED, "the launch response did not identify the created run");
  }
  let run;
  for (let retry = 0; ; retry++) {
    let response;
    try {
      response = await getWorkflowRun(context, runId);
    } catch {
      throw queueError(LAUNCH_UNVERIFIED, "the launched run could not be read back");
    }
    if (success(response.status)) {
      run = response.data;
      break;
    }
    if (response.status !== 404 || retry >= LAUNCH_READ_RETRY_DELAYS.length) {
      throw queueError(LAUNCH_UNVERIFIED, "the launched run could not be read back");
    }
    await context.sleep(LAUNCH_READ_RETRY_DELAYS[retry]);
  }
  const revision = verifyLaunchedRun(run, { owner: context.owner, repo: context.repo, runId, workflow: dispatch.workflow, revision: "" });
  return { run_id: runId, revision };
}

/**
 * `launch`: records a given launch, or launches the reserved Dispatch's worker
 * itself and records its verified run (a failure records a failed launch).
 * @param {CommandContext} context
 */
async function launchCommand(context) {
  const { input, queue } = context;
  const dispatchId = requiredString(input, "dispatch_id");
  if (input.run_id !== undefined || input.revision !== undefined) {
    const launch = { run_id: requiredString(input, "run_id"), revision: requiredString(input, "revision") };
    return publicationResult(await queue.launch(dispatchId, launch));
  }
  if (input.failed === true) {
    return publicationResult(await queue.launch(dispatchId, null));
  }
  if (input.inputs !== undefined && (!plainObject(input.inputs) || !Object.values(input.inputs).every(value => typeof value === "string"))) {
    throw new UsageError("launch inputs must be an object of strings");
  }
  if (input.assignment_input !== undefined && (typeof input.assignment_input !== "string" || !INPUT_NAME.test(input.assignment_input))) {
    throw new UsageError("launch assignment_input must be a workflow_dispatch input name");
  }
  const { state } = await queue.read();
  const dispatch = state.dispatches[dispatchId];
  if (!dispatch) {
    throw queueError("dispatch_missing", `unknown dispatch ${JSON.stringify(dispatchId)}`);
  }
  if (dispatch.state !== "reserved") {
    return publicationResult(await queue.launch(dispatchId, null), { launched: false, reason: "not_reserved" });
  }
  /** @type {{run_id: string, revision: string} | null} */
  let launch = null;
  let reason = "";
  try {
    launch = await postLaunch(context, dispatch);
  } catch (error) {
    reason = launchFailureReason(error);
  }
  const publication = await queue.launch(dispatchId, launch);
  return launch ? publicationResult(publication, { launched: true, ...launch }) : publicationResult(publication, { launched: false, reason });
}

/**
 * `bind`: proves this run is the run the dispatcher launched for the Dispatch
 * at the recorded revision, binds the Dispatch to it and returns the assignment.
 * @param {CommandContext} context
 */
async function bindCommand(context) {
  const { input, env, queue } = context;
  const dispatchId = requiredString(input, "dispatch_id");
  if (!env.GITHUB_RUN_ID || !env.GITHUB_RUN_ATTEMPT) {
    throw new UsageError("bind requires GITHUB_RUN_ID and GITHUB_RUN_ATTEMPT");
  }
  const run = { run_id: runIdOf(env.GITHUB_RUN_ID), run_attempt: runAttemptOf(env.GITHUB_RUN_ATTEMPT) };
  const { state } = await queue.read();
  const dispatch = state.dispatches[dispatchId];
  if (dispatch && dispatch.state !== "reserved" && openClaim(state, dispatch)) {
    if (!dispatch.launch || dispatch.launch.run_id !== run.run_id) {
      throw queueError(LAUNCH_UNVERIFIED, "this run is not the run the dispatcher recorded launching");
    }
    const response = await getWorkflowRun(context, run.run_id);
    if (!success(response.status)) {
      throw httpError("work queue: reading the workflow run", response);
    }
    verifyLaunchedRun(response.data, { owner: context.owner, repo: context.repo, runId: run.run_id, workflow: dispatch.workflow, revision: dispatch.launch.revision });
    if (env.GITHUB_SHA !== dispatch.launch.revision) {
      throw queueError(LAUNCH_UNVERIFIED, "this job is not running the revision the dispatcher launched");
    }
  }
  const publication = await queue.bind(dispatchId, run);
  return publicationResult(publication, { assignment: publication.assignment });
}

/**
 * The release reason of a Dispatch whose worker is gone, or "" to leave it
 * open: a bound or launched Dispatch is judged by its run, a reserved one by
 * the dispatcher attempt that reserved it.
 * @param {CommandContext} context
 * @param {WireRecord} dispatch
 * @returns {Promise<string>}
 */
async function abandonedReason(context, dispatch) {
  let route;
  if (dispatch.state === "bound" && dispatch.run) {
    route = `${runsRoute(context)}${encodeURIComponent(dispatch.run.run_id)}`;
  } else if (dispatch.state !== "bound" && dispatch.launch) {
    route = `${runsRoute(context)}${encodeURIComponent(dispatch.launch.run_id)}`;
  } else {
    route = `${runsRoute(context)}${encodeURIComponent(dispatch.reserved_by.run_id)}/attempts/${dispatch.reserved_by.run_attempt}`;
  }
  const response = await context.request("GET", route);
  if (response.status === 404) {
    return "run_missing";
  }
  if (!success(response.status)) {
    throw httpError("work queue: reading the judged run", response);
  }
  return response.data && response.data.status === "completed" ? "run_terminal" : "";
}

/** @type {Readonly<Record<string, (context: CommandContext) => Promise<unknown>>>} */
const COMMANDS = Object.freeze({
  read: async ({ queue }) => {
    const { head, state } = await queue.read();
    return { head, state: projectionRecord(state) };
  },
  submit: async ({ input, queue }) => {
    if (input.work !== undefined) {
      if (!plainObject(input.work)) {
        throw new UsageError("submit work must be an object");
      }
      return publicationResult(await queue.submitWork({ ...input.work, payload: input.work.payload }));
    }
    if (input.works !== undefined) {
      return publicationResult(await queue.submit(input.works));
    }
    throw new UsageError("submit requires work or works");
  },
  "dispatch-next": async ({ input, queue }) => {
    if (!plainObject(input.parameters)) {
      throw new UsageError("dispatch-next requires parameters");
    }
    const observations = input.observations ?? [];
    if (!Array.isArray(observations)) {
      throw new UsageError("dispatch-next observations must be an array");
    }
    const publication = await queue.dispatchNext(input.parameters, observations);
    return publicationResult(publication, { dispatches: publication.dispatches });
  },
  launch: launchCommand,
  bind: bindCommand,
  finish: async ({ input, queue }) => {
    const dispatchId = requiredString(input, "dispatch_id");
    const outcome = requiredString(input, "outcome");
    return publicationResult(await queue.finish(dispatchId, { outcome, effects: input.effects, note: input.note, continuation: input.continuation }));
  },
  release: async ({ input, queue }) => publicationResult(await queue.release(requiredString(input, "dispatch_id"), requiredString(input, "reason"))),
  "cancel-work": async ({ input, queue }) => {
    if (!Array.isArray(input.work_ids)) {
      throw new UsageError("cancel-work requires work_ids");
    }
    return publicationResult(await queue.cancelWork(input.work_ids, requiredString(input, "reason"), { availableOnly: input.available_only === true }));
  },
  maintain: async context => {
    const pools = context.input.pools ?? [];
    if (!Array.isArray(pools) || !pools.every(pool => typeof pool === "string")) {
      throw new UsageError("maintain pools must be an array of strings");
    }
    return context.queue.maintain({ runStatus: dispatch => abandonedReason(context, dispatch), pools });
  },
});

/**
 * Runs one command and returns its result.
 * @param {string} command
 * @param {Record<string, any>} input
 * @param {Required<Pick<MainOptions, "env" | "sleep">> & Pick<MainOptions, "request">} options
 * @returns {Promise<unknown>}
 */
async function run(command, input, { env, request, sleep }) {
  const repository = input.repository ?? env.GITHUB_REPOSITORY ?? "";
  const slash = typeof repository === "string" ? repository.indexOf("/") : -1;
  const owner = slash < 0 ? "" : repository.slice(0, slash);
  const repo = slash < 0 ? "" : repository.slice(slash + 1);
  if (owner === "" || repo === "" || repo.includes("/")) {
    throw queueError("request_invalid", "actor requires the repository context");
  }
  const token = env.GH_AW_WORK_QUEUE_TOKEN || env.GITHUB_TOKEN || "";
  if (token === "") {
    throw queueError("repository_unavailable", "queue Git transport requires a repository token");
  }
  const apiUrl = env.GITHUB_API_URL || "https://api.github.com";
  if (!trustedGitHubAPIURL(env.GITHUB_SERVER_URL || "", apiUrl)) {
    throw plainError("Work queue requires GITHUB_API_URL on the GitHub host");
  }
  const send = request ?? fetchRequest({ token, apiUrl });
  const branch = input.branch ?? undefined;
  if (branch !== undefined && typeof branch !== "string") {
    throw new UsageError("branch must be a string");
  }
  const attemptsInput = input.attempts ?? {};
  if (!plainObject(attemptsInput)) {
    throw new UsageError("attempts must be an object");
  }
  const attempts = { default: attemptsInput.default ?? 3, pools: attemptsInput.pools ?? {} };
  const actor = input.actor ?? defaultActor(COMMAND_ROLES[command], repository, env);
  if (!plainObject(actor)) {
    throw new UsageError("actor must be an object");
  }
  const store = createGitHubStore({ request: send, owner, repo, branch: branch ?? DEFAULT_BRANCH });
  const queue = openQueue({ store, repository, branch, actor, attempts, pendingLimit: input.pending_limit ?? LIMITS.maxPendingWork });
  return COMMANDS[command]({ env, input, owner, repo, request: send, queue, sleep });
}

/**
 * Runs `work_queue_cli.cjs <command>` and returns its exit code.
 * @param {string[]} argv the arguments after the script
 * @param {MainOptions} [options]
 * @returns {Promise<number>}
 */
async function main(argv, { env = {}, stdin = null, stdout = process.stdout, request, sleep = ms => new Promise(resolve => setTimeout(resolve, ms)) } = {}) {
  /** @param {unknown} value */
  const print = value => {
    stdout.write(`${JSON.stringify(value)}\n`);
  };
  try {
    const command = argv[0];
    if (argv.length !== 1 || !Object.hasOwn(COMMANDS, command)) {
      throw new UsageError(USAGE);
    }
    const data = await readInput(stdin);
    let input = {};
    if (data.toString("utf8").trim() !== "") {
      try {
        input = decodeStrict(data);
      } catch (error) {
        throw new UsageError(`request must be one JSON object: ${error instanceof Error ? error.message : String(error)}`);
      }
    }
    if (!plainObject(input)) {
      throw new UsageError("request must be one JSON object");
    }
    print({ ok: true, result: await run(command, input, { env, request, sleep }) });
    return 0;
  } catch (error) {
    if (error instanceof UsageError) {
      print({ ok: false, error: { code: "usage", message: error.message } });
      return 2;
    }
    print({ ok: false, error: { code: errorCode(error), message: error instanceof Error ? error.message : String(error) } });
    return 1;
  }
}

if (require.main === module) {
  main(process.argv.slice(2), { env: process.env, stdin: process.stdin })
    .then(code => {
      process.exitCode = code;
    })
    .catch(error => {
      process.stderr.write(`work_queue_cli: ${error instanceof Error ? error.message : String(error)}\n`);
      process.exitCode = 1;
    });
}

module.exports = { COMMAND_ROLES, defaultActor, verifyLaunchedRun, launchFailureReason, main };
