// Talk content for the cracktro runtime (runtime.js): slides, band themes, skins, sound and typography.
// Written once by the cracktro skill's scaffold.mjs, then yours: rerunning the scaffold refreshes runtime.js and the
// fonts only. This starter is a cracktro about cracktro: it teaches the controls and the skill, then gets replaced.
// Keep the slide list (Id, Summary, Keywords, Captions) in step with every slide added, moved or reworded here.
(() => {
  const TITLE = "%TITLE%";
  const W = 1920,
    H = 1080;

  // ---------- styles ----------
  // Prefix: ct- (starter). Families come from TYPE as var(--sans), var(--display) and var(--mono); never hard-code one.
  const css = `
    .ct { --ac: #79c0ff; --ac2: #4493f8; color: #e6edf3; font: 400 32px/1.4 var(--sans); box-sizing: border-box;
      padding: 104px 140px 150px; display: grid; grid-template-rows: auto 1fr; gap: 44px; }
    .ct *, .ct *::before, .ct *::after { box-sizing: border-box; }
    .ct.nav { --ac: #79c0ff; --ac2: #4493f8; }
    .ct.show { --ac: #e3b341; --ac2: #d29922; }
    .ct.build { --ac: #d2a8ff; --ac2: #ab7df8; }
    .ct.features { --ac: #5fed83; --ac2: #0fbf3e; }
    .ct.home { --ac: #5fed83; --ac2: #0fbf3e; }
    .ct-h { display: grid; gap: 18px; align-content: start; }
    .ct-h .kicker { color: #9198a1; }
    .ct h2 { margin: 0; font: 700 84px/1.04 var(--display); font-variation-settings: "wght" 700, "wdth" var(--wdth); color: #f0f6fc; }
    .ct h2 em, .ct-acc { font-style: normal; color: var(--ac); }
    .ct-lede { margin: 0; max-width: 1380px; font-size: 34px; color: #c9d1d9; }
    .ct-body { display: grid; gap: 28px; align-content: start; min-height: 0; }
    .ct-cols { display: grid; grid-template-columns: 1fr 1fr; gap: 32px; align-items: start; }
    .ct-cols.wide { grid-template-columns: 1.25fr 1fr; }
    .ct-card { background: #151b23e0; border: 1px solid #30363d; border-radius: 22px; padding: 28px 34px; display: grid; gap: 14px; align-content: start; }
    .ct-card h3 { margin: 0; font: 700 34px/1.2 var(--display); font-variation-settings: "wght" 700, "wdth" var(--wdth); color: #f0f6fc; }
    .ct-card p { margin: 0; color: #c9d1d9; font-size: 28px; line-height: 1.4; }
    .ct-card .ct-lbl { font: 500 20px/1 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: var(--ac); }
    .ct-row { display: grid; grid-template-columns: 330px 1fr; gap: 24px; align-items: center; padding: 12px 0; border-top: 1px solid #30363d; font-size: 28px; color: #c9d1d9; }
    .ct-row:first-of-type { border-top: 0; }
    .ct-keys { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
    .ct kbd { display: inline-block; min-width: 1.6em; padding: 3px 12px 2px; border: 1px solid #3d444d; border-bottom-width: 4px; border-radius: 10px;
      background: #0d1117; color: #f0f6fc; font: 500 24px/1.3 var(--mono); text-align: center; }
    .ct code, .ct-code { font-family: var(--mono); color: var(--ac); }
    .ct-code { margin: 0; padding: 24px 28px; border-radius: 18px; background: #0d1117e8; border: 1px solid #30363d; color: #c9d1d9;
      font-size: 24px; line-height: 1.5; white-space: pre; overflow: hidden; }
    .ct-code b { color: var(--ac); font-weight: 500; }
    .ct-code i { color: #8b949e; font-style: normal; }
    .ct-note { margin: 0; font: 400 26px/1.4 var(--sans); color: #9198a1; }
    .ct-note b { color: #e6edf3; font-weight: 600; }
    /* in-slide steps: elements with data-at="k" light up once the step reaches k */
    .ct [data-at] { transition: opacity .45s ease, transform .45s cubic-bezier(.2,.9,.2,1), border-color .45s ease; }
    .ct [data-at]:not(.on) { opacity: .16; transform: translateY(10px); }
    .ct [data-at].on.ct-card { border-color: color-mix(in srgb, var(--ac) 55%, #30363d); }
    @media (prefers-reduced-motion: reduce) { .ct [data-at] { transition: none; } .ct [data-at]:not(.on) { transform: none; } }

    /* title and finale: restrained bars, a clear title and a quiet scroller */
    .ct-title { display: grid; grid-template-rows: auto; place-content: center; justify-items: center; text-align: center; gap: 28px; padding: 0 120px 120px; overflow: hidden; }
    .ct-title h1 { position: relative; max-width: 1600px; margin: 0; font: 800 124px/1.08 var(--display); color: #f0f6fc; --lg: #5fed83; }
    .ct-title .kicker { position: relative; color: #8cf2a6; }
    .ct-title p { position: relative; margin: 0; max-width: 1300px; font-size: 34px; color: #c9d1d9; }
    .ct-title-commands { position: relative; display: grid; grid-template-columns: 1.1fr 1fr; gap: 20px; width: min(1500px, 100%); text-align: left; }
    .ct-title-command { display: grid; gap: 12px; padding: 18px 24px; border: 1px solid #3d444d; border-radius: 14px; background: #0d1117e8; }
    .ct-title-command b { color: #8cf2a6; font: 500 18px/1.2 var(--mono); letter-spacing: .1em; }
    .ct-title-command code { color: #e6edf3; font: 400 20px/1.4 var(--mono); overflow-wrap: anywhere; }
    .ct-bars { position: absolute; inset: 0; pointer-events: none; }
    .ct-bars i { position: absolute; left: 0; right: 0; top: 34%; height: 18px; opacity: .1;
      background: linear-gradient(#0a241b, #08872b 30%, #8cf2a6 50%, #08872b 70%, #0a241b);
      animation: ct-bar 18s ease-in-out infinite; animation-delay: calc(var(--n) * -1.4s); }
    @keyframes ct-bar { 0%, 100% { transform: translateY(-48px); } 50% { transform: translateY(48px); } }
    .ct-scroll { position: absolute; left: 0; right: 0; bottom: 118px; height: 90px; overflow: hidden; font: 700 30px/90px var(--mono); color: #8cf2a6;
      -webkit-mask-image: linear-gradient(90deg, transparent, #000 12%, #000 88%, transparent); mask-image: linear-gradient(90deg, transparent, #000 12%, #000 88%, transparent); }
    .ct-scroll > span { position: absolute; left: 0; top: 0; white-space: nowrap; animation: ct-marq 64s linear infinite; }
    .ct-scroll i { display: inline-block; font-style: normal; animation: ct-wave 4s ease-in-out infinite; animation-delay: calc(var(--i) * -.16s); }
    @keyframes ct-marq { from { transform: translateX(${W}px); } to { transform: translateX(-100%); } }
    @keyframes ct-wave { 0%, 100% { transform: translateY(-4px); } 50% { transform: translateY(4px); } }
    @media (prefers-reduced-motion: reduce) { .ct-bars, .ct-scroll { display: none; } }

    /* live slide map (Bands, lines and columns) */
    .ct-map { display: grid; gap: 14px; align-content: start; padding: 28px 30px; border-radius: 22px; background: #0d1117d0; border: 1px solid #30363d; }
    .ct-mrow { display: grid; grid-template-columns: 210px 1fr; gap: 16px; align-items: start; }
    .ct-mrow > span { font: 500 20px/34px var(--mono); color: #8b949e; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
    .ct-mline { display: flex; gap: 8px; align-items: flex-start; }
    .ct-mcol { display: grid; gap: 6px; justify-items: center; }
    .ct-mc { width: 34px; height: 34px; border-radius: 7px; background: #30363d; transition: background .35s, box-shadow .35s; }
    .ct-mc.hd { background: transparent; box-shadow: inset 0 0 0 2px #3d444d; }
    .ct-mc.kid { width: 22px; height: 22px; border-radius: 5px; }
    .ct-mc.me { background: var(--ac); box-shadow: 0 0 0 4px #79c0ff40; }
    [data-step="1"] .ct-mrow.cur .ct-mc:not(.kid) { background: #4493f8; }
    [data-step="2"] .ct-mc.hd, [data-step="2"] .ct-mrow:first-child .ct-mc:first-child { box-shadow: inset 0 0 0 3px #79c0ff; }
    [data-step="3"] .ct-mcol.col .ct-mc { background: #4493f8; }
    .ct-mc.me, [data-step] .ct-mc.me { background: #cae8ff; }
    .ct-legend { display: flex; gap: 26px; font: 400 22px/1 var(--mono); color: #8b949e; }
    .ct-legend span { display: inline-flex; gap: 10px; align-items: center; }
    .ct-legend .ct-mc { width: 22px; height: 22px; }

    /* stacked tiers (Prompt the skill) and pipeline (How the voice works) */
    .ct-tiers { display: grid; gap: 18px; }
    .ct-tier { display: grid; grid-template-columns: 300px 1fr; gap: 28px; align-items: center; padding: 22px 30px; border-radius: 20px; background: #151b23e0; border: 1px solid #30363d; }
    .ct-tier .ct-lbl { font: 500 21px/1.3 var(--mono); letter-spacing: .08em; text-transform: uppercase; color: var(--ac); }
    .ct-tier b { display: block; font: 700 32px/1.2 var(--display); font-variation-settings: "wght" 700, "wdth" var(--wdth); color: #f0f6fc; margin-top: 6px; letter-spacing: 0; text-transform: none; }
    .ct-chips { display: flex; flex-wrap: wrap; gap: 10px; }
    .ct-chips span { padding: 6px 14px; border-radius: 999px; border: 1px solid #3d444d; background: #0d1117; font: 400 22px/1.3 var(--mono); color: #c9d1d9; }
    .ct-chips span b { display: inline; font: inherit; color: var(--ac); margin: 0; }
    .ct-pipe { display: grid; grid-template-columns: repeat(4, 1fr); gap: 46px; position: relative; }
    .ct-pipe > .ct-card { position: relative; }
    .ct-pipe > .ct-card:not(:last-child)::after { content: "→"; position: absolute; right: -40px; top: 50%; transform: translateY(-50%); font: 700 36px/1 var(--mono); color: var(--ac); }
    .ct-fork { display: grid; gap: 10px; }
    .ct-fork div { padding: 10px 16px; border-radius: 12px; background: #0d1117; border: 1px solid #3d444d; font-size: 24px; line-height: 1.35; color: #c9d1d9; }
    .ct-fork div:first-child { border-color: color-mix(in srgb, var(--ac) 60%, #3d444d); }
    .ct-fork div:last-child { border-style: dashed; }

    /* live status rows (Kiosk, captions and voice; Design a theme) */
    .ct-live { display: grid; grid-template-columns: 250px 1fr; gap: 10px 22px; font-size: 26px; }
    .ct-live dt { font: 500 21px/1.6 var(--mono); color: #8b949e; text-transform: uppercase; letter-spacing: .06em; }
    .ct-live dd { margin: 0; color: #e6edf3; }
    .ct-skin { font: 700 64px/1.1 var(--display); font-variation-settings: "wght" 700, "wdth" var(--wdth); color: var(--ac); }
    .ct-steps { display: grid; gap: 18px; counter-reset: ct; }
    .ct-steps > div { display: grid; grid-template-columns: 64px 1fr; gap: 22px; align-items: start; }
    .ct-steps > div::before { counter-increment: ct; content: counter(ct); display: grid; place-items: center; width: 56px; height: 56px; border-radius: 50%;
      border: 2px solid var(--ac); color: var(--ac); font: 700 28px/1 var(--mono); }
    .ct-steps p { margin: 0; font-size: 28px; color: #c9d1d9; }
    .ct-steps p:first-child { color: #f0f6fc; font-weight: 600; }
    .ct-steps .ct-code { margin-top: 10px; font-size: 22px; padding: 14px 20px; }
    .ct-feature-stage { position: relative; display: grid; align-content: center; gap: 18px; min-height: 430px; padding: 48px 56px;
      overflow: hidden; border: 1px solid #5fed8355; border-radius: 24px; background: radial-gradient(ellipse at 50% 45%, #0d291d, #0d1117 72%); }
    .ct-feature-word { margin: 0; color: #f0f6fc; font: 800 148px/1 var(--display); letter-spacing: -.03em; text-shadow: 0 0 28px #5fed8340; }
    .ct-feature-bars { display: flex; align-items: end; gap: 8px; height: 54px; }
    .ct-feature-bars i { flex: 1; height: var(--h); border-radius: 4px; background: linear-gradient(90deg, var(--ac2), var(--ac)); opacity: .7;
      transform: scaleY(.88); transform-origin: bottom; animation: ct-feature-breathe 4s ease-in-out infinite alternate; animation-delay: calc(var(--i) * -.23s); }
    @keyframes ct-feature-breathe { to { transform: scaleY(1); opacity: .95; } }
    .ct-feature-live { font: 700 54px/1.1 var(--display); color: var(--ac); }
    .ct-feature-pills { display: flex; flex-wrap: wrap; gap: 16px; }
    .ct-feature-pills span { padding: 10px 18px; border: 1px solid #5fed8344; border-radius: 999px; background: #0d1117bb; color: #c9d1d9; font: 500 22px/1.2 var(--mono); }
    @media (prefers-reduced-motion: reduce) { .ct-feature-bars i { animation: none; transform: none; } }
  `;

  // ---------- slides ----------
  const slides = ({ h, letters, resetIndex }) => {
    const out = [];
    const kbd = k => h("kbd", {}, k);
    const keys = (...ks) => h("span", { class: "ct-keys" }, ks.map(kbd));
    const row = (ks, text) => h("div", { class: "ct-row" }, keys(...ks), h("span", {}, text));
    const head = (kicker, title, lede) =>
      h("header", { class: "ct-h" }, h("div", { class: "kicker" }, kicker), h("h2", {}, ...[].concat(title)), lede ? h("p", { class: "ct-lede" }, ...[].concat(lede)) : null);
    const em = t => h("em", {}, t);
    const card = (label, title, ...body) => h("div", { class: "ct-card" }, label ? h("div", { class: "ct-lbl" }, label) : null, title ? h("h3", {}, title) : null, ...body);
    const at = (n, el) => (el.setAttribute("data-at", String(n)), el);
    // In-slide steps: → (Space, Enter) and ← (Backspace) walk 0..n before the slide changes; ⌘/Alt+→ skips them.
    const steps = (el, n) => {
      let i = 0;
      const paint = () => {
        el.dataset.step = String(i);
        el.querySelectorAll("[data-at]").forEach(x => x.classList.toggle("on", Number(x.getAttribute("data-at")) <= i));
      };
      paint();
      return {
        enter(dir) {
          i = dir < 0 ? n : 0;
          paint();
        },
        onNext() {
          if (i >= n) return false;
          i++;
          paint();
          return true;
        },
        onPrev() {
          if (i <= 0) return false;
          i--;
          paint();
          return true;
        },
      };
    };
    // Classic cracktro sine scroller; aria-hidden, so search and screen readers skip it.
    const scroller = text =>
      h(
        "div",
        { class: "ct-scroll", "aria-hidden": "true" },
        h(
          "span",
          {},
          [...text].map((c, i) => h("i", { "--i": i }, c === " " ? "\u00a0" : c))
        )
      );

    // Title: the deck introduces itself and its first keys
    {
      resetIndex();
      out.push({
        id: "title",
        group: "intro",
        notes:
          "What: A starter deck that explains itself: every slide teaches one part of the cracktro runtime or the skill that edits it.\nWhy: The fastest way to learn the keys is to use them while reading about them.\nWhen: Press → to step through, or G for the map; replace this deck with your own talk once you know your way around.",
        el: h(
          "section",
          { class: "slide ct ct-title home" },
          h("div", { class: "ct-bars", "aria-hidden": "true" }, [0, 1, 2, 3, 4].map(n => h("i", { "--n": n }))),
          h("div", { class: "kicker" }, "SELF-TEACHING TALK DECK"),
          h("h1", {}, letters(TITLE, "l-grad")),
          h("div", { class: "ct-title-commands" },
            h("div", { class: "ct-title-command" }, h("b", {}, "INSTALL THE SKILL"), h("code", {}, "gh skill install github/gh-aw cracktro --allow-hidden-dirs --pin main")),
            h("div", { class: "ct-title-command" }, h("b", {}, "TRY IT IN YOUR AGENT"), h("code", {}, "/cracktro build a deck for this repo"))
          ),
        ),
      });
    }

    // Features: three quick demonstrations of the stage, theme and interaction.
    {
      const bars = [24, 38, 48, 30, 52, 34, 44, 26, 50, 32, 42, 22].map((height, i) =>
        h("i", { "--i": i, "--h": `${height}px` })
      );
      out.push({
        id: "feature-stage",
        group: "features",
        notes:
          "What: A short visual opening with a luminous stage, a few moving lights and a quiet green glow.\nWhy: It gives the audience an impression of the deck's atmosphere before the walkthrough begins.\nWhen: Let the visual settle, then continue into the live look and interactive reveal.",
        el: h(
          "section",
          { class: "slide ct features" },
          head("Features · opening", ["Welcome to the ", em("afterglow")], "Color blooms. The beat waits. The stage is yours."),
          h(
            "div",
            { class: "ct-feature-stage" },
            h("h1", { class: "ct-feature-word" }, letters("CRACKTRO", "l-grad")),
            h("p", { class: "ct-lede" }, "GREETINGS FROM THE GRID"),
            h("div", { class: "ct-feature-bars", "aria-hidden": "true" }, bars),
            h("div", { class: "ct-feature-pills" }, ["TAKE YOUR TIME", "ENJOY THE SHOW", "WELCOME"].map(label => h("span", {}, label)))
          )
        ),
      });
    }

    {
      let active = "";
      const skinName = h("div", { class: "ct-feature-live" }),
        soundState = h("b", {});
      const paint = () => {
        const deck = window.CracktroDeck.deck();
        const skin = deck?.skin() || "";
        if (skin !== active) {
          active = skin;
          skinName.textContent = SKINS[skin]?.title || skin || "Night";
        }
        soundState.textContent = sound.muted ? "Muted · press M to listen" : "On · press M to mute";
      };
      out.push({
        id: "feature-sound-and-skins",
        group: "features",
        notes:
          "What: A live color change and optional soundtrack, with the current look and sound state shown on stage.\nWhy: Give the audience a taste of the deck's atmosphere while leaving both sound and motion in their control.\nWhen: Press T or Shift+T to change the look, and M to toggle the soundtrack.",
        el: h(
          "section",
          { class: "slide ct features" },
          head("Features · atmosphere", ["Try a new ", em("world")], "Press T to cycle the look; press M if you would like a soundtrack."),
          h(
            "div",
            { class: "ct-cols" },
            card(
              "T / SHIFT+T · LIVE LOOK",
              null,
              skinName,
              h("p", {}, "A new hue, a different mood.")
            ),
            card(
              "M · SOUNDTRACK",
              null,
              h("p", {}, soundState),
              h("p", {}, "The deck starts muted. Turn it on only if you want to hear it.")
            )
          )
        ),
        enter: () => ((active = ""), paint()),
        tick: paint,
      });
    }

    {
      const el = h(
        "section",
        { class: "slide ct features" },
        head("Features · finale", ["Ride the ", em("rhythm")], "Three beats. One story. Follow each reveal at your own pace."),
        h(
          "div",
          { class: "ct-cols" },
          at(1, card("01 · SIGNAL", "Wake the grid", h("p", {}, "A pulse moves across the night."))),
          at(2, card("02 · IGNITION", "Colors in motion", h("p", {}, "The next scene comes alive."))),
          at(3, card("03 · LAUNCH", "The stage is yours", h("p", {}, "Now take the controls.")))
        )
      );
      const st = steps(el, 3);
      out.push({
        id: "feature-interaction",
        group: "features",
        notes:
          "What: A three-step visual sequence that moves from signal to launch.\nWhy: A little anticipation makes the reveal feel like part of the performance.\nWhen: Press → to bring each beat into focus.",
        el,
        enter: st.enter,
        onNext: st.onNext,
        onPrev: st.onPrev,
      });
    }

    // Prompt the skill: the skill's layered structure
    {
      const el = h(
        "section",
        { class: "slide ct build" },
        head("Build · command", [em("/cracktro"), " skill"], "Name the skill, the outcome and a slide id. The agent loads the core rules, then only the guides your task needs."),
        h(
          "div",
          { class: "ct-tiers" },
          at(
            0,
            h(
              "div",
              { class: "ct-tier" },
              h("div", { class: "ct-lbl" }, "Always loaded", h("b", {}, "cracktro SKILL.md")),
              h("div", { class: "ct-chips" }, ["deck layout", "repository context", "slide list upkeep", "people and mascots", "preview loop", "tests", "pull requests"].map(t => h("span", {}, t)))
            )
          ),
          at(
            1,
            h(
              "div",
              { class: "ct-tier" },
              h("div", { class: "ct-lbl" }, "Loaded on demand", h("b", {}, "reference guides")),
              h("div", { class: "ct-chips" }, ["setup.md", "mechanics.md", "content-rules.md", "brand.md", "concept-style.md", "guide-style.md", "perf.md", "data-refresh.md"].map(t => h("span", {}, t)))
            )
          ),
          at(
            2,
            h(
              "div",
              { class: "ct-tier" },
              h("div", { class: "ct-lbl" }, "Sibling skills", h("b", {}, "one job each")),
              h(
                "div",
                { class: "ct-chips" },
                h("span", {}, h("b", {}, "cracktro-theme"), " skins"),
                h("span", {}, h("b", {}, "cracktro-voice"), " voice track"),
                h("span", {}, h("b", {}, "cracktro-speaker-notes"), " notes")
              )
            )
          ),
          at(
            3,
            h(
              "pre",
              { class: "ct-code" },
              h("i", {}, "# name the skill, outcome and slide id"),
              "\nUse the ",
              h("b", {}, "/cracktro"),
              " skill: add a slide after ",
              h("b", {}, "#prompt-the-skill"),
              " on our release flow.\nUse ",
              h("b", {}, "cracktro-theme"),
              " to add a high-contrast skin for a bright projector.\nUse ",
              h("b", {}, "cracktro-speaker-notes"),
              " to tighten the notes on ",
              h("b", {}, "#kiosk-captions-and-voice"),
              "."
            )
          )
        )
      );
      const st = steps(el, 3);
      out.push({
        id: "prompt-the-skill",
        group: "build",
        notes:
          "What: The /cracktro skill in three layers: a core file the agent always reads, reference guides it loads only when a task needs them, and sibling skills for themes, voice and notes.\nWhy: Small always-on rules keep every edit consistent, and lazy guides keep the agent's context free for your slides.\nWhen: Name the skill, the outcome and the slide id in your prompt; the agent picks the guide.",
        el,
        enter: st.enter,
        onNext: st.onNext,
        onPrev: st.onPrev,
      });
    }

    // Bands, lines and columns: a live map of this deck's grid
    {
      const map = h("div", { class: "ct-map", "aria-label": "This deck's bands, drawn live from the runtime" });
      let built = false;
      const build = () => {
        const deck = window.CracktroDeck.deck();
        if (!deck) return;
        built = true;
        const list = deck.list(),
          me = list[deck.current()]?.id,
          groups = [...new Set(list.map(s => s.group))],
          mine = list[deck.current()]?.group;
        map.replaceChildren(
          ...groups.map(g => {
            const items = list.filter(s => s.group === g),
              name = items.find(s => s.header)?.heading || g;
            return h(
              "div",
              { class: `ct-mrow${g === mine ? " cur" : ""}` },
              h("span", {}, name),
              h(
                "div",
                { class: "ct-mline" },
                items
                  .filter(s => !s.parent)
                  .map(s => {
                    const kids = items.filter(k => k.parent === s.id);
                    const cell = h("i", { class: `ct-mc${s.header ? " hd" : ""}${s.id === me ? " me" : ""}`, title: s.heading });
                    return h("div", { class: `ct-mcol${kids.length ? " col" : ""}` }, cell, kids.map(k => h("i", { class: `ct-mc kid${k.id === me ? " me" : ""}`, title: k.heading })));
                  })
              )
            );
          })
        );
      };
      const el = h(
        "section",
        { class: "slide ct nav" },
        head("Navigate · the grid", ["Bands, lines and ", em("columns")], "Each band starts with a generated header on its own themed background, followed by slides and example columns."),
        h(
          "div",
          { class: "ct-cols wide" },
          h(
            "div",
            { class: "ct-body" },
            map,
            h(
              "div",
              { class: "ct-legend" },
              h("span", {}, h("i", { class: "ct-mc me" }), "you are here"),
              h("span", {}, h("i", { class: "ct-mc hd" }), "themed header"),
              h("span", {}, h("i", { class: "ct-mc kid" }), "example")
            )
          ),
          h(
            "div",
            { class: "ct-body" },
            at(1, card("Along a band", null, h("p", {}, keys("→", "←"), " walk the band's main line and wrap into the next band."))),
            at(2, card("Between bands", null, h("p", {}, keys("↓", "PgDn"), " open the next band's generated header and distinct background; ", keys("↑", "PgUp"), " return to the same place above."))),
            at(3, card("Down a column", null, h("p", {}, keys("↓", "↑"), " walk a column of examples; ", kbd("U"), " climbs back to its pattern.")))
          )
        )
      );
      const st = steps(el, 3);
      out.push({
        id: "bands-lines-and-columns",
        group: "move",
        notes:
          "What: A live map of this deck, drawn from the runtime's own slide list: one row per band, a generated themed header, one square per slide, small squares for examples.\nWhy: Positions shift whenever a slide is added, so the deck is navigated by structure and linked by stable ids, never by number.\nWhen: Step through to see which keys move along a band, between bands and down a column.",
        el,
        enter(dir) {
          built = false;
          st.enter(dir);
        },
        tick() {
          if (!built) build();
        },
        onNext: st.onNext,
        onPrev: st.onPrev,
      });
    }

    // Steps before slides: in-slide steps versus slide moves
    {
      const el = h(
        "section",
        { class: "slide ct nav" },
        head("Navigate · steps", ["Steps before ", em("slides")], "Some slides reveal their point in steps. You are on one now: keep pressing → to light up each row."),
        h(
          "div",
          { class: "ct-cols" },
          h(
            "div",
            { class: "ct-card" },
            at(0, row(["→", "Space", "Enter"], "Next step; after the last one, the next slide")),
            at(1, row(["←", "Backspace"], "Previous step; before the first one, the previous slide")),
            at(2, row(["⌘/Alt+→", "⌘/Alt+←"], "Change slide now, skipping any steps")),
            at(3, row(["Home", "End", "Shift+Home"], "First or last slide, or the start of this band")),
            at(4, row(["1…9", "Enter"], "Jump to a slide by number"))
          ),
          at(
            4,
            card(
              "For authors",
              "A step is one return value",
              h("pre", { class: "ct-code" }, h("b", {}, "onNext"), "() {\n  if (i >= last) ", h("b", {}, "return false"), ";\n  show(++i);\n  ", h("b", {}, "return true"), "; ", h("i", {}, "// consumed"), "\n}"),
              h("p", { class: "ct-note" }, "Return ", h("b", {}, "true"), " to keep the slide; reset the step in ", h("code", {}, "enter(dir)"), ". Kiosk mode skips steps.")
            )
          )
        )
      );
      const st = steps(el, 4);
      out.push({
        id: "steps-before-slides",
        group: "move",
        notes:
          "What: Each row lights up with one press of →; the last step shows how a slide claims a key press.\nWhy: Steps let one slide build an argument, while ⌘ or Alt with an arrow always changes slide, so a presenter never gets stuck inside a demo.\nWhen: Use steps for reveals and demos; keep each slide's state in its own closure and reset it in enter.",
        el,
        enter: st.enter,
        onNext: st.onNext,
        onPrev: st.onPrev,
      });
    }

    // Columns hold examples: the pattern slide heading a column
    out.push({
      id: "columns-hold-examples",
      group: "move",
      key: "examples",
      notes:
        "What: This slide heads a column; one example hangs below it, and the dock's down button shows the count.\nWhy: Columns keep worked examples next to the pattern they illustrate without lengthening the main line that kiosk mode and newcomers follow.\nWhen: Press ↓ to visit the example, then U or ↑ to come back; give a slide a key and its examples the same under value.",
      el: h(
        "section",
        { class: "slide ct nav" },
        head("Navigate · columns", ["Columns hold ", em("examples")], "A pattern slide can carry worked examples underneath it. Press ↓ now: one is waiting below."),
        h(
          "div",
          { class: "ct-cols" },
          card(
            "Pattern slide",
            "Names the column",
            h("pre", { class: "ct-code" }, "{\n  group: ", h("b", {}, '"move"'), ",\n  key: ", h("b", {}, '"examples"'), ",\n  …\n}")
          ),
          card(
            "Example slide",
            "Hangs below it",
            h("pre", { class: "ct-code" }, "{\n  group: ", h("b", {}, '"move"'), ",\n  under: ", h("b", {}, '"examples"'), ",\n  …\n}")
          )
        )
      ),
    });

    // Column example: an example slide one level down
    out.push({
      id: "column-example",
      group: "move",
      under: "examples",
      notes:
        "What: An example slide, one level below its pattern.\nWhy: Examples are optional depth: kiosk mode and the band header skip them, and → continues along the main line from the pattern.\nWhen: Put measured or worked cases here; keep the pattern slide general.",
      el: h(
        "section",
        { class: "slide ct nav" },
        head("Navigate · one level down", ["You found the ", em("example")], "Examples sit below the main line. Kiosk mode and band headers skip them, so the main line stays short."),
        h(
          "div",
          { class: "ct-card" },
          row(["↑", "U"], "Back to the pattern slide"),
          row(["→", "⌘/Alt+→"], "Continue along the main line from the pattern"),
          row(["G"], "See the whole grid in the slide map")
        )
      ),
    });

    // Search, map and links: finding a slide without counting
    out.push({
      id: "search-map-and-links",
      group: "move",
      notes:
        "What: Four ways to find a slide: search, the slide map, stable links and tours.\nWhy: A deck grows; titles, ids and tours keep it navigable without anyone counting slides.\nWhen: Share a #id link instead of a page number; build a tour for a short version of the talk.",
      el: h(
        "section",
        { class: "slide ct nav" },
        head("Navigate · find", ["Search, map and ", em("links")], "Never count slides. Find them by words, by structure or by their permanent id."),
        h(
          "div",
          { class: "ct-cols" },
          card("Search", null, h("p", {}, keys("/", "Ctrl+K", "⌘+K"), " fuzzy-search headings, slide text and notes; summaries and keywords join in when the docs build adds them.")),
          card("Slide map", null, h("p", {}, kbd("G"), " shows every band, the tours, break timer lengths and the full keyboard manual; in the map, ", kbd("D"), " designs a custom view.")),
          card("Stable links", null, h("p", {}, "Every slide has an id: this one is ", h("code", {}, "#search-map-and-links"), ". ", kbd("S"), " builds a share link or an embed code.")),
          card("Tours", null, h("p", {}, "Add ", h("code", {}, "&tour=quick"), " to a link for the five-minute tour. ", kbd("X"), " leaves it; ", kbd("B"), " returns after a jump."))
        )
      ),
    });

    // Kiosk, captions and voice: an unattended screen and what powers it here
    {
      const live = h("dl", { class: "ct-live" });
      const paint = () => {
        const deck = window.CracktroDeck.deck();
        const report = deck?.voiceSync();
        const caps = !!window.CracktroCaptions;
        const tts = "speechSynthesis" in window;
        live.replaceChildren(
          h("dt", {}, "Captions"),
          h("dd", {}, caps ? "Captions from the slide list (captions.js)" : "Fallback: each slide's heading, then the first line of its notes"),
          h("dt", {}, "Voice track"),
          h("dd", {}, report && window.CracktroVoice ? `${report.synced.length} of ${report.synced.length + report.stale.length + report.missing.length + report.unverified.length} slides recorded and in sync` : "None: V reads the captions with a local browser voice"),
          h("dt", {}, "Browser speech"),
          h("dd", {}, tts ? "Available (local voices only; no network)" : "Unavailable: V stays off without a recorded track")
        );
      };
      out.push({
        id: "kiosk-captions-and-voice",
        group: "show",
        notes:
          "What: Kiosk mode turns the deck into an unattended screen; the panel on the right reports what this copy of the deck can use for captions and voice.\nWhy: A booth screen needs no presenter, captions serve a noisy or quiet room, and the voice never plays a recording that no longer matches its captions.\nWhen: Press K at a booth or before a talk starts; add captions and a recorded voice when your docs build supports them.",
        el: h(
          "section",
          { class: "slide ct show" },
          head("Present · kiosk", ["Kiosk, captions and ", em("voice")], "K starts an auto-advancing screen for booths and lobbies. Captions and voice ride along."),
          h(
            "div",
            { class: "ct-cols" },
            h(
              "div",
              { class: "ct-card" },
              row(["K"], "Kiosk: fullscreen, one main-line slide every 15 seconds; Esc stops"),
              row(["C"], "Closed captions that roll up as each line is read"),
              row(["V"], "Voice: read the captions aloud"),
              row(["P"], "Presenter view in a second window (kiosk mode)"),
              row(["N", "F"], "Speaker notes · fullscreen")
            ),
            card("In this copy of the deck", null, live, h("p", { class: "ct-note" }, "Share links can start it all: ", h("code", {}, "?kiosk=1&cc=1&voice=1")))
          )
        ),
        enter: paint,
      });
    }

    // Draw, zoom and spotlight: presenter tools on any slide
    out.push({
      id: "draw-zoom-and-spotlight",
      group: "show",
      notes:
        "What: Presenter tools that work on every slide: drawing, zoom, spotlight, a break timer, animation and theme switches.\nWhy: Live talks need pointing and pausing without leaving the deck; drawings stay with their slide and sync to a linked presenter window.\nWhen: Try Ctrl+2 and drag on this slide now; Esc clears the drawings when you are done.",
      el: h(
        "section",
        { class: "slide ct show" },
        head("Present · pointing", ["Draw, zoom and ", em("spotlight")], "Point at anything without leaving the deck. Try it here: press Ctrl+2, then drag."),
        h(
          "div",
          { class: "ct-cols" },
          h(
            "div",
            { class: "ct-card" },
            row(["Ctrl+2"], "Draw mode; drag draws an arrow"),
            row(["Ctrl+drag"], "A box; Ctrl+Shift+drag an arrow, from any mode"),
            row(["R", "G", "B", "O", "Y", "P"], "Ink colour, in draw mode"),
            row(["Ctrl+Z", "E"], "Undo a shape · erase the slide's ink"),
            row(["Esc"], "Leave zoom or spotlight, then clear and leave drawing")
          ),
          h(
            "div",
            { class: "ct-card" },
            row(["Ctrl+1"], "Zoom around the pointer; + and - change it"),
            row(["Ctrl+4"], "Spotlight; [ and ] resize it"),
            row(["Ctrl+3"], "Break timer; ↑ ↓ change the minutes"),
            row(["Q", "M"], "Animations on or off · sound on or off"),
            row(["T", "Shift+T"], "Next or previous skin")
          )
        )
      ),
    });

    // Slide map and timer: navigation, tours and a timed pause
    out.push({
      id: "slide-map-and-timer",
      group: "show",
      notes:
        "What: The slide map collects band tiles, tours, a keyboard manual and the break timer in one place; Ctrl+3 opens the timer directly.\nWhy: A presenter can jump to a slide, design a short view or pause the talk without losing their place.\nWhen: Press G to open the map, then use its top-bar timer button or B; use Ctrl+3 anywhere to open the same timer.",
      el: h(
        "section",
        { class: "slide ct show" },
        head("Present · navigation", ["Map and ", em("timer")], "G opens the map; Ctrl+3 opens the break timer. Both keep you in the talk."),
        h(
          "div",
          { class: "ct-cols" },
          h(
            "div",
            { class: "ct-card" },
            h("div", { class: "ct-lbl" }, "G · SLIDE MAP"),
            row(["Tiles"], "Jump to a slide or move between band headers"),
            row(["Tours"], "Play a short, named route through the talk"),
            row(["Design a view"], "Select slides and copy a focused share link"),
            row(["Manual"], "Browse keyboard and touch gestures")
          ),
          h(
            "div",
            { class: "ct-card" },
            h("div", { class: "ct-lbl" }, "CTRL+3 · BREAK TIMER"),
            row(["Ctrl+3"], "Open the timer from any slide"),
            row(["G", "B"], "Or open it from the map's top bar or Break timer row"),
            row(["↑", "↓"], "Adjust the countdown length"),
            h("p", { class: "ct-note" }, "The timer remembers its length on this device. Close it to return to the same slide.")
          )
        )
      ),
    });

    // Anatomy of a slide: one object in deck.js plus one section in the slide list
    out.push({
      id: "anatomy-of-a-slide",
      group: "build",
      notes:
        "What: The two halves of every slide: the object in deck.js that renders it, and its section in the slide list that describes it.\nWhy: The slide list is what agents, search and captions read; keeping both in one change keeps links, search and voice honest.\nWhen: Every time you add, move, rename or reword a slide; pin an id when a heading may change.",
      el: h(
        "section",
        { class: "slide ct build" },
        head("Build · slides", ["Anatomy of a ", em("slide")], "One object renders it; one section describes it. Change both in the same commit."),
        h(
          "div",
          { class: "ct-cols" },
          card(
            "deck.js",
            null,
            h(
              "pre",
              { class: "ct-code" },
              "out.push({\n  id: ",
              h("b", {}, '"anatomy-of-a-slide"'),
              ",\n  group: ",
              h("b", {}, '"build"'),
              ", ",
              h("i", {}, "// band: row, theme, music"),
              "\n  notes: ",
              h("b", {}, '"What: …\\nWhy: …\\nWhen: …"'),
              ",\n  el: h(",
              h("b", {}, '"section"'),
              ", { class: ",
              h("b", {}, '"slide"'),
              " }, …),\n  enter(dir) {}, onNext() {}, onPrev() {},\n});"
            )
          ),
          card(
            "slides.md",
            null,
            h(
              "pre",
              { class: "ct-code" },
              h("b", {}, "### Anatomy of a slide {#anatomy-of-a-slide}"),
              "\n\n#### Summary\n\nOne public sentence: the takeaway.\n\n#### Keywords\n\nslide object, id, group, notes\n\n#### Captions\n\n- The host asks the question.\n- The builder answers it."
            )
          )
        )
      ),
    });

    // Data-driven slides: render repeated content from a small, checked data set
    {
      const entries = [
        { title: "Map", key: "G", detail: "find a slide" },
        { title: "Kiosk", key: "K", detail: "run a loop" },
        { title: "Timer", key: "Ctrl+3", detail: "take a break" },
      ];
      out.push({
        id: "data-driven-augmentation",
        group: "build",
        notes:
          "What: A synthetic example of data-driven augmentation: a small array supplies the same fields to repeated cards, while one renderer keeps layout consistent.\nWhy: Data separates content from presentation and makes repeated comparisons easy to update; measured values need a source, window, snapshot and refresh guide.\nWhen: Use this for repeated content or a chart, not to disguise unsupported figures; keep the example explicitly illustrative.",
        el: h(
          "section",
          { class: "slide ct build" },
          head("Build · data", ["Data-driven ", em("augmentation")], "Keep repeatable content in a small data set, then render consistent cards, diagrams or slides from it."),
          h(
            "div",
            { class: "ct-cols" },
            h(
              "pre",
              { class: "ct-code" },
              "const ",
              h("b", {}, "items"),
              " = [\n",
              "  { title: ",
              h("b", {}, '"Map"'),
              ", key: ",
              h("b", {}, '"G"'),
              " },\n",
              "  { title: ",
              h("b", {}, '"Kiosk"'),
              ", key: ",
              h("b", {}, '"K"'),
              " },\n",
              "];\n\n",
              "items.",
              h("b", {}, "map"),
              "(item => card(item.title, item.detail,\n  keys(item.key)));"
            ),
            h(
              "div",
              { class: "ct-body" },
              h("div", { class: "ct-lbl" }, "SYNTHETIC EXAMPLE"),
              h("div", { class: "ct-cols" }, ...entries.map(item => card(item.key, item.title, h("p", {}, item.detail)))),
              h("p", { class: "ct-note" }, "For measured data, label the time window and snapshot, cite the source, and keep a refresh guide beside the deck.")
            )
          )
        ),
      });
    }

    // Evidence: a bundled excerpt, pinned to its public source
    out.push({
      id: "show-evidence",
      group: "build",
      notes:
        "What: The evidence panel is an illustrative, static preview of a feature in the shared runtime; real evidence is a bundled excerpt pinned to a public source.\nWhy: Readers can inspect the exact lines behind a claim without a network request, and the deck pauses while the panel is open.\nWhen: Add an evidence config to a slide when it makes a verifiable claim; YAML and Markdown excerpts need a pinned code-view permalink to their exact source lines.",
      el: h(
        "section",
        { class: "slide ct build" },
        head("Build · evidence", ["Show ", em("evidence")], "Bundle the source excerpt with the slide, so a reader can inspect the exact lines behind a claim."),
        h(
          "div",
          { class: "ct-cols" },
          h(
            "div",
            { class: "ct-card" },
            h("div", { class: "ct-lbl" }, "ILLUSTRATIVE PANEL · NOT A LIVE SOURCE"),
            h("h3", {}, "Workflow schedule"),
            h("p", { class: "ct-note" }, "example.yml · lines 12–14"),
            h(
              "pre",
              { class: "ct-code" },
              "12  schedule:\n",
              "13    - cron: ",
              h("b", {}, '"0 9 * * 1-5"'),
              "\n14  permissions: {}"
            ),
            h("p", { class: "ct-note" }, "Highlight only the lines that support this slide's claim.")
          ),
          h(
            "div",
            { class: "ct-card" },
            h("div", { class: "ct-lbl" }, "ADD TO A SLIDE"),
            h(
              "pre",
              { class: "ct-code" },
              "evidence: {\n  kind: ",
              h("b", {}, '"yaml"'),
              ",\n  file, title, first, lines,\n  mark, note, href: ",
              h("b", {}, "pinnedPermalink"),
              ",\n}"
            ),
            row(["Button"], "The runtime opens a modal with the bundled lines"),
            row(["Esc"], "Close and return focus to the same slide"),
            h("p", { class: "ct-note" }, "Opening it holds the slide clock and animations. YAML/Markdown links point to exact lines at a pinned commit.")
          )
        )
      ),
    });

    // How the voice works: captions, recorded clips and the browser fallback
    {
      const el = h(
        "section",
        { class: "slide ct build" },
        head("Build · voice", ["How the ", em("voice"), " works"], "Captions are the script. A recording plays only while it still matches them; otherwise the browser reads them."),
        h(
          "div",
          { class: "ct-pipe" },
          at(0, card("1 · Write", "Captions", h("p", {}, "Two hosts take turns in each slide's Captions field of the slide list."))),
          at(1, card("2 · Build", "captions.js", h("p", {}, "A docs-build integration turns them into the deck's caption script."))),
          at(2, card("3 · Record", "voice/<id>.webm", h("p", {}, "The cracktro-voice skill synthesizes one clip per slide and a table of caption hashes."))),
          at(
            3,
            card(
              "4 · Play",
              "V in kiosk",
              h("div", { class: "ct-fork" }, h("div", {}, "Hash matches: the clip plays"), h("div", {}, "Changed, missing or no track: browser speech with a local voice"))
            )
          )
        ),
        at(3, h("p", { class: "ct-note" }, h("b", {}, "This starter ships neither file."), " V reads each heading and the first line of its notes. The recorded track needs captions.js; check sync with the skill's ", h("code", {}, "voice.mjs check"), "."))
      );
      const st = steps(el, 3);
      out.push({
        id: "how-the-voice-works",
        group: "build",
        notes:
          "What: The voice pipeline: written captions, a generated caption script, recorded clips keyed by a hash of their captions, and playback that checks the hash first.\nWhy: A stale recording never speaks words the slide no longer says; the browser's local speech covers anything unrecorded.\nWhen: Rebuild clips with the cracktro-voice skill in the same change as any caption edit, once your docs build generates captions.",
        el,
        enter: st.enter,
        onNext: st.onNext,
        onPrev: st.onPrev,
      });
    }

    // Design a theme: skins are data, cycled live with T
    {
      const name = h("div", { class: "ct-skin" }),
        about = h("p", { class: "ct-note" });
      let shown = "";
      const paint = () => {
        const deck = window.CracktroDeck.deck();
        const skin = deck?.skin() || "";
        if (skin === shown) return;
        shown = skin;
        const s = SKINS[skin] || {};
        name.textContent = s.title || skin || "default";
        about.textContent = s.summary || "";
      };
      out.push({
        id: "design-a-theme",
        group: "build",
        notes:
          "What: A skin is one data entry: background layers, chrome colours, type and sound. The panel shows the active skin and follows T as you press it.\nWhy: Rooms differ, from bright projectors to calm kiosks, and data-only skins restyle the whole deck without touching slide code or the runtime.\nWhen: Ask the cracktro-theme skill for a new skin with a one-line brief, then check contrast and every band.",
        el: h(
          "section",
          { class: "slide ct build" },
          head("Build · themes", ["Design a ", em("theme")], "Press T now. Skins are pure data in deck.js: no slide or runtime code changes."),
          h(
            "div",
            { class: "ct-cols" },
            h(
              "div",
              { class: "ct-body" },
              card("Active skin · T / Shift+T", null, name, about),
              h(
                "pre",
                { class: "ct-code" },
                "const SKINS = {\n  ",
                h("b", {}, "projector"),
                ": {\n    title: ",
                h("b", {}, '"Projector"'),
                ",\n    dark: { pattern: ",
                h("b", {}, '"dots"'),
                ", glow: ",
                h("b", {}, "0.5"),
                " },\n    tokens: { ",
                h("b", {}, '"--ui-accent"'),
                ": … },\n    type: { weight: ",
                h("b", {}, "500"),
                " },\n    sound: { wave: ",
                h("b", {}, '"sine"'),
                " },\n  },\n};"
              )
            ),
            h(
              "div",
              { class: "ct-card" },
              row(["band"], "Background for every band; dark or light by band; bands for one"),
              row(["tokens"], "Dock, dots, map and dialog colours (--ui-*)"),
              row(["type"], "Families, width and faces for text and canvas"),
              row(["sound"], "Wave, echo, transpose and band music"),
              h("p", { class: "ct-note" }, "Prompt: ", h("b", {}, "Use the cracktro-theme skill"), " with a one-line brief. It checks one accent hue and text contrast of 7:1, muted 4:1.")
            )
          )
        ),
        enter: () => ((shown = ""), paint()),
        tick: paint,
      });
    }

    // Sound is data: a declaration for the runtime synth; each step plays one named sound
    {
      const state = h("b", {});
      const el = h(
        "section",
        { class: "slide ct build" },
        head("Build · sound", ["Sound is ", em("data")], "Name your sounds as lists of notes; the runtime synth plays them. Press M to unmute, then step."),
        h(
          "div",
          { class: "ct-cols" },
          h(
            "pre",
            { class: "ct-code" },
            "CracktroDeck.",
            h("b", {}, "synth"),
            "({\n  muted: ",
            h("b", {}, "true"),
            ",\n  music: { build: [\n    { voice: ",
            h("b", {}, '"bell"'),
            ", note: [59, 62, 66, 71],\n      every: ",
            h("b", {}, "0.09"),
            " },\n  ] },\n  sounds: {\n    ",
            h("b", {}, "chime"),
            ": [{ voice: ",
            h("b", {}, '"bell"'),
            ", note: 84 }],\n    ",
            h("b", {}, "chord"),
            ": [{ voice: ",
            h("b", {}, '"pad"'),
            ",\n      note: [59, 62, 66], dur: 1.6 }],\n    ",
            h("b", {}, "sweep"),
            ": [{ voice: ",
            h("b", {}, '"osc"'),
            ", hz: 220,\n      to: 880, pan: 0.6 }],\n  },\n});"
          ),
          h(
            "div",
            { class: "ct-card" },
            at(1, row(["chime"], "bell · inharmonic partials, rings out")),
            at(2, row(["chord"], "pad · slow filtered chord")),
            at(3, row(["sweep"], "osc · one oscillator sliding up, panned right")),
            row(["voices"], "tone, bell, pad, osc, click; at, note, every, dur, vol, pan, dry"),
            h("p", { class: "ct-note" }, "Sound: ", state, ". Named sounds become methods (", h("code", {}, "sound.chime()"), ") that play only in a slide's first 15 seconds; a skin's ", h("code", {}, "sound"), " restyles them all.")
          )
        )
      );
      const st = steps(el, 3);
      const NAMES = ["chime", "chord", "sweep"];
      const paint = () => {
        const s = sound.muted ? "muted, press M" : "on";
        if (state.textContent !== s) state.textContent = s;
      };
      out.push({
        id: "sound-is-data",
        group: "build",
        notes:
          "What: Sound as a declaration for CracktroDeck.synth: band music and named in-slide sounds as lists of voice events. Each step here plays one of them.\nWhy: Data is easy to prompt, review and restyle; the runtime owns the audio graph, mute, skin styling and the in-slide sound window.\nWhen: Add a named sound for a moment that deserves one; drop to a function of the voice kit only for loops or sequencers.",
        el,
        enter: dir => (st.enter(dir), paint()),
        tick: paint,
        onNext() {
          if (!st.onNext()) return false;
          sound[NAMES[Number(el.dataset.step) - 1]]?.();
          return true;
        },
        onPrev: st.onPrev,
      });
    }

    // Preview and publish: the loop from layout to pull request
    out.push({
      id: "preview-and-publish",
      group: "build",
      notes:
        "What: The loop from a repository's deck layout to a published deck: discover the layout once, scaffold, preview locally, then publish through your docs pipeline.\nWhy: Every repository hosts docs differently, so the skill records the layout instead of guessing, and the scaffold never overwrites your talk.\nWhen: Rerun the scaffold to update the engine; follow the layout's publishing steps for each change.",
      el: h(
        "section",
        { class: "slide ct build" },
        head("Build · ship", ["Preview and ", em("publish")], "No build step: the deck is static files. The layout file says where they live and how they ship."),
        h(
          "div",
          { class: "ct-steps" },
          h("div", {}, h("div", {}, h("p", {}, "Discover the layout once"), h("p", {}, "setup.md writes .github/cracktro.md: deck, slides, serve and the published url."))),
          h("div", {}, h("div", {}, h("p", {}, "Scaffold, and rerun to update"), h("p", {}, "scaffold.mjs refreshes runtime.js and the fonts; it never overwrites index.html, deck.js or the slide list."))),
          h(
            "div",
            {},
            h(
              "div",
              {},
              h("p", {}, "Preview"),
              h("pre", { class: "ct-code" }, "python3 -m http.server 4329 --bind 127.0.0.1 --directory ", h("b", {}, "<serve>"))
            )
          ),
          h("div", {}, h("div", {}, h("p", {}, "Publish"), h("p", {}, "Follow the layout's Before publishing steps; point the canonical and Open Graph links in index.html at its url; attach a 16:9 capture of each changed slide to the pull request.")))
        )
      ),
    });

    // Now make it yours: replace the tutorial with your talk
    {
      resetIndex();
      out.push({
        id: "make-it-yours",
        group: "finale",
        notes:
          "What: The hand-off: this tutorial is scaffolding, and your talk replaces it.\nWhy: The engine, skins and skill stay; only the content is yours to write.\nWhen: Keep a slide or two as a reference, delete the rest together with their slide list sections, and ask the skill for your first real slide.",
        el: h(
          "section",
          { class: "slide ct ct-title home" },
          h("div", { class: "ct-bars", "aria-hidden": "true" }, [0, 1, 2, 3, 4].map(n => h("i", { "--n": n }))),
          h("div", { class: "kicker" }, "Your turn"),
          h("h1", {}, letters("Make it yours", "l-grad")),
          h("p", {}, "Replace these slides and their slide list sections with your talk. Keep the engine; rerun the scaffold to update it."),
          h("pre", { class: "ct-code", style: { position: "relative", textAlign: "left" } }, "Use the cracktro skill to replace the tutorial with a talk about ", h("b", {}, "<your topic>"), "."),
          scroller("THANKS FOR WATCHING ***  GREETINGS TO EVERY DECK THAT SHIPS  ***  PRESS HOME TO START AGAIN  ***  G FOR THE MAP  ***")
        ),
      });
    }
    return out;
  };

  // ---------- sound: the runtime synth (M to mute; starts muted) ----------
  // Declarative: band music (THEME[*].music) and named in-slide sounds are lists of voice events; the runtime owns
  // the audio graph, mute, skin styling and the in-slide sound window. Fields: runtime.d.ts SynthDef and SynthEvent.
  const arp = (note, vol = 0.06) => [{ voice: "bell", note, every: 0.09, vol }];
  const sound = window.CracktroDeck.synth({
    muted: true,
    music: {
      intro: [...arp([60, 64, 67, 72]), { voice: "pad", note: [48, 55, 64], dur: 2.4, vol: 0.03 }],
      features: [...arp([60, 67, 72, 76], 0.045), { voice: "pad", note: [48, 55, 60, 67], dur: 2.2, vol: 0.025 }],
      move: arp([62, 65, 69, 74]),
      show: arp([57, 60, 64, 69]),
      build: arp([59, 62, 66, 71]),
      finale: [...arp([60, 64, 67, 76], 0.07), { voice: "pad", note: [48, 55, 64, 72], dur: 3, vol: 0.035 }],
    },
    sounds: {
      chime: [{ voice: "bell", note: 84, vol: 0.09 }],
      chord: [{ voice: "pad", note: [59, 62, 66], dur: 1.6, vol: 0.05 }],
      sweep: [{ voice: "osc", type: "triangle", hz: 220, to: 880, dur: 0.5, vol: 0.06, pan: 0.6 }],
    },
  });

  // ---------- band themes ----------
  // Fields: runtime.d.ts Theme (base, pal, grid, ang, cell, accent, music, prog, pattern, glow, drift).
  // Keep body text #e6edf3 at 7:1 and muted #8b949e at 4:1 against every pal colour.
  const THEME = {
    intro: { base: [9, 14, 12], pal: ["#0a3d1f", "#0a2e1a", "#06331a", "#0b3a24"], grid: [140, 242, 166, 0.03, 0.075], ang: 15, cell: 40, accent: ["#5fed83", "#0fbf3e", "#bfffd1", "#08872b"], music: "intro", prog: [0] },
    features: { base: [9, 14, 12], pal: ["#0a3d1f", "#0a2e1a", "#06331a", "#0b3a24"], grid: [140, 242, 166, 0.03, 0.075], ang: 15, cell: 36, accent: ["#5fed83", "#0fbf3e", "#bfffd1", "#08872b"], music: "features", prog: [0, 2, 4, 7] },
    move: { base: [9, 13, 24], pal: ["#0c2d6b", "#0a2350", "#102a5c", "#0b1f45"], grid: [121, 192, 255, 0.03, 0.08], ang: 0, cell: 32, accent: ["#79c0ff", "#4493f8", "#cae8ff", "#0d419d"], music: "move", prog: [0, 2, 5, 7] },
    show: { base: [17, 14, 8], pal: ["#3d2a00", "#33240a", "#2e2006", "#40300a"], grid: [227, 179, 65, 0.03, 0.075], ang: -30, cell: 44, accent: ["#e3b341", "#d29922", "#f8e3a1", "#7d4e00"], music: "show", prog: [0, 3] },
    build: { base: [15, 11, 24], pal: ["#3c1e70", "#2e1660", "#251049", "#341a66"], grid: [210, 168, 255, 0.03, 0.08], ang: 30, cell: 28, accent: ["#d2a8ff", "#ab7df8", "#ecdcff", "#5a32a3"], music: "build", prog: [0, 2, 4, 5, 7] },
    finale: { base: [9, 14, 12], pal: ["#0a3d1f", "#0a2e1a", "#06331a", "#0b3a24"], grid: [140, 242, 166, 0.03, 0.075], ang: -15, cell: 40, accent: ["#5fed83", "#0fbf3e", "#bfffd1", "#08872b"], music: "finale", prog: [0] },
  };

  // ---------- bands ----------
  // group -> [header title, subtitle, pinned header id]; groups without an entry (intro, finale) get no header slide.
  const BANDS = {
    features: ["Features", "Color, motion, sound and a few moments to play", "features"],
    build: ["Build with the skill", "Prompts, slides, voices, themes, sound and publishing", "build-with-the-skill"],
    move: ["Navigate", "Bands, steps, columns, search and the map", "navigate"],
    show: ["Present", "Kiosk, captions, voice and pointing tools", "present"],
  };
  // name -> { title, summary, bands?, slides? }; open with #<id>&tour=<name>
  const TOURS = {
    quick: { title: "Five-minute tour", summary: "Keys, kiosk and the skill in five stops", slides: ["title", "bands-lines-and-columns", "kiosk-captions-and-voice", "prompt-the-skill", "make-it-yours"] },
  };

  // ---------- start ----------
  const TYPE = {
    sans: '"Mona Sans", -apple-system, "Segoe UI", sans-serif',
    mono: '"Monaspace Neon", ui-monospace, Menlo, monospace',
    width: 100,
    faces: [
      { family: "Mona Sans", src: 'url("fonts/MonaSansVF.woff2") format("woff2")', weight: "200 900", stretch: "100% 125%", display: "block" },
      { family: "Monaspace Neon", src: 'url("fonts/MonaspaceNeonVF.woff") format("woff")', weight: "200 800", display: "block" },
    ],
  };
  // Data-only looks: T / Shift+T cycle them, ?skin=<name> picks one. Design new ones with the cracktro-theme skill.
  const SKINS = {
    night: { title: "Night", summary: "deep canvas, drifting glows and a grid" },
    projector: {
      title: "Projector",
      summary: "quiet dots and still glows for washed-out rooms",
      dark: { pattern: "dots", glow: 0.5, drift: 0, cell: 36 },
      tokens: { "--ui-accent": "#79c0ff" },
      type: { weight: 500 },
      sound: { wave: "sine", echo: 0.4 },
    },
    retro: {
      title: "Retro",
      summary: "scanlines, monospace titles and a square-wave chiptune",
      dark: { pattern: "lines", ang: 0, cell: 16, glow: 0.8 },
      type: { display: "var(--mono)" },
      sound: { wave: "square", volume: 0.6, echo: 1.3 },
    },
  };
  window.CracktroDeck.create({
    width: W,
    height: H,
    css,
    slides,
    themes: THEME,
    bands: BANDS,
    tours: TOURS,
    last: "finale",
    sound,
    type: TYPE,
    skins: SKINS,
    // Optional integrations: a docs build may define these (captions.js, voice/index.js loaded before deck.js).
    captions: window.CracktroCaptions,
    voice: window.CracktroVoice,
  });
})();
