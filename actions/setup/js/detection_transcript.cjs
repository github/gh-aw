// @ts-check
"use strict";

const fs = require("node:fs");
const { once } = require("node:events");

// Frame each pipe independently. Discard an oversized physical line as a unit:
// splitting it could expose fragments of a runner-masked value. Resume at LF.
async function* boundedLines(stream, limit) {
  let pieces = [];
  let size = 0;
  for await (const chunk of stream) {
    let start = 0;
    while (start < chunk.length) {
      const lf = chunk.indexOf(10, start);
      const end = lf < 0 ? chunk.length : lf;
      size += end - start;
      if (size <= limit) pieces.push(chunk.subarray(start, end));
      else pieces = [];
      if (lf < 0) break;
      yield size <= limit ? Buffer.concat(pieces, size) : null;
      pieces = [];
      size = 0;
      start = lf + 1;
    }
  }
  if (size) yield size <= limit ? Buffer.concat(pieces, size) : null;
}

async function streamTranscript(streams, output) {
  await Promise.all(
    streams.map(async stream => {
      for await (const line of boundedLines(stream, 8 * 1024 * 1024)) {
        const text = line === null ? "[line omitted: exceeds 8 MiB]" : line.toString("utf8");
        if (!output.write(`[engine] ${text}\n`)) await once(output, "drain");
      }
    })
  );
}

// Host-side consumer of the second tee output. Only a compact status record is
// persisted. Return bounded assessment annotations to the trusted host shell.
async function collectDiagnostics(stream, file) {
  let status = "";
  const annotations = [];
  for await (const bytes of boundedLines(stream, 32 * 1024)) {
    if (!bytes) continue;
    const line = bytes.toString("utf8");
    if (/^THREAT_DETECTION_STATUS: reason=[a-z_]{1,64} exit=[012]$/.test(line)) status = line;
    const annotation = /^::(warning|error)::ERR_VALIDATION: (.*)$/u.exec(line);
    if (annotation && annotations.length < 20) {
      // threat_assessment already escapes percent, CR and LF. Neutralize any
      // embedded command syntax before emitting a single host-owned annotation.
      const message = annotation[2].replaceAll("::", ":\\:").replaceAll("##[", "##\\[");
      annotations.push(`::${annotation[1]}::ERR_VALIDATION: ${message}`);
    }
  }
  fs.writeFileSync(file, status && status + "\n", { mode: 0o600 });
  return annotations;
}

if (require.main === module) {
  collectDiagnostics(fs.createReadStream("", { fd: 0, autoClose: false }), process.argv[2])
    .then(annotations => {
      for (const annotation of annotations) process.stdout.write(annotation + "\n");
    })
    .catch(() => {
      process.stderr.write("Could not collect detector diagnostics\n");
      process.exitCode = 1;
    });
}

module.exports = { streamTranscript };
