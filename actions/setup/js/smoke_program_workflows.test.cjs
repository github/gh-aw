import assert from "node:assert/strict";
import fs from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { runInNewContext } from "node:vm";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { readDocumentMetadata } from "../../../scripts/markdown_metadata_test_adapter.cjs";

const require = createRequire(import.meta.url);
const { main } = require("./program_runner.cjs");

const REPO_ROOT = fileURLToPath(new URL("../../../", import.meta.url));
const FORBIDDEN = ["GH_AW_WORK_QUEUE_TOKEN", "GH_AW_GITHUB_TOKEN", "GH_AW_GITHUB_MCP_SERVER_TOKEN", "GITHUB_MCP_SERVER_TOKEN"];
const TASKS = [
  { task: "square", value: 3, effect_contract: { kind: "none" } },
  { task: "cube", value: 3, effect_contract: { kind: "none" } },
];

function readWorkflowFile(file, compiled = false) {
  const source = fs.readFileSync(new URL(`../../../.github/workflows/${file}.${compiled ? "lock.yml" : "md"}`, import.meta.url), "utf8");
  const yaml = compiled ? source : source.match(/^---\n([\s\S]*?)\n---\n/)[1];
  const document = readDocumentMetadata(yaml, { version: "1.2", uniqueKeys: true });
  return document.value;
}

/** The compiled GH_AW_WORK_QUEUE_POLICY JSON, joined from its chunked transport when needed. */
function compiledPolicy(env) {
  if (env.GH_AW_WORK_QUEUE_POLICY !== undefined) return JSON.parse(env.GH_AW_WORK_QUEUE_POLICY);
  const parts = Number(env.GH_AW_WORK_QUEUE_POLICY_PARTS);
  return JSON.parse(Array.from({ length: parts }, (_, index) => env[`GH_AW_WORK_QUEUE_POLICY_${index}`]).join(""));
}

/** Runs the authored verifier job's heredoc script against `env`. */
function verifier(workflow, job) {
  const step = readWorkflowFile(workflow).jobs[job].steps.find(step => step.run);
  const script = step.run.match(/node <<'JS'\n([\s\S]*?)\nJS/)[1];
  return env => runInNewContext(script, { require: () => assert, process: { env }, console: { log() {} } });
}

// Stands in for both the `work-queue` and `safeoutputs` CLIs: logs [name, ...argv] as one JSON line
// to $FAKE_CLI_LOG and answers from $FAKE_CLI_RESPONSES[tool]. An unconfigured claim finish echoes
// the requested outcome as staged, like the work-queue MCP server.
const FAKE_CLI = `#!/usr/bin/env node
const fs = require("node:fs");
const path = require("node:path");
const args = process.argv.slice(2);
fs.appendFileSync(process.env.FAKE_CLI_LOG, JSON.stringify([path.basename(process.argv[1]), ...args]) + "\\n");
let response = JSON.parse(process.env.FAKE_CLI_RESPONSES || "{}")[args[0]];
if (response === undefined && args[0] === "work_queue_claim_finish") {
  response = { stdout: JSON.stringify({ claim_handle: "h1", outcome: JSON.parse(args[1]).outcome, status: "staged" }) };
}
response = response || {};
if (response.stdout !== undefined) process.stdout.write(response.stdout);
process.exitCode = response.exit ?? 0;
`;

const STAGED = { stdout: JSON.stringify({ status: "staged" }) };
const claimFor = work => ({ stdout: JSON.stringify({ assignment: { claims: [{ claim_handle: "h1", claim_id: "c_1", work_id: "w_1", work, result_refs: [] }] } }) });

describe.skipIf(!process.features?.typescript)("smoke programs under the program harness", () => {
  let dir;
  let logFile;
  let previousExitCode;

  beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "smoke-program-"));
    const bin = path.join(dir, "bin");
    fs.mkdirSync(bin);
    for (const name of ["work-queue", "safeoutputs"]) fs.writeFileSync(path.join(bin, name), FAKE_CLI, { mode: 0o755 });
    logFile = path.join(dir, "cli.log");
    previousExitCode = process.exitCode;
  });

  afterEach(() => {
    process.exitCode = previousExitCode;
    fs.rmSync(dir, { recursive: true, force: true });
  });

  /** @param {string} program @param {Record<string, unknown>} responses @param {Record<string, string>} [extra] */
  const run = (program, responses, extra = {}) => {
    const env = {
      ...process.env,
      GITHUB_WORKSPACE: REPO_ROOT,
      GH_AW_PROGRAM: `.github/workflows/programs/${program}.mts`,
      GITHUB_RUN_ID: "4242",
      PATH: `${path.join(dir, "bin")}${path.delimiter}${process.env.PATH}`,
      FAKE_CLI_LOG: logFile,
      FAKE_CLI_RESPONSES: JSON.stringify(responses),
    };
    for (const name of FORBIDDEN) delete env[name];
    return main(["node"], { ...env, ...extra });
  };
  const calls = cli =>
    (fs.existsSync(logFile) ? fs.readFileSync(logFile, "utf8").trim().split("\n") : [])
      .map(line => JSON.parse(line))
      .filter(([name]) => name === cli)
      .map(([, ...args]) => args);

  it("producer submits one routed task and one bounded dispatch", async () => {
    await run("smoke-program", { work_queue_submit: STAGED, work_queue_dispatch_next: STAGED });
    const [submit, dispatch, ...rest] = calls("work-queue");
    expect(rest).toEqual([]);
    expect(submit[0]).toBe("work_queue_submit");
    const { nodes } = JSON.parse(submit[1]);
    expect(nodes).toHaveLength(1);
    const { payload, ...node } = nodes[0];
    expect(node).toEqual({ graph_id: "run:4242", node_key: "1", pool: "program-smoke", worker_profile: "smoke-program-worker" });
    expect(TASKS).toContainEqual(payload);
    expect(dispatch).toEqual(["work_queue_dispatch_next", '{"pool":"program-smoke","max_claims":1,"max_dispatches":1}']);
    expect(calls("safeoutputs")).toEqual([["--help"]]);
  });

  it.each([
    ["cube", 27],
    ["square", 9],
  ])("worker records the %s result and completes its Claim", async (task, result) => {
    await run("smoke-program-worker", { work_queue_read: claimFor({ task, value: 3, effect_contract: { kind: "none" } }) });
    expect(calls("safeoutputs").at(-1)).toEqual(["noop", JSON.stringify({ message: `Program smoke result: work=w_1 task=${task} value=3 result=${result}` })]);
    expect(calls("work-queue")).toEqual([
      ["work_queue_read", '{"limit":1}'],
      ["work_queue_claim_finish", '{"outcome":"completed"}'],
    ]);
  });

  it("worker fails a Claim with an invalid payload", async () => {
    await expect(run("smoke-program-worker", { work_queue_read: claimFor({ task: "cube", value: "3", effect_contract: { kind: "none" } }) })).rejects.toThrow("Program exited with code 1");
    expect(calls("work-queue")).toEqual([
      ["work_queue_read", '{"limit":1}'],
      ["work_queue_claim_finish", '{"outcome":"failed"}'],
    ]);
    expect(calls("safeoutputs").some(([tool]) => tool === "noop")).toBe(false);
  });

  it("worker does not finish its Claim when the noop fails", async () => {
    await expect(run("smoke-program-worker", { work_queue_read: claimFor(TASKS[1]), noop: { exit: 1 } })).rejects.toThrow("Program exited with code 1");
    expect(calls("work-queue").map(([tool]) => tool)).toEqual(["work_queue_read"]);
  });

  it("producer refuses an environment holding a gh-aw credential, even empty", async () => {
    await expect(run("smoke-program", { work_queue_submit: STAGED, work_queue_dispatch_next: STAGED }, { GH_AW_GITHUB_TOKEN: "" })).rejects.toThrow("Program exited with code 1");
    expect(calls("work-queue")).toEqual([]);
  });
});

const successfulJobs = { SMOKE_ACTIVATION_RESULT: "success", SMOKE_AGENT_RESULT: "success", SMOKE_SAFE_OUTPUTS_RESULT: "success" };
const JOB_RESULTS = Object.keys(successfulJobs);

describe("program smoke verifiers", () => {
  const verifyDispatch = verifier("smoke-program", "verify_smoke_dispatch");
  const receipt = (overrides = {}) => ({
    version: 4,
    success: true,
    receipts: [
      { status: "committed", commit_id: "q_1" },
      { status: "committed", dispatches: 1, launches: [{ dispatch_id: "d_1", state: "started" }] },
    ],
    ...overrides,
  });
  const dispatchEnv = value => ({ ...successfulJobs, SMOKE_DISPATCH_RECEIPT: JSON.stringify(value) });

  it("accepts one committed submit and one started launch", () => {
    expect(() => verifyDispatch(dispatchEnv(receipt()))).not.toThrow();
  });

  it.each(JOB_RESULTS.flatMap(variable => ["skipped", "failure", ""].map(result => [variable, result])))("dispatch verifier rejects %s=%j", (variable, result) => {
    expect(() => verifyDispatch({ ...dispatchEnv(receipt()), [variable]: result })).toThrow();
  });

  it.each([
    ["a failed launch", receipt({ receipts: [receipt().receipts[0], { status: "committed", dispatches: 1, launches: [{ dispatch_id: "d_1", state: "launch_failed" }] }] })],
    ["no dispatch", receipt({ receipts: [receipt().receipts[0], { status: "committed", dispatches: 0, launches: [] }] })],
    ["a blocked submit", receipt({ receipts: [{ status: "blocked" }, receipt().receipts[1]] })],
    ["one receipt", receipt({ receipts: [receipt().receipts[0]] })],
    ["an old receipt version", receipt({ version: 3 })],
  ])("dispatch verifier rejects %s", (_name, value) => {
    expect(() => verifyDispatch(dispatchEnv(value))).toThrow();
  });

  it("dispatch verifier rejects a missing receipt", () => {
    expect(() => verifyDispatch({ ...successfulJobs })).toThrow();
  });

  const verifyCompletion = verifier("smoke-program-worker", "verify_smoke_completion");

  it("completion verifier accepts only a committed completed Claim", () => {
    expect(() => verifyCompletion({ ...successfulJobs, SMOKE_QUEUE_OUTCOME: "completed" })).not.toThrow();
    for (const outcome of ["failed", ""]) expect(() => verifyCompletion({ ...successfulJobs, SMOKE_QUEUE_OUTCOME: outcome })).toThrow();
    for (const variable of JOB_RESULTS) {
      for (const result of ["skipped", "failure", ""]) expect(() => verifyCompletion({ ...successfulJobs, SMOKE_QUEUE_OUTCOME: "completed", [variable]: result })).toThrow();
    }
  });
});

describe("compiled program smoke workflows", () => {
  // The compiler adds its own run steps (GH_HOST) and keeps the block scalar's final newline.
  const verifierRunsMatch = (lock, workflow, job) => {
    for (const authored of readWorkflowFile(workflow).jobs[job].steps.filter(step => step.run)) {
      expect(lock.jobs[job].steps.find(step => step.name === authored.name)?.run.trimEnd()).toBe(authored.run.trimEnd());
    }
  };

  it("routes producer Work to the program worker in the program-smoke pool", () => {
    const lock = readWorkflowFile("smoke-program", true);
    const controls = lock.jobs.safe_outputs.steps.find(step => step.id === "work_queue_controls");
    const policy = compiledPolicy(controls.env);
    expect(policy.pools["program-smoke"]).toEqual({ concurrency: 3, per_account_limit: 0, max_attempts: 3 });
    expect(policy.workers).toContain("smoke-program-worker");
    verifierRunsMatch(lock, "smoke-program", "verify_smoke_dispatch");
  });

  it("always runs the worker verifier, without threat detection or a role check on its bot-dispatched runs", () => {
    const lock = readWorkflowFile("smoke-program-worker", true);
    expect(lock.jobs.verify_smoke_completion.if).toBe("always()");
    expect(lock.jobs.detection).toBeUndefined();
    // Workers are dispatched as github-actions[bot], which holds no repository role.
    expect(
      Object.values(lock.jobs)
        .flatMap(job => job.steps ?? [])
        .some(step => step.id === "check_membership")
    ).toBe(false);
    verifierRunsMatch(lock, "smoke-program-worker", "verify_smoke_completion");
  });
});
