import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const require = createRequire(import.meta.url);
const { workQueueCLI } = require("./work_queue_cli.cjs");
const { canonical } = require("./work_queue_codec.cjs");
const { ledgerText, repository, submit, work } = require("./work_queue_test_helpers.cjs");

async function withTempFile(contents, fn) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-cli-test-"));
  const filePath = path.join(dir, "fixture");
  fs.writeFileSync(filePath, contents, "utf8");
  try {
    return await fn(filePath);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

describe("workQueueCLI", () => {
  it("returns protocol constants", async () => {
    const constants = await workQueueCLI({ op: "constants" });
    expect(constants.version).toBe(5);
    expect(constants.default_branch).toBe("work-queue");
    expect(constants.file_name).toBe("work-queue.jsonl");
    expect(constants.operations_per_commit).toBe(256);
  });

  it("replays and renders a ledger fixture file", async () => {
    const a = work("a");
    const text = ledgerText(submit([], [a]));
    await withTempFile(text, async logPath => {
      const replayed = await workQueueCLI({ op: "replay", log_path: logPath });
      expect(replayed.head).toBeNull();
      expect(replayed.stats.work).toBe(1);
      expect(replayed.view.eligible.default).toEqual([a.work_id]);

      const rendered = await workQueueCLI({ op: "render_log", log_path: logPath, pool: "default" });
      expect(rendered.markdown).toContain("| Todo (1) |");
    });
  });

  it("replays a snapshot with pool and budgets and returns prediction", async () => {
    const a = work("a");
    const snap = canonical({
      version: 5,
      sha: null,
      transactionLog: ledgerText(submit([], [a])),
      origin: { role: "dispatcher", repository, workflow: ".github/workflows/dispatcher.lock.yml", run_id: "1", run_attempt: 1 },
      role: "dispatcher",
      worker: null,
    });
    await withTempFile(snap, async snapPath => {
      const res = await workQueueCLI({
        op: "snapshot",
        path: snapPath,
        pool: "default",
        max_claims: 4,
        max_dispatches: 2,
        concurrency: 4,
      });
      expect(res.envelope.role).toBe("dispatcher");
      expect(res.finish_intents).toEqual([]);
      expect(res.prediction).toBeDefined();
      expect(res.prediction.work_ids).toEqual([a.work_id]);
      expect(res.prediction.dispatches).toHaveLength(1);
    });
  });

  it("rejects unknown op and closed-record violations with request_invalid", async () => {
    await expect(workQueueCLI({ op: "unknown_op" })).rejects.toMatchObject({ code: "request_invalid" });
    await expect(workQueueCLI({ op: "replay", log_path: "/tmp/x", extra: 1 })).rejects.toMatchObject({
      code: "request_invalid",
      message: "request_invalid: runtime request has missing or unknown fields",
    });
    await expect(workQueueCLI({ op: "replay" })).rejects.toMatchObject({
      code: "request_invalid",
      message: "request_invalid: runtime request has missing or unknown fields",
    });
  });

  it("serializes max-depth valid Work payloads over stdio without hitting ledger depth limits", async () => {
    let nested = "leaf";
    for (let i = 0; i < 27; i++) nested = { a: nested };
    const w = work("deep", { payload: nested });
    await withTempFile(ledgerText(submit([], [w])), async logPath => {
      const stdout = execFileSync(process.execPath, [path.join(__dirname, "work_queue_cli.cjs")], {
        input: JSON.stringify({ op: "replay", log_path: logPath }),
        encoding: "utf8",
      });
      const reply = JSON.parse(stdout);
      expect(reply.error).toBeUndefined();
      expect(reply.result.stats.work).toBe(1);
      expect(reply.result.projection.works[w.work_id].payload).toEqual(nested);
    });
  });
});
