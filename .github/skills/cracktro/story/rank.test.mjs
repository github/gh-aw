import { test } from "node:test";
import assert from "node:assert/strict";
import { flags, overlap, rank, signals, topicLabel, total, validate, worst } from "./rank.mjs";

const rec = over => ({
  index: 1,
  id: "s",
  heading: "Budgets stop runaway runs",
  group: "cost",
  header: false,
  steps: 3,
  animated: false,
  evidence: false,
  notesIllustrative: false,
  labelIllustrative: false,
  words: { first: 10, last: 40 },
  marks: { svg: 100, canvas: 0, img: 0, code: 0, list: 0 },
  numbers: [],
  text: { first: "", last: "budget meter turns orange at ninety percent" },
  ...over,
});
const full = { thesis: 3, arc: 3, focus: 3, encoding: 3, evidence: 3, voice: 3, memorability: 3 };

test("topic labels are short and verbless; action titles are not", () => {
  assert.equal(topicLabel("Cost controls"), true);
  assert.equal(topicLabel("Budgets stop runaway runs"), false);
  assert.equal(topicLabel("Agentic Workflows"), true);
});

test("flags name static, unlabelled-number and caption-reading slides", () => {
  const f = flags(rec({ heading: "Safe outputs", steps: 0, numbers: ["12", "40%", "3×"], text: { last: "alpha bravo charlie delta" } }), { captions: ["alpha bravo charlie delta"] });
  assert.deepEqual(f, ["topic-title", "static", "unlabelled-numbers", "captions-read-slide", "unclassified-visual"]);
  assert.deepEqual(flags(rec({ header: true, steps: 0 })), []);
  assert.equal(overlap(["nothing shared here"], "other words only"), 0);
});

test("signals join slides.md fields and mark the title and band headers", () => {
  const slides = [
    { id: "title", heading: "T", captions: ["a", "b"], summary: "x" },
    { id: "s", heading: "S", captions: ["c", "d"], summary: "y" },
    { id: "gone", heading: "G", captions: ["e", "f"], summary: "z" },
    { id: "ice", heading: "I", captions: ["g", "h"], summary: "w", frozen: "measured record" },
  ];
  const { records, missing } = signals([rec({ id: "title", index: 0 }), rec({ id: "band", header: true }), rec(), rec({ id: "ice" })], slides);
  assert.deepEqual(
    records.map(r => r.kind),
    ["title", "header", "slide", "slide"]
  );
  assert.equal(records[2].summary, "y");
  assert.deepEqual(
    records.map(r => r.frozen),
    [false, false, false, true]
  );
  assert.deepEqual(missing, ["gone"]);
});

test("validate rejects unknown ids, bad scores, nulls outside evidence and unexplained low scores", () => {
  const records = [{ id: "s" }];
  assert.deepEqual(validate(records, [{ id: "s", scores: { ...full, evidence: null } }]), []);
  const errs = validate(records, [
    { id: "x", scores: full },
    { id: "s", scores: { ...full, thesis: null, arc: 4, focus: 1 } },
  ]);
  assert.ok(errs.some(e => e.startsWith("x: unknown slide id")));
  assert.ok(errs.some(e => e.startsWith("s: thesis must be")));
  assert.ok(errs.some(e => e.startsWith("s: arc must be")));
  assert.ok(errs.some(e => e.includes('needs a "why"')));
});

test("total weights criteria and drops null evidence from the denominator", () => {
  assert.equal(total(full), 100);
  assert.equal(total({ ...full, evidence: null }), 100);
  assert.equal(total({ thesis: 0, arc: 0, focus: 0, encoding: 0, evidence: 0, voice: 0, memorability: 0 }), 0);
  assert.equal(total({ ...full, thesis: 0 }), 81.8);
});

test("rank sorts worst first, breaks ties on thesis + arc, and worst skips headers and frozen slides", () => {
  const records = [
    { id: "a", kind: "slide", flags: [] },
    { id: "b", kind: "slide", flags: [] },
    { id: "h", kind: "header", flags: [] },
    { id: "f", kind: "slide", frozen: true, flags: [] },
  ];
  const ranked = rank(records, [
    { id: "a", scores: { ...full, thesis: 3, arc: 1, encoding: 1 } },
    { id: "b", scores: { ...full, thesis: 1, arc: 1, encoding: 3 } },
    { id: "h", scores: { ...full, thesis: 0, arc: 0 } },
    { id: "f", scores: { ...full, thesis: 0, arc: 1 } },
  ]);
  assert.deepEqual(
    ranked.map(r => r.id),
    ["h", "f", "b", "a"]
  );
  assert.deepEqual(
    worst(ranked, 1).map(r => r.id),
    ["b"]
  );
});

test("receiver keeps names inside its folder and decodes data URLs", async () => {
  const { fileName, decode } = await import("./receive.mjs");
  assert.equal(fileName("/extract.json"), "extract.json");
  assert.equal(fileName("/continuous-ai.jpg"), "continuous-ai.jpg");
  assert.equal(fileName("/..%2Fx.jpg"), null);
  assert.equal(fileName("/a/b.jpg"), null);
  assert.equal(fileName("/.."), null);
  assert.deepEqual(decode("data:image/jpeg;base64,AQID"), Buffer.from([1, 2, 3]));
  assert.equal(decode('[{"id":"s"}]'), '[{"id":"s"}]');
});
