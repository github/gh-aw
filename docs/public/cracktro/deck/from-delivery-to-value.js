window.CracktroDeck.slide({
  id: "from-delivery-to-value",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement, timedStep, valueGlyph }) => {
    // From Delivery to Value: the full record of Schema Feature Coverage on gh-aw: pull requests opened and merged, all-author coverage from 71% to 100%, eight seven-day windows covering every merge, and +15 fields attributed to the 11 merges that pass every gate
    resetIndex();
    // Schema Feature Coverage, measured with refresh/from-delivery-to-value.mjs: [covered, total] every Sunday 12:00 UTC from 22 Mar 2026; the last row is LAST
    const COVER = [
      [32, 45],
      [32, 47],
      [32, 49],
      [32, 51],
      [32, 53],
      [33, 53],
      [34, 53],
      [37, 56],
      [41, 58],
      [47, 56],
      [45, 55],
      [51, 57],
      [51, 55],
      [55, 56],
      [57, 57],
      [58, 59],
      [58, 60],
      [60, 62],
      [60, 62],
      [60, 62],
      [61, 63],
      [61, 65],
      [62, 67],
      [63, 68],
      [63, 68],
      [63, 68],
      [63, 68],
      [63, 68],
      [69, 69],
      [69, 71],
      [69, 71],
      [70, 71],
      [71, 72],
      [72, 73],
      [75, 75],
      [75, 75],
    ];
    const LAST = "2026-11-17";
    // the workflow's marked pull requests: [delivered, merged or null], UTC
    const OUT = [
      ["2026-05-04T07:36", null],
      ["2026-05-04T07:36", null],
      ["2026-05-04T07:36", null],
      ["2026-05-04T07:36", null],
      ["2026-05-04T07:36", null],
      ["2026-05-04T07:36", null],
      ["2026-05-04T07:36", null],
      ["2026-05-04T07:36", null],
      ["2026-05-04T07:37", "2026-05-04T13:47"],
      ["2026-05-04T07:37", "2026-05-04T13:47"],
      ["2026-05-11T07:48", null],
      ["2026-05-11T07:48", null],
      ["2026-05-11T07:48", null],
      ["2026-05-11T07:48", null],
      ["2026-05-11T07:48", null],
      ["2026-05-11T07:49", null],
      ["2026-05-11T07:49", null],
      ["2026-05-11T07:49", null],
      ["2026-05-11T07:49", null],
      ["2026-05-18T07:55", "2026-05-18T12:37"],
      ["2026-05-18T07:55", "2026-05-18T13:14"],
      ["2026-05-18T07:55", "2026-05-18T13:57"],
      ["2026-05-18T07:55", null],
      ["2026-05-18T07:55", "2026-05-18T12:48"],
      ["2026-05-18T07:55", "2026-05-18T12:47"],
      ["2026-05-18T07:56", null],
      ["2026-05-18T07:56", "2026-05-18T12:47"],
      ["2026-05-18T07:56", "2026-05-18T12:46"],
      ["2026-05-18T07:56", "2026-05-18T12:45"],
      ["2026-06-01T08:22", null],
      ["2026-06-01T08:22", null],
      ["2026-06-01T08:22", null],
      ["2026-06-01T08:22", null],
      ["2026-06-01T08:23", null],
      ["2026-06-08T08:18", null],
      ["2026-06-15T08:39", "2026-06-15T13:21"],
      ["2026-06-15T08:39", "2026-06-15T13:21"],
      ["2026-06-15T08:40", "2026-06-15T13:22"],
      ["2026-06-15T08:40", "2026-06-15T13:20"],
      ["2026-08-17T06:46", "2026-08-17T11:24"],
      ["2026-09-28T07:08", "2026-09-28T16:37"],
      ["2026-10-19T07:09", "2026-10-19T14:15"],
      ["2026-10-26T07:11", "2026-10-26T11:57"],
      ["2026-11-02T06:47", "2026-11-02T14:24"],
    ];
    // inspected windows: [label, merged PRs, first merge, last merge, example gaps closed, fields retired, before, after-window end, 7 + 7 daily samples]
    const WIN = [
      [
        "May 4",
        2,
        "2026-05-04T13:47",
        "2026-05-04T13:47",
        2,
        0,
        [35, 54],
        [39, 58],
        [
          [33, 53],
          [33, 53],
          [33, 53],
          [33, 53],
          [33, 53],
          [34, 53],
          [34, 53],
          [37, 54],
          [36, 54],
          [37, 54],
          [37, 54],
          [37, 54],
          [37, 55],
          [37, 56],
        ],
        2,
      ],
      [
        "May 18",
        8,
        "2026-05-18T12:37",
        "2026-05-18T13:57",
        7,
        1,
        [41, 58],
        [47, 56],
        [
          [39, 58],
          [39, 58],
          [41, 58],
          [41, 58],
          [41, 58],
          [41, 58],
          [41, 58],
          [48, 57],
          [48, 57],
          [48, 57],
          [48, 57],
          [48, 56],
          [47, 56],
          [47, 56],
        ],
        null,
      ],
      [
        "Jun 15",
        4,
        "2026-06-15T13:20",
        "2026-06-15T13:22",
        4,
        0,
        [51, 55],
        [55, 56],
        [
          [50, 55],
          [51, 55],
          [51, 55],
          [51, 55],
          [51, 55],
          [51, 55],
          [51, 55],
          [55, 55],
          [55, 55],
          [54, 55],
          [54, 55],
          [54, 55],
          [55, 56],
          [55, 56],
        ],
        4,
      ],
      [
        "Aug 17",
        1,
        "2026-08-17T11:24",
        "2026-08-17T11:24",
        1,
        0,
        [61, 65],
        [63, 67],
        [
          [61, 63],
          [61, 63],
          [61, 64],
          [61, 64],
          [61, 64],
          [61, 64],
          [61, 65],
          [62, 65],
          [62, 65],
          [62, 65],
          [62, 65],
          [62, 66],
          [62, 66],
          [62, 67],
        ],
        1,
      ],
      [
        "Sep 28",
        1,
        "2026-09-28T16:37",
        "2026-09-28T16:37",
        5,
        0,
        [63, 68],
        [69, 69],
        [
          [63, 68],
          [63, 68],
          [63, 68],
          [63, 68],
          [63, 68],
          [63, 68],
          [63, 68],
          [68, 68],
          [68, 68],
          [68, 68],
          [68, 68],
          [68, 69],
          [69, 69],
          [69, 69],
        ],
        5,
      ],
      [
        "Oct 19",
        1,
        "2026-10-19T14:15",
        "2026-10-19T14:15",
        1,
        0,
        [69, 71],
        [71, 71],
        [
          [69, 71],
          [69, 71],
          [69, 71],
          [69, 71],
          [69, 71],
          [69, 71],
          [69, 71],
          [70, 71],
          [70, 71],
          [70, 71],
          [70, 71],
          [70, 71],
          [70, 71],
          [70, 71],
        ],
        1,
      ],
      [
        "Oct 26",
        1,
        "2026-10-26T11:57",
        "2026-10-26T11:57",
        1,
        0,
        [70, 71],
        [71, 72],
        [
          [69, 71],
          [70, 71],
          [70, 71],
          [70, 71],
          [70, 71],
          [70, 71],
          [70, 71],
          [71, 71],
          [71, 71],
          [71, 71],
          [71, 71],
          [71, 71],
          [71, 72],
          [71, 72],
        ],
        1,
      ],
      [
        "Nov 2",
        1,
        "2026-11-02T14:24",
        "2026-11-02T14:24",
        1,
        0,
        [71, 72],
        [73, 74],
        [
          [71, 71],
          [71, 71],
          [71, 71],
          [71, 71],
          [71, 71],
          [71, 72],
          [71, 72],
          [72, 72],
          [72, 72],
          [72, 72],
          [72, 73],
          [72, 73],
          [72, 73],
          [72, 73],
        ],
        1,
      ],
    ];
    // merges whose own window passed every gate (policy v2), of all merges; credit per window is the last WIN field
    const CREDITED = 11;
    // the window zoomed into on Deliver · Accept · Attribute
    const EXCERPT = "Sep 28";
    const DAY = 864e5,
      T0 = Date.parse("2026-03-22T12:00Z"),
      T1 = Date.parse(LAST + "T12:00Z");
    const t = s => Date.parse(s + "Z"),
      X = ms => 160 + (1530 * (ms - T0)) / (T1 - T0),
      Y = p => 40 + (100 - p) * 5,
      pc = ([c, n]) => (100 * c) / n,
      f1 = n => n.toFixed(1),
      xi = WIN.findIndex(w => w[0] === EXCERPT);
    const STATS = [
      [OUT.length, "pull requests opened by the workflow"],
      [OUT.filter(o => o[1]).length, "of them merged"],
      [`${Math.round(pc(COVER[0]))}% → ${Math.round(pc(COVER.at(-1)))}%`, "schema fields with an example · all authors"],
      [`+${WIN.reduce((n, w) => n + (w[9] ?? 0), 0)} fields`, `attributed · ${CREDITED} of ${OUT.filter(o => o[1]).length} merges credited`, "gold"],
    ];
    const stats = h(
      "div",
      { class: "dtv-stats", "--i": 0 },
      STATS.map(([b, s, k]) => h("div", { class: k ? "dtv-n " + k : "dtv-n" }, h("b", {}, String(b)), h("span", {}, s)))
    );
    // one coverage trace: weekly snapshots plus each window's daily samples and endpoints, in time order
    const pts = COVER.map((v, i) => [i < COVER.length - 1 ? T0 + i * 7 * DAY : T1, v]);
    for (const [, , f, l, , , b, e, s] of WIN) {
      s.forEach((v, d) => v && pts.push([(d < 7 ? t(f) : t(l)) + (d - 7) * DAY, v]));
      pts.push([t(f) - 6e4, b]);
      if (e) pts.push([t(l) + 7 * DAY, e]);
    }
    pts.sort((a, b) => a[0] - b[0]);
    // pull requests per UTC day: [first time, count]
    const perDay = list => [...list.reduce((m, s) => m.set(s.slice(0, 10), [m.get(s.slice(0, 10))?.[0] ?? s, (m.get(s.slice(0, 10))?.[1] ?? 0) + 1]), new Map()).values()];
    let g = svgElement("defs", {}, svgElement("clipPath", { id: "dtv-clip" }, svgElement("rect", { x: "0", y: "0", width: "0", height: "300" })));
    for (const p of [50, 75, 100]) g = [g, [svgElement("line", { class: "dtv-grid", x1: "160", x2: "1690", y1: String(Y(p)), y2: String(Y(p)) }), svgElement("text", { x: "150", y: String(Y(p) + 5), "text-anchor": "end" }, p, "%")]];
    for (let m = 3; m <= 10; m++) {
      const M = Date.UTC(2026, m, 1);
      g = [
        g,
        [
          svgElement("line", { class: "dtv-grid", x1: String(f1(X(M))), x2: String(f1(X(M))), y1: "24", y2: "508" }),
          svgElement("text", { x: String(f1(X(M))), y: "14", "text-anchor": "middle" }, new Date(M).toLocaleDateString("en", { month: "short", timeZone: "UTC" })),
        ],
      ];
    }
    g = [g, svgElement("text", { class: "dtv-hd", x: "172", y: "66" }, "SCHEMA FIELDS WITH AN EXAMPLE · ALL AUTHORS")];
    g = [
      g,
      [
        svgElement("text", { class: "dtv-hd", x: "150", y: "336", "text-anchor": "end" }, "WINDOWS"),
        svgElement("text", { x: "150", y: "358", "text-anchor": "end" }, svgElement("tspan", { fill: "#ffa657" }, "before"), " · ", svgElement("tspan", { fill: "#79c0ff" }, "after")),
        svgElement("text", { x: "150", y: "380", "text-anchor": "end" }, svgElement("tspan", { fill: "#e3b341" }, "+N credited on line")),
      ],
    ];
    g = [g, [svgElement("text", { class: "dtv-hd", x: "150", y: "457", "text-anchor": "end" }, "OPENED"), svgElement("text", { class: "dtv-hd", x: "150", y: "501", "text-anchor": "end" }, "MERGED")]];
    g = [g, svgElement("text", { class: "dtv-hi", x: "168", y: String(f1(Y(pc(COVER[0])) - 14)) }, Math.round(pc(COVER[0])), "%")];
    // [markup, the time the sweep reveals it, sound]: a window shows once its after period is complete
    const FX = [];
    // credited value: a signed label on the coverage line at the merge
    const creditMark = (T, v, n) => [
      svgElement("circle", { class: "dtv-cd", cx: String(f1(X(T))), cy: String(f1(Y(pc(v)))), r: "4" }),
      svgElement("text", { class: "dtv-cv", x: String(f1(X(T) + 6)), y: String(f1(Y(pc(v)) > 52 ? Y(pc(v)) - 9 : Y(pc(v)) + 21)) }, n > 0 ? `+${n}` : String(n)),
    ];
    WIN.forEach(([, , f, l, gaps, , , end, samples, credited], i) => {
      const y = 316 + i * 14,
        F = t(f),
        L = t(l);
      FX.push([
        [
          svgElement("rect", { class: "dtv-bb", x: String(f1(X(F - 7 * DAY))), y: String(y - 5), width: String(f1(X(F) - X(F - 7 * DAY))), height: "10", rx: "3" }),
          svgElement("rect", { class: "dtv-ab", x: String(f1(X(L))), y: String(y - 5), width: String(f1(X(L + 7 * DAY) - X(L))), height: "10", rx: "3" }),
          svgElement("text", { class: "dtv-gap", x: String(f1(X(L + 7 * DAY) + 6)), y: String(y + 5) }, end ? `+${gaps}` : "pending"),
          ...(credited ? creditMark(L, samples[7] ?? end, credited) : []),
        ],
        Math.min(L + 7 * DAY, T1),
      ]);
    });
    for (const [s, n] of perDay(OUT.map(o => o[0]))) FX.push([[valueGlyph("pr", X(t(s)), 452, 18, "dtv-po"), n > 1 ? svgElement("text", { class: "dtv-pn", x: String(f1(X(t(s)))), y: "434", "text-anchor": "middle" }, n) : ""], t(s), "d"]);
    for (const [s, n] of perDay(OUT.filter(o => o[1]).map(o => o[1])))
      FX.push([[valueGlyph("merge", X(t(s)), 496, 18, "dtv-pm"), n > 1 ? svgElement("text", { class: "dtv-pn", x: String(f1(X(t(s)))), y: "523", "text-anchor": "middle" }, n) : ""], t(s), "m"]);
    FX.push([
      [
        svgElement("circle", { class: "dtv-end", cx: String(f1(X(T1))), cy: String(f1(Y(pc(COVER.at(-1))))), r: "5" }),
        svgElement("text", { class: "dtv-hi", x: "1690", y: String(f1(Y(pc(COVER.at(-1))) - 14)), "text-anchor": "end" }, Math.round(pc(COVER.at(-1))), "%"),
      ],
      T1,
    ]);
    g = [g, FX.map(([s], i) => svgElement("g", { class: "dtv-fx", "data-fx": String(i) }, ...deckChildren(s)))];
    g = [g, svgElement("g", { "clip-path": "url(#dtv-clip)" }, svgElement("path", { class: "dtv-cov", d: "M" + String(pts.map(([T, v]) => `${f1(X(T))} ${f1(Y(pc(v)))}`).join(" L")) }))];
    // outline the window Deliver · Accept · Attribute zoomed into
    const ex0 = X(t(WIN[xi][2]) - 7 * DAY) - 10,
      ex1 = X(t(WIN[xi][3]) + 7 * DAY) + 30;
    g = [
      g,
      svgElement(
        "g",
        { class: "dtv-fx dtv-ex", "data-ex": "1" },
        svgElement("rect", { x: String(f1(ex0)), y: "24", width: String(f1(ex1 - ex0)), height: "488", rx: "8" }),
        svgElement("text", { x: String(f1((ex0 + ex1) / 2)), y: "534", "text-anchor": "middle" }, "↑ excerpt · +", WIN[xi][9], " · merged by a person")
      ),
    ];
    g = [g, svgElement("line", { class: "dtv-cur", x1: "160", x2: "160", y1: "24", y2: "508" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "dtv-svg");
    svg.setAttribute("viewBox", "0 0 1700 552");
    svg.replaceChildren(...deckChildren(g));
    const clip = svg.querySelector("#dtv-clip rect"),
      cur = svg.querySelector(".dtv-cur"),
      fx = [...svg.querySelectorAll("[data-fx]")].map(node => [node, FX[+node.dataset.fx][1], FX[+node.dataset.fx][2]]),
      exBox = svg.querySelector("[data-ex]");
    const el = h(
      "section",
      { class: "slide" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "How we determine value · the full record, Mar – Nov 2026"), h("h2", { class: "pf-h" }, letters("From Delivery to "), letters("Value", "l-grad"))),
      stats,
      h("div", { class: "dtv-chart", "--i": 1 }, svg),
      h("div", { class: "dtv-cap" }, "MEASURED · gh-aw, replayed 17 Nov 2026 · weekly main snapshots, daily in windows · textual check, not correctness · pull requests found by search · credit: gh aw value")
    );
    const SW0 = 1200,
      SW1 = 8000,
      EX = 8500,
      END = 9100;
    let quiet = false,
      seen = new Set();
    // true when cond holds; plays snd the first time, unless the presenter skipped ahead
    const past = (cond, id, snd) => {
      if (cond && !seen.has(id)) {
        seen.add(id);
        if (!quiet && snd) snd();
      }
      return cond;
    };
    const paint = (e, silent) => {
      quiet = silent;
      const S = T0 + (T1 - T0) * Math.min(1, Math.max(0, (e - SW0) / (SW1 - SW0))),
        x = f1(X(S));
      clip.setAttribute("width", f1(X(S) + 4));
      cur.setAttribute("x1", x);
      cur.setAttribute("x2", x);
      cur.style.opacity = e > SW0 && e < SW1 ? "" : "0";
      fx.forEach(([node, T, k], i) => node.classList.toggle("on", past(e > SW0 && S >= T, "fx" + i, k === "d" ? () => sfx.pop(2) : k === "m" ? () => sfx.key(0.8) : null)));
      exBox.classList.toggle(
        "on",
        past(e >= EX, "ex", () => sfx.pop(5))
      );
    };
    return {
      group: "engineering",
      experimental: "operational value",
      under: "value",
      notes:
        "What: The full record behind the previous slide, measured by a retrospective replay of gh-aw's Schema Feature Coverage workflow. The line applies the frozen value function, a textual check counting every author, to 36 weekly snapshots of main, 22 March to 17 November 2026: from 32 of 45 fields with an example (71 percent) to 75 of 75; the 39 fields present throughout went 30 to 39. Icons show 44 opened pull requests, found by producer footer (not complete history), and 19 merges. Bars are eight seven-day windows that cover every merge (112 daily samples); one May merge only retired the dependencies field.\nWhy: gh aw value credits 15 fields to 11 of the 19 merges, each measured as its own exact-parent change with its files untouched for seven days; each credited merge carries a gold +N on the line. A person merged four of them (8 fields, including the 28 September merge outlined as the excerpt); the other seven left no lifecycle record, so GitHub's merge record counts as the acceptance. The 18 May batch earns nothing: one pull request's whole diff cannot be verified, so overlap with its neighbours is unknown. Exclusive causality is never claimed.\nWhen: Use this to judge a workflow's value. gh cao is a research prototype and this is not a published result; pull requests, merges or run success alone are not value.",
      ...timedStep(END, paint, elapsed => {
        seen = new Set();
        el.classList.add("dtv-now");
        paint(elapsed, true);
        void el.offsetWidth;
        el.classList.remove("dtv-now");
      }),
      el,
    };
  },
});
