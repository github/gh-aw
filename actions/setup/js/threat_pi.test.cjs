import { afterEach, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
const { main } = require("./threat_pi.cjs");

let root;
const originalEnv = { ...process.env };
afterEach(() => {
  process.env = { ...originalEnv };
  process.exitCode = undefined;
  if (root) fs.rmSync(root, { recursive: true, force: true });
});

function setup() {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "pi-detection-"));
  Object.assign(process.env, {
    GH_AW_ENGINE_CWD: root,
    GH_AW_PROMPT: path.join(root, "detection-prompt"),
    THREAT_DETECTION_REASONS_FILE: path.join(root, "reasons.json"),
    GH_AW_PI_MODEL: "openrouter/vendor/model",
    GH_AW_LLM_PROVIDER: "openai",
    GH_AW_PI_USER_PROMPT: "stale-main-agent-prompt",
    GH_AW_PI_SYSTEM_PROMPT: "stale-main-agent-system",
    GH_AW_PI_CONFIG: '{"model":{"api":"openai-completions","maxTokens":8192},"session":{"enabled":true,"resume":"stale-session"},"settings":{"defaultThinkingLevel":"high"}}',
    GH_AW_PI_CONTEXT_WINDOW: "64000",
    GH_AW_PI_ARGS: '["--model","unwanted-model"]',
  });
}

it("uses the detector prompt and fresh Pi state while preserving provider/model selection", async () => {
  setup();
  const prepareModels = vi.fn(async () => {
    expect(process.env.GH_AW_PI_MODEL).toBe("openrouter/vendor/model");
    expect(process.env.GH_AW_LLM_PROVIDER).toBe("openai");
    expect(JSON.parse(process.env.GH_AW_PI_CONFIG)).toEqual({ model: { api: "openai-completions", maxTokens: 8192 } });
    expect(process.env.GH_AW_PI_CONTEXT_WINDOW).toBe("64000");
    fs.writeFileSync(process.env.GH_AW_PI_MODELS_JSON_PATH, "{}");
  });
  const runAgent = vi.fn(async () => {
    expect(process.env.PI_CODING_AGENT_DIR.startsWith(root + path.sep)).toBe(true);
    expect(process.env.GH_AW_PI_USER_PROMPT).toBe(process.env.GH_AW_PROMPT);
    expect(process.env.GH_AW_PI_SYSTEM_PROMPT).toBe("");
    expect(process.env.GH_AW_PI_BARE).toBe("true");
    expect(JSON.parse(process.env.GH_AW_PI_CONFIG)).toEqual({ model: { api: "openai-completions", maxTokens: 8192 } });
    expect(JSON.parse(process.env.GH_AW_PI_ARGS)).toEqual([]);
    expect(JSON.parse(process.env.GH_AW_PI_TOOL_POLICY).bash).toEqual(["threat_detection_result"]);
    expect(JSON.parse(process.env.GH_AW_PI_TOOL_POLICY).edit).toEqual([process.env.THREAT_DETECTION_REASONS_FILE]);
  });
  await main({ prepareModels, runAgent });
  expect(prepareModels).toHaveBeenCalledOnce();
  expect(runAgent).toHaveBeenCalledOnce();
});

it("permits only the reasons file through the shared Pi write/edit policy", async () => {
  setup();
  await main({
    prepareModels: async () => fs.writeFileSync(process.env.GH_AW_PI_MODELS_JSON_PATH, "{}"),
    runAgent: async () => {
      const handlers = {};
      require("./pi_tool_policy.cjs")({ on: (name, handler) => (handlers[name] = handler) });
      const ctx = { cwd: root };
      for (const toolName of ["write", "edit"]) {
        expect(handlers.tool_call({ toolName, input: { path: "reasons.json" } }, ctx)).toBeUndefined();
        for (const target of ["post-step.sh", "../post-step.sh", path.join(root, "candidate.json"), path.join(process.env.PI_CODING_AGENT_DIR, "models.json")]) {
          expect(handlers.tool_call({ toolName, input: { path: target } }, ctx)).toMatchObject({ block: true });
        }
      }
      fs.symlinkSync(path.join(root, "post-step.sh"), process.env.THREAT_DETECTION_REASONS_FILE);
      expect(handlers.tool_call({ toolName: "write", input: { path: "reasons.json" } }, ctx)).toMatchObject({ block: true });
    },
  });
});

it.each(["throw", "exit code", "missing config"])("does not start inference after model setup failure: %s", async failure => {
  setup();
  const runAgent = vi.fn();
  await expect(
    main({
      prepareModels: async () => {
        if (failure === "throw") throw new Error("unavailable model");
        if (failure === "exit code") process.exitCode = 1;
      },
      runAgent,
    })
  ).rejects.toThrow();
  expect(runAgent).not.toHaveBeenCalled();
});
