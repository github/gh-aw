// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("fs");
const path = require("path");
const { execFileSync } = require("child_process");
const [scripts, root, status, model] = process.argv.slice(1);
global.core = { warning() {}, info() {} };
const { recordCopilotModelSelection, persistCopilotModelSelection } = require(path.join(scripts, "copilot_model_selection.cjs"));
const { persistAgentAwInfoCopy } = require(path.join(scripts, "parse_token_usage.cjs"));
const { writeUnifiedSession } = require(path.join(scripts, "unified_session.cjs"));
const runner = path.join(root, "runner");
const conclusion = path.join(root, "conclusion");
fs.mkdirSync(runner, { recursive: true });
const configured = "gemini-3.8-flash?effort=high";
const activation = { engine_id: "copilot", model: configured };
fs.writeFileSync(path.join(runner, "aw_info.json"), JSON.stringify(activation));
recordCopilotModelSelection({ status, configured_model: configured, resolved_model: "gemini-3.8-flash", effective_model: model }, { GH_AW_TMP_DIR: runner });
persistCopilotModelSelection({ GH_AW_TMP_DIR: runner });
persistAgentAwInfoCopy(runner);
// Upload/download only the runner-controlled metadata path; activation retains
// the configured snapshot and an agent file must not establish attribution.
fs.mkdirSync(path.join(conclusion, "runtime"), { recursive: true });
fs.mkdirSync(path.join(conclusion, "agent"), { recursive: true });
fs.copyFileSync(path.join(runner, "runtime/aw_info.json"), path.join(conclusion, "runtime/aw_info.json"));
fs.writeFileSync(path.join(conclusion, "aw_info.json"), JSON.stringify(activation));
fs.writeFileSync(path.join(conclusion, "agent/aw_info.json"), JSON.stringify({ model: "forged-model", model_selection: { status: "observed", effective_model: "forged-model" } }));
const collectScript = fs.readFileSync(path.join(scripts, "../sh/collect_usage_artifact_files.sh"), "utf8").replaceAll("/tmp/gh-aw", conclusion);
execFileSync("bash", ["-c", collectScript], { stdio: "pipe" });
const collected = JSON.parse(fs.readFileSync(path.join(conclusion, "usage/aw_info.json"), "utf8"));
if (collected.model !== model || collected.model_selection.status !== status) throw new Error("runtime attribution lost during artifact collection");
writeUnifiedSession({ rootDir: conclusion, engine: "copilot", warn() {} });
