import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "fs";
import path from "path";
import Ajv from "ajv";
import safeOutputsMCPServerHTTP from "./safe_outputs_mcp_server_http.cjs";
import { normalizeSafeOutputToolArguments } from "./safe_outputs_mcp_arguments.cjs";

const { createMCPServer } = safeOutputsMCPServerHTTP;
const outputId = expect.stringMatching(/^so_[A-Za-z0-9_-]{12}$/);

describe("safe_outputs_mcp wrapped tool arguments", () => {
  let tempDir;

  beforeEach(() => {
    tempDir = fs.mkdtempSync(path.join(process.cwd(), ".safe-outputs-mcp-wrapped-"));
  });

  afterEach(() => {
    if (tempDir && fs.existsSync(tempDir)) {
      fs.rmSync(tempDir, { recursive: true, force: true });
    }
    delete process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH;
    delete process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH;
    delete process.env.GH_AW_SAFE_OUTPUTS;
  });

  it.each([
    ["add_labels", { labels: [{ name: "a".repeat(54) }] }],
    ["remove_labels", { labels: ["a".repeat(54)] }],
    ["replace_label", { label_to_remove: "bug", label_to_add: "a".repeat(54) }],
  ])("rejects oversized %s labels without recording an output", async (toolName, args) => {
    const configPath = path.join(tempDir, "config.json");
    const toolsPath = path.join(tempDir, "tools.json");
    const outputPath = path.join(tempDir, "output.jsonl");
    const tools = JSON.parse(fs.readFileSync(path.join(process.cwd(), "safe_outputs_tools.json"), "utf8"));
    fs.writeFileSync(configPath, JSON.stringify({ [toolName]: { target: "*" } }));
    fs.writeFileSync(toolsPath, JSON.stringify(tools.filter(tool => tool.name === toolName)));
    process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH = configPath;
    process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH = toolsPath;
    process.env.GH_AW_SAFE_OUTPUTS = outputPath;

    const { server } = createMCPServer();
    const response = await server.handleRequest({
      jsonrpc: "2.0",
      id: 1,
      method: "tools/call",
      params: { name: toolName, arguments: { ...args, item_number: 42 } },
    });
    expect(response.error.code).toBe(-32602);
    expect(response.error.message).toContain("maximum length of 50 characters");
    expect(fs.existsSync(outputPath)).toBe(false);
  });

  it("logs when wrapped arguments are unwrapped", () => {
    const debug = vi.fn();
    const payloadKeys = ["create_discussion"];

    const normalized = normalizeSafeOutputToolArguments(
      "create_discussion",
      {
        create_discussion: {
          title: "Wrapped title",
          body: "Wrapped body",
        },
      },
      { debug }
    );

    expect(normalized).toEqual({
      title: "Wrapped title",
      body: "Wrapped body",
    });

    expect(debug).toHaveBeenCalledWith(expect.stringContaining("Recovered wrapped safe-output tool arguments for 'create_discussion'"));
    expect(debug).toHaveBeenCalledWith(expect.stringContaining("unwrapping key 'create_discussion'"));
    expect(debug).toHaveBeenCalledWith(expect.stringContaining(JSON.stringify(payloadKeys)));
  });

  it.each([null, "so_BBBBBBBBBBBB"])("rejects simultaneous dependency aliases before normalization can discard one: %j", async alias => {
    const configPath = path.join(tempDir, "config.json");
    const toolsPath = path.join(tempDir, "tools.json");
    const outputPath = path.join(tempDir, "output.jsonl");
    const tools = JSON.parse(fs.readFileSync(path.join(process.cwd(), "safe_outputs_tools.json"), "utf8"));
    fs.writeFileSync(configPath, JSON.stringify({ add_comment: { enabled: true, target: "42" } }));
    fs.writeFileSync(toolsPath, JSON.stringify(tools.filter(tool => tool.name === "add_comment")));
    process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH = configPath;
    process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH = toolsPath;
    process.env.GH_AW_SAFE_OUTPUTS = outputPath;
    const { server } = createMCPServer();
    const response = await server.handleRequest({
      jsonrpc: "2.0",
      id: 1,
      method: "tools/call",
      params: { name: "add_comment", arguments: { body: "A useful comment", "depends-on": "so_AAAAAAAAAAAA", depends_on: alias } },
    });
    expect(response.error || response.result?.isError).toBeTruthy();
    expect(fs.existsSync(outputPath)).toBe(false);
  });

  it("preserves outer dependencies when recovering wrapped arguments", () => {
    const dependency = "so_AAAAAAAAAAAA";
    expect(normalizeSafeOutputToolArguments("add_comment", { add_comment: { body: "A useful comment" }, "depends-on": dependency })).toEqual({ body: "A useful comment", "depends-on": dependency });
    expect(() => normalizeSafeOutputToolArguments("add_comment", { add_comment: { body: "A useful comment", "depends-on": dependency }, depends_on: dependency })).toThrow("Provide depends-on only once");
  });

  it.each(["", " \t\n"])("omits blank optional fields before MCP validation and NDJSON append (%j)", async blank => {
    const configPath = path.join(tempDir, "config.json");
    const toolsPath = path.join(tempDir, "tools.json");
    const outputPath = path.join(tempDir, "output.jsonl");
    const tools = JSON.parse(fs.readFileSync(path.join(process.cwd(), "safe_outputs_tools.json"), "utf8"));
    fs.writeFileSync(configPath, JSON.stringify({ add_comment: { enabled: true, target: "42" } }));
    fs.writeFileSync(toolsPath, JSON.stringify(tools.filter(tool => tool.name === "add_comment")));
    process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH = configPath;
    process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH = toolsPath;
    process.env.GH_AW_SAFE_OUTPUTS = outputPath;

    const { server } = createMCPServer();
    const request = body => ({
      jsonrpc: "2.0",
      id: 1,
      method: "tools/call",
      params: { name: "add_comment", arguments: { body, item_number: blank, comment_id: blank, temporary_id: blank } },
    });
    const rejected = await server.handleRequest(request(""));
    expect(rejected.error || rejected.result?.isError).toBeTruthy();
    expect(fs.existsSync(outputPath)).toBe(false);

    const response = await server.handleRequest(request("A useful comment"));
    expect(response.error).toBeUndefined();
    expect(response.result.isError).toBe(false);
    const written = JSON.parse(fs.readFileSync(outputPath, "utf8").trim());
    expect(written).toMatchObject({ type: "add_comment", body: "A useful comment" });
    for (const field of ["item_number", "comment_id"]) {
      expect(written).not.toHaveProperty(field);
    }
    expect(written.temporary_id).toMatch(/^aw_[A-Za-z0-9_]{3,12}$/);
  });

  it("rejects blank-only issue updates at the handler boundary and records explicit milestone clears", async () => {
    const configPath = path.join(tempDir, "config.json");
    const toolsPath = path.join(tempDir, "tools.json");
    const outputPath = path.join(tempDir, "output.jsonl");
    const tools = JSON.parse(fs.readFileSync(path.join(process.cwd(), "safe_outputs_tools.json"), "utf8"));
    fs.writeFileSync(configPath, JSON.stringify({ update_issue: { enabled: true, target: "*" } }));
    fs.writeFileSync(toolsPath, JSON.stringify(tools.filter(tool => tool.name === "update_issue")));
    process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH = configPath;
    process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH = toolsPath;
    process.env.GH_AW_SAFE_OUTPUTS = outputPath;

    const { server } = createMCPServer();
    const request = update => ({
      jsonrpc: "2.0",
      id: 1,
      method: "tools/call",
      params: { name: "update_issue", arguments: { issue_number: 42, ...update } },
    });
    for (const update of [{}, { status: "" }, { labels: " \t\n" }, { assignees: "" }, { milestone: " " }]) {
      const rejected = await server.handleRequest(request(update));
      expect(rejected).toEqual({
        jsonrpc: "2.0",
        id: 1,
        error: {
          code: -32602,
          message: "ERR_VALIDATION: update_issue requires at least one of: status, title, body, labels, assignees, milestone, artifacts fields",
        },
      });
      expect(fs.existsSync(outputPath)).toBe(false);
    }

    const returnedIds = [];
    for (const update of [{ milestone: null }, { title: "Updated title" }, { body: "" }, { labels: [] }, { assignees: [] }]) {
      const response = await server.handleRequest(request(update));
      expect(response.error).toBeUndefined();
      expect(response.result.isError).toBe(false);
      const result = JSON.parse(response.result.content[0].text);
      expect(result).toEqual({ result: "success", output_id: outputId });
      returnedIds.push(result.output_id);
    }
    const written = fs.readFileSync(outputPath, "utf8").trim().split("\n").map(JSON.parse);
    expect(written).toEqual([
      { type: "update_issue", issue_number: 42, milestone: null, output_id: returnedIds[0] },
      { type: "update_issue", issue_number: 42, title: "Updated title", output_id: returnedIds[1] },
      { type: "update_issue", issue_number: 42, body: "", output_id: returnedIds[2] },
      { type: "update_issue", issue_number: 42, labels: [], output_id: returnedIds[3] },
      { type: "update_issue", issue_number: 42, assignees: [], output_id: returnedIds[4] },
    ]);
    expect(new Set(returnedIds).size).toBe(5);
  });

  it("maps configured parameter synonyms to canonical field names", () => {
    const debug = vi.fn();
    const normalized = normalizeSafeOutputToolArguments(
      "create_code_scanning_alert",
      {
        file: "README.md",
        line: 1,
        level: "warning",
        message: "test",
      },
      { debug },
      {
        type: "object",
        properties: {
          file: { type: "string" },
          line: { type: ["number", "string"] },
          severity: { type: "string", "x-synonyms": ["level"] },
          message: { type: "string" },
        },
      }
    );

    expect(normalized).toEqual({
      file: "README.md",
      line: 1,
      severity: "warning",
      message: "test",
    });
    expect(debug).toHaveBeenCalledWith(expect.stringContaining("Recovered safe-output parameter synonyms"));
  });

  it("maps likely LLM camelCase parameter mistakes", () => {
    const normalized = normalizeSafeOutputToolArguments(
      "close_issue",
      {
        issueNumber: 42,
        body: "done",
      },
      undefined,
      {
        type: "object",
        properties: {
          issue_number: { type: "number", "x-synonyms": ["issueNumber"] },
          body: { type: "string" },
        },
      }
    );

    expect(normalized).toEqual({
      issue_number: 42,
      body: "done",
    });
  });

  it("maps body to message for the shipped noop schema", () => {
    const tools = JSON.parse(fs.readFileSync(path.join(__dirname, "safe_outputs_tools.json"), "utf8"));
    const noop = tools.find(tool => tool.name === "noop");

    expect(normalizeSafeOutputToolArguments("noop", { body: "No actionable change." }, undefined, noop.inputSchema)).toEqual({ message: "No actionable change." });
    expect(normalizeSafeOutputToolArguments("noop", { message: "Canonical", body: "Alias" }, undefined, noop.inputSchema)).toEqual({ message: "Canonical" });
    expect(normalizeSafeOutputToolArguments("noop", { message: "", body: "Alias" }, undefined, noop.inputSchema)).toEqual({ message: "" });
  });

  it("maps message to reason for the shipped report_incomplete schema", () => {
    const tools = JSON.parse(fs.readFileSync(path.join(__dirname, "safe_outputs_tools.json"), "utf8"));
    const reportIncomplete = tools.find(tool => tool.name === "report_incomplete");

    expect(reportIncomplete.inputSchema.properties.reason.description).toContain("not message");
    expect(normalizeSafeOutputToolArguments("report_incomplete", { message: "Tool call failed", details: "ENOENT" }, undefined, reportIncomplete.inputSchema)).toEqual({ reason: "Tool call failed", details: "ENOENT" });
    expect(normalizeSafeOutputToolArguments("report_incomplete", { reason: "Canonical", message: "Alias" }, undefined, reportIncomplete.inputSchema)).toEqual({ reason: "Canonical" });
  });

  it("accepts noop body through the published schema and records the canonical message", async () => {
    const configPath = path.join(tempDir, "config.json");
    const toolsPath = path.join(tempDir, "tools.json");
    const outputPath = path.join(tempDir, "output.jsonl");
    const tools = JSON.parse(fs.readFileSync(path.join(__dirname, "safe_outputs_tools.json"), "utf8"));
    fs.writeFileSync(configPath, JSON.stringify({ noop: { max: 10 } }));
    fs.writeFileSync(toolsPath, JSON.stringify(tools.filter(tool => tool.name === "noop")));
    process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH = configPath;
    process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH = toolsPath;
    process.env.GH_AW_SAFE_OUTPUTS = outputPath;

    const { server } = createMCPServer();
    const list = await server.handleRequest({ jsonrpc: "2.0", id: 1, method: "tools/list", params: {} });
    const schema = list.result.tools.find(tool => tool.name === "noop").inputSchema;
    expect(schema.properties.message["x-synonyms"]).toBeUndefined();
    const validate = new Ajv({ strict: false }).compile(schema);
    for (const args of [{ body: "No actionable change." }, { message: "Canonical", body: "Alias" }, { message: "Canonical only" }]) {
      expect(validate(args)).toBe(true);
      const response = await server.handleRequest({ jsonrpc: "2.0", id: 2, method: "tools/call", params: { name: "noop", arguments: args } });
      expect(response.error).toBeUndefined();
      expect(response.result.isError).toBe(false);
    }
    expect(
      fs
        .readFileSync(outputPath, "utf8")
        .trim()
        .split("\n")
        .map(line => JSON.parse(line).message)
    ).toEqual(["No actionable change.", "Canonical", "Canonical only"]);

    for (const args of [{}, { body: "" }, { body: 42 }, { message: "valid", secrecy: 42 }, { body: "valid", unexpected: true }]) {
      expect(validate(args)).toBe(false);
      const response = await server.handleRequest({ jsonrpc: "2.0", id: 3, method: "tools/call", params: { name: "noop", arguments: args } });
      expect(response.error || response.result?.isError).toBeTruthy();
    }
    const blank = await server.handleRequest({ jsonrpc: "2.0", id: 4, method: "tools/call", params: { name: "noop", arguments: { body: "  " } } });
    expect(blank.error || blank.result?.isError).toBeTruthy();
    const blankCanonical = await server.handleRequest({ jsonrpc: "2.0", id: 5, method: "tools/call", params: { name: "noop", arguments: { message: "", body: "Alias" } } });
    expect(blankCanonical.error || blankCanonical.result?.isError).toBeTruthy();
    expect(fs.readFileSync(outputPath, "utf8").trim().split("\n")).toHaveLength(3);
  });

  it("unwraps child arguments that match the tool name", async () => {
    const configPath = path.join(tempDir, "config.json");
    const toolsPath = path.join(tempDir, "tools.json");
    const outputPath = path.join(tempDir, "output.jsonl");

    fs.writeFileSync(configPath, JSON.stringify({ create_discussion: { enabled: true } }));
    fs.writeFileSync(
      toolsPath,
      JSON.stringify([
        {
          name: "create_discussion",
          description: "Create a discussion",
          inputSchema: {
            type: "object",
            properties: {
              title: { type: "string" },
              body: { type: "string" },
            },
            required: ["title", "body"],
          },
        },
      ])
    );

    process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH = configPath;
    process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH = toolsPath;
    process.env.GH_AW_SAFE_OUTPUTS = outputPath;

    const { server } = createMCPServer();
    const response = await server.handleRequest({
      jsonrpc: "2.0",
      id: 1,
      method: "tools/call",
      params: {
        name: "create_discussion",
        arguments: {
          create_discussion: {
            title: "Wrapped title",
            body: "Wrapped body",
          },
        },
      },
    });

    expect(response.error).toBeUndefined();
    expect(response.result.isError).toBe(false);

    const written = fs.readFileSync(outputPath, "utf8");
    expect(JSON.parse(written.trim())).toMatchObject({
      type: "create_discussion",
      title: "Wrapped title",
      body: "Wrapped body",
    });
  });

  it("keeps synonym metadata internal while still accepting synonym arguments", async () => {
    const configPath = path.join(tempDir, "config.json");
    const toolsPath = path.join(tempDir, "tools.json");
    const outputPath = path.join(tempDir, "output.jsonl");

    fs.writeFileSync(configPath, JSON.stringify({ create_code_scanning_alert: { enabled: true } }));
    fs.writeFileSync(
      toolsPath,
      JSON.stringify([
        {
          name: "create_code_scanning_alert",
          description: "Create a code scanning alert",
          inputSchema: {
            type: "object",
            properties: {
              severity: { type: "string", "x-synonyms": ["level"] },
              message: { type: "string" },
            },
            required: ["severity", "message"],
            additionalProperties: false,
          },
        },
      ])
    );

    process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH = configPath;
    process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH = toolsPath;
    process.env.GH_AW_SAFE_OUTPUTS = outputPath;

    const { server } = createMCPServer();
    const listResponse = await server.handleRequest({
      jsonrpc: "2.0",
      id: 1,
      method: "tools/list",
      params: {},
    });

    const listedTool = listResponse?.result?.tools?.find(t => t.name === "create_code_scanning_alert");
    expect(listedTool).toBeTruthy();
    expect(listedTool.inputSchema.properties.severity["x-synonyms"]).toBeUndefined();

    const callResponse = await server.handleRequest({
      jsonrpc: "2.0",
      id: 2,
      method: "tools/call",
      params: {
        name: "create_code_scanning_alert",
        arguments: {
          level: "warning",
          message: "test",
        },
      },
    });

    expect(callResponse.error).toBeUndefined();
    expect(callResponse.result.isError).toBe(false);

    const written = fs.readFileSync(outputPath, "utf8");
    expect(JSON.parse(written.trim())).toMatchObject({
      type: "create_code_scanning_alert",
      severity: "warning",
      message: "test",
    });
  });

  it.each([
    ["status", { status: "" }],
    ["labels", { labels: "" }],
  ])("rejects update_issue with only a normalized-away %s field", async (_field, update) => {
    const configPath = path.join(tempDir, "config.json");
    const toolsPath = path.join(tempDir, "tools.json");
    const outputPath = path.join(tempDir, "output.jsonl");
    const tools = JSON.parse(fs.readFileSync(path.join(process.cwd(), "safe_outputs_tools.json"), "utf8"));
    fs.writeFileSync(configPath, JSON.stringify({ update_issue: { enabled: true, target: "*" } }));
    fs.writeFileSync(toolsPath, JSON.stringify(tools.filter(tool => tool.name === "update_issue")));
    process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH = configPath;
    process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH = toolsPath;
    process.env.GH_AW_SAFE_OUTPUTS = outputPath;

    const { server } = createMCPServer();
    const response = await server.handleRequest({
      jsonrpc: "2.0",
      id: 1,
      method: "tools/call",
      params: { name: "update_issue", arguments: { issue_number: 42, ...update } },
    });
    expect(response.error || response.result?.isError).toBeTruthy();
    expect(fs.existsSync(outputPath)).toBe(false);
  });
});
