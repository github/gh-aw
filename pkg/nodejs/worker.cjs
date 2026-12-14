"use strict";

const { parentPort, workerData } = require("node:worker_threads");

function isPlainObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function validateShape(value, shape, kind) {
  if (shape === null || shape === undefined) {
    return;
  }
  const required = Array.isArray(shape.required) ? shape.required : [];
  const optional = Array.isArray(shape.optional) ? shape.optional : [];
  if (kind === "response" && (value === null || value === undefined)) {
    if (required.length === 0) {
      return;
    }
    const err = new Error("response has missing or unknown fields");
    err.code = "response_invalid";
    throw err;
  }
  if (!isPlainObject(value)) {
    const err = new Error(`${kind} has missing or unknown fields`);
    err.code = `${kind}_invalid`;
    throw err;
  }
  const allowed = new Set([...required, ...optional]);
  for (const key of required) {
    if (!Object.prototype.hasOwnProperty.call(value, key) || value[key] === undefined) {
      const err = new Error(`${kind} has missing or unknown fields`);
      err.code = `${kind}_invalid`;
      throw err;
    }
  }
  for (const key of Object.keys(value)) {
    if (!allowed.has(key)) {
      const err = new Error(`${kind} has missing or unknown fields`);
      err.code = `${kind}_invalid`;
      throw err;
    }
  }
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

const allowedHandlers = new Set(Array.isArray(workerData.handlers) ? workerData.handlers : []);
let nextInvoke = 1;
const pending = new Map();

parentPort.on("message", msg => {
  if (!msg || typeof msg !== "object" || msg.reply === undefined) {
    return;
  }
  const entry = pending.get(msg.reply);
  if (!entry) {
    return;
  }
  pending.delete(msg.reply);
  if (Object.prototype.hasOwnProperty.call(msg, "error") && msg.error !== undefined && msg.error !== null) {
    entry.reject(new Error(msg.error));
  } else {
    entry.resolve(msg.result);
  }
});

const host = {
  call(name, args) {
    if (!allowedHandlers.has(name)) {
      return Promise.reject(new Error(`unknown Go handler: ${name}`));
    }
    let encodedArgs;
    try {
      encodedArgs = JSON.stringify(args === undefined ? null : args);
    } catch (err) {
      return Promise.reject(err);
    }
    if (encodedArgs === undefined) {
      return Promise.reject(new TypeError("handler arguments must be JSON-serializable"));
    }
    const invoke = nextInvoke++;
    return new Promise((resolve, reject) => {
      pending.set(invoke, { resolve, reject });
      parentPort.postMessage({
        invoke,
        name,
        args: encodedArgs,
      });
    });
  },
};

(async () => {
  try {
    validateShape(workerData.request, workerData.request_shape, "request");
    const mod = require(workerData.file);
    if (mod === null || (typeof mod !== "object" && typeof mod !== "function") || !Object.prototype.hasOwnProperty.call(mod, workerData.export) || typeof mod[workerData.export] !== "function") {
      const err = new Error(`${workerData.file} does not export function ${workerData.export}`);
      err.code = "export_missing";
      throw err;
    }
    const fn = mod[workerData.export];
    const result = await fn(workerData.request, host);
    validateShape(result, workerData.response_shape, "response");
    const encodedResult = JSON.stringify(result === undefined ? null : result);
    if (encodedResult === undefined) {
      throw new TypeError("task result must be JSON-serializable");
    }
    parentPort.postMessage({ result: encodedResult });
  } catch (err) {
    parentPort.postMessage({ error: serializeError(err) });
  } finally {
    process.exit(0);
  }
})();
