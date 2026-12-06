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

test("5,000 brands: every brand appears once, density and DOM stay bounded, exposure holds", () => {
  const t0 = performance.now();
  const { p, resolved } = deck(5000);
  const planMs = performance.now() - t0;
  const v = BG.validate(p, resolved, { labelled: true });
  assert.ok(planMs < 1000, `plan ${planMs.toFixed(0)} ms`);
  assert.ok(v.stats.ms < 4000, `validate ${v.stats.ms.toFixed(0)} ms`);
  assert.deepEqual(v.errors, []);
  assert.deepEqual(v.warnings, [], "no logo leaves before its exposure floor");
  // one brand, one customer: all of them are shown, none twice, none skipped silently
  const entered = [];
  for (const st of p.steps) for (const [id, it] of st.items) if (it.kind === "enter") entered.push(id);
  assert.equal(new Set(entered).size, 5000);
  assert.equal(entered.length, 5000, "no brand re-enters");
  assert.ok(!p.notes.some(n => /not shown/.test(n)), p.notes.at(-1));
  // spatial density saturates at the capacity; the rest is temporal turnover
  assert.ok(p.maxPresent <= p.capacity.capacity * 1.3, `${p.maxPresent} DOM slots for capacity ${p.capacity.capacity}`);
  const byId = new Map(resolved.brands.map(b => [b.id, b]));
  for (let t = p.marks.D; t < p.marks.E; t += 7.3)
    for (const l of BG.sample(p, t).logos) assert.ok(l.h >= byId.get(l.id).minH - 0.01, `${l.id} at ${t}`);
});

test("theme() makes the solo row a fully white, gridless concept band", () => {
  const t = BG.theme();
  assert.equal(t.light, true);
  assert.deepEqual(t.base, [255, 255, 255]);
  assert.equal(t.grid[3], 0);
  assert.equal(t.glow, 0);
  assert.equal(t.pattern, "none");
});
