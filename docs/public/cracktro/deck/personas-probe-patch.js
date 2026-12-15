window.CracktroDeck.slide({
  id: "personas-probe-patch",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, kpi, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Personas · Probe · Patch: a daily agent role-plays personas asking the agentic-workflows agent for workflows, scores the answers, re-runs one on the first 8,000 bytes of guidance to find rules the cut hides, and Copilot moves them up
    resetIndex();
    const VW = 2160,
      VH = 680,
      PY = 168,
      PH = 372,
      DX = 1150,
      DW = 230,
      CUT = 353,
      RULE = 412;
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
    // illustrative: three of the nine personas in today's rotation, each with one scenario; each opens the workflow's example scenario for that persona
    const PERS = [
      [
        "Product Manager",
        "tasklist",
        "“weekly release digest”",
        {
          evidence: {
            kind: "markdown",
            title: "Real PM persona scenario",
            file: ".github/workflows/agent-persona-explorer.md",
            first: 166,
            lines: [
              '- DevOps Engineer: "Monitor failed deployment logs and create incidents with root cause analysis"',
              '- QA Tester: "Analyze test coverage changes in PRs and comment with recommendations"',
              '- Product Manager: "Weekly digest of completed features grouped by customer impact"',
            ],
            mark: [168],
            note: "The explorer's example scenarios give the Product Manager persona a weekly digest request to put to the workflow agent.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L166-L168",
          },
        },
      ],
      [
        "Designer",
        "person",
        "“accessibility check on PRs”",
        {
          evidence: {
            kind: "markdown",
            title: "Real Designer persona scenario",
            file: ".github/workflows/agent-persona-explorer.md",
            first: 169,
            lines: [
              '- Program Manager: "Weekly cross-team milestone status digest with blocked items highlighted"',
              '- Designer (DS-2): "For PRs changing `design-tokens.json` keys `color.*` or `spacing.*`, check for a linked Figma reference and assess target size against WCAG 2.5.8 AA\'s 24 × 24 CSS px minimum; use the `design-system` and `accessibility` labels."',
              '- Legal / Compliance: "Scan new dependencies added in PRs for non-permissive SPDX licenses"',
            ],
            mark: [170],
            note: "The Designer persona asks for a pull-request accessibility check against a named WCAG criterion.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L169-L171",
          },
        },
      ],
      [
        "Legal · Compliance",
        "lock",
        "“flag new licences”",
        {
          evidence: {
            kind: "markdown",
            title: "Real Legal persona scenario",
            file: ".github/workflows/agent-persona-explorer.md",
            first: 170,
            lines: [
              '- Designer (DS-2): "For PRs changing `design-tokens.json` keys `color.*` or `spacing.*`, check for a linked Figma reference and assess target size against WCAG 2.5.8 AA\'s 24 × 24 CSS px minimum; use the `design-system` and `accessibility` labels."',
              '- Legal / Compliance: "Scan new dependencies added in PRs for non-permissive SPDX licenses"',
              '- Information Worker: "Weekly summary of stale documentation files not updated in the last 90 days"',
            ],
            mark: [171],
            note: "The Legal / Compliance persona asks for new pull-request dependencies to be scanned for non-permissive licences.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L170-L172",
          },
        },
      ],
    ];
    // an illustrative, simplified scorecard and fix; completeness drops when only the 8,000-byte prefix is read
    const FULL = "completeness  ●●●●○",
      CUTS = "completeness  ●●●○○",
      AVG = "avg 4.4 / 5",
      AVG_CUT = "avg 4.2 / 5";
    const PANELS = [
      [
        600,
        430,
        "scorecard · PM",
        "SCORE",
        [
          ["h", "“weekly release digest”"],
          ["", "trigger       ●●●●●"],
          ["", "tools         ●●●●○"],
          ["", "security      ●●●●●"],
          ["", "clarity       ●●●●○"],
          ["", FULL],
          ["pass", AVG],
        ],
        {
          evidence: {
            kind: "markdown",
            title: "Real five-dimension scorecard",
            file: ".github/workflows/agent-persona-explorer.md",
            first: 201,
            lines: ["  },", '  "scores": {', '    "trigger_appropriateness": null,', '    "tool_selection_accuracy": null,', '    "security_practices": null,', '    "prompt_clarity": null,', '    "completeness": null'],
            mark: [202, 207],
            note: "Each persona answer is recorded with five scores, from trigger appropriateness to completeness.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L201-L207",
          },
        },
      ],
      [
        1700,
        420,
        "move rule above cut",
        "PR",
        [
          ["fn", "triggers.md"],
          ["", "- fork-PR rule at 11 KB"],
          ["add", "+ fork-PR rule at 2 KB"],
          ["fn", "test_guidance.py"],
          ["add", "+ rule in first 8,000 B"],
          ["pass", "✓ merged"],
        ],
        {
          evidence: {
            kind: "markdown",
            title: "Real move-rules-up advice",
            file: ".github/workflows/agent-persona-explorer.md",
            first: 281,
            lines: [
              "Recommend moving lost rules/routes ahead of examples, replacing duplicate",
              "prose with conditional links, and compressing wording without changing meaning.",
              "Report which required decisions the prefix can and cannot support.",
            ],
            mark: [281],
            note: "The probe's report recommends moving rules the cut hides ahead of examples, which is the fix the pull request makes.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L281-L283",
          },
        },
      ],
    ];
    // [edge id, path, color, label, lx, ly]
    const EDGES = [
      ["ppxE0", "M106 106 H190", "p", "daily", 148, 72],
      ["ppxE1", "M300 133 V188", "p", "3 of 9", 360, 168],
      ["ppxE2", "M524 106 H706", "p", "sub-agent", 615, 88],
      ["ppxA0", "M472 220 C535 220 535 330 596 330", "p", "ask", 520, 205],
      ["ppxA1", "M472 320 C535 320 535 330 596 330", "p", "", 0, 0],
      ["ppxA2", "M472 420 C535 420 535 330 596 330", "p", "", 0, 0],
      ["ppxE3", `M1032 330 H${DX - 6}`, "p", "probe", 1090, 312],
      ["ppxE4", "M1452 106 H1838", "p", "assign", 1645, 88],
      ["ppxE5", `M1800 ${PY + PH + 4} V609`, "p", "review", 1858, 586],
      ["ppxE6", `M1764 645 H815 V${PY + PH + 8}`, "g", "merged · next run re-scores", 1300, 631],
    ];
    let g = svgElement("defs", {}, ...deckChildren(aw.avatarClip("ppxClip"), "\n      ", aw.arrow("ppxP", "#ab7df8"), "\n      ", aw.arrow("ppxG", "#3fb950")));
    g = [
      g,
      aw.lanes(
        [
          [0, 560, "PERSONAS"],
          [560, 1100, "ASK · SCORE"],
          [1100, 1670, "PROBE · 8,000 B"],
          [1670, VW, "PATCH"],
        ],
        { id: "ppxLane", width: VW, height: VH - 90 }
      ),
    ];
    PERS.forEach(([role, icon, ask, ev], i) => {
      const y = 220 + i * 100;
      g = [
        g,
        evg(
          ev,
          [52, y - 40, 432, 96, 30],
          svgElement(
            "g",
            { class: "fm-task", id: "ppxP" + String(i) },
            ...deckChildren(
              aw.pill({ x: 100, y, w: 370, label: role }),
              "\n        ",
              svgElement("circle", { class: "ppx-pc", cx: "100", cy: String(y), r: "30" }),
              ico(icon, 100, y, 28),
              svgElement("text", { class: "ppx-sc", x: "303", y: String(y + 52) }, ask)
            )
          )
        ),
      ];
    });
    // the guidance file, to scale: the 8,000-byte cut and the rule it hides (byte 11,225 of 16,120)
    let doc = [
      startGroup(svgElement("g", { class: "ppx-doc", id: "ppxDoc" })),
      svgElement("text", { class: "ppx-dt", x: String(DX), y: "114" }, "triggers.md · 16 KB"),
      svgElement("rect", { class: "ppx-frame", x: String(DX), y: String(PY), width: String(DW), height: String(PH), rx: "12" }),
    ];
    for (let i = 0; i < 17; i++) doc = [doc, svgElement("rect", { class: "ppx-ln", x: String(DX + 18), y: String(PY + 18 + i * 20), width: String([150, 190, 120, 175, 160][i % 5]), height: "7", rx: "3" })];
    doc = [
      doc,
      [
        svgElement("rect", { class: "ppx-hide", id: "ppxHide", x: String(DX), y: String(CUT), width: String(DW), height: String(PY + PH - CUT), rx: "12" }),
        "\n      ",
        svgElement(
          "g",
          { class: "ppx-rule", id: "ppxRule" },
          svgElement("rect", { x: String(DX + 14), y: String(RULE), width: String(DW - 28), height: "32", rx: "6" }),
          svgElement("text", { x: String(DX + DW / 2), y: String(RULE + 22) }, "fork-PR rule")
        ),
        "\n      ",
        svgElement("line", { class: "ppx-cut", id: "ppxCut", x1: String(DX - 20), x2: String(DX + DW + 20), y1: String(CUT), y2: String(CUT) }),
        svgElement("text", { class: "ppx-cl", id: "ppxCl", x: String(DX + DW + 26), y: String(CUT + 7) }, "✂ 8,000 B"),
        "\n      ",
        svgElement("text", { class: "ppx-an", id: "ppxSeen", x: String(DX + DW + 26), y: String(CUT - 70) }, "agent reads ↑"),
        svgElement("text", { class: "ppx-an r", id: "ppxUnseen", x: String(DX + DW + 26), y: String(CUT + 80) }, "never seen ↓"),
        "\n      ",
        svgElement("text", { class: "sdd-stamp ppx-st", id: "ppxDrop", x: String(DX + DW + 26), y: String(PY + PH - 6) }, "completeness 4 → 3"),
        "\n      ",
        svgElement("text", { class: "sdd-stamp ppx-st g", id: "ppxBack", x: String(DX + DW + 26), y: String(PY + PH - 6) }, "now in the prefix ✓"),
        endGroup,
      ],
    ];
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "markdown",
            title: "Real 8,000-byte prefix probe",
            file: ".github/workflows/agent-persona-explorer.md",
            first: 83,
            lines: [
              "- Test information availability as well as response quality. Copilot CLI",
              "  prompt-file queries may expose only the first **8,000 UTF-8 bytes**.",
              "  Run the [paired prefix probe](#paired-prefix-probe) on one selected scenario,",
              "  holding task, persona, model and scoring rubric fixed.",
            ],
            mark: [84, 85],
            note: "The persona explorer reruns one scenario on only the first 8,000 bytes of guidance to find rules the cut hides.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L83-L86",
          },
        },
        [DX - 20, 90, DW + 40, PY + PH - 80, 16],
        doc
      ),
    ];
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "yaml",
            title: "Real persona report issue",
            file: ".github/workflows/agent-persona-explorer.md",
            first: 48,
            lines: ["  create-issue:", '    title-prefix: "Skill Persona Exploration - "', '    labels: ["agent-research", "scooby-snack", "backlog:reports"]', "    max: 1", "    close-older-issues: true"],
            mark: [48, 52],
            note: "Each run files one findings issue and closes the previous one; the slide's measured reports used the earlier Agent Persona Exploration prefix.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L48-L52",
          },
        },
        [1384, 70, 72, 72, 36],
        svgElement("g", { class: "fm-task", id: "ppxIssue" }, ...deckChildren(aw.badge({ x: 1420, y: 106, r: 30, icon: "issue", size: 28 })))
      ),
    ];
    const sp = s => s.replace(/ /g, "\u00a0");
    PANELS.forEach(([x, w, file, tag, lines, ev], i) => {
      let p = [
        startGroup(svgElement("g", { class: "sdd-panel", id: "ppxS" + String(i) })),
        svgElement("rect", { class: "sdd-card", x: String(x), y: String(PY), width: String(w), height: String(PH), rx: "16" }),
        "\n        ",
        svgElement("line", { class: "sdd-hd", x1: String(x), y1: String(PY + 50), x2: String(x + w), y2: String(PY + 50) }),
        "\n        ",
        svgElement("text", { class: "sdd-file", x: String(x + 22), y: String(PY + 33) }, file),
        svgElement("text", { class: "sdd-tag", x: String(x + w - 22), y: String(PY + 32) }, tag),
      ];
      lines.forEach(([c, s], j) => (p = [p, svgElement("text", { class: "sdd-ln " + String(c), id: "ppxL" + String(i) + "_" + String(j), x: String(x + 22), y: String(PY + 88 + j * 40) }, sp(s))]));
      g = [g, evg(ev, [x - 8, PY - 8, w + 16, PH + 16, 22], [p, endGroup])];
    });
    for (const [id, d, c, lab, lx, ly] of EDGES) {
      g = [g, svgElement("path", { class: "fm-wire " + String(c), id: String(id), d: String(d), "marker-end": "url(#ppx" + String(c === "g" ? "G" : "P") + ")" })];
      if (lab) g = [g, svgElement("text", { class: "mra-l " + String(c), x: String(lx), y: String(ly), "text-anchor": "middle" }, lab)];
    }
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "yaml",
            title: "Real persona explorer schedule",
            file: ".github/workflows/agent-persona-explorer.md",
            first: 5,
            lines: ["on: daily", "max-daily-ai-credits: 10000", "model: router/economy"],
            mark: [5],
            note: "The persona explorer runs once a day on a capped AI-credit budget.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L5-L7",
          },
        },
        [32, 68, 76, 76, 38],
        svgElement("g", { class: "fm-task", id: "ppxSched" }, ...deckChildren(aw.badge({ x: 70, y: 106, r: 32, icon: "calendar", size: 30 })))
      ),
    ];
    g = [
      g,
      [
        [
          agent("ppxExp", 360, 106, 290, "Persona Explorer", "", {
            evidence: {
              kind: "markdown",
              title: "Real persona explorer mission",
              file: ".github/workflows/agent-persona-explorer.md",
              first: 98,
              lines: [
                "## Your Mission",
                "",
                "Systematically test the `agentic-workflows` skill to understand its capabilities, identify common patterns, and discover potential improvements in how it responds to various workflow creation requests. Each run should explore a **different slice** of the full persona space using `cache-memory` to remember what has already been covered.",
              ],
              mark: [100],
              note: "The explorer's job is to test the workflow-authoring guidance with a different slice of personas each run.",
              href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L98-L100",
            },
          }),
          agent("ppxAgent", 880, 106, 300, "agentic-workflows", "", {
            evidence: {
              kind: "markdown",
              title: "Real isolated evaluator",
              file: ".github/workflows/agent-persona-explorer.md",
              first: 223,
              lines: [
                "The `persona-evaluator` is dynamically materialized as a Pi inline sub-agent from this workflow. `engine.bare: true` disables ambient context and skill discovery; each `subagent` call starts an isolated, ephemeral child session. The child reads the selected `agentic-workflows` skill explicitly and follows its routed authoring guidance. Do not try to invoke the `agentic-workflows` CLI or MCP server with a freeform scenario because that interface only manages workflows and does not accept prompts.",
                "",
                "For every evaluator call, pass only its scenario, guidance mode and required",
                "response format. Do not pass parent analysis, prior responses, scores, ambient",
                "`AGENTS.md` content, git status or skill inventories.",
              ],
              mark: [223],
              note: "Each persona request goes to an isolated sub-agent that answers from the agentic-workflows guidance alone.",
              href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L223-L227",
            },
          }),
        ],
        agent("ppxCopilot", 1960, 106, 200, "Copilot", "g", {
          evidence: {
            kind: "markdown",
            title: "Real assign-to-Copilot step",
            file: "docs/src/content/docs/patterns/research-plan-assign-ops.md",
            first: 73,
            lines: [
              "With well-scoped issues in hand, the developer [assigns them to Copilot](https://docs.github.com/en/copilot/how-tos/use-copilot-agents/coding-agent/create-a-pr#assigning-an-issue-to-copilot) for automated implementation. Copilot opens a pull request and posts progress updates as it works.",
              "",
              "Issues can be assigned individually through the GitHub UI, or pre-assigned in bulk via an orchestrator workflow:",
            ],
            mark: [73],
            note: "The workflow only files the report; a developer assigns the finding to Copilot, which opens the pull request.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L73-L75",
          },
        }),
      ],
    ];
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "markdown",
            title: "Real maintainer merge step",
            file: "docs/src/content/docs/patterns/research-plan-assign-ops.md",
            first: 101,
            lines: [
              "### Phase 4: Merge",
              "",
              "Copilot's pull request is reviewed by a human maintainer. The maintainer checks correctness, runs tests, and merges. The tracking issue created in Phase 2 closes automatically when all sub-issues are resolved.",
              "",
            ],
            mark: [103],
            note: "A human maintainer reviews and merges Copilot's guidance fix; the next daily run re-scores it.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L101-L104",
          },
        },
        [1762, 610, 274, 70, 35],
        svgElement(
          "g",
          { class: "fm-task", id: "ppxDev" },
          svgElement("g", { class: "fm-pill b" }, svgElement("rect", { x: "1800", y: "620", width: "230", height: "50", rx: "25" }), svgElement("text", { x: String(1800 + 18 + 115), y: "653" }, "Maintainer")),
          "\n      ",
          svgElement("circle", { cx: "1800", cy: "645", r: "34", fill: "#0d1117", stroke: "#4493f8", "stroke-width": "3" }),
          svgElement("image", { href: "assets/avatars/mona.jpg", x: "1769", y: "614", width: "62", height: "62", "clip-path": "url(#ppxClip)" })
        )
      ),
    ];
    g = [g, svgElement("circle", { class: "fm-dot sdd-dot", r: "9" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg mra-svg sdd-svg dh-svg ppx-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".sdd-dot"),
      comp = $("ppxL0_5"),
      avg = $("ppxL0_6");
    const cues = aw.cues({ svg, dot, pop: k => sfx.pop(k) });
    const CYC = 18000;
    let t0 = 0,
      cyc = -1;
    const on = (id, cls = "on") => $(id).classList.add(cls);
    const off = (id, cls = "on") => $(id).classList.remove(cls);
    const script = () => {
      const { at, flight } = cues.clear();
      at(200, () => (on("ppxLane0"), on("ppxSched")));
      flight(500, "ppxE0", 500, "#ab7df8", 0);
      at(1000, () => (on("ppxExp"), sfx.key(0.6)));
      flight(1200, "ppxE1", 400, "#ab7df8", 1);
      PERS.forEach((_, i) => at(1600 + i * 300, () => (on(`ppxP${i}`), sfx.pop(2 + i))));
      flight(2600, "ppxE2", 500, "#ab7df8", 4);
      at(3100, () => (on("ppxLane1"), on("ppxAgent"), sfx.key(0.7)));
      PERS.forEach((_, i) => flight(3300 + i * 400, `ppxA${i}`, 400, "#ab7df8", 5));
      at(4500, () => on("ppxS0"));
      [0, 1, 2, 3, 4, 5, 6].forEach(j => at(4700 + j * 230, () => (on(`ppxL0_${j}`), sfx.key(0.5))));
      flight(6400, "ppxE3", 500, "#ab7df8", 6);
      at(6900, () => (on("ppxLane2"), on("ppxDoc"), on("ppxCut"), on("ppxCl")));
      at(7400, () => (on("ppxHide"), on("ppxSeen"), on("ppxUnseen"), on("ppxRule", "bad")));
      at(8000, () => ((comp.textContent = sp(CUTS)), (avg.textContent = sp(AVG_CUT)), on("ppxL0_5", "drop"), on("ppxL0_6", "drop"), on("ppxS0", "bad"), on("ppxDrop"), sfx.omen()));
      at(8600, () => (on("ppxIssue"), sfx.notify()));
      flight(8900, "ppxE4", 600, "#ab7df8", 7);
      at(9500, () => (on("ppxLane3"), on("ppxCopilot"), on("ppxS1"), sfx.key(0.8)));
      [0, 1, 2, 3, 4].forEach(j => at(9700 + j * 300, () => (on(`ppxL1_${j}`), sfx.key(0.5))));
      at(10300, () => on("ppxL1_1", "gone"));
      flight(11300, "ppxE5", 500, "#ab7df8", 7);
      at(11800, () => (on("ppxDev"), sfx.review()));
      at(12500, () => (on("ppxL1_5"), on("ppxS1", "ok"), sfx.pop(8)));
      flight(12800, "ppxE6", 1700, "#3fb950", 7);
      at(14500, () => {
        on("ppxRule", "fixed");
        off("ppxRule", "bad");
        off("ppxDrop");
        on("ppxBack");
        comp.textContent = sp(FULL);
        avg.textContent = sp(AVG);
        off("ppxL0_5", "drop");
        on("ppxL0_5", "up");
        off("ppxL0_6", "drop");
        off("ppxS0", "bad");
        on("ppxS0", "ok");
        sfx.pop(9);
      });
    };
    // measured: every "Agent Persona Exploration" report issue by day since 8 Jun 2026 (when the report moved from discussions to issues);
    // g = closed by a merged PR that changed agent guidance, o = merged PR elsewhere, otherwise no merged PR
    const DAYS = [
      0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 17, 18, 19, 20, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 32, 33, 34, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 47, 48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 60, 61, 62, 63, 64,
      66, 67, 68, 69, 71, 72, 73, 74, 75, 76, 77, 78, 79, 81, 82, 83, 84, 85, 86, 87, 88, 106, 107, 108, 109, 110, 111, 112, 117, 118, 119, 120, 121, 122, 123, 124, 125, 126, 127, 128, 129, 130, 131, 132, 134, 135, 136, 137, 138, 139, 140,
      141, 142, 143, 144, 145, 146, 147, 148, 148, 149, 150, 151, 152, 153, 154, 155, 156, 157, 158, 159, 160,
    ];
    // one class per report, by index (days can repeat)
    const CLS = "gxgxxxxxxxxxxxxxxxxxxggxgxggxxxxxxxxxxxxxxxxgxgxxxgxgxxgxxxxgxxxgxxxxxxxxxxxxxxxxxxxxxxxxxoxxgxxgggxxxxxxxxxxxxxxxxxxxxxxxxxxggggxgxo";
    const TW = 540,
      TX = d => 10 + (d * (TW - 20)) / 160;
    let tl = [svgElement("text", { class: "t", x: "0", y: "16" }, "133 REPORTS · ", svgElement("tspan", { class: "g" }, "23 GUIDANCE"), " · 2 OTHER FIXES"), svgElement("line", { class: "ax", x1: "0", y1: "96", x2: String(TW), y2: "96" })];
    DAYS.forEach((d, i) => {
      const cls = CLS[i],
        hh = { g: 50, o: 30 }[cls] || 16;
      tl = [tl, svgElement("rect", { class: String(cls), style: "--i:" + String(Math.round(i / 3)), x: String(TX(d) - 1.5), y: String(96 - hh), width: "3", height: String(hh), rx: "1" })];
    });
    [
      [8, "Jun"],
      [38, "Jul"],
      [69, "Aug"],
      [100, "Sep"],
      [130, "Oct"],
      [155, "Nov"],
    ].forEach(([d, m]) => (tl = [tl, svgElement("text", { class: "m", x: String(TX(d)), y: "118" }, m)]));
    const tlSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    tlSvg.setAttribute("class", "dhm-tl ppx-tl");
    tlSvg.setAttribute("width", TW);
    tlSvg.setAttribute("height", 122);
    tlSvg.replaceChildren(...deckChildren(tl));
    const ppm = h(
      "div",
      { class: "dhm" },
      h(
        "div",
        { class: "dhm-k" },
        kpi("133", "daily reports", "filed"),
        kpi("25", "fixed by", ["merged PRs", h("br"), h("i", {}, "22 by Copilot")]),
        kpi("23", "guidance", "fixes", "g"),
        kpi("17,035 B", "agent file", ["probe reads", h("br"), h("i", {}, "first 8,000 B")], "r")
      ),
      tlSvg
    );
    const reset = () => {
      svg.querySelectorAll(".on, .hot, .ok, .bad, .gone, .fixed, .drop, .up").forEach(x => x.classList.remove("on", "hot", "ok", "bad", "gone", "fixed", "drop", "up"));
      comp.textContent = sp(FULL);
      avg.textContent = sp(AVG);
      dot.style.opacity = 0;
      script();
    };
    return {
      group: "process",
      under: "docs",
      notes:
        "What: The personas, scores, rule and fix in the loop are an illustrative example. Daily, gh-aw's Agent Persona Explorer role-plays three of nine personas, such as DevOps or legal, asks the workflow-authoring agent realistic requests and scores each answer. Then it probes: it reruns one scenario with only the first 8,000 bytes of each guidance file, since some prompt-file loaders expose no more, and reports rules past the cut. Measured, snapshot 15 November 2026: 133 reports from 8 June 2026; 25 closed by merged pull requests, 23 changing guidance files; the rest were replaced by the next report. The agent file is 17,035 bytes, so the probe sees under half.\nWhy: Guidance an agent never loads cannot help it.\nWhen: Use it to test any agent whose instructions keep growing.",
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
      },
      el: h(
        "section",
        { class: "slide" },
        h(
          "div",
          { class: "slide-head" },
          h("div", { class: "kicker" }, "Every day an agent plays your users, grades the workflow agent, and probes what its guidance hides"),
          h("h2", {}, letters("Personas · Probe · "), letters("Patch", "l-grad"))
        ),
        svg,
        ppm,
        h("div", { class: "dhm-cap" }, "MEASURED · snapshot 15 Nov 2026 · reports 8 Jun–15 Nov 2026 (160 d) · loop illustrative")
      ),
    };
  },
});
