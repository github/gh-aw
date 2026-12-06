/* Cracktro Brand Grid: a scale-adaptive, constraint-aware logo showcase for Cracktro decks.
 *
 * One slide tells Recognition -> Expansion -> Saturation -> Throughput -> Scale -> Departure: a few prominent logos
 * appear large near the centre, the grid zooms out in waves while every logo keeps its brand's minimum size and
 * clear space, then (once the slide is saturated) more brands arrive by turnover instead of shrinking, and the slide
 * settles on a representative composition before the logos depart. The slide shows logos only: no numbers, no text;
 * space (zoom-out to saturation) and time (turnover) carry the scale, and each brand is one customer.
 *
 * Everything is a pure function of the configuration and the slide clock: plan() builds a timeline, sample() reads any
 * instant of it, validate() checks sampled frames (intermediate animation states, not only endpoints) and slide() draws
 * the very same frames, so what the validator accepted is what the audience sees. No timers, no dependencies.
 *
 * Browser: window.CracktroBrandGrid (classic script, load after runtime.js). Node: require()/import for tests and tools.
 * Types: CracktroDeck.BrandGrid in runtime.d.ts. Authoring guide: .github/skills/cracktro/brand-grid.md.
 */
(function (root, factory) {
  const api = factory(root);
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.CracktroBrandGrid = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function (root) {
  "use strict";

  // ---------- modes ----------
  // Brand-count thresholds are preferences (experimental starting points, refined by visual evaluation), never capacity
  // promises: the layout engine computes how many logos fit and that always wins. `visible` caps how many logos a mode
  // shows at once (recognition drops as a wall gets denser); `rotation` is the throughput choreography once saturated.
  const MODES = [
    { id: "spotlight", max: 8, label: "Large, prominent logos", recognition: 3, growth: 3, visible: 8, rotation: "regions" },
    { id: "grid", max: 16, label: "Spacious traditional grid", recognition: 4, growth: 4, visible: 16, rotation: "regions" },
    { id: "reveal", max: 32, label: "Progressive reveal", recognition: 4, growth: 2, visible: 32, rotation: "regions" },
    { id: "zoom", max: 64, label: "Progressive zoom-out", recognition: 4, growth: 2, visible: 64, rotation: "regions" },
    { id: "mosaic", max: 128, label: "Expanding mosaic", recognition: 6, growth: 2, visible: 128, rotation: "regions" },
    { id: "wall", max: 512, label: "Rotating logo wall", recognition: 6, growth: 2.2, visible: 96, rotation: "rows" },
    { id: "cohorts", max: Infinity, label: "Large-scale rotating cohorts", recognition: 6, growth: 2.5, visible: 120, rotation: "cohorts" },
  ];
  const MODE = Object.fromEntries(MODES.map(m => [m.id, m]));
  const ENTRANCES = ["universe", "rows", "scatter"];
  const ROTATIONS = ["rows", "regions", "cohorts", "columns", "scatter"];
  const EXITS = ["cascade", "reverse", "collapse", "sweep"];

  const DEFAULTS = {
    stage: { width: 1920, height: 1080 },
    margin: 72, // outer margin, stage px
    titleBand: 150, // reserved above the grid when there is a title
    labelBand: 40, // reserved for the optional on-stage synthetic-data label or the draft label
    spacing: 8, // extra grid spacing per cell side, on top of each brand's clear space
    density: 1, // fraction (0..1] of the computed capacity a composition may use
    // CSS px per stage unit the plan must stay compliant at: pixel minima (minimum size, clear-space minPx and the
    // minLogoHeight floor) are divided by it. Never credited above 1 (the 1920x1080 PDF export); slide() measures it.
    displayScale: 1,
    minLogoHeight: 40, // recognition floor (legibility), applied on top of each brand's own minimum
    maxLogoHeight: 220,
    maxLogoWidth: 520,
    optical: 0.75, // 0 = each logo fills its cell, 1 = equal visual area (optical balance)
    compliance: "strict", // strict: verified brands only; draft: unknown metadata gets conservative fallbacks, flagged
    fallback: { minHeight: 48, clear: 0.5 }, // draft-mode assumptions for unknown minimum size / clear space
    mode: "auto",
    maxVisible: Infinity,
    anchors: [], // brand ids kept on screen from recognition to the end (never rotated)
    waves: null, // explicit reveal group sizes, e.g. [3, 8, 24]
    entrance: "universe",
    rotation: "auto",
    exit: "cascade",
    final: "current", // current: settle where throughput ended; prominent: return to the lead brands
    // Scale sequence (replaces grid rotation): powers of ten (the saturated grid pulls back and every logo but the
    // centre row condenses into its unit square) and a unit fill (one square per brand fills the slide: the covered
    // area is the scale). "auto": on for the large-scale mode (513+ brands); true / false force it.
    scale: "auto",
    // Unit squares are neutral markers (never logo artwork): "brand" takes the brand's approved primary colour.
    units: { color: "brand", neutral: "#8c959f", pitchMax: 40, pitchMin: 5, size: 0.72 },
    easing: "inOutCubic", // name or [x1, y1, x2, y2] cubic-bezier
    drift: 28, // entrance/exit drift distance (only for brands that permit movement)
    seed: 1,
    samples: 30, // validation samples per second of animation (the planner and the validator share them)
    timing: {
      fade: 0.55, // logo fade in
      move: 0.9, // FLIP reposition during zoom-out
      stagger: 0.07, // per-logo stagger inside a wave
      waveSpread: 0.9, // max stagger span of one wave
      hold: 1.5, // first hold; later waves accelerate
      holdMin: 0.5,
      accelerate: 0.8, // hold multiplier per wave (accelerating adoption)
      saturate: 0.9, // beat when the grid is full
      swapOut: 0.3,
      swapIn: 0.45,
      exposure: 2.4, // full-opacity time per logo when throughput starts
      exposureMin: 1.2, // floor as turnover accelerates (each wave multiplies exposure and swaps by rotateAccelerate); validated per logo
      rotateEvery: null, // throughput interval; null derives it from exposure and the group count
      rotateAccelerate: 0.93,
      throughput: "auto", // throughput seconds, or "auto": until every brand has been shown, capped by throughputMax
      throughputMax: 180, // brands beyond the budget are reported in notes, never shrunk to fit or skipped silently
      dissolve: 0.9, // scale: grid logos condense into unit squares, outer ring first, over this span
      zoom: 1.8, // scale: pull-back, the squares contract to unit size around the centre
      fill: 10, // scale: unit squares fill the grid row by row outward from the centre row of logos, each row wiping left to right
      grow: 1.2, // scale: the logo band fills with the remaining unit squares, left to right
      unitsOut: 1.4, // departure: squares clear before the final logos leave
      final: 2.6, // hold of the representative composition before the departure
      exitFade: 0.45,
      exitSpread: 1.2,
      conclude: 0.9, // empty white canvas after the last logo left, before the next slide
    },
  };

  // ---------- helpers ----------
  const clamp = (v, a, b) => (v < a ? a : v > b ? b : v);
  const EPS = 1e-6;
  const isObj = v => v && typeof v === "object" && !Array.isArray(v);
  const merge = (a, b) => {
    const out = { ...a };
    for (const k of Object.keys(b || {})) out[k] = isObj(a?.[k]) && isObj(b[k]) ? merge(a[k], b[k]) : b[k];
    return out;
  };
  const rng = seed => {
    let s = seed >>> 0 || 1;
    return () => {
      s = (s + 0x6d2b79f5) >>> 0;
      let t = s;
      t = Math.imul(t ^ (t >>> 15), t | 1);
      t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
  };
  const hash = str => {
    let h = 2166136261;
    for (let i = 0; i < str.length; i++) h = Math.imul(h ^ str.charCodeAt(i), 16777619);
    return h >>> 0;
  };
  const shuffle = (arr, rand) => {
    const a = arr.slice();
    for (let i = a.length - 1; i > 0; i--) {
      const j = Math.floor(rand() * (i + 1));
      [a[i], a[j]] = [a[j], a[i]];
    }
    return a;
  };
  const bezier = (x1, y1, x2, y2) => {
    const cx = 3 * x1,
      bx = 3 * (x2 - x1) - cx,
      ax = 1 - cx - bx;
    const cy = 3 * y1,
      by = 3 * (y2 - y1) - cy,
      ay = 1 - cy - by;
    const sx = t => ((ax * t + bx) * t + cx) * t;
    return x => {
      if (x <= 0) return 0;
      if (x >= 1) return 1;
      let t = x;
      for (let i = 0; i < 8; i++) {
        const d = (3 * ax * t + 2 * bx) * t + cx;
        if (Math.abs(d) < 1e-6) break;
        t -= (sx(t) - x) / d;
      }
      t = clamp(t, 0, 1);
      return ((ay * t + by) * t + cy) * t;
    };
  };
  const EASINGS = {
    linear: t => t,
    inOutCubic: t => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2),
    outCubic: t => 1 - Math.pow(1 - t, 3),
    outExpo: t => (t >= 1 ? 1 : 1 - Math.pow(2, -10 * t)),
    inCubic: t => t * t * t,
  };
  const easing = e => (Array.isArray(e) ? bezier(...e) : EASINGS[e] || EASINGS.inOutCubic);

  /** WCAG contrast ratio of a #RRGGBB colour against white. */
  const contrast = (hex, bg = "#FFFFFF") => {
    const lum = h => {
      const n = parseInt(String(h).replace("#", ""), 16);
      const c = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map(v => {
        v /= 255;
        return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
      });
      return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
    };
    const a = lum(hex),
      b = lum(bg);
    return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
  };

  // ---------- catalog ----------
  // Unified ids: the simple-icons slug for upstream brands, any kebab-case id for local assets. A local entry with the
  // same id takes precedence; `si:<slug>` forces the upstream glyph and `local:<id>` the local asset.
  const norm = s =>
    String(s)
      .normalize("NFKD")
      .replace(/[\u0300-\u036f]/g, "")
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "");

  /**
   * @param {{ upstream?: any, local?: any[], registry?: Record<string, any> }} [src]
   */
  function catalog(src = {}) {
    const up = src.upstream;
    const rows = new Map();
    if (up?.rows) for (const line of up.rows.split("\n")) rows.set(line.slice(0, line.indexOf("|")), line);
    const local = new Map((src.local || []).map(e => [e.id, e]));
    const registry = src.registry || {};
    const upstreamEntry = slug => {
      const line = rows.get(slug);
      if (!line) return null;
      const [id, name, code, hex, x0, y0, x1, y1, g, lic, aka] = line.split("|");
      const box = [+x0, +y0, +x1, +y1];
      return {
        id,
        name,
        source: "simple-icons",
        aspect: (box[2] - box[0]) / (box[3] - box[1]),
        fill: "#" + hex,
        render: { kind: "glyph", char: String.fromCodePoint(parseInt(code, 16)), box, upm: up.upm, family: up.family },
        guidelines: g === "1",
        license: lic || "",
        aka: aka ? aka.split(";") : [],
      };
    };
    const localEntry = e => ({
      id: e.id,
      name: e.name || e.id,
      source: e.synthetic ? "synthetic" : "local",
      aspect: e.aspect,
      fill: e.fill || null,
      render: e.svg ? { kind: "svg", markup: e.svg } : { kind: "img", src: e.src },
      synthetic: !!e.synthetic,
      meta: e.meta || null,
      aka: e.aka || [],
    });
    const withRecord = (entry, upstream) => {
      if (!entry) return null;
      const record = entry.meta || registry[entry.id] || null;
      return { ...entry, record, upstream: upstream || null, status: record ? record.status : "unresearched" };
    };
    const get = id => {
      id = String(id);
      if (id.startsWith("si:")) return withRecord(upstreamEntry(id.slice(3)));
      if (id.startsWith("local:")) {
        const e = local.get(id.slice(6));
        return e ? withRecord(localEntry(e), upstreamEntry(e.id)) : null;
      }
      const e = local.get(id);
      return e ? withRecord(localEntry(e), upstreamEntry(id)) : withRecord(upstreamEntry(id));
    };
    const search = (q, limit = 20) => {
      const n = norm(q);
      const out = [];
      const score = (id, name, aka, isLocal) => {
        const ni = norm(id),
          nn = norm(name);
        let s = 0;
        if (!n) s = 1;
        else if (ni === n || nn === n) s = 100;
        else if (ni.startsWith(n) || nn.startsWith(n)) s = 50;
        else if (ni.includes(n) || nn.includes(n)) s = 20;
        else if (aka.some(a => norm(a).includes(n))) s = 10;
        return s && s + (isLocal ? 5 : 0) + (registry[id] ? 2 : 0);
      };
      for (const e of local.values()) {
        const s = score(e.id, e.name || e.id, e.aka || [], true);
        if (s) out.push([s, e.id]);
      }
      for (const [id, line] of rows) {
        if (local.has(id)) continue;
        const parts = line.split("|");
        const s = score(id, parts[1], parts[10] ? parts[10].split(";") : [], false);
        if (s) out.push([s, id]);
      }
      out.sort((a, b) => b[0] - a[0] || (a[1] < b[1] ? -1 : 1));
      return out.slice(0, limit).map(([, id]) => get(id));
    };
    return { get, search, size: rows.size + [...local.keys()].filter(k => !rows.has(k)).length, upstream: up || null, registry };
  }

  // ---------- compliance resolution ----------
  // Turns brand ids into renderable brands with mechanically enforceable constraints. Strict mode (public decks)
  // includes a brand only when its registry record is verified for an approved white-background variant; unknown and
  // restricted brands are excluded and surfaced to the author with the reasons. Draft mode includes them with
  // conservative fallbacks and marks the slide as a draft. Transformations the guidelines do not address are treated
  // as prohibited (instant, static appearances), never as permitted.
  const RULES = ["scale", "move", "opacity", "clip", "rotate", "recolor", "effects"];

  const vstate = (v, k) => v[k]?.status ?? v[k];
  const complete = v => ["approved", "background", "minSize", "clearSpace", "colors"].every(k => vstate(v, k) === "verified");

  /**
   * Picks the record variant for the catalog entry's own artwork: an upstream-glyph entry (`si:<slug>`, or a bare id
   * with no local entry) only takes simple-icons variants, a local entry (`local:<id>` or a bare id) only local ones, so
   * approvals never transfer to different artwork. Fully verified variants come first, then unrestricted ones (draft
   * previews). Returns { v, mismatch }: mismatch is an explicitly selected variant for other artwork.
   */
  function pickVariant(record, entry, want) {
    const vs = record?.variants || [];
    const glyph = entry.source === "simple-icons";
    const usable = v => (v.asset?.kind === "simple-icons" ? glyph : v.asset?.kind === "local" && !glyph && entry.render.kind !== "glyph");
    if (want) {
      const v = vs.find(x => x.id === want) || null;
      return v && !usable(v) ? { v: null, mismatch: v } : { v, mismatch: null };
    }
    const ok = vs.filter(usable);
    const v = ok.find(complete) || ok.find(x => x.approved !== "restricted" && x.background !== "restricted") || ok[0] || null;
    return { v, mismatch: null };
  }

  const HEX = /^#(?:[0-9a-f]{3}|[0-9a-f]{6})$/i;
  const hex6 = c => {
    const s = String(c).trim();
    if (!HEX.test(s)) return null;
    const h = s.slice(1).toUpperCase();
    return "#" + (h.length === 3 ? h.replace(/./g, x => x + x) : h);
  };
  // Inline-SVG colour audit allowlists: anything else (stylesheets, gradients, patterns, filters, masks, animation,
  // foreign content, entities, comments) makes the colours unverifiable rather than overlooked.
  const SVG_TAGS = new Set(["svg", "g", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "text", "tspan", "title", "desc", "defs", "symbol", "use", "clippath"]);
  const SVG_PAINT = new Set(["fill", "stroke"]);
  const SVG_DRAW = new Set(["path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "text", "tspan", "use"]);
  const SVG_STYLE = new Set([
    "fill",
    "stroke",
    "fill-opacity",
    "stroke-opacity",
    "opacity",
    "stroke-width",
    "stroke-linecap",
    "stroke-linejoin",
    "stroke-miterlimit",
    "stroke-dasharray",
    "stroke-dashoffset",
    "fill-rule",
    "clip-rule",
    "display",
    "visibility",
    "vector-effect",
    "shape-rendering",
    "font-family",
    "font-size",
    "font-weight",
    "font-style",
    "text-anchor",
    "letter-spacing",
  ]);
  const SVG_ATTR_DENY = /^(?:on|filter$|mask$|mix-blend-mode$|color|stop-color$|flood-color$|lighting-color$|paint-order$|xml:base$)/i;
  /**
   * Every colour an inline SVG can paint, as #RRGGBB, or null when it cannot be decided statically. Paint is inherited
   * down the tree with the SVG initial values (fill black, stroke none), so an element that never sets a fill paints
   * the default black and is audited as such.
   */
  function svgColors(markup) {
    const s = String(markup || "").replace(/^\s*<\?xml[^>]*\?>/, "");
    if (/[&]|<!|<\?/.test(s) || !/^\s*<svg[\s>]/i.test(s)) return null;
    const out = new Set();
    const stack = [{ fill: "#000000", stroke: null }];
    const TAG = /<(\/?)([A-Za-z][\w:.-]*)((?:\s+[^\s=/>]+\s*=\s*(?:"[^"]*"|'[^']*'))*)\s*(\/?)>/y;
    let i = 0;
    while (i < s.length) {
      const lt = s.indexOf("<", i);
      if (lt < 0) break;
      TAG.lastIndex = lt;
      const m = TAG.exec(s);
      if (!m) return null;
      i = TAG.lastIndex;
      const name = m[2].toLowerCase();
      if (!SVG_TAGS.has(name)) return null;
      if (m[1]) {
        if (stack.length < 2 || stack.pop().tag !== name) return null;
        continue;
      }
      const paint = { ...stack[stack.length - 1], tag: name };
      const set = (k, raw) => {
        const val = String(raw).trim();
        if (/^none$/i.test(val)) return ((paint[k] = null), true);
        const c = hex6(val);
        return c ? ((paint[k] = c), true) : false;
      };
      const styles = [];
      for (const a of m[3].matchAll(/([^\s=/>]+)\s*=\s*(?:"([^"]*)"|'([^']*)')/g)) {
        const k = a[1].toLowerCase(),
          val = a[2] ?? a[3];
        if (k.endsWith("href")) {
          if (!val.startsWith("#")) return null;
        } else if (k === "style") styles.push(val);
        else if (SVG_PAINT.has(k)) {
          if (!set(k, val)) return null;
        } else if (SVG_ATTR_DENY.test(k) || /url\s*\(|var\s*\(/i.test(val)) return null;
      }
      // inline style overrides presentation attributes
      for (const st of styles)
        for (const decl of st.split(";")) {
          if (!decl.trim()) continue;
          const c = decl.indexOf(":");
          if (c < 0) return null;
          const k = decl.slice(0, c).trim().toLowerCase(),
            val = decl.slice(c + 1).trim();
          if (!SVG_STYLE.has(k) || /!important|url\s*\(|var\s*\(/i.test(val)) return null;
          if (SVG_PAINT.has(k) && !set(k, val)) return null;
        }
      // every drawing element paints its effective (inherited or default) colours; `use` repaints referenced content
      if (SVG_DRAW.has(name)) for (const k of SVG_PAINT) if (paint[k]) out.add(paint[k]);
      if (!m[4]) stack.push(paint);
    }
    if (stack.length !== 1 || /\S/.test(s.slice(i))) return null;
    return [...out];
  }

  function resolve(list, cat, options = {}) {
    const o = merge(DEFAULTS, options);
    const draft = o.compliance === "draft";
    const brands = [],
      excluded = [],
      warnings = [],
      review = [];
    const seen = new Set();
    for (const item of list || []) {
      const spec = typeof item === "string" ? { id: item } : item;
      const reasons = [];
      let entry = cat.get(spec.id);
      if (!entry) {
        excluded.push({ id: spec.id, reasons: ["not in the upstream or local catalog"] });
        continue;
      }
      // one brand, one logo: `acme`, `local:acme` and `si:acme` name the same brand
      if (seen.has(entry.id)) {
        excluded.push({ id: spec.id, reasons: ["duplicate: a brand appears once (never duplicate logos to suggest scale)"] });
        continue;
      }
      seen.add(entry.id);
      const rec = entry.record;
      const { v, mismatch } = rec ? pickVariant(rec, entry, spec.variant) : { v: null, mismatch: null };
      if (mismatch) reasons.push(`variant ${mismatch.id} (${mismatch.asset?.kind || "unknown"} asset) does not match the selected ${entry.source} artwork`);
      // a local variant's approved artwork path replaces the catalog artwork, whether that was an image or inline SVG
      if (v?.asset?.kind === "local" && v.asset.path && entry.render.kind !== "glyph") entry = { ...entry, render: { kind: "img", src: v.asset.path } };
      const issues = (rec?.issues || []).map(i => `${i.field}: ${i.kind}: ${i.detail}`);
      const unresolved = [];
      if (!rec) unresolved.push("no brand-guidelines record (research it with the brand-guidelines-research skill)");
      else {
        if (rec.status === "restricted") reasons.push("record status is restricted");
        if (rec.status === "unknown") unresolved.push("record status is unknown");
        if (!v && !mismatch) unresolved.push(spec.variant ? `variant "${spec.variant}" is not in the record` : "no approved white-background variant for this asset");
      }
      const st = k => (v ? (v[k]?.status ?? v[k]) : "unknown");
      if (v) {
        if (v.approved === "restricted") reasons.push(`variant ${v.id} is not approved`);
        else if (v.approved !== "verified") unresolved.push(`variant ${v.id}: approval unknown (a font glyph is not assumed to be an approved logo)`);
        if (v.background === "restricted") reasons.push(`variant ${v.id} is not approved on white`);
        else if (v.background !== "verified") unresolved.push(`variant ${v.id}: white-background approval unknown`);
        for (const k of ["minSize", "clearSpace", "colors"]) if (st(k) !== "verified") unresolved.push(`variant ${v.id}: ${k} ${st(k)}`);
      }
      const allow = {};
      for (const r of RULES) allow[r] = v?.transforms?.[r] === "allowed";
      // minimum size and clear space: verified values, else draft fallbacks
      const ms = v?.minSize || {};
      const cs = v?.clearSpace || {};
      const msOk = ms.status === "verified" && (ms.heightPx || ms.widthPx);
      const csOk = cs.status === "verified" && (cs.ratio != null || cs.minPx > 0);
      let minH = msOk ? Math.max(ms.heightPx || 0, (ms.widthPx || 0) / entry.aspect) : o.fallback.minHeight;
      minH = Math.max(minH, o.minLogoHeight);
      const clear = csOk ? { ratio: cs.ratio ?? 0, basis: cs.basis || "height", minPx: cs.minPx || 0 } : { ratio: o.fallback.clear, basis: "height", minPx: 0 };
      // colour on white: every colour the artwork paints must be approved, whatever its contrast
      const colorsOk = v?.colors?.status === "verified";
      const fills = (v?.colors?.fills || []).map(hex6).filter(Boolean);
      let fill = entry.fill ? hex6(entry.fill) || entry.fill : entry.fill;
      let painted;
      if (entry.render.kind === "glyph") {
        if (fills.length && !fills.includes(fill)) fill = fills[0];
        painted = fill ? [fill] : [];
      } else painted = entry.render.kind === "svg" ? svgColors(entry.render.markup) : null;
      if (!painted) {
        if (fills.length) unresolved.push(`${spec.id}: artwork colours cannot be verified against the approved fills (${entry.render.kind === "img" ? "external image" : "unparseable SVG paint"})`);
      } else {
        if (entry.render.kind === "svg" && fill && !painted.includes(fill)) reasons.push(`${spec.id}: declared colour ${fill} does not match the artwork colours ${painted.join(", ") || "(none)"}`);
        // every painted colour, white included, must be approved: a knockout is artwork, not background
        for (const c of painted) {
          const k = contrast(c);
          const approved = colorsOk && (fills.length ? fills.includes(c) : entry.render.kind !== "glyph");
          if (fills.length && !fills.includes(c)) (draft ? warnings : reasons).push(`${spec.id}: colour ${c} is not an approved white-background colour (${fills.join(", ")})`);
          else if (k < 3 && !approved) (draft ? warnings : reasons).push(`${spec.id}: colour ${c} has ${k.toFixed(2)}:1 contrast on white and is not an approved white-background colour`);
          else if (k < 3 && c !== "#FFFFFF") warnings.push(`${spec.id}: approved colour ${c} has only ${k.toFixed(2)}:1 contrast on white`);
        }
      }
      if (v?.aspect && Math.abs(entry.aspect - v.aspect) / v.aspect > 0.03) reasons.push(`artwork aspect ${entry.aspect.toFixed(3)} differs from the approved variant ${v.aspect} (wrong artwork)`);
      if (!entry.aspect || !(entry.aspect > 0)) reasons.push("artwork aspect ratio unknown");
      if (entry.synthetic) review.push({ id: spec.id, detail: "synthetic demonstration brand: label the slide, never present as a real customer" });
      else {
        const u = rec?.usage || {};
        review.push({
          id: spec.id,
          detail: `human review: legal permission and trademark authorization (customer showcase ${u.customerShowcase || "unknown"}, endorsement ${u.endorsement || "unknown"}, usage ${u.status || "unknown"}) are outside automated validation`,
        });
      }
      if (reasons.length || (unresolved.length && !draft)) {
        excluded.push({ id: spec.id, name: entry.name, status: rec?.status || "unresearched", reasons: reasons.concat(unresolved), issues });
        continue;
      }
      if (unresolved.length) warnings.push(`${spec.id}: draft fallback for ${unresolved.join("; ")}`);
      brands.push({
        id: spec.id,
        name: entry.name,
        source: entry.source,
        status: rec?.status || "unresearched",
        variant: v?.id || null,
        aspect: entry.aspect,
        render: entry.render,
        fill,
        minH,
        clear,
        allow,
        synthetic: !!entry.synthetic,
        draft: unresolved.length > 0,
        issues,
      });
    }
    return { brands, excluded, warnings, review };
  }

  // ---------- geometry ----------
  const basisK = (b, a) => b.clear.ratio * (b.clear.basis === "width" ? a : b.clear.basis === "min-side" ? Math.min(a, 1) : b.clear.basis === "max-side" ? Math.max(a, 1) : 1);
  /** Clear space (each side) of brand b drawn h tall. */
  const clearOf = (b, h) => Math.max(basisK(b, b.aspect) * h, b.clear.minPx);
  /** Smallest cell (w, h) that holds brand b at its minimum size with its clear space. */
  const minBox = (b, spacing) => {
    const h = b.minH,
      w = b.aspect * h,
      c = clearOf(b, h);
    return { w: w + 2 * c + 2 * spacing, h: h + 2 * c + 2 * spacing };
  };
  /** Largest height of brand b inside a cw x ch cell with its clear space (clear space is linear in h above minPx). */
  const fitHeight = (b, cw, ch, spacing) => {
    const a = b.aspect,
      k = basisK(b, a),
      m = b.clear.minPx;
    cw -= 2 * spacing;
    ch -= 2 * spacing;
    return Math.max(0, Math.min(cw / (a + 2 * k), (cw - 2 * m) / a, ch / (1 + 2 * k), ch - 2 * m));
  };

  // ---------- display scale ----------
  // Brand minima are pixels on the audience's display, but the runtime scales the 1920x1080 stage to the window: at
  // 960x540 a 40 px logo in stage units shows 20 CSS px tall. Plans therefore convert every pixel minimum to stage
  // units at a conservative display scale (CSS px per stage unit): floored to 1/40 steps (fewer re-plans on resize),
  // capped at 1 so the 1920x1080 PDF export and smaller windows both stay compliant (larger displays are never
  // credited with smaller stage minima), and below 1 when the browser zoom makes CSS pixels smaller than device pixels.
  const SCALE_STEP = 0.025;
  /** Plan scale for a measured display scale: floored to SCALE_STEP, at most 1; unknown or invalid scales plan at 1. */
  function planScale(k) {
    if (!(k > 0) || !isFinite(k)) return 1;
    if (k >= 1) return 1;
    return k >= SCALE_STEP ? Math.floor(k / SCALE_STEP + 1e-9) * SCALE_STEP : k;
  }
  /** Measured display scale of a stage element: rendered CSS px per stage unit, never more than the window fit
   * (a ZoomIt zoom is temporary), times devicePixelRatio when browser zoom-out makes it below 1. null when unmeasurable. */
  function measureScale(el, W = DEFAULTS.stage.width, H = DEFAULTS.stage.height) {
    const r = el?.getBoundingClientRect?.();
    if (!r || !(r.width > 0) || !(r.height > 0)) return null;
    let k = Math.min(r.width / W, r.height / H);
    if (root.innerWidth > 0 && root.innerHeight > 0) k = Math.min(k, root.innerWidth / W, root.innerHeight / H);
    return k * Math.min(1, root.devicePixelRatio > 0 ? root.devicePixelRatio : 1);
  }
  /** Brand b with its pixel minima converted to stage units at plan scale k (the original pixel values kept in px). */
  const atScale = (b, k) => ({ ...b, minH: b.minH / k, clear: { ...b.clear, minPx: b.clear.minPx / k }, px: { minH: b.minH, clearMinPx: b.clear.minPx } });

  function frame(o) {
    const W = o.stage.width,
      H = o.stage.height;
    const top = o.margin + (o.title ? o.titleBand : 0);
    const bottom = o.margin + ((o.synthetic && o.syntheticLabel) || o.compliance === "draft" ? o.labelBand : 0);
    const content = { x: o.margin, y: top, w: W - 2 * o.margin, h: H - top - bottom };
    const obstacles = [];
    if (o.title) obstacles.push({ kind: "title", x: o.margin, y: o.margin * 0.5, w: W - 2 * o.margin, h: o.titleBand });
    return { W, H, content, obstacles };
  }

  /** Requirement cell and simultaneous capacity for a brand pool inside the content rect. */
  function capacity(brands, options = {}) {
    const o = merge(DEFAULTS, options);
    const f = frame(o);
    let rw = 0,
      rh = 0;
    for (const b of brands) {
      const m = minBox(b, o.spacing);
      rw = Math.max(rw, m.w);
      rh = Math.max(rh, m.h);
    }
    if (!brands.length) return { cols: 0, rows: 0, capacity: 0, cell: { w: 0, h: 0 }, content: f.content };
    const cols = Math.floor(f.content.w / rw + EPS),
      rows = Math.floor(f.content.h / rh + EPS);
    return { cols, rows, capacity: Math.max(0, Math.floor(cols * rows * clamp(o.density, 0.05, 1) + EPS)), cell: { w: rw, h: rh }, content: f.content };
  }

  /** Grid (cols x rows, cell size) that maximises logo size for k logos while every cell holds the requirement box. */
  function gridFor(k, req, rep, o, content) {
    let best = null;
    for (let c = 1; c <= k; c++) {
      const r = Math.ceil(k / c);
      if (c * req.w > content.w + EPS || r * req.h > content.h + EPS) continue;
      const cw0 = content.w / c,
        ch0 = content.h / r;
      const hFit = Math.min(fitHeight(rep, cw0, ch0, o.spacing), o.maxLogoHeight, o.maxLogoWidth / rep.aspect);
      const score = hFit * 1000 - (c * r - k);
      if (!best || score > best.score + EPS) best = { cols: c, rows: r, score, hFit };
    }
    if (!best) return null;
    // compact: cells no larger than the logo they hold at its cap plus clear space, centred in the content rect
    const c0 = clearOf(rep, best.hFit);
    const cw = Math.max(req.w, Math.min(content.w / best.cols, rep.aspect * best.hFit + 2 * c0 + 2 * o.spacing + 0.35 * best.hFit));
    const ch = Math.max(req.h, Math.min(content.h / best.rows, best.hFit + 2 * c0 + 2 * o.spacing + 0.35 * best.hFit));
    const x0 = content.x + (content.w - cw * best.cols) / 2,
      y0 = content.y + (content.h - ch * best.rows) / 2;
    const cx = content.x + content.w / 2,
      cy = content.y + content.h / 2;
    const cells = [];
    for (let r = 0; r < best.rows; r++)
      for (let c = 0; c < best.cols; c++) {
        const x = x0 + c * cw + cw / 2,
          y = y0 + r * ch + ch / 2;
        cells.push({ col: c, row: r, cx: x, cy: y, d: Math.hypot((x - cx) / content.w, (y - cy) / content.h), ang: Math.atan2(y - cy, x - cx) });
      }
    // centre-out: the first brands (the most prominent) take the cells closest to the centre
    cells.sort((a, b) => a.d - b.d || a.ang - b.ang);
    return { cols: best.cols, rows: best.rows, cw, ch, cells: cells.slice(0, k), all: cells };
  }

  /** Optical sizing: equal visual area where the cell allows it, never below the brand minimum. */
  function sizeIn(b, g, area, o) {
    const hFit = Math.min(fitHeight(b, g.cw, g.ch, o.spacing), Math.max(b.minH, Math.min(o.maxLogoHeight, o.maxLogoWidth / b.aspect)));
    const hOpt = Math.min(hFit, Math.sqrt(area / b.aspect));
    const h = Math.max(b.minH, Math.pow(hFit, 1 - o.optical) * Math.pow(hOpt, o.optical));
    return Math.min(h, hFit);
  }
  const opticalArea = (bs, g, o) => {
    const areas = bs.map(b => {
      const h = Math.min(fitHeight(b, g.cw, g.ch, o.spacing), o.maxLogoHeight, o.maxLogoWidth / b.aspect);
      return b.aspect * h * h;
    });
    areas.sort((x, y) => x - y);
    return areas[Math.floor(areas.length * 0.3)] || 0;
  };
  const rectAt = (b, cell, h) => ({ x: cell.cx - (b.aspect * h) / 2, y: cell.cy - h / 2, w: b.aspect * h, h, cell });

  /** Static layout of brands (prominence order) for a given grid. */
  function place(bs, g, o, prev, centre) {
    const area = opticalArea(bs, g, o);
    const out = new Map();
    const cellOf = new Map();
    if (prev?.size) {
      // zoom-out continuity: logos already on screen take the free cell nearest their position scaled towards the
      // centre, so the composition contracts without logos crossing paths; newcomers fill the rest centre-out
      let oh = 0,
        nh = 0,
        n = 0;
      for (const b of bs) if (prev.has(b.id)) ((oh += prev.get(b.id).h), (nh += sizeIn(b, g, area, o)), n++);
      const z = n ? nh / oh : 1;
      const pairs = [];
      for (const b of bs) {
        const r = prev.get(b.id);
        if (!r) continue;
        const tx = centre.x + (r.x + r.w / 2 - centre.x) * z,
          ty = centre.y + (r.y + r.h / 2 - centre.y) * z;
        g.cells.forEach((c, i) => pairs.push([Math.hypot(c.cx - tx, c.cy - ty), b.id, i]));
      }
      pairs.sort((a, b) => a[0] - b[0] || a[2] - b[2] || (a[1] < b[1] ? -1 : 1));
      const used = new Set();
      for (const [, id, i] of pairs) if (!cellOf.has(id) && !used.has(i)) (cellOf.set(id, i), used.add(i));
      let next = 0;
      for (const b of bs)
        if (!cellOf.has(b.id)) {
          while (used.has(next)) next++;
          cellOf.set(b.id, next);
          used.add(next);
        }
    } else bs.forEach((b, i) => cellOf.set(b.id, i));
    for (const b of bs) out.set(b.id, rectAt(b, g.cells[cellOf.get(b.id)], sizeIn(b, g, area, o)));
    return { rects: out, area, cellOf };
  }

  // ---------- mode selection ----------
  function recommend(count, cap, options = {}) {
    const preferred = MODES.find(m => count <= m.max);
    let mode = preferred;
    let reason = `${count} brands: ${preferred.label.toLowerCase()}`;
    if (options.mode && options.mode !== "auto") {
      if (!MODE[options.mode]) throw new Error(`BrandGrid: unknown mode "${options.mode}" (${MODES.map(m => m.id).join(", ")})`);
      mode = MODE[options.mode];
      reason = `explicit override: ${mode.label.toLowerCase()}`;
    } else if (count > cap && MODES.indexOf(preferred) < MODES.indexOf(MODE.mosaic)) {
      mode = MODE.mosaic;
      reason = `${count} brands exceed the ${cap} that fit at their minimum sizes and clear space: expand, then rotate`;
    }
    return { mode: mode.id, preferred: preferred.id, label: mode.label, reason };
  }

  // ---------- frame checks ----------
  // One frame: present logos (opacity > 0) as rects. Checks minimum size, exact aspect ratio, stage clipping, clear
  // space against other logos and reserved elements (title), and opacity where fading is prohibited.
  function checkFrame(logos, byId, f, out, ctx) {
    const W = f.W,
      H = f.H;
    let cellSize = 1;
    const ex = logos.map(l => {
      const b = byId.get(l.id);
      const c = clearOf(b, l.h);
      cellSize = Math.max(cellSize, l.w + 2 * c, l.h + 2 * c);
      return { l, b, c, x0: l.x - c, y0: l.y - c, x1: l.x + l.w + c, y1: l.y + l.h + c };
    });
    for (const e of ex) {
      const { l, b } = e;
      if (l.h < b.minH - 0.01 || l.w < b.aspect * b.minH - 0.01) out(ctx, "min-size", l.id, `${l.w.toFixed(1)}x${l.h.toFixed(1)} below minimum height ${b.minH}`);
      if (Math.abs(l.w / l.h - b.aspect) > 1e-6 * b.aspect + 1e-9) out(ctx, "aspect", l.id, "distorted aspect ratio");
      if (l.x < -0.01 || l.y < -0.01 || l.x + l.w > W + 0.01 || l.y + l.h > H + 0.01) out(ctx, "clipped", l.id, "logo extends beyond the slide");
      if (l.opacity > 0 && l.opacity < 1 && !b.allow.opacity) out(ctx, "opacity", l.id, "partial opacity on a brand that does not permit fading");
      for (const ob of f.obstacles) if (e.x0 < ob.x + ob.w && e.x1 > ob.x && e.y0 < ob.y + ob.h && e.y1 > ob.y) out(ctx, "clear-space", l.id, `clear space overlaps the ${ob.kind}`);
    }
    // spatial hash for pairwise clear space
    const grid = new Map();
    const key = (i, j) => i * 73856093 + j;
    ex.forEach((e, idx) => {
      const i0 = Math.floor(e.x0 / cellSize),
        i1 = Math.floor(e.x1 / cellSize),
        j0 = Math.floor(e.y0 / cellSize),
        j1 = Math.floor(e.y1 / cellSize);
      for (let i = i0; i <= i1; i++)
        for (let j = j0; j <= j1; j++) {
          const k = key(i, j);
          let bucket = grid.get(k);
          if (!bucket) grid.set(k, (bucket = []));
          for (const o of bucket) {
            const p = ex[o];
            if (p.seen === idx) continue;
            p.seen = idx;
            const hit = (A, B) => A.x0 < B.l.x + B.l.w - 0.01 && A.x1 > B.l.x + 0.01 && A.y0 < B.l.y + B.l.h - 0.01 && A.y1 > B.l.y + 0.01;
            if (hit(e, p) || hit(p, e)) out(ctx, "clear-space", e.l.id, `clear space overlaps ${p.l.id}`, p.l.id);
          }
          bucket.push(idx);
        }
      for (const p of ex) if (p.seen === idx) p.seen = -1;
    });
  }

  // ---------- timeline ----------
  // A step holds an item per brand present during it; brands without an item are absent. Item kinds:
  //   stay  {to}                         full opacity at a fixed rect
  //   move  {from, to, delay, dur}       FLIP-style interpolation (centre and height; the width follows the aspect ratio)
  //   swap  {from, to, delay, dur, out, in}  leaves from, returns at to (a move the brand or the clear space forbids)
  //   enter {to, delay, dur, drift}      appears (fade where permitted, else instantly) with an optional drift
  //   exit  {from, delay, dur, drift}    departs likewise
  function sampleItem(it, b, u, ease) {
    const op = b.allow.opacity;
    const mv = b.allow.move;
    switch (it.kind) {
      case "stay":
        return { r: it.to, opacity: 1 };
      case "move": {
        // FLIP-style: shrink first then travel (zoom-out), travel first then grow, so clear space contracts before
        // neighbours approach; both run on transform only
        const q = clamp((u - it.delay) / it.dur, 0, 1);
        const shrink = it.to.h <= it.from.h;
        const ps = ease(clamp(shrink ? q / 0.7 : (q - 0.3) / 0.7, 0, 1));
        const pm = ease(clamp(shrink ? (q - 0.2) / 0.8 : q / 0.8, 0, 1));
        return { r: lerpRect(it.from, it.to, ps, pm, b.aspect), opacity: 1 };
      }
      case "swap": {
        const s = u - it.delay;
        if (s < it.out) return { r: it.from, opacity: op ? 1 - ease(s / it.out) : 1 };
        const inAt = it.dur - it.in;
        if (s < inAt) return null;
        return { r: it.to, opacity: op ? ease(clamp((s - inAt) / it.in, 0, 1)) : 1 };
      }
      case "enter": {
        const s = u - it.delay;
        if (s < 0) return null;
        const p = clamp(s / it.dur, 0, 1);
        const r = it.drift && mv ? shift(it.to, it.drift, 1 - ease(p)) : it.to;
        return { r, opacity: op ? ease(p) : 1 };
      }
      case "exit": {
        const s = u - it.delay;
        if (s >= it.dur) return null;
        if (s < 0) return { r: it.from, opacity: 1 };
        const p = clamp(s / it.dur, 0, 1);
        if (!op) return { r: it.from, opacity: 1 };
        const r = it.drift && mv ? shift(it.from, it.drift, ease(p)) : it.from;
        return { r, opacity: 1 - ease(p) };
      }
    }
    return null;
  }
  // ---------- unit squares ----------
  // One neutral square per brand (never logo artwork): the covered area is the scale. Struct of typed arrays:
  //   ta appear, fi fade-in, ma/mb move window, (x0,y0,s0) start and (x1,y1,s1) slot centre and side, to departure,
  //   k 0 = condensed from a grid logo (travels and shrinks exponentially), 1 = grows in place.
  const UNIT_OUT = 0.35;
  const outCubic = t => 1 - Math.pow(1 - t, 3);
  const inOutCubic = t => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);
  function newUnits(n) {
    const F = () => new Float64Array(n);
    return { n, ids: new Array(n), idx: new Map(), ta: F(), fi: F(), ma: F(), mb: F(), x0: F(), y0: F(), s0: F(), x1: F(), y1: F(), s1: F(), to: F().fill(Infinity), k: new Uint8Array(n), col: new Uint16Array(n), colors: [] };
  }
  /** State of unit i at time t into out ({x, y, s, a}); false when absent. */
  function unitState(u, i, t, out) {
    const ta = u.ta[i];
    if (t < ta) return false;
    const to = u.to[i];
    if (t >= to + UNIT_OUT) return false;
    const ma = u.ma[i],
      mb = u.mb[i];
    const q = mb > ma ? clamp((t - ma) / (mb - ma), 0, 1) : 1;
    let x, y, s;
    if (u.k[i] === 0) {
      const e = inOutCubic(q);
      x = u.x0[i] + (u.x1[i] - u.x0[i]) * e;
      y = u.y0[i] + (u.y1[i] - u.y0[i]) * e;
      s = u.s0[i] * Math.pow(u.s1[i] / u.s0[i], e); // powers of ten: exponential pull-back
    } else {
      const e = outCubic(q);
      x = u.x1[i];
      y = u.y1[i];
      s = u.s0[i] + (u.s1[i] - u.s0[i]) * e;
    }
    let a = Math.min(1, (t - ta) / u.fi[i]);
    if (t > to) {
      const p = (t - to) / UNIT_OUT;
      a *= 1 - p;
      s *= 1 - 0.5 * p;
    }
    out.x = x;
    out.y = y;
    out.s = s;
    out.a = a;
    return a > 0;
  }
  /** Present unit squares at time t: { n, i, x, y, s, a } (typed arrays reused per plan). */
  function unitsAt(p, t) {
    const u = p.units;
    if (!u) return { n: 0, i: new Int32Array(0), x: new Float64Array(0), y: new Float64Array(0), s: new Float64Array(0), a: new Float64Array(0) };
    const b = (u._buf ??= { i: new Int32Array(u.n), x: new Float64Array(u.n), y: new Float64Array(u.n), s: new Float64Array(u.n), a: new Float64Array(u.n) });
    const st = {};
    let n = 0;
    if (t >= u.first && t < u.last) for (let i = 0; i < u.n; i++) if (unitState(u, i, t, st)) ((b.i[n] = i), (b.x[n] = st.x), (b.y[n] = st.y), (b.s[n] = st.s), (b.a[n] = st.a), n++);
    return { n, ...b };
  }
  /** Merged [start, end] spans where any unit changes; between them the squares are a still image. */
  function unitSpans(u) {
    const sp = [];
    for (let i = 0; i < u.n; i++) {
      sp.push([u.ta[i], u.ta[i] + u.fi[i]]);
      if (u.mb[i] > u.ma[i]) sp.push([u.ma[i], u.mb[i]]);
      if (u.to[i] < Infinity) sp.push([u.to[i], u.to[i] + UNIT_OUT]);
    }
    sp.sort((a, b) => a[0] - b[0]);
    const out = [];
    for (const s of sp) {
      const last = out[out.length - 1];
      if (last && s[0] <= last[1]) last[1] = Math.max(last[1], s[1]);
      else out.push(s.slice());
    }
    return out;
  }
  /** Whether any unit changes between times a and b (inclusive). */
  const unitsChange = (spans, a, b) => {
    if (a > b) [a, b] = [b, a];
    let lo = 0,
      hi = spans.length - 1,
      k = -1;
    while (lo <= hi) {
      const m = (lo + hi) >> 1;
      if (spans[m][0] <= b) ((k = m), (lo = m + 1));
      else hi = m - 1;
    }
    return k >= 0 && spans[k][1] >= a;
  };
  /** Departure order key in [0, 1]-ish units for the exit presets (shared by logos and unit squares). */
  const exitKey = (kind, nx, ny, rank) => {
    const dc = Math.hypot(nx - 0.5, ny - 0.5);
    const q = (nx < 0.5 ? 0 : 1) + (ny < 0.5 ? 0 : 2);
    return kind === "cascade" ? nx + ny : kind === "reverse" ? -rank - dc : kind === "collapse" ? q + Math.hypot(nx - (q & 1 ? 0.75 : 0.25), ny - (q & 2 ? 0.75 : 0.25)) : nx;
  };
  const lerpRect = (a, b, ps, p, aspect) => {
    const h = a.h + (b.h - a.h) * ps;
    const cx = a.x + a.w / 2 + (b.x + b.w / 2 - a.x - a.w / 2) * p;
    const cy = a.y + a.h / 2 + (b.y + b.h / 2 - a.y - a.h / 2) * p;
    return { x: cx - (aspect * h) / 2, y: cy - h / 2, w: aspect * h, h };
  };
  const shift = (r, d, k) => ({ x: r.x + d.x * k, y: r.y + d.y * k, w: r.w, h: r.h });
  const itemEnd = it => (it.kind === "stay" ? 0 : it.delay + it.dur);

  function sampleStep(step, u, byId, ease) {
    const logos = [];
    for (const [id, it] of step.items) {
      const b = byId.get(id);
      const s = sampleItem(it, b, u, ease);
      if (s && s.opacity > 0) logos.push({ id, x: s.r.x, y: s.r.y, w: s.r.w, h: s.r.h, opacity: s.opacity });
    }
    return logos;
  }

  /** Validate one step at sampled instants; returns the set of brand ids involved in violations. */
  function stepViolations(step, byId, f, ease, samples) {
    const bad = new Set();
    const out = (_ctx, _code, id, _d, other) => {
      bad.add(id);
      if (other) bad.add(other);
    };
    for (const u of stepTimes(step, samples)) checkFrame(sampleStep(step, u, byId, ease), byId, f, out, null);
    return bad;
  }
  // Sample instants of a step: at least `fps` per second over its active span (the hold after it is a still frame),
  // plus every item boundary. The planner and the validator use the same instants.
  const stepTimes = (step, fps) => {
    const d = step.t1 - step.t0;
    let active = 0;
    for (const it of step.items.values()) active = Math.max(active, itemEnd(it));
    active = Math.min(active, d);
    const n = Math.max(1, Math.ceil(active * fps));
    const ts = new Set([d]);
    for (let i = 0; i <= n; i++) ts.add((active * i) / n);
    // item boundaries: swap and fade edges are where states change
    for (const it of step.items.values()) {
      if (it.kind === "stay") continue;
      if (it.leave != null) for (const t of [it.leave, it.leave + 1e-3, it.leave + it.leaveDur - 1e-3]) if (t >= 0 && t <= d) ts.add(t);
      for (const t of [it.delay, it.delay + 1e-3, it.delay + (it.out ?? 0), it.delay + it.dur - (it.in ?? 0), it.delay + it.dur - 1e-3]) if (t >= 0 && t <= d) ts.add(t);
    }
    return [...ts].sort((a, b) => a - b);
  };

  const orderDelays = (keys, spread, stagger) => {
    // keys: Map id -> sortable number; delays proportional to rank, at most `spread` seconds overall
    const ids = [...keys.keys()].sort((a, b) => keys.get(a) - keys.get(b) || (a < b ? -1 : 1));
    const step = ids.length > 1 ? Math.min(stagger, spread / (ids.length - 1)) : 0;
    return new Map(ids.map((id, i) => [id, i * step]));
  };

  /**
   * Build the full A-F timeline. Returns marks (phase start times, seconds) and steps.
   * @param {any[]} brands resolved brands (prominence order)
   */
  function plan(brands, options = {}) {
    const t0 = typeof performance !== "undefined" ? performance.now() : Date.now();
    const o = merge(DEFAULTS, options);
    o.synthetic = brands.some(b => b.synthetic);
    const T = o.timing;
    const ease = easing(o.easing);
    const f = frame(o);
    const notes = [];
    // display scale: pixel minima become stage units; a brand whose minimum box exceeds the content area alone cannot
    // be shown compliantly at this scale, so it is left out and reported (never drawn below its minimum)
    const k = planScale(o.displayScale);
    o.displayScale = k;
    const display = { scale: k, requested: brands.length, unfit: [] };
    if (k !== 1) brands = brands.map(b => atScale(b, k));
    brands = brands.filter(b => {
      const m = minBox(b, o.spacing);
      if (m.w <= f.content.w + EPS && m.h <= f.content.h + EPS) return true;
      display.unfit.push({ id: b.id, need: { w: m.w * k, h: m.h * k }, have: { w: f.content.w * k, h: f.content.h * k } });
      return false;
    });
    display.fits = display.unfit.length === 0;
    if (k < 1) notes.push(`display scale ${k.toFixed(3)}: pixel minima are ${(1 / k).toFixed(2)}x larger in stage units`);
    if (display.unfit.length)
      notes.push(
        `${display.unfit.length} of ${display.requested} brand(s) cannot fit at their minimum size and clear space at display scale ${k.toFixed(3)} (${Math.round(f.content.w * k)}x${Math.round(f.content.h * k)} CSS px of content): hidden, never shrunk; use a larger window or fewer, smaller-minimum brands`
      );
    if (!ENTRANCES.includes(o.entrance)) throw new Error(`BrandGrid: unknown entrance "${o.entrance}"`);
    if (!EXITS.includes(o.exit)) throw new Error(`BrandGrid: unknown exit "${o.exit}"`);
    const anchorSet = new Set((o.anchors || []).filter(id => brands.some(b => b.id === id)));
    const ordered = [...brands.filter(b => anchorSet.has(b.id)), ...brands.filter(b => !anchorSet.has(b.id))];
    const byId = new Map(ordered.map(b => [b.id, b]));
    const N = ordered.length;
    const cap = capacity(ordered, o);
    const rec = recommend(N, cap.capacity, o);
    const mode = MODE[rec.mode];
    const target = Math.min(N, cap.capacity, mode.visible, o.maxVisible);
    const result = { options: o, mode: rec.mode, recommendation: rec, capacity: cap, count: N, visible: target, steps: [], marks: {}, notes, frame: f, byId, display };
    if (!N || !target) {
      if (N) notes.push("no brand fits the content area at its minimum size and clear space");
      result.marks = { A: 0, B: 0, C: null, D: null, E: 0, F: 0, end: 0 };
      result.duration = 0;
      return result;
    }
    // reveal waves
    let sizes = [];
    if (o.waves?.length) sizes = o.waves.map(n => Math.min(target, Math.max(1, Math.round(n))));
    else {
      let s = Math.min(target, Math.max(anchorSet.size, mode.recognition));
      sizes.push(s);
      while (s < target) {
        s = Math.min(target, Math.max(s + 1, Math.round(s * (o.growth || mode.growth))));
        sizes.push(s);
      }
    }
    sizes = [...new Set(sizes)].sort((a, b) => a - b);
    if (sizes[sizes.length - 1] !== target) sizes.push(target);
    const rep = { ...ordered[0], aspect: median(ordered.map(b => b.aspect)) };
    const req = cap.cell;
    const steps = result.steps;
    let t = 0;
    let cur = new Map(); // id -> rect
    let curGrid = null;
    const push = (phase, items, extra) => {
      let end = 0;
      for (const it of items.values()) end = Math.max(end, itemEnd(it));
      const step = { phase, t0: t, t1: t + end + (extra || 0), items };
      steps.push(step);
      t = step.t1;
      return step;
    };
    const centre = { x: f.content.x + f.content.w / 2, y: f.content.y + f.content.h / 2 };
    const entranceDelays = (ids, rects, rand) => {
      const keys = new Map();
      for (const id of ids) {
        const r = rects.get(id);
        const cx = r.x + r.w / 2,
          cy = r.y + r.h / 2;
        keys.set(id, o.entrance === "rows" ? r.cell.row * 1000 + r.cell.col : o.entrance === "scatter" ? rand() : Math.hypot(cx - centre.x, (cy - centre.y) * 1.6));
      }
      return orderDelays(keys, T.waveSpread, T.stagger);
    };
    const entranceDrift = r => {
      if (!o.drift) return null;
      if (o.entrance === "rows") return { x: 0, y: -o.drift };
      if (o.entrance === "scatter") return null;
      const dx = r.x + r.w / 2 - centre.x,
        dy = r.y + r.h / 2 - centre.y,
        d = Math.hypot(dx, dy) || 1;
      return { x: (-dx / d) * o.drift, y: (-dy / d) * o.drift }; // starts nearer the centre: the universe expands
    };
    const rand = rng(o.seed);
    // Phases A and B: recognition, then expansion waves (zoom out while every logo stays compliant)
    sizes.forEach((k, w) => {
      const g = gridFor(k, req, rep, o, f.content);
      const bs = ordered.slice(0, k);
      const { rects } = place(bs, g, o, cur, centre);
      const items = new Map();
      const fresh = bs.filter(b => !cur.has(b.id)).map(b => b.id);
      const moving = bs.filter(b => cur.has(b.id) && !sameRect(cur.get(b.id), rects.get(b.id))).map(b => b.id);
      const moveDur = moving.length ? T.move : 0;
      for (const b of bs) {
        if (!cur.has(b.id)) continue;
        const from = cur.get(b.id),
          to = rects.get(b.id);
        if (sameRect(from, to)) items.set(b.id, { kind: "stay", to });
        else if (b.allow.move && (b.allow.scale || Math.abs(from.h - to.h) < 0.01)) items.set(b.id, { kind: "move", from, to, delay: 0, dur: T.move });
        else items.set(b.id, { kind: "swap", from, to, delay: 0, dur: T.move + 0.2, out: Math.min(T.swapOut, T.move / 2), in: Math.min(T.swapIn, T.move / 2) });
      }
      const delays = entranceDelays(fresh, rects, rand);
      let enterAt = moveDur * 0.45;
      const addEnters = at => {
        for (const id of fresh) {
          const r = rects.get(id);
          items.set(id, { kind: "enter", to: r, delay: at + delays.get(id), dur: T.fade, drift: entranceDrift(r) });
        }
      };
      addEnters(enterAt);
      const draft = { phase: w === 0 ? "A" : "B", t0: 0, t1: 0, items };
      const end = () => Math.max(...[...items.values()].map(itemEnd), 0);
      // resolve intermediate violations deterministically, escalating: drop the entrance drift, enter after the
      // zoom-out, turn conflicting movers into out-then-in swaps, finally swap every mover
      const swapOf = it => ({ kind: "swap", from: it.from, to: it.to, delay: 0, dur: T.move + 0.2, out: Math.min(T.swapOut, T.move / 2), in: Math.min(T.swapIn, T.move / 2) });
      let swapped = 0;
      for (let pass = 0; ; pass++) {
        draft.t1 = end();
        const bad = stepViolations(draft, byId, f, ease, o.samples);
        if (!bad.size) break;
        if (fresh.some(id => bad.has(id) && items.get(id).drift)) {
          for (const id of fresh) items.get(id).drift = null;
          notes.push(`wave ${w + 1}: entrance drift removed (clear space)`);
          continue;
        }
        if (fresh.some(id => bad.has(id)) && enterAt < moveDur + 0.2) {
          enterAt = moveDur + 0.2;
          addEnters(enterAt);
          for (const id of fresh) items.get(id).drift = null;
          notes.push(`wave ${w + 1}: new logos wait for the zoom-out (clear space)`);
          continue;
        }
        let movers = [...bad].filter(id => items.get(id)?.kind === "move");
        if (!movers.length || pass > 8) movers = [...items.keys()].filter(id => items.get(id).kind === "move");
        if (!movers.length) {
          notes.push(`wave ${w + 1}: unresolved intermediate violation`);
          break;
        }
        for (const id of movers) items.set(id, swapOf(items.get(id)));
        swapped += movers.length;
      }
      if (swapped) notes.push(`wave ${w + 1}: ${swapped} of ${moving.length} moving logo(s) fade out and in instead of sliding (clear space)`);
      if (w === 0) result.marks.A = t;
      if (w === 1) result.marks.B = t;
      const hold = Math.max(T.holdMin, T.hold * Math.pow(T.accelerate, w));
      push(w === 0 ? "A" : "B", items, hold);
      cur = rects;
      curGrid = g;
    });
    if (result.marks.B == null) result.marks.B = result.marks.A;
    const lastArea = opticalArea(ordered.slice(0, target), curGrid, o);
    const stay = m => new Map([...m].map(([id, r]) => [id, { kind: "stay", to: r }]));
    // Phase C: saturation (more brands than fit) — stop shrinking
    let queue = ordered.slice(target);
    result.marks.C = null;
    result.marks.D = null;

    // Scale sequence (D-E): powers of ten -> unit fill. Returns false (nothing pushed) when the squares cannot fit, so
    // the grid rotation takes over.
    const scaleSequence = () => {
      const UO = o.units,
        C = f.content;
      const cx0 = C.x;
      // the grid row nearest the centre stays as readable logos (the final composition); the rest condense
      const rowY = new Map();
      for (const r of cur.values()) rowY.set(r.cell.row, r.y + r.h / 2);
      let keepRow = null;
      for (const [row, y] of rowY) if (keepRow == null || Math.abs(y - centre.y) < Math.abs(rowY.get(keepRow) - centre.y) - EPS) keepRow = row;
      const keep = new Map([...cur].filter(([, r]) => r.cell.row === keepRow));
      const keepClear = [...keep].map(([id, r]) => {
        const c = clearOf(byId.get(id), r.h);
        return [r.x - c, r.y - c, r.x + r.w + c, r.y + r.h + c];
      });
      const band = [Math.min(...keepClear.map(r => r[1])), Math.max(...keepClear.map(r => r[3]))];
      const gridIds = [...cur.keys()].filter(id => !keep.has(id));
      // unit slots: largest pitch where every other brand gets a square; outer slots (O) clear of the logo band take
      // the condensing grid and the row fill, inner slots (I) clear of the logos' clear space fill last
      const k = keep.size,
        need = N - k,
        G = gridIds.length;
      const slots = (p, build) => {
        const cols = Math.floor(C.w / p + EPS),
          rows = Math.floor(C.h / p + EPS);
        const x0 = C.x + (C.w - cols * p) / 2 + p / 2,
          y0 = C.y + (C.h - rows * p) / 2 + p / 2,
          hs = (p * UO.size) / 2;
        let nO = 0,
          nI = 0;
        const O = [],
          I = [];
        for (let j = 0; j < rows; j++) {
          const sy = y0 + j * p;
          const inBand = sy + hs > band[0] && sy - hs < band[1];
          for (let i = 0; i < cols; i++) {
            const sx = x0 + i * p;
            if (!inBand) {
              nO++;
              if (build) O.push([sx, sy]);
            } else if (!keepClear.some(r => sx + hs > r[0] && sx - hs < r[2] && sy + hs > r[1] && sy - hs < r[3])) {
              nI++;
              if (build) I.push([sx, sy]);
            }
          }
        }
        return { nO, nI, O, I, s: 2 * hs, p };
      };
      const fits = p => {
        const s = slots(p);
        return s.nO >= G && s.nO + s.nI >= need;
      };
      let lo = UO.pitchMin,
        hi = UO.pitchMax;
      if (!fits(lo)) {
        notes.push(`scale: ${need} unit squares do not fit at the minimum pitch ${lo}px; grid rotation instead`);
        return false;
      }
      if (fits(hi)) lo = hi;
      else
        for (let i = 0; i < 24; i++) {
          const m = (lo + hi) / 2;
          if (fits(m)) lo = m;
          else hi = m;
        }
      const S = slots(lo, true);
      const rad = s => Math.hypot((s[0] - centre.x) / C.w, (s[1] - centre.y) / C.h);
      S.O.sort((a, b) => rad(a) - rad(b));
      // powers of ten: each grid logo condenses into its square, which travels to the free outer slot nearest its
      // zoomed-out position (centre + offset * pitch / cell)
      const z = S.p / Math.max(curGrid.cw, curGrid.ch);
      const takenO = new Uint8Array(S.O.length);
      const gOrder = gridIds
        .map(id => {
          const r = cur.get(id);
          return { id, r, cx: r.x + r.w / 2, cy: r.y + r.h / 2 };
        })
        .sort((a, b) => Math.hypot(a.cx - centre.x, a.cy - centre.y) - Math.hypot(b.cx - centre.x, b.cy - centre.y) || (a.id < b.id ? -1 : 1));
      for (const g of gOrder) {
        const tx = centre.x + (g.cx - centre.x) * z,
          ty = centre.y + (g.cy - centre.y) * z;
        let best = -1,
          bd = Infinity;
        for (let i = 0; i < S.O.length; i++)
          if (!takenO[i]) {
            const d = (S.O[i][0] - tx) ** 2 + (S.O[i][1] - ty) ** 2;
            if (d < bd) ((bd = d), (best = i));
          }
        takenO[best] = 1;
        g.slot = S.O[best];
      }
      const freeO = S.O.filter((_, i) => !takenO[i]);
      // every grid logo keeps its exposure floor before it condenses
      const expMin = Math.min(T.exposure, T.exposureMin ?? T.exposure);
      let ready = 0;
      for (const st of steps) for (const [id, it] of st.items) if (it.kind !== "stay" && cur.has(id)) ready = Math.max(ready, st.t0 + itemEnd(it) + expMin);
      if (ready > t + EPS) push("D", stay(cur), ready - t);
      // D1 condense (outer ring first), D2 pull-back, D3 row fill
      const tD = t;
      const dKeys = new Map(gOrder.map(g => [g.id, -Math.hypot((g.cx - centre.x) / C.w, (g.cy - centre.y) / C.h)]));
      const dd = orderDelays(dKeys, T.dissolve, T.stagger);
      const dItems = stay(keep);
      for (const g of gOrder) dItems.set(g.id, { kind: "exit", from: g.r, delay: dd.get(g.id), dur: T.exitFade, drift: null });
      push("D", dItems, 0);
      const tZ = t;
      push("D", stay(keep), T.zoom);
      const tR = t;
      // unit squares: one per brand that does not end as a logo, shown only once its logo (if any) has left
      const units = newUnits(need);
      const colorIdx = new Map();
      let ui = 0;
      const grow = 0.3;
      const addUnit = (b, kind, ta, fi, ma, mb, x0, y0, s0, slot) => {
        const i = ui++;
        units.ids[i] = b.id;
        units.idx.set(b.id, i);
        units.ta[i] = ta;
        units.fi[i] = fi;
        units.ma[i] = ma;
        units.mb[i] = mb;
        units.x0[i] = x0;
        units.y0[i] = y0;
        units.s0[i] = s0;
        units.x1[i] = slot[0];
        units.y1[i] = slot[1];
        units.s1[i] = S.s;
        units.k[i] = kind;
        const colr = UO.color === "brand" && /^#[0-9a-f]{6}$/i.test(b.fill || "") ? b.fill : UO.neutral;
        if (!colorIdx.has(colr)) (colorIdx.set(colr, colorIdx.size), units.colors.push(colr));
        units.col[i] = colorIdx.get(colr);
      };
      gOrder.forEach((g, n) => {
        const it = dItems.get(g.id);
        const ma = tZ + 0.2 * T.zoom * (n / Math.max(1, gOrder.length - 1));
        addUnit(byId.get(g.id), 0, tD + it.delay + it.dur + 0.005, 0.2, ma, ma + 0.8 * T.zoom, g.cx, g.cy, Math.max(S.s, Math.min(g.r.w, g.r.h) * 0.5), g.slot);
      });
      // the rest fill the grid row by row outward from the logo band (above and below together), each row wiping
      // left to right; rows start ever sooner after one another, so the front is a stepped diagonal that accelerates
      const bulk = queue;
      const rowOf = sl => Math.round((sl[1] < band[0] ? band[0] - sl[1] : sl[1] - band[1]) / S.p);
      freeO.sort((a, b) => rowOf(a) - rowOf(b) || a[0] - b[0] || a[1] - b[1]);
      const mo = Math.min(freeO.length, bulk.length);
      const a0 = tZ + 0.35 * T.zoom,
        a1 = tR + T.fill;
      const wipe = Math.min(T.grow, (a1 - a0) / 2);
      const dMax = mo ? rowOf(freeO[mo - 1]) : 0;
      for (let j = 0; j < mo; j++) {
        const sl = freeO[j];
        const ta = a0 + (a1 - wipe - a0) * Math.sqrt(dMax ? rowOf(sl) / dMax : 0) + wipe * clamp((sl[0] - cx0) / C.w, 0, 1);
        addUnit(bulk[j], 1, ta, grow, ta, ta + grow, 0, 0, S.s * 0.15, sl);
      }
      push("D", stay(keep), Math.max(0, a1 + grow - t));
      // E: the logo band fills in whole rows from the outside in (the last partial row centred: clean edges against
      // the logos), wiping left to right
      const tE = t;
      const late = bulk.slice(mo);
      const pool = [...S.I, ...freeO.slice(mo)].sort((a, b) => Math.abs(b[1] - centre.y) - Math.abs(a[1] - centre.y) || Math.abs(a[0] - centre.x) - Math.abs(b[0] - centre.x)).slice(0, late.length);
      late.forEach((b, j) => {
        const sl = pool[j];
        const ta = tE + T.grow * clamp((sl[0] - cx0) / C.w, 0, 1);
        addUnit(b, 1, ta, grow, ta, ta + grow, 0, 0, S.s * 0.15, sl);
      });
      if (ui !== need) throw new Error(`BrandGrid: unit fill placed ${ui} of ${need} squares`);
      push("E", stay(keep), (late.length ? T.grow + grow : 0) + T.final);
      result.marks.E = tE;
      cur = keep;
      queue = [];
      result.units = units;
      result.scale = {
        pitch: S.p,
        side: S.s,
        final: k,
        squares: need,
        slots: S.nO + S.nI,
        marks: { condense: tD, pullback: tZ, fill: tR, band: tE },
      };
      notes.push(`scale: ${G} grid logos condense into squares, ${k} remain; ${need} squares at ${S.p.toFixed(1)}px pitch`);
      return true;
    };

    let scaled = false;
    if (queue.length) {
      result.marks.C = t;
      push("C", stay(cur), T.saturate);
      result.marks.D = t;
      scaled = (o.scale === true || (o.scale === "auto" && rec.mode === "cohorts")) && scaleSequence();
    }
    if (queue.length && !scaled) {
      // Phase D: throughput — rotate groups of cells, never increasing density
      const slotOf = new Map(); // cell index -> id
      for (const [id, r] of cur) slotOf.set(curGrid.cells.indexOf(r.cell), id);
      const free = [...slotOf.keys()].filter(i => !anchorSet.has(slotOf.get(i)));
      const groups = rotationGroups(free, curGrid, o.rotation === "auto" ? mode.rotation : o.rotation, rng(o.seed + 7));
      const G = groups.length;
      // turnover accelerates: exposure and swap times shrink per wave down to exposureMin (recognition floor)
      let exp = T.exposure;
      const expMin = Math.min(T.exposure, T.exposureMin ?? T.exposure);
      const swapK = () => Math.max(0.5, exp / T.exposure);
      const swapTimeOf = () => (T.swapOut + T.swapIn + T.waveSpread * 0.5) * swapK();
      const minEveryOf = () => Math.max(0.35, (exp + swapTimeOf()) / Math.max(1, G));
      let every = Math.max(minEveryOf(), T.rotateEvery ?? Math.max(minEveryOf(), 1.6));
      let gi = 0;
      // when each visible logo became fully visible (expansion entrants included), so no rotation cuts its exposure
      const fullAt = new Map();
      for (const st of steps) for (const [id, it] of st.items) if (it.kind === "enter" || it.kind === "move") fullAt.set(id, st.t0 + (it.delay || 0) + (it.dur || 0));
      const budget = T.throughput === "auto" || T.throughput == null ? (T.throughputMax ?? 180) : T.throughput;
      const tEnd = t + budget;
      if (!G) notes.push(`${queue.length} brand(s) not shown: anchors occupy every visible slot, so nothing can rotate`);
      while (G && queue.length && t < tEnd) {
        const group = groups[gi % G];
        gi++;
        const ready = Math.max(0, ...group.map(i => (fullAt.get(slotOf.get(i)) ?? 0) + exp));
        if (ready > t + 1e-6) push("D", new Map([...cur].map(([id, r]) => [id, { kind: "stay", to: r }])), ready - t);
        const items = new Map();
        for (const [i, id] of slotOf) {
          if (!group.includes(i)) items.set(id, { kind: "stay", to: cur.get(id) });
        }
        const keys = new Map(group.map(i => [i, groupKey(curGrid.cells[i], o.rotation === "auto" ? mode.rotation : o.rotation)]));
        const order = [...keys.keys()].sort((a, b) => keys.get(a) - keys.get(b) || a - b);
        const k = swapK();
        const stag = order.length > 1 ? Math.min(T.stagger * 0.6, (T.waveSpread * 0.5) / (order.length - 1)) * k : 0;
        order.forEach((i, n) => {
          const oldId = slotOf.get(i);
          // a partial final group: slots without a replacement keep their occupant
          if (!queue.length) return items.set(oldId, { kind: "stay", to: cur.get(oldId) });
          const nb = queue.shift();
          const oldR = cur.get(oldId);
          const nr = rectAt(nb, curGrid.cells[i], sizeIn(nb, curGrid, lastArea, o));
          const d = n * stag;
          items.set(oldId, { kind: "exit", from: oldR, delay: d, dur: T.swapOut * k, drift: null });
          items.set(nb.id, { kind: "enter", to: nr, delay: d + T.swapOut * k + 0.05, dur: T.swapIn * k, drift: null });
          cur.delete(oldId);
          cur.set(nb.id, nr);
          slotOf.set(i, nb.id);
        });
        const step = push("D", items, 0);
        for (const [id, it] of items) if (it.kind === "enter") fullAt.set(id, step.t0 + it.delay + it.dur);
        step.t1 = Math.max(step.t1, step.t0 + every);
        t = step.t1;
        exp = Math.max(expMin, exp * T.rotateAccelerate);
        every = Math.max(minEveryOf(), every * T.rotateAccelerate);
      }
      // let every visible throughput entrant (not only the last wave) reach its exposure before anything else changes
      const needed = Math.max(0, ...[...cur.keys()].filter(id => fullAt.has(id)).map(id => fullAt.get(id) + exp)) - t;
      if (needed > 0) push("D", new Map([...cur].map(([id, r]) => [id, { kind: "stay", to: r }])), needed);
      if (queue.length && G) notes.push(`${queue.length} brand(s) not shown within the ${budget}s throughput budget`);
      // Phase E prep: optionally return to the lead brands
      if (o.final === "prominent") {
        // visible lead brands and anchors keep their cells; only other occupants make way for missing leads
        const lead = ordered.slice(0, target);
        const leadSet = new Set(lead.map(b => b.id));
        const missing = lead.filter(b => !cur.has(b.id));
        const want = new Map();
        const items = new Map();
        let n = 0;
        for (const [i, id] of [...slotOf].sort((a, b) => curGrid.cells[a[0]].d - curGrid.cells[b[0]].d || a[0] - b[0])) {
          const r = cur.get(id);
          if (leadSet.has(id) || anchorSet.has(id) || !missing.length) {
            items.set(id, { kind: "stay", to: r });
            want.set(id, r);
            continue;
          }
          const nb = missing.shift();
          const nr = rectAt(nb, curGrid.cells[i], sizeIn(nb, curGrid, lastArea, o));
          const d = n++ * Math.min(T.stagger * 0.5, 0.02);
          items.set(id, { kind: "exit", from: r, delay: d, dur: T.swapOut, drift: null });
          items.set(nb.id, { kind: "enter", to: nr, delay: d + T.swapOut + 0.05, dur: T.swapIn, drift: null });
          want.set(nb.id, nr);
        }
        if (n) push("D", items, 0.2);
        cur = want;
      }
    }
    // Phase E: final reveal (stable representative composition); the scale sequence already held it
    if (!scaled) {
      result.marks.E = t;
      push("E", stay(cur), T.final);
    }
    // Phase F: departure, then a short empty white beat
    result.marks.F = t;
    if (scaled) {
      // the squares leave first, in the exit's own order (later arrivals first for reverse), then the logos
      const u = result.units,
        C = f.content,
        n = u.ids.length;
      const span = Math.max(0, T.unitsOut - UNIT_OUT);
      let lo = Infinity,
        hi = -Infinity;
      const raw = new Float64Array(n);
      for (let i = 0; i < n; i++) {
        raw[i] = exitKey(o.exit, (u.x1[i] - C.x) / C.w, (u.y1[i] - C.y) / C.h, u.ta[i] / Math.max(1, t));
        lo = Math.min(lo, raw[i]);
        hi = Math.max(hi, raw[i]);
      }
      let first = Infinity,
        last = 0;
      for (let i = 0; i < n; i++) {
        u.to[i] = t + (hi > lo ? ((raw[i] - lo) / (hi - lo)) * span : 0);
        first = Math.min(first, u.ta[i]);
        last = Math.max(last, u.to[i] + UNIT_OUT);
      }
      u.first = first;
      u.last = last;
      u.spans = unitSpans(u);
      push("F", stay(cur), T.unitsOut);
    }
    const exitItems = new Map();
    const keys = new Map();
    const order = new Map(ordered.map((b, i) => [b.id, i]));
    for (const [id, r] of cur) {
      const nx = (r.x + r.w / 2 - f.content.x) / f.content.w,
        ny = (r.y + r.h / 2 - f.content.y) / f.content.h;
      keys.set(id, exitKey(o.exit, nx, ny, order.get(id)));
    }
    const ed = orderDelays(keys, T.exitSpread, 0.08);
    for (const [id, r] of cur) {
      const cx = r.x + r.w / 2 - centre.x,
        cy = r.y + r.h / 2 - centre.y,
        d = Math.hypot(cx, cy) || 1;
      const drift = !o.drift ? null : o.exit === "cascade" ? { x: o.drift * 0.5, y: o.drift } : o.exit === "sweep" ? { x: o.drift * 1.5, y: 0 } : { x: (cx / d) * o.drift, y: (cy / d) * o.drift };
      exitItems.set(id, { kind: "exit", from: r, delay: ed.get(id), dur: T.exitFade, drift });
    }
    const exitDraft = { phase: "F", t0: 0, t1: Math.max(...[...exitItems.values()].map(itemEnd), 0), items: exitItems };
    if (stepViolations(exitDraft, byId, f, ease, o.samples).size) {
      for (const it of exitItems.values()) it.drift = null;
      notes.push("departure: drift removed (clear space)");
    }
    push("F", exitItems, 0);
    result.marks.conclude = t;
    push("F", new Map(), T.conclude);
    result.marks.end = t;
    result.duration = t;
    result.maxPresent = Math.max(...steps.map(s => s.items.size), 0);
    result.planMs = (typeof performance !== "undefined" ? performance.now() : Date.now()) - t0;
    return result;
  }

  const median = xs => {
    const s = xs.slice().sort((a, b) => a - b);
    return s.length ? s[Math.floor(s.length / 2)] : 1;
  };
  const sameRect = (a, b) => Math.abs(a.x - b.x) < 0.01 && Math.abs(a.y - b.y) < 0.01 && Math.abs(a.h - b.h) < 0.01;
  const groupKey = (cell, kind) => (kind === "rows" ? cell.col : kind === "columns" ? cell.row : cell.d);

  function rotationGroups(slots, g, kind, rand) {
    if (!ROTATIONS.includes(kind)) throw new Error(`BrandGrid: unknown rotation "${kind}" (${ROTATIONS.join(", ")})`);
    const by = fn => {
      const m = new Map();
      for (const i of slots) {
        const k = fn(g.cells[i]);
        if (!m.has(k)) m.set(k, []);
        m.get(k).push(i);
      }
      return [...m.entries()].sort((a, b) => (a[0] < b[0] ? -1 : 1)).map(e => e[1]);
    };
    let groups;
    if (kind === "rows") groups = by(c => c.row);
    else if (kind === "columns") groups = by(c => c.col);
    else if (kind === "regions") {
      const rx = g.cols >= 4 ? 2 : 1,
        ry = g.rows >= 3 ? 2 : 1;
      groups = by(c => Math.floor((c.row * ry) / g.rows) * rx + Math.floor((c.col * rx) / g.cols));
      // alternate diagonally opposite regions so turnover sweeps the whole slide
      if (groups.length === 4) groups = [groups[0], groups[3], groups[1], groups[2]];
    } else {
      const size = kind === "scatter" ? Math.max(3, Math.ceil(slots.length / 10)) : Math.max(4, Math.ceil(slots.length / 4));
      const sh = shuffle(slots, rand);
      groups = [];
      for (let i = 0; i < sh.length; i += size) groups.push(sh.slice(i, i + size));
    }
    return groups.filter(x => x.length);
  }

  /** The frame at time t (seconds): present logos. Pure: the renderer and the validator share it. */
  function sample(p, t) {
    const steps = p.steps;
    const ease = easing(p.options.easing);
    let lo = 0,
      hi = steps.length - 1,
      idx = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (steps[mid].t0 <= t) ((idx = mid), (lo = mid + 1));
      else hi = mid - 1;
    }
    const step = steps[Math.max(0, idx)];
    const logos = step && t >= 0 ? sampleStep(step, Math.min(t, step.t1) - step.t0, p.byId, ease) : [];
    return { t, phase: phaseAt(p, t), logos };
  }
  const phaseAt = (p, t) => {
    const m = p.marks;
    if (t >= m.F) return "F";
    if (t >= m.E) return "E";
    if (m.D != null && t >= m.D) return "D";
    if (m.C != null && t >= m.C) return "C";
    if (t >= m.B && m.B > m.A) return "B";
    return "A";
  };

  /**
   * Validate a plan: every sampled frame of every phase (entrance, zoom-out moves, rotation, departure), plus exposure.
   * Mechanical checks only; legal permission and trademark authorization are listed under `review`.
   */
  /** Unit squares never coexist with their brand's logo and never enter a present logo's clear space. */
  function checkUnits(p, logos, t, out, ctx) {
    const u = p.units;
    if (t < u.first || t >= u.last) return;
    const us = unitsAt(p, t);
    if (!us.n) return;
    const cs = 128,
      grid = new Map();
    for (const l of logos) {
      const i = u.idx.get(l.id);
      if (i != null && u.ta[i] <= t && t < u.to[i] + UNIT_OUT) out(ctx, "unit-duplicate", l.id, "logo and its unit square shown at once");
      const c = clearOf(p.byId.get(l.id), l.h);
      const r = [l.x - c, l.y - c, l.x + l.w + c, l.y + l.h + c, l.id];
      for (let a = Math.floor(r[0] / cs); a <= Math.floor(r[2] / cs); a++)
        for (let b = Math.floor(r[1] / cs); b <= Math.floor(r[3] / cs); b++) {
          const k = a * 4096 + b;
          if (!grid.has(k)) grid.set(k, []);
          grid.get(k).push(r);
        }
    }
    if (!grid.size) return;
    for (let j = 0; j < us.n; j++) {
      const h = us.s[j] / 2,
        x = us.x[j],
        y = us.y[j];
      for (let a = Math.floor((x - h) / cs); a <= Math.floor((x + h) / cs); a++)
        for (let b = Math.floor((y - h) / cs); b <= Math.floor((y + h) / cs); b++)
          for (const r of grid.get(a * 4096 + b) || []) if (x + h > r[0] + 0.01 && x - h < r[2] - 0.01 && y + h > r[1] + 0.01 && y - h < r[3] - 0.01) out(ctx, "unit-clear-space", r[4], `square for ${u.ids[us.i[j]]} enters the clear space`);
    }
  }

  function validate(p, resolved, options = {}) {
    const t0 = typeof performance !== "undefined" ? performance.now() : Date.now();
    const o = p.options;
    const errors = [],
      warnings = [...(resolved?.warnings || [])];
    const seen = new Set();
    let frames = 0;
    const out = (ctx, code, id, detail) => {
      const k = `${code}|${id}|${ctx.phase}`;
      if (seen.has(k)) return;
      seen.add(k);
      errors.push({ code, id, phase: ctx.phase, t: +ctx.t.toFixed(3), detail });
    };
    const ease = easing(o.easing);
    for (const step of p.steps) {
      for (const u of stepTimes(step, options.samples || o.samples)) {
        frames++;
        const logos = sampleStep(step, u, p.byId, ease);
        const ids = new Set();
        for (const l of logos) {
          if (ids.has(l.id)) out({ phase: step.phase, t: step.t0 + u }, "duplicate", l.id, "logo shown twice at once");
          ids.add(l.id);
        }
        checkFrame(logos, p.byId, p.frame, out, { phase: step.phase, t: step.t0 + u });
        if (p.units) checkUnits(p, logos, step.t0 + u, out, { phase: step.phase, t: step.t0 + u });
      }
      // movement and scaling only where permitted (checked on the items: a frame pair cannot tell a move from a swap)
      for (const [id, it] of step.items) {
        const b = p.byId.get(id);
        if (it.kind === "move" && !b.allow.move) out({ phase: step.phase, t: step.t0 }, "move", id, "moves a brand that does not permit movement");
        if (it.kind === "move" && Math.abs(it.from.h - it.to.h) > 0.01 && !b.allow.scale) out({ phase: step.phase, t: step.t0 }, "scale", id, "animates the size of a brand that does not permit scaling");
      }
    }
    // exposure during throughput: each logo that leaves before the final reveal stays fully visible long enough
    if (p.marks.D != null) {
      const floorExp = Math.min(o.timing.exposure, o.timing.exposureMin ?? o.timing.exposure);
      const full = new Map(); // id -> [start, end]
      const dt = 0.05;
      for (let t = p.marks.A; t <= p.marks.E + EPS; t += dt) {
        const fr = sample(p, t);
        const now = new Set();
        for (const l of fr.logos)
          if (l.opacity >= 1) {
            now.add(l.id);
            const r = full.get(l.id);
            if (!r || r.closed) full.set(l.id, { start: t, end: t, closed: false, prev: r });
            else r.end = t;
          }
        for (const [id, r] of full) if (!r.closed && !now.has(id)) r.closed = true;
      }
      for (const [id, r] of full) if (r.closed && r.end - r.start + dt < floorExp - 0.1 && r.end < p.marks.E) warnings.push(`${id}: visible ${(r.end - r.start + dt).toFixed(2)}s during throughput, below the ${floorExp}s exposure floor`);
    }
    if (p.units) {
      // every brand ends either as a final logo or as exactly one square
      const t = p.marks.F - 1e-6,
        fr = sample(p, t),
        us = unitsAt(p, t);
      if (fr.logos.length + us.n !== p.count) errors.push({ code: "unit-count", id: "", phase: "E", t: +t.toFixed(3), detail: `${fr.logos.length} logos + ${us.n} squares != ${p.count} brands` });
    }
    if (p.options.synthetic && !options.labelled && options.labelled !== undefined) errors.push({ code: "synthetic-label", id: "", phase: "", t: 0, detail: "synthetic brands need a visible synthetic-data label" });
    for (const u of p.display?.unfit || [])
      errors.push({
        code: "display-fit",
        id: u.id,
        phase: "",
        t: 0,
        detail: `needs ${Math.ceil(u.need.w)}x${Math.ceil(u.need.h)} CSS px for its minimum size and clear space, the content area is ${Math.floor(u.have.w)}x${Math.floor(u.have.h)} at display scale ${p.display.scale}: hidden`,
      });
    if (p.options.counter != null) errors.push({ code: "counter", id: "", phase: "", t: 0, detail: "counter is not supported: the slide shows logos only and conveys scale through space and turnover (each brand is one customer)" });
    return {
      ok: errors.length === 0,
      errors,
      warnings,
      excluded: resolved?.excluded || [],
      review: resolved?.review || [],
      notes: p.notes,
      stats: { frames, ms: Math.round(((typeof performance !== "undefined" ? performance.now() : Date.now()) - t0) * 10) / 10 },
      scope: "mechanical brand constraints only; legal permission and trademark authorization need human review",
    };
  }

  // ---------- synthetic brands ----------
  // Fictional, clearly labelled demonstration brands (never real customers) with varied aspect ratios and constraints,
  // including some that forbid fading or movement so the fallbacks show up in the reference decks.
  const SYL = ["nor", "vex", "kal", "mo", "ra", "lu", "zen", "tri", "qua", "bel", "dor", "fin", "sa", "tel", "ix", "an", "ova", "pel", "ri", "gon", "cor", "vi", "mar", "ten", "ul", "sy", "lo", "ka", "bri", "ost"];
  const PALETTE = ["#0969DA", "#8250DF", "#BF3989", "#1A7F37", "#9A6700", "#CF222E", "#1F2328", "#0550AE", "#6639BA", "#953800", "#116329", "#57606A"];
  function synthetic(n, options = {}) {
    const rand = rng(options.seed ?? 42);
    const names = new Set();
    const out = [];
    for (let i = 0; i < n; i++) {
      let name;
      do {
        const k = 2 + Math.floor(rand() * 2);
        name = Array.from({ length: k }, () => SYL[Math.floor(rand() * SYL.length)]).join("");
        name = name[0].toUpperCase() + name.slice(1);
      } while (names.has(name) || name.length > 8);
      names.add(name);
      const color = PALETTE[Math.floor(rand() * PALETTE.length)];
      const shape = Math.floor(rand() * 6);
      const kind = rand() < 0.55 ? "mark" : rand() < 0.6 ? "duo" : "trio";
      const second = Math.floor(rand() * 6);
      const mark = (x, y, s, k = shape) => {
        const c = s / 2;
        switch (k) {
          case 0:
            return `<circle cx="${x + c}" cy="${y + c}" r="${c}"/>`;
          case 1:
            return `<rect x="${x}" y="${y}" width="${s}" height="${s}" rx="${s * 0.22}"/>`;
          case 2:
            return `<path d="M${x + c} ${y}L${x + s} ${y + s}H${x}Z"/>`;
          case 3:
            return `<path d="M${x + c} ${y}L${x + s} ${y + c}L${x + c} ${y + s}L${x} ${y + c}Z"/>`;
          case 4:
            return `<circle cx="${x + c}" cy="${y + c}" r="${c}"/><circle cx="${x + c}" cy="${y + c}" r="${c * 0.45}" fill="#fff"/>`;
          default:
            return `<path d="M${x + s * 0.25} ${y}H${x + s * 0.75}L${x + s} ${y + c}L${x + s * 0.75} ${y + s}H${x + s * 0.25}L${x} ${y + c}Z"/>`;
        }
      };
      // Mark-only art (no text): a single shape, an overlapping duo or a row of three, so aspects still vary.
      let vw, vh, body;
      if (kind === "mark") ((vw = 100), (vh = 100), (body = mark(0, 0, 100)));
      else if (kind === "duo") ((vw = 160), (vh = 100), (body = mark(0, 0, 100) + `<g fill-opacity="0.55">${mark(60, 0, 100, second)}</g>`));
      else ((vw = 248), (vh = 80), (body = mark(0, 0, 80) + mark(84, 0, 80, second) + mark(168, 0, 80)));
      const id = `synthetic-${String(i + 1).padStart(4, "0")}-${name.toLowerCase()}`;
      const r = rand();
      const transforms = { status: "verified", scale: "allowed", move: "allowed", opacity: "allowed", clip: "prohibited", rotate: "prohibited", recolor: "prohibited", effects: "prohibited" };
      if (r < 0.08) transforms.opacity = "prohibited";
      else if (r < 0.16) transforms.move = "prohibited";
      const minH = kind === "mark" ? 40 : kind === "duo" ? 36 : 32;
      const ratio = [0.25, 0.33, 0.5][Math.floor(rand() * 3)];
      out.push({
        id,
        name: `${name} (synthetic)`,
        aspect: vw / vh,
        fill: color,
        synthetic: true,
        svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${vw} ${vh}" width="100%" height="100%" fill="${color}" aria-hidden="true">${body}</svg>`,
        meta: {
          id,
          name,
          status: "verified",
          variants: [
            {
              id: "primary",
              asset: { kind: "local" },
              approved: "verified",
              background: "verified",
              // white knockouts are part of the synthetic artwork, so its colourway approves them explicitly
              colors: { status: "verified", fills: /fill="#fff"/.test(body) ? [color, "#FFFFFF"] : [color] },
              aspect: vw / vh,
              minSize: { status: "verified", heightPx: minH },
              clearSpace: { status: "verified", ratio, basis: "height" },
              transforms,
            },
          ],
          usage: { status: "verified", commercialUse: "allowed", customerShowcase: "allowed", endorsement: "allowed" },
          issues: [],
        },
      });
    }
    return out;
  }

  // ---------- font ----------
  const fontLoads = new Map();
  /** Lazy-load the upstream glyph font once per URL (FontFace); resolves true when usable. */
  function loadFont(url, family = "CracktroSimpleIcons") {
    if (!url || typeof FontFace === "undefined" || typeof document === "undefined") return Promise.resolve(false);
    if (!fontLoads.has(url))
      fontLoads.set(
        url,
        new FontFace(family, `url(${JSON.stringify(url)}) format("woff2")`, { display: "block" })
          .load()
          .then(face => (document.fonts.add(face), true))
          .catch(err => (console.warn(`BrandGrid: font ${url} failed to load`, err), false))
      );
    return fontLoads.get(url);
  }

  // ---------- slide ----------
  const CSS = `
  .slide.bgd { background: #fff !important; color: #1f2328; color-scheme: light; overflow: hidden; }
  .slide.bgd.active, .slide.bgd.leaving { filter: none; }
  /* concept-slide template (The factory mindset): no band push or fade; the slide's own choreography carries the motion.
     Leaving mid-sequence, the field slides out to the left like concept copy, only when every brand permits moving,
     fading and clipping (bgd-mv); otherwise logos that permit opacity fade out and the rest disappear instantly (nf).
     A leaving slide turns transparent and sits on top, so the next (white) slide shows through. */
  .slide.bgd:is(.up-in, .down-in, .leaving) { animation: none; }
  .slide.bgd.fadeout { opacity: 1; }
  .slide.bgd:is(.fadeout, .leaving) { z-index: 3; background: transparent !important; }
  .slide.bgd:is(.fadeout, .leaving) .bgd-field.bgd-mv { animation: bgd-lo .55s cubic-bezier(.6,0,.85,.3) both; }
  .slide.bgd:is(.fadeout, .leaving) .bgd-field:not(.bgd-mv) .bgd-l { opacity: 0 !important; transition: opacity .45s ease-in; }
  .slide.bgd:is(.fadeout, .leaving) .bgd-field:not(.bgd-mv) .bgd-u { opacity: 0; transition: opacity .45s ease-in; }
  .slide.bgd:is(.fadeout, .leaving) .bgd-field:not(.bgd-mv) .bgd-l.nf, .slide.bgd:is(.fadeout, .leaving) .bgd-tag { visibility: hidden !important; transition: none; }
  @keyframes bgd-lo { to { opacity: 0; transform: translateX(-1500px); } }
  @media (prefers-reduced-motion: reduce) { .slide.bgd:is(.fadeout, .leaving) .bgd-field { animation: none; visibility: hidden; } }
  .bgd-title { position: absolute; left: var(--bgd-m); right: var(--bgd-m); top: calc(var(--bgd-m) * .5); height: var(--bgd-tb); display: flex;
    flex-direction: column; justify-content: center; align-items: center; text-align: center; margin: 0; }
  .bgd-title h2 { margin: 0; font: 700 64px/1.1 var(--display, var(--sans, sans-serif)); letter-spacing: -.01em; color: #1f2328; }
  .bgd-title p { margin: 10px 0 0; font: 400 30px/1.3 var(--sans, sans-serif); color: #59636e; }
  .bgd-field { position: absolute; inset: 0; contain: strict; }
  .bgd-l { position: absolute; left: 0; top: 0; transform-origin: 0 0; opacity: 0; visibility: hidden; }
  .bgd-l > * { display: block; width: 100%; height: 100%; }
  .bgd-u { position: absolute; left: 0; top: 0; width: 100%; height: 100%; pointer-events: none; }
  .bgd-l img { object-fit: fill; }
  .bgd-wait .bgd-l.g { visibility: hidden !important; }
  .bgd-tag { position: absolute; right: 28px; bottom: 18px; font: 500 20px/1 var(--mono, monospace); color: #59636e; background: #f6f8fa;
    border: 1px solid #d1d9e0; border-radius: 6px; padding: 6px 10px; }
  .bgd-tag.draft { right: auto; left: 28px; color: #9a6700; border-color: #d4a72c; background: #fff8c5; }
  .bgd-tag.fit { bottom: auto; top: 18px; color: #9a6700; border-color: #d4a72c; background: #fff8c5; }
  .bgd-tag[hidden] { display: none; }
  .bgd-sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }`;

  function ensureCss() {
    if (typeof document === "undefined" || document.getElementById("bgd-css")) return;
    const s = document.createElement("style");
    s.id = "bgd-css";
    s.textContent = CSS;
    document.head.appendChild(s);
  }

  /**
   * A Cracktro slide object. config: { brands, catalog | upstream/local/registry, title, subtitle, fontUrl,
   * syntheticLabel, ...layout and choreography options }. Returns the slide plus `plan` and a lazily computed `report` (validation).
   */
  function slide(config) {
    const cat = config.catalog || catalog({ upstream: config.upstream, local: config.local, registry: config.registry });
    const opts = { ...config, title: !!(config.title || config.subtitle) };
    const resolved = resolve(config.brands, cat, opts);
    // display scale: "auto" (default) measures the rendered stage on entry and after a resize and re-plans when the
    // conservative plan scale changes, so pixel minima hold on the audience's display; a number pins it. Until measured
    // (and for the 1920x1080 PDF export) the plan is made at scale 1. Plans are cached per scale (resize back and forth).
    const autoScale = config.displayScale == null || config.displayScale === "auto";
    const plans = new Map();
    const planAt = k => {
      const q = planScale(k);
      if (!plans.has(q)) {
        if (plans.size >= 4) plans.delete(plans.keys().next().value);
        plans.set(q, plan(resolved.brands, { ...opts, displayScale: q }));
      }
      return plans.get(q);
    };
    let p = planAt(autoScale ? 1 : config.displayScale);
    // validated on first read (authoring tools, tests): a long plan validates in about a second, so deck load does not wait for it
    let report = null;
    const o = p.options;
    const deck = root.CracktroDeck;
    const now = () => (deck?.now ? deck.now() : performance.now());
    const reduced = () => !!(deck?.reducedMotion ? deck.reducedMotion() : root.matchMedia?.("(prefers-reduced-motion: reduce)").matches);
    const el = document.createElement("section");
    el.className = "slide bgd";
    el.style.setProperty("--bgd-m", o.margin + "px");
    el.style.setProperty("--bgd-tb", o.titleBand + "px");
    if (config.title || config.subtitle) {
      const t = document.createElement("header");
      t.className = "bgd-title";
      if (config.title) t.appendChild(Object.assign(document.createElement("h2"), { textContent: config.title }));
      if (config.subtitle) t.appendChild(Object.assign(document.createElement("p"), { textContent: config.subtitle }));
      el.appendChild(t);
    }
    const field = document.createElement("div");
    field.className = "bgd-field";
    field.setAttribute("role", "img");
    const names = resolved.brands.map(b => b.name);
    // every brand is named (logos are aria-hidden and rotate): screen readers get the complete list, never a prefix
    field.setAttribute("aria-label", `${names.length} logos${o.synthetic ? " (synthetic demonstration data)" : ""}${names.length ? ": " + names.join(", ") : ""}`);
    el.appendChild(field);
    if (resolved.brands.length && resolved.brands.every(b => b.allow.move && b.allow.opacity && b.allow.clip)) field.classList.add("bgd-mv");
    // logos only by default: the synthetic-data label lives in the accessible name and notes unless asked on stage
    if (o.synthetic && config.syntheticLabel) el.appendChild(Object.assign(document.createElement("div"), { className: "bgd-tag", textContent: config.syntheticLabel }));
    if (resolved.brands.some(b => b.draft) || o.compliance === "draft") el.appendChild(Object.assign(document.createElement("div"), { className: "bgd-tag draft", textContent: "Draft: brand compliance not validated" }));
    // shown only while some brand cannot fit at its pixel minimum on this display (hidden, never shrunk)
    const fitTag = el.appendChild(Object.assign(document.createElement("div"), { className: "bgd-tag fit", hidden: true }));
    const showFit = () => {
      const n = p.display.unfit.length;
      fitTag.hidden = !n;
      fitTag.textContent = n ? `${n === p.display.requested ? "All" : n} of ${p.display.requested} logos hidden: display too small for their minimum size` : "";
      if (n) console.warn(`BrandGrid: ${p.notes.find(x => x.includes("cannot fit")) || `${n} brand(s) cannot fit`}`);
    };
    showFit();
    const needsFont = resolved.brands.some(b => b.render.kind === "glyph");

    // slot pool: created on first entry, reused forever (no DOM growth across visits)
    const pool = [];
    const slotOf = new Map(); // id -> slot
    let built = false;
    let cv = null,
      cx = null,
      uOrder = null,
      unitT = NaN;
    const ust = {};
    const drawUnits = t => {
      const u = p.units;
      if (!cx || (unitT === unitT && !unitsChange(u.spans, unitT, t) && unitT < u.first === t < u.first && unitT < u.last === t < u.last)) return;
      unitT = t;
      cx.clearRect(0, 0, cv.width, cv.height);
      if (t < u.first || t >= u.last) return;
      let col = -1;
      for (let j = 0; j < uOrder.length; j++) {
        const i = uOrder[j];
        if (!unitState(u, i, t, ust)) continue;
        if (u.col[i] !== col) ((col = u.col[i]), (cx.fillStyle = u.colors[col]));
        cx.globalAlpha = ust.a;
        cx.fillRect(ust.x - ust.s / 2, ust.y - ust.s / 2, ust.s, ust.s);
      }
      cx.globalAlpha = 1;
    };
    const build = () => {
      if (built) return;
      built = true;
      ensureCss();
      if (autoScale && !listening && typeof root.addEventListener === "function") {
        listening = true;
        root.addEventListener("resize", () => (dirty = true));
      }
      if (p.units) {
        // unit squares (one per brand beyond the logos on stage): a single canvas under the logos, redrawn only
        // while some square changes
        cv = document.createElement("canvas");
        cv.className = "bgd-u";
        cv.width = p.frame.W;
        cv.height = p.frame.H;
        cv.setAttribute("aria-hidden", "true");
        field.prepend(cv);
        cx = cv.getContext("2d");
        // colour-sorted draw order batches fillStyle changes
        uOrder = Int32Array.from({ length: p.units.n }, (_, i) => i).sort((a, b) => p.units.col[a] - p.units.col[b]);
      }
      for (let i = 0; i < (p.maxPresent || 0); i++) {
        const d = document.createElement("div");
        d.className = "bgd-l";
        field.appendChild(d);
        pool.push({ el: d, id: null, tf: "", op: "" });
      }
      if (needsFont) {
        field.classList.add("bgd-wait");
        loadFont(config.fontUrl, resolved.brands.find(b => b.render.kind === "glyph").render.family).then(ok => ok && field.classList.remove("bgd-wait"));
      }
    };
    const assign = (s, b) => {
      s.id = b.id;
      const e = s.el;
      e.style.width = b.aspect * 100 + "px";
      e.style.height = "100px";
      e.classList.toggle("g", b.render.kind === "glyph");
      e.classList.toggle("nf", !b.allow.opacity);
      e.setAttribute("aria-hidden", "true");
      const r = b.render;
      if (r.kind === "svg" || r.kind === "img") {
        // third-party SVG is never parsed into the document: an <img> renders it with scripting and external loads disabled
        e.innerHTML = "";
        const img = document.createElement("img");
        img.alt = "";
        img.decoding = "async";
        img.draggable = false;
        if (r.kind === "svg") {
          const markup = /^\s*(?:<\?xml[^>]*>\s*)?<svg\b[^>]*\sxmlns\s*=/i.test(r.markup) ? r.markup : String(r.markup).replace(/<svg\b/i, '<svg xmlns="http://www.w3.org/2000/svg"');
          img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(markup);
        } else {
          img.src = r.src;
          img.onload = () => {
            const a = img.naturalWidth / img.naturalHeight;
            if (img.naturalHeight && Math.abs(a - b.aspect) / b.aspect > 0.02) console.warn(`BrandGrid: ${b.id} artwork aspect ${a.toFixed(3)} differs from its declared ${b.aspect.toFixed(3)}`);
          };
        }
        e.appendChild(img);
      } else {
        const [x0, y0, x1, y1] = r.box;
        e.innerHTML = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${x0} ${-y1} ${x1 - x0} ${y1 - y0}" fill="${b.fill}"><text x="0" y="0" font-size="${r.upm}" style="font-family:'${r.family}'">${r.char}</text></svg>`;
      }
    };
    let lastT = NaN;
    const render = t => {
      if (t === lastT) return;
      lastT = t;
      if (p.units) drawUnits(t);
      const fr = sample(p, t);
      const live = new Set();
      for (const l of fr.logos) live.add(l.id);
      for (const s of pool)
        if (s.id && !live.has(s.id)) {
          slotOf.delete(s.id);
          s.id = null;
          if (s.op !== "0") ((s.el.style.opacity = "0"), (s.el.style.visibility = "hidden"), (s.op = "0"));
        }
      for (const l of fr.logos) {
        let s = slotOf.get(l.id);
        if (!s) {
          s = pool.find(x => !x.id);
          if (!s) continue;
          assign(s, p.byId.get(l.id));
          slotOf.set(l.id, s);
          s.el.setAttribute("aria-label", p.byId.get(l.id).name);
        }
        const tf = `translate(${l.x.toFixed(2)}px,${l.y.toFixed(2)}px) scale(${(l.h / 100).toFixed(4)})`;
        if (tf !== s.tf) ((s.el.style.transform = tf), (s.tf = tf));
        const op = l.opacity >= 1 ? "1" : l.opacity.toFixed(3);
        if (op !== s.op) {
          if (s.op === "0" || s.op === "") s.el.style.visibility = "visible";
          s.el.style.opacity = op;
          s.op = op;
        }
      }
    };
    // state: origin is the slide-clock time (ms) of timeline 0; limit stops autoplay at the final reveal until Next
    let origin = 0,
      limit = p.marks.F,
      departing = false;
    const at = (local, t = now()) => {
      origin = t - local * 1000;
    };
    const local = t => Math.min(limit, Math.max(0, (t - origin) / 1000));
    const showFinal = () => {
      departing = false;
      limit = p.marks.F;
      at(p.marks.E + (p.marks.F - p.marks.E) * 0.999);
      render(p.marks.F - 1e-6);
    };
    // adopt the plan for the measured display scale; true when it changed (the DOM pool is rebuilt for it)
    let dirty = false,
      listening = false;
    const adopt = () => {
      dirty = false;
      if (!autoScale) return false;
      const m = measureScale(el, p.frame.W, p.frame.H);
      if (m == null || planScale(m) === p.display.scale) return false;
      p = planAt(m);
      report = null;
      showFit();
      if (built) {
        for (const sl of pool) sl.el.remove?.();
        pool.length = 0;
        slotOf.clear();
        cv?.remove?.();
        cv = cx = uOrder = null;
        built = false;
        build();
      }
      lastT = NaN;
      unitT = NaN;
      return true;
    };
    // after a resize mid-slide: keep the phase (playing, final hold, departure) on the new timeline
    const rescale = () => {
      const was = local(now()),
        oldE = p.marks.E,
        oldF = p.marks.F;
      if (!adopt()) return;
      if (departing) {
        limit = p.marks.end;
        at(p.marks.F + Math.max(0, was - oldF));
      } else if (reduced() || was >= oldF - 1e-3) showFinal();
      else {
        limit = p.marks.F;
        at(was >= oldE ? Math.min(p.marks.E + (was - oldE), p.marks.F) : Math.min(was, p.marks.E));
      }
    };
    const s = {
      el,
      get plan() {
        return p;
      },
      /** CSS px per stage unit the current plan is compliant at (and at every larger scale) */
      get displayScale() {
        return p.display.scale;
      },
      /** A plan compliant when drawn at display scale k (exports, recordings at a chosen width): the current plan when
       * it already is, else one planned for k. */
      planFor(k) {
        return planScale(k) >= p.display.scale ? p : planAt(k);
      },
      get report() {
        return (report ??= validate(p, resolved, { labelled: true }));
      },
      resolved,
      notes: config.notes,
      group: config.group,
      enter(dir) {
        adopt();
        build();
        lastT = NaN;
        unitT = NaN;
        departing = false;
        limit = p.marks.F;
        if (dir < 0 || reduced()) showFinal();
        else at(0);
      },
      tick(t) {
        if (dirty) rescale();
        if (reduced()) {
          if (!departing && lastT !== p.marks.F - 1e-6) showFinal();
          return;
        }
        render(local(t));
      },
      onNext() {
        if (dirty) rescale();
        const l = local(now());
        if (departing) return false;
        if (l < p.marks.E) {
          at(p.marks.E);
          return true;
        }
        departing = true;
        limit = p.marks.end;
        if (reduced()) render(p.marks.end);
        else at(p.marks.F);
        return true;
      },
      onPrev() {
        if (dirty) rescale();
        const l = local(now());
        if (departing) {
          showFinal();
          return true;
        }
        // nothing to replay (reduced motion shows only the final frame; an empty plan has no timeline): let Prev navigate
        if (reduced() || !(p.marks.E > 0)) return false;
        if (l >= p.marks.E || l > 0.6) {
          lastT = NaN;
          at(0);
          return true;
        }
        return false;
      },
      /** ms until autoplay pauses (the final reveal, or the end of a departure): recordings wait for it, Next still skips */
      pending() {
        if (reduced()) return 0;
        // a resize not yet ticked swaps the timeline: measure against the plan the next frame will draw
        if (dirty) rescale();
        const l = local(now());
        return Math.max(0, ((departing ? p.marks.end : p.marks.F) - l) * 1000);
      },
      still() {
        build();
        showFinal();
      },
      /** jump to a timeline time (seconds): previews, recordings and tests */
      seek(t) {
        build();
        departing = t >= p.marks.F;
        limit = departing ? p.marks.end : p.marks.F;
        at(Math.min(t, limit));
        render(Math.min(t, limit));
      },
    };
    return s;
  }

  /**
   * Band theme for Brand Grid rows, after the concept slides' conceptTheme (The factory mindset): a light, gridless,
   * glow-free band, but pure white so the whole viewport (letterbox included) is #FFFFFF. Give each Brand Grid slide
   * its own `group`, list it in `solo` (a header-less row) and set `themes[group] = CracktroBrandGrid.theme()`.
   * The white, gridless, glow-free keys are mandatory: overrides cannot change them, `fixed` keeps skins from
   * overriding them and `snap` makes the runtime jump the background to white instead of easing toward it.
   */
  const THEME_FIXED = ["light", "base", "grid", "pattern", "glow"];
  function theme(o = {}) {
    const required = { light: true, base: [255, 255, 255], grid: [255, 255, 255, 0, 0], pattern: "none", glow: 0 };
    return {
      pal: ["#000000", "#000000", "#000000", "#000000"],
      drift: 0,
      ang: 0,
      cell: 32,
      accent: ["#0969da", "#0550ae", "#ddf4ff", "#0969da"],
      prog: [0],
      ...o,
      ...required,
      fixed: [...new Set([...THEME_FIXED, ...(Array.isArray(o.fixed) ? o.fixed : [])])],
      snap: true,
    };
  }

  return {
    MODES,
    DEFAULTS,
    theme,
    ENTRANCES,
    ROTATIONS,
    EXITS,
    catalog,
    resolve,
    capacity,
    recommend,
    plan,
    sample,
    unitsAt,
    validate,
    synthetic,
    loadFont,
    slide,
    contrast,
    easing,
    planScale,
    measureScale,
    _internal: { fitHeight, minBox, clearOf, gridFor, checkFrame, checkUnits, unitSpans, unitsChange },
  };
});
