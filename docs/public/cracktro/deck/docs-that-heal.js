window.CracktroDeck.slide({
  id: "docs-that-heal",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, kpi, letters, resetIndex, sfx, startGroup, svgElement, withPrompt }) => {
    // Docs that heal: an updater writes docs from merged code, unbloat and glossary agents simplify them, the noob tester reads them as a newcomer, and a healer fixes what was missed and teaches the updater a new rule
    resetIndex();
    const VW = 2160,
      VH = 680,
      PY = 168,
      PH = 372,
      PW = 540,
      PX = [40, 810, 1580],
      AY = 300;
    const ico = aw.icon;
    // wraps custom markup in an evidence node: the runtime's button attributes and a dashed halo [x, y, w, h, rx] behind it
    const evg = ({ evidence }, [hx, hy, hw, hh, hr], inner) => {
      const el = aw.agent({ x: 0, y: 0, evidence });
      el.setAttribute("class", "fm-tooltip fm-evidence");
      el.replaceChildren(...deckChildren([svgElement("rect", { class: "fm-halo", x: String(hx), y: String(hy), width: String(hw), height: String(hh), rx: String(hr) }), inner]));
      return el;
    };
    const agent = (id, c, y, w, label, cls, ev) => {
      const x = c - (w - 34) / 2;
      return evg(
        ev,
        [x - 48, y - 48, w + 62, 96, 48],
        svgElement(
          "g",
          { class: "fm-task", id: String(id) },
          ...deckChildren(
            svgElement("g", { class: "fm-pill " + String(cls) }, svgElement("rect", { x: String(x), y: String(y - 25), width: String(w), height: "50", rx: "25" }), svgElement("text", { x: String(x + 18 + w / 2), y: String(y + 8) }, label)),
            "\n      ",
            svgElement("circle", { cx: String(x), cy: String(y), r: "34", fill: String(cls ? "#238636" : "#8957e5") }),
            ico("copilot", x, y + 1, 38)
          )
        )
      );
    };
    // an illustrative, simplified example: the updater's own workflow, a docs page it edits and the noob tester's report
    const PANELS = [
      [
        "daily-doc-updater.md",
        "WORKFLOW",
        [
          ["q", "---"],
          ["", "on: daily"],
          ["", "safe-outputs: create-pull-request"],
          ["q", "---"],
          ["h", "# Daily Doc Updater"],
          ["", "- Read PRs merged since yesterday"],
          ["", "- Document new flags and examples"],
          ["add", "+ - Explain value formats of flags"],
        ],
      ],
      [
        "docs/reference/frontmatter.md",
        "DOCS",
        [
          ["h", "## stop-after"],
          ["add", "+ Stop a schedule at a deadline,"],
          ["add", "+ e.g. stop-after: +48h."],
          ["", "  This is a really useful option"],
          ["", "  that you can use whenever you"],
          ["", "  want things to stop running."],
          ["api", "  → glossary: stop-after"],
          ["add", "+ Units: m, h, d, w (e.g. +48h)."],
        ],
      ],
      [
        "noob-tester-report.md",
        "TEST",
        [
          ["fn", "walk the docs as a newcomer"],
          ["", "  install the extension"],
          ["", "  quick start, steps 1-3"],
          ["", "  find stop-after"],
          ["", "  what does +48h mean?"],
          ["q", ""],
          ["fail", "issue: explain the +48h format"],
        ],
      ],
    ];
    // [edge id, path, color, label, lx, ly, anchor]
    const EDGES = [
      ["dhE0", "M124 106 H232", "p", ["merged"], 178, 90, "middle"],
      ["dhE1", `M${PX[0] + PW + 6} ${AY} H${PX[1] - 8}`, "p", ["docs PR from", "merged code"], 695, AY - 56, "middle"],
      ["dhE2", `M${PX[1] + PW + 6} ${AY} H${PX[2] - 8}`, "p", ["read it as a", "newcomer would"], 1465, AY - 56, "middle"],
      ["dhE3", `M${PX[2] + PW / 2} ${PY + PH + 4} V618 H1214`, "g", ["missed gaps"], 1560, 600, "middle"],
      ["dhE5", `M1104 590 V${PY + PH + 10}`, "g", [], 0, 0, "middle"],
      ["dhE4", `M950 618 H${PX[0] + PW / 2} V${PY + PH + 10}`, "g", ["fix the gap, teach the updater"], 600, 600, "middle"],
    ];
    let g = svgElement("defs", {}, ...deckChildren("\n      ", aw.arrow("dhP", "#ab7df8"), "\n      ", aw.arrow("dhG", "#3fb950")));
    g = [
      g,
      aw.lanes(
        [
          [0, 695, "WRITE"],
          [695, 1465, "SIMPLIFY"],
          [1465, VW, "TEST · HEAL"],
        ],
        { id: "dhLane", width: VW, height: VH - 90 }
      ),
    ];
    const sp = s => s.replace(/ /g, "\u00a0");
    PANELS.forEach(([file, tag, lines], i) => {
      const x = PX[i];
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "sdd-panel", id: "dhP" + String(i) })),
          svgElement("rect", { class: "sdd-card", x: String(x), y: String(PY), width: String(PW), height: String(PH), rx: "16" }),
          "\n        ",
          svgElement("line", { class: "sdd-hd", x1: String(x), y1: String(PY + 50), x2: String(x + PW), y2: String(PY + 50) }),
          "\n        ",
          svgElement("text", { class: "sdd-file", x: String(x + 22), y: String(PY + 33) }, file),
          svgElement("text", { class: "sdd-tag", x: String(x + PW - 22), y: String(PY + 32) }, tag),
        ],
      ];
      lines.forEach(([c, s], j) => {
        const y = PY + 88 + j * 32;
        g = [g, svgElement("text", { class: "sdd-ln " + String(c), id: "dhL" + String(i) + "_" + String(j), x: String(x + 24), y: String(y) }, sp(s))];
        if (i === 2 && j >= 1 && j <= 4) g = [g, svgElement("text", { class: "sdd-ck", id: "dhCk" + String(j), x: String(x + PW - 26), y: String(y + 1) }, "✓")];
        if (i === 2 && j === 4) g = [g, svgElement("text", { class: "dh-x", id: "dhX4", x: String(x + PW - 26), y: String(y + 1) }, "✗")];
      });
      g = [g, endGroup];
    });
    g = [g, svgElement("rect", { class: "sdd-scan", id: "dhScan", x: String(PX[1] + 4), y: String(PY + 56), width: String(PW - 8), height: "5", rx: "2" })];
    g = [g, svgElement("text", { class: "sdd-stamp", id: "dhStamp", x: String(PX[1] + PW - 24), y: String(PY + PH - 22) }, "Unbloat: −3 lines")];
    for (const [id, d, c, lab, lx, ly, an] of EDGES) {
      g = [g, svgElement("path", { class: "fm-wire " + String(c), id: String(id), d: String(d), "marker-end": "url(#dh" + String(c === "g" ? "G" : "P") + ")" })];
      if (lab.length)
        g = [g, svgElement("text", { class: "mra-l " + String(c), x: String(lx), y: String(ly), "text-anchor": String(an) }, ...deckChildren(lab.map((l, k) => svgElement("tspan", { x: String(lx), dy: String(k ? 26 : 0) }, l))))];
    }
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "markdown",
            title: "Real merged-PR scan",
            file: ".github/workflows/daily-doc-updater.md",
            first: 142,
            lines: [
              "### 1. Scan Recent Activity (Last 24 Hours)",
              "",
              "First, search for merged pull requests from the last 24 hours.",
              "",
              "Use the mounted GitHub CLI tools to:",
              "- Search for pull requests merged in the last 24 hours using `github search_pull_requests` with a query like: `repo:${{ github.repository }} is:pr is:merged merged:>=YYYY-MM-DD` (replace YYYY-MM-DD with yesterday's date)",
            ],
            mark: [144, 147],
            note: "Each day the updater starts from the pull requests merged in the last 24 hours.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-doc-updater.md?plain=1#L142-L147",
          },
        },
        [50, 68, 76, 76, 38],
        svgElement("g", { class: "fm-task", id: "dhMerge" }, ...deckChildren(aw.badge({ x: 88, y: 106, r: 32, icon: "merge", size: 30 })))
      ),
    ];
    g = [
      g,
      [
        [
          agent("dhUpdater", 400, 106, 240, "Doc Updater", "", {
            evidence: {
              kind: "yaml",
              title: "Real doc updater",
              file: ".github/workflows/daily-doc-updater.md",
              first: 23,
              lines: ["safe-outputs:", "  create-pull-request:", "    auto-merge: true", "    expires: 1d", "    labels:", "    - documentation", "    - automation"],
              mark: [24, 25],
              note: "The Daily Documentation Updater writes its changes as a documentation pull request set to auto-merge.",
              href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-doc-updater.md?plain=1#L23-L29",
            },
          }),
          agent("dhUnbloat", 1080, 106, 300, "Unbloat · Glossary", "", {
            evidence: {
              kind: "markdown",
              title: "Real unbloat editor",
              file: ".github/workflows/unbloat-docs.md",
              first: 211,
              lines: [
                "# Documentation Unbloat Workflow",
                "",
                "You are a technical documentation editor focused on **clarity and conciseness**. Your task is to scan documentation files and remove bloat while preserving all essential information.",
              ],
              mark: [213],
              note: "Documentation Unbloat trims verbose pages; the Glossary Maintainer is a separate workflow that keeps terms in sync.",
              href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/unbloat-docs.md?plain=1#L211-L213",
            },
          }),
        ],
        agent("dhTester", 1850, 106, 240, "Noob Tester", "", {
          evidence: {
            kind: "markdown",
            title: "Real noob tester",
            file: ".github/workflows/docs-noob-tester.md",
            first: 137,
            lines: [
              "# Documentation Noob Testing",
              "",
              "You are a brand new user trying to get started with GitHub Agentic Workflows for the first time. Your task is to navigate through the documentation site, follow the getting started guide, and identify any confusing, broken, or unclear steps.",
            ],
            mark: [139],
            note: "The noob tester walks the docs site as a first-time user and reports confusing or broken steps.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/docs-noob-tester.md?plain=1#L137-L139",
          },
        }),
      ],
    ];
    g = [
      g,
      agent("dhHealer", 1080, 618, 220, "Doc Healer", "g", {
        evidence: {
          kind: "yaml",
          title: "Real doc healer",
          file: ".github/workflows/daily-doc-healer.md",
          first: 24,
          lines: ["safe-outputs:", "  create-issue:", "    assignees:", "    - copilot", "    expires: 3d", "    labels:", "    - documentation", "    - automation", '    title-prefix: "[doc-healer] "', "  create-pull-request:"],
          mark: [25, 28],
          note: "Each healer rule is an issue assigned to Copilot that expires after 3 days: one nobody fixes in time is closed by the bot as not planned, which is not a maintainer rejection.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-doc-healer.md?plain=1#L24-L33",
        },
      }),
    ];
    g = [g, svgElement("circle", { class: "fm-dot sdd-dot", r: "9" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg mra-svg sdd-svg dh-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".sdd-dot"),
      scan = $("dhScan");
    const cues = aw.cues({ svg, dot, pop: k => sfx.pop(k) });
    const CYC = 18000;
    let t0 = 0,
      cyc = -1,
      scanAt = 0;
    const on = (id, cls = "on") => $(id).classList.add(cls);
    const script = () => {
      const { at, flight } = cues.clear();
      at(200, () => (on("dhLane0"), on("dhP0"), on("dhMerge")));
      [0, 1, 2, 3, 4, 5, 6].forEach(j => at(400 + j * 170, () => (on(`dhL0_${j}`), sfx.key(0.5))));
      flight(1500, "dhE0", 500, "#ab7df8", 0);
      at(2000, () => on("dhUpdater"));
      flight(2200, "dhE1", 1000, "#ab7df8", 1);
      at(3200, () => (on("dhLane1"), on("dhP1"), [0, 3, 4, 5].forEach(j => on(`dhL1_${j}`))));
      at(3600, () => (on("dhL1_1"), sfx.key(0.6)));
      at(3850, () => (on("dhL1_2"), sfx.key(0.6)));
      at(4300, () => on("dhUnbloat"));
      at(4400, () => (scanAt = 4400));
      [3, 4, 5].forEach((j, k) => at(4800 + k * 300, () => (on(`dhL1_${j}`, "gone"), sfx.pop(2 + k))));
      at(5800, () => ((scanAt = 0), (scan.style.opacity = 0), on("dhStamp"), on("dhL1_6"), sfx.key(0.7)));
      at(6300, () => on("dhTester"));
      flight(6400, "dhE2", 1000, "#ab7df8", 5);
      at(7400, () => (on("dhLane2"), on("dhP2"), on("dhL2_0"), sfx.key(0.6)));
      [1, 2, 3, 4].forEach((j, k) => {
        at(7700 + k * 420, () => (on(`dhL2_${j}`), sfx.key(0.5)));
        at(7950 + k * 420, () => (j === 4 ? (on("dhX4"), sfx.omen()) : (on(`dhCk${j}`), sfx.pop(5 + k))));
      });
      at(9700, () => (on("dhL2_6"), on("dhP2", "bad"), sfx.notify()));
      flight(10000, "dhE3", 1100, "#3fb950", 6);
      at(11100, () => (on("dhHealer"), sfx.key(0.8)));
      flight(11300, "dhE5", 500, "#3fb950", 7);
      at(11800, () => (on("dhL1_7"), on("dhP1", "ok"), sfx.pop(8)));
      flight(12100, "dhE4", 1300, "#3fb950", 8);
      at(13400, () => (on("dhL0_7"), on("dhP0", "ok"), sfx.review()));
      at(14000, () => ($("dhX4").classList.remove("on"), on("dhCk4"), $("dhP2").classList.remove("bad"), on("dhP2", "ok"), sfx.pop(9)));
    };
    // measured: merged [docs] PRs per agent (10 Oct 2025 to 5 Dec 2026) and [doc-healer] issues by day since 26 Feb 2026;
    // u = rule merged into the updater's prompt, h = merged elsewhere (healer prompt or docs),
    // c = closed as completed without a fix PR, e = closed by the bot at the issue's 3-day expiry (not a maintainer rejection)
    const RULES = [
      [0, "u"],
      [19, "u"],
      [32, "c"],
      [38, "u"],
      [44, "h"],
      [48, "u"],
      [52, "u"],
      [56, "u"],
      [77, "h"],
      [85, "h"],
      [93, "u"],
      [112, "e"],
      [115, "e"],
      [116, "e"],
      [117, "e"],
      [123, "e"],
      [125, "u"],
      [126, "e"],
      [132, "h"],
      [136, "e"],
      [144, "e"],
      [146, "e"],
      [149, "e"],
      [155, "u"],
      [195, "e"],
      [207, "e"],
      [243, "e"],
      [244, "e"],
      [246, "e"],
    ];
    const TW = 600,
      TY = 96,
      TX = d => 10 + (d * (TW - 20)) / 250,
      DV = TX(103);
    let tl = svgElement("text", { class: "t", x: "0", y: "14" }, "29 HEALER RULES · ▲ 13 MERGED · ▼ 15 EXPIRED");
    tl = [tl, svgElement("text", { class: "ph", x: "0", y: "38" }, svgElement("tspan", { class: "n" }, "FEB–MAY"), " · 10 of 11 merged")];
    tl = [tl, svgElement("text", { class: "ph", x: String(DV + 8), y: "38" }, svgElement("tspan", { class: "n" }, "JUN–OCT"), " · 3 merged · 15 lapsed at 3 days")];
    tl = [tl, [svgElement("line", { class: "dv", x1: String(DV), y1: "26", x2: String(DV), y2: String(TY + 26) }), svgElement("line", { class: "ax", x1: "0", y1: String(TY), x2: String(TW), y2: String(TY) })]];
    RULES.forEach(([d, s], i) => {
      const x = TX(d) - 3;
      if (s === "e") tl = [tl, svgElement("rect", { class: "e", style: "--i:" + String(i), x: String(x + 1), y: String(TY + 4), width: "4", height: "24", rx: "1" })];
      else if (s === "c") tl = [tl, svgElement("rect", { class: "c", style: "--i:" + String(i), x: String(x), y: String(TY + 3), width: "6", height: "8", rx: "2" })];
      else {
        const hh = s === "u" ? 46 : 32;
        tl = [tl, svgElement("rect", { class: String(s), style: "--i:" + String(i), x: String(x), y: String(TY - hh), width: "6", height: String(hh), rx: "2" })];
      }
    });
    [
      [3, "Mar"],
      [64, "May"],
      [125, "Jul"],
      [187, "Sep"],
      [248, "Nov"],
    ].forEach(([d, m]) => (tl = [tl, svgElement("text", { class: "m", x: String(TX(d)), y: "142" }, m)]));
    const tlSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    tlSvg.setAttribute("class", "dhm-tl dh-tl");
    tlSvg.setAttribute("width", TW);
    tlSvg.setAttribute("height", 146);
    tlSvg.setAttribute("role", "img");
    tlSvg.setAttribute("aria-label", "Healer issues by day: 10 of the first 11 merged by May; from June 3 merged and 15 closed at their 3-day expiry");
    tlSvg.replaceChildren(...deckChildren(tl));
    const dhm = h(
      "div",
      { class: "dhm dh-m" },
      h(
        "div",
        { class: "dhm-k" },
        kpi("197", "daily-doc-updater", "PRs merged"),
        kpi("269", "unbloat-docs", ["PRs merged", h("br"), h("em", {}, "−23,313 net lines")]),
        kpi("148", "glossary-maintainer", "PRs merged"),
        kpi("64", "daily-doc-healer", "PRs merged", "g")
      ),
      tlSvg
    );
    const reset = () => {
      svg.querySelectorAll(".on, .hot, .ok, .bad, .gone").forEach(x => x.classList.remove("on", "hot", "ok", "bad", "gone"));
      scan.style.opacity = 0;
      dot.style.opacity = 0;
      scanAt = 0;
      script();
    };
    return withPrompt({
      group: "process",
      key: "docs",
      notes:
        "What: The workflow, page and tester report in the loop are an illustrative, simplified example. Small agents maintain gh-aw's docs: an updater documents merged changes daily, Unbloat trims pages, a glossary agent syncs terms, a newcomer-tester follows the quick start and files issues for confusion, and a Doc Healer fixes gaps the updater missed and files rules for the updater's prompt as issues for Copilot. Measured, snapshot 5 December 2026: merged docs pull requests by agent, 10 October 2025 to 5 December 2026: 197 updater, 269 Unbloat cutting a net 23,313 lines, 148 glossary, 64 healer. All 29 healer issues, 26 February to 30 October 2026: 10 of the first 11, to the end of May, closed by merged pull requests; from June, 3 of 18. The other 15 were closed by the bot when their 3-day expiry passed, not rejected by a maintainer; some were later mentioned by merged pull requests, which does not prove a fix. Their topics were harder: fixes a maintainer had declined, an engine page that kept drifting and was re-filed many times before it converged, and issue reads the integrity filter blocked. Two lapsed issues even asked the healer to tell expiry from rejection. 13 merged in all, nine changing the updater's prompt. The healer still runs daily but has filed no issue since 30 October.\nWhy: Docs drift when nobody owns them; a healer turns each miss into a rule, but a short expiry quietly drops the calls that need a human.\nWhen: Use it when code changes faster than documentation; give hard rules a longer expiry or a human owner.",
      enter() {
        t0 = 0;
        cyc = -1;
      },
      tick(t) {
        if (!t0) t0 = t;
        const e = t - t0,
          c = Math.floor(e / CYC),
          u = e % CYC;
        if (c !== cyc) {
          cyc = c;
          reset();
        }
        cues.play(u);
        if (scanAt) {
          const f = Math.min(1, (u - scanAt) / 1300);
          scan.style.opacity = 1;
          scan.setAttribute("y", PY + 56 + f * (PH - 66));
        }
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "A healer taught the doc writer nine rules by June, then its harder calls lapsed at a 3-day expiry"), h("h2", {}, letters("Docs that "), letters("heal", "l-grad"))),
        svg,
        dhm,
        h("div", { class: "dhm-cap" }, "MEASURED · snapshot 5 Dec 2026 · PRs 10 Oct 2025–5 Dec 2026 (421 d) · healer issues 26 Feb–30 Oct 2026 (246 d) · loop illustrative")
      ),
    });
  },
});
