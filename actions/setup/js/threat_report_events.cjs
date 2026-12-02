const fs = require("node:fs");

// The reporting tool runs inside the engine's shell. Its stdout and stderr
// belong to the engine. Relay only these diagnostic events to the job log.
const EVENTS = new Set(["invoked", "reasons_file_read", "reasons_file_unreadable", "input_invalid", "input_ineligible", "write_failed", "recorded", "already_recorded"]);
const MAX_BYTES = 8192;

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
      for (const match of buf.toString("utf8", 0, size).matchAll(/^(\d{13}) ([a-z_]+)\n/gm)) {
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

module.exports = { recordReportEvent, withReportEvents };
