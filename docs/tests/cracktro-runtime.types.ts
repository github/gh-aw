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
void [pick, flow, claude, aw.icon("merge", 0, 0, 24), aw.esc("<b>")];
// @ts-expect-error people are only the GitHub mascots
aw.developer({ x: 0, y: 0, avatar: "octocat" });
// @ts-expect-error engines are the known agentic engines
aw.agent({ x: 0, y: 0, engine: "gpt" });
