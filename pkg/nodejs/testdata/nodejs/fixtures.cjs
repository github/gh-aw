"use strict";

let counterValue = 0;

function pid() {
  return { pid: process.pid, cwd: process.cwd() };
}

function echo(request) {
  return { payload: request.payload };
}

async function sleep(request) {
  await new Promise(resolve => setTimeout(resolve, request.ms));
  return { slept: request.ms };
}

function counter() {
  counterValue += 1;
  return { count: counterValue };
}

function busy() {
  for (;;) {
    // intentional infinite loop for cancellation testing
  }
}

function envKeys() {
  return { keys: Object.keys(process.env).sort() };
}

function envGet(request) {
  return {
    value: process.env[request.key] ?? "",
    has_node_options: Object.prototype.hasOwnProperty.call(process.env, "NODE_OPTIONS"),
  };
}

function killHost() {
  process.kill(process.pid, "SIGKILL");
}

function extraField() {
  return { text: "ok", extra: 1 };
}

function throwCoded() {
  const err = new Error("custom failure");
  err.name = "CustomError";
  err.code = "E_CUSTOM";
  throw err;
}

async function callHandler(request, host) {
  const value = await host.call(request.name, request.args);
  return { value };
}

async function callHandlerUnserializable(request, host) {
  const badArg = request.kind === "bigint" ? { n: 1n } : () => {};
  await host.call("ok", badArg);
  return { value: "unreachable" };
}

async function callHandlersParallel(_request, host) {
  const [first, second] = await Promise.all([host.call("first", { n: 1 }), host.call("second", { n: 2 })]);
  return { first, second };
}

function emitOutput() {
  process.stdout.write("stdout-line\n");
  console.error("stderr-line");
  return { ok: true };
}

function exitCode(request) {
  process.exit(request.code);
}

module.exports = {
  pid,
  echo,
  sleep,
  counter,
  busy,
  envKeys,
  envGet,
  killHost,
  extraField,
  throwCoded,
  callHandler,
  callHandlerUnserializable,
  callHandlersParallel,
  emitOutput,
  exitCode,
};
