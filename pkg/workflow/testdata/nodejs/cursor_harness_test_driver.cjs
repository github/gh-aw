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
const prompt = "--api-key not-an-option\n$(touch /not-executed)";
const apiKey = "fixture-cursor-key";
const arch = scenario === "arm64" ? "arm64" : scenario === "unsupported-arch" ? "riscv64" : "x64";
const checksum = arch === "arm64" ? "cbba40d90d7f699874e133a5c15bf3854cee006565bd3bb00a6c79b49d62b0d0" : "6f6bf39dd2df29dcd38643cdfab0155ce71699953889f732deec123f6562bb2d";
const env = { CURSOR_API_KEY: apiKey, CURSOR_MODEL: "cursor/auto", GH_AW_PROMPT: "/prompt.md" };
if (scenario === "secret-fallback") {
  delete env.CURSOR_API_KEY;
  env.SECRET_CURSOR_API_KEY = apiKey;
}
if (scenario === "no-model") delete env.CURSOR_MODEL;
if (scenario === "missing-prompt") delete env.GH_AW_PROMPT;
const mockFS = {
  mkdtempSync: () => "/tmp/cursor-fixture",
  existsSync: () => scenario !== "missing-binary",
  readFileSync: path => {
    if (path === "/prompt.md") return prompt;
    assert.equal(path, "/tmp/cursor-fixture/cursor-agent.tar.gz");
    return Buffer.from("fixture-archive");
  },
  rmSync: (path, options) => {
    assert.equal(path, "/tmp/cursor-fixture");
    assert.equal(options.recursive, true);
    cleaned = true;
  },
};
const spawnSync = (command, args, options) => {
  assert.equal(options.shell, undefined);
  assert.equal(options.stdio, "inherit");
  calls.push({ command, args, options });
  if (scenario === "download" && command === "curl") return { status: 22 };
  if (scenario === "extraction" && command === "tar") return { status: 2 };
  if (scenario === "verification" && args[0] === "--version") return { status: 9 };
  if (scenario === "execution" && args[0] === "-p") return { status: 7 };
  return { status: 0 };
};
const mockProcess = {
  argv: ["node", scriptPath, "cursor-agent", "-p", "--force", "--trust", "--approve-mcps", "--output-format", "stream-json"],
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
});
assert.equal(cleaned, true);
const output = logs.join("");
assert.equal(output.includes(prompt), false);
assert.equal(output.includes(apiKey), false);
const failures = {
  "unsupported-arch": [0, "Unsupported Cursor Agent architecture"],
  checksum: [1, "checksum did not match"],
  download: [1, "download failed with exit code 22"],
  extraction: [2, "extraction failed with exit code 2"],
  "missing-binary": [2, "executable was not found"],
  verification: [3, "verification failed with exit code 9"],
  execution: [4, "execution failed with exit code 7"],
  "missing-prompt": [3, "GH_AW_PROMPT is required"],
};
if (failures[scenario]) {
  const [count, message] = failures[scenario];
  assert.equal(mockProcess.exitCode, 1);
  assert.equal(calls.length, count);
  assert.ok(output.includes(message), output);
} else {
  assert.equal(mockProcess.exitCode || 0, 0);
  assert.equal(calls.length, 4);
  assert.equal(calls[0].command, "curl");
  assert.equal(calls[0].args.at(-1), "https://downloads.cursor.com/lab/2026.10.14-941492e/linux/" + arch + "/agent-cli-package.tar.gz");
  assert.equal(calls[1].command, "tar");
  assert.deepEqual(Array.from(calls[1].args), ["-xzf", "/tmp/cursor-fixture/cursor-agent.tar.gz", "-C", "/tmp/cursor-fixture"]);
  assert.equal(calls[2].command, "/tmp/cursor-fixture/dist-package/cursor-agent");
  assert.deepEqual(Array.from(calls[2].args), ["--version"]);
  assert.equal(calls[3].command, calls[2].command);
  assert.deepEqual(Array.from(calls[3].args), ["-p", "--force", "--trust", "--approve-mcps", "--output-format", "stream-json", ...(scenario === "no-model" ? [] : ["--model", "auto"]), "--", prompt]);
  assert.equal(calls[3].options.env.CURSOR_API_KEY, apiKey);
}
