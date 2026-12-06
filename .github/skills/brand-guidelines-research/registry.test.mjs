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
  r.variants[0].evidence = { background: [{ source: 7, quote: "q" }] };
  assert.ok(semantic(r).some(e => e.includes("evidence.background[0]: source 7 does not exist")));
});

test("verified blocks need their own official citation, not a catalog or an unrelated official source", () => {
  const r = base();
  r.sources.push({ url: "https://simpleicons.org/", title: "simple-icons", kind: "catalog", official: false });
  const catalog = r.sources.length - 1;
  r.variants[0].minSize = { status: "verified", heightPx: 20, evidence: [{ source: catalog, quote: "q" }] };
  assert.ok(semantic(r).some(e => e.includes("minSize: verified needs evidence citing an official source")));
  r.variants[0].minSize.evidence.push({ source: 0, quote: "q" });
  assert.ok(!semantic(r).some(e => e.includes("minSize")));
  r.usage.status = "verified";
  r.usage.commercialUse = r.usage.customerShowcase = "allowed";
  r.usage.evidence = [{ source: catalog, quote: "q" }];
  assert.ok(semantic(r).some(e => e.includes("$.usage: verified needs evidence citing an official source")));
});

test("approved and background need official evidence when verified", () => {
  const r = base();
  const v = r.variants[0];
  v.approved = "verified";
  delete v.evidence;
  const errs = semantic(r);
  assert.ok(errs.some(e => e.includes("variants[0].approved: verified needs evidence")));
  assert.ok(errs.some(e => e.includes("variants[0].background: verified needs evidence")));
  v.evidence = { approved: [{ source: 0, quote: "q" }], background: [{ source: 0, quote: "q" }] };
  assert.ok(!semantic(r).some(e => e.includes("variants[0].approved") || e.includes("variants[0].background")));
  assert.deepEqual(check(r), []);
});

test("restricted usage forces a restricted record for every overall status", () => {
  for (const status of ["unknown", "verified"]) {
    const r = base();
    r.status = status;
    assert.ok(
      semantic(r).some(e => e.includes("usage is restricted, so the record must be restricted")),
      status
    );
  }
  const r = base();
  r.usage.status = "unknown";
  assert.ok(semantic(r).some(e => e.includes("commercialUse is permission-required, so usage must be restricted")));
});

test("committed records keep unsupported glyph approvals and customer showcases unknown", () => {
  const rec = id => entries.find(e => e.record.id === id).record;
  for (const id of ["stripe", "docker", "kubernetes"]) for (const v of rec(id).variants) assert.equal(v.approved, "unknown", `${id}/${v.id}`);
  for (const id of ["stripe", "dropbox"]) {
    assert.equal(rec(id).status, "restricted", id);
    assert.equal(rec(id).usage.customerShowcase, "unknown", id);
  }
  for (const { record } of entries) if (record.usage.status === "restricted") assert.equal(record.status, "restricted", record.id);
});

test("stale, missing and compile", () => {
  assert.equal(stale(entries, "2026-12-06").length, 0);
  assert.equal(stale(entries, "2030-01-01").length, entries.length);
  assert.deepEqual(missing(entries, ["github", "acme-synthetic"]), ["acme-synthetic"]);
  const js = compile(entries);
  assert.ok(!js.includes('"evidence"'));
  const mod = { exports: {} };
  new Function("module", "self", js)(mod, undefined);
  assert.equal(Object.keys(mod.exports).length, entries.length);
  assert.equal(mod.exports.github.status, "restricted");
});

test("the compiled runtime registry is in sync (run registry.mjs compile)", () => {
  assert.equal(readFileSync(COMPILED, "utf8"), compile(entries));
});
