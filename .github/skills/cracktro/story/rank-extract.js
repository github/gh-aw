// Cracktro story-rank extractor: runs inside a loaded cracktro deck page (classic script, no dependencies).
// Walks every slide through all its in-slide steps and records what the audience sees: heading, step count,
// visible text at the first and last step, visual mark counts and evidence/illustrative cues.
// Usage (browser canvas or CDP): evaluate this file, then `CracktroRank.start()` and poll `CracktroRank.state()`
// until `done`; `CracktroRank.result()` returns the records `rank.mjs signals --extract` expects.
(() => {
  const wait = ms => new Promise(r => setTimeout(r, ms));
  const text = el => (el.innerText || el.textContent || "").replace(/\s+/g, " ").trim();
  const words = t => (t ? t.split(" ").length : 0);
  const NUM = /(?:^|[^\w#-])(\d[\d,.]*\s?(?:%|×|x\b|k\b|M\b|ms\b|s\b|min\b|h\b|d\b)?)/g;
  let run = null;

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
      for (let k = 0; deck.current() !== i && k < 60; k++) {
        deck.go(i);
        await wait(50);
      }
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
        evidence: !!s.evidence || !!s.el.querySelector(".evb"),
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
      });
    }
    return records;
  }

  window.CracktroRank = {
    start(opts) {
      run = { done: false, error: null, at: 0, total: 0, records: null };
      extract(opts)
        .then(r => ((run.records = r), (run.done = true)))
        .catch(e => ((run.error = String(e && e.stack ? e.stack : e)), (run.done = true)));
      return true;
    },
    state: () => run && { done: run.done, error: run.error, at: run.at, total: run.total },
    result: () => run && run.records,
    extract,
  };
})();
