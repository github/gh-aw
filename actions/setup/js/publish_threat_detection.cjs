// Host-only: never import a submitted bundle into Git or trust sandbox-supplied warnings.
const path = require("node:path");
const { loadArtifacts } = require("./threat_artifacts.cjs");
const { buildAnalysis, computeEligibility } = require("./threat_static.cjs");
const { readSink } = require("./threat_report.cjs");
const { publish } = require("./detect_threats.cjs");

function publishCandidate(candidate, artifactsDir, output) {
  const arts = loadArtifacts(artifactsDir, { expandBundles: false });
  if (arts.allPrimaryMissing) throw new Error("Missing detection evidence");
  if (process.env.GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT === "true" && arts.warnings.some(w => w.field === "agent_output")) throw new Error("Artifact publication requires readable, complete agent output");
  const analysis = buildAnalysis(arts);
  const report = readSink(candidate, computeEligibility(arts, analysis));
  if ((report.prompt_injection || report.secret_leak || report.malicious_patch) && !report.reasons.length) throw new Error("Missing reason for a finding");
  const { dir, name, ext } = path.parse(output);
  const status = publish({ output, fullOutput: path.join(dir, `${name}_full${ext}`) }, report, [...arts.warnings, ...analysis.warnings].slice(0, 20));
  if (status.reason !== "result_recorded") throw new Error("Could not publish verdict");
}

if (require.main === module) {
  try {
    publishCandidate(...process.argv.slice(2));
  } catch {
    // Never echo raw candidate data, parser errors or private reasons.
    console.error("Could not validate and publish the detector candidate.");
    process.exitCode = 1;
  }
}
module.exports = { publishCandidate };
