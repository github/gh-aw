import { afterEach, beforeEach, expect, it } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const { runHarness } = require("./threat_harness.cjs");
const posixTest = it.skipIf(process.platform === "win32");
let dir;
let sink;
let capture;
const eligibility = { prompt_injection: false, secret_leak: true, malicious_patch: false };
const prompt = "private\n".repeat(32000);
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "quoted ' harness-"));
  sink = path.join(dir, "sink.json");
  capture = path.join(dir, "capture.json");
});
afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

function fixture(source, convention, options = {}) {
  const script = path.join(dir, "unfamiliar engine.cjs");
  fs.writeFileSync(script, `#!${process.execPath}\nconst fs = require("node:fs"); const env = process.env;\n${source}`, { mode: 0o700 });
  return {
    launch: { id: "different-engine-id", convention, command: script, model: "fixture-model", provider: "fixture-proxy", args: ["one arg with spaces"], env: { CAPTURE: capture, GH_AW_MAX_TURNS: "99" } },
    prompt,
    sink,
    eligibility,
    timeoutMs: 5000,
    ...options,
  };
}

posixTest.each(["copilot", "claude", "codex", "pi"])("uses resolved argv with the %s convention and binds the CLI report sink", async convention => {
  const reasons = path.join(dir, "threat-detection-reasons.json");
  fs.writeFileSync(reasons, "stale");
  const result = await runHarness(
    fixture(
      `
    const args = process.argv.slice(2);
    const file = ${JSON.stringify(convention)} === "pi" ? env.GH_AW_PROMPT : args[args.indexOf("--prompt-file")+1];
    fs.writeFileSync(env.CAPTURE, JSON.stringify({
      args, file, cwd:process.cwd(), prompt: fs.readFileSync(file, "utf8"), mode: fs.statSync(file).mode & 511,
      model: env.COPILOT_MODEL, piModel: env.GH_AW_PI_MODEL, turns: env.GH_AW_MAX_TURNS, eligible: [env.THREAT_DETECTION_ELIGIBLE_PROMPT_INJECTION, env.THREAT_DETECTION_ELIGIBLE_SECRET_LEAK, env.THREAT_DETECTION_ELIGIBLE_MALICIOUS_PATCH],
      reasons: env.THREAT_DETECTION_REASONS_FILE, stale: fs.existsSync(env.THREAT_DETECTION_REASONS_FILE)
    }));
    require("node:child_process").execFileSync("threat_detection_result", ["--result-file", env.CAPTURE + ".wrong", "--secret-leak=true", "--prompt-injection=false", "--malicious-patch=false", "--reason", "literal ' $(not-run)"], {
      env: {...env, THREAT_DETECTION_BOUND_RESULT_FILE:env.CAPTURE + ".wrong", THREAT_DETECTION_RESULT_FILE:env.CAPTURE + ".wrong"}
    });
  `,
      convention,
      { maxTurns: 7 }
    )
  );
  expect(result.error).toBeNull();
  const observed = JSON.parse(fs.readFileSync(capture));
  expect(observed).toMatchObject({ turns: "7", prompt: expect.stringContaining(prompt), mode: 0o600, reasons, stale: false, eligible: ["false", "true", "false"] });
  expect(observed.args[0]).toBe("one arg with spaces");
  if (convention === "codex") {
    expect(observed.args.slice(1, 6)).toEqual(["exec", "-c", "model=fixture-model", "-c", "model_provider=fixture-proxy"]);
    expect(observed.args).not.toContain("--dangerously-bypass-approvals-and-sandbox");
    expect(observed.args[observed.args.indexOf("--sandbox") + 1]).toBe("workspace-write");
    expect(observed.cwd).toBe(path.dirname(sink));
    expect(observed.args[observed.args.indexOf("--cd") + 1]).toBe(observed.cwd);
    expect(observed.args).not.toContain("--add-dir");
    expect(observed.args).toEqual(expect.arrayContaining(["sandbox_workspace_write.writable_roots=[]", "sandbox_workspace_write.exclude_slash_tmp=true", "sandbox_workspace_write.exclude_tmpdir_env_var=true"]));
  }
  if (convention === "claude") expect(observed.args.slice(-6, -2)).toEqual(["--model", "fixture-model", "--max-turns", "7"]);
  if (convention === "pi") {
    expect(observed.piModel).toBe("fixture-model");
    expect(observed.cwd).toBe(path.dirname(sink));
    expect(observed.args).toEqual(["one arg with spaces"]);
  }
  if (convention === "copilot") {
    expect(observed.model).toBe("fixture-model");
    expect(observed.args).toContain("--disable-builtin-mcps");
    expect(observed.args).not.toContain("--allow-all-tools");
    expect(observed.args.flatMap((arg, i) => (arg === "--allow-tool" ? [observed.args[i + 1]] : []))).toEqual([`write(${reasons})`, "shell(threat_detection_result:*)"]);
  }
  expect(fs.existsSync(observed.file)).toBe(false);
  expect(fs.existsSync(capture + ".wrong")).toBe(false);
  expect(JSON.parse(fs.readFileSync(sink)).reasons).toEqual(["literal ' $(not-run)"]);
});

posixTest("lets Pi submit findings using the literal reasons argument in its prompt", async () => {
  const policyPath = path.join(import.meta.dirname, "pi_tool_policy.cjs");
  const opts = fixture(
    `
    const prompt = fs.readFileSync(env.GH_AW_PROMPT, "utf8");
    const literal = prompt.split("\\n")[0].split("literal shell argument: ")[1];
    const command = "threat_detection_result --prompt-injection=false --secret-leak=true --malicious-patch=false --reasons-file " + literal;
    const { isPiBashAllowed } = require(${JSON.stringify(policyPath)});
    if (!isPiBashAllowed(command, ["threat_detection_result"])) throw new Error("Prompt supplied a disallowed command");
    fs.writeFileSync(env.THREAT_DETECTION_REASONS_FILE, JSON.stringify(["Secret found in artifact"]));
    require("node:child_process").execSync(command, { env });
    fs.writeFileSync(env.CAPTURE, prompt);
  `,
    "pi",
    { prompt: require("./threat_assessment_prompt.json").join("\n") }
  );
  // Exercise quoting without granting variable or command expansion.
  const privateDir = path.join(dir, "Pi's output $literal");
  fs.mkdirSync(privateDir);
  opts.sink = path.join(privateDir, "result.json");
  const result = await runHarness(opts);
  expect(result.error).toBeNull();
  expect(result.exitCode).toBe(0);
  expect(fs.readFileSync(capture, "utf8")).not.toContain('"$THREAT_DETECTION_REASONS_FILE"');
  expect(JSON.parse(fs.readFileSync(opts.sink, "utf8")).reasons).toEqual(["Secret found in artifact"]);
});

posixTest("uses the shell reporting shim with the staged AWF Codex policy", async () => {
  const opts = fixture(
    `
    fs.writeFileSync(env.CAPTURE, JSON.stringify(process.argv.slice(2)));
    require("node:child_process").execFileSync("threat_detection_result", ["--prompt-injection=false", "--secret-leak=false", "--malicious-patch=false"]);
  `,
    "codex"
  );
  opts.launch.awfCodexSandbox = true;
  expect((await runHarness(opts)).error).toBeNull();
  const args = JSON.parse(fs.readFileSync(capture, "utf8"));
  expect(args.flatMap((arg, index) => (arg === "-c" ? [args[index + 1]] : []))).toEqual(["model=fixture-model", "model_provider=fixture-proxy", "web_search=disabled"]);
  expect(args).toContain("--dangerously-bypass-approvals-and-sandbox");
  expect(args).not.toContain("--sandbox");
  expect(JSON.parse(fs.readFileSync(sink, "utf8")).secret_leak).toBe(false);
});

posixTest("grants Codex sandbox access to the detector input mount only", async () => {
  const artifactsDir = path.join(dir, "read-only inputs");
  fs.mkdirSync(artifactsDir);
  const opts = fixture(`fs.writeFileSync(env.CAPTURE, JSON.stringify(process.argv.slice(2)));`, "codex", { artifactsDir });

  expect((await runHarness(opts)).error).toBeNull();
  const args = JSON.parse(fs.readFileSync(capture, "utf8"));
  const addDirArgs = args.flatMap((arg, index) => (arg === "--add-dir" ? [args[index + 1]] : []));
  expect(addDirArgs).toEqual([artifactsDir]);
});

posixTest.each([
  ["copilot", "--attachment"],
  ["codex", "--image"],
])("attaches every image to the %s user message", async (convention, flag) => {
  const images = [path.join(dir, "first image.png"), path.join(dir, "second.png")];
  for (const image of images) fs.writeFileSync(image, "image fixture");
  const opts = fixture(`fs.writeFileSync(env.CAPTURE, JSON.stringify(process.argv.slice(2)));`, convention, { images });
  expect((await runHarness(opts)).error).toBeNull();
  const args = JSON.parse(fs.readFileSync(capture, "utf8"));
  expect(args.flatMap((arg, index) => (arg === flag ? [args[index + 1]] : []))).toEqual(images);
});

posixTest.each(["claude", "gemini", "agy", "pi", "imported"])("rejects images for the unsupported %s detector", async convention => {
  const opts = fixture(`fs.writeFileSync(env.CAPTURE, "unexpected");`, convention, { images: [path.join(dir, "image.png")] });
  expect(await runHarness(opts)).toMatchObject({ error: expect.objectContaining({ message: expect.stringContaining("Image threat detection is not supported") }) });
  expect(fs.existsSync(capture)).toBe(false);
});

posixTest("rejects images in Copilot SDK mode rather than silently dropping them", async () => {
  const opts = fixture(`fs.writeFileSync(env.CAPTURE, "unexpected");`, "copilot", { images: [path.join(dir, "image.png")] });
  opts.launch.env.COPILOT_SDK_URI = "http://127.0.0.1:1";
  expect(await runHarness(opts)).toMatchObject({ error: expect.objectContaining({ message: expect.stringContaining("Image threat detection is not supported") }) });
  expect(fs.existsSync(capture)).toBe(false);
});

posixTest("streams a large direct CLI prompt and scrubs the inherited turn limit", async () => {
  const opts = fixture(`fs.writeFileSync(env.CAPTURE, JSON.stringify({args:process.argv.slice(2), prompt:fs.readFileSync(0,"utf8"), turns:env.GH_AW_MAX_TURNS}));`, "claude");
  opts.launch.mode = "direct";
  expect((await runHarness(opts)).error).toBeNull();
  const observed = JSON.parse(fs.readFileSync(capture));
  expect(observed.prompt).toContain(prompt);
  expect(observed.args.at(-1)).toBe("-");
  expect(observed.args).not.toContain("--max-turns");
  expect(observed.turns).toBeUndefined();
});

posixTest("returns errors rather than throwing on spawn or nonzero exit", async () => {
  const opts = fixture("process.exit(27);", "codex");
  expect(await runHarness(opts)).toMatchObject({ timedOut: false, exitCode: 27, error: expect.any(Error) });
  opts.launch.command += ".absent";
  expect(await runHarness(opts)).toMatchObject({ timedOut: false, error: expect.objectContaining({ code: "ENOENT" }) });
});

posixTest("stops waiting when a complete (but potentially ineligible) report lands", async () => {
  const opts = fixture(`fs.writeFileSync(env.THREAT_DETECTION_RESULT_FILE, JSON.stringify({secret_leak:false, malicious_patch:true, prompt_injection:false, reasons:["ineligible"]})); setInterval(()=>{},1000);`, "copilot");
  opts.launch.mode = "direct";
  expect(await runHarness(opts)).toMatchObject({ timedOut: false, cancelled: false, error: null });
});

posixTest.each(["timeout", "cancel"])("terminates the engine process group on %s", async reason => {
  const controller = new AbortController();
  const opts = fixture(
    `
    const child = require("node:child_process").spawn(process.execPath, ["-e","setInterval(()=>{},1000)"], {stdio:"ignore"});
    fs.writeFileSync(env.CAPTURE,String(child.pid));
    setInterval(()=>{},1000);
  `,
    "copilot",
    { signal: controller.signal, timeoutMs: reason === "timeout" ? 1000 : 4000 }
  );
  opts.launch.mode = "direct";
  const run = runHarness(opts);
  let pid;
  try {
    await expect.poll(() => fs.existsSync(capture)).toBe(true);
    pid = Number(fs.readFileSync(capture));
    if (reason === "cancel") controller.abort();
    expect(await run).toMatchObject({ timedOut: reason === "timeout", cancelled: reason === "cancel", error: expect.any(Error) });
    // Some container init processes reap orphans lazily: zombies are no longer running.
    await expect
      .poll(() => {
        const state = require("node:child_process").spawnSync("ps", ["-p", String(pid), "-o", "stat="], { encoding: "utf8" });
        if (state.error) throw state.error;
        return state.status === 1 || state.stdout.trim().startsWith("Z");
      })
      .toBe(true);
  } finally {
    controller.abort();
    if (pid) {
      try {
        process.kill(pid, "SIGKILL");
      } catch {}
    }
    await run;
  }
});
