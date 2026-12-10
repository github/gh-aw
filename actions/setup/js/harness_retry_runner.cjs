// @ts-check

"use strict";

const fs = require("fs");
const path = require("path");
const { formatDuration, sleep } = require("./process_runner.cjs");
const { emitSoftTimeoutSignal, resolveRetryAfterDecision } = require("./harness_retry_guard.cjs");
const { readProtectedAgentRuntimeOutcome } = require("./routing_firewall_paths.cjs");

const AGENT_RUNTIME_INVOCATION_ENV = "AWF_AGENT_RUNTIME_INVOCATION_ID";
const MAX_GITHUB_ENV_DELTA_BYTES = 1024 * 1024;
const executionEvidenceEnvVars = ["GH_AW_AWF_EXECUTION_EVIDENCE_FILE", "GH_AW_AWF_EXECUTION_COMPONENT"];

/** @param {NodeJS.ProcessEnv} [env] */
function resolveHarnessRetryTelemetryPath(env = process.env) {
  const detection = env.GH_AW_PHASE === "detection";
  const directory = env.GH_AW_HARNESS_TELEMETRY_DIR || path.join(env.GH_AW_TMP_DIR || "/tmp/gh-aw", detection ? "threat-detection" : "agent");
  return path.join(directory, detection ? "detection_harness_retry.json" : "harness_retry.json");
}

/**
 * @param {Record<string, string | undefined>} env
 * @returns {{ evidenceFile?: string, component?: string, runId?: string, runAttempt?: string }}
 */
function captureExecutionEvidenceConfiguration(env) {
  return {
    evidenceFile: env.GH_AW_AWF_EXECUTION_EVIDENCE_FILE,
    component: env.GH_AW_AWF_EXECUTION_COMPONENT,
    runId: env.GITHUB_RUN_ID,
    runAttempt: env.GITHUB_RUN_ATTEMPT,
  };
}

/**
 * @template {Record<string, string | undefined>} T
 * @param {T} env
 * @returns {T}
 */
function stripExecutionEvidenceEnv(env) {
  for (const name of executionEvidenceEnvVars) {
    delete env[name];
  }
  return env;
}

/**
 * Observe explicit continuation selectors without retaining their values.
 * @param {string[]} args
 * @param {"claude" | "codex" | "copilot"} engine
 * @returns {"restart" | "resume"}
 */
function selectedHarnessStrategy(args, engine) {
  const valueFlags = new Set(["--prompt", "-p", "--prompt-file", "--model", "-m", "--settings", "--session-id", "--config", "--cd", "-C", "--add-dir", "--allowedTools", "--disallowedTools", ...(engine === "codex" ? ["-c"] : [])]);
  let codexExec = false;
  for (let index = 0; index < args.length; index++) {
    const arg = args[index];
    if (arg === "--") break;
    if (valueFlags.has(arg)) {
      index++;
      continue;
    }
    if (arg === "--continue" || arg === "--resume" || arg.startsWith("--resume=") || (engine !== "codex" && arg === "-r") || (engine === "claude" && arg === "-c")) return "resume";
    if (engine === "codex") {
      if (arg === "exec") codexExec = true;
      else if (codexExec && !arg.startsWith("-")) return arg === "resume" ? "resume" : "restart";
    }
  }
  return "restart";
}

/**
 * `nextDelayMs` overrides the delay before the immediately next attempt; following retries
 * resume exponential backoff from that delay.
 * @typedef {{ exitCode: number, output: string, hasOutput: boolean, durationMs?: number, watchdogFired?: boolean, runtimeGuardFired?: boolean, runtimeGuardReason?: string, safeOutputsByteOffset?: number, nativeTerminalRateLimitError?: boolean, retryAfterMs?: number | null, cancelled?: boolean, failureClasses?: string[], strategy?: "restart" | "resume" }} HarnessAttemptResult
 * @typedef {{ action: "retry" | "stop", exitCode?: number, nextDelayMs?: number }} HarnessFailureDecision
 */

/**
 * Return true when the harness should skip spawning an agent because a prior step
 * already wrote a noop safe-output.
 * @param {{ safeOutputsPath: string, hasNoopInSafeOutputs: (path: string, options: { logger: (message: string) => void }) => boolean, log: (message: string) => void, executionEvidence?: ReturnType<typeof captureExecutionEvidenceConfiguration> }} options
 * @returns {boolean}
 */
function shouldSkipForNoopSafeOutputs({ safeOutputsPath, hasNoopInSafeOutputs, log, executionEvidence }) {
  if (!safeOutputsPath || !hasNoopInSafeOutputs(safeOutputsPath, { logger: log })) {
    return false;
  }
  log("pre-flight: noop message found in safe-outputs — skipping agent (work is already complete or no work needed)");
  const evidenceFile = executionEvidence?.evidenceFile;
  const component = executionEvidence?.component;
  const runId = executionEvidence?.runId;
  const runAttempt = executionEvidence?.runAttempt;
  if (
    evidenceFile &&
    path.isAbsolute(evidenceFile) &&
    typeof component === "string" &&
    /^[a-z][a-z0-9_-]{0,63}$/.test(component) &&
    /^\d+$/.test(runId || "") &&
    /^\d+$/.test(runAttempt || "") &&
    Number.isSafeInteger(Number(runId)) &&
    Number(runId) > 0 &&
    Number.isSafeInteger(Number(runAttempt)) &&
    Number(runAttempt) > 0
  ) {
    try {
      // Only this pre-flight branch proves no model ran; a noop after an attempt does not.
      fs.mkdirSync(path.dirname(evidenceFile), { recursive: true });
      fs.writeFileSync(`${evidenceFile}.tmp`, JSON.stringify({ version: 1, component, run_id: Number(runId), run_attempt: Number(runAttempt), state: "not_started" }) + "\n");
      fs.renameSync(`${evidenceFile}.tmp`, evidenceFile);
      log(`pre-flight: recorded ${component} execution evidence as not_started`);
    } catch (error) {
      log(`pre-flight: could not record zero-use execution evidence: ${error instanceof Error ? error.message : String(error)}`);
    }
  }
  return true;
}

function runPreflightNoopCheck() {
  const { hasNoopInSafeOutputs } = require("./safeoutputs_cli.cjs");
  return shouldSkipForNoopSafeOutputs({
    safeOutputsPath: process.env.GH_AW_SAFE_OUTPUTS || "",
    hasNoopInSafeOutputs,
    log: message => process.stderr.write(`${message}\n`),
    executionEvidence: captureExecutionEvidenceConfiguration(process.env),
  });
}

if (require.main === module && process.argv[2] === "--preflight-noop") {
  process.exitCode = runPreflightNoopCheck() ? 0 : 1;
}

/**
 * Parse a GitHub Actions `GITHUB_ENV` fragment (supporting both `KEY=VALUE` and
 * `KEY<<DELIMITER ... DELIMITER` entries) and return the last value assigned to
 * `key`, or `undefined` when `key` was not written in this fragment.
 * @param {string} content
 * @param {string} key
 * @returns {string | undefined}
 */
function parseGithubEnvValue(content, key) {
  let latest;
  /** @type {string | null} */
  let delimiter = null;
  let heredocKey = "";
  /** @type {string[]} */
  let heredocLines = [];
  for (const line of content.split(/\r?\n/)) {
    if (delimiter !== null) {
      if (line === delimiter) {
        if (heredocKey === key) latest = heredocLines.join("\n");
        delimiter = null;
        heredocKey = "";
        heredocLines = [];
      } else {
        heredocLines.push(line);
      }
      continue;
    }
    if (!line) continue;
    const heredocMatch = /^([^=]+)<<(.+)$/.exec(line);
    if (heredocMatch) {
      heredocKey = heredocMatch[1];
      delimiter = heredocMatch[2];
      heredocLines = [];
      continue;
    }
    const eq = line.indexOf("=");
    if (eq > 0 && line.slice(0, eq) === key) {
      latest = line.slice(eq + 1);
    }
  }
  return latest;
}

/**
 * Clear `AWF_AGENT_RUNTIME_INVOCATION_ID` in `GITHUB_ENV` before an AWF attempt
 * and return the resulting byte offset so only IDs published by that attempt can
 * authorize its protected `host-outcome.json` record.
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {number | null}
 */
function prepareHostRuntimeOutcomeEnv(env = process.env) {
  const envFile = env.GITHUB_ENV;
  if (typeof envFile !== "string" || !envFile || !path.isAbsolute(envFile) || /[\r\n]/.test(envFile)) return null;
  let fd;
  try {
    const lstat = fs.lstatSync(envFile);
    if (lstat.isSymbolicLink() || !lstat.isFile()) return null;
    const noFollow = typeof fs.constants.O_NOFOLLOW === "number" ? fs.constants.O_NOFOLLOW : 0;
    fd = fs.openSync(envFile, fs.constants.O_RDWR | fs.constants.O_APPEND | noFollow | (fs.constants.O_NONBLOCK ?? 0));
    const stat = fs.fstatSync(fd);
    if (!stat.isFile()) return null;
    let prefix = "";
    if (stat.size > 0) {
      const tail = Buffer.alloc(1);
      if (fs.readSync(fd, tail, 0, 1, stat.size - 1) === 1 && tail[0] !== 0x0a) prefix = "\n";
    }
    fs.writeSync(fd, `${prefix}${AGENT_RUNTIME_INVOCATION_ENV}=\n`);
    return fs.fstatSync(fd).size;
  } catch {
    return null;
  } finally {
    if (fd !== undefined) fs.closeSync(fd);
  }
}

/**
 * Verify and read AWF's protected host-owned termination outcome for the current
 * attempt using the invocation ID appended to `GITHUB_ENV` since `offsetText`.
 * @param {string | number | undefined} offsetText
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {"exited" | "timed_out" | "cancelled" | null}
 */
function readCurrentHostRuntimeOutcome(offsetText, env = process.env) {
  const rawOffset = typeof offsetText === "number" ? String(offsetText) : offsetText;
  if (typeof rawOffset !== "string" || !/^\d+$/.test(rawOffset)) return null;
  const offset = Number(rawOffset);
  if (!Number.isSafeInteger(offset) || offset < 0) return null;
  const envFile = env.GITHUB_ENV;
  if (typeof envFile !== "string" || !envFile || !path.isAbsolute(envFile) || /[\r\n]/.test(envFile)) return null;
  let fd;
  let appended = "";
  try {
    const lstat = fs.lstatSync(envFile);
    if (lstat.isSymbolicLink() || !lstat.isFile()) return null;
    const noFollow = typeof fs.constants.O_NOFOLLOW === "number" ? fs.constants.O_NOFOLLOW : 0;
    fd = fs.openSync(envFile, fs.constants.O_RDONLY | noFollow | (fs.constants.O_NONBLOCK ?? 0));
    const stat = fs.fstatSync(fd);
    if (!stat.isFile() || stat.size < offset || stat.size - offset > MAX_GITHUB_ENV_DELTA_BYTES) return null;
    const length = stat.size - offset;
    if (length === 0) return null;
    const buffer = Buffer.alloc(length);
    let readBytes = 0;
    while (readBytes < length) {
      const count = fs.readSync(fd, buffer, readBytes, length - readBytes, offset + readBytes);
      if (!count) break;
      readBytes += count;
    }
    if (readBytes !== length) return null;
    appended = buffer.toString("utf8");
  } catch {
    return null;
  } finally {
    if (fd !== undefined) fs.closeSync(fd);
  }
  const invocationId = parseGithubEnvValue(appended, AGENT_RUNTIME_INVOCATION_ENV);
  if (!invocationId) return null;
  // Windows bootstrap makes /tmp/gh-aw an alias for the trusted runner temp directory.
  const windowsRoot = env.RUNNER_OS === "Windows" && env.RUNNER_TEMP && path.isAbsolute(env.RUNNER_TEMP) ? path.join(env.RUNNER_TEMP, "gh-aw") : "";
  const rootDir = env.GH_AW_TMP_DIR || windowsRoot || (env.GH_AW_MODELS_JSON_PATH ? path.dirname(env.GH_AW_MODELS_JSON_PATH) : "/tmp/gh-aw");
  return readProtectedAgentRuntimeOutcome(rootDir, { expectedInvocationId: invocationId })?.outcome ?? null;
}

/**
 * Host-only startup lifecycle updates. Never forward execution-evidence configuration
 * or engine output through this advisory telemetry channel.
 * @param {string} event
 * @param {number} attempt
 * @param {number} value Backoff before a start, or the observed exit code on finish.
 * @param {boolean | string} [statusHint]
 */
function recordStartupAttempt(event, attempt, value, statusHint = false) {
  try {
    if (!["start", "finish"].includes(event) || !Number.isSafeInteger(attempt) || attempt < 1 || !Number.isSafeInteger(value) || value < 0) return;
    const startupFailure = statusHint === true || statusHint === "startup_error";
    const cancelled = statusHint === "cancelled";
    const telemetryPath = resolveHarnessRetryTelemetryPath();
    /** @type {{ attempts: number, exit_code: number, attempt_results: unknown[], startup_attempt_results: Record<string, any>[] }} */
    let telemetry = { attempts: 0, exit_code: 1, attempt_results: [], startup_attempt_results: [] };
    if (event !== "start" || attempt !== 1) {
      try {
        telemetry = JSON.parse(fs.readFileSync(telemetryPath, "utf8"));
      } catch {
        // Missing telemetry must not prevent startup or retry.
      }
    }
    if (!Array.isArray(telemetry.startup_attempt_results)) telemetry.startup_attempt_results = [];
    if (event === "start") {
      telemetry.startup_attempt_results.push({
        attempt,
        attempt_id: `startup:${attempt}`,
        started_at: Date.now(),
        finished_at: null,
        strategy: "restart",
        backoff_ms: value,
        outcome: "running",
        exit_code: null,
        failure_classes: [],
      });
    } else {
      const current = telemetry.startup_attempt_results.find(result => result.attempt === attempt);
      if (!current) return;
      current.finished_at = Date.now();
      current.exit_code = value;
      current.outcome = value === 0 ? "success" : cancelled || [130, 143].includes(value) ? "cancelled" : "failure";
      current.failure_classes = startupFailure ? ["startup_error"] : [];
    }
    fs.mkdirSync(path.dirname(telemetryPath), { recursive: true });
    fs.writeFileSync(`${telemetryPath}.tmp`, JSON.stringify(telemetry) + "\n");
    fs.renameSync(`${telemetryPath}.tmp`, telemetryPath);
  } catch {
    // Startup telemetry is advisory, including malformed or unwritable records.
  }
}

if (require.main === module && process.argv[2] === "--startup-attempt") {
  recordStartupAttempt(process.argv[3], Number(process.argv[4]), Number(process.argv[5]), process.argv[6] || "");
}

if (require.main === module && process.argv[2] === "--prepare-host-outcome") {
  const offset = prepareHostRuntimeOutcomeEnv();
  if (offset !== null) process.stdout.write(`${offset}\n`);
}

if (require.main === module && process.argv[2] === "--host-runtime-outcome") {
  const outcome = readCurrentHostRuntimeOutcome(process.argv[3]);
  if (outcome !== null) process.stdout.write(`${outcome}\n`);
}

/**
 * Return true when a failed attempt wrote a noop safe-output, making retries wasteful.
 * @param {{ attempt: number, safeOutputsPath: string, hasNoopInSafeOutputs: (path: string, options: { logger: (message: string) => void }) => boolean, log: (message: string) => void }} options
 * @returns {boolean}
 */
function shouldStopForNoopSafeOutputs({ attempt, safeOutputsPath, hasNoopInSafeOutputs, log }) {
  if (!safeOutputsPath || !hasNoopInSafeOutputs(safeOutputsPath, { logger: log })) {
    return false;
  }
  log(`attempt ${attempt + 1}: noop message found in safe-outputs — not retrying (work is already complete or no work needed)`);
  return true;
}

/**
 * Shared retry loop for engine harnesses. Engine-specific argument selection,
 * execution, and failure classification remain callbacks; this centralizes the
 * attempt/backoff/soft-timeout/success state machine.
 * @param {{
 *   maxRetries: number,
 *   initialDelayMs: number,
 *   backoffMultiplier: number,
 *   maxDelayMs: number,
 *   driverStartTime: number,
 *   harnessName: string,
 *   log: (message: string) => void,
 *   softTimeoutGuard: { timeoutMinutes: number, softDeadlineMs: number } | null,
 *   runAttempt: (attempt: number, observeStrategy: (strategy: "restart" | "resume") => void) => Promise<HarnessAttemptResult>,
 *   handleFailure: (context: { attempt: number, result: HarnessAttemptResult, maxRetries: number }) => Promise<HarnessFailureDecision> | HarnessFailureDecision,
 *   getRetryMode?: (attempt: number) => string,
 *   sleepFn?: (ms: number) => Promise<void>,
 *   telemetryPath?: string,
 *   evaluateDecision?: () => Promise<import("./skip_if_decision.cjs").SkipDecision | null>,
 * }} options
 * @returns {Promise<{ exitCode: number, attempts: number, lastResult: HarnessAttemptResult | null }>}
 */
async function runHarnessRetryLoop(options) {
  let delay = options.initialDelayMs;
  let lastExitCode = 1;
  let attempts = 0;
  /** @type {HarnessAttemptResult | null} */
  let lastResult = null;
  const sleepFor = options.sleepFn ?? sleep;
  let startupAttemptId;
  if (options.telemetryPath) {
    try {
      const startup = JSON.parse(fs.readFileSync(options.telemetryPath, "utf8")).startup_attempt_results?.at(-1);
      if (startup?.outcome === "running" && Number.isSafeInteger(startup.attempt) && startup.attempt > 0) startupAttemptId = `startup:${startup.attempt}`;
    } catch {
      // Standalone harnesses have no host startup scope.
    }
  }
  /** @type {{ attempt: number, attempt_id: string, startup_attempt_id?: string, started_at: number, finished_at: number | null, strategy: "restart" | "resume", backoff_ms: number, outcome: string, exit_code: number | null, failure_classes: string[] }[]} */
  const attemptResults = [];
  /** @type {import("./types/unified_session").HarnessDecisionData[]} */
  const decisionResults = [];
  if (options.telemetryPath && (process.env.GH_AW_SKIP_IF_DECISION || options.evaluateDecision)) {
    try {
      const prior = JSON.parse(fs.readFileSync(options.telemetryPath, "utf8")).decision_results;
      const { normalizeHarnessDecisionData, MAX_HARNESS_DECISIONS } = require("./harness_retry_record.cjs");
      if (Array.isArray(prior) && prior.length <= MAX_HARNESS_DECISIONS) {
        for (const value of prior) {
          const decision = normalizeHarnessDecisionData(value);
          if (decision) decisionResults.push(decision);
          else options.log("skip-if-decision: ignored invalid prior decision telemetry");
        }
      }
    } catch (error) {
      const missing = error && typeof error === "object" && "code" in error && error.code === "ENOENT";
      if (!missing) options.log("skip-if-decision: could not read prior decision telemetry");
    }
  }
  /** @param {"start" | "finish"} event @param {(typeof attemptResults)[number]} result */
  const writeAttemptMarker = (event, result) => {
    try {
      // Use stdout: direct execution may capture stdout only. Never copy raw child
      // output to new files; the aggregate log's existing redaction remains authoritative.
      process.stdout.write(`\n[gh-aw-harness-attempt] ${JSON.stringify({ event, attempt_id: result.attempt_id, attempt: result.attempt, ...(result.startup_attempt_id ? { startup_attempt_id: result.startup_attempt_id } : {}) })}\n`);
    } catch {
      // Boundary markers are advisory and must not affect retry decisions.
    }
  };
  const writeTelemetry = () => {
    if (!options.telemetryPath) return;
    try {
      fs.mkdirSync(path.dirname(options.telemetryPath), { recursive: true });
      let startupAttempts;
      try {
        startupAttempts = JSON.parse(fs.readFileSync(options.telemetryPath, "utf8")).startup_attempt_results;
      } catch {
        // A standalone harness has no host startup telemetry.
      }
      fs.writeFileSync(
        `${options.telemetryPath}.tmp`,
        JSON.stringify({
          attempts,
          exit_code: lastExitCode,
          attempt_results: attemptResults,
          ...(decisionResults.length ? { decision_results: decisionResults } : {}),
          ...(Array.isArray(startupAttempts) ? { startup_attempt_results: startupAttempts } : {}),
        }) + "\n"
      );
      fs.renameSync(`${options.telemetryPath}.tmp`, options.telemetryPath);
    } catch (error) {
      try {
        options.log(`could not record harness retry telemetry: ${error instanceof Error ? error.message : String(error)}`);
      } catch {
        // Telemetry diagnostics must not change the harness outcome.
      }
    }
  };
  writeTelemetry();

  const recordSoftTimeoutOnLastAttempt = () => {
    const previous = attemptResults.at(-1);
    if (!previous || previous.outcome !== "failure" || previous.failure_classes.includes("cancelled_or_timed_out")) return;
    if (!previous.failure_classes.includes("agent_time_limit_exceeded")) {
      previous.failure_classes = [...previous.failure_classes, "agent_time_limit_exceeded"];
    }
    writeTelemetry();
  };

  try {
    for (let attempt = 0; attempt <= options.maxRetries; attempt++) {
      if (options.softTimeoutGuard && Date.now() >= options.softTimeoutGuard.softDeadlineMs) {
        emitSoftTimeoutSignal(options.softTimeoutGuard, `before attempt ${attempt + 1}`, options.harnessName, options.log);
        recordSoftTimeoutOnLastAttempt();
        lastExitCode = 1;
        break;
      }

      let backoffMs = 0;
      /** @type {"restart" | "resume"} */
      let strategy = "restart";
      if (attempt > 0) {
        const retryMode = options.getRetryMode ? options.getRetryMode(attempt) : "fresh run";
        strategy = /(?:resume|continue)/.test(retryMode) ? "resume" : "restart";
        const sleepDelay = options.softTimeoutGuard ? Math.min(delay, Math.max(0, options.softTimeoutGuard.softDeadlineMs - Date.now())) : delay;
        backoffMs = sleepDelay;
        options.log(`retry ${attempt}/${options.maxRetries}: sleeping ${sleepDelay}ms before next attempt (${retryMode})`);
        await sleepFor(sleepDelay);
        delay = Math.min(delay * options.backoffMultiplier, options.maxDelayMs);
        options.log(`retry ${attempt}/${options.maxRetries}: woke up, next delay will be ${delay}ms`);
        if (options.softTimeoutGuard && Date.now() >= options.softTimeoutGuard.softDeadlineMs) {
          emitSoftTimeoutSignal(options.softTimeoutGuard, "after backoff sleep", options.harnessName, options.log);
          recordSoftTimeoutOnLastAttempt();
          lastExitCode = 1;
          break;
        }
      }

      const decision = await (options.evaluateDecision ?? (() => (process.env.GH_AW_SKIP_IF_DECISION ? require("./skip_if_decision.cjs").evaluateSkipIfDecision({ log: options.log }) : null)))();
      if (decision) {
        decisionResults.push({ ...decision, proposedAttempt: attempt + 1, ...(startupAttemptId ? { startupAttemptId } : {}), timestamp: Date.now(), avoidedInvocation: decision.outcome === "deny" });
        writeTelemetry();
        if (decision.outcome === "deny") {
          require("./skip_if_decision.cjs").recordDecisionSkip(options.log);
          lastExitCode = 0;
          break;
        }
        if (options.softTimeoutGuard && Date.now() >= options.softTimeoutGuard.softDeadlineMs) {
          emitSoftTimeoutSignal(options.softTimeoutGuard, "after decision evaluation", options.harnessName, options.log);
          recordSoftTimeoutOnLastAttempt();
          lastExitCode = 1;
          break;
        }
      }

      attempts = attempt + 1;
      /** @type {(typeof attemptResults)[number]} */
      const attemptResult = {
        attempt: attempts,
        attempt_id: `harness:${attempts}`,
        ...(startupAttemptId ? { startup_attempt_id: startupAttemptId } : {}),
        started_at: Date.now(),
        finished_at: null,
        strategy,
        backoff_ms: backoffMs,
        outcome: "running",
        exit_code: null,
        failure_classes: [],
      };
      attemptResults.push(attemptResult);
      writeTelemetry();
      writeAttemptMarker("start", attemptResult);
      let result;
      try {
        result = await options.runAttempt(attempt, selected => {
          if (selected === "restart" || selected === "resume") {
            attemptResult.strategy = selected;
            writeTelemetry();
          }
        });
      } catch (error) {
        attemptResult.finished_at = Date.now();
        attemptResult.outcome = "interrupted";
        writeAttemptMarker("finish", attemptResult);
        throw error;
      }
      if (result.runtimeGuardFired && result.exitCode === 0) {
        options.log(`attempt ${attempt + 1}: runtime guard fired but process exited 0 — normalizing exit code to 1`);
        result.exitCode = 1;
      }
      lastResult = result;
      lastExitCode = result.exitCode;
      attemptResult.exit_code = result.exitCode;
      attemptResult.finished_at = Date.now();
      attemptResult.outcome = result.cancelled ? "cancelled" : result.exitCode === 0 ? "success" : "failure";
      if (result.strategy === "restart" || result.strategy === "resume") attemptResult.strategy = result.strategy;
      if (result.exitCode !== 0) {
        attemptResult.failure_classes = [result.cancelled ? "cancelled" : result.runtimeGuardFired ? "runtime_guard" : result.watchdogFired ? "watchdog" : result.hasOutput ? "unknown_error" : "no_output"];
      }
      writeAttemptMarker("finish", attemptResult);
      writeTelemetry();

      if (result.cancelled) {
        options.log(`attempt ${attempt + 1}: cancelled — not retrying`);
        break;
      }

      if (result.exitCode === 0) {
        options.log(`success on attempt ${attempt + 1}: totalDuration=${formatDuration(Date.now() - options.driverStartTime)}`);
        lastExitCode = 0;
        break;
      }

      let failureDecision = await options.handleFailure({ attempt, result, maxRetries: options.maxRetries });
      if (failureDecision.action === "retry" && result.retryAfterMs != null) {
        failureDecision = { ...failureDecision, ...resolveRetryAfterDecision({ ...options, attempt, result }) };
      }
      if (result.failureClasses?.length) {
        attemptResult.failure_classes = result.failureClasses;
      }
      if (typeof failureDecision.exitCode === "number") {
        lastExitCode = failureDecision.exitCode;
      }
      if (typeof failureDecision.nextDelayMs === "number") {
        delay = failureDecision.nextDelayMs;
      }
      writeTelemetry();
      if (failureDecision.action === "retry") {
        continue;
      }
      break;
    }
  } finally {
    writeTelemetry();
  }

  return { exitCode: lastExitCode, attempts, lastResult };
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = {
    captureExecutionEvidenceConfiguration,
    parseGithubEnvValue,
    prepareHostRuntimeOutcomeEnv,
    readCurrentHostRuntimeOutcome,
    resolveHarnessRetryTelemetryPath,
    recordStartupAttempt,
    runHarnessRetryLoop,
    runPreflightNoopCheck,
    shouldSkipForNoopSafeOutputs,
    shouldStopForNoopSafeOutputs,
    stripExecutionEvidenceEnv,
    selectedHarnessStrategy,
  };
}
