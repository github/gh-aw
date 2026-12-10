// @ts-check
"use strict";

const { isDetectionConvention } = require("./threat_engines.cjs");
const { PassThrough } = require("node:stream");
const { runProcess } = require("./process_runner.cjs");
const { streamTranscript } = require("./detection_transcript.cjs");
const { CATEGORIES, readSink } = require("./threat_report_result.cjs");

function maxTurns(lines) {
  for (let i = lines.length - 1; i >= 0; i--) {
    if (!lines[i].trimStart().startsWith("{")) continue;
    try {
      const event = JSON.parse(lines[i]);
      if (event.type === "result" && event.parent_tool_use_id == null) return event.subtype === "error_max_turns";
    } catch {
      // Ordinary diagnostics and incomplete JSON aren't protocol events.
    }
  }
  return false;
}

// Poll for structural completeness only. detect() validates eligibility and
// publishes a valid report before considering any timeout or exit status.
const ALL_ELIGIBLE = Object.fromEntries(CATEGORIES.map(key => [key, true]));
function resultReady(sink) {
  try {
    return Boolean(sink && readSink(sink, ALL_ELIGIBLE));
  } catch {
    return false;
  }
}

// Use the same process-group cleanup and bounded pipe draining as the main
// agent harnesses. Detached descendants are left to the enclosing sandbox's
// lifecycle; reaping every descendant is not a condition for accepting a report.
async function supervise({ launch, args, env, prompt, sink, timeoutMs, signal }) {
  if (signal?.aborted) return { timedOut: false, cancelled: true, exitCode: null, error: new Error("engine cancelled") };
  const deadline = timeoutMs > 0 ? Date.now() + timeoutMs : Infinity;
  // Bundled harnesses give their inner CLI group 5s to stop, then allow 2s
  // for pipe draining. Leave a margin so the outer runner does not kill the
  // harness before it can finish that cleanup. Bare CLIs have no inner runner.
  const shutdownGraceMs = launch.mode === "direct" ? 250 : 10000;
  const stdout = launch.streamTranscript === true ? new PassThrough() : null;
  const stderr = launch.streamTranscript === true ? new PassThrough() : null;
  const transcript = stdout && stderr ? streamTranscript([stdout, stderr], process.stderr).catch(err => err) : undefined;
  let started = false;
  let exited = false;
  let run;
  try {
    run = await runProcess({
      command: launch.command,
      args,
      env,
      cwd: launch.cwd || process.cwd(),
      stdin: launch.mode === "direct" ? prompt : undefined,
      attempt: 0,
      // Engine output must pass through the detector transcript framer. Runner
      // diagnostics may contain private command arguments or engine output.
      log: () => {},
      stdoutStream: stdout,
      stderrStream: stderr,
      onSpawn: () => {
        started = true;
      },
      onExit: () => {
        exited = true;
      },
      maxCollectedOutputBytes: 64 * 1024,
      shutdownGraceMs,
      runtimeGuard: {
        pollIntervalMs: Math.min(250, timeoutMs > 0 ? timeoutMs : 250),
        termGraceMs: shutdownGraceMs,
        shouldTerminate: () => {
          // The execution deadline ends with the harness, not with inherited
          // pipes. The shared runner still bounds draining and finishes any
          // shutdown already requested before exit.
          if (exited) return false;
          if (signal?.aborted) return { terminate: true, reason: "cancelled" };
          if (Date.now() >= deadline) return { terminate: true, reason: "timeout" };
          if (launch.convention !== "imported" && resultReady(sink)) return { terminate: true, reason: "reported" };
          return false;
        },
      },
    });
  } finally {
    stdout?.end();
    stderr?.end();
  }
  const streamError = await transcript;
  const lines = run.stdout.split("\n");
  // The bounded tail may start in the middle of a protocol record.
  if (Buffer.byteLength(run.stdout) >= 64 * 1024) lines.shift();
  const cancelled = run.cancelled || run.runtimeGuardReason === "cancelled";
  const timedOut = run.runtimeGuardReason === "timeout" || (!cancelled && launch.convention === "claude" && maxTurns(lines));
  // Node's spawn event attests startup independently of engine output. AWF
  // needs this marker on nonzero exits too (a finding exits 1).
  if (started && isDetectionConvention(launch.convention)) process.stderr.write(`[${launch.convention}-harness] Detection harness started\n`);
  let error = run.error || streamError || null;
  if (timedOut || cancelled) error ??= new Error(timedOut ? "engine timed out" : "engine cancelled");
  if (!run.runtimeGuardFired && run.exitCode !== 0 && (launch.convention === "imported" || !resultReady(sink))) error ??= new Error(`engine exited with code ${run.exitCode}`);
  return { timedOut, cancelled, exitCode: run.exitCode, error };
}

module.exports = { supervise };
