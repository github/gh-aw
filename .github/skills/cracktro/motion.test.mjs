import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const RUNTIME = readFileSync(new URL("./engine/runtime.js", import.meta.url), "utf8");
const start = RUNTIME.indexOf("    let tmrVtLive = 0;");
const SRC = RUNTIME.slice(start, RUNTIME.indexOf("\n    }\n", RUNTIME.indexOf("function tmrMotion", start)) + 7);

// Evaluate tmrMotion against a fake document whose transitions settle when the test says so.
const load = () => {
  const classes = new Set(),
    errors = [],
    vts = [];
  const document = {
    hidden: false,
    documentElement: { classList: { add: c => classes.add(c), remove: c => classes.delete(c) } },
    startViewTransition(cb) {
      const vt = { cb };
      for (const k of ["updateCallbackDone", "ready", "finished"]) vt[k] = new Promise((res, rej) => ((vt[k + "Res"] = res), (vt[k + "Rej"] = rej)));
      vts.push(vt);
      return vt;
    },
  };
  const console = { error: (...a) => errors.push(a) };
  const motion = new Function("document", "reducedMotion", "console", "DOMException", `${SRC}\nreturn tmrMotion;`)(document, () => false, console, DOMException);
  return { motion, classes, errors, vts, document };
};
const tick = () => new Promise(r => setTimeout(r, 0));

test("rapid toggles run each update once and keep the class until the last transition ends", async () => {
  const t = load();
  const calls = [];
  t.motion(() => calls.push("open"));
  t.motion(() => calls.push("close"));
  const [a, b] = t.vts;
  a.cb();
  const abort = new DOMException("skipped", "AbortError");
  a.readyRej(abort);
  a.updateCallbackDoneRes();
  a.finishedRes();
  await tick();
  assert.ok(t.classes.has("tmr-vt"), "the newer transition still runs");
  b.cb();
  b.cb();
  b.updateCallbackDoneRes();
  b.readyRes();
  b.finishedRes();
  await tick();
  assert.deepEqual(calls, ["open", "close"]);
  assert.equal(t.classes.size, 0);
  assert.deepEqual(t.errors, []);
});

test("published runtime and type declarations stay in sync with the engine", () => {
  const publishedRuntime = readFileSync(new URL("../../../docs/public/cracktro/runtime.js", import.meta.url), "utf8");
  const engineTypes = readFileSync(new URL("./engine/runtime.d.ts", import.meta.url), "utf8");
  const publishedTypes = readFileSync(new URL("../../../docs/public/cracktro/runtime.d.ts", import.meta.url), "utf8");

  assert.equal(publishedRuntime, RUNTIME);
  assert.equal(publishedTypes, engineTypes);
});

test("a failing update is reported once and never repeated", async () => {
  const t = load();
  let n = 0;
  const boom = new Error("boom");
  t.motion(() => {
    n++;
    throw boom;
  });
  const [vt] = t.vts;
  assert.throws(() => vt.cb(), boom);
  vt.updateCallbackDoneRej(boom);
  vt.readyRej(boom);
  vt.finishedRej(boom);
  await tick();
  assert.equal(n, 1);
  assert.equal(t.classes.size, 0);
  assert.equal(t.errors.length, 1);
  assert.equal(t.errors[0][1], boom);
});

test("a throwing startViewTransition falls back to one direct update and reports", () => {
  const t = load();
  const err = new TypeError("nope");
  t.document.startViewTransition = () => {
    throw err;
  };
  let n = 0;
  t.motion(() => n++);
  assert.equal(n, 1);
  assert.equal(t.classes.size, 0);
  assert.equal(t.errors[0][1], err);
});

test("a skipped transition whose callback never ran still updates once on settle", async () => {
  const t = load();
  let n = 0;
  t.motion(() => n++);
  const [vt] = t.vts;
  vt.readyRej(new DOMException("skipped", "AbortError"));
  vt.updateCallbackDoneRes();
  vt.finishedRes();
  await tick();
  assert.equal(n, 1);
  assert.deepEqual(t.errors, []);
});
