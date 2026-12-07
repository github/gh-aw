import { test } from "node:test";
import assert from "node:assert/strict";
import { RUBRIC, deckBlocks, flags, merge, overlap, rank, signals, sourceOf, topicLabel, total, validate, worst, writeRanks } from "./rank.mjs";
import { parseSlides } from "../build/slides.js";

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

const DECK = ["const x = 1;", "  // A", "  {", "    slides.push({ enter() { a(); } });", "  }", "  // B", "  {", "    slides.push({ enter() { b(); } });", "  }", ""].join("\n");
const MD = ["# Slides", "", "## Slides", "", "### S {#s}", "", "#### Summary", "", "One.", "", "#### Keywords", "", "k", "", "#### Captions", "", "- c", "- d", ""].join("\n");

test("fingerprints hash the slide's deck block and slides-file fields, not its animated text", () => {
  assert.equal(deckBlocks(DECK).length, 2);
  assert.match(sourceOf(deckBlocks(DECK), "enter() { b(); }"), /\/\/ B|b\(\)/);
  assert.equal(sourceOf(deckBlocks(DECK), "enter() {"), null);
  const twins = deckBlocks(DECK.replaceAll(/[ab]\(\);/g, "go();").replace("// B\n  {", '// B\n  {\n    kicker("Two");'));
  assert.match(sourceOf(twins, { methods: ["enter() { go(); }"], kicker: "Two" }), /kicker\("Two"\)/);
  // runtime-helper slides (aw.concept): methods come from runtime.js, so the kicker alone picks the block
  const helper = { methods: ["enter(dir) { vis.reset(); }"], kicker: "Two" };
  assert.match(sourceOf(twins, helper), /kicker\("Two"\)/);
  assert.equal(sourceOf(twins, { ...helper, kicker: "go();" }), null);
  assert.equal(sourceOf(twins, { ...helper, kicker: null }), null);
  const slides = [{ id: "s", heading: "S", captions: ["c", "d"], summary: "y" }];
  const fp = (over, deck = DECK, sl = slides) => signals([rec({ source: { methods: ["enter() { a(); }"], kicker: null }, ...over })], sl, deck).records[0].fingerprint;
  assert.match(fp(), /^[0-9a-f]{12}$/);
  assert.equal(fp({ text: { first: "x", last: "day 7 of 21" }, marks: { svg: 1 } }), fp());
  assert.notEqual(fp({}, DECK.replace("a();", "a(1);")), fp());
  assert.equal(fp({}, DECK.replace("b();", "b(1);")), fp());
  assert.notEqual(fp({}, DECK, [{ ...slides[0], captions: ["c", "e"] }]), fp());
});

test("signals cache a stored Rank only for a resolved block, the current rubric and without --fresh", () => {
  const source = { methods: ["enter() { a(); }"], kicker: null };
  const run = (over = {}, rubric = RUBRIC, opts) => {
    const base = signals([rec({ source, ...over })], [{ id: "s", heading: "S", captions: [], summary: "y" }], DECK).records[0];
    const slides = [{ id: "s", heading: "S", captions: [], summary: "y", rank: { fingerprint: base.fingerprint, rubric } }];
    return signals([rec({ source, ...over })], slides, DECK, opts).records[0];
  };
  assert.equal(run().cached, true);
  assert.equal(run({}, RUBRIC - 1).cached, false);
  assert.equal(run({}, RUBRIC, { fresh: true }).cached, false);
  const tie = run({ source: { methods: ["enter() {"], kicker: null } });
  assert.equal(tie.unresolved, true);
  assert.equal(tie.cached, false);
});

test("store writes a parseable Rank field; rank reuses only current stored ranks", () => {
  const scored = { scores: { ...full, evidence: null, voice: 1 }, fingerprint: "0123456789ab", rubric: 1, ranked: "2026-12-06", why: "Captions | recite the slide.", fix: "Cut the printed sentence." };
  const text = writeRanks(MD, new Map([["s", scored]]));
  const [slide] = parseSlides(text);
  assert.deepEqual(slide.rank, { total: 93, ...scored });
  assert.equal(writeRanks(text, new Map([["s", { ...scored, ranked: "2026-12-07" }]])).match(/#### Rank/g).length, 1);
  assert.equal(parseSlides(writeRanks(text, new Map([["s", { ...scored, ranked: "2026-12-07" }]])))[0].rank.ranked, "2026-12-07");
  assert.throws(() => parseSlides(text.replace("evidence -", "evidence 4")), /Rank evidence for "S" must be 0–3/);
  assert.throws(() => parseSlides(text.replace("thesis 3, ", "")), /missing Rank criteria for "S": thesis/);
  assert.throws(() => parseSlides(text.replace("0123456789ab", "abc")), /fingerprint/);
  assert.throws(() => parseSlides(text.replace("rubric: 1\n", "")), /missing Rank rubric/);
  const records = [
    { id: "s", kind: "slide", cached: true },
    { id: "t", kind: "slide", cached: false },
  ];
  const fresh = [{ id: "t", scores: full }];
  assert.deepEqual(
    merge(records, fresh, [slide, { id: "t", rank: slide.rank }]).map(r => [r.id, r.cached ?? null]),
    [
      ["t", null],
      ["s", "2026-12-06"],
    ]
  );
  assert.deepEqual(merge([{ ...records[0], cached: false }], [], [slide]), []);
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
