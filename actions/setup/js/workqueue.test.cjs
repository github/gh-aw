import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const require = createRequire(import.meta.url);
const { WorkQueue } = require("./workqueue.cjs");

// Logs its argv as one JSON line to $FAKE_CLI_LOG and answers from $FAKE_CLI_RESPONSES[tool].
const FAKE_CLI = `#!/usr/bin/env node
const fs = require("node:fs");
const args = process.argv.slice(2);
fs.appendFileSync(process.env.FAKE_CLI_LOG, JSON.stringify(args) + "\\n");
const response = JSON.parse(process.env.FAKE_CLI_RESPONSES || "{}")[args[0]] || {};
if (response.stdout !== undefined) process.stdout.write(response.stdout);
process.exitCode = response.exit ?? 0;
`;

const STAGED = { stdout: JSON.stringify({ status: "staged" }) };

describe("workqueue.cjs", () => {
  let dir;
  let logFile;

  beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "workqueue-sdk-"));
    const bin = path.join(dir, "bin");
    fs.mkdirSync(bin);
    fs.writeFileSync(path.join(bin, "work-queue"), FAKE_CLI, { mode: 0o755 });
    logFile = path.join(dir, "cli.log");
    vi.stubEnv("PATH", `${bin}${path.delimiter}${process.env.PATH}`);
    vi.stubEnv("FAKE_CLI_LOG", logFile);
    vi.stubEnv("FAKE_CLI_RESPONSES", "{}");
    vi.stubEnv("GITHUB_RUN_ID", "77");
  });

  afterEach(() => {
    vi.unstubAllEnvs();
    fs.rmSync(dir, { recursive: true, force: true });
  });

  /** @param {Record<string, {stdout?: string, exit?: number}>} responses */
  const respond = responses => vi.stubEnv("FAKE_CLI_RESPONSES", JSON.stringify(responses));
  const log = () =>
    fs.existsSync(logFile)
      ? fs
          .readFileSync(logFile, "utf8")
          .trim()
          .split("\n")
          .map(line => JSON.parse(line))
      : [];

  it("dispatch stages one routed node in this run's graph and one launch, without --json", () => {
    respond({ work_queue_submit: STAGED, work_queue_dispatch_next: STAGED });
    const node = new WorkQueue({ pool: "p", worker: "w" }).dispatch({ task: "square" });
    expect(node.node_key).toMatch(/^[1-9][0-9]*$/);
    expect(node).toEqual({ graph_id: "run:77", node_key: node.node_key, pool: "p", worker_profile: "w", payload: { task: "square" } });
    expect(log()).toEqual([
      ["work_queue_submit", `{"nodes":[{"graph_id":"run:77","node_key":"${node.node_key}","pool":"p","worker_profile":"w","payload":{"task":"square"}}]}`],
      ["work_queue_dispatch_next", '{"pool":"p","max_claims":1,"max_dispatches":1}'],
    ]);
  });

  it("gives each submitted node a fresh node_key", () => {
    respond({ work_queue_submit: STAGED });
    const queue = new WorkQueue({ pool: "p" });
    const first = queue.submit({ n: 1 });
    const second = queue.submit({ n: 2 });
    expect(Number(second.node_key)).toBe(Number(first.node_key) + 1);
    expect(log().map(([, args]) => JSON.parse(args).nodes[0].node_key)).toEqual([first.node_key, second.node_key]);
  });

  it("omits routing without a pool or worker and dispatches from the default pool", () => {
    respond({ work_queue_submit: STAGED, work_queue_dispatch_next: STAGED });
    const queue = new WorkQueue();
    const node = queue.submit({ task: "t" });
    queue.dispatchNext(3);
    expect(node).not.toHaveProperty("pool");
    expect(node).not.toHaveProperty("worker_profile");
    expect(log()).toEqual([
      ["work_queue_submit", JSON.stringify({ nodes: [node] })],
      ["work_queue_dispatch_next", '{"pool":"default","max_claims":3,"max_dispatches":3}'],
    ]);
  });

  it("lets node fields override the defaults but never the payload", () => {
    respond({ work_queue_submit: STAGED });
    const task = { task: "t" };
    const node = new WorkQueue({ pool: "p" }).submit(task, { node_key: "root", priority: 1, graph_id: "g", payload: { x: 1 } });
    expect(node).toEqual({ graph_id: "g", node_key: "root", pool: "p", priority: 1, payload: task });
    expect(log()).toEqual([["work_queue_submit", JSON.stringify({ nodes: [node] })]]);
  });

  it("uses the graph option and requires a graph before calling the CLI", () => {
    respond({ work_queue_submit: STAGED });
    expect(new WorkQueue({ graph: "g2" }).submit({ t: 1 }).graph_id).toBe("g2");
    fs.rmSync(logFile);
    vi.stubEnv("GITHUB_RUN_ID", "");
    expect(() => new WorkQueue().submit({ t: 1 })).toThrow(/needs a graph/);
    expect(log()).toEqual([]);
  });

  it("stops dispatch when the submit CLI call fails", () => {
    respond({ work_queue_submit: { exit: 3 }, work_queue_dispatch_next: STAGED });
    expect(() => new WorkQueue({ pool: "p" }).dispatch({ t: 1 })).toThrow("work-queue work_queue_submit failed (exit 3)");
    expect(log().map(([tool]) => tool)).toEqual(["work_queue_submit"]);
  });

  it("explains a missing work-queue CLI", () => {
    const empty = path.join(dir, "empty");
    fs.mkdirSync(empty);
    vi.stubEnv("PATH", empty);
    expect(() => new WorkQueue().read()).toThrow(/tools\.work-queue/);
  });

  it("rejects malformed CLI output", () => {
    respond({ work_queue_read: { stdout: "not json" } });
    expect(() => new WorkQueue().read()).toThrow("work-queue work_queue_read returned malformed output");
  });

  it("rejects an acknowledgement that is not staged", () => {
    respond({ work_queue_submit: { stdout: JSON.stringify({ status: "rejected" }) } });
    expect(() => new WorkQueue().submit({ t: 1 })).toThrow("work_queue_submit was not staged");
  });

  it("returns the assigned Claim and refuses a run without one", () => {
    const claim = { claim_handle: "h1", claim_id: "c_1", work_id: "w_1", work: { task: "cube" }, result_refs: [] };
    respond({ work_queue_read: { stdout: JSON.stringify({ assignment: { claims: [claim] } }) } });
    expect(new WorkQueue().claim()).toEqual(claim);
    expect(log()).toEqual([["work_queue_read", '{"limit":1}']]);
    respond({ work_queue_read: { stdout: JSON.stringify({ work: [] }) } });
    expect(() => new WorkQueue().claim()).toThrow(/no assigned Claim/);
  });

  it("stages the requested Claim outcome", () => {
    const queue = new WorkQueue();
    respond({ work_queue_claim_finish: { stdout: JSON.stringify({ claim_handle: "h1", outcome: "completed", status: "staged" }) } });
    queue.finish();
    respond({ work_queue_claim_finish: { stdout: JSON.stringify({ claim_handle: "h1", outcome: "failed", status: "staged" }) } });
    queue.finish("failed");
    expect(log()).toEqual([
      ["work_queue_claim_finish", '{"outcome":"completed"}'],
      ["work_queue_claim_finish", '{"outcome":"failed"}'],
    ]);
    respond({ work_queue_claim_finish: { stdout: JSON.stringify({ claim_handle: "h1", outcome: "failed", status: "staged" }) } });
    expect(() => queue.finish("completed")).toThrow("work_queue_claim_finish was not staged");
  });

  it("reads the pool snapshot with the query", () => {
    const snapshot = { work: [{ work_id: "w_1" }] };
    respond({ work_queue_read: { stdout: JSON.stringify(snapshot) } });
    expect(new WorkQueue({ pool: "p" }).read({ limit: 5 })).toEqual(snapshot);
    expect(log()).toEqual([["work_queue_read", '{"pool":"p","limit":5}']]);
  });

  it("routes every call through an injected call function", () => {
    const call = vi.fn(() => ({ status: "staged" }));
    const node = new WorkQueue({ pool: "p", call }).dispatch({ t: 1 });
    expect(call.mock.calls).toEqual([
      ["work_queue_submit", { nodes: [node] }],
      ["work_queue_dispatch_next", { pool: "p", max_claims: 1, max_dispatches: 1 }],
    ]);
    expect(log()).toEqual([]);
  });
});
