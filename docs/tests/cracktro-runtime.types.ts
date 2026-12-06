const sound: CracktroDeck.Sound = {
  muted: false,
  toggle: () => true,
  cut() {},
  techno(_level) {},
  slide(_direction, _music, _shift) {},
  touch() {},
  step(_direction) {},
};

const controller = CracktroDeck.create({
  slides: ({ h, letters, resetIndex, sound, current }) => {
    resetIndex();
    sound.touch();
    return [
      {
        group: "example",
        el: h("section", { class: "slide" }, letters("Example")),
        onKey: event => event.key === "x" && current()?.group === "example",
      },
    ];
  },
  themes: { example: { red: true, prog: [0, 5] } },
  bands: { example: ["Example", "A reusable deck"] },
  sound,
});
controller.go(0);
const kioskOn: boolean = controller.kiosk(true);
controller.kiosk();
void kioskOn;
controller.rows[0].items[0].el.focus();
const currentIndex: number = controller.current();
void currentIndex;

CracktroDeck.create({ slides: [{ group: "plain", el: document.createElement("section") }] });
// @ts-expect-error slides need a group
CracktroDeck.create({ slides: [{ el: document.createElement("section") }] });
// @ts-expect-error band labels require a title and subtitle
CracktroDeck.create({ bands: { example: ["Example"] } });
// @ts-expect-error the runtime requires the touch method
CracktroDeck.create({ sound: { ...sound, touch: undefined as string } });
// @ts-expect-error navigation takes a numeric slide index
controller.go("1");

const skinned = CracktroDeck.create({
  slides: [{ group: "plain", el: document.createElement("section") }],
  type: { sans: '"Mona Sans", sans-serif', width: 100, faces: [{ family: "Mona Sans", src: "fonts/MonaSansVF.woff2", weight: "200 900" }] },
  tokens: { "--ui-accent": "#4493f8" },
  skins: {
    plain: { title: "Plain" },
    retro: { band: { pattern: "dots", glow: 0.5, drift: 2 }, dark: { wash: ["#0b2a5c", "#06173a", "#020814"] }, type: { display: "var(--mono)" }, sound: { wave: "square", music: false } },
  },
  skin: "plain",
});
const skinName: string = skinned.skin("retro");
const skinNames: string[] = skinned.skins();
const monoFamily: string = CracktroDeck.font("mono");
void [skinName, skinNames, monoFamily];
// @ts-expect-error background patterns are a fixed set
CracktroDeck.create({ skins: { bad: { band: { pattern: "stripes" } } } });
const listed: CracktroDeck.SlideInfo[] = controller.list();
const report: CracktroDeck.VoiceReport = controller.voiceSync();
const running: CracktroDeck.Controller | null = CracktroDeck.deck();
void [listed, report, running];

const declared = CracktroDeck.synth({
  muted: true,
  storage: "my-mute",
  music: { intro: [{ voice: "bell", note: [60, 64, 67], every: 0.09, vol: 0.06 }], drone: t => void t },
  sounds: {
    chime: [{ voice: "osc", type: "triangle", hz: 220, to: 880, pan: 0.6, dry: true }],
    pop: { gap: 0.07, play: (t, n: number) => void (t + n) },
    ring: { events: [{ voice: "click", hz: 2000, q: 3 }], always: true },
  },
});
declared.chime();
CracktroDeck.create({ sound: declared });
CracktroDeck.synth(kit => ({ extend: () => ({ techno: (k: number) => kit.osc("sine", kit.hz(36), kit.ac?.currentTime ?? 0, k, 0.1, { dest: kit.dry ?? undefined }) }) }));
// @ts-expect-error unknown voice
CracktroDeck.synth({ sounds: { x: [{ voice: "kazoo" }] } });

const { aw } = CracktroDeck;
const pick: () => string = aw.pickEngine(7, aw.engines);
const flow: SVGSVGElement = aw.svg(
  { viewBox: "0 0 800 200", label: "Hand-off" },
  aw.arrows("hf") + aw.agent({ id: "t1", x: 60, y: 60, w: 220, engine: "claude" }) + aw.maintainer({ x: 60, y: 150, avatar: "ducky" }) + aw.box({ x: 400, y: 60, icon: "pr" }) + aw.wire({ d: "M96 60H364", prefix: "hf" })
);
const claude: CracktroDeck.Brand = aw.brands.claude;
void [pick, flow, claude, aw.icon("merge", 0, 0, 24), aw.icon("pr", 0, 0, 24, null), aw.badge({ x: 0, y: 0, engine: "codex", icon: "pr" }), aw.arrow("hfX", "#fff", 6), aw.esc("<b>")];
// @ts-expect-error people are only the GitHub mascots
aw.developer({ x: 0, y: 0, avatar: "octocat" });
// @ts-expect-error engines are the known agentic engines
aw.agent({ x: 0, y: 0, engine: "gpt" });

const lanes: string = aw.lanes(
  [
    [0, 600, "AGENTS"],
    [600, 1200, "PEOPLE"],
  ],
  { id: "hfLane", width: 1200, height: 400 }
);
const edges: string = aw.edges(
  [
    ["hfE1", "M96 60H364", "p", ["files", "issue"], 230, 40],
    ["hfE2", "M400 96V150", "b"],
  ],
  { prefix: "hf" }
);
const proc: CracktroDeck.AwProcess = aw.process({
  svg: flow,
  seq: [
    ["hfE1", "t1"],
    [null, "t2", 1600],
    ["hfE2", ["t3", "t4"]],
  ],
  lane: { t1: 0, t2: 1 },
  lanePrefix: "hfLane",
  stages: { null: (f, k, c) => void [f, k, c] },
  onArrive: (k, node) => void [k, node],
});
proc.reset();
proc.tick(CracktroDeck.now());
const { at, flight } = aw.cues({ svg: flow, pop: k => void k }).clear();
at(0, () => {});
flight(200, "hfE1", 900, "#ab7df8", 1);
void [lanes, edges, proc.cycle, aw.ease(0.5), aw.timeline([["hfE1", "t1"]], 900, 1000).end];
// @ts-expect-error a step needs its edge and node
aw.process({ svg: flow, seq: [["hfE1"]] });
const tiles: CracktroDeck.AwVisual = aw.tiles({ n: 5, glyphs: ["{", "pr"], rand: () => 0.5 });
const race = aw.race({ slow: { label: "1h review", ms: 7200 }, fast: { label: "30sec skim", ms: 400 }, onFast: n => void n });
const concept: CracktroDeck.Slide = aw.concept({ group: "mindset", kicker: "K", problem: "P", answer: "A", visual: tiles, notes: "n" });
aw.concept({ group: "trust", layout: "center", kicker: "K", problem: "P", answer: ["A", "B"], visual: race, mascot: { href: "m.png", rotate: 10 } });
const conceptTheme: CracktroDeck.Theme = aw.conceptTheme({ ang: Math.PI / 8, music: "trust" });
void [concept, conceptTheme];
// @ts-expect-error a concept layout is split or center
aw.concept({ group: "g", kicker: "K", problem: "P", answer: "A", layout: "grid" });
declare const bgPlan: CracktroDeck.BrandGrid.Plan;
const bgMode: CracktroDeck.BrandGrid.ModeId = bgPlan.mode;
void (bgPlan.mode === "wall");
// @ts-expect-error plan.mode is a ModeId string, not a Mode object
void bgPlan.mode.id;
const bgTheme: CracktroDeck.Theme = { ...conceptTheme, fixed: ["base", "glow"], snap: true };
const bgPending: number | undefined = concept.pending?.();
void [bgMode, bgTheme, bgPending];
declare const bgApi: CracktroDeck.BrandGrid.API;
declare const bgSlide: CracktroDeck.BrandGrid.BrandSlide;
const bgDisplay: { scale: number; fits: boolean } = bgPlan.display;
const bgUnfit: number = bgPlan.display.unfit[0].need.w + bgPlan.display.unfit[0].have.h + bgPlan.display.requested;
const bgK: number = bgApi.planScale("x") + bgSlide.displayScale + bgSlide.planFor(0.5).display.scale;
const bgM: number | null = bgApi.measureScale(document.body, 1920, 1080);
const bgCfg: CracktroDeck.BrandGrid.SlideConfig = { brands: ["a"], displayScale: "auto" };
const bgOpt: CracktroDeck.BrandGrid.Options = { displayScale: 0.5 };
const bgPx: number | undefined = bgPlan.byId.get("a")?.px?.clearMinPx;
// @ts-expect-error Options.displayScale is a number; "auto" belongs to SlideConfig
const bgBad: CracktroDeck.BrandGrid.Options = { displayScale: "auto" };
// @ts-expect-error BrandSlide.plan is readonly
bgSlide.plan = bgPlan;
void [bgDisplay, bgUnfit, bgK, bgM, bgCfg, bgOpt, bgPx, bgBad];
