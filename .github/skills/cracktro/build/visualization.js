// Cracktro visualization vocabulary (single source): the slides file's optional `#### Visualization` field (slides.js),
// the visualization inventory (story/check.mjs --visuals) and story dossiers' visualization exploration (story/check.mjs).
// Dependency-free; every result is plain JSON so agents can read it.

const freeze = (/** @type {string[]} */ ids) => Object.freeze(ids);

export const SLIDE_TYPES = freeze(["data", "diagram", "concept", "guide", "code", "header", "title"]);
export const ANALYTICAL_INTENTS = freeze(["comparison", "ranking", "distribution", "correlation", "part-to-whole", "temporal", "flow", "hierarchy", "uncertainty", "spatial"]);
export const NARRATIVE_PATTERNS = freeze(["contrast", "reveal", "accumulation", "transformation", "journey", "anomaly", "contextualization", "rhythm", "overview-to-detail"]);
export const TECHNIQUES = freeze([
  "bar-chart",
  "dot-plot",
  "slope-chart",
  "dumbbell",
  "bump-chart",
  "histogram",
  "strip-plot",
  "beeswarm",
  "box-plot",
  "quantile-dotplot",
  "hops",
  "interval-plot",
  "scatter-plot",
  "connected-scatter",
  "line-chart",
  "area-chart",
  "sparkline",
  "timeline",
  "calendar-heatmap",
  "heatmap",
  "stacked-bar",
  "waterfall",
  "treemap",
  "pie-chart",
  "unit-chart",
  "sankey",
  "funnel",
  "flow-diagram",
  "swimlane",
  "network-graph",
  "tree-diagram",
  "map",
  "small-multiples",
  "big-number",
  "table",
  "data-comic",
  "code-listing",
  "illustration",
]);
export const COMPOSITIONS = freeze(["single", "juxtaposed", "superposed", "sequential", "nested", "panels", "dashboard"]);
export const ANIMATIONS = freeze(["none", "progressive-reveal", "staged-transition", "morph", "playhead", "semantic-zoom", "outcome-loop", "ambient"]);
export const DEVICES = freeze(["annotation", "highlight", "direct-labels", "reference-line", "pictograms", "perspective", "predict-reveal", "evidence-drill"]);
export const VISUAL_SCORES = freeze(["perception", "accuracy", "memorability", "accessibility", "originality", "performance"]);
export const VISUALIZATION_MODES = freeze(["analytical", "editorial", "experimental"]);
export const DEFAULT_MODE = "editorial";
// Field keys in canonical order.
export const KEYS = freeze(["slide-type", "analytical-intent", "narrative-pattern", "techniques", "composition", "animation", "devices", "continuity"]);

/** @type {Readonly<Record<string, readonly string[]>>} */
export const VOCABULARY = Object.freeze({
  "slide-type": SLIDE_TYPES,
  "analytical-intent": ANALYTICAL_INTENTS,
  "narrative-pattern": NARRATIVE_PATTERNS,
  techniques: TECHNIQUES,
  composition: COMPOSITIONS,
  animation: ANIMATIONS,
  devices: DEVICES,
});
// Keys that accept a bespoke `custom:<kebab-name>` value.
export const CUSTOM_KEYS = freeze(["techniques", "composition", "animation"]);
// Soft-penalty thresholds per mode: `run` adjacent slides sharing a primary technique, `dominance` share of one primary technique.
export const THRESHOLDS = Object.freeze({
  analytical: Object.freeze({ run: 3, dominance: 0.5 }),
  editorial: Object.freeze({ run: 2, dominance: 0.34 }),
  experimental: Object.freeze({ run: 2, dominance: 0.25 }),
});
// Dominance is only judged on at least this many non-header slides with metadata.
export const DOMINANCE_SAMPLE = 6;

const KEBAB = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;
const LINE = /^\s*([^:]*?)\s*:\s*(.*?)\s*$/;
const HEADER_TYPES = new Set(["header", "title"]);
const LIST_KEYS = KEYS.filter(key => key !== "slide-type" && key !== "continuity");
const BASE = ["techniques", "composition", "animation"];
const DATA = ["analytical-intent", "narrative-pattern", ...BASE];

/**
 * Why `value` is not a valid id for `key`, or "" when it is (`custom:<kebab-name>` where CUSTOM_KEYS allow it).
 * @param {string} key a KEYS entry other than continuity
 * @param {unknown} value
 * @param {string} [where] context after the key, e.g. ` in Visualization for "A"`
 */
export function vocabularyError(key, value, where = "") {
  const ids = VOCABULARY[key];
  if (typeof value !== "string" || !value) return `empty ${key} value${where}`;
  if (ids.includes(value)) return "";
  const custom = CUSTOM_KEYS.includes(key);
  if (custom && value.startsWith("custom:")) return KEBAB.test(value.slice(7)) ? "" : `invalid custom name "${value}" in ${key}${where} (expected custom:<kebab-name>)`;
  return `unknown ${key} "${value}"${where} (expected one of ${ids.join(", ")}${custom ? ", or custom:<kebab-name>" : ""})`;
}

/** Required keys for a slide type; an unknown or absent type also needs slide-type. @param {string | undefined} type */
export const requiredKeys = type => (type && HEADER_TYPES.has(type) ? ["slide-type"] : type === "data" ? ["slide-type", ...DATA] : ["slide-type", ...BASE]);

/** Header and title slides are exempt from repetition and dominance. @param {Visualization | undefined} v */
export const isHeaderType = v => !!v && HEADER_TYPES.has(/** @type {string} */ (v["slide-type"]));

/**
 * @typedef {{ "slide-type"?: string, "analytical-intent"?: string[], "narrative-pattern"?: string[], techniques?: string[], composition?: string[], animation?: string[], devices?: string[], continuity?: string, status: "classified" | "partial", missing: string[] }} Visualization
 */

/**
 * Parses a slide's `#### Visualization` field: `key: value` lines (lists comma-separated, primary first; `slide-type` one
 * value; `continuity` free text). Errors go through `fail(lineIndex, message)` so they carry `source:line:`.
 * @param {{ index: number, text: string }[]} lines
 * @param {{ fail: (index: number, message: string) => never, heading: string, index: number }} context `index` is the field heading's line
 * @returns {Visualization}
 */
export function parseVisualization(lines, { fail, heading, index }) {
  const label = `"${heading}"`;
  if (!lines.length) fail(index, `empty Visualization for ${label} (expected "key: value" lines: ${KEYS.join(", ")})`);
  /** @type {Map<string, { index: number, value: string }>} */
  const raw = new Map();
  /** @type {string | undefined} */
  let last;
  for (const line of lines) {
    // An indented line continues the previous key's value, like other wrapped fields.
    if (last && /^\s/.test(line.text) && line.text.trim()) {
      const entry = /** @type {{ index: number, value: string }} */ (raw.get(last));
      entry.value = `${entry.value} ${line.text.trim()}`;
      continue;
    }
    const match = LINE.exec(line.text);
    if (!match || !match[1]) fail(line.index, `Visualization for ${label} must be "key: value" lines: ${line.text.trim()}`);
    const [, key, value] = /** @type {RegExpExecArray} */ (match);
    if (!KEYS.includes(key)) fail(line.index, `unknown Visualization key "${key}" for ${label} (expected ${KEYS.join(", ")})`);
    if (raw.has(key)) fail(line.index, `duplicate Visualization key "${key}" for ${label} (first on line ${/** @type {{ index: number }} */ (raw.get(key)).index + 1})`);
    if (!value) fail(line.index, `empty Visualization ${key} for ${label}`);
    raw.set(key, { index: line.index, value });
    last = key;
  }
  /** @type {Record<string, string | string[]>} */
  const out = {};
  for (const key of KEYS) {
    const entry = raw.get(key);
    if (!entry) continue;
    if (key === "continuity") {
      out[key] = entry.value;
      continue;
    }
    const values = entry.value.split(",").map(v => v.trim());
    if (values.some(v => !v)) fail(entry.index, `empty value in Visualization ${key} for ${label} (a non-empty, comma-separated list)`);
    const seen = new Set();
    for (const value of values) {
      if (seen.has(value)) fail(entry.index, `duplicate Visualization ${key} "${value}" for ${label}`);
      seen.add(value);
      const error = vocabularyError(key, value, ` in Visualization for ${label}`);
      if (error) fail(entry.index, error);
    }
    if (key === "slide-type") {
      if (values.length !== 1) fail(entry.index, `Visualization slide-type for ${label} takes exactly one value, found ${values.length}`);
      out[key] = values[0];
    } else out[key] = values;
  }
  const missing = requiredKeys(/** @type {string | undefined} */ (out["slide-type"])).filter(key => !(key in out));
  return /** @type {Visualization} */ ({ ...out, status: missing.length ? "partial" : "classified", missing });
}

/**
 * One-line slide-index tag: `viz: data · temporal+comparison · accumulation · unit-chart+small-multiples · sequential · progressive-reveal`.
 * @param {Visualization} v
 */
export function visualTag(v) {
  const parts = KEYS.filter(key => key !== "continuity" && v[/** @type {keyof Visualization} */ (key)] !== undefined).map(key => {
    const value = v[/** @type {keyof Visualization} */ (key)];
    return Array.isArray(value) ? value.join("+") : String(value);
  });
  return `viz${v.status === "partial" ? " partial" : ""}: ${parts.join(" · ")}`;
}

/** @param {string | undefined} mode */
export function visualizationMode(mode) {
  if (!mode) return DEFAULT_MODE;
  if (!VISUALIZATION_MODES.includes(mode)) throw new Error(`cracktro: layout visualization "${mode}" is not one of ${VISUALIZATION_MODES.join(", ")}`);
  return /** @type {"analytical" | "editorial" | "experimental"} */ (mode);
}

/** @typedef {{ id: string, visualization?: Visualization }} VisualSlide */

const primaryOf = (/** @type {VisualSlide} */ s) => s.visualization?.techniques?.[0];
// Adjacent slides that repeat a primary technique: both have metadata, neither is a header or title.
const repeats = (/** @type {VisualSlide | undefined} */ a, /** @type {VisualSlide | undefined} */ b) =>
  !!a?.visualization && !!b?.visualization && !isHeaderType(a.visualization) && !isHeaderType(b.visualization) && !!primaryOf(a) && primaryOf(a) === primaryOf(b);
const count = (/** @type {Map<string, string[]>} */ map, /** @type {string} */ id, /** @type {string} */ slide) => map.set(id, [...(map.get(id) ?? []), slide]);
const ranked = (/** @type {Map<string, string[]>} */ map) =>
  [...map]
    .map(([id, slides]) => ({ id, count: slides.length, slides }))
    .sort((a, b) => b.count - a.count || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
const share = (/** @type {number} */ n, /** @type {number} */ d) => (d ? Math.round((n / d) * 1000) / 1000 : 0);
const pct = (/** @type {number} */ n, /** @type {number} */ d) => `${d ? Math.round((n / d) * 100) : 0}%`;
const pair = (/** @type {VisualSlide} */ a, /** @type {VisualSlide} */ b) => {
  const [va, vb] = /** @type {[Visualization, Visualization]} */ ([a.visualization, b.visualization]);
  return {
    a: a.id,
    b: b.id,
    technique: /** @type {string} */ (primaryOf(a)),
    sharedComposition: !!va.composition?.[0] && va.composition[0] === vb.composition?.[0],
    sharedNarrative: !!va["narrative-pattern"]?.[0] && va["narrative-pattern"][0] === vb["narrative-pattern"]?.[0],
    ...(vb.continuity ? { continuity: vb.continuity } : {}),
  };
};

/**
 * Agent-readable visualization diversity analysis of a parsed slide list (deck order). Counts only slides with
 * Visualization metadata; unclassified slides are reported, never treated as evidence of anything.
 * @param {VisualSlide[]} slides
 * @param {{ tours?: Record<string, string[]>, mode?: string }} [options]
 */
export function visualInventory(slides, { tours = {}, mode = DEFAULT_MODE } = {}) {
  if (!VISUALIZATION_MODES.includes(mode)) throw new Error(`cracktro: visualization mode "${mode}" is not one of ${VISUALIZATION_MODES.join(", ")}`);
  const limit = THRESHOLDS[/** @type {keyof typeof THRESHOLDS} */ (mode)];
  const meta = slides.filter(s => s.visualization);
  const coverage = {
    classified: meta.filter(s => s.visualization?.status === "classified").map(s => s.id),
    partial: meta.filter(s => s.visualization?.status === "partial").map(s => ({ id: s.id, missing: [.../** @type {Visualization} */ (s.visualization).missing] })),
    unclassified: slides.filter(s => !s.visualization).map(s => s.id),
  };

  /** @type {Record<string, { id: string, count: number, slides: string[] }[]>} */
  const frequency = {};
  /** @type {Record<string, { observed: number, distinct: number, top: string | null, topShare: number }>} */
  const diversity = {};
  for (const key of ["slide-type", ...LIST_KEYS, "primary"]) {
    /** @type {Map<string, string[]>} */
    const map = new Map();
    let observed = 0;
    for (const s of meta) {
      const v = /** @type {Visualization} */ (s.visualization);
      const values = key === "primary" ? (v.techniques ? [v.techniques[0]] : []) : key === "slide-type" ? (v["slide-type"] ? [v["slide-type"]] : []) : /** @type {string[] | undefined} */ (v[/** @type {keyof Visualization} */ (key)]) ?? [];
      if (values.length) observed++;
      for (const value of values) count(map, value, s.id);
    }
    frequency[key] = ranked(map);
    const top = frequency[key][0];
    diversity[key] = { observed, distinct: map.size, top: top?.id ?? null, topShare: share(top?.count ?? 0, observed) };
  }

  const seen = (/** @type {string} */ key) => new Set(frequency[key].map(f => f.id));
  // Per key: only slides that record it are evidence; every other non-header slide is unknown for that key.
  const unseenFor = (/** @type {string} */ key, /** @type {readonly string[]} */ vocabulary) => {
    const recorded = slides.filter(s => s.visualization && key in s.visualization).length;
    const unknown = slides.filter(s => !(s.visualization && key in s.visualization) && !HEADER_TYPES.has(String(s.visualization?.["slide-type"] ?? ""))).length;
    return { recorded, unknown, ids: vocabulary.filter(id => !seen(key).has(id)) };
  };
  const unseen = {
    techniques: unseenFor("techniques", TECHNIQUES),
    "narrative-pattern": unseenFor("narrative-pattern", NARRATIVE_PATTERNS),
  };

  const pairs = [];
  /** @type {{ technique: string, slides: string[] }[]} */
  const runs = [];
  /** @type {string[][]} */
  const unexcused = [];
  /** @type {string[] | null} */
  let run = null;
  /** @type {string[] | null} */
  let bare = null;
  for (let i = 1; i < slides.length; i++) {
    const [a, b] = [slides[i - 1], slides[i]];
    if (!repeats(a, b)) {
      run = bare = null;
      continue;
    }
    pairs.push(pair(a, b));
    if (!run) runs.push({ technique: /** @type {string} */ (primaryOf(a)), slides: (run = [a.id]) });
    run.push(b.id);
    if (b.visualization?.continuity) bare = null;
    else {
      if (!bare) unexcused.push((bare = [a.id]));
      bare.push(b.id);
    }
  }

  const warnings = [];
  for (const ids of unexcused)
    if (ids.length >= limit.run) {
      const technique = primaryOf(/** @type {VisualSlide} */ (slides.find(s => s.id === ids[0])));
      warnings.push(`${ids.map(id => `#${id}`).join(", ")} repeat ${technique} as the primary technique; vary it or record \`continuity:\` on the later slide${ids.length > 2 ? "s" : ""}`);
    }
  const body = meta.filter(s => !isHeaderType(s.visualization) && primaryOf(s));
  /** @type {Map<string, string[]>} */
  const primaries = new Map();
  for (const s of body) count(primaries, /** @type {string} */ (primaryOf(s)), s.id);
  const [dominant] = ranked(primaries);
  if (body.length >= DOMINANCE_SAMPLE && dominant && dominant.count / body.length > limit.dominance)
    warnings.push(`primary technique ${dominant.id} leads ${dominant.count} of ${body.length} slides with metadata (${pct(dominant.count, body.length)}), above the ${mode} limit of ${Math.round(limit.dominance * 100)}%; vary techniques`);

  const byId = new Map(slides.map(s => [s.id, s]));
  const tourList = Object.entries(tours).map(([name, ids]) => {
    const known = ids.filter(id => byId.has(id)).map(id => /** @type {VisualSlide} */ (byId.get(id)));
    /** @type {Map<string, string[]>} */
    const tourPrimaries = new Map();
    const techniques = new Set();
    for (const s of known) {
      if (s.visualization && !isHeaderType(s.visualization) && primaryOf(s)) count(tourPrimaries, /** @type {string} */ (primaryOf(s)), s.id);
      for (const t of s.visualization?.techniques ?? []) techniques.add(t);
    }
    const repetition = [];
    // Adjacency follows the tour as listed: an unknown id, like an unclassified slide, breaks repetition.
    for (let i = 1; i < ids.length; i++) {
      const [a, b] = [byId.get(ids[i - 1]), byId.get(ids[i])];
      if (repeats(a, b)) repetition.push(pair(/** @type {VisualSlide} */ (a), /** @type {VisualSlide} */ (b)));
    }
    const tour = {
      name,
      slides: ids.length,
      classified: known.filter(s => s.visualization?.status === "classified").length,
      partial: known.filter(s => s.visualization?.status === "partial").length,
      unclassified: known.filter(s => !s.visualization).length,
      unknown: ids.filter(id => !byId.has(id)),
      distinctTechniques: techniques.size,
      primaryTechniques: ranked(tourPrimaries).map(({ id, count }) => ({ id, count })),
      repetition,
    };
    if (tour.unknown.length) warnings.push(`tour "${name}" names unknown slide ids: ${tour.unknown.join(", ")}`);
    const varied = [...tourPrimaries.values()].reduce((n, list) => n + list.length, 0);
    if (varied >= 4 && tourPrimaries.size < varied / 2) warnings.push(`tour "${name}": ${varied} slides with metadata use only ${tourPrimaries.size} primary technique${tourPrimaries.size === 1 ? "" : "s"}; vary techniques along the tour`);
    return tour;
  });

  if (coverage.unclassified.length)
    warnings.push(`${coverage.unclassified.length} of ${slides.length} slides unclassified: frequencies and repetition are lower bounds; missing metadata is not evidence a technique is unused`);
  return { mode, total: slides.length, coverage, frequency, diversity, unseen, repetition: { pairs, runs }, tours: tourList, warnings };
}

/** @typedef {ReturnType<typeof visualInventory>} VisualInventory */

const cell = (/** @type {unknown} */ v) => String(v).replace(/\|/g, "\\|").replace(/\r?\n/g, " ");
const examples = (/** @type {string[]} */ ids) => ids.slice(0, 5).map(id => `#${id}`).join(", ") + (ids.length > 5 ? ` (+${ids.length - 5})` : "");
const TITLES = /** @type {const} */ ([
  ["narrative-pattern", "Narrative patterns"],
  ["analytical-intent", "Analytical intents"],
  ["composition", "Composition"],
  ["animation", "Animation"],
  ["devices", "Devices"],
  ["slide-type", "Slide types"],
]);

/**
 * Compact Markdown of a visualInventory result for agents.
 * @param {VisualInventory} inv
 */
export function renderVisualInventory(inv) {
  const { classified, partial, unclassified } = inv.coverage;
  const withMeta = classified.length + partial.length;
  const out = [
    `## Visualization inventory (mode: ${inv.mode})`,
    "",
    `Coverage: ${classified.length} classified (${pct(classified.length, inv.total)}), ${partial.length} partial (${pct(partial.length, inv.total)}), ${unclassified.length} unclassified (${pct(unclassified.length, inv.total)}) of ${inv.total} slides.`,
  ];
  const list = (/** @type {string} */ title, /** @type {string[]} */ items) => items.length && out.push("", `### ${title}`, "", ...items);
  if (!withMeta) out.push("", `No slide has Visualization metadata yet (${unclassified.length} unclassified): nothing can be inferred about technique use.`);
  else {
    const primary = new Map(inv.frequency.primary.map(f => [f.id, f.count]));
    list("Techniques", ["| technique | count | primary | slides |", "|---|---|---|---|", ...inv.frequency.techniques.map(f => `| ${f.id} | ${f.count} | ${primary.get(f.id) ?? 0} | ${examples(f.slides)} |`)]);
    for (const [key, title] of TITLES)
      if (inv.frequency[key].length) list(title, [`| ${key} | count | slides |`, "|---|---|---|", ...inv.frequency[key].map(f => `| ${f.id} | ${f.count} | ${examples(f.slides)} |`)]);
    list(
      "Diversity",
      Object.entries(inv.diversity).map(([key, d]) => `- ${key}: ${d.distinct} distinct over ${d.observed} slide${d.observed === 1 ? "" : "s"}${d.top ? `; top ${d.top} (${Math.round(d.topShare * 100)}%)` : ""}`)
    );
    list(
      "Partial",
      partial.map(p => `- #${p.id} missing: ${p.missing.join(", ")}`)
    );
    list("Repetition", [
      ...inv.repetition.pairs.map(p => `- #${p.a} → #${p.b}: ${p.technique}${p.sharedComposition ? ", same composition" : ""}${p.sharedNarrative ? ", same narrative pattern" : ""}${p.continuity ? `; continuity: ${cell(p.continuity)}` : ""}`),
      ...inv.repetition.runs.filter(r => r.slides.length > 2).map(r => `- run of ${r.slides.length}: ${r.slides.map(id => `#${id}`).join(", ")} (${r.technique})`),
    ]);
    const unseen = inv.unseen;
    out.push(
      "",
      `No example among ${unseen.techniques.recorded} slides recording techniques (${unseen.techniques.unknown} slides unknown): ${unseen.techniques.ids.join(", ") || "(none)"}.`,
      `No example among ${unseen["narrative-pattern"].recorded} slides recording narrative patterns (${unseen["narrative-pattern"].unknown} slides unknown): ${unseen["narrative-pattern"].ids.join(", ") || "(none)"}.`
    );
  }
  if (inv.tours.length)
    list("Tours", [
      "| tour | slides | classified | partial | unclassified | distinct techniques | primary techniques | repeats | unknown |",
      "|---|---|---|---|---|---|---|---|---|",
      ...inv.tours.map(
        t =>
          `| ${cell(t.name)} | ${t.slides} | ${t.classified} | ${t.partial} | ${t.unclassified} | ${t.distinctTechniques} | ${t.primaryTechniques.map(p => `${p.id} ${p.count}`).join(", ")} | ${t.repetition.map(p => `#${p.a}→#${p.b}`).join(", ")} | ${t.unknown.join(", ")} |`
      ),
    ]);
  list(
    "Warnings",
    inv.warnings.map(w => `- ${w}`)
  );
  return `${out.join("\n")}\n`;
}
