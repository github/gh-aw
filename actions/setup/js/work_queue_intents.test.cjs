// @ts-check
import { describe, it, expect, beforeEach, afterEach } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const intents = require("./work_queue_intents.cjs");
const { validatePolicy } = require("./work_queue_runtime.cjs");
const { nodeId } = require("./work_queue_codec.cjs");
const { LIMITS } = require("./work_queue_schema.cjs");
const { LIMITS: RUNTIME_LIMITS } = require("./work_queue_runtime_schema.cjs");
const { expectGolden, oracleResult } = require("./work_queue_golden.test_helpers.cjs");

const POLICY = `{"version":6,"pending_limit":8,"issues":false,"effect_scope":"owner/repo","workers":["alpha","worker"],"pools":{"default":{"concurrency":2,"max_attempts":3},"timed":{"concurrency":1,"max_attempts":2,"deadline":60}}}`;

let dir = "";
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-intents-"));
});
afterEach(() => {
  fs.rmSync(dir, { recursive: true, force: true });
});

/**
 * fn on a fresh file holding content (absent when content is null).
 * @param {unknown} content
 * @param {(file: string) => unknown} fn
 */
function withFile(content, fn) {
  const file = path.join(fs.mkdtempSync(path.join(dir, "case-")), "work-queue.jsonl");
  if (typeof content === "string") {
    fs.writeFileSync(file, content);
  }
  return fn(file);
}

/**
 * Golden lines of compute over every JSON case text.
 * @param {string} family
 * @param {string[]} texts
 * @param {(input: any) => unknown} compute
 */
function expectCases(family, texts, compute) {
  expectGolden(
    family,
    "cases",
    texts.map(text => oracleResult(() => compute(JSON.parse(text)))),
    texts
  );
}

const nodes = (/** @type {string[]} */ ...values) => `{"policy":${POLICY},"parameters":{"nodes":[${values.join(",")}]}}`;
const submit = `{"version":6,"intent_id":"intent:a","kind":"submit","parameters":{"nodes":[{"payload":{"a":1}}]}}`;
const dispatch = `{"version":6,"intent_id":"intent:b","kind":"dispatch_next","parameters":{"pool":"default","max_claims":1,"max_dispatches":1},"claim_handle":"h"}`;
const contentCases = (/** @type {string[]} */ contents) => [`{"content":null}`, ...contents.map(content => `{"content":${JSON.stringify(content)}}`)];

describe("work_queue_intents goldens", () => {
  it("normalizeSubmitParameters", () => {
    const many = Array.from({ length: 257 }, (_, index) => `{"payload":{"n":${index}}}`);
    const blockers = Array.from({ length: LIMITS.predecessors + 1 }, (_, index) => `"b${index}"`);
    const cases = [
      nodes(`{"payload":{"task":"one"}}`),
      nodes(`{"payload":{"task":"one"},"graph_id":"g","node_key":"a","priority":1,"worker_profile":"worker"}`),
      nodes(`{"payload":{"task":"one"},"priority":null,"depends_on":null}`),
      nodes(`{"payload":{"task":"one"},"subject":null,"tracker":null,"replacement_of":null}`),
      nodes(`{"payload":{"task":"one"},"pool":"timed"}`),
      nodes(`{"payload":{"task":"one"},"pool":"missing"}`),
      nodes(`{"payload":{"task":"one"},"worker_profile":"stranger"}`),
      nodes(`{"payload":{"task":"one"},"graph_id":"g","node_key":"a","work_id":"wrong"}`),
      nodes(`{"payload":{"task":"one"},"graph_id":"g","node_key":"a","work_id":"${nodeId("g", "a")}"}`),
      nodes(`{"payload":[1]}`),
      nodes(`{"task":"one"}`),
      nodes(`{"payload":{},"extra":true}`),
      nodes(`{"payload":{},"graph_id":7}`),
      nodes(`{"payload":{},"node_key":""}`),
      nodes(`{"payload":{},"depends_on":[{"kind":"work","work_id":"w"}],"subject":{"kind":"issue"}}`),
      nodes(`{"payload":{"a":1}}`, `{"payload":{"b":2},"node_key":"b"}`),
      nodes(),
      nodes(...many),
      `{"policy":${POLICY},"parameters":{"nodes":{}}}`,
      `{"policy":${POLICY},"parameters":{"nodes":[],"extra":1}}`,
      `{"policy":${POLICY},"parameters":[]}`,
      `{"policy":${POLICY},"parameters":null}`,
      nodes(`{"payload":{"task":"one"},"blocked_by":["w1","w2"]}`),
      nodes(`{"payload":{},"depends_on":[{"kind":"work","work_id":"w"}],"blocked_by":["x"]}`),
      nodes(`{"payload":{"task":"one"},"blocked_by":null}`),
      nodes(`{"payload":{"task":"one"},"blocked_by":[]}`),
      nodes(`{"payload":{},"blocked_by":"w1"}`),
      nodes(`{"payload":{},"blocked_by":[7]}`),
      nodes(`{"payload":{},"blocked_by":[""]}`),
      nodes(`{"payload":{},"blocked_by":[${blockers.join(",")}]}`),
      nodes(`{"payload":{},"depends_on":{},"blocked_by":["x"]}`),
    ];
    expectCases("normalizeSubmitParameters", cases, input => intents.normalizeSubmitParameters(input.parameters, validatePolicy(input.policy)));
  });

  it("normalizeDispatchParameters", () => {
    const cases = [
      `{"parameters":{"pool":"default","max_claims":2,"max_dispatches":1}}`,
      `{"parameters":{"pool":"default","max_claims":256,"max_dispatches":256}}`,
      `{"parameters":{"pool":"default","max_claims":0,"max_dispatches":1}}`,
      `{"parameters":{"pool":"default","max_claims":257,"max_dispatches":1}}`,
      `{"parameters":{"pool":"default","max_claims":"2","max_dispatches":1}}`,
      `{"parameters":{"pool":"","max_claims":1,"max_dispatches":1}}`,
      `{"parameters":{"pool":3,"max_claims":1,"max_dispatches":1}}`,
      `{"parameters":{"pool":"default","max_claims":1}}`,
      `{"parameters":{"pool":"default","max_claims":1,"max_dispatches":1,"concurrency":2}}`,
      `{"parameters":[]}`,
      `{"parameters":"default"}`,
    ];
    expectCases("normalizeDispatchParameters", cases, input => intents.normalizeDispatchParameters(input.parameters));
  });

  it("readIntents", () => {
    const contents = [
      "",
      "\n \n",
      submit,
      `${submit}\n${dispatch}\n`,
      `${submit}\r\n${submit}\n`,
      `${submit}\n${submit.replace(`"a":1`, `"a":2`)}\n${submit}`,
      `{not json\n${dispatch}`,
      submit.replace(`"version":6`, `"version":5`),
      submit.replace(`"version":6`, `"version":6.0`),
      submit.replace(`"submit"`, `"cancel"`),
      dispatch.replace(`"claim_handle":"h"`, `"claim_handle":""`),
      submit.replace(`"intent_id":"intent:a",`, ""),
      submit.replace(`"kind"`, `"extra":1,"kind"`),
      `[1,2]`,
      `"text"`,
      `{"intent_id":"x"}\n{"intent_id":"x"}`,
      `${dispatch}\n`.repeat(257),
    ];
    expectCases("readIntents", contentCases(contents), input => withFile(input.content, file => intents.readStagedIntentBatch(file)));
  });

  it("readFinishIntents", () => {
    const completed = `{"version":6,"claim_handle":"h1","outcome":"completed"}`;
    const contents = [
      "",
      completed,
      `${completed}\n${completed}\n`,
      `${completed}\n{"version":6,"claim_handle":"h2","outcome":"failed"}`,
      `${completed}\n{"version":6,"claim_handle":"h1","outcome":"failed"}`,
      `{"version":6,"claim_handle":"h1","outcome":"done"}`,
      `{"version":5,"claim_handle":"h1","outcome":"failed"}`,
      `{"version":6,"claim_handle":"","outcome":"failed"}`,
      `{"version":6,"claim_handle":"h1","outcome":"failed","extra":1}`,
      "not json",
      `${completed}\n`.repeat(257),
    ];
    expectCases("readFinishIntents", contentCases(contents), input => withFile(input.content, file => intents.readFinishIntents(file).map((/** @type {any} */ intent) => [intent.claim_handle, intent.outcome])));
  });

  it("stagePlanIntents", () => {
    const plan = `{"version":1,"nodes":[{"payload":{"task":"a"},"node_key":"a"},{"payload":{"task":"b"},"node_key":"b","depends_on":[{"kind":"work","work_id":"w"}]}]}`;
    const id = intents.planSubmitIntentID({ nodes: JSON.parse(plan).nodes });
    const staged = `{"intent_id":"${id}","kind":"submit","parameters":{"nodes":[{"node_key":"a","payload":{"task":"a"}},{"depends_on":[{"kind":"work","work_id":"w"}],"node_key":"b","payload":{"task":"b"}}]},"version":6}\n`;
    const cases = [
      `{"existing":null,"plan":${plan}}`,
      `{"existing":${JSON.stringify(staged)},"plan":${plan}}`,
      `{"existing":${JSON.stringify(`${submit}\n`)},"plan":${plan}}`,
      `{"existing":${JSON.stringify(`${staged}${submit}\n`)},"plan":${plan}}`,
      `{"existing":${JSON.stringify("garbage\n")},"plan":${plan}}`,
      `{"existing":null,"plan":{"version":2,"nodes":[{"payload":{}}]}}`,
      `{"existing":null,"plan":{"version":1,"nodes":[]}}`,
      `{"existing":null,"plan":{"version":1,"nodes":[{"payload":{},"pool":""}]}}`,
      `{"existing":null,"plan":{"version":1,"nodes":[{"task":"x"}]}}`,
      `{"existing":null,"plan":null}`,
    ];
    expectCases("stagePlanIntents", cases, input =>
      withFile(input.existing, file => {
        const staged = intents.stagePlanIntents(file, input.plan);
        return { intents: staged, file: fs.readFileSync(file, "utf8") };
      })
    );
  });
});

describe("work_queue_intents staging", () => {
  it("stages a plan file once and reports its intent ID", () => {
    const plan = path.join(dir, "plan.json");
    fs.writeFileSync(plan, `{"version":1,"nodes":[{"payload":{"n":1},"node_key":"a"}]}`);
    const env = { RUNNER_TEMP: dir };
    const first = intents.stagePlanFile(plan, { env });
    expect(intents.stagePlanFile(plan, { env })).toEqual(first);
    const lines = fs.readFileSync(intents.controlIntentPath(env), "utf8").trim().split("\n");
    expect(lines).toHaveLength(1);
    expect(JSON.parse(lines[0])).toMatchObject({ intent_id: first.intent_id, kind: "submit", version: 6 });
  });

  it("stages Claim outcomes idempotently and rejects a conflicting outcome", () => {
    const file = path.join(dir, "finish.jsonl");
    expect(intents.stageFinishIntent(file, "h1", "completed")).toBe(true);
    expect(intents.stageFinishIntent(file, "h1", "completed")).toBe(false);
    expect(() => intents.stageFinishIntent(file, "h1", "failed")).toThrow("work_queue_finish_conflict");
    expect(() => intents.stageFinishIntent(file, "h2", "done")).toThrow("outcome must be completed or failed");
    expect(fs.readFileSync(file, "utf8")).toBe(`{"claim_handle":"h1","outcome":"completed","version":6}\n`);
  });

  it("rejects staging past the intent bound", () => {
    const file = path.join(dir, "intents.jsonl");
    fs.writeFileSync(file, Array.from({ length: 256 }, (_, index) => submit.replace("intent:a", `intent:${index}`)).join("\n"));
    expect(() => intents.stageIntent(file, JSON.parse(dispatch))).toThrow("work_queue_intent_limit");
  });

  it.each([
    ["is not valid UTF-8", (/** @type {string} */ file) => fs.writeFileSync(file, Buffer.from([0x7b, 0xff, 0x7d, 0x0a])), "work_queue_intent_transport_invalid"],
    ["is a directory", (/** @type {string} */ file) => fs.mkdirSync(file), "work_queue_intent_limit"],
    ["exceeds the byte bound", (/** @type {string} */ file) => fs.writeFileSync(file, " ".repeat(RUNTIME_LIMITS.intentBytes + 1)), "work_queue_intent_limit"],
  ])("rejects staging onto a file that %s", (_, prepare, message) => {
    const file = path.join(dir, "intents.jsonl");
    prepare(file);
    expect(() => intents.stageIntent(file, JSON.parse(dispatch))).toThrow(message);
  });
});

describe("work_queue_intents collection", () => {
  /** @returns {{core: {error: (message: string) => void}, errors: string[]}} */
  const runtime = () => {
    /** @type {string[]} */
    const errors = [];
    return { core: { error: message => errors.push(message) }, errors };
  };

  it("copies present staged files and skips absent ones", () => {
    const source = path.join(dir, "source");
    const output = path.join(dir, "output");
    fs.mkdirSync(source);
    fs.writeFileSync(path.join(source, "work-queue.intents.jsonl"), `${submit}\n`);
    const host = runtime();
    expect(intents.collectIntents(host, source, output)).toEqual([{ filename: "work-queue.intents.jsonl", bytes: submit.length + 1, status: "collected" }]);
    expect(fs.readFileSync(path.join(output, "work-queue.intents.jsonl"), "utf8")).toBe(`${submit}\n`);
    expect(fs.statSync(path.join(output, "work-queue.intents.jsonl")).mode & 0o777).toBe(0o600);
    expect(host.errors).toEqual([]);
  });

  it("rejects a symbolic link and an oversized file", () => {
    const source = path.join(dir, "source");
    const output = path.join(dir, "output");
    fs.mkdirSync(source);
    fs.writeFileSync(path.join(dir, "target"), submit);
    fs.symlinkSync(path.join(dir, "target"), path.join(source, "work-queue.intents.jsonl"));
    fs.writeFileSync(path.join(source, "work-queue.finish.jsonl"), "{}\n".repeat(257));
    const host = runtime();
    expect(intents.collectIntents(host, source, output)).toEqual([
      { filename: "work-queue.intents.jsonl", status: "rejected" },
      { filename: "work-queue.finish.jsonl", status: "rejected" },
    ]);
    expect(host.errors).toEqual(["Work queue intent collection rejected work-queue.intents.jsonl", "Work queue intent collection rejected work-queue.finish.jsonl"]);
  });

  it("fails the collect step when a staged file is rejected", async () => {
    const env = { RUNNER_TEMP: path.join(dir, "runner") };
    fs.mkdirSync(path.join(intents.stagedIntentPath(env, ""), "work-queue.intents.jsonl"), { recursive: true });
    const host = runtime();
    expect(await intents.runCollectIntentsStep({ ...host, env })).toBe(1);
    expect(host.errors).toEqual(["Work queue intent collection rejected work-queue.intents.jsonl"]);
  });

  it("requires RUNNER_TEMP", async () => {
    await expect(intents.runCollectIntentsStep({ ...runtime(), env: {} })).rejects.toThrow("work_queue_collection_runner_temp_missing");
  });
});
