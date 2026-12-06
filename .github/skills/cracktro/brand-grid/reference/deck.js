// Brand Grid reference deck: one slide per scale (8 to 5,000 brands) plus alternative entrance, rotation and exit
// choreographies and a local-override example. Slides show logos only (no numbers, no text): space and
// turnover carry the scale, each brand is one customer. Every brand is fictional (BrandGrid.synthetic), labelled in the notes, the intro
// slide and the accessible name: none of this is a customer endorsement. Serve the skill folder and open
// brand-grid/reference/ (see ../../brand-grid.md, Reference slides); lab.html compares presets side by side.
(() => {
  const BG = window.CracktroBrandGrid;
  const { h } = window.CracktroDeck;
  const POOL = BG.synthetic(5000, { seed: 42 });
  // Inline SVG (rendered through an <img>, never parsed into the page) so strict mode can audit every painted colour:
  // the root paints nothing and each shape sets its own colour; the white knockout stroke is an approved colour.
  const OVERRIDE = {
    ...POOL[0],
    svg:
      '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 260 100" width="100%" height="100%" fill="none" aria-hidden="true">' +
      '<rect x="0" y="10" width="80" height="80" rx="18" fill="#0969DA"/>' +
      '<path d="M20 50h40M40 30v40" stroke="#FFFFFF" stroke-width="10" stroke-linecap="round"/>' +
      '<path d="M110 20l30 30-30 30M160 20l30 30-30 30M210 20l30 30-30 30" stroke="#0969DA" stroke-width="14" stroke-linecap="round" stroke-linejoin="round"/>' +
      "</svg>",
    src: undefined,
    aspect: 2.6,
    name: "Override mark (synthetic, local SVG override)",
  };
  // the local artwork has its own aspect, so its (synthetic) registry variant is re-declared to match
  OVERRIDE.meta = { ...POOL[0].meta, variants: [{ ...POOL[0].meta.variants[0], aspect: 2.6, colors: { status: "verified", fills: ["#0969DA", "#FFFFFF"] } }] };
  OVERRIDE.fill = "#0969da";
  const make = (n, extra = {}) => {
    const local = extra.local || POOL;
    return BG.slide({
      brands: local.slice(0, n).map(b => b.id),
      local,

      group: extra.group,
      notes: `Synthetic demonstration data: ${n} fictional brands (one customer each). ${extra.notes || ""}`.trim(),
      seed: 7,
      ...extra.options,
    });
  };
  const SIZES = [8, 16, 32, 64, 128, 256, 512, 1024, 2048, 5000];
  const slides = [];
  slides.push({
    group: "intro",
    notes: "Synthetic demonstration data only.",
    el: h(
      "section",
      { class: "slide bgr" },
      h("h1", {}, "Brand Grid reference"),
      h("p", {}, "Synthetic demonstration data: fictional brands, one customer each."),
      h("p", {}, "⌥→ next slide, → / Space steps: final reveal, then departure.")
    ),
  });
  // Concept-slide template (The factory mindset): every Brand Grid slide is its own header-less solo row on a
  // light, gridless band; BG.theme() makes that band pure white, so the whole viewport is #FFFFFF.
  const solo = { intro: "Brand Grid" };
  const themes = {};
  const row = (id, label) => ((solo[id] = label), (themes[id] = BG.theme()), id);
  for (const n of SIZES) {
    const s = make(n, { group: row(`scale-${n}`, `${n} brands`), notes: "Default choreography: universe entrance, mode rotation, cascade exit." });
    s.notes += ` Auto: ${s.plan.recommendation.label.toLowerCase()}, ${s.plan.capacity.capacity} fit at once.`;
    s.label = `${n} brands`;
    slides.push(s);
  }
  const ALT = [
    ["Entrance: rows", { entrance: "rows" }],
    ["Entrance: scatter", { entrance: "scatter" }],
    ["Rotation: columns", { rotation: "columns" }],
    ["Rotation: scatter", { rotation: "scatter" }],
    ["Rotation: anchors + cohorts", { rotation: "cohorts", anchors: POOL.slice(0, 4).map(b => b.id) }],
    ["Exit: reverse expansion", { exit: "reverse" }],
    ["Exit: regional collapse", { exit: "collapse" }],
    ["Exit: sweep", { exit: "sweep" }],
  ];
  ALT.forEach(([title, options], i) => slides.push(Object.assign(make(256, { group: row(`alt-${i + 1}`, title), options, notes: title }), { label: title })));
  slides.push(
    Object.assign(
      make(24, {
        group: row("override", "Local override"),
        local: [OVERRIDE, ...POOL.slice(1)],
        notes: "Local override: a local SVG replaces the first brand's artwork. Local assets take precedence over upstream and generated artwork under the same id.",
      }),
      { label: "Local override" }
    )
  );
  window.CracktroDeck.create({
    width: 1920,
    height: 1080,
    css: `.bgr { display: grid; place-content: center; text-align: center; color: #f0f6fc; font: 400 34px/1.4 var(--sans); }
      .bgr h1 { margin: 0 0 24px; font: 700 96px/1 var(--display); } .bgr p { margin: 0; color: #9198a1; }`,
    slides,
    solo,
    themes,
    type: {
      sans: '"Mona Sans", -apple-system, "Segoe UI", sans-serif',
      mono: '"Monaspace Neon", ui-monospace, Menlo, monospace',
      width: 100,
      faces: [
        { family: "Mona Sans", src: 'url("../../engine/fonts/MonaSansVF.woff2") format("woff2")', weight: "200 900", stretch: "100% 125%", display: "block" },
        { family: "Monaspace Neon", src: 'url("../../engine/fonts/MonaspaceNeonVF.woff") format("woff")', weight: "200 800", display: "block" },
      ],
    },
  });
  // Validation reports for the author (and the visual tests): every slide must validate.
  // Lazy: validating a 5,000-brand plan costs about 1 s, so it runs only when read.
  Object.defineProperty(window, "BrandGridReports", {
    configurable: true,
    get: () =>
      slides
        .filter(s => s.plan)
        .map(s => ({ title: s.label, ok: s.report.ok, errors: s.report.errors.length, mode: s.plan.mode, capacity: s.plan.capacity.capacity, planMs: s.plan.planMs, validateMs: s.report.stats.ms, duration: s.plan.duration })),
  });
})();
