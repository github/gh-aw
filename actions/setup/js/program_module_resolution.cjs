// @ts-check
"use strict";

// Preloaded by program_runner.cjs (`node --require`). Lets a program import the setup
// action's program SDK by name, wherever the runtime tree is mounted.
const { registerHooks } = require("node:module");
const path = require("node:path");
const { pathToFileURL } = require("node:url");

const WORKQUEUE_URL = pathToFileURL(path.join(__dirname, "workqueue.cjs")).href;

/** @type {import("node:module").ResolveHookSync} */
const resolve = (specifier, context, nextResolve) => (specifier === "gh-aw/workqueue" ? { url: WORKQUEUE_URL, format: "commonjs", shortCircuit: true } : nextResolve(specifier, context));

// Node 22.15+ and 24. On an older Node the specifier stays unresolved and other programs still run.
if (typeof registerHooks === "function") registerHooks({ resolve });
