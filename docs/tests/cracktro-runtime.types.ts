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
