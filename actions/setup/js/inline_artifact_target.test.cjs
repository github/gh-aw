import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const { inlineArtifactTarget } = await import("./inline_artifact_target.cjs");
const { writeInlineSubAgents } = await import("./extract_inline_sub_agents.cjs");
const { writeInlineSkills } = await import("./extract_inline_skills.cjs");
const { claudeBareCapabilities } = await import("./claude_runtime.cjs");
const { prepareMarkdownFixtures } = await import("../../../scripts/markdown_metadata_test_adapter.cjs");
const { installMarkdownMetadata } = require("./markdown_metadata.cjs");
let dir;

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "inline-target-"));
  installMarkdownMetadata({ version: 2, records: [] });
  vi.stubGlobal("core", { info: vi.fn(), warning: vi.fn() });
});
afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  fs.rmSync(dir, { recursive: true, force: true });
});

describe("compiler-owned inline artifact targets", () => {
  it("stages pi agents and skills where activation uploads them", () => {
    const content = "Main.\n## agent: `reader`\n---\ndescription: Reads files\n---\nRead.";
    prepareMarkdownFixtures(content);
    writeInlineSubAgents(content, dir, dir, "pi");
    writeInlineSkills("Main.\n## skill: `report`\n---\ndescription: Reports facts\n---\nReport.", dir, dir, "pi");
    expect(fs.existsSync(path.join(dir, ".pi/agents/reader.md"))).toBe(true);
    const agent = fs.readFileSync(path.join(dir, ".pi/agents/reader.md"), "utf8");
    expect(agent).toBe("---\ndescription: Reads files\n---\nRead.\n");
    expect(fs.existsSync(path.join(dir, ".pi/skills/report/SKILL.md"))).toBe(true);
  });

  it("exposes a staged inline skill at the bare Claude plugin's discovery path", () => {
    vi.stubEnv("GH_AW_SKILL_DIR", ".claude/skills");
    vi.stubEnv("GH_AW_SKILL_EXT", "/SKILL.md");
    writeInlineSkills("## skill: `report`\nReport.", dir, dir, "claude");
    const { args, pluginDir } = claudeBareCapabilities(["--bare"], path.join(dir, ".claude"), dir);
    expect(args).toEqual(["--bare", "--plugin-dir", pluginDir]);
    const skill = fs.readFileSync(path.join(pluginDir, "skills/report/SKILL.md"), "utf8");
    expect(skill).toBe('---\n{"name":"report","description":"Workflow instructions for report."}\n---\nReport.\n');
  });

  it("honors compiler paths even for engines unknown to JavaScript", () => {
    vi.stubEnv("GH_AW_SUB_AGENT_DIR", ".custom/agents");
    vi.stubEnv("GH_AW_SUB_AGENT_EXT", ".md");
    vi.stubEnv("GH_AW_SKILL_DIR", ".custom/skills");
    vi.stubEnv("GH_AW_SKILL_EXT", "/SKILL.md");
    writeInlineSubAgents("## agent: `reader`\nRead.", dir, dir, "custom");
    writeInlineSkills("## skill: `report`\nReport.", dir, dir, "custom");
    expect(fs.existsSync(path.join(dir, ".custom/agents/reader.md"))).toBe(true);
    expect(fs.existsSync(path.join(dir, ".custom/skills/report/SKILL.md"))).toBe(true);
  });

  it.each(["../outside", "/absolute", ".pi/../outside", ".", ".pi//agents", ""])("rejects unsafe target %s", target => {
    vi.stubEnv("GH_AW_SUB_AGENT_DIR", target);
    vi.stubEnv("GH_AW_SUB_AGENT_EXT", ".md");
    expect(() => inlineArtifactTarget("SUB_AGENT", { dir: ".github/agents", ext: ".agent.md" })).toThrow();
  });

  it("requires a valid extension when a target is supplied", () => {
    vi.stubEnv("GH_AW_SUB_AGENT_DIR", ".pi/agents");
    expect(() => inlineArtifactTarget("SUB_AGENT", { dir: ".github/agents", ext: ".agent.md" })).toThrow();
  });
});
