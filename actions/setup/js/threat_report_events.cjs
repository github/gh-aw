const fs = require("node:fs");
const { CATEGORIES, ReportValidationError } = require("./threat_report_result.cjs");

// The reporting tool runs inside the engine's shell. Its stdout and stderr
// belong to the engine. Relay only these diagnostic events to the job log.
const EVENTS = new Set(["invoked", "reasons_file_read", "reasons_file_unreadable", "input_invalid", "input_ineligible", "write_failed", "recorded", "already_recorded"]);
// A sandbox can write the event file directly. Check complete reason/field
// pairs again when reading it, including the fields for multi-category errors.
const FIELDS_BY_REASON = {
  missing_required_flag: CATEGORIES,
  invalid_boolean: CATEGORIES,
  ineligible_category: CATEGORIES,
  expected_boolean: CATEGORIES,
  missing_eligibility: CATEGORIES,
  missing_flag_value: ["reason", "reasons_file", "result_file"],
  unexpected_argument: ["arguments"],
  unknown_flag: ["arguments"],
  finding_requires_reason: ["reasons"],
  too_many_reasons: ["reasons"],
  expected_string: ["reasons"],
  blank_reason: ["reasons"],
  reason_too_long: ["reasons"],
  expected_array: ["reasons_file", "reasons"],
  file_missing: ["reasons_file"],
  file_unreadable: ["reasons_file"],
  invalid_json: ["reasons_file", "report"],
  file_too_large: ["reasons_file", "report"],
  file_changed: ["reasons_file", "report"],
  not_regular_file: ["reasons_file", "report"],
  expected_object: ["report"],
  unknown_field: ["report"],
  invalid_warnings_array: ["warnings"],
  invalid_warning: ["warnings"],
  invalid_warning_text: ["field", "code", "message"],
};
for (const [reason, fields] of Object.entries(FIELDS_BY_REASON)) {
  const kind = reason === "ineligible_category" ? "input_ineligible" : "input_invalid";
  for (const field of fields) EVENTS.add(`${kind} reason=${reason} field=${field}`);
}
const MAX_BYTES = 8192;

function rejectionDetails(error) {
  if (!(error instanceof ReportValidationError)) return [""];
  return error.fields.map(field => ` reason=${error.reason} field=${field}`);
}

function recordReportEvent(sink, event) {
  if (!sink) return;
  let fd;
  try {
    fd = fs.openSync(sink + ".events", fs.constants.O_WRONLY | fs.constants.O_APPEND | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
    const stat = fs.fstatSync(fd);
    if (stat.isFile() && stat.size < MAX_BYTES) fs.writeSync(fd, `${Date.now()} ${event}\n`);
  } catch {
    // Diagnostics are best effort and never change the report result.
  } finally {
    if (fd !== undefined) fs.closeSync(fd);
  }
}

async function withReportEvents(sink, attempt, run) {
  let fd;
  const log = message => process.stderr.write(`[threat_detection_result] attempt=${attempt} ${message}\n`);
  try {
    fd = fs.openSync(sink + ".events", "wx+", 0o600);
  } catch {
    log("events_unavailable");
    return run();
  }
  try {
    return await run();
  } finally {
    try {
      // Read the original descriptor. The sandbox can alter the contents:
      // never echo arbitrary lines or use these observations for enforcement.
      const buf = Buffer.alloc(MAX_BYTES);
      const size = fs.readSync(fd, buf, 0, buf.length, 0);
      let observed = false;
      for (const match of buf.toString("utf8", 0, size).matchAll(/^(\d{13}) ([a-z_]+(?: reason=[a-z_]+ field=[a-z_]+)?)\n/gm)) {
        if (!EVENTS.has(match[2])) continue;
        log(`${new Date(Number(match[1])).toISOString()} ${match[2]}`);
        observed = true;
      }
      if (!observed) log("no_events_observed");
      if (size === MAX_BYTES) log("event_limit_reached");
    } catch {
      log("events_unavailable");
    } finally {
      fs.closeSync(fd);
    }
  }
}

module.exports = { recordReportEvent, rejectionDetails, withReportEvents };
