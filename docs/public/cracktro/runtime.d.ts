/** Public API of the classic-script cracktro runtime. */
declare namespace CracktroDeck {
  type Child = Node | string | number | null | undefined | Child[];

  interface Slide {
    group: string;
    el: HTMLElement & { _lt?: ReturnType<typeof setTimeout> };
    /** Stable `#id` link; defaults to a slug of the heading (set it to keep a link after renaming). */
    id?: string;
    notes?: string;
    experimental?: string;
    /** A Show evidence button the runtime pins top right (below a badge); place `evidence(cfg)` by hand instead to tie it to a demo step. */
    evidence?: Evidence;
    key?: string;
    under?: string;
    techno?: number;
    enter?(direction: number): void;
    tick?(time: number): void;
    onNext?(): boolean | void;
    onPrev?(): boolean | void;
    onKey?(event: KeyboardEvent): boolean | void;
    header?: boolean;
    parent?: Slide;
    kids?: Slide[];
    band?: number;
    step?: number;
    red?: boolean;
    /** Runtime-owned drawing layer and its shapes (ZoomIt-style ink), created on first use. */
    inkEl?: SVGSVGElement;
    ink?: SVGElement[];
  }

  interface Theme {
    base: number[];
    pal: string[];
    grid: number[];
    ang: number;
    /** Grid cell in px at the design size, at least 12. */
    cell: number;
    accent: string[];
    prog: number[];
    music?: string;
    red?: boolean;
    light?: boolean;
    /** Background pattern drawn on the grid lattice; default "grid". */
    pattern?: "grid" | "lines" | "dots" | "cross" | "none";
    /** Multiplier for the drifting glow blobs' strength (0 hides them); default 1. */
    glow?: number;
    /** Multiplier for the glow blobs' drift speed (0 holds them still); default 1. */
    drift?: number;
    /** Red-wash stops [inner, mid, outer, shade?, edge?]: inner/mid/outer #rrggbb (else the default red wash is kept); shade and edge #rrggbb[aa], defaulting to mid and outer with alpha. */
    wash?: string[];
  }

  /** One @font-face rule; `src` is a URL, or raw CSS when it contains url(...) or local(...). */
  interface FontFace {
    family: string;
    src: string;
    weight?: string | number;
    stretch?: string;
    style?: string;
    range?: string;
    /** font-display; default "swap". */
    display?: string;
  }

  /** Deck typography: families and the width axis become :root tokens (--sans, --display, --mono, --wdth); the rest styles body. */
  interface Typography {
    /** Body family list (--sans). */
    sans?: string;
    /** Headings, letter titles and large figures (--display); defaults to var(--sans). */
    display?: string;
    /** Code and labels (--mono). */
    mono?: string;
    /** "wdth" variation axis value (--wdth). */
    width?: number | string;
    weight?: number | string;
    /** letter-spacing */
    tracking?: string;
    /** font-feature-settings */
    features?: string;
    /** font-size-adjust */
    adjust?: number | string;
    /** Appended to the deck's faces when a skin sets them. */
    faces?: FontFace[];
  }

  /** Sound style a skin passes to Sound.theme. */
  interface SoundStyle {
    /** Oscillator type for tone and pad voices. */
    wave?: OscillatorType;
    /** Oscillator type for bell partials. */
    bell?: OscillatorType;
    /** Detune multiplier (0 = pure). */
    detune?: number;
    /** Semitones added to the band music. */
    transpose?: number;
    /** A MUSIC key played on every band, or false for the slide whoosh only. */
    music?: string | false;
    /** Echo (delay feedback and wet) multiplier. */
    echo?: number;
    /** Master volume multiplier. */
    volume?: number;
  }

  /** A data-only look (T, ?skin=<name>): theme overlays in order band < dark or light (by the band's own flag) < bands[group]; `light` itself never changes. */
  interface Skin {
    title?: string;
    /** One line shown in the switch toast and the share dialog. */
    summary?: string;
    band?: Partial<Theme>;
    dark?: Partial<Theme>;
    light?: Partial<Theme>;
    bands?: Record<string, Partial<Theme>>;
    /** CSS custom properties set on <html>: chrome tokens --ui-accent, --ui-bg, --ui-line, --ui-fg, --ui-hi, --ui-dot, or any deck token. */
    tokens?: Record<string, string | number>;
    type?: Typography;
    sound?: SoundStyle;
  }

  interface Sound {
    readonly muted: boolean;
    toggle(): boolean;
    cut(): void;
    techno(level: number): void;
    slide(direction: number, music: string | undefined, shift: number): void;
    touch(): void;
    step(direction: number): void;
    /** Optional: create or resume the audio context; kiosk mode calls it from the starting gesture while sound is on. */
    unlock?(): unknown;
    /** Optional: apply the active skin's sound style; called on load and on every skin change. */
    theme?(style: SoundStyle): void;
    /** Optional: the break timer's sounds; `tick(n, at)` schedules beat `n` `at` seconds ahead, `ring()` sounds at zero. */
    clock?: { tick?(n: number, at?: number): void; ring?(): void };
    /** Optional: a short chime; the break timer falls back to it when `clock.ring` is missing. */
    notify?(human?: boolean): void;
  }

  interface Services {
    h: API["h"];
    letters: API["letters"];
    resetIndex: API["resetIndex"];
    font: API["font"];
    sound: Sound;
    current(): Slide | undefined;
  }

  /** A predefined filtered view of the deck (`#<slide-id>&tour=<name>`): whole bands by group plus single slides by id. */
  interface Tour {
    title?: string;
    /** One-line description shown under the title in the slide map. */
    summary?: string;
    bands?: string[];
    slides?: string[];
  }

  interface Config {
    slides?: Slide[] | ((services: Services) => Slide[]);
    themes?: Record<string, Partial<Theme>>;
    /** Band title, subtitle and optional header slide id (defaults to the group). */
    bands?: Record<string, [title: string, subtitle: string, id?: string]>;
    solo?: Record<string, string>;
    prototypes?: Record<string, string>;
    tours?: Record<string, Tour>;
    /** Deck typography (see Typography); a skin's `type` overlays it. */
    type?: Typography;
    /** CSS custom properties set on <html> for every skin; a skin's `tokens` overlay them. */
    tokens?: Record<string, string | number>;
    /** Named looks cycled with T / Shift+T, linked with `skin=<name>` and remembered in localStorage (aw-skin). */
    skins?: Record<string, Skin>;
    /** Default skin name; defaults to the first in `skins`. */
    skin?: string;
    last?: string | null;
    sound?: Sound;
    /** Milliseconds each slide stays up in kiosk mode (K); default 15000, minimum 1000. */
    kioskInterval?: number;
    /** Closed captions (C, CC) in kiosk mode: `scripts` maps a slide id to two speakers' alternating lines, captioned as roll-up speech-to-text; slides without one read their heading and slides.md summary. */
    captions?: { scripts?: Record<string, string[]> };
    /** Recorded voice track (V) for kiosk mode: per slide id, [caption hash, duration s] of its file `<base><id>.webm` (base "voice/"); a file plays only while the FNV-1a hash of the slide's caption lines matches, else speech synthesis reads them. Generated by .github/skills/cracktro-voice/voice.mjs. */
    voice?: { version?: number; config?: string; base?: string; slides: Record<string, [hash: string, duration: number]> };
    /** Optional full-screen workflow wizard (wizard.js); adds a dock button and the W key. */
    wizard?: { title?: string; key?: string; open(o?: { sound?: Sound }): void; isOpen(): boolean; close?(): void };
    css?: string;
    width?: number;
    height?: number;
  }

  interface Row {
    group: string;
    items: Slide[];
    first: number;
    start: number;
    header?: Slide;
  }

  /** A slide's recorded voice clip against its caption lines: `synced` (hash matches), `stale` (captions changed since recording), `missing` (no clip), `unverified` (clip present but captions not loaded, e.g. a bare static server without the generated captions.js). */
  type VoiceStatus = "synced" | "stale" | "missing" | "unverified";

  /** One row of {@link Controller.list}, in navigation order. */
  interface SlideInfo {
    /** 0-based position; `go(index)` opens it. */
    index: number;
    /** Stable `#id` link. */
    id: string;
    /** The heading as one readable line. */
    heading: string;
    group: string;
    /** Id of the column head this example hangs under, or `null`. */
    parent: string | null;
    /** True for a generated band header. */
    header: boolean;
    voice: VoiceStatus;
  }

  /** Deck-wide voice track check from {@link Controller.voiceSync}; each list holds slide ids. */
  interface VoiceReport {
    /** True when every slide is `synced` and the table has no orphans. */
    ok: boolean;
    /** Whether caption lines were loaded (`captions`); without them clips cannot be verified. */
    captions: boolean;
    /** Whether this browser can play the recorded track (WebM/Opus). */
    playable: boolean;
    synced: string[];
    stale: string[];
    missing: string[];
    unverified: string[];
    /** Voice table ids that match no slide (renamed or removed slides). */
    orphans: string[];
  }

  interface Controller {
    slides: Slide[];
    rows: Row[];
    /** Every slide, band headers included, in navigation order, with its id, heading and voice status. */
    list(): SlideInfo[];
    /** Check the recorded voice track (`voice`) against the caption lines (`captions`) for every slide, without playing audio. */
    voiceSync(): VoiceReport;
    go(index: number): void;
    next(): void;
    prev(): void;
    band(direction: number): void;
    current(): number;
    /** Start a configured tour at its first slide, or show every slide again with `null`. */
    tour(name: string | null): void;
    tours(): string[];
    /** Read the active skin, or switch to one (throws on an unknown name) and return it. */
    skin(name?: string): string;
    skins(): string[];
    font: API["font"];
    /** Start (`true`), stop (`false`) or toggle kiosk mode; returns whether it is on. Fullscreen needs a user gesture, so a scripted start rotates in the window. */
    kiosk(on?: boolean): boolean;
    /** Start (`true`), stop (`false`) or toggle closed captioning (CC); starting it starts kiosk mode, stopping kiosk mode stops it. Returns whether it is on. */
    captions(on?: boolean): boolean;
    /** Start (`true`), stop (`false`) or toggle the voice (V): the recorded voice track (`voice`) or browser speech synthesis reads the caption lines aloud; starting it starts kiosk mode, stopping kiosk mode stops it. Always `false` where the browser can play neither. Returns whether it is on. */
    voice(on?: boolean): boolean;
    /** Turn animations on (`true`), off (`false`) or toggle them (Q); the choice is remembered. Off applies the deck's reduced-motion rules and finishes CSS animations and transitions at once. Returns whether animations are on. */
    motion(on?: boolean): boolean;
  }

  /** A bundled excerpt for the Show evidence panel; `evidence(cfg)` validates it and returns the slide's trigger button. */
  interface Evidence {
    /** `yaml` (a workflow or config excerpt), `markdown` (a prompt, agent or docs excerpt), `diff` (a pull request diff) or `run` (a recorded run log); sets the panel label. `yaml` and `markdown` must link their exact lines at a pinned commit in code view. */
    kind: "yaml" | "markdown" | "diff" | "run";
    /** The panel heading. */
    title: string;
    /** Source path shown under the heading, e.g. `.github/workflows/example.md`. */
    file?: string;
    /** The excerpt, one string per source line, bundled in the deck so opening the panel makes no network request. */
    lines: string[];
    /** 1-based source line number of `lines[0]`. */
    first: number;
    /** Source line numbers to highlight (each within the excerpt). */
    mark?: number[];
    /** One sentence tying the highlighted lines to the slide's claim. */
    note?: string;
    /** https link to the source; for `yaml`, a code-view blob permalink at a full commit SHA (`?plain=1`) whose `#L<first>-L<last>` anchor matches the excerpt. */
    href: string;
  }

  interface API {
    h(tag: string, attrs?: Record<string, any>, ...children: Child[]): HTMLElement;
    letters(text: string, className?: string): HTMLElement;
    resetIndex(): number;
    /** A Show evidence button for a slide: it opens `cfg` in a modal panel and holds the slide (clock, tick, CSS animations) until Esc or Close returns focus to it; a linked presenter or audience window opens and closes the same panel. Throws on an invalid config. */
    evidence(cfg: Evidence): HTMLButtonElement;
    create(config?: Config): Controller;
    /** The controller the last `create()` returned, or `null` before one ran; scripts and tests reach the running deck here. */
    deck(): Controller | null;
    /** The resolved family list for a type role, for canvas text (ctx.font cannot read CSS variables). */
    font(role?: "sans" | "display" | "mono"): string;
    /** True when the viewer turned animations off (Q, a link's `motion=0`) or the system asks for reduced motion; slide code checks it instead of `matchMedia`. */
    reducedMotion(): boolean;
    /** The current slide's clock in ms, `performance.now()` less the time it spent parked by a jump out of a tour (the clock `tick(t)` gets); slide code times its steps with it so a resumed tour continues from the exact step it left. */
    now(): number;
    /** True when the page loaded as an embedded slide (`?slide=<id>&embed=1`): one slide, no chrome, input or sound. */
    readonly embed: boolean;
    /** True in the presenter window (`#<id>&presenter=<sid>`, <sid> pairing it with the audience window that opened it): live slide beside notes, next slide, timer and controls, synced with the audience window. */
    readonly presenter: boolean;
  }
}

declare const CracktroDeck: CracktroDeck.API;

interface Window {
  CracktroDeck: CracktroDeck.API;
}
