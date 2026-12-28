import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import childProcess from "node:child_process";
import fs from "fs";
import os from "os";
import path from "path";
import Ajv from "ajv";
import { addDependencySchema, createSubmissionTracker } from "./safe_output_submission.cjs";

describe("pi_provider.cjs", () => {
  let module;
  let originalEnv;
  let originalFetch;
  let originalExitCode;
  let stderrOutput;

  beforeEach(async () => {
    originalEnv = { ...process.env };
    originalFetch = global.fetch;
    originalExitCode = process.exitCode;
    stderrOutput = [];
    vi.spyOn(process.stderr, "write").mockImplementation(msg => {
      stderrOutput.push(String(msg));
      return true;
    });
    module = await import("./pi_provider.cjs?" + Date.now());
  });

  afterEach(() => {
    process.env = originalEnv;
    global.fetch = originalFetch;
    process.exitCode = originalExitCode;
    vi.restoreAllMocks();
  });

  it("prefers GH_AW_PI_MODEL over PI_MODEL", () => {
    process.env.GH_AW_PI_MODEL = "copilot/claude-sonnet-4";
    process.env.PI_MODEL = "anthropic/claude-opus-4";

    expect(module.getConfiguredModel()).toBe("copilot/claude-sonnet-4");
  });

  it("registers configured providers and aliases from the environment", () => {
    process.env.COPILOT_GITHUB_TOKEN = "copilot-token";
    process.env.GITHUB_COPILOT_BASE_URL = "https://copilot.example.test";
    process.env.ANTHROPIC_API_KEY = "anthropic-token";
    process.env.ANTHROPIC_BASE_URL = "https://anthropic.example.test";
    process.env.CODEX_API_KEY = "codex-token";
    process.env.OPENAI_BASE_URL = "https://openai.example.test";

    const calls = [];
    const pi = {
      registerProvider: vi.fn((name, config) => {
        calls.push([name, config]);
      }),
      on: vi.fn(),
    };

    const count = module.registerConfiguredProviders(pi, () => {});

    expect(count).toBe(5);
    expect(calls).toEqual([
      ["github-copilot", { apiKey: "copilot-token", api: "openai-completions", baseUrl: "https://copilot.example.test" }],
      ["copilot", { apiKey: "copilot-token", api: "openai-completions", baseUrl: "https://copilot.example.test" }],
      ["anthropic", { apiKey: "anthropic-token", api: "anthropic-messages", baseUrl: "https://anthropic.example.test" }],
      ["openai", { apiKey: "codex-token", api: "openai-responses", baseUrl: "https://openai.example.test" }],
      ["codex", { apiKey: "codex-token", api: "openai-responses", baseUrl: "https://openai.example.test" }],
    ]);
  });

  it("logs the configured provider using GH_AW_PI_MODEL during agent_start", async () => {
    process.env.GH_AW_PI_MODEL = "copilot/claude-sonnet-4";
    global.fetch = vi.fn().mockRejectedValue(new Error("network disabled"));

    const handlers = {};
    const pi = {
      registerProvider: vi.fn(),
      on: vi.fn((event, handler) => {
        handlers[event] = handler;
      }),
    };

    module.default(pi);
    await handlers.agent_start();

    expect(stderrOutput.some(line => line.includes("provider=copilot model=copilot/claude-sonnet-4"))).toBe(true);
  });

  it("logs provider request and response diagnostics for inference calls", async () => {
    process.env.GH_AW_PI_MODEL = "copilot/claude-sonnet-4";

    const handlers = {};
    const pi = {
      registerProvider: vi.fn(),
      on: vi.fn((event, handler) => {
        handlers[event] = handler;
      }),
    };
    const ctx = {
      model: {
        provider: "copilot",
        id: "claude-sonnet-4",
        api: "openai-completions",
        baseUrl: "http://api-proxy:10002/v1",
      },
    };

    module.default(pi);
    await handlers.before_provider_request({ type: "before_provider_request", payload: {} }, ctx);
    await handlers.after_provider_response(
      {
        type: "after_provider_response",
        status: 503,
        headers: {
          "content-type": "application/json",
          "x-request-id": "req-123",
        },
      },
      ctx
    );

    expect(stderrOutput.some(line => line.includes("provider_request provider=copilot model=claude-sonnet-4 api=openai-completions method=POST url=http://api-proxy:10002/v1/chat/completions"))).toBe(true);
    expect(stderrOutput.some(line => line.includes("provider_response provider=copilot model=claude-sonnet-4 status=503 method=POST url=http://api-proxy:10002/v1/chat/completions response_headers=content-type,x-request-id"))).toBe(true);
  });

  it("adapts the rejected eighth tool without changing argument validation or other request fields", () => {
    const tool = { name: "mcp__safeoutputs__create_issue", inputSchema: { type: "object", properties: { title: { type: "string" } }, required: ["title"] } };
    addDependencySchema(tool);
    const original = structuredClone(tool.inputSchema);
    const tools = Array.from({ length: 7 }, (_, index) => ({ type: "function", name: `tool_${index}`, strict: true, parameters: { type: "object", properties: {}, additionalProperties: false } }));
    tools.push({ type: "function", name: tool.name, strict: false, parameters: tool.inputSchema });
    const payload = { model: "gpt-6.1-terra", tools, input: [{ role: "user", content: "Audit domains" }] };
    const handlers = {};
    module.default({ registerProvider: vi.fn(), on: (name, handler) => (handlers[name] = handler) });

    const adapted = handlers.before_provider_request({ payload }, { model: { provider: "aw-gateway", id: payload.model, api: "openai-responses", baseUrl: "http://api-proxy:10002" } });
    expect(adapted.tools[7].parameters.properties["depends-on"].oneOf[1]).toEqual({
      type: "array",
      minItems: 1,
      items: { type: "string", pattern: "^so_[A-Za-z0-9_-]{12}$" },
    });
    expect(adapted.tools[7].strict).toBe(false);
    expect(adapted.tools.slice(0, 7)).toEqual(tools.slice(0, 7));
    expect(adapted.input).toEqual(payload.input);
    expect(adapted.model).toBe(payload.model);
    expect(tool.inputSchema).toEqual(original);
    expect(stderrOutput.join("")).toContain("provider_schema_compat omitted_unique_items=1 argument_validation=unchanged");

    const validate = new Ajv({ strict: false }).compile(tool.inputSchema);
    const duplicate = { title: "Audit", "depends-on": ["so_AAAAAAAAAAAA", "so_AAAAAAAAAAAA"] };
    expect(validate(duplicate)).toBe(false);
    expect(validate.errors.some(error => error.keyword === "uniqueItems")).toBe(true);
    const tracker = createSubmissionTracker();
    const effect = vi.fn();
    expect(tracker.wrap(effect)(duplicate).isError).toBe(true);
    expect(effect).not.toHaveBeenCalled();
    expect(validate({ title: "Audit", "depends-on": ["so_AAAAAAAAAAAA", "so_BBBBBBBBBBBB"] })).toBe(true);
  });

  it.each(["openai-completions", "openai-responses", "azure-openai-responses", "openai-codex-responses"])("adapts nested and deferred %s schemas without rewriting data or property names", api => {
    const schema = {
      type: "object",
      properties: {
        uniqueItems: { type: "boolean" },
        values: { type: "array", uniqueItems: true, items: { anyOf: [{ type: "string" }, { type: "array", uniqueItems: false, items: { type: "number" } }] } },
      },
      $defs: { values: { type: "array", uniqueItems: true, items: { type: "string" } } },
      dependencies: {
        trigger: { properties: { values: { type: "array", uniqueItems: true, items: { type: "string" } } } },
        propertyTrigger: ["values", "uniqueItems"],
      },
      examples: [{ uniqueItems: true }],
      enum: [{ uniqueItems: false }],
    };
    const definition = { name: "nested", strict: true, parameters: schema };
    const tool = api === "openai-completions" ? { type: "function", function: definition } : { type: "function", ...definition };
    const deferred = { type: "tool_search_output", tools: [{ type: "namespace", name: "safeoutputs", tools: [tool] }] };
    const custom = { type: "custom", format: { type: "grammar", definition: "uniqueItems" } };
    const payload = { tools: [tool, custom], input: [deferred] };
    const original = structuredClone(payload);
    const handlers = {};
    module.default({ registerProvider: vi.fn(), on: (name, handler) => (handlers[name] = handler) });

    const adapted = handlers.before_provider_request({ payload }, { model: { api } });
    const parameters = api === "openai-completions" ? adapted.tools[0].function.parameters : adapted.tools[0].parameters;
    expect(parameters.properties.values.uniqueItems).toBeUndefined();
    expect(parameters.properties.values.items.anyOf[1].uniqueItems).toBeUndefined();
    expect(parameters.$defs.values.uniqueItems).toBeUndefined();
    expect(parameters.dependencies.trigger.properties.values).toEqual({ type: "array", items: { type: "string" } });
    expect(parameters.dependencies.propertyTrigger).toEqual(["values", "uniqueItems"]);
    expect(parameters.properties.uniqueItems).toEqual({ type: "boolean" });
    expect(parameters.examples).toEqual(schema.examples);
    expect(parameters.enum).toEqual(schema.enum);
    expect(adapted.tools[1]).toEqual(custom);
    expect(adapted.input[0].tools[0].tools[0]).toEqual(adapted.tools[0]);
    expect(payload).toEqual(original);

    const validate = new Ajv({ strict: false }).compile({ type: "object", dependencies: schema.dependencies });
    expect(validate({ trigger: true, values: ["duplicate", "duplicate"] })).toBe(false);
    expect(validate.errors.some(error => error.keyword === "uniqueItems")).toBe(true);
    expect(validate({ trigger: true, values: ["first", "second"] })).toBe(true);
    expect(validate({ propertyTrigger: true, values: ["first"] })).toBe(false);
    expect(validate.errors.some(error => error.keyword === "dependencies")).toBe(true);
    expect(validate({ propertyTrigger: true, values: ["first"], uniqueItems: true })).toBe(true);
  });

  it("leaves non-OpenAI provider schemas untouched", () => {
    const payload = { tools: [{ name: "unique", input_schema: { type: "array", uniqueItems: true } }] };
    const handlers = {};
    module.default({ registerProvider: vi.fn(), on: (name, handler) => (handlers[name] = handler) });
    expect(handlers.before_provider_request({ payload }, { model: { api: "anthropic-messages" } })).toBe(payload);
    expect(stderrOutput.join("")).not.toContain("provider_schema_compat");
  });

  it("includes the provider status and redacted response message in the incomplete report", async () => {
    const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-provider-"));
    process.env.GH_AW_SAFE_OUTPUTS = path.join(tempDir, "outputs.jsonl");
    process.env.GH_AW_SAFEOUTPUTS_CLI = "safeoutputs";
    process.env.OPENAI_API_KEY = "provider-secret-value";
    const execFileSync = vi.spyOn(childProcess, "execFileSync").mockReturnValue("");

    const handlers = {};
    const pi = {
      registerProvider: vi.fn(),
      on: vi.fn((event, handler) => {
        handlers[event] = handler;
      }),
    };
    const ctx = {
      model: {
        provider: "openai",
        id: "gpt-5.4",
        api: "openai-responses",
        baseUrl: "https://api.openai.com/v1",
      },
    };

    module.default(pi);
    await handlers.before_provider_request({}, ctx);
    await handlers.after_provider_response({ status: 429, headers: {} }, ctx);
    await handlers.message_end({
      message: {
        role: "assistant",
        provider: "openai",
        model: "gpt-5.4",
        stopReason: "error",
        errorMessage: '429: {"message":"rate limited","api_key":"provider-secret-value"}',
      },
    });
    await handlers.agent_settled();

    const reportArgs = execFileSync.mock.calls.find(([, args]) => args[0] === "report_incomplete")?.[1];
    expect(reportArgs.join(" ")).toContain("HTTP 429");
    expect(reportArgs.join(" ")).toContain("rate limited");
    expect(reportArgs.join(" ")).not.toContain("provider-secret-value");
    expect(stderrOutput.some(line => line.includes("provider_error provider=openai model=gpt-5.4 api=openai-responses status=429") && line.includes("rate limited"))).toBe(true);
    expect(stderrOutput.some(line => line.includes("provider-secret-value"))).toBe(false);
  });

  it("resolves native Anthropic requests to the Messages API", () => {
    expect(
      module.resolveProviderRequestTarget({
        api: "anthropic-messages",
        baseUrl: "http://api-proxy:10001",
      })
    ).toEqual({
      api: "anthropic-messages",
      method: "POST",
      url: "http://api-proxy:10001/v1/messages",
    });
  });

  it("keeps legacy Anthropic requests on the compatibility endpoint", () => {
    expect(
      module.resolveProviderRequestTarget({
        api: "anthropic",
        baseUrl: "http://anthropic.example.test",
      })
    ).toEqual({
      api: "anthropic",
      method: "POST",
      url: "http://anthropic.example.test/messages",
    });
  });

  it("fails the run when every provider request fails", async () => {
    const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-provider-"));
    process.env.GH_AW_SAFE_OUTPUTS = path.join(tempDir, "outputs.jsonl");
    process.env.GH_AW_SAFEOUTPUTS_CLI = "true";

    const handlers = {};
    const pi = {
      registerProvider: vi.fn(),
      on: vi.fn((event, handler) => {
        handlers[event] = handler;
      }),
    };
    const ctx = {
      model: {
        provider: "aw-gateway",
        id: "claude-sonnet-5",
        api: "anthropic-messages",
        baseUrl: "http://api-proxy:10001",
      },
    };

    module.default(pi);
    await handlers.before_provider_request({ type: "before_provider_request", payload: {} }, ctx);
    await handlers.after_provider_response({ type: "after_provider_response", status: 404, headers: {} }, ctx);
    await handlers.agent_settled();

    expect(process.exitCode).toBe(1);
    expect(stderrOutput.some(line => line.includes("report_incomplete emitted via safeoutputs CLI"))).toBe(true);
  });

  it("does not fail the run when a provider request succeeds after a failure", async () => {
    const handlers = {};
    const pi = {
      registerProvider: vi.fn(),
      on: vi.fn((event, handler) => {
        handlers[event] = handler;
      }),
    };
    const ctx = {
      model: {
        provider: "aw-gateway",
        id: "claude-sonnet-5",
        api: "anthropic-messages",
        baseUrl: "http://api-proxy:10001",
      },
    };

    module.default(pi);
    await handlers.before_provider_request({ type: "before_provider_request", payload: {} }, ctx);
    await handlers.after_provider_response({ type: "after_provider_response", status: 503, headers: {} }, ctx);
    await handlers.before_provider_request({ type: "before_provider_request", payload: {} }, ctx);
    await handlers.after_provider_response({ type: "after_provider_response", status: 200, headers: {} }, ctx);
    await handlers.agent_settled();

    expect(process.exitCode).toBe(originalExitCode);
  });

  it("fails the run when a successful response ends with a stream error", async () => {
    const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-provider-"));
    process.env.GH_AW_SAFE_OUTPUTS = path.join(tempDir, "outputs.jsonl");
    process.env.GH_AW_SAFEOUTPUTS_CLI = "true";

    const handlers = {};
    const pi = {
      registerProvider: vi.fn(),
      on: vi.fn((event, handler) => {
        handlers[event] = handler;
      }),
    };
    const ctx = {
      model: {
        provider: "aw-gateway",
        id: "claude-sonnet-5",
        api: "anthropic-messages",
        baseUrl: "http://api-proxy:10001",
      },
    };

    module.default(pi);
    await handlers.before_provider_request({}, ctx);
    await handlers.after_provider_response({ status: 200, headers: {} }, ctx);
    await handlers.message_end({
      message: {
        role: "assistant",
        provider: "aw-gateway",
        model: "claude-sonnet-5",
        stopReason: "error",
        errorMessage: "stream interrupted",
      },
    });
    await handlers.agent_settled();

    expect(process.exitCode).toBe(1);
  });

  // Triggers the message_end infrastructure-error handler with a given stand-in
  // GH_AW_SAFEOUTPUTS_CLI override ('true' simulates a successful CLI call, 'false'
  // simulates a failed one) and returns the handlers/stderr output for assertions.
  async function triggerConnectionError(cliOverride) {
    process.env.GH_AW_PI_MODEL = "copilot/claude-sonnet-4";
    const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-provider-"));
    process.env.GH_AW_SAFE_OUTPUTS = path.join(tempDir, "outputs.jsonl");
    process.env.GH_AW_SAFEOUTPUTS_CLI = cliOverride;

    const handlers = {};
    const pi = {
      registerProvider: vi.fn(),
      on: vi.fn((event, handler) => {
        handlers[event] = handler;
      }),
    };
    const ctx = {
      model: {
        provider: "copilot",
        id: "claude-sonnet-4",
        api: "openai-completions",
        baseUrl: "http://api-proxy:10002/v1",
      },
    };

    module.default(pi);
    await handlers.before_provider_request({ type: "before_provider_request", payload: {} }, ctx);
    await handlers.message_end({
      type: "message_end",
      message: {
        role: "assistant",
        provider: "aw-gateway",
        model: "claude-sonnet-4",
        api: "openai-completions",
        stopReason: "error",
        errorMessage: "Connection error.",
      },
    });
    await handlers.agent_settled();
  }

  it("logs assistant inference errors with the last request target", async () => {
    // 'true' is a stand-in safeoutputs CLI binary that always exits 0, simulating a
    // successful emission through the CLI channel instead of a direct fs append.
    await triggerConnectionError("true");

    expect(
      stderrOutput.some(line =>
        line.includes('provider_error provider=aw-gateway model=claude-sonnet-4 api=openai-completions status=no-response method=POST url=http://api-proxy:10002/v1/chat/completions response_headers=none error="Connection error."')
      )
    ).toBe(true);
    // Emission goes through the safeoutputs CLI channel (not a direct fs append), so it
    // survives the read-only sandbox mount that backs GH_AW_SAFE_OUTPUTS in production.
    expect(stderrOutput.some(line => line.includes("report_incomplete emitted via safeoutputs CLI"))).toBe(true);
  });

  it("does not report a child provider failure as an incomplete workflow", async () => {
    process.env.GH_AW_PI_SUBAGENT_CHILD = "1";
    await triggerConnectionError("true");

    expect(process.exitCode).toBe(1);
    expect(stderrOutput.some(line => line.includes("report_incomplete skipped: Pi sub-agent failure"))).toBe(true);
    expect(stderrOutput.some(line => line.includes("report_incomplete emitted"))).toBe(false);
  });

  it("logs a failure when the safeoutputs CLI channel is unavailable (e.g. read-only sandbox)", async () => {
    // 'false' is a stand-in safeoutputs CLI binary that always exits 1, simulating a
    // failed CLI invocation without ever touching the filesystem directly.
    await triggerConnectionError("false");

    expect(stderrOutput.some(line => line.includes("report_incomplete emission failed"))).toBe(true);
    expect(fs.existsSync(process.env.GH_AW_SAFE_OUTPUTS)).toBe(false);
  });

  it("skips synthetic report_incomplete emission when safe outputs already exist", () => {
    const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-provider-"));
    const safeOutputsPath = path.join(tempDir, "outputs.jsonl");
    process.env.GH_AW_SAFE_OUTPUTS = safeOutputsPath;
    fs.writeFileSync(safeOutputsPath, '{"type":"add_comment","body":"done"}\n');

    const logs = [];
    module.emitInfrastructureIncompleteIfNoSafeOutputs("temporary outage", message => logs.push(message));

    expect(fs.readFileSync(safeOutputsPath, "utf8")).toBe('{"type":"add_comment","body":"done"}\n');
    expect(logs.some(m => m.includes("skipped: safe outputs already recorded"))).toBe(true);
  });

  it("calls /reflect on the management port (10000) when AWF_REFLECT_ENABLED is set", async () => {
    process.env.GH_AW_PI_MODEL = "copilot/claude-sonnet-4";
    process.env.AWF_REFLECT_ENABLED = "1";
    const fetchedUrls = [];
    global.fetch = vi.fn().mockImplementation(url => {
      fetchedUrls.push(url);
      return Promise.reject(new Error("network disabled"));
    });

    const handlers = {};
    const pi = {
      registerProvider: vi.fn(),
      on: vi.fn((event, handler) => {
        handlers[event] = handler;
      }),
    };

    module.default(pi);
    await handlers.agent_start();
    await handlers.agent_settled();

    expect(fetchedUrls.every(url => url === "http://api-proxy:10000/reflect")).toBe(true);
    expect(fetchedUrls.length).toBe(2);
  });

  it.each(["agent_start", "agent_settled"])("logs reflect failure context in %s when the /reflect call fails", async phase => {
    process.env.GH_AW_PI_MODEL = "copilot/claude-sonnet-4";
    process.env.AWF_REFLECT_ENABLED = "1";
    global.fetch = vi.fn().mockRejectedValue(new Error("ECONNREFUSED"));

    const handlers = {};
    const pi = {
      registerProvider: vi.fn(),
      on: vi.fn((event, handler) => {
        handlers[event] = handler;
      }),
    };

    module.default(pi);
    await handlers[phase]();

    const reflectOutputPath = "/tmp/gh-aw/agent/awf-reflect.json";
    expect(
      stderrOutput.some(line => line.includes(`reflect_failure phase=${phase} provider=copilot model=copilot/claude-sonnet-4 url=http://api-proxy:10000/reflect output=${reflectOutputPath} reason=request_failed error="ECONNREFUSED"`))
    ).toBe(true);
    expect(process.exitCode).toBe(originalExitCode);
  });

  it("skips /reflect when AWF_REFLECT_ENABLED is not set", async () => {
    process.env.GH_AW_PI_MODEL = "copilot/claude-sonnet-4";
    delete process.env.AWF_REFLECT_ENABLED;
    global.fetch = vi.fn().mockRejectedValue(new Error("network disabled"));

    const handlers = {};
    const pi = {
      registerProvider: vi.fn(),
      on: vi.fn((event, handler) => {
        handlers[event] = handler;
      }),
    };

    module.default(pi);
    await handlers.agent_start();
    await handlers.agent_settled();

    expect(global.fetch).not.toHaveBeenCalled();
  });
});
