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
const { buildSubagentPromptText, stageRoutingSubagents } = require("./stage_routing_subagents.cjs");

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
});
