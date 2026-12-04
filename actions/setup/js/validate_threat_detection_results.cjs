// The runner validates the exact pair that survived artifact redaction before upload.
const fs = require("node:fs");
const path = require("node:path");
const { isDeepStrictEqual } = require("node:util");
const { parseStrictJSON } = require("./work_queue_codec.cjs");
const { CATEGORIES, readBoundedJSON, validateReport, publishableResult } = require("./threat_report_result.cjs");

// Only these fixed diagnostics may be printed. Raw parser and filesystem errors can
// include content or paths from the input.
class InvalidPair extends Error {}

function validateResults(directory) {
  if (!fs.lstatSync(directory).isDirectory()) throw new InvalidPair("Invalid report directory");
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
}

if (require.main === module) {
  try {
    validateResults(process.argv[2]);
  } catch (error) {
    console.error("Invalid threat detection report pair: " + (error instanceof InvalidPair ? error.message : "could not validate or publish verdict"));
    process.exitCode = 1;
  }
}
module.exports = { validateResults };
