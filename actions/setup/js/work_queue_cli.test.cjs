// @ts-check
import { describe, it, expect } from "vitest";
import { createRequire } from "module";

const req = createRequire(import.meta.url);
const { main } = req("./work_queue_cli.cjs");
const { createGitHubFake } = req("./work_queue_github_store.test_helpers.cjs");
const { hashBytes } = req("./work_queue_codec.cjs");

const REVISION = "c".repeat(40);
const BASE_ENV = { GITHUB_REPOSITORY: "octo/queue", GITHUB_TOKEN: "token", GITHUB_SERVER_URL: "https://github.com", GITHUB_API_URL: "https://api.github.com" };
const PROFILES = { w: { workflow: ".github/workflows/worker.lock.yml" } };
const DISPATCHER_ENV = { ...BASE_ENV, GITHUB_WORKFLOW_REF: "octo/queue/.github/workflows/dispatcher.yml@refs/heads/main", GITHUB_RUN_ID: "100", GITHUB_RUN_ATTEMPT: "1", GITHUB_REF: "refs/heads/main" };

/**
 * Runs the CLI once against the fake and returns its exit code and printed line.
 * @param {ReturnType<typeof createGitHubFake>} fake
 * @param {string[]} argv
 * @param {unknown} request
 * @param {Record<string, string>} [env]
 */
async function cli(fake, argv, request, env = BASE_ENV) {
  /** @type {string[]} */
  const output = [];
  const code = await main(argv, { env, stdin: JSON.stringify(request), stdout: { write: text => output.push(text) }, request: fake.request, sleep: async () => {} });
  expect(output).toHaveLength(1);
  return { code, response: JSON.parse(output[0]) };
}

describe("work_queue_cli", () => {
  it("runs a Work from submit to finish", async () => {
    const fake = createGitHubFake({ headSha: REVISION });
    const submitted = await cli(fake, ["submit"], { work: { payload: { task: "a" }, graph_id: "g", node_key: "a", pool: "default", worker_profile: "w", priority: 2 } });
    expect(submitted).toMatchObject({ code: 0, response: { ok: true, result: { committed: true } } });
    const [workId] = submitted.response.result.work_ids;

    const dispatched = await cli(fake, ["dispatch-next"], { parameters: { pool: "default", max_claims: 1, max_dispatches: 1, concurrency: 1, profiles: PROFILES } }, DISPATCHER_ENV);
    expect(dispatched.code).toBe(0);
    const [dispatchId] = dispatched.response.result.dispatches;
    expect(dispatchId).toBeTypeOf("string");

    const launched = await cli(fake, ["launch"], { dispatch_id: dispatchId, inputs: { note: "x" } }, DISPATCHER_ENV);
    expect(launched).toMatchObject({ code: 0, response: { ok: true, result: { committed: true, launched: true, run_id: "5001", revision: REVISION } } });
    const run = fake.runs.get("5001");
    expect(run.path).toBe(".github/workflows/worker.lock.yml@refs/heads/main");
    expect(JSON.parse(run.inputs.work_queue_assignment)).toEqual({ version: 6, dispatch_id: dispatchId });
    expect(run.inputs.note).toBe("x");

    const workerEnv = { ...BASE_ENV, GITHUB_WORKFLOW_REF: "octo/queue/.github/workflows/worker.lock.yml@refs/heads/main", GITHUB_RUN_ID: "5001", GITHUB_RUN_ATTEMPT: "1", GITHUB_SHA: REVISION };
    const bound = await cli(fake, ["bind"], { dispatch_id: dispatchId }, workerEnv);
    expect(bound).toMatchObject({ code: 0, response: { ok: true, result: { committed: true } } });
    expect(bound.response.result.assignment.claims.map(/** @param {any} claim */ claim => claim.work_id)).toEqual([workId]);

    const finished = await cli(fake, ["finish"], { dispatch_id: dispatchId, outcome: "completed", effects: [{ done: true }] }, workerEnv);
    expect(finished).toMatchObject({ code: 0, response: { ok: true, result: { committed: true } } });

    const read = await cli(fake, ["read"], {});
    expect(read.code).toBe(0);
    expect(read.response.result.head).toBe(fake.refs.get("heads/work-queue"));
    expect(read.response.result.state.works[workId].state).toBe("completed");
    expect(read.response.result.state.dispatches[dispatchId].state).toBe("closed");
  });

  it("refuses to bind a run at another revision than the launch", async () => {
    const fake = createGitHubFake({ headSha: REVISION });
    await cli(fake, ["submit"], { work: { payload: {}, graph_id: "g", node_key: "a", pool: "default", worker_profile: "w", priority: 3 } });
    const dispatched = await cli(fake, ["dispatch-next"], { parameters: { pool: "default", max_claims: 1, max_dispatches: 1, concurrency: 1, profiles: PROFILES } }, DISPATCHER_ENV);
    const [dispatchId] = dispatched.response.result.dispatches;
    await cli(fake, ["launch"], { dispatch_id: dispatchId }, DISPATCHER_ENV);
    const workerEnv = { ...BASE_ENV, GITHUB_WORKFLOW_REF: "octo/queue/.github/workflows/worker.lock.yml@refs/heads/main", GITHUB_RUN_ID: "5001", GITHUB_RUN_ATTEMPT: "1", GITHUB_SHA: "d".repeat(40) };
    const bound = await cli(fake, ["bind"], { dispatch_id: dispatchId }, workerEnv);
    expect(bound).toMatchObject({ code: 1, response: { ok: false, error: { code: "work_queue_launch_unverified" } } });
  });

  it("posts the assignment under a named input and rejects an invalid name", async () => {
    const fake = createGitHubFake({ headSha: REVISION });
    await cli(fake, ["submit"], { work: { payload: {}, graph_id: "g", node_key: "a", pool: "default", worker_profile: "w", priority: 3 } });
    const dispatched = await cli(fake, ["dispatch-next"], { parameters: { pool: "default", max_claims: 1, max_dispatches: 1, concurrency: 1, profiles: PROFILES } }, DISPATCHER_ENV);
    const [dispatchId] = dispatched.response.result.dispatches;
    const invalid = await cli(fake, ["launch"], { dispatch_id: dispatchId, assignment_input: "bad name" }, DISPATCHER_ENV);
    expect(invalid).toMatchObject({ code: 2, response: { ok: false, error: { code: "usage" } } });
    const launched = await cli(fake, ["launch"], { dispatch_id: dispatchId, assignment_input: "work_queue_dispatch" }, DISPATCHER_ENV);
    expect(launched).toMatchObject({ code: 0, response: { ok: true, result: { launched: true, run_id: "5001" } } });
    const { inputs } = fake.runs.get("5001");
    expect(JSON.parse(inputs.work_queue_dispatch)).toEqual({ version: 6, dispatch_id: dispatchId });
    expect(inputs).not.toHaveProperty("work_queue_assignment");
  });

  it("places Work blocked by a queued Work in the blocker's graph and pool", async () => {
    const fake = createGitHubFake({ headSha: REVISION });
    const blocker = await cli(fake, ["submit"], { work: { payload: { task: "a" }, graph_id: "g", node_key: "a", pool: "lane", worker_profile: "w", priority: 5 } });
    const [blockerId] = blocker.response.result.work_ids;
    const blocked = await cli(fake, ["submit"], { work: { payload: { task: "b" }, worker_profile: "w", priority: 1, blocked_by: [blockerId] } });
    expect(blocked.code).toBe(0);
    const [workId] = blocked.response.result.work_ids;
    const read = await cli(fake, ["read"], {});
    expect(read.response.result.state.works[workId]).toMatchObject({ graph_id: "g", pool: "lane", node_key: hashBytes(Buffer.from('{"task":"b"}')), depends_on: [{ kind: "work", work_id: blockerId }] });

    const missing = await cli(fake, ["submit"], { work: { payload: { task: "c" }, worker_profile: "w", priority: 1, blocked_by: ["w_missing"] } });
    expect(missing).toMatchObject({ code: 1, response: { ok: false, error: { code: "dependency_invalid" } } });
  });

  it("exits 1 with the protocol code of a rejected request", async () => {
    const fake = createGitHubFake();
    const released = await cli(fake, ["release"], { dispatch_id: "d_missing", reason: "operator" });
    expect(released).toMatchObject({ code: 1, response: { ok: false, error: { code: "dispatch_missing" } } });
  });

  it("exits 2 for an unknown command", async () => {
    const fake = createGitHubFake();
    const unknown = await cli(fake, ["explode"], {});
    expect(unknown).toMatchObject({ code: 2, response: { ok: false, error: { code: "usage" } } });
    expect(fake.calls).toHaveLength(0);
  });
});
