window.CracktroDeck.slide({
  id: "index-and-search",
  scope: true,
  build: ({ h, letters, repoWidget, resetIndex, sfx }) => {
    // Index & search: the agent reads the hits, not the files. An indexing job (contents: read) runs qmd update and embed and hands the index over (artifact this run, cache-memory next run); the agent job (contents: none, no checkout) only queries it; illustrative bars on one scale: ~180k tokens of whole files versus ~9k of query + get
    resetIndex();
    const tags = list =>
      h(
        "div",
        { class: "ix-tags" },
        list.map(t => h("span", {}, t))
      );
    const rows = (list, cls = () => "") => list.map((s, i) => h("div", { class: `ix-row${cls(i)}`, "--d": i }, s));
    const idxRows = rows(["$ sparse checkout  docs/", "$ qmd update       changed docs", "$ qmd embed        new vectors only", "↑ upload artifact  qmd-index"]);
    const agtRows = rows(["→ query  lex + vec + hyde → 2 hits", "→ get    permissions.md  40 lines", "→ get    safe-outputs.md 30 lines", "✕ update · embed   not allowed tools"], i => (i === 3 ? " no" : ""));
    const idx = h("div", { class: "ix-job", style: { left: "110px", width: "680px" } }, h("i", {}, "INDEXING JOB · NO AGENT"), tags(["contents: read", "deterministic steps"]), idxRows);
    const agt = h("div", { class: "ix-job", style: { left: "1130px", width: "680px" } }, h("i", {}, "AGENT JOB · SANDBOXED"), tags(["contents: none", "checkout: false"]), agtRows);
    const hands = [
      h("div", { class: "ix-hand", "--d": 4, style: { top: "380px" } }, "artifact →", h("small", {}, "this run's index")),
      h("div", { class: "ix-hand", "--d": 5, style: { top: "480px" } }, "cache-memory →", h("small", {}, "the next run's start")),
    ];
    const wall = h("div", { class: "ix-wall" }, h("span", {}, "JOB BOUNDARY"));
    // one linear scale from zero: 1200px = 180k tokens, ticks every 10k
    const PX = 1200 / 180;
    const bar = (title, sub, k, color, valColor) => {
      const fill = h("div", { class: "ix-fill", "--bc": color });
      const val = h("div", { class: "ix-val", "--vc": valColor });
      const row = h("div", { class: "ix-bar" }, h("b", {}, title, h("small", {}, sub)), h("div", { class: "ix-trk" }, fill), val);
      const set = on => {
        fill.style.width = on ? `${k * PX}px` : "0px";
        val.style.left = `${330 + (on ? k * PX : 0) + 22}px`;
        val.textContent = on ? `≈${k}k` : "?";
      };
      return { row, set };
    };
    const whole = bar("Read whole files", "40 docs · needs a checkout", 180, "#db6d28", "#ffa657");
    const hits = bar("Query, then get", "2 hits · 2 passages", 9, "#4493f8", "#79c0ff");
    const big = h("div", { class: "ix-big" }, h("b", {}, "≈20×"), h("span", {}, "fewer tokens", h("small", {}, "same answer · no checkout")));
    const tok = h("div", { class: "ix-tok" }, h("header", {}, "TOKENS TO ANSWER ONE QUESTION", h("span", { class: "ix-ill" }, "ILLUSTRATIVE · SYNTHETIC COUNTS"), "ticks every 10k"), whole.row, hits.row, big);
    const shared = h("div", { class: "ix-shared" }, h("b", {}, "imports: [shared/qmd.md]"), " adds the indexing job, both handoffs and the query-only search server");
    const repo = repoWidget(1112365301, "qmd", 31177, "ix-rw");
    const evb = CracktroDeck.evidence({
      kind: "yaml",
      title: "The documented indexing job",
      file: "docs/src/content/docs/experimental/qmd.md",
      first: 69,
      lines: ["jobs:", "  indexing:", "    runs-on: ubuntu-latest", "    permissions:", "      contents: read", "    restore-memory: true"],
      mark: [70, 73],
      note: "The documented QMD example builds the index in a plain custom job, the only job granted contents: read; the consuming agent runs with checkout off and only queries it.",
      href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/experimental/qmd.md?plain=1#L69-L74",
    });
    evb.classList.add("ix-evb");
    const el = h(
      "section",
      {
        class: "slide ix",
        "aria-label":
          "The agent reads the hits, not the files. An indexing job with contents read builds a search index and hands it over; the agent job with contents none and no checkout can only query it and get passages. Illustrative token counts: about 180k to read whole files versus about 9k, roughly 20 times fewer.",
      },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "The agent queries an index instead of reading files"), h("h2", {}, letters("Read the hits, "), letters("not the files", "l-grad"))),
      idx,
      wall,
      ...hands,
      agt,
      tok,
      shared,
      repo.el,
      evb
    );
    // 0 whole-file cost · 1 indexing job + handoffs · 2 agent query/get, short bar revealed · 3 ≈20× and the missing write tools
    const LAST = 3;
    let step = 0;
    const show = (k, instant) => {
      step = k;
      el.classList.toggle("ix-now", !!instant);
      if (!instant && k === 0) {
        whole.set(false);
        void whole.row.offsetWidth;
      }
      whole.set(true);
      hits.set(k >= 2);
      idx.classList.toggle("on", k >= 1);
      idxRows.forEach(r => r.classList.toggle("on", k >= 1));
      hands.forEach(r => r.classList.toggle("on", k >= 1));
      agt.classList.toggle("on", k >= 2);
      agtRows.forEach((r, i) => r.classList.toggle("on", i < 3 ? k >= 2 : k >= 3));
      big.classList.toggle("on", k >= 3);
      if (instant) (void el.offsetWidth, el.classList.remove("ix-now"));
    };
    return {
      group: "engineering",
      key: "index",
      id: "index-and-search",
      experimental: "QMD search",
      notes:
        "What: An illustrative run with synthetic docs and token counts: about 180k tokens to read 40 whole docs versus about 9k for one query plus two get passages. A plain custom job with contents: read runs qmd update and qmd embed and uploads the index as an artifact for this run; cache-memory carries it to the next run. The agent job runs with contents: none and checkout: false, and its qmd MCP server allows only query, get, multi_get and status. The badge shows qmd's live star count.\nWhy: Agents spend much of their budget reading whole files; with no update or embed tool, the agent also cannot rebuild or poison the index.\nWhen: Use it for large docs or code that agents search repeatedly. QMD support is experimental.",
      enter(dir) {
        repo.load();
        show(dir < 0 ? LAST : 0, dir < 0 || CracktroDeck.reducedMotion());
      },
      steps: () => [step, LAST],
      onNext() {
        if (step >= LAST) return false;
        show(step + 1, CracktroDeck.reducedMotion());
        step === LAST ? sfx.notify(false) : sfx.step();
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        show(step - 1, true);
        sfx.step(-1);
        return true;
      },
      el,
    };
  },
});
