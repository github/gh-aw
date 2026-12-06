import assert from "node:assert/strict";
import { test } from "node:test";
import { readFileSync } from "node:fs";
import { COMPILED, check, compile, load, missing, semantic, stale, validate } from "./registry.mjs";

const entries = load();
const base = () => structuredClone(entries.find(e => e.record.id === "stripe").record);

test("every committed record passes schema and semantic checks", () => {
  for (const { file, errors } of validate(entries, { today: "2026-12-05" })) assert.deepEqual(errors, [], file);
});

test("schema rejects invented states and unexpected fields", () => {
  const r = base();
  r.status = "approved";
  r.extra = 1;
  const errs = check(r);
  assert.ok(errs.some(e => e.startsWith("$.status")));
  assert.ok(errs.some(e => e.includes("unexpected property extra")));
});

test("verified values need evidence and verified records need a complete variant", () => {
  const r = base();
  r.status = "verified";
  r.usage.status = "verified";
  r.variants[0].minSize = { status: "verified", heightPx: 20 };
  const errs = semantic(r);
  assert.ok(errs.some(e => e.includes("minSize: verified needs evidence")));
  assert.ok(errs.some(e => e.includes("verified needs one variant")));
});

test("verified blocks need evidence from an official source", () => {
  const r = base();
  r.sources.push({ url: "https://simpleicons.org/", title: "Simple Icons", kind: "catalog", official: false });
  const catalog = r.sources.length - 1;
  r.variants[0].minSize = { status: "verified", heightPx: 20, evidence: [{ source: catalog, quote: "q" }] };
  r.variants[0].approved = "verified";
  r.variants[0].approvedEvidence = [{ source: catalog, quote: "q" }];
  r.variants[0].background = "verified";
  delete r.variants[0].backgroundEvidence;
  const errs = semantic(r);
  assert.ok(errs.includes("$.variants[0].minSize: verified needs evidence from an official source"));
  assert.ok(errs.includes("$.variants[0].approved: verified needs evidence from an official source"));
  assert.ok(errs.includes("$.variants[0].background: verified needs evidence"));
  r.variants[0].minSize.evidence.push({ source: 0, quote: "q" });
  r.variants[0].approvedEvidence = [{ source: 0, quote: "q" }];
  r.variants[0].backgroundEvidence = [{ source: 1, quote: "q" }];
  assert.ok(!semantic(r).some(e => e.startsWith("$.variants[0].")));
});

test("restricted usage forces a restricted record in every state", () => {
  const r = base();
  assert.equal(r.usage.status, "restricted");
  r.status = "unknown";
  assert.ok(semantic(r).some(e => e.includes("usage is restricted, so the record must be restricted")));
  r.status = "restricted";
  assert.ok(!semantic(r).some(e => e.includes("usage is restricted")));
});

test("non-verified records must surface issues; restricted needs a restricted issue", () => {
  const r = base();
  r.issues = [];
  assert.ok(semantic(r).some(e => e.includes("must list")));
  r.status = "restricted";
  r.issues = [{ field: "usage", kind: "missing", detail: "x" }];
  assert.ok(semantic(r).some(e => e.includes("kind restricted")));
});

test("evidence must point at an existing source", () => {
  const r = base();
  r.usage.evidence = [{ source: 9, quote: "q" }];
  assert.ok(semantic(r).some(e => e.includes("source 9 does not exist")));
});

test("stale, missing and compile", () => {
  assert.equal(stale(entries, "2026-12-06").length, 0);
  assert.equal(stale(entries, "2030-01-01").length, entries.length);
  assert.deepEqual(missing(entries, ["github", "acme-synthetic"]), ["acme-synthetic"]);
  const js = compile(entries);
  assert.ok(!js.includes('"evidence"'));
  assert.ok(!/Evidence"/.test(js));
  const mod = { exports: {} };
  new Function("module", "self", js)(mod, undefined);
  assert.equal(Object.keys(mod.exports).length, entries.length);
  assert.equal(mod.exports.github.status, "restricted");
});

test("the compiled runtime registry is in sync (run registry.mjs compile)", () => {
  assert.equal(readFileSync(COMPILED, "utf8"), compile(entries));
});
