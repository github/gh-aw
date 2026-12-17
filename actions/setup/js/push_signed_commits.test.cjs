/**
 * Integration tests for push_signed_commits.cjs
 *
 * These tests run REAL git commands to verify that pushSignedCommits:
 * 1. Correctly enumerates new commits via `git rev-list`
 * 2. Reads file contents and builds the GraphQL payload
 * 3. Calls the GitHub GraphQL `createCommitOnBranch` mutation for each commit
 * 4. Falls back to `git push` when the GraphQL mutation fails
 *
 * A bare git repository is used as the stand-in "remote" so that ls-remote
 * and push commands work without a real network connection.
 * The GraphQL layer is always mocked because it requires a real GitHub API.
 */

// @ts-check
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { createRequire } from "module";
import fs from "fs";
import path from "path";
import { execFile, spawnSync } from "child_process";
import { createServer } from "http";
import { promisify } from "util";
import os from "os";
import { fileURLToPath } from "url";

const require = createRequire(import.meta.url);

// Import module once – globals are resolved at call time, not import time.
const { pushSignedCommits, unquoteCPath } = require("./push_signed_commits.cjs");
const { linearizeRangeAsCommit } = require("./git_helpers.cjs");
const { resolveExperimentStateRebaseConflict } = require("./push_experiment_state.cjs");
const { withGitClaimEffects } = require("./work_queue_git_effects.cjs");
const { withClaimExecution, withClaimOutputType, currentClaimResourceEffects } = require("./work_queue_claim_scope.cjs");
const { wrapClaimEffectClient } = require("./work_queue_effect_client.cjs");
const REPOSITORY = "owner/repo";

function signedClaimFixture(_resources, outputType = "create_issue") {
  const assignment = { dispatch_id: "d1", claims: [{ handle: "h1", claim_id: "c1", work_id: "w1", work: { effect_contract: { version: 1, outputs: [{ type: outputType, min: 0, max: 1 }] } }, result_refs: [] }] };
  const authorize = vi.fn(async request => ({ claim_handle: request.claim_handle, authorized: request.message.repo === undefined || request.message.repo === REPOSITORY, state: "open" }));
  return { assignment, claim_handle: "h1", authorize };
}

describe("withGitClaimEffects signed replay bindings", () => {
  const repository = { repository: REPOSITORY, host: "github.com", repository_id: "7" };

  it("deduplicates added/deleted paths, resolves metadata once, and preserves the branch audit field", async () => {
    const scope = signedClaimFixture([repository]);
    const github = { rest: { repos: { get: vi.fn(async () => ({ data: { id: 7, full_name: REPOSITORY } })) } } };
    const additions = [{ path: "new.ts" }, { path: "shared.ts" }];
    const deletions = [{ path: "old.ts" }, { path: "shared.ts" }];
    await withClaimExecution(scope, () =>
      withGitClaimEffects({ github, repository: REPOSITORY, branch: "signed-paths", paths: [...additions, ...deletions].map(file => file.path) }, () => {
        expect(currentClaimResourceEffects("rest.git.createRef")).toEqual(["new.ts", "shared.ts", "old.ts"].map(path => ({ ...repository, ref: "refs/heads/signed-paths", path })));
      })
    );
    expect(github.rest.repos.get).toHaveBeenCalledExactlyOnceWith({ owner: "owner", repo: "repo" });
    expect(scope.authorize.mock.calls.filter(([request]) => request.resource).map(([request]) => request.resource.path)).toEqual(["new.ts", "shared.ts", "old.ts"]);
    expect(scope.authorize.mock.calls[0][0].message).toMatchObject({ type: "work_queue_git_effect", repo: REPOSITORY, branch_name: "signed-paths", claim_handle: scope.claim_handle });
  });

  it.each([undefined, []])("retains repository/ref binding when paths are %j", async paths => {
    const scope = signedClaimFixture([repository]);
    const github = { rest: { repos: { get: vi.fn(async () => ({ data: { id: 7, full_name: REPOSITORY } })) } } };
    await withClaimExecution(scope, () =>
      withGitClaimEffects({ github, repository: REPOSITORY, branch: "signed-paths", paths }, () => {
        expect(currentClaimResourceEffects("git.push")).toEqual([{ ...repository, ref: "refs/heads/signed-paths" }]);
      })
    );
    expect(github.rest.repos.get).toHaveBeenCalledOnce();
  });

  it("accepts 4096 concrete paths but rejects 4097 before the callback", async () => {
    const fixture = signedClaimFixture([repository]);
    const authorize = vi.fn(async request => ({ authorized: true, claim_handle: request.claim_handle }));
    const scope = { ...fixture, authorize };
    const github = { rest: { repos: { get: vi.fn(async () => ({ data: { id: 7, full_name: REPOSITORY } })) } } };
    const callback = vi.fn();
    const paths = Array.from({ length: 4096 }, (_, index) => `file-${index}.ts`);
    await withClaimExecution(scope, async () => {
      await withGitClaimEffects({ github, repository: REPOSITORY, branch: "large", paths }, () => {
        expect(currentClaimResourceEffects("git.push")).toHaveLength(4096);
      });
      await expect(withGitClaimEffects({ github, repository: REPOSITORY, branch: "large", paths: [...paths, "overflow.ts"] }, callback)).rejects.toThrow("bounded concrete targets");
    });
    expect(callback).not.toHaveBeenCalled();
  });
});

// ──────────────────────────────────────────────────────────────────────────────
// Unit tests for unquoteCPath
// ──────────────────────────────────────────────────────────────────────────────

describe("unquoteCPath", () => {
  it("should return unquoted strings unchanged", () => {
    expect(unquoteCPath("simple.txt")).toBe("simple.txt");
    expect(unquoteCPath("path/to/file.txt")).toBe("path/to/file.txt");
    expect(unquoteCPath("")).toBe("");
  });

  it("should strip surrounding double-quotes from plain filenames", () => {
    expect(unquoteCPath('"hello.txt"')).toBe("hello.txt");
    expect(unquoteCPath('"path/to/file.txt"')).toBe("path/to/file.txt");
  });

  it("should unescape standard C escape sequences", () => {
    expect(unquoteCPath('"back\\\\slash"')).toBe("back\\slash");
    expect(unquoteCPath('"double\\"quote"')).toBe('double"quote');
    expect(unquoteCPath('"new\\nline"')).toBe("new\nline");
    expect(unquoteCPath('"tab\\there"')).toBe("tab\there");
    expect(unquoteCPath('"carriage\\rreturn"')).toBe("carriage\rreturn");
    expect(unquoteCPath('"form\\ffeed"')).toBe("form\ffeed");
    expect(unquoteCPath('"bell\\achar"')).toBe("bell\x07char");
    expect(unquoteCPath('"back\\bspace"')).toBe("back\bspace");
    expect(unquoteCPath('"vertical\\vtab"')).toBe("vertical\x0btab");
  });

  it("should decode octal sequences as UTF-8 bytes (unicode filenames)", () => {
    // é = U+00E9 → UTF-8: 0xC3 0xA9 → octal \303\251
    expect(unquoteCPath('"h\\303\\251llo.txt"')).toBe("héllo.txt");
    // ö = U+00F6 → UTF-8: 0xC3 0xB6 → octal \303\266
    expect(unquoteCPath('"w\\303\\266rld.txt"')).toBe("wörld.txt");
  });

  it("should decode filenames with spaces (git quotes when core.quotePath=true)", () => {
    // git does NOT actually quote spaces alone (only non-ASCII), but the function
    // must correctly pass through quoted strings that happen to contain spaces.
    expect(unquoteCPath('"hello world.txt"')).toBe("hello world.txt");
  });

  it("should preserve unknown escape sequences with backslash intact", () => {
    // '\x' is not a known escape – backslash is kept
    expect(unquoteCPath('"foo\\xbar"')).toBe("foo\\xbar");
  });

  it("should handle a quoted string with only one character", () => {
    expect(unquoteCPath('"a"')).toBe("a");
  });

  it("should handle a quoted empty string", () => {
    expect(unquoteCPath('""')).toBe("");
  });

  it("should handle 1-, 2-, and 3-digit octal sequences", () => {
    // \0 = 0x00 (NUL – unusual but valid)
    expect(unquoteCPath('"\\0"')).toBe("\x00");
    // \77 = 0x3F = '?'
    expect(unquoteCPath('"\\77"')).toBe("?");
    // \101 = 0x41 = 'A'
    expect(unquoteCPath('"\\101"')).toBe("A");
  });
});

// ──────────────────────────────────────────────────────────────────────────────
// Git helpers (real subprocess – no mocking)
// ──────────────────────────────────────────────────────────────────────────────

/**
 * @param {string[]} args
 * @param {{ cwd?: string, allowFailure?: boolean }} [options]
 */
function execGit(args, options = {}) {
  const result = spawnSync("git", args, {
    encoding: "utf8",
    env: {
      ...process.env,
      GIT_CONFIG_NOSYSTEM: "1",
      HOME: os.tmpdir(),
      // Allow git commands to run inside bare repositories. git 2.36+ changed the
      // default safe.bareRepository from "all" to "explicit", which prevents running
      // commands in a bare repo unless --git-dir is set explicitly.
      GIT_CONFIG_COUNT: "1",
      GIT_CONFIG_KEY_0: "safe.bareRepository",
      GIT_CONFIG_VALUE_0: "all",
    },
    ...options,
  });
  if (result.error) throw result.error;
  if (result.status !== 0 && !options.allowFailure) {
    throw new Error(`git ${args.join(" ")} failed (cwd=${options.cwd}):\n${result.stderr}`);
  }
  return result;
}

/**
 * Create a bare repository that acts as the remote "origin".
 * @returns {string} Path to the bare repository
 */
function createBareRepo() {
  const bareDir = fs.mkdtempSync(path.join(os.tmpdir(), "push-signed-bare-"));
  execGit(["init", "--bare"], { cwd: bareDir });
  // Ensure the bare repo uses "main" as the default branch
  execGit(["symbolic-ref", "HEAD", "refs/heads/main"], { cwd: bareDir });
  return bareDir;
}

/**
 * Clone the bare repo and set up a working copy with an initial commit on `main`.
 * @param {string} bareDir
 * @returns {string} Path to the working copy
 */
function createWorkingRepo(bareDir) {
  const workDir = fs.mkdtempSync(path.join(os.tmpdir(), "push-signed-work-"));
  execGit(["clone", bareDir, "."], { cwd: workDir });
  execGit(["config", "user.name", "Test User"], { cwd: workDir });
  execGit(["config", "user.email", "test@example.com"], { cwd: workDir });

  // Initial commit on main
  fs.writeFileSync(path.join(workDir, "README.md"), "# Test\n");
  execGit(["add", "."], { cwd: workDir });
  execGit(["commit", "-m", "Initial commit"], { cwd: workDir });
  // Rename to main if git defaulted to master
  execGit(["branch", "-M", "main"], { cwd: workDir });
  execGit(["push", "-u", "origin", "main"], { cwd: workDir });

  return workDir;
}

/** @param {string} dir */
function cleanupDir(dir) {
  if (dir && fs.existsSync(dir)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

// ──────────────────────────────────────────────────────────────────────────────
// Global stubs required by push_signed_commits.cjs
// ──────────────────────────────────────────────────────────────────────────────

/**
 * Build an `exec` global stub that runs real git commands via spawnSync.
 * @param {string} cwd
 */
function makeRealExec(cwd) {
  return {
    /**
     * @param {string} program
     * @param {string[]} args
     * @param {{ cwd?: string }} [opts]
     */
    getExecOutput: async (program, args, opts = {}) => {
      const result = spawnSync(program, args, {
        encoding: "utf8",
        cwd: opts.cwd ?? cwd,
        env: {
          ...process.env,
          GIT_CONFIG_NOSYSTEM: "1",
          HOME: os.tmpdir(),
          ...(opts.env || {}),
        },
      });
      if (result.error) throw result.error;
      return { exitCode: result.status ?? 0, stdout: result.stdout ?? "", stderr: result.stderr ?? "" };
    },
    /**
     * @param {string} program
     * @param {string[]} args
     * @param {{ cwd?: string, env?: NodeJS.ProcessEnv, silent?: boolean, listeners?: { stdout?: (data: Buffer) => void } }} [opts]
     */
    exec: async (program, args, opts = {}) => {
      const stdoutListener = opts.listeners?.stdout;
      const result = spawnSync(program, args, {
        // Use raw Buffer encoding when a stdout listener is provided so binary
        // content is not corrupted by UTF-8 decoding.
        encoding: stdoutListener ? null : "utf8",
        maxBuffer: 8 * 1024 * 1024,
        cwd: opts.cwd ?? cwd,
        env: opts.env ?? { ...process.env, GIT_CONFIG_NOSYSTEM: "1", HOME: os.tmpdir() },
      });
      if (result.error) throw result.error;
      if (result.status !== 0) {
        const stderr = Buffer.isBuffer(result.stderr) ? result.stderr.toString("utf8") : (result.stderr ?? "");
        throw new Error(`${program} ${args.join(" ")} failed:\n${stderr}`);
      }
      if (stdoutListener && result.stdout) {
        stdoutListener(Buffer.isBuffer(result.stdout) ? result.stdout : Buffer.from(result.stdout));
      }
      return result.status ?? 0;
    },
  };
}

// ──────────────────────────────────────────────────────────────────────────────
// Tests
// ──────────────────────────────────────────────────────────────────────────────

describe("push_signed_commits integration tests", () => {
  let bareDir;
  let workDir;
  let mockCore;
  let capturedGraphQLCalls;

  /** @returns {any} */
  function makeMockGithubClient(options = {}) {
    const { failWithError = null, oid = "signed-oid-abc123" } = options;
    return {
      graphql: vi.fn(async query => {
        if (failWithError) throw failWithError;
        capturedGraphQLCalls.push({ oid, query });
        return { createCommitOnBranch: { commit: { oid } } };
      }),
      rest: {
        git: {
          getCommit: vi.fn(async ({ commit_sha }) => ({ data: { tree: { sha: execGit(["rev-parse", `${commit_sha}^{tree}`], { cwd: workDir }).stdout.trim() } } })),
          createBlob: vi.fn(async () => ({ data: { sha: "blob-oid" } })),
          createTree: vi.fn(async () => ({ data: { sha: "tree-oid" } })),
          createCommit: vi.fn(async () => {
            if (failWithError) throw failWithError;
            return { data: { sha: oid, verification: { verified: true } } };
          }),
          createRef: vi.fn(async () => ({ data: {} })),
        },
      },
    };
  }

  beforeEach(() => {
    vi.stubEnv("GH_AW_PROMPTS_DIR", fileURLToPath(new URL("../md/", import.meta.url)));
    bareDir = createBareRepo();
    workDir = createWorkingRepo(bareDir);
    capturedGraphQLCalls = [];

    mockCore = {
      info: vi.fn(),
      warning: vi.fn(),
      error: vi.fn(),
      debug: vi.fn(),
    };

    global.core = mockCore;
  });

  afterEach(() => {
    cleanupDir(bareDir);
    cleanupDir(workDir);
    delete global.core;
    delete global.exec;
    vi.clearAllMocks();
    vi.unstubAllEnvs();
  });

  it("refuses an already-identical branch instead of treating an up-to-date push as creation", async () => {
    const branch = "new-pr";
    execGit(["checkout", "-b", branch], { cwd: workDir });
    execGit(["commit", "--allow-empty", "-m", "New change"], { cwd: workDir });
    const original = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
    execGit(["push", "origin", branch], { cwd: workDir });
    global.exec = makeRealExec(workDir);
    await expect(pushSignedCommits({ githubClient: makeMockGithubClient(), owner: "test-owner", repo: "test-repo", branch, baseRef: "origin/main", cwd: workDir, signedCommits: false, requireAbsentBranch: true })).rejects.toThrow(
      "not created by this push"
    );
    expect(execGit(["rev-parse", `refs/heads/${branch}`], { cwd: bareDir }).stdout.trim()).toBe(original);
  });

  it("creates an absent branch with an unsigned push", async () => {
    const branch = "new-pr";
    execGit(["checkout", "-b", branch], { cwd: workDir });
    execGit(["commit", "--allow-empty", "-m", "New change"], { cwd: workDir });
    const head = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
    global.exec = makeRealExec(workDir);
    await expect(pushSignedCommits({ githubClient: makeMockGithubClient(), owner: "test-owner", repo: "test-repo", branch, baseRef: "origin/main", cwd: workDir, signedCommits: false, requireAbsentBranch: true })).resolves.toBe(head);
    expect(execGit(["rev-parse", `refs/heads/${branch}`], { cwd: bareDir }).stdout.trim()).toBe(head);
  });

  it.each(["create", "update"])("uses the persisted checkout App header to %s a branch with a merge commit", async operation => {
    const branch = "with-merge";
    execGit(["checkout", "-b", branch], { cwd: workDir });
    execGit(["commit", "--allow-empty", "-m", "PR change"], { cwd: workDir });
    if (operation === "update") execGit(["push", "origin", branch], { cwd: workDir });
    execGit(["checkout", "main"], { cwd: workDir });
    execGit(["commit", "--allow-empty", "-m", "Base change"], { cwd: workDir });
    execGit(["checkout", branch], { cwd: workDir });
    execGit(["merge", "--no-ff", "main", "-m", "Merge updated base"], { cwd: workDir });
    const head = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

    const auth = app => `Basic ${Buffer.from(`x-access-token:${app}`).toString("base64")}`;
    const requestPaths = [];
    const remotePath = "/org/target.git";
    const server = createServer(async (req, res) => {
      const url = new URL(req.url || "/", "http://localhost");
      requestPaths.push(url.pathname);
      if (!url.pathname.startsWith(`${remotePath}/`)) {
        res.writeHead(404).end();
        return;
      }
      const isPush = url.searchParams.get("service") === "git-receive-pack" || url.pathname.endsWith("/git-receive-pack");
      if (req.headers.authorization !== auth("checkout-write-app") && (isPush || req.headers.authorization !== auth("checkout-read-app"))) {
        res.writeHead(403).end();
        return;
      }
      const body = [];
      for await (const chunk of req) body.push(chunk);
      const backend = spawnSync("git", ["http-backend"], {
        env: {
          ...process.env,
          GIT_PROJECT_ROOT: path.dirname(bareDir),
          GIT_HTTP_EXPORT_ALL: "1",
          PATH_INFO: `/${path.basename(bareDir)}${url.pathname.slice(remotePath.length)}`,
          QUERY_STRING: url.search.slice(1),
          REQUEST_METHOD: req.method,
          CONTENT_TYPE: req.headers["content-type"] || "",
          REMOTE_USER: "checkout-app[bot]",
        },
        input: Buffer.concat(body),
      });
      const split = backend.stdout.indexOf("\r\n\r\n");
      const headers = backend.stdout.subarray(0, split).toString().split("\r\n");
      const contentType = headers.find(header => header.startsWith("Content-Type: "));
      res.writeHead(backend.status === 0 && contentType ? 200 : 500, contentType ? { "Content-Type": contentType.slice(14) } : {});
      res.end(backend.stdout.subarray(split + 4));
    });
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
    try {
      const address = server.address();
      if (!address || typeof address === "string") throw new Error("Expected an HTTP test port");
      const url = `http://127.0.0.1:${address.port}`;
      execGit(["remote", "set-url", "origin", `${url}${remotePath}`], { cwd: workDir });
      const header = `http.${url}/.extraheader`;
      const git = promisify(execFile);
      global.exec = {
        async getExecOutput(command, args, opts) {
          try {
            return { ...(await git(command, args, { cwd: opts.cwd || workDir, env: opts.env })), exitCode: 0 };
          } catch (error) {
            if (!opts.ignoreReturnCode) throw error;
            return { ...error, exitCode: error.code };
          }
        },
      };
      const githubClient = makeMockGithubClient();
      const push = (cwd = workDir) =>
        pushSignedCommits({
          githubClient,
          owner: "org",
          repo: "target",
          branch,
          baseRef: "origin/main",
          cwd,
          signedCommits: false,
          ...(operation === "create" ? { requireAbsentBranch: true } : { requireExistingBranch: true }),
        });
      execGit(["config", header, `AUTHORIZATION: ${auth("checkout-read-app")}`], { cwd: workDir });
      await expect(push()).rejects.toThrow("403");
      const duplicate = path.join(workDir, "duplicate");
      execGit(["clone", "--no-hardlinks", workDir, duplicate]);
      execGit(["remote", "set-url", "origin", `${url}${remotePath}`], { cwd: duplicate });
      execGit(["config", header, `AUTHORIZATION: ${auth("checkout-read-app")}`], { cwd: duplicate });
      execGit(["config", header, `AUTHORIZATION: ${auth("checkout-write-app")}`], { cwd: workDir });
      await expect(push(duplicate)).rejects.toThrow("403");
      execGit(["remote", "set-url", "origin", `${url}/org/unrelated.git`], { cwd: workDir });
      await expect(push()).rejects.toThrow();
      execGit(["remote", "set-url", "origin", `${url}${remotePath}`], { cwd: workDir });
      await expect(push()).resolves.toBe(head);
      expect(requestPaths).toContain("/org/unrelated.git/info/refs");
      expect(requestPaths.filter(p => p.endsWith("/git-receive-pack"))).toEqual([`${remotePath}/git-receive-pack`]);
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(execGit(["rev-list", "--parents", "-1", branch], { cwd: bareDir }).stdout.trim().split(" ")).toHaveLength(3);
    } finally {
      await new Promise(resolve => server.close(resolve));
    }
  });

  describe("ordinary signed branch creation", () => {
    it.each(["graphql", "rest"])("creates the target ref directly with %s and does not require repository node ID", async initialCommit => {
      const branch = `signed-create-${initialCommit}`;
      execGit(["checkout", "-b", branch], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, `${initialCommit}.txt`), "signed creation\n");
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "Create signed branch first commit"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, `${initialCommit}-second.txt`), "signed creation second commit\n");
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "Create signed branch second commit"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();
      githubClient.rest.repos = { get: vi.fn(async () => ({ data: { default_branch: "main" } })) };

      await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch, baseRef: "origin/main", cwd: workDir, initialCommit, requireAbsentBranch: true })).resolves.toBe("signed-oid-abc123");

      expect(githubClient.rest.git.createRef).toHaveBeenCalledOnce();
      expect(githubClient.rest.git.createRef.mock.calls[0][0].ref).toBe(`refs/heads/${branch}`);
      expect(githubClient.rest.repos.get).not.toHaveBeenCalled();
      expect(githubClient.graphql.mock.calls.filter(([query]) => query.includes("UpdateRefsInput"))).toHaveLength(0);
      expect(githubClient.graphql.mock.calls.at(-1)[1].input.expectedHeadOid).toBe("signed-oid-abc123");
    });

    it.each(["graphql", "rest"])("refuses a concurrent target creation in %s mode without adopting it", async initialCommit => {
      const branch = `signed-create-race-${initialCommit}`;
      execGit(["checkout", "-b", branch], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, `${initialCommit}.txt`), "signed creation\n");
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "Create signed branch"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const gitExec = vi.spyOn(global.exec, "exec");
      const githubClient = makeMockGithubClient();
      const concurrentError = Object.assign(new Error(`Reference refs/heads/${branch} already exists`), { status: 422 });
      githubClient.rest.git.createRef.mockRejectedValue(concurrentError);
      githubClient.rest.repos = { get: vi.fn() };

      await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch, baseRef: "origin/main", cwd: workDir, initialCommit, requireAbsentBranch: true })).rejects.toThrow("already exists");

      expect(githubClient.rest.git.createRef).toHaveBeenCalledExactlyOnceWith({ owner: "test-owner", repo: "test-repo", ref: `refs/heads/${branch}`, sha: expect.any(String) });
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(githubClient.rest.repos.get).not.toHaveBeenCalled();
      expect(gitExec.mock.calls.some(([program, args]) => program === "git" && args[0] === "push")).toBe(false);
    });

    it.each(["graphql", "rest"])("does not recover with a push after %s creation partially publishes", async initialCommit => {
      const branch = `signed-create-partial-${initialCommit}`;
      execGit(["checkout", "-b", branch], { cwd: workDir });
      for (let index = 0; index < 2; index++) {
        fs.writeFileSync(path.join(workDir, `${initialCommit}-${index}.txt`), `signed creation ${index}\n`);
        execGit(["add", "."], { cwd: workDir });
        execGit(["commit", "-m", `Create signed branch ${index}`], { cwd: workDir });
      }
      global.exec = makeRealExec(workDir);
      const gitExec = vi.spyOn(global.exec, "exec");
      const githubClient = makeMockGithubClient();
      const alreadyExists = Object.assign(new Error(`Reference refs/heads/${branch} already exists`), { status: 422 });
      githubClient.rest.git.createRef.mockImplementationOnce(async () => ({ data: {} })).mockRejectedValue(alreadyExists);
      githubClient.graphql.mockRejectedValue(new Error("read ECONNRESET"));
      githubClient.rest.repos = { get: vi.fn() };

      const options = { githubClient, owner: "test-owner", repo: "test-repo", branch, baseRef: "origin/main", cwd: workDir, initialCommit, requireAbsentBranch: true };
      await expect(pushSignedCommits(options)).rejects.toThrow("publication");
      await expect(pushSignedCommits(options)).rejects.toThrow("already exists");

      expect(githubClient.rest.git.createRef).toHaveBeenCalledTimes(2);
      expect(githubClient.rest.git.createRef.mock.calls.every(([call]) => call.ref === `refs/heads/${branch}`)).toBe(true);
      expect(githubClient.rest.repos.get).not.toHaveBeenCalled();
      expect(gitExec.mock.calls.some(([program, args]) => program === "git" && args[0] === "push")).toBe(false);
    });

    it.each([
      ["lost acknowledgment", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
      ["two commits", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
      ["Claim receipt", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
      ["Claim preflight", Object.assign(new Error("repository lookup failed"), { status: 502 })],
      ["transport changed after verification", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
      ["resolved temporary ID", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
      ["delayed visibility", Object.assign(new Error("request timed out"), { status: 408 })],
      ["timeout status", Object.assign(new Error("request timed out"), { status: 408 })],
      ["connection reset code", Object.assign(new Error("connection reset"), { code: "ECONNRESET" })],
      ["response body timeout", new Error("terminated", { cause: Object.assign(new Error("body timed out"), { code: "UND_ERR_BODY_TIMEOUT" }) })],
      ["unchanged head", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
      ["competing commit", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
      ["competing after unchanged head", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
      ["wrong parent", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
      ["different files", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
      ["unverified signature", Object.assign(new Error("<!DOCTYPE html>Bad gateway"), { status: 502 })],
    ])("handles an ambiguous write with %s", async (scenario, acknowledgmentError) => {
      const branch = "signed-502";
      const hasClaim = scenario === "Claim receipt" || scenario === "Claim preflight" || scenario === "transport changed after verification";
      const owner = hasClaim ? "owner" : "test-owner";
      const repoName = hasClaim ? "repo" : "test-repo";
      const ref = `refs/heads/${branch}`;
      const git = (args, cwd = workDir) => execGit(args, { cwd }).stdout.trim();
      const parent = git(["rev-parse", "origin/main"]);
      execGit(["checkout", "-b", branch], { cwd: workDir });
      fs.mkdirSync(path.join(workDir, "dir"));
      const changedPath = "dir/change.txt";
      fs.writeFileSync(path.join(workDir, changedPath), scenario === "resolved temporary ID" ? "Fixes #aw_issue1\n" : "signed content\n");
      git(["add", "."]);
      git(["commit", "-m", "New change", "-m", "Commit body\n\nSigned-off-by: Reviewer <reviewer@example.com>\nCo-authored-by: Coauthor <coauthor@example.com>"]);
      const firstLocalHead = git(["rev-parse", "HEAD"]);
      if (scenario === "two commits" || scenario === "transport changed after verification") {
        fs.writeFileSync(path.join(workDir, changedPath), "second signed content\n");
        git(["add", "."]);
        git(["commit", "-m", "New change", "-m", "Commit body\n\nSigned-off-by: Reviewer <reviewer@example.com>\nCo-authored-by: Coauthor <coauthor@example.com>"]);
      }
      const localHead = git(["rev-parse", "HEAD"]);
      global.exec = makeRealExec(workDir);
      const gitExec = vi.spyOn(global.exec, "exec");
      const githubClient = makeMockGithubClient();
      const recovered = vi.fn();
      let remoteHead = parent;
      let headReads = 0;
      let branchCreated = false;
      githubClient.rest.git.createRef.mockImplementation(async ({ sha }) => {
        expect(sha).toBe(parent);
        git(["update-ref", ref, sha], bareDir);
        branchCreated = true;
      });
      githubClient.rest.git.getRef = vi.fn(async () => {
        headReads++;
        if (scenario === "competing after unchanged head" && headReads === 1) return { data: { ref, object: { type: "commit", sha: parent } } };
        const sha = scenario === "delayed visibility" && headReads < 3 ? parent : git(["rev-parse", ref], bareDir);
        return { data: { ref, object: { type: "commit", sha } } };
      });
      githubClient.graphql.mockImplementation(async (_query, { input }) => {
        expect(input.expectedHeadOid).toBe(remoteHead);
        expect(input.message.body).toMatch(/^GH-AW-Publication-ID [0-9a-f-]+\n\n/);
        expect(input.message.body).toMatch(/Signed-off-by: Reviewer <reviewer@example\.com>\nCo-authored-by: Coauthor <coauthor@example\.com>$/);
        if (scenario !== "unchanged head") {
          const competing = scenario === "competing commit" || scenario === "competing after unchanged head";
          const message = competing ? "New change\n\nCommit body" : `${input.message.headline}\n\n${input.message.body}`;
          const firstOfTwo = (scenario === "two commits" || scenario === "transport changed after verification") && remoteHead === parent;
          let tree = git(["rev-parse", `${scenario === "different files" ? parent : firstOfTwo ? firstLocalHead : localHead}^{tree}`]);
          if (scenario === "resolved temporary ID") {
            const contents = Buffer.from(input.fileChanges.additions[0].contents, "base64");
            expect(contents.toString()).toBe("Fixes #42\n");
            fs.writeFileSync(path.join(workDir, changedPath), contents);
            git(["add", changedPath]);
            tree = git(["write-tree"]);
          }
          remoteHead = git(["commit-tree", tree, "-p", scenario === "wrong parent" ? localHead : remoteHead, "-m", message]);
          // The mock server updates the actual remote before losing the response.
          git(["push", "origin", `${remoteHead}:${ref}`]);
          if (firstOfTwo && scenario === "two commits") return { createCommitOnBranch: { commit: { oid: remoteHead } } };
        }
        throw acknowledgmentError;
      });
      githubClient.rest.git.getCommit.mockImplementation(async ({ commit_sha }) => ({
        data: {
          sha: commit_sha,
          tree: { sha: git(["rev-parse", `${commit_sha}^{tree}`], bareDir) },
          parents: git(["show", "-s", "--format=%P", commit_sha], bareDir)
            .split(" ")
            .filter(Boolean)
            .map(sha => ({ sha })),
          message: git(["show", "-s", "--format=%B", commit_sha], bareDir),
          verification: { verified: scenario !== "unverified signature" },
        },
      }));
      githubClient.rest.git.getTree = vi.fn(async ({ tree_sha }) => ({
        data: {
          sha: tree_sha,
          truncated: false,
          tree: git(["ls-tree", "-r", "-t", tree_sha], bareDir)
            .split("\n")
            .filter(Boolean)
            .map(line => {
              const [metadata, path] = line.split("\t");
              const [mode, type, sha] = metadata.split(" ");
              return { path, sha, mode, type };
            }),
        },
      }));
      const claim = hasClaim ? signedClaimFixture(undefined, "create_pull_request") : null;
      const effects = [];
      let lookupsAfterBranchCreated = 0;
      if (claim)
        githubClient.rest.repos = {
          get: vi.fn(async () => {
            if (branchCreated && ++lookupsAfterBranchCreated === 2 && scenario === "Claim preflight") throw acknowledgmentError;
            return { data: { id: 7, full_name: REPOSITORY } };
          }),
        };

      const publish = () =>
        pushSignedCommits({
          githubClient: claim ? wrapClaimEffectClient(githubClient, { claim_handle: claim.claim_handle, authorize: claim.authorize }) : githubClient,
          owner,
          repo: repoName,
          branch,
          baseRef: "origin/main",
          cwd: workDir,
          requireAbsentBranch: true,
          resolvedTemporaryIds: { aw_issue1: { repo: "test-owner/test-repo", number: 42 } },
          onRecoveredCommit: recovered,
          assertTransportUnchanged: () => {
            if (scenario === "transport changed after verification" && headReads >= 2) throw new Error("SECURITY: transport changed");
          },
        });
      const publication = claim ? withClaimExecution({ ...claim, effects }, () => withClaimOutputType("create_pull_request", publish)) : publish();
      if (["lost acknowledgment", "two commits", "Claim receipt", "resolved temporary ID", "delayed visibility", "timeout status", "connection reset code", "response body timeout"].includes(scenario)) {
        const published = await publication;
        expect(published).toBe(remoteHead);
        expect(published).not.toBe(localHead);
        expect(recovered).toHaveBeenCalledOnce();
      } else if (scenario === "Claim preflight") {
        await expect(publication).rejects.toThrow("repository lookup failed");
        await expect(publication).rejects.not.toHaveProperty("operation_outcome", "indeterminate");
        expect(recovered).not.toHaveBeenCalled();
        expect(githubClient.rest.git.getRef).not.toHaveBeenCalled();
      } else if (scenario === "transport changed after verification") {
        await expect(publication).rejects.toThrow("SECURITY: transport changed");
        expect(recovered).not.toHaveBeenCalled();
        expect(githubClient.rest.git.getRef).toHaveBeenCalledTimes(2);
      } else {
        await expect(publication).rejects.toThrow("indeterminate");
        expect(recovered).not.toHaveBeenCalled();
      }
      if (scenario === "unchanged head") expect(githubClient.rest.git.getCommit).not.toHaveBeenCalled();
      if (scenario !== "Claim preflight") expect(githubClient.rest.git.getRef).toHaveBeenCalledWith({ owner, repo: repoName, ref: `heads/${branch}` });
      if (scenario === "delayed visibility") expect(githubClient.rest.git.getRef).toHaveBeenCalledTimes(4);
      if (scenario === "unchanged head") expect(githubClient.rest.git.getRef).toHaveBeenCalledTimes(3);
      if (scenario === "competing after unchanged head") expect(githubClient.rest.git.getRef).toHaveBeenCalledTimes(2);
      if (hasClaim && scenario !== "Claim preflight") {
        expect(effects.filter(effect => effect.kind === "graphql")).toEqual([
          expect.objectContaining({ branch_name: branch, expected_head_oid: parent, commit: remoteHead, operation: "createCommitOnBranch", outcome: "succeeded", output_type: "create_pull_request" }),
        ]);
      }
      if (scenario === "Claim preflight") expect(effects.filter(effect => effect.kind === "graphql")).toEqual([]);
      expect(githubClient.graphql).toHaveBeenCalledTimes(scenario === "Claim preflight" ? 0 : scenario === "two commits" ? 2 : 1);
      if (scenario === "two commits") expect(git(["rev-parse", ref], bareDir)).toBe(remoteHead);
      expect(githubClient.rest.git.createRef).toHaveBeenCalledOnce();
      expect(gitExec.mock.calls.some(([program, args]) => program === "git" && args[0] === "push")).toBe(false);
      expect(git(["rev-parse", ref], bareDir)).toBe(remoteHead);
    });

    it.each([
      Object.assign(new Error("Forbidden: .github/workflows/timeout.yml"), { status: 403, cause: Object.assign(new Error("connection reset"), { code: "ECONNRESET" }) }),
      new Error("Unable to determine if workflow can be created or updated due to timeout; `workflows` scope may be required."),
      Object.assign(new Error("GraphQL failure", { cause: new Error("Unable to determine if workflow can be created or updated due to timeout") }), { status: 502 }),
    ])("does not reconcile a definite rejection: $message", async rejection => {
      const branch = "signed-rejected";
      execGit(["checkout", "-b", branch], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "change.txt"), "change\n");
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "New change"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const gitExec = vi.spyOn(global.exec, "exec");
      const githubClient = makeMockGithubClient();
      githubClient.graphql.mockRejectedValue(rejection);
      githubClient.rest.git.getRef = vi.fn();

      await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch, baseRef: "origin/main", cwd: workDir, requireAbsentBranch: true })).rejects.toThrow(rejection.message);
      expect(githubClient.graphql).toHaveBeenCalledOnce();
      expect(githubClient.rest.git.getRef).not.toHaveBeenCalled();
      expect(gitExec.mock.calls.some(([program, args]) => program === "git" && args[0] === "push")).toBe(false);
    });
  });

  describe("replacing an existing PR branch", () => {
    const branch = "reusable-pr";
    const ref = `refs/heads/${branch}`;
    let oldHead;
    let githubClient;

    beforeEach(() => {
      execGit(["checkout", "-b", branch], { cwd: workDir });
      execGit(["commit", "--allow-empty", "-m", "Previous PR"], { cwd: workDir });
      oldHead = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      execGit(["push", "origin", branch], { cwd: workDir });
      execGit(["reset", "--hard", "origin/main"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "change.txt"), "replacement\n");
      execGit(["add", "change.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Replacement change"], { cwd: workDir });
      execGit(["commit", "--allow-empty", "-m", "Second commit"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      githubClient = makeMockGithubClient();
      githubClient.rest.repos = { get: vi.fn().mockResolvedValue({ data: { default_branch: "main", node_id: "R_test" } }) };
    });

    const remoteHead = () => execGit(["rev-parse", ref], { cwd: bareDir }).stdout.trim();
    const pushReplacement = options => pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch, baseRef: "origin/main", cwd: workDir, expectedRemoteHead: oldHead, ...options });

    it.each(["graphql", "rest"])("replays on a temporary branch using %s and promotes only the finished tip", async initialCommit => {
      const signedTip = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      execGit(["fetch", workDir, "HEAD"], { cwd: bareDir });
      githubClient.graphql.mockImplementation(async (query, { input }) => {
        if (query.includes("mutation($input: UpdateRefsInput!")) {
          const [{ name, beforeOid, afterOid }] = input.refUpdates;
          if (afterOid === "0".repeat(40)) {
            expect(remoteHead()).toBe(signedTip);
            expect(name).toBe(githubClient.rest.git.createRef.mock.calls[0][0].ref);
            expect(beforeOid).toBe(signedTip);
            return { updateRefs: { clientMutationId: null } };
          }
          expect(remoteHead()).toBe(oldHead);
          expect(input).toEqual({ repositoryId: "R_test", refUpdates: [{ name: ref, beforeOid: oldHead, afterOid: signedTip, force: true }] });
          execGit(["update-ref", name, afterOid, beforeOid], { cwd: bareDir });
          return { updateRefs: { clientMutationId: null } };
        }
        expect(remoteHead()).toBe(oldHead);
        expect(input.branch.branchName).toMatch(/^gh-aw-recreate-/);
        return { createCommitOnBranch: { commit: { oid: signedTip } } };
      });

      await expect(pushReplacement({ initialCommit })).resolves.toBe(signedTip);
      expect(remoteHead()).toBe(signedTip);
      const tempRef = githubClient.rest.git.createRef.mock.calls[0][0].ref;
      expect(tempRef).toMatch(/^refs\/heads\/gh-aw-recreate-/);
      expect(githubClient.graphql).toHaveBeenCalledTimes(initialCommit === "graphql" ? 4 : 3);
    });

    it("leaves the old ref intact when policy validation refuses the replay", async () => {
      await expect(pushReplacement({ validationConfig: { allowed_files: ["README.md"] } })).rejects.toThrow("refusing unsigned push");
      expect(remoteHead()).toBe(oldHead);
      expect(githubClient.rest.git.createRef).not.toHaveBeenCalled();
      expect(githubClient.graphql).not.toHaveBeenCalled();
    });

    it.each(["replay", "promotion"])("keeps the existing branch when signed %s fails", async phase => {
      githubClient.graphql.mockResolvedValueOnce({ createCommitOnBranch: { commit: { oid: "c".repeat(40) } } });
      if (phase === "promotion") githubClient.graphql.mockResolvedValueOnce({ createCommitOnBranch: { commit: { oid: "d".repeat(40) } } });
      githubClient.graphql.mockRejectedValueOnce(new Error("repository refused the update"));

      await expect(pushReplacement({})).rejects.toThrow("repository refused the update");
      expect(remoteHead()).toBe(oldHead);
      expect(githubClient.graphql).toHaveBeenCalledTimes(phase === "replay" ? 3 : 4);
      expect(githubClient.graphql).toHaveBeenLastCalledWith(expect.stringContaining("updateRefs"), {
        input: { repositoryId: "R_test", refUpdates: [{ name: expect.stringMatching(/^refs\/heads\/gh-aw-recreate-/), beforeOid: (phase === "replay" ? "c" : "d").repeat(40), afterOid: "0".repeat(40), force: true }] },
      });
    });

    it("leaves the existing ref intact when the final policy check fails", async () => {
      githubClient.graphql.mockImplementation(async query => {
        if (query.includes("UpdateRefsInput")) return { updateRefs: { clientMutationId: null } };
        return { createCommitOnBranch: { commit: { oid: "c".repeat(40) } } };
      });
      await expect(
        pushReplacement({
          beforeBranchUpdate: async () => {
            throw new Error("policy changed");
          },
        })
      ).rejects.toThrow("policy changed");
      expect(remoteHead()).toBe(oldHead);
      expect(githubClient.graphql.mock.calls.filter(([query]) => query.includes("UpdateRefsInput"))).toHaveLength(1);
    });

    it("replaces diverged history using a lease when signing is disabled", async () => {
      const newHead = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      await expect(pushReplacement({ signedCommits: false })).resolves.toBe(newHead);
      expect(remoteHead()).toBe(newHead);
    });

    it("refuses an unsigned replacement after the remote head moves", async () => {
      const newRemoteHead = execGit(["rev-parse", "main"], { cwd: bareDir }).stdout.trim();
      execGit(["update-ref", ref, newRemoteHead], { cwd: bareDir });
      await expect(pushReplacement({ signedCommits: false })).rejects.toThrow("stale info");
      expect(remoteHead()).toBe(newRemoteHead);
    });

    it("does not adopt a concurrently created branch for an unsigned push", async () => {
      await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch, baseRef: "origin/main", cwd: workDir, signedCommits: false, requireAbsentBranch: true })).rejects.toThrow();
      expect(remoteHead()).toBe(oldHead);
    });

    it.each(["graphql", "rest"])("does not adopt a concurrently created branch after signed %s replay", async initialCommit => {
      githubClient.graphql.mockImplementation(async query => {
        if (query.includes("UpdateRefsInput")) return { updateRefs: { clientMutationId: null } };
        return { createCommitOnBranch: { commit: { oid: "c".repeat(40) } } };
      });
      githubClient.rest.git.createRef.mockImplementation(async ({ ref: target }) => {
        if (target === ref) throw new Error("Reference already exists");
        return { data: {} };
      });
      await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch, baseRef: "origin/main", cwd: workDir, requireAbsentBranch: true, initialCommit })).rejects.toThrow("already exists");
      expect(remoteHead()).toBe(oldHead);
      expect(githubClient.rest.git.createRef.mock.calls.at(-1)[0].ref).toBe(ref);
      expect(githubClient.graphql).not.toHaveBeenCalled();
    });

    it("keeps the existing branch when the remote refuses an unsigned replacement", async () => {
      execGit(["config", "receive.denyNonFastForwards", "true"], { cwd: bareDir });
      await expect(pushReplacement({ signedCommits: false })).rejects.toThrow("denying non-fast-forward");
      expect(remoteHead()).toBe(oldHead);
    });

    it("does not allow force-updating the default branch", async () => {
      githubClient.rest.repos.get.mockResolvedValue({ data: { default_branch: branch, node_id: "R_test" } });
      await expect(pushReplacement({ signedCommits: false })).rejects.toThrow("default branch");
      expect(remoteHead()).toBe(oldHead);
    });
  });

  // ──────────────────────────────────────────────────────
  // Happy path – GraphQL succeeds
  // ──────────────────────────────────────────────────────

  it("rejects an invalid initial commit API before any remote write", async () => {
    const githubClient = makeMockGithubClient();
    await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch: "invalid-mode", baseRef: "origin/main", cwd: workDir, initialCommit: "invalid" })).rejects.toThrow("initial-commit must be");
    expect(githubClient.rest.git.createRef).not.toHaveBeenCalled();
    expect(githubClient.rest.git.createCommit).not.toHaveBeenCalled();
    expect(githubClient.graphql).not.toHaveBeenCalled();
  });

  describe("Claim-scoped signed replay", () => {
    const repository = { repository: REPOSITORY, host: "github.com", repository_id: "7" };

    it.each([true, false])("creates a new branch only for an authorized Claim (authorized: %s)", async authorized => {
      const branch = "claim-new-branch";
      execGit(["checkout", "-b", branch], { cwd: workDir });
      fs.mkdirSync(path.join(workDir, "eslint-factory"));
      fs.writeFileSync(path.join(workDir, "eslint-factory/rule.ts"), "export {};\n");
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "Add permitted rule"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const source = makeMockGithubClient();
      source.rest.repos = { get: vi.fn(async () => ({ data: { id: 7, full_name: REPOSITORY } })) };
      const scope = signedClaimFixture();
      if (!authorized) scope.authorize.mockImplementation(async request => ({ claim_handle: request.claim_handle, authorized: false, state: "unbound" }));
      const replay = () =>
        withClaimExecution(scope, () =>
          pushSignedCommits({
            githubClient: wrapClaimEffectClient(source, { claim_handle: scope.claim_handle }),
            owner: "owner",
            repo: "repo",
            branch,
            baseRef: "origin/main",
            cwd: workDir,
            allowGitPushFallback: false,
            initialCommit: "rest",
          })
        );
      if (authorized) {
        await expect(replay()).resolves.toBe("signed-oid-abc123");
        expect(source.rest.git.createRef).toHaveBeenCalledOnce();
        expect(source.rest.git.createCommit).toHaveBeenCalledOnce();
        expect(source.graphql).not.toHaveBeenCalled();
      } else {
        await expect(replay()).rejects.toThrow(/not open/);
        expect(source.rest.git.createRef).not.toHaveBeenCalled();
        expect(source.graphql).not.toHaveBeenCalled();
      }
    });

    it.each([1, 2])("signs a 129-file commit in a %i-commit replay without unsigned fallback", async commitCount => {
      const branch = "claim-large-replay";
      execGit(["checkout", "-b", branch], { cwd: workDir });
      execGit(["push", "-u", "origin", branch], { cwd: workDir });
      for (let commit = 0; commit < commitCount; commit++) {
        const count = commit === commitCount - 1 ? 129 : 1;
        for (let index = 0; index < count; index++) fs.writeFileSync(path.join(workDir, `file-${index}.ts`), `export const revision = ${commit};\n`);
        execGit(["add", "."], { cwd: workDir });
        execGit(["commit", "-m", `Replay commit ${commit + 1}`], { cwd: workDir });
      }
      global.exec = makeRealExec(workDir);
      const source = makeMockGithubClient();
      source.graphql.mockImplementation(async () => ({ createCommitOnBranch: { commit: { oid: `signed-oid-${source.graphql.mock.calls.length}` } } }));
      source.rest.repos = { get: vi.fn(async () => ({ data: { id: 7, full_name: REPOSITORY } })) };
      const scope = signedClaimFixture([repository]);
      const initialRemote = execGit(["rev-parse", `refs/heads/${branch}`], { cwd: bareDir }).stdout.trim();
      await expect(
        withClaimExecution(scope, () =>
          pushSignedCommits({
            githubClient: wrapClaimEffectClient(source, { claim_handle: scope.claim_handle }),
            owner: "owner",
            repo: "repo",
            branch,
            baseRef: "origin/main",
            cwd: workDir,
            validationConfig: { max_patch_files: 200 },
          })
        )
      ).resolves.toBe(`signed-oid-${commitCount}`);
      expect(source.graphql).toHaveBeenCalledTimes(commitCount);
      expect(source.graphql.mock.calls[commitCount - 1][1].input.fileChanges.additions).toHaveLength(129);
      if (commitCount === 2) expect(source.graphql.mock.calls[1][1].input.expectedHeadOid).toBe("signed-oid-1");
      expect(source.rest.repos.get).toHaveBeenCalledTimes(2 * commitCount);
      const authorizedPaths = scope.authorize.mock.calls.filter(([request]) => request.resource?.path).map(([request]) => request.resource.path);
      for (let index = 0; index < 129; index++) expect(authorizedPaths).toContain(`file-${index}.ts`);
      expect(execGit(["rev-parse", `refs/heads/${branch}`], { cwd: bareDir }).stdout.trim()).toBe(initialRemote);
      expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("falling back to git push"));
    });

    it.each([0, 1])("preflights an oversized native payload after %i valid commits without writes or fallback", async validCommits => {
      const branch = "claim-oversized-replay";
      execGit(["checkout", "-b", branch], { cwd: workDir });
      for (let index = 0; index <= validCommits; index++) {
        fs.writeFileSync(path.join(workDir, "file.ts"), `revision ${index}\n`);
        execGit(["add", "."], { cwd: workDir });
        execGit(["commit", "-m", `Replay commit ${index + 1}`], { cwd: workDir });
      }
      const oversizedSha = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      const realExec = makeRealExec(workDir);
      global.exec = {
        ...realExec,
        getExecOutput: async (program, args, options) => {
          if (args[0] === "diff-tree" && args.includes(oversizedSha)) {
            const lines = Array.from({ length: 4097 }, (_, index) => `:100644 000000 ${"a".repeat(40)} ${"0".repeat(40)} D\tfile-${index}.ts`);
            return { exitCode: 0, stdout: lines.join("\n"), stderr: "" };
          }
          return realExec.getExecOutput(program, args, options);
        },
      };
      const source = makeMockGithubClient();
      await expect(pushSignedCommits({ githubClient: source, owner: "test-owner", repo: "test-repo", branch, baseRef: "origin/main", cwd: workDir })).rejects.toThrow("4096 native file-change bound");
      expect(source.rest.git.createRef).not.toHaveBeenCalled();
      expect(source.graphql).not.toHaveBeenCalled();
      expect(execGit(["ls-remote", bareDir, `refs/heads/${branch}`], { cwd: workDir }).stdout.trim()).toBe("");
      expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("falling back to git push"));
    });

    it("preflights the combined Claim paths for a replacement before staging commits", async () => {
      const branch = "claim-replacement-path-bound";
      execGit(["checkout", "-b", branch], { cwd: workDir });
      execGit(["commit", "--allow-empty", "-m", "Original PR"], { cwd: workDir });
      const originalHead = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      execGit(["push", "-u", "origin", branch], { cwd: workDir });
      execGit(["reset", "--hard", "origin/main"], { cwd: workDir });
      for (let index = 0; index < 2; index++) execGit(["commit", "--allow-empty", "-m", `Replacement ${index}`], { cwd: workDir });
      const replayShas = execGit(["rev-list", "--reverse", "origin/main..HEAD"], { cwd: workDir }).stdout.trim().split("\n");
      const realExec = makeRealExec(workDir);
      global.exec = {
        ...realExec,
        getExecOutput: async (program, args, options) => {
          if (program === "git" && args[0] === "diff-tree") {
            const count = args[3] === replayShas[0] ? 2050 : 2047;
            const lines = Array.from({ length: count }, (_, index) => `:100644 000000 ${"a".repeat(40)} ${"0".repeat(40)} D\t${args[3] === replayShas[0] ? "first" : "second"}-${index}.ts`);
            return { exitCode: 0, stdout: lines.join("\n"), stderr: "" };
          }
          return realExec.getExecOutput(program, args, options);
        },
      };
      const githubClient = makeMockGithubClient();
      githubClient.rest.repos = { get: vi.fn(async () => ({ data: { default_branch: "main", node_id: "R_test", id: 7, full_name: REPOSITORY } })) };
      const scope = signedClaimFixture([repository]);

      await expect(
        withClaimExecution(scope, () =>
          pushSignedCommits({
            githubClient: wrapClaimEffectClient(githubClient, { claim_handle: scope.claim_handle }),
            owner: "owner",
            repo: "repo",
            branch,
            baseRef: "origin/main",
            cwd: workDir,
            expectedRemoteHead: originalHead,
            allowGitPushFallback: false,
          })
        )
      ).rejects.toThrow("4096 distinct Claim resource path bound");

      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(githubClient.rest.git.createRef).not.toHaveBeenCalled();
      expect(execGit(["rev-parse", `refs/heads/${branch}`], { cwd: bareDir }).stdout.trim()).toBe(originalHead);
      expect(execGit(["for-each-ref", "--format=%(refname)", "refs/heads/gh-aw-recreate-"], { cwd: bareDir }).stdout).toBe("");
    });
  });

  describe("GraphQL signed commits (happy path)", () => {
    it("refuses a ledger mutation against a remote head newer than the validated base", async () => {
      execGit(["checkout", "-b", "ledger-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "ledger.jsonl"), "{}\n");
      execGit(["add", "ledger.jsonl"], { cwd: workDir });
      execGit(["commit", "-m", "Concurrent writer"], { cwd: workDir });
      execGit(["push", "-u", "origin", "ledger-branch"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();
      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "ledger-branch",
          baseRef: "origin/main",
          cwd: workDir,
          allowGitPushFallback: false,
          requireBaseRefMatch: true,
        })
      ).rejects.toThrow(/branch ledger-branch moved from [0-9a-f]{40} to [0-9a-f]{40}/);
      expect(githubClient.graphql).not.toHaveBeenCalled();
    });

    it("refuses to recreate a deleted branch when the base must match", async () => {
      execGit(["checkout", "-b", "deleted-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "memory.jsonl"), "{}\n");
      execGit(["add", "memory.jsonl"], { cwd: workDir });
      execGit(["commit", "-m", "Save"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch: "deleted-branch", baseRef: "origin/main", cwd: workDir, requireBaseRefMatch: true })).rejects.toThrow(
        /branch deleted-branch moved from [0-9a-f]{40} to no readable head/
      );
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(githubClient.rest.git.createRef).not.toHaveBeenCalled();
      expect(execGit(["ls-remote", bareDir, "refs/heads/deleted-branch"], { cwd: workDir }).stdout.trim()).toBe("");
    });

    it("keeps the unsigned fallback from undoing a reset made during the signed push", async () => {
      const resetTarget = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      execGit(["checkout", "-b", "memory-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "base.txt"), "base\n");
      execGit(["add", "base.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Base"], { cwd: workDir });
      execGit(["push", "-u", "origin", "memory-branch"], { cwd: workDir });
      const baseRef = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      fs.writeFileSync(path.join(workDir, "memory.jsonl"), "{}\n");
      execGit(["add", "memory.jsonl"], { cwd: workDir });
      execGit(["commit", "-m", "Save"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();
      githubClient.graphql = vi.fn(async () => {
        execGit(["push", "--force", "origin", `${resetTarget}:refs/heads/memory-branch`], { cwd: workDir });
        throw new Error("GraphQL unavailable");
      });

      await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch: "memory-branch", baseRef, cwd: workDir, requireBaseRefMatch: true })).rejects.toThrow(/git push failed/);
      expect(execGit(["ls-remote", bareDir, "refs/heads/memory-branch"], { cwd: workDir }).stdout.split(/\s+/)[0]).toBe(resetTarget);
    });

    it("should call GraphQL for a single new commit", async () => {
      // Create a feature branch with one new file
      execGit(["checkout", "-b", "feature-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "hello.txt"), "Hello World\n");
      execGit(["add", "hello.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add hello.txt"], { cwd: workDir });
      // Push the branch so ls-remote can resolve its OID
      execGit(["push", "-u", "origin", "feature-branch"], { cwd: workDir });

      const realExec = makeRealExec(workDir);
      const execOptions = [];
      global.exec = {
        getExecOutput: async (...args) => {
          execOptions.push(args[2]);
          return realExec.getExecOutput(...args);
        },
        exec: async (...args) => {
          execOptions.push(args[2]);
          return realExec.exec(...args);
        },
      };
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "feature-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      expect(execOptions.every(options => options.silent)).toBe(true);
      // Verify the mutation query targets createCommitOnBranch
      const [query, variables] = githubClient.graphql.mock.calls[0];
      expect(query).toContain("createCommitOnBranch");
      expect(query).toContain("CreateCommitOnBranchInput");
      // Verify the input structure
      expect(variables.input.branch.branchName).toBe("feature-branch");
      expect(variables.input.branch.repositoryNameWithOwner).toBe("test-owner/test-repo");
      expect(variables.input.message.headline).toBe("Add hello.txt");
      // hello.txt should appear in additions with base64 content
      expect(variables.input.fileChanges.additions).toHaveLength(1);
      expect(variables.input.fileChanges.additions[0].path).toBe("hello.txt");
      expect(Buffer.from(variables.input.fileChanges.additions[0].contents, "base64").toString()).toBe("Hello World\n");
    });

    it("should resolve temporary ID references in text file contents before GraphQL replay", async () => {
      execGit(["checkout", "-b", "temp-id-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "quarantine.cs"), '[QuarantinedTest("https://github.com/test-owner/test-repo/issues/#aw_test1")]\n// linked: #aw_test1\n');
      execGit(["add", "quarantine.cs"], { cwd: workDir });
      execGit(["commit", "-m", "Add quarantine reference"], { cwd: workDir });
      execGit(["push", "-u", "origin", "temp-id-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "temp-id-branch",
        baseRef: "origin/main",
        cwd: workDir,
        resolvedTemporaryIds: {
          aw_test1: { repo: "test-owner/test-repo", number: 66708 },
        },
        currentRepo: "test-owner/test-repo",
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const additions = githubClient.graphql.mock.calls[0][1].input.fileChanges.additions;
      expect(additions).toHaveLength(1);
      const resolvedContent = Buffer.from(additions[0].contents, "base64").toString();
      expect(resolvedContent).toContain("https://github.com/test-owner/test-repo/issues/66708");
      expect(resolvedContent).toContain("#66708");
      expect(resolvedContent).not.toContain("#aw_test1");
    });

    it("should preserve malformed temporary ID candidates and emit warning", async () => {
      execGit(["checkout", "-b", "temp-id-malformed-candidate-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "quarantine.cs"), "// malformed link: #aw_test-id\n");
      execGit(["add", "quarantine.cs"], { cwd: workDir });
      execGit(["commit", "-m", "Add malformed temporary ID reference"], { cwd: workDir });
      execGit(["push", "-u", "origin", "temp-id-malformed-candidate-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "temp-id-malformed-candidate-branch",
        baseRef: "origin/main",
        cwd: workDir,
        resolvedTemporaryIds: {
          aw_test: { repo: "test-owner/test-repo", number: 66708 },
        },
        currentRepo: "test-owner/test-repo",
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const additions = githubClient.graphql.mock.calls[0][1].input.fileChanges.additions;
      const replayedContent = Buffer.from(additions[0].contents, "base64").toString();
      expect(replayedContent).toContain("#aw_test-id");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Malformed temporary ID reference '#aw_test-id'"));
    });

    it("should ignore invalid resolved temporary ID numbers instead of replacing with NaN", async () => {
      execGit(["checkout", "-b", "temp-id-invalid-number-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "quarantine.cs"), "// linked: #aw_test2\n");
      execGit(["add", "quarantine.cs"], { cwd: workDir });
      execGit(["commit", "-m", "Add temporary ID with invalid map entry"], { cwd: workDir });
      execGit(["push", "-u", "origin", "temp-id-invalid-number-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "temp-id-invalid-number-branch",
        baseRef: "origin/main",
        cwd: workDir,
        resolvedTemporaryIds: {
          aw_test2: { repo: "test-owner/test-repo", number: "not-a-number" },
        },
        currentRepo: "test-owner/test-repo",
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const additions = githubClient.graphql.mock.calls[0][1].input.fileChanges.additions;
      const replayedContent = Buffer.from(additions[0].contents, "base64").toString();
      expect(replayedContent).toContain("#aw_test2");
      expect(replayedContent).not.toContain("#NaN");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("ignoring invalid resolved temporary ID number for 'aw_test2'"));
    });

    it("should call GraphQL once per commit for multiple new commits", async () => {
      execGit(["checkout", "-b", "multi-commit-branch"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "file-a.txt"), "File A\n");
      execGit(["add", "file-a.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add file-a.txt"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "file-b.txt"), "File B\n");
      execGit(["add", "file-b.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add file-b.txt"], { cwd: workDir });

      execGit(["push", "-u", "origin", "multi-commit-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "multi-commit-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(2);
      const headlines = githubClient.graphql.mock.calls.map(c => c[1].input.message.headline);
      expect(headlines).toEqual(["Add file-a.txt", "Add file-b.txt"]);
    });

    it("each commit in a series should carry its own file content, not the working-tree tip", async () => {
      // Regression test for the bug where fs.readFileSync always read from the
      // working tree (HEAD), so intermediate commits A and B would contain the
      // content of C when A→B→C were replayed.
      execGit(["checkout", "-b", "versioned-branch"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "data.txt"), "version A\n");
      execGit(["add", "data.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Version A"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "data.txt"), "version B\n");
      execGit(["add", "data.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Version B"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "data.txt"), "version C\n");
      execGit(["add", "data.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Version C"], { cwd: workDir });

      execGit(["push", "-u", "origin", "versioned-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "versioned-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(3);
      const calls = githubClient.graphql.mock.calls.map(c => c[1].input);

      // Each commit must carry its own version of data.txt, not the working-tree tip (C)
      expect(Buffer.from(calls[0].fileChanges.additions[0].contents, "base64").toString()).toBe("version A\n");
      expect(Buffer.from(calls[1].fileChanges.additions[0].contents, "base64").toString()).toBe("version B\n");
      expect(Buffer.from(calls[2].fileChanges.additions[0].contents, "base64").toString()).toBe("version C\n");
    });

    it("should include deletions when files are removed in a commit", async () => {
      execGit(["checkout", "-b", "delete-branch"], { cwd: workDir });

      // First add a file, push, then delete it
      fs.writeFileSync(path.join(workDir, "to-delete.txt"), "Will be deleted\n");
      execGit(["add", "to-delete.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add file to delete"], { cwd: workDir });
      execGit(["push", "-u", "origin", "delete-branch"], { cwd: workDir });

      // Now delete the file
      fs.unlinkSync(path.join(workDir, "to-delete.txt"));
      execGit(["add", "-u"], { cwd: workDir });
      execGit(["commit", "-m", "Delete file"], { cwd: workDir });
      execGit(["push", "origin", "delete-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "delete-branch",
        // Only replay the delete commit
        baseRef: "delete-branch^",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const callArg = githubClient.graphql.mock.calls[0][1].input;
      expect(callArg.fileChanges.deletions).toEqual([{ path: "to-delete.txt" }]);
      expect(callArg.fileChanges.additions).toHaveLength(0);
    });

    it("should handle commit with no file changes (empty commit)", async () => {
      execGit(["checkout", "-b", "empty-diff-branch"], { cwd: workDir });
      execGit(["push", "-u", "origin", "empty-diff-branch"], { cwd: workDir });

      // Allow an empty commit
      execGit(["commit", "--allow-empty", "-m", "Empty commit"], { cwd: workDir });
      execGit(["push", "origin", "empty-diff-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "empty-diff-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const callArg = githubClient.graphql.mock.calls[0][1].input;
      expect(callArg.fileChanges.additions).toHaveLength(0);
      expect(callArg.fileChanges.deletions).toHaveLength(0);
    });

    it("should do nothing when there are no new commits", async () => {
      execGit(["checkout", "-b", "no-commits-branch"], { cwd: workDir });
      execGit(["push", "-u", "origin", "no-commits-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      // baseRef points to the same HEAD – no commits to replay
      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "no-commits-branch",
        baseRef: "origin/no-commits-branch",
        cwd: workDir,
      });

      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("no new commits"));
    });
  });

  // ──────────────────────────────────────────────────────
  // New branch – branch does not yet exist on remote
  // ──────────────────────────────────────────────────────

  describe("new branch (does not exist on remote)", () => {
    it("uses a lease so deletion after the unsigned existence probe cannot recreate a PR branch", async () => {
      execGit(["checkout", "-b", "leased-pr"], { cwd: workDir });
      execGit(["push", "origin", "leased-pr"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "change.txt"), "change\n");
      execGit(["add", "change.txt"], { cwd: workDir });
      execGit(["commit", "-m", "PR change"], { cwd: workDir });
      const realExec = makeRealExec(workDir);
      global.exec = {
        ...realExec,
        getExecOutput: async (program, args, options) => {
          if (program === "git" && args[0] === "push") execGit(["update-ref", "-d", "refs/heads/leased-pr"], { cwd: bareDir });
          return realExec.getExecOutput(program, args, options);
        },
      };
      await expect(
        pushSignedCommits({
          githubClient: makeMockGithubClient(),
          owner: "test-owner",
          repo: "test-repo",
          branch: "leased-pr",
          baseRef: "origin/main",
          cwd: workDir,
          signedCommits: false,
          requireExistingBranch: true,
        })
      ).rejects.toThrow("git push failed");
      expect(execGit(["ls-remote", "origin", "refs/heads/leased-pr"], { cwd: workDir }).stdout.trim()).toBe("");
    });

    it.each([true, false])("does not recreate a deleted PR branch (signed: %s)", async signedCommits => {
      execGit(["checkout", "-b", "deleted-pr-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "change.txt"), "change\n");
      execGit(["add", "change.txt"], { cwd: workDir });
      execGit(["commit", "-m", "PR change"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();
      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "deleted-pr-branch",
          baseRef: "origin/main",
          cwd: workDir,
          signedCommits,
          requireExistingBranch: true,
        })
      ).rejects.toThrow("refusing to recreate");
      expect(githubClient.rest.git.createRef).not.toHaveBeenCalled();
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(execGit(["ls-remote", "origin", "refs/heads/deleted-pr-branch"], { cwd: workDir }).stdout.trim()).toBe("");
    });

    it.each([undefined, "graphql"])("creates a new branch at the base before its first GraphQL commit (%s)", async initialCommit => {
      execGit(["checkout", "-b", "graphql-initial"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "new-file.txt"), "New file content\n");
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "Add new-file.txt", "-m", "Commit body\n\nSigned-off-by: Reviewer <reviewer@example.com>\nCo-authored-by: Coauthor <coauthor@example.com>"], { cwd: workDir });
      const baseOid = execGit(["rev-parse", "origin/main"], { cwd: workDir }).stdout.trim();
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch: "graphql-initial", baseRef: "origin/main", cwd: workDir, initialCommit, requireAbsentBranch: true })).resolves.toBe("signed-oid-abc123");

      expect(githubClient.rest.git.createRef).toHaveBeenCalledExactlyOnceWith({ owner: "test-owner", repo: "test-repo", ref: "refs/heads/graphql-initial", sha: baseOid });
      expect(githubClient.rest.git.createCommit).not.toHaveBeenCalled();
      expect(githubClient.rest.git.createTree).not.toHaveBeenCalled();
      expect(githubClient.rest.git.createBlob).not.toHaveBeenCalled();
      expect(githubClient.graphql).toHaveBeenCalledOnce();
      expect(githubClient.graphql.mock.calls[0][1].input.expectedHeadOid).toBe(baseOid);
      expect(githubClient.graphql.mock.calls[0][1].input.message.body).toMatch(/^GH-AW-Publication-ID [0-9a-f-]+\n\nCommit body\n\nSigned-off-by: Reviewer <reviewer@example\.com>\nCo-authored-by: Coauthor <coauthor@example\.com>$/);
      expect(githubClient.rest.git.createRef.mock.invocationCallOrder[0]).toBeLessThan(githubClient.graphql.mock.invocationCallOrder[0]);
    });

    it("creates the first signed commit before publishing a new branch (single commit)", async () => {
      // Create a local branch with one commit but do NOT push it
      execGit(["checkout", "-b", "new-unpushed-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "new-file.txt"), "New file content\n");
      execGit(["add", "new-file.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add new-file.txt"], { cwd: workDir });

      // Capture the local parent OID (main HEAD before the new commit)
      const expectedParentOid = execGit(["rev-parse", "HEAD^"], { cwd: workDir }).stdout.trim();

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      const result = await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "new-unpushed-branch",
        initialCommit: "rest",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(result).toBe("signed-oid-abc123");
      expect(githubClient.rest.git.createCommit).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        message: "Add new-file.txt",
        tree: "tree-oid",
        parents: [expectedParentOid],
      });
      expect(githubClient.rest.git.createBlob).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        content: Buffer.from("New file content\n").toString("base64"),
        encoding: "base64",
      });
      expect(githubClient.rest.git.createTree).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        base_tree: execGit(["rev-parse", `${expectedParentOid}^{tree}`], { cwd: workDir }).stdout.trim(),
        tree: [{ path: "new-file.txt", mode: "100644", type: "blob", sha: "blob-oid" }],
      });
      expect(githubClient.rest.git.createRef).toHaveBeenCalledTimes(1);
      expect(githubClient.rest.git.createRef).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        ref: "refs/heads/new-unpushed-branch",
        sha: "signed-oid-abc123",
      });
      expect(githubClient.rest.git.createCommit.mock.invocationCallOrder[0]).toBeLessThan(githubClient.rest.git.createRef.mock.invocationCallOrder[0]);
      expect(githubClient.graphql).not.toHaveBeenCalled();
      // Verify the info log was emitted
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("not yet on the remote"));
    });

    it("should ignore an injected baseRef boundary commit in rev-list output", async () => {
      execGit(["checkout", "-b", "new-boundary-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "boundary-file.txt"), "Boundary file content\n");
      execGit(["add", "boundary-file.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add boundary-file.txt"], { cwd: workDir });

      const baseRefOid = execGit(["rev-parse", "origin/main"], { cwd: workDir }).stdout.trim();
      const newCommitOid = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

      const realExec = makeRealExec(workDir);
      global.exec = {
        ...realExec,
        getExecOutput: vi.fn(async (program, args, opts = {}) => {
          if (program === "git" && args[0] === "rev-list" && args[1] === "--parents") {
            return {
              exitCode: 0,
              stdout: `${baseRefOid}\n${newCommitOid} ${baseRefOid}\n`,
              stderr: "",
            };
          }
          return realExec.getExecOutput(program, args, opts);
        }),
      };
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "new-boundary-branch",
        initialCommit: "rest",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.rest.git.createRef).toHaveBeenCalledTimes(1);
      expect(githubClient.rest.git.createRef).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        ref: "refs/heads/new-boundary-branch",
        sha: "signed-oid-abc123",
      });
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(githubClient.rest.git.createCommit).toHaveBeenCalledWith(expect.objectContaining({ message: "Add boundary-file.txt", parents: [baseRefOid] }));
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("baseRef boundary commit(s)"));
    });

    it("should drop injected baseRef boundary entries and replay only new commits in order", async () => {
      execGit(["checkout", "-b", "new-boundary-multi-branch"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "boundary-alpha.txt"), "Alpha boundary content\n");
      execGit(["add", "boundary-alpha.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add boundary-alpha.txt"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "boundary-beta.txt"), "Beta boundary content\n");
      execGit(["add", "boundary-beta.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add boundary-beta.txt"], { cwd: workDir });

      const baseRefOid = execGit(["rev-parse", "origin/main"], { cwd: workDir }).stdout.trim();
      const alphaCommitOid = execGit(["rev-parse", "HEAD~1"], { cwd: workDir }).stdout.trim();
      const betaCommitOid = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

      const realExec = makeRealExec(workDir);
      global.exec = {
        ...realExec,
        getExecOutput: vi.fn(async (program, args, opts = {}) => {
          if (program === "git" && args[0] === "rev-list" && args[1] === "--parents") {
            return {
              exitCode: 0,
              stdout: `${baseRefOid}\n${alphaCommitOid} ${baseRefOid}\n${betaCommitOid} ${alphaCommitOid}\n`,
              stderr: "",
            };
          }
          return realExec.getExecOutput(program, args, opts);
        }),
      };
      const githubClient = makeMockGithubClient({ oid: "signed-oid-first" });

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "new-boundary-multi-branch",
        initialCommit: "rest",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.rest.git.createRef).toHaveBeenCalledTimes(1);
      expect(githubClient.rest.git.createRef).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        ref: "refs/heads/new-boundary-multi-branch",
        sha: "signed-oid-first",
      });
      expect(githubClient.rest.git.createCommit).toHaveBeenCalledWith(expect.objectContaining({ message: "Add boundary-alpha.txt", parents: [baseRefOid] }));
      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      expect(githubClient.graphql.mock.calls[0][1].input.expectedHeadOid).toBe("signed-oid-first");
      const committedHeadlines = githubClient.graphql.mock.calls.map(call => call[1].input.message.headline);
      expect(committedHeadlines).toEqual(["Add boundary-beta.txt"]);

      const attemptedBoundaryParentResolution = global.exec.getExecOutput.mock.calls.some(([program, args]) => program === "git" && args[0] === "rev-parse" && args[1] === `${baseRefOid}^`);
      expect(attemptedBoundaryParentResolution).toBe(false);
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("dropped 1 baseRef boundary commit"));
    });

    it("should fall back to per-commit parent resolution when baseRef OID resolution fails", async () => {
      execGit(["checkout", "-b", "new-base-ref-failure-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "fallback-file.txt"), "Fallback content\n");
      execGit(["add", "fallback-file.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add fallback-file.txt"], { cwd: workDir });

      const newCommitOid = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      const expectedParentOid = execGit(["rev-parse", "HEAD^"], { cwd: workDir }).stdout.trim();

      const realExec = makeRealExec(workDir);
      global.exec = {
        ...realExec,
        getExecOutput: vi.fn(async (program, args, opts = {}) => {
          if (program === "git" && args[0] === "rev-parse" && args[1] === "origin/main^{commit}") {
            throw new Error("simulated rev-parse failure");
          }
          return realExec.getExecOutput(program, args, opts);
        }),
      };
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "new-base-ref-failure-branch",
        initialCommit: "rest",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("boundary-commit filter is disabled for this run"));
      expect(githubClient.rest.git.createRef).toHaveBeenCalledTimes(1);
      expect(githubClient.rest.git.createRef).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        ref: "refs/heads/new-base-ref-failure-branch",
        sha: "signed-oid-abc123",
      });
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(githubClient.rest.git.createCommit).toHaveBeenCalledWith(expect.objectContaining({ message: "Add fallback-file.txt", parents: [expectedParentOid] }));

      const hasPerCommitParentCall = global.exec.getExecOutput.mock.calls.some(([program, args]) => program === "git" && args[0] === "rev-parse" && args[1] === `${newCommitOid}^`);
      expect(hasPerCommitParentCall).toBe(true);
    });

    it("should create remote branch once then chain GraphQL OIDs for multiple commits on a new branch", async () => {
      // Create a local branch with two commits but do NOT push it
      execGit(["checkout", "-b", "new-multi-commit-branch"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "alpha.txt"), "Alpha\n");
      execGit(["add", "alpha.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add alpha.txt"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "beta.txt"), "Beta\n");
      execGit(["add", "beta.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add beta.txt"], { cwd: workDir });

      // The parent OID of the first commit is main's HEAD (two commits back from current)
      const expectedParentOid = execGit(["rev-parse", "HEAD^^"], { cwd: workDir }).stdout.trim();

      global.exec = makeRealExec(workDir);
      // Mock returns the same OID for all calls; second call must use that OID
      const githubClient = makeMockGithubClient({ oid: "signed-oid-first" });

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "new-multi-commit-branch",
        initialCommit: "rest",
        baseRef: "origin/main",
        cwd: workDir,
      });

      // Branch must be created via REST only once (for the first commit)
      expect(githubClient.rest.git.createRef).toHaveBeenCalledTimes(1);
      expect(githubClient.rest.git.createRef).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        ref: "refs/heads/new-multi-commit-branch",
        sha: "signed-oid-first",
      });

      expect(githubClient.rest.git.createCommit).toHaveBeenCalledWith(expect.objectContaining({ message: "Add alpha.txt", parents: [expectedParentOid] }));
      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const secondCallArg = githubClient.graphql.mock.calls[0][1].input;
      expect(secondCallArg.expectedHeadOid).toBe("signed-oid-first");
      expect(secondCallArg.message.headline).toBe("Add beta.txt");
    });

    it.each([
      ["base", "rest"],
      ["initial", "rest"],
      ["base", "graphql"],
      ["initial", "graphql"],
    ])("handles concurrent branch creation at the %s commit in %s mode without overwriting the ref", async (concurrentHead, initialCommit) => {
      const initialOid = "a".repeat(40);
      execGit(["checkout", "-b", "race-condition-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "race.txt"), "Race content\n");
      execGit(["add", "race.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Race commit"], { cwd: workDir });

      const expectedParentOid = execGit(["rev-parse", "HEAD^"], { cwd: workDir }).stdout.trim();

      const realExec = makeRealExec(workDir);
      let lsRemoteCallCount = 0;
      global.exec = {
        ...realExec,
        getExecOutput: vi.fn(async (program, args, opts = {}) => {
          if (program === "git" && args[0] === "ls-remote" && args[2] === "refs/heads/race-condition-branch") {
            lsRemoteCallCount += 1;
            if (lsRemoteCallCount <= 2) {
              return { exitCode: 0, stdout: "", stderr: "" };
            }
            const oid = concurrentHead === "base" ? expectedParentOid : initialOid;
            return { exitCode: 0, stdout: `${oid}\trefs/heads/race-condition-branch\n`, stderr: "" };
          }
          return realExec.getExecOutput(program, args, opts);
        }),
      };

      // Simulate concurrent branch creation: createRef throws 422 (GitHub API exact format)
      const concurrentError = Object.assign(new Error("Reference refs/heads/race-condition-branch already exists"), { status: 422 });
      const githubClient = makeMockGithubClient({ oid: initialOid });
      githubClient.rest.git.createRef.mockRejectedValue(concurrentError);

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "race-condition-branch",
        initialCommit,
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.rest.git.createRef).toHaveBeenCalledExactlyOnceWith({
        owner: "test-owner",
        repo: "test-repo",
        ref: "refs/heads/race-condition-branch",
        sha: initialCommit === "rest" ? initialOid : expectedParentOid,
      });
      if (concurrentHead === "base" || initialCommit === "graphql") {
        expect(githubClient.graphql).toHaveBeenCalledTimes(1);
        const callArg = githubClient.graphql.mock.calls[0][1].input;
        expect(callArg.expectedHeadOid).toBe(concurrentHead === "base" ? expectedParentOid : initialOid);
        expect(callArg.message.headline).toBe("Race commit");
      } else {
        expect(githubClient.graphql).not.toHaveBeenCalled();
      }
    });

    it("discards orphaned REST objects after losing a Claim-scoped branch-creation race", async () => {
      execGit(["checkout", "-b", "claim-race-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "race.txt"), "Race content\n");
      execGit(["add", "race.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Race commit"], { cwd: workDir });
      const expectedParentOid = execGit(["rev-parse", "HEAD^"], { cwd: workDir }).stdout.trim();
      const concurrentOid = "a".repeat(40);
      const finalOid = "signed-oid-final";
      const realExec = makeRealExec(workDir);
      let createRefAttempted = false;
      global.exec = {
        ...realExec,
        getExecOutput: vi.fn(async (program, args, opts = {}) => {
          if (program === "git" && args[0] === "ls-remote" && args.includes("refs/heads/claim-race-branch")) {
            const stdout = createRefAttempted ? `${concurrentOid}\trefs/heads/claim-race-branch\n` : "";
            return { exitCode: 0, stdout, stderr: "" };
          }
          return realExec.getExecOutput(program, args, opts);
        }),
      };
      const concurrentError = Object.assign(new Error("Reference refs/heads/claim-race-branch already exists"), { status: 422 });
      const githubClient = makeMockGithubClient();
      githubClient.graphql.mockImplementation(async () => ({ createCommitOnBranch: { commit: { oid: finalOid } } }));
      githubClient.rest.git.createRef.mockImplementation(async () => {
        createRefAttempted = true;
        throw concurrentError;
      });
      githubClient.rest.repos = { get: vi.fn(async () => ({ data: { id: 7, full_name: REPOSITORY } })) };
      const claim = signedClaimFixture([{ repository: REPOSITORY, host: "github.com", repository_id: "7" }]);
      const effects = [];
      await expect(
        withClaimExecution({ ...claim, effects }, () =>
          pushSignedCommits({
            githubClient: wrapClaimEffectClient(githubClient, { claim_handle: claim.claim_handle, authorize: claim.authorize }),
            owner: "owner",
            repo: "repo",
            branch: "claim-race-branch",
            initialCommit: "rest",
            baseRef: "origin/main",
            cwd: workDir,
            allowGitPushFallback: false,
          })
        )
      ).resolves.toBe(finalOid);
      expect(effects.filter(effect => ["git_blob", "git_tree", "git_commit"].includes(effect.kind))).toEqual([]);
      expect(effects.find(effect => effect.kind === "graphql")).toMatchObject({ commit: finalOid, outcome: "succeeded" });
      expect(githubClient.graphql).toHaveBeenCalledOnce();
    });

    it.each([false, undefined])("never publishes an initial commit without a verified signature (%s)", async verified => {
      execGit(["checkout", "-b", "unverified-initial"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "new.txt"), "new\n");
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "New file"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();
      githubClient.rest.git.createCommit.mockResolvedValue({ data: { sha: "unsigned-oid", verification: { verified } } });

      await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch: "unverified-initial", baseRef: "origin/main", cwd: workDir, initialCommit: "rest" })).rejects.toThrow(
        "did not verify the initial commit signature"
      );
      expect(githubClient.rest.git.createRef).not.toHaveBeenCalled();
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(execGit(["ls-remote", "origin", "refs/heads/unverified-initial"], { cwd: workDir }).stdout.trim()).toBe("");
      expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("falling back to git push"));
    });

    it.each([
      ["unsigned", "unsigned"],
      ["gpgverify_unavailable", "gpgverify_unavailable"],
      [undefined, "missing"],
      ["ghp_secret value\nwith newline", "unrecognized"],
      ["ghp_" + "a".repeat(36), "unrecognized"],
      ["a".repeat(40), "unrecognized"],
    ])("reports sanitized verification reason %s and credential guidance without suggesting an unsigned push", async (reason, expected) => {
      execGit(["checkout", "-b", "unverified-reason"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "new.txt"), "new\n");
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "New file"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();
      githubClient.rest.git.createCommit.mockResolvedValue({ data: { sha: "unsigned-oid", verification: { verified: false, reason } } });

      const error = await pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch: "unverified-reason", baseRef: "origin/main", cwd: workDir, initialCommit: "rest" }).catch(err => err);
      expect(error).toBeInstanceOf(Error);
      expect(error.message).toContain(`verified=false, reason=${expected}`);
      expect(error.message).toContain("refusing to publish branch 'unverified-reason'");
      expect(error.message).toContain("GitHub App installation token");
      expect(error.message).toContain("head-github-token or head-github-app");
      expect(error.message).toContain("may not trigger follow-up CI");
      expect(error.message).not.toContain("ghp_secret");
      if (typeof reason === "string" && expected === "unrecognized") {
        expect(error.message).not.toContain(reason);
        expect(JSON.stringify(mockCore.warning.mock.calls)).not.toContain(reason);
      }
      expect(error.message).not.toContain("signed-commits: false");
      expect(error.message).not.toContain("merge commit");
      expect(mockCore.warning).toHaveBeenCalledWith(`pushSignedCommits: initial commit signature check: verified=false reason=${expected}`);
      expect(githubClient.rest.git.createRef).not.toHaveBeenCalled();
      expect(githubClient.graphql).not.toHaveBeenCalled();
    });

    it.each(["createBlob", "createTree", "createCommit", "createRef"])("surfaces initial %s failures without publishing an unsigned fallback", async method => {
      execGit(["checkout", "-b", "initial-failure"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "new.txt"), "new\n");
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "New file"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const gitExec = vi.spyOn(global.exec, "exec");
      const githubClient = makeMockGithubClient();
      githubClient.rest.git[method].mockRejectedValue(new Error("API unavailable"));

      await expect(pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch: "initial-failure", baseRef: "origin/main", cwd: workDir, allowGitPushFallback: false, initialCommit: "rest" })).rejects.toThrow(
        "API unavailable"
      );
      if (method === "createRef") expect(githubClient.rest.git.createRef).toHaveBeenCalledOnce();
      else expect(githubClient.rest.git.createRef).not.toHaveBeenCalled();
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(gitExec.mock.calls.some(([program, args]) => program === "git" && args[0] === "push")).toBe(false);
    });

    it("preserves binary contents, deletions, temporary IDs, and the full message in the initial commit", async () => {
      execGit(["checkout", "-b", "initial-payload"], { cwd: workDir });
      const binary = Buffer.from([0, 255, 128, 10]);
      fs.writeFileSync(path.join(workDir, "binary.dat"), binary);
      fs.writeFileSync(path.join(workDir, "reference.txt"), "Fixes #aw_issue1\n");
      execGit(["rm", "README.md"], { cwd: workDir });
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "Update files", "-m", "Full message body"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();
      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "initial-payload",
        initialCommit: "rest",
        baseRef: "origin/main",
        cwd: workDir,
        resolvedTemporaryIds: { aw_issue1: { repo: "test-owner/test-repo", number: 42 } },
      });
      expect(githubClient.rest.git.createBlob.mock.calls.map(([input]) => input.content)).toEqual([binary.toString("base64"), Buffer.from("Fixes #42\n").toString("base64")]);
      expect(githubClient.rest.git.createTree.mock.calls[0][0].tree).toEqual([
        { path: "binary.dat", mode: "100644", type: "blob", sha: "blob-oid" },
        { path: "reference.txt", mode: "100644", type: "blob", sha: "blob-oid" },
        { path: "README.md", mode: "100644", type: "blob", sha: null },
      ]);
      expect(githubClient.rest.git.createCommit).toHaveBeenCalledWith(expect.objectContaining({ message: "Update files\n\nFull message body" }));
    });

    it("reuses the parent tree for an empty initial commit", async () => {
      execGit(["checkout", "-b", "initial-empty"], { cwd: workDir });
      execGit(["commit", "--allow-empty", "-m", "Empty change"], { cwd: workDir });
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();
      await pushSignedCommits({ githubClient, owner: "test-owner", repo: "test-repo", branch: "initial-empty", baseRef: "origin/main", cwd: workDir, initialCommit: "rest" });
      expect(githubClient.rest.git.createTree).not.toHaveBeenCalled();
      expect(githubClient.rest.git.createCommit).toHaveBeenCalledWith(expect.objectContaining({ tree: execGit(["rev-parse", "HEAD^{tree}"], { cwd: workDir }).stdout.trim() }));
      expect(githubClient.rest.git.createRef).toHaveBeenCalled();
    });
  });

  // ──────────────────────────────────────────────────────
  // Orphan branch – empty baseRef (push_experiment_state first push)
  // ──────────────────────────────────────────────────────

  describe("orphan branch first push (empty baseRef)", () => {
    it("should bypass GraphQL and use git push directly when baseRef is empty (orphan branch root commit)", async () => {
      // Simulate checkoutOrCreateBranch() returning "" for a brand-new orphan branch,
      // which is exactly the scenario in push_experiment_state.cjs.
      // Orphan-branch first commits are root commits (no parent), so the GraphQL
      // createCommitOnBranch path cannot resolve a parent OID. The fix detects
      // !baseRef upfront and uses git push directly instead of attempting GraphQL.
      execGit(["checkout", "--orphan", "experiments/state"], { cwd: workDir });
      execGit(["read-tree", "--empty"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "state.json"), JSON.stringify({ runs: 1 }));
      execGit(["add", "state.json"], { cwd: workDir });
      execGit(["commit", "-m", "Initial experiment state"], { cwd: workDir });

      const expectedSha = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      const result = await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "experiments/state",
        baseRef: "",
        cwd: workDir,
      });

      // GraphQL must NOT be called (orphan root commit has no parent to resolve).
      expect(githubClient.graphql).not.toHaveBeenCalled();

      // An info-level log (not a warning) should indicate the direct-push path.
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("empty baseRef detected"));
      expect(mockCore.warning).not.toHaveBeenCalled();

      // The commit must now be on the remote – state was NOT silently discarded.
      const lsRemote = execGit(["ls-remote", bareDir, "refs/heads/experiments/state"], { cwd: workDir });
      const remoteOid = lsRemote.stdout.trim().split(/\s+/)[0];
      expect(remoteOid).toBe(expectedSha);

      // Return value should be the HEAD SHA.
      expect(result).toBe(expectedSha);
    });

    it("should throw with manual seeding instructions when orphan-branch git push fails", async () => {
      // Simulate a repo where "Require signed commits" is enforced. The orphan-branch
      // first push uses git push directly, which will be rejected by the remote with
      // GH013. We simulate this by using a bare repo that refuses the push via a
      // pre-receive hook.
      execGit(["checkout", "--orphan", "experiments/signed-required"], { cwd: workDir });
      execGit(["read-tree", "--empty"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "state.json"), JSON.stringify({ runs: 1 }));
      execGit(["add", "state.json"], { cwd: workDir });
      execGit(["commit", "-m", "Initial experiment state"], { cwd: workDir });

      // Install a pre-receive hook in the bare repo that mimics GH013 by rejecting all pushes.
      const hooksDir = path.join(bareDir, "hooks");
      fs.mkdirSync(hooksDir, { recursive: true });
      const hookPath = path.join(hooksDir, "pre-receive");
      fs.writeFileSync(hookPath, "#!/bin/sh\necho 'remote: error: GH013: Repository rule violations found.' >&2\necho 'remote: - Commits must have verified signatures.' >&2\nexit 1\n");
      fs.chmodSync(hookPath, "0755");

      // Use the real exec so git push actually runs and hits the hook.
      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      let thrownErr;
      try {
        await pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "experiments/signed-required",
          baseRef: "",
          cwd: workDir,
        });
      } catch (err) {
        thrownErr = err;
      }
      expect(thrownErr).toBeDefined();
      expect(thrownErr.message).toContain("failed to push orphan branch");
      expect(thrownErr.message).toContain("git switch --orphan experiments/signed-required");
      expect(thrownErr.message).toContain("git commit --allow-empty -S");
      expect(thrownErr.message).toContain("git push origin experiments/signed-required");
      expect(thrownErr.message).toContain("signed commits");
    });
  });

  // ──────────────────────────────────────────────────────
  // Fallback path – GraphQL fails → git push
  // ──────────────────────────────────────────────────────

  describe("git push fallback when GraphQL fails", () => {
    it.each([
      "refusing to allow a GitHub App to create or update workflow `.github/workflows/test.lock.yml` without `workflows` permission",
      "refusing to allow a Personal Access Token to create or update workflow `.github/workflows/ci.yml` without `workflow` scope",
      "refusing to allow an OAuth App to create or update workflow `.github/workflows/ci.yaml` without `workflow` scope",
    ])("suggests lock exclusion for a workflow permission rejection: %s", async rejection => {
      global.exec = {
        getExecOutput: vi.fn().mockResolvedValue({ exitCode: 1, stdout: "", stderr: `remote: ${rejection}` }),
      };

      const error = await pushSignedCommits({ githubClient: {}, owner: "owner", repo: "repo", branch: "workflow/test", baseRef: "", cwd: workDir, signedCommits: false }).catch(error => error);

      expect(error.message).toContain(rejection);
      expect(error.message).toContain("exclude-lock-yml: true");
      expect(error.message).toContain("safe-outputs.create-pull-request");
      expect(error.message).toContain("safe-outputs.push-to-pull-request-branch");
      expect(error.message).toContain("Other workflow YAML changes still require credentials");
    });

    it.each([
      "remote: error: GH013: Repository rule violations found for .github/workflows/test.lock.yml",
      "remote: Permission to owner/repo denied to github-actions[bot].",
      "remote: refusing to allow a GitHub App to create or update workflow `docs/test.yml` without `workflows` permission",
      "! [rejected] workflow/test -> workflow/test (non-fast-forward)",
    ])("does not suggest lock exclusion for an unrelated rejection: %s", async rejection => {
      global.exec = {
        getExecOutput: vi.fn().mockResolvedValue({ exitCode: 1, stdout: "", stderr: rejection }),
      };

      const error = await pushSignedCommits({ githubClient: {}, owner: "owner", repo: "repo", branch: "workflow/test", baseRef: "", cwd: workDir, signedCommits: false }).catch(error => error);

      expect(error.message).toContain(rejection);
      expect(error.message).not.toContain("exclude-lock-yml");
    });

    it.each([true, false])("preserves workflow permission guidance when signed push fallback is %s", async allowGitPushFallback => {
      const rejection = "refusing to allow a GitHub App to create or update workflow `.github/workflows/test.lock.yml` without `workflows` permission";
      fs.mkdirSync(path.join(workDir, ".github/workflows"), { recursive: true });
      fs.writeFileSync(path.join(workDir, ".github/workflows/test.lock.yml"), "name: Test\n");
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "Add workflow lock"], { cwd: workDir });
      const realExec = makeRealExec(workDir);
      global.exec = {
        ...realExec,
        getExecOutput: vi.fn((program, args, options) => {
          if (args[0] === "push") return Promise.resolve({ exitCode: 1, stdout: "", stderr: `remote: ${rejection}` });
          return realExec.getExecOutput(program, args, options);
        }),
      };
      const githubClient = makeMockGithubClient({ failWithError: new Error(rejection) });

      const error = await pushSignedCommits({ githubClient, owner: "owner", repo: "repo", branch: "main", baseRef: "origin/main", cwd: workDir, allowGitPushFallback }).catch(error => error);

      expect(githubClient.graphql).toHaveBeenCalledOnce();
      expect(error.message).toContain(rejection);
      expect(error.message).toContain("exclude-lock-yml: true");
      expect(error.message).toContain(allowGitPushFallback ? "git push failed" : "git push fallback is disabled");
      expect(global.exec.getExecOutput.mock.calls.some(([, args]) => args[0] === "push")).toBe(allowGitPushFallback);
    });

    it("preserves git stderr when the exec wrapper only reports the exit code", async () => {
      const realExec = global.exec;
      global.exec = {
        ...realExec,
        getExecOutput: vi.fn().mockResolvedValue({
          exitCode: 1,
          stdout: "",
          stderr: "remote: error: GH013: Repository rule violations\n! [rejected] memory/test -> memory/test (non-fast-forward)",
        }),
      };
      try {
        await expect(pushSignedCommits({ githubClient: {}, owner: "owner", repo: "repo", branch: "memory/test", baseRef: "", cwd: workDir, signedCommits: false })).rejects.toThrow("GH013: Repository rule violations");
      } finally {
        global.exec = realExec;
      }
    });

    it("redacts credentials from captured git push errors", async () => {
      const realExec = global.exec;
      vi.stubEnv("GH_TOKEN", "test-push-secret");
      global.exec = {
        ...realExec,
        getExecOutput: vi.fn().mockResolvedValue({
          exitCode: 128,
          stdout: "",
          stderr: `fatal: https://${["user", "password"].join(":")}@example.com/repo rejected test-push-secret\nAuthorization: Basic encoded-value`,
        }),
      };
      try {
        const error = await pushSignedCommits({ githubClient: {}, owner: "owner", repo: "repo", branch: "memory/test", baseRef: "", cwd: workDir, signedCommits: false }).catch(error => error);
        expect(error.message).toContain("fatal:");
        expect(error.message).not.toMatch(/test-push-secret|password|encoded-value/);
      } finally {
        global.exec = realExec;
        vi.unstubAllEnvs();
      }
    });

    it("should fall back to git push when GraphQL throws", async () => {
      execGit(["checkout", "-b", "fallback-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "fallback.txt"), "Fallback content\n");
      execGit(["add", "fallback.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Fallback commit"], { cwd: workDir });
      execGit(["push", "-u", "origin", "fallback-branch"], { cwd: workDir });

      // Add another commit that will be pushed via git push fallback
      fs.writeFileSync(path.join(workDir, "extra.txt"), "Extra content\n");
      execGit(["add", "extra.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Extra commit"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient({ failWithError: new Error("GraphQL: not supported on GHES") });

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "fallback-branch",
        baseRef: "origin/fallback-branch",
        cwd: workDir,
      });

      // Should warn and fall back
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("falling back to git push"));

      // The commit should now be on the remote (verified via ls-remote)
      const lsRemote = execGit(["ls-remote", bareDir, "refs/heads/fallback-branch"], { cwd: workDir });
      const remoteOid = lsRemote.stdout.trim().split(/\s+/)[0];
      const localOid = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      expect(remoteOid).toBe(localOid);
    });

    it("should refuse git push fallback when explicitly disabled", async () => {
      execGit(["checkout", "-b", "no-fallback-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "base.txt"), "Base content\n");
      execGit(["add", "base.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Base commit"], { cwd: workDir });
      execGit(["push", "-u", "origin", "no-fallback-branch"], { cwd: workDir });

      const remoteOidBefore = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

      fs.writeFileSync(path.join(workDir, "extra.txt"), "Extra content\n");
      execGit(["add", "extra.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Extra commit"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient({ failWithError: new Error("GraphQL: not supported on GHES") });

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "no-fallback-branch",
          baseRef: "origin/no-fallback-branch",
          cwd: workDir,
          allowGitPushFallback: false,
        })
      ).rejects.toThrow("git push fallback is disabled");

      const remoteOidAfter = execGit(["rev-parse", "refs/heads/no-fallback-branch"], { cwd: bareDir }).stdout.trim();
      expect(remoteOidAfter).toBe(remoteOidBefore);
      expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("falling back to git push"));
    });
  });

  describe("git auth environment propagation", () => {
    it("should pass gitAuthEnv to ls-remote and the partial-clone ancestry probe", async () => {
      const gitAuthEnv = {
        GIT_CONFIG_COUNT: "1",
        GIT_CONFIG_KEY_0: "http.https://github.com/.extraheader",
        GIT_CONFIG_VALUE_0: "Authorization: basic test-token",
      };
      const sentinelKey = "PUSH_SIGNED_COMMITS_ENV_SENTINEL_1";
      const sentinelValue = "sentinel-1";
      const previousSentinel = process.env[sentinelKey];
      process.env[sentinelKey] = sentinelValue;

      const getExecOutput = vi.fn(async (_program, args) => {
        if (args[0] === "merge-base") {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        if (args[0] === "rev-list") {
          return {
            exitCode: 0,
            stdout: "1111111111111111111111111111111111111111 0000000000000000000000000000000000000000\n",
            stderr: "",
          };
        }
        if (args[0] === "diff-tree") {
          return {
            exitCode: 0,
            stdout: ":100644 100644 0000000000000000000000000000000000000000 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa M\tmemory.json\n",
            stderr: "",
          };
        }
        if (args[0] === "ls-remote") {
          return {
            exitCode: 0,
            stdout: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef\trefs/heads/auth-check-branch\n",
            stderr: "",
          };
        }
        if (args[0] === "log") {
          return { exitCode: 0, stdout: "Auth check commit\n", stderr: "" };
        }
        throw new Error(`Unexpected git command: ${args.join(" ")}`);
      });

      const execProgram = vi.fn(async (_program, args, opts = {}) => {
        if (args[0] === "cat-file" && args[1] === "blob") {
          opts.listeners?.stdout?.(Buffer.from("memory data\n"));
          return 0;
        }
        throw new Error(`Unexpected exec command: ${args.join(" ")}`);
      });

      global.exec = {
        getExecOutput,
        exec: execProgram,
      };

      const githubClient = makeMockGithubClient();

      try {
        await pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "auth-check-branch",
          baseRef: "origin/main",
          cwd: workDir,
          gitAuthEnv,
        });
      } finally {
        if (previousSentinel === undefined) {
          delete process.env[sentinelKey];
        } else {
          process.env[sentinelKey] = previousSentinel;
        }
      }

      const lsRemoteCall = getExecOutput.mock.calls.find(call => call[1][0] === "ls-remote");
      expect(lsRemoteCall).toBeDefined();
      expect(lsRemoteCall[2]).toEqual(
        expect.objectContaining({
          cwd: workDir,
          env: expect.objectContaining({
            ...gitAuthEnv,
            [sentinelKey]: sentinelValue,
          }),
        })
      );
      const ancestryCall = getExecOutput.mock.calls.find(call => call[1][0] === "merge-base");
      expect(ancestryCall).toBeDefined();
      expect(ancestryCall[2]).toEqual(
        expect.objectContaining({
          cwd: workDir,
          env: expect.objectContaining({
            ...gitAuthEnv,
            [sentinelKey]: sentinelValue,
          }),
        })
      );
    });

    it("should include auth env on ls-remote getExecOutput git call", async () => {
      const gitAuthEnv = {
        GIT_CONFIG_COUNT: "1",
        GIT_CONFIG_KEY_0: "http.https://github.com/.extraheader",
        GIT_CONFIG_VALUE_0: "Authorization: basic test-token",
      };
      const sentinelKey = "PUSH_SIGNED_COMMITS_ENV_SENTINEL_2";
      const sentinelValue = "sentinel-2";
      const previousSentinel = process.env[sentinelKey];
      process.env[sentinelKey] = sentinelValue;

      const getExecOutput = vi.fn(async (_program, args) => {
        if (args[0] === "rev-list") {
          return {
            exitCode: 0,
            stdout: "2222222222222222222222222222222222222222 1111111111111111111111111111111111111111\n",
            stderr: "",
          };
        }
        if (args[0] === "diff-tree") {
          return {
            exitCode: 0,
            stdout: ":100644 100644 0000000000000000000000000000000000000000 bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb M\tmemory.json\n",
            stderr: "",
          };
        }
        if (args[0] === "ls-remote") {
          return {
            exitCode: 0,
            stdout: "cafebabecafebabecafebabecafebabecafebabe\trefs/heads/auth-check-branch\n",
            stderr: "",
          };
        }
        if (args[0] === "log") {
          return { exitCode: 0, stdout: "Auth guard commit\n", stderr: "" };
        }
        throw new Error(`Unexpected git command: ${args.join(" ")}`);
      });

      global.exec = {
        getExecOutput,
        exec: async (_program, args, opts = {}) => {
          if (args[0] === "cat-file" && args[1] === "blob") {
            opts.listeners?.stdout?.(Buffer.from("memory data\n"));
            return 0;
          }
          throw new Error(`Unexpected exec command: ${args.join(" ")}`);
        },
      };

      const githubClient = makeMockGithubClient();

      try {
        await pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "auth-check-branch",
          baseRef: "origin/main",
          cwd: workDir,
          gitAuthEnv,
        });
      } finally {
        if (previousSentinel === undefined) {
          delete process.env[sentinelKey];
        } else {
          process.env[sentinelKey] = previousSentinel;
        }
      }

      const networkGitCalls = getExecOutput.mock.calls.filter(call => call[1][0] === "ls-remote");
      expect(networkGitCalls.length).toBeGreaterThanOrEqual(1);
      for (const call of networkGitCalls) {
        expect(call[2]).toEqual(
          expect.objectContaining({
            env: expect.objectContaining({
              ...gitAuthEnv,
              [sentinelKey]: sentinelValue,
            }),
          })
        );
      }
    });
  });

  // ──────────────────────────────────────────────────────
  // Commit message – multi-line body
  // ──────────────────────────────────────────────────────

  describe("commit message handling", () => {
    it("should include the commit body when present", async () => {
      execGit(["checkout", "-b", "body-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "described.txt"), "content\n");
      execGit(["add", "described.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Subject line\n\nDetailed body text\n\nMore details here"], { cwd: workDir });
      execGit(["push", "-u", "origin", "body-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "body-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      const callArg = githubClient.graphql.mock.calls[0][1].input;
      expect(callArg.message.headline).toBe("Subject line");
      expect(callArg.message.body).toContain("Detailed body text");
    });

    it("should omit the body field when commit message has no body", async () => {
      execGit(["checkout", "-b", "no-body-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "nodesc.txt"), "nodesc\n");
      execGit(["add", "nodesc.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Subject only"], { cwd: workDir });
      execGit(["push", "-u", "origin", "no-body-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "no-body-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      const callArg = githubClient.graphql.mock.calls[0][1].input;
      expect(callArg.message.headline).toBe("Subject only");
      expect(callArg.message.body).toBeUndefined();
    });
  });

  // ──────────────────────────────────────────────────────
  // File mode handling – symlinks and executables
  // ──────────────────────────────────────────────────────

  describe("file mode handling", () => {
    it("should refuse unsigned push and not fall back to git push when commit contains a symlink", async () => {
      execGit(["checkout", "-b", "symlink-branch"], { cwd: workDir });

      // Create a regular file to serve as symlink target
      fs.writeFileSync(path.join(workDir, "target.txt"), "Symlink target\n");
      execGit(["add", "target.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add target file"], { cwd: workDir });
      execGit(["push", "-u", "origin", "symlink-branch"], { cwd: workDir });

      // Add a symlink in a new commit
      fs.symlinkSync("target.txt", path.join(workDir, "link.txt"));
      execGit(["add", "link.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add symlink"], { cwd: workDir });
      execGit(["push", "origin", "symlink-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "symlink-branch",
          // Only replay the symlink commit
          baseRef: "symlink-branch^",
          cwd: workDir,
        })
      ).rejects.toThrow("refusing unsigned push for branch 'symlink-branch'");

      // GraphQL should NOT have been called – symlink is detected pre-flight
      expect(githubClient.graphql).not.toHaveBeenCalled();
      // Warning about symlink must be emitted (diagnostic log value preserved)
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("symlink link.txt cannot be pushed as a signed commit"));
    });

    it("should warn about executable bit loss but continue with GraphQL signed commit", async () => {
      execGit(["checkout", "-b", "executable-branch"], { cwd: workDir });

      // Create an executable file
      fs.writeFileSync(path.join(workDir, "script.sh"), "#!/bin/bash\necho hello\n");
      fs.chmodSync(path.join(workDir, "script.sh"), 0o755);
      execGit(["add", "script.sh"], { cwd: workDir });
      execGit(["commit", "-m", "Add executable script"], { cwd: workDir });
      execGit(["push", "-u", "origin", "executable-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "executable-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      // GraphQL SHOULD still be called – executable bit triggers a warning but not a fallback
      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      // Warning about executable bit must be emitted
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("executable bit on script.sh will be lost in signed commit"));
      // The file content should be in the additions payload
      const callArg = githubClient.graphql.mock.calls[0][1].input;
      expect(callArg.fileChanges.additions).toHaveLength(1);
      expect(callArg.fileChanges.additions[0].path).toBe("script.sh");
      expect(Buffer.from(callArg.fileChanges.additions[0].contents, "base64").toString()).toContain("echo hello");
    });

    it("should refuse unsigned push and not fall back to git push when commit contains a submodule entry", async () => {
      execGit(["checkout", "-b", "submodule-branch"], { cwd: workDir });

      // Create a gitlink (mode 160000) entry directly via update-index so we don't
      // need a real submodule URL.  git diff-tree --raw will report this as mode 160000.
      // The cacheinfo format is: <mode>,<objectId>,<path>
      const headSha = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      execGit(["update-index", "--add", "--cacheinfo", `160000,${headSha},mysubmodule`], { cwd: workDir });
      execGit(["commit", "-m", "Add submodule"], { cwd: workDir });
      execGit(["push", "-u", "origin", "submodule-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "submodule-branch",
          // Only replay the submodule commit
          baseRef: "submodule-branch^",
          cwd: workDir,
        })
      ).rejects.toThrow("refusing unsigned push for branch 'submodule-branch'");

      // GraphQL should NOT have been called – submodule is detected pre-flight
      expect(githubClient.graphql).not.toHaveBeenCalled();
      // Warning about submodule must be emitted (diagnostic log value preserved)
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("submodule change detected in mysubmodule"));
    });

    it("should not warn for regular files (mode 100644)", async () => {
      execGit(["checkout", "-b", "regular-file-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "regular.txt"), "Regular file content\n");
      execGit(["add", "regular.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add regular file"], { cwd: workDir });
      execGit(["push", "-u", "origin", "regular-file-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "regular-file-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      // No warnings should be emitted for regular files
      expect(mockCore.warning).not.toHaveBeenCalled();
    });
  });

  // ──────────────────────────────────────────────────────
  // C-quoted (special character) filenames
  // ──────────────────────────────────────────────────────

  describe("C-quoted filenames (spaces and unicode)", () => {
    it("should handle filenames with spaces", async () => {
      execGit(["checkout", "-b", "spaces-branch"], { cwd: workDir });

      const spacedName = "hello world.txt";
      fs.writeFileSync(path.join(workDir, spacedName), "spaced content\n");
      execGit(["add", spacedName], { cwd: workDir });
      execGit(["commit", "-m", "Add file with spaces"], { cwd: workDir });
      execGit(["push", "-u", "origin", "spaces-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "spaces-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const callArg = githubClient.graphql.mock.calls[0][1].input;
      expect(callArg.fileChanges.additions).toHaveLength(1);
      expect(callArg.fileChanges.additions[0].path).toBe(spacedName);
      expect(Buffer.from(callArg.fileChanges.additions[0].contents, "base64").toString()).toBe("spaced content\n");
    });

    it("should handle filenames with unicode characters", async () => {
      execGit(["checkout", "-b", "unicode-branch"], { cwd: workDir });

      const unicodeName = "héllo_wörld.txt";
      fs.writeFileSync(path.join(workDir, unicodeName), "unicode content\n");
      execGit(["add", unicodeName], { cwd: workDir });
      execGit(["commit", "-m", "Add file with unicode name"], { cwd: workDir });
      execGit(["push", "-u", "origin", "unicode-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "unicode-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const callArg = githubClient.graphql.mock.calls[0][1].input;
      expect(callArg.fileChanges.additions).toHaveLength(1);
      expect(callArg.fileChanges.additions[0].path).toBe(unicodeName);
      expect(Buffer.from(callArg.fileChanges.additions[0].contents, "base64").toString()).toBe("unicode content\n");
    });
  });

  // ──────────────────────────────────────────────────────
  // Rename and copy file handling
  // ──────────────────────────────────────────────────────

  describe("rename and copy file handling", () => {
    it("should add old path to deletions and new path to additions on rename", async () => {
      execGit(["checkout", "-b", "rename-branch"], { cwd: workDir });

      // Add a file that will be renamed
      fs.writeFileSync(path.join(workDir, "original.txt"), "rename me\n");
      execGit(["add", "original.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add original.txt"], { cwd: workDir });
      execGit(["push", "-u", "origin", "rename-branch"], { cwd: workDir });

      // Rename the file
      fs.renameSync(path.join(workDir, "original.txt"), path.join(workDir, "renamed.txt"));
      execGit(["add", "-A"], { cwd: workDir });
      execGit(["commit", "-m", "Rename original.txt to renamed.txt"], { cwd: workDir });
      execGit(["push", "origin", "rename-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "rename-branch",
        baseRef: "rename-branch^",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const callArg = githubClient.graphql.mock.calls[0][1].input;
      // Old path must be deleted, new path must be in additions
      expect(callArg.fileChanges.deletions).toEqual([{ path: "original.txt" }]);
      expect(callArg.fileChanges.additions).toHaveLength(1);
      expect(callArg.fileChanges.additions[0].path).toBe("renamed.txt");
      expect(Buffer.from(callArg.fileChanges.additions[0].contents, "base64").toString()).toBe("rename me\n");
    });

    it("should not add source to deletions on copy (only destination in additions)", async () => {
      execGit(["checkout", "-b", "copy-branch"], { cwd: workDir });

      // Add a file that will be copied
      fs.writeFileSync(path.join(workDir, "source.txt"), "copy source\n");
      execGit(["add", "source.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add source.txt"], { cwd: workDir });
      execGit(["push", "-u", "origin", "copy-branch"], { cwd: workDir });

      // Copy the file (source kept, destination added)
      fs.copyFileSync(path.join(workDir, "source.txt"), path.join(workDir, "destination.txt"));
      execGit(["add", "destination.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Copy source.txt to destination.txt"], { cwd: workDir });
      execGit(["push", "origin", "copy-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "copy-branch",
        baseRef: "copy-branch^",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const callArg = githubClient.graphql.mock.calls[0][1].input;
      // Source file must NOT appear in deletions
      expect(callArg.fileChanges.deletions).toHaveLength(0);
      // Destination file must appear in additions
      expect(callArg.fileChanges.additions).toHaveLength(1);
      expect(callArg.fileChanges.additions[0].path).toBe("destination.txt");
      expect(Buffer.from(callArg.fileChanges.additions[0].contents, "base64").toString()).toBe("copy source\n");
    });
  });

  // ──────────────────────────────────────────────────────
  // Topological ordering (--topo-order)
  // ──────────────────────────────────────────────────────

  describe("topological commit ordering", () => {
    it("should replay commits in DAG order even when commit dates are out of sync", async () => {
      execGit(["checkout", "-b", "topo-order-branch"], { cwd: workDir });

      // Create two commits where the second commit has an earlier author/committer date
      // than the first, simulating the situation after `git rebase --committer-date-is-author-date`
      // or manual date manipulation. Without --topo-order git would return them in wrong order.
      const laterDate = "2020-01-02T00:00:00+00:00";
      const earlierDate = "2020-01-01T00:00:00+00:00";

      fs.writeFileSync(path.join(workDir, "first.txt"), "first\n");
      execGit(["add", "first.txt"], { cwd: workDir });
      // Commit A has a later date (chronologically second)
      spawnSync("git", ["commit", "-m", "First commit (later date)"], {
        cwd: workDir,
        encoding: "utf8",
        env: {
          ...process.env,
          GIT_CONFIG_NOSYSTEM: "1",
          HOME: os.tmpdir(),
          GIT_AUTHOR_DATE: laterDate,
          GIT_COMMITTER_DATE: laterDate,
        },
      });

      fs.writeFileSync(path.join(workDir, "second.txt"), "second\n");
      execGit(["add", "second.txt"], { cwd: workDir });
      // Commit B has an earlier date (chronologically first) – without --topo-order
      // a date-based sort would put this before commit A, which would be wrong.
      spawnSync("git", ["commit", "-m", "Second commit (earlier date)"], {
        cwd: workDir,
        encoding: "utf8",
        env: {
          ...process.env,
          GIT_CONFIG_NOSYSTEM: "1",
          HOME: os.tmpdir(),
          GIT_AUTHOR_DATE: earlierDate,
          GIT_COMMITTER_DATE: earlierDate,
        },
      });

      execGit(["push", "-u", "origin", "topo-order-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "topo-order-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      // Both commits must be replayed via GraphQL in DAG order: first → second
      expect(githubClient.graphql).toHaveBeenCalledTimes(2);
      const headlines = githubClient.graphql.mock.calls.map(c => c[1].input.message.headline);
      expect(headlines).toEqual(["First commit (later date)", "Second commit (earlier date)"]);
    });
  });

  // ──────────────────────────────────────────────────────
  // Merge commit fallback
  // ──────────────────────────────────────────────────────

  describe("merge commit fallback", () => {
    it("should refuse unsigned push and not fall back to git push when the commit range contains a merge commit", async () => {
      // Set up: main already has an initial commit. Create a side branch with an extra commit,
      // then merge it back into a feature branch to produce a merge commit in the range.
      execGit(["checkout", "-b", "side-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "side.txt"), "side branch content\n");
      execGit(["add", "side.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Side branch commit"], { cwd: workDir });

      // Back to main, create feature branch, and merge side-branch into it
      execGit(["checkout", "main"], { cwd: workDir });
      execGit(["checkout", "-b", "merge-test-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "feature.txt"), "feature content\n");
      execGit(["add", "feature.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Feature commit"], { cwd: workDir });

      // Merge side-branch – this creates a merge commit with two parents
      execGit(["merge", "--no-ff", "side-branch", "-m", "Merge side-branch into merge-test-branch"], { cwd: workDir });

      // Push initial state so ls-remote has a base
      execGit(["push", "-u", "origin", "merge-test-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "merge-test-branch",
          baseRef: "origin/main",
          cwd: workDir,
        })
      ).rejects.toThrow("refusing unsigned push for branch 'merge-test-branch'");

      // GraphQL must NOT have been called – merge commit is detected pre-flight
      expect(githubClient.graphql).not.toHaveBeenCalled();

      // Warning about the merge commit must be emitted (diagnostic log value preserved)
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringMatching(/merge commit [0-9a-f]{7,40} detected/));
    });

    it("should use direct git push for merge commits when signed commits are disabled", async () => {
      execGit(["checkout", "-b", "unsigned-side-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "unsigned-side.txt"), "side branch content\n");
      execGit(["add", "unsigned-side.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Unsigned side branch commit"], { cwd: workDir });

      execGit(["checkout", "main"], { cwd: workDir });
      execGit(["checkout", "-b", "unsigned-merge-test-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "unsigned-feature.txt"), "feature content\n");
      execGit(["add", "unsigned-feature.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Unsigned feature commit"], { cwd: workDir });
      execGit(["merge", "--no-ff", "unsigned-side-branch", "-m", "Merge unsigned-side-branch into unsigned-merge-test-branch"], { cwd: workDir });
      const expectedHead = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      const pushedSha = await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "unsigned-merge-test-branch",
        baseRef: "origin/main",
        cwd: workDir,
        signedCommits: false,
      });

      expect(pushedSha).toBe(expectedHead);
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(execGit(["rev-parse", "refs/heads/unsigned-merge-test-branch"], { cwd: bareDir }).stdout.trim()).toBe(expectedHead);
      expect(mockCore.info).toHaveBeenCalledWith("pushSignedCommits: signed-commits disabled (using direct git push) for branch unsigned-merge-test-branch");
    });

    it("should not trigger merge-commit fallback for a commit message that starts with 'parent '", async () => {
      // Regression test: a commit whose message body starts with "parent " must not be misidentified
      // as a merge commit. The old cat-file approach would have counted this as an extra parent.
      execGit(["checkout", "-b", "tricky-message-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "tricky.txt"), "tricky content\n");
      execGit(["add", "tricky.txt"], { cwd: workDir });
      // Write the multi-line commit message to a file to avoid shell interpretation issues
      const msgFile = path.join(workDir, ".git", "TRICKY_MSG");
      fs.writeFileSync(msgFile, "Normal headline\n\nparent this line starts with parent but is not a git parent header\n");
      execGit(["commit", "-F", msgFile], { cwd: workDir });
      execGit(["push", "-u", "origin", "tricky-message-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "tricky-message-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      // Must proceed via GraphQL – not incorrectly fallen back to git push
      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("merge commit"));
    });
  });

  // ──────────────────────────────────────────────────────
  // baseRef as a full commit SHA (push_experiment_state path)
  // ──────────────────────────────────────────────────────

  describe("baseRef as a full commit SHA", () => {
    it("should correctly compute rev-list range when baseRef is a 40-char SHA (push_experiment_state real-world path)", async () => {
      // push_experiment_state.cjs records: baseRef = execGitSync(["rev-parse", "HEAD"]).trim()
      // on a pre-existing branch, yielding a full SHA not a symbolic ref.
      execGit(["checkout", "-b", "sha-baseref-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "state.json"), JSON.stringify({ run: 1 }));
      execGit(["add", "state.json"], { cwd: workDir });
      execGit(["commit", "-m", "First state"], { cwd: workDir });
      execGit(["push", "-u", "origin", "sha-baseref-branch"], { cwd: workDir });

      // Record the SHA of the current HEAD (simulates what push_experiment_state does)
      const baseRefSha = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

      // Add a new commit that should be picked up by rev-list <sha>..HEAD
      fs.writeFileSync(path.join(workDir, "state.json"), JSON.stringify({ run: 2 }));
      execGit(["add", "state.json"], { cwd: workDir });
      execGit(["commit", "-m", "Second state"], { cwd: workDir });
      execGit(["push", "origin", "sha-baseref-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "sha-baseref-branch",
        baseRef: baseRefSha, // full 40-char SHA, not a branch ref
        cwd: workDir,
      });

      // Only the new commit must be found and sent to GraphQL
      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const callArg = githubClient.graphql.mock.calls[0][1].input;
      expect(callArg.message.headline).toBe("Second state");
    });
  });

  // ──────────────────────────────────────────────────────
  // Binary file content (readBlobAsBase64 binary-safety)
  // ──────────────────────────────────────────────────────

  describe("binary file content", () => {
    it("should base64-encode binary files without corruption (readBlobAsBase64 binary-safe path)", async () => {
      // readBlobAsBase64 uses exec.exec with a listeners.stdout Buffer callback to avoid
      // the UTF-8 decoding that exec.getExecOutput applies. This test verifies that binary
      // bytes (including NUL, 0xFF, 0xFE, and bytes invalid in UTF-8) are preserved.
      execGit(["checkout", "-b", "binary-branch"], { cwd: workDir });

      // Arbitrary binary bytes that are NOT valid UTF-8.  0x89 0x50 0x4E 0x47 is the PNG
      // magic header; 0x00 0xFF 0xFE are bytes that would be corrupted by UTF-8 decoding.
      const binaryContent = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0xff, 0xfe]);
      fs.writeFileSync(path.join(workDir, "image.bin"), binaryContent);
      execGit(["add", "image.bin"], { cwd: workDir });
      execGit(["commit", "-m", "Add binary file"], { cwd: workDir });
      execGit(["push", "-u", "origin", "binary-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "binary-branch",
        baseRef: "origin/main",
        cwd: workDir,
      });

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      const callArg = githubClient.graphql.mock.calls[0][1].input;
      expect(callArg.fileChanges.additions).toHaveLength(1);
      expect(callArg.fileChanges.additions[0].path).toBe("image.bin");

      // Decode the base64 payload and verify every byte is intact
      const decoded = Buffer.from(callArg.fileChanges.additions[0].contents, "base64");
      expect(decoded.equals(binaryContent)).toBe(true);
    });
  });

  // ──────────────────────────────────────────────────────
  // Orphan branch with multiple commits (baseRef="")
  // ──────────────────────────────────────────────────────

  describe("orphan branch with multiple commits (empty baseRef)", () => {
    it("should push all commits when orphan branch has more than one commit", async () => {
      // The single-commit orphan test verifies the happy path. This test ensures that
      // git push (not just the first commit) lands all local commits on the remote.
      execGit(["checkout", "--orphan", "experiments/multi"], { cwd: workDir });
      execGit(["read-tree", "--empty"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "state.json"), JSON.stringify({ run: 1 }));
      execGit(["add", "state.json"], { cwd: workDir });
      execGit(["commit", "-m", "First experiment commit"], { cwd: workDir });

      const firstSha = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

      fs.writeFileSync(path.join(workDir, "meta.json"), JSON.stringify({ ts: 42 }));
      execGit(["add", "meta.json"], { cwd: workDir });
      execGit(["commit", "-m", "Second experiment commit"], { cwd: workDir });

      const expectedSha = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      expect(expectedSha).not.toBe(firstSha);

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      const result = await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "experiments/multi",
        baseRef: "",
        cwd: workDir,
      });

      // Both commits must be present on the remote
      const lsRemote = execGit(["ls-remote", bareDir, "refs/heads/experiments/multi"], { cwd: workDir });
      const remoteOid = lsRemote.stdout.trim().split(/\s+/)[0];
      expect(remoteOid).toBe(expectedSha);

      // Return value is the HEAD SHA
      expect(result).toBe(expectedSha);

      // GraphQL must never be called for orphan first push
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(mockCore.warning).not.toHaveBeenCalled();
    });
  });

  // ──────────────────────────────────────────────────────
  // Rename with executable bit (R-status + dstMode=100755)
  // ──────────────────────────────────────────────────────

  describe("rename with executable bit", () => {
    it("should warn about executable bit loss on renamed destination but continue with GraphQL", async () => {
      // git diff-tree detects renames (diff.renames=true by default).
      // When the renamed destination has mode 100755, production code (line 247) warns
      // but does NOT fall back to git push. This path has no coverage without this test.
      execGit(["checkout", "-b", "rename-exec-branch"], { cwd: workDir });

      fs.writeFileSync(path.join(workDir, "script.sh"), "#!/bin/bash\necho hello\n");
      execGit(["add", "script.sh"], { cwd: workDir });
      execGit(["commit", "-m", "Add script.sh"], { cwd: workDir });
      execGit(["push", "-u", "origin", "rename-exec-branch"], { cwd: workDir });

      // Rename and set executable bit on the destination
      fs.renameSync(path.join(workDir, "script.sh"), path.join(workDir, "run.sh"));
      fs.chmodSync(path.join(workDir, "run.sh"), 0o755);
      execGit(["add", "-A"], { cwd: workDir });
      execGit(["commit", "-m", "Rename script.sh to run.sh with exec bit"], { cwd: workDir });
      execGit(["push", "origin", "rename-exec-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "rename-exec-branch",
        baseRef: "rename-exec-branch^",
        cwd: workDir,
      });

      // GraphQL must still be called – executable bit loss is a warning, not a fallback
      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
      // Warning about executable bit loss on the renamed destination
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("executable bit on run.sh will be lost in signed commit"));

      // Payload: original path deleted, new path added with correct content
      const callArg = githubClient.graphql.mock.calls[0][1].input;
      expect(callArg.fileChanges.deletions).toContainEqual({ path: "script.sh" });
      expect(callArg.fileChanges.additions.find(a => a.path === "run.sh")).toBeTruthy();
      const decoded = Buffer.from(callArg.fileChanges.additions.find(a => a.path === "run.sh").contents, "base64").toString();
      expect(decoded).toContain("echo hello");
    });
  });

  // ──────────────────────────────────────────────────────
  // Deleted submodule (D status + srcMode=160000) fallback
  // ──────────────────────────────────────────────────────

  describe("deleted submodule fallback", () => {
    it("should refuse unsigned push and not fall back to git push when a submodule entry is deleted", async () => {
      // The existing submodule test only covers ADDING a submodule.
      // This test covers the D-status + srcMode=160000 code path at line 226,
      // where a previously-committed gitlink entry is removed in a new commit.
      execGit(["checkout", "-b", "submodule-delete-branch"], { cwd: workDir });

      // Add a fake gitlink (submodule) via update-index, commit, and push
      const headSha = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      execGit(["update-index", "--add", "--cacheinfo", `160000,${headSha},mysubmodule`], { cwd: workDir });
      execGit(["commit", "-m", "Add submodule"], { cwd: workDir });
      execGit(["push", "-u", "origin", "submodule-delete-branch"], { cwd: workDir });

      // Now remove the submodule entry and commit
      execGit(["update-index", "--remove", "mysubmodule"], { cwd: workDir });
      execGit(["commit", "-m", "Remove submodule"], { cwd: workDir });
      execGit(["push", "origin", "submodule-delete-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "submodule-delete-branch",
          // Only replay the delete commit
          baseRef: "submodule-delete-branch^",
          cwd: workDir,
        })
      ).rejects.toThrow("refusing unsigned push for branch 'submodule-delete-branch'");

      // GraphQL must NOT be called – deleted submodule is detected pre-flight
      expect(githubClient.graphql).not.toHaveBeenCalled();
      // Warning about submodule detection (diagnostic log value preserved)
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("submodule change detected in mysubmodule"));
    });
  });

  describe("stale-base and synthesized payload safety", () => {
    it.each([
      ["small changes", 16, 16, false, 1, null],
      ["oversized upstream addition", 2048, 16, false, 1, "exceeds max-patch-size"],
      ["oversized agent addition", 16, 2048, false, 1, "exceeds max-patch-size"],
      ["protected resolution", 16, 16, true, 1, "violates file-protection policy"],
      ["upstream addition below compiled default", 4096 * 1024 - 64, 16, false, 4096, null],
      ["upstream addition above compiled default", 4096 * 1024 + 1, 16, false, 4096, "exceeds max-patch-size (4096 KB)"],
    ])("validates a linearized merge's complete signed payload: %s", async (_name, upstreamSize, agentSize, protectedFile, maxPatchSize, expectedError) => {
      const branch = "signed-merge-payload";
      execGit(["checkout", "-b", branch], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "README.md"), "PR side\n");
      execGit(["commit", "-am", "PR change"], { cwd: workDir });
      execGit(["push", "origin", branch], { cwd: workDir });
      const oldHead = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

      execGit(["checkout", "main"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "README.md"), "base side\n");
      fs.writeFileSync(path.join(workDir, "upstream.txt"), "u".repeat(upstreamSize));
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "Upstream changes"], { cwd: workDir });
      execGit(["checkout", branch], { cwd: workDir });
      expect(execGit(["merge", "--no-ff", "main"], { cwd: workDir, allowFailure: true }).status).not.toBe(0);
      fs.writeFileSync(path.join(workDir, "README.md"), "resolved\n");
      fs.writeFileSync(path.join(workDir, "agent.txt"), "a".repeat(agentSize));
      execGit(["add", "."], { cwd: workDir });
      execGit(["commit", "-m", "Resolve merge"], { cwd: workDir });
      const mergedTree = execGit(["rev-parse", "HEAD^{tree}"], { cwd: workDir }).stdout.trim();

      global.exec = makeRealExec(workDir);
      await linearizeRangeAsCommit(oldHead, "Resolve merge", global.exec, { gitOpts: { cwd: workDir }, commitFlags: ["--allow-empty", "--no-verify"] });
      expect(execGit(["rev-parse", "HEAD^{tree}"], { cwd: workDir }).stdout.trim()).toBe(mergedTree);
      expect(execGit(["rev-parse", "HEAD^"], { cwd: workDir }).stdout.trim()).toBe(oldHead);
      const githubClient = makeMockGithubClient();
      const push = pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch,
        baseRef: oldHead,
        cwd: workDir,
        validationConfig: { max_patch_size: maxPatchSize, ...(protectedFile ? { protected_files: ["README.md"], protected_files_policy: "blocked" } : {}) },
      });
      if (expectedError) {
        await expect(push).rejects.toThrow(expectedError);
        expect(githubClient.graphql).not.toHaveBeenCalled();
      } else {
        await expect(push).resolves.toBe("signed-oid-abc123");
        expect(githubClient.graphql).toHaveBeenCalledOnce();
        const additions = githubClient.graphql.mock.calls[0][1].input.fileChanges.additions;
        expect(Buffer.from(additions.find(file => file.path === "upstream.txt").contents, "base64")).toHaveLength(upstreamSize);
      }
    });

    it("keeps the rebased branch attached when signing fails and git push fallback is enabled", async () => {
      const branch = "stale-base-delivery";
      execGit(["checkout", "-b", branch], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "agent.txt"), "agent change\n");
      execGit(["add", "agent.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Agent change"], { cwd: workDir });
      const originalTip = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

      execGit(["checkout", "main"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "upstream.txt"), "upstream change\n");
      execGit(["add", "upstream.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Advance base"], { cwd: workDir });
      execGit(["push", "origin", "main"], { cwd: workDir });
      const baseTip = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      execGit(["checkout", branch], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient({ failWithError: new Error("Resource not accessible by integration") });
      githubClient.rest.git.createRef.mockImplementation(async ({ ref, sha }) => {
        execGit(["update-ref", ref, sha], { cwd: bareDir });
        return { data: {} };
      });

      const pushedSha = await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch,
        baseRef: "origin/main",
        cwd: workDir,
        allowGitPushFallback: true,
        initialCommit: "rest",
      });

      const rebasedTip = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();
      expect(execGit(["symbolic-ref", "--short", "HEAD"], { cwd: workDir }).stdout.trim()).toBe(branch);
      expect(execGit(["rev-parse", branch], { cwd: workDir }).stdout.trim()).toBe(rebasedTip);
      expect(rebasedTip).not.toBe(originalTip);
      expect(execGit(["rev-parse", "HEAD^"], { cwd: workDir }).stdout.trim()).toBe(baseTip);
      expect(githubClient.graphql).not.toHaveBeenCalled();
      expect(githubClient.rest.git.createCommit).toHaveBeenCalledWith(expect.objectContaining({ parents: [baseTip] }));
      expect(githubClient.rest.git.createRef).not.toHaveBeenCalled();

      const remoteTip = execGit(["rev-parse", `refs/heads/${branch}`], { cwd: bareDir }).stdout.trim();
      expect(pushedSha).toBe(rebasedTip);
      expect(remoteTip).toBe(rebasedTip);
      expect(execGit(["show", `${remoteTip}:agent.txt`], { cwd: bareDir }).stdout).toBe("agent change\n");
      expect(execGit(["show", `${remoteTip}:upstream.txt`], { cwd: bareDir }).stdout).toBe("upstream change\n");
    });

    it("should fail signed replay when rebasing stale commits onto current base conflicts", async () => {
      // Base branch starts with shared file.
      fs.writeFileSync(path.join(workDir, "shared.txt"), "base\n");
      execGit(["add", "shared.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add shared file"], { cwd: workDir });
      execGit(["push", "origin", "main"], { cwd: workDir });

      // Agent branch diverges from old main and edits shared.txt.
      execGit(["checkout", "-b", "stale-conflict-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "shared.txt"), "agent change\n");
      execGit(["add", "shared.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Agent edit shared"], { cwd: workDir });

      // Base branch advances with conflicting edit.
      execGit(["checkout", "main"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "shared.txt"), "upstream change\n");
      execGit(["add", "shared.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Upstream edit shared"], { cwd: workDir });
      execGit(["push", "origin", "main"], { cwd: workDir });

      execGit(["checkout", "stale-conflict-branch"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "stale-conflict-branch",
          baseRef: "origin/main",
          cwd: workDir,
        })
      ).rejects.toThrow("failed to rebase commit range onto current GraphQL parent");

      expect(githubClient.graphql).not.toHaveBeenCalled();
    });

    it("should recover from a partial-clone object failure by backfilling the exact commit objects and retrying the rebase", async () => {
      // Base branch starts with a file.
      fs.writeFileSync(path.join(workDir, "base.txt"), "base\n");
      execGit(["add", "base.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add base file"], { cwd: workDir });
      execGit(["push", "origin", "main"], { cwd: workDir });

      // Agent branch diverges from old main and edits a DIFFERENT file (no conflict).
      execGit(["checkout", "-b", "promisor-recover-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "agent.txt"), "agent change\n");
      execGit(["add", "agent.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Agent edit"], { cwd: workDir });

      // Base branch advances with a non-conflicting edit.
      execGit(["checkout", "main"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "upstream.txt"), "upstream change\n");
      execGit(["add", "upstream.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Upstream edit"], { cwd: workDir });
      execGit(["push", "origin", "main"], { cwd: workDir });

      execGit(["checkout", "promisor-recover-branch"], { cwd: workDir });

      // Wrap the real exec so the FIRST `git rebase --onto` simulates a
      // promisor object fetch failure, the targeted `git fetch --no-filter`
      // backfill is intercepted to succeed (the test repo is not actually a
      // partial clone), and the SECOND rebase runs for real and succeeds.
      const realExec = makeRealExec(workDir);
      let rebaseAttempts = 0;
      /** @type {any} */
      let backfillTargets = null;
      global.exec = {
        getExecOutput: async (program, args, opts = {}) => {
          if (program === "git" && args[0] === "rebase" && args[1] === "--onto") {
            rebaseAttempts++;
            if (rebaseAttempts === 1) {
              return {
                exitCode: 128,
                stdout: "",
                stderr: "fatal: remote error: upload-pack: not our ref 0035eb55fe03ab52d8b95e7fcfaee53548b5e8d6\nfatal: could not fetch 4f0af08119278bacff5772a1ddf987d4b4045be8 from promisor remote\n",
              };
            }
          }
          if (program === "git" && args[0] === "fetch" && args.includes("--no-filter")) {
            // Targeted backfill of the exact anchor commit SHAs; must NOT use
            // --unshallow or --deepen.
            expect(args).not.toContain("--unshallow");
            expect(args.some(arg => String(arg).startsWith("--deepen"))).toBe(false);
            backfillTargets = args.slice(args.indexOf("origin") + 1);
            return { exitCode: 0, stdout: "", stderr: "" };
          }
          return realExec.getExecOutput(program, args, opts);
        },
        exec: realExec.exec,
      };

      const githubClient = makeMockGithubClient();

      const result = await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: "promisor-recover-branch",
        initialCommit: "rest",
        baseRef: "origin/main",
        cwd: workDir,
      });

      // The rebase was attempted twice (initial failure + post-recovery retry).
      expect(rebaseAttempts).toBe(2);
      // The recovery fetched a bounded set of exact commit SHAs (anchors), not
      // an unshallow / deepen of the whole history.
      expect(backfillTargets).not.toBeNull();
      expect(backfillTargets.length).toBeGreaterThan(0);
      expect(backfillTargets.every(sha => /^[0-9a-f]{40}$/i.test(sha))).toBe(true);
      // Initial signed commit creation proceeded after recovery.
      expect(githubClient.rest.git.createCommit).toHaveBeenCalled();
      expect(result).toBeDefined();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("backfilling object content"));
    });

    it("should not attempt history backfill for a genuine merge conflict", async () => {
      // Base branch starts with shared file.
      fs.writeFileSync(path.join(workDir, "shared.txt"), "base\n");
      execGit(["add", "shared.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add shared file"], { cwd: workDir });
      execGit(["push", "origin", "main"], { cwd: workDir });

      // Agent branch diverges and edits shared.txt.
      execGit(["checkout", "-b", "conflict-no-backfill-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "shared.txt"), "agent change\n");
      execGit(["add", "shared.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Agent edit shared"], { cwd: workDir });

      // Base branch advances with a conflicting edit.
      execGit(["checkout", "main"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "shared.txt"), "upstream change\n");
      execGit(["add", "shared.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Upstream edit shared"], { cwd: workDir });
      execGit(["push", "origin", "main"], { cwd: workDir });

      execGit(["checkout", "conflict-no-backfill-branch"], { cwd: workDir });

      const realExec = makeRealExec(workDir);
      let backfillAttempted = false;
      global.exec = {
        getExecOutput: async (program, args, opts = {}) => {
          if (program === "git" && args[0] === "fetch" && (args.includes("--no-filter") || args.includes("--unshallow") || args.some(arg => String(arg).startsWith("--deepen")))) {
            backfillAttempted = true;
          }
          return realExec.getExecOutput(program, args, opts);
        },
        exec: realExec.exec,
      };

      const githubClient = makeMockGithubClient();

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "conflict-no-backfill-branch",
          baseRef: "origin/main",
          cwd: workDir,
        })
      ).rejects.toThrow("failed to rebase commit range onto current GraphQL parent");

      // A genuine merge conflict must not trigger the partial-clone backfill path.
      expect(backfillAttempted).toBe(false);
      expect(githubClient.graphql).not.toHaveBeenCalled();
    });

    it("should merge state.json conflicts when a custom resolver is provided", async () => {
      const concurrentDir = fs.mkdtempSync(path.join(os.tmpdir(), "push-signed-concurrent-"));
      try {
        execGit(["checkout", "-b", "experiment-state-merge-branch"], { cwd: workDir });
        const baseState = {
          counts: { prompt_style: { concise: 1, detailed: 1 } },
          runs: [{ run_id: "100", timestamp: "2026-07-31T12:00:00.000Z", assignments: { prompt_style: "concise" } }],
        };
        fs.writeFileSync(path.join(workDir, "state.json"), JSON.stringify(baseState, null, 2) + "\n");
        fs.writeFileSync(path.join(workDir, "assignments.json"), JSON.stringify({ prompt_style: "concise" }, null, 2) + "\n");
        execGit(["add", "state.json", "assignments.json"], { cwd: workDir });
        execGit(["commit", "-m", "Seed experiment state"], { cwd: workDir });
        execGit(["push", "-u", "origin", "experiment-state-merge-branch"], { cwd: workDir });

        const baseRef = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

        execGit(["clone", bareDir, "."], { cwd: concurrentDir });
        execGit(["config", "user.name", "Test User"], { cwd: concurrentDir });
        execGit(["config", "user.email", "test@example.com"], { cwd: concurrentDir });

        const localState = {
          counts: { prompt_style: { concise: 2, detailed: 1 } },
          runs: [...baseState.runs, { run_id: "200", timestamp: "2026-07-31T12:01:00.000Z", assignments: { prompt_style: "concise" } }],
        };
        fs.writeFileSync(path.join(workDir, "state.json"), JSON.stringify(localState, null, 2) + "\n");
        fs.writeFileSync(path.join(workDir, "assignments.json"), JSON.stringify({ prompt_style: "concise" }, null, 2) + "\n");
        execGit(["add", "state.json", "assignments.json"], { cwd: workDir });
        execGit(["commit", "-m", "Local experiment update"], { cwd: workDir });

        execGit(["checkout", "experiment-state-merge-branch"], { cwd: concurrentDir });
        const remoteState = {
          counts: { prompt_style: { concise: 2, detailed: 1 } },
          runs: [...baseState.runs, { run_id: "300", timestamp: "2026-07-31T12:02:00.000Z", assignments: { prompt_style: "concise" } }],
        };
        fs.writeFileSync(path.join(concurrentDir, "state.json"), JSON.stringify(remoteState, null, 2) + "\n");
        fs.writeFileSync(path.join(concurrentDir, "assignments.json"), JSON.stringify({ prompt_style: "concise" }, null, 2) + "\n");
        execGit(["add", "state.json", "assignments.json"], { cwd: concurrentDir });
        execGit(["commit", "-m", "Remote experiment update"], { cwd: concurrentDir });
        execGit(["push", "origin", "experiment-state-merge-branch"], { cwd: concurrentDir });
        execGit(["fetch", "origin", "refs/heads/experiment-state-merge-branch"], { cwd: workDir });

        global.exec = makeRealExec(workDir);
        const githubClient = makeMockGithubClient();

        await pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "experiment-state-merge-branch",
          baseRef,
          cwd: workDir,
          resolveRebaseConflict: resolveExperimentStateRebaseConflict,
        });

        expect(githubClient.graphql).toHaveBeenCalledTimes(1);
        const additions = githubClient.graphql.mock.calls[0][1].input.fileChanges.additions;
        const stateAddition = additions.find(entry => entry.path === "state.json");
        expect(stateAddition).toBeDefined();
        const mergedState = JSON.parse(Buffer.from(stateAddition.contents, "base64").toString("utf8"));
        expect(mergedState.counts.prompt_style.concise).toBe(3);
        expect(mergedState.counts.prompt_style.detailed).toBe(1);
        expect(mergedState.runs).toHaveLength(3);
        expect(mergedState.runs.map(run => run.run_id).sort()).toEqual(["100", "200", "300"]);
      } finally {
        cleanupDir(concurrentDir);
      }
    });

    it("should merge state.jsonl conflicts when a custom resolver is provided", async () => {
      const concurrentDir = fs.mkdtempSync(path.join(os.tmpdir(), "push-signed-concurrent-jsonl-"));
      try {
        execGit(["checkout", "-b", "experiment-state-jsonl-merge-branch"], { cwd: workDir });
        const seedRuns = [
          { run_id: "100", timestamp: "2026-07-31T12:00:00.000Z", assignments: { prompt_style: "concise" } },
          { run_id: "101", timestamp: "2026-07-31T12:00:30.000Z", assignments: { prompt_style: "detailed" } },
        ];
        fs.writeFileSync(path.join(workDir, "state.jsonl"), `${seedRuns.map(run => JSON.stringify(run)).join("\n")}\n`);
        fs.writeFileSync(path.join(workDir, "assignments.json"), JSON.stringify({ prompt_style: "concise" }, null, 2) + "\n");
        execGit(["add", "state.jsonl", "assignments.json"], { cwd: workDir });
        execGit(["commit", "-m", "Seed experiment state jsonl"], { cwd: workDir });
        execGit(["push", "-u", "origin", "experiment-state-jsonl-merge-branch"], { cwd: workDir });

        const baseRef = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

        execGit(["clone", bareDir, "."], { cwd: concurrentDir });
        execGit(["config", "user.name", "Test User"], { cwd: concurrentDir });
        execGit(["config", "user.email", "test@example.com"], { cwd: concurrentDir });

        fs.writeFileSync(path.join(workDir, "state.jsonl"), `${seedRuns.map(run => JSON.stringify(run)).join("\n")}\n${JSON.stringify({ run_id: "200", timestamp: "2026-07-31T12:01:00.000Z", assignments: { prompt_style: "concise" } })}\n`);
        fs.writeFileSync(path.join(workDir, "assignments.json"), JSON.stringify({ prompt_style: "concise" }, null, 2) + "\n");
        execGit(["add", "state.jsonl", "assignments.json"], { cwd: workDir });
        execGit(["commit", "-m", "Local experiment update jsonl"], { cwd: workDir });

        execGit(["checkout", "experiment-state-jsonl-merge-branch"], { cwd: concurrentDir });
        fs.writeFileSync(
          path.join(concurrentDir, "state.jsonl"),
          `${seedRuns.map(run => JSON.stringify(run)).join("\n")}\n${JSON.stringify({ run_id: "300", timestamp: "2026-07-31T12:02:00.000Z", assignments: { prompt_style: "concise" } })}\n`
        );
        fs.writeFileSync(path.join(concurrentDir, "assignments.json"), JSON.stringify({ prompt_style: "concise" }, null, 2) + "\n");
        execGit(["add", "state.jsonl", "assignments.json"], { cwd: concurrentDir });
        execGit(["commit", "-m", "Remote experiment update jsonl"], { cwd: concurrentDir });
        execGit(["push", "origin", "experiment-state-jsonl-merge-branch"], { cwd: concurrentDir });
        execGit(["fetch", "origin", "refs/heads/experiment-state-jsonl-merge-branch"], { cwd: workDir });

        global.exec = makeRealExec(workDir);
        const githubClient = makeMockGithubClient();

        await pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "experiment-state-jsonl-merge-branch",
          baseRef,
          cwd: workDir,
          resolveRebaseConflict: resolveExperimentStateRebaseConflict,
        });

        expect(githubClient.graphql).toHaveBeenCalledTimes(1);
        const additions = githubClient.graphql.mock.calls[0][1].input.fileChanges.additions;
        const stateAddition = additions.find(entry => entry.path === "state.jsonl");
        expect(stateAddition).toBeDefined();
        const mergedLines = Buffer.from(stateAddition.contents, "base64")
          .toString("utf8")
          .trim()
          .split("\n")
          .map(line => JSON.parse(line));
        const runIds = mergedLines
          .filter(entry => entry.run_id)
          .map(entry => entry.run_id)
          .sort();
        expect(runIds).toEqual(["100", "101", "200", "300"]);
      } finally {
        cleanupDir(concurrentDir);
      }
    });

    it("should merge evals.jsonl conflicts when configured as append-only state file", async () => {
      const concurrentDir = fs.mkdtempSync(path.join(os.tmpdir(), "push-signed-concurrent-evals-"));
      const originalStateFiles = process.env.GH_AW_STATE_FILES;
      process.env.GH_AW_STATE_FILES = "evals.jsonl";
      try {
        execGit(["checkout", "-b", "evals-state-merge-branch"], { cwd: workDir });
        const seed = { id: "seed", timestamp: "2026-07-31T12:00:00.000Z", runid: "100" };
        fs.writeFileSync(path.join(workDir, "evals.jsonl"), `${JSON.stringify(seed)}\n`);
        execGit(["add", "evals.jsonl"], { cwd: workDir });
        execGit(["commit", "-m", "Seed eval state"], { cwd: workDir });
        execGit(["push", "-u", "origin", "evals-state-merge-branch"], { cwd: workDir });

        const baseRef = execGit(["rev-parse", "HEAD"], { cwd: workDir }).stdout.trim();

        execGit(["clone", bareDir, "."], { cwd: concurrentDir });
        execGit(["config", "user.name", "Test User"], { cwd: concurrentDir });
        execGit(["config", "user.email", "test@example.com"], { cwd: concurrentDir });

        const shared = { id: "shared", timestamp: "2026-07-31T12:01:00.000Z", runid: "101" };
        const local = { id: "local", timestamp: "2026-07-31T12:02:00.000Z", runid: "102" };
        fs.writeFileSync(path.join(workDir, "evals.jsonl"), `${JSON.stringify(seed)}\n${JSON.stringify(shared)}\n${JSON.stringify(local)}\n`);
        execGit(["add", "evals.jsonl"], { cwd: workDir });
        execGit(["commit", "-m", "Local eval update"], { cwd: workDir });

        execGit(["checkout", "evals-state-merge-branch"], { cwd: concurrentDir });
        const remote = { id: "remote", timestamp: "2026-07-31T12:03:00.000Z", runid: "103" };
        fs.writeFileSync(path.join(concurrentDir, "evals.jsonl"), `${JSON.stringify(seed)}\n${JSON.stringify(shared)}\n${JSON.stringify(remote)}\n`);
        execGit(["add", "evals.jsonl"], { cwd: concurrentDir });
        execGit(["commit", "-m", "Remote eval update"], { cwd: concurrentDir });
        execGit(["push", "origin", "evals-state-merge-branch"], { cwd: concurrentDir });
        execGit(["fetch", "origin", "refs/heads/evals-state-merge-branch"], { cwd: workDir });

        global.exec = makeRealExec(workDir);
        const githubClient = makeMockGithubClient();

        await pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "evals-state-merge-branch",
          baseRef,
          cwd: workDir,
          resolveRebaseConflict: resolveExperimentStateRebaseConflict,
        });

        expect(githubClient.graphql).toHaveBeenCalledTimes(1);
        const additions = githubClient.graphql.mock.calls[0][1].input.fileChanges.additions;
        const stateAddition = additions.find(entry => entry.path === "evals.jsonl");
        expect(stateAddition).toBeDefined();
        const mergedLines = Buffer.from(stateAddition.contents, "base64")
          .toString("utf8")
          .trim()
          .split("\n")
          .map(line => JSON.parse(line));
        expect(mergedLines.map(entry => entry.id)).toEqual(["seed", "shared", "remote", "local"]);
      } finally {
        cleanupDir(concurrentDir);
        if (originalStateFiles === undefined) {
          delete process.env.GH_AW_STATE_FILES;
        } else {
          process.env.GH_AW_STATE_FILES = originalStateFiles;
        }
      }
    });

    it("should enforce protected-files policy against synthesized GraphQL payload", async () => {
      execGit(["checkout", "-b", "protected-payload-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "CODEOWNERS"), "* @octocat\n");
      execGit(["add", "CODEOWNERS"], { cwd: workDir });
      execGit(["commit", "-m", "Touch CODEOWNERS"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "protected-payload-branch",
          baseRef: "origin/main",
          cwd: workDir,
          validationConfig: {
            protected_files: ["CODEOWNERS"],
            protected_files_policy: "blocked",
          },
        })
      ).rejects.toThrow("Signed-commit payload violates file-protection policy");

      expect(githubClient.graphql).not.toHaveBeenCalled();
    });

    it("should allow request_review protected-files policy against synthesized GraphQL payload", async () => {
      execGit(["checkout", "-b", "protected-payload-request-review-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "CODEOWNERS"), "* @octocat\n");
      execGit(["add", "CODEOWNERS"], { cwd: workDir });
      execGit(["commit", "-m", "Touch CODEOWNERS"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "protected-payload-request-review-branch",
          baseRef: "origin/main",
          cwd: workDir,
          validationConfig: {
            protected_files: ["CODEOWNERS"],
            protected_files_policy: "request_review",
          },
        })
      ).resolves.toBe("signed-oid-abc123");

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
    });

    it("should allow fallback-to-issue protected-files policy against synthesized GraphQL payload", async () => {
      execGit(["checkout", "-b", "protected-payload-fallback-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "CODEOWNERS"), "* @octocat\n");
      execGit(["add", "CODEOWNERS"], { cwd: workDir });
      execGit(["commit", "-m", "Touch CODEOWNERS"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "protected-payload-fallback-branch",
          baseRef: "origin/main",
          cwd: workDir,
          validationConfig: {
            protected_files: ["CODEOWNERS"],
            protected_files_policy: "fallback-to-issue",
          },
        })
      ).resolves.toBe("signed-oid-abc123");

      expect(githubClient.graphql).toHaveBeenCalledTimes(1);
    });

    it("should enforce max-patch-files against synthesized GraphQL payload", async () => {
      execGit(["checkout", "-b", "max-files-payload-branch"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "alpha.txt"), "alpha\n");
      fs.writeFileSync(path.join(workDir, "beta.txt"), "beta\n");
      execGit(["add", "alpha.txt", "beta.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Touch two files"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      await expect(
        pushSignedCommits({
          githubClient,
          owner: "test-owner",
          repo: "test-repo",
          branch: "max-files-payload-branch",
          baseRef: "origin/main",
          cwd: workDir,
          validationConfig: {
            max_patch_files: 1,
          },
        })
      ).rejects.toThrow("exceeds max-patch-files");

      expect(githubClient.graphql).not.toHaveBeenCalled();
    });
  });

  // ──────────────────────────────────────────────────────
  // Fork-backed push (pushRemoteUrl + pushToken)
  // ──────────────────────────────────────────────────────

  describe("fork-backed push via pushRemoteUrl", () => {
    let forkBareDir;

    beforeEach(() => {
      forkBareDir = fs.mkdtempSync(path.join(os.tmpdir(), "push-signed-fork-"));
      execGit(["init", "--bare"], { cwd: forkBareDir });
      execGit(["symbolic-ref", "HEAD", "refs/heads/main"], { cwd: forkBareDir });
      // Seed the fork with the same initial commit as origin so pushes have a common base
      execGit(["push", forkBareDir, "main"], { cwd: workDir });
    });

    afterEach(() => {
      cleanupDir(forkBareDir);
    });

    it("routes direct git push to the fork remote, not origin, when signedCommits=false", async () => {
      const branchName = "fork/direct-push-branch";
      execGit(["checkout", "-b", branchName], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "fork-file.txt"), "fork content\n");
      execGit(["add", "fork-file.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add fork-file.txt"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      const headSha = await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: branchName,
        baseRef: "origin/main",
        cwd: workDir,
        pushRemoteUrl: forkBareDir,
        pushToken: "fake-token",
        signedCommits: false,
      });

      // The returned SHA must be a valid 40-char OID
      expect(headSha).toMatch(/^[0-9a-f]{40}$/i);

      // The branch must exist on the fork bare repo
      const forkRefs = execGit(["ls-remote", "--heads", forkBareDir, `refs/heads/${branchName}`], { cwd: workDir });
      expect(forkRefs.stdout).toContain(branchName);

      // The branch must NOT exist on origin (upstream)
      const originRefs = execGit(["ls-remote", "--heads", bareDir, `refs/heads/${branchName}`], { cwd: workDir });
      expect(originRefs.stdout).toBe("");

      // GraphQL must not have been called (signedCommits=false)
      expect(githubClient.graphql).not.toHaveBeenCalled();
    });

    it("routes git push fallback to the fork remote when GraphQL mutation fails", async () => {
      const branchName = "fork/graphql-fallback-branch";
      execGit(["checkout", "-b", branchName], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "fallback.txt"), "fallback content\n");
      execGit(["add", "fallback.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add fallback.txt"], { cwd: workDir });

      // Push the branch to the fork so ls-remote can probe its current tip
      execGit(["push", forkBareDir, branchName], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient({ failWithError: new Error("GraphQL unavailable") });

      const headSha = await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: branchName,
        baseRef: "origin/main",
        cwd: workDir,
        pushRemoteUrl: forkBareDir,
        pushToken: "fake-token",
      });

      expect(headSha).toMatch(/^[0-9a-f]{40}$/i);

      // Branch must exist on the fork
      const forkRefs = execGit(["ls-remote", "--heads", forkBareDir, `refs/heads/${branchName}`], { cwd: workDir });
      expect(forkRefs.stdout).toContain(branchName);

      // Branch must NOT exist on origin
      const originRefs = execGit(["ls-remote", "--heads", bareDir, `refs/heads/${branchName}`], { cwd: workDir });
      expect(originRefs.stdout).toBe("");
    });

    it("routes ls-remote probe to the fork so a new fork branch is detected as absent", async () => {
      const branchName = "fork/ls-remote-probe-branch";
      execGit(["checkout", "-b", branchName], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "probe.txt"), "probe content\n");
      execGit(["add", "probe.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Add probe.txt"], { cwd: workDir });

      // The branch exists on origin but NOT on the fork bare repo.
      // This means lsRemoteHeadOid should see no existing tip on the fork,
      // which forces the GraphQL createRef path.
      execGit(["push", "origin", branchName], { cwd: workDir });

      const lsRemoteTargets = [];
      const realExec = makeRealExec(workDir);
      global.exec = {
        getExecOutput: async (program, args, opts = {}) => {
          if (program === "git" && args[0] === "ls-remote") {
            lsRemoteTargets.push(args[1]);
          }
          return realExec.getExecOutput(program, args, opts);
        },
        exec: realExec.exec,
      };

      const githubClient = makeMockGithubClient();

      await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: branchName,
        baseRef: "origin/main",
        cwd: workDir,
        pushRemoteUrl: forkBareDir,
        pushToken: "fake-token",
      });

      // Every ls-remote call must target the fork bare directory, not "origin"
      expect(lsRemoteTargets.length).toBeGreaterThan(0);
      for (const target of lsRemoteTargets) {
        expect(target).toBe(forkBareDir);
        expect(target).not.toBe("origin");
      }
    });

    it("pushes a new orphan branch to the fork when baseRef is empty", async () => {
      const branchName = "fork/orphan-branch";
      execGit(["checkout", "--orphan", branchName], { cwd: workDir });
      execGit(["reset", "--hard"], { cwd: workDir });
      fs.writeFileSync(path.join(workDir, "orphan.txt"), "first commit\n");
      execGit(["add", "orphan.txt"], { cwd: workDir });
      execGit(["commit", "-m", "Orphan first commit"], { cwd: workDir });

      global.exec = makeRealExec(workDir);
      const githubClient = makeMockGithubClient();

      const headSha = await pushSignedCommits({
        githubClient,
        owner: "test-owner",
        repo: "test-repo",
        branch: branchName,
        baseRef: "",
        cwd: workDir,
        pushRemoteUrl: forkBareDir,
        pushToken: "fake-token",
      });

      expect(headSha).toMatch(/^[0-9a-f]{40}$/i);

      const forkRefs = execGit(["ls-remote", "--heads", forkBareDir, `refs/heads/${branchName}`], { cwd: workDir });
      expect(forkRefs.stdout).toContain(branchName);

      // Upstream must not receive the orphan branch
      const originRefs = execGit(["ls-remote", "--heads", bareDir, `refs/heads/${branchName}`], { cwd: workDir });
      expect(originRefs.stdout).toBe("");
    });
  });
});
