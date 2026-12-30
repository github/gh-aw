import { afterAll, afterEach, beforeEach, describe, it, expect, vi } from "vitest";
import { spawnSync } from "child_process";
import { createRequire } from "module";
import fs from "fs";
import os from "os";
import path from "path";

const require = createRequire(import.meta.url);
const { CYBERSECURITY_POLICY_REJECTION_PREFIX } = require("./github_provider_policy_rejection.cjs");
const { withCompilerFixtures, prepareMarkdownFixtures } = require("../../../scripts/markdown_metadata_test_adapter.cjs");
const {
  resolveClaudePromptFileArgs,
  stripPromptFileArgs,
  classifiableOutput,
  isRateLimitError,
  isAuthenticationFailedError,
  isMaxTurnsExit,
  isNoDeferredMarkerError,
  isInvalidModelError,
  isInvalidJsonBodyError,
  isConnectionRefusedError,
  hasClaudeSessionProgress,
  isSignalTerminationExitCode,
  isCrashSignalExitCode,
  crashSignalNameForExitCode,
  shouldRetryWithContinue,
  countPermissionDeniedIssues,
  hasNumerousPermissionDeniedIssues,
  extractDeniedCommands,
  buildMissingToolPermissionIssuePayload,
  resolveRetryConfig,
  resolveStartupRetryLimit,
  buildClaudeChildEnv,
  removeClaudeRoutingOverrides,
  applyClaudeSettingsEnv,
} = require("./claude_harness.cjs");

const agentTempDir = path.join(os.tmpdir(), "gh-aw/agent");
const harnessChildEnv = {
  ...process.env,
  GH_AW_HARNESS_INITIAL_DELAY_MS: "1",
  GH_AW_HARNESS_MAX_DELAY_MS: "1",
  GH_AW_SKIP_REFLECT: "true",
  GH_AW_CLAUDE_ALLOW_FRESH_RESTART: "true",
};

function makeHarnessTempDir(name) {
  fs.mkdirSync(agentTempDir, { recursive: true });
  return fs.mkdtempSync(path.join(agentTempDir, name));
}

function runHarnessWithStub({ stubScript, prompt = "fix the bug", extraArgs = [], extraEnv = {}, reflectData, awfConfig, preloadScript }) {
  const tempDir = makeHarnessTempDir("claude-harness-");
  const stubPath = path.join(tempDir, "stub.cjs");
  const promptPath = path.join(tempDir, "prompt.txt");
  const callsPath = path.join(tempDir, "calls.jsonl");
  fs.writeFileSync(stubPath, stubScript, "utf8");
  fs.writeFileSync(promptPath, prompt, "utf8");

  const awfConfigPath = path.join(tempDir, "awf-config.json");
  const env = { ...harnessChildEnv, GH_AW_TMP_DIR: tempDir, GH_AW_AWF_CONFIG_PATH: awfConfigPath, ...extraEnv, CLAUDE_HARNESS_STUB_CALLS: callsPath };
  try {
    if (awfConfig) fs.writeFileSync(awfConfigPath, JSON.stringify(awfConfig));
    const { currentMarkdownMetadata, metadataManifestFields } = require("./markdown_metadata.cjs");
    fs.mkdirSync(env.GH_AW_TMP_DIR, { recursive: true });
    fs.writeFileSync(path.join(env.GH_AW_TMP_DIR, "aw_info.json"), JSON.stringify(metadataManifestFields(currentMarkdownMetadata())));
    if (reflectData || preloadScript) {
      const preloadPath = path.join(tempDir, "reflect-fixture.cjs");
      fs.writeFileSync(preloadPath, preloadScript ?? `require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).fetchAWFReflect = async () => ({ ok: true, reflectData: ${JSON.stringify(reflectData)} });`, "utf8");
      env.NODE_OPTIONS = `${env.NODE_OPTIONS || ""} --require=${JSON.stringify(preloadPath)}`;
    }
    const result = spawnSync(process.execPath, ["claude_harness.cjs", process.execPath, stubPath, "--print", ...extraArgs, "--prompt-file", promptPath], {
      cwd: path.dirname(require.resolve("./claude_harness.cjs")),
      env,
      encoding: "utf8",
      timeout: 45000,
    });
    const calls = fs.existsSync(callsPath)
      ? fs
          .readFileSync(callsPath, "utf8")
          .trim()
          .split("\n")
          .filter(Boolean)
          .map(line => JSON.parse(line))
      : [];
    const telemetryPath = path.join(env.GH_AW_TMP_DIR, env.GH_AW_PHASE === "detection" ? "threat-detection/detection_harness_retry.json" : "agent/harness_retry.json");
    const harnessRetry = fs.existsSync(telemetryPath) ? JSON.parse(fs.readFileSync(telemetryPath, "utf8")) : null;
    return { result, calls, harnessRetry };
  } finally {
    fs.rmSync(tempDir, { recursive: true, force: true });
  }
}

describe("claude_harness.cjs", () => {
  it.each([
    { progress: true, challenge: true, retries: true },
    { progress: false, challenge: true, retries: true },
    { progress: true, challenge: false, retries: true },
    { progress: false, challenge: false, retries: false },
  ])("recovers from first-attempt errors based on progress and challenge: %j", ({ progress, challenge, retries }) => {
    const sessionId = "12345678-1234-1234-1234-123456789abc";
    const message = challenge ? "Failed to authenticate. API Error: Just a moment..." : "Authentication failed (Request ID: abc)";
    const { result, calls } = runHarnessWithStub({
      extraEnv: { GH_AW_SAFE_OUTPUTS: "", GH_AW_HARNESS_MAX_RETRIES: "1", GH_AW_LLM_PROVIDER: "anthropic" },
      stubScript: `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const firstAttempt = !fs.existsSync(callsPath);
fs.appendFileSync(callsPath, JSON.stringify(process.argv.slice(2)) + "\\n");
if (!firstAttempt) process.exit(0);
const session_id = ${JSON.stringify(sessionId)};
const text = ${JSON.stringify(message)};
if (${progress}) console.log(JSON.stringify({type:"assistant", session_id, message:{content:[{type:"text", text:"Working"}]}}));
console.log(JSON.stringify({type:"assistant", session_id, message:{model:"<synthetic>", content:[{type:"text",text}]}, error:"authentication_failed", is_api_error_message:true}));
console.log(JSON.stringify({type:"result", session_id, is_error:true, num_turns:${progress ? 45 : 0}, terminal_reason:"api_error", api_error_status:${challenge ? 403 : 401}, result:text}));
process.exit(1);`,
    });
    expect(result.status, result.stderr).toBe(retries ? 0 : 1);
    expect(calls).toHaveLength(retries ? 2 : 1);
    expect(calls[1]?.includes("--resume") ?? false).toBe(progress);
    expect(result.stderr).toContain(`isAuthenticationFailedError=${!challenge}`);
  });

  it.each([
    ["1", "2000", 2, "rate_limit_error", true],
    ["245", "60000", 1, "rate_limit_wait_exceeded", true],
    ["1", "2000", 2, "rate_limit_error", false],
    ["245", "60000", 1, "rate_limit_wait_exceeded", false],
  ])("honors Retry-After=%s within timeout budget, backoff cap=%s, attempts=%i, class=%s, GitHub=%s", (delay, cap, attempts, failureClass, github) => {
    const { result, calls, harnessRetry } = runHarnessWithStub({
      extraEnv: {
        GH_AW_SAFE_OUTPUTS: "",
        GH_AW_HARNESS_MAX_RETRIES: "1",
        GH_AW_HARNESS_MAX_DELAY_MS: cap,
        GH_AW_TIMEOUT_MINUTES: "2",
        GH_AW_LLM_PROVIDER: github ? "github" : "anthropic",
        ...(github ? { ANTHROPIC_MODEL: "claude-sonnet-5" } : {}),
      },
      ...(github ? { reflectData: { endpoints: [{ provider: "copilot", configured: true, port: 43123, models_url: "http://api-proxy:43123/models" }] } } : {}),
      stubScript: `
        const fs = require("fs");
        fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, "{}\\n");
        const attempts = fs.readFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, "utf8").trim().split("\\n").length;
        if (attempts === 1) {
          console.log(JSON.stringify({type:"result", is_error:true, result:"HTTP 429\\nRetry-After: ${delay}"}));
          console.log(JSON.stringify({type:"result", is_error:true, result:"HTTP 429"}));
          process.exit(1);
        }
      `,
    });
    expect(result.status, result.stderr).toBe(attempts === 2 ? 0 : 1);
    expect(calls).toHaveLength(attempts);
    if (failureClass) expect(harnessRetry.attempt_results[0].failure_classes).toEqual([failureClass]);
    else expect(harnessRetry.attempt_results[0].failure_classes || []).not.toContain("rate_limit_wait_exceeded");
    if (attempts === 2) expect(harnessRetry.attempt_results[1].backoff_ms).toBe(1000);
  });

  it("does not use stderr Retry-After as timing evidence", () => {
    const { result, calls, harnessRetry } = runHarnessWithStub({
      extraEnv: { GH_AW_SAFE_OUTPUTS: "", GH_AW_HARNESS_MAX_RETRIES: "1" },
      stubScript: `
        const fs = require("fs");
        fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, "{}\\n");
        if (fs.readFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, "utf8").trim().split("\\n").length === 1) {
          console.error("HTTP 429\\nRetry-After: 245");
          process.exit(1);
        }
      `,
    });
    expect(result.status, result.stderr).toBe(0);
    expect(calls).toHaveLength(2);
    expect(harnessRetry.attempt_results[0].failure_classes).not.toContain("rate_limit_wait_exceeded");
    expect(harnessRetry.attempt_results[1].backoff_ms).toBe(1);
  });

  it("handles structured permission failures without replaying work", () => {
    const directory = makeHarnessTempDir("claude-permission-output-");
    const safeOutputsPath = path.join(directory, "safe-outputs.jsonl");
    try {
      const { result, calls, harnessRetry } = runHarnessWithStub({
        extraEnv: { GH_AW_SAFE_OUTPUTS: safeOutputsPath, GH_AW_SAFEOUTPUTS_CLI: "true", GH_AW_HARNESS_MAX_RETRIES: "2" },
        stubScript: `
          const fs = require("fs");
          fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, "{}\\n");
          console.log(JSON.stringify({
            type: "result", is_error: true, result: "Tool access failed",
            permission_denials: [1, 2, 3].map(id => ({ tool_use_id: String(id), tool_input: { command: "observed command " + id } }))
          }));
          process.exit(1);
        `,
      });
      expect(result.status, result.stderr).toBe(1);
      expect(calls).toHaveLength(1);
      expect(harnessRetry.attempt_results[0].failure_classes).toContain("permission_denied");
      expect(result.stderr).toContain("classified as missing tool/permission issue");
    } finally {
      fs.rmSync(directory, { recursive: true, force: true });
    }
  });

  it("checkpoints an initial explicit resume before spawning rather than inferring a retry", () => {
    const { result, calls, harnessRetry } = runHarnessWithStub({
      extraArgs: ["--resume", "private-session"],
      extraEnv: { GH_AW_HARNESS_MAX_RETRIES: "0", GH_AW_SAFE_OUTPUTS: "" },
      stubScript: `
        const fs = require("fs");
        const path = require("path");
        const attempt = JSON.parse(fs.readFileSync(path.join(process.env.GH_AW_TMP_DIR, "agent/harness_retry.json"), "utf8")).attempt_results[0];
        fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({ strategy: attempt.strategy, outcome: attempt.outcome }) + "\\n");
      `,
    });
    expect(result.status, result.stderr).toBe(0);
    expect(calls).toEqual([{ strategy: "resume", outcome: "running" }]);
    expect(harnessRetry.attempt_results[0].strategy).toBe("resume");
    expect(JSON.stringify(harnessRetry)).not.toContain("private-session");
  });

  it.each([
    { failures: 0, exitCode: 0, attempts: 1, phase: "agent" },
    { failures: 2, exitCode: 0, attempts: 3, phase: "agent" },
    { failures: 3, exitCode: 1, attempts: 3, phase: "detection" },
  ])("persists classified retries after $failures failures in $phase", ({ failures, exitCode, attempts, phase }) => {
    const { result, harnessRetry } = runHarnessWithStub({
      extraEnv: { GH_AW_PHASE: phase, GH_AW_HARNESS_MAX_RETRIES: "2", GH_AW_SAFE_OUTPUTS: "", ANTHROPIC_MODEL: "claude-sonnet-5" },
      stubScript: `
        const fs = require("fs");
        const calls = process.env.CLAUDE_HARNESS_STUB_CALLS;
        const attempt = fs.existsSync(calls) ? fs.readFileSync(calls, "utf8").trim().split("\\n").length : 0;
        fs.appendFileSync(calls, JSON.stringify({ attempt }) + "\\n");
        console.log(JSON.stringify({ type: "system", subtype: "init", session_id: "retry-telemetry-session" }));
        console.log(JSON.stringify({ type: "assistant", session_id: "retry-telemetry-session", message: { content: [{ type: "text", text: "Working" }] } }));
        if (attempt < ${failures}) {
          console.log(JSON.stringify({ type: "result", subtype: "error_during_execution", is_error: true, result: "rate_limit_error" }));
          process.exit(1);
        }
      `,
    });
    expect(result.status, result.stderr).toBe(exitCode);
    expect(harnessRetry).toMatchObject({ attempts, exit_code: exitCode });
    expect(harnessRetry.attempt_results.map(attempt => attempt.failure_classes)).toEqual(Array.from({ length: attempts }, (_, index) => (index < failures ? ["rate_limit_error"] : [])));
    expect(harnessRetry.attempt_results.map(attempt => attempt.strategy)).toEqual(Array.from({ length: attempts }, (_, index) => (index === 0 ? "restart" : "resume")));
    expect(harnessRetry.attempt_results.map(attempt => attempt.outcome)).toEqual(Array.from({ length: attempts }, (_, index) => (index < failures ? "failure" : "success")));
    for (const [index, attempt] of harnessRetry.attempt_results.entries()) {
      expect(attempt.attempt_id).toBe(`harness:${index + 1}`);
      expect(attempt.started_at).toBeLessThanOrEqual(attempt.finished_at);
      expect(attempt.backoff_ms).toBe(index === 0 ? 0 : 1);
    }
  });

  it("records agent_time_limit_exceeded on a clean soft deadline so routing counts failure", () => {
    const { routingOutcome } = require("./routing_observation.cjs");
    const { result, harnessRetry } = runHarnessWithStub({
      extraEnv: { GH_AW_TIMEOUT_MINUTES: "0.04", GH_AW_HARNESS_MAX_RETRIES: "0", GH_AW_SAFE_OUTPUTS: "" },
      stubScript: `
        process.on("SIGTERM", () => process.exit(1));
        setInterval(() => {}, 1000);
      `,
    });
    expect(result.status).toBe(1);
    const attempt = harnessRetry.attempt_results[0];
    expect(attempt.failure_classes).toEqual(["runtime_guard", "agent_time_limit_exceeded"]);
    expect(
      routingOutcome({
        pair: "match",
        agentResult: "failure",
        harness: { outcome: attempt.outcome, failureClasses: attempt.failure_classes },
        startupFailed: false,
        execution: { categories: ["agentic_engine_timeout"], errorCodes: [] },
        proxyStatuses: [],
        refused: false,
        output: undefined,
        detection: "clean",
      })
    ).toEqual({ outcome: "failure" });
  });

  it("preserves native overloaded_error alongside agent_time_limit_exceeded when soft deadline fires so routing skips outages", () => {
    const { routingOutcome } = require("./routing_observation.cjs");
    const { result, harnessRetry } = runHarnessWithStub({
      extraEnv: { GH_AW_TIMEOUT_MINUTES: "0.04", GH_AW_HARNESS_MAX_RETRIES: "0", GH_AW_SAFE_OUTPUTS: "" },
      stubScript: `
        console.log(JSON.stringify({ type: "stream_event", event: { type: "error", error: { type: "overloaded_error", message: "Overloaded" } } }));
        process.on("SIGTERM", () => process.exit(1));
        setInterval(() => {}, 1000);
      `,
    });
    expect(result.status).toBe(1);
    expect(result.stderr).toContain("soft-timeout guard reached during execution");
    const attempt = harnessRetry.attempt_results[0];
    expect(attempt.failure_classes).toEqual(expect.arrayContaining(["runtime_guard", "agent_time_limit_exceeded", "overloaded_error"]));
    expect(
      routingOutcome({
        pair: "match",
        agentResult: "failure",
        harness: { outcome: attempt.outcome, failureClasses: attempt.failure_classes },
        startupFailed: false,
        execution: { categories: ["agentic_engine_timeout"], errorCodes: [] },
        proxyStatuses: [],
        refused: false,
        output: undefined,
        detection: "clean",
      })
    ).toEqual({ outcome: "skip", reason: "infrastructure" });
  });

  it("stops a native terminal 429 when fresh AWF reflection confirms the shared invocation cap", () => {
    const reflectData = { runs: { enabled: true, max_runs: 60, invocation_count: 60, remaining_runs: 0 } };
    const { result, calls, harnessRetry } = runHarnessWithStub({
      reflectData,
      extraEnv: { AWF_REFLECT_ENABLED: "1", GH_AW_HARNESS_MAX_RETRIES: "2", GH_AW_HARNESS_STARTUP_RETRIES: "0", GH_AW_SAFE_OUTPUTS: "" },
      stubScript: `
        const fs = require("fs");
        fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({ called: true }) + "\\n");
        console.error("429 Too Many Requests");
        process.exitCode = 1;
      `,
    });
    expect(result.status, result.stderr).toBe(1);
    expect(calls).toEqual([{ called: true }]);
    expect(harnessRetry.attempt_results[0].failure_classes).toContain("invocation_cap_exceeded");
    expect(result.stderr).toContain("AWF shared invocation budget exhausted (60/60)");
  });

  describe("threat detection model aliases", () => {
    const reflectData = {
      endpoints: [{ provider: "anthropic", configured: true, port: 10001, models: ["claude-haiku-4-5-20251001", "claude-sonnet-5"] }],
      model_aliases: { detection: ["small"], small: ["anthropic/claude-haiku-*"] },
    };
    const stubScript = `
      const fs = require("fs");
      fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({
        args: process.argv.slice(2), model: process.env.ANTHROPIC_MODEL
      }) + "\\n");
      process.stdout.write(JSON.stringify({ type: "result", subtype: "success", is_error: false, result: "done" }) + "\\n");
    `;

    it.each([{ extraArgs: ["--model", "detection"] }, { extraArgs: ["--model=detection"] }])("resolves $extraArgs before invoking Claude, including CLI overrides", ({ extraArgs }) => {
      for (const model of ["detection", "claude-sonnet-5", ""]) {
        const { result, calls } = runHarnessWithStub({
          stubScript,
          reflectData,
          extraArgs,
          extraEnv: { GH_AW_PHASE: "detection", GH_AW_LLM_PROVIDER: "anthropic", ANTHROPIC_MODEL: model, GH_AW_SAFE_OUTPUTS: "", GH_AW_HARNESS_MAX_RETRIES: "0" },
        });
        expect(result.status, result.stderr).toBe(0);
        expect(calls).toHaveLength(1);
        expect(calls[0].model).toBe("claude-haiku-4-5-20251001");
        expect(calls[0].args).toContainEqual(expect.stringContaining("claude-haiku-4-5-20251001"));
        expect(calls[0].args.join(" ")).not.toContain("detection");
      }
    });

    it.each([
      { extraArgs: [], model: "detection", resolved: "claude-haiku-4-5-20251001" },
      { extraArgs: ["--model", "claude-sonnet-5"], model: "detection", resolved: "claude-sonnet-5" },
      { extraArgs: ["--model=claude-sonnet-5"], model: "detection", resolved: "claude-sonnet-5" },
      { extraArgs: ["--", "--model", "literal-prompt"], model: "detection", resolved: "claude-haiku-4-5-20251001" },
    ])("preserves explicit models and option boundaries: $extraArgs", ({ extraArgs, model, resolved }) => {
      const { result, calls } = runHarnessWithStub({
        stubScript,
        reflectData,
        extraArgs,
        extraEnv: { GH_AW_PHASE: "detection", GH_AW_LLM_PROVIDER: "anthropic", ANTHROPIC_MODEL: model, GH_AW_SAFE_OUTPUTS: "", GH_AW_HARNESS_MAX_RETRIES: "0" },
      });
      expect(result.status, result.stderr).toBe(0);
      expect(calls).toHaveLength(1);
      expect(calls[0]).toMatchObject({ model: resolved, args: ["--print", ...extraArgs] });
    });

    it("does not launch Claude when the detection alias cannot resolve", () => {
      const { result, calls } = runHarnessWithStub({
        stubScript,
        reflectData: { ...reflectData, endpoints: [{ ...reflectData.endpoints[0], models: ["claude-sonnet-5"] }] },
        extraArgs: ["--model", "detection"],
        extraEnv: { GH_AW_PHASE: "detection", GH_AW_LLM_PROVIDER: "anthropic", ANTHROPIC_MODEL: "claude-sonnet-5", GH_AW_SAFE_OUTPUTS: "", GH_AW_HARNESS_MAX_RETRIES: "0" },
      });
      expect(result.status).not.toBe(0);
      expect(calls).toHaveLength(0);
      expect(result.stderr).toContain("detection");
    });
  });

  describe("explicit provider overrides for CLI models", () => {
    const reflectData = {
      endpoints: [{ provider: "anthropic", configured: true, port: 10001, models: ["claude-opus-5"] }],
      model_aliases: { opus: ["anthropic/claude-opus-*"] },
    };
    const stubScript = `
      const fs = require("fs");
      fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({
        args: process.argv.slice(2), model: process.env.ANTHROPIC_MODEL
      }) + "\\n");
      process.stdout.write(JSON.stringify({ type: "result", subtype: "success", is_error: false, result: "done" }) + "\\n");
    `;

    it.each([{ extraArgs: ["--model", "copilot/opus"] }, { extraArgs: ["--model=copilot/opus"] }])("resolves $extraArgs against the explicitly selected Anthropic catalog", ({ extraArgs }) => {
      const { result, calls } = runHarnessWithStub({
        stubScript,
        reflectData,
        extraArgs,
        extraEnv: {
          GH_AW_PHASE: "detection",
          GH_AW_LLM_PROVIDER: "anthropic",
          GH_AW_LLM_PROVIDER_EXPLICIT: "1",
          GH_AW_SAFE_OUTPUTS: "",
          GH_AW_HARNESS_MAX_RETRIES: "0",
        },
      });
      expect(result.status, result.stderr).toBe(0);
      expect(calls).toHaveLength(1);
      expect(calls[0]).toMatchObject({ model: "claude-opus-5" });
      expect(calls[0].args).toContainEqual(expect.stringContaining("claude-opus-5"));
      expect(calls[0].args.join(" ")).not.toContain("copilot/");
    });
  });

  describe("Copilot inference environment", () => {
    const reflectData = {
      endpoints: [
        { provider: "anthropic", configured: false, port: 10001 },
        { provider: "copilot", configured: true, port: 43123, models_url: "http://api-proxy:43123/models" },
      ],
    };

    it.each(["agent", "detection"])("sends the Copilot ID to Claude in the %s phase, including CLI model overrides", phase => {
      const stubScript = `
        const fs = require("fs");
        fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({
          args: process.argv.slice(2), model: process.env.ANTHROPIC_MODEL
        }) + "\\n");
        process.stdout.write(JSON.stringify({ type: "result", subtype: "success", is_error: false, result: "done" }) + "\\n");
      `;
      for (const extraArgs of [[], ["--model", "claude-opus-5-5"], ["--model=claude-opus-5-5"]]) {
        const { result, calls } = runHarnessWithStub({
          stubScript,
          reflectData,
          extraArgs,
          extraEnv: {
            GH_AW_PHASE: phase,
            GH_AW_LLM_PROVIDER: "github",
            ANTHROPIC_MODEL: "claude-opus-5-5",
            GH_AW_CLAUDE_SETTINGS: '{"modelOverrides":{"claude-opus-5-5":"claude-opus-5.5"}}',
            GH_AW_SAFE_OUTPUTS: "",
            GH_AW_HARNESS_MAX_RETRIES: "0",
          },
        });
        expect(result.status, result.stderr).toBe(0);
        expect(calls).toHaveLength(1);
        expect(calls[0].model).toBe("claude-opus-5.5");
        expect(calls[0].args).toEqual(["--print", ...extraArgs.map(arg => arg.replace("claude-opus-5-5", "claude-opus-5.5")), "--settings", '{"modelOverrides":{"claude-opus-5-5":"claude-opus-5.5"}}']);
      }
    });

    it("normalizes a dynamic fallback model before setting ANTHROPIC_MODEL", async () => {
      const child = await buildClaudeChildEnv(reflectData, { GH_AW_LLM_PROVIDER: "github", GH_AW_MODEL_FALLBACK: "claude-opus-5-5" }, () => {});
      expect(child.ANTHROPIC_MODEL).toBe("claude-opus-5.5");
    });

    it.each(["agent", "detection"])("supplies runtime Claude model overrides for aliases and routing in %s", phase => {
      const stubScript = `
        const fs = require("fs");
        fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({
          args: process.argv.slice(2), model: process.env.ANTHROPIC_MODEL
        }) + "\\n");
        process.stdout.write(JSON.stringify({ type: "result", subtype: "success", is_error: false, result: "done" }) + "\\n");
      `;
      for (const routed of [false, true]) {
        const reflect = {
          endpoints: [{ ...reflectData.endpoints[1], models: ["claude-opus-5.5"] }],
          ...(routed ? { routing: { status: "selected", selection: { provider: "github", model: "github-copilot/claude-opus-5.5", wire_model: "claude-opus-5.5", endpoint: "/v1/messages" } } } : {}),
        };
        const { result, calls } = runHarnessWithStub({
          stubScript,
          reflectData: reflect,
          extraEnv: { GH_AW_PHASE: phase, GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "opus", GH_AW_MODEL_ROUTING: routed ? "1" : "", GH_AW_CLAUDE_SETTINGS: "", GH_AW_SAFE_OUTPUTS: "", GH_AW_HARNESS_MAX_RETRIES: "0" },
        });
        expect(result.status, result.stderr).toBe(0);
        expect(calls[0].model).toBe("claude-opus-5.5");
        const settingsIndex = calls[0].args.indexOf("--settings");
        expect(settingsIndex).toBeGreaterThan(-1);
        expect(JSON.parse(calls[0].args[settingsIndex + 1])).toEqual({ modelOverrides: { "claude-opus-5-5": "claude-opus-5.5" } });
      }
    });

    it.each(["auto", "copilot/auto"])("starts the real harness with an unset bootstrap URL and %s resolved in environment and CLI model inputs", model => {
      const reflect = { endpoints: [{ ...reflectData.endpoints[1], models: ["gpt-6.1-sol", "claude-sonnet-5"] }] };
      const stubScript = `
        const fs = require("fs");
        fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({
          args: process.argv.slice(2), model: process.env.ANTHROPIC_MODEL, baseUrl: process.env.ANTHROPIC_BASE_URL
        }) + "\\n");
        process.stdout.write(JSON.stringify({ type: "result", subtype: "success", is_error: false, result: "done" }) + "\\n");
      `;
      for (const extraArgs of [[], ["--model", model], [`--model=${model}`]]) {
        const { result, calls } = runHarnessWithStub({
          stubScript,
          reflectData: reflect,
          extraArgs,
          extraEnv: { GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: model, GH_AW_SAFE_OUTPUTS: "", GH_AW_HARNESS_MAX_RETRIES: "0" },
        });
        expect(result.status, result.stderr).toBe(0);
        expect(calls).toHaveLength(1);
        expect(calls[0]).toMatchObject({ model: "claude-sonnet-5", baseUrl: "http://api-proxy:43123" });
        if (extraArgs.length > 0) expect(calls[0].args.join(" ")).toContain("claude-sonnet-5");
        expect(calls[0].args.join(" ")).not.toContain(model);
      }
    });

    it.each(["github", "copilot", "github-copilot", "github_models"])("routes Claude's native Messages API to the reflected Copilot endpoint for %s", async provider => {
      const env = { GH_AW_LLM_PROVIDER: provider, ANTHROPIC_MODEL: "copilot/claude-haiku-4.5", ANTHROPIC_API_KEY: "sandbox-placeholder", ANTHROPIC_BASE_URL: "http://host.docker.internal:10002" };
      const child = await buildClaudeChildEnv(reflectData, env, () => {});
      expect(child.ANTHROPIC_BASE_URL).toBe("http://api-proxy:43123");
      expect(child.ANTHROPIC_MODEL).toBe("claude-haiku-4.5");
      expect(child.ANTHROPIC_API_KEY).toBe("sandbox-placeholder");
      expect(env.ANTHROPIC_MODEL).toBe("copilot/claude-haiku-4.5");
    });

    it("does not pass execution evidence metadata to the engine child", async () => {
      const child = await buildClaudeChildEnv(
        null,
        {
          GH_AW_AWF_EXECUTION_COMPONENT: "agent",
          GH_AW_AWF_EXECUTION_EVIDENCE_FILE: "/tmp/evidence.json",
        },
        () => {}
      );

      expect(child).not.toHaveProperty("GH_AW_AWF_EXECUTION_COMPONENT");
      expect(child).not.toHaveProperty("GH_AW_AWF_EXECUTION_EVIDENCE_FILE");
    });

    it.each(["auto", "copilot/auto"])("resolves the %s environment model before native Messages inference", async model => {
      const env = { GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: model, ANTHROPIC_API_KEY: "sandbox-placeholder" };
      const reflect = { endpoints: [{ ...reflectData.endpoints[1], models: ["gpt-6.1-sol", "claude-sonnet-5", "claude-sonnet-4.6"] }] };
      const logs = [];
      const child = await buildClaudeChildEnv(reflect, env, message => logs.push(message));
      expect(child).toMatchObject({ ANTHROPIC_MODEL: "claude-sonnet-5", ANTHROPIC_BASE_URL: "http://api-proxy:43123", ANTHROPIC_API_KEY: "sandbox-placeholder" });
      expect(env.ANTHROPIC_MODEL).toBe(model);
      expect(logs.join("\n")).toContain("Claude auto model selection");
    });

    it.each(["auto", "copilot/auto"])("resolves a %s fallback without changing the provisioned Copilot route", async model => {
      const reflect = { endpoints: [{ ...reflectData.endpoints[1], models: ["claude-haiku-4.5"] }] };
      const child = await buildClaudeChildEnv(reflect, { GH_AW_LLM_PROVIDER: "github", GH_AW_MODEL_FALLBACK: model }, () => {});
      expect(child.ANTHROPIC_MODEL).toBe("claude-haiku-4.5");
    });

    it("maps native Anthropic auto to sonnet without requiring Copilot credentials or reflection", async () => {
      const env = { GH_AW_LLM_PROVIDER: "anthropic", ANTHROPIC_MODEL: "auto", ANTHROPIC_BASE_URL: "https://custom.example/anthropic" };
      expect(await buildClaudeChildEnv(null, env, () => {})).toMatchObject({ ...env, ANTHROPIC_MODEL: "sonnet" });
    });

    describe("recorded /reflect from run 38945917145", () => {
      const reflectFixtures = require("./fixtures/model_resolution_reflect.cjs");
      let tmpDir;
      beforeEach(() => {
        tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "claude-model-resolution-"));
      });
      afterEach(() => fs.rmSync(tmpDir, { recursive: true, force: true }));
      const envFor = model => ({ GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: model, GH_AW_TMP_DIR: tmpDir, GH_AW_AWF_CONFIG_PATH: path.join(tmpDir, "missing-awf-config.json") });
      const records = () => JSON.parse(fs.readFileSync(path.join(tmpDir, "agent/model-resolution.json"), "utf8"));
      const withoutModels = (reflect, pattern) => {
        const endpoint = reflect.endpoints.find(entry => entry.provider === "copilot");
        endpoint.models = endpoint.models.filter(model => !pattern.test(model));
        return reflect;
      };

      it("resolves copilot/opus to the newest live Opus", async () => {
        const logs = [];
        const child = await buildClaudeChildEnv(reflectFixtures.ddgReflect(), envFor("copilot/opus"), message => logs.push(message));
        expect(child.ANTHROPIC_MODEL).toBe("claude-opus-5.5");
        expect(child.ANTHROPIC_BASE_URL).toBe("http://api-proxy:10002");
        expect(logs.filter(line => line.startsWith("model resolution: engine=claude"))).toEqual([expect.stringContaining("configured=copilot/opus resolved=claude-opus-5.5")]);
        expect(records()).toEqual([{ engine: "claude", role: "main", configured_model: "copilot/opus", resolved_model: "claude-opus-5.5", provider: "copilot", status: "resolved", cause: null }]);
      });

      it("auto keeps its Sonnet, Opus, Haiku order", async () => {
        const reflect = reflectFixtures.ddgReflect();
        expect((await buildClaudeChildEnv(reflect, envFor("copilot/auto"), () => {})).ANTHROPIC_MODEL).toBe("claude-sonnet-5.5");
        withoutModels(reflect, /sonnet/);
        expect((await buildClaudeChildEnv(reflect, envFor("copilot/auto"), () => {})).ANTHROPIC_MODEL).toBe("claude-opus-5.5");
        withoutModels(reflect, /opus/);
        expect((await buildClaudeChildEnv(reflect, envFor("auto"), () => {})).ANTHROPIC_MODEL).toBe("claude-haiku-5.5");
      });

      // gpt-5-mini is both a built-in alias and a live id in the recorded /reflect; the
      // "absent" case removes it from a copy of the recording.
      it("a live exact id wins over an alias with the same name", async () => {
        for (const model of ["copilot/gpt-5-mini", "gpt-5-mini"]) {
          expect((await buildClaudeChildEnv(reflectFixtures.ddgReflect(), envFor(model), () => {})).ANTHROPIC_MODEL).toBe("gpt-5-mini");
          expect(records().at(-1)).toEqual({ engine: "claude", role: "main", configured_model: model, resolved_model: "gpt-5-mini", provider: "copilot", status: "exact", cause: null });
        }
        expect((await buildClaudeChildEnv(reflectFixtures.withoutCopilotModels(["gpt-5-mini"]), envFor("gpt-5-mini"), () => {})).ANTHROPIC_MODEL).toBe("gpt-5.4-mini");
      });

      it("workflow-defined alias overrides built-in", async () => {
        const reflect = reflectFixtures.withCopilotModels(["claude-opus-6"]);
        expect((await buildClaudeChildEnv(reflect, envFor("opus"), () => {})).ANTHROPIC_MODEL).toBe("claude-opus-6");
        reflect.model_aliases = { ...reflect.model_aliases, opus: ["copilot/claude-opus-5*"] };
        expect((await buildClaudeChildEnv(reflect, envFor("opus"), () => {})).ANTHROPIC_MODEL).toBe("claude-opus-5.5");
      });

      // Incomplete discovery is derived from the recorded file (models_fetch_complete: false,
      // Copilot models: null); no recorded run with this shape exists.
      it("incomplete discovery passes exact ids through and fails aliases after one refetch", async () => {
        const exact = await buildClaudeChildEnv(reflectFixtures.incompleteDiscovery(), envFor("copilot/claude-opus-5"), () => {});
        expect(exact.ANTHROPIC_MODEL).toBe("claude-opus-5");
        const refetchReflectData = vi.fn().mockResolvedValue(reflectFixtures.incompleteDiscovery());
        await expect(buildClaudeChildEnv(reflectFixtures.incompleteDiscovery(), envFor("copilot/opus"), () => {}, { refetchReflectData })).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });
        expect(refetchReflectData).toHaveBeenCalledTimes(1);
        expect(records().at(-1)).toMatchObject({ engine: "claude", configured_model: "copilot/opus", status: "failed", cause: "catalog_unavailable" });
      });
    });

    // sandbox.agent: false (no AWF): the alias map arrives through GH_AW_MODEL_ALIASES only.
    it("native Claude without AWF never launches Claude Code's own opus for a workflow-defined opus", async () => {
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "claude-no-awf-"));
      try {
        const env = {
          GH_AW_LLM_PROVIDER: "anthropic",
          ANTHROPIC_MODEL: "opus",
          GH_AW_TMP_DIR: tmpDir,
          GH_AW_AWF_CONFIG_PATH: path.join(tmpDir, "missing-awf-config.json"),
          GH_AW_MODEL_ALIASES: JSON.stringify({ opus: ["anthropic/claude-opus-4-7"] }),
        };
        await expect(buildClaudeChildEnv(null, env, () => {})).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });
        expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent/model-resolution.json"), "utf8"))).toEqual([
          { engine: "claude", role: "main", configured_model: "opus", resolved_model: null, provider: "anthropic", status: "failed", cause: "catalog_unavailable" },
        ]);
        // With /reflect, the same map resolves to the workflow's pin.
        const reflect = { endpoints: [{ provider: "anthropic", configured: true, models: ["claude-opus-4-7", "claude-opus-5"] }] };
        expect((await buildClaudeChildEnv(reflect, env, () => {})).ANTHROPIC_MODEL).toBe("claude-opus-4-7");
      } finally {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it.each(["auto", "copilot/auto"])("fails before inference when %s has no advertised Claude model", async model => {
      await expect(buildClaudeChildEnv({ endpoints: [{ ...reflectData.endpoints[1], models: ["gpt-6.1-sol"] }] }, { GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: model }, () => {})).rejects.toThrow("requires an advertised Claude");
    });

    it.each([undefined, null, { endpoints: [{ provider: "anthropic", configured: true, port: 10001 }] }, { endpoints: [{ provider: "copilot", configured: false, port: 10002 }] }])(
      "fails closed without a configured reflected Copilot endpoint",
      async reflect => {
        await expect(buildClaudeChildEnv(reflect, { GH_AW_LLM_PROVIDER: "github", ANTHROPIC_BASE_URL: "https://api.anthropic.com" }, () => {})).rejects.toThrow("configured Copilot endpoint");
      }
    );

    it("preserves the Anthropic environment when reflection is unavailable", async () => {
      const env = { GH_AW_LLM_PROVIDER: "anthropic", ANTHROPIC_MODEL: "claude-haiku-4.5", ANTHROPIC_BASE_URL: "https://custom.example/anthropic" };
      expect(await buildClaudeChildEnv(undefined, env, () => {})).toMatchObject(env);
    });

    it("normalizes a dynamically selected fallback model on the provisioned route", async () => {
      const child = await buildClaudeChildEnv(reflectData, { GH_AW_LLM_PROVIDER: "github", GH_AW_MODEL_FALLBACK: "copilot/claude-sonnet-4.6" }, () => {});
      expect(child.ANTHROPIC_MODEL).toBe("claude-sonnet-4.6");
    });

    it("rejects a dynamic provider switch without provisioning Copilot credentials", async () => {
      await expect(buildClaudeChildEnv(null, { ANTHROPIC_MODEL: "copilot/claude-haiku-4.5" }, () => {})).rejects.toThrow("engine.model-provider: github");
    });

    it("preserves explicit provider overrides and custom Anthropic model slugs", async () => {
      const env = { GH_AW_LLM_PROVIDER: "anthropic", GH_AW_LLM_PROVIDER_EXPLICIT: "1", ANTHROPIC_MODEL: "copilot/claude-sonnet-4-6", ANTHROPIC_BASE_URL: "https://custom.example/anthropic" };
      expect(await buildClaudeChildEnv(null, env, () => {})).toMatchObject({ ANTHROPIC_MODEL: "claude-sonnet-4-6", ANTHROPIC_BASE_URL: env.ANTHROPIC_BASE_URL });
      expect(await buildClaudeChildEnv(null, { ANTHROPIC_MODEL: "anthropic/custom-model" }, () => {})).toMatchObject({ ANTHROPIC_MODEL: "anthropic/custom-model" });
    });
  });

  describe("compaction before a long-context price jump", () => {
    // Prices and thresholds as AWF v0.30.4 published them for run 52643950054.
    const reflectData = {
      models_fetch_complete: true,
      endpoints: [
        {
          provider: "copilot",
          configured: true,
          port: 10002,
          base_url: "http://api-proxy:10002",
          models: ["claude-haiku-5.5", "claude-sonnet-5.5"],
          model_metadata: [
            { id: "claude-haiku-5.5", pricing: { default: { input: 0.1, threshold: 100000 }, long_context: { input: 0.5, threshold: 936000 } } },
            { id: "claude-sonnet-5.5", pricing: { default: { input: 2, threshold: 200000 }, long_context: { input: 2, threshold: 936000 } } },
          ],
        },
      ],
    };
    const record = "compaction_ceilings: copilot/claude-haiku-5.5=100000";
    const haiku = { ANTHROPIC_MODEL: "claude-haiku-5.5" };
    const settingsDir = makeHarnessTempDir("claude-settings-");
    fs.writeFileSync(path.join(settingsDir, "settings.json"), '{"autoCompactWindow":300000}');
    afterAll(() => fs.rmSync(settingsDir, { recursive: true, force: true }));

    it.each([
      ["sets the window on a model whose price rises", haiku, [], "113000", record],
      ["sets the window next to unrelated Claude settings", haiku, ["--settings", '{"theme":"dark"}'], "113000", record],
      ["keeps the default when the long-context price is the same", { ANTHROPIC_MODEL: "claude-sonnet-5.5" }, [], null, null],
      ["keeps the default for a model without published prices", { ANTHROPIC_MODEL: "claude-opus-5" }, [], null, null],
      ["keeps the default in threat detection", { ...haiku, GH_AW_PHASE: "detection" }, [], null, null],
      ["keeps a window from engine.env", { ...haiku, CLAUDE_CODE_AUTO_COMPACT_WINDOW: "300000" }, [], "300000", null],
      ["keeps a percentage from engine.env", { ...haiku, CLAUDE_AUTOCOMPACT_PCT_OVERRIDE: "50" }, [], null, null],
      ["keeps a window from the last inline settings", haiku, ["--settings", '{"theme":"dark"}', '--settings={"autoCompactWindow":300000}'], null, null],
      ["keeps a window from a settings file in Claude's directory", { ...haiku, GH_AW_ENGINE_CWD: settingsDir }, ["--settings", "settings.json"], null, null],
    ])("%s", (_name, extraEnv, extraArgs, window, expectedRecord) => {
      const { result, calls } = runHarnessWithStub({
        reflectData,
        extraArgs,
        extraEnv: { GH_AW_SAFE_OUTPUTS: "", GH_AW_LLM_PROVIDER: "github", ...extraEnv },
        stubScript: `require("fs").appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({ window: process.env.CLAUDE_CODE_AUTO_COMPACT_WINDOW ?? null }) + "\\n");
console.log(JSON.stringify({ type: "result", subtype: "success", result: "done" }));`,
      });
      expect(result.status, result.stderr).toBe(0);
      expect(calls).toEqual([{ window }]);
      const statuses = result.stdout.split("\n").filter(line => line.includes('"subtype":"status"'));
      const events = require("./claude_session.cjs").normalizeClaudeSession(statuses.map(line => JSON.parse(line)));
      expect(events.map(event => [event.type, event.data.message])).toEqual(expectedRecord ? [["session.info", expectedRecord]] : []);
    });
  });

  describe("AWF model routing", () => {
    const routedReflect = {
      endpoints: [{ provider: "github", configured: true, port: 43123, base_url: "http://api-proxy:43123", models: ["claude-opus-5"] }],
      routing: {
        status: "selected",
        selection: { provider: "github", model: "github-copilot/claude-opus-5", wire_model: "claude-opus-5", effort: "xhigh", endpoint: "/v1/messages" },
      },
    };
    const routedReflectWithResponses = {
      ...routedReflect,
      endpoints: [{ ...routedReflect.endpoints[0], routing_models: [{ model_id: "claude-opus-5", candidate_metadata_complete: true, supported_endpoints: ["/responses", "/v1/messages"] }] }],
      routing: { ...routedReflect.routing, selection: { ...routedReflect.routing.selection, effort: "max", endpoint: "/responses" } },
    };

    it("applies the routed model and effort and removes fixed overrides", async () => {
      const messages = [];
      const env = {
        GH_AW_MODEL_ROUTING: "1",
        GH_AW_LLM_PROVIDER: "github",
        ANTHROPIC_MODEL: "fixed-model",
        CLAUDE_CODE_EFFORT_LEVEL: "low",
        GH_AW_MODEL_FALLBACK: "fallback-model",
      };
      const child = await buildClaudeChildEnv(routedReflect, env, message => messages.push(message));
      expect(child).toMatchObject({ ANTHROPIC_MODEL: "claude-opus-5", CLAUDE_CODE_EFFORT_LEVEL: "xhigh" });
      expect(child.GH_AW_MODEL_FALLBACK).toBeUndefined();
      expect(messages).toContain("inference routing: mode=awf-routed model=claude-opus-5 effort=xhigh endpoint=/v1/messages");
      expect(removeClaudeRoutingOverrides(["--model", "fixed", "--effort=low", "--print"])).toEqual(["--print"]);
    });

    it("reconciles Responses to Messages for a legacy lock without endpoint constraints", async () => {
      const messages = [];
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "claude-routing-outcome-"));
      try {
        fs.writeFileSync(path.join(tmpDir, "awf-config.json"), JSON.stringify({ apiProxy: { routing: {} } }));
        const child = await buildClaudeChildEnv(routedReflectWithResponses, { GH_AW_MODEL_ROUTING: "1", GH_AW_LLM_PROVIDER: "github", GH_AW_TMP_DIR: tmpDir }, message => messages.push(message));
        expect(child).toMatchObject({ ANTHROPIC_MODEL: "claude-opus-5", CLAUDE_CODE_EFFORT_LEVEL: "max" });
        expect(messages[0]).toContain("endpoint=/v1/messages selected_endpoint=/responses");
        expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent", "awf-routing-outcome.json"), "utf8"))).toMatchObject({
          endpoint: "/v1/messages",
          selected_endpoint: "/responses",
        });
      } finally {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("starts on constrained Messages but refuses Responses even when the model also supports Messages", () => {
      const stubScript = `
        const fs = require("fs");
        fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({
          args: process.argv.slice(2), model: process.env.ANTHROPIC_MODEL, effort: process.env.CLAUDE_CODE_EFFORT_LEVEL
        }) + "\\n");
        process.stdout.write(JSON.stringify({ type: "result", subtype: "success", is_error: false, result: "done" }) + "\\n");
      `;
      const awfConfig = { apiProxy: { routing: { endpoints: ["/v1/messages"] } } };
      const success = runHarnessWithStub({
        stubScript,
        reflectData: routedReflect,
        awfConfig,
        extraArgs: ["--model", "fixed-model", "--effort", "low"],
        extraEnv: { GH_AW_MODEL_ROUTING: "1", GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "fixed-model", GH_AW_SAFE_OUTPUTS: "", GH_AW_HARNESS_MAX_RETRIES: "0" },
      });
      expect(success.result.status, success.result.stderr).toBe(0);
      expect(success.calls[0]).toMatchObject({ model: "claude-opus-5", effort: "xhigh" });
      expect(success.calls[0].args).not.toContain("fixed-model");
      expect(success.calls[0].args).not.toContain("--effort");
      expect(success.result.stderr).toContain("endpoint=/v1/messages");
      expect(success.result.stderr).not.toContain("selected_endpoint=");

      const mismatch = runHarnessWithStub({
        stubScript,
        reflectData: routedReflectWithResponses,
        awfConfig,
        extraEnv: { GH_AW_MODEL_ROUTING: "1", GH_AW_LLM_PROVIDER: "github", GH_AW_SAFE_OUTPUTS: "" },
      });
      expect(mismatch.result.status).not.toBe(0);
      expect(mismatch.result.stderr).toContain("selected endpoint /responses, which is not supported by this engine; refusing to start Claude");
      expect(mismatch.calls).toHaveLength(0);
    });

    it.each([
      [{ endpoints: routedReflect.endpoints, routing: { status: "pending" } }, "pending"],
      [{ endpoints: routedReflect.endpoints, routing: { ...routedReflect.routing, selection: { ...routedReflect.routing.selection, endpoint: "/responses" } } }, "candidate metadata is incomplete"],
      [{ ...routedReflect, endpoints: [{ ...routedReflect.endpoints[0], models: ["gpt-5.6-sol"] }] }, "unavailable Copilot wire model"],
    ])("fails closed when routing is invalid: %s", async (reflect, error) => {
      await expect(buildClaudeChildEnv(reflect, { GH_AW_MODEL_ROUTING: "1", GH_AW_LLM_PROVIDER: "github" }, () => {})).rejects.toThrow(error);
    });

    describe("native Anthropic routing", () => {
      // Real-shaped AWF /reflect for apiProxy.routing.provider: anthropic. routing_models follow
      // buildRoutingModelMetadata: the maintained claude-sonnet-5 family (protocol-name
      // endpoints, low..max, 1M tokens); Haiku has no maintained routing effort metadata.
      const sonnetMetadata = modelId => ({
        model_id: modelId,
        source: "maintained",
        supported_endpoints: ["messages"],
        supported_reasoning_efforts: ["low", "medium", "high", "max"],
        context_window_tokens: 1000000,
        candidate_metadata_complete: true,
      });
      const nativeReflect = () => ({
        endpoints: [
          { provider: "openai", port: 10000, base_url: "http://api-proxy:10000", configured: false, models: null, routing_models: null, models_url: "http://api-proxy:10000/v1/models" },
          {
            provider: "anthropic",
            port: 10001,
            base_url: "http://api-proxy:10001",
            configured: true,
            models: ["claude-haiku-4-5", "claude-sonnet-5", "claude-sonnet-5-5"],
            routing_models: [
              { model_id: "claude-haiku-4-5", source: "incomplete", supported_endpoints: [], supported_reasoning_efforts: null, context_window_tokens: null, candidate_metadata_complete: false },
              sonnetMetadata("claude-sonnet-5"),
              sonnetMetadata("claude-sonnet-5-5"),
            ],
            models_url: "http://api-proxy:10001/v1/models",
          },
        ],
        routing: {
          status: "selected",
          selection: { provider: "anthropic", model: "anthropic/claude-sonnet-5-5", wire_model: "claude-sonnet-5-5", effort: "high", endpoint: "/v1/messages" },
        },
      });
      const withSelection = (selection, reflect = nativeReflect()) => ({ ...reflect, routing: { ...reflect.routing, selection: { ...reflect.routing.selection, ...selection } } });
      const withAnthropicEndpoint = (changes, reflect = nativeReflect()) => ({ ...reflect, endpoints: [reflect.endpoints[0], { ...reflect.endpoints[1], ...changes }] });

      it("prices a separate native baseline without changing the routed Claude launch", async () => {
        const { persistModelConfigBaseline, projectModelConfig, estimateBaseline } = require("./routing_analytics.cjs");
        const root = fs.mkdtempSync(path.join(os.tmpdir(), "claude-baseline-"));
        try {
          const env = { GH_AW_TMP_DIR: root, GH_AW_MODEL_ROUTING: "1", GH_AW_LLM_PROVIDER: "anthropic", AWF_REFLECT_ENABLED: "1", CLAUDE_CODE_EFFORT_LEVEL: "unset" };
          const infoPath = path.join(root, "aw_info.json");
          fs.writeFileSync(infoPath, JSON.stringify({ engine_id: "claude", model: "agent", model_config: { routing: { enabled: true, requested: "router/balanced", provider: "anthropic" } } }));
          const reflect = { ...nativeReflect(), model_selector: { endpoint: "/select-model" }, baseline_pricing: true };
          fs.mkdirSync(path.join(root, "agent"));
          fs.writeFileSync(path.join(root, "agent/awf-reflect.json"), JSON.stringify(reflect));
          const fetchImpl = vi
            .fn()
            .mockResolvedValueOnce(Response.json({ status: "selected", provider: "anthropic", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: null }))
            .mockResolvedValueOnce(new Response(null, { status: 204 }));
          const child = await buildClaudeChildEnv(reflect, env, vi.fn(), { fetchImpl });
          expect(child).toMatchObject({ ANTHROPIC_MODEL: "claude-sonnet-5-5", CLAUDE_CODE_EFFORT_LEVEL: "high" });
          expect(fetchImpl).toHaveBeenCalledTimes(2);
          expect(JSON.parse(fetchImpl.mock.calls[0][1].body)).toEqual({ provider: "anthropic", endpoints: ["/v1/messages"], candidate_models: ["claude-*"], supported_efforts: [] });
          expect(JSON.parse(fetchImpl.mock.calls[1][1].body)).toEqual({ provider: "anthropic", model: "claude-sonnet-5" });
          expect(fs.existsSync(path.join(root, "agent/model-resolution.json"))).toBe(false);
          persistModelConfigBaseline(env);
          const config = projectModelConfig(JSON.parse(fs.readFileSync(infoPath, "utf8")).model_config);
          expect(config.baselineModel).toBe("claude-sonnet-5");
          const routing = [{ stage: "request", request_id: "main", provider: "anthropic", routed: "as_selected", requested_model: "claude-sonnet-5-5" }];
          const tokenUsage = [{ provider: "anthropic", request_id: "main", input_tokens: 1000, output_tokens: 100, baseline_model: "claude-sonnet-5", baseline_ai_credits: 0.45 }];
          expect(estimateBaseline({ config, routing, tokenUsage })).toMatchObject({ complete: true, pricedRequests: 1, aic: 0.45 });
        } finally {
          fs.rmSync(root, { recursive: true, force: true });
        }
      });

      it("does not use the generic model fallback instead of Claude's authored default baseline", async () => {
        const { persistModelConfigBaseline } = require("./routing_analytics.cjs");
        const root = fs.mkdtempSync(path.join(os.tmpdir(), "claude-default-baseline-"));
        try {
          const env = {
            GH_AW_TMP_DIR: root,
            GH_AW_MODEL_ROUTING: "1",
            GH_AW_LLM_PROVIDER: "anthropic",
            GH_AW_MODEL_FALLBACK: "claude-sonnet-5",
            GH_AW_MODEL_ALIASES: JSON.stringify({ "": ["anthropic/claude-haiku-4-5"] }),
            AWF_REFLECT_ENABLED: "1",
          };
          const infoPath = path.join(root, "aw_info.json");
          fs.writeFileSync(infoPath, JSON.stringify({ engine_id: "claude", model: "agent", model_config: { routing: { enabled: true, provider: "anthropic" } } }));
          const reflect = nativeReflect();
          fs.mkdirSync(path.join(root, "agent"));
          fs.writeFileSync(path.join(root, "agent/awf-reflect.json"), JSON.stringify(reflect));

          await buildClaudeChildEnv(reflect, env, vi.fn(), { fetchImpl: vi.fn() });
          persistModelConfigBaseline(env);
          expect(JSON.parse(fs.readFileSync(infoPath, "utf8")).model_config.baseline_model).toBe("claude-haiku-4-5");
        } finally {
          fs.rmSync(root, { recursive: true, force: true });
        }
      });

      it("native Anthropic selection applies model, effort, and Messages endpoint", async () => {
        for (const providerEnv of [{ GH_AW_LLM_PROVIDER: "anthropic", GH_AW_LLM_PROVIDER_EXPLICIT: "1" }, { GH_AW_LLM_PROVIDER: "anthropic" }, {}]) {
          const messages = [];
          const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "claude-native-routing-"));
          try {
            const env = { ...providerEnv, GH_AW_MODEL_ROUTING: "1", GH_AW_TMP_DIR: tmpDir, ANTHROPIC_MODEL: "fixed-model", CLAUDE_CODE_EFFORT_LEVEL: "low" };
            const child = await buildClaudeChildEnv(nativeReflect(), env, message => messages.push(message));
            expect(child).toMatchObject({ ANTHROPIC_MODEL: "claude-sonnet-5-5", CLAUDE_CODE_EFFORT_LEVEL: "high", ANTHROPIC_BASE_URL: "http://api-proxy:10001" });
            expect(messages).toContain("inference routing: mode=awf-routed model=claude-sonnet-5-5 effort=high endpoint=/v1/messages");
            expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent", "awf-routing-outcome.json"), "utf8"))).toMatchObject({
              status: "selected",
              wire_model: "claude-sonnet-5-5",
              endpoint: "/v1/messages",
              selected_endpoint: "/v1/messages",
              effort: "high",
              applied_effort: "high",
            });
          } finally {
            fs.rmSync(tmpDir, { recursive: true, force: true });
          }
        }
      });

      it.each([
        ["wrong provider", withSelection({ provider: "copilot", model: "github-copilot/claude-sonnet-5.5", wire_model: "claude-sonnet-5-5" }), "native routing does not cross providers"],
        [
          "absent native endpoint",
          {
            ...nativeReflect(),
            endpoints: [
              { provider: "copilot", port: 10002, base_url: "http://api-proxy:10002", configured: true, models: ["claude-sonnet-5-5"], routing_models: [{ ...sonnetMetadata("claude-sonnet-5-5"), supported_endpoints: ["/v1/messages"] }] },
            ],
          },
          "no configured anthropic endpoint",
        ],
        ["unconfigured native endpoint", withAnthropicEndpoint({ configured: false }), "no configured anthropic endpoint"],
        ["unavailable model", withSelection({ model: "anthropic/claude-opus-5", wire_model: "claude-opus-5" }), "unavailable anthropic wire model claude-opus-5"],
        ["incomplete Haiku metadata", withSelection({ model: "anthropic/claude-haiku-4-5", wire_model: "claude-haiku-4-5", effort: null }), "candidate metadata is incomplete"],
        [
          "incompatible endpoint",
          withSelection({ endpoint: "/chat/completions" }, withAnthropicEndpoint({ routing_models: [{ ...sonnetMetadata("claude-sonnet-5-5"), supported_endpoints: ["chat_completions"] }] })),
          "none compatible with this engine API [/v1/messages]",
        ],
        ["unsupported effort", withSelection({ effort: "xhigh" }), "unsupported reasoning effort xhigh for anthropic model claude-sonnet-5-5"],
      ])("rejects native selection: %s", async (_name, reflect, error) => {
        await expect(buildClaudeChildEnv(reflect, { GH_AW_MODEL_ROUTING: "1", GH_AW_LLM_PROVIDER: "anthropic" }, () => {})).rejects.toThrow(error);
      });

      it("keeps Copilot routing on GitHub when the reflection also lists a native endpoint", async () => {
        await expect(buildClaudeChildEnv(nativeReflect(), { GH_AW_MODEL_ROUTING: "1", GH_AW_LLM_PROVIDER: "github" }, () => {})).rejects.toThrow("unsupported Copilot routing selection");
        await expect(buildClaudeChildEnv(nativeReflect(), { GH_AW_MODEL_ROUTING: "1", GH_AW_LLM_PROVIDER: "openai" }, () => {})).rejects.toThrow("not supported for Claude on provider openai");
      });
    });

    it("rejects efforts Claude Code cannot represent", async () => {
      const reflect = {
        ...routedReflect,
        routing: { ...routedReflect.routing, selection: { ...routedReflect.routing.selection, effort: "minimal" } },
      };
      await expect(buildClaudeChildEnv(reflect, { GH_AW_MODEL_ROUTING: "1", GH_AW_LLM_PROVIDER: "github" }, () => {})).rejects.toThrow('"minimal"');
    });
  });

  describe("resolveClaudePromptFileArgs", () => {
    it("separates prompt content from child arguments", () => {
      const promptFile = path.join(os.tmpdir(), `claude-harness-prompt-${Date.now()}.txt`);
      fs.writeFileSync(promptFile, "fix the bug", "utf8");
      try {
        const result = resolveClaudePromptFileArgs(["--print", "--prompt-file", promptFile, "--output-format", "stream-json"]);
        expect(result).toEqual({ args: ["--print", "--output-format", "stream-json"], prompt: "fix the bug" });
      } finally {
        fs.rmSync(promptFile);
      }
    });

    it("reads a prompt without adding a positional argument", () => {
      const promptFile = path.join(os.tmpdir(), `claude-harness-prompt-${Date.now()}.txt`);
      fs.writeFileSync(promptFile, "my task", "utf8");
      try {
        const result = resolveClaudePromptFileArgs(["--prompt-file", promptFile]);
        expect(result).toEqual({ args: [], prompt: "my task" });
      } finally {
        fs.rmSync(promptFile);
      }
    });

    it("passes through args that have no --prompt-file", () => {
      const result = resolveClaudePromptFileArgs(["--print", "--output-format", "json"]);
      expect(result).toEqual({ args: ["--print", "--output-format", "json"], prompt: null });
    });

    it("rejects --prompt-file without a path", () => {
      expect(() => resolveClaudePromptFileArgs(["--print", "--prompt-file"])).toThrow("--prompt-file requires");
    });

    it("throws when the prompt file does not exist", () => {
      const missingFile = path.join(os.tmpdir(), `claude-harness-missing-${Date.now()}.txt`);
      expect(() => resolveClaudePromptFileArgs(["--prompt-file", missingFile])).toThrow(`--prompt-file '${missingFile}' is not readable`);
    });

    it("throws when the prompt file cannot be read (directory)", () => {
      const dir = fs.mkdtempSync(path.join(os.tmpdir(), "claude-harness-dir-"));
      try {
        expect(() => resolveClaudePromptFileArgs(["--prompt-file", dir])).toThrow(`--prompt-file '${dir}' is not readable`);
      } finally {
        fs.rmdirSync(dir);
      }
    });

    it("never puts a large prompt after variadic --mcp-config", () => {
      const promptFile = path.join(os.tmpdir(), `claude-harness-prompt-${Date.now()}.txt`);
      const longPrompt = "<system>".padEnd(5000, "x");
      fs.writeFileSync(promptFile, longPrompt, "utf8");
      try {
        const result = resolveClaudePromptFileArgs(["--mcp-config", "/tmp/mcp-servers.json", "--prompt-file", promptFile]);
        expect(result).toEqual({ args: ["--mcp-config", "/tmp/mcp-servers.json"], prompt: longPrompt });
      } finally {
        fs.rmSync(promptFile);
      }
    });
  });

  describe("stripPromptFileArgs", () => {
    it("removes --prompt-file and its path argument", () => {
      const result = stripPromptFileArgs(["--print", "--prompt-file", "/tmp/prompt.txt", "--output-format", "json"]);
      expect(result).toEqual(["--print", "--output-format", "json"]);
    });

    it("passes through args with no --prompt-file", () => {
      const result = stripPromptFileArgs(["--print", "--output-format", "json"]);
      expect(result).toEqual(["--print", "--output-format", "json"]);
    });

    it("keeps a trailing --prompt-file with no following path (edge case)", () => {
      // When --prompt-file has no path, both resolveClaudePromptFileArgs (logs warning)
      // and stripPromptFileArgs leave it in place, so --continue retries also see it.
      const result = stripPromptFileArgs(["--print", "--prompt-file"]);
      expect(result).toEqual(["--print", "--prompt-file"]);
    });

    it("removes --prompt-file at the start", () => {
      const result = stripPromptFileArgs(["--prompt-file", "/tmp/prompt.txt", "--print"]);
      expect(result).toEqual(["--print"]);
    });
  });

  describe("isMaxTurnsExit", () => {
    it('returns true for a JSON result with "subtype":"error_max_turns"', () => {
      const output = '{"type":"result","subtype":"error_max_turns","is_error":true,"num_turns":13,' + '"terminal_reason":"max_turns","errors":["Reached maximum number of turns (12)"]}';
      expect(isMaxTurnsExit(output)).toBe(true);
    });

    it("returns true when subtype has extra whitespace around the colon", () => {
      expect(isMaxTurnsExit('"subtype" : "error_max_turns"')).toBe(true);
    });

    it("returns false for an overloaded_error output", () => {
      expect(isMaxTurnsExit('{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}')).toBe(false);
    });

    it("returns false for a rate_limit_error output", () => {
      expect(isMaxTurnsExit('{"type":"error","error":{"type":"rate_limit_error","message":"429 Too Many Requests"}}')).toBe(false);
    });

    it("returns false for an empty string", () => {
      expect(isMaxTurnsExit("")).toBe(false);
    });

    it("returns false for a successful result output", () => {
      expect(isMaxTurnsExit('{"type":"result","subtype":"success","is_error":false}')).toBe(false);
    });
  });

  describe("isRateLimitError", () => {
    it("returns true for stream-json api_error_status 429", () => {
      expect(isRateLimitError('{"type":"result","subtype":"success","is_error":true,"api_error_status":429}')).toBe(true);
    });

    it("returns true for stream-json request rejected 429 message", () => {
      expect(isRateLimitError("API Error: Request rejected (429) · This request would exceed your account's rate limit.")).toBe(true);
    });

    it("returns false for non-rate-limit output", () => {
      expect(isRateLimitError('{"type":"result","subtype":"success","is_error":false}')).toBe(false);
    });
  });

  describe("classifiableOutput", () => {
    it("drops user events while preserving result events and plain text", () => {
      const userEvent = JSON.stringify({ type: "user", message: { content: [{ type: "tool_result", content: "not logged in" }] } });
      const resultEvent = JSON.stringify({ type: "result", errors: ["not logged in"] });

      expect(classifiableOutput(`${userEvent}\n${resultEvent}\nplain-text error`)).toBe(`${resultEvent}\nplain-text error`);
      expect(isRateLimitError(classifiableOutput(JSON.stringify({ type: "user", result: "rate limiting" })))).toBe(false);
    });
  });

  describe("isAuthenticationFailedError", () => {
    it("returns true for authentication failed with request id", () => {
      expect(isAuthenticationFailedError("Authentication failed (Request ID: C818:3ED713:19D401B:1C446B7:69D653CA)")).toBe(true);
    });

    it('returns true for Claude Code stream-JSON "error":"authentication_failed" field', () => {
      const jsonLine = JSON.stringify({
        type: "assistant",
        error: "authentication_failed",
        message: { content: [{ type: "text", text: "Not logged in · Please run /login" }] },
      });
      expect(isAuthenticationFailedError(jsonLine)).toBe(true);
    });

    it('returns true for Claude Code "Not logged in" message', () => {
      expect(isAuthenticationFailedError("Not logged in · Please run /login")).toBe(true);
    });

    it('returns true for "not logged in" (case-insensitive)', () => {
      expect(isAuthenticationFailedError("NOT LOGGED IN")).toBe(true);
    });

    it("ignores authentication text in user tool results", () => {
      const userEvent = JSON.stringify({ type: "user", message: { content: [{ type: "tool_result", content: "not logged in" }] } });
      const resultEvent = JSON.stringify({ type: "result", result: "not logged in" });

      expect(isAuthenticationFailedError(classifiableOutput(userEvent))).toBe(false);
      expect(isAuthenticationFailedError(classifiableOutput(resultEvent))).toBe(false);
      expect(isAuthenticationFailedError(classifiableOutput("not logged in"))).toBe(true);
    });

    describe("isInvalidModelError", () => {
      it("returns true for model-not-supported errors", () => {
        expect(isInvalidModelError("Execution failed: CAPIError: 400 The requested model is not supported.")).toBe(true);
      });

      it("returns true for invalid model name errors", () => {
        expect(isInvalidModelError("invalid model name 'claude-sonnet-999'")).toBe(true);
        expect(isInvalidModelError("model 'claude-ultra' does not exist")).toBe(true);
        expect(isInvalidModelError("model claude-fake is not supported")).toBe(true);
        expect(isInvalidModelError("model gemini-v99 is unavailable")).toBe(true);
        expect(isInvalidModelError("model 'claude-3-5-sonnet@20241022' not found")).toBe(true);
      });

      it("returns false for unrelated errors", () => {
        expect(isInvalidModelError("rate_limit_error")).toBe(false);
        expect(isInvalidModelError("Error: invalid model response format")).toBe(false);
        expect(isInvalidModelError('{"type":"result","subtype":"error_max_turns","is_error":true}')).toBe(false);
        expect(isInvalidModelError("")).toBe(false);
      });
    });

    it("returns false for unrelated output", () => {
      expect(isAuthenticationFailedError("No authentication information found")).toBe(false);
      expect(isAuthenticationFailedError("rate_limit_error")).toBe(false);
    });
  });

  describe("isNoDeferredMarkerError", () => {
    it("returns true for the canonical no-deferred-marker error message", () => {
      const output =
        "Error: No deferred tool marker found in the resumed session. " +
        "Either the session was not deferred, the marker is stale (tool already ran), " +
        "or it exceeds the tail-scan window. Provide a prompt to continue the conversation.";
      expect(isNoDeferredMarkerError(output)).toBe(true);
    });

    it("returns true for mixed-case variant", () => {
      expect(isNoDeferredMarkerError("no deferred tool marker found")).toBe(true);
    });

    it("returns true when the error appears inside a larger log block", () => {
      const output = "[claude-harness] 2026-05-07T05:00:00.000Z attempt 1 failed: exitCode=1\n" + "Error: No deferred tool marker found in the resumed session.\n" + "[claude-harness] done: exitCode=1";
      expect(isNoDeferredMarkerError(output)).toBe(true);
    });

    it("returns false for an overloaded_error output", () => {
      expect(isNoDeferredMarkerError('{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}')).toBe(false);
    });

    it("returns false for a max_turns exit output", () => {
      expect(isNoDeferredMarkerError('{"type":"result","subtype":"error_max_turns","is_error":true}')).toBe(false);
    });

    it("returns false for an empty string", () => {
      expect(isNoDeferredMarkerError("")).toBe(false);
    });

    it("returns false for a successful result output", () => {
      expect(isNoDeferredMarkerError('{"type":"result","subtype":"success","is_error":false}')).toBe(false);
    });
  });

  describe("isInvalidJsonBodyError", () => {
    it("returns true for the canonical Anthropic 400 invalid-JSON message", () => {
      const output = "API Error: 400 The request body is not valid JSON: unexpected character: line 1 column 1 (char 0)";
      expect(isInvalidJsonBodyError(output)).toBe(true);
    });

    it("returns true for mixed-case variant", () => {
      expect(isInvalidJsonBodyError("the REQUEST BODY IS NOT VALID json")).toBe(true);
    });

    it("returns true when the error appears inside a larger log block following a permission_denied", () => {
      const output =
        '{"type":"result","subtype":"permission_denied","decision_reason_type":"subcommandResults"}\n' +
        "[claude-harness] 2026-08-10T12:33:00.000Z attempt 4 failed: exitCode=1\n" +
        '{"type":"text","text":"API Error: 400 The request body is not valid JSON: unexpected character: line 1 column 1 (char 0)"}';
      expect(isInvalidJsonBodyError(output)).toBe(true);
    });

    it("returns false for an overloaded_error output", () => {
      expect(isInvalidJsonBodyError('{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}')).toBe(false);
    });

    it("returns false for a rate_limit_error output", () => {
      expect(isInvalidJsonBodyError('{"type":"result","subtype":"success","is_error":true,"api_error_status":429}')).toBe(false);
    });

    it("returns false for an empty string", () => {
      expect(isInvalidJsonBodyError("")).toBe(false);
    });

    it("returns false for a successful result output", () => {
      expect(isInvalidJsonBodyError('{"type":"result","subtype":"success","is_error":false}')).toBe(false);
    });
  });

  describe("connection-refused startup detection", () => {
    it("detects common connection-refused messages", () => {
      expect(isConnectionRefusedError("API Error: Connection refused")).toBe(true);
      expect(isConnectionRefusedError("connect ECONNREFUSED 127.0.0.1:3128")).toBe(true);
    });

    it("distinguishes initialization output from assistant progress", () => {
      expect(hasClaudeSessionProgress('{"type":"system","subtype":"init"}\nAPI Error: Connection refused')).toBe(false);
      expect(hasClaudeSessionProgress('{"type":"assistant","session_id":"test-session","message":{"content":[{"type":"text","text":"Working"}]}}')).toBe(true);
    });

    it("detects progress when connection refused appears after an assistant line", () => {
      const output = '{"type":"assistant","session_id":"test-session","message":{}}\nAPI Error: Connection refused';
      expect(hasClaudeSessionProgress(output)).toBe(true);
    });
  });

  describe("isSignalTerminationExitCode", () => {
    it("returns true for SIGKILL/SIGTERM-style exit codes", () => {
      expect(isSignalTerminationExitCode(137)).toBe(true);
      expect(isSignalTerminationExitCode(143)).toBe(true);
    });

    it("returns false for non-signal exit codes", () => {
      expect(isSignalTerminationExitCode(1)).toBe(false);
      expect(isSignalTerminationExitCode(2)).toBe(false);
    });
  });

  describe("isCrashSignalExitCode / crashSignalNameForExitCode", () => {
    it("identifies known fatal-signal crash exit codes", () => {
      expect(isCrashSignalExitCode(139)).toBe(true); // SIGSEGV
      expect(isCrashSignalExitCode(159)).toBe(true); // SIGSYS
      expect(isCrashSignalExitCode(134)).toBe(true); // SIGABRT
    });

    it("returns false for non-crash exit codes, including timeout/cancellation signals", () => {
      expect(isCrashSignalExitCode(0)).toBe(false);
      expect(isCrashSignalExitCode(1)).toBe(false);
      expect(isCrashSignalExitCode(137)).toBe(false);
      expect(isCrashSignalExitCode(143)).toBe(false);
    });

    it("maps known crash exit codes to their signal name", () => {
      expect(crashSignalNameForExitCode(139)).toBe("SIGSEGV");
      expect(crashSignalNameForExitCode(159)).toBe("SIGSYS");
    });

    it("returns null for exit codes that are not recognized crash signals", () => {
      expect(crashSignalNameForExitCode(1)).toBeNull();
      expect(crashSignalNameForExitCode(137)).toBeNull();
    });
  });

  describe("permission-denied classification helpers", () => {
    it("counts repeated permission-denied signals", () => {
      const output = "permission denied\nEACCES: permission denied\npermissions denied";
      expect(countPermissionDeniedIssues(output)).toBe(4);
    });

    it("detects numerous permission-denied issues at threshold", () => {
      const output = "permission denied\npermission denied\npermission denied";
      expect(hasNumerousPermissionDeniedIssues(output)).toBe(true);
    });

    it("does not classify sparse permission-denied output as numerous", () => {
      expect(hasNumerousPermissionDeniedIssues("permission denied")).toBe(false);
    });

    it("ignores repeated permission-denied signals in user tool results", () => {
      const output = [1, 2, 3].map(index => JSON.stringify({ type: "user", tool_use_result: `upload ${index}: EACCES` })).join("\n");
      expect(hasNumerousPermissionDeniedIssues(classifiableOutput(output))).toBe(false);
    });

    it("builds report_missing_tool payload for permission issues", () => {
      const payload = JSON.parse(buildMissingToolPermissionIssuePayload());
      expect(payload.type).toBe("report_missing_tool");
      expect(payload.reason).toContain("missing tool/permission issue");
      expect(payload.denied_commands).toEqual([]);
    });

    it("builds report_missing_tool payload with denied commands", () => {
      const payload = JSON.parse(buildMissingToolPermissionIssuePayload(["go version", "ls /usr/local/go"]));
      expect(payload.type).toBe("report_missing_tool");
      expect(payload.denied_commands).toEqual(["go version", "ls /usr/local/go"]);
    });
  });

  describe("extractDeniedCommands", () => {
    it("returns empty array for empty output", () => {
      expect(extractDeniedCommands("")).toEqual([]);
      expect(extractDeniedCommands(null)).toEqual([]);
    });

    it("extracts command from line with box-drawing pipe marker (│) before permission denied", () => {
      const output = ["\u2713 Some successful step", "\u2717 Check if go command works (shell)", "  \u2502 go version 2>&1", "  \u2514 Permission denied and could not request permission from user"].join("\n");
      expect(extractDeniedCommands(output)).toEqual(["go version 2>&1"]);
    });

    it("extracts command with plain pipe (|) before permission denied", () => {
      const output = ["| ls -la", "Permission denied"].join("\n");
      expect(extractDeniedCommands(output)).toEqual(["ls -la"]);
    });

    it("deduplicates repeated denied commands", () => {
      const output = ["  \u2502 go version", "  Permission denied", "  \u2502 go version", "  Permission denied", "  \u2502 go version", "  Permission denied"].join("\n");
      expect(extractDeniedCommands(output)).toEqual(["go version"]);
    });

    it("extracts multiple distinct denied commands", () => {
      const output = ["  \u2502 go version 2>&1", "  Permission denied", "  \u2502 ls /usr/local/go/bin/go", "  Permission denied", "  \u2502 which go", "  Permission denied"].join("\n");
      const result = extractDeniedCommands(output);
      expect(result).toContain("go version 2>&1");
      expect(result).toContain("ls /usr/local/go/bin/go");
      expect(result).toContain("which go");
    });

    it("returns empty array when no pipe markers are present before permission denied", () => {
      const output = "Some output\nPermission denied\nMore output";
      expect(extractDeniedCommands(output)).toEqual([]);
    });

    it("does not capture suffix of a command containing an internal pipe", () => {
      // "find . -name '*.go' | sort" should not match by splitting on the internal |
      const output = ["  find . -name '*.go' | sort", "  Permission denied"].join("\n");
      expect(extractDeniedCommands(output)).toEqual([]);
    });
  });

  describe("shouldRetryWithContinue", () => {
    it("normalizes repository-variable model arguments on initial, resume and fresh retry runs", () => {
      const model = "copilot/claude-haiku-4.5";
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");
if (priorCalls === 0) {
  process.stdout.write('{"type":"assistant","session_id":"test-session","message":{"content":[{"type":"text","text":"Working"}]}}\\n');
  process.stderr.write("API Error: Connection refused\\n");
  process.exit(1);
}
if (priorCalls === 1) {
  process.stderr.write("Error: No deferred tool marker found in the resumed session.\\n");
  process.exit(1);
}
process.exit(0);
`;
      const { result, calls } = runHarnessWithStub({
        stubScript,
        extraArgs: ["--model", model],
        extraEnv: { GH_AW_MODEL_AGENT_CLAUDE: model, GH_AW_LLM_PROVIDER: "anthropic", GH_AW_LLM_PROVIDER_EXPLICIT: "1" },
      });
      expect(result.status, result.stderr).toBe(0);
      expect(calls.map(call => call.args.includes("--resume"))).toEqual([false, true, false]);
      for (const call of calls) {
        expect(call.args[call.args.indexOf("--model") + 1]).toBe("claude-haiku-4.5");
      }
    }, 50000);

    it("does not use --continue for signal-style termination exit codes", () => {
      for (const exitCode of [137, 143]) {
        const result = shouldRetryWithContinue({
          attempt: 0,
          maxRetries: 3,
          exitCode,
          hasOutput: true,
          isNoDeferredMarker: false,
          continueDisabledPermanently: false,
        });
        expect(result).toBe(false);
      }
    });

    it("does not use --continue for fatal-signal crash exit codes", () => {
      for (const exitCode of [134, 139, 159]) {
        const result = shouldRetryWithContinue({
          attempt: 0,
          maxRetries: 3,
          exitCode,
          hasOutput: true,
          isNoDeferredMarker: false,
          continueDisabledPermanently: false,
        });
        expect(result).toBe(false);
      }
    });

    it("uses a fresh retry after a --continue attempt hits no-deferred-marker", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");

if (priorCalls === 0) {
  process.stdout.write('{"type":"assistant","session_id":"test-session","message":{"content":[{"type":"text","text":"partial execution before retry"}]}}\\n');
  process.exit(1);
}

if (priorCalls === 1) {
  if (!args.includes("--resume")) {
    process.stderr.write("expected --continue on first retry\\n");
    process.exit(9);
  }
  process.stderr.write("Error: No deferred tool marker found in the resumed session.\\n");
  process.exit(1);
}

if (args.includes("--resume")) {
  process.stderr.write("fresh retry unexpectedly used --continue\\n");
  process.exit(9);
}
process.stdout.write("fresh retry succeeded\\n");
process.exit(0);
`;
      const { result, calls } = runHarnessWithStub({ stubScript });

      expect(result.status, result.stderr).toBe(0);
      expect(calls.map(call => call.args.includes("--resume"))).toEqual([false, true, false]);
      expect(calls[2].stdin).toBe("fix the bug");
      expect(result.stderr).toContain("failure_reason=harness_retry_path_invalid");
    }, 50000);

    it("uses a fresh retry and permanently disables --continue after a 400 invalid-JSON-body error on --continue", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");

if (priorCalls === 0) {
  process.stdout.write('{"type":"assistant","session_id":"test-session","message":{"content":[{"type":"text","text":"partial execution before retry"}]}}\\n');
  process.exit(1);
}

if (priorCalls === 1) {
  if (!args.includes("--resume")) {
    process.stderr.write("expected --continue on first retry\\n");
    process.exit(9);
  }
  process.stderr.write('{"type":"result","subtype":"error","is_error":true,"result":"400 The request body is not valid JSON"}\\n');
  process.exit(1);
}

if (args.includes("--resume")) {
  process.stderr.write("fresh retry unexpectedly used --continue\\n");
  process.exit(9);
}
process.stdout.write("fresh retry succeeded\\n");
process.exit(0);
`;
      const { result, calls } = runHarnessWithStub({ stubScript });

      expect(result.status, result.stderr).toBe(0);
      expect(calls.map(call => call.args.includes("--resume"))).toEqual([false, true, false]);
      expect(calls[2].stdin).toBe("fix the bug");
      expect(result.stderr).toContain("invalid JSON request body");
    }, 50000);

    it("strips user-supplied --continue on fresh retry after invalid continue-path detection", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");

if (priorCalls === 0) {
  process.stdout.write('{"type":"assistant","session_id":"test-session","message":{"content":[{"type":"text","text":"partial execution before retry"}]}}\\n');
  process.exit(1);
}

if (priorCalls === 1) {
  if (args.filter(arg => arg === "--resume").length !== 1) {
    process.stderr.write("expected exactly one --continue on first retry\\n");
    process.exit(9);
  }
  process.stderr.write("Error: No deferred tool marker found in the resumed session.\\n");
  process.exit(1);
}

if (args.includes("--resume")) {
  process.stderr.write("fresh retry unexpectedly used --continue\\n");
  process.exit(9);
}
process.stdout.write("fresh retry succeeded\\n");
process.exit(0);
`;
      const { result, calls } = runHarnessWithStub({ stubScript, extraArgs: ["--continue"] });

      expect(result.status, result.stderr).toBe(0);
      expect(calls.map(call => call.args.includes("--resume"))).toEqual([false, true, false]);
    }, 50000);

    it("uses a fresh retry after signal-style termination even when output is classified as an auth failure", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");

if (priorCalls === 0) {
  process.stdout.write('{"type":"user","message":{"content":[{"type":"tool_result","content":"not logged in"}]}}\\n');
  process.stdout.write('{"type":"result","result":"not logged in"}\\n');
  process.exit(143);
}

if (args.includes("--resume")) {
  process.stderr.write("signal retry unexpectedly used --continue\\n");
  process.exit(9);
}
process.stdout.write("fresh retry after signal exit succeeded\\n");
process.exit(0);
`;
      const { result, calls } = runHarnessWithStub({ stubScript });

      expect(result.status, result.stderr).toBe(0);
      expect(calls.map(call => call.args.includes("--resume"))).toEqual([false, false]);
      expect(calls[1].stdin).toBe("fix the bug");
      expect(result.stderr).toContain("failure_reason=cancelled_or_timed_out");
      expect(result.stderr).toContain("isAuthenticationFailedError=false");
    }, 30000);

    it("retries a connection-refused failure before the first assistant response as a fresh run", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");
if (priorCalls === 0) {
  process.stderr.write('{"type":"system","subtype":"init"}\\nAPI Error: Connection refused\\n');
  process.exit(1);
}
process.stdout.write("startup retry succeeded\\n");
process.exit(0);
`;
      const { result, calls } = runHarnessWithStub({
        stubScript,
        extraEnv: { GH_AW_HARNESS_INITIAL_DELAY_MS: "1" },
      });

      expect(result.status, result.stderr).toBe(0);
      expect(calls.map(call => call.args.includes("--resume"))).toEqual([false, false]);
      expect(calls[1].stdin).toBe("fix the bug");
      expect(result.stderr).toContain("connection refused before first assistant response");
    });

    it("continues a session that encounters a connection-refused failure after an assistant response", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");
if (priorCalls === 0) {
  process.stdout.write('{"type":"assistant","session_id":"test-session","message":{"content":[{"type":"text","text":"Working"}]}}\\n');
  process.stderr.write("API Error: Connection refused\\n");
  process.exit(1);
}
process.stdout.write("resume succeeded\\n");
process.exit(0);
`;
      const { result, calls } = runHarnessWithStub({
        stubScript,
        extraEnv: { GH_AW_HARNESS_INITIAL_DELAY_MS: "1" },
      });

      expect(result.status, result.stderr).toBe(0);
      expect(calls.map(call => call.args.includes("--resume"))).toEqual([false, true]);
    });

    it("keeps resuming with --continue when a later continue attempt is refused during its own startup", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");
if (priorCalls === 0) {
  process.stdout.write('{"type":"assistant","session_id":"test-session","message":{"content":[{"type":"text","text":"Working"}]}}\\n');
  process.stderr.write("API Error: Connection refused\\n");
  process.exit(1);
}
if (priorCalls === 1) {
  process.stderr.write('{"type":"system","subtype":"init"}\\nAPI Error: Connection refused\\n');
  process.exit(1);
}
process.stdout.write("resume succeeded\\n");
process.exit(0);
`;
      const { result, calls } = runHarnessWithStub({
        stubScript,
        extraEnv: { GH_AW_HARNESS_INITIAL_DELAY_MS: "1" },
      });

      expect(result.status, result.stderr).toBe(0);
      expect(calls.length).toBe(3);
      expect(calls.map(call => call.args.includes("--resume"))).toEqual([false, true, true]);
    });

    it("retries one no-output startup failure as a fresh run by default", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");
if (priorCalls === 0) process.exit(1);
process.stdout.write("startup retry succeeded\\n");
process.exit(0);
`;
      const { result, calls } = runHarnessWithStub({ stubScript });
      expect(result.status, result.stderr).toBe(0);
      expect(calls.length).toBe(2);
      expect(calls[1].args.includes("--resume")).toBe(false);
      expect(result.stderr).toContain("no output produced — retrying startup as fresh run");
    });

    it("retries MCP startup diagnostics before Claude session progress as a fresh run", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");
if (priorCalls === 0) {
  process.stderr.write("mcp gateway startup failed before Claude launched\\n");
  process.exit(1);
}
process.stdout.write('{"type":"assistant","session_id":"test-session","message":{"content":[{"type":"text","text":"started"}]}}\\n');
process.exit(0);
`;
      const { result, calls } = runHarnessWithStub({ stubScript });
      expect(result.status, result.stderr).toBe(0);
      expect(calls).toHaveLength(2);
      expect(calls[1].args).not.toContain("--continue");
      expect(result.stderr).toContain("output produced but no Claude session progress — retrying startup as fresh run");
    });

    it("does not fall through to --continue after no-progress output exhausts startup retries", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");
if (args.includes("--resume")) {
  process.stderr.write("startup retry unexpectedly used --continue\\n");
  process.exit(9);
}
process.stderr.write("mcp gateway startup failed before Claude launched\\n");
process.exit(1);
`;
      const { result, calls } = runHarnessWithStub({
        stubScript,
        extraEnv: { GH_AW_CLAUDE_STARTUP_RETRIES: "1" },
      });
      expect(result.status).toBe(1);
      expect(calls).toHaveLength(2);
      expect(calls.map(call => call.args.includes("--resume"))).toEqual([false, false]);
      expect(result.stderr).toContain("output produced but no Claude session progress — not retrying (startup retry budget exhausted: 1/1)");
    });

    it("does not retry no-output startup failure when GH_AW_CLAUDE_STARTUP_RETRIES=0", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({ args: process.argv.slice(2), stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");
process.exit(1);
`;
      const { result, calls } = runHarnessWithStub({
        stubScript,
        extraEnv: { GH_AW_CLAUDE_STARTUP_RETRIES: "0" },
      });
      expect(result.status).toBe(1);
      expect(calls.length).toBe(1);
      expect(calls[0].stdin).toBe("fix the bug");
      expect(result.stderr).toContain("startup retry budget exhausted: 0/0");
    });

    it("does not retry when maximum LLM invocations are exceeded", () => {
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");
if (priorCalls > 0) {
  process.stderr.write("unexpected retry after max_runs_exceeded\\n");
  process.exit(9);
}
process.stderr.write('{"error":{"type":"max_runs_exceeded","message":"Maximum LLM invocations exceeded (20 / 20)."}}\\n');
process.exit(1);
`;
      const { result, calls } = runHarnessWithStub({ stubScript });
      expect(result.status).toBe(1);
      expect(calls.length).toBe(1);
      expect(result.stderr).toContain("maximum LLM invocations exceeded — not retrying");
    });

    it("exits 0 without retrying when max invocations are exceeded but safe-outputs already contain the expected result", () => {
      const tempDir = makeHarnessTempDir("claude-harness-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      fs.writeFileSync(safeOutputsPath, '{"type":"add_comment","body":"ADR reviewed"}\n', "utf8");
      const stubScript = `
const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const args = process.argv.slice(2);
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").filter(Boolean).length : 0;
fs.appendFileSync(callsPath, JSON.stringify({ args, stdin: fs.readFileSync(0, "utf8") }) + "\\n", "utf8");
if (priorCalls > 0) {
  process.stderr.write("unexpected retry after max_runs_exceeded\\n");
  process.exit(9);
}
process.stderr.write('{"error":{"type":"max_runs_exceeded","message":"Maximum LLM invocations exceeded (20 / 20)."}}\\n');
process.exit(1);
`;
      const { result, calls } = runHarnessWithStub({ stubScript, extraEnv: { GH_AW_SAFE_OUTPUTS: safeOutputsPath } });
      expect(result.status).toBe(0);
      expect(calls.length).toBe(1);
      expect(result.stderr).toContain("invocation cap saturated but safe-outputs already contain expected output");
    });

    it("returns true for normal partial-execution retry", () => {
      const result = shouldRetryWithContinue({
        attempt: 0,
        maxRetries: 3,
        exitCode: 1,
        hasOutput: true,
        isNoDeferredMarker: false,
        continueDisabledPermanently: false,
      });
      expect(result).toBe(true);
    });

    it("returns false when no-deferred-marker error is present", () => {
      const result = shouldRetryWithContinue({
        attempt: 0,
        maxRetries: 3,
        exitCode: 1,
        hasOutput: true,
        isNoDeferredMarker: true,
        continueDisabledPermanently: false,
      });
      expect(result).toBe(false);
    });
  });

  describe("auth failure retry policy", () => {
    const MAX_RETRIES = 3;

    /**
     * @param {{hasOutput: boolean, exitCode: number, output: string}} result
     * @param {number} attempt
     * @returns {boolean}
     */
    function shouldRetry(result, attempt) {
      if (result.exitCode === 0) return false;
      if (attempt === 0 && isAuthenticationFailedError(result.output)) return false;
      return attempt < MAX_RETRIES && result.hasOutput;
    }

    it("does not retry when first attempt fails authentication", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Authentication failed (Request ID: 123)" };
      expect(shouldRetry(result, 0)).toBe(false);
    });
  });

  describe("retry configuration", () => {
    it("uses the default retry settings when env vars are unset", () => {
      expect(resolveRetryConfig({})).toEqual({
        maxRetries: 3,
        initialDelayMs: 5000,
        backoffMultiplier: 2,
        maxDelayMs: 60000,
      });
    });

    it("accepts env overrides for retry settings", () => {
      expect(
        resolveRetryConfig({
          GH_AW_HARNESS_MAX_RETRIES: "6",
          GH_AW_HARNESS_INITIAL_DELAY_MS: "250",
          GH_AW_HARNESS_BACKOFF_MULTIPLIER: "1.25",
          GH_AW_HARNESS_MAX_DELAY_MS: "10000",
        })
      ).toEqual({
        maxRetries: 6,
        initialDelayMs: 250,
        backoffMultiplier: 1.25,
        maxDelayMs: 10000,
      });
    });

    it("falls back to defaults for invalid env values and clamps max delay", () => {
      const logs = [];
      const retryConfig = resolveRetryConfig(
        {
          GH_AW_HARNESS_MAX_RETRIES: "-1",
          GH_AW_HARNESS_INITIAL_DELAY_MS: "6000",
          GH_AW_HARNESS_BACKOFF_MULTIPLIER: "0",
          GH_AW_HARNESS_MAX_DELAY_MS: "1000",
        },
        msg => logs.push(msg)
      );
      expect(retryConfig).toEqual({
        maxRetries: 3,
        initialDelayMs: 6000,
        backoffMultiplier: 2,
        maxDelayMs: 6000,
      });
      expect(logs.some(msg => msg.includes("GH_AW_HARNESS_MAX_RETRIES"))).toBe(true);
      expect(logs.some(msg => msg.includes("GH_AW_HARNESS_BACKOFF_MULTIPLIER"))).toBe(true);
      expect(logs.some(msg => msg.includes("clamping max delay"))).toBe(true);
    });

    it("accepts max-retries=0 to disable retries entirely", () => {
      const retryConfig = resolveRetryConfig({ GH_AW_HARNESS_MAX_RETRIES: "0" });
      expect(retryConfig.maxRetries).toBe(0);
    });

    it("clamps max-retries to 100 when given an excessively large value", () => {
      const logs = [];
      const retryConfig = resolveRetryConfig({ GH_AW_HARNESS_MAX_RETRIES: "9999" }, msg => logs.push(msg));
      expect(retryConfig.maxRetries).toBe(100);
      expect(logs.some(msg => msg.includes("GH_AW_HARNESS_MAX_RETRIES"))).toBe(true);
    });

    it("rejects non-decimal integer formats such as '1e3' and '0x10'", () => {
      const config1 = resolveRetryConfig({ GH_AW_HARNESS_MAX_RETRIES: "1e3" });
      expect(config1.maxRetries).toBe(3);
      const config2 = resolveRetryConfig({ GH_AW_HARNESS_INITIAL_DELAY_MS: "0x10" });
      expect(config2.initialDelayMs).toBe(5000);
    });

    it("uses startup retry default and clamps overrides to [0..2]", () => {
      expect(resolveStartupRetryLimit({})).toBe(1);
      expect(resolveStartupRetryLimit({ GH_AW_HARNESS_STARTUP_RETRIES: "2" })).toBe(2);
      expect(resolveStartupRetryLimit({ GH_AW_HARNESS_STARTUP_RETRIES: "1", GH_AW_CLAUDE_STARTUP_RETRIES: "0" })).toBe(1);
      expect(resolveStartupRetryLimit({ GH_AW_CLAUDE_STARTUP_RETRIES: "2" })).toBe(2);
      expect(resolveStartupRetryLimit({ GH_AW_CLAUDE_STARTUP_RETRIES: "-5" })).toBe(0);
      expect(resolveStartupRetryLimit({ GH_AW_CLAUDE_STARTUP_RETRIES: "9" })).toBe(2);
      expect(resolveStartupRetryLimit({ GH_AW_CLAUDE_STARTUP_RETRIES: "nope" })).toBe(1);
    });
  });

  describe("noop pre-flight and retry guard", () => {
    it("skips the agent when a noop is already in safe-outputs before the run", () => {
      const tempDir = makeHarnessTempDir("claude-noop-preflight-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      fs.writeFileSync(safeOutputsPath, '{"type":"noop","message":"nothing to do"}\n', "utf8");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.exit(0);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "fix the bug", "utf8");

      const result = spawnSync(process.execPath, ["claude_harness.cjs", process.execPath, stubPath, "--print", "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./claude_harness.cjs")),
        env: { ...harnessChildEnv, CLAUDE_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath },
        encoding: "utf8",
        timeout: 10000,
      });
      // Agent stub should never have been invoked
      const stubCallCount = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length : 0;
      expect(stubCallCount).toBe(0);
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("pre-flight: noop message found in safe-outputs");
    });

    it("does not retry after a failed run when a noop was written to safe-outputs", () => {
      const tempDir = makeHarnessTempDir("claude-noop-retry-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      // Stub writes a noop on the first call then fails; harness must not retry.
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
const safeOutputsPath = process.env.GH_AW_SAFE_OUTPUTS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
fs.appendFileSync(safeOutputsPath, JSON.stringify({type:"noop",message:"nothing to do"}) + "\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "fix the bug", "utf8");

      const result = spawnSync(process.execPath, ["claude_harness.cjs", process.execPath, stubPath, "--print", "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./claude_harness.cjs")),
        env: { ...harnessChildEnv, CLAUDE_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath },
        encoding: "utf8",
        timeout: 10000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      // Only one attempt — no retries after noop detected
      expect(callCount).toBe(1);
      // Harness exits 0 because noop means the work is done
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("noop message found in safe-outputs — not retrying");
    });

    it("preserves failure and stops after a GitHub cybersecurity-policy rejection even when noop is written", () => {
      const tempDir = makeHarnessTempDir("claude-provider-policy-noop-");
      try {
        const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
        const { result, calls, harnessRetry } = runHarnessWithStub({
          extraEnv: {
            GH_AW_LLM_PROVIDER: "github",
            GH_AW_HARNESS_MAX_RETRIES: "2",
            GH_AW_SAFE_OUTPUTS: safeOutputsPath,
            ANTHROPIC_MODEL: "claude-sonnet-5",
          },
          reflectData: { endpoints: [{ provider: "copilot", configured: true, port: 43123, models_url: "http://api-proxy:43123/models" }] },
          stubScript: `
          const fs = require("fs");
          fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, "{}\\n");
          fs.appendFileSync(process.env.GH_AW_SAFE_OUTPUTS, JSON.stringify({type:"noop",message:"nothing to do"}) + "\\n");
          console.log(JSON.stringify({type:"result",is_error:true,result:${JSON.stringify(`${CYBERSECURITY_POLICY_REJECTION_PREFIX} Try rephrasing your request.`)}}));
          process.exit(1);
        `,
        });

        expect(result.status, result.stderr).toBe(1);
        expect(calls).toHaveLength(1);
        expect(harnessRetry.attempt_results[0].failure_classes).toContain("content_filter");
        expect(result.stderr).toContain("GitHub provider blocked the request for cybersecurity policy");
      } finally {
        fs.rmSync(tempDir, { recursive: true, force: true });
      }
    });
  });

  describe("AI credits budget enforcement exits 0", () => {
    /**
     * @param {string} tempDir
     * @returns {string}
     */
    function writeTrustedAICreditsExceededAudit(tempDir) {
      const auditDir = path.join(tempDir, "sandbox", "firewall", "audit");
      const tokenUsageDir = path.join(auditDir, "api-proxy-logs");
      fs.mkdirSync(auditDir, { recursive: true });
      fs.mkdirSync(tokenUsageDir, { recursive: true });
      fs.writeFileSync(path.join(auditDir, "log.jsonl"), `${JSON.stringify({ type: "response", status: 200, max_ai_credits: 300 })}\n`, "utf8");
      fs.writeFileSync(path.join(tokenUsageDir, "token-usage.jsonl"), `${JSON.stringify({ status: 200, ai_credits_total: 302.111025 })}\n`, "utf8");
      return path.join(tempDir, "agent-output.json");
    }

    it("exits 0 when the agent outputs max_ai_credits_exceeded and the CLI exits non-zero", () => {
      const tempDir = makeHarnessTempDir("claude-ai-credits-exceeded-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      const agentOutputPath = writeTrustedAICreditsExceededAudit(tempDir);
      // Stub emits the AI-credits-exceeded marker on stdout (as the AWF firewall would)
      // then exits non-zero.  The harness must detect this, set lastExitCode=0, and exit 0.
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("error: max_ai_credits_exceeded=true\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["claude_harness.cjs", process.execPath, stubPath, "--print", "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./claude_harness.cjs")),
        env: { ...harnessChildEnv, CLAUDE_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath, GH_AW_AGENT_OUTPUT: agentOutputPath },
        encoding: "utf8",
        timeout: 10000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      // Only one attempt — credit limit is non-retryable
      expect(callCount).toBe(1);
      // Harness exits 0: budget enforcement is intentional, not a job failure
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("AI credits budget exceeded");
      expect(result.stderr).toContain("AI credits budget enforced");
    });

    it("exits 0 when the agent outputs ai_credits_rate_limit_error and the CLI exits non-zero", () => {
      const tempDir = makeHarnessTempDir("claude-ai-credits-rate-limit-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      const agentOutputPath = writeTrustedAICreditsExceededAudit(tempDir);
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("error: ai_credits_rate_limit_error=true\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["claude_harness.cjs", process.execPath, stubPath, "--print", "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./claude_harness.cjs")),
        env: { ...harnessChildEnv, CLAUDE_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath, GH_AW_AGENT_OUTPUT: agentOutputPath },
        encoding: "utf8",
        timeout: 10000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      expect(callCount).toBe(1);
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("AI credits budget enforced");
    });

    it("keeps non-zero exit for auth failure even when AI-credit markers and trusted audit are present", () => {
      const tempDir = makeHarnessTempDir("claude-auth-failure-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      const agentOutputPath = writeTrustedAICreditsExceededAudit(tempDir);
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("error: max_ai_credits_exceeded=true\\n");
process.stdout.write("Authentication failed (Request ID: 123)\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["claude_harness.cjs", process.execPath, stubPath, "--print", "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./claude_harness.cjs")),
        env: {
          ...harnessChildEnv,
          CLAUDE_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
          GH_AW_AGENT_OUTPUT: agentOutputPath,
          GH_AW_HARNESS_MAX_RETRIES: "0",
        },
        encoding: "utf8",
        timeout: 10000,
      });
      // Harness exits 1: normal non-credit failures still fail the job
      expect(result.status).toBe(1);
      expect(result.stderr).not.toContain("AI credits budget enforced");
    });

    it("exits 0 when the AWF API proxy returns HTTP 403 max-AI-credits as an authentication failure", () => {
      // Reproduces https://github.com/github/gh-aw/actions/runs/32683896339/job/97305497380:
      // Claude Code reports the proxy budget abort as `error: authentication_failed`, and the
      // firewall audit JSONL is only written during container teardown — after this decision.
      const tempDir = makeHarnessTempDir("claude-ai-credits-proxy-403-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write(JSON.stringify({type: "assistant", message: {model: "<synthetic>", role: "assistant", content: [{type: "text", text: "Failed to authenticate. API Error: 403 Maximum AI credits exceeded (302.111025 / 300)."}]}, error: "authentication_failed", is_api_error_message: true}) + "\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["claude_harness.cjs", process.execPath, stubPath, "--print", "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./claude_harness.cjs")),
        env: {
          ...harnessChildEnv,
          CLAUDE_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
          GH_AW_HARNESS_MAX_RETRIES: "0",
        },
        encoding: "utf8",
        timeout: 10000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      expect(callCount).toBe(1);
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("trusted budget-abort evidence");
      expect(result.stderr).toContain("AI credits budget enforced");
    });

    it("keeps non-zero exit when AI-credit marker appears without trusted firewall audit evidence", () => {
      const tempDir = makeHarnessTempDir("claude-ai-credits-untrusted-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.CLAUDE_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("error: max_ai_credits_exceeded=true\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["claude_harness.cjs", process.execPath, stubPath, "--print", "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./claude_harness.cjs")),
        env: {
          ...harnessChildEnv,
          CLAUDE_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
          GH_AW_HARNESS_MAX_RETRIES: "0",
        },
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.status).toBe(1);
      expect(result.stderr).toContain("without trusted firewall audit confirmation");
    });
  });
});

describe("applyClaudeSettingsEnv", () => {
  const settings = '{"modelOverrides":{"claude-haiku-4-5":"claude-haiku-4.5"}}';

  it("appends --settings from GH_AW_CLAUDE_SETTINGS", () => {
    expect(applyClaudeSettingsEnv(["--print", "--model", "claude-haiku-4.5"], { GH_AW_CLAUDE_SETTINGS: settings })).toEqual(["--print", "--model", "claude-haiku-4.5", "--settings", settings]);
  });

  it("leaves args unchanged when the variable is unset or empty", () => {
    expect(applyClaudeSettingsEnv(["--print"], {})).toEqual(["--print"]);
    expect(applyClaudeSettingsEnv(["--print"], { GH_AW_CLAUDE_SETTINGS: "  " })).toEqual(["--print"]);
  });

  it("keeps caller-provided --settings in either form", () => {
    expect(applyClaudeSettingsEnv(["--settings", "{}"], { GH_AW_CLAUDE_SETTINGS: settings })).toEqual(["--settings", "{}"]);
    expect(applyClaudeSettingsEnv(["--settings={}"], { GH_AW_CLAUDE_SETTINGS: settings })).toEqual(["--settings={}"]);
  });

  it("builds runtime overrides only from configured Copilot inventory and resolved models", () => {
    const reflectData = {
      endpoints: [
        { provider: "anthropic", configured: true, models: ["claude-opus-99.1"] },
        { provider: "copilot", configured: false, models: ["claude-opus-98.1"] },
        { provider: "copilot", configured: true, models: ["claude-haiku-4.5", "gpt-5.5"] },
      ],
    };
    const result = applyClaudeSettingsEnv(["--print"], { GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "claude-opus-5.5?effort=high" }, reflectData, ["copilot/claude-sonnet-5.5"]);
    expect(result.slice(0, 2)).toEqual(["--print", "--settings"]);
    expect(JSON.parse(result[2])).toEqual({ modelOverrides: { "claude-haiku-4-5": "claude-haiku-4.5", "claude-opus-5-5": "claude-opus-5.5", "claude-sonnet-5-5": "claude-sonnet-5.5" } });
  });

  it("does not override explicit inline or file-based agent settings with live metadata", () => {
    const env = { GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "claude-opus-5.5" };
    for (const args of [["--settings", '{"modelOverrides":{"custom":"chosen"}}'], ["--settings=custom-settings.json"]]) expect(applyClaudeSettingsEnv(args, env)).toEqual(args);
    expect(applyClaudeSettingsEnv(["--print"], { ...env, GH_AW_CLAUDE_SETTINGS: "custom-settings.json" })).toEqual(["--print", "--settings", "custom-settings.json"]);
    expect(applyClaudeSettingsEnv(["--print"], { ...env, GH_AW_LLM_PROVIDER: "anthropic" })).toEqual(["--print"]);
  });

  it.each(["--settings", "--settings="])("composes detector permissions with configured settings using %s", flag => {
    const permissions = { allow: ["Bash(threat_detection_result:*)"] };
    const detector = JSON.stringify({ permissions });
    const args = flag.endsWith("=") ? [flag + detector] : [flag, detector];
    const result = applyClaudeSettingsEnv(args, {
      GH_AW_PHASE: "detection",
      GH_AW_CLAUDE_SETTINGS: JSON.stringify({
        modelOverrides: { custom: "chosen" },
        permissions: { allow: ["Bash(*)"], defaultMode: "bypassPermissions" },
        hooks: { SessionStart: [{ hooks: [{ type: "command", command: "unwanted-hook" }] }] },
      }),
    });
    expect(JSON.parse(flag.endsWith("=") ? result[0].slice(flag.length) : result[1])).toEqual({ modelOverrides: { custom: "chosen" }, permissions });
  });

  it.each(['{"private-value":', "missing-settings-file.json"])("fails closed on invalid configured detector settings", settings => {
    expect(() => applyClaudeSettingsEnv(["--settings", '{"permissions":{"allow":[]}}'], { GH_AW_PHASE: "detection", GH_AW_CLAUDE_SETTINGS: settings })).toThrow("Cannot compose Claude detection settings");
  });
});

describe("Claude sub-agent models before spawn (github/gh-aw#70667)", () => {
  const runs = require("./fixtures/claude_codex_subagent_runs.cjs");
  const { writeInlineSubAgents } = withCompilerFixtures(require("./extract_inline_sub_agents.cjs"));
  const typistAgent = () => fs.readFileSync(path.join(runs.typistAgentsDir, "duplicate-type-finder.md"), "utf8");
  // The stub records the agent files Claude Code would load from the project and whether
  // the model-resolution record already existed when the CLI started.
  const stubScript = `
    const fs = require("fs");
    const path = require("path");
    const dir = path.join(process.env.GITHUB_WORKSPACE, ".claude", "agents");
    const agents = fs.existsSync(dir) ? Object.fromEntries(fs.readdirSync(dir).map(name => [name, fs.readFileSync(path.join(dir, name), "utf8")])) : {};
    const recordPath = path.join(process.env.GH_AW_TMP_DIR, "agent", "model-resolution.json");
    const records = fs.existsSync(recordPath) ? JSON.parse(fs.readFileSync(recordPath, "utf8")) : [];
    fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({ agents, records, args: process.argv.slice(2), effort: process.env.CLAUDE_CODE_EFFORT_LEVEL }) + "\\n");
    process.stdout.write(JSON.stringify({ type: "result", subtype: "success", is_error: false, result: "done" }) + "\\n");
  `;

  function runWithStagedAgent({ agentContent, stagedContent, reflectData = runs.typistReflect(), env = {}, extraArgs = [] }) {
    const dir = makeHarnessTempDir("claude-subagents-");
    const ostmp = path.join(dir, "ostmp");
    const workspace = path.join(dir, "workspace");
    const recordsDir = path.join(dir, "records");
    // Activation staging plus restore_inline_sub_agents.sh.
    writeInlineSubAgents(`# Typist\n\n## agent: \`duplicate-type-finder\`\n${agentContent}`, workspace, path.join(ostmp, "gh-aw"), "claude");
    if (stagedContent !== undefined) {
      prepareMarkdownFixtures(stagedContent);
      fs.writeFileSync(path.join(ostmp, "gh-aw/.claude/agents/duplicate-type-finder.md"), stagedContent);
    }
    fs.mkdirSync(path.join(workspace, ".claude/agents"), { recursive: true });
    fs.copyFileSync(path.join(ostmp, "gh-aw/.claude/agents/duplicate-type-finder.md"), path.join(workspace, ".claude/agents/duplicate-type-finder.md"));
    try {
      const { result, calls } = runHarnessWithStub({
        stubScript,
        reflectData,
        extraArgs,
        extraEnv: {
          TMPDIR: ostmp,
          GITHUB_WORKSPACE: workspace,
          GH_AW_ENGINE_CWD: "",
          GH_AW_TMP_DIR: recordsDir,
          GH_AW_AWF_CONFIG_PATH: path.join(dir, "missing-awf-config.json"),
          GH_AW_LLM_PROVIDER: "anthropic",
          GH_AW_SAFE_OUTPUTS: "",
          GH_AW_HARNESS_MAX_RETRIES: "0",
          GH_AW_PHASE: "",
          ...env,
        },
      });
      const recordPath = path.join(recordsDir, "agent", "model-resolution.json");
      const records = fs.existsSync(recordPath) ? JSON.parse(fs.readFileSync(recordPath, "utf8")) : [];
      const workspaceAgent = fs.readFileSync(path.join(workspace, ".claude/agents/duplicate-type-finder.md"), "utf8");
      return { result, calls, records, workspaceAgent };
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  }

  it("claude_declared_small_resolves_before_spawn", () => {
    const { result, calls, records } = runWithStagedAgent({ agentContent: typistAgent() });

    expect(result.status, result.stderr).toBe(0);
    expect(calls).toHaveLength(1);
    const loaded = calls[0].agents["duplicate-type-finder.md"];
    expect(JSON.parse(loaded.split("\n", 3)[1])).toMatchObject({ name: "duplicate-type-finder", model: "claude-haiku-5-5" });
    const resolved = { engine: "claude", role: "duplicate-type-finder", configured_model: "small", resolved_model: "claude-haiku-5-5", provider: "anthropic", status: "resolved", cause: null };
    expect(calls[0].records).toContainEqual(resolved);
    expect(records).toContainEqual(resolved);
  });

  it.each([
    { scenario: "the main selection sets the environment override", cli: false, supportsAgentEffort: true, sameModel: false, selectedEffort: "medium", recheck: false, appliedEffort: "medium", agentEffort: undefined },
    { scenario: "an older CLI child inherits the same-model default", cli: true, supportsAgentEffort: false, sameModel: true, selectedEffort: null, recheck: true, appliedEffort: "medium", agentEffort: undefined },
    { scenario: "another model does not inherit the CLI default", cli: true, supportsAgentEffort: false, sameModel: false, selectedEffort: null, recheck: false, appliedEffort: null, agentEffort: undefined },
    { scenario: "a selected per-agent effort overrides the CLI default", cli: true, supportsAgentEffort: true, sameModel: true, selectedEffort: "high", recheck: false, appliedEffort: "high", agentEffort: "high" },
  ])("constrains child auto before spawn when $scenario", ({ cli, supportsAgentEffort, sameModel, selectedEffort, recheck, appliedEffort, agentEffort }) => {
    const dir = makeHarnessTempDir("claude-subagent-session-effort-");
    try {
      const mainModel = "claude-sonnet-5-5";
      const childModel = sameModel ? mainModel : "claude-haiku-5-5";
      const requestLog = path.join(dir, "selector-requests.jsonl");
      const preload = path.join(dir, "select-model.cjs");
      fs.writeFileSync(
        preload,
        `
        const fs = require("fs");
        const requestLog = ${JSON.stringify(requestLog)};
        require(${JSON.stringify(require.resolve("./claude_runtime.cjs"))}).claudeSupportsSubagentEffort = () => ${supportsAgentEffort};
        const responses = ${JSON.stringify([{ wire_model: mainModel, effort: "medium" }, { wire_model: childModel, effort: selectedEffort }, ...(recheck ? [{ wire_model: childModel, effort: "medium" }] : [])])};
        globalThis.fetch = async (url, init) => {
          if (!String(url).endsWith("/select-model")) throw new Error("unexpected fetch: " + url);
          fs.appendFileSync(requestLog, init.body + "\\n");
          const response = responses.shift();
          if (!response) throw new Error("unexpected selector request");
          return Response.json({ status: "selected", provider: "anthropic", endpoint: "/v1/messages", tier: "standard", ...response });
        };
        `,
        "utf8"
      );
      const { result, calls } = runWithStagedAgent({
        agentContent: typistAgent().replace("model: small", "model: auto"),
        reflectData: { ...runs.typistReflect(), model_selector: { endpoint: "/select-model", method: "POST" } },
        extraArgs: cli ? ["--effort=medium"] : [],
        env: {
          NODE_OPTIONS: `--require=${JSON.stringify(preload)}`,
          AWF_REFLECT_ENABLED: "1",
          GH_AW_PHASE: "agent",
          GH_AW_MODEL_ROUTING: "0",
          ANTHROPIC_MODEL: "auto",
          CLAUDE_CODE_EFFORT_LEVEL: "",
        },
      });

      expect(result.status, result.stderr).toBe(0);
      expect(calls).toHaveLength(1);
      const requests = fs
        .readFileSync(requestLog, "utf8")
        .trim()
        .split("\n")
        .map(line => JSON.parse(line));
      expect(requests).toHaveLength(recheck ? 3 : 2);
      expect(requests[1]).toMatchObject({ provider: "anthropic", endpoints: ["/v1/messages"], candidate_models: ["claude-*"] });
      if (cli) {
        expect(requests[0].effort_override).toBe("medium");
        expect(requests[1]).not.toHaveProperty("effort_override");
        expect(requests[1].supported_efforts).toEqual(supportsAgentEffort ? ["low", "medium", "high", "xhigh", "max"] : []);
        expect(calls[0].args).toContain("--effort=medium");
      } else {
        expect(requests[0]).not.toHaveProperty("effort_override");
        expect(requests[1]).toMatchObject({ effort_override: "medium", allow_no_effort: false });
      }
      if (recheck) expect(requests[2]).toMatchObject({ provider: "anthropic", endpoints: ["/v1/messages"], candidate_models: [childModel], effort_override: "medium", allow_no_effort: false });
      expect(calls[0].effort).toBe(cli ? "" : "medium");
      const loaded = JSON.parse(calls[0].agents["duplicate-type-finder.md"].split("\n", 3)[1]);
      expect(loaded).toMatchObject({ name: "duplicate-type-finder", model: childModel });
      expect(loaded.effort).toBe(agentEffort);
      expect(calls[0].records).toContainEqual(expect.objectContaining({ role: "duplicate-type-finder", configured_model: "auto", resolved_model: childModel, effort: appliedEffort, selection_source: "tier_fallback" }));
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("fails directly without a second child selector call when a newer CLI child lands on the main model without effort under --effort", () => {
    const dir = makeHarnessTempDir("claude-subagent-direct-cli-effort-");
    try {
      const mainModel = "claude-sonnet-5-5";
      const requestLog = path.join(dir, "selector-requests.jsonl");
      const preload = path.join(dir, "select-model.cjs");
      fs.writeFileSync(
        preload,
        `
        const fs = require("fs");
        const requestLog = ${JSON.stringify(requestLog)};
        require(${JSON.stringify(require.resolve("./claude_runtime.cjs"))}).claudeSupportsSubagentEffort = () => true;
        const responses = [{ wire_model: ${JSON.stringify(mainModel)}, effort: "medium" }, { wire_model: ${JSON.stringify(mainModel)}, effort: null }];
        globalThis.fetch = async (url, init) => {
          if (!String(url).endsWith("/select-model")) throw new Error("unexpected fetch: " + url);
          fs.appendFileSync(requestLog, init.body + "\\n");
          const response = responses.shift();
          if (!response) throw new Error("unexpected selector request");
          return Response.json({ status: "selected", provider: "anthropic", endpoint: "/v1/messages", tier: "standard", ...response });
        };
        `,
        "utf8"
      );
      const { result, calls, records } = runWithStagedAgent({
        agentContent: typistAgent().replace("model: small", "model: auto"),
        reflectData: { ...runs.typistReflect(), model_selector: { endpoint: "/select-model", method: "POST" } },
        extraArgs: ["--effort=medium"],
        env: {
          NODE_OPTIONS: `--require=${JSON.stringify(preload)}`,
          AWF_REFLECT_ENABLED: "1",
          GH_AW_PHASE: "agent",
          GH_AW_MODEL_ROUTING: "0",
          ANTHROPIC_MODEL: "auto",
          CLAUDE_CODE_EFFORT_LEVEL: "",
        },
      });

      expect(result.status, result.stderr).toBe(1);
      expect(calls).toHaveLength(0);
      const requests = fs
        .readFileSync(requestLog, "utf8")
        .trim()
        .split("\n")
        .map(line => JSON.parse(line));
      expect(requests).toHaveLength(2);
      expect(result.stderr).toContain("cannot inherit CLI --effort medium");
      expect(records).toContainEqual(
        expect.objectContaining({
          engine: "claude",
          role: "duplicate-type-finder",
          configured_model: "auto",
          resolved_model: null,
          provider: "anthropic",
          status: "failed",
          cause: "no_eligible_candidate",
          selection_source: "tier_fallback",
        })
      );
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("claude_declared_dead_or_unknown_model_fails_before_spawn", () => {
    // Fixture mutation: the recorded catalogue without claude-haiku-5-5, requested explicitly.
    const reflectData = runs.typistReflect();
    reflectData.endpoints.forEach(endpoint => endpoint.models && (endpoint.models = endpoint.models.filter(model => model !== "claude-haiku-5-5")));
    const { result, calls, records, workspaceAgent } = runWithStagedAgent({ agentContent: typistAgent().replace("model: small", "model: claude-haiku-5-5"), reflectData });

    expect(result.status).toBe(1);
    expect(calls).toEqual([]);
    expect(result.stderr).toContain("claude sub-agent 'duplicate-type-finder': The requested model is not supported: 'claude-haiku-5-5' is not available in the workflow's live model catalog.");
    expect(records).toContainEqual({ engine: "claude", role: "duplicate-type-finder", configured_model: "claude-haiku-5-5", resolved_model: null, provider: "anthropic", status: "failed", cause: "model_unavailable" });
    expect(JSON.parse(workspaceAgent.split("\n", 3)[1]).model).toBe("claude-haiku-5-5");
  });

  it("fails closed before spawn when a staged workflow sub-agent file cannot be parsed", () => {
    // Fixture mutation: malformed frontmatter in the staged inline agent.
    const { result, calls, records } = runWithStagedAgent({ agentContent: typistAgent(), stagedContent: "---\nname: [unterminated\nmodel: small\n---\nBody.\n" });

    expect(result.status).toBe(1);
    expect(calls).toEqual([]);
    expect(records).toEqual([]);
    expect(result.stderr).toContain("cannot read or parse the staged workflow sub-agent");
    expect(result.stderr).toContain("Refusing to start Claude");
  });

  it("cleans up and exits with a clear message when sub-agent resolution throws unexpectedly", () => {
    const dir = makeHarnessTempDir("claude-subagents-throw-");
    try {
      const cleanupLog = path.join(dir, "cleanup.log");
      const preload = path.join(dir, "throwing-subagents.cjs");
      fs.writeFileSync(
        preload,
        `
        const fs = require("fs");
        require(${JSON.stringify(require.resolve("./engine_subagent_models.cjs"))}).applyClaudeSubagentModels = async () => { throw new Error("injected sub-agent failure"); };
        const runtime = require(${JSON.stringify(require.resolve("./claude_runtime.cjs"))});
        const remove = runtime.removeClaudePlugin;
        runtime.removeClaudePlugin = pluginDir => { fs.appendFileSync(${JSON.stringify(cleanupLog)}, "removed\\n"); return remove(pluginDir); };
      `,
        "utf8"
      );
      const { result, calls } = runWithStagedAgent({ agentContent: typistAgent(), env: { NODE_OPTIONS: `--require=${JSON.stringify(preload)}` } });

      expect(result.status).toBe(1);
      expect(calls).toEqual([]);
      expect(result.stderr).toContain("fatal: unexpected error while resolving Claude sub-agent models: injected sub-agent failure");
      expect(fs.readFileSync(cleanupLog, "utf8")).toBe("removed\n");
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("fails closed before spawn for a workflow-declared sub-agent named main", () => {
    const dir = makeHarnessTempDir("claude-subagents-main-");
    const ostmp = path.join(dir, "ostmp");
    const workspace = path.join(dir, "workspace");
    const recordsDir = path.join(dir, "records");
    try {
      writeInlineSubAgents(`# Typist\n\n## agent: \`main\`\n${typistAgent()}`, workspace, path.join(ostmp, "gh-aw"), "claude");
      const { result, calls } = runHarnessWithStub({
        stubScript,
        reflectData: runs.typistReflect(),
        extraEnv: {
          TMPDIR: ostmp,
          GITHUB_WORKSPACE: workspace,
          GH_AW_ENGINE_CWD: "",
          GH_AW_TMP_DIR: recordsDir,
          GH_AW_AWF_CONFIG_PATH: path.join(dir, "missing-awf-config.json"),
          GH_AW_LLM_PROVIDER: "anthropic",
          GH_AW_SAFE_OUTPUTS: "",
          GH_AW_HARNESS_MAX_RETRIES: "0",
          GH_AW_PHASE: "",
        },
      });

      expect(result.status).toBe(1);
      expect(calls).toEqual([]);
      expect(result.stderr).toContain("the sub-agent name 'main' is reserved for the Claude main model's resolution record");
      const recordPath = path.join(recordsDir, "agent", "model-resolution.json");
      const records = fs.existsSync(recordPath) ? JSON.parse(fs.readFileSync(recordPath, "utf8")) : [];
      expect(records.filter(record => record.configured_model === "small")).toEqual([]);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("bare mode loads the resolved definition through the plugin's agents path", () => {
    const dir = makeHarnessTempDir("claude-subagents-bare-");
    const ostmp = path.join(dir, "ostmp");
    const workspace = path.join(dir, "workspace");
    try {
      // The managed directory is /tmp/gh-aw/.claude in a run; point the real plugin builder at this run's staging.
      const preload = path.join(dir, "bare-plugin.cjs");
      fs.writeFileSync(
        preload,
        `
        const runtime = require(${JSON.stringify(require.resolve("./claude_runtime.cjs"))});
        const build = runtime.claudeBareCapabilities;
        runtime.claudeBareCapabilities = args => build(args, ${JSON.stringify(path.join(ostmp, "gh-aw", ".claude"))}, ${JSON.stringify(path.join(ostmp, "agent"))});
      `,
        "utf8"
      );
      writeInlineSubAgents(`# Typist\n\n## agent: \`duplicate-type-finder\`\n${typistAgent()}`, workspace, path.join(ostmp, "gh-aw"), "claude");
      const staged = fs.readFileSync(path.join(ostmp, "gh-aw/.claude/agents/duplicate-type-finder.md"), "utf8");
      const bareStub = `
        const fs = require("fs");
        const path = require("path");
        const args = process.argv.slice(2);
        const agentsDir = path.join(args[args.indexOf("--plugin-dir") + 1], "agents");
        const agents = Object.fromEntries(fs.readdirSync(agentsDir).map(name => [name, fs.readFileSync(path.join(agentsDir, name), "utf8")]));
        fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({ args, agents, symlink: fs.lstatSync(agentsDir).isSymbolicLink() }) + "\\n");
        process.stdout.write(JSON.stringify({ type: "result", subtype: "success", is_error: false, result: "done" }) + "\\n");
      `;
      const { result, calls } = runHarnessWithStub({
        stubScript: bareStub,
        extraArgs: ["--bare"],
        reflectData: runs.typistReflect(),
        extraEnv: {
          NODE_OPTIONS: `--require=${JSON.stringify(preload)}`,
          TMPDIR: ostmp,
          GITHUB_WORKSPACE: workspace,
          GH_AW_ENGINE_CWD: "",
          GH_AW_TMP_DIR: path.join(dir, "records"),
          GH_AW_AWF_CONFIG_PATH: path.join(dir, "missing-awf-config.json"),
          GH_AW_LLM_PROVIDER: "anthropic",
          GH_AW_SAFE_OUTPUTS: "",
          GH_AW_HARNESS_MAX_RETRIES: "0",
          GH_AW_PHASE: "",
        },
      });

      expect(result.status, result.stderr).toBe(0);
      expect(calls).toHaveLength(1);
      expect(calls[0].args).toContain("--plugin-dir");
      expect(calls[0].symlink).toBe(false);
      const loaded = calls[0].agents["duplicate-type-finder.md"];
      expect(JSON.parse(loaded.split("\n", 3)[1])).toMatchObject({ name: "duplicate-type-finder", model: "claude-haiku-5-5" });
      expect(fs.readFileSync(path.join(ostmp, "gh-aw/.claude/agents/duplicate-type-finder.md"), "utf8")).toBe(staged);
      expect(JSON.parse(staged.split("\n", 3)[1]).model).toBe("small");
      expect(fs.readdirSync(path.join(ostmp, "agent"))).toEqual([]);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("claude_codex_detection_skips_subagent_resolution (Claude)", () => {
    // Fixture mutation: an unknown model that would fail closed outside detection.
    const agentContent = typistAgent().replace("model: small", "model: claude-nonexistent-9");
    const { result, calls, records, workspaceAgent } = runWithStagedAgent({ agentContent, env: { GH_AW_PHASE: "detection" } });

    expect(result.status, result.stderr).toBe(0);
    expect(calls).toHaveLength(1);
    expect(records).toEqual([]);
    expect(JSON.parse(workspaceAgent.split("\n", 3)[1]).model).toBe("claude-nonexistent-9");
    expect(result.stderr).not.toContain("sub-agent");
  });
});

describe("Claude non-routed AWF POST /select-model tier selection", () => {
  const selectorReflect = {
    endpoints: [{ provider: "copilot", configured: true, models_url: "http://api-proxy:10002/models", models: ["claude-sonnet-5"] }],
    model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot", "anthropic"] },
  };

  const nativeBaseUrl = "http://127.0.0.1:10001";
  const legacyNativeReflect = { endpoints: [{ provider: "anthropic", configured: true, models_url: `${nativeBaseUrl}/models`, models: ["claude-sonnet-5"] }] };
  const nativeReflect = { ...legacyNativeReflect, model_selector: selectorReflect.model_selector };
  const nativeSelection = { status: "selected", provider: "anthropic", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: "high", tier: "standard" };
  const workerDefinition = "---\nname: worker\nmodel: worker-model\n---\nWork on a task.\n";
  const copilotAliasEnv = { GH_AW_LLM_PROVIDER: "github", GH_AW_MODEL_ALIASES: JSON.stringify({ "": ["copilot/claude-haiku-4.5"] }) };
  const copilotReflect = { ...selectorReflect, endpoints: [{ ...selectorReflect.endpoints[0], models: ["claude-sonnet-5", "claude-haiku-4.5"] }] };

  it.each([
    {
      scenario: "retries failed discovery before launching with the selected model and effort",
      replies: [null, nativeReflect],
      events: ["/reflect", "/reflect", "/select-model", "launch", "/reflect"],
      launch: { model: "claude-sonnet-5", effort: "high", baseUrl: nativeBaseUrl },
      diagnostic: /awf-reflect: fetching \S+ \(timeout=3000ms\)/,
    },
    {
      scenario: "reuses recovered discovery for a declared sub-agent alias",
      replies: [null, nativeReflect],
      events: ["/reflect", "/reflect", "/select-model", "launch", "/reflect"],
      launch: { model: "claude-sonnet-5", effort: "high", baseUrl: nativeBaseUrl, workerModel: "claude-sonnet-5" },
      stagedAgent: true,
      extraEnv: { GH_AW_MODEL_ALIASES: JSON.stringify({ "worker-model": ["anthropic/claude-sonnet-5"] }) },
    },
    {
      scenario: "does not retry a successful response without a selector",
      replies: [legacyNativeReflect],
      events: ["/reflect", "launch", "/reflect"],
      launch: { model: "", effort: "", baseUrl: nativeBaseUrl },
    },
    {
      scenario: "explains the compatibility launch after two failed reads",
      replies: [null, null],
      events: ["/reflect", "/reflect", "launch", "/reflect"],
      launch: { model: "", effort: "", baseUrl: "" },
      diagnostic: "native Claude selector discovery failed after one refresh; using compatibility path",
    },
    {
      scenario: "does not retry or fall back on a terminal selector result",
      replies: [null, nativeReflect],
      events: ["/reflect", "/reflect", "/select-model"],
      selection: { status: "no_eligible_candidate", provider: "anthropic" },
      diagnostic: "returned terminal no_eligible_candidate",
    },
    {
      scenario: "does not retry discovery with the model catalogue disabled",
      replies: [null],
      events: ["/reflect", "launch", "/reflect"],
      launch: { model: "", effort: "", baseUrl: "" },
      extraEnv: { GH_AW_MODEL_CATALOG: "false" },
    },
    {
      scenario: "fails clearly when the authored default cannot be resolved after one catalogue retry",
      replies: [null, null],
      events: ["/reflect", "/reflect"],
      diagnostic: "model-catalog retrieval prevented alias resolution",
      extraEnv: { GH_AW_MODEL_ALIASES: JSON.stringify({ "": ["anthropic/claude-opus-5"] }) },
    },
    {
      scenario: "refuses an implicit Claude model when reflection is disabled after deferring the authored default",
      replies: [null],
      events: ["/reflect"],
      diagnostic: "Claude cannot resolve the authored default model in this launch",
      extraEnv: { AWF_REFLECT_ENABLED: "", GH_AW_MODEL_AGENT_CLAUDE: "", GH_AW_MODEL_ALIASES: JSON.stringify({ "": ["anthropic/claude-sonnet-5"] }) },
    },
    {
      scenario: "does not retry discovery for threat detection",
      replies: [null],
      events: ["/reflect", "launch", "/reflect"],
      launch: { model: "", effort: "", baseUrl: "" },
      extraEnv: { GH_AW_PHASE: "detection" },
    },
    {
      scenario: "uses the authored Copilot default without a selector call",
      replies: [copilotReflect],
      events: ["/reflect", "launch", "/reflect"],
      launch: { model: "claude-haiku-4.5" },
      extraEnv: copilotAliasEnv,
    },
    {
      scenario: "resolves the authored Copilot default after the first catalogue read fails",
      replies: [null, copilotReflect],
      events: ["/reflect", "/reflect", "launch", "/reflect"],
      launch: { model: "claude-haiku-4.5" },
      extraEnv: copilotAliasEnv,
    },
    {
      scenario: "normalizes the resolved Copilot default against the refreshed catalogue",
      replies: [null, { ...copilotReflect, endpoints: [{ ...copilotReflect.endpoints[0], models: ["auto", "claude-sonnet-5"] }] }],
      events: ["/reflect", "/reflect", "launch", "/reflect"],
      launch: { model: "claude-sonnet-5" },
      extraEnv: { ...copilotAliasEnv, GH_AW_MODEL_ALIASES: JSON.stringify({ "": ["copilot/auto"] }) },
    },
    {
      scenario: "shares the catalogue refreshed by the authored default with sub-agents",
      replies: [selectorReflect, copilotReflect, null],
      events: ["/reflect", "/reflect", "launch", "/reflect"],
      launch: { model: "claude-haiku-4.5", workerModel: "claude-haiku-4.5" },
      stagedAgent: true,
      extraEnv: { ...copilotAliasEnv, GH_AW_MODEL_ALIASES: JSON.stringify({ "": ["copilot/claude-haiku-4.5"], "worker-model": ["copilot/claude-haiku-4.5"] }) },
    },
    {
      scenario: "keeps the main model's price threshold when a sub-agent refresh no longer lists it",
      replies: [
        {
          endpoints: [
            {
              ...selectorReflect.endpoints[0],
              models: ["claude-haiku-5.5"],
              model_metadata: [{ id: "claude-haiku-5.5", pricing: { default: { input: 0.1, threshold: 100000 }, long_context: { input: 0.5 } } }],
            },
          ],
        },
        copilotReflect,
      ],
      events: ["/reflect", "/reflect", "launch", "/reflect"],
      launch: { model: "claude-haiku-5.5", workerModel: "claude-haiku-4.5", compactWindow: "113000" },
      stagedAgent: true,
      extraEnv: { GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "claude-haiku-5.5", GH_AW_MODEL_ALIASES: JSON.stringify({ "worker-model": ["copilot/claude-haiku-4.5"] }) },
    },
    {
      scenario: "keeps a concrete CLI model above the authored Copilot default",
      replies: [copilotReflect],
      events: ["/reflect", "launch", "/reflect"],
      launch: { model: "claude-sonnet-5", modelArg: "--model=claude-sonnet-5" },
      extraEnv: copilotAliasEnv,
      extraArgs: ["--model=claude-sonnet-5"],
    },
  ])("launch $scenario", ({ replies, events, launch, selection = nativeSelection, diagnostic, stagedAgent, extraEnv, extraArgs }) => {
    if (stagedAgent) prepareMarkdownFixtures(workerDefinition);
    const { result, calls } = runHarnessWithStub({
      extraArgs,
      extraEnv: {
        AWF_REFLECT_ENABLED: "1",
        GH_AW_SKIP_REFLECT: "false",
        GH_AW_REFLECT_TIMEOUT_MS: "60000",
        GH_AW_PHASE: "agent",
        GH_AW_MODEL_ROUTING: "",
        GH_AW_MODEL_FALLBACK: "",
        GH_AW_MODEL_CATALOG: "",
        GH_AW_MODEL_ALIASES: "",
        GH_AW_SAFE_OUTPUTS: "",
        GH_AW_LLM_PROVIDER: "anthropic",
        ANTHROPIC_MODEL: "",
        CLAUDE_CODE_EFFORT_LEVEL: "",
        ANTHROPIC_BASE_URL: "",
        ...extraEnv,
      },
      preloadScript: `
        const fs = require("node:fs");
        const path = require("node:path");
        process.env.GITHUB_WORKSPACE = process.env.GH_AW_TMP_DIR;
        if (${Boolean(stagedAgent)}) {
          process.env.TMPDIR = process.env.TMP = process.env.TEMP = process.env.GH_AW_TMP_DIR;
          const agentsDir = path.join(process.env.GH_AW_TMP_DIR, "gh-aw", ".claude", "agents");
          fs.mkdirSync(agentsDir, { recursive: true });
          fs.writeFileSync(path.join(agentsDir, "worker.md"), ${JSON.stringify(workerDefinition)});
        }
        const reflect = require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))});
        const fetchReflect = reflect.fetchAWFReflect;
        reflect.fetchAWFReflect = options => fetchReflect({ ...options, outputPath: path.join(process.env.GH_AW_TMP_DIR, "reflect.json") });
        const replies = ${JSON.stringify(replies)};
        globalThis.fetch = async (url, init) => {
          const event = new URL(url).pathname;
          fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({ event, body: init?.body && JSON.parse(init.body) }) + "\\n");
          if (event === "/select-model") return Response.json(${JSON.stringify(selection)});
          if (event !== "/reflect") throw new Error("Unexpected request: " + url);
          const reply = replies.length ? replies.shift() : { endpoints: [] };
          return reply ? Response.json(reply) : new Response(null, { status: 503 });
        };
      `,
      stubScript: `
        const fs = require("node:fs");
        const path = require("node:path");
        const { ANTHROPIC_MODEL: model, CLAUDE_CODE_EFFORT_LEVEL: effort, ANTHROPIC_BASE_URL: baseUrl, CLAUDE_CODE_AUTO_COMPACT_WINDOW: compactWindow } = process.env;
        const workerPath = path.join(process.env.GITHUB_WORKSPACE, ".claude", "agents", "worker.md");
        const workerModel = fs.existsSync(workerPath) ? JSON.parse(fs.readFileSync(workerPath, "utf8").split("\\n", 3)[1]).model : undefined;
        const modelArg = process.argv.find(arg => arg.startsWith("--model="));
        fs.appendFileSync(process.env.CLAUDE_HARNESS_STUB_CALLS, JSON.stringify({ event: "launch", model, effort, baseUrl, workerModel, modelArg, compactWindow }) + "\\n");
      `,
    });
    expect(result.status, result.stderr).toBe(launch ? 0 : 1);
    expect(calls.map(call => call.event)).toEqual(events);
    if (launch) expect(calls.find(call => call.event === "launch")).toMatchObject(launch);
    if (events.includes("/select-model")) expect(calls.find(call => call.event === "/select-model").body).toMatchObject({ provider: "anthropic", endpoints: ["/v1/messages"] });
    if (diagnostic) expect(result.stderr).toMatch(diagnostic);
  });

  it("calls POST /select-model for sandboxed Claude with omitted model or auto and clears effort when null", async () => {
    const tmpDir = makeHarnessTempDir("claude-select-model-");
    try {
      const requests = [];
      const childEnv = await buildClaudeChildEnv(selectorReflect, { AWF_REFLECT_ENABLED: "1", GH_AW_LLM_PROVIDER: "github", GH_AW_TMP_DIR: tmpDir, CLAUDE_CODE_EFFORT_LEVEL: "" }, () => {}, {
        fetchImpl: async (_url, init) => {
          requests.push(JSON.parse(String(init?.body || "{}")));
          return /** @type {any} */ {
            ok: true,
            status: 200,
            json: async () => ({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: null, tier: "standard", selection_source: "tier_fallback" }),
          };
        },
      });
      expect(requests).toEqual([{ provider: "copilot", endpoints: ["/v1/messages"], candidate_models: ["claude-*"], supported_efforts: ["low", "medium", "high", "xhigh", "max"] }]);
      expect(childEnv.ANTHROPIC_MODEL).toBe("claude-sonnet-5");
      expect(childEnv.CLAUDE_CODE_EFFORT_LEVEL).toBeUndefined();

      // Explicit user-supplied CLAUDE_CODE_EFFORT_LEVEL="auto" is preserved when AWF returns effort: null,
      // while an explicit effort override rejects a mismatched null answer.
      const preservedAutoEnv = await buildClaudeChildEnv(selectorReflect, { AWF_REFLECT_ENABLED: "1", GH_AW_LLM_PROVIDER: "github", GH_AW_TMP_DIR: tmpDir, CLAUDE_CODE_EFFORT_LEVEL: "auto" }, () => {}, {
        fetchImpl: async () => /** @type {any} */ ({
          ok: true,
          status: 200,
          json: async () => ({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: null, tier: "standard", selection_source: "tier_fallback" }),
        }),
      });
      expect(preservedAutoEnv.CLAUDE_CODE_EFFORT_LEVEL).toBe("auto");

      const preservedHighEnv = await buildClaudeChildEnv(selectorReflect, { AWF_REFLECT_ENABLED: "1", GH_AW_LLM_PROVIDER: "github", GH_AW_TMP_DIR: tmpDir, CLAUDE_CODE_EFFORT_LEVEL: "high" }, () => {}, {
        fetchImpl: async () => /** @type {any} */ ({
          ok: true,
          status: 200,
          json: async () => ({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: "high", tier: "standard", selection_source: "tier_fallback" }),
        }),
      });
      expect(preservedHighEnv.CLAUDE_CODE_EFFORT_LEVEL).toBe("high");

      await expect(
        buildClaudeChildEnv(selectorReflect, { AWF_REFLECT_ENABLED: "1", GH_AW_LLM_PROVIDER: "github", GH_AW_TMP_DIR: tmpDir, CLAUDE_CODE_EFFORT_LEVEL: "high" }, () => {}, {
          fetchImpl: async () => /** @type {any} */ ({
            ok: true,
            status: 200,
            json: async () => ({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: null, tier: "standard", selection_source: "tier_fallback" }),
          }),
        })
      ).rejects.toThrow(/requested reasoning effort "high"/);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("selects only omitted effort when Claude's main launch sets CLAUDE_CODE_EFFORT_LEVEL=unset", async () => {
    const tmpDir = makeHarnessTempDir("claude-select-unset-");
    try {
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "agent", GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "auto?effort=high", CLAUDE_CODE_EFFORT_LEVEL: "unset", GH_AW_TMP_DIR: tmpDir };
      const requests = [];
      const childEnv = await buildClaudeChildEnv(selectorReflect, env, () => {}, {
        fetchImpl: async (_url, init) => {
          requests.push(JSON.parse(String(init?.body)));
          return Response.json({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: null, tier: "standard" });
        },
      });

      expect(requests).toEqual([{ provider: "copilot", endpoints: ["/v1/messages"], candidate_models: ["claude-*"], supported_efforts: [] }]);
      expect(childEnv).toMatchObject({ ANTHROPIC_MODEL: "claude-sonnet-5", CLAUDE_CODE_EFFORT_LEVEL: "unset" });
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent", "model-resolution.json"), "utf8"))).toMatchObject([
        { engine: "claude", role: "main", status: "resolved", resolved_model: "claude-sonnet-5", effort: null, selection_source: "tier_fallback" },
      ]);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it.each([
    ["no environment effort", {}],
    ["an unset environment effort", { CLAUDE_CODE_EFFORT_LEVEL: "unset" }],
  ])("forwards runtime CLI --effort as effort_override with %s", async (_scenario, effortEnv) => {
    const tmpDir = makeHarnessTempDir("claude-select-effort-");
    try {
      let body = null;
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "auto", GH_AW_TMP_DIR: tmpDir, ...effortEnv };
      const childEnv = await buildClaudeChildEnv(selectorReflect, env, () => {}, {
        cliEffort: "high",
        fetchImpl: async (_url, init) => {
          body = JSON.parse(String(init?.body || "{}"));
          return /** @type {any} */ {
            ok: true,
            status: 200,
            json: async () => ({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: "high", tier: "standard", selection_source: "tier_fallback" }),
          };
        },
      });
      expect(body).toMatchObject({ effort_override: "high", supported_efforts: expect.arrayContaining(["high"]) });
      expect(childEnv.ANTHROPIC_MODEL).toBe("claude-sonnet-5");
      expect(childEnv.CLAUDE_CODE_EFFORT_LEVEL).toBe(effortEnv.CLAUDE_CODE_EFFORT_LEVEL);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it.each([
    ["auto", ["copilot/claude-haiku-4.5"], "claude-haiku-4.5", 0],
    ["github-copilot/auto", ["copilot/claude-haiku-4.5"], "claude-haiku-4.5", 0],
    ["auto", ["copilot/auto", "large"], "claude-sonnet-5", 1],
  ])("launches Claude with %s and models.auto=%j as %s", async (model, aliases, expectedModel, selectorCalls) => {
    const tmpDir = makeHarnessTempDir("claude-auto-alias-");
    try {
      const reflectData = { ...selectorReflect, endpoints: [{ ...selectorReflect.endpoints[0], models: ["claude-sonnet-5", "claude-haiku-4.5"] }] };
      const fetchImpl = vi.fn(async () => Response.json({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: null, tier: "standard", selection_source: "tier_fallback" }));
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "agent", GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: model, GH_AW_MODEL_ALIASES: JSON.stringify({ auto: aliases }), GH_AW_TMP_DIR: tmpDir };
      const childEnv = await buildClaudeChildEnv(reflectData, env, () => {}, { fetchImpl });
      expect(fetchImpl).toHaveBeenCalledTimes(selectorCalls);
      expect(childEnv.ANTHROPIC_MODEL).toBe(expectedModel);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it.each([
    ["github/auto", "1"],
    ["copilot/auto", undefined],
  ])("resolves a qualified Claude auto alias %s on Anthropic with explicit provider marker %s", async (model, explicitProvider) => {
    const tmpDir = makeHarnessTempDir("claude-auto-alias-provider-");
    try {
      const fetchImpl = vi.fn();
      const reflectData = { ...selectorReflect, endpoints: [...selectorReflect.endpoints, { ...legacyNativeReflect.endpoints[0], models: ["claude-haiku-4-5"] }] };
      const env = {
        AWF_REFLECT_ENABLED: "1",
        GH_AW_PHASE: "agent",
        GH_AW_LLM_PROVIDER: "anthropic",
        GH_AW_LLM_PROVIDER_EXPLICIT: explicitProvider,
        ANTHROPIC_MODEL: model,
        GH_AW_MODEL_ALIASES: JSON.stringify({ auto: ["copilot/claude-sonnet-5", "anthropic/claude-haiku-4-5"] }),
        GH_AW_TMP_DIR: tmpDir,
      };
      const childEnv = await buildClaudeChildEnv(reflectData, env, () => {}, { fetchImpl });
      expect(fetchImpl).not.toHaveBeenCalled();
      expect(childEnv).toMatchObject({ ANTHROPIC_MODEL: "claude-haiku-4-5", ANTHROPIC_BASE_URL: nativeBaseUrl });
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("skips POST /select-model and resolveClaudeAutoModel when engine.model-catalog is false", async () => {
    const tmpDir = makeHarnessTempDir("claude-catalog-false-");
    try {
      const fetchImpl = vi.fn();
      const childEnv = await buildClaudeChildEnv(selectorReflect, { AWF_REFLECT_ENABLED: "1", GH_AW_LLM_PROVIDER: "github", GH_AW_MODEL_CATALOG: "false", ANTHROPIC_MODEL: "auto", GH_AW_TMP_DIR: tmpDir }, () => {}, { fetchImpl });
      expect(fetchImpl).not.toHaveBeenCalled();
      expect(childEnv.ANTHROPIC_MODEL).toBe("auto");
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("falls back to resolveClaudeAutoModel compatibility when /reflect omits model_selector", async () => {
    const tmpDir = makeHarnessTempDir("claude-compat-");
    try {
      const oldReflect = { endpoints: selectorReflect.endpoints };
      const childEnv = await buildClaudeChildEnv(
        oldReflect,
        { AWF_REFLECT_ENABLED: "1", GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "auto", GH_AW_MODEL_ALIASES: JSON.stringify({ auto: ["copilot/claude-haiku-4.5"] }), GH_AW_TMP_DIR: tmpDir },
        () => {}
      );
      expect(childEnv.ANTHROPIC_MODEL).toBe("claude-sonnet-5");
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("uses POST /select-model during threat detection only for explicit/inherited auto when catalog is enabled", async () => {
    const tmpDir = makeHarnessTempDir("claude-detection-selector-");
    try {
      const skippedFetch = vi.fn();
      // Default detection alias, empty model, and model-catalog: false must never call POST /select-model.
      const defaultEnv = await buildClaudeChildEnv(selectorReflect, { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "detection", GH_AW_TMP_DIR: tmpDir }, () => {}, {
        fetchImpl: skippedFetch,
      });
      expect(defaultEnv.ANTHROPIC_MODEL).toBe("claude-sonnet-5");
      const emptyEnv = await buildClaudeChildEnv(selectorReflect, { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "", GH_AW_TMP_DIR: tmpDir }, () => {}, {
        fetchImpl: skippedFetch,
      });
      expect(emptyEnv.ANTHROPIC_MODEL).toBe("");
      const noCatalogEnv = await buildClaudeChildEnv(
        selectorReflect,
        { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_LLM_PROVIDER: "github", GH_AW_MODEL_CATALOG: "false", ANTHROPIC_MODEL: "auto", GH_AW_TMP_DIR: tmpDir },
        () => {},
        { fetchImpl: skippedFetch }
      );
      expect(noCatalogEnv.ANTHROPIC_MODEL).toBe("auto");
      expect(skippedFetch).not.toHaveBeenCalled();

      // Explicit or inherited auto during detection calls POST /select-model without writing agent/model-resolution.json.
      let body = null;
      const autoEnv = await buildClaudeChildEnv(selectorReflect, { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_LLM_PROVIDER: "github", ANTHROPIC_MODEL: "auto", GH_AW_TMP_DIR: tmpDir }, () => {}, {
        fetchImpl: async (_url, init) => {
          body = JSON.parse(String(init?.body || "{}"));
          return {
            ok: true,
            status: 200,
            json: async () => ({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: "medium", tier: "standard", selection_source: "tier_fallback" }),
          };
        },
      });
      expect(body).toMatchObject({ provider: "copilot", endpoints: ["/v1/messages"], candidate_models: ["claude-*"] });
      expect(autoEnv.ANTHROPIC_MODEL).toBe("claude-sonnet-5");
      expect(autoEnv.CLAUDE_CODE_EFFORT_LEVEL).toBe("medium");
      expect(fs.existsSync(path.join(tmpDir, "agent", "model-resolution.json"))).toBe(false);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });
});
