// @ts-check
import { describe, expect, it } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { stagePlan, showSnapshot, replayQueue } = require("./work_queue_scripts.cjs");
const { createRuntime } = require("./work_queue_runtime.cjs");
const { serialize } = require("./work_queue_replay.cjs");
const { MemoryLedgerStore } = require("./work_queue_memory_store.test_helpers.cjs");
const ledger = require("./work_queue_ledger.test_helpers.cjs");

/** @param {(dir: string) => unknown} body */
function inTempDir(body) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-scripts-"));
  try {
    return body(dir);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

describe("work_queue_scripts", () => {
  it("stagePlan stages one submit intent and is idempotent", () =>
    inTempDir(dir => {
      const plan = path.join(dir, "plan.json");
      const intents = path.join(dir, "intents.jsonl");
      fs.writeFileSync(plan, '{"version":1,"nodes":[{"payload":{"n":1},"node_key":"a"}]}');
      const first = stagePlan(plan, { intents });
      expect(first.intent_id).toMatch(/^plan:[0-9a-f]{64}:submit$/);
      expect(stagePlan(plan, { intents })).toEqual(first);
      const lines = fs.readFileSync(intents, "utf8").trim().split("\n");
      expect(lines).toHaveLength(1);
      expect(JSON.parse(lines[0])).toMatchObject({ kind: "submit", version: 6, intent_id: first.intent_id });
    }));

  it("stagePlan rejects a malformed plan", () =>
    inTempDir(dir => {
      const plan = path.join(dir, "plan.json");
      fs.writeFileSync(plan, '{"version":2,"nodes":[]}');
      expect(() => stagePlan(plan, { intents: path.join(dir, "intents.jsonl") })).toThrow("work_queue_plan_invalid");
    }));

  it("showSnapshot prints the envelope and its replayed projection", () =>
    inTempDir(dir => {
      const log = ledger.testSubmit([], ledger.testWork("a"));
      const file = path.join(dir, "snapshot.json");
      fs.writeFileSync(file, JSON.stringify({ version: 6, sha: "a".repeat(40), transactionLog: serialize(log), origin: { role: "observer", repository: "owner/repo" }, role: "observer", worker: null }));
      const shown = showSnapshot(file);
      expect(shown).toMatchObject({ version: 6, sha: "a".repeat(40), role: "observer", worker: null, stats: { work: 1, available: 1 } });
      expect(Object.keys(shown.projection.works)).toEqual([log[0].operations[0].work_id]);
    }));

  it("replayQueue replays the head, or the ledger at a given commit", async () => {
    const store = new MemoryLedgerStore();
    const first = ledger.testSubmit([], ledger.testWork("a"));
    const second = ledger.testSubmit(first, ledger.testWork("b"));
    const sha = store.install(Buffer.from(serialize(first)));
    store.install(Buffer.from(serialize(second)));
    const env = { GITHUB_REPOSITORY: "owner/repo", GITHUB_SERVER_URL: "https://github.com", GITHUB_RUN_ID: "1", GITHUB_RUN_ATTEMPT: "1", GH_AW_WORK_QUEUE_TOKEN: "t" };
    const runtime = () => createRuntime({ core: { info() {}, warning() {} }, context: { payload: {} }, env, openStore: () => store });
    expect((await replayQueue({}, runtime())).stats.work).toBe(2);
    const atSHA = await replayQueue({ sha }, runtime());
    expect(atSHA.stats.work).toBe(1);
    expect(Object.keys(atSHA.projection.works)).toEqual([first[0].operations[0].work_id]);
  });
});
