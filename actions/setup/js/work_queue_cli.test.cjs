import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const require = createRequire(import.meta.url);
const { constants, replay, renderLog, snapshot } = require("./work_queue_cli.cjs");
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

describe("work_queue_cli exports", () => {
  it("returns protocol constants", async () => {
    const res = await constants();
    expect(res.version).toBe(6);
    expect(res.default_branch).toBe("work-queue");
    expect(res.file_name).toBe("work-queue.jsonl");
    expect(res.operations_per_commit).toBe(256);
  });

  it("replays and renders a ledger fixture file", async () => {
    const a = work("a");
    const text = ledgerText(submit([], [a]));
    await withTempFile(text, async logPath => {
      const replayed = await replay({ log_path: logPath });
      expect(replayed.head).toBeNull();
      expect(replayed.stats.work).toBe(1);
      expect(replayed.view.eligible.default).toEqual([a.work_id]);

      const rendered = await renderLog({ log_path: logPath, pool: "default" });
      expect(rendered.markdown).toContain("| Todo (1) |");
    });
  });

  it("replays a snapshot with pool and budgets and returns prediction", async () => {
    const a = work("a");
    const snap = canonical({
      version: 6,
      sha: null,
      transactionLog: ledgerText(submit([], [a])),
      origin: { role: "dispatcher", repository, workflow: ".github/workflows/dispatcher.lock.yml", run_id: "1", run_attempt: 1 },
      role: "dispatcher",
      worker: null,
    });
    await withTempFile(snap, async snapPath => {
      const res = await snapshot({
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
});
