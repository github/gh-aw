const fs = require("node:fs");
const path = require("node:path");
const { pathToFileURL } = require("node:url");

const mode = process.argv[2];
fs.writeFileSync("server.pid", String(process.pid));
// A faulty server can outlive its stdin; keep that failure mode bounded even if collection regresses.
setTimeout(() => process.exit(1), 10000);

function send(message) {
  const body = JSON.stringify({ jsonrpc: "2.0", ...message });
  process.stdout.write(`Content-Length: ${Buffer.byteLength(body)}\r\n\r\n${body}`);
}

let initializeId;
function respond(message) {
  if (message.method === "initialize") {
    initializeId = message.id;
    switch (mode) {
      case "oversized":
        process.stdout.write("Content-Length: 2097153\r\n\r\n");
        return;
      case "malformed":
        process.stdout.write("Content-Length: 1\r\n\r\n{");
        return;
      case "stall":
        return;
      case "request": {
        const uri = pathToFileURL(path.join(process.cwd(), "fixture.ts")).href;
        const position = { line: 0, character: 0 };
        send({
          id: "workspace-edit-probe",
          method: "workspace/applyEdit",
          params: { edit: { changes: { [uri]: [{ range: { start: position, end: position }, newText: "test edit" }] } } },
        });
        return;
      }
      default:
        throw new Error(`Unknown fixture mode: ${mode}`);
    }
  }
  if (message.id === "workspace-edit-probe") {
    if (message.error?.code !== -32601 || "data" in message.error || "result" in message) {
      throw new Error("Server-initiated workspace edit did not get a method-not-found reply");
    }
    send({ id: initializeId, result: { capabilities: { documentSymbolProvider: true } } });
  } else if (message.method === "textDocument/documentSymbol") {
    const range = { start: { line: 0, character: 6 }, end: { line: 0, character: 18 } };
    send({ id: message.id, result: [{ name: "localFixture", kind: 14, range, selectionRange: range }] });
  } else if (message.method === "shutdown") {
    send({ id: message.id, result: null });
  } else if (message.method === "exit") {
    process.exit(0);
  }
}

let pending = Buffer.alloc(0);
process.stdin.on("data", chunk => {
  pending = Buffer.concat([pending, chunk]);
  while (true) {
    const headerEnd = pending.indexOf("\r\n\r\n");
    if (headerEnd < 0) return;
    const size = Number(/^Content-Length: (\d+)$/im.exec(pending.subarray(0, headerEnd).toString("ascii"))?.[1]);
    if (!Number.isSafeInteger(size) || size < 1) throw new Error("Missing or invalid fixture request length");
    const end = headerEnd + 4 + size;
    if (pending.length < end) return;
    const message = JSON.parse(pending.subarray(headerEnd + 4, end).toString("utf8"));
    pending = pending.subarray(end);
    respond(message);
  }
});
