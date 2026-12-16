window.CracktroDeck.slide({
  id: "how-prs-land",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // How PRs land: measured time-to-merge and lines-changed distributions of merged gh-aw PRs, split by origin
    resetIndex();
    const NS = "http://www.w3.org/2000/svg";
    const nf = new Intl.NumberFormat("en-US");
    // origins: workflow PRs, Copilot from a workflow-written issue, from a human-written issue, with no linked issue, other
    const ORIG = [
      ["workflow PRs", "#e2c5ff"],
      ["Copilot ← AW issue", "#ab7df8"],
      ["Copilot ← human issue", "#4493f8"],
      ["Copilot, no issue", "#ab7df84d"],
      ["other", "#8b949e"],
    ];
    const CHARTS = [
      {
        title: "Time to merge",
        big: "51 min",
        sub: "median · 90% merged within 6.1 h",
        bins: ["<10m", "10–30m", "30m–1h", "1–6h", "6–24h", "1–7d", ">7d"],
        data: [
          [638, 447, 324, 1047, 243, 25, 0],
          [129, 1385, 957, 1879, 497, 33, 0],
          [7, 154, 230, 897, 295, 37, 3],
          [876, 1978, 1466, 2121, 425, 61, 2],
          [581, 353, 254, 553, 173, 49, 18],
        ],
        medians: ["55m", "58m", "2.2h", "39m", "35m"],
        ticks: [0, 2000, 4000, 6000],
      },
      {
        title: "Lines changed per PR",
        big: "120",
        sub: "median lines added + removed · 90% under 1,560",
        bins: ["<10", "10–49", "50–199", "200–999", "1k–5k", "5k+"],
        data: [
          [519, 1172, 676, 317, 31, 9],
          [515, 1192, 1470, 1290, 350, 63],
          [52, 177, 476, 604, 210, 104],
          [668, 1260, 1693, 2005, 1011, 292],
          [237, 373, 401, 541, 337, 92],
        ],
        medians: ["34", "102", "257", "176", "187"],
        ticks: [0, 2000, 4000, 6000],
      },
    ];
    const W = 800,
      H = 470,
      CX = 64,
      BASE = 420,
      TOP = 20,
      YMAX = 6600;
    const yv = v => BASE - ((BASE - TOP) * v) / YMAX;
    const charts = CHARTS.map((c, ci) => {
      const svg = document.createElementNS(NS, "svg");
      svg.setAttribute("class", "land-svg");
      svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
      svg.setAttribute("role", "img");
      svg.setAttribute("aria-label", `${c.title} for ${nf.format(18137)} merged gh-aw pull requests, stacked by origin`);
      const slot = (W - CX) / c.bins.length,
        bw = slot * 0.62;
      let g = [];
      for (const v of c.ticks)
        g = [
          g,
          [
            svgElement("line", { x1: String(CX - 8), x2: String(W), y1: String(yv(v)), y2: String(yv(v)), class: "hist-grid" }),
            svgElement("text", { x: String(CX - 14), y: String(yv(v) + 6), class: "hist-ax", "text-anchor": "end" }, v ? `${v / 1000}k` : "0"),
          ],
        ];
      c.bins.forEach((b, i) => (g = [g, svgElement("text", { x: String(CX + slot * (i + 0.5)), y: String(BASE + 32), class: "hist-ax", "text-anchor": "middle" }, b)]));
      svg.replaceChildren(
        ...deckChildren([svgElement("g", {}, ...deckChildren(g)), svgElement("g", { class: "land-bars" }), svgElement("line", { class: "hist-axis", x1: String(CX - 8), x2: String(W), y1: String(BASE), y2: String(BASE) })])
      );
      const gb = svg.querySelector(".land-bars");
      const rects = c.bins.map((_, i) =>
        ORIG.map(([, col]) => {
          const r = document.createElementNS(NS, "rect");
          r.setAttribute("x", CX + slot * (i + 0.5) - bw / 2);
          r.setAttribute("width", bw);
          r.setAttribute("rx", 3);
          r.setAttribute("fill", col);
          gb.append(r);
          return r;
        })
      );
      return { c, svg, rects, ci };
    });
    const render = u => {
      for (const { c, rects } of charts)
        rects.forEach((seg, i) => {
          const g = Math.max(0, Math.min(1, u * 1.6 - i * 0.1));
          const e = 1 - (1 - g) ** 3;
          let acc = 0;
          seg.forEach((r, k) => {
            const hgt = (BASE - yv(c.data[k][i])) * e;
            r.setAttribute("y", BASE - acc - hgt);
            r.setAttribute("height", Math.max(0, hgt));
            acc += hgt;
          });
        });
    };
    let t0 = 0,
      u = 0,
      lastBin = -1;
    const DUR = 2200;
    const panel = ({ c, svg, ci }) =>
      h(
        "div",
        { class: "land-panel", "--i": ci },
        h("div", { class: "land-t" }, c.title),
        h("div", { class: "land-big" }, h("b", {}, c.big), h("span", {}, c.sub)),
        svg,
        h(
          "div",
          { class: "land-med" },
          h("span", { class: "land-med-t" }, "median by origin"),
          ORIG.map(([label, col], k) => h("span", { "--c": col }, h("em", {}, c.medians[k]), ` ${label}`))
        )
      );
    return {
      group: "data",
      notes:
        "What: Measured, not illustrative: 18,137 gh-aw pull requests opened between 12 August 2025 and GA on 28 October 2026 and merged by 13 November 2026, from the GitHub API. Time to merge is merged minus created; size is additions plus deletions, including lock files. Origins use the history slide's rules. Median time to merge: 51 minutes overall, 58 from workflow-written issues, 2.2 hours from human-written issues. Median size: 120 lines overall, 102 and 257 respectively; workflow PRs are smallest at 34.\nWhy: Small, agent-originated pull requests can be reviewed quickly. This is a correlation, not proof that origin causes speed.\nWhen: Use it to argue for small scoped tasks. Issues drafted in the Copilot app or CLI count as human; account attribution is not proof of AI use.",
      enter() {
        t0 = 0;
        lastBin = -1;
        u = CracktroDeck.reducedMotion() ? 1 : 0;
        render(u);
      },
      tick(t) {
        if (u >= 1) return;
        if (!t0) t0 = t;
        u = Math.min(1, (t - t0) / DUR);
        const b = Math.floor(u * 7);
        if (b !== lastBin && b < 7) sfx.pop((lastBin = b));
        render(u);
      },
      el: h(
        "section",
        { class: "slide", "--lg": "#d2a8ff" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Measured · merged gh-aw pull requests"), h("h2", {}, letters("How PRs "), letters("land", "l-grad"))),
        h("div", { class: "land-panels" }, charts.map(panel)),
        h(
          "div",
          { class: "land-legend hist-legend" },
          ORIG.map(([label, col]) => h("span", { "--c": col }, label))
        )
      ),
    };
  },
});
