import assert from "node:assert/strict";
import { test } from "node:test";
import BG from "../engine/brand-grid.js";
import upstream from "./simple-icons-index.js";
import registry from "./registry.js";

// Synthetic, labelled demonstration brands: fictional names, never customers.
const deck = (n, opts = {}) => {
  const local = BG.synthetic(n, { seed: opts.seed ?? 7 });
  const cat = BG.catalog({ upstream, local, registry });
  const o = { ...opts };
  const resolved = BG.resolve(local.map(b => b.id), cat, o);
  return { local, cat, o, resolved, p: BG.plan(resolved.brands, o) };
};

test("the plan is deterministic for a given seed", () => {
  const a = deck(64).p, b = deck(64).p;
  for (const t of [0.5, 3, 9.25, a.marks.E, a.marks.F + 0.4]) assert.deepEqual(BG.sample(a, t), BG.sample(b, t));
});

test("auto mode follows the thresholds; explicit modes override; unknown modes throw", () => {
  const cases = { 8: "spotlight", 16: "grid", 32: "reveal", 128: "mosaic", 512: "wall", 1024: "cohorts" };
  for (const [n, mode] of Object.entries(cases)) assert.equal(deck(+n).p.mode, mode, `n=${n}`);
  assert.equal(deck(16, { mode: "wall" }).p.mode, "wall");
  assert.throws(() => deck(16, { mode: "carousel" }), /mode/);
});

test("capacity comes from the brand constraints, not the brand count", () => {
  const loose = deck(64).p.capacity.capacity;
  const tight = deck(64, { minLogoHeight: 90 }).p.capacity.capacity;
  assert.ok(tight < loose, `${tight} < ${loose}`);
  const big = deck(256, { minLogoHeight: 90 }).p;
  assert.ok(big.visible <= big.capacity.capacity);
  assert.ok(big.maxPresent <= big.capacity.capacity * 2, "rotation never keeps more than the swapping pairs alive");
});

test("every sampled frame of every reference size is compliant (entrance, moves, rotation, exit)", () => {
  for (const n of [8, 16, 32, 64, 128, 256, 512, 1024]) {
    const { p, resolved } = deck(n);
    const v = BG.validate(p, resolved, { labelled: true });
    assert.deepEqual(v.errors, [], `n=${n}`);
    assert.match(v.scope, /human review/);
  }
});

test("the validator samples intermediate frames, not only endpoints", () => {
  const { p, resolved } = deck(32);
  const step = p.steps.find(s => [...s.items.values()].some(it => it.kind === "move"));
  assert.ok(step, "a wave repositions existing logos");
  // force two logos onto the same rect mid-animation: endpoints stay legal, the midpoint collides
  const [a, b] = [...step.items.entries()].filter(([, it]) => it.kind === "move" || it.kind === "stay");
  const hacked = { ...p, steps: p.steps.map(s => (s !== step ? s : { ...s, items: new Map([...s.items, [a[0], { kind: "move", from: a[1].to, to: a[1].to, delay: 0, dur: 1 }], [b[0], { kind: "move", from: b[1].to, to: a[1].to, delay: 0, dur: 0.6 }]]) })) };
  const v = BG.validate(hacked, resolved);
  assert.ok(v.errors.some(e => e.code === "clear-space"), "overlap detected in an intermediate frame");
});

test("logos never shrink below their minimum and keep their aspect ratio", () => {
  const { p } = deck(512, { minLogoHeight: 56 });
  for (let t = 0; t < p.duration; t += 0.37)
    for (const l of BG.sample(p, t).logos) {
      const b = p.byId.get(l.id);
      assert.ok(l.h >= b.minH - 0.01, `${l.id} ${l.h} < ${b.minH}`);
      assert.ok(Math.abs(l.w / l.h - b.aspect) < 1e-6);
    }
});

test("brands that forbid fading or movement are never faded or moved", () => {
  const { p } = deck(256);
  const still = [...p.byId.values()].filter(b => !b.allow.opacity || !b.allow.move);
  assert.ok(still.length > 0, "the synthetic set includes restricted transforms");
  const last = new Map();
  for (let t = 0; t < p.duration; t += 1 / 30)
    for (const l of BG.sample(p, t).logos) {
      const b = p.byId.get(l.id);
      if (!b.allow.opacity) assert.equal(l.opacity, 1, `${l.id} faded at ${t}`);
      const prev = last.get(l.id);
      if (!b.allow.move && prev && prev.t > t - 0.04) assert.ok(prev.x === l.x && prev.y === l.y && prev.h === l.h, `${l.id} moved at ${t}`);
      last.set(l.id, { t, x: l.x, y: l.y, h: l.h });
    }
});

test("no logo is shown twice at once and the throughput phase keeps the exposure time", () => {
  const { p, resolved } = deck(512);
  for (let t = 0; t < p.duration; t += 0.25) {
    const ids = BG.sample(p, t).logos.map(l => l.id);
    assert.equal(new Set(ids).size, ids.length);
  }
  assert.ok(p.marks.D != null, "512 brands reach throughput");
  const v = BG.validate(p, resolved, { labelled: true });
  assert.deepEqual(v.warnings.filter(w => /exposure/.test(w)), []);
});

test("logos only: frames carry no counter, the slide ends on an empty canvas and a counter option is rejected", () => {
  for (const n of [16, 1024]) {
    const p = deck(n).p;
    assert.equal(BG.sample(p, p.marks.E + 1).counter, undefined);
    assert.equal(BG.sample(p, p.marks.end - 0.05).logos.length, 0);
  }
  const { p, resolved } = deck(64, { counter: true });
  assert.ok(BG.validate(p, resolved).errors.some(e => e.code === "counter"));
});

test("strict compliance excludes every unresearched, unknown or restricted real brand", () => {
  const cat = BG.catalog({ upstream, registry });
  const ids = [...Object.keys(registry), "git", "github"];
  const r = BG.resolve(ids, cat, {});
  assert.equal(r.brands.length, 0);
  assert.ok(r.excluded.find(e => e.id === "github").reasons.some(x => /restricted/.test(x)));
  assert.ok(r.excluded.find(e => e.id === "git").reasons.some(x => /brand-guidelines-research/.test(x)));
  assert.ok(r.excluded.some(e => /duplicate/.test(e.reasons[0])));
  const draft = BG.resolve(ids, cat, { compliance: "draft" });
  assert.ok(draft.brands.every(b => b.draft && registry[b.id]?.status !== "restricted"));
});

test("local assets take precedence over upstream glyphs with the same id", () => {
  const cat = BG.catalog({ upstream, local: [{ id: "git", name: "Git (local)", aspect: 2, render: { kind: "img", src: "logos/git.svg" } }] });
  assert.equal(cat.get("git").source, "local");
  assert.equal(cat.get("si:git").source, "simple-icons");
  assert.equal(cat.search("git", 1)[0].id, "git");
});

test("planning and validating 1,024 brands stays within an interactive budget", () => {
  const t0 = performance.now();
  const { p, resolved } = deck(1024);
  const v = BG.validate(p, resolved, { labelled: true });
  const ms = performance.now() - t0;
  assert.ok(ms < 2000, `${ms.toFixed(0)} ms`);
  assert.ok(v.stats.frames > 500);
});

// ids of the squares present at t
const squaresAt = (p, t) => {
  const u = BG.unitsAt(p, t);
  return Array.from(u.i.subarray(0, u.n), i => p.units.ids[i]);
};

test("5,000 brands: powers of ten, river and unit fill show every brand once, logo or square", () => {
  const t0 = performance.now();
  const { p, resolved } = deck(5000);
  const planMs = performance.now() - t0;
  const v = BG.validate(p, resolved, { labelled: true });
  assert.ok(planMs < 1000, `plan ${planMs.toFixed(0)} ms`);
  assert.ok(v.stats.ms < 4000, `validate ${v.stats.ms.toFixed(0)} ms`);
  assert.deepEqual(v.errors, []);
  assert.deepEqual(v.warnings, [], "no logo leaves before its exposure floor");
  assert.ok(p.scale && p.units, "cohorts scale switches to the scale sequence");
  assert.equal(p.scale.squares + p.scale.final, 5000);
  assert.equal(new Set(p.units.ids).size, p.units.n, "one square per brand");
  // one brand, one customer: every brand is a logo, a square or both in turn, never both at once
  const seen = new Set(p.units.ids);
  for (const st of p.steps) for (const [id, it] of st.items) if (it.kind === "enter" || it.kind === "lane") seen.add(id);
  assert.equal(seen.size, 5000);
  for (let t = 0; t < p.duration; t += 0.5) {
    const logos = new Set(BG.sample(p, t).logos.map(l => l.id));
    for (const id of squaresAt(p, t)) assert.ok(!logos.has(id), `${id} is a logo and a square at ${t}`);
  }
  const fin = p.marks.F - 1e-6;
  assert.equal(BG.sample(p, fin).logos.length + squaresAt(p, fin).length, 5000, "the final composition holds every brand");
  assert.equal(squaresAt(p, p.marks.end - 0.05).length, 0, "squares leave before the slide ends");
  // spatial density saturates at the capacity; scale is carried by squares, not smaller logos
  assert.ok(p.maxPresent <= p.capacity.capacity * 1.3, `${p.maxPresent} DOM slots for capacity ${p.capacity.capacity}`);
  for (let t = 0; t < p.duration; t += 1.1)
    for (const l of BG.sample(p, t).logos) assert.ok(l.h >= p.byId.get(l.id).minH - 0.01, `${l.id} at ${t}`);
});

test("scale: false keeps the rotating cohorts; walls stay on rotation under auto", () => {
  const { p, resolved } = deck(1024, { scale: false });
  assert.equal(p.units, undefined);
  assert.ok(p.marks.D != null);
  assert.deepEqual(BG.validate(p, resolved, { labelled: true }).errors, []);
  assert.equal(deck(512).p.units, undefined);
  assert.ok(deck(1024).p.units, "auto scales cohorts");
});

test("riverClock ramps, cruises and settles; inverse finds the time a distance is reached", () => {
  const c = BG.riverClock(200, 1, 10, 2);
  assert.equal(c.S(1), 100);
  assert.equal(c.S(11), 2100);
  assert.equal(c.S(c.end), c.Send);
  for (const tau of [0.4, 3, 11.5]) assert.ok(Math.abs(c.inverse(c.S(tau)) - tau) < 1e-6, `tau ${tau}`);
  assert.equal(c.inverse(c.Send + 1), Infinity, "never reached before the river stops");
});

test("the validator catches a square shown beside its own logo or inside a logo's clear space", () => {
  const { p, resolved } = deck(1024);
  const u = p.units;
  const clone = patch => ({ ...p, units: { ...u, _buf: undefined, ...patch } });
  // a condensed square appearing at the start, while its grid logo is still on screen
  const i = u.k.indexOf(0);
  const ta = Float64Array.from(u.ta);
  ta[i] = 0;
  const dup = BG.validate(clone({ ta, first: 0, spans: undefined }), resolved);
  assert.ok(dup.errors.some(e => e.code === "unit-duplicate"), "duplicate detected");
  // a final square moved onto a final logo
  const fin = BG.sample(p, p.marks.F - 1e-6).logos[0];
  const j = u.n - 1;
  const x1 = Float64Array.from(u.x1), y1 = Float64Array.from(u.y1);
  x1[j] = fin.x + fin.w / 2;
  y1[j] = fin.y + fin.h / 2;
  const hit = BG.validate(clone({ x1, y1, x0: x1, y0: y1, spans: undefined }), resolved);
  assert.ok(hit.errors.some(e => e.code === "unit-clear-space"), "overlap detected");
});

test("theme() makes the solo row a fully white, gridless concept band", () => {
  const t = BG.theme();
  assert.equal(t.light, true);
  assert.deepEqual(t.base, [255, 255, 255]);
  assert.equal(t.grid[3], 0);
  assert.equal(t.glow, 0);
  assert.equal(t.pattern, "none");
});
