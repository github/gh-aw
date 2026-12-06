import assert from "node:assert/strict";
import { test } from "node:test";
import BG from "../engine/brand-grid.js";
import upstream from "./simple-icons-index.js";
import registry from "./registry.js";

// Synthetic, labelled demonstration brands: fictional names, never customers.
const deck = (n, opts = {}) => {
  const local = BG.synthetic(n, { seed: opts.seed ?? 7 });
  const cat = BG.catalog({ upstream, local, registry });
  const ids = local.map(b => b.id);
  const o = typeof opts === "function" ? opts(ids) : { ...opts };
  const resolved = BG.resolve(ids, cat, o);
  return { ids, o, resolved, p: BG.plan(resolved.brands, o) };
};

// ids fully visible (no transition in progress) at the end of each step
const settled = step => new Set([...step.items].filter(([, it]) => it.kind !== "exit").map(([id]) => id));

const assertSteadyThroughput = p => {
  const d = p.steps.filter(s => s.phase === "D");
  assert.ok(d.length, "throughput ran");
  let prev = settled(p.steps[p.steps.indexOf(d[0]) - 1]);
  for (const s of d) {
    for (const id of prev) assert.ok(s.items.has(id), `${id} vanished from a throughput step without an exit`);
    for (const [id, it] of s.items) if (it.kind === "enter") assert.ok(!prev.has(id), `${id} entered while already visible`);
    const keys = [...s.items.keys()];
    assert.equal(new Set(keys).size, keys.length);
    prev = settled(s);
    assert.equal(prev.size, p.visible, "density stays at the visible count");
  }
};

test("anchors occupying every visible slot leave queued brands reported, not a crash", () => {
  const { p } = deck(9, ids => ({ maxVisible: 2, anchors: ids.slice(0, 2) }));
  assert.equal(p.visible, 2);
  assert.ok(
    p.notes.some(n => /anchors occupy every visible slot/.test(n) && /^7 brand/.test(n)),
    p.notes.join("\n")
  );
  assert.ok(!p.notes.some(n => /throughput budget/.test(n)));
  const anchors = p.options.anchors;
  for (let t = 0; t < p.marks.F; t += 0.25) {
    const ids = BG.sample(p, t).logos.map(l => l.id);
    for (const id of ids) assert.ok(anchors.includes(id), `${id} is not an anchor`);
  }
});

test("a partial final rotation group keeps its untouched occupants on screen", () => {
  const { p, resolved } = deck(9, { maxVisible: 8, rotation: "regions" });
  assert.equal(p.visible, 8);
  assertSteadyThroughput(p);
  const tD = p.marks.E - 0.01;
  assert.equal(BG.sample(p, tD).logos.filter(l => l.opacity === 1).length, 8);
  const v = BG.validate(p, resolved, { labelled: true });
  assert.deepEqual(v.errors ?? [], []);
});

test("prominent final keeps visible leads and anchors in place and brings back only missing leads", () => {
  for (const [n, rotation] of [
    [9, "regions"],
    [12, "regions"],
    [40, "rows"],
  ]) {
    const { p, resolved } = deck(n, ids => ({ maxVisible: 8, rotation, final: "prominent", anchors: ids.slice(0, 2) }));
    const lead = [...p.byId.keys()].slice(0, p.visible);
    const at = new Map(BG.sample(p, p.marks.E + 0.01).logos.map(l => [l.id, l]));
    assert.deepEqual([...at.keys()].sort(), [...lead].sort(), `n=${n}: the final shows exactly the lead brands`);
    for (const l of at.values()) assert.equal(l.opacity, 1, `n=${n}: ${l.id} settled`);
    // anchors never leave between recognition and the final reveal
    for (let t = p.marks.B; t < p.marks.F; t += 0.1) {
      const ids = new Set(
        BG.sample(p, t)
          .logos.filter(l => l.opacity === 1)
          .map(l => l.id)
      );
      for (const a of p.options.anchors) assert.ok(ids.has(a), `n=${n}: anchor ${a} missing at ${t.toFixed(2)}`);
    }
    // the return to the leads: visible leads stay in their cells, only non-leads exit, only missing leads enter
    const ret = p.steps.filter(s => s.phase === "D").at(-1);
    const shown = new Map(BG.sample(p, ret.t0).logos.map(l => [l.id, l]));
    for (const id of lead)
      if (shown.has(id)) {
        const it = ret.items.get(id);
        assert.equal(it?.kind, "stay", `n=${n}: visible lead ${id} must stay, got ${it?.kind}`);
        const a = shown.get(id),
          b = at.get(id);
        assert.ok(a.x === b.x && a.y === b.y && a.h === b.h, `n=${n}: visible lead ${id} changed cell`);
      }
    for (const [id, it] of ret.items) {
      if (it.kind === "exit") assert.ok(!lead.includes(id), `n=${n}: lead ${id} exits during the return`);
      if (it.kind === "enter") assert.ok(lead.includes(id) && !shown.has(id), `n=${n}: ${id} enters during the return`);
    }
    assert.ok(!p.notes.some(x => /unresolved/.test(x)));
    const v = BG.validate(p, resolved, { labelled: true });
    assert.deepEqual(v.errors ?? [], [], `n=${n}`);
  }
});
