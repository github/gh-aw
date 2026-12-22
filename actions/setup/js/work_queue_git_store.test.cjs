// @ts-check
import { describe, it, expect, afterEach, vi } from "vitest";
import { createRequire } from "module";
import { execFileSync, spawn } from "child_process";
import { existsSync, mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "fs";
import { tmpdir } from "os";
import path from "path";

const req = createRequire(import.meta.url);
const { createGitStore, createGitStorePool } = req("./work_queue_git_store.cjs");
const { openQueue } = req("./work_queue.cjs");
const { DEFAULT_BRANCH } = req("./work_queue_schema.cjs");
const { replayLedger } = req("./work_queue_replay.cjs");

// Ports pkg/workqueue/branch_git_test.go against a local bare repository.

const REPOSITORY = "octo/queue";
const producer = { role: "producer", repository: REPOSITORY };
const reconciler = { role: "reconciler", repository: REPOSITORY, workflow: ".github/workflows/maintenance.lock.yml", run_id: "7", run_attempt: 1 };

/** @type {string[]} */
const cleanup = [];
/** @type {Array<{close(): void}>} */
const stores = [];

afterEach(() => {
  vi.restoreAllMocks();
  for (const store of stores.splice(0)) {
    store.close();
  }
  for (const dir of cleanup.splice(0)) {
    rmSync(dir, { recursive: true, force: true });
  }
});

/**
 * @param {string} dir
 * @param {string} input
 * @param {...string} args
 * @returns {string}
 */
function gitRun(dir, input, ...args) {
  const env = { ...process.env, GIT_AUTHOR_NAME: "test", GIT_AUTHOR_EMAIL: "test@example.com", GIT_COMMITTER_NAME: "test", GIT_COMMITTER_EMAIL: "test@example.com" };
  return execFileSync("git", [...(dir ? ["--git-dir", dir] : []), ...args], { env, input })
    .toString("utf8")
    .trim();
}

/** A bare repository whose default branch main holds one commit. */
function gitRemote() {
  const root = mkdtempSync(path.join(tmpdir(), "wq-git-store-"));
  cleanup.push(root);
  const dir = path.join(root, "remote.git");
  gitRun("", "", "init", "--bare", "--quiet", dir);
  const commit = gitRun(dir, "init\n", "commit-tree", gitRun(dir, "", "mktree"));
  gitRun(dir, "", "update-ref", "refs/heads/main", commit);
  gitRun(dir, "", "symbolic-ref", "HEAD", "refs/heads/main");
  return { remote: dir, main: commit };
}

/**
 * A pre-receive hook that runs script once.
 * @param {string} remote
 * @param {string} script
 */
function gitHook(remote, script) {
  const file = path.join(remote, "hooks", "pre-receive");
  mkdirSync(path.dirname(file), { recursive: true });
  rmSync(`${file}.done`, { force: true });
  writeFileSync(file, `#!/bin/sh\nmarker="$0.done"\n[ -e "$marker" ] && exit 0\ntouch "$marker"\n${script}`, { mode: 0o755 });
}

/** @param {string} remote */
function storeOf(remote) {
  const store = createGitStore({ remote: REPOSITORY, branch: DEFAULT_BRANCH, host: "github.com", token: "test-token", remoteURL: remote });
  stores.push(store);
  return store;
}

/**
 * @param {string} remote
 * @param {string[]} [lines]
 */
function queueOf(remote, lines) {
  return openQueue({ store: storeOf(remote), repository: REPOSITORY, actor: producer, now: () => 1000, info: lines ? line => lines.push(line) : undefined });
}

/** @param {string} key */
const work = key => ({ payload: { task: key }, graph_id: "graph", node_key: key, pool: "default", worker_profile: "worker", priority: 1 });

describe("work_queue_git_store", () => {
  it("isolates active leases and different credentials", () => {
    const pool = createGitStorePool();
    stores.push(pool);
    const options = { remote: REPOSITORY, branch: DEFAULT_BRANCH, host: "github.com", token: "test-token" };
    const first = pool.openStore(options);
    const concurrent = pool.openStore(options);
    expect(concurrent.head).not.toBe(first.head);
    first.close();
    expect(pool.openStore({ ...options, token: "other-token" }).head).not.toBe(first.head);
    expect(pool.openStore(options).head).toBe(first.head);
  });

  it("rechecks access on each lease but fetches and verifies only changed heads", async () => {
    const { remote } = gitRemote();
    const writer = queueOf(remote);
    await writer.submitWork(work("a"));
    const pool = createGitStorePool();
    stores.push(pool);
    const options = { remote: REPOSITORY, branch: DEFAULT_BRANCH, host: "github.com", token: "test-token", remoteURL: remote };
    const initCommands = vi.spyOn(req("node:child_process"), "execFileSync");
    const commands = vi.spyOn(req("node:child_process"), "spawn");
    async function read() {
      const store = pool.openStore(options);
      try {
        return await openQueue({ store, repository: REPOSITORY, actor: producer }).read();
      } finally {
        store.close();
      }
    }
    const first = await read();
    expect((await read()).head).toBe(first.head);
    const args = initCommands.mock.calls[0][1];
    const dir = args[args.indexOf("--git-dir") + 1];
    const count = name => commands.mock.calls.filter(([, args]) => args.includes(name)).length;
    expect(count("ls-remote")).toBe(2);
    expect(count("fetch")).toBe(1);
    expect(count("fsck")).toBe(1);
    await writer.submitWork(work("b"));
    commands.mockClear();
    expect((await read()).state.transactions).toHaveLength(2);
    expect(count("fetch")).toBe(1);
    expect(count("fsck")).toBe(1);
    expect(existsSync(dir)).toBe(true);
    pool.close();
    expect(existsSync(dir)).toBe(false);
  });

  it("transfers only the snapshot on a cold read and verifies history separately", async () => {
    const { remote } = gitRemote();
    const first = await queueOf(remote).submitWork(work("a"));
    const ref = `refs/heads/${DEFAULT_BRANCH}`;
    const commits = Array.from({ length: 5000 }, (_, i) => `commit ${ref}\ncommitter test <test@example.com> ${1000000000 + i} +0000\ndata 1\nx\n${i ? "" : `from ${first.head}\n`}\n`);
    gitRun(remote, commits.join(""), "fast-import", "--quiet");

    const init = vi.spyOn(req("node:child_process"), "execFileSync");
    const queue = queueOf(remote);
    const args = init.mock.calls[0][1];
    const dir = args[args.indexOf("--git-dir") + 1];
    const snapshot = await queue.read();
    expect(snapshot.head).toBe(gitRun(remote, "", "rev-parse", ref));
    // Count stored objects, not just commits visible above a shallow boundary.
    expect(gitRun(dir, "", "cat-file", "--batch-all-objects", "--batch-check=%(objecttype)").split("\n").sort()).toEqual(["blob", "commit", "tree"]);
    const historical = await queue.queueStore.readAt(first.head);
    expect(replayLedger(historical.data)).toEqual(snapshot.state);
    const next = await queue.submitWork(work("b"));
    expect(gitRun(remote, "", "rev-parse", `${next.head}^`)).toBe(snapshot.head);
    expect(gitRun(remote, "", "rev-list", "--count", ref)).toBe("5002");
  }, 30000);

  it("reads the advertised commit across a race and rejects an old head after a rewrite", async () => {
    const { remote } = gitRemote();
    const first = await queueOf(remote).submitWork(work("a"));
    const store = storeOf(remote);
    const pinned = await store.head();
    await queueOf(remote).submitWork(work("b"));
    expect(replayLedger((await store.read(pinned)).data).transactions).toHaveLength(1);
    const ref = `refs/heads/${DEFAULT_BRANCH}`;
    gitRun(remote, "", "update-ref", "-d", ref);
    await queueOf(remote).submitWork(work("c"));
    const queue = openQueue({ store, repository: REPOSITORY, actor: producer });
    await expect(queue.queueStore.readAt(first.head)).rejects.toMatchObject({ code: "ledger_invalid" });
    expect((await queue.read()).head).toBe(gitRun(remote, "", "rev-parse", ref));
  });

  it("allows a complete snapshot but rejects a shallow historical source", async () => {
    const { remote } = gitRemote();
    await queueOf(remote).submitWork(work("a"));
    const second = await queueOf(remote).submitWork(work("b"));
    writeFileSync(path.join(remote, "shallow"), `${second.head}\n`);
    const queue = queueOf(remote);
    expect((await queue.read()).state.transactions).toHaveLength(2);
    await expect(queue.queueStore.readAt(second.head)).rejects.toMatchObject({ code: expect.stringMatching(/^(git_transport_failed|checkpoint_invalid)$/) });
  });

  it("publishes and reads the ledger", async () => {
    const { remote } = gitRemote();
    /** @type {string[]} */
    const lines = [];
    const queue = queueOf(remote, lines);
    expect((await queue.read()).head).toBe("");

    const published = await queue.submitWork(work("a"));
    expect(published.committed).toBe(true);
    expect(published.head).toBe(gitRun(remote, "", "rev-parse", `refs/heads/${DEFAULT_BRANCH}`));
    expect(gitRun(remote, "", "log", "-1", "--format=%B", published.head)).toBe("work queue: submit");
    expect(gitRun(remote, "", "log", "-1", "--format=%an <%ae>", published.head)).toBe("github-actions[bot] <41898282+github-actions[bot]@users.noreply.github.com>");
    expect(lines).toEqual(["Work queue: committed submit (1 operations)"]);

    const second = await queue.submitWork(work("b"));
    expect(gitRun(remote, "", "rev-parse", `${second.head}^`)).toBe(published.head);

    const snapshot = await queueOf(remote).read();
    expect(snapshot.head).toBe(second.head);
    expect(snapshot.state.transactions).toHaveLength(2);
    const at = await queueOf(remote).queueStore.readAt(published.head);
    expect(replayLedger(at.data).transactions).toHaveLength(1);
    await expect(queueOf(remote).queueStore.readAt("f".repeat(40))).rejects.toMatchObject({ code: "ledger_invalid" });
  });

  it("requires a readable default branch before treating the queue as absent", async () => {
    const { remote } = gitRemote();
    gitRun(remote, "", "symbolic-ref", "HEAD", "refs/heads/missing");
    await expect(queueOf(remote).read()).rejects.toMatchObject({ code: "repository_unavailable" });
  });

  it("replans after a lost compare-and-swap", async () => {
    const { remote } = gitRemote();
    await queueOf(remote).submitWork(work("a"));
    const store = storeOf(remote);
    let writes = 0;
    const racing = {
      ...store,
      /** @type {typeof store.write} */
      write: async (parent, baseTree, content, message) => {
        writes++;
        if (writes === 1) {
          // A concurrent writer moves the head after this attempt read it.
          await queueOf(remote).submitWork(work("c"));
        }
        return store.write(parent, baseTree, content, message);
      },
    };
    const published = await openQueue({ store: racing, repository: REPOSITORY, actor: producer, now: () => 1000 }).submitWork(work("b"));
    expect(writes).toBe(2);
    expect(published).toMatchObject({ committed: true, recovered: false });
    expect((await queueOf(remote).read()).state.transactions).toHaveLength(3);
  });

  it("rejects a lost lease as publication_conflict", async () => {
    const { remote } = gitRemote();
    const store = storeOf(remote);
    const first = await queueOf(remote).submitWork(work("a"));
    const { tree, data } = await store.read(await store.head());
    await queueOf(remote).submitWork(work("b"));
    await expect(store.write(first.head, tree, Buffer.concat([data, Buffer.from("x\n")]), "work queue: race")).rejects.toMatchObject({ code: "publication_conflict" });
  });

  it("retries a rejected push and recovers a landed write", async () => {
    const { remote } = gitRemote();
    gitHook(remote, "exit 1\n");
    const published = await queueOf(remote).submitWork(work("a"));
    expect(published).toMatchObject({ committed: true, recovered: false });

    gitHook(remote, 'read old new ref\ncp -R "$GIT_QUARANTINE_PATH"/. "$GIT_DIR/objects/"\nenv -u GIT_QUARANTINE_PATH git update-ref "$ref" "$new" "$old"\nexit 1\n');
    const recovered = await queueOf(remote).submitWork(work("b"));
    expect(recovered).toMatchObject({ committed: true, recovered: true });
    expect((await queueOf(remote).read()).state.transactions).toHaveLength(2);
  }, 30_000);

  it("keeps the prior content in history when checkpointing", async () => {
    const { remote } = gitRemote();
    const queue = queueOf(remote);
    for (const key of ["a", "b", "c"]) {
      await queue.submitWork(work(key));
    }
    const prior = gitRun(remote, "", "rev-parse", `refs/heads/${DEFAULT_BRANCH}`);
    /** @type {string[]} */
    const lines = [];
    const result = await queueOf(remote, lines).queueStore.checkpoint(reconciler, 1);
    expect(result).toMatchObject({ checkpointed: true, lines: 3 });
    expect(lines).toContain("Work queue: checkpointed 3 lines");
    expect(gitRun(remote, "", "rev-parse", `${result.head}^`)).toBe(prior);
    expect(gitRun(remote, "", "log", "-1", "--format=%B", result.head)).toBe("work queue: checkpoint");
    const snapshot = await queueOf(remote).read();
    expect(snapshot.state.transactions).toHaveLength(1);
    expect(Object.keys(snapshot.state.works)).toHaveLength(3);

    await queue.submitWork(work("d"));
    const second = await queue.queueStore.checkpoint(reconciler, 1);
    expect(second.checkpointed).toBe(true);
    const cold = queueOf(remote);
    expect(Object.keys((await cold.read()).state.works)).toHaveLength(4);
    expect(replayLedger((await cold.queueStore.readAt(result.head)).data)).toEqual(snapshot.state);
    await cold.submitWork(work("a"));
    expect((await cold.read()).head).toBe(second.head);
  });

  it("rejects malformed checkpoint ledgers identically on current and full-history replay", async () => {
    const { remote } = gitRemote();
    const queue = queueOf(remote);
    await queue.submitWork(work("a"));
    await queue.submitWork(work("b"));
    await queue.queueStore.checkpoint(reconciler, 1);
    const store = storeOf(remote);
    const { data } = await store.read(await store.head());
    const record = JSON.parse(data.toString());
    delete record.operations[0].state.work_creators;
    for (const [text, code] of [
      [`${JSON.stringify(record)}\n`, "checkpoint_invalid"],
      [data.toString().replace(record.id, `q_${"0".repeat(64)}`), "ledger_invalid"],
      [data.toString().trimEnd(), "ledger_invalid"],
    ]) {
      const parent = await store.head();
      const { tree } = await store.read(parent);
      const head = await store.write(parent, tree, Buffer.from(text), "invalid fixture");
      await expect(queue.read()).rejects.toMatchObject({ code });
      const historical = await queue.queueStore.readAt(head);
      expect(() => replayLedger(historical.data)).toThrow(expect.objectContaining({ code }));
    }
  });

  it("prunes a leased Claim ref", async () => {
    const { remote, main } = gitRemote();
    const ref = `refs/heads/agent/claims/${"a".repeat(64)}`;
    gitRun(remote, "", "update-ref", ref, main);
    const queueStore = queueOf(remote).queueStore;
    expect(await queueStore.claimRefMatches(ref, main, "agent")).toBe(true);
    for (const [candidate, expected, prefix] of [
      [ref, "b".repeat(40), "agent"],
      [ref, main, "other"],
      ["refs/heads/main", main, "agent"],
    ]) {
      expect(await queueStore.pruneClaimRef(candidate, expected, prefix)).toBe(false);
    }
    expect(await queueStore.pruneClaimRef(ref, main, "agent")).toBe(true);
    expect(() => gitRun(remote, "", "rev-parse", "--verify", "--quiet", ref)).toThrow();

    // A lease that moved after the advertisement deletes nothing.
    gitRun(remote, "", "update-ref", ref, main);
    const moved = gitRun(remote, "", "commit-tree", gitRun(remote, "", "mktree"), "-p", main, "-m", "moved");
    gitHook(remote, `env -u GIT_QUARANTINE_PATH git update-ref ${ref} ${moved}\nexit 1\n`);
    await expect(queueOf(remote).queueStore.pruneClaimRef(ref, main, "agent")).rejects.toMatchObject({ code: "publication_conflict" });
    expect(gitRun(remote, "", "rev-parse", ref)).toBe(moved);
  });

  it("rejects an invalid branch and repository", async () => {
    const { remote } = gitRemote();
    await expect(openQueue({ store: storeOf(remote), repository: REPOSITORY, branch: "bad..name", actor: producer }).read()).rejects.toMatchObject({ code: "branch_invalid" });
    await expect(openQueue({ store: storeOf(remote), repository: "owner/..", actor: producer }).read()).rejects.toMatchObject({ code: "repository_scope_invalid" });
  });

  it.each([
    ["no log", "", "existing queue must contain exactly one regular log"],
    ["executable log", "100755", "existing queue must contain exactly one regular log"],
    ["malformed UTF-8", "100644", "queue blob contains malformed UTF-8"],
  ])("rejects a queue commit with %s", async (_, mode, message) => {
    const { remote, main } = gitRemote();
    let commit = main;
    if (mode) {
      const blob = execFileSync("git", ["--git-dir", remote, "hash-object", "-w", "--stdin"], { input: Buffer.from([0x7b, 0xff, 0x7d, 0x0a]) })
        .toString("utf8")
        .trim();
      const tree = gitRun(remote, `${mode} blob ${blob}\twork-queue.jsonl\n`, "mktree");
      commit = gitRun(remote, "bad\n", "commit-tree", tree);
    }
    gitRun(remote, "", "update-ref", `refs/heads/${DEFAULT_BRANCH}`, commit);
    const store = storeOf(remote);
    await expect(store.read(await store.head())).rejects.toThrow(`ledger_invalid: ${message}`);
  });

  it("rejects an unchecked ref update before Git runs", async () => {
    const store = storeOf(gitRemote().remote);
    for (const [name, expected] of [
      ["main", ""],
      ["refs/heads/x", "not-a-sha"],
    ]) {
      await expect(store.deleteRef(name, expected)).rejects.toThrow("publication_invalid: invalid checked queue ref update");
    }
  });

  it("requires a token and a valid host", () => {
    expect(() => createGitStore({ remote: REPOSITORY, branch: DEFAULT_BRANCH, host: "github.com", token: "" })).toThrow(expect.objectContaining({ code: "repository_unavailable" }));
    expect(() => createGitStore({ remote: REPOSITORY, branch: DEFAULT_BRANCH, host: "bad host", token: "t" })).toThrow(expect.objectContaining({ code: "repository_scope_invalid" }));
  });
});

// Ports the fake-git cases of branch_git_test.go: a git on PATH that scripts
// exit statuses and diagnostics; the store captures PATH and the variables at
// creation.
describe("work_queue_git_store transport failures", () => {
  /**
   * A store whose git is script, with vars in its environment.
   * @param {string} script
   * @param {Record<string, string>} vars
   */
  function fakeGitStore(script, vars) {
    const dir = mkdtempSync(path.join(tmpdir(), "wq-fake-git-"));
    cleanup.push(dir);
    writeFileSync(path.join(dir, "git"), `#!/bin/sh\n${script}`, { mode: 0o700 });
    const saved = { ...process.env };
    Object.assign(process.env, vars, { PATH: `${dir}${path.delimiter}${process.env.PATH}` });
    try {
      const store = createGitStore({ remote: REPOSITORY, branch: DEFAULT_BRANCH, host: "github.com", token: "test-token" });
      stores.push(store);
      return { store, dir };
    } finally {
      for (const key of Object.keys(process.env)) {
        if (!(key in saved)) delete process.env[key];
      }
      Object.assign(process.env, saved);
    }
  }

  /** @param {string} name */
  const scratch = name => {
    const dir = mkdtempSync(path.join(tmpdir(), "wq-fake-state-"));
    cleanup.push(dir);
    return path.join(dir, name);
  };

  /** @param {string} file */
  const count = file => readFileSync(file, "utf8").split("\n").length - 1;

  it.skipIf(process.platform === "win32")("stops transport helpers when Git times out", async () => {
    const late = scratch("late");
    const { store } = fakeGitStore(
      `case " $* " in *" init "*|*" check-ref-format "*) exit 0 ;; esac
echo ready > "$late.ready"
(sleep 0.5; echo pushed > "$late") &
wait`,
      { late }
    );
    const realSetTimeout = globalThis.setTimeout;
    vi.spyOn(globalThis, "setTimeout").mockImplementation((callback, delay, ...args) => realSetTimeout(callback, delay === 120000 ? 150 : delay, ...args));
    await expect(store.head()).rejects.toMatchObject({ code: "git_transport_failed" });
    expect(existsSync(`${late}.ready`)).toBe(true);
    await new Promise(resolve => setTimeout(resolve, 550));
    expect(existsSync(late)).toBe(false);
  });

  it.skipIf(process.platform === "win32").each([
    ["SIGINT", false],
    ["SIGTERM", false],
    ["SIGTERM", true],
  ])("stops transport helpers on %s with existing handler: %s", async (signal, existingHandler) => {
    const late = scratch("cancelled");
    const dir = mkdtempSync(path.join(tmpdir(), "wq-signal-git-"));
    cleanup.push(dir);
    writeFileSync(
      path.join(dir, "git"),
      `#!/bin/sh
case " $* " in *" init "*|*" check-ref-format "*) exit 0 ;; esac
echo call >> "$late.calls"
(echo ready > "$late.helper"; while [ ! -f "$late.go" ]; do sleep 0.05; done; echo pushed > "$late") &
while [ ! -f "$late.helper" ]; do sleep 0.01; done
echo ready > "$late.ready"
wait
`,
      { mode: 0o700 }
    );
    const child = spawn(
      process.execPath,
      [
        "-e",
        'if (process.env.existingHandler === "true") process.once("SIGTERM", () => require("node:fs").writeFileSync(process.env.late + ".handled", "")); const {createGitStore} = require(process.argv[1]); const store = createGitStore({remote:"owner/repo",branch:"queue",host:"github.com",token:"test-token"}); store.head().catch(async () => { try { await store.head(); process.exitCode = 3; } catch {} finally { store.close(); } });',
        req.resolve("./work_queue_git_store.cjs"),
      ],
      { env: { ...process.env, PATH: `${dir}${path.delimiter}${process.env.PATH}`, late, existingHandler: String(existingHandler) }, stdio: "ignore" }
    );
    try {
      await vi.waitFor(() => expect(existsSync(`${late}.ready`)).toBe(true), { timeout: 3000, interval: 10 });
      const exited = new Promise(resolve => child.once("exit", (code, exitSignal) => resolve({ code, exitSignal })));
      child.kill(signal);
      expect(await exited).toEqual(existingHandler ? { code: 0, exitSignal: null } : { code: null, exitSignal: signal });
      if (existingHandler) {
        expect(existsSync(`${late}.handled`)).toBe(true);
        expect(readFileSync(`${late}.calls`, "utf8")).toBe("call\n");
      }
      writeFileSync(`${late}.go`, "");
      await new Promise(resolve => setTimeout(resolve, 300));
      expect(existsSync(late)).toBe(false);
    } finally {
      child.kill("SIGKILL");
      writeFileSync(`${late}.go`, "");
    }
  });

  it.each([
    ["success", "private diagnostic", "0", 1],
    ["transient", "private diagnostic", "128", 4],
    ["permanent", "Authentication failed: private diagnostic", "128", 1],
    ["other exit", "private diagnostic", "17", 1],
  ])(
    "bounds and hides stderr of a %s command",
    async (_, diagnostic, status, attempts) => {
      const calls = scratch("calls");
      const { store } = fakeGitStore(`case " $* " in *" init "*|*" check-ref-format "*) exit 0 ;; esac\necho x >> "$calls"\necho "$diagnostic" >&2\nhead -c 1100000 /dev/zero | tr '\\000' x >&2\necho result\nexit "$status"\n`, {
        calls,
        diagnostic,
        status,
      });
      const head = store.head();
      if (status === "0") {
        await expect(head).resolves.toBe("");
      } else {
        const error = await head.catch(error => error);
        expect(error).toMatchObject({ code: "git_transport_failed" });
        expect(error.message).toContain(`failed (${status})`);
        expect(error.message).not.toContain("private");
      }
      expect(count(calls)).toBe(attempts);
    },
    30_000
  );

  it.each([
    ["recover", 2, null],
    ["connection reset", 4, "failed (128)"],
  ])(
    "retries ls-remote: %s",
    async (mode, attempts, failure) => {
      const calls = scratch("calls");
      const { store } = fakeGitStore(
        `case " $* " in *" init "*|*" check-ref-format "*) exit 0 ;; esac\necho "$@" >> "$calls"\nif [ "$mode" = recover ] && [ "$(wc -l < "$calls")" -gt 1 ]; then\n  exit 0\nfi\necho partial\necho "private diagnostic: $mode" >&2\nexit 128\n`,
        { calls, mode }
      );
      if (failure) {
        const error = await store.head().catch(error => error);
        expect(error.message).toContain(failure);
        expect(error.message).not.toContain("private diagnostic");
      } else {
        await expect(store.head()).resolves.toBe("");
      }
      expect(count(calls)).toBe(attempts);
    },
    30_000
  );

  const PUSH_SCRIPT = `for arg in "$@"; do
  case "$arg" in
    init|check-ref-format) exit 0 ;;
    push)
      printf x >> "$attempts"
      if [ "$(wc -c < "$attempts")" -eq 1 ]; then
        printf '%s' "$actual" > "$state"
        echo "$firstDiagnostic" >&2
        exit "$firstStatus"
      fi
      echo "$secondDiagnostic" >&2
      exit "$secondStatus"
      ;;
    ls-remote)
      value=$(cat "$state")
      [ -z "$value" ] || printf '%s\\t%s\\n' "$value" "$ref"
      exit 0
      ;;
  esac
done
exit 2
`;
  const A = "a".repeat(40);
  const C = "c".repeat(40);

  it.each([
    ["1", "ledger_invalid"],
    ["128", "git_transport_failed"],
  ])("distinguishes ancestry check status %s", async (status, code) => {
    const { store } = fakeGitStore(
      `for arg in "$@"; do
  case "$arg" in
    init|check-ref-format|fetch|fsck) exit 0 ;;
    rev-parse) echo "$C"; exit 0 ;;
    cat-file) printf '%s commit 47\\ntree %s\\n\\n\\n' "$A" "$C"; exit 0 ;;
    merge-base) exit "$status" ;;
  esac
done
exit 2`,
      { A, C, status }
    );
    await expect(store.read(A, true)).rejects.toMatchObject({ code });
  });

  it.each([
    ["401", 1],
    ["403", 1],
    ["404", 1],
    ["429", 4],
    ["503", 4],
    ["interrupted", 4],
    ["mismatch", 1],
  ])("does not read or cache a failed pinned fetch: %s", async (mode, attempts) => {
    const calls = scratch("calls");
    const { store } = fakeGitStore(
      `for arg in "$@"; do
  case "$arg" in
    init|check-ref-format) exit 0 ;;
    ls-remote) printf '%s\\trefs/heads/work-queue\\n' "$A"; exit 0 ;;
    fetch)
      echo "$@" >> "$calls"
      [ "$mode" = mismatch ] && exit 0
      echo "returned error: $mode" >&2
      exit 128 ;;
    rev-parse) echo "$C"; exit 0 ;;
    cat-file) echo unexpected >> "$calls"; exit 1 ;;
  esac
done
exit 2`,
      { A, C, calls, mode }
    );
    const realSetTimeout = globalThis.setTimeout;
    vi.spyOn(globalThis, "setTimeout").mockImplementation((callback, delay, ...args) => realSetTimeout(callback, delay < 2000 ? 0 : delay, ...args));
    for (let i = 0; i < 2; i++) {
      await expect(store.read(await store.head())).rejects.toMatchObject({ code: mode === "mismatch" ? "ledger_invalid" : "git_transport_failed" });
    }
    expect(count(calls)).toBe(2 * attempts);
    for (const call of readFileSync(calls, "utf8").trim().split("\n")) {
      expect(call).toContain("--depth=1");
      expect(call).toContain(`+${A}:refs/heads/queue`);
    }
  });

  it.each([
    ["exits without a header", "exit 1"],
    ["fails after a header", `printf '%s commit 10\\n' "$A"; exit 1`],
    ["ends before the object body", `printf '%s commit 10\\nabc' "$A"; exit 0`],
  ])(
    "reports a cat-file reader that %s as git_transport_failed",
    async (_, catFile) => {
      const { store } = fakeGitStore(
        `for arg in "$@"; do
  case "$arg" in
    init|check-ref-format|fetch|fsck) exit 0 ;;
    rev-parse) echo "$A"; exit 0 ;;
    cat-file) ${catFile} ;;
  esac
done
exit 2
`,
        { A }
      );
      const error = await store.read(A).catch(error => error);
      expect(error).toMatchObject({ code: "git_transport_failed", message: "git_transport_failed: queue Git object reader failed; check the complete queue history and repository access" });
    },
    30_000
  );

  // Deletions of TestBranchGitPushLostResponse (deleteRef is the store's direct push).
  it.each([
    { name: "deletion landed", expected: A, actual: "", result: "success" },
    { name: "concurrent writer", expected: A, actual: C, result: "conflict" },
    { name: "deletion not landed", expected: A, actual: A, result: "error" },
    { name: "already absent", expected: "", actual: "", result: "error" },
    { name: "definitive rejection", expected: A, actual: C, result: "conflict", firstStatus: "1" },
    { name: "permanent failure", expected: A, actual: "", result: "permanent", firstDiagnostic: "Authentication failed: private diagnostic" },
    { name: "permanent after ambiguous failure", expected: A, actual: "", result: "permanent", secondStatus: "128", secondDiagnostic: "Permission denied: private diagnostic" },
  ])(
    "resolves a lost push response: $name",
    async tc => {
      const ref = "refs/heads/claim";
      const state = scratch("state");
      const attempts = scratch("attempts");
      writeFileSync(state, tc.expected);
      const { store } = fakeGitStore(PUSH_SCRIPT, {
        state,
        attempts,
        actual: tc.actual,
        ref,
        firstStatus: tc.firstStatus ?? "128",
        secondStatus: tc.secondStatus ?? "1",
        firstDiagnostic: tc.firstDiagnostic ?? "",
        secondDiagnostic: tc.secondDiagnostic ?? "",
      });
      const error = await store.deleteRef(ref, tc.expected).then(
        () => null,
        error => error
      );
      switch (tc.result) {
        case "success":
          expect(error).toBeNull();
          break;
        case "conflict":
          expect(error).toMatchObject({ code: "publication_conflict" });
          break;
        case "permanent":
          expect(error.message).toContain("failed (128)");
          expect(error.message).not.toContain("private");
          break;
        default:
          expect(error).toMatchObject({ code: "git_transport_failed" });
          expect(error.message).toContain("failed (1)");
      }
      expect(readFileSync(attempts, "utf8")).toBe(tc.firstStatus === "1" || tc.firstDiagnostic ? "x" : "xx");
      if (tc.result !== "permanent") {
        expect(await store.advertisedRef(ref)).toBe(tc.actual);
      }
    },
    30_000
  );
});
