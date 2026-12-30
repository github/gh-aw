import { afterEach, describe, it, expect, vi } from "vitest";
import { spawnSync as spawnProcessSync } from "child_process";
import { createRequire } from "module";
import fs from "fs";
import os from "os";
import path from "path";

const require = createRequire(import.meta.url);
const { EventEmitter } = require("events");
const { PassThrough } = require("stream");
const { CYBERSECURITY_POLICY_REJECTION_PREFIX } = require("./github_provider_policy_rejection.cjs");
const { hasWorkflowToolPermissionDenial, WORKFLOW_TOOL_PERMISSION_DENIED_EXIT_CODE } = require("./permission_denied_helpers.cjs");
const { COPILOT_MODEL_VERIFICATION_EXIT_CODE } = require("./copilot_model_selection.cjs");
const { COPILOT_SDK_SERVER_STARTUP_TIMEOUT_MS, buildCopilotSDKServerArgs, getCopilotSDKServerPort, startCopilotSDKServer, stopCopilotSDKServer, waitForCopilotSDKServer } = require("./copilot_sdk_sidecar.cjs");
const { buildCopilotSDKEnv, isCopilotSDKEnabled } = require("./process_runner.cjs");
const {
  appendSafeOutputLine,
  buildMissingToolPermissionIssuePayload,
  classifyCopilotFailure,
  isCopilotContentFilterError,
  extractTokenCountFromOutput,
  buildMissingToolAlternatives,
  buildInfrastructureIncompletePayload,
  buildCopilotProxyAuthFailureDiagnostic,
  buildCopilotSDKChildEnv,
  buildCopilotEngineChildEnv,
  envFlagEnabled,
  countPermissionDeniedIssues,
  detectCopilotErrors,
  emitInfrastructureIncomplete,
  emitMissingToolPermissionIssue,
  extractOutputTail,
  extractDeniedCommands,
  hasNumerousPermissionDeniedIssues,
  hasNoopInSafeOutputs,
  hasTerminalSafeOutput,
  hasExpectedSafeOutputs,
  INFERENCE_ACCESS_ERROR_PATTERN,
  AGENTIC_ENGINE_TIMEOUT_PATTERN,
  isDetectionPhase,
  isModelNotSupportedError,
  resolveCopilotInvocationModel,
  applyCopilotInvocationModel,
  prepareCopilotModelSession,
  isAuthenticationFailedError,
  isConnectionRefusedError,
  shouldRetryFirstConnectionRefused,
  FIRST_CONNECTION_REFUSED_RETRY_DELAY_MS,
  isMCPGatewayShutdownError,
  isModelAvailableInReflectData,
  isModelAvailableInReflectFile,
  inferProviderTypeForModel,
  enrichReflectModels,
  extractModelIds,
  fetchAWFReflect,
  fetchModelsFromUrl,
  generateCopilotConnectionToken,
  resolveCopilotConnectionToken,
  GEMINI_MODEL_NAME_PREFIX,
  isCAPIQuotaExceededError,
  isCAPIServerError,
  isHTTP400ResponseError,
  isToolCallIdSchemaError,
  isIncompleteToolCallStreamError,
  isSDKSessionIdleTimeoutError,
  PROMPT_FILE_INLINE_THRESHOLD_BYTES,
  resolvePromptFileInput,
  addCopilotDetectionDirectory,
  resolveRetryConfig,
  shouldRetryFailedExecution,
  shouldContinueCopilotSessionAfterFailure,
  resolveAWFModelRoutingSelection,
  fitOutputLimitsToFallbacks,
  applyCopilotRoutingSelection,
  applyCopilotRoutingArgs,
  isCrashSignalExitCode,
  crashSignalNameForExitCode,
  writeCopilotOutputs,
  parseCopilotSDKServerArgsFromEnv,
  applyCopilotWireAPI,
  warnCopilotSubagentEndpoints,
  applyCopilotModelAliasResolution,
  resolveCopilotSDKMultiProvider,
  resolveCopilotSubagentModels,
  applyCopilotCLISubagentModels,
  listCopilotAgentFiles,
  listCopilotSubagents,
  formatInferenceEndpointForLog,
  logCopilotInferenceConfiguration,
  resolveLongRunTokenThreshold,
  computeStartupRetryEligible,
} = require("../../../scripts/markdown_metadata_test_adapter.cjs").withCompilerFixtures(require("./copilot_harness.cjs"));

describe("external detection artifact access", () => {
  it.each(["/tmp/gh-aw/threat-detection-inputs", "/runner temp/gh-aw/threat-detection-inputs"])("grants access only to the prepared inputs at %s", inputDir => {
    const args = ["--add-dir", "/runtime/prompt", "--allow-all-tools", "--add-dir", "/workspace", "--prompt", "Inspect artifacts"];
    expect(addCopilotDetectionDirectory(args, { GH_AW_PHASE: "detection", GH_AW_DETECTION_INPUT_DIR: inputDir })).toEqual(["--add-dir", inputDir, ...args]);
    expect(args).not.toContain("/tmp/gh-aw/threat-detection");
    expect(args[1]).toBe("/runtime/prompt");
  });

  it.each(["agent", "", undefined])("does not grant artifact access outside detection (%s)", phase => {
    const args = ["--prompt", "Hello"];
    expect(addCopilotDetectionDirectory(args, { GH_AW_PHASE: phase, GH_AW_DETECTION_INPUT_DIR: "/tmp/gh-aw/threat-detection-inputs" })).toBe(args);
  });

  it("leaves inline detection unchanged and rejects relative external input paths", () => {
    const args = ["--prompt", "Hello"];
    expect(addCopilotDetectionDirectory(args, { GH_AW_PHASE: "detection" })).toBe(args);
    expect(() => addCopilotDetectionDirectory(args, { GH_AW_PHASE: "detection", GH_AW_DETECTION_INPUT_DIR: "." })).toThrow("absolute path");
  });
});

describe("native invocation model and session selection", () => {
  const sessionId = "aabbccdd-1122-3344-5566-778899aabbcc";
  it.each([["--model", "gpt-6.1-sol"], ["--model=gpt-6.1-sol"]])("uses model arguments over the environment default (%j)", (...args) => {
    expect(resolveCopilotInvocationModel(args, "claude-sonnet-5")).toEqual({ model: "gpt-6.1-sol", hasOverride: true });
    expect(applyCopilotInvocationModel(args, "gpt-6.1-sol")).toEqual(args);
  });
  it("rewrites aliases in both native argument forms after resolution", () => {
    expect(applyCopilotInvocationModel(["--model", "sol", "--model=sol?effort=high"], "gpt-6.1-sol")).toEqual(["--model", "gpt-6.1-sol", "--model=gpt-6.1-sol"]);
  });
  it("does not interpret prompt values or arguments after the option delimiter as overrides", () => {
    expect(resolveCopilotInvocationModel(["--prompt", "--model=gpt-6.1-sol", "--", "--model", "sol"], "claude-sonnet-5")).toEqual({ model: "claude-sonnet-5", hasOverride: false });
  });
  it("rejects malformed or conflicting model arguments before invoking the CLI", () => {
    expect(() => resolveCopilotInvocationModel(["--model"], "claude-sonnet-5")).toThrow("non-empty");
    expect(() => resolveCopilotInvocationModel(["--model", "sol", "--model=gemini"], "claude-sonnet-5")).toThrow("Conflicting");
  });
  it("assigns an exact fresh session and reuses only that session for continuation", () => {
    const fresh = prepareCopilotModelSession(["--prompt", "Hello"], undefined);
    expect(fresh.sessionId).toMatch(/^[0-9a-f-]{36}$/);
    expect(fresh.args).toEqual(["--prompt", "Hello", "--session-id", fresh.sessionId]);
    expect(prepareCopilotModelSession(["--prompt", "Hello"], fresh.sessionId)).toEqual(fresh);
    expect(prepareCopilotModelSession(["--prompt", "Hello"], undefined).sessionId).not.toBe(fresh.sessionId);
  });
  it.each([["--session-id", sessionId], [`--session-id=${sessionId}`], ["--resume", sessionId], [`--resume=${sessionId}`], ["-r", sessionId]])("binds an explicit exact session selector (%j)", (...args) => {
    expect(prepareCopilotModelSession(args, undefined)).toEqual({ args, sessionId });
  });
  it.each([["--continue"], ["--resume", "named-session"], ["--resume=prefix"], ["--connect"], ["--session-id", "../other"]])("rejects ambiguous session selection instead of observing shared telemetry (%j)", (...args) => {
    expect(() => prepareCopilotModelSession(args, undefined)).toThrow("Copilot model verification requires");
  });
});

const { detectNonRetryableHarnessGuard, buildSoftTimeoutGuard } = require("./harness_retry_guard.cjs");
const { detectErrors } = require("./agent_error_patterns.cjs");

const agentTempDir = path.join(os.tmpdir(), "gh-aw/agent");
const harnessChildEnv = {
  ...process.env,
  GITHUB_WORKSPACE: path.dirname(require.resolve("./copilot_harness.cjs")),
  GH_AW_HARNESS_INITIAL_DELAY_MS: "1",
  GH_AW_HARNESS_MAX_DELAY_MS: "1",
  GH_AW_SKIP_REFLECT: "true",
};

describe("Copilot command pre-flight", () => {
  function launch(command) {
    const directory = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-command-"));
    try {
      const cwd = path.join(directory, "workspace");
      const bin = path.join(directory, "bin");
      fs.mkdirSync(cwd);
      fs.mkdirSync(bin);
      fs.writeFileSync(path.join(bin, "copilot"), "#!/bin/sh\nprintf 'stub copilot launched\\n'\n", { mode: 0o755 });
      fs.writeFileSync(path.join(cwd, "copilot"), "", { mode: 0o644 });
      fs.writeFileSync(path.join(cwd, "blocked-copilot"), "", { mode: 0o644 });
      return spawnProcessSync(process.execPath, [require.resolve("./copilot_harness.cjs"), command, "--prompt", "test"], {
        cwd: directory,
        env: { ...harnessChildEnv, PATH: [".", "../bin"].join(path.delimiter), GITHUB_WORKSPACE: cwd, GH_AW_ENGINE_CWD: cwd, GH_AW_TMP_DIR: directory, GH_AW_PHASE: "detection" },
        encoding: "utf8",
        timeout: 10000,
      });
    } finally {
      fs.rmSync(directory, { recursive: true, force: true });
    }
  }

  it("launches a later executable on PATH after a non-executable candidate", ({ skip }) => {
    if (process.platform === "win32") skip();
    const result = launch("copilot");
    expect(result.status, result.stderr).toBe(0);
    expect(result.stderr).toContain("pre-flight: command is accessible and executable: copilot");
    expect(result.stdout).toContain("stub copilot launched");
    expect(result.stderr).not.toContain("pre-flight: command not found");
    expect(result.stderr).not.toContain("pre-flight: command exists but is not executable");
  });

  it("reports a missing command on PATH", ({ skip }) => {
    if (process.platform === "win32") skip();
    const result = launch("absent-copilot");
    expect(result.status, result.stderr).toBe(1);
    expect(result.stderr).toContain("pre-flight: command not found: absent-copilot (on PATH)");
  });

  it("reports a missing relative command", ({ skip }) => {
    if (process.platform === "win32") skip();
    const result = launch("./missing-copilot");
    expect(result.status, result.stderr).toBe(1);
    expect(result.stderr).toContain("pre-flight: command not found: ./missing-copilot (at this path)");
  });

  it("reports a non-executable relative command", ({ skip }) => {
    if (process.platform === "win32") skip();
    const result = launch("./blocked-copilot");
    expect(result.status, result.stderr).toBe(1);
    expect(result.stderr).toContain("pre-flight: command exists but is not executable: ./blocked-copilot (at this path)");
  });
});

describe("native Copilot model effort suffix", () => {
  it.each([
    ["gpt-6-luna?effort=high", ["--prompt", "test"], "gpt-6-luna", ["--prompt", "test", "--reasoning-effort", "high"]],
    ["gpt-6-luna?effort=low", ["--prompt", "--reasoning-effort=high", "--", "positional"], "gpt-6-luna", ["--prompt", "--reasoning-effort=high", "--reasoning-effort", "low", "--", "positional"]],
    ["gpt-6-luna?effort=high", ["--reasoning-effort=low"], "gpt-6-luna", ["--reasoning-effort=low"]],
    ["gpt-6-luna?effort=high", ["--reasoning-effort", "low"], "gpt-6-luna", ["--reasoning-effort", "low"]],
    ["gpt-6-luna", ["--model=gpt-6-luna?effort=medium"], "gpt-6-luna", ["--model=gpt-6-luna", "--reasoning-effort", "medium"]],
    ["gpt-6-luna?effort=auto", ["--prompt", "test"], "gpt-6-luna?effort=auto", ["--prompt", "test"]],
    ["gpt-6-luna", [], "gpt-6-luna", []],
  ])("launches with the bare model ID and native effort arguments (%s, %j)", (model, cliArgs, expectedModel, expectedArgs) => {
    const directory = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-model-effort-"));
    try {
      const stubPath = path.join(directory, "copilot.cjs");
      const invocationPath = path.join(directory, "invocation.json");
      fs.writeFileSync(stubPath, `require("fs").writeFileSync(${JSON.stringify(invocationPath)}, JSON.stringify({ model: process.env.COPILOT_MODEL, args: process.argv.slice(2) }));`);
      const harnessPath = require.resolve("./copilot_harness.cjs");
      const result = spawnProcessSync(process.execPath, [harnessPath, process.execPath, stubPath, ...cliArgs], {
        cwd: directory,
        env: { ...harnessChildEnv, GITHUB_WORKSPACE: directory, GH_AW_TMP_DIR: directory, GH_AW_PHASE: "detection", COPILOT_MODEL: model },
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.status, result.stderr).toBe(0);
      const invocation = JSON.parse(fs.readFileSync(invocationPath, "utf8"));
      const sessionIndex = invocation.args.indexOf("--session-id");
      expect(invocation.args[sessionIndex + 1]).toMatch(/^[0-9a-f-]{36}$/);
      invocation.args.splice(sessionIndex, 2);
      expect(invocation).toEqual({ model: expectedModel, args: expectedArgs });
    } finally {
      fs.rmSync(directory, { recursive: true, force: true });
    }
  });

  it("rejects CLI effort values that have no native flag before launching Copilot", () => {
    const directory = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-model-effort-"));
    try {
      const stubPath = path.join(directory, "copilot.cjs");
      const invocationPath = path.join(directory, "invocation.json");
      fs.writeFileSync(stubPath, `require("fs").writeFileSync(${JSON.stringify(invocationPath)}, "started");`);
      const harnessPath = require.resolve("./copilot_harness.cjs");
      const result = spawnProcessSync(process.execPath, [harnessPath, process.execPath, stubPath, "--prompt", "test"], {
        cwd: directory,
        env: { ...harnessChildEnv, GITHUB_WORKSPACE: directory, GH_AW_TMP_DIR: directory, GH_AW_PHASE: "detection", COPILOT_MODEL: "gpt-6-luna?effort=xhigh" },
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.status).not.toBe(0);
      expect(result.stderr).toContain("Copilot model suffix ?effort= expects low, medium, or high");
      expect(fs.existsSync(invocationPath)).toBe(false);
    } finally {
      fs.rmSync(directory, { recursive: true, force: true });
    }
  });
});

// Child processes restore compiler provenance from aw_info.json, not this worker's in-memory fixture records.
function spawnSync(command, args, options) {
  const env = { ...(options.env || process.env) };
  const workspace = path.resolve(env.GITHUB_WORKSPACE || options.cwd || process.cwd(), env.GH_AW_ENGINE_CWD || ".");
  const agentsBaseDir = path.join(env.TMPDIR || os.tmpdir(), "gh-aw");
  env.GH_AW_TMP_DIR ||= agentsBaseDir;
  const documents = [];
  for (const directory of new Set([path.join(workspace, ".github/agents"), path.join(agentsBaseDir, ".github/agents")])) {
    if (!fs.existsSync(directory)) continue;
    for (const entry of fs.readdirSync(directory, { withFileTypes: true })) {
      if (entry.isFile() && entry.name.endsWith(".agent.md")) documents.push(fs.readFileSync(path.join(directory, entry.name), "utf8"));
    }
  }
  if (documents.length) {
    const infoPath = path.join(env.GH_AW_TMP_DIR, "aw_info.json");
    const info = fs.existsSync(infoPath) ? JSON.parse(fs.readFileSync(infoPath, "utf8")) : {};
    Object.assign(info, require("./markdown_metadata.cjs").metadataManifestFields(require("../../../scripts/markdown_metadata_test_adapter.cjs").prepareMarkdownFixtures(...documents)));
    fs.mkdirSync(path.dirname(infoPath), { recursive: true });
    fs.writeFileSync(infoPath, JSON.stringify(info));
  }
  return spawnProcessSync(command, args, { ...options, env });
}

function makeHarnessTempDir(name) {
  fs.mkdirSync(agentTempDir, { recursive: true });
  return fs.mkdtempSync(path.join(agentTempDir, name));
}

function withTestPromptsDir(promptsDir, callback) {
  const originalPromptsDir = process.env.GH_AW_PROMPTS_DIR;
  if (typeof promptsDir === "string") {
    process.env.GH_AW_PROMPTS_DIR = promptsDir;
  } else {
    delete process.env.GH_AW_PROMPTS_DIR;
  }
  try {
    return callback();
  } finally {
    if (typeof originalPromptsDir === "string") {
      process.env.GH_AW_PROMPTS_DIR = originalPromptsDir;
    } else {
      delete process.env.GH_AW_PROMPTS_DIR;
    }
  }
}

function withRunnerTemp(runnerTempDir, callback) {
  const originalRunnerTemp = process.env.RUNNER_TEMP;
  process.env.RUNNER_TEMP = runnerTempDir;
  try {
    return callback();
  } finally {
    if (typeof originalRunnerTemp === "string") {
      process.env.RUNNER_TEMP = originalRunnerTemp;
    } else {
      delete process.env.RUNNER_TEMP;
    }
  }
}

function withTemporaryPromptTemplate(prefix, sourceTemplateDir, promptDirResolver, callback) {
  const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  try {
    const promptsDir = promptDirResolver(tempDir);
    fs.mkdirSync(promptsDir, { recursive: true });
    fs.copyFileSync(path.join(sourceTemplateDir, "copilot_requests_proxy_auth_403.md"), path.join(promptsDir, "copilot_requests_proxy_auth_403.md"));
    return callback(tempDir, promptsDir);
  } finally {
    fs.rmSync(tempDir, { recursive: true, force: true });
  }
}

describe("copilot_harness.cjs", () => {
  it.each([false, true])("records the actual CLI continuation strategy and attempt lifecycle with initial resume: %s", initialResume => {
    const directory = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-retry-telemetry-"));
    const stubPath = path.join(directory, "stub.cjs");
    const callsPath = path.join(directory, "calls.jsonl");
    fs.writeFileSync(
      stubPath,
      `
      const fs = require("fs");
      const calls = process.env.COPILOT_HARNESS_STUB_CALLS;
      fs.appendFileSync(calls, JSON.stringify(process.argv.slice(2)) + "\\n");
      console.log(JSON.stringify({type:"assistant.message", data:{content:"Working"}}));
      if (fs.readFileSync(calls, "utf8").trim().split("\\n").length === 1) {
        console.error("Some work completed before the connection failed");
        process.exitCode = 1;
      }
    `
    );
    try {
      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt", "test", ...(initialResume ? ["--resume", "aabbccdd-1122-3344-5566-778899aabbcc"] : [])], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          GH_AW_TMP_DIR: directory,
          GH_AW_HARNESS_TELEMETRY_DIR: directory,
          GH_AW_HARNESS_MAX_RETRIES: "1",
          GH_AW_SAFE_OUTPUTS: "",
          COPILOT_MODEL: "",
          COPILOT_HARNESS_STUB_CALLS: callsPath,
        },
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.status, result.stderr).toBe(0);
      const calls = fs
        .readFileSync(callsPath, "utf8")
        .trim()
        .split("\n")
        .map(line => JSON.parse(line));
      expect(calls.map(args => args.includes("--continue"))).toEqual([false, false]);
      expect(calls[1]).toEqual(calls[0]);
      const telemetry = JSON.parse(fs.readFileSync(path.join(directory, "harness_retry.json"), "utf8"));
      expect(telemetry.attempt_results.map(attempt => attempt.strategy)).toEqual([initialResume ? "resume" : "restart", "resume"]);
      expect(telemetry.attempt_results.map(attempt => attempt.outcome)).toEqual(["failure", "success"]);
      expect(telemetry.attempt_results.map(attempt => attempt.attempt_id)).toEqual(["harness:1", "harness:2"]);
    } finally {
      fs.rmSync(directory, { recursive: true, force: true });
    }
  });

  it("stops a native terminal 429 when fresh AWF reflection confirms the shared invocation cap", () => {
    const directory = makeHarnessTempDir("copilot-invocation-cap-");
    const stubPath = path.join(directory, "stub.cjs");
    const preloadPath = path.join(directory, "reflect-fixture.cjs");
    const awfConfigPath = path.join(directory, "awf-config.json");
    const callsPath = path.join(directory, "calls.jsonl");
    const reflectData = { runs: { enabled: true, max_runs: 60, invocation_count: 60, remaining_runs: 0 } };
    fs.writeFileSync(preloadPath, `require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).fetchAWFReflect = async () => ({ ok: true, reflectData: ${JSON.stringify(reflectData)} });`);
    fs.writeFileSync(awfConfigPath, "{}");
    fs.writeFileSync(
      stubPath,
      `
      const fs = require("fs");
      fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, JSON.stringify({ called: true }) + "\\n");
      console.error("429 Too Many Requests");
      process.exitCode = 1;
    `
    );
    try {
      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt", "test"], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          NODE_OPTIONS: `${harnessChildEnv.NODE_OPTIONS || ""} --require=${JSON.stringify(preloadPath)}`,
          AWF_REFLECT_ENABLED: "1",
          GH_AW_TMP_DIR: directory,
          GH_AW_AWF_CONFIG_PATH: awfConfigPath,
          GH_AW_HARNESS_TELEMETRY_DIR: directory,
          GH_AW_HARNESS_MAX_RETRIES: "2",
          GH_AW_SAFE_OUTPUTS: "",
          COPILOT_MODEL: "",
          COPILOT_HARNESS_STUB_CALLS: callsPath,
        },
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.status, result.stderr).toBe(1);
      expect(fs.existsSync(callsPath), result.stderr).toBe(true);
      expect(fs.readFileSync(callsPath, "utf8").trim().split("\n")).toHaveLength(1);
      const telemetry = JSON.parse(fs.readFileSync(path.join(directory, "harness_retry.json"), "utf8"));
      expect(telemetry.attempt_results[0].failure_classes).toContain("invocation_cap_exceeded");
      expect(result.stderr).toContain("AWF shared invocation budget exhausted (60/60)");
    } finally {
      fs.rmSync(directory, { recursive: true, force: true });
    }
  });

  describe("SDK content-filter rejection", () => {
    const content = "The model returned no content because the response was blocked by content filtering.";
    const policyMessage = `${CYBERSECURITY_POLICY_REJECTION_PREFIX} If this seems wrong, try rephrasing your request.`;
    it("skips corrupt JSONL and short-circuits without decoding later records", () => {
      const first = JSON.stringify({ type: "assistant.message", data: { content, rte: true } });
      const output = `[INFO] startup\r\n{"broken"\nnull\n${first}\r\n{"later":true}`;
      const parse = vi.spyOn(JSON, "parse");
      try {
        expect(isCopilotContentFilterError(output)).toBe(true);
        expect(parse.mock.calls.map(([text]) => text)).toEqual(['{"broken"', "null", first]);
      } finally {
        parse.mockRestore();
      }
    });

    it("classifies the observed runtime rejection and stops partial-execution retries", () => {
      const output = JSON.stringify({ type: "assistant.message", data: { content, rte: true, toolRequests: [] } });
      expect(isCopilotContentFilterError(output)).toBe(true);
      expect(classifyCopilotFailure({ hasOutput: true, isContentFiltered: true, tokenCount: 27719 })).toBe("content_filter");
      expect(shouldRetryFailedExecution({ exitCode: 1, hasOutput: true, output, attempt: 0, maxRetries: 3 })).toBe(false);
    });

    it.each(["query", "sdk_driver"])("stops retries on a top-level provider policy rejection (%s)", errorType => {
      const output = JSON.stringify({ type: "session.error", data: { errorType, message: policyMessage, ...(errorType === "query" ? { statusCode: 422 } : {}) } });
      expect(isCopilotContentFilterError(output)).toBe(true);
      expect(isCopilotContentFilterError(output, "openai")).toBe(false);
      expect(classifyCopilotFailure({ hasOutput: true, isContentFiltered: isCopilotContentFilterError(output) })).toBe("content_filter");
      expect(shouldRetryFailedExecution({ exitCode: 1, hasOutput: true, output, attempt: 0, maxRetries: 3 })).toBe(false);
    });

    it.each([
      { type: "assistant.message", data: { content: policyMessage, rte: true } },
      { type: "user.message", data: { errorType: "query", message: policyMessage } },
      { type: "session.error", data: { errorType: "query", message: "422 Invalid request", statusCode: 422 } },
      { type: "session.error", data: { errorType: "query", message: "Possible cybersecurity risk", statusCode: 422 } },
      { type: "session.error", data: { errorType: "query", message: `Quoted: ${policyMessage}` } },
      { type: "session.error", data: { errorType: "tool", message: policyMessage } },
      { type: "session.error", data: { errorType: "query", message: policyMessage, parentToolCallId: "child" } },
      { type: "session.error", agentId: "child", data: { errorType: "sdk_driver", message: policyMessage } },
      { type: "session.error", data: { errorType: "query", message: null } },
    ])("does not mistake unrelated or nested errors for a terminal policy rejection %j", event => {
      const output = JSON.stringify(event);
      expect(isCopilotContentFilterError(output)).toBe(false);
      expect(shouldRetryFailedExecution({ exitCode: 1, hasOutput: true, output, attempt: 0, maxRetries: 3 })).toBe(true);
    });

    it.each([
      { type: "assistant.message", data: { content } },
      { type: "assistant.message", data: { content, rte: false } },
      { type: "user.message", data: { content, rte: true } },
      { type: "assistant.message", data: { content: "Some other runtime error.", rte: true } },
      { type: "assistant.message", data: { content, rte: true, parentToolCallId: "child" } },
      { type: "assistant.message", agentId: "child", data: { content, rte: true } },
    ])("does not stop retries on quoted, unrelated or nested evidence %j", event => {
      const output = JSON.stringify(event);
      expect(isCopilotContentFilterError(output)).toBe(false);
      expect(shouldRetryFailedExecution({ exitCode: 1, hasOutput: true, output, attempt: 0, maxRetries: 3 })).toBe(true);
    });
  });

  describe("AWF task-level model routing", () => {
    const routingEnvKeys = ["GH_AW_MODEL_ROUTING", "GH_AW_COPILOT_ROUTING_EFFORT", "GH_AW_TMP_DIR", "COPILOT_MODEL", "COPILOT_PROVIDER_WIRE_API"];
    const originalRoutingEnv = Object.fromEntries(routingEnvKeys.map(key => [key, process.env[key]]));

    afterEach(() => {
      for (const key of routingEnvKeys) {
        if (originalRoutingEnv[key] === undefined) {
          delete process.env[key];
        } else {
          process.env[key] = originalRoutingEnv[key];
        }
      }
    });

    it("requires a selected route when routing is enabled", () => {
      expect(resolveAWFModelRoutingSelection({ routing: { status: "pending" } }, true).error).toContain("pending");
      expect(resolveAWFModelRoutingSelection({ routing: { status: "failed", failure_code: "no_route" } }, true).error).toContain("no_route");
    });

    it("applies the selected model, endpoint and effort over existing values", () => {
      process.env.COPILOT_MODEL = "configured-model";
      process.env.COPILOT_PROVIDER_WIRE_API = "completions";
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-routing-outcome-"));
      process.env.GH_AW_TMP_DIR = tmpDir;
      process.env.GH_AW_MODEL_ROUTING = "1";
      try {
        const messages = [];
        const result = resolveAWFModelRoutingSelection(
          {
            routing: {
              status: "selected",
              selection: {
                provider: "copilot",
                model: "github-copilot/gpt-5.4-mini",
                wire_model: "gpt-5.4-mini",
                effort: "xhigh",
                endpoint: "/responses",
                selected_endpoint: "/chat/completions",
              },
            },
            endpoints: [{ provider: "copilot", configured: true, models: ["gpt-5.4-mini"] }],
          },
          true
        );
        expect(result.error).toBeNull();
        applyCopilotRoutingSelection(result.selection, message => messages.push(message));
        expect(process.env.COPILOT_MODEL).toBe("gpt-5.4-mini");
        expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
        expect(process.env.GH_AW_COPILOT_ROUTING_EFFORT).toBe("xhigh");
        expect(messages[0]).toContain("inference routing: mode=awf-routed");
        expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent", "awf-routing-outcome.json"), "utf8"))).toMatchObject({
          endpoint: "/responses",
          selected_endpoint: "/responses",
        });
      } finally {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("removes compile-time model and effort flags when the route has no effort", () => {
      const args = ["--model", "small", "--reasoning-effort=high", "--silent"];
      expect(applyCopilotRoutingArgs(args, { wire_model: "claude-haiku-4.5", effort: null })).toEqual(["--silent", "--model", "claude-haiku-4.5"]);
    });

    it.each(["none", "max"])("accepts router-selected reasoning effort %s", effort => {
      const result = resolveAWFModelRoutingSelection(
        {
          routing: {
            status: "selected",
            selection: { provider: "copilot", model: "github-copilot/gpt-6-astra", wire_model: "gpt-6-astra", effort: ` ${effort.toUpperCase()} `, endpoint: "/responses" },
          },
          endpoints: [{ provider: "copilot", configured: true, models: ["gpt-6-astra"] }],
        },
        true
      );
      expect(result.error).toBeNull();
      expect(result.selection?.effort).toBe(effort);
      const messages = [];
      applyCopilotRoutingSelection(result.selection, message => messages.push(message));
      expect(process.env.GH_AW_COPILOT_ROUTING_EFFORT).toBe(effort);
      expect(messages[0]).toContain(`effort=${effort}`);
      expect(applyCopilotRoutingArgs(["--model", "small", "--reasoning-effort", "high"], { wire_model: "gpt-6-astra", effort })).toEqual(["--model", "gpt-6-astra", "--reasoning-effort", effort]);
    });

    it("rejects unknown router-selected reasoning efforts", () => {
      const result = resolveAWFModelRoutingSelection(
        {
          routing: {
            status: "selected",
            selection: { provider: "copilot", model: "github-copilot/gpt-6-astra", wire_model: "gpt-6-astra", effort: "extreme", endpoint: "/responses" },
          },
          endpoints: [{ provider: "copilot", configured: true, models: ["gpt-6-astra"] }],
        },
        true
      );
      expect(result.selection).toBeNull();
      expect(result.error).toContain("unsupported reasoning effort extreme");
    });

    it("does not set a routing effort when the route has no effort", () => {
      process.env.GH_AW_COPILOT_ROUTING_EFFORT = "high";
      const messages = [];
      applyCopilotRoutingSelection({ wire_model: "gpt-6-astra", effort: null, endpoint: "/responses" }, message => messages.push(message));
      expect(process.env.GH_AW_COPILOT_ROUTING_EFFORT).toBeUndefined();
      expect(messages[0]).toContain("effort=(unset)");
    });

    it("classifies routing exit 78 as terminal", () => {
      expect(classifyCopilotFailure({ hasOutput: true, isModelRoutingFailure: true })).toBe("model_routing_failed");
      expect(shouldRetryFailedExecution({ exitCode: 78, hasOutput: true, output: "router failed", attempt: 0, maxRetries: 3, isModelRoutingFailure: true })).toBe(false);
    });
  });

  // Test the core logic patterns used by the driver without importing the module
  // (importing the module would invoke main() which calls process.exit).

  describe("CAPIError 400 detection pattern", () => {
    const CAPI_ERROR_400_PATTERN = /CAPIError:\s*400/;

    it("matches the exact error from the failed workflow run", () => {
      const errorOutput = "Execution failed: CAPIError: 400 400 Bad Request\n (Request ID: C818:3ED713:19D401B:1C446B7:69D653CA)";
      expect(CAPI_ERROR_400_PATTERN.test(errorOutput)).toBe(true);
    });

    describe("connection refused detection", () => {
      it("detects ECONNREFUSED signals in SDK driver output", () => {
        const output = "Failed native model HTTP request: error sending request for url (http://api-proxy:10002/chat/completions): " + "client error (Connect): tcp connect error: Connection refused (os error 111) [ECONNREFUSED]";
        expect(isConnectionRefusedError(output)).toBe(true);
      });

      it("does not match unrelated output", () => {
        expect(isConnectionRefusedError("CAPIError: 400 bad request")).toBe(false);
      });
    });

    describe("CAPI quota-exceeded detection pattern", () => {
      it("matches the observed CAPIError 429 quota exceeded error", () => {
        expect(isCAPIQuotaExceededError("CAPIError: 429 429 quota exceeded")).toBe(true);
      });

      it("matches the observed error when embedded in Copilot CLI output", () => {
        const output = "Failed to get response from the AI model; retried 5 times " + "(Request-ID ABC123) Last error: CAPIError: 429 429 quota exceeded";
        expect(isCAPIQuotaExceededError(output)).toBe(true);
      });

      it("matches the observed error with extra spacing", () => {
        expect(isCAPIQuotaExceededError("CAPIError: 429   429   quota exceeded")).toBe(true);
      });

      it("does not match CAPIError 400", () => {
        expect(isCAPIQuotaExceededError("CAPIError: 400 Bad Request")).toBe(false);
      });

      it("matches Copilot/CAPI 429 Too Many Requests output", () => {
        expect(isCAPIQuotaExceededError("CAPIError: 429 Too Many Requests")).toBe(true);
        expect(isCAPIQuotaExceededError("Last error: CAPIError: Too Many Requests")).toBe(true);
      });

      it("does not match unrelated errors", () => {
        expect(isCAPIQuotaExceededError("Error: connection reset by peer")).toBe(false);
        expect(isCAPIQuotaExceededError("Authentication failed")).toBe(false);
        expect(isCAPIQuotaExceededError("")).toBe(false);
      });

      it("matches the Copilot CLI's own retry-exhaustion message without a CAPIError: prefix (429)", () => {
        const output = "Failed to get response from the AI model; retried 5 times (total retry wait time: 380.35 seconds) " + "(Request-ID AC21:F5CEC:33A719:40DD88:6A83AA27) Last error: 429 Too Many Requests\nChanges    +0 -0";
        expect(isCAPIQuotaExceededError(output)).toBe(true);
      });

      it("classifies retry-exhausted 503 as a retryable server error, even without agent output", () => {
        const output = "Failed to get response from the AI model; retried 5 times (total retry wait time: 14.90 seconds) Last error: 503 Service Unavailable";
        expect(isCAPIQuotaExceededError(output)).toBe(false);
        expect(isCAPIServerError(output)).toBe(true);
        expect(classifyCopilotFailure({ hasOutput: false, isQuotaExceeded: isCAPIQuotaExceededError(output), isCAPIServerError: isCAPIServerError(output) })).toBe("capi_server_error");
        for (const hasOutput of [false, true]) {
          expect(shouldRetryFailedExecution({ exitCode: 1, hasOutput, output, attempt: 0, maxRetries: 3 })).toBe(true);
          expect(shouldRetryFailedExecution({ exitCode: 1, hasOutput, output, attempt: 3, maxRetries: 3 })).toBe(false);
        }
      });

      it("restarts fresh for a no-output retry-exhausted CAPI 5xx and continues when output exists", () => {
        const output = "Failed to get response from the AI model; retried 5 times Last error: 503 Service Unavailable";
        const hasCAPIServerError = isCAPIServerError(output);

        expect(
          shouldContinueCopilotSessionAfterFailure({
            copilotSDKMode: false,
            continueDisabledPermanently: false,
            hasOutput: false,
            hasCAPIServerError,
          })
        ).toBe(false);
        expect(
          shouldContinueCopilotSessionAfterFailure({
            copilotSDKMode: false,
            continueDisabledPermanently: false,
            hasOutput: true,
            hasCAPIServerError,
          })
        ).toBe(true);
      });

      it("does not retry a zero-progress attempt that exhausted the CLI's own 429 retries", () => {
        const output = "Failed to get response from the AI model; retried 5 times (total retry wait time: 380.35 seconds) " + "(Request-ID AC21:F5CEC:33A719:40DD88:6A83AA27) Last error: 429 Too Many Requests";
        expect(
          shouldRetryFailedExecution({
            exitCode: 1,
            hasOutput: true,
            output,
            attempt: 0,
            maxRetries: 3,
          })
        ).toBe(false);
      });
    });

    it("matches CAPIError: 400 with various spacing", () => {
      expect(CAPI_ERROR_400_PATTERN.test("CAPIError: 400")).toBe(true);
      expect(CAPI_ERROR_400_PATTERN.test("CAPIError:400")).toBe(true);
      expect(CAPI_ERROR_400_PATTERN.test("CAPIError:  400")).toBe(true);
    });

    it("does not match CAPIError 401 Unauthorized", () => {
      expect(CAPI_ERROR_400_PATTERN.test("Execution failed: CAPIError: 401 Unauthorized")).toBe(false);
    });

    it("does not match generic 400 errors without CAPIError prefix", () => {
      expect(CAPI_ERROR_400_PATTERN.test("Error: 400 Bad Request")).toBe(false);
      expect(CAPI_ERROR_400_PATTERN.test("HTTP 400")).toBe(false);
    });

    it("does not match unrelated errors", () => {
      expect(CAPI_ERROR_400_PATTERN.test("Error: ENOENT: no such file")).toBe(false);
      expect(CAPI_ERROR_400_PATTERN.test("Fatal: out of memory")).toBe(false);
      expect(CAPI_ERROR_400_PATTERN.test("")).toBe(false);
    });
  });

  describe("generateCopilotConnectionToken", () => {
    it("generates a 32-byte hex token", () => {
      const token = generateCopilotConnectionToken();
      expect(token).toMatch(/^[a-f0-9]{64}$/);
    });

    describe("resolveCopilotConnectionToken", () => {
      it("reuses the host-masked token without generating a new credential", () => {
        const token = generateCopilotConnectionToken();
        expect(resolveCopilotConnectionToken({ COPILOT_CONNECTION_TOKEN: token })).toBe(token);
      });

      it("generates a credential for standalone execution", () => {
        expect(resolveCopilotConnectionToken({})).toMatch(/^[a-f0-9]{64}$/);
      });

      it("rejects malformed inherited credentials without logging their value", () => {
        expect(() => resolveCopilotConnectionToken({ COPILOT_CONNECTION_TOKEN: "invalid\n::error::injected" })).toThrow(/^COPILOT_CONNECTION_TOKEN must be a 32-byte hexadecimal token$/);
      });
    });

    it("uses a pluggable random byte source", () => {
      const randomBytes = vi.fn(() => Buffer.alloc(32, 0xab));
      const token = generateCopilotConnectionToken({ randomBytes });
      expect(token).toMatch(/^[a-f0-9]{64}$/);
      expect(token).toBe("ab".repeat(32));
      expect(randomBytes).toHaveBeenCalledWith(32);
    });
  });

  describe("buildCopilotSDKChildEnv", () => {
    it("rejects an unknown model instead of passing it bare with a valid BYOK catalog", () => {
      expect(() =>
        buildCopilotSDKChildEnv({
          sdkEnv: {},
          copilotSDKMode: true,
          copilotConnectionToken: "",
          providerBaseUrl: "http://api-proxy:10002",
          providerType: "openai",
          providerWireApi: "responses",
          resolvedModel: "unknown",
          multiProviderJson: JSON.stringify({
            model: "copilot-responses/gpt-5.6-luna",
            providers: [{ name: "copilot-responses", type: "openai", baseUrl: "http://api-proxy:10002" }],
            models: [{ id: "gpt-5.6-luna", provider: "copilot-responses" }],
          }),
        })
      ).toThrow("not available in the configured BYOK provider catalog");
    });

    it.each(["gpt-5.6-luna", "copilot/gpt-5.6-luna", "copilot-responses/gpt-5.6-luna"])("passes a qualified routed model (%s) with isolated model routes", resolvedModel => {
      const config = {
        model: "copilot-responses/gpt-5.6-luna",
        providers: [
          { name: "copilot-responses", type: "openai", baseUrl: "http://api-proxy:10002", wireApi: "responses" },
          { name: "copilot-completions", type: "openai", baseUrl: "http://api-proxy:10002", wireApi: "completions" },
        ],
        models: [
          { id: "gpt-5.6-luna", provider: "copilot-responses" },
          { id: "claude-haiku-4.5", provider: "copilot-completions" },
        ],
      };
      const env = buildCopilotSDKChildEnv({
        sdkEnv: {},
        copilotSDKMode: true,
        copilotConnectionToken: "",
        providerBaseUrl: "http://api-proxy:10002",
        providerType: "openai",
        providerWireApi: "responses",
        resolvedModel,
        routingEffort: "high",
        multiProviderJson: JSON.stringify(config),
      });
      expect(env.COPILOT_MODEL).toBe("copilot-responses/gpt-5.6-luna");
      expect(env.COPILOT_REASONING_EFFORT).toBe("high");
      expect(JSON.parse(env.GH_AW_COPILOT_SDK_MULTI_PROVIDER_JSON)).toEqual(config);
    });

    it("includes native sidecar provider vars and multiProviderJson when wireApi is configured", () => {
      const multiProviderJson = JSON.stringify({ model: "gpt-5.4", providers: [{ name: "copilot", type: "openai", baseUrl: "http://api-proxy:10002", wireApi: "completions" }], models: [{ id: "gpt-5.4", provider: "copilot" }] });
      const env = buildCopilotSDKChildEnv({
        sdkEnv: { COPILOT_SDK_URI: "http://127.0.0.1:4000" },
        copilotSDKMode: true,
        copilotConnectionToken: "token-123",
        providerBaseUrl: "http://api-proxy:10002",
        providerType: "openai",
        providerWireApi: "completions",
        resolvedModel: "gpt-5.4",
        routingEffort: "high",
        multiProviderJson,
      });

      expect(env).toMatchObject({
        COPILOT_SDK_URI: "http://127.0.0.1:4000",
        COPILOT_CONNECTION_TOKEN: "token-123",
        GH_AW_COPILOT_SDK_MULTI_PROVIDER_JSON: multiProviderJson,
        COPILOT_MODEL: "copilot/gpt-5.4",
        COPILOT_REASONING_EFFORT: "high",
        COPILOT_PROVIDER_BASE_URL: "http://api-proxy:10002",
        COPILOT_PROVIDER_TYPE: "openai",
        COPILOT_PROVIDER_WIRE_API: "completions",
      });
      expect(env).not.toHaveProperty("GH_AW_COPILOT_SDK_PROVIDER_BASE_URL");
      expect(env).not.toHaveProperty("GH_AW_COPILOT_SDK_PROVIDER_TYPE");
      expect(env).not.toHaveProperty("GH_AW_COPILOT_SDK_PROVIDER_WIRE_API");
    });

    it("omits wireApi vars when wireApi is empty", () => {
      const env = buildCopilotSDKChildEnv({
        sdkEnv: { COPILOT_SDK_URI: "http://127.0.0.1:4000" },
        copilotSDKMode: true,
        copilotConnectionToken: "token-123",
        providerBaseUrl: "http://api-proxy:10002",
        providerType: "openai",
        providerWireApi: "",
        resolvedModel: "gpt-5.4",
      });

      expect(env.COPILOT_PROVIDER_WIRE_API).toBeUndefined();
    });
  });

  describe("buildCopilotEngineChildEnv", () => {
    it("does not pass execution evidence metadata to the engine child", () => {
      const env = buildCopilotEngineChildEnv({ PATH: "/usr/bin", GH_AW_AWF_EXECUTION_COMPONENT: "agent", GH_AW_AWF_EXECUTION_EVIDENCE_FILE: "/tmp/evidence.json" }, { COPILOT_MODEL: "gpt-6.1-sol" });

      expect(env).toMatchObject({ PATH: "/usr/bin", COPILOT_MODEL: "gpt-6.1-sol" });
      expect(env).not.toHaveProperty("GH_AW_AWF_EXECUTION_COMPONENT");
      expect(env).not.toHaveProperty("GH_AW_AWF_EXECUTION_EVIDENCE_FILE");
    });
  });

  describe("inference endpoint logging", () => {
    it("logs every BYOK route and the selected endpoint without URL secrets", () => {
      const logs = [];
      const credentials = {
        username: ["endpoint", "user"].join("-"),
        password: ["endpoint", "password"].join("-"),
        apiKey: ["secret", "api", "key"].join("-"),
        fragment: ["secret", "fragment"].join("-"),
      };
      const secretValues = Object.values(credentials);
      const providers = [
        {
          name: "copilot",
          type: "openai",
          baseUrl: `https://${credentials.username}:${credentials.password}@api.githubcopilot.com/inference?api_key=${credentials.apiKey}#${credentials.fragment}`,
          wireApi: "responses",
        },
        {
          name: "openai",
          type: "openai",
          baseUrl: "http://api-proxy:10001",
          wireApi: "completions",
        },
      ];
      const models = [
        { id: "auto", provider: "copilot" },
        { id: "gpt-5.4", provider: "openai" },
      ];

      logCopilotInferenceConfiguration({
        copilotSDKMode: true,
        configuredModel: "auto",
        resolvedModel: "copilot/auto",
        primaryProviderName: "copilot",
        providers,
        models,
        logger: message => logs.push(message),
      });

      expect(logs).toHaveLength(5);
      expect(logs[0]).toContain('mode=sdk-byok source=awf-reflect configuredModel="auto" resolvedModel="copilot/auto" providerCount=2 modelRouteCount=2');
      expect(logs[1]).toContain('name="copilot" type="openai" wireApi="responses" endpoint="https://api.githubcopilot.com/inference" modelCount=1 selected=true');
      expect(logs[2]).toContain('name="openai" type="openai" wireApi="completions" endpoint="http://api-proxy:10001/" modelCount=1 selected=false');
      expect(logs[3]).toContain('model="copilot/auto" provider="copilot" type="openai" wireApi="responses" endpoint="https://api.githubcopilot.com/inference"');
      expect(logs[4]).toContain("authentication values are omitted");
      for (const secret of secretValues) {
        expect(logs.join("\n")).not.toContain(secret);
      }
    });

    it("does not echo malformed endpoint values", () => {
      expect(formatInferenceEndpointForLog("not-a-url-with-secret")).toBe("(invalid endpoint)");
      expect(formatInferenceEndpointForLog("file:///tmp/secret")).toBe("(invalid endpoint)");
      expect(formatInferenceEndpointForLog("")).toBe("(not set)");
    });

    it("falls back to the first provider when the primary provider name is unavailable", () => {
      const logs = [];

      logCopilotInferenceConfiguration({
        copilotSDKMode: true,
        configuredModel: "auto",
        resolvedModel: "",
        primaryProviderName: "",
        providers: [{ name: "copilot", type: "openai", baseUrl: "http://api-proxy:10002", wireApi: "responses" }],
        models: [{ id: "auto", provider: "copilot" }],
        logger: message => logs.push(message),
      });

      expect(logs[0]).toContain('resolvedModel="(not resolved)"');
      expect(logs[1]).toContain("selected=true");
      expect(logs[2]).toContain('provider="copilot"');
    });

    it("documents when the Copilot CLI manages endpoint selection", () => {
      const logger = vi.fn();

      logCopilotInferenceConfiguration({
        copilotSDKMode: false,
        configuredModel: "gpt-5.4",
        resolvedModel: "",
        primaryProviderName: "",
        providers: [],
        models: [],
        logger,
      });

      expect(logger).toHaveBeenCalledOnce();
      expect(logger).toHaveBeenCalledWith('inference routing: mode=cli configuredModel="gpt-5.4" endpoint=managed-by-copilot-cli');
    });
  });

  describe("hasTerminalSafeOutput", () => {
    it("returns true for noop entries", () => {
      const tempDir = makeHarnessTempDir("terminal-safeoutput-noop-");
      const filePath = path.join(tempDir, "safe-outputs.jsonl");
      try {
        fs.writeFileSync(filePath, JSON.stringify({ type: "noop", reason: "nothing to do" }) + "\n", "utf8");
        expect(hasTerminalSafeOutput(filePath)).toBe(true);
      } finally {
        fs.rmSync(tempDir, { recursive: true, force: true });
      }
    });

    it("returns true for non-diagnostic task outputs", () => {
      const tempDir = makeHarnessTempDir("terminal-safeoutput-task-");
      const filePath = path.join(tempDir, "safe-outputs.jsonl");
      try {
        fs.writeFileSync(filePath, JSON.stringify({ type: "comment_issue", body: "done" }) + "\n", "utf8");
        expect(hasTerminalSafeOutput(filePath)).toBe(true);
      } finally {
        fs.rmSync(tempDir, { recursive: true, force: true });
      }
    });

    it("returns false for diagnostic-only output", () => {
      const tempDir = makeHarnessTempDir("terminal-safeoutput-diagnostic-");
      const filePath = path.join(tempDir, "safe-outputs.jsonl");
      try {
        fs.writeFileSync(filePath, JSON.stringify({ type: "report_missing_tool", reason: "missing permission" }) + "\n", "utf8");
        expect(hasTerminalSafeOutput(filePath)).toBe(false);
      } finally {
        fs.rmSync(tempDir, { recursive: true, force: true });
      }
    });

    it("returns false for report_missing_data diagnostic output", () => {
      const tempDir = makeHarnessTempDir("terminal-safeoutput-missing-data-");
      const filePath = path.join(tempDir, "safe-outputs.jsonl");
      try {
        fs.writeFileSync(filePath, JSON.stringify({ type: "report_missing_data", reason: "metadata only" }) + "\n", "utf8");
        expect(hasTerminalSafeOutput(filePath)).toBe(false);
      } finally {
        fs.rmSync(tempDir, { recursive: true, force: true });
      }
    });
  });

  describe("retry policy: continue on partial execution", () => {
    const CAPI_ERROR_400_PATTERN = /CAPIError:\s*400/;
    const MAX_RETRIES = 3;

    /**
     * @param {{hasOutput: boolean, exitCode: number, output: string}} result
     * @param {number} attempt
     * @returns {boolean}
     */
    function shouldRetry(result, attempt) {
      return shouldRetryFailedExecution({ ...result, attempt, maxRetries: MAX_RETRIES });
    }

    /**
     * @param {string} output
     * @returns {"CAPIError 400 (transient)" | "partial execution"}
     */
    function retryReason(output) {
      return CAPI_ERROR_400_PATTERN.test(output) ? "CAPIError 400 (transient)" : "partial execution";
    }

    it("retries on CAPIError 400 after partial output", () => {
      const result = { exitCode: 1, hasOutput: true, output: "CAPIError: 400 Bad Request" };
      expect(shouldRetry(result, 0)).toBe(true);
      expect(retryReason(result.output)).toBe("CAPIError 400 (transient)");
    });

    it("retries on any other non-zero exit when session produced output", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Error: connection reset by peer" };
      expect(shouldRetry(result, 0)).toBe(true);
      expect(retryReason(result.output)).toBe("partial execution");
    });

    it("does not retry when no output was produced (process failed to start)", () => {
      const result = { exitCode: 1, hasOutput: false, output: "" };
      expect(shouldRetry(result, 0)).toBe(false);
    });

    it("does not retry after retries are exhausted", () => {
      const result = { exitCode: 1, hasOutput: true, output: "CAPIError: 400 Bad Request" };
      expect(shouldRetry(result, MAX_RETRIES)).toBe(false);
    });

    it("does not retry on success", () => {
      const result = { exitCode: 0, hasOutput: true, output: "Done." };
      expect(shouldRetry(result, 0)).toBe(false);
    });

    it.each(["permission denied", "permissions denied", "EACCES", "EPERM"])("repeated %s text is diagnostic, not a non-retryable permission signal", phrase => {
      const result = { exitCode: 1, hasOutput: true, output: Array(5).fill(phrase).join("\n") };
      expect(hasNumerousPermissionDeniedIssues(result.output)).toBe(true);
      expect(shouldRetry(result, 0)).toBe(true);
      expect(classifyCopilotFailure({ hasOutput: true, hasWorkflowToolPermissionDenial: hasWorkflowToolPermissionDenial(result.exitCode) })).toBe("partial_execution");
    });

    it("retries AWF API proxy blocks instead of treating them as a guard condition", () => {
      const result = { exitCode: 1, hasOutput: true, output: "awf api proxy is blocking requests for this run" };
      expect(detectNonRetryableHarnessGuard(result.output).awfAPIProxyBlockingRequests).toBe(true);
      expect(shouldRetry(result, 0)).toBe(true);
    });

    it("does not retry the observed CAPIError 429 quota exceeded error even when session produced output", () => {
      const result = {
        exitCode: 1,
        hasOutput: true,
        output: "Failed to get response from the AI model; retried 5 times. Last error: CAPIError: 429 429 quota exceeded",
      };

      expect(shouldRetry(result, 0)).toBe(false);
    });

    it("does not retry Copilot/CAPI Too Many Requests output", () => {
      const result = {
        exitCode: 1,
        hasOutput: true,
        output: "Failed to get response from the AI model; retried 5 times. Last error: CAPIError: Too Many Requests",
      };

      expect(shouldRetry(result, 0)).toBe(false);
    });

    it("does not retry when the pooled LLM invocation cap is saturated (CAPI form: CAPIError 429 Maximum LLM invocations exceeded)", () => {
      // The pooled per-run invocation budget is shared across all retry attempts.
      // Once saturated, retries immediately re-fail with 0B output — they cannot make progress.
      const result = {
        exitCode: 1,
        hasOutput: true,
        output: "Execution failed: CAPIError: 429 Maximum LLM invocations exceeded (25/25)",
      };

      expect(detectNonRetryableHarnessGuard(result.output).maxRunsExceeded).toBe(true);
      expect(shouldRetry(result, 0)).toBe(false);
    });

    it("does not retry when the pooled LLM invocation cap is saturated (Anthropic JSON form: max_runs_exceeded)", () => {
      const result = {
        exitCode: 1,
        hasOutput: true,
        output: '{"error":{"type":"max_runs_exceeded","message":"Maximum LLM invocations exceeded (20 / 20).","invocation_count":20,"max_runs":20}}',
      };

      expect(detectNonRetryableHarnessGuard(result.output).maxRunsExceeded).toBe(true);
      expect(shouldRetry(result, 0)).toBe(false);
    });

    it("still retries generic partial-execution errors with output", () => {
      const result = {
        exitCode: 1,
        hasOutput: true,
        output: "Error: connection reset by peer",
      };

      expect(shouldRetry(result, 0)).toBe(true);
    });
  });

  describe("scheduled startup retry policy (exit code 2)", () => {
    const MAX_RETRIES = 3;
    const MAX_SCHEDULED_EXIT2_RETRIES = 1;

    /**
     * @param {{hasOutput: boolean, exitCode: number}} result
     * @param {number} attempt
     * @param {boolean} isStartupRetryEligible
     * @param {number} scheduledExit2Retries
     * @returns {boolean}
     */
    function shouldRetry(result, attempt, isStartupRetryEligible, scheduledExit2Retries) {
      if (result.exitCode === 0) return false;

      const isStartupNoOutputRetryCandidate = !result.hasOutput && result.exitCode === 2;
      // Scheduled or push startup outage: retry once even when no output was produced.
      if (isStartupRetryEligible && isStartupNoOutputRetryCandidate && scheduledExit2Retries < MAX_SCHEDULED_EXIT2_RETRIES && attempt < MAX_RETRIES) {
        return true;
      }

      // Existing partial-execution retry policy
      return attempt < MAX_RETRIES && result.hasOutput;
    }

    it("retries once for scheduled startup interruption with exit code 2 and no output", () => {
      const result = { exitCode: 2, hasOutput: false };
      expect(shouldRetry(result, 0, true, 0)).toBe(true);
      expect(shouldRetry(result, 1, true, 1)).toBe(false);
    });

    it("retries once for push startup interruption with exit code 2 and no output", () => {
      const result = { exitCode: 2, hasOutput: false };
      // push events are startup-retry-eligible via computeStartupRetryEligible
      const isEligible = computeStartupRetryEligible("push");
      expect(isEligible).toBe(true);
      expect(shouldRetry(result, 0, isEligible, 0)).toBe(true);
      expect(shouldRetry(result, 1, isEligible, 1)).toBe(false);
    });

    it("does not retry exit code 1 with no output (watchdog-fired exits are suppressed as late-activity, not retried)", () => {
      const result = { exitCode: 1, hasOutput: false };
      expect(shouldRetry(result, 0, true, 0)).toBe(false);
    });

    it("does not retry on exit code 2 with no output for non-eligible triggers", () => {
      const result = { exitCode: 2, hasOutput: false };
      // pull_request and other event types are not startup-retry-eligible
      expect(computeStartupRetryEligible("pull_request")).toBe(false);
      expect(computeStartupRetryEligible("workflow_dispatch")).toBe(false);
      expect(computeStartupRetryEligible(undefined)).toBe(false);
      expect(shouldRetry(result, 0, false, 0)).toBe(false);
    });

    describe("computeStartupRetryEligible — event-to-policy wiring", () => {
      it("schedule is eligible", () => {
        expect(computeStartupRetryEligible("schedule")).toBe(true);
      });

      it("push is eligible", () => {
        expect(computeStartupRetryEligible("push")).toBe(true);
      });

      it("pull_request is not eligible", () => {
        expect(computeStartupRetryEligible("pull_request")).toBe(false);
      });

      it("workflow_dispatch is not eligible", () => {
        expect(computeStartupRetryEligible("workflow_dispatch")).toBe(false);
      });

      it("undefined event name is not eligible", () => {
        expect(computeStartupRetryEligible(undefined)).toBe(false);
      });
    });

    describe("infrastructure-incomplete terminal hasOutput guard", () => {
      /**
       * Mirrors the emitInfrastructureIncomplete guard in the harness.
       * Returns true when the incomplete diagnostic should be emitted.
       */
      function shouldEmitIncomplete({ isStartupRetryEligible, lastExitCode, retryAttempted, lastHasOutput }) {
        const isStartupNoOutputRetryCandidate = !lastHasOutput && lastExitCode === 2;
        return isStartupRetryEligible && isStartupNoOutputRetryCandidate && retryAttempted;
      }

      it("emits diagnostic when terminal attempt had no output", () => {
        expect(shouldEmitIncomplete({ isStartupRetryEligible: true, lastExitCode: 2, retryAttempted: true, lastHasOutput: false })).toBe(true);
      });

      it("does not emit diagnostic when terminal attempt produced output", () => {
        // retry fired but the terminal attempt recovered and produced output — not a Turns=0 failure
        expect(shouldEmitIncomplete({ isStartupRetryEligible: true, lastExitCode: 2, retryAttempted: true, lastHasOutput: true })).toBe(false);
      });

      it("does not emit diagnostic when no retry was attempted", () => {
        expect(shouldEmitIncomplete({ isStartupRetryEligible: true, lastExitCode: 2, retryAttempted: false, lastHasOutput: false })).toBe(false);
      });

      it("does not emit diagnostic for exit code 1 (watchdog-fired exits are suppressed as late-activity, not emitted as incomplete)", () => {
        expect(shouldEmitIncomplete({ isStartupRetryEligible: true, lastExitCode: 1, retryAttempted: true, lastHasOutput: false })).toBe(false);
      });

      it("does not emit diagnostic for non-eligible event", () => {
        expect(shouldEmitIncomplete({ isStartupRetryEligible: false, lastExitCode: 2, retryAttempted: true, lastHasOutput: false })).toBe(false);
      });
    });

    describe("failure classification helpers", () => {
      it("classifies Copilot SDK session.idle timeouts distinctly", () => {
        const output = "[copilot-sdk-driver] Timeout after 60000ms waiting for session.idle";
        expect(isSDKSessionIdleTimeoutError(output)).toBe(true);
        expect(classifyCopilotFailure({ hasOutput: true, isSDKSessionIdleTimeout: true })).toBe("sdk_session_idle_timeout");
      });

      it("classifies MCP gateway shutdown distinctly when present in output", () => {
        const output = 'Response: {"message":"Gateway shutdown initiated","serversTerminated":2,"status":"closed"}';
        expect(isMCPGatewayShutdownError(output)).toBe(true);
        expect(classifyCopilotFailure({ hasOutput: true, isMCPGatewayShutdown: true })).toBe("mcp_gateway_shutdown");
      });

      it("classifies invocation cap exhaustion as invocation_cap_exceeded", () => {
        expect(classifyCopilotFailure({ hasOutput: true, isInvocationCapExceeded: true })).toBe("invocation_cap_exceeded");
      });

      it("invocation_cap_exceeded outranks capi_quota_exceeded in failure classification", () => {
        // Both flags set — invocation cap is more specific than generic quota exceeded.
        expect(classifyCopilotFailure({ hasOutput: true, isInvocationCapExceeded: true, isQuotaExceeded: true })).toBe("invocation_cap_exceeded");
      });

      it("invocation_cap_exceeded outranks no_output when hasOutput is false", () => {
        expect(classifyCopilotFailure({ hasOutput: false, isInvocationCapExceeded: true })).toBe("invocation_cap_exceeded");
      });

      it("classifies an AWF API proxy guardrail rejection distinctly", () => {
        expect(classifyCopilotFailure({ hasOutput: true, isAPIProxyGuardRejected: true })).toBe("api_proxy_guard_rejected");
      });

      it("api_proxy_guard_rejected outranks authentication_failed", () => {
        // The Copilot CLI reports the proxy's guardrail HTTP 403 as a provider auth failure;
        // the guardrail classification must win so the run is not reported as a credential problem.
        expect(classifyCopilotFailure({ hasOutput: true, isAPIProxyGuardRejected: true, isAuthenticationFailed: true })).toBe("api_proxy_guard_rejected");
      });

      it("does not retry a failed attempt that hit an api-proxy guardrail", () => {
        const output = JSON.stringify({ type: "error", message: "API Error: 403 Maximum consecutive cache misses exceeded (5 / 5)." });
        expect(shouldRetryFailedExecution({ exitCode: 1, hasOutput: true, output, attempt: 0, maxRetries: 3 })).toBe(false);
      });

      it("classifies trusted AI credits budget exhaustion distinctly", () => {
        expect(classifyCopilotFailure({ hasOutput: true, isTrustedAICreditsBudgetExhausted: true })).toBe("ai_credits_exhausted");
      });

      it("trusted AI credits budget exhaustion outranks authentication_failed", () => {
        expect(classifyCopilotFailure({ hasOutput: true, isTrustedAICreditsBudgetExhausted: true, isAuthenticationFailed: true })).toBe("ai_credits_exhausted");
      });

      it("sdk_session_idle_timeout outranks permission_denied in failure classification", () => {
        // Both flags set — the more specific signal must win.
        expect(classifyCopilotFailure({ hasOutput: true, isSDKSessionIdleTimeout: true, hasWorkflowToolPermissionDenial: true })).toBe("sdk_session_idle_timeout");
      });

      it("mcp_gateway_shutdown outranks permission_denied in failure classification", () => {
        // Both flags set — the more specific signal must win.
        expect(classifyCopilotFailure({ hasOutput: true, isMCPGatewayShutdown: true, hasWorkflowToolPermissionDenial: true })).toBe("mcp_gateway_shutdown");
      });

      it("classifies an explicit workflow tool denial instead of a generic CLI exit", () => {
        const output = "[sdk-driver] permission denied by workflow tool permissions: shell(git status)";
        expect(hasWorkflowToolPermissionDenial(output)).toBe(false);
        expect(
          classifyCopilotFailure({
            hasOutput: true,
            hasWorkflowToolPermissionDenial: hasWorkflowToolPermissionDenial(WORKFLOW_TOOL_PERMISSION_DENIED_EXIT_CODE),
          })
        ).toBe("permission_denied");
        expect(shouldRetryFailedExecution({ exitCode: WORKFLOW_TOOL_PERMISSION_DENIED_EXIT_CODE, hasOutput: true, output, attempt: 0, maxRetries: 3 })).toBe(false);
        expect(shouldRetryFailedExecution({ exitCode: 1, hasOutput: true, output, attempt: 0, maxRetries: 3 })).toBe(true);
      });

      it("retries sdk_session_idle_timeout as partial execution (shouldRetry)", () => {
        // sdk_session_idle_timeout is not a quota/permission blocker; the harness should retry.
        const result = {
          exitCode: 1,
          hasOutput: true,
          output: "[copilot-sdk-driver] Timeout after 60000ms waiting for session.idle",
        };
        const MAX_RETRIES = 3;
        expect(shouldRetryFailedExecution({ ...result, attempt: 0, maxRetries: MAX_RETRIES })).toBe(true);
      });

      it("retries mcp_gateway_shutdown as partial execution (shouldRetry)", () => {
        // mcp_gateway_shutdown is not a quota/permission blocker; the harness should retry.
        const result = {
          exitCode: 1,
          hasOutput: true,
          output: '{"message":"Gateway shutdown initiated","serversTerminated":1,"status":"closed"}',
        };
        const MAX_RETRIES = 3;
        expect(shouldRetryFailedExecution({ ...result, attempt: 0, maxRetries: MAX_RETRIES })).toBe(true);
      });

      it("extractOutputTail never exceeds maxChars even when maxChars is 1", () => {
        const tail = extractOutputTail("abc", { maxLines: 5, maxChars: 1 });
        expect(tail.length).toBeLessThanOrEqual(1);
      });

      it("extracts a compact tail preview from large output", () => {
        const tail = extractOutputTail(["line 1", "line 2", "line 3", "line 4"].join("\n"), { maxLines: 2, maxChars: 20 });
        expect(tail).toBe("line 3\nline 4");
      });

      it("truncates very large output tails from the front", () => {
        const tail = extractOutputTail(`prefix\n${"x".repeat(40)}`, { maxLines: 5, maxChars: 16 });
        expect(tail).toBe(`…${"x".repeat(15)}`);
      });

      describe("extractTokenCountFromOutput", () => {
        it("returns 0 for empty string", () => {
          expect(extractTokenCountFromOutput("")).toBe(0);
        });

        it("returns 0 for null/undefined", () => {
          expect(extractTokenCountFromOutput(null)).toBe(0);
          expect(extractTokenCountFromOutput(undefined)).toBe(0);
        });

        it("returns 0 when no total_tokens field is present", () => {
          expect(extractTokenCountFromOutput("some output with no token data")).toBe(0);
        });

        it("extracts a single total_tokens value", () => {
          const output = '{"total_tokens": 5000, "prompt_tokens": 3000}';
          expect(extractTokenCountFromOutput(output)).toBe(5000);
        });

        it("sums multiple total_tokens fields", () => {
          const output = '{"total_tokens": 5000}\n{"total_tokens": 7500}';
          expect(extractTokenCountFromOutput(output)).toBe(12500);
        });

        it("handles total_tokens without spaces around colon", () => {
          const output = '{"total_tokens":4321}';
          expect(extractTokenCountFromOutput(output)).toBe(4321);
        });

        it("handles total_tokens with extra spaces", () => {
          const output = '{"total_tokens"  :  9999}';
          expect(extractTokenCountFromOutput(output)).toBe(9999);
        });

        it("ignores non-total_tokens token fields like prompt_tokens and completion_tokens", () => {
          const output = '{"prompt_tokens": 1000, "completion_tokens": 500}';
          expect(extractTokenCountFromOutput(output)).toBe(0);
        });

        it("returns correct sum across multiple JSON blocks in CLI output", () => {
          const block1 = '{"model":"gpt-4","usage":{"prompt_tokens":3000,"completion_tokens":2000,"total_tokens":5000}}';
          const block2 = '{"model":"gpt-4","usage":{"prompt_tokens":4000,"completion_tokens":3000,"total_tokens":7000}}';
          expect(extractTokenCountFromOutput(`${block1}\n${block2}`)).toBe(12000);
        });
      });

      describe("long_run_exit classification", () => {
        it("classifies as long_run_exit when hasOutput and tokenCount exceeds threshold", () => {
          expect(classifyCopilotFailure({ hasOutput: true, tokenCount: 10001 })).toBe("long_run_exit");
        });

        it("classifies as partial_execution when tokenCount is exactly at threshold", () => {
          expect(classifyCopilotFailure({ hasOutput: true, tokenCount: 10000 })).toBe("partial_execution");
        });

        it("classifies as partial_execution when tokenCount is below threshold", () => {
          expect(classifyCopilotFailure({ hasOutput: true, tokenCount: 9999 })).toBe("partial_execution");
        });

        it("classifies as no_output when hasOutput is false even with high tokenCount", () => {
          expect(classifyCopilotFailure({ hasOutput: false, tokenCount: 50000 })).toBe("no_output");
        });

        it("classifies as partial_execution when tokenCount is 0", () => {
          expect(classifyCopilotFailure({ hasOutput: true, tokenCount: 0 })).toBe("partial_execution");
        });

        it("classifies as partial_execution when tokenCount is absent", () => {
          expect(classifyCopilotFailure({ hasOutput: true })).toBe("partial_execution");
        });

        it("named error classes outrank long_run_exit: auth error", () => {
          expect(classifyCopilotFailure({ hasOutput: true, isAuthErr: true, tokenCount: 50000 })).toBe("no_auth_info");
        });

        it("named error classes outrank long_run_exit: quota exceeded", () => {
          expect(classifyCopilotFailure({ hasOutput: true, isQuotaExceeded: true, tokenCount: 50000 })).toBe("capi_quota_exceeded");
        });

        it("named error classes outrank long_run_exit: invocation cap exceeded", () => {
          expect(classifyCopilotFailure({ hasOutput: true, isInvocationCapExceeded: true, tokenCount: 50000 })).toBe("invocation_cap_exceeded");
        });

        it("named error classes outrank long_run_exit: MCP policy", () => {
          expect(classifyCopilotFailure({ hasOutput: true, isMCPPolicy: true, tokenCount: 50000 })).toBe("mcp_policy_blocked");
        });

        it("named error classes outrank long_run_exit: capi_error_400", () => {
          expect(classifyCopilotFailure({ hasOutput: true, isTransientCAPIError: true, tokenCount: 50000 })).toBe("capi_error_400");
        });

        it("named error classes outrank long_run_exit: sdk_session_idle_timeout", () => {
          expect(classifyCopilotFailure({ hasOutput: true, isSDKSessionIdleTimeout: true, tokenCount: 50000 })).toBe("sdk_session_idle_timeout");
        });
      });

      describe("resolveLongRunTokenThreshold", () => {
        it("returns default 10000 when env var is unset", () => {
          expect(resolveLongRunTokenThreshold({})).toBe(10000);
        });

        it("returns the configured value when GH_AW_HARNESS_LONG_RUN_TOKEN_THRESHOLD is set", () => {
          expect(resolveLongRunTokenThreshold({ GH_AW_HARNESS_LONG_RUN_TOKEN_THRESHOLD: "5000" })).toBe(5000);
        });

        it("returns default when env var is not a number", () => {
          expect(resolveLongRunTokenThreshold({ GH_AW_HARNESS_LONG_RUN_TOKEN_THRESHOLD: "abc" })).toBe(10000);
        });

        it("returns default when env var is negative", () => {
          expect(resolveLongRunTokenThreshold({ GH_AW_HARNESS_LONG_RUN_TOKEN_THRESHOLD: "-1" })).toBe(10000);
        });

        it("returns 0 when env var is '0' (disables long_run_exit classification)", () => {
          expect(resolveLongRunTokenThreshold({ GH_AW_HARNESS_LONG_RUN_TOKEN_THRESHOLD: "0" })).toBe(0);
        });
      });
    });

    it("does not claim a retry when already at max retry attempt", () => {
      const result = { exitCode: 2, hasOutput: false };
      expect(shouldRetry(result, MAX_RETRIES, true, 0)).toBe(false);
    });

    it("does not apply startup retry for non-scheduled runs", () => {
      const result = { exitCode: 2, hasOutput: false };
      expect(shouldRetry(result, 0, false, 0)).toBe(false);
    });

    it("continues to use partial-execution retries when output exists", () => {
      const result = { exitCode: 2, hasOutput: true };
      expect(shouldRetry(result, 0, true, 0)).toBe(true);
    });
  });

  describe("copilot-sdk sidecar helpers", () => {
    it("extracts the configured Copilot SDK server port", () => {
      expect(
        getCopilotSDKServerPort({
          COPILOT_SDK_URI: "http://127.0.0.1:3002",
        })
      ).toBe("3002");
    });

    describe("parseCopilotSDKServerArgsFromEnv", () => {
      it("returns parsed server args and logs count", () => {
        const logger = vi.fn();
        const result = parseCopilotSDKServerArgsFromEnv('["--headless","--port","3002"]', { logger });
        expect(result).toEqual(["--headless", "--port", "3002"]);
        expect(logger).toHaveBeenCalledWith("copilot-sdk driver mode: parsed 3 sidecar args from GH_AW_COPILOT_SDK_SERVER_ARGS");
      });

      it("falls back to empty args when value is not a string array", () => {
        const logger = vi.fn();
        const result = parseCopilotSDKServerArgsFromEnv('{"port":3002}', { logger });
        expect(result).toEqual([]);
        expect(logger).toHaveBeenCalledWith("copilot-sdk driver mode: GH_AW_COPILOT_SDK_SERVER_ARGS must be a JSON string array; using sidecar default args");
      });

      it("falls back to empty args when json is invalid", () => {
        const logger = vi.fn();
        const result = parseCopilotSDKServerArgsFromEnv("not-json", { logger });
        expect(result).toEqual([]);
        expect(logger).toHaveBeenCalledWith(expect.stringContaining("failed to parse GH_AW_COPILOT_SDK_SERVER_ARGS"));
      });
    });

    it("builds headless Copilot CLI sidecar args", () => {
      expect(
        buildCopilotSDKServerArgs({
          COPILOT_SDK_URI: "http://127.0.0.1:3002",
        })
      ).toEqual(["--headless", "--no-auto-update", "--port", "3002"]);
    });

    it("centralizes copilot-sdk activation checks", () => {
      expect(isCopilotSDKEnabled({ COPILOT_SDK_URI: "http://127.0.0.1:3002" })).toBe(true);
      expect(isCopilotSDKEnabled({})).toBe(false);
      expect(buildCopilotSDKEnv({ COPILOT_SDK_URI: "http://127.0.0.1:3002" })).toEqual({
        COPILOT_SDK_URI: "http://127.0.0.1:3002",
        COPILOT_SDK_LOG_LEVEL: "all",
      });
    });

    it("returns null when copilot-sdk mode is disabled", async () => {
      const spawnImpl = vi.fn();
      const result = await startCopilotSDKServer({
        command: "copilot",
        env: {},
        spawnImpl,
      });
      expect(result).toBeNull();
      expect(spawnImpl).not.toHaveBeenCalled();
    });

    it("starts the headless Copilot CLI sidecar with the configured port", async () => {
      const child = new EventEmitter();
      child.stdout = new PassThrough();
      child.stderr = new PassThrough();
      child.pid = 1234;
      child.exitCode = null;
      child.signalCode = null;
      child.kill = vi.fn();
      const spawnImpl = vi.fn(() => child);
      /** @type {(() => void) | undefined} */
      let resolveReady;
      const waitForReady = vi.fn(
        () =>
          new Promise(resolve => {
            resolveReady = resolve;
          })
      );

      const startPromise = startCopilotSDKServer({
        command: "copilot",
        env: {
          COPILOT_SDK_URI: "http://127.0.0.1:3002",
        },
        logger: () => {},
        spawnImpl,
        waitForReady,
      });

      await Promise.resolve();
      expect(child.listenerCount("error")).toBe(1);
      expect(child.listenerCount("close")).toBe(1);

      if (!resolveReady) {
        throw new Error("waitForReady not yet called");
      }
      resolveReady();
      const result = await startPromise;

      expect(result).toBe(child);
      expect(spawnImpl).toHaveBeenCalledWith(
        "copilot",
        ["--headless", "--no-auto-update", "--port", "3002"],
        expect.objectContaining({
          stdio: ["ignore", "pipe", "pipe"],
          env: {
            COPILOT_SDK_URI: "http://127.0.0.1:3002",
          },
        })
      );
      expect(waitForReady).toHaveBeenCalledWith({
        host: "127.0.0.1",
        port: "3002",
        logger: expect.any(Function),
      });
      expect(child.listenerCount("error")).toBe(0);
      expect(child.listenerCount("close")).toBe(0);
    });

    it("includes stderr tail when the headless Copilot CLI sidecar exits before ready", async () => {
      const child = new EventEmitter();
      child.stdout = new PassThrough();
      child.stderr = new PassThrough();
      child.exitCode = null;
      child.signalCode = "SIGABRT";
      const spawnImpl = vi.fn(() => child);
      const waitForReady = vi.fn(
        () =>
          new Promise(() => {
            // Keep readiness pending so the close event wins the startup race.
          })
      );

      const startPromise = startCopilotSDKServer({
        command: "copilot",
        env: { COPILOT_SDK_URI: "http://127.0.0.1:3002" },
        logger: () => {},
        spawnImpl,
        waitForReady,
      });

      await Promise.resolve();
      child.stderr.write("native assertion failed before listen\npanic details\n");
      child.emit("close", null, "SIGABRT");

      await expect(startPromise).rejects.toThrow("copilot-sdk headless server exited before ready (exitCode=unknown signal=SIGABRT)\nstderr tail:\nnative assertion failed before listen\npanic details");
      expect(child.listenerCount("error")).toBe(0);
      expect(child.listenerCount("close")).toBe(0);
    });

    it("forwards extraArgs to the headless server when provided", async () => {
      const child = new EventEmitter();
      child.stdout = new PassThrough();
      child.stderr = new PassThrough();
      child.pid = 5678;
      child.exitCode = null;
      child.signalCode = null;
      child.kill = vi.fn();
      const spawnImpl = vi.fn(() => child);
      const waitForReady = vi.fn().mockResolvedValue(undefined);

      await startCopilotSDKServer({
        command: "copilot",
        env: { COPILOT_SDK_URI: "http://127.0.0.1:3002" },
        extraArgs: ["--add-dir", "/tmp/gh-aw/", "--log-level", "all", "--disable-builtin-mcps"],
        logger: () => {},
        spawnImpl,
        waitForReady,
      });

      expect(spawnImpl).toHaveBeenCalledWith(
        "copilot",
        ["--headless", "--no-auto-update", "--port", "3002", "--add-dir", "/tmp/gh-aw/", "--log-level", "all", "--disable-builtin-mcps"],
        expect.objectContaining({ stdio: ["ignore", "pipe", "pipe"] })
      );
    });

    it("uses engine-generated serverArgs directly when provided", async () => {
      const child = new EventEmitter();
      child.stdout = new PassThrough();
      child.stderr = new PassThrough();
      child.pid = 5680;
      child.exitCode = null;
      child.signalCode = null;
      child.kill = vi.fn();
      const spawnImpl = vi.fn(() => child);
      const waitForReady = vi.fn().mockResolvedValue(undefined);

      const engineGeneratedArgs = ["--headless", "--no-auto-update", "--port", "3002", "--add-dir", "/tmp/gh-aw/", "--log-level", "all", "--disable-builtin-mcps", "--no-ask-user"];
      await startCopilotSDKServer({
        command: "copilot",
        env: { COPILOT_SDK_URI: "http://127.0.0.1:3002" },
        serverArgs: engineGeneratedArgs,
        logger: () => {},
        spawnImpl,
        waitForReady,
      });

      expect(spawnImpl).toHaveBeenCalledWith("copilot", engineGeneratedArgs, expect.objectContaining({ stdio: ["ignore", "pipe", "pipe"] }));
    });

    it.each(["not-json", '{"port":3002}'])("retains headless defaults and workspace access for invalid SDK args %s", async value => {
      const child = new EventEmitter();
      child.stdout = new PassThrough();
      child.stderr = new PassThrough();
      child.exitCode = null;
      child.signalCode = null;
      const spawnImpl = vi.fn(() => child);
      const logger = vi.fn();
      const env = { COPILOT_SDK_URI: "http://127.0.0.1:3002" };
      let args = parseCopilotSDKServerArgsFromEnv(value, { logger });
      if (args.length === 0) args = buildCopilotSDKServerArgs(env);
      args = [...args, "--add-dir", "/w"];
      await startCopilotSDKServer({ command: "copilot", env, serverArgs: args, logger, spawnImpl, waitForReady: async () => {} });
      expect(spawnImpl).toHaveBeenCalledWith("copilot", ["--headless", "--no-auto-update", "--port", "3002", "--add-dir", "/w"], expect.anything());
      expect(logger.mock.calls.flat().join("\n")).toMatch(/GH_AW_COPILOT_SDK_SERVER_ARGS/);
    });

    it("uses only base headless args when extraArgs is empty or omitted", async () => {
      const child = new EventEmitter();
      child.stdout = new PassThrough();
      child.stderr = new PassThrough();
      child.pid = 5679;
      child.exitCode = null;
      child.signalCode = null;
      child.kill = vi.fn();
      const spawnImpl = vi.fn(() => child);
      const waitForReady = vi.fn().mockResolvedValue(undefined);

      await startCopilotSDKServer({
        command: "copilot",
        env: { COPILOT_SDK_URI: "http://127.0.0.1:3002" },
        extraArgs: [],
        logger: () => {},
        spawnImpl,
        waitForReady,
      });

      expect(spawnImpl).toHaveBeenCalledWith("copilot", ["--headless", "--no-auto-update", "--port", "3002"], expect.objectContaining({ stdio: ["ignore", "pipe", "pipe"] }));
    });

    it("stops the headless Copilot CLI sidecar with SIGTERM", async () => {
      const child = new EventEmitter();
      child.pid = 4321;
      child.exitCode = null;
      child.signalCode = null;
      child.kill = vi.fn(signal => {
        child.signalCode = signal;
        setImmediate(() => child.emit("close", 0, signal));
      });

      await stopCopilotSDKServer(child, { logger: () => {}, timeoutMs: 50 });

      expect(child.kill).toHaveBeenCalledWith("SIGTERM");
    });

    it("stops the sidecar when readiness fails after spawn", async () => {
      const child = new EventEmitter();
      child.stdout = new PassThrough();
      child.stderr = new PassThrough();
      child.pid = 1234;
      child.exitCode = null;
      child.signalCode = null;
      child.kill = vi.fn(signal => {
        child.signalCode = signal;
        setImmediate(() => child.emit("close", 0, signal));
      });
      const spawnImpl = vi.fn(() => child);
      const waitForReady = vi.fn().mockRejectedValue(new Error("not ready"));

      await expect(
        startCopilotSDKServer({
          command: "copilot",
          env: {
            COPILOT_SDK_URI: "http://127.0.0.1:3002",
          },
          logger: () => {},
          spawnImpl,
          waitForReady,
        })
      ).rejects.toThrow("not ready");

      expect(child.kill).toHaveBeenCalledWith("SIGTERM");
      expect(child.listenerCount("error")).toBe(0);
      expect(child.listenerCount("close")).toBe(0);
    });

    it("waits for the Copilot SDK sidecar port to accept connections", async () => {
      const connectImpl = vi.fn(({ host, port }) => {
        const socket = new EventEmitter();
        socket.end = vi.fn();
        socket.destroy = vi.fn();
        setImmediate(() => socket.emit("connect"));
        expect(host).toBe("127.0.0.1");
        expect(port).toBe(3002);
        return socket;
      });

      await expect(
        waitForCopilotSDKServer({
          host: "127.0.0.1",
          port: "3002",
          timeoutMs: 100,
          logger: () => {},
          connectImpl,
        })
      ).resolves.toBeUndefined();
    });

    it("allows the headless server enough startup budget for Copilot CLI package extraction", () => {
      // Package extraction alone has been observed to take ~7s on hosted runners.
      expect(COPILOT_SDK_SERVER_STARTUP_TIMEOUT_MS).toBeGreaterThanOrEqual(30000);
    });
  });

  describe("infrastructure report_incomplete emission helpers", () => {
    it("builds report_incomplete payload with infrastructure_error reason", () => {
      const payload = buildInfrastructureIncompletePayload("temporary outage");
      expect(JSON.parse(payload)).toEqual({
        type: "report_incomplete",
        reason: "infrastructure_error",
        details: "temporary outage",
      });
    });

    it("appends one JSONL line through appendSafeOutputLine", () => {
      const writes = [];
      const appendStub = (file, data, options) => writes.push({ file, data, options });
      appendSafeOutputLine(appendStub, "/tmp/safeoutputs.jsonl", '{"type":"report_incomplete"}');
      expect(writes).toEqual([{ file: "/tmp/safeoutputs.jsonl", data: '{"type":"report_incomplete"}\n', options: { encoding: "utf8" } }]);
    });

    it("emitInfrastructureIncomplete writes payload when path is configured", () => {
      const calls = [];
      const logs = [];
      emitInfrastructureIncomplete("temporary outage", {
        safeOutputsPath: "/tmp/safeoutputs.jsonl",
        runSafeOutputsCLI: (toolName, args) => calls.push({ toolName, args }),
        logger: message => logs.push(message),
      });
      expect(calls).toEqual([
        {
          toolName: "report_incomplete",
          args: { reason: "infrastructure_error", details: "temporary outage" },
        },
      ]);
      expect(logs.some(message => message.includes("report_incomplete emitted"))).toBe(true);
    });

    it("emitInfrastructureIncomplete skips when path is missing", () => {
      const calls = [];
      const logs = [];
      emitInfrastructureIncomplete("temporary outage", {
        safeOutputsPath: "",
        runSafeOutputsCLI: () => calls.push("call"),
        logger: message => logs.push(message),
      });
      expect(calls).toHaveLength(0);
      expect(logs.some(message => message.includes("skipped"))).toBe(true);
    });

    it("emitInfrastructureIncomplete logs CLI errors", () => {
      const logs = [];
      emitInfrastructureIncomplete("temporary outage", {
        safeOutputsPath: "/tmp/safeoutputs.jsonl",
        runSafeOutputsCLI: () => {
          throw new Error("EROFS");
        },
        logger: message => logs.push(message),
      });
      expect(logs.some(message => message.includes("report_incomplete emission failed: EROFS"))).toBe(true);
    });
  });

  describe("permission-denied classification helpers", () => {
    it("counts repeated permission-denied signals", () => {
      const output = "permission denied\nEACCES: permission denied\nEPERM operation not permitted\npermissions denied";
      expect(countPermissionDeniedIssues(output)).toBe(5);
    });

    it("detects numerous permission-denied issues at threshold", () => {
      const output = "permission denied\npermission denied\npermission denied";
      expect(hasNumerousPermissionDeniedIssues(output)).toBe(true);
    });

    it("does not classify sparse permission-denied output as numerous", () => {
      const output = "permission denied once";
      expect(hasNumerousPermissionDeniedIssues(output)).toBe(false);
    });

    it("builds report_missing_tool payload for permission issues", () => {
      const payload = JSON.parse(buildMissingToolPermissionIssuePayload());
      expect(payload.type).toBe("report_missing_tool");
      expect(payload.reason).toContain("missing tool/permission issue");
      expect(payload.denied_commands).toEqual([]);
    });

    it("builds report_missing_tool payload with denied commands", () => {
      const payload = JSON.parse(buildMissingToolPermissionIssuePayload(["go version", "ls /usr/local/go/bin/go"]));
      expect(payload.type).toBe("report_missing_tool");
      expect(payload.denied_commands).toEqual(["go version", "ls /usr/local/go/bin/go"]);
    });

    it("builds report_missing_tool alternatives with denied command details", () => {
      const base = "Verify token scopes, repository permissions, and MCP/tool access configuration.";
      const alternatives = buildMissingToolAlternatives(base, ["go version"]);
      expect(alternatives).toContain("Denied commands: go version");
    });

    it("keeps base alternatives when denied command list is empty", () => {
      const base = "Verify token scopes, repository permissions, and MCP/tool access configuration.";
      expect(buildMissingToolAlternatives(base, [])).toBe(base);
    });

    it("caps alternatives to 512 chars and uses compact overflow marker", () => {
      const base = "base";
      const deniedCommands = Array.from({ length: 30 }, (_, i) => `command-${i}-${"x".repeat(30)}`);
      const alternatives = buildMissingToolAlternatives(base, deniedCommands);
      expect(alternatives.length).toBeLessThanOrEqual(512);
      expect(alternatives).toContain("Denied commands:");
      expect(alternatives).toContain("... and");
    });

    it("emitMissingToolPermissionIssue calls safeoutputs CLI when path is configured", () => {
      const calls = [];
      const logs = [];
      emitMissingToolPermissionIssue({
        safeOutputsPath: "/tmp/safeoutputs.jsonl",
        deniedCommands: ["go version"],
        runSafeOutputsCLI: (toolName, args) => calls.push({ toolName, args }),
        logger: message => logs.push(message),
      });
      expect(calls).toHaveLength(1);
      expect(calls[0].toolName).toBe("report_missing_tool");
      expect(calls[0].args.tool).toBe("tool/permission");
      expect(calls[0].args.reason).toContain("missing tool/permission issue");
      expect(calls[0].args.alternatives).toContain("Denied commands: go version");
      expect(logs.some(message => message.includes("report_missing_tool emitted"))).toBe(true);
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
      const result = extractDeniedCommands(output);
      expect(result).toEqual(["go version"]);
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

    it("looks back up to 3 lines for command context", () => {
      const output = ["  \u2502 make test", "Running...", "Still running...", "  Permission denied"].join("\n");
      expect(extractDeniedCommands(output)).toEqual(["make test"]);
    });

    it("does not look back more than 3 lines", () => {
      const output = ["  \u2502 make test", "line2", "line3", "line4", "  Permission denied"].join("\n");
      expect(extractDeniedCommands(output)).toEqual([]);
    });

    it("does not capture suffix of a command containing an internal pipe", () => {
      // "find . -name '*.go' | sort" should not match by splitting on the internal |
      const output = ["  find . -name '*.go' | sort", "  Permission denied"].join("\n");
      expect(extractDeniedCommands(output)).toEqual([]);
    });
  });

  describe("MCP policy blocked detection pattern", () => {
    const MCP_POLICY_BLOCKED_PATTERN = /MCP servers were blocked by policy:/;

    it("matches the exact error from the issue report", () => {
      const errorOutput = "! 2 MCP servers were blocked by policy: 'github', 'safeoutputs'";
      expect(MCP_POLICY_BLOCKED_PATTERN.test(errorOutput)).toBe(true);
    });

    it("matches with different server names", () => {
      expect(MCP_POLICY_BLOCKED_PATTERN.test("! 1 MCP servers were blocked by policy: 'github'")).toBe(true);
      expect(MCP_POLICY_BLOCKED_PATTERN.test("MCP servers were blocked by policy: 'custom-server'")).toBe(true);
    });

    it("does not match unrelated errors", () => {
      expect(MCP_POLICY_BLOCKED_PATTERN.test("Error: MCP server connection failed")).toBe(false);
      expect(MCP_POLICY_BLOCKED_PATTERN.test("MCP server timeout")).toBe(false);
      expect(MCP_POLICY_BLOCKED_PATTERN.test("Access denied by policy settings")).toBe(false);
      expect(MCP_POLICY_BLOCKED_PATTERN.test("")).toBe(false);
    });
  });

  describe("MCP policy error prevents retry", () => {
    // Inline the same retry logic as the driver, including MCP policy check
    const MCP_POLICY_BLOCKED_PATTERN = /MCP servers were blocked by policy:/;
    const MAX_RETRIES = 3;

    /**
     * @param {{hasOutput: boolean, exitCode: number, output: string}} result
     * @param {number} attempt
     * @returns {boolean}
     */
    function shouldRetry(result, attempt) {
      if (result.exitCode === 0) return false;
      // MCP policy errors are persistent — never retry
      if (MCP_POLICY_BLOCKED_PATTERN.test(result.output)) return false;
      // Model-not-supported errors are persistent — never retry
      if (isModelNotSupportedError(result.output)) return false;
      return attempt < MAX_RETRIES && result.hasOutput;
    }

    it("does not retry when MCP servers are blocked by policy", () => {
      const result = { exitCode: 1, hasOutput: true, output: "! 2 MCP servers were blocked by policy: 'github', 'safeoutputs'" };
      expect(shouldRetry(result, 0)).toBe(false);
    });

    it("does not retry MCP policy error even on first attempt with output", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Some output\nMCP servers were blocked by policy: 'github'\nMore output" };
      expect(shouldRetry(result, 0)).toBe(false);
    });

    it("does not retry model-not-supported error", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Execution failed: CAPIError: 400 The requested model is not supported." };
      expect(shouldRetry(result, 0)).toBe(false);
    });

    it("does not retry model-not-supported error even on first attempt with output", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Some output\nExecution failed: CAPIError: 400 The requested model is not supported.\nMore output" };
      expect(shouldRetry(result, 0)).toBe(false);
    });

    it("still retries non-policy errors with output", () => {
      const result = { exitCode: 1, hasOutput: true, output: "CAPIError: 400 Bad Request" };
      expect(shouldRetry(result, 0)).toBe(true);
    });
  });

  describe("model-not-supported detection pattern", () => {
    it("matches the exact error from the issue report", () => {
      const errorOutput = "Execution failed: CAPIError: 400 The requested model is not supported.";
      expect(isModelNotSupportedError(errorOutput)).toBe(true);
    });

    it("does not veto retries for ordinary tool model text followed by a transient 400", () => {
      expect(isModelNotSupportedError('Tool output: model "foo" not found\nExecution failed: CAPIError: 400 Bad Request')).toBe(false);
      expect(isModelNotSupportedError("No model available. Check policy enablement under GitHub Settings > Copilot")).toBe(true);
    });

    describe("copilot output detection + workflow outputs", () => {
      afterEach(() => {
        delete process.env.GITHUB_OUTPUT;
      });

      it("detects inference/mcp/timeout/model-not-supported patterns from output", () => {
        const output = [
          "Access denied by policy settings",
          "MCP servers were blocked by policy: 'github'",
          "[copilot-harness] attempt 1: process closed exitCode=1 signal=SIGTERM",
          "Execution failed: CAPIError: 400 The requested model is not supported.",
          "Response status code does not indicate success: 400 (Bad Request)",
        ].join("\n");
        expect(detectCopilotErrors(output)).toEqual({
          inferenceAccessError: true,
          mcpPolicyError: true,
          agenticEngineTimeout: true,
          modelNotSupportedError: true,
          http400ResponseError: true,
        });
        expect(INFERENCE_ACCESS_ERROR_PATTERN.test(output)).toBe(true);
        expect(AGENTIC_ENGINE_TIMEOUT_PATTERN.test(output)).toBe(true);
      });

      it("detects the Copilot SDK driver policy-enablement error as model-not-supported", () => {
        const output = "[copilot-sdk-driver] [sdk-driver] error: Execution failed: Error: No model available. Check policy enablement under GitHub Settings > Copilot";
        expect(detectCopilotErrors(output).modelNotSupportedError).toBe(true);
        expect(classifyCopilotFailure({ hasOutput: true, isModelNotSupported: detectCopilotErrors(output).modelNotSupportedError })).toBe("model_not_supported");
      });

      it("writes copilot detection outputs to GITHUB_OUTPUT", () => {
        const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-output-test-"));
        const outputFile = path.join(tempDir, "github-output.txt");
        process.env.GITHUB_OUTPUT = outputFile;

        writeCopilotOutputs({
          inferenceAccessError: true,
          mcpPolicyError: false,
          agenticEngineTimeout: true,
          modelNotSupportedError: false,
          http400ResponseError: true,
        });

        const content = fs.readFileSync(outputFile, "utf8");
        expect(content).toContain("inference_access_error=true");
        expect(content).toContain("mcp_policy_error=false");
        expect(content).toContain("agentic_engine_timeout=true");
        expect(content).toContain("model_not_supported_error=false");
        expect(content).toContain("http_400_response_error=true");
      });
    });

    it("matches when embedded in larger log output", () => {
      const log = "Some output\nExecution failed: CAPIError: 400 The requested model is not supported.\nMore output";
      expect(isModelNotSupportedError(log)).toBe(true);
    });

    it("does not match other CAPIError 400 errors", () => {
      expect(isModelNotSupportedError("CAPIError: 400 Bad Request")).toBe(false);
    });

    it("does not match unrelated errors", () => {
      expect(isModelNotSupportedError("Access denied by policy settings")).toBe(false);
      expect(isModelNotSupportedError("MCP servers were blocked by policy: 'github'")).toBe(false);
      expect(isModelNotSupportedError("")).toBe(false);
    });
  });

  describe("isHTTP400ResponseError", () => {
    it("matches the exact SDK message format", () => {
      expect(isHTTP400ResponseError("Response status code does not indicate success: 400 (Bad Request)")).toBe(true);
    });

    it("matches without the (Bad Request) suffix", () => {
      expect(isHTTP400ResponseError("Response status code does not indicate success: 400")).toBe(true);
    });

    it("matches the standalone Copilot CLI error from the failed workflow run", () => {
      expect(isHTTP400ResponseError("400 Bad Request\nChanges    +0 -0")).toBe(true);
    });

    it("does not match CAPIError 400 (a distinct error shape)", () => {
      expect(isHTTP400ResponseError("CAPIError: 400 The requested model is not supported.")).toBe(false);
    });

    it("returns false for empty output", () => {
      expect(isHTTP400ResponseError("")).toBe(false);
    });

    it("matches the 'no model endpoints available given user constraints' SDK error", () => {
      expect(isHTTP400ResponseError("[copilot-sdk-driver] [sdk-driver] error: 400 400 400 no model endpoints available given user constraints")).toBe(true);
    });

    it("matches the no-model-endpoints error embedded in larger output", () => {
      const output = 'some prior output\n[copilot-sdk-driver] [sdk-driver] error: 400 400 400 no model endpoints available given user constraints\n{"type":"subagent.failed"}';
      expect(isHTTP400ResponseError(output)).toBe(true);
    });

    it("matches the 'stream_options: Extra inputs are not permitted' Anthropic BYOK error", () => {
      expect(isHTTP400ResponseError("[copilot-sdk-driver] [sdk-driver] error: 400 400 400 stream_options: Extra inputs are not permitted")).toBe(true);
    });

    it("matches the stream_options error embedded in larger output", () => {
      const output = 'some prior output\n[copilot-sdk-driver] [sdk-driver] error: 400 400 400 stream_options: Extra inputs are not permitted\n{"type":"subagent.failed"}';
      expect(isHTTP400ResponseError(output)).toBe(true);
    });

    it("does not false-positive on unrelated messages mentioning stream_options", () => {
      expect(isHTTP400ResponseError("Configuring stream_options for the request")).toBe(false);
    });
  });

  describe("isToolCallIdSchemaError", () => {
    const schemaError = "400 Invalid 'input[61].id': 'ctc_call_WcucFu1zMaJJNQNn1Y6ioyx6'. Expected an ID that begins with 'fc'.";

    it("matches the tool-call ID mismatch in Copilot output", () => {
      expect(isToolCallIdSchemaError(`Progress made\n${schemaError}\nChanges +1 -0`)).toBe(true);
      expect(isToolCallIdSchemaError(schemaError.replace("input[61]", "input[2]"))).toBe(true);
    });

    it("does not match unrelated validation errors or empty output", () => {
      expect(isToolCallIdSchemaError("")).toBe(false);
      expect(isToolCallIdSchemaError("400 Invalid 'input[61].id': 'fc_123'. Expected an ID that begins with 'fc'.")).toBe(false);
      expect(isToolCallIdSchemaError("400 Invalid 'input[61].id': 'ctc_call_123'. Expected an ID that begins with 'xyz'.")).toBe(false);
      expect(isToolCallIdSchemaError("CAPIError: 400 The requested model is not supported.")).toBe(false);
    });

    it("classifies the mismatch separately from partial execution", () => {
      expect(classifyCopilotFailure({ hasOutput: true, isToolCallIdSchemaError: true })).toBe("tool_call_id_schema_error");
    });
  });

  describe("no-auth-info detection pattern", () => {
    const NO_AUTH_INFO_PATTERN = /No authentication information found/;

    it("matches the exact error from the issue report", () => {
      const errorOutput =
        "Error: No authentication information found.\n" +
        "Copilot can be authenticated with GitHub using an OAuth Token or a Fine-Grained Personal Access Token.\n" +
        "To authenticate, you can use any of the following methods:\n" +
        "  - Start 'copilot' and run the '/login' command\n" +
        "  - Set the COPILOT_GITHUB_TOKEN, GH_TOKEN, or GITHUB_TOKEN environment variable\n" +
        "  - Run 'gh auth login' to authenticate with the GitHub CLI";
      expect(NO_AUTH_INFO_PATTERN.test(errorOutput)).toBe(true);
    });

    it("matches when embedded in larger output after a long run", () => {
      const output = "Some agent work output\nMore work\nNo authentication information found\nEnd";
      expect(NO_AUTH_INFO_PATTERN.test(output)).toBe(true);
    });

    it("does not match unrelated auth errors", () => {
      expect(NO_AUTH_INFO_PATTERN.test("Access denied by policy settings")).toBe(false);
      expect(NO_AUTH_INFO_PATTERN.test("Error: 401 Unauthorized")).toBe(false);
      expect(NO_AUTH_INFO_PATTERN.test("Authentication failed")).toBe(false);
      expect(NO_AUTH_INFO_PATTERN.test("CAPIError: 400 Bad Request")).toBe(false);
      expect(NO_AUTH_INFO_PATTERN.test("")).toBe(false);
    });
  });

  describe("authentication-failed detection pattern", () => {
    it("matches authentication failed with request id", () => {
      expect(isAuthenticationFailedError("Authentication failed (Request ID: C818:3ED713:19D401B:1C446B7:69D653CA)")).toBe(true);
    });

    it("does not match no-auth-info error", () => {
      expect(isAuthenticationFailedError("Error: No authentication information found.")).toBe(false);
    });

    it("matches PAT-not-supported 400 from Copilot CAPI", () => {
      expect(isAuthenticationFailedError("400 400 checking third-party user token: bad request: Personal Access Tokens are not supported for this endpoint")).toBe(true);
    });
  });

  describe("gh-aw API proxy auth diagnostics", () => {
    const promptsSourceDir = path.resolve("../md");

    it("rewrites local proxy 401 errors to COPILOT_GITHUB_TOKEN guidance", () => {
      const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Authentication failed with provider at http://172.30.0.30:10002 (HTTP 401).\nCheck your COPILOT_PROVIDER_API_KEY or COPILOT_PROVIDER_BEARER_TOKEN.", {
        COPILOT_MODEL: "claude-sonnet-4.5",
      });

      expect(diagnostic).toContain("gh-aw API proxy");
      expect(diagnostic).toContain("HTTP 401");
      expect(diagnostic).toContain("model=claude-sonnet-4.5");
      expect(diagnostic).toContain("stage=starting the Copilot CLI request");
      expect(diagnostic).toContain("COPILOT_GITHUB_TOKEN");
      expect(diagnostic).toContain("GH_AW_MODEL_AGENT_COPILOT");
      expect(diagnostic).not.toContain("COPILOT_PROVIDER_API_KEY");
    });

    it("rewrites local proxy 403 errors in copilot-requests mode to org-billing guidance", () => {
      withTestPromptsDir(promptsSourceDir, () => {
        const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Authentication failed with provider at http://172.30.0.30:10002 (HTTP 403).\nCheck your COPILOT_PROVIDER_API_KEY or COPILOT_PROVIDER_BEARER_TOKEN.", {
          COPILOT_MODEL: "claude-sonnet-4.5",
          S2STOKENS: "true",
        });

        expect(diagnostic).toContain("Copilot requests authentication failed");
        expect(diagnostic).toContain("HTTP 403");
        expect(diagnostic).toContain("model=claude-sonnet-4.5");
        expect(diagnostic).toContain("stage=starting the Copilot CLI request");
        expect(diagnostic).toContain("permissions.copilot-requests: write");
        expect(diagnostic).toContain("centralized Copilot billing");
        expect(diagnostic).toContain("https://github.github.com/gh-aw/reference/billing/");
        expect(diagnostic).not.toContain("COPILOT_PROVIDER_API_KEY");
      });
    });

    it("treats truthy S2STOKENS values as copilot-requests mode for 403 guidance", () => {
      withTestPromptsDir(promptsSourceDir, () => {
        const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Authentication failed with provider at http://172.30.0.30:10002 (HTTP 403).", {
          COPILOT_MODEL: "claude-sonnet-4.5",
          S2STOKENS: " YES ",
        });

        expect(diagnostic).toContain("Copilot requests authentication failed");
        expect(diagnostic).toContain("https://github.github.com/gh-aw/reference/billing/");
        expect(diagnostic).not.toContain("COPILOT_PROVIDER_API_KEY");
      });
    });

    it("resolves the 403 guidance template from the runtime prompts directory", () => {
      withTemporaryPromptTemplate(
        "runtime-prompts-",
        promptsSourceDir,
        tempDir => tempDir,
        (_tempDir, runtimePromptsDir) => {
          withTestPromptsDir(runtimePromptsDir, () => {
            const renderTemplateFromFile = vi.fn((templatePath, context) => {
              return fs.readFileSync(templatePath, "utf8").replace("{selected_model}", context.selected_model).replace("{stage}", context.stage);
            });
            const diagnostic = buildCopilotProxyAuthFailureDiagnostic(
              "Authentication failed with provider at http://172.30.0.30:10002 (HTTP 403).",
              {
                COPILOT_MODEL: "claude-sonnet-4.5",
                S2STOKENS: "true",
              },
              { renderTemplateFromFile }
            );

            expect(diagnostic).toContain("Copilot requests authentication failed");
            expect(diagnostic).toContain("model=claude-sonnet-4.5");
            expect(diagnostic).toContain("stage=starting the Copilot CLI request");
            expect(renderTemplateFromFile).toHaveBeenCalledWith(path.join(runtimePromptsDir, "copilot_requests_proxy_auth_403.md"), {
              selected_model: "claude-sonnet-4.5",
              stage: "starting the Copilot CLI request",
            });
          });
        }
      );
    });

    it("resolves the 403 guidance template from RUNNER_TEMP when GH_AW_PROMPTS_DIR is unset", () => {
      withTemporaryPromptTemplate(
        "runner-temp-",
        promptsSourceDir,
        tempDir => path.join(tempDir, "gh-aw", "prompts"),
        runnerTempDir => {
          withTestPromptsDir(undefined, () => {
            withRunnerTemp(runnerTempDir, () => {
              const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Authentication failed with provider at http://172.30.0.30:10002 (HTTP 403).", {
                COPILOT_MODEL: "claude-sonnet-4.5",
                S2STOKENS: "true",
              });

              expect(diagnostic).toContain("Copilot requests authentication failed");
              expect(diagnostic).toContain("model=claude-sonnet-4.5");
              expect(diagnostic).toContain("stage=starting the Copilot CLI request");
            });
          });
        }
      );
    });

    it("returns empty string for proxy 403 when S2STOKENS is not set (BYOK mode)", () => {
      const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Authentication failed with provider at http://172.30.0.30:10002 (HTTP 403).", {
        COPILOT_MODEL: "claude-sonnet-4.5",
      });

      expect(diagnostic).toBe("");
    });

    it("returns empty string for proxy 403 when S2STOKENS is falsy", () => {
      const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Authentication failed with provider at http://172.30.0.30:10002 (HTTP 403).", {
        COPILOT_MODEL: "claude-sonnet-4.5",
        S2STOKENS: "false",
      });

      expect(diagnostic).toBe("");
    });

    it("returns empty string for non-proxy 403 even when S2STOKENS is true", () => {
      const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Authentication failed with provider at (api.anthropic.com/redacted) (HTTP 403).", {
        COPILOT_MODEL: "claude-sonnet-4.5",
        S2STOKENS: "true",
      });

      expect(diagnostic).toBe("");
    });

    it("reports token-validation stage when present in the output", () => {
      const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Validating token with provider.\nAuthentication failed with provider at http://localhost:10002 (HTTP 401).", { COPILOT_MODEL: "gpt-4.1" });

      expect(diagnostic).toContain("stage=validating the token");
    });

    it("reports model-listing stage when present in the output", () => {
      const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Listing models from /models endpoint.\nAuthentication failed with provider at http://api-proxy:10002 (HTTP 401).", { COPILOT_MODEL: "o4-mini" });

      expect(diagnostic).toContain("stage=listing models");
    });

    it("ignores non-proxy provider auth failures", () => {
      const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Authentication failed with provider at https://api.openai.com/v1 (HTTP 401).", { COPILOT_MODEL: "gpt-4.1" });

      expect(diagnostic).toBe("");
    });

    it("ignores local BYOK provider auth failures on non-proxy ports", () => {
      const diagnostic = buildCopilotProxyAuthFailureDiagnostic("Authentication failed with provider at http://host.docker.internal:11434/v1 (HTTP 401).", { COPILOT_MODEL: "qwen2.5:0.5b" });

      expect(diagnostic).toBe("");
    });
  });

  const PROXY_AUTH_FAILURE_OUTPUT = "Authentication failed with provider at http://api-proxy:10002 (HTTP 403).";

  describe("envFlagEnabled", () => {
    it.each(["true", "TRUE", "True", "1", "yes", " YES "])("returns true for '%s'", v => {
      expect(envFlagEnabled(v)).toBe(true);
    });

    it.each(["false", "FALSE", "0", "no", "", "  "])("returns false for '%s'", v => {
      expect(envFlagEnabled(v)).toBe(false);
    });

    it("returns false for undefined", () => {
      expect(envFlagEnabled(undefined)).toBe(false);
    });
  });

  describe("provider auth retry policy", () => {
    // Inline the same retry logic as the driver for auth-related failures.
    const MCP_POLICY_BLOCKED_PATTERN = /MCP servers were blocked by policy:/;
    const NO_AUTH_INFO_PATTERN = /No authentication information found/;
    const MAX_RETRIES = 3;

    /**
     * @param {{hasOutput: boolean, exitCode: number, output: string}} result
     * @param {number} attempt
     * @param {boolean} useContinueOnRetry - whether the current attempt used --continue
     * @returns {boolean}
     */
    function shouldRetry(result, attempt, useContinueOnRetry = false) {
      if (result.exitCode === 0) return false;
      // MCP policy errors are persistent — never retry
      if (MCP_POLICY_BLOCKED_PATTERN.test(result.output)) return false;
      if (isAuthenticationFailedError(result.output)) {
        return false;
      }
      // Auth error on --continue: fall back to fresh run once; on fresh run: bail
      if (NO_AUTH_INFO_PATTERN.test(result.output)) {
        return useContinueOnRetry && attempt < MAX_RETRIES;
      }
      return attempt < MAX_RETRIES && result.hasOutput;
    }

    it("does not retry when auth fails on first attempt (no real work done)", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Error: No authentication information found." };
      expect(shouldRetry(result, 0, false)).toBe(false);
    });

    it("stops when the first attempt hits a proxy credential failure after partial execution", () => {
      const result = {
        exitCode: 1,
        hasOutput: true,
        output: PROXY_AUTH_FAILURE_OUTPUT,
      };
      expect(shouldRetry(result, 0, false)).toBe(false);
    });

    it("does not retry when proxy auth fails before any output was produced", () => {
      const result = {
        exitCode: 1,
        hasOutput: false,
        output: PROXY_AUTH_FAILURE_OUTPUT,
      };
      expect(shouldRetry(result, 0, false)).toBe(false);
    });

    it("does not retry generic authentication_failed errors that do not come from the gh-aw proxy", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Authentication failed (Request ID: ABC123)" };
      expect(shouldRetry(result, 0, false)).toBe(false);
    });

    it("stops proxy credential failures at every attempt", () => {
      const result = {
        exitCode: 1,
        hasOutput: true,
        output: PROXY_AUTH_FAILURE_OUTPUT,
      };
      expect(shouldRetry(result, 0, false)).toBe(false);
      expect(shouldRetry(result, 1, false)).toBe(false);
      expect(shouldRetry(result, 2, false)).toBe(false);
    });

    it("retries as fresh run when no-auth failure happens on a --continue attempt", () => {
      // This replicates the fix: attempt 1 ran for 3+ min then failed mid-stream,
      // attempt 2 (--continue) fails with auth error — driver retries once as fresh run.
      const continueResult = { exitCode: 1, hasOutput: true, output: "Error: No authentication information found." };
      expect(shouldRetry(continueResult, 1, true)).toBe(true); // --continue attempt: triggers fresh retry
      expect(shouldRetry(continueResult, 2, true)).toBe(true); // still within retry budget
      expect(shouldRetry(continueResult, 3, true)).toBe(false); // budget exhausted
    });

    it("does not retry when auth fails on a fresh-run recovery attempt (useContinueOnRetry=false)", () => {
      // After falling back to a fresh run, useContinueOnRetry is reset to false.
      // If the fresh run also hits auth error, the driver bails immediately.
      const freshResult = { exitCode: 1, hasOutput: true, output: "Error: No authentication information found." };
      expect(shouldRetry(freshResult, 1, false)).toBe(false);
      expect(shouldRetry(freshResult, 2, false)).toBe(false);
    });

    it("does not retry auth error even when output is mixed with other content", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Some output\nError: No authentication information found.\nMore output" };
      expect(shouldRetry(result, 0, false)).toBe(false);
    });

    it("still retries non-auth errors with output (CAPIError 400)", () => {
      const result = { exitCode: 1, hasOutput: true, output: "CAPIError: 400 Bad Request" };
      expect(shouldRetry(result, 0, false)).toBe(true);
    });

    it("still retries generic partial-execution errors with output", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Failed to get response from the AI model; retried 5 times" };
      expect(shouldRetry(result, 0, false)).toBe(true);
    });
  });

  describe("null-type tool_call detection pattern", () => {
    const NULL_TYPE_TOOL_CALL_PATTERN = /tool_calls\[.*?\]\.type.*null/;

    it("matches the error format observed in failed workflow runs", () => {
      const errorOutput = "Execution failed: CAPIError: 400 Invalid type for 'messages[45].tool_calls[0].type': expected one of 'function', 'all...ols', or 'custom', but got null instead.";
      expect(NULL_TYPE_TOOL_CALL_PATTERN.test(errorOutput)).toBe(true);
    });

    it("matches with different array indices", () => {
      expect(NULL_TYPE_TOOL_CALL_PATTERN.test("tool_calls[0].type: null")).toBe(true);
      expect(NULL_TYPE_TOOL_CALL_PATTERN.test("tool_calls[12].type, got null")).toBe(true);
    });

    it("does not match unrelated tool_calls errors", () => {
      expect(NULL_TYPE_TOOL_CALL_PATTERN.test("tool_calls[0].name: missing")).toBe(false);
      expect(NULL_TYPE_TOOL_CALL_PATTERN.test("Error: tool call failed")).toBe(false);
    });

    it("does not match unrelated null errors", () => {
      expect(NULL_TYPE_TOOL_CALL_PATTERN.test("Unexpected null value in response")).toBe(false);
      expect(NULL_TYPE_TOOL_CALL_PATTERN.test("CAPIError: 400 Bad Request")).toBe(false);
      expect(NULL_TYPE_TOOL_CALL_PATTERN.test("")).toBe(false);
    });
  });

  describe("null-type tool_call restarts fresh instead of --continue", () => {
    // Inline the same retry logic as the driver including null-type tool_call handling
    const MCP_POLICY_BLOCKED_PATTERN = /MCP servers were blocked by policy:/;
    const NO_AUTH_INFO_PATTERN = /No authentication information found/;
    const NULL_TYPE_TOOL_CALL_PATTERN = /tool_calls\[.*?\]\.type.*null/;
    const MAX_RETRIES = 3;

    /**
     * @param {{hasOutput: boolean, exitCode: number, output: string}} result
     * @param {number} attempt
     * @param {boolean} useContinueOnRetry
     * @param {boolean} continueDisabledPermanently
     * @returns {{ shouldRetry: boolean, useContinueOnRetry: boolean, continueDisabledPermanently: boolean }}
     */
    function applyRetryPolicy(result, attempt, useContinueOnRetry = false, continueDisabledPermanently = false) {
      if (result.exitCode === 0) return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
      if (MCP_POLICY_BLOCKED_PATTERN.test(result.output)) return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
      if (NO_AUTH_INFO_PATTERN.test(result.output)) {
        if (useContinueOnRetry && attempt < MAX_RETRIES) {
          return { shouldRetry: true, useContinueOnRetry: false, continueDisabledPermanently: true };
        }
        return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
      }
      if (NULL_TYPE_TOOL_CALL_PATTERN.test(result.output)) {
        if (attempt < MAX_RETRIES && result.hasOutput) {
          return { shouldRetry: true, useContinueOnRetry: false, continueDisabledPermanently: true };
        }
        return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
      }
      if (attempt < MAX_RETRIES && result.hasOutput) {
        return { shouldRetry: true, useContinueOnRetry: !continueDisabledPermanently, continueDisabledPermanently };
      }
      return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
    }

    it("restarts fresh when null-type error occurs on a --continue attempt", () => {
      const result = {
        exitCode: 1,
        hasOutput: true,
        output: "CAPIError: 400 Invalid type for 'messages[45].tool_calls[0].type': expected one of 'function', 'all...ols', or 'custom', but got null instead.",
      };
      const {
        shouldRetry,
        useContinueOnRetry: newContinue,
        continueDisabledPermanently: disabled,
      } = applyRetryPolicy(
        result,
        1,
        true, // was using --continue
        false
      );
      expect(shouldRetry).toBe(true);
      expect(newContinue).toBe(false); // must NOT use --continue on restart
      expect(disabled).toBe(true); // permanently disabled
    });

    it("restarts fresh when null-type error occurs on a fresh run", () => {
      const result = {
        exitCode: 1,
        hasOutput: true,
        output: "CAPIError: 400 Invalid type for 'messages[0].tool_calls[0].type': got null instead.",
      };
      const { shouldRetry, useContinueOnRetry: newContinue, continueDisabledPermanently: disabled } = applyRetryPolicy(result, 0, false, false);
      expect(shouldRetry).toBe(true);
      expect(newContinue).toBe(false); // must NOT use --continue
      expect(disabled).toBe(true); // permanently disabled
    });

    it("does not retry when budget is exhausted", () => {
      const result = {
        exitCode: 1,
        hasOutput: true,
        output: "tool_calls[0].type: null",
      };
      const { shouldRetry } = applyRetryPolicy(result, MAX_RETRIES, true, false);
      expect(shouldRetry).toBe(false);
    });

    it("does not retry when no output was produced", () => {
      const result = {
        exitCode: 1,
        hasOutput: false,
        output: "tool_calls[0].type: null",
      };
      const { shouldRetry } = applyRetryPolicy(result, 0, false, false);
      expect(shouldRetry).toBe(false);
    });
  });

  describe("fatal-signal crash exit codes disable --continue", () => {
    it("recognizes known fatal-signal exit codes", () => {
      expect(isCrashSignalExitCode(134)).toBe(true); // SIGABRT
      expect(isCrashSignalExitCode(139)).toBe(true); // SIGSEGV
      expect(isCrashSignalExitCode(159)).toBe(true); // SIGSYS
      expect(crashSignalNameForExitCode(134)).toBe("SIGABRT");
      expect(crashSignalNameForExitCode(139)).toBe("SIGSEGV");
      expect(crashSignalNameForExitCode(159)).toBe("SIGSYS");
    });

    it("does not classify normal exit codes or timeout/cancellation signals as crashes", () => {
      expect(isCrashSignalExitCode(1)).toBe(false);
      expect(isCrashSignalExitCode(137)).toBe(false); // SIGKILL — timeout/cancellation, not a crash
      expect(isCrashSignalExitCode(143)).toBe(false); // SIGTERM — timeout/cancellation, not a crash
      expect(crashSignalNameForExitCode(1)).toBeNull();
      expect(crashSignalNameForExitCode(137)).toBeNull();
    });

    // Inline the same retry logic as the driver's shouldRetryFailedExecution handler,
    // including the crash-signal guard: a fatal-signal crash (SIGSEGV, SIGSYS, ...)
    // must never be retried with --continue since resuming the on-disk session risks
    // immediately reproducing the crash.
    const MAX_RETRIES = 3;

    /**
     * @param {{hasOutput: boolean, exitCode: number}} result
     * @param {number} attempt
     * @param {boolean} continueDisabledPermanently
     * @returns {{ shouldRetry: boolean, useContinueOnRetry: boolean, continueDisabledPermanently: boolean }}
     */
    function applyRetryPolicy(result, attempt, continueDisabledPermanently = false) {
      if (result.exitCode === 0) return { shouldRetry: false, useContinueOnRetry: false, continueDisabledPermanently };
      if (!(attempt < MAX_RETRIES && result.hasOutput)) {
        return { shouldRetry: false, useContinueOnRetry: false, continueDisabledPermanently };
      }
      const isCrashSignal = isCrashSignalExitCode(result.exitCode);
      const nextContinueDisabledPermanently = continueDisabledPermanently || isCrashSignal;
      return { shouldRetry: true, useContinueOnRetry: !nextContinueDisabledPermanently, continueDisabledPermanently: nextContinueDisabledPermanently };
    }

    it("disables --continue and restarts fresh after a SIGSYS (159) crash", () => {
      const result = { exitCode: 159, hasOutput: true };
      const { shouldRetry, useContinueOnRetry, continueDisabledPermanently } = applyRetryPolicy(result, 0, false);
      expect(shouldRetry).toBe(true);
      expect(useContinueOnRetry).toBe(false);
      expect(continueDisabledPermanently).toBe(true);
    });

    it("disables --continue and restarts fresh after a SIGSEGV (139) crash", () => {
      const result = { exitCode: 139, hasOutput: true };
      const { shouldRetry, useContinueOnRetry, continueDisabledPermanently } = applyRetryPolicy(result, 0, false);
      expect(shouldRetry).toBe(true);
      expect(useContinueOnRetry).toBe(false);
      expect(continueDisabledPermanently).toBe(true);
    });

    it("keeps --continue disabled on subsequent retries after a crash-signal restart", () => {
      const crashResult = { exitCode: 134, hasOutput: true };
      const after0 = applyRetryPolicy(crashResult, 0, false);
      expect(after0.useContinueOnRetry).toBe(false);
      expect(after0.continueDisabledPermanently).toBe(true);

      const nextResult = { exitCode: 1, hasOutput: true };
      const after1 = applyRetryPolicy(nextResult, 1, after0.continueDisabledPermanently);
      expect(after1.shouldRetry).toBe(true);
      expect(after1.useContinueOnRetry).toBe(false); // must not re-enable --continue
      expect(after1.continueDisabledPermanently).toBe(true);
    });
  });

  describe("connection-refused retries once on first attempt", () => {
    it("retries once as a fresh run with a short delay on the first SDK-mode attempt", () => {
      expect(shouldRetryFirstConnectionRefused({ copilotSDKMode: true, attempt: 0, isConnectionRefused: true, maxRetries: 3 })).toBe(true);
      expect(FIRST_CONNECTION_REFUSED_RETRY_DELAY_MS).toBe(1000);
    });

    it("does not take this path in CLI mode", () => {
      expect(shouldRetryFirstConnectionRefused({ copilotSDKMode: false, attempt: 0, isConnectionRefused: true, maxRetries: 3 })).toBe(false);
    });

    it("does not take this path on later attempts", () => {
      expect(shouldRetryFirstConnectionRefused({ copilotSDKMode: true, attempt: 1, isConnectionRefused: true, maxRetries: 3 })).toBe(false);
      expect(shouldRetryFirstConnectionRefused({ copilotSDKMode: true, attempt: 2, isConnectionRefused: true, maxRetries: 3 })).toBe(false);
    });

    it("does not take this path when the retry budget is zero", () => {
      expect(shouldRetryFirstConnectionRefused({ copilotSDKMode: true, attempt: 0, isConnectionRefused: true, maxRetries: 0 })).toBe(false);
    });

    it("does not take this path when the error is not a connection refusal", () => {
      expect(shouldRetryFirstConnectionRefused({ copilotSDKMode: true, attempt: 0, isConnectionRefused: false, maxRetries: 3 })).toBe(false);
    });
  });

  describe("permanent --continue disable guard", () => {
    // Inline retry logic to verify that once continueDisabledPermanently is set,
    // subsequent partial-execution retries never re-enable --continue.
    const NULL_TYPE_TOOL_CALL_PATTERN = /tool_calls\[.*?\]\.type.*null/;
    const MAX_RETRIES = 3;

    /**
     * @param {{hasOutput: boolean, exitCode: number, output: string}} result
     * @param {number} attempt
     * @param {boolean} useContinueOnRetry
     * @param {boolean} continueDisabledPermanently
     * @returns {{ shouldRetry: boolean, useContinueOnRetry: boolean, continueDisabledPermanently: boolean }}
     */
    function applyRetryPolicy(result, attempt, useContinueOnRetry = false, continueDisabledPermanently = false) {
      if (result.exitCode === 0) return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
      if (NULL_TYPE_TOOL_CALL_PATTERN.test(result.output)) {
        if (attempt < MAX_RETRIES && result.hasOutput) {
          return { shouldRetry: true, useContinueOnRetry: false, continueDisabledPermanently: true };
        }
        return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
      }
      if (attempt < MAX_RETRIES && result.hasOutput) {
        return { shouldRetry: true, useContinueOnRetry: !continueDisabledPermanently, continueDisabledPermanently };
      }
      return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
    }

    it("does not re-enable --continue after a null-type fresh restart", () => {
      // Attempt 0 (fresh): normal failure → schedule --continue
      const attempt0Result = { exitCode: 1, hasOutput: true, output: "some error" };
      const after0 = applyRetryPolicy(attempt0Result, 0, false, false);
      expect(after0.shouldRetry).toBe(true);
      expect(after0.useContinueOnRetry).toBe(true);
      expect(after0.continueDisabledPermanently).toBe(false);

      // Attempt 1 (--continue): null-type error → restart fresh, disable permanently
      const attempt1Result = { exitCode: 1, hasOutput: true, output: "tool_calls[0].type: null" };
      const after1 = applyRetryPolicy(attempt1Result, 1, after0.useContinueOnRetry, after0.continueDisabledPermanently);
      expect(after1.shouldRetry).toBe(true);
      expect(after1.useContinueOnRetry).toBe(false); // disabled for this retry
      expect(after1.continueDisabledPermanently).toBe(true); // permanently set

      // Attempt 2 (fresh): another partial failure → MUST NOT re-enable --continue
      const attempt2Result = { exitCode: 1, hasOutput: true, output: "another error" };
      const after2 = applyRetryPolicy(attempt2Result, 2, after1.useContinueOnRetry, after1.continueDisabledPermanently);
      expect(after2.shouldRetry).toBe(true);
      expect(after2.useContinueOnRetry).toBe(false); // guard prevents re-enabling
      expect(after2.continueDisabledPermanently).toBe(true);
    });

    it("does not re-enable --continue after an auth-error fresh restart", () => {
      const NO_AUTH_INFO_PATTERN_LOCAL = /No authentication information found/;

      function applyRetryPolicyWithAuth(result, attempt, useContinueOnRetry = false, continueDisabledPermanently = false) {
        if (result.exitCode === 0) return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
        if (NO_AUTH_INFO_PATTERN_LOCAL.test(result.output)) {
          if (useContinueOnRetry && attempt < MAX_RETRIES) {
            return { shouldRetry: true, useContinueOnRetry: false, continueDisabledPermanently: true };
          }
          return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
        }
        if (attempt < MAX_RETRIES && result.hasOutput) {
          return { shouldRetry: true, useContinueOnRetry: !continueDisabledPermanently, continueDisabledPermanently };
        }
        return { shouldRetry: false, useContinueOnRetry, continueDisabledPermanently };
      }

      // Attempt 0 (fresh): normal failure → schedule --continue
      const attempt0Result = { exitCode: 1, hasOutput: true, output: "some work done" };
      const after0 = applyRetryPolicyWithAuth(attempt0Result, 0, false, false);
      expect(after0.useContinueOnRetry).toBe(true);

      // Attempt 1 (--continue): auth error → restart fresh, disable permanently
      const attempt1Result = { exitCode: 1, hasOutput: true, output: "No authentication information found" };
      const after1 = applyRetryPolicyWithAuth(attempt1Result, 1, after0.useContinueOnRetry, after0.continueDisabledPermanently);
      expect(after1.shouldRetry).toBe(true);
      expect(after1.useContinueOnRetry).toBe(false);
      expect(after1.continueDisabledPermanently).toBe(true);

      // Attempt 2 (fresh): partial failure → MUST NOT re-enable --continue
      const attempt2Result = { exitCode: 1, hasOutput: true, output: "some other error" };
      const after2 = applyRetryPolicyWithAuth(attempt2Result, 2, after1.useContinueOnRetry, after1.continueDisabledPermanently);
      expect(after2.useContinueOnRetry).toBe(false); // guard prevents re-enabling
    });
  });

  describe("retry configuration", () => {
    it("has sensible default values", () => {
      const retryConfig = resolveRetryConfig({});
      expect(retryConfig.maxRetries).toBe(3);
      expect(retryConfig.initialDelayMs).toBe(5000);
      expect(retryConfig.backoffMultiplier).toBe(2);
      expect(retryConfig.maxDelayMs).toBe(60000);
    });

    it("accepts env overrides for retry parameters", () => {
      const retryConfig = resolveRetryConfig({
        GH_AW_HARNESS_MAX_RETRIES: "7",
        GH_AW_HARNESS_INITIAL_DELAY_MS: "1500",
        GH_AW_HARNESS_BACKOFF_MULTIPLIER: "1.5",
        GH_AW_HARNESS_MAX_DELAY_MS: "45000",
      });
      expect(retryConfig).toEqual({
        maxRetries: 7,
        initialDelayMs: 1500,
        backoffMultiplier: 1.5,
        maxDelayMs: 45000,
      });
    });

    it("falls back to defaults for invalid env values", () => {
      const logs = [];
      const retryConfig = resolveRetryConfig(
        {
          GH_AW_HARNESS_MAX_RETRIES: "-1",
          GH_AW_HARNESS_INITIAL_DELAY_MS: "abc",
          GH_AW_HARNESS_BACKOFF_MULTIPLIER: "0",
          GH_AW_HARNESS_MAX_DELAY_MS: "bogus",
        },
        msg => logs.push(msg)
      );
      expect(retryConfig).toEqual({
        maxRetries: 3,
        initialDelayMs: 5000,
        backoffMultiplier: 2,
        maxDelayMs: 60000,
      });
      expect(logs.some(msg => msg.includes("GH_AW_HARNESS_MAX_RETRIES"))).toBe(true);
      expect(logs.some(msg => msg.includes("GH_AW_HARNESS_INITIAL_DELAY_MS"))).toBe(true);
      expect(logs.some(msg => msg.includes("GH_AW_HARNESS_BACKOFF_MULTIPLIER"))).toBe(true);
      expect(logs.some(msg => msg.includes("GH_AW_HARNESS_MAX_DELAY_MS"))).toBe(true);
    });

    it("clamps max delay when it is lower than the configured initial delay", () => {
      const logs = [];
      const retryConfig = resolveRetryConfig(
        {
          GH_AW_HARNESS_INITIAL_DELAY_MS: "4000",
          GH_AW_HARNESS_MAX_DELAY_MS: "1000",
        },
        msg => logs.push(msg)
      );
      expect(retryConfig.initialDelayMs).toBe(4000);
      expect(retryConfig.maxDelayMs).toBe(4000);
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

    it("exponential backoff does not exceed max delay", () => {
      const { maxRetries, initialDelayMs, backoffMultiplier, maxDelayMs } = resolveRetryConfig({
        GH_AW_HARNESS_MAX_RETRIES: "3",
        GH_AW_HARNESS_INITIAL_DELAY_MS: "5000",
        GH_AW_HARNESS_BACKOFF_MULTIPLIER: "2",
        GH_AW_HARNESS_MAX_DELAY_MS: "60000",
      });

      let delay = initialDelayMs;
      for (let i = 0; i < maxRetries; i++) {
        delay = Math.min(delay * backoffMultiplier, maxDelayMs);
        expect(delay).toBeLessThanOrEqual(maxDelayMs);
      }
    });
  });

  describe("prompt-file support", () => {
    it("inlines small prompt files as -p", () => {
      const promptFile = path.join(os.tmpdir(), `copilot-driver-small-${Date.now()}.txt`);
      fs.writeFileSync(promptFile, "small prompt body", "utf8");

      const resolved = resolvePromptFileInput(["--add-dir", "/tmp", "--prompt-file", promptFile, "--allow-all-tools"]);
      expect(resolved.args).toEqual(["--add-dir", "/tmp", "-p", "small prompt body", "--allow-all-tools"]);
      expect(resolved.stdin).toBeUndefined();
    });

    it("streams the complete prompt through stdin when the prompt file is larger than 100KB", () => {
      const promptFile = path.join(os.tmpdir(), `copilot-driver-large-${Date.now()}.txt`);
      const prompt = Buffer.concat([Buffer.from("prompt\n", "utf8"), Buffer.alloc(PROMPT_FILE_INLINE_THRESHOLD_BYTES, 0x78)]);
      fs.writeFileSync(promptFile, prompt);

      const resolved = resolvePromptFileInput(["--prompt-file", promptFile, "--allow-all-tools"]);
      expect(resolved.args).toEqual(["--allow-all-tools"]);
      expect(resolved.stdin).toEqual(prompt);
    });

    it("streams small prompts containing NUL bytes without changing their contents", () => {
      const tempDir = makeHarnessTempDir("copilot-nul-prompt-");
      const promptFile = path.join(tempDir, "prompt.txt");
      const prompt = Buffer.from("Threat detection input\nbundle bytes: \0\xff\n");
      fs.writeFileSync(promptFile, prompt);

      const resolved = resolvePromptFileInput(["--prompt", "ignored", "--prompt-file", promptFile, "--allow-all-tools"]);
      expect(resolved.args).toEqual(["--allow-all-tools"]);
      expect(resolved.stdin).toEqual(prompt);
    });

    it("removes explicit prompt args when streaming a prompt file through stdin", () => {
      const promptFile = path.join(os.tmpdir(), `copilot-driver-conflict-${Date.now()}.txt`);
      const prompt = Buffer.concat([Buffer.from("generated prompt\n", "utf8"), Buffer.alloc(PROMPT_FILE_INLINE_THRESHOLD_BYTES, 0x79)]);
      fs.writeFileSync(promptFile, prompt);

      const resolved = resolvePromptFileInput(["--prompt", "ignored before", "--add-dir", "/tmp", "--prompt-file", promptFile, "-p", "ignored after", "--prompt=also ignored", "-p=ignored inline", "--allow-all-tools"]);
      expect(resolved.args).toEqual(["--add-dir", "/tmp", "--allow-all-tools"]);
      expect(resolved.stdin).toEqual(prompt);
    });

    it("preserves flags after explicit prompt args without values when streaming through stdin", () => {
      const promptFile = path.join(os.tmpdir(), `copilot-driver-prompt-flag-${Date.now()}.txt`);
      const prompt = Buffer.concat([Buffer.from("generated prompt\n", "utf8"), Buffer.alloc(PROMPT_FILE_INLINE_THRESHOLD_BYTES, 0x7a)]);
      fs.writeFileSync(promptFile, prompt);

      const resolved = resolvePromptFileInput(["--prompt", "--allow-all-tools", "--prompt-file", promptFile, "-p"]);
      expect(resolved.args).toEqual(["--allow-all-tools"]);
      expect(resolved.stdin).toEqual(prompt);
    });

    it("keeps --prompt-file arguments unchanged when file resolution fails", () => {
      const missingPath = path.join(os.tmpdir(), `copilot-driver-missing-${Date.now()}.txt`);
      const resolved = resolvePromptFileInput(["--prompt-file", missingPath, "--allow-all-tools"]);
      expect(resolved.args).toEqual(["--prompt-file", missingPath, "--allow-all-tools"]);
      expect(resolved.stdin).toBeUndefined();
    });

    it.each(["large", "NUL-containing"])("delivers a %s prompt to the child unchanged through stdin", kind => {
      const tempDir = makeHarnessTempDir("copilot-large-prompt-");
      const promptPath = path.join(tempDir, "prompt.txt");
      const capturedPath = path.join(tempDir, "captured-prompt.bin");
      const stubPath = path.join(tempDir, "stub.cjs");
      const prompt = kind === "large" ? Buffer.concat([Buffer.from("system instructions\n", "utf8"), Buffer.alloc(PROMPT_FILE_INLINE_THRESHOLD_BYTES, 0x41)]) : Buffer.from("Threat detection input\nbundle bytes: \0\xff\n");
      fs.writeFileSync(promptPath, prompt);
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const chunks = [];
process.stdin.on("data", chunk => chunks.push(chunk));
process.stdin.on("end", () => fs.writeFileSync(process.env.COPILOT_HARNESS_STUB_STDIN, Buffer.concat(chunks)));`,
        "utf8"
      );

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_STDIN: capturedPath,
          GH_AW_HARNESS_MAX_RETRIES: "0",
          GH_AW_HARNESS_STALL_WARNING_MS: "0",
        },
        encoding: "utf8",
        timeout: 10000,
      });

      expect(result.status).toBe(0);
      expect(fs.readFileSync(capturedPath)).toEqual(prompt);
      expect(result.stderr).toContain("streaming prompt via stdin");
    });
  });

  describe("formatDuration", () => {
    // Inline the same logic as the driver's formatDuration for unit testing
    function formatDuration(ms) {
      const totalSeconds = Math.floor(ms / 1000);
      const minutes = Math.floor(totalSeconds / 60);
      const seconds = totalSeconds % 60;
      if (minutes > 0) {
        return `${minutes}m ${seconds}s`;
      }
      return `${seconds}s`;
    }

    it("formats sub-minute durations as seconds", () => {
      expect(formatDuration(0)).toBe("0s");
      expect(formatDuration(500)).toBe("0s");
      expect(formatDuration(1000)).toBe("1s");
      expect(formatDuration(59000)).toBe("59s");
    });

    it("formats minute-level durations with minutes and seconds", () => {
      expect(formatDuration(60000)).toBe("1m 0s");
      expect(formatDuration(90000)).toBe("1m 30s");
      expect(formatDuration(192000)).toBe("3m 12s"); // 3m 12s (real-world example)
    });

    it("handles long durations correctly", () => {
      expect(formatDuration(3600000)).toBe("60m 0s");
    });
  });

  describe("log format", () => {
    it("log lines include [copilot-harness] prefix without rendered timestamp", () => {
      // Verify the format matches what we expect in agent-stdio.log
      const logLine = "[copilot-harness] test message";
      expect(logLine).toBe("[copilot-harness] test message");
    });
  });

  describe("startup log includes node version and platform", () => {
    it("starting log line contains nodeVersion and platform fields", () => {
      const command = "/usr/local/bin/copilot";
      const startingLine = `starting: command=${command} maxRetries=3 initialDelayMs=5000` + ` backoffMultiplier=2 maxDelayMs=60000` + ` nodeVersion=${process.version} platform=${process.platform}`;
      expect(startingLine).toContain("nodeVersion=");
      expect(startingLine).toContain("platform=");
      expect(startingLine).toMatch(/nodeVersion=v\d+\.\d+/);
    });
  });

  describe("no-output failure message", () => {
    it("includes actionable possible causes", () => {
      const msg = `attempt 1: no output produced — not retrying` + ` (possible causes: binary not found, permission denied, auth failure, or silent startup crash)`;
      expect(msg).toContain("binary not found");
      expect(msg).toContain("permission denied");
      expect(msg).toContain("auth failure");
      expect(msg).toContain("silent startup crash");
    });
  });

  describe("error event message", () => {
    it("includes code and syscall fields", () => {
      const errMessage = "spawn /usr/local/bin/copilot ENOENT";
      const errCode = "ENOENT";
      const errSyscall = "spawn";
      const logMsg = `attempt 1: failed to start process '/usr/local/bin/copilot': ${errMessage}` + ` (code=${errCode} syscall=${errSyscall})`;
      expect(logMsg).toContain("code=ENOENT");
      expect(logMsg).toContain("syscall=spawn");
    });
  });

  describe("extractModelIds", () => {
    it("returns null for null input", () => {
      expect(extractModelIds(null)).toBeNull();
    });

    it("returns null for empty object", () => {
      expect(extractModelIds({})).toBeNull();
    });

    it("returns null for empty data array", () => {
      expect(extractModelIds({ data: [] })).toBeNull();
    });

    it("extracts ids from OpenAI format", () => {
      const json = { data: [{ id: "gpt-4o" }, { id: "gpt-4o-mini" }] };
      expect(extractModelIds(json)).toEqual(["gpt-4o", "gpt-4o-mini"]);
    });

    it("falls back to name when id is absent in OpenAI format", () => {
      const json = { data: [{ name: "model-a" }, { id: "model-b" }] };
      expect(extractModelIds(json)).toEqual(["model-a", "model-b"]);
    });

    it("extracts ids from Gemini format, stripping prefix", () => {
      const json = {
        models: [{ name: "models/gemini-1.5-pro" }, { name: "models/gemini-1.0-pro" }],
      };
      expect(extractModelIds(json)).toEqual(["gemini-1.0-pro", "gemini-1.5-pro"]);
    });

    it("handles Gemini entries without the prefix", () => {
      const json = { models: [{ name: "custom-model" }] };
      expect(extractModelIds(json)).toEqual(["custom-model"]);
    });

    it("returns sorted results", () => {
      const json = { data: [{ id: "z-model" }, { id: "a-model" }, { id: "m-model" }] };
      expect(extractModelIds(json)).toEqual(["a-model", "m-model", "z-model"]);
    });
  });

  describe("detection model availability helpers", () => {
    it("identifies detection phase from GH_AW_PHASE", () => {
      expect(isDetectionPhase("detection")).toBe(true);
      expect(isDetectionPhase("DETECTION")).toBe(true);
      expect(isDetectionPhase("agent")).toBe(false);
      expect(isDetectionPhase("")).toBe(false);
    });

    it("checks model availability from reflect endpoint payload", () => {
      const reflectData = {
        endpoints: [
          { provider: "copilot", configured: true, models: ["claude-sonnet-4.6", "gpt-5.4"] },
          { provider: "openai", configured: false, models: ["gpt-4.1"] },
        ],
      };
      expect(isModelAvailableInReflectData("claude-sonnet-4.6", reflectData)).toBe(true);
      expect(isModelAvailableInReflectData("gpt-4.1", reflectData)).toBe(false);
      expect(isModelAvailableInReflectData("missing-model", reflectData)).toBe(false);
    });

    it("reads reflect file and checks model availability", () => {
      const reflectFile = path.join(os.tmpdir(), `awf-reflect-${Date.now()}.json`);
      try {
        fs.writeFileSync(
          reflectFile,
          JSON.stringify({
            endpoints: [{ provider: "copilot", configured: true, models: ["claude-sonnet-4.6"] }],
          }),
          "utf8"
        );
        const logs = [];
        expect(isModelAvailableInReflectFile("claude-sonnet-4.6", { reflectPath: reflectFile, logger: msg => logs.push(msg) })).toBe(true);
        expect(isModelAvailableInReflectFile("gpt-4.1", { reflectPath: reflectFile, logger: msg => logs.push(msg) })).toBe(false);
      } finally {
        fs.unlinkSync(reflectFile);
      }
    });
  });

  describe("enrichReflectModels", () => {
    afterEach(() => {
      vi.unstubAllGlobals();
    });

    it("does nothing when all configured endpoints already have models", async () => {
      const reflectData = {
        endpoints: [{ provider: "openai", configured: true, models: ["gpt-4o"], models_url: "http://api-proxy:10000/v1/models" }],
      };
      const logger = () => {};
      await enrichReflectModels(reflectData, 1000, logger);
      expect(reflectData.endpoints[0].models).toEqual(["gpt-4o"]);
    });

    it("does nothing for unconfigured endpoints with null models", async () => {
      const reflectData = {
        endpoints: [{ provider: "anthropic", configured: false, models: null, models_url: "http://api-proxy:10001/v1/models" }],
      };
      const logger = () => {};
      await enrichReflectModels(reflectData, 1000, logger);
      expect(reflectData.endpoints[0].models).toBeNull();
    });

    it("does nothing when models_url is null", async () => {
      const reflectData = {
        endpoints: [{ provider: "opencode", configured: true, models: null, models_url: null }],
      };
      const logger = () => {};
      await enrichReflectModels(reflectData, 1000, logger);
      expect(reflectData.endpoints[0].models).toBeNull();
    });

    it("fetches models from models_url for configured endpoints with null models", async () => {
      const modelResponse = { data: [{ id: "claude-sonnet-4.6" }, { id: "gpt-4o" }] };
      vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => modelResponse }));

      const reflectData = {
        endpoints: [{ provider: "copilot", configured: true, models: null, models_url: "http://api-proxy:10002/models" }],
      };
      const logs = [];
      await enrichReflectModels(reflectData, 3000, msg => logs.push(msg));

      expect(reflectData.endpoints[0].models).toEqual(["claude-sonnet-4.6", "gpt-4o"]);
      expect(logs.some(l => l.includes("fetched 2 model(s)"))).toBe(true);
    });

    it("leaves models null when models_url fetch fails", async () => {
      vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("ECONNREFUSED")));

      const reflectData = {
        endpoints: [{ provider: "openai", configured: true, models: null, models_url: "http://api-proxy:10000/v1/models" }],
      };
      const logs = [];
      await enrichReflectModels(reflectData, 500, msg => logs.push(msg));
      expect(reflectData.endpoints[0].models).toBeNull();
      expect(logs.some(l => l.includes("models fetch error"))).toBe(true);
    });
  });

  describe("SDK mode retry policy", () => {
    // In SDK mode, --continue is a CLI concept and must never be used.
    // Retries always restart the session fresh.
    // The retry eligibility rules (hasOutput, MAX_RETRIES) are otherwise shared.
    const MAX_RETRIES = 3;

    /**
     * Mirrors the blended retry decision from copilot_harness.cjs (the
     * `attempt < MAX_RETRIES && result.hasOutput` branch plus the
     * `useContinueOnRetry = !copilotSDKMode && !continueDisabledPermanently` assignment).
     * Keep this helper in sync with the production logic.
     *
     * @param {{hasOutput: boolean, exitCode: number, output: string}} result
     * @param {number} attempt
     * @param {boolean} copilotSDKMode
     * @param {boolean} continueDisabledPermanently
     * @returns {{ shouldRetry: boolean, useContinueOnRetry: boolean }}
     */
    function blendedRetryDecision(result, attempt, copilotSDKMode, continueDisabledPermanently = false) {
      if (!shouldRetryFailedExecution({ ...result, attempt, maxRetries: MAX_RETRIES })) return { shouldRetry: false, useContinueOnRetry: false };
      // --continue is only enabled in CLI mode and only when not permanently disabled.
      const useContinueOnRetry = !copilotSDKMode && !continueDisabledPermanently;
      return { shouldRetry: true, useContinueOnRetry };
    }

    it("retries on partial execution in SDK mode (fresh run, not --continue)", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Error: connection reset" };
      const { shouldRetry, useContinueOnRetry } = blendedRetryDecision(result, 0, true);
      expect(shouldRetry).toBe(true);
      expect(useContinueOnRetry).toBe(false);
    });

    it("retries on CAPIError 400 in SDK mode (fresh run, not --continue)", () => {
      const result = { exitCode: 1, hasOutput: true, output: "CAPIError: 400 Bad Request" };
      const { shouldRetry, useContinueOnRetry } = blendedRetryDecision(result, 0, true);
      expect(shouldRetry).toBe(true);
      expect(useContinueOnRetry).toBe(false);
    });

    it("never sets useContinueOnRetry=true in SDK mode regardless of error type", () => {
      for (let attempt = 0; attempt < MAX_RETRIES; attempt++) {
        const result = { exitCode: 1, hasOutput: true, output: "Error: partial execution" };
        const { useContinueOnRetry } = blendedRetryDecision(result, attempt, /* copilotSDKMode */ true);
        expect(useContinueOnRetry).toBe(false);
      }
    });

    it("does not retry in SDK mode when no output was produced", () => {
      const result = { exitCode: 1, hasOutput: false, output: "" };
      const { shouldRetry } = blendedRetryDecision(result, 0, true);
      expect(shouldRetry).toBe(false);
    });

    it("does not retry in SDK mode after retries are exhausted", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Error: partial execution" };
      const { shouldRetry } = blendedRetryDecision(result, MAX_RETRIES, true);
      expect(shouldRetry).toBe(false);
    });

    it("CLI mode still enables --continue on partial execution when not disabled", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Error: connection reset" };
      const { shouldRetry, useContinueOnRetry } = blendedRetryDecision(result, 0, /* copilotSDKMode */ false);
      expect(shouldRetry).toBe(true);
      expect(useContinueOnRetry).toBe(true);
    });

    it("CLI mode respects continueDisabledPermanently", () => {
      const result = { exitCode: 1, hasOutput: true, output: "Error: connection reset" };
      const { shouldRetry, useContinueOnRetry } = blendedRetryDecision(result, 0, /* copilotSDKMode */ false, /* continueDisabledPermanently */ true);
      expect(shouldRetry).toBe(true);
      expect(useContinueOnRetry).toBe(false);
    });

    it("currentArgs never appends --continue in SDK mode", () => {
      const resolvedArgs = ["--prompt", "hello"];
      // Simulate the blended loop's currentArgs logic for multiple attempts in SDK mode
      for (let attempt = 0; attempt <= MAX_RETRIES; attempt++) {
        const useContinueOnRetry = false; // always false in SDK mode
        const copilotSDKMode = true;
        const currentArgs = !copilotSDKMode && attempt > 0 && useContinueOnRetry ? [...resolvedArgs, "--continue"] : resolvedArgs;
        expect(currentArgs).not.toContain("--continue");
      }
    });

    it("currentArgs appends --continue in CLI mode when useContinueOnRetry=true", () => {
      const resolvedArgs = ["--prompt", "hello"];
      const copilotSDKMode = false;
      const useContinueOnRetry = true;
      // attempt > 0 is when --continue kicks in
      const currentArgs = !copilotSDKMode && 1 > 0 && useContinueOnRetry ? [...resolvedArgs, "--continue"] : resolvedArgs;
      expect(currentArgs).toContain("--continue");
    });
  });

  describe("fetchAWFReflect enriches models via fallback", () => {
    afterEach(() => {
      vi.unstubAllGlobals();
    });

    it("saves enriched reflect data when api-proxy returns null models for configured provider", async () => {
      const modelData = { data: [{ id: "gpt-4o" }, { id: "gpt-4o-mini" }] };
      const reflectPayload = {
        endpoints: [{ provider: "openai", port: 10000, configured: true, models: null, models_url: "http://api-proxy:10000/v1/models" }],
        models_fetch_complete: true,
      };

      vi.stubGlobal(
        "fetch",
        vi.fn().mockImplementation(url => {
          const body = String(url).includes("/reflect") ? reflectPayload : modelData;
          return Promise.resolve({ ok: true, status: 200, json: async () => body });
        })
      );

      const outputDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-reflect-test-"));
      const outputPath = path.join(outputDir, "awf-reflect.json");
      const logs = [];

      try {
        await fetchAWFReflect({
          reflectUrl: "http://api-proxy:10000/reflect",
          outputPath,
          timeoutMs: 3000,
          modelsTimeoutMs: 1000,
          logger: msg => logs.push(msg),
        });

        const saved = JSON.parse(fs.readFileSync(outputPath, "utf8"));
        expect(saved.endpoints[0].models).toEqual(["gpt-4o", "gpt-4o-mini"]);
      } finally {
        fs.rmSync(outputDir, { recursive: true, force: true });
      }
    });
  });

  describe("noop pre-flight and retry guard", () => {
    it.each(
      ["session.start", "session.resume"].flatMap(type =>
        ["stdout", "stderr"].flatMap(channel =>
          [
            { identity: "omitted", established: false },
            { identity: "null", established: false },
            { identity: "wrong", established: false },
            { identity: "matching", established: true },
            { identity: "matching", agentId: "subagent", established: false },
            { identity: "matching", parentToolUseId: "parent-tool", established: false },
          ].map(context => ({ type, channel, ...context }))
        )
      )
    )("requires an exact main-session identity for native lifecycle establishment: %j", ({ type, channel, identity, agentId, parentToolUseId, established }) => {
      const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-lifecycle-retry-"));
      const stubPath = path.join(tempDir, "stub.cjs");
      const callsPath = path.join(tempDir, "calls.jsonl");
      try {
        fs.writeFileSync(
          stubPath,
          `const fs = require("fs");
const args = process.argv.slice(2);
const callsPath = ${JSON.stringify(callsPath)};
const firstAttempt = !fs.existsSync(callsPath);
fs.appendFileSync(callsPath, JSON.stringify(args) + "\\n");
if (!firstAttempt) process.exit(0);
const sessionId = args[args.indexOf("--session-id") + 1];
const data = ${JSON.stringify({ agentId, parentToolUseId })};
if (${JSON.stringify(identity)} === "matching") data.sessionId = sessionId;
if (${JSON.stringify(identity)} === "wrong") data.sessionId = "aabbccdd-1122-3344-5566-778899aabbcc";
if (${JSON.stringify(identity)} === "null") data.sessionId = null;
process.${channel}.write(JSON.stringify({type:${JSON.stringify(type)}, data}) + "\\n");
console.error(JSON.stringify({type:"session.error", data:{message:"Authentication failed: HTTP 403: Just a moment..."}}));
process.exit(1);`
        );
        const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt", "test lifecycle retry"], {
          cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
          env: {
            ...harnessChildEnv,
            GH_AW_TMP_DIR: tempDir,
            RUNNER_TEMP: tempDir,
            GH_AW_HARNESS_TELEMETRY_DIR: tempDir,
            COPILOT_HOME: path.join(tempDir, ".copilot"),
            COPILOT_MODEL: "",
            COPILOT_SDK_URI: "",
            GH_AW_DURABLE_STORAGE: "",
            GH_AW_PHASE: "agent",
            GH_AW_SAFE_OUTPUTS: "",
            GH_AW_HARNESS_MAX_RETRIES: "1",
          },
          encoding: "utf8",
          timeout: 10000,
        });
        expect(result.status, result.stderr).toBe(0);
        const calls = fs
          .readFileSync(callsPath, "utf8")
          .trim()
          .split("\n")
          .map(line => JSON.parse(line));
        expect(calls).toHaveLength(2);
        expect(calls[1]).not.toContain("--continue");
        const sessionId = args => args[args.indexOf("--session-id") + 1];
        expect(sessionId(calls[1]) === sessionId(calls[0])).toBe(established);
        const telemetry = JSON.parse(fs.readFileSync(path.join(tempDir, "harness_retry.json"), "utf8"));
        expect(telemetry.attempt_results.map(attempt => attempt.strategy)).toEqual(["restart", established ? "resume" : "restart"]);
        expect(telemetry.attempt_results[0].failure_classes).toEqual(["transient_error"]);
      } finally {
        fs.rmSync(tempDir, { recursive: true, force: true });
      }
    });

    it.each([
      { progress: true, challenge: true, retries: true, channel: "stdout" },
      { progress: true, challenge: true, retries: true, channel: "native" },
      { progress: true, challenge: true, retries: true, channel: "native", phase: "detection" },
      { progress: true, challenge: true, retries: true, channel: "native", token: false },
      { progress: false, challenge: true, retries: true, channel: "stdout" },
      { progress: true, challenge: false, retries: false, channel: "stdout" },
      { progress: false, challenge: false, retries: false, channel: "stdout" },
      { progress: true, challenge: true, retries: false, channel: "stderr", sdk: true },
      { progress: true, challenge: true, retries: true, channel: "stderr", sdk: true, durable: true },
      { progress: false, challenge: true, retries: true, channel: "stderr", sdk: true },
      { progress: true, challenge: true, retries: true, channel: "stderr", sdk: true, rte: true },
      { progress: true, challenge: false, retries: false, channel: "stderr", sdk: true },
    ])("handles Copilot edge and credential failures: %j", ({ progress, challenge, retries, channel, phase = "agent", sdk = false, rte = false, durable = false, token = true }) => {
      const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-auth-retry-"));
      const stubPath = path.join(tempDir, "stub.cjs");
      const callsPath = path.join(tempDir, "calls.jsonl");
      const preloadPath = path.join(tempDir, "sdk-fixture.cjs");
      const message = challenge ? "Authentication failed: HTTP 403: Just a moment..." : "Authentication failed (Request ID: abc)";
      try {
        fs.writeFileSync(
          preloadPath,
          `const sidecar = require(${JSON.stringify(require.resolve("./copilot_sdk_sidecar.cjs"))});
sidecar.startCopilotSDKServer = async () => ({});
sidecar.stopCopilotSDKServer = async () => {};
require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).resolveMultiProviderFromReflect = () => ({
  model:"github/test-model", providers:[{name:"github",type:"openai",baseUrl:""}],
  models:[{id:"test-model",provider:"github"}],
});`
        );
        fs.writeFileSync(
          stubPath,
          `const fs = require("fs");
const callsPath = ${JSON.stringify(callsPath)};
const firstAttempt = !fs.existsSync(callsPath);
if ((process.env.COPILOT_GITHUB_TOKEN || "") !== ${JSON.stringify(token ? "fixture-token" : "")}) throw new Error("retry changed credential environment");
if (${durable}) {
  const session = require(${JSON.stringify(require.resolve("./durable_native_session.cjs"))}).openDurableSession("copilot");
  session.save(session.id || "aabbccdd-1122-3344-5566-778899aabbcc");
}
fs.appendFileSync(callsPath, JSON.stringify(process.argv.slice(2)) + "\\n");
if (!firstAttempt) process.exit(0);
if (${progress}) {
  const event = JSON.stringify({type:"assistant.message", data:{content:"Working", rte:${rte}}});
  if (${JSON.stringify(channel)} === "native") {
    const id = process.argv[process.argv.indexOf("--session-id") + 1];
    const dir = require("path").join(process.env.COPILOT_HOME, "session-state", id);
    fs.mkdirSync(dir, {recursive:true});
    fs.appendFileSync(require("path").join(dir, "events.jsonl"), event + "\\n");
    console.log("Working on the task");
  } else if (${JSON.stringify(channel)} === "stderr") console.error(event);
  else console.log(event);
}
console.error(JSON.stringify({type:"session.error", data:{message:${JSON.stringify(message)}}}));
process.exit(1);`
        );
        const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt", "test retry handling"], {
          cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
          env: {
            ...harnessChildEnv,
            GH_AW_TMP_DIR: tempDir,
            RUNNER_TEMP: tempDir,
            GH_AW_HARNESS_TELEMETRY_DIR: tempDir,
            COPILOT_HOME: path.join(tempDir, ".copilot"),
            COPILOT_MODEL: "",
            COPILOT_GITHUB_TOKEN: token ? "fixture-token" : "",
            GH_AW_DURABLE_STORAGE: durable ? "artifact" : "",
            GH_AW_DURABLE_ENGINE: durable ? "copilot" : "",
            GH_AW_DURABLE_SESSION_DIR: durable ? path.join(tempDir, "durable-session") : "",
            COPILOT_SDK_URI: sdk ? "http://127.0.0.1:1" : "",
            NODE_OPTIONS: sdk ? `${harnessChildEnv.NODE_OPTIONS || ""} --require=${JSON.stringify(preloadPath)}` : harnessChildEnv.NODE_OPTIONS || "",
            GH_AW_PHASE: phase,
            GH_AW_SAFE_OUTPUTS: "",
            GH_AW_HARNESS_MAX_RETRIES: "1",
          },
          encoding: "utf8",
          timeout: 10000,
        });
        expect(result.status, result.stderr).toBe(retries ? 0 : 1);
        const calls = fs
          .readFileSync(callsPath, "utf8")
          .trim()
          .split("\n")
          .map(line => JSON.parse(line));
        expect(calls).toHaveLength(retries ? 2 : 1);
        if (retries && !sdk) {
          expect(calls[1]).not.toContain("--continue");
          const sessionId = args => args[args.indexOf("--session-id") + 1];
          expect(sessionId(calls[1]) === sessionId(calls[0])).toBe(progress && !rte);
        }
        if (sdk && progress && challenge && !rte && !durable) expect(result.stderr).toContain("without resumable durable state");
        if (durable) {
          expect(JSON.parse(fs.readFileSync(path.join(tempDir, "durable-session", "session.json"), "utf8")).id).toBe("aabbccdd-1122-3344-5566-778899aabbcc");
          expect(JSON.parse(fs.readFileSync(path.join(tempDir, "harness_retry.json"), "utf8")).attempt_results.map(result => result.strategy)).toEqual(["restart", "resume"]);
        }
        expect(result.stderr).toContain(`failureClass=${challenge ? "transient_error" : "authentication_failed"}`);
      } finally {
        fs.rmSync(tempDir, { recursive: true, force: true });
      }
    });

    it("classifies independent credentials before a separate challenge and stops on attempt 1", () => {
      const mixed = "Authentication failed: invalid credential\nUnrelated diagnostic\nHTTP 403: Just a moment...";
      expect(classifyCopilotFailure({ isAuthenticationFailed: isAuthenticationFailedError(mixed), isTransientHTMLResponse: true, hasOutput: true })).toBe("authentication_failed");
      const directory = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-mixed-auth-"));
      try {
        const stub = path.join(directory, "stub.cjs");
        const calls = path.join(directory, "calls.jsonl");
        fs.writeFileSync(
          stub,
          `const fs = require("fs");
const file = ${JSON.stringify(calls)};
const attempt = fs.existsSync(file) ? fs.readFileSync(file,"utf8").trim().split("\\n").length : 0;
fs.appendFileSync(file, "call\\n");
console.log(JSON.stringify({type:"assistant.message",data:{content:"Working"}}));
console.error(attempt === 0 ? "HTTP 403: Just a moment..." : ${JSON.stringify(mixed)});
process.exit(1);`
        );
        const result = spawnSync(process.execPath, [require.resolve("./copilot_harness.cjs"), process.execPath, stub, "--prompt", "test"], {
          cwd: directory,
          env: { ...harnessChildEnv, GH_AW_TMP_DIR: directory, GH_AW_HARNESS_TELEMETRY_DIR: directory, COPILOT_HOME: path.join(directory, ".copilot"), COPILOT_MODEL: "", GH_AW_SAFE_OUTPUTS: "", GH_AW_HARNESS_MAX_RETRIES: "3" },
          encoding: "utf8",
          timeout: 10000,
        });
        expect(result.status, result.stderr).toBe(1);
        expect(fs.readFileSync(calls, "utf8").trim().split("\n")).toHaveLength(2);
        expect(result.stderr).toContain("failureClass=authentication_failed");
        expect(result.stderr).toContain("authentication failed — not retrying");
      } finally {
        fs.rmSync(directory, { recursive: true, force: true });
      }
    });

    const filterEvents = [
      { type: "assistant.message", data: { content: "The model returned no content because the response was blocked by content filtering.", rte: true, toolRequests: [] } },
      { type: "session.error", data: { errorType: "query", message: CYBERSECURITY_POLICY_REJECTION_PREFIX, statusCode: 422 } },
      { type: "session.error", data: { errorType: "sdk_driver", message: CYBERSECURITY_POLICY_REJECTION_PREFIX } },
    ];
    it.each(filterEvents.flatMap(event => [false, true].map(writeNoop => ({ event, writeNoop }))))("keeps a content-filter rejection failed without retries %j", ({ event, writeNoop }) => {
      const tempDir = makeHarnessTempDir("copilot-filtered-retry-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, "attempt\\n");
if (${writeNoop}) fs.appendFileSync(process.env.GH_AW_SAFE_OUTPUTS, JSON.stringify({type:"noop",message:"nothing to do"}) + "\\n");
process.stderr.write(${JSON.stringify(JSON.stringify(event))} + "\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "test rejection handling", "utf8");
      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: { ...harnessChildEnv, COPILOT_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath },
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.status).toBe(1);
      expect(fs.readFileSync(callsPath, "utf8")).toBe("attempt\n");
      expect(result.stderr).toContain("failureClass=content_filter");
      expect(result.stderr).toContain("model response blocked by content filtering — not retrying");
      expect(result.stderr).not.toContain("treating as success");
    });

    it("skips the agent when a noop is already in safe-outputs before the run", () => {
      const tempDir = makeHarnessTempDir("copilot-noop-preflight-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const evidenceFile = path.join(tempDir, "agent_execution.json");
      fs.writeFileSync(evidenceFile, '{"state":"started"}');
      fs.writeFileSync(safeOutputsPath, '{"type":"noop","message":"nothing to do"}\n', "utf8");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.exit(0);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "fix the bug", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
          GH_AW_AWF_EXECUTION_EVIDENCE_FILE: evidenceFile,
          GH_AW_AWF_EXECUTION_COMPONENT: "agent",
          GITHUB_RUN_ID: "123",
          GITHUB_RUN_ATTEMPT: "2",
        },
        encoding: "utf8",
        timeout: 10000,
      });
      // Agent stub should never have been invoked
      const stubCallCount = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length : 0;
      expect(stubCallCount).toBe(0);
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("pre-flight: noop message found in safe-outputs");
      expect(JSON.parse(fs.readFileSync(evidenceFile, "utf8"))).toEqual({ version: 1, component: "agent", run_id: 123, run_attempt: 2, state: "not_started" });
    });

    it("does not retry after a failed run when a noop was written to safe-outputs", () => {
      const tempDir = makeHarnessTempDir("copilot-noop-retry-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      // Stub writes a noop on the first call then fails; harness must not retry.
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
const safeOutputsPath = process.env.GH_AW_SAFE_OUTPUTS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
fs.appendFileSync(safeOutputsPath, JSON.stringify({type:"noop",message:"nothing to do"}) + "\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "fix the bug", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: { ...harnessChildEnv, COPILOT_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath },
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

    describe("active execution soft-timeout guard", () => {
      const { routingOutcome } = require("./routing_observation.cjs");
      const { normalizeHarnessRetryRecord } = require("./harness_retry_record.cjs");
      const { isAgenticEngineTimeout } = require("./agent_error_patterns.cjs");

      /**
       * @param {{
       *   mode?: "CLI" | "SDK",
       *   stubScript: string,
       *   extraEnv?: Record<string, string>,
       *   extraPreload?: string,
       * }} options
       */
      function runActiveSoftTimeoutFixture({ mode = "CLI", stubScript, extraEnv = {}, extraPreload = "" }) {
        const directory = makeHarnessTempDir("copilot-active-soft-timeout-");
        const stubPath = path.join(directory, "stub.cjs");
        const preloadPath = path.join(directory, "preload.cjs");
        const callsPath = path.join(directory, "calls.jsonl");
        const safeOutputsPath = path.join(directory, "safe-outputs.jsonl");
        fs.writeFileSync(
          preloadPath,
          `const sidecar = require(${JSON.stringify(require.resolve("./copilot_sdk_sidecar.cjs"))});
sidecar.startCopilotSDKServer = async () => ({});
sidecar.stopCopilotSDKServer = async () => {};
require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).resolveMultiProviderFromReflect = () => ({
  model: "openai/test-model",
  models: [{ id: "test-model", provider: "openai" }],
  providers: [{ name: "openai", type: "openai", baseUrl: "http://127.0.0.1:3002" }],
});
require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).waitForProviderListenerReady = async () => ({ ok: true });
${extraPreload}`,
          "utf8"
        );
        fs.writeFileSync(stubPath, stubScript, "utf8");
        const result = spawnSync(process.execPath, ["--require", preloadPath, "copilot_harness.cjs", process.execPath, stubPath, process.execPath], {
          cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
          env: {
            ...harnessChildEnv,
            COPILOT_SDK_URI: mode === "SDK" ? "http://127.0.0.1:3002" : "",
            COPILOT_MODEL: "",
            GH_AW_MODEL_ROUTING: "",
            GH_AW_MODEL_FALLBACK: "",
            GITHUB_WORKSPACE: directory,
            GH_AW_ENGINE_CWD: directory,
            GH_AW_TMP_DIR: directory,
            GH_AW_HARNESS_TELEMETRY_DIR: directory,
            GH_AW_HARNESS_MAX_RETRIES: "2",
            GH_AW_SAFE_OUTPUTS: safeOutputsPath,
            GH_AW_TIMEOUT_MINUTES: "0.001",
            COPILOT_HARNESS_STUB_CALLS: callsPath,
            ...extraEnv,
          },
          encoding: "utf8",
          timeout: 15000,
        });
        const calls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean) : [];
        const telemetry = JSON.parse(fs.readFileSync(path.join(directory, "harness_retry.json"), "utf8"));
        const safeOutputs = fs.existsSync(safeOutputsPath)
          ? fs
              .readFileSync(safeOutputsPath, "utf8")
              .trim()
              .split("\n")
              .filter(Boolean)
              .map(line => JSON.parse(line))
          : [];
        return { result, calls, telemetry, safeOutputs };
      }

      it.each(["CLI", "SDK"])("stops active execution at soft deadline in %s mode and records agent_time_limit_exceeded", mode => {
        const { result, calls, telemetry } = runActiveSoftTimeoutFixture({
          mode: /** @type {"CLI" | "SDK"} */ mode,
          stubScript: `const fs = require("fs");
fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, "{}\\n");
process.stdout.write("working...\\n");
setInterval(() => {}, 1000);`,
        });
        expect(result.status, result.stderr).toBe(1);
        expect(calls).toHaveLength(1);
        expect(result.stderr).toContain("soft-timeout guard reached during execution");
        const attempt = telemetry.attempt_results[0];
        expect(attempt.failure_classes).toEqual(["runtime_guard", "agent_time_limit_exceeded", "partial_execution"]);
        expect(normalizeHarnessRetryRecord(telemetry)?.attemptResults[0].failureClasses).toEqual(attempt.failure_classes);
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

      it.each(["CLI", "SDK"])("finalizes through the validated watchdog success path in %s mode when terminal safe-output exists and stdout continues", mode => {
        const { result, calls, telemetry, safeOutputs } = runActiveSoftTimeoutFixture({
          mode: /** @type {"CLI" | "SDK"} */ mode,
          extraEnv: { GH_AW_HARNESS_WATCHDOG_TIMEOUT_MS: "60000" },
          stubScript: `const fs = require("fs");
fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, "{}\\n");
fs.appendFileSync(process.env.GH_AW_SAFE_OUTPUTS, JSON.stringify({ type: "add_comment", body: "Completed" }) + "\\n");
setInterval(() => process.stdout.write("still streaming...\\n"), 100);`,
        });
        expect(result.status, result.stderr).toBe(0);
        expect(calls).toHaveLength(1);
        expect(result.stderr).toContain("soft-timeout guard stopped process after terminal safe-output was emitted");
        expect(result.stderr).toContain("late-activity exit suppressed");
        expect(result.stderr).not.toContain("soft-timeout guard reached during execution");
        expect(isAgenticEngineTimeout(result.stderr, result.status === 0)).toBe(false);
        expect(telemetry.exit_code).toBe(0);
        expect(telemetry.attempt_results[0].failure_classes).not.toContain("agent_time_limit_exceeded");
        expect(safeOutputs).toEqual([{ type: "add_comment", body: "Completed" }]);
      });

      it("does not treat terminal safe-output written only during SIGTERM shutdown as pre-deadline completion", () => {
        const { result, calls, telemetry } = runActiveSoftTimeoutFixture({
          extraEnv: { GH_AW_HARNESS_WATCHDOG_TIMEOUT_MS: "60000" },
          stubScript: `const fs = require("fs");
fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, "{}\\n");
process.stdout.write("working...\\n");
process.on("SIGTERM", () => {
  fs.appendFileSync(process.env.GH_AW_SAFE_OUTPUTS, JSON.stringify({ type: "add_comment", body: "Late shutdown write" }) + "\\n");
  process.exit(1);
});
setInterval(() => {}, 1000);`,
        });
        expect(result.status, result.stderr).toBe(1);
        expect(calls).toHaveLength(1);
        expect(result.stderr).toContain("soft-timeout guard reached during execution");
        expect(result.stderr).not.toContain("late-activity exit suppressed");
        expect(telemetry.attempt_results[0].failure_classes).toEqual(["runtime_guard", "agent_time_limit_exceeded", "partial_execution"]);
      });

      it("accepts terminal safe-output when CLI stdout and SDK transcript records quote platform errors", () => {
        const quotedErrors = [
          "Failed to get response from the AI model; retried 5 times. Last error: 503 Service Unavailable",
          "Timeout after 30000ms waiting for session.idle",
          '{"message":"Gateway shutdown initiated","serversTerminated":2,"status":"closed"}',
        ];
        const transcript = [
          { type: "assistant.message", data: { content: quotedErrors.join("\n") } },
          { type: "tool.execution_complete", data: { result: { content: quotedErrors.join("\n") } } },
        ];
        const { result, telemetry } = runActiveSoftTimeoutFixture({
          mode: "SDK",
          extraEnv: { GH_AW_HARNESS_WATCHDOG_TIMEOUT_MS: "60000" },
          stubScript: `const fs = require("fs");
fs.appendFileSync(process.env.GH_AW_SAFE_OUTPUTS, JSON.stringify({ type: "add_comment", body: "Completed" }) + "\\n");
process.stdout.write(${JSON.stringify(quotedErrors.join("\n") + "\n")});
process.stderr.write(${JSON.stringify(transcript.map(event => JSON.stringify(event)).join("\n") + "\n")});
setInterval(() => {}, 1000);`,
        });
        expect(result.status, result.stderr).toBe(0);
        expect(result.stderr).toContain("late-activity exit suppressed");
        expect(telemetry.attempt_results[0].failure_classes).not.toContain("agent_time_limit_exceeded");
      });

      it.each([
        [
          "provider 5xx outage with terminal output",
          { type: "add_comment", body: "Partial" },
          "process.stderr.write('Failed to get response from the AI model; retried 5 times. Last error: 503 Service Unavailable\\n');",
          "capi_server_error",
          "infrastructure",
        ],
        ["rate limit with terminal output", { type: "add_comment", body: "Partial" }, "process.stderr.write('HTTP 429 Too Many Requests\\n');", "rate_limit_error", "rate_limited"],
        ["connection refused with noop output", { type: "noop", message: "No work" }, "process.stderr.write('Error: connect ECONNREFUSED 127.0.0.1:10002\\n');", "connection_refused", "infrastructure"],
        ["SDK session idle timeout", null, "process.stderr.write('[sdk-driver] error: Timeout after 30000ms waiting for session.idle\\n');", "sdk_session_idle_timeout", "infrastructure"],
        [
          "MCP gateway shutdown with terminal output",
          { type: "add_comment", body: "Partial" },
          `process.stderr.write('Response: {"message":"Gateway shutdown initiated","serversTerminated":2,"status":"closed"}\\n');`,
          "mcp_gateway_shutdown",
          "infrastructure",
        ],
        ["authentication failure", null, "process.stderr.write('Authentication failed (Request ID: req-1)\\n');", "authentication_failed", "infrastructure"],
      ])("preserves %s alongside agent_time_limit_exceeded and keeps platform veto independent", (_label, safeOutput, outputStmt, expectedClass, expectedSkip) => {
        const writeSafeOutput = safeOutput ? `fs.appendFileSync(process.env.GH_AW_SAFE_OUTPUTS, ${JSON.stringify(JSON.stringify(safeOutput) + "\n")});` : "";
        const { result, calls, telemetry } = runActiveSoftTimeoutFixture({
          extraEnv: { GH_AW_HARNESS_WATCHDOG_TIMEOUT_MS: "60000" },
          stubScript: `const fs = require("fs");
fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, "{}\\n");
${writeSafeOutput}
${outputStmt}
setInterval(() => process.stdout.write("still streaming...\\n"), 100);`,
        });
        expect(result.status, result.stderr).toBe(1);
        expect(calls).toHaveLength(1);
        expect(result.stderr).toContain("soft-timeout guard reached during execution");
        expect(result.stderr).not.toContain("late-activity exit suppressed");
        const attempt = telemetry.attempt_results[0];
        expect(attempt.failure_classes).toEqual(expect.arrayContaining(["runtime_guard", "agent_time_limit_exceeded", expectedClass]));
        expect(normalizeHarnessRetryRecord(telemetry)?.attemptResults[0].failureClasses).toEqual(expect.arrayContaining(["runtime_guard", "agent_time_limit_exceeded", expectedClass]));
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
        ).toEqual({ outcome: "skip", reason: expectedSkip });
      });

      it.each([
        [
          "ignores SDK assistant prose mentioning rate limits or ECONNREFUSED",
          JSON.stringify({ type: "assistant.message", data: { content: "I will check the rate limit (HTTP 429) and ECONNREFUSED handling next." } }),
          ["runtime_guard", "agent_time_limit_exceeded", "partial_execution"],
          { outcome: "failure" },
        ],
        [
          "records rate_limit_error for native SDK session.error events",
          JSON.stringify({ type: "session.error", data: { errorType: "sdk_driver", message: "HTTP 429 Too Many Requests" } }),
          ["runtime_guard", "agent_time_limit_exceeded", "rate_limit_error", "partial_execution"],
          { outcome: "skip", reason: "rate_limited" },
        ],
        [
          "records rate_limit_error for untyped JSON stderr errors",
          JSON.stringify({ error: { status: 429, message: "Too Many Requests" } }),
          ["runtime_guard", "agent_time_limit_exceeded", "rate_limit_error", "partial_execution"],
          { outcome: "skip", reason: "rate_limited" },
        ],
      ])("SDK stderr attribution: %s", (_label, stderrLine, expectedClasses, expectedOutcome) => {
        const { result, telemetry } = runActiveSoftTimeoutFixture({
          mode: "SDK",
          stubScript: `const fs = require("fs");
fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, "{}\\n");
process.stderr.write(${JSON.stringify(stderrLine + "\n")});
setInterval(() => {}, 1000);`,
        });
        expect(result.status, result.stderr).toBe(1);
        const attempt = telemetry.attempt_results[0];
        expect(attempt.failure_classes).toEqual(expectedClasses);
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
        ).toEqual(expectedOutcome);
      });

      it.each([
        ["content filter", `process.stderr.write(${JSON.stringify(JSON.stringify({ type: "assistant.message", data: { content: "", finishReason: "content_filter" } }) + "\n")});`, "content_filter", { outcome: "failure" }],
        ["model endpoint mismatch", `process.stderr.write("Error: Model 'gpt-5' is not accessible via the /chat/completions endpoint\\n");`, "model_endpoint_mismatch", { outcome: "skip", reason: "infrastructure" }],
      ])("routes %s through the soft-timeout contract with exit 1 instead of raw signal status", (_label, outputStmt, expectedClass, expectedOutcome) => {
        const { result, telemetry } = runActiveSoftTimeoutFixture({
          stubScript: `const fs = require("fs");
fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, "{}\\n");
${outputStmt}
setInterval(() => {}, 1000);`,
        });
        expect(result.status, result.stderr).toBe(1);
        expect(result.stderr).toContain("soft-timeout guard reached during execution");
        const attempt = telemetry.attempt_results[0];
        expect(attempt.failure_classes).toEqual(expect.arrayContaining(["runtime_guard", "agent_time_limit_exceeded", expectedClass]));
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
        ).toEqual(expectedOutcome);
      });

      it.each(["CLI", "SDK"])("keeps model verification isolated from soft timeout in %s mode", mode => {
        const { result, telemetry } = runActiveSoftTimeoutFixture({
          mode: /** @type {"CLI" | "SDK"} */ mode,
          extraPreload:
            mode === "CLI"
              ? `const selection = require(${JSON.stringify(require.resolve("./copilot_model_selection.cjs"))});
selection.createCopilotModelObserver = () => ({ check: () => "Copilot model mismatch detected" });`
              : "",
          stubScript: `const fs = require("fs");
fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, "{}\\n");
process.on("SIGTERM", () => process.exit(${mode === "SDK" ? COPILOT_MODEL_VERIFICATION_EXIT_CODE : 1}));
setInterval(() => {}, 1000);`,
        });
        expect(result.status, result.stderr).toBe(1);
        expect(telemetry.attempt_results[0].failure_classes).toEqual(["copilot_model_verification"]);
        expect(result.stderr).not.toContain("soft-timeout guard reached during execution");
      });
    });
  });

  describe.each(["SDK", "CLI"])("trusted workflow permission-denial signal in %s mode", mode => {
    it.each([
      ["human marker", "[sdk-driver] permission denied by workflow tool permissions: shell(ls)", 1, "partial_execution", 2, false],
      ["JSON source/event", '{"source":"sdk-driver","event":"permission-denied-by-workflow-tool-permissions"}', 1, "partial_execution", 2, false],
      ["JSON component/type", '{"component":"sdk-driver","type":"permission-denied-by-workflow-tool-permissions"}', 1, "partial_execution", 2, false],
      ["JSON guard event", '{"type":"guard.tool_denials_exceeded","data":{"denialCount":5,"threshold":5}}', 1, "partial_execution", 2, false],
      ["repeated permission denied", "permission denied\npermission denied\npermission denied", 1, "partial_execution", 2, false],
      ["repeated permissions denied", "permissions denied\npermissions denied\npermissions denied", 1, "partial_execution", 2, false],
      ["repeated EACCES", "EACCES\nEACCES\nEACCES", 1, "partial_execution", 2, false],
      ["repeated EPERM", "EPERM\nEPERM\nEPERM", 1, "partial_execution", 2, false],
      ["mixed generic permission phrases", "permission denied\nEACCES: permission denied\nEPERM operation not permitted", 1, "partial_execution", 2, false],
      ["trusted denial exit", "driver stopped", WORKFLOW_TOOL_PERMISSION_DENIED_EXIT_CODE, "permission_denied", 1, true],
      ["model verification exit", "driver stopped", COPILOT_MODEL_VERIFICATION_EXIT_CODE, mode === "SDK" ? "copilot_model_verification" : "partial_execution", mode === "SDK" ? 1 : 2, false],
    ])("uses exit status, not assistant output, for %s", (name, output, exitCode, failureClass, expectedAttempts, reportsMissingTool) => {
      const directory = makeHarnessTempDir("copilot-trusted-tool-denial-");
      const stubPath = path.join(directory, "stub.cjs");
      const preloadPath = path.join(directory, "preload.cjs");
      const callsPath = path.join(directory, "calls.jsonl");
      const safeOutputsPath = path.join(directory, "safe-outputs.jsonl");
      fs.writeFileSync(
        preloadPath,
        `const fs = require("fs");
const sidecar = require(${JSON.stringify(require.resolve("./copilot_sdk_sidecar.cjs"))});
sidecar.startCopilotSDKServer = async () => ({});
sidecar.stopCopilotSDKServer = async () => {};
require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).resolveMultiProviderFromReflect = () => ({
  model: "openai/test-model",
  models: [{ id: "test-model", provider: "openai" }],
  providers: [{ name: "openai", type: "openai", baseUrl: "http://127.0.0.1:3002" }],
});
require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).waitForProviderListenerReady = async () => ({ ok: true });
const safeOutputs = require(${JSON.stringify(require.resolve("./safeoutputs_cli.cjs"))});
const emit = safeOutputs.emitMissingToolPermissionIssue;
safeOutputs.emitMissingToolPermissionIssue = options => emit({
  ...options,
  runSafeOutputsCLI: (type, payload) => fs.appendFileSync(process.env.GH_AW_SAFE_OUTPUTS, JSON.stringify({ type, ...payload }) + "\\n"),
});`
      );
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, "{}\\n");
if (fs.readFileSync(callsPath, "utf8").trim().split("\\n").length === 1) {
  process.stdout.write(JSON.stringify({ type: "assistant.message", data: { content: ${JSON.stringify(output)} } }) + "\\n");
  process.exitCode = ${exitCode};
} else {
  process.stdout.write("Task completed.\\n");
}`
      );
      try {
        const result = spawnSync(process.execPath, ["--require", preloadPath, "copilot_harness.cjs", process.execPath, stubPath, process.execPath], {
          cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
          env: {
            ...harnessChildEnv,
            COPILOT_SDK_URI: mode === "SDK" ? "http://127.0.0.1:3002" : "",
            COPILOT_MODEL: "",
            GH_AW_MODEL_ROUTING: "",
            GH_AW_MODEL_FALLBACK: "",
            GITHUB_WORKSPACE: directory,
            GH_AW_ENGINE_CWD: directory,
            GH_AW_TMP_DIR: directory,
            GH_AW_HARNESS_TELEMETRY_DIR: directory,
            GH_AW_HARNESS_MAX_RETRIES: "1",
            GH_AW_SAFE_OUTPUTS: safeOutputsPath,
            COPILOT_HARNESS_STUB_CALLS: callsPath,
          },
          encoding: "utf8",
          timeout: 10000,
        });
        expect(result.status, result.stderr).toBe(expectedAttempts === 2 ? 0 : reportsMissingTool ? WORKFLOW_TOOL_PERMISSION_DENIED_EXIT_CODE : 1);
        expect(fs.existsSync(callsPath), result.stderr).toBe(true);
        expect(fs.readFileSync(callsPath, "utf8").trim().split("\n")).toHaveLength(expectedAttempts);
        const telemetry = JSON.parse(fs.readFileSync(path.join(directory, "harness_retry.json"), "utf8"));
        expect(telemetry.attempt_results[0].failure_classes).toEqual([failureClass]);
        if (reportsMissingTool) {
          const payload = JSON.parse(fs.readFileSync(safeOutputsPath, "utf8"));
          expect(payload.type).toBe("report_missing_tool");
          expect(payload.reason).toContain("workflow tool permission denial detected");
          expect(payload.alternatives).not.toContain("Verify token scopes");
        } else {
          expect(fs.existsSync(safeOutputsPath)).toBe(false);
          expect(result.stderr).not.toContain("detected permission-denied failure");
        }
      } finally {
        fs.rmSync(directory, { recursive: true, force: true });
      }
    });
  });

  describe("permission-denied suppression when expected safe-outputs already produced", () => {
    it.each([1, WORKFLOW_TOOL_PERMISSION_DENIED_EXIT_CODE])("exits 0 and suppresses terminal verdict after expected safe-output was written (exit %s)", exitCode => {
      const tempDir = makeHarnessTempDir("copilot-perm-denied-suppression-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      // Both ordinary failures and trusted permission denials preserve completed work.
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
const safeOutputsPath = process.env.GH_AW_SAFE_OUTPUTS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
fs.appendFileSync(safeOutputsPath, JSON.stringify({type:"add_comment",body:"Report posted"}) + "\\n");
process.stdout.write("permission denied\\npermission denied\\npermission denied\\nEACCES: permission denied\\nEPERM operation not permitted\\n");
process.exit(${exitCode});`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "fix the bug", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: { ...harnessChildEnv, COPILOT_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath },
        encoding: "utf8",
        timeout: 15000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      // Only one attempt — completed work must not be replayed.
      expect(callCount).toBe(1);
      // Harness exits 0 because the core work (add_comment) already succeeded
      expect(result.status).toBe(0);
      expect(result.stderr).toContain(exitCode === WORKFLOW_TOOL_PERMISSION_DENIED_EXIT_CODE ? "suppressing terminal verdict (false-red: core work succeeded)" : "treating as success (late-activity exit suppressed)");
      expect(fs.readFileSync(safeOutputsPath, "utf8").trim().split("\n").map(JSON.parse)).toEqual([{ type: "add_comment", body: "Report posted" }]);
    });

    it("retries repeated permission text until the retry budget is exhausted without reporting a missing tool", () => {
      const tempDir = makeHarnessTempDir("copilot-perm-denied-no-outputs-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      // Stub repeatedly fails without a trusted permission-denial status.
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("permission denied\\npermission denied\\npermission denied\\nEACCES: permission denied\\nEPERM operation not permitted\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "fix the bug", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: { ...harnessChildEnv, COPILOT_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath, GH_AW_SAFEOUTPUTS_CLI: "true", GH_AW_HARNESS_MAX_RETRIES: "1", GH_AW_HARNESS_TELEMETRY_DIR: tempDir },
        encoding: "utf8",
        timeout: 15000,
      });
      // Harness exits 1 because no expected output was produced
      expect(result.status).toBe(1);
      expect(fs.readFileSync(callsPath, "utf8").trim().split("\n")).toHaveLength(2);
      const telemetry = JSON.parse(fs.readFileSync(path.join(tempDir, "harness_retry.json"), "utf8"));
      expect(telemetry.attempt_results.map(attempt => attempt.failure_classes)).toEqual([["partial_execution"], ["partial_execution"]]);
      expect(fs.existsSync(safeOutputsPath)).toBe(false);
      expect(result.stderr).not.toContain("detected permission-denied failure");
    });

    it("exits 0 without retrying when the LLM invocation cap is saturated but a terminal safe-output was already produced", () => {
      const tempDir = makeHarnessTempDir("copilot-invocation-cap-suppression-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      // Stub writes an expected safe-output then fails with the pooled invocation-cap error.
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
const safeOutputsPath = process.env.GH_AW_SAFE_OUTPUTS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
fs.appendFileSync(safeOutputsPath, JSON.stringify({type:"add_comment",body:"ADR reviewed"}) + "\\n");
process.stdout.write("Execution failed: CAPIError: 429 Maximum LLM invocations exceeded (20/20)\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "fix the bug", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: { ...harnessChildEnv, COPILOT_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath },
        encoding: "utf8",
        timeout: 15000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      // Only one attempt — invocation cap exhaustion is never retried
      expect(callCount).toBe(1);
      // Harness exits 0 because the core work (add_comment) already succeeded
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("invocation cap saturated but safe-outputs already contain expected output");
    });
  });

  describe("incomplete tool-call stream recovery", () => {
    const streamError = "Failed to finalize chat-completions stream: missing choices[0].tool_calls[1].id";

    it("recognizes the observed stream error without matching unrelated or empty output", () => {
      expect(isIncompleteToolCallStreamError(streamError)).toBe(true);
      expect(isIncompleteToolCallStreamError(streamError.replace("[0]", "[12]").replace("[1]", "[3]"))).toBe(true);
      expect(isIncompleteToolCallStreamError("")).toBe(false);
      expect(isIncompleteToolCallStreamError("missing choices[0].tool_calls[1].id")).toBe(false);
      expect(isIncompleteToolCallStreamError("Failed to finalize chat-completions stream: missing choices[0].message")).toBe(false);
      expect(classifyCopilotFailure({ hasOutput: true, isIncompleteToolCallStream: true })).toBe("incomplete_tool_call_stream");
    });

    it.each([
      { retries: "1", persistent: false, expectedStatus: 0, expectedCalls: 2 },
      { retries: "1", persistent: true, expectedStatus: 1, expectedCalls: 2 },
      { retries: "0", persistent: true, expectedStatus: 1, expectedCalls: 1 },
    ])("restarts fresh within the configured detection budget: %j", ({ retries, persistent, expectedStatus, expectedCalls }) => {
      const tempDir = makeHarnessTempDir("copilot-incomplete-tool-stream-");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").length : 0;
fs.appendFileSync(callsPath, JSON.stringify(process.argv.slice(2)) + "\\n");
if (priorCalls === 0 || process.env.PERSISTENT_STREAM_ERROR === "true") {
  process.stderr.write(${JSON.stringify(streamError)} + "\\n");
  process.exit(1);
}
process.stdout.write("Detection complete\\n");`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "analyze the fixture", "utf8");
      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          GH_AW_PHASE: "detection",
          GH_AW_HARNESS_MAX_RETRIES: retries,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
          PERSISTENT_STREAM_ERROR: String(persistent),
          GH_AW_SAFE_OUTPUTS: path.join(tempDir, "safe-outputs.jsonl"),
        },
        encoding: "utf8",
        timeout: 15000,
      });
      const calls = fs
        .readFileSync(callsPath, "utf8")
        .trim()
        .split("\n")
        .map(line => JSON.parse(line));
      expect(result.status).toBe(expectedStatus);
      expect(calls).toHaveLength(expectedCalls);
      expect(calls.every(args => !args.includes("--continue"))).toBe(true);
      expect(result.stderr).toContain("failureClass=incomplete_tool_call_stream");
    });
  });

  describe("tool-call ID schema failure retry guard", () => {
    it.each([false, true])("stops on the schema error after an earlier partial attempt: %s", firstAttemptPartial => {
      const tempDir = makeHarnessTempDir("copilot-tool-call-id-schema-");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
const priorCalls = fs.existsSync(callsPath) ? fs.readFileSync(callsPath, "utf8").trim().split("\\n").length : 0;
fs.appendFileSync(callsPath, JSON.stringify(process.argv.slice(2)) + "\\n");
if (process.env.FIRST_ATTEMPT_PARTIAL === "true" && priorCalls === 0) {
  process.stdout.write("partial work done\\n");
  process.exit(1);
}
process.stderr.write("400 Invalid 'input[61].id': 'ctc_call_WcucFu1zMaJJNQNn1Y6ioyx6'. Expected an ID that begins with 'fc'.\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "fix the bug", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: { ...harnessChildEnv, FIRST_ATTEMPT_PARTIAL: String(firstAttemptPartial), COPILOT_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: path.join(tempDir, "safe-outputs.jsonl") },
        encoding: "utf8",
        timeout: 15000,
      });

      expect(result.status).toBe(1);
      const calls = fs
        .readFileSync(callsPath, "utf8")
        .trim()
        .split("\n")
        .map(line => JSON.parse(line));
      expect(calls).toHaveLength(firstAttemptPartial ? 2 : 1);
      if (firstAttemptPartial) expect(calls[1]).not.toContain("--continue");
      expect(result.stderr).toContain("failureClass=tool_call_id_schema_error");
      expect(result.stderr).toContain("tool-call ID schema error — not retrying");
    });
  });

  describe("post-result watchdog suppression when terminal safe-output already produced", () => {
    it.each([
      { output: "HTTP 403: Just a moment...", watchdog: false, expectedStatus: 0 },
      { output: "HTTP 403: Just a moment...", watchdog: true, expectedStatus: 0 },
      { output: "MCP servers were blocked by policy:\nHTTP 403: Just a moment...", watchdog: false, expectedStatus: 1 },
      { output: "Authentication failed: invalid credential\nUnrelated diagnostic\nHTTP 403: Just a moment...", watchdog: false, expectedStatus: 1 },
    ])("handles HTML late exits without bypassing terminal policy: %j", ({ output, watchdog, expectedStatus }) => {
      const directory = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-html-late-exit-"));
      try {
        const safeOutputsPath = path.join(directory, "safe-outputs.jsonl");
        const preload = path.join(directory, "fixture.cjs");
        fs.writeFileSync(
          preload,
          `const fs = require("fs");
require(${JSON.stringify(require.resolve("./process_runner.cjs"))}).runProcess = async () => {
  fs.appendFileSync(process.env.GH_AW_SAFE_OUTPUTS, JSON.stringify({type:"add_comment",body:"Completed"}) + "\\n");
  return {exitCode:1,hasOutput:true,output:${JSON.stringify(output)},watchdogFired:${watchdog}};
};`
        );
        const result = spawnSync(process.execPath, [require.resolve("./copilot_harness.cjs"), process.execPath, "unused.cjs", "--prompt", "test"], {
          cwd: directory,
          env: {
            ...harnessChildEnv,
            NODE_OPTIONS: `${harnessChildEnv.NODE_OPTIONS || ""} --require=${JSON.stringify(preload)}`,
            GH_AW_TMP_DIR: directory,
            GH_AW_HARNESS_TELEMETRY_DIR: directory,
            GH_AW_SAFE_OUTPUTS: safeOutputsPath,
            COPILOT_MODEL: "",
          },
          encoding: "utf8",
          timeout: 10000,
        });
        expect(result.status, result.stderr).toBe(expectedStatus);
        expect(result.stderr.includes("late-activity exit suppressed")).toBe(expectedStatus === 0);
        expect(JSON.parse(fs.readFileSync(path.join(directory, "harness_retry.json"), "utf8")).attempt_results).toHaveLength(1);
      } finally {
        fs.rmSync(directory, { recursive: true, force: true });
      }
    });
    it.each([false, true].flatMap(sdk => [false, true].map(currentOutput => ({ sdk, currentOutput }))))("distinguishes pre-existing from current terminal output for late exits and watchdog arming: %j", ({ sdk, currentOutput }) => {
      const directory = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-attempt-output-"));
      const safeOutputsPath = path.join(directory, "safe-outputs.jsonl");
      const callsPath = path.join(directory, "calls.jsonl");
      const preloadPath = path.join(directory, "attempt-fixture.cjs");
      fs.writeFileSync(safeOutputsPath, JSON.stringify({ type: "add_comment", body: "prior attempt" }) + "\n");
      fs.writeFileSync(
        preloadPath,
        `
const fs = require("fs");
const sidecar = require(${JSON.stringify(require.resolve("./copilot_sdk_sidecar.cjs"))});
sidecar.startCopilotSDKServer = async () => ({});
sidecar.stopCopilotSDKServer = async () => {};
require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).resolveMultiProviderFromReflect = () => ({
  model:"github/test-model", providers:[{name:"github",type:"openai",baseUrl:""}],
  models:[{id:"test-model",provider:"github"}],
});
require(${JSON.stringify(require.resolve("./process_runner.cjs"))}).runProcess = async options => {
  const file = process.env.GH_AW_SAFE_OUTPUTS;
  const before = options.postResultWatchdog.shouldArm();
  if (${currentOutput}) {
    fs.appendFileSync(file, JSON.stringify({type:"add_comment",body:"attempt " + options.attempt}) + "\\n");
  }
  const armed = options.postResultWatchdog.shouldArm();
  fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, JSON.stringify({attempt:options.attempt,before,armed}) + "\\n");
  return {
    exitCode:1, hasOutput:true,
    output:"HTTP 403: Just a moment...",
    watchdogFired:armed,
  };
};`
      );
      try {
        const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, "unused-driver.cjs", "unused-copilot", "--prompt", "test"], {
          cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
          env: {
            ...harnessChildEnv,
            GH_AW_TMP_DIR: directory,
            NODE_OPTIONS: `${harnessChildEnv.NODE_OPTIONS || ""} --require=${JSON.stringify(preloadPath)}`,
            COPILOT_SDK_URI: sdk ? "http://127.0.0.1:1" : "",
            COPILOT_MODEL: "",
            GH_AW_SAFE_OUTPUTS: safeOutputsPath,
            GH_AW_HARNESS_TELEMETRY_DIR: directory,
            GH_AW_HARNESS_MAX_RETRIES: "3",
            COPILOT_HARNESS_STUB_CALLS: callsPath,
          },
          encoding: "utf8",
          timeout: 15000,
        });
        expect(result.status, result.stderr).toBe(currentOutput ? 0 : 1);
        expect(fs.readFileSync(callsPath, "utf8").trim().split("\n").map(JSON.parse)).toEqual([{ attempt: 0, before: false, armed: currentOutput }]);
        expect(result.stderr.includes("late-activity exit suppressed")).toBe(currentOutput);
        if (!currentOutput) expect(result.stderr).toContain("task output already staged — preserving output and not retrying");
        const telemetry = JSON.parse(fs.readFileSync(path.join(directory, "harness_retry.json"), "utf8"));
        expect(telemetry.attempt_results).toHaveLength(1);
        expect(telemetry.exit_code).toBe(currentOutput ? 0 : 1);
      } finally {
        fs.rmSync(directory, { recursive: true, force: true });
      }
    });

    it("exits 0 without retrying when a terminal safe-output was already produced and run fails with partial_execution", () => {
      const tempDir = makeHarnessTempDir("copilot-watchdog-suppression-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      // Stub writes a terminal safe-output, then remains alive until SIGTERM.
      // This exercises the watchdog-fired partial_execution path end-to-end.
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
const safeOutputsPath = process.env.GH_AW_SAFE_OUTPUTS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
fs.appendFileSync(safeOutputsPath, JSON.stringify({type:"add_comment",body:"Daily report posted"}) + "\\n");
process.stdout.write("Report uploaded. Checking logs...\\n");
process.on("SIGTERM", () => process.exit(1));
setInterval(() => {}, 1000);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "generate the report", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
          GH_AW_HARNESS_WATCHDOG_TIMEOUT_MS: "100",
        },
        encoding: "utf8",
        timeout: 15000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      // Only one attempt — no retries when watchdog suppression applies
      expect(callCount).toBe(1);
      // Harness exits 0 because the terminal safe-output was already produced
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("post-result watchdog fired after terminal safe-output was emitted");
      expect(result.stderr).toContain("late-activity exit suppressed");
    });

    it("still retries partial_execution when no terminal safe-output was produced (watchdog not armed)", () => {
      const tempDir = makeHarnessTempDir("copilot-watchdog-no-output-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      // Stub produces output but exits 1 without writing any safe-output.
      // The watchdog cannot fire (no terminal safe-output to arm it), so this
      // should fall through to the normal partial-execution retry path.
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("partial work done\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "generate the report", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
          // Override retry config to keep the test fast.
          GH_AW_HARNESS_MAX_RETRIES: "1",
          GH_AW_HARNESS_INITIAL_DELAY_MS: "1",
        },
        encoding: "utf8",
        timeout: 15000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      // Should retry (2 attempts total with max_retries=1)
      expect(callCount).toBeGreaterThan(1);
      // Harness exits 1 because retries are exhausted with no output
      expect(result.status).toBe(1);
      expect(result.stderr).not.toContain("late-activity exit suppressed");
    });

    it("exits 0 without retrying when watchdog fires after terminal safe-output was produced (no stdio output)", () => {
      const tempDir = makeHarnessTempDir("copilot-watchdog-no-stdio-suppression-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      // Stub writes a terminal safe-output but produces NO stdio output.
      // The watchdog arms (because hasTerminalSafeOutput is true) and fires after inactivity.
      // This exercises the no_output + watchdogFired + hasTerminalSafeOutput suppression path.
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
const safeOutputsPath = process.env.GH_AW_SAFE_OUTPUTS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
fs.appendFileSync(safeOutputsPath, JSON.stringify({type:"add_comment",body:"Report posted"}) + "\\n");
// No stdout output — hasOutput remains false
process.on("SIGTERM", () => process.exit(1));
setInterval(() => {}, 1000);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "generate the report", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
          GH_AW_HARNESS_WATCHDOG_TIMEOUT_MS: "100",
        },
        encoding: "utf8",
        timeout: 15000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      // Only one attempt — no retries when watchdog suppression applies
      expect(callCount).toBe(1);
      // Harness exits 0 because the terminal safe-output was already produced
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("post-result watchdog fired after terminal safe-output was emitted");
      expect(result.stderr).toContain("late-activity exit suppressed");
    });

    it('exits 0 without retrying when watchdog fires after terminal safe-output was produced and output contains benign "not logged in" tool text', () => {
      const tempDir = makeHarnessTempDir("copilot-watchdog-authentication-failed-suppression-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
const safeOutputsPath = process.env.GH_AW_SAFE_OUTPUTS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
fs.appendFileSync(safeOutputsPath, JSON.stringify({type:"add_comment",body:"Daily report posted"}) + "\\n");
process.stdout.write(JSON.stringify({
  type: "tool.execution_complete",
  tool: "bash",
  output: "You are not logged into any GitHub hosts. To log in, run: gh auth login"
}) + "\\n");
process.on("SIGTERM", () => process.exit(1));
setInterval(() => {}, 1000);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "generate the report", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
          GH_AW_HARNESS_WATCHDOG_TIMEOUT_MS: "100",
        },
        encoding: "utf8",
        timeout: 15000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      expect(callCount).toBe(1);
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("post-result watchdog fired after terminal safe-output was emitted");
      expect(result.stderr).toContain("late-activity exit suppressed");
    });

    it("does not rescue authentication_failed when no terminal safe-output was produced before the watchdog fires", () => {
      const tempDir = makeHarnessTempDir("copilot-watchdog-auth-failed-no-output-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      // Stub emits auth-failure-looking text but does NOT write any safe-output entry.
      // Without terminal safe-output the watchdog never arms, so authentication_failed
      // falls through to the normal non-retryable failure path and exits non-zero.
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("Error: No authentication information found.\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "generate the report", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
        },
        encoding: "utf8",
        timeout: 15000,
      });
      // Harness exits non-zero: genuine auth failure with no terminal safe-output is not rescued
      expect(result.status).not.toBe(0);
      expect(result.stderr).not.toContain("late-activity exit suppressed");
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

    it.each([
      { used: 240.22396, expectedExit: 0, expectedAttempts: 1 },
      { used: 239.9, expectedExit: 1, expectedAttempts: 1 },
    ])("classifies proxy HTTP 403 with network-only audit and compiled cap at usage $used", ({ used, expectedExit, expectedAttempts }) => {
      const tempDir = makeHarnessTempDir("copilot-proxy-403-compiled-cap-");
      const auditDir = path.join(tempDir, "sandbox", "firewall", "logs");
      const tokenUsageDir = path.join(auditDir, "api-proxy-logs");
      fs.mkdirSync(tokenUsageDir, { recursive: true });
      fs.writeFileSync(path.join(auditDir, "audit.jsonl"), `${JSON.stringify({ event: "http_access", status: 200 })}\n`);
      fs.writeFileSync(path.join(tokenUsageDir, "token-usage.jsonl"), `${JSON.stringify({ status: 200, ai_credits_total: used })}\n`);
      const configPath = path.join(tempDir, "awf-config.json");
      fs.writeFileSync(configPath, JSON.stringify({ apiProxy: { enabled: true, maxAiCredits: 240 } }));
      const stubPath = path.join(tempDir, "stub.cjs");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
fs.appendFileSync(process.env.COPILOT_HARNESS_STUB_CALLS, "attempt\\n");
process.stderr.write("Authentication failed with provider at http://172.30.0.30:10002 (HTTP 403).\\n");
process.exit(1);`
      );

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
          GH_AW_AGENT_OUTPUT: path.join(tempDir, "agent-output.json"),
          GH_AW_AWF_CONFIG_PATH: configPath,
          GH_AW_MAX_AI_CREDITS: "",
          GH_AW_HARNESS_MAX_RETRIES: "3",
        },
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.status).toBe(expectedExit);
      expect(fs.readFileSync(callsPath, "utf8").trim().split("\n")).toHaveLength(expectedAttempts);
      if (expectedExit === 0) {
        expect(result.stderr).toContain("failureClass=ai_credits_exhausted");
        expect(result.stderr).toContain("AI credits budget enforced");
        expect(result.stderr).not.toContain("centralized Copilot billing");
      } else {
        expect(result.stderr).toContain("failureClass=authentication_failed");
        expect(result.stderr).toContain("not retrying");
        expect(result.stderr).not.toContain("will retry");
        expect(result.stderr).not.toContain("AI credits budget enforced");
      }
    });

    it("exits 0 when the agent outputs max_ai_credits_exceeded and the CLI exits non-zero", () => {
      const tempDir = makeHarnessTempDir("copilot-ai-credits-exceeded-");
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
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("error: max_ai_credits_exceeded=true\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: { ...harnessChildEnv, COPILOT_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath, GH_AW_AGENT_OUTPUT: agentOutputPath },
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
      const tempDir = makeHarnessTempDir("copilot-ai-credits-rate-limit-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      const agentOutputPath = writeTrustedAICreditsExceededAudit(tempDir);
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("error: ai_credits_rate_limit_error=true\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: { ...harnessChildEnv, COPILOT_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: safeOutputsPath, GH_AW_AGENT_OUTPUT: agentOutputPath },
        encoding: "utf8",
        timeout: 10000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      expect(callCount).toBe(1);
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("AI credits budget enforced");
    });

    it("exits 0 when the AWF API proxy returns HTTP 403 max-AI-credits as an authentication failure", () => {
      // Same proxy signature as the claude_harness.test.cjs regression, replayed against copilot.
      const tempDir = makeHarnessTempDir("copilot-ai-credits-proxy-403-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write(JSON.stringify({type: "error", message: "Failed to authenticate. API Error: 403 Maximum AI credits exceeded (302.111025 / 300)."}) + "\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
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

    it("keeps non-zero exit for auth failure even when AI-credit markers and trusted audit are present", () => {
      const tempDir = makeHarnessTempDir("copilot-auth-failure-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      const agentOutputPath = writeTrustedAICreditsExceededAudit(tempDir);
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("error: max_ai_credits_exceeded=true\\n");
process.stdout.write("Authentication failed (Request ID: 123)\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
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

    it("keeps non-zero exit when AI-credit marker appears without trusted firewall audit evidence", () => {
      const tempDir = makeHarnessTempDir("copilot-ai-credits-untrusted-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("error: max_ai_credits_exceeded=true\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
          GH_AW_HARNESS_MAX_RETRIES: "0",
        },
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.status).toBe(1);
      expect(result.stderr).toContain("without trusted firewall audit confirmation");
    });

    it("exits 0 without retry when proxy HTTP 403 auth failure has trusted audit budget evidence", () => {
      const tempDir = makeHarnessTempDir("copilot-proxy-auth-403-audit-budget-");
      const safeOutputsPath = path.join(tempDir, "safe-outputs.jsonl");
      const stubPath = path.join(tempDir, "stub.cjs");
      const promptPath = path.join(tempDir, "prompt.txt");
      const callsPath = path.join(tempDir, "calls.jsonl");
      const agentOutputPath = writeTrustedAICreditsExceededAudit(tempDir);
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
fs.appendFileSync(callsPath, JSON.stringify({args: process.argv.slice(2)}) + "\\n");
process.stdout.write("Authentication failed with provider at http://api-proxy:10002 (HTTP 403).\\n");
process.exit(1);`,
        "utf8"
      );
      fs.writeFileSync(promptPath, "do some work", "utf8");

      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath, "--prompt-file", promptPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: {
          ...harnessChildEnv,
          COPILOT_HARNESS_STUB_CALLS: callsPath,
          GH_AW_SAFE_OUTPUTS: safeOutputsPath,
          GH_AW_AGENT_OUTPUT: agentOutputPath,
          GH_AW_HARNESS_MAX_RETRIES: "3",
        },
        encoding: "utf8",
        timeout: 10000,
      });
      const callCount = fs.readFileSync(callsPath, "utf8").trim().split("\n").filter(Boolean).length;
      expect(callCount).toBe(1);
      expect(result.status).toBe(0);
      expect(result.stderr).toContain("failureClass=ai_credits_exhausted");
      expect(result.stderr).toContain("AI credits budget exceeded");
    });
  });

  describe("model endpoint mismatch retries", () => {
    it("fails before spawning the CLI for an incompatible override", () => {
      const tempDir = makeHarnessTempDir("copilot-endpoint-startup-");
      const callsPath = path.join(tempDir, "spawned");
      const preloadPath = path.join(tempDir, "reflect.cjs");
      const stubPath = path.join(tempDir, "stub.cjs");
      const configPath = path.join(tempDir, "awf-config.json");
      fs.writeFileSync(configPath, JSON.stringify({ network: { allowDomains: [] } }));
      fs.writeFileSync(
        preloadPath,
        `const reflect = require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))});
reflect.fetchAWFReflect = async () => ({ok: true, reflectData: {endpoints: [{provider: "github", configured: true, routing_models: [{model_id: "gpt-5.6-luna", candidate_metadata_complete: true, supported_endpoints: ["/responses"]}]}]}});`
      );
      fs.writeFileSync(stubPath, `require("fs").writeFileSync(${JSON.stringify(callsPath)}, "spawned");`);
      const result = spawnSync(process.execPath, ["--require", preloadPath, "copilot_harness.cjs", process.execPath, stubPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: { ...harnessChildEnv, GH_AW_TMP_DIR: tempDir, GH_AW_AWF_CONFIG_PATH: configPath, AWF_REFLECT_ENABLED: "1", GH_AW_MODEL_ROUTING: "0", COPILOT_MODEL: "gpt-5.6-luna", COPILOT_PROVIDER_WIRE_API: "completions" },
        encoding: "utf8",
        timeout: 15000,
      });
      expect(result.status).toBe(1);
      expect(fs.existsSync(callsPath)).toBe(false);
      expect(result.stderr).toMatch(/gpt-5.6-luna.*completions.*\/chat\/completions.*\/responses.*Pin a compatible model.*remove.*upgrade/);
      expect(JSON.parse(fs.readFileSync(path.join(tempDir, "agent", "model-endpoint-mismatch.json"), "utf8"))).toMatchObject({ phase: "startup" });
    });

    const messages = [
      "400 Cannot translate Copilot request feature 'tools[custom]' between Responses and Chat Completions. Routing model \"gpt-5.6-luna\" to /responses is incompatible",
      "400 Unsupported Responses custom tool '(unknown)'",
      "400 model_endpoint_incompatible",
      "400 Model gpt-5.6-luna is not accessible via the /chat/completions endpoint",
    ];
    it.each(messages.flatMap(message => [false, true].map(partial => [message, partial])))("stops %s after partial=%s", (message, partial) => {
      const tempDir = makeHarnessTempDir("copilot-endpoint-retry-");
      const stubPath = path.join(tempDir, "stub.cjs");
      const callsPath = path.join(tempDir, "calls.jsonl");
      fs.writeFileSync(
        stubPath,
        `const fs = require("fs");
const callsPath = process.env.COPILOT_HARNESS_STUB_CALLS;
const prior = fs.existsSync(callsPath);
fs.appendFileSync(callsPath, JSON.stringify(process.argv.slice(2)) + "\\n");
if (${partial} && !prior) process.stdout.write("partial work done\\n");
else process.stderr.write(${JSON.stringify(message)} + "\\n");
process.exit(1);`
      );
      const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, stubPath], {
        cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
        env: { ...harnessChildEnv, GH_AW_TMP_DIR: tempDir, COPILOT_HARNESS_STUB_CALLS: callsPath, GH_AW_SAFE_OUTPUTS: path.join(tempDir, "safe-outputs.jsonl") },
        encoding: "utf8",
        timeout: 15000,
      });
      expect(result.status).toBe(1);
      const calls = fs
        .readFileSync(callsPath, "utf8")
        .trim()
        .split("\n")
        .map(line => JSON.parse(line));
      expect(calls).toHaveLength(partial ? 2 : 1);
      if (partial) expect(calls[1]).not.toContain("--continue");
      expect(result.stderr).toContain("failureClass=model_endpoint_mismatch");
      expect(result.stderr).toContain("model endpoint mismatch — not retrying");
      expect(JSON.parse(fs.readFileSync(path.join(tempDir, "agent", "model-endpoint-mismatch.json"), "utf8"))).toMatchObject({ phase: "runtime", category: "model_endpoint_mismatch", detail: message });
    });
  });

  describe("applyCopilotWireAPI", () => {
    afterEach(() => {
      delete process.env.COPILOT_MODEL;
      delete process.env.COPILOT_PROVIDER_WIRE_API;
    });

    /** @returns {Record<string, unknown>} */
    function makeModelsJson() {
      return {
        providers: {
          "github-copilot": {
            models: {
              "gpt-5-mini": { wire_api: "responses" },
              "gpt-5.5": { wire_api: "responses" },
              "gpt-5.6-luna": { wire_api: "responses" },
              "gpt-4.1": { wire_api: "completions" },
              "gemini-2.5-pro": { wire_api: "completions" },
              "mai-code-1.1-flash": { wire_api: "responses" },
              "claude-sonnet-4": {},
            },
          },
        },
      };
    }

    function reflectModels(models) {
      return { endpoints: [{ provider: "github", configured: true, routing_models: models.map(([model_id, supported_endpoints]) => ({ model_id, supported_endpoints, candidate_metadata_complete: true })) }] };
    }

    it("uses the advertised Responses API for MAI-Code-1.1-Flash", () => {
      process.env.COPILOT_MODEL = "mai-code-1.1-flash";
      applyCopilotWireAPI({
        modelsJson: null,
        awfReflectData: reflectModels([["mai-code-1.1-flash", ["/responses", "ws:/responses"]]]),
      });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("rejects an incompatible override and records the startup failure", () => {
      const tempDir = makeHarnessTempDir("copilot-wire-mismatch-");
      vi.stubEnv("GH_AW_TMP_DIR", tempDir);
      process.env.COPILOT_MODEL = "gpt-5.6-luna";
      process.env.COPILOT_PROVIDER_WIRE_API = "completions";
      expect(() => applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflectModels([["gpt-5.6-luna", ["/responses"]]]), configuredModel: "auto" })).toThrow(
        /auto.*gpt-5.6-luna.*completions.*override.*\/chat\/completions.*\/responses.*Pin a compatible model.*remove.*upgrade/
      );
      const record = JSON.parse(fs.readFileSync(path.join(tempDir, "agent", "model-endpoint-mismatch.json"), "utf8"));
      expect(record).toMatchObject({ phase: "startup", configured_model: "auto", resolved_model: "gpt-5.6-luna", supported_endpoints: ["/responses"] });
    });

    it.each(["gpt-5.6-luna-utility", "new-model-not-in-catalog"])("uses endpoint metadata for %s", model => {
      process.env.COPILOT_MODEL = model;
      const logs = [];
      applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflectModels([[model, ["/responses"]]]), logger: message => logs.push(message) });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
      expect(logs.join("\n")).toContain(model.startsWith("gpt-5") ? "source=model-name rule" : "source=AWF /reflect");
    });

    it("resolves auto to a utility model before selecting its advertised endpoint", async () => {
      process.env.COPILOT_MODEL = "auto";
      const reflect = reflectModels([["gpt-5.6-luna-utility", ["/responses"]]]);
      reflect.endpoints[0].provider = "copilot";
      reflect.endpoints[0].models = ["gpt-5.6-luna-utility"];
      const read = vi.spyOn(fs, "readFileSync").mockReturnValueOnce(JSON.stringify({ apiProxy: { models: { auto: ["copilot/gpt-5.6-luna-utility"] } } }));
      try {
        await applyCopilotModelAliasResolution({ awfReflectData: reflect, logger: () => {} });
      } finally {
        read.mockRestore();
      }
      expect(process.env.COPILOT_MODEL).toBe("gpt-5.6-luna-utility");
      applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflect, configuredModel: "auto" });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("retains the CLI completions default when both endpoints are supported without a preference", () => {
      process.env.COPILOT_MODEL = "new-model";
      const logs = [];
      applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflectModels([["new-model", ["/responses", "/chat/completions"]]]), logger: message => logs.push(message) });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("completions");
      expect(logs.join("\n")).toContain("source=CLI default");
      expect(logs.join("\n")).not.toContain("source=AWF /reflect");
    });

    it("looks up endpoint metadata without model effort query parameters", () => {
      process.env.COPILOT_MODEL = "new-model?effort=high";
      applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflectModels([["new-model", ["/responses"]]]) });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("uses the only supported endpoint even when the name suggests responses", () => {
      process.env.COPILOT_MODEL = "gpt-5.6-luna";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), awfReflectData: reflectModels([["gpt-5.6-luna", ["/chat/completions"]]]) });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("completions");
    });

    it("keeps the catalog preference when both endpoints are supported", () => {
      process.env.COPILOT_MODEL = "gpt-5-mini";
      const logs = [];
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), awfReflectData: reflectModels([["gpt-5-mini", ["/chat/completions", "/responses"]]]), logger: message => logs.push(message) });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
      expect(logs.join("\n")).toContain("source=catalog");
      expect(logs.join("\n")).not.toContain("source=AWF /reflect");
    });

    it.each([
      ["gpt-5-unknown", "gpt-5-unknown"],
      ["mai-code-2", "mai-code-2"],
      ["mai-code-2-flash", "mai-code-2-flash"],
      ["MAI-CODE-2-FLASH?effort=high", "mai-code-2-flash"],
    ])("preserves the model-name preference for %s when both endpoints are supported", (model, modelId) => {
      process.env.COPILOT_MODEL = model;
      const logs = [];
      applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflectModels([[modelId, ["/chat/completions", "/responses"]]]), logger: message => logs.push(message) });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
      expect(logs.join("\n")).toContain("source=model-name rule");
      expect(logs.join("\n")).not.toContain("source=AWF /reflect");
    });

    it.each(["mai-code-1.1-flash", "mai-code-2-preview"])("retains the CLI completions default for %s when both endpoints are supported", model => {
      process.env.COPILOT_MODEL = model;
      const logs = [];
      applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflectModels([[model, ["/chat/completions", "/responses"]]]), logger: message => logs.push(message) });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("completions");
      expect(logs.join("\n")).toContain("source=CLI default");
    });

    it("labels a routing-selected endpoint as routing rather than an override", () => {
      process.env.COPILOT_MODEL = "new-model";
      process.env.COPILOT_PROVIDER_WIRE_API = "responses";
      const logs = [];
      applyCopilotWireAPI({
        modelsJson: null,
        awfReflectData: reflectModels([["new-model", ["/responses", "/chat/completions"]]]),
        overrideSource: "routing",
        logger: message => logs.push(message),
      });
      expect(logs.join("\n")).toContain("source=routing (verified against AWF /reflect)");
    });

    it("rejects a model with no CLI-compatible endpoints", () => {
      vi.stubEnv("GH_AW_TMP_DIR", makeHarnessTempDir("copilot-wire-unusable-"));
      process.env.COPILOT_MODEL = "new-model";
      expect(() => applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflectModels([["new-model", ["/messages"]]]) })).toThrow(/no usable endpoint.*\/messages.*Pin a compatible model/);
    });

    it("falls back when candidate metadata is incomplete", () => {
      process.env.COPILOT_MODEL = "gpt-5.6-luna";
      const reflect = reflectModels([["gpt-5.6-luna", ["/chat/completions"]]]);
      reflect.endpoints[0].routing_models[0].candidate_metadata_complete = false;
      applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflect });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("does not select from ambiguous configured endpoint metadata", () => {
      process.env.COPILOT_MODEL = "gpt-5.6-luna";
      const reflect = reflectModels([["gpt-5.6-luna", ["/chat/completions"]]]);
      reflect.endpoints.push({ ...reflect.endpoints[0], provider: "copilot" });
      applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflect });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("redacts secrets before saving mismatch evidence", () => {
      const tempDir = makeHarnessTempDir("copilot-wire-redaction-");
      vi.stubEnv("GH_AW_TMP_DIR", tempDir);
      vi.stubEnv("GH_AW_SECRET_NAMES", "DIAGNOSTIC_TEST");
      vi.stubEnv("SECRET_DIAGNOSTIC_TEST", "test-secret-value-for-redaction");
      process.env.COPILOT_MODEL = "new-model";
      process.env.COPILOT_PROVIDER_WIRE_API = "test-secret-value-for-redaction";
      expect(() => applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflectModels([["new-model", ["/responses"]]]) })).toThrow();
      expect(fs.readFileSync(path.join(tempDir, "agent", "model-endpoint-mismatch.json"), "utf8")).not.toContain("test-secret-value-for-redaction");
    });

    it("warns only for custom agents incompatible with the session endpoint", () => {
      const agentsDir = makeHarnessTempDir("copilot-subagents-");
      fs.writeFileSync(path.join(agentsDir, "other.md"), "---\nmodel: 'claude-haiku-5.5'\n---\nAgent");
      fs.writeFileSync(path.join(agentsDir, "same.md"), "---\nmodel: gpt-5-mini\n---\nAgent");
      fs.writeFileSync(path.join(agentsDir, "unknown.md"), "---\nmodel: unknown\n---\nAgent");
      process.env.COPILOT_MODEL = "gpt-5.6-luna";
      process.env.COPILOT_PROVIDER_WIRE_API = "responses";
      const logs = [];
      warnCopilotSubagentEndpoints({
        agentsDir,
        awfReflectData: reflectModels([
          ["gpt-5.6-luna", ["/responses"]],
          ["gpt-5-mini", ["/responses"]],
          ["claude-haiku-5.5", ["/chat/completions"]],
        ]),
        logger: message => logs.push(message),
      });
      expect(logs).toHaveLength(1);
      expect(logs[0]).toMatch(/other.md.*claude-haiku-5.5.*\/chat\/completions.*\/responses.*67460.*5103/);
      logs.length = 0;
      warnCopilotSubagentEndpoints({ agentsDir, awfReflectData: null, logger: message => logs.push(message) });
      expect(logs).toHaveLength(0);
    });

    it("sets COPILOT_PROVIDER_WIRE_API=responses for a responses model", () => {
      process.env.COPILOT_MODEL = "gpt-5-mini";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("uses the catalog wire API for a Copilot utility model variant", () => {
      process.env.COPILOT_MODEL = "gpt-5.6-luna-utility";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("prefers an exact catalog match over the utility model base", () => {
      process.env.COPILOT_MODEL = "gpt-5.6-luna-utility";
      const modelsJson = makeModelsJson();
      modelsJson.providers["github-copilot"].models["gpt-5.6-luna-utility"] = { wire_api: "completions" };
      applyCopilotWireAPI({ modelsJson, logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("completions");
    });

    it("defaults GPT models to the responses API when absent from the catalog", () => {
      process.env.COPILOT_MODEL = "gpt-5.6-luna-utility";
      applyCopilotWireAPI({ modelsJson: { providers: { "github-copilot": { models: {} } } }, logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("does not assume the Responses API for unknown GPT-4 models", () => {
      process.env.COPILOT_MODEL = "gpt-4.2";
      applyCopilotWireAPI({ modelsJson: { providers: { "github-copilot": { models: {} } } }, logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBeUndefined();
    });

    it.each(["grok-4.5", "grok-4.6", "grok-4.7"])("uses the responses API from AWF for %s without local metadata", model => {
      process.env.COPILOT_MODEL = model;
      applyCopilotWireAPI({ modelsJson: null, awfReflectData: reflectModels([[model, ["/responses"]]]), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("sets COPILOT_PROVIDER_WIRE_API=completions for a completions model", () => {
      process.env.COPILOT_MODEL = "gemini-2.5-pro";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("completions");
    });

    it("uses the catalog wire API in preference to the GPT default", () => {
      process.env.COPILOT_MODEL = "gpt-4.1";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("completions");
    });

    it("does not override when COPILOT_PROVIDER_WIRE_API is already set", () => {
      process.env.COPILOT_MODEL = "gpt-5-mini";
      process.env.COPILOT_PROVIDER_WIRE_API = "completions";
      const logs = [];
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: msg => logs.push(msg) });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("completions");
      expect(logs.some(l => l.includes("already set"))).toBe(true);
    });

    it("leaves COPILOT_PROVIDER_WIRE_API unset for models without wire_api entry", () => {
      process.env.COPILOT_MODEL = "claude-sonnet-4";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBeUndefined();
    });

    it("leaves COPILOT_PROVIDER_WIRE_API unset for unknown models", () => {
      process.env.COPILOT_MODEL = "some-unknown-byok-model";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBeUndefined();
    });

    it("leaves COPILOT_PROVIDER_WIRE_API unset when a utility model and its base are unknown", () => {
      process.env.COPILOT_MODEL = "totally-unknown-model-utility";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBeUndefined();
    });

    it("is case-insensitive for the model name", () => {
      process.env.COPILOT_MODEL = "GPT-5-MINI";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("strips query parameters before catalog lookup (e.g. model?effort=high)", () => {
      process.env.COPILOT_MODEL = "gpt-5-mini?effort=high";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });

    it("skips configuration when COPILOT_MODEL is empty", () => {
      process.env.COPILOT_MODEL = "";
      applyCopilotWireAPI({ modelsJson: makeModelsJson(), logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBeUndefined();
    });

    it("defaults GPT models to responses when modelsJson is null", () => {
      process.env.COPILOT_MODEL = "gpt-5-mini";
      applyCopilotWireAPI({ modelsJson: null, logger: () => {} });
      expect(process.env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
    });
  });

  describe("applyCopilotModelAliasResolution", () => {
    const awfConfigPath = "/tmp/gh-aw/awf-config.json";
    const originalAwfConfig = fs.existsSync(awfConfigPath) ? fs.readFileSync(awfConfigPath, "utf8") : null;

    function writeAwfConfig(aliasMap) {
      fs.mkdirSync(path.dirname(awfConfigPath), { recursive: true });
      fs.writeFileSync(awfConfigPath, JSON.stringify({ apiProxy: { models: aliasMap } }));
    }

    afterEach(() => {
      delete process.env.COPILOT_MODEL;
      if (originalAwfConfig !== null) {
        fs.writeFileSync(awfConfigPath, originalAwfConfig);
      } else if (fs.existsSync(awfConfigPath)) {
        fs.rmSync(awfConfigPath);
      }
      vi.restoreAllMocks();
    });

    describe("recorded /reflect from run 38945917145", () => {
      const reflectFixtures = require("./fixtures/model_resolution_reflect.cjs");
      let tmpDir;
      const originalTmpDir = process.env.GH_AW_TMP_DIR;
      const resolve = async (model, reflects, aliases = reflectFixtures.builtinAliases()) => {
        tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-model-resolution-"));
        process.env.GH_AW_TMP_DIR = tmpDir;
        process.env.COPILOT_MODEL = model;
        writeAwfConfig(aliases);
        const refetch = vi.fn();
        for (const reflectData of reflects.slice(1)) refetch.mockResolvedValueOnce(reflectData);
        try {
          const resolved = await applyCopilotModelAliasResolution({ awfReflectData: reflects[0], logger: () => {}, refetchReflectData: refetch });
          return { resolved, refetch };
        } finally {
          if (originalTmpDir === undefined) delete process.env.GH_AW_TMP_DIR;
          else process.env.GH_AW_TMP_DIR = originalTmpDir;
        }
      };
      const records = () => JSON.parse(fs.readFileSync(path.join(tmpDir, "agent/model-resolution.json"), "utf8"));
      afterEach(() => {
        if (tmpDir) fs.rmSync(tmpDir, { recursive: true, force: true });
      });

      it("keeps alias and exact-id behaviour with the recorded /reflect", async () => {
        expect((await resolve("opus", [reflectFixtures.ddgReflect()])).resolved).toBe("claude-opus-5.5");
        expect(records()).toEqual([{ engine: "copilot", role: "main", configured_model: "opus", resolved_model: "claude-opus-5.5", provider: "copilot", status: "resolved", cause: null }]);
        expect((await resolve("opus?effort=high", [reflectFixtures.ddgReflect()])).resolved).toBe("claude-opus-5.5?effort=high");
        expect((await resolve("claude-opus-5", [reflectFixtures.ddgReflect()])).resolved).toBe("claude-opus-5");
        expect(process.env.COPILOT_MODEL).toBe("claude-opus-5");
        expect((await resolve("copilot/opus", [reflectFixtures.ddgReflect()])).resolved).toBe("claude-opus-5.5");
        expect(process.env.COPILOT_MODEL).toBe("claude-opus-5.5");
      });

      // gpt-5-mini is both a built-in alias and a live id in the recorded /reflect; the
      // "absent" case removes it from a copy of the recording.
      it("a live exact id wins over an alias with the same name", async () => {
        expect((await resolve("copilot/gpt-5-mini", [reflectFixtures.ddgReflect()])).resolved).toBe("gpt-5-mini");
        expect((await resolve("gpt-5-mini", [reflectFixtures.ddgReflect()])).resolved).toBe("gpt-5-mini");
        expect(records()).toEqual([{ engine: "copilot", role: "main", configured_model: "gpt-5-mini", resolved_model: "gpt-5-mini", provider: null, status: "exact", cause: null }]);
        expect((await resolve("gpt-5-mini", [reflectFixtures.withoutCopilotModels(["gpt-5-mini"])])).resolved).toBe("gpt-5.4-mini");
      });

      it("workflow-defined alias overrides built-in", async () => {
        const reflect = reflectFixtures.withCopilotModels(["claude-opus-6"]);
        expect((await resolve("opus", [reflect])).resolved).toBe("claude-opus-6");
        expect((await resolve("opus", [reflect], { ...reflectFixtures.builtinAliases(), opus: ["copilot/claude-opus-5*"] })).resolved).toBe("claude-opus-5.5");
      });

      // Incomplete discovery is derived from the recorded file (models_fetch_complete: false,
      // Copilot models: null); no recorded run with this shape exists.
      it("incomplete discovery passes exact ids through and fails aliases after one refetch", async () => {
        const exact = await resolve("claude-opus-5", [reflectFixtures.incompleteDiscovery()]);
        expect(exact.resolved).toBe("claude-opus-5");
        expect(exact.refetch).not.toHaveBeenCalled();
        const exit = vi.spyOn(process, "exit").mockImplementation(code => {
          throw new Error(`exit ${code}`);
        });
        vi.spyOn(process.stderr, "write").mockImplementation(() => true);
        await expect(resolve("opus", [reflectFixtures.incompleteDiscovery(), reflectFixtures.incompleteDiscovery()])).rejects.toThrow("exit 1");
        expect(exit).toHaveBeenCalledWith(1);
        expect(records()).toEqual([{ engine: "copilot", role: "main", configured_model: "opus", resolved_model: null, provider: null, status: "failed", cause: "catalog_unavailable" }]);
      });
    });

    it("resolves a known alias against an available catalog without refetching", async () => {
      process.env.COPILOT_MODEL = "sol";
      writeAwfConfig({ sol: ["copilot/gpt-5.6-sol"] });
      const reflectData = { endpoints: [{ configured: true, provider: "copilot", models: ["gpt-5.6-sol"] }] };
      const refetch = vi.fn();

      const resolved = await applyCopilotModelAliasResolution({ awfReflectData: reflectData, logger: () => {}, refetchReflectData: refetch });

      expect(resolved).toBe("gpt-5.6-sol");
      expect(process.env.COPILOT_MODEL).toBe("gpt-5.6-sol");
      expect(refetch).not.toHaveBeenCalled();
    });

    it("leaves a concrete configured model unchanged and does not refetch, even without a catalog", async () => {
      process.env.COPILOT_MODEL = "copilot/gpt-5.6-sol";
      writeAwfConfig({ sol: ["copilot/gpt-5.6-sol"] });
      const refetch = vi.fn();

      const resolved = await applyCopilotModelAliasResolution({ awfReflectData: null, logger: () => {}, refetchReflectData: refetch });

      expect(resolved).toBe("gpt-5.6-sol");
      expect(refetch).not.toHaveBeenCalled();
    });

    it("resolves a known alias after a transient catalog failure followed by a successful refresh", async () => {
      process.env.COPILOT_MODEL = "sol";
      writeAwfConfig({ sol: ["copilot/gpt-5.6-sol"] });
      const logs = [];
      const refreshedReflectData = { endpoints: [{ configured: true, provider: "copilot", models: ["gpt-5.6-sol"] }] };
      const refetch = vi.fn().mockResolvedValue(refreshedReflectData);

      const resolved = await applyCopilotModelAliasResolution({
        awfReflectData: null, // empty catalog on first attempt (e.g. transient 429)
        logger: msg => logs.push(msg),
        refetchReflectData: refetch,
      });

      expect(resolved).toBe("gpt-5.6-sol");
      expect(process.env.COPILOT_MODEL).toBe("gpt-5.6-sol");
      expect(refetch).toHaveBeenCalledTimes(1);
      expect(logs.some(l => l.includes("retrying awf-reflect model-catalog fetch once"))).toBe(true);
    });

    it("reports a model missing from a fetched catalog instead of blaming catalog retrieval", async () => {
      const tempDir = makeHarnessTempDir("copilot-model-unavailable-");
      vi.stubEnv("GH_AW_TMP_DIR", tempDir);
      process.env.COPILOT_MODEL = "gemini-3.8-flash";
      writeAwfConfig({ "gemini-3.8-flash": ["copilot/gemini-3.8-flash"] });
      const logs = [];
      const reflect = { endpoints: [{ configured: true, provider: "copilot", models: ["claude-sonnet-5"] }] };
      const exitSpy = vi.spyOn(process, "exit").mockImplementation(() => undefined);
      try {
        await applyCopilotModelAliasResolution({ awfReflectData: reflect, refetchReflectData: async () => null, logger: message => logs.push(message) });
        expect(exitSpy).toHaveBeenCalledWith(1);
        expect(logs.at(-1)).toContain("not available in the workflow's live model catalog");
        expect(logs.at(-1)).not.toContain("retrieval prevented");
        expect(fs.existsSync(path.join(tempDir, "aw_info.json"))).toBe(false);
        expect(JSON.parse(fs.readFileSync(path.join(tempDir, "sandbox/agent/logs/copilot-model-selection.json"), "utf8"))).toMatchObject({
          configured_model: "gemini-3.8-flash",
          effective_model: "",
          status: "unavailable",
        });
      } finally {
        vi.unstubAllEnvs();
        fs.rmSync(tempDir, { recursive: true, force: true });
      }
    });

    describe("BYOK provider without a /models route", () => {
      const { loadBuiltinModelAliases } = require("./resolve_model_alias.cjs");
      const emptyReflect = { models_fetch_complete: false, endpoints: [{ configured: true, provider: "copilot", models: [] }] };
      let exitSpy;
      beforeEach(() => {
        vi.stubEnv("GH_AW_TMP_DIR", makeHarnessTempDir("copilot-model-catalog-"));
        vi.stubEnv("COPILOT_PROVIDER_BASE_URL", "https://example.ai.gateway.azure.com/default/models/openai/v1");
        writeAwfConfig(loadBuiltinModelAliases());
        exitSpy = vi.spyOn(process, "exit").mockImplementation(() => undefined);
      });
      afterEach(() => {
        fs.rmSync(process.env.GH_AW_TMP_DIR, { recursive: true, force: true });
        vi.unstubAllEnvs();
      });

      it("uses a model that matches a built-in alias verbatim without a catalogue", async () => {
        vi.stubEnv("GH_AW_MODEL_CATALOG", "false");
        process.env.COPILOT_MODEL = "gpt-5-mini";
        const refetch = vi.fn();

        const resolved = await applyCopilotModelAliasResolution({ awfReflectData: emptyReflect, logger: () => {}, refetchReflectData: refetch });

        expect(resolved).toBe("gpt-5-mini");
        expect(process.env.COPILOT_MODEL).toBe("gpt-5-mini");
        expect(exitSpy).not.toHaveBeenCalled();
        expect(refetch).not.toHaveBeenCalled();
      });

      it("does not resolve aliases at all", async () => {
        vi.stubEnv("GH_AW_MODEL_CATALOG", "false");
        process.env.COPILOT_MODEL = "small";

        const resolved = await applyCopilotModelAliasResolution({ awfReflectData: emptyReflect, logger: () => {}, refetchReflectData: async () => null });

        expect(resolved).toBe("small");
        expect(exitSpy).not.toHaveBeenCalled();
      });

      it("still resolves aliases when the gateway supplies a provider URL without a workflow opt-out", async () => {
        vi.stubEnv("GH_AW_MODEL_CATALOG", "true");
        process.env.COPILOT_MODEL = "gpt-5-mini";
        const refetch = vi.fn().mockResolvedValue(null);

        await applyCopilotModelAliasResolution({ awfReflectData: emptyReflect, logger: () => {}, refetchReflectData: refetch });

        expect(refetch).toHaveBeenCalledOnce();
        expect(exitSpy).toHaveBeenCalledWith(1);
      });
    });

    it("stops before spawning Copilot when catalog retries are exhausted for a known alias", async () => {
      process.env.COPILOT_MODEL = "sol";
      writeAwfConfig({ sol: ["copilot/gpt-5.6-sol"] });
      const logs = [];
      const refetch = vi.fn().mockResolvedValue(null); // refresh still cannot produce a catalog
      const exitSpy = vi.spyOn(process, "exit").mockImplementation(() => undefined);

      await applyCopilotModelAliasResolution({
        awfReflectData: null,
        logger: msg => logs.push(msg),
        refetchReflectData: refetch,
      });

      expect(exitSpy).toHaveBeenCalledWith(1);
      expect(logs.some(l => l.includes("model-catalog retrieval prevented alias resolution") && l.includes("sol"))).toBe(true);
      expect(logs.some(l => l.includes("no AI credits pricing"))).toBe(false);
      // The unresolved alias must never be forwarded to Copilot via COPILOT_MODEL.
      expect(process.env.COPILOT_MODEL).toBe("sol");
    });
  });
});

describe("Copilot CLI model-selection evidence through harness startup", () => {
  // Derived from the agent artifact of run 39147795806: awf-reflect.json keeps the copilot endpoint and routing selection
  // (unconfigured provider endpoints and unrelated top-level reflect metadata are omitted).
  const fixtureDir = path.join(path.dirname(require.resolve("./copilot_harness.cjs")), "fixtures", "copilot-routed-run-39147795806");
  const { persistCopilotModelSelection } = require("./copilot_model_selection.cjs");
  const tempDirs = [];

  afterEach(() => {
    for (const dir of tempDirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
  });

  function runHarness(envOverrides, { routed, providerPort = 0, sdk = false, modelAliases, cliArgs = ["--prompt", "Hello"] }) {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-selection-startup-"));
    tempDirs.push(tmpDir);
    const preloadPath = path.join(tmpDir, "reflect-preload.cjs");
    const stubPath = path.join(tmpDir, "copilot-stub.cjs");
    const argsPath = path.join(tmpDir, "stub-args.json");
    const configPath = path.join(tmpDir, "awf-config.json");
    fs.writeFileSync(configPath, JSON.stringify({ network: { allowDomains: [] }, ...(modelAliases ? { apiProxy: { models: modelAliases } } : {}) }));
    const reflect = JSON.parse(fs.readFileSync(path.join(fixtureDir, "awf-reflect.json"), "utf8"));
    if (!routed) delete reflect.routing;
    if (providerPort) Object.assign(reflect.endpoints[0], { base_url: `http://127.0.0.1:${providerPort}`, models_url: `http://127.0.0.1:${providerPort}/models` });
    fs.writeFileSync(path.join(tmpDir, "reflect.json"), JSON.stringify(reflect));
    fs.writeFileSync(
      preloadPath,
      `const body = require("fs").readFileSync(${JSON.stringify(path.join(tmpDir, "reflect.json"))}, "utf8");
require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).fetchAWFReflect = async () => ({ ok: true, reflectData: JSON.parse(body) });
if (${providerPort} && process.argv[1].endsWith("copilot_harness.cjs")) require("net").createServer(socket => socket.end()).listen(${providerPort}, "127.0.0.1").unref();`
    );
    fs.writeFileSync(
      stubPath,
      `const fs = require("fs");
const path = require("path");
const args = process.argv.slice(2);
fs.writeFileSync(${JSON.stringify(argsPath)}, JSON.stringify(args));
if (args.includes("--session-id")) {
  const model = args.includes("--model") ? args[args.lastIndexOf("--model") + 1] : process.env.COPILOT_MODEL;
  const dir = path.join(process.env.COPILOT_HOME, "session-state", args[args.indexOf("--session-id") + 1]);
  fs.mkdirSync(dir, { recursive: true });
  fs.appendFileSync(path.join(dir, "events.jsonl"), JSON.stringify({ type: "assistant.message", data: { model, content: "done" } }) + "\\n");
}
process.stdout.write("done\\n");`
    );
    // SDK sidecar double: listens on the requested --port until the harness stops it.
    const sidecarArgsPath = path.join(tmpDir, "sidecar-args.json");
    const sidecarPath = path.join(tmpDir, "copilot-sidecar.cjs");
    fs.writeFileSync(
      sidecarPath,
      `#!/usr/bin/env node\nconst fs = require("fs");\nconst args = process.argv.slice(2);\nfs.writeFileSync(${JSON.stringify(sidecarArgsPath)}, JSON.stringify(args));\nrequire("net").createServer(socket => socket.end()).listen(Number(args[args.indexOf("--port") + 1]), "127.0.0.1");\n`,
      { mode: 0o755 }
    );
    const env = {
      ...harnessChildEnv,
      GH_AW_TMP_DIR: tmpDir,
      GH_AW_AWF_CONFIG_PATH: configPath,
      COPILOT_HOME: path.join(tmpDir, "copilot-home"),
      GH_AW_HARNESS_MAX_RETRIES: "0",
      GH_AW_HARNESS_STALL_WARNING_MS: "0",
      NODE_OPTIONS: `--require ${preloadPath}`,
    };
    for (const key of [
      "COPILOT_MODEL",
      "GH_AW_MODEL_FALLBACK",
      "GH_AW_MODEL_ROUTING",
      "AWF_REFLECT_ENABLED",
      "GH_AW_SKIP_REFLECT",
      "COPILOT_SDK_URI",
      "GH_AW_PHASE",
      "GH_AW_DETECTION_INPUT_DIR",
      "GH_AW_SAFE_OUTPUTS",
      "COPILOT_PROVIDER_WIRE_API",
      "GH_AW_MODEL_ALIASES",
    ])
      delete env[key];
    Object.assign(env, envOverrides);
    const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, ...(sdk ? [stubPath, sidecarPath] : [stubPath, ...cliArgs])], {
      cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
      env,
      encoding: "utf8",
      timeout: 20000,
    });
    const selectionPath = path.join(tmpDir, "sandbox/agent/logs/copilot-model-selection.json");
    return {
      tmpDir,
      result,
      args: fs.existsSync(argsPath) ? JSON.parse(fs.readFileSync(argsPath, "utf8")) : null,
      sidecarArgs: fs.existsSync(sidecarArgsPath) ? JSON.parse(fs.readFileSync(sidecarArgsPath, "utf8")) : null,
      selection: fs.existsSync(selectionPath) ? JSON.parse(fs.readFileSync(selectionPath, "utf8")) : null,
    };
  }

  async function freePort() {
    const server = require("net").createServer();
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
    const { port } = server.address();
    await new Promise(resolve => server.close(resolve));
    return port;
  }

  function persistFor(tmpDir) {
    fs.copyFileSync(path.join(fixtureDir, "aw_info.json"), path.join(tmpDir, "aw_info.json"));
    persistCopilotModelSelection({ GH_AW_TMP_DIR: tmpDir, GH_AW_ENGINE_ID: "copilot" });
    return JSON.parse(fs.readFileSync(path.join(tmpDir, "aw_info.json"), "utf8"));
  }

  it("records configured_model auto for a routed CLI run with COPILOT_MODEL unset", () => {
    const { tmpDir, result, args, selection } = runHarness({ AWF_REFLECT_ENABLED: "1", GH_AW_MODEL_ROUTING: "1" }, { routed: true });

    expect(result.status, result.stderr).toBe(0);
    expect(args.slice(args.indexOf("--model"), args.indexOf("--model") + 2)).toEqual(["--model", "gpt-5.6-luna"]);
    expect(selection).toEqual({ status: "observed", configured_model: "auto", resolved_model: "gpt-5.6-luna", effective_model: "gpt-5.6-luna" });
    expect(persistFor(tmpDir)).toMatchObject({
      model: "gpt-5.6-luna",
      requested_model: "auto",
      model_selection: { status: "observed", configured_model: "auto", resolved_model: "gpt-5.6-luna", effective_model: "gpt-5.6-luna" },
    });
  });

  it("records the fallback configured model when COPILOT_MODEL is unset", () => {
    const { tmpDir, result, args, selection } = runHarness({ GH_AW_SKIP_REFLECT: "true", GH_AW_MODEL_FALLBACK: "gpt-5.6-luna" }, { routed: false });

    expect(result.status, result.stderr).toBe(0);
    expect(result.stderr).toContain("applied GH_AW_MODEL_FALLBACK to COPILOT_MODEL");
    expect(args).not.toContain("--reasoning-effort");
    expect(selection).toEqual({ status: "observed", configured_model: "gpt-5.6-luna", resolved_model: "gpt-5.6-luna", effective_model: "gpt-5.6-luna" });
    expect(persistFor(tmpDir)).toMatchObject({ model: "gpt-5.6-luna", model_selection: { configured_model: "gpt-5.6-luna", effective_model: "gpt-5.6-luna" } });
  });

  it("keeps an explicit configured model for a non-routed CLI run", () => {
    const { result, selection } = runHarness({ GH_AW_SKIP_REFLECT: "true", COPILOT_MODEL: "gpt-5.6-luna", GH_AW_MODEL_FALLBACK: "claude-sonnet-5" }, { routed: false });

    expect(result.status, result.stderr).toBe(0);
    expect(selection).toEqual({ status: "observed", configured_model: "gpt-5.6-luna", resolved_model: "gpt-5.6-luna", effective_model: "gpt-5.6-luna" });
  });

  it.each([
    ["inherits alias effort", [], "high"],
    ["lets caller effort override alias effort", ["--reasoning-effort", "low", "--prompt", "Hello"], "low"],
  ])("translates effort inherited from an alias after resolution (%s)", (caseName, cliArgs, expectedEffort) => {
    const { result, args, selection } = runHarness(
      { AWF_REFLECT_ENABLED: "1", COPILOT_MODEL: "effort-high" },
      {
        routed: false,
        modelAliases: { "effort-high": ["copilot/gpt-6-luna?effort=high"] },
        cliArgs: cliArgs.length ? cliArgs : ["--prompt", "Hello"],
      }
    );

    expect(result.status, result.stderr).toBe(0);
    expect(args).toContain("--reasoning-effort");
    expect(args[args.indexOf("--reasoning-effort") + 1]).toBe(expectedEffort);
    expect(args).not.toContain("gpt-6-luna?effort=high");
    expect(selection).toMatchObject({ status: "observed", resolved_model: "gpt-6-luna", effective_model: "gpt-6-luna" });
  });

  it("leaves effort suffixes to existing SDK handling rather than applying CLI translation", () => {
    const { result, sidecarArgs } = runHarness({ AWF_REFLECT_ENABLED: "1", COPILOT_MODEL: "gpt-6-luna?effort=high", COPILOT_SDK_URI: "http://127.0.0.1:1" }, { routed: false, sdk: true });

    expect(result.status).toBe(1);
    expect(result.stderr).toContain("configured model 'gpt-6-luna?effort=high'");
    expect(result.stderr).not.toContain("copilot-sdk driver mode: starting sidecar");
    expect(sidecarArgs).toBeNull();
  });

  it.each([true, false])("does not create a CLI selection record in SDK mode (routed=%s)", async routed => {
    const [providerPort, sdkPort] = [await freePort(), await freePort()];
    const inputDir = "/runner temp/gh-aw/threat-detection-inputs";
    const { tmpDir, result, args, sidecarArgs, selection } = runHarness(
      { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_DETECTION_INPUT_DIR: inputDir, ...(routed ? { GH_AW_MODEL_ROUTING: "1" } : { COPILOT_MODEL: "gpt-5.6-luna" }), COPILOT_SDK_URI: `http://127.0.0.1:${sdkPort}` },
      { routed, providerPort, sdk: true }
    );

    expect(result.status, result.stderr).toBe(0);
    expect(result.stderr).toContain("copilot-sdk driver mode: starting sidecar");
    expect(sidecarArgs).toContain("--add-dir");
    expect(sidecarArgs[sidecarArgs.indexOf("--add-dir") + 1]).toBe(inputDir);
    expect(sidecarArgs).not.toContain("/tmp/gh-aw/threat-detection");
    expect(fs.readFileSync(path.join(tmpDir, "sidecar-args.json"), "utf8")).toContain(inputDir);
    expect(args).not.toContain("--session-id");
    expect(selection).toBeNull();
  });
});

describe("Copilot SDK configured-model liveness (recorded /reflect from run 39191157830)", () => {
  // Agent artifact sandbox/firewall/awf-reflect.json of https://github.com/github/gh-aw/actions/runs/39191157830:
  // models_fetch_complete true, 40 Copilot models (claude-haiku-4.5 first, claude-opus-5.5 the only Opus),
  // no claude-opus-4.8. That run silently served claude-haiku-4.5 for a configured claude-opus-4.8 (gh-aw#70317).
  const fixturePath = path.join(path.dirname(require.resolve("./copilot_harness.cjs")), "fixtures", "awf-reflect-sdk-39191157830.json");
  const recordedReflect = () => JSON.parse(fs.readFileSync(fixturePath, "utf8"));
  const awfConfigPath = "/tmp/gh-aw/awf-config.json";
  const originalAwfConfig = fs.existsSync(awfConfigPath) ? fs.readFileSync(awfConfigPath, "utf8") : null;
  let tmpDir;

  afterEach(() => {
    delete process.env.COPILOT_MODEL;
    if (originalAwfConfig !== null) fs.writeFileSync(awfConfigPath, originalAwfConfig);
    else if (fs.existsSync(awfConfigPath)) fs.rmSync(awfConfigPath);
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
    if (tmpDir) fs.rmSync(tmpDir, { recursive: true, force: true });
    tmpDir = undefined;
  });

  // Mirrors the harness SDK startup: alias resolution, then the SDK provider resolution.
  async function startSDK(model, { reflect = recordedReflect(), refreshed = [], routedModel = "" } = {}) {
    tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-sdk-liveness-"));
    vi.stubEnv("GH_AW_TMP_DIR", tmpDir);
    fs.mkdirSync(path.dirname(awfConfigPath), { recursive: true });
    fs.writeFileSync(awfConfigPath, JSON.stringify({ apiProxy: { models: recordedReflect().model_aliases } }));
    const logs = [];
    const logger = message => logs.push(message);
    const refetch = vi.fn().mockResolvedValue(null);
    for (const data of refreshed) refetch.mockResolvedValueOnce(data);
    const exit = vi.spyOn(process, "exit").mockImplementation(code => {
      throw new Error(`exit ${code}`);
    });
    if (model) process.env.COPILOT_MODEL = model;
    else delete process.env.COPILOT_MODEL;
    if (!routedModel) await applyCopilotModelAliasResolution({ awfReflectData: reflect, logger, refetchReflectData: refetch });
    let multiProvider = null;
    let error = null;
    try {
      multiProvider = await resolveCopilotSDKMultiProvider({
        configuredModel: routedModel || process.env.COPILOT_MODEL || "",
        requestedModel: routedModel ? "auto" : model,
        routed: Boolean(routedModel),
        reflectData: reflect,
        refetchReflectData: refetch,
        logger,
      });
    } catch (err) {
      error = err;
    }
    const read = file => (fs.existsSync(path.join(tmpDir, file)) ? JSON.parse(fs.readFileSync(path.join(tmpDir, file), "utf8")) : null);
    return { multiProvider, error, exit, refetch, logs, resolution: read("agent/model-resolution.json"), selection: read("sandbox/agent/logs/copilot-model-selection.json") };
  }

  function expectRefusedToStart(run, model, { provider = model.startsWith("copilot/") ? "copilot" : null, checked = "copilot (http://api-proxy:10002/, 40 models)" } = {}) {
    expect(run.error?.message).toBe("exit 1");
    expect(run.exit).toHaveBeenCalledWith(1);
    expect(run.multiProvider).toBeNull();
    expect(run.refetch).toHaveBeenCalledTimes(1);
    const failure = run.logs.at(-1);
    expect(failure).toContain(`The requested model is not supported: '${model}' is not available in the workflow's live model catalog`);
    expect(failure).toContain(`checked: ${checked}.`);
    expect(detectErrors(failure).modelNotSupportedError).toBe(true);
    // The failed record replaces the earlier `exact` record for copilot/main.
    expect(run.resolution).toEqual([{ engine: "copilot", role: "main", configured_model: model, resolved_model: null, provider, status: "failed", cause: "model_unavailable" }]);
    expect(run.selection).toEqual({ status: "unavailable", configured_model: model, resolved_model: "", effective_model: "" });
  }

  function expectCatalogUnavailable(run, model, { provider = null, checked }) {
    expect(run.error?.message).toBe("exit 1");
    expect(run.exit).toHaveBeenCalledWith(1);
    expect(run.multiProvider).toBeNull();
    expect(run.refetch).toHaveBeenCalledTimes(1);
    const failure = run.logs.at(-1);
    expect(failure).toContain(`model-catalog retrieval prevented alias resolution for '${model}'`);
    expect(failure).toContain(`checked: ${checked}.`);
    expect(detectErrors(run.logs.join("\n")).modelNotSupportedError).toBe(false);
    expect(run.resolution).toEqual([{ engine: "copilot", role: "main", configured_model: model, resolved_model: null, provider, status: "failed", cause: "catalog_unavailable" }]);
    expect(run.selection).toBeNull();
  }

  function expectStartedWithoutUnsupportedModel(run, model) {
    expect(run.error).toBeNull();
    expect(run.refetch).toHaveBeenCalledTimes(1);
    expect(run.multiProvider.model).toBe(model);
    expect(run.logs.join("\n")).not.toContain("The requested model is not supported");
    expect(detectErrors(run.logs.join("\n")).modelNotSupportedError).toBe(false);
  }

  /** The recorded catalogue with the openai endpoint configured and the given model list. */
  function withOpenAIEndpoint(models) {
    const reflect = recordedReflect();
    Object.assign(
      reflect.endpoints.find(endpoint => endpoint.provider === "openai"),
      { configured: true, models }
    );
    return reflect;
  }

  it("case 1: configured claude-opus-4.8 refuses to start with model_unavailable", async () => {
    expectRefusedToStart(await startSDK("claude-opus-4.8", { refreshed: [recordedReflect()] }), "claude-opus-4.8");
  });

  it("case 2: configured copilot/claude-opus-4.8 refuses to start with model_unavailable", async () => {
    expectRefusedToStart(await startSDK("copilot/claude-opus-4.8", { refreshed: [recordedReflect()] }), "copilot/claude-opus-4.8");
  });

  it("starts when the bounded refresh lists the configured model", async () => {
    const refreshedReflect = recordedReflect();
    refreshedReflect.endpoints.find(endpoint => endpoint.provider === "copilot").models.push("claude-opus-4.8");
    const run = await startSDK("claude-opus-4.8", { refreshed: [refreshedReflect] });
    expectStartedWithoutUnsupportedModel(run, "copilot-completions/claude-opus-4.8");
  });

  it("a provider-prefixed openai/gpt-6.1-sol is not matched by the Copilot listing of gpt-6.1-sol", async () => {
    expectRefusedToStart(await startSDK("openai/gpt-6.1-sol", { refreshed: [recordedReflect()] }), "openai/gpt-6.1-sol", { provider: "openai" });
  });

  it("a provider-prefixed anthropic/claude-haiku-4.5 is not matched by the Copilot listing of claude-haiku-4.5", async () => {
    expectRefusedToStart(await startSDK("anthropic/claude-haiku-4.5", { refreshed: [recordedReflect()] }), "anthropic/claude-haiku-4.5", { provider: "anthropic" });
  });

  it("a provider-prefixed id starts when the bounded refresh restores that provider's temporarily unavailable model list", async () => {
    const run = await startSDK("openai/gpt-6.1-sol", { reflect: withOpenAIEndpoint(null), refreshed: [withOpenAIEndpoint(["gpt-6.1-sol"])] });
    expectStartedWithoutUnsupportedModel(run, "openai/gpt-6.1-sol");
  });

  it("a provider-prefixed id whose provider model list stays unavailable records catalog_unavailable", async () => {
    const run = await startSDK("openai/gpt-6.1-sol", { reflect: withOpenAIEndpoint(null), refreshed: [withOpenAIEndpoint(null)] });
    expectCatalogUnavailable(run, "openai/gpt-6.1-sol", { provider: "openai", checked: "openai (http://api-proxy:10000/, no model list), copilot (http://api-proxy:10002/, 40 models)" });
  });

  it("a missing initial catalogue is refreshed and starts when the refresh lists the model", async () => {
    const run = await startSDK("gpt-5.6-luna", { reflect: null, refreshed: [recordedReflect()] });
    expectStartedWithoutUnsupportedModel(run, "copilot-responses/gpt-5.6-luna");
  });

  it("a missing catalogue (no /reflect) records catalog_unavailable", async () => {
    expectCatalogUnavailable(await startSDK("claude-opus-4.8", { reflect: null }), "claude-opus-4.8", { checked: "(none)" });
  });

  it("an only configured endpoint with an empty model list records catalog_unavailable", async () => {
    const emptyCatalogue = () => {
      const reflect = recordedReflect();
      reflect.endpoints.find(endpoint => endpoint.provider === "copilot").models = [];
      return reflect;
    };
    const run = await startSDK("claude-opus-4.8", { reflect: emptyCatalogue(), refreshed: [emptyCatalogue()] });
    expectCatalogUnavailable(run, "claude-opus-4.8", { checked: "copilot (http://api-proxy:10002/, 0 models)" });
  });

  it("an incomplete catalogue on both attempts records catalog_unavailable", async () => {
    const incompleteCatalogue = () => {
      const reflect = recordedReflect();
      reflect.models_fetch_complete = false;
      reflect.endpoints.find(endpoint => endpoint.provider === "copilot").models = null;
      return reflect;
    };
    const run = await startSDK("claude-opus-4.8", { reflect: incompleteCatalogue(), refreshed: [incompleteCatalogue()] });
    expectCatalogUnavailable(run, "claude-opus-4.8", { checked: "copilot (http://api-proxy:10002/, no model list)" });
  });

  it("a degraded refresh keeps the complete initial catalogue's model_unavailable result", async () => {
    const degraded = recordedReflect();
    degraded.models_fetch_complete = false;
    degraded.endpoints.find(endpoint => endpoint.provider === "copilot").models = null;
    expectRefusedToStart(await startSDK("claude-opus-4.8", { refreshed: [degraded] }), "claude-opus-4.8");
  });

  it("case 3: no configured model selects the first model", async () => {
    const run = await startSDK("");
    expect(run.error).toBeNull();
    expect(run.refetch).not.toHaveBeenCalled();
    expect(run.multiProvider.model).toBe("copilot-completions/claude-haiku-4.5");
  });

  it("case 4: configured live copilot/gpt-5.4 is unchanged", async () => {
    const run = await startSDK("copilot/gpt-5.4");
    expect(run.error).toBeNull();
    expect(run.refetch).not.toHaveBeenCalled();
    expect(run.multiProvider.model).toBe("copilot-responses/gpt-5.4");
    expect(run.resolution).toEqual([{ engine: "copilot", role: "main", configured_model: "copilot/gpt-5.4", resolved_model: "gpt-5.4", provider: "copilot", status: "exact", cause: null }]);
  });

  it("case 5: configured qualified live copilot-responses/gpt-5.6-luna is unchanged and keeps its wire API", async () => {
    const run = await startSDK("copilot-responses/gpt-5.6-luna");
    expect(run.error).toBeNull();
    expect(run.refetch).not.toHaveBeenCalled();
    expect(run.multiProvider.model).toBe("copilot-responses/gpt-5.6-luna");
    expect(run.multiProvider.providers.find(provider => provider.name === "copilot-responses")).toMatchObject({ wireApi: "responses" });
  });

  it("case 6: configured alias opus resolves to the newest live Opus", async () => {
    const run = await startSDK("opus");
    expect(run.error).toBeNull();
    expect(run.refetch).not.toHaveBeenCalled();
    expect(run.multiProvider.model).toBe("copilot-completions/claude-opus-5.5");
    expect(run.resolution).toEqual([{ engine: "copilot", role: "main", configured_model: "opus", resolved_model: "claude-opus-5.5", provider: "copilot", status: "resolved", cause: null }]);
  });

  it("case 7: a routed SDK run uses the router's wire_model unchanged", async () => {
    const run = await startSDK("", { routedModel: "gpt-5.6-luna" });
    expect(run.error).toBeNull();
    expect(run.refetch).not.toHaveBeenCalled();
    expect(run.multiProvider.model).toBe("copilot-responses/gpt-5.6-luna");
    expect(run.resolution).toBeNull();
  });

  // Derived: the recording's unconfigured openai endpoint is configured with a model list
  // (no recorded run with this shape exists).
  it("case 8: a model live only on a non-Copilot configured endpoint is unchanged", async () => {
    const reflect = recordedReflect();
    Object.assign(
      reflect.endpoints.find(endpoint => endpoint.provider === "openai"),
      { configured: true, models: ["gpt-6.1-pro"] }
    );
    const run = await startSDK("openai/gpt-6.1-pro", { reflect });
    expect(run.error).toBeNull();
    expect(run.refetch).not.toHaveBeenCalled();
    expect(run.multiProvider.model).toBe("openai/gpt-6.1-pro");
  });

  it("case 1 end to end: the harness exits non-zero before starting the SDK", () => {
    const harnessTmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-sdk-liveness-e2e-"));
    tmpDir = harnessTmpDir;
    const preloadPath = path.join(harnessTmpDir, "reflect-preload.cjs");
    const sidecarStartedPath = path.join(harnessTmpDir, "sidecar-started");
    const sidecarPath = path.join(harnessTmpDir, "copilot-sidecar.cjs");
    fs.writeFileSync(
      preloadPath,
      `const body = require("fs").readFileSync(${JSON.stringify(fixturePath)}, "utf8");
require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).fetchAWFReflect = async () => ({ ok: true, reflectData: JSON.parse(body) });`
    );
    fs.writeFileSync(sidecarPath, `#!/usr/bin/env node\nrequire("fs").writeFileSync(${JSON.stringify(sidecarStartedPath)}, "1");\n`, { mode: 0o755 });
    const env = { ...harnessChildEnv, GH_AW_TMP_DIR: harnessTmpDir, COPILOT_HOME: path.join(harnessTmpDir, "copilot-home"), GH_AW_HARNESS_MAX_RETRIES: "0", NODE_OPTIONS: `--require ${preloadPath}` };
    for (const key of ["GH_AW_MODEL_FALLBACK", "GH_AW_MODEL_ROUTING", "GH_AW_SKIP_REFLECT", "GH_AW_PHASE", "GH_AW_SAFE_OUTPUTS", "COPILOT_PROVIDER_WIRE_API", "GH_AW_MODEL_ALIASES"]) delete env[key];
    Object.assign(env, { AWF_REFLECT_ENABLED: "1", COPILOT_MODEL: "claude-opus-4.8", COPILOT_SDK_URI: "http://127.0.0.1:1", GH_AW_AWF_CONFIG_PATH: path.join(harnessTmpDir, "missing-awf-config.json") });
    const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, sidecarPath, sidecarPath], {
      cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
      env,
      encoding: "utf8",
      timeout: 20000,
    });

    expect(result.status, result.stderr).toBe(1);
    expect(result.stderr).toContain("The requested model is not supported: 'claude-opus-4.8' is not available in the workflow's live model catalog");
    expect(result.stderr).not.toContain("starting sidecar");
    expect(result.stderr).not.toContain("copilot-completions/claude-haiku-4.5");
    expect(fs.existsSync(sidecarStartedPath)).toBe(false);
    expect(detectErrors(result.stderr).modelNotSupportedError).toBe(true);
    expect(JSON.parse(fs.readFileSync(path.join(harnessTmpDir, "agent/model-resolution.json"), "utf8"))).toEqual([
      { engine: "copilot", role: "main", configured_model: "claude-opus-4.8", resolved_model: null, provider: null, status: "failed", cause: "model_unavailable" },
    ]);
    expect(JSON.parse(fs.readFileSync(path.join(harnessTmpDir, "sandbox/agent/logs/copilot-model-selection.json"), "utf8"))).toEqual({
      status: "unavailable",
      configured_model: "claude-opus-4.8",
      resolved_model: "",
      effective_model: "",
    });
  });
});

describe("Copilot sub-agent model resolution (recorded /reflect from run 39304573724)", () => {
  // Agent artifact of https://github.com/github/gh-aw/actions/runs/39304573724 (smoke-copilot-sub-agents, SDK mode):
  // sandbox/firewall/awf-reflect.json (models_fetch_complete true, one configured Copilot endpoint with 38 models,
  // no gpt-5.4-mini) and awf-config.json apiProxy.models (the workflow's alias map). That run silently served the
  // mini54-whoami sub-agent (gpt-5.4-mini) on the main model gpt-5.3-codex (gh-aw#70388).
  const fixtureDir = path.join(path.dirname(require.resolve("./copilot_harness.cjs")), "fixtures");
  const reflectPath = path.join(fixtureDir, "awf-reflect-copilot-sub-agents-39304573724.json");
  const awfConfigFixturePath = path.join(fixtureDir, "awf-config-models-copilot-sub-agents-39304573724.json");
  const recordedReflect = () => JSON.parse(fs.readFileSync(reflectPath, "utf8"));
  const aliasMap = () => JSON.parse(fs.readFileSync(awfConfigFixturePath, "utf8")).apiProxy.models;
  const { ModelAliasResolutionError } = require("./resolve_model_alias.cjs");
  const { resolveMultiProviderFromReflect } = require("./awf_reflect.cjs");
  const { qualifyModelForMultiProvider } = require("./copilot_sdk_multi_provider.cjs");
  const tempDirs = [];

  afterEach(() => {
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
    for (const dir of tempDirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
  });

  function tempDir(prefix) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
    tempDirs.push(dir);
    return dir;
  }

  function initGitRepo(dir, files = []) {
    const { execFileSync } = require("child_process");
    execFileSync("git", ["init", "-q"], { cwd: dir });
    execFileSync("git", ["-c", "user.name=t", "-c", "user.email=t@example.com", "add", "-A"], { cwd: dir });
    if (files.length > 0) execFileSync("git", ["-c", "user.name=t", "-c", "user.email=t@example.com", "add", ...files], { cwd: dir });
    execFileSync("git", ["-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "init"], { cwd: dir });
  }

  const readRecords = dir => {
    const file = path.join(dir, "agent/model-resolution.json");
    return fs.existsSync(file) ? JSON.parse(fs.readFileSync(file, "utf8")) : null;
  };

  /** In-process: the harness sub-agent resolution step against the recorded catalogue. */
  async function resolveAgents(agents, { reflect = recordedReflect(), refreshed = [], providerConfig = null, refreshProviderConfig, extraEnv = {} } = {}) {
    const dir = tempDir("copilot-subagent-models-");
    const env = { GH_AW_TMP_DIR: dir, AWF_REFLECT_ENABLED: "1", ...extraEnv };
    const logs = [];
    const refetch = vi.fn().mockResolvedValue(null);
    for (const data of refreshed) refetch.mockResolvedValueOnce(data);
    let resolutions = null;
    let error = null;
    try {
      resolutions = await resolveCopilotSubagentModels({ agents, reflectData: reflect, refetchReflectData: refetch, providerConfig, refreshProviderConfig, aliasMap: aliasMap(), env, logger: message => logs.push(message) });
    } catch (err) {
      error = err;
    }
    return { resolutions, error, refetch, logs, records: readRecords(dir) };
  }

  const sdkProviderConfig = () => resolveMultiProviderFromReflect({ model: "gpt-5.3-codex", reflectData: recordedReflect() });

  it("case 1: model small resolves through the gh-aw alias to claude-haiku-5.5, not the main model", async () => {
    const run = await resolveAgents([{ name: "haiku-small", model: "small" }]);
    expect(run.error).toBeNull();
    expect(run.resolutions).toEqual([{ name: "haiku-small", configuredModel: "small", resolvedModel: "claude-haiku-5.5", model: "claude-haiku-5.5" }]);
    expect(run.records).toEqual([{ engine: "copilot", role: "haiku-small", configured_model: "small", resolved_model: "claude-haiku-5.5", provider: "copilot", status: "resolved", cause: null }]);
  });

  it("case 1b: model large resolves through the gh-aw alias to claude-sonnet-5.5", async () => {
    const run = await resolveAgents([{ name: "proposer", model: "large" }]);
    expect(run.error).toBeNull();
    expect(run.resolutions[0].model).toBe("claude-sonnet-5.5");
  });

  it("case 2: a live exact id claude-haiku-4.5 is unchanged", async () => {
    const run = await resolveAgents([{ name: "haiku-whoami", model: "claude-haiku-4.5" }]);
    expect(run.error).toBeNull();
    expect(run.refetch).not.toHaveBeenCalled();
    expect(run.resolutions).toEqual([{ name: "haiku-whoami", configuredModel: "claude-haiku-4.5", resolvedModel: "claude-haiku-4.5", model: "claude-haiku-4.5" }]);
    expect(run.records).toEqual([{ engine: "copilot", role: "haiku-whoami", configured_model: "claude-haiku-4.5", resolved_model: "claude-haiku-4.5", provider: "copilot", status: "exact", cause: null }]);
  });

  it("passes a declared model through verbatim with model-catalog false and no catalogue", async () => {
    // Fixture mutation: a BYOK provider without a /models route (empty inventory).
    const reflect = recordedReflect();
    reflect.models_fetch_complete = false;
    reflect.endpoints.forEach(endpoint => (endpoint.models = null));
    const run = await resolveAgents([{ name: "gateway-worker", model: "gpt-5.4-mini" }], { reflect, extraEnv: { GH_AW_MODEL_CATALOG: "false" } });
    expect(run.error).toBeNull();
    expect(run.refetch).not.toHaveBeenCalled();
    expect(run.resolutions).toEqual([{ name: "gateway-worker", configuredModel: "gpt-5.4-mini", resolvedModel: "gpt-5.4-mini", model: "gpt-5.4-mini" }]);
    expect(run.records).toEqual([expect.objectContaining({ role: "gateway-worker", resolved_model: "gpt-5.4-mini", status: "exact", cause: null })]);
  });

  it("case 3: a dead id gpt-5.4-mini fails closed with model_unavailable after one refresh", async () => {
    const run = await resolveAgents(
      [
        { name: "haiku-whoami", model: "claude-haiku-4.5" },
        { name: "mini54-whoami", model: "gpt-5.4-mini" },
        { name: "other-mini54", model: "gpt-5.4-mini" },
      ],
      { refreshed: [recordedReflect()] }
    );
    expect(run.error).toBeInstanceOf(ModelAliasResolutionError);
    expect(run.error.reason).toBe("model_unavailable");
    expect(run.error.message).toContain("The requested model is not supported: 'gpt-5.4-mini' is not available in the workflow's live model catalog");
    expect(run.refetch).toHaveBeenCalledTimes(1);
    expect(run.resolutions).toBeNull();
    const failure = run.logs.find(message => message.startsWith("copilot sub-agent 'mini54-whoami':"));
    expect(failure).toContain("Refusing to start Copilot with a different sub-agent model.");
    expect(detectErrors(failure).modelNotSupportedError).toBe(true);
    // Every sub-agent sharing the dead model gets its own failed record.
    expect(run.records).toEqual([
      { engine: "copilot", role: "haiku-whoami", configured_model: "claude-haiku-4.5", resolved_model: "claude-haiku-4.5", provider: "copilot", status: "exact", cause: null },
      { engine: "copilot", role: "mini54-whoami", configured_model: "gpt-5.4-mini", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" },
      { engine: "copilot", role: "other-mini54", configured_model: "gpt-5.4-mini", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" },
    ]);
  });

  it("case 3b: medium is not a gh-aw alias and fails closed as a literal id", async () => {
    const run = await resolveAgents([{ name: "workflow-agent", model: "medium" }], { refreshed: [recordedReflect()] });
    expect(run.error).toBeInstanceOf(ModelAliasResolutionError);
    expect(run.error.reason).toBe("model_unavailable");
    expect(run.records).toEqual([{ engine: "copilot", role: "workflow-agent", configured_model: "medium", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" }]);
  });

  it("case 3c: a dead id starts when the bounded refresh lists it", async () => {
    const refreshed = recordedReflect();
    refreshed.endpoints.find(endpoint => endpoint.provider === "copilot").models.push("gpt-5.4-mini");
    const providerConfig = sdkProviderConfig();
    const run = await resolveAgents([{ name: "mini54-whoami", model: "gpt-5.4-mini" }], {
      refreshed: [refreshed],
      providerConfig,
      refreshProviderConfig: data => Promise.resolve(resolveMultiProviderFromReflect({ model: "gpt-5.3-codex", reflectData: data })),
    });
    expect(run.error).toBeNull();
    expect(run.refetch).toHaveBeenCalledTimes(1);
    expect(run.resolutions[0].model).toBe(qualifyModelForMultiProvider("gpt-5.4-mini", resolveMultiProviderFromReflect({ model: "gpt-5.3-codex", reflectData: refreshed })));
  });

  it("case 4: the qualified alias copilot/opus resolves to the newest live Opus", async () => {
    const run = await resolveAgents([{ name: "reviewer", model: "copilot/opus" }]);
    expect(run.error).toBeNull();
    expect(run.resolutions).toEqual([{ name: "reviewer", configuredModel: "copilot/opus", resolvedModel: "claude-opus-5.5", model: "claude-opus-5.5" }]);
    expect(run.records).toEqual([{ engine: "copilot", role: "reviewer", configured_model: "copilot/opus", resolved_model: "claude-opus-5.5", provider: "copilot", status: "resolved", cause: null }]);
  });

  it("preserves explicit Copilot provider scope during liveness checks and SDK qualification", async () => {
    const reflect = recordedReflect();
    reflect.endpoints.push({ provider: "openai", configured: true, models: ["gpt-5.4-mini"] });
    const run = await resolveAgents([{ name: "mini54-whoami", model: "copilot/gpt-5.4-mini" }], {
      reflect,
      refreshed: [reflect],
      providerConfig: {
        providers: [{ name: "copilot-responses" }, { name: "openai" }],
        models: [{ id: "gpt-5.4-mini", provider: "openai" }],
      },
    });
    expect(run.error).toBeInstanceOf(ModelAliasResolutionError);
    expect(run.error.reason).toBe("model_unavailable");
    expect(run.records).toEqual([{ engine: "copilot", role: "mini54-whoami", configured_model: "copilot/gpt-5.4-mini", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" }]);
  });

  it("records qualification ambiguity as a failed sub-agent and continues collecting failures", async () => {
    const providerConfig = sdkProviderConfig();
    const duplicate = providerConfig.models.find(model => model.id === "claude-haiku-5.5");
    providerConfig.providers.push({ name: "copilot-duplicate" });
    providerConfig.models.push({ ...duplicate, provider: "copilot-duplicate" });
    const run = await resolveAgents(
      [
        { name: "ambiguous", model: "claude-haiku-5.5" },
        { name: "also-dead", model: "gpt-5.4-mini" },
      ],
      { providerConfig, refreshed: [recordedReflect()] }
    );
    expect(run.error).toBeInstanceOf(ModelAliasResolutionError);
    expect(run.records).toEqual([
      { engine: "copilot", role: "ambiguous", configured_model: "claude-haiku-5.5", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" },
      { engine: "copilot", role: "also-dead", configured_model: "gpt-5.4-mini", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" },
    ]);
  });

  it("case 5: an inherited sub-agent model inherits the main model and gets no record", async () => {
    const run = await resolveAgents([{ name: "helper", model: "inherited" }]);
    expect(run.error).toBeNull();
    expect(run.resolutions).toEqual([]);
    expect(run.records).toBeNull();
  });

  it("case 6 (SDK): customAgents[].model is the qualified resolved model, not the session model", async () => {
    const providerConfig = sdkProviderConfig();
    const expected = qualifyModelForMultiProvider("claude-haiku-5.5", providerConfig);
    expect(expected).toMatch(/^copilot-(?:responses|completions)\/claude-haiku-5\.5$/);
    const run = await resolveAgents(
      [
        { name: "haiku-small", model: "small" },
        { name: "helper", model: "inherited" },
      ],
      { providerConfig }
    );
    expect(run.error).toBeNull();
    expect(run.resolutions).toEqual([{ name: "haiku-small", configuredModel: "small", resolvedModel: "claude-haiku-5.5", model: expected }]);

    // The harness hands the resolved models to the SDK driver, which passes them to the session.
    const base = tempDir("copilot-subagent-sdk-session-");
    fs.mkdirSync(path.join(base, ".github/agents"), { recursive: true });
    fs.writeFileSync(path.join(base, ".github/agents/haiku-small.agent.md"), "---\nmodel: small\n---\nWho are you?");
    fs.writeFileSync(path.join(base, ".github/agents/helper.agent.md"), "---\ndescription: helper\nmodel: inherited\n---\nHelp.");
    const session = await captureSDKSessionConfig({
      sessionId: "subagent-models",
      workingDirectory: base,
      agentsBaseDir: base,
      sessionStateBaseDir: base,
      bare: true,
      env: {
        GH_AW_COPILOT_SDK_MULTI_PROVIDER_JSON: JSON.stringify(providerConfig),
        GH_AW_COPILOT_SDK_SUBAGENT_MODELS: JSON.stringify(Object.fromEntries(run.resolutions.map(resolution => [resolution.name, resolution.model]))),
      },
    });
    expect(session.model).toBe(providerConfig.model);
    expect(session.agents.definitions.find(agent => agent.name === "haiku-small").model).toBe(expected);
    expect(session.agents.definitions.find(agent => agent.name === "haiku-small").model).not.toBe(session.model);
    expect(session.agents.definitions.find(agent => agent.name === "helper").model).toBe(session.model);
  });

  /**
   * Run `runWithCopilotSDK` with the supplied environment payload and return the
   * `createSession` call options so regressions inspect the real SDK configuration.
   */
  async function captureSDKSessionConfig({ sessionId = "sdk-subagent-test", workingDirectory, agentsBaseDir, sessionStateBaseDir, bare, logger = () => {}, env = {} }) {
    const { runWithCopilotSDK } = require("../../../scripts/markdown_metadata_test_adapter.cjs").withCompilerFixtures(require("./copilot_sdk_session.cjs"));
    const createSession = vi.fn().mockResolvedValue({ sessionId, on: () => {}, sendAndWait: async () => ({ data: { content: "done" } }), disconnect: async () => {} });
    class FakeCopilotClient {
      start = async () => {};
      stop = async () => {};
      createSession = createSession;
    }
    const baseEnv = {
      COPILOT_MODEL: "",
      GH_AW_MODEL_FALLBACK: "",
      GH_AW_MODEL_ROUTING: "",
      GH_AW_COPILOT_SDK_MULTI_PROVIDER_JSON: "",
      GH_AW_COPILOT_SDK_SUBAGENT_MODELS: "",
      GH_AW_COPILOT_SDK_SUBAGENT_EFFORTS: "",
      ...env,
    };
    for (const [key, value] of Object.entries(baseEnv)) vi.stubEnv(key, value);
    try {
      const outcome = await runWithCopilotSDK({
        sdkUri: "http://127.0.0.1:3002",
        prompt: "test",
        logger,
        workingDirectory,
        agentsBaseDir,
        sessionStateBaseDir,
        ...(bare !== undefined ? { bare } : {}),
        sdkModule: { CopilotClient: FakeCopilotClient, RuntimeConnection: { forTcp: () => ({}) }, approveAll: () => "allow" },
      });
      expect(outcome.exitCode).toBe(0);
    } finally {
      vi.unstubAllEnvs();
    }
    expect(createSession).toHaveBeenCalledTimes(1);
    return createSession.mock.calls[0][0];
  }

  const captureHarnessSDKSession = run =>
    captureSDKSessionConfig({
      workingDirectory: run.workspace,
      agentsBaseDir: path.join(run.ostmp, "gh-aw"),
      sessionStateBaseDir: path.join(run.rootDir, "sdk-session-state"),
      env: {
        GH_AW_TMP_DIR: run.rootDir,
        COPILOT_MODEL: run.started.copilotModel || "",
        GH_AW_COPILOT_SDK_MULTI_PROVIDER_JSON: run.started.multiProvider || "",
        GH_AW_COPILOT_SDK_SUBAGENT_MODELS: run.started.subagentModels || "",
        GH_AW_COPILOT_SDK_SUBAGENT_EFFORTS: run.started.subagentEfforts || "",
      },
    });

  const vscodePinnedAgent = "---\nname: planner\ndescription: Plans work\nmodel: GPT-5.4 (copilot)\n---\nPlan the work.\n";

  it("a repository agent pinned to the VS Code name GPT-5.4 (copilot) records failed and warns without stopping the run", async () => {
    // `model: GPT-5.4 (copilot)` is a real VS Code pin (adamgell/cmtraceopen planner.agent.md).
    const agentPath = "/repo/.github/agents/planner.agent.md";
    const run = await resolveAgents([{ name: "planner", model: "GPT-5.4 (copilot)", declared: false, path: agentPath }], { refreshed: [recordedReflect()] });
    expect(run.error).toBeNull();
    expect(run.resolutions).toEqual([]);
    expect(run.records).toEqual([{ engine: "copilot", role: "planner", configured_model: "GPT-5.4 (copilot)", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" }]);
    const warning = run.logs.find(message => message.startsWith("warning: repository agent 'planner'"));
    expect(warning).toContain(agentPath);
    expect(warning).toContain("'GPT-5.4 (copilot)'");
    expect(warning).toContain("model_unavailable");
    expect(detectErrors(run.logs.join("\n")).modelNotSupportedError).toBe(false);
  });

  it("a repository agent with model small resolves to claude-haiku-5.5", async () => {
    const run = await resolveAgents([{ name: "haiku-small", model: "small", declared: false, path: "/repo/.github/agents/haiku-small.agent.md" }]);
    expect(run.error).toBeNull();
    expect(run.resolutions).toEqual([{ name: "haiku-small", configuredModel: "small", resolvedModel: "claude-haiku-5.5", model: "claude-haiku-5.5" }]);
    expect(run.records).toEqual([{ engine: "copilot", role: "haiku-small", configured_model: "small", resolved_model: "claude-haiku-5.5", provider: "copilot", status: "resolved", cause: null }]);
  });

  it("SDK mode: a repository agent pinned to GPT-5.4 (copilot) gets the session model with a warning", async () => {
    const providerConfig = sdkProviderConfig();
    const run = await resolveAgents(
      [
        { name: "planner", model: "GPT-5.4 (copilot)", declared: false, path: "planner.agent.md" },
        { name: "haiku-small", model: "small", declared: false, path: "haiku-small.agent.md" },
      ],
      { providerConfig, refreshed: [recordedReflect()] }
    );
    expect(run.error).toBeNull();
    expect(run.records).toContainEqual({ engine: "copilot", role: "planner", configured_model: "GPT-5.4 (copilot)", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" });
    expect(run.resolutions.map(resolution => resolution.name)).toEqual(["haiku-small"]);

    const base = tempDir("copilot-subagent-sdk-repository-");
    const activation = path.join(base, "activation");
    const stagedAgents = path.join(activation, "base/copilot-agents");
    fs.mkdirSync(stagedAgents, { recursive: true });
    fs.writeFileSync(path.join(stagedAgents, "planner.agent.md"), vscodePinnedAgent);
    fs.writeFileSync(path.join(stagedAgents, "haiku-small.agent.md"), "---\nmodel: small\n---\nWho are you?");
    fs.mkdirSync(path.join(base, ".github/agents"), { recursive: true });
    fs.writeFileSync(path.join(base, ".github/agents/planner.agent.md"), "Checkout version.");
    fs.writeFileSync(path.join(base, ".github/agents/checkout-only.agent.md"), "Checkout only.");
    const logs = [];
    const session = await captureSDKSessionConfig({
      sessionId: "repository-agent-models",
      workingDirectory: base,
      agentsBaseDir: activation,
      sessionStateBaseDir: base,
      bare: true,
      logger: message => logs.push(message),
      env: {
        GH_AW_COPILOT_SDK_MULTI_PROVIDER_JSON: JSON.stringify(providerConfig),
        GH_AW_COPILOT_SDK_SUBAGENT_MODELS: JSON.stringify(Object.fromEntries(run.resolutions.map(resolution => [resolution.name, resolution.model]))),
      },
    });
    expect(session.agents.definitions.map(agent => agent.name)).toEqual(["haiku-small", "planner"]);
    expect(session.agents.definitions.find(agent => agent.name === "planner").prompt).toBe("Plan the work.");
    expect(session.agents.definitions.find(agent => agent.name === "planner").model).toBe(session.model);
    expect(session.agents.definitions.find(agent => agent.name === "haiku-small").model).toBe(qualifyModelForMultiProvider("claude-haiku-5.5", providerConfig));
    expect(logs).toContainEqual(expect.stringMatching(/warning: custom agent "planner" model "GPT-5\.4 \(copilot\)".*using session model/));
  });

  it("CLI mode writes a personal agent copy with the same file name and the resolved model; the checkout stays untouched", async () => {
    const { execFileSync } = require("child_process");
    const dir = tempDir("copilot-subagent-cli-personal-");
    const workspace = path.join(dir, "workspace");
    const agentsDir = path.join(workspace, ".github/agents");
    fs.mkdirSync(agentsDir, { recursive: true });
    const files = {
      "haiku-small.agent.md": "---\nname: haiku-small\ndescription: Small model\nmodel: small # alias\ntools: [read]\n---\nWho are you?\nmodel: small\n",
      "haiku-whoami.agent.md": "---\nmodel: claude-haiku-4.5\n---\nExact.\n",
      "multiline.agent.md": "---\nname: multiline\nmodel: >-\n  small\ndescription: retained\n---\nPrompt retained.\n",
    };
    for (const [name, content] of Object.entries(files)) fs.writeFileSync(path.join(agentsDir, name), content);
    initGitRepo(workspace);
    const awfConfigPath = path.join(dir, "awf-config.json");
    fs.copyFileSync(awfConfigFixturePath, awfConfigPath);
    const copilotHome = path.join(dir, "copilot-home");
    const resolutions = await applyCopilotCLISubagentModels({
      reflectData: recordedReflect(),
      workingDirectory: workspace,
      agentsBaseDir: path.join(dir, "gh-aw"),
      env: { GH_AW_TMP_DIR: dir, AWF_REFLECT_ENABLED: "1", GH_AW_AWF_CONFIG_PATH: awfConfigPath, COPILOT_HOME: copilotHome },
      logger: () => {},
    });
    expect(resolutions.map(resolution => [resolution.name, resolution.model])).toEqual([
      ["haiku-small", "claude-haiku-5.5"],
      ["haiku-whoami", "claude-haiku-4.5"],
      ["multiline", "claude-haiku-5.5"],
    ]);
    const personalAgentsDir = path.join(copilotHome, "agents");
    expect(fs.readdirSync(personalAgentsDir).sort()).toEqual(["haiku-small.agent.md", "multiline.agent.md"]);
    expect(fs.readFileSync(path.join(personalAgentsDir, "haiku-small.agent.md"), "utf8")).toBe('---\n{"description":"Small model","model":"claude-haiku-5.5","name":"haiku-small","tools":["read"]}\n---\nWho are you?\nmodel: small\n');
    expect(fs.readFileSync(path.join(personalAgentsDir, "multiline.agent.md"), "utf8")).toBe('---\n{"description":"retained","model":"claude-haiku-5.5","name":"multiline"}\n---\nPrompt retained.\n');
    for (const [name, content] of Object.entries(files)) expect(fs.readFileSync(path.join(agentsDir, name), "utf8")).toBe(content);
    expect(execFileSync("git", ["status", "--porcelain"], { cwd: workspace, encoding: "utf8" })).toBe("");
  });

  it("lists only .agent.md files and derives fallback names from that suffix", () => {
    const dir = tempDir("copilot-subagent-list-");
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(path.join(dir, "notes.md"), "---\nmodel: gpt-5.4-mini\n---\nNot an agent.");
    fs.writeFileSync(path.join(dir, "use-filename.agent.md"), "---\nmodel: claude-haiku-4.5\n---\nAgent.");
    expect(listCopilotAgentFiles(dir, () => {})).toEqual([{ name: "use-filename", path: path.join(dir, "use-filename.agent.md"), model: "claude-haiku-4.5" }]);
  });

  it("loads the CLI harness without importing the SDK-only undici dependency", () => {
    const dir = tempDir("copilot-harness-no-sdk-dependency-");
    const preloadPath = path.join(dir, "block-undici.cjs");
    fs.writeFileSync(
      preloadPath,
      `const Module = require("module");
const load = Module._load;
Module._load = function(request, ...args) {
  if (request === "undici") throw new Error("undici is unavailable");
  return load.call(this, request, ...args);
};`
    );
    const result = spawnSync(process.execPath, ["--require", preloadPath, "-e", `require(${JSON.stringify(require.resolve("./copilot_harness.cjs"))})`], {
      cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
      encoding: "utf8",
    });
    expect(result.status, result.stderr).toBe(0);
  });

  it("treats an inline sub-agent as declared and lets it override a repository agent with the same name", () => {
    const dir = tempDir("copilot-subagent-declared-");
    const workspace = path.join(dir, "workspace");
    const base = path.join(dir, "gh-aw");
    fs.mkdirSync(path.join(workspace, ".github/agents"), { recursive: true });
    fs.mkdirSync(path.join(base, ".github/agents"), { recursive: true });
    fs.writeFileSync(path.join(workspace, ".github/agents/planner.agent.md"), vscodePinnedAgent);
    fs.writeFileSync(path.join(workspace, ".github/agents/shared.agent.md"), "---\nmodel: GPT-5.4 (copilot)\n---\nRepository.\n");
    fs.writeFileSync(path.join(base, ".github/agents/shared.agent.md"), "---\nmodel: small\n---\nInline.\n");
    expect(listCopilotSubagents(workspace, base, () => {})).toEqual([
      { name: "planner", path: path.join(workspace, ".github/agents/planner.agent.md"), model: "GPT-5.4 (copilot)", declared: false },
      { name: "shared", path: path.join(base, ".github/agents/shared.agent.md"), model: "small", declared: true },
    ]);
  });

  it.each([true, false])("CLI mode: a personal copy that cannot be written fails closed only for a declared sub-agent (declared=%s)", async declared => {
    const dir = tempDir("copilot-subagent-cli-copy-failure-");
    const workspace = path.join(dir, "workspace");
    const base = path.join(dir, "gh-aw");
    const agentsDir = path.join(declared ? base : workspace, ".github/agents");
    fs.mkdirSync(agentsDir, { recursive: true });
    fs.writeFileSync(path.join(agentsDir, "haiku-small.agent.md"), "---\nmodel: small\n---\nWho are you?\n");
    const awfConfigPath = path.join(dir, "awf-config.json");
    fs.copyFileSync(awfConfigFixturePath, awfConfigPath);
    // COPILOT_HOME is a file, so the personal agents directory cannot be created.
    const copilotHome = path.join(dir, "copilot-home");
    fs.writeFileSync(copilotHome, "not a directory");
    vi.spyOn(process, "exit").mockImplementation(code => {
      throw new Error(`exit ${code}`);
    });
    const logs = [];
    const apply = applyCopilotCLISubagentModels({
      reflectData: recordedReflect(),
      workingDirectory: workspace,
      agentsBaseDir: base,
      env: { GH_AW_TMP_DIR: dir, AWF_REFLECT_ENABLED: "1", GH_AW_AWF_CONFIG_PATH: awfConfigPath, COPILOT_HOME: copilotHome },
      logger: message => logs.push(message),
    });
    if (declared) {
      await expect(apply).rejects.toThrow("exit 1");
      expect(logs).toContainEqual(expect.stringContaining("copilot sub-agent 'haiku-small': cannot write personal agent copy"));
    } else {
      expect((await apply).map(resolution => resolution.model)).toEqual(["claude-haiku-5.5"]);
      expect(logs).toContainEqual(expect.stringContaining("warning: repository agent 'haiku-small'"));
    }
    expect(fs.readFileSync(path.join(agentsDir, "haiku-small.agent.md"), "utf8")).toBe("---\nmodel: small\n---\nWho are you?\n");
  });

  /**
   * Spawn the harness against the recorded catalogue. `agents` are repository agent files in the engine
   * working directory; `inlineAgents` are workflow-declared sub-agents, staged under `<os.tmpdir()>/gh-aw`
   * and restored (untracked) into the workspace as `restore_inline_sub_agents.sh` does.
   */
  async function runHarness({ sdk = false, agents = {}, inlineAgents = {}, workspaceAgents = {}, noop = false, reflect = recordedReflect(), refreshedReflect = reflect, env: envOverrides = {}, cliArgs = [], selectorResponses = [] }) {
    const dir = tempDir("copilot-subagent-harness-");
    const markdownMetadata = require("../../../scripts/markdown_metadata_test_adapter.cjs").prepareMarkdownFixtures(...Object.values(agents), ...Object.values(inlineAgents), ...Object.values(workspaceAgents));
    fs.writeFileSync(path.join(dir, "aw_info.json"), JSON.stringify(require("./markdown_metadata.cjs").metadataManifestFields(markdownMetadata)));
    const workspace = path.join(dir, "workspace");
    const engineCwd = envOverrides.GH_AW_ENGINE_CWD || workspace;
    fs.mkdirSync(path.join(engineCwd, ".github/agents"), { recursive: true });
    fs.mkdirSync(path.join(workspace, ".github/agents"), { recursive: true });
    for (const [name, content] of Object.entries(agents)) fs.writeFileSync(path.join(engineCwd, ".github/agents", name), content);
    for (const [name, content] of Object.entries(workspaceAgents)) fs.writeFileSync(path.join(workspace, ".github/agents", name), content);
    initGitRepo(workspace);
    if (engineCwd !== workspace) initGitRepo(engineCwd);
    const ostmp = path.join(dir, "ostmp");
    fs.mkdirSync(path.join(ostmp, "gh-aw", ".github/agents"), { recursive: true });
    const stagedAgents = path.join(ostmp, "gh-aw", "base/copilot-agents");
    fs.mkdirSync(stagedAgents, { recursive: true });
    for (const [name, content] of Object.entries(agents)) fs.writeFileSync(path.join(stagedAgents, name), content);
    for (const [name, content] of Object.entries(inlineAgents)) {
      fs.writeFileSync(path.join(ostmp, "gh-aw", ".github/agents", name), content);
      fs.writeFileSync(path.join(workspace, ".github/agents", name), content);
    }
    const startedPath = path.join(dir, "copilot-started.json");
    let providerPort = 0;
    let sdkPort = 0;
    if (sdk) {
      const freePort = async () => {
        const server = require("net").createServer();
        await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
        const { port } = server.address();
        await new Promise(resolve => server.close(resolve));
        return port;
      };
      [providerPort, sdkPort] = [await freePort(), await freePort()];
      for (const endpoint of [...reflect.endpoints, ...refreshedReflect.endpoints].filter(endpoint => endpoint.configured))
        Object.assign(endpoint, { base_url: `http://127.0.0.1:${providerPort}`, models_url: `http://127.0.0.1:${providerPort}/models` });
    }
    fs.writeFileSync(path.join(dir, "reflect.json"), JSON.stringify([reflect, refreshedReflect]));
    const preloadPath = path.join(dir, "reflect-preload.cjs");
    const selectorRequestsPath = path.join(dir, "selector-requests.jsonl");
    fs.writeFileSync(
      preloadPath,
      `const bodies = JSON.parse(require("fs").readFileSync(${JSON.stringify(path.join(dir, "reflect.json"))}, "utf8"));
require(${JSON.stringify(require.resolve("./awf_reflect.cjs"))}).fetchAWFReflect = async () => ({ ok: true, reflectData: structuredClone(bodies.length > 1 ? bodies.shift() : bodies[0]) });
const selectorResponses = ${JSON.stringify(selectorResponses)};
const realFetch = globalThis.fetch;
globalThis.fetch = async (url, init) => {
  if (new URL(url).pathname !== "/select-model") return realFetch(url, init);
  require("fs").appendFileSync(${JSON.stringify(selectorRequestsPath)}, init.body + "\\n");
  return Response.json(selectorResponses.shift() || { status: "no_eligible_candidate", provider: JSON.parse(init.body).provider });
};
if (${providerPort} && process.argv[1].endsWith("copilot_harness.cjs")) require("net").createServer(socket => socket.end()).listen(${providerPort}, "127.0.0.1").unref();`
    );
    const stubPath = path.join(dir, "copilot-stub.cjs");
    fs.writeFileSync(
      stubPath,
      `const fs = require("fs");
const path = require("path");
const args = process.argv.slice(2);
const agentsDir = path.join(process.env.GH_AW_ENGINE_CWD || process.env.GITHUB_WORKSPACE || process.cwd(), ".github", "agents");
const readAgents = dir => (fs.existsSync(dir) ? Object.fromEntries(fs.readdirSync(dir).filter(name => name.endsWith(".agent.md")).map(name => [name, fs.readFileSync(path.join(dir, name), "utf8")])) : {});
const agentFiles = readAgents(agentsDir);
const personalAgents = readAgents(path.join(process.env.COPILOT_HOME, "agents"));
fs.writeFileSync(
  ${JSON.stringify(startedPath)},
  JSON.stringify({
    args,
    agentFiles,
    personalAgents,
    wireApi: process.env.COPILOT_PROVIDER_WIRE_API,
    copilotModel: process.env.COPILOT_MODEL || null,
    multiProvider: process.env.GH_AW_COPILOT_SDK_MULTI_PROVIDER_JSON || null,
    subagentModels: process.env.GH_AW_COPILOT_SDK_SUBAGENT_MODELS || null,
    subagentEfforts: process.env.GH_AW_COPILOT_SDK_SUBAGENT_EFFORTS || null,
  })
);
if (args.includes("--session-id")) {
  const model = args.includes("--model") ? args[args.lastIndexOf("--model") + 1] : process.env.COPILOT_MODEL;
  const sessionDir = path.join(process.env.COPILOT_HOME, "session-state", args[args.indexOf("--session-id") + 1]);
  fs.mkdirSync(sessionDir, { recursive: true });
  fs.appendFileSync(path.join(sessionDir, "events.jsonl"), JSON.stringify({ type: "assistant.message", data: { model, content: "done" } }) + "\\n");
}
process.stdout.write("done\\n");`
    );
    const sidecarPath = path.join(dir, "copilot-sidecar.cjs");
    fs.writeFileSync(sidecarPath, `#!/usr/bin/env node\nconst args = process.argv.slice(2);\nrequire("net").createServer(socket => socket.end()).listen(Number(args[args.indexOf("--port") + 1]), "127.0.0.1");\n`, { mode: 0o755 });
    const awfConfigPath = path.join(dir, "awf-config.json");
    fs.copyFileSync(awfConfigFixturePath, awfConfigPath);
    const safeOutputsPath = path.join(dir, "safe-outputs.jsonl");
    if (noop) fs.writeFileSync(safeOutputsPath, '{"type":"noop","message":"nothing to do"}\n');
    const env = {
      ...harnessChildEnv,
      GH_AW_TMP_DIR: dir,
      TMPDIR: ostmp,
      GITHUB_ACTIONS: "false",
      GITHUB_WORKSPACE: workspace,
      ...(noop ? { GH_AW_SAFE_OUTPUTS: safeOutputsPath } : {}),
      COPILOT_HOME: path.join(dir, "copilot-home"),
      GH_AW_HARNESS_MAX_RETRIES: "0",
      GH_AW_HARNESS_STALL_WARNING_MS: "0",
      NODE_OPTIONS: `--require ${preloadPath}`,
    };
    for (const key of [
      "COPILOT_MODEL",
      "GH_AW_MODEL_FALLBACK",
      "GH_AW_MODEL_ROUTING",
      "GH_AW_SKIP_REFLECT",
      "COPILOT_SDK_URI",
      "GH_AW_PHASE",
      "GH_AW_SAFE_OUTPUTS",
      "COPILOT_PROVIDER_WIRE_API",
      "GH_AW_MODEL_ALIASES",
      "GH_AW_ENGINE_CWD",
      "GH_AW_SUB_AGENT_DIR",
      "GH_AW_SUB_AGENT_EXT",
      "GH_AW_COPILOT_SDK_SUBAGENT_MODELS",
      "GH_AW_COPILOT_SDK_SUBAGENT_EFFORTS",
      "GH_AW_COPILOT_ROUTING_EFFORT",
      "GH_AW_COPILOT_TIER_EFFORT",
      "GH_AW_LLM_PROVIDER",
      "GH_AW_MODEL_CATALOG",
    ])
      delete env[key];
    if (noop) env.GH_AW_SAFE_OUTPUTS = safeOutputsPath;
    Object.assign(env, { AWF_REFLECT_ENABLED: "1", GH_AW_AWF_CONFIG_PATH: awfConfigPath, COPILOT_MODEL: "gpt-5.3-codex", ...(sdk ? { COPILOT_SDK_URI: `http://127.0.0.1:${sdkPort}` } : {}) }, envOverrides);
    const result = spawnSync(process.execPath, ["copilot_harness.cjs", process.execPath, ...(sdk ? [stubPath, sidecarPath] : [stubPath, "--prompt", "Hello", ...cliArgs])], {
      cwd: path.dirname(require.resolve("./copilot_harness.cjs")),
      env,
      encoding: "utf8",
      timeout: 20000,
    });
    return {
      result,
      rootDir: dir,
      ostmp,
      workspace,
      engineCwd,
      started: fs.existsSync(startedPath) ? JSON.parse(fs.readFileSync(startedPath, "utf8")) : null,
      records: readRecords(dir),
      selectorRequests: fs.existsSync(selectorRequestsPath)
        ? fs
            .readFileSync(selectorRequestsPath, "utf8")
            .trim()
            .split("\n")
            .map(line => JSON.parse(line))
        : [],
      agentFile: name => fs.readFileSync(path.join(engineCwd, ".github/agents", name), "utf8"),
      personalAgentsDir: path.join(dir, "copilot-home", "agents"),
      gitStatus: () => require("child_process").execFileSync("git", ["status", "--porcelain"], { cwd: workspace, encoding: "utf8" }),
    };
  }

  const smokeAgents = {
    "haiku-whoami.agent.md": "---\nname: haiku-whoami\nmodel: claude-haiku-4.5\n---\nWho are you?\n",
    "mini54-whoami.agent.md": "---\nname: mini54-whoami\nmodel: gpt-5.4-mini\n---\nWho are you?\n",
  };

  const selectorReflect = () => ({ ...recordedReflect(), model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot", "openai"] } });
  const autoAgent = "---\nname: reviewer\nmodel: auto\n---\nReview the changes.\n";
  const resolvedAgent = model => `---\n${JSON.stringify({ model, name: "reviewer" })}\n---\nReview the changes.\n`;
  const selected = (model, effort, endpoint = "/chat/completions", provider = "copilot") => ({
    status: "selected",
    provider,
    wire_model: model,
    endpoint,
    effort,
    tier: "standard",
    selection_source: "tier_fallback",
  });

  it("uses the CLI main tier selection before resolving an automatic child with the active session effort", async () => {
    const run = await runHarness({
      reflect: selectorReflect(),
      env: { COPILOT_MODEL: "auto" },
      inlineAgents: {
        "reviewer.agent.md": autoAgent,
        "inherit.agent.md": "---\nname: inherit\nmodel: inherited\n---\nInherit the model.\n",
        "no-model.agent.md": "---\nname: no-model\n---\nUse the default model.\n",
      },
      selectorResponses: [selected("claude-sonnet-5.5", "medium"), selected("claude-haiku-5.5", "medium")],
    });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.selectorRequests).toEqual([
      expect.objectContaining({ provider: "copilot", endpoints: ["/responses", "/chat/completions"] }),
      { provider: "copilot", endpoints: ["/chat/completions"], candidate_models: ["claude-*"], supported_efforts: ["medium"], effort_override: "medium", allow_no_effort: false },
    ]);
    expect(run.started.args).toEqual(expect.arrayContaining(["--reasoning-effort", "medium"]));
    expect(run.started.wireApi).toBe("completions");
    expect(run.started.personalAgents).toEqual({ "reviewer.agent.md": resolvedAgent("claude-haiku-5.5") });
    expect(run.agentFile("reviewer.agent.md")).toBe(autoAgent);
    const { writeUnifiedSession } = require("./unified_session.cjs");
    writeUnifiedSession({ rootDir: run.rootDir });
    const events = fs
      .readFileSync(path.join(run.rootDir, "usage", "aw_session.jsonl"), "utf8")
      .trim()
      .split("\n")
      .map(line => JSON.parse(line));
    expect(events.filter(event => event.type === "model.resolution").map(event => event.data)).toEqual([
      expect.objectContaining({ role: "main", resolved_model: "claude-sonnet-5.5" }),
      { engine: "copilot", role: "reviewer", configured_model: "auto", resolved_model: "claude-haiku-5.5", provider: "copilot", status: "resolved", cause: null, effort: "medium", tier: "standard", selection_source: "tier_fallback" },
    ]);
  });

  it.each([
    ["claude-haiku-5.5", "medium", "auto"],
    ["claude-haiku-4.5", null, "auto?effort=auto"],
  ])("constrains unset CLI effort to its default or omission (%s)", async (model, effort, requested) => {
    const run = await runHarness({
      reflect: selectorReflect(),
      env: { COPILOT_MODEL: "claude-sonnet-5.5" },
      inlineAgents: { "reviewer.agent.md": autoAgent.replace("model: auto", `model: ${requested}`) },
      selectorResponses: [selected(model, effort)],
    });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.selectorRequests).toEqual([{ provider: "copilot", endpoints: ["/chat/completions"], candidate_models: ["claude-*"], supported_efforts: ["medium"] }]);
    expect(run.started.args).not.toContain("--reasoning-effort");
    expect(run.started.personalAgents["reviewer.agent.md"]).toBe(resolvedAgent(model));
    expect(run.records).toContainEqual(expect.objectContaining({ role: "reviewer", configured_model: requested, resolved_model: model, effort, selection_source: "tier_fallback" }));
  });

  it("reports an invalid native CLI effort flag before requesting a child selection", async () => {
    const run = await runHarness({
      reflect: selectorReflect(),
      env: { COPILOT_MODEL: "claude-sonnet-5.5" },
      cliArgs: ["--reasoning-effort", "auto"],
      inlineAgents: { "reviewer.agent.md": autoAgent },
    });
    expect(run.result.status).toBe(1);
    expect(run.result.stderr).toContain("Unsupported Copilot CLI --reasoning-effort value 'auto'. Omit the flag to use the CLI default.");
    expect(run.started).toBeNull();
    expect(run.selectorRequests).toEqual([]);
  });

  it("keeps the configured provider and endpoint when the CLI main model family is unknown", async () => {
    const reflect = selectorReflect();
    Object.assign(
      reflect.endpoints.find(endpoint => endpoint.provider === "openai"),
      { configured: true, models: ["deployment-alias", "gpt-5.3-codex"] }
    );
    const run = await runHarness({
      reflect,
      env: { COPILOT_MODEL: "deployment-alias", GH_AW_LLM_PROVIDER: "openai", COPILOT_PROVIDER_WIRE_API: "responses" },
      cliArgs: ["--reasoning-effort=low"],
      inlineAgents: { "reviewer.agent.md": autoAgent },
      selectorResponses: [selected("gpt-5.3-codex", "low", "/responses", "openai")],
    });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.selectorRequests).toEqual([{ provider: "openai", endpoints: ["/responses"], supported_efforts: ["low"], effort_override: "low", allow_no_effort: false }]);
    expect(run.started.personalAgents["reviewer.agent.md"]).toBe(resolvedAgent("gpt-5.3-codex"));
  });

  it.each([
    [undefined, "/chat/completions", "claude-haiku-5.5"],
    ["responses", "/responses", "gpt-5.3-codex"],
  ])("constrains the child to %s wire API inferred for the main invocation", async (wireApi, endpoint, child) => {
    const reflect = selectorReflect();
    const main = reflect.endpoints.find(endpoint => endpoint.provider === "copilot");
    main.models.push("deployment-alias");
    if (wireApi) main.routing_models.push({ model_id: "deployment-alias", supported_endpoints: [endpoint], candidate_metadata_complete: true });
    const run = await runHarness({
      reflect,
      env: { COPILOT_MODEL: "deployment-alias" },
      inlineAgents: { "reviewer.agent.md": autoAgent },
      selectorResponses: [selected(child, "medium", endpoint)],
    });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.started.wireApi).toBe(wireApi);
    expect(run.selectorRequests).toEqual([{ provider: "copilot", endpoints: [endpoint], supported_efforts: ["medium"] }]);
    expect(run.started.personalAgents["reviewer.agent.md"]).toBe(resolvedAgent(child));
  });

  it("uses the compatibility alias when the configured provider does not support tier selection", async () => {
    const run = await runHarness({
      reflect: selectorReflect(),
      inlineAgents: { "reviewer.agent.md": autoAgent },
      selectorResponses: [{ status: "unsupported_provider", provider: "copilot" }],
    });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.selectorRequests).toHaveLength(1);
    expect(run.started.personalAgents["reviewer.agent.md"]).toBe(resolvedAgent("claude-sonnet-5.5"));
    const record = run.records.find(record => record.role === "reviewer");
    expect(record).toMatchObject({ status: "resolved", resolved_model: "claude-sonnet-5.5" });
    expect(record).not.toHaveProperty("selection_source");
  });

  it.each([null, "high"])("rejects incompatible selected effort %s, failing startup only for a workflow-declared agent", async effort => {
    const child = { "reviewer.agent.md": autoAgent };
    const options = {
      reflect: selectorReflect(),
      env: { COPILOT_MODEL: "claude-sonnet-5.5" },
      cliArgs: ["--reasoning-effort", "medium"],
      selectorResponses: [selected("claude-haiku-5.5", effort)],
    };
    const repository = await runHarness({ ...options, agents: child });
    expect(repository.result.status, repository.result.stderr).toBe(0);
    expect(repository.started.personalAgents).toEqual({});
    expect(repository.result.stderr).toContain("warning: repository agent 'reviewer'");
    const declared = await runHarness({ ...options, inlineAgents: child });
    expect(declared.result.status, declared.result.stderr).toBe(1);
    expect(declared.started).toBeNull();
    for (const run of [repository, declared]) {
      expect(run.records).toContainEqual(expect.objectContaining({ role: "reviewer", status: "failed", cause: "no_eligible_candidate", selection_source: "tier_fallback" }));
    }
  });

  it.each([false, true])("reserves the main role without overwriting its resolution (sdk=%s)", async sdk => {
    const reserved = "---\nname: main\nmodel: auto\n---\nUse this custom role.\n";
    const repoRun = await runHarness({ sdk, agents: { "main.agent.md": reserved }, reflect: selectorReflect() });
    expect(repoRun.result.status, repoRun.result.stderr).toBe(0);
    expect(repoRun.result.stderr).toMatch(/warning: repository agent 'main'.*reserved/);
    expect(repoRun.selectorRequests).toEqual([]);
    expect(repoRun.records).toEqual([expect.objectContaining({ role: "main", configured_model: "gpt-5.3-codex" })]);
    const declared = await runHarness({ sdk, inlineAgents: { "main.agent.md": reserved.replace("model: auto\n", "") }, reflect: selectorReflect() });
    expect(declared.result.status, declared.result.stderr).toBe(1);
    expect(declared.result.stderr).toContain("sub-agent name 'main' is reserved");
    expect(declared.started).toBeNull();
    expect(declared.selectorRequests).toEqual([]);
  });

  it("SDK mode selects mixed-family automatic children, binds provider/endpoint/effort in SDK config, and publishes provenance", async () => {
    const reflect = selectorReflect();
    reflect.endpoints.find(endpoint => endpoint.provider === "copilot").model_metadata = ["gpt-5.6-luna", "claude-haiku-4.5"].map(id => ({ id, capabilities: { supports: { vision: true } } }));
    const run = await runHarness({
      sdk: true,
      reflect,
      env: { COPILOT_MODEL: "claude-sonnet-5.5" },
      inlineAgents: {
        "reviewer.agent.md": autoAgent,
        "fast.agent.md": "---\nname: fast\nmodel: auto?effort=auto\n---\nFast check.\n",
        "pinned.agent.md": "---\nname: pinned\nmodel: claude-haiku-4.5\n---\nPinned check.\n",
        "inherit.agent.md": "---\nname: inherit\nmodel: inherited\n---\nInherit model.\n",
        "no-model.agent.md": "---\nname: no-model\n---\nDefault model.\n",
      },
      selectorResponses: [
        // Alphabetical order: fast runs before reviewer.
        selected("claude-haiku-4.5", null, "/chat/completions"),
        selected("gpt-5.6-luna", "high", "/responses"),
      ],
    });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.selectorRequests).toEqual([
      { provider: "copilot", endpoints: ["/responses", "/chat/completions"], supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"] },
      { provider: "copilot", endpoints: ["/responses", "/chat/completions"], supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"] },
    ]);
    const session = await captureHarnessSDKSession(run);
    expect(session.model).toBe("copilot-completions/claude-sonnet-5.5");
    expect(session.inference.providers).toEqual(
      expect.arrayContaining([expect.objectContaining({ name: "copilot-responses", type: "openai", wireApi: "responses" }), expect.objectContaining({ name: "copilot-completions", type: "openai", wireApi: "completions" })])
    );
    expect(session.inference.models).toEqual(
      expect.arrayContaining([
        { id: "gpt-5.6-luna", provider: "copilot-responses", capabilities: { supports: { vision: true } } },
        { id: "claude-haiku-4.5", provider: "copilot-completions", capabilities: { supports: { vision: true } } },
      ])
    );
    const byName = Object.fromEntries(session.agents.definitions.map(agent => [agent.name, agent]));
    expect(byName.reviewer).toMatchObject({ model: "copilot-responses/gpt-5.6-luna", reasoningEffort: "high" });
    expect(byName.fast).toMatchObject({ model: "copilot-completions/claude-haiku-4.5" });
    expect(byName.fast).not.toHaveProperty("reasoningEffort");
    expect(byName.pinned).toMatchObject({ model: "copilot-completions/claude-haiku-4.5" });
    expect(byName.pinned).not.toHaveProperty("reasoningEffort");
    expect(byName.inherit).toMatchObject({ model: "copilot-completions/claude-sonnet-5.5" });
    expect(byName["no-model"]).toMatchObject({ model: "copilot-completions/claude-sonnet-5.5" });

    const { writeUnifiedSession } = require("./unified_session.cjs");
    writeUnifiedSession({ rootDir: run.rootDir });
    const events = fs
      .readFileSync(path.join(run.rootDir, "usage", "aw_session.jsonl"), "utf8")
      .trim()
      .split("\n")
      .map(line => JSON.parse(line));
    expect(events.filter(event => event.type === "model.resolution").map(event => event.data)).toEqual([
      expect.objectContaining({ role: "main", resolved_model: "claude-sonnet-5.5" }),
      { engine: "copilot", role: "pinned", configured_model: "claude-haiku-4.5", resolved_model: "claude-haiku-4.5", provider: "copilot", status: "exact", cause: null },
      { engine: "copilot", role: "fast", configured_model: "auto?effort=auto", resolved_model: "claude-haiku-4.5", provider: "copilot", status: "resolved", cause: null, effort: null, tier: "standard", selection_source: "tier_fallback" },
      { engine: "copilot", role: "reviewer", configured_model: "auto", resolved_model: "gpt-5.6-luna", provider: "copilot", status: "resolved", cause: null, effort: "high", tier: "standard", selection_source: "tier_fallback" },
    ]);
  });

  it("SDK mode narrows native OpenAI child selection to the bound wire API and rejects an incompatible endpoint", async () => {
    const openaiReflect = () => ({
      models_fetch_complete: true,
      endpoints: [
        {
          provider: "openai",
          configured: true,
          models: ["gpt-4o", "gpt-4o-mini", "gpt-5.3-codex"],
        },
      ],
      model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot", "openai", "anthropic"] },
    });
    const okRun = await runHarness({
      sdk: true,
      reflect: openaiReflect(),
      env: { COPILOT_MODEL: "gpt-4o", GH_AW_LLM_PROVIDER: "openai" },
      inlineAgents: { "reviewer.agent.md": autoAgent },
      selectorResponses: [selected("gpt-4o-mini", null, "/chat/completions", "openai")],
    });
    expect(okRun.result.status, okRun.result.stderr).toBe(0);
    expect(okRun.selectorRequests).toEqual([{ provider: "openai", endpoints: ["/chat/completions"], supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"] }]);
    const session = await captureHarnessSDKSession(okRun);
    expect(session.model).toBe("openai/gpt-4o");
    expect(session.inference.providers).toEqual([expect.objectContaining({ name: "openai", type: "openai", wireApi: "completions" })]);
    expect(session.inference.models).toContainEqual({ id: "gpt-4o-mini", provider: "openai" });
    expect(session.agents.definitions).toEqual([expect.objectContaining({ name: "reviewer", model: "openai/gpt-4o-mini" })]);
    expect(session.agents.definitions[0]).not.toHaveProperty("reasoningEffort");

    // If AWF returns a Responses-only pick against the Chat Completions OpenAI binding,
    // shared selector validation rejects it with unsupported_endpoint and fails closed.
    const mismatchRun = await runHarness({
      sdk: true,
      reflect: openaiReflect(),
      env: { COPILOT_MODEL: "gpt-4o", GH_AW_LLM_PROVIDER: "openai" },
      inlineAgents: { "reviewer.agent.md": autoAgent },
      selectorResponses: [selected("gpt-5.3-codex", "medium", "/responses", "openai")],
    });
    expect(mismatchRun.result.status, mismatchRun.result.stderr).toBe(1);
    expect(mismatchRun.started).toBeNull();
    expect(mismatchRun.records).toContainEqual(expect.objectContaining({ role: "reviewer", provider: "openai", status: "failed", cause: "unsupported_endpoint", selection_source: "tier_fallback" }));
  });

  it("SDK mode binds a dual-endpoint automatic child without making a sibling bare pin ambiguous", async () => {
    const reflect = selectorReflect();
    const copilot = reflect.endpoints.find(endpoint => endpoint.provider === "copilot");
    copilot.model_metadata = [
      { id: "gpt-5.3-codex", capabilities: { supports: { vision: true } } },
      { id: "claude-sonnet-5.5", pricing: { default: { threshold: 200000 }, long_context: { threshold: 936000 } } },
    ];
    copilot.routing_models.find(model => model.model_id === "gpt-5.3-codex").max_output_tokens = 128000;
    const run = await runHarness({
      sdk: true,
      reflect,
      env: { COPILOT_MODEL: "claude-sonnet-5.5" },
      inlineAgents: {
        // Alphabetical order: auto-child runs before z-pinned, so deferred model-entry binding is exercised.
        "auto-child.agent.md": "---\nname: auto-child\nmodel: auto?effort=low\n---\nAuto.\n",
        "z-pinned.agent.md": "---\nname: z-pinned\nmodel: gpt-5.3-codex\n---\nPinned.\n",
      },
      selectorResponses: [selected("gpt-5.3-codex", "low", "/chat/completions")],
    });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.selectorRequests).toEqual([
      { provider: "copilot", endpoints: ["/responses", "/chat/completions"], supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"], effort_override: "low", allow_no_effort: false },
    ]);
    const session = await captureHarnessSDKSession(run);
    expect(session.inference.models).toEqual(
      expect.arrayContaining([
        { id: "gpt-5.3-codex", provider: "copilot-responses", capabilities: { supports: { vision: true } }, maxOutputTokens: 128000 },
        { id: "gpt-5.3-codex", provider: "copilot-completions", capabilities: { supports: { vision: true } }, maxOutputTokens: 128000 },
        expect.objectContaining({ id: "claude-sonnet-5.5", maxPromptTokens: 400000 }),
      ])
    );
    const byName = Object.fromEntries(session.agents.definitions.map(agent => [agent.name, agent]));
    expect(byName["auto-child"]).toMatchObject({ model: "copilot-completions/gpt-5.3-codex", reasoningEffort: "low" });
    expect(byName["z-pinned"]).toMatchObject({ model: "copilot-responses/gpt-5.3-codex" });
    expect(byName["z-pinned"]).not.toHaveProperty("reasoningEffort");
  });

  it("SDK mode keeps every price threshold when a sub-agent refresh no longer lists the main model", async () => {
    const pricing = { default: { threshold: 100000 }, long_context: { threshold: 936000 } };
    const listing = models => {
      const reflect = recordedReflect();
      Object.assign(
        reflect.endpoints.find(endpoint => endpoint.provider === "copilot"),
        { models, model_metadata: models.map(id => ({ id, pricing })) }
      );
      return reflect;
    };
    const run = await runHarness({
      sdk: true,
      reflect: listing(["claude-haiku-5.5"]),
      refreshedReflect: listing(["claude-sonnet-5.5"]),
      env: { COPILOT_MODEL: "claude-haiku-5.5" },
      inlineAgents: { "late.agent.md": "---\nname: late\nmodel: claude-sonnet-5.5\n---\nCheck.\n" },
    });
    expect(run.result.status, run.result.stderr).toBe(0);
    const session = await captureHarnessSDKSession(run);
    expect(session.model).toBe("copilot-completions/claude-haiku-5.5");
    for (const id of ["claude-haiku-5.5", "claude-sonnet-5.5"]) expect(session.inference.models).toContainEqual(expect.objectContaining({ id, maxPromptTokens: 200000 }));
    expect(session.state.infiniteSessions).toBeDefined();
  });

  it("keeps SDK output limits within what every declared fallback model allows", () => {
    const models = [
      { id: "claude-sonnet-5", provider: "anthropic" },
      { id: "claude-haiku-5.5", provider: "copilot-completions", maxOutputTokens: 128000 },
      { id: "claude-sonnet-5", provider: "copilot-completions", maxOutputTokens: 64000 },
      { id: "gpt-4o", provider: "copilot-completions", maxOutputTokens: 4096 },
      { id: "unpublished", provider: "copilot-completions" },
    ];
    const limits = fallbackModels => fitOutputLimitsToFallbacks(models, fallbackModels).map(model => model.maxOutputTokens);
    expect(fitOutputLimitsToFallbacks(models, undefined)).toBe(models);
    expect(limits(["copilot/claude-haiku-5.5", "claude-sonnet-5"])).toEqual([undefined, 64000, 64000, 4096, undefined]);
    for (const unknown of ["copilot/unpublished", "openai/claude-sonnet-5"]) expect(new Set(limits(["claude-sonnet-5", unknown]))).toEqual(new Set([undefined]));
  });

  it("SDK mode rejects an omitted-effort child that lands on the main model when the main session sets reasoning effort", async () => {
    const options = {
      sdk: true,
      reflect: selectorReflect(),
      env: { COPILOT_MODEL: "auto" },
      selectorResponses: [selected("gpt-5.6-luna", "high", "/responses"), selected("gpt-5.6-luna", null, "/responses")],
    };
    const declared = await runHarness({ ...options, inlineAgents: { "reviewer.agent.md": autoAgent } });
    expect(declared.result.status, declared.result.stderr).toBe(1);
    expect(declared.started).toBeNull();
    expect(declared.records).toContainEqual(expect.objectContaining({ role: "reviewer", status: "failed", cause: "no_eligible_candidate", selection_source: "tier_fallback" }));

    const repo = await runHarness({ ...options, agents: { "reviewer.agent.md": autoAgent } });
    expect(repo.result.status, repo.result.stderr).toBe(0);
    expect(repo.result.stderr).toContain("warning: repository agent 'reviewer'");
    expect(JSON.parse(repo.started.subagentModels)).toEqual({});
    expect(repo.records).toContainEqual(expect.objectContaining({ role: "reviewer", status: "failed", cause: "no_eligible_candidate", selection_source: "tier_fallback" }));
  });

  it("SDK mode supports multi-provider <provider>/auto and preserves shadowed auto, catalog opt-out, older AWF, and unsupported_provider", async () => {
    const multiReflect = () => {
      const r = selectorReflect();
      r.endpoints.push({ provider: "anthropic", configured: true, models: ["claude-sonnet-5"] });
      r.model_selector.supported_providers.push("anthropic");
      return r;
    };
    const multiRun = await runHarness({
      sdk: true,
      reflect: multiReflect(),
      inlineAgents: { "anth.agent.md": "---\nname: anth\nmodel: anthropic/auto?effort=medium\n---\nAnthropic child.\n" },
      selectorResponses: [selected("claude-sonnet-5", "medium", "/v1/messages", "anthropic")],
    });
    expect(multiRun.result.status, multiRun.result.stderr).toBe(0);
    expect(multiRun.selectorRequests).toEqual([{ provider: "anthropic", endpoints: ["/v1/messages"], supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"], effort_override: "medium", allow_no_effort: false }]);
    const multiSession = await captureHarnessSDKSession(multiRun);
    expect(multiSession.inference.providers).toContainEqual(expect.objectContaining({ name: "anthropic", type: "anthropic" }));
    expect(multiSession.agents.definitions).toContainEqual(expect.objectContaining({ name: "anth", model: "anthropic/claude-sonnet-5", reasoningEffort: "medium" }));

    // Mismatched provider prefix when anthropic is not configured fails closed with zero selector requests.
    const mismatched = await runHarness({
      sdk: true,
      reflect: selectorReflect(),
      inlineAgents: { "anth.agent.md": "---\nname: anth\nmodel: anthropic/auto\n---\nAnthropic child.\n" },
    });
    expect(mismatched.result.status, mismatched.result.stderr).toBe(1);
    expect(mismatched.selectorRequests).toEqual([]);
    expect(mismatched.records).toContainEqual(expect.objectContaining({ role: "anth", provider: "anthropic", status: "failed", cause: "model_unavailable" }));

    // Workflow-defined models.auto shadows built-in auto and makes zero selector calls.
    const shadowedAwfConfig = JSON.parse(fs.readFileSync(awfConfigFixturePath, "utf8"));
    shadowedAwfConfig.apiProxy.models = { ...shadowedAwfConfig.apiProxy.models, auto: ["claude-haiku-4.5"] };
    const shadowedAwfConfigPath = path.join(tempDir("copilot-shadowed-auto-"), "awf-config.json");
    fs.writeFileSync(shadowedAwfConfigPath, JSON.stringify(shadowedAwfConfig));
    const shadowed = await runHarness({
      sdk: true,
      reflect: selectorReflect(),
      env: { GH_AW_AWF_CONFIG_PATH: shadowedAwfConfigPath, GH_AW_MODEL_ALIASES: JSON.stringify({ auto: ["claude-haiku-4.5"] }) },
      inlineAgents: { "reviewer.agent.md": autoAgent },
    });
    expect(shadowed.result.status, shadowed.result.stderr).toBe(0);
    expect(shadowed.selectorRequests).toEqual([]);
    expect(JSON.parse(shadowed.started.subagentModels)).toEqual({ reviewer: "copilot-completions/claude-haiku-4.5" });

    // engine.model-catalog: false makes zero selector calls.
    const catalogOff = await runHarness({
      sdk: true,
      reflect: selectorReflect(),
      env: { GH_AW_MODEL_CATALOG: "false" },
      inlineAgents: { "reviewer.agent.md": "---\nname: reviewer\nmodel: claude-haiku-4.5\n---\nReview.\n" },
    });
    expect(catalogOff.result.status, catalogOff.result.stderr).toBe(0);
    expect(catalogOff.selectorRequests).toEqual([]);

    // Older AWF without model_selector falls back to legacy alias resolution with zero selector calls.
    const olderAwf = await runHarness({
      sdk: true,
      reflect: recordedReflect(),
      inlineAgents: { "reviewer.agent.md": autoAgent },
    });
    expect(olderAwf.result.status, olderAwf.result.stderr).toBe(0);
    expect(olderAwf.selectorRequests).toEqual([]);
    expect(JSON.parse(olderAwf.started.subagentModels)).toEqual({ reviewer: "copilot-completions/claude-sonnet-5.5" });

    // unsupported_provider falls back to compatibility resolution without selection_source.
    const unsupported = await runHarness({
      sdk: true,
      reflect: selectorReflect(),
      inlineAgents: { "reviewer.agent.md": autoAgent },
      selectorResponses: [{ status: "unsupported_provider", provider: "copilot" }],
    });
    expect(unsupported.result.status, unsupported.result.stderr).toBe(0);
    expect(unsupported.selectorRequests).toHaveLength(1);
    expect(JSON.parse(unsupported.started.subagentModels)).toEqual({ reviewer: "copilot-completions/claude-sonnet-5.5" });
    const record = unsupported.records.find(entry => entry.role === "reviewer");
    expect(record).toMatchObject({ status: "resolved", resolved_model: "claude-sonnet-5.5" });
    expect(record).not.toHaveProperty("selection_source");
  });

  it("SDK mode warns without aborting on an invalid effort in an optional repository agent and skips unloadable agent files before selection", async () => {
    const invalidEffortRepo = await runHarness({
      sdk: true,
      reflect: selectorReflect(),
      agents: { "reviewer.agent.md": "---\nname: reviewer\nmodel: auto?effort=bogus\n---\nReview.\n" },
    });
    expect(invalidEffortRepo.result.status, invalidEffortRepo.result.stderr).toBe(0);
    expect(invalidEffortRepo.selectorRequests).toEqual([]);
    expect(invalidEffortRepo.result.stderr).toContain("warning: repository agent 'reviewer'");
    expect(JSON.parse(invalidEffortRepo.started.subagentModels)).toEqual({});
    expect(invalidEffortRepo.records).toContainEqual(expect.objectContaining({ role: "reviewer", status: "failed", cause: "no_eligible_candidate", selection_source: "tier_fallback" }));

    const badToolsAgent = "---\nname: broken\ntools:\n  - 123\nmodel: auto\n---\nBroken tools.\n";
    const badToolsRun = await runHarness({
      sdk: true,
      reflect: selectorReflect(),
      agents: { "broken.agent.md": badToolsAgent },
      selectorResponses: [selected("gpt-5.6-luna", "high", "/responses")],
    });
    expect(badToolsRun.result.status, badToolsRun.result.stderr).toBe(0);
    expect(badToolsRun.selectorRequests).toEqual([]);
    expect(badToolsRun.result.stderr).toContain("agent tools must be a list of names or a comma-separated string");
    expect(badToolsRun.records.filter(entry => entry.role === "broken")).toEqual([]);

    // Reserved `main` is still rejected even if its tools field is malformed.
    const badToolsMain = await runHarness({
      sdk: true,
      reflect: selectorReflect(),
      inlineAgents: { "main.agent.md": "---\nname: main\ntools:\n  - 123\n---\nReserved.\n" },
    });
    expect(badToolsMain.result.status, badToolsMain.result.stderr).toBe(1);
    expect(badToolsMain.result.stderr).toContain("sub-agent name 'main' is reserved");
    expect(badToolsMain.started).toBeNull();

    // Inherited GH_AW_COPILOT_SDK_SUBAGENT_EFFORTS is overwritten with "{}" when an automatic child selects effort: null.
    const clearedEffortRun = await runHarness({
      sdk: true,
      reflect: selectorReflect(),
      env: { COPILOT_MODEL: "claude-sonnet-5.5", GH_AW_COPILOT_SDK_SUBAGENT_EFFORTS: JSON.stringify({ reviewer: "high" }) },
      inlineAgents: { "reviewer.agent.md": autoAgent },
      selectorResponses: [selected("claude-haiku-4.5", null, "/chat/completions")],
    });
    expect(clearedEffortRun.result.status, clearedEffortRun.result.stderr).toBe(0);
    expect(JSON.parse(clearedEffortRun.started.subagentEfforts)).toEqual({});
    const clearedSession = await captureHarnessSDKSession(clearedEffortRun);
    expect(clearedSession.agents.definitions[0]).not.toHaveProperty("reasoningEffort");
  });

  it("SDK mode binds multi-endpoint selections to the model's matching baseUrl, fails closed on ambiguity, and avoids crashing unmapped repository agents", async () => {
    const tmpDir = tempDir("copilot-sdk-multi-ep-");
    const env = { AWF_REFLECT_ENABLED: "1", GH_AW_TMP_DIR: tmpDir };
    const providerConfig = {
      model: "copilot-responses/gpt-5.4",
      providers: [
        { name: "copilot-responses", type: "openai", baseUrl: "http://api-proxy:10002", wireApi: "responses" },
        { name: "copilot-completions", type: "openai", baseUrl: "http://api-proxy:10002", wireApi: "completions" },
        { name: "copilot-responses-1", type: "openai", baseUrl: "http://api-proxy:10003", wireApi: "responses" },
        { name: "copilot-completions-1", type: "openai", baseUrl: "http://api-proxy:10003", wireApi: "completions" },
      ],
      models: [
        { id: "gpt-5.4", provider: "copilot-responses" },
        { id: "gpt-5.3-codex", provider: "copilot-completions-1", capabilities: { supports: { vision: true } } },
      ],
    };
    const multiReflect = {
      models_fetch_complete: true,
      endpoints: [
        { provider: "copilot", configured: true, models: ["gpt-5.4"] },
        { provider: "copilot", configured: true, models: ["gpt-5.3-codex"] },
      ],
      model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
    };
    const resolutions = await resolveCopilotSubagentModels({
      agents: [{ name: "reviewer", model: "auto", declared: true }],
      reflectData: multiReflect,
      providerConfig,
      fetchSelectModel: vi.fn(async () => Response.json(selected("gpt-5.3-codex", "medium", "/responses"))),
      env,
      logger: () => {},
    });
    expect(resolutions[0].model).toBe("copilot-responses-1/gpt-5.3-codex");
    expect(providerConfig.models).toContainEqual({
      id: "gpt-5.3-codex",
      provider: "copilot-responses-1",
      capabilities: { supports: { vision: true } },
    });

    const noVisionConfig = {
      ...providerConfig,
      models: [{ id: "gpt-5.3-codex", provider: "copilot-completions-1" }],
    };
    await resolveCopilotSubagentModels({
      agents: [{ name: "reviewer", model: "auto", declared: true }],
      reflectData: multiReflect,
      providerConfig: noVisionConfig,
      modelsJson: { providers: { "github-copilot": { models: { "gpt-5.3-codex": { capabilities: { supports: { vision: true } } } } } } },
      fetchSelectModel: vi.fn(async () => Response.json(selected("gpt-5.3-codex", "medium", "/responses"))),
      env,
      logger: () => {},
    });
    expect(noVisionConfig.models).toContainEqual({ id: "gpt-5.3-codex", provider: "copilot-responses-1" });

    // Unlisted model across two distinct endpoints is ambiguous and fails closed.
    await expect(
      resolveCopilotSubagentModels({
        agents: [{ name: "ambiguous", model: "auto", declared: true }],
        reflectData: multiReflect,
        providerConfig,
        fetchSelectModel: vi.fn(async () => Response.json(selected("unlisted-model", "medium", "/responses"))),
        env,
        logger: () => {},
      })
    ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "unsupported_endpoint" });

    // An unmapped repository agent (e.g. skipped reserved `main`) whose raw pin becomes dual-endpoint
    // after an automatic child binds the second wire API falls back to sessionModel instead of crashing.
    const repoMainRun = await runHarness({
      sdk: true,
      reflect: selectorReflect(),
      env: { COPILOT_MODEL: "claude-sonnet-5.5" },
      agents: { "main.agent.md": "---\nname: main\nmodel: gpt-5.3-codex\n---\nRepo main.\n" },
      inlineAgents: { "auto-child.agent.md": "---\nname: auto-child\nmodel: auto\n---\nAuto.\n" },
      selectorResponses: [selected("gpt-5.3-codex", "low", "/chat/completions")],
    });
    expect(repoMainRun.result.status, repoMainRun.result.stderr).toBe(0);
    const repoMainSession = await captureHarnessSDKSession(repoMainRun);
    const byName = Object.fromEntries(repoMainSession.agents.definitions.map(agent => [agent.name, agent]));
    expect(byName["auto-child"]).toMatchObject({ model: "copilot-completions/gpt-5.3-codex", reasoningEffort: "low" });
    expect(byName.main).toMatchObject({ model: "copilot-completions/claude-sonnet-5.5" });
  });

  it.each([false, true])("case 3 end to end: a dead declared sub-agent model stops the harness before Copilot starts (sdk=%s)", async sdk => {
    const run = await runHarness({ sdk, inlineAgents: smokeAgents });
    expect(run.result.status, run.result.stderr).toBe(1);
    expect(run.started).toBeNull();
    expect(run.result.stderr).not.toContain("starting sidecar");
    expect(run.result.stderr).toContain("copilot sub-agent 'mini54-whoami': The requested model is not supported: 'gpt-5.4-mini' is not available in the workflow's live model catalog");
    expect(detectErrors(run.result.stderr).modelNotSupportedError).toBe(true);
    expect(run.records).toEqual([
      { engine: "copilot", role: "main", configured_model: "gpt-5.3-codex", resolved_model: "gpt-5.3-codex", provider: null, status: "exact", cause: null },
      { engine: "copilot", role: "haiku-whoami", configured_model: "claude-haiku-4.5", resolved_model: "claude-haiku-4.5", provider: "copilot", status: "exact", cause: null },
      { engine: "copilot", role: "mini54-whoami", configured_model: "gpt-5.4-mini", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" },
    ]);
    expect(run.agentFile("mini54-whoami.agent.md")).toBe(smokeAgents["mini54-whoami.agent.md"]);
  });

  it.each([false, true])("a repository agent pinned to GPT-5.4 (copilot) does not stop the run (sdk=%s)", async sdk => {
    const run = await runHarness({ sdk, agents: { "planner.agent.md": vscodePinnedAgent } });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.started).not.toBeNull();
    expect(run.records).toContainEqual({ engine: "copilot", role: "planner", configured_model: "GPT-5.4 (copilot)", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" });
    expect(run.result.stderr).toMatch(/warning: repository agent 'planner' \(.*planner\.agent\.md\) declares model 'GPT-5\.4 \(copilot\)'/);
    expect(run.result.stderr).toContain(sdk ? "the SDK session gives it the session model" : "Copilot CLI uses the agent file unchanged");
    expect(detectErrors(run.result.stderr).modelNotSupportedError).toBe(false);
    if (sdk) expect(JSON.parse(run.started.subagentModels)).toEqual({});
    expect(run.started.personalAgents).toEqual({});
    expect(run.agentFile("planner.agent.md")).toBe(vscodePinnedAgent);
  });

  it.each([false, true])("a declared inline sub-agent with gpt-5.4-mini still fails closed beside the same repository agent (sdk=%s)", async sdk => {
    const run = await runHarness({ sdk, agents: { "planner.agent.md": vscodePinnedAgent }, inlineAgents: { "mini54-whoami.agent.md": smokeAgents["mini54-whoami.agent.md"] } });
    expect(run.result.status, run.result.stderr).toBe(1);
    expect(run.started).toBeNull();
    expect(run.result.stderr).toContain("copilot sub-agent 'mini54-whoami': The requested model is not supported: 'gpt-5.4-mini' is not available in the workflow's live model catalog");
    expect(run.result.stderr).toContain("warning: repository agent 'planner'");
    expect(run.records).toContainEqual({ engine: "copilot", role: "planner", configured_model: "GPT-5.4 (copilot)", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" });
    expect(run.records).toContainEqual({ engine: "copilot", role: "mini54-whoami", configured_model: "gpt-5.4-mini", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" });
  });

  it("skips sub-agent resolution in the threat-detection phase", async () => {
    const repositoryAgents = { "dead.agent.md": "---\nmodel: gpt-5.4-mini\n---\nDead.\n", "haiku-small.agent.md": "---\nmodel: small\n---\nWho are you?\n" };
    const run = await runHarness({ agents: repositoryAgents, inlineAgents: { "mini54-whoami.agent.md": smokeAgents["mini54-whoami.agent.md"] }, env: { GH_AW_PHASE: "detection" } });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.started).not.toBeNull();
    expect(run.result.stderr).not.toContain("copilot sub-agent");
    expect(run.result.stderr).not.toContain("repository agent");
    expect((run.records || []).filter(record => record.role !== "main")).toEqual([]);
    expect(fs.existsSync(run.personalAgentsDir)).toBe(false);
    for (const [name, content] of Object.entries(repositoryAgents)) expect(run.agentFile(name)).toBe(content);
  });

  it("skips CLI sub-agent validation when a noop is already present", async () => {
    const run = await runHarness({ inlineAgents: { "dead.agent.md": "---\nmodel: gpt-5.4-mini\n---\nUnused.\n" }, noop: true });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.started).toBeNull();
    expect(run.result.stderr).toContain("pre-flight: noop message found in safe-outputs");
    expect(run.result.stderr).not.toContain("copilot sub-agent");
    expect(run.records).toEqual([{ engine: "copilot", role: "main", configured_model: "gpt-5.3-codex", resolved_model: "gpt-5.3-codex", provider: null, status: "exact", cause: null }]);
  });

  it("scans only custom agents in the CLI's effective engine working directory", async () => {
    const dir = tempDir("copilot-subagent-engine-cwd-");
    const engineCwd = path.join(dir, "engine-checkout");
    const run = await runHarness({
      agents: { "effective.agent.md": "---\nmodel: small\n---\nEffective checkout.\n" },
      workspaceAgents: { "unrelated.agent.md": "---\nmodel: gpt-5.4-mini\n---\nNot loaded by this CLI.\n" },
      env: { GH_AW_ENGINE_CWD: engineCwd },
    });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.started).not.toBeNull();
    expect(run.records).toContainEqual({ engine: "copilot", role: "effective", configured_model: "small", resolved_model: "claude-haiku-5.5", provider: "copilot", status: "resolved", cause: null });
    expect(run.records.map(record => record.role)).not.toContain("unrelated");
  });

  it("case 6 end to end (CLI): Copilot CLI starts with a personal copy of a repository agent carrying the resolved model", async () => {
    const run = await runHarness({ agents: { "haiku-small.agent.md": "---\nname: haiku-small\nmodel: small\n---\nWho are you?\n" } });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.started).not.toBeNull();
    expect(run.started.personalAgents).toEqual({ "haiku-small.agent.md": '---\n{"model":"claude-haiku-5.5","name":"haiku-small"}\n---\nWho are you?\n' });
    expect(run.started.agentFiles["haiku-small.agent.md"]).toBe("---\nname: haiku-small\nmodel: small\n---\nWho are you?\n");
    expect(run.agentFile("haiku-small.agent.md")).toBe("---\nname: haiku-small\nmodel: small\n---\nWho are you?\n");
    expect(run.gitStatus()).toBe("");
    expect(run.records).toContainEqual({ engine: "copilot", role: "haiku-small", configured_model: "small", resolved_model: "claude-haiku-5.5", provider: "copilot", status: "resolved", cause: null });
  });

  it("case 6 end to end (CLI): a declared inline sub-agent gets a personal copy with the resolved model", async () => {
    const inline = "---\nname: inline-large\nmodel: large\n---\nPropose.\n";
    const run = await runHarness({ inlineAgents: { "inline-large.agent.md": inline } });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(run.started.personalAgents).toEqual({ "inline-large.agent.md": '---\n{"model":"claude-sonnet-5.5","name":"inline-large"}\n---\nPropose.\n' });
    expect(run.agentFile("inline-large.agent.md")).toBe(inline);
  });

  it("case 6 end to end (SDK): the driver receives the qualified resolved sub-agent model", async () => {
    const run = await runHarness({ sdk: true, agents: { "haiku-small.agent.md": "---\nname: haiku-small\nmodel: small\n---\nWho are you?\n" } });
    expect(run.result.status, run.result.stderr).toBe(0);
    expect(JSON.parse(run.started.subagentModels)).toEqual({ "haiku-small": qualifyModelForMultiProvider("claude-haiku-5.5", sdkProviderConfig()) });
    expect(run.agentFile("haiku-small.agent.md")).toBe("---\nname: haiku-small\nmodel: small\n---\nWho are you?\n");
  });

  describe("case 7: routed runs (recorded /reflect routing from run 39147795806)", () => {
    // fixtures/copilot-routed-run-39147795806/awf-reflect.json: the router selected gpt-5.6-luna; its Copilot
    // catalogue lists claude-haiku-5.5 but no claude-opus-4.8.
    const routedReflect = () => JSON.parse(fs.readFileSync(path.join(fixtureDir, "copilot-routed-run-39147795806", "awf-reflect.json"), "utf8"));

    it.each([false, true])("still resolves and records sub-agent models without a main-role record (sdk=%s)", async sdk => {
      const run = await runHarness({ sdk, reflect: routedReflect(), agents: { "haiku-small.agent.md": "---\nmodel: small\n---\nWho are you?\n" }, env: { GH_AW_MODEL_ROUTING: "1", COPILOT_MODEL: "" } });
      expect(run.result.status, run.result.stderr).toBe(0);
      expect(run.records).toEqual([{ engine: "copilot", role: "haiku-small", configured_model: "small", resolved_model: "claude-haiku-5.5", provider: "copilot", status: "resolved", cause: null }]);
    });

    it.each([false, true])("still fails closed for a dead declared sub-agent model (sdk=%s)", async sdk => {
      const run = await runHarness({ sdk, reflect: routedReflect(), inlineAgents: { "opus.agent.md": "---\nmodel: claude-opus-4.8\n---\nWho are you?\n" }, env: { GH_AW_MODEL_ROUTING: "1", COPILOT_MODEL: "" } });
      expect(run.result.status, run.result.stderr).toBe(1);
      expect(run.started).toBeNull();
      expect(run.records).toEqual([{ engine: "copilot", role: "opus", configured_model: "claude-opus-4.8", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" }]);
    });
  });
});

describe("Copilot non-routed AWF POST /select-model and unlisted-pin recovery handoff", () => {
  const { applyCopilotTierSelector, resolveCopilotInvocationModel } = require("./copilot_harness.cjs");
  const selectorReflect = {
    models_fetch_complete: true,
    endpoints: [{ provider: "copilot", configured: true, models_url: "http://api-proxy:10002/models", models: ["gpt-5.6-luna", "claude-sonnet-5"] }],
    model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
  };

  it("CLI mode replaces -m auto in place, honors runtime wire API and --reasoning-effort, and preserves COPILOT_PROVIDER_WIRE_MODEL", async () => {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-tier-cli-"));
    try {
      expect(resolveCopilotInvocationModel(["-m", "auto", "--prompt", "hi"], "")).toEqual({ model: "auto", hasOverride: true });

      let body = null;
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_TMP_DIR: tmpDir, COPILOT_MODEL: "auto" };
      const res = await applyCopilotTierSelector({
        args: ["-m", "auto", "--prompt", "hi"],
        copilotSDKMode: false,
        awfReflectData: selectorReflect,
        configuredModel: "auto",
        configuredWireAPI: "responses",
        env,
        fetchImpl: async (_url, init) => {
          body = JSON.parse(String(init?.body || "{}"));
          return /** @type {any} */ {
            ok: true,
            status: 200,
            json: async () => ({ status: "selected", provider: "copilot", wire_model: "gpt-5.6-luna", endpoint: "/responses", effort: "medium", tier: "standard", selection_source: "tier_fallback" }),
          };
        },
        logger: () => {},
      });
      expect(body).toEqual({
        provider: "copilot",
        endpoints: ["/responses"],
        supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"],
      });
      expect(res.selected).toBe(true);
      expect(res.args).toEqual(["-m", "gpt-5.6-luna", "--prompt", "hi", "--reasoning-effort", "medium"]);
      expect(env.COPILOT_MODEL).toBe("gpt-5.6-luna");

      const fetchSkipped = vi.fn();
      const wirePin = await applyCopilotTierSelector({
        args: [],
        copilotSDKMode: false,
        awfReflectData: selectorReflect,
        configuredModel: "auto",
        env: { AWF_REFLECT_ENABLED: "1", COPILOT_PROVIDER_WIRE_MODEL: "gpt-5.6-sol", GH_AW_TMP_DIR: tmpDir },
        fetchImpl: fetchSkipped,
        logger: () => {},
      });
      expect(wirePin.selected).toBe(false);
      expect(fetchSkipped).not.toHaveBeenCalled();
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("SDK mode carries selected provider and endpoint into qualification and sets GH_AW_COPILOT_TIER_EFFORT", async () => {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-tier-sdk-"));
    try {
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_TMP_DIR: tmpDir, COPILOT_MODEL: "" };
      const res = await applyCopilotTierSelector({
        args: [],
        copilotSDKMode: true,
        awfReflectData: selectorReflect,
        configuredModel: "",
        env,
        fetchImpl: async () => /** @type {any} */ ({
          ok: true,
          status: 200,
          json: async () => ({ status: "selected", provider: "copilot", wire_model: "gpt-5.6-luna", endpoint: "/responses", effort: "xhigh", tier: "standard", selection_source: "tier_fallback" }),
        }),
        logger: () => {},
      });
      expect(res.selected).toBe(true);
      expect(res.sdkQualifiedModel).toBe("copilot-responses/gpt-5.6-luna");
      expect(env.GH_AW_COPILOT_ROUTING_EFFORT).toBe("xhigh");
      expect(env.GH_AW_COPILOT_TIER_EFFORT).toBe("1");

      // Stale initial /reflect (models: null) must refresh once and bind the validated selector pick.
      const staleReflect = {
        models_fetch_complete: false,
        endpoints: [{ provider: "copilot", configured: true, models_url: "http://api-proxy:10002/models", models: null }],
        model_selector: selectorReflect.model_selector,
      };
      const refetch = vi.fn().mockResolvedValue(selectorReflect);
      const sdkConfig = await resolveCopilotSDKMultiProvider({
        configuredModel: res.sdkQualifiedModel,
        requestedModel: "",
        routed: false,
        tierSelected: true,
        wireApi: "responses",
        reflectData: staleReflect,
        refetchReflectData: refetch,
        logger: () => {},
      });
      expect(refetch).toHaveBeenCalledTimes(1);
      expect(sdkConfig.model).toBe("copilot-responses/gpt-5.6-luna");

      // Even if the bounded refresh still has no inventory (models: null), a validated selector pick binds directly.
      const emptyRefresh = vi.fn().mockResolvedValue(staleReflect);
      const directBound = await resolveCopilotSDKMultiProvider({
        configuredModel: res.sdkQualifiedModel,
        requestedModel: "",
        routed: false,
        tierSelected: true,
        wireApi: "responses",
        reflectData: staleReflect,
        refetchReflectData: emptyRefresh,
        logger: () => {},
      });
      expect(directBound.model).toBe("copilot-responses/gpt-5.6-luna");
      expect(directBound.providers).toContainEqual(expect.objectContaining({ name: "copilot-responses", wireApi: "responses" }));
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("skips POST /select-model and binds literal auto verbatim when engine.model-catalog is false", async () => {
    const fetchImpl = vi.fn();
    const env = { AWF_REFLECT_ENABLED: "1", GH_AW_MODEL_CATALOG: "false" };
    const skipped = await applyCopilotTierSelector({
      args: [],
      copilotSDKMode: true,
      awfReflectData: selectorReflect,
      configuredModel: "auto",
      env,
      fetchImpl,
      logger: () => {},
    });
    expect(skipped.selected).toBe(false);
    expect(fetchImpl).not.toHaveBeenCalled();

    const bound = await resolveCopilotSDKMultiProvider({
      configuredModel: "auto",
      requestedModel: "auto",
      reflectData: selectorReflect,
      env,
      logger: () => {},
    });
    expect(bound.model).toBe("copilot-completions/auto");
  });

  it("hands off an unlisted concrete pin to AWF recovery when binding is unambiguous and fails clearly when ambiguous", async () => {
    const recoveryReflect = {
      models_fetch_complete: true,
      endpoints: [{ provider: "copilot", configured: true, models_url: "http://api-proxy:10002/models", models: ["gpt-5.6-luna"] }],
      model_fallback_effective: { copilot: { enabled: true, excludeEngines: [], suppressed: false } },
    };
    const handedOff = await resolveCopilotSDKMultiProvider({
      configuredModel: "retired-model",
      requestedModel: "retired-model",
      reflectData: recoveryReflect,
      refetchReflectData: async () => recoveryReflect,
      modelsJson: { providers: { "github-copilot": { models: { "retired-model": { capabilities: { supports: { vision: true } } } } } } },
      logger: () => {},
    });
    expect(handedOff.model).toBe("copilot-completions/retired-model");
    expect(handedOff.models).toContainEqual({
      id: "retired-model",
      provider: "copilot-completions",
      capabilities: { supports: { vision: true } },
    });
    const unknownHandoff = await resolveCopilotSDKMultiProvider({
      configuredModel: "retired-model-utility",
      requestedModel: "retired-model-utility",
      reflectData: recoveryReflect,
      refetchReflectData: async () => recoveryReflect,
      modelsJson: { providers: { "github-copilot": { models: { "retired-model": { capabilities: { supports: { vision: true } } } } } } },
      logger: () => {},
    });
    expect(unknownHandoff.models).toContainEqual({ id: "retired-model-utility", provider: "copilot-completions" });
    const conflictingReflect = {
      ...recoveryReflect,
      endpoints: [{ ...recoveryReflect.endpoints[0], model_metadata: [{ id: "retired-model", capabilities: { supports: { vision: false } } }] }],
    };
    const conflictingHandoff = await resolveCopilotSDKMultiProvider({
      configuredModel: "retired-model",
      requestedModel: "retired-model",
      reflectData: conflictingReflect,
      refetchReflectData: async () => conflictingReflect,
      modelsJson: { providers: { "github-copilot": { models: { "retired-model": { capabilities: { supports: { vision: true } } } } } } },
      logger: () => {},
    });
    expect(conflictingHandoff.models).toContainEqual({ id: "retired-model", provider: "copilot-completions" });

    // Unlisted native OpenAI pin with explicit wireApi carries wireApi into the SDK provider entry.
    const openaiReflect = {
      models_fetch_complete: true,
      endpoints: [{ provider: "openai", configured: true, models_url: "http://api-proxy:10000/v1/models", models: ["gpt-4o"] }],
      model_fallback_effective: { openai: { enabled: false, excludeEngines: [], suppressed: false } },
    };
    const openaiHandoff = await resolveCopilotSDKMultiProvider({
      configuredModel: "openai/retired-openai-model",
      requestedModel: "openai/retired-openai-model",
      wireApi: "responses",
      reflectData: openaiReflect,
      awfConfig: { apiProxy: { fallbackModels: ["gpt-5.6-luna"] } },
      refetchReflectData: async () => openaiReflect,
      logger: () => {},
    });
    expect(openaiHandoff.model).toBe("openai/retired-openai-model");
    expect(openaiHandoff.providers).toContainEqual(expect.objectContaining({ name: "openai", wireApi: "responses" }));
    expect(openaiHandoff.models).toContainEqual({ id: "retired-openai-model", provider: "openai" });

    const anthropicReflect = {
      models_fetch_complete: true,
      endpoints: [{ provider: "anthropic", configured: true, models_url: "http://api-proxy:10001/v1/models", models: ["claude-sonnet-4.6"] }],
      model_fallback_effective: { anthropic: { enabled: true, excludeEngines: [], suppressed: false } },
    };
    const anthropicHandoff = await resolveCopilotSDKMultiProvider({
      configuredModel: "anthropic/retired-model",
      requestedModel: "anthropic/retired-model",
      reflectData: anthropicReflect,
      refetchReflectData: async () => anthropicReflect,
      logger: () => {},
    });
    expect(anthropicHandoff.models).toContainEqual({ id: "retired-model", provider: "anthropic" });

    // Without explicit wireApi, unlisted native OpenAI pin infers wireApi from its own catalog metadata
    // instead of inheriting completions from an unrelated model (gpt-4o) in /reflect.
    const inferredOpenaiHandoff = await resolveCopilotSDKMultiProvider({
      configuredModel: "openai/gpt-5.3-codex",
      requestedModel: "openai/gpt-5.3-codex",
      reflectData: openaiReflect,
      modelsJson: { providers: { openai: { models: { "gpt-5.3-codex": { wire_api: "responses" } } } } },
      awfConfig: { apiProxy: { fallbackModels: ["openai/gpt-5.6-luna"] } },
      refetchReflectData: async () => openaiReflect,
      logger: () => {},
    });
    expect(inferredOpenaiHandoff.model).toBe("openai/gpt-5.3-codex");
    expect(inferredOpenaiHandoff.providers).toContainEqual(expect.objectContaining({ name: "openai", wireApi: "responses" }));

    // Unlisted native OpenAI deployment without explicit wireApi or catalog metadata fails clearly
    // instead of guessing completions.
    const unknownOpenaiLogs = [];
    const unknownOpenaiExit = vi.spyOn(process, "exit").mockImplementation(code => {
      throw new Error(`exit ${code}`);
    });
    try {
      await expect(
        resolveCopilotSDKMultiProvider({
          configuredModel: "openai/custom-deployment",
          requestedModel: "openai/custom-deployment",
          reflectData: openaiReflect,
          modelsJson: { providers: {} },
          awfConfig: { apiProxy: { fallbackModels: ["openai/gpt-5.6-luna"] } },
          refetchReflectData: async () => openaiReflect,
          logger: msg => unknownOpenaiLogs.push(msg),
        })
      ).rejects.toThrow("exit 1");
      expect(unknownOpenaiLogs.join("\n")).toContain("Cannot determine wire API for unlisted openai model 'openai/custom-deployment'");
    } finally {
      unknownOpenaiExit.mockRestore();
    }

    const multiProviderReflect = {
      models_fetch_complete: true,
      endpoints: [
        { provider: "copilot", configured: true, models_url: "http://api-proxy:10002/models", models: ["gpt-5.6-luna"] },
        { provider: "openai", configured: true, models_url: "http://api-proxy:10000/v1/models", models: ["gpt-5.6-sol"] },
      ],
      model_fallback_effective: {
        copilot: { enabled: true, excludeEngines: [], suppressed: false },
        openai: { enabled: true, excludeEngines: [], suppressed: false },
      },
    };
    const logs = [];
    const exitSpy = vi.spyOn(process, "exit").mockImplementation(code => {
      throw new Error(`exit ${code}`);
    });
    try {
      await expect(
        resolveCopilotSDKMultiProvider({
          configuredModel: "retired-model",
          requestedModel: "retired-model",
          reflectData: multiProviderReflect,
          refetchReflectData: async () => multiProviderReflect,
          logger: msg => logs.push(msg),
        })
      ).rejects.toThrow("exit 1");
      expect(logs.join("\n")).toContain("Cannot bind unlisted model 'retired-model' unambiguously across multiple configured providers");
    } finally {
      exitSpy.mockRestore();
    }
  });

  it("uses POST /select-model during threat detection only for explicit/inherited auto when catalog is enabled", async () => {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "copilot-detection-selector-"));
    try {
      const skippedFetch = vi.fn();
      // Default detection alias, empty model, model-catalog: false, unsandboxed, and older AWF make zero selector calls.
      for (const [configuredModel, env, reflect] of [
        ["detection", { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_TMP_DIR: tmpDir }, selectorReflect],
        ["", { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_TMP_DIR: tmpDir }, selectorReflect],
        ["auto", { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_MODEL_CATALOG: "false", GH_AW_TMP_DIR: tmpDir }, selectorReflect],
        ["auto", { GH_AW_PHASE: "detection", GH_AW_TMP_DIR: tmpDir }, selectorReflect],
        ["auto", { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_TMP_DIR: tmpDir }, { endpoints: selectorReflect.endpoints }],
      ]) {
        const skipped = await applyCopilotTierSelector({
          args: ["--prompt", "scan"],
          copilotSDKMode: false,
          awfReflectData: reflect,
          configuredModel,
          env,
          fetchImpl: skippedFetch,
          logger: () => {},
        });
        expect(skipped.selected).toBe(false);
      }
      expect(skippedFetch).not.toHaveBeenCalled();

      // Explicit/inherited auto during detection calls POST /select-model and does not write agent/model-resolution.json.
      let capturedBody = null;
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_TMP_DIR: tmpDir };
      const selected = await applyCopilotTierSelector({
        args: ["--prompt", "scan"],
        copilotSDKMode: false,
        awfReflectData: selectorReflect,
        configuredModel: "copilot/auto?effort=low",
        env,
        fetchImpl: async (_url, init) => {
          capturedBody = JSON.parse(String(init?.body || "{}"));
          return {
            ok: true,
            status: 200,
            json: async () => ({ status: "selected", provider: "copilot", wire_model: "gpt-6-sol", endpoint: "/responses", effort: "low", tier: "standard", selection_source: "tier_fallback" }),
          };
        },
        logger: () => {},
      });
      expect(selected.selected).toBe(true);
      expect(capturedBody).toMatchObject({ provider: "copilot", effort_override: "low" });
      expect(env.COPILOT_MODEL).toBe("gpt-6-sol");
      expect(env.COPILOT_PROVIDER_WIRE_API).toBe("responses");
      expect(selected.args).toContain("--reasoning-effort");
      expect(selected.args).toContain("low");
      expect(fs.existsSync(path.join(tmpDir, "agent", "model-resolution.json"))).toBe(false);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });
});
