import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const RUNTIME = readFileSync(new URL("./engine/runtime.js", import.meta.url), "utf8");

// Load runtime.js in a bare context with a WebAudio mock that logs every node call in creation order.
const load = (stored = {}) => {
  const log = [];
  let clock = 0;
  const param = (id, name) => {
    const p = { value: 0 };
    for (const m of ["setValueAtTime", "linearRampToValueAtTime", "exponentialRampToValueAtTime", "setTargetAtTime", "cancelScheduledValues"]) p[m] = (...a) => log.push(`${id}.${name}.${m}(${a.join(",")})`);
    return p;
  };
  class AudioContext {
    constructor() {
      this.n = 0;
      this.state = "running";
      this.sampleRate = 8;
      this.destination = { id: "dest" };
    }
    get currentTime() {
      return clock;
    }
    node(kind, params) {
      const id = `${kind}${this.n++}`,
        n = { id };
      for (const p of params) n[p] = param(id, p);
      n.connect = to => log.push(`${id}->${to.id}`);
      n.disconnect = () => {};
      n.start = (...a) => log.push(`${id}.start(${a.join(",")})`);
      n.stop = (...a) => log.push(`${id}.stop(${a.join(",")})`);
      return new Proxy(n, { set: (o, k, v) => ((o[k] = v), k === "type" && log.push(`${id}.type=${v}`), true) });
    }
    createGain = () => this.node("gain", ["gain"]);
    createOscillator = () => this.node("osc", ["frequency", "detune"]);
    createBiquadFilter = () => this.node("filter", ["frequency", "Q"]);
    createStereoPanner = () => this.node("pan", ["pan"]);
    createDelay = () => this.node("delay", ["delayTime"]);
    createDynamicsCompressor = () => this.node("comp", []);
    createBufferSource = () => this.node("src", []);
    createBuffer = (_c, len) => ({ getChannelData: () => new Float32Array(len) });
    resume() {}
  }
  const store = new Map(Object.entries(stored));
  const timers = new Map();
  let timerId = 0;
  const any = new Proxy(function () {}, { get: (_t, k) => (k === Symbol.toPrimitive ? () => "" : any), apply: () => any, construct: () => any });
  const ctx = {
    AudioContext,
    location: { hash: "", search: "", pathname: "/" },
    matchMedia: () => ({ matches: false, addEventListener() {} }),
    localStorage: { getItem: k => (store.has(k) ? store.get(k) : null), setItem: (k, v) => store.set(k, String(v)) },
    document: any,
    navigator: {},
    URLSearchParams,
    URL,
    MutationObserver: class {
      observe() {}
    },
    setTimeout: () => 0,
    clearTimeout() {},
    setInterval: (fn, ms) => (timers.set(++timerId, { fn, ms }), timerId),
    clearInterval: id => timers.delete(id),
    addEventListener() {},
    console,
  };
  ctx.window = ctx;
  vm.createContext(ctx);
  vm.runInContext("Math.random = () => 0.25;", ctx);
  vm.runInContext(RUNTIME, ctx);
  return { synth: ctx.CracktroDeck.synth, log, store, timers, at: t => (clock = t) };
};

test("declarative events play exactly the equivalent voice calls", () => {
  const events = [
    { voice: "tone", note: [60, 64], every: 0.1, type: "square", dur: 0.2, vol: 0.05, cutoff: 3000, detune: 4 },
    { voice: "bell", at: 0.3, note: 72, vol: 0.06, dur: 1 },
    { voice: "pad", at: 0.5, note: [48, 55], dur: 2, vol: 0.03 },
    { voice: "osc", at: 0.6, hz: 220, to: 440, dur: 0.3, vol: 0.04, pan: -0.5 },
    { voice: "click", at: 0.7, hz: 2000, vol: 0.1, q: 3, dry: true },
  ];
  const fn = K => (t, extra) => {
    K.tone(60, t, { type: "square", dur: 0.2, vol: 0.05, cutoff: 3000, detune: 4 });
    K.tone(64, t + 0.1, { type: "square", dur: 0.2, vol: 0.05, cutoff: 3000, detune: 4 });
    K.bell(72, t + 0.3, 0.06, 1);
    K.pad([48, 55], t + 0.5, 2, 0.03);
    K.osc("sine", 220, t + 0.6, 0.3, 0.04, { f1: 440, dest: K.pan(-0.5) });
    K.click(t + 0.7, 2000, 0.1, 3, K.dry);
    assert.equal(extra, "arg");
  };
  const a = load(),
    b = load();
  a.synth({ sounds: { x: events } }).x("arg");
  b.synth(K => ({ sounds: { x: fn(K) } })).x("arg");
  assert.ok(a.log.length > 50);
  assert.deepEqual(a.log, b.log);
});

test("dry events retain their pan position", () => {
  const a = load();
  a.synth({ sounds: { x: [{ voice: "click", dry: true, pan: -0.5 }] } }).x();
  assert.ok(
    a.log.some(l => /^pan\d+->gain3$/.test(l)),
    "the panner connects to the dry bus"
  );
});

test("band music follows prog shift and skin style; transpose skips osc", () => {
  const a = load(),
    b = load();
  const sa = a.synth({
    whoosh: false,
    music: {
      m: [
        { voice: "bell", note: 60 },
        { voice: "osc", note: 60 },
      ],
    },
  });
  const sb = b.synth(K => ({ whoosh: false, music: { m: t => (K.bell(65, t), K.osc("sine", K.hz(60), t, 0.2, 0.05)) } }));
  sa.theme({ transpose: 2 });
  sb.theme({ transpose: 0 });
  sa.slide(1, "m", 3);
  sb.slide(1, "m");
  assert.deepEqual(a.log, b.log);
  const c = load();
  const sc = c.synth({ music: { m: [{ voice: "bell", note: 60 }] } });
  sc.theme({ music: false });
  sc.slide(1, "m");
  assert.ok(
    c.log.some(l => /src\d+\.start/.test(l)),
    "whoosh still plays"
  );
  assert.equal(c.log.filter(l => /^osc\d+\.type=/.test(l)).length, 1, "only the whoosh sub, no bell partials");
});

test("the first sound call is not dropped by its repeat gap", () => {
  const a = load();
  const s = a.synth({ sounds: { pop: { events: [{ voice: "click" }], gap: 0.05 } } });
  const starts = () => a.log.filter(l => /^src\d+\.start/.test(l)).length;
  s.pop();
  assert.equal(starts(), 1);
  s.pop();
  assert.equal(starts(), 1, "a repeat inside the gap is throttled");
});

test("gap throttles, the cue window closes, always plays past it", () => {
  const a = load();
  const s = a.synth({ sounds: { pop: { events: [{ voice: "click" }], gap: 0.05 }, ring: { events: [{ voice: "click" }], always: true } } });
  const starts = () => a.log.filter(l => /^src\d+\.start/.test(l)).length;
  a.at(1);
  s.pop();
  s.pop();
  assert.equal(starts(), 1);
  a.at(1.1);
  s.pop();
  assert.equal(starts(), 2);
  a.at(20);
  s.pop();
  assert.equal(starts(), 2, "past the 15 s cue window");
  s.ring();
  assert.equal(starts(), 3);
  s.touch();
  s.pop();
  assert.equal(starts(), 4, "a step reopens the window");
});

test("mute default, saved choice, extend and unknown voices", () => {
  const a = load();
  const s = a.synth({ muted: true, storage: "k", sounds: { x: [{ voice: "click" }] } });
  assert.equal(s.muted, true);
  s.x();
  assert.equal(a.log.length, 0, "muted decks never create an AudioContext");
  assert.equal(s.toggle(), false);
  assert.equal(a.store.get("k"), "0");
  assert.equal(load({ k: "1" }).synth({ storage: "k" }).muted, true);
  assert.equal(load({ k: "0" }).synth({ muted: true, storage: "k" }).muted, false);
  assert.equal(load().synth({}).muted, false);

  let level = -1;
  const e = load().synth(() => ({ extend: () => ({ techno: k => (level = k), extra: () => "ok" }) }));
  assert.equal(e.extra(), "ok");
  e.toggle();
  assert.equal(level, 0, "muting stops the techno extension");

  assert.throws(
    () =>
      load()
        .synth({ sounds: { x: [{ voice: "kazoo" }] } })
        .x(),
    /unknown voice "kazoo"/
  );
});

test("button feedback: subtle default kinds on the ui bus, skin scale, overrides and opt-out", () => {
  const a = load();
  const s = a.synth({});
  s.ui();
  const uiBus = a.log.find(l => /^gain\d+->gain3$/.test(l))?.split("->")[0];
  assert.ok(uiBus, "the ui bus feeds the dry bus");
  const starts = () => a.log.filter(l => /^src\d+\.start/.test(l)).length;
  assert.equal(starts(), 1, "a press is one soft tick");
  assert.ok(
    a.log.some(l => l.endsWith(`->${uiBus}`)),
    "the tick lands on the ui bus"
  );
  const peaks = a.log.map(l => l.match(/\.gain\.exponentialRampToValueAtTime\(([\d.e-]+),/)?.[1]).filter(v => v && Number(v) !== 0.0001);
  assert.ok(peaks.length && peaks.every(v => Number(v) <= 0.03), "default peaks stay subtle");
  const n = a.log.length;
  s.ui("on");
  const on = a.log.slice(n);
  assert.ok(
    on.some(l => /osc\d+\.frequency\.exponentialRampToValueAtTime\(1760,/.test(l)),
    "on blips up"
  );
  s.ui("off");
  assert.ok(
    a.log.slice(n + on.length).some(l => /osc\d+\.frequency\.exponentialRampToValueAtTime\(990,/.test(l)),
    "off blips down"
  );
  const played = s.played;
  s.step(1);
  assert.equal(s.played, played + 1, "every requested sound counts, so create() can skip doubled feedback");

  s.theme({ ui: 0 });
  const before = a.log.length;
  s.ui();
  assert.equal(a.log.length, before, "a skin with ui: 0 silences clicks");

  const b = load();
  let kind = null;
  const sb = b.synth(K => ({ ui: { on: (t, k) => ((kind = k), K.click(t, 500, 0.01, 2, K.ui)) } }));
  sb.ui("on");
  assert.equal(kind, "on");
  sb.ui("off");
  assert.equal(b.log.filter(l => /^src\d+\.start/.test(l)).length, 2, "a missing kind falls back to the default press");

  const c = load();
  c.synth({ ui: false }).ui();
  assert.equal(c.log.length, 0, "ui: false drops button feedback");
  const d = load();
  d.synth({ muted: true }).ui();
  assert.equal(d.log.length, 0, "muted decks stay silent");
});

test("built-in techno bed: level drives layers and tempo, stops on 0, mute and a music-free skin", () => {
  const a = load();
  const s = a.synth({});
  s.techno(0);
  assert.equal(a.log.length, 0, "level 0 never creates an AudioContext");
  s.techno(1);
  assert.equal(a.timers.size, 1, "one scheduler while the bed plays");
  assert.ok(a.log.some(l => /^osc\d+\.type=sawtooth$/.test(l)), "acid line and stabs");
  assert.ok(a.log.some(l => /frequency\.exponentialRampToValueAtTime\(48,/.test(l)), "kick pitch drop");
  s.techno(0.5);
  assert.equal(a.timers.size, 1, "a level change keeps the same scheduler");
  s.techno(0);
  assert.equal(a.timers.size, 0, "level 0 stops it");

  s.techno(1);
  s.toggle();
  assert.equal(a.timers.size, 0, "muting stops it");
  s.toggle();
  s.techno(1);
  s.theme({ music: false });
  assert.equal(a.timers.size, 0, "a music-free skin stops it");
  s.techno(1);
  assert.equal(a.timers.size, 0, "and keeps it silent");

  const lv = load();
  const k = lv.synth({ extend: () => ({ techno: () => {} }) });
  k.techno(1);
  assert.equal(lv.timers.size, 0, "extend replaces the built-in bed");
});
