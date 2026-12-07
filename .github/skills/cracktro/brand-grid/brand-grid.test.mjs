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

test("reserve removes edge-touching cells before density and makes room for a single logo", () => {
  const { p, resolved } = deck(1, {
    stage: { width: 498, height: 498 },
    margin: 0,
    spacing: 0,
    minLogoHeight: 50,
    maxLogoHeight: 50,
    density: 0.6,
    reserve: { w: 166, h: 166 },
  });
  assert.deepEqual(p.frame.obstacles, [{ kind: "reserve", x: 166, y: 166, w: 166, h: 166 }]);
  assert.deepEqual(p.capacity.cell, { w: 83, h: 83 });
  assert.equal(p.capacity.capacity, Math.floor((36 - 16) * 0.6));
  assert.deepEqual(BG.validate(p, resolved).errors, []);

  const wide = deck(1, { margin: 0, maxLogoHeight: 45, reserve: { w: 700, h: 700 } }).p;
  const [logo] = BG.sample(wide, wide.marks.E).logos;
  assert.ok(logo.y + logo.h < 190 || logo.y > 890 || logo.x + logo.w < 610 || logo.x > 1310, "the grid expands until a cell clears the reserve");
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

test("overlap carries swaps between rotation groups without shortening exposure", () => {
  const options = { reserve: { w: 420, h: 170 }, timing: { rotateEvery: 0.2 } };
  const serial = deck(512, options).p;
  const { p, resolved } = deck(512, { ...options, timing: { ...options.timing, overlap: true } });
  assert.ok(p.marks.E - p.marks.D < (serial.marks.E - serial.marks.D) * 0.5);
  const report = BG.validate(p, resolved);
  assert.deepEqual(report.errors, []);
  assert.deepEqual(report.warnings, []);
  assert.ok(!p.notes.some(note => note.includes("not shown")));

  const steps = p.steps.filter(st => st.phase === "D");
  const first = steps.findIndex(st => [...st.items.values()].some(it => it.kind === "exit"));
  const a = steps[first],
    b = steps[first + 1];
  assert.ok(Math.abs(b.t0 - a.t0 - 0.2) < 1e-9);
  assert.ok(
    [...b.items].some(([id, it]) => it.kind === "exit" && a.items.get(id)?.kind === "stay"),
    "the next group starts before the previous one finishes"
  );
  for (const kind of ["enter", "exit"]) {
    const [id, old] = [...a.items].find(([, it]) => it.kind === kind && it.delay + it.dur > 0.2);
    const carried = b.items.get(id);
    assert.equal(carried?.kind, kind);
    assert.ok(Math.abs(b.t0 + carried.delay - a.t0 - old.delay) < 1e-9);
  }

  const fullAt = new Map();
  const cellOf = new Map();
  for (const st of steps) {
    for (const [id, it] of st.items) {
      cellOf.set(id, (it.to || it.from).cell);
      if (it.kind === "enter" && !fullAt.has(id)) fullAt.set(id, st.t0 + it.delay + it.dur);
      if (it.kind === "exit" && fullAt.has(id)) assert.ok(st.t0 + it.delay - fullAt.get(id) >= p.options.timing.exposureMin - 1e-6, id);
    }
  }
  for (let t = p.marks.D; t < p.marks.E; t += 1 / 120) {
    const cells = BG.sample(p, t).logos.map(l => cellOf.get(l.id));
    assert.equal(new Set(cells).size, cells.length, `two logos in one cell at ${t}`);
  }
  for (const logo of BG.sample(p, p.marks.E).logos) if (fullAt.has(logo.id)) assert.ok(p.marks.E - fullAt.get(logo.id) >= p.options.timing.exposureMin - 1e-6, logo.id);
});

test("overlap never starts a rotation after the throughput budget and still holds the current entrant", () => {
  const { p, resolved } = deck(3, { maxVisible: 1, timing: { throughput: 1, rotateEvery: 0.2, overlap: true } });
  const exits = p.steps.filter(st => st.phase === "D").flatMap(st => [...st.items.values()].filter(it => it.kind === "exit").map(it => st.t0 + it.delay));
  assert.ok(exits.length > 0 && exits.every(t => t < p.marks.D + 1), `rotations start at ${exits.join(", ")}`);
  assert.ok(
    p.notes.some(note => /1 brand\(s\) not shown within the 1s throughput budget/.test(note)),
    p.notes.join("; ")
  );
  assert.deepEqual(
    BG.validate(p, resolved).warnings.filter(w => /exposure/.test(w)),
    []
  );
  const entered = p.steps.filter(st => st.phase === "D").flatMap(st => [...st.items].filter(([, it]) => it.kind === "enter").map(([id, it]) => [id, st.t0 + it.delay + it.dur]));
  const [id, fullAt] = entered.at(-1);
  assert.ok(BG.sample(p, p.marks.E).logos.some(l => l.id === id) && p.marks.E - fullAt >= p.options.timing.exposureMin - 1e-6, id);
});

test("overlap rotation intervals keep a 0.05 s floor on long queues", () => {
  const run = rotateEvery => deck(1024, { mode: "wall", reserve: { w: 420, h: 170 }, timing: { rotateEvery, overlap: true } });
  const groupStarts = p => {
    const seen = new Set();
    const starts = [];
    for (const st of p.steps.filter(step => step.phase === "D")) {
      const before = seen.size;
      for (const [id, it] of st.items) if (it.kind === "exit") seen.add(id);
      if (seen.size > before) starts.push(st.t0);
    }
    return starts;
  };
  const floor = run(0.05).p;
  for (const rotateEvery of [0.2, 0.001]) {
    const { p, resolved } = run(rotateEvery);
    const starts = groupStarts(p);
    assert.ok(starts.length > 100, `${rotateEvery}: long queue rotates many groups`);
    for (let i = 1; i < starts.length; i++) assert.ok(starts[i] - starts[i - 1] >= 0.05 - 1e-9, `${rotateEvery}: group ${i} starts ${starts[i] - starts[i - 1]}s after the previous one`);
    const report = BG.validate(p, resolved);
    assert.deepEqual(report.errors, []);
    assert.deepEqual(report.warnings, []);
    assert.ok(!p.notes.some(note => note.includes("not shown")));
    if (rotateEvery < 0.05) assert.equal(p.steps.length, floor.steps.length, "an explicit interval below the floor is clamped to it");
  }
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

test("reserve stays clear throughout logo moves and the square pull-back", () => {
  const { p, resolved } = deck(1024, { title: true, reserve: { w: 420, h: 170 }, drift: 50 });
  const { content, obstacles } = p.frame;
  const r = obstacles.find(ob => ob.kind === "reserve");
  assert.equal(r.y + r.h / 2, content.y + content.h / 2);
  assert.ok(p.scale && p.units, "the plan condenses logos into unit squares");
  const report = BG.validate(p, resolved);
  assert.deepEqual(report.errors, []);
  assert.deepEqual(report.warnings, []);
  const outside = (x, y, w, h) => x + w < r.x || y + h < r.y || x > r.x + r.w || y > r.y + r.h;
  for (let t = 0; t < p.duration; t += 1 / 90) {
    for (const l of BG.sample(p, t).logos) assert.ok(outside(l.x, l.y, l.w, l.h), `${l.id} intersects the reserve at ${t}`);
    const u = BG.unitsAt(p, t);
    for (let i = 0; i < u.n; i++) assert.ok(outside(u.x[i] - u.s[i] / 2, u.y[i] - u.s[i] / 2, u.s[i], u.s[i]), `square intersects the reserve at ${t}`);
  }
  // a square moved into the reserve is reported
  const j = p.units.n - 1;
  const pos = Object.fromEntries(["x0", "y0", "x1", "y1"].map(k => [k, Float64Array.from(p.units[k])]));
  pos.x0[j] = pos.x1[j] = r.x + r.w / 2;
  pos.y0[j] = pos.y1[j] = r.y + r.h / 2;
  const moved = { ...p, units: { ...p.units, _buf: undefined, ...pos } };
  assert.ok(
    BG.validate(moved, resolved).errors.some(e => e.code === "unit-reserve" && e.id === p.units.ids[j]),
    "unit-reserve detected"
  );
});

test("reserve is off when omitted or null and rejects malformed sizes", () => {
  const base = deck(64).p;
  for (const reserve of [undefined, null]) {
    const { p } = deck(64, { reserve });
    assert.deepEqual(p.frame.obstacles, base.frame.obstacles);
    assert.equal(p.capacity.capacity, base.capacity.capacity);
  }
  const brands = deck(64).resolved.brands;
  for (const reserve of [{ w: "420", h: "170" }, { w: -5, h: 170 }, { w: 420 }, { w: 0, h: 170 }, { w: Infinity, h: 170 }, [420, 170], 420, "big", true]) {
    assert.throws(() => BG.plan(brands, { reserve }), /BrandGrid: reserve/, JSON.stringify(reserve));
    assert.throws(() => BG.capacity(brands, { reserve }), /BrandGrid: reserve/, JSON.stringify(reserve));
  }
});

test("5,000 brands: powers of ten and unit fill show every brand once, logo or square", () => {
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
  for (const st of p.steps) for (const [id, it] of st.items) if (it.kind === "enter") seen.add(id);
  assert.equal(seen.size, 5000);
  for (let t = 0; t < p.duration; t += 0.5) {
    const logos = new Set(BG.sample(p, t).logos.map(l => l.id));
    for (const id of squaresAt(p, t)) assert.ok(!logos.has(id), `${id} is a logo and a square at ${t}`);
  }
  const fin = p.marks.F - 1e-6;
  const finals = BG.sample(p, fin).logos;
  for (const t of [p.scale.marks.pullback, p.scale.marks.fill, p.scale.marks.band]) {
    const at = new Map(BG.sample(p, t).logos.map(l => [l.id, l]));
    assert.equal(at.size, finals.length, `only the centre row stays a logo at ${t}`);
    for (const l of finals) assert.ok(at.get(l.id)?.x === l.x && at.get(l.id)?.y === l.y, `${l.id} holds still`);
  }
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

// Step-to-step continuity: a logo visible when a step ends is in the next step (stay, move, swap or exit), never
// silently dropped or re-entered, and only absent logos enter.
const assertContinuity = p => {
  let prev = new Set();
  for (const [s, st] of p.steps.entries()) {
    for (const id of prev) {
      const it = st.items.get(id);
      assert.ok(it, `step ${s} (${st.phase}) drops ${id}`);
      assert.notEqual(it.kind, "enter", `step ${s} (${st.phase}) re-enters visible ${id}`);
    }
    for (const [id, it] of st.items) if (it.kind !== "enter") assert.ok(prev.has(id), `step ${s} (${st.phase}) shows ${id} without an entrance`);
    prev = new Set([...st.items].filter(([, it]) => it.kind !== "exit").map(([id]) => id));
  }
};

test("a brand minimum above the optional size caps wins over the caps", () => {
  const { p, resolved } = deck(8, { maxLogoHeight: 30, maxLogoWidth: 60 });
  assert.ok([...p.byId.values()].every(b => b.minH > 30));
  for (let t = 0; t < p.duration; t += 0.37) for (const l of BG.sample(p, t).logos) assert.ok(l.h >= p.byId.get(l.id).minH - 0.01, `${l.id} ${l.h}`);
  assert.deepEqual(BG.validate(p, resolved, { labelled: true }).errors, []);
});

test("anchors filling every visible slot leave the queue unshown without throwing", () => {
  const local = BG.synthetic(12, { seed: 7 });
  const anchors = local.slice(0, 4).map(b => b.id);
  const { p, resolved } = deck(12, { maxVisible: 4, anchors });
  assert.ok(p.notes.some(n => /8 brand\(s\) not shown.*anchors/.test(n)), p.notes.join("; "));
  assertContinuity(p);
  assert.deepEqual(BG.validate(p, resolved, { labelled: true }).errors, []);
});

test("a queue remainder smaller than the rotation group keeps the untouched occupants on screen", () => {
  const { p, resolved } = deck(9, { maxVisible: 8, rotation: "regions" });
  assert.ok(p.marks.D != null);
  assertContinuity(p);
  for (const st of p.steps) if (st.phase === "D") assert.ok(st.items.size >= 8, `${st.items.size} items in a rotation step`);
  assert.deepEqual(BG.validate(p, resolved, { labelled: true }).errors, []);
});

test("final: prominent keeps visible lead brands in place and swaps in only the missing ones", () => {
  // lead brands (anchors, or leads still on screen when a short budget ends) sit in cells other than their lead rank
  const anchors = BG.synthetic(20, { seed: 7 }).slice(0, 2).map(b => b.id);
  for (const [n, extra] of [[20, { maxVisible: 8, anchors }], [20, { maxVisible: 12, timing: { throughput: 3 } }]]) {
    const { p, resolved } = deck(n, { final: "prominent", ...extra });
    assertContinuity(p);
    const lead = [...p.byId.keys()].slice(0, p.visible);
    assert.deepEqual(new Set(BG.sample(p, p.marks.E + 0.01).logos.map(l => l.id)), new Set(lead), `n=${n}`);
    assert.deepEqual(BG.validate(p, resolved, { labelled: true }).errors, [], `n=${n}`);
  }
});

test("the report gives the smallest display scale that keeps every logo at its minimum", () => {
  const { p, resolved } = deck(64);
  const v = BG.validate(p, resolved, { labelled: true });
  assert.ok(v.minDisplayScale > 0 && v.minDisplayScale <= 1, `${v.minDisplayScale}`);
  assert.deepEqual(v.warnings.filter(w => /display scale/.test(w)), []);
  const small = BG.validate(p, resolved, { labelled: true, displayScale: 0.5 });
  assert.ok(small.warnings.some(w => /display scale 0\.5/.test(w)), small.warnings.join("; "));
  assert.deepEqual(BG.validate(p, resolved, { labelled: true, displayScale: v.minDisplayScale }).warnings.filter(w => /display scale/.test(w)), []);
});

// Fixture: one brand with an upstream glyph (git) and a local SVG, researched under a test-only record.
const BLUE = "#0969DA";
const okVariant = (id, kind, extra = {}) => ({
  id,
  asset: { kind },
  approved: "verified",
  background: "verified",
  colors: { status: "verified", fills: [BLUE] },
  minSize: { status: "verified", heightPx: 40 },
  clearSpace: { status: "verified", ratio: 0.25 },
  transforms: { status: "verified" },
  ...extra,
});
const fixture = (variants, svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" fill="${BLUE}"><circle cx="50" cy="50" r="50"/></svg>`, fill = BLUE) =>
  BG.catalog({ upstream, local: [{ id: "git", name: "Git (local)", aspect: 1, fill, svg }], registry: { git: { id: "git", status: "verified", variants, issues: [] } } });

test("a variant applies only to the artwork its id selects", () => {
  const cat = fixture([okVariant("glyph", "simple-icons"), okVariant("mark", "local")]);
  const r = BG.resolve([{ id: "si:git", variant: "mark" }], cat);
  assert.match(r.excluded[0].reasons.join("; "), /different artwork/);
  const l = BG.resolve([{ id: "local:git", variant: "glyph" }], cat);
  assert.match(l.excluded[0].reasons.join("; "), /different artwork/);
  const forced = BG.resolve(["local:git"], cat).brands[0];
  assert.equal(forced.variant, "mark");
  assert.equal(forced.render.kind, "svg");
  assert.equal(BG.resolve(["si:git"], cat).brands[0].render.kind, "glyph");
});

test("default selection prefers a fully verified variant over an earlier incomplete one", () => {
  const cat = fixture([okVariant("draft", "local", { approved: "unknown" }), okVariant("approved", "local")]);
  const r = BG.resolve(["git"], cat);
  assert.deepEqual(r.excluded, []);
  assert.equal(r.brands[0].variant, "approved");
});

test("duplicates are detected on the canonical brand id, not the requested spelling", () => {
  const cat = fixture([okVariant("mark", "local"), okVariant("glyph", "simple-icons")]);
  const r = BG.resolve(["git", "local:git", "si:git"], cat);
  assert.equal(r.brands.length, 1);
  assert.equal(r.excluded.filter(e => /duplicate/.test(e.reasons[0])).length, 2);
});

test("verified clear space given only as minPx is kept", () => {
  const cat = fixture([okVariant("mark", "local", { clearSpace: { status: "verified", minPx: 24 } })]);
  const b = BG.resolve(["git"], cat).brands[0];
  assert.deepEqual(b.clear, { ratio: 0, basis: "height", minPx: 24 });
});

test("unapproved colourways are rejected whatever their contrast", () => {
  const variants = [okVariant("mark", "local")];
  const black = fixture(variants, `<svg viewBox="0 0 100 100" fill="#000"><circle cx="50" cy="50" r="50"/></svg>`, "#000000");
  assert.match(BG.resolve(["git"], black).excluded[0].reasons.join("; "), /#000000 is not an approved colour/);
  // the declared fill is approved but the markup paints another colour
  const hidden = fixture(variants, `<svg viewBox="0 0 100 100" fill="${BLUE}"><path style="fill:#1F2328" d="M0 0h10v10z"/></svg>`);
  assert.match(BG.resolve(["git"], hidden).excluded[0].reasons.join("; "), /#1F2328/);
  assert.ok(BG.resolve(["git"], hidden, { compliance: "draft" }).warnings.some(w => /#1F2328/.test(w)));
  // white knockouts show the white background; stroke="none" and fill-opacity are not colours
  const knockout = fixture(variants, `<svg viewBox="0 0 100 100" fill="${BLUE}" stroke="none"><circle cx="50" cy="50" r="50"/><circle cx="50" cy="50" r="20" fill="#fff" fill-opacity="1"/></svg>`);
  assert.equal(BG.resolve(["git"], knockout).brands.length, 1);
});

test("slide(): rendering, navigation and the overlay hook share the timeline", () => {
  const node = () => ({
    style: { setProperty() {} },
    classList: { add() {}, remove() {}, toggle() {} },
    attrs: {},
    children: [],
    setAttribute(k, v) { this.attrs[k] = v; },
    appendChild(c) { this.children.push(c); return c; },
    prepend() {},
  });
  const saved = [globalThis.document, globalThis.CracktroDeck];
  let clock = 0, reduce = false;
  globalThis.document = { createElement: node, getElementById: () => null, head: node() };
  globalThis.CracktroDeck = { now: () => clock, reducedMotion: () => reduce };
  try {
    const local = BG.synthetic(40, { seed: 7 });
    const renders = [];
    const mk = (ids, config = {}) => BG.slide({ brands: ids, local, upstream, registry, ...config });
    const s = mk(
      local.map(b => b.id),
      { onRender: (t, plan) => renders.push([t, plan]) }
    );
    const { E, F, end } = s.plan.marks;
    const field = s.el.children.find(c => c.attrs.role === "img");
    for (const b of s.resolved.brands) assert.ok(field.attrs["aria-label"].includes(b.name), b.name);
    s.enter(1);
    s.tick(clock);
    s.tick(clock);
    s.seek(0.5);
    s.seek(0);
    assert.deepEqual(renders, [
      [0, s.plan],
      [0.5, s.plan],
      [0, s.plan],
    ]);
    assert.ok(Math.abs(s.remaining() - F * 1000) < 1, "autoplay runs to the final reveal");
    clock = 1000;
    assert.equal(s.onPrev(), true, "replays from the start once under way");
    clock = E * 1000 + 1000;
    assert.ok(s.remaining() > 0 && s.remaining() <= (F - E) * 1000);
    clock = F * 1000 + 1000;
    assert.equal(s.remaining(), 0, "rests at the final reveal until Next");
    assert.equal(s.onNext(), true, "Next departs");
    assert.ok(Math.abs(s.remaining() - (end - F) * 1000) < 1, "the departure plays out before the recorder moves on");
    assert.equal(s.onPrev(), true, "Prev undoes a departure");
    reduce = true;
    s.enter(1);
    assert.equal(s.remaining(), 0);
    assert.equal(s.onPrev(), false, "reduced motion: nothing to replay, Prev changes slide");
    assert.equal(s.onNext(), true);
    assert.equal(s.onPrev(), true, "reduced motion: Prev still undoes a departure");
    reduce = false;
    const empty = mk([]);
    empty.enter(1);
    assert.equal(empty.onPrev(), false, "an empty plan never consumes Prev");
  } finally {
    [globalThis.document, globalThis.CracktroDeck] = saved;
  }
});
