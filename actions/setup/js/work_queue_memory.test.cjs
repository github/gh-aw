// @ts-check
import { describe, it, expect, afterEach } from "vitest";
import { createRequire } from "module";
import { createHash } from "crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const req = createRequire(import.meta.url);
const { compileMemorySchema, validateMemoryValue, memorySnapshot, memoryPrepare, readMemoryHistory } = req("./work_queue_memory.cjs");
const { restoreMemory } = req("./work_queue_scripts.cjs");
const { LIMITS } = req("./work_queue_runtime_schema.cjs");

const dirs = [];
afterEach(() => {
  for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});
const { decodeStrict, canonicalGeneric } = req("./work_queue_codec.cjs");
const { goldenLines, expectGolden, oracleResult } = req("./work_queue_golden.test_helpers.cjs");

describe("memory value validation", () => {
  it("reproduces golden memoryViolation/cases", () => {
    const lines = goldenLines("memoryViolation", "cases").map(line => {
      const { schema, value } = decodeStrict(line);
      let error = null;
      try {
        validateMemoryValue(value, compileMemorySchema(schema));
      } catch (failure) {
        error = /** @type {Error} */ failure.message;
      }
      return canonicalGeneric({ error, schema, value });
    });
    expectGolden("memoryViolation", "cases", lines);
  });
});

const ASSIGNMENT = `{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{"task":"x"},"result_refs":[]}]}`;
const SCHEMA = `{"type":"object","properties":{"work_id":{"type":"string"},"notes":{"type":"array","items":{"type":"string","maxLength":5},"maxItems":2},"count":{"type":"integer","minimum":0,"maximum":10},"mode":{"type":"string","enum":["a","b"]}},"required":["notes"],"additionalProperties":false}`;
/** @param {string} pathText @param {string} [schema] @param {number} [max] */
const cfg = (pathText, schema = SCHEMA, max = 10) => `{"max_bytes":${max},"path":"${pathText}","schema":${schema}}`;
const DEFAULT = cfg("memory/state.json", SCHEMA, 1024);
const EMPTY = `{"type":"persist","memory":{"notes":[]}}`;

describe("prepareMemorySnapshot", () => {
  it("reproduces golden prepareMemorySnapshot/cases", () => {
    /** @type {Array<[string, string]>} */
    const cases = [
      [`{"type":"persist","claim_handle":"h1","memory":{"notes":["a"],"count":3,"mode":"a","work_id":"w1"}}`, DEFAULT],
      [`{"type":"persist","memory":{"notes":[],"work_id":"w2"}}`, DEFAULT],
      [`{"type":"persist","memory":{}}`, DEFAULT],
      [`{"type":"persist","memory":{"notes":[],"extra":1}}`, DEFAULT],
      [`{"type":"persist","memory":{"notes":["abcdef"]}}`, DEFAULT],
      [`{"type":"persist","memory":{"notes":["a","b","c"]}}`, DEFAULT],
      [`{"type":"persist","memory":{"notes":[],"count":-1}}`, DEFAULT],
      [`{"type":"persist","memory":{"notes":[],"count":11}}`, DEFAULT],
      [`{"type":"persist","memory":{"notes":[],"mode":"c"}}`, DEFAULT],
      [`{"type":"persist","memory":{"notes":"x"}}`, DEFAULT],
      [`{"type":"persist"}`, DEFAULT],
      [`{"type":"persist","memory":[]}`, DEFAULT],
      [`{"type":"persist","claim_handle":"h2","memory":{"notes":[]}}`, DEFAULT],
      [`{"type":"persist","memory":{"notes":["abcde","abcde"]}}`, cfg("m.json")],
      [EMPTY, cfg("/m.json")],
      [EMPTY, cfg(".GIT/m.json")],
      [EMPTY, cfg("a/./m.json")],
      [EMPTY, cfg("m.txt")],
      [EMPTY, cfg("m.json", SCHEMA, 0)],
      [EMPTY, `{"max_bytes":10,"path":"m.json","schema":${SCHEMA},"x":1}`],
      [`{"type":"persist","memory":{}}`, cfg("m.json", `{"type":"object","pattern":"x"}`)],
      [`{"type":"persist","memory":{}}`, cfg("m.json", `{"type":"date"}`)],
      [`{"type":"persist","memory":[]}`, cfg("m.json", `{"type":"array"}`)],
      [`{"type":"persist","memory":{}}`, cfg("m.json", `{"type":"object","enum":[]}`)],
      [`{"type":"persist","memory":{}}`, cfg("m.json", `{"type":"object","enum":["a","a"]}`)],
      [`{"type":"persist","memory":{}}`, cfg("m.json", `{"type":"object","required":["a","a"]}`)],
      [`{"type":"persist","memory":{}}`, cfg("m.json", `{"type":"object","minItems":-1}`)],
      [`{"type":"persist","memory":{}}`, cfg("m.json", `{"type":"object","description":1}`)],
      [`{"type":"persist","memory":{}}`, cfg("m.json", `{"type":"object","additionalProperties":"no"}`)],
    ];
    const lines = cases.map(([message, config]) => oracleResult(() => memorySnapshot({}, decodeStrict(message), decodeStrict(config), decodeStrict(ASSIGNMENT), true)));
    lines.push(oracleResult(() => memorySnapshot({}, decodeStrict(EMPTY), decodeStrict(DEFAULT), undefined, false)));
    expectGolden("prepareMemorySnapshot", "cases", lines);
  });

  // Go readMemoryAssignment: GH_AW_CLAIM_ASSIGNMENT names the compiler-produced original assignment.
  describe("memory.prepare reads the original assignment file", () => {
    const UNREADABLE = "Memory preparation requires a readable bounded regular original assignment file";
    /** @param {(file: string) => void} write */
    const prepareWith = write => {
      const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-memory-"));
      dirs.push(dir);
      const file = path.join(dir, "original-assignment.json");
      write(file);
      return memoryPrepare({ env: { GH_AW_CLAIM_ASSIGNMENT: file } }, { message: decodeStrict(EMPTY), config: decodeStrict(DEFAULT) });
    };

    it("prepares the snapshot of the file's Claim", () => {
      expect(prepareWith(file => fs.writeFileSync(file, ASSIGNMENT))).toEqual({ files: [{ path: "memory/state.json", content: '{"notes":[]}\n' }] });
    });

    it.each([
      ["absent", () => {}, UNREADABLE],
      ["a directory", (/** @type {string} */ file) => fs.mkdirSync(file), UNREADABLE],
      [
        "a symbolic link",
        (/** @type {string} */ file) => {
          fs.writeFileSync(`${file}.target`, ASSIGNMENT);
          fs.symlinkSync(`${file}.target`, file);
        },
        UNREADABLE,
      ],
      [
        "a hard link",
        (/** @type {string} */ file) => {
          fs.writeFileSync(`${file}.target`, ASSIGNMENT);
          fs.linkSync(`${file}.target`, file);
        },
        UNREADABLE,
      ],
      ["oversized", (/** @type {string} */ file) => fs.writeFileSync(file, ASSIGNMENT.padEnd(LIMITS.memoryAssignmentFileBytes + 1)), UNREADABLE],
      ["invalid UTF-8", (/** @type {string} */ file) => fs.writeFileSync(file, Buffer.from([0x7b, 0xff, 0x7d])), "request_invalid: original Claim assignment must be valid UTF-8"],
    ])("rejects a file that is %s", (_, write, text) => {
      expect(() => prepareWith(write)).toThrow(text);
    });
  });

  it.each([
    [".git/state.json", true],
    ["dir/.GIT/state.json", true],
    [".Git/state.json", true],
    [".gİt/state.json", false],
    ["memory/state.json", false],
  ])("path %s rejected=%s", (file, rejected) => {
    const run = () => memorySnapshot({}, decodeStrict(`{"type":"persist","memory":{"notes":[]}}`), decodeStrict(cfg(file, `{"type":"object"}`, 1024)), decodeStrict(ASSIGNMENT), true);
    rejected ? expect(run).toThrow("Memory requires a fixed relative JSON path") : expect(run().files[0].path).toBe(file);
  });
});

const BASE = "/repos/owner/repo";
/** @param {string} seed */
const id = seed => createHash("sha1").update(seed).digest("hex");

/** A client serving canned GET responses by path; unknown paths are 404. */
function memoryGitHub() {
  /** @type {Record<string, any>} */
  const responses = { [BASE]: { full_name: "owner/repo", id: 7 } };
  /** @type {Record<string, number>} */
  const statuses = {};
  const answer = (/** @type {string} */ url) => {
    const status = statuses[url] ?? (url in responses ? 200 : 404);
    if (status !== 200) throw Object.assign(new Error("HTTP"), { status, response: { status, data: { message: status === 404 ? "Not Found" : "failure" } } });
    return structuredClone(responses[url]);
  };
  const client = {
    request: async (/** @type {any} */ { url }) => ({ data: answer(url) }),
    paginate: async (/** @type {any} */ { url }) => answer(url),
    graphql: async () => ({}),
  };
  /** @param {string} name @param {Record<string, string>} files */
  const commit = (name, files) => {
    const tree = id(`tree-${name}`);
    const sha = id(`commit-${name}`);
    const entries = Object.entries(files).map(([path, content]) => {
      const blob = createHash("sha1")
        .update(`blob ${Buffer.byteLength(content)}\0${content}`)
        .digest("hex");
      responses[`${BASE}/git/blobs/${blob}`] = { sha: blob, encoding: "base64", size: Buffer.byteLength(content), content: Buffer.from(content).toString("base64") };
      return { path, mode: "100644", type: "blob", sha: blob, size: Buffer.byteLength(content) };
    });
    responses[`${BASE}/git/trees/${tree}?recursive=1`] = { sha: tree, truncated: false, tree: entries };
    responses[`${BASE}/git/commits/${sha}`] = { sha, tree: { sha: tree } };
    return sha;
  };
  return { responses, statuses, commit, runtime: { github: () => client } };
}

const OPTIONS = { repository: "owner/repo", repositoryId: "7", legacyRef: "heads/memory/legacy", legacyBase: "", snapshotPrefix: "heads/memory/claims/", file: "memory/state.json" };
const MATCHING = `${BASE}/git/matching-refs/${OPTIONS.snapshotPrefix}?per_page=100`;

describe("restoreMemory", () => {
  it.each([
    ["ref present", true, 0, "ref", ""],
    ["ref missing falls back to base", false, 0, "base", ""],
    ["ref read failure", false, 500, "", "failure"],
  ])("%s", async (_, present, status, want, message) => {
    const g = memoryGitHub();
    const commits = { ref: g.commit("ref", { "notes.json": `{"from":"ref"}`, "README.md": "ignored" }), base: g.commit("base", { "log.jsonl": '{"from":"base"}\n\n' }) };
    const refPath = `${BASE}/git/ref/${OPTIONS.legacyRef}`;
    if (present) g.responses[refPath] = { ref: `refs/${OPTIONS.legacyRef}`, object: { type: "commit", sha: commits.ref } };
    if (status) g.statuses[refPath] = status;
    g.responses[MATCHING] = [];
    const promise = readMemoryHistory(g.runtime, { ...OPTIONS, legacyBase: commits.base });
    if (message) return expect(promise).rejects.toThrow(message);
    const history = await promise;
    expect(history.legacy.ref).toBe(`refs/${OPTIONS.legacyRef}`);
    expect(history.legacy.commit).toBe(commits[/** @type {"ref" | "base"} */ want]);
    expect(history.legacy.files.map((/** @type {any} */ file) => file.path)).toEqual([want === "ref" ? "notes.json" : "log.jsonl"]);
    expect(history.snapshots).toEqual([]);
  });

  it("rejects a foreign legacy ref and repository identity", async () => {
    const g = memoryGitHub();
    g.responses[`${BASE}/git/ref/${OPTIONS.legacyRef}`] = { ref: "refs/heads/other", object: { type: "commit", sha: g.commit("x", {}) } };
    await expect(readMemoryHistory(g.runtime, OPTIONS)).rejects.toThrow("Legacy memory history has a foreign native ref");
    await expect(readMemoryHistory(g.runtime, { ...OPTIONS, repositoryId: "8" })).rejects.toThrow("Memory history repository identity differs");
  });

  const [A, B] = ["a".repeat(64), "b".repeat(64)];
  const prefix = `refs/${OPTIONS.snapshotPrefix}`;
  it.each([
    ["refs under prefix sorted", [prefix + B, prefix + A], [A, B], ""],
    ["foreign prefix", [`refs/heads/elsewhere/${A}`], [], "foreign, duplicated or malformed Claim snapshot ref"],
    ["malformed suffix", [`${prefix}short`], [], "foreign, duplicated or malformed Claim snapshot ref"],
    ["duplicate ref", [prefix + A, prefix + A], [], "foreign, duplicated or malformed Claim snapshot ref"],
  ])("snapshots: %s", async (_, refs, want, message) => {
    const g = memoryGitHub();
    const legacyBase = g.commit("base", {});
    const snapshot = g.commit("snapshot", { [OPTIONS.file]: `{"count":1}` });
    g.responses[MATCHING] = refs.map(ref => ({ ref, object: { type: "commit", sha: snapshot } }));
    const promise = readMemoryHistory(g.runtime, { ...OPTIONS, legacyBase });
    if (message) return expect(promise).rejects.toThrow(message);
    const history = await promise;
    expect(history.snapshots.map((/** @type {any} */ s) => [s.ref, s.commit, { ...s.memory }])).toEqual(want.map(suffix => [prefix + suffix, snapshot, { count: 1 }]));
  });

  /** A history whose legacy base holds notes.json and whose one snapshot holds the memory file. */
  function history() {
    const g = memoryGitHub();
    const legacyBase = g.commit("base", { "notes.json": `{"n":1}` });
    const snapshot = g.commit("snapshot", { [OPTIONS.file]: `{"count":1}` });
    g.responses[MATCHING] = [{ ref: `${prefix}${A}`, object: { type: "commit", sha: snapshot } }];
    const tree = g.responses[`${BASE}/git/trees/${id("tree-base")}?recursive=1`];
    const blob = g.responses[`${BASE}/git/blobs/${tree.tree[0].sha}`];
    return { g, legacyBase, snapshot, tree, blob };
  }

  /** Replaces the legacy file with raw bytes under their true blob identity. @param {ReturnType<typeof history>} h @param {Buffer} bytes */
  function rawLegacyFile(h, bytes) {
    const sha = createHash("sha1").update(`blob ${bytes.length}\0`).update(bytes).digest("hex");
    h.tree.tree[0] = { ...h.tree.tree[0], sha, size: bytes.length };
    h.g.responses[`${BASE}/git/blobs/${sha}`] = { sha, encoding: "base64", size: bytes.length, content: bytes.toString("base64") };
  }

  // The readback checks of Go restoreMemory (memory.go).
  it.each([
    ["a different native commit", (/** @type {any} */ h) => (h.g.responses[`${BASE}/git/commits/${h.legacyBase}`].sha = id("other")), "Memory history returned a different native commit"],
    ["a truncated tree", (/** @type {any} */ h) => (h.tree.truncated = true), "Memory history requires a complete bounded immutable tree"],
    ["a foreign tree", (/** @type {any} */ h) => (h.tree.sha = id("other")), "Memory history requires a complete bounded immutable tree"],
    ["a traversing path", (/** @type {any} */ h) => (h.tree.tree[0].path = "a/../notes.json"), "Memory history has a malformed or duplicate native path"],
    ["a .git path", (/** @type {any} */ h) => (h.tree.tree[0].path = ".git/notes.json"), "Memory history has a malformed or duplicate native path"],
    ["a duplicate path", (/** @type {any} */ h) => h.tree.tree.push(h.tree.tree[0]), "Memory history has a malformed or duplicate native path"],
    ["an inexact blob identity", (/** @type {any} */ h) => (h.tree.tree[0].sha = "HEAD"), "Memory history requires an exact native commit, tree or blob identity"],
    ["an oversized declared file", (/** @type {any} */ h) => (h.tree.tree[0].size = LIMITS.memoryHistoryFileBytes + 1), "Memory history file exceeds its protected byte limit"],
    ["a non-base64 readback", (/** @type {any} */ h) => (h.blob.encoding = "utf-8"), "Memory history has an invalid native blob readback"],
    ["a foreign blob readback", (/** @type {any} */ h) => (h.blob.sha = id("other")), "Memory history has an invalid native blob readback"],
    ["a short readback", (/** @type {any} */ h) => (h.blob.size += 1), "Memory history exceeds its complete readback byte bound"],
    ["non-canonical base64", (/** @type {any} */ h) => (h.blob.content = h.blob.content.replace(/=*$/, "")), "Memory history exceeds its complete readback byte bound"],
    ["altered bytes", (/** @type {any} */ h) => (h.blob.content = Buffer.from(`{"n":2}`).toString("base64")), "Memory history bytes differ from their immutable native blob identity"],
    ["malformed UTF-8", (/** @type {any} */ h) => rawLegacyFile(h, Buffer.from([0x7b, 0xff, 0x7d])), "Memory history must contain exact UTF-8 JSON"],
    ["a non-object snapshot", (/** @type {any} */ h) => (h.g.responses[MATCHING][0].object.sha = h.g.commit("array", { [OPTIONS.file]: "[]" })), "Claim memory snapshot must contain a JSON object"],
    [
      "too many snapshots",
      (/** @type {any} */ h) => (h.g.responses[MATCHING] = Array.from({ length: LIMITS.memorySnapshots + 1 }, (_, i) => ({ ref: `${prefix}${String(i).padStart(64, "0")}`, object: { type: "commit", sha: h.snapshot } }))),
      "Memory history requires at most 128 complete Claim snapshots; archive older history before continuing",
    ],
  ])("rejects %s", async (_, corrupt, text) => {
    const h = history();
    corrupt(h);
    await expect(readMemoryHistory(h.g.runtime, { ...OPTIONS, legacyBase: h.legacyBase })).rejects.toThrow(text);
  });

  it("restoreMemory reads the history and closes its runtime", async () => {
    const h = history();
    let closed = 0;
    const runtime = { ...h.g.runtime, close: () => closed++ };
    /** @type {any} */
    const restored = await restoreMemory({ ...OPTIONS, legacyBase: h.legacyBase }, runtime);
    expect(restored.legacy.files).toEqual([{ blob: h.tree.tree[0].sha, content: `{"n":1}`, path: "notes.json" }]);
    expect(restored.snapshots.map((/** @type {any} */ s) => s.ref)).toEqual([`${prefix}${A}`]);
    h.g.statuses[`${BASE}`] = 500;
    await expect(restoreMemory({ ...OPTIONS, legacyBase: h.legacyBase }, runtime)).rejects.toThrow("failure");
    expect(closed).toBe(2);
  });

  it("requires the memory file in every snapshot", async () => {
    const g = memoryGitHub();
    const legacyBase = g.commit("base", {});
    g.responses[MATCHING] = [{ ref: `${prefix}${"c".repeat(64)}`, object: { type: "commit", sha: g.commit("snapshot", { "other.json": "{}" }) } }];
    await expect(readMemoryHistory(g.runtime, { ...OPTIONS, legacyBase })).rejects.toThrow("Claim memory snapshot has no independently readable memory file");
  });
});
