// Cracktro story-rank extractor: runs inside a loaded cracktro deck page (classic script, no dependencies).
// Walks every slide through all its in-slide steps and records what the audience sees: heading, step count,
// visible text at the first and last step, visual mark counts and evidence/illustrative cues.
// Usage (browser canvas or CDP): evaluate this file, then `CracktroRank.start()` and poll `CracktroRank.state()`
// until `done`; `CracktroRank.result()` returns the records `rank.mjs signals --extract` expects.
// `CracktroRank.shoot([ids])` renders those slides' last steps to JPEGs with pdf.js and POSTs them to receive.mjs.
(() => {
  const wait = ms => new Promise(r => setTimeout(r, ms));
  const text = el => (el.innerText || el.textContent || "").replace(/\s+/g, " ").trim();
  const words = t => (t ? t.split(" ").length : 0);
  const NUM = /(?:^|[^\w#-])(\d[\d,.]*\s?(?:%|×|x\b|k\b|M\b|ms\b|s\b|min\b|h\b|d\b)?)/g;
  let run = null;
  // Exact source of the slide's own methods plus its kicker text: rank.mjs finds the deck.js block holding them to
  // fingerprint the slide's code (animated text differs between runs, code does not). Null for generated slides such
  // as band headers.
  const probe = s => {
    const methods = [];
    for (const k of ["enter", "onNext", "onPrev", "tick", "steps", "onKey", "still"]) if (typeof s[k] === "function") methods.push(String(s[k]).slice(0, 400));
    const kicker = s.el && s.el.querySelector(".kicker");
    return methods.length ? { methods, kicker: kicker ? kicker.textContent.trim() : null } : null;
  };

  async function extract({ settle = 450, step = 180, maxSteps = 40, cap = 1600, only = null } = {}) {
    const deck = window.CracktroDeck && window.CracktroDeck.deck();
    if (!deck) throw new Error("CracktroRank: no deck on this page (window.CracktroDeck.deck() is null)");
    const list = deck.list();
    const records = [];
    if (run) run.total = list.length;
    for (let i = 0; i < list.length; i++) {
      const meta = list[i];
      if (run) run.at = i;
      if (only && !only.includes(meta.id)) continue;
      const s = deck.slides[i];
      // go(i) does nothing on the current slide and a backward jump runs enter(-1), which lands on the last step:
      // arrive from i - 1 so step 0 is recorded; slide 0 has no predecessor, so it is re-entered forwards in place
      const reenter = i === 0 && deck.current() >= 0;
      for (let k = 0; i > 0 && deck.current() >= i && k < 60; k++) {
        deck.go(i - 1);
        await wait(50);
      }
      for (let k = 0; deck.current() !== i && k < 60; k++) {
        deck.go(i);
        await wait(50);
      }
      if (reenter && deck.current() === 0 && typeof s.enter === "function") s.enter(1);
      await wait(settle);
      const first = text(s.el);
      let steps = 0;
      while (steps < maxSteps && typeof s.onNext === "function" && s.onNext()) {
        steps++;
        await wait(step);
      }
      await wait(settle);
      const last = text(s.el);
      const nums = [...last.matchAll(NUM)].map(m => m[1].trim());
      records.push({
        index: i,
        id: meta.id,
        heading: meta.heading,
        group: meta.group,
        header: meta.header,
        parent: meta.parent,
        steps,
        stepped: typeof s.onNext === "function" || typeof s.onKey === "function",
        animated: typeof s.tick === "function",
        evidence: !!s.evidence || !!s.el.querySelector('button[aria-label="Show evidence"]'),
        experimental: s.experimental || null,
        notesIllustrative: /illustrative|synthetic|simulated/i.test(s.notes || ""),
        labelIllustrative: /illustrative|synthetic|simulated/i.test(last),
        words: { first: words(first), last: words(last) },
        marks: {
          svg: s.el.querySelectorAll("svg *").length,
          canvas: s.el.querySelectorAll("canvas").length,
          img: s.el.querySelectorAll("img").length,
          code: s.el.querySelectorAll("pre, code").length,
          list: s.el.querySelectorAll("li").length,
        },
        numbers: [...new Set(nums)].slice(0, 30),
        text: { first: first.slice(0, cap), last: last.slice(0, cap) },
        source: probe(s),
      });
    }
    return records;
  }

  // pdf.js (window.CracktroPdf, beside runtime.js) draws a slide's DOM into an image directly: no screenshot of the
  // live page, so no stale or mid-transition frames and no waiting for the canvas to repaint
  async function pdf() {
    if (window.CracktroPdf) return window.CracktroPdf;
    const rt = [...document.scripts].find(s => /(^|\/)runtime\.js(\?|$)/.test(s.src));
    await new Promise((ok, no) => {
      const s = document.createElement("script");
      s.src = new URL("pdf.js", rt ? rt.src : location.href).href;
      s.onload = ok;
      s.onerror = () => no(new Error("CracktroRank: could not load pdf.js"));
      document.head.append(s);
    });
    return window.CracktroPdf;
  }

  // Renders each slide at its last step (its still() frame for looping slides, finite animations finished) into a
  // 1920x1080 JPEG and POSTs it as a data URL to `${post}/${id}.jpg` (story/receive.mjs); returns the saved ids.
  async function capture(ids, { post = "http://127.0.0.1:4330", settle = 400, step = 120, quality = 0.85, bg = "#0d1117" } = {}) {
    const deck = window.CracktroDeck && window.CracktroDeck.deck();
    if (!deck) throw new Error("CracktroRank: no deck on this page (window.CracktroDeck.deck() is null)");
    const lib = await pdf();
    const list = deck.list();
    const W = 1920,
      H = 1080,
      saved = [];
    for (const id of ids) {
      const i = list.findIndex(m => m.id === id);
      if (i < 0) throw new Error(`CracktroRank: no slide #${id}`);
      if (run) run.at = saved.length;
      const s = deck.slides[i];
      for (let k = 0; deck.current() !== i && k < 60; k++) {
        deck.go(i);
        await wait(50);
      }
      await wait(settle);
      for (let k = 0; k < 40 && typeof s.onNext === "function" && s.onNext(); k++) await wait(step);
      if (typeof s.still === "function") s.still();
      else await wait(4 * settle);
      for (const a of s.el.getAnimations({ subtree: true }))
        try {
          if (a.effect && a.effect.getComputedTiming().endTime !== Infinity) a.finish();
        } catch {}
      await wait(step);
      const img = await lib.picture(s.el, { width: W, height: H, skip: el => el.classList?.contains("cr-evb-slot") });
      const c = document.createElement("canvas");
      c.width = W;
      c.height = H;
      const g = c.getContext("2d");
      g.fillStyle = bg;
      g.fillRect(0, 0, W, H);
      g.drawImage(img, 0, 0, W, H);
      img.src = "";
      const r = await fetch(`${post}/${encodeURIComponent(id)}.jpg`, { method: "POST", body: c.toDataURL("image/jpeg", quality) });
      if (!r.ok) throw new Error(`CracktroRank: receiver answered ${r.status} for #${id}`);
      saved.push(id);
    }
    return saved;
  }

  window.CracktroRank = {
    start(opts) {
      run = { done: false, error: null, at: 0, total: 0, records: null };
      extract(opts)
        .then(r => ((run.records = r), (run.done = true)))
        .catch(e => ((run.error = String(e && e.stack ? e.stack : e)), (run.done = true)));
      return true;
    },
    // background capture of slides' last steps; poll state() like start()
    shoot(ids, opts) {
      run = { done: false, error: null, at: 0, total: ids.length, records: null };
      capture(ids, opts)
        .then(r => ((run.records = r), (run.done = true)))
        .catch(e => ((run.error = String(e && e.stack ? e.stack : e)), (run.done = true)));
      return true;
    },
    state: () => run && { done: run.done, error: run.error, at: run.at, total: run.total },
    result: () => run && run.records,
    extract,
    capture,
  };
})();
