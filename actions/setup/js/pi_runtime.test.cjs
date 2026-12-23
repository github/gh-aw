import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const { parsePiConfig, preparePiRuntime, nativePiProvider, resolvePiExecutable, resolvePiPackageFile, resolvePiModelWithoutAWF, verifyPiVersion } = await import("./pi_runtime.cjs");
const { INLINE_SKILL_MANIFEST, installWorkflowSkills, readWorkflowSkillArgs } = await import("./pi_workflow_skills.cjs");
let dir;

beforeEach(() => {
  dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "pi-runtime-")));
  vi.stubEnv("PI_CODING_AGENT_DIR", path.join(dir, "agent"));
  vi.stubEnv("RUNNER_TEMP", dir);
  vi.stubEnv("GH_AW_PI_STAGING_DIR", path.join(dir, "staging"));
  vi.stubEnv("GH_AW_PI_COMMAND", path.join(dir, "pi"));
  vi.stubEnv("PATH", `${dir}${path.delimiter}${process.env.PATH || ""}`);
  fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nprintf '1.3.0\\n'\n", { mode: 0o700 });
});
afterEach(() => {
  vi.unstubAllEnvs();
  fs.rmSync(dir, { recursive: true, force: true });
});

describe("Pi runtime configuration", () => {
  it("copies activation-staged agents and skills into the managed user scope", () => {
    fs.mkdirSync(path.join(dir, "staging/agents"), { recursive: true });
    fs.mkdirSync(path.join(dir, "staging/skills/report"), { recursive: true });
    fs.writeFileSync(path.join(dir, "staging/agents/reader.md"), "Agent.");
    fs.writeFileSync(path.join(dir, "staging/skills/report/SKILL.md"), "Skill.");
    preparePiRuntime({});
    expect(fs.readFileSync(path.join(dir, "agent/agents/reader.md"), "utf8")).toBe("Agent.");
    expect(fs.readFileSync(path.join(dir, "agent/skills/report/SKILL.md"), "utf8")).toBe("Skill.");
  });
  describe("bare workflow inline skills", () => {
    const hint = "Use the `reporting` skill when producing a report, issue, or PR comment.";
    const reporting = `${hint}\n\n## skill: \`reporting\`\n---\ndescription: Report formatting\n---\n\nUse ### headers.\n\n## end skill: \`reporting\`\n`;
    const reportingPath = () => path.join(dir, "agent/skills/reporting/SKILL.md");

    /** Runs the activation pipeline (runtime imports, then inline-skill extraction) into the staging artifact. */
    async function activate(content, engine = "pi") {
      vi.stubGlobal("core", { info: () => {}, warning: () => {}, error: () => {}, debug: () => {} });
      const { processRuntimeImports } = require("./runtime_import.cjs");
      const { writeInlineSkills } = require("./extract_inline_skills.cjs");
      const workspace = path.join(dir, "workspace");
      const shared = path.join(workspace, ".github/workflows/shared");
      fs.mkdirSync(shared, { recursive: true });
      fs.writeFileSync(path.join(shared, "reporting.md"), reporting);
      fs.writeFileSync(path.join(shared, "wrapper.md"), "{{#runtime-import .github/workflows/shared/reporting.md}}\n");
      // Ambient repository skill: must never be loaded in bare mode.
      fs.mkdirSync(path.join(workspace, ".pi/skills/ambient-helper"), { recursive: true });
      fs.writeFileSync(path.join(workspace, ".pi/skills/ambient-helper/SKILL.md"), "Ambient.");
      const expanded = await processRuntimeImports(content, workspace);
      const prompt = writeInlineSkills(expanded, workspace, path.join(dir, "activation"), engine);
      vi.unstubAllGlobals();
      vi.stubEnv("GH_AW_PI_STAGING_DIR", path.join(dir, "activation/.pi"));
      return prompt;
    }

    it.each([
      ["directly declared", reporting],
      ["body-level runtime import", "# Task\n\n{{#runtime-import .github/workflows/shared/reporting.md}}\n\nSay hello.\n"],
      ["runtime import nested in an import", "# Task\n\n{{#runtime-import .github/workflows/shared/wrapper.md}}\n\nSay hello.\n"],
    ])("loads exactly the skills activation extracted (%s)", async (_name, content) => {
      const prompt = await activate(content);
      expect(prompt).toContain(hint);
      expect(prompt).not.toContain("## skill:");
      vi.stubEnv("GH_AW_PI_BARE", "true");
      const { skillPaths } = preparePiRuntime({});
      expect(skillPaths).toEqual([reportingPath()]);
      expect(fs.readFileSync(reportingPath(), "utf8")).toContain("Use ### headers.");
      expect(fs.readFileSync(path.join(dir, "agent/workflow-skill-args"), "utf8")).toBe(`--skill\n${reportingPath()}\n`);
      expect(readWorkflowSkillArgs()).toEqual(["--skill", reportingPath()]);
      expect(fs.existsSync(path.join(dir, "agent/skills", INLINE_SKILL_MANIFEST))).toBe(false);
    });

    it("ignores staged skills activation did not extract and ambient repository skills", async () => {
      await activate(reporting);
      fs.mkdirSync(path.join(dir, "activation/.pi/skills/installed"), { recursive: true });
      fs.writeFileSync(path.join(dir, "activation/.pi/skills/installed/SKILL.md"), "Other.");
      vi.stubEnv("GH_AW_PI_BARE", "true");
      const { skillPaths } = preparePiRuntime({});
      expect(skillPaths).toEqual([reportingPath()]);
      expect(fs.readFileSync(path.join(dir, "agent/workflow-skill-args"), "utf8")).not.toMatch(/installed|ambient/);
    });

    it.each(["pi-bare-awf-docker", "pi-native-skills-awf-docker"])("verifies lazy main and child skills in %s", async isolation => {
      const { renderSystemPrompt } = require("./system_prompt.cjs");
      const { FILE_RUNTIME_DIR, PI_NATIVE_SKILLS_ISOLATION, writeBundle } = require("./system_prompt_skills.cjs");
      const { subagentArgs } = require("./pi_subagent_extension.cjs");
      const fileRoutes = isolation === PI_NATIVE_SKILLS_ISOLATION;
      await activate(reporting);
      // The trusted mount cannot live under /tmp, where os.tmpdir() points on Linux CI.
      const runnerTemp = fs.realpathSync(fs.mkdtempSync(path.join(__dirname, ".pi-runner-")));
      onTestFinished(() => fs.rmSync(runnerTemp, { recursive: true, force: true }));
      const bindPoint = path.join(runnerTemp, "gh-aw");
      const bundle = path.join(bindPoint, "trusted-system-prompt");
      const promptDir = path.join(dir, "prompts");
      const rendered = renderSystemPrompt({}, {}, { mode: "lazy", promptsDir: path.join(__dirname, "../md"), skillRoot: fileRoutes ? `${FILE_RUNTIME_DIR}/skills` : undefined });
      fs.mkdirSync(bindPoint);
      fs.mkdirSync(promptDir);
      fs.writeFileSync(path.join(promptDir, "system.txt"), rendered.content);
      vi.stubEnv("RUNNER_TEMP", runnerTemp);
      vi.stubEnv("GH_AW_PI_BARE", String(!fileRoutes));
      vi.stubEnv("GH_AW_SYSTEM_PROMPT_ISOLATION", isolation);
      vi.stubEnv("GH_AW_SYSTEM_PROMPT_MODE", "lazy");
      vi.stubEnv("GH_AW_SYSTEM_PROMPT_OPT_IN", "true");
      vi.stubEnv("GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256", writeBundle(bundle, rendered));
      installWorkflowSkills(process.env, process.env.GH_AW_PI_STAGING_DIR);

      const workflowDirectory = path.join(bindPoint, "trusted-pi-workflow-skills");
      const workflowSkill = path.join(workflowDirectory, "reporting/SKILL.md");
      let mounts = `1 0 0:1 / / rw - overlay overlay rw\n2 1 8:1 /runner/gh-aw ${bindPoint} ro - ext4 /dev/root rw`;
      if (fileRoutes) mounts += "\n3 1 8:1 /runner/gh-aw /gh-aw-runtime ro - ext4 /dev/root rw";
      const staged = file => {
        if (file === "/tmp/gh-aw/aw-prompts/system.txt") return path.join(promptDir, "system.txt");
        if (fileRoutes && typeof file === "string" && (file === FILE_RUNTIME_DIR || file.startsWith(`${FILE_RUNTIME_DIR}/`))) return bundle + file.slice(FILE_RUNTIME_DIR.length);
        return file;
      };
      const read = fs.readFileSync;
      const readSpy = vi.spyOn(fs, "readFileSync").mockImplementation((file, ...args) => {
        if (file === "/proc/self/mountinfo") return mounts;
        if (file === "/proc/self/status") return "CapBnd:\t0000000000000000\n";
        return read(staged(file), ...args);
      });
      const stat = fs.lstatSync;
      const statSpy = vi.spyOn(fs, "lstatSync").mockImplementation((file, ...args) => stat(staged(file), ...args));
      const readdir = fs.readdirSync;
      const readdirSpy = vi.spyOn(fs, "readdirSync").mockImplementation((file, ...args) => readdir(staged(file), ...args));
      const realpath = fs.realpathSync;
      const realpathSpy = vi.spyOn(fs, "realpathSync").mockImplementation((file, ...args) => {
        const resolved = realpath(staged(file), ...args);
        return fileRoutes && file === FILE_RUNTIME_DIR && resolved === bundle ? file : resolved;
      });
      const accessSpy = vi.spyOn(fs, "accessSync").mockImplementation(() => {
        throw Object.assign(new Error("read-only test mount"), { code: "EROFS" });
      });
      try {
        const trustedPaths = rendered.skills.map(skill => path.join(bundle, "skills", skill.name, "SKILL.md"));
        const expected = fileRoutes ? [workflowSkill] : [...trustedPaths, workflowSkill];
        const { skillPaths } = preparePiRuntime({});
        expect(skillPaths).toEqual(expected);
        expect(fs.existsSync(path.join(dir, "agent/workflow-skill-args"))).toBe(false);

        fs.mkdirSync(path.dirname(reportingPath()), { recursive: true });
        fs.writeFileSync(reportingPath(), "Untrusted agent copy.");
        fs.writeFileSync(path.join(dir, "agent/workflow-skill-args"), `--skill\n${reportingPath()}\n`);
        fs.writeFileSync(path.join(dir, "activation/.pi/skills/reporting/SKILL.md"), "Untrusted staging copy.");
        fs.writeFileSync(path.join(dir, "activation/.pi/skills", INLINE_SKILL_MANIFEST), '["aw-xpia"]');
        expect(readWorkflowSkillArgs()).toEqual(expected.flatMap(file => ["--skill", file]));
        const args = subagentArgs({ model: "fixture" }, "/task.txt");
        expect(args.slice(-2)).toEqual(["--append-system-prompt", "/task.txt"]);
        expect(args.filter(arg => arg.endsWith("/system-prompt.md"))).toEqual(fileRoutes ? [`${FILE_RUNTIME_DIR}/system-prompt.md`] : []);
        if (fileRoutes) {
          vi.stubEnv("GH_AW_PI_LAZY_SUBAGENT_ARGS", '["--no-context-files","--system-prompt",""]');
          expect(subagentArgs({ model: "fixture" }, "/task.txt")).toEqual(expect.arrayContaining(["--no-context-files", "--system-prompt", ""]));
          vi.stubEnv("GH_AW_SYSTEM_PROMPT_MODE", "eager");
          const eagerArgs = subagentArgs({ model: "fixture" }, "/task.txt");
          expect(eagerArgs).not.toContain("--system-prompt");
          expect(eagerArgs).not.toContain(`${FILE_RUNTIME_DIR}/system-prompt.md`);
          vi.stubEnv("GH_AW_SYSTEM_PROMPT_MODE", "lazy");
        }
        expect(preparePiRuntime({}).skillPaths).toEqual(expected);
        expect(fs.readFileSync(workflowSkill, "utf8")).toContain("Use ### headers.");

        vi.stubEnv("GH_AW_SYSTEM_PROMPT_OPT_IN", undefined);
        expect(() => readWorkflowSkillArgs()).toThrow("require the system prompt opt-in");
        vi.stubEnv("GH_AW_SYSTEM_PROMPT_OPT_IN", "true");
        mounts += "\n4 1 8:1 /runner/gh-aw/trusted-pi-workflow-skills /untrusted-alias rw - ext4 /dev/root rw";
        expect(() => readWorkflowSkillArgs()).toThrow("writable mount alias");
        mounts = mounts.split("\n").slice(0, -1).join("\n");
        fs.unlinkSync(path.join(workflowDirectory, INLINE_SKILL_MANIFEST));
        expect(() => readWorkflowSkillArgs()).toThrow("Invalid Pi inline skill manifest");
      } finally {
        accessSpy.mockRestore();
        realpathSpy.mockRestore();
        readdirSpy.mockRestore();
        statSpy.mockRestore();
        readSpy.mockRestore();
      }
    });

    it("snapshots an empty list for workflows without inline skills", ({ onTestFinished }) => {
      const runnerTemp = fs.realpathSync(fs.mkdtempSync(path.join(__dirname, ".pi-runner-")));
      onTestFinished(() => fs.rmSync(runnerTemp, { recursive: true, force: true }));
      fs.mkdirSync(path.join(runnerTemp, "gh-aw"));
      installWorkflowSkills({ RUNNER_TEMP: runnerTemp, GH_AW_SYSTEM_PROMPT_OPT_IN: "true" }, path.join(dir, "staging"));
      const manifest = path.join(runnerTemp, "gh-aw", "trusted-pi-workflow-skills", INLINE_SKILL_MANIFEST);
      expect(JSON.parse(fs.readFileSync(manifest, "utf8"))).toEqual([]);
    });

    it.each([
      ["feature opted in but resolved eager", "eager", "true", true],
      ["legacy eager without opt-in", undefined, undefined, false],
    ])("reserves the AW namespace based on opt-in: %s", (_name, mode, optIn, rejected) => {
      vi.stubEnv("GH_AW_PI_BARE", "true");
      vi.stubEnv("GH_AW_SYSTEM_PROMPT_MODE", mode);
      vi.stubEnv("GH_AW_SYSTEM_PROMPT_OPT_IN", optIn);
      fs.mkdirSync(path.join(dir, "staging/skills/aw-example"), { recursive: true });
      fs.writeFileSync(path.join(dir, "staging/skills/aw-example/SKILL.md"), "Workflow skill.");
      fs.writeFileSync(path.join(dir, "staging/skills", INLINE_SKILL_MANIFEST), '["aw-example"]');
      const skill = path.join(dir, "agent/skills/aw-example/SKILL.md");
      if (rejected) {
        expect(() => preparePiRuntime({})).toThrow("reserved for AW");
        fs.writeFileSync(path.join(dir, "agent/workflow-skill-args"), `--skill\n${skill}\n`);
        expect(() => readWorkflowSkillArgs()).toThrow("reserved for AW");
      } else {
        expect(preparePiRuntime({}).skillPaths).toEqual([skill]);
        expect(readWorkflowSkillArgs()).toEqual(["--skill", skill]);
      }
    });

    it("loads nothing explicitly outside bare mode or without inline skills", async () => {
      await activate(reporting);
      expect(preparePiRuntime({}).skillPaths).toEqual([]);
      expect(fs.readFileSync(path.join(dir, "agent/workflow-skill-args"), "utf8")).toBe("");
      fs.rmSync(path.join(dir, "activation"), { recursive: true });
      vi.stubEnv("GH_AW_PI_BARE", "true");
      expect(preparePiRuntime({}).skillPaths).toEqual([]);
      expect(readWorkflowSkillArgs()).toEqual([]);
    });

    it("writes no Pi manifest for other engines", async () => {
      await activate(reporting, "claude");
      expect(fs.existsSync(path.join(dir, "activation/.claude/skills/reporting/SKILL.md"))).toBe(true);
      expect(fs.readdirSync(path.join(dir, "activation/.claude/skills"))).toEqual(["reporting"]);
    });

    it.each([['["../escape"]'], ['{"name":"reporting"}'], ["[1]"]])("rejects a malformed manifest: %s", manifest => {
      fs.mkdirSync(path.join(dir, "staging/skills"), { recursive: true });
      fs.writeFileSync(path.join(dir, "staging/skills", INLINE_SKILL_MANIFEST), manifest);
      vi.stubEnv("GH_AW_PI_BARE", "true");
      expect(() => preparePiRuntime({})).toThrow(/Invalid Pi inline skill/);
    });

    it("rejects tampered skill arguments", () => {
      fs.mkdirSync(path.join(dir, "agent"), { recursive: true });
      fs.writeFileSync(path.join(dir, "agent/workflow-skill-args"), "--skill\n/etc/passwd\n");
      expect(() => readWorkflowSkillArgs()).toThrow("Invalid Pi workflow skill arguments");
    });
  });
  it.each(["0.99.2", "1.0.0-beta.1", "unexpected"])("rejects an incompatible actual CLI version: %s", version => {
    expect(() => verifyPiVersion(path.join(dir, "pi"), () => version)).toThrow("v1.0.0 or newer");
  });
  it.each(["1.0.0", "1.1.0", "1.3.0", "1.4.0", "2.0.0", "Pi 1.0.0"])("accepts an actual compatible version: %s", version => {
    expect(() => verifyPiVersion(path.join(dir, "pi"), () => version)).not.toThrow();
  });
  it.each(["1.0.0", "1.2.9", "1.3.0-beta.1"])("rejects max effort on an older CLI: %s", version => {
    expect(() => verifyPiVersion(path.join(dir, "pi"), () => version, "1.3.0")).toThrow("v1.3.0 or newer is required for effort=max");
  });
  it.each(["1.3.0", "v1.3.0+build.1", "1.4.0", "1.10.0", "2.0.0"])("accepts max effort on a supported CLI: %s", version => {
    expect(() => verifyPiVersion(path.join(dir, "pi"), () => version, "1.3.0")).not.toThrow();
  });

  it("resolves and verifies the canonical Pi executable path", () => {
    const execute = vi.fn(() => "1.3.0");
    const executable = resolvePiExecutable("pi");
    expect(executable).toBe(fs.realpathSync(path.join(dir, "pi")));
    expect(verifyPiVersion("pi", execute)).toBe(executable);
    expect(execute).toHaveBeenCalledWith(executable, ["--version"], expect.any(Object));
  });

  it("uses the install-time package root even when sandbox npm paths differ", () => {
    const root = path.join(dir, "host-toolcache/pi");
    fs.mkdirSync(path.join(root, "dist"), { recursive: true });
    fs.writeFileSync(path.join(root, "dist/index.js"), "export {};");
    vi.stubEnv("GH_AW_PI_PACKAGE_ROOT", root);
    expect(fs.realpathSync(resolvePiPackageFile("dist/index.js"))).toBe(fs.realpathSync(path.join(root, "dist/index.js")));
  });

  it("finds the package from the real CLI symlink without depending on NODE_PATH", () => {
    const root = path.join(dir, "alternate-node/lib/node_modules/@earendil-works/pi-coding-agent");
    const bin = path.join(dir, "alternate-node/bin");
    fs.mkdirSync(path.join(root, "dist/bundle"), { recursive: true });
    fs.mkdirSync(bin, { recursive: true });
    fs.writeFileSync(path.join(root, "package.json"), '{"name":"@earendil-works/pi-coding-agent"}');
    fs.writeFileSync(path.join(root, "dist/index.js"), "export {};");
    fs.writeFileSync(path.join(root, "dist/bundle/cli.js"), "");
    fs.symlinkSync(path.join(root, "dist/bundle/cli.js"), path.join(bin, "pi"));
    vi.stubEnv("PATH", bin);
    vi.stubEnv("NODE_PATH", "");
    vi.stubEnv("GH_AW_PI_PACKAGE_ROOT", "");
    expect(fs.realpathSync(resolvePiPackageFile("dist/index.js"))).toBe(fs.realpathSync(path.join(root, "dist/index.js")));
  });

  it("retains installed package declarations in the same runtime directory", () => {
    fs.mkdirSync(path.join(dir, "agent"));
    fs.writeFileSync(path.join(dir, "agent/settings.json"), '{"packages":["npm:example@1.0.0"]}');
    const result = preparePiRuntime({ settings: { defaultThinkingLevel: "high", defaultProjectTrust: "always" } });
    expect(result.settings.packages).toEqual(["npm:example@1.0.0"]);
    expect(result.settings.retry).toEqual({ enabled: true, maxRetries: 2, baseDelayMs: 1000, maxAgentDelayMs: 30000 });
    expect(result.settings.defaultTools).toEqual(["+codemode", "+tool_search"]);
    expect(result.settings.defaultProjectTrust).toBe("never");
    expect(result.settings.defaultThinkingLevel).toBe("high");
  });

  it("merges retry defaults with partial installed and workflow settings", () => {
    fs.mkdirSync(path.join(dir, "agent"));
    fs.writeFileSync(path.join(dir, "agent/settings.json"), JSON.stringify({ retry: { maxRetries: 4 } }));
    const result = preparePiRuntime({ settings: { retry: { baseDelayMs: 500 } } });
    expect(result.settings.retry).toEqual({ enabled: true, maxRetries: 4, baseDelayMs: 500, maxAgentDelayMs: 30000 });
  });

  it("merges installed tool selections with managed defaults and forwards current release settings", () => {
    fs.mkdirSync(path.join(dir, "agent"));
    fs.writeFileSync(path.join(dir, "agent/settings.json"), JSON.stringify({ defaultTools: ["+grep", "+codemode"] }));
    const result = preparePiRuntime({ settings: { sessionShareDestination: "radius", defaultThinkingLevel: "max", codemode: { mode: "only", inlineBudget: 0 } } });
    expect(result.settings).toMatchObject({
      defaultTools: ["+grep", "+codemode", "+tool_search"],
      sessionShareDestination: "radius",
      defaultThinkingLevel: "max",
      codemode: { mode: "only", inlineBudget: 0 },
    });
    expect(preparePiRuntime({ settings: { defaultTools: ["read"] } }).settings.defaultTools).toEqual(["read"]);
  });

  it.each([["+grep"], [], null, "read"])("restores missing managed default tools from installed settings: %j", defaultTools => {
    fs.mkdirSync(path.join(dir, "agent"));
    fs.writeFileSync(path.join(dir, "agent/settings.json"), JSON.stringify({ defaultTools }));
    expect(preparePiRuntime({}).settings.defaultTools).toEqual([...(Array.isArray(defaultTools) ? defaultTools : []), "+codemode", "+tool_search"]);
  });

  it("rejects max in effective settings before rewriting the installed settings", () => {
    fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nprintf '1.2.0\\n'\n");
    fs.mkdirSync(path.join(dir, "agent"));
    const settingsPath = path.join(dir, "agent/settings.json");
    fs.writeFileSync(settingsPath, JSON.stringify({ defaultThinkingLevel: "max" }));
    expect(() => preparePiRuntime({})).toThrow("v1.3.0 or newer is required for effort=max");
    expect(JSON.parse(fs.readFileSync(settingsPath, "utf8"))).toEqual({ defaultThinkingLevel: "max" });
    expect(preparePiRuntime({ settings: { defaultThinkingLevel: "high" } }).settings.defaultThinkingLevel).toBe("high");
    expect(() => preparePiRuntime({ settings: { defaultThinkingLevel: "max" } })).toThrow("v1.3.0 or newer");
  });

  it.each(["GH_AW_PI_ARGS", "GH_AW_PI_SUBAGENT_ARGS"])("rejects max CLI arguments on older Pi through %s", env => {
    fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nprintf '1.2.0\\n'\n");
    for (const args of [["--thinking", "max"], ["--thinking=max"]]) {
      vi.stubEnv(env, JSON.stringify(args));
      expect(() => preparePiRuntime({})).toThrow("v1.3.0 or newer is required for effort=max");
    }
    vi.stubEnv(env, JSON.stringify(["--thinking", "high"]));
    expect(() => preparePiRuntime({})).not.toThrow();
  });

  it.each(["GH_AW_PI_ARGS", "GH_AW_PI_SUBAGENT_ARGS"])("does not interpret positional prompt text after -- as options through %s", env => {
    fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nprintf '1.2.0\\n'\n");
    for (const args of [
      ["--", "--thinking=max"],
      ["--thinking", "high", "--", "--thinking", "max"],
    ]) {
      vi.stubEnv(env, JSON.stringify(args));
      expect(() => preparePiRuntime({})).not.toThrow();
    }
    vi.stubEnv(env, JSON.stringify(["--thinking=max", "--", "prompt"]));
    expect(() => preparePiRuntime({})).toThrow("v1.3.0 or newer is required for effort=max");
  });

  it("applies the routed model effort instead of a fixed setting", () => {
    fs.mkdirSync(path.join(dir, "agent"), { recursive: true });
    fs.writeFileSync(path.join(dir, "agent/model-routing-selection.json"), JSON.stringify({ wire_model: "claude-opus-5", mapped_effort: "off" }));
    vi.stubEnv("GH_AW_MODEL_ROUTING", "1");
    const result = preparePiRuntime({ settings: { defaultThinkingLevel: "high" } });
    expect(result.routingSelection).toEqual({ wire_model: "claude-opus-5", mapped_effort: "off" });
    expect(result.settings.defaultThinkingLevel).toBe("off");
  });

  it("fails closed when the routed selection file is missing", () => {
    vi.stubEnv("GH_AW_MODEL_ROUTING", "1");
    expect(() => preparePiRuntime({})).toThrow("AWF model routing selection is unavailable to Pi");
  });

  it("checks the routed thinking effort rather than the overridden fixed setting", () => {
    fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nprintf '1.2.0\\n'\n");
    fs.mkdirSync(path.join(dir, "agent"));
    const selectionPath = path.join(dir, "agent/model-routing-selection.json");
    fs.writeFileSync(selectionPath, JSON.stringify({ wire_model: "claude-opus-5", mapped_effort: "max" }));
    vi.stubEnv("GH_AW_MODEL_ROUTING", "1");
    expect(() => preparePiRuntime({})).toThrow("v1.3.0 or newer is required for effort=max");
    fs.writeFileSync(selectionPath, JSON.stringify({ wire_model: "claude-opus-5", mapped_effort: "high" }));
    expect(preparePiRuntime({ settings: { defaultThinkingLevel: "max" } }).settings.defaultThinkingLevel).toBe("high");
  });

  it("verifies max effort using the locked detector project's CLI and SDK", () => {
    const projectDir = path.join(dir, "gh-aw/engine-cli/pi-detection");
    const binDir = path.join(projectDir, "node_modules/.bin");
    const packageRoot = path.join(projectDir, "node_modules/@earendil-works/pi-coding-agent");
    fs.mkdirSync(binDir, { recursive: true });
    fs.mkdirSync(path.join(packageRoot, "dist"), { recursive: true });
    const executable = path.join(binDir, "pi");
    const sdkEntry = path.join(packageRoot, "dist/index.js");
    fs.writeFileSync(executable, "#!/bin/sh\nprintf '1.10.0\\n'\n", { mode: 0o700 });
    fs.writeFileSync(sdkEntry, "");
    vi.stubEnv("GH_AW_PI_COMMAND", "pi");
    vi.stubEnv("GH_AW_PI_PACKAGE_ROOT", packageRoot);
    vi.stubEnv("PATH", `${binDir}${path.delimiter}${process.env.PATH}`);

    expect(preparePiRuntime({ settings: { defaultThinkingLevel: "max" } }).settings.defaultThinkingLevel).toBe("max");
    expect(resolvePiExecutable()).toBe(fs.realpathSync(executable));
    expect(resolvePiPackageFile("dist/index.js")).toBe(sdkEntry);
  });

  it("uses only gateway-authorized MCP servers and preserves scoped headers", () => {
    fs.mkdirSync(path.join(dir, "gh-aw/mcp-config"), { recursive: true });
    fs.writeFileSync(path.join(dir, "gh-aw/mcp-config/mcp-servers.json"), JSON.stringify({ mcpServers: { safeoutputs: { url: "http://gateway/mcp/safeoutputs", headers: { Authorization: "gateway-session-token" } } } }));
    preparePiRuntime({ mcp: { exposure: "codemode", toolExposure: { safeoutputs: { noop: "direct" } } } });
    const mcp = JSON.parse(fs.readFileSync(path.join(dir, "agent/mcp.json"), "utf8"));
    expect(mcp.mcpServers.safeoutputs).toMatchObject({ exposure: "codemode", toolExposure: { noop: "direct" }, headers: { Authorization: "gateway-session-token" } });
    expect(fs.statSync(path.join(dir, "agent/mcp.json")).mode & 0o777).toBe(0o600);
  });

  it("exposes smoke-test MCP tools directly without changing gateway authorization", () => {
    const servers = {
      safeoutputs: { url: "http://gateway/mcp/safeoutputs", headers: { Authorization: "scoped-test-token" } },
      web_fetch: { url: "http://gateway/mcp/web_fetch", headers: { Authorization: "web-test-token" } },
    };
    fs.mkdirSync(path.join(dir, "gh-aw/mcp-config"), { recursive: true });
    fs.writeFileSync(path.join(dir, "gh-aw/mcp-config/mcp-servers.json"), JSON.stringify({ mcpServers: servers }));
    preparePiRuntime({ mcp: { exposure: "direct" } });
    const mcp = JSON.parse(fs.readFileSync(path.join(dir, "agent/mcp.json"), "utf8"));
    expect(mcp.mcpServers).toEqual(Object.fromEntries(Object.entries(servers).map(([name, server]) => [name, { ...server, exposure: "direct" }])));
    expect(fs.statSync(path.join(dir, "agent/mcp.json")).mode & 0o777).toBe(0o600);
  });

  it("reports malformed settings instead of discarding installed packages", () => {
    fs.mkdirSync(path.join(dir, "agent"));
    fs.writeFileSync(path.join(dir, "agent/settings.json"), "invalid");
    expect(() => preparePiRuntime({})).toThrow();
  });

  it.each(["null", "[]", '{"other":{}}', '{"settings":false}', '{"mcp":{"exposure":"invalid"}}'])("rejects invalid configuration: %s", raw => {
    expect(() => parsePiConfig(raw)).toThrow();
  });

  it("preserves native provider identifiers instead of defaulting to Copilot", () => {
    expect(nativePiProvider("google")).toBe("google");
    expect(nativePiProvider("gemini")).toBe("google");
    expect(nativePiProvider("openrouter")).toBe("openrouter");
    expect(nativePiProvider("codex")).toBe("openai");
    expect(nativePiProvider("github")).toBe("github-copilot");
    expect(nativePiProvider("copilot")).toBe("github-copilot");
    expect(nativePiProvider("github_models")).toBe("github-copilot");
    expect(nativePiProvider("")).toBe("github-copilot");
  });

  it("applies non-routed model-routing-selection.json effort and clears installed default when effort is null", () => {
    const agentDir = path.join(dir, "agent");
    fs.mkdirSync(agentDir, { recursive: true });
    fs.writeFileSync(path.join(agentDir, "model-routing-selection.json"), JSON.stringify({ wire_model: "claude-sonnet-5", mapped_effort: "medium" }), "utf8");
    const prepared = preparePiRuntime({});
    expect(prepared.routingSelection).toBeNull();
    expect(prepared.tierSelection).toEqual({ wire_model: "claude-sonnet-5", mapped_effort: "medium" });
    expect(prepared.settings.defaultThinkingLevel).toBe("medium");
    expect(preparePiRuntime({ settings: { defaultThinkingLevel: "high" } }).settings.defaultThinkingLevel).toBe("high");

    // When AWF selects an effort-free model (mapped_effort: null), clear any prior installed defaultThinkingLevel.
    fs.writeFileSync(path.join(agentDir, "settings.json"), JSON.stringify({ defaultThinkingLevel: "low" }), "utf8");
    fs.writeFileSync(path.join(agentDir, "model-routing-selection.json"), JSON.stringify({ wire_model: "gpt-4o", mapped_effort: null }), "utf8");
    expect(preparePiRuntime({}).settings.defaultThinkingLevel).toBeUndefined();
  });
});

// network.firewall: false (no AWF): no /reflect catalogue can exist on the run.
describe("Pi main model without AWF", () => {
  const builtinAliases = fs.readFileSync(path.join(import.meta.dirname, "../../../pkg/workflow/data/model_aliases.json"), "utf8");
  const envFor = model => ({ GH_AW_PI_MODEL: model, GH_AW_PI_MODEL_ALIASES: JSON.stringify(JSON.parse(builtinAliases).aliases), GH_AW_TMP_DIR: dir });
  const records = () => JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"));
  beforeEach(() => vi.spyOn(process.stderr, "write").mockImplementation(() => true));

  it.each(["copilot/gpt-5.4", "copilot/gpt-5-mini"])("runs %s as an exact id although an alias has the same name", async model => {
    const result = await resolvePiModelWithoutAWF(envFor(model));
    expect(result).toMatchObject({ engineModel: model, alias: false, status: "exact" });
    expect(records().at(-1)).toEqual({ engine: "pi", role: "main", configured_model: model, resolved_model: model, provider: "copilot", status: "exact", cause: null });
  });

  it("fails a pure alias with catalog_unavailable", async () => {
    await expect(resolvePiModelWithoutAWF(envFor("copilot/opus"))).rejects.toMatchObject({
      name: "ModelAliasResolutionError",
      reason: "catalog_unavailable",
      message: "model-catalog retrieval prevented alias resolution for 'copilot/opus'",
    });
    expect(records().at(-1)).toMatchObject({ engine: "pi", configured_model: "copilot/opus", status: "failed", cause: "catalog_unavailable" });
  });

  it("does nothing when AWF is enabled", async () => {
    expect(await resolvePiModelWithoutAWF({ ...envFor("copilot/opus"), AWF_REFLECT_ENABLED: "1" })).toBeNull();
  });
});
