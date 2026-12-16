const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { execFileSync, spawnSync } = require("node:child_process");

const [mode, configPath] = process.argv.slice(2);
const config = JSON.parse(fs.readFileSync(configPath, "utf8"));

if (mode === "child") {
  const trajectory = process.env.GH_AW_LANGGRAPH_TRAJECTORY;
  assert.equal(trajectory, path.join(process.cwd(), "langgraph.traj.json"));
  assert.notEqual(trajectory, config.evidence);
  assert.equal(fs.readFileSync(config.evidence, "utf8"), "main-agent evidence");
  if (config.driver) {
    const result = spawnSync(config.driver.command, config.driver.args, { stdio: "inherit" });
    if (result.error) throw result.error;
    assert.equal(result.status, 0, "real LangGraph driver must complete");
  } else {
    // Offline executable stand-in: exercise writable diagnostics and the real reporting shim.
    fs.writeFileSync(trajectory, JSON.stringify({ exit_status: "Completed" }), { mode: 0o600 });
    execFileSync("threat_detection_result", ["--prompt-injection=false", "--secret-leak=false", "--malicious-patch=false"]);
  }
  fs.writeFileSync(
    config.capture,
    JSON.stringify({
      trajectory,
      contents: JSON.parse(fs.readFileSync(trajectory, "utf8")),
      reflect: JSON.parse(fs.readFileSync(path.join(process.cwd(), "awf-reflect.json"), "utf8")),
      mode: fs.statSync(trajectory).mode & 0o777,
    })
  );
} else {
  const { runHarness } = require("../../../../actions/setup/js/threat_harness.cjs");
  const { readSink } = require("../../../../actions/setup/js/threat_report_result.cjs");
  const eligibility = { prompt_injection: true, secret_leak: true, malicious_patch: true };
  runHarness({
    launch: {
      convention: "imported",
      streamTranscript: true,
      command: process.execPath,
      args: [config.harness, process.execPath, __filename, "child", configPath],
    },
    prompt: "Inspect the main-agent evidence and submit a structured verdict.",
    artifactsDir: path.dirname(config.evidence),
    sink: config.sink,
    eligibility,
    maxTurns: 6,
    timeoutMs: 30000,
  })
    .then(result => {
      assert.equal(result.error, null);
      assert.equal(result.exitCode, 0);
      assert.deepEqual(readSink(config.sink, eligibility), {
        prompt_injection: false,
        secret_leak: false,
        malicious_patch: false,
        reasons: [],
        warnings: [],
      });
      const capture = JSON.parse(fs.readFileSync(config.capture, "utf8"));
      assert.equal(fs.existsSync(path.dirname(capture.trajectory)), false, "attempt scratch must be cleaned up");
    })
    .catch(error => {
      console.error(error);
      process.exitCode = 1;
    });
}
