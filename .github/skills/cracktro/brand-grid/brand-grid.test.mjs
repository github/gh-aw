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
  const resolved = BG.resolve(
    local.map(b => b.id),
    cat,
    o
  );
  return { local, cat, o, resolved, p: BG.plan(resolved.brands, o) };
};

test("the plan is deterministic for a given seed", () => {
  const a = deck(64).p,
    b = deck(64).p;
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
  const hacked = {
    ...p,
    steps: p.steps.map(s => (s !== step ? s : { ...s, items: new Map([...s.items, [a[0], { kind: "move", from: a[1].to, to: a[1].to, delay: 0, dur: 1 }], [b[0], { kind: "move", from: b[1].to, to: a[1].to, delay: 0, dur: 0.6 }]]) })),
  };
  const v = BG.validate(hacked, resolved);
  assert.ok(
    v.errors.some(e => e.code === "clear-space"),
    "overlap detected in an intermediate frame"
  );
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

test("brand minimum overrides optional logo size caps", () => {
  const { resolved } = deck(1);
  resolved.brands[0].minH = 240;
  const p = BG.plan(resolved.brands, { maxLogoHeight: 220 });
  assert.ok(BG.sample(p, p.marks.E).logos[0].h >= 240);
  assert.deepEqual(BG.validate(p, resolved).errors, []);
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
  assert.deepEqual(
    v.warnings.filter(w => /exposure/.test(w)),
    []
  );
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
  for (let t = 0; t < p.duration; t += 1.1) for (const l of BG.sample(p, t).logos) assert.ok(l.h >= p.byId.get(l.id).minH - 0.01, `${l.id} at ${t}`);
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
  assert.ok(
    dup.errors.some(e => e.code === "unit-duplicate"),
    "duplicate detected"
  );
  // a final square moved onto a final logo
  const fin = BG.sample(p, p.marks.F - 1e-6).logos[0];
  const j = u.n - 1;
  const x1 = Float64Array.from(u.x1),
    y1 = Float64Array.from(u.y1);
  x1[j] = fin.x + fin.w / 2;
  y1[j] = fin.y + fin.h / 2;
  const hit = BG.validate(clone({ x1, y1, x0: x1, y0: y1, spans: undefined }), resolved);
  assert.ok(
    hit.errors.some(e => e.code === "unit-clear-space"),
    "overlap detected"
  );
});

test("theme() makes the solo row a fully white, gridless concept band", () => {
  const t = BG.theme();
  assert.equal(t.light, true);
  assert.deepEqual(t.base, [255, 255, 255]);
  assert.equal(t.grid[3], 0);
  assert.equal(t.glow, 0);
  assert.equal(t.pattern, "none");
});

// Minimal DOM for slide(): enough for construction, build and render (no layout).
const fakeDom = () => {
  const node = tag => {
    const attrs = {},
      cls = new Set();
    const n = {
      tagName: tag,
      children: [],
      style: { setProperty() {} },
      set className(v) {
        cls.clear();
        for (const c of String(v).split(/\s+/).filter(Boolean)) cls.add(c);
      },
      get className() {
        return [...cls].join(" ");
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
const withDeck = (fn, { reduced = false } = {}) => {
  const keep = { document: globalThis.document, CracktroDeck: globalThis.CracktroDeck };
  const clock = { t: 0 };
  globalThis.document = fakeDom();
  globalThis.CracktroDeck = { now: () => clock.t, reducedMotion: () => reduced };
  try {
    return fn(clock);
  } finally {
    Object.assign(globalThis, keep);
  }
};
const brandSlide = (n, opts = {}) => {
  const local = BG.synthetic(n, { seed: 7 });
  return BG.slide({ brands: local.map(b => b.id), local, upstream, registry, group: "customers", ...opts });
};

test("the accessible name lists every brand, not only the first 24", () =>
  withDeck(() => {
    const s = brandSlide(64);
    const label = s.el.children.find(c => c.getAttribute("role") === "img").getAttribute("aria-label");
    for (const b of s.resolved.brands) assert.ok(label.includes(b.name), `${b.name} is named`);
    assert.doesNotMatch(label, /…/);
  }));

test("pending() lets recordings play the whole timed plan; manual Next still skips", () =>
  withDeck(clock => {
    const s = brandSlide(64);
    const { E, F } = s.plan.marks;
    s.enter(1);
    assert.ok(Math.abs(s.pending() - F * 1000) < 1, "waits until the final reveal settles");
    clock.t = (E / 2) * 1000;
    assert.ok(s.pending() > 0, "expansion and throughput are still playing");
    assert.equal(s.onNext(), true, "manual Next jumps to the final reveal");
    assert.ok(s.pending() <= (F - E) * 1000 + 1);
    clock.t += F * 1000;
    assert.equal(s.pending(), 0);
    assert.equal(s.onNext(), true, "starts the departure");
    assert.ok(s.pending() > 0, "the departure plays out before the recorder moves on");
  }));

test("Prev navigates away under reduced motion and on an empty plan, but still undoes a departure", () => {
  withDeck(
    () => {
      const s = brandSlide(16);
      s.enter(1);
      assert.equal(s.pending(), 0);
      assert.equal(s.onPrev(), false, "nothing to replay under reduced motion");
      assert.equal(s.onNext(), true, "departure");
      assert.equal(s.onPrev(), true, "Prev undoes the departure");
      assert.equal(s.onPrev(), false);
    },
    { reduced: true }
  );
  withDeck(clock => {
    const s = BG.slide({ brands: [], local: [], upstream, registry, group: "customers" });
    s.enter(1);
    clock.t = 5000;
    assert.equal(s.onPrev(), false, "an empty plan never consumes Prev");
  });
});

test("theme() keeps white, gridless keys mandatory, fixed against skins and snapped", () => {
  const t = BG.theme({ base: [13, 17, 23], pattern: "grid", glow: 1, grid: [0, 0, 0, 0.5, 0.5], light: false, music: "x" });
  assert.deepEqual(t.base, [255, 255, 255]);
  assert.equal(t.pattern, "none");
  assert.equal(t.glow, 0);
  assert.equal(t.light, true);
  assert.equal(t.music, "x");
  assert.equal(t.snap, true);
  for (const k of ["base", "grid", "pattern", "glow"]) assert.ok(t.fixed.includes(k), k);
});

test("the runtime keeps a band's fixed theme keys after skins and snaps a snap band's background", async () => {
  const { readFileSync } = await import("node:fs");
  for (const f of ["../engine/runtime.js", "../../../../docs/public/cracktro/runtime.js"]) {
    const src = readFileSync(new URL(f, import.meta.url), "utf8");
    const a = src.indexOf("    const resolveTheme = ");
    const body = src.slice(a, src.indexOf("\n    };\n", a) + 7);
    const DEFAULT_THEME = { base: [13, 17, 23], grid: [240, 246, 252, 0.028, 0.07], pattern: "grid", glow: 1 };
    const skin = { band: { base: [1, 2, 3], glow: 2 }, light: { pattern: "dots", grid: [0, 0, 0, 1, 1] }, bands: { customers: { base: [9, 9, 9], accent: ["#f00"] } } };
    const resolveTheme = new Function("DEFAULT_THEME", "config", "SKINS", "skin", `${body}\nreturn resolveTheme;`)(DEFAULT_THEME, { themes: { customers: BG.theme() } }, { s: skin }, "s");
    const th = resolveTheme("customers");
    assert.deepEqual(th.base, [255, 255, 255], f);
    assert.deepEqual(th.grid, [255, 255, 255, 0, 0]);
    assert.equal(th.pattern, "none");
    assert.equal(th.glow, 0);
    assert.deepEqual(th.accent, ["#f00"], "unfixed keys still follow the skin");
    assert.match(src, /const SNAP = REDUCED \|\| pdfBusy \|\| !!th\.snap;/, "the background snaps to a snap band");
    assert.match(src, /slides\[cur\]\.pending\?\.\(\)/, "video recording waits for a slide's timed steps");
  }
});

// The recorder's settle helper, evaluated from both runtime copies against a fake clock (no real waiting).
const loadSettle = async f => {
  const { readFileSync } = await import("node:fs");
  const src = readFileSync(new URL(f, import.meta.url), "utf8");
  const a = src.indexOf("    const VID_SETTLE_SLACK_MS");
  const body = src.slice(a, src.indexOf("\n    };\n", src.indexOf("const vidSettle", a)) + 7);
  return new Function("performance", `${body}\nreturn vidSettle;`)({ now: () => 0 });
};
const fakeTime = () => {
  const c = { t: 0, waits: 0 };
  c.clock = () => c.t;
  c.wait = async ms => (c.waits++, (c.t += Math.max(ms, 1)));
  return c;
};
const RUNTIMES = ["../engine/runtime.js", "../../../../docs/public/cracktro/runtime.js"];

test("recordings wait for a long timed plan (5,000 brands, scale: false, over 180 s) to finish, with no fixed cap", async () => {
  const local = BG.synthetic(5000, { seed: 7 });
  const resolved = BG.resolve(
    local.map(b => b.id),
    BG.catalog({ local }),
    { scale: false }
  );
  const p = BG.plan(resolved.brands, { scale: false });
  assert.ok(p.marks.F > 180, `plan reaches its final reveal after ${p.marks.F} s`);
  for (const f of RUNTIMES) {
    const settle = await loadSettle(f);
    const c = fakeTime();
    const pending = () => Math.max(0, p.marks.F * 1000 - c.t); // the slide clock follows real time
    await settle(pending, c.wait, () => false, c.clock);
    assert.equal(pending(), 0, `${f}: the whole timed plan played`);
    assert.ok(c.t < p.marks.F * 1000 + 1000);
  }
});

test("recording settle stays bounded by the reported duration and honours stop", async () => {
  for (const f of RUNTIMES) {
    const settle = await loadSettle(f);
    // a slide whose clock never advances: bounded by its first report plus slack, not forever
    let c = fakeTime();
    await settle(
      () => 600000,
      c.wait,
      () => false,
      c.clock
    );
    assert.ok(c.t >= 600000 && c.t <= 605000, `${f}: stopped at ${c.t}`);
    // stop ends the wait at once; idle, invalid or infinite reports never wait
    c = fakeTime();
    await settle(
      () => 600000,
      c.wait,
      () => c.waits >= 2,
      c.clock
    );
    assert.equal(c.waits, 2);
    for (const ms of [0, -5, NaN, Infinity, undefined]) {
      c = fakeTime();
      await settle(
        () => ms,
        c.wait,
        () => false,
        c.clock
      );
      assert.equal(c.waits, 0, `${f}: ${ms}`);
    }
  }
});

test("pending() and Prev pick up a resize before the next tick, keeping the phase on the re-planned timeline", () =>
  withDeck(clock => {
    const keep = globalThis.addEventListener;
    const listeners = [];
    globalThis.addEventListener = (type, fn) => type === "resize" && listeners.push(fn);
    try {
      const s = brandSlide(64);
      let rect = { width: 1920, height: 1080 };
      s.el.getBoundingClientRect = () => rect;
      s.el.remove = () => {};
      s.enter(1);
      const before = s.plan;
      assert.equal(s.displayScale, 1);
      clock.t = 2000;
      rect = { width: 960, height: 540 };
      for (const fn of listeners) fn();
      const ms = s.pending();
      assert.notEqual(s.plan, before, "the resize re-planned without waiting for tick");
      assert.ok(s.displayScale <= 0.5);
      assert.ok(Math.abs(ms - (s.plan.marks.F - 2) * 1000) < 1, "pending reads the new timeline at the same phase");
      assert.equal(s.onPrev(), true, "Prev still replays after the resize");
      assert.ok(Math.abs(s.pending() - s.plan.marks.F * 1000) < 1);
    } finally {
      globalThis.addEventListener = keep;
    }
  }));

// ---------- display scale: pixel minima on the audience's display ----------
test("planScale floors to 1/40 steps, never credits more than 1 and plans unknown scales at 1", () => {
  assert.equal(BG.planScale(1.7), 1);
  assert.equal(BG.planScale(1), 1);
  assert.equal(BG.planScale(0.53), 0.525);
  assert.equal(BG.planScale(0.5), 0.5);
  assert.equal(BG.planScale(0.01), 0.01, "tiny scales are used as measured, never rounded up");
  for (const k of [0, -1, NaN, Infinity, undefined, "auto"]) assert.equal(BG.planScale(k), 1, String(k));
});

test("pixel minima and clear-space minPx hold after the stage is scaled to the display", () => {
  const k = 0.5;
  const at1 = deck(64).p;
  // the scale-1 plan drawn at half size breaks the pixel minimum (the reviewed defect)
  assert.ok([...at1.byId.values()].some(b => b.minH * k < b.minH - 0.01));
  const { p, resolved } = deck(64, { displayScale: k });
  assert.equal(p.display.scale, k);
  assert.equal(p.display.fits, true);
  assert.deepEqual(BG.validate(p, resolved, { labelled: true }).errors, []);
  let seen = 0;
  for (let t = 0; t < p.duration; t += 0.41)
    for (const l of BG.sample(p, t).logos) {
      const b = p.byId.get(l.id);
      assert.ok(l.h * k >= b.px.minH - 0.01, `${l.id}: ${(l.h * k).toFixed(1)} CSS px < ${b.px.minH}`);
      assert.ok(BG._internal.clearOf(b, l.h) * k >= b.px.clearMinPx - 0.01, `${l.id}: clear space below minPx`);
      seen++;
    }
  assert.ok(seen > 0);
  assert.ok(p.capacity.capacity < at1.capacity.capacity, "fewer logos fit at once on a smaller display");
});

test("brands that cannot fit at the display scale are hidden and reported, never shrunk", () => {
  const none = deck(8, { displayScale: 0.03 });
  assert.equal(none.p.count, 0);
  assert.equal(none.p.display.fits, false);
  assert.equal(none.p.display.unfit.length, 8);
  assert.ok(none.p.notes.some(n => /cannot fit/.test(n)));
  const v = BG.validate(none.p, none.resolved, { labelled: true });
  assert.equal(v.errors.filter(e => e.code === "display-fit").length, 8);
  assert.equal(v.ok, false);
  // somewhere between, wide brands drop out first while the rest stay compliant
  let partial = null;
  for (let k = 0.3; k > 0.03 && !partial; k -= 0.01) {
    const d = deck(64, { displayScale: k });
    if (d.p.count > 0 && d.p.display.unfit.length) partial = d;
  }
  assert.ok(partial, "a scale hides some brands but not all");
  const errs = BG.validate(partial.p, partial.resolved, { labelled: true }).errors;
  assert.ok(errs.length && errs.every(e => e.code === "display-fit"), JSON.stringify(errs.slice(0, 3)));
});

test("slide() measures the display on entry, re-plans after a resize and exports at a compliant scale", () =>
  withDeck(clock => {
    const keep = { add: globalThis.addEventListener, warn: console.warn };
    let onResize = null;
    globalThis.addEventListener = (type, fn) => type === "resize" && (onResize = fn);
    console.warn = () => {};
    try {
      const s = brandSlide(64);
      assert.equal(s.displayScale, 1, "unmeasured: planned at 1");
      let rect = { width: 960, height: 540 };
      s.el.getBoundingClientRect = () => rect;
      s.enter(1);
      assert.equal(s.displayScale, 0.5);
      assert.equal(s.plan.display.scale, 0.5);
      assert.deepEqual(s.report.errors, []);
      const tag = s.el.children.find(c => c.className === "bgd-tag fit");
      assert.equal(tag.hidden, true);
      // the recorder or PDF at a width >= the display reuses the plan; a smaller export gets its own plan
      assert.equal(s.planFor(1), s.plan);
      assert.equal(s.planFor(0.25).display.scale, 0.25);
      // a tiny window: every logo hidden and the slide says so
      rect = { width: 48, height: 27 };
      onResize();
      clock.t = 2000;
      s.tick(clock.t);
      assert.equal(s.displayScale, 0.025);
      assert.equal(tag.hidden, false);
      assert.match(tag.textContent, /All of 64 logos hidden/);
      // back to full size mid-slide: re-planned, still playing
      rect = { width: 1920, height: 1080 };
      onResize();
      s.tick(clock.t);
      assert.equal(s.displayScale, 1);
      assert.equal(tag.hidden, true);
      assert.ok(s.pending() > 0);
      // a pinned scale never measures
      const pinned = brandSlide(16, { displayScale: 0.75 });
      pinned.el.getBoundingClientRect = () => ({ width: 96, height: 54 });
      pinned.enter(1);
      assert.equal(pinned.displayScale, 0.75);
    } finally {
      globalThis.addEventListener = keep.add;
      console.warn = keep.warn;
    }
  }));
