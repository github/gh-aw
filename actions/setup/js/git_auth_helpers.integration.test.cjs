// Integration tests for git_auth_helpers.cjs.
//
// These tests use real git repositories so that --get-all, --unset-all,
// --replace-all, and --add operations interact with the same on-disk state.
// Global git config is isolated via GIT_CONFIG_GLOBAL so no test can pollute
// the developer's real ~/.gitconfig.
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "fs";
import os from "os";
import path from "path";
import { spawnSync } from "child_process";
import { createRequire } from "module";

const require = createRequire(import.meta.url);

const SERVER_URL = "https://github.com";
const EXTRAHEADER_KEY = `http.${SERVER_URL}/.extraheader`;

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

/**
 * Run a real git command with GIT_CONFIG_GLOBAL pointing at the isolated
 * config file.  Returns the spawnSync result; never throws on non-zero exit.
 */
function runGit(args, repoDir, globalConfigPath) {
  const env = { ...process.env, GIT_CONFIG_GLOBAL: globalConfigPath };
  const result = spawnSync("git", args, { encoding: "utf8", cwd: repoDir, env });
  if (result.error) throw result.error;
  return result;
}

/**
 * Create a temporary directory containing:
 *   - a bare global gitconfig file (.gitconfig-global)
 *   - an initialised git repository (repo/)
 *
 * Returns { repoDir, globalConfigPath }.
 */
function createIsolatedRepo(prefix) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  const globalConfigPath = path.join(root, ".gitconfig-global");
  // Minimal global config so git commits work
  fs.writeFileSync(globalConfigPath, "[user]\n\tname = Test User\n\temail = test@example.com\n");
  const repoDir = path.join(root, "repo");
  fs.mkdirSync(repoDir);
  runGit(["init", "-q"], repoDir, globalConfigPath);
  fs.writeFileSync(path.join(repoDir, "README.md"), "init\n");
  runGit(["add", "."], repoDir, globalConfigPath);
  runGit(["commit", "-q", "-m", "init"], repoDir, globalConfigPath);
  return { root, repoDir, globalConfigPath };
}

/**
 * Build the exec API passed to git_auth_helpers.cjs.
 * Every git subprocess it spawns carries GIT_CONFIG_GLOBAL so that --global
 * operations hit the isolated config file rather than the real user config.
 */
function createExecApi(repoDir, globalConfigPath) {
  function spawnGit(args, apiOptions = {}) {
    const cwd = apiOptions.cwd || repoDir;
    const env = { ...process.env, ...(apiOptions.env || {}), GIT_CONFIG_GLOBAL: globalConfigPath };
    return spawnSync("git", args, { encoding: "utf8", cwd, env });
  }
  return {
    async exec(cmd, args = [], options = {}) {
      if (cmd !== "git") throw new Error(`unexpected command: ${cmd}`);
      const r = spawnGit(args, options);
      if (r.error) throw r.error;
      if (r.status !== 0) {
        throw new Error(`git ${args.join(" ")} failed (${r.status}): ${r.stderr}`);
      }
      return r.status;
    },
    async getExecOutput(cmd, args = [], options = {}) {
      if (cmd !== "git") throw new Error(`unexpected command: ${cmd}`);
      const r = spawnGit(args, options);
      if (r.error) throw r.error;
      if (r.status !== 0 && !options.ignoreReturnCode) {
        throw new Error(`git ${args.join(" ")} failed (${r.status}): ${r.stderr}`);
      }
      return { exitCode: r.status, stdout: r.stdout, stderr: r.stderr };
    },
  };
}

/**
 * Read all values for key from a specific scope (or all scopes if scopeFlag
 * is omitted) using a real git process.
 */
function readConfigValues(key, scopeFlag, repoDir, globalConfigPath) {
  const args = scopeFlag ? ["config", scopeFlag, "--get-all", key] : ["config", "--get-all", key];
  const r = runGit(args, repoDir, globalConfigPath);
  // exit 5 = key absent; any other non-zero = error
  if (r.status !== 0) return [];
  return r.stdout.trim().split("\n").filter(Boolean);
}

/**
 * Write a single value to the given scope.
 */
function writeConfigValue(key, value, scopeFlag, repoDir, globalConfigPath) {
  const r = runGit(["config", scopeFlag, "--add", key, value], repoDir, globalConfigPath);
  if (r.status !== 0) throw new Error(`git config write failed: ${r.stderr}`);
}

// ---------------------------------------------------------------------------
// Suite
// ---------------------------------------------------------------------------

describe("git_auth_helpers.cjs git integration", () => {
  let repoDir;
  let globalConfigPath;
  let root;
  let mockCore;
  let overridePersistedExtraheader;
  let restorePersistedExtraheader;
  let unsetExtraheaderAllScopes;
  let withGitHubHostToken;

  let origGithubServerUrl;

  beforeEach(() => {
    ({ root, repoDir, globalConfigPath } = createIsolatedRepo("git-auth-helpers-it-"));

    origGithubServerUrl = process.env.GITHUB_SERVER_URL;
    process.env.GITHUB_SERVER_URL = SERVER_URL;

    mockCore = {
      debug: vi.fn(),
      error: vi.fn(),
      info: vi.fn(),
      warning: vi.fn(),
      setSecret: vi.fn(),
    };

    global.core = mockCore;
    global.exec = createExecApi(repoDir, globalConfigPath);

    delete require.cache[require.resolve("./git_auth_helpers.cjs")];
    ({ overridePersistedExtraheader, restorePersistedExtraheader, unsetExtraheaderAllScopes, withGitHubHostToken } = require("./git_auth_helpers.cjs"));
  });

  afterEach(() => {
    if (root && fs.existsSync(root)) {
      fs.rmSync(root, { recursive: true, force: true });
    }
    if (origGithubServerUrl !== undefined) {
      process.env.GITHUB_SERVER_URL = origGithubServerUrl;
    } else {
      delete process.env.GITHUB_SERVER_URL;
    }
    delete global.core;
    delete global.exec;
    vi.unstubAllEnvs();
    vi.clearAllMocks();
  });

  it.each([
    { update: false, failure: "", label: "create" },
    { update: true, failure: "", label: "update" },
    { update: false, failure: "", label: "single repository expression" },
    { update: true, failure: "rejected", label: "failed update" },
    { update: false, failure: "origin mismatch", label: "mismatched push URL" },
    { update: false, failure: "", label: "symlinked workspace" },
    { update: false, failure: "", label: "scoped checkout credential" },
    { update: false, failure: "", label: "literal checkout fallback" },
    { update: false, failure: "", label: "different checkout fallback" },
    { update: false, failure: "missing token", label: "missing runtime credential" },
  ])("uses the PR credential only for the destination push: $label", async ({ update, failure, label }) => {
    const manifest = require("./checkout_manifest.cjs");
    const { pushSignedCommits } = require("./push_signed_commits.cjs");
    const repository = "org/target";
    const other = "org/other";
    const otherCheckout = path.join(root, other);
    fs.mkdirSync(otherCheckout, { recursive: true });
    const remotePath = path.join(root, "remote.git");
    const git = (args, cwd = repoDir) => {
      const result = runGit(args, cwd, globalConfigPath);
      expect(result.status, result.stderr).toBe(0);
      return result.stdout.trim();
    };
    git(["init", "--bare", remotePath]);
    git(["init"], otherCheckout);
    const origin = new URL(`${SERVER_URL}/${repository}.git`);
    if (label === "single repository expression") {
      origin.username = "x-access-token";
      origin.password = "checkout-fixture";
    }
    git(["remote", "add", "origin", origin.href]);
    git(["remote", "add", "origin", `${SERVER_URL}/${other}.git`], otherCheckout);
    if (failure === "origin mismatch") git(["remote", "set-url", "--push", "origin", `${SERVER_URL}/${other}.git`]);
    git(["switch", "-c", "delivery"]);
    if (update) git(["push", remotePath, "delivery"]);
    git(["switch", "-c", "side"]);
    git(["commit", "--allow-empty", "-m", "side"]);
    git(["switch", "delivery"]);
    git(["merge", "--no-ff", "-m", "merge", "side"]);
    const tip = git(["rev-parse", "HEAD"]);

    const workspace = label === "symlinked workspace" ? `${root}-link` : root;
    if (workspace !== root) fs.symlinkSync(root, workspace);
    vi.stubEnv("GITHUB_WORKSPACE", workspace);
    vi.stubEnv("GH_AW_CHECKOUT_MANIFEST", path.join(root, "manifest.json"));
    vi.stubEnv("GIT_CONFIG_GLOBAL", globalConfigPath);
    fs.writeFileSync(
      process.env.GH_AW_CHECKOUT_MANIFEST,
      JSON.stringify({
        [repository]: { repository, path: label === "different checkout fallback" ? other : path.basename(repoDir), runtime_selected: label !== "literal checkout fallback", scoped_push_credential: label === "scoped checkout credential" },
        [other]: { repository: other, path: other, runtime_selected: true },
      })
    );
    manifest._resetCache();

    const originalHeader = "Authorization: basic checkout-read";
    const otherHeader = "Authorization: basic other-checkout-read";
    const sharedHeader = "Authorization: basic shared-read";
    const includedHeader = "Authorization: basic included-read";
    const credFile = path.join(root, "checkout-credentials.config");
    const credContents = `[http "${SERVER_URL}/"]\n\textraheader = ${includedHeader}\n`;
    fs.writeFileSync(credFile, credContents);
    git(["config", "--local", `includeIf.gitdir:${repoDir}${path.sep}.path`, credFile]);
    writeConfigValue(EXTRAHEADER_KEY, sharedHeader, "--global", repoDir, globalConfigPath);
    writeConfigValue(EXTRAHEADER_KEY, originalHeader, "--local", repoDir, globalConfigPath);
    writeConfigValue(EXTRAHEADER_KEY, otherHeader, "--local", otherCheckout, globalConfigPath);
    const token = failure === "missing token" || label.includes("fallback") ? "" : "publisher-fixture";
    const pushHeader = `Authorization: basic ${Buffer.from(`x-access-token:${token}`).toString("base64")}`;
    const run = global.exec.getExecOutput;
    const push = vi.fn(async (cmd, args, options) => {
      expect(options.silent).toBe(true);
      if (token && label !== "scoped checkout credential") {
        expect(args).toContain("http.followRedirects=false");
        const effective = spawnSync("git", ["config", "--get-urlmatch", "http.extraheader", origin.href], {
          encoding: "utf8",
          cwd: repoDir,
          env: { ...options.env, GIT_CONFIG_GLOBAL: globalConfigPath },
        });
        expect(effective.stdout.trim()).toBe(pushHeader);
      }
      expect(readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath)).toEqual([sharedHeader, includedHeader, originalHeader]);
      expect(readConfigValues(EXTRAHEADER_KEY, null, otherCheckout, globalConfigPath)).toEqual([sharedHeader, otherHeader]);
      expect(fs.readFileSync(credFile, "utf8")).toBe(credContents);
      if (failure === "rejected") return { exitCode: 1, stdout: "", stderr: "push rejected" };
      return run(
        cmd,
        args.map(arg => (arg === "origin" ? remotePath : arg)),
        options
      );
    });
    global.exec.getExecOutput = (cmd, args, options) => {
      if (args.includes("push") && args.includes("origin")) return push(cmd, args, options);
      if (args[0] === "ls-remote") {
        expect(readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath)).toEqual([sharedHeader, includedHeader, originalHeader]);
        return run(
          cmd,
          args.map(arg => (arg === "origin" ? remotePath : arg)),
          options
        );
      }
      return run(cmd, args, options);
    };
    try {
      if (label === "create") {
        await expect(require("./git_auth_helpers.cjs").pushWithRuntimeCheckoutToken(repository, token, ["push", "origin", "HEAD:refs/heads/main"], { cwd: repoDir })).rejects.toThrow("Invalid branch");
      }
      const result = pushSignedCommits({
        owner: "org",
        repo: "target",
        githubClient: {},
        branch: "delivery",
        cwd: repoDir,
        baseRef: "HEAD^",
        signedCommits: false,
        requireExistingBranch: update,
        requireAbsentBranch: !update,
        runtimeCheckoutPush: { repository, token },
      });
      if (failure) {
        await expect(result).rejects.toThrow(failure === "origin mismatch" ? /invalid origin/ : failure === "missing token" ? /GH_AW_PR_API_TOKEN/ : /push rejected/);
      } else {
        await expect(result).resolves.toBe(tip);
        expect(git(["--git-dir", remotePath, "rev-list", "-1", "--merges", "delivery"])).toBe(tip);
      }
      expect(push).toHaveBeenCalledTimes(failure === "origin mismatch" || failure === "missing token" ? 0 : 1);
      expect(git(["remote", "get-url", "origin"])).toBe(origin.href);
      expect(readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath)).toEqual([sharedHeader, includedHeader, originalHeader]);
      expect(readConfigValues(EXTRAHEADER_KEY, null, otherCheckout, globalConfigPath)).toEqual([sharedHeader, otherHeader]);
      expect(fs.readFileSync(credFile, "utf8")).toBe(credContents);
    } finally {
      manifest._resetCache();
      if (workspace !== root) fs.unlinkSync(workspace);
    }
  });

  // ──────────────────────────────────────────────────────
  // unsetExtraheaderAllScopes
  // ──────────────────────────────────────────────────────

  describe("unsetExtraheaderAllScopes", () => {
    it("clears a value from the global scope", async () => {
      writeConfigValue(EXTRAHEADER_KEY, "Authorization: basic abc", "--global", repoDir, globalConfigPath);
      expect(readConfigValues(EXTRAHEADER_KEY, "--global", repoDir, globalConfigPath)).toHaveLength(1);

      await unsetExtraheaderAllScopes(EXTRAHEADER_KEY, repoDir);

      expect(readConfigValues(EXTRAHEADER_KEY, "--global", repoDir, globalConfigPath)).toHaveLength(0);
    });

    it("clears a value from the local scope", async () => {
      writeConfigValue(EXTRAHEADER_KEY, "Authorization: basic abc", "--local", repoDir, globalConfigPath);
      expect(readConfigValues(EXTRAHEADER_KEY, "--local", repoDir, globalConfigPath)).toHaveLength(1);

      await unsetExtraheaderAllScopes(EXTRAHEADER_KEY, repoDir);

      expect(readConfigValues(EXTRAHEADER_KEY, "--local", repoDir, globalConfigPath)).toHaveLength(0);
    });

    it("clears values from both global and local scopes simultaneously", async () => {
      writeConfigValue(EXTRAHEADER_KEY, "Authorization: basic global", "--global", repoDir, globalConfigPath);
      writeConfigValue(EXTRAHEADER_KEY, "Authorization: basic local", "--local", repoDir, globalConfigPath);
      // Both scopes have a value; --get-all should return 2
      expect(readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath)).toHaveLength(2);

      await unsetExtraheaderAllScopes(EXTRAHEADER_KEY, repoDir);

      expect(readConfigValues(EXTRAHEADER_KEY, "--global", repoDir, globalConfigPath)).toHaveLength(0);
      expect(readConfigValues(EXTRAHEADER_KEY, "--local", repoDir, globalConfigPath)).toHaveLength(0);
      expect(readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath)).toHaveLength(0);
    });

    it("does not throw when the key is absent in both scopes (exit code 5)", async () => {
      // No value written — key is absent in all scopes.
      await expect(unsetExtraheaderAllScopes(EXTRAHEADER_KEY, repoDir)).resolves.toBeUndefined();
    });

    it("clears the value from an includeIf.gitdir-referenced config file (checkout v7 style)", async () => {
      // Simulate actions/checkout@v7: it writes credentials to a separate config
      // file under RUNNER_TEMP and references it via a local includeIf.gitdir entry
      // instead of writing the extraheader directly into local/global config.
      const origRunnerTemp = process.env.RUNNER_TEMP;
      process.env.RUNNER_TEMP = root;
      try {
        const credFile = path.join(root, "git-credentials-abc123.config");
        fs.writeFileSync(credFile, `[http "${SERVER_URL}/"]\n\textraheader = Authorization: basic upstream\n`);
        const gitDirPath = repoDir + path.sep;
        runGit(["config", "--local", `includeIf.gitdir:${gitDirPath}.path`, credFile], repoDir, globalConfigPath);

        // The value is effective (visible via --get-all which resolves includes)
        expect(readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath)).toHaveLength(1);

        await unsetExtraheaderAllScopes(EXTRAHEADER_KEY, repoDir);

        // After clearing, the include file's value must be gone and no longer effective.
        const fileContents = fs.readFileSync(credFile, "utf8");
        expect(fileContents).not.toContain("extraheader");
        expect(readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath)).toHaveLength(0);
      } finally {
        if (origRunnerTemp !== undefined) {
          process.env.RUNNER_TEMP = origRunnerTemp;
        } else {
          delete process.env.RUNNER_TEMP;
        }
      }
    });
  });

  // ──────────────────────────────────────────────────────
  // overridePersistedExtraheader
  // ──────────────────────────────────────────────────────

  describe("overridePersistedExtraheader", () => {
    it("removes the global token and writes only the fork token to local scope", async () => {
      const upstreamHeader = `Authorization: basic ${Buffer.from("x-access-token:upstream").toString("base64")}`;
      const forkToken = "fork-token-123";
      const expectedForkHeader = `Authorization: basic ${Buffer.from(`x-access-token:${forkToken}`).toString("base64")}`;

      writeConfigValue(EXTRAHEADER_KEY, upstreamHeader, "--global", repoDir, globalConfigPath);

      await overridePersistedExtraheader(SERVER_URL, forkToken, repoDir);

      // Global must be empty
      expect(readConfigValues(EXTRAHEADER_KEY, "--global", repoDir, globalConfigPath)).toHaveLength(0);
      // Local must have exactly the fork token
      expect(readConfigValues(EXTRAHEADER_KEY, "--local", repoDir, globalConfigPath)).toEqual([expectedForkHeader]);
      // get-all must see exactly one header
      expect(readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath)).toEqual([expectedForkHeader]);
    });

    it("returns the upstream header that was in the global scope before the override", async () => {
      const upstreamHeader = `Authorization: basic ${Buffer.from("x-access-token:upstream").toString("base64")}`;
      writeConfigValue(EXTRAHEADER_KEY, upstreamHeader, "--global", repoDir, globalConfigPath);

      const previous = await overridePersistedExtraheader(SERVER_URL, "fork-token", repoDir);

      expect(previous).toEqual([upstreamHeader]);
    });

    it("returns an empty array and still writes fork token when no extraheader exists", async () => {
      const forkToken = "fork-only";
      const expectedForkHeader = `Authorization: basic ${Buffer.from(`x-access-token:${forkToken}`).toString("base64")}`;

      const previous = await overridePersistedExtraheader(SERVER_URL, forkToken, repoDir);

      expect(previous).toEqual([]);
      expect(readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath)).toEqual([expectedForkHeader]);
    });
  });

  // ──────────────────────────────────────────────────────
  // restorePersistedExtraheader
  // ──────────────────────────────────────────────────────

  describe("restorePersistedExtraheader", () => {
    it("removes the fork token from local and restores the upstream token to local", async () => {
      const upstreamHeader = `Authorization: basic ${Buffer.from("x-access-token:upstream").toString("base64")}`;
      const forkHeader = `Authorization: basic ${Buffer.from("x-access-token:fork").toString("base64")}`;

      // Simulate the state after an override: global is empty, local has the fork token.
      writeConfigValue(EXTRAHEADER_KEY, forkHeader, "--local", repoDir, globalConfigPath);

      await restorePersistedExtraheader(SERVER_URL, [upstreamHeader], repoDir);

      // Global must remain empty
      expect(readConfigValues(EXTRAHEADER_KEY, "--global", repoDir, globalConfigPath)).toHaveLength(0);
      // Local must have the restored upstream token
      expect(readConfigValues(EXTRAHEADER_KEY, "--local", repoDir, globalConfigPath)).toEqual([upstreamHeader]);
      // get-all must see exactly one header
      expect(readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath)).toEqual([upstreamHeader]);
    });

    it("clears all scopes and writes nothing when previousValues is empty", async () => {
      const forkHeader = `Authorization: basic ${Buffer.from("x-access-token:fork").toString("base64")}`;
      writeConfigValue(EXTRAHEADER_KEY, forkHeader, "--local", repoDir, globalConfigPath);

      await restorePersistedExtraheader(SERVER_URL, [], repoDir);

      expect(readConfigValues(EXTRAHEADER_KEY, "--global", repoDir, globalConfigPath)).toHaveLength(0);
      expect(readConfigValues(EXTRAHEADER_KEY, "--local", repoDir, globalConfigPath)).toHaveLength(0);
    });
  });

  // ──────────────────────────────────────────────────────
  // withGitHubHostToken — multi-cycle regression
  // ──────────────────────────────────────────────────────

  describe("withGitHubHostToken", () => {
    it("does not accumulate extraheader values across multiple override/restore cycles", async () => {
      // Simulates the exact production failure: actions/checkout writes the upstream
      // token to the global scope.  Without the scope-clearing fix, each restore would
      // leave the global value intact and add a new local copy, so --get-all returns
      // N+1 values on each subsequent cycle.
      const upstreamHeader = `Authorization: basic ${Buffer.from("x-access-token:upstream").toString("base64")}`;
      writeConfigValue(EXTRAHEADER_KEY, upstreamHeader, "--global", repoDir, globalConfigPath);

      const capturedCounts = [];
      mockCore.info.mockImplementation(msg => {
        const m = msg.match(/read (\d+) existing extraheader value/);
        if (m) capturedCounts.push(Number(m[1]));
      });

      // Two full override/restore cycles (simulates two retries)
      for (let i = 0; i < 2; i++) {
        await withGitHubHostToken("fork-token", async () => {}, repoDir);
      }

      // Without the fix: [1, 2] — second cycle sees global + local copies.
      // With the fix: [1, 1] — global is always cleared before each write.
      expect(capturedCounts).toEqual([1, 1]);
    });

    it("leaves exactly one extraheader value active inside the callback", async () => {
      const upstreamHeader = `Authorization: basic ${Buffer.from("x-access-token:upstream").toString("base64")}`;
      const forkToken = "fork-callback-check";
      const expectedForkHeader = `Authorization: basic ${Buffer.from(`x-access-token:${forkToken}`).toString("base64")}`;
      writeConfigValue(EXTRAHEADER_KEY, upstreamHeader, "--global", repoDir, globalConfigPath);

      let valuesInsideCallback;
      await withGitHubHostToken(
        forkToken,
        async () => {
          valuesInsideCallback = readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath);
        },
        repoDir
      );

      // Exactly one Authorization header must be active during the callback
      expect(valuesInsideCallback).toEqual([expectedForkHeader]);
    });

    it("restores exactly one extraheader value after the callback completes", async () => {
      const upstreamHeader = `Authorization: basic ${Buffer.from("x-access-token:upstream").toString("base64")}`;
      writeConfigValue(EXTRAHEADER_KEY, upstreamHeader, "--global", repoDir, globalConfigPath);

      await withGitHubHostToken("fork-token", async () => {}, repoDir);

      // After restore, exactly the upstream token should be in local scope (global was cleared)
      const allValues = readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath);
      expect(allValues).toEqual([upstreamHeader]);
    });

    it("restores the config even when the callback throws", async () => {
      const upstreamHeader = `Authorization: basic ${Buffer.from("x-access-token:upstream").toString("base64")}`;
      writeConfigValue(EXTRAHEADER_KEY, upstreamHeader, "--global", repoDir, globalConfigPath);

      await expect(
        withGitHubHostToken(
          "fork-token",
          async () => {
            throw new Error("simulated callback failure");
          },
          repoDir
        )
      ).rejects.toThrow("simulated callback failure");

      const allValues = readConfigValues(EXTRAHEADER_KEY, null, repoDir, globalConfigPath);
      expect(allValues).toEqual([upstreamHeader]);
    });
  });
});
