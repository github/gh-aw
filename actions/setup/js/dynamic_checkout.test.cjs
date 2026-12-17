// @ts-check

/**
 * Tests for dynamic_checkout.cjs - Multi-repo checkout utilities
 *
 * Note: These tests are limited because dynamic_checkout.cjs relies heavily on:
 * - GitHub Actions `exec` global for git commands
 * - GitHub Actions `core` global for logging
 *
 * Testing the actual checkout functionality requires mocking these globals,
 * which is done via setup_globals_mock.cjs in more complex integration tests.
 * Here we test the module structure and pure functions where possible.
 */

import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";

const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { execFile } = require("node:child_process");
const { getCurrentCheckoutRepo, checkoutRepo, createCheckoutManager } = require("./dynamic_checkout.cjs");

describe("dynamic_checkout exports", () => {
  it("should export getCurrentCheckoutRepo function", () => {
    expect(typeof getCurrentCheckoutRepo).toBe("function");
  });

  it("should export checkoutRepo function", () => {
    expect(typeof checkoutRepo).toBe("function");
  });

  it("should export createCheckoutManager function", () => {
    expect(typeof createCheckoutManager).toBe("function");
  });
});

describe("createCheckoutManager", () => {
  let mockExec;
  let mockCore;
  let originalExec;
  let originalCore;

  beforeEach(() => {
    // Save original globals
    originalExec = global.exec;
    originalCore = global.core;

    // Create mocks
    mockExec = {
      exec: vi.fn().mockResolvedValue(0),
      getExecOutput: vi.fn().mockResolvedValue({
        stdout: "https://github.com/owner/original-repo.git\n",
        stderr: "",
        exitCode: 0,
      }),
    };

    mockCore = {
      info: vi.fn(),
      error: vi.fn(),
      warning: vi.fn(),
      debug: vi.fn(),
    };

    global.exec = mockExec;
    global.core = mockCore;
  });

  afterEach(() => {
    // Restore globals
    global.exec = originalExec;
    global.core = originalCore;
  });

  it("should create a manager with getCurrent and switchTo methods", () => {
    const manager = createCheckoutManager("fake-token");

    expect(typeof manager.getCurrent).toBe("function");
    expect(typeof manager.switchTo).toBe("function");
  });

  it("should respect defaultBaseBranch option", () => {
    const manager = createCheckoutManager("fake-token", { defaultBaseBranch: "develop" });

    // The manager is created, we can't easily test internal state
    // but we verify it doesn't throw
    expect(manager).toBeDefined();
  });
});

describe("checkoutRepo slug validation", () => {
  let mockExec;
  let mockCore;
  let originalExec;
  let originalCore;

  beforeEach(() => {
    originalExec = global.exec;
    originalCore = global.core;

    mockExec = {
      exec: vi.fn().mockResolvedValue(0),
      getExecOutput: vi.fn().mockResolvedValue({
        stdout: "",
        stderr: "",
        exitCode: 0,
      }),
    };

    mockCore = {
      info: vi.fn(),
      error: vi.fn(),
      warning: vi.fn(),
      debug: vi.fn(),
    };

    global.exec = mockExec;
    global.core = mockCore;
  });

  afterEach(() => {
    global.exec = originalExec;
    global.core = originalCore;
  });

  it("should reject invalid repo slug without slash", async () => {
    const result = await checkoutRepo("invalid-slug-no-slash", "fake-token");

    expect(result.success).toBe(false);
    expect(result.error).toContain("Invalid repository slug");
    expect(result.error).toContain("Expected format: owner/repo");
  });

  it("should reject repo slug with extra slashes", async () => {
    const result = await checkoutRepo("owner/repo/extra", "fake-token");

    expect(result.success).toBe(false);
    expect(result.error).toContain("Invalid repository slug");
    expect(result.error).toContain("Expected format: owner/repo");
  });

  it("should reject empty owner", async () => {
    const result = await checkoutRepo("/repo", "fake-token");

    expect(result.success).toBe(false);
    expect(result.error).toContain("Invalid repository slug");
  });

  it("should reject empty repo", async () => {
    const result = await checkoutRepo("owner/", "fake-token");

    expect(result.success).toBe(false);
    expect(result.error).toContain("Invalid repository slug");
  });

  it("should reject empty string", async () => {
    const result = await checkoutRepo("", "fake-token");

    expect(result.success).toBe(false);
    expect(result.error).toContain("Invalid repository slug");
  });

  it("should accept valid repo slug format", async () => {
    // This will proceed to try git commands, which will fail in mocks
    // but that's ok - we're testing slug validation passed
    const result = await checkoutRepo("owner/repo", "fake-token");

    // Should have proceeded past validation (may fail at git commands)
    // Either it succeeds or fails for git-related reasons, not slug validation
    if (!result.success) {
      expect(result.error).not.toContain("Invalid repository slug");
    }
  });

  it("should fail with error when specified branch does not exist, not silently fall back", async () => {
    // Simulate git checkout failing for the specified branch
    let callCount = 0;
    mockExec.exec = vi.fn().mockImplementation((_cmd, args) => {
      if (args && args[0] === "checkout") {
        throw new Error("fatal: Remote branch develop not found");
      }
      return Promise.resolve(0);
    });

    const result = await checkoutRepo("owner/repo", "fake-token", { baseBranch: "develop" });

    // Should fail with an error about the branch, NOT silently fall back to master
    expect(result.success).toBe(false);
    expect(result.error).toContain("develop");
    expect(result.error).not.toContain("master");
  });

  it("should fail with error when 'main' branch does not exist, not silently fall back to master", async () => {
    // Simulate git checkout failing for 'main' - previously this would silently try 'master'
    mockExec.exec = vi.fn().mockImplementation((_cmd, args) => {
      if (args && args[0] === "checkout") {
        throw new Error("fatal: Remote branch main not found");
      }
      return Promise.resolve(0);
    });

    const result = await checkoutRepo("owner/repo", "fake-token", { baseBranch: "main" });

    // Should fail rather than silently trying 'master'
    expect(result.success).toBe(false);
    expect(result.error).toContain("main");
  });
});

describe("checkoutRepo extraheader credential handling", () => {
  let mockExec;
  let mockCore;
  let originalExec;
  let originalCore;
  let originalServerUrl;

  beforeEach(() => {
    originalExec = global.exec;
    originalCore = global.core;
    originalServerUrl = process.env.GITHUB_SERVER_URL;
    mockCore = { info: vi.fn(), error: vi.fn(), warning: vi.fn(), debug: vi.fn(), setSecret: vi.fn() };
    global.core = mockCore;
    mockExec = {
      exec: vi.fn().mockResolvedValue(0),
      getExecOutput: vi.fn().mockImplementation((_command, args) =>
        Promise.resolve({
          stdout: args[0] === "remote" ? `${process.env.GITHUB_SERVER_URL || "https://github.com"}/owner/repo.git\n` : "Authorization: basic ROOT",
          stderr: "",
          exitCode: 0,
        })
      ),
    };
    global.exec = mockExec;
  });

  afterEach(() => {
    global.exec = originalExec;
    global.core = originalCore;
    if (originalServerUrl === undefined) delete process.env.GITHUB_SERVER_URL;
    else process.env.GITHUB_SERVER_URL = originalServerUrl;
  });

  it("uses only the fallback token even with persisted root and destination credentials", async () => {
    const requests = [];
    const server = http.createServer((request, response) => {
      const authorizations = [];
      for (let i = 0; i < request.rawHeaders.length; i += 2) {
        if (request.rawHeaders[i].toLowerCase() === "authorization") authorizations.push(request.rawHeaders[i + 1]);
      }
      requests.push({ url: request.url, authorizations });
      response.writeHead(403);
      response.end();
    });
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
    const serverUrl = `http://127.0.0.1:${server.address().port}`;
    process.env.GITHUB_SERVER_URL = serverUrl;
    const configPath = path.join(process.cwd(), `.dynamic-checkout-auth-${process.pid}-${Date.now()}.config`);
    const config = `[http "${serverUrl}/"]\n\textraheader = Authorization: basic ROOT\n[http "${serverUrl}/owner/repo.git"]\n\textraheader = Authorization: basic SCOPED\n`;

    try {
      fs.writeFileSync(configPath, config, { flag: "wx" });
      const realFetch = (repo, env) =>
        new Promise(resolve => {
          execFile(
            "git",
            ["fetch", `${serverUrl}/${repo}.git`, "--prune"],
            {
              env: { ...env, GIT_CONFIG_GLOBAL: configPath, GIT_CONFIG_NOSYSTEM: "1", GIT_TERMINAL_PROMPT: "0" },
            },
            () => resolve()
          );
        });
      mockExec.exec.mockImplementation(async (_command, args, options) => {
        if (args[0] !== "fetch") return 0;
        await realFetch("owner/repo", options.env);
        await realFetch("other/repo", options.env);
        return 0;
      });
      const result = await checkoutRepo("owner/repo", "fallback-token", { independentAuth: true });
      await realFetch("other/root", { ...process.env, GIT_CONFIG_COUNT: "0" });

      expect(result.success).toBe(true);
      expect(requests).toHaveLength(3);
      expect(requests[0].url).toMatch(/^\/owner\/repo\.git\//);
      expect(requests[0].authorizations).toEqual([`basic ${Buffer.from("x-access-token:fallback-token").toString("base64")}`]);
      expect(requests[1].url).toMatch(/^\/other\/repo\.git\//);
      expect(requests[1].authorizations).toEqual(["basic ROOT"]);
      expect(requests[2].url).toMatch(/^\/other\/root\.git\//);
      expect(requests[2].authorizations).toEqual(["basic ROOT"]);
      expect(fs.readFileSync(configPath, "utf8")).toBe(config);
      expect(mockExec.exec).toHaveBeenCalledWith("git", ["remote", "set-url", "origin", `${serverUrl}/owner/repo.git`]);
      expect(mockExec.exec.mock.calls.map(([, args]) => args)).not.toContainEqual(expect.arrayContaining(["fallback-token"]));
      expect(JSON.stringify([...mockCore.info.mock.calls, ...mockCore.error.mock.calls])).not.toContain("fallback-token");
      expect(mockCore.setSecret).toHaveBeenCalledWith("fallback-token");
    } finally {
      if (fs.existsSync(configPath)) fs.unlinkSync(configPath);
      await new Promise(resolve => server.close(resolve));
    }
  });

  it("keeps the token scoped to the fetch without writing git config", async () => {
    const result = await checkoutRepo("owner/repo", "fake-token", { independentAuth: true });
    expect(result.success).toBe(true);
    const calls = mockExec.exec.mock.calls;
    expect(calls.some(([, args]) => args[0] === "config")).toBe(false);
    const fetch = calls.find(([, args]) => args[0] === "fetch");
    const count = Number(fetch[2].env.GIT_CONFIG_COUNT);
    expect(fetch[2].env[`GIT_CONFIG_VALUE_${count - 2}`]).toBe(`Authorization: basic ${Buffer.from("x-access-token:fake-token").toString("base64")}`);
    expect(calls.filter(([, args]) => args[0] !== "fetch").every(([, , options]) => !options?.env)).toBe(true);
  });

  it("preserves the default persisted-credential behavior", async () => {
    const result = await checkoutRepo("owner/repo", "fake-token");
    expect(result.success).toBe(true);
    expect(mockExec.getExecOutput).toHaveBeenCalled();
    expect(mockExec.exec).toHaveBeenCalledWith("git", ["fetch", "origin", "--prune"]);
    expect(mockExec.exec.mock.calls.some(([, args]) => args[0] === "config")).toBe(false);
  });

  it("preserves the default no-persisted-credential behavior", async () => {
    mockExec.getExecOutput.mockResolvedValue({ stdout: "", stderr: "", exitCode: 1 });
    const result = await checkoutRepo("owner/repo", "fake-token");
    expect(result.success).toBe(true);
    expect(mockExec.exec.mock.calls.some(([, args]) => args[0] === "config")).toBe(true);
    expect(mockExec.exec).toHaveBeenCalledWith("git", ["fetch", "origin", "--prune"]);
  });

  it("requires a token before changing the remote for independent authentication", async () => {
    const result = await checkoutRepo("owner/repo", "", { independentAuth: true });
    expect(result.success).toBe(false);
    expect(mockExec.exec).not.toHaveBeenCalled();
  });

  it("passes independent authentication through the checkout manager", async () => {
    mockExec.getExecOutput.mockImplementation((_command, args) => Promise.resolve({ stdout: args[0] === "remote" ? "https://github.com/owner/repo.git\n" : "https://github.com/owner/old.git\n", stderr: "", exitCode: 0 }));
    const manager = createCheckoutManager("fake-token", { independentAuth: true });
    const result = await manager.switchTo("owner/repo");
    expect(result.success).toBe(true);
    const fetch = mockExec.exec.mock.calls.find(([, args]) => args[0] === "fetch");
    const count = Number(fetch[2].env.GIT_CONFIG_COUNT);
    expect(fetch[2].env[`GIT_CONFIG_VALUE_${count - 2}`]).toBe(`Authorization: basic ${Buffer.from("x-access-token:fake-token").toString("base64")}`);
  });

  it("refuses a rewritten remote before sending credentials", async () => {
    mockExec.getExecOutput.mockResolvedValue({ stdout: "https://attacker.invalid/owner/repo.git\n", stderr: "", exitCode: 0 });
    const result = await checkoutRepo("owner/repo", "fake-token", { independentAuth: true });
    expect(result.success).toBe(false);
    expect(mockExec.exec.mock.calls.some(([, args]) => args[0] === "fetch")).toBe(false);
    expect(JSON.stringify(mockCore.error.mock.calls)).not.toContain("attacker.invalid");
  });
});

describe("getCurrentCheckoutRepo URL parsing", () => {
  let mockCore;
  let originalExec;
  let originalCore;

  beforeEach(() => {
    originalExec = global.exec;
    originalCore = global.core;

    mockCore = {
      info: vi.fn(),
      error: vi.fn(),
      warning: vi.fn(),
      debug: vi.fn(),
    };

    global.core = mockCore;
  });

  afterEach(() => {
    global.exec = originalExec;
    global.core = originalCore;
  });

  it("should parse HTTPS URL format", async () => {
    global.exec = {
      getExecOutput: vi.fn().mockResolvedValue({
        stdout: "https://github.com/owner/repo.git\n",
        stderr: "",
        exitCode: 0,
      }),
    };

    const result = await getCurrentCheckoutRepo();
    expect(result).toBe("owner/repo");
  });

  it("should parse HTTPS URL without .git suffix", async () => {
    global.exec = {
      getExecOutput: vi.fn().mockResolvedValue({
        stdout: "https://github.com/my-org/my-project\n",
        stderr: "",
        exitCode: 0,
      }),
    };

    const result = await getCurrentCheckoutRepo();
    expect(result).toBe("my-org/my-project");
  });

  it("should parse SSH URL format", async () => {
    global.exec = {
      getExecOutput: vi.fn().mockResolvedValue({
        stdout: "git@github.com:owner/repo.git\n",
        stderr: "",
        exitCode: 0,
      }),
    };

    const result = await getCurrentCheckoutRepo();
    expect(result).toBe("owner/repo");
  });

  it("should handle GitHub Enterprise URLs", async () => {
    global.exec = {
      getExecOutput: vi.fn().mockResolvedValue({
        stdout: "https://github.mycompany.com/team/project.git\n",
        stderr: "",
        exitCode: 0,
      }),
    };

    const result = await getCurrentCheckoutRepo();
    expect(result).toBe("team/project");
  });

  it("should return null on git command error", async () => {
    global.exec = {
      getExecOutput: vi.fn().mockRejectedValue(new Error("git not found")),
    };

    const result = await getCurrentCheckoutRepo();
    expect(result).toBeNull();
  });

  it("should normalize to lowercase", async () => {
    global.exec = {
      getExecOutput: vi.fn().mockResolvedValue({
        stdout: "https://github.com/Owner/Repo.git\n",
        stderr: "",
        exitCode: 0,
      }),
    };

    const result = await getCurrentCheckoutRepo();
    expect(result).toBe("owner/repo");
  });
});
