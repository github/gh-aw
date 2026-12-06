"use strict";

// Pyright may probe an interpreter while resolving imports, including in its workers.
const childProcess = require("node:child_process");

function denySubprocess() {
  /** @type {NodeJS.ErrnoException} */
  const error = new Error("Python LSP subprocesses are disabled");
  error.code = "EPERM";
  throw error;
}

for (const name of ["exec", "execFile", "execFileSync", "execSync", "fork", "spawn", "spawnSync"]) {
  Object.defineProperty(childProcess, name, { value: denySubprocess, writable: false, configurable: false });
}
Object.defineProperty(childProcess.ChildProcess.prototype, "spawn", { value: denySubprocess, writable: false, configurable: false });
