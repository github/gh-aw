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
    GH_AW_PI_MODEL: "openrouter/vendor/model",
    GH_AW_LLM_PROVIDER: "openai",
    GH_AW_PI_USER_PROMPT: "stale-main-agent-prompt",
    GH_AW_PI_SYSTEM_PROMPT: "stale-main-agent-system",
    GH_AW_PI_CONFIG: '{"session":{"enabled":true,"resume":"stale-session"}}',
    GH_AW_PI_ARGS: '["--model","unwanted-model"]',
  });
}

it("uses the detector prompt and fresh Pi state while preserving provider/model selection", async () => {
  setup();
  const prepareModels = vi.fn(async () => {
    expect(process.env.GH_AW_PI_MODEL).toBe("openrouter/vendor/model");
    expect(process.env.GH_AW_LLM_PROVIDER).toBe("openai");
    fs.writeFileSync(process.env.GH_AW_PI_MODELS_JSON_PATH, "{}");
  });
  const runAgent = vi.fn(async () => {
    expect(process.env.PI_CODING_AGENT_DIR.startsWith(root + path.sep)).toBe(true);
    expect(process.env.GH_AW_PI_USER_PROMPT).toBe(process.env.GH_AW_PROMPT);
    expect(process.env.GH_AW_PI_SYSTEM_PROMPT).toBe("");
    expect(process.env.GH_AW_PI_BARE).toBe("true");
    expect(JSON.parse(process.env.GH_AW_PI_CONFIG)).toEqual({});
    expect(JSON.parse(process.env.GH_AW_PI_ARGS)).toEqual([]);
    expect(JSON.parse(process.env.GH_AW_PI_TOOL_POLICY).bash).toEqual(["threat_detection_result"]);
  });
  await main({ prepareModels, runAgent });
  expect(prepareModels).toHaveBeenCalledOnce();
  expect(runAgent).toHaveBeenCalledOnce();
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
