window.CracktroDeck.slide({
  id: "daily-improvers",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, slideEngines, startGroup, svgElement, withPrompt }) => {
    // Daily Improvers (research → assign → refine): deep research files an issue, it is assigned to Copilot, and the pull request is refined with the developer
    const AG = slideEngines[11];
    resetIndex();
    const VW = 1700,
      VH = 680;
    const ico = aw.icon;
    const agent = (id, x, y, w, label, o) => aw.agent({ id, x, y, w, label, engine: label === "Copilot" ? "copilot" : AG, ...o });
    const dev = (id, x, y, o) => aw.developer({ id, x, y, cls: "mra-dev", clip: "rpaClip", ...o });
    const box = (id, x, y, icon, o) => aw.box({ id, x, y, icon, ...o });
    // Two synthetic source files as syntax-coloured bars; rows 3–6 of A repeat as rows 4–7 of B.
    const TOK = ["#ff7b72", "#d2a8ff", "#79c0ff", "#a5d6ff", "#8b949e"];
    const DUP = [
      [16, [28, 90, 24]],
      [32, [60, 40]],
      [32, [44, 70, 18]],
      [16, [24, 52]],
    ];
    const FILES = [
      ["handlers/checkout.go", 24, [[0, [34, 60, 20]], [16, [50, 70]], [16, [40, 30, 50]], ...DUP, [16, [64, 30]], [0, [10]]], 3],
      ["handlers/cart.go", 266, [[0, [34, 48, 26]], [16, [70, 30]], [16, [56]], [16, [36, 40, 30]], ...DUP, [0, [10]]], 4],
    ];
    const ROW0 = 258,
      ROWH = 18,
      CW = 220;
    const codeScan = () => {
      let c = startGroup(svgElement("g", { class: "rpa-code", id: "nCode" }));
      for (const [name, x, rows, d] of FILES) {
        c = [c, [svgElement("rect", { class: "card", x: String(x), y: "214", width: String(CW), height: "200", rx: "12" }), svgElement("text", { class: "rpa-file", x: String(x + 14), y: "236" }, name)]];
        c = [c, svgElement("rect", { class: "rpa-dup", x: String(x + 6), y: String(ROW0 + d * ROWH - 12), width: String(CW - 12), height: String(DUP.length * ROWH + 6), rx: "6" })];
        rows.forEach(([ind, segs], i) => {
          let cx = x + 14 + ind;
          c = [c, startGroup(svgElement("g", { class: "rpa-row", "data-y": String(ROW0 + i * ROWH) }))];
          segs.forEach((w, j) => {
            c = [c, svgElement("rect", { x: String(cx), y: String(ROW0 + i * ROWH - 4), width: String(w), height: "8", rx: "4", fill: String(TOK[(i + j) % TOK.length]) })];
            cx += w + 6;
          });
          c = [c, endGroup];
        });
      }
      const ya = ROW0 + 3 * ROWH + 21,
        yb = ROW0 + 4 * ROWH + 21;
      c = [
        c,
        [
          svgElement("path", { class: "rpa-link", d: "M238 " + String(ya) + " C255 " + String(ya) + " 255 " + String(yb) + " 272 " + String(yb) }),
          svgElement("circle", { class: "rpa-link dot", cx: "255", cy: String((ya + yb) / 2), r: "5" }),
        ],
      ];
      c = [c, svgElement("text", { class: "rpa-badge", x: "24", y: "446" }, "≈ duplicate block · 94% similar")];
      // the beam is carried by two researcher agents, one on each side of the files
      c = [c, [startGroup(svgElement("g", { class: "rpa-scan", id: "rpaScan" })), svgElement("rect", { x: "24", y: "-28", width: "462", height: "28", fill: "url(#rpaBeam)" }), svgElement("line", { x1: "24", y1: "0", x2: "486", y2: "0" })]];
      for (const x of [8, 502]) c = [c, aw.badge({ x, y: 0, r: 14, engine: AG })];
      return [c, [endGroup, endGroup]];
    };
    const scan = f => {
      const s = $("rpaScan"),
        y = 248 + Math.min(1, f / 0.75) * 164;
      s.setAttribute("transform", `translate(0,${y})`);
      s.style.opacity = f < 0.85 ? 1 : Math.max(0, 1 - (f - 0.85) / 0.15);
      svg.querySelectorAll(".rpa-row").forEach(r => r.classList.toggle("seen", +r.dataset.y <= y));
      if (f >= 0.68 && !$("nCode").querySelector(".rpa-dup.on")) {
        svg.querySelectorAll(".rpa-dup, .rpa-link, .rpa-badge").forEach(x => x.classList.add("on"));
        sfx.pop(5);
      }
    };
    // [edge id, path, color, label, lx, ly, anchor]
    const EDGES = [
      ["e0", "M200 168 V206", "p", ["scans for duplicate code"], 222, 196, "start"],
      ["e1", "M494 340 H816", "p", ["files issue"], 655, 324, "middle"],
      ["e2", "M860 304 V140 H1258", "p", ["assigned", "to Copilot"], 882, 222, "start"],
      ["e4", "M1300 168 V292", "p", ["works on issue,", "opens pull request"], 1322, 222, "start"],
      ["e5", "M1300 372 V500", "b", ["assigns"], 1322, 442, "start"],
      ["e6", "M1504 540 H1584", "b", ["review &", "merge"], 1544, 594, "middle"],
      ["e7", "M1522 512 V168", "b", ["iterates"], 1544, 350, "start"],
      ["e8", "M1624 574 V650 H10 V140 H82", "p day", ["every day, the loop runs again"], 860, 636, "middle"],
      // since 27 Oct 2026 the detector opens the pull request itself (step 2)
      ["eD", "M494 250 H1196 Q1226 250 1226 280 V332 H1252", "p", ["opens draft pull request"], 700, 238, "middle"],
    ];
    // the token's journey: [edge, node lit on arrival, duration]; the SCAN stage is the duplicate-code scan
    const SEQ = [
      ["e0", "nCode"],
      ["SCAN", "nCode", 3000],
      ["e1", "nIssue"],
      ["e2", "nCopilot"],
      ["e4", "nPR"],
      ["e5", "nDev"],
      ["e7", "nCopilot"],
      ["e6", "nMerge"],
      ["e8", "nResearch", 1800],
    ];
    // since 27 Oct 2026: the scan opens the pull request directly; the issue → Copilot hop is retired
    const SEQ_NOW = [
      ["e0", "nCode"],
      ["SCAN", "nCode", 3000],
      ["eD", "nPR"],
      ["e5", "nDev"],
      ["e7", "nCopilot"],
      ["e6", "nMerge"],
      ["e8", "nResearch", 1800],
    ];
    const LANE = { nResearch: 0, nCode: 0, nIssue: 1, nCopilot: 2, nPR: 2, nDev: 2, nMerge: 2 };
    let g = svgElement(
      "defs",
      {},
      ...deckChildren(
        aw.avatarClip("rpaClip"),
        "\n      ",
        aw.arrow("rpaP", "#ab7df8"),
        "\n      ",
        svgElement(
          "linearGradient",
          { id: "rpaBeam", x1: "0", y1: "0", x2: "0", y2: "1" },
          svgElement("stop", { offset: "0", "stop-color": "#ab7df8", "stop-opacity": "0" }),
          svgElement("stop", { offset: "1", "stop-color": "#ab7df8", "stop-opacity": ".35" })
        ),
        "\n      ",
        aw.arrow("rpaB", "#4493f8")
      )
    );
    g = [
      g,
      aw.lanes(
        [
          [0, 560, "RESEARCH"],
          [560, 1160, "ASSIGN"],
          [1160, VW, "REFINE"],
        ],
        { id: "rpaLane", width: VW, height: VH }
      ),
    ];
    g = [g, aw.edges(EDGES, { prefix: "rpa" })];
    g = [
      g,
      [
        agent("nResearch", 120, 140, 250, "Deep Research", {
          evidence: {
            kind: "yaml",
            title: "Real nightly detector",
            file: ".github/workflows/duplicate-code-detector.md",
            first: 4,
            lines: [
              "name: Duplicate Code Detector",
              "description: Identifies duplicate code patterns across the codebase and suggests refactoring opportunities",
              "on:",
              "  workflow_dispatch:",
              "  schedule:",
              '    - cron: "47 21 * * *" # Offset from other nightly scheduled workflows',
            ],
            mark: [4, 8, 9],
            note: "The research agent is a scheduled workflow that wakes every night to look for duplicated code.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/duplicate-code-detector.md?plain=1#L4-L9",
          },
        }),
        agent("nCopilot", 1300, 140, 236, "Copilot", {
          evidence: {
            kind: "markdown",
            title: "Real Copilot assignment",
            file: "docs/src/content/docs/patterns/research-plan-assign-ops.md",
            first: 71,
            lines: [
              "### Phase 3: Assign",
              "",
              "With well-scoped issues in hand, the developer [assigns them to Copilot](https://docs.github.com/en/copilot/how-tos/use-copilot-agents/coding-agent/create-a-pr#assigning-an-issue-to-copilot) for automated implementation. Copilot opens a pull request and posts progress updates as it works.",
            ],
            mark: [73],
            note: "Copilot picks up an assigned issue and turns it into a pull request.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L71-L73",
          },
        }),
      ],
    ];
    g = [
      g,
      [
        [
          [
            codeScan(),
            box("nIssue", 860, 340, "issue", {
              evidence: {
                kind: "markdown",
                title: "Real issue assigned to Copilot",
                file: "docs/src/content/docs/patterns/research-plan-assign-ops.md",
                first: 129,
                lines: [
                  "When research produces self-contained, well-scoped issues, assign directly and skip the manual plan phase—as `duplicate-code-detector` does for narrow duplication fixes:",
                  "",
                  "```aw wrap",
                  "safe-outputs:",
                  "  create-issue:",
                  '    title-prefix: "[fix] "',
                  "    labels: [ai-generated]",
                  "    assignees: copilot",
                  "```",
                ],
                mark: [129, 133, 136],
                note: "In the first era the detector filed each finding as an issue already assigned to Copilot.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L129-L137",
              },
            }),
          ],
          box("nPR", 1300, 332, "pr", {
            evidence: {
              kind: "yaml",
              title: "Real draft pull request output",
              file: ".github/workflows/duplicate-code-detector.md",
              first: 45,
              lines: ["  create-pull-request:", "    draft: true", "    exclude-lock-yml: true", '    title-prefix: "[duplicate-code] "', "    labels: [code-quality, automated-analysis, cookie]", "    max: 3"],
              mark: [45, 46, 50],
              note: "Today the detector skips the issue and opens up to three draft pull requests itself.",
              href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/duplicate-code-detector.md?plain=1#L45-L50",
            },
          }),
        ],
        box("nMerge", 1624, 540, "merge", {
          evidence: {
            kind: "markdown",
            title: "Real human merge",
            file: "docs/src/content/docs/patterns/research-plan-assign-ops.md",
            first: 101,
            lines: [
              "### Phase 4: Merge",
              "",
              "Copilot's pull request is reviewed by a human maintainer. The maintainer checks correctness, runs tests, and merges. The tracking issue created in Phase 2 closes automatically when all sub-issues are resolved.",
            ],
            mark: [103],
            note: "A human maintainer, not the agent, decides when the fix merges.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L101-L103",
          },
        }),
      ],
    ];
    g = [
      g,
      dev("nDev", 1300, 540, {
        evidence: {
          kind: "markdown",
          title: "Real review and refine",
          file: "docs/src/content/docs/patterns/research-plan-assign-ops.md",
          first: 105,
          lines: [
            "## End-to-End Example",
            "",
            'A typical `go-fan` cycle spans two days: Monday morning the workflow creates an issue such as *"[go-fan] Go Module Review: spf13/cobra"* with recommendations like adopting `SetContext` and moving shared setup into `PersistentPreRunE`. That afternoon a developer runs `/plan`, which creates a `[plan] cobra improvements` tracking issue plus three sub-issues (context propagation, `PersistentPreRunE` refactor, and cancellation tests) and assigns the first two to Copilot. By Tuesday, the developer reviews the resulting PRs, requests any needed tweaks, and merges them; the tracking issue closes automatically once the sub-issues are resolved.',
          ],
          mark: [107],
          note: "The developer reviews the agent's pull requests and asks for tweaks before merging.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L105-L107",
        },
      }),
    ];
    // Measured: gh-aw [duplicate-code] issues filed by the Duplicate Code Detector, 7 Oct 2025 to 26 Oct 2026, and the merged PRs that closed them
    const DU_MONTHS = [
      [30, 17],
      [49, 30],
      [31, 24],
      [0, 0],
      [0, 0],
      [0, 0],
      [0, 0],
      [5, 2],
      [15, 4],
      [19, 11],
      [30, 17],
      [0, 0],
      [32, 10],
    ];
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "du" })),
        svgElement("rect", { class: "du-card", x: "584", y: "386", width: "552", height: "226", rx: "14" }),
        svgElement("text", { class: "du-t", x: "1118", y: "410", "text-anchor": "end" }, "FLOW ILLUSTRATIVE"),
        startGroup(svgElement("g", { class: "du-y1" })),
        svgElement("text", { class: "du-t", x: "602", y: "410" }, "MEASURED · ISSUES"),
        svgElement("text", { class: "du-ax", x: "602", y: "430" }, "7 Oct 2025 – 26 Oct 2026 (385 days) · snapshot 5 Dec 2026"),
      ],
    ];
    [
      ["211", "", "issues", "filed"],
      ["144", "p", "assigned", "to Copilot"],
      ["115", "g", "closed by", "merged PRs"],
      ["3.8 h", "", "median issue", "→ merge"],
    ].forEach(([n, c, a, b], k) => {
      const x = 653 + k * 138;
      g = [g, [svgElement("text", { class: "du-n " + String(c), x: String(x), y: "472" }, n), svgElement("text", { class: "du-l", x: String(x), y: "493" }, a), svgElement("text", { class: "du-l", x: String(x), y: "509" }, b)]];
    });
    DU_MONTHS.forEach(([f, m], i) => {
      const x = 608 + i * 40;
      g = [
        g,
        [
          svgElement("rect", { class: "du-b f", style: "--i:" + String(i), x: String(x), y: String(584 - f), width: "14", height: String(f), rx: "2" }),
          svgElement("rect", { class: "du-b m", style: "--i:" + String(i), x: String(x + 16), y: String(584 - m), width: "14", height: String(m), rx: "2" }),
        ],
      ];
    });
    g = [
      g,
      [
        svgElement("line", { x1: "602", y1: "585", x2: "1118", y2: "585", stroke: "#3d444d", "stroke-width": "2" }),
        svgElement("text", { class: "du-ax", x: "602", y: "602" }, "Oct 2025"),
        svgElement("text", { class: "du-ax", x: "860", y: "602", "text-anchor": "middle" }, svgElement("tspan", { fill: "#ab7df8" }, "▮"), " filed  ", svgElement("tspan", { fill: "#3fb950" }, "▮"), " merged · per month"),
        svgElement("text", { class: "du-ax", x: "1118", y: "602", "text-anchor": "end" }, "Oct 2026"),
        endGroup,
      ],
    ];
    // Measured: the detector's own [duplicate-code] pull requests since the switch, oldest first (m merged, c closed unmerged, o open)
    const DU_PRS = "cmmmmmmmmmmcmoo";
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "du-y2" })),
        svgElement("text", { class: "du-t", x: "602", y: "410" }, "MEASURED · DRAFT PRS"),
        svgElement("text", { class: "du-ax", x: "602", y: "430" }, "27 Oct – 4 Dec 2026 (39 days) · snapshot 5 Dec 2026"),
      ],
    ];
    [
      ["15", "p", "draft PRs", "opened"],
      ["11", "b", "merged", "of 15"],
      ["5", "", "refined", "before merge"],
      ["3.6 h", "", "median PR", "→ merge"],
    ].forEach(([n, c, a, b], k) => {
      const x = 653 + k * 138;
      g = [g, [svgElement("text", { class: "du-n " + String(c), x: String(x), y: "472" }, n), svgElement("text", { class: "du-l", x: String(x), y: "493" }, a), svgElement("text", { class: "du-l", x: String(x), y: "509" }, b)]];
    });
    [...DU_PRS].forEach((s, i) => {
      const x = 612 + i * 33;
      g = [
        g,
        svgElement(
          "g",
          { class: "du-u " + String(s), style: "--i:" + String(i) },
          svgElement("rect", { x: String(x), y: "534", width: "26", height: "26", rx: "5" }),
          svgElement("text", { x: String(x + 13), y: "553" }, s === "m" ? "✓" : s === "c" ? "✕" : "…")
        ),
      ];
    });
    g = [
      g,
      [
        svgElement("line", { x1: "602", y1: "574", x2: "1118", y2: "574", stroke: "#3d444d", "stroke-width": "2" }),
        svgElement("text", { class: "du-ax", x: "602", y: "596" }, "27 Oct"),
        svgElement("text", { class: "du-ax", x: "860", y: "596", "text-anchor": "middle" }, "per PR · ✓ merged  ✕ closed  … open"),
        svgElement("text", { class: "du-ax", x: "1118", y: "596", "text-anchor": "end" }, "4 Dec"),
        endGroup,
        endGroup,
      ],
    ];
    g = [g, svgElement("g", { class: "rpa-day" }, ...deckChildren(ico("calendar", 30, 92, 26, "#ab7df8"), svgElement("text", { id: "rpaDay", x: "52", y: "101" }, "DAY 1")))];
    g = [g, svgElement("circle", { class: "fm-dot mra-dot", r: "8" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg rpa-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id);
    const flow = aw.process({
      svg,
      seq: SEQ,
      start: 900,
      step: 1050,
      hold: 800,
      first: "nResearch",
      lane: LANE,
      lanePrefix: "rpaLane",
      clear: ["on", "hot", "seen"],
      pop: n => sfx.pop(n),
      stages: { SCAN: f => scan(f) },
      onCycle: c => {
        $("rpaDay").textContent = `DAY ${c + 1}`;
        $("rpaScan").style.opacity = 0;
      },
    });
    const flowNow = aw.process({
      svg,
      seq: SEQ_NOW,
      start: 900,
      step: 1050,
      hold: 800,
      first: "nResearch",
      lane: LANE,
      lanePrefix: "rpaLane",
      clear: ["on", "hot", "seen"],
      pop: n => sfx.pop(n),
      stages: { SCAN: f => scan(f) },
      onCycle: c => {
        $("rpaDay").textContent = `DAY ${c + 1}`;
        $("rpaScan").style.opacity = 0;
      },
    });
    let now = false;
    const evb = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real .go and .cjs scan scope",
      file: ".github/workflows/duplicate-code-detector.md",
      first: 96,
      lines: [
        "Identify and analyze modified files:",
        "- Determine files changed in the recent commits",
        "- **ONLY analyze .go and .cjs files** - exclude all other file types",
        "- **Exclude JavaScript files except .cjs** from analysis (files matching patterns: `*.js`, `*.mjs`, `*.jsx`, `*.ts`, `*.tsx`)",
        "- **Exclude test files** from analysis (files matching patterns: `*_test.go`, `*.test.js`, `*.test.cjs`, `*.spec.js`, `*.spec.cjs`, `*.test.ts`, `*.spec.ts`, `*_test.py`, `test_*.py`, or located in directories named `test`, `tests`, `__tests__`, or `spec`)",
        "- **Exclude workflow files** from analysis (files under `.github/workflows/*`)",
      ],
      mark: [97, 98],
      note: "The scan only compares recently changed Go and .cjs source files, never tests or workflows.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/duplicate-code-detector.md?plain=1#L96-L101",
    });
    evb.classList.add("rpa-evb");
    const era = on => {
      if (on === now) return false;
      now = on;
      svg.classList.toggle("now", on);
      svg.querySelectorAll(".on, .hot, .seen").forEach(x => x.classList.remove("on", "hot", "seen"));
      (on ? flowNow : flow).reset();
      return true;
    };
    return withPrompt({
      group: "process",
      key: "improvers",
      notes:
        "What: The research, assign, refine loop behind workflows such as Duplicate Code Detector, Daily Test Improver and Daily Perf Improver. A research agent finds near-duplicate code; a pull request fixes it; a developer refines, reviews and merges; the next day research starts again. The flow and files are illustrative. Step one is the first year: the detector filed issues and assigned them to Copilot. Measured on gh-aw, 7 October 2025 to 26 October 2026 (snapshot 5 December 2026): 211 duplicate-code issues, 144 assigned to Copilot, 115 closed by merged pull requests, median 3.8 hours from issue to merge. Press next for the second step: since 27 October 2026 the detector opens draft pull requests itself and the issue hop is gone. 27 October to 4 December 2026: 15 draft pull requests, 11 merged, 2 closed, 2 still open, 5 of the merged ones got follow-up commits first, median 3.6 hours from pull request to merge. Caveat: issues and pull requests are different units, the second window is short, and the timing match does not show why the switch was made.\nWhy: You separate slow research from cheap fixes; when findings are concrete enough, skip the hand-off, and a human still decides at the merge.\nWhen: Use it for a quality problem you can detect repeatedly but rarely find time to fix.",
      enter(dir) {
        now = !(dir < 0);
        era(dir < 0);
      },
      steps: () => [now ? 1 : 0, 1],
      onNext: () => era(true),
      onPrev: () => era(false),
      tick: t => (now ? flowNow : flow).tick(t),
      el: h("section", { class: "slide" }, h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Duplicate Code Detector · Daily Test Improver · …"), h("h2", {}, letters("Daily "), letters("Improvers", "l-grad"))), svg, evb),
    });
  },
});
