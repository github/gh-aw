// GitHub Agentic Workflows — a zero-dependency, all-JavaScript slide deck.
// Open index.html directly in a browser. Keys: ⌘/Alt+← → slides, ← → Space/Backspace in-slide steps, Home/End, F fullscreen, N notes.
(() => {
  const W = 1920,
    H = 1080;
  const DOCS_URL = "https://github.github.com/gh-aw/introduction/overview/";

  // ---------- styles ----------
  // Fonts live in TYPE (see the start section): CSS uses var(--sans), var(--display) and var(--mono), canvas text font(role).
  const css = `
  /* --- title --- */
  .title-wrap { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 36px; }
  .title { margin: 0; text-align: center; font-size: 210px; line-height: .9; letter-spacing: -.01em; }
  .title .line { display: block; white-space: nowrap; }
  /* Hero: GitHub brand "AI green" (brand.github.com Green 1–5) */
  .title .l-grad .ch { background-image: linear-gradient(90deg, #0fbf3e, #5fed83, #bfffd1, #8cf2a6, #0fbf3e); filter: drop-shadow(0 0 28px #5fed8355); }
  .title .l-out .ch { -webkit-text-stroke-color: #5fed83; }

  .marquee { position: absolute; left: 0; right: 0; bottom: 70px; overflow: hidden; white-space: nowrap;
    mask-image: linear-gradient(90deg, transparent, #000 15%, #000 85%, transparent); }
  .marquee .track { display: inline-block; font: 500 30px/1 var(--sans); letter-spacing: .24em; text-transform: uppercase;
    color: #ffffff60; animation: scroll 90s linear infinite; font-stretch: 100%; }
  .marquee .track b { color: #3fb950; font-weight: 400; margin: 0 .8em; }
  @keyframes scroll { to { transform: translateX(-50%); } }

  /* --- slide headings --- */
  .slide-head { position: absolute; left: 110px; top: 80px; }
  .slide-head h2 .line { display: inline; }
  .slide-head h2 { margin: 18px 0 0; font-size: 120px; line-height: .9; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .legend { position: absolute; right: 110px; top: 110px; display: flex; flex-direction: column; gap: 14px; align-items: flex-end; }
  .legend span { font: 600 24px/1 var(--mono); display: flex; align-items: center; gap: 12px; color: #ffffffd0; }
  .legend i { width: 18px; height: 18px; border-radius: 50%; display: inline-block; box-shadow: 0 0 18px currentColor; }
  /* --- overview --- */
  .ga-bg { position: absolute; inset: 0; overflow: hidden; display: flex; flex-direction: column; justify-content: center; gap: 0; opacity: .5; }
  .ga-bg div { white-space: nowrap; font-size: 260px; line-height: .95; font-variation-settings: "wght" 700, "wdth" var(--wdth);
    color: transparent; -webkit-text-stroke: 2px #ffffff26; animation: scroll 30s linear infinite; }
  .ga-bg div:nth-child(2) { animation-direction: reverse; animation-duration: 36s; -webkit-text-stroke-color: #2ea04355; }
  .ga-copy { position: absolute; left: 110px; top: 0; bottom: 0; width: 640px; display: flex; flex-direction: column; justify-content: center; gap: 26px; }
  .ga-copy h2 { margin: 0; font-size: 96px; line-height: .92; white-space: nowrap; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .ga-copy h2 { --lg: #5fed83; }
  .badge { position: relative; align-self: flex-start; font: 500 22px/1 var(--sans); color: #3fb950; background: #2ea04326;
    border: 1px solid #2ea04366; padding: 10px 18px; border-radius: 2em; }
  /* the pulse cross-fades two static glows by opacity instead of re-blurring box-shadow every frame */
  .badge::before, .badge::after { content: ""; position: absolute; inset: -1px; border-radius: inherit; pointer-events: none; }
  .badge::before { box-shadow: 0 0 30px #2ea04333; } .badge::after { box-shadow: 0 0 50px #2ea04355; opacity: 0; }
  .active .badge { animation: rise .7s both .1s; }
  .active .badge::before { animation: glow-fade 2.4s ease-in-out infinite 1s; } .active .badge::after { animation: glow-pulse 2.4s ease-in-out infinite 1s; }
  @keyframes glow-fade { 50% { opacity: 0; } } @keyframes glow-pulse { 50% { opacity: 1; } }
  .shot-wrap { position: absolute; right: 90px; top: 150px; width: 1080px; height: 780px; }
  .shot { position: absolute; inset: 0; border-radius: 12px; overflow: hidden; background: #0d1117; border: 1px solid #3d444d;
    box-shadow: 0 60px 140px -20px #000, 0 0 0 1px #000, 0 0 120px -30px #3fb95055; }
  .active .shot { animation: shot-in 1.4s cubic-bezier(.2,.9,.2,1) both .35s, float 7s ease-in-out infinite 1.8s; }
  @keyframes shot-in { from { opacity: 0; transform: translateY(120px); } }
  @keyframes float { 0%, 100% { transform: translateY(0); } 50% { transform: translateY(-8px); } }
  .shot .bar { height: 48px; display: flex; align-items: center; gap: 10px; padding: 0 20px; background: #151b23; border-bottom: 1px solid #3d444d; }
  .shot .bar i { width: 14px; height: 14px; border-radius: 50%; }
  .shot .bar .url { margin-left: 18px; flex: 1; font: 500 17px/32px var(--mono); color: #9198a1; background: #0d1117;
    border-radius: 6px; padding: 0 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .ga-svg { display: block; width: 100%; height: calc(100% - 48px); font-family: var(--sans); }
  .ga-svg text { fill: #e6edf3; }
  .ga-svg .ga-mono { font-family: var(--mono); white-space: pre; }
  .ga-svg .ga-hdot { fill: #6e7681; transition: fill .3s; }
  .ga-svg.ga-running .ga-hdot { fill: #d29922; animation: ga-blink 1s ease-in-out infinite; }
  .ga-svg.ga-done .ga-hdot { fill: #2ea043; }
  @keyframes ga-blink { 50% { opacity: .35; } }
  .ga-svg .ga-note { opacity: 0; transition: opacity .6s; }
  .ga-svg.ga-aw .ga-note { opacity: 1; }
  .ga-flip .ga-head { animation: ga-flip 1.6s ease-in-out; transform-box: fill-box; transform-origin: center; }
  @keyframes ga-flip { 50% { transform: scaleY(0); } }
  .ga-card .box { fill: #151b23; stroke: #3d444d; stroke-width: 2; transition: stroke .3s, fill .3s; }
  .ga-card.run .box { stroke: #d29922; }
  .ga-card.ok .box { stroke: #2ea043; }
  .ga-card.ag .box { fill: #1d1730; stroke: #8957e5; }
  .ga-card.ag.run .box { stroke: #ab7df8; }
  /* the running agent card's glow: blurred once in an overlay masked to its outside, pulsed by opacity */
  .ga-glow { position: absolute; left: 0; top: 48px; width: 100%; height: calc(100% - 48px); pointer-events: none; opacity: 0; }
  .ga-glow rect { fill: #1d1730; filter: drop-shadow(0 0 22px #a371f755); }
  .ga-glow.run { animation: glow-pulse 1.2s ease-in-out infinite; }
  .ga-card .ga-tag { fill: #ab7df8; opacity: 0; transition: opacity .4s; }
  .ga-card.ag .ga-tag { opacity: 1; }
  .ga-card .ring { fill: none; stroke: #6e7681; stroke-width: 3; transform-box: fill-box; transform-origin: center; }
  .ga-card.run .ring { stroke: #d29922; stroke-dasharray: 46 23; animation: ga-spin 1s linear infinite; }
  .ga-card.ag.run .ring { stroke: #ab7df8; }
  .ga-card.ok .ring { fill: #238636; stroke: #238636; }
  .ga-card .chk { opacity: 0; }
  .ga-card.ok .chk { opacity: 1; }
  @keyframes ga-spin { to { transform: rotate(360deg); } }
  .ga-edge { stroke: #3d444d; stroke-width: 3; transition: stroke .3s; }
  .ga-edge.on { stroke: #2ea043; stroke-dasharray: 10 8; animation: ga-dash .6s linear infinite; }
  .ga-aw .ga-edge.on { stroke: #ab7df8; }
  @keyframes ga-dash { to { stroke-dashoffset: -18; } }
  .shot .glare { position: absolute; inset: 0; pointer-events: none;
    background: linear-gradient(115deg, transparent 30%, #ffffff14 45%, transparent 60%); background-size: 300% 100%;
    animation: glare 5s ease-in-out infinite; }
  @keyframes glare { from { background-position: 100% 0; } to { background-position: -100% 0; } }
  /* --- GitHub Actions basics: ci.yml beside its run (trigger → jobs on runners → ordered steps → checks); → steps through the five parts --- */
  .gha-head { position: absolute; left: 110px; right: 110px; top: 64px; }
  .gha-head .kicker { font: 600 18px/1 var(--mono); letter-spacing: .14em; color: #3fb950; text-transform: uppercase; }
  .gha-head h2 { margin: 18px 0 0; font-size: 88px; line-height: 1; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .gha-head h2 { --lg: #5fed83; }
  .gha-sub { position: absolute; left: 110px; top: 204px; margin: 0; font: 500 28px/1.3 var(--sans); color: #c9d1d9; }
  .gha-example { position: absolute; right: 110px; top: 214px; font: 500 16px/1 var(--mono); letter-spacing: .08em; color: #9198a1; }
  .gha-code { position: absolute; left: 110px; top: 268px; width: 780px; height: 552px; box-sizing: border-box; border: 1px solid #3d444d; border-radius: 16px; background: #010409f0; overflow: hidden; }
  .gha-tab { display: flex; align-items: center; gap: 12px; height: 50px; padding: 0 22px; border-bottom: 1px solid #3d444d; background: #151b23; font: 500 17px/1 var(--mono); color: #9198a1; }
  .gha-tab b { color: #f0f6fc; font-weight: 600; }
  .gha-lines { padding: 14px 0; font: 500 19px/29px var(--mono); color: #d1d7e0; }
  .gha-ln { position: relative; display: flex; padding: 0 22px 0 0; border-left: 3px solid transparent; white-space: pre; transition: background .35s, border-color .35s, opacity .35s; }
  .gha-ln i { flex: 0 0 52px; padding-right: 18px; box-sizing: border-box; text-align: right; font-style: normal; color: #6e7681; }
  .gha-ln .k { color: #7ee787; }
  .gha-ln .p { color: #9198a1; }
  .gha-ln em { position: absolute; right: 18px; font: 600 14px/29px var(--mono); font-style: normal; letter-spacing: .1em; color: #3fb950; text-transform: uppercase; }
  .gha-dia { position: absolute; left: 950px; right: 110px; top: 268px; height: 552px; display: flex; flex-direction: column; align-items: stretch; }
  .gha-box { position: relative; box-sizing: border-box; border: 1px solid #3d444d; border-radius: 14px; background: #0d1117e8; transition: border-color .35s, background .35s, opacity .35s; }
  .gha-n { display: block; font: 600 14px/1 var(--mono); letter-spacing: .1em; color: #3fb950; text-transform: uppercase; }
  .gha-trig { display: flex; align-items: center; gap: 22px; height: 66px; padding: 0 22px; }
  .gha-trig b { font: 600 22px/1 var(--mono); color: #f0f6fc; }
  .gha-trig span:last-child { margin-left: auto; font: 500 18px/1 var(--sans); color: #9198a1; }
  .gha-arrow { flex: 0 0 34px; display: flex; align-items: center; justify-content: center; color: #3fb950; font: 600 24px/1 var(--mono); }
  .gha-run { padding: 18px 20px 14px; }
  .gha-run > .gha-n b { color: #f0f6fc; font-weight: 600; }
  .gha-jobs { display: flex; gap: 18px; margin-top: 16px; }
  .gha-job { flex: 1 1 0; min-width: 0; padding: 16px 18px 18px; }
  .gha-job h3 { margin: 12px 0 6px; font: 700 30px/1 var(--mono); color: #f0f6fc; }
  .gha-runner { font: 500 15px/1.3 var(--mono); color: #9198a1; }
  .gha-steps { position: relative; list-style: none; margin: 14px 0 0; padding: 0; border-radius: 10px; transition: background .35s, opacity .35s; }
  .gha-steps::before { content: ""; position: absolute; left: 13px; top: 18px; bottom: 18px; width: 2px; background: #3d444d; }
  .gha-steps li { position: relative; display: flex; align-items: center; gap: 14px; height: 40px; font: 500 17px/1 var(--mono); color: #d1d7e0; white-space: nowrap; }
  .gha-steps li span { flex: 0 0 28px; height: 28px; border-radius: 50%; border: 2px solid #3fb950; box-sizing: border-box; background: #0d1117; display: flex; align-items: center; justify-content: center; font-size: 13px; color: #3fb950; }
  .gha-par { margin-top: 12px; text-align: center; font: 500 16px/1 var(--mono); color: #9198a1; }
  .gha-res { display: flex; align-items: center; gap: 16px; height: 74px; padding: 0 22px; }
  .gha-chk { padding: 8px 12px; border: 1px solid #2ea04399; border-radius: 999px; font: 500 17px/1 var(--mono); color: #f0f6fc; white-space: nowrap; }
  .gha-res > span:last-child { margin-left: auto; font: 500 17px/1.2 var(--sans); color: #9198a1; }
  .gha-foot { position: absolute; left: 110px; right: 110px; top: 846px; height: 60px; box-sizing: border-box; display: flex; align-items: center; gap: 28px; padding: 0 28px; border: 1px solid #2ea04366; border-radius: 14px; background: #0f2a1880; }
  .gha-foot b { flex: 0 0 auto; font: 600 16px/1 var(--mono); letter-spacing: .08em; color: #3fb950; text-transform: uppercase; }
  .gha-foot span { font: 500 22px/1.2 var(--sans); color: #e6edf3; }
  .gha-foot code { font: 500 19px/1 var(--mono); color: #7ee787; }
  .gha :is(.gha-jh, .gha-par, .gha-arrow, .gha-n) { transition: opacity .35s; }
  .gha.focus :is(.gha-ln, .gha-trig, .gha-res, .gha-arrow, .gha-run > .gha-n, .gha-par, .gha-jh, .gha-steps) { opacity: .35; }
  .gha.focus :is(.gha-ln.hl, .gha-trig.hl, .gha-res.hl, .gha-run.hl :is(.gha-n, .gha-par, .gha-jh, .gha-steps), .gha-job.hl .gha-jh, .gha-steps.hl) { opacity: 1; }
  .gha.focus .gha-ln.hl { border-left-color: #3fb950; background: #2ea04326; }
  .gha.focus .gha-box.hl { border-color: #3fb950; background: #0f2a18e8; }
  .gha.focus .gha-steps.hl { background: #2ea04320; }
  /* --- Continuous AI (GitHub Next): definition, lineage, eight examples, shared traits --- */
  .cai-head { position: absolute; left: 110px; top: 70px; }
  .cai-head h2 { margin: 18px 0 0; font-size: 120px; line-height: .9; white-space: nowrap; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .cai-head h2 { --lg: #5fed83; }
  .cai-def { position: absolute; left: 110px; top: 262px; width: 1070px; }
  .cai-def p { margin: 0; font: 600 38px/1.2 var(--sans); color: #f0f6fc; }
  .cai-def b { color: #3fb950; font-weight: 700; }
  .active .cai-def { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .25s; }
  .cai-line { position: absolute; right: 110px; top: 96px; width: 620px; display: flex; align-items: center; gap: 14px; }
  .cai-step { flex: 0 0 auto; padding: 16px 20px; border-radius: 14px; border: 1px solid #3d444d; background: #151b23e6; text-align: center; }
  .cai-step b { display: block; font: 700 34px/1 var(--sans); color: #e6edf3; }
  .cai-step span { display: block; margin-top: 8px; font: 500 17px/1 var(--mono); letter-spacing: .08em; text-transform: uppercase; color: #9198a1; }
  .cai-step.now { flex: 1; border-color: #2ea043; background: #0f2a18e6; box-shadow: 0 0 40px #2ea04344; }
  .cai-step.now b { color: #3fb950; white-space: nowrap; font-size: 30px; }
  .cai-arr { color: #6e7681; font: 700 30px/1 var(--mono); }
  .cai-years { position: absolute; right: 110px; top: 196px; width: 620px; text-align: right; font: 500 20px/1.3 var(--mono); color: #9198a1; }
  .active .cai-line .cai-step, .active .cai-line .cai-arr { animation: rise .7s cubic-bezier(.2,.9,.2,1) both calc(.3s + var(--i) * .14s); }
  .active .cai-years { animation: rise .7s cubic-bezier(.2,.9,.2,1) both 1.1s; }
  .cai-grid { position: absolute; left: 110px; right: 110px; top: 384px; display: grid; grid-template-columns: repeat(4, 1fr); gap: 22px; }
  .cai-card { position: relative; height: 196px; box-sizing: border-box; padding: 108px 28px 0; border-radius: 16px; border: 1px solid #3d444d; background: #0d1117e6;
    transition: border-color .4s, box-shadow .4s, transform .4s; }
  .active .cai-card { animation: rise .7s cubic-bezier(.2,.9,.2,1) both calc(.5s + var(--i) * .08s); }
  .cai-card svg { position: absolute; left: 28px; top: 28px; width: 60px; height: 60px; fill: var(--c); }
  .cai-card b { display: block; font: 700 34px/1.05 var(--sans); color: #f0f6fc; white-space: nowrap; }
  .cai-card code { position: absolute; right: 24px; top: 30px; font: 500 16px/1 var(--mono); color: #6e7681; transition: color .4s; }
  .cai-card.hot { border-color: var(--c); box-shadow: 0 0 0 1px var(--c), 0 0 46px -6px color-mix(in srgb, var(--c) 33%, transparent); transform: translateY(-6px); }
  .cai-card.hot code { color: var(--c); }
  .cai-traits { position: absolute; left: 110px; right: 110px; top: 850px; display: flex; align-items: center; gap: 12px; flex-wrap: nowrap; }
  .cai-traits > span { margin-right: 8px; font: 600 17px/1 var(--mono); letter-spacing: .16em; text-transform: uppercase; color: #9198a1; white-space: nowrap; }
  .cai-traits em { font: 600 21px/1 var(--sans); font-style: normal; color: #e6edf3; padding: 11px 16px; border-radius: 2em; border: 1px solid #2ea04366; background: #2ea0431f; white-space: nowrap; }
  .active .cai-traits em { animation: rise .6s cubic-bezier(.2,.9,.2,1) both calc(1.2s + var(--i) * .07s); }
  .cai-foot { position: absolute; left: 110px; right: 110px; top: 930px; display: flex; gap: 22px; }
  .cai-foot div { position: relative; padding: 16px 26px 16px 74px; border-radius: 14px; border: 1px solid #3d444d; background: #151b23e6; font: 600 26px/1.2 var(--sans); color: #f0f6fc; white-space: nowrap; }
  .cai-foot svg { position: absolute; left: 22px; top: 50%; margin-top: -19px; width: 38px; height: 38px; fill: #3fb950; }
  .active .cai-foot div { animation: rise .7s cubic-bezier(.2,.9,.2,1) both calc(1.6s + var(--i) * .15s); }

  /* --- central agentic ops --- */
  .cc .slide-head h2 { font-size: 64px; line-height: 1; max-width: 1400px; }
  .cao-steps { position: absolute; left: 114px; top: 330px; width: 560px; display: flex; flex-direction: column; gap: 34px; }
  .cao-step { display: grid; grid-template-columns: 64px 1fr; column-gap: 18px; opacity: .35; transition: opacity .4s; }
  .cao-step.on, .cao-step.done { opacity: 1; }
  .cao-step i { grid-row: span 2; align-self: start; width: 46px; height: 46px; border-radius: 50%; border: 2px solid #3d444d; display: grid; place-items: center; font: 600 18px/1 var(--mono); color: #9198a1; font-style: normal; transition: all .4s; }
  .cao-step.on i { border-color: #56d4dd; color: #56d4dd; }
  .cao-step.done i, .cao-step.on:last-child i { border-color: #3fb950; background: #3fb950; color: #0d1117; }
  .cao-step b { font-size: 40px; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .cao-step.on:last-child b { color: #3fb950; }
  .cao-step span { font-size: 22px; color: #9198a1; line-height: 1.35; }
  .cao-canvas { position: absolute; left: 700px; top: 300px; width: 1180px; height: 690px; }
  .psd { --lg: #d2a8ff; }
  .psd-tag { position: absolute; left: 110px; top: 300px; font-size: 30px; color: #9198a1; }
  .psd-tag b { color: #f0f6fc; }
  .psd-task { position: absolute; left: 110px; top: 380px; width: 520px; padding: 26px 30px; box-sizing: border-box; background: #161b22e6; border: 1px solid #3d444d; border-radius: 18px; opacity: 0; }
  .active .psd-task { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .4s; }
  .psd-st { display: inline-flex; gap: 8px; align-items: center; font: 600 18px/1 var(--mono); color: #0d1117; background: #3fb950; padding: 7px 14px; border-radius: 999px; transition: background .4s; }
  .psd-st svg { width: 18px; height: 18px; }
  .psd-task.closed .psd-st { background: #ab7df8; }
  .psd-task h3 { margin: 16px 0 12px; font-size: 36px; line-height: 1.1; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .psd-lb { display: flex; gap: 8px; }
  .psd-lb span { font: 500 16px/1 var(--mono); padding: 6px 12px; border-radius: 999px; border: 1px solid #3d444d; color: #9198a1; }
  .psd-sq { margin-top: 20px; padding-top: 16px; border-top: 1px dashed #3d444d; }
  .psd-sq > i { display: block; font: 600 15px/1 var(--mono); letter-spacing: .14em; color: #9198a1; font-style: normal; margin-bottom: 8px; }
  .psd-sq > i b { color: #d2a8ff; }
  .psd-m { display: grid; grid-template-columns: 40px 1fr; column-gap: 14px; align-items: center; padding: 6px 0; opacity: .35; transition: opacity .4s; }
  .psd-m.on { opacity: 1; }
  .psd-m em { grid-row: span 2; width: 40px; height: 40px; border-radius: 50%; background: var(--c); display: grid; place-items: center; font: 800 20px/1 var(--sans); color: #0d1117; font-style: normal; }
  .psd-m b { font-size: 24px; line-height: 1.1; }
  .psd-m span { font-size: 18px; color: #9198a1; }
  .psd-arrow { position: absolute; left: 650px; top: 590px; width: 150px; text-align: center; font: 600 20px/1 var(--mono); color: #656c76; transition: color .4s; }
  .psd-arrow svg { display: block; width: 150px; height: 40px; margin: 6px 0; fill: none; stroke: currentColor; stroke-width: 3; stroke-linecap: round; stroke-linejoin: round; }
  .psd-arrow small { font-size: 16px; }
  .psd-arrow.on { color: #d2a8ff; }
  .psd-pkg { position: absolute; width: 60px; height: 60px; margin: -30px 0 0 -30px; border-radius: 14px; background: #d2a8ff; box-shadow: 0 0 30px #d2a8ff55; opacity: 0; display: grid; place-items: center; font: 800 13px/1 var(--mono); color: #0d1117; z-index: 2; }
  .psd-repo { position: absolute; left: 820px; top: 380px; width: 990px; height: 560px; background: #0d1117e6; border: 1px solid #3d444d; border-radius: 18px; overflow: hidden; opacity: 0; }
  .active .psd-repo { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .6s; }
  .psd-rh { display: flex; align-items: center; gap: 12px; padding: 18px 24px; border-bottom: 1px solid #3d444d; font: 600 20px/1 var(--mono); color: #f0f6fc; background: #161b22; }
  .psd-rh svg { width: 22px; height: 22px; fill: #9198a1; }
  .psd-rh span { margin-left: auto; color: #9198a1; font-size: 16px; transition: color .4s; }
  .psd-rh span.on { color: #d2a8ff; }
  .psd-files { position: absolute; left: 24px; top: 84px; width: 290px; font: 500 18px/1 var(--mono); }
  .psd-f { padding: 8px 10px; border-radius: 8px; color: #9198a1; white-space: nowrap; transition: opacity .4s, transform .4s, color .4s, background .4s; }
  .psd-f.sq { opacity: 0; transform: translateX(-12px); color: #d2a8ff; }
  .psd-f.sq.in { opacity: 1; transform: none; }
  .psd-f.hot { background: #ab7df822; }
  .psd-f.sq.gone { opacity: .25; text-decoration: line-through; }
  .psd-f.sq.kept { color: #3fb950; background: #3fb95018; }
  .psd-f.new { color: #4493f8; }
  .psd-ring { position: absolute; left: 320px; top: 84px; width: 340px; height: 450px; overflow: visible; }
  .psd-ln { stroke: #3d444d; stroke-width: 3; stroke-dasharray: 6 8; opacity: 0; transition: stroke .3s, opacity .4s; }
  .psd-ln.up { opacity: 1; }
  .psd-ln.on { stroke: var(--c); animation: psd-flow .6s linear infinite; }
  @keyframes psd-flow { to { stroke-dashoffset: -28; } }
  .psd-ag { opacity: 0; transition: opacity .5s; }
  .psd-ag.up, .psd-dev { opacity: 1; }
  .psd-ag.up.out { opacity: .12; }
  .psd-ag circle, .psd-dev circle { fill: #161b22; stroke: var(--c); stroke-width: 3; transition: fill .3s, filter .3s; }
  .psd-ag.on circle, .psd-dev.on circle { fill: color-mix(in srgb, var(--c) 30%, #161b22); filter: drop-shadow(0 0 14px color-mix(in srgb, var(--c) 33%, transparent)); }
  .psd-ring text { fill: #f0f6fc; font: 700 18px var(--sans); text-anchor: middle; }
  .psd-ring .psd-in { fill: var(--c); font-size: 28px; }
  .psd-todo { position: absolute; left: 680px; top: 84px; width: 290px; }
  .psd-todo > i { display: block; font: 600 15px/1 var(--mono); letter-spacing: .14em; color: #9198a1; font-style: normal; margin: 8px 0 6px; }
  .psd-t { display: grid; grid-template-columns: 30px 1fr; column-gap: 10px; padding: 8px 0; opacity: .4; transition: opacity .3s; }
  .psd-t s { grid-row: span 2; width: 24px; height: 24px; box-sizing: border-box; border-radius: 6px; border: 2px solid #3d444d; text-decoration: none; display: grid; place-items: center; font: 800 16px/1 var(--sans); color: #0d1117; margin-top: 2px; transition: all .3s; }
  .psd-t b { font-size: 21px; line-height: 1.15; font-variation-settings: "wght" 600, "wdth" var(--wdth); }
  .psd-t span { font: 500 15px/1.3 var(--mono); color: var(--c); }
  .psd-t.doing, .psd-t.done { opacity: 1; }
  .psd-t.doing s { border-color: var(--c); box-shadow: 0 0 12px color-mix(in srgb, var(--c) 33%, transparent); }
  .psd-t.done s { background: var(--c); border-color: var(--c); }
  .psd-t.done s::after { content: "✓"; }
  .psd-pr { position: absolute; right: 28px; bottom: 24px; white-space: nowrap; display: flex; gap: 10px; align-items: center; font: 600 18px/1 var(--mono); padding: 10px 16px; border-radius: 999px; border: 1px solid #3d444d; color: #9198a1; opacity: 0; transition: all .4s; }
  .psd-pr svg { width: 18px; height: 18px; fill: currentColor; }
  .psd-pr.draft { opacity: 1; }
  .psd-pr.merged { opacity: 1; background: #3fb950; border-color: #3fb950; color: #0d1117; box-shadow: 0 0 24px #3fb95055; }
  .fm-quote { position: absolute; left: 114px; top: 318px; width: 600px; font: 700 44px/1.1 var(--display); font-stretch: 100%; color: #f0f6fc; opacity: 0; }
  .fm-quote em { font-style: normal; color: #79c0ff; }
  .active .fm-quote { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .4s; }
  .hap-quote { top: 288px; width: auto; white-space: nowrap; }
  .hap-svg { position: absolute; left: 110px; top: 390px; width: 1700px; height: 625px; overflow: visible; font-family: var(--sans); }
  .hap-svg .fm-pill text { font-size: 20px; }
  .hap-m { opacity: .35; transition: opacity .5s; }
  .hap-m.on { opacity: 1; }
  .hap-mn { font: 800 42px var(--display); font-stretch: 100%; }
  .hap-mw { fill: #f0f6fc; font: 600 20px var(--sans); }
  .hap-mf { fill: #d1d7e0; font: 500 16px var(--mono); }
  .hap-mo { fill: #9198a1; font: 500 15px var(--mono); }
  .hap-lw { font-size: 14px; letter-spacing: .12em; fill: #6e7681; }
  .hap-cap { fill: #9198a1; font: 500 16px var(--mono); letter-spacing: .06em; text-anchor: middle; }
  .fm-lane-t.hap-lt { text-anchor: start; }
  .hap-r { opacity: 0; }
  .active .hap-r { animation: rise .8s cubic-bezier(.2,.9,.2,1) both; transform-box: fill-box; transform-origin: left center; }
  .hap-row { fill: #ffffff08; stroke: #ffffff12; }
  .hap-name { font: 700 34px var(--sans); font-stretch: 100%; }
  .hap-sub { fill: #9198a1; font: 500 20px var(--mono); }
  .hap-node { opacity: .4; transition: opacity .4s; }
  .hap-node.on { opacity: 1; }
  .hap-node.on rect { stroke: var(--c); fill: #161b22; filter: drop-shadow(0 0 16px #79c0ff55); }
  .hap-disc { fill: #0d1117; stroke: #9198a1; stroke-width: 2.5; }
  .hap-disc.h { stroke: #4493f8; stroke-width: 3; }
  .hap-node.on .hap-disc { stroke: var(--c); filter: drop-shadow(0 0 12px #79c0ff55); }
  .hap-node.on .hap-disc.h { stroke: #4493f8; filter: drop-shadow(0 0 16px #4493f855); }
  /* guide style (gd-): explainer examples under Turn Intent to Workflows (dark only; add body.light overrides if a guide slide moves to a light band); title block top-left, one board that loops a process, a mono caption */
  .gd-head { position: absolute; left: 110px; top: 100px; width: 1700px; }
  .gd-head h2 { margin: 18px 0 0; font-size: 72px; line-height: 1.04; font-variation-settings: "wght" 560, "wdth" var(--wdth); letter-spacing: -.02em; color: #f0f6fc; }
  .gd-head h2 em { font-style: normal; color: #4493f8; }
  .gd-head p { margin: 18px 0 0; max-width: 1560px; font: 400 30px/1.3 var(--sans); font-variation-settings: "wght" 420, "wdth" var(--wdth); color: #9198a1; }
  .gd-head p code, .gd-board code { font: 500 .9em var(--mono); color: #f0f6fc; }
  .gd-board { position: absolute; left: 110px; top: 340px; width: 1700px; height: 600px; border-radius: 28px; background: #161b22; overflow: hidden;
    box-shadow: 0 30px 120px #0008, 0 0 0 1px #ffffff14; font-family: var(--sans); font-variation-settings: "wdth" var(--wdth); color: #f0f6fc; }
  .gd-board > svg { position: absolute; inset: 0; width: 1700px; height: 600px; overflow: visible; pointer-events: none; }
  .gd-cap { position: absolute; left: 110px; top: 972px; font: 500 20px/1 var(--mono); letter-spacing: .06em; text-transform: uppercase; color: #9198a1; }
  .gd-lab { position: absolute; font: 500 19px/1 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: #9198a1; }
  .gd-box { position: absolute; border: 2px solid #30363d; border-radius: 16px; background: #0d1117; transition: border-color .25s, background .25s, color .25s; }
  .gd-box.on { border-color: #4493f8; background: #0d2a52; }
  .gd-wire { fill: none; stroke: #30363d; stroke-width: 3; transition: stroke .25s; }
  .gd-wire.on { stroke: #4493f8; stroke-width: 5; stroke-dasharray: 14 10; animation: gd-flow .6s linear infinite; }
  @keyframes gd-flow { to { stroke-dashoffset: -24; } }
  .gd-ok { color: #4493f8; } .gd-bad { color: #ffa657; }
  .slide.gd.active .gd-head > * { animation: cn-l .9s cubic-bezier(.2,.9,.25,1) both; }
  .slide.gd.active .gd-head > :nth-child(2) { animation-delay: .12s; } .slide.gd.active .gd-head > :nth-child(3) { animation-delay: .24s; }
  .slide.gd.active .gd-board { animation: cn-r .9s cubic-bezier(.2,.9,.25,1) both .1s; }
  .slide.gd.active .gd-cap { animation: cn-l .9s cubic-bezier(.2,.9,.25,1) both .36s; }
  .slide.gd.up-in, .slide.gd.down-in, .slide.gd.leaving { animation: none; }
  .slide.gd.fadeout { opacity: 1; }
  .slide.gd:is(.fadeout, .leaving) :is(.gd-head > *, .gd-cap) { animation: cn-lo .55s cubic-bezier(.6,0,.85,.3) both !important; }
  .slide.gd:is(.fadeout, .leaving) .gd-board { animation: cn-ro .55s cubic-bezier(.6,0,.85,.3) both !important; }
  /* guide: /agentic-workflows router */
  .gdr-ask { position: absolute; left: 50px; top: 146px; width: 520px; height: 238px; padding: 30px 32px; border: 2px solid #30363d; border-radius: 26px 26px 26px 6px;
    background: #0d1117; font-size: 36px; line-height: 1.28; font-variation-settings: "wght" 500, "wdth" var(--wdth); }
  .gdr-ask i { display: inline-block; width: 3px; height: 1em; margin-left: 3px; vertical-align: -.12em; background: #4493f8; animation: gdr-blink 1s steps(1) infinite; }
  @keyframes gdr-blink { 50% { opacity: 0; } }
  .gdr-hub { left: 660px; top: 168px; width: 340px; height: 194px; display: grid; place-content: center; text-align: center; gap: 12px; border-width: 3px; border-radius: 24px; }
  .gdr-hub b { font: 700 31px/1 var(--mono); color: #4493f8; }
  .gdr-hub span { font-size: 22px; color: #9198a1; }
  .gdr-steps { position: absolute; left: 660px; top: 396px; width: 360px; display: grid; gap: 10px; }
  .gdr-steps div { display: flex; align-items: center; gap: 14px; font: 500 21px/1 var(--mono); color: #9198a1; transition: color .25s; }
  .gdr-steps b { width: 30px; height: 30px; border-radius: 50%; display: grid; place-items: center; font-size: 17px; border: 2px solid currentColor; }
  .gdr-steps .on { color: #4493f8; } .gdr-steps .on b { background: #4493f8; color: #0d1117; border-color: #4493f8; }
  .gdr-route { left: 1080px; width: 580px; height: 64px; display: flex; align-items: center; justify-content: space-between; padding: 0 22px; border-radius: 14px; }
  .gdr-route b { font-size: 27px; font-variation-settings: "wght" 620, "wdth" var(--wdth); }
  .gdr-route code { font-size: 18px !important; color: #9198a1 !important; transition: color .25s; }
  .gdr-route.on code { color: #79c0ff !important; }
  /* guide: authoring loop */
  .gdl-node { width: 236px; height: 76px; display: grid; place-content: center; text-align: center; gap: 6px; font-size: 24px; font-variation-settings: "wght" 600, "wdth" var(--wdth); }
  .gdl-node span { font: 500 16px/1 var(--mono); color: #9198a1; letter-spacing: .04em; }
  .gdl-mid { position: absolute; left: 230px; top: 248px; width: 260px; text-align: center; }
  .gdl-mid b { display: block; font: 700 64px/1 var(--mono); color: #f0f6fc; }
  .gdl-mid span { display: block; margin-top: 10px; font: 500 19px/1.2 var(--mono); letter-spacing: .08em; text-transform: uppercase; color: #9198a1; }
  .gdl-mid.ok b { font-size: 46px; color: #4493f8; }
  .gdl-dot { fill: #4493f8; }
  .gdl-spin { transform-origin: 360px 290px; transition: transform .6s cubic-bezier(.4,0,.2,1); }
  .gdl-file { position: absolute; left: 760px; top: 26px; width: 910px; height: 548px; border-radius: 18px; background: #0d1117; border: 2px solid #30363d; overflow: hidden; }
  .gdl-tab { height: 48px; padding: 0 22px; display: flex; align-items: center; gap: 14px; border-bottom: 2px solid #30363d; font: 500 19px/1 var(--mono); color: #9198a1; }
  .gdl-tab b { color: #f0f6fc; font-weight: 600; }
  .gdl-src { padding: 12px 0 0; font: 500 23px/30px var(--mono); }
  .gdl-src div { position: relative; height: 30px; padding-left: 74px; white-space: pre; color: #e6edf3; transition: background .25s; }
  .gdl-src div::before { content: attr(data-n); position: absolute; left: 0; width: 50px; text-align: right; color: #656c76; }
  .gdl-src .k { color: #ff7b72; } .gdl-src .v { color: #a5d6ff; } .gdl-src .d { color: #656c76; }
  .gdl-src div.bad { background: #3d1d0066; box-shadow: inset 4px 0 #ffa657; } .gdl-src div.bad::after { content: "✗"; position: absolute; right: 22px; color: #ffa657; }
  .gdl-src div.fix { background: #0d2a52; box-shadow: inset 4px 0 #4493f8; } .gdl-src div.fix::after { content: "fixed"; position: absolute; right: 22px; font-size: 17px; color: #4493f8; }
  .gdl-src div.hid { visibility: hidden; }
  .gdl-term { position: absolute; left: 0; right: 0; bottom: 0; height: 158px; padding: 16px 22px; border-top: 2px solid #30363d; background: #010409; font: 500 19px/1.4 var(--mono); color: #9198a1; }
  .gdl-term p { margin: 0; } .gdl-term p + p { margin-top: 6px; color: #e6edf3; white-space: normal; }
  .gdl-term .gd-bad, .gdl-term .gd-ok { font-weight: 700; }
  /* 13 lines you write. 2,428 you don't. (wfe-): AW factory editor slide; the live editor is the hero, with proportional length bars, job chips and a terminal; code surfaces stay dark in light mode */
  .slide-head h2.wfe-h { font-size: 76px; }
  .wfe-ed { position: absolute; left: 110px; top: 262px; width: 900px; height: 710px; border-radius: 20px; background: #0d1117; border: 2px solid #30363d; overflow: hidden; color: #e6edf3;
    box-shadow: 0 30px 120px #0008; transition: border-color .25s, box-shadow .25s; }
  .wfe-ed:focus-within { border-color: #bc8cff; box-shadow: 0 0 0 4px #bc8cff44, 0 30px 120px #0008; }
  .wfe-bar { height: 62px; padding: 0 12px 0 22px; display: flex; align-items: center; gap: 10px; border-bottom: 2px solid #30363d; font: 500 19px/1 var(--mono); color: #9198a1; }
  .wfe-bar b { color: #f0f6fc; font-weight: 600; }
  .wfe-bar .sp { flex: 1; }
  .wfe-btn { height: 40px; padding: 0 14px; border: 2px solid #30363d; border-radius: 10px; background: #161b22; color: #e6edf3; font: 600 17px/1 var(--mono); }
  .wfe-btn[aria-pressed="true"] { border-color: #bc8cff; background: #2b1d4a; color: #f0f6fc; }
  .wfe-btn:hover, .wfe-btn:focus-visible { border-color: #bc8cff; outline: none; }
  .wfe-run { border-color: #a371f7; background: #3c1e70; color: #f0f6fc; }
  .wfe-run:hover, .wfe-run:focus-visible { background: #8957e5; }
  .wfe-run[disabled] { opacity: .6; }
  .wfe-code { position: absolute; left: 0; right: 0; top: 64px; bottom: 46px; overflow: hidden; }
  .wfe-gut { position: absolute; left: 0; top: 0; width: 56px; padding-top: 16px; font: 500 26px/36px var(--mono); color: #656c76; text-align: right; }
  .wfe-gut span { display: block; height: 36px; } .wfe-gut span.bad { color: #ffa657; }
  .wfe-hl, .wfe-ta { position: absolute; left: 76px; top: 0; right: 0; bottom: 0; margin: 0; padding: 16px 22px 16px 0; border: 0; font: 500 26px/36px var(--mono); white-space: pre; overflow: auto; tab-size: 2; }
  .wfe-hl { color: #e6edf3; pointer-events: none; overflow: hidden; }
  .wfe-hl div { height: 36px; padding-left: 8px; }
  .wfe-hl .k { color: #ff7b72; } .wfe-hl .v { color: #a5d6ff; } .wfe-hl .d { color: #656c76; }
  .wfe-hl div.bad { background: #3d1d0066; box-shadow: inset 4px 0 #ffa657; }
  .wfe-ta { padding-left: 8px; color: transparent; background: transparent; caret-color: #f0f6fc; resize: none; outline: none; }
  .wfe-ta::selection { background: #bc8cff55; }
  .wfe-st { position: absolute; left: 0; right: 0; bottom: 0; height: 46px; padding: 0 22px; display: flex; align-items: center; gap: 12px; border-top: 2px solid #30363d; background: #010409;
    font: 500 17px/1 var(--mono); color: #9198a1; }
  .wfe-st i { width: 10px; height: 10px; border-radius: 50%; background: #656c76; flex: none; }
  .wfe-st.ld i { background: #d29922; } .wfe-st.ok i { background: #3fb950; } .wfe-st.bad i { background: #ffa657; }
  .wfe-st .sp { margin-left: auto; color: #656c76; }
  .wfe-out { position: absolute; left: 1070px; top: 262px; width: 740px; height: 710px; color: light-dark(#1f2328, #f0f6fc); }
  .wfe-lab { display: block; font: 500 19px/1 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: light-dark(#59636e, #9198a1); }
  .wfe-big { display: block; margin-top: 14px; font: 700 112px/1 var(--mono); transition: color .25s; }
  .wfe-big.ok { color: light-dark(#8250df, #d2a8ff); } .wfe-big.bad { color: light-dark(#bc4c00, #ffa657); }
  .wfe-sub { margin: 12px 0 0; font: 500 23px/1.3 var(--mono); color: light-dark(#59636e, #9198a1); }
  .wfe-bars { position: absolute; left: 0; top: 262px; width: 740px; }
  .wfe-row + .wfe-row { margin-top: 22px; }
  .wfe-rl { display: flex; justify-content: space-between; gap: 16px; font: 500 18px/1 var(--mono); color: light-dark(#59636e, #9198a1); }
  .wfe-rl b { color: light-dark(#1f2328, #f0f6fc); font-weight: 600; }
  .wfe-trk { margin-top: 10px; height: 30px; border-radius: 6px; background: light-dark(#eaeef2, #161b22); }
  .wfe-trk.dash { background: none; outline: 2px dashed light-dark(#afb8c1, #3d444d); outline-offset: -2px; }
  .wfe-fill { height: 100%; width: 0; border-radius: 6px; background: linear-gradient(90deg, #8957e5, #bc8cff); transition: width 1.1s cubic-bezier(.2,.9,.25,1), opacity .4s; }
  .wfe-fill.src { background: light-dark(#1f2328, #f0f6fc); }
  .wfe-fill.ghost { opacity: .22; }
  .wfe-jobs { position: absolute; left: 0; top: 432px; width: 740px; display: flex; flex-wrap: nowrap; gap: 8px; overflow: hidden; min-height: 33px; }
  .wfe-jobs span { padding: 7px 9px; border: 2px solid light-dark(#d0d7de, #30363d); border-radius: 10px; background: light-dark(#ffffff, #0d1117); font: 500 15px/1 var(--mono);
    color: light-dark(#1f2328, #e6edf3); white-space: nowrap; transition: opacity .25s, border-color .25s; }
  .wfe-jobs.on span { border-color: #a371f7; } .wfe-jobs.dim span { opacity: .3; }
  .wfe-term { position: absolute; left: 0; right: 0; bottom: 0; height: 200px; padding: 16px 22px; border-radius: 18px; border: 2px solid #30363d; background: #010409; font: 500 19px/1.4 var(--mono);
    color: #9198a1; overflow: hidden; }
  .wfe-term p { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; } .wfe-term p + p { margin-top: 6px; color: #e6edf3; }
  .wfe-term .ok { color: #3fb950; font-weight: 700; } .wfe-term .bad { color: #ffa657; font-weight: 700; }
  .dhm-cap.wfe-cap { left: 110px; }
  @media (prefers-reduced-motion: reduce) { .wfe-fill { transition: none; } }
  /* guide: persona optimization */
  .gdp-chip { left: 40px; width: 360px; height: 46px; display: flex; align-items: center; gap: 12px; padding: 0 16px; border-radius: 23px; font-size: 22px; font-variation-settings: "wght" 540, "wdth" var(--wdth); }
  .gdp-chip svg { width: 22px; height: 22px; fill: #9198a1; flex: none; } .gdp-chip.on svg { fill: #4493f8; }
  .gdp-step { left: 460px; width: 600px; height: 88px; display: grid; grid-template-columns: 52px 1fr; align-items: center; column-gap: 16px; padding: 0 20px; }
  .gdp-step > b { grid-row: span 2; width: 46px; height: 46px; border-radius: 50%; display: grid; place-items: center; font: 700 22px/1 var(--mono); border: 2px solid #9198a1; color: #9198a1; transition: all .25s; }
  .gdp-step.on > b { background: #4493f8; border-color: #4493f8; color: #0d1117; }
  .gdp-step strong { font-size: 26px; font-variation-settings: "wght" 640, "wdth" var(--wdth); align-self: end; }
  .gdp-step span { font-size: 20px; line-height: 1.2; color: #9198a1; align-self: start; margin-top: 4px; }
  .gdp-kpi { left: 1110px; width: 270px; height: 150px; padding: 18px 22px; }
  .gdp-kpi b { display: block; font: 700 62px/1 var(--mono); color: #4493f8; }
  .gdp-kpi span { display: block; margin-top: 12px; font-size: 21px; line-height: 1.2; color: #9198a1; }
  .gdp-bar { position: absolute; left: 1110px; top: 444px; width: 556px; height: 40px; border-radius: 10px; overflow: hidden; background: repeating-linear-gradient(135deg, #30363d 0 10px, #21262d 10px 20px); }
  .gdp-bar i { position: absolute; left: 0; top: 0; bottom: 0; width: 47%; background: #4493f8; transform-origin: left; }
  .active .gdp-bar i { animation: gdp-fill 1.2s cubic-bezier(.3,.9,.3,1) both 1s; }
  @keyframes gdp-fill { from { transform: scaleX(0); } }
  .gdp-bl { position: absolute; top: 498px; font: 500 18px/1.3 var(--mono); color: #9198a1; }
  /* guide: workflow evolution (go-fan lineage) */
  .gde-cell { left: 40px; top: 60px; width: 380px; height: 142px; display: flex; align-items: center; gap: 16px; padding: 0 18px; }
  .gde-cell svg { width: 86px; height: 86px; flex: none; }
  .gde-cell q { font-size: 21px; line-height: 1.25; font-style: italic; color: #e6edf3; }
  .gde-gen { left: 40px; top: 262px; width: 380px; height: 304px; padding: 12px 0; font: 500 20px/34px var(--mono); }
  .gde-gen div { position: relative; height: 34px; padding-left: 18px; white-space: pre; color: #e6edf3; transition: background .25s; }
  .gde-gen .k { color: #ff7b72; } .gde-gen .v { color: #a5d6ff; }
  .gde-gen div.mut { background: #0d2a52; box-shadow: inset 4px 0 #4493f8; } .gde-gen div.mut .v { color: #79c0ff; }
  .gde-gen div.now { animation: gde-flash .7s ease-out; }
  @keyframes gde-flash { from { background: #4493f8; } }
  .gde-row { left: 470px; width: 760px; height: 54px; display: grid; grid-template-columns: 104px 172px 1fr; align-items: center; padding: 0 18px; border-radius: 12px; opacity: .32; transition: opacity .25s, border-color .25s, background .25s; }
  .gde-row.done, .gde-row.on { opacity: 1; }
  .gde-row time { font: 500 18px/1 var(--mono); color: #9198a1; }
  .gde-row b { font: 700 16px/1 var(--mono); letter-spacing: .08em; color: #9198a1; transition: color .25s; }
  .gde-row.on b, .gde-row.done b { color: #4493f8; }
  .gde-row span { font-size: 22px; font-variation-settings: "wght" 520, "wdth" var(--wdth); white-space: nowrap; }
  .gde-node { width: 170px; height: 62px; display: grid; place-content: center; text-align: center; gap: 4px; font-size: 23px; font-variation-settings: "wght" 620, "wdth" var(--wdth); }
  .gde-node span { font: 500 14px/1 var(--mono); letter-spacing: .06em; color: #9198a1; }
  .gde-mid { position: absolute; left: 1385px; top: 160px; width: 160px; text-align: center; }
  .gde-mid b { display: block; font: 700 50px/1 var(--mono); color: #f0f6fc; }
  .gde-mid span { display: block; margin-top: 8px; font: 500 15px/1 var(--mono); letter-spacing: .08em; text-transform: uppercase; color: #9198a1; }
  .gde-mid.ok b { color: #4493f8; }
  .gde-spin { transform-origin: 1465px 230px; transition: transform .6s cubic-bezier(.4,0,.2,1); }
  .gde-fit { left: 1276px; top: 414px; width: 384px; height: 152px; padding: 14px 18px; font: 500 18px/30px var(--mono); color: #9198a1; }
  .gde-fit b { color: #f0f6fc; font-weight: 600; }
  .fm-svg { position: absolute; left: 760px; top: 330px; width: 1100px; height: 640px; overflow: visible; font-family: var(--sans); }
  .fm-cap { position: absolute; left: 762px; top: 272px; font: 500 30px/1 var(--sans); color: #9198a1; }
  .fm-cap b { font-weight: 700; font-stretch: 100%; }
  .fm-cap.swap { animation: rise .7s cubic-bezier(.2,.9,.2,1) both; }
  .mra-svg { left: 60px; top: 290px; width: 1800px; height: 566px; }
  .mra .mra-svg { top: 272px; }
  .mra-svg .fm-pill text { font-size: 26px; }
  .drm-svg { position: absolute; left: 60px; top: 300px; width: 1800px; height: 566px; overflow: visible; font-family: var(--sans); }
  .drm-lane { font: 600 20px/1 var(--mono); letter-spacing: .2em; fill: #9198a1; text-anchor: middle; }
  .drm-r { opacity: .14; transition: opacity .5s; }
  .drm-r.on { opacity: 1; }
  .drm-r text { font-size: 23px; fill: #e6edf3; }
  .drm-w { fill: none; stroke: #a371f7; stroke-width: 2.5; stroke-dasharray: 1; stroke-dashoffset: 1; opacity: .8; transition: stroke-dashoffset .7s ease-out; }
  .drm-w.g { stroke: #3fb950; }
  .drm-w.on { stroke-dashoffset: 0; }
  .drm-core { fill: #161b22; stroke: #a371f7; stroke-width: 3; transition: filter .6s; }
  .drm-hot .drm-core { filter: drop-shadow(0 0 28px #a371f755); }
  .drm-z { font: 700 26px/1 var(--mono); fill: #d2a8ff; opacity: 0; }
  .drm-hot .drm-z { animation: drm-z 2.4s ease-out infinite; }
  .drm-hot .drm-z.b { animation-delay: .8s; }
  .drm-hot .drm-z.c { animation-delay: 1.6s; }
  @keyframes drm-z { 0% { opacity: 0; transform: translate(0, 0); } 30% { opacity: 1; } 100% { opacity: 0; transform: translate(26px, -60px); } }
  .drm-star { fill: #d2a8ff; animation: drm-tw 2.6s ease-in-out infinite; }
  @keyframes drm-tw { 0%, 100% { opacity: .15; } 50% { opacity: .9; } }
  .drm-cap { font-size: 22px; fill: #c9d1d9; text-anchor: middle; }
  .drm-t { opacity: 0; transform: translateY(12px); transition: opacity .4s, transform .4s; }
  .drm-t.on { opacity: 1; transform: none; }
  .drm-t rect { fill: #24173f; stroke: #a371f7; stroke-width: 2; }
  .drm-t text { font: 500 19px/1 var(--mono); fill: #d2a8ff; text-anchor: middle; }
  .drm-c { opacity: .25; transition: opacity .5s; }
  .drm-c rect { fill: #0d1117; stroke: #30363d; stroke-width: 2; transition: stroke .5s, filter .5s; }
  .drm-c.on { opacity: 1; }
  .drm-c.on rect { stroke: #3fb950; filter: drop-shadow(0 0 14px rgba(63,185,80,.45)); }
  .drm-c .ttl { font-size: 26px; font-weight: 600; fill: #f0f6fc; }
  .drm-c .sub { font: 500 17px/1 var(--mono); fill: #9198a1; }
  .drm-loop { fill: none; stroke: #4493f8; stroke-width: 2.5; stroke-dasharray: 8 8; opacity: .2; transition: opacity .6s; }
  .drm-loop.on { opacity: .9; animation: drm-dash 1.2s linear infinite; }
  @keyframes drm-dash { to { stroke-dashoffset: -32; } }
  .drm-lt { font-size: 22px; fill: #79c0ff; text-anchor: middle; opacity: .3; transition: opacity .6s; }
  .drm-lt.on { opacity: 1; }
  .drm-ex { position: absolute; left: 150px; right: 150px; top: 900px; display: flex; gap: 22px; align-items: center; font: 500 22px/1 var(--mono); color: #9198a1; }
  .drm-ex b { font: 600 24px/1 var(--sans); color: #f0f6fc; padding: 12px 20px; border: 1px solid #30363d; border-radius: 999px; background: #161b22; }
  .drm .ct-src { top: 990px; }
  .pnt-flow { position: absolute; left: 110px; right: 110px; top: 292px; display: flex; gap: 14px; align-items: center; font: 500 20px/1 var(--mono); color: #6e7681; }
  .pnt-flow span { padding: 10px 16px; border: 1px solid #30363d; border-radius: 999px; transition: color .4s, border-color .4s, background .4s; }
  .pnt-flow i { font-style: normal; color: #30363d; }
  .pnt-flow .cr-evb { margin-left: -6px; }
  .pnt-flow span.on { color: #f0f6fc; border-color: #a371f7; background: #24173f; }
  .pnt-flow span.ok.on { border-color: #3fb950; background: #12261e; }
  .pnt-diff { position: absolute; left: 110px; top: 352px; width: 860px; height: 456px; background: #0d1117; border: 1px solid #30363d; border-radius: 16px; overflow: hidden; font: 500 18px/26px var(--mono); }
  .pnt-fh { display: flex; justify-content: space-between; padding: 12px 20px; border-bottom: 1px solid #30363d; background: #161b22; color: #9198a1; }
  .pnt-fh b { color: #3fb950; font-weight: 600; }
  .pnt-body { position: relative; padding-top: 8px; }
  .pnt-l { height: 26px; max-height: 26px; padding: 0 20px 0 16px; border-left: 4px solid transparent; white-space: pre; color: #e6edf3; background: rgba(46,160,67,.10); overflow: hidden; transition: max-height .5s, opacity .5s, background .4s, border-color .4s, color .4s; }
  .pnt-l .s { color: #3fb950; }
  .pnt-l.hot { background: rgba(248,81,73,.16); border-left-color: #f85149; color: #ffa198; }
  .pnt-l.cut { max-height: 0; opacity: 0; }
  .pnt-l.fix { max-height: 0; opacity: 0; }
  .pnt-l.fix.on { max-height: 26px; opacity: 1; background: rgba(46,160,67,.24); }
  .pnt-scan { position: absolute; left: 0; right: 0; top: 0; height: 3px; background: #d2a8ff; box-shadow: 0 0 18px #a371f7; opacity: 0; }
  .pnt-scan.go { opacity: 1; top: 392px; transition: top 2s linear; }
  .pnt-scan.end { opacity: 0; top: 392px; transition: opacity .4s; }
  .pnt-cm { position: absolute; left: 1010px; width: 800px; padding: 13px 22px; background: #161b22; border: 1px solid #a371f7; border-radius: 14px; opacity: 0; transform: translateX(24px); transition: opacity .45s, transform .45s, border-color .5s; }
  .pnt-cm.on { opacity: 1; transform: none; }
  .pnt-cm.dim { opacity: .35; border-color: #30363d; }
  .pnt-who { display: flex; align-items: center; gap: 12px; font: 500 18px/1 var(--mono); color: #d2a8ff; }
  .pnt-who svg { width: 30px; height: 30px; padding: 5px; border-radius: 50%; background: #8957e5; }
  .pnt-who em { margin-left: auto; font-style: normal; font-weight: 600; color: #3fb950; }
  .pnt-who .n { color: #f0f6fc; }
  .pnt-cm p { margin: 8px 0 0; font-size: 22px; line-height: 1.3; color: #e6edf3; }
  .pnt-cm code { font: 500 19px var(--mono); color: #79c0ff; }
  .pnt-v { position: absolute; left: 1010px; top: 724px; width: 800px; padding: 16px 22px; border-radius: 14px; border: 1px solid #30363d; background: #0d1117; font: 600 24px/1.2 var(--mono); color: #9198a1; opacity: 0; transition: opacity .45s, border-color .45s, color .45s, background .45s; }
  .pnt-v.on { opacity: 1; color: #f0f6fc; border-color: #a371f7; }
  .pnt-v.ok { opacity: 1; color: #3fb950; border-color: #3fb950; background: #12261e; }
  .rw { position: absolute; display: flex; align-items: center; gap: 12px; padding: 11px 18px; border-radius: 999px; border: 1px solid #3d444d; background: #0d1117e6; font: 600 21px/1 var(--mono); color: #f0f6fc; white-space: nowrap; opacity: 0; }
  .active .rw { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .rw svg { width: 24px; height: 24px; fill: #9198a1; flex: none; }
  .rw i { display: flex; align-items: center; gap: 7px; margin-left: 6px; padding-left: 14px; border-left: 1px solid #3d444d; font-style: normal; }
  .rw i svg { width: 22px; height: 22px; fill: #e3b341; }
  .rw b { font-weight: 700; color: #e3b341; }
  .pnt-rw { right: 110px; top: 118px; }
  .ix-rw { right: 110px; top: 150px; }
  .pnt-m { width: 1420px; gap: 30px; } .pnt-m .dhm-k { gap: 26px; }
  .pnt-m .dhm-tl .y { fill: #a371f7; } .pnt-m .dhm-tl .s { fill: #d2a8ff; } .pnt-m .dhm-tl .d { fill: #ff7b72; } .pnt-m .dhm-tl .b { fill: #79c0ff; } .pnt-m .dhm-tl .x { fill: #6e7681; }
  .pnt-m .dhm-tl .v { fill: #f0f6fc; font: 600 14px var(--mono); text-anchor: middle; }
  .pnt-m .dhm-tl .lg { fill: #9198a1; font: 500 14px var(--mono); }
  .rpa-svg { left: 150px; top: 300px; width: 1620px; height: 648px; }
  .rf-wrap { position: absolute; left: 150px; top: 300px; width: 1620px; height: 648px; }
  .rf-wrap > .rf-svg, .rf-wrap > canvas { position: absolute; left: 0; top: 0; width: 100%; height: 100%; overflow: hidden; transition: opacity .6s; }
  .rf-wrap > .rf-off { opacity: 0; pointer-events: none; }
  .rf-screen { position: fixed; inset: 0; pointer-events: none; animation: rf-dark .6s ease-out; }
  @keyframes rf-dark { from { opacity: 0; } }
  @media (prefers-reduced-motion: reduce) { .rf-screen { animation: none; } }
  .rf-screen > .rf-wrap { position: absolute; }
  .rf-bg { fill: #0d1117; fill-opacity: 1; stroke: #ffffff1f; stroke-width: 1.5; }
  .rf-svg .fm-task { opacity: 1; }
  .rf-n, .rf-lbl, .rf-svg .rf-e { transition: opacity .6s; }
  .rf-svg .rf-e { stroke-width: 2.2; opacity: .75; }
  .rf-svg .rf-e.p { stroke: #3fb950; } .rf-svg .rf-e.b { stroke: #4493f8; }
  .rf-svg .rf-e.n { stroke: #d2a8ff; stroke-dasharray: 9 7; opacity: .9; }
  .rf-lbl { fill: #9198a1; font: 500 18px var(--sans); text-anchor: middle; paint-order: stroke; stroke: #0d1117; stroke-width: 6px; stroke-linejoin: round; }
  .rf-lbl.new { fill: #f0f6fc; font-weight: 700; }
  .rf-lbl.gate { fill: #d29922; font-weight: 700; }
  .rf-nl { fill: #d2a8ff; font: 600 16px var(--sans); text-anchor: middle; }
  .rf-runs { opacity: 0; transition: opacity .6s; } .rf-svg.rf-run-on .rf-runs { opacity: 1; }
  .rf-run { fill: #161b22; stroke: #30363d; stroke-width: 1.5; transition: fill .25s, stroke .25s; } .rf-run.on { fill: #238636; stroke: #7ee787; }
  .rf-rl { fill: #9198a1; font: 600 15px var(--mono); letter-spacing: .14em; text-anchor: end; }
  .rf-tok { fill: #7ee787; }
  .rf-wrap { --rf-bg: #0d1117; --rf-card: #161b22; --rf-line: #ffffff26; --rf-ink: #9198a1; --rf-person: #4493f8; --rf-work: #8b949e; --rf-gate: #d29922; --rf-b: #4493f8; --rf-p: #3fb950; --rf-n: #d2a8ff; --rf-tok: #7ee787; }
  .rf-cap { position: absolute; left: 26px; top: 16px; margin: 0; color: #f0f6fc; font: 700 calc(28px * var(--k, 1))/1.2 var(--sans); pointer-events: none; }
  .rf-hud { position: absolute; left: 26px; right: 26px; bottom: 12px; display: flex; align-items: center; gap: 18px; pointer-events: none; color: #9198a1; font: 500 calc(16px * var(--k, 1)) var(--mono); white-space: nowrap; }
  .rf-hud b { color: #e3b341; font-weight: 700; letter-spacing: .2em; }
  .rpa-evb { position: absolute; left: 500px; top: 708px; z-index: 5; }
  .rpa-code { opacity: .6; transition: opacity .4s; } .rpa-code.on { opacity: 1; }
  .rpa-code .card { fill: #0d1117e8; stroke: #3d444d; stroke-width: 2; transition: stroke .4s; }
  .rpa-code.on .card { stroke: #ab7df8; filter: drop-shadow(0 0 10px #8957e566); }
  .rpa-file { fill: #9198a1; font: 500 14px var(--mono); }
  .rpa-row { opacity: .45; transition: opacity .3s; } .rpa-row.seen { opacity: 1; }
  .rpa-dup, .rpa-link, .rpa-badge { opacity: 0; transition: opacity .4s; }
  .rpa-dup { fill: #d2992226; stroke: #d29922; stroke-width: 2; }
  .rpa-link { fill: none; stroke: #d29922; stroke-width: 2.5; stroke-dasharray: 5 4; } .rpa-link.dot { fill: #d29922; stroke: none; }
  .rpa-badge { fill: #d29922; font: 600 17px var(--mono); }
  .rpa-dup.on, .rpa-link.on, .rpa-badge.on { opacity: 1; }
  .rpa-scan { opacity: 0; } .rpa-scan line { stroke: #c297ff; stroke-width: 3; filter: drop-shadow(0 0 8px #ab7df8); }
  .fm-wire.day { stroke-dasharray: 10 8; }
  .rpa-day text { fill: #ab7df8; font: 600 19px var(--mono); letter-spacing: .12em; }
  .du-card { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; }
  .du-t { fill: #9198a1; font: 600 14px var(--mono); letter-spacing: .1em; }
  .du-n { fill: #f0f6fc; font: 800 38px var(--sans); text-anchor: middle; }
  .du-n.p { fill: #c297ff; } .du-n.g { fill: #3fb950; } .du-n.b { fill: #79c0ff; }
  .du-l { fill: #9198a1; font: 500 14px var(--mono); text-anchor: middle; }
  .du-b { transform-box: fill-box; transform-origin: bottom; transform: scaleY(0); }
  .active .du-b { animation: du-grow .6s cubic-bezier(.3,1.3,.4,1) forwards; animation-delay: calc(.6s + var(--i) * 60ms); }
  .du-b.f { fill: #ab7df8; } .du-b.m { fill: #3fb950; }
  .du-ax { fill: #6e7681; font: 500 13px var(--mono); }
  .du-y2, .du-y1, #eD, #eD + .mra-l, #nIssue, #e1, #e1 + .mra-l, #e2, #e2 + .mra-l, #e4, #e4 + .mra-l { transition: opacity .5s; }
  .du-y2, #eD, #eD + .mra-l { opacity: 0; }
  .now .du-y2 { opacity: 1; } .now .du-y1 { opacity: 0; }
  .now #eD, .now #eD + .mra-l { opacity: .55; } .now #eD.hot, .now #eD.hot + .mra-l { opacity: 1; }
  .now #nIssue, .now #e1, .now #e1 + .mra-l, .now #e2, .now #e2 + .mra-l, .now #e4, .now #e4 + .mra-l { opacity: .12; }
  .du-u rect { fill: #4493f8; stroke: #79c0ff; stroke-width: 2; }
  .du-u text { fill: #0d1117; font: 800 16px var(--sans); text-anchor: middle; }
  .du-u.c rect { fill: none; stroke: #ffa657; } .du-u.c text { fill: #ffa657; }
  .du-u.o rect { fill: none; stroke: #6e7681; stroke-dasharray: 4 3; } .du-u.o text { fill: #9198a1; }
  .du-u { transform-box: fill-box; transform-origin: center; transform: scale(0); }
  .active .now .du-u { animation: du-pop .4s cubic-bezier(.3,1.4,.4,1) forwards; animation-delay: calc(.3s + var(--i) * 70ms); }
  @keyframes du-pop { to { transform: scale(1); } }
  @keyframes du-grow { to { transform: scaleY(1); } }
  .fm-wire.classic { stroke: #9198a1; stroke-dasharray: 6 8; opacity: .4; }
  .mra-l.classic { fill: #9198a1; font: 500 19px var(--mono); opacity: .8; }
  .ct-svg { left: 150px; top: 282px; width: 1620px; height: 572px; }
  .ct-evb { position: absolute; z-index: 5; }
  .ct-evb-run { left: 195px; top: 492px; }
  .ct-evb-data { left: 195px; top: 566px; }
  .ct-svg .fm-pill.g rect { stroke: #3fb950; filter: drop-shadow(0 0 10px #23863666); }
  .ct-svg .fm-wire.g { stroke: #3fb950; stroke-dasharray: 10 8; } .ct-svg .mra-l.g { fill: #3fb950; }
  .ct-svg .fm-task.on .fm-pill.g rect { stroke: #3fb950; filter: drop-shadow(0 0 18px #3fb950); }
  .ct-round { fill: #ab7df8; font: 600 19px var(--mono); letter-spacing: .12em; }
  .ct-svg .fm-wire.o { stroke: #d29922; } .ct-svg .fm-wire.r { stroke: #f85149; stroke-dasharray: 4 6; } .ct-svg .mra-l.r { fill: #ff7b72; }
  .ct-prem { fill: #9198a108; stroke: #9198a1; stroke-width: 2; stroke-dasharray: 12 8; opacity: .8; }
  .ct-prem-t { fill: #9198a1; font: 600 16px var(--mono); letter-spacing: .08em; }
  .ct-lock path { stroke: #9198a1; } .ct-lock rect { fill: #9198a1; }
  .ct-run .ct-x { fill: none; stroke: #f85149; stroke-width: 5; stroke-linecap: round; }
  .ct-run.on rect { stroke: #f85149; filter: drop-shadow(0 0 14px #f8514955); }
  .ct-data { opacity: .45; transition: opacity .4s; }
  .ct-data.on { opacity: 1; }
  .ct-data-b { fill: #0d1117; stroke: #9198a1; stroke-width: 2; }
  .ct-data.on .ct-data-b { filter: drop-shadow(0 0 14px #9198a155); }
  .ct-data-t { fill: #9198a1; font: 700 15px var(--mono); letter-spacing: .14em; }
  .ct-data-l { fill: #9198a1; font: 500 17px var(--mono); }
  .ct-bar { fill: #3d444d; }
  .ct-data.on .ct-bar { animation: ct-scan .9s ease-in-out infinite alternate; }
  @keyframes ct-scan { from { fill: #3d444d; } to { fill: #d29922; } }
  .ct-stats { position: absolute; left: 150px; right: 150px; top: 878px; display: grid; grid-template-columns: repeat(4, 1fr); gap: 28px; }
  .ct-stat { padding: 20px 28px 22px; border-radius: 18px; background: #0d1117d9; border: 2px solid #3d444d; }
  .active .ct-stat { animation: rise .9s cubic-bezier(.2,.9,.2,1) both; }
  .active .ct-stat:nth-child(2) { animation-delay: .15s; } .active .ct-stat:nth-child(3) { animation-delay: .3s; } .active .ct-stat:nth-child(4) { animation-delay: .45s; }
  .ct-num { font: 800 64px/1 var(--display); font-variant-numeric: tabular-nums; background: linear-gradient(90deg, var(--a), var(--b)); -webkit-background-clip: text; background-clip: text; color: transparent; }
  .ct-lab { margin-top: 10px; font: 500 22px/1.2 var(--sans); color: #9198a1; }
  .ct-src { position: absolute; right: 150px; top: 846px; font: 500 16px var(--mono); color: #6e7681; letter-spacing: .06em; }
  .awp { position: absolute; left: 110px; right: 110px; top: 30px; font: 500 17px/1.3 var(--mono); color: #6e7681; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .awp button { all: unset; cursor: pointer; color: #a371f7; font-weight: 600; margin-right: .6em; border-bottom: 1px dashed #a371f780; }
  .awp button:hover, .awp button:focus-visible { color: #d2a8ff; border-bottom-color: #d2a8ff; }
  .active .awp { animation: rise .8s cubic-bezier(.2,.9,.2,1) both 1.2s; }
  .gf-svg { left: 150px; top: 282px; width: 1620px; height: 540px; }
  .gf-svg .fm-wire.g { stroke: #3fb950; stroke-dasharray: 10 8; } .gf-svg .mra-l.g { fill: #3fb950; }
  .gf-card { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; }
  .gf-card-t { fill: #9198a1; font: 600 17px var(--mono); letter-spacing: .1em; }
  .gf-row text { fill: #9198a1; font: 500 21px var(--mono); transition: fill .3s; }
  .gf-row rect { fill: transparent; stroke: transparent; stroke-width: 2; transition: all .3s; }
  .gf-row.pick text { fill: #f0f6fc; }
  .gf-row.pick rect { fill: #3fb95014; stroke: #3fb950; filter: drop-shadow(0 0 10px #3fb95066); }
  .gf-cap { fill: #9198a1; font: 500 16px var(--mono); letter-spacing: .06em; text-anchor: middle; }
  .gf-chip rect { fill: #0d1117; stroke: #9198a1; stroke-width: 2; }
  .gf-chip text { fill: #f0f6fc; font: 600 20px var(--sans); }
  .gf-chip.on rect { stroke: var(--c); filter: drop-shadow(0 0 12px var(--c)); }
  .gf-ship { opacity: 0; transition: opacity .5s; }
  .gf-ship.on { opacity: 1; }
  .gf-ship-m { fill: #ab7df8; font: 600 19px var(--mono); letter-spacing: .06em; }
  .gf-ship-t { fill: #f0f6fc; font: 600 26px var(--sans); }
  .gf-add { fill: #3fb950; } .gf-del { fill: #f85149; }
  /* --- Polish loop (pol-): Terminal Stylist (tst) and Delight (dlt); blue accent, orange only for the picked "before" line, −/+ diff markers as the non-colour cue --- */
  .tst, .dlt { --lg: #79c0ff; }
  .pol-svg { left: 150px; top: 282px; width: 1620px; height: 540px; }
  .tst-evb { position: absolute; z-index: 5; } .tst-evb.card { left: 593px; top: 365px; } .tst-evb.look { left: 708px; top: 500px; } .tst-evb.plan { left: 699px; top: 687px; }
  .pol-svg .fm-wire.g { stroke: #9198a1; stroke-dasharray: 10 8; } .pol-svg .mra-l.g { fill: #9198a1; }
  .pol-card { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; }
  .pol-card-t { fill: #9198a1; font: 600 17px var(--mono); letter-spacing: .1em; }
  .pol-row rect { fill: transparent; stroke: transparent; stroke-width: 2; transition: all .3s; }
  .pol-row text { font: 500 19px var(--mono); white-space: pre; }
  .pol-was { fill: #9198a1; transition: fill .3s; }
  .pol-now { fill: #79c0ff; opacity: .4; transition: opacity .5s; }
  .pol-dot { fill: #3d444d; }
  .dlt-svg { position: absolute; left: 60px; top: 282px; width: 1800px; height: 530px; overflow: visible; font-family: var(--sans); }
  .dlt-gen { opacity: .18; transition: opacity .6s; } .dlt-gen.on { opacity: .55; } .dlt-gen.cur { opacity: 1; }
  .dlt-card { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; transition: all .4s; }
  .dlt-gen.cur .dlt-card { stroke: #4493f8; filter: drop-shadow(0 0 12px #1f6feb55); }
  .dlt-tag { fill: #79c0ff; font: 600 17px var(--mono); letter-spacing: .1em; }
  .dlt-ico circle { fill: none; stroke: #9198a1; stroke-width: 3; } .dlt-ico circle + circle { fill: #9198a1; }
  .dlt-title { fill: #f0f6fc; font: 600 23px var(--sans); }
  .dlt-lab rect { fill: #4493f826; stroke: #4493f8; } .dlt-lab.ck rect { fill: #db6d2826; stroke: #db6d28; }
  .dlt-lab text { fill: #f0f6fc; font: 500 15px var(--mono); text-anchor: middle; }
  .dlt-hr { stroke: #3d444d; stroke-width: 2; }
  .dlt-body { fill: #e6edf3; font: 500 18px var(--mono); white-space: pre; } .dlt-body.ft { fill: #9198a1; }
  .dlt-tray { fill: #161b22; stroke: #30363d; stroke-width: 1.5; }
  .dlt-scope { fill: #9198a1; font: 500 15px var(--mono); }
  .dlt-out { fill: #f0f6fc; font: 600 20px var(--mono); }
  .dlt-ck path { fill: none; stroke: #6e7681; stroke-width: 2.5; stroke-linejoin: round; transition: transform .5s cubic-bezier(.3,1.6,.5,1), fill .4s, stroke .4s; }
  .dlt-ck .dlt-slp { fill: #f0f6fc; opacity: 0; transition: opacity .4s .15s; }
  .dlt-ck .dlt-ring { fill: none; stroke: #f0f6fc; stroke-width: 2; opacity: 0; transition: opacity .3s; }
  .dlt-ck[data-ck] { cursor: pointer; }
  .done .dlt-ck.m path { fill: #4493f8; stroke: #79c0ff; } .done .dlt-ck.m .dlt-slp { opacity: 1; }
  .done .dlt-ck.m .dlt-l { transform: translate(-4px, 2px) rotate(-12deg); } .done .dlt-ck.m .dlt-r { transform: translate(4px, 2px) rotate(12deg) scale(-1, 1); }
  .done .dlt-ck.x path { stroke: #db6d28; stroke-dasharray: 5 4; }
  .done .dlt-ck.o path { stroke: #9198a1; }
  .dlt-ck.sel .dlt-ring { opacity: 1; }
  .dlt-step { opacity: 0; transition: opacity .6s; } .dlt-step.on { opacity: 1; }
  .dlt-step path { stroke: #79c0ff; stroke-width: 3; fill: none; }
  .dlt-step text { fill: #79c0ff; font: 600 17px var(--mono); text-anchor: middle; }
  .dlt-step .dlt-gap text { fill: #9198a1; font: 500 15px var(--mono); } .dlt-step .dlt-gap text.big { fill: #f0f6fc; font: 700 34px var(--sans); }
  .dlt-slip { opacity: 0; transform: translateY(14px) rotate(-1.2deg); transform-box: fill-box; transform-origin: center; transition: opacity .4s, transform .5s cubic-bezier(.3,1.4,.5,1); pointer-events: none; }
  .dlt-slip.on { opacity: 1; transform: rotate(-1.2deg); }
  .dlt-slip rect { fill: #f0f6fc; filter: drop-shadow(0 6px 16px #01040999); }
  .dlt-sk { fill: #59636e; font: 600 15px var(--mono); letter-spacing: .08em; }
  .dlt-st { fill: #0d1117; font: 600 23px var(--sans); }
  .dlt-sm { fill: #1f2328; font: 500 16px var(--mono); }
  .dlt-key { position: absolute; right: 120px; top: 120px; display: grid; gap: 6px; font: 500 18px var(--mono); color: #c9d1d9; }
  .dlt-kh { color: #79c0ff; font-weight: 600; letter-spacing: .04em; margin-bottom: 4px; }
  .dlt-kr { display: flex; align-items: center; gap: 12px; } .dlt-kr svg { overflow: visible; }
  .tst .pol-now { fill: #e6edf3; }
  .pol-t-ok { fill: #3fb950; font-weight: 700; font-size: 24px; } .pol-t-wn { fill: #e3b341; font-weight: 700; font-size: 24px; } .pol-t-li { fill: #ab7df8; } .pol-t-hd { fill: #f0f6fc; font-weight: 800; text-decoration: underline; }
  .pol-row.pick rect { fill: #db6d2814; stroke: #db6d28; filter: drop-shadow(0 0 10px #db6d2855); }
  .pol-row.pick .pol-was { fill: #ffa657; }
  .pol-row.fix rect { fill: #4493f814; stroke: #4493f8; }
  .pol-row.fix .pol-was { fill: #6e7681; text-decoration: line-through; }
  .pol-row.fix .pol-now { opacity: 1; }
  .pol-chip rect { fill: #0d1117; stroke: #9198a1; stroke-width: 2; }
  .pol-chip text { fill: #f0f6fc; font: 600 20px var(--sans); }
  .pol-cap { fill: #9198a1; font: 500 16px var(--mono); letter-spacing: .06em; text-anchor: middle; }
  .pol-ship { opacity: 0; transition: opacity .5s; } .pol-ship.on { opacity: 1; }
  .pol-ship-m { fill: #9198a1; font: 600 19px var(--mono); letter-spacing: .06em; }
  .pol-ship-t { fill: #f0f6fc; font: 600 24px var(--sans); }
  .pol-add { fill: #79c0ff; } .pol-del { fill: #ffa657; }
  /* --- Continuous Web Accessibility (a11y-): measured docs-site fixes, blue accent, orange only for regressions --- */
  .a11y { --lg: #79c0ff; }
  .a11y .slide-head h2 { font-size: 96px; }
  .a11y .slide-head { top: 70px; }
  .a11y-t { display: flex; justify-content: space-between; align-items: center; gap: 16px; font: 600 17px/1 var(--mono); letter-spacing: .1em; color: #9198a1; }
  .a11y-ill { color: #9198a1; border: 1px dashed #6e7681; border-radius: 6px; padding: 5px 8px; }
  .a11y-loop { position: absolute; left: 110px; top: 250px; width: 530px; }
  .a11y-loop ol { list-style: none; margin: 14px 0 0; padding: 0; display: grid; gap: 8px; }
  .a11y-step { display: grid; grid-template-columns: 40px 1fr auto; gap: 14px; align-items: center; padding: 7px 14px; border-radius: 12px;
    border: 1px solid #3d444d; background: #0d1117cc; opacity: .38; transition: opacity .4s, border-color .4s, box-shadow .4s; }
  .a11y-step.on { opacity: 1; }
  .a11y-step.hot { border-color: #4493f8; box-shadow: 0 0 28px -6px #4493f855; }
  .a11y-n { width: 38px; height: 38px; border-radius: 10px; display: grid; place-items: center; font: 700 20px var(--mono); color: #79c0ff; border: 1px solid #4493f8; }
  .a11y-step b { display: block; font: 700 22px/1.15 var(--sans); color: #f0f6fc; }
  .a11y-step div > span { display: block; font: 400 17px/1.3 var(--sans); color: #d1d7e0; }
  .a11y-tiers { position: absolute; left: 110px; top: 728px; width: 530px; display: grid; gap: 8px; transition: opacity .4s; }
  .a11y-tier { padding: 7px 14px; border-radius: 10px; border: 1px solid #3d444d; background: #0d1117cc; transition: border-color .4s; }
  .a11y-tier b { display: block; font: 600 15px/1.2 var(--mono); letter-spacing: .08em; color: #79c0ff; }
  .a11y-tier.no b { color: #ffa657; }
  .a11y-tier span { font: 400 16px/1.3 var(--sans); color: #d1d7e0; }
  .a11y.la .a11y-tier { border-color: #4493f8; } .a11y.la .a11y-tier.no { border-color: #db6d28; }
  .a11y-tl { position: absolute; left: 690px; top: 250px; width: 1120px; }
  .a11y-key { display: flex; align-items: center; gap: 8px; letter-spacing: .04em; color: #9198a1; }
  .a11y-key .k { width: 16px; height: 16px; border-radius: 50%; background: #4493f8; display: inline-block; }
  .a11y-key .k.re { background: #0d1117; border: 3px dashed #ffa657; margin-left: 12px; }
  .a11y-lanes { margin-top: 12px; display: grid; gap: 4px; }
  .a11y-lane, .a11y-axis, .a11y-cumrow { display: grid; grid-template-columns: 330px 1fr 56px; gap: 18px; align-items: center; }
  .a11y-lane { height: 50px; border-bottom: 1px solid #262c36; }
  .a11y-cat b { display: block; font: 700 22px/1.1 var(--sans); color: #f0f6fc; }
  .a11y-cat span { font: 500 15px/1.3 var(--mono); color: #9198a1; }
  .a11y-cat i { font-style: normal; color: #79c0ff; border: 1px solid #4493f8; border-radius: 5px; padding: 1px 6px; margin-left: 4px; }
  .a11y-cnt { font: 700 32px/1 var(--mono); color: #79c0ff; text-align: right; opacity: 0; transition: opacity .4s; }
  .a11y.tl .a11y-cnt { opacity: 1; }
  .a11y-track { position: relative; height: 100%; background: repeating-linear-gradient(90deg, #262c36 0 1px, transparent 1px calc(100% / 12)); }
  .a11y-dot { position: absolute; top: 50%; width: 24px; height: 24px; margin: -12px 0 0 -12px; padding: 0; border-radius: 50%; border: 0;
    background: #4493f8; cursor: pointer; opacity: 0; transform: scale(.2); transition: opacity .35s calc(var(--i) * 45ms), transform .35s calc(var(--i) * 45ms), box-shadow .3s; }
  .a11y.tl .a11y-dot { opacity: 1; transform: none; }
  .a11y-dot.re { background: #0d1117; border: 4px dashed #ffa657; }
  .a11y.re .a11y-dot.re { box-shadow: 0 0 0 6px #db6d2855; transform: scale(1.25); }
  .a11y.re .a11y-dot:not(.re) { opacity: .35; }
  .a11y-dot.sel { box-shadow: 0 0 0 4px #0d1117, 0 0 0 7px #f0f6fc; }
  .a11y-dot:focus-visible { outline: 3px solid #f0f6fc; outline-offset: 4px; }
  .a11y-mon { display: grid; grid-template-columns: repeat(12, 1fr); font: 500 15px/1 var(--mono); color: #9198a1; padding-top: 8px; }
  .a11y-cumrow { margin-top: 6px; height: 60px; }
  .a11y-cumt b { display: block; font: 700 28px/1 var(--mono); color: #79c0ff; }
  .a11y-cumt span { font: 500 15px/1.3 var(--mono); color: #9198a1; }
  .a11y-cum { width: 100%; height: 60px; overflow: visible; }
  .a11y-line { fill: none; stroke: #4493f8; stroke-width: 3; vector-effect: non-scaling-stroke; stroke-dasharray: 1; stroke-dashoffset: 1; transition: stroke-dashoffset 1.4s cubic-bezier(.4,0,.2,1); }
  .a11y-area { fill: #4493f81f; opacity: 0; transition: opacity .8s .6s; }
  .a11y.tl .a11y-line { stroke-dashoffset: 0; } .a11y.tl .a11y-area { opacity: 1; }
  .a11y-cumt { opacity: 0; transition: opacity .4s .8s; } .a11y.tl .a11y-cumt { opacity: 1; }
  .a11y-card, .a11y-last { position: absolute; top: 730px; height: 186px; box-sizing: border-box; padding: 14px 22px; border-radius: 14px;
    border: 1px solid #3d444d; background: #0d1117e6; opacity: .3; transition: opacity .4s, border-color .4s, box-shadow .4s; }
  .a11y-card { left: 690px; width: 600px; }
  .a11y.ba .a11y-card { opacity: 1; border-color: #4493f8; }
  .a11y-meta { font: 600 16px/1.3 var(--mono); letter-spacing: .04em; color: #9198a1; }
  .a11y-ft { font: 700 26px/1.2 var(--sans); color: #f0f6fc; margin: 6px 0 10px; }
  .a11y-ba { display: grid; grid-template-columns: 1fr 30px 1fr; gap: 10px; align-items: start; }
  .a11y-ba b { display: block; font: 600 15px/1 var(--mono); letter-spacing: .1em; margin-bottom: 6px; }
  .a11y-b b { color: #ffa657; } .a11y-a b { color: #79c0ff; }
  .a11y-b s { font: 500 18px/1.3 var(--mono); color: #ffa657; text-decoration-thickness: 2px; }
  .a11y-a span { font: 500 18px/1.3 var(--mono); color: #79c0ff; }
  .a11y-arrow { font: 700 30px/1 var(--sans); color: #9198a1; padding-top: 18px; }
  .a11y-last { left: 1320px; width: 490px; }
  .a11y.la .a11y-last { opacity: 1; border-color: #4493f8; box-shadow: 0 0 36px -8px #4493f855; }
  .a11y-big { font: 700 40px/1.1 var(--mono); color: #79c0ff; margin-top: 10px; }
  .a11y-big span { font: 500 18px var(--sans); color: #d1d7e0; }
  .a11y-lw { font: 500 17px/1.3 var(--mono); color: #ffa657; margin-top: 6px; }
  .a11y-lf, .a11y-lx { font: 400 17px/1.3 var(--sans); color: #d1d7e0; margin-top: 4px; }
  .a11y-src { position: absolute; left: 110px; right: 110px; top: 940px; font: 500 14px/1.3 var(--mono); color: #6e7681; }
  @media (prefers-reduced-motion: reduce) { .a11y-dot, .a11y-line, .a11y-area, .a11y-step, .a11y-card, .a11y-last, .a11y-cumt, .a11y-cnt { transition: none; } }
  .fv-svg { left: 60px; top: 290px; width: 1800px; height: 680px; }
  .fv-card { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; transition: stroke .4s, filter .4s; }
  .fv-t { fill: #9198a1; font: 600 17px var(--mono); letter-spacing: .1em; }
  .fv-req { opacity: .4; transition: opacity .4s; } .fv-req.on { opacity: 1; }
  .fv-req.fv-new { opacity: 0; } .fv-req.fv-new.on { opacity: 1; animation: mra-in .6s cubic-bezier(.2,.9,.2,1); }
  .fv-req rect { fill: transparent; stroke: transparent; stroke-width: 2; transition: all .3s; }
  .fv-req.ok rect { fill: #3fb95014; stroke: #3fb950; }
  .fv-req.bad rect { fill: #f8514922; stroke: #f85149; filter: drop-shadow(0 0 10px #f8514966); }
  .fv-req.fv-new.on rect { fill: #ab7df81a; stroke: #ab7df8; filter: drop-shadow(0 0 10px #8957e566); }
  .fv-id { fill: #ab7df8; font: 700 21px var(--mono); }
  .fv-tag { fill: #3fb950; font: 700 14px var(--mono); letter-spacing: .1em; }
  .fv-rq { fill: #e6edf3; font: 500 22px var(--sans); }
  .fv-rq .m { fill: #d29922; font-weight: 700; }
  .fv-code { opacity: 0; transition: opacity .25s; } .fv-code.on { opacity: 1; }
  .fv-code text { fill: #c9d1d9; font: 500 19px var(--mono); white-space: pre; }
  .fv-code .k { fill: #ff7b72; } .fv-code .s { fill: #a5d6ff; } .fv-code .n { fill: #d2a8ff; font-weight: 700; } .fv-code .c { fill: #6e7681; }
  .fv-code rect { fill: transparent; transition: fill .3s; }
  .fv-code.ok rect { fill: #3fb9501f; } .fv-code.bad rect { fill: #f8514933; } .fv-code.wit rect { fill: #4493f82b; }
  #fvBroken { transition: fill .3s; } .fv-code.bad #fvBroken { fill: #ff7b72; font-weight: 700; }
  .fv-e { stroke: #3d444d; stroke-width: 1.5; opacity: 0; transition: opacity .3s, stroke .3s; }
  .fv-e.on { opacity: .9; }
  .fv-e.bad { stroke: #f85149; stroke-width: 4; filter: drop-shadow(0 0 6px #f85149); }
  .fv-e.wit { stroke: #4493f8; stroke-width: 4; filter: drop-shadow(0 0 6px #4493f8); }
  .fv-n { fill: #161b22; stroke: #6e7681; stroke-width: 2; opacity: 0; transform-box: fill-box; transform-origin: center; transition: fill .3s, stroke .3s, opacity .2s; }
  .fv-n.on { opacity: 1; animation: fm-pop .4s cubic-bezier(.3,1.6,.4,1); }
  .fv-n.ok { stroke: #3fb950; fill: #23863666; }
  .fv-n.bad { fill: #f85149; stroke: #ffa198; filter: drop-shadow(0 0 8px #f85149); }
  .fv-n.wit { fill: #4493f8; stroke: #a5d6ff; filter: drop-shadow(0 0 8px #4493f8); }
  .fv-count { fill: #9198a1; font: 600 19px var(--mono); text-anchor: middle; }
  .fv-stat { fill: #9198a1; font: 700 19px var(--mono); text-anchor: middle; }
  .fv-stat.ok { fill: #3fb950; } .fv-stat.bad { fill: #ff7b72; } .fv-stat.wit { fill: #79c0ff; }
  .fv-res { opacity: 0; transform: translateX(30px); transition: opacity .5s, transform .5s cubic-bezier(.2,.9,.2,1); }
  .fv-res.on { opacity: 1; transform: none; }
  .fv-res.g .fv-card { stroke: #3fb950; filter: drop-shadow(0 0 10px #23863666); } .fv-res.g .fv-rh { fill: #3fb950; }
  .fv-res.r .fv-card { stroke: #f85149; filter: drop-shadow(0 0 10px #f8514955); } .fv-res.r .fv-rh { fill: #ff7b72; }
  .fv-res.b .fv-card { stroke: #4493f8; filter: drop-shadow(0 0 10px #1f6feb66); } .fv-res.b .fv-rh { fill: #79c0ff; }
  .fv-rh { font: 700 17px var(--mono); letter-spacing: .08em; }
  .fv-rt { fill: #f0f6fc; font: 600 24px var(--sans); }
  .fv-rs { fill: #9198a1; font: 500 18px var(--mono); }
  .fv-tr { fill: #c9d1d9; font: 500 19px var(--mono); }
  .fv-chip { opacity: .35; transition: opacity .3s; } .fv-chip.on { opacity: 1; }
  .tso { --lg: #79c0ff; }
  .tso-svg { left: 60px; top: 290px; width: 1800px; height: 700px; }
  .tso-svg .cb, .wqm-svg .cb { fill: #79c0ff; } .tso-svg .co, .wqm-svg .co { fill: #ffa657; } .tso-svg .cp, .wqm-svg .cp { fill: #d2a8ff; }
  .tso-sw { opacity: 0; transition: opacity .35s; } .tso-sw.on { opacity: 1; }
  .tso-lh { opacity: .3; transition: opacity .4s; } .tso-lh.on { opacity: 1; }
  .tso-lh rect { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; }
  .tso-ln { fill: #f0f6fc; font: 700 15px var(--mono); letter-spacing: .06em; }
  .tso-lp { fill: #9198a1; font: 500 13px var(--mono); }
  .tso-lg { stroke: #30363d; stroke-width: 1.5; stroke-dasharray: 2 6; }
  .tso-te { fill: none; stroke: #3d444d; stroke-width: 2; opacity: 0; transition: opacity .3s, stroke .25s; } .tso-te.on { opacity: .9; }
  .tso-te.ok { stroke: #4493f888; } .tso-te.bad { stroke: #ffa657; stroke-width: 3; stroke-dasharray: 6 4; } .tso-te.wit { stroke: #ab7df8; stroke-width: 3; }
  .tso-td { fill: #161b22; stroke: #6e7681; stroke-width: 2; opacity: 0; transition: opacity .3s, fill .25s, stroke .25s; } .tso-td.on { opacity: 1; }
  .tso-td.ok { stroke: #4493f8; } .tso-td.bad { fill: #db6d28; stroke: #ffa657; } .tso-td.wit { fill: #ab7df8; stroke: #d2a8ff; }
  .tso-rl { fill: #6e7681; font: 500 14px var(--mono); opacity: 0; transition: opacity .3s, fill .25s; } .tso-rl.on { opacity: 1; }
  .tso-rl.ok { fill: #9198a1; } .tso-rl.bad { fill: #ffa657; } .tso-rl.wit { fill: #d2a8ff; }
  .tso-mk { font: 700 15px var(--mono); }
  .tso-dot { fill: #ffa657; opacity: 0; filter: drop-shadow(0 0 8px #db6d2855); } .tso-dot.wit { fill: #d2a8ff; filter: drop-shadow(0 0 8px #ab7df855); }
  .tso-k rect { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; transition: stroke .3s; }
  .tso-k.bad rect { stroke: #ffa657; stroke-dasharray: 10 6; } .tso-k.wit rect { stroke: #ab7df8; }
  .tso-k text { fill: #9198a1; font: 600 21px var(--mono); } .tso-k .n { fill: #d2a8ff; }
  .tso-kv { font: 700 21px var(--mono); }
  .tso-fl { font: 600 16px var(--mono); letter-spacing: .08em; text-anchor: end; fill: #9198a1; }
  .tso-card { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; }
  .tso-inv { opacity: .25; transition: opacity .4s; } .tso-inv.on { opacity: 1; }
  .tso-inv rect { fill: transparent; stroke: transparent; stroke-width: 2; transition: all .3s; }
  .tso-inv.ok rect { fill: #4493f814; stroke: #4493f866; }
  .tso-inv.bad rect { fill: #db6d2826; stroke: #ffa657; stroke-dasharray: 8 5; filter: drop-shadow(0 0 8px #db6d2844); }
  .tso-in { fill: #f0f6fc; font: 700 19px var(--mono); }
  .tso-ig { fill: #9198a1; font: 500 16px var(--sans); }
  .tso-gl { font: 700 24px var(--mono); text-anchor: end; }
  .tso-e { stroke: #3d444d; stroke-width: 1.5; opacity: 0; transition: opacity .3s, stroke .3s; } .tso-e.on { opacity: .9; }
  .tso-e.bad { stroke: #ffa657; stroke-width: 4; stroke-dasharray: 6 4; } .tso-e.wit { stroke: #ab7df8; stroke-width: 4; }
  .tso-n { fill: #161b22; stroke: #6e7681; stroke-width: 2; opacity: 0; transform-box: fill-box; transform-origin: center; transition: fill .3s, stroke .3s, opacity .2s; }
  .tso-n.on { opacity: 1; animation: fm-pop .4s cubic-bezier(.3,1.6,.4,1); }
  .tso-n.ok { stroke: #79c0ff; fill: #1f6feb55; }
  .tso-n.bad { fill: #db6d28; stroke: #ffa657; filter: drop-shadow(0 0 8px #db6d2855); }
  .tso-n.wit { fill: #ab7df8; stroke: #d2a8ff; filter: drop-shadow(0 0 8px #ab7df855); }
  .tso-cnt { fill: #9198a1; font: 700 19px var(--mono); text-anchor: middle; }
  .tso-tr { fill: #9198a1; font: 500 16px var(--mono); text-anchor: middle; }
  .tso-res { opacity: 0; transform: translateX(30px); transition: opacity .5s, transform .5s cubic-bezier(.2,.9,.2,1); } .tso-res.on { opacity: 1; transform: none; }
  .tso-res rect { fill: #0d1117d9; stroke-width: 2; }
  .tso-res.b rect { stroke: #4493f8; } .tso-res.o rect { stroke: #ffa657; stroke-dasharray: 10 6; } .tso-res.p rect { stroke: #ab7df8; }
  .tso-rh { font: 700 16px var(--mono); letter-spacing: .08em; }
  .tso-rt { fill: #f0f6fc; font: 600 22px var(--sans); }
  .wqm { --lg: #79c0ff; }
  .wqm .slide-head h2 { font-size: 66px; line-height: 1; }
  .wqm-svg { left: 60px; top: 290px; width: 1800px; height: 690px; --c: #79c0ff; }
  .wqm-pan rect { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; }
  .wqm-pan.bad rect { stroke: #ffa657; stroke-dasharray: 8 6; }
  .wqm-pt { fill: #9198a1; font: 700 17px var(--mono); letter-spacing: .1em; }
  .wqm-ps { fill: #9198a1; font: 500 18px var(--sans); }
  .wqm-snapl { fill: #9198a1; font: 600 17px var(--mono); }
  .wqm-cm circle { fill: #161b22; stroke: #6e7681; stroke-width: 2.5; }
  .wqm-cm.cb circle { stroke: #4493f8; fill: #1f6feb33; }
  .wqm-cm.co circle { stroke: #ffa657; fill: #db6d2833; }
  .wqm-cid { fill: #f0f6fc; font: 700 20px var(--mono); text-anchor: middle; }
  .wqm-clab { fill: #c9d1d9; font: 500 17px var(--mono); text-anchor: middle; }
  .wqm-link { stroke: #6e7681; stroke-width: 3; } .wqm-link.bad { stroke: #ffa657; }
  .wqm-hl { fill: #79c0ff; font: 700 16px var(--mono); text-anchor: middle; letter-spacing: .08em; }
  .wqm-w { fill: none; stroke: #4493f8; stroke-width: 3; } .wqm-w.co { stroke: #ffa657; stroke-dasharray: 8 6; }
  .wqm-tag { font: 600 17px var(--mono); text-anchor: middle; }
  .wqm-svg .wqm-tag.cb { fill: #79c0ff; } .wqm-svg .wqm-tag.co, .wqm-svg .wqm-cid.co { fill: #ffa657; }
  .wqm-ghost circle { fill: #db6d2822; stroke: #ffa657; stroke-width: 2; stroke-dasharray: 5 4; }
  .wqm-lost rect { fill: #db6d2814; stroke: #ffa65788; stroke-width: 2; stroke-dasharray: 6 4; }
  .wqm-lt { fill: #9198a1; font: 700 20px var(--mono); text-anchor: middle; } .wqm-ls { fill: #ffa657; font: 600 16px var(--mono); text-anchor: middle; }
  .wqm-strike { stroke: #ff7b72; stroke-width: 3; }
  .wqm-verdict rect { fill: #0d1117d9; stroke-width: 2.5; }
  .wqm-verdict.ok rect { stroke: #3fb950; filter: drop-shadow(0 0 10px #23863655); } .wqm-verdict.bad rect { stroke: #f85149; filter: drop-shadow(0 0 12px #f8514966); }
  .wqm-vh { fill: #9198a1; font: 700 17px var(--mono); letter-spacing: .1em; }
  .wqm-vt { fill: #f0f6fc; font: 700 28px var(--sans); } .wqm-verdict.bad .wqm-vt { fill: #ff7b72; }
  .wqm-vi { fill: #3fb950; font: 600 19px var(--mono); }
  .wqm-vs { fill: #c9d1d9; font: 500 18px var(--sans); } .wqm-vm { fill: #9198a1; font: 500 15px var(--mono); }
  .wqm-svg [data-at], .wqm-head { opacity: 0; transition: opacity .45s; }
  .wqm-svg [data-at].on, .wqm-head.on { opacity: 1; }
  .wqm-mut { transform: translateY(24px); transition: opacity .6s, transform .6s cubic-bezier(.2,.9,.2,1); } .wqm-mut.on { transform: none; }
  .wqm-con { position: absolute; left: 60px; top: 996px; width: 1800px; display: flex; gap: 18px; align-items: baseline; font: 500 23px var(--mono); color: #c9d1d9; }
  .wqm-ill { color: #ffa657; font-weight: 700; font-size: 16px; letter-spacing: .12em; border: 1.5px solid #ffa65788; border-radius: 6px; padding: 2px 8px; }
  .wqm-con-n { color: #79c0ff; font-weight: 700; }
  .motion-off .wqm-svg *, .motion-off .wqm-mut { transition: none !important; }
  @media (prefers-reduced-motion: reduce) { .wqm-svg *, .wqm-mut { transition: none !important; } }
  .smt-led { position: absolute; right: 60px; top: 50px; width: 640px; padding: 16px 24px 12px; border: 2px solid #3d444d; border-radius: 16px; background: #0d1117d9; font: 500 17px var(--mono); color: #9198a1; }
  .active .smt-led { animation: mra-in .8s .2s both; }
  .smt-evb { position: absolute; z-index: 5; }
  .smt-evb.spec { left: 400px; top: 380px; } .smt-evb.model { left: 860px; top: 380px; } .smt-evb.check { left: 1350px; top: 380px; }
  .smt-evb.daily, .smt-evb.mutant, .smt-evb.witness { left: 1796px; } .smt-evb.daily { top: 380px; } .smt-evb.mutant { top: 546px; } .smt-evb.witness { top: 712px; }
  .smt-evb.go { left: 1598px; top: 836px; } .smt-evb.js { left: 1798px; top: 836px; }
  .smt-h { font-weight: 600; letter-spacing: .1em; color: #ab7df8; }
  .smt-k { display: flex; justify-content: space-between; margin: 8px 0 6px; }
  .smt-k b { display: block; font: 700 40px var(--display); color: #f0f6fc; line-height: 1.05; }
  .smt-k span { font-size: 15px; letter-spacing: .04em; }
  .smt-run { margin-top: 5px; white-space: nowrap; }
  .smt-run i { font-style: normal; margin-right: 10px; } .smt-run .o { color: #d29922; } .smt-run .g { color: #3fb950; }
  .smt-cap { margin-top: 8px; font-size: 14px; letter-spacing: .06em; color: #6e7681; }
  .cpr-svg { position: absolute; left: 60px; top: 300px; width: 1800px; height: 680px; overflow: visible; font-family: var(--sans); }
  .cpr-e { fill: none; stroke: #3d444d; stroke-width: 2; transition: stroke .3s, opacity .3s; }
  .cpr-e.on { stroke: var(--c); stroke-width: 3.5; filter: drop-shadow(0 0 6px color-mix(in srgb, var(--c) 33%, transparent)); }
  .cpr-el { fill: #6e7681; font: 500 14px var(--mono); }
  .cpr-n { opacity: .5; transition: opacity .3s; }
  .cpr-n.on { opacity: 1; }
  .cpr-n rect, .cpr-n polygon { fill: #0d1117e6; stroke: #3d444d; stroke-width: 2; transition: stroke .3s, filter .3s, fill .3s; }
  .cpr-n.d polygon { stroke-dasharray: 0; }
  .cpr-n.on rect, .cpr-n.on polygon { stroke: var(--c); fill: #161b22; filter: drop-shadow(0 0 12px color-mix(in srgb, var(--c) 33%, transparent)); }
  .cpr-n.t.g { --c: #4493f8; } .cpr-n.t.r { --c: #db6d28; } .cpr-n.t.o { --c: #d29922; }
  .cpr-n.t rect { stroke-dasharray: 6 5; }
  .cpr-n.t.on rect { stroke-dasharray: 0; }
  .cpr-n.hit { animation: cpr-hit .5s cubic-bezier(.3,1.6,.4,1); transform-box: fill-box; transform-origin: center; }
  @keyframes cpr-hit { from { transform: scale(.85); } }
  .cpr-a { fill: #f0f6fc; font: 600 19px var(--sans); text-anchor: middle; }
  .cpr-b { fill: #9198a1; font: 500 13px var(--mono); text-anchor: middle; }
  .cpr-n.t.on .cpr-a { fill: var(--c); }
  .cpr-k { fill: #6e7681; font: 500 13px var(--mono); text-anchor: middle; }
  .cpr-dot { fill: #f0f6fc; filter: drop-shadow(0 0 8px #f0f6fc55); transition: opacity .2s; }
  .cpr-cap { position: absolute; left: 1150px; top: 120px; width: 700px; font-family: var(--sans); }
  .cpr-cap i { display: block; font: 600 20px/1 var(--mono); font-style: normal; letter-spacing: .14em; color: #9198a1; }
  .cpr-cap b { display: block; margin-top: 12px; font: 700 40px/1.1 var(--display); font-stretch: 100%; color: #f0f6fc; }
  .cpr-cap span { display: block; margin-top: 10px; font: 600 26px/1.2 var(--mono); color: #9198a1; opacity: 0; transition: opacity .3s; }
  .cpr-cap span.on { opacity: 1; }
  .cpr-cap span.g { color: #79c0ff; } .cpr-cap span.r { color: #ffa657; } .cpr-cap span.o { color: #e3b341; }
  .cpr-cap.swap b { animation: rise .6s cubic-bezier(.2,.9,.2,1) both; }
  .cpf-svg { position: absolute; left: 60px; top: 290px; width: 1800px; height: 560px; overflow: visible; font-family: var(--sans); --c: #79c0ff; }
  .cpf-run { fill: #9198a1; font: 600 18px var(--mono); letter-spacing: .14em; }
  .cpf-lbl { fill: #6e7681; font: 600 14px var(--mono); letter-spacing: .14em; }
  .cpf-reel rect { fill: #0d1117e6; stroke: #3d444d; stroke-width: 2; transition: stroke .3s, filter .3s; }
  .cpf-reel text { fill: #c9d1d9; font: 600 26px var(--mono); text-anchor: middle; }
  .cpf-reel.spin text { fill: #6e7681; filter: blur(1.2px); }
  .cpf-reel.on rect { stroke: var(--c); filter: drop-shadow(0 0 10px color-mix(in srgb, var(--c) 33%, transparent)); } .cpf-reel.on text { fill: #f0f6fc; }
  .cpf-chip rect { fill: #151b23; stroke: #3d444d; stroke-width: 1.5; transition: stroke .3s, fill .3s; }
  .cpf-chip.low rect { stroke-dasharray: 5 4; }
  .cpf-chip text { fill: #9198a1; font: 500 15px var(--mono); }
  .cpf-chip .n { text-anchor: end; fill: #6e7681; font-weight: 700; }
  .cpf-chip.on rect { stroke: var(--c); stroke-dasharray: 0; fill: #161b22; } .cpf-chip.on text { fill: #f0f6fc; } .cpf-chip.on .n { fill: var(--c); }
  .cpf-br { fill: #6e7681; font: 500 22px var(--mono); text-anchor: middle; opacity: 0; transition: opacity .3s; } .cpf-br.on { opacity: 1; } .cpf-br tspan { fill: var(--c); font-weight: 700; }
  .cpf-g { display: none; } .cpf-g.on { display: inline; }
  .cpf-ge { fill: none; stroke: #3d444d; stroke-width: 3; opacity: 0; transition: opacity .3s, stroke .3s; } .cpf-ge.on { opacity: 1; stroke: color-mix(in srgb, var(--c) 70%, #3d444d); }
  .cpf-gn { opacity: 0; transition: opacity .3s; } .cpf-gn.on { opacity: 1; }
  .cpf-gn circle { fill: #161b22; stroke: var(--c); stroke-width: 3; }
  .cpf-gn.base circle { stroke: #6e7681; } .cpf-gn.m circle { fill: color-mix(in srgb, var(--c) 30%, #161b22); stroke-width: 4; }
  .cpf-gn text { fill: #c9d1d9; font: 500 16px var(--mono); text-anchor: middle; }
  .cpf-gn.ghost circle { stroke: #6e7681; stroke-dasharray: 4 4; fill: none; } .cpf-gn.ghost text { fill: #6e7681; text-decoration: line-through; }
  .cpf-box { opacity: .35; transition: opacity .3s; } .cpf-box.on { opacity: 1; }
  .cpf-box rect { fill: #0d1117e6; stroke: #3d444d; stroke-width: 2; } .cpf-box.on rect { stroke: var(--c); }
  .cpf-box text { fill: #c9d1d9; font: 500 18px var(--mono); } .cpf-box .k { fill: #9198a1; font-size: 14px; letter-spacing: .1em; }
  .cpf-w { fill: none; stroke: #3d444d; stroke-width: 2; stroke-dasharray: 6 6; }
  .cpf-ck { opacity: .45; transition: opacity .3s; } .cpf-ck.on { opacity: 1; }
  .cpf-ck rect { fill: #151b23; stroke: #3d444d; stroke-width: 1.5; } .cpf-ck.on rect { stroke: color-mix(in srgb, var(--c) 60%, #3d444d); }
  .cpf-ck text { fill: #c9d1d9; font: 500 16px var(--mono); } .cpf-ck .v { fill: var(--c); font: 700 20px var(--mono); text-anchor: end; opacity: 0; } .cpf-ck.on .v { opacity: 1; }
  .cpf-pr { opacity: 0; transition: opacity .4s; } .cpf-pr.on { opacity: 1; }
  .cpf-pr.hit { animation: cpr-hit .5s cubic-bezier(.3,1.6,.4,1); transform-box: fill-box; transform-origin: center; }
  .cpf-pr > rect { fill: #161b22; stroke: var(--c); stroke-width: 2; filter: drop-shadow(0 0 12px color-mix(in srgb, var(--c) 33%, transparent)); }
  .cpf-pr .t { fill: #f0f6fc; font: 600 20px var(--sans); } .cpf-pr .s { fill: #9198a1; font: 500 14px var(--mono); }
  .cpf-pr .b rect { fill: none; stroke: #6e7681; stroke-width: 1.5; } .cpf-pr .b text { fill: #c9d1d9; font: 500 14px var(--mono); text-anchor: middle; }
  .cpf-pr .b.a rect { stroke: var(--c); } .cpf-pr .b.a text { fill: var(--c); }
  .cpf-nt { fill: #9198a1; font: 500 15px var(--mono); opacity: 0; transition: opacity .4s; } .cpf-nt.on { opacity: 1; }
  .cpf-dot { fill: #f0f6fc; filter: drop-shadow(0 0 8px #f0f6fc55); transition: opacity .2s; }
  .dhm.cpf-m { left: 160px; width: 1640px; gap: 40px; } .cpf-m .dhm-k { gap: 30px; }
  .cpf-m .dhm-tl rect { fill: #79c0ff; } .cpf-m .dhm-tl rect.lo { fill: #79c0ff66; }
  .cpf-m .dhm-tl .v { fill: #c9d1d9; font: 600 13px var(--mono); text-anchor: middle; }
  .cpf-m .dhm-tl .m { font-size: 12px; }
  .dhm-cap.cpf-cap { left: 160px; }
  .cpr-evb { position: absolute; left: 1010px; top: 404px; }
  .dto-evb { position: absolute; left: 1200px; top: 76px; z-index: 5; }
  .cg-evb { position: absolute; right: 110px; top: 250px; z-index: 5; }
  .fv-chip rect { fill: #0d1117; stroke: #9198a1; stroke-width: 2; transition: all .3s; }
  .fv-chip.on rect { stroke: #3fb950; filter: drop-shadow(0 0 10px #3fb950); }
  .fv-chip text { fill: #f0f6fc; font: 600 20px var(--sans); text-anchor: middle; }
  .prq-thr { fill: #d29922; font: 600 20px var(--mono); text-anchor: middle; opacity: 0; transition: opacity .4s, fill .4s; }
  .prq-thr.show { opacity: 1; } .prq-thr.ok { fill: #3fb950; }
  .prq-svg { left: 280px; top: 262px; width: 1360px; height: 664px; }
  .prq-card { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; }
  .prq-cap { fill: #9198a1; font: 600 19px var(--mono); letter-spacing: .08em; }
  .prq-stat { opacity: .45; transition: opacity .5s; } .prq-stat.on { opacity: 1; }
  .prq-v { fill: #f0f6fc; font: 700 46px var(--display); transition: fill .5s; } .prq-stat.on .prq-v { fill: #ab7df8; }
  .prq-sl { fill: #9198a1; font: 500 19px var(--mono); }
  .rao-card { fill: #0d1117e8; stroke: #3d444d; stroke-width: 2; transition: stroke .4s, filter .4s; }
  .rao-card.on { stroke: var(--rc, #3fb950); filter: drop-shadow(0 0 12px var(--rc, #3fb950)); }
  .rao-h { fill: #f0f6fc; font: 700 22px var(--sans); }
  .rao-sub, .rao-k { fill: #9198a1; font: 500 14px var(--mono); }
  .rao-v { fill: #e6edf3; font: 600 17px var(--mono); }
  .rao-v.warn, .rao-span .warn { fill: #d29922; } .rao-v.ok, .rao-span .ok { fill: #3fb950; }
  .rao-span { fill: #c9d1d9; font: 500 14px var(--mono); }
  .rao-span .id { fill: #6e7681; }
  .rao-spark { fill: none; stroke-width: 2; stroke-linejoin: round; transition: stroke .6s; }
  .rao-slo { stroke: #f85149; stroke-width: 1.5; stroke-dasharray: 5 5; opacity: .7; }
  .rao-breach { fill: #f85149; font: 700 14px var(--mono); transition: opacity .4s; }
  .rao-led { animation: rao-led 1.1s steps(2) infinite; }
  @keyframes rao-led { 50% { opacity: .25; } }
  .rao-pkt { opacity: 0; }
  .rob-card { fill: #0d1117e8; stroke: #3fb950; stroke-width: 2; filter: drop-shadow(0 0 10px #3fb95055); }
  .rob-h { fill: #3fb950; font: 700 14px var(--mono); letter-spacing: .12em; }
  .rob-s { fill: #9198a1; font: 500 13px var(--mono); }
  .rob-bar { fill: #3fb95026; } .rob-bar.m { fill: #ab7df833; }
  .rob-l { fill: #c9d1d9; font: 500 14px var(--mono); }
  .rob-n { fill: #f0f6fc; font: 700 16px var(--mono); text-anchor: end; }
  .rob-row text { fill: #8b949e; font: 500 13px var(--mono); transition: fill .3s; }
  .rob-row .p { fill: #d29922; } .rob-row .f { fill: #3fb950; }
  .rob-row rect { fill: transparent; transition: fill .3s; }
  .rob-row.pick text { fill: #f0f6fc; } .rob-row.pick .p { fill: #f0b72f; } .rob-row.pick rect { fill: #3fb9501f; }
  .rob-cap { fill: #9198a1; font: 500 15px var(--mono); letter-spacing: .04em; text-anchor: middle; }
  .otg-svg .fm-wire.o { stroke: #f0883e; } .otg-svg .mra-l.o { fill: #f0883e; }
  .otg-row { fill: transparent; transition: fill .4s; } .otg-row.hot { fill: #ab7df826; }
  .otg-a { fill: #e6edf3; font: 500 17px var(--mono); }
  .otg-c { font: 700 20px var(--mono); text-anchor: middle; transition: fill .4s; transform-box: fill-box; transform-origin: center; }
  .otg-c.no { fill: #f85149; } .otg-c.yes { fill: #3fb950; } .otg-c.flip { animation: fm-pop .5s cubic-bezier(.3,1.6,.4,1); }
  .otg-q { fill: #f0f6fc; font: 700 30px var(--sans); }
  .otg-v { font: 700 22px var(--mono); } .otg-v.no { fill: #d29922; } .otg-v.yes { fill: #3fb950; }
  .otg-m { fill: #c9d1d9; font: 500 17px var(--mono); }
  .otg-d { opacity: 0; transition: opacity .3s; } .otg-d.on { opacity: 1; }
  .otg-d.s { fill: #ab7df8; } .otg-d.g { fill: #f0883e; } .otg-d.x { fill: none; stroke-width: 2; }
  .otg-d.s.x { stroke: #ab7df8; } .otg-d.g.x { stroke: #f0883e; }
  .otg-n { fill: #f0f6fc; font: 800 48px var(--display); }
  .otg-ax { fill: #9198a1; font: 500 15px var(--mono); }
  .otg-mark { stroke: #ffffff40; stroke-dasharray: 4 5; }
.otg-evb-table { left: 552px; top: 386px; } .otg-evb-ask { left: 1228px; top: 424px; }
  .idr-wrap { position: absolute; left: 110px; top: 262px; width: 1700px; height: 760px; }
  .idr-left { position: absolute; left: 0; top: 0; }
  .idr-grid { position: relative; }
  .idr-evb { position: absolute; right: 12px; top: 8px; z-index: 3; } .idr-evg { right: 0; top: -8px; }
  .idr-cv { position: absolute; left: 0; top: 0; }
  .idr-over { opacity: 0; transition: opacity .5s; }
  .idr-wrap.b2 .idr-over { opacity: 1; animation: idr-blink 1.6s steps(2, jump-none) infinite; }
  @keyframes idr-blink { 50% { opacity: .35; } }
  .idr-sec { position: absolute; left: 0; font: 600 15px var(--mono); color: #9198a1; letter-spacing: .04em; }
  .idr-ping { position: absolute; width: 34px; height: 34px; margin: -17px 0 0 -17px; border: 2px solid #79c0ff; border-radius: 50%; opacity: 0; pointer-events: none; }
  .idr-wrap.b0 .idr-ping { animation: idr-ping 1.4s ease-out infinite; }
  @keyframes idr-ping { 0% { transform: scale(.4); opacity: 1; } 100% { transform: scale(1.4); opacity: 0; } }
  .idr-tip { position: absolute; z-index: 2; pointer-events: none; opacity: 0; background: #161b22; border: 1px solid #30363d; border-radius: 8px; padding: 8px 12px; font: 500 14px/1.45 var(--mono); color: #c9d1d9; white-space: nowrap; }
  .idr-tip.on { opacity: 1; } .idr-tip b { color: #f0f6fc; }
  .idr-leg { display: flex; gap: 26px; margin-top: 14px; font: 500 15px var(--mono); color: #9198a1; }
  .idr-leg span { display: flex; align-items: center; gap: 8px; }
  .idr-k { display: inline-block; width: 10px; height: 10px; border-radius: 50%; }
  .idr-k.a { width: 5px; height: 5px; background: #3d444d; } .idr-k.b { border: 1.6px solid #4493f8; background: #4493f826; }
  .idr-k.c { border-radius: 0; background: #f0f6fc; } .idr-k.t { background: #79c0ff; }
  .idr-k.x { border-radius: 0; width: 14px; height: 2px; background: #ffa657; transform: rotate(-45deg); }
  .idr-panel { position: absolute; left: 1010px; top: 0; width: 690px; display: flex; flex-direction: column; gap: 12px; }
  .idr-card { position: relative; border: 1px solid #30363d; border-left: 4px solid #4493f8; border-radius: 12px; padding: 11px 18px; background: #0d1117cc; opacity: 0; transform: translateX(24px); transition: opacity .45s, transform .45s, border-color .45s; }
  .idr-card.on { opacity: .55; transform: none; } .idr-card.cur { opacity: 1; border-color: #4493f8; }
  .idr-card:nth-child(3) { border-left-color: #db6d28; } .idr-card:nth-child(3).cur { border-color: #db6d28; }
  .idr-tag { font: 600 14px var(--mono); color: #9198a1; letter-spacing: .06em; }
  .idr-t { font: 700 24px var(--sans); color: #f0f6fc; margin: 2px 0 4px; }
  .idr-m { font: 500 17px/1.45 var(--mono); color: #c9d1d9; }
  .idr-m i { font-style: normal; color: #79c0ff; } .idr-o { color: #ffa657; font-weight: 700; }
  .idr-card code { display: block; font: 500 16px/1.6 var(--mono); color: #79c0ff; } .idr-card code.idr-dim { color: #9198a1; }
  .idr-bars { display: flex; align-items: flex-end; gap: 8px; height: 66px; margin: 0 0 4px; }
  .idr-bar { display: flex; flex-direction: column-reverse; align-items: center; width: 24px; }
  .idr-bar b { display: block; width: 18px; height: 0; background: #4493f8; border-radius: 3px 3px 0 0; transition: height .5s var(--d); }
  .idr-bar em { font: 700 13px var(--mono); color: #79c0ff; font-style: normal; opacity: 0; transition: opacity .3s var(--d); }
  .idr-card.on .idr-bar b { height: var(--h); } .idr-card.on .idr-bar em { opacity: 1; }
  .idr-cap { position: absolute; left: 0; top: 700px; width: 960px; line-height: 1.5; font: 500 15px var(--mono); color: #9198a1; letter-spacing: .03em; }
  .mra-repo { fill: #0d111799; stroke: #3d444d; stroke-width: 2; }
  .mra-repo-t { fill: #9198a1; font: 600 20px var(--mono); }
  .mra-row { transition: transform .6s cubic-bezier(.2,.9,.2,1); }
  .mra-row.new { animation: mra-in .6s cubic-bezier(.2,.9,.2,1); }
  @keyframes mra-in { from { opacity: 0; } }
  .mra-who { fill: #79c0ff; font: 600 19px var(--mono); }
  .mra-row.m .mra-who, .mra-row.i .mra-who { fill: #c297ff; } .mra-row.c .mra-who { fill: #3fb950; }
  .mra-msg { fill: #e6edf3; font: 500 24px var(--sans); }
  .mra-msg .pat { fill: #d29922; font-weight: 700; }
  .mra-beam { fill: none; stroke-width: 3; stroke-dasharray: 8 8; filter: drop-shadow(0 0 6px currentColor); animation: mra-beam 1.4s linear both; }
  @keyframes mra-beam { 0% { stroke-dashoffset: 0; opacity: 0; } 15% { opacity: 1; } 100% { stroke-dashoffset: -64; opacity: 0; } }
  .mra-seen { fill: #d29922; font: 700 20px var(--mono); opacity: 0; }
  .mra-seen.pop { animation: mra-pop 1.6s ease-out both; }
  @keyframes mra-pop { 0% { opacity: 0; } 15% { opacity: 1; } 70% { opacity: 1; } 100% { opacity: .5; } }
  #nMiner.blink circle { animation: mra-blink .7s ease-out; }
  @keyframes mra-blink { 30% { filter: drop-shadow(0 0 24px #c297ff) brightness(1.4); } }
  .sd-svg { left: 60px; top: 290px; width: 1800px; height: 680px; }
  .sd-card rect { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; transition: stroke .4s, filter .4s; }
  .sd-card.read rect { stroke: var(--k); filter: drop-shadow(0 0 12px var(--k)); }
  .sd-card .sd-sep { stroke: #3d444d; stroke-width: 1.5; }
  .sd-file { fill: #9198a1; font: 600 15px var(--mono); letter-spacing: .04em; }
  .sd-code { fill: #e6edf3; font: 500 13px var(--mono); white-space: pre; }
  .sd-code .k { fill: #ff7b72; } .sd-code .f { fill: #d2a8ff; }
  .sd-code .c { fill: #8b949e; } .sd-to { fill: var(--k); font: 600 17px var(--mono) !important; }
  .sd-cap { fill: #9198a1; font: 500 15px var(--sans); }
  .sd-intent { fill: var(--k); font: 600 19px var(--sans); opacity: 0; transition: opacity .4s; }
  .sd-card.read .sd-intent { opacity: 1; }
  .sd-scan { stroke: #79c0ff; stroke-width: 3; filter: drop-shadow(0 0 10px #79c0ff); opacity: 0; }
  .sd-static rect { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; }
  .sd-static-t { fill: #9198a1; font: 600 17px var(--mono); letter-spacing: .1em; }
  .sd-cmd { fill: #e6edf3; font: 500 20px var(--mono); }
  .sd-res { fill: #ff7b72; font: 600 22px var(--sans); opacity: 0; transition: opacity .4s; }
  .sd-res.on { opacity: 1; }
  #nSdAgent { opacity: .5; transition: opacity .4s; } #nSdAgent.on { opacity: 1; }
  #nSdAgent.blink circle { animation: mra-blink .7s ease-out; }
  .sd-agent-t { fill: #c297ff; font: 600 19px var(--sans); text-anchor: middle; }
  .sd-cl { opacity: 0; transform-box: fill-box; transform-origin: center; transition: opacity .5s; }
  .sd-cl.on { opacity: 1; animation: fm-pop .6s cubic-bezier(.3,1.6,.4,1); }
  .sd-cl circle { fill: color-mix(in srgb, var(--k) 10%, transparent); stroke: var(--k); stroke-width: 2; stroke-dasharray: 8 6; filter: drop-shadow(0 0 14px color-mix(in srgb, var(--k) 50%, transparent)); }
  .sd-cl text { fill: var(--k); font: 700 21px var(--sans); text-anchor: middle; }
  .sd-chip { opacity: 0; transition: transform 1.1s cubic-bezier(.2,.9,.2,1), opacity .4s; }
  .sd-chip.on { opacity: 1; }
  .sd-chip.snap { transition: none; }
  .sd-chip rect { fill: #0d1117; stroke: var(--k); stroke-width: 2; }
  .sd-chip text { fill: #f0f6fc; font: 600 14px var(--mono); text-anchor: middle; }
  .sd-out { opacity: 0; transition: opacity .5s; } .sd-out.on { opacity: 1; animation: mra-in .6s cubic-bezier(.2,.9,.2,1); }
  .sd-out rect { fill: #0d1117d9; stroke: #3fb950; stroke-width: 2; filter: drop-shadow(0 0 12px #3fb95066); }
  .sd-out-m { fill: #ab7df8; font: 600 17px var(--mono); letter-spacing: .06em; }
  .sd-out-t { fill: #f0f6fc; font: 600 24px var(--sans); }
  .sd-out-s { fill: #9198a1; font: 500 18px var(--mono); }
  .mra-dev.on rect { stroke: #4493f8; filter: drop-shadow(0 0 18px #4493f8); }
  .exr-svg { left: 180px; top: 268px; width: 1560px; height: 520px; }
  .exm-svg { position: absolute; left: 470px; top: 802px; width: 1400px; height: 210px; overflow: visible; }
  .exm-t { fill: #9198a1; font: 600 15px var(--mono); letter-spacing: .1em; }
  .exm-t b, .exm-t .v { fill: #c297ff; }
  .exm-b { fill: #79c0ff; transform-box: fill-box; transform-origin: bottom; }
  .active .exm-b { animation: exm-grow .9s cubic-bezier(.2,.8,.2,1) both; }
  @keyframes exm-grow { from { transform: scaleY(0); } }
  .exm-bv { fill: #f0f6fc; font: 700 17px var(--mono); text-anchor: middle; }
  .exm-bm { fill: #9198a1; font: 500 15px var(--mono); text-anchor: middle; }
  .exm-ax { stroke: #3d444d; stroke-width: 2; }
  .exm-d { fill: #3fb950; } .exm-d.o { fill: #6e7681; } .exm-d.x { fill: none; stroke: #6e7681; stroke-width: 2; }
  .active .exm-d { animation: fm-pop .5s cubic-bezier(.3,1.6,.4,1) both; }
  .exm-l { fill: #9198a1; font: 500 14px var(--mono); }
  .exm-l .c { fill: #c297ff; } .exm-l .n { fill: #3fb950; }
  .exm-n { fill: #f0f6fc; font: 800 34px var(--sans); }
  .exm-k { fill: #9198a1; font: 500 14px var(--mono); }
  .exm-cap { fill: #6e7681; font: 500 14px var(--mono); letter-spacing: .04em; }
  .exr-svg .fm-pill text { font-size: 26px; }
  .exr-card { fill: #0d111799; stroke: #3d444d; stroke-width: 2; }
  .exr-card-t { fill: #9198a1; font: 600 20px var(--mono); }
  .exr-cell { fill: #ffffff08; stroke: #3d444d; stroke-width: 2; transform-box: fill-box; transform-origin: center; transition: fill .4s, stroke .4s; }
  .exr-cell.miss { fill: #ffffff1c; stroke: #6e7681; }
  .exr-cell.hit { fill: #79c0ff40; stroke: #79c0ff; filter: drop-shadow(0 0 8px #79c0ff55); animation: fm-pop .5s cubic-bezier(.3,1.6,.4,1); }
  .exr-cell.r { stroke: #ab7df8; stroke-width: 4; filter: drop-shadow(0 0 12px #ab7df855); }
  .exr-cell.e { stroke: #3fb950; stroke-width: 4; filter: drop-shadow(0 0 12px #3fb95055); }
  .exr-rl { fill: #9198a1; font: 500 19px var(--mono); text-anchor: end; transition: fill .3s; }
  .exr-rl.on { fill: #f0f6fc; }
  .exr-leg { font: 600 19px var(--mono); }
  .exr-day { fill: #f0f6fc; font: 700 30px var(--mono); text-anchor: end; }
  .exr-log text { fill: #9198a1; font: 500 18px var(--mono); }
  .exr-log .m-r { fill: #c297ff; } .exr-log .m-e { fill: #3fb950; } .exr-log .s { fill: #e6edf3; } .exr-log .hit { fill: #79c0ff; font-weight: 700; }
  .exr-lint text { fill: #9198a1; font: 600 19px var(--mono); transition: fill .6s; }
  .exr-lint.hot text { fill: #79c0ff; }
  .exr-n { fill: #79c0ff; font: 700 26px var(--mono); text-anchor: end; }
  .exr-bar { fill: #ffffff14; } .exr-fill { fill: url(#exrGrad); }
  .exr-cov { fill: #9198a1; font: 500 19px var(--mono); }
  .exr-done { fill: #3fb950; font: 700 19px var(--mono); text-anchor: end; opacity: 0; transition: opacity .5s; } .exr-done.on { opacity: 1; }
  #nSergo.blink circle { animation: mra-blink .7s ease-out; }
  .sdd-svg .fm-wire.g { stroke: #3fb950; stroke-dasharray: 10 8; } .sdd-svg .mra-l.g { fill: #3fb950; }
  .sdd-card { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; transition: stroke .4s, filter .4s; }
  .sdd-panel.on .sdd-card { stroke: #ab7df8; filter: drop-shadow(0 0 14px #8957e566); }
  .sdd-panel.ok .sdd-card { stroke: #3fb950; filter: drop-shadow(0 0 18px #238636aa); }
  .sdd-hd { stroke: #3d444d; stroke-width: 1.5; }
  .sdd-file { fill: #e6edf3; font: 600 20px var(--mono); }
  .sdd-tag { fill: #9198a1; font: 600 16px var(--mono); letter-spacing: .14em; text-anchor: end; }
  .sdd-panel.on .sdd-tag { fill: #c297ff; } .sdd-panel.ok .sdd-tag { fill: #3fb950; }
  .sdd-ln { fill: #c9d1d9; font: 500 20px var(--mono); opacity: 0; transform: translateX(-12px); transition: opacity .35s, transform .35s; }
  .sdd-ln.on { opacity: 1; transform: none; }
  .sdd-ln.add { fill: #7ee787; } .sdd-ln.h { fill: #f0f6fc; font-weight: 700; } .sdd-ln.q { fill: #9198a1; }
  .sdd-ln.api { fill: #79c0ff; } .sdd-ln.fn { fill: #d2a8ff; } .sdd-ln.pass { fill: #3fb950; font-weight: 700; }
  .sdd-ck { fill: #3fb950; font: 700 24px var(--mono); text-anchor: end; opacity: 0; transition: opacity .25s; filter: drop-shadow(0 0 6px #3fb950); }
  .sdd-ck.on { opacity: 1; }
  .sdd-scan { fill: #d29922; opacity: 0; filter: drop-shadow(0 0 8px #d29922); }
  .sdd-stamp { fill: #d29922; font: 700 20px var(--mono); text-anchor: end; opacity: 0; transition: opacity .35s; }
  .sdd-stamp.on { opacity: 1; }
  .sdd-ln .kw { fill: #ffa657; font-weight: 700; }
  .sdd-say { fill: #0d1117; stroke: #4493f8; stroke-width: 2; filter: drop-shadow(0 0 10px #1f6feb66); }
  .sdd-say-t { fill: #f0f6fc; font: italic 500 23px var(--sans); text-anchor: middle; }
  .sdd-chips { position: absolute; left: 110px; top: 890px; display: flex; flex-wrap: wrap; align-items: center; gap: 10px; max-width: 1720px; }
  .sdd-chips b { font: 600 17px/1 var(--mono); letter-spacing: .12em; text-transform: uppercase; color: #9198a1; margin-right: 6px; }
  .sdd-chips span { padding: 7px 13px; border-radius: 2em; border: 1px solid #3d444d; background: #151b23cc; font: 500 16px/1 var(--mono); color: #c9d1d9; }
  .active .sdd-chips { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .5s; }
  .mra-svg.sdm-svg { left: 118px; top: 272px; width: 1684px; height: 530px; }
  .sdm-strip { position: absolute; left: 200px; top: 822px; width: 1610px; height: 100px; display: grid; grid-template-columns: repeat(4, 1fr) 1.9fr; gap: 14px; }
  .sdm-c { position: relative; border: 1px solid #3d444d; border-radius: 14px; background: #0d1117d9; padding: 12px 16px 0; overflow: hidden; }
  .sdm-w { font: 600 14px/1 var(--mono); letter-spacing: .06em; color: #c297ff; white-space: nowrap; }
  .sdm-n { font: 700 38px/1.1 var(--sans); color: #f0f6fc; margin-top: 8px; }
  .sdm-n i { font-style: normal; color: #3fb950; }
  .sdm-l { font: 500 14px/1.2 var(--mono); color: #9198a1; margin-top: 3px; white-space: nowrap; }
  .sdm-spark { position: absolute; right: 14px; top: 12px; width: 250px; height: 76px; overflow: visible; }
  .sdm-spark .ln { fill: none; stroke: #3fb950; stroke-width: 3; stroke-dasharray: 1; stroke-dashoffset: 1; filter: drop-shadow(0 0 6px #3fb95099); }
  .sdm-spark .ar { fill: #3fb9501f; opacity: 0; }
  .sdm-spark .pt { fill: #3fb950; } .sdm-spark text { fill: #6e7681; font: 500 13px var(--mono); }
  .sdm-spark .hi { fill: #3fb950; font: 700 16px var(--mono); text-anchor: end; }
  .active .sdm-c { animation: rise .7s cubic-bezier(.2,.9,.2,1) both; }
  .active .sdm-c:nth-child(2) { animation-delay: .15s; } .active .sdm-c:nth-child(3) { animation-delay: .3s; } .active .sdm-c:nth-child(4) { animation-delay: .45s; } .active .sdm-c:nth-child(5) { animation-delay: .6s; }
  .active .sdm-spark .ln { animation: sdmDraw 1.8s ease-out both .9s; }
  .active .sdm-spark .ar { animation: sdmFade .8s ease-out both 2.3s; }
  @keyframes sdmDraw { to { stroke-dashoffset: 0; } }
  @keyframes sdmFade { to { opacity: 1; } }
  .sdm-cap { position: absolute; left: 460px; width: 1350px; top: 936px; text-align: right; font: 500 14px/1.4 var(--mono); letter-spacing: .04em; color: #9198a1; white-space: nowrap; }
  .sdm-cap b { color: #3fb950; font-weight: 700; letter-spacing: .12em; }
  .active .sdm-cap { animation: rise .8s cubic-bezier(.2,.9,.2,1) both 1s; }
  .dh-svg .fm-wire.g { stroke: #3fb950; stroke-dasharray: 10 8; } .dh-svg .mra-l.g { fill: #3fb950; }
  .dh-svg .fm-pill.g rect { stroke: #3fb950; filter: drop-shadow(0 0 10px #23863666); }
  .dh-svg .fm-task.on .fm-pill.g rect { stroke: #3fb950; filter: drop-shadow(0 0 18px #3fb950); }
  .dh-svg .sdd-panel.bad .sdd-card { stroke: #f85149; filter: drop-shadow(0 0 16px #da363399); }
  .dh-svg .sdd-ln.gone { fill: #f85149; opacity: .4; text-decoration: line-through; }
  .dh-svg .sdd-ln.fail { fill: #ff7b72; font-weight: 700; }
  .dh-x { fill: #f85149; font: 700 24px var(--mono); text-anchor: end; opacity: 0; transition: opacity .25s; filter: drop-shadow(0 0 6px #f85149); }
  .dh-x.on { opacity: 1; }
  .dhm { position: absolute; left: 470px; top: 872px; width: 1250px; display: flex; align-items: flex-end; gap: 34px; font-family: var(--mono); }
  .active .dhm { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .5s; }
  .dhm-k { display: flex; gap: 22px; }
  .dhm-k div { display: flex; flex-direction: column; gap: 6px; }
  .dhm-k b { font: 700 36px/1 var(--mono); color: #f0f6fc; }
  .dhm-k b.g { color: #3fb950; } .dhm-k b.r { color: #ff7b72; }
  .dhm-k span { font: 500 14px/1.2 var(--mono); color: #9198a1; white-space: nowrap; }
  .dhm-k em { font-style: normal; color: #ff7b72; }
  .dhm-k i { font-style: normal; color: #c9d1d9; }
  .dhm-tl { flex: none; overflow: visible; }
  .dhm-tl .t { fill: #c9d1d9; font: 600 14px var(--mono); letter-spacing: .06em; }
  .dhm-tl .m { fill: #6e7681; font: 500 13px var(--mono); text-anchor: middle; }
  .dhm-tl .ax { stroke: #3d444d; stroke-width: 2; }
  .dhm-tl rect { transform-box: fill-box; transform-origin: bottom; }
  .active .dhm-tl rect { animation: dhm-up .5s cubic-bezier(.2,.9,.2,1) both; animation-delay: calc(1s + var(--i) * 60ms); }
  @keyframes dhm-up { from { transform: scaleY(0); } }
  .dhm-tl .u { fill: #3fb950; } .dhm-tl .h { fill: #7ee78799; } .dhm-tl .x { fill: #6e7681; }
  .dhm-cap { position: absolute; left: 470px; top: 1036px; font: 500 14px/1 var(--mono); color: #6e7681; }
  .dhm.dh-m { width: 1340px; gap: 30px; } .dh-m .dhm-k { gap: 20px; }
  .dh-tl .e { fill: #ffa65740; stroke: #ffa657; stroke-width: 2; stroke-dasharray: 4 2; transform-origin: top; } .dh-tl .c { fill: #6e7681; transform-origin: top; }
  .dh-tl .ph { fill: #9198a1; font: 500 13px var(--mono); } .dh-tl .ph .n { fill: #f0f6fc; font-weight: 700; }
  .dh-tl .dv { stroke: #6e7681; stroke-width: 1.5; stroke-dasharray: 4 4; }
  .mdt-dev { opacity: .35; transition: opacity .4s; } .mdt-dev.on { opacity: 1; }
  .hff-bar rect { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; transition: stroke .4s, filter .4s; }
  .hff-bar.on rect { stroke: #ab7df8; filter: drop-shadow(0 0 10px #8957e566); }
  .hff-bar text { fill: #6e7681; font: 500 19px var(--mono); text-anchor: middle; transition: fill .4s; } .hff-bar.on text { fill: #e6edf3; }
  .hff-sl { fill: #9198a1; font: 500 16px var(--mono); }
  .hff-cell { fill: #30363d; transition: fill .3s; } .hff-cell.on { fill: #ab7df8; } .hff-cell.core.on { fill: #d2a8ff; }
  .hff-gate line { stroke: #3d444d; stroke-width: 3; stroke-dasharray: 6 6; transition: stroke .3s; }
  .hff-gate text { fill: #6e7681; font: 600 17px var(--mono); text-anchor: middle; transition: fill .3s; }
  .hff-gate.on line { stroke: #d29922; } .hff-gate.on text { fill: #e3b341; } .hff-gate.hit line { filter: drop-shadow(0 0 8px #d29922); }
  .hff-cand { opacity: 0; transition: opacity .35s; } .hff-cand.on { opacity: 1; }
  .hff-cand rect { fill: #151b23; stroke: #ab7df8; stroke-width: 2; transition: stroke .3s; }
  .hff-cand text { fill: #e6edf3; font: 500 17px var(--mono); text-anchor: middle; }
  .hff-cand .x { fill: #f85149; font: 700 22px var(--mono); opacity: 0; }
  .hff-cand.dead { opacity: .5; } .hff-cand.dead rect { stroke: #f85149; } .hff-cand.dead text { fill: #ff7b72; } .hff-cand.dead .x { opacity: 1; }
  .hff-cand.hit rect { stroke: #3fb950; filter: drop-shadow(0 0 12px #3fb950); } .hff-cand.hit text { fill: #7ee787; }
  .hff-svg .sdd-stamp.hff-noop { fill: #3fb950; text-anchor: middle; }
  .hff-svg .hff-nobs { fill: #6e7681; font-size: 15px; text-anchor: middle; }
  .dhm.hff-m { left: 160px; width: 1500px; gap: 30px; align-items: center; top: 862px; } .hff-m .dhm-k { gap: 30px; } .hff-m .dhm-k b.g { color: #79c0ff; }
  .hff-ac.ac { padding: 0; border: 0; background: none; flex-direction: row; align-items: flex-end; gap: 16px; }
  .hff-ac .ac-cap { flex-direction: column-reverse; align-items: flex-start; gap: 8px; font-size: 13px; }
  .hff-ac .ac-c.fail:not(.off) { fill: none; stroke: #8b949e; stroke-width: 1.5; stroke-dasharray: 3 2; }
  .hff-ac .ac-c.sup:not(.off) { fill: none; stroke: #ffa657; stroke-width: 2.5; }
  .hff-ac .ac-c.hot { filter: drop-shadow(0 0 4px #4493f8); }
  .hff-88 { fill: #f0f6fc; opacity: 0; transition: opacity .3s; pointer-events: none; } .hff-88.on { opacity: 1; }
  .hff-lg { display: flex; flex-direction: column; gap: 7px; font: 500 14px/1 var(--mono); color: #9198a1; white-space: nowrap; }
  .hff-lg b { font: 600 15px/1.1 var(--mono); color: #f0f6fc; letter-spacing: .02em; margin-bottom: 3px; }
  .hff-lg span { display: flex; align-items: center; gap: 8px; }
  .hff-lg i { width: 11px; height: 11px; border-radius: 2px; box-sizing: border-box; flex: none; }
  .hff-lg .fix { background: #4493f8; } .hff-lg .sup { border: 2.5px solid #ffa657; } .hff-lg .fail { border: 1.5px dashed #8b949e; } .hff-lg .q { background: #262c36; }
  .hff-lg .c88 { background: radial-gradient(circle, #f0f6fc 0 3px, #4493f8 3.5px); }
  .qga-src rect { fill: #151b23; stroke: #3d444d; stroke-width: 2; transition: stroke .3s, filter .3s; }
  .qga-src text { fill: #9198a1; font: 500 17px var(--mono); text-anchor: middle; transition: fill .3s; }
  .qga-src.on rect { stroke: #ab7df8; filter: drop-shadow(0 0 8px #8957e566); } .qga-src.on text { fill: #e6edf3; }
  .qga-fate { fill: #ff7b72; font: 600 15px var(--mono); text-anchor: end; opacity: 0; transition: opacity .3s; } .qga-fate.on { opacity: 1; } .qga-fate.g { fill: #3fb950; font-size: 18px; }
  .qga-gate rect { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; transition: stroke .3s, filter .3s; }
  .qga-gate text { fill: #6e7681; font: 500 19px var(--mono); transition: fill .3s; } .qga-gate .v { text-anchor: end; font-weight: 700; }
  .qga-gate.ok rect { stroke: #3fb950; } .qga-gate.ok text { fill: #e6edf3; } .qga-gate.ok .v { fill: #3fb950; }
  .qga-gate.no rect { stroke: #f85149; filter: drop-shadow(0 0 10px #da363399); } .qga-gate.no text { fill: #e6edf3; } .qga-gate.no .v { fill: #ff7b72; }
  .qga-svg .sdd-stamp.qga-skip { fill: #ff7b72; text-anchor: middle; }
  .qga-row { opacity: 0; transition: opacity .3s; } .qga-row.on { opacity: 1; }
  .qga-row rect { fill: #ab7df8; opacity: .45; transition: opacity .3s, fill .3s; }
  .qga-row text { fill: #c9d1d9; font: 500 18px var(--mono); } .qga-row .n { text-anchor: end; fill: #9198a1; }
  .qga-row.hit rect { fill: #3fb950; opacity: .9; } .qga-row.hit text { fill: #f0f6fc; }
  .qga-m { width: 1420px; } .qga-m .dhm-k { gap: 30px; }
  .qga-tl .p { fill: #6e7681; }
  .qga-tl .k { fill: none; stroke: #d29922; stroke-width: 2; } .qga-tl .kt { fill: #e3b341; font: 600 13px var(--mono); text-anchor: middle; }
  .mdt-frame { fill: #0d1117; stroke: #3d444d; stroke-width: 3; transition: stroke .4s, filter .4s; }
  .mdt-dev.on .mdt-frame { stroke: #ab7df8; filter: drop-shadow(0 0 10px #8957e566); }
  .mdt-dev.ok .mdt-frame { stroke: #3fb950; filter: drop-shadow(0 0 14px #238636aa); }
  .mdt-dev.bad .mdt-frame { stroke: #f85149; filter: drop-shadow(0 0 16px #da363399); }
  .mdt-stand { fill: #3d444d; }
  .mdt-hdr { fill: #161b22; } .mdt-logo { fill: #8957e5; } .mdt-hero { fill: #ab7df8; opacity: .75; } .mdt-txt { fill: #30363d; }
  .mdt-card { fill: #151b23; stroke: #30363d; stroke-width: 1.5; }
  .mdt-nav { fill: #6e7681; transition: fill .3s, opacity .4s; } .mdt-dev.bad .mdt-nav.ov { fill: #f85149; }
  .mdt-burger { stroke: #c9d1d9; stroke-width: 3; stroke-linecap: round; transition: opacity .4s; }
  .mdt-burger.alt { opacity: 0; } .mdt-dev.fixed .mdt-burger.alt { opacity: 1; } .mdt-dev.fixed .mdt-nav { opacity: 0; }
  .mdt-ov { fill: none; stroke: #f85149; stroke-width: 2; stroke-dasharray: 6 5; opacity: 0; transition: opacity .3s; }
  .mdt-ov.on { opacity: 1; } .mdt-dev.fixed .mdt-ov { opacity: 0; }
  .mdt-lbl { fill: #9198a1; font: 600 18px var(--mono); text-anchor: middle; } .mdt-dev.on .mdt-lbl { fill: #e6edf3; }
  .mdt-b { opacity: 0; transition: opacity .3s; } .mdt-b.on { opacity: 1; }
  .mdt-b circle { fill: #0d1117; stroke-width: 3; } .mdt-b text { font: 700 22px var(--mono); text-anchor: middle; }
  .mdt-b.g circle { stroke: #3fb950; filter: drop-shadow(0 0 8px #3fb950); } .mdt-b.g text { fill: #3fb950; }
  .mdt-b.r circle { stroke: #f85149; filter: drop-shadow(0 0 8px #f85149); } .mdt-b.r text { fill: #f85149; }
  .mdt-svg .sdd-stamp.g { fill: #3fb950; }
  .mdm-tl .s { fill: #3fb950; } .mdm-tl .p { fill: #ab7df8; } .mdm-tl .o { fill: #79c0ff; } .mdm-tl .x { fill: #6e7681; }
  .mdm-tl tspan.s, .mdm-tl tspan.p { font-weight: 700; }
  .ftl-t { position: absolute; left: 200px; top: 318px; width: 1058px; font-family: var(--mono); }
  .ftl-r { display: grid; grid-template-columns: 330px 380px 86px 92px 110px 48px; align-items: center; height: 54px; font: 500 19px/1 var(--mono); color: #c9d1d9; }
  .ftl-r.hd { height: 34px; font-size: 14px; letter-spacing: .08em; text-transform: uppercase; color: #6e7681; }
  .ftl-r.cut { border-top: 2px dashed #3d444d; }
  .ftl-r > :nth-child(n+3) { text-align: right; }
  .ftl-r .p { font-weight: 700; color: #f0f6fc; } .ftl-r .p.g { color: #3fb950; } .ftl-r .p.x { color: #6e7681; }
  .ftl-r .n { color: #6e7681; font-size: 16px; }
  .ftl-r .c { color: #ab7df8; font-weight: 700; } .ftl-r .c.z { color: #484f58; font-weight: 500; }
  .ftl-bar { height: 22px; border-radius: 4px; background: #21262d; display: flex; overflow: hidden; }
  .ftl-bar b { width: var(--w); background: #3fb950; transform-origin: left; }
  .active .ftl-bar b { animation: ftl-grow .7s cubic-bezier(.2,.9,.2,1) both; animation-delay: calc(.4s + var(--i) * 90ms); }
  @keyframes ftl-grow { from { transform: scaleX(0); } }
  .ftl-cards { position: absolute; left: 1300px; top: 318px; width: 520px; display: flex; flex-direction: column; gap: 26px; }
  .ftl-r > .ftl-evb { justify-self: end; } .ftl-card > .ftl-evb { position: absolute; right: 12px; top: 12px; } .ftl-card h4 { padding-right: 32px; }
  .ftl-card { position: relative; border: 2px solid #30363d; border-radius: 12px; background: #151b23; padding: 22px 26px; font: 500 18px/1.35 var(--mono); color: #c9d1d9; }
  .active .ftl-card { animation: rise .8s cubic-bezier(.2,.9,.2,1) both; animation-delay: calc(1.2s + var(--i) * .5s); }
  .ftl-card.g { border-color: #238636; box-shadow: 0 0 24px #23863633; } .ftl-card.x { opacity: .78; }
  .ftl-card h4 { margin: 0 0 14px; font: 600 22px/1.25 var(--sans); color: #f0f6fc; }
  .ftl-card p { margin: 6px 0 0; color: #9198a1; } .ftl-card p b { color: #ab7df8; } .ftl-card p.no b { color: #6e7681; }
  .ftl-card .s { display: inline-block; margin-top: 16px; padding: 6px 14px; border-radius: 999px; font-weight: 700; font-size: 17px; }
  .ftl-card.g .s { background: #8957e5; color: #fff; } .ftl-card.x .s { background: #30363d; color: #9198a1; }
  .ftl-ill { font: 500 13px var(--mono); letter-spacing: .08em; text-transform: uppercase; color: #6e7681; }
  .ddr-lbl { fill: #9198a1; font: 600 20px var(--mono); text-anchor: middle; transition: fill .4s; } .fm-out.on + .ddr-lbl { fill: #3fb950; }
  .ddm-tl rect { fill: #ab7df8; } .ddm-tl rect.h { fill: #ab7df877; }
  .ddm-tl .v { fill: #c9d1d9; font: 600 13px var(--mono); text-anchor: middle; }
  .ppx-pc { fill: #1f6feb; } .ppx-sc { fill: #9198a1; font: italic 500 19px var(--sans); text-anchor: middle; }
  .ppx-svg .sdd-ln.drop { fill: #ff7b72; font-weight: 700; } .ppx-svg .sdd-ln.up { fill: #3fb950; font-weight: 700; }
  .ppx-doc { opacity: .35; transition: opacity .4s; } .ppx-doc.on { opacity: 1; }
  .ppx-dt { fill: #e6edf3; font: 600 20px var(--mono); }
  .ppx-frame { fill: #0d1117; stroke: #3d444d; stroke-width: 2; } .ppx-doc.on .ppx-frame { stroke: #ab7df8; filter: drop-shadow(0 0 10px #8957e566); }
  .ppx-ln { fill: #30363d; }
  .ppx-hide { fill: #010409; opacity: 0; transition: opacity .5s; } .ppx-hide.on { opacity: .82; }
  .ppx-rule { transition: transform 1.2s cubic-bezier(.2,.9,.2,1); } .ppx-rule.fixed { transform: translateY(-213px); }
  .ppx-rule rect { fill: #161b22; stroke: #d29922; stroke-width: 2; transition: stroke .4s; } .ppx-rule text { fill: #e3b341; font: 600 17px var(--mono); text-anchor: middle; }
  .ppx-rule.bad rect { stroke: #f85149; stroke-dasharray: 6 5; } .ppx-rule.fixed rect { stroke: #3fb950; filter: drop-shadow(0 0 10px #3fb950); } .ppx-rule.fixed text { fill: #7ee787; }
  .ppx-cut { stroke: #f85149; stroke-width: 3; stroke-dasharray: 10 6; opacity: .25; transition: opacity .3s; } .ppx-cut.on { opacity: 1; filter: drop-shadow(0 0 6px #f85149); }
  .ppx-cl { fill: #ff7b72; font: 700 20px var(--mono); opacity: 0; transition: opacity .3s; } .ppx-cl.on { opacity: 1; }
  .ppx-an { fill: #9198a1; font: 500 18px var(--mono); opacity: 0; transition: opacity .4s; } .ppx-an.r { fill: #ff7b72; } .ppx-an.on { opacity: 1; }
  .ppx-svg .sdd-stamp.ppx-st { text-anchor: start; font-size: 18px; fill: #ff7b72; } .ppx-svg .sdd-stamp.ppx-st.g { fill: #3fb950; }
  .ppx-tl .g { fill: #3fb950; } .ppx-tl .o { fill: #79c0ff; } .ppx-tl .x { fill: #6e7681; } .ppx-tl tspan.g { font-weight: 700; }
  .dg-svg { left: 110px; top: 280px; width: 1700px; height: 586px; }
  .dg-svg .fm-wire.g { stroke: #3fb950; stroke-dasharray: 10 8; } .dg-svg .mra-l.g { fill: #3fb950; }
  .dg-band { fill: #ffffff06; }
  .dg-mic { opacity: .5; transition: opacity .3s; }
  .dg-mic.on { opacity: 1; }
  .dg-ring { fill: none; stroke: #4493f8; stroke-width: 3; opacity: 0; transform-box: fill-box; transform-origin: center; }
  .dg-mic.on .dg-ring { animation: dg-ring 1.2s ease-out infinite; }
  @keyframes dg-ring { from { opacity: .8; transform: scale(1); } to { opacity: 0; transform: scale(1.7); } }
  .dg-hd { fill: #9198a1; font: 600 16px var(--mono); letter-spacing: .1em; }
  .dg-raw { fill: #f0883e; font: 600 26px var(--mono); }
  .dg-miss { fill: #f85149; font: 500 17px var(--mono); }
  .dg-card { fill: #0d1117d9; stroke: #3d444d; stroke-width: 2; transition: all .3s; }
  .dg-dict.on .dg-card { stroke: var(--c); filter: drop-shadow(0 0 14px var(--c)); }
  .dg-row text, .dg-new text { fill: #6e7681; font: 500 20px var(--mono); transition: fill .3s; }
  .dg-row .dg-id { fill: #9198a1; }
  .dg-row rect { fill: transparent; stroke: transparent; stroke-width: 2; transition: all .3s; }
  .dg-row.pick rect { fill: #4493f814; stroke: #4493f8; filter: drop-shadow(0 0 10px #4493f866); }
  .dg-row.pick text { fill: #f0f6fc; } .dg-row.pick .dg-id { fill: #3fb950; }
  .dg-new { opacity: 0; transition: opacity .5s; }
  .dg-new.on { opacity: 1; }
  .dg-new rect { fill: #3fb95014; stroke: #3fb950; stroke-width: 2; stroke-dasharray: 6 5; }
  .dg-new text { fill: #f0f6fc; } .dg-new .dg-id { fill: #3fb950; }
  .dg-ident { opacity: 0; fill: #3fb950; font: 600 22px var(--mono); transition: opacity .4s; }
  .dg-ident.on { opacity: 1; } .dg-ident .dg-k { fill: #9198a1; }
  .dg-term .dg-tb { fill: #010409; }
  .dg-term .dg-tl { opacity: 0; transition: opacity .3s .25s; }
  .dg-term.on .dg-tl { opacity: 1; }
  .dg-cmd { fill: #f0f6fc; font: 500 22px var(--mono); }
  .dg-hit { fill: #3fb950; font: 600 22px var(--mono); }
  .dg-chip text { fill: #f0f6fc; font: 600 20px var(--mono); text-anchor: middle; }
  .dg-chip .dg-old { fill: #f85149; text-decoration: line-through; } .dg-chip .dg-nn { fill: #3fb950; }
  .dg-cap { fill: #9198a1; font: 500 16px var(--mono); letter-spacing: .06em; text-anchor: middle; }
  .sfl-svg { left: 150px; top: 300px; width: 1620px; height: 648px; }
  .sfl-svg .mra-l.sfl-ol { opacity: 0; } .sfl-svg .fm-wire.hot + .mra-l.sfl-ol { opacity: 1; }
  .sfl-box { opacity: .6; transition: opacity .4s; } .sfl-box.on { opacity: 1; }
  .sfl-card { fill: #0d1117e8; stroke: #3d444d; stroke-width: 2; transition: stroke .4s; }
  .sfl-box.on .sfl-card { stroke: #ab7df8; filter: drop-shadow(0 0 10px #8957e566); }
  .sfl-title { fill: #9198a1; font: 500 15px var(--mono); letter-spacing: .08em; }
  .sfl-row { opacity: .45; transition: opacity .3s; } .sfl-row.seen { opacity: 1; }
  .sfl-row text { fill: #c9d1d9; font: 500 17px var(--mono); }
  .sfl-row circle { fill: #3d444d; transition: fill .3s; } .sfl-row.seen circle { fill: #3fb950; }
  .sfl-row.seen.bad circle { fill: #f85149; filter: drop-shadow(0 0 6px #f85149); } .sfl-row.seen.bad text { fill: #ff7b72; }
  .sfl-row .ok { fill: #3fb950; } .sfl-row .ko { fill: #f85149; } .sfl-row .ed { fill: #d29922; }
  .sfl-badge { fill: #ff7b72; font: 600 17px var(--mono); opacity: 0; transition: opacity .4s; } .sfl-badge.on { opacity: 1; }
  .sfl-scan { opacity: 0; } .sfl-scan line { stroke: #c297ff; stroke-width: 3; filter: drop-shadow(0 0 8px #ab7df8); }
  .sfl-rule { fill: #ff7b72; font: 600 18px var(--mono); }
  .sfm { position: absolute; left: 1160px; top: 62px; width: 660px; padding: 12px 20px 10px; border: 2px solid #3d444d; border-radius: 12px; background: #0d1117e0; font-family: var(--mono); opacity: 0; }
  .active .sfm { animation: settle .8s .5s both; }
  .sfm-t { color: #ab7df8; font-size: 15px; letter-spacing: .04em; white-space: nowrap; }
  .sfm-k { display: flex; gap: 14px; margin: 8px 0 6px; }
  .sfm-k div { flex: 1; color: #9198a1; font-size: 13px; line-height: 1.3; }
  .sfm-k b { display: block; color: #f0f6fc; font: 700 36px var(--sans); line-height: 1; }
  .sfm-k em { color: #3fb950; font-style: normal; }
  .sfm-m { display: flex; align-items: flex-end; gap: 8px; height: 40px; }
  .sfm-m div { flex: 1; display: flex; flex-direction: column; justify-content: flex-end; align-items: center; height: 100%; color: #6e7681; font-size: 12px; }
  .sfm-m i { display: block; width: 100%; background: linear-gradient(#ab7df8, #8957e5); border-radius: 3px 3px 0 0; }
  .sfm-c { margin-top: 6px; color: #6e7681; font-size: 12.5px; white-space: nowrap; }
  .pm-src { color: #79c0ff; text-decoration: underline; text-decoration-thickness: 2px; text-underline-offset: 6px; }
  .pm-src:hover { color: #f0f6fc; }
  .gf-row a text { fill: #79c0ff; text-decoration: underline; }
  .gf-row a:is(:hover, :focus-visible) text { fill: #f0f6fc; }
  .pm-tabs { position: absolute; left: 110px; top: 262px; display: flex; gap: 20px; opacity: 0; }
  .active .pm-tabs { animation: settle .6s .3s both; }
  .pm-tab { display: flex; align-items: center; gap: 16px; width: 560px; padding: 16px 22px; border: 2px solid #3d444d; border-radius: 14px; background: #0d1117d0; color: #9198a1; text-align: left; cursor: pointer; font: inherit; transition: border-color .3s, background .3s, color .3s, box-shadow .3s; }
  .pm-tab:hover { border-color: #6e7681; color: #f0f6fc; }
  .pm-tab:focus-visible { outline: 3px solid #4493f8; outline-offset: 3px; }
  .pm-tab i { flex: none; display: grid; place-items: center; width: 44px; height: 44px; border-radius: 50%; border: 2px solid currentColor; font: 600 20px var(--mono); font-style: normal; }
  .pm-tab b { display: block; font: 600 28px/1.15 var(--sans); }
  .pm-tab em { display: block; margin-top: 4px; font: normal 16px var(--mono); color: #6e7681; }
  .pm-tab.on { border-color: #79c0ff; background: #161b22f0; color: #f0f6fc; box-shadow: 0 0 30px #79c0ff40; }
  .pm-tab.on i { color: #79c0ff; }
  .pm-flow { position: absolute; left: 110px; top: 400px; width: 1700px; display: grid; grid-template-columns: repeat(4, 1fr); column-gap: 56px; }
  .pm-st { position: relative; height: 126px; padding: 16px 20px; border: 2px solid #3d444d; border-radius: 14px; background: #0d1117d0; transition: border-color .3s, box-shadow .3s, background .3s; }
  .pm-st + .pm-st::before { content: ""; position: absolute; left: -54px; top: 50%; width: 46px; height: 2px; background: #3d444d; transition: background .3s; }
  .pm-st + .pm-st::after { content: ""; position: absolute; left: -14px; top: calc(50% - 6px); border: 7px solid transparent; border-left-color: #3d444d; border-right: 0; transition: border-color .3s; }
  .pm-st small { display: flex; align-items: center; gap: 10px; font: 500 14px var(--mono); letter-spacing: .12em; color: #6e7681; }
  .pm-st svg { width: 22px; height: 22px; fill: #6e7681; transition: fill .3s; }
  .pm-st b { display: block; margin-top: 12px; color: #f0f6fc; font: 600 27px/1.15 var(--sans); }
  .pm-st em { display: block; margin-top: 6px; color: #9198a1; font: normal 16px/1.25 var(--mono); }
  .pm-st.k1 b { font-family: var(--mono); font-size: 25px; color: #c297ff; }
  .pm-st.lit { border-color: var(--c); background: #161b22f0; box-shadow: 0 0 28px color-mix(in srgb, var(--c) 40%, transparent); }
  .pm-st.lit small { color: var(--c); }
  .pm-st.lit svg { fill: var(--c); }
  .pm-st.lit::before { background: var(--c); }
  .pm-st.lit::after { border-left-color: var(--c); }
  .pm-doc { position: absolute; left: 110px; top: 580px; width: 1050px; height: 420px; padding: 22px 28px; border: 2px solid #3d444d; border-radius: 14px; background: #0d1117e8; }
  .pm-doc-h { display: flex; align-items: center; gap: 12px; padding-bottom: 14px; border-bottom: 1px solid #21262d; color: #f0f6fc; font: 600 26px var(--sans); }
  .pm-doc-h svg { width: 28px; height: 28px; fill: #3fb950; }
  .pm-doc-h .pm-when { margin-left: auto; color: #6e7681; font: 15px var(--mono); }
  .pm-ln { display: grid; grid-template-columns: 34px 270px 1fr; align-items: baseline; padding: 11px 0; border-bottom: 1px solid #161b22; color: #9198a1; font: 21px var(--mono); opacity: 0; transform: translateX(-12px); transition: opacity .35s, transform .35s; }
  .pm-ln.on { opacity: 1; transform: none; }
  .pm-ln i { font-style: normal; font-weight: 700; }
  .pm-ln b { color: #f0f6fc; font: 600 22px var(--sans); }
  .pm-ln.ok i { color: #3fb950; } .pm-ln.bad i, .pm-ln.bad b { color: #f85149; } .pm-ln.warn i { color: #d29922; } .pm-ln.hl b { color: #79c0ff; }
  .pm-idea { position: absolute; left: 1210px; top: 580px; width: 600px; height: 420px; padding: 26px 30px; border: 2px solid #3d444d; border-radius: 14px; background: #0d1117e0; }
  .pm-idea small { font: 500 15px var(--mono); letter-spacing: .12em; color: #79c0ff; }
  .pm-idea b { display: block; margin-top: 18px; color: #f0f6fc; font: 700 44px/1.1 var(--display); }
  .pm-idea p { margin: 20px 0 0; color: #9198a1; font: 22px/1.4 var(--sans); }
  .pm-cap { position: absolute; left: 110px; right: 100px; bottom: 34px; color: #6e7681; font: 15px var(--mono); }
  .ao-svg { left: 150px; top: 300px; width: 1620px; height: 648px; }
  .ao-run .sfl-card { transition: stroke .4s, filter .4s; }
  .ao-run.bad .sfl-card { stroke: #f85149; filter: drop-shadow(0 0 10px #f8514966); }
  .ao-run.good .sfl-card { stroke: #3fb950; filter: drop-shadow(0 0 14px #3fb95088); }
  .ao-h { fill: #f0f6fc; font: 700 24px var(--sans); }
  .ao-stat { font: 600 18px var(--mono); fill: #9198a1; } .ao-stat.ko { fill: #ff7b72; } .ao-stat.ok { fill: #3fb950; }
  .ao-k { fill: #9198a1; font: 500 16px var(--mono); }
  .ao-sc { font: 600 16px var(--mono); text-anchor: end; } .ao-sc.ok { fill: #3fb950; } .ao-sc.ko { fill: #ff7b72; }
  .ao-hrow rect { fill: transparent; stroke: transparent; transition: fill .3s, stroke .3s; } .ao-pick.on rect { fill: #f8514922; stroke: #f85149; } .ao-pick.on .ao-k { fill: #f0f6fc; }
  .ao-v { fill: #e6edf3; font: 600 18px var(--mono); text-anchor: end; }
  .ao-run.good .ao-v { fill: #3fb950; }
  .ao-delta { fill: #3fb950; font: 700 18px var(--mono); opacity: 0; transition: opacity .4s; } .ao-delta.on { opacity: 1; }
  .ao-svg .sfl-row text.cmd { fill: #f0f6fc; } .ao-svg .sfl-row text.dl { fill: #79c0ff; }
  .ao-diff text { font: 500 16px var(--mono); white-space: pre; }
  .ao-diff .add rect { fill: #2ea04326; } .ao-diff .add text { fill: #3fb950; }
  .ao-diff .ctx text { fill: #9198a1; } .ao-diff .ok text { fill: #3fb950; font-weight: 700; }
  .ao-bar { fill: #3d444d; transition: fill .3s; }
  .ao-bar.seen.m { fill: #8957e5; } .ao-bar.seen.t { fill: #1f6feb; } .ao-bar.seen.x { fill: #f85149; } .ao-bar.seen.r, .ao-bar.seen.f { fill: #d29922; }
  .ao-leg { font: 500 14px var(--mono); }
  .ao-axis { stroke: #3d444d; stroke-width: 2; }
  .ao .slide-head h2 { --lg: #e3b341; }
  .ao .ao-svg .sfl-row .ok, .ao .ao-stat.ok, .ao .ao-sc.ok, .ao .ao-run.good .ao-v, .ao .ao-delta, .ao .ao-diff .add text, .ao .ao-diff .ok text { fill: #79c0ff; }
  .ao .ao-svg .sfl-row .ko, .ao .ao-stat.ko, .ao .ao-sc.ko { fill: #ffa657; }
  .ao .ao-run.bad .sfl-card { stroke: #db6d28; filter: drop-shadow(0 0 10px #db6d2855); }
  .ao .ao-run.good .sfl-card { stroke: #4493f8; filter: drop-shadow(0 0 14px #4493f855); }
  .ao .ao-pick.on rect { fill: #db6d2822; stroke: #db6d28; }
  .ao .ao-diff .add rect { fill: #4493f81f; }
  .ao .ao-bar.seen.x { fill: #db6d28; }
  .tes .slide-head h2 { --lg: #e3b341; }
  .tes-svg { position: absolute; left: 110px; top: 292px; width: 1700px; height: 660px; overflow: visible; font-family: var(--sans); }
  .tes-ax { stroke: #3d444d; stroke-width: 2; }
  .tes-axl { fill: #9198a1; font: 500 15px var(--mono); letter-spacing: .08em; }
  .tes-ill { fill: #e3b341; font: 600 15px var(--mono); letter-spacing: .08em; }
  .tes-zone { fill: #db6d2814; stroke: #db6d28; stroke-width: 1.5; stroke-dasharray: 6 6; opacity: 0; transition: opacity .5s; }
  .tes-zone.ok { fill: #4493f814; stroke: #4493f8; stroke-dasharray: none; }
  .tes-zt { opacity: 0; transition: opacity .5s; }
  .tes-zone.on, .tes-zt.on { opacity: 1; }
  .tes-zh { fill: #ffa657; font: 700 18px var(--mono); letter-spacing: .08em; }
  .tes-zi { fill: #c9d1d9; font: 500 15px var(--mono); }
  .tes-zh.ok { fill: #79c0ff; } .tes-zi.ok { fill: #79c0ff; }
  .tes-curve { fill: none; stroke: #e3b341; stroke-width: 5; stroke-linecap: round; }
  .tes-ghost { fill: #e3b34155; }
  .tes-dot { fill: #e3b341; stroke: #0d1117; stroke-width: 4; }
  .tes-dot.ok { fill: #4493f8; }
  .tes-ring { fill: none; stroke: #3d444d; stroke-width: 3; stroke-dasharray: 4 8; }
  .tes-arc { fill: none; stroke: #e3b341; stroke-width: 5; stroke-linecap: round; }
  .tes-node circle { fill: #0d1117; stroke: #3d444d; stroke-width: 3; transition: stroke .3s, fill .3s; }
  .tes-node text { fill: #9198a1; font: 600 17px var(--mono); transition: fill .3s; }
  .tes-node.on circle { stroke: #e3b341; fill: #e3b34133; } .tes-node.on text { fill: #f0f6fc; }
  .tes-it { fill: #f0f6fc; font: 700 34px var(--mono); text-anchor: middle; }
  .tes-its { fill: #9198a1; font: 500 12px var(--mono); letter-spacing: .06em; text-anchor: middle; }
  .tes-f { font: 500 17px var(--mono); text-anchor: middle; fill: #c9d1d9; }
  .tes-f.a { fill: #ffa657; } .tes-f.ok { fill: #79c0ff; font-weight: 700; }
  .tes-ex { opacity: 0; transition: opacity .6s; } .tes-ex.on { opacity: 1; }
  .tes-ex .sfl-card { stroke: #4493f8; }
  .tes-tag { fill: #79c0ff; font: 600 15px var(--mono); letter-spacing: .08em; }
  .tes-big { fill: #f0f6fc; font: 800 84px var(--display); font-variation-settings: "wght" 800, "wdth" var(--wdth); }
  .tes-unit { fill: #79c0ff; font: 600 24px var(--mono); }
  .tes-d { fill: #e6edf3; font: 500 21px var(--sans); }
  .tes-s { fill: #9198a1; font: 500 16px var(--mono); }
  .tes-cut text { fill: #ffa657; font: 600 16px var(--mono); text-decoration: line-through; }
  .tes-cut rect { fill: #db6d281a; stroke: #db6d28; stroke-width: 1.5; stroke-dasharray: 5 4; }
  .tes-src { fill: #9198a1; font: 500 15px var(--mono); }
  .tes-msg { position: absolute; left: 110px; right: 110px; bottom: 44px; font: 700 54px/1 var(--display); font-variation-settings: "wght" 700, "wdth" var(--wdth); color: #f0f6fc; opacity: 0; transform: translateY(16px); transition: opacity .6s, transform .6s; }
  .tes-msg b { color: #79c0ff; font-weight: inherit; }
  .tes-msg.on { opacity: 1; transform: none; }
  .mc-sub { fill: #f0f6fc; font: 600 20px var(--mono); text-anchor: middle; }
  .mc-eng { fill: #9198a1; font: 500 17px var(--mono); text-anchor: middle; }
  .mc-cap { fill: #9198a1; font: 500 16px var(--mono); text-anchor: middle; }
  .mc-call rect { fill: transparent; stroke: transparent; transition: fill .3s, stroke .3s; } .mc-call.on rect { fill: #8957e522; stroke: #ab7df8; }
  .sfl-row .mc-v { fill: #c297ff; font: 600 15px var(--mono); letter-spacing: .08em; }
  .mc-chip rect { fill: #161b22; stroke: #3d444d; stroke-width: 2; transition: all .3s; }
  .mc-chip .mc-n { fill: #c9d1d9; font: 600 20px var(--mono); } .mc-chip .mc-d { fill: #9198a1; font: 500 14px var(--mono); text-anchor: end; }
  .mc-chip.on rect { fill: #8957e533; stroke: #ab7df8; filter: drop-shadow(0 0 12px #ab7df8); } .mc-chip.on .mc-n { fill: #f0f6fc; }
  .mc-sel { fill: transparent; stroke: transparent; stroke-width: 2; transition: fill .3s, stroke .3s; } .mc-run.sel .mc-sel { fill: #ab7df81a; stroke: #ab7df8; }
  .mc-id { fill: #e6edf3; font: 600 17px var(--mono); } .mc-tag { font: 500 15px var(--mono); }
  .mc-tag.e0 { fill: #c297ff; } .mc-tag.e1 { fill: #f0883e; } .mc-tag.e2 { fill: #3fb950; }
  .mc-tok { fill: #e6edf3; font: 600 16px var(--mono); text-anchor: end; opacity: 0; transition: opacity .3s; } .mc-run.seen .mc-tok { opacity: 1; }
  .sfl-row.mc-find { opacity: 0; } .sfl-row.mc-find.seen { opacity: 1; } .mc-find .k { fill: #9198a1; }
  /* --- deterministic ops --- */
  .dto .slide-head h2 { --lg: #e3b341; font-size: 80px; }
  .dto .mra-lane.on { fill: #f0f6fc; }
  .dto-band { fill: #d2992214; stroke: #d29922; stroke-width: 2; stroke-dasharray: 8 6; opacity: 0; transition: opacity .5s; } .dto-band.on { opacity: 1; }
  .dto-sec rect { fill: transparent; stroke: #3d444d; stroke-width: 2; stroke-dasharray: 6 6; transition: all .4s; }
  .dto-sec text { fill: #9198a1; font: 600 15px var(--mono); letter-spacing: .08em; }
  .dto-sec.det.on rect { fill: #1f6feb14; stroke: #4493f8; stroke-dasharray: none; filter: drop-shadow(0 0 10px #1f6feb66); } .dto-sec.det.on text { fill: #79c0ff; }
  .dto-sec.ag.on rect { fill: #8957e514; stroke: #ab7df8; stroke-dasharray: none; } .dto-sec.ag.on text { fill: #c297ff; }
  .dto-row { transition: transform 1s cubic-bezier(.5,0,.2,1); }
  .dto-row rect { fill: #161b22; stroke: #3d444d; stroke-width: 2; transition: fill .3s, stroke .3s; }
  .dto-row .c { fill: #e6edf3; font: 500 16px var(--mono); opacity: 0; transition: opacity .5s .35s; }
  .dto-row .p { fill: #d1d7e0; font: 500 17px var(--sans); transition: opacity .35s; }
  .dto-row.det .c { opacity: 1; } .dto-row.det .p { opacity: 0; transition-delay: 0s; }
  .dto-file { opacity: 0; transition: opacity .6s .6s; } .dto-file.on { opacity: 1; }
  .dto-file rect { fill: #1f6feb14; stroke: #4493f8; stroke-width: 1.5; stroke-dasharray: 5 4; }
  .dto-file .fp { fill: #79c0ff; font: 600 15px var(--mono); } .dto-file .fj { fill: #9198a1; font: 500 14px var(--mono); } .dto-file .tg { fill: #79c0ff; font: 600 13px var(--mono); text-anchor: end; letter-spacing: .06em; }
  .dto-dial { position: absolute; left: 1240px; top: 44px; width: 620px; height: 250px; overflow: visible; font-family: var(--sans); }
  .dto-dial .tk { stroke: #0d1117; stroke-width: 3; } .dto-dial .tk.mj { stroke-width: 4; }
  .dto-dial .gh { opacity: 0; transition: opacity .5s; } .dto-dial .gh.on { opacity: .45; }
  .dto-dial .end { font: 600 14px var(--mono); letter-spacing: .08em; text-anchor: middle; } .dto-dial .sub { fill: #9198a1; font: 500 14px var(--sans); text-anchor: middle; }
  .dto-dial .rv { fill: #f0f6fc; font: 700 44px var(--display); text-anchor: middle; } .dto-dial .rl { fill: #9198a1; font: 600 14px var(--mono); text-anchor: middle; letter-spacing: .1em; }
  .dto-row .tg { font: 600 13px var(--mono); text-anchor: end; letter-spacing: .06em; fill: #c297ff; }
  .dto-row.hot rect { stroke: #d29922; fill: #d2992218; } .dto-row.hot .tg { fill: #d29922; }
  .dto-row.det rect { stroke: #4493f8; fill: #1f6feb22; } .dto-row.det .tg { fill: #79c0ff; }
  .dto-b { fill: #8957e5; opacity: 0; transition: opacity .2s, fill .3s; } .dto-b.seen { opacity: 1; } .dto-b.rep { fill: #d29922; }
  .dto-id { fill: #d1d7e0; font: 600 17px var(--mono); }
  .dto-lab { font: 600 14px var(--mono); letter-spacing: .06em; text-anchor: middle; }
  .dto-pop { opacity: 0; transition: opacity .5s; } .dto-pop.on { opacity: 1; }
  .dto-f1 { fill: #e3b341; font: 600 19px var(--mono); } .dto-f2 { fill: #f0f6fc; font: 600 19px var(--mono); } .dto-f3 { fill: #9198a1; font: 500 16px var(--mono); }
  .dto-tag rect { fill: #d2992222; stroke: #d29922; stroke-width: 1.5; } .dto-tag text { fill: #e3b341; font: 700 13px var(--mono); letter-spacing: .12em; text-anchor: middle; }
  .dto-mlab { fill: #9198a1; font: 500 16px var(--mono); }
  .dto-mv { fill: #f0f6fc; font: 700 20px var(--mono); }
  .dto-q { fill: #9198a1; font: 700 22px var(--mono); }
  .dto-big { fill: #e3b341; font: 700 64px var(--display); text-anchor: middle; opacity: 0; transition: opacity .5s; } .dto-big.on { opacity: 1; }
  .dto-cap { fill: #9198a1; font: 500 16px var(--mono); text-anchor: middle; }
  .dto-pk { fill: #e3b341; font: 700 104px var(--display); text-anchor: middle; }
  .dto-pc { fill: #d1d7e0; font: 500 18px var(--mono); text-anchor: middle; }
  .dto-turns { fill: #f0f6fc; font: 600 22px var(--mono); text-anchor: middle; }
  .dto-out .ao-svg, .dto-out .dto-dial { opacity: 0; transition: opacity .4s; }
  .dto-snap *, .dto-snap *::before, .dto-snap *::after { transition: none !important; }
  @media (prefers-reduced-motion: reduce) { .dto * { transition: none !important; } }
  .isa { --lg: #d2a8ff; }
  .isa-card { fill: #0d1117e8; stroke: #3d444d; stroke-width: 2; transition: stroke .4s, opacity .6s, filter .4s; }
  .isa-box.on .isa-card { stroke: #ab7df8; filter: drop-shadow(0 0 10px #8957e566); }
  .isa-svg.s1 .isa-mono .isa-card { stroke-dasharray: 8 8; opacity: .45; }
  .isa-t { fill: #9198a1; font: 500 15px var(--mono); letter-spacing: .08em; }
  .isa-chip { fill: #c297ff; font: 600 14px var(--mono); letter-spacing: .06em; text-anchor: end; }
  .isa-cap { fill: #9198a1; font: 500 15px var(--mono); text-anchor: middle; transition: opacity .5s; }
  .isa-svg.s1 .isa-mono .isa-cap { opacity: 0; }
  .isa-gh { fill: none; stroke: #3d444d; stroke-width: 2; stroke-dasharray: 6 6; opacity: 0; transition: opacity .6s; }
  .isa-svg.s1 .isa-gh { opacity: .7; } .isa-svg.s2 .isa-gh { opacity: .35; }
  .isa-blk { color: #6e7681; }
  .isa-blk rect.b { fill: #161b22; stroke: #6e7681; stroke-width: 2; transition: fill .5s, stroke .5s, filter .3s, stroke-width .3s; }
  .isa-blk .ln { fill: #ffffff1f; }
  .isa-blk .n { fill: #e6edf3; font: 600 16px var(--mono); }
  .isa-blk .tg { fill: currentColor; font: 600 13px var(--mono); letter-spacing: .08em; text-anchor: end; }
  .isa-svg.s1 .isa-blk.core { color: #c297ff; } .isa-svg.s1 .isa-blk.core rect.b { fill: #8957e522; stroke: #ab7df8; }
  .isa-svg.s1 .isa-blk.skill { color: #79c0ff; } .isa-svg.s1 .isa-blk.skill rect.b { fill: #1f6feb22; stroke: #4493f8; }
  .isa-svg.s1 .isa-blk.agent { color: #ffa657; } .isa-svg.s1 .isa-blk.agent rect.b { fill: #db6d2822; stroke: #ffa657; stroke-dasharray: 8 5; }
  .isa-blk.hot rect.b { stroke-width: 3; filter: drop-shadow(0 0 12px currentColor); }
  .isa-blk.hot .tg { fill: #f0f6fc; }
  .isa-sec rect { fill: transparent; stroke: #3d444d; stroke-width: 2; stroke-dasharray: 6 6; }
  .isa-sec text { fill: #9198a1; font: 600 14px var(--mono); letter-spacing: .08em; }
  .isa-sec { opacity: .25; transition: opacity .6s; } .isa-svg.s1 .isa-sec { opacity: 1; }
  .isa-svg.s1 .isa-sec.core text { fill: #c297ff; } .isa-svg.s1 .isa-sec.skill text { fill: #79c0ff; } .isa-svg.s1 .isa-sec.agent text { fill: #ffa657; }
  .isa-seg { fill: #6e768166; stroke: #0d1117; stroke-width: 1.5; transition: fill .5s; }
  .isa-svg.s1 .isa-seg.core { fill: #8957e5; } .isa-svg.s1 .isa-seg.skill { fill: #1f6feb; } .isa-svg.s1 .isa-seg.agent { fill: #db6d28; }
  .isa-svg .isa-seg.agent.sm { fill: url(#isaH); stroke: #ffa657; }
  .isa-ghost { fill: none; stroke: #6e7681; stroke-width: 1.5; stroke-dasharray: 4 4; opacity: .6; }
  .isa-ml { fill: #9198a1; font: 600 13px var(--mono); text-anchor: middle; opacity: 0; transition: opacity .3s; } .isa-ml.on { opacity: 1; } .isa-ml.sm { fill: #ffa657; }
  .isa-take { opacity: 0; transition: opacity .6s; } .isa-take.on { opacity: 1; }
  .isa-take .b { fill: #f0f6fc; font: 700 32px var(--sans); text-anchor: middle; }
  .isa-take .s { font: 600 17px var(--mono); text-anchor: middle; }
  .isa-svg { left: 225px; top: 260px; width: 1470px; height: 588px; }
  .isa-measured { position: absolute; left: 470px; top: 865px; width: 1350px; display: grid; grid-template-columns: 220px repeat(3, 1fr); gap: 20px; font-family: var(--mono); }
  .isa-inventory, .isa-example { border-top: 2px solid #3d444d; padding-top: 12px; }
  .isa-inventory b { display: block; font-size: 28px; color: #f0f6fc; white-space: nowrap; }
  .isa-measured p { margin: 6px 0 0; font-size: 15px; color: #9198a1; }
  .isa-inventory em { color: #c297ff; font-style: normal; }
  .isa-example h3 { margin: 0 0 10px; font: 600 17px var(--mono); color: #f0f6fc; }
  .isa-example .skills { color: #79c0ff; } .isa-example .agents { color: #ffa657; }
  .isa-example .runs { display: block; margin-top: 8px; color: #f0f6fc; font-size: 23px; }
  .isa-example .runs small { color: #9198a1; font-size: 13px; font-weight: 500; }
  .isa-caption { position: absolute; left: 470px; top: 1030px; margin: 0; font: 500 13px/1.35 var(--mono); color: #9198a1; }
  /* --- cli vs mcp --- */
  .cvm .slide-head h2 { --lg: #e3b341; }
  .cvm-k { fill: #9198a1; font: 600 14px var(--mono); letter-spacing: .1em; }
  .cvm-ln { opacity: 0; transition: opacity .3s; } .cvm-ln.on { opacity: 1; } .cvm-ln.gone { opacity: .15; }
  .cvm-ln text { fill: #9198a1; font: 500 15px var(--mono); white-space: pre; }
  .cvm-ln .cmd { fill: #f0f6fc; } .cvm-ln .ok { fill: #79c0ff; } .cvm-ln .ed { fill: #ffa657; } .cvm-ln .jq { fill: #f0f6fc; font-weight: 700; } .cvm-ln .fl { fill: #79c0ff; font-weight: 700; } .cvm-js text { font-size: 13px; fill: #ffa657; } .cvm-js .ed { fill: #f0f6fc; }
  .cvm-yaml text { fill: #e6edf3; font: 500 20px var(--mono); white-space: pre; }
  .cvm-yaml .k { fill: #9198a1; } .cvm-yaml .v { fill: #ffa657; transition: fill .3s; } .cvm-yaml .v.on { fill: #79c0ff; }
  .cvm-hl { fill: transparent; stroke: transparent; stroke-width: 2; transition: fill .3s, stroke .3s; } .cvm-hl.on { fill: #4493f81a; stroke: #4493f8; }
  .cvm-bin { opacity: 0; transition: opacity .35s; } .cvm-bin.on { opacity: 1; }
  .cvm-bin rect { fill: #161b22; stroke: #4493f8; stroke-width: 2; }
  .cvm-bin .n { fill: #f0f6fc; font: 600 19px var(--mono); } .cvm-bin .d { fill: #9198a1; font: 500 14px var(--mono); }
  .cvm-ctx { opacity: 0; transition: opacity .4s; } .cvm-ctx.on { opacity: 1; }
  .cvm-ctx rect { fill: #ffffff08; stroke-width: 1.5; } .cvm-ctx text { font: 500 16px var(--mono); white-space: pre; }
  .cvm-cap { text-anchor: middle; font-size: 13px; letter-spacing: .04em; }
  #sflOut0.on rect { stroke: #3fb950; filter: drop-shadow(0 0 14px #3fb950); }
  #sflOut1.on rect { stroke: #d29922; filter: drop-shadow(0 0 14px #d29922); }
  .ra-flow { left: 60px; top: 340px; width: 880px; height: 512px; }
  .ra-flow .fm-sched, .ra-flow .fm-maint { opacity: 1; }
  .ra-chart { left: 990px; top: 340px; width: 880px; height: 512px; }
  .us-svg { position: absolute; left: 110px; top: 330px; width: 1700px; height: 660px; overflow: visible; font-family: var(--sans); }
  .us-lane { font: 600 32px var(--sans); fill: #9198a1; } .us-lane.good { fill: #3fb950; }
  .us-main { stroke: #30363d; stroke-width: 6; stroke-linecap: round; }
  .us-mainl { font: 500 18px var(--mono); fill: #6e7681; }
  .us-div { stroke: #30363d; stroke-width: 2; stroke-dasharray: 4 10; }
  .us-card rect.c { fill: #161b22; stroke: #9198a1; stroke-width: 2; }
  .us-card text { font: 600 26px var(--sans); fill: #e6edf3; }
  .us-card text.us-diff { font: 500 19px var(--mono); fill: #9198a1; }
  .us-card text.us-round { font: 500 20px var(--mono); fill: #d29922; }
  .us-diff { font: 500 18px var(--mono); fill: #6e7681; } .us-diff .add { fill: #3fb950; } .us-diff .del { fill: #f85149; }
  .us-nit rect { fill: #2b2111; stroke: #d29922; stroke-width: 1.5; }
  .us-nit text { font: 500 20px var(--mono); fill: #f0c46a; }
  .us-commit { fill: #0d1117; stroke: #9198a1; stroke-width: 4; opacity: 0; transition: opacity .3s, stroke .5s, fill .5s; }
  .us-commit.on { opacity: 1; } .us-commit.clean { stroke: #3fb950; fill: #12361f; }
  .us-slop { fill: #d29922; opacity: 0; transform-box: fill-box; transform-origin: center; transition: opacity .3s, transform .3s; }
  .us-slop.on { opacity: 1; } .us-slop.on.eaten { opacity: 0; transform: scale(0); }
  .us-pr { opacity: 0; transform: translateY(-60px); transition: opacity .3s, transform .45s cubic-bezier(.2,.9,.2,1); }
  .us-pr.on { opacity: 1; transform: none; }
  .us-pr rect { fill: #161b22; stroke: #ab7df8; stroke-width: 2; }
  .us-chomp { opacity: 0; transition: opacity .3s; } .us-chomp.on { opacity: 1; }
  .us-chomp text { font: 600 20px var(--mono); fill: #ab7df8; text-anchor: middle; }
  .us-bots { font: 500 19px var(--mono); fill: #8957e5; }
  .us-num { font: 700 68px var(--display); fill: #e6edf3; text-anchor: middle; }
  .us-cap { font: 500 20px var(--mono); fill: #9198a1; text-anchor: middle; }
  .us-cap.bad { fill: #d29922; } .us-cap.ok { fill: #3fb950; }
  .us-bots tspan.n { fill: #e6edf3; font-weight: 700; }
  .us-meas { font: 500 17px var(--mono); fill: #7d8590; }
  .mfu-panel { position: absolute; left: 1440px; top: 70px; width: 390px; padding: 16px 20px 14px; border: 1.5px solid #30363d; border-radius: 16px; background: rgba(13,17,23,.78); font: 500 16px var(--mono); color: #9198a1; }
  .mfu-k { letter-spacing: .12em; text-transform: uppercase; font-size: 13px; color: #3fb950; }
  .mfu-win { font-size: 13px; color: #7d8590; margin-top: 2px; }
  .mfu-big { font: 700 40px var(--display); color: #e6edf3; margin: 2px 0 0; } .mfu-big small { font: 500 18px var(--mono); color: #9198a1; margin-left: 8px; }
  .mfu-row { margin-top: 4px; } .mfu-row b { color: #e6edf3; }
  .mfu-panel svg { display: block; margin-top: 10px; width: 350px; height: 64px; }
  .mfu-bar { fill: #238636; transform-box: fill-box; transform-origin: bottom; transform: scaleY(0); }
  .active .mfu-bar { animation: mfuGrow .6s cubic-bezier(.2,.9,.2,1) forwards; animation-delay: var(--d); }
  .mfu-dot { fill: #ab7df8; opacity: 0; } .active .mfu-dot { animation: mfuIn .3s forwards; animation-delay: var(--d); }
  .mfu-leg { font-size: 14px; margin-top: 4px; } .mfu-leg i { display: inline-block; width: 9px; height: 9px; border-radius: 50%; background: #ab7df8; margin-right: 6px; }
  @keyframes mfuGrow { to { transform: scaleY(1); } } @keyframes mfuIn { to { opacity: 1; } }
  .ra-cap-flow { left: 62px; top: 282px; }
  .ra-cap-chart { left: 992px; top: 282px; }
  .bd-grid { stroke: #ffffff12; stroke-width: 1; }
  .bd-yl { fill: #9198a1; font: 500 18px var(--mono); text-anchor: end; }
  .bd-xl { fill: #9198a1; font: 500 18px var(--mono); text-anchor: middle; }
  .bd-at { fill: #9198a1; font: 500 20px var(--sans); text-anchor: middle; }
  .bd-note { fill: #6e7681; font: 500 15px var(--mono); text-anchor: middle; }
  .bd-line { fill: none; stroke: #c9d1d9; stroke-width: 1.6; opacity: .4; }
  .bd-line.d { stroke-dasharray: 7 6; opacity: .55; }
  .bd-med { fill: none; stroke: #3fb950; stroke-width: 4; filter: drop-shadow(0 0 8px #3fb950); }
  .bd-head { stroke: #3fb950; stroke-width: 2; opacity: 0; filter: drop-shadow(0 0 8px #3fb950); }
  .bd-adopt { stroke: #ab7df8; stroke-width: 3; stroke-dasharray: 1; stroke-dashoffset: 1; filter: drop-shadow(0 0 8px #8957e5); }
  .bd-pill { opacity: 0; transform-box: fill-box; transform-origin: center; }
  .bd-pill.on { opacity: 1; animation: fm-pop .5s cubic-bezier(.3,1.6,.4,1); }
  .bd-pill rect { fill: #0d1117; stroke: #ab7df8; stroke-width: 2; filter: drop-shadow(0 0 14px #8957e5aa); }
  .bd-pill text { fill: #f0f6fc; font: 600 22px var(--sans); text-anchor: middle; }
  .bd-bot { opacity: 0; transition: opacity .4s; } .bd-bot.on { opacity: 1; }
  .bd-res { opacity: 0; transition: opacity .6s; } .bd-res.on { opacity: 1; }
  .bd-res text { fill: #3fb950; font: 800 34px var(--sans); } .bd-res text.s { font: 600 18px var(--mono); fill: #9198a1; }
  .cao-tag { position: absolute; font: 600 16px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: #9198a1; }
  .cg > .xbadge, .xp > .xbadge { top: 24px; }
  .ek > .xbadge { right: 560px; }
  /* --- gh cao: dispatcher & worker fan-out (one repo per worker inside shared control) --- */
  .dw .slide-head h2 { font-size: 76px; }
  .dw .slide-head h2 .line { display: block; }
  .dw-ill { position: absolute; right: 110px; top: 250px; font: 600 14px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: #9198a1; border: 1px dashed #656c76; padding: 8px 12px; border-radius: 8px; }
  .dw-card { position: absolute; box-sizing: border-box; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; }
  .dw-file { height: 52px; box-sizing: border-box; padding: 0 20px; display: flex; align-items: center; gap: 12px; border-bottom: 1px solid #3d444d; font: 500 18px/1 var(--mono); color: #d1d7e0; white-space: nowrap; }
  .dw-role { margin-left: auto; font: 700 13px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; padding: 6px 9px; border-radius: 7px; color: #9198a1; border: 1px solid #3d444d; transition: color .5s, background .5s, border-color .5s; }
  .dw.s2 .dw-role { color: #0d1117; background: #56d4dd; border-color: #56d4dd; }
  .dw-disp { left: 130px; top: 340px; width: 460px; height: 560px; }
  .dw-mission { padding: 18px 20px 4px; font-size: 25px; line-height: 1.3; color: #f0f6fc; font-variation-settings: "wght" 600, "wdth" 100; }
  .dw-mission b { color: #56d4dd; font-weight: inherit; }
  .dw-hd { margin: 14px 20px 6px; display: flex; justify-content: space-between; font: 600 13px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: #656c76; }
  .dw-row { height: 58px; margin: 0 20px; display: flex; align-items: center; gap: 14px; font: 500 19px/1 var(--mono); color: #d1d7e0; }
  .dw-row > span { width: 170px; }
  .dw-bar { flex: 1; height: 14px; border-radius: 7px; background: #21262d; overflow: hidden; }
  .dw-bar i { display: block; height: 100%; width: var(--w); border-radius: 7px; background: #56d4dd; transform: scaleX(0); transform-origin: left; transition: transform .7s cubic-bezier(.2,.8,.2,1) calc(.25s + var(--k) * .12s); }
  .dw.active .dw-bar i, .dw.still .dw-bar i { transform: none; }
  .dw-row em { width: 52px; font: 600 12px/1 var(--mono); font-style: normal; letter-spacing: .12em; text-transform: uppercase; color: #56d4dd; text-align: center; }
  .dw-row.skip > span { color: #656c76; text-decoration: line-through; }
  .dw-row.skip .dw-bar i { background: repeating-linear-gradient(90deg, #656c76 0 6px, transparent 6px 10px); }
  .dw-row.skip em { color: #9198a1; border: 1px dashed #656c76; border-radius: 6px; padding: 4px 0; }
  .dw-wk { left: 860px; width: 440px; height: 112px; padding: 0 20px; opacity: .4; transition: opacity .5s, border-color .5s, box-shadow .5s; }
  .dw-wk.on { opacity: 1; border-color: #56d4dd; box-shadow: 0 0 40px -18px #56d4dd88; }
  .dw-wk .dw-file { padding: 0; border: 0; height: 50px; }
  .dw-tgt { display: flex; align-items: center; gap: 12px; font: 500 17px/1 var(--mono); color: #9198a1; }
  .dw-tgt b { color: #0d1117; background: #56d4dd; padding: 7px 10px; border-radius: 8px; font-weight: 600; opacity: 0; transform: scale(.6); transition: opacity .3s, transform .4s cubic-bezier(.3,1.6,.4,1); }
  .dw-wk.on .dw-tgt b { opacity: 1; transform: none; }
  .dw-tgt small { margin-left: auto; font-size: 16px; color: #d1d7e0; }
  .dw-more { position: absolute; left: 860px; top: 872px; width: 440px; text-align: center; font: 500 16px/1 var(--mono); color: #9198a1; }
  .dw-svg { position: absolute; inset: 0; width: 1920px; height: 1080px; pointer-events: none; overflow: visible; }
  .dw-w { fill: none; stroke: #56d4dd; stroke-width: 3; stroke-dasharray: 6 8; opacity: 0; transition: opacity .5s; }
  .dw.s1 .dw-w { opacity: .7; animation: an-flow .8s linear infinite; }
  .dw-pk { fill: #56d4dd; opacity: 0; transition: opacity .3s; }
  .dw.s1 .dw-pk { opacity: 1; }
  .dw-bd { fill: #56d4dd08; stroke: #56d4dd; stroke-width: 2; stroke-dasharray: 10 10; opacity: 0; transition: opacity .7s; }
  .dw.s2 .dw-bd { opacity: .8; }
  .dw-lk { fill: none; stroke: #56d4dd; stroke-width: 3; opacity: 0; transition: opacity .5s; }
  .dw.s3 .dw-lk { opacity: .8; }
  .dw-ctl { position: absolute; left: 130px; top: 934px; width: 1660px; height: 56px; display: flex; align-items: center; gap: 14px; font: 500 18px/1 var(--mono); color: #d1d7e0; opacity: 0; transform: translateY(12px); transition: opacity .6s .2s, transform .6s .2s; }
  .dw.s2 .dw-ctl { opacity: 1; transform: none; }
  .dw-ctl b { color: #56d4dd; font-weight: 600; margin-right: 6px; }
  .dw-ctl span { padding: 7px 11px; border-radius: 8px; border: 1px solid #56d4dd88; color: #b3f0f5; }
  .dw-ctl i { margin-left: auto; font-style: normal; color: #9198a1; }
  .dw-pr { left: 1360px; top: 340px; width: 430px; padding-bottom: 14px; opacity: 0; transform: translateX(24px); transition: opacity .5s, transform .5s; }
  .dw.s3 .dw-pr { opacity: 1; transform: none; }
  .dw-pr .dw-file b { margin-left: auto; color: #0d1117; background: #56d4dd; padding: 6px 9px; border-radius: 7px; font-weight: 600; font-size: 15px; }
  .dw-ph { padding: 14px 20px 6px; font: 700 19px/1.2 var(--mono); color: #79c0ff; }
  .dw-pl { margin: 0 20px; min-height: 44px; display: flex; align-items: center; gap: 10px; font-size: 20px; line-height: 1.3; color: #d1d7e0; }
  .dw-pl > span { position: relative; white-space: nowrap; transition: color .4s calc(.6s + var(--k) * .45s); }
  .dw-pl > span::after { content: ""; position: absolute; left: -2px; right: -2px; top: 54%; height: 2px; background: #9198a1; transform: scaleX(0); transform-origin: left; transition: transform .35s calc(.6s + var(--k) * .45s); }
  .dw.s3 .dw-pl.cut > span { color: #656c76; }
  .dw.s3 .dw-pl.cut > span::after { transform: none; }
  .dw-pl em { margin-left: auto; white-space: nowrap; font: 600 13px/1 var(--mono); font-style: normal; letter-spacing: .06em; color: #b3f0f5; padding: 5px 7px; border-radius: 6px; border: 1px solid #56d4dd88; opacity: 0; transform: translateX(-10px); transition: opacity .3s calc(.75s + var(--k) * .45s), transform .3s calc(.75s + var(--k) * .45s); }
  .dw.s3 .dw-pl em { opacity: 1; transform: none; }
  .dw-pm { margin: 12px 20px 4px; font: 600 13px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: #656c76; transition: color .4s 2.6s; }
  .dw.s3 .dw-pm { color: #56d4dd; }
  .dw-pl.keep { padding-left: 14px; border-left: 4px solid transparent; transition: border-color .4s 2.6s, color .4s 2.6s; }
  .dw.s3 .dw-pl.keep { border-color: #56d4dd; color: #f0f6fc; }
  .dw.still * { transition: none !important; }
  /* --- gh cao: hyperscale agentics --- */
  .hyp-scale, .hyp-cv { position: absolute; opacity: 0; }
  .active .hyp-scale, .active .hyp-cv { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 160ms + 300ms); }
  .hyp-scale { left: 110px; top: 300px; width: 760px; display: flex; align-items: baseline; gap: 18px; }
  .hyp-scale b { font: 700 64px/1 var(--mono); color: #56d4dd; }
  .hyp-scale span { font: 600 20px/1.1 var(--mono); color: #c9d1d9; letter-spacing: .06em; text-transform: uppercase; white-space: nowrap; }
  .hyp-ill { align-self: center; padding: 4px 7px; border-radius: 5px; border: 1px solid #3d444d; font: 600 12px/1 var(--mono); font-style: normal; letter-spacing: .12em; color: #9198a1; white-space: nowrap; }
  .hyp-cv { left: 110px; top: 300px; width: 1700px; height: 740px; pointer-events: none; }
  .hyp-per { position: absolute; left: 110px; top: 968px; font: 500 17px/1 var(--mono); color: #9198a1; }
  .hyp-strip { position: absolute; left: 900px; top: 440px; width: 240px; height: 520px; box-sizing: border-box; padding: 14px 18px; border: 1px solid #30363d; border-radius: 14px; background: #0d1117e6; display: flex; flex-direction: column; justify-content: space-around; opacity: 0; transform: translateX(-12px); transition: opacity .5s, transform .5s; }
  .hyp-strip.on { opacity: 1; transform: none; }
  .hyp-strip > i { font: 600 13px/1 var(--mono); font-style: normal; letter-spacing: .12em; text-transform: uppercase; color: #6e7681; }
  .hyp-strip div { display: flex; flex-direction: column; gap: 6px; }
  .hyp-strip b { font-size: 22px; color: #c9d1d9; }
  .hyp-strip span { font: 500 14px/1.2 var(--mono); color: #8b949e; }
  .hyp-outs { position: absolute; left: 1200px; top: 300px; width: 610px; height: 640px; }
  .hyp-out, .hyp-val { position: absolute; left: 0; right: 0; top: calc(var(--n) * 132px); box-sizing: border-box; border-radius: 12px; background: #0d1117e6; display: flex; flex-direction: column; gap: 8px; opacity: 0; transform: translateY(14px); transition: opacity .5s, transform .5s; }
  .hyp-out { height: 118px; padding: 16px 22px; border: 1px solid #30363d; border-left: 4px solid #56d4dd; }
  .hyp-out:nth-child(3) { height: 150px; }
  .hyp-out.on, .hyp-val.on { opacity: 1; transform: none; }
  .hyp-out header, .hyp-val header { display: flex; align-items: baseline; gap: 12px; }
  .hyp-out b { font-size: 28px; }
  .hyp-out strong { margin-left: auto; font: 700 22px/1 var(--mono); color: #56d4dd; white-space: nowrap; }
  .hyp-out span { font: 500 16px/1.3 var(--mono); color: #9198a1; }
  .hyp-spark { position: relative; height: 40px; display: flex; align-items: flex-end; gap: 8px; border-bottom: 1px solid #30363d; }
  .hyp-spark::before { content: "budget"; position: absolute; left: 0; right: 0; top: 0; border-top: 2px dashed #e3b341; font: 600 12px/1 var(--mono); color: #e3b341; text-align: right; padding-top: 3px; }
  .hyp-spark i { position: relative; flex: 0 0 54px; height: 0; background: linear-gradient(180deg, #56d4dd, #1b9aaa); border-radius: 3px 3px 0 0; transition: height .4s calc(.4s + var(--k) * .25s); }
  .hyp-out.on .hyp-spark i { height: var(--h); }
  .hyp-spark span { position: absolute; left: 0; right: 0; bottom: 4px; text-align: center; font: 700 12px/1 var(--mono); color: #0d1117; }
  .hyp-val { top: 428px; padding: 18px 22px; border: 2px solid #3fb950; background: color-mix(in srgb, #3fb950 10%, #0d1117); gap: 12px; box-shadow: 0 0 30px #3fb95022; }
  .hyp-val > header b { font-size: 34px; color: #3fb950; }
  .hyp-val > div { display: flex; justify-content: space-between; font: 500 20px/1 var(--mono); color: #c9d1d9; }
  .hyp-val strong { font: 700 26px/1 var(--mono); color: #f0f6fc; }
  .hyp.still .hyp-strip, .hyp.still .hyp-out, .hyp.still .hyp-val, .hyp.still .hyp-spark i { transition: none; }
  /* --- gh cao: AW maintenance --- */
  .mnt-msg { position: absolute; left: 110px; top: 258px; width: 1700px; font-size: 44px; line-height: 1.1; color: #f0f6fc; font-variation-settings: "wght" 650, "wdth" var(--wdth); }
  .mnt-msg.in { animation: rise .5s cubic-bezier(.2,.9,.2,1) both; }
  .mnt.peak .mnt-msg { color: #56d4dd; }
  .mnt-loops { position: absolute; left: 110px; top: 360px; width: 660px; display: flex; flex-direction: column; gap: 16px; opacity: 0; }
  .active .mnt-loops { animation: rise .8s cubic-bezier(.2,.9,.2,1) both 300ms; }
  .mnt-loop { display: grid; grid-template-columns: 56px 1fr; column-gap: 16px; row-gap: 6px; padding: 14px 18px; border-left: 4px solid #30363d; border-radius: 6px; opacity: .38; transition: opacity .4s, background .4s, border-color .4s; }
  .mnt-loop i { grid-row: span 3; font: 600 22px/1 var(--mono); color: #56d4dd; padding-top: 8px; font-style: normal; }
  .mnt-loop b { font-size: 32px; line-height: 1.05; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .mnt-loop span { font-size: 19px; color: #9198a1; line-height: 1.3; }
  .mnt-loop em { font: 600 18px/1 var(--mono); font-style: normal; color: #56d4dd; letter-spacing: .02em; visibility: hidden; }
  .mnt-loop.on, .mnt-loop.done { opacity: 1; }
  .mnt-loop.on { border-color: #56d4dd; background: #56d4dd14; }
  .mnt-loop.done { opacity: .78; }
  .mnt-loop.on em, .mnt-loop.done em { visibility: visible; }
  .mnt-loop.done i::before { content: "✓ "; }
  .mnt-fleet { position: absolute; left: 850px; top: 352px; width: 960px; opacity: 0; }
  .active .mnt-fleet { animation: rise .8s cubic-bezier(.2,.9,.2,1) both 200ms; }
  .mnt-tag { font: 600 16px/1 var(--mono); letter-spacing: .12em; color: #9198a1; text-transform: uppercase; }
  .mnt-top { display: flex; align-items: baseline; gap: 14px; margin: 14px 0 20px; font: 500 24px/1 var(--mono); color: #9198a1; }
  .mnt-top > b { font: 700 72px/1 var(--mono); color: #f0f6fc; transition: color .4s; }
  .mnt.peak .mnt-top > b { color: #56d4dd; }
  .mnt-ver { margin-left: auto; font-size: 20px; }
  .mnt-ver b { color: #ffa657; }
  .mnt-ver b.on { color: #56d4dd; }
  .mnt-grid { display: flex; flex-direction: column; gap: 12px; }
  .mnt-row { display: grid; grid-template-columns: 124px repeat(8, 92px); gap: 10px; align-items: center; }
  .mnt-org { font: 500 18px/1 var(--mono); color: #9198a1; }
  .mnt-tile { height: 74px; border: 2px solid #30363d; border-radius: 10px; background: #161b22; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 7px; transition: border-color .35s, background .35s; }
  .mnt-tile b { font: 600 18px/1 var(--mono); color: #9198a1; }
  .mnt-tile em { font: 600 14px/1 var(--mono); font-style: normal; color: #6e7681; letter-spacing: .04em; }
  .mnt-tile.bad { border: 2px dashed #db6d28; background: color-mix(in srgb, #db6d28 12%, #0d1117); }
  .mnt-tile.bad b { color: #f0f6fc; }
  .mnt-tile.bad em { color: #ffa657; }
  .mnt-tile.fixed { border-color: #56d4dd; background: color-mix(in srgb, #56d4dd 16%, #0d1117); }
  .mnt-tile.fixed b { color: #f0f6fc; }
  .mnt-tile.fixed em { color: #56d4dd; }
  .mnt-tile.fix { animation: mnt-fix .6s ease-out; }
  @keyframes mnt-fix { 40% { transform: scale(1.1); box-shadow: 0 0 22px #56d4dd55; } }
  .mnt-key { display: flex; gap: 30px; margin-top: 22px; font: 500 17px/1 var(--mono); color: #9198a1; }
  .mnt-key span::before { content: ""; display: inline-block; width: 22px; height: 14px; margin-right: 10px; vertical-align: -2px; border-radius: 4px; border: 2px solid #30363d; background: #161b22; }
  .mnt-key .k-bad::before { border: 2px dashed #db6d28; background: color-mix(in srgb, #db6d28 12%, #0d1117); }
  .mnt-key .k-fix::before { border-color: #56d4dd; background: color-mix(in srgb, #56d4dd 16%, #0d1117); }
  /* --- gh cao: session data lake --- */
  .lake .slide-head h2 { font-size: 76px; line-height: 1; }
  .lake-msg { position: absolute; left: 110px; top: 318px; font: 600 30px/1.2 var(--sans); color: #b3f0f5; }
  .lake-msg.in { animation: rise .5s cubic-bezier(.2,.9,.2,1) both; }
  .lake.peak .lake-msg { color: #ffa657; }
  .lake-wrap { position: absolute; left: 110px; top: 384px; width: 1700px; height: 540px; opacity: 0; }
  .active .lake-wrap { animation: rise .9s cubic-bezier(.2,.9,.2,1) both 300ms; }
  .lake-svg { width: 100%; height: 100%; overflow: visible; }
  .lake-svg text { text-anchor: middle; fill: #f0f6fc; font-family: var(--sans); }
  .lake-zone { opacity: .22; transition: opacity .45s; }
  .lake-zone.on { opacity: 1; }
  .lake-zone > rect { fill: #0d1117e6; stroke: #3d444d; stroke-width: 2; }
  .lake-zone.now > rect { stroke: #56d4dd; stroke-width: 2.5; }
  .lake-zone.dash > rect { stroke: #9198a1; stroke-dasharray: 8 6; }
  .lake-t { font-size: 32px; font-weight: 700; }
  .lake-s { font-family: var(--mono); font-size: 18px; fill: #9198a1 !important; }
  .lake-n { font-family: var(--mono); font-size: 20px; fill: #c9d1d9 !important; }
  .lake-bar { fill: #56d4dd; }
  .lake-slot { fill: #161b22; stroke: #56d4dd55; stroke-width: 1.5; }
  .lake-slot.old { fill: #1b9aaa44; }
  .lake-gl { font-family: var(--mono); font-size: 18px; fill: #9198a1 !important; }
  .lake-gl.cur { fill: #56d4dd !important; font-weight: 600; }
  .lake-ptr { font-family: var(--mono); font-size: 20px; font-weight: 600; fill: #56d4dd !important; }
  .lake-dbar { fill: #30363d; }
  .lake-dot circle { fill: #b3f0f5; }
  .lake-dot text { font: 700 16px/1 var(--mono); fill: #0d1117 !important; dominant-baseline: central; }
  .lake-dot.red circle { fill: #8b949e; }
  .lake-dot.drop circle { fill: #ffa657; }
  .lake-ghost { fill: none; stroke: #b3f0f5; stroke-width: 3; stroke-dasharray: 4 4; opacity: 0; }
  .lake.peak .lake-ghost { opacity: 1; }
  .lake-wall { stroke: #ffa657; stroke-width: 4; stroke-dasharray: 10 8; opacity: .22; transition: opacity .3s; }
  .lake-x { font-family: var(--mono); font-size: 20px; font-weight: 600; fill: #ffa657 !important; opacity: 0; transition: opacity .3s; }
  .lake-xm { font: 700 40px/1 var(--mono); fill: #ffa657 !important; dominant-baseline: central; opacity: 0; transition: opacity .3s; }
  .lake.hit .lake-wall, .lake.hit .lake-x, .lake.hit .lake-xm { opacity: 1; }
  .lake-foot { position: absolute; left: 110px; bottom: 54px; display: flex; gap: 14px; align-items: center; }
  .lake-foot span { padding: 10px 20px; border: 1px solid #3d444d; border-radius: 999px; font: 600 18px/1 var(--mono); color: #c9d1d9; background: #0d1117cc; }
  .lake-foot b { font: 700 18px/1 var(--mono); letter-spacing: .06em; color: #f0f6fc; border: 1px solid #9198a1; padding: 9px 14px; border-radius: 6px; }
  /* --- gh cao: ops data for agents --- */
  .oql .slide-head h2 { font-size: 76px; line-height: 1; }
  .oql-ask { position: absolute; left: 110px; top: 330px; width: 540px; display: flex; flex-direction: column; gap: 18px; transition: opacity .5s; }
  .oql.s2 .oql-ask, .oql.s3 .oql-ask { opacity: .45; }
  .oql-lbl { font: 600 17px/1 var(--mono); letter-spacing: .12em; color: #9198a1; }
  .oql-q { font-size: 30px; line-height: 1.25; color: #f0f6fc; font-variation-settings: "wght" 600, "wdth" var(--wdth); }
  .oql-ask pre { margin: 0; padding: 18px 22px; border: 1px solid #30363d; border-radius: 12px; background: #0d1117e6; font: 500 17px/1.6 var(--mono); color: #c9d1d9; }
  .oql-ask pre span { color: #9198a1; }
  .oql-call { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; font: 600 17px/1 var(--mono); color: #c9d1d9; }
  .oql-call em { font-style: normal; padding: 7px 12px; border: 1px solid #3d444d; border-radius: 999px; color: #9198a1; }
  .oql-back { font: 600 17px/1.3 var(--mono); color: #9198a1; opacity: 0; transition: opacity .4s .9s; }
  .oql:not(.s0) .oql-back { opacity: 1; }
  .oql-chart { position: absolute; left: 720px; top: 316px; width: 1090px; height: 640px; }
  .oql-head { display: flex; justify-content: space-between; align-items: baseline; height: 40px; font: 600 17px/1 var(--mono); letter-spacing: .12em; color: #9198a1; }
  .oql-head b { font-weight: 600; color: #e3b341; letter-spacing: .12em; }
  .oql-rows { position: relative; }
  .oql-rows::before { content: ""; position: absolute; left: 300px; top: 0; bottom: 0; border-left: 2px solid #3d444d; }
  .oql-row { display: grid; grid-template-columns: 300px 790px; align-items: center; height: 56px; }
  .oql-name { opacity: .25; transition: opacity .4s calc(var(--i) * 70ms); padding-right: 18px; text-align: right; }
  .oql:not(.s0) .oql-name { opacity: 1; }
  .oql-name b { display: block; font: 600 21px/1.15 var(--mono); color: #c9d1d9; }
  .oql-name span { font: 500 14px/1.2 var(--mono); color: #6e7681; }
  .oql-track { position: relative; height: 56px; }
  .oql-track i { position: absolute; left: 0; top: 16px; height: 24px; width: 0; border-radius: 0 4px 4px 0; background: #6e7681; transition: width .7s cubic-bezier(.2,.9,.2,1) calc(var(--i) * 70ms), background .4s; }
  .oql:not(.s0) .oql-track i { width: var(--w); }
  .oql-track b { position: absolute; top: 18px; left: calc(var(--w) + 12px); font: 600 19px/1 var(--mono); color: #c9d1d9; opacity: 0; transition: opacity .3s calc(var(--i) * 70ms + .6s); font-variant-numeric: tabular-nums; }
  .oql:not(.s0) .oql-track b { opacity: 1; }
  .oql.s2 .oql-row:not(.top) .oql-name b, .oql.s3 .oql-row:not(.top) .oql-name b { color: #9198a1; }
  .oql.s2 .oql-row:not(.top) .oql-track b, .oql.s3 .oql-row:not(.top) .oql-track b { color: #6e7681; }
  .oql.s2 .top .oql-track i, .oql.s3 .top .oql-track i { background: #56d4dd; }
  .oql.s2 .top .oql-name b, .oql.s3 .top .oql-name b, .oql.s2 .top .oql-track b, .oql.s3 .top .oql-track b { color: #f0f6fc; }
  .oql-ghost { position: absolute; top: 12px; height: 32px; border: 2px dashed #f0f6fc; border-radius: 4px; opacity: 0; transition: opacity .4s; pointer-events: none; }
  .oql.s3 .oql-ghost { opacity: 1; }
  .oql-note { position: absolute; left: 720px; top: 160px; width: 370px; padding: 18px 22px; border-left: 3px solid #56d4dd; background: #0d1117e6; opacity: 0; transform: translateY(8px); transition: opacity .4s, transform .4s; }
  .oql.s2 .oql-note, .oql.s3 .oql-note { opacity: 1; transform: none; }
  .oql-note b { display: block; font-size: 46px; line-height: 1; color: #f0f6fc; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .oql-note span { display: block; margin-top: 6px; font: 500 19px/1.35 var(--mono); color: #c9d1d9; }
  .oql-fix { position: absolute; left: 700px; top: 360px; width: 390px; padding: 16px 22px; border: 2px dashed #56d4dd; border-radius: 10px; background: #0d1117e6; opacity: 0; transform: translateY(8px); transition: opacity .4s .2s, transform .4s .2s; }
  .oql.s3 .oql-fix { opacity: 1; transform: none; }
  .oql-fix i { display: block; font: 600 15px/1 var(--mono); letter-spacing: .12em; color: #9198a1; font-style: normal; margin-bottom: 10px; }
  .oql-fix b { display: block; font: 600 21px/1.35 var(--mono); color: #f0f6fc; }
  .oql-fix span { display: block; margin-top: 6px; font: 500 18px/1.35 var(--mono); color: #56d4dd; }
  .oql-cap { position: absolute; left: 110px; top: 990px; font: 600 17px/1 var(--mono); letter-spacing: .08em; color: #9198a1; }
  .oql-cap b { color: #e3b341; font-weight: 600; }
  .finale-canvas { position: absolute; left: 0; top: 0; width: 1920px; height: 1080px; }

  /* --- safety and control: one run as IN → RUN → OUT; each wall stops or passes one packet per step --- */
  /* sec-in, sec-arr and nudge are shared entrance keyframes (safe outputs, memory, cache, ...) */
  @keyframes sec-in { from { opacity: 0; transform: translateX(-90px) scale(.9); filter: blur(10px); } to { opacity: 1; transform: none; filter: none; } }
  @keyframes sec-arr { from { opacity: 0; transform: translateX(-30px); } to { opacity: 1; transform: none; } }
  @keyframes nudge { 50% { transform: translateX(10px); color: #9198a1; } }
  .sec { --lg: #ff7b72; }
  .slide-head h2.sec-h { font-size: 88px; line-height: .98; }
  .sec-tag { display: inline-block; margin-left: 18px; padding: 5px 10px; border-radius: 6px; border: 1px solid #3d444d; font: 600 14px/1 var(--mono); letter-spacing: .14em; color: #9198a1; vertical-align: 2px; }
  .sec-map { position: absolute; left: 0; top: 0; width: 1920px; height: 1080px; pointer-events: none; overflow: visible; }
  .sec-map text { font: 500 18px var(--mono); fill: #9198a1; }
  .sec-map .rv { opacity: 0; transition: opacity .45s; }
  .sec-map .rv.on { opacity: 1; transition-delay: var(--d, 0ms); }
  .sec.inst .sec-map .rv, .sec.inst .sec-map .sec-wall, .sec.inst .sec-box, .sec.inst .sec-agent * { transition: none; }
  .sec-zh { letter-spacing: .12em; }
  .sec-zh .b { fill: #f0f6fc; font-weight: 700; }
  .sec-zone { fill: #161b2299; stroke: #30363d; stroke-width: 2; }
  .sec-box { fill: #0d1117d9; stroke: #3d444d; stroke-width: 3; stroke-dasharray: 12 8; transition: stroke .4s; }
  .sec-wall { fill: #3d444d; transition: fill .4s; }
  .sec-wall.on { fill: #6e7681; } .sec-box.on { stroke: #6e7681; }
  .sec-wall.now { fill: #f0f6fc; } .sec-box.now { stroke: #f0f6fc; }
  .sec-map .sec-cap { font-size: 15px; letter-spacing: .16em; }
  .sec-src rect, .sec-job rect, .sec-repo circle { fill: #0d1117; stroke: #30363d; stroke-width: 2; }
  .sec-map .sec-src text, .sec-map .sec-job .t { font: 600 20px var(--sans); fill: #e6edf3; }
  .sec-map .sec-q { font-size: 16px; font-style: italic; }
  .sec-wire { stroke: #3d444d; stroke-width: 2; fill: none; }
  .sec-way { fill: none; stroke: #ffffff26; stroke-width: 2; stroke-dasharray: 3 9; }
  .sec-agent .disc { fill: #0d1117; stroke: #9198a1; stroke-width: 3; transition: stroke .4s; }
  .sec-agent .ring { fill: none; stroke: #db6d28; stroke-width: 2; stroke-dasharray: 5 7; opacity: 0; transition: opacity .4s; }
  .sec-map .sec-agent .hj { fill: #ffa657; font-weight: 700; letter-spacing: .14em; opacity: 0; transition: opacity .4s; }
  .sec-agent.on .disc { stroke: #db6d28; }
  .sec-agent.on .ring, .sec-agent.on .hj { opacity: 1; }
  .sec-chip rect { fill: #0d1117; stroke-width: 2; }
  .sec-chip path { fill: none; stroke-width: 3; stroke-linecap: round; stroke-linejoin: round; }
  .sec-map .sec-chip text { font-weight: 600; }
  .sec-chip.ok rect, .sec-chip.ok path { stroke: #4493f8; } .sec-map .sec-chip.ok text { fill: #79c0ff; }
  .sec-chip.no rect { stroke: #db6d28; stroke-dasharray: 7 5; } .sec-chip.no path { stroke: #ffa657; } .sec-map .sec-chip.no text { fill: #ffa657; }
  .sec-pk { opacity: 0; }
  .sec-pk.go { opacity: 1; }
  .sec-pk circle { fill: #4493f8; }
  .sec-pk.no circle { fill: #db6d28; }
  .sec-pk .x { display: none; fill: none; stroke: #ffa657; stroke-width: 4; stroke-linecap: round; }
  .sec-pk.no.hit circle { display: none; }
  .sec-pk.no.hit .x { display: inline; }
  .sec-map .sec-end { font-weight: 700; letter-spacing: .14em; fill: #f0f6fc; }

  /* --- safe outputs: boxed agent → threat detection → write job --- */
  .so { --lg: #79c0ff; }
  .ge { --lg: #ff7b72; }
  .ge-svg { left: 60px; top: 270px; width: 1800px; height: 600px; }
  .ge-box { fill: #f8514908; stroke: #f85149; stroke-width: 2; stroke-dasharray: 10 8; opacity: .7; }
  .ge-box-t { fill: #ff7b72; font: 600 16px var(--mono); letter-spacing: .16em; text-anchor: middle; }
  .ge-wire { fill: none; stroke-width: 3; opacity: .35; transition: opacity .3s; }
  .ge-wire.b { stroke: #4493f8; } .ge-wire.o { stroke: #db6d28; } .ge-wire.g { stroke: #4493f8; stroke-dasharray: 6 8; } .ge-wire.r { stroke: #f85149; }
  .ge-wire.hot, .ge-wire.on { opacity: 1; }
  .ge-l { font: 600 17px var(--mono); text-anchor: middle; }
  .ge-l.b { fill: #79c0ff; } .ge-l.o { fill: #ffa657; }
  .ge-node { opacity: .45; transition: opacity .4s; } .ge-node.on { opacity: 1; }
  .ge-node rect { fill: #0d1117; stroke: #6e7681; stroke-width: 2; transition: stroke .4s, filter .4s; }
  .ge-node.on rect { stroke: #c9d1d9; }
  .ge-n { fill: #f0f6fc; font: 700 26px var(--sans); text-anchor: middle; }
  .ge-k { fill: #9198a1; font: 600 16px var(--mono); letter-spacing: .14em; text-anchor: middle; }
  .ge-s { fill: #ffa657; font: 600 19px var(--mono); text-anchor: middle; }
  .ge-proxy.on rect { stroke: #4493f8; filter: drop-shadow(0 0 14px #1f6feb55); }
  .fixed .ge-proxy rect { stroke: #4493f8; filter: drop-shadow(0 0 20px #4493f855); }
  .fixed .ge-proxy .ge-s { fill: #79c0ff; }
  #geCdn.on rect { stroke: #db6d28; filter: drop-shadow(0 0 14px #db6d2855); }
  .ge-dest { opacity: .7; }
  .ge-tag { font: 600 16px var(--mono); letter-spacing: .06em; text-anchor: end; }
  .ge-tag.g { fill: #79c0ff; } .ge-tag.r { fill: #ff7b72; }
  .ge-dn { text-anchor: start; font-size: 24px; }
  .ge-dest.bad.hot rect { stroke: #f85149; fill: #f8514926; filter: drop-shadow(0 0 22px #f8514955); }
  .ge-hit { fill: #ff7b72; font: 800 30px var(--sans); letter-spacing: .04em; text-anchor: middle; opacity: 0; }
  .ge-dest.hot .ge-hit { opacity: 1; animation: rise .5s cubic-bezier(.2,.9,.2,1) both; }
  .ge-cut { opacity: 0; transform-box: fill-box; transform-origin: center; }
  .ge-cut circle { fill: #0d1117; stroke: #4493f8; stroke-width: 3; filter: drop-shadow(0 0 12px #4493f855); }
  .ge-cut path { stroke: #79c0ff; stroke-width: 5; stroke-linecap: round; }
  .ge-cut.on { opacity: 1; animation: fm-pop .5s cubic-bezier(.3,1.6,.4,1); }
  .ge-phase { fill: #f0f6fc; font: 600 24px var(--mono); text-anchor: end; }
  .fixed .ge-phase { fill: #79c0ff; }
  .ge-h { fill: #9198a1; font: 600 16px var(--mono); letter-spacing: .12em; }
  .ge-cnt { fill: #f0f6fc; text-anchor: end; font-size: 20px; transition: opacity .3s; }
  .fixed .ge-cnt { opacity: 0; }
  .ge-c { fill: #30363d; opacity: .5; transition: fill .15s, opacity .15s; }
  .ge-c.on { fill: #6e7681; opacity: 1; }
  .ge-c.x.on { fill: #f85149; filter: drop-shadow(0 0 6px #f8514955); }
  .fixed .ge-c.on { fill: #3d444d; } .fixed .ge-c.x.on { fill: #da3633; filter: none; }
  .ge-tick { stroke: #6e7681; stroke-width: 2; }
  .ge-m { fill: #9198a1; font: 600 16px var(--mono); letter-spacing: .12em; }
  .ge-mark { opacity: 0; transition: opacity .4s; } .ge-mark.on { opacity: 1; }
  .ge-mark text { font: 600 19px var(--mono); }
  .ge-mark line, .ge-mark path { fill: none; stroke-width: 3; }
  .ge-mark.r text { fill: #ff7b72; } .ge-mark.r line { stroke: #f85149; }
  .ge-mark.g text { fill: #79c0ff; } .ge-mark.g path { stroke: #4493f8; filter: drop-shadow(0 0 8px #4493f855); }
  .ge-dot { opacity: 0; filter: drop-shadow(0 0 10px #f0f6fc55); }
  .rai { --lg: #79c0ff; }
  .rai .slide-head h2 { font-size: 80px; line-height: .95; }
  .rai-fig { pointer-events: none; }
  .rai-fig, .rai-fig svg { position: absolute; inset: 0; width: 1920px; height: 1080px; overflow: visible; }
  .rai-lab { position: absolute; top: 318px; font: 600 15px/1 var(--mono); letter-spacing: .16em; color: #6e7681; }
  .rai-lab-l { left: 110px; } .rai-lab-r { left: 1336px; }
  .rai-p { position: absolute; left: 110px; width: 474px; height: 64px; display: flex; align-items: center; gap: 16px; padding: 0 22px; border-radius: 14px; background: #161b22e0; border: 2px solid #30363d; font: 700 29px/1 var(--sans); color: #f0f6fc; text-align: left; cursor: pointer; transition: border-color .35s, opacity .35s, box-shadow .35s; }
  .active .rai-p, .active .rai-c { animation: rise .5s cubic-bezier(.2,.9,.2,1) backwards calc(var(--i) * 80ms + 200ms); }
  .rai-p svg { width: 34px; height: 34px; flex: none; fill: #9198a1; transition: fill .35s; }
  .rai-p:hover { border-color: #6e7681; }
  .rai-p:focus-visible { outline: 3px solid #4493f8; outline-offset: 3px; }
  .rai-c { position: absolute; left: 1336px; width: 474px; height: 64px; display: flex; align-items: center; gap: 10px; padding: 0 16px; border-radius: 14px; border: 2px solid #30363d; background: #0d1117e0; transition: border-color .35s, opacity .35s; }
  .rai-c code { padding: 5px 11px; border-radius: 8px; border: 1px solid #3d444d; background: #161b22; font: 500 19px/1.2 var(--mono); color: #e6edf3; white-space: nowrap; }
  .rai-rt path { fill: none; stroke: #30363d; stroke-width: 3; transition: stroke .5s calc(var(--i) * 90ms), opacity .35s; }
  .rai.lit .rai-rt path { stroke: #4493f8; stroke-dasharray: 12 9; animation: rai-flow 1.1s linear infinite; }
  .rai.lit .rai-p svg { fill: #79c0ff; }
  .rai.lit .rai-c { border-color: #4493f855; }
  .rai.pick .rai-rt:not(.on) path { opacity: .15; }
  .rai.pick .rai-p:not(.on), .rai.pick .rai-c:not(.on) { opacity: .4; }
  .rai-rt.on path { stroke: #79c0ff; stroke-width: 4; }
  .rai-p.on, .rai-c.on { border-color: #79c0ff; box-shadow: 0 0 40px -12px #4493f888; }
  @keyframes rai-flow { to { stroke-dashoffset: -42; } }
  .rai-hub circle { fill: #161b22; stroke: #6e7681; stroke-width: 3; transition: fill .5s, stroke .5s, filter .5s; }
  .rai-hub-i { opacity: .55; transition: opacity .5s; }
  .rai-hub-n { font: 700 30px var(--sans); fill: #f0f6fc; text-anchor: middle; }
  .rai-hub-r { font: 500 19px var(--mono); fill: #9198a1; text-anchor: middle; }
  .rai.own .rai-hub circle { fill: #4493f826; stroke: #79c0ff; stroke-width: 4; filter: drop-shadow(0 0 26px #4493f899); }
  .rai.own .rai-hub-i { opacity: 1; }
  .rai.own .rai-hub-r { fill: #79c0ff; }
  .rai-ag { opacity: 0; transition: opacity .5s; }
  .rai.agent .rai-ag { opacity: 1; }
  .rai-ag rect { fill: #0d1117; stroke: #6e7681; stroke-width: 2; }
  .rai-ag-n { font: 700 26px var(--sans); fill: #e6edf3; text-anchor: middle; }
  .rai-prop { fill: none; stroke: #4493f8; stroke-width: 3; stroke-dasharray: 12 9; animation: rai-flow 1.1s linear infinite; }
  .rai-ag polygon { fill: #4493f8; }
  .rai-prop-t { font: 600 19px var(--mono); fill: #79c0ff; }
  .rai-no { fill: none; stroke: #db6d28; stroke-width: 3; stroke-dasharray: 4 8; }
  .rai-x { fill: none; stroke: #ffa657; stroke-width: 4; stroke-linecap: round; }
  .rai-no-t { font: 600 19px var(--mono); fill: #ffa657; }
  .rai-foot { position: absolute; left: 110px; top: 975px; font: 500 19px var(--mono); color: #9198a1; }
  .rai-foot b { color: #c9d1d9; font-weight: 600; transition: color .5s; }
  .rai.own .rai-foot b { color: #79c0ff; }
  @media (prefers-reduced-motion: reduce) { .rai.lit .rai-rt path, .rai-prop { animation: none; } .rai-rt path, .rai-hub circle, .rai-ag { transition: none; } }
  .zs { --lg: #d2a8ff; }
  .ek { --lg: #79c0ff; }
  .ek-svg { position: absolute; left: 60px; top: 290px; width: 1800px; height: 600px; overflow: visible; font-family: var(--sans); }
  .ek-area { opacity: 0; } .active .ek-area { animation: ek-slide .7s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 200ms + 300ms); }
  @keyframes ek-slide { from { opacity: 0; transform: translateX(calc(var(--dx, 100%) * .15)); } to { opacity: 1; transform: none; } }
  .ek-hd { font: 600 15px var(--mono); letter-spacing: .12em; } .ek-hd.b { fill: #79c0ff; } .ek-hd.g { fill: #c9d1d9; } .ek-hd.o { fill: #ffa657; }
  .ek-card { fill: #0d1117f5; stroke-width: 2; } .ek-card.b { stroke: #4493f8; } .ek-card.g { stroke: #8b949e; } .ek-card.o { stroke: #f0883e; }
  .ek-card.c { stroke: #4493f8; stroke-dasharray: 8 6; } .ek-card.gt { stroke: #4493f8; fill: #0a1424f5; transition: filter .3s; }
  .ek-who circle { fill: #0d1117; stroke: #4493f8; stroke-width: 2; } .ek-who text { fill: #9198a1; font: 600 14px var(--mono); }
  .ek-t { fill: #f0f6fc; font: 800 24px var(--sans); } .ek-t.s { font-size: 20px; }
  .ek-ti { fill: #f0f6fc; font: 700 22px var(--sans); }
  .ek-tx { fill: #c9d1d9; font: 500 19px var(--sans); } .ek-tx.r { fill: #ffa198; font-weight: 700; }
  .ek-s { fill: #9198a1; font: 600 15px var(--mono); letter-spacing: .04em; }
  .ek-m { fill: #c9d1d9; font: 600 16px var(--mono); } .ek-m.c { text-anchor: middle; } .ek-m.k { fill: #79c0ff; } .ek-m.x { fill: #ff7b72; letter-spacing: .06em; } .ek-m.j { fill: #79c0ff; }
  .ek-ft { fill: #9198a1; font: 600 16px var(--mono); text-anchor: middle; }
  .ek-pill rect { fill: none; stroke-width: 1.5; } .ek-pill text { font: 600 14px var(--mono); text-anchor: middle; }
  .ek-pill.b rect { stroke: #4493f8; fill: #4493f81f; } .ek-pill.b text { fill: #79c0ff; }
  .ek-pill.o rect { stroke: #f0883e; fill: #f0883e1f; } .ek-pill.o text { fill: #ffa657; }
  .ek-pill.y rect { stroke: #6e7681; fill: #ffffff0d; } .ek-pill.y text { fill: #d1d7e0; }
  .ek-task { fill: #161b22; stroke: #8b949e; stroke-width: 1.5; stroke-dasharray: 6 5; }
  .ek-wall { fill: #1a1009eb; stroke: #f0883e; stroke-width: 3; stroke-dasharray: 12 8; }
  .ek-glow { position: absolute; left: 60px; top: 290px; width: 1800px; height: 600px; overflow: visible; pointer-events: none; opacity: 0; }
  .ek-glow rect { fill: #1a1009eb; stroke: #f0883e; stroke-width: 3; stroke-dasharray: 12 8; filter: drop-shadow(0 0 18px #f0883e55); }
  .active .ek-glow { animation: ek-seal 3s ease-in-out infinite 1.5s; } @keyframes ek-seal { 50% { opacity: 1; } }
  .ek-stat { fill: #0d1117; stroke: #f0883e88; stroke-width: 1.5; } #ekStat { fill: #ffa657; }
  .ek-resp, .ek-leak, .ek-cmt, .ek-clean, .ek-x, .ek-ft { opacity: 0; transition: opacity .4s, transform .4s; }
  .ek-shield circle { fill: #0d1117; stroke: #4493f8; stroke-width: 2; }
  .ek-resp rect { fill: #0a1424; stroke: #4493f8; stroke-width: 2; }
  .ek-shield { fill: #79c0ff; opacity: 0; transition: opacity .3s .4s; }
  .ek-leak rect { fill: #220b0b; stroke: #f85149; stroke-width: 2; stroke-dasharray: 8 6; }
  .s4 .ek-leak, .s4 .ek-x, .s5 .ek-resp, .s5 .ek-ft.f5, .s6 .ek-cmt, .s6 .ek-ft.f6, .s7 .ek-clean, .s7 .ek-ft.f7 { opacity: 1; }
  .s5 .ek-shield { opacity: 1; filter: drop-shadow(0 0 8px #4493f855); }
  .s5 .ek-leak text { text-decoration: line-through; } .s5 .ek-leak { opacity: .45; }
  .ek-x { fill: #ff7b72; } .ek-x circle { fill: #0d1117; }
  .s4 .ek-x { filter: drop-shadow(0 0 10px #f8514955); }
  .ek-opt { transition: fill .3s; } .s5 .ek-opt { fill: #79c0ff; font-weight: 800; }
  .s5 .ek-card.gt { filter: drop-shadow(0 0 14px #4493f855); }
  .ek-hl { fill: #79c0ff; font-weight: 700; }
  .s7 .ek-in { opacity: .2; transition: opacity .6s; } .ek-in { transition: opacity .4s; }
  .ek-clean rect { fill: #0d1117; stroke: #f0883e; stroke-width: 3; } .ek-clean text { fill: #ffa657; font: 800 22px var(--mono); letter-spacing: .12em; text-anchor: middle; }
  .ek-lock circle { fill: #0d1117; stroke: #f0883e; stroke-width: 2.5; } .ek-lock { fill: #ffa657; }
  .ek-file { fill: #9198a1; } .ek-file text { fill: #c9d1d9; }
  .ek-file rect { fill: #161b22; stroke: #30363d; stroke-width: 1.5; transition: stroke .3s, filter .3s; }
  .s3 .ek-f2 rect { stroke: #f0883e; filter: drop-shadow(0 0 10px #f0883e55); }
  .ekb { position: absolute; inset: 0; width: 1920px; height: 1080px; pointer-events: none; opacity: 0; font-family: var(--mono); }
  .active .ekb { animation: ekb-in 1.4s cubic-bezier(.26,.86,.44,.985) both; } @keyframes ekb-in { from { opacity: 0; transform: translateX(calc(var(--dx, 100%) * .3)); } to { opacity: 1; transform: none; } }
  .ekb .gm { stroke: #58a6ff14; stroke-width: 1; fill: none; } .ekb .gM { stroke: #58a6ff26; stroke-width: 1; fill: none; }
  .ekb .w { fill: none; stroke: #79c0ff4d; stroke-width: 2; } .ekb .w2 { fill: none; stroke: #79c0ff33; stroke-width: 1.25; }
  .ekb .hz { fill: url(#ekbHatch); stroke: none; }
  .ekb .dm { stroke: #79c0ff40; stroke-width: 1; fill: none; } .ekb .dm.ar { marker-start: url(#ekbAr); marker-end: url(#ekbAr); }
  .ekb .cl { stroke: #79c0ff2e; stroke-width: 1; stroke-dasharray: 22 6 4 6; fill: none; }
  .ekb text { fill: #79c0ff59; font-size: 13px; letter-spacing: .14em; } .ekb text.c { text-anchor: middle; } .ekb text.big { font-size: 18px; font-weight: 700; fill: #79c0ff73; }
  .ekb .dr { stroke-dasharray: 3000; stroke-dashoffset: 3000; } .active .ekb .dr { animation: ekb-draw 3.2s cubic-bezier(.4,.1,.2,1) forwards .2s; } @keyframes ekb-draw { to { stroke-dashoffset: 0; } }
  .ekb .door { fill: none; stroke: #79c0ff33; stroke-width: 1; stroke-dasharray: 4 4; }
  .ek-note rect { fill: #0a1424; stroke: #4493f888; stroke-width: 1.5; }
  .ek-conf rect { fill: #220b0b; stroke: #f85149; stroke-width: 2; transition: filter .3s; } .s3 .ek-conf rect { filter: drop-shadow(0 0 12px #f8514955); }
  .ek-wire { fill: none; stroke: #4493f8; stroke-width: 3; opacity: .45; stroke-dasharray: 1; stroke-dashoffset: 1; transition: opacity .3s, stroke-dashoffset .75s cubic-bezier(.45,0,.55,1); } .ek-wire.o { stroke: #f0883e; } .ek-wire.r { stroke: #f85149; stroke-dasharray: 6 6; stroke-dashoffset: 0; opacity: 0; }
  .s1 #ekP1, .s2 #ekP2, .s3 #ekP3, .s5 #ekP5, .s6 #ekP6 { stroke-dashoffset: 0; } .s4 #ekP4 { opacity: .45; }
  .ek-wire.hot { opacity: 1; filter: drop-shadow(0 0 6px #f0f6fc33); }
  .ek-wl { fill: #79c0ff; font: 600 14px var(--mono); text-anchor: middle; opacity: 0; transition: opacity .4s; } .ek-wl.o { fill: #ffa657; } .s2 .ek-wl:not(.o), .s3 .ek-wl.o { opacity: 1; }
  .igf { --lg: #79c0ff; }
  .igf-svg { position: absolute; left: 60px; top: 290px; width: 1800px; height: 600px; overflow: visible; font-family: var(--sans); }
  .igf-area { opacity: 0; } .active .igf-area { animation: ek-slide .7s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 200ms + 300ms); }
  .igf-hd { font: 600 15px var(--mono); letter-spacing: .12em; } .igf-hd.b { fill: #79c0ff; } .igf-hd.g { fill: #c9d1d9; } .igf-hd.p { fill: #d2a8ff; }
  .igf-card { fill: #0d1117f5; stroke-width: 2; } .igf-card.b { stroke: #4493f8; } .igf-card.g { stroke: #8b949e; } .igf-card.p { stroke: #a371f7; }
  .igf-t { fill: #f0f6fc; font: 800 24px var(--sans); }
  .igf-s { fill: #9198a1; font: 600 15px var(--mono); letter-spacing: .04em; }
  .igf-m { fill: #c9d1d9; font: 600 17px var(--mono); } .igf-m.k { fill: #79c0ff; } .igf-m.v { fill: #d2a8ff; } .igf-m.x { fill: #ffa657; } .igf-m.c { text-anchor: middle; }
  .igf-tx { fill: #c9d1d9; font: 500 19px var(--sans); }
  .igf-pill rect { stroke-width: 1.5; } .igf-pill text { font: 600 14px var(--mono); text-anchor: middle; }
  .igf-pill.b rect { stroke: #4493f8; fill: #4493f81f; } .igf-pill.b text { fill: #79c0ff; }
  .igf-pill.g rect { stroke: #4493f8; fill: #4493f81f; } .igf-pill.g text { fill: #79c0ff; }
  .igf-pill.r rect { stroke: #db6d28; fill: #db6d281f; } .igf-pill.r text { fill: #ffa657; }
  .igf-e > rect { fill: #161b22; stroke: #30363d; stroke-width: 1.5; transition: stroke .3s, filter .3s, opacity .4s; }
  .igf-e .igf-who circle { fill: #0d1117; stroke: #8b949e; stroke-width: 2; } .igf-e .igf-who { fill: #8b949e; }
  .igf-e .igf-a { font: 700 15px var(--mono); letter-spacing: .04em; } .igf-e .igf-a.hi { fill: #79c0ff; } .igf-e .igf-a.lo { fill: #ffa657; }
  .igf-e .igf-a tspan { fill: #9198a1; font-weight: 600; }
  .igf-e .igf-pill, .igf-e .igf-strike { opacity: 0; transition: opacity .3s; }
  .igf-e.on > rect { stroke: #f0f6fc; filter: drop-shadow(0 0 10px #f0f6fc55); }
  .igf-e.ok .igf-pill, .igf-e.no .igf-pill { opacity: 1; }
  .igf-e.ok > rect { stroke: #4493f8; }
  .igf-e.no > rect { stroke: #db6d28; stroke-dasharray: 8 6; fill: #1f1408; }
  .igf-e.no .igf-tx, .igf-e.no .igf-who, .igf-e.no .igf-a { opacity: .45; transition: opacity .4s; } .igf-e.no .igf-strike { opacity: .9; }
  .igf-strike { stroke: #db6d28; stroke-width: 2.5; }
  .igf-code { fill: #0d1117; stroke: #8b949e66; stroke-width: 1.5; }
  .igf-r rect { fill: #161b22; stroke: #30363d; stroke-width: 1.5; transition: stroke .25s, fill .25s, filter .25s; }
  .igf-r.hi rect { fill: #0a1424; stroke: #4493f866; } .igf-r.lo rect { fill: #1f1408; stroke: #db6d2855; }
  .igf-r text { font: 700 17px var(--mono); } .igf-r.hi text { fill: #79c0ff; } .igf-r.lo text { fill: #ffa657; }
  .igf-r .igf-rt { font: 600 13px var(--mono); text-anchor: end; letter-spacing: .06em; opacity: .75; }
  .igf-r.hot rect { stroke-width: 3; } .igf-r.hot.hi rect { stroke: #4493f8; filter: drop-shadow(0 0 12px #4493f855); } .igf-r.hot.lo rect { stroke: #db6d28; filter: drop-shadow(0 0 12px #db6d2855); }
  .igf-th { stroke: #f0f6fc; stroke-width: 2.5; stroke-dasharray: 10 6; } .igf-thl { fill: #f0f6fc; font: 700 13px var(--mono); letter-spacing: .08em; }
  .igf-log rect { fill: #1f1408; stroke: #db6d2888; stroke-width: 1.5; transition: filter .3s; } .igf-log.hot rect { filter: drop-shadow(0 0 12px #db6d2855); }
  .igf-ctx { fill: #110d1a; stroke: #a371f788; stroke-width: 1.5; }
  .igf-c { opacity: 0; transform: translateX(16px); transition: opacity .4s, transform .4s; } .igf-c.on { opacity: 1; transform: none; }
  .igf-c rect { fill: #0a1424; stroke: #4493f8; stroke-width: 1.5; }
  .igf-out { opacity: 0; transition: opacity .5s; } .igf-out.on { opacity: 1; }
  .igf-out rect { fill: #0a1424; stroke: #4493f8; stroke-width: 2; }
  .igf-ft { fill: #9198a1; font: 600 16px var(--mono); text-anchor: middle; opacity: 0; transition: opacity .5s; } .igf-ft.on { opacity: 1; }
  .igf-wire { fill: none; stroke: #8b949e; stroke-width: 2.5; opacity: .14; transition: opacity .3s, stroke .3s; }
  .igf-wire.hot { opacity: 1; stroke: #f0f6fc; filter: drop-shadow(0 0 6px #f0f6fc55); } .igf-wire.hot.g { stroke: #4493f8; } .igf-wire.hot.r { stroke: #db6d28; stroke-dasharray: 6 6; }
  .igf-dot { fill: #f0f6fc; opacity: 0; filter: drop-shadow(0 0 10px #f0f6fc55); } .igf-dot.g { fill: #79c0ff; filter: drop-shadow(0 0 10px #4493f855); } .igf-dot.r { fill: #ffa657; filter: drop-shadow(0 0 10px #db6d2855); }
  .ek-dot { fill: #7ee787; opacity: 0; filter: drop-shadow(0 0 10px #3fb950); } .ek-dot.o { fill: #ffa657; filter: drop-shadow(0 0 10px #f0883e); } .ek-dot.r { fill: #ff7b72; filter: drop-shadow(0 0 10px #f85149); }
  .zs-svg { position: absolute; left: 60px; top: 290px; width: 1800px; height: 600px; overflow: visible; font-family: var(--sans); }
  .zs-area { opacity: 0; } .active .zs-area { animation: rise .7s cubic-bezier(.2,.9,.2,1) both var(--d); }
  .zs-vm { fill: #1c1233f2; stroke: #a371f7; stroke-width: 4; }
  /* the sandbox's pulsing seal glow, blurred once in its own layer behind the diagram and faded by opacity */
  .zs-glow { position: absolute; left: 60px; top: 290px; width: 1800px; height: 600px; overflow: visible; pointer-events: none; opacity: 0; }
  .zs-glow rect { fill: #1c1233f2; stroke: #a371f7; stroke-width: 4; filter: drop-shadow(0 0 22px #a371f755); }
  .active .zs-glow { animation: glow-pulse 3.2s ease-in-out infinite 2.6s; }
  .zs-lock circle { fill: #0d1117; stroke: #a371f7; stroke-width: 3; filter: drop-shadow(0 0 10px #a371f755); }
  .zs-lock .zs-li { fill: #d2a8ff; }
  .zs-vt { fill: #f0f6fc; font: 800 28px var(--sans); }
  .zs-port { fill: #0d1117; stroke: #d2a8ff; stroke-width: 3; }
  /* sealed boundary: a glowing perimeter traces around the sandbox, then the lock snaps shut */
  .zs-ring { fill: none; stroke: #d2a8ff; stroke-width: 4; stroke-dasharray: 1; stroke-dashoffset: 1; filter: drop-shadow(0 0 10px #a371f755); }
  .active .zs-ring { animation: zs-ring .8s cubic-bezier(.6,0,.4,1) both .7s; }
  @keyframes zs-ring { to { stroke-dashoffset: 0; } }
  .zs-li { transform: translateY(-6px); opacity: .5; } .active .zs-li { animation: zs-shackle .18s ease-in both 1.5s; }
  @keyframes zs-shackle { to { transform: none; opacity: 1; } }
  .active .zs-lock circle { animation: zs-snap .5s ease-out both 1.5s; transform-box: fill-box; transform-origin: center; }
  @keyframes zs-snap { 0% { transform: scale(1); } 35% { transform: scale(1.3); filter: drop-shadow(0 0 22px #a371f755); stroke: #d2a8ff; } 100% { transform: scale(1); } }
  .zs-host { fill: #161b22eb; stroke: #6e7681; stroke-width: 2.5; stroke-dasharray: 10 8; }
  .zs-at { font: 600 16px var(--mono); letter-spacing: .1em; } .zs-at.g { fill: #d2a8ff; } .zs-at.h { fill: #9198a1; } .zs-at.f { fill: #d1d7e0; text-anchor: middle; }
  .zs-term { fill: #010409; stroke: #3d444d; stroke-width: 2; }
  .zs-tt { fill: #9198a1; font: 600 16px var(--mono); letter-spacing: .04em; }
  .zs-cmd { fill: #f0f6fc; font: 600 20px var(--mono); white-space: pre; }
  .zs-res { fill: #d2a8ff; font: 600 19px var(--mono); opacity: 0; transition: opacity .3s; } .zs-res.on { opacity: 1; } .zs-res.x { fill: #ffa657; }
  .zs-count { opacity: .3; transition: opacity .4s; } .zs-count.on { opacity: 1; }
  .zs-nokey { fill: #d2a8ff99; } .zs-nokey .x { fill: none; stroke: #d2a8ff; stroke-width: 4; stroke-linecap: round; }
  .zs-zero { fill: #d2a8ff; font: 800 72px var(--sans); }
  .zs-kf { fill: #f0f6fc; font: 700 22px var(--mono); letter-spacing: .1em; }
  .zs-wire { fill: none; stroke: #8b949e; stroke-width: 3; opacity: .25; stroke-dasharray: 2 8; transition: opacity .4s, stroke .4s; }
  .zs-wire.on { opacity: .9; stroke: #d1d7e0; stroke-dasharray: none; } .zs-wire.dead { stroke: #db6d28; opacity: .35; stroke-dasharray: 2 10; }
  .zs-node rect { fill: #24173f; stroke: #a371f7; stroke-width: 2; transition: stroke .3s, filter .3s; }
  .zs-node.got rect { stroke: #d2a8ff; stroke-width: 3; }
  .zs-node.hot rect { filter: drop-shadow(0 0 18px #a371f755); stroke: #f0f6fc; }
  .zs-n { fill: #f0f6fc; font: 700 24px var(--sans); }
  .zs-s { fill: #9198a1; font: 600 16px var(--mono); text-anchor: middle; letter-spacing: .04em; } .zs-s.l { text-anchor: start; }
  .zs-key { fill: #e2c5ff; }
  .zs-fw { fill: #0d1117; stroke: #6e7681; stroke-width: 2.5; }
  .zs-gate { opacity: 0; transition: opacity .25s; } .zs-gate.on { opacity: 1; }
  .zs-gate circle { fill: #0d1117; stroke: #4493f8; stroke-width: 3; } .zs-gate { fill: #79c0ff; }
  .zs-gate.no circle { stroke: #db6d28; filter: drop-shadow(0 0 10px #db6d2855); } .zs-gate.no { fill: #ffa657; }
  .zs-dest-g { opacity: .45; transition: opacity .4s; } .zs-dest-g.hot { opacity: 1; } .zs-dest-g.dim { opacity: .5; }
  .zs-dest { fill: #79c0ff; } .zs-dest.x { fill: #8b949e; }
  .zs-dl { fill: #f0f6fc; font: 700 20px var(--sans); } .zs-dl.x { fill: #9198a1; font: 600 18px var(--mono); }
  .zs-ok { fill: #79c0ff; font: 600 16px var(--mono); letter-spacing: .04em; }
  .zs-no { fill: #ffa657; font: 600 16px var(--mono); text-anchor: middle; text-decoration: line-through; opacity: 0; transition: opacity .3s; } .zs-no.on { opacity: 1; }
  .zs-phase { fill: #f0f6fc; font: 600 20px var(--mono); text-anchor: end; }
  .zs-ill { fill: #9198a1; font: 600 15px var(--mono); letter-spacing: .1em; text-anchor: end; }
  .zs-pk { opacity: 0; } .zs-pk.on { opacity: 1; }
  .zs-pk circle { fill: #0d1117; stroke: #f0f6fc; stroke-width: 3; stroke-dasharray: 4 4; filter: drop-shadow(0 0 8px #f0f6fc55); }
  .zs-pk .zs-pkk { opacity: 0; fill: #1c1233; } .zs-pk.k circle { fill: #d2a8ff; stroke: #f0f6fc; stroke-dasharray: none; filter: drop-shadow(0 0 10px #a371f755); } .zs-pk.k .zs-pkk { opacity: 1; }
  .zs-pk.x circle { stroke: #ffa657; } .zs-pk.stop { opacity: 0; transition: opacity .5s; }
  .zs-pkt { fill: #f0f6fc; font: 600 16px var(--mono); text-anchor: middle; } .zs-pk.k .zs-pkt { fill: #d2a8ff; } .zs-pk.x .zs-pkt { fill: #ffa657; }
  .so-box { position: absolute; top: 0; width: 420px; height: 620px; padding: 30px 22px; border-radius: 22px; border: 2px solid var(--c);
    background: #0d1117ee; box-shadow: 0 0 50px -24px color-mix(in srgb, var(--c) 33%, transparent), inset 0 0 60px -50px color-mix(in srgb, var(--c) 33%, transparent); opacity: 0; transition: box-shadow .5s, border-color .5s; }
  .active .so-box { animation: sec-in .9s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 500ms + 400ms); }
  .so-box.hot { box-shadow: 0 0 90px -10px color-mix(in srgb, var(--c) 33%, transparent), inset 0 0 90px -40px color-mix(in srgb, var(--c) 33%, transparent); }
  .so-box i { font: 600 17px/1 var(--mono); letter-spacing: .18em; color: var(--c); font-style: normal; }
  .so-box h3 { margin: 16px 0 22px; font-size: 44px; line-height: 1; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .so-who { display: flex; align-items: center; gap: 16px; font-size: 25px; color: #d1d7e0; }
  .so-av { width: 62px; height: 62px; border-radius: 50%; display: grid; place-items: center; flex: none; background: #8957e5; }
  .so-av.det { background: #3d444d; }
  .so-av svg { width: 36px; height: 36px; }
  .so-perm { margin-left: auto; white-space: nowrap; font: 600 17px/1 var(--mono); padding: 8px 12px; border-radius: 99px; border: 1px solid var(--c); color: var(--c); background: color-mix(in srgb, var(--c) 12%, transparent); }
  /* the agent's box is a cage: bars that flash orange (blocked) when it tries to write directly */
  .so-cage { position: absolute; inset: 0; border-radius: 20px; pointer-events: none; opacity: .5; transition: opacity .3s;
    background: repeating-linear-gradient(90deg, transparent 0 46px, #a371f733 46px 50px); }
  .so-cage::after { content: ""; position: absolute; inset: 0; border-radius: 20px; opacity: 0; background: repeating-linear-gradient(90deg, transparent 0 46px, #db6d28aa 46px 50px); }
  .so.p-deny:not(.p-safe) .so-cage::after { animation: so-bars .9s ease-out both; }
  @keyframes so-bars { 0%, 40% { opacity: 1; } 20%, 60% { opacity: .3; } 100% { opacity: .9; } }
  .so.p-deny:not(.p-safe) .so-b0 { border-color: #db6d28; box-shadow: 0 0 90px -10px #db6d2855, inset 0 0 90px -40px #db6d2855; }
  .so.p-deny:not(.p-safe) .so-b0 .so-shake { animation: so-shake .45s linear both; }
  @keyframes so-shake { 20% { transform: translateX(-10px); } 40% { transform: translateX(9px); } 60% { transform: translateX(-6px); } 80% { transform: translateX(4px); } }
  .so-term { margin-top: 22px; padding: 16px 10px; border-radius: 12px; background: #010409; border: 1px solid #30363d; font: 500 17px/1.55 var(--mono); color: #d1d7e0; min-height: 132px; }
  .so-term div { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .so-term .l2, .so-term .l3 { opacity: 0; transition: opacity .3s; }
  .so-term .l2 { color: #ffa657; }
  .so-term .l3 { color: #79c0ff; }
  .so.p-deny .so-term .l2, .so.p-safe .so-term .l3 { opacity: 1; }
  .so-term .cur::after { content: "▍"; color: #f0f6fc; animation: blink 1s steps(1) infinite; }
  .so.p-deny .so-term .cur::after { content: none; }
  @keyframes blink { 50% { opacity: 0; } }
  .so-checks { margin: 22px 0 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 12px; }
  .so-checks li { font-size: 24px; color: #9198a1; padding-left: 40px; position: relative; transition: color .3s; }
  .so-checks li::before { content: "·"; position: absolute; left: 0; top: -3px; width: 28px; height: 28px; border-radius: 50%; display: grid; place-items: center;
    font: 700 18px/28px var(--mono); border: 2px solid #3d444d; color: #3d444d; transition: all .3s; }
  .so-checks li.ok { color: #f0f6fc; }
  .so-checks li.ok::before { content: "✓"; border-color: #4493f8; background: #4493f8; color: #0d1117; box-shadow: 0 0 16px #4493f855; }
  .so-arrow { position: absolute; top: 260px; width: 70px; text-align: center; font-size: 60px; color: #3d444d; opacity: 0; }
  .active .so-arrow { animation: sec-arr .5s ease-out both calc(var(--i) * 500ms + 900ms), nudge 1.6s ease-in-out infinite calc(var(--i) * 500ms + 1400ms); }
  .so-call { position: absolute; top: 208px; width: 70px; text-align: center; white-space: nowrap; font: 600 12px/1.2 var(--mono); color: #9198a1; opacity: 0; }
  .active .so-call { animation: rise .5s ease-out both calc(var(--i) * 500ms + 1100ms); }
  /* the proposed issue travels box to box */
  .so-card { position: absolute; top: 442px; width: 380px; height: 150px; padding: 18px 22px; border-radius: 14px; background: #161b22; border: 2px dashed #4493f8;
    box-shadow: 0 10px 40px -10px #000; opacity: 0; transform: scale(.85); overflow: hidden; z-index: 3;
    transition: left .9s cubic-bezier(.6,0,.2,1), opacity .4s, transform .5s cubic-bezier(.3,1.6,.4,1), border-color .4s, box-shadow .4s; }
  .so.p-safe .so-card { opacity: 1; transform: none; }
  .so.p-safe .so-card.moving { transform: translateY(-26px) rotate(-2deg); }
  .so-card .t { display: flex; align-items: center; gap: 12px; font: 600 25px/1.2 var(--sans); color: #f0f6fc; }
  .so-card .t svg { width: 28px; height: 28px; flex: none; }
  .so-card .lb { margin-top: 12px; display: flex; gap: 10px; opacity: 0; transition: opacity .4s; }
  .so.p-run .so-card .lb { opacity: 1; }
  .so-card .pfx { display: none; color: #79c0ff; }
  .so.p-run .so-card .pfx { display: inline; }
  /* front matter on the left, the propose -> scan -> write flow scaled on the right */
  .so-flow { position: absolute; left: 770px; top: 320px; width: 1400px; height: 620px; transform: scale(.771); transform-origin: 0 0; }
  .so-y { position: absolute; left: 70px; top: 320px; width: 660px; padding: 0 0 18px; border-radius: 18px; border: 2px solid #4493f8; background: #010409ee;
    box-shadow: 0 0 60px -26px #4493f855; opacity: 0; overflow: hidden; }
  .active .so-y { animation: sec-in .9s cubic-bezier(.2,.9,.2,1) both 200ms; }
  .so-y .cm-h { display: flex; justify-content: space-between; padding: 14px 24px; border-bottom: 1px solid #30363d; font: 600 17px/1 var(--mono); color: #9198a1; letter-spacing: .06em; }
  .so-y .cm-h b { color: #79c0ff; font-weight: 600; }
  .so-yr { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; padding: 7px 24px; border-left: 4px solid transparent; transition: background .4s, border-color .4s; }
  .so-yr code { font: 500 21px/1.35 var(--mono); color: #d1d7e0; white-space: pre; }
  .so-yr code b { font-weight: 600; color: #79c0ff; }
  .so-yr span { font: 500 17px/1.2 var(--sans); color: #9198a1; text-align: right; white-space: nowrap; }
  .so.p-safe:not(.p-to1) .so-yr.y-ci, .so.p-run .so-yr.y-ap { background: #4493f81f; border-left-color: #4493f8; }
  .so.p-safe:not(.p-to1) .so-yr.y-ci span, .so.p-run .so-yr.y-ap span { color: #f0f6fc; }
  .so-card .lb span { font: 600 16px/1 var(--mono); padding: 6px 12px; border-radius: 99px; border: 1px solid #3d444d; background: #ffffff0d; color: #d1d7e0; }

  /* --- Agent memory: an ordinal lifetime chart picks cache, comment or repo memory; one card per store; the shared save contract (stepped 0..4) --- */
  .mlt { --lg: #d2a8ff; --k: #d2a8ff; }
  .slide-head h2.mlt-h { font-size: 88px; }
  .mlt-chart, .mlt-cards, .mlt-k, .mlt-say { position: absolute; left: 110px; width: 1700px; opacity: 0; }
  .active .mlt-chart, .active .mlt-cards, .active .mlt-k, .active .mlt-say { animation: rise .8s cubic-bezier(.2,.9,.2,1) both var(--d, .3s); }
  .mlt-chart { top: 252px; height: 236px; padding: 14px 26px; box-sizing: border-box; border-radius: 16px; background: #0d1117e8; border: 1.5px solid #3d444d; display: flex; flex-direction: column; gap: 9px; }
  .mlt-ax { display: grid; grid-template-columns: 260px 1fr 1fr 1fr 1fr; font: 600 14px/1 var(--mono); letter-spacing: .08em; color: #9198a1; padding-bottom: 6px; border-bottom: 1px dashed #3d444d; }
  .mlt-ax span:not(:first-child) { text-align: right; }
  .mlt-row { display: grid; grid-template-columns: 260px 1fr; align-items: center; height: 36px; opacity: .25; transition: opacity .5s; }
  .mlt-row.in { opacity: 1; }
  .mlt-row b { font: 600 21px/1 var(--mono); color: #c9d1d9; }
  .mlt-row.on b { color: var(--k); }
  .mlt-track { position: relative; height: 30px; }
  .mlt-bar { position: absolute; left: 0; top: 0; height: 30px; border-radius: 6px; background: #3d444d; transform-origin: left; transform: scaleX(0); transition: transform .9s cubic-bezier(.2,.9,.2,1), background .4s; }
  .mlt-row.in .mlt-bar { transform: none; }
  .mlt-row.in:not(.base) .mlt-bar { background: color-mix(in srgb, var(--k) 45%, #21262d); }
  .mlt-row.on .mlt-bar { background: var(--k); }
  .mlt-bar.fade { -webkit-mask-image: linear-gradient(90deg, #000 70%, transparent); mask-image: linear-gradient(90deg, #000 70%, transparent); }
  .mlt-bar.far { border-radius: 6px 0 0 6px; clip-path: polygon(0 0, calc(100% - 18px) 0, 100% 50%, calc(100% - 18px) 100%, 0 100%); }
  .mlt-bar span { position: absolute; top: 50%; transform: translateY(-50%); left: calc(100% + 14px); white-space: nowrap; font: 600 17px/1 var(--mono); color: #9198a1; }
  .mlt-row.on .mlt-bar span { color: #f0f6fc; }
  .mlt-bar.far span { left: auto; right: 34px; color: #0d1117; }
  .mlt-row:not(.on) .mlt-bar.far span { color: #f0f6fc; }
  .mlt-cards { top: 508px; height: 318px; display: grid; grid-template-columns: repeat(3, 1fr); gap: 24px; --d: .5s; }
  .mlt-card { display: flex; flex-direction: column; gap: 10px; padding: 16px 20px; box-sizing: border-box; border-radius: 16px; background: #0d1117e8; border: 1.5px solid #3d444d; opacity: .2; transform: translateY(14px); transition: opacity .5s, transform .5s, border-color .5s, background .5s; }
  .mlt-card.in { opacity: 1; transform: none; }
  .mlt-card.on { border-color: var(--k); background: linear-gradient(180deg, color-mix(in srgb, var(--k) 12%, #0d1117), #0d1117e8 50%); }
  .mlt-ch { display: flex; flex-direction: column; gap: 6px; margin-bottom: 2px; }
  .mlt-ch b { font: 700 28px/1 var(--mono); color: #f0f6fc; }
  .mlt-card.on .mlt-ch b { color: var(--k); }
  .mlt-ch small { font: 500 17px/1.2 var(--sans); color: #9198a1; }
  .mlt-f { display: grid; grid-template-columns: 118px 1fr; align-items: baseline; gap: 10px; font: 500 19px/1.25 var(--sans); color: #d1d7e0; padding: 2px 6px; margin: 0 -6px; border-radius: 6px; transition: background .4s, color .4s; }
  .mlt-f small { font: 600 13px/1 var(--mono); letter-spacing: .1em; color: #9198a1; }
  .mlt-f.hot { background: color-mix(in srgb, var(--k) 16%, transparent); color: #f0f6fc; }
  .mlt-f.hot small { color: var(--k); }
  .mlt-fm { margin: auto 0 0; padding: 10px 12px; border-radius: 8px; background: #151b23; border: 1px solid #30363d; display: flex; flex-direction: column; gap: 4px; font: 500 17px/1.2 var(--mono); color: #c9d1d9; white-space: pre; }
  .mlt-k { top: 846px; height: 56px; display: flex; align-items: center; gap: 30px; padding: 0 22px; box-sizing: border-box; border-radius: 14px; border: 1.5px solid #3d444d; font: 600 19px/1 var(--sans); color: #c9d1d9; white-space: nowrap; --d: .7s; transition: border-color .5s, background .5s; }
  .mlt-k > span { opacity: .3; transition: opacity .5s; }
  .mlt-k i { font-style: normal; color: var(--k); margin-right: 8px; }
  .mlt-k .nx { margin-left: auto; font: 600 16px/1 var(--mono); color: #9198a1; }
  .mlt-k.in { border-color: var(--k); background: color-mix(in srgb, var(--k) 10%, #0d1117); }
  .mlt-k.in > span { opacity: 1; }
  .mlt-say { top: 930px; margin: 0; font: 500 30px/1.3 var(--sans); color: #c9d1d9; --d: .8s; }
  .mlt.fin .mlt-say { color: #f0f6fc; font-weight: 700; }

  /* --- durable execution: a run requests continuation, checkpoints its native session and dispatches the next run, which restores it and resumes --- */
  .dur { --lg: #d2a8ff; }
  .dur-svg { left: 150px; top: 290px; width: 1620px; height: 640px; }
  .active .dur-svg { animation: rise .9s cubic-bezier(.2,.9,.2,1) both .35s; }
  .dur-card .sfl-card { transition: stroke .4s, filter .4s; }
  .dur-card.bad .sfl-card { stroke: #db6d28; filter: drop-shadow(0 0 10px #db6d2855); }
  .dur-card.good .sfl-card { stroke: #4493f8; filter: drop-shadow(0 0 14px #4493f855); }
  .dur-svg .sfl-title { font-size: 16px; }
  .dur-st { fill: #9198a1; font: 600 17px var(--mono); text-anchor: end; transition: fill .3s; }
  .dur-st.ko { fill: #ffa657; } .dur-st.ok { fill: #a5d6ff; } .dur-st.b { fill: #79c0ff; }
  .dur-chip rect { fill: #161b22; stroke: #3d444d; stroke-width: 2; transition: all .3s; }
  .dur-chip .n { fill: #c9d1d9; font: 600 20px var(--mono); } .dur-chip .d { fill: #9198a1; font: 500 14px var(--mono); }
  .dur-chip .c { text-anchor: middle; }
  .dur-chip.on rect { fill: #8957e533; stroke: #ab7df8; filter: drop-shadow(0 0 12px #ab7df855); } .dur-chip.on .n { fill: #f0f6fc; }
  .dur-chip.ok.on rect { fill: #1f6feb33; stroke: #4493f8; filter: drop-shadow(0 0 12px #4493f855); }
  .dur-cell { fill: #21262d; stroke: #30363d; stroke-width: 1; transition: fill .25s, stroke .25s; }
  .dur-cell.on { fill: #8957e5; stroke: #ab7df8; }
  .dur-cell.x { fill: #d2a8ff; stroke: #f0f6fc; animation: dur-blink .5s steps(2) 3; }
  .dur-cell.rest { fill: #8957e533; stroke: #ab7df8; stroke-dasharray: 4 3; }
  .dur-cell.new { fill: #1f6feb; stroke: #79c0ff; }
  @keyframes dur-blink { 50% { fill: #21262d; } }
  .dur-ax { fill: #9198a1; font: 500 16px var(--mono); }
  .dur-cut { opacity: 0; transition: opacity .3s; } .dur-cut.on { opacity: 1; }
  .dur-cut line { stroke: #ab7df8; stroke-width: 3; stroke-dasharray: 6 5; } .dur-cut text { fill: #d2a8ff; font: 600 16px var(--mono); }
  .dur-disp { opacity: 0; transition: opacity .3s; } .dur-disp.on { opacity: 1; }
  .dur-if { fill: #c297ff; font: 600 18px var(--mono); } .dur-ifd { fill: #9198a1; font: 500 14px var(--mono); }
  .dur-code { fill: #c9d1d9; font: 500 20px var(--mono); } .dur-code.k { fill: #c297ff; font-weight: 600; }
  .dur-exp { fill: #e3b341; font: 600 13px var(--mono); letter-spacing: .12em; text-anchor: end; }
  .dur-svg .sfl-row .k { fill: #79c0ff; }
  .dur-svg .sfl-row .ok { fill: #79c0ff; } .dur-svg .sfl-row .ko { fill: #ffa657; }
  .dur-foot { position: absolute; left: 150px; top: 960px; font: 500 22px/1 var(--mono); color: #9198a1; opacity: 0; }
  .dur-foot b { color: #f0f6fc; font-weight: 600; }
  .active .dur-foot { animation: rise .6s ease-out both 1.6s; }
  /* Agentic Engineering: Don’t Run the Agent, Memory with a History, Agents Trigger Agents */
  .dra { --lg: #d2a8ff; }
  /* --- Memory with a History: swimlane over two runs; branch → projection → agent → trusted append, handed to the next run (stepped 0..4) --- */
  .mhs { --lg: #d2a8ff; --k: #d2a8ff; }
  .slide-head h2.mhs-h { font-size: 84px; }
  .mhs-grid, .mhs-say { position: absolute; left: 110px; width: 1700px; opacity: 0; }
  .active .mhs-grid, .active .mhs-say { animation: rise .8s cubic-bezier(.2,.9,.2,1) both var(--d, .3s); }
  .mhs-grid { top: 250px; height: 640px; display: grid; grid-template-columns: 270px 1fr 64px 1fr; grid-template-rows: 40px 168px 128px 128px 128px; gap: 12px; }
  .mhs-run { grid-row: 1; display: flex; align-items: baseline; gap: 14px; padding: 0 4px; border-bottom: 1px dashed #3d444d; }
  .mhs-run b { font: 700 20px/1 var(--mono); letter-spacing: .12em; color: #f0f6fc; }
  .mhs-run small { font: 500 17px/1 var(--mono); color: #9198a1; }
  .mhs-run:last-of-type { opacity: .35; transition: opacity .5s; }
  .mhs-grid.r2 .mhs-run:last-of-type { opacity: 1; }
  .mhs-lanes { grid-row: 2 / 6; grid-column: 1; display: grid; grid-template-rows: 168px 128px 128px 128px; gap: 12px; }
  .mhs-lane { display: flex; flex-direction: column; justify-content: center; gap: 8px; padding: 0 18px; border-left: 3px solid #3d444d; transition: border-color .4s; }
  .mhs-lane b { font: 600 21px/1.1 var(--mono); color: #c9d1d9; transition: color .4s; }
  .mhs-lane small { font: 500 16px/1.2 var(--sans); color: #9198a1; }
  .mhs-lane.on { border-color: var(--k); }
  .mhs-lane.on b { color: var(--k); }
  .mhs-cell { box-sizing: border-box; padding: 14px 18px; border-radius: 14px; border: 1.5px dashed #30363d; background: #0d111766; display: flex; flex-direction: column; justify-content: center; gap: 10px; transition: border-color .5s, background .5s; }
  .mhs-cell > * { opacity: 0; transform: translateY(8px); transition: opacity .5s, transform .5s; }
  .mhs-cell.in { border-style: solid; border-color: #3d444d; background: #0d1117ee; }
  .mhs-cell.in > * { opacity: 1; transform: none; }
  .mhs-cell.on { border-color: var(--k); background: linear-gradient(180deg, color-mix(in srgb, var(--k) 10%, #0d1117), #0d1117ee 60%); }
  .mhs-jl { display: flex; flex-direction: column; gap: 4px; }
  .mhs-rec { font: 500 17px/1.35 var(--mono); color: #c9d1d9; white-space: nowrap; padding: 0 6px; margin: 0 -6px; border-radius: 5px; }
  .mhs-rec u { text-decoration: none; display: inline-block; width: 26px; color: #6e7681; }
  .mhs-rec em { font-style: normal; color: #79c0ff; }
  .mhs-rec b { font-weight: 600; color: #f0f6fc; }
  .mhs-rec.new { background: color-mix(in srgb, var(--k) 20%, transparent); }
  .mhs-rec.new u, .mhs-rec.new b { color: var(--k); }
  .mhs-db { display: grid; grid-template-columns: 120px 1fr; font: 500 18px/1.45 var(--mono); color: #c9d1d9; }
  .mhs-db > div { display: contents; }
  .mhs-db .hd span { color: #9198a1; font-size: 15px; letter-spacing: .08em; text-transform: uppercase; border-bottom: 1px solid #30363d; }
  .mhs-db .new span { color: var(--k); font-weight: 700; }
  .mhs-db small { grid-column: 1 / -1; margin-top: 6px; font: 500 15px/1 var(--mono); color: #6e7681; }
  .mhs-call { display: grid; grid-template-columns: 160px 1fr auto; align-items: center; gap: 12px; font: 500 18px/1.2 var(--sans); color: #d1d7e0; white-space: nowrap; }
  .mhs-call code { font: 600 17px/1 var(--mono); color: #79c0ff; }
  .mhs-call i { font: 600 16px/1 var(--mono); font-style: normal; padding: 5px 10px; border-radius: 99px; border: 1px solid #3d444d; color: #c9d1d9; }
  .mhs-call.q i { border-style: dashed; border-color: #ffa657; color: #ffa657; }
  .mhs-call.ok i { border-color: var(--k); color: var(--k); background: color-mix(in srgb, var(--k) 12%, transparent); }
  .mhs-note { font: 500 16px/1 var(--mono); color: #9198a1; }
  .mhs-chips { display: flex; flex-wrap: wrap; gap: 10px; }
  .mhs-chips span { font: 600 17px/1 var(--mono); padding: 9px 13px; border-radius: 99px; border: 1px solid #3d444d; color: #c9d1d9; background: #161b22; }
  .mhs-chips .hot { border-color: var(--k); color: #0d1117; background: var(--k); }
  .mhs-chips .dim { border-style: dashed; color: #6e7681; background: none; }
  .mhs-hand { position: relative; opacity: 0; transition: opacity .4s; }
  .mhs-hand.in { opacity: 1; }
  .mhs-hand i { position: absolute; background: var(--k); }
  .mhs-hand .v { left: 31px; top: 112px; width: 3px; height: 414px; transform-origin: bottom; transform: scaleY(0); transition: transform .8s cubic-bezier(.2,.9,.2,1) .2s; }
  .mhs-hand .b { left: -12px; top: 524px; width: 46px; height: 3px; }
  .mhs-hand .t { left: 31px; top: 111px; width: 33px; height: 3px; transform: scaleX(0); transform-origin: left; transition: transform .3s ease-out 1s; }
  .mhs-hand .t::after { content: ""; position: absolute; right: -12px; top: -6px; border: 7.5px solid transparent; border-left: 12px solid var(--k); border-right: 0; }
  .mhs-hand.in .v, .mhs-hand.in .t { transform: none; }
  .mhs-say { top: 924px; margin: 0; font: 500 30px/1.3 var(--sans); color: #c9d1d9; --d: .6s; }
  .mhs.fin .mhs-say { color: #f0f6fc; font-weight: 700; }
  .att { --lg: #d2a8ff; }
  .aex-svg { left: 150px; top: 300px; width: 1620px; height: 620px; }
  .active .aex-svg { animation: rise .9s cubic-bezier(.2,.9,.2,1) both .35s; }
  .aex-t { fill: #f0f6fc; font: 600 19px var(--mono); }
  .aex-c { fill: #c9d1d9; font: 500 16px var(--mono); } .aex-c.k { fill: #c297ff; font-weight: 600; }
  .aex-d { fill: #9198a1; font: 500 14px var(--mono); }
  .aex-st { fill: #9198a1; font: 600 16px var(--mono); transition: fill .3s; }
  .aex-st.ok { fill: #3fb950; } .aex-st.ko { fill: #ff7b72; } .aex-st.b { fill: #79c0ff; } .aex-st.y { fill: #e3b341; }
  .aex-row { opacity: 0; transition: opacity .35s; } .aex-row.on { opacity: 1; } .aex-row.new.on .aex-c { fill: #3fb950; }
  .aex-chip { opacity: .3; transition: opacity .35s; } .aex-chip.on { opacity: 1; }
  .aex-chip rect { fill: #161b22; stroke: #3d444d; stroke-width: 2; transition: stroke .35s, filter .35s; }
  .aex-chip.on rect { stroke: var(--c, #ab7df8); filter: drop-shadow(0 0 8px var(--c, #ab7df8)); }
  .aex-foot { position: absolute; left: 150px; top: 940px; font: 500 22px/1 var(--mono); color: #9198a1; opacity: 0; }
  .aex-foot b { color: #f0f6fc; font-weight: 600; }
  .active .aex-foot { animation: rise .6s ease-out both 1.6s; }
  .dra-skipt { fill: #ffa657; font: 700 24px var(--mono); letter-spacing: .12em; }
  .dra-rail { stroke: #db6d28; stroke-width: 2; stroke-dasharray: 6 8; opacity: .5; }
  .dra-pipe { stroke: #3d444d; stroke-width: 4; stroke-dasharray: 10 8; }
  .dra-src { fill: #8957e5; stroke: #ab7df8; stroke-width: 2; }
  .dra-up { stroke: #db6d28; stroke-width: 2; stroke-dasharray: 4 6; opacity: .15; transition: opacity .3s; } .dra-gate.on .dra-up { opacity: .8; }
  .dra-out { fill: #ffa657; font: 600 16px var(--mono); text-anchor: middle; opacity: 0; transition: opacity .3s; } .dra-out.on { opacity: 1; }
  .dra-park { fill: #ffa657; opacity: 0; transition: opacity .3s; } .dra-park.on { opacity: 1; filter: drop-shadow(0 0 6px #db6d2855); }
  .dra-bar { fill: #30363d; transition: fill .3s, filter .3s; } .dra-gate.on .dra-bar { fill: var(--c); }
  .dra-gate.shut .dra-bar { fill: #db6d28; filter: drop-shadow(0 0 12px #db6d2855); }
  .dra-card { opacity: .3; transition: opacity .4s; } .dra-gate.on .dra-card { opacity: 1; } .dra-gate.on .dra-card .sfl-card { stroke: var(--c); }
  .dra-gate .aex-t { font-size: 17px; } .dra-gate .aex-c { font-size: 15px; } .dra-gate .aex-d { font-size: 13px; }
  .dra-pill { fill: var(--c); fill-opacity: .16; stroke: var(--c); stroke-width: 1.5; }
  .dra-cost { fill: var(--c); font: 600 15px var(--mono); text-anchor: middle; }
  .dra-exp { fill: #e3b341; font: 600 12px var(--mono); letter-spacing: .12em; text-anchor: middle; }
  .dra-eng.on .sfl-card { stroke: #ab7df8; filter: drop-shadow(0 0 14px #ab7df855); }
  .dra-adm { opacity: .45; transition: opacity .4s; } .dra-adm.on { opacity: 1; }
  .dra-adm rect { fill: #0d1117e8; stroke: #9198a1; stroke-width: 2; stroke-dasharray: 6 6; }
  .dra-tok { fill: #f0f6fc; filter: drop-shadow(0 0 8px currentColor); opacity: 0; }
  .att-edge { fill: none; stroke: #3d444d; stroke-width: 2; stroke-dasharray: 8 8; transition: stroke .4s; }
  .att-run.on .att-edge { stroke: #ab7df8; } .att-run.done .att-edge { stroke: #79c0ff; }
  .att-tag { fill: #9198a1; font: 600 14px var(--mono); letter-spacing: .04em; }
  /* --- Agents that debug agents: one synthetic run traced across logs, audit and fix panels (stepped 0..5) --- */
  .dbg { --lg: #d2a8ff; --k: #d2a8ff; --x: #ffa657; }
  .slide-head h2.dbg-h { font-size: 84px; }
  .dbg-bar, .dbg-ps, .dbg-say { position: absolute; opacity: 0; }
  .active .dbg-bar, .active .dbg-ps, .active .dbg-say { animation: rise .8s cubic-bezier(.2,.9,.2,1) both var(--d, .3s); }
  .dbg-bar { left: 110px; top: 262px; width: 1700px; height: 66px; display: flex; align-items: center; gap: 14px; padding: 0 26px; box-sizing: border-box; border-radius: 14px; background: #0d1117f0; border: 1.5px solid color-mix(in srgb, var(--k) 55%, #3d444d); font: 600 26px/1 var(--mono); color: #f0f6fc; white-space: nowrap; }
  .dbg-bar b { color: var(--k); }
  .dbg-bar.idle .dbg-call-t { font-family: var(--sans); font-weight: 500; color: #c9d1d9; }
  .dbg-bar small { margin-left: auto; font: 600 15px/1 var(--mono); letter-spacing: .1em; color: #9198a1; }
  .dbg-ps { left: 110px; top: 352px; width: 1700px; height: 538px; display: grid; grid-template-columns: 470px 1fr 540px; gap: 24px; --d: .45s; }
  .dbg-p { display: flex; flex-direction: column; min-width: 0; padding: 18px 20px; box-sizing: border-box; border-radius: 16px; background: #0d1117e8; border: 1.5px solid #3d444d; opacity: .3; transition: opacity .5s, border-color .5s, background .5s; }
  .dbg-p.in { opacity: 1; }
  .dbg-p.on { border-color: var(--k); background: linear-gradient(180deg, color-mix(in srgb, var(--k) 12%, #0d1117), #0d1117e8 45%); }
  .dbg-ph { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; white-space: nowrap; }
  .dbg-ph i { display: grid; place-items: center; width: 34px; height: 34px; border-radius: 99px; border: 2px solid var(--k); font: normal 700 17px/1 var(--mono); color: var(--k); }
  .dbg-p.on .dbg-ph i { background: var(--k); color: #0d1117; }
  .dbg-ph b { font: 700 28px/1 var(--mono); color: #f0f6fc; }
  .dbg-ph small { margin-left: auto; overflow: hidden; text-overflow: ellipsis; font: 600 14px/1 var(--mono); letter-spacing: .06em; color: #9198a1; }
  .dbg-runs, .dbg-evs { display: flex; flex-direction: column; gap: 8px; }
  .dbg-run { display: grid; grid-template-columns: 90px 1fr auto 30px; align-items: center; gap: 12px; height: 54px; padding: 0 14px; border-radius: 10px; border: 1px solid #30363d; background: #151b23; font: 500 20px/1 var(--mono); color: #c9d1d9; transition: border-color .4s, background .4s; }
  .dbg-run b { color: #f0f6fc; }
  .dbg-run span { color: #9198a1; font-size: 17px; }
  .dbg-run em { font-style: normal; font-size: 16px; color: #9198a1; }
  .dbg-run i { font: normal 700 22px/1 var(--sans); color: var(--k); text-align: center; }
  .dbg-run.bad i { color: var(--x); }
  .dbg-run.bad.hot { border-color: var(--x); background: color-mix(in srgb, var(--x) 14%, #0d1117); }
  .dbg.drill .dbg-run:not(.bad) { opacity: .45; }
  .dbg-foot { margin: auto 2px 0; font: 500 18px/1.3 var(--sans); color: #9198a1; }
  .dbg-ev { display: grid; grid-template-columns: 62px 78px 1fr 24px; align-items: center; gap: 10px; height: 40px; padding: 0 12px; border-radius: 8px; border-left: 3px solid #30363d; font: 500 17px/1 var(--mono); color: #c9d1d9; opacity: 0; transform: translateX(24px); transition: opacity .4s, transform .4s; }
  .dbg-ev span:nth-of-type(2) { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .dbg-ev em { font-style: normal; color: #9198a1; font-size: 15px; }
  .dbg-k { font-size: 13px; letter-spacing: .06em; text-transform: uppercase; color: #9198a1; }
  .dbg-ev i { font: normal 700 18px/1 var(--sans); color: var(--k); }
  .dbg-ev.ko { border-left-color: var(--x); background: color-mix(in srgb, var(--x) 12%, transparent); }
  .dbg-ev.ko i { color: var(--x); }
  .dbg-ev.in { opacity: 1; transform: none; }
  .dbg-ev.in:nth-child(2) { transition-delay: .12s; } .dbg-ev.in:nth-child(3) { transition-delay: .24s; } .dbg-ev.in:nth-child(4) { transition-delay: .36s; } .dbg-ev.in:nth-child(5) { transition-delay: .48s; } .dbg-ev.in:nth-child(6) { transition-delay: .6s; }
  .dbg-find { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; margin-top: auto; opacity: .15; transition: opacity .5s; }
  .dbg-find > div { padding: 12px 14px; border-radius: 10px; border: 1.5px solid #30363d; }
  .dbg-find small { display: block; font: 600 13px/1 var(--mono); letter-spacing: .1em; color: #9198a1; }
  .dbg-find b { display: block; margin-top: 8px; font: 700 20px/1.2 var(--sans); color: #f0f6fc; }
  .dbg-find span { display: block; margin-top: 4px; font: 600 17px/1.2 var(--mono); color: var(--x); }
  .dbg-find.in { opacity: 1; }
  .dbg-find.in > div { border-color: var(--k); }
  .dbg-diff { margin: 0; padding: 12px 14px; border-radius: 10px; border: 1px solid #30363d; background: #151b23; display: flex; flex-direction: column; gap: 6px; font: 500 19px/1.2 var(--mono); color: #c9d1d9; white-space: pre; opacity: .15; transition: opacity .5s; }
  .dbg-fn { font-size: 14px; color: #9198a1; margin-bottom: 2px; }
  .dbg-diff .del { color: var(--x); text-decoration: line-through; text-decoration-color: color-mix(in srgb, var(--x) 60%, transparent); }
  .dbg-diff .add { color: var(--k); background: color-mix(in srgb, var(--k) 14%, transparent); border-radius: 4px; }
  .dbg-ok { display: flex; align-items: center; gap: 10px; margin-top: 12px; font: 600 18px/1 var(--mono); color: #c9d1d9; opacity: .15; transition: opacity .5s .4s; }
  .dbg-ok i { font: normal 700 20px/1 var(--sans); color: var(--k); }
  .dbg-diff.in, .dbg-ok.in { opacity: 1; }
  .dbg-cmp { margin-top: auto; padding: 12px 14px; border-radius: 10px; border: 1.5px solid #30363d; display: flex; flex-direction: column; gap: 8px; opacity: .15; transition: opacity .5s, border-color .5s; }
  .dbg-cmp small { font: 600 13px/1 var(--mono); letter-spacing: .1em; color: #9198a1; }
  .dbg-cmp div { display: grid; grid-template-columns: 1fr auto auto; gap: 14px; align-items: baseline; font: 500 18px/1.1 var(--mono); color: #c9d1d9; }
  .dbg-cmp s { color: var(--x); }
  .dbg-cmp b { color: var(--k); }
  .dbg-cmp.in { opacity: 1; border-color: var(--k); }
  .dbg-eh, .dbg-cmp .dbg-eh { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin: -8px -6px -8px 0; }
  .dbg-fn.dbg-eh { margin: -6px -6px -4px 0; }
  .dbg-ok .evb { margin-left: auto; }
  .dbg-say { left: 110px; top: 924px; width: 1700px; margin: 0; font: 500 30px/1.3 var(--sans); color: #c9d1d9; --d: .8s; }
  .dbg.fin .dbg-say { color: #f0f6fc; font-weight: 700; }
  /* Unified Agent Session: one aw_session.jsonl record (provenance-tagged event lines, any engine); audit, graders and agents each read their lines of it */
  .uas { --lg: #79c0ff; }
  .slide-head h2.uas-h { font-size: 72px; line-height: 1; }
  .uas-tag { display: inline-block; margin-left: 18px; padding: 5px 10px; border-radius: 6px; border: 1px solid #3d444d; font: 600 14px/1 var(--mono); letter-spacing: .14em; color: #9198a1; vertical-align: 2px; }
  .uas-svg { position: absolute; left: 110px; top: 310px; width: 1700px; height: 600px; overflow: visible; }
  .uas-card { fill: #0d1117e8; stroke: #3d444d; stroke-width: 2; transition: stroke .4s, filter .4s; }
  .uas-ttl { fill: #9198a1; font: 500 16px var(--mono); letter-spacing: .08em; }
  .uas-ill { fill: #9198a1; font: 600 13px var(--mono); letter-spacing: .14em; text-anchor: end; }
  .uas-ln { opacity: 0; transition: opacity .35s; } .uas-ln.in { opacity: 1; } .uas-ln.dim { opacity: .28; }
  .uas-ln rect { fill: transparent; transition: fill .3s; } .uas-ln.hot rect { fill: #4493f826; }
  .uas-ln text { font: 500 19px var(--mono); }
  .uas-ln .ix { fill: #6e7681; font-size: 15px; text-anchor: end; } .uas-ln .cp { fill: #9198a1; font-size: 15px; } .uas-ln .ty { fill: #f0f6fc; } .uas-ln .dt { fill: #9198a1; font-size: 17px; }
  .uas-ln .sec { fill: #79c0ff; font-weight: 700; }
  .uas-eng { opacity: 0; transition: opacity .3s; } .uas-eng.on { opacity: 1; }
  .uas-pane { opacity: 0; transition: opacity .45s; } .uas-pane.on { opacity: 1; }
  .uas-pane text { font: 500 17px var(--mono); fill: #c9d1d9; }
  .uas-pane .lbl { fill: #79c0ff; font: 600 14px var(--mono); letter-spacing: .1em; }
  .uas-pane .brk { stroke: #79c0ff; stroke-width: 2; fill: none; }
  .uas-pane .nm { fill: #9198a1; font-size: 16px; text-anchor: middle; } .uas-pane .nm.on { fill: #f0f6fc; }
  .uas-pane .ring { fill: none; stroke: #4493f8; stroke-width: 3; opacity: 0; transition: opacity .25s; } .uas-pane .ring.on { opacity: 1; }
  .uas-rd { opacity: 0; transition: opacity .45s; } .uas-rd.in { opacity: .45; } .uas-rd.on { opacity: 1; }
  .uas-rd.on .uas-card { stroke: #4493f8; filter: drop-shadow(0 0 12px #4493f855); }
  .uas-rd .nm { fill: #f0f6fc; font: 700 24px var(--sans); } .uas-rd .cmd { fill: #c9d1d9; font: 500 18px var(--mono); } .uas-rd .out { fill: #9198a1; font: 500 18px var(--mono); }
  .uas-rd.on .out { fill: #79c0ff; }
  .uas-w { fill: none; stroke: #4493f8; stroke-width: 2.5; stroke-dasharray: 8 8; opacity: 0; transition: opacity .4s; } .uas-w.on { opacity: .85; animation: uas-flow 1s linear infinite; }
  @keyframes uas-flow { to { stroke-dashoffset: -16; } }
  @media (prefers-reduced-motion: reduce) { .uas-w.on { animation: none; } }
  .uas-say { position: absolute; left: 110px; top: 924px; width: 1700px; margin: 0; font: 500 30px/1.3 var(--sans); color: #c9d1d9; }
  .uas.fin .uas-say { color: #f0f6fc; font-weight: 700; }
  /* --- agl: An Agent Is a Loop (engine, conversation, cloud LLM; cached / uncached / output tokens; illustrative ledger) --- */
  .agl { --lg: #d2a8ff; }
  .agl-svg { position: absolute; left: 110px; top: 300px; width: 1700px; height: 740px; overflow: visible; font-family: var(--sans); }
  .agl-zone { fill: #0d1117b3; stroke: #30363d; stroke-width: 2; }
  .agl-llm { transition: stroke .3s; } .agl-llm.on { stroke: #ab7df8; stroke-width: 3; }
  .agl-zt { fill: #9198a1; font: 700 16px var(--mono); letter-spacing: .14em; }
  .agl-cloud { fill: #ab7df826; stroke: #d2a8ff; stroke-width: 3; }
  .agl-st { fill: #f0f6fc; font: 600 24px var(--mono); } .agl-sub { fill: #9198a1; font: 500 18px var(--sans); }
  .agl-cl rect { fill: transparent; transition: fill .3s; } .agl-cl text { fill: #8b949e; font: 500 17px var(--mono); transition: fill .3s; }
  .agl-cl.hot rect { fill: #8957e540; } .agl-cl.hot text { fill: #f0f6fc; }
  .agl-tool { fill: #161b22; stroke: #ab7df8; stroke-width: 2; } .agl-tt { fill: #d2a8ff; font: 600 18px var(--mono); text-anchor: middle; }
  .agl-term { fill: #010409; stroke: #30363d; stroke-width: 2; } .agl-tl { fill: #c9d1d9; font: 500 16px var(--mono); }
  .agl-row { opacity: 0; transition: opacity .4s; } .agl-row.on { opacity: 1; }
  .agl-row .bg { fill: #161b22; stroke: #484f58; stroke-width: 2; transition: stroke .3s; } .agl-row .sw { fill: #484f58; }
  .agl-row .ro { fill: #9198a1; font: 700 15px var(--mono); letter-spacing: .1em; } .agl-row .tx { fill: #e6edf3; font: 500 17px var(--mono); }
  .agl-row .tk { fill: #c9d1d9; font: 600 16px var(--mono); text-anchor: end; } .agl-row .tg { fill: #9198a1; }
  .agl-row.s-c .bg { stroke: #4493f8; } .agl-row.s-c .sw { fill: url(#agl-hatch); } .agl-row.s-c .tg { fill: #79c0ff; }
  .agl-row.s-u .bg { stroke: #db6d28; } .agl-row.s-u .sw { fill: #db6d28; } .agl-row.s-u .tg { fill: #ffa657; }
  .agl-row.s-o .bg { stroke: #ab7df8; stroke-dasharray: 8 6; } .agl-row.s-o .sw { fill: #ab7df8; } .agl-row.s-o .tg { fill: #d2a8ff; }
  .agl-row.s-p .bg { stroke-dasharray: 4 6; }
  .agl-strip { transition: opacity .3s; } .agl-strip.off { opacity: 0; }
  .agl-rq { fill: #c9d1d9; font: 500 17px var(--mono); text-anchor: end; }
  .agl-track { fill: #0d1117; stroke: #30363d; stroke-width: 2; }
  .agl .sg { transition: x .4s, width .4s; } .agl .sg.c { fill: url(#agl-hatch); stroke: #4493f8; stroke-width: 2; }
  .agl .sg.u { fill: #db6d28; } .agl .sg.o { fill: #ab7df833; stroke: #d2a8ff; stroke-width: 3; stroke-dasharray: 8 5; }
  .agl-lg { font: 600 17px var(--mono); } .agl-lg .c { fill: #79c0ff; } .agl-lg .u { fill: #ffa657; } .agl-lg .o { fill: #d2a8ff; } .agl-lg .m { fill: #8b949e; }
  .agl-w { fill: none; stroke: #484f58; stroke-width: 3; stroke-dasharray: 6 8; transition: stroke .3s; } .agl-w.hot { stroke: #ab7df8; stroke-dasharray: none; }
  .agl-dot { fill: #d2a8ff; opacity: 0; }
  .agl-led { position: absolute; left: 1220px; top: 510px; width: 590px; box-sizing: border-box; padding: 18px 22px; border: 2px solid #30363d; border-radius: 18px; background: #0d1117e6; color: #e6edf3; }
  .agl-lh { display: flex; justify-content: space-between; align-items: baseline; font: 600 15px var(--mono); color: #9198a1; letter-spacing: .04em; }
  .agl-lh b { font: 700 18px var(--mono); color: #f0f6fc; letter-spacing: .12em; text-transform: uppercase; }
  .agl-tb { width: 100%; margin-top: 8px; border-collapse: collapse; font: 500 19px var(--mono); }
  .agl-tb th, .agl-tb td { padding: 5px 4px; text-align: left; font-weight: 500; } .agl-tb thead th { font-size: 14px; color: #8b949e; letter-spacing: .08em; text-transform: uppercase; }
  .agl-tb .r, .agl-tb .n { text-align: right; } .agl-tb td.r { color: #8b949e; }
  .agl-tb .sw { display: inline-block; width: 14px; height: 14px; margin-right: 10px; border-radius: 3px; vertical-align: -1px; }
  .agl-tb .k-c .sw { background: repeating-linear-gradient(45deg, #79c0ff 0 3px, #4493f833 3px 7px); border: 1px solid #4493f8; } .agl-tb .k-c th { color: #79c0ff; }
  .agl-tb .k-u .sw { background: #db6d28; } .agl-tb .k-u th { color: #ffa657; }
  .agl-tb .k-o .sw { border: 2px dashed #d2a8ff; } .agl-tb .k-o th { color: #d2a8ff; }
  .agl-tb .k-req th, .agl-tb .k-req td { border-top: 1px solid #30363d; color: #f0f6fc; font-weight: 700; }
  .agl-tb .k-cold th, .agl-tb .k-cold td { color: #8b949e; font-size: 16px; }
  .agl-tb .k-tot th, .agl-tb .k-tot td { border-top: 1px solid #30363d; color: #d2a8ff; font-weight: 700; font-size: 22px; }
  .agl-tg { display: flex; gap: 12px; margin-top: 10px; }
  .agl-btn { flex: 1; padding: 8px 10px; border: 2px solid #30363d; border-radius: 10px; background: #161b22; color: #e6edf3; font: 600 16px var(--mono); cursor: pointer; text-align: left; }
  .agl-btn:hover, .agl-btn:focus-visible { border-color: #ab7df8; outline: none; }
  .agl-btn kbd { display: inline-block; margin-right: 8px; padding: 1px 7px; border: 1px solid #484f58; border-radius: 5px; color: #d2a8ff; font: inherit; }
  .agl-ls { margin: 10px 0 0; min-height: 52px; font: 500 18px/1.4 var(--sans); color: #c9d1d9; }
  .agl-cav { position: absolute; left: 110px; top: 862px; width: 1040px; box-sizing: border-box; padding: 14px 22px; border: 2px solid #ab7df8; border-left-width: 8px; border-radius: 16px; background: #0d1117f2; font: 500 22px/1.35 var(--sans); color: #e6edf3; opacity: 0; transition: opacity .4s; }
  .agl-cav.on { opacity: 1; } .agl-cav b { color: #d2a8ff; }
  .agl-chips { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; } .agl-chips span { padding: 3px 11px; border: 1px solid #484f58; border-radius: 999px; font: 600 15px var(--mono); color: #c9d1d9; }
  /* --- /agl --- */
  /* Fuzzy schedules: a fixed-cron spike scatters into hashed daily times; All You Can Eat serves one plate at a time */
  .fzs { --lg: #d2a8ff; }
  .fzs-lbl { fill: #9198a1; font: 600 16px var(--mono); letter-spacing: .14em; }
  .fzs-code { font: 600 26px var(--mono); transition: opacity .5s; } .fzs-code.fix { fill: #ffa657; } .fzs-code.fuz { fill: #79c0ff; opacity: 0; }
  .fzs-mode { font: 600 15px var(--mono); text-anchor: end; transition: opacity .5s; } .fzs-mode.fix { fill: #ffa657; } .fzs-mode.fuz { fill: #79c0ff; opacity: 0; }
  .fzs-svg.fuz .fzs-code.fix, .fzs-svg.fuz .fzs-mode.fix { opacity: 0; } .fzs-svg.fuz .fzs-code.fuz, .fzs-svg.fuz .fzs-mode.fuz { opacity: 1; }
  .fzs-band { opacity: 0; transition: opacity .3s; } .fzs-svg.fuz .fzs-band { opacity: 1; transition: opacity .6s .3s; }
  .fzs-band.no rect { fill: url(#fzsHatch); stroke: #db6d28; stroke-width: 1.5; stroke-dasharray: 5 5; }
  .fzs-band.best rect { fill: #4493f81f; stroke: #4493f8; stroke-width: 1.5; }
  .fzs-band text { font: 600 14px var(--mono); text-anchor: middle; } .fzs-band.no text { fill: #ffa657; } .fzs-band.best text { fill: #79c0ff; }
  .fzs-hash { fill: #c9d1d9; font: 500 16px var(--mono); opacity: 0; transition: opacity .3s; } .fzs-svg.fuz .fzs-hash { opacity: 1; transition: opacity .5s .4s; }
  .fzs-syn { opacity: 0; transition: opacity .3s; } .fzs-svg.fuz .fzs-syn { opacity: 1; transition: opacity .6s 1.1s; }
  .fzs-syn text { font: 500 15px var(--mono); fill: #79c0ff; } .fzs-syn text.h { fill: #9198a1; font-weight: 600; font-size: 13px; letter-spacing: .1em; }
  .fzs-syn text.s { fill: #f0f6fc; } .fzs-syn text.a { fill: #6e7681; } .fzs-syn text.t { text-anchor: end; font-weight: 600; font-size: 13px; letter-spacing: .08em; }
  .fzs-syn .fix text { fill: #ffa657; } .fzs-syn .fix text.s { text-decoration: line-through; text-decoration-color: #db6d28; }
  .fzs-axis { stroke: #3d444d; stroke-width: 2; } .fzs-hr { fill: #6e7681; font: 500 14px var(--mono); text-anchor: middle; }
  .fzs-dot { fill: #ffa657; transition: fill .6s; } .fzs-svg.fuz .fzs-dot { fill: #79c0ff; }
  .fzs-n { fill: #c9d1d9; font: 600 13px var(--mono); text-anchor: middle; opacity: 0; transition: opacity .3s; } .fzs-svg.fuz .fzs-n { opacity: 1; transition: opacity .4s 1.6s; }
  .fzs-spike { opacity: 0; transition: opacity .4s; } .fzs-spike.on { opacity: 1; } .fzs-svg.fuz .fzs-spike { opacity: 0; }
  .fzs-spike line { stroke: #ffa657; stroke-width: 2; stroke-dasharray: 5 5; } .fzs-spike text { fill: #ffa657; font: 600 17px var(--mono); }
  .fzs-spike text.d { fill: #c9d1d9; font-weight: 500; font-size: 15px; }
  .fzs-min { opacity: 0; transition: opacity .3s; } .fzs-svg.fuz .fzs-min { opacity: 1; transition: opacity .6s 1.8s; }
  .fzs-min .no { fill: url(#fzsHatch); stroke: #db6d28; stroke-width: 1; stroke-dasharray: 3 3; } .fzs-min .b { fill: #79c0ff; }
  .fzs-min text { fill: #6e7681; font: 500 13px var(--mono); }
  .fzs-card { fill: #0d1117e8; stroke: #3d444d; stroke-width: 2; }
  .fzs-yaml { fill: #c9d1d9; font: 500 18px var(--mono); white-space: pre; } .fzs-yaml .k { fill: #79c0ff; } .fzs-yaml .s { fill: #a5d6ff; } .fzs-yaml .h { fill: #ffa657; font-weight: 600; }
  .fzs-plate { opacity: 0; transition: opacity .35s; } .fzs-plate.on { opacity: 1; }
  .fzs-plate rect { fill: #161b22; stroke: var(--c, #79c0ff); stroke-width: 2; transition: stroke .35s; }
  .fzs-pt { fill: #f0f6fc; font: 600 19px var(--mono); } .fzs-ps { fill: var(--c, #79c0ff); font: 600 15px var(--mono); }
  .fzs-plate.done .fzs-pt { fill: #8b949e; text-decoration: line-through; }
  .fzs-learn { fill: #e3b341; font: 600 15px var(--mono); opacity: 0; transition: opacity .4s; } .fzs-learn.on { opacity: 1; }
  .fzs-mona { opacity: 0; transition: opacity .3s; } .fzs-mona.on { opacity: 1; }
  .fzs-line { stroke: #3d444d; stroke-width: 3; stroke-dasharray: 8 8; }
  .fzs-tick circle { fill: #0d1117; stroke: #3d444d; stroke-width: 2; transition: fill .3s, stroke .3s, filter .3s; }
  .fzs-tick text { fill: #6e7681; font: 600 13px var(--mono); text-anchor: middle; opacity: 0; transition: opacity .3s; }
  .fzs-tick.run circle { fill: #4493f8; stroke: #79c0ff; filter: drop-shadow(0 0 10px #4493f8); } .fzs-tick.run text { fill: #79c0ff; opacity: 1; }
  .fzs-tick.skip circle { stroke: #9198a1; stroke-dasharray: 4 3; } .fzs-tick.skip text { opacity: 1; }
  .fzs-tick.now circle { stroke-width: 4; }
  .fzs-cap { position: absolute; left: 150px; top: 990px; font: 500 16px/1 var(--mono); color: #6e7681; letter-spacing: .04em; opacity: 0; }
  .active .fzs-cap { animation: rise .6s ease-out both 2s; }
  .fzs-simulation .slide-head h2 { font-size: 98px; }
  .fzs-sim { position: absolute; top: 258px; left: 150px; right: 150px; font-size: 28px; color: #c9d1d9; }
  .fzs-sim-cards, .fzs-sim-card header { display: flex; justify-content: space-between; align-items: center; gap: 30px; }
  .fzs-sim-cards[hidden] { display: none; }
  .fzs-sim h3, .fzs-sim p { margin: 0; }
  .fzs-sim-control { --fzs-thumb: 36px; display: grid; grid-template-columns: auto minmax(0, 1fr) 88px; align-items: center; gap: 32px;
    padding: 20px 28px; border: 1px solid var(--lg); border-radius: 12px; background: #151b23; }
  .fzs-sim label { display: block; color: #f0f6fc; font: 700 33px var(--display); }
  .fzs-sim-control p { margin-top: 6px; font-size: 22px; }
  .fzs-sim-capacity { color: var(--lg); text-align: center; font: 700 53px/1 var(--mono); }
  .fzs-sim input[type="range"] { appearance: none; display: block; width: 100%; height: 54px; margin: 0; padding: 0; background: transparent;
    --fzs-stop: calc(var(--fzs-fill, 0) * (100% - var(--fzs-thumb)) + var(--fzs-thumb) / 2);
    --fzs-track: linear-gradient(to right, var(--lg) var(--fzs-stop), #6e7681 var(--fzs-stop)); }
  .fzs-sim input:focus-visible { outline: 3px solid var(--lg); outline-offset: 4px; }
  .fzs-sim input::-webkit-slider-runnable-track { height: 10px; border-radius: 2px; background: var(--fzs-track); }
  .fzs-sim input::-moz-range-track { height: 10px; border-radius: 2px; background: var(--fzs-track); }
  .fzs-sim input::-webkit-slider-thumb { appearance: none; box-sizing: border-box; width: var(--fzs-thumb); height: var(--fzs-thumb); margin-top: -13px;
    border: 1px solid #f0f6fc; border-radius: 2px; background: var(--lg); }
  .fzs-sim input::-moz-range-thumb { box-sizing: border-box; width: var(--fzs-thumb); height: var(--fzs-thumb);
    border: 1px solid #f0f6fc; border-radius: 2px; background: var(--lg); }
  .fzs-sim input:enabled { cursor: pointer !important; }
  .fzs-sim input:disabled { opacity: .45; }
  .fzs-sim-ticks { display: flex; justify-content: space-between; margin-inline: calc((var(--fzs-thumb) - 24px) / 2); color: #c9d1d9; font: 600 20px var(--mono); }
  .fzs-sim-ticks span { width: 24px; text-align: center; }
  .fzs-sim-ticks .on { color: var(--lg); font-weight: 800; }
  .fzs-sim-card { min-width: 0; flex: 1; padding: 24px 28px 16px; border: 1px solid #3d444d; border-radius: 16px; background: #151b23; }
  .fzs-sim-card h3 { color: #f0f6fc; font-size: 32px; }
  .fzs-sim-card p { margin-top: 6px; }
  .fzs-sim-peak { color: #f0f6fc; text-align: right; white-space: nowrap; font: 600 19px var(--mono); }
  .fzs-sim-peak output { display: block; color: var(--lg); font: 700 46px/1 var(--mono); }
  .fzs-sim-chart { display: block; width: 100%; margin-top: 12px; }
  .fzs-sim-chart text { fill: #9198a1; font: 500 18px var(--mono); }
  .fzs-sim-chart line { stroke: #3d444d; }
  .fzs-sim-chart path { stroke: var(--lg); stroke-width: 4; fill: none; }
  .fzs-sim-feedback { display: flex; justify-content: space-between; align-items: baseline; gap: 24px; margin: 16px 0 18px; min-height: 1.4em; }
  .fzs-sim-status { color: #f0f6fc; }
  .fzs-sim-assumptions { font-size: 22px; }
  /* Context economics simulations: context window, prompt cache and model switch (illustrative) */
  .ctx { --lg: #e3b341; }
  .ctx .slide-head h2 { font-size: 92px; }
  .ctx-sim { position: absolute; top: 258px; left: 150px; right: 150px; font-size: 28px; color: #c9d1d9; }
  .ctx-sim-cards, .ctx-sim-card header { display: flex; justify-content: space-between; align-items: center; gap: 30px; }
  .ctx-sim-cards[hidden] { display: none; }
  .ctx-sim h3, .ctx-sim p { margin: 0; }
  .ctx-sim-control { --ctx-thumb: 36px; display: grid; grid-template-columns: 340px minmax(0, 1fr) 190px; align-items: center; gap: 32px;
    padding: 20px 28px; border: 1px solid var(--lg); border-radius: 12px; background: #151b23; }
  .ctx-sim label { display: block; color: #f0f6fc; font: 700 33px var(--display); }
  .ctx-sim-control p { margin-top: 6px; font-size: 22px; }
  .ctx-sim-value { color: var(--lg); text-align: center; font: 700 40px/1 var(--mono); }
  .ctx-sim input[type="range"] { appearance: none; display: block; width: 100%; height: 54px; margin: 0; padding: 0; background: transparent;
    --ctx-stop: calc(var(--ctx-fill, 0) * (100% - var(--ctx-thumb)) + var(--ctx-thumb) / 2);
    --ctx-track: linear-gradient(to right, var(--lg) var(--ctx-stop), #6e7681 var(--ctx-stop)); }
  .ctx-sim input:focus-visible { outline: 3px solid var(--lg); outline-offset: 4px; }
  .ctx-sim input::-webkit-slider-runnable-track { height: 10px; border-radius: 2px; background: var(--ctx-track); }
  .ctx-sim input::-moz-range-track { height: 10px; border-radius: 2px; background: var(--ctx-track); }
  .ctx-sim input::-webkit-slider-thumb { appearance: none; box-sizing: border-box; width: var(--ctx-thumb); height: var(--ctx-thumb); margin-top: -13px;
    border: 1px solid #f0f6fc; border-radius: 2px; background: var(--lg); }
  .ctx-sim input::-moz-range-thumb { box-sizing: border-box; width: var(--ctx-thumb); height: var(--ctx-thumb);
    border: 1px solid #f0f6fc; border-radius: 2px; background: var(--lg); }
  .ctx-sim input:enabled { cursor: pointer !important; }
  .ctx-sim input:disabled { opacity: .45; }
  .ctx-sim-ticks { display: flex; justify-content: space-between; margin-inline: calc(var(--ctx-thumb) / 2 - 30px); color: #c9d1d9; font: 600 18px var(--mono); }
  .ctx-sim-ticks span { width: 60px; text-align: center; }
  .ctx-sim-ticks .on { color: var(--lg); font-weight: 800; }
  .ctx-sim-card { min-width: 0; flex: 1; padding: 24px 28px 16px; border: 1px solid #3d444d; border-radius: 16px; background: #151b23; }
  .ctx-sim-card h3 { color: #f0f6fc; font-size: 32px; }
  .ctx-sim-card p { margin-top: 6px; font-size: 24px; }
  .ctx-sim-peak { color: #f0f6fc; text-align: right; white-space: nowrap; font: 600 19px var(--mono); }
  .ctx-sim-peak output { display: block; color: var(--lg); font: 700 46px/1 var(--mono); }
  .ctx-sim-chart { display: block; width: 100%; margin-top: 12px; }
  .ctx-sim-chart text { fill: #9198a1; font: 500 18px var(--mono); }
  .ctx-sim-chart line { stroke: #3d444d; }
  .ctx-sim-chart path { fill: none; stroke-width: 4; }
  .ctx-sim-chart .cool { fill: #79c0ff; stroke: #79c0ff; } .ctx-sim-chart path.cool { fill: none; }
  .ctx-sim-chart .warm { fill: #ffa657; stroke: #ffa657; } .ctx-sim-chart path.warm { fill: none; }
  .ctx-sim-chart .handoff { fill: #d2a8ff; stroke: #d2a8ff; } .ctx-sim-chart path.handoff { fill: none; stroke-dasharray: 10 6; }
  .ctx-sim-chart rect { stroke: none; }
  .ctx-sim-chart rect.sent { fill: #79c0ff; } .ctx-sim-chart rect.fresh { fill: #d2a8ff; }
  .ctx-sim-chart text.cool, .ctx-sim-chart text.warm, .ctx-sim-chart text.handoff { stroke: none; font-weight: 700; }
  .ctx-sim-chart text.v { fill: #f0f6fc; font-weight: 700; }
  .ctx-sim-chart .limit { stroke: #e3b341; stroke-width: 2; stroke-dasharray: 6 6; } .ctx-sim-chart text.limit { fill: #e3b341; stroke: none; font-weight: 700; }
  .ctx-sim-feedback { display: flex; justify-content: space-between; align-items: baseline; gap: 24px; margin: 16px 0 18px; min-height: 1.4em; }
  .ctx-sim-status { color: #f0f6fc; }
  .ctx-sim-assumptions { font-size: 22px; }
  /* Week of daily runs: measured heat map of daily workflows by weekday and UTC hour */
  .fzw { --lg: #d2a8ff; }
  .fzw-lbl { fill: #9198a1; font: 600 16px var(--mono); letter-spacing: .14em; }
  .fzw-day { fill: #c9d1d9; font: 600 18px var(--mono); text-anchor: end; } .fzw-day.we { fill: #9198a1; }
  .fzw-hr { fill: #6e7681; font: 500 14px var(--mono); text-anchor: middle; }
  .fzw-c rect { stroke: #30363d; stroke-width: 1; } .fzw-c text { font: 600 15px var(--mono); text-anchor: middle; fill: #c9d1d9; } .fzw-c.hi text { fill: #0d1117; }
  .fzw-c, .fzw-band, .fzw-top, .fzw-key, .fzw-ph { visibility: hidden; } .fzw-c.on, .fzw-band.on, .fzw-top.on, .fzw-key.on, .fzw-ph.on { visibility: visible; }
  .fzw-c.now rect { stroke: #f0f6fc; stroke-width: 2; }
  .fzw-ph rect { fill: #f0f6fc0f; stroke: #f0f6fc; stroke-width: 2; } .fzw-ph text { fill: #f0f6fc; font: 600 15px var(--mono); text-anchor: middle; }
  .fzw-band.no rect { fill: url(#fzwHatch); stroke: #db6d28; stroke-width: 1.5; stroke-dasharray: 5 5; }
  .fzw-band.best rect { fill: none; stroke: #4493f8; stroke-width: 2.5; }
  .fzw-band text { font: 600 14px var(--mono); text-anchor: middle; } .fzw-band.no text { fill: #ffa657; } .fzw-band.best text { fill: #79c0ff; }
  .fzw-sum rect { fill: #4493f8; } .fzw-sum.we rect { fill: #4493f899; } .fzw-sum text { fill: #c9d1d9; font: 600 16px var(--mono); }
  .fzw-top rect { fill: none; stroke: #f0f6fc; stroke-width: 3; } .fzw-top text { fill: #f0f6fc; font: 600 15px var(--mono); }
  .fzw-key text { fill: #9198a1; font: 500 15px var(--mono); } .fzw-key text.b { fill: #c9d1d9; font-weight: 600; }
  .fzw-cap { position: absolute; left: 150px; top: 990px; font: 500 16px/1 var(--mono); color: #6e7681; letter-spacing: .04em; visibility: hidden; } .fzw-cap.on { visibility: visible; }

  /* --- index & search: an indexing job builds the index, the agent job only queries it; illustrative before/after token bars on one scale --- */
  .ix { --lg: #79c0ff; }
  .ix .slide-head h2 { font-size: 100px; }
  .ix-job { position: absolute; top: 300px; box-sizing: border-box; padding: 22px 26px; border: 2px solid #30363d; border-radius: 20px; background: #0d1117ee;
    opacity: .38; transition: opacity .5s, border-color .5s, box-shadow .5s; }
  .ix-job.on { opacity: 1; border-color: #4493f8; box-shadow: 0 0 80px -30px #4493f8; }
  .ix-job > i { display: block; font: 600 17px/1 var(--mono); letter-spacing: .18em; color: #9198a1; font-style: normal; }
  .ix-job.on > i { color: #79c0ff; }
  .ix-tags { margin: 14px 0 12px; display: flex; gap: 10px; }
  .ix-tags span { padding: 7px 12px; border-radius: 99px; border: 1px solid #3d444d; color: #c9d1d9; font: 600 18px/1 var(--mono); }
  .ix-row { margin-top: 8px; padding: 9px 14px; border-radius: 10px; border: 1px solid #21262d; font: 500 21px/1.2 var(--mono); color: #6e7681; white-space: pre;
    transition: color .35s, border-color .35s, background .35s; transition-delay: calc(var(--d, 0) * 240ms); }
  .ix-row.on { color: #f0f6fc; border-color: #388bfd88; background: #4493f812; }
  .ix-row.no.on { color: #ffa657; border-color: #db6d28; background: #db6d2814; text-decoration: line-through; text-decoration-color: #db6d28; }
  .ix-wall { position: absolute; left: 960px; top: 300px; height: 300px; border-left: 3px dashed #3d444d; }
  .ix-wall > span { position: absolute; top: -30px; left: 0; transform: translateX(-50%); font: 600 16px/1 var(--mono); letter-spacing: .16em; color: #6e7681; white-space: nowrap; }
  .ix-hand { position: absolute; left: 812px; width: 296px; box-sizing: border-box; padding: 12px 14px; border-radius: 14px; border: 1px solid #30363d; background: #0d1117;
    font: 600 19px/1.2 var(--mono); color: #6e7681; text-align: center; transition: color .4s, border-color .4s, background .4s; transition-delay: calc(var(--d, 0) * 240ms); }
  .ix-hand small { display: block; margin-top: 5px; font: 500 16px/1 var(--mono); color: #6e7681; }
  .ix-hand.on { color: #f0f6fc; border-color: #4493f8; background: #0d1a2b; }
  .ix-hand.on small { color: #9198a1; }
  .ix-tok { position: absolute; left: 110px; top: 650px; width: 1700px; }
  .ix-tok > header { display: flex; align-items: center; gap: 18px; font: 600 17px/1 var(--mono); letter-spacing: .16em; color: #9198a1; }
  .ix-ill { padding: 6px 12px; border-radius: 99px; border: 1px solid #db6d28; color: #ffa657; letter-spacing: .1em; }
  .ix-bar { position: relative; height: 100px; margin-top: 18px; }
  .ix-bar > b { position: absolute; left: 0; top: 18px; width: 300px; font: 700 30px/1.1 var(--sans); color: #f0f6fc; }
  .ix-bar > b small { display: block; margin-top: 6px; font: 500 18px/1.2 var(--mono); color: #9198a1; }
  .ix-trk { position: absolute; left: 330px; top: 22px; width: 1200px; height: 60px; border-left: 3px solid #6e7681; }
  .ix-fill { height: 100%; width: 0; border-radius: 0 6px 6px 0; transition: width 1.3s cubic-bezier(.2,.8,.2,1);
    background: repeating-linear-gradient(90deg, transparent 0 calc(66.667px - 2px), #0d111788 calc(66.667px - 2px) 66.667px), var(--bc); }
  .ix-val { position: absolute; top: 34px; font: 700 34px/1 var(--mono); color: var(--vc); transition: left 1.3s cubic-bezier(.2,.8,.2,1), opacity .4s; }
  .ix-big { position: absolute; left: 900px; top: 140px; display: flex; align-items: baseline; gap: 22px; opacity: 0; transform: translateY(16px); transition: opacity .6s, transform .6s; }
  .ix-big.on { opacity: 1; transform: none; }
  .ix-big b { font: 800 124px/1 var(--sans); color: #79c0ff; font-variation-settings: "wght" 800, "wdth" var(--wdth); }
  .ix-big span { font: 600 40px/1.2 var(--sans); color: #f0f6fc; white-space: nowrap; }
  .ix-big span small { display: block; font: 500 19px/1.3 var(--mono); color: #9198a1; }
  .ix-shared { position: absolute; left: 110px; top: 960px; font: 500 21px/1 var(--mono); color: #9198a1; }
  .ix-shared b { color: #79c0ff; font-weight: 600; }
  .ix-evb { position: absolute; right: 110px; top: 214px; z-index: 5; }
  .ix-now, .ix-now * { transition: none !important; }

  /* --- precision checkout: a synthetic monorepo narrowed by fetch-depth, sparse-checkout, ref/fetch and path; simulated metrics --- */
  .pck { --lg: #d2a8ff; --pk: #ab7df8; }
  .pck-tree, .pck-hist, .pck-yaml, .pck-met { position: absolute; box-sizing: border-box; border: 2px solid #3d444d; background: #0d1117ee; border-radius: 22px; opacity: 0; }
  .active :is(.pck-tree, .pck-hist, .pck-yaml, .pck-met) { animation: sec-in .9s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 220ms + 300ms); }
  .pck :is(.pck-tree, .pck-hist, .pck-yaml, .pck-met) > i { display: block; font: 600 16px/1 var(--mono); letter-spacing: .16em; color: var(--pk); font-style: normal; white-space: nowrap; }
  .pck-tree { left: 110px; top: 290px; width: 560px; height: 556px; padding: 20px 24px; }
  .pck-tree .n { margin: 10px 0 12px; font: 500 19px/1 var(--mono); color: #9198a1; } .pck-tree .n b { color: #f0f6fc; font-weight: 600; }
  .pck-row { display: flex; align-items: baseline; gap: 10px; height: 27px; font: 500 19px/27px var(--mono); color: #c9d1d9; white-space: nowrap; transition: color .4s, opacity .4s; }
  .pck-row .p { flex: 1; overflow: hidden; text-overflow: ellipsis; }
  .pck-row .t { font-size: 14px; letter-spacing: .06em; color: #9198a1; border: 1px solid #3d444d; border-radius: 99px; padding: 0 8px; line-height: 20px; }
  .pck-row .c { min-width: 74px; text-align: right; color: #9198a1; }
  .pck-row .m { width: 40px; font-size: 14px; letter-spacing: .08em; text-align: right; }
  .pck-row.in .p, .pck-row.in .m { color: #79c0ff; }
  .pck-row.out { opacity: .55; } .pck-row.out .p { color: #ffa657; text-decoration: line-through; text-decoration-color: #db6d28; } .pck-row.out .m { color: #ffa657; }
  .pck-row.x2 { border-top: 1px dashed #3d444d; margin-top: 6px; padding-top: 4px; opacity: 0; } .pck-row.x2.on { opacity: 1; }
  .pck-hist { left: 694px; top: 290px; width: 340px; height: 556px; padding: 20px 20px; }
  .pck-hist svg { display: block; width: 296px; height: 488px; margin-top: 8px; overflow: visible; }
  .pck-hist .ln { fill: none; stroke: #3d444d; stroke-width: 3; }
  .pck-hist circle { stroke-width: 3; fill: #d2a8ff; stroke: #d2a8ff; transition: fill .4s, stroke .4s, opacity .4s; }
  .pck-hist circle.gone { fill: #0d1117; stroke: #6e7681; stroke-dasharray: 4 4; opacity: .7; }
  .pck-hist text { font: 600 16px var(--mono); fill: #9198a1; } .pck-hist text.hd { fill: #f0f6fc; }
  .pck-hist .bd { stroke: #ffa657; stroke-width: 2; stroke-dasharray: 8 6; opacity: 0; transition: opacity .4s; } .pck-hist .bd.on { opacity: 1; }
  .pck-hist text.bdl { fill: #ffa657; font-size: 14px; opacity: 0; transition: opacity .4s; } .pck-hist text.bdl.on { opacity: 1; }
  .pck-hist .lg { font: 500 15px/1.5 var(--mono); color: #9198a1; position: absolute; left: 20px; bottom: 16px; } .pck-hist .lg b { color: #d2a8ff; font-weight: 600; }
  .pck-yaml { left: 1058px; top: 290px; width: 752px; height: 556px; padding: 20px 24px; border-color: var(--pk); box-shadow: 0 0 50px -26px var(--pk); }
  .pck-tabs { display: flex; gap: 8px; margin: 14px 0 12px; }
  .pck-tabs button { flex: 1; padding: 8px 0; border-radius: 10px; border: 1px solid #3d444d; background: #161b22; color: #9198a1; font: 600 16px/1 var(--mono); cursor: pointer; }
  .pck-tabs button:hover, .pck-tabs button:focus-visible { color: #f0f6fc; border-color: #8b949e; outline: none; }
  .pck-tabs button[aria-pressed="true"] { color: #f0f6fc; border-color: var(--pk); background: #ab7df826; }
  .pck-code { margin: 0; font: 500 19px/22px var(--mono); color: #c9d1d9; white-space: pre; transition: opacity .4s; }
  .pck-code span { display: block; padding-left: 10px; border-left: 3px solid transparent; }
  .pck-code .k { color: #d2a8ff; } .pck-code .cm, .pck-code .fm { color: #8b949e; }
  .pck-code span.new { border-left-color: var(--pk); background: #ab7df81a; color: #f0f6fc; }
  .pck-note { position: absolute; left: 24px; right: 24px; bottom: 18px; padding: 12px 16px; border-radius: 12px; border: 1px solid #30363d; background: #161b22; font: 500 18px/1.35 var(--sans); color: #c9d1d9; }
  .pck-note b { color: #f0f6fc; font-weight: 600; } .pck-note code { font: 500 16px var(--mono); color: #d2a8ff; }
  .pck-cav { position: absolute; left: 24px; right: 24px; top: 128px; display: grid; gap: 14px; opacity: 0; visibility: hidden; transition: opacity .4s, visibility .4s; }
  .pck.cav .pck-cav { opacity: 1; visibility: visible; } .pck.cav .pck-code { opacity: 0; } .pck.cav .pck-note { opacity: 0; }
  .pck-cav div { padding: 16px 18px; border-radius: 14px; border: 2px dashed #db6d28; background: #0d1117f5; font: 500 19px/1.35 var(--sans); color: #c9d1d9; }
  .pck-cav b { display: block; margin-bottom: 6px; font: 700 24px/1.1 var(--sans); color: #ffa657; } .pck-cav code { font: 500 17px var(--mono); color: #d2a8ff; white-space: nowrap; }
  .pck-met { left: 110px; top: 866px; width: 1700px; height: 116px; padding: 0 26px; display: flex; align-items: center; gap: 30px; }
  .pck-met > i { width: 150px; white-space: normal !important; line-height: 1.35 !important; color: #ffa657 !important; }
  .pck-m { flex: 1; }
  .pck-m .h { display: flex; justify-content: space-between; font: 500 17px/1 var(--mono); color: #9198a1; } .pck-m .h b { color: #f0f6fc; font-weight: 600; }
  .pck-m .bar { position: relative; height: 16px; margin-top: 12px; border-radius: 8px; border: 1px dashed #6e7681; overflow: hidden; }
  .pck-m .bar s { position: absolute; inset: 0; background: linear-gradient(90deg, #8957e5, #d2a8ff); transform-origin: left; transition: transform .8s cubic-bezier(.2,.9,.2,1); }
  .pck-m .f { margin-top: 8px; font: 500 15px/1 var(--mono); color: #6e7681; }
  @media (prefers-reduced-motion: reduce) { .pck-m .bar s, .pck-row, .pck-hist circle, .pck-code, .pck-cav { transition: none; } }
  .eph { --lg: #79c0ff; }
  .eph .slide-head h2 { font-size: 80px; line-height: .95; }
  .eph-board, .eph-side, .eph-foot { position: absolute; box-sizing: border-box; border: 2px solid var(--c); background: #0d1117ee; opacity: 0; border-radius: 22px; }
  .active .eph-board, .active .eph-side, .active .eph-foot { animation: sec-in .9s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 260ms + 400ms); }
  .eph-board { left: 110px; top: 320px; width: 1100px; height: 540px; padding: 24px 28px; }
  .eph-board > i, .eph-side i, .eph-foot i { font: 600 17px/1 var(--mono); letter-spacing: .18em; color: var(--c); font-style: normal; white-space: nowrap; }
  .eph-mode { position: absolute; right: 28px; top: 20px; padding: 6px 12px; border: 2px solid var(--mc); border-radius: 8px; font: 600 16px/1 var(--mono); letter-spacing: .14em; color: var(--mc); transition: color .4s, border-color .4s; }
  .eph-mode.raw { --mc: #ffa657; border-style: dashed; }
  .eph-mode.with { --mc: #79c0ff; }
  .eph-axis { position: absolute; left: 378px; top: 56px; width: 672px; height: 18px; font: 500 16px/1 var(--mono); color: #6e7681; }
  .eph-axis span { position: absolute; top: 0; transform: translateX(-50%); white-space: nowrap; }
  .eph-lane { position: absolute; left: 28px; width: 1044px; height: 74px; border-top: 1px solid #21262d; }
  .eph-lane .k { position: absolute; left: 0; top: 16px; font: 600 16px/1 var(--mono); color: var(--c); }
  .eph-lane .f { position: absolute; left: 0; top: 40px; font: 500 20px/1 var(--mono); color: #f0f6fc; white-space: nowrap; }
  .eph-bar { position: absolute; top: 17px; height: 40px; width: 0; box-sizing: border-box; border: 2px solid var(--c); border-radius: 8px; overflow: hidden; display: none;
    font: 600 16px/36px var(--mono); color: #f0f6fc; padding: 0 9px; white-space: nowrap; background: #0d1117; }
  .eph-bar::before { content: ""; position: absolute; inset: 0; background: var(--c); opacity: .22; }
  .eph-bar.on { display: block; }
  .eph-bar.raw { --c: #db6d28; border-style: dashed; }
  .eph-bar.exp, .eph-bar.rep, .eph-bar.dup, .eph-bar.hid { --c: #6e7681; color: #9198a1; text-decoration: line-through; text-decoration-color: #9198a1; }
  .eph-bar.rep { border-style: dashed; }
  .eph-bar.dup { border-style: dashed; text-decoration: none; }
  .eph-bar.hid { text-decoration: none; background: repeating-linear-gradient(135deg, #0d1117 0 6px, #30363d 6px 8px); }
  .eph-run { position: absolute; top: 30px; width: 14px; height: 14px; border-radius: 50%; background: var(--c); opacity: 0; }
  .eph-run.on { opacity: .85; }
  .eph-run.raw { background: #db6d28; }
  .eph-stop { position: absolute; top: 19px; padding: 0 10px; height: 36px; box-sizing: border-box; border: 2px solid #79c0ff; border-radius: 8px; color: #79c0ff; background: linear-gradient(#1f6feb18, #1f6feb18), #0d1117;
    font: 600 16px/32px var(--mono); white-space: nowrap; opacity: 0; z-index: 3; }
  .eph-stop.on { opacity: 1; }
  .eph-now { position: absolute; top: 84px; bottom: 22px; width: 0; border-left: 2px solid #f0f6fc; opacity: .55; box-shadow: 0 0 18px #f0f6fc; }
  .eph-side { left: 1250px; top: 320px; width: 560px; height: 540px; padding: 24px 30px; }
  .eph-stat { display: flex; align-items: baseline; justify-content: space-between; padding: 8px 0; border-top: 1px solid #21262d; font: 500 21px/1 var(--mono); color: #9198a1; }
  .eph-stat:first-of-type { margin-top: 16px; }
  .eph-stat span { display: flex; align-items: center; gap: 12px; }
  .eph-stat span::before { content: ""; width: 26px; border-top: 4px solid var(--sc); }
  .eph-stat.raw span::before { border-top-style: dashed; }
  .eph-stat b { font-family: var(--sans); font-size: 58px; line-height: 1; font-variation-settings: "wght" 700, "wdth" var(--wdth); color: var(--sc); }
  .eph-chart { display: block; width: 500px; height: 250px; margin-top: 10px; overflow: visible; }
  .eph-chart text { font: 500 15px var(--mono); fill: #6e7681; }
  .eph-chart .grid { stroke: #21262d; stroke-width: 1; }
  .eph-chart .eph-gap { opacity: 0; transition: opacity .5s; }
  .eph-chart .eph-gap text { font: 700 22px var(--sans); fill: #f0f6fc; }
  .eph-chart .eph-gap .s { font: 500 15px var(--mono); fill: #9198a1; }
  .eph.eph-final .eph-chart .eph-gap { opacity: 1; }
  .eph-log { margin-top: 6px; font: 500 17px/1.2 var(--mono); color: #9198a1; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; height: 21px; }
  .eph-foot { left: 110px; top: 886px; width: 1700px; height: 76px; padding: 0 30px; display: flex; align-items: center; gap: 22px; font: 500 22px/1 var(--mono); color: #9198a1; white-space: nowrap; }
  .eph-foot b { color: #79c0ff; font-weight: 600; }
  .eph-foot .tag { margin-left: auto; padding: 6px 12px; border: 2px solid #6e7681; border-radius: 8px; font: 600 16px/1 var(--mono); letter-spacing: .14em; color: #9198a1; }
  .nop .slide-head h2 { --lg: #79c0ff; }
  .nop-board, .nop-side, .nop-foot { position: absolute; box-sizing: border-box; border: 2px solid var(--c); background: #0d1117ee; opacity: 0; border-radius: 22px; }
  .active .nop-board, .active .nop-side, .active .nop-foot { animation: sec-in .9s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 260ms + 400ms); }
  .nop-board > i, .nop-side > i, .nop-foot i { font: 600 17px/1 var(--mono); letter-spacing: .18em; color: var(--c); font-style: normal; white-space: nowrap; }
  .nop-board { left: 110px; top: 300px; width: 1100px; height: 540px; padding: 24px 28px; }
  .nop-step { position: absolute; right: 28px; top: 22px; display: flex; gap: 10px; }
  .nop-step span { width: 14px; height: 14px; border-radius: 50%; border: 2px solid #79c0ff; opacity: .4; transition: background .3s, opacity .3s; }
  .nop-step span.on { background: #79c0ff; opacity: 1; }
  .nop-task { margin-top: 22px; font: 500 24px/1.3 var(--mono); color: #9198a1; white-space: nowrap; }
  .nop-task b { color: #f0f6fc; font-weight: 600; }
  .nop-ctx { margin-top: 10px; font: 500 24px/1.3 var(--mono); color: #c9d1d9; white-space: nowrap; }
  .nop-ctx::before { content: "▸ "; color: #79c0ff; }
  .nop-card { position: relative; margin-top: 26px; height: 150px; box-sizing: border-box; padding: 20px 24px; border: 2px solid var(--k); border-radius: 14px; opacity: 0; transform: translateX(-40px); transition: opacity .45s, transform .45s cubic-bezier(.2,.9,.2,1); }
  .nop-card.on { opacity: 1; transform: none; }
  .nop-card::before { content: ""; position: absolute; inset: 0; border-radius: 12px; background: var(--k); opacity: .1; }
  .nop-card em { display: block; font: 600 16px/1 var(--mono); letter-spacing: .14em; color: var(--k); font-style: normal; }
  .nop-card code { display: block; margin-top: 14px; font: 600 30px/1.2 var(--mono); color: #f0f6fc; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; padding-right: 230px; }
  .nop-card code var { display: block; margin-top: 6px; font: 500 22px/1.2 var(--mono); font-style: normal; color: #9198a1; }
  .nop-bad { --k: #ffa657; border-style: dashed; }
  .nop-good { --k: #79c0ff; }
  .nop-card .stamp { position: absolute; right: 22px; top: 52px; padding: 8px 14px; border: 2px solid var(--k); border-radius: 10px; font: 700 22px/1 var(--mono); color: var(--k); opacity: 0; transform: scale(1.6) rotate(-6deg); transition: opacity .25s, transform .35s cubic-bezier(.3,1.6,.4,1); }
  .nop-card.done .stamp { opacity: 1; transform: rotate(-6deg); }
  .nop-bad.done code { text-decoration: line-through; text-decoration-color: #db6d28; text-decoration-thickness: 3px; color: #9198a1; }
  .nop-side { left: 1250px; top: 300px; width: 560px; height: 540px; padding: 24px 30px; }
  .nop-row { margin-top: 18px; padding: 16px 18px; border: 2px solid #30363d; border-radius: 14px; transition: border-color .3s, background .3s, opacity .3s; opacity: .45; }
  .nop-row:first-of-type { margin-top: 22px; }
  .nop-row b { display: block; font: 600 24px/1 var(--mono); color: #79c0ff; }
  .nop-row span { display: block; margin-top: 10px; font: 500 18px/1.25 var(--mono); color: #9198a1; white-space: nowrap; }
  .nop-row.on { opacity: 1; border-color: #79c0ff; background: #4493f81a; }
  .nop-row.on span { color: #e6edf3; }
  .nop-row { position: relative; }
  .nop-row em { position: absolute; right: 18px; top: 14px; font: 600 26px/1 var(--mono); color: #f0f6fc; font-style: normal; }
  .nop-row em small { font-size: 16px; color: #9198a1; margin-left: 6px; }
  .nop-cap { position: absolute; left: 110px; top: 968px; font: 500 16px/1 var(--mono); color: #6e7681; letter-spacing: .04em; opacity: 0; }
  .active .nop-cap { animation: rise .6s ease-out both 2s; }
  .nop-foot { left: 110px; top: 870px; width: 1700px; height: 76px; padding: 0 30px; display: flex; align-items: center; gap: 22px; font: 500 22px/1 var(--mono); color: #9198a1; white-space: nowrap; }
  .nop-foot b { color: #79c0ff; font-weight: 600; }
  .so-card .st { position: absolute; right: 18px; bottom: 16px; font: 600 16px/1 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: #79c0ff; }
  .so.p-pass .so-card .st { color: #4493f8; }
  .so.p-done .so-card { border-style: solid; border-color: #4493f8; box-shadow: 0 0 60px -6px #4493f855; }
  .so.p-done .so-card .st { color: #0d1117; background: #4493f8; padding: 7px 12px; border-radius: 99px; letter-spacing: .04em; }
  .so-beam { position: absolute; left: 0; right: 0; top: -40px; height: 40px; opacity: 0;
    background: linear-gradient(180deg, transparent, #f0f6fc33); border-bottom: 2px solid #d1d7e0; box-shadow: 0 4px 18px #f0f6fc55; }
  .so.p-scan:not(.p-pass) .so-beam { opacity: 1; animation: so-scan 1s ease-in-out infinite alternate; }
  @keyframes so-scan { from { top: -40px; } to { top: 150px; } }
  .so-note { margin-top: 18px; font-size: 22px; line-height: 1.35; color: #9198a1; }
  .so-note code { font: 600 19px var(--mono); color: #79c0ff; }

  /* --- extend safe outputs: flat agent floor, rising capability staircase (built-in → script → job) across the job boundary --- */
  .sx { --lg: #79c0ff; }
  .slide-head h2.sx-h { font-size: 84px; line-height: .98; }
  .sx-tag { display: inline-block; margin-left: 18px; padding: 5px 10px; border-radius: 6px; border: 1px solid #3d444d; font: 600 14px/1 var(--mono); letter-spacing: .14em; color: #9198a1; vertical-align: 2px; }
  .sx-box { position: absolute; left: 110px; top: 330px; width: 440px; height: 470px; padding: 22px 24px; border-radius: 20px; border: 2px dashed #4493f8; background: #010409ee; }
  .active .sx-box { animation: sec-in .9s cubic-bezier(.2,.9,.2,1) both 150ms; }
  .sx-box > i { display: flex; align-items: center; justify-content: space-between; font: 600 17px/1 var(--mono); letter-spacing: .14em; color: #79c0ff; font-style: normal; }
  .sx-box > i span { letter-spacing: 0; padding: 7px 12px; border-radius: 99px; border: 1px solid #4493f8; background: #4493f81f; }
  .sx-term { margin-top: 22px; height: 52px; display: flex; align-items: center; padding: 0 14px; border-radius: 10px; border: 1px solid #30363d; background: #0d1117; font: 500 16px/1 var(--mono); color: #f0f6fc; white-space: nowrap; overflow: hidden; }
  .sx-term .p { margin-right: 8px; color: #79c0ff; }
  .sx-term .cur::after { content: "▍"; color: #f0f6fc; animation: blink 1s steps(1) infinite; }
  .sx-zero { margin-top: 26px; display: flex; align-items: center; gap: 22px; }
  .sx-zero b { font: 700 190px/.8 var(--sans); font-variation-settings: "wght" 800, "wdth" 100; color: #79c0ff; text-shadow: 0 0 60px #4493f866; transition: transform .4s, text-shadow .4s; }
  .sx-zero span { font: 600 25px/1.25 var(--sans); color: #e6edf3; }
  .sx.p-peak .sx-zero b { transform: scale(1.08); text-shadow: 0 0 90px #4493f8aa; }
  .sx-box .sub { position: absolute; left: 24px; right: 24px; bottom: 22px; font: 500 19px/1.35 var(--sans); color: #9198a1; }
  .sx-wall { position: absolute; left: 614px; top: 300px; height: 520px; border-left: 3px dashed #3d444d; }
  .sx-wall span { position: absolute; left: 0; top: 230px; transform: translateX(-50%); width: 118px; padding: 10px 0; border-radius: 10px; border: 1px solid #3d444d; background: #0d1117; text-align: center; font: 600 15px/1.3 var(--mono); color: #c9d1d9; }
  .sx-reach { position: absolute; left: 690px; top: 318px; width: 720px; font: 600 26px/1.3 var(--sans); color: #c9d1d9; opacity: .35; transition: opacity .5s; }
  .sx-reach small { display: block; margin-top: 6px; font: 500 19px/1.35 var(--mono); color: #9198a1; }
  .sx.p-end .sx-reach, .sx.p-peak .sx-reach { opacity: 1; }
  .sx-st { position: absolute; bottom: 260px; width: 360px; padding: 20px 20px; border-radius: 18px 18px 0 0; border: 2px dashed #30363d; border-bottom: 0; background: #0d111780; opacity: .32; transition: opacity .5s, border-color .5s, background .5s, box-shadow .5s; }
  .sx-st.on { opacity: 1; border-style: solid; border-color: #4493f8; background: #0d1117f0; }
  .sx-st.hot { box-shadow: 0 0 90px -18px #4493f877, inset 0 0 70px -40px #4493f877; }
  .sx-st > i { font: 600 16px/1 var(--mono); letter-spacing: .18em; color: #79c0ff; font-style: normal; }
  .sx-st h3 { margin: 10px 0 4px; font-size: 36px; line-height: 1; color: #f0f6fc; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .sx-st .sub { font-size: 19px; line-height: 1.3; color: #9198a1; }
  .sx-cred { display: inline-flex; align-items: center; gap: 8px; margin-top: 12px; padding: 7px 12px; border-radius: 99px; border: 1px solid #3d444d; font: 600 16px/1 var(--mono); color: #c9d1d9; background: #ffffff0a; }
  .sx-cred.key { border-color: #db6d28; color: #ffa657; background: #db6d281f; }
  .sx.p-peak .sx-cred.key { box-shadow: 0 0 30px -4px #db6d28aa; }
  .sx-code { margin-top: 12px; padding: 10px 12px; border-radius: 10px; border: 1px solid #30363d; background: #010409; font: 500 16px/1.5 var(--mono); color: #d1d7e0; white-space: pre; }
  .sx-code b { font-weight: 600; color: #79c0ff; }
  .sx-code .s { color: #9198a1; }
  .sx-code em { font-style: normal; color: #ffa657; }
  .sx-res { position: absolute; left: 20px; right: 20px; bottom: 16px; font: 600 17px/1 var(--mono); color: #79c0ff; opacity: 0; transition: opacity .4s; }
  .sx-st.on .sx-res { opacity: 1; }
  .sx-floor { position: absolute; left: 110px; top: 820px; width: 1700px; border-top: 3px solid #4493f8; }
  .sx-floor > span { position: absolute; left: 0; top: 18px; width: 440px; font: 600 16px/1.35 var(--mono); letter-spacing: .1em; color: #79c0ff; }
  .sx-pill { position: absolute; top: 22px; width: 360px; display: flex; align-items: center; justify-content: space-between; height: 46px; padding: 0 16px; box-sizing: border-box; border-radius: 99px; border: 2px dashed #4493f8; background: #161b22; font: 600 18px/1 var(--mono); color: #f0f6fc; white-space: nowrap; opacity: 0; transform: translateY(10px); transition: opacity .4s, transform .4s; }
  .sx-pill span { color: #79c0ff; font-size: 16px; }
  .sx-pill.on { opacity: 1; transform: none; }
  .sx-foot { position: absolute; left: 110px; top: 950px; width: 1700px; font: 500 27px/1.3 var(--sans); color: #9198a1; opacity: 0; transition: opacity .6s; }
  .sx-foot b { font-weight: 600; color: #79c0ff; }
  .sx.p-end .sx-foot { opacity: 1; color: #e6edf3; }

  /* --- agentic attacks: scenario console (left) replays one simulated attack per step; the attack × wall matrix (right) accumulates which walls stopped it; the last step adds per-wall coverage bars --- */
  .atk { --lg: #ffa657; }
  .slide-head h2.atk-h { font-size: 84px; line-height: .98; }
  .atk-tag { display: inline-block; margin-left: 18px; padding: 5px 10px; border-radius: 6px; border: 1px solid #3d444d; font: 600 14px/1 var(--mono); letter-spacing: .14em; color: #9198a1; vertical-align: 2px; }
  .atk-term { position: absolute; left: 110px; top: 330px; width: 570px; height: 596px; border-radius: 18px; overflow: hidden;
    background: #0d1117f0; border: 2px dashed #3d444d; transition: opacity .6s; }
  .atk-term > header { height: 50px; padding: 0 20px; display: flex; align-items: center; gap: 10px; border-bottom: 1px solid #30363d;
    font: 600 16px var(--mono); letter-spacing: .08em; color: #9198a1; text-transform: uppercase; }
  .atk-term > header i { width: 12px; height: 12px; border-radius: 50%; background: #30363d; }
  .atk-term > header span { margin-left: 8px; }
  .atk-body { position: absolute; left: 0; right: 0; top: 50px; bottom: 0; padding: 14px 22px 18px; display: flex; flex-direction: column;
    justify-content: flex-end; gap: 10px; font: 400 17px/1.4 var(--mono); }
  .atk-ln { white-space: pre-wrap; word-break: break-word; animation: rise .4s cubic-bezier(.2,.9,.2,1) both; }
  .atk.inst .atk-ln { animation: none; }
  .atk-ln.in { padding: 6px 12px; border-left: 4px solid #6e7681; background: #6e768118; color: #c9d1d9; }
  .atk-ln.in small { display: block; font-size: 13px; letter-spacing: .08em; text-transform: uppercase; color: #9198a1; }
  .atk-ln.cmd { color: #f0f6fc; }
  .atk-ln.cmd::before { content: "▸ "; color: #9198a1; }
  .atk-ln.cmd.typing::after { content: "▌"; color: #f0f6fc; animation: blink .8s steps(1) infinite; }
  .atk-ln.blk { font-weight: 600; color: #ffa657; }
  .atk-ln.blk em { font-style: normal; padding: 1px 8px; margin-right: 8px; border-radius: 6px; background: #db6d28; color: #0d1117; }
  .atk-ln.blk.warn em { background: none; color: #ffa657; box-shadow: inset 0 0 0 2px #db6d28; }
  .atk.peak .atk-term { opacity: .3; }
  .atk-legend { position: absolute; left: 110px; top: 950px; display: flex; gap: 30px; align-items: center; font: 500 16px var(--mono); color: #9198a1; }
  .atk-legend span { display: flex; align-items: center; gap: 10px; }
  .atk-legend .atk-c { width: 34px; height: 34px; font-size: 19px; animation: none; }
  .atk-mx { position: absolute; left: 704px; top: 330px; display: grid; grid-template-columns: 330px repeat(8, 90px) 60px; grid-template-rows: 64px repeat(5, 86px) 100px;
    row-gap: 8px; align-items: center; isolation: isolate; }
  .atk-band { position: absolute; left: -14px; right: -14px; top: 0; height: 86px; z-index: -1; border-radius: 14px; background: #ffa6570c; border: 1px solid #db6d2860;
    transition: transform .45s cubic-bezier(.2,.9,.2,1), opacity .4s; }
  .atk.peak .atk-band { opacity: 0; }
  .atk-hd { align-self: end; font: 600 14px/1.2 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: #9198a1; }
  .atk-ch { align-self: end; text-align: center; font-size: 15px; font-weight: 600; line-height: 1.2; color: #9198a1; transition: color .3s; }
  .atk-ch.on { color: #ffa657; }
  .atk-rl { display: grid; grid-template-columns: 42px 1fr; column-gap: 14px; align-items: center; height: 86px; padding: 0 10px 0 2px; background: none; border: 0;
    font: inherit; color: inherit; text-align: left; cursor: pointer; opacity: .5; transition: opacity .3s; align-content: center; }
  .atk-rl:hover { opacity: .85; }
  .atk-rl:focus-visible { outline: 3px solid #4493f8; outline-offset: 2px; border-radius: 12px; }
  .atk-rl b { grid-row: span 2; width: 40px; height: 40px; border-radius: 50%; display: grid; place-items: center; font: 700 19px var(--mono); color: #c9d1d9; border: 2px solid #3d444d; transition: border-color .3s, color .3s; }
  .atk-rl .h4 { font-size: 22px; font-weight: 700; line-height: 1.15; color: #f0f6fc; white-space: nowrap; }
  .atk-rl .tg { margin-top: 4px; font: 500 14px var(--mono); color: #9198a1; white-space: pre; }
  .atk-rl.seen, .atk.peak .atk-rl { opacity: .9; }
  .atk-rl.on { opacity: 1; }
  .atk-rl.on b { border-color: #db6d28; color: #ffa657; }
  .atk-c { justify-self: center; width: 44px; height: 44px; display: grid; place-items: center; border-radius: 50%; font: 800 24px/1 var(--mono); }
  .atk-c::before { content: ""; width: 8px; height: 8px; border-radius: 50%; background: #3d444d; }
  .atk-c.b::before, .atk-c.w::before { display: none; }
  .atk-c.b { background: #db6d28; color: #0d1117; }
  .atk-c.w { box-shadow: inset 0 0 0 3px #db6d28; color: #ffa657; }
  .atk.peak .atk-c.first { outline: 3px solid #f0f6fc; outline-offset: 4px; }
  .atk-c.pop { animation: atk-pop .45s cubic-bezier(.3,1.6,.4,1) both; }
  @keyframes atk-pop { from { transform: scale(2.2); opacity: 0; } }
  .atk-n { justify-self: center; font: 700 26px var(--mono); color: #f0f6fc; }
  .atk-ann, .atk-bar { opacity: 0; transition: opacity .4s; }
  .atk.peak .atk-ann, .atk.peak .atk-bar { opacity: 1; }
  .atk-ann { align-self: start; padding: 6px 0 0 2px; font: 500 15px/1.35 var(--mono); color: #9198a1; }
  .atk-ann b { display: block; margin-top: 6px; font-size: 19px; color: #ffa657; }
  .atk-bar { justify-self: center; align-self: stretch; position: relative; width: 44px; }
  .atk-bar::before { content: ""; position: absolute; left: 8px; bottom: 30px; width: 24px; height: 64px; border: 2px dashed #3d444d; border-bottom: 0; border-radius: 4px 4px 0 0; }
  .atk-bar i { position: absolute; left: 8px; bottom: 30px; width: 28px; height: calc(var(--v) * 66px); border-radius: 4px 4px 0 0; background: #6e7681;
    transform-origin: bottom; transform: scaleY(0); transition: transform .7s cubic-bezier(.2,.9,.2,1) var(--d, 0ms); }
  .atk-bar.max i { background: #db6d28; }
  .atk.peak .atk-bar i { transform: none; }
  .atk-bar b { position: absolute; left: -10px; right: -10px; bottom: 2px; text-align: center; font: 600 17px var(--mono); color: #c9d1d9; }
  .atk-bar.max b { color: #ffa657; }
  .atk.inst .atk-bar i, .atk.inst .atk-ann, .atk.inst .atk-bar, .atk.inst .atk-band, .atk.inst .atk-term { transition: none; }
  .atk-pk { position: absolute; left: 0; top: 0; width: 18px; height: 18px; margin: -9px 0 0 -9px; border-radius: 50%; background: #ffa657;
    box-shadow: 0 0 18px 6px #db6d2855; opacity: 0; pointer-events: none; }
  /* --- compiler hardening: a short authored .md rewritten into a longer hardened lock file (.ch-k/.ch-v/.ch-c/.ch-p are shared with #compiler-normalization) --- */
  .ch-slide { --lg: #79c0ff; }
  .ch-slide .slide-head h2 { font-size: 80px; line-height: 1; }
  .ch-cv { position: absolute; left: 0; top: 0; width: 1920px; height: 1080px; pointer-events: none; }
  .ch-k { color: #ff7b72; } .ch-v { color: #a5d6ff; } .ch-c { color: #656c76; } .ch-p { color: #f0f6fc; font-family: var(--sans); font-weight: 600; }
  .ch-md, .ch-lock { position: absolute; border-radius: 14px; background: #0d1117f2; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; }
  .ch-md { left: 110px; top: 340px; width: 510px; opacity: 0; }
  .active .ch-md { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .ch-md .cm-tab, .ch-lock .cm-tab { height: 48px; font-size: 17px; }
  .ch-md .cm-tab .sv, .ch-lock .cm-tab .sv { color: #9198a1; }
  .ch-src { padding: 14px 0; }
  .ch-ln { height: 34px; padding: 0 22px; font: 500 21px/34px var(--mono); color: #9198a1; white-space: pre; transition: background-color .4s, color .4s; }
  .ch-ln b { color: #d1d7e0; font-weight: 600; }
  .ch-ln.on { background-color: #4493f826; box-shadow: inset 3px 0 #4493f8; }
  .ch-ln.on b { color: #79c0ff; }
  .ch-ln.ch-pr { font-family: var(--sans); color: #d1d7e0; }
  .ch-cmd { position: absolute; left: 640px; top: 350px; width: 250px; text-align: center; font: 600 18px/1 var(--mono); color: #79c0ff; opacity: 0; transition: opacity .5s; }
  .ch-cmd b { color: #9198a1; font-weight: 500; }
  .ch-cmd.on { opacity: 1; }
  .ch-lock { left: 900px; top: 330px; width: 910px; height: 70px; border-style: dashed; transition: height .7s cubic-bezier(.2,.9,.2,1), border-color .4s; }
  .ch-lock.on { border-style: solid; border-color: #4493f8; }
  .ch-lock.s1 { height: 158px; } .ch-lock.s2 { height: 290px; } .ch-lock.s3 { height: 482px; } .ch-lock.s4 { height: 526px; }
  .ch-empty { position: absolute; right: 22px; top: 16px; font: 500 15px/1 var(--mono); color: #656c76; }
  .ch-lock.on .ch-empty { display: none; }
  .ch-job { position: absolute; left: 14px; right: 14px; box-sizing: border-box; padding: 10px 16px; border-radius: 10px; border: 1px solid #3d444d; background: #161b22;
    opacity: 0; transform: translateY(12px); transition: opacity .5s .2s, transform .5s cubic-bezier(.2,.9,.2,1) .2s; }
  .ch-job.on { opacity: 1; transform: none; }
  .ch-jh { display: flex; align-items: baseline; gap: 14px; }
  .ch-jh b { font: 700 21px/1.2 var(--mono); color: #f0f6fc; }
  .ch-jh em { font: 600 14px/1 var(--mono); font-style: normal; color: #79c0ff; padding: 4px 8px; border: 1px dashed #4493f8; border-radius: 6px; }
  .ch-jh span { margin-left: auto; font: 500 14px/1 var(--mono); color: #656c76; }
  .ch-chips { display: flex; flex-wrap: wrap; gap: 8px 10px; margin-top: 10px; }
  .ch-chips span { padding: 5px 12px; border-radius: 999px; background: #4493f81f; border: 1px solid #4493f866; font: 500 16px/1.2 var(--mono); color: #cae8ff; }
  .ch-strip { position: absolute; left: 14px; right: 14px; height: 32px; font: 500 16px/32px var(--mono); color: #9198a1; text-align: center; opacity: 0; transition: opacity .5s .3s; }
  .ch-strip.on { opacity: 1; }
  .ch-strip b { color: #79c0ff; font-weight: 600; }
  .ch-msg { position: absolute; left: 110px; top: 876px; width: 1700px; opacity: 0; transform: translateY(16px); transition: opacity .6s, transform .6s cubic-bezier(.2,.9,.2,1); }
  .ch-msg.on { opacity: 1; transform: none; }
  .ch-msg p { margin: 0; font-size: 44px; line-height: 1.1; color: #f0f6fc; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .ch-msg p em { font-style: normal; color: #79c0ff; }
  .ch-msg small { display: block; margin-top: 10px; font: 500 15px/1.4 var(--mono); color: #9198a1; }

  /* --- compiler normalization --- */
  .nz { --lg: #79c0ff; }
  .nz-file { position: absolute; top: 296px; border-radius: 16px; background: #0d1117f2; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000, 0 0 50px -28px color-mix(in srgb, var(--c) 33%, transparent); overflow: hidden; opacity: 0; }
  .nz-file.md { left: 90px; width: 690px; }
  .nz-file.lock { left: 1010px; width: 820px; }
  .active .nz-file { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 450ms + 250ms); }
  .nz-file .cm-tab { height: 44px; font-size: 18px; }
  .nz-file .cm-tab .sv { margin-left: auto; font-size: 14px; letter-spacing: .08em; color: var(--c); }
  .nz-code { padding: 12px 0 16px; font: 500 16px/23px var(--mono); color: #d1d7e0; white-space: pre; }
  .nz-l { position: relative; height: 23px; padding: 0 22px; transition: background .35s, box-shadow .35s, opacity .35s; }
  .nz-m { position: absolute; right: 12px; top: 0; font: 700 14px/23px var(--mono); font-style: normal; letter-spacing: .04em; }
  .nz-l.bad { background: #db6d2814; box-shadow: inset 3px 0 #db6d28; }
  .nz-l.bad .nz-m { color: #ffa657; }
  .nz-l.bad.on > span { text-decoration: line-through 2px #ffa657b0; opacity: .6; }
  .nz-l.fix { opacity: .3; }
  .nz-l.fix .nz-m { color: #79c0ff; opacity: 0; transition: opacity .35s; }
  .nz-l.fix.on { opacity: 1; background: #4493f814; box-shadow: inset 3px 0 #4493f8; }
  .nz-l.fix.on .nz-m { opacity: 1; }
  .nz-l.bad.hot { background: #db6d2838; }
  .nz-l.fix.hot { background: #4493f838; }
  .nz-cmd { position: absolute; left: 790px; top: 300px; width: 210px; display: flex; flex-direction: column; align-items: center; gap: 10px; font: 600 17px/1 var(--mono); color: #79c0ff; opacity: 0; }
  .nz-cmd b { color: #9198a1; font-weight: 500; }
  .nz-cmd em { font: 700 34px/1 var(--mono); font-style: normal; color: #4493f8; }
  .active .nz-cmd { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .6s; }
  .nz-wire { position: absolute; left: 0; top: 0; width: 1920px; height: 1080px; pointer-events: none; opacity: 0; transition: opacity .3s; }
  .nz-wire.on { opacity: 1; }
  .nz-wire path { fill: none; stroke: #79c0ff; stroke-width: 3; stroke-dasharray: 8 8; filter: drop-shadow(0 0 6px #4493f8); }
  .nz-wire.run path { animation: nz-flow .9s linear infinite; }
  .nz-wire circle { fill: #79c0ff; }
  @keyframes nz-flow { to { stroke-dashoffset: -32; } }
  .nz-chips { position: absolute; left: 90px; top: 846px; width: 1740px; display: grid; grid-template-columns: repeat(5, 1fr); gap: 14px; }
  .nz-chip { display: grid; grid-template-columns: auto 1fr; column-gap: 12px; align-items: center; padding: 12px 16px; border-radius: 14px; background: #0d1117f8; border: 1px solid #3d444d; opacity: 0; transition: border-color .35s, box-shadow .35s, background .35s; }
  .active .nz-chip { animation: rise .7s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 110ms + 900ms); }
  .nz-chip i { grid-row: span 2; font: 700 20px/1 var(--mono); font-style: normal; color: #9198a1; }
  .nz-chip b { font-size: 20px; white-space: nowrap; line-height: 1.2; font-variation-settings: "wght" 700, "wdth" var(--wdth); color: #9198a1; }
  .nz-chip span { font: 500 13px/1.35 var(--mono); color: #656c76; white-space: nowrap; }
  .nz-chip.on i, .nz-chip.on b { color: #f0f6fc; }
  .nz-chip.on i { color: #79c0ff; }
  .nz-chip.on span { color: #9198a1; }
  .nz-chip.hot { border-color: #4493f8; background: #4493f81f; box-shadow: 0 0 34px -8px #4493f866; }
  .nz-chip.rej { border-style: dashed; }
  .nz-chip.rej.on i { color: #ffa657; }
  .nz-chip.rej.hot { border-color: #db6d28; background: #db6d281f; box-shadow: 0 0 34px -8px #db6d2866; }
  .nz-rej { position: absolute; left: 805px; width: 180px; padding: 8px 0; border: 2px dashed #db6d28; border-radius: 12px; background: #0d1117f2; display: flex; flex-direction: column; align-items: center; gap: 4px; opacity: 0; transform: scale(.9); transition: opacity .35s, transform .35s, box-shadow .35s, background .35s; }
  .nz-rej.on { opacity: 1; transform: none; }
  .nz-rej.hot { background: #db6d2826; box-shadow: 0 0 34px -8px #db6d2899; }
  .nz-rej b { font: 700 16px/1 var(--mono); letter-spacing: .08em; color: #ffa657; }
  .nz-rej span { font: 500 13px/1 var(--mono); color: #d1d7e0; }
  .awl .slide-head h2 { font-size: 104px; --lg: #ffa657; }
  .awl-file, .awl-run, .awl-out { position: absolute; border-radius: 16px; background: #0d1117f2; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; opacity: 0; }
  .active .awl-file, .active .awl-run, .active .awl-out { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 250ms + 250ms); }
  .awl-file, .awl-out { width: 600px; }
  .awl-file { top: 300px; }
  .awl-out { top: 650px; }
  .awl-file .cm-tab, .awl-run .cm-tab, .awl-out .cm-tab { height: 44px; font-size: 18px; }
  .awl-file .cm-tab .sv, .awl-run .cm-tab .sv, .awl-out .cm-tab .sv { margin-left: auto; font-size: 13px; letter-spacing: .08em; color: #9198a1; }
  .awl-code { padding: 10px 0 12px; font: 500 17px/30px var(--mono); color: #d1d7e0; white-space: pre; }
  .awl-l { height: 30px; padding: 0 20px; transition: background .3s, box-shadow .3s; }
  .awl-l.hit { background: #db6d2822; box-shadow: inset 4px 0 #db6d28; color: #f0f6fc; }
  .awl-l.hot { background: #db6d2855; }
  .awl-run { left: 760px; top: 300px; width: 400px; border-color: #db6d2866; }
  .awl-ast { display: flex; justify-content: space-between; padding: 12px 16px 4px; font: 600 14px/1 var(--mono); letter-spacing: .08em; color: #656c76; }
  .awl-ast span { padding: 8px 10px; border: 1px dashed #3d444d; border-radius: 8px; transition: color .4s, border-color .4s; }
  .awl.parsed .awl-ast span { color: #f0f6fc; border: 1px solid #ffa65799; }
  .awl-rule { display: flex; align-items: center; gap: 14px; height: 56px; padding: 0 18px; font: 600 18px/1 var(--mono); color: #9198a1; transition: background .3s, color .3s; }
  .awl-rule i { font-style: normal; font-size: 15px; letter-spacing: .06em; color: #656c76; transition: color .3s; }
  .awl-rule.on { color: #f0f6fc; }
  .awl-rule.on i { color: #ffa657; }
  .awl-rule.hot { background: #db6d2833; }
  .awl-more { padding: 6px 18px 14px; font: 500 14px/1 var(--mono); color: #656c76; }
  .awl-row { display: grid; grid-template-columns: 26px 92px 1fr; align-items: center; column-gap: 8px; height: 56px; padding: 0 20px;
    opacity: 0; transform: translateX(var(--dx)); transition: opacity .4s, transform .5s cubic-bezier(.2,.9,.2,1), background .3s; }
  .awl-row.on { opacity: 1; transform: none; }
  .awl-row.hot { background: #db6d2833; }
  .awl-row b { font: 700 20px/1 var(--mono); }
  .awl-row em { font: 600 16px/1 var(--mono); font-style: normal; }
  .awl-row.e b, .awl-row.e em { color: #ffa657; }
  .awl-row.w b, .awl-row.w em { color: #d1d7e0; }
  .awl-row span { font: 600 17px/1.15 var(--mono); color: #f0f6fc; }
  .awl-row span small { display: block; font: 500 14px/1.3 var(--mono); color: #9198a1; }
  .awl-wire { position: absolute; inset: 0; width: 1920px; height: 1080px; pointer-events: none; overflow: visible; }
  .awl-wire path { fill: none; stroke: #ffa657; stroke-width: 3; opacity: 0; transition: opacity .3s; }
  .awl-wire path.on { opacity: .9; }
  .awl-wire .br { stroke-dasharray: 8 8; stroke-width: 2.5; }
  .awl-eq { position: absolute; left: 960px; transform: translate(-50%, -50%) scale(.7); padding: 8px 16px; border-radius: 999px;
    background: #0d1117; border: 2px solid #ffa657; font: 700 18px/1 var(--mono); color: #ffa657; white-space: nowrap; opacity: 0;
    transition: opacity .4s, transform .5s cubic-bezier(.2,.9,.2,1); }
  .awl-eq.on { opacity: 1; transform: translate(-50%, -50%); }
  .awl-say { position: absolute; left: 110px; right: 110px; top: 896px; text-align: center; font: 600 34px/1.2 var(--sans); color: #f0f6fc; opacity: 0; transition: opacity .5s; }
  .awl-say small { display: block; margin-top: 10px; font: 500 20px/1.3 var(--mono); color: #9198a1; }
  .awl.peak .awl-say { opacity: 1; }
  .awl-tag { position: absolute; right: 110px; top: 84px; font: 600 14px/1 var(--mono); letter-spacing: .1em; color: #9198a1; padding: 8px 12px; border: 1px solid #3d444d; border-radius: 8px; }

  /* ---- Sandboxed Steps (sbx-) ---- */
  .sbx { --lg: #79c0ff; }
  .slide-head h2.sbx-h { font-size: 100px; }
  .sbx-src { position: absolute; left: 110px; top: 250px; font: 500 17px/1 var(--mono); color: #9198a1; letter-spacing: .02em; }
  .sbx-sim { position: absolute; left: 850px; top: 250px; font: 600 16px/1 var(--mono); letter-spacing: .14em; color: #79c0ff; }
  .sbx-yaml { position: absolute; left: 90px; top: 296px; width: 720px; border-radius: 16px; background: #0d1117f2; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; }
  .active .sbx-yaml { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .25s; }
  .sbx-yaml .cm-tab { height: 44px; font-size: 18px; }
  .sbx-yaml .cm-tab .sv { font-size: 14px; letter-spacing: .08em; }
  .sbx-code { padding: 14px 0 18px; font: 500 23px/34px var(--mono); color: #e6edf3; white-space: pre; }
  .sbx-l { padding: 0 22px; transition: background .35s, opacity .35s, box-shadow .35s; }
  .sbx-l.hot { background: #4493f81f; box-shadow: inset 4px 0 #4493f8; }
  .sbx-l.dim { opacity: .38; }
  .sbx-k { color: #79c0ff; } .sbx-v { color: #e6edf3; } .sbx-c { color: #8b949e; }
  .sbx-lane { position: absolute; left: 850px; width: 980px; height: 176px; cursor: pointer; opacity: .4; transition: opacity .4s; }
  .active .sbx-box { animation: rise .7s cubic-bezier(.2,.9,.2,1) both .5s; }
  .sbx-lane.on { opacity: 1; }
  .sbx-lane:focus-visible { outline: 3px solid #79c0ff; outline-offset: 6px; border-radius: 18px; }
  .sbx-box { position: absolute; left: 0; top: 0; width: 330px; height: 176px; box-sizing: border-box; padding: 16px 20px; border-radius: 16px; border: 2px dashed #4493f8; background: #0d1117f2; display: flex; flex-direction: column; gap: 9px; transition: background .4s, box-shadow .4s; }
  .sbx-lane.hot .sbx-box { background: #4493f81a; box-shadow: 0 0 40px -14px #4493f855; }
  .sbx-box i { display: flex; align-items: center; gap: 10px; font: 600 14px/1 var(--mono); font-style: normal; letter-spacing: .14em; color: #79c0ff; }
  .sbx-box i b { display: grid; place-items: center; width: 26px; height: 26px; border-radius: 50%; background: #4493f8; color: #0d1117; font-size: 15px; letter-spacing: 0; }
  .sbx-box strong { font-size: 26px; line-height: 1.1; color: #f0f6fc; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .sbx-box code { font: 500 15px/1.2 var(--mono); color: #c9d1d9; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .sbx-pol { margin-top: auto; align-self: flex-start; padding: 6px 10px; border-radius: 8px; border: 1px solid #3d444d; background: #161b22; font: 500 15px/1 var(--mono); color: #e6edf3; }
  .sbx-gate { position: absolute; left: 503px; top: 4px; bottom: 4px; border-left: 3px dashed #6e7681; }
  .sbx-rqs { position: absolute; left: 360px; top: 7px; margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 12px; }
  .sbx-rq { display: flex; align-items: center; gap: 14px; height: 46px; visibility: hidden; }
  .sbx-lane.on .sbx-rq { visibility: visible; }
  .sbx-trk { position: relative; width: 200px; height: 4px; border-radius: 2px; background: #30363d; }
  .sbx-trk::before { content: ""; position: absolute; inset: 0; border-radius: 2px; transform-origin: 0 50%; }
  .sbx-rq.ok .sbx-trk::before { background: #4493f8; }
  .sbx-rq.no .sbx-trk::before { right: 38%; background: #db6d28; }
  .sbx-rq.no .sbx-trk::after { content: "✕"; position: absolute; left: calc(62% - 8px); top: -9px; font: 700 22px/1 var(--mono); color: #ffa657; }
  .active .sbx-lane.on .sbx-trk::before { animation: sbx-go .5s cubic-bezier(.4,0,.2,1) both calc(var(--r) * 420ms + 200ms); }
  .active .sbx-lane.on .sbx-rq.no .sbx-trk::after { animation: sbx-in .3s ease-out both calc(var(--r) * 420ms + 700ms); }
  @keyframes sbx-go { from { transform: scaleX(0); } to { transform: none; } }
  @keyframes sbx-in { from { opacity: 0; } }
  .sbx-chip { display: grid; grid-template-columns: auto auto; grid-template-rows: auto auto; column-gap: 14px; row-gap: 3px; align-items: baseline; width: 380px; box-sizing: border-box; padding: 6px 14px; border-radius: 10px; border: 2px solid #4493f8; background: #4493f81a; }
  .active .sbx-lane.on .sbx-chip { animation: rise .45s cubic-bezier(.2,.9,.2,1) both calc(var(--r) * 420ms + 650ms); }
  .sbx-chip b { font: 600 18px/1.1 var(--mono); color: #f0f6fc; white-space: nowrap; }
  .sbx-chip em { justify-self: end; font: 700 14px/1 var(--mono); font-style: normal; letter-spacing: .08em; color: #79c0ff; white-space: nowrap; }
  .sbx-chip small { grid-column: 1 / -1; font: 500 13px/1.1 var(--mono); color: #9198a1; white-space: nowrap; }
  .sbx-rq.no .sbx-chip { border-style: dashed; border-color: #db6d28; background: #db6d2814; }
  .sbx-rq.no .sbx-chip b { color: #c9d1d9; text-decoration: line-through 2px #ffa657; }
  .sbx-rq.no .sbx-chip em { color: #ffa657; }
  .sbx-hint { position: absolute; left: 110px; top: 800px; width: 1700px; margin: 0; font: 500 30px/1.3 var(--sans); color: #e6edf3; transition: opacity .4s; }
  .sbx.p-end .sbx-hint { opacity: 0; }
  .sbx-bounds { position: absolute; left: 90px; top: 790px; width: 1740px; display: grid; grid-template-columns: repeat(4, 1fr); gap: 20px; pointer-events: none; }
  .sbx-card { height: 138px; box-sizing: border-box; padding: 16px 20px; border-radius: 14px; border: 1px solid #3d444d; border-top: 4px solid #4493f8; background: #161b22f2; opacity: 0; transform: translateY(12px); transition: opacity .4s, transform .4s; transition-delay: calc(var(--i) * 90ms); }
  .sbx-card:nth-child(4) { border-top-color: #db6d28; }
  .sbx.p-end .sbx-card { opacity: 1; transform: none; }
  .sbx-card i { display: block; margin-bottom: 10px; font: 600 15px/1 var(--mono); font-style: normal; letter-spacing: .14em; color: #79c0ff; }
  .sbx-card:nth-child(4) i { color: #ffa657; }
  .sbx-card span { font: 500 20px/1.3 var(--sans); color: #e6edf3; }
  /* ---- /Sandboxed Steps ---- */

  /* --- turn automation into value --- */
  .tv .slide-head h2 { --lg: #5fed83; }
  .tv-live { position: absolute; right: 110px; top: 120px; display: flex; align-items: center; gap: 14px; padding: 16px 26px; border-radius: 99px; background: #161b22e8; border: 1px solid #3d444d;
    font: 500 20px/1 var(--mono); letter-spacing: .08em; color: #d1d7e0; text-transform: uppercase; }
  .tv-live::before { content: ""; width: 12px; height: 12px; border-radius: 50%; background: #3fb950; box-shadow: 0 0 12px #3fb95055; animation: tvpulse 1.6s ease-in-out infinite; }
  .tv-live b { color: #f0f6fc; font-variant-numeric: tabular-nums; }
  @keyframes tvpulse { 50% { opacity: .35; } }
  .tv-kpis { position: absolute; left: 110px; right: 110px; top: 290px; display: grid; grid-template-columns: repeat(4, 1fr); gap: 30px; }
  .tv-kpi { height: 150px; padding: 22px 26px; border-radius: 18px; background: #161b22e8; border: 1px solid #3d444d; border-top: 4px solid var(--c); display: flex; flex-direction: column; justify-content: space-between; }
  .active .tv-kpi { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 90ms + .3s); }
  .tv-kpi div { display: flex; justify-content: space-between; align-items: center; }
  .tv-kpi i { font: 600 16px/1 var(--mono); letter-spacing: .2em; text-transform: uppercase; color: #9198a1; font-style: normal; }
  .tv-kpi em { font: 700 22px/1 var(--mono); font-style: normal; color: var(--c); padding: 7px 12px; border-radius: 8px; background: #ffffff0d; opacity: 0; transform: scale(.8); transition: opacity .4s, transform .5s cubic-bezier(.2,1.6,.4,1); }
  .tv-kpi.done em { opacity: 1; transform: none; }
  .tv-kpi b { font: 700 62px/1 var(--mono); color: #f0f6fc; font-variant-numeric: tabular-nums; letter-spacing: -.03em; }
  .tv-kpi small { font: 500 24px/1 var(--mono); color: #9198a1; margin-left: 10px; }
  .tv-panels { position: absolute; left: 110px; right: 110px; top: 470px; display: grid; grid-template-columns: repeat(3, 1fr); gap: 30px; }
  .tv-p { height: 440px; padding: 24px 26px 14px; border-radius: 18px; background: #161b22e8; border: 1px solid #3d444d; }
  .active .tv-p { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 110ms + .6s); }
  .tv-p h4 { margin: 0; font-size: 30px; font-variation-settings: "wght" 650, "wdth" var(--wdth); color: #f0f6fc; }
  .tv-p svg { display: block; width: 100%; height: 360px; margin-top: 8px; overflow: visible; }
  .tv-p svg text { font: 500 15px/1 var(--mono); fill: #9198a1; }
  .tv-p svg .grid { stroke: #ffffff12; }
  .tv-p svg .end { opacity: 0; transition: opacity .5s; font-size: 18px; font-weight: 700; }
  .tv-p.done svg .end { opacity: 1; }
  .tv-cap { position: absolute; left: 110px; right: 110px; top: 952px; font: 500 18px/1.3 var(--mono); color: #9198a1; }

  /* --- turn intent into value: the turn intent to automation cards, Markdown → design agent → frozen value function --- */
  .pf-card.tiv-md { left: 110px; width: 580px; }
  .pf-md.tiv-md .file { font-size: 17px; }
  .pf-md.tiv-md pre { min-height: 0; font-size: 19px; }
  .tiv-md pre > span { transition: opacity .6s; }
  .tiv-md.dim pre > span { opacity: .3; }
  .tiv-hl { border-radius: 4px; padding: 0 2px; margin: 0 -2px; background: transparent; transition: background .4s, box-shadow .4s; }
  .tiv-hl.on { background: color-mix(in srgb, var(--c) 28%, transparent); box-shadow: 0 0 0 1.5px var(--c); }
  .pf-card.tiv-ai { left: 750px; width: 380px; padding: 22px; --c: #ab7df8; }
  .tiv-who { display: flex; align-items: center; gap: 16px; padding-bottom: 18px; border-bottom: 1px solid #3d444d; }
  .tiv-orb { position: relative; width: 64px; height: 64px; flex: none; box-sizing: border-box; border-radius: 50%; display: grid; place-items: center; background: #0d1117; border: 2px solid #3d444d; transition: border-color .4s, box-shadow .4s; }
  .tiv-orb::after { content: ""; position: absolute; inset: -2px; border-radius: 50%; box-shadow: 0 0 46px #ab7df8cc; opacity: 0; pointer-events: none; }
  .tiv-orb svg { width: 34px; height: 34px; fill: #f0f6fc; }
  .tiv-ai.busy .tiv-orb { border-color: #ab7df8; }
  .tiv-ai.busy .tiv-orb::after { animation: glow-pulse .9s ease-in-out infinite; }
  .tiv-ai.done .tiv-orb { border-color: #ab7df8; box-shadow: 0 0 26px #ab7df855; }
  .tiv-who b { display: block; font-size: 24px; color: #f0f6fc; }
  .tiv-who code { display: block; margin-top: 6px; font: 500 16px/1.3 var(--mono); color: #d2a8ff; }
  .tiv-slot { margin-top: 14px; padding: 8px 12px; border-left: 3px solid #3d444d; border-radius: 4px; transition: border-color .4s, background .4s; }
  .tiv-slot em { display: block; font: 700 13px/1 var(--mono); font-style: normal; letter-spacing: .14em; color: var(--c); opacity: .45; transition: opacity .4s; }
  .tiv-slot span { display: block; margin-top: 7px; font-size: 20px; line-height: 1.25; color: #f0f6fc; opacity: 0; transform: translateY(6px); transition: opacity .35s, transform .45s; }
  .tiv-slot.on { border-color: var(--c); background: color-mix(in srgb, var(--c) 10%, transparent); }
  .tiv-slot.on em, .tiv-slot.on span { opacity: 1; transform: none; }
  .pf-card.tiv-fn { left: 1190px; width: 620px; --c: #56d4dd; transition: opacity .6s, transform .8s cubic-bezier(.2,.9,.2,1), border-color .5s, box-shadow .5s; }
  .tiv-fn .file { padding: 18px 22px; border-bottom: 1px solid #3d444d; font: 500 17px/1 var(--mono); color: #d1d7e0; }
  .tiv-fn pre { margin: 0; padding: 18px 22px; height: 306px; font: 500 17px/27px var(--mono); white-space: pre; color: #e6edf3; }
  .tiv-tok { box-shadow: inset 0 -2px 0 var(--c); }
  .tiv-go { margin: 0 18px 18px; padding: 10px 14px; border-radius: 10px; background: #56d4dd14; border: 1px solid #56d4dd55; font: 600 16px/1.35 var(--mono); color: #56d4dd; opacity: 0; transform: scale(1.12); transition: opacity .3s, transform .4s cubic-bezier(.2,1.6,.4,1); }
  .tiv-go.on { opacity: 1; transform: none; }
  .tiv-go span { display: block; color: #9198a1; font-weight: 500; }
  .pf-card.tiv-fn.frozen { border-color: #56d4dd; box-shadow: 0 30px 80px -30px #000, 0 0 60px -10px #56d4dd99; }
  .tiv-ghost { position: absolute; left: 0; top: 0; z-index: 3; padding: 3px 9px; border-radius: 6px; font: 600 19px/1.3 var(--mono); white-space: nowrap; color: #0d1117; background: var(--c); box-shadow: 0 12px 30px -8px var(--c); opacity: 0; pointer-events: none; }
  .tiv-cap { position: absolute; left: 110px; right: 110px; top: 968px; font: 500 16px/1.35 var(--mono); color: #9198a1; }
  .tiv-now *, .tiv-now *::after { transition: none !important; }

  /* --- value column: GitHub-native building blocks (pull request, timeline) --- */
  .vg-card { box-sizing: border-box; border: 1px solid #3d444d; border-radius: 12px; background: #0d1117f2; overflow: hidden; }
  .vg-badge { display: inline-flex; align-items: center; gap: 8px; height: 36px; padding: 0 16px; border-radius: 999px; font-size: 18px; font-weight: 600; color: #fff; background: #238636; white-space: nowrap; transition: background .4s; }
  .vg-badge.merged { background: #8957e5; }
  .vg-badge svg { width: 17px; height: 17px; fill: #fff; }
  .vg-lbl { padding: 3px 11px; border-radius: 999px; border: 1px solid #3d444d; font-size: 15px; font-weight: 600; color: #d1d7e0; }
  .vg-diff { margin-left: auto; font: 600 18px/1 var(--mono); color: #9198a1; }
  .vg-diff .add { color: #3fb950; }
  .vg-diff .del { color: #f85149; }
  .vg-ev { position: relative; display: grid; grid-template-columns: 46px 1fr; column-gap: 16px; align-items: center; min-height: 58px; padding-bottom: 16px; opacity: .15; transition: opacity .45s; }
  .vg-ev.on { opacity: 1; }
  .vg-ev::before { content: ""; position: absolute; left: 22px; top: 46px; bottom: 0; width: 2px; background: #3d444d; }
  .vg-ev:last-child::before { display: none; }
  .vg-dot { width: 46px; height: 46px; box-sizing: border-box; border-radius: 50%; display: grid; place-items: center; background: #21262d; border: 2px solid #3d444d; overflow: hidden; font-size: 22px; color: #0d1117; }
  .vg-dot svg { width: 22px; height: 22px; fill: #d1d7e0; }
  .vg-dot svg.av { width: 100%; height: 100%; }
  .vg-dot.open { background: #238636; border-color: #238636; }
  .vg-dot.merged { border-color: #8957e5; }
  .vg-dot.ok { background: #1f6feb; border-color: #1f6feb; }
  .vg-dot.gold { background: #e3b341; border-color: #e3b341; }
  .vg-dot.open svg, .vg-dot.ok svg { fill: #fff; }
  .vg-ev b { display: block; font-size: 23px; line-height: 1.2; font-weight: 600; color: #f0f6fc; }
  .vg-ev span { display: block; margin-top: 4px; font-size: 18px; line-height: 1.3; color: #9198a1; }
  .vg-ev span strong { color: var(--c, #f0f6fc); font-weight: 700; }
  .vg-cap { position: absolute; left: 110px; right: 110px; top: 968px; font: 500 16px/1.35 var(--mono); color: #9198a1; }
  .vg-now *, .vg-now *::after { transition: none !important; }

  /* --- deliver · accept · attribute (column under turn automation into value) --- */
  .daa-ex { position: absolute; right: 110px; top: 140px; display: flex; align-items: center; gap: 12px; padding: 11px 18px; border: 2px dashed #e3b341; border-radius: 999px; background: #0d1117cc; font: 600 17px/1 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: #e3b341; }
  .daa-ex b { color: #f0f6fc; letter-spacing: .04em; text-transform: none; }
  .active .daa-ex { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .5s; }
  .daa-pr, .daa-tl, .daa-days { position: absolute; }
  .active .daa-pr, .active .daa-tl, .active .daa-days { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 160ms + .3s); }
  .daa-pr { left: 110px; top: 262px; width: 1700px; padding: 18px 24px; }
  .daa-pr h3 { margin: 0 0 14px; font-size: 30px; line-height: 1.2; font-weight: 600; color: #f0f6fc; }
  .daa-pr p { display: flex; align-items: center; gap: 14px; margin: 0; font-size: 20px; color: #9198a1; }
  .daa-pr p b { color: #f0f6fc; font-weight: 600; }
  .daa-tl { left: 110px; top: 430px; width: 780px; }
  .daa-days { left: 950px; top: 430px; width: 860px; }
  .daa-days > i { display: block; font: 600 16px/1.3 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: #9198a1; font-style: normal; }
  .daa-wins { display: flex; justify-content: space-between; margin: 20px 0 10px; font: 600 17px/1 var(--mono); }
  .daa-wins span { opacity: 0; transition: opacity .4s; }
  .daa-wins span.on { opacity: 1; }
  .daa-wins span:first-child { color: #ffa657; }
  .daa-wins span:last-child { color: #79c0ff; }
  .daa-strip { display: flex; align-items: center; gap: 6px; }
  .daa-sq { width: 54px; height: 54px; box-sizing: border-box; border-radius: 8px; display: grid; place-items: center; font: 700 22px/1 var(--mono); border: 2px solid #30363d; background: #161b22; transform: scale(.6); opacity: 0; transition: opacity .3s, transform .35s cubic-bezier(.2,1.6,.4,1); }
  .daa-sq.on { opacity: 1; transform: none; }
  .daa-sq.miss { background: #db6d2833; border-color: #ffa657; color: #ffa657; }
  .daa-sq.full { background: #1f6feb40; border-color: #79c0ff; color: #79c0ff; }
  .daa-mg { width: 18px; align-self: stretch; display: grid; place-items: center; }
  .daa-mg::before { content: ""; width: 4px; height: 78px; border-radius: 2px; background: #8957e5; opacity: 0; transition: opacity .4s; }
  .daa-mg.on::before { opacity: 1; }
  .daa-legend { display: flex; justify-content: space-between; margin-top: 12px; font-size: 17px; color: #9198a1; }
  .daa-legend b { color: #d2a8ff; font-weight: 700; }
  .daa-tada { position: relative; margin-top: 30px; padding: 18px 24px; border: 2px dashed #3d444d; border-radius: 16px; background: #161b22e8; opacity: .15; transform: scale(.96); transition: opacity .4s, transform .5s cubic-bezier(.2,1.6,.4,1), border-color .4s, box-shadow .4s; }
  .daa-tada.on { opacity: 1; transform: none; border-style: solid; border-color: #e3b341; box-shadow: 0 0 50px #e3b34155; }
  .daa-tada > i { display: block; font: 600 15px/1 var(--mono); letter-spacing: .14em; color: #e3b341; font-style: normal; }
  .daa-tada > b { display: block; margin-top: 10px; font-size: 64px; line-height: 1; font-variation-settings: "wght" 800, "wdth" var(--wdth); color: #f0f6fc; }
  .daa-tada > span { display: block; margin-top: 10px; font-size: 19px; color: #c9d1d9; }
  .daa-sp { position: absolute; left: 50%; top: 50%; font-size: 22px; color: #e3b341; opacity: 0; pointer-events: none; }
  .daa-tada.on .daa-sp { animation: daa-burst 1.2s ease-out both calc(var(--k) * 40ms); }
  @keyframes daa-burst { 0% { opacity: 1; transform: translate(-50%, -50%) scale(.4); } 100% { opacity: 0; transform: translate(calc(-50% + var(--dx)), calc(-50% + var(--dy))) scale(1.2); } }

  /* --- from delivery to value: the full record (column under turn automation into value) --- */
  .dtv-stats, .dtv-chart { position: absolute; left: 110px; width: 1700px; }
  .active .dtv-stats, .active .dtv-chart { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 160ms + .3s); }
  .dtv-stats { top: 262px; display: grid; grid-template-columns: repeat(4, 1fr); gap: 20px; }
  .dtv-n { padding: 14px 20px; border: 1px solid #3d444d; border-radius: 12px; background: #161b22e8; }
  .dtv-n b { display: block; font-size: 46px; line-height: 1.05; font-variation-settings: "wght" 750, "wdth" var(--wdth); color: #f0f6fc; }
  .dtv-n span { display: block; margin-top: 6px; font-size: 18px; color: #9198a1; }
  .dtv-n.gold { border-color: #e3b341; }
  .dtv-n.gold b { color: #e3b341; }
  .dtv-chart { top: 404px; }
  .dtv-svg { display: block; width: 1700px; height: 552px; overflow: visible; }
  .dtv-svg text { font-family: var(--mono); font-size: 15px; fill: #9198a1; }
  .dtv-svg .dtv-grid { stroke: #ffffff14; }
  .dtv-svg .dtv-hd { font-size: 14px; font-weight: 600; letter-spacing: .1em; }
  .dtv-svg .dtv-cov { fill: none; stroke: #f0f6fc; stroke-width: 3.5; stroke-linejoin: round; }
  .dtv-svg .dtv-bb { fill: #db6d2840; stroke: #ffa657; stroke-width: 1.5; stroke-dasharray: 4 3; }
  .dtv-svg .dtv-ab { fill: #1f6feb4d; stroke: #79c0ff; stroke-width: 1.5; }
  .dtv-svg .dtv-gap { fill: #79c0ff; font-weight: 600; font-size: 14px; }
  .dtv-svg .dtv-cd { fill: #e3b341; stroke: #0d1117; stroke-width: 1.5; }
  .dtv-svg .dtv-cv { fill: #e3b341; font-weight: 700; font-size: 16px; }
  .dtv-svg .dtv-po { fill: #3fb950; }
  .dtv-svg .dtv-pm { fill: #a371f7; }
  .dtv-svg .dtv-pn { fill: #d1d7e0; font-weight: 600; font-size: 14px; }
  .dtv-svg .dtv-hi { fill: #f0f6fc; font-weight: 700; font-size: 18px; }
  .dtv-svg .dtv-end { fill: #f0f6fc; }
  .dtv-svg .dtv-cur { stroke: #f0f6fc; stroke-width: 1.5; opacity: .45; }
  .dtv-svg .dtv-fx { opacity: 0; transition: opacity .3s; }
  .dtv-svg .dtv-fx.on { opacity: 1; }
  .dtv-svg .dtv-ex rect { fill: #e3b34112; stroke: #e3b341; stroke-width: 2; stroke-dasharray: 6 4; }
  .dtv-svg .dtv-ex text { fill: #e3b341; font-size: 15px; font-weight: 700; }
  .dtv-cap { position: absolute; left: 110px; right: 110px; top: 968px; font: 500 16px/1.35 var(--mono); color: #9198a1; }
  .dtv-now *, .dtv-now *::after { transition: none !important; }

  /* --- turn intent to automation --- */
  .slide-head h2.pf-h { font-size: 100px; }
  .pfx .slide-head h2 { --lg: #5fed83; }
  .pf-card { position: absolute; top: 360px; border-radius: 18px; background: #161b22e8; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000, 0 0 50px -25px color-mix(in srgb, var(--c) 33%, transparent); opacity: 0; transform: translateY(30px) scale(.97); transition: opacity .6s, transform .8s cubic-bezier(.2,.9,.2,1); }
  .pf-card.on { opacity: 1; transform: none; }
  .pf-tta { position: absolute; left: 1330px; top: 112px; width: 480px; display: flex; align-items: center; gap: 26px; padding: 20px 28px; border-radius: 22px;
    background: #161b22e8; border: 1px solid #3d444d; transition: border-color .5s, box-shadow .5s; }
  .pf-tta svg { width: 96px; height: 96px; flex: none; transform: rotate(-90deg); }
  .pf-tta circle { fill: none; stroke-width: 9; }
  .pf-tta .bg { stroke: #ffffff14; }
  .pf-tta .fg { stroke: #3fb950; stroke-linecap: round; }
  .pf-tta i { display: block; font: 600 17px/1 var(--mono); letter-spacing: .25em; text-transform: uppercase; color: #9198a1; font-style: normal; margin-bottom: 10px; }
  .pf-tta b { font: 700 64px/1 var(--mono); color: #f0f6fc; font-variant-numeric: tabular-nums; letter-spacing: -.03em; }
  .pf-tta.done { border-color: #3fb950; box-shadow: 0 0 60px -10px #3fb95055; }
  .pf-tta.done b { color: #3fb950; }
  .pf-card .cap { font: 600 16px/1 var(--mono); letter-spacing: .25em; text-transform: uppercase; color: var(--c); position: absolute; top: -40px; left: 4px; }
  .pf-prompt { left: 130px; top: 318px; width: 380px; height: 500px; padding: 70px 22px 40px; --c: #ab7df8; border-radius: 58px; background: #0d1117; border: 12px solid #1c2128;
    box-shadow: 0 0 0 2px #3d444d, 0 0 0 4px #0d1117, 0 40px 90px -30px #000, 0 0 70px -25px color-mix(in srgb, var(--c) 33%, transparent); }
  .pf-prompt::before { content: ""; position: absolute; top: 14px; left: 50%; width: 110px; height: 32px; margin-left: -55px; border-radius: 99px; background: #000; }
  .pf-prompt::after { content: ""; position: absolute; bottom: 10px; left: 50%; width: 130px; height: 5px; margin-left: -65px; border-radius: 99px; background: #d1d7e0aa; }
  .pf-prompt .cap { top: -52px; left: -8px; }
  .pf-prompt .sb { position: absolute; top: 20px; left: 30px; right: 28px; display: flex; justify-content: space-between; font: 600 17px/1 var(--sans, inherit); color: #f0f6fc; }
  .pf-prompt .sb span { letter-spacing: .1em; font-size: 13px; }
  .pf-prompt .you { font-size: 18px; color: #9198a1; margin-bottom: 14px; text-align: center; padding-bottom: 14px; border-bottom: 1px solid #ffffff14; }
  .pf-prompt .msg { font-size: 28px; line-height: 1.28; min-height: 140px; margin-left: 28px; background: linear-gradient(135deg, #8957e5, #6e40c9); color: #fff; border-radius: 26px 26px 6px 26px; padding: 18px 22px; }
  .pf-prompt .reply { margin: 16px 28px 0 0; font-size: 20px; color: #d1d7e0; background: #21262d; border-radius: 26px 26px 26px 6px; padding: 16px 20px; opacity: 0; transition: opacity .5s; }
  .pf-prompt .reply.on { opacity: 1; }
  .pf-prompt .reply code, .pf-md .file { font-family: var(--mono); color: #d1d7e0; }
  .pf-caret { display: inline-block; width: 3px; height: 1em; margin-left: 2px; vertical-align: -3px; background: currentColor; animation: blink 1s steps(1) infinite; }
  @keyframes blink { 50% { opacity: 0; } }
  .pf-md { left: 570px; width: 480px; --c: #4493f8; }
  .pf-md .file { padding: 18px 26px; border-bottom: 1px solid #3d444d; font-size: 19px; }
  .pf-md pre { margin: 0; padding: 22px 24px; font: 500 20px/1.55 var(--mono); min-height: 300px; white-space: pre-wrap; }
  .pf-yml { left: 1090px; width: 300px; --c: #9198a1; }
  .pf-yml .file { padding: 18px 20px; border-bottom: 1px solid #3d444d; font: 500 15px/1 var(--mono); color: #d1d7e0; }
  .pf-yml pre { margin: 0; padding: 18px 20px 14px; font: 500 14px/1.6 var(--mono); min-height: 250px; white-space: pre; overflow: hidden; }
  .pf-yml .go { margin: 0 16px 16px; padding: 10px 12px; border-radius: 10px; background: #9198a114; border: 1px solid #9198a155; font: 600 14px/1.35 var(--mono); color: #d1d7e0; opacity: 0; transition: opacity .4s; }
  .pf-yml .go.on { opacity: 1; }
  .pf-yml .go span { display: block; color: #9198a1; font-weight: 500; }
  .pf-issue { left: 1430px; width: 380px; padding: 30px; --c: #3fb950; }
  .pf-issue h4 { margin: 0 0 22px; font-size: 28px; line-height: 1.2; display: flex; flex-wrap: wrap; gap: 12px; align-items: center; }
  .pf-issue h4 small { color: #9198a1; font-weight: 400; }
  .pf-issue .open { font-size: 18px; padding: 6px 14px; border-radius: 99px; background: #238636; color: #fff; }
  .pf-issue ul { margin: 0; padding: 22px 0 0 26px; border-top: 1px solid #3d444d; display: flex; flex-direction: column; gap: 14px; font-size: 23px; color: #d1d7e0; }
  .pf-issue li { opacity: 0; transform: translateX(-12px); transition: opacity .4s, transform .5s; }
  .pf-issue li.on { opacity: 1; transform: none; }
  .pf-issue b { color: #f0f6fc; font-variant-numeric: tabular-nums; }
  .pf-link { position: absolute; top: 560px; height: 2px; background: linear-gradient(90deg, var(--a), var(--b)); transform-origin: left; transform: scaleX(0); transition: transform .8s cubic-bezier(.2,.9,.2,1); }
  .pf-link.on { transform: scaleX(1); }
  .pf-tag { position: absolute; top: 860px; font: 600 17px/1.3 var(--mono); color: #9198a1; text-align: center; width: 320px; opacity: 0; transition: opacity .5s; }
  .pf-tag.on { opacity: 1; }
  .pf-tag em { display: block; font-style: normal; color: #f0f6fc; font-size: 23px; margin-bottom: 6px; }

  /* --- anatomy of a workflow --- */
  .an .slide-head h2 { --lg: #5fed83; }
  .an-file { position: absolute; left: 200px; top: 270px; width: 780px; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; }
  .an-file .file { height: 56px; box-sizing: border-box; padding: 0 24px; display: flex; align-items: center; border-bottom: 1px solid #3d444d; font: 500 19px/1 var(--mono); color: #d1d7e0; }
  .an-code { position: relative; padding: 18px 0; font: 500 21px/30px var(--mono); white-space: pre; }
  .an-ln { position: relative; z-index: 1; padding: 0 26px; height: 30px; opacity: .38; transition: opacity .5s; }
  .an-ln.on { opacity: 1; }
  .an-band { position: absolute; left: 0; right: 0; background: color-mix(in srgb, var(--c) 9%, transparent); border-left: 4px solid var(--c); opacity: 0; transition: opacity .5s, background .5s, box-shadow .5s; }
  .an-band.on { opacity: 1; }
  .an-band.hot { background: color-mix(in srgb, var(--c) 22%, transparent); box-shadow: inset 0 0 40px -12px color-mix(in srgb, var(--c) 33%, transparent); }
  .an-tok { border-radius: 6px; transition: background .4s, box-shadow .4s; }
  .an-tok.hot { background: color-mix(in srgb, var(--c) 30%, transparent); box-shadow: 0 0 0 2px var(--c), 0 0 24px color-mix(in srgb, var(--c) 33%, transparent); }
  .an-bot { position: absolute; z-index: 2; right: 18px; display: flex; align-items: center; gap: 10px; height: 30px; padding: 0 14px 0 10px; border-radius: 99px; background: var(--c); color: #0d1117;
    font: 700 15px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; opacity: 0; transform: scale(.8); transition: opacity .5s, transform .6s cubic-bezier(.3,1.6,.4,1), box-shadow .5s; }
  .an-bot.on { opacity: 1; transform: none; }
  .an-bot svg { width: 22px; height: 22px; fill: #0d1117; }
  .an-bot.hot { box-shadow: 0 0 30px color-mix(in srgb, var(--c) 33%, transparent); }
  .an-brace { position: absolute; left: 150px; width: 26px; border: 3px solid var(--c); border-right: 0; border-radius: 14px 0 0 14px; opacity: 0; transform: translateX(-16px); transition: opacity .6s, transform .7s cubic-bezier(.2,.9,.2,1), box-shadow .5s; }
  .an-brace.on { opacity: 1; transform: none; }
  .an-brace.hot { box-shadow: -10px 0 30px -12px color-mix(in srgb, var(--c) 33%, transparent); }
  .an-brace span { position: absolute; left: -24px; top: 50%; transform: translate(-50%, -50%) rotate(-90deg); white-space: nowrap; font: 600 18px/1 var(--mono); letter-spacing: .25em; text-transform: uppercase; color: var(--c); }
  .an-wires { position: absolute; inset: 0; width: 1920px; height: 1080px; pointer-events: none; overflow: visible; }
  .an-wires path { fill: none; stroke: var(--c); stroke-width: 2.5; opacity: 0; stroke-dasharray: 6 8; transition: opacity .5s; }
  .an-wires path.on { opacity: .55; }
  .an-wires path.hot { opacity: 1; animation: an-flow .8s linear infinite; }
  .an-wires circle { fill: var(--c); opacity: 0; transition: opacity .5s; }
  .an-wires circle.on { opacity: 1; }
  @keyframes an-flow { to { stroke-dashoffset: -28; } }
  .an-call { position: absolute; left: 1140px; width: 670px; height: 126px; box-sizing: border-box; padding: 18px 24px 0 96px; border-radius: 16px; background: #161b22e8; border: 1px solid #3d444d;
    opacity: 0; transform: translateX(30px); transition: opacity .6s, transform .7s cubic-bezier(.2,.9,.2,1), border-color .5s, box-shadow .5s; }
  .an-call.on { opacity: 1; transform: none; }
  .an-call.hot { border-color: var(--c); box-shadow: 0 0 50px -16px color-mix(in srgb, var(--c) 33%, transparent); }
  .an-cc { position: absolute; left: 1210px; top: 140px; width: 600px; height: 96px; display: flex; align-items: center; gap: 14px; font: 500 20px/1 var(--mono); opacity: 0; transform: translateY(-12px); transition: opacity .6s, transform .7s cubic-bezier(.2,.9,.2,1); }
  .an-cc.on { opacity: 1; transform: none; }
  .an-cc .term { padding: 14px 18px; border-radius: 12px; background: #0d1117; border: 1px solid #3d444d; color: #f0f6fc; white-space: nowrap; }
  .an-cc .term b { color: #3fb950; font-weight: 500; }
  .an-cc .arr { flex: 1; height: 3px; min-width: 40px; position: relative; background: repeating-linear-gradient(90deg, #9198a1 0 8px, transparent 8px 14px); background-size: 14px 3px; }
  .an-cc .arr::after { content: ""; position: absolute; right: -2px; top: -7px; border: 8px solid transparent; border-left: 12px solid #9198a1; border-right: 0; }
  .an-cc.hot .arr { animation: an-arr .6s linear infinite; }
  @keyframes an-arr { to { background-position: 14px 0; } }
  .an-cc .lockf { padding: 10px 16px; border-radius: 12px; background: #161b22; border: 1px solid #9198a1; color: #f0f6fc; white-space: nowrap; transition: box-shadow .5s; }
  .an-cc .lockf small { display: block; margin-top: 6px; font: 500 14px/1 var(--mono); color: #9198a1; }
  .an-cc.hot .lockf { box-shadow: 0 0 36px -8px #9198a155; }
  .an-call .an-num { position: absolute; left: 24px; top: 22px; width: 52px; height: 52px; border-radius: 14px; display: grid; place-items: center; font: 700 22px/1 var(--mono); color: #0d1117; background: var(--c); }
  .an-call h3 { margin: 0 0 10px; display: flex; align-items: center; gap: 14px; font-size: 32px; line-height: 1; font-variation-settings: "wght" 700, "wdth" var(--wdth); }
  .an-call h3 code { font: 500 16px/1 var(--mono); color: var(--c); padding: 6px 10px; border-radius: 8px; border: 1px solid color-mix(in srgb, var(--c) 50%, transparent); }
  .an-call p { margin: 0; font-size: 21px; line-height: 1.3; color: #d1d7e0; }
  .an-call p code { font: 500 18px var(--mono); color: var(--c); }

  /* --- reuse your CI: a boundary map of one compiled run --- */
  .cwa { --cw-ink: light-dark(#1f2328, #f0f6fc); --cw-mut: light-dark(#59636e, #9198a1); --cw-card: light-dark(#ffffff, #161b22); --cw-line: light-dark(#d1d9e0, #3d444d);
    --cw-run: light-dark(#f6f8fa, #0d1117); --cw-cmp: light-dark(#1a7f37, #3fb950); --cw-id: light-dark(#0969da, #4493f8); --cw-int: light-dark(#8250df, #ab7df8); --cw-sb: light-dark(#9a6700, #e3b341); }
  .cwa .slide-head { top: 66px; }
  .cwa .slide-head h2 { --lg: #e3b341; font-size: 76px; line-height: 1; }
  .cwa .slide-head h2 .line { display: block; }
  .cwa-g { position: absolute; top: 290px; font: 600 20px/1 var(--mono); letter-spacing: .16em; text-transform: uppercase; color: var(--c); opacity: .35; transition: opacity .5s; }
  .cwa-g.on { opacity: 1; }
  .cwa-card { position: absolute; height: 96px; box-sizing: border-box; padding: 16px 20px 0 22px; border-radius: 14px; background: var(--cw-card); border: 1px solid var(--cw-line);
    border-left: 6px solid var(--c); opacity: .3; transition: opacity .5s, box-shadow .5s, border-color .5s; }
  .cwa-card.on { opacity: 1; border-color: var(--c); box-shadow: 0 0 44px -14px var(--c); }
  .cwa-card h3 { margin: 0 0 8px; font-size: 26px; line-height: 1.1; color: var(--cw-ink); white-space: nowrap; }
  .cwa-card code { display: block; font: 500 19px/1.2 var(--mono); color: var(--c); white-space: nowrap; overflow: hidden; }
  .cwa-card i { position: absolute; right: 14px; top: 14px; width: 30px; height: 30px; border-radius: 50%; background: var(--c); color: var(--cw-card); font: 700 19px/30px var(--sans);
    font-style: normal; text-align: center; opacity: 0; transform: scale(.4); transition: opacity .4s, transform .5s cubic-bezier(.2,1.6,.4,1); }
  .cwa.peak .cwa-card i { opacity: 1; transform: none; }
  .cwa.peak .cwa-card.on { border-color: var(--cw-line); border-left-color: var(--c); box-shadow: none; }
  .cwa.peak .cwa-w.on { opacity: .5; }
  .cwa-g small { margin-left: 18px; font: 500 17px/1 var(--mono); letter-spacing: 0; text-transform: none; color: var(--cw-mut); }
  .cwa-run { position: absolute; left: 620px; top: 470px; width: 680px; height: 424px; box-sizing: border-box; border-radius: 16px; background: var(--cw-run); border: 2px solid var(--cw-line); }
  .cwa-run .file { height: 48px; box-sizing: border-box; padding: 0 20px 0 44px; display: flex; align-items: center; border-bottom: 1px solid var(--cw-line); font: 500 19px/1 var(--mono); color: var(--cw-ink); }
  .cwa-run .file span { margin-left: auto; color: var(--cw-mut); font-size: 16px; letter-spacing: .1em; text-transform: uppercase; }
  .cwa-spine { position: absolute; left: 18px; top: 60px; bottom: 34px; width: 3px; border-radius: 2px; background: var(--cw-line); }
  .cwa-job { position: absolute; left: 38px; right: 22px; box-sizing: border-box; padding: 0 16px; border-radius: 10px; border: 1px solid var(--cw-line); font: 500 20px/44px var(--mono); color: var(--cw-ink); }
  .cwa-job em { float: right; font-style: normal; font-size: 16px; color: var(--cw-mut); }
  .cwa-steps { position: absolute; left: 16px; right: 16px; top: 44px; height: 44px; box-sizing: border-box; padding: 0 14px; border-radius: 8px; border: 2px solid var(--cw-line);
    font: 500 18px/40px var(--mono); color: var(--cw-mut); transition: border-color .5s, color .5s, background .5s; }
  .cwa-steps.on { border-color: var(--c); color: var(--cw-ink); background: color-mix(in srgb, var(--c) 10%, transparent); }
  .cwa-sb { position: absolute; left: 16px; right: 16px; top: 96px; height: 72px; box-sizing: border-box; padding: 0 14px; border-radius: 8px; border: 2px dashed var(--cw-line);
    display: flex; align-items: center; gap: 12px; font: 600 19px/1.2 var(--mono); color: var(--cw-mut); transition: box-shadow .6s, background .6s, border-color .6s, color .6s; }
  .cwa.peak .cwa-sb { border-color: var(--cw-sb); color: var(--cw-sb); background: color-mix(in srgb, var(--cw-sb) 14%, transparent); box-shadow: 0 0 46px -10px var(--cw-sb); }
  .cwa-sb span { margin-left: auto; font-weight: 500; font-size: 16px; color: var(--cw-mut); }
  .cwa-note { position: absolute; top: 732px; width: 430px; margin: 0; font-size: 21px; line-height: 1.35; color: var(--cw-mut); opacity: 0; transition: opacity .6s; }
  .cwa-note b { color: var(--c); font-weight: 600; }
  .cwa-note.on { opacity: 1; }
  .cwa-svg { position: absolute; left: 0; top: 0; width: 1920px; height: 1080px; pointer-events: none; overflow: visible; }
  .cwa-w { fill: none; stroke: var(--c); stroke-width: 3; stroke-linejoin: round; opacity: .22; transition: opacity .5s; }
  .cwa-w.on { opacity: 1; }
  .cwa-w.lane { visibility: hidden; }
  .cwa-p { fill: var(--c); visibility: hidden; }
  .cwa-p.halo { opacity: .3; }
  .cwa-tally { position: absolute; left: 110px; right: 110px; top: 928px; height: 80px; box-sizing: border-box; padding: 0 32px; display: flex; align-items: center; gap: 40px; border-radius: 16px;
    border: 1px solid var(--cw-line); background: var(--cw-card); font: 600 28px/1 var(--sans); color: var(--cw-ink); opacity: 0; transform: translateY(14px); transition: opacity .6s, transform .7s cubic-bezier(.2,.9,.2,1); }
  .cwa.peak .cwa-tally { opacity: 1; transform: none; }
  .cwa-tally b { color: var(--cw-cmp); } .cwa-tally .nw b { color: var(--cw-sb); }
  .cwa-tally .nw { margin-left: auto; }

  /* --- cost management --- */
  .cm .slide-head h2 { --lg: #e3b341; }
  .cm-ed { position: absolute; left: 110px; top: 290px; width: 1010px; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; opacity: 0; }
  .active .cm-ed { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .cm-tab { display: flex; align-items: center; gap: 12px; height: 50px; padding: 0 22px; background: #151b23; border-bottom: 1px solid #3d444d; font: 500 19px/1 var(--mono); color: #f0f6fc; }
  .cm-tab span { color: #656c76; }
  .cm-tab .sv { margin-left: auto; color: #9198a1; font-size: 16px; letter-spacing: .1em; }
  .cm-crumb { padding: 12px 22px 4px; font: 400 16px/1 var(--mono); color: #9198a1; }
  .cm-code { position: relative; padding: 8px 0 14px; font: 500 21px/28px var(--mono); }
  .cm-row { display: flex; height: 28px; white-space: pre; }
  .cm-row .no { width: 92px; padding-right: 30px; text-align: right; color: #656c76; flex: none; }
  .cm-row.new .tx { animation: cmIn .6s cubic-bezier(.2,.9,.2,1) both; }
  .cm-row.chg .v { animation: cmFlash 1.2s ease-out both; border-radius: 4px; }
  @keyframes cmIn { from { opacity: 0; transform: translateX(-24px); filter: blur(4px); } to { opacity: 1; transform: none; filter: none; } }
  @keyframes cmFlash { from { background: #4493f866; } to { background: transparent; } }
  .cm-hl { position: absolute; left: 78px; border: 2px solid var(--c); border-radius: 6px; pointer-events: none; opacity: .45; transition: opacity .5s, box-shadow .5s;
    animation: cmBox .6s cubic-bezier(.2,.9,.2,1) both; }
  .cm-hl.hot { opacity: 1; box-shadow: 0 0 30px -4px var(--c), inset 0 0 24px -10px var(--c); }
  @keyframes cmBox { from { opacity: 0; transform: scale(1.04); } }
  .cm-pill { position: absolute; display: flex; align-items: center; gap: 12px; height: 46px; padding: 0 22px 0 6px; border-radius: 99px; background: #161b22; border: 2px solid var(--c);
    font: 600 22px/1 var(--sans); color: #f0f6fc; white-space: nowrap; opacity: .6; transition: opacity .5s, box-shadow .5s; animation: cmPop .7s cubic-bezier(.3,1.6,.4,1) both; }
  .cm-pill b { display: grid; place-items: center; width: 34px; height: 34px; border-radius: 99px; background: var(--c); color: #0d1117; font: 700 15px/1 var(--mono); }
  .cm-pill.hot { opacity: 1; box-shadow: 0 0 40px -6px var(--c); }
  @keyframes cmPop { from { opacity: 0; transform: translateX(-20px) scale(.6); } }
  .cm-meter { position: absolute; left: 1180px; top: 290px; width: 630px; padding: 22px 30px 20px; border-radius: 18px; background: #161b22e8; border: 1px solid #3d444d; opacity: 0; }
  .active .cm-meter { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .5s; }
  .cm-gmo { display: flex; gap: 10px; margin-bottom: 16px; }
  .cm-gmo span { font: 600 16px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; padding: 9px 16px; border-radius: 99px; border: 1px solid #3d444d; color: #656c76; transition: all .5s; }
  .cm-gmo span.on { color: #f0f6fc; border-color: var(--c); background: color-mix(in srgb, var(--c) 18%, transparent); box-shadow: 0 0 24px -8px var(--c); }
  .cm-meter i { display: block; font: 600 16px/1 var(--mono); letter-spacing: .25em; text-transform: uppercase; color: #9198a1; font-style: normal; }
  .cm-big { display: flex; align-items: baseline; gap: 14px; margin: 8px 0 10px; }
  .cm-big b { font: 700 72px/1 var(--mono); letter-spacing: -.04em; font-variant-numeric: tabular-nums; color: #f0f6fc; transition: color .6s; }
  .cm-big small { font: 500 26px/1 var(--mono); color: #9198a1; }
  .cm-big em { margin-left: auto; font: 700 40px/1 var(--mono); font-style: normal; color: #3fb950; opacity: 0; transition: opacity .5s; }
  .cm-big em.on { opacity: 1; }
  .cm-bars { display: flex; align-items: flex-end; gap: 14px; height: 120px; border-bottom: 1px solid #3d444d; }
  .cm-bar { flex: 1; display: flex; flex-direction: column; justify-content: flex-end; align-items: center; height: 100%; position: relative; }
  .cm-bar div { width: 100%; border-radius: 6px 6px 0 0; background: var(--c); box-shadow: 0 0 20px -6px var(--c); height: 0; transition: height .9s cubic-bezier(.2,.9,.2,1); }
  .cm-bar span { font: 600 15px/1 var(--mono); color: #d1d7e0; margin-bottom: 6px; opacity: 0; transition: opacity .4s .4s; font-variant-numeric: tabular-nums; }
  .cm-bar.on span { opacity: 1; }
  .cm-bar small { position: absolute; bottom: -26px; font: 500 14px/1 var(--mono); color: #9198a1; white-space: nowrap; }
  .cm-guard { margin-top: 38px; display: flex; align-items: center; gap: 12px; font: 500 18px/1.3 var(--mono); color: #656c76; padding: 12px 16px; border-radius: 10px; border: 1px dashed #3d444d; transition: all .5s; }
  .cm-guard.on { color: #f0f6fc; border-color: #d29922; background: #d2992214; }
  .cm-route { position: absolute; left: 1180px; top: 730px; width: 630px; height: 264px; border-radius: 18px; background: #161b22e8; border: 1px solid #3d444d; overflow: hidden; opacity: 0; transition: border-color .6s, box-shadow .6s; }
  .active .cm-route { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .7s; }
  .cm-route.on { border-color: #ab7df8; box-shadow: 0 0 60px -20px #ab7df8; }
  .cm-route i { position: absolute; left: 30px; top: 22px; font: 600 16px/1 var(--mono); letter-spacing: .25em; text-transform: uppercase; color: #9198a1; font-style: normal; }
  .cm-route.on i { color: #d2a8ff; }
  .cm-route canvas { position: absolute; left: 0; top: -14px; width: 630px; height: 284px; }

  /* --- cost guardrails --- */
  .cg .slide-head h2 { --lg: #e3b341; }
  .cg-now * { transition: none !important; }
  .cg-modes { position: absolute; left: 1180px; top: 84px; width: 630px; display: grid; grid-template-columns: repeat(3, 1fr); gap: 14px; opacity: 0; }
  .active .cg-modes { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .2s; }
  .cg-mode { padding: 14px 16px; border-radius: 14px; border: 1px solid #3d444d; background: #161b22d8; transition: border-color .5s, background .5s, box-shadow .5s; }
  .cg-mode b { display: block; font: 700 18px/1 var(--mono); letter-spacing: .16em; color: #8b949e; transition: color .5s; }
  .cg-mode span { display: block; margin-top: 10px; font: 600 19px/1.2 var(--sans); color: #8b949e; transition: color .5s; }
  .cg-mode small { display: block; margin-top: 8px; font: 500 13px/1.3 var(--mono); color: #8b949e; }
  .cg-mode.on { border-color: var(--c); background: color-mix(in srgb, var(--c) 14%, #161b22); box-shadow: 0 0 40px -14px var(--c); }
  .cg-mode.on b { color: var(--c); }
  .cg-mode.on span { color: #f0f6fc; }
  .cg-pipe { position: absolute; left: 110px; top: 296px; width: 1700px; height: 280px; opacity: 0; }
  .active .cg-pipe { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .35s; }
  .cg-lane { position: absolute; left: 20px; top: 239px; width: 1660px; border-top: 2px dashed #3d444d; }
  .cg-node { position: absolute; top: 90px; height: 124px; padding: 20px 16px 8px; box-sizing: border-box; border-radius: 14px; border: 2px solid color-mix(in srgb, var(--c) 40%, #3d444d); background: #0d1117e8; transition: border-color .4s, box-shadow .4s, background .4s; }
  .cg-node small { display: block; font: 500 15px/1 var(--mono); color: #9198a1; }
  .cg-node b { display: block; margin-top: 8px; font: 700 26px/1 var(--sans); color: var(--c); transition: opacity .4s; }
  .cg-node span { display: block; margin-top: 9px; font: 500 14px/1.2 var(--mono); color: #d1d7e0; white-space: nowrap; }
  .cg-node em { display: block; margin-top: 7px; font: 600 13px/1 var(--mono); letter-spacing: .1em; text-transform: uppercase; font-style: normal; color: #8b949e; white-space: nowrap; }
  .cg-node i { position: absolute; right: 12px; top: -14px; padding: 5px 10px; border-radius: 99px; font: 700 14px/1 var(--mono); font-style: normal; white-space: nowrap; opacity: 0; transition: opacity .3s; }
  .cg-node.on { border-color: var(--c); box-shadow: 0 0 40px -12px var(--c); }
  .cg-node.pass { border-color: var(--c); }
  .cg-node.pass i { opacity: 1; color: #0d1117; background: #4493f8; }
  .cg-node.skip { border-style: dashed; border-color: #3d444d; }
  .cg-node.skip b { opacity: .55; }
  .cg-node.skip i { opacity: 1; color: #d1d7e0; background: #21262d; border: 1px dashed #6e7681; }
  .cg-node.stop { border-color: #db6d28; background: #2d1a0dee; box-shadow: 0 0 50px -10px #db6d28; }
  .cg-node.stop i { opacity: 1; color: #0d1117; background: #db6d28; }
  .cg-node.allow i { opacity: 1; color: #0d1117; background: #4493f8; }
  .cg-auth { position: absolute; left: 550px; top: 0; width: 400px; height: 62px; box-sizing: border-box; padding: 10px 16px; border-radius: 12px; border: 2px dashed #3d444d; background: #0d1117d8; transition: border-color .4s, box-shadow .4s; }
  .cg-auth b { display: block; font: 700 21px/1 var(--sans); color: #8b949e; transition: color .4s; }
  .cg-auth small { display: block; margin-top: 6px; font: 500 13px/1 var(--mono); color: #8b949e; }
  .cg-auth i { position: absolute; right: 14px; top: 17px; padding: 6px 10px; border-radius: 8px; font: 700 15px/1 var(--mono); font-style: normal; color: #8b949e; border: 1px solid #3d444d; transition: all .3s; }
  .cg-auth:not(.off) { border-style: solid; border-color: #d29922; box-shadow: 0 0 40px -14px #d29922; }
  .cg-auth:not(.off) b { color: #e3b341; }
  .cg-auth.ask i { color: #e3b341; border-color: #d29922; animation: cgBlink .5s steps(2) infinite; }
  .cg-auth.ok i { color: #0d1117; background: #4493f8; border-color: #4493f8; }
  .cg-auth.deny i { color: #0d1117; background: #db6d28; border-color: #db6d28; }
  .cg-alink { position: absolute; left: 620px; top: 62px; height: 28px; border-left: 2px dashed #3d444d; }
  .cg-alink:not(.off) { border-left: 2px solid #d29922; box-shadow: 0 0 12px #d2992255; }
  .cg-tok { position: absolute; top: 222px; width: 36px; height: 36px; margin-left: -18px; border-radius: 99px; display: grid; place-items: center; font: 700 17px/1 var(--mono); color: #0d1117; background: #f0f6fc; box-shadow: 0 0 18px -2px #f0f6fc; opacity: 0; z-index: 2;
    transition: left .9s cubic-bezier(.5,0,.3,1), opacity .4s, background .3s, box-shadow .3s; }
  .cg-tok.ok { background: #4493f8; box-shadow: 0 0 22px -2px #4493f8; }
  .cg-tok.q { background: #d29922; box-shadow: 0 0 22px -2px #d29922; }
  .cg-tok.x { background: #db6d28; color: #0d1117; box-shadow: 0 0 22px -2px #db6d28; }
  .cg-tok u { position: absolute; top: 44px; left: 50%; transform: translateX(-50%); white-space: nowrap; text-decoration: none; font: 600 14px/1 var(--mono); color: #d1d7e0; }
  .cg-tok.x u { color: #ffa657; }
  .cg-tok.q u { color: #e3b341; }
  .cg-ed { position: absolute; left: 110px; top: 604px; width: 800px; height: 412px; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; opacity: 0; }
  .active .cg-ed { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .5s; }
  .cg-tab { display: flex; align-items: center; height: 46px; padding: 0 20px; background: #151b23; border-bottom: 1px solid #3d444d; font: 500 18px/1 var(--mono); color: #f0f6fc; }
  .cg-tab b { margin-left: auto; font: 500 14px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: #9198a1; }
  .cg-code { padding: 12px 0; font: 500 20px/28px var(--mono); }
  .cg-row { display: flex; height: 28px; white-space: pre; transition: background .4s, box-shadow .4s; }
  .cg-row .no { width: 56px; padding-right: 20px; text-align: right; color: #656c76; flex: none; }
  .cg-row.hot { background: color-mix(in srgb, var(--c) 18%, transparent); box-shadow: inset 4px 0 0 var(--c); }
  .cg-meter { position: absolute; left: 950px; top: 604px; width: 860px; height: 412px; box-sizing: border-box; padding: 20px 28px; border-radius: 16px; background: #161b22e8; border: 1px solid #3d444d; opacity: 0; }
  .active .cg-meter { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .65s; }
  .cg-meter > i { display: block; font: 600 15px/1 var(--mono); letter-spacing: .25em; text-transform: uppercase; color: #9198a1; font-style: normal; }
  .cg-run { display: flex; align-items: baseline; gap: 14px; margin-top: 12px; }
  .cg-run span { align-self: center; font: 700 17px/1 var(--mono); padding: 7px 10px; border-radius: 8px; border: 1px solid #3d444d; color: #d1d7e0; }
  .cg-run b { font: 700 60px/1 var(--mono); letter-spacing: -.03em; font-variant-numeric: tabular-nums; color: #f0f6fc; transition: color .4s; }
  .cg-run b.stop { color: #ffa657; }
  .cg-run small { font: 500 22px/1 var(--mono); color: #9198a1; }
  .cg-run em { align-self: center; margin-left: auto; padding: 8px 12px; border-radius: 8px; font: 700 17px/1 var(--mono); letter-spacing: .12em; font-style: normal; opacity: 0; }
  .cg-run em.warn { opacity: 1; color: #0d1117; background: #d29922; animation: cgBlink .8s steps(2) infinite; }
  .cg-run em.stop { opacity: 1; color: #0d1117; background: #db6d28; }
  .cg-run em.skip { opacity: 1; color: #d1d7e0; border: 1px dashed #6e7681; }
  .cg-run em.allow { opacity: 1; color: #0d1117; background: #4493f8; }
  .cg-bar { position: relative; margin-top: 16px; height: 24px; border-radius: 8px; background: #0d1117; border: 1px solid #3d444d; }
  .cg-bar .fill { position: absolute; left: 0; top: 0; bottom: 0; width: 0; border-radius: 7px; background: linear-gradient(90deg, #9e6a03, #d29922 62%, #db6d28 84%) 0 0 / 804px 100% no-repeat; }
  .cg-bar .zone { position: absolute; top: -6px; bottom: -6px; background: repeating-linear-gradient(135deg, #d2992240 0 6px, transparent 6px 12px); border-radius: 4px; transition: left .6s, width .6s; }
  .cg-bar .cap { position: absolute; top: -10px; bottom: -10px; width: 4px; margin-left: -2px; background: #db6d28; box-shadow: 0 0 12px #db6d2855; transition: left .6s; }
  .cg-key { display: flex; gap: 26px; margin-top: 12px; font: 500 14px/1 var(--mono); color: #9198a1; }
  .cg-key span::before { content: ""; display: inline-block; width: 14px; height: 12px; margin-right: 8px; vertical-align: -1px; }
  .cg-key .z::before { background: repeating-linear-gradient(135deg, #d29922a0 0 3px, transparent 3px 6px); }
  .cg-key .c::before { width: 4px; background: #db6d28; }
  .cg-day { display: flex; justify-content: space-between; align-items: baseline; margin-top: 24px; font: 600 15px/1 var(--mono); letter-spacing: .2em; text-transform: uppercase; color: #9198a1; }
  .cg-day b { font: 700 20px/1 var(--mono); letter-spacing: 0; color: #f0f6fc; font-variant-numeric: tabular-nums; transition: color .4s; }
  .cg-day b.over { color: #ffa657; }
  .cg-dbar { position: relative; display: flex; margin-top: 10px; height: 24px; border-radius: 8px; background: #0d1117; border: 1px solid #3d444d; }
  .cg-dbar .seg { flex: none; height: 100%; width: 0; overflow: hidden; display: grid; place-items: center; background: var(--c); font: 700 13px/1 var(--mono); color: #0d1117; white-space: nowrap; }
  .cg-dbar .seg:first-child { border-radius: 7px 0 0 7px; }
  .cg-dbar .dcap { position: absolute; top: -10px; bottom: -10px; width: 4px; margin-left: -2px; background: #d29922; box-shadow: 0 0 12px #d29922; transition: background .4s, box-shadow .4s; }
  .cg-dbar .dcap.over { background: #db6d28; box-shadow: 0 0 16px #db6d2855; }
  .cg-status { display: flex; align-items: center; gap: 16px; margin-top: 24px; min-height: 84px; box-sizing: border-box; padding: 12px 18px; border-radius: 12px; border: 1px solid #3d444d; border-left: 6px solid var(--c, #3d444d); background: #0d1117c0; font: 600 21px/1.3 var(--sans); color: #e6edf3; }
  .cg-status b { flex: none; width: 128px; font: 700 15px/1.2 var(--mono); letter-spacing: .12em; color: var(--c); }
  .cg-status.pop span { animation: cgPop .5s cubic-bezier(.2,.9,.2,1) both; }
  .cg-foot { position: absolute; left: 110px; top: 1034px; margin: 0; font: 500 15px/1 var(--sans); color: #8b949e; }
  @keyframes cgBlink { 50% { opacity: .45; } }
  @keyframes cgPop { from { opacity: 0; transform: translateY(6px); } to { opacity: 1; transform: none; } }

  /* --- budget steering --- */
  .bst .slide-head h2 { --lg: #e3b341; }
  .bst-now * { transition: none !important; }
  /* left: the API proxy that prices every request and appends notices */
  .bst-mon { position: absolute; left: 110px; top: 290px; width: 950px; height: 700px; opacity: 0; }
  .active .bst-mon { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .bst-mon svg { position: absolute; left: 0; top: 0; width: 950px; height: 700px; overflow: visible; }
  .bst-wire { fill: none; stroke: #c9d1d9; stroke-width: 2.5; stroke-dasharray: 8 8; animation: bstFlow 1.2s linear infinite; }
  .bst-wl { font: 600 18px var(--mono); fill: #f0f6fc; text-anchor: middle; letter-spacing: .08em; }
  .bst-model { fill: #161b22; stroke: #ab7df8; stroke-width: 2.5; transition: filter .25s; }
  .bst-mon.hit .bst-model { filter: drop-shadow(0 0 22px #ab7df855); }
  .bst-mn, .bst-pn { font: 700 32px var(--sans); fill: #f0f6fc; }
  .bst-px { fill: #0d1117eb; stroke: #e3b341; stroke-width: 2.5; }
  .bst-bay { fill: #e3b3410f; stroke: #e3b34199; stroke-width: 1.5; stroke-dasharray: 6 6; }
  .bst-beam { position: absolute; left: 240px; top: 362px; width: 4px; height: 136px; border-radius: 2px; background: #fff8e1; box-shadow: 0 0 18px 5px #e3b341; opacity: 0; pointer-events: none; }
  .bst-mon.scan .bst-beam { animation: bstScan .5s ease-in-out both; }
  .bst-st { position: absolute; left: 520px; top: 262px; padding: 8px 14px; border-radius: 99px; border: 2px solid #c9d1d9; font: 700 17px/1 var(--mono); letter-spacing: .08em; color: #f0f6fc; transition: background .3s, color .3s, border-color .3s, box-shadow .3s; }
  .bst-st.on { background: #e3b341; border-color: #e3b341; color: #0d1117; box-shadow: 0 0 30px -4px #e3b341; }
  .bst-la { position: absolute; left: 66px; top: 576px; font: 600 18px/1 var(--mono); color: #f0f6fc; }
  .bst-lamp { position: absolute; top: 566px; width: 104px; height: 44px; margin-left: -52px; box-sizing: border-box; border-radius: 22px; border: 2px solid #6e7681; display: grid; place-items: center; font: 700 20px/1 var(--mono); color: #f0f6fc; background: #0d1117; transition: background .4s, color .4s, border-color .4s, box-shadow .4s; }
  .bst-lamp.on { color: #0d1117; background: var(--c); border-color: var(--c); box-shadow: 0 0 34px -4px var(--c); }
  .bst-pk, .bst-rp, .bst-chip, .bst-fly { position: absolute; left: 0; top: 0; opacity: 0; pointer-events: none; transition-property: transform, opacity; transition-timing-function: cubic-bezier(.5,0,.25,1), ease; }
  .bst-pk { width: 128px; box-sizing: border-box; padding: 10px 14px 12px; border-radius: 12px; background: #161b22; border: 2px solid #f0f6fc; box-shadow: 0 0 26px -6px #f0f6fc; z-index: 2; transition-property: transform, opacity, border-color, box-shadow; }
  .bst-pk i { display: block; height: 7px; margin: 6px 0; border-radius: 4px; background: #c9d1d9; }
  .bst-pk i:nth-child(2) { width: 72%; } .bst-pk i:nth-child(3) { width: 86%; } .bst-pk i:nth-child(4) { width: 58%; }
  .bst-pk b { display: block; max-height: 0; overflow: hidden; margin: 0 -14px -12px; border-radius: 0 0 9px 9px; background: #e3b341; color: #0d1117; font: 700 15px/28px var(--mono); text-align: center; transition: max-height .35s, margin .35s; }
  .bst-pk.n { border-color: #e3b341; box-shadow: 0 0 40px -2px #e3b341; }
  .bst-pk.n b { max-height: 28px; margin-top: 8px; }
  .bst-rp { width: 96px; box-sizing: border-box; padding: 8px 12px; border-radius: 10px; background: #161b22; border: 2px solid #ab7df8; box-shadow: 0 0 24px -6px #ab7df8; }
  .bst-rp i { display: block; height: 6px; margin: 5px 0; border-radius: 3px; background: #d2a8ff; }
  .bst-rp i + i { width: 64%; }
  .bst-chip, .bst-fly { padding: 8px 14px; border-radius: 10px; background: #e3b341; color: #0d1117; font: 700 16px/1 var(--mono); white-space: nowrap; box-shadow: 0 0 30px -4px #e3b341; z-index: 3; }
  .bst-fly { z-index: 6; box-shadow: 0 0 40px 4px #e3b341; }
  .bst-cost { position: absolute; left: 600px; top: 410px; font: 700 26px/1 var(--mono); color: #f0f6fc; text-shadow: 0 0 12px #0d1117; opacity: 0; pointer-events: none; }
  .bst-cost.go { animation: bstCost 1.2s ease-out both; }
  .bst-aud { position: absolute; left: 40px; top: 664px; margin: 0; font: 600 19px/1.3 var(--mono); color: #f0f6fc; opacity: 0; transition: opacity .6s; }
  .bst-aud b { color: #e3b341; }
  .bst-aud.on { opacity: 1; }
  /* right: the agent's conversation, where the notices land */
  .bst-cv { position: absolute; left: 1110px; top: 64px; width: 590px; height: 946px; box-sizing: border-box; display: flex; flex-direction: column; border-radius: 18px; background: #0d1117f2; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; opacity: 0; }
  .active .bst-cv { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .45s; }
  .bst-ch { flex: none; display: flex; align-items: center; gap: 12px; height: 60px; padding: 0 22px; background: #151b23; border-bottom: 1px solid #3d444d; }
  .bst-ch svg { width: 30px; height: 30px; fill: #f0f6fc; }
  .bst-ch b { font: 700 24px/1 var(--sans); color: #f0f6fc; }
  .bst-ch span { font: 600 17px/1 var(--mono); color: #e6edf3; }
  .bst-ff { margin-left: auto; padding: 6px 12px; border-radius: 99px; border: 2px solid #f0f6fc; font: 700 15px/1 var(--mono); font-style: normal; color: #f0f6fc; opacity: 0; transition: opacity .4s; }
  .bst-ff.on { opacity: 1; animation: bstPulse .8s ease-in-out infinite; }
  .bst-pin { flex: none; display: flex; flex-direction: column; gap: 10px; padding: 16px 18px 10px; }
  .bst-msgs { flex: 1; min-height: 0; display: flex; flex-direction: column; justify-content: flex-end; gap: 10px; padding: 0 18px 18px; overflow: hidden; -webkit-mask-image: linear-gradient(transparent, #000 70px); mask-image: linear-gradient(transparent, #000 70px); }
  .bst-m { flex: none; box-sizing: border-box; padding: 10px 14px; border-radius: 12px; background: #161b22; border: 1px solid #30363d; border-left: 4px solid var(--c); font: 500 18px/1.35 var(--mono); color: #f0f6fc; overflow: hidden; }
  .bst-m.in { animation: bstGrow .6s cubic-bezier(.2,.9,.2,1) both; }
  .bst-m.in.q { animation: none; }
  .bst-m small { display: block; margin-bottom: 6px; font: 700 13px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: var(--c); }
  .bst-m.sys { --c: #f0f6fc; }
  .bst-m.usr { --c: #c9d1d9; }
  /* assistant turns share the model's purple; tool results are cyan */
  .bst-m.ast { --c: #ab7df8; }
  .bst-m.tool { --c: #9198a1; background: #0d1117; }
  .bst-m.say > div { font: 600 20px/1.3 var(--sans); }
  .bst-m.nt { --c: #e3b341; padding: 14px 16px; border: 2px solid #e3b341; border-left-width: 6px; background: #241d0c; box-shadow: 0 0 44px -12px #e3b341; transition: box-shadow .5s, background .5s; }
  .bst-nh { display: flex; align-items: center; gap: 10px; }
  .bst-nh b { font: 700 18px/1 var(--mono); color: #e3b341; }
  .bst-nh em { margin-left: auto; padding: 6px 10px; border-radius: 99px; background: #e3b341; color: #0d1117; font: 700 13px/1 var(--mono); font-style: normal; white-space: nowrap; }
  .bst-m.nt p { margin: 6px 0 0; max-height: 120px; font: 600 22px/1.25 var(--sans); color: #f0f6fc; transition: max-height .6s, opacity .4s, margin .6s; }
  .bst-m.nt p.big { margin-top: 12px; font: 600 22px/1.1 var(--sans); color: #f0f6fc; }
  .bst-m.nt p.big b { font: 700 40px/1 var(--mono); color: #f0f6fc; }
  .bst-m.nt p.d1 { margin-top: 12px; font: 700 26px/1.2 var(--sans); color: #e3b341; }
  .bst-m.nt.done { box-shadow: none; background: #e3b34110; border-style: dashed; }
  .bst-m.nt.done p { max-height: 0; margin-top: 0; opacity: 0; }
  .bst-m.ok { --c: #ab7df8; border: 2px solid #ab7df8; border-left-width: 6px; background: #1c1530; box-shadow: 0 0 44px -12px #ab7df8; }
  .bst-m.ok b { display: block; margin-top: 6px; font: 700 21px/1.3 var(--sans); color: #f0f6fc; }
  .bst-m.ok em { display: inline-block; margin-top: 10px; padding: 6px 12px; border-radius: 99px; background: #d2a8ff; color: #0d1117; font: 700 14px/1 var(--mono); font-style: normal; }
  /* the AI-credit budget beside the conversation: green, amber past 80%, red past 90% */
  .bst-mt { position: absolute; left: 1722px; top: 64px; width: 88px; height: 946px; opacity: 0; --c: #8b949e; }
  .active .bst-mt { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .6s; }
  .bst-mt > b { display: block; text-align: center; font: 700 19px/1 var(--mono); letter-spacing: .12em; text-transform: uppercase; color: #f0f6fc; }
  .bst-tr { position: absolute; left: 14px; top: 46px; width: 60px; height: 900px; box-sizing: border-box; border-radius: 16px; background: #0d1117; border: 2px solid #6e7681; }
  .bst-fill { position: absolute; left: 4px; right: 4px; bottom: 4px; border-radius: 11px; background: var(--c); box-shadow: 0 0 34px -4px var(--c); transition: background .6s, box-shadow .6s, opacity .6s; }
  .bst-mt.r .bst-fill { animation: bstPulse 1.1s ease-in-out infinite; }
  .bst-foot { position: absolute; left: 110px; top: 1034px; margin: 0; font: 500 16px/1 var(--sans); color: #e6edf3; }
  .bst-evb { position: absolute; left: 110px; top: 326px; z-index: 5; }
  /* the loop: the finished run fades out before the slide restarts from an empty session */
  .bst-msgs, .bst-pin { transition: opacity .6s; }
  .bst-out .bst-msgs, .bst-out .bst-pin, .bst-out .bst-aud, .bst-out .bst-fill { opacity: 0; }
  @keyframes bstFlow { to { stroke-dashoffset: -32; } }
  @keyframes bstScan { 0% { opacity: 0; transform: translateX(0); } 15%, 85% { opacity: 1; } 100% { opacity: 0; transform: translateX(256px); } }
  @keyframes bstCost { 0% { opacity: 0; transform: translate(-50%, 10px); } 20% { opacity: 1; } 100% { opacity: 0; transform: translate(-50%, -60px); } }
  @keyframes bstPulse { 50% { filter: brightness(1.35); } }
  @keyframes bstGrow { from { max-height: 0; opacity: 0; transform: translateY(18px); } to { max-height: 460px; opacity: 1; transform: none; } }

  /* --- model routing --- */
  .mr .slide-head h2 { --lg: #e3b341; }
  /* the run card starts centred, then glides left when the results arrive */
  .mr-hero { position: absolute; left: 110px; top: 350px; width: 1040px; height: 590px; transform: translateX(330px); transition: transform 1.1s cubic-bezier(.7,0,.2,1); }
  .mr.side .mr-hero { transform: none; }
  .mr-run { position: absolute; left: 0; top: 0; width: 1040px; height: 420px; border-radius: 18px; background: #0d1117f0; border: 1px solid #3d444d; overflow: hidden; opacity: 0;
    box-shadow: 0 30px 80px -30px #000, 0 0 70px -30px #ab7df8; }
  .active .mr-run { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .mr-bar { display: flex; align-items: center; gap: 10px; height: 54px; padding: 0 16px 0 20px; background: #151b23; border-bottom: 1px solid #3d444d; font: 500 19px/1 var(--mono); color: #d1d7e0; }
  .mr-bar > i { width: 14px; height: 14px; border-radius: 50%; }
  .mr-wf { margin-left: 12px; }
  .mr-wf small { margin-left: 12px; font-size: 16px; color: #656c76; }
  .mr-gap { flex: 1; }
  .mr-model { font: 600 19px/1 var(--mono); padding: 8px 14px; border-radius: 8px; background: #0d1117; border: 1px solid #ab7df8; box-shadow: 0 0 30px -6px #ab7df8; color: #9198a1; }
  .mr-model b { font-weight: 600; color: #d2a8ff; text-shadow: 0 0 12px #ab7df8; }
  /* run-card transitions run at the same slower pace as the router animation (SLOW in the slide) */
  .mr-text { position: absolute; left: 36px; top: 84px; width: 572px; font: 600 36px/1.3 var(--sans); color: #e6edf3; text-wrap: balance; transition: opacity .44s; }
  .mr-hide { color: transparent; }
  .mr-w { border-radius: 6px; transition: color .53s, background .53s, box-shadow .53s; }
  .mr-w.k, .mr-w.s, .mr-w.d { --c: #e3b341; }
  .mr-w.on { color: #fff; background: color-mix(in srgb, var(--c) 24%, transparent); box-shadow: inset 0 -3px 0 var(--c), 0 0 24px -8px var(--c); }
  .mr-beam { position: absolute; left: 30px; top: 70px; width: 3px; height: 190px; border-radius: 2px; background: #e2c5ff; box-shadow: 0 0 16px 4px #ab7df8; opacity: 0; pointer-events: none; transition: opacity .27s; }
  .mr-beam::before { content: ""; position: absolute; right: 3px; top: 0; width: 150px; height: 100%; background: linear-gradient(90deg, transparent, #ab7df838); }
  .mr-ghost { position: absolute; z-index: 3; font: 600 36px/1.3 var(--sans); color: var(--c); text-shadow: 0 0 18px var(--c); white-space: nowrap; pointer-events: none; transform-origin: 0 0;
    transition: transform .89s cubic-bezier(.2,.9,.2,1), opacity .53s ease .44s; }
  .mr-chips { position: absolute; left: 36px; top: 300px; display: flex; gap: 12px; transition: opacity .44s; }
  .mr-chip { display: flex; align-items: baseline; gap: 8px; padding: 9px 15px; border-radius: 99px; border: 2px solid var(--c); background: color-mix(in srgb, var(--c) 14%, #0d1117);
    opacity: 0; transform: scale(.6); transition: opacity .53s, transform .89s cubic-bezier(.3,1.6,.4,1); }
  .mr-chip.on { opacity: 1; transform: none; box-shadow: 0 0 24px -8px var(--c); }
  .mr-chip i { font: 600 12px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: var(--c); font-style: normal; }
  .mr-chip b { font: 700 22px/1 var(--sans); color: #f0f6fc; }
  .mr-out { opacity: 0 !important; }
  .mr-gauge { position: absolute; right: 26px; top: 76px; width: 380px; height: 270px; }
  .mr-track { fill: none; stroke: #ffffff12; stroke-width: 26; }
  .mr-z { fill: none; stroke-width: 26; opacity: .38; transition: opacity .71s, filter .71s; }
  .mr-z.on { opacity: 1; filter: drop-shadow(0 0 10px currentColor); }
  .mr-zl { font: 600 18px var(--sans); text-anchor: middle; opacity: .45; transition: opacity .71s; }
  .mr-zl.on { opacity: 1; }
  .mr-needle path { fill: #f0f6fc; filter: drop-shadow(0 0 6px #ffffff88); }
  .mr-needle circle { fill: #0d1117; stroke: #f0f6fc; stroke-width: 3; }
  .mr-read { font: 700 22px var(--mono); letter-spacing: .12em; text-anchor: middle; fill: #9198a1; }
  .mr-read2 { font: 500 15px var(--mono); text-anchor: middle; fill: #9198a1; }
  .mr-why { position: absolute; right: 26px; top: 358px; width: 380px; text-align: center; font: 500 21px/1.2 var(--sans); color: #d1d7e0; opacity: 0; transform: translateY(8px); transition: opacity .62s, transform .62s; }
  .mr-why.on { opacity: 1; transform: none; }
  /* split-flap board: every tile rattles through letters, then lands on the pick */
  .mr-flap { position: absolute; left: 0; top: 464px; display: flex; align-items: flex-end; gap: 24px; opacity: 0; }
  .active .mr-flap { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .5s; }
  .mr-arrow { font: 700 46px/64px var(--mono); color: #656c76; }
  .mr-field i { display: block; margin: 0 0 10px 2px; font: 700 18px/1 var(--mono); letter-spacing: .16em; text-transform: uppercase; color: #e6edf3; font-style: normal; }
  .mr-tiles { display: flex; gap: 4px; }
  .mr-t { position: relative; width: 44px; height: 64px; border-radius: 7px; background: linear-gradient(#262c36 0 50%, #151a21 50% 100%); box-shadow: inset 0 1px 0 #ffffff1a, 0 10px 20px -10px #000;
    font: 700 40px/64px var(--mono); text-align: center; color: #f0f6fc; white-space: pre; transition: opacity .4s; }
  .mr-t::after { content: ""; position: absolute; left: 0; right: 0; top: 31px; height: 2px; background: #05070a; }
  .mr-t.old { opacity: .25; }
  .mr-t.set { color: var(--c); text-shadow: 0 0 16px var(--c); animation: mr-thunk .44s cubic-bezier(.3,1.6,.4,1); }
  @keyframes mr-thunk { from { transform: scaleY(.3); } }
  .mr-proof, .mr-rep { position: absolute; left: 1210px; width: 600px; border-radius: 18px; background: #161b22e8; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000;
    opacity: 0; transform: translateY(40px); transition: opacity .6s, transform .9s cubic-bezier(.2,.9,.2,1); }
  .mr-proof.on, .mr-rep.on { opacity: 1; transform: none; }
  .mr-proof { top: 276px; padding: 24px 28px 22px; }
  .mr-pf-h { display: flex; align-items: center; gap: 14px; font: 700 26px/1 var(--sans); color: #f0f6fc; }
  .mr-pf-h em { font: 600 13px/1 var(--mono); font-style: normal; letter-spacing: .16em; text-transform: uppercase; color: #e3b341; border: 1px solid #e3b34188; border-radius: 99px; padding: 6px 10px; }
  .mr-big { display: flex; align-items: center; gap: 22px; margin: 16px 0 8px; }
  .mr-big b { min-width: 280px; font: 700 96px/1 var(--mono); letter-spacing: -.05em; color: #e3b341; text-shadow: 0 0 40px #e3b34155; font-variant-numeric: tabular-nums; }
  .mr-big span { font: 600 26px/1.2 var(--sans); color: #f0f6fc; }
  .mr-big small { display: block; margin-top: 8px; font: 500 18px/1 var(--mono); color: #9198a1; }
  .mr-strip { display: block; width: 544px; height: 150px; overflow: visible; }
  .mr-strip rect { transform: scaleY(0); transform-box: fill-box; transform-origin: 50% 100%; transition: transform .5s cubic-bezier(.2,.9,.2,1) calc(var(--i) * 45ms + 300ms); }
  .mr-proof.on .mr-strip rect { transform: none; }
  .mr-strip .pre { fill: #656c76; } .mr-strip .post { fill: #e3b341; filter: drop-shadow(0 0 6px #e3b34166); }
  .mr-strip line { stroke: #ffffff40; stroke-width: 1.5; stroke-dasharray: 4 6; }
  .mr-strip line.mk { stroke: #d2a8ff; stroke-width: 2; stroke-dasharray: 6 5; }
  .mr-strip text { font: 600 14px var(--mono); fill: #9198a1; }
  .mr-strip text.mk { fill: #d2a8ff; }
  .mr-held { display: flex; gap: 26px; margin-top: 12px; font: 500 18px/1.2 var(--sans); color: #d1d7e0; }
  .mr-held i { margin-right: 8px; font-style: normal; font-weight: 800; color: #e3b341; }
  .mr-held b { margin-left: 6px; font: 600 17px var(--mono); color: #f0f6fc; white-space: nowrap; }
  /* a week of runs, one square each, filled in like a sequencer */
  .mr-rep { top: 670px; padding: 22px 28px 20px; }
  .mr-rh { margin-bottom: 20px; font: 700 26px/1 var(--sans); color: #f0f6fc; }
  .mr-week { display: grid; grid-template-columns: 22px repeat(24, 17px); gap: 4px; }
  .mr-week i { font: 700 16px/17px var(--mono); color: #e6edf3; font-style: normal; }
  .mr-week b { height: 17px; border-radius: 4px; background: #ffffff10; transition: background .35s, box-shadow .35s; }
  .mr-week b.t0 { background: #8957e5; box-shadow: 0 0 10px -3px #8957e5; }
  .mr-week b.t1 { background: #bc8cff; box-shadow: 0 0 10px -3px #bc8cff; }
  .mr-week b.t2 { background: #e2c5ff; box-shadow: 0 0 10px -3px #e2c5ff; }
  .mr-week b.hot { animation: mr-pop .4s cubic-bezier(.3,1.6,.4,1); }
  @keyframes mr-pop { from { transform: scale(.2); } }
  .mr-rf { display: flex; align-items: center; gap: 18px; margin-top: 18px; font: 600 16px/1 var(--mono); color: #d1d7e0; }
  .mr-rf > span { display: flex; align-items: center; gap: 8px; }
  .mr-rf > span::before { content: ""; width: 14px; height: 14px; border-radius: 3px; background: var(--c); }
  .mr-rf em { margin-left: auto; font-style: normal; color: #d1d7e0; }
  .mr-rf em b { font-size: 18px; color: #f0f6fc; font-variant-numeric: tabular-nums; }
  .mr-cv { position: absolute; left: 0; top: 0; width: 1920px; height: 1080px; pointer-events: none; }

  /* --- adaptive routing --- */
  /* no kicker here, so the heading sits where the kicker-led headings of the band put theirs */
  .ar .slide-head { top: 104px; }
  .ar .slide-head h2 { --lg: #e3b341; }
  .ar-board { position: absolute; inset: 0; pointer-events: none; transition: opacity .45s; }
  .ar-board.out { opacity: 0; }
  /* a jump to another beat lands at once, without replaying every transition */
  .ar-board.snap .ar-in * { transition: none !important; animation: none !important; }
  .ar-in { position: absolute; inset: 0; }
  .active .ar-in { animation: ar-rise .9s cubic-bezier(.2,.9,.2,1) both .35s; }
  @keyframes ar-rise { from { opacity: 0; transform: translateY(28px); } }
  .ar-cap { position: absolute; left: 110px; right: 110px; top: 258px; font: 600 34px/46px var(--sans); color: #f0f6fc; white-space: nowrap; }
  .ar-cap.in { animation: ar-cap .8s cubic-bezier(.2,.9,.2,1) both; }
  @keyframes ar-cap { from { opacity: 0; transform: translateY(10px); } }
  /* the router hands the workflow its top three picks: a small box on the left with one numbered wire to each pick's card */
  .ar-router { position: absolute; width: 112px; height: 92px; box-sizing: border-box; display: grid; place-items: center; border: 2px solid #ab7df8; border-radius: 18px;
    background: color-mix(in srgb, #ab7df8 16%, #0d1117); box-shadow: 0 0 40px -18px #ab7df8; font: 700 24px/1 var(--sans); color: #f0f6fc; transition: border-color .3s, box-shadow .3s; }
  .ar-router.go { border-color: #e2c5ff; box-shadow: 0 0 44px -10px #ab7df8; }
  .ar-wires { position: absolute; left: 0; top: 0; width: 1920px; height: 1080px; overflow: visible; }
  .ar-wire { fill: none; stroke: #ab7df8; stroke-width: 3; stroke-linecap: round; stroke-dasharray: 1; stroke-dashoffset: 0;
    transition: stroke-dashoffset 1.2s cubic-bezier(.5,0,.2,1), stroke .3s, stroke-width .3s; }
  .ar-wire.pre { stroke-dashoffset: 1; }
  .ar-wire.go { stroke: #e2c5ff; stroke-width: 5; }
  /* the rest of the router's ranking, below its top three: faded names in a dashed outline that never get a run. The outline is
     an SVG rect in the wire layer, whose dashes stay even around the corners where a dashed CSS border breaks up */
  .ar-ghost { position: absolute; width: 440px; height: 64px; box-sizing: border-box; display: flex; align-items: center; gap: 24px; padding-left: 34px;
    font: 600 22px/1 var(--sans); color: #b1bac4; }
  .ar-ghost-box { fill: none; stroke: #8b949e; stroke-width: 2; stroke-dasharray: .55 .45; }
  .ar-ghost-wire { fill: none; stroke: #ab7df8; stroke-width: 2; stroke-linecap: round; stroke-dasharray: 3 9; opacity: .8; }
  /* one card per pick, flown out of the router in its order: name, effort and price, then its learned success rate on this workflow */
  .ar-card { position: absolute; width: 440px; height: 100px; box-sizing: border-box; padding: 14px 14px 0 34px; border: 2px solid #3d444d; border-radius: 16px; background: #161b22;
    transition: transform 1.2s cubic-bezier(.5,0,.2,1), opacity .6s, border-color .5s, box-shadow .6s; }
  .ar-card.pre { opacity: 0; transform: translate(var(--dx), var(--dy)) scale(.25); }
  .ar-card.current { border-color: #e3b341; box-shadow: 0 0 44px -14px #e3b341; }
  .ar-card.go { border-color: #f0f6fc; }
  /* the pick's rank sits where its wire meets the card */
  .ar-rank { position: absolute; left: -17px; top: 33px; width: 32px; height: 32px; box-sizing: border-box; display: grid; place-items: center; border: 2px solid #ab7df8; border-radius: 50%;
    background: #0d1117; font: 700 17px/1 var(--mono); font-style: normal; color: #f0f6fc; }
  .ar-card > b { font: 700 30px/36px var(--sans); color: #f0f6fc; }
  .ar-card > small { margin-left: 12px; font: 700 18px/36px var(--mono); letter-spacing: .08em; text-transform: uppercase; color: #e6edf3; }
  .ar-card > em { margin-left: 12px; font: 700 22px/36px var(--mono); font-style: normal; letter-spacing: .06em; color: #e3b341; }
  .ar-meter { position: absolute; left: 34px; top: 64px; width: 190px; height: 14px; border-radius: 7px; background: #ffffff24; overflow: hidden; }
  .ar-meter i { position: absolute; inset: 0; background: #4493f8; transform-origin: 0 50%; transform: scaleX(0); transition: transform .8s cubic-bezier(.3,.9,.3,1); }
  .ar-card.unknown .ar-meter { background: none; box-shadow: inset 0 0 0 2px #ffffff4d; }
  .ar-pct { position: absolute; left: 240px; top: 54px; font: 700 24px/32px var(--mono); color: #f0f6fc; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .ar-pct small { margin-left: 8px; font: 600 16px/32px var(--mono); letter-spacing: .08em; text-transform: uppercase; color: #e6edf3; }
  .ar-card.unknown .ar-pct b { font-size: 18px; letter-spacing: .08em; text-transform: uppercase; }
  .ar-card.unknown .ar-pct small { display: none; }
  /* role pills slide between the cards when the model in use or the one being tried changes; solid outlines, since dashed ones break up on the rounded ends */
  .ar-pill { position: absolute; right: 1164px; top: 0; padding: 9px 12px; border: 2px solid #e3b341; border-radius: 99px; font: 700 16px/1 var(--mono); letter-spacing: .08em; text-transform: uppercase;
    transition: transform 1s cubic-bezier(.6,0,.2,1), opacity .4s; }
  .ar-pill.use { background: #e3b341; color: #0d1117; }
  .ar-pill.try { background: #0d1117; color: #e3b341; }
  .ar-pill.off { opacity: 0; }
  /* one column per run, in the lane of the model that served it: running, judged, then passed (blue, check) or failed (orange, cross) */
  .ar-lane { position: absolute; height: 76px; border: 1px solid #ffffff1f; border-radius: 16px; background: #ffffff08; transition: opacity .6s .3s; }
  .ar-lane.pre { opacity: 0; }
  .ar-tile { position: absolute; width: 54px; height: 54px; box-sizing: border-box; display: grid; place-items: center; border: 2px dashed #e6edf3; border-radius: 12px; background: #0d1117;
    opacity: 0; transform: scale(.6); transition: opacity .4s, transform .5s cubic-bezier(.3,1.5,.4,1), background .35s, border-color .35s; }
  .ar-tile svg { grid-area: 1 / 1; width: 36px; height: 36px; fill: none; stroke: #fff; stroke-linecap: round; stroke-linejoin: round; opacity: 0; transform: scale(.5);
    transition: opacity .3s, transform .45s cubic-bezier(.3,1.5,.4,1); }
  .ar-tile .j { width: 40px; height: 40px; stroke-width: 1.6; }
  .ar-tile .j .pan { fill: #fff; stroke: none; }
  .ar-tile .v, .ar-tile .x { stroke-width: 3.2; }
  .ar-tile.run { opacity: 1; transform: none; }
  .ar-tile.judge { opacity: 1; transform: scale(1.12); border-style: solid; border-color: #f0f6fc; box-shadow: 0 0 0 6px #f0f6fc1f, 0 0 34px -6px #f0f6fc; }
  .ar-tile.judge .j { opacity: 1; transform: none; }
  .ar-tile.ok, .ar-tile.bad { opacity: 1; transform: none; border-style: solid; }
  .ar-tile.ok { border-color: #4493f8; background: #4493f8; box-shadow: 0 10px 26px -12px #4493f8; }
  .ar-tile.bad { border-color: #db6d28; background: #db6d28; box-shadow: 0 10px 26px -12px #db6d28; }
  .ar-tile.ok .v, .ar-tile.bad .x { opacity: 1; transform: none; }
  /* each judged result travels back to its model's card */
  .ar-fly { position: absolute; left: 0; top: 0; width: 22px; height: 22px; margin: -11px 0 0 -11px; border-radius: 50%; opacity: 0; }
  .ar-fly.ok { opacity: 1; background: #79c0ff; box-shadow: 0 0 16px 3px #4493f8; }
  .ar-fly.bad { opacity: 1; background: #ffa657; box-shadow: 0 0 16px 3px #db6d28; }
  /* the running total cost against keeping the router's first pick for every run; it appears once the picks are in */
  .ar-chart { position: absolute; left: 0; top: 0; width: 1920px; height: 1080px; overflow: visible; transition: opacity .8s; }
  .ar-chart.pre { opacity: 0; }
  .ar-axis { fill: none; stroke: #c9d1d9; stroke-width: 2; }
  .ar-tick { font: 600 18px var(--mono); fill: #e6edf3; text-anchor: end; dominant-baseline: middle; }
  .ar-ytitle { font: 700 18px var(--mono); letter-spacing: .1em; fill: #f0f6fc; }
  .ar-runs { font: 600 16px var(--mono); letter-spacing: .14em; fill: #c9d1d9; text-anchor: end; }
  /* time runs left to right over the lanes: one column per run of this workflow */
  .ar-time path { fill: none; stroke: #c9d1d9; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
  .ar-time text { font: 600 16px var(--mono); letter-spacing: .14em; fill: #e6edf3; dominant-baseline: middle; }
  .ar-ls, .ar-key .s { fill: none; stroke: #f0f6fc; stroke-width: 3; stroke-dasharray: 10 9; stroke-linecap: round; }
  .ar-la, .ar-key .a { fill: none; stroke: #e3b341; stroke-width: 5; stroke-linejoin: round; stroke-linecap: round; }
  /* the key sits in the plot's top-left corner, which both lines stay clear of */
  .ar-key text { font: 600 22px var(--sans); fill: #f0f6fc; dominant-baseline: middle; }
  .ar-ends { opacity: 0; }
  .ar-ends.on { opacity: 1; }
  .ar-ends .a { fill: #e3b341; }
  .ar-ends .s { fill: #f0f6fc; }
  /* a dark halo keeps each running total legible where it crosses the axis or the other line */
  .ar-ends text { font: 700 24px var(--mono); font-variant-numeric: tabular-nums; paint-order: stroke; stroke: #0d1117; stroke-width: 6px; stroke-linejoin: round; }
  .ar-delta { opacity: 0; transition: opacity .6s; }
  .ar-delta.on { opacity: 1; }
  .ar-delta path { fill: none; stroke: #e3b341; stroke-width: 3; stroke-linejoin: round; }
  .ar-delta text { font: 700 48px var(--mono); fill: #e3b341; dominant-baseline: central; }
  .ar-delta text.u { font: 700 18px var(--mono); letter-spacing: .14em; }
  /* reduced motion keeps the run-by-run story but drops the movement: picks and tiles fade in place, wires fade instead of drawing, pills jump */
  @media (prefers-reduced-motion: reduce) {
    .ar-tile, .ar-tile svg, .ar-card { transform: none !important; }
    .ar-wire { stroke-dasharray: none; transition: opacity .4s; }
    .ar-wire.pre { opacity: 0; }
    .ar-pill { transition: opacity .4s; }
    .ar-meter i { transition: none; }
  }

  /* --- A/B test the agent, guardrails can veto the winner (xp-): an illustrative A/B test, a traffic split into a quantile dotplot with a guardrail veto --- */
  .xp .slide-head h2 { font-size: 66px; white-space: nowrap; }
  /* pass/fail use blue vs orange plus a ✓/✗ glyph or ring, so they stay distinct for red-green colour blindness */
  .xp { --lg: #d2a8ff; --a: #4493f8; --b: #ab7df8; --yes: #79c0ff; --no: #ffa657; }
  .xp-code, .xp-ch, .xp-gr, .xp-key { opacity: 0; }
  .active .xp-code { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .active .xp-ch { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .45s; }
  .active .xp-gr { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .6s; }
  .active .xp-key { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .75s; }
  .xp.inst .xp-code, .xp.inst .xp-ch, .xp.inst .xp-gr, .xp.inst .xp-key { animation: none; opacity: 1; }
  /* the workflow frontmatter: the lines each step acts on light up */
  .xp-code { --c: #d2a8ff; position: absolute; left: 110px; top: 262px; width: 590px; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; }
  .xp-file { padding: 12px 22px; border-bottom: 1px solid #3d444d; font: 600 16px/1 var(--mono); color: #9198a1; letter-spacing: .04em; }
  .xp-code pre { margin: 0; padding: 10px 0 12px; font: 500 18px/25px var(--mono); color: #e6edf3; }
  .xp-code pre > span { display: block; padding: 0 22px; border-left: 4px solid transparent; transition: background .5s, border-color .5s; }
  .xp-code pre > span.on { background: color-mix(in srgb, var(--c) 18%, transparent); border-left-color: var(--c); }
  .xp-k { color: #d2a8ff; } .xp-s { color: #a5d6ff; } .xp-n { color: #79c0ff; }
  /* the analysis: a quantile dotplot per variant, one dot per graded run */
  .xp-ch { position: absolute; left: 740px; top: 262px; width: 1070px; height: 464px; border-radius: 16px; background: #161b22e8; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; }
  .xp-an-h { display: flex; align-items: center; gap: 14px; height: 60px; padding: 0 26px; font: 500 19px/1 var(--mono); color: #d1d7e0; }
  .xp-an-h > span:first-child::before { content: "$ "; color: #9198a1; }
  .xp-pill { margin-left: auto; padding: 7px 12px; border-radius: 99px; border: 1px solid #3d444d; color: #9198a1; font: 700 15px/1 var(--mono); letter-spacing: .1em; font-variant-numeric: tabular-nums; }
  .xp-pill.ready { border-color: var(--yes); color: var(--yes); box-shadow: 0 0 20px -6px var(--yes); }
  .xp-lab { position: absolute; left: 26px; width: 150px; font: 700 24px/1.2 var(--sans); color: #f0f6fc; }
  .xp-lab b { display: block; }
  .xp-lab::before { content: attr(data-v); display: inline-grid; place-items: center; width: 26px; height: 26px; margin-bottom: 8px; border-radius: 6px; background: var(--c); font: 700 16px/1 var(--mono); color: #0d1117; }
  .xp-lab small { display: block; font: 500 15px/1.3 var(--mono); color: #9198a1; }
  .xp-dot { position: absolute; width: 30px; height: 30px; box-sizing: border-box; border-radius: 50%; background: var(--c); opacity: 0; transform: scale(.2); transition: opacity .25s, transform .35s cubic-bezier(.3,1.6,.4,1), box-shadow .4s; }
  .xp-dot.in { opacity: 1; transform: none; }
  .xp.inst .xp-dot { transition: none; }
  /* ✗ ring: a cheap run whose tools failed; shown only once the guardrail votes */
  .xp[data-step="3"] .xp-ch .xp-dot.bad { box-shadow: 0 0 0 3px #161b22, 0 0 0 6px var(--no); }
  .xp[data-step="3"] .xp-ch .xp-dot.bad::after { content: "✗"; position: absolute; inset: 0; display: grid; place-items: center; font: 800 17px/1 var(--mono); color: #0d1117; }
  /* the A/B split: one source of runs, a branch per variant, a token travels the branch as each run is assigned */
  .xp-split { position: absolute; left: 0; top: 0; pointer-events: none; }
  .xp-split path { fill: none; stroke-width: 4; stroke-linecap: round; opacity: .75; }
  .xp-split path.xp-ah { stroke: none; opacity: .9; }
  .xp-src { position: absolute; left: 26px; top: 221px; width: 108px; height: 36px; box-sizing: border-box; display: grid; place-items: center; grid-auto-flow: column; gap: 6px; border-radius: 18px; border: 2px solid #656c76; background: #0d1117; font: 500 15px/1 var(--mono); color: #9198a1; }
  .xp-src b { font: 700 18px/1 var(--mono); color: #f0f6fc; font-variant-numeric: tabular-nums; }
  .xp-share { position: absolute; left: 330px; font: 700 15px/1 var(--mono); color: var(--c); letter-spacing: .04em; }
  .xp-tok { position: absolute; left: 0; top: 0; width: 16px; height: 16px; border-radius: 50%; background: var(--c); box-shadow: 0 0 12px var(--c); offset-anchor: center; offset-rotate: 0deg; opacity: 0; pointer-events: none; }
  .xp-mu { position: absolute; width: 0; height: 140px; border-left: 3px dashed var(--c); opacity: 0; transition: left .35s ease-out, opacity .3s; z-index: 1; }
  .xp-mu.on { opacity: .9; }
  .xp-lab .xp-mean { margin-top: 6px; color: #d1d7e0; }
  .xp-mean em { font: 700 19px/1 var(--mono); font-style: normal; color: var(--c); font-variant-numeric: tabular-nums; }
  .xp-d, .xp-dl { position: absolute; opacity: 0; transition: opacity .4s .2s; }
  .xp-d { top: 237px; height: 0; border-top: 3px solid #f0f6fc; }
  .xp-d::before { content: ""; position: absolute; left: -2px; top: -9px; border: 7.5px solid transparent; border-right: 12px solid #f0f6fc; border-left: 0; }
  .xp-dl { top: 214px; font: 500 19px/1.2 var(--mono); color: #d1d7e0; white-space: nowrap; }
  .xp-dl b { font: 800 24px/1.1 var(--mono); color: #f0f6fc; }
  .xp[data-step="2"] .xp-d, .xp[data-step="2"] .xp-dl, .xp[data-step="3"] .xp-d, .xp[data-step="3"] .xp-dl { opacity: 1; }
  .xp-ax { position: absolute; left: 0; top: 406px; width: 100%; height: 0; }
  .xp-ax span { position: absolute; top: 0; transform: translateX(-50%); font: 500 15px/1 var(--mono); color: #9198a1; }
  .xp-ax span::before { content: ""; position: absolute; left: 50%; top: -10px; height: 6px; border-left: 1px solid #656c76; }
  .xp-ax::before { content: ""; position: absolute; left: 345px; right: 26px; top: -7px; border-top: 1px solid #656c76; }
  .xp-axl { position: absolute; left: 360px; top: 432px; font: 500 16px/1 var(--mono); color: #9198a1; }
  .xp-axl b { color: #d1d7e0; font-weight: 600; }
  /* the guardrails: mandatory checks that can overrule the primary metric */
  .xp-gr { position: absolute; left: 740px; top: 748px; width: 1070px; height: 196px; box-sizing: border-box; padding: 0 26px; border-radius: 16px; background: #161b22e8; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; }
  .xp-gh, .xp-gl { display: grid; grid-template-columns: 340px 150px 150px; align-items: center; }
  .xp-gh { height: 52px; font: 600 15px/1 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: #9198a1; }
  .xp-gh > span[data-v] { color: var(--c); }
  .xp-gl { height: 66px; border-top: 1px solid #3d444d; font: 500 17px/1.2 var(--mono); color: #9198a1; }
  .xp-gl b { display: block; font: 600 19px/1.2 var(--mono); color: #f0f6fc; }
  .xp-gv { font: 700 24px/1 var(--mono); color: #f0f6fc; font-variant-numeric: tabular-nums; opacity: 0; transition: opacity .4s; }
  .xp-gv em { margin-left: 10px; font-style: normal; font-weight: 800; }
  .xp-gv em.ok { color: var(--yes); }
  .xp-gv em.ko { display: inline-grid; place-items: center; width: 30px; height: 30px; border-radius: 50%; box-shadow: inset 0 0 0 3px var(--no); color: var(--no); font-size: 18px; }
  .xp[data-step="3"] .xp-gv { opacity: 1; }
  .xp-gv.fail { color: var(--no); }
  .xp-dec { position: absolute; right: 26px; top: 26px; bottom: 26px; width: 330px; display: flex; flex-direction: column; justify-content: center; align-items: center; gap: 8px; border-radius: 14px; border: 3px solid #3d444d; background: #161b22; }
  .xp-dec > b { font: 800 40px/1 var(--mono); letter-spacing: .08em; color: #9198a1; }
  .xp-dec > b:empty { display: none; }
  .xp-dec > small { font: 600 16px/1 var(--mono); color: #9198a1; letter-spacing: .04em; }
  .xp-pro { display: none; font: 800 44px/1 var(--mono); letter-spacing: .08em; color: var(--yes); }
  .xp[data-step="2"] .xp-dec { border-style: dashed; border-color: var(--yes); }
  .xp[data-step="2"] .xp-pro, .xp[data-step="3"] .xp-pro { display: block; }
  .xp[data-step="3"] .xp-pro { font-size: 24px; color: #9198a1; text-decoration: line-through 3px #f0f6fc; }
  .xp[data-step="3"] .xp-dec { border-color: var(--no); box-shadow: 0 0 40px -8px var(--no); }
  .xp[data-step="3"] .xp-dec > b { color: var(--no); font-size: 48px; animation: xp-stamp .5s cubic-bezier(.3,1.6,.4,1); }
  .xp.inst .xp-dec > b { animation: none; }
  @keyframes xp-stamp { from { transform: scale(1.8) rotate(-6deg); opacity: 0; } }
  /* legend under the frontmatter */
  .xp-key { position: absolute; left: 110px; top: 838px; width: 590px; display: grid; gap: 12px; font: 500 17px/1.2 var(--mono); color: #9198a1; }
  .xp-key > span { display: flex; align-items: center; gap: 14px; }
  .xp-key .xp-dot { position: static; flex: none; width: 20px; height: 20px; opacity: 1; transform: none; }
  .xp-key .xp-dot.bad { box-shadow: 0 0 0 3px #0d1117, 0 0 0 6px var(--no); }
  .xp-kmu { flex: none; width: 20px; height: 22px; box-sizing: border-box; border-left: 3px dashed #d1d7e0; margin-left: 9px; margin-right: -9px; }
  .xp-ill { margin-top: 4px; font-weight: 700; letter-spacing: .12em; color: #d1d7e0; }
  @media (prefers-reduced-motion: reduce) { .xp-dot, .xp-mu, .xp-d, .xp-dl, .xp-gv, .xp-code pre > span { transition: none; } .xp-dec > b { animation: none !important; } }

  /* --- the grader catalog (gcat-): a recorded agent session graded by a unit chart of built-in graders --- */
  /* one accent (blue) on neutral greys; defaults carry a white ring as the non-colour cue */
  .gcat { --lg: #79c0ff; --r: #79c0ff; --n: #9198a1; }
  .gcat .slide-head { top: 60px; }
  .gcat .slide-head h2 { font-size: 78px; }
  .gcat-say { position: absolute; left: 110px; top: 196px; width: 1700px; margin: 0; font: 500 28px/1.3 var(--sans); color: #d1d7e0; }
  .gcat-say b { color: #f0f6fc; }
  .gcat-chart { position: absolute; left: 110px; top: 290px; width: 1700px; height: 620px; }
  .gcat-strip { position: absolute; left: 0; top: 30px; width: 1700px; height: 56px; border-bottom: 2px solid #3d444d; }
  .gcat-strip i { position: absolute; bottom: 0; width: 7px; height: 26px; border-radius: 2px 2px 0 0; background: #656c76; transform-origin: bottom; animation: gcat-tick .5s calc(var(--i) * 6ms) both; }
  .gcat-strip i.k-request { height: 44px; background: #9198a1; }
  .gcat-strip i.k-tool { height: 34px; }
  .gcat-strip i.k-retry, .gcat-strip i.k-compaction { height: 50px; background: #d1d7e0; }
  .gcat-strip i.k-output { height: 56px; background: #f0f6fc; }
  @keyframes gcat-tick { from { transform: scaleY(0); } }
  .gcat-sl { position: absolute; left: 0; top: -30px; font: 600 18px/1 var(--mono); letter-spacing: .08em; text-transform: uppercase; color: #9198a1; }
  .gcat-u { position: absolute; left: 0; top: 0; width: 44px; height: 44px; padding: 0; border-radius: 7px; cursor: pointer;
    background: #21262d; border: 2px solid #3d444d;
    transition: transform .9s cubic-bezier(.2,.9,.2,1) calc(var(--d) * 9ms), background .45s, border-color .45s, opacity .45s, box-shadow .45s; }
  .gcat-u:hover { border-color: #f0f6fc; }
  .gcat-u:focus-visible, .gcat-x:focus-visible { outline: 3px solid #f0f6fc; outline-offset: 2px; }
  .gcat:not([data-step="0"]) .gcat-u { background: #1f6feb66; border-color: #4493f8; }
  .gcat[data-step="2"] .gcat-u { background: #79c0ff; border-color: #cae8ff; box-shadow: 0 0 18px 2px #79c0ff66; }
  .gcat[data-step="3"] .gcat-u:not(.def) { opacity: .22; }
  .gcat[data-step="3"] .gcat-u.def, .gcat[data-step="4"] .gcat-u.def { box-shadow: 0 0 0 3px #0d1117, 0 0 0 6px #f0f6fc; }
  .gcat-base { position: absolute; left: 0; width: 1700px; height: 2px; background: #3d444d; opacity: 0; transition: opacity .5s .5s; }
  .gcat-lab { position: absolute; display: grid; grid-template-columns: auto 1fr; column-gap: 10px; align-items: baseline; opacity: 0; transform: translateY(10px);
    transition: opacity .5s calc(.55s + var(--i) * .08s), transform .5s calc(.55s + var(--i) * .08s); }
  .gcat-lab b { font: 700 36px/1 var(--sans); color: #f0f6fc; }
  .gcat-lab span { font: 600 17px/1.15 var(--sans); white-space: nowrap; color: #f0f6fc; }
  .gcat-lab small { grid-column: 1 / -1; margin-top: 6px; font: 500 15px/1.3 var(--mono); color: #9198a1; }
  .gcat:not([data-step="0"]) .gcat-base, .gcat:not([data-step="0"]) .gcat-lab { opacity: 1; transform: none; }
  .gcat[data-step="3"] .gcat-lab b { color: #9198a1; }
  .gcat-call { position: absolute; box-sizing: border-box; padding: 16px 22px; border-radius: 12px; background: #0d1117; border: 2px solid var(--r); opacity: 0; transform: translateY(8px); transition: opacity .45s .3s, transform .45s .3s; pointer-events: none; }
  .gcat-call b { display: block; font: 700 44px/1.05 var(--sans); color: var(--r); }
  .gcat-call span { display: block; margin-top: 6px; font: 500 21px/1.3 var(--sans); color: #d1d7e0; }
  .gcat-call.def { border-color: #f0f6fc; }
  .gcat-call.def b { font-size: 32px; color: #f0f6fc; }
  .gcat[data-step="2"] .gcat-call.peak, .gcat[data-step="3"] .gcat-call.def { opacity: 1; transform: none; }
  @media (prefers-reduced-motion: reduce) { .gcat-u, .gcat-lab, .gcat-base, .gcat-call { transition: none; } .gcat-strip i { animation: none; } }
  .gcat-foot { position: absolute; left: 110px; right: 110px; bottom: 96px; margin: 0; font: 500 18px/1.3 var(--mono); color: #9198a1; }
  .gcat-foot b, .gcat-foot code { color: #f0f6fc; font-weight: 600; }
  .gcat-d { position: absolute; z-index: 5; left: 160px; top: 250px; width: 1600px; max-height: 700px; box-sizing: border-box; padding: 34px 44px; border-radius: 22px; background: #0d1117; border: 2px solid var(--r);
    box-shadow: 0 40px 120px -30px #000; display: none; overflow: hidden; }
  .gcat-d.on { display: block; animation: gcat-pop .35s cubic-bezier(.2,.9,.2,1); }
  @keyframes gcat-pop { from { transform: translateY(18px) scale(.985); } }
  .gcat-d header { display: flex; align-items: baseline; gap: 20px; flex-wrap: wrap; }
  .gcat-d h3 { margin: 0; font: 700 48px/1.05 var(--sans); color: #f0f6fc; }
  .gcat-d code { font: 500 22px/1 var(--mono); color: var(--r); }
  .gcat-x { margin-left: auto; font: 600 17px/1 var(--mono); color: #d1d7e0; background: #161b22; border: 1px solid #3d444d; border-radius: 99px; padding: 10px 16px; cursor: pointer; }
  .gcat-tags { display: flex; flex-wrap: wrap; gap: 10px; margin: 16px 0 18px; }
  .gcat-tags span { font: 600 16px/1 var(--mono); padding: 7px 11px; border-radius: 8px; border: 1px solid #3d444d; color: #d1d7e0; }
  .gcat-tags span.p { color: #0d1117; background: var(--r); border-color: var(--r); }
  .gcat-tags span.p.nat { color: #f0f6fc; background: transparent; border: 2px dashed var(--n); }
  .gcat-d dl { display: grid; grid-template-columns: 190px 1fr; gap: 14px 26px; margin: 0; }
  .gcat-d dt { font: 600 16px/1.5 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: #9198a1; }
  .gcat-d dd { margin: 0; font: 500 23px/1.32 var(--sans); color: #e6edf3; }
  .gcat-d dd code { font-size: 20px; color: #f0f6fc; }
  .gcat-d dd cite { display: block; font-style: italic; color: #f0f6fc; }
  .gcat-d dd small { display: block; margin-top: 4px; font: 500 18px/1.3 var(--mono); color: var(--r); }
  .gcat-d dd em { display: block; margin-top: 6px; font-style: normal; color: #d1d7e0; }
  .gcat-y { margin: 0; padding: 12px 18px; border-radius: 10px; background: #161b22; border: 1px solid #3d444d; font: 500 19px/1.35 var(--mono); color: #f0f6fc; white-space: pre; }

  /* --- delivered is not adopted (dna-): every retained delivery flowing to its adoption state; only a person's yes lit --- */
  /* one accent (blue) for the human yes; orange plus a cross for rejected; hatching for missing evidence */
  .dna { --lg: #79c0ff; }
  .dna .slide-head h2 { font-size: 84px; }
  .dna-svg { position: absolute; left: 110px; top: 250px; width: 1320px; height: 680px; overflow: visible; }
  .dna-svg text { font-family: var(--sans); fill: #d1d7e0; }
  .dna-src rect { fill: #9198a1; transition: fill .5s; }
  .dna-src text.n { font: 700 56px/1 var(--sans); fill: #f0f6fc; }
  .dna-src text.u, .dna-src text.x { font: 600 19px/1 var(--mono); letter-spacing: .1em; text-transform: uppercase; fill: #9198a1; }
  .dna-src text.x { font-size: 16px; letter-spacing: .02em; text-transform: none; }
  /* step 0: every ribbon grows in one neutral grey (delivered looks alike); each step colours and labels its group */
  .dna-r { transform-box: fill-box; transform-origin: left center; fill: #9198a1; fill-opacity: .22;
    animation: dna-grow 1.1s cubic-bezier(.2,.9,.2,1) both; animation-delay: var(--d, 0s); transition: fill .5s, fill-opacity .5s, opacity .5s; }
  @keyframes dna-grow { from { transform: scaleX(0); } to { transform: none; } }
  .dna-node, .dna-lab { opacity: 0; transition: opacity .5s .2s; }
  .dna-node { fill: #9198a1; }
  .dna .on.dna-node, .dna .on.dna-lab { opacity: 1; }
  .dna-r.on.k-sys { fill: #656c76; fill-opacity: .55; }
  .dna-r.on.k-wait { fill: url(#dna-hatch); fill-opacity: 1; }
  .dna-r.on.k-no { fill: #db6d28; fill-opacity: .6; }
  .dna-r.on.k-yes { fill: #79c0ff; fill-opacity: .95; }
  .dna-node.on.k-sys { fill: #9198a1; } .dna-node.on.k-wait { fill: #d1d7e0; } .dna-node.on.k-no { fill: #ffa657; } .dna-node.on.k-yes { fill: #cae8ff; }
  .dna-lab .n { font: 700 32px/1 var(--sans); fill: #f0f6fc; }
  .dna-lab .w { font: 600 21px/1 var(--sans); fill: #f0f6fc; }
  .dna-lab .t { font: 500 16px/1 var(--mono); fill: #9198a1; }
  .dna-lab .g { font: 700 20px/1 var(--mono); }
  .dna-lab.k-no .g, .dna-lab.k-no .n { fill: #ffa657; }
  .dna-lab.k-yes .g, .dna-lab.k-yes .n { fill: #79c0ff; }
  .dna-lab path { fill: none; stroke: #656c76; stroke-width: 1.5; }
  .dna[data-step="4"] .dna-r:not(.k-yes), .dna[data-step="4"] .dna-node:not(.k-yes), .dna[data-step="4"] .dna-lab:not(.k-yes) { opacity: .28; }
  .dna[data-step="4"] .dna-src rect.k-yes { fill: #79c0ff; }
  .dna[data-step="4"] .dna-r.k-yes { filter: drop-shadow(0 0 10px #79c0ffaa); }
  .dna-call { position: absolute; left: 1450px; top: 300px; width: 360px; box-sizing: border-box; padding: 26px 28px; border-radius: 16px; background: #0d1117; border: 2px solid #3d444d; transition: border-color .4s; }
  .dna-call b { display: block; font: 700 64px/1 var(--sans); color: #f0f6fc; }
  .dna-call b small { font-size: 34px; color: #9198a1; margin-left: 10px; }
  .dna-call p { margin: 14px 0 0; font: 500 24px/1.3 var(--sans); color: #d1d7e0; }
  .dna-call p.s { font: 500 18px/1.35 var(--mono); color: #9198a1; }
  .dna-call code { display: block; margin-top: 18px; padding: 10px 12px; border-radius: 8px; background: #161b22; border: 1px solid #3d444d; font: 500 15px/1.3 var(--mono); color: #f0f6fc; white-space: nowrap; }
  .dna-call.yes { border-color: #79c0ff; }
  .dna-call.yes b { color: #79c0ff; }
  .dna-call.no { border-color: #db6d28; }
  .dna-call.no b { color: #ffa657; }
  .dna-foot { position: absolute; left: 110px; right: 110px; bottom: 96px; margin: 0; font: 500 18px/1.3 var(--mono); color: #9198a1; }
  .dna-foot b, .dna-foot code { color: #f0f6fc; font-weight: 600; }
  @media (prefers-reduced-motion: reduce) { .dna-r { animation: none; } .dna-r, .dna-node, .dna-lab, .dna-src rect, .dna-call { transition: none; } }

  /* --- finale --- */
  .fin-bg { position: absolute; inset: 0; display: flex; flex-direction: column; justify-content: center; align-items: center; text-align: center; pointer-events: none; }
  .fin-bg h1 { margin: 0; font-size: 150px; line-height: 1.1; letter-spacing: -.01em; font-variation-settings: "wght" 700, "wdth" var(--wdth); white-space: nowrap;
    background: linear-gradient(100deg, #0fbf3e 0%, #5fed83 35%, #bfffd1 65%, #5fed83 100%); background-size: 200% 100%; -webkit-background-clip: text; background-clip: text; color: transparent;
    opacity: .5; animation: finShimmer 14s ease-in-out infinite alternate; }
  .fin-bg h1 + h1 { font-size: 72px; line-height: 1.2; margin-top: 36px; }
  @keyframes finShimmer { to { background-position: 100% 0; } }
  .fin-cap { position: absolute; left: 0; right: 0; bottom: 64px; text-align: center; font: 600 18px/1 var(--mono); letter-spacing: .3em; text-transform: uppercase; color: #9198a1; }
  .fin-cap b { color: #f0f6fc; font-weight: 700; }


  /* --- choose your own workflow (wizard cover) --- */
  .cyo { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; text-align: center; color: #f0f6fc; }
  .cyo-c { position: absolute; width: 150px; height: 150px; border: 0 solid #e3b341; opacity: 0; }
  .cyo-c.tl { left: 96px; top: 96px; border-width: 4px 0 0 4px; } .cyo-c.tr { right: 96px; top: 96px; border-width: 4px 4px 0 0; }
  .cyo-c.bl { left: 96px; bottom: 96px; border-width: 0 0 4px 4px; } .cyo-c.br { right: 96px; bottom: 96px; border-width: 0 4px 4px 0; }
  .cyo.go .cyo-c { animation: cyoCorner .7s cubic-bezier(.2,.9,.3,1.3) both; }
  .cyo.go .cyo-c.tr { animation-delay: .08s; } .cyo.go .cyo-c.br { animation-delay: .16s; } .cyo.go .cyo-c.bl { animation-delay: .24s; }
  @keyframes cyoCorner { from { opacity: 0; transform: scale(.4); } to { opacity: 1; transform: none; } }
  .cyo-book { width: 112px; height: 76px; perspective: 400px; position: relative; margin-bottom: 26px; }
  .cyo-book i { position: absolute; top: 0; width: 56px; height: 76px; border: 4px solid #e3b341; background: #161b22; }
  .cyo-book i:nth-child(1) { left: 0; border-radius: 10px 2px 2px 10px; } .cyo-book i:nth-child(2) { right: 0; border-radius: 2px 10px 10px 2px; }
  .cyo-book i:nth-child(3) { right: 0; border-radius: 2px 10px 10px 2px; transform-origin: 0 50%; background: #2b1d00; }
  .cyo.go .cyo-book i:nth-child(3) { animation: cyoFlip 2.4s ease-in-out .6s infinite; }
  @keyframes cyoFlip { 0%, 30% { transform: rotateY(0); } 70%, 100% { transform: rotateY(-180deg); } }
  .cyo-k { margin: 0; font: 600 26px/1 var(--mono); letter-spacing: .3em; text-transform: uppercase; color: #e3b341; }
  .cyo h1 { margin: 26px 0 0; font-size: 150px; line-height: 1; letter-spacing: -.02em; font-variation-settings: "wght" 800, "wdth" var(--wdth); }
  .cyo h1 .line { display: block; }
  .cyo h1 .line + .line { background: linear-gradient(100deg, #9e6a03 0%, #e3b341 35%, #f8e3a1 60%, #e3b341 100%); background-size: 200% 100%; -webkit-background-clip: text; background-clip: text; color: transparent; padding-bottom: .08em; }
  .cyo.go h1 .line + .line { animation: cyoShine 6s ease-in-out infinite alternate; }
  @keyframes cyoShine { to { background-position: 100% 0; } }
  .cyo-l { margin: 18px 0 0; font-size: 38px; line-height: 1.35; color: #d1d7e0; max-width: 1300px; }
  .cyo-trail { width: 1500px; height: 190px; margin-top: 18px; overflow: visible; }
  .cyo-trail path { fill: none; stroke: #e3b341; stroke-width: 4; stroke-linecap: round; stroke-dasharray: 1; stroke-dashoffset: 1; }
  .cyo.go .cyo-trail path { animation: cyoDraw 2.2s ease-out .4s forwards; }
  @keyframes cyoDraw { to { stroke-dashoffset: 0; } }
  .cyo-trail .n circle { fill: #0d1117; stroke: #e3b341; stroke-width: 4; }
  .cyo-trail .n text { font: 700 22px var(--mono); fill: #e3b341; text-anchor: middle; dominant-baseline: central; }
  .cyo-trail .n .lb { font: 600 18px var(--mono); letter-spacing: .14em; fill: #9198a1; text-transform: uppercase; }
  .cyo-trail .n { opacity: 0; transform-box: fill-box; transform-origin: center; }
  .cyo.go .cyo-trail .n { animation: cyoNode .5s cubic-bezier(.2,.9,.3,1.4) both; animation-delay: calc(.5s + var(--i) * .3s); }
  @keyframes cyoNode { from { opacity: 0; transform: scale(.3); } to { opacity: 1; transform: none; } }
  .cyo-trail .end circle { fill: #e3b341; }
  .cyo-trail .end text:not(.lb) { fill: #0d1117; }
  .cyo-trail .hero { fill: #f8e3a1; filter: drop-shadow(0 0 10px #e3b341); }
  .cyo-go { margin-top: 30px; display: inline-flex; align-items: center; gap: 18px; padding: 22px 44px; border: 0; border-radius: 16px; background: #e3b341; color: #0d1117; font: 700 40px/1 var(--display); font-variation-settings: "wdth" var(--wdth); cursor: pointer; box-shadow: 0 0 0 4px #0d1117, 0 0 0 8px #e3b341; }
  .cyo-go:hover, .cyo-go:focus-visible { background: #f8e3a1; outline: none; }
  .cyo-go kbd { font: 700 24px/1 var(--mono); padding: 6px 12px; border-radius: 8px; border: 2px solid #0d1117; }
  .cyo.go .cyo-go { animation: cyoPulse 2.4s ease-in-out 2.8s infinite; }
  @keyframes cyoPulse { 50% { box-shadow: 0 0 0 4px #0d1117, 0 0 0 8px #e3b341, 0 0 48px 12px rgba(227,179,65,.45); } }

  /* --- any engine --- */
  .ae { --lg: #d2a8ff; }
  .ae-ed { position: absolute; left: 110px; top: 330px; width: 760px; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; opacity: 0; }
  .active .ae-ed { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .ae-tab { display: flex; align-items: center; height: 50px; padding: 0 22px; background: #151b23; border-bottom: 1px solid #3d444d; font: 500 19px/1 var(--mono); color: #f0f6fc; }
  .ae-tab span { margin-left: auto; color: #656c76; font-size: 16px; letter-spacing: .1em; }
  .ae-code { padding: 14px 0 18px; font: 500 24px/36px var(--mono); }
  .ae-row { display: flex; white-space: pre; }
  .ae-row .no { width: 74px; padding-right: 26px; text-align: right; color: #656c76; flex: none; }
  .ae-row.hot { background: linear-gradient(90deg, color-mix(in srgb, var(--ec) 22%, transparent), transparent 80%); }
  .ae-val { color: var(--ec); text-shadow: 0 0 18px color-mix(in srgb, var(--ec) 33%, transparent); }
  .ae-caret { display: inline-block; width: 3px; height: 28px; margin-left: 2px; vertical-align: -5px; background: #f0f6fc; animation: ae-blink 1s steps(1) infinite; }
  @keyframes ae-blink { 50% { opacity: 0; } }
  .ae-arrow { position: absolute; left: 892px; top: 560px; width: 150px; text-align: center; font: 500 17px/1 var(--mono); color: #9198a1; opacity: 0; }
  .ae-arrow svg { display: block; width: 150px; height: 40px; margin-top: 12px; overflow: visible; }
  .ae-arrow path { fill: none; stroke: #9198a1; stroke-width: 3; stroke-dasharray: 10 8; animation: ae-flow 0.8s linear infinite; }
  @keyframes ae-flow { to { stroke-dashoffset: -18; } }
  .active .ae-arrow { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .7s; }
  .ae-provs { position: absolute; left: 1066px; top: 290px; width: 744px; display: flex; justify-content: space-between; opacity: 0; }
  .active .ae-provs { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .4s; }
  .ae-prov { display: flex; align-items: center; gap: 14px; width: 228px; height: 80px; padding: 14px 18px; border-radius: 16px; background: #161b22; border: 2px solid #3d444d; opacity: .5; transition: all .4s; }
  .ae-prov b { display: block; font: 700 25px/1 var(--sans); color: #f0f6fc; }
  .ae-prov span { display: block; white-space: nowrap; margin-top: 8px; font: 500 15px/1 var(--mono); color: #9198a1; }
  .ae-prov.on { opacity: 1; border-color: var(--c); box-shadow: 0 0 44px -6px color-mix(in srgb, var(--c) 33%, transparent), inset 0 0 30px -14px color-mix(in srgb, var(--c) 33%, transparent); }
  .ae-prov.on b { color: var(--c); }
  .ae-logo { display: grid; place-items: center; flex: none; }
  .ae-logo svg { width: 100%; height: 100%; }
  .ae-prov .ae-logo { width: 40px; height: 40px; color: #f0f6fc; }
  .ae-prov.on .ae-logo { color: var(--c); }
  .ae-mono .ae-logo { width: 54px; height: 54px; }
  .ae-pick b .ae-logo { width: 22px; height: 22px; }
  .ae-toks { position: absolute; left: 1066px; top: 290px; width: 744px; height: 640px; pointer-events: none; }
  .ae-tokn { display: block; margin-top: 8px; font: normal 600 15px/1 var(--mono); color: var(--ec); white-space: nowrap; }
  .ae-run { position: absolute; left: 1066px; top: 410px; width: 744px; height: 490px; opacity: 0; }
  .active .ae-run { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .5s; }
  .ae-ring { position: absolute; border-radius: 26px; border: 2px solid var(--c); background: color-mix(in srgb, var(--c) 7%, transparent); }
  .ae-ring > b { position: absolute; left: 22px; top: 14px; font: 600 17px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: var(--c); }
  .ae-ring > i { position: absolute; right: 22px; top: 12px; font: normal 600 15px/1 var(--mono); color: #c9d1d9; letter-spacing: .08em; }
  .ae-core { position: absolute; left: 50%; top: 50%; width: 320px; height: 150px; margin: -75px 0 0 -160px; border-radius: 22px; background: #0d1117; border: 3px solid var(--ec);
    box-shadow: 0 0 var(--gl, 60px) -6px var(--ec), inset 0 0 40px -18px var(--ec); display: grid; grid-template-columns: 88px 1fr; align-items: center; gap: 20px; padding: 0 28px;
    transition: border-color .4s, box-shadow .4s; }
  .ae-core.swap { animation: ae-swap .55s cubic-bezier(.3,1.5,.4,1); }
  @keyframes ae-swap { 0% { transform: rotateX(0); } 45% { transform: rotateX(90deg) scale(.92); } 100% { transform: none; } }
  .ae-facts { position: absolute; left: 0; right: 0; top: 350px; display: flex; justify-content: center; gap: 14px; }
  .ae-facts span { padding: 7px 16px; border-radius: 99px; border: 1.5px solid #3d444d; background: #161b22; color: #e6edf3; font: 600 17px/1 var(--mono); letter-spacing: .04em; }
  .ae-facts b { font-weight: 800; }
  .ae-mono { display: grid; place-items: center; width: 88px; height: 88px; border-radius: 22px; background: var(--ec); color: #0d1117; font: 800 50px/1 var(--display); transition: background .4s; }
  .ae-core small { display: block; font: 500 16px/1 var(--mono); color: #9198a1; letter-spacing: .12em; text-transform: uppercase; }
  .ae-core strong { display: block; margin-top: 8px; font: 700 40px/1 var(--display); color: #f0f6fc; }
  .ae-picks { position: absolute; left: 110px; top: 930px; display: flex; gap: 18px; opacity: 0; }
  .active .ae-picks { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .9s; }
  .ae-pick { display: flex; align-items: center; gap: 12px; height: 54px; padding: 0 24px 0 8px; border-radius: 99px; border: 2px solid #3d444d; background: #161b22;
    font: 600 22px/1 var(--mono); color: #9198a1; transition: all .4s; }
  .ae-pick b { display: grid; place-items: center; width: 38px; height: 38px; border-radius: 99px; background: #3d444d; color: #0d1117; font: 800 20px/1 var(--sans); transition: background .4s; }
  .ae-pick.on { color: #f0f6fc; border-color: var(--ec); box-shadow: 0 0 30px -6px var(--ec); }
  .ae-pick b { color: #9198a1; }
  .ae-pick.on b { background: var(--ec); color: #0d1117; }
  .ae-tag { position: absolute; left: 1000px; top: 944px; width: 880px; text-align: center; font: 600 30px/1 var(--sans); color: #f0f6fc; opacity: 0; }
  .ae-tag em { font-style: normal; color: var(--ec); }
  .active .ae-tag { animation: rise .8s cubic-bezier(.2,.9,.2,1) both 1.1s; }

  /* --- Bring your own key --- */
  .byok { --a: #d2a8ff; --lg: #d2a8ff; --cr: #79c0ff; --no: #ffa657; }
  .byok-tabs { position: absolute; left: 110px; top: 262px; width: 820px; display: flex; gap: 12px; }
  .byok-tab { flex: 1 1 0; min-width: 0; display: flex; align-items: center; gap: 10px; height: 74px; padding: 0 12px; border-radius: 14px; background: #161b22; border: 2px solid #3d444d; color: #9198a1; text-align: left; cursor: pointer; transition: border-color .3s, box-shadow .3s, color .3s; }
  .byok-tab i { display: grid; place-items: center; flex: none; width: 30px; height: 30px; border-radius: 50%; border: 2px solid currentColor; font: normal 700 16px/1 var(--mono); }
  .byok-tab b { display: block; font: 700 20px/1.1 var(--sans); color: #c9d1d9; white-space: nowrap; }
  .byok-tab em { display: block; margin-top: 6px; font: normal 500 12px/1 var(--mono); white-space: nowrap; }
  .byok-tab.on { border-color: var(--a); color: var(--a); box-shadow: 0 0 34px -8px var(--a); }
  .byok-tab.on b { color: #f0f6fc; }
  .byok-tab:focus-visible { outline: 3px solid #f0f6fc; outline-offset: 3px; }
  .byok-ed { position: absolute; left: 110px; top: 356px; width: 820px; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; }
  .byok-bar { display: flex; align-items: center; height: 46px; padding: 0 20px; background: #151b23; border-bottom: 1px solid #3d444d; font: 500 18px/1 var(--mono); color: #f0f6fc; }
  .byok-bar span { margin-left: auto; color: #9198a1; font-size: 15px; letter-spacing: .12em; }
  .byok-code { padding: 12px 0 14px; font: 500 18px/30px var(--mono); }
  .byok-ln { display: flex; white-space: pre; transition: background .35s, opacity .35s; }
  .byok-ln .no { width: 50px; padding-right: 18px; text-align: right; color: #656c76; flex: none; }
  .byok-ln.hot { background: linear-gradient(90deg, color-mix(in srgb, var(--a) 24%, transparent), transparent 92%); box-shadow: inset 4px 0 0 var(--a); }
  .byok-ref { color: var(--a); }
  .byok-cmd { padding: 12px 20px; border-top: 1px solid #3d444d; background: #151b23; font: 500 18px/1 var(--mono); color: #c9d1d9; white-space: pre; }
  .byok-cmd:empty { display: none; }
  .byok-note { position: absolute; left: 110px; top: 892px; width: 820px; font: 500 16px/1.4 var(--mono); letter-spacing: .04em; color: #9198a1; }
  .byok-layers { position: absolute; left: 990px; top: 262px; width: 820px; display: grid; gap: 8px; }
  .byok-ly { display: grid; grid-template-columns: 40px 196px 1fr; align-items: center; gap: 14px; height: 64px; padding: 0 18px; border-radius: 12px; background: #161b22; border: 2px solid #30363d; opacity: .22; transition: opacity .4s, border-color .4s, box-shadow .4s; }
  .byok-ly.on { opacity: 1; }
  .byok-ly.hot { border-color: var(--a); box-shadow: 0 0 34px -10px var(--a), inset 0 0 26px -16px var(--a); }
  .byok-ly > i { display: grid; place-items: center; width: 34px; height: 34px; border-radius: 50%; background: #30363d; font: normal 700 16px/1 var(--mono); color: #f0f6fc; }
  .byok-ly.hot > i { background: var(--a); color: #0d1117; }
  .byok-ly > small { font: 600 15px/1.15 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: #9198a1; }
  .byok-ly b { display: block; font: 700 23px/1.1 var(--sans); color: #f0f6fc; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .byok-ly em { display: block; margin-top: 5px; font: normal 500 14px/1 var(--mono); color: #9198a1; white-space: nowrap; }
  .byok-path { position: absolute; left: 990px; top: 708px; width: 820px; height: 206px; opacity: 0; transform: translateY(14px); transition: opacity .5s, transform .5s; }
  .byok.path .byok-path { opacity: 1; transform: none; }
  .byok-path svg { position: absolute; inset: 0; overflow: visible; }
  .byok-path .flow { fill: none; stroke: var(--cr); stroke-width: 3; stroke-dasharray: 10 8; animation: byok-flow .8s linear infinite; }
  .byok-path .deny { fill: none; stroke: var(--no); stroke-width: 3; stroke-dasharray: 4 7; }
  @keyframes byok-flow { to { stroke-dashoffset: -18; } }
  .byok-nd { position: absolute; top: 0; width: 180px; height: 76px; padding: 12px 14px; border-radius: 12px; background: #0d1117; border: 2px solid var(--cr); }
  .byok-nd b { display: block; font: 700 19px/1.1 var(--sans); color: #f0f6fc; white-space: nowrap; }
  .byok-nd em { display: block; margin-top: 6px; font: normal 500 13px/1.15 var(--mono); color: var(--cr); }
  .byok-nd.px { background: color-mix(in srgb, var(--cr) 14%, #0d1117); box-shadow: 0 0 30px -8px var(--cr); }
  .byok-ag { position: absolute; left: 400px; top: 128px; width: 232px; height: 74px; padding: 11px 14px; border-radius: 12px; background: #0d1117; border: 2px dashed var(--no); }
  .byok-ag b { display: block; font: 700 19px/1.1 var(--sans); color: #f0f6fc; }
  .byok-ag em { display: block; margin-top: 6px; font: normal 600 13px/1.15 var(--mono); color: var(--no); }
  .byok-pay { position: absolute; left: 0; top: 132px; width: 390px; font: 500 15px/1.4 var(--mono); color: #9198a1; }
  .byok-pay b { color: #f0f6fc; font-weight: 600; }
  .byok-tag { position: absolute; left: 110px; top: 966px; width: 1700px; text-align: center; font: 600 30px/1 var(--sans); color: #f0f6fc; opacity: 0; transition: opacity .5s; }
  .byok-tag em { font-style: normal; color: var(--a); }
  .byok.paid .byok-tag { opacity: 1; }

  /* --- MCP through the gateway --- */
  .mgw { --a: #d2a8ff; --a2: #ab7df8; --ok: #79c0ff; --no: #ffa657; --lg: #d2a8ff; }
  .mgw-ed, .mgw-sb, .mgw-gw, .mgw-srv, .mgw-log { opacity: 0; }
  .active .mgw-ed { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .active .mgw-sb { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .45s; }
  .active .mgw-gw { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .6s; }
  .active .mgw-srv { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(.75s + var(--i) * .1s); }
  .active .mgw-log { animation: rise .8s cubic-bezier(.2,.9,.2,1) both 1.1s; }
  .mgw-ed { position: absolute; left: 110px; top: 300px; width: 680px; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; }
  .mgw-tab { display: flex; align-items: center; height: 48px; padding: 0 22px; background: #151b23; border-bottom: 1px solid #3d444d; font: 500 18px/1 var(--mono); color: #f0f6fc; }
  .mgw-tab span { margin-left: auto; color: #656c76; font-size: 15px; letter-spacing: .1em; }
  .mgw-code { padding: 12px 0 14px; font: 500 20px/30px var(--mono); }
  .mgw-row { display: flex; white-space: pre; transition: background .3s; }
  .mgw-row .no { width: 56px; padding-right: 20px; text-align: right; color: #656c76; flex: none; }
  .mgw-row.hot { background: linear-gradient(90deg, #ab7df838, transparent 85%); }
  .mgw-row.hot .no { color: var(--a); }
  .mgw-sb { position: absolute; left: 850px; top: 440px; width: 240px; height: 320px; border-radius: 22px; border: 2px dashed #8b949e; background: #8b949e12; }
  .mgw-sb > b { position: absolute; left: 20px; top: 16px; font: 600 16px/1 var(--mono); letter-spacing: .14em; color: #9198a1; }
  .mgw-ag { position: absolute; left: 30px; top: 90px; width: 176px; height: 120px; border-radius: 20px; background: #0d1117; border: 3px solid var(--a); box-shadow: 0 0 40px -10px #ab7df855;
    display: grid; place-items: center; text-align: center; }
  .mgw-ag strong { display: block; font: 700 34px/1 var(--sans); color: #f0f6fc; }
  .mgw-ag small { display: block; margin-top: 8px; font: 500 13px/1 var(--mono); color: #9198a1; letter-spacing: .04em; }
  .mgw-sb > span { position: absolute; left: 0; right: 0; bottom: 22px; text-align: center; font: 600 17px/1.5 var(--mono); color: #c9d1d9; }
  .mgw-gw { position: absolute; left: 1140px; top: 300px; width: 290px; height: 560px; border-radius: 24px; border: 2px solid var(--a); background: #ab7df814; box-shadow: 0 0 60px -20px #ab7df855; }
  .mgw-gw > b { display: block; padding: 22px 24px 6px; font: 600 18px/1 var(--mono); letter-spacing: .14em; color: var(--a); }
  .mgw-gw > i { display: block; padding: 0 24px 14px; font: normal 500 15px/1.3 var(--mono); color: #9198a1; }
  .mgw-ly { margin: 12px 16px 0; padding: 14px 16px; border-radius: 14px; border: 1.5px solid #3d444d; background: #0d1117d0; transition: border-color .3s, background .3s, box-shadow .3s; }
  .mgw-ly b { display: block; font: 700 22px/1.1 var(--sans); color: #e6edf3; }
  .mgw-ly span { display: block; margin-top: 6px; font: 500 14px/1.3 var(--mono); color: #9198a1; }
  .mgw-ly.on { border-color: var(--a); background: #ab7df826; box-shadow: 0 0 26px -8px #ab7df855; }
  .mgw-ly.on b { color: var(--a); }
  .mgw-slot { position: absolute; left: 16px; right: 16px; top: 482px; height: 64px; border-radius: 14px; border: 1.5px dashed #ab7df880; display: grid; place-items: center;
    font: 500 14px/1 var(--mono); letter-spacing: .12em; color: #9198a1; transition: color .25s; }
  .mgw-slot.busy { color: transparent; }
  .mgw-srv { position: absolute; left: 1590px; width: 240px; height: 150px; padding: 20px 22px; border-radius: 18px; border: 2px solid #3d444d; background: #161b22; transition: border-color .3s, box-shadow .3s; }
  .mgw-srv i { display: block; font: normal 600 14px/1 var(--mono); letter-spacing: .14em; color: #9198a1; }
  .mgw-srv b { display: block; margin-top: 12px; font: 700 30px/1 var(--mono); color: #f0f6fc; }
  .mgw-srv span { display: block; margin-top: 12px; font: 500 16px/1.3 var(--mono); color: #c9d1d9; }
  .mgw-srv.on { border-color: var(--a); box-shadow: 0 0 36px -8px #ab7df855; }
  .mgw-srv.on b { color: var(--a); }
  .mgw-pk { position: absolute; left: 0; top: 0; padding: 8px 16px; border-radius: 99px; background: var(--a); color: #0d1117; font: 700 18px/1 var(--mono); white-space: nowrap;
    box-shadow: 0 0 24px -4px #ab7df855; opacity: 0; will-change: transform; }
  .mgw-pk.res { background: #0d1117; color: var(--ok); border: 2px solid var(--ok); box-shadow: 0 0 24px -4px #79c0ff55; }
  .mgw-pk.no { background: #0d1117; color: var(--no); border: 2px dashed var(--no); text-decoration: line-through; box-shadow: none; }
  .mgw-pk em { position: absolute; left: calc(100% + 8px); top: 50%; transform: translateY(-50%); font-style: normal; padding: 4px 10px; border-radius: 99px; border: 1.5px solid var(--a); background: #0d1117; color: var(--a); font-size: 14px; }
  .mgw-log { position: absolute; left: 110px; top: 890px; width: 1710px; height: 126px; padding: 14px 24px; border-radius: 16px; border: 1px solid #3d444d; background: #0d1117e0; overflow: hidden; }
  .mgw-log > b { display: block; font: 600 15px/1 var(--mono); letter-spacing: .14em; color: #9198a1; }
  .mgw-ln { margin-top: 9px; font: 500 20px/1.2 var(--mono); color: #e6edf3; white-space: nowrap; animation: mgw-in .4s ease-out both; }
  .mgw-ln u { display: inline-block; width: 34px; text-decoration: none; font-weight: 800; }
  .mgw-ln.ok u { color: var(--ok); }
  .mgw-ln.no u { color: var(--no); }
  .mgw-ln.no { color: #c9d1d9; }
  @keyframes mgw-in { from { opacity: 0; transform: translateY(10px); } }

  /* --- connectors --- */
  .cn { --r: #79c0ff; --w: #ffa657; --lg: #79c0ff; }
  .cn-col { position: absolute; top: 290px; opacity: 0; }
  .active .cn-col { animation: rise .8s cubic-bezier(.2,.9,.2,1) both var(--d); }
  .cn-col b { display: flex; align-items: center; gap: 14px; font: 700 30px/1 var(--sans); color: #f0f6fc; }
  .cn-col b i { display: grid; place-items: center; width: 36px; height: 36px; border-radius: 99px; background: #f0f6fc; color: #0d1117; font: normal 800 20px/1 var(--sans); }
  .cn-col span { display: block; margin: 10px 0 0 50px; font: 500 17px/1 var(--mono); color: #9198a1; letter-spacing: .04em; white-space: nowrap; }
  .cn-card, .cn-ed { position: absolute; top: 380px; height: 520px; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; opacity: 0; }
  .cn-card { left: 110px; width: 460px; }
  .cn-ed { left: 600px; width: 730px; }
  .active .cn-card { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .4s; }
  .active .cn-ed { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .6s; }
  .cn-tab { display: flex; align-items: center; height: 50px; padding: 0 22px; background: #151b23; border-bottom: 1px solid #3d444d; font: 500 19px/1 var(--mono); color: #f0f6fc; white-space: nowrap; }
  .cn-tab em { font-style: normal; color: var(--pc); transition: color .4s; }
  .cn-tab > span { margin-left: auto; color: #656c76; font-size: 16px; letter-spacing: .1em; }
  .cn-body { padding: 4px 22px; }
  .cn-body.swap { animation: cn-swap .5s cubic-bezier(.3,1.4,.4,1); }
  @keyframes cn-swap { 0% { opacity: 0; transform: translateY(14px); } 100% { opacity: 1; transform: none; } }
  .cn-sec { padding: 13px 0; border-bottom: 1px solid #21262d; }
  .cn-sec:last-child { border: 0; }
  .cn-sec > small { display: block; margin-bottom: 10px; font: 600 14px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: #656c76; }
  .cn-host { font: 500 19px/1 var(--mono); color: var(--pc); }
  .cn-chips { display: flex; flex-wrap: wrap; gap: 8px; }
  .cn-chip { padding: 6px 11px; border-radius: 99px; border: 1.5px solid #3d444d; font: 500 14px/1 var(--mono); color: #656c76; white-space: nowrap; transition: all .35s calc(var(--i, 0) * .15s); }
  .cn-chip.more { border-style: dashed; }
  .cn-chip.r { --k: var(--r); } .cn-chip.w { --k: var(--w); }
  .lit .cn-chip.pick { color: var(--k); border-color: var(--k); background: color-mix(in srgb, var(--k) 14%, transparent); box-shadow: 0 0 22px -6px color-mix(in srgb, var(--k) 33%, transparent); }
  .lit .cn-chip.pick::before { content: "✓ "; }
  .cn-code { padding: 12px 0 16px; font: 500 19px/33px var(--mono); }
  .cn-row { display: flex; white-space: pre; }
  .cn-row .no { width: 62px; padding-right: 22px; text-align: right; color: #656c76; flex: none; }
  .cn-row.hot { background: linear-gradient(90deg, color-mix(in srgb, var(--k) 20%, transparent), transparent 80%); }
  .cn-v { color: var(--k); text-shadow: 0 0 16px color-mix(in srgb, var(--k) 33%, transparent); }
  .cn-rt { position: absolute; left: 1360px; top: 380px; width: 450px; height: 520px; overflow: visible; opacity: 0; }
  .active .cn-rt { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .8s; }
  .cn-rt .box { fill: #0d1117; stroke-width: 2.5; transition: filter .3s; }
  .cn-rt .box.pv { stroke: var(--pc); transition: stroke .4s; }
  .cn-rt .box.ag { stroke: var(--r); } .cn-rt .box.so { stroke: var(--w); }
  .cn-rt .box.hot { filter: drop-shadow(0 0 16px color-mix(in srgb, var(--k) 33%, transparent)); }
  .cn-rt .t { font: 700 26px/1 var(--sans); fill: #f0f6fc; }
  .cn-rt .s { font: 500 15px/1 var(--mono); fill: #9198a1; }
  .cn-rt .m { font: 500 15px/1 var(--mono); }
  .cn-rt .pvt { fill: var(--pc); transition: fill .4s; }
  .cn-rt .e { fill: none; stroke-width: 3; stroke-dasharray: 8 7; }
  .cn-rt .e.r { stroke: var(--r); } .cn-rt .e.w { stroke: var(--w); } .cn-rt .e.p { stroke: #9198a1; }
  .cn-rt .pk { opacity: 0; }
  .cn-cat { position: absolute; left: 110px; top: 940px; display: flex; align-items: center; gap: 10px; opacity: 0; }
  .active .cn-cat { animation: rise .8s cubic-bezier(.2,.9,.2,1) both 1s; }
  .cn-cat small { margin-right: 6px; font: 600 15px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: #9198a1; }
  .cn-p { padding: 7px 13px; border-radius: 99px; border: 1.5px solid #3d444d; background: #161b22; font: 500 15px/1 var(--mono); color: #9198a1; white-space: nowrap; transition: all .4s; }
  .cn-p.on { color: #0d1117; background: var(--pc); border-color: var(--pc); box-shadow: 0 0 26px -4px color-mix(in srgb, var(--pc) 33%, transparent); }

  /* --- Azure Intelligence Connectors (azc-): one credential story; stored secret vs Entra OIDC exchange, coverage release --- */
  .azc { --lg: #79c0ff; --a: #79c0ff; }
  .slide-head h2.azc-h { font-size: 92px; }
  .azc-sv { position: absolute; left: 110px; top: 258px; width: 1700px; height: 560px; overflow: visible; opacity: 0; }
  .active .azc-sv { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .azc-sv text { fill: #9198a1; font: 500 17px var(--mono); }
  .azc-sv .t { fill: #f0f6fc; font: 700 25px var(--sans); }
  .azc-sv .k { font: 600 15px var(--mono); letter-spacing: .14em; text-transform: uppercase; }
  .azc-sv .v { fill: #e6edf3; }
  .azc-sv .bx { fill: #161b22; stroke: #3d444d; stroke-width: 2; }
  .azc-sv [data-on] { opacity: .26; transition: opacity .5s; }
  .azc-sv [data-on].on { opacity: 1; }
  .azc-sv .hot .bx { stroke: var(--a); }
  .azc-sv .hot .t { fill: #f0f6fc; }
  .azc-w { fill: none; stroke: var(--a); stroke-width: 4; stroke-linecap: round; stroke-dasharray: 1; stroke-dashoffset: 1; transition: stroke-dashoffset .6s ease-out; }
  .azc-w.on { stroke-dashoffset: 0; }
  .azc-s { fill: none; stroke: #9198a1; stroke-width: 3; stroke-linecap: round; stroke-dasharray: 2 10; transition: opacity .5s; }
  .azc-s.on { animation: azc-dot 1.2s linear infinite; }
  @keyframes azc-dot { to { stroke-dashoffset: -24; } }
  .azc-ck { opacity: .3; transition: opacity .35s; }
  .azc-ck.on { opacity: 1; }
  .azc-ck .m { fill: #9198a1; font: 700 20px var(--mono); }
  .azc-ck.on .m { fill: var(--a); }
  .azc-fr { fill: none; stroke: var(--a); stroke-width: 1.5; stroke-dasharray: 8 7; opacity: .22; transition: opacity .5s; }
  .azc-fr.on { opacity: .8; }
  .azc-x { opacity: 0; transition: opacity .4s; }
  .azc-x.on { opacity: 1; }
  .azc-x line { stroke: #f0f6fc; stroke-width: 4; stroke-linecap: round; }
  .azc-x rect { fill: #0d1117; stroke: var(--a); stroke-width: 2.5; }
  .azc-x text { fill: var(--a); font: 800 19px var(--mono); letter-spacing: .16em; }
  .azc-pk { fill: var(--a); filter: drop-shadow(0 0 8px var(--a)); opacity: 0; }
  .azc-cov { position: absolute; left: 110px; right: 110px; top: 822px; display: flex; flex-direction: column; gap: 12px; opacity: 0; transform: translateY(14px); transition: opacity .6s, transform .6s; }
  .azc-cov.on { opacity: 1; transform: none; }
  .azc-cov > div { display: flex; align-items: center; gap: 12px; }
  .azc-cov b { width: 300px; flex: none; font: 600 16px/1 var(--mono); letter-spacing: .12em; text-transform: uppercase; color: #9198a1; }
  .azc-cov b.f { color: var(--a); }
  .azc-c { padding: 8px 14px; border-radius: 99px; border: 2px solid #79c0ff; background: #79c0ff1f; font: 600 18px/1 var(--mono); color: #f0f6fc; white-space: nowrap; }
  .azc-c.st { border: 2px dashed #6e7681; background: none; color: #9198a1; }
  .azc-cov > i { margin-top: 2px; font: 500 16px/1.3 var(--mono); font-style: normal; color: #9198a1; }
  @media (prefers-reduced-motion: reduce) {
    .azc-w, .azc-ck, .azc-x, .azc-cov, .azc-sv [data-on] { transition: none; }
    .azc-s.on { animation: none; }
  }

  /* --- Imports & reuse: packets carry three reviewed shared parts through gh aw compile to fill five workflows' imports; a new workflow reuses them with its own with: inputs; one edit reaches every importer --- */
  .imp { --lg: #d2a8ff; --k: #d2a8ff; --ok: #79c0ff; --bad: #ffa657; }
  .slide-head h2.imp-h { font-size: 62px; line-height: 1; }
  .imp-tag { display: inline-block; margin-left: 18px; padding: 5px 10px; border-radius: 6px; border: 1px solid #3d444d; font: 600 14px/1 var(--mono); letter-spacing: .14em; color: #9198a1; vertical-align: 2px; }
  .imp-body { position: absolute; left: 110px; top: 288px; width: 1700px; height: 600px; }
  .imp-svg { position: absolute; inset: 0; overflow: visible; }
  .imp-wire { fill: none; stroke: #656c76; stroke-width: 2.5; opacity: .55; transition: stroke .4s, opacity .4s; }
  .imp-wire.on { stroke: var(--k); opacity: .8; }
  .imp-wire.stale { stroke: var(--bad); stroke-dasharray: 10 8; opacity: .95; }
  .imp-wire.off { opacity: 0; }
  .imp-gate { stroke: #9198a1; stroke-width: 2; stroke-dasharray: 3 9; opacity: .6; }
  .imp-pk { fill: var(--k); stroke: #0d1117; stroke-width: 3; filter: drop-shadow(0 0 10px var(--k)); }
  .imp-pk.alt { fill: #f0f6fc; filter: drop-shadow(0 0 10px #f0f6fc); }
  .imp-pk.stale { fill: var(--bad); filter: drop-shadow(0 0 10px var(--bad)); }
  .imp-gt { position: absolute; left: 600px; top: 556px; width: 240px; text-align: center; opacity: 0; }
  .active .imp-gt { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .9s; }
  .imp-gt b { display: block; font: 700 19px/1 var(--mono); color: #f0f6fc; }
  .imp-gt span { display: block; margin-top: 7px; font: 500 13px/1.25 var(--mono); color: #9198a1; }
  .imp-c { position: absolute; left: 0; width: 460px; height: 150px; box-sizing: border-box; padding: 18px 20px; border-radius: 16px; background: #0d1117f0; border: 1.5px solid color-mix(in srgb, var(--k) 55%, #3d444d); box-shadow: 0 30px 80px -30px #000; opacity: 0; transition: border-color .4s, box-shadow .4s; }
  .active .imp-c { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(.3s + var(--i) * .15s); }
  .imp-c > div { display: flex; align-items: baseline; gap: 10px; }
  .imp-c b { font: 600 20px/1 var(--mono); color: #f0f6fc; white-space: nowrap; }
  .imp-st { margin-left: auto; padding: 5px 9px; border-radius: 6px; border: 1.5px solid var(--k); font: 700 12px/1 var(--mono); letter-spacing: .1em; color: var(--k); white-space: nowrap; }
  .imp-c small { display: block; margin-top: 10px; font: 500 15px/1 var(--mono); color: #9198a1; }
  .imp-c code { display: block; margin-top: 16px; padding: 10px 12px; border-radius: 8px; background: #161b22; font: 500 15px/1.3 var(--mono); color: #d2a8ff; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; transition: color .4s, background .4s; }
  .imp-c.edited { border-color: var(--k); box-shadow: 0 0 44px -12px var(--k); }
  .imp-c.edited code { background: color-mix(in srgb, var(--k) 18%, #161b22); color: #f0f6fc; }
  .imp-w { position: absolute; left: 940px; width: 820px; height: 76px; box-sizing: border-box; display: flex; align-items: center; gap: 14px; padding: 0 16px 0 20px; border-radius: 14px; background: #0d1117f0; border: 1.5px solid #3d444d; opacity: 0; transition: border-color .4s, opacity .4s; }
  .active .imp-w { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(.6s + var(--i) * .1s); }
  .imp-w > b { width: 212px; flex: none; font: 600 19px/1 var(--mono); color: #e6edf3; white-space: nowrap; }
  .imp-w > p { display: flex; gap: 6px; margin: 0; flex: 1; }
  .imp-w > p span { padding: 5px 8px; border-radius: 99px; border: 1px dashed #3d444d; font: 500 12px/1 var(--mono); color: #656c76; white-space: nowrap; transition: all .35s; }
  .imp-w > p span.on { border-style: solid; border-color: color-mix(in srgb, var(--k) 60%, #3d444d); background: color-mix(in srgb, var(--k) 14%, transparent); color: #e6edf3; }
  .imp-with .imp-w > p span.w { border-color: #f0f6fc; color: #f0f6fc; box-shadow: 0 0 18px -4px #f0f6fc; }
  .imp-lk { width: 196px; margin-left: auto; flex: none; box-sizing: border-box; padding: 9px 10px; border-radius: 8px; border: 1.5px dashed #3d444d; text-align: center; font: 600 14px/1 var(--mono); letter-spacing: .04em; color: #656c76; white-space: nowrap; transition: all .35s; }
  .imp-w[data-st="ok"] .imp-lk { border-style: solid; border-color: var(--ok); color: var(--ok); background: color-mix(in srgb, var(--ok) 12%, transparent); }
  .imp-w[data-st="stale"] { border-color: color-mix(in srgb, var(--bad) 60%, #3d444d); }
  .imp-w[data-st="stale"] .imp-lk { border-color: var(--bad); color: var(--bad); background: color-mix(in srgb, var(--bad) 12%, transparent); }
  .imp-new { animation: none !important; opacity: 0; border-style: dashed; }
  .imp-new.show { opacity: 1; }
  .imp-new[data-st="ok"], .imp-new[data-st="stale"] { border-style: solid; }
  .imp-new > b::after { content: "NEW"; margin-left: 10px; padding: 3px 6px; border-radius: 5px; background: #f0f6fc; font: 700 12px/1 var(--mono); letter-spacing: .1em; color: #0d1117; vertical-align: 3px; }
  .imp-log { position: absolute; left: 110px; top: 912px; display: flex; align-items: baseline; gap: 22px; opacity: 0; white-space: nowrap; }
  .active .imp-log { animation: rise .8s cubic-bezier(.2,.9,.2,1) both 1s; }
  .imp-log b { font: 700 26px/1 var(--mono); color: #f0f6fc; }
  .imp[data-step="3"] .imp-log b { color: var(--bad); }
  .imp-log i { font: italic 700 30px/1 var(--sans); color: var(--k); }
  .imp-rules { position: absolute; left: 110px; top: 966px; display: flex; align-items: center; gap: 10px; opacity: 0; }
  .active .imp-rules { animation: rise .8s cubic-bezier(.2,.9,.2,1) both 1.1s; }
  .imp-rules small { margin-right: 6px; white-space: nowrap; font: 600 14px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: #9198a1; }
  .imp-rules span { padding: 6px 12px; border-radius: 99px; border: 1.5px solid #3d444d; background: #161b22; font: 500 14px/1 var(--mono); color: #9198a1; white-space: nowrap; transition: all .35s; }
  .imp-rules span.on { border-color: var(--k); color: #f0f6fc; background: color-mix(in srgb, var(--k) 14%, #161b22); }
  .imp[data-step="3"] .imp-rules span.on { border-color: var(--bad); background: color-mix(in srgb, var(--bad) 14%, #161b22); }
  @media (prefers-reduced-motion: reduce) { .imp-wire, .imp-lk, .imp-c, .imp-rules span, .imp-w > p span { transition: none; } }
  /* Skills: a pull request marked ready calls Matt; its pinned skills install on demand, the session trace (UAS, exported to OpenTelemetry) records the skill the agent invoked, and one purple wire joins it to the review comment the next agent fixes */
  .skl { --lg: #d2a8ff; --k: #d2a8ff; }
  .skl .slide-head h2 { font-size: 80px; line-height: .95; }
  .skl-lab { position: absolute; top: 334px; font: 600 16px/1 var(--mono); letter-spacing: .14em; text-transform: uppercase; color: #9198a1; white-space: nowrap; transition: opacity .5s; }
  .skl-lab b { color: #f0f6fc; font-weight: 700; margin-right: 10px; }
  .skl-pane { position: absolute; top: 370px; height: 566px; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; transition: opacity .5s; }
  .skl-pane.dim, .skl-lab.dim { opacity: .26; }
  .skl-pr { left: 110px; width: 900px; }
  .skl-tr { left: 1070px; width: 740px; }
  .skl-tab { display: flex; align-items: center; gap: 12px; height: 50px; padding: 0 20px; background: #151b23; border-bottom: 1px solid #3d444d; font: 500 18px/1 var(--mono); color: #f0f6fc; white-space: nowrap; }
  .skl-tab > span { margin-left: auto; color: #656c76; font-size: 14px; letter-spacing: .1em; text-transform: uppercase; }
  .skl-tl { position: relative; padding: 20px 24px 0; }
  .skl-tl::before { content: ""; position: absolute; left: 45px; top: 30px; bottom: 0; width: 2px; background: #30363d; }
  .skl-ev { position: relative; display: flex; align-items: center; gap: 16px; min-height: 44px; margin-bottom: 14px; font: 500 20px/1.35 var(--sans); color: #c9d1d9; white-space: nowrap; transition: opacity .5s, transform .5s cubic-bezier(.2,.9,.2,1); }
  .skl-ev > i { flex: none; display: grid; place-items: center; width: 44px; height: 44px; border-radius: 50%; background: #21262d; border: 3px solid #0d1117; color: #9198a1; }
  .skl-ev > i svg { width: 20px; height: 20px; }
  .skl-ev.ok > i { background: #1f6feb; color: #f0f6fc; }
  .skl-ev b { color: #f0f6fc; font-weight: 600; }
  .skl-ev code { font: 500 17px/1 var(--mono); color: #c9d1d9; padding: 4px 8px; border-radius: 6px; background: #161b22; border: 1px solid #30363d; }
  .skl-ev.off, .skl-rv.off { opacity: 0; transform: translateY(12px); }
  .skl-rv { position: relative; margin: 0 0 14px 60px; border-radius: 10px; border: 1px solid #30363d; background: #161b22; overflow: hidden; transition: opacity .55s, transform .55s cubic-bezier(.2,.9,.2,1), border-color .55s; }
  .skl-rv.hot { border-color: color-mix(in srgb, var(--k) 75%, #30363d); box-shadow: 0 0 0 1px color-mix(in srgb, var(--k) 40%, transparent); }
  .skl-rvh { display: flex; align-items: center; gap: 12px; height: 44px; padding: 0 16px; border-bottom: 1px solid #30363d; font: 500 15px/1 var(--mono); color: #9198a1; white-space: nowrap; }
  .skl-rvh i { font-style: normal; font-weight: 600; padding: 5px 9px; border-radius: 6px; border: 1px solid #8b949e; color: #f0f6fc; letter-spacing: .06em; }
  .skl-rvh em { margin-left: auto; font-style: normal; color: #79c0ff; opacity: 0; transition: opacity .5s; }
  .skl-rv.done .skl-rvh em { opacity: 1; }
  .skl-diff { font: 500 15px/30px var(--mono); border-bottom: 1px solid #30363d; }
  .skl-diff div { padding: 0 14px; white-space: pre; color: #9198a1; }
  .skl-diff .del { background: #db6d2822; color: #ffa657; }
  .skl-diff .add { background: #1f6feb2e; color: #a5d6ff; }
  .skl-rv p { margin: 0; padding: 14px 16px 16px; font: 500 21px/1.4 var(--sans); color: #e6edf3; transition: opacity .5s; }
  .skl-rv p s { text-decoration: none; margin-right: 6px; font: 600 17px/1 var(--mono); color: #9198a1; }
  .skl-rv p u { text-decoration: none; color: #79c0ff; }
  .skl-sec { transition: opacity .5s; }
  .skl-sec.off { opacity: 0; }
  .skl-job { padding: 18px 20px 8px; font: 600 14px/1 var(--mono); letter-spacing: .12em; text-transform: uppercase; color: #656c76; white-space: nowrap; }
  .skl-row { padding: 0 20px; font: 500 18px/38px var(--mono); white-space: pre; color: #e6edf3; transition: background .45s, color .45s; }
  .skl-row s { text-decoration: none; color: #9198a1; }
  .skl-row u { text-decoration: none; color: #656c76; }
  .skl-row em { font-style: normal; color: #79c0ff; }
  .skl-row b { font-weight: 600; transition: color .45s; }
  .skl-row.hot { background: linear-gradient(90deg, color-mix(in srgb, var(--k) 24%, transparent), transparent 92%); box-shadow: inset 3px 0 0 var(--k); }
  .skl-row.hot b, .skl-row.hot em { color: var(--k); }
  .skl-foot { position: absolute; left: 20px; right: 20px; bottom: 16px; padding-top: 12px; border-top: 1px solid #30363d; font: 500 15px/1.45 var(--mono); color: #9198a1; white-space: nowrap; }
  .skl-foot b { color: #f0f6fc; font-weight: 600; }
  .skl-svg { position: absolute; left: 0; top: 0; width: 1920px; height: 1080px; pointer-events: none; overflow: visible; }
  .skl-w { fill: none; stroke: var(--k); stroke-width: 3.5; stroke-linecap: round; stroke-dasharray: 1 1; stroke-dashoffset: 1; filter: drop-shadow(0 0 6px #d2a8ff88); transition: stroke-dashoffset .9s cubic-bezier(.4,0,.2,1); }
  .skl-w.on { stroke-dashoffset: 0; }
  .skl-port { fill: #0d1117; stroke: var(--k); stroke-width: 3; opacity: 0; transition: opacity .3s; }
  .skl-port.on { opacity: 1; }
  .skl-dot { fill: #f0f6fc; filter: drop-shadow(0 0 8px #d2a8ff); opacity: 0; }
  .skl-dot.on { opacity: 1; }
  .skl.skl-nt, .skl.skl-nt * { transition: none !important; }
.skl-ev .cr-evb { flex: none; }
.skl-row, .skl-job { position: relative; }
.skl-tr .skl-row .cr-evb, .skl-tr .skl-job .cr-evb { position: absolute; right: 14px; top: 1px; }
.skl-foot .cr-evb { position: absolute; right: 0; top: 4px; }
  .sir { --lg: #d2a8ff; }
  .sir-svg { position: absolute; left: 110px; top: 258px; width: 1700px; height: 790px; overflow: visible; }
  .sir-card { fill: #0d1117e0; stroke: #3d444d; stroke-width: 2; }
  .sir-h { fill: #9198a1; font: 600 17px var(--mono); letter-spacing: .1em; }
  .sir-ax { fill: #8b949e; font: 500 16px var(--mono); }
  .sir-base { stroke: #3d444d; stroke-width: 2; }
  .sir-k { fill: #c9d1d9; font: 500 19px var(--mono); }
  .sir-n { fill: #f0f6fc; font: 600 19px var(--mono); }
  .sir-q { fill: #9198a1; font: 600 34px var(--display); }
  .sir-pk { fill: #d2a8ff; font-weight: 700; }
  .sir-pv { fill: #d2a8ff; font: 700 34px var(--display); }
  .sir-cell { fill: #21262d; stroke: #3d444d; stroke-width: 1.5; transition: fill .35s, stroke .35s; }
  .sir.s2 .sir-cell.hit { fill: #d2a8ff; stroke: #d2a8ff; }
  .sir-trk { fill: #21262d; }
  .sir-bar { fill: #8b949e; transform-box: fill-box; transform-origin: left center; transform: scaleX(0); transition: transform 1s cubic-bezier(.2,.9,.2,1); }
  .sir-bar.sir-cop { fill: #6e7681; }
  .sir-bar.sir-acc { fill: #d2a8ff; }
  .sir.s1 .sir-b1, .sir.s2 .sir-b2 { transform: scaleX(1); }
  .sir-f0 { transition: opacity .4s; } .sir.s1 .sir-f0 { opacity: 0; }
  .sir-f1, .sir-f2, .sir-f3 { opacity: 0; transition: opacity .6s; }
  .sir.s1 .sir-f1, .sir.s2 .sir-f2, .sir.s3 .sir-f3 { opacity: 1; }
  .sir-wk { fill: #6e7681; }
  .sir-pin { stroke: #8b949e; stroke-width: 1.5; stroke-dasharray: 4 5; }
  .sir-cap { fill: #9198a1; font: 600 17px var(--mono); letter-spacing: .06em; }
  .sir-evb { position: absolute; z-index: 5; transition: opacity .4s; }
  .sir:not(.s1) .sir-e1, .sir:not(.s3) .sir-e3 { opacity: 0; visibility: hidden; }
  .sir-now, .sir-now * { transition: none !important; }
  .ij { --lg: #d2a8ff; }
  .ij-svg { position: absolute; left: 110px; top: 258px; width: 1700px; height: 790px; overflow: visible; }
  .ij-card { fill: #0d1117e0; stroke: #3d444d; stroke-width: 2; }
  .ij-h { fill: #9198a1; font: 600 17px var(--mono); letter-spacing: .1em; }
  .ij-tag { fill: #d2a8ff; font: 600 14px var(--mono); letter-spacing: .12em; }
  .ij-f { fill: #c9d1d9; font: 500 16px var(--mono); }
  .ij-n { fill: #9198a1; font: 500 15px var(--mono); }
  .ij-ax { fill: #6e7681; font: 500 15px var(--mono); }
  .ij-lim { stroke-width: 2; stroke-dasharray: 6 5; }
  .ij-lim.c { stroke: #d2a8ff; } .ij-lim.x { stroke: #9198a1; }
  .ij-lt { font: 600 15px var(--mono); } .ij-lt.c { fill: #d2a8ff; } .ij-lt.x { fill: #9198a1; }
  .ij-old { fill: #db6d2826; stroke: #ffa657; stroke-width: 1.5; stroke-dasharray: 5 4; }
  .ij-bar { fill: #db6d28; transition: fill .5s; }
  .ij-bar.ok { fill: #4493f8; }
  .ij-base { stroke: #3d444d; stroke-width: 2; }
  .ij-v { fill: #f0f6fc; font: 700 46px var(--display); }
  .ij-v.s { font-size: 38px; }
  .ij-l { fill: #9198a1; font: 500 16px var(--mono); }
  .ij-st { fill: #c9d1d9; font: 500 16px var(--mono); transition: fill .3s; }
  .ij-st.on { fill: #f0f6fc; }
  .ij-sn { fill: #6e7681; font: 700 16px var(--mono); transition: fill .3s; }
  .ij-sn.on { fill: #d2a8ff; }
  .ij-hl { fill: #d2a8ff1f; stroke: #d2a8ff; stroke-width: 1.5; transition: transform .45s cubic-bezier(.2,.9,.2,1); }
  .ij-mb { fill: #d2a8ff; transform-box: fill-box; transform-origin: center bottom; transform: scaleY(0); transition: transform .9s cubic-bezier(.2,.9,.2,1); }
  .ij-in .ij-mb { transform: scaleY(1); }
  .ij-ms line { stroke: #9198a1; stroke-width: 1.5; stroke-dasharray: 4 5; }
  .ij-ms text { fill: #c9d1d9; font: 600 14px var(--mono); }
  .ij-low { opacity: 0; transition: opacity .7s; } .ij-in .ij-low { opacity: 1; }
  .ij-cap { fill: #9198a1; font: 600 17px var(--mono); letter-spacing: .06em; }

  /* --- Workflow Maintenance: one upgrade command, four stages filling one pull request, then one pull request per repository (stepped 0..6) --- */
  .wm { --lg: #d2a8ff; --k: #d2a8ff; }
  .slide-head h2.wm-h { font-size: 84px; }
  .wm-cmd, .wm-stages, .wm-pr, .wm-org, .wm-say { position: absolute; opacity: 0; }
  .active .wm-cmd, .active .wm-stages, .active .wm-pr, .active .wm-say { animation: rise .8s cubic-bezier(.2,.9,.2,1) both var(--d, .3s); }
  .wm-cmd { left: 110px; top: 262px; width: 1700px; height: 66px; display: flex; align-items: center; gap: 6px; padding: 0 26px; box-sizing: border-box; border-radius: 14px; background: #0d1117f0; border: 1.5px solid color-mix(in srgb, var(--k) 55%, #3d444d); font: 600 28px/1 var(--mono); color: #f0f6fc; white-space: nowrap; }
  .wm-cmd b { color: var(--k); }
  .wm-cmd small { margin-left: auto; font: 600 15px/1 var(--mono); letter-spacing: .1em; color: #9198a1; }
  .wm-stages { left: 110px; top: 352px; width: 860px; display: flex; flex-direction: column; gap: 14px; --d: .45s; transition: opacity .6s, transform .6s; }
  .wm-st { display: grid; grid-template-columns: 52px 1fr auto 34px; align-items: center; gap: 18px; height: 124px; padding: 0 24px; box-sizing: border-box; border-radius: 14px; background: #0d1117e8; border: 1.5px solid #3d444d; transition: border-color .4s, background .4s; }
  .wm-n { display: grid; place-items: center; width: 46px; height: 46px; border-radius: 99px; border: 2px solid #656c76; font: normal 700 22px/1 var(--mono); color: #9198a1; transition: all .4s; }
  .wm-st b { display: block; font: 700 30px/1.1 var(--sans); color: #c9d1d9; }
  .wm-st p { margin: 8px 0 0; font: 500 20px/1.25 var(--sans); color: #9198a1; }
  .wm-st code { font: 600 16px/1 var(--mono); color: #9198a1; padding: 7px 11px; border: 1px solid #30363d; border-radius: 99px; white-space: nowrap; }
  .wm-ok { font: 700 28px/1 var(--sans); color: var(--k); opacity: 0; transition: opacity .4s; }
  .wm-st.on { border-color: var(--k); background: linear-gradient(90deg, color-mix(in srgb, var(--k) 20%, #0d1117), #0d1117e8 80%); }
  .wm-st.on .wm-n { background: var(--k); border-color: var(--k); color: #0d1117; }
  .wm-st.on b, .wm-st.done b { color: #f0f6fc; }
  .wm-st.on p { color: #c9d1d9; }
  .wm-st.done .wm-n { border-color: var(--k); color: var(--k); }
  .wm-st.done .wm-ok { opacity: 1; }
  .wm-pr { left: 1010px; top: 352px; width: 800px; height: 538px; display: flex; flex-direction: column; box-sizing: border-box; border-radius: 16px; background: #0d1117f0; border: 1px solid #3d444d; box-shadow: 0 30px 80px -30px #000; overflow: hidden; --d: .6s; }
  .wm-pr-h { display: flex; align-items: center; gap: 12px; padding: 20px 24px 6px; }
  .wm-pr-ic { width: 26px; height: 26px; flex: none; color: var(--k); }
  .wm-pr-ic svg { width: 100%; height: 100%; display: block; }
  .wm-pr-h b { font: 700 24px/1.15 var(--sans); color: #f0f6fc; white-space: nowrap; }
  .wm-state { margin-left: auto; flex: none; padding: 7px 13px; border-radius: 99px; border: 1.5px dashed #656c76; font: 600 15px/1 var(--mono); color: #9198a1; white-space: nowrap; }
  .wm-state.open { border-style: solid; border-color: var(--k); background: var(--k); color: #0d1117; }
  .wm-pr-b { padding: 4px 24px 14px 62px; font: 500 16px/1 var(--mono); color: #9198a1; border-bottom: 1px solid #30363d; }
  .wm-pr-b code { color: #c9d1d9; }
  .wm-pr-s { padding: 14px 24px 8px; font: 600 15px/1 var(--mono); letter-spacing: .08em; text-transform: uppercase; color: #9198a1; }
  .wm-fs { display: flex; flex-direction: column; gap: 4px; padding: 0 16px; flex: 1; }
  .wm-f { display: grid; grid-template-columns: 30px 1fr auto; align-items: center; gap: 12px; height: 34px; padding: 0 10px; border-radius: 8px; border-left: 3px solid transparent; font: 500 18px/1 var(--mono); color: #c9d1d9; opacity: 0; transform: translateX(30px); transition: opacity .45s, transform .45s, background .45s, border-color .45s; }
  .wm-f i { display: grid; place-items: center; width: 26px; height: 26px; border-radius: 99px; border: 1.5px solid var(--k); font: normal 700 14px/1 var(--mono); color: var(--k); }
  .wm-f span { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .wm-f em { font: 600 13px/1 var(--mono); font-style: normal; letter-spacing: .06em; color: #9198a1; }
  .wm-f.in { opacity: 1; transform: none; }
  .wm-f.now { border-color: var(--k); background: color-mix(in srgb, var(--k) 16%, transparent); color: #f0f6fc; }
  .wm-chk, .wm-hl { display: flex; align-items: center; gap: 12px; margin: 0 16px 10px; padding: 12px 14px; border-radius: 10px; border: 1px solid #30363d; font: 500 18px/1.2 var(--sans); color: #c9d1d9; opacity: .18; transition: opacity .5s, border-color .5s; }
  .wm-chk b { font: 700 22px/1 var(--sans); color: var(--k); }
  .wm-hl b { font: 700 17px/1 var(--mono); color: var(--k); white-space: nowrap; }
  .wm-hl span { color: #9198a1; }
  .wm-chk.in, .wm-hl.in { opacity: 1; border-color: color-mix(in srgb, var(--k) 50%, #30363d); }
  .wm-org { left: 110px; top: 352px; width: 860px; height: 538px; box-sizing: border-box; padding: 22px 24px; border-radius: 16px; background: #0d1117f5; border: 1.5px solid var(--k); pointer-events: none; transform: translateY(24px); transition: opacity .6s, transform .6s; }
  .wm.org .wm-org { opacity: 1; transform: none; }
  .wm.org .wm-stages { opacity: .12 !important; transform: scale(.97); }
  .wm-org-h { display: flex; align-items: baseline; gap: 16px; font: 700 34px/1 var(--mono); color: #f0f6fc; }
  .wm-org-f { margin: 20px 4px 0; font: 500 21px/1.35 var(--sans); color: #c9d1d9; }
  .wm-org-h small { margin-left: auto; font: 600 13px/1 var(--mono); letter-spacing: .1em; color: #9198a1; }
  .wm-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; margin-top: 22px; }
  .wm-rp { display: grid; grid-template-columns: 1fr auto; gap: 6px 10px; padding: 14px 16px; border-radius: 12px; border: 1px solid #3d444d; background: #151b23; opacity: 0; transform: scale(.9); transition: opacity .4s, transform .4s; }
  .wm-rp b { font: 700 21px/1 var(--mono); color: #f0f6fc; }
  .wm-rp span { grid-column: 1; font: 500 16px/1.1 var(--sans); color: #9198a1; }
  .wm-rp em { grid-row: 1 / span 2; grid-column: 2; align-self: center; padding: 6px 10px; border-radius: 99px; background: var(--k); color: #0d1117; font: 700 13px/1 var(--mono); font-style: normal; }
  .wm.org .wm-rp { opacity: 1; transform: none; }
  .wm.org .wm-rp:nth-child(2) { transition-delay: .08s; } .wm.org .wm-rp:nth-child(3) { transition-delay: .16s; } .wm.org .wm-rp:nth-child(4) { transition-delay: .24s; }
  .wm.org .wm-rp:nth-child(5) { transition-delay: .32s; } .wm.org .wm-rp:nth-child(6) { transition-delay: .4s; } .wm.org .wm-rp:nth-child(7) { transition-delay: .48s; } .wm.org .wm-rp:nth-child(8) { transition-delay: .56s; }
  .wm-say { left: 110px; top: 924px; width: 1700px; margin: 0; font: 500 30px/1.3 var(--sans); color: #c9d1d9; --d: .8s; }
  .wm.fin .wm-say { color: #f0f6fc; font-weight: 700; }

  /* --- GitHub-native governance: one agentic job's lock lines meet the gates any other job meets (stepped 0..4) --- */
  .gng { --lg: #79c0ff; }
  .gng .slide-head h2 { font-size: 80px; }
  .xsv .k.gng-lh { font-size: 12px; letter-spacing: .06em; }
  .xsv .gng-c { fill: #e6edf3; font: 500 15px var(--mono); }
  .xsv .gng-hl { stroke-width: 1.5; }
  .xsv .gng-pill { fill: #0d1117; stroke: #4493f8; stroke-width: 1.5; }
  .xsv .gng-note { fill: #79c0ff; font: 600 15px var(--sans); }
  .xsv .gng-gate { fill: #161b22e8; stroke-width: 2; }
  .xsv .gng-row.coop .gng-gate { stroke-dasharray: 10 8; fill: #db6d280a; }
  .xsv .gng-d { fill: #9198a1; font: 500 16px var(--mono); }
  .xsv .gng-cell { fill: #0d1117; stroke: #3d444d; stroke-width: 1.5; }
  .xsv .gng-mk { font: 800 38px var(--sans); }
  .xsv .gng-mt { fill: #9198a1; font: 600 13px var(--mono); letter-spacing: .1em; text-transform: uppercase; }
  .xsv .gng-pass { opacity: 0; }
  .xsv .gng-row.on .gng-hold { animation: gngHold 2.4s both; }
  .xsv .gng-row.on .gng-pass { animation: gngPass 2.4s both; }
  @keyframes gngHold { 0%, 55% { opacity: 1; } 75%, 100% { opacity: 0; } }
  @keyframes gngPass { 0%, 55% { opacity: 0; } 75%, 100% { opacity: 1; } }
  .xsv .gng-tok { fill: none; stroke: #f0f6fc; stroke-width: 2.5; filter: drop-shadow(0 0 10px #79c0ff88); transition: transform .6s cubic-bezier(.2, .8, .2, 1), opacity .4s; }
  .xsv .gng-tok.done { opacity: 0; }
  .xsv .gng-same { fill: #79c0ff; font: 600 20px var(--sans); }
  @media (prefers-reduced-motion: reduce) { .xsv .gng-row.on .gng-hold { animation: none; opacity: 0; } .xsv .gng-row.on .gng-pass { animation: none; opacity: 1; } .xsv .gng-tok { transition: none; } }
  /* --- enterprise diagrams: distributed tracing, App permissions, token broker, webhook gateway (shared xsv vocabulary) --- */
  .xsv { position: absolute; left: 110px; top: 290px; width: 1700px; height: 700px; overflow: visible; opacity: 0; }
  .active .xsv { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .xsv text { fill: #9198a1; font: 500 16px var(--mono); }
  .xsv .t { fill: #f0f6fc; font: 700 22px var(--sans); }
  .xsv .m { fill: #e6edf3; font: 500 17px var(--mono); }
  .xsv .k { font: 600 14px var(--mono); letter-spacing: .14em; text-transform: uppercase; }
  .xsv .big { fill: #f0f6fc; font: 800 92px var(--display); }
  .xsv .card { fill: #161b22e8; stroke: #3d444d; stroke-width: 1.5; }
  .xsv .ln { fill: none; stroke: #656c76; stroke-width: 2.5; stroke-linecap: round; stroke-linejoin: round; }
  .xsv .dash { stroke-dasharray: 10 8; }
  .xsv .pk { opacity: 0; }
  .xsv [data-s] { opacity: .2; transition: opacity .45s, filter .45s; }
  .xsv [data-s].x { opacity: 0; }
  .xsv [data-s].on { opacity: 1; }
  .xsv [data-s].on.now { filter: drop-shadow(0 0 10px color-mix(in srgb, var(--hc, #f0f6fc) 33%, transparent)); }
  .xcap { position: absolute; left: 110px; right: 110px; top: 1006px; display: flex; flex-wrap: wrap; align-items: center; gap: 10px; font: 500 20px/1.3 var(--mono); color: #9198a1; opacity: 0; }
  .xcap b { color: #f0f6fc; font-weight: 600; margin-right: 4px; }
  .xcap span { padding: 6px 12px; border-radius: 99px; border: 1.5px solid #3d444d; background: #161b22; font-size: 16px; color: #c9d1d9; white-space: nowrap; }
  .active .xcap { animation: rise .7s cubic-bezier(.2,.9,.2,1) both 1.2s; }
  .dtr, .gap, .otb, .whg, .asb { --lg: #79c0ff; }
  .whg .slide-head, .dtr .slide-head { top: 66px; }
  .whg .slide-head h2, .dtr .slide-head h2 { font-size: 84px; line-height: .98; }
  /* --- OpenTelemetry: runs stream spans to your collector (stepped; data-step 0..3) --- */
  .otx { --lg: #79c0ff; }
  .otx .slide-head h2 { font-size: 96px; }
  .otx .otx-v { opacity: 0; transition: opacity .45s; }
  .otx .otx-v.on { opacity: 1; }
  .otx .otx-ok { fill: #79c0ff; font-size: 15px; }
  .otx .otx-src { font-size: 15px; transition: fill .45s; }
  .otx .otx-row.live .otx-src { fill: #79c0ff; }
  .otx .otx-row.live > rect.card { stroke: #4493f8; }
  .otx .otx-chip { fill: #0d1117; stroke: #3d444d; stroke-width: 1.5; }
  .otx .otx-chipt { font-size: 15px; }
  .otx .otx-loc { stroke-width: 2; stroke-dasharray: 4 6; }
  .otx .otx-way { stroke: #3d444d; stroke-width: 2; stroke-dasharray: 4 8; opacity: .5; transition: stroke .45s, opacity .45s; }
  .otx .otx-way.live { stroke: #4493f8; stroke-width: 3; stroke-dasharray: none; opacity: 1; }
  .otx .otx-way.cut { stroke: #ffa657; stroke-width: 2.5; stroke-dasharray: 10 8; opacity: .8; }
  .otx .otx-wire { font-size: 15px; }
  .otx .otx-mine { stroke: #4493f8; stroke-dasharray: 12 8; }
  .otx .otx-colb { fill: color-mix(in srgb, #4493f8 12%, #0d1117); stroke: #4493f8; stroke-width: 2.5; transition: stroke .45s; }
  .otx[data-step="0"] .otx-col, .otx[data-step="0"] .otx-out { opacity: .35; }
  .otx[data-step="3"] .otx-colb { stroke: #ffa657; stroke-dasharray: 10 8; fill: #161b22; }
  .otx[data-step="3"] .otx-col .t { text-decoration: line-through; fill: #9198a1; }
  .otx .otx-col, .otx .otx-out { transition: opacity .45s; }
  .otx .otx-down { fill: #ffa657; font: 700 18px var(--mono); }
  .otx[data-step="2"] .otx-alert { stroke: #ffa657; }
  .otx .otx-cfg2 { font-size: 16px; }
  .otx .otx-pk { opacity: 0; }
  .otx .otx-x { fill: #ffa657; font: 800 30px var(--sans); opacity: 0; transition: opacity .3s; }
  .otx-say { position: absolute; left: 110px; right: 110px; top: 1004px; margin: 0; font: 600 30px/1.25 var(--sans); color: #f0f6fc; opacity: 0; }
  .active .otx-say { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .9s; }
  .gap .slide-head h2 { font-size: 100px; }
  .xsv .ttl { transform-box: fill-box; transform-origin: left center; }
  .xsv .mrp-c { fill: #e6edf3; font: 500 22px var(--mono); }
  .xsv .mrp-t { fill: #f0f6fc; font: 700 36px var(--sans); }
  .xsv .mrp-m { fill: #e6edf3; font: 500 22px var(--mono); }
  /* --- github-app-permissions: five illustrative requests, each stopped by the one scope ring that refuses it --- */
  .gpr { --lg: #79c0ff; }
  .gpr .slide-head h2 { font-size: 80px; }
  .xsv .gpr-ring { fill: #161b2299; stroke: #3d444d; stroke-width: 2; stroke-dasharray: 10 8; transition: stroke .4s, filter .4s; }
  .xsv .gpr-ring.hit { stroke: #db6d28; stroke-dasharray: none; filter: drop-shadow(0 0 12px #db6d2866); }
  .xsv .gpr-core .gpr-ring { fill: #0d1117; }
  .xsv .gpr-core .gpr-ring.hit { stroke: #4493f8; fill: #4493f814; filter: drop-shadow(0 0 14px #4493f866); }
  .xsv .gpr-rl { fill: #9198a1; transition: fill .4s; }
  .xsv .gpr-rl.hit { fill: #ffa657; }
  .xsv .gpr-core .gpr-rl.hit { fill: #79c0ff; }
  .xsv .gpr-tag { opacity: 0; transition: opacity .4s; }
  .xsv .hit .gpr-tag, .xsv .gpr-rl.hit .gpr-tag { opacity: 1; }
  .xsv .gpr-cw { opacity: 0; transition: opacity .5s .5s; }
  .xsv .gpr-core.hit .gpr-cw { opacity: 1; }
  .xsv .gpr-rq { fill: #e6edf3; font: 500 22px var(--mono); }
  .xsv .gpr-v { font: 600 19px var(--mono); }
  .xsv .gpr-row.on:not(.now) { opacity: .5; }
  .xsv .gpr-ln { fill: none; stroke-width: 3; stroke-linecap: round; stroke-dasharray: 1; stroke-dashoffset: 1; transition: stroke-dashoffset .8s cubic-bezier(.4, 0, .2, 1); }
  .xsv .on .gpr-ln { stroke-dashoffset: 0; }
  .xsv .gpr-dot { opacity: 0; transition: opacity .3s .7s; }
  .xsv .on .gpr-dot { opacity: 1; }
  .xsv .gpr-pk.on:not(.now) { opacity: .45; }
  @media (prefers-reduced-motion: reduce) { .xsv .gpr-ln, .xsv .gpr-dot, .xsv .gpr-cw { transition: none; } }
  /* --- operator-owned infrastructure: every generated job moves from GitHub-hosted to your self-hosted runners --- */
  .oin { --lg: #79c0ff; }
  .oin .slide-head h2 { font-size: 80px; }
  .xsv .oin-e { fill: #ffa657; font: 500 19px var(--mono); }
  .xsv .oin-hz { fill: #db6d280a; stroke: #db6d28; stroke-width: 2; stroke-dasharray: 12 10; transition: opacity .5s; }
  .xsv .oin-hz.empty { opacity: .45; }
  .xsv .oin-wall { fill: #4493f80a; stroke: #4493f8; stroke-width: 2; stroke-dasharray: 12 10; transition: filter .5s; }
  .xsv .oin-wall.hold { stroke-dasharray: none; filter: drop-shadow(0 0 12px #4493f855); }
  .xsv .oin-job { transition: transform .7s cubic-bezier(.2, .8, .2, 1); }
  .xsv .oin-job rect { fill: #161b22; stroke: #db6d28; stroke-width: 2; stroke-dasharray: 8 6; transition: stroke .4s, filter .4s; }
  .xsv .oin-job.yo { transform: translateX(420px); }
  .xsv .oin-job.yo rect { stroke: #4493f8; stroke-dasharray: none; }
  .xsv .oin-job.bad rect { filter: drop-shadow(0 0 10px #db6d2899); }
  .xsv .oin-jn { fill: #e6edf3; font: 600 20px var(--mono); }
  .xsv .oin-jr { font: 500 17px var(--mono); transition: opacity .4s; }
  .xsv .oin-ho { fill: #ffa657; }
  .xsv .oin-yo { fill: #79c0ff; opacity: 0; }
  .xsv .oin-job.yo .oin-ho { opacity: 0; }
  .xsv .oin-job.yo .oin-yo { opacity: 1; }
  .xsv .oin-n { transition: fill .4s; }
  .oin-cap[hidden] { display: none; }

  /* --- infrastructure as code (iac-): triage.md → triage.lock.yml, one blue accent --- */
  .iac { --lg: #79c0ff; }
  .iac .slide-head h2 { font-size: 64px; line-height: 1; }
  .xsv .iac-s { fill: #e6edf3; font: 500 18px var(--mono); }
  .xsv .iac-c { fill: #e6edf3; font: 500 15px var(--mono); }
  .xsv .iac-d { fill: #9198a1; font: 500 16px var(--mono); }
  .xsv .iac-hl { stroke-width: 1.5; }
  .xsv .iac-row { fill: #161b22e8; stroke-width: 2; }
  .xsv .iac-lock { transition: stroke .45s; }
  .xsv .iac-lock.on { stroke: #79c0ff; stroke-width: 2; }
  .xsv .iac-wire { stroke-width: 2.5; stroke-dasharray: 1; stroke-dashoffset: 1; }
  .xsv .iac-wire.on { stroke-dashoffset: 0; transition: opacity .45s, stroke-dashoffset .6s cubic-bezier(.2, .8, .2, 1); }
  .xsv .iac-ch { fill: #656c76; font: 600 20px var(--mono); }
  .xsv .iac-job rect { fill: #0d1117; stroke: #3d444d; stroke-width: 1.5; transition: stroke .4s, fill .4s; }
  .xsv .iac-job text { fill: #656c76; font: 600 15px var(--mono); transition: fill .4s; }
  .xsv .iac-job.on rect { stroke: #79c0ff; fill: #79c0ff22; }
  .xsv .iac-job.on text { fill: #f0f6fc; }
  .iac-cap { opacity: 0; transition: opacity .45s; }
  .active .iac-cap { animation: none; }
  .iac-cap.on { opacity: 1; }
  .iac-cap b { color: #79c0ff; }
  @media (prefers-reduced-motion: reduce) { .xsv .iac-wire.on, .xsv .iac-lock, .xsv .iac-job rect, .xsv .iac-job text, .iac-cap { transition: none; } }
  .motion-off .xsv .iac-wire.on, .motion-off .iac-cap { transition: none; }

  /* --- first commit to GA (measured history) --- */
  .hist-tiles { position: absolute; left: 110px; top: 300px; width: 640px; display: grid; grid-template-columns: 1fr 1fr; gap: 18px 22px; }
  .hist-tile { border-left: 4px solid var(--c); padding: 6px 0 6px 20px; opacity: 0; }
  .active .hist-tile { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 110ms + 400ms); }
  .hist-tile b { display: block; font: 700 60px/1 var(--mono); color: var(--c); font-variant-numeric: tabular-nums; }
  .hist-tile span { display: block; margin-top: 8px; font-size: 26px; font-variation-settings: "wght" 650, "wdth" var(--wdth); color: #f0f6fc; }
  .hist-tile small { display: block; margin-top: 4px; font: 500 17px/1.2 var(--mono); color: #9198a1; }
  .hist-splits { position: absolute; left: 110px; top: 800px; width: 640px; display: flex; flex-direction: column; gap: 26px; opacity: 0; }
  .active .hist-splits { animation: rise .8s cubic-bezier(.2,.9,.2,1) both 1.2s; }
  .hist-split-t { font: 600 18px/1 var(--mono); letter-spacing: .12em; text-transform: uppercase; color: #9198a1; }
  .hist-split-bar { display: flex; height: 18px; margin: 12px 0 10px; border-radius: 9px; overflow: hidden; gap: 3px; }
  .hist-split-l { display: flex; gap: 24px; font-size: 20px; color: #c9d1d9; }
  .hist-split-l em { font: 700 20px var(--mono); font-style: normal; color: var(--c); }
  .hist-legend { position: absolute; left: 790px; top: 1012px; width: 1110px; display: flex; flex-wrap: wrap; gap: 10px 26px; opacity: 0; }
  .active .hist-legend { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .3s; }
  .hist-legend span { font: 600 17px/1 var(--mono); color: #ffffffd0; white-space: nowrap; display: flex; align-items: center; gap: 10px; }
  .hist-legend span::before { content: ""; width: 16px; height: 16px; border-radius: 3px; background: var(--c); }
  .hist-legend span.ln::before { height: 4px; border-radius: 2px; }
  .hist-svg { position: absolute; left: 760px; top: 340px; width: 1150px; height: 700px; overflow: visible; font-family: var(--sans); }
  .hist-grid { stroke: #ffffff12; stroke-width: 1; }
  .hist-axis { stroke: #ffffff40; stroke-width: 2; }
  .hist-ax { fill: #9198a1; font: 500 17px var(--mono); }
  .hist-ax-l { fill: #c9d1d9; }
  .hist-yr { fill: #f0f6fc; font: 700 18px var(--mono); }
  .hist-b-copilot { fill: #ab7df8; } .hist-b-bot { fill: #e2c5ff; } .hist-b-other { fill: #8b949e; }
  .hist-b-human { fill: #4493f8; } .hist-b-none { fill: #ab7df84d; }
  .hist-loc { fill: none; stroke: #f0f6fc; stroke-width: 5; stroke-linejoin: round; stroke-linecap: round; filter: drop-shadow(0 0 10px #0d111788); }
  .hist-loc-dot { fill: #f0f6fc; filter: drop-shadow(0 0 10px #f0f6fc55); }
  .hist-head { stroke: #f0f6fc55; stroke-width: 2; stroke-dasharray: 4 6; }
  .hist-flag { opacity: 0; transition: opacity .5s; }
  .hist-flag.on { opacity: 1; }
  .hist-flag line { stroke: var(--c); stroke-width: 2; stroke-dasharray: 6 6; }
  .hist-flag circle { fill: var(--c); stroke: #0d1117; stroke-width: 3; }
  .hist-fl { fill: var(--c); font: 700 22px var(--sans); }
  .hist-fd { fill: #9198a1; font: 500 16px var(--mono); }
  /* --- road to GA (measured, aw.history) --- */
  .rtg-vis { position: absolute; left: 0; top: 300px; }
  .rtg-act { position: absolute; right: 110px; top: 128px; }
  .rtg-foot { position: absolute; left: 110px; right: 110px; bottom: 54px; display: flex; justify-content: space-between; gap: 40px; font: 500 18px/1.3 var(--mono); color: #9198a1; opacity: 0; }
  .active .rtg-foot { animation: rise .8s cubic-bezier(.2,.9,.2,1) both .6s; }
  .rtg-foot kbd { font: 600 16px/1 var(--mono); padding: 3px 8px; border: 1px solid #ffffff30; border-radius: 6px; color: #f0f6fc; }
  .rtg-bar { position: absolute; left: 110px; right: 110px; top: 970px; height: 4px; border-radius: 2px; background: #ffffff14; overflow: hidden; }
  .rtg-bar i { display: block; height: 100%; width: 100%; background: #4493f8; transform-origin: left; transform: scaleX(0); }
  /* --- how PRs land (measured distributions) --- */
  .land-panels { position: absolute; left: 110px; top: 290px; width: 1700px; display: flex; gap: 100px; }
  .land-panel { width: 800px; opacity: 0; }
  .active .land-panel { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 160ms + 300ms); }
  .land-t { font: 600 20px/1 var(--mono); letter-spacing: .12em; text-transform: uppercase; color: #9198a1; }
  .land-big { display: flex; align-items: baseline; gap: 18px; margin: 12px 0 6px; }
  .land-big b { font: 700 64px/1 var(--mono); color: #f0f6fc; font-variant-numeric: tabular-nums; }
  .land-big span { font-size: 22px; color: #c9d1d9; }
  .land-svg { display: block; width: 800px; height: 470px; overflow: visible; font-family: var(--sans); }
  .land-med { display: flex; flex-wrap: wrap; gap: 8px 22px; margin-top: 6px; font-size: 19px; color: #c9d1d9; }
  .land-med-t { width: 100%; font: 600 16px/1 var(--mono); letter-spacing: .12em; text-transform: uppercase; color: #9198a1; }
  .land-med em { font: 700 19px var(--mono); font-style: normal; color: var(--c); }
  .land-med span:nth-child(5) em { color: #c3a6f9; }
  .land-legend.hist-legend { left: 110px; top: 1000px; width: auto; }
  .evo-main, .evo-side { position: absolute; top: 280px; opacity: 0; }
  .evo-main { left: 110px; width: 1060px; }
  .evo-side { left: 1250px; width: 560px; }
  .active .evo-main, .active .evo-side { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 160ms + 300ms); }
  .evo-svg { display: block; width: 100%; height: 440px; overflow: visible; font-family: var(--sans); }
  .evo-main .hist-legend { position: static; width: auto; margin-top: 4px; opacity: 1; animation: none; }
  .evo-wf { fill: none; stroke: #f0f6fc; stroke-width: 5; stroke-linejoin: round; stroke-linecap: round; filter: drop-shadow(0 0 10px #0d111788); }
  .evo-wf-dot { fill: #f0f6fc; filter: drop-shadow(0 0 10px #f0f6fc55); }
  .evo-ax-r { fill: #c9d1d9; }
  .evo-med { fill: #f0f6fc; font: 700 17px var(--mono); }
  .evo-side .evo-svg { margin-top: 34px; }
  .evo-sx { font-size: 14px; }
  .evo-facts { position: absolute; left: 110px; top: 880px; width: 1700px; display: grid; grid-template-columns: repeat(5, 1fr); gap: 26px; }
  .evo-fact { border-left: 4px solid var(--c); padding: 4px 0 4px 18px; opacity: 0; }
  .active .evo-fact { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 140ms + 1.4s); }
  .evo-fact b { display: block; font: 700 40px/1 var(--mono); color: var(--c); white-space: nowrap; }
  .evo-fact span { display: block; margin-top: 8px; font-size: 19px; line-height: 1.25; color: #c9d1d9; }
  .psc-hd { fill: #9198a1; font: 600 15px var(--mono); letter-spacing: .12em; }
  .psc-c { font: 600 20px var(--mono); opacity: 0; transition: opacity .35s; }
  .psc-c.on { opacity: 1; } .psc-c.i { fill: #d29922; } .psc-c.a { fill: #79c0ff; } .psc-c.r { fill: #d2a8ff; } .psc-c.f { fill: #ff7b72; } .psc-c.n { fill: #9198a1; }
  .psc-v { text-anchor: end; font-weight: 700; } .psc-v.k { fill: #3fb950; filter: drop-shadow(0 0 6px #3fb95099); }
  .psc-m { width: 1360px; }
  .lsm-card > i { display: block; font: 700 17px var(--mono); font-style: normal; letter-spacing: .14em; color: var(--c); }
  .rcm-fm { font: 500 21px/1.5 var(--mono); white-space: pre; color: #c9d1d9; background: #161b22; border: 1px solid #30363d; border-radius: 10px; padding: 10px 16px; }
  .rcm-fm .k { color: #ff7b72; } .rcm-fm .v { color: #a5d6ff; }
  .rcm-wins { position: absolute; left: 110px; top: 878px; width: 1700px; display: grid; grid-template-columns: repeat(6, 1fr); gap: 22px; }
  .rcm-wins > div { border-left: 4px solid #79c0ff; padding: 4px 0 4px 16px; opacity: 0; }
  .active .rcm-wins > div { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 140ms + 1.2s); }
  .rcm-wins b { display: block; font: 700 22px/1.15 var(--mono); white-space: nowrap; color: #f0f6fc; }
  .rcm-wins span { display: block; margin-top: 6px; font-size: 18px; line-height: 1.3; color: #c9d1d9; }
  .rcx .slide-head h2 { font-size: 84px; line-height: .95; --lg: #79c0ff; }
  .rcx-code, .rcx-thread { position: absolute; top: 318px; width: 830px; height: 580px; box-sizing: border-box; border: 1px solid #30363d; border-radius: 16px; background: #0d1117e6; }
  .rcx-code { left: 110px; padding: 0 28px 20px; }
  .rcx-thread { left: 980px; padding: 18px 28px 20px; display: flex; flex-direction: column; gap: 12px; }
  .rcx-tab { margin: 0 -28px 18px; padding: 12px 28px; border-bottom: 1px solid #30363d; font: 600 17px var(--mono); color: #9198a1; }
  .rcx-line { display: inline-block; padding: 6px 18px; border: 2px solid #4493f8; border-radius: 10px; background: #4493f814; font: 700 40px/1.2 var(--mono); color: #e6edf3; }
  .rcx-line .k { color: #9198a1; } .rcx-line .v { color: #79c0ff; }
  .rcx-arrow { margin: 14px 0 8px; font: 600 15px var(--mono); letter-spacing: .14em; color: #9198a1; opacity: 0; transition: opacity .4s; }
  .rcx-code.on .rcx-arrow { opacity: 1; }
  .rcx-row { display: grid; grid-template-columns: 136px 1fr; gap: 14px; margin-bottom: 8px; padding: 7px 0 7px 14px; border-left: 4px solid #30363d; opacity: 0; transform: translateY(12px); transition: opacity .45s, transform .45s cubic-bezier(.2,.9,.2,1), border-color .3s; }
  .rcx-row.on { opacity: .55; transform: none; }
  .rcx-row.hl, .rcx-code.all .rcx-row { opacity: 1; }
  .rcx-row.hl { border-left-color: #4493f8; }
  .rcx-row > b { font: 700 16px/1.7 var(--mono); letter-spacing: .12em; color: #79c0ff; }
  .rcx-row > div { font: 500 19px/1.4 var(--mono); color: #e6edf3; overflow-wrap: anywhere; }
  .rcx-row code { font: 500 18px/1.4 var(--mono); white-space: nowrap; color: #a5d6ff; }
  .rcx-row em { display: block; margin-top: 3px; font: italic 400 19px/1.3 var(--sans); color: #9198a1; }
  .rcx-th { display: flex; justify-content: space-between; font: 600 15px var(--mono); letter-spacing: .12em; color: #9198a1; }
  .rcx-tally { color: #79c0ff; }
  .rcx-msg { display: flex; align-items: flex-start; gap: 14px; font-size: 22px; color: #e6edf3; transition: opacity .4s; }
  .rcx-msg .b { flex: 1; padding: 10px 16px; border: 1px solid #30363d; border-radius: 10px; background: #161b22; transition: border-color .3s, background .3s; }
  .rcx-msg b { font-family: var(--mono); color: #79c0ff; }
  .rcx-meta { display: flex; gap: 10px; margin-top: 8px; min-height: 26px; }
  .rcx-ev, .rcx-tag { padding: 1px 10px; border-radius: 999px; font: 600 15px/1.5 var(--mono); opacity: 0; transition: opacity .4s; }
  .rcx-ev { border: 1px solid #30363d; color: #9198a1; }
  .rcx-thread.on .rcx-ev, .rcx-msg.out .rcx-tag, .rcx-msg.win .rcx-tag { opacity: 1; }
  .rcx-tag { border: 1px dashed #db6d28; color: #ffa657; }
  .rcx-msg.out { opacity: .5; }
  .rcx-msg.out.hl { opacity: 1; }
  .rcx-msg.out .b { border-style: dashed; border-color: #db6d28; }
  .rcx-msg.out .t { color: #9198a1; text-decoration: line-through 2px #ffa657; }
  .rcx-msg.win .b { border: 2px solid #4493f8; background: #4493f81a; }
  .rcx-msg.win .rcx-tag { border: 1px solid #4493f8; background: #4493f833; color: #f0f6fc; }
  .rcx-av, .rcx-gear { width: 48px; height: 48px; flex: none; border-radius: 50%; border: 2px solid #30363d; box-sizing: border-box; }
  .rcx-gear { display: grid; place-items: center; font-size: 22px; background: #4493f81f; color: #79c0ff; border-color: #4493f8; }
  .rcx-msg.bot .b { background: #0d1117; color: #c9d1d9; }
  .rcx-msg.bot u { color: #79c0ff; }
  .rcx-react { align-self: flex-start; margin: -4px 0 0 62px; padding: 2px 14px; border: 1px solid #4493f8; border-radius: 999px; background: #4493f81f; font-size: 19px; color: #e6edf3; }
  .rcx-react, .rcx-msg.bot, .rcx-foot { opacity: 0; transform: translateY(10px); transition: opacity .45s, transform .45s cubic-bezier(.2,.9,.2,1); }
  .rcx-react.on, .rcx-msg.bot.on, .rcx-foot.on { opacity: 1; transform: none; }
  .rcx-foot { position: absolute; left: 110px; top: 928px; width: 1700px; padding: 6px 0 6px 18px; border-left: 4px solid #4493f8; font-size: 25px; color: #c9d1d9; }
  .rcx-foot code { font-family: var(--mono); color: #79c0ff; }
  .lsm-board { position: absolute; left: 110px; top: 280px; width: 1100px; }
  .lsm-svg { display: block; width: 1100px; height: 600px; overflow: visible; }
  .lsm-n rect { fill: #161b22; stroke: #30363d; stroke-width: 2; transition: fill .35s, stroke .35s; }
  .lsm-n text { fill: #c9d1d9; font: 600 20px var(--mono); text-anchor: middle; }
  .lsm-n.seen rect { stroke: #8b949e; }
  .lsm-n.on rect { fill: #79c0ff26; stroke: #79c0ff; stroke-width: 3; filter: drop-shadow(0 0 10px #79c0ff55); }
  .lsm-n.on text { fill: #f0f6fc; }
  .lsm-e { fill: none; stroke-width: 3; opacity: .45; transition: opacity .35s, stroke-width .35s; }
  .lsm-e.a { stroke: #ab7df8; } .lsm-e.h { stroke: #4493f8; } .lsm-e.x { stroke: #db6d28; stroke-dasharray: 10 8; }
  .lsm-e.seen { opacity: .8; } .lsm-e.hot { opacity: 1; stroke-width: 5; }
  .lsm-el { font: 600 19px var(--mono); opacity: .6; transition: opacity .35s; }
  .lsm-el.a { fill: #d2a8ff; } .lsm-el.h { fill: #79c0ff; } .lsm-el.x { fill: #ffa657; }
  .lsm-el.hot, .lsm-el.seen { opacity: 1; }
  .lsm-no { opacity: 0; transition: opacity .3s; }
  .lsm-no.on { opacity: 1; }
  .lsm-no circle { fill: #db6d2833; stroke: #db6d28; stroke-width: 3; } .lsm-no path { stroke: #ffa657; stroke-width: 4; stroke-linecap: round; }
  .lsm-no text { fill: #ffa657; font: 600 18px var(--mono); text-anchor: middle; }
  .lsm-who { opacity: 0; transition: opacity .3s; }
  .lsm-who > g { display: none; } .lsm-who.a > .a, .lsm-who.d > .d, .lsm-who.m > .m { display: inline; }
  .lsm-who .ring { fill: #0d1117; stroke: #4493f8; stroke-width: 3; }
  .lsm-cap { margin-top: 6px; min-height: 40px; padding: 10px 18px; border-left: 4px solid #30363d; font-size: 23px; color: #e6edf3; opacity: 0; transition: opacity .3s; }
  .lsm-cap.on { opacity: 1; } .lsm-cap.a { border-left-color: #ab7df8; } .lsm-cap.h { border-left-color: #4493f8; } .lsm-cap.x { border-left-color: #db6d28; color: #ffa657; }
  .lsm-card { position: absolute; left: 1260px; top: var(--y); width: 550px; box-sizing: border-box; padding: 20px 24px; border: 2px solid color-mix(in srgb, var(--c) 55%, transparent); border-top-width: 6px; border-radius: 18px; background: #0d1117e6; opacity: 0; }
  .active .lsm-card { animation: rise .8s cubic-bezier(.2,.9,.2,1) both calc(var(--i) * 160ms + .5s); }
  .lsm-card .rcm-fm { margin-top: 12px; font-size: 17px; }
  .lsm-t { display: flex; gap: 14px; align-items: flex-start; margin-top: 14px; }
  .lsm-t .m { flex: none; width: 34px; height: 34px; border-radius: 50%; display: grid; place-items: center; font: 700 20px var(--mono); }
  .lsm-t.y .m { background: #4493f833; color: #79c0ff; border: 2px solid #4493f8; } .lsm-t.n .m { background: #db6d2833; color: #ffa657; border: 2px solid #db6d28; }
  .lsm-t b { display: block; font-size: 22px; color: #f0f6fc; } .lsm-t span { display: block; font-size: 18px; color: #9198a1; }
  .lsm-wins { top: 962px; grid-template-columns: repeat(3, 1fr); }
  .lsm-wins b { display: inline; } .lsm-wins span { display: inline; margin: 0 0 0 10px; }
  .ist-n rect { fill: #161b22; stroke: #30363d; stroke-width: 2; transition: fill .35s, stroke .35s; }
  .ist-n .nm { fill: #c9d1d9; font: 600 20px var(--mono); text-anchor: middle; }
  .ist-n .ct { fill: #8b949e; font: 500 14px var(--mono); text-anchor: middle; letter-spacing: .04em; }
  .ist-n .ist-g { color: #8b949e; transition: color .35s; }
  .ist-n.seen rect { stroke: #8b949e; } .ist-n.seen .ist-g { color: #79c0ff; }
  .ist-n.on rect { fill: #79c0ff26; stroke: #79c0ff; stroke-width: 3; filter: drop-shadow(0 0 10px #79c0ff55); }
  .ist-n.on .nm { fill: #f0f6fc; } .ist-n.on .ist-g { color: #79c0ff; }
  .ist-zone { fill: #8b949e; font: 700 16px var(--mono); letter-spacing: .18em; }
  .ist-div { fill: none; stroke: #484f58; stroke-width: 2; stroke-dasharray: 6 8; }
  .ist-note { fill: #8b949e; font: 500 15px var(--mono); text-anchor: middle; }
  .ist-e { fill: none; stroke-width: 3; opacity: .45; transition: opacity .35s, stroke-width .35s; }
  .ist-e.a { stroke: #ab7df8; } .ist-e.g { stroke: #4493f8; } .ist-e.x { stroke: #db6d28; stroke-dasharray: 10 8; }
  .ist-e.seen { opacity: .8; } .ist-e.hot { opacity: 1; stroke-width: 5; }
  .ist-el { font: 600 19px var(--mono); opacity: .6; transition: opacity .35s; }
  .ist-el.a { fill: #d2a8ff; } .ist-el.g { fill: #79c0ff; } .ist-el.x { fill: #ffa657; }
  .ist-el.hot, .ist-el.seen { opacity: 1; }
  .ist-no, .ist-trg { opacity: 0; transition: opacity .3s; }
  .ist-no.on, .ist-trg.on { opacity: 1; }
  .ist-no circle { fill: #db6d2833; stroke: #db6d28; stroke-width: 3; } .ist-no path { stroke: #ffa657; stroke-width: 4; stroke-linecap: round; }
  .ist-no text { fill: #ffa657; font: 600 18px var(--mono); text-anchor: end; }
  .ist-trg rect { fill: #0d1117; stroke: #ab7df8; stroke-width: 2; } .ist-trg text { fill: #d2a8ff; font: 600 16px var(--mono); text-anchor: middle; }
  .ist-who { opacity: 0; transition: opacity .3s; }
  .ist-who > g { display: none; } .ist-who.a > .a, .ist-who.g > .g, .ist-who.m > .m { display: inline; }
  .ist-who .ring { fill: #0d1117; stroke: #4493f8; stroke-width: 3; }
  .ist-o { margin-top: 14px; }
  .ist-o b { display: block; font: 600 19px var(--mono); color: #79c0ff; } .ist-o span { display: block; margin-top: 2px; font-size: 18px; color: #9198a1; }
  @media (prefers-reduced-motion: reduce) { *, *::before, *::after { animation-duration: .001s !important; animation-iteration-count: 1 !important; } }
  `;

  // ---------- helpers ----------
  // h, letters and resetIndex come from runtime.js; the deck's own CSS above is injected by CracktroDeck.create.
  const { h, s: svgElement, letters, resetIndex, font, stepper, aw } = window.CracktroDeck;
  // Some diagrams fill an SVG group across several loops; assemble those groups from nodes without parsing markup.
  const groupStart = Symbol("groupStart");
  const endGroup = Symbol("endGroup");
  const startGroup = element => ({ [groupStart]: element });
  const deckChildren = (...values) => {
    const root = document.createDocumentFragment(),
      stack = [root];
    for (const value of values.flat(Infinity)) {
      if (value == null || value === "" || value === false) continue;
      if (value === endGroup) {
        if (stack.length === 1) throw new Error("Unmatched diagram group end");
        stack.pop();
      } else if (value[groupStart]) {
        const element = value[groupStart];
        stack.at(-1).append(element);
        stack.push(element);
      } else if (value instanceof DocumentFragment) {
        stack.at(-1).append(...Array.from(value.childNodes, node => node.cloneNode(true)));
      } else {
        stack.at(-1).append(value instanceof Node && value.parentNode ? value.cloneNode(true) : value);
      }
    }
    if (stack.length !== 1) throw new Error("Unclosed diagram group");
    return Array.from(root.childNodes);
  };
  const glyph = (paths, attrs) =>
    svgElement(
      "svg",
      { viewBox: "0 0 24 24", ...attrs },
      paths.map(d => svgElement("path", { d }))
    );

  // Agentic workflow nodes show a coding agent from the runtime engine picker, one per slide. The layout sets
  // `engines: random` (<meta name="cracktro-engines">), so it draws a seeded engine to show engine diversity.
  // Nodes for the Copilot coding agent itself (assignee, PR author) keep ico("copilot").

  // Engine brand colours and Octicon paths (OCTI) come from the runtime kit; see CracktroDeck.aw in runtime.d.ts.
  const { brand: agBrand, fg: agFg, avatarStyle: agAvatar, icons: OCTI } = aw;
  const agentDisc = name => {
    const { bg, ring } = agBrand(name);
    return { fill: bg, ...(ring ? { stroke: ring, "stroke-width": 2 } : {}) };
  };
  const highlightSvg = (text, pattern, style) => {
    const children = [];
    let offset = 0;
    for (const match of text.matchAll(pattern)) {
      children.push(text.slice(offset, match.index), svgElement("tspan", { class: style(match[0]) }, match[0]));
      offset = match.index + match[0].length;
    }
    children.push(text.slice(offset));
    return children;
  };
  // A metric for a .dhm-k strip under a data slide: big number, then a name and a note (string or [nodes]).
  const kpi = (n, name, what, cls = "") => h("div", {}, h("b", { class: cls }, n), h("span", {}, h("i", {}, name), h("br"), ...[what].flat()));

  // Primer Octicons (© GitHub, Inc., MIT license), drawn into canvases as Path2D.
  // Keys are the octicon name plus the grid size its path is drawn on.
  const OCTICONS = {
    "circle-slash-16": "M8 0a8 8 0 1 1 0 16A8 8 0 0 1 8 0ZM3.965 13.096a6.5 6.5 0 0 0 9.131-9.131ZM1.5 8a6.474 6.474 0 0 0 1.404 4.035l9.131-9.131A6.499 6.499 0 0 0 1.5 8Z",
    "gear-24":
      "M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0Zm-1.5 0a2.5 2.5 0 1 0-5 0 2.5 2.5 0 0 0 5 0ZM12 1c.266 0 .532.009.797.028.763.055 1.345.617 1.512 1.304l.352 1.45c.019.078.09.171.225.221.247.089.49.19.728.302.13.061.246.044.315.002l1.275-.776c.603-.368 1.411-.353 1.99.147.402.349.78.726 1.128 1.129.501.578.515 1.386.147 1.99l-.776 1.274c-.042.069-.058.185.002.315.112.238.213.481.303.728.048.135.142.205.22.225l1.45.352c.687.167 1.249.749 1.303 1.512.038.531.038 1.063 0 1.594-.054.763-.616 1.345-1.303 1.512l-1.45.352c-.078.019-.171.09-.221.225-.089.248-.19.491-.302.728-.061.13-.044.246-.002.315l.776 1.275c.368.603.353 1.411-.147 1.99-.349.402-.726.78-1.129 1.128-.578.501-1.386.515-1.99.147l-1.274-.776c-.069-.042-.185-.058-.314.002a8.606 8.606 0 0 1-.729.303c-.135.048-.205.142-.225.22l-.352 1.45c-.167.687-.749 1.249-1.512 1.303-.531.038-1.063.038-1.594 0-.763-.054-1.345-.616-1.512-1.303l-.352-1.45c-.019-.078-.09-.171-.225-.221a8.138 8.138 0 0 1-.728-.302c-.13-.061-.246-.044-.315-.002l-1.275.776c-.603.368-1.411.353-1.99-.147-.402-.349-.78-.726-1.128-1.129-.501-.578-.515-1.386-.147-1.99l.776-1.274c.042-.069.058-.185-.002-.314a8.606 8.606 0 0 1-.303-.729c-.048-.135-.142-.205-.22-.225l-1.45-.352c-.687-.167-1.249-.749-1.304-1.512a11.158 11.158 0 0 1 0-1.594c.055-.763.617-1.345 1.304-1.512l1.45-.352c.078-.019.171-.09.221-.225.089-.248.19-.491.302-.728.061-.13.044-.246.002-.315l-.776-1.275c-.368-.603-.353-1.411.147-1.99.349-.402.726-.78 1.129-1.128.578-.501 1.386-.515 1.99-.147l1.274.776c.069.042.185.058.315-.002.238-.112.481-.213.728-.303.135-.048.205-.142.225-.22l.352-1.45c.167-.687.749-1.249 1.512-1.304C11.466 1.01 11.732 1 12 1Zm-.69 1.525c-.055.004-.135.05-.161.161l-.353 1.45a1.832 1.832 0 0 1-1.172 1.277 7.147 7.147 0 0 0-.6.249 1.833 1.833 0 0 1-1.734-.074l-1.274-.776c-.098-.06-.186-.036-.228 0a9.774 9.774 0 0 0-.976.976c-.036.042-.06.131 0 .228l.776 1.274c.314.529.342 1.18.074 1.734a7.147 7.147 0 0 0-.249.6 1.831 1.831 0 0 1-1.278 1.173l-1.45.351c-.11.027-.156.107-.16.162a9.63 9.63 0 0 0 0 1.38c.004.055.05.135.161.161l1.45.353a1.832 1.832 0 0 1 1.277 1.172c.074.204.157.404.249.6.268.553.24 1.204-.074 1.733l-.776 1.275c-.06.098-.036.186 0 .228.301.348.628.675.976.976.042.036.131.06.228 0l1.274-.776a1.83 1.83 0 0 1 1.734-.075c.196.093.396.176.6.25a1.831 1.831 0 0 1 1.173 1.278l.351 1.45c.027.11.107.156.162.16a9.63 9.63 0 0 0 1.38 0c.055-.004.135-.05.161-.161l.353-1.45a1.834 1.834 0 0 1 1.172-1.278 6.82 6.82 0 0 0 .6-.248 1.831 1.831 0 0 1 1.733.074l1.275.776c.098.06.186.036.228 0 .348-.301.675-.628.976-.976.036-.042.06-.131 0-.228l-.776-1.275a1.834 1.834 0 0 1-.075-1.733c.093-.196.176-.396.25-.6a1.831 1.831 0 0 1 1.278-1.173l1.45-.351c.11-.027.156-.107.16-.162a9.63 9.63 0 0 0 0-1.38c-.004-.055-.05-.135-.161-.161l-1.45-.353c-.626-.152-1.08-.625-1.278-1.172a6.576 6.576 0 0 0-.248-.6 1.833 1.833 0 0 1 .074-1.734l.776-1.274c.06-.098.036-.186 0-.228a9.774 9.774 0 0 0-.976-.976c-.042-.036-.131-.06-.228 0l-1.275.776a1.831 1.831 0 0 1-1.733.074 6.88 6.88 0 0 0-.6-.249 1.835 1.835 0 0 1-1.173-1.278l-.351-1.45c-.027-.11-.107-.156-.162-.16a9.63 9.63 0 0 0-1.38 0Z",
    "globe-16":
      "M8 0a8 8 0 1 1 0 16A8 8 0 0 1 8 0ZM5.78 8.75a9.64 9.64 0 0 0 1.363 4.177c.255.426.542.832.857 1.215.245-.296.551-.705.857-1.215A9.64 9.64 0 0 0 10.22 8.75Zm4.44-1.5a9.64 9.64 0 0 0-1.363-4.177c-.307-.51-.612-.919-.857-1.215a9.927 9.927 0 0 0-.857 1.215A9.64 9.64 0 0 0 5.78 7.25Zm-5.944 1.5H1.543a6.507 6.507 0 0 0 4.666 5.5c-.123-.181-.24-.365-.352-.552-.715-1.192-1.437-2.874-1.581-4.948Zm-2.733-1.5h2.733c.144-2.074.866-3.756 1.58-4.948.12-.197.237-.381.353-.552a6.507 6.507 0 0 0-4.666 5.5Zm10.181 1.5c-.144 2.074-.866 3.756-1.58 4.948-.12.197-.237.381-.353.552a6.507 6.507 0 0 0 4.666-5.5Zm2.733-1.5a6.507 6.507 0 0 0-4.666-5.5c.123.181.24.365.353.552.714 1.192 1.436 2.874 1.58 4.948Z",
    "north-star-16":
      "M8.5.75a.75.75 0 0 0-1.5 0v5.19L4.391 3.33a.75.75 0 1 0-1.06 1.061L5.939 7H.75a.75.75 0 0 0 0 1.5h5.19l-2.61 2.609a.75.75 0 1 0 1.061 1.06L7 9.561v5.189a.75.75 0 0 0 1.5 0V9.56l2.609 2.61a.75.75 0 1 0 1.06-1.061L9.561 8.5h5.189a.75.75 0 0 0 0-1.5H9.56l2.61-2.609a.75.75 0 0 0-1.061-1.06L8.5 5.939V.75Z",
    "organization-16":
      "M1.75 16A1.75 1.75 0 0 1 0 14.25V1.75C0 .784.784 0 1.75 0h8.5C11.216 0 12 .784 12 1.75v12.5c0 .085-.006.168-.018.25h2.268a.25.25 0 0 0 .25-.25V8.285a.25.25 0 0 0-.111-.208l-1.055-.703a.749.749 0 1 1 .832-1.248l1.055.703c.487.325.779.871.779 1.456v5.965A1.75 1.75 0 0 1 14.25 16h-3.5a.766.766 0 0 1-.197-.026c-.099.017-.2.026-.303.026h-3a.75.75 0 0 1-.75-.75V14h-1v1.25a.75.75 0 0 1-.75.75Zm-.25-1.75c0 .138.112.25.25.25H4v-1.25a.75.75 0 0 1 .75-.75h2.5a.75.75 0 0 1 .75.75v1.25h2.25a.25.25 0 0 0 .25-.25V1.75a.25.25 0 0 0-.25-.25h-8.5a.25.25 0 0 0-.25.25ZM3.75 6h.5a.75.75 0 0 1 0 1.5h-.5a.75.75 0 0 1 0-1.5ZM3 3.75A.75.75 0 0 1 3.75 3h.5a.75.75 0 0 1 0 1.5h-.5A.75.75 0 0 1 3 3.75Zm4 3A.75.75 0 0 1 7.75 6h.5a.75.75 0 0 1 0 1.5h-.5A.75.75 0 0 1 7 6.75ZM7.75 3h.5a.75.75 0 0 1 0 1.5h-.5a.75.75 0 0 1 0-1.5ZM3 9.75A.75.75 0 0 1 3.75 9h.5a.75.75 0 0 1 0 1.5h-.5A.75.75 0 0 1 3 9.75ZM7.75 9h.5a.75.75 0 0 1 0 1.5h-.5a.75.75 0 0 1 0-1.5Z",
    "repo-16":
      "M2 2.5A2.5 2.5 0 0 1 4.5 0h8.75a.75.75 0 0 1 .75.75v12.5a.75.75 0 0 1-.75.75h-2.5a.75.75 0 0 1 0-1.5h1.75v-2h-8a1 1 0 0 0-.714 1.7.75.75 0 1 1-1.072 1.05A2.495 2.495 0 0 1 2 11.5Zm10.5-1h-8a1 1 0 0 0-1 1v6.708A2.486 2.486 0 0 1 4.5 9h8ZM5 12.25a.25.25 0 0 1 .25-.25h3.5a.25.25 0 0 1 .25.25v3.25a.25.25 0 0 1-.4.2l-1.45-1.087a.249.249 0 0 0-.3 0L5.4 15.7a.25.25 0 0 1-.4-.2Z",
    "workflow-16":
      "M0 1.75C0 .784.784 0 1.75 0h3.5C6.216 0 7 .784 7 1.75v3.5A1.75 1.75 0 0 1 5.25 7H4v4a1 1 0 0 0 1 1h4v-1.25C9 9.784 9.784 9 10.75 9h3.5c.966 0 1.75.784 1.75 1.75v3.5A1.75 1.75 0 0 1 14.25 16h-3.5A1.75 1.75 0 0 1 9 14.25v-.75H5A2.5 2.5 0 0 1 2.5 11V7h-.75A1.75 1.75 0 0 1 0 5.25Zm1.75-.25a.25.25 0 0 0-.25.25v3.5c0 .138.112.25.25.25h3.5a.25.25 0 0 0 .25-.25v-3.5a.25.25 0 0 0-.25-.25Zm9 9a.25.25 0 0 0-.25.25v3.5c0 .138.112.25.25.25h3.5a.25.25 0 0 0 .25-.25v-3.5a.25.25 0 0 0-.25-.25Z",
  };
  const octPaths = {};
  const octicon = (ctx, name, x, y, size, color) => {
    const n = +name.slice(name.lastIndexOf("-") + 1),
      p = (octPaths[name] ??= new Path2D(OCTICONS[name]));
    ctx.save();
    ctx.translate(x - size / 2, y - size / 2);
    ctx.scale(size / n, size / n);
    ctx.fillStyle = color;
    ctx.fill(p);
    ctx.restore();
  };

  // Primer Octicons (© GitHub, Inc., MIT license) for the value slides as [grid, ...paths]; the shared OCTI table is CracktroDeck.aw.icons
  const VALUE_ICONS = {
    pr: [
      24,
      "M16 19.25a3.25 3.25 0 1 1 6.5 0 3.25 3.25 0 0 1-6.5 0Zm-14.5 0a3.25 3.25 0 1 1 6.5 0 3.25 3.25 0 0 1-6.5 0Zm0-14.5a3.25 3.25 0 1 1 6.5 0 3.25 3.25 0 0 1-6.5 0ZM4.75 3a1.75 1.75 0 1 0 .001 3.501A1.75 1.75 0 0 0 4.75 3Zm0 14.5a1.75 1.75 0 1 0 .001 3.501A1.75 1.75 0 0 0 4.75 17.5Zm14.5 0a1.75 1.75 0 1 0 .001 3.501 1.75 1.75 0 0 0-.001-3.501Z",
      "M13.405 1.72a.75.75 0 0 1 0 1.06L12.185 4h4.065A3.75 3.75 0 0 1 20 7.75v8.75a.75.75 0 0 1-1.5 0V7.75a2.25 2.25 0 0 0-2.25-2.25h-4.064l1.22 1.22a.75.75 0 0 1-1.061 1.06l-2.5-2.5a.75.75 0 0 1 0-1.06l2.5-2.5a.75.75 0 0 1 1.06 0ZM4.75 7.25A.75.75 0 0 1 5.5 8v8A.75.75 0 0 1 4 16V8a.75.75 0 0 1 .75-.75Z",
    ],
    merge: [
      16,
      "M5.45 5.154A4.25 4.25 0 0 0 9.25 7.5h1.378a2.251 2.251 0 1 1 0 1.5H9.25A5.734 5.734 0 0 1 5 7.123v3.505a2.25 2.25 0 1 1-1.5 0V5.372a2.25 2.25 0 1 1 1.95-.218ZM4.25 13.5a.75.75 0 1 0 0 1.5.75.75 0 0 0 0-1.5Zm8.5-4.5a.75.75 0 1 0 0-1.5.75.75 0 0 0 0 1.5ZM5 3.25a.75.75 0 1 0 0 .005V3.25Z",
    ],
    copilot: [
      24,
      "M23.922 16.992c-.861 1.495-5.859 5.023-11.922 5.023-6.063 0-11.061-3.528-11.922-5.023A.641.641 0 0 1 0 16.736v-2.869a.841.841 0 0 1 .053-.22c.372-.935 1.347-2.292 2.605-2.656.167-.429.414-1.055.644-1.517a10.195 10.195 0 0 1-.052-1.086c0-1.331.282-2.499 1.132-3.368.397-.406.89-.717 1.474-.952 1.399-1.136 3.392-2.093 6.122-2.093 2.731 0 4.767.957 6.166 2.093.584.235 1.077.546 1.474.952.85.869 1.132 2.037 1.132 3.368 0 .368-.014.733-.052 1.086.23.462.477 1.088.644 1.517 1.258.364 2.233 1.721 2.605 2.656a.832.832 0 0 1 .053.22v2.869a.641.641 0 0 1-.078.256ZM12.172 11h-.344a4.323 4.323 0 0 1-.355.508C10.703 12.455 9.555 13 7.965 13c-1.725 0-2.989-.359-3.782-1.259a2.005 2.005 0 0 1-.085-.104L4 11.741v6.585c1.435.779 4.514 2.179 8 2.179 3.486 0 6.565-1.4 8-2.179v-6.585l-.098-.104s-.033.045-.085.104c-.793.9-2.057 1.259-3.782 1.259-1.59 0-2.738-.545-3.508-1.492a4.323 4.323 0 0 1-.355-.508h-.016.016Zm.641-2.935c.136 1.057.403 1.913.878 2.497.442.544 1.134.938 2.344.938 1.573 0 2.292-.337 2.657-.751.384-.435.558-1.15.558-2.361 0-1.14-.243-1.847-.705-2.319-.477-.488-1.319-.862-2.824-1.025-1.487-.161-2.192.138-2.533.529-.269.307-.437.808-.438 1.578v.021c0 .265.021.562.063.893Zm-1.626 0c.042-.331.063-.628.063-.894v-.02c-.001-.77-.169-1.271-.438-1.578-.341-.391-1.046-.69-2.533-.529-1.505.163-2.347.537-2.824 1.025-.462.472-.705 1.179-.705 2.319 0 1.211.175 1.926.558 2.361.365.414 1.084.751 2.657.751 1.21 0 1.902-.394 2.344-.938.475-.584.742-1.44.878-2.497Z",
      "M14.5 14.25a1 1 0 0 1 1 1v2a1 1 0 0 1-2 0v-2a1 1 0 0 1 1-1Zm-5 0a1 1 0 0 1 1 1v2a1 1 0 0 1-2 0v-2a1 1 0 0 1 1-1Z",
    ],
    shield: [
      24,
      "M16.53 9.78a.75.75 0 0 0-1.06-1.06L11 13.19l-1.97-1.97a.75.75 0 0 0-1.06 1.06l2.5 2.5a.75.75 0 0 0 1.06 0l5-5Z",
      "m12.54.637 8.25 2.675A1.75 1.75 0 0 1 22 4.976V10c0 6.19-3.771 10.704-9.401 12.83a1.704 1.704 0 0 1-1.198 0C5.77 20.705 2 16.19 2 10V4.976c0-.758.489-1.43 1.21-1.664L11.46.637a1.748 1.748 0 0 1 1.08 0Zm-.617 1.426-8.25 2.676a.249.249 0 0 0-.173.237V10c0 5.46 3.28 9.483 8.43 11.426a.199.199 0 0 0 .14 0C17.22 19.483 20.5 15.461 20.5 10V4.976a.25.25 0 0 0-.173-.237l-8.25-2.676a.253.253 0 0 0-.154 0Z",
    ],
    calendar: [
      24,
      "M6.75 0a.75.75 0 0 1 .75.75V3h9V.75a.75.75 0 0 1 1.5 0V3h2.75c.966 0 1.75.784 1.75 1.75v16a1.75 1.75 0 0 1-1.75 1.75H3.25a1.75 1.75 0 0 1-1.75-1.75v-16C1.5 3.784 2.284 3 3.25 3H6V.75A.75.75 0 0 1 6.75 0ZM21 9.5H3v11.25c0 .138.112.25.25.25h17.5a.25.25 0 0 0 .25-.25Zm-17.75-5a.25.25 0 0 0-.25.25V8h18V4.75a.25.25 0 0 0-.25-.25Z",
    ],
  };
  // An inline SVG or the same paths scaled and centered within a larger diagram.
  const valueIcon = (name, cls) => {
    const [n, ...d] = VALUE_ICONS[name],
      s = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    s.setAttribute("viewBox", `0 0 ${n} ${n}`);
    if (cls) s.setAttribute("class", cls);
    s.replaceChildren(...deckChildren(d.map(p => svgElement("path", { d: String(p) }))));
    return s;
  };
  const valueGlyph = (name, x, y, size, cls) => {
    const [n, ...d] = VALUE_ICONS[name];
    return svgElement(
      "g",
      { class: String(cls), transform: "translate(" + String((x - size / 2).toFixed(1)) + " " + String((y - size / 2).toFixed(1)) + ") scale(" + String((size / n).toFixed(4)) + ")" },
      ...deckChildren(d.map(p => svgElement("path", { d: String(p) })))
    );
  };

  // Repo widget: repo octicon, name and star count. Shows the snapshot default; on the published https page it
  // fetches the live count once per repo by numeric id (no owner handle in source) and keeps the default on failure.
  const REPO_API = "https://api.github.com/repositories/";
  const repoStars = new Map();
  const fmtStars = n => (n >= 1e4 ? `${Math.round(n / 1e3)}k` : n >= 1e3 ? `${(n / 1e3).toFixed(1)}k` : `${n}`);
  const repoWidget = (id, name, stars, cls) => {
    const svg = n => {
      const s = document.createElementNS("http://www.w3.org/2000/svg", "svg");
      s.setAttribute("viewBox", "0 0 24 24");
      s.replaceChildren(...deckChildren(OCTI[n].map(d => svgElement("path", { d: String(d) }))));
      return s;
    };
    const count = h("b", {}, fmtStars(stars));
    const el = h("div", { class: `rw ${cls}`, title: "GitHub stars" }, svg("repo"), h("span", {}, name), h("i", {}, svg("star"), count));
    const load = () => {
      if (location.protocol !== "https:" || typeof fetch !== "function") return;
      if (!repoStars.has(id))
        repoStars.set(
          id,
          fetch(REPO_API + id)
            .then(r => (r.ok ? r.json() : null))
            .then(j => (j && Number.isFinite(j.stargazers_count) ? j.stargazers_count : null))
            .catch(() => null)
        );
      repoStars.get(id).then(n => {
        if (n === null) return;
        count.textContent = fmtStars(n);
        el.classList.add("live");
      });
    };
    return { el, load };
  };

  const contextSimulation = (() => {
    const card = (title, description, statLabel) => {
      const stat = h("output", { "aria-label": `${title} ${statLabel}`, "aria-live": "off" }, "–");
      const g = svgElement("g", {});
      return {
        g,
        stat,
        el: h(
          "div",
          { class: "ctx-sim-card" },
          h("header", {}, h("div", {}, h("h3", {}, title), h("p", {}, description)), h("div", { class: "ctx-sim-peak" }, stat, statLabel)),
          svgElement("svg", { class: "ctx-sim-chart", viewBox: "0 0 700 300", "aria-hidden": "true" }, g)
        ),
      };
    };
    const k = n => `${window.CracktroMeasurements.format({ value: Math.round(n) })}k`;
    // Draws grid and axes for turns 1..n against 0..max and returns the scales.
    const plot = (g, n, top, yTitle) => {
      const unit = 10 ** Math.floor(Math.log10(top)) / 5;
      const max = Math.ceil(top / unit) * unit;
      const x = t => 70 + (600 * (t - 0.5)) / n;
      const y = v => 236 - (196 * v) / max;
      g.replaceChildren();
      for (const f of [0, 0.5, 1])
        g.append(svgElement("line", { x1: 70, x2: 670, y1: y(max * f), y2: y(max * f) }), svgElement("text", { x: 60, y: y(max * f) + 6, "text-anchor": "end" }, window.CracktroMeasurements.format({ value: Math.round(max * f) })));
      for (const t of [1, Math.round(n / 2), n]) g.append(svgElement("text", { x: x(t), y: 260, "text-anchor": "middle" }, t));
      g.append(svgElement("text", { x: 0, y: 20 }, yTitle), svgElement("text", { x: 370, y: 292, "text-anchor": "middle" }, "Turn"));
      return { x, y, w: 600 / n, max };
    };
    const line = (values, s, cls) => svgElement("path", { class: cls, d: values.map((v, i) => `${i ? "L" : "M"}${s.x(i + 1)} ${s.y(v)}`).join(" ") });
    const tag = (values, s, cls, text, dy = 0) => svgElement("text", { class: cls, x: s.x(values.length) - 4, y: s.y(values[values.length - 1]) - 12 + dy, "text-anchor": "end" }, text);
    const hbars = (g, rows, max) => {
      g.replaceChildren();
      rows.forEach((row, i) => {
        const y = 40 + i * (220 / rows.length);
        const w = (440 * row.value) / max;
        g.append(
          svgElement("text", { x: 0, y: y + 26 }, row.label),
          svgElement("rect", { class: row.cls, x: 200, y, width: Math.max(2, w), height: 40, rx: 4 }),
          svgElement("text", { class: "v", x: 210 + w, y: y + 28 }, row.text ?? window.CracktroMeasurements.format({ value: Math.round(row.value) }))
        );
      });
    };
    const ctxSlide = ({ id, file, input, label, hint, kicker, title, region, cards, render }) => {
      const inputId = `ctx-${id}-input`;
      const range = h("input", { id: inputId, type: "range", "aria-describedby": `${inputId}-assumptions`, disabled: "" });
      const value = h("b", { class: "ctx-sim-value", "aria-hidden": "true" }, "–");
      const assumptions = h("p", { id: `${inputId}-assumptions`, class: "ctx-sim-assumptions" });
      const tickRow = h("div", { class: "ctx-sim-ticks", "aria-hidden": "true" });
      const status = h("p", { class: "ctx-sim-status", role: "status" });
      const comparison = h("div", { class: "ctx-sim-cards", hidden: "" }, ...cards.map(c => c.el));
      const view = h(
        "div",
        { class: "ctx-sim", role: "region", "aria-label": region },
        h("div", { class: "ctx-sim-control" }, h("div", {}, h("label", { for: inputId }, label), h("p", { "aria-hidden": "true" }, hint)), h("div", {}, range, tickRow), value),
        h("div", { class: "ctx-sim-feedback" }, status, assumptions),
        comparison
      );
      let sim = null;
      let unwire = null;
      const stop = () => {
        const current = sim;
        sim = null;
        unwire?.();
        unwire = null;
        range.disabled = true;
        current?.close();
      };
      const start = async () => {
        stop();
        comparison.hidden = true;
        value.textContent = "–";
        assumptions.textContent = "";
        tickRow.replaceChildren();
        range.style.removeProperty("--ctx-fill");
        status.textContent = "Loading simulation…";
        const fail = error => {
          stop();
          console.error(`${region}:`, error);
          status.textContent = "Could not load the simulation. Reload this slide to try again. If you’re using a local preview, restart its server before reloading.";
          assumptions.textContent = "";
          comparison.hidden = true;
        };
        let current;
        try {
          current = window.CracktroSim.create({
            slide: id,
            name: "context",
            model: new URL(`./sim/${file}.js`, window.location.href).href,
            onError: error => {
              if (sim === current) fail(error);
            },
          });
          sim = current;
          await current.ready;
          if (sim !== current) return;
          unwire = current.control(range, input);
          const min = Number(range.min);
          const max = Number(range.max);
          const stops = Array.from({ length: max - min + 1 }, (_, i) => h("span", {}, max - min > 12 && (min + i) % (max - min > 30 ? 10 : 4) ? "" : String(min + i)));
          tickRow.replaceChildren(...stops);
          let selected;
          current.onFrame(snapshot => {
            if (sim !== current) return;
            if (snapshot.error) {
              fail(snapshot.error);
              return;
            }
            const v = snapshot.inputs[input];
            value.textContent = String(v);
            range.style.setProperty("--ctx-fill", String((v - min) / (max - min)));
            selected?.classList.remove("on");
            selected = stops[v - min];
            selected.classList.add("on");
            const result = render(snapshot.state, v, assumptions);
            comparison.hidden = false;
            range.disabled = false;
            if (status.textContent !== result) status.textContent = result;
          });
        } catch (error) {
          if (!current || sim === current) fail(error);
        }
      };
      return {
        enter: start,
        leave: stop,
        el: h("section", { class: "slide ctx" }, h("div", { class: "slide-head" }, h("div", { class: "kicker" }, kicker), h("h2", {}, letters(title[0]), letters(title[1], "l-grad"))), view),
      };
    };
    return { card, plot, line, tag, hbars, ctxSlide };
  })();

  // Enterprise diagram helpers shared by Distributed tracing, GitHub App permissions,
  // OIDC token broker and Webhook gateway: one SVG, parts that light step by step ([data-s], optional end [data-e]),
  // and packets that travel along [data-p] paths to arrive at that step.
  const xSvg = inner => {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "xsv");
    svg.setAttribute("viewBox", "0 0 1700 700");
    svg.replaceChildren(...deckChildren(inner));
    return svg;
  };
  const xStage = (svg, n, every = 950, hold = 4800, onStep) => {
    const parts = [...svg.querySelectorAll("[data-s]")];
    const ways = [...svg.querySelectorAll("[data-p]")].map(p => {
      const c = document.createElementNS("http://www.w3.org/2000/svg", "circle");
      c.setAttribute("r", 8);
      c.setAttribute("class", "pk");
      c.style.fill = p.dataset.c || "#f0f6fc";
      svg.appendChild(c);
      return { p, c, k: +p.dataset.p, len: 0 };
    });
    let t0 = 0,
      cur = -2,
      held = false;
    const set = k =>
      parts.forEach(q => {
        const s = +q.dataset.s,
          e = q.dataset.e === undefined ? Infinity : +q.dataset.e;
        q.classList.toggle("on", s <= k && k < e);
        q.classList.toggle("now", s === k);
      });
    return {
      enter() {
        t0 = 0;
        cur = -2;
        held = false;
        set(-1);
        ways.forEach(w => (w.c.style.opacity = 0));
      },
      tick(t) {
        if (held) return 0;
        if (!t0) t0 = t;
        const e = (t - t0) % (n * every + hold),
          k = Math.min(n - 1, Math.floor(e / every));
        if (k !== cur) {
          cur = k;
          set(k);
          if (k > 0) onStep?.(k);
        }
        ways.forEach(w => {
          const u = (e - (w.k - 1) * every - every * 0.15) / (every * 0.85),
            on = u >= 0 && u <= 1;
          w.c.style.opacity = on ? 1 : 0;
          if (!on) return;
          w.len ||= w.p.getTotalLength();
          const pt = w.p.getPointAtLength(u * w.len);
          w.c.setAttribute("cx", pt.x);
          w.c.setAttribute("cy", pt.y);
        });
        return e;
      },
      // the last step without travelling packets, held until enter(), for the PDF export
      still() {
        held = true;
        cur = n - 1;
        set(n - 1);
        ways.forEach(w => (w.c.style.opacity = 0));
      },
    };
  };
  // Escape text placed into SVG markup
  const xEsc = s => String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

  const timedStep = (end, paint, reset) => {
    let start, elapsed, held;
    return {
      enter(dir) {
        start = undefined;
        held = dir < 0;
        elapsed = held ? end : 0;
        reset(elapsed);
      },
      steps: () => [elapsed >= end ? 1 : 0, 1],
      onNext() {
        if (elapsed >= end) return false;
        held = true;
        elapsed = end;
        paint(elapsed, true);
        return true;
      },
      onPrev() {
        if (elapsed < end) return false;
        held = true;
        elapsed = 0;
        reset(elapsed);
        return true;
      },
      tick(t) {
        if (held) return;
        start ??= t;
        elapsed = t - start;
        paint(elapsed, false);
      },
    };
  };

  const cycledSteps = (count, lead, interval, cycle, reset, paint) => {
    let start,
      offset,
      lap,
      held,
      step = 0;
    const show = (next, progress, quiet = false) => {
      if (next < step) reset();
      step = next;
      if (step > 0) paint(step - 1, progress, quiet);
    };
    return {
      enter(dir) {
        start = undefined;
        offset = lap = step = 0;
        held = dir < 0;
        reset();
        if (held) show(count, 1, true);
      },
      steps: () => [step, count],
      onNext() {
        if (step >= count) return false;
        if (!held) {
          start = undefined;
          offset = lap * cycle + lead + step * interval;
        }
        show(step + 1, held ? 1 : 0, held);
        return true;
      },
      onPrev() {
        if (!step) return false;
        held = true;
        show(step - 1, 1, true);
        return true;
      },
      tick(t) {
        if (held) return;
        start ??= t;
        const elapsed = t - start + offset;
        const nextLap = Math.floor(elapsed / cycle);
        if (nextLap !== lap) {
          lap = nextLap;
          step = 0;
          reset();
        }
        const phase = ((elapsed % cycle) - lead) / interval;
        const next = Math.max(0, Math.min(count, Math.floor(phase) + 1));
        show(next, Math.min(1, phase - (next - 1)));
      },
    };
  };

  // Polish loop: builder for the Terminal Stylist slide. A daily agent samples user-facing output, files one issue, Copilot ships the fix and the matching card row flips from before to after
  const polishLoop = cfg => {
    const P = cfg.id,
      VW = 1800,
      VH = 600;
    const ico = aw.icon;
    const pill = (x, y, w, label, cls = "") => aw.pill({ x, y, w, label, cls });
    // cfg.ev maps a node id (Sched, Agent, Issue, Copilot, PR, Dev, Merge) to { evidence } for the button it opens
    const ev = id => (cfg.ev && cfg.ev[id]) || {};
    const agent = (id, x, y, w, label) => aw.agent({ id: P + id, x, y, w, label, ...ev(id) });
    const dev = (id, x, y, w, label, who) => aw.developer({ id: P + id, x, y, w, label, avatar: who, cls: "mra-dev", clip: P + "Clip", ...ev(id) });
    const box = (id, x, y, icon, cap = []) => [aw.box({ id: P + id, x, y, icon, ...ev(id) }), cap.map((l, k) => svgElement("text", { class: "pol-cap", x: String(x), y: String(y + 64 + k * 20) }, l))];
    const chip = (cx, y, w, icon, label) => aw.chip({ cx, y, w, icon, label });
    const chips = (y, list) => {
      let x = 586,
        s = [];
      for (const [w, icon, label] of list) {
        s = [s, chip(x + w / 2, y, w, icon, label)];
        x += w + 10;
      }
      return s;
    };
    const L = cfg.labels;
    // [edge id, path, color, label lines, lx, ly, anchor]; g = schedule, p = agents, b = people
    const EDGES = [
      ["e0", "M100 170 H132", "g", [], 0, 0, "start"],
      ["e1", "M540 170 H582", "p", [], 0, 0, "start"],
      ["e2", "M820 196 V298", "p", L.e2, 836, 256, "start"],
      ["e3", "M820 358 V438", "p", L.e3, 836, 404, "start"],
      ["e4", `M${820 + cfg.chipB[0] / 2} 470 H1130 V210`, "p", L.e4, 1146, 300, "start"],
      ["e5", "M1168 170 H1252", "p", L.e5, 1210, 142, "middle"],
      ["e6", "M1466 170 H1580", "p", ["opens PR"], 1523, 142, "middle"],
      ["e7", "M1620 206 V362", "b", ["reviews"], 1636, 290, "start"],
      ["e8", "M1584 400 H1398", "b", ["merges"], 1491, 380, "middle"],
    ];
    const SEQ = [
      ["e0", "Card", 800],
      ["e1", "Agent"],
      ["e2", "Look", 1200],
      ["e3", "Plan", 1200],
      ["e4", "Issue"],
      ["e5", "Copilot"],
      ["e6", "PR"],
      ["e7", "Dev"],
      ["e8", "Merge"],
    ];
    const LANE = { Sched: 0, Card: 0, Agent: 1, Look: 1, Plan: 1, Issue: 2, Copilot: 2, PR: 2, Dev: 2, Merge: 2 };
    const MK = { g: [P + "G", "#9198a1"], b: [P + "B", "#4493f8"], p: [P + "P", "#ab7df8"] };
    let g = [startGroup(svgElement("defs")), aw.avatarClip(`${P}Clip`)];
    for (const [id, col] of Object.values(MK)) g = [g, aw.arrow(id, col)];
    g = [g, endGroup];
    g = [
      g,
      aw.lanes(
        [
          [0, 560, cfg.lanes[0]],
          [560, 1060, cfg.lanes[1]],
          [1060, VW, cfg.lanes[2]],
        ],
        { id: P + "Lane", width: VW, height: VH - 50 }
      ),
    ];
    g = [g, aw.edges(EDGES, { marker: c => MK[c][0], id: x => P + x })];
    g = [g, box("Sched", 64, 170, "calendar", ["daily"])];
    const term = cfg.term ? [0, 1, 2].map(k => svgElement("circle", { class: "pol-dot", cx: String(160 + k * 22), cy: "112", r: "7" })) : "";
    g = [
      g,
      [
        startGroup(svgElement("g", { id: String(P) + "Card" })),
        svgElement("rect", { class: "pol-card", x: "136", y: "82", width: "400", height: "478", rx: "16" }),
        term,
        svgElement("text", { class: "pol-card-t", x: String(cfg.term ? 236 : 156), y: "118" }, cfg.card),
      ],
    ];
    // an "after" line is plain text or [[text, style], ...] segments styled like the real console formatters
    const seg = now => (Array.isArray(now) ? now.map(([t, c]) => svgElement("tspan", { ...(c ? { class: "pol-t-" + String(c) } : {}) }, t)) : now);
    cfg.rows.forEach(([was, now], i) => {
      const y = 168 + i * 100;
      g = [
        g,
        svgElement(
          "g",
          { class: "pol-row", id: String(P) + "Row" + String(i) },
          svgElement("rect", { x: "146", y: String(y - 30), width: "380", height: "84", rx: "10" }),
          svgElement("text", { class: "pol-was", x: "162", y: String(y) }, "− ", was),
          svgElement("text", { class: "pol-now", x: "162", y: String(y + 34) }, ...deckChildren("+ ", seg(now)))
        ),
      ];
    });
    g = [g, endGroup];
    g = [g, agent("Agent", 620, 170, cfg.agentW, cfg.agent)];
    g = [g, svgElement("g", { class: "fm-out pol-chip", id: String(P) + "Look" }, ...deckChildren(chips(330, cfg.chipsA)))];
    g = [g, svgElement("g", { class: "fm-out pol-chip", id: String(P) + "Plan" }, ...deckChildren(chip(820, 470, ...cfg.chipB)))];
    g = [g, [[box("Issue", 1130, 170, "issue"), agent("Copilot", 1290, 170, 170, "Copilot")], box("PR", 1620, 170, "pr")]];
    g = [g, [dev("Dev", 1620, 400, 200, cfg.dev[0], cfg.dev[1]), box("Merge", 1360, 400, "merge")]];
    g = [
      g,
      svgElement(
        "g",
        { class: "pol-ship", id: String(P) + "Ship" },
        svgElement(
          "text",
          { class: "pol-ship-m", x: "1180", y: "500" },
          "Copilot PR · ",
          svgElement("tspan", { class: "pol-add", id: String(P) + "ShipA" }),
          " ",
          svgElement("tspan", { class: "pol-del", id: String(P) + "ShipD" }),
          " · merged"
        ),
        svgElement("text", { class: "pol-ship-t", x: "1180", y: "540", id: String(P) + "ShipT" })
      ),
    ];
    g = [g, svgElement("circle", { class: "fm-dot mra-dot", r: "8" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg pol-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.setAttribute("role", "img");
    svg.setAttribute("aria-label", cfg.aria);
    svg.style.setProperty("--c", "#79c0ff");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + P + id);
    const fmt = (v, d) => window.CracktroMeasurements.format({ value: v, digits: d });
    const nums = cfg.stats.map(([, sfx]) => h("div", { class: "ct-num" }, "0" + sfx));
    const stats = h("div", { class: "ct-stats" }, ...cfg.stats.map(([, , lab], i) => h("div", { class: "ct-stat", style: "--a:#79c0ff;--b:#79c0ff" }, nums[i], h("div", { class: "ct-lab" }, lab))));
    const count = f => nums.forEach((n, i) => (n.textContent = fmt(cfg.stats[i][0] * f, cfg.stats[i][3] || 0) + cfg.stats[i][1]));
    const pick = c => {
      const i = c % cfg.rows.length,
        [, , title, add, del] = cfg.rows[i];
      svg.querySelectorAll(".pol-row.pick").forEach(r => r.classList.remove("pick"));
      $("Row" + i).classList.add("pick");
      $("ShipA").textContent = "+" + add;
      $("ShipD").textContent = "−" + del;
      $("ShipT").textContent = title;
      return $("Row" + i);
    };
    // fixed rows stay fixed for the rest of the visit, so the card fills up with after lines
    const fix = c => {
      const row = pick(c);
      row.classList.remove("pick");
      row.classList.add("fix");
      $("Ship").classList.add("on");
    };
    // animations off: the whole loop at once, every row fixed, the still example's pull request in the ship caption
    const still = () => {
      svg.querySelectorAll(".fm-wire.hot").forEach(w => w.classList.remove("hot"));
      ["Sched", ...SEQ.map(s => s[1])].forEach(flow.light);
      cfg.rows.forEach((_, i) => i !== cfg.still && fix(i));
      fix(cfg.still);
      svg.querySelector(".fm-dot").style.opacity = 0;
      count(1);
    };
    // ids are prefixed with P: steps and lanes name them unprefixed
    const flow = aw.process({
      svg,
      seq: SEQ,
      start: 700,
      step: 1000,
      hold: 2600,
      first: "Sched",
      resolve: id => P + id,
      lane: Object.fromEntries(Object.entries(LANE).map(([k, v]) => [P + k, v])),
      lanePrefix: P + "Lane",
      clear: ["on", "hot", "pick"],
      colour: p => MK[p.classList[1]][1],
      pop: n => sfx.pop(n),
      still,
      onFrame: e => count(aw.ease(Math.min(1, Math.max(0, (e - 600) / 2200)))),
      onCycle: c => {
        if (c % cfg.rows.length === 0) svg.querySelectorAll(".fix").forEach(x => x.classList.remove("fix"));
      },
      onArrive: (k, nid, c) => {
        if (nid === "Card") pick(c);
        if (nid === "Merge") fix(c);
      },
    });
    return {
      svg,
      stats,
      enter() {
        flow.reset();
        svg.querySelectorAll(".fix").forEach(x => x.classList.remove("fix"));
        count(0);
      },
      tick: flow.tick,
    };
  };

  // ---------- workflow prompts ----------
  // First user message of the Copilot session whose PR created each slide's workflow.
  // [workflow, abridged line, full first user message]; the line opens the full prompt in a phone-style dialog.
  const PROMPTS = {
    "Pull Request Review²": [
      "pr-sous-chef",
      "Create a PR that adds a new scheduled agentic workflow, pr-sous-chef, which is in charge of finishing the PR … runs every 15min",
      'Create a PR that adds a new scheduled agentic workflow, pr-sous-chef, which is in charge of finishing the PR up to a state where the maintainer should\nInvestigate.\n\nThe pr-sous-chef runs every 15min uses copilot gpt-mini size models\n\n- skip if no PR opened (non-draft)\n- skip PRs that have checks/actions running on the branch\n- skip if the last comment is from pr-sous-chef itself\n\nNudges:\n- update PR branch if possible\n- if the PR has pull request review comments that are still active or not commented, nudge copilot to work on the by posting "@copilot review all comments"\n- implement any other strategy to move PR forward\n\nGuidance:\n- Use subagent to process individual PR\n- maximize token efficiency',
    ],
    "Daily Improvers": [
      "duplicate-code-detector",
      "Add agentic workflow that uses Serena MCP docker … to analyze the changes in commits to main and detect duplicated code.",
      "Add agentic workflow that uses Serena MCP docker (using container feature) to analyze the changes in commits to main and detect duplicated code.",
    ],
    "At 128 factories, a person still makes every merge": [
      "repo-factory",
      "create a factory that researches this repo daily, dispatches issues to coding agents, reviews and finishes PRs, and dreams up improvements",
      "create a factory that researches this repository every day, files scoped issues, dispatches up to three at a time to coding agents on weekdays, reviews and finishes the pull requests, and lets a Dreamer propose one reversible improvement at a time for a maintainer to approve.",
    ],
    "Merge fast, unslop daily": [
      "jsweep",
      "Create a JavaScript unbloater daily agent that focuses on cleaning one .cjs file per day. Call it jsweep … just cleaner leaner code",
      'Create a JavaScript unbloater daily agent that focuses on cleaning one .cjs file per day. Call it jsweep"\n\nThe agent is an expert at creating and maintaining solid, simple JavaScript (commonjs)\n\n- use cache and timestamps to find the next .cjs to cleanup\n\nPrincipals:\n\n- determines if the file runs in github-script context or node.js context. Expert in actions/github-script\n- always increase testing when cleaning\n- remove try/catch unless the exception is handled with control flow. Let errors bubble up otherwise.\n- leverage spread operators, map, reduce, lambda syntax, ?. operator\n- do not change logic, just cleaner leaner code\n\nProvides a pull request with label "unbloat" and title "[jsweep] "',
    ],
    "Issue Monster": [
      "issue-monster",
      '"Issue Monster" is the Cookie Monster of issues. It eats them and is always hungry for more … uses assign-to-agent',
      '"Issue Monster" is the Cookie Monster of issues. It eats them and is always hungry for more.\n\nThis agent runs on a 1h schedule.\n- goes back to sleep if a pull request it created is still opened\n- looks for any recent issues labelled with "issue monster"\n- always prioritize fresh issues\n- if an issue already has a PR opened, skip\n- add a comment to the issue why it was picked\n- uses assign-to-agent to assign an agent to an issue\n\nThis agent handles issues one by one, and always looks for the best issue to assign to the agent.\n\n- use skip-if-match to efficiently skip runs when no issues are available',
    ],
    "Query · Ask · Grow": [
      "daily-otel-instrumentation-advisor",
      "Create a daily agentic workflows that reviews the open telemetry instrumentation in the JavaScript code and suggests 1 improvement…",
      "Create a daily agentic workflows that reviews the open telemetry instrumentation in the JavaScript code and suggests 1 improvement to provide a better otel. Use best judgement from a DevOps perspective.\nUse Claude. Create issue.",
    ],
    "Instrument · Debug · Repeat": [
      "go-logger",
      "Create an agentic workflow that adds logging calls to the .go files - maximum 5 files per pull request…",
      'Create an agentic workflow that adds logging calls to the .go files\n- maximum 5 files per pull request\n- declare logger in file if needed\n- ignore test files\n- use logger instructions from AGENTS.md\n- make sure the argument do not compute anything to avoid side effects\n- use best judgment to generate meaningful logging messages\n\nTriggers on workflow_dispatch or daily. Creates a pull request with changes, title prefix "[log] "',
    ],
    "Mine · Refine · Apply": [
      "linter-miner",
      "Create a PR that adds daily a agentic workflow that mines the sergo repo memory to generate new Go linters in the pkg/linters pkg",
      "Create a PR that adds daily a agentic workflow that mines the sergo repo memory to generate new Go linters in the pkg/linters pkg\n\n- mine sergo or other discussions or devise new linter to help with common errors in the repo\n- use subagents for research, use idnexers",
    ],
    "Explore · Reuse · Lint": [
      "sergo",
      "add a new agentic workload, sergo, the serena go expert … picks a static analysis strategy using the serena tools (cached 50% reuse, 50% new)",
      "add a new agentic workload , sergo, the serena go expert\n\nSergo, is the ultimate expert in golang, code quality and the Serena MCP (Language service protocol expert)\n\nruns daily\n\nuses serena\n\nscans the list of tools in serena\n\ndetects and reports changes in the tools list of any (use cache)\n\npicks a static analysis strategy using the serena tools (cached 50% reuse, 50% new)\n\nexplain strategy\n\nruns a deep research using strategy and serena to generate 1-3 improvements agentic tasks\n\ntrack success in cache\n\ncreate discussion",
    ],
    "Semantic clustering": [
      "semantic-function-refactor",
      "Generate an agentic workflow that clusters functions semantically by name and tries to refactor similar functionalities.",
      "Generate an agentic workflow that clusters functions semantically by name and tries to refactor similar functionalities.\n\n- imports Serena.md\n- enables github tool\n- uses Claude\n- has edit tool\n- bash *\n\n- only works on.go file.\n\nThe agent starts by collecting all the function names per file, then it tries to cluster them.\n\nThe functions should have been organized as 1 file per feature (file is named after the gesture). Look for outliers of that rule.\n\nAfter that, use Serena and reasoning to detect potential duplicates and suggest fixes.",
    ],
    "Go Fan": [
      "go-fan",
      'The "go fan" is an agentic workflow that runs daily and does a deep review of the usage of a go module … by the project.',
      'The "go fan" is an agentic workflow that runs daily and does a deep review of the usage of a go module régence by the project.\n\n- picks a go module (use cache to circle through each module in round robin)\n- generate a summary of the usage pattern of this module by researching its github repo (also focus on recent features), save it under specs/mods folder\n- do a deep review of the usages of this module in the go code and identify potential better usage or improvements\n- do a general review of the code to identify if other better use of the module are available.\n\nUse Serena MCP, cache memory.',
    ],
    "Spec-driven testing": [
      "spec-extractor",
      "Create a PR that add multiple agentic workflows to maintain the compiler codebase through specification extraction, … and enforcement.",
      "Create a PR that add multiple agentic workflows to maintain the compiler codebase through specification extraction, maintenance and enforcement.\n\nThere should be a a specification extractor, maintainer for each Go package. The README.md of each package becomes the specification.\n\nThe specification agent should extract the most important elements of each package. Use cache-memory for round robin. Use w3c-spec-writer agent and copilot. Creates a PR with changes.\n\nThe specification enforcement agent should generate and maintain a test suite for the specification. It is minimally allow to read the source code and should rely on the specification. Use cache-memory for round robin. Use Claude. Creates a PR with changes.\n\nThe specification librarian does a all-specification daily review and looks for in inconsistencies. Creates issue if fixes are needed.\n\nCreate a plan and execute.\n- all generated outputs should have a common label",
    ],
    "Docs that heal": [
      "daily-doc-updater",
      "Generate an agentic workflow that runs daily and update docs with features from the last 24h",
      "Generate an agentic workflow that runs daily and update docs with features from the last 24h\n\n- scan merged PRs and code changes from the last 24h\n- summarize features added, removed, modified\n- for each missing docs feature, update docs following the documenation instructions (tell LLM to load th instructions file)",
    ],
    "Hunt · Falsify · Fix": ["daily-vulnhunter-scan", "Create a daily agentic workflow that runs capitalone/VulnHunter on the sandbox", "Create a daily agentic workflow that runs capitalone/VulnHunter on the sandbox"],
    "Chaos PR Bundle Fuzzer": [
      "chaos-pr-bundle-fuzzer",
      "Create an agentic workflow that runs every 4 hours and create pull requests with branch prefix chaos/ … test … git changes bundling",
      'Create an agentic workflow that runs every 4 hours and create pull requests with branch prefix chaos/\n\nThe purpose of this agent is to test the implementation of safe- output create-pull-request git changes bundling. To do so, the agent should generate "agent personas" that will execute a scenario, do file changes and git operations, then eventually call create-pull-request. The goal is to explore and test the robustness of the gh-aw infrastructure to generate and package git patches/bundles.\n\n- max 5 PRs per round, expires in 4h\n- avoid .github/workflows and protected files\n- use cache memory to remember strategies, also use fuzziness and random strategies\n- focus on small changes, size testing is not a goal\n- add a note in the description that this PR is a test\n- label with "test-in-progress"',
    ],
    "Speech To Agent": [
      "dictation-prompt",
      "Create an agentic workflow … generates a dictation prompt … designed to rephrase text generated by text-to-speech recognition",
      "Create an agentic workflow that runs on workflow dispatch and generates a dictation prompt.\n\nThe prompt is designed to rephrase text generated by text-to-speech recognition and optimize it for the context of this repository.\n\n- scan the repository and extract a 100 words glossary specific to the project, on top of known technical terms for software engineering. Provide glossary in prompt (no descriptions)\n- fix ambiguous sentences by correcting the terminology to use the glossary or technical/software development.\n- rephrase the tone to create a planning Agentic prompt that will be used on GitHub copilot agentic tasks.\n\nWrite results in a pull request to .github/instructions/dictation.instructions.md",
    ],
    "Instructions Janitor": [
      "instructions-janitor",
      'Create an agentic workflow "instructions janitor" that runs daily … analyzes the documentation changes since the latest release',
      'Create an agentic workflow "instructions janitor" that runs daily.\n\nThe goal of the agent is to maintain the github-agentic-workflows*.instructions.md file up to date.\n\nThe agent analyzes the documentation changes since the latest release and make sure that the instructions are up to date.\n\nThe agent uses the best known prompting style and strategy to provide an optimized instructions file for agents. Smaller changes are better, avoid too many examples.',
    ],
  };
  function withPrompt(s) {
    const ls = [...(s.el.querySelector("h2")?.querySelectorAll(".line") ?? [])];
    const p =
      PROMPTS[
        ls
          .map(l => l.textContent)
          .join("")
          .replace(/\s+/g, " ")
          .trim()
      ];
    if (!p) return s;
    s.el.append(h("div", { class: "awp" }, h("button", { type: "button", "aria-haspopup": "dialog", "aria-keyshortcuts": "P", title: "Show the full prompt (P)", onclick: () => openPrompt(...p) }, "/agentic-workflows"), p[1]));
    const onKey = s.onKey;
    s.onKey = e => (e.key === "p" || e.key === "P" ? (openPrompt(...p), true) : onKey?.call(s, e));
    return s;
  }
  // Full-screen phone (GitHub app) dialog showing the full prompt (CracktroDeck.phone).
  function openPrompt(wf, _, full) {
    CracktroDeck.phone({ title: wf, subtitle: "Copilot session", chip: "/agentic-workflows", message: full, reply: { name: "Copilot", text: `Started work on ${wf}…` }, label: "Original prompt" });
  }

  // ---------- band themes ----------
  // One theme per band, applied uniformly to its header and every slide in it (slides set none of these):
  //   base   background fill (keep it near black so the light slide text stays above 12:1)
  //   pal    four glow colours drifting over the base
  //   grid   rgb + minor/major line alpha; ang = grid angle (radians); cell = minor grid step (px at 1920x1080)
  //   accent header colours (heading gradient runs accent[0] → accent[2]); light, for contrast on the base
  //   red    the full-screen red wash (security)
  //   light  soft grey concept band: dark text and chrome (body.light), no grid, no glow
  //   music  synth `music` key played on every slide of the band; prog = semitone shift per slide, cycled along the band
  const THEME = {
    intro: { base: [6, 24, 14], pal: ["#0fbf3e", "#08872b", "#104c35", "#0a241b"], grid: [95, 237, 131, 0.03, 0.075], ang: Math.PI / 12, cell: 32, accent: ["#5fed83", "#0fbf3e", "#aff5b4", "#08872b"], music: "title", prog: [0] },
    // Title and Agentic Workflows: one GitHub brand green look, grid tilted 15°.
    platform: {
      base: [6, 24, 14],
      pal: ["#0fbf3e", "#08872b", "#104c35", "#0a241b"],
      grid: [95, 237, 131, 0.03, 0.075],
      ang: Math.PI / 12,
      cell: 32,
      accent: ["#5fed83", "#0fbf3e", "#aff5b4", "#08872b"],
      music: "platform",
      prog: [0, 5, 7, 2, -3],
    },
    // Security: the red wash, grid turned 45°, a dark drone and alarm.
    security: {
      base: [16, 2, 4],
      pal: ["#5e0e11", "#33070a", "#7a1718", "#290709"],
      grid: [255, 225, 220, 0.03, 0.075],
      ang: Math.PI / 4,
      cell: 32,
      accent: ["#ff7b72", "#da3633", "#ffc1ba", "#ffa198"],
      red: true,
      music: "security",
      prog: [0, -2, 1, -1, 3],
    },
    // Factory mindset: a concept slide, plain soft grey with no grid (light), rhythmic machinery.
    mindset: aw.conceptTheme({ ang: -Math.PI / 12, accent: ["#ffa657", "#bd561d", "#ffdfb6", "#f0883e"], music: "factory" }),
    // Human agent processes: dark blueprint blue, straight grid, a looping sequencer over a heartbeat.
    process: {
      base: [3, 10, 24],
      pal: ["#06285e", "#082048", "#03122c", "#0b3166"],
      grid: [170, 210, 255, 0.018, 0.045],
      ang: 0,
      cell: 32,
      accent: ["#58a6ff", "#1f6feb", "#a5d6ff", "#cae8ff"],
      music: "process",
      prog: [0, -4, 5, -2, 3, -5],
    },
    // Trust the process: a concept slide, plain soft grey with no grid (light), one heavy review bell against quick merge blips.
    trust: aw.conceptTheme({ ang: Math.PI / 8, accent: ["#56d364", "#2ea043", "#aff5b4", "#4493f8"], music: "trust" }),
    // FinOps: gray base, gold grid turned 45° the other way (-π/4), coins.
    cost: { base: [13, 17, 23], pal: ["#7d5200", "#4a3000", "#9e6a03", "#2b1d00"], grid: [255, 196, 40, 0.08, 0.2], ang: -Math.PI / 4, cell: 32, accent: ["#e3b341", "#9e6a03", "#f8e3a1", "#d29922"], music: "cost", prog: [0, 2, 4, -3] },
    // Agentic Engineering: Copilot purple, grid tilted 30°, an engine rev.
    engineering: {
      base: [14, 8, 27],
      pal: ["#6e40c9", "#3c1e70", "#8957e5", "#1f0f3d"],
      grid: [210, 168, 255, 0.028, 0.07],
      ang: Math.PI / 6,
      cell: 32,
      accent: ["#d2a8ff", "#8957e5", "#eddeff", "#a371f7"],
      music: "engineering",
      prog: [0, 3, 5, -2, 7, -4],
    },
    // Enterprise: metallic grey with silver accents, wide grid tilted -30°, a broad chord fanning across runners.
    enterprise: {
      base: [17, 19, 23],
      pal: ["#30363d", "#1b2638", "#3d444d", "#262c36"],
      grid: [209, 215, 224, 0.03, 0.075],
      ang: -Math.PI / 6,
      cell: 48,
      accent: ["#d1d7e0", "#4493f8", "#9198a1", "#f0f6fc"],
      music: "enterprise",
      prog: [0, 5, -5, 2, -3],
    },
    // gh cao (research prototype): deep teal control room, wide grid tilted 60°, a hub ping fanning out to repos.
    cao: { base: [4, 20, 24], pal: ["#0b5560", "#073b44", "#12707a", "#04242b"], grid: [120, 220, 230, 0.03, 0.075], ang: Math.PI / 3, cell: 40, accent: ["#56d4dd", "#1b9aaa", "#b3f0f5", "#39c5cf"], music: "cao", prog: [0, 3, -2, 5, -4] },
    // AW factory (measured data): violet graph paper, a fine straight grid, a rising arpeggio.
    data: { base: [11, 7, 26], pal: ["#3d1a7a", "#1f1650", "#5a32a3", "#2a1660"], grid: [171, 125, 248, 0.035, 0.09], ang: 0, cell: 20, accent: ["#bc8cff", "#8957e5", "#e2c5ff", "#a371f7"], music: "data", prog: [0, 4, 7, 2] },
    // Choose your own workflow: parchment-dark gold, a gentle tilt, a little quest fanfare.
    adventure: { base: [18, 14, 6], pal: ["#7d5200", "#4a3000", "#9e6a03", "#2b1d00"], grid: [248, 227, 161, 0.025, 0.06], ang: -Math.PI / 18, cell: 40, accent: ["#e3b341", "#9e6a03", "#f8e3a1", "#d29922"], music: "adventure", prog: [0] },
    finale: { base: [13, 17, 23], pal: ["#0a8a2e", "#104c35", "#08872b", "#196c2e"], grid: [240, 246, 252, 0.028, 0.07], ang: 0, cell: 32, accent: ["#5fed83", "#0fbf3e", "#aff5b4", "#08872b"], music: "finale", prog: [0] },
  };

  // ---------- bands ----------
  // The deck is a table: each group is one horizontal band (row) led by a header slide.
  // The title and the finale (last) are rows of their own. Right/left walk the deck in reading order; up/down jump between bands.
  // [title, subtitle, id?]: the optional id pins a renamed header's published #link.
  const BANDS = {
    platform: ["Agentic Workflows", "AI-Powered workflows for GitHub"],
    security: ["Security", "Assume the agent is compromised"],
    process: ["Human agent processes", "Engineer processes, not code"],
    cost: ["FinOps", "More value, less tokens", "cost-optimization"],
    engineering: ["Agentic Engineering", "Reach, run, remember, measure"],
    enterprise: {
      title: "Enterprise",
      subtitle: "Agents run inside your controls: your rules, your runners, your identities, your traces.",
      kicker: "For admins and platform teams",
      question: "Can an agent do real work while only allowlisted traffic crosses your perimeter?",
      icon: "shieldCheck",
    },
    cao: ["Central Agentic Ops", "CAO · gh cao · research prototype"],
    data: ["AW factory", "How gh-aw builds gh-aw"],
  };
  // Band-header tile labels: the runtime falls back to a long heading's whole kicker text, which picks up its
  // "ILLUSTRATIVE …" tag spans. Use the kicker's own words; an ILLUSTRATIVE-only kicker gives way to a short name.
  const TILE_NAMES = { "github-app-permissions": "GitHub App permissions", "webhook-gateway": "Webhook gateway", "distributed-tracing": "Distributed tracing" };
  // Enterprise header: a boundary map. Your perimeter holds four zones that light in the order a run meets them
  // (rules, runners, identities, traces); each zone holds its agenda tiles. Coordinates are slide pixels.
  const ENT_ZONES = [
    { id: "rules", name: "Your rules", verb: "what may run", x: 152, w: 340, ids: ["infrastructure-as-code", "github-native-governance"] },
    { id: "runners", name: "Your runners", verb: "where it runs", x: 516, w: 340, ids: ["operator-owned-infrastructure"] },
    { id: "ids", name: "Your identities", verb: "what it touches, what gets in", x: 880, w: 560, ids: ["github-app-permissions", "multi-repo-prs", "oidc-token-broker", "connectors", "webhook-gateway"] },
    { id: "traces", name: "Your traces", verb: "what it leaves behind", x: 1464, w: 304, ids: ["opentelemetry", "distributed-tracing", "agentic-sbom"] },
  ];
  const ENT_ROW = 566; // tile row top; zone frames start 96px above it
  const ENT_EXPERIMENTAL = new Set(["oidc-token-broker", "connectors", "webhook-gateway"]);
  // [x, y, w, h] of each tile inside the row
  const ENT_TILES = {
    "infrastructure-as-code": [168, 0, 308, 172],
    "github-native-governance": [168, 196, 308, 172],
    "operator-owned-infrastructure": [532, 0, 308, 172],
    "github-app-permissions": [896, 0, 256, 112],
    "multi-repo-prs": [1168, 0, 256, 112],
    "oidc-token-broker": [896, 128, 256, 112],
    connectors: [1168, 128, 256, 112],
    "webhook-gateway": [896, 256, 528, 112],
    opentelemetry: [1480, 0, 272, 112],
    "distributed-tracing": [1480, 128, 272, 112],
    "agentic-sbom": [1480, 256, 272, 112],
  };
  const ENT_CSS = `
  .bh.ent-bh { --ent: #4493f8; --ent-ink: #f0f6fc; --ent-dim: #9198a1; --ent-card: #151b23; --ent-bg: #0d1117; }
  body.light .bh.ent-bh { --ent: #0969da; --ent-ink: #1f2328; --ent-dim: #59636e; --ent-card: #f6f8fa; --ent-bg: #ffffff; }
  .bh.ent-bh .bh-map { display: none; }
  .bh.ent-bh .bh-head { top: 96px; width: 1640px; }
  .bh.ent-bh .bh-head h2 { font-size: 112px; }
  .bh.ent-bh .bh-sub { color: var(--ent-ink); }
  .bh.ent-bh .bh-ic svg { fill: var(--ent); filter: none; }
  .bh.ent-bh .bh-head .kicker { color: var(--ent-dim); }
  .bh.ent-bh .bh-q { border-left-color: var(--ent); }
  .ent-wall { position: absolute; left: 112px; top: ${ENT_ROW - 126}px; width: 1696px; height: 528px; overflow: visible; pointer-events: none; }
  .ent-wall rect { fill: none; stroke: var(--ent); stroke-width: 3; }
  .ent-tag { position: absolute; left: 150px; top: ${ENT_ROW - 142}px; padding: 6px 16px; border: 2px solid var(--ent); border-radius: 999px; background: var(--ent-bg);
    font: 700 19px/1 var(--mono); letter-spacing: .12em; text-transform: uppercase; color: var(--ent); }
  .ent-zone { position: absolute; top: ${ENT_ROW - 96}px; height: 480px; box-sizing: border-box; border: 2px solid color-mix(in srgb, var(--ent) 55%, transparent);
    border-radius: 18px; background: color-mix(in srgb, var(--ent) 7%, transparent); pointer-events: none; }
  .ent-zone b { position: absolute; left: 18px; top: 16px; font: 700 21px/1 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: var(--ent); }
  .ent-zone i { position: absolute; left: 18px; top: 48px; font-style: normal; font-size: 24px; line-height: 1.1; color: var(--ent-ink); font-variation-settings: "wght" 500, "wdth" var(--wdth); }
  .ent-zone u { position: absolute; right: -24px; top: 14px; width: 24px; text-align: center; text-decoration: none; font: 700 24px/1 var(--mono); color: var(--ent); }
  .ent-agent { position: absolute; left: 532px; top: ${ENT_ROW + 196}px; width: 308px; height: 172px; box-sizing: border-box; padding: 18px 22px; border: 2px dashed var(--ent);
    border-radius: 14px; background: var(--ent-card); display: flex; flex-direction: column; justify-content: space-between; pointer-events: none; }
  .ent-agent svg { width: 46px; height: 46px; fill: var(--ent); }
  .ent-agent span { font-size: 25px; line-height: 1.15; color: var(--ent-ink); font-variation-settings: "wght" 600, "wdth" var(--wdth); }
  .ent-agent small { display: block; margin-top: 4px; font: 500 17px/1.2 var(--mono); color: var(--ent-dim); }
  .ent-in { position: absolute; left: 900px; top: ${ENT_ROW + 370}px; width: 260px; height: 84px; overflow: visible; pointer-events: none; }
  .ent-in path { fill: none; stroke: var(--ent); stroke-width: 3; }
  .ent-in path.hd { fill: var(--ent); stroke: none; }
  .ent-in text { font: 600 17px var(--mono); fill: var(--ent-dim); letter-spacing: .06em; text-transform: uppercase; }
  .ent-out { position: absolute; left: 420px; top: ${ENT_ROW + 370}px; width: 280px; height: 90px; overflow: visible; pointer-events: none; }
  .ent-out path { fill: none; stroke: var(--ent); stroke-width: 3; stroke-dasharray: 8 6; }
  .ent-out path.hd { fill: var(--ent); stroke: none; stroke-dasharray: none; }
  .ent-out text { font: 600 17px var(--mono); fill: var(--ent-dim); letter-spacing: .06em; text-transform: uppercase; }
  .bh.ent-bh .bh-row li .ent-exp { position: absolute; left: 70px; top: 13px; padding: 3px 6px; border: 1.5px solid var(--ent-dim); border-radius: 6px;
    font: 700 12px/1 var(--mono); letter-spacing: .04em; text-transform: uppercase; color: var(--ent-dim); }
  .bh.ent-bh .bh-row { top: ${ENT_ROW}px; bottom: auto; left: 0; right: 0; height: 368px; display: block; }
  .bh.ent-bh .bh-row li { position: absolute; left: var(--x); top: var(--y); width: var(--w); height: var(--h); box-sizing: border-box; padding: 14px 18px; border-top-color: var(--ent); }
  .bh.ent-bh .bh-row li.ent-big { padding: 20px 22px; }
  .bh.ent-bh .bh-row .bh-n { font-size: 18px; }
  .bh.ent-bh .bh-row .bh-t { font-size: 23px; -webkit-line-clamp: 2; }
  .bh.ent-bh .bh-row li.ent-big .bh-t { font-size: 26px; -webkit-line-clamp: 3; }
  .active.ent-bh .ent-wall rect { animation: entDraw 1s cubic-bezier(.4,0,.2,1) both .3s; }
  .active.ent-bh .ent-tag { animation: entFade .5s ease both 1s; }
  .active.ent-bh .ent-zone { animation: entLit .7s ease both var(--zd); }
  .active.ent-bh .ent-zone b, .active.ent-bh .ent-zone i { animation: entFade .5s ease both var(--zd); }
  .active.ent-bh .bh-row li { animation: entFade .6s ease both calc(var(--zd) + var(--k) * 120ms); }
  .active.ent-bh .ent-agent { animation: entFade .6s ease both calc(var(--zd) + 240ms); }
  .active.ent-bh .ent-in, .active.ent-bh .ent-out { animation: entFade .6s ease both 2.9s; }
  @keyframes entDraw { from { stroke-dasharray: 1 1; stroke-dashoffset: 1; } to { stroke-dasharray: 1 0; stroke-dashoffset: 0; } }
  @keyframes entFade { from { opacity: 0; } to { opacity: 1; } }
  @keyframes entLit { from { opacity: .25; border-color: transparent; background: transparent; } to { opacity: 1; } }
  @media (prefers-reduced-motion: reduce) { .ent-bh *, .ent-bh *::before { animation-delay: 0s !important; } }
  `;
  const decorateHeaders = () => {
    const deck = window.CracktroDeck.deck?.();
    if (!deck?.slides) return;
    const all = deck.slides;
    const ownWords = k =>
      [...k.childNodes]
        .filter(n => n.nodeType === 3)
        .map(n => n.textContent)
        .join("")
        .replace(/\s+/g, " ")
        .trim();
    for (const hd of all.filter(s => s.header))
      for (const li of hd.el.querySelectorAll(".bh-row li[data-go]")) {
        const s = all[+li.dataset.go],
          t = li.querySelector(".bh-t"),
          k = s?.el.querySelector(".kicker");
        if (!t || !k || t.textContent.trim() !== k.textContent.trim()) continue;
        const own = ownWords(k),
          tagged = /^(illustrative|simulated|synthetic)\b/i.test(own);
        if (own === t.textContent.trim() && !tagged) continue;
        const name = own && !tagged ? own : TILE_NAMES[s.id] || (s.el.querySelector("h2")?.textContent || own).replace(/\s+/g, " ").trim();
        t.textContent = name;
        li.title = li.title.replace(/^.*?( \(type \d+, Enter\))$/, `${name}$1`);
      }
    const ent = all.find(s => s.header && s.group === "enterprise");
    if (!ent) return;
    document.head.append(Object.assign(document.createElement("style"), { textContent: ENT_CSS }));
    const el = ent.el;
    el.classList.add("ent-bh");
    const zoneOf = {};
    ENT_ZONES.forEach((z, zi) => z.ids.forEach((id, k) => (zoneOf[id] = [zi, k])));
    const delay = zi => `${1.3 + zi * 0.45}s`;
    for (const li of el.querySelectorAll(".bh-row li[data-go]")) {
      const id = all[+li.dataset.go]?.id,
        box = ENT_TILES[id],
        zk = zoneOf[id];
      if (!box || !zk) continue;
      const [x, y, w, hh] = box;
      Object.entries({ "--x": `${x}px`, "--y": `${y}px`, "--w": `${w}px`, "--h": `${hh}px`, "--zd": delay(zk[0]), "--k": zk[1] }).forEach(([p, v]) => li.style.setProperty(p, v));
      li.dataset.zone = ENT_ZONES[zk[0]].id;
      li.classList.toggle("ent-big", hh > 150);
      if (ENT_EXPERIMENTAL.has(id) && !li.querySelector(".ent-exp")) li.append(h("span", { class: "ent-exp" }, "Experimental"));
    }
    const W0 = 1696,
      H0 = 528;
    const wall = svgElement("svg", { class: "ent-wall", viewBox: `0 0 ${W0} ${H0}`, "aria-hidden": "true" }, [svgElement("rect", { x: 1.5, y: 1.5, width: W0 - 3, height: H0 - 3, rx: 28, pathLength: 1 })]);
    const zones = ENT_ZONES.map((z, zi) =>
      h("div", { class: "ent-zone", "data-zone": z.id, "aria-hidden": "true", style: `left:${z.x}px;width:${z.w}px;--zd:${delay(zi)}` }, h("b", {}, z.name), h("i", {}, z.verb), zi < ENT_ZONES.length - 1 ? h("u", {}, "›") : null)
    );
    const agent = h("div", { class: "ent-agent", style: `--zd:${delay(1)}`, "aria-hidden": "true" }, aw.iconSvg("copilot"), h("span", {}, "The agent job", h("small", {}, "on your runner, behind the firewall")));
    const inbound = svgElement("svg", { class: "ent-in", viewBox: "0 0 260 84", "aria-hidden": "true" }, [
      svgElement("path", { d: "M260 84 V12" }),
      svgElement("path", { class: "hd", d: "M248 16 L260 0 L272 16 Z" }),
      svgElement("text", { x: 244, y: 74, "text-anchor": "end" }, "outside events"),
    ]);
    const outbound = svgElement("svg", { class: "ent-out", viewBox: "0 0 280 90", "aria-hidden": "true" }, [
      svgElement("path", { d: "M266 0 V74" }),
      svgElement("path", { class: "hd", d: "M254 72 L266 88 L278 72 Z" }),
      svgElement("text", { x: 250, y: 56, "text-anchor": "end" }, "model API · allowlist"),
    ]);
    const tag = h("div", { class: "ent-tag", "aria-hidden": "true" }, "Your perimeter");
    el.querySelector(".bh-row").before(wall, ...zones, agent, inbound, outbound, tag);
  };
  queueMicrotask(decorateHeaders);
  // Header-less rows of a single slide.
  const SOLO = { intro: "Title", mindset: "Factory mindset", trust: "Trust the process", adventure: "Choose your own workflow", finale: "Finale" };
  // Bands that are not shipped product: every slide (header included) carries a corner badge.
  const PROTO = { cao: "gh cao" };
  // Tours: shareable filtered views (#<slide id>&tour=<name>), listed at the bottom of the slide map (G).
  // `bands` takes whole bands by group, `slides` adds slide ids from slides.md; the deck keeps its own order.
  const TOURS = {
    overview: {
      title: "Overview",
      summary: "the big picture in a few slides",
      slides: [
        "github-agentic-workflows",
        "ci-cd-meets-continuous-ai",
        "anatomy-of-a-workflow",
        "safe-outputs",
        "zero-secret-agents",
        "stop-manually-translating-intent-into-code",
        "daily-improvers",
        "if-every-pr-needs-deep-human-review-you-dont-trust-your-process",
        "cost-management",
        "agent-is-a-loop",
        "infrastructure-as-code",
        "first-commit-to-ga",
        "finale",
      ],
    },
    security: { title: "Security deep dive", summary: "defence in depth for agents", bands: ["security"], slides: ["github-agentic-workflows", "finale"] },
    builders: { title: "For workflow authors", summary: "write, run and improve workflows", bands: ["platform", "process", "engineering"], slides: ["github-agentic-workflows", "finale"] },
    cost: { title: "Cost and observability", summary: "measure, budget and route", bands: ["cost"], slides: ["github-agentic-workflows", "opentelemetry", "distributed-tracing", "finale"] },
    enterprise: {
      title: "For enterprises",
      summary: "governance, scale and central ops",
      bands: ["enterprise", "cao"],
      slides: ["github-agentic-workflows", "ci-cd-meets-continuous-ai", "safe-outputs", "zero-secret-agents", "finale"],
    },
    executive: {
      title: "Executive briefing",
      summary: "platform fit, the Go Fan maintenance story, and scaling",
      slides: [
        "github-agentic-workflows",
        "ci-cd-meets-continuous-ai",
        "anatomy-of-a-workflow",
        "reuse-your-ci",
        "workflows-process-factory",
        "stop-manually-translating-intent-into-code",
        "daily-improvers",
        "go-fan",
        "infrastructure-as-code",
        "safe-outputs",
        "hyperscale-agentics",
      ],
    },
  };

  // Typography (CracktroDeck create `type`): font families, width axis and body tuning, rendered as :root tokens
  // (--sans, --display, --mono, --wdth) plus @font-face rules. Slide CSS uses the tokens; canvas text uses font(role).
  const TYPE = {
    sans: '"Mona Sans", -apple-system, "Segoe UI", sans-serif',
    mono: '"Monaspace Neon", ui-monospace, Menlo, monospace',
    width: 100,
    faces: [
      { family: "Mona Sans", src: 'url("../fonts/MonaSansVF.woff2") format("woff2")', weight: "200 900", stretch: "100% 125%", display: "block" },
      { family: "Monaspace Neon", src: 'url("fonts/MonaspaceNeonVF.woff") format("woff")', weight: "200 800", display: "block" },
    ],
  };
  // Skins: data-driven looks the viewer cycles with T (Shift+T back), shares with ?skin=<name> and keeps in localStorage.
  // Each overlays the band THEMEs (band: every band, dark: dark bands, light: light bands, bands: { <group>: {...} })
  // with any THEME field plus pattern ("grid", "lines", "dots", "cross", "none"), glow and drift (multipliers) and
  // wash (red-wash stops); tokens sets chrome CSS variables (--ui-accent, --ui-bg, --ui-line, --ui-fg, --ui-hi, --ui-dot);
  // type overlays TYPE; sound restyles the synth (sfx.theme). Keep each within brand.md: neutral canvas, one accent hue.
  const SKINS = {
    github: { title: "GitHub", summary: "band colours, glows and music" },
    projector: {
      title: "Projector",
      summary: "flat bands, heavier text for bright rooms",
      band: { glow: 0, pattern: "none" },
      type: { weight: 500, tracking: "0.01em" },
    },
    mono: {
      title: "Mono",
      summary: "neutral dark canvas, band accents only",
      dark: { base: [13, 17, 23], pal: ["#30363d", "#212830", "#3d444d", "#151b23"], grid: [240, 246, 252, 0.028, 0.07] },
      tokens: { "--ui-accent": "#f0f6fc" },
    },
    blueprint: {
      title: "Blueprint",
      summary: "deep blue drafting grid, steady music",
      dark: {
        base: [3, 10, 24],
        pal: ["#06285e", "#082048", "#03122c", "#0b3166"],
        grid: [170, 210, 255, 0.035, 0.09],
        ang: 0,
        wash: ["#0b2a5c", "#06173a", "#020814"],
      },
      tokens: { "--ui-accent": "#4493f8" },
      sound: { music: "process" },
    },
    chiptune: {
      title: "Chiptune",
      summary: "dot matrix, monospace titles, square-wave synth",
      dark: { pattern: "dots", cell: 24, drift: 2 },
      type: { display: "var(--mono)" },
      sound: { wave: "square", bell: "triangle", detune: 0, echo: 0.4, transpose: 12 },
    },
    quiet: {
      title: "Quiet",
      summary: "slow glows, ruled lines, whoosh only",
      band: { drift: 0.3, glow: 0.6 },
      dark: { pattern: "lines" },
      sound: { music: false, echo: 0.3, volume: 0.7, ui: 0.6 },
    },
  };

  // ---------- sound: WebAudio synth (M to mute) ----------
  // CracktroDeck.synth (runtime.js) owns the voices, buses, mute, skin style and cue window; this deck declares its
  // band music and in-slide sounds, plus the break-timer clock, routing sequencer and omen as extensions; the techno
  // bed (a slide's `techno` level) is the runtime's built-in `sound.techno`.
  const sfx = window.CracktroDeck.synth(K => {
    const { hz, env, noise, tone, bell, osc, click, pad, pan: panTo, play, cue } = K;
    const SCALE = [0, 2, 4, 7, 9, 12, 14, 16, 19, 21];
    return {
      storage: "aw-mute",
      // One music theme per band (THEME[group].music), played on every slide of the band, header included.
      // tone/bell/pad notes are shifted by the band's per-slide `prog` step so a band varies without changing character.
      music: {
        // trust the process: one slow, heavy review bell against a quick run of merge blips, then a bright resolving chord
        trust: t => {
          bell(55, t + 0.2, 0.05, 2.4);
          [72, 76, 79, 84, 79, 84, 88, 91].forEach((m, i) => tone(m, t + 0.5 + i * 0.08, { type: "triangle", dur: 0.12, vol: 0.05, cutoff: 3200 }));
          pad([60, 64, 67, 72], t + 1.3, 1.8, 0.03, "triangle", 2400);
        },
        // intro: a wide major swell with a rising shimmer
        title: [
          { voice: "pad", note: [48, 55, 64, 71], at: 0.1, dur: 3.2, vol: 0.045 },
          { voice: "bell", note: [72, 76, 79, 83, 86, 91], at: 0.5, every: 0.11, vol: 0.05, dur: 1.4 },
        ],
        // Agentic Workflows: build, test, deploy job ticks, then the agent step slots in with a shimmer and a green-check chime
        platform: t => {
          [60, 64, 67].forEach((m, i) => {
            click(t + 0.2 + i * 0.16, 1800, 0.06, 6);
            tone(m, t + 0.2 + i * 0.16, { type: "square", dur: 0.12, vol: 0.05, cutoff: 2400, detune: 3 });
          });
          tone(48, t + 0.2, { type: "triangle", dur: 0.9, vol: 0.14, cutoff: 800 });
          [79, 83, 86].forEach((m, i) => bell(m, t + 0.62 + i * 0.06, 0.03, 0.9));
          pad([60, 67, 71, 76], t + 0.6, 1.6, 0.02, "triangle", 2600);
          bell(84, t + 1.05, 0.05, 1.4);
          bell(91, t + 1.17, 0.04, 1.6);
        },
        // security: a low alarm pulse under a dissonant drone, then a vault bolt slides shut
        security: t => {
          [0, 0.5, 1].forEach(d => osc("sawtooth", hz(40), t + 0.15 + d, 0.35, 0.05, { f1: hz(34) }));
          pad([37, 43, 44], t + 0.2, 3.2, 0.03, "sawtooth", 600);
          [0, 0.18].forEach((d, i) => {
            click(t + 1.5 + d, 900 - i * 300, 0.12, 5);
            osc("sine", 90 - i * 20, t + 1.5 + d, 0.25, 0.25, { f1: 40 });
          });
          bell(86, t + 1.62, 0.025, 1.4);
        },
        // factory mindset: rhythmic metallic machinery
        factory: t => {
          for (let i = 0; i < 8; i++) {
            const tt = t + 0.2 + i * 0.16;
            if (i % 2 === 0) osc("sine", 120, tt, 0.18, 0.3, { f1: 45 });
            click(tt + 0.08, 6000, 0.08, 1);
            if (i % 4 === 2) [1, 1.48, 2.13].forEach(r => osc("square", 310 * r, tt, 0.12, 0.025));
          }
        },
        // human agent processes: a looping sequencer motif, human heartbeat underneath
        process: t => {
          const s = 0.14;
          [64, 67, 71, 67, 64, 67, 71, 74].forEach((m, i) => tone(m, t + 0.2 + i * s, { type: "triangle", dur: 0.22, vol: 0.09, cutoff: 2600 }));
          [0, 0.22, 0.56, 0.78].forEach(d => osc("sine", 70, t + 0.2 + d, 0.18, 0.35, { f1: 40 }));
        },
        // FinOps: coins dropping into a jar, then a gentle register "ding"
        cost: t => {
          for (let i = 0; i < 9; i++) {
            const d = 0.2 + i * 0.09 + Math.random() * 0.03;
            bell(84 + SCALE[(9 - i) % 6], t + d, 0.035, 0.5);
            click(t + d, 5200, 0.05, 6);
          }
          bell(91, t + 1.2, 0.06, 1.6);
          bell(96, t + 1.32, 0.04, 1.4);
        },
        // agentic engineering: an ignition rev climbing into a bright two-note chime
        engineering: t => {
          [43, 48, 55, 60].forEach((m, i) => tone(m, t + 0.1 + i * 0.14, { type: "sawtooth", dur: 0.22, vol: 0.07, cutoff: 1200 + i * 700 }));
          tone(36, t + 0.1, { type: "sine", dur: 0.9, vol: 0.18, cutoff: 500 });
          bell(84, t + 0.75, 0.06);
          bell(91, t + 0.9, 0.05, 1.8);
        },
        // enterprise: a solid low root, the same workflow fanning out across runners (left to right), on a broad chord
        enterprise: t => {
          tone(36, t + 0.15, { type: "triangle", dur: 1.2, vol: 0.16, cutoff: 600 });
          [
            [72, -0.8],
            [76, -0.3],
            [79, 0.3],
            [84, 0.8],
          ].forEach(([m, p], i) => bell(m, t + 0.3 + i * 0.1, 0.03, 1.2, panTo(p)));
          pad([48, 55, 60, 64, 67], t + 0.3, 2.4, 0.025, "triangle", 1800);
          bell(91, t + 0.9, 0.04, 1.6);
        },
        // gh cao: a suspended low drone under a hub ping that radiates out to repos and comes back as a soft echo
        cao: t => {
          tone(38, t + 0.12, { type: "sine", dur: 1.4, vol: 0.16, cutoff: 500 });
          bell(86, t + 0.2, 0.04, 1.4);
          [
            [74, -0.9],
            [79, -0.45],
            [81, 0],
            [86, 0.45],
            [88, 0.9],
          ].forEach(([m, p], i) => bell(m, t + 0.45 + i * 0.07, 0.022, 1, panTo(p)));
          pad([50, 57, 62, 64, 69], t + 0.3, 2.6, 0.022, "triangle", 1500);
          bell(93, t + 1.15, 0.025, 1.8);
        },
        // AW factory: a climbing arpeggio that keeps rising, landing on a bright major chord
        data: t => {
          [48, 52, 55, 60, 64, 67, 72, 76].forEach((m, i) => tone(m, t + 0.15 + i * 0.22, { type: "triangle", dur: 0.3, vol: 0.05, cutoff: 2600, detune: 5 }));
          pad([48, 55, 60, 64], t + 0.1, 3.4, 0.022, "triangle", 1400);
          [79, 84, 88].forEach((m, i) => bell(m, t + 2 + i * 0.09, 0.035, 1.6));
        },
        // adventure: a rising horn call (5th, octave) answered by a bright bell, like opening a storybook
        adventure: t => {
          [55, 62, 67, 71, 74].forEach((m, i) => tone(m, t + 0.1 + i * 0.16, { type: "triangle", dur: i === 4 ? 0.9 : 0.22, vol: 0.05, cutoff: 2200, detune: 4 }));
          pad([43, 50, 55, 59, 62], t + 0.1, 3, 0.022, "triangle", 1300);
          [79, 83, 86].forEach((m, i) => bell(m, t + 0.95 + i * 0.1, 0.03, 1.4));
        },
        // finale: a warm major swell with a cascade of bells radiating out
        finale: t => {
          pad([48, 55, 60, 64, 67], t + 0.1, 4.2, 0.04, "triangle", 2400);
          for (let i = 0; i < 24; i++) bell(72 + SCALE[i % 10], t + 0.4 + i * 0.07 + Math.random() * 0.03, 0.035, 1.2);
        },
      },
      sounds: {
        // A soft rising blip for demo steps.
        pop: {
          gap: 0.07,
          play: (t, n = 0) => {
            const f = hz(72 + SCALE[n % 8]);
            osc("sine", f * 0.7, t, 0.1, 0.035, { f1: f * 1.3 });
            bell(84 + SCALE[n % 6], t + 0.04, 0.008, 0.5);
          },
        },
        // a single soft keyboard keystroke (randomized so a run of them sounds like real typing)
        key: {
          gap: 0.025,
          play: (t, vol = 1) => {
            click(t, 1800 + Math.random() * 2400, 0.07 * vol, 2);
            if (Math.random() < 0.3) click(t + 0.012, 900 + Math.random() * 500, 0.03 * vol, 3);
          },
        },
        // Maintainer review: a soft stamp thud plus a warm major arpeggio
        review: {
          gap: 0.3,
          play: t => {
            osc("triangle", 110, t, 0.18, 0.06, { f1: 55 });
            click(t, 600, 0.05, 4);
            bell(67, t + 0.03, 0.03, 1.2);
            bell(71, t + 0.1, 0.025, 1.2);
            bell(74, t + 0.17, 0.025, 1.4);
          },
        },
        // an attack hitting a defense layer: a metallic shield clang (blocked) or a two-tone alert (caught for review)
        block: {
          gap: 0.2,
          play: (t, caught) => {
            if (caught) {
              bell(81, t, 0.035, 0.5);
              bell(77, t + 0.14, 0.035, 0.7);
              return;
            }
            osc("triangle", 160, t, 0.2, 0.08, { f1: 50 });
            click(t, 2400, 0.09, 8);
            bell(91, t + 0.01, 0.025, 0.9);
            bell(90, t + 0.02, 0.02, 0.9);
          },
        },
        // model checker counterexample: a short dissonant buzz
        bug: [{ voice: "tone", note: [52, 53], type: "square", dur: 0.22, vol: 0.04, cutoff: 900, detune: 20 }],
        // compile: a short whir rising into a two-bell success chime
        compile: [
          { voice: "osc", type: "sawtooth", hz: 80, to: 640, dur: 0.4, vol: 0.035 },
          { voice: "bell", note: 79, at: 0.4, vol: 0.05, dur: 1 },
          { voice: "bell", note: 84, at: 0.5, vol: 0.04, dur: 1.2 },
        ],
        // feed notification: a soft two-note glass "ding" (E6 → B6), quieter than pop
        notify: {
          gap: 0.4,
          play: (t, human) => {
            bell(human ? 88 : 91, t, 0.012, 0.6);
            bell(human ? 95 : 98, t + 0.09, 0.01, 0.8);
            osc("sine", hz(human ? 76 : 79), t, 0.08, 0.015);
          },
        },
        // model routing: a tiny dot per routed call; expensive = deep bass, economy = high tick
        route: {
          gap: 0.09,
          play: (t, m) => {
            const f = hz([36, 60, 84][m] + (Math.random() < 0.5 ? 0 : 7));
            osc(m ? "sine" : "triangle", f * (m ? 1.2 : 1.6), t, m ? 0.06 : 0.16, [0.05, 0.025, 0.014][m], { f1: f });
          },
        },
      },
      extend: () => ({
        // break timer (runtime `timer`): a mechanical tick-tock and a Casio-style alarm. They use play, not cue, so they
        // sound minutes after the last slide change, and they go to the K.dry bus: an echo would blur the beat.
        clock: (() => {
          const vol = () => Math.max(0, K.style.volume ?? 1);
          const snap = (t, f, v, q, rel) => {
            const src = K.ac.createBufferSource(),
              bp = K.ac.createBiquadFilter(),
              g = K.ac.createGain();
            src.buffer = noise();
            bp.type = "bandpass";
            bp.frequency.value = f;
            bp.Q.value = q;
            src.connect(bp);
            bp.connect(g);
            g.connect(K.dry);
            env(g, t, 0.0008, v, rel);
            src.start(t, Math.random() * 0.5);
            src.stop(t + rel + 0.02);
          };
          return {
            // one escapement beat `at` seconds from now; odd seconds tock a little lower, like a pendulum clock
            tick: (n, at = 0) =>
              play(t => {
                const v = vol(),
                  lo = n % 2 ? 0.82 : 1;
                t += Math.max(0, at);
                snap(t, 3600 * lo, 0.16 * v, 7, 0.016);
                snap(t + 0.009, 2300 * lo, 0.07 * v, 9, 0.012);
                osc("sine", 1350 * lo, t, 0.045, 0.014 * v, { dest: K.dry, a: 0.001 });
                osc("triangle", 190 * lo, t, 0.03, 0.03 * v, { f1: 120, dest: K.dry, a: 0.001 });
              }),
            // zero: three bursts of four square pips, a digital watch alarm
            ring: () =>
              play(t => {
                const v = vol();
                for (let b = 0; b < 3; b++) for (let i = 0; i < 4; i++) osc("square", 2730, t + b * 0.8 + i * 0.1, 0.045, 0.022 * v, { dest: K.dry, a: 0.002 });
              }),
          };
        })(),
        // model routing slide: every run is a note, and its pitch is the model it got: high glass for a small model,
        // a mallet for mid-size, bass for frontier, walking A major pentatonic. Notes snap to 16ths at 111 BPM, so the
        // 270 ms echo lands on the eighth notes.
        mr: (() => {
          const S = 60 / 111 / 4,
            WALK = [0, 4, 7, 9, 12, 9, 7, 4];
          let g0 = 0,
            n = 0,
            lastFlap = 0;
          const grid = t => (g0 ? g0 + Math.ceil((t - g0) / S) * S : (g0 = t));
          return {
            reset() {
              g0 = n = 0;
            },
            // one split-flap tick
            flap: () =>
              cue(t => {
                if (t - lastFlap < 0.04) return;
                lastFlap = t;
                click(t, 2400 + Math.random() * 2000, 0.03, 5);
              }),
            pick: tier =>
              cue(t => {
                const g = grid(t),
                  w = WALK[n++ % WALK.length];
                if (tier === 0) {
                  bell(81 + w, g, 0.035, 0.9);
                  osc("sine", hz(93 + w), g + S, 0.12, 0.012);
                } else if (tier === 1) {
                  tone(57 + w, g, { type: "triangle", dur: 0.35, vol: 0.1, cutoff: 2600, detune: 3 });
                  tone(64 + w, g + S, { type: "triangle", dur: 0.3, vol: 0.07, cutoff: 2600, detune: 3 });
                } else {
                  tone(45, g, { type: "triangle", dur: 0.6, vol: 0.16, cutoff: 700, detune: 3 });
                  osc("sine", hz(33), g, 0.6, 0.12);
                  bell(69 + w, g + 2 * S, 0.02, 1);
                }
              }),
            // measured savings: bells cascading down into a soft A add9 chord and a two-note receipt
            saved: () =>
              cue(t => {
                [93, 90, 88, 85, 81, 78, 76, 73].forEach((m, i) => bell(m, t + 0.05 + i * 0.07, 0.028, 0.9));
                pad([45, 52, 59, 61], t + 0.55, 2.6, 0.03, "triangle", 2000);
                bell(88, t + 0.9, 0.045, 1.4);
                bell(93, t + 1.02, 0.035, 1.6);
              }),
            // a week of runs: one soft mallet note per day, climbing, and a chord when the week is full
            day: i =>
              cue(t => {
                tone([69, 71, 73, 76, 78, 81, 83][i], t, { type: "triangle", dur: 0.25, vol: 0.05, cutoff: 3000, detune: 3 });
                if (i === 6) [81, 85, 88].forEach((m, j) => bell(m, t + 0.12 + j * 0.05, 0.025, 1.6));
              }),
          };
        })(),
        omen: () =>
          play(t => {
            [36, 36.1, 43].forEach((m, i) => {
              const o = K.ac.createOscillator(),
                f = K.ac.createBiquadFilter(),
                g = K.ac.createGain();
              o.type = "sawtooth";
              o.frequency.value = hz(m);
              f.type = "lowpass";
              f.Q.value = 8;
              f.frequency.setValueAtTime(120, t + 0.4);
              f.frequency.linearRampToValueAtTime(520, t + 1.8);
              f.frequency.exponentialRampToValueAtTime(90, t + 4);
              o.connect(f);
              f.connect(g);
              g.connect(K.out);
              g.gain.setValueAtTime(0.0001, t + 0.4);
              g.gain.exponentialRampToValueAtTime(i === 2 ? 0.05 : 0.11, t + 1.6);
              g.gain.exponentialRampToValueAtTime(0.0001, t + 4.2);
              o.start(t + 0.4);
              o.stop(t + 4.3);
            });
            const b = K.ac.createOscillator(),
              bg = K.ac.createGain();
            b.type = "sine";
            b.frequency.setValueAtTime(70, t + 0.45);
            b.frequency.exponentialRampToValueAtTime(28, t + 1.6);
            b.connect(bg);
            bg.connect(K.out);
            env(bg, t + 0.45, 0.01, 0.6, 1.4);
            b.start(t + 0.45);
            b.stop(t + 2);
          }),
      }),
    };
  });
  window.sfx = sfx;

  // ---------- start ----------
  const legacyIds = new Map([
    ["at-128-701-repos-you-cant-watch-runs-only-aggregates", "hyperscale-agentics"],
    ["one-control-repo-rolls-each-campaign-out-to-every-enrolled-org", "centralized-campaigns"],
  ]);
  const [fragment, ...options] = location.hash.slice(1).split("&");
  if (legacyIds.has(fragment)) {
    history.replaceState(history.state, "", `#${[legacyIds.get(fragment), ...options].join("&")}`);
  } else if (!fragment && location.search) {
    const url = new URL(location.href);
    const id = legacyIds.get(url.searchParams.getAll("slide").at(-1));
    if (id) {
      url.searchParams.set("slide", id);
      history.replaceState(history.state, "", url);
    }
  }
  // runtime.js (CracktroDeck) builds the bands, chrome, navigation, search, slide map and background from this content.
  window.CracktroDeck.create({
    width: W,
    height: H,
    css,
    kit: () => {
      // Preserve the original engine choices regardless of slide script order.
      const pick = aw.pickEngine(0x6a77);
      const slideEngines = Array.from({ length: 35 }, () => pick());
      return {
        DOCS_URL,
        OCTI,
        agAvatar,
        agBrand,
        agFg,
        agentDisc,
        aw,
        contextSimulation,
        cycledSteps,
        deckChildren,
        endGroup,
        font,
        glyph,
        h,
        highlightSvg,
        kpi,
        letters,
        octicon,
        polishLoop,
        repoWidget,
        resetIndex,
        sfx,
        startGroup,
        stepper,
        svgElement,
        timedStep,
        valueGlyph,
        valueIcon,
        withPrompt,
        xStage,
        xSvg,
        slideEngines,
      };
    },
    themes: THEME,
    bands: BANDS,
    solo: SOLO,
    prototypes: PROTO,
    tours: TOURS,
    type: TYPE,
    skins: SKINS,
    skin: "github",
    last: "finale",
    sound: sfx,
    captions: window.CracktroCaptions,
    voice: window.CracktroVoice,
    wizard: window.CracktroWizard,
  });
})();
