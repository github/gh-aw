// The runner validates the exact pair that survived artifact redaction before upload.
const fs = require("node:fs");
const path = require("node:path");
const { isDeepStrictEqual } = require("node:util");
const { parseStrictJSON } = require("./work_queue_codec.cjs");
const { CATEGORIES, readBoundedJSON, validateReport, publishableResult } = require("./threat_report_result.cjs");

// Only these fixed diagnostics may be printed. Raw parser and filesystem errors can
// include content or paths from the input.
class InvalidPair extends Error {}

function validateResults(directory, executionOutcome) {
  const dir = fs.lstatSync(directory, { throwIfNoEntry: false });
  if (dir && !dir.isDirectory()) throw new InvalidPair("Invalid report directory");
  // Findings may also produce a nonzero engine exit. Inspect both entries, including
  // dangling symlinks, before treating a failed execution as having no verdict.
  if (["failure", "skipped", "cancelled"].includes(executionOutcome)) {
    const reports = ["detection_result.json", "detection_result_full.json"];
    if (reports.every(name => !fs.lstatSync(path.join(directory, name), { throwIfNoEntry: false }))) return false;
  }
  if (!dir) throw new InvalidPair("Invalid report directory");
  const eligibility = Object.fromEntries(CATEGORIES.map(key => [key, true]));
  function read(name) {
    const file = path.join(directory, name);
    try {
      const stat = fs.lstatSync(file);
      if (!stat.isFile() || stat.nlink !== 1) throw new InvalidPair(`${name} must be a regular file with one link`);
      // Reject duplicate keys, including escaped-equivalent keys, before uploading the raw file.
      const value = readBoundedJSON(file, "report", text => parseStrictJSON(text));
      validateReport(value, eligibility);
      if (!Array.isArray(value.warnings)) throw new InvalidPair(`${name} is missing its warnings array`);
      return { ...value };
    } catch (error) {
      if (error instanceof InvalidPair) throw error;
      throw new InvalidPair(`${name}: ${error.code === "ENOENT" ? "missing" : error.reason || "unreadable"}`);
    }
  }
  const full = read("detection_result_full.json");
  if (CATEGORIES.some(key => full[key]) && !full.reasons.length) throw new InvalidPair("Full report has a finding without a reason");
  const expected = publishableResult(full);
  if (!isDeepStrictEqual(read("detection_result.json"), expected)) throw new InvalidPair("Public report must match the full report with reasons removed");
  return true;
}

if (require.main === module) {
  try {
    const valid = validateResults(process.argv[2], process.env.DETECTION_AGENTIC_EXECUTION_OUTCOME);
    if (valid && process.env.GITHUB_OUTPUT) fs.appendFileSync(process.env.GITHUB_OUTPUT, "valid=true\n");
    if (!valid) console.log("Detector execution produced no verdict. The conclusion step will apply the configured failure policy.");
  } catch (error) {
    console.error("Invalid threat detection report pair: " + (error instanceof InvalidPair ? error.message : "could not validate or publish verdict"));
    process.exitCode = 1;
  }
}
module.exports = { validateResults };
