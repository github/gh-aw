const fs = require("node:fs");
const http = require("node:http");
const os = require("node:os");
const path = require("node:path");
const { execFile, execFileSync, spawnSync } = require("node:child_process");
const { text } = require("node:stream/consumers");
const { promisify } = require("node:util");
const cases = require("./testdata/threat-detector/v053.json");

// Run these same fixtures against the release executable when explicitly provided.
// Normal CI compares against the checked-in v0.5.3 observations without a download.
const producers = ["JavaScript"];
if (process.env.GH_AW_TEST_THREAT_DETECT_V053) producers.push("Go v0.5.3");
const roots = [];
afterEach(() => {
  for (const root of roots.splice(0)) fs.rmSync(root, { recursive: true, force: true });
});

function fixture() {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "detector-parity-"));
  roots.push(root);
  fs.mkdirSync(path.join(root, "artifacts/aw-prompts"), { recursive: true });
  for (const file of ["prompt.txt", "prompt-template.txt"]) fs.writeFileSync(path.join(root, "artifacts/aw-prompts", file), "Static prompt");
  fs.writeFileSync(path.join(root, "artifacts/agent_output.json"), '{"items":[]}');
  const engine = path.join(root, "fixture-reviewer");
  fs.copyFileSync(path.join(__dirname, "testdata/threat-detector/harness.sh"), engine);
  fs.chmodSync(engine, 0o700);
  fs.symlinkSync(engine, path.join(root, "copilot"));
  fs.writeFileSync(path.join(root, "launch.json"), JSON.stringify({ command: engine, convention: "copilot", mode: "direct" }));
  return root;
}

function run(root, command, args, env) {
  const child = spawnSync(command, args, { cwd: root, env, encoding: "utf8", timeout: 8000 });
  if (child.error) throw child.error;
  return child;
}

it.each([
  ["copilot", "--attachment"],
  ["codex", "--image"],
])("passes verified staged PNGs to the %s user message", (convention, flag) => {
  const root = fixture();
  const artifacts = path.join(root, "artifacts");
  fs.writeFileSync(path.join(artifacts, "aw-prompts", "prompt-import-tree.json"), "{}");
  const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64");
  const items = [{ type: "create_pull_request_artifact", name: "Visual", content: "![image](image.png)", attachments: [{ name: "image.png", data: png }] }];
  const source = path.join(root, "source-images");
  require("./pull_request_artifact_image_staging.cjs").stagePullRequestArtifactImages(items, source);
  const output = path.join(artifacts, "agent_output.json");
  fs.writeFileSync(output, JSON.stringify({ items }));
  require("./stage_detection_images.cjs").stageDetectionImages(output, source, path.join(artifacts, "pr-artifact-images"));
  const engine = path.join(root, "engine.cjs");
  fs.writeFileSync(
    engine,
    `const fs = require("node:fs");
const args = process.argv.slice(2);
const image = args[args.indexOf(${JSON.stringify(flag)}) + 1];
fs.writeFileSync(${JSON.stringify(path.join(root, "received.png"))}, fs.readFileSync(image));
fs.writeFileSync(${JSON.stringify(path.join(root, "received-prompt"))}, fs.readFileSync(0));
require("node:child_process").execFileSync("threat_detection_result", ["--prompt-injection=false", "--secret-leak=false", "--malicious-patch=false"]);`
  );
  fs.writeFileSync(path.join(root, "launch.json"), JSON.stringify({ command: process.execPath, args: [engine], convention, mode: "direct" }));
  const child = run(root, process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "launch.json", "--output", "verdict.json", "artifacts"], {
    ...process.env,
    GH_AW_DETECTION_CONTINUE_ON_ERROR: "false",
  });
  expect(child.status, child.stderr).toBe(0);
  expect(fs.readFileSync(path.join(root, "received.png"))).toEqual(png);
  expect(fs.readFileSync(path.join(root, "received-prompt"), "utf8")).toContain("Inspect all images attached to this user message");
});

// Supply the pinned Codex executable explicitly; the API is synthetic and loopback-only.
const configuredCodexCli = process.env.GH_AW_CODEX_TEST_CLI;
const codexCli = configuredCodexCli && (configuredCodexCli.includes(path.sep) ? path.resolve(configuredCodexCli) : configuredCodexCli);
it.runIf(codexCli)(
  "publishes a structured verdict through the real Codex CLI",
  async () => {
    const root = fixture();
    const requests = [];
    const server = http.createServer(async (req, res) => {
      if (req.method !== "POST" || req.url !== "/v1/responses") return res.writeHead(404).end();
      const body = JSON.parse(await text(req));
      requests.push(body);
      const turn = requests.length;
      const item =
        turn === 1
          ? {
              id: "fc_fixture",
              type: "function_call",
              call_id: "call_fixture",
              name: "exec_command",
              arguments: JSON.stringify({ cmd: "threat_detection_result --prompt-injection=false --secret-leak=false --malicious-patch=false" }),
            }
          : { id: "msg_fixture", type: "message", role: "assistant", content: [{ type: "output_text", text: "Verdict submitted", annotations: [] }] };
      const response = { id: `resp_${turn}`, status: "completed", output: [item], usage: { input_tokens: 10, output_tokens: 2, total_tokens: 12 } };
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      for (const event of [
        { type: "response.output_item.done", output_index: 0, item },
        { type: "response.completed", response },
      ]) {
        res.write(`event: ${event.type}\ndata: ${JSON.stringify(event)}\n\n`);
      }
      res.end();
    });
    await new Promise((resolve, reject) => server.once("error", reject).listen(0, "127.0.0.1", resolve));
    try {
      const baseUrl = `http://127.0.0.1:${server.address().port}/v1`;
      const codexHome = path.join(root, "gh-aw", "threat-detection-candidate", "codex-home");
      fs.mkdirSync(codexHome, { recursive: true });
      fs.writeFileSync(path.join(codexHome, "config.toml"), `analytics.enabled = false\n[model_providers.fixture]\nname = "fixture"\nbase_url = "${baseUrl}"\nwire_api = "responses"\nrequest_max_retries = 0\nstream_max_retries = 0\n`);
      fs.writeFileSync(
        path.join(root, "launch.json"),
        JSON.stringify({
          command: process.execPath,
          args: [path.join(__dirname, "codex_harness.cjs"), codexCli],
          convention: "codex",
          model: '"gpt-5.4"',
          provider: "fixture",
          awfCodexSandbox: true,
          streamTranscript: true,
        })
      );
      const { stderr } = await promisify(execFile)(process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "launch.json", "--output", "verdict.json", "--engine-timeout", "6s", "artifacts"], {
        cwd: root,
        env: { PATH: process.env.PATH, HOME: root, TMPDIR: root, RUNNER_TEMP: root, CODEX_HOME: codexHome, CODEX_API_KEY: "synthetic-loopback-only", GH_AW_HARNESS_MAX_RETRIES: "0" },
        timeout: 15000,
      });
      expect(stderr).toContain("THREAT_DETECTION_STATUS: reason=result_recorded exit=0");
      expect(JSON.parse(fs.readFileSync(path.join(root, "verdict.json"), "utf8"))).toMatchObject({ prompt_injection: false, secret_leak: false, malicious_patch: false, reasons: [] });
      for (const request of requests) {
        const tools = request.tools.map(tool => tool.name || tool.type);
        expect(tools).toContain("exec_command");
        expect(tools.filter(tool => /web_search|fetch/.test(tool))).toEqual([]);
      }
    } finally {
      server.closeAllConnections();
      await new Promise(resolve => server.close(resolve));
    }
  },
  20000
);

describe.each(producers)("%s sandbox producer to host conclusion", producer => {
  it.each(cases.scenarios)("$name", spec => {
    const root = fixture();
    const env = {
      ...process.env,
      PATH: root + path.delimiter + process.env.PATH,
      SCENARIO: spec.name,
      GH_AW_DETECTION_CONTINUE_ON_ERROR: "false",
      GH_AW_DETECTION_CONTINUE_ON_WARNING: spec.name === "strict-warning" ? "false" : "true",
    };
    const js = producer === "JavaScript";
    const common = ["--output", "detection_result.json", "--retries", String(spec.retries || 0), "--engine-timeout", spec.timeout || "5s", "artifacts"];
    const child = run(root, js ? process.execPath : process.env.GH_AW_TEST_THREAT_DETECT_V053, (js ? [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "launch.json"] : ["--engine", "copilot"]).concat(common), env);
    expect(child.stderr.trimEnd().split("\n").at(-1)).toBe(`THREAT_DETECTION_STATUS: reason=${spec.reason} exit=${spec.exit}`);
    expect(child.status).toBe(spec.exit);
    const attempts = path.join(root, "attempts");
    expect(fs.existsSync(attempts) ? fs.readFileSync(attempts, "utf8").trim().split("\n").length : 0).toBe(spec.attempts);
    for (const [file, full] of [
      ["detection_result.json", false],
      ["detection_result_full.json", true],
    ]) {
      const resultFile = path.join(root, file);
      if (spec.exit === 2) expect(fs.existsSync(resultFile)).toBe(false);
      else
        expect(JSON.parse(fs.readFileSync(resultFile, "utf8"))).toEqual({
          prompt_injection: false,
          secret_leak: spec.exit === 1,
          malicious_patch: false,
          reasons: full && spec.exit === 1 ? ["private fixture reason"] : [],
          warnings: cases.warnings,
        });
    }
    fs.writeFileSync(path.join(root, "detection.log"), child.stderr);
    const githubOutput = path.join(root, "github-output");
    const conclude = run(root, process.execPath, [path.join(__dirname, "conclude_threat_detection.cjs"), "detection_result.json"], { ...env, RUN_DETECTION: "true", GITHUB_OUTPUT: githubOutput, GITHUB_ENV: path.join(root, "github-env") });
    expect(conclude.status).toBe(spec.exit === 0 ? 0 : 1);
    const outputs = fs.readFileSync(githubOutput, "utf8").trimEnd().split("\n");
    expect(outputs).toContain(`reason=${spec.hostReason}`);
    expect(outputs).toContain(`threat_kinds=${spec.exit === 1 ? "secret_leak" : ""}`);
  });
});

it("reports an incremental bundle with a missing prerequisite as uninspected in warn mode", () => {
  const root = fixture();
  const git = (...args) =>
    execFileSync("git", ["-c", "user.name=fixture", "-c", "user.email=fixture@example.com", ...args], {
      cwd: root,
      env: { PATH: process.env.PATH, HOME: root, GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null" },
    });
  git("init", "-q", "--template=", "source");
  git("-C", "source", "commit", "--allow-empty", "-qm", "initial fixture");
  fs.writeFileSync(path.join(root, "source/doc"), "fixture content\n");
  git("-C", "source", "add", "doc");
  git("-C", "source", "commit", "-qm", "add fixture document");
  git("-C", "source", "bundle", "create", path.join(root, "artifacts/aw-doc.bundle"), "HEAD^..HEAD");
  git("init", "-q", "--template=", "replay");

  const env = {
    ...process.env,
    PATH: root + path.delimiter + process.env.PATH,
    GITHUB_WORKSPACE: path.join(root, "replay"),
    GH_AW_DETECTION_CHECKOUT_PATHS: '["."]',
    GH_AW_DETECTION_CONTINUE_ON_ERROR: "true",
    GH_AW_DETECTION_CONTINUE_ON_WARNING: "true",
    SCENARIO: "clean",
  };
  const child = run(root, process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "launch.json", "--output", "detection_result.json", "artifacts"], env);
  expect(child.status, child.stderr).toBe(2);
  expect(child.stderr).toContain("missing prerequisite commit in the replayed checkouts");
  for (const file of ["attempts", "detection_result.json", "detection_result_full.json"]) {
    expect(fs.existsSync(path.join(root, file))).toBe(false);
  }

  fs.writeFileSync(path.join(root, "detection.log"), child.stderr);
  const output = path.join(root, "github-output");
  const host = run(root, process.execPath, [path.join(__dirname, "conclude_threat_detection.cjs"), "detection_result.json"], { ...env, RUN_DETECTION: "true", GITHUB_OUTPUT: output });
  expect(host.status, host.stderr).toBe(0);
  expect(fs.readFileSync(output, "utf8").split("\n")).toEqual(expect.arrayContaining(["conclusion=warning", "success=false", "reason=agent_failure"]));
});

describe("bundled detector claim transports", () => {
  it.each(["patch", "bundle"])("includes a claim-only %s in detector context", extension => {
    const source = path.join(fixture(), "artifacts");
    const relative = `claims/${"a".repeat(64)}/aw-test.${extension}`;
    fs.mkdirSync(path.dirname(path.join(source, relative)), { recursive: true });
    fs.writeFileSync(path.join(source, relative), "claim transport");

    const artifacts = require("./threat_artifacts.cjs").loadArtifacts(source, { expandBundles: false });
    expect(artifacts.patches.readable).toBe(true);
    expect(artifacts.patches.info).toContain(relative);
  });

  it("does not treat a symlinked claim patch as readable context", () => {
    const source = path.join(fixture(), "artifacts");
    const claimDir = path.join(source, "claims", "a".repeat(64));
    fs.mkdirSync(claimDir, { recursive: true });
    fs.symlinkSync(path.join(source, "agent_output.json"), path.join(claimDir, "aw-test.patch"));

    const artifacts = require("./threat_artifacts.cjs").loadArtifacts(source, { expandBundles: false });
    expect(artifacts.patches.readable).toBe(false);
    expect(artifacts.warnings).toContainEqual(expect.objectContaining({ field: "patch", message: expect.stringContaining("Unable to inspect") }));
  });
});

describe("eligibility after runner staging", () => {
  it.each([
    ["copilot", "empty output", [false, false, false]],
    ["claude", "comment memory", [true, true, false]],
    ["codex", "unstaged patch", [false, true, true]],
  ])("%s: %s", (convention, scenario, eligible) => {
    const root = fixture();
    const source = path.join(root, "artifacts");
    fs.writeFileSync(path.join(source, "agent_output.json"), "");
    fs.writeFileSync(path.join(source, "aw-prompts/prompt-import-tree.json"), "{}");
    if (scenario === "comment memory") {
      fs.mkdirSync(path.join(source, "comment-memory"));
      fs.writeFileSync(path.join(source, "comment-memory/prior.md"), "prior comment");
    }
    const env = { ...process.env, HAS_PATCH: String(scenario === "unstaged patch"), GH_AW_DETECTION_CONTINUE_ON_WARNING: "true", GH_AW_DETECTION_CONTINUE_ON_ERROR: "true" };
    const activation = path.join(root, "activation");
    fs.mkdirSync(activation);
    fs.renameSync(path.join(source, "aw-prompts"), path.join(activation, "aw-prompts"));
    const stage = run(root, "bash", [path.join(__dirname, "../sh/prepare_threat_detection_files.sh"), activation, source], env);
    expect(stage.status, stage.stderr).toBe(0);
    const command = path.join(root, "fixture-reviewer");
    fs.writeFileSync(
      command,
      `#!/bin/sh
set -eu
cat >/dev/null
printf '%s\\n' "$THREAT_DETECTION_ELIGIBLE_PROMPT_INJECTION" "$THREAT_DETECTION_ELIGIBLE_SECRET_LEAK" "$THREAT_DETECTION_ELIGIBLE_MALICIOUS_PATCH" > "$FIXTURE_ELIGIBILITY"
exec threat_detection_result --prompt-injection=false --secret-leak=false --malicious-patch=false
`
    );
    fs.writeFileSync(path.join(root, "launch.json"), JSON.stringify({ command, convention, mode: "direct" }));
    const verdict = path.join(source, "threat-detection/detection_result.json");
    const detect = run(root, process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "launch.json", "--output", verdict, path.join(source, "threat-detection-inputs")], {
      ...env,
      FIXTURE_ELIGIBILITY: path.join(root, "eligibility"),
    });
    expect(detect.status, detect.stderr).toBe(0);
    expect(fs.readFileSync(path.join(root, "eligibility"), "utf8").trim().split("\n")).toEqual(eligible.map(String));
    const warnings = JSON.parse(fs.readFileSync(verdict, "utf8")).warnings;
    if (scenario === "unstaged patch") expect(warnings).toContainEqual(expect.objectContaining({ field: "patch", message: expect.stringContaining("HAS_PATCH=true") }));
    expect(warnings.map(warning => warning.field)).toEqual(scenario === "unstaged patch" ? ["agent_output", "patch"] : ["agent_output"]);
    const output = path.join(root, "github-output");
    const host = run(root, process.execPath, [path.join(__dirname, "conclude_threat_detection.cjs"), verdict], { ...env, RUN_DETECTION: "true", GITHUB_OUTPUT: output });
    expect(host.status, host.stderr).toBe(0);
    expect(fs.readFileSync(output, "utf8").split("\n")).toEqual(expect.arrayContaining(["success=true", "conclusion=success"]));
  });
});

it("runs an imported harness with literal argv and consumes only its corrected verdict", () => {
  const root = fixture();
  const actions = path.join(root, "gh-aw/actions");
  fs.mkdirSync(actions, { recursive: true });
  fs.writeFileSync(
    path.join(actions, "pydantic-ai_harness.cjs"),
    `
const fs = require("node:fs");
const { spawnSync } = require("node:child_process");
const assert = require("node:assert/strict");
assert.deepEqual(process.argv.slice(2), ["python3", "-m", "fixture.harness"]);
assert.equal(process.cwd(), process.env.GH_AW_ENGINE_CWD);
assert.ok(process.cwd().includes("threat-harness-"));
assert.equal(fs.readFileSync(".fixture/config.json", "utf8"), '{"private":true}');
assert.match(fs.readFileSync(process.env.GH_AW_PROMPT, "utf8"), /threat_detection_result/);
const report = patch => spawnSync("threat_detection_result", ["--prompt-injection=false", "--secret-leak=true", "--malicious-patch=" + patch, "--reason=fixture evidence"], {encoding:"utf8"});
const rejected = report(true);
assert.notEqual(rejected.status, 0);
assert.match(rejected.stderr, /not eligible/);
assert.ok(!Object.hasOwn(process.env, "THREAT_DETECTION_RESULT_FILE"));
assert.equal(report(false).status, 0);
`
  );
  const env = {
    ...process.env,
    RUNNER_TEMP: root,
    GH_AW_DETECTION_CONTINUE_ON_ERROR: "false",
    GH_AW_MODEL_DETECTION_PYDANTIC_AI: "provider/model",
  };
  const stage = run(
    root,
    process.execPath,
    [
      path.join(__dirname, "stage_threat_detection_runtime.cjs"),
      "pydantic-ai",
      Buffer.from(JSON.stringify(["python3", "-m", "fixture.harness"])).toString("base64"),
      Buffer.from(JSON.stringify([{ path: ".fixture/config.json", content: '{"private":true}' }])).toString("base64"),
    ],
    env
  );
  expect(stage.status, stage.stderr).toBe(0);
  expect(JSON.parse(fs.readFileSync(path.join(root, "gh-aw/threat-detection-runtime/launch.json"), "utf8")).model).toBe("provider/model");
  const detect = run(root, process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "gh-aw/threat-detection-runtime/launch.json", "--output", "verdict.json", "artifacts"], env);
  expect(detect.status, detect.stderr).toBe(1);
  expect(detect.stderr).toContain("[imported-harness] Detection harness started");
  const output = path.join(root, "github-output");
  const host = run(root, process.execPath, [path.join(__dirname, "conclude_threat_detection.cjs"), "verdict.json"], { ...env, RUN_DETECTION: "true", GITHUB_OUTPUT: output });
  expect(host.status).toBe(1);
  expect(fs.readFileSync(output, "utf8").split("\n")).toEqual(expect.arrayContaining(["reason=threat_detected", "threat_kinds=secret_leak"]));
});

it.skipIf(process.platform === "win32")("stages and runs Pi detection with its provider-qualified model and reporting tool", () => {
  const root = fixture();
  const actions = path.join(root, "gh-aw/actions");
  fs.mkdirSync(actions, { recursive: true });
  fs.writeFileSync(
    path.join(actions, "threat_pi.cjs"),
    `
    const fs = require("node:fs");
    if (process.env.GH_AW_PI_MODEL !== "openrouter/vendor/model") throw new Error("Model was changed");
    if (process.env.GH_AW_LLM_PROVIDER !== "openai") throw new Error("Provider was changed");
    if (!fs.readFileSync(process.env.GH_AW_PROMPT, "utf8").includes("threat_detection_result")) throw new Error("Wrong prompt");
    require("node:child_process").execFileSync("threat_detection_result", ["--prompt-injection=false", "--secret-leak=false", "--malicious-patch=false"]);
  `
  );
  const env = { ...process.env, RUNNER_TEMP: root, GH_AW_PI_MODEL: "openrouter/vendor/model", GH_AW_LLM_PROVIDER: "openai" };
  const stage = run(root, process.execPath, [path.join(__dirname, "stage_threat_detection_runtime.cjs"), "pi"], env);
  expect(stage.status, stage.stderr).toBe(0);
  const launch = JSON.parse(fs.readFileSync(path.join(root, "gh-aw/threat-detection-runtime/launch.json"), "utf8"));
  expect(launch.convention).toBe("pi");
  expect(launch.args).toEqual([path.join(actions, "threat_pi.cjs")]);
  expect(launch.model).toBe("openrouter/vendor/model");
  const detect = run(root, process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "gh-aw/threat-detection-runtime/launch.json", "--output", "verdict.json", "artifacts"], env);
  expect(detect.status, detect.stderr).toBe(0);
  expect(detect.stderr).toContain("[pi-harness] Detection harness started");
  expect(JSON.parse(fs.readFileSync(path.join(root, "verdict.json"), "utf8")).secret_leak).toBe(false);
});

it("does not publish an imported report when the engine exits unsuccessfully", () => {
  const root = fixture();
  const actions = path.join(root, "gh-aw/actions");
  fs.mkdirSync(actions, { recursive: true });
  fs.writeFileSync(
    path.join(actions, "test-engine_harness.cjs"),
    `const { spawnSync } = require("node:child_process");
const result = spawnSync("threat_detection_result", ["--prompt-injection=false", "--secret-leak=false", "--malicious-patch=false"], { encoding: "utf8" });
if (result.status !== 0) process.exit(2);
process.exit(1);`
  );
  const env = { ...process.env, RUNNER_TEMP: root, GH_AW_DETECTION_CONTINUE_ON_ERROR: "false" };
  const stage = run(root, process.execPath, [path.join(__dirname, "stage_threat_detection_runtime.cjs"), "test-engine", Buffer.from(JSON.stringify(["test"])).toString("base64")], env);
  expect(stage.status, stage.stderr).toBe(0);
  const detect = run(root, process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "gh-aw/threat-detection-runtime/launch.json", "--output", "verdict.json", "artifacts"], env);
  expect(detect.status).toBe(2);
  expect(detect.stderr).toContain("reason=engine_error exit=2");
  expect(fs.existsSync(path.join(root, "verdict.json"))).toBe(false);
});

describe("host candidate publication", () => {
  function candidate(root) {
    const file = path.join(root, "report.json");
    fs.writeFileSync(file, JSON.stringify({ prompt_injection: false, secret_leak: true, malicious_patch: false, reasons: ["fixture finding"] }));
    return file;
  }

  it("publishes a candidate when required PR artifact evidence is complete", () => {
    const root = fixture();
    fs.writeFileSync(path.join(root, "artifacts/aw-prompts/prompt-import-tree.json"), "{}");
    const output = path.join(root, "result.json");
    const child = run(root, process.execPath, [path.join(__dirname, "publish_threat_detection.cjs"), candidate(root), "artifacts", output], {
      ...process.env,
      GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT: "true",
    });

    expect(child.status, child.stderr).toBe(0);
    expect(fs.existsSync(output)).toBe(true);
  });

  it.each([
    ["missing prompt", root => fs.unlinkSync(path.join(root, "artifacts/aw-prompts/prompt.txt"))],
    ["unreadable patch", root => fs.symlinkSync("missing", path.join(root, "artifacts/aw-unreadable.patch"))],
    ["missing prompt analysis evidence", root => fs.unlinkSync(path.join(root, "artifacts/aw-prompts/prompt-import-tree.json"))],
    ["unreadable optional comment memory", root => fs.symlinkSync("aw-prompts", path.join(root, "artifacts/comment-memory"))],
    [
      "unreadable optional deferred value",
      root => {
        fs.mkdirSync(path.join(root, "artifacts/deferred-prompt-values"));
        fs.writeFileSync(path.join(root, "artifacts/deferred-prompt-values/unexpected"), "value");
      },
    ],
  ])("rejects publication when required evidence is %s", (_name, stage) => {
    const root = fixture();
    fs.writeFileSync(path.join(root, "artifacts/aw-prompts/prompt-import-tree.json"), "{}");
    stage(root);
    const output = path.join(root, "result.json");
    const child = run(root, process.execPath, [path.join(__dirname, "publish_threat_detection.cjs"), candidate(root), "artifacts", output], {
      ...process.env,
      GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT: "true",
    });

    expect(child.status).toBe(1);
    expect(fs.existsSync(output)).toBe(false);
  });

  it("rejects a clean candidate without complete artifact evidence", () => {
    const root = fixture();
    const candidate = path.join(root, "report.json");
    const output = path.join(root, "result.json");
    fs.writeFileSync(candidate, JSON.stringify({ prompt_injection: false, secret_leak: false, malicious_patch: false, reasons: [] }));
    fs.writeFileSync(path.join(root, "artifacts/agent_output.json"), "{}");
    const child = run(root, process.execPath, [path.join(__dirname, "publish_threat_detection.cjs"), candidate, "artifacts", output], { ...process.env, GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT: "true" });
    expect(child.status).toBe(1);
    expect(fs.existsSync(output)).toBe(false);
  });

  it("rejects a candidate when PR image staging is missing", () => {
    const root = fixture();
    const output = path.join(root, "result.json");
    fs.writeFileSync(path.join(root, "artifacts/aw-prompts/prompt-import-tree.json"), "{}");
    fs.writeFileSync(
      path.join(root, "artifacts/agent_output.json"),
      JSON.stringify({
        items: [
          {
            type: "create_pull_request_artifact",
            name: "Build report",
            content: "![Screenshot](screenshot.png)",
            attachments: [{ name: "screenshot.png", _issue_pr_image_ref: "aw_pr_image_0123456789abcdef01234567", _issue_pr_image_sha256: "a".repeat(64), _issue_pr_image_bytes: 128 }],
          },
        ],
      })
    );
    const child = run(root, process.execPath, [path.join(__dirname, "publish_threat_detection.cjs"), candidate(root), "artifacts", output], {
      ...process.env,
      GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT: "false",
      GH_AW_PR_ARTIFACT_IMAGES_DIR: path.join(root, "missing-stage"),
    });
    expect(child.status).toBe(1);
    expect(fs.existsSync(output)).toBe(false);
  });

  it.each(["missing", "ineligible", "symlink", "malformed"])("does not publish a %s candidate", scenario => {
    const root = fixture();
    const clean = { prompt_injection: false, secret_leak: false, malicious_patch: false, reasons: [] };
    // Files named like final outputs in the writable directory are not inputs.
    const candidate = path.join(root, "handoff/report.json");
    const decoy = path.join(root, "handoff/detection_result.json");
    fs.mkdirSync(path.dirname(candidate));
    fs.writeFileSync(decoy, JSON.stringify(clean));
    if (scenario === "symlink") fs.symlinkSync(decoy, candidate);
    if (scenario === "malformed") fs.writeFileSync(candidate, "{}");
    if (scenario === "ineligible") fs.writeFileSync(candidate, JSON.stringify({ ...clean, secret_leak: true, malicious_patch: true, reasons: ["private"] }));
    const output = path.join(root, "detection_result.json");
    const { publishCandidate } = require("./publish_threat_detection.cjs");
    expect(() => publishCandidate(candidate, path.join(root, "artifacts"), output)).toThrow();
    expect(fs.existsSync(output)).toBe(false);
    expect(fs.existsSync(path.join(root, "detection_result_full.json"))).toBe(false);
  });
});

describe("result destinations", () => {
  it("does not leave a stale conventional sidecar when full output is disabled", () => {
    const root = fixture();
    const stale = path.join(root, "result_full.json");
    fs.writeFileSync(stale, '{"reasons":["from an earlier run"]}');
    const child = run(root, process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "launch.json", "--output", "result.json", "--full-output=", "artifacts"], { ...process.env, SCENARIO: "clean" });
    expect(child.status).toBe(0);
    expect(fs.existsSync(stale)).toBe(false);
  });
  it.each(["strict-warning", "timeout"])("invalidates both old results before %s", scenario => {
    const root = fixture();
    const files = ["result.json", "result_full.json"].map(file => path.join(root, file));
    for (const file of files) fs.writeFileSync(file, '{"prompt_injection":false,"secret_leak":false,"malicious_patch":false,"reasons":[]}');
    const child = run(root, process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "launch.json", "--output", "result.json", "--engine-timeout", "150ms", "artifacts"], {
      ...process.env,
      SCENARIO: scenario,
      GH_AW_DETECTION_CONTINUE_ON_WARNING: scenario === "strict-warning" ? "false" : "true",
    });
    expect(child.status).toBe(2);
    for (const file of files) expect(fs.existsSync(file)).toBe(false);
  });
  it("rejects aliased outputs before invoking the engine", () => {
    const root = fixture();
    fs.symlinkSync(root, path.join(root, "alias"));
    const child = run(root, process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "launch.json", "--output", "result", "--full-output", "alias/result", "artifacts"], { ...process.env, SCENARIO: "clean" });
    expect(child.stderr).toContain("reason=config_error exit=2");
    expect(fs.existsSync(path.join(root, "attempts"))).toBe(false);
  });

  it.each([
    ["result", "missing/full", "result_recorded", 0],
    ["missing/public", "full", "output_write_error", 2],
  ])("distinguishes private and public write failures (%s, %s)", (redacted, full, reason, code) => {
    const root = fixture();
    const child = run(root, process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "launch.json", "--output", redacted, "--full-output", full, "artifacts"], { ...process.env, SCENARIO: "clean" });
    expect(child.stderr).toContain(`reason=${reason} exit=${code}`);
    expect(child.status).toBe(code);
  });
});
