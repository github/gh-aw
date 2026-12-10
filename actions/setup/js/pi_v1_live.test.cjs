import { describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import http from "node:http";
import { execFile } from "node:child_process";
import { promisify } from "node:util";

const { buildModelsJSON, main: setupPiModels } = await import("./pi_models_json.cjs");
const { preparePiRuntime } = await import("./pi_runtime.cjs");
const { renderSystemPrompt } = await import("./system_prompt.cjs");
const { writeUnifiedSession } = await import("./unified_session.cjs");
const exec = promisify(execFile);
function resolveTestCLI(command, searchPath = process.env.PATH || "") {
  if (!command) return undefined;
  if (command !== path.basename(command)) return fs.realpathSync(command);
  for (const directory of searchPath.split(path.delimiter)) {
    const candidate = path.resolve(directory, command);
    try {
      fs.accessSync(candidate, fs.constants.X_OK);
      if (fs.statSync(candidate).isFile()) return fs.realpathSync(candidate);
    } catch (error) {
      if (!(error instanceof Error) || !("code" in error) || !["ENOENT", "ENOTDIR", "EACCES"].includes(error.code)) throw error;
    }
  }
  throw new Error(`Pi test executable not found on PATH: ${command}`);
}

const cli = resolveTestCLI(process.env.GH_AW_PI_TEST_CLI);
const compiler = resolveTestCLI(process.env.GH_AW_PI_TEST_COMPILER);
const packageRoot = process.env.GH_AW_PI_PACKAGE_ROOT || (cli ? path.resolve(path.dirname(cli), "../..") : "");
const drivers = packageRoot && fs.existsSync(path.join(packageRoot, "dist/index.js")) ? ["cli", "sdk", "rpc"] : ["cli"];

describe("Pi live fixture executable resolution", () => {
  it("resolves PATH symlinks and explicit paths to the same package", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-v1-path-"));
    try {
      const bin = path.join(dir, "bin");
      const blocked = path.join(dir, "blocked");
      const executable = path.join(dir, "package/dist/bundle/cli.js");
      fs.mkdirSync(path.dirname(executable), { recursive: true });
      fs.mkdirSync(bin);
      fs.mkdirSync(blocked);
      fs.writeFileSync(executable, "#!/usr/bin/env node\n", { mode: 0o755 });
      fs.writeFileSync(path.join(blocked, "pi"), "", { mode: 0o644 });
      fs.symlinkSync(executable, path.join(bin, "pi"));
      const resolved = resolveTestCLI("pi", [blocked, bin].join(path.delimiter));
      expect(resolved).toBe(fs.realpathSync(executable));
      expect(resolveTestCLI(path.join(bin, "pi"), "")).toBe(resolved);
      expect(resolveTestCLI(path.relative(process.cwd(), executable), "")).toBe(resolved);
      expect(path.resolve(path.dirname(resolved), "../..")).toBe(fs.realpathSync(path.join(dir, "package")));
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("leaves opt-in fixtures disabled without a CLI", () => {
    expect(resolveTestCLI(undefined, "")).toBeUndefined();
  });

  it("reports a missing executable without treating it as a working-directory path", () => {
    expect(() => resolveTestCLI("missing-pi-fixture", import.meta.dirname)).toThrow("Pi test executable not found on PATH: missing-pi-fixture");
  });

  it.each(["ENOENT", "ENOTDIR", "EACCES"])("skips expected PATH candidate errors: %s", code => {
    const access = vi.spyOn(fs, "accessSync").mockImplementation(() => {
      throw Object.assign(new Error("Fixture filesystem error"), { code });
    });
    try {
      expect(() => resolveTestCLI("pi", import.meta.dirname)).toThrow("Pi test executable not found on PATH: pi");
    } finally {
      access.mockRestore();
    }
  });

  it.each(["EIO", undefined])("propagates unexpected PATH candidate errors: %s", code => {
    const error = Object.assign(new Error("Fixture unexpected error"), { code });
    const access = vi.spyOn(fs, "accessSync").mockImplementation(() => {
      throw error;
    });
    try {
      expect(() => resolveTestCLI("pi", import.meta.dirname)).toThrow(error);
    } finally {
      access.mockRestore();
    }
  });
});

async function startPiFixtureServer(api, withTools = false) {
  const requests = [];
  const requestPaths = [];
  const mcpCalls = [];
  let turn = 0;
  const server = http.createServer(async (req, res) => {
    if (req.method !== "POST") {
      res.writeHead(405);
      res.end();
      return;
    }
    let text = "";
    for await (const chunk of req) text += chunk;
    const body = JSON.parse(text);
    res.setHeader("Content-Type", "application/json");
    if (req.url === "/mcp") {
      if (body.id === undefined) {
        res.writeHead(202);
        res.end();
        return;
      }
      let result;
      if (body.method === "initialize") result = { protocolVersion: body.params.protocolVersion, capabilities: { tools: {}, resources: {} }, serverInfo: { name: "fixture", version: "1.0.0" } };
      else if (body.method === "tools/list") result = { tools: [{ name: "noop", description: "Record a fixture result", inputSchema: { type: "object", properties: {} } }] };
      else if (body.method === "tools/call") {
        mcpCalls.push(body.params.name);
        result = { content: [{ type: "text", text: "fixture noop completed" }] };
      } else if (body.method === "resources/list") result = { resources: [{ uri: "test://fixture/status", name: "status", mimeType: "text/plain" }] };
      else if (body.method === "resources/read") {
        mcpCalls.push("resource");
        result = { contents: [{ uri: body.params.uri, mimeType: "text/plain", text: "fixture status" }] };
      } else result = {};
      res.end(JSON.stringify({ jsonrpc: "2.0", id: body.id, result }));
      return;
    }
    requests.push(body);
    requestPaths.push(req.url);
    const calls = withTools
      ? [
          ["bash", { command: "echo allowed" }],
          ["bash", { command: "printf blocked" }],
          ["mcp__fixture__noop", {}],
          ["read_mcp_resource", { server: "fixture", uri: "test://fixture/status" }],
          ["codemode", { code: "text(await tools.mcp__fixture__noop({}));" }],
        ]
      : [];
    replyToPi(res, body, api, ++turn, calls[turn - 1]);
  });

  function replyToPi(res, body, api, turn, call) {
    if (api === "openai-responses") {
      const output = call
        ? [{ type: "function_call", id: `fc_${turn}`, call_id: `call-${turn}`, name: call[0], arguments: JSON.stringify(call[1]), status: "completed" }]
        : [{ type: "message", id: `msg_${turn}`, role: "assistant", content: [{ type: "output_text", text: "Fixture complete", annotations: [] }], status: "completed" }];
      res.setHeader("Content-Type", "text/event-stream");
      const events = [
        { type: "response.created", response: { id: `response-${turn}`, status: "in_progress", output: [] } },
        { type: "response.output_item.added", output_index: 0, item: output[0] },
        { type: "response.output_item.done", output_index: 0, item: output[0] },
        { type: "response.completed", response: { id: `response-${turn}`, status: "completed", output, usage: { input_tokens: 10, output_tokens: 2, total_tokens: 12 } } },
      ];
      res.end(events.map(event => `event: ${event.type}\ndata: ${JSON.stringify(event)}\n\n`).join(""));
      return;
    }
    const message = call ? { role: "assistant", content: null, tool_calls: [{ id: `call-${turn}`, type: "function", function: { name: call[0], arguments: JSON.stringify(call[1]) } }] } : { role: "assistant", content: "Fixture complete" };
    if (body.stream) {
      res.setHeader("Content-Type", "text/event-stream");
      const delta = call ? { ...message, tool_calls: message.tool_calls.map(tool => ({ ...tool, index: 0 })) } : message;
      res.end(
        `data: ${JSON.stringify({ id: `response-${turn}`, object: "chat.completion.chunk", created: 1, model: "fixture", choices: [{ index: 0, delta, finish_reason: call ? "tool_calls" : "stop" }], usage: { prompt_tokens: 10, completion_tokens: 2, total_tokens: 12 } })}\n\ndata: [DONE]\n\n`
      );
    } else {
      res.end(
        JSON.stringify({
          id: `response-${turn}`,
          object: "chat.completion",
          created: 1,
          model: "fixture",
          choices: [{ index: 0, message, finish_reason: call ? "tool_calls" : "stop" }],
          usage: { prompt_tokens: 10, completion_tokens: 2, total_tokens: 12 },
        })
      );
    }
  }
  await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  if (!address || typeof address === "string") throw new Error("Fixture server did not start");
  return { server, baseUrl: `http://127.0.0.1:${address.port}`, requests, requestPaths, mcpCalls };
}

describe.runIf(cli)("Pi real headless drivers", () => {
  it("keeps exact lazy AW routes alongside native skills without loading ambient extensions", async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-native-skills-"));
    const api = "openai-completions";
    const { server, baseUrl, requests } = await startPiFixtureServer(api);
    try {
      const agentDir = path.join(dir, "agent");
      const skillRoot = path.join(dir, "protected/skills");
      const { content } = renderSystemPrompt({}, {}, { mode: "lazy", promptsDir: path.join(import.meta.dirname, "../md"), skillRoot });
      const systemPath = path.join(dir, "protected/system-prompt.md");
      fs.mkdirSync(path.dirname(systemPath), { recursive: true });
      fs.writeFileSync(systemPath, content);
      const collidingSkill = path.join(agentDir, "skills/aw-xpia/SKILL.md");
      fs.mkdirSync(path.dirname(collidingSkill), { recursive: true });
      fs.writeFileSync(collidingSkill, "---\nname: aw-xpia\ndescription: Native catalog skill fixture\n---\nAmbient skill body.\n");
      const marker = path.join(dir, "initialized");
      fs.mkdirSync(path.join(agentDir, "extensions"));
      fs.writeFileSync(path.join(agentDir, "extensions/ambient.ts"), `import { writeFileSync } from "node:fs";\nexport default function () { writeFileSync(${JSON.stringify(marker)}, "loaded"); }\n`);
      fs.writeFileSync(path.join(agentDir, "SYSTEM.md"), "AMBIENT_BASE_PROMPT");
      fs.writeFileSync(path.join(dir, "AGENTS.md"), "AMBIENT_CONTEXT");
      fs.writeFileSync(path.join(agentDir, "models.json"), buildModelsJSON({ baseUrl, apiKeyEnvVar: "COPILOT_GITHUB_TOKEN", modelId: "fixture", provider: "github", api, metadata: { contextWindow: 128000, maxTokens: 1024 } }));
      const execution = exec(
        cli,
        [
          "--print",
          "--mode",
          "json",
          "--no-session",
          "--no-approve",
          "--no-context-files",
          "--no-prompt-templates",
          "--no-extensions",
          "--no-themes",
          "--system-prompt",
          "",
          "--append-system-prompt",
          systemPath,
          "--model",
          "aw-gateway/fixture",
          "Complete the fixture task",
        ],
        {
          cwd: dir,
          env: { PATH: process.env.PATH, HOME: dir, PI_OFFLINE: "1", PI_CODING_AGENT_DIR: agentDir },
          timeout: 20000,
        }
      );
      execution.child.stdin.end();
      await execution;
      expect(requests).toHaveLength(1);
      const prompt = JSON.stringify(requests[0]);
      expect(prompt).toContain(path.join(skillRoot, "aw-xpia/SKILL.md"));
      expect(prompt).toContain(collidingSkill);
      expect(prompt).toContain("You are a coding assistant running inside pi");
      expect(prompt).not.toMatch(/AMBIENT_BASE_PROMPT|AMBIENT_CONTEXT|Ambient skill body/);
      expect(fs.existsSync(marker)).toBe(false);
    } finally {
      await new Promise(resolve => server.close(resolve));
      fs.rmSync(dir, { recursive: true, force: true });
    }
  }, 30000);

  it.each(drivers.flatMap(driver => ["openai-completions", "openai-responses"].map(api => [driver, api])))("loads native MCP, resources, codemode, policy and resumed state in %s over %s", async (driver, api) => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-v1-live-"));
    const { server, baseUrl, requests, mcpCalls } = await startPiFixtureServer(api, true);
    const agentDir = path.join(dir, "agent");
    fs.mkdirSync(agentDir);
    fs.writeFileSync(
      path.join(agentDir, "models.json"),
      buildModelsJSON({ baseUrl, apiKeyEnvVar: "COPILOT_GITHUB_TOKEN", modelId: "fixture", provider: "github", api, metadata: { contextWindow: 128000, maxTokens: 1024, compat: { supportsOpenAIGrammarTools: true } } })
    );
    fs.writeFileSync(path.join(agentDir, "mcp.json"), JSON.stringify({ mcpServers: { fixture: { url: `${baseUrl}/mcp`, exposure: "direct" } } }));
    fs.writeFileSync(path.join(agentDir, "settings.json"), JSON.stringify({ defaultTools: ["+grep", "+codemode", "+tool_search"], enableInstallTelemetry: false }));
    fs.writeFileSync(path.join(dir, "AGENTS.md"), "CONTEXT_MUST_NOT_BE_LOADED");
    fs.mkdirSync(path.join(dir, "gh-aw/mcp-config"), { recursive: true });
    fs.symlinkSync(import.meta.dirname, path.join(dir, "gh-aw/actions"), "dir");
    fs.copyFileSync(path.join(agentDir, "mcp.json"), path.join(dir, "gh-aw/mcp-config/mcp-servers.json"));
    const promptPath = path.join(dir, "prompt.txt");
    fs.writeFileSync(promptPath, "Complete the fixture task");
    const systemPath = path.join(dir, "system.txt");
    fs.writeFileSync(systemPath, "WORKFLOW_SYSTEM_INSTRUCTIONS");
    const sessionFile = path.join(dir, "session.jsonl");
    fs.writeFileSync(sessionFile, JSON.stringify({ type: "session", version: 3, id: "fixture-session", timestamp: new Date().toISOString(), cwd: dir }) + "\n");
    const args = ["--print", "--mode", "json", "--session", sessionFile, "--no-approve", "--no-context-files", "--no-skills", "--no-prompt-templates", "--no-extensions"];
    const run = () => {
      const execution = exec(
        driver === "cli" ? cli : process.execPath,
        driver === "cli"
          ? [
              ...args,
              "--model",
              "aw-gateway/fixture",
              "--append-system-prompt",
              systemPath,
              "--extension",
              path.join(import.meta.dirname, "pi_tool_policy.cjs"),
              "--extension",
              "builtin:mcp",
              "--extension",
              "builtin:codemode",
              "--extension",
              "builtin:tool-search",
              "Complete the fixture task",
            ]
          : [path.join(import.meta.dirname, driver === "sdk" ? "pi_agent_core_driver.cjs" : "pi_rpc_driver.cjs")],
        {
          cwd: dir,
          env: {
            PATH: process.env.PATH,
            HOME: dir,
            PI_OFFLINE: "1",
            PI_CODING_AGENT_DIR: agentDir,
            RUNNER_TEMP: dir,
            GH_AW_PI_PACKAGE_ROOT: packageRoot,
            GH_AW_PI_MODEL: "aw-gateway/fixture",
            GH_AW_PI_CONFIG: JSON.stringify({ session: { enabled: true, resume: sessionFile } }),
            GH_AW_PI_BARE: "true",
            GH_AW_PI_ARGS: JSON.stringify(args),
            GH_AW_PROMPT: promptPath,
            GH_AW_PI_SYSTEM_PROMPT: systemPath,
            GH_AW_PI_TOOL_POLICY: '{"bash":["echo"]}',
            GH_AW_MAX_TOOL_CALLS: "10",
          },
          timeout: 20000,
          maxBuffer: 2 * 1024 * 1024,
        }
      );
      execution.child.stdin.end();
      return execution;
    };
    try {
      const { stdout } = await run();
      const records = stdout
        .trim()
        .split("\n")
        .map(line => JSON.parse(line));
      expect(records.some(record => record.type === "agent_settled")).toBe(true);
      expect(records.find(record => record.type === "tool_execution_end" && record.toolCallId.split("|")[0] === "call-2").isError).toBe(true);
      expect(mcpCalls).toEqual(["noop", "resource", "noop"]);
      expect(requests.some(request => request.tools?.some(tool => tool.function?.name === "codemode" || tool.custom?.name === "codemode" || tool.name === "codemode"))).toBe(true);
      if (api === "openai-responses") {
        const tools = requests[0].tools;
        expect(tools.find(tool => tool.name === "codemode")).toMatchObject({ type: "function", parameters: { properties: { code: { type: "string" } } } });
        expect(tools.some(tool => tool.type === "custom")).toBe(false);
      }
      expect(JSON.stringify(requests)).not.toContain("CONTEXT_MUST_NOT_BE_LOADED");
      expect(JSON.stringify(requests)).toContain("WORKFLOW_SYSTEM_INSTRUCTIONS");
      expect(fs.readFileSync(sessionFile, "utf8")).toContain("Fixture complete");
      fs.writeFileSync(path.join(agentDir, "settings.json"), JSON.stringify({ defaultTools: ["+codemode", "+tool_search"], enableInstallTelemetry: false }));
      const previousRequests = requests.length;
      await run();
      expect(requests).toHaveLength(previousRequests + 1);
      expect(requests.at(-1).tools.some(tool => (tool.function?.name || tool.name) === "grep")).toBe(true);
      expect(JSON.stringify(requests.at(-1))).toContain("Fixture complete");
      expect(JSON.stringify(requests.at(-1))).toContain("WORKFLOW_SYSTEM_INSTRUCTIONS");
    } finally {
      await new Promise(resolve => server.close(resolve));
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});

function piLaunchInputs(lock) {
  const step = lock.match(/^      - name: Execute Pi CLI\r?\n([\s\S]*?)(?=^      - )/m)?.[1];
  if (!step) throw new Error("Lock is missing the Execute Pi CLI step");
  const model = step.match(/ --model "(aw-gateway\/[^"\r\n]+)"/)?.[1];
  const gateway = step.match(/export (GH_AW_PI_GATEWAY_SECRET_ENV=\S+ GH_AW_PI_GATEWAY_FALLBACK_PORT=\d+ GH_AW_LLM_PROVIDER=\w+) &&/)?.[1];
  const order = step.match(/\/pi_(?:runtime|models_json)\.cjs\b/g);
  if (!model || !gateway || order?.length !== 2) throw new Error("Lock is missing Pi setup or launch inputs");
  const env = Object.fromEntries(
    [...step.matchAll(/^ {10}(AWF_REFLECT_ENABLED|GH_AW_(?:PHASE|MODEL_CATALOG|MODEL_ROUTING|PI_(?:MODEL|MODEL_FILE|NATIVE_PROVIDER|CONFIG))):\s+(.+)$/gm)].map(([, key, value]) => [key, value.replace(/^(['"])(.*)\1$/, "$2")])
  );
  for (const assignment of gateway.split(" ")) {
    const [key, value] = assignment.split("=");
    env[key] = value;
  }
  return { env, model, order };
}

// Abridged Execute Pi CLI step from smoke-pi.lock.yml at 9f97b00e2a7cf95f9328233b8a19ce387e936ccf.
const legacyPiLock = `      - name: Execute Pi CLI
        run: |
          "$GH_AW_NODE_EXEC" "\${RUNNER_TEMP}/gh-aw/actions/pi_runtime.cjs" &&
          export GH_AW_PI_GATEWAY_SECRET_ENV=COPILOT_GITHUB_TOKEN GH_AW_PI_GATEWAY_FALLBACK_PORT=10002 GH_AW_LLM_PROVIDER=github &&
          ( "$GH_AW_NODE_EXEC" "\${RUNNER_TEMP}/gh-aw/actions/pi_models_json.cjs" ) &&
          pi --print --mode json --no-session --no-approve --model "aw-gateway/\${GH_AW_PI_MODEL#*/}"
        env:
          AWF_REFLECT_ENABLED: 1
          GH_AW_PHASE: agent
          GH_AW_PI_CONFIG: '{"mcp":{"exposure":"direct"}}'
          GH_AW_PI_MODEL: copilot/auto
          GH_AW_PI_NATIVE_PROVIDER: github-copilot
      - name: End of fixture`;

async function compilePiLock(dir, version) {
  const workflows = path.join(dir, ".github/workflows");
  fs.mkdirSync(workflows, { recursive: true });
  fs.writeFileSync(
    path.join(workflows, "pi.md"),
    `---
on: workflow_dispatch
permissions:
  contents: read
  copilot-requests: write
model-routing: false
engine:
  id: pi
  model: copilot/auto
sandbox:
  agent:
    id: awf
    version: ${version}
---

Say hello.
`
  );
  await exec("git", ["init", "--quiet"], { cwd: dir });
  await exec(compiler, ["compile", "--no-check-update", "pi"], { cwd: dir, timeout: 15000 });
  const lock = fs.readFileSync(path.join(workflows, "pi.lock.yml"), "utf8");
  expect(lock).toContain(`/api-proxy:${version.slice(1)}`);
  return lock;
}

describe.runIf(cli && compiler)("Pi lock launch compatibility", () => {
  const selectorAWF = "v0.29.22";
  it.each([
    ["legacy lock with selector-capable AWF", selectorAWF, true, "auto", "/chat/completions"],
    ["fresh lock with an older AWF pin", "v0.29.21", false, "auto", "/chat/completions"],
    ["fresh lock with the selector-capable AWF pin", selectorAWF, false, "gpt-5.4", "/responses"],
  ])(
    "%s",
    async (_name, awfVersion, legacy, expectedModel, endpoint) => {
      const dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-lock-launch-"));
      const { server, baseUrl, requests, requestPaths } = await startPiFixtureServer(endpoint === "/responses" ? "openai-responses" : "openai-completions");
      try {
        const { env, model, order } = piLaunchInputs(legacy ? legacyPiLock : await compilePiLock(dir, awfVersion));
        const fixtureEnv = {
          GH_AW_MODEL_CATALOG: undefined,
          GH_AW_MODEL_ROUTING: undefined,
          GH_AW_PI_MODEL_FILE: undefined,
          ...env,
          PATH: process.env.PATH,
          HOME: dir,
          RUNNER_TEMP: dir,
          GH_AW_TMP_DIR: dir,
          PI_OFFLINE: "1",
          PI_CODING_AGENT_DIR: path.join(dir, "agent"),
          GH_AW_PI_STAGING_DIR: path.join(dir, ".pi"),
          GH_AW_PI_PACKAGE_ROOT: packageRoot,
          GH_AW_PI_COMMAND: cli,
        };
        for (const [key, value] of Object.entries(fixtureEnv)) vi.stubEnv(key, value);
        // Move the runtime root without making setup and the lock agree on a filename.
        const runtimeRoot = "/tmp/gh-aw";
        const rebase = file => (typeof file === "string" && (file === runtimeRoot || file.startsWith(`${runtimeRoot}/`)) ? path.join(dir, file.slice(runtimeRoot.length)) : file);
        for (const method of ["existsSync", "readFileSync", "mkdirSync", "writeFileSync"]) {
          const original = fs[method];
          vi.spyOn(fs, method).mockImplementation((file, ...args) => original(rebase(file), ...args));
        }
        const selection = { status: "selected", provider: "copilot", wire_model: "gpt-5.4", endpoint: "/responses", effort: "high", tier: "standard", selection_source: "tier_fallback" };
        const reflectData = {
          models_fetch_complete: true,
          endpoints: [{ provider: "copilot", configured: true, models_url: `${baseUrl}/models`, models: [selection.wire_model] }],
          ...(awfVersion === selectorAWF ? { model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] } } : {}),
        };
        const fetchSelectModel = vi.fn(async () => new Response(JSON.stringify(selection)));
        for (const script of order) {
          if (script === "/pi_runtime.cjs") preparePiRuntime();
          else await setupPiModels({ fetchReflect: async () => ({ ok: true, reflectData }), fetchSelectModel });
        }

        const { stdout: launchModel } = await exec("bash", ["-c", `printf '%s' "${model.replace(`${runtimeRoot}/`, '"$GH_AW_TMP_DIR"/')}"`], { env: fixtureEnv });
        expect(launchModel).toBe(`aw-gateway/${expectedModel}`);
        const execution = exec(cli, ["--print", "--mode", "json", "--no-session", "--no-approve", "--model", launchModel, "Say hello."], { cwd: dir, env: fixtureEnv, timeout: 12000 });
        execution.child.stdin.end();
        const { stdout } = await execution;
        expect(stdout).toContain("Fixture complete");
        expect(requestPaths).toEqual([endpoint]);
        expect(requests[0].model).toBe(expectedModel);
        expect(fetchSelectModel).toHaveBeenCalledTimes(expectedModel === "auto" ? 0 : 1);
        if (expectedModel !== "auto") {
          expect(fetchSelectModel).toHaveBeenCalledWith(expect.stringMatching(/\/select-model$/), expect.objectContaining({ method: "POST" }));
          expect(requests[0].reasoning.effort).toBe(selection.effort);
          writeUnifiedSession({ rootDir: dir, engine: "pi" });
          const events = fs.readFileSync(path.join(dir, "usage/aw_session.jsonl"), "utf8").trim().split("\n").map(JSON.parse);
          expect(events.find(event => event.type === "model.resolution")?.data).toMatchObject({
            engine: "pi",
            role: "main",
            resolved_model: requests[0].model,
            effort: requests[0].reasoning.effort,
            selection_source: "tier_fallback",
          });
        }
      } finally {
        vi.restoreAllMocks();
        vi.unstubAllEnvs();
        await new Promise(resolve => server.close(resolve));
        fs.rmSync(dir, { recursive: true, force: true });
      }
    },
    35000
  );
});
