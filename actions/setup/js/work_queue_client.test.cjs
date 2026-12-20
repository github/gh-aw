import { afterEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";
import { promisify } from "node:util";
import { EventEmitter } from "node:events";

const require = createRequire(import.meta.url);
const child = require("node:child_process");
const clientPath = require.resolve("./work_queue_client.cjs");

afterEach(() => {
  delete require.cache[clientPath];
  vi.restoreAllMocks();
  vi.unstubAllEnvs();
});

describe("Claim memory RPC transport", () => {
  function execute(failures, inputs, tree = { "orphan-memory-path": "memory.json" }) {
    vi.stubEnv("GH_AW_WORK_QUEUE_CLI", "gh-aw");
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_STAGED", "false");
    const message = { type: "persist_work_queue_memory", claim_handle: "h1" };
    const assignment = { dispatch_id: "d1", claims: [{ handle: "h1", claim_id: "c1", work_id: "w1" }] };
    vi.spyOn(child, "spawnSync").mockImplementation((_, args) => {
      const results = { "claim.artifact": { namespace: "test" }, "claim.normalize": { items: [{ ok: true, message }] }, "adapter.project": { projected: message } };
      return { status: 0, stdout: JSON.stringify({ ok: true, result: results[args[2]] }) };
    });
    const exec = vi.spyOn(child, "execFile");
    exec[promisify.custom] = (_, args) => {
      expect(args[2]).toBe("effect.execute");
      const failure = failures.shift();
      const pending = failure ? Promise.reject(failure) : Promise.resolve({ stdout: JSON.stringify({ ok: true, result: { result: { success: true }, effects: [] } }) });
      const stdin = new EventEmitter();
      stdin.end = input => inputs.push(input);
      return Object.assign(pending, { child: { stdin } });
    };
    delete require.cache[clientPath];
    const queue = require(clientPath);
    const adapter = { mode: "script", "effect-type": "git_tree", "target-repo": "owner/repo", "field-map": { files: "files" }, "git-tree": tree };
    const authorize = () => ({ authorized: true, claim_handle: "h1" });
    return queue.withClaimExecution({ assignment, claim_handle: "h1", authorize }, async () => {
      const handle = await queue.createClaimAdapterHandler({ adapter });
      return handle(message);
    });
  }

  it("resends the identical request after a broken pipe", async () => {
    const inputs = [];
    await expect(execute([{ signal: "SIGPIPE" }], inputs)).resolves.toEqual({ success: true });
    expect(inputs).toHaveLength(2);
    expect(inputs[1]).toBe(inputs[0]);
  });

  it("surfaces persistent SIGPIPE after three attempts", async () => {
    const inputs = [];
    await expect(execute(Array(3).fill({ signal: "SIGPIPE" }), inputs)).rejects.toThrow("signal SIGPIPE");
    expect(inputs).toHaveLength(3);
  });

  it("reports a timeout instead of retrying a killed child's SIGPIPE", async () => {
    const inputs = [];
    await expect(execute([{ signal: "SIGPIPE", killed: true }], inputs)).rejects.toThrow("effect.execute timed out after 120000 ms");
    expect(inputs).toHaveLength(1);
  });

  it("does not misreport a buffer limit as a timeout", async () => {
    const inputs = [];
    await expect(execute([{ killed: true, code: "ERR_CHILD_PROCESS_STDIO_MAXBUFFER", message: "stdout maxBuffer exceeded" }], inputs)).rejects.toThrow("stdout maxBuffer exceeded");
    expect(inputs).toHaveLength(1);
  });

  it("does not retry SIGPIPE for a non-memory git-tree adapter", async () => {
    const inputs = [];
    await expect(execute([{ signal: "SIGPIPE" }], inputs, { "base-revision": "a".repeat(40) })).rejects.toThrow("signal SIGPIPE");
    expect(inputs).toHaveLength(1);
  });

  it.each([
    ["SIGTERM", false],
    ["SIGPIPE", true],
  ])("does not replay %s with pull-request=%s", async (signal, pull) => {
    const inputs = [];
    await expect(execute([{ signal }], inputs, { "pull-request": pull })).rejects.toThrow(`signal ${signal}`);
    expect(inputs).toHaveLength(1);
  });
});
