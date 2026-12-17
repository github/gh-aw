window.CracktroDeck.slide({
  id: "first-commit-to-ga",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // First commit to GA: measured gh-aw history, monthly PRs by opener account and code size, from the first commit to GA at Universe
    resetIndex();
    const NS = "http://www.w3.org/2000/svg";
    const nf = new Intl.NumberFormat("en-US");
    // Calendar months Aug 2025 – Oct 2026 (October ends at GA, 28 Oct 2026).
    const MON = ["Aug", "Sep", "Oct", "Nov", "Dec", "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct"];
    const PRS = [130, 553, 1249, 1137, 1766, 2402, 2048, 1580, 1987, 2575, 1983, 1889, 2279, 870, 1484];
    // PR origin by source issue: workflow PRs carry a gh-aw marker; Copilot PRs are split by who wrote the linked issue
    const PR_AW = [5, 122, 147, 138, 188, 155, 207, 345, 353, 765, 331, 337, 466, 230, 264];
    const PR_CCA_AW = [0, 0, 112, 323, 528, 588, 414, 345, 704, 878, 331, 951, 1140, 96, 189];
    const PR_CCA_HUMAN = [21, 10, 48, 31, 31, 65, 161, 256, 289, 210, 71, 181, 201, 168, 233];
    const PR_CCA_NONE = [7, 320, 848, 564, 962, 1439, 899, 495, 462, 602, 1114, 349, 375, 292, 125];
    const ISSUES = [128, 253, 374, 644, 783, 1342, 2784, 1970, 2392, 2805, 3267, 3815, 4590, 5384, 5914];
    const COMMITS = [199, 435, 1209, 1016, 1372, 1835, 1727, 1272, 1568, 1838, 1649, 1459, 1810, 638, 1251];
    const RELEASES = [14, 25, 44, 20, 21, 47, 97, 52, 26, 30, 34, 22, 23, 34, 36];
    const GO = [45343, 83895, 167218, 229698, 308671, 384658, 418714, 478675, 551585, 635605, 694490, 774553, 865285, 911402, 1114264];
    const JS = [4964, 18340, 31187, 56842, 60565, 90464, 125903, 153134, 188628, 242988, 283948, 326296, 372962, 397896, 571579];
    const LOC = GO.map((g, i) => g + JS[i]);
    const N = MON.length;
    const mStart = i => Date.UTC(2025, 7 + i, 1);
    const DAY = 864e5,
      T0 = Date.UTC(2025, 7, 12),
      TGA = Date.UTC(2026, 9, 28);
    const at = d => {
      const i = Math.min(N - 1, Math.floor((new Date(d).getUTCFullYear() - 2025) * 12 + new Date(d).getUTCMonth() - 7));
      return i + (d - mStart(i)) / (mStart(i + 1) - mStart(i));
    };
    const P0 = at(T0),
      PEND = at(TGA + DAY);
    const MILES = [
      [T0, "first commit", "12 Aug 2025", "#9198a1"],
      [Date.UTC(2026, 1, 13), "technical preview", "13 Feb 2026", "#c9d1d9"],
      [Date.UTC(2026, 5, 11), "public preview", "11 Jun 2026", "#c9d1d9"],
      [TGA, "GA · Universe", "28 Oct 2026", "#d2a8ff"],
    ];
    // chart frame
    const CX = 70,
      SLOT = 66,
      BW = 40,
      BASE = 600,
      TOP = 90,
      PMAX = 2600,
      LMAX = 1800000;
    const xs = p => CX + p * SLOT;
    const yP = v => BASE - ((BASE - TOP) * v) / PMAX;
    const yL = v => BASE - ((BASE - TOP) * v) / LMAX;
    const svg = document.createElementNS(NS, "svg");
    svg.setAttribute("class", "hist-svg");
    svg.setAttribute("viewBox", "0 0 1150 700");
    svg.setAttribute("role", "img");
    svg.setAttribute(
      "aria-label",
      "Measured gh-aw history: pull requests opened per month split by origin: workflow PRs, Copilot coding agent PRs from a workflow-written issue, from a human-written issue or with no linked issue, and other PRs, with total Go and JavaScript lines, from the first commit in August 2025 to general availability at GitHub Universe in October 2026"
    );
    let grid = [];
    for (const v of [0, 500, 1000, 1500, 2000, 2500])
      grid = [
        grid,
        [
          svgElement("line", { x1: String(CX - 10), x2: String(xs(N) + 6), y1: String(yP(v)), y2: String(yP(v)), class: "hist-grid" }),
          svgElement("text", { x: String(CX - 16), y: String(yP(v) + 6), class: "hist-ax", "text-anchor": "end" }, v ? `${v / 1000}k` : "0"),
        ],
      ];
    for (const v of [500000, 1000000, 1500000]) grid = [grid, svgElement("text", { x: String(xs(N) + 14), y: String(yL(v) + 6), class: "hist-ax hist-ax-l" }, v / 1e6, "M")];
    let months = [];
    MON.forEach((m, i) => {
      months = [months, svgElement("text", { x: String(xs(i + 0.5)), y: String(BASE + 30), class: "hist-ax", "text-anchor": "middle" }, m)];
      if (i === 0 || i === 5) months = [months, svgElement("text", { x: String(xs(i + 0.5)), y: String(BASE + 58), class: "hist-yr", "text-anchor": "middle" }, i ? 2026 : 2025)];
    });
    let flags = [];
    MILES.forEach(([d, label, date, c], k) => {
      const x = xs(at(d)),
        end = k === MILES.length - 1,
        ly = k % 2 ? 26 : 62;
      flags = [
        flags,
        svgElement(
          "g",
          { class: "hist-flag", "data-k": String(k), style: "--c:" + String(c) },
          svgElement("line", { x1: String(x), x2: String(x), y1: String(ly + 14), y2: String(BASE) }),
          svgElement("circle", { cx: String(x), cy: String(BASE), r: "7" }),
          svgElement("text", { x: String(x + (end ? 10 : -6)), y: String(ly - 18), "text-anchor": String(end ? "end" : "start"), class: "hist-fl" }, label),
          svgElement("text", { x: String(x + (end ? 10 : -6)), y: String(ly + 4), "text-anchor": String(end ? "end" : "start"), class: "hist-fd" }, date)
        ),
      ];
    });
    svg.replaceChildren(
      ...deckChildren([
        "\n      ",
        svgElement("g", {}, ...deckChildren(grid)),
        "\n      ",
        svgElement("g", { class: "hist-bars" }),
        "\n      ",
        svgElement("path", { class: "hist-loc", d: "" }),
        "\n      ",
        svgElement("circle", { class: "hist-loc-dot", r: "8", cx: String(CX), cy: String(BASE) }),
        "\n      ",
        svgElement("line", { class: "hist-axis", x1: String(CX - 10), x2: String(xs(N) + 6), y1: String(BASE), y2: String(BASE) }),
        "\n      ",
        svgElement("g", {}, ...deckChildren(months)),
        "\n      ",
        svgElement("g", {}, ...deckChildren(flags)),
        "\n      ",
        svgElement("line", { class: "hist-head", x1: String(CX), x2: String(CX), y1: String(TOP - 10), y2: String(BASE) }),
      ])
    );
    const barsG = svg.querySelector(".hist-bars");
    const bars = MON.map((_, i) => {
      const seg = ["hist-b-bot", "hist-b-copilot", "hist-b-human", "hist-b-none", "hist-b-other"].map(cls => {
        const r = document.createElementNS(NS, "rect");
        r.setAttribute("class", cls);
        r.setAttribute("x", xs(i + 0.5) - BW / 2);
        r.setAttribute("width", BW);
        r.setAttribute("rx", 3);
        barsG.append(r);
        return r;
      });
      return seg;
    });
    const locPath = svg.querySelector(".hist-loc"),
      locDot = svg.querySelector(".hist-loc-dot"),
      head = svg.querySelector(".hist-head"),
      flagEls = [...svg.querySelectorAll(".hist-flag")];
    // share of month i elapsed at playhead p; data spans 12 Aug 2025 to 28 Oct 2026, so the first and last months are partial
    const fr = (i, p) => {
      const a = i ? i : P0,
        b = i === N - 1 ? PEND : i + 1;
      return Math.max(0, Math.min(1, (p - a) / (b - a)));
    };
    const cum = (arr, p) => arr.reduce((s, v, i) => s + v * fr(i, p), 0);
    const snap = (arr, p) => {
      const i = Math.min(N - 1, Math.floor(p));
      return (i ? arr[i - 1] : 0) + (arr[i] - (i ? arr[i - 1] : 0)) * fr(i, p);
    };
    const dayAt = p => {
      const i = Math.min(N - 1, Math.floor(p)),
        f = Math.min(1, p - i);
      return Math.max(0, Math.min(TGA, mStart(i) + f * (mStart(i + 1) - mStart(i))) - T0) / DAY;
    };
    const TILES = [
      ["days", p => Math.round(dayAt(p)), "#9198a1", "12 Aug 2025 → 28 Oct 2026"],
      ["commits", p => cum(COMMITS, p), "#f0f6fc", "on main, all authors"],
      ["pull requests", p => cum(PRS, p), "#ab7df8", "18,137 merged"],
      ["issues", p => cum(ISSUES, p), "#ab7df8", "33,441 by the workflow bot"],
      ["releases", p => cum(RELEASES, p), "#f0f6fc", "v0.0.21 → v1.0.0"],
      ["lines of Go + JS", p => snap(LOC, p), "#f0f6fc", "incl. tests, at month end"],
    ];
    const tileVals = TILES.map(() => h("b", {}, "0"));
    const fmt = (k, v) => (k === 5 ? (v >= 1e6 ? `${(v / 1e6).toFixed(2)}M` : `${Math.round(v / 1000)}k`) : nf.format(Math.round(v)));
    const split = (title, parts) =>
      h(
        "div",
        { class: "hist-split" },
        h("div", { class: "hist-split-t" }, title),
        h(
          "div",
          { class: "hist-split-bar" },
          parts.map(([w, c]) => h("i", { style: { width: `${w}%`, background: c } }))
        ),
        h(
          "div",
          { class: "hist-split-l" },
          parts.map(([w, c, l]) => h("span", { "--c": c }, h("em", {}, `${w}%`), ` ${l}`))
        )
      );
    let p = P0,
      t0 = 0,
      lastMonth = -1,
      lastFlag = -1;
    const DUR = 9000;
    const render = () => {
      const pts = [];
      for (let i = 0; i < N; i++) {
        const g = Math.min(1, fr(i, p) * 1.4);
        const vals = [PR_AW[i], PR_CCA_AW[i], PR_CCA_HUMAN[i], PR_CCA_NONE[i], PRS[i] - PR_AW[i] - PR_CCA_AW[i] - PR_CCA_HUMAN[i] - PR_CCA_NONE[i]];
        let acc = 0;
        bars[i].forEach((r, j) => {
          const hgt = (BASE - yP(vals[j])) * g;
          r.setAttribute("y", yP(0) - acc - hgt);
          r.setAttribute("height", Math.max(0, hgt));
          acc += hgt;
        });
        if (p >= i + 1 || i === N - 1) pts.push([xs(i + 1), yL(LOC[i])]);
      }
      const cur = [xs(Math.min(p, PEND)), yL(snap(LOC, p))];
      const line = [[xs(P0), yL(0)], ...pts.filter(([x]) => x < cur[0]), cur];
      locPath.setAttribute("d", "M" + line.map(([x, y]) => `${x.toFixed(1)} ${y.toFixed(1)}`).join(" L"));
      locDot.setAttribute("cx", cur[0]);
      locDot.setAttribute("cy", cur[1]);
      head.setAttribute("x1", cur[0]);
      head.setAttribute("x2", cur[0]);
      flagEls.forEach((f, k) => f.classList.toggle("on", p >= at(MILES[k][0]) - 0.02));
      TILES.forEach(([, fn], k) => (tileVals[k].textContent = fmt(k, fn(p))));
    };
    return {
      group: "data",
      notes:
        "What: Measured, not illustrative: gh-aw's public history from the first commit on 12 August 2025 to general availability on 28 October 2026. Commits, tags and Go and JavaScript lines come from git on main; pull requests and issues from GitHub search; October is partial. Bars split pull requests by origin: 4,053 workflow PRs, 17,509 Copilot coding agent PRs (6,599 from workflow-written issues, 1,976 from issues under a person's account, 8,853 with no linked issue) and 2,451 others. 77 percent of attributed Copilot PRs started from a workflow-written issue; merge rates were 74 percent from workflow issues and 82 percent from human issues.\nWhy: It shows how much work agents originated in one project. Limitation: issues drafted in the Copilot app or CLI count as human, and account attribution is not proof of AI use.\nWhen: Use it as one project's evidence, not a benchmark.",
      enter() {
        t0 = 0;
        lastMonth = lastFlag = -1;
        p = CracktroDeck.reducedMotion() ? PEND : P0;
        render();
      },
      tick(t) {
        if (p >= PEND) return;
        if (!t0) t0 = t;
        const u = Math.min(1, (t - t0) / DUR);
        p = P0 + (PEND - P0) * (1 - (1 - u) ** 1.6);
        const m = Math.floor(p);
        if (m !== lastMonth && m < N) sfx.pop((lastMonth = m));
        const f = MILES.reduce((k, mi, j) => (p >= at(mi[0]) ? j : k), -1);
        if (f > lastFlag) {
          lastFlag = f;
          if (f > 0) sfx.notify();
        }
        render();
      },
      el: h(
        "section",
        { class: "slide", "--lg": "#d2a8ff" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Measured · gh-aw on GitHub"), h("h2", {}, letters("First commit "), letters("to GA", "l-grad"))),
        h(
          "div",
          { class: "hist-tiles" },
          TILES.map(([label, , c, sub], k) => h("div", { class: "hist-tile", "--c": c, "--i": k }, tileVals[k], h("span", {}, label), h("small", {}, sub)))
        ),
        h(
          "div",
          { class: "hist-splits" },
          split("Copilot PRs from an issue written by", [
            [77.0, "#ab7df8", "an agentic workflow"],
            [23.0, "#4493f8", "a person's account"],
          ]),
          split("Commits authored by", [
            [84.2, "#ab7df8", "agent & bot accounts"],
            [15.8, "#4493f8", "people"],
          ])
        ),
        h(
          "div",
          { class: "hist-legend" },
          h("span", { "--c": "#e2c5ff" }, "workflow PRs"),
          h("span", { "--c": "#ab7df8" }, "Copilot ← AW issue"),
          h("span", { "--c": "#4493f8" }, "Copilot ← human issue"),
          h("span", { "--c": "#ab7df84d" }, "Copilot, no issue"),
          h("span", { "--c": "#8b949e" }, "other"),
          h("span", { "--c": "#f0f6fc", class: "ln" }, "lines of code")
        ),
        svg
      ),
    };
  },
});
