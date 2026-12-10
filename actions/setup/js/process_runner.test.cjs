import { describe, it, expect, vi } from "vitest";
import { createRequire } from "module";
import { createHash } from "crypto";
import { execFileSync } from "node:child_process";
import { PassThrough } from "node:stream";

const require = createRequire(import.meta.url);
const {
  runProcess,
  formatDuration,
  sleep,
  buildCopilotSDKEnv,
  isCopilotSDKEnabled,
  resolveStallWarningIntervalMs,
  formatStepTimeoutBudget,
  DEFAULT_STALL_WARNING_INTERVAL_MS,
  MIN_STALL_WARNING_INTERVAL_MS,
  MAX_STALL_WARNING_INTERVAL_MS,
} = require("./process_runner.cjs");

describe("process_runner.cjs", () => {
  describe("formatDuration", () => {
    it("formats zero milliseconds as 0s", () => {
      expect(formatDuration(0)).toBe("0s");
    });

    it("formats sub-minute durations as seconds only", () => {
      expect(formatDuration(1000)).toBe("1s");
      expect(formatDuration(45000)).toBe("45s");
      expect(formatDuration(59999)).toBe("59s");
    });

    it("formats exactly one minute", () => {
      expect(formatDuration(60000)).toBe("1m 0s");
    });

    it("formats minutes and seconds", () => {
      expect(formatDuration(192000)).toBe("3m 12s");
      expect(formatDuration(125500)).toBe("2m 5s");
    });

    it("truncates sub-second precision", () => {
      expect(formatDuration(1999)).toBe("1s");
    });
  });

  describe("sleep", () => {
    it("returns a promise that resolves after the given delay", async () => {
      vi.useFakeTimers();
      try {
        const promise = sleep(1000);
        vi.advanceTimersByTime(1000);
        await expect(promise).resolves.toBeUndefined();
      } finally {
        vi.useRealTimers();
      }
    });

    it("resolves immediately for 0ms", async () => {
      await expect(sleep(0)).resolves.toBeUndefined();
    });
  });

  describe("runProcess", () => {
    it("does not signal a reaped process group after a successful close", async () => {
      const kill = vi.spyOn(process, "kill");
      try {
        const result = await runProcess({
          command: process.execPath,
          args: ["-e", "process.stdout.write('completed')"],
          attempt: 0,
          log: () => {},
        });
        expect(result.exitCode).toBe(0);
        expect(result.stdout).toBe("completed");
        expect(kill).not.toHaveBeenCalled();
      } finally {
        kill.mockRestore();
      }
    });
    it("frames stdout independently from interleaved stderr and fragmented UTF-8", async () => {
      const observed = [];
      const result = await runProcess({
        command: process.execPath,
        args: [
          "-e",
          `const b=Buffer.from('{"type":"turn.failed","error":{"message":"🐙 invalid_request_error"}}\\n');const split=b.indexOf(Buffer.from('🐙'))+2;process.stdout.write(b.subarray(0,split));setTimeout(()=>process.stderr.write('progress\\n'),30);setTimeout(()=>process.stdout.write(b.subarray(split)),60);`,
        ],
        attempt: 0,
        log: () => {},
        onStdoutLine: line => observed.push(JSON.parse(line)),
      });
      expect(observed[0].error.message).toBe("🐙 invalid_request_error");
      expect(result.stdout).toContain("🐙");
      expect(result.stderr).toBe("progress\n");
      expect(
        result.output
          .split("\n")
          .filter(Boolean)
          .map(line => (line.startsWith("{") ? JSON.parse(line).type : line))
      ).toEqual(["turn.failed", "progress"]);
    });

    it("bounds collected classifier output without truncating forwarded output", async () => {
      const writes = [];
      const original = process.stdout.write;
      process.stdout.write = chunk => {
        writes.push(Buffer.from(chunk));
        return true;
      };
      try {
        const result = await runProcess({ command: process.execPath, args: ["-e", "process.stdout.write('x'.repeat(10000)+'tail')"], attempt: 0, log: () => {}, maxCollectedOutputBytes: 1024 });
        expect(Buffer.byteLength(result.stdout)).toBeLessThanOrEqual(1024);
        expect(result.stdout.endsWith("tail")).toBe(true);
        expect(Buffer.concat(writes).length).toBe(10004);
      } finally {
        process.stdout.write = original;
      }
    });

    it("observes every stderr line independently of the bounded classifier tail", async () => {
      const observed = [];
      const original = process.stderr.write;
      process.stderr.write = () => true;
      try {
        const result = await runProcess({
          command: process.execPath,
          args: ["-e", `process.stderr.write('startup failure\\r\\n'+'x'.repeat(2000)+'\\n');process.stdout.write('stdout\\n');setTimeout(()=>process.stderr.write('unterminated tail'),20);`],
          attempt: 0,
          log: () => {},
          maxCollectedOutputBytes: 1024,
          onStderrLine: line => observed.push(line),
        });
        expect(result.exitCode).toBe(0);
        expect(observed).toEqual(["startup failure", "x".repeat(2000), "unterminated tail"]);
        expect(result.stderr).not.toContain("startup failure");
        expect(result.stdout).toBe("stdout\n");
      } finally {
        process.stderr.write = original;
      }
    });

    it("preserves a bounded stdout prefix when dropping an oversized line", async () => {
      const observedLines = [];
      const observedPrefixes = [];
      const original = process.stdout.write;
      process.stdout.write = () => true;
      try {
        const result = await runProcess({
          command: process.execPath,
          args: ["-e", `process.stdout.write(JSON.stringify({type:"item.completed",item:{id:"call-1",type:"mcp_tool_call",server:"github",result:"x".repeat(1048576)}})+"\\n")`],
          attempt: 0,
          log: () => {},
          maxCollectedOutputBytes: 1024,
          onStdoutLine: line => observedLines.push(line),
          onStdoutLinePrefix: prefix => observedPrefixes.push(prefix),
        });
        expect(result.exitCode).toBe(0);
        expect(observedLines).toEqual([]);
        expect(observedPrefixes).toHaveLength(1);
        expect(observedPrefixes[0]).toContain('"id":"call-1"');
        expect(observedPrefixes[0]).toContain('"server":"github"');
        expect(observedPrefixes[0]).toHaveLength(64 * 1024);
      } finally {
        process.stdout.write = original;
      }
    });

    it("kills descendants holding inherited stdio when the runtime guard fires", async () => {
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", `require('child_process').spawn(process.execPath,['-e','setInterval(()=>{},1000)'],{stdio:'inherit'});process.stdout.write('ready\\n');setInterval(()=>{},1000);`],
        attempt: 0,
        log: () => {},
        runtimeGuard: { shouldTerminate: () => true, pollIntervalMs: 100, termGraceMs: 100 },
        drainTimeoutMs: 100,
      });
      expect(result.runtimeGuardFired).toBe(true);
      expect(result.durationMs).toBeLessThan(2000);
    });

    it.each(["guard", "watchdog", "cancellation"])("finishes %s escalation when the CLI exits before a TERM-resistant descendant", async mode => {
      const priorHandlers = new Set(process.listeners("SIGTERM"));
      const kill = vi.spyOn(process, "kill");
      let parentPid;
      let descendantPid;
      const grandchild = "process.on('SIGTERM',()=>{});process.send('ready');setTimeout(()=>process.exit(0),4000);setInterval(()=>{},1000)";
      try {
        const result = await runProcess({
          command: process.execPath,
          args: [
            "-e",
            `const c=require('child_process').spawn(process.execPath,['-e',${JSON.stringify(grandchild)}],{stdio:['ignore','ignore','ignore','ipc']});c.on('message',()=>process.stdout.write(JSON.stringify({parent:process.pid,descendant:c.pid})+'\\n'));setInterval(()=>{},1000)`,
          ],
          attempt: 0,
          log: () => {},
          onStdoutLine: line => {
            const ids = JSON.parse(line);
            parentPid = ids.parent;
            descendantPid = ids.descendant;
            if (mode === "cancellation") process.listeners("SIGTERM").find(handler => !priorHandlers.has(handler))();
          },
          runtimeGuard: mode === "guard" ? { shouldTerminate: () => !!descendantPid, pollIntervalMs: 50, termGraceMs: 100 } : undefined,
          postResultWatchdog: mode === "watchdog" ? { shouldArm: () => !!descendantPid, inactivityTimeoutMs: 50, pollIntervalMs: 50, termGraceMs: 100 } : undefined,
          shutdownGraceMs: 100,
          drainTimeoutMs: 100,
        });
        expect(kill.mock.calls).toContainEqual([-parentPid, "SIGKILL"]);
        expect(result.durationMs).toBeLessThan(2500);
        if (mode === "guard") expect(result.runtimeGuardFired).toBe(true);
        if (mode === "watchdog") expect(result.watchdogFired).toBe(true);
        if (mode === "cancellation") expect(result.cancelled).toBe(true);
        let state;
        try {
          state = execFileSync("ps", ["-p", String(descendantPid), "-o", "stat="], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim();
        } catch (error) {
          if (error.status !== 1) throw error;
          state = "";
        }
        expect(state === "" || state.startsWith("Z")).toBe(true);
      } finally {
        if (descendantPid) {
          try {
            process.kill(descendantPid, "SIGKILL");
          } catch (error) {
            if (error.code !== "ESRCH") throw error;
          }
        }
        kill.mockRestore();
      }
    });

    it("bounds stdio drain after the direct child exits but a descendant remains", async () => {
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", `const c=require('child_process').spawn(process.execPath,['-e','setInterval(()=>{},1000)'],{stdio:'inherit'});c.unref();`],
        attempt: 0,
        log: () => {},
        drainTimeoutMs: 100,
      });
      expect(result.exitCode).toBe(0);
      expect(result.durationMs).toBeLessThan(2000);
    });

    it("preserves cancellation even when a child handles SIGTERM and exits zero", async () => {
      let scheduled = false;
      const originalHandlers = new Set(process.listeners("SIGTERM"));
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "process.on('SIGTERM',()=>process.exit(0));process.stdout.write('ready\\n');setInterval(()=>{},1000);"],
        attempt: 0,
        log: () => {},
        onStdoutLine: () => {
          if (!scheduled) {
            scheduled = true;
            process.listeners("SIGTERM").find(handler => !originalHandlers.has(handler))();
          }
        },
        shutdownGraceMs: 100,
        drainTimeoutMs: 100,
      });
      expect(result.cancelled).toBe(true);
      expect(result.exitCode).toBe(143);
    });

    it("routes output to caller-owned streams and honors an explicit cwd", async () => {
      const stdout = new PassThrough({ highWaterMark: 1 });
      const stderr = new PassThrough({ highWaterMark: 1 });
      let out = "";
      let err = "";
      stdout.on("data", chunk => {
        out += chunk;
      });
      stderr.on("data", chunk => {
        err += chunk;
      });
      const started = vi.fn();
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "process.stdout.write(process.cwd());process.stderr.write('private diagnostic')"],
        cwd: require("node:os").tmpdir(),
        stdoutStream: stdout,
        stderrStream: stderr,
        onSpawn: started,
        attempt: 0,
        log: () => {},
      });
      expect(result.exitCode).toBe(0);
      expect(started).toHaveBeenCalledOnce();
      expect(out).toBe(require("node:fs").realpathSync(require("node:os").tmpdir()));
      expect(err).toBe("private diagnostic");
      expect(stdout.writableEnded).toBe(false);
      expect(stderr.writableEnded).toBe(false);
      expect(stdout.listenerCount("drain")).toBe(0);
      expect(stderr.listenerCount("drain")).toBe(0);
      stdout.end();
      stderr.end();
    });

    it("retains captured output when forwarding is disabled", async () => {
      const stdout = vi.spyOn(process.stdout, "write");
      const stderr = vi.spyOn(process.stderr, "write");
      try {
        const result = await runProcess({
          command: process.execPath,
          args: ["-e", "console.log('private stdout');console.error('private stderr')"],
          stdoutStream: null,
          stderrStream: null,
          attempt: 0,
          log: () => {},
        });
        expect(result).toMatchObject({ exitCode: 0, stdout: "private stdout\n", stderr: "private stderr\n" });
        expect(stdout).not.toHaveBeenCalled();
        expect(stderr).not.toHaveBeenCalled();
      } finally {
        stdout.mockRestore();
        stderr.mockRestore();
      }
    });

    it("resolves with exitCode 0 for a successful command", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "process.exit(0)"],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      expect(result.exitCode).toBe(0);
      expect(result.durationMs).toBeGreaterThanOrEqual(0);
    });

    it("writes provided stdin to the child and closes the stream", async () => {
      const logs = [];
      const stdin = Buffer.concat([Buffer.from("prompt\n", "utf8"), Buffer.from([0, 0xff]), Buffer.alloc(128 * 1024, 0x42)]);
      const expectedHash = createHash("sha256").update(stdin).digest("hex");
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "const chunks=[]; process.stdin.on('data', chunk => chunks.push(chunk)); process.stdin.on('end', () => process.stdout.write(require('crypto').createHash('sha256').update(Buffer.concat(chunks)).digest('hex')));"],
        attempt: 0,
        log: msg => logs.push(msg),
        stdin,
      });
      expect(result.exitCode).toBe(0);
      expect(result.output).toContain(expectedHash);
    });

    it("resolves with the actual non-zero exit code on failure", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "process.exit(42)"],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      expect(result.exitCode).toBe(42);
    });

    it("synthesizes the conventional 128+signal exit code when the child is killed by a fatal signal", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        // Self-signal rather than relying on the OS to deliver SIGSEGV so the test is
        // deterministic across platforms; Node reports code=null, signal="SIGSEGV" here,
        // exactly as it would for a real crash.
        args: ["-e", "process.kill(process.pid, 'SIGSEGV')"],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      expect(result.exitCode).toBe(139); // 128 + SIGSEGV(11)
      expect(logs.some(l => l.includes("signal=SIGSEGV"))).toBe(true);
    });

    it("collects stdout output and sets hasOutput", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", 'process.stdout.write("hello stdout"); process.exit(0)'],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      expect(result.hasOutput).toBe(true);
      expect(result.output).toContain("hello stdout");
    });

    it("collects stderr output and sets hasOutput", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", 'process.stderr.write("hello stderr"); process.exit(1)'],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      expect(result.hasOutput).toBe(true);
      expect(result.output).toContain("hello stderr");
      expect(logs).toContain("attempt 1: driver stderr summary: exitCode=1 category=unclassified source=stderr");
    });

    it("sets hasOutput false when no output is produced", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "process.exit(1)"],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      expect(result.hasOutput).toBe(false);
      expect(result.output).toBe("");
      expect(logs).toContain("attempt 1: driver stderr summary: exitCode=1 category=no_output source=stderr");
    });

    it("classifies redirected shell startup errors without treating arbitrary stdout as a guard", async () => {
      const startupLogs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", `process.stdout.write("bash: missing-driver: command not found\\n"); process.exit(127);`],
        attempt: 0,
        log: message => startupLogs.push(message),
      });
      expect(startupLogs).toContain("attempt 1: driver stderr summary: exitCode=127 category=process_startup source=stdout");

      const guardLogs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", `process.stdout.write("Maximum effective tokens exceeded\\n"); process.exit(1);`],
        attempt: 0,
        log: message => guardLogs.push(message),
      });
      expect(guardLogs).toContain("attempt 1: driver stderr summary: exitCode=1 category=unclassified source=stdout");
    });

    it("applies the final tail window before filtering redirected stdout", async () => {
      const logs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", `process.stdout.write("TypeError: old failure\\n" + "noise\\n".repeat(21)); process.exit(1);`],
        attempt: 0,
        log: message => logs.push(message),
      });
      expect(logs).toContain("attempt 1: driver stderr summary: exitCode=1 category=unclassified source=stdout");
    });

    it.each([
      ["untagged", { type: "session.error", data: { errorType: "InjectedError", code: 400, message: "The requested model is not supported" } }, "unclassified"],
      ["foreign", { type: "session.error", data: { sourceEngine: "copilot", errorType: "InjectedError", code: 400, message: "The requested model is not supported" } }, "unclassified"],
      ["Aider-attributed", { type: "session.error", data: { sourceEngine: "aider", errorType: "NativeError", code: 400, message: "The requested model is not supported" } }, "model_not_supported_error"],
    ])("applies Aider source attribution to %s stdout errors", async (_description, error, category) => {
      const logs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", `process.stdout.write(${JSON.stringify(JSON.stringify(error))} + "\\n"); process.exit(1);`],
        attempt: 0,
        env: { ...process.env, GH_AW_ENGINE_ID: "aider" },
        log: message => logs.push(message),
      });
      expect(logs).toContain(`attempt 1: driver stderr summary: exitCode=1 category=${category} source=stdout`);
    });

    it("keeps the original order when classifying structured stdout errors", async () => {
      const logs = [];
      const earlier = { type: "session.error", data: { sourceEngine: "aider", code: 503, message: "Failed to get response from the AI model; retried 5 times. Last error: 503" } };
      const final = { type: "session.error", data: { sourceEngine: "aider", code: 400, message: "The requested model is not supported" } };
      await runProcess({
        command: process.execPath,
        args: ["-e", `process.stdout.write(${JSON.stringify(JSON.stringify(earlier) + "\n" + JSON.stringify(final) + "\n")}); process.exit(1);`],
        attempt: 0,
        env: { ...process.env, GH_AW_ENGINE_ID: "aider" },
        log: message => logs.push(message),
      });
      expect(logs).toContain("attempt 1: driver stderr summary: exitCode=1 category=model_not_supported_error source=stdout");
    });

    it("reports a failed spawn as a process startup failure", async () => {
      const logs = [];
      const result = await runProcess({
        command: `${process.execPath}-missing-driver`,
        args: [],
        attempt: 0,
        log: message => logs.push(message),
      });
      expect(result.exitCode).toBe(1);
      expect(result.hasOutput).toBe(false);
      expect(logs).toContain("attempt 1: driver stderr summary: exitCode=1 category=process_startup source=stderr");
    });

    it("preserves the process result when diagnostic classification throws", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", 'process.stderr.write("[copilot-harness] done: exitCode=999\\n"); process.exit(1)'],
        attempt: 0,
        log: message => logs.push(message),
      });
      expect(result.exitCode).toBe(1);
      expect(logs).toContain("attempt 1: driver stderr summary: exitCode=1 category=unclassified source=stderr");
    });

    it("logs spawning with logArgs instead of args when provided", async () => {
      const logs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", "process.exit(0)"],
        attempt: 0,
        log: msg => logs.push(msg),
        logArgs: ["<redacted>"],
      });
      const spawnLog = logs.find(l => l.includes("spawning"));
      expect(spawnLog).toContain("<redacted>");
      expect(spawnLog).not.toContain("-e");
    });

    it("falls back to args for logging when logArgs is not provided", async () => {
      const logs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", "process.exit(0)"],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      const spawnLog = logs.find(l => l.includes("spawning"));
      expect(spawnLog).toContain("-e");
    });

    it("uses the attempt number in log messages", async () => {
      const logs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", "process.exit(0)"],
        attempt: 2,
        log: msg => logs.push(msg),
      });
      expect(logs.some(l => l.includes("attempt 3"))).toBe(true);
    });

    it("resolves with exitCode 1 and hasOutput false when command is not found", async () => {
      const logs = [];
      const result = await runProcess({
        command: "/nonexistent-binary-xyz",
        args: [],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      expect(result.exitCode).toBe(1);
      const errorLog = logs.find(l => l.includes("failed to start process"));
      expect(errorLog).toBeTruthy();
    });

    it("collects combined stdout and stderr in output", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", 'process.stdout.write("out"); process.stderr.write("err"); process.exit(0)'],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      expect(result.output).toContain("out");
      expect(result.output).toContain("err");
    });

    it("resolves with durationMs as a non-negative number", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "process.exit(0)"],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      expect(typeof result.durationMs).toBe("number");
      expect(result.durationMs).toBeGreaterThanOrEqual(0);
    });

    it("terminates a hung process after terminal-result inactivity", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", 'process.stdout.write("done"); setInterval(() => {}, 1000);'],
        attempt: 0,
        log: msg => logs.push(msg),
        postResultWatchdog: {
          shouldArm: () => true,
          inactivityTimeoutMs: 100,
          pollIntervalMs: 25,
          termGraceMs: 200,
        },
      });
      expect(result.exitCode).not.toBe(0);
      expect(result.durationMs).toBeLessThan(5000);
      expect(logs.some(line => line.includes("post-result watchdog armed"))).toBe(true);
      expect(logs.some(line => line.includes("post-result watchdog terminating idle process"))).toBe(true);
    });

    it("sets watchdogFired=true when post-result watchdog terminates the process", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", 'process.stdout.write("done"); setInterval(() => {}, 1000);'],
        attempt: 0,
        log: msg => logs.push(msg),
        postResultWatchdog: {
          shouldArm: () => true,
          inactivityTimeoutMs: 100,
          pollIntervalMs: 25,
          termGraceMs: 200,
        },
      });
      expect(result.watchdogFired).toBe(true);
      expect(logs.some(line => line.includes("watchdogFired=true"))).toBe(true);
    });

    it("sets watchdogFired=false when the process exits normally without the watchdog firing", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "process.exit(0)"],
        attempt: 0,
        log: msg => logs.push(msg),
      });
      expect(result.watchdogFired).toBe(false);
    });

    it("sets watchdogFired=false when watchdog is configured but does not arm", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "setTimeout(() => process.exit(0), 100);"],
        attempt: 0,
        log: msg => logs.push(msg),
        postResultWatchdog: {
          shouldArm: () => false,
          inactivityTimeoutMs: 50,
          pollIntervalMs: 25,
          termGraceMs: 100,
        },
      });
      expect(result.watchdogFired).toBe(false);
    });

    it("does not terminate processes when watchdog is not armed", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "setTimeout(() => process.exit(0), 250);"],
        attempt: 0,
        log: msg => logs.push(msg),
        postResultWatchdog: {
          shouldArm: () => false,
          inactivityTimeoutMs: 50,
          pollIntervalMs: 25,
          termGraceMs: 100,
        },
      });
      expect(result.exitCode).toBe(0);
      expect(logs.some(line => line.includes("post-result watchdog terminating idle process"))).toBe(false);
    });

    it("terminates a running process when runtime guard requests it", async () => {
      const logs = [];
      const triggered = [];
      let checks = 0;
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "setInterval(() => process.stdout.write('.'), 20);"],
        attempt: 0,
        log: msg => logs.push(msg),
        runtimeGuard: {
          shouldTerminate: () => {
            checks += 1;
            if (checks < 3) return false;
            return { terminate: true, reason: "test guard tripped", event: { type: "agent.execution", data: { categories: ["test_guard"], errorCodes: [], errorTypes: [] } } };
          },
          onTriggered: decision => triggered.push(decision),
          pollIntervalMs: 25,
          termGraceMs: 200,
        },
      });
      expect(result.exitCode).not.toBe(0);
      expect(result.runtimeGuardFired).toBe(true);
      expect(result.runtimeGuardReason).toContain("test guard tripped");
      expect(result.watchdogFired).toBe(false);
      expect(triggered).toEqual([{ terminate: true, reason: "test guard tripped", event: { type: "agent.execution", data: { categories: ["test_guard"], errorCodes: [], errorTypes: [] } } }]);
      expect(logs.some(line => line.includes("runtime guard requested termination"))).toBe(true);
    });

    it("escalates to SIGKILL after the grace period even when the poll interval is longer", async () => {
      const logs = [];
      const started = Date.now();
      let ready = false;
      const result = await runProcess({
        command: process.execPath,
        // Ignores SIGTERM, so only SIGKILL can stop it.
        args: ["-e", "process.on('SIGTERM', () => {}); process.stdout.write('ready\\n'); setInterval(() => {}, 50);"],
        attempt: 0,
        log: msg => logs.push(msg),
        onStdoutLine: () => {
          ready = true;
        },
        runtimeGuard: {
          shouldTerminate: () => ({ terminate: ready, reason: "kill escalation test" }),
          pollIntervalMs: 1000,
          // Grace period is far shorter than the poll interval below would allow.
          termGraceMs: 150,
        },
      });
      const elapsed = Date.now() - started;
      expect(result.runtimeGuardFired).toBe(true);
      expect(result.exitCode).not.toBe(0);
      expect(logs.some(line => line.includes("runtime guard forcing process exit after 150ms grace (SIGKILL)"))).toBe(true);
      // Without the dedicated escalation timer this would take multiple poll cycles.
      expect(elapsed).toBeLessThan(5000);
    });

    it("supports an asynchronous shouldTerminate without overlapping polls", async () => {
      const logs = [];
      let inFlight = 0;
      let maxInFlight = 0;
      let checks = 0;
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "setInterval(() => process.stdout.write('.'), 20);"],
        attempt: 0,
        log: msg => logs.push(msg),
        runtimeGuard: {
          shouldTerminate: async () => {
            inFlight += 1;
            maxInFlight = Math.max(maxInFlight, inFlight);
            await new Promise(resolve => setTimeout(resolve, 60));
            inFlight -= 1;
            checks += 1;
            return checks < 2 ? false : { terminate: true, reason: "async guard tripped" };
          },
          pollIntervalMs: 25,
          termGraceMs: 200,
        },
      });
      expect(maxInFlight).toBe(1);
      expect(result.runtimeGuardFired).toBe(true);
      expect(result.runtimeGuardReason).toContain("async guard tripped");
      expect(result.watchdogFired).toBe(false);
    });

    it("does not let runtimeGuard overwrite an already-fired post-result watchdog during shutdown grace", async () => {
      let watchdogArmed = false;
      let watchdogTerminated = false;
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", `process.on("SIGTERM", () => setTimeout(() => process.exit(1), 200)); console.log("ready"); setInterval(() => {}, 1000);`],
        attempt: 0,
        log: message => {
          if (message.includes("post-result watchdog terminating idle process")) watchdogTerminated = true;
        },
        onStdoutLine: () => {
          watchdogArmed = true;
        },
        postResultWatchdog: { shouldArm: () => watchdogArmed, inactivityTimeoutMs: 40, pollIntervalMs: 20, termGraceMs: 500 },
        runtimeGuard: { shouldTerminate: () => watchdogTerminated, pollIntervalMs: 20, termGraceMs: 500 },
      });
      expect(watchdogTerminated).toBe(true);
      expect(result.watchdogFired).toBe(true);
      expect(result.runtimeGuardFired).toBe(false);
    });

    it("does not enable watchdog when inactivityTimeoutMs is missing or invalid", async () => {
      const logs = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", "setTimeout(() => process.exit(0), 100);"],
        attempt: 0,
        log: msg => logs.push(msg),
        postResultWatchdog: {
          shouldArm: () => true,
          // intentionally missing inactivityTimeoutMs
        },
      });
      expect(result.exitCode).toBe(0);
      expect(logs.some(line => line.includes("post-result watchdog armed"))).toBe(false);
    });

    it("truncates logArgs to 200 chars in spawn log", async () => {
      const logs = [];
      const longArg = "x".repeat(300);
      await runProcess({
        command: process.execPath,
        args: ["-e", "process.exit(0)"],
        attempt: 0,
        log: msg => logs.push(msg),
        logArgs: [longArg],
      });
      const spawnLog = logs.find(l => l.includes("spawning"));
      // logArgs is a single arg made entirely of 'x' characters.  After truncation to 200
      // chars the spawn log line must end with at most 200 consecutive x's.
      const trailingXs = spawnLog?.match(/x+$/)?.[0] ?? "";
      expect(trailingXs.length).toBeLessThanOrEqual(200);
    });

    it("spawns the child process in GITHUB_WORKSPACE when set", async () => {
      const os = require("os");
      const origWorkspace = process.env.GITHUB_WORKSPACE;
      const tmpDir = os.tmpdir();
      try {
        process.env.GITHUB_WORKSPACE = tmpDir;
        const logs = [];
        const result = await runProcess({
          command: process.execPath,
          args: ["-e", "process.stdout.write(process.cwd()); process.exit(0)"],
          attempt: 0,
          log: msg => logs.push(msg),
        });
        // The child process cwd should match GITHUB_WORKSPACE (resolve symlinks for comparison)
        const { realpathSync } = require("fs");
        expect(realpathSync(result.output.trim())).toBe(realpathSync(tmpDir));
      } finally {
        if (origWorkspace === undefined) {
          delete process.env.GITHUB_WORKSPACE;
        } else {
          process.env.GITHUB_WORKSPACE = origWorkspace;
        }
      }
    });

    it("GH_AW_ENGINE_CWD takes precedence over GITHUB_WORKSPACE as spawn cwd", async () => {
      const os = require("os");
      const origWorkspace = process.env.GITHUB_WORKSPACE;
      const origEngineCwd = process.env.GH_AW_ENGINE_CWD;
      const tmpDir = os.tmpdir();
      try {
        process.env.GITHUB_WORKSPACE = "/should-not-be-used";
        process.env.GH_AW_ENGINE_CWD = tmpDir;
        const logs = [];
        const result = await runProcess({
          command: process.execPath,
          args: ["-e", "process.stdout.write(process.cwd()); process.exit(0)"],
          attempt: 0,
          log: msg => logs.push(msg),
        });
        const { realpathSync } = require("fs");
        expect(realpathSync(result.output.trim())).toBe(realpathSync(tmpDir));
      } finally {
        if (origWorkspace === undefined) {
          delete process.env.GITHUB_WORKSPACE;
        } else {
          process.env.GITHUB_WORKSPACE = origWorkspace;
        }
        if (origEngineCwd === undefined) {
          delete process.env.GH_AW_ENGINE_CWD;
        } else {
          process.env.GH_AW_ENGINE_CWD = origEngineCwd;
        }
      }
    });

    describe("copilot sdk env helpers", () => {
      it("detects copilot sdk mode from COPILOT_SDK_URI", () => {
        expect(isCopilotSDKEnabled({ COPILOT_SDK_URI: "http://127.0.0.1:3000" })).toBe(true);
        expect(isCopilotSDKEnabled({})).toBe(false);
      });

      it("returns empty env when sdk mode is disabled", () => {
        expect(buildCopilotSDKEnv({})).toEqual({});
      });

      it("forwards COPILOT_SDK_URI in sdk mode", () => {
        expect(buildCopilotSDKEnv({ COPILOT_SDK_URI: "http://127.0.0.1:3000" })).toEqual({
          COPILOT_SDK_URI: "http://127.0.0.1:3000",
          COPILOT_SDK_LOG_LEVEL: "all",
        });
      });

      it("derives COPILOT_SDK_SEND_TIMEOUT_MS from GH_AW_TIMEOUT_MINUTES", () => {
        expect(
          buildCopilotSDKEnv({
            COPILOT_SDK_URI: "http://127.0.0.1:3000",
            GH_AW_TIMEOUT_MINUTES: "60",
          })
        ).toEqual({
          COPILOT_SDK_URI: "http://127.0.0.1:3000",
          COPILOT_SDK_LOG_LEVEL: "all",
          COPILOT_SDK_SEND_TIMEOUT_MS: "3570000",
        });
      });

      it("respects an explicit COPILOT_SDK_SEND_TIMEOUT_MS override", () => {
        expect(
          buildCopilotSDKEnv({
            COPILOT_SDK_URI: "http://127.0.0.1:3000",
            GH_AW_TIMEOUT_MINUTES: "60",
            COPILOT_SDK_SEND_TIMEOUT_MS: "1234",
          })
        ).toEqual({
          COPILOT_SDK_URI: "http://127.0.0.1:3000",
          COPILOT_SDK_LOG_LEVEL: "all",
          COPILOT_SDK_SEND_TIMEOUT_MS: "1234",
        });
      });

      it("ignores invalid GH_AW_TIMEOUT_MINUTES values", () => {
        expect(
          buildCopilotSDKEnv({
            COPILOT_SDK_URI: "http://127.0.0.1:3000",
            GH_AW_TIMEOUT_MINUTES: "not-a-number",
          })
        ).toEqual({
          COPILOT_SDK_URI: "http://127.0.0.1:3000",
          COPILOT_SDK_LOG_LEVEL: "all",
        });
      });

      it("respects an explicit COPILOT_SDK_LOG_LEVEL override", () => {
        expect(
          buildCopilotSDKEnv({
            COPILOT_SDK_URI: "http://127.0.0.1:3000",
            COPILOT_SDK_LOG_LEVEL: "error",
          })
        ).toEqual({
          COPILOT_SDK_URI: "http://127.0.0.1:3000",
          COPILOT_SDK_LOG_LEVEL: "error",
        });
      });
    });
  });
  describe("resolveStallWarningIntervalMs", () => {
    it("defaults when the env var is unset or blank", () => {
      expect(resolveStallWarningIntervalMs({})).toBe(DEFAULT_STALL_WARNING_INTERVAL_MS);
      expect(resolveStallWarningIntervalMs({ GH_AW_HARNESS_STALL_WARNING_MS: "  " })).toBe(DEFAULT_STALL_WARNING_INTERVAL_MS);
    });

    it("defaults when the env var is not a number", () => {
      expect(resolveStallWarningIntervalMs({ GH_AW_HARNESS_STALL_WARNING_MS: "soon" })).toBe(DEFAULT_STALL_WARNING_INTERVAL_MS);
    });

    it("disables stall warnings when explicitly set to zero or negative", () => {
      expect(resolveStallWarningIntervalMs({ GH_AW_HARNESS_STALL_WARNING_MS: "0" })).toBe(0);
      expect(resolveStallWarningIntervalMs({ GH_AW_HARNESS_STALL_WARNING_MS: "-1" })).toBe(0);
    });

    it("clamps configured values to the supported range", () => {
      expect(resolveStallWarningIntervalMs({ GH_AW_HARNESS_STALL_WARNING_MS: "10" })).toBe(MIN_STALL_WARNING_INTERVAL_MS);
      expect(resolveStallWarningIntervalMs({ GH_AW_HARNESS_STALL_WARNING_MS: String(MAX_STALL_WARNING_INTERVAL_MS * 2) })).toBe(MAX_STALL_WARNING_INTERVAL_MS);
      expect(resolveStallWarningIntervalMs({ GH_AW_HARNESS_STALL_WARNING_MS: "60000" })).toBe(60000);
    });
  });

  describe("formatStepTimeoutBudget", () => {
    it("returns an empty string when the step timeout is unknown or invalid", () => {
      expect(formatStepTimeoutBudget(Date.now(), {})).toBe("");
      expect(formatStepTimeoutBudget(Date.now(), { GH_AW_TIMEOUT_MINUTES: "0" })).toBe("");
      expect(formatStepTimeoutBudget(Date.now(), { GH_AW_TIMEOUT_MINUTES: "nope" })).toBe("");
    });

    it("reports the remaining step budget when the timeout is known", () => {
      const fragment = formatStepTimeoutBudget(Date.now(), { GH_AW_TIMEOUT_MINUTES: "10" });
      expect(fragment).toContain("timeout-minutes=10");
      expect(fragment).toContain("GitHub Actions will cancel this step in about");
    });

    it("reports an exhausted budget when the step timeout has elapsed", () => {
      const fragment = formatStepTimeoutBudget(Date.now() - 20 * 60 * 1000, { GH_AW_TIMEOUT_MINUTES: "10" });
      expect(fragment).toContain("has been reached");
    });
  });

  describe("runProcess stall watchdog", () => {
    it("logs a stall warning when the process produces no output", async () => {
      const logs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", "setTimeout(() => process.exit(0), 400);"],
        attempt: 0,
        log: msg => logs.push(msg),
        stallWarningIntervalMs: 100,
      });
      const stallLogs = logs.filter(line => line.includes("stall watchdog: no output"));
      expect(stallLogs.length).toBeGreaterThan(0);
      expect(stallLogs[0]).toContain("the step may be hung");
      expect(logs.some(line => line.includes("stallWarnings="))).toBe(true);
    });

    it("logs a recovery line when output resumes after a stall", async () => {
      const logs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", 'setTimeout(() => { process.stdout.write("late"); process.exit(0); }, 300);'],
        attempt: 0,
        log: msg => logs.push(msg),
        stallWarningIntervalMs: 100,
      });
      expect(logs.some(line => line.includes("stall watchdog: output resumed after"))).toBe(true);
    });

    it("does not log stall warnings when the process keeps producing output", async () => {
      const logs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", 'const t = setInterval(() => process.stdout.write("."), 25); setTimeout(() => { clearInterval(t); process.exit(0); }, 400);'],
        attempt: 0,
        log: msg => logs.push(msg),
        stallWarningIntervalMs: 200,
      });
      expect(logs.some(line => line.includes("stall watchdog: no output"))).toBe(false);
    });

    it("does not log stall warnings when the interval is disabled", async () => {
      const logs = [];
      await runProcess({
        command: process.execPath,
        args: ["-e", "setTimeout(() => process.exit(0), 300);"],
        attempt: 0,
        log: msg => logs.push(msg),
        stallWarningIntervalMs: 0,
      });
      expect(logs.some(line => line.includes("stall watchdog"))).toBe(false);
    });
  });
});
