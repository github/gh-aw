import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { loadLayout } from "./layout.js";
import { parseSlides, renderSlideIndex, slideParts } from "./slides.js";
import { KEYS, TECHNIQUES, THRESHOLDS, renderVisualInventory, visualInventory, visualTag } from "./visualization.js";

const here = p => fileURLToPath(new URL(p, import.meta.url));
const FIXTURE = readFileSync(here("./fixtures/visual-slides.md"), "utf8");
const TOURS = JSON.parse(readFileSync(here("./fixtures/visual-tours.json"), "utf8"));

// One slide with a Visualization field; the field starts on line 15.
const slide = (...viz) => ["### A {#a}", "", "#### Summary", "", "First.", "", "#### Keywords", "", "one", "", "#### Captions", "", "- c", "- d", "#### Visualization", ...viz].join("\n");
const parse = (...viz) => parseSlides(slide(...viz), "s.md")[0].visualization;

test("parses classified, partial and custom Visualization metadata in canonical key order", () => {
  assert.deepEqual(
    parse(
      "animation: progressive-reveal",
      "slide-type: data",
      "techniques: unit-chart, small-multiples",
      "analytical-intent: temporal, comparison",
      "narrative-pattern: accumulation",
      "composition: sequential",
      "devices: annotation",
      "continuity: same axis as #b on purpose"
    ),
    {
      "slide-type": "data",
      "analytical-intent": ["temporal", "comparison"],
      "narrative-pattern": ["accumulation"],
      techniques: ["unit-chart", "small-multiples"],
      composition: ["sequential"],
      animation: ["progressive-reveal"],
      devices: ["annotation"],
      continuity: "same axis as #b on purpose",
      status: "classified",
      missing: [],
    }
  );
  assert.deepEqual(parse("slide-type: data", "techniques: bar-chart"), { "slide-type": "data", techniques: ["bar-chart"], status: "partial", missing: ["analytical-intent", "narrative-pattern", "composition", "animation"] });
  assert.deepEqual(parse("slide-type: header"), { "slide-type": "header", status: "classified", missing: [] });
  assert.deepEqual(parse("techniques: custom:sediment-strata", "composition: custom:core-sample", "animation: custom:slow-settle"), {
    techniques: ["custom:sediment-strata"],
    composition: ["custom:core-sample"],
    animation: ["custom:slow-settle"],
    status: "partial",
    missing: ["slide-type"],
  });
  assert.deepEqual(parse("slide-type: code", "techniques: code-listing", "composition: single", "animation: none").status, "classified");
});

test("rejects malformed Visualization metadata with the offending line", () => {
  const cases = [
    [[], /s\.md:15: empty Visualization for "A"/],
    [["slide-type data"], /s\.md:16: Visualization for "A" must be "key: value" lines: slide-type data/],
    [["shape: bar"], new RegExp(`s\\.md:16: unknown Visualization key "shape" for "A" \\(expected ${KEYS.join(", ")}\\)`)],
    [["techniques: bar-chart", "techniques: map"], /s\.md:17: duplicate Visualization key "techniques" for "A" \(first on line 16\)/],
    [["techniques:"], /s\.md:16: empty Visualization techniques for "A"/],
    [["techniques: bar-chart,, map"], /s\.md:16: empty value in Visualization techniques for "A"/],
    [["devices: annotation, annotation"], /s\.md:16: duplicate Visualization devices "annotation" for "A"/],
    [["slide-type: chart"], /s\.md:16: unknown slide-type "chart" in Visualization for "A" \(expected one of data, diagram, concept, guide, code, header, title\)/],
    [["techniques: radar"], /s\.md:16: unknown techniques "radar" in Visualization for "A" \(expected one of bar-chart, .*, or custom:<kebab-name>\)/],
    [["devices: custom:glow"], /s\.md:16: unknown devices "custom:glow" in Visualization for "A" \(expected one of annotation, .*evidence-drill\)$/],
    [["techniques: custom:Bad_Name"], /s\.md:16: invalid custom name "custom:Bad_Name" in techniques in Visualization for "A" \(expected custom:<kebab-name>\)/],
    [["slide-type: data, code"], /s\.md:16: Visualization slide-type for "A" takes exactly one value, found 2/],
  ];
  for (const [viz, error] of cases) assert.throws(() => parse(...viz), error, String(error));
  assert.throws(() => parseSlides(slide("slide-type: data").replace("#### Captions", "#### Visualization\n\nslide-type: data\n\n#### Captions"), "s.md"), /duplicate field "Visualization"|must come before "Visualization"/);
  assert.throws(() => parseSlides(slide("slide-type: data").replace(/#### Visualization\n[^]*$/, "#### Extra\n\nx"), "s.md"), /unknown field "Extra" for "A" \(expected Frozen, Notes, Summary, Keywords, Captions, Visualization, Rank\)/);
});

test("slides without Visualization parse and index exactly as before", () => {
  const source = readFileSync(loadLayout().slides, "utf8");
  const slides = parseSlides(source);
  assert.ok(slides.length > 0);
  const firstSlide = source.split("\n").slice(0, slides[0].line - 1).join("\n").length;
  const withoutViz = source.slice(0, firstSlide) + source.slice(firstSlide).replace(/\n#### Visualization\n[^]*?(?=\n### |$)/g, "");
  const plainDeck = parseSlides(withoutViz);
  const unlined = (/** @type {any[]} */ list) => list.map(({ line, visualization, rank, ...rest }) => rest);
  assert.deepEqual(unlined(plainDeck), unlined(slides));
  for (const s of plainDeck) assert.ok(!("visualization" in s), s.id);
  assert.doesNotMatch(renderSlideIndex(plainDeck), /\[viz/);
  const annotated = slides.filter(s => "visualization" in s).map(s => s.id);
  assert.equal(renderSlideIndex(slides).split("\n").filter(l => /\[viz/.test(l)).length, annotated.length);
  const plain = parseSlides(slide("slide-type: data").replace(/#### Visualization\n[^]*$/, ""), "s.md");
  assert.deepEqual(plain, [{ id: "a", heading: "A", illustrative: false, summary: "First.", keywords: ["one"], captions: ["c", "d"], line: 1 }]);
  assert.equal(renderSlideIndex(plain), "  1. #a  A\n");
});

test("the slide index tags slides with metadata and JSON-LD stays unchanged", () => {
  const slides = parseSlides(FIXTURE);
  const index = renderSlideIndex(slides, "  ").split("\n");
  assert.equal(index[1], "    2. #band-intake  Intake  [band: intake]  [viz: header]");
  assert.equal(index[3], "    4. #queue-weekly  Weekdays split the queue  [viz: data · temporal+comparison · contrast · line-chart+small-multiples · juxtaposed · staged-transition · direct-labels]");
  assert.equal(index[4], "    5. #queue-sources  Where parcels come from");
  assert.equal(index[6], "    7. #triage-lanes  Triage lanes  [viz partial: diagram · sankey+swimlane]");
  assert.equal(visualTag(/** @type {any} */ (slides[7].visualization)), "viz: concept · custom:sediment-strata+illustration · nested · custom:slow-settle");
  const stripped = slides.map(({ visualization, ...rest }) => rest);
  assert.deepEqual(slideParts(slides, "https://example.com/t/"), slideParts(stripped, "https://example.com/t/"));
});

test("the inventory splits coverage and never counts unclassified slides", () => {
  const inv = visualInventory(parseSlides(FIXTURE), { tours: TOURS });
  assert.equal(inv.mode, "editorial");
  assert.equal(inv.total, 10);
  assert.deepEqual(inv.coverage, {
    classified: ["title-card", "band-intake", "queue-growth", "queue-weekly", "triage-flow", "review-strata"],
    partial: [
      { id: "triage-lanes", missing: ["composition", "animation"] },
      { id: "open-questions", missing: ["slide-type", "composition", "animation"] },
    ],
    unclassified: ["queue-sources", "closing-notes"],
  });
  assert.deepEqual(inv.frequency.techniques.slice(0, 2), [
    { id: "line-chart", count: 2, slides: ["queue-growth", "queue-weekly"] },
    { id: "sankey", count: 2, slides: ["triage-flow", "triage-lanes"] },
  ]);
  assert.deepEqual(
    inv.frequency.primary.map(f => [f.id, f.count]),
    [
      ["line-chart", 2],
      ["sankey", 2],
      ["custom:sediment-strata", 1],
      ["table", 1],
    ]
  );
  assert.deepEqual(inv.diversity.primary, { observed: 6, distinct: 4, top: "line-chart", topShare: 0.333 });
  assert.deepEqual([inv.unseen.techniques.recorded, inv.unseen.techniques.unknown], [6, 2]);
  assert.deepEqual([inv.unseen["narrative-pattern"].recorded, inv.unseen["narrative-pattern"].unknown], [2, 6]);
  assert.ok(inv.unseen.techniques.ids.includes("bar-chart") && !inv.unseen.techniques.ids.includes("sankey"));
  assert.equal(inv.unseen.techniques.ids.length, TECHNIQUES.length - 7, "seven canonical techniques have an example; custom ones are not in the vocabulary");
  assert.match(inv.warnings.join("\n"), /2 of 10 slides unclassified: frequencies and repetition are lower bounds; missing metadata is not evidence a technique is unused/);
  assert.deepEqual(JSON.parse(JSON.stringify(inv)), inv);
});

test("adjacent repeats form runs, unclassified slides break them and continuity excuses them", () => {
  const inv = visualInventory(parseSlides(FIXTURE));
  assert.deepEqual(inv.repetition.pairs, [
    { a: "queue-growth", b: "queue-weekly", technique: "line-chart", sharedComposition: false, sharedNarrative: false, continuity: "same axis as the previous slide so the weekday split reads as a zoom" },
    { a: "triage-flow", b: "triage-lanes", technique: "sankey", sharedComposition: false, sharedNarrative: false },
  ]);
  assert.deepEqual(inv.repetition.runs, [
    { technique: "line-chart", slides: ["queue-growth", "queue-weekly"] },
    { technique: "sankey", slides: ["triage-flow", "triage-lanes"] },
  ]);
  const repeats = inv.warnings.filter(w => / repeat /.test(w));
  assert.deepEqual(repeats, ["#triage-flow, #triage-lanes repeat sankey as the primary technique; vary it or record `continuity:` on the later slide"]);
  // queue-sources is unclassified: the line-chart run cannot reach triage-flow even when it uses a line chart too.
  const bridged = parseSlides(FIXTURE.replace("techniques: sankey\ncomposition: single", "techniques: line-chart\ncomposition: single"));
  assert.ok(!visualInventory(bridged).repetition.pairs.some(p => p.a === "queue-weekly" || p.a === "queue-sources"));
  assert.ok(!visualInventory(parseSlides(FIXTURE), { mode: "analytical" }).warnings.some(w => / repeat /.test(w)), "analytical needs a run of 3");
});

test("dominance thresholds follow the mode", () => {
  const slides = parseSlides(FIXTURE);
  const dominance = mode => visualInventory(slides, { mode }).warnings.filter(w => /primary technique .* leads/.test(w));
  assert.deepEqual(dominance("editorial"), [], `2 of 6 is below ${THRESHOLDS.editorial.dominance}`);
  assert.deepEqual(dominance("analytical"), []);
  assert.deepEqual(dominance("experimental"), ["primary technique line-chart leads 2 of 6 slides with metadata (33%), above the experimental limit of 25%; vary techniques"]);
  assert.throws(() => visualInventory(slides, { mode: "loud" }), /visualization mode "loud" is not one of analytical, editorial, experimental/);
});

test("tours report coverage, unknown ids and their own repetition", () => {
  const inv = visualInventory(parseSlides(FIXTURE), { tours: { ...TOURS, flat: ["triage-flow", "triage-lanes", "queue-growth", "queue-weekly", "open-questions"] } });
  const [intake, short, flat] = inv.tours;
  assert.deepEqual(intake, {
    name: "intake",
    slides: 6,
    classified: 4,
    partial: 1,
    unclassified: 1,
    unknown: [],
    distinctTechniques: 5,
    primaryTechniques: [
      { id: "line-chart", count: 2 },
      { id: "sankey", count: 2 },
    ],
    repetition: inv.repetition.pairs,
  });
  assert.deepEqual(short.unknown, ["missing-slide"]);
  assert.equal(flat.repetition.length, 2);
  assert.match(inv.warnings.join("\n"), /tour "short" names unknown slide ids: missing-slide/);
  assert.doesNotMatch(inv.warnings.join("\n"), /tour "flat": .*vary techniques/, "3 primaries over 5 slides is varied enough");
  const dull = visualInventory(parseSlides(FIXTURE), { tours: { dull: ["queue-growth", "queue-weekly", "triage-flow", "triage-lanes"] } });
  assert.doesNotMatch(dull.warnings.join("\n"), /tour "dull"/, "2 primaries over 4 slides is half");
  const loop = visualInventory(parseSlides(FIXTURE), { tours: { loop: ["queue-growth", "queue-weekly", "queue-growth", "queue-weekly"] } });
  assert.match(loop.warnings.join("\n"), /tour "loop": 4 slides with metadata use only 1 primary technique; vary techniques along the tour/);
  const gap = visualInventory(parseSlides(FIXTURE), { tours: { gap: ["queue-growth", "missing-slide", "queue-weekly"] } });
  assert.deepEqual(gap.tours[0].repetition, [], "an unknown id between matching slides breaks tour repetition");
  assert.deepEqual(gap.tours[0].unknown, ["missing-slide"]);
});

test("the Markdown inventory states coverage and says nothing can be inferred without metadata", () => {
  const md = renderVisualInventory(visualInventory(parseSlides(FIXTURE), { tours: TOURS }));
  assert.match(md, /Coverage: 6 classified \(60%\), 2 partial \(20%\), 2 unclassified \(20%\) of 10 slides\./);
  assert.match(md, /\| line-chart \| 2 \| 2 \| #queue-growth, #queue-weekly \|/);
  assert.match(md, /#open-questions missing: slide-type, composition, animation/);
  assert.match(md, /No example among 6 slides recording techniques \(2 slides unknown\): bar-chart/);
  assert.match(md, /No example among 2 slides recording narrative patterns \(6 slides unknown\): reveal/);
  assert.match(md, /\| intake \| 6 \| 4 \| 1 \| 1 \| 5 \|/);
  const none = parseSlides(FIXTURE.replace(/#### Visualization\n[^#]*/g, ""));
  const empty = renderVisualInventory(visualInventory(none));
  assert.match(empty, /Coverage: 0 classified \(0%\), 0 partial \(0%\), 10 unclassified \(100%\) of 10 slides\./);
  assert.match(empty, /No slide has Visualization metadata yet \(10 unclassified\): nothing can be inferred about technique use\./);
  assert.doesNotMatch(empty, /### Techniques|No example among/);
});

test("partial slides without techniques count as unknown, not as evidence a technique is unused", () => {
  const data = (id, techniques) => ["### " + id + " {#" + id + "}", "", "#### Summary", "", "Summary " + id + ".", "", "#### Keywords", "", "k" + id, "", "#### Captions", "", "- c", "- d", "", "#### Visualization", "", "slide-type: data", ...(techniques ? ["techniques: " + techniques] : []), ""].join("\n");
  const inv = visualInventory(parseSlides([data("a", "bar-chart"), data("b"), data("c")].join("\n"), "s.md"));
  assert.deepEqual([inv.unseen.techniques.recorded, inv.unseen.techniques.unknown], [1, 2]);
  assert.match(renderVisualInventory(inv), /No example among 1 slides recording techniques \(2 slides unknown\)/);
});

test("an indented Visualization line continues the previous key", () => {
  const v = parse("slide-type: data", "continuity: shares the unit grid with the previous", "  slide so the counts compare");
  assert.equal(v.continuity, "shares the unit grid with the previous slide so the counts compare");
  assert.deepEqual(parse("slide-type: diagram", "techniques: sankey,", "  swimlane").techniques, ["sankey", "swimlane"]);
});
