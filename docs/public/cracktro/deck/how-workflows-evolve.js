window.CracktroDeck.slide({
  id: "how-workflows-evolve",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // How workflows evolve: measured commits that changed gh-aw's own workflow Markdown, the live workflow count and a statistical look at edit sizes
    resetIndex();
    const NS = "http://www.w3.org/2000/svg";
    // Calendar months Aug 2025 – Oct 2026 (October ends at GA, 28 Oct 2026); first-parent commits on main touching .github/workflows/**/*.md
    const MON = ["Aug", "Sep", "Oct", "Nov", "Dec", "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct"];
    const AGENT = [11, 18, 225, 208, 249, 277, 161, 152, 279, 324, 293, 229, 399, 97, 100];
    const PEOPLE = [19, 48, 70, 50, 52, 69, 73, 16, 22, 41, 16, 5, 19, 4, 161];
    // live workflows (top-level .md files) at month end
    const WF = [16, 4, 65, 90, 128, 147, 162, 179, 205, 237, 258, 266, 297, 300, 349];
    // lines added + removed in workflow .md files per commit
    const SIZE_BINS = ["1–2", "3–9", "10–29", "30–99", "100–299", "300–999", "1k+"];
    const SIZE = [621, 793, 726, 777, 524, 218, 28];
    const N = MON.length;
    const W = 1060,
      H = 470,
      CX = 60,
      BASE = 400,
      TOP = 20,
      YMAX = 450,
      SLOT = (W - CX - 70) / N,
      BW = SLOT * 0.6;
    const xs = p => CX + p * SLOT;
    const { position: y } = window.CracktroPlot.linear([0, YMAX], [BASE, TOP]);
    const main = document.createElementNS(NS, "svg");
    main.setAttribute("class", "evo-svg");
    main.setAttribute("viewBox", `0 0 ${W} ${H}`);
    main.setAttribute("role", "img");
    main.setAttribute(
      "aria-label",
      "Measured: commits on gh-aw's main branch that changed workflow Markdown, per month, split into agent and bot accounts and people, with the number of live workflows at month end, from August 2025 to general availability in October 2026"
    );
    let g = [];
    for (const v of [0, 100, 200, 300, 400])
      g = [
        g,
        [
          svgElement("line", { x1: String(CX - 8), x2: String(xs(N) + 6), y1: String(y(v)), y2: String(y(v)), class: "hist-grid" }),
          svgElement("text", { x: String(CX - 14), y: String(y(v) + 6), class: "hist-ax", "text-anchor": "end" }, v),
          svgElement("text", { x: String(xs(N) + 16), y: String(y(v) + 6), class: "hist-ax evo-ax-r" }, v),
        ],
      ];
    MON.forEach((m, i) => {
      g = [g, svgElement("text", { x: String(xs(i + 0.5)), y: String(BASE + 30), class: "hist-ax", "text-anchor": "middle" }, m)];
      if (i === 0 || i === 5) g = [g, svgElement("text", { x: String(xs(i + 0.5)), y: String(BASE + 58), class: "hist-yr", "text-anchor": "middle" }, i ? 2026 : 2025)];
    });
    main.replaceChildren(
      ...deckChildren([
        svgElement("g", {}, ...deckChildren(g)),
        svgElement("g", { class: "evo-bars" }),
        svgElement("path", { class: "evo-wf", d: "" }),
        svgElement("circle", { class: "evo-wf-dot", r: "8", cx: String(xs(0.5)), cy: String(y(WF[0])) }),
        svgElement("line", { class: "hist-axis", x1: String(CX - 8), x2: String(xs(N) + 6), y1: String(BASE), y2: String(BASE) }),
      ])
    );
    const mk = (parent, cls, fill) => {
      const r = document.createElementNS(NS, "rect");
      if (cls) r.setAttribute("class", cls);
      if (fill) r.setAttribute("fill", fill);
      r.setAttribute("rx", 3);
      parent.append(r);
      return r;
    };
    const barsG = main.querySelector(".evo-bars");
    const bars = MON.map((_, i) =>
      ["hist-b-copilot", "hist-b-human"].map(cls => {
        const r = mk(barsG, cls);
        r.setAttribute("x", xs(i + 0.5) - BW / 2);
        r.setAttribute("width", BW);
        return r;
      })
    );
    const wfPath = main.querySelector(".evo-wf"),
      wfDot = main.querySelector(".evo-wf-dot");
    // size histogram
    const SW = 560,
      SX = 50,
      SYMAX = 900,
      sslot = (SW - SX) / SIZE.length,
      sbw = sslot * 0.66;
    const { position: sy } = window.CracktroPlot.linear([0, SYMAX], [BASE, TOP]);
    const side = document.createElementNS(NS, "svg");
    side.setAttribute("class", "evo-svg");
    side.setAttribute("viewBox", `0 0 ${SW} ${H}`);
    side.setAttribute("role", "img");
    side.setAttribute("aria-label", "Measured: distribution of lines added plus removed in workflow Markdown per commit, on log-spaced bins; median 18 lines");
    let sg = [];
    for (const v of [0, 200, 400, 600, 800])
      sg = [
        sg,
        [svgElement("line", { x1: String(SX - 8), x2: String(SW), y1: String(sy(v)), y2: String(sy(v)), class: "hist-grid" }), svgElement("text", { x: String(SX - 14), y: String(sy(v) + 6), class: "hist-ax", "text-anchor": "end" }, v)],
      ];
    SIZE_BINS.forEach((b, i) => (sg = [sg, svgElement("text", { x: String(SX + sslot * (i + 0.5)), y: String(BASE + 30), class: "hist-ax evo-sx", "text-anchor": "middle" }, b)]));
    // median 18 sits in the 10–29 bin; place the marker by log position within it
    const mx = SX + sslot * (2 + Math.log(18 / 10) / Math.log(30 / 10));
    sg = [sg, svgElement("text", { x: String(SX + sslot * 3.5), y: String(BASE + 58), class: "hist-yr", "text-anchor": "middle" }, "lines per commit (log bins)")];
    side.replaceChildren(
      ...deckChildren([
        svgElement("g", {}, ...deckChildren(sg)),
        svgElement("g", { class: "evo-sbars" }),
        svgElement("line", { class: "hist-head", x1: String(mx), x2: String(mx), y1: String(TOP + 10), y2: String(BASE) }),
        svgElement("text", { x: String(mx + 8), y: String(TOP + 24), class: "evo-med" }, "median 18"),
        svgElement("line", { class: "hist-axis", x1: String(SX - 8), x2: String(SW), y1: String(BASE), y2: String(BASE) }),
      ])
    );
    const sbG = side.querySelector(".evo-sbars");
    const sbars = SIZE.map((_, i) => {
      const r = mk(sbG, "", "#8b949e");
      r.setAttribute("x", SX + sslot * (i + 0.5) - sbw / 2);
      r.setAttribute("width", sbw);
      return r;
    });
    const ease = v => 1 - (1 - Math.max(0, Math.min(1, v))) ** 3;
    const render = u => {
      const p = u * N;
      const pts = [];
      for (let i = 0; i < N; i++) {
        const e = ease((p - i) * 1.5);
        const ha = (BASE - y(AGENT[i])) * e,
          hp = (BASE - y(PEOPLE[i])) * e;
        bars[i][0].setAttribute("y", BASE - ha);
        bars[i][0].setAttribute("height", ha);
        bars[i][1].setAttribute("y", BASE - ha - hp);
        bars[i][1].setAttribute("height", hp);
        if (p >= i) pts.push([xs(i + 0.5), y(WF[i])]);
      }
      const k = Math.min(N - 1, Math.floor(p)),
        f = Math.min(1, p - k);
      const cur = k < N - 1 ? [xs(k + 0.5 + f), y(WF[k] + (WF[k + 1] - WF[k]) * f)] : [xs(N - 0.5), y(WF[N - 1])];
      const line = [...pts, cur];
      wfPath.setAttribute("d", "M" + line.map(([a, b]) => `${a.toFixed(1)} ${b.toFixed(1)}`).join(" L"));
      wfDot.setAttribute("cx", cur[0]);
      wfDot.setAttribute("cy", cur[1]);
      sbars.forEach((r, i) => {
        const hgt = (BASE - sy(SIZE[i])) * ease(u * 2.2 - 0.9 - i * 0.08);
        r.setAttribute("y", BASE - hgt);
        r.setAttribute("height", hgt);
      });
    };
    let t0 = 0,
      u = 0,
      lastMonth = -1;
    const DUR = 4200;
    const FACTS = [
      ["ρ = −0.03", "edit size vs date · Spearman: no trend", "#f0f6fc"],
      ["p = 0.22", "Mann–Whitney, before vs after Mar 2026 · both medians 18", "#f0f6fc"],
      ["4.5 → 0.75", "commits per live workflow per month, Oct ’25 → Oct ’26", "#d2a8ff"],
      ["61%", "of lines changed sit in the largest 10% of commits", "#f0f6fc"],
      ["G = 0.52", "Gini of edits over 527 workflow files", "#f0f6fc"],
    ];
    return {
      group: "data",
      notes:
        "What: Measured, not illustrative: first-parent commits on gh-aw main from 12 August 2025 to GA on 28 October 2026, Pacific time. 3,687 of 18,045 changed workflow Markdown under .github/workflows; lock files excluded. Live workflows: 545 created, 196 retired, 349 left. 82 percent of these commits came from agent and bot accounts, though people may have used AI too. Sizes are heavy-tailed: median 18 lines; the top 10 percent carry 61 percent of lines. Spearman date-size correlation is -0.03; a Mann-Whitney test before and after 1 March 2026 gives p about 0.22, so no detectable shift. Commits per live workflow per month fell from 4.5 to 0.75; edits concentrate with Gini 0.52.\nWhy: Workflows settle after creation, then get small tuning edits.\nWhen: Plan for small ongoing maintenance, not rewrites.",
      enter() {
        t0 = 0;
        lastMonth = -1;
        u = CracktroDeck.reducedMotion() ? 1 : 0;
        render(u);
      },
      tick(t) {
        if (u >= 1) return;
        if (!t0) t0 = t;
        u = Math.min(1, (t - t0) / DUR);
        const m = Math.floor(u * N);
        if (m !== lastMonth && m < N) sfx.pop((lastMonth = m));
        render(u);
      },
      el: h(
        "section",
        { class: "slide", "--lg": "#d2a8ff" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Measured · workflow Markdown on gh-aw main"), h("h2", {}, letters("How workflows "), letters("evolve", "l-grad"))),
        h(
          "div",
          { class: "evo-main", "--i": 0 },
          h("div", { class: "land-t" }, "Commits per month · live workflows"),
          h("div", { class: "land-big" }, h("b", {}, "3,687"), h("span", {}, "commits changed a workflow .md · 545 created, 196 retired, 349 live")),
          h("div", { class: "hist-legend" }, h("span", { "--c": "#ab7df8" }, "agent & bot accounts · 82%"), h("span", { "--c": "#4493f8" }, "people · 18%"), h("span", { "--c": "#f0f6fc", class: "ln" }, "live workflows")),
          main
        ),
        h("div", { class: "evo-side", "--i": 1 }, h("div", { class: "land-t" }, "Lines changed per commit"), h("div", { class: "land-big" }, h("b", {}, "18"), h("span", {}, "median · p90 209 · 71% touch one file")), side),
        h(
          "div",
          { class: "evo-facts" },
          FACTS.map(([big, txt, c], i) => h("div", { class: "evo-fact", "--c": c, "--i": i }, h("b", {}, big), h("span", {}, txt)))
        )
      ),
    };
  },
});
