const fs = require("fs");
const path = require("path");
const { runCustomGraders, validateOperationalValueMetrics } = require("./custom_graders_runtime.cjs");
const { inspectSessionCheckpoint } = require("./session_artifact.cjs");

/** @param {{sessionPath?: string, outputDirectory?: string}} [options] */
async function main(options = {}) {
  const { iterateJsonlEvents } = require("./jsonl_helpers.cjs");
  const { readGraderManifestEnvironment } = require("./grader_artifacts.cjs");
  const session = [];
  const content = fs.readFileSync(options.sessionPath ?? "/tmp/gh-aw/usage/aw_session.jsonl");
  const integrity = inspectSessionCheckpoint(content);
  if (integrity.status === "invalid") throw new Error(`invalid unified session for custom graders: ${integrity.reason}`);
  for (const entry of iterateJsonlEvents(content.toString("utf8"))) {
    if (entry.type === "json") session.push(entry.value);
    else if (entry.reason !== "blank") throw new Error("invalid unified session for custom graders");
  }
  const { manifest, output } = runCustomGraders(session, readGraderManifestEnvironment("GH_AW_CUSTOM_GRADER_MANIFEST").graders);
  const directory = options.outputDirectory ?? "/tmp/gh-aw/custom-graders";
  fs.mkdirSync(directory, { recursive: true });
  fs.writeFileSync(path.join(directory, "grader_manifest.json"), JSON.stringify(manifest, null, 2), { mode: 0o600 });
  fs.writeFileSync(path.join(directory, "grader_results.json"), JSON.stringify(output, null, 2), { mode: 0o600 });
  for (const result of output.results) {
    if (result.source !== "builtin" && result.error) global.core.warning(`Custom grader ${result.id}: ${result.error}`);
  }
  if (output.results.some(result => result.source !== "builtin" && result.status === "error")) global.core.setFailed("One or more custom graders failed");
}

module.exports = { runCustomGraders, validateOperationalValueMetrics, main };
