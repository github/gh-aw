// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

(async () => {
  const assert = require("node:assert/strict");
  const fs = require("node:fs");
  const vm = require("node:vm");
  const awfReflect = require("../../actions/setup/js/awf_reflect.cjs");
  const [scriptPath, scenario, excludedEnvJSON] = process.argv.slice(1);
  const excludedEnv = JSON.parse(excludedEnvJSON);
  const calls = [];
  const logs = [];
  let settings;
  let cleaned = false;
  const prompt = "--model injected\n$(touch /not-executed)";
  const env = { FACTORY_MODEL: "copilot/gpt-5.2", GH_AW_LLM_PROVIDER: "github", AWF_REFLECT_ENABLED: "1", GH_AW_PROMPT: "/prompt with spaces.md", GITHUB_WORKSPACE: "/workspace", PATH: "/fixture/bin" };
  for (const name of excludedEnv) env[name] = "sentinel-" + name;
  if (["anthropic", "openai", "codex"].includes(scenario)) {
    env.GH_AW_LLM_PROVIDER = scenario === "codex" ? "openai" : scenario;
    env.FACTORY_MODEL = scenario + "/fixture-model";
  }
  if (scenario === "copilot-chat-completions") env.FACTORY_MODEL = "copilot/claude-haiku-5.5";
  if (scenario === "copilot-responses") env.FACTORY_MODEL = "copilot/gpt-5.3-codex";
  if (scenario === "working-directory") env.GH_AW_ENGINE_CWD = "/workspace/subdir";
  if (scenario === "missing-model") delete env.FACTORY_MODEL;
  if (scenario === "wrong-provider") env.GH_AW_LLM_PROVIDER = "factory";
  if (scenario === "empty-model") env.FACTORY_MODEL = "copilot/ ";
  if (scenario === "whitespace-model") env.FACTORY_MODEL = "copilot/ \t gpt-5.2 \n ";
  if (scenario === "missing-prompt") delete env.GH_AW_PROMPT;
  if (scenario === "no-awf") delete env.AWF_REFLECT_ENABLED;
  const args = ["exec", "--auto", "high", "--output-format", "text"];
  const mockProcess = { argv: ["node", scriptPath, "droid", ...args], env, stderr: { write: text => logs.push(text) } };
  await vm.runInNewContext(fs.readFileSync(scriptPath, "utf8"), {
    require: name => {
      if (name === "fs")
        return {
          readFileSync: path => {
            assert.equal(path, "/prompt with spaces.md");
            if (scenario === "unreadable-prompt") throw new Error("prompt read failed");
            return scenario === "empty-prompt" ? " \n" : prompt;
          },
          mkdirSync: path => assert.equal(path, "/tmp/gh-aw/agent"),
          mkdtempSync: prefix => {
            assert.equal(prefix, "/tmp/gh-aw/agent/factory-");
            return "/tmp/gh-aw/agent/factory-fixture";
          },
          writeFileSync: (path, content, options) => {
            assert.equal(path, "/tmp/gh-aw/agent/factory-fixture/settings.json");
            assert.equal(options.mode, 0o600);
            settings = JSON.parse(content);
          },
          rmSync: (path, options) => {
            assert.equal(path, "/tmp/gh-aw/agent/factory-fixture");
            assert.equal(options.recursive, true);
            cleaned = true;
          },
        };
      if (name === "./awf_reflect.cjs")
        return {
          ...awfReflect,
          fetchAWFReflect: async () => ({
            ok: scenario !== "reflect-failure",
            reflectData: {
              endpoints:
                scenario === "missing-endpoint"
                  ? []
                  : [
                      {
                        configured: true,
                        provider: scenario === "wrong-endpoint" ? "anthropic" : env.GH_AW_LLM_PROVIDER,
                        models_url: scenario === "missing-models-url" ? null : "http://api-proxy:10001/v1/models",
                        port: 10001,
                      },
                    ],
            },
          }),
        };
      if (name === "child_process")
        return {
          spawnSync: (command, childArgs, options) => {
            calls.push({ command, args: Array.from(childArgs), options });
            if (scenario === "execution-failure") return { status: 7 };
            if (scenario === "signal") return { status: null, signal: "SIGTERM" };
            if (scenario === "spawn-error") return { error: new Error("spawn failed") };
            return { status: 0 };
          },
        };
      return require(name);
    },
    process: mockProcess,
  });
  const output = logs.join("");
  assert.equal(output.includes(prompt), false);
  for (const name of excludedEnv) {
    assert.equal(env[name], "sentinel-" + name, "parent credential must remain unchanged: " + name);
    assert.equal(output.includes(env[name]), false, "credential must not be logged: " + name);
  }
  const failures = {
    "missing-model": "FACTORY_MODEL must use provider/model format",
    "wrong-provider": "GH_AW_LLM_PROVIDER must be github, anthropic, or openai",
    "empty-model": "FACTORY_MODEL must use provider/model format",
    "missing-prompt": "GH_AW_PROMPT is required",
    "empty-prompt": "GH_AW_PROMPT must contain a non-empty instruction",
    "unreadable-prompt": "prompt read failed",
    "execution-failure": "Droid exited with code 7",
    signal: "Droid terminated by signal SIGTERM",
    "spawn-error": "spawn failed",
    "no-awf": "Factory requires the AWF API proxy",
    "reflect-failure": "Unable to discover the Factory LLM endpoint",
    "missing-endpoint": "No configured /reflect endpoint found",
    "missing-models-url": "No configured /reflect models endpoint found",
    "wrong-endpoint": "No configured /reflect endpoint found",
  };
  if (failures[scenario]) {
    assert.equal(mockProcess.exitCode, scenario === "execution-failure" ? 7 : 1);
    assert.ok(output.includes(failures[scenario]), output);
  } else {
    assert.equal(mockProcess.exitCode || 0, 0);
  }
  const ran = ["success", "copilot-chat-completions", "copilot-responses", "anthropic", "openai", "codex", "whitespace-model", "working-directory", "execution-failure", "signal", "spawn-error"].includes(scenario);
  assert.equal(calls.length, ran ? 1 : 0);
  assert.equal(cleaned, ran);
  if (ran) {
    assert.equal(calls[0].command, "droid");
    assert.deepEqual(calls[0].args, [...args, "--settings", "/tmp/gh-aw/agent/factory-fixture/settings.json", "--model", "custom:gh-aw-0", "--file", env.GH_AW_PROMPT]);
    assert.equal(calls[0].options.cwd, scenario === "working-directory" ? "/workspace/subdir" : "/workspace");
    assert.equal(calls[0].options.shell, undefined);
    assert.equal(calls[0].options.stdio, "inherit");
    assert.notEqual(calls[0].options.env, env);
    for (const name of excludedEnv) {
      assert.equal(calls[0].options.env[name], undefined);
    }
    for (const [name, value] of Object.entries(env)) {
      if (!excludedEnv.includes(name)) assert.equal(calls[0].options.env[name], value);
    }
    assert.equal(settings.cloudSessionSync, false);
    assert.equal(settings.blockOnMcpLoad, true);
    assert.equal(settings.customModels.length, 1);
    const model = settings.customModels[0];
    assert.equal(model.apiKey, "awf-proxy");
    assert.equal(
      model.model,
      scenario === "anthropic" || scenario === "openai" || scenario === "codex" ? "fixture-model" : scenario === "copilot-chat-completions" ? "claude-haiku-5.5" : scenario === "copilot-responses" ? "gpt-5.3-codex" : "gpt-5.2"
    );
    assert.equal(model.provider, scenario === "anthropic" ? "anthropic" : scenario === "copilot-chat-completions" ? "generic-chat-completion-api" : "openai");
    assert.equal(model.baseUrl, scenario === "anthropic" ? "http://api-proxy:10001" : "http://api-proxy:10001/v1");
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
