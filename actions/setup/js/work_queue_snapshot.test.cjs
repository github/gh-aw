// @ts-check
import { describe, expect, it } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { replay, serialize } = require("./work_queue_replay.cjs");
const { assignmentForDispatch } = require("./work_queue_selection.cjs");
const { expectGolden, oracleResult } = require("./work_queue_golden.test_helpers.cjs");
const ledger = require("./work_queue_ledger.test_helpers.cjs");
const { parseSnapshotEnvelope, loadActivationSnapshot, serializeLedger } = require("./work_queue_snapshot.cjs");

/** The lifecycle fixture of differential_lifecycle_test.go: d[0] bound to run 500. */
function lifecycleFixture() {
  let log = ledger.testSubmit([], ...["a", "b", "c", "d"].map(key => ledger.testWork(key)));
  const next = ledger.testDispatchNext(log, ledger.testDispatchParameters());
  const [d0, d1, d2] = next.decision.dispatches;
  log = ledger.testLaunch(next.log, d0, "500");
  log = ledger.testLaunch(log, d1, "501");
  log = ledger.testLaunch(log, d2, "502");
  log = ledger.testBind(log, d0, ledger.testWorker("500", 1));
  return { log, ledger: serialize(log), state: replay(log), dispatches: next.decision.dispatches };
}

describe("work_queue_snapshot", () => {
  it("parses snapshot envelopes as Go does (golden parseSnapshotEnvelope)", () => {
    const fixture = lifecycleFixture();
    const assignment = assignmentForDispatch(fixture.state, fixture.dispatches[0]);
    const worker = () => JSON.parse(JSON.stringify(assignment));
    /** @param {(record: Record<string, any>) => void} [mutate] */
    const envelope = mutate => {
      /** @type {Record<string, any>} */
      const record = { version: 6, sha: "a".repeat(40), transactionLog: fixture.ledger, origin: { role: "worker", repository: "owner/repo" }, role: "worker", worker: worker() };
      mutate?.(record);
      return JSON.stringify(record);
    };
    /** @type {Record<string, string>} */
    const cases = {
      worker: envelope(),
      observer: envelope(r => Object.assign(r, { role: "observer", worker: null })),
      "settled worker": envelope(r => (r.worker = null)),
      "empty ledger": envelope(r => Object.assign(r, { sha: null, transactionLog: "", role: "dispatcher", worker: null })),
      visible: envelope(r => (r.visible_work_ids = ["w1", "w2"])),
      "visible empty": envelope(r => (r.visible_work_ids = [])),
      "visible invalid": envelope(r => (r.visible_work_ids = ["w1", 2])),
      "visible not array": envelope(r => (r.visible_work_ids = "w1")),
      "version 5": envelope(r => (r.version = 5)),
      "sha number": envelope(r => (r.sha = 1)),
      "log null": envelope(r => (r.transactionLog = null)),
      "origin array": envelope(r => (r.origin = [])),
      "role invalid": envelope(r => (r.role = "producer")),
      "observer with worker": envelope(r => (r.role = "observer")),
      "unknown field": envelope(r => (r.extra = true)),
      "missing worker": envelope(r => delete r.worker),
      "worker two claims": envelope(r => r.worker.claims.push(r.worker.claims[0])),
      "not json": "{",
      array: "[]",
    };
    const labels = Object.keys(cases).sort();
    expectGolden(
      "parseSnapshotEnvelope",
      "cases",
      labels.map(label => oracleResult(() => parseSnapshotEnvelope(cases[label]))),
      labels
    );
  });

  it("loads the activation snapshot and checks the declared role", () => {
    const fixture = lifecycleFixture();
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-snapshot-"));
    try {
      const file = path.join(dir, "snapshot.json");
      fs.writeFileSync(file, JSON.stringify({ version: 6, sha: null, transactionLog: serializeLedger(fixture.state), origin: { role: "observer", repository: "owner/repo" }, role: "observer", worker: null }));
      const { envelope, projection } = loadActivationSnapshot({ GH_AW_WORK_QUEUE_SNAPSHOT: file });
      expect(envelope.role).toBe("observer");
      expect(serializeLedger(projection)).toBe(fixture.ledger);
      expect(() => loadActivationSnapshot({ GH_AW_WORK_QUEUE_ROLE: "worker" }, file)).toThrow("work_queue_runtime_role_conflict");
      fs.mkdirSync(path.join(dir, "directory"));
      expect(() => loadActivationSnapshot({}, path.join(dir, "directory"))).toThrow("work queue snapshot exceeds its bounded input limit");
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});

// Go readVisibleWorkIDs (snapshot_write.go): --visible-work-ids-file on the observer snapshot of S6.
describe("work_queue_snapshot visible Work IDs", () => {
  const { runScenario } = require("./work_queue_scenario.test_helpers.cjs");
  const fixture = JSON.parse(fs.readFileSync(path.join(__dirname, "..", "..", "..", "specs", "work-queue", "fixtures", "scenarios", "S6.json"), "utf8"));
  const observer = fixture.scenario.steps[2];

  /** @param {string | null} content the visibility file, null for absent */
  async function observerSnapshot(content) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-visible-"));
    try {
      const file = path.join(dir, "visible.json");
      if (content !== null) fs.writeFileSync(file, content);
      const [report] = await runScenario({ ...fixture, scenario: { ...fixture.scenario, steps: [{ ...observer, args: ["--visible-work-ids-file", file] }] } });
      return JSON.parse(report);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  }

  it("records the visible Work IDs in the snapshot", async () => {
    const report = await observerSnapshot(`["w1","w2"]`);
    expect(report.exit).toBe(0);
    expect(JSON.parse(report.files["observer.snapshot.json"]).visible_work_ids).toEqual(["w1", "w2"]);
  });

  it.each([
    ["not JSON", "{"],
    ["null", "null"],
    ["not strings", "[1]"],
    ["an object", "{}"],
    ["absent", null],
  ])("fails without writing a snapshot when the file is %s", async (_, content) => {
    const report = await observerSnapshot(content);
    expect(report.exit).toBe(1);
    expect(report.files["observer.snapshot.json"]).toBeUndefined();
  });
});
