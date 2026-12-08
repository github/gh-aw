import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { parseSlides } from "../build/slides.js";
import { checkDossier, checkStories, checkVisualConsistency, defaultPaths, extractStories, load } from "./check.mjs";

const here = p => fileURLToPath(new URL(p, import.meta.url));

const valid = () => ({
  id: "sample-slide",
  workflows: ["sample"],
  status: "measured",
  intent: {
    source: "frontmatter",
    provenance: ".github/workflows/sample.md intent:",
    problem: "Stale docs confuse new contributors.",
    outcome: "Docs match shipped behaviour.",
    mechanism: "Daily run diffs merged PRs against docs and opens a PR.",
    beneficiaries: "New contributors.",
    success: ["Doc PRs merge (implicit)"],
    evolution: [],
    questions: ["Do its doc PRs merge?"],
  },
  evidence: [
    { id: "e1", level: "mechanism", claim: "Opens at most one PR per run", source: ".github/workflows/sample.md safe-outputs" },
    { id: "e2", level: "outcome", claim: "9 of 12 PRs merged", value: "9/12", source: "refresh/sample.md §4", window: "2026-10-01..2026-10-30", snapshot: "2026-10-31", uncertainty: "small n" },
  ],
  narrative: {
    patterns: ["accumulation", "struggle"],
    thesis: "Most of its small doc fixes merge; the ones that do not touch generated pages.",
    structure: "tension",
    techniques: ["juxtaposition", "specificity"],
    beats: [
      { assertion: "It proposes one small fix per run.", evidence: ["e1"], visual: "single PR card" },
      { assertion: "Three in four fixes merge.", evidence: ["e2"], visual: "annotated bar" },
    ],
    limits: ["3 PRs closed unmerged"],
  },
  concepts: [
    { stars: 5, name: "Bar", metaphor: "none", mechanics: "annotated bar", scores: { intent: 3, mapping: 3, evidence: 3, surprise: 1, comprehension: 3, originality: 1, feasibility: 3 } },
    {
      stars: 7,
      name: "Tailor",
      metaphor: "tailoring",
      mechanics: "hems shorten as docs fit",
      scores: { intent: 3, mapping: 2, evidence: 2, surprise: 2, comprehension: 2, originality: 3, feasibility: 3 },
      selected: true,
      rationale: "Fit is the intent; beats bar on surprise.",
    },
    { stars: 9, name: "Tide", metaphor: "tides", mechanics: "drag the tide", scores: { intent: 2, mapping: 1, evidence: 2, surprise: 3, comprehension: 1, originality: 3, feasibility: 2 } },
  ],
  metaphor: {
    world: "Tailoring",
    mapping: [
      { source: "merged PR", target: "alteration" },
      { source: "doc page", target: "garment" },
      { source: "code change", target: "body change" },
    ],
    mechanics: ["animation: seams close as PRs merge", "evidence: each stitch opens its PR excerpt"],
  },
  layout: "Measured chart that animates into evidence",
  interaction: "click a stitch to drill into its PR",
  band: { id: "docs", role: "opens the docs band" },
  review: {
    stage: "plan",
    reviewer: "editor",
    scores: { intent: 3, mechanism: 3, grounding: 3, significance: 2, metaphor: 2, delight: 2, visual: 2, originality: 3, honesty: 3, coherence: 2 },
    notes: "ok",
    tests: { removal: "story stands on the merge rate", substitution: "tailoring needs a fit target", causality: "no causal claims" },
  },
  reconsider: ["merge rate falls below half"],
});

const errorsOf = mutate => {
  const d = valid();
  mutate(d);
  return checkDossier(d).join("\n");
};

test("a complete dossier passes", () => {
  assert.deepEqual(checkDossier(valid()), []);
});

test("causal claims need attributed impact evidence", () => {
  assert.match(
    errorsOf(d => (d.narrative.thesis = "Docs improved because of the workflow.")),
    /thesis makes a causal claim/
  );
  assert.match(
    errorsOf(d => (d.narrative.beats[1].assertion = "Merges prevented confusion.")),
    /beats\[1\]: causal assertion/
  );
  assert.match(
    errorsOf(d => (d.evidence[1].level = "impact")),
    /impact needs attribution/
  );
  const ok = errorsOf(d => {
    d.evidence[1].level = "impact";
    d.evidence[1].attribution = "PR footer gh-aw-workflow-id";
    d.narrative.beats[1].assertion = "Merges led to accurate pages.";
  });
  assert.equal(ok, "");
});

test("implied causal markers are checked and malformed beat evidence stays diagnostic", () => {
  for (const thesis of [
    "The change worked, so more fixes merged.",
    "More fixes merged as the issue got smaller.",
    "Since the issue got smaller, more fixes merged.",
    "Once the issue got smaller, more fixes merged.",
  ]) {
    assert.match(errorsOf(d => (d.narrative.thesis = thesis)), /thesis makes a causal claim/);
  }
  const malformed = valid();
  malformed.narrative.beats[1].assertion = "Merges led to fewer errors.";
  malformed.narrative.beats[1].evidence = "e2";
  const errors = checkDossier(malformed).join("\n");
  assert.match(errors, /cite at least one evidence id/);
  assert.match(errors, /causal assertion must cite impact evidence/);
});

test("evidence must be windowed and beats must cite the ledger", () => {
  assert.match(
    errorsOf(d => delete d.evidence[1].window),
    /a value needs window and snapshot/
  );
  assert.match(
    errorsOf(d => (d.narrative.beats[0].evidence = ["e9"])),
    /unknown evidence id e9/
  );
  assert.match(
    errorsOf(d => (d.evidence = [d.evidence[0]])),
    /measured dossier needs/
  );
  assert.match(
    errorsOf(d => (d.narrative.limits = [])),
    /limits/
  );
});

test("creative exploration needs three distinct concepts and one coherent selection", () => {
  assert.match(
    errorsOf(d => d.concepts.pop()),
    /at least three creative concepts/
  );
  assert.match(
    errorsOf(d => (d.concepts[2].metaphor = "tailoring")),
    /distinct metaphor worlds/
  );
  assert.match(
    errorsOf(d => (d.concepts[2].selected = true)),
    /exactly one concept/
  );
  assert.match(
    errorsOf(d => (d.metaphor.world = "sewing")),
    /must match the selected concept/
  );
  assert.match(
    errorsOf(d => (d.metaphor.world = "none")),
    /must match the selected concept/
  );
  assert.match(
    errorsOf(d => {
      d.concepts[1].metaphor = "none";
      d.metaphor.world = "tailoring";
    }),
    /must match the selected concept/
  );
  assert.match(
    errorsOf(d => (d.metaphor.mechanics = ["animation: a", "animation: b"])),
    /mechanics\[\] needs at least two/
  );
  assert.match(
    errorsOf(d => (d.concepts[1].scores.mapping = 0)),
    /selected concept scores 0/
  );
});

test("editorial review gates publication", () => {
  assert.match(
    errorsOf(d => (d.review.scores.delight = 0)),
    /review blocks publication/
  );
  assert.match(
    errorsOf(d => (d.review.scores.honesty = 1)),
    /honesty must be at least 2/
  );
  assert.match(
    errorsOf(d => delete d.review.tests.substitution),
    /tests\.substitution/
  );
  assert.match(
    errorsOf(d => delete d.review.stage),
    /review\.stage/
  );
  assert.match(
    errorsOf(d => (d.review.reviewer = "me")),
    /review\.reviewer/
  );
  const persisted = valid();
  persisted.review.reviewer = "self";
  assert.match(checkDossier(persisted, "p", { persisted: true }).join("\n"), /persisted story needs review\.stage "slide"/);
  persisted.review.stage = "slide";
  const res = checkStories([{ story: persisted, where: "p", persisted: true }]);
  assert.deepEqual(res.errors, []);
  assert.match(res.warnings.join("\n"), /not done by a fresh editor/);
});

test("layout uses the slide-patterns archetype vocabulary", () => {
  assert.match(
    errorsOf(d => (d.layout = "a nice chart")),
    /layout must be/
  );
  assert.equal(
    errorsOf(d => (d.layout = "Dense canvas grid: 2,161 file dots")),
    ""
  );
  assert.equal(
    errorsOf(d => (d.layout = "custom: a stage with a prompt book")),
    ""
  );
  assert.match(
    errorsOf(d => (d.layout = "custom")),
    /custom layout needs a pattern name/
  );
});

test("context evidence is allowed but causal wording beyond the basic verbs is caught", () => {
  assert.equal(
    errorsOf(d => d.evidence.push({ id: "e3", level: "context", claim: "40% of files have a logger", source: "grep" })),
    ""
  );
  assert.match(
    errorsOf(d => (d.narrative.thesis = "The workflow drove doc accuracy up.")),
    /thesis makes a causal claim/
  );
});

test("deck inventory rejects reused metaphors unless they are motifs, and checks bands", () => {
  const a = valid();
  const b = valid();
  b.id = "other-slide";
  const res = checkStories([
    { story: a, where: "a" },
    { story: b, where: "b" },
  ]);
  assert.match(res.errors.join("\n"), /metaphor world "Tailoring" already used by sample-slide/);
  assert.match(res.warnings.join("\n"), /layout archetype "Measured chart that animates into evidence" already used by sample-slide in band docs/);
  const planned = { thesis: "t", motifs: ["tailoring"], bands: [{ id: "docs", arc: "a", slides: ["sample-slide", "other-slide"] }] };
  const pair = [
    { story: a, where: "a" },
    { story: b, where: "b" },
  ];
  assert.match(checkStories(pair, planned).errors.join("\n"), /layout archetype "Measured chart that animates into evidence" already used by sample-slide in band docs/);
  planned.bands[0].layoutRepeats = { "Measured chart that animates into evidence": "Before/after of the same metric." };
  assert.doesNotMatch(checkStories(pair, planned).errors.join("\n"), /layout archetype/);
  delete planned.bands[0].layoutRepeats;
  const chart = a.layout;
  a.layout = "custom: prompt book stage";
  b.layout = "Custom: Prompt book stage: second act";
  assert.doesNotMatch(checkStories(pair, planned).errors.join("\n"), /layout archetype/);
  b.layout = "custom: prompt book stage";
  assert.match(checkStories(pair, planned).errors.join("\n"), /layout archetype "custom: prompt book stage" already used by sample-slide in band docs/);
  planned.bands[0].layoutRepeats = { "custom: prompt book stage": "Two acts of the same play." };
  assert.doesNotMatch(checkStories(pair, planned).errors.join("\n"), /layout archetype/);
  delete planned.bands[0].layoutRepeats;
  a.layout = chart;
  b.layout = "Stepped timeline and crew clusters: the same review, one beat per key";
  const deck = { thesis: "t", motifs: ["tailoring"], bands: [{ id: "docs", arc: "a", slides: ["sample-slide", "other-slide"] }] };
  const withMotif = checkStories(
    [
      { story: a, where: "a" },
      { story: b, where: "b" },
    ],
    deck
  );
  assert.deepEqual(withMotif.errors, []);
  assert.match(withMotif.warnings.join("\n"), /adjacent sample-slide and other-slide share primary pattern accumulation/);
  const missing = checkStories([{ story: a, where: "a" }], { thesis: "t", bands: [{ id: "ops", arc: "a", slides: [] }] });
  assert.match(missing.errors.join("\n"), /band docs is not in deck.json/);
});

test("empty dossier sets fail and deck bands retain non-dossier slides while checking known membership", () => {
  assert.match(checkStories([]).errors.join("\n"), /no story dossiers loaded/);
  const a = valid();
  const b = valid();
  b.id = "other-slide";
  b.band.id = "ops";
  const res = checkStories(
    [
      { story: a, where: "a" },
      { story: b, where: "b" },
    ],
    {
      thesis: "t",
      bands: [
        { id: "docs", arc: "a", slides: ["title-slide", "sample-slide", "other-slide"] },
        { id: "ops", arc: "b", slides: ["other-slide"] },
      ],
    }
  );
  assert.match(res.errors.join("\n"), /other-slide: listed in deck\.json band docs/);
  assert.match(res.warnings.join("\n"), /slide title-slide has no story dossier/);
  assert.doesNotMatch(res.errors.join("\n"), /title-slide/);
});

test("inventory tolerates malformed narrative patterns and defaults include a deck inventory", () => {
  const malformed = valid();
  malformed.narrative.patterns = "not-an-array";
  const result = checkStories([{ story: malformed, where: "malformed" }]);
  assert.match(result.errors.join("\n"), /narrative\.patterns must be/);
  assert.equal(result.inventory[0].patterns, "");
  const defaults = load(defaultPaths());
  assert.ok(defaults.deck, "default inputs discover the deck inventory");
  assert.ok(defaults.dossiers.length > 0, "default inputs load persisted dossiers");
});

test("default inputs skip a missing refresh/ folder next to the slides file", () => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-refresh-"));
  const layout = { slides: join(dir, "slides.md") };
  assert.deepEqual(defaultPaths(layout), []);
  assert.deepEqual(load(defaultPaths(layout)), { dossiers: [], deck: null, errors: [] });
  mkdirSync(join(dir, "refresh"));
  assert.deepEqual(defaultPaths(layout), [join(dir, "refresh")]);
});

test("persisted Markdown story blocks are extracted", () => {
  const md = '# Refresh\n\n## Story\n\n```json story\n{"id":"x"}\n```\n\n```json\n{"id":"ignored"}\n```\n';
  assert.deepEqual(extractStories(md), ['{"id":"x"}\n']);
});

test("shipped examples and persisted refresh stories pass", () => {
  for (const dir of [here("./examples/"), ...defaultPaths()]) {
    const loaded = load([dir]);
    const res = checkStories(loaded.dossiers, loaded.deck);
    assert.deepEqual([...loaded.errors, ...res.errors], [], dir);
  }
  assert.ok(load([here("./examples/")]).dossiers.length >= 3, "examples cover several workflows");
});

test("SKILL.md routes to the storytelling guides, which keep their research references", () => {
  assert.match(readFileSync(here("../SKILL.md"), "utf8"), /`storytelling\.md`/);
  const hub = readFileSync(here("../storytelling.md"), "utf8");
  for (const guide of new Set(hub.match(/story-[a-z]+\.md/g))) assert.ok(existsSync(here(`../${guide}`)), guide);
  const craft = readFileSync(here("../story-craft.md"), "utf8");
  for (const ref of ["classics.mit.edu/Aristotle/poetics", "10.1017/9781009208932.008", "resonatebook.com", "10.1109/TVCG.2010.179", "idl.uw.edu/papers/narrative", "10.1007/978-1-4419-8279-7", "mastersofscale.com/brian-chesky"])
    assert.ok(craft.includes(ref), ref);
});

const scores = (v = 2) => ({ perception: v, accuracy: v, memorability: v, accessibility: v, originality: v, performance: v });
const visual = () => {
  const d = valid();
  d.visualization = {
    takeaway: "Three in four doc fixes merge.",
    audience: "Contributors who know the docs.",
    data: "Per run: opened and merged PR counts over one month.",
    intent: ["part-to-whole"],
    patterns: ["accumulation"],
    inventory: "No unit chart among slides with metadata.",
  };
  d.concepts[0].visual = { techniques: ["bar-chart"], composition: "single", animation: "none", scores: scores() };
  d.concepts[1].visual = { techniques: ["unit-chart", "small-multiples"], composition: "sequential", animation: "progressive-reveal", scores: scores(3) };
  d.concepts[2].visual = { techniques: ["custom:tide-marks"], composition: "superposed", animation: "custom:ebb", scores: scores(1) };
  d.review.tests.diversity = "three technique sets and compositions";
  d.review.tests.encoding = "one square per PR keeps counts exact";
  return d;
};
const visualErrors = mutate => {
  const d = visual();
  mutate(d);
  return checkDossier(d).join("\n");
};

test("a dossier with a visualization exploration passes; without one nothing changes", () => {
  assert.deepEqual(checkDossier(visual()), []);
  assert.deepEqual(checkDossier(valid()), []);
  assert.match(visualErrors(d => (d.visualization.intent = ["vibes"])), /visualization\.intent\[\] must be from: comparison/);
  assert.match(visualErrors(d => (d.visualization.patterns = ["struggle"])), /visualization\.patterns\[\] must be from: contrast/);
  assert.match(visualErrors(d => (d.visualization.intent = [])), /visualization\.intent\[\] must be from/);
  assert.match(visualErrors(d => (d.visualization.patterns = [])), /visualization\.patterns\[\] must be from/);
  assert.match(visualErrors(d => delete d.visualization.audience), /visualization\.audience is required/);
  assert.match(visualErrors(d => (d.concepts[0].visual.techniques = ["radar"])), /unknown techniques "radar" in concepts\[0\]\.visual/);
  assert.match(visualErrors(d => (d.concepts[0].visual.composition = ["single"])), /concepts\[0\]\.visual\.composition must be one id/);
  assert.match(visualErrors(d => (d.concepts[0].visual.scores.performance = 4)), /concepts\[0\]\.visual: scores\.performance must be 0-3/);
  assert.match(visualErrors(d => delete d.concepts[2].visual), /visual block on at least three concepts/);
});

test("visualization concepts must differ in technique set or composition, not styling", () => {
  const distinct = /three materially different visualization concepts \(technique set or composition\); colour or styling changes do not count/;
  assert.match(
    visualErrors(d => (d.concepts[2].visual = { ...d.concepts[0].visual, animation: "morph", scores: scores(1) })),
    distinct
  );
  assert.match(
    visualErrors(d => (d.concepts[2].visual = { ...d.concepts[1].visual, techniques: ["small-multiples", "unit-chart"] })),
    distinct
  );
  assert.equal(
    visualErrors(d => (d.concepts[2].visual = { ...d.concepts[0].visual, composition: "juxtaposed" })),
    ""
  );
});

test("the selected visualization must be accurate and reviewed", () => {
  assert.match(visualErrors(d => (d.concepts[1].visual.scores.accuracy = 1)), /selected concept's visual scores\.accuracy must be at least 2/);
  assert.match(visualErrors(d => (d.concepts[1].visual.scores.accessibility = 0)), /selected concept's visual scores 0/);
  assert.match(
    visualErrors(d => {
      delete d.concepts[1].visual;
      d.concepts.push({ ...d.concepts[0], stars: 11, name: "Extra", metaphor: "orchards", visual: { ...d.concepts[0].visual, composition: "panels" } });
      delete d.concepts[3].selected;
    }),
    /selected concept needs a visual block/
  );
  assert.match(visualErrors(d => delete d.review.tests.diversity), /review\.tests\.diversity must record/);
  assert.match(visualErrors(d => (d.review.tests.encoding = "")), /review\.tests\.encoding must record/);
});

test("measured dossiers without a visualization exploration warn, persisted ones included", () => {
  const warn = /no visualization exploration recorded \(storytelling stage 5\)/;
  assert.match(checkStories([{ story: valid(), where: "a" }]).warnings.join("\n"), warn);
  assert.doesNotMatch(checkStories([{ story: visual(), where: "a" }]).warnings.join("\n"), warn);
  const persisted = valid();
  persisted.review.stage = "slide";
  const res = checkStories([{ story: persisted, where: "p", persisted: true }]);
  assert.match(res.warnings.join("\n"), warn);
  assert.deepEqual(res.errors, [], "a missing exploration never fails a persisted dossier");
  const illustrative = valid();
  illustrative.status = "illustrative";
  assert.doesNotMatch(checkStories([{ story: illustrative, where: "i" }]).warnings.join("\n"), warn);
});

test("slides.md Visualization is authoritative over the dossier's selected visual", () => {
  const md = (...viz) =>
    ["### Sample {#sample-slide}", "#### Summary", "S.", "#### Keywords", "k", "#### Captions", "- a", "- b", ...(viz.length ? ["#### Visualization", ...viz] : [])].join("\n");
  const check = (text, story = visual()) => checkVisualConsistency([{ story, where: "w" }], parseSlides(text));
  assert.deepEqual(check(md("slide-type: data", "techniques: small-multiples, unit-chart", "composition: sequential")), []);
  assert.match(check(md()).join("\n"), /w: slide #sample-slide has no Visualization field; slides\.md Visualization is authoritative for the implemented slide; update it or the dossier/);
  assert.match(check(md("techniques: unit-chart", "composition: sequential")).join("\n"), /disagrees with slide #sample-slide \(slide vs dossier: techniques unit-chart vs small-multiples\+unit-chart\)/);
  assert.match(check(md("techniques: unit-chart, small-multiples", "composition: panels")).join("\n"), /composition panels vs sequential/);
  assert.match(
    check(md("techniques: unit-chart, small-multiples", "composition: sequential", "animation: none, progressive-reveal")).join("\n"),
    /slide vs dossier: animation none vs progressive-reveal\)/
  );
  assert.deepEqual(check(md("techniques: unit-chart, small-multiples", "composition: sequential", "animation: progressive-reveal, none")), []);
  assert.deepEqual(check(md(), valid()), [], "dossiers without a visualization exploration are not compared");
});

const CLI = here("./check.mjs");
const run = (...args) => spawnSync(process.execPath, [CLI, ...args], { encoding: "utf8" });

test("--visuals prints only the visualization inventory; --json is parseable", () => {
  const slides = here("../build/fixtures/visual-slides.md");
  const tours = here("../build/fixtures/visual-tours.json");
  const md = run("--visuals", "--slides", slides, "--tours", tours);
  assert.equal(md.status, 0, md.stderr);
  assert.match(md.stdout, /^## Visualization inventory \(mode: editorial\)/);
  assert.match(md.stdout, /Coverage: 6 classified \(60%\), 2 partial \(20%\), 2 unclassified \(20%\) of 10 slides\./);
  assert.match(md.stdout, /\| short \| 3 \|/);
  assert.doesNotMatch(md.stdout, /story check:/);
  assert.match(md.stderr, /^warning: visual: #triage-flow, #triage-lanes repeat sankey/m);
  const json = run("--visuals", "--slides", slides, "--tours", tours, "--mode", "experimental", "--json");
  assert.equal(json.status, 0, json.stderr);
  const inv = JSON.parse(json.stdout);
  assert.equal(inv.mode, "experimental");
  assert.deepEqual(Object.keys(inv), ["mode", "total", "coverage", "frequency", "diversity", "unseen", "repetition", "tours", "warnings"]);
  assert.equal(run("--visuals", "--slides", slides, "--mode", "loud").status, 1);
  const both = run("--inventory", "--json", "--slides", slides, "--tours", tours);
  assert.equal(both.status, 0, both.stderr);
  assert.deepEqual(Object.keys(JSON.parse(both.stdout)), Object.keys(inv), "--inventory --json keeps stdout a single JSON document");
  assert.match(both.stderr, /^\| slide \| band \|/m);
  assert.match(both.stderr, /^story check: \d+ dossier/m);
  assert.equal(run("--visuals", "--slides").status, 1);
});
