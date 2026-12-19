import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";

const { inventoryDirectory, detectSkillConflicts, main } = createRequire(import.meta.url)("./skill_inventory.cjs");
const { writeBundle } = createRequire(import.meta.url)("./system_prompt_skills.cjs");
const { renderSystemPrompt } = createRequire(import.meta.url)("./system_prompt.cjs");
const { main: resolveSkills } = createRequire(import.meta.url)("./resolve_skills.cjs");

describe("skill inventory", () => {
  let root;
  let oldWorkspace;
  let oldSkillDir;
  let oldCore;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-skills-"));
    oldWorkspace = process.env.GITHUB_WORKSPACE;
    oldSkillDir = process.env.GH_AW_SKILL_DIR;
    oldCore = global.core;
    global.core = { warning: vi.fn(), info: vi.fn() };
  });
  afterEach(() => {
    vi.unstubAllEnvs();
    if (oldWorkspace === undefined) delete process.env.GITHUB_WORKSPACE;
    else process.env.GITHUB_WORKSPACE = oldWorkspace;
    if (oldSkillDir === undefined) delete process.env.GH_AW_SKILL_DIR;
    else process.env.GH_AW_SKILL_DIR = oldSkillDir;
    global.core = oldCore;
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("rejects missing or invalid assignments even inside an otherwise true condition", () => {
    global.core.setOutput = vi.fn();
    const comparison = { op: "!=", experiment: "review", variant: "control" };
    vi.stubEnv("GH_AW_SKILL_CONDITIONS", JSON.stringify({ conditions: { 1: { op: "||", args: [{ op: "true" }, comparison] } }, variants: { review: ["control", "treatment"] } }));
    for (const assignment of ["", "{}", '{"review":"invalid"}', '{"review":false}']) {
      vi.stubEnv("GH_AW_SKILL_ASSIGNMENTS", assignment);
      expect(resolveSkills).toThrow(/skills\[0\].enabled.*assignment for experiments.review/);
    }
    vi.stubEnv("GH_AW_SKILL_ASSIGNMENTS", "{");
    expect(resolveSkills).toThrow(/invalid experiment assignment JSON/);
    expect(global.core.setOutput).not.toHaveBeenCalled();
  });

  it("resolves literal boolean gates without any experiment", () => {
    global.core.setOutput = vi.fn();
    vi.stubEnv("GH_AW_SKILL_CONDITIONS", JSON.stringify({ conditions: { 1: { op: "false" }, 2: { op: "true" } } }));
    resolveSkills();
    expect(global.core.setOutput).toHaveBeenCalledWith("skill_1", "false");
    expect(global.core.setOutput).toHaveBeenCalledWith("skill_2", "true");
  });

  it("preserves inventory without inventing decisions when the resolver produced no output", () => {
    process.env.GH_AW_SKILL_DIR = ".claude/skills";
    vi.stubEnv("GITHUB_WORKSPACE", root);
    vi.stubEnv("GH_AW_SKILL_DECISIONS", "");
    const staged = path.join(root, ".claude/skills/review");
    fs.mkdirSync(staged, { recursive: true });
    fs.writeFileSync(path.join(staged, "SKILL.md"), "# review");
    fs.writeFileSync(path.join(root, "aw_info.json"), JSON.stringify({ skills: ["skills/review"] }));
    const inventoryPath = path.join(root, "inventory.json");
    main({ stagedRoot: root, inventoryPath, historyPath: path.join(root, "history.json") });
    const evidence = JSON.parse(fs.readFileSync(inventoryPath, "utf8"));
    expect(evidence.skills).toHaveLength(1);
    expect(evidence.conflicts).toEqual([]);
    expect(evidence).not.toHaveProperty("declarations");
    vi.stubEnv("GH_AW_SKILL_DECISIONS", undefined);
    main({ stagedRoot: root, inventoryPath, historyPath: path.join(root, "history.json") });
    expect(JSON.parse(fs.readFileSync(inventoryPath, "utf8")).declarations).toEqual([{ skill: "skills/review", enabled: true, names: [] }]);
  });

  it("includes verified AW system skills without disclosing their bodies", () => {
    const handoff = path.join(fs.realpathSync(root), "system-prompt-handoff");
    const rendered = renderSystemPrompt({}, {}, { mode: "lazy", promptsDir: path.join(__dirname, "../md") });
    const digest = writeBundle(handoff, rendered);
    const inventoryPath = path.join(root, "inventory.json");
    const historyPath = path.join(root, "skill_install_history.json");
    const options = { stagedRoot: fs.realpathSync(root), inventoryPath, historyPath };
    process.env.GH_AW_SKILL_DIR = ".pi/skills";
    vi.stubEnv("GITHUB_WORKSPACE", root);
    vi.stubEnv("GH_AW_SYSTEM_PROMPT_MODE", "lazy");
    vi.stubEnv("GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256", digest);
    main(options);
    const { skills } = JSON.parse(fs.readFileSync(inventoryPath, "utf8"));
    expect(skills).toContainEqual({ name: "aw-xpia", source: "aw-system/aw-xpia", scope: "engine", digest: expect.stringMatching(/^sha256:[a-f0-9]{64}$/) });
    expect(skills).toHaveLength(rendered.skills.length);
    vi.stubEnv("GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256", "0".repeat(64));
    expect(() => main(options)).toThrow("does not match activation");
  });

  it("records stable names, sources, scopes and digests without descriptions or content", () => {
    const dir = path.join(root, "skills");
    fs.mkdirSync(path.join(dir, "review"), { recursive: true });
    fs.writeFileSync(path.join(dir, "review", "SKILL.md"), "---\ndescription: Review changes\n---\nSECRET_CONTENT\n");
    const skills = inventoryDirectory(dir, "repository", "skills");
    expect(skills).toEqual([{ name: "review", source: "skills/review", scope: "repository", digest: expect.stringMatching(/^sha256:[0-9a-f]{64}$/) }]);
    expect(JSON.stringify(skills)).not.toContain("Review changes");
    expect(JSON.stringify(skills)).not.toContain("SECRET_CONTENT");
    expect(inventoryDirectory(dir, "repository", "skills")).toEqual(skills);
  });

  it("does not interpret skill frontmatter or require compiler metadata", () => {
    const dir = path.join(root, "skills");
    fs.mkdirSync(path.join(dir, "quoted"), { recursive: true });
    fs.mkdirSync(path.join(dir, "folded"), { recursive: true });
    fs.mkdirSync(path.join(dir, "numeric"), { recursive: true });
    fs.writeFileSync(path.join(dir, "quoted", "SKILL.md"), '---\ndescription: "Review user\'s code"\n---\n');
    fs.writeFileSync(path.join(dir, "folded", "SKILL.md"), "---\ndescription: >\n  Review user's code\n  across files\n---\n");
    fs.writeFileSync(path.join(dir, "numeric", "SKILL.md"), "---\ndescription: [invalid YAML\n---\n");
    expect(inventoryDirectory(dir, "repository", "skills")).toEqual([
      { name: "folded", source: "skills/folded", scope: "repository", digest: expect.any(String) },
      { name: "numeric", source: "skills/numeric", scope: "repository", digest: expect.any(String) },
      { name: "quoted", source: "skills/quoted", scope: "repository", digest: expect.any(String) },
    ]);
  });

  it("reports exact-name and cross-scope collisions without treating similar names as conflicts", () => {
    const entries = [
      { name: "review", source: "skills/review", scope: "repository", digest: "a" },
      { name: "review", source: "staged/.claude/skills/review", scope: "engine", digest: "b" },
      { name: "review-security", source: "skills/review-security", scope: "repository", digest: "c" },
    ];
    expect(detectSkillConflicts(entries)).toEqual([{ name: "review", kind: "scope_collision", sources: ["skills/review", "staged/.claude/skills/review"] }]);
    expect(detectSkillConflicts([entries[0], { ...entries[0], source: "other/review" }])).toEqual([]);
  });

  it("writes activation evidence and warns for conflicting scopes", () => {
    process.env.GITHUB_WORKSPACE = root;
    process.env.GH_AW_SKILL_DIR = ".claude/skills";
    const repo = path.join(root, ".github/skills/review");
    const staged = path.join(root, ".claude/skills/review");
    const inventoryPath = path.join(root, "evidence/skill_inventory.json");
    fs.mkdirSync(repo, { recursive: true });
    fs.mkdirSync(staged, { recursive: true });
    fs.writeFileSync(path.join(repo, "SKILL.md"), "# repo");
    fs.writeFileSync(path.join(staged, "SKILL.md"), "# staged");
    try {
      main({ stagedRoot: root, inventoryPath });
      const evidence = JSON.parse(fs.readFileSync(inventoryPath, "utf8"));
      expect(evidence.skills).toHaveLength(2);
      expect(evidence.conflicts).toMatchObject([{ name: "review", kind: "scope_collision" }]);
      expect(global.core.warning).toHaveBeenCalledTimes(1);
    } finally {
      fs.rmSync(staged, { recursive: true, force: true });
    }
  });

  it("reports overwritten installations with the same name and different digests", () => {
    process.env.GITHUB_WORKSPACE = root;
    process.env.GH_AW_SKILL_DIR = ".claude/skills";
    const historyPath = path.join(root, "skill_install_history.json");
    const inventoryPath = path.join(root, "skill_inventory.json");
    fs.writeFileSync(
      historyPath,
      JSON.stringify([
        { name: "review", source: "frontmatter-1", digest: "sha256:first" },
        { name: "review", source: "frontmatter-2", digest: "sha256:second" },
      ])
    );
    main({ stagedRoot: root, inventoryPath, historyPath });
    const evidence = JSON.parse(fs.readFileSync(inventoryPath, "utf8"));
    expect(evidence.conflicts).toContainEqual({ name: "review", kind: "name_collision", sources: ["frontmatter-1", "frontmatter-2"] });
  });

  it("attributes unchanged successful installation receipts to declarations only when staged digests match", () => {
    process.env.GITHUB_WORKSPACE = root;
    process.env.GH_AW_SKILL_DIR = ".claude/skills";
    const staged = path.join(root, ".claude/skills/review");
    fs.mkdirSync(staged, { recursive: true });
    fs.writeFileSync(path.join(staged, "SKILL.md"), "# review");
    const digest = `sha256:${crypto.createHash("sha256").update("# review").digest("hex")}`;
    const historyPath = path.join(root, "skill_install_history.json");
    const inventoryPath = path.join(root, "skill_inventory.json");
    fs.writeFileSync(
      historyPath,
      JSON.stringify([
        { name: "review", source: "frontmatter-1", digest },
        { name: "review", source: "frontmatter-2", digest },
        { name: "review", source: "frontmatter-3", digest: "sha256:stale" },
      ])
    );
    fs.writeFileSync(path.join(root, "aw_info.json"), JSON.stringify({ skills: ["owner/skills/review@one", "owner/skills/review@two", "owner/skills/review@three"] }));

    main({ stagedRoot: root, inventoryPath, historyPath });

    const evidence = JSON.parse(fs.readFileSync(inventoryPath, "utf8"));
    expect(evidence.declarations).toEqual([
      { skill: "owner/skills/review@one", enabled: true, names: ["review"] },
      { skill: "owner/skills/review@two", enabled: true, names: ["review"] },
      { skill: "owner/skills/review@three", enabled: true, names: [] },
    ]);
  });

  it("merges overwrite-history sources with current repository collision sources", () => {
    process.env.GITHUB_WORKSPACE = root;
    process.env.GH_AW_SKILL_DIR = ".claude/skills";
    const inventoryPath = path.join(root, "skill_inventory.json");
    const historyPath = path.join(root, "skill_install_history.json");
    for (const [directory, content] of [
      ["skills", "first"],
      [".github/skills", "second"],
    ]) {
      const skill = path.join(root, directory, "review");
      fs.mkdirSync(skill, { recursive: true });
      fs.writeFileSync(path.join(skill, "SKILL.md"), content);
    }
    fs.writeFileSync(
      historyPath,
      JSON.stringify([
        { name: "review", source: "frontmatter-1", digest: "sha256:first" },
        { name: "review", source: "frontmatter-2", digest: "sha256:second" },
      ])
    );
    main({ stagedRoot: root, inventoryPath, historyPath });
    const evidence = JSON.parse(fs.readFileSync(inventoryPath, "utf8"));
    expect(evidence.conflicts).toEqual([
      {
        name: "review",
        kind: "name_collision",
        sources: [".github/skills/review", "frontmatter-1", "frontmatter-2", "skills/review"],
      },
    ]);
  });
});
