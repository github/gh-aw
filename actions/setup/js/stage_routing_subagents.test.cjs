// @ts-check
import { describe, it, expect, afterEach } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
global.core = { info: () => {}, warning: () => {}, error: () => {}, setFailed: () => {} };
const { prepareMarkdownFixtures } = require("../../../scripts/markdown_metadata_test_adapter.cjs");
const { writeInlineSubAgents } = require("./extract_inline_sub_agents.cjs");
const { buildSubagentPromptText, dropUnstagedAuto, stageRoutingSubagents } = require("./stage_routing_subagents.cjs");

function writeAgentFile(filePath, content) {
  prepareMarkdownFixtures(content);
  fs.writeFileSync(filePath, content, "utf8");
}

/** @type {string[]} */
const tempDirs = [];

function makeTempDir(prefix) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  tempDirs.push(dir);
  return dir;
}

afterEach(() => {
  while (tempDirs.length > 0) {
    const dir = tempDirs.pop();
    if (dir) fs.rmSync(dir, { recursive: true, force: true });
  }
});

describe("stageRoutingSubagents", () => {
  it("stages only routed inline sub-agents with provider binding and prompt text", () => {
    const root = makeTempDir("stage-routing-subagents-");
    const srcDir = path.join(root, "src");
    fs.mkdirSync(srcDir, { recursive: true });

    writeAgentFile(path.join(srcDir, "triage.agent.md"), "---\nname: triage\ndescription: triage\nmodel: router/economy\n---\nClassify the failure quickly.\n");
    writeAgentFile(path.join(srcDir, "reviewer.agent.md"), "---\nname: reviewer\ndescription: Reviews pull requests\nmodel: router\n---\nInspect the diff carefully.\n");
    writeAgentFile(path.join(srcDir, "pinned.agent.md"), "---\nname: pinned\nmodel: claude-haiku-4.5\n---\nPinned child.\n");
    writeAgentFile(path.join(srcDir, "auto.agent.md"), "---\nname: auto\nmodel: auto\n---\nAuto child.\n");

    const outputFile = path.join(root, "private", "awf-routing-subagents.json");
    const staged = stageRoutingSubagents({
      srcDir,
      ext: ".agent.md",
      outputFile,
      provider: "copilot",
      engineId: "copilot",
    });

    expect(Object.keys(staged).sort()).toEqual(["reviewer", "triage"]);
    expect(staged.triage).toEqual({
      provider: "copilot",
      conversation: [{ role: "user", parts: [{ text: "Classify the failure quickly." }] }],
    });
    expect(staged.reviewer).toEqual({
      provider: "copilot",
      conversation: [{ role: "user", parts: [{ text: "Reviews pull requests\n\nInspect the diff carefully." }] }],
    });

    const onDisk = JSON.parse(fs.readFileSync(outputFile, "utf8"));
    expect(onDisk).toEqual(staged);
    if (process.platform !== "win32") {
      expect(fs.statSync(outputFile).mode & 0o777).toBe(0o600);
    }
  });

  it("uses filename stem for codex roles even when frontmatter name differs", () => {
    const root = makeTempDir("stage-routing-codex-");
    const srcDir = path.join(root, "src");
    fs.mkdirSync(srcDir, { recursive: true });
    writeAgentFile(path.join(srcDir, "checker.md"), "---\nname: display-name\ndescription: Verifies output\nmodel: router/balanced\n---\nCheck outputs.\n");

    const outputFile = path.join(root, "awf-routing-subagents.json");
    const staged = stageRoutingSubagents({
      srcDir,
      ext: ".md",
      outputFile,
      provider: "openai",
      engineId: "codex",
    });

    expect(Object.keys(staged)).toEqual(["checker"]);
    expect(staged.checker.provider).toBe("openai");
    expect(staged.checker.conversation[0].parts[0].text).toBe("Verifies output\n\nCheck outputs.");
  });

  it("rejects reserved main, invalid router values, unsupported provider, empty prompt, and >16 roles", () => {
    const root = makeTempDir("stage-routing-errors-");
    const outputFile = path.join(root, "out.json");

    const writeSingle = (dirName, fileName, content) => {
      const dir = path.join(root, dirName);
      fs.mkdirSync(dir, { recursive: true });
      writeAgentFile(path.join(dir, fileName), content);
      return dir;
    };

    const mainDir = writeSingle("main", "main.md", "---\nmodel: router/economy\n---\nWork.\n");
    expect(() => stageRoutingSubagents({ srcDir: mainDir, ext: ".md", outputFile, provider: "copilot", engineId: "claude" })).toThrow(/Invalid routed sub-agent role name/);

    const invalidRouterDir = writeSingle("bad-router", "helper.md", "---\nmodel: router/economy?effort=high\n---\nWork.\n");
    expect(() => stageRoutingSubagents({ srcDir: invalidRouterDir, ext: ".md", outputFile, provider: "copilot", engineId: "claude" })).toThrow(/invalid router value/);

    const emptyDir = writeSingle("empty", "helper.md", "---\nmodel: router\n---\n");
    expect(() => stageRoutingSubagents({ srcDir: emptyDir, ext: ".md", outputFile, provider: "copilot", engineId: "claude" })).toThrow(/no description or instructions/);

    const okDir = writeSingle("ok", "helper.md", "---\nmodel: router/robust\n---\nWork.\n");
    expect(() => stageRoutingSubagents({ srcDir: okDir, ext: ".md", outputFile, provider: "google", engineId: "pi" })).toThrow(/Unsupported routed sub-agent provider/);

    const manyDir = path.join(root, "many");
    fs.mkdirSync(manyDir, { recursive: true });
    const repeatedContent = "---\nmodel: router/economy\n---\nWork.\n";
    prepareMarkdownFixtures(repeatedContent);
    for (let i = 0; i < 17; i++) {
      fs.writeFileSync(path.join(manyDir, `agent-${i}.md`), repeatedContent, "utf8");
    }
    expect(() => stageRoutingSubagents({ srcDir: manyDir, ext: ".md", outputFile, provider: "copilot", engineId: "claude" })).toThrow(/Too many routed inline sub-agents/);
  });

  it("buildSubagentPromptText handles description-only and body-only inputs", () => {
    expect(buildSubagentPromptText("triage", "triage", "Classify.")).toBe("Classify.");
    expect(buildSubagentPromptText("triage", "Classifies issues", "")).toBe("Classifies issues");
    expect(buildSubagentPromptText("triage", "", "")).toBe("");
  });

  it("stages real instructions after activation writeInlineSubAgents identity normalization", () => {
    const root = makeTempDir("stage-routing-activation-");
    const workspace = path.join(root, "workspace");
    const agentsBase = path.join(root, "gh-aw");
    fs.mkdirSync(workspace, { recursive: true });
    const markdown = ["# Main", "Do work.", "", "## agent: `review`", "---", "name: reviewer", "description: Reviews PRs", "model: router/economy", "---", "Inspect the diff for bugs."].join("\n");
    prepareMarkdownFixtures(markdown);
    writeInlineSubAgents(markdown, workspace, agentsBase, "copilot");

    const outputFile = path.join(root, "awf-routing-subagents.json");
    const staged = stageRoutingSubagents({
      srcDir: path.join(agentsBase, ".github", "agents"),
      ext: ".agent.md",
      outputFile,
      provider: "copilot",
      engineId: "copilot",
    });

    expect(staged).toEqual({
      reviewer: {
        provider: "copilot",
        conversation: [{ role: "user", parts: [{ text: "Inspect the diff for bugs." }] }],
      },
    });
  });

  it("stages compiler-admitted auto stems only when they remain eligible", () => {
    const root = makeTempDir("stage-routing-auto-");
    const srcDir = path.join(root, "src");
    fs.mkdirSync(srcDir, { recursive: true });

    writeAgentFile(path.join(srcDir, "triage.agent.md"), "---\nname: triage\nmodel: router/economy\n---\nClassify failures.\n");
    writeAgentFile(path.join(srcDir, "helper.agent.md"), "---\nname: helper\ndescription: Helper\nmodel: auto\n---\nSummarize diffs.\n");
    writeAgentFile(path.join(srcDir, "scoped.agent.md"), "---\nname: scoped\nmodel: copilot/auto?effort=high\n---\nInspect deeply.\n");
    writeAgentFile(path.join(srcDir, "wrong-provider.agent.md"), "---\nname: wrong-provider\nmodel: openai/auto\n---\nShould skip.\n");
    writeAgentFile(path.join(srcDir, "empty-body.agent.md"), "---\nname: empty-body\ndescription: No body\nmodel: auto\n---\n");
    writeAgentFile(path.join(srcDir, "bad-role.agent.md"), "---\nname: _bad\nmodel: auto\n---\nBad role.\n");
    writeAgentFile(path.join(srcDir, "pinned.agent.md"), "---\nname: pinned\nmodel: claude-haiku-4.5\n---\nPinned.\n");

    const outputFile = path.join(root, "awf-routing-subagents.json");
    const staged = stageRoutingSubagents({
      srcDir,
      ext: ".agent.md",
      outputFile,
      provider: "copilot",
      engineId: "copilot",
      autoStems: ["helper", "scoped", "wrong-provider", "empty-body", "bad-role", "pinned"],
    });

    expect(Object.keys(staged).sort()).toEqual(["helper", "scoped", "triage"]);
    expect(staged.helper).toEqual({
      provider: "copilot",
      conversation: [{ role: "user", parts: [{ text: "Helper\n\nSummarize diffs." }] }],
    });
    expect(staged.scoped).toEqual({
      provider: "copilot",
      conversation: [{ role: "user", parts: [{ text: "Inspect deeply." }] }],
    });
  });

  it("passes only admitted, successfully staged size bindings to launch", () => {
    const root = makeTempDir("stage-routing-sizes-");
    const githubEnv = path.join(root, "env");
    writeAgentFile(path.join(root, "helper.agent.md"), "---\nname: reviewer\nmodel: medium\n---\nReview.");
    writeAgentFile(path.join(root, "shadowed.agent.md"), "---\nmodel: large\n---\nCheck.");
    writeAgentFile(path.join(root, "large.agent.md"), `---\nmodel: small\n---\n${"x".repeat(1_048_576)}`);
    writeAgentFile(path.join(root, "explicit.agent.md"), "---\nmodel: router\n---\nCheck.");
    const staged = stageRoutingSubagents({ srcDir: root, outputFile: path.join(root, "out.json"), provider: "copilot", autoStems: ["helper", "large"], githubEnv });
    expect(Object.keys(staged)).toEqual(["explicit", "reviewer"]);
    expect(fs.readFileSync(githubEnv, "utf8")).toBe("GH_AW_ROUTED_SIZE_ALIASES=reviewer=medium\n");
  });

  it("prioritizes explicit router roles and caps auto roles by filename stem", () => {
    const root = makeTempDir("stage-routing-cap-");
    const srcDir = path.join(root, "src");
    fs.mkdirSync(srcDir, { recursive: true });

    const autoContent = "---\nmodel: auto\n---\nAuto task.\n";
    writeAgentFile(path.join(srcDir, "a-1.agent.md"), "---\nmodel: small\n---\nSize task.\n");
    const routerContent = "---\nmodel: router/economy\n---\nRouter task.\n";
    prepareMarkdownFixtures(autoContent);
    prepareMarkdownFixtures(routerContent);
    const autoStems = [];
    for (let i = 0; i < 14; i++) {
      const stem = `a-auto-${String(i).padStart(2, "0")}`;
      autoStems.push(stem);
      fs.writeFileSync(path.join(srcDir, `${stem}.agent.md`), autoContent, "utf8");
    }
    fs.writeFileSync(path.join(srcDir, "a-experiment.agent.md"), autoContent, "utf8");
    fs.writeFileSync(path.join(srcDir, "helper-2.agent.md"), autoContent, "utf8");
    fs.writeFileSync(path.join(srcDir, "helper.agent.md"), autoContent, "utf8");
    fs.writeFileSync(path.join(srcDir, "z-explicit.agent.md"), routerContent, "utf8");

    const outputFile = path.join(root, "awf-routing-subagents.json");
    const staged = stageRoutingSubagents({
      srcDir,
      outputFile,
      provider: "openai",
      engineId: "codex",
      autoStems: [...autoStems, "helper-2", "helper", "a-1"],
    });

    expect(Object.keys(staged)).toHaveLength(16);
    expect(staged["z-explicit"]).toBeDefined();
    expect(staged["a-1"]).toBeUndefined();
    expect(staged.helper).toBeDefined();
    expect(staged["helper-2"]).toBeUndefined();
    expect(staged["a-experiment"]).toBeUndefined();
  });

  it.each([0, 524_288])("skips an unstaggable automatic prompt without losing explicit roles (length %i)", length => {
    const root = makeTempDir("stage-routing-fallback-");
    writeAgentFile(path.join(root, "helper.agent.md"), `---\nmodel: auto\n---\n${"\u00e9".repeat(length)}`);
    const outputFile = path.join(root, "out.json");
    const options = { srcDir: root, outputFile, provider: "openai", engineId: "codex", autoStems: ["helper"] };

    expect(Object.keys(stageRoutingSubagents(options))).toEqual([]);
    expect(fs.existsSync(outputFile)).toBe(false);
    writeAgentFile(path.join(root, "explicit.agent.md"), "---\nmodel: router\n---\nExplicit prompt.");
    expect(Object.keys(stageRoutingSubagents(options))).toEqual(["explicit"]);
  });

  it.each([false, true])("rolls back unstaged auto without disabling a routed main agent (main=%s)", routedMain => {
    const root = makeTempDir("stage-routing-config-");
    const configPath = path.join(root, "awf-config.json");
    const mainTask = routedMain ? { task: { conversationFile: "main.json" } } : {};
    fs.writeFileSync(
      configPath,
      JSON.stringify({
        apiProxy: { enabled: true, routing: { ...mainTask, subagentsFile: "subagents.json" } },
        experimental: { modelRouting: true },
        container: { images: { agent: "agent-image", router: "router-image" } },
      })
    );
    dropUnstagedAuto(configPath);
    expect(JSON.parse(fs.readFileSync(configPath, "utf8"))).toEqual(
      routedMain
        ? { apiProxy: { enabled: true, routing: mainTask }, experimental: { modelRouting: true }, container: { images: { agent: "agent-image", router: "router-image" } } }
        : { apiProxy: { enabled: true }, container: { images: { agent: "agent-image" } } }
    );
  });
});
