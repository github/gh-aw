"use strict";

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const readline = require("node:readline");
const { Worker } = require("node:worker_threads");

const staging = process.argv[2];
const workerPath = path.join(__dirname, "worker.cjs");

const protocolOut = process.stdout;
Object.defineProperty(process, "stdout", {
  configurable: true,
  enumerable: true,
  get() {
    return process.stderr;
  },
});

function writeLine(line) {
  protocolOut.write(line + "\n");
}

function writeFrame(frame) {
  writeLine(JSON.stringify(frame));
}

function serializeError(err) {
  if (err && typeof err === "object") {
    return {
      name: typeof err.name === "string" && err.name !== "" ? err.name : "Error",
      code: typeof err.code === "string" ? err.code : "",
      message: typeof err.message === "string" ? err.message : String(err),
      stack: typeof err.stack === "string" ? err.stack : "",
    };
  }
  return {
    name: "Error",
    code: "",
    message: String(err),
    stack: "",
  };
}

function parseEnv(entries) {
  const env = Object.create(null);
  if (!Array.isArray(entries)) {
    return env;
  }
  for (const entry of entries) {
    const idx = entry.indexOf("=");
    if (idx > 0) {
      env[entry.slice(0, idx)] = entry.slice(idx + 1);
    }
  }
  return env;
}

const tasks = new Map();

function startTask(id, call) {
  let worker;
  try {
    worker = new Worker(workerPath, {
      workerData: {
        file: call.file,
        export: call.export,
        request: call.request,
        request_shape: call.request_shape ?? null,
        response_shape: call.response_shape ?? null,
        handlers: Array.isArray(call.handlers) ? call.handlers : [],
      },
      env: parseEnv(call.env),
      stdout: true,
      stderr: true,
    });
  } catch (err) {
    writeFrame({ id, error: serializeError(err) });
    return;
  }

  let exited = false;
  let exitCode = 0;
  let stdoutEnded = !worker.stdout;
  let stderrEnded = !worker.stderr;
  let finished = false;
  let hasResult = false;
  let resultJson = null;
  let storedError = null;

  function maybeFinish() {
    if (finished || !exited || !stdoutEnded || !stderrEnded) {
      return;
    }
    finished = true;
    tasks.delete(id);
    if (hasResult) {
      writeLine(`{"id":${id},"result":${resultJson}}`);
    } else if (storedError) {
      writeFrame({ id, error: storedError });
    } else {
      writeFrame({
        id,
        error: {
          name: "Error",
          code: "",
          message: `JavaScript exited with code ${exitCode} before returning`,
          stack: "",
        },
      });
    }
  }

  tasks.set(id, { worker });

  if (worker.stdout) {
    const onStdoutEnd = () => {
      if (!stdoutEnded) {
        stdoutEnded = true;
        maybeFinish();
      }
    };
    worker.stdout.on("data", chunk => {
      writeFrame({ id, output: chunk.toString("utf8") });
    });
    worker.stdout.once("end", onStdoutEnd);
    worker.stdout.once("close", onStdoutEnd);
  }

  if (worker.stderr) {
    const onStderrEnd = () => {
      if (!stderrEnded) {
        stderrEnded = true;
        maybeFinish();
      }
    };
    worker.stderr.on("data", chunk => {
      writeFrame({ id, output: chunk.toString("utf8") });
    });
    worker.stderr.once("end", onStderrEnd);
    worker.stderr.once("close", onStderrEnd);
  }

  worker.on("message", msg => {
    if (!msg || typeof msg !== "object") {
      return;
    }
    if (msg.invoke !== undefined) {
      writeLine(`{"id":${id},"invoke":${msg.invoke},"name":${JSON.stringify(msg.name)},"args":${msg.args}}`);
      return;
    }
    if (msg.result !== undefined) {
      resultJson = msg.result;
      hasResult = true;
      return;
    }
    if (msg.error !== undefined) {
      storedError = msg.error;
    }
  });

  worker.on("error", err => {
    if (!storedError) {
      storedError = serializeError(err);
    }
  });

  worker.on("exit", code => {
    exited = true;
    exitCode = code;
    maybeFinish();
  });
}

writeFrame({ ready: process.version });

const rl = readline.createInterface({
  input: process.stdin,
  crlfDelay: Infinity,
});

rl.on("line", line => {
  if (!line) {
    return;
  }
  let frame;
  try {
    frame = JSON.parse(line);
  } catch (err) {
    process.stderr.write(`host: invalid JSON frame: ${err.message}\n`);
    return;
  }
  if (frame.call) {
    startTask(frame.id, frame.call);
  } else if (frame.cancel) {
    const task = tasks.get(frame.id);
    if (task) {
      task.worker.terminate().catch(() => {});
    }
  } else if (frame.reply !== undefined) {
    const task = tasks.get(frame.id);
    if (task) {
      task.worker.postMessage({
        reply: frame.reply,
        result: frame.result,
        error: frame.error,
      });
    }
  }
});

rl.on("close", () => {
  try {
    process.chdir(os.tmpdir());
  } catch {}
  if (staging) {
    try {
      fs.rmSync(staging, { recursive: true, force: true });
    } catch {}
  }
  if (process.platform !== "win32") {
    try {
      process.kill(-process.pid, "SIGKILL");
    } catch {}
  }
  process.exit(0);
});
