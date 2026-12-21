// @ts-check
import { afterEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { nodeId } = require("./work_queue_codec.cjs");
const { replay, serialize } = require("./work_queue_replay.cjs");
const { assignmentForDispatch } = require("./work_queue_selection.cjs");
const { continuationChild } = require("./work_queue_graph.cjs");
const { expectGolden, errorKey, resultLine } = require("./work_queue_golden.test_helpers.cjs");
const ledger = require("./work_queue_ledger.test_helpers.cjs");
const { STARTUP_FAILURE, TOOLS, workQueueTools, serveWorkQueueMCP } = require("./work_queue_mcp_server.cjs");
const { ENUMS } = require("./work_queue_runtime_schema.cjs");

/** @param {Record<string, any>[]} log @param {string[]} dispatches */
function fixture(log, dispatches) {
  return { log, ledger: serialize(log), state: replay(log), dispatches };
}

/** Four Work: d[0] bound to run 500, d[1..2] launched, d[3] reserved. */
function lifecycleFixture() {
  let log = ledger.testSubmit([], ...["a", "b", "c", "d"].map(key => ledger.testWork(key)));
  const next = ledger.testDispatchNext(log, ledger.testDispatchParameters());
  const [d0, d1, d2] = next.decision.dispatches;
  log = ledger.testLaunch(next.log, d0, "500");
  log = ledger.testLaunch(log, d1, "501");
  log = ledger.testLaunch(log, d2, "502");
  log = ledger.testBind(log, d0, ledger.testWorker("500", 1));
  return fixture(log, next.decision.dispatches);
}

/** A completed parent whose continuation child is dispatched to run 600 and bound. */
function continuationParentFixture() {
  const parent = ledger.testWork("parent");
  let log = ledger.testSubmit([], parent);
  const first = ledger.testDispatchNext(log, ledger.testDispatchParameters());
  const d = first.decision.dispatches[0];
  log = ledger.testBind(ledger.testLaunch(first.log, d, "590"), d, ledger.testWorker("590", 1));
  const child = continuationChild(parent, { route: "workqueue", message: "Audit page 2 of the docs", remaining: 0 }, null);
  log = ledger.appendTestCommit(log, ledger.testWorker("590", 1), "finish", { dispatch_id: d }, [...ledger.testFinishOperations(log, d), { kind: "Work", ...child }]);
  const next = ledger.testDispatchNext(
    log,
    ledger.testDispatchParameters((/** @type {any} */ p) => (p.max_claims = 15))
  );
  const d2 = next.decision.dispatches[0];
  log = ledger.testBind(ledger.testLaunch(next.log, d2, "600"), d2, ledger.testWorker("600", 1));
  return fixture(log, next.decision.dispatches);
}

function snapshots() {
  const base = lifecycleFixture();
  const parent = continuationParentFixture();
  /** @param {string} role @param {string} log @param {unknown} worker @param {string[]} [visible] */
  const envelope = (role, log, worker, visible) => JSON.stringify({ version: 6, sha: "a".repeat(40), transactionLog: log, origin: { role, repository: "owner/repo" }, role, worker, ...(visible ? { visible_work_ids: visible } : {}) });
  const assignment = assignmentForDispatch(base.state, base.dispatches[0]);
  return {
    observer: envelope("observer", base.ledger, null),
    visible: envelope("observer", base.ledger, null, [nodeId("graph", "b"), nodeId("graph", "d")]),
    dispatcher: envelope("dispatcher", base.ledger, null),
    worker: envelope("worker", base.ledger, assignment),
    child: envelope("worker", parent.ledger, assignmentForDispatch(parent.state, parent.dispatches[0])),
    settled: envelope("worker", base.ledger, null),
    empty: `{"version":6,"sha":null,"transactionLog":"","origin":{"role":"observer","repository":"owner/repo"},"role":"observer","worker":null}`,
    handle: assignment.claims[0].handle,
  };
}

/**
 * One tool call over a snapshot.
 * @param {{snapshot: string, env?: Record<string, string>, finish?: string, tool: string, args: any}} input
 */
function runMCPCall({ snapshot, env = {}, finish, tool, args }) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-mcp-"));
  try {
    const snapshotPath = path.join(dir, "snapshot.json");
    const intentPath = path.join(dir, "intents.jsonl");
    const finishPath = path.join(dir, "finish.jsonl");
    fs.writeFileSync(snapshotPath, snapshot);
    if (finish !== undefined) {
      fs.writeFileSync(finishPath, finish);
    }
    let loaded;
    try {
      loaded = require("./work_queue_snapshot.cjs").loadActivationSnapshot(env, snapshotPath);
    } catch (error) {
      return { load_error: errorKey(error) };
    }
    const ids = ["intent:00000000-0000-4000-8000-000000000001", "intent:00000000-0000-4000-8000-000000000002"];
    /** @type {Record<string, any>} */
    const output = {};
    const tools = workQueueTools(loaded, { env, intentPath, finishIntentPath: finishPath, newIntentID: () => /** @type {string} */ ids.shift() });
    for (const candidate of tools.filter(candidate => candidate.name === tool)) {
      try {
        output.result = JSON.parse(JSON.stringify(candidate.handler(JSON.parse(JSON.stringify(args)))));
      } catch (error) {
        output.error = errorKey(error);
      }
    }
    output.tools = tools.map(candidate => candidate.name);
    for (const [key, file] of [
      ["intents", intentPath],
      ["finish", finishPath],
    ]) {
      output[key] = fs.existsSync(file) ? fs.readFileSync(file, "utf8") : null;
    }
    return output;
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

describe("work_queue_mcp_server", () => {
  it("serves exactly the declared tool names", () => {
    expect(TOOLS.map(tool => tool.name).sort()).toEqual([...ENUMS.ToolName].sort());
  });

  it("matches the mcpCall golden", () => {
    const s = snapshots();
    const node = { payload: { task: "child" } };
    const completed = `{"claim_handle":"${s.handle}","outcome":"completed","version":6}\n`;
    /** @type {Array<[string, keyof typeof s, Record<string, string> | undefined, string | undefined, string, any]>} */
    const calls = [
      ["observer read", "observer", undefined, undefined, "work_queue_read", {}],
      ["observer read page", "observer", undefined, undefined, "work_queue_read", { limit: 1, offset: 1 }],
      [
        "observer read sorted",
        "observer",
        undefined,
        undefined,
        "work_queue_read",
        {
          sort: [
            { key: "priority", direction: "desc" },
            { key: "id", direction: "asc" },
          ],
        },
      ],
      ["observer read position desc", "observer", undefined, undefined, "work_queue_read", { sort: [{ key: "position", direction: "desc" }] }],
      ["observer read work", "observer", undefined, undefined, "work_queue_read", { work: nodeId("graph", "c") }],
      ["observer read absent work", "observer", undefined, undefined, "work_queue_read", { work: "w_missing" }],
      ["observer read other pool", "observer", undefined, undefined, "work_queue_read", { pool: "other" }],
      ["observer read null pool", "observer", undefined, undefined, "work_queue_read", { pool: null, limit: null }],
      ["observer read unknown field", "observer", undefined, undefined, "work_queue_read", { extra: 1 }],
      ["observer read limit 0", "observer", undefined, undefined, "work_queue_read", { limit: 0 }],
      ["observer read limit 129", "observer", undefined, undefined, "work_queue_read", { limit: 129 }],
      ["observer read offset -1", "observer", undefined, undefined, "work_queue_read", { offset: -1 }],
      ["observer read sort empty", "observer", undefined, undefined, "work_queue_read", { sort: [] }],
      ["observer read sort key", "observer", undefined, undefined, "work_queue_read", { sort: [{ key: "x", direction: "asc" }] }],
      ["observer read sort field", "observer", undefined, undefined, "work_queue_read", { sort: [{ key: "id" }] }],
      ["observer read empty pool", "observer", undefined, undefined, "work_queue_read", { pool: "" }],
      ["observer submit absent", "observer", undefined, undefined, "work_queue_submit", { nodes: [node] }],
      ["visible read", "visible", undefined, undefined, "work_queue_read", {}],
      ["empty read", "empty", undefined, undefined, "work_queue_read", {}],
      ["dispatcher submit", "dispatcher", undefined, undefined, "work_queue_submit", { nodes: [node] }],
      ["dispatcher submit empty", "dispatcher", undefined, undefined, "work_queue_submit", { nodes: [] }],
      ["dispatcher submit invalid node", "dispatcher", undefined, undefined, "work_queue_submit", { nodes: [{}] }],
      ["dispatcher submit handle", "dispatcher", undefined, undefined, "work_queue_submit", { nodes: [node], claim_handle: "h" }],
      ["dispatcher submit extra", "dispatcher", undefined, undefined, "work_queue_submit", { nodes: [node], pool: "x" }],
      ["dispatcher dispatch", "dispatcher", undefined, undefined, "work_queue_dispatch_next", { pool: "default", max_claims: 2, max_dispatches: 1 }],
      ["dispatcher dispatch invalid", "dispatcher", undefined, undefined, "work_queue_dispatch_next", { pool: "default" }],
      ["dispatcher finish absent", "dispatcher", undefined, undefined, "work_queue_claim_finish", {}],
      ["worker read", "worker", undefined, undefined, "work_queue_read", {}],
      ["worker finish", "worker", undefined, undefined, "work_queue_claim_finish", {}],
      ["worker finish failed", "worker", undefined, undefined, "work_queue_claim_finish", { outcome: "failed" }],
      ["worker finish restaged", "worker", undefined, completed, "work_queue_claim_finish", { outcome: "completed" }],
      ["worker finish conflict", "worker", undefined, completed, "work_queue_claim_finish", { outcome: "failed" }],
      ["worker finish other handle", "worker", undefined, undefined, "work_queue_claim_finish", { claim_handle: "other" }],
      ["worker finish invalid outcome", "worker", undefined, undefined, "work_queue_claim_finish", { outcome: "done" }],
      ["worker finish extra", "worker", undefined, undefined, "work_queue_claim_finish", { pool: "x" }],
      ["worker submit", "worker", undefined, undefined, "work_queue_submit", { nodes: [node] }],
      ["worker submit own handle", "worker", undefined, undefined, "work_queue_submit", { nodes: [node], claim_handle: s.handle }],
      ["worker submit disabled", "worker", { GH_AW_WORK_QUEUE_ALLOW_SUBMIT: "false" }, undefined, "work_queue_submit", { nodes: [node] }],
      ["worker submit enabled", "worker", { GH_AW_WORK_QUEUE_ALLOW_SUBMIT: "true" }, undefined, "work_queue_submit", { nodes: [node] }],
      ["worker dispatch absent", "worker", undefined, undefined, "work_queue_dispatch_next", { pool: "default", max_claims: 1, max_dispatches: 1 }],
      ["child read", "child", undefined, undefined, "work_queue_read", {}],
      ["settled finish", "settled", undefined, undefined, "work_queue_claim_finish", {}],
      ["settled submit handle", "settled", undefined, undefined, "work_queue_submit", { nodes: [node], claim_handle: "h" }],
      ["role conflict", "worker", { GH_AW_WORK_QUEUE_ROLE: "observer" }, undefined, "work_queue_read", {}],
      ["role match", "worker", { GH_AW_WORK_QUEUE_ROLE: "worker" }, undefined, "work_queue_read", {}],
    ];
    const lines = calls.map(([, snapshot, env, finish, tool, args]) => resultLine(runMCPCall({ snapshot: s[snapshot], env, finish, tool, args })));
    expectGolden(
      "mcpCall",
      "cases",
      lines,
      calls.map(([label]) => label)
    );
  });

  it("shows a Claim's steering as sanitized steer lines", () => {
    const base = lifecycleFixture();
    const assignment = assignmentForDispatch(base.state, base.dispatches[0]);
    assignment.claims[0].steering = [
      { comment_id: "77", message: "Keep the docs short" },
      { comment_id: "78", message: "Ask @octocat first" },
    ];
    const snapshot = JSON.stringify({ version: 6, sha: "a".repeat(40), transactionLog: base.ledger, origin: { role: "worker", repository: "owner/repo" }, role: "worker", worker: assignment });
    const output = runMCPCall({ snapshot, tool: "work_queue_read", args: {} });
    expect(output.result.assignment.claims[0].steering).toEqual(["steer: Keep the docs short", "steer: Ask `@octocat` first"]);
  });

  /** @param {Record<string, string>} env @param {string} input */
  const serve = (env, input) => spawnSync(process.execPath, [require.resolve("./work_queue_mcp_server.cjs")], { input, env: { PATH: process.env.PATH, ...env }, encoding: "utf8", timeout: 20000 });

  it("serves only work_queue_read to an observer over stdio", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-mcp-"));
    const file = path.join(dir, "snapshot.json");
    fs.writeFileSync(file, snapshots().observer);
    const input = [
      `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`,
      `{"jsonrpc":"2.0","method":"notifications/initialized"}`,
      `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
      `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"work_queue_read","arguments":{"limit":1}}}`,
    ].join("\n");
    const result = serve({ GH_AW_WORK_QUEUE_SNAPSHOT: file, GH_AW_WORK_QUEUE_ROLE: "observer" }, input + "\n");
    fs.rmSync(dir, { recursive: true, force: true });
    /** @type {Record<number, any>} */
    const responses = {};
    for (const line of result.stdout.split("\n").filter(Boolean)) {
      const message = JSON.parse(line);
      responses[message.id] = message;
    }
    expect(responses[2].result.tools.map((/** @type {any} */ tool) => tool.name)).toEqual(["work_queue_read"]);
    const view = JSON.parse(responses[3].result.content[0].text);
    expect(view.view).toBe("activation_snapshot");
    expect(view.works).toHaveLength(1);
  });

  it("prints the fixed startup error and exits 1 without a snapshot", () => {
    const result = serve({ GH_AW_WORK_QUEUE_SNAPSHOT: path.join(os.tmpdir(), "wq-missing", "missing.json") }, "");
    expect(result.status).toBe(1);
    expect(result.stderr).toBe(`${STARTUP_FAILURE}\n`);
  });
});

// The served tools over JSON-RPC, in process
// (start is stubbed; requests go through mcp_server_core.handleMessage).
describe("work_queue_mcp_server JSON-RPC", () => {
  const core = require("./mcp_server_core.cjs");
  /** @type {string[]} */
  const dirs = [];
  afterEach(() => {
    vi.restoreAllMocks();
    for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
  });

  /** @param {string} name @returns {string} */
  function snapshotNamed(name) {
    /** @type {Record<string, string>} */
    const all = snapshots();
    return all[name];
  }

  /**
   * Serves snapshot with env; intents and finish files default to the directory unless env names them.
   * @param {string} snapshot
   * @param {Record<string, string>} [env]
   * @param {{defaultPaths?: boolean}} [options]
   */
  function connect(snapshot, env = {}, { defaultPaths = true } = {}) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-mcp-rpc-"));
    dirs.push(dir);
    const snapshotPath = path.join(dir, "snapshot.json");
    fs.writeFileSync(snapshotPath, snapshot);
    const intentPath = path.join(dir, "intents.jsonl");
    const finishPath = path.join(dir, "finish.jsonl");
    const resolved = Object.fromEntries(Object.entries(env).map(([key, value]) => [key, value.replaceAll("$DIR", dir)]));
    const served = { GH_AW_WORK_QUEUE_SNAPSHOT: snapshotPath, ...(defaultPaths ? { GH_AW_WORK_QUEUE_INTENTS: intentPath, GH_AW_WORK_QUEUE_FINISH_INTENT: finishPath } : {}), ...resolved };
    vi.spyOn(core, "start").mockImplementation(() => {});
    vi.spyOn(process.stderr, "write").mockImplementation(() => true);
    let uuid = 0;
    const server = serveWorkQueueMCP({ env: served, newUUID: () => String(++uuid) });
    if (!server) throw new Error("server did not start");
    /** @type {any[]} */
    const sent = [];
    server.writeMessage = (/** @type {any} */ message) => sent.push(message);
    let id = 0;
    /** @param {string} method @param {unknown} [params] */
    const request = async (method, params) => {
      sent.length = 0;
      await core.handleMessage(server, { jsonrpc: "2.0", id: ++id, method, params });
      return sent[0];
    };
    /** @param {string} file */
    const read = file => (fs.existsSync(file) ? fs.readFileSync(file, "utf8") : "");
    return { dir, request, intents: () => read(intentPath), finish: () => read(finishPath) };
  }

  it.each([
    ["observer", "observer", {}, ["work_queue_read"]],
    ["observer with visible works", "visible", {}, ["work_queue_read"]],
    ["dispatcher", "dispatcher", {}, ["work_queue_read", "work_queue_submit", "work_queue_dispatch_next", "work_queue_idle"]],
    ["worker", "worker", {}, ["work_queue_read", "work_queue_submit", "work_queue_claim_finish"]],
    ["worker submit enabled", "worker", { GH_AW_WORK_QUEUE_ALLOW_SUBMIT: "true" }, ["work_queue_read", "work_queue_submit", "work_queue_claim_finish"]],
    ["worker submit disabled", "worker", { GH_AW_WORK_QUEUE_ALLOW_SUBMIT: "false" }, ["work_queue_read", "work_queue_claim_finish"]],
    ["worker without assignment", "settled", {}, ["work_queue_read", "work_queue_submit", "work_queue_claim_finish"]],
  ])("lists the tools of a %s", async (_, snapshot, env, names) => {
    const { request } = connect(snapshotNamed(snapshot), env);
    const { result } = await request("tools/list", {});
    expect(result.tools.map((/** @type {any} */ tool) => tool.name).sort()).toEqual([...names].sort());
    for (const tool of result.tools) {
      expect(tool.description).not.toBe("");
      expect(tool.inputSchema).toMatchObject({ type: "object", additionalProperties: false });
    }
  });

  const child = { nodes: [{ payload: { task: "child" } }] };
  it.each([
    [
      "dispatcher dispatch_next",
      "dispatcher",
      "work_queue_dispatch_next",
      { pool: "default", max_claims: 2, max_dispatches: 1 },
      `{"intent_id":"intent:1","status":"staged"}`,
      `{"intent_id":"intent:1","kind":"dispatch_next","parameters":{"max_claims":2,"max_dispatches":1,"pool":"default"},"version":6}\n`,
      "",
    ],
    ["dispatcher idle", "dispatcher", "work_queue_idle", {}, `{"intent_id":"intent:1","status":"staged"}`, `{"intent_id":"intent:1","kind":"idle","parameters":{},"version":6}\n`, ""],
    ["dispatcher submit", "dispatcher", "work_queue_submit", child, `{"intent_id":"intent:1","status":"staged"}`, `{"intent_id":"intent:1","kind":"submit","parameters":{"nodes":[{"payload":{"task":"child"}}]},"version":6}\n`, ""],
    [
      "worker submit carries the assigned handle",
      "worker",
      "work_queue_submit",
      child,
      `{"claim_handle":"h1","intent_id":"intent:1","status":"staged"}`,
      `{"claim_handle":"h1","intent_id":"intent:1","kind":"submit","parameters":{"nodes":[{"payload":{"task":"child"}}]},"version":6}\n`,
      "",
    ],
    ["worker finish defaults to completed", "worker", "work_queue_claim_finish", undefined, `{"claim_handle":"h1","outcome":"completed","status":"staged"}`, "", `{"claim_handle":"h1","outcome":"completed","version":6}\n`],
    ["worker finish null arguments", "worker", "work_queue_claim_finish", null, `{"claim_handle":"h1","outcome":"completed","status":"staged"}`, "", `{"claim_handle":"h1","outcome":"completed","version":6}\n`],
    ["worker finish failed", "worker", "work_queue_claim_finish", { claim_handle: "h1", outcome: "failed" }, `{"claim_handle":"h1","outcome":"failed","status":"staged"}`, "", `{"claim_handle":"h1","outcome":"failed","version":6}\n`],
  ])("stages intents: %s", async (_, snapshot, tool, args, text, intents, finish) => {
    const served = connect(snapshotNamed(snapshot));
    const { result } = await served.request("tools/call", { name: tool, arguments: args });
    expect(result).toEqual({ content: [{ type: "text", text }], isError: false });
    expect(served.intents()).toBe(intents);
    expect(served.finish()).toBe(finish);
  });

  it("reads the snapshot and stages nothing", async () => {
    const served = connect(snapshots().observer);
    const { result } = await served.request("tools/call", { name: "work_queue_read", arguments: { limit: 1 } });
    const view = JSON.parse(result.content[0].text);
    expect(view.view).toBe("activation_snapshot");
    expect(view.works).toHaveLength(1);
    expect(served.intents()).toBe("");
  });

  const dispatchLine = `{"intent_id":"intent:1","kind":"dispatch_next","parameters":{"max_claims":1,"max_dispatches":1,"pool":"default"},"version":6}\n`;
  const finishLine = `{"claim_handle":"h1","outcome":"completed","version":6}\n`;
  it.each([
    ["GH_AW_WORK_QUEUE_INTENTS", "dispatcher", "work_queue_dispatch_next", { GH_AW_WORK_QUEUE_INTENTS: "$DIR/custom/intents.jsonl" }, "custom/intents.jsonl", dispatchLine],
    ["intents under RUNNER_TEMP", "dispatcher", "work_queue_dispatch_next", { RUNNER_TEMP: "$DIR" }, "gh-aw/safeoutputs/work-queue/work-queue.intents.jsonl", dispatchLine],
    ["GH_AW_WORK_QUEUE_FINISH_INTENT", "worker", "work_queue_claim_finish", { GH_AW_WORK_QUEUE_FINISH_INTENT: "$DIR/custom/finish.jsonl" }, "custom/finish.jsonl", finishLine],
    ["finish under RUNNER_TEMP", "worker", "work_queue_claim_finish", { RUNNER_TEMP: "$DIR" }, "gh-aw/safeoutputs/work-queue/work-queue.finish.jsonl", finishLine],
  ])("locates the intent file: %s", async (_, snapshot, tool, env, file, content) => {
    const served = connect(snapshotNamed(snapshot), env, { defaultPaths: false });
    const args = tool === "work_queue_dispatch_next" ? { pool: "default", max_claims: 1, max_dispatches: 1 } : undefined;
    const { result } = await served.request("tools/call", { name: tool, arguments: args });
    expect(result.isError).toBe(false);
    expect(fs.readFileSync(path.join(served.dir, file), "utf8")).toBe(content);
  });

  const node = { payload: { task: "child" } };
  // The handler failures keep Go's messages; the
  // argument and tool-name rejections are the shared MCP server's.
  it.each([
    ["non-integer payload number", "dispatcher", {}, "work_queue_submit", { nodes: [{ payload: { ratio: 1.5 } }] }, "noncanonical_number: use safe integer numbers or canonical decimal strings"],
    ["foreign claim handle", "worker", {}, "work_queue_claim_finish", { claim_handle: "other" }, "work_queue_claim_scope_invalid"],
    ["finish without assignment", "settled", {}, "work_queue_claim_finish", {}, "work_queue_assignment_required"],
    ["dispatcher submit with a claim handle", "dispatcher", {}, "work_queue_submit", { nodes: [node], claim_handle: "h" }, "work_queue_claim_scope_invalid"],
    ["argument outside the schema", "observer", {}, "work_queue_read", { extra: 1 }, null],
    ["staged node without a payload", "dispatcher", {}, "work_queue_submit", { nodes: [{}] }, null],
    ["staged node with an unknown field", "dispatcher", {}, "work_queue_submit", { nodes: [{ payload: {}, title: "x" }] }, null],
    ["idle with arguments", "dispatcher", {}, "work_queue_idle", { reason: "nothing to do" }, null],
    ["worker idle", "worker", {}, "work_queue_idle", {}, null],
    ["observer submit", "observer", {}, "work_queue_submit", { nodes: [node] }, null],
    ["worker dispatch_next", "worker", {}, "work_queue_dispatch_next", { pool: "default", max_claims: 1, max_dispatches: 1 }, null],
    ["worker submit disabled", "worker", { GH_AW_WORK_QUEUE_ALLOW_SUBMIT: "false" }, "work_queue_submit", { nodes: [node] }, null],
    ["nonexistent tool", "dispatcher", {}, "work_queue_delete", {}, null],
  ])("rejects %s and stages nothing", async (_, snapshot, env, tool, args, message) => {
    const served = connect(snapshotNamed(snapshot), env);
    const response = await served.request("tools/call", { name: tool, arguments: args });
    expect(response.result).toBeUndefined();
    if (message) {
      expect(response.error).toEqual({ code: -32603, message });
    } else {
      expect(response.error.code).toBeLessThan(-32600);
    }
    expect(served.intents()).toBe("");
    expect(served.finish()).toBe("");
  });
});
