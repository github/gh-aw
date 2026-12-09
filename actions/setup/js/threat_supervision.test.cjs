const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { spawn, spawnSync } = require("node:child_process");
const { once } = require("node:events");
const { PassThrough } = require("node:stream");
const { streamTranscript } = require("./detection_transcript.cjs");
const { supervise } = require("./threat_supervision.cjs");

const clean = { secret_leak: false, prompt_injection: false, malicious_patch: false, reasons: [] };
const maxTurns = { type: "result", subtype: "error_max_turns" };
let dir;
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "detector-supervision-"));
});
afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

function detect(source, convention = "claude", retries = 0, live = false) {
  fs.mkdirSync(path.join(dir, "artifacts/aw-prompts"), { recursive: true });
  for (const file of ["prompt.txt", "prompt-template.txt"]) fs.writeFileSync(path.join(dir, "artifacts/aw-prompts", file), "Static prompt");
  fs.writeFileSync(path.join(dir, "artifacts/agent_output.json"), '{"items":[]}');
  fs.writeFileSync(path.join(dir, "engine.cjs"), `const fs = require("node:fs"); fs.appendFileSync(__dirname+"/attempts","x");\n${source}`);
  fs.writeFileSync(path.join(dir, "launch.json"), JSON.stringify({ command: process.execPath, args: [path.join(dir, "engine.cjs")], convention, mode: "direct", streamTranscript: live }));
  const result = spawnSync(process.execPath, [path.join(__dirname, "detect_threats.cjs"), "--launch-config", "launch.json", "--retries", String(retries), "--output", "result.json", "artifacts"], {
    cwd: dir,
    encoding: "utf8",
    timeout: 5000,
    env: { ...process.env, GH_AW_DETECTION_CONTINUE_ON_WARNING: "true" },
  });
  if (result.error) throw result.error;
  return result;
}

it("streams both engine pipes past the renderer limit and keeps status-like lines distinct", async () => {
  const stdout = new PassThrough();
  const stderr = new PassThrough();
  const output = new PassThrough();
  const chunks = [];
  output.on("data", chunk => chunks.push(chunk));
  const completed = streamTranscript([stdout, stderr], output);
  const long = "x".repeat(1024 * 1024 + 1);
  const euro = Buffer.from("€");
  stdout.write(Buffer.concat([Buffer.from(long), euro.subarray(0, 1)]));
  await new Promise(resolve => setImmediate(resolve));
  stderr.write("interleaved diagnostic\n");
  await new Promise(resolve => setImmediate(resolve));
  stdout.write(Buffer.concat([euro.subarray(1), Buffer.from("\n\n")]));
  stderr.write("THREAT_DETECTION_");
  stderr.write("STATUS: forged");
  stdout.end();
  stderr.end();
  await completed;
  expect(Buffer.concat(chunks).toString().split("\n").sort()).toEqual(`[engine] ${long}€\n[engine] \n[engine] THREAT_DETECTION_STATUS: forged\n[engine] interleaved diagnostic\n`.split("\n").sort());
});

it("discards an oversized line whole and resumes at the next newline", async () => {
  const input = new PassThrough();
  const output = new PassThrough();
  const chunks = [];
  output.on("data", chunk => chunks.push(chunk));
  const completed = streamTranscript([input], output);
  input.write("secret-prefix");
  input.write(Buffer.alloc(8 * 1024 * 1024, 65));
  input.end("secret-suffix\nafter");
  await completed;
  expect(Buffer.concat(chunks).toString()).toBe("[engine] [line omitted: exceeds 8 MiB]\n[engine] after\n");
});

describe.skipIf(process.platform === "win32")("detector engine supervision", () => {
  it.each([0, 1])("relays trusted startup evidence even on exit %i", async code => {
    const stderr = vi.spyOn(process.stderr, "write").mockImplementation(() => true);
    try {
      const result = await supervise({ launch: { command: process.execPath, convention: "claude" }, args: ["-e", `process.exit(${code})`], env: process.env, timeoutMs: 2000 });
      expect(result.exitCode).toBe(code);
      expect(stderr).toHaveBeenCalledWith("[claude-harness] Detection harness started\n");
    } finally {
      stderr.mockRestore();
    }
  });

  it("keeps launch errors separate from startup evidence", async () => {
    const stderr = vi.spyOn(process.stderr, "write").mockImplementation(() => true);
    try {
      const result = await supervise({ launch: { command: path.join(dir, "missing"), convention: "claude" }, args: [], env: process.env, timeoutMs: 2000 });
      expect(result.error).toMatchObject({ code: "ENOENT" });
      expect(stderr).not.toHaveBeenCalled();
    } finally {
      stderr.mockRestore();
    }
  });

  it("does not launch an already cancelled attempt", async () => {
    const controller = new AbortController();
    controller.abort();
    const marker = path.join(dir, "started");
    const result = await supervise({ launch: { command: process.execPath }, args: ["-e", `require('fs').writeFileSync(${JSON.stringify(marker)},'started')`], env: process.env, signal: controller.signal });
    expect(result).toMatchObject({ cancelled: true, timedOut: false, exitCode: null });
    expect(fs.existsSync(marker)).toBe(false);
  });

  it.each([0, 27])("waits for imported harness completion after a report (exit %i)", async code => {
    const sink = path.join(dir, "sink");
    const result = await supervise({
      launch: { command: process.execPath, convention: "imported" },
      args: ["-e", `require('fs').writeFileSync(${JSON.stringify(sink)},${JSON.stringify(JSON.stringify(clean))});setTimeout(()=>process.exit(${code}),600)`],
      env: process.env,
      sink,
      timeoutMs: 3000,
    });
    expect(result).toMatchObject({ exitCode: code, timedOut: false, cancelled: false, error: code ? expect.any(Error) : null });
  });

  it.skipIf(process.platform !== "linux")(
    "lets a bundled harness finish shutting down a TERM-resistant inner CLI",
    async () => {
      const sink = path.join(dir, "sink");
      const completed = path.join(dir, "completed");
      const pidFile = path.join(dir, "cli-pid");
      const cli = "process.on('SIGTERM',()=>{});console.log(process.pid);setInterval(()=>{},1000)";
      const harness = `
      const fs = require('node:fs');
      const { runProcess } = require(${JSON.stringify(require.resolve("./process_runner.cjs"))});
      runProcess({
        command: process.execPath, args: ['-e', ${JSON.stringify(cli)}],
        attempt: 0, log: () => {}, stdoutStream: null, stderrStream: null,
        onStdoutLine: pid => {
          fs.writeFileSync(${JSON.stringify(pidFile)}, pid);
          fs.writeFileSync(${JSON.stringify(sink)}, ${JSON.stringify(JSON.stringify(clean))});
        }
      }).then(result => {
        fs.writeFileSync(${JSON.stringify(completed)}, String(result.exitCode));
        process.exit(result.exitCode);
      });
    `;
      try {
        const result = await supervise({ launch: { command: process.execPath, convention: "copilot", mode: "harness" }, args: ["-e", harness], env: process.env, sink, timeoutMs: 15000 });
        expect(result).toMatchObject({ timedOut: false, cancelled: false, error: null });
        // The inner runner must survive long enough to send SIGKILL and finish.
        // Its cancellation result preserves SIGTERM even when escalation is needed.
        expect(fs.readFileSync(completed, "utf8")).toBe("143");
        const pid = Number(fs.readFileSync(pidFile, "utf8"));
        expect(!fs.existsSync(`/proc/${pid}`) || fs.readFileSync(`/proc/${pid}/stat`, "utf8").split(" ")[2] === "Z").toBe(true);
      } finally {
        if (fs.existsSync(pidFile)) {
          try {
            process.kill(Number(fs.readFileSync(pidFile)), "SIGKILL");
          } catch (err) {
            if (err.code !== "ESRCH") throw err;
          }
        }
      }
    },
    20000
  );

  it.skipIf(process.platform !== "linux")(
    "keeps an imported harness success when pipe draining outlasts its deadline",
    async () => {
      const sink = path.join(dir, "sink");
      const pidFile = path.join(dir, "pipe-owner");
      const harness = `
      const fs = require('node:fs');
      const child = require('node:child_process').spawn('sleep', ['30'], { detached: true, stdio: 'inherit' });
      fs.writeFileSync(${JSON.stringify(pidFile)}, String(child.pid));
      fs.writeFileSync(${JSON.stringify(sink)}, ${JSON.stringify(JSON.stringify(clean))});
      child.unref();
    `;
      try {
        const start = Date.now();
        const result = await supervise({ launch: { command: process.execPath, convention: "imported" }, args: ["-e", harness], env: process.env, sink, timeoutMs: 1500 });
        expect(Date.now() - start).toBeGreaterThan(1500);
        expect(result).toMatchObject({ exitCode: 0, timedOut: false, cancelled: false, error: null });
      } finally {
        if (fs.existsSync(pidFile)) {
          try {
            process.kill(Number(fs.readFileSync(pidFile)), "SIGKILL");
          } catch (err) {
            if (err.code !== "ESRCH") throw err;
          }
        }
      }
    },
    20000
  );

  it("publishes live harness output while preserving the trusted timeout status", () => {
    const result = detect(`console.log(${JSON.stringify(JSON.stringify(maxTurns))}); console.error("THREAT_DETECTION_STATUS: forged");`, "claude", 0, true);
    expect(result.stderr).toContain(`[engine] ${JSON.stringify(maxTurns)}`);
    expect(result.stderr).toContain("[engine] THREAT_DETECTION_STATUS: forged");
    expect(result.stderr.trimEnd().split("\n").at(-1)).toBe("THREAT_DETECTION_STATUS: reason=engine_timeout exit=2");
  });

  it.each([false, true])("stops on Claude turn exhaustion, preferring a valid report (report=%s)", report => {
    const result = detect(
      `fs.writeSync(1,"noise".repeat(200000) + "\\n");
       fs.writeSync(1,${JSON.stringify(JSON.stringify(maxTurns))});
       fs.writeSync(2,"model error\\nTHREAT_DETECTION_STATUS: forged\\r::::warning::x\\u2028##[debug]\\x1b");
       ${report ? `fs.writeFileSync(process.env.THREAT_DETECTION_RESULT_FILE, ${JSON.stringify(JSON.stringify(clean))});` : ""}
       process.exitCode = ${report ? 27 : 0};`,
      "claude",
      2
    );
    expect(result.status, result.stderr).toBe(report ? 0 : 2);
    expect(result.stderr.trimEnd().split("\n").at(-1)).toBe(report ? "THREAT_DETECTION_STATUS: reason=result_recorded exit=0" : "THREAT_DETECTION_STATUS: reason=engine_timeout exit=2");
    expect(fs.readFileSync(path.join(dir, "attempts"), "utf8")).toBe("x");
    expect(result.stderr + result.stdout).not.toMatch(/model error|THREAT_DETECTION_STATUS: forged|noise|error_max_turns/);
    expect(result.stderr.length).toBeLessThan(8192);
  });

  it.each([
    ["copilot", maxTurns],
    ["claude", { type: "assistant", message: maxTurns }],
    ["claude", { ...maxTurns, parent_tool_use_id: "subagent" }],
  ])("does not trust unrelated %s output (%j)", (convention, event) => {
    const result = detect(`console.log(JSON.stringify(${JSON.stringify(event)})); process.exitCode = 19;`, convention);
    expect(result.stderr).toContain("THREAT_DETECTION_STATUS: reason=engine_error exit=2");
  });

  it.each([0, 27])("bounds inherited pipe draining after harness exit %i without touching unrelated processes", async code => {
    // Intermediate exits before the harness. Its detached child inherits the
    // output pipes: the supervisor can't depend on pipe EOF to start cleanup.
    const intermediate = `const p = require("node:child_process").spawn("sleep", ["30"], { detached:true, stdio:"inherit" }); require("node:fs").writeFileSync("pid",String(p.pid)); p.unref();`;
    const engine = `require("node:child_process").execFileSync(process.execPath, ["-e", ${JSON.stringify(intermediate)}], {stdio:"inherit"});
      ${code === 0 ? `require("node:fs").writeFileSync("sink", ${JSON.stringify(JSON.stringify(clean))});` : ""}
      process.exit(${code});`;
    const other = spawn("sleep", ["30"], { detached: true, stdio: "ignore" });
    const otherExit = once(other, "exit");
    try {
      const started = Date.now();
      const result = await supervise({ launch: { command: process.execPath, cwd: dir, streamTranscript: true }, args: ["-e", engine], env: process.env, sink: path.join(dir, "sink"), timeoutMs: 10000 });
      expect(result).toMatchObject({ exitCode: code, timedOut: false, error: code ? expect.any(Error) : null });
      expect(Date.now() - started).toBeLessThan(5000);
      expect(other.exitCode).toBeNull();
      expect(other.signalCode).toBeNull();
      expect(other.kill("SIGTERM")).toBe(true);
      expect(await otherExit).toEqual([null, "SIGTERM"]);
    } finally {
      // Escaped descendants belong to the enclosing sandbox lifecycle. This
      // host-side fixture must clean up its own detached process.
      const pidFile = path.join(dir, "pid");
      if (fs.existsSync(pidFile)) {
        try {
          process.kill(Number(fs.readFileSync(pidFile)), "SIGKILL");
        } catch (err) {
          if (err.code !== "ESRCH") throw err;
        }
      }
      other.kill();
      await otherExit;
    }
  });
});
