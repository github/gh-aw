window.CracktroDeck.slide({
  id: "turn-workflow-to-value",
  scope: true,
  build: ({ deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Turn Workflows to Value: a synthetic twelve-week dashboard (backlog burndown, quality, delivery)
    resetIndex();
    const N = 12,
      X0 = 46,
      X1 = 486,
      Y0 = 40,
      Y1 = 320,
      START = 1.1,
      DUR = 4.4;
    const { linear } = window.CracktroPlot;
    const { position: xs } = linear([0, N - 1], [X0, X1]);
    const ys = (v, lo, hi) => linear([lo, hi], [Y1, Y0]).position(v);
    const at = (d, w) => {
      const i = Math.min(N - 1, Math.floor(w)),
        j = Math.min(N - 1, i + 1);
      return d[i] + (d[j] - d[i]) * (w - i);
    };
    const BACKLOG = [412, 398, 371, 352, 318, 291, 262, 230, 204, 181, 157, 138],
      TREND = [412, 418, 423, 431, 436, 441, 447, 452, 458, 463, 470, 476],
      COVER = [61, 62, 64, 66, 69, 71, 74, 76, 78, 80, 82, 84],
      BUGS = [9, 8, 8, 7, 6, 5, 5, 4, 3, 3, 2, 2],
      LEAD = [52, 47, 41, 33, 28, 22, 18, 14, 11, 9, 8, 7],
      DEPLOY = [4, 5, 6, 7, 9, 10, 12, 13, 15, 16, 18, 19];
    // series: [data, lo, hi, kind, color, end label]; the last line series carries the cursor
    const PANELS = [
      [
        "Backlog burndown",
        [
          ["with agents", "#3fb950"],
          ["without, trend", "#656c76", 1],
        ],
        [
          [TREND, 0, 500, "dash", "#656c76", "476"],
          [BACKLOG, 0, 500, "area", "#3fb950", "138"],
        ],
      ],
      [
        "Quality up",
        [
          ["test coverage", "#3fb950"],
          ["escaped bugs / wk", "#9198a1"],
        ],
        [
          [BUGS, 0, 12, "bar", "#9198a1", "2"],
          [COVER, 50, 90, "area", "#3fb950", "84%"],
        ],
      ],
      [
        "Faster delivery",
        [
          ["deploys / wk", "#3fb950"],
          ["PR lead time", "#9198a1"],
        ],
        [
          [LEAD, 0, 60, "bar", "#9198a1", "7h"],
          [DEPLOY, 0, 20, "area", "#3fb950", "19"],
        ],
      ],
    ];
    const clips = [],
      cursors = [],
      panels = PANELS.map(([title, legend, series], n) => {
        let g = [startGroup(svgElement("defs")), svgElement("clipPath", { id: "tv-c" + String(n) }, svgElement("rect", { x: "0", y: "0", width: "0", height: "360" }))];
        series.forEach(
          ([, , , , c], k) =>
            (g = [
              g,
              svgElement(
                "linearGradient",
                { id: "tv-g" + String(n) + String(k), x1: "0", y1: "0", x2: "0", y2: "1" },
                svgElement("stop", { offset: "0", "stop-color": String(c), "stop-opacity": ".35" }),
                svgElement("stop", { offset: "1", "stop-color": String(c), "stop-opacity": "0" })
              ),
            ])
        );
        g = [g, endGroup];
        linear([0, 1], [Y0, Y1])
          .ticks(4)
          .forEach(({ position: gy }) => (g = [g, svgElement("line", { class: "grid", x1: String(X0 - 14), x2: String(X1 + 14), y1: String(gy), y2: String(gy) })]));
        [0, 3, 7, 11].forEach(i => (g = [g, svgElement("text", { x: String(xs(i)), y: "350", "text-anchor": "middle" }, "W", i + 1)]));
        let lx = X0 - 14;
        legend.forEach(([l, c, dash]) => {
          g = [
            g,
            dash
              ? svgElement("line", { x1: String(lx), x2: String(lx + 18), y1: "8", y2: "8", stroke: String(c), "stroke-width": "3", "stroke-dasharray": "5 4" })
              : svgElement("rect", { x: String(lx), y: "2", width: "18", height: "12", rx: "3", fill: String(c) }),
          ];
          g = [g, svgElement("text", { x: String(lx + 26), y: "14" }, l)];
          lx += 26 + l.length * 9.2 + 26;
        });
        let clipped = [],
          ends = [];
        series.forEach(([d, lo, hi, kind, c, end], k) => {
          const pts = d.map((v, i) => `${xs(i).toFixed(1)} ${ys(v, lo, hi).toFixed(1)}`),
            ey = ys(d[N - 1], lo, hi);
          if (kind === "dash") g = [g, svgElement("path", { d: "M" + String(pts.join(" L")), fill: "none", stroke: String(c), "stroke-width": "3", "stroke-dasharray": "8 7" })];
          if (kind === "bar") clipped = [clipped, d.map((v, i) => svgElement("rect", { x: String(xs(i) - 11), y: String(ys(v, lo, hi)), width: "22", height: String(Y1 - ys(v, lo, hi)), rx: "4", fill: String(c), "fill-opacity": ".6" }))];
          if (kind === "area")
            clipped = [
              clipped,
              [
                svgElement("path", { d: "M" + String(pts.join(" L")) + " L" + String(X1) + " " + String(Y1) + " L" + String(X0) + " " + String(Y1) + "Z", fill: "url(#tv-g" + String(n) + String(k) + ")" }),
                svgElement("path", { d: "M" + String(pts.join(" L")), fill: "none", stroke: String(c), "stroke-width": "5", "stroke-linejoin": "round", "stroke-linecap": "round" }),
              ],
            ];
          ends = [ends, svgElement("text", { class: "end", x: String(kind === "bar" ? X1 : X1 - 12), y: String(ey - 16), "text-anchor": String(kind === "bar" ? "middle" : "end"), style: "fill:" + String(c) }, end)];
        });
        const [d, lo, hi, , c] = series[series.length - 1];
        g = [
          g,
          [
            svgElement("g", { "clip-path": "url(#tv-c" + String(n) + ")" }, ...deckChildren(clipped)),
            svgElement("line", { class: "tv-gd", x1: "0", x2: "0", y1: String(Y0), y2: String(Y1), stroke: String(c), "stroke-opacity": ".4", "stroke-dasharray": "3 5" }),
            svgElement("circle", { r: "8", fill: String(c), stroke: "#0d1117", "stroke-width": "4" }),
            ends,
          ],
        ];
        const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
        svg.setAttribute("viewBox", "0 0 500 360");
        svg.replaceChildren(...deckChildren(g));
        clips.push(svg.querySelector("clipPath rect"));
        cursors.push([svg.querySelector("circle"), svg.querySelector(".tv-gd"), d, lo, hi]);
        return h("div", { class: "tv-p", "--i": n }, h("h4", {}, title), svg);
      });
    // [label, color, series, unit, delta]
    const KPIS = [
      ["Open backlog", "#3fb950", BACKLOG, " issues", "−67%"],
      ["Test coverage", "#3fb950", COVER, "%", "+23 pts"],
      ["PR lead time", "#3fb950", LEAD, "h", "−87%"],
      ["Deploys / week", "#3fb950", DEPLOY, "", "4.8×"],
    ];
    const vals = KPIS.map(() => h("b", {}, "0")),
      kpis = KPIS.map(([l, c, , unit, delta], i) => h("div", { class: "tv-kpi", "--c": c, "--i": i }, h("div", {}, h("i", {}, l), h("em", {}, delta)), h("span", {}, vals[i], unit ? h("small", {}, unit.trim()) : null)));
    const wk = h("b", {}, "01");
    let t0 = null,
      now = 0,
      seen = -1,
      done = false;
    return {
      group: "platform",
      evidence: {
        kind: "issue",
        title: "A real value report prompt",
        file: "Issue #38301 · Impact Efficiency Report - 2026-06-10",
        outcome: "Closed as completed",
        first: 16,
        lines: [
          "**Accepted outcomes:** 48 merged PRs (Copilot agent) + 3 completed high-priority issues (`[copilot-opt]`) = 51 total.",
          "**Mapped outcomes:** Only 3 — the three `[copilot-opt]` report-action issues carrying `high-priority` label (Objective Value 50 each), closed with `state_reason: completed`. All 48 merged PRs lack `Closes #N` links to objective issues.",
          "**AI Credits:** Partial denominator. Run-level AIC from issue footers across 15 visible workflow runs (2,156 AIC through 2026-06-09 + 60.2 AIC from the 2026-06-10 Outcome Collector run). Copilot agent PR-producing sessions are not represented.",
        ],
        mark: [16],
        note: "Impact Efficiency Report opened this issue; a maintainer closed it as completed.",
        href: "https://github.com/github/gh-aw/issues/38301",
        source: {
          kind: "yaml",
          file: ".github/workflows/objective-impact-report.md",
          first: 62,
          lines: ["### Impact Efficiency Report", "", "Report delivery, adoption, and measured attributed value as separate layers.", "Use deterministic evidence; do not use an LLM judge or invent a combined score."],
          mark: [64, 65],
          note: "gh-aw's own impact report keeps delivery, adoption and measured value as separate layers, built from deterministic evidence rather than an LLM judge.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/objective-impact-report.md?plain=1#L62-L65",
        },
      },
      id: "turn-workflow-to-value",
      notes:
        "What: An illustrative dashboard with synthetic data for a sample repository twelve weeks after enabling agentic workflows: backlog burndown, rising test coverage, fewer escaped bugs, shorter pull request lead time, more deploys.\nWhy: Outcomes, not run counts, show whether automation helps. These numbers are not measured and imply no savings; they show the kind of signals worth tracking. gh-aw's own measured history comes later, in the AW factory band.\nWhen: Pick a few outcome metrics like these before rollout, so you have a baseline to compare against.",
      enter(dir) {
        t0 = null;
        seen = -1;
        done = dir < 0;
        [...kpis, ...panels].forEach(e => e.classList.toggle("done", done));
      },
      steps: () => [done ? 1 : 0, 1],
      onNext() {
        if (t0 === null || done) return false;
        t0 = now - (START + DUR) * 1000;
        return true;
      },
      onPrev() {
        if (!done) return false;
        t0 = now;
        seen = -1;
        done = false;
        [...kpis, ...panels].forEach(e => e.classList.remove("done"));
        return true;
      },
      tick(t) {
        if (t0 === null) t0 = t - (done ? (START + DUR) * 1000 : 0);
        now = t;
        const p = Math.min(1, Math.max(0, ((t - t0) / 1000 - START) / DUR)),
          w = (1 - (1 - p) ** 2) * (N - 1),
          x = xs(w);
        clips.forEach(r => r.setAttribute("width", x + 12));
        cursors.forEach(([dot, gd, d, lo, hi]) => {
          const y = ys(at(d, w), lo, hi);
          dot.setAttribute("cx", x);
          dot.setAttribute("cy", y);
          gd.setAttribute("x1", x);
          gd.setAttribute("x2", x);
        });
        KPIS.forEach(([, , d], i) => (vals[i].textContent = Math.round(at(d, w))));
        const week = Math.round(w);
        wk.textContent = String(week + 1).padStart(2, "0");
        if (week > seen) {
          if (seen >= 0) sfx.pop(week);
          seen = week;
        }
        if (p >= 1 && !done) {
          done = true;
          [...kpis, ...panels].forEach(e => e.classList.add("done"));
          sfx.review();
        }
      },
      el: h(
        "section",
        { class: "slide tv" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Why it matters"), h("h2", { class: "pf-h" }, letters("Turn Workflows to "), letters("Value", "l-grad"))),
        h("div", { class: "tv-live" }, "acme/app · week ", wk, " / 12"),
        h("div", { class: "tv-kpis" }, kpis),
        h("div", { class: "tv-panels" }, panels),
        h("div", { class: "tv-cap" }, "Illustrative dashboard · synthetic data for a sample repository, twelve weeks after switching on agentic workflows")
      ),
    };
  },
});
