// @ts-check
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "fs";
import path from "path";
import { execFileSync, execSync } from "child_process";
import { normalizeSafeOutputToolArguments } from "./safe_outputs_mcp_arguments.cjs";
import { normalizeClaimScope } from "./work_queue_client.cjs";
import { loadTools, attachHandlers, registerPredefinedTools, registerDynamicTools } from "./safe_outputs_tools_loader.cjs";
import { createServer, registerTool } from "./mcp_server_core.cjs";
import { validateValueAgainstSchema } from "./schema-validation.cjs";
import generateSafeOutputsTools from "./generate_safe_outputs_tools.cjs";
import { summarizeHelpText } from "./mcp_cli_schema_docs.cjs";

const scriptPath = path.join(__dirname, "generate_safe_outputs_tools.cjs");
const { main: generateTools } = generateSafeOutputsTools;
const outputIdPattern = "^so_[A-Za-z0-9_-]{12}$";
const dependencySchema = {
  description: expect.any(String),
  "x-synonyms": ["depends_on"],
  oneOf: [
    { type: "string", pattern: outputIdPattern },
    { type: "array", minItems: 1, uniqueItems: true, items: { type: "string", pattern: outputIdPattern } },
  ],
};

describe("generate_safe_outputs_tools", () => {
  /** @type {string} */
  let testDir;
  /** @type {string} */
  let toolsSourcePath;
  /** @type {string} */
  let configPath;
  /** @type {string} */
  let toolsMetaPath;
  /** @type {string} */
  let outputPath;

  const sampleSourceTools = [
    {
      name: "create_issue",
      description: "Creates a GitHub issue.",
      inputSchema: {
        type: "object",
        properties: {
          title: { type: "string", description: "Issue title" },
          body: { type: "string", description: "Issue body" },
        },
        required: ["title"],
      },
    },
    {
      name: "add_comment",
      description: "Adds a comment.",
      inputSchema: {
        type: "object",
        properties: {
          body: { type: "string", description: "Comment body" },
        },
        required: ["body"],
      },
    },
    {
      name: "report_missing_tool",
      description: "Reports a missing tool.",
      inputSchema: { type: "object", properties: {} },
    },
  ];

  beforeEach(() => {
    const testId = Math.random().toString(36).substring(7);
    testDir = path.join(__dirname, `.test-generate-tools-${testId}`);
    fs.mkdirSync(testDir, { recursive: true });

    toolsSourcePath = path.join(testDir, "safe_outputs_tools.json");
    configPath = path.join(testDir, "config.json");
    toolsMetaPath = path.join(testDir, "tools_meta.json");
    outputPath = path.join(testDir, "tools.json");

    // Write source tools
    fs.writeFileSync(toolsSourcePath, JSON.stringify(sampleSourceTools));
  });

  afterEach(() => {
    fs.rmSync(testDir, { recursive: true, force: true });
  });

  /**
   * Run the generate script with the test env vars.
   * @param {Record<string, string>} [extraEnv] Additional env vars to set.
   * @returns {string} stdout output of the script.
   */
  function runScript(extraEnv = {}) {
    const env = {
      ...process.env,
      GH_AW_SAFE_OUTPUTS_TOOLS_SOURCE_PATH: toolsSourcePath,
      GH_AW_SAFE_OUTPUTS_CONFIG_PATH: configPath,
      GH_AW_SAFE_OUTPUTS_TOOLS_META_PATH: toolsMetaPath,
      GH_AW_SAFE_OUTPUTS_TOOLS_PATH: outputPath,
      ...extraEnv,
    };
    return execSync(`node ${scriptPath}`, { env, encoding: "utf8" });
  }

  it("loads the installed tools next to the generator in the Windows layout", () => {
    const actions = path.join(testDir, "gh-aw-setup", "actions");
    fs.mkdirSync(actions, { recursive: true });
    for (const file of fs.readdirSync(__dirname)) {
      if (file.endsWith(".cjs") && !file.endsWith(".test.cjs")) fs.linkSync(path.join(__dirname, file), path.join(actions, file));
    }
    fs.copyFileSync(toolsSourcePath, path.join(actions, "safe_outputs_tools.json"));
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: {} }));
    execFileSync(process.execPath, [path.join(actions, "generate_safe_outputs_tools.cjs")], {
      env: { ...process.env, RUNNER_TEMP: testDir, GH_AW_SAFE_OUTPUTS_TOOLS_SOURCE_PATH: "", GH_AW_SAFE_OUTPUTS_CONFIG_PATH: configPath, GH_AW_SAFE_OUTPUTS_TOOLS_PATH: outputPath },
    });
    expect(JSON.parse(fs.readFileSync(outputPath, "utf8"))).toEqual([expect.objectContaining({ name: "create_issue" })]);
  });

  it("filters tools based on config keys", () => {
    // Only create_issue and add_comment are enabled
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 5 }, add_comment: { max: 10 } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(result).toHaveLength(2);
    expect(result.map((/** @type {{name: string}} */ t) => t.name)).toEqual(expect.arrayContaining(["create_issue", "add_comment"]));
    // report_missing_tool should NOT be included since it's not in config
    expect(result.map((/** @type {{name: string}} */ t) => t.name)).not.toContain("report_missing_tool");
  });

  it.skipIf(process.platform !== "linux").each([false, true])("keeps generated files owner-only, including existing files: %s", existing => {
    const validationPath = path.join(testDir, "validation.json");
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: {} }), { mode: 0o600 });
    for (const file of [toolsMetaPath, validationPath, outputPath]) {
      if (existing) {
        fs.writeFileSync(file, "old");
        fs.chmodSync(file, 0o666);
      }
    }

    runScript({
      GH_AW_TOOLS_META_JSON: "{}",
      GH_AW_VALIDATION_JSON: "{}",
    });

    for (const file of [configPath, toolsMetaPath, validationPath, outputPath]) {
      const stat = fs.statSync(file);
      expect(stat.mode & 0o777).toBe(0o600);
      expect(stat.uid).toBe(process.geteuid());
      expect(stat.gid).toBe(process.getegid());
    }
    expect(JSON.parse(fs.readFileSync(outputPath, "utf8"))[0].name).toBe("create_issue");
  });

  it.skipIf(process.platform !== "linux")("rejects a symlinked tools output without modifying its target", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: {} }), { mode: 0o600 });
    const target = path.join(testDir, "private.json");
    fs.writeFileSync(target, "unchanged", { mode: 0o600 });
    fs.symlinkSync(target, outputPath);

    expect(() => runScript()).toThrow();
    expect(fs.readFileSync(target, "utf8")).toBe("unchanged");
  });

  it.each([
    ["missing_tool", "missing_data"],
    ["missing-tool", "missing-data"],
    ["report_missing_tool", "report_missing_data"],
    ["report-missing-tool", "report-missing-data"],
  ])("generates and registers canonical diagnostics from %s and %s configuration", (toolKey, dataKey) => {
    fs.copyFileSync(path.join(__dirname, "safe_outputs_tools.json"), toolsSourcePath);
    const config = { [toolKey]: {}, [dataKey]: {} };
    fs.writeFileSync(configPath, JSON.stringify(config));
    runScript();

    const originalToolsPath = process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH;
    process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH = outputPath;
    try {
      const server = createServer({ name: "safeoutputs", version: "test" });
      const normalize = name => name.replace(/-/g, "_").toLowerCase();
      const tools = attachHandlers(loadTools(server), { defaultHandler: name => args => ({ name, args }) });
      expect(tools.map(tool => tool.name)).toEqual(["report_missing_tool", "report_missing_data"]);
      registerPredefinedTools(server, tools, config, registerTool, normalize);
      registerDynamicTools(server, tools, config, path.join(testDir, "output.jsonl"), registerTool, normalize);
      expect(Object.keys(server.tools)).toEqual(["report_missing_tool", "report_missing_data"]);
      for (const name of Object.keys(server.tools)) {
        expect(server.tools[name].handler({})).toEqual({ name, args: {} });
      }
    } finally {
      if (originalToolsPath === undefined) delete process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH;
      else process.env.GH_AW_SAFE_OUTPUTS_TOOLS_PATH = originalToolsPath;
    }
  });

  it("normalizes configuration before tool-specific lookups", () => {
    fs.writeFileSync(configPath, JSON.stringify({ "ADD-COMMENT": { discussions: true } }));
    runScript();

    const [tool] = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(tool.name).toBe("add_comment");
    expect(tool.description).toContain("Discussion comments are enabled");
    expect(tool.description).toContain("Supports reply_to_id for discussion threading.");
  });

  it("preserves invalid explicit Claim selectors through argument normalization", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 1 } }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        work_queue_scoped: true,
        dynamic_tools: [{ name: "custom_job", inputSchema: { type: "object", properties: { count: { type: "integer" } } } }],
      })
    );
    runScript();
    const tools = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const assignment = count => ({
      dispatch_id: "dispatch",
      claims: Array.from({ length: count }, (_, index) => ({ handle: `h${index + 1}`, claim_id: `c${index + 1}`, work_id: `w${index + 1}`, work: {}, result_refs: [] })),
    });
    expect(tools.map(tool => tool.name)).toEqual(["create_issue", "custom_job"]);
    for (const tool of tools) {
      expect(tool.inputSchema.properties["depends-on"]).toEqual(dependencySchema);
      expect(tool.inputSchema.required || []).not.toContain("depends-on");
      expect(tool.inputSchema.properties).not.toHaveProperty("output_id");
      expect(normalizeSafeOutputToolArguments(tool.name, { depends_on: "so_AAAAAAAAAAAA" }, undefined, tool.inputSchema)).toEqual({
        "depends-on": "so_AAAAAAAAAAAA",
      });
      for (const claim_handle of ["", " ", "\t", null]) {
        const normalized = normalizeSafeOutputToolArguments(tool.name, { claim_handle }, undefined, tool.inputSchema);
        expect(normalized).toHaveProperty("claim_handle", claim_handle);
        expect(() => normalizeClaimScope(normalized, assignment(1))).toThrow();
      }
      const selected = normalizeSafeOutputToolArguments(tool.name, { claim_handle: "h1" }, undefined, tool.inputSchema);
      expect(normalizeClaimScope(selected, assignment(1)).claim_handle).toBe("h1");
      expect(() => normalizeClaimScope(normalizeSafeOutputToolArguments(tool.name, { claim_handle: "h2" }, undefined, tool.inputSchema), assignment(1))).toThrow(/foreign/);
      const omitted = normalizeSafeOutputToolArguments(tool.name, {}, undefined, tool.inputSchema);
      expect(normalizeClaimScope(omitted, assignment(1)).claim_handle).toBe("h1");
      expect(() => normalizeClaimScope(omitted, assignment(2))).toThrow(/exactly one open Claim/);
    }
    const custom = tools.find(tool => tool.name === "custom_job");
    expect(normalizeSafeOutputToolArguments(custom.name, { count: "", claim_handle: "h1" }, undefined, custom.inputSchema)).toEqual({ claim_handle: "h1" });
  });

  it("does not inject Claim selectors into ordinary workflow tools", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 1 } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ work_queue_scoped: false }));
    runScript();
    const [tool] = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(tool.inputSchema).toEqual({
      ...sampleSourceTools[0].inputSchema,
      properties: { ...sampleSourceTools[0].inputSchema.properties, "depends-on": dependencySchema },
    });
    expect(tool.inputSchema.properties).not.toHaveProperty("claim_handle");
    expect(tool.inputSchema.properties).not.toHaveProperty("claim_id");
    expect(tool.inputSchema.required).not.toContain("depends-on");
  });

  it("generates an Anthropic-compatible update_issue schema with update-field guidance", () => {
    fs.copyFileSync(path.join(__dirname, "safe_outputs_tools.json"), toolsSourcePath);
    fs.writeFileSync(configPath, JSON.stringify({ update_issue: { target: "*" } }));

    runScript();

    const [tool] = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(tool.name).toBe("update_issue");
    expect(tool.inputSchema.type).toBe("object");
    expect(tool.inputSchema.additionalProperties).toBe(false);
    for (const keyword of ["anyOf", "oneOf", "allOf"]) {
      expect(tool.inputSchema).not.toHaveProperty(keyword);
    }
    expect(tool.description).toContain("REQUIRED: Provide at least one of: status, title, body, labels, assignees, milestone, or artifacts.");
    expect(tool.inputSchema.properties.milestone.type).toEqual(["number", "string", "null"]);
    expect(tool.inputSchema.properties.milestone.description).toContain("Use null to clear.");
  });

  it.each(["map", "notes"])("mounts dedicated %s ledger tools without exposing the low-level append tool", type => {
    fs.writeFileSync(toolsSourcePath, JSON.stringify([...sampleSourceTools, { name: "ledger_append", inputSchema: { type: "object", properties: { ledger: { type: "string" } } } }]));
    const builtin = {
      name: type === "map" ? "ledger_map_put" : "ledger_note_add",
      _ledger_type: type,
      _ledger_operation: type === "map" ? "put" : "note",
      inputSchema: { type: "object", properties: { key: { type: "string" } } },
    };
    fs.writeFileSync(configPath, JSON.stringify({ ledger_append: { ledgers: [{ name: "cache", type }] } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ dynamic_tools: [builtin] }));
    runScript();
    expect(JSON.parse(fs.readFileSync(outputPath, "utf8")).map((/** @type {{name: string}} */ tool) => tool.name)).toEqual([builtin.name]);

    fs.writeFileSync(
      configPath,
      JSON.stringify({
        ledger_append: {
          ledgers: [
            { name: "cache", type },
            { name: "events", type: "log" },
          ],
        },
      })
    );
    runScript();
    const mixed = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(mixed.map((/** @type {{name: string}} */ tool) => tool.name)).toEqual(["ledger_append", builtin.name]);
    expect(mixed[0].inputSchema.properties.ledger.enum).toEqual(["events"]);
    expect(mixed[0].inputSchema.required).toContain("ledger");
  });

  it("keeps the ledger_append object-vs-string warning visible in the truncated CLI help description", () => {
    const readLedgerAppend = (/** @type {string} */ file) => JSON.parse(fs.readFileSync(file, "utf8")).find((/** @type {{name: string}} */ tool) => tool.name === "ledger_append");
    const tool = readLedgerAppend(path.join(__dirname, "safe_outputs_tools.json"));
    // `safeoutputs <tool> --help` shows only the first 90 characters of "[safeoutputs] <description>",
    // so agents never see later guidance; they sent `value` as a JSON-encoded string and had to retry.
    const helpDescription = summarizeHelpText(`[safeoutputs] ${tool.description}`, 90);
    expect(helpDescription).toContain("never as JSON-encoded strings");
  });

  it.each(["", undefined])("advertises the required custom record envelope for ledger type %s", type => {
    fs.copyFileSync(path.join(__dirname, "safe_outputs_tools.json"), toolsSourcePath);
    const schema = { type: "object", required: ["run_id"], properties: { run_id: { type: "string" } }, additionalProperties: false };
    fs.writeFileSync(configPath, JSON.stringify({ ledger_append: { ledgers: [{ name: "reviews", type, schema }] } }));
    runScript();
    const [tool] = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(tool.inputSchema.required).toEqual(["record"]);
    expect(tool.inputSchema.properties.ledger.enum).toEqual(["reviews"]);
    expect(Object.keys(tool.inputSchema.properties)).toEqual(["ledger", "temp_id", "record", "depends-on"]);
    expect(tool.inputSchema.properties["depends-on"]).toEqual(dependencySchema);
    expect(tool.inputSchema.properties.record).toMatchObject(schema);
    expect(validateValueAgainstSchema({ ledger: "reviews", operation: "append", value: { run_id: "42" } }, tool.inputSchema)).toBeTruthy();
    expect(validateValueAgainstSchema({ record: { run_id: 42 } }, tool.inputSchema)).toBeTruthy();
    expect(validateValueAgainstSchema({ record: { run_id: "42" } }, tool.inputSchema)).toBeNull();
  });

  it.each(["map", "notes"])("advertises only the custom record envelope alongside a %s ledger", type => {
    fs.copyFileSync(path.join(__dirname, "safe_outputs_tools.json"), toolsSourcePath);
    const schema = { type: "object", required: ["run_id"], properties: { run_id: { type: "string" } }, additionalProperties: false };
    fs.writeFileSync(
      configPath,
      JSON.stringify({
        ledger_append: {
          ledgers: [
            { name: "reviews", schema },
            { name: "cache", type },
          ],
        },
      })
    );
    runScript();
    const [tool] = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(tool.inputSchema.required).toEqual(["ledger", "record"]);
    expect(tool.inputSchema.properties.ledger.enum).toEqual(["reviews"]);
    expect(Object.keys(tool.inputSchema.properties)).toEqual(["ledger", "temp_id", "record", "depends-on"]);
    expect(tool.inputSchema.properties["depends-on"]).toEqual(dependencySchema);
    expect(tool.inputSchema.properties.record).toMatchObject(schema);
    expect(validateValueAgainstSchema({ ledger: "reviews", record: { run_id: "42" } }, tool.inputSchema)).toBeNull();
    expect(validateValueAgainstSchema({ ledger: "cache", record: { run_id: "42" } }, tool.inputSchema)).toBeTruthy();
  });

  it.each([
    { $ref: "#/$defs/record", $defs: { record: { type: "object" } } },
    { type: "object", properties: { run_id: { $ref: "#/$defs/runId" } }, $defs: { runId: { type: "string" } } },
    { type: "object", allOf: [{ properties: { run_id: { $ref: "#/$defs/runId" } } }], $defs: { runId: { type: "string" } } },
  ])("preserves the generic record schema when a custom schema contains references: %j", schema => {
    fs.copyFileSync(path.join(__dirname, "safe_outputs_tools.json"), toolsSourcePath);
    const sourceTools = JSON.parse(fs.readFileSync(toolsSourcePath, "utf8"));
    const sourceRecordSchema = sourceTools.find(tool => tool.name === "ledger_append").inputSchema.properties.record;
    fs.writeFileSync(configPath, JSON.stringify({ ledger_append: { ledgers: [{ name: "reviews", schema }] } }));
    runScript();
    const [tool] = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(tool.inputSchema.required).toEqual(["record"]);
    expect(Object.keys(tool.inputSchema.properties)).toEqual(["ledger", "temp_id", "record", "depends-on"]);
    expect(tool.inputSchema.properties["depends-on"]).toEqual(dependencySchema);
    expect(tool.inputSchema.properties.record).toEqual(sourceRecordSchema);
    expect(validateValueAgainstSchema({ record: { run_id: "42" } }, tool.inputSchema)).toBeNull();
    expect(validateValueAgainstSchema({}, tool.inputSchema)).toBeTruthy();
  });

  it("requires an explicit custom ledger when multiple record schemas are configured", () => {
    fs.copyFileSync(path.join(__dirname, "safe_outputs_tools.json"), toolsSourcePath);
    fs.writeFileSync(configPath, JSON.stringify({ ledger_append: { ledgers: [{ name: "reviews" }, { name: "findings" }] } }));
    runScript();
    const [tool] = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(tool.inputSchema.required).toEqual(["ledger", "record"]);
    expect(tool.inputSchema.properties.ledger.enum).toEqual(["reviews", "findings"]);
    expect(tool.inputSchema.properties.record.type).toBe("object");
    expect(tool.inputSchema.properties).not.toHaveProperty("operation");
  });

  it("preserves operation arguments when custom and built-in ledgers share the tool", () => {
    fs.copyFileSync(path.join(__dirname, "safe_outputs_tools.json"), toolsSourcePath);
    fs.writeFileSync(configPath, JSON.stringify({ ledger_append: { ledgers: [{ name: "reviews" }, { name: "events", type: "log" }] } }));
    runScript();
    const [tool] = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(tool.inputSchema.required).toEqual(["ledger"]);
    expect(tool.inputSchema.properties).toHaveProperty("record");
    expect(tool.inputSchema.properties).toHaveProperty("operation");
    expect(tool.inputSchema.properties).toHaveProperty("value");
  });

  it.each(["log", "set", "table"])("applies the configured value schema to a single typed %s ledger", type => {
    fs.copyFileSync(path.join(__dirname, "safe_outputs_tools.json"), toolsSourcePath);
    const schema = { type: "object", required: ["head_sha"], properties: { head_sha: { type: "string" } }, additionalProperties: false };
    const operation = { log: "append", set: "add", table: "insert" }[type];
    fs.writeFileSync(configPath, JSON.stringify({ ledger_append: { ledgers: [{ name: "reviews", type, schema }] } }));
    runScript();
    const [tool] = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(tool.inputSchema.properties.value).toMatchObject(schema);
    expect(validateValueAgainstSchema({ ledger: "reviews", operation, value: { head_sha: "abc123" } }, tool.inputSchema)).toBeNull();
    expect(validateValueAgainstSchema({ ledger: "reviews", operation, value: "not-an-object" }, tool.inputSchema)).toBeTruthy();
  });

  it("preserves namespaced public names", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        ...sampleSourceTools,
        {
          name: "external_create_record",
          description: "Creates a provider-neutral external record.",
          inputSchema: { type: "object", properties: {} },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ external_create_record: { max: 1 } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(result).toHaveLength(1);
    expect(result[0].name).toBe("external_create_record");
  });

  it("applies description suffix from tools_meta", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 5 } }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {
          create_issue: " CONSTRAINTS: Maximum 5 issue(s) can be created.",
        },
        repo_params: {},
        dynamic_tools: [],
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const createIssueTool = result.find((/** @type {{name: string}} */ t) => t.name === "create_issue");
    expect(createIssueTool).toBeDefined();
    expect(createIssueTool.description).toContain("Creates a GitHub issue.");
    expect(createIssueTool.description).toContain("CONSTRAINTS: Maximum 5 issue(s) can be created.");
  });

  it("adds repo parameter when specified in tools_meta", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 5 } }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {
          create_issue: {
            type: "string",
            description: "Target repository in 'owner/repo' format.",
          },
        },
        dynamic_tools: [],
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const createIssueTool = result.find((/** @type {{name: string}} */ t) => t.name === "create_issue");
    expect(createIssueTool).toBeDefined();
    expect(createIssueTool.inputSchema.properties.repo).toBeDefined();
    expect(createIssueTool.inputSchema.properties.repo.type).toBe("string");
  });

  it("adds required fields when specified in tools_meta", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 5 } }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        required_field_additions: {
          create_issue: ["temporary_id"],
        },
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const createIssueTool = result.find((/** @type {{name: string}} */ t) => t.name === "create_issue");
    expect(createIssueTool).toBeDefined();
    expect(createIssueTool.inputSchema.required).toEqual(expect.arrayContaining(["title", "temporary_id"]));
  });

  it("replaces array item schemas when specified in tools_meta", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "add_labels",
          description: "Adds labels.",
          inputSchema: {
            type: "object",
            properties: {
              labels: { type: "array", items: { oneOf: [{ type: "string" }, { type: "object" }] } },
            },
            required: ["labels"],
          },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: {} }));
    const itemSchema = {
      type: "object",
      required: ["name", "confidence"],
      additionalProperties: false,
      properties: {
        name: { type: "string" },
        confidence: { type: "string", enum: ["HIGH", "MEDIUM", "LOW"] },
      },
    };
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        item_schemas: { add_labels: { labels: itemSchema } },
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(result[0].inputSchema.properties.labels.items).toEqual({
      ...itemSchema,
      properties: {
        ...itemSchema.properties,
        confidence: { ...itemSchema.properties.confidence, description: "Ignored: issue-intent is not enabled for this safe output; this value is not persisted." },
      },
    });
    expect(result[0].inputSchema.properties.labels.description).toContain("plain string label names are not permitted");
    expect(result[0].inputSchema.properties.labels.description).toContain("Required fields: name, confidence");
    expect(result[0].inputSchema.properties.labels.description).toContain('Example: [{"name":"bug","confidence":"HIGH"}]');
    expect(result[0].inputSchema.properties.labels.description).not.toContain("rationale");
    expect(result[0].description).not.toContain("INTENT ENCOURAGED:");
  });

  it("uses boolean and numeric values in configured add_labels examples", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "add_labels",
          description: "Adds labels.",
          inputSchema: {
            type: "object",
            properties: {
              labels: { type: "array", items: { oneOf: [{ type: "string" }, { type: "object" }] } },
            },
          },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: {} }));
    const itemSchema = {
      type: "object",
      required: ["name", "suggest", "priority"],
      additionalProperties: false,
      properties: {
        name: { type: "string" },
        suggest: { type: "boolean" },
        priority: { type: "number" },
      },
    };
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        item_schemas: { add_labels: { labels: itemSchema } },
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(result[0].inputSchema.properties.labels.description).toContain('Example: [{"name":"bug","suggest":true,"priority":0}]');
  });

  it("does not present optional add_labels fields as required", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "add_labels",
          description: "Adds labels.",
          inputSchema: {
            type: "object",
            properties: {
              labels: { type: "array", items: { oneOf: [{ type: "string" }, { type: "object" }] } },
            },
          },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: {} }));
    const itemSchema = {
      type: "object",
      properties: {
        name: { type: "string" },
        suggest: { type: "boolean" },
      },
    };
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        item_schemas: { add_labels: { labels: itemSchema } },
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const description = result[0].inputSchema.properties.labels.description;
    expect(description).toContain("No required fields are declared by the configured item schema.");
    expect(description).toContain("Available fields: name, suggest.");
    expect(description).not.toContain("Required fields:");
    expect(description).not.toContain("Example:");
  });

  it("omits add_labels examples when a required value cannot be inferred safely", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "add_labels",
          description: "Adds labels.",
          inputSchema: {
            type: "object",
            properties: {
              labels: { type: "array", items: { oneOf: [{ type: "string" }, { type: "object" }] } },
            },
          },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: {} }));
    const itemSchema = {
      type: "object",
      required: ["slug"],
      additionalProperties: false,
      properties: {
        slug: { type: "string", pattern: "^[A-Z]{3}$" },
      },
    };
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        item_schemas: { add_labels: { labels: itemSchema } },
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const description = result[0].inputSchema.properties.labels.description;
    expect(description).toContain("Required fields: slug.");
    expect(description).not.toContain("Example:");
  });

  it("keeps issue-intent requirements and guidance with a narrowed add_labels item schema", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "add_labels",
          description: "Adds labels.",
          inputSchema: {
            type: "object",
            properties: {
              labels: {
                type: "array",
                items: {
                  oneOf: [
                    { type: "string" },
                    {
                      type: "object",
                      required: ["name"],
                      properties: {
                        name: { type: "string" },
                        rationale: { type: "string" },
                        confidence: { type: "string" },
                      },
                    },
                  ],
                },
              },
            },
          },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: { issue_intent: true } }));
    const itemSchema = {
      type: "object",
      required: ["name", "rationale", "confidence"],
      additionalProperties: false,
      properties: {
        name: { type: "string" },
        rationale: { type: "string" },
        confidence: { type: "string", enum: ["HIGH", "MEDIUM", "LOW"] },
      },
    };
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        item_schemas: { add_labels: { labels: itemSchema } },
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const addLabelsTool = result.find((/** @type {{name: string}} */ t) => t.name === "add_labels");
    expect(addLabelsTool.inputSchema.properties.labels.items).toEqual(itemSchema);
    expect(addLabelsTool.inputSchema.properties.labels.items.required).toEqual(expect.arrayContaining(["name", "rationale", "confidence"]));
    expect(addLabelsTool.inputSchema.properties.labels.description).toContain("Plain string label names are not permitted");
    expect(addLabelsTool.inputSchema.properties.labels.description).toContain("confidence (exactly one of: LOW, MEDIUM, HIGH)");
    expect(addLabelsTool.description).toContain("INTENT REQUIRED:");
  });

  it("describes configured string-only add_labels schemas accurately", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "add_labels",
          description: "Adds labels.",
          inputSchema: {
            type: "object",
            properties: {
              labels: { type: "array", items: { oneOf: [{ type: "string" }, { type: "object" }] } },
            },
          },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: {} }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        item_schemas: { add_labels: { labels: { type: "string" } } },
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(result[0].inputSchema.properties.labels.items).toEqual({ type: "string" });
    expect(result[0].inputSchema.properties.labels.description).toContain("Each label must be a plain string");
    expect(result[0].description).not.toContain("INTENT ENCOURAGED:");
  });

  it("adds anyOf alternative requirements for assign_milestone", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "assign_milestone",
          description: "Assign milestone.",
          inputSchema: {
            type: "object",
            properties: {
              issue_number: { type: "number" },
              milestone_number: { type: "number" },
              milestone_title: { type: "string" },
            },
            required: ["issue_number"],
          },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ assign_milestone: {} }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(result[0].inputSchema.anyOf).toEqual([{ required: ["milestone_number"] }, { required: ["milestone_title"] }]);
  });

  it("appends dynamic tools from tools_meta", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 1 } }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [
          {
            name: "dispatch_deploy_workflow",
            description: "Dispatches the deploy workflow.",
            inputSchema: { type: "object", properties: { env: { type: "string" } } },
            _workflow_name: "deploy",
          },
        ],
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(result).toHaveLength(2);
    expect(result.map((/** @type {{name: string}} */ t) => t.name)).toContain("dispatch_deploy_workflow");
    const dynamicTool = result.find((/** @type {{name: string, _workflow_name?: string}} */ t) => t._workflow_name === "deploy");
    expect(dynamicTool).toBeDefined();
  });

  it("handles empty config with no enabled tools", () => {
    fs.writeFileSync(configPath, JSON.stringify({}));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(result).toHaveLength(0);
  });

  it("resolves env placeholders in GH_AW_TOOLS_META_JSON", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 1 } }));
    const metaFromEnv = JSON.stringify({
      description_suffixes: {
        create_issue: " TARGET: ${GH_AW_INPUT_TARGET_REPO}",
      },
      repo_params: {},
      dynamic_tools: [],
    });

    runScript({
      GH_AW_TOOLS_META_JSON: metaFromEnv,
      GH_AW_INPUT_TARGET_REPO: "github/gh-aw",
    });

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const createIssueTool = result.find((/** @type {{name: string, description: string}} */ t) => t.name === "create_issue");
    expect(createIssueTool).toBeDefined();
    expect(createIssueTool.description).toContain("TARGET: github/gh-aw");
  });

  it("resolves multiple distinct env placeholders in GH_AW_TOOLS_META_JSON", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 1 } }));
    const metaFromEnv = JSON.stringify({
      description_suffixes: {
        create_issue: " TARGET: ${GH_AW_INPUT_TARGET_REPO} OWNER: ${GH_AW_GITHUB_REPOSITORY_OWNER}",
      },
      repo_params: {},
      dynamic_tools: [],
    });

    runScript({
      GH_AW_TOOLS_META_JSON: metaFromEnv,
      GH_AW_INPUT_TARGET_REPO: "github/gh-aw",
      GH_AW_GITHUB_REPOSITORY_OWNER: "github",
    });

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const createIssueTool = result.find((/** @type {{name: string, description: string}} */ t) => t.name === "create_issue");
    expect(createIssueTool).toBeDefined();
    expect(createIssueTool.description).toContain("TARGET: github/gh-aw");
    expect(createIssueTool.description).toContain("OWNER: github");
  });

  it("leaves unresolved placeholders in GH_AW_TOOLS_META_JSON unchanged", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 1 } }));
    const metaFromEnv = JSON.stringify({
      description_suffixes: {
        create_issue: " TARGET: ${GH_AW_INPUT_MISSING}",
      },
      repo_params: {},
      dynamic_tools: [],
    });

    runScript({
      GH_AW_TOOLS_META_JSON: metaFromEnv,
    });

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const createIssueTool = result.find((/** @type {{name: string, description: string}} */ t) => t.name === "create_issue");
    expect(createIssueTool).toBeDefined();
    expect(createIssueTool.description).toContain("TARGET: ${GH_AW_INPUT_MISSING}");
  });

  it("escapes quotes, backslashes, and newlines when resolving GH_AW_TOOLS_META_JSON placeholders", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 1 } }));
    const metaFromEnv = JSON.stringify({
      description_suffixes: {
        create_issue: " TARGET: ${GH_AW_INPUT_TARGET_REPO}",
      },
      repo_params: {},
      dynamic_tools: [],
    });

    runScript({
      GH_AW_TOOLS_META_JSON: metaFromEnv,
      GH_AW_INPUT_TARGET_REPO: 'a"b\\c\nd',
    });

    // The written tools_meta.json must remain valid JSON despite the unsafe characters.
    const writtenMeta = JSON.parse(fs.readFileSync(toolsMetaPath, "utf8"));
    expect(writtenMeta.description_suffixes.create_issue).toContain('a"b\\c\nd');

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const createIssueTool = result.find((/** @type {{name: string, description: string}} */ t) => t.name === "create_issue");
    expect(createIssueTool).toBeDefined();
    expect(createIssueTool.description).toContain('TARGET: a"b\\c\nd');
  });

  it("ignores non-tool config keys when filtering", () => {
    // dispatch_workflow and max_bot_mentions are not tool names in source file
    fs.writeFileSync(
      configPath,
      JSON.stringify({
        create_issue: { max: 1 },
        dispatch_workflow: { workflows: ["deploy"] },
        max_bot_mentions: 5,
      })
    );
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    // Only create_issue should be in filtered static tools
    expect(result.map((/** @type {{name: string}} */ t) => t.name)).not.toContain("dispatch_workflow");
    expect(result.map((/** @type {{name: string}} */ t) => t.name)).not.toContain("max_bot_mentions");
    expect(result.map((/** @type {{name: string}} */ t) => t.name)).toContain("create_issue");
  });

  it("does not modify source tools in memory (deep copy)", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 5 } }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: { create_issue: " CONSTRAINTS: Maximum 5 issue(s)." },
        repo_params: {
          create_issue: { type: "string", description: "Target repo" },
        },
        dynamic_tools: [],
      })
    );

    // Run twice to ensure source tools are not modified between runs
    runScript();
    const result1 = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    runScript();
    const result2 = JSON.parse(fs.readFileSync(outputPath, "utf8"));

    expect(result1[0].description).toEqual(result2[0].description);
    expect(result1[0].inputSchema.properties.repo).toEqual(result2[0].inputSchema.properties.repo);
  });

  it("reports tool deep-copy failures with the registered error code", async () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 1 } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    const clone = globalThis.structuredClone;
    vi.stubGlobal("structuredClone", value => {
      if (value?.name === "create_issue") throw new Error("forced clone failure");
      return clone(value);
    });
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_TOOLS_SOURCE_PATH", toolsSourcePath);
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_CONFIG_PATH", configPath);
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_TOOLS_META_PATH", toolsMetaPath);
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_TOOLS_PATH", outputPath);
    try {
      await expect(generateTools()).rejects.toThrow("ERR_SAFE_OUTPUT_TOOL_COPY_FAILED: Failed to deep-copy tool create_issue: forced clone failure");
    } finally {
      vi.unstubAllGlobals();
      vi.unstubAllEnvs();
    }
  });

  it("exits with error when source tools file is missing", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: {} }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    expect(() => runScript({ GH_AW_SAFE_OUTPUTS_TOOLS_SOURCE_PATH: "/nonexistent/path.json" })).toThrow("ERR_CONFIG:");
  });

  it("exits with error when config file is missing", () => {
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    expect(() => runScript({ GH_AW_SAFE_OUTPUTS_CONFIG_PATH: "/nonexistent/config.json" })).toThrow("ERR_CONFIG:");
  });

  it("works when tools_meta file is missing (graceful fallback)", () => {
    fs.writeFileSync(configPath, JSON.stringify({ create_issue: { max: 1 } }));
    // No tools_meta.json - should still work with fallback to empty meta

    runScript({ GH_AW_SAFE_OUTPUTS_TOOLS_META_PATH: "/nonexistent/tools_meta.json" });

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    expect(result).toHaveLength(1);
    expect(result[0].name).toBe("create_issue");
    // Description should be unchanged (no suffix applied)
    expect(result[0].description).toBe("Creates a GitHub issue.");
  });

  it("dynamically marks add_comment discussion support as enabled when discussions:true", () => {
    fs.writeFileSync(configPath, JSON.stringify({ add_comment: { discussions: true } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const addCommentTool = result.find((/** @type {{name: string, description: string}} */ t) => t.name === "add_comment");
    expect(addCommentTool).toBeDefined();
    expect(addCommentTool.description).toContain("Discussion comments are enabled for this workflow");
    expect(addCommentTool.description).toContain("Supports reply_to_id for discussion threading.");
  });

  it("dynamically marks add_comment discussion support as disabled by default", () => {
    fs.writeFileSync(configPath, JSON.stringify({ add_comment: { max: 1 } }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: { add_comment: " Supports reply_to_id for discussion threading." },
        repo_params: {},
        dynamic_tools: [],
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const addCommentTool = result.find((/** @type {{name: string, description: string}} */ t) => t.name === "add_comment");
    expect(addCommentTool).toBeDefined();
    expect(addCommentTool.description).toContain("Discussion comments are disabled for this workflow");
    expect(addCommentTool.description).not.toContain("Supports reply_to_id for discussion threading.");
  });

  it("adds issue intent suffix for issue tools when explicitly enabled", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        { name: "set_issue_type", description: "Sets issue type.", inputSchema: { type: "object", properties: {} } },
        { name: "set_issue_field", description: "Sets issue field.", inputSchema: { type: "object", properties: {} } },
        { name: "add_labels", description: "Adds labels.", inputSchema: { type: "object", properties: {} } },
        { name: "close_issue", description: "Closes issue.", inputSchema: { type: "object", properties: {} } },
        { name: "assign_to_user", description: "Assigns users.", inputSchema: { type: "object", properties: {} } },
        { name: "assign_to_agent", description: "Assigns agent.", inputSchema: { type: "object", properties: {} } },
        { name: "create_issue", description: "Creates a GitHub issue.", inputSchema: { type: "object", properties: {} } },
      ])
    );
    fs.writeFileSync(
      configPath,
      JSON.stringify({
        set_issue_type: { issue_intent: true },
        set_issue_field: { issue_intent: true },
        add_labels: { issue_intent: true },
        close_issue: { issue_intent: true },
        assign_to_user: { issue_intent: true },
        assign_to_agent: { issue_intent: true },
        create_issue: {},
      })
    );
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const intentRequiredSuffix = "INTENT REQUIRED: rationale (string, max 280 chars) and confidence (exactly one of: LOW, MEDIUM, HIGH) are required for each call.";
    expect(result.find((/** @type {{name: string, description: string}} */ t) => t.name === "set_issue_type").description).toContain(intentRequiredSuffix);
    expect(result.find((/** @type {{name: string, description: string}} */ t) => t.name === "set_issue_field").description).toContain(intentRequiredSuffix);
    expect(result.find((/** @type {{name: string, description: string}} */ t) => t.name === "add_labels").description).toContain(intentRequiredSuffix);
    expect(result.find((/** @type {{name: string, description: string}} */ t) => t.name === "close_issue").description).toContain(intentRequiredSuffix);
    expect(result.find((/** @type {{name: string, description: string}} */ t) => t.name === "assign_to_user").description).toContain(intentRequiredSuffix);
    expect(result.find((/** @type {{name: string, description: string}} */ t) => t.name === "assign_to_agent").description).toContain(intentRequiredSuffix);
    expect(result.find((/** @type {{name: string, description: string}} */ t) => t.name === "create_issue").description).not.toContain(intentRequiredSuffix);
  });

  it("adds issue intent suffix even when unrelated runtime features are present", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        { name: "set_issue_type", description: "Sets issue type.", inputSchema: { type: "object", properties: {} } },
        { name: "set_issue_field", description: "Sets issue field.", inputSchema: { type: "object", properties: {} } },
        { name: "add_labels", description: "Adds labels.", inputSchema: { type: "object", properties: {} } },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ set_issue_type: { issue_intent: true }, set_issue_field: { issue_intent: true }, add_labels: { issue_intent: true } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript({ GH_AW_RUNTIME_FEATURES: "other\nanother=true" });

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const intentRequiredSuffix = "INTENT REQUIRED: rationale (string, max 280 chars) and confidence (exactly one of: LOW, MEDIUM, HIGH) are required for each call.";
    expect(result.find((/** @type {{name: string, description: string}} */ t) => t.name === "set_issue_type").description).toContain(intentRequiredSuffix);
    expect(result.find((/** @type {{name: string, description: string}} */ t) => t.name === "set_issue_field").description).toContain(intentRequiredSuffix);
    expect(result.find((/** @type {{name: string, description: string}} */ t) => t.name === "add_labels").description).toContain(intentRequiredSuffix);
  });

  it("omits issue intent guidance when explicitly disabled per tool", () => {
    fs.writeFileSync(toolsSourcePath, JSON.stringify([{ name: "close_issue", description: "Closes issue.", inputSchema: { type: "object", properties: {} } }]));
    fs.writeFileSync(configPath, JSON.stringify({ close_issue: { issue_intent: false } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const closeIssue = result.find((/** @type {{name: string, description: string}} */ t) => t.name === "close_issue");
    expect(closeIssue.description).not.toContain("INTENT REQUIRED:");
    expect(closeIssue.description).not.toContain("INTENT ENCOURAGED:");
  });

  it("makes add_labels label items object-only with required name/rationale/confidence when issue_intent is true", () => {
    const addLabelsSourceTool = {
      name: "add_labels",
      description: "Adds labels.",
      inputSchema: {
        type: "object",
        properties: {
          labels: {
            type: "array",
            items: {
              oneOf: [
                { type: "string" },
                {
                  type: "object",
                  required: ["name"],
                  properties: {
                    name: { type: "string" },
                    rationale: { type: "string" },
                    confidence: { type: "string" },
                    suggest: { type: "boolean" },
                  },
                  additionalProperties: false,
                },
              ],
            },
          },
        },
        required: ["labels"],
      },
    };
    fs.writeFileSync(toolsSourcePath, JSON.stringify([addLabelsSourceTool]));
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: { issue_intent: true } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const tool = result.find((/** @type {{name: string}} */ t) => t.name === "add_labels");
    expect(tool).toBeDefined();
    const items = tool.inputSchema.properties.labels.items;
    // No longer a oneOf — plain strings are removed
    expect(items.oneOf).toBeUndefined();
    expect(items.type).toBe("object");
    // name, rationale, and confidence are all required
    expect(items.required).toEqual(expect.arrayContaining(["name", "rationale", "confidence"]));
  });

  it("does not modify add_labels label items schema when issue_intent is omitted or false", () => {
    const addLabelsSourceTool = {
      name: "add_labels",
      description: "Adds labels.",
      inputSchema: {
        type: "object",
        properties: {
          labels: {
            type: "array",
            items: {
              oneOf: [{ type: "string" }, { type: "object", required: ["name"], properties: { name: { type: "string" } } }],
            },
          },
        },
        required: ["labels"],
      },
    };
    fs.writeFileSync(toolsSourcePath, JSON.stringify([addLabelsSourceTool]));
    // Test omitted (default)
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: {} }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const defaultResult = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const defaultTool = defaultResult.find((/** @type {{name: string}} */ t) => t.name === "add_labels");
    expect(defaultTool.inputSchema.properties.labels.items.oneOf).toBeDefined();

    // Test explicit false
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: { issue_intent: false } }));
    runScript();

    const disabledResult = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const disabledTool = disabledResult.find((/** @type {{name: string}} */ t) => t.name === "add_labels");
    expect(disabledTool.inputSchema.properties.labels.items.oneOf).toBeDefined();
  });

  it("strips nested add_labels intent fields unless issue_intent is true", () => {
    const labelObjectSchema = {
      type: "object",
      required: ["name"],
      properties: {
        name: { type: "string" },
        rationale: { type: "string" },
        confidence: { type: "string", enum: ["LOW", "MEDIUM", "HIGH"] },
        suggest: { type: "boolean" },
      },
      additionalProperties: false,
    };
    const addLabelsSourceTool = {
      name: "add_labels",
      description: "Adds labels.",
      inputSchema: {
        type: "object",
        properties: {
          labels: {
            type: "array",
            items: { oneOf: [{ type: "string" }, labelObjectSchema] },
            description: "Labels to add. Each entry can be either a label name string or an object with name plus optional rationale/confidence/suggest intent metadata. Labels must exist in the repository.",
          },
        },
        required: ["labels"],
      },
    };
    fs.writeFileSync(toolsSourcePath, JSON.stringify([addLabelsSourceTool]));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));
    const readLabels = () => JSON.parse(fs.readFileSync(outputPath, "utf8")).find((/** @type {{name: string}} */ t) => t.name === "add_labels").inputSchema.properties.labels;

    fs.writeFileSync(configPath, JSON.stringify({ add_labels: {} }));
    runScript();
    const omitted = readLabels();
    expect(omitted.items.oneOf).toHaveLength(2);
    expect(omitted.items.oneOf[0]).toEqual({ type: "string" });
    expect(Object.keys(omitted.items.oneOf[1].properties)).toEqual(["name"]);
    expect(omitted.items.oneOf[1].required).toEqual(["name"]);
    expect(omitted.description).not.toMatch(/rationale|confidence|suggest/);

    fs.writeFileSync(configPath, JSON.stringify({ add_labels: { issue_intent: true } }));
    runScript();
    const enabled = readLabels();
    expect(Object.keys(enabled.items.properties)).toEqual(expect.arrayContaining(["name", "rationale", "confidence", "suggest"]));
  });

  it("removes all intent advertising from the real add_labels source schema when issue_intent is omitted", () => {
    fs.copyFileSync(path.join(__dirname, "safe_outputs_tools.json"), toolsSourcePath);
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: {} }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const addLabels = JSON.parse(fs.readFileSync(outputPath, "utf8")).find((/** @type {{name: string}} */ t) => t.name === "add_labels");
    const serialized = JSON.stringify(addLabels);
    expect(serialized).not.toMatch(/rationale|confidence|suggest/i);
    expect(serialized).not.toMatch(/human review/i);
    expect(addLabels.description).toContain("Add labels");
    expect(addLabels.inputSchema.properties.labels.items.oneOf.find((/** @type {{type: string}} */ s) => s.type === "object").properties).toHaveProperty("name");
  });

  it("annotates intent fields in add_labels item-schema overrides as ignored when issue_intent is omitted", () => {
    fs.copyFileSync(path.join(__dirname, "safe_outputs_tools.json"), toolsSourcePath);
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: {} }));
    const itemSchema = {
      type: "object",
      required: ["name", "rationale"],
      properties: {
        name: { type: "string" },
        rationale: { type: "string", description: "Why this label applies." },
        confidence: { type: "string", enum: ["LOW", "MEDIUM", "HIGH"] },
        suggest: { type: "boolean", description: "When true, route through pending human review." },
      },
      additionalProperties: false,
    };
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [], item_schemas: { add_labels: { labels: itemSchema } } }));

    runScript();

    const labels = JSON.parse(fs.readFileSync(outputPath, "utf8")).find((/** @type {{name: string}} */ t) => t.name === "add_labels").inputSchema.properties.labels;
    const ignoredNote = "Ignored: issue-intent is not enabled for this safe output; this value is not persisted.";
    expect(labels.items.required).toEqual(["name", "rationale"]);
    for (const field of ["rationale", "confidence", "suggest"]) {
      expect(labels.items.properties[field].description).toBe(ignoredNote);
    }
    expect(labels.items.properties.confidence.enum).toEqual(["LOW", "MEDIUM", "HIGH"]);
    expect(JSON.stringify(labels)).not.toMatch(/human review/i);
  });

  it("reflects required/optional/absent intent fields per tool configuration", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "close_issue",
          description: "Closes issue.",
          inputSchema: {
            type: "object",
            properties: { body: { type: "string" }, rationale: { type: "string" }, confidence: { type: "string" }, suggest: { type: "boolean" } },
            required: ["body"],
          },
        },
        {
          name: "assign_to_user",
          description: "Assigns users.",
          inputSchema: {
            type: "object",
            properties: { issue_number: { type: "number" }, rationale: { type: "string" }, confidence: { type: "string" }, suggest: { type: "boolean" } },
            required: ["issue_number"],
          },
        },
        {
          name: "assign_to_agent",
          description: "Assigns agent.",
          inputSchema: {
            type: "object",
            properties: { issue_number: { type: "number" }, rationale: { type: "string" }, confidence: { type: "string" }, suggest: { type: "boolean" } },
            required: ["issue_number"],
          },
        },
      ])
    );
    fs.writeFileSync(
      configPath,
      JSON.stringify({
        close_issue: { issue_intent: true },
        assign_to_user: {},
        assign_to_agent: { issue_intent: false },
      })
    );
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        required_field_additions: { close_issue: ["rationale", "confidence"] },
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const closeIssue = result.find((/** @type {{name: string, inputSchema: {properties: Record<string, unknown>, required: string[]}}} */ t) => t.name === "close_issue");
    const assignToUser = result.find((/** @type {{name: string, inputSchema: {properties: Record<string, unknown>, required: string[]}}} */ t) => t.name === "assign_to_user");
    const assignToAgent = result.find((/** @type {{name: string, inputSchema: {properties: Record<string, unknown>, required: string[]}}} */ t) => t.name === "assign_to_agent");

    expect(closeIssue.inputSchema.properties).toHaveProperty("rationale");
    expect(closeIssue.inputSchema.properties).toHaveProperty("confidence");
    expect(closeIssue.inputSchema.required).toEqual(expect.arrayContaining(["rationale", "confidence"]));

    expect(assignToUser.inputSchema.properties).not.toHaveProperty("rationale");
    expect(assignToUser.inputSchema.properties).not.toHaveProperty("confidence");
    expect(assignToUser.inputSchema.properties).not.toHaveProperty("suggest");
    expect(assignToUser.inputSchema.required).not.toContain("rationale");
    expect(assignToUser.inputSchema.required).not.toContain("confidence");

    expect(assignToAgent.inputSchema.properties).not.toHaveProperty("rationale");
    expect(assignToAgent.inputSchema.properties).not.toHaveProperty("confidence");
    expect(assignToAgent.inputSchema.properties).not.toHaveProperty("suggest");
    expect(assignToAgent.inputSchema.required).not.toContain("rationale");
    expect(assignToAgent.inputSchema.required).not.toContain("confidence");
  });

  it("strips intent fields and guidance for all intent-aware tools when issue_intent is omitted", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "set_issue_type",
          description: "Sets issue type.",
          inputSchema: {
            type: "object",
            properties: { rationale: { type: "string", description: "Optional rationale for the change (max 280 characters)." }, confidence: { type: "string", description: "Optional confidence level for the change." } },
          },
        },
        {
          name: "set_issue_field",
          description: "Sets issue field.",
          inputSchema: {
            type: "object",
            properties: { rationale: { type: "string", description: "Optional rationale for the change (max 280 characters)." }, confidence: { type: "string", description: "Optional confidence level for the change." } },
          },
        },
        {
          name: "add_labels",
          description: "Adds labels.",
          inputSchema: { type: "object", properties: { labels: { type: "array", items: { oneOf: [{ type: "string" }, { type: "object", required: ["name"], properties: { name: { type: "string" } } }] } } } },
        },
        {
          name: "close_issue",
          description: "Closes issue.",
          inputSchema: {
            type: "object",
            properties: { rationale: { type: "string", description: "Optional rationale for closing the issue (max 280 characters)." }, confidence: { type: "string", description: "Optional confidence level for closing the issue." } },
          },
        },
        {
          name: "assign_to_user",
          description: "Assigns users.",
          inputSchema: {
            type: "object",
            properties: { rationale: { type: "string", description: "Optional rationale for the assignment (max 280 characters)." }, confidence: { type: "string", description: "Optional confidence level for the assignment." } },
          },
        },
        {
          name: "assign_to_agent",
          description: "Assigns agent.",
          inputSchema: {
            type: "object",
            properties: { rationale: { type: "string", description: "Optional rationale for the assignment (max 280 characters)." }, confidence: { type: "string", description: "Optional confidence level for the assignment." } },
          },
        },
      ])
    );
    // All tools with omitted issue_intent (no issue_intent key)
    fs.writeFileSync(
      configPath,
      JSON.stringify({
        set_issue_type: {},
        set_issue_field: {},
        add_labels: {},
        close_issue: {},
        assign_to_user: {},
        assign_to_agent: {},
      })
    );
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const toolNames = ["set_issue_type", "set_issue_field", "add_labels", "close_issue", "assign_to_user", "assign_to_agent"];
    for (const name of toolNames) {
      const tool = result.find((/** @type {{name: string}} */ t) => t.name === name);
      expect(tool, `${name} should be in result`).toBeDefined();
      expect(tool.description, `${name} should not have intent guidance`).not.toMatch(/INTENT (ENCOURAGED|REQUIRED):/);
      expect(tool.inputSchema.properties, `${name} rationale should be stripped`).not.toHaveProperty("rationale");
      expect(tool.inputSchema.properties, `${name} confidence should be stripped`).not.toHaveProperty("confidence");
      expect(tool.inputSchema.required ?? [], `${name} rationale should not be required`).not.toContain("rationale");
    }
  });

  it("strict mode add_labels description does not permit plain strings and marks fields as required", () => {
    const addLabelsSourceTool = {
      name: "add_labels",
      description: "Adds labels.",
      inputSchema: {
        type: "object",
        properties: {
          labels: {
            type: "array",
            description: "Labels to add (e.g., ['bug', 'priority-high']). Each entry can be either a label name string or an object with name plus optional rationale/confidence/suggest intent metadata.",
            items: {
              oneOf: [
                { type: "string" },
                {
                  type: "object",
                  required: ["name"],
                  properties: {
                    name: { type: "string", description: "Label name to apply." },
                    rationale: { type: "string", maxLength: 280, description: "Optional rationale for the change (max 280 characters)." },
                    confidence: { type: "string", enum: ["LOW", "MEDIUM", "HIGH"], description: "Optional confidence level for the change." },
                    suggest: { type: "boolean" },
                  },
                  additionalProperties: false,
                },
              ],
            },
          },
        },
        required: ["labels"],
      },
    };
    fs.writeFileSync(toolsSourcePath, JSON.stringify([addLabelsSourceTool]));
    fs.writeFileSync(configPath, JSON.stringify({ add_labels: { issue_intent: true } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const tool = result.find((/** @type {{name: string}} */ t) => t.name === "add_labels");
    const labelsDesc = tool.inputSchema.properties.labels.description;

    // Ensure the description does not say plain strings are *accepted* in any form
    // (e.g. "plain strings are accepted", "plain strings remain accepted").
    // Note: the strict description itself says "not permitted" — that IS the desired phrase.
    expect(labelsDesc).not.toMatch(/plain string[s]? (?:are |remain )?(?:also )?accepted/i);
    expect(labelsDesc).not.toMatch(/either a label name string/i);
    expect(labelsDesc).not.toMatch(/can be either a label name string/i);
    // Must not call rationale or confidence optional
    expect(labelsDesc).not.toMatch(/optional rationale/i);
    expect(labelsDesc).not.toMatch(/optional confidence/i);
    // Must include an object example with all required fields
    expect(labelsDesc).toContain('"name"');
    expect(labelsDesc).toContain('"rationale"');
    expect(labelsDesc).toContain('"confidence"');
    // Items rationale/confidence nested descriptions must not say "Optional"
    const items = tool.inputSchema.properties.labels.items;
    expect(items.properties.rationale.description).not.toMatch(/optional/i);
    expect(items.properties.confidence.description).not.toMatch(/optional/i);
  });

  it("strict mode updates rationale and confidence property descriptions to say required", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "close_issue",
          description: "Closes issue.",
          inputSchema: {
            type: "object",
            properties: {
              body: { type: "string" },
              rationale: { type: "string", maxLength: 280, description: "Optional rationale for the change (max 280 characters)." },
              confidence: { type: "string", enum: ["LOW", "MEDIUM", "HIGH"], description: "Optional confidence level for the change." },
              suggest: { type: "boolean" },
            },
            required: ["body"],
          },
        },
        {
          name: "assign_to_user",
          description: "Assigns users.",
          inputSchema: {
            type: "object",
            properties: {
              issue_number: { type: "number" },
              rationale: { type: "string", maxLength: 280, description: "Optional rationale for the assignment (max 280 characters)." },
              confidence: { type: "string", enum: ["LOW", "MEDIUM", "HIGH"], description: "Optional confidence level for the assignment." },
            },
            required: ["issue_number"],
          },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ close_issue: { issue_intent: true }, assign_to_user: { issue_intent: true } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    for (const toolName of ["close_issue", "assign_to_user"]) {
      const tool = result.find((/** @type {{name: string}} */ t) => t.name === toolName);
      expect(tool.inputSchema.properties.rationale.description, `${toolName} rationale description`).not.toMatch(/optional/i);
      expect(tool.inputSchema.properties.confidence.description, `${toolName} confidence description`).not.toMatch(/optional/i);
      // rationale and confidence must be in required so JSON Schema validators enforce them
      expect(tool.inputSchema.required, `${toolName} rationale should be in required`).toContain("rationale");
      expect(tool.inputSchema.required, `${toolName} confidence should be in required`).toContain("confidence");
      // Pre-existing required fields must still be present
    }
    const closeIssueTool = result.find((/** @type {{name: string}} */ t) => t.name === "close_issue");
    expect(closeIssueTool.inputSchema.required, "close_issue should still require body").toContain("body");
    const assignToUserTool = result.find((/** @type {{name: string}} */ t) => t.name === "assign_to_user");
    expect(assignToUserTool.inputSchema.required, "assign_to_user should still require issue_number").toContain("issue_number");
  });

  it("strict mode assign_to_agent replaces inline examples with versions that include rationale and confidence", () => {
    const sourceDesc = 'Assigns agent. Example usage: assign_to_agent(issue_number=123, agent="copilot") or assign_to_agent(pull_number=456, agent="copilot", pull_request_repo="owner/repo")';
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "assign_to_agent",
          description: sourceDesc,
          inputSchema: {
            type: "object",
            properties: {
              issue_number: { type: "number" },
              rationale: { type: "string", maxLength: 280, description: "Optional rationale for the assignment (max 280 characters)." },
              confidence: { type: "string", enum: ["LOW", "MEDIUM", "HIGH"], description: "Optional confidence level for the assignment." },
            },
          },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ assign_to_agent: { issue_intent: true } }));
    fs.writeFileSync(toolsMetaPath, JSON.stringify({ description_suffixes: {}, repo_params: {}, dynamic_tools: [] }));

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const tool = result.find((/** @type {{name: string}} */ t) => t.name === "assign_to_agent");
    // Source description must not have contained rationale/confidence in examples (ensures replacement is meaningful)
    expect(sourceDesc).not.toMatch(/assign_to_agent\([^)]*rationale=[^)]*\)/);
    expect(sourceDesc).not.toMatch(/assign_to_agent\([^)]*confidence=[^)]*\)/);
    // Strict mode: BOTH inline examples must include rationale and confidence
    const matches = [...tool.description.matchAll(/assign_to_agent\(([^)]+)\)/g)];
    expect(matches.length, "should have two assign_to_agent example calls").toBeGreaterThanOrEqual(2);
    for (const [, args] of matches) {
      expect(args, "each example call should include rationale").toContain("rationale=");
      expect(args, "each example call should include confidence").toContain("confidence=");
    }
    // Must still contain the intent required suffix
    expect(tool.description).toContain("INTENT REQUIRED:");
  });

  it("injects property_injections from tools_meta into tool inputSchema", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "close_issue",
          description: "Closes issue.",
          inputSchema: {
            type: "object",
            required: ["body"],
            properties: {
              body: { type: "string", description: "Closing comment." },
            },
            additionalProperties: false,
          },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ close_issue: {} }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        property_injections: {
          close_issue: {
            state_reason: {
              type: "string",
              enum: ["completed", "not_planned", "duplicate"],
              description: "Optional closing state reason.",
            },
          },
        },
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const tool = result.find((/** @type {{name: string}} */ t) => t.name === "close_issue");
    expect(tool).toBeDefined();
    expect(tool.inputSchema.properties.state_reason).toBeDefined();
    expect(tool.inputSchema.properties.state_reason.type).toBe("string");
    expect(tool.inputSchema.properties.state_reason.enum).toEqual(["completed", "not_planned", "duplicate"]);
    // Injected property should NOT be required
    expect(tool.inputSchema.required || []).not.toContain("state_reason");
  });

  it("injects property_injections with restricted enum for list state-reason config", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "close_issue",
          description: "Closes issue.",
          inputSchema: { type: "object", required: ["body"], properties: { body: { type: "string" } }, additionalProperties: false },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ close_issue: { allowed_state_reason: ["not_planned", "duplicate"] } }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        property_injections: {
          close_issue: {
            state_reason: {
              type: "string",
              enum: ["not_planned", "duplicate"],
              description: "Optional closing state reason.",
            },
          },
        },
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const tool = result.find((/** @type {{name: string}} */ t) => t.name === "close_issue");
    expect(tool.inputSchema.properties.state_reason.enum).toEqual(["not_planned", "duplicate"]);
  });

  it("does not inject state_reason when property_injections is absent (scalar state-reason config)", () => {
    fs.writeFileSync(
      toolsSourcePath,
      JSON.stringify([
        {
          name: "close_issue",
          description: "Closes issue.",
          inputSchema: { type: "object", required: ["body"], properties: { body: { type: "string" } }, additionalProperties: false },
        },
      ])
    );
    fs.writeFileSync(configPath, JSON.stringify({ close_issue: { state_reason: "not_planned" } }));
    fs.writeFileSync(
      toolsMetaPath,
      JSON.stringify({
        description_suffixes: {},
        repo_params: {},
        dynamic_tools: [],
        // No property_injections — scalar state-reason config
      })
    );

    runScript();

    const result = JSON.parse(fs.readFileSync(outputPath, "utf8"));
    const tool = result.find((/** @type {{name: string}} */ t) => t.name === "close_issue");
    expect(tool.inputSchema.properties.state_reason).toBeUndefined();
  });
});
