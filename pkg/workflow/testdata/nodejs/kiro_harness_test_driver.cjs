// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const [scriptPath, scenario] = process.argv.slice(1);
const calls = [];
const logs = [];
let cleaned = false;
const prompt = "--fixture-private-prompt";
const apiKey = "fixture-api-key";
const mcpSecret = "fixture-mcp-secret";
const arch = scenario === "arm64" ? "arm64" : scenario === "unsupported-arch" ? "riscv64" : "x64";
const checksum = arch === "arm64" ? "cf3fc7681cca9677e18c0d22371fe60d7921ca73ea9d751d78f9cb470c0dce6d" : "22eef4c19c42782316b0e24cdd3399024760eec9056b4298751cb99f33795ace";
const env = {
  KIRO_API_KEY: apiKey,
  KIRO_MODEL: "kiro/auto",
  GH_AW_ENGINE_VERSION: "2.31.1",
  GH_AW_PROMPT: "/prompt.md",
  GITHUB_WORKSPACE: "/workspace",
  GH_AW_MCP_CONFIG: "/workspace/.kiro/settings/mcp.json",
  PATH: "/usr/bin",
};
if (scenario === "secret-fallback") {
  delete env.KIRO_API_KEY;
  env.SECRET_KIRO_API_KEY = apiKey;
}
if (scenario === "missing-key") delete env.KIRO_API_KEY;
if (scenario === "missing-prompt") delete env.GH_AW_PROMPT;
if (scenario === "invalid-model") env.KIRO_MODEL = "openai/auto";
if (scenario === "empty-model") env.KIRO_MODEL = "kiro/ ";
if (scenario === "version-mismatch") env.GH_AW_ENGINE_VERSION = "2.16.1";
if (scenario === "no-mcp") delete env.GH_AW_MCP_CONFIG;
const mockFS = {
  mkdtempSync: () => "/tmp/kiro-fixture",
  existsSync: () => scenario !== "missing-binary",
  readFileSync: path => {
    if (path === "/prompt.md") return scenario === "empty-prompt" ? " \n" : prompt;
    if (path.endsWith("mcp.json")) {
      if (scenario === "invalid-mcp") return '{"secret":"' + mcpSecret;
      if (scenario === "missing-mcp-servers") return "{}";
      return JSON.stringify({
        mcpServers: {
          github: {
            url: "http://host.docker.internal:8080/mcp/github",
            headers: { Authorization: "Bearer " + mcpSecret },
          },
        },
      });
    }
    assert.equal(path, "/tmp/kiro-fixture/kiro-cli.tar.gz");
    return Buffer.from("fixture-archive");
  },
  rmSync: (path, options) => {
    assert.equal(path, "/tmp/kiro-fixture");
    assert.equal(options.recursive, true);
    cleaned = true;
  },
};
const spawnSync = (command, args, options) => {
  calls.push({ command, args, options });
  assert.equal(options.shell, undefined);
  assert.equal(options.stdio, "inherit");
  if (scenario === "download" && command === "curl") return { status: 22 };
  if (scenario === "verification" && args[0] === "--version") return { status: 9 };
  if (args[0] === "chat") {
    if (scenario === "exit3") return { status: 3 };
    if (scenario === "exit7") return { status: 7 };
    if (scenario === "signal") return { status: null, signal: "SIGTERM" };
    if (scenario === "spawn") return { error: new Error("spawn ENOENT"), status: null };
  }
  return { status: 0 };
};
const mockProcess = {
  argv: ["node", scriptPath, "kiro-cli", "chat", "--v2", "--no-interactive", "--trust-all-tools", "--require-mcp-startup"],
  env,
  arch,
  stderr: { write: text => logs.push(text) },
};
vm.runInNewContext(fs.readFileSync(scriptPath, "utf8"), {
  require: name => {
    if (name === "fs") return mockFS;
    if (name === "child_process") return { spawnSync };
    if (name === "crypto")
      return {
        createHash: algorithm => {
          assert.equal(algorithm, "sha256");
          return {
            update: data => {
              assert.equal(data.toString(), "fixture-archive");
              return {
                digest: encoding => {
                  assert.equal(encoding, "hex");
                  return scenario === "checksum" ? "bad-checksum" : checksum;
                },
              };
            },
          };
        },
      };
    return require(name);
  },
  process: mockProcess,
  Buffer,
});
assert.equal(cleaned, true);
const output = logs.join("");
for (const secret of [prompt, apiKey, mcpSecret, "Authorization"]) {
  assert.equal(output.includes(secret), false, "logs exposed " + secret);
}
assert.ok(output.includes("[kiro-harness] Starting Kiro CLI 2.31.1"));
assert.ok(output.includes("Cleaned up Kiro CLI installation; total duration="));
const failures = {
  "missing-key": [1, "KIRO_API_KEY is required"],
  "missing-prompt": [1, "GH_AW_PROMPT is required"],
  "empty-prompt": [1, "non-empty instruction"],
  "invalid-model": [1, "kiro/model format"],
  "empty-model": [1, "must include a model name"],
  "version-mismatch": [1, "supports only engine.version 2.31.1"],
  "unsupported-arch": [1, "Unsupported Kiro CLI architecture"],
  "invalid-mcp": [1, "GH_AW_MCP_CONFIG must contain valid JSON"],
  "missing-mcp-servers": [1, "must contain an mcpServers object"],
  checksum: [1, "checksum did not match"],
  download: [22, "download failed with exit code 22"],
  "missing-binary": [1, "executable was not found"],
  verification: [9, "verification failed with exit code 9"],
  exit3: [3, "required MCP server startup failed"],
  exit7: [7, "execution failed with exit code 7"],
  signal: [1, "execution failed with signal SIGTERM"],
  spawn: [1, "spawn ENOENT"],
};
if (failures[scenario]) {
  const [code, detail] = failures[scenario];
  assert.equal(mockProcess.exitCode, code);
  assert.ok(output.includes(detail), output);
  assert.equal(output.includes("Kiro CLI execution completed"), false);
  if (["missing-key", "missing-prompt", "empty-prompt", "invalid-model", "empty-model", "version-mismatch", "unsupported-arch", "invalid-mcp", "missing-mcp-servers"].includes(scenario)) {
    assert.equal(calls.length, 0, "invalid input must fail before downloading");
  }
} else {
  assert.equal(mockProcess.exitCode || 0, 0);
  assert.equal(calls.length, 4);
  assert.equal(calls[0].command, "curl");
  assert.ok(calls[0].args.at(-1).endsWith("/2.31.1/kirocli-" + (arch === "arm64" ? "aarch64" : "x86_64") + "-linux.tar.gz"));
  assert.deepEqual(Array.from(calls[1].args), ["-xzf", "/tmp/kiro-fixture/kiro-cli.tar.gz", "-C", "/tmp/kiro-fixture"]);
  assert.deepEqual(Array.from(calls[2].args), ["--version"]);
  assert.deepEqual(Array.from(calls[3].args), ["chat", "--v2", "--no-interactive", "--trust-all-tools", "--require-mcp-startup", "--model", "auto", "--", prompt]);
  assert.equal(calls[3].options.cwd, "/workspace");
  assert.equal(calls[3].options.env.KIRO_API_KEY, apiKey);
  assert.equal(calls[3].options.env.PATH, "/tmp/kiro-fixture/kirocli/bin:/usr/bin");
  assert.ok(output.includes("Kiro CLI SHA-256 checksum verified"));
  assert.ok(output.includes("Kiro CLI execution completed in "));
  assert.ok(output.includes("Prompt loaded ("));
  assert.ok(output.includes(scenario === "no-mcp" ? "No GH_AW_MCP_CONFIG path supplied" : "Native MCP configuration loaded (1 server(s))"));
}
