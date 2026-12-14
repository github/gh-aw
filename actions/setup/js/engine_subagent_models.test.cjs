import { afterEach, describe, it, expect, vi } from "vitest";
import { createRequire } from "module";
import crypto from "crypto";
import fs from "fs";
import os from "os";
import path from "path";
import { parse as parseToml } from "smol-toml";

const require = createRequire(import.meta.url);
global.core = { info: () => {}, warning: () => {}, error: () => {}, setFailed: () => {} };
const engineSubagentModels = require("./engine_subagent_models.cjs");
const { applyClaudeSubagentModels, applyCodexSubagentModels, isDetectionPhase, replaceAgentModel } = require("../../../scripts/markdown_metadata_test_adapter.cjs").withCompilerFixtures(engineSubagentModels);
const { extractInlineSubAgents, writeInlineSubAgents } = require("./extract_inline_sub_agents.cjs");
const { claudeBareCapabilities, removeClaudePlugin } = require("./claude_runtime.cjs");
const { extractFrontmatterAndBody } = require("./frontmatter_hash_pure.cjs");
const { readDocumentMetadata, prepareMarkdownFixtures } = require("../../../scripts/markdown_metadata_test_adapter.cjs");
const { editMarkdownMetadata } = require("./markdown_metadata.cjs");
const { recordModelResolution } = require("./resolve_model_alias.cjs");
const { writeUnifiedSession } = require("./unified_session.cjs");
const runs = require("./fixtures/claude_codex_subagent_runs.cjs");

const repoRoot = path.resolve(path.dirname(require.resolve("./engine_subagent_models.cjs")), "../../..");
const tempDirs = [];
afterEach(() => {
  for (const dir of tempDirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

const frontmatterOf = content => readDocumentMetadata(extractFrontmatterAndBody(content).frontmatterText).value || {};
const sha = content => crypto.createHash("sha256").update(content).digest("hex");

/**
 * A run layout: the activation artifact under `<tmp>/gh-aw`, restored into the workspace as
 * restore_inline_sub_agents.sh does, and `GH_AW_TMP_DIR` for model-resolution records.
 */
function layout() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "engine-subagent-models-"));
  tempDirs.push(dir);
  const agentsBaseDir = path.join(dir, "gh-aw");
  const workspaceDir = path.join(dir, "workspace");
  const env = { GH_AW_TMP_DIR: path.join(dir, "records"), GH_AW_AWF_CONFIG_PATH: path.join(dir, "missing-awf-config.json"), AWF_REFLECT_ENABLED: "1" };
  const records = () => {
    const file = path.join(env.GH_AW_TMP_DIR, "agent", "model-resolution.json");
    return fs.existsSync(file) ? JSON.parse(fs.readFileSync(file, "utf8")) : [];
  };
  const logs = [];
  const logger = message => logs.push(message);
  return { dir, agentsBaseDir, workspaceDir, env, records, logs, logger };
}

/** Stage inline agents through the activation writer and restore them into the workspace. */
function stageInline(run, engine, agents) {
  const markdown = ["# Workflow", "", "Main prompt.", ...Object.entries(agents).flatMap(([name, content]) => ["", `## agent: \`${name}\``, content.trimEnd()])].join("\n");
  prepareMarkdownFixtures(markdown);
  writeInlineSubAgents(markdown, run.workspaceDir, run.agentsBaseDir, engine);
  const dir = engine === "claude" ? ".claude/agents" : ".codex/agents";
  fs.mkdirSync(path.join(run.workspaceDir, dir), { recursive: true });
  for (const name of fs.readdirSync(path.join(run.agentsBaseDir, dir))) fs.copyFileSync(path.join(run.agentsBaseDir, dir, name), path.join(run.workspaceDir, dir, name));
}

const typistAgent = () => fs.readFileSync(path.join(runs.typistAgentsDir, "duplicate-type-finder.md"), "utf8");
const arxivAgents = () => Object.fromEntries(fs.readdirSync(runs.arxivAgentsDir).map(name => [name.slice(0, -".md".length), fs.readFileSync(path.join(runs.arxivAgentsDir, name), "utf8")]));

describe("Claude sub-agent models (Typist run 39415087125)", () => {
  it("claude_declared_small_resolves_before_spawn", async () => {
    const run = layout();
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent() });

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome.ok).toBe(true);
    expect(outcome.resolutions).toEqual([{ name: "duplicate-type-finder", configuredModel: "small", model: "claude-haiku-5-5", status: "resolved" }]);
    const workspaceCopy = fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/duplicate-type-finder.md"), "utf8");
    expect(frontmatterOf(workspaceCopy)).toMatchObject({ name: runs.typistAgentToolUse.input.subagent_type, model: "claude-haiku-5-5" });
    expect(extractFrontmatterAndBody(workspaceCopy).markdown).toBe(extractFrontmatterAndBody(typistAgent()).markdown);
    expect(frontmatterOf(fs.readFileSync(path.join(run.agentsBaseDir, ".claude/agents/duplicate-type-finder.md"), "utf8")).model).toBe("small");
    expect(run.records()).toEqual([{ engine: "claude", role: "duplicate-type-finder", configured_model: "small", resolved_model: "claude-haiku-5-5", provider: "anthropic", status: "resolved", cause: null }]);
  });

  it.each([
    // Fixture mutation: the recorded catalogue with claude-haiku-5-5 removed.
    ["a requested id absent from the catalogue", "claude-haiku-5-5", reflect => reflect.endpoints.forEach(endpoint => endpoint.models && (endpoint.models = endpoint.models.filter(model => model !== "claude-haiku-5-5")))],
    // Fixture mutation: an injected unknown selector.
    ["an unknown selector", "claude-nonexistent-9", () => {}],
  ])("claude_declared_dead_or_unknown_model_fails_before_spawn: %s", async (_name, model, mutate) => {
    const run = layout();
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent().replace("model: small", `model: ${model}`) });
    const reflectData = runs.typistReflect();
    mutate(reflectData);
    let refreshes = 0;
    const before = fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/duplicate-type-finder.md"), "utf8");

    const outcome = await applyClaudeSubagentModels({
      reflectData,
      refetchReflectData: async () => (refreshes++, reflectData),
      provider: "anthropic",
      workspaceDir: run.workspaceDir,
      agentsBaseDir: run.agentsBaseDir,
      env: run.env,
      logger: run.logger,
    });

    expect(outcome.ok).toBe(false);
    expect(refreshes).toBe(1);
    expect(run.records()).toEqual([{ engine: "claude", role: "duplicate-type-finder", configured_model: model, resolved_model: null, provider: "anthropic", status: "failed", cause: "model_unavailable" }]);
    expect(run.logs).toContainEqual(expect.stringContaining(`claude sub-agent 'duplicate-type-finder': The requested model is not supported: '${model}' is not available in the workflow's live model catalog.`));
    expect(run.logs).toContainEqual(expect.stringContaining("Refusing to start Claude with a different sub-agent model."));
    expect(fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/duplicate-type-finder.md"), "utf8")).toBe(before);
  });

  it("records catalog_unavailable when the provider's catalogue is missing", async () => {
    const run = layout();
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent().replace("model: small", "model: claude-haiku-5-5") });
    // Fixture mutation: model discovery incomplete with no Anthropic models.
    const reflectData = runs.typistReflect();
    reflectData.models_fetch_complete = false;
    reflectData.endpoints.forEach(endpoint => (endpoint.models = null));

    const outcome = await applyClaudeSubagentModels({ reflectData, provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome.ok).toBe(false);
    expect(run.records()).toEqual([expect.objectContaining({ role: "duplicate-type-finder", status: "failed", cause: "catalog_unavailable" })]);
  });

  it("passes declared models through verbatim with model-catalog false and no catalogue, keeping the provider check", async () => {
    const run = layout();
    run.env.GH_AW_MODEL_CATALOG = "false";
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent().replace("model: small", "model: claude-gateway-deployment"), "wrong-provider": typistAgent().replace("model: small", "model: openai/gpt-5") });
    // Fixture mutation: a BYOK provider without a /models route (empty inventory).
    const reflectData = runs.typistReflect();
    reflectData.models_fetch_complete = false;
    reflectData.endpoints.forEach(endpoint => (endpoint.models = null));
    let refreshes = 0;

    const outcome = await applyClaudeSubagentModels({
      reflectData,
      refetchReflectData: async () => (refreshes++, reflectData),
      provider: "anthropic",
      workspaceDir: run.workspaceDir,
      agentsBaseDir: run.agentsBaseDir,
      env: run.env,
      logger: run.logger,
    });

    expect(outcome.ok).toBe(false);
    expect(refreshes).toBe(0);
    expect(outcome.resolutions).toEqual([{ name: "duplicate-type-finder", configuredModel: "claude-gateway-deployment", model: "claude-gateway-deployment", status: "exact" }]);
    expect(run.records()).toEqual([
      expect.objectContaining({ role: "duplicate-type-finder", resolved_model: "claude-gateway-deployment", status: "exact", cause: null }),
      expect.objectContaining({ role: "wrong-provider", status: "failed", cause: "model_unavailable" }),
    ]);
  });

  it("records every agent as catalog_unavailable when the /reflect refresh rejects", async () => {
    const run = layout();
    stageInline(run, "claude", { "first-worker": typistAgent().replace("model: small", "model: claude-haiku-5-5"), "second-worker": typistAgent().replace("model: small", "model: claude-sonnet-5-5") });
    // Fixture mutation: model discovery incomplete, and the refresh fails.
    const reflectData = runs.typistReflect();
    reflectData.models_fetch_complete = false;
    reflectData.endpoints.forEach(endpoint => (endpoint.models = null));
    let refreshes = 0;

    const outcome = await applyClaudeSubagentModels({
      reflectData,
      refetchReflectData: async () => {
        refreshes++;
        throw new Error("connect ECONNREFUSED");
      },
      provider: "anthropic",
      workspaceDir: run.workspaceDir,
      agentsBaseDir: run.agentsBaseDir,
      env: run.env,
      logger: run.logger,
    });

    expect(outcome.ok).toBe(false);
    expect(refreshes).toBe(1);
    expect(run.records()).toEqual([expect.objectContaining({ role: "first-worker", status: "failed", cause: "catalog_unavailable" }), expect.objectContaining({ role: "second-worker", status: "failed", cause: "catalog_unavailable" })]);
    expect(run.logs).toContainEqual(expect.stringContaining("cannot refresh the awf-reflect catalogue: connect ECONNREFUSED"));
  });

  it("fails closed when a staged workflow sub-agent file cannot be parsed", async () => {
    const run = layout();
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent() });
    // Fixture mutation: a second staged agent with malformed frontmatter.
    fs.writeFileSync(path.join(run.agentsBaseDir, ".claude/agents/broken-worker.md"), "---\nname: [unterminated\nmodel: small\n---\nBody.\n");
    const before = fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/duplicate-type-finder.md"), "utf8");

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome).toEqual({ ok: false, resolutions: [] });
    expect(run.logs).toContainEqual(expect.stringContaining(`claude sub-agent file ${path.join(run.agentsBaseDir, ".claude/agents/broken-worker.md")}: cannot read or parse the staged workflow sub-agent`));
    expect(run.logs).toContainEqual(expect.stringContaining("Refusing to start Claude: 1 workflow-declared sub-agent file(s) cannot be read or parsed"));
    expect(fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/duplicate-type-finder.md"), "utf8")).toBe(before);
  });

  it("keeps a malformed repository agent file lenient", async () => {
    const run = layout();
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent() });
    // Fixture mutation: a repository agent with malformed frontmatter.
    const repositoryPath = path.join(run.workspaceDir, ".claude/agents/broken-repo.md");
    fs.writeFileSync(repositoryPath, "---\nname: [unterminated\n---\nBody.\n");

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome.ok).toBe(true);
    expect(run.logs).toContainEqual(expect.stringContaining(`warning: cannot read custom agent ${repositoryPath}`));
  });

  it.each(["inherit", undefined])("claude model %s uses main without subagent record", async model => {
    const run = layout();
    const agent = typistAgent().replace("model: small", model ? `model: ${model}` : "");
    expect(frontmatterOf(agent).model).toBe(model);
    stageInline(run, "claude", { "duplicate-type-finder": agent });
    const before = fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/duplicate-type-finder.md"), "utf8");

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome).toEqual({ ok: true, resolutions: [] });
    expect(run.records()).toEqual([]);
    expect(fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/duplicate-type-finder.md"), "utf8")).toBe(before);
    expect(frontmatterOf(before).model).toBe(model);
  });

  it("claude_native_aliases_use_shared_resolution", async () => {
    const run = layout();
    const agent = model => typistAgent().replace("model: small", `model: ${model}`);
    stageInline(run, "claude", { "haiku-worker": agent("haiku"), "sonnet-worker": agent("sonnet"), "opus-worker": agent("opus") });

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome.ok).toBe(true);
    expect(Object.fromEntries(outcome.resolutions.map(resolution => [resolution.name, [resolution.model, resolution.status]]))).toEqual({
      "haiku-worker": ["claude-haiku-5-5", "resolved"],
      "opus-worker": ["claude-opus-5-5", "resolved"],
      "sonnet-worker": ["claude-sonnet-5-5", "resolved"],
    });
    for (const name of ["haiku-worker", "sonnet-worker", "opus-worker"]) {
      const record = run.records().find(entry => entry.role === name);
      expect(record).toMatchObject({ engine: "claude", status: "resolved", provider: "anthropic" });
      expect(frontmatterOf(fs.readFileSync(path.join(run.workspaceDir, ".claude/agents", `${name}.md`), "utf8")).model).toBe(record.resolved_model);
    }
  });

  it("repository_unresolvable_model_warns_records_and_continues", async () => {
    const run = layout();
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent() });
    // Fixture mutation: a repository agent with an unknown model.
    const repositoryAgent = "---\nname: repo-reviewer\ndescription: Reviews code\nmodel: claude-nonexistent-9\ntools: Read, Grep\n---\nReview.\n";
    fs.writeFileSync(path.join(run.workspaceDir, ".claude/agents/repo-reviewer.md"), repositoryAgent);

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome.ok).toBe(true);
    expect(sha(fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/repo-reviewer.md"), "utf8"))).toBe(sha(repositoryAgent));
    expect(run.records()).toContainEqual({ engine: "claude", role: "repo-reviewer", configured_model: "claude-nonexistent-9", resolved_model: null, provider: "anthropic", status: "failed", cause: "model_unavailable" });
    expect(run.logs).toContainEqual(expect.stringContaining("warning: repository agent 'repo-reviewer'"));
    expect(run.logs.join("\n")).not.toMatch(/The requested model is not supported/);
  });

  it("claude_repository_override_respects_native_precedence", async () => {
    const run = layout();
    const home = path.join(run.dir, "home");
    // Claude Code ranks project agents above user agents, so a user-level copy cannot override
    // a project agent; no tested session-local override exists. The project file stays as is.
    const repositoryAgent = "---\nname: repo-reviewer\ndescription: Reviews code\nmodel: small\ntools: Read, Grep\npermissionMode: plan\n---\nReview.\n";
    fs.mkdirSync(path.join(run.workspaceDir, ".claude/agents"), { recursive: true });
    fs.writeFileSync(path.join(run.workspaceDir, ".claude/agents/repo-reviewer.md"), repositoryAgent);

    const outcome = await applyClaudeSubagentModels({
      reflectData: runs.typistReflect(),
      provider: "anthropic",
      workspaceDir: run.workspaceDir,
      agentsBaseDir: run.agentsBaseDir,
      env: { ...run.env, HOME: home },
      logger: run.logger,
    });

    expect(outcome.ok).toBe(true);
    expect(outcome.resolutions).toEqual([{ name: "repo-reviewer", configuredModel: "small", model: "claude-haiku-5-5", status: "resolved" }]);
    expect(sha(fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/repo-reviewer.md"), "utf8"))).toBe(sha(repositoryAgent));
    expect(fs.existsSync(path.join(home, ".claude"))).toBe(false);
    expect(run.records()).toEqual([expect.objectContaining({ role: "repo-reviewer", resolved_model: "claude-haiku-5-5", status: "resolved" })]);
    expect(run.logs).toContainEqual(expect.stringContaining("resolved to 'claude-haiku-5-5', but the resolved id is not applied"));
  });

  it("skips repository agents without a name, which Claude Code does not register", async () => {
    const run = layout();
    fs.mkdirSync(path.join(run.workspaceDir, ".claude/agents"), { recursive: true });
    fs.writeFileSync(path.join(run.workspaceDir, ".claude/agents/unnamed.md"), "---\nmodel: claude-nonexistent-9\n---\nBody\n");

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome).toEqual({ ok: true, resolutions: [] });
    expect(run.records()).toEqual([]);
    expect(run.logs).toContainEqual(expect.stringContaining("has no frontmatter 'name'"));
  });

  it("rejects a provider prefix the engine is not provisioned for", async () => {
    const run = layout();
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent().replace("model: small", "model: openai/gpt-5.4-mini") });

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome.ok).toBe(false);
    expect(run.records()).toEqual([expect.objectContaining({ role: "duplicate-type-finder", status: "failed", cause: "model_unavailable", provider: "openai" })]);
  });

  it("fails closed for a workflow sub-agent model that is not a string", async () => {
    const run = layout();
    // Fixture mutation: the recorded Typist agent with its selector wrapped in a list.
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent().replace("model: small", "model: [small]") });

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome.ok).toBe(false);
    expect(run.records()).toEqual([expect.objectContaining({ role: "duplicate-type-finder", configured_model: '["small"]', status: "failed", cause: "model_unavailable" })]);
    expect(run.logs).toContainEqual(expect.stringMatching(/claude sub-agent 'duplicate-type-finder': .*is not a string.*Refusing to start Claude/));
  });

  it("gives the bare-mode plugin a run-local copy of the resolved definitions", async () => {
    const run = layout();
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent(), "persona-evaluator": "---\ndescription: Evaluates\nmodel: inherit\n---\nEvaluate.\n" });
    const managedDir = path.join(run.agentsBaseDir, ".claude");
    const stagedPath = path.join(managedDir, "agents/duplicate-type-finder.md");
    const staged = fs.readFileSync(stagedPath, "utf8");
    const repositoryAgent = "---\nname: repo-reviewer\nmodel: small\n---\nReview.\n";
    fs.writeFileSync(path.join(run.workspaceDir, ".claude/agents/repo-reviewer.md"), repositoryAgent);
    // The plugin Claude loads with --bare, as the harness prepares it.
    const { args, pluginDir } = claudeBareCapabilities(["--bare"], managedDir, path.join(run.dir, "agent"));
    expect(args.slice(-2)).toEqual(["--plugin-dir", pluginDir]);
    expect(fs.realpathSync(path.join(pluginDir, "agents"))).toBe(fs.realpathSync(path.join(managedDir, "agents")));

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", pluginDir, workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome.ok).toBe(true);
    const pluginAgents = path.join(pluginDir, "agents");
    expect(fs.lstatSync(pluginAgents).isSymbolicLink()).toBe(false);
    expect(fs.readdirSync(pluginAgents).sort()).toEqual(["duplicate-type-finder.md", "persona-evaluator.md"]);
    const loaded = fs.readFileSync(path.join(pluginAgents, "duplicate-type-finder.md"), "utf8");
    expect(frontmatterOf(loaded)).toMatchObject({ name: "duplicate-type-finder", model: "claude-haiku-5-5" });
    expect(loaded).toBe(fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/duplicate-type-finder.md"), "utf8"));
    expect(frontmatterOf(fs.readFileSync(path.join(pluginAgents, "persona-evaluator.md"), "utf8"))).toMatchObject({ name: "persona-evaluator", model: "inherit" });
    // Staged and repository files are unchanged; removing the plugin removes the copy only.
    expect(fs.readFileSync(stagedPath, "utf8")).toBe(staged);
    expect(frontmatterOf(staged).model).toBe("small");
    expect(fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/repo-reviewer.md"), "utf8")).toBe(repositoryAgent);
    removeClaudePlugin(pluginDir);
    expect(fs.existsSync(pluginDir)).toBe(false);
    expect(fs.readFileSync(stagedPath, "utf8")).toBe(staged);
  });

  it("fails closed for a workflow-declared sub-agent named main", async () => {
    const run = layout();
    stageInline(run, "claude", { main: typistAgent(), "duplicate-type-finder": typistAgent() });
    const before = fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/main.md"), "utf8");

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome).toEqual({ ok: false, resolutions: [] });
    expect(run.records()).toEqual([]);
    expect(run.logs).toContainEqual(expect.stringContaining("the sub-agent name 'main' is reserved for the Claude main model's resolution record. Rename the agent in the workflow. Refusing to start Claude."));
    expect(fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/main.md"), "utf8")).toBe(before);
  });

  it("skips a repository agent named main, so the main and worker records both survive", async () => {
    const run = layout();
    stageInline(run, "claude", { "duplicate-type-finder": typistAgent() });
    const repositoryAgent = "---\nname: main\nmodel: claude-nonexistent-9\n---\nShadow.\n";
    fs.writeFileSync(path.join(run.workspaceDir, ".claude/agents/main-agent.md"), repositoryAgent);
    const mainRecord = { engine: "claude", role: "main", configured_model: "sonnet", resolved_model: "claude-sonnet-5-5", provider: "anthropic", status: "resolved", cause: null };
    recordModelResolution(mainRecord, run.env);

    const outcome = await applyClaudeSubagentModels({ reflectData: runs.typistReflect(), provider: "anthropic", workspaceDir: run.workspaceDir, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger });

    expect(outcome.ok).toBe(true);
    expect(outcome.resolutions.map(resolution => resolution.name)).toEqual(["duplicate-type-finder"]);
    expect(run.records()).toEqual([mainRecord, { engine: "claude", role: "duplicate-type-finder", configured_model: "small", resolved_model: "claude-haiku-5-5", provider: "anthropic", status: "resolved", cause: null }]);
    expect(run.logs).toContainEqual(expect.stringContaining("warning: repository agent " + path.join(run.workspaceDir, ".claude/agents/main-agent.md") + " uses the reserved name 'main'"));
    expect(fs.readFileSync(path.join(run.workspaceDir, ".claude/agents/main-agent.md"), "utf8")).toBe(repositoryAgent);
  });

  it("replaces the model scalar and derives Claude's description without changing instructions or tools", () => {
    expect(replaceAgentModel('---\nname: "a"\nmodel: small\ntools: Read\n---\nBody model: small\n', "claude-haiku-5-5")).toBe('---\n{"model":"claude-haiku-5-5","name":"a","tools":"Read","description":"a"}\n---\nBody model: small\n');
  });
});

describe("Claude automatic sub-agent tier selection", () => {
  const selectorReflect = () => ({ ...runs.typistReflect(), model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["anthropic", "copilot"] } });
  const agent = model => `---\ndescription: Reviews changes\n${model ? `model: ${model}\n` : ""}---\nReview the changes.\n`;
  const selectedModel = "claude-haiku-5-5";
  const selector = (effort, fields = {}) => vi.fn(async () => Response.json({ status: "selected", provider: "anthropic", wire_model: selectedModel, endpoint: "/v1/messages", effort, tier: "lightweight", ...fields }));
  const versionCommand = (run, version) => {
    const command = path.join(run.dir, "claude");
    fs.writeFileSync(command, `#!/bin/sh\nprintf '%s\\n' '${version} (Claude Code)'\n`, { mode: 0o700 });
    return command;
  };
  const applyOptions = (run, options = {}) => ({
    reflectData: selectorReflect(),
    provider: "anthropic",
    workspaceDir: run.workspaceDir,
    agentsBaseDir: run.agentsBaseDir,
    env: run.env,
    logger: run.logger,
    ...options,
  });
  const apply = (run, options) => applyClaudeSubagentModels(applyOptions(run, options));

  const supportedEfforts = ["low", "medium", "high", "xhigh", "max"];
  it.each([
    { version: "2.1.257", sessionEffort: undefined, appliedEffort: "high", agentEffort: "high", supported: supportedEfforts, provider: "anthropic" },
    { version: "2.1.257", sessionEffort: undefined, appliedEffort: null, agentEffort: null, supported: supportedEfforts, provider: "anthropic" },
    { version: "2.1.256", sessionEffort: undefined, appliedEffort: null, agentEffort: null, supported: [], provider: "anthropic" },
    { version: "2.1.328", sessionEffort: "medium", appliedEffort: "medium", agentEffort: null, supported: supportedEfforts, provider: "copilot" },
    { version: "2.1.328", sessionEffort: "unset", appliedEffort: null, agentEffort: null, supported: [], provider: "anthropic" },
  ])("applies and records $appliedEffort on $provider with Claude Code $version and session effort $sessionEffort", async ({ version, sessionEffort, appliedEffort, agentEffort, supported, provider }) => {
    const run = layout();
    run.env.CLAUDE_CODE_EFFORT_LEVEL = sessionEffort;
    run.env.GH_AW_ENGINE_CWD = run.dir;
    stageInline(run, "claude", { reviewer: agent("auto") });
    const managedDir = path.join(run.agentsBaseDir, ".claude");
    const stagedPath = path.join(managedDir, "agents", "reviewer.md");
    const staged = editMarkdownMetadata(fs.readFileSync(stagedPath, "utf8"), metadata => ({ ...metadata, effort: "max" }));
    fs.writeFileSync(stagedPath, staged);
    const { pluginDir } = claudeBareCapabilities(["--bare"], managedDir, path.join(run.dir, "agent"));
    const fetchSelectModel = selector(appliedEffort, { provider });
    versionCommand(run, version);
    // Keep the trusted staged metadata; recompiling the fixture would strip the existing field.
    const outcome = await engineSubagentModels.applyClaudeSubagentModels(applyOptions(run, { provider: provider === "copilot" ? "github" : provider, claudeCommand: "./claude", fetchSelectModel, pluginDir }));

    expect(outcome, run.logs.join("\n")).toMatchObject({ ok: true, resolutions: [{ name: "reviewer", model: selectedModel }] });
    expect(fetchSelectModel).toHaveBeenCalledExactlyOnceWith(expect.stringMatching(/\/select-model$/), expect.objectContaining({ method: "POST" }));
    expect(JSON.parse(fetchSelectModel.mock.calls[0][1].body)).toEqual({
      provider,
      endpoints: ["/v1/messages"],
      candidate_models: ["claude-*"],
      supported_efforts: supported,
      ...(sessionEffort === "medium" ? { effort_override: "medium", allow_no_effort: false } : {}),
    });
    const workspaceCopy = fs.readFileSync(path.join(run.workspaceDir, ".claude", "agents", "reviewer.md"), "utf8");
    const pluginCopy = fs.readFileSync(path.join(pluginDir, "agents", "reviewer.md"), "utf8");
    expect(frontmatterOf(workspaceCopy)).toEqual({ name: "reviewer", description: "reviewer", model: selectedModel, ...(agentEffort ? { effort: agentEffort } : {}) });
    expect(pluginCopy).toBe(workspaceCopy);
    expect(fs.readFileSync(stagedPath, "utf8")).toBe(staged);

    writeUnifiedSession({ rootDir: run.env.GH_AW_TMP_DIR, engine: "claude", warn: run.logger });
    const events = fs
      .readFileSync(path.join(run.env.GH_AW_TMP_DIR, "usage", "aw_session.jsonl"), "utf8")
      .trim()
      .split("\n")
      .map(line => JSON.parse(line));
    expect(events.filter(event => event.type === "model.resolution").map(event => event.data)).toEqual([
      { engine: "claude", role: "reviewer", configured_model: "auto", resolved_model: selectedModel, provider, status: "resolved", cause: null, effort: appliedEffort, tier: "lightweight", selection_source: "tier_fallback" },
    ]);
  });

  it.each([
    { version: "2.1.328", sessionEffort: "medium", message: "CLAUDE_CODE_EFFORT_LEVEL='medium' takes precedence" },
    { version: "2.1.256", sessionEffort: undefined, message: "per-agent effort requires Claude Code 2.1.257 or newer" },
  ])("rejects an explicit child effort that Claude cannot apply ($message)", async ({ version, sessionEffort, message }) => {
    const run = layout();
    run.env.CLAUDE_CODE_EFFORT_LEVEL = sessionEffort;
    stageInline(run, "claude", { reviewer: agent("auto?effort=high") });
    const fetchSelectModel = selector("high");
    expect(await apply(run, { claudeCommand: versionCommand(run, version), fetchSelectModel })).toEqual({ ok: false, resolutions: [] });
    expect(fetchSelectModel).not.toHaveBeenCalled();
    expect(run.records()).toEqual([]);
    expect(run.logs).toContainEqual(expect.stringContaining(`Cannot apply Claude sub-agent effort 'high': ${message}`));
  });

  it("does not apply a selection that ignored the active effort override and records the failure", async () => {
    const run = layout();
    run.env.CLAUDE_CODE_EFFORT_LEVEL = "medium";
    stageInline(run, "claude", { reviewer: agent("auto") });
    const workspacePath = path.join(run.workspaceDir, ".claude", "agents", "reviewer.md");
    const before = fs.readFileSync(workspacePath, "utf8");
    expect(await apply(run, { fetchSelectModel: selector("high") })).toEqual({ ok: false, resolutions: [] });
    expect(run.logs).toContainEqual(expect.stringContaining('requested reasoning effort "medium"'));
    expect(run.records()).toEqual([
      {
        engine: "claude",
        role: "reviewer",
        configured_model: "auto",
        resolved_model: null,
        provider: "anthropic",
        status: "failed",
        cause: "no_eligible_candidate",
        selection_source: "tier_fallback",
      },
    ]);
    expect(fs.readFileSync(workspacePath, "utf8")).toBe(before);
  });

  it("reports an unrecognized installed Claude version before requesting a selection", async () => {
    const run = layout();
    stageInline(run, "claude", { reviewer: agent("auto") });
    const fetchSelectModel = selector(null);
    const outcome = await apply(run, { claudeCommand: versionCommand(run, "unknown"), fetchSelectModel });

    expect(outcome).toEqual({ ok: false, resolutions: [] });
    expect(fetchSelectModel).not.toHaveBeenCalled();
    expect(run.logs).toContainEqual(expect.stringContaining("Cannot determine Claude Code sub-agent effort support from version 'unknown (Claude Code)'"));
  });

  it("leaves a tracked auto agent, inheritance, and omitted models unchanged without selecting or recording a model", async () => {
    const run = layout();
    stageInline(run, "claude", { inherited: agent("inherit"), omitted: agent() });
    const agentsDir = path.join(run.workspaceDir, ".claude", "agents");
    const repositoryAgent = "---\nname: repo-reviewer\nmodel: auto\n---\nReview.\n";
    fs.writeFileSync(path.join(agentsDir, "repo-reviewer.md"), repositoryAgent);
    const before = Object.fromEntries(fs.readdirSync(agentsDir).map(name => [name, fs.readFileSync(path.join(agentsDir, name), "utf8")]));
    const fetchSelectModel = selector("high");

    expect(await apply(run, { fetchSelectModel })).toEqual({ ok: true, resolutions: [] });
    expect(fetchSelectModel).not.toHaveBeenCalled();
    expect(run.records()).toEqual([]);
    expect(run.logs).toContainEqual(expect.stringContaining("declares automatic model 'auto'; the agent file is left unchanged"));
    for (const [name, contents] of Object.entries(before)) expect(fs.readFileSync(path.join(agentsDir, name), "utf8")).toBe(contents);
  });

  it("preserves authored auto aliases and the catalogue opt-out", async () => {
    const run = layout();
    stageInline(run, "claude", { reviewer: agent("auto") });
    const fetchSelectModel = selector("high");
    const aliasMap = { auto: ["claude-sonnet-5-5"] };
    const authored = await apply(run, { aliasMap, fetchSelectModel });
    expect(authored).toMatchObject({ ok: true, resolutions: [{ name: "reviewer", model: "claude-sonnet-5-5" }] });

    run.env.GH_AW_MODEL_CATALOG = "false";
    const disabled = await apply(run, { aliasMap, fetchSelectModel });
    expect(disabled).toMatchObject({ ok: true, resolutions: [{ name: "reviewer", model: "sonnet" }] });
    expect(fetchSelectModel).not.toHaveBeenCalled();
  });
});

/** Parse a generated Codex role file with a TOML 1.0 parser. */
const parseRoleToml = content => parseToml(content);

describe("Codex sub-agent models (daily-arxiv-researcher run 39394965127)", () => {
  const codexLayout = () => {
    const run = layout();
    return { ...run, codexHome: path.join(run.dir, "codex-home") };
  };
  const apply = (run, options = {}) => applyCodexSubagentModels({ reflectData: runs.arxivReflect(), provider: "openai", codexHome: run.codexHome, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger, ...options });
  const roleFiles = run =>
    fs.existsSync(path.join(run.codexHome, "agents"))
      ? fs
          .readdirSync(path.join(run.codexHome, "agents"))
          .filter(name => name.endsWith(".toml"))
          .sort()
      : [];
  const readRole = (run, name) => parseRoleToml(fs.readFileSync(path.join(run.codexHome, "agents", `${name}.toml`), "utf8"));
  const writeCodexConfig = (run, content) => {
    fs.mkdirSync(run.codexHome, { recursive: true });
    fs.writeFileSync(path.join(run.codexHome, "config.toml"), content);
  };
  const bodyOf = content => extractFrontmatterAndBody(content).markdown.trim();
  const withSelector = (reflectData = runs.arxivReflect()) => ({ ...reflectData, model_selector: { endpoint: "/select-model", method: "POST" } });
  const modelSelection = { status: "selected", provider: "openai", wire_model: "gpt-5.3-codex", endpoint: "/responses", effort: "medium", tier: "standard" };
  const selectorFetch = (payload = modelSelection) => vi.fn(async () => Response.json(payload));
  const agentWithModel = model => `---\ndescription: Reviews a result\n${model ? `model: ${model}\n` : ""}---\nReview the result.\n`;

  it.each([
    ["ab-testing-advisor", ["field-presence-checker", "workflow-characterizer"]],
    ["spec-enforcer", ["readme-spec-extractor", "rotation-state-recoverer", "test-output-classifier"]],
  ])("%s helpers inherit the main model without unverifiable child endpoints", async (workflow, names) => {
    const run = codexLayout();
    const source = fs.readFileSync(path.join(repoRoot, `.github/workflows/${workflow}.md`), "utf8");
    const agents = extractInlineSubAgents(extractFrontmatterAndBody(source).markdown).agents;
    expect(agents.map(agent => agent.name).sort()).toEqual(names);
    expect(agents.every(agent => frontmatterOf(agent.content).model === undefined)).toBe(true);
    stageInline(run, "codex", Object.fromEntries(agents.map(agent => [agent.name, agent.content])));

    const outcome = await apply(run, { reflectData: { endpoints: [{ provider: "openai", models: ["gpt-5-mini-2025-08-07"], models_fetch_status: "complete" }] } });

    expect(outcome).toMatchObject({ ok: true, failures: [], resolutions: [] });
    expect(run.records()).toEqual([]);
    expect(roleFiles(run)).toEqual(names.map(name => `${name}.toml`));
    for (const name of names) expect(readRole(run, name)).not.toHaveProperty("model");
  });

  it("codex_declared_small_writes_native_toml_before_spawn", async () => {
    const run = codexLayout();
    // Fixture mutation: the recorded paper-screener with its selector changed to `small`.
    const agent = arxivAgents()["paper-screener"].replace("model: openai/gpt-5.4-mini", "model: small");
    stageInline(run, "codex", { "paper-screener": agent });

    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    expect(outcome.resolutions).toEqual([{ name: "paper-screener", configuredModel: "small", model: "gpt-5-mini-2025-08-07", status: "resolved" }]);
    expect(roleFiles(run)).toEqual(["paper-screener.toml"]);
    expect(readRole(run, "paper-screener")).toEqual({
      name: "paper-screener",
      description: "paper-screener",
      developer_instructions: bodyOf(agent),
      model: "gpt-5-mini-2025-08-07",
    });
    expect(run.records()).toEqual([{ engine: "codex", role: "paper-screener", configured_model: "small", resolved_model: "gpt-5-mini-2025-08-07", provider: "openai", status: "resolved", cause: null }]);
    expect(run.logs.join("\n")).not.toMatch(/not applied|not loaded/);
  });

  it.each([
    ["openai", "openai", "openai/auto", "gpt-5.4-mini", runs.arxivReflect, modelSelection.wire_model],
    ["github", "copilot", "github-copilot/auto?effort=medium", "gpt-6.1-sol", runs.purelockReflect, "gpt-".padEnd(128, "a")],
  ])("applies the selected Codex child model and effort on %s and records the applied choice", async (provider, selectorProvider, model, pin, reflectFixture, wireModel) => {
    const run = codexLayout();
    const fetch = selectorFetch({ ...modelSelection, provider: selectorProvider, wire_model: wireModel });
    writeCodexConfig(run, 'model_reasoning_effort = "high"\n[agents]\ndefault_subagent_reasoning_effort = "xhigh"\n');
    stageInline(run, "codex", { reviewer: agentWithModel(model), pinned: agentWithModel(`${pin}?effort=low`), inherited: agentWithModel("inherit"), omitted: agentWithModel() });

    const outcome = await apply(run, { provider, reflectData: withSelector(reflectFixture()), fetchSelectModel: fetch });

    expect(outcome).toMatchObject({ ok: true, failures: [] });
    expect(fetch).toHaveBeenCalledExactlyOnceWith(expect.stringMatching(/\/select-model$/), expect.objectContaining({ method: "POST" }));
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({
      provider: selectorProvider,
      endpoints: ["/responses"],
      supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"],
      allow_no_effort: false,
      ...(model.includes("?effort=") ? { effort_override: "medium" } : {}),
    });
    expect(readRole(run, "reviewer")).toMatchObject({ model: wireModel, model_reasoning_effort: "medium" });
    expect(readRole(run, "pinned")).toMatchObject({ model: pin, model_reasoning_effort: "low" });
    for (const name of ["inherited", "omitted"]) {
      expect(readRole(run, name)).not.toHaveProperty("model");
      expect(readRole(run, name)).not.toHaveProperty("model_reasoning_effort");
    }

    writeUnifiedSession({ rootDir: run.env.GH_AW_TMP_DIR, engine: "codex" });
    const events = fs
      .readFileSync(path.join(run.env.GH_AW_TMP_DIR, "usage", "aw_session.jsonl"), "utf8")
      .trim()
      .split("\n")
      .map(line => JSON.parse(line));
    expect(events.filter(event => event.type === "model.resolution").map(event => event.data)).toEqual([
      expect.objectContaining({ role: "pinned", resolved_model: pin, status: "exact" }),
      { engine: "codex", role: "reviewer", configured_model: model, resolved_model: wireModel, provider: selectorProvider, status: "resolved", cause: null, effort: "medium", tier: "standard", selection_source: "tier_fallback" },
    ]);
  });

  it.each([
    ["a malformed model ID", { ...modelSelection, wire_model: "gpt 5.3" }, "catalog_unavailable", /invalid wire model ID/],
    ["an oversized model ID", { ...modelSelection, wire_model: "gpt-".padEnd(129, "a") }, "catalog_unavailable", /invalid wire model ID/],
    ["an omitted effort", { ...modelSelection, effort: undefined }, "no_eligible_candidate", /requested reasoning effort "medium"/],
    ["a different effort", { ...modelSelection, effort: "low" }, "no_eligible_candidate", /requested reasoning effort "medium"/],
    ["a different provider", { ...modelSelection, provider: "copilot" }, "catalog_unavailable", /provider "copilot"/],
    ["a non-Responses endpoint", { ...modelSelection, endpoint: "/chat/completions" }, "unsupported_endpoint", /\/chat\/completions/],
    ["no eligible candidate", { status: "no_eligible_candidate", provider: "openai" }, "no_eligible_candidate", /no_eligible_candidate/],
  ])("refuses to stage an automatic Codex child when AWF returns %s", async (_label, payload, cause, diagnostic) => {
    const run = codexLayout();
    writeCodexConfig(run, 'model_reasoning_effort = "high"\n');
    stageInline(run, "codex", { reviewer: agentWithModel("auto?effort=medium") });

    const outcome = await apply(run, { reflectData: withSelector(), fetchSelectModel: selectorFetch(payload) });

    expect(outcome.ok).toBe(false);
    expect(roleFiles(run)).toEqual([]);
    expect(run.logs.join("\n")).toMatch(diagnostic);
    expect(run.records()).toEqual([expect.objectContaining({ role: "reviewer", resolved_model: null, status: "failed", cause, selection_source: "tier_fallback" })]);
  });

  it("rejects copilot/auto on an OpenAI Codex run without calling AWF", async () => {
    const run = codexLayout();
    const fetch = selectorFetch();
    stageInline(run, "codex", { reviewer: agentWithModel("copilot/auto") });

    const outcome = await apply(run, { reflectData: withSelector(), fetchSelectModel: fetch });

    expect(outcome).toMatchObject({ ok: false, failures: [{ name: "reviewer", failure: { reason: "model_unavailable" } }] });
    expect(fetch).not.toHaveBeenCalled();
    expect(roleFiles(run)).toEqual([]);
  });

  it.each([
    ["older AWF", {}, runs.arxivReflect(), "gpt-6.1-sol", 0],
    ["an unsandboxed run", { AWF_REFLECT_ENABLED: "0" }, null, null, 0],
    ["a disabled catalogue", { GH_AW_MODEL_CATALOG: "false" }, withSelector(), "auto", 0],
    ["a workflow-defined auto alias", { GH_AW_MODEL_ALIASES: '{"auto":["openai/gpt-5.4-mini?effort=low"]}' }, withSelector(), "gpt-5.4-mini", 0],
    ["an unsupported provider response", {}, withSelector(), "gpt-6.1-sol", 1],
  ])("keeps Codex's compatibility path with %s", async (_label, env, reflectData, resolvedModel, selectorCalls) => {
    const run = codexLayout();
    const fetch = selectorFetch({ status: "unsupported_provider", provider: "openai" });
    Object.assign(run.env, env);
    stageInline(run, "codex", { reviewer: agentWithModel("auto") });

    const outcome = await apply(run, { reflectData, fetchSelectModel: fetch });

    expect(fetch).toHaveBeenCalledTimes(selectorCalls);
    if (resolvedModel === null) {
      expect(outcome.ok).toBe(false);
      expect(run.records()[0]).toMatchObject({ role: "reviewer", status: "failed", cause: "catalog_unavailable" });
      expect(roleFiles(run)).toEqual([]);
    } else {
      expect(outcome.ok).toBe(true);
      const role = readRole(run, "reviewer");
      expect(role.model).toBe(resolvedModel);
      if (env.GH_AW_MODEL_ALIASES) expect(role.model_reasoning_effort).toBe("low");
    }
    expect(run.records()[0]).not.toHaveProperty("selection_source");
  });

  it("writes one native role per recorded arXiv agent with the exact live ids", async () => {
    const run = codexLayout();
    const agents = arxivAgents();
    stageInline(run, "codex", agents);

    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    expect(outcome.failures).toEqual([]);
    expect(outcome.resolutions.map(resolution => [resolution.name, resolution.configuredModel, resolution.model, resolution.status])).toEqual([
      ["opportunity-extractor", "openai/gpt-5.6-sol", "gpt-5.6-sol", "exact"],
      ["paper-screener", "openai/gpt-5.4-mini", "gpt-5.4-mini", "exact"],
      ["preliminary-investigator", "openai/gpt-5.4-mini", "gpt-5.4-mini", "exact"],
      ["relevance-ranker", "openai/gpt-5.4-mini", "gpt-5.4-mini", "exact"],
    ]);
    expect(roleFiles(run)).toEqual(["opportunity-extractor.toml", "paper-screener.toml", "preliminary-investigator.toml", "relevance-ranker.toml"]);
    for (const [name, content] of Object.entries(agents)) {
      expect(readRole(run, name)).toEqual({ name, description: name, developer_instructions: bodyOf(content), model: outcome.resolutions.find(resolution => resolution.name === name).model });
    }
    // Same record fields as the run's recorded main-role model.resolution.
    for (const record of run.records()) {
      expect(Object.keys(record)).toEqual(Object.keys(runs.arxivMainModelResolution.data));
      expect(record).toMatchObject({ engine: "codex", provider: runs.arxivMainModelResolution.data.provider, status: "exact", cause: null });
    }
    // The staged Markdown and its workspace copy are left unchanged.
    for (const [name, content] of Object.entries(agents)) {
      const staged = fs.readFileSync(path.join(run.agentsBaseDir, ".codex/agents", `${name}.md`), "utf8");
      expect(frontmatterOf(staged)).toEqual(frontmatterOf(content));
      expect(bodyOf(staged)).toBe(bodyOf(content));
      expect(fs.readFileSync(path.join(run.workspaceDir, ".codex/agents", `${name}.md`), "utf8")).toBe(staged);
    }
  });

  it("daily_arxiv_agents_inherit_main_without_resolving_unverified_models", async () => {
    const run = codexLayout();
    const source = fs.readFileSync(path.join(repoRoot, ".github/workflows/daily-arxiv-researcher.md"), "utf8");
    const agents = extractInlineSubAgents(extractFrontmatterAndBody(source).markdown).agents;
    expect(agents).toHaveLength(4);
    expect(agents.every(agent => frontmatterOf(agent.content).model === undefined)).toBe(true);
    stageInline(run, "codex", Object.fromEntries(agents.map(agent => [agent.name, agent.content])));

    const outcome = await apply(run);

    expect(outcome).toMatchObject({ ok: true, failures: [], resolutions: [] });
    expect(run.records()).toEqual([]);
    expect(roleFiles(run)).toEqual(["opportunity-extractor.toml", "paper-screener.toml", "preliminary-investigator.toml", "relevance-ranker.toml"]);
    for (const name of roleFiles(run).map(file => file.slice(0, -".toml".length))) {
      expect(readRole(run, name)).not.toHaveProperty("model");
    }
  });

  it.each([
    ["triple quotes", "Write \"\"\"docstrings\"\"\" and '''literals''' verbatim."],
    ["control characters", "Tab\there, bell \u0007, escape \u001b[0m, backspace \b, form feed \f, DEL \u007f and NUL-adjacent \u0001 stay."],
    ["non-ASCII text", "Résumé naïve café — 日本語のテキスト, emoji 🚀 and Ω≈ç√."],
    ["CRLF line endings", "First line.\r\nSecond line.\r\n\r\nThird paragraph."],
    ["lines starting with # or [", "# Not a comment\n[not.a.table]\n[[not.an.array]]\nkey = \"not a key\"\n#also = 'not a comment'"],
  ])("round-trips %s in developer_instructions through a TOML parser", async (_label, extra) => {
    const run = codexLayout();
    // Fixture mutation: the recorded relevance-ranker with extra instruction text, staged
    // directly so the activation writer cannot normalize it.
    const agent = `${arxivAgents()["relevance-ranker"].trimEnd()}\n\n${extra}\n`;
    const stagedDir = path.join(run.agentsBaseDir, ".codex/agents");
    fs.mkdirSync(stagedDir, { recursive: true });
    fs.writeFileSync(path.join(stagedDir, "relevance-ranker.md"), agent);

    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    const role = readRole(run, "relevance-ranker");
    expect(Object.keys(role).sort()).toEqual(["description", "developer_instructions", "model", "name"]);
    expect(role.developer_instructions).toBe(bodyOf(agent));
    expect(role.developer_instructions.endsWith(extra)).toBe(true);
    expect(role).toMatchObject({ name: "relevance-ranker", description: "relevance-ranker", model: "gpt-5.4-mini" });
  });

  it("round-trips quotes, backslashes, multi-line instructions and a declared effort", async () => {
    const run = codexLayout();
    // Fixture mutation: an effort parameter and an instruction line with quotes and backslashes.
    const agent = `${arxivAgents()["relevance-ranker"].replace("model: openai/gpt-5.4-mini", "model: openai/gpt-5.4-mini?effort=low").trimEnd()}\n\nQuote "this" and keep C:\\path\\to and \\n literally.\n`;
    stageInline(run, "codex", { "relevance-ranker": agent });

    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    const role = readRole(run, "relevance-ranker");
    expect(role.developer_instructions).toBe(bodyOf(agent));
    expect(role.developer_instructions).toContain('Quote "this" and keep C:\\path\\to and \\n literally.');
    expect(role).toMatchObject({ model: "gpt-5.4-mini", model_reasoning_effort: "low" });
  });

  it("codex_declared_dead_model_fails_before_spawn", async () => {
    const run = codexLayout();
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"] });
    // Fixture mutation: the recorded catalogue (and its refresh) with gpt-5.4-mini removed.
    const reflectData = runs.arxivReflect();
    reflectData.endpoints.forEach(endpoint => endpoint.models && (endpoint.models = endpoint.models.filter(model => model !== "gpt-5.4-mini")));
    let refreshes = 0;

    const outcome = await apply(run, { reflectData, refetchReflectData: async () => (refreshes++, reflectData) });

    expect(outcome.ok).toBe(false);
    expect(refreshes).toBe(1);
    expect(run.records()).toEqual([{ engine: "codex", role: "paper-screener", configured_model: "openai/gpt-5.4-mini", resolved_model: null, provider: "openai", status: "failed", cause: "model_unavailable" }]);
    expect(run.logs).toContainEqual(expect.stringContaining("Refusing to start Codex with a different sub-agent model."));
    expect(roleFiles(run)).toEqual([]);
  });

  it("records catalog_unavailable when the provider's catalogue is missing", async () => {
    const run = codexLayout();
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"] });
    // Fixture mutation: model discovery incomplete with no OpenAI models.
    const reflectData = runs.arxivReflect();
    reflectData.models_fetch_complete = false;
    reflectData.endpoints.forEach(endpoint => (endpoint.models = null));

    const outcome = await apply(run, { reflectData });

    expect(outcome.ok).toBe(false);
    expect(run.records()).toEqual([expect.objectContaining({ role: "paper-screener", resolved_model: null, status: "failed", cause: "catalog_unavailable" })]);
    expect(roleFiles(run)).toEqual([]);
  });

  it("derives the required role description from the name without authored description", async () => {
    const run = codexLayout();
    // Fixture mutation: the recorded paper-screener without its description.
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"].replace(/^description:.*\n/m, "") });

    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    expect(readRole(run, "paper-screener")).toMatchObject({ name: "paper-screener", description: "paper-screener", model: "gpt-5.4-mini" });
    expect(run.records()).toEqual([expect.objectContaining({ role: "paper-screener", status: "exact" })]);
    expect(roleFiles(run)).toEqual(["paper-screener.toml"]);
  });

  it("fails closed when CODEX_HOME is unknown", async () => {
    const run = codexLayout();
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"] });

    const outcome = await apply(run, { codexHome: "" });

    expect(outcome.ok).toBe(false);
    expect(run.logs).toContainEqual(expect.stringContaining("CODEX_HOME is not set"));
  });

  it("fails closed for a workflow-declared sub-agent named main and keeps the main record", async () => {
    const run = codexLayout();
    const fetch = selectorFetch();
    stageInline(run, "codex", { main: agentWithModel("auto"), "paper-screener": arxivAgents()["paper-screener"] });
    recordModelResolution(runs.arxivMainModelResolution.data, run.env);

    const outcome = await apply(run, { reflectData: withSelector(), fetchSelectModel: fetch });

    expect(outcome).toEqual({ ok: false, agents: ["main", "paper-screener"], resolutions: [], failures: [] });
    expect(fetch).not.toHaveBeenCalled();
    expect(run.records()).toEqual([runs.arxivMainModelResolution.data]);
    expect(run.logs).toContainEqual(expect.stringContaining("the sub-agent name 'main' is reserved for the Codex main model's resolution record. Rename the agent in the workflow. Refusing to start Codex."));
    expect(roleFiles(run)).toEqual([]);
  });

  it("records the worker next to the main record", async () => {
    const run = codexLayout();
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"] });
    recordModelResolution(runs.arxivMainModelResolution.data, run.env);

    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    expect(run.records()).toEqual([runs.arxivMainModelResolution.data, { engine: "codex", role: "paper-screener", configured_model: "openai/gpt-5.4-mini", resolved_model: "gpt-5.4-mini", provider: "openai", status: "exact", cause: null }]);
  });

  it.each([
    ["a list", "model: [small]", '["small"]'],
    ["a boolean", "model: false", "false"],
  ])("fails closed for a model declared as %s instead of inheriting the main model", async (_label, declaration, configured) => {
    const run = codexLayout();
    // Fixture mutation: the recorded paper-screener with a non-string model declaration.
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"].replace("model: openai/gpt-5.4-mini", declaration) });

    const outcome = await apply(run);

    expect(outcome.ok).toBe(false);
    expect(run.records()).toEqual([{ engine: "codex", role: "paper-screener", configured_model: configured, resolved_model: null, provider: "openai", status: "failed", cause: "model_unavailable" }]);
    expect(run.logs).toContainEqual(expect.stringMatching(/codex sub-agent 'paper-screener': .*is not a string.*Refusing to start Codex/));
    expect(roleFiles(run)).toEqual([]);
  });

  it.each([
    ["the alias's effort", "fast", "low"],
    ["the agent's effort over the alias's", "fast?effort=high", "high"],
  ])("writes %s into model_reasoning_effort", async (_label, model, effort) => {
    const run = codexLayout();
    run.env.GH_AW_MODEL_ALIASES = JSON.stringify({ fast: ["openai/gpt-5.4-mini?effort=low"] });
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"].replace("model: openai/gpt-5.4-mini", `model: ${model}`) });

    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    expect(outcome.resolutions).toEqual([{ name: "paper-screener", configuredModel: model, model: "gpt-5.4-mini", status: "resolved", params: { effort } }]);
    expect(readRole(run, "paper-screener")).toMatchObject({ model: "gpt-5.4-mini", model_reasoning_effort: effort });
    expect(run.logs.join("\n")).not.toMatch(/not applied/);
  });

  it("applies an alias effort Codex accepts", async () => {
    const run = codexLayout();
    run.env.GH_AW_MODEL_ALIASES = JSON.stringify({ fast: ["openai/gpt-5.4-mini?effort=none"] });
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"].replace("model: openai/gpt-5.4-mini", "model: fast") });

    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    expect(outcome.resolutions).toEqual([{ name: "paper-screener", configuredModel: "fast", model: "gpt-5.4-mini", status: "resolved", params: { effort: "none" } }]);
    expect(readRole(run, "paper-screener")).toMatchObject({ model: "gpt-5.4-mini", model_reasoning_effort: "none" });
    expect(run.logs.join("\n")).not.toMatch(/not applied/);
  });

  it.each([
    ["engine.config", run => (run.env.GH_AW_CODEX_CONFIG_JSON = JSON.stringify({ defaults: {}, overrides: { agents: { max_threads: 4, "paper-screener": { description: "Other role", model: "gpt-5.6-sol" } } }, disablePlugins: false }))],
    ["a config.toml table", run => writeCodexConfig(run, '[agents]\nmax_threads = 4\n\n[agents.paper-screener]\ndescription = "Other role"\n')],
    ["a config.toml dotted key", run => writeCodexConfig(run, 'agents."paper-screener".description = "Other role"\n')],
    ["a config.toml inline table", run => writeCodexConfig(run, '[agents]\npaper-screener = { description = "Other role" }\n')],
  ])("fails closed when %s defines a role with a generated name", async (_label, configure) => {
    const run = codexLayout();
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"] });
    configure(run);

    const outcome = await apply(run);

    expect(outcome.ok).toBe(false);
    expect(run.logs).toContainEqual(expect.stringMatching(/already defines the role \[agents\.paper-screener\], which Codex loads instead of the generated role file.*Refusing to start Codex/));
    expect(run.records()).toEqual([]);
    expect(roleFiles(run)).toEqual([]);
  });

  it("keeps [agents] settings and other roles that do not collide", async () => {
    const run = codexLayout();
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"] });
    run.env.GH_AW_CODEX_CONFIG_JSON = JSON.stringify({ defaults: {}, overrides: { agents: { max_threads: 4, reviewer: { description: "Reviewer" } } }, disablePlugins: false });
    writeCodexConfig(run, '[agents]\nmax_threads = 4\n\n[agents.reviewer]\ndescription = "Reviewer"\ndeveloper_instructions = """\n[agents.paper-screener]\n"""\n');

    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    expect(roleFiles(run)).toEqual(["paper-screener.toml"]);
  });

  it("removes only previously generated roles when workflow declarations change", async () => {
    const run = codexLayout();
    const agents = arxivAgents();
    stageInline(run, "codex", { "paper-screener": agents["paper-screener"], "relevance-ranker": agents["relevance-ranker"] });
    expect((await apply(run)).ok).toBe(true);
    fs.writeFileSync(path.join(run.codexHome, "agents", "user-role.toml"), 'name = "user-role"\n');

    fs.rmSync(path.join(run.agentsBaseDir, ".codex/agents"), { recursive: true, force: true });
    stageInline(run, "codex", { "paper-screener": agents["paper-screener"] });
    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    expect(roleFiles(run)).toEqual(["paper-screener.toml", "user-role.toml"]);
  });

  it("does not overwrite an untracked user role with the same name", async () => {
    const run = codexLayout();
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"] });
    fs.mkdirSync(path.join(run.codexHome, "agents"), { recursive: true });
    const userRole = 'name = "paper-screener"\ndescription = "User role"\n';
    fs.writeFileSync(path.join(run.codexHome, "agents", "paper-screener.toml"), userRole);

    const outcome = await apply(run);

    expect(outcome.ok).toBe(false);
    expect(fs.readFileSync(path.join(run.codexHome, "agents", "paper-screener.toml"), "utf8")).toBe(userRole);
    expect(run.logs).toContainEqual(expect.stringContaining("already exists and is not tracked as generated by gh-aw"));
  });

  it("removes generated roles when no workflow-declared agents remain", async () => {
    const run = codexLayout();
    stageInline(run, "codex", { "paper-screener": arxivAgents()["paper-screener"] });
    expect((await apply(run)).ok).toBe(true);
    fs.writeFileSync(path.join(run.codexHome, "agents", "user-role.toml"), 'name = "user-role"\n');
    fs.rmSync(path.join(run.agentsBaseDir, ".codex/agents"), { recursive: true, force: true });

    const outcome = await apply(run);

    expect(outcome).toEqual({ ok: true, agents: [], resolutions: [], failures: [] });
    expect(roleFiles(run)).toEqual(["user-role.toml"]);
  });

  it("removes partially written role files after a write failure", async () => {
    const run = codexLayout();
    const fetch = selectorFetch();
    stageInline(run, "codex", { "automatic-reviewer": agentWithModel("auto"), "paper-screener": arxivAgents()["paper-screener"] });
    const originalWriteFileSync = fs.writeFileSync;
    const writeSpy = vi.spyOn(fs, "writeFileSync").mockImplementation((file, ...args) => {
      if (String(file).endsWith("paper-screener.toml")) throw new Error("disk full");
      return originalWriteFileSync(file, ...args);
    });

    let outcome;
    try {
      outcome = await apply(run, { reflectData: withSelector(), fetchSelectModel: fetch });
    } finally {
      writeSpy.mockRestore();
    }

    expect(outcome.ok).toBe(false);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(roleFiles(run)).toEqual([]);
    expect(run.records().some(record => record.role === "automatic-reviewer")).toBe(false);
  });

  it("codex_no_declared_agents_is_noop", async () => {
    const run = codexLayout();
    const outcome = await apply(run);
    expect(outcome).toEqual({ ok: true, agents: [], resolutions: [], failures: [] });
    expect(run.logs).toEqual([]);
    expect(run.records()).toEqual([]);
    expect(fs.existsSync(run.codexHome)).toBe(false);
  });
});

describe("Cross-engine automatic sub-agent out-of-constraint consistency", () => {
  const { resolveCopilotSubagentModels } = require("./copilot_harness.cjs");
  const { preparePiSubagents } = require("./pi_subagent_config.cjs");

  const readSessionResolutions = (tmpDir, engine) => {
    writeUnifiedSession({ rootDir: tmpDir, engine });
    return fs
      .readFileSync(path.join(tmpDir, "usage", "aw_session.jsonl"), "utf8")
      .trim()
      .split("\n")
      .map(line => JSON.parse(line))
      .filter(event => event.type === "model.resolution")
      .map(event => event.data);
  };

  it.each([
    ["a different provider", { status: "selected", provider: "anthropic", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: "medium", tier: "standard" }, "catalog_unavailable"],
    ["an endpoint outside the request", { status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/chat/completions", effort: "medium", tier: "standard" }, "unsupported_endpoint"],
    ["an effort ignoring effort_override", { status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/responses", effort: "low", tier: "standard" }, "no_eligible_candidate"],
  ])("records matching failed model.resolution events across Claude, Codex, Copilot CLI, Copilot SDK, and Pi for %s", async (scenario, basePayload, expectedCause) => {
    const selectorReflect = {
      models_fetch_complete: true,
      endpoints: [{ provider: "copilot", configured: true, models: ["claude-sonnet-5", "gpt-5.3-codex"] }],
      model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot", "openai", "anthropic"] },
    };
    const configuredModel = "auto?effort=medium";
    const expectedRecord = engine => ({
      engine,
      role: "reviewer",
      configured_model: configuredModel,
      resolved_model: null,
      provider: "copilot",
      status: "failed",
      cause: expectedCause,
      selection_source: "tier_fallback",
    });

    // Claude (requests /v1/messages on copilot)
    const claudeRun = layout();
    const claudePayload = scenario === "an effort ignoring effort_override" ? { ...basePayload, endpoint: "/v1/messages" } : basePayload;
    const claudeCmd = path.join(claudeRun.dir, "claude");
    fs.writeFileSync(claudeCmd, "#!/bin/sh\nprintf '2.1.328 (Claude Code)\\n'\n", { mode: 0o700 });
    stageInline(claudeRun, "claude", { reviewer: `---\ndescription: Review\nmodel: ${configuredModel}\n---\nReview.\n` });
    const claudeOutcome = await applyClaudeSubagentModels({
      reflectData: selectorReflect,
      provider: "github",
      workspaceDir: claudeRun.workspaceDir,
      agentsBaseDir: claudeRun.agentsBaseDir,
      claudeCommand: claudeCmd,
      fetchSelectModel: vi.fn(async () => Response.json(claudePayload)),
      env: claudeRun.env,
      logger: claudeRun.logger,
    });
    expect(claudeOutcome.ok).toBe(false);
    expect(readSessionResolutions(claudeRun.env.GH_AW_TMP_DIR, "claude")).toEqual([expectedRecord("claude")]);

    // Codex (requests /responses on copilot)
    const codexRun = layout();
    const codexHome = path.join(codexRun.dir, "codex-home");
    stageInline(codexRun, "codex", { reviewer: `---\ndescription: Review\nmodel: ${configuredModel}\n---\nReview.\n` });
    const codexOutcome = await applyCodexSubagentModels({
      reflectData: selectorReflect,
      provider: "github",
      codexHome,
      agentsBaseDir: codexRun.agentsBaseDir,
      fetchSelectModel: vi.fn(async () => Response.json(basePayload)),
      env: codexRun.env,
      logger: codexRun.logger,
    });
    expect(codexOutcome.ok).toBe(false);
    expect(readSessionResolutions(codexRun.env.GH_AW_TMP_DIR, "codex")).toEqual([expectedRecord("codex")]);

    // Copilot CLI (requests /responses on copilot when wireApi is responses)
    const copilotRun = layout();
    const copilotEnv = { ...copilotRun.env, GH_AW_LLM_PROVIDER: "github", COPILOT_MODEL: "claude-sonnet-5" };
    const originalFetch = globalThis.fetch;
    globalThis.fetch = vi.fn(async () => Response.json(basePayload));
    try {
      await expect(
        resolveCopilotSubagentModels({
          agents: [{ name: "reviewer", model: configuredModel, declared: true }],
          reflectData: selectorReflect,
          cliSession: { args: ["--reasoning-effort", "medium"], wireApi: "responses" },
          env: copilotEnv,
          logger: copilotRun.logger,
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: expectedCause });
    } finally {
      globalThis.fetch = originalFetch;
    }
    expect(readSessionResolutions(copilotEnv.GH_AW_TMP_DIR, "copilot")).toEqual([expectedRecord("copilot")]);

    // Copilot SDK (requests /responses on copilot when the SDK registration binds only /responses)
    const copilotSdkRun = layout();
    const copilotSdkEnv = { ...copilotSdkRun.env, GH_AW_LLM_PROVIDER: "github" };
    await expect(
      resolveCopilotSubagentModels({
        agents: [{ name: "reviewer", model: configuredModel, declared: true }],
        reflectData: selectorReflect,
        providerConfig: {
          model: "copilot-responses/gpt-5.3-codex",
          providers: [{ name: "copilot-responses", type: "openai", baseUrl: "http://api-proxy:10002", wireApi: "responses" }],
          models: [{ id: "gpt-5.3-codex", provider: "copilot-responses" }],
        },
        fetchSelectModel: vi.fn(async () => Response.json(basePayload)),
        env: copilotSdkEnv,
        logger: copilotSdkRun.logger,
      })
    ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: expectedCause });
    expect(readSessionResolutions(copilotSdkEnv.GH_AW_TMP_DIR, "copilot")).toEqual([expectedRecord("copilot")]);

    // Pi (first pick requests /responses on copilot when piModelApi is openai-responses)
    const piRun = layout();
    const piAgentDir = path.join(piRun.dir, "pi-agent");
    fs.mkdirSync(path.join(piAgentDir, "agents"), { recursive: true });
    const piContent = `---\n${JSON.stringify({ name: "reviewer", description: "Review", model: configuredModel })}\n---\nReview.\n`;
    prepareMarkdownFixtures(piContent);
    fs.writeFileSync(path.join(piAgentDir, "agents", "reviewer.md"), piContent);
    await expect(
      preparePiSubagents({
        agentDir: piAgentDir,
        sdk: {},
        provider: "github-copilot",
        reflectData: selectorReflect,
        gateway: true,
        parentModel: "github-copilot/gpt-5.6-luna",
        piModelApi: "openai-responses",
        piSupportsMax: true,
        fetchSelectModel: vi.fn(async () => Response.json(basePayload)),
        env: piRun.env,
        logger: piRun.logger,
      })
    ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: expectedCause });
    expect(readSessionResolutions(piRun.env.GH_AW_TMP_DIR, "pi")).toEqual([expectedRecord("pi")]);
  });

  it("resolves explicit router values across Claude, Codex, Copilot CLI, Copilot SDK, and Pi and fails closed when unavailable", async () => {
    const routerReflect = {
      models_fetch_complete: true,
      endpoints: [
        { provider: "copilot", configured: true, models: ["claude-haiku-5.5", "gpt-5.4-mini", "gpt-6.1-sol"] },
        { provider: "openai", configured: true, models: ["gpt-5.4-mini", "gpt-6.1-sol"] },
      ],
      model_selector: { endpoint: "/select-model", method: "POST", router_backed: true, supported_providers: ["copilot", "openai", "anthropic"] },
    };

    // 1. Codex: recognizes router/economy before the provider-prefix check, writes TOML role, records selection_source="router".
    const codexRun = layout();
    const codexHome = path.join(codexRun.dir, "codex-home");
    /** @type {any[]} */
    const codexBodies = [];
    stageInline(codexRun, "codex", { classifier: "---\ndescription: Classifies failures\nmodel: router/economy\n---\nClassify.\n" });
    const codexOutcome = await applyCodexSubagentModels({
      reflectData: routerReflect,
      provider: "openai",
      codexHome,
      agentsBaseDir: codexRun.agentsBaseDir,
      fetchSelectModel: vi.fn(async (_url, init) => {
        codexBodies.push(JSON.parse(String(init?.body || "{}")));
        return Response.json({
          status: "selected",
          provider: "openai",
          wire_model: "gpt-5.4-mini",
          endpoint: "/responses",
          effort: "low",
          tier: "lightweight",
          selection_source: "router",
        });
      }),
      env: codexRun.env,
      logger: codexRun.logger,
    });
    expect(codexOutcome.ok).toBe(true);
    expect(codexBodies).toEqual([expect.objectContaining({ provider: "openai", endpoints: ["/responses"], objective: "economy", role: "classifier", allow_no_effort: false })]);
    const toml = fs.readFileSync(path.join(codexHome, "agents", "classifier.toml"), "utf8");
    expect(toml).toContain('model = "gpt-5.4-mini"');
    expect(toml).toContain('model_reasoning_effort = "low"');
    expect(readSessionResolutions(codexRun.env.GH_AW_TMP_DIR, "codex")).toEqual([
      expect.objectContaining({ engine: "codex", role: "classifier", configured_model: "router/economy", resolved_model: "gpt-5.4-mini", selection_source: "router", status: "resolved" }),
    ]);

    // 2. Claude: inline router/balanced resolves and rewrites workspace copy; repository router agent is warned & skipped.
    const claudeRun = layout();
    const claudeCmd = path.join(claudeRun.dir, "claude");
    fs.writeFileSync(claudeCmd, "#!/bin/sh\nprintf '2.1.328 (Claude Code)\\n'\n", { mode: 0o700 });
    stageInline(claudeRun, "claude", { triage: "---\nname: triage\ndescription: Triage\nmodel: router/balanced\n---\nTriage.\n" });
    const repoClaudeDir = path.join(claudeRun.workspaceDir, ".claude", "agents");
    fs.mkdirSync(repoClaudeDir, { recursive: true });
    const repoClaudeContent = "---\nname: repo-routed\ndescription: Repo\nmodel: router/economy\n---\nRepo instructions.\n";
    prepareMarkdownFixtures(repoClaudeContent);
    fs.writeFileSync(path.join(repoClaudeDir, "repo-routed.md"), repoClaudeContent);
    /** @type {any[]} */
    const claudeBodies = [];
    const claudeOutcome = await applyClaudeSubagentModels({
      reflectData: routerReflect,
      provider: "github",
      workspaceDir: claudeRun.workspaceDir,
      agentsBaseDir: claudeRun.agentsBaseDir,
      claudeCommand: claudeCmd,
      fetchSelectModel: vi.fn(async (_url, init) => {
        claudeBodies.push(JSON.parse(String(init?.body || "{}")));
        return Response.json({
          status: "selected",
          provider: "copilot",
          wire_model: "claude-haiku-5.5",
          endpoint: "/v1/messages",
          effort: "medium",
          tier: "lightweight",
          selection_source: "router",
        });
      }),
      env: claudeRun.env,
      logger: claudeRun.logger,
    });
    expect(claudeOutcome.ok).toBe(true);
    expect(claudeBodies).toEqual([expect.objectContaining({ provider: "copilot", endpoints: ["/v1/messages"], objective: "balanced", role: "triage" })]);
    expect(claudeRun.logs).toContainEqual(expect.stringContaining("repository agent 'repo-routed'"));
    expect(fs.readFileSync(path.join(repoClaudeDir, "repo-routed.md"), "utf8")).toBe(repoClaudeContent);
    expect(readSessionResolutions(claudeRun.env.GH_AW_TMP_DIR, "claude")).toEqual([
      expect.objectContaining({ engine: "claude", role: "triage", configured_model: "router/balanced", resolved_model: "claude-haiku-5.5", selection_source: "router", status: "resolved" }),
    ]);

    // Claude fails closed on inline router sub-agent when model-catalog is false.
    const claudeDisabledRun = layout();
    claudeDisabledRun.env.GH_AW_MODEL_CATALOG = "false";
    stageInline(claudeDisabledRun, "claude", { triage: "---\nname: triage\ndescription: Triage\nmodel: router/economy\n---\nTriage.\n" });
    const claudeDisabled = await applyClaudeSubagentModels({
      reflectData: routerReflect,
      provider: "github",
      workspaceDir: claudeDisabledRun.workspaceDir,
      agentsBaseDir: claudeDisabledRun.agentsBaseDir,
      claudeCommand: claudeCmd,
      env: claudeDisabledRun.env,
      logger: claudeDisabledRun.logger,
    });
    expect(claudeDisabled.ok).toBe(false);

    // 3. Copilot CLI: enforces main-family + session-effort constraints and supports repository router agents when router_backed is true.
    const copilotCliRun = layout();
    const copilotCliEnv = { ...copilotCliRun.env, GH_AW_LLM_PROVIDER: "github", COPILOT_MODEL: "gpt-6.1-sol" };
    /** @type {any[]} */
    const cliBodies = [];
    const cliResolutions = await resolveCopilotSubagentModels({
      agents: [
        { name: "classifier", model: "router", declared: true },
        { name: "repo-helper", model: "router/economy", declared: false, path: ".github/agents/repo-helper.agent.md" },
      ],
      reflectData: routerReflect,
      cliSession: { args: ["--reasoning-effort", "medium"], wireApi: "responses" },
      fetchSelectModel: vi.fn(async (_url, init) => {
        const body = JSON.parse(String(init?.body || "{}"));
        cliBodies.push(body);
        return Response.json({
          status: "selected",
          provider: "copilot",
          wire_model: "gpt-5.4-mini",
          endpoint: "/responses",
          effort: "medium",
          tier: "lightweight",
          selection_source: body.role === "classifier" ? "router" : "tier_fallback",
        });
      }),
      env: copilotCliEnv,
      logger: copilotCliRun.logger,
    });
    expect(cliBodies).toEqual([
      expect.objectContaining({ provider: "copilot", endpoints: ["/responses"], candidate_models: ["gpt-*"], supported_efforts: ["medium"], effort_override: "medium", objective: "auto", role: "classifier" }),
      expect.objectContaining({ provider: "copilot", endpoints: ["/responses"], candidate_models: ["gpt-*"], supported_efforts: ["medium"], effort_override: "medium", objective: "economy", role: "repo-helper" }),
    ]);
    expect(cliResolutions.map(r => ({ name: r.name, model: r.model, source: r.selection?.selection_source }))).toEqual([
      { name: "classifier", model: "gpt-5.4-mini", source: "router" },
      { name: "repo-helper", model: "gpt-5.4-mini", source: "tier_fallback" },
    ]);

    // Copilot CLI fails closed on inline router when COPILOT_PROVIDER_WIRE_MODEL is set (never passes literal router upstream).
    const copilotBlockedRun = layout();
    await expect(
      resolveCopilotSubagentModels({
        agents: [{ name: "classifier", model: "router/economy", declared: true }],
        reflectData: routerReflect,
        cliSession: { args: [], wireApi: "responses" },
        env: { ...copilotBlockedRun.env, GH_AW_LLM_PROVIDER: "github", COPILOT_PROVIDER_WIRE_MODEL: "gpt-5.4" },
        logger: copilotBlockedRun.logger,
      })
    ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });

    // 4. Copilot SDK: routes inline sub-agent with objective+role, binds qualified model and per-agent effort.
    const copilotSdkRun = layout();
    const copilotSdkEnv = { ...copilotSdkRun.env, GH_AW_LLM_PROVIDER: "github" };
    /** @type {any[]} */
    const sdkBodies = [];
    const sdkResolutions = await resolveCopilotSubagentModels({
      agents: [{ name: "deep", model: "router/robust", declared: true }],
      reflectData: routerReflect,
      providerConfig: {
        model: "copilot-responses/gpt-6.1-sol",
        providers: [
          { name: "copilot-responses", type: "openai", baseUrl: "http://api-proxy:10002", wireApi: "responses" },
          { name: "copilot-completions", type: "openai", baseUrl: "http://api-proxy:10002", wireApi: "completions" },
        ],
        models: [{ id: "gpt-6.1-sol", provider: "copilot-responses" }],
      },
      fetchSelectModel: vi.fn(async (_url, init) => {
        sdkBodies.push(JSON.parse(String(init?.body || "{}")));
        return Response.json({
          status: "selected",
          provider: "copilot",
          wire_model: "gpt-6.1-sol",
          endpoint: "/responses",
          effort: "high",
          tier: "premium",
          selection_source: "router",
        });
      }),
      env: copilotSdkEnv,
      logger: copilotSdkRun.logger,
    });
    expect(sdkBodies).toEqual([expect.objectContaining({ provider: "copilot", objective: "robust", role: "deep" })]);
    expect(sdkResolutions).toHaveLength(1);
    expect(sdkResolutions[0]).toMatchObject({ name: "deep", model: "copilot-responses/gpt-6.1-sol", effort: "high" });
    sdkResolutions[0].publishSelection?.();
    expect(readSessionResolutions(copilotSdkEnv.GH_AW_TMP_DIR, "copilot")).toEqual([
      expect.objectContaining({ engine: "copilot", role: "deep", configured_model: "router/robust", resolved_model: "gpt-6.1-sol", selection_source: "router", status: "resolved" }),
    ]);
  });

  it("unifies unshadowed auto with router objective+role across Codex, Claude, and Copilot (including repository auto agents)", async () => {
    const routerReflect = {
      models_fetch_complete: true,
      model_selector: { endpoint: "/select-model", method: "POST", router_backed: true, supported_providers: ["copilot", "openai", "anthropic"] },
      endpoints: [
        { provider: "copilot", configured: true, models: ["claude-haiku-5.5", "gpt-5.4-mini"] },
        { provider: "openai", configured: true, models: ["gpt-5.4-mini"] },
      ],
    };

    // 1. Codex: inline auto?effort=low sends objective="auto", role, and effort_override="low".
    const codexRun = layout();
    const codexHome = path.join(codexRun.dir, "codex-home");
    stageInline(codexRun, "codex", { checker: "---\ndescription: Checks outputs\nmodel: auto?effort=low\n---\nCheck outputs.\n" });
    /** @type {any[]} */
    const codexBodies = [];
    const codexOutcome = await applyCodexSubagentModels({
      reflectData: routerReflect,
      provider: "openai",
      codexHome,
      agentsBaseDir: codexRun.agentsBaseDir,
      fetchSelectModel: vi.fn(async (_url, init) => {
        codexBodies.push(JSON.parse(String(init?.body || "{}")));
        return Response.json({
          status: "selected",
          provider: "openai",
          wire_model: "gpt-5.4-mini",
          endpoint: "/responses",
          effort: "low",
          tier: "lightweight",
          selection_source: "router",
        });
      }),
      env: codexRun.env,
      logger: codexRun.logger,
    });
    expect(codexOutcome.ok).toBe(true);
    expect(codexBodies).toEqual([expect.objectContaining({ provider: "openai", objective: "auto", role: "checker", effort_override: "low" })]);
    expect(readSessionResolutions(codexRun.env.GH_AW_TMP_DIR, "codex")).toEqual([
      expect.objectContaining({ engine: "codex", role: "checker", configured_model: "auto?effort=low", resolved_model: "gpt-5.4-mini", selection_source: "router", status: "resolved" }),
    ]);

    // 2. Claude: inline auto routes via objective="auto"+role; repository auto remains warned and skipped.
    const claudeRun = layout();
    const claudeCmd = path.join(claudeRun.dir, "claude");
    fs.writeFileSync(claudeCmd, "#!/bin/sh\nprintf '2.1.328 (Claude Code)\\n'\n", { mode: 0o700 });
    stageInline(claudeRun, "claude", { triage: "---\nname: triage\nmodel: auto\n---\nClassify.\n" });
    const repoClaudeDir = path.join(claudeRun.workspaceDir, ".claude", "agents");
    fs.mkdirSync(repoClaudeDir, { recursive: true });
    const repoClaudeContent = "---\nname: repo-auto\nmodel: auto\n---\nRepo helper.\n";
    prepareMarkdownFixtures(repoClaudeContent);
    fs.writeFileSync(path.join(repoClaudeDir, "repo-auto.md"), repoClaudeContent);
    /** @type {any[]} */
    const claudeBodies = [];
    const claudeOutcome = await applyClaudeSubagentModels({
      reflectData: routerReflect,
      provider: "github",
      workspaceDir: claudeRun.workspaceDir,
      agentsBaseDir: claudeRun.agentsBaseDir,
      claudeCommand: claudeCmd,
      fetchSelectModel: vi.fn(async (_url, init) => {
        claudeBodies.push(JSON.parse(String(init?.body || "{}")));
        return Response.json({
          status: "selected",
          provider: "copilot",
          wire_model: "claude-haiku-5.5",
          endpoint: "/v1/messages",
          effort: "low",
          tier: "lightweight",
          selection_source: "router",
        });
      }),
      env: claudeRun.env,
      logger: claudeRun.logger,
    });
    expect(claudeOutcome.ok).toBe(true);
    expect(claudeBodies).toEqual([expect.objectContaining({ provider: "copilot", objective: "auto", role: "triage" })]);
    expect(claudeRun.logs.some(line => line.includes("repo-auto") && line.includes("automatic"))).toBe(true);

    // 3. Copilot CLI: repository auto agent sends objective="auto" when router is active and omits it when GH_AW_MODEL_ROUTING_DISABLED=1.
    const copilotRun = layout();
    /** @type {any[]} */
    const copilotBodies = [];
    const copilotResolutions = await resolveCopilotSubagentModels({
      agents: [{ name: "repo-helper", model: "auto", declared: false }],
      reflectData: routerReflect,
      cliSession: { args: [], wireApi: "responses" },
      fetchSelectModel: vi.fn(async (_url, init) => {
        copilotBodies.push(JSON.parse(String(init?.body || "{}")));
        return Response.json({
          status: "selected",
          provider: "copilot",
          wire_model: "gpt-5.4-mini",
          endpoint: "/responses",
          effort: "medium",
          tier: "lightweight",
          selection_source: "router",
        });
      }),
      env: { ...copilotRun.env, GH_AW_LLM_PROVIDER: "github", COPILOT_MODEL: "gpt-6.1-sol" },
      logger: copilotRun.logger,
    });
    expect(copilotResolutions).toHaveLength(1);
    expect(copilotBodies).toEqual([expect.objectContaining({ provider: "copilot", objective: "auto", role: "repo-helper" })]);

    copilotBodies.length = 0;
    await resolveCopilotSubagentModels({
      agents: [{ name: "repo-helper", model: "auto", declared: false }],
      reflectData: routerReflect,
      cliSession: { args: [], wireApi: "responses" },
      fetchSelectModel: vi.fn(async (_url, init) => {
        copilotBodies.push(JSON.parse(String(init?.body || "{}")));
        return Response.json({
          status: "selected",
          provider: "copilot",
          wire_model: "gpt-5.4-mini",
          endpoint: "/responses",
          effort: "medium",
          tier: "standard",
          selection_source: "tier_fallback",
        });
      }),
      env: { ...copilotRun.env, GH_AW_LLM_PROVIDER: "github", COPILOT_MODEL: "gpt-6.1-sol", GH_AW_MODEL_ROUTING_DISABLED: "1" },
      logger: copilotRun.logger,
    });
    expect(copilotBodies[0].objective).toBeUndefined();
    expect(copilotBodies[0].role).toBeUndefined();
  });
});

describe("Codex sub-agent endpoint compatibility (purelock run 39601756922)", () => {
  const purelockAgent = () => fs.readFileSync(path.join(runs.purelockAgentsDir, "test-writer.md"), "utf8");
  const codexLayout = () => {
    const run = layout();
    return { ...run, codexHome: path.join(run.dir, "codex-home") };
  };
  // GH_AW_LLM_PROVIDER is `github` for purelock (engine.model-provider: github).
  const apply = (run, options = {}) => applyCodexSubagentModels({ reflectData: runs.purelockReflect(), provider: "github", codexHome: run.codexHome, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger, ...options });
  const roleFiles = run =>
    fs.existsSync(path.join(run.codexHome, "agents"))
      ? fs
          .readdirSync(path.join(run.codexHome, "agents"))
          .filter(name => name.endsWith(".toml"))
          .sort()
      : [];
  const endpointsOf = model =>
    runs
      .purelockReflect()
      .endpoints.flatMap(endpoint => (endpoint.configured ? endpoint.routing_models || [] : []))
      .find(candidate => candidate.model_id === model)?.supported_endpoints;

  it("codex_alias_resolves_among_responses_capable_models", async () => {
    const run = codexLayout();
    stageInline(run, "codex", { "test-writer": purelockAgent() });

    const outcome = await apply(run);

    // The recorded run resolved `large` to claude-sonnet-5.5, which lists only /v1/messages and
    // /chat/completions; for Codex the alias resolves among /responses models instead.
    expect(endpointsOf("claude-sonnet-5.5")).not.toContain("/responses");
    expect(outcome.ok).toBe(true);
    expect(outcome.resolutions).toEqual([{ name: "test-writer", configuredModel: "large", model: "gpt-6.1-sol", status: "resolved" }]);
    expect(endpointsOf("gpt-6.1-sol")).toContain("/responses");
    expect(parseRoleToml(fs.readFileSync(path.join(run.codexHome, "agents", "test-writer.toml"), "utf8")).model).toBe("gpt-6.1-sol");
    expect(run.records()).toEqual([{ engine: "codex", role: "test-writer", configured_model: "large", resolved_model: "gpt-6.1-sol", provider: "copilot", status: "resolved", cause: null }]);
  });

  it("codex_exact_model_without_responses_fails_before_spawn", async () => {
    const run = codexLayout();
    // Fixture mutation: the recorded test-writer with the model the run resolved `large` to.
    stageInline(run, "codex", { "test-writer": purelockAgent().replace("model: large", "model: claude-sonnet-5.5") });

    const outcome = await apply(run);

    expect(outcome.ok).toBe(false);
    expect(outcome.resolutions).toEqual([]);
    expect(run.records()).toEqual([{ engine: "codex", role: "test-writer", configured_model: "claude-sonnet-5.5", resolved_model: null, provider: "copilot", status: "failed", cause: "unsupported_endpoint" }]);
    expect(run.logs).toContainEqual(expect.stringMatching(/codex sub-agent 'test-writer': .*does not list \/responses in its supported_endpoints.*Refusing to start Codex/));
    expect(roleFiles(run)).toEqual([]);
  });

  it("codex_alias_matching_only_models_without_responses_fails_before_spawn", async () => {
    const run = codexLayout();
    // Fixture mutation: `small` (-> mini -> haiku); the catalogue's only match is claude-haiku-5.5.
    stageInline(run, "codex", { "test-writer": purelockAgent().replace("model: large", "model: small") });
    let refreshes = 0;

    const outcome = await apply(run, { refetchReflectData: async () => (refreshes++, runs.purelockReflect()) });

    expect(outcome.ok).toBe(false);
    expect(refreshes).toBe(0);
    expect(run.records()).toEqual([{ engine: "codex", role: "test-writer", configured_model: "small", resolved_model: null, provider: "copilot", status: "failed", cause: "unsupported_endpoint" }]);
    expect(run.logs).toContainEqual(expect.stringContaining("(resolved to 'claude-haiku-5.5') does not list /responses"));
    expect(run.logs.join("\n")).not.toMatch(/The requested model is not supported/);
    expect(roleFiles(run)).toEqual([]);
  });

  it("checks a live exact id before an alias of the same name, also after a refresh", async () => {
    const run = codexLayout();
    // Fixture mutation: a workflow alias named like the live model the run resolved `large` to.
    run.env.GH_AW_MODEL_ALIASES = JSON.stringify({ "claude-sonnet-5.5": ["copilot/gpt-6.1-sol"] });
    stageInline(run, "codex", { "test-writer": purelockAgent().replace("model: large", "model: claude-sonnet-5.5") });
    // The first catalogue failed to list the Copilot models; the refresh lists them.
    const incomplete = runs.purelockReflect();
    incomplete.models_fetch_complete = false;
    incomplete.endpoints.forEach(endpoint => endpoint.configured && (endpoint.models = null));

    for (const options of [{}, { reflectData: incomplete, refetchReflectData: async () => runs.purelockReflect() }]) {
      const outcome = await apply(run, options);

      expect(outcome.ok).toBe(false);
      expect(outcome.resolutions).toEqual([]);
      expect(run.records()).toEqual([{ engine: "codex", role: "test-writer", configured_model: "claude-sonnet-5.5", resolved_model: null, provider: "copilot", status: "failed", cause: "unsupported_endpoint" }]);
      expect(roleFiles(run)).toEqual([]);
    }
  });

  it.each([
    ["incomplete metadata", reflect => reflect],
    ["no routing entry", reflect => (reflect.endpoints.forEach(endpoint => endpoint.routing_models && (endpoint.routing_models = endpoint.routing_models.filter(candidate => candidate.model_id !== "gpt-4o"))), reflect)],
  ])("fails an exact model with %s as unverifiable, not unsupported_endpoint", async (_label, mutate) => {
    const run = codexLayout();
    // Fixture mutation: the recorded test-writer pinned to gpt-4o, whose recorded entry is incomplete.
    stageInline(run, "codex", { "test-writer": purelockAgent().replace("model: large", "model: gpt-4o") });
    let refreshes = 0;

    const outcome = await apply(run, { reflectData: mutate(runs.purelockReflect()), refetchReflectData: async () => (refreshes++, mutate(runs.purelockReflect())) });

    expect(outcome.ok).toBe(false);
    expect(refreshes).toBe(1);
    expect(run.records()).toEqual([{ engine: "codex", role: "test-writer", configured_model: "gpt-4o", resolved_model: null, provider: "copilot", status: "failed", cause: "catalog_unavailable" }]);
    expect(run.logs).toContainEqual(expect.stringMatching(/has no complete endpoint metadata .*cannot be verified that it supports \/responses/));
    expect(run.logs.join("\n")).not.toMatch(/does not list \/responses/);
    expect(roleFiles(run)).toEqual([]);
  });

  it("skips the endpoint metadata check with model-catalog false", async () => {
    const run = codexLayout();
    run.env.GH_AW_MODEL_CATALOG = "false";
    // Fixture mutation: the recorded test-writer pinned to gpt-4o, whose recorded entry is incomplete.
    stageInline(run, "codex", { "test-writer": purelockAgent().replace("model: large", "model: gpt-4o") });
    const reflectData = runs.purelockReflect();
    reflectData.models_fetch_complete = false;
    reflectData.endpoints.forEach(endpoint => (endpoint.models = null));

    const outcome = await apply(run, { reflectData });

    expect(outcome.ok).toBe(true);
    expect(outcome.resolutions).toEqual([{ name: "test-writer", configuredModel: "gpt-4o", model: "gpt-4o", status: "exact" }]);
    expect(roleFiles(run)).toEqual(["test-writer.toml"]);
  });

  it("keeps alias candidates with unknown endpoints and accepts them once a refresh verifies them", async () => {
    const run = codexLayout();
    // Fixture mutation: an alias whose first candidate has incomplete recorded metadata.
    run.env.GH_AW_MODEL_ALIASES = JSON.stringify({ fast: ["copilot/gpt-4o", "copilot/gpt-6.1-sol"] });
    stageInline(run, "codex", { "test-writer": purelockAgent().replace("model: large", "model: fast") });
    const verified = runs.purelockReflect();
    verified.endpoints
      .flatMap(endpoint => endpoint.routing_models || [])
      .forEach(candidate => candidate.model_id === "gpt-4o" && Object.assign(candidate, { candidate_metadata_complete: true, supported_endpoints: ["/chat/completions", "/responses"] }));

    const outcome = await apply(run, { refetchReflectData: async () => verified });

    expect(outcome.ok).toBe(true);
    expect(outcome.resolutions).toEqual([{ name: "test-writer", configuredModel: "fast", model: "gpt-4o", status: "resolved" }]);
    expect(roleFiles(run)).toEqual(["test-writer.toml"]);
  });

  it("keeps an exact /responses model", async () => {
    const run = codexLayout();
    stageInline(run, "codex", { "test-writer": purelockAgent().replace("model: large", "model: copilot/gpt-5.6-terra") });

    const outcome = await apply(run);

    expect(outcome.ok).toBe(true);
    expect(run.records()).toEqual([{ engine: "codex", role: "test-writer", configured_model: "copilot/gpt-5.6-terra", resolved_model: "gpt-5.6-terra", provider: "copilot", status: "exact", cause: null }]);
    expect(roleFiles(run)).toEqual(["test-writer.toml"]);
  });
});

describe("Codex sub-agent endpoint names on native OpenAI (Spec Enforcer run 39771119523)", () => {
  const specAgent = () => fs.readFileSync(path.join(runs.specEnforcerAgentsDir, "readme-spec-extractor.md"), "utf8");
  const codexLayout = () => {
    const run = layout();
    return { ...run, codexHome: path.join(run.dir, "codex-home") };
  };
  const apply = (run, options = {}) => applyCodexSubagentModels({ reflectData: runs.specEnforcerReflect(), provider: "openai", codexHome: run.codexHome, agentsBaseDir: run.agentsBaseDir, env: run.env, logger: run.logger, ...options });
  const entryOf = (reflect, model) => reflect.endpoints.flatMap(endpoint => (endpoint.configured ? endpoint.routing_models || [] : [])).find(candidate => candidate.model_id === model);
  const roleFile = run => path.join(run.codexHome, "agents", "readme-spec-extractor.toml");

  it("codex_small_resolves_when_native_openai_lists_responses_by_name", async () => {
    const run = codexLayout();
    stageInline(run, "codex", { "readme-spec-extractor": specAgent() });

    const outcome = await apply(run);

    // The run refused startup with catalog_unavailable: the recorded entry lists `responses`, not `/responses`.
    expect(entryOf(runs.specEnforcerReflect(), "gpt-5-mini-2025-08-07")).toEqual({ model_id: "gpt-5-mini-2025-08-07", supported_endpoints: ["chat_completions", "responses"], candidate_metadata_complete: false });
    expect(outcome.ok).toBe(true);
    expect(outcome.resolutions).toEqual([{ name: "readme-spec-extractor", configuredModel: "small", model: "gpt-5-mini-2025-08-07", status: "resolved" }]);
    expect(parseRoleToml(fs.readFileSync(roleFile(run), "utf8")).model).toBe("gpt-5-mini-2025-08-07");
    expect(run.records()).toEqual([{ engine: "codex", role: "readme-spec-extractor", configured_model: "small", resolved_model: "gpt-5-mini-2025-08-07", provider: "openai", status: "resolved", cause: null }]);
  });

  it.each([
    ["accepts it when they list responses", null, { resolved_model: "gpt-5.4", status: "exact", cause: null }],
    ["fails it when they list only chat_completions", ["chat_completions"], { resolved_model: null, status: "failed", cause: "unsupported_endpoint" }],
  ])("checks an exact model with complete endpoint names and %s", async (_label, endpoints, expected) => {
    const run = codexLayout();
    // Fixture mutation: the recorded agent pinned to gpt-5.4, whose recorded entry has complete
    // metadata (`chat_completions`, `responses`); the second case also drops `responses`.
    const reflect = runs.specEnforcerReflect();
    expect(entryOf(reflect, "gpt-5.4")).toEqual({ model_id: "gpt-5.4", supported_endpoints: ["chat_completions", "responses"], candidate_metadata_complete: true });
    if (endpoints) entryOf(reflect, "gpt-5.4").supported_endpoints = endpoints;
    stageInline(run, "codex", { "readme-spec-extractor": specAgent().replace("model: small", "model: gpt-5.4") });

    const outcome = await apply(run, { reflectData: reflect });

    expect(outcome.ok).toBe(expected.status !== "failed");
    expect(run.records()).toEqual([{ engine: "codex", role: "readme-spec-extractor", configured_model: "gpt-5.4", provider: "openai", ...expected }]);
    expect(fs.existsSync(roleFile(run))).toBe(expected.status !== "failed");
  });
});

describe("isDetectionPhase", () => {
  it.each([
    ["detection", true],
    [" Detection ", true],
    ["agent", false],
    ["", false],
    [undefined, false],
  ])("%s -> %s", (phase, expected) => {
    expect(isDetectionPhase(phase)).toBe(expected);
  });
});
