// Host-side only. The sandbox sees this directory through the read-only
// runner-temp mount, including on ARC where the runner's own Node is not visible.
const fs = require("node:fs");
const path = require("node:path");
const { engines } = require("./threat_engines.cjs");

const engine = process.argv[2];
const bundled = Object.hasOwn(engines, engine);
if (!/^[a-zA-Z0-9_-]+$/.test(engine) || (!bundled && !process.argv[3])) throw new Error("Unsupported detection engine");
const argv = bundled ? [engine] : JSON.parse(Buffer.from(process.argv[3], "base64").toString("utf8"));
const configFiles = !bundled && process.argv[4] ? JSON.parse(Buffer.from(process.argv[4], "base64").toString("utf8")) : [];
if (!Array.isArray(argv) || !argv[0] || !argv.every(arg => typeof arg === "string")) throw new Error("Invalid detection harness argv");
if (!process.env.RUNNER_TEMP) throw new Error("RUNNER_TEMP must be set");
const root = path.join(process.env.RUNNER_TEMP, "gh-aw");
const runtime = path.join(root, "threat-detection-runtime");
fs.rmSync(runtime, { recursive: true, force: true });
fs.mkdirSync(runtime);
const command = path.join(runtime, "node");
fs.copyFileSync(process.execPath, command);
fs.chmodSync(command, 0o755);
if (engine === "agy") argv[0] = require("./agy_install.cjs").installAgy("agy", process.env.GH_AW_ENGINE_VERSION, runtime);
const adapter = engines[engine];
const launch = {
  command,
  args: [path.join(root, "actions", adapter?.harness || `${engine}_harness.cjs`), ...(engine === "pi" ? [] : argv)],
  convention: bundled ? engine : "imported",
  configFiles,
  ...(engine === "codex" && process.argv.includes("--awf-codex-sandbox") && { awfCodexSandbox: true }),
  streamTranscript: process.argv.at(-1) === "--stream-transcript",
  model: process.env[`GH_AW_MODEL_DETECTION_${engine.toUpperCase().replace(/-/g, "_")}`]?.trim() || (adapter?.modelEnv && process.env[adapter.modelEnv]),
};
fs.writeFileSync(path.join(runtime, "launch.json"), JSON.stringify(launch), { flag: "wx" });
