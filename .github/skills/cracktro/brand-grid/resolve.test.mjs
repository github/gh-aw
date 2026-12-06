// Regression tests for Brand Grid compliance resolution and inline-SVG rendering. All brands are fictional.
import assert from "node:assert/strict";
import { test } from "node:test";
import BG from "../engine/brand-grid.js";

const RULES = { status: "verified", scale: "allowed", move: "allowed", opacity: "allowed", clip: "prohibited", rotate: "prohibited", recolor: "prohibited", effects: "prohibited" };
const variant = (id, extra = {}) => ({
  id,
  label: id,
  asset: { kind: "local" },
  approved: "verified",
  background: "verified",
  colors: { status: "verified", fills: ["#0A3069"] },
  aspect: 1,
  minSize: { status: "verified", heightPx: 40 },
  clearSpace: { status: "verified", ratio: 0.25, basis: "height" },
  transforms: RULES,
  ...extra,
});
const svg = (fill, body = '<rect width="10" height="10"/>') => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"${fill ? ` fill="${fill}"` : ""}>${body}</svg>`;
const record = (id, variants) => ({ id, name: id, status: "verified", variants });
// upstream index with a single fictional glyph, so `si:` and bare-id selection can be exercised
const upstream = { upm: 1000, family: "Test Icons", rows: "acme|Acme|e001|0A3069|0|0|100|100|1||" };
const local = (id, extra = {}) => ({ id, name: id, aspect: 1, fill: "#0A3069", svg: svg("#0A3069"), ...extra });
const resolveOne = (ids, { entries = [], registry = {}, options = {} } = {}) => BG.resolve(ids, BG.catalog({ upstream, local: entries, registry }), options);

test("an explicit variant must match the selected source", () => {
  const registry = { acme: record("acme", [variant("glyph", { asset: { kind: "simple-icons" } }), variant("art")]) };
  const entries = [local("acme")];
  const si = resolveOne([{ id: "si:acme", variant: "art" }], { entries, registry });
  assert.equal(si.brands.length, 0);
  assert.match(si.excluded[0].reasons.join(), /does not match the selected simple-icons artwork/);
  const loc = resolveOne([{ id: "local:acme", variant: "glyph" }], { entries, registry });
  assert.equal(loc.brands.length, 0);
  assert.match(loc.excluded[0].reasons.join(), /does not match the selected local artwork/);
  // draft mode never lets a mismatched selection through either
  assert.equal(resolveOne([{ id: "local:acme", variant: "glyph" }], { entries, registry, options: { compliance: "draft" } }).brands.length, 0);
});

test("local: never falls back to an upstream-glyph variant", () => {
  const registry = { acme: record("acme", [variant("glyph", { asset: { kind: "simple-icons" } }), variant("art", { approved: "unknown" })]) };
  const r = resolveOne(["local:acme"], { entries: [local("acme")], registry, options: { compliance: "draft" } });
  assert.equal(r.brands[0].variant, "art");
  assert.equal(r.brands[0].source, "local");
  assert.equal(r.brands[0].render.kind, "svg");
});

test("a bare local id never switches to an upstream-glyph variant", () => {
  const registry = { acme: record("acme", [variant("glyph", { asset: { kind: "simple-icons" } })]) };
  const r = resolveOne(["acme"], { entries: [local("acme")], registry });
  assert.equal(r.brands.length, 0);
  assert.match(r.excluded[0].reasons.join(), /no approved white-background variant/);
  const explicit = resolveOne([{ id: "acme", variant: "glyph" }], { entries: [local("acme")], registry, options: { compliance: "draft" } });
  assert.equal(explicit.brands.length, 0);
  assert.match(explicit.excluded[0].reasons.join(), /does not match the selected local artwork/);
  // the upstream glyph is reached only through its own catalog entry
  assert.equal(resolveOne(["si:acme"], { registry }).brands[0].source, "simple-icons");
});

test("SVG colour audit fails closed on stylesheets, inheritance tricks and default black", () => {
  const registry = { acme: record("acme", [variant("art")]) };
  const strict = body => resolveOne(["acme"], { entries: [local("acme", { svg: svg("#0A3069", body) })], registry });
  const blocked = {
    stylesheet: '<style>rect{fill:#000}</style><rect width="1" height="1"/>',
    inherit: '<g fill="inherit"><rect width="1" height="1"/></g>',
    currentColor: '<rect width="1" height="1" fill="currentColor"/>',
    colorAttr: '<g color="#000"><rect width="1" height="1"/></g>',
    filter: '<rect width="1" height="1" filter="invert(1)"/>',
    styleFilter: '<rect width="1" height="1" style="filter:invert(1)"/>',
    important: '<rect width="1" height="1" style="fill:#0A3069 !important"/>',
    animate: '<rect width="1" height="1"><set attributeName="fill" to="#000"/></rect>',
    entity: '<rect width="1" height="1" fill="&#35;000"/>',
    comment: '<!-- x --><rect width="1" height="1"/>',
    unquoted: "<rect width=1 height=1/>",
  };
  for (const [name, body] of Object.entries(blocked)) assert.equal(strict(body).brands.length, 0, name);
  // an element that never sets a fill paints the initial black, even under an unpainted group
  const noRootFill = resolveOne(["acme"], { entries: [local("acme", { fill: "#0A3069", svg: svg(null, '<rect width="1" height="1" fill="#0A3069"/><g><path d="M0 0h1v1z"/></g>') })], registry });
  assert.match(noRootFill.excluded[0].reasons.join(), /#000000 is not an approved/);
  // stroke paints too
  assert.match(strict('<rect width="1" height="1" stroke="#CF222E"/>').excluded[0].reasons.join(), /#CF222E is not an approved/);
  // a fill: none root with explicitly painted children is fine
  const ok = resolveOne(["acme"], { entries: [local("acme", { svg: svg("none", '<rect width="1" height="1" fill="#0A3069"/>') })], registry });
  assert.deepEqual(ok.excluded, []);
});

test("default selection prefers a fully verified compatible variant over an earlier incomplete one", () => {
  const registry = { acme: record("acme", [variant("partial", { background: "unknown" }), variant("complete")]) };
  const r = resolveOne(["acme"], { entries: [local("acme")], registry });
  assert.deepEqual(r.excluded, []);
  assert.equal(r.brands[0].variant, "complete");
});

test("a local variant's asset path replaces inline SVG artwork", () => {
  const registry = { acme: record("acme", [variant("approved-art", { asset: { kind: "local", path: "logos/acme.svg" }, colors: { status: "verified", fills: [] } })]) };
  const r = resolveOne(["acme"], { entries: [local("acme")], registry });
  assert.deepEqual(r.brands[0].render, { kind: "img", src: "logos/acme.svg" });
});

test("duplicates are detected on the canonical brand id, not the requested spelling", () => {
  const registry = { acme: record("acme", [variant("art")]) };
  const r = resolveOne(["acme", "local:acme", "si:acme"], { entries: [local("acme")], registry });
  assert.equal(r.brands.length, 1);
  assert.equal(r.excluded.length, 2);
  for (const e of r.excluded) assert.match(e.reasons[0], /duplicate/);
});

test("verified clear space given only as minPx is kept, with a zero ratio", () => {
  const registry = { acme: record("acme", [variant("art", { clearSpace: { status: "verified", minPx: 30 } })]) };
  const b = resolveOne(["acme"], { entries: [local("acme")], registry }).brands[0];
  assert.deepEqual(b.clear, { ratio: 0, basis: "height", minPx: 30 });
  assert.equal(BG._internal.clearOf(b, 100), 30);
});

test("unapproved artwork colours are rejected regardless of contrast", () => {
  const registry = { acme: record("acme", [variant("art")]) };
  // black has excellent contrast on white but is not the approved dark blue
  const black = resolveOne(["acme"], { entries: [local("acme", { fill: "#000000", svg: svg("#000000") })], registry });
  assert.equal(black.brands.length, 0);
  assert.match(black.excluded[0].reasons.join(), /#000000 is not an approved/);
  // an unpainted root paints the SVG default black
  assert.equal(resolveOne(["acme"], { entries: [local("acme", { fill: undefined, svg: svg(null) })], registry }).brands.length, 0);
  // a declared fill that the artwork does not use is a mismatch
  const lie = resolveOne(["acme"], { entries: [local("acme", { svg: svg("#0A3069", '<rect width="5" height="5" fill="#CF222E"/>') })], registry });
  assert.match(lie.excluded[0].reasons.join(), /#CF222E is not an approved/);
  const wrongDecl = resolveOne(["acme"], { entries: [local("acme", { fill: "#0550AE" })], registry });
  assert.match(wrongDecl.excluded[0].reasons.join(), /declared colour #0550AE does not match/);
  // white is a colour like any other: a knockout is rejected unless the variant approves it
  const knockout = { fill: "#0a3069", svg: svg("#0a3069", '<rect width="10" height="10"/><rect width="5" height="5" style="fill:#fff"/>') };
  assert.match(resolveOne(["acme"], { entries: [local("acme", knockout)], registry }).excluded[0].reasons.join(), /#FFFFFF is not an approved/);
  // with white approved it passes; case and short hex are normalised
  const withWhite = { acme: record("acme", [variant("art", { colors: { status: "verified", fills: ["#0A3069", "#ffffff"] } })]) };
  const ok = resolveOne(["acme"], { entries: [local("acme", knockout)], registry: withWhite });
  assert.deepEqual(ok.excluded, []);
});

test("artwork colours that cannot be verified are not accepted in strict mode", () => {
  const registry = { acme: record("acme", [variant("art")]) };
  const cases = {
    image: local("acme", { svg: undefined, src: "logos/acme.png" }),
    named: local("acme", { svg: svg("black") }),
    gradient: local("acme", { svg: svg("url(#g)") }),
    variable: local("acme", { svg: svg("#0A3069", '<rect width="5" height="5" style="fill:var(--x)"/>') }),
    external: local("acme", { svg: svg("#0A3069", '<use href="https://example.com/a.svg#x"/>') }),
  };
  for (const [name, entry] of Object.entries(cases)) {
    const r = resolveOne(["acme"], { entries: [entry], registry });
    assert.equal(r.brands.length, 0, name);
    assert.match(r.excluded[0].reasons.join(), /cannot be verified/, name);
    const draft = resolveOne(["acme"], { entries: [entry], registry, options: { compliance: "draft" } });
    assert.equal(draft.brands[0]?.draft, true, `${name}: draft previews it, flagged`);
  }
});

test("synthetic brands still resolve strictly", () => {
  const pool = BG.synthetic(64, { seed: 7 });
  const r = BG.resolve(
    pool.map(b => b.id),
    BG.catalog({ local: pool }),
    {}
  );
  assert.deepEqual(r.excluded, []);
  assert.equal(r.brands.length, 64);
});

// minimal DOM: records innerHTML writes so the test can prove SVG markup never reaches the document
const fakeDom = writes => {
  const node = tag => {
    const cls = new Set(),
      attrs = {};
    let html = "";
    const n = {
      tagName: tag.toUpperCase(),
      children: [],
      style: { setProperty() {} },
      set className(v) {
        cls.clear();
        for (const c of String(v).split(/\s+/).filter(Boolean)) cls.add(c);
      },
      get className() {
        return [...cls].join(" ");
      },
      set innerHTML(v) {
        html = String(v);
        writes.push(html);
        if (!html) n.children.length = 0;
      },
      get innerHTML() {
        return html;
      },
      classList: { add: (...c) => c.forEach(x => cls.add(x)), remove: (...c) => c.forEach(x => cls.delete(x)), toggle: (c, on) => ((on ?? !cls.has(c)) ? cls.add(c) : cls.delete(c)), contains: c => cls.has(c) },
      setAttribute: (k, v) => (attrs[k] = String(v)),
      getAttribute: k => attrs[k] ?? null,
      appendChild: c => (n.children.push(c), c),
      prepend: c => n.children.unshift(c),
      getContext: () => null,
    };
    return n;
  };
  return { createElement: node, getElementById: () => ({}), head: node("head") };
};

test("inline SVG renders through an <img> data URL, never as document markup", () => {
  const writes = [];
  const keep = { document: globalThis.document, CracktroDeck: globalThis.CracktroDeck };
  globalThis.document = fakeDom(writes);
  globalThis.CracktroDeck = { now: () => 0, reducedMotion: () => true };
  try {
    const evil = '<svg viewBox="0 0 10 10" fill="#0A3069" onload="alert(1)"><rect width="10" height="10"/></svg>';
    const registry = { acme: record("acme", [variant("art")]) };
    // strict mode refuses the event-handler markup outright; a draft preview still renders it, inertly
    assert.equal(resolveOne(["acme"], { entries: [local("acme", { svg: evil })], registry }).brands.length, 0);
    const s = BG.slide({ brands: ["acme"], local: [local("acme", { svg: evil })], registry, upstream, compliance: "draft" });
    assert.equal(s.resolved.brands.length, 1);
    s.enter(1);
    const field = s.el.children.find(c => c.getAttribute("role") === "img");
    const imgs = field.children.flatMap(c => c.children).filter(c => c.tagName === "IMG");
    assert.equal(imgs.length, 1);
    assert.match(imgs[0].src, /^data:image\/svg\+xml;charset=utf-8,/);
    const markup = decodeURIComponent(imgs[0].src.slice(imgs[0].src.indexOf(",") + 1));
    assert.match(markup, /^<svg xmlns="http:\/\/www.w3.org\/2000\/svg"/, "namespace added so the image decodes");
    assert.equal(imgs[0].alt, "");
    assert.ok(
      writes.every(w => !/<svg/i.test(w)),
      "no SVG markup assigned via innerHTML"
    );
  } finally {
    Object.assign(globalThis, keep);
  }
});

test("the reference deck's local override is a synthetic inline SVG that strict mode accepts", async () => {
  const { readFile } = await import("node:fs/promises");
  const vm = await import("node:vm");
  const code = await readFile(new URL("./reference/deck.js", import.meta.url), "utf8");
  const configs = [];
  const stub = { plan: { recommendation: { label: "" }, capacity: { capacity: 0 } }, notes: "" };
  const window = { CracktroBrandGrid: { ...BG, slide: c => (configs.push(c), { ...stub }) }, CracktroDeck: { h: () => ({}), create() {} } };
  vm.runInNewContext(code, { window });
  const cfg = configs.find(c => c.group === "override");
  assert.ok(cfg, "override slide exists");
  const override = cfg.local[0];
  assert.equal(override.src, undefined);
  assert.equal(override.synthetic, true);
  assert.match(override.name, /synthetic/);
  assert.match(cfg.notes, /Synthetic demonstration data/);
  const r = BG.resolve(cfg.brands, BG.catalog({ local: cfg.local }), {});
  assert.deepEqual(r.excluded, []);
  const b = r.brands.find(x => x.id === override.id);
  assert.equal(b.render.kind, "svg");
  assert.equal(b.source, "synthetic");
  assert.ok(r.review.find(x => x.id === override.id).detail.includes("synthetic"));
});
