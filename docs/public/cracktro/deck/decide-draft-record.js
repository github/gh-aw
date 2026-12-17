window.CracktroDeck.slide({
  id: "decide-draft-record",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, kpi, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Decide · Draft · Record: a ready pull request with no linked decision gets a drafted ADR that is finalized, merged with the code and read back by later agents
    resetIndex();
    const VW = 2160,
      VH = 680,
      PY = 168,
      PH = 372;
    // an illustrative pull request, its drafted ADR and the review
    const PANELS = [
      [
        40,
        540,
        "pull request",
        "READY",
        [
          ["h", "Cache hot reads"],
          ["", "src/ pkg/   +312 lines"],
          ["", "ADR linked        –"],
          ["", "label  implementation"],
          ["pass", "→ needs a decision"],
        ],
      ],
      [
        680,
        620,
        "docs/adr/use-cache.md",
        "DRAFT",
        [
          ["h", "# Use a read-through cache"],
          ["q", "Status: Draft"],
          ["fn", "## Context"],
          ["", "  hot reads hit the API"],
          ["fn", "## Decision"],
          ["", "  cache, 5-minute TTL"],
          ["fn", "## Alternatives · Consequences"],
        ],
      ],
      [
        1460,
        640,
        "review",
        "PR",
        [
          ["fn", "docs/adr/use-cache.md"],
          ["add", "+ why not a CDN"],
          ["gone", "Status: Draft"],
          ["add", "Status: Accepted"],
          ["", "code + decision together"],
          ["pass", "✓ merged"],
        ],
      ],
    ];
    // [edge id, path, color, label, lx, ly]
    const EDGES = [
      ["ddrE0", "M342 106 H682", "p", "ready for review", 512, 90],
      ["ddrE1", "M1104 106 H1462", "p", "push", 1283, 90],
      ["ddrE2", "M1780 544 V630 H1028", "g", "merged with the code", 1520, 614],
      ["ddrE3", "M954 630 H458", "p", "why was it built this way?", 704, 614],
    ];
    let g = svgElement("defs", {}, ...deckChildren(aw.avatarClip("ddrClip"), "\n      ", aw.arrow("ddrP", "#ab7df8"), "\n      ", aw.arrow("ddrG", "#3fb950")));
    g = [
      g,
      aw.lanes(
        [
          [0, 620, "READY"],
          [620, 1400, "DRAFT"],
          [1400, VW, "DECIDE"],
        ],
        { id: "ddrLane", width: VW, height: VH - 90 }
      ),
    ];
    const sp = s => s.replace(/ /g, "\u00a0");
    PANELS.forEach(([x, w, file, tag, lines], i) => {
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "sdd-panel", id: "ddrP" + String(i) })),
          svgElement("rect", { class: "sdd-card", x: String(x), y: String(PY), width: String(w), height: String(PH), rx: "16" }),
          "\n        ",
          svgElement("line", { class: "sdd-hd", x1: String(x), y1: String(PY + 50), x2: String(x + w), y2: String(PY + 50) }),
          "\n        ",
          svgElement("text", { class: "sdd-file", x: String(x + 22), y: String(PY + 33) }, file),
          svgElement("text", { class: "sdd-tag", x: String(x + w - 22), y: String(PY + 32) }, tag),
        ],
      ];
      lines.forEach(([c, s], j) => (g = [g, svgElement("text", { class: "sdd-ln " + String(c), id: "ddrL" + String(i) + "_" + String(j), x: String(x + 22), y: String(PY + 88 + j * 40) }, sp(s))]));
      g = [g, endGroup];
    });
    for (const [id, d, c, lab, lx, ly] of EDGES) {
      g = [g, svgElement("path", { class: "fm-wire " + String(c), id: String(id), d: String(d), "marker-end": "url(#ddr" + String(c === "g" ? "G" : "P") + ")" })];
      if (lab) g = [g, svgElement("text", { class: "mra-l " + String(c), x: String(lx), y: String(ly), "text-anchor": "middle" }, lab)];
    }
    g = [g, svgElement("g", { class: "fm-task", id: "ddrPRl" }, ...deckChildren(aw.pill({ x: 88, y: 106, w: 250, label: "PR ready", cls: "g" })))];
    g = [
      g,
      aw.box({
        id: "ddrPR",
        x: 88,
        y: 106,
        icon: "pr",
        evidence: {
          kind: "yaml",
          title: "Real gate trigger",
          file: ".github/workflows/design-decision-gate.md",
          first: 5,
          lines: ["on:", "  pull_request:", "    types: [labeled, ready_for_review]", '    names: ["implementation"]', "    paths:"],
          mark: [7, 8],
          note: "The gate starts when a pull request is marked ready for review or labeled implementation.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/design-decision-gate.md?plain=1#L5-L9",
        },
      }),
    ];
    g = [
      g,
      aw.agent({
        id: "ddrAgent",
        x: 720,
        y: 106,
        w: 380,
        label: "Design Decision Gate",
        engine: "pi",
        evidence: {
          kind: "comment",
          title: "Real ADR write scope",
          file: "Comment on #82616 · Add opt-in linter for repeated regexp matching",
          outcome: "On a merged pull request",
          first: 26,
          lines: [
            "ADRs create a searchable, permanent record of **why** the codebase looks the way it does. Future contributors will thank you.",
            "",
            "An ADR must contain these four sections to be considered complete:",
            "",
            "- **Context** — What is the problem? What forces are at play?",
            "- **Decision** — What did you decide? Why?",
            "- **Alternatives Considered** — What else could have been done?",
            "- **Consequences** — What are the trade-offs (positive and negative)?",
          ],
          mark: [26],
          note: "Design Decision Gate 🏗️ posted this comment; the pull request merged afterwards.",
          href: "https://github.com/github/gh-aw/pull/82616#issuecomment-7294843618",
          source: {
            kind: "yaml",
            file: ".github/workflows/design-decision-gate.md",
            first: 86,
            lines: [
              "safe-outputs:",
              "  add-comment:",
              "    max: 2",
              "    hide-older-comments: true",
              "  push-to-pull-request-branch:",
              "    allowed-files:",
              "      - docs/adr/**",
              "    patch-format: bundle",
              "    exclude-lock-yml: true",
              "    ignore-missing-branch-failure: true",
            ],
            mark: [90, 91, 92],
            note: "The gate may comment and push to the pull request branch, but only files under docs/adr.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/design-decision-gate.md?plain=1#L86-L95",
          },
        },
      }),
    ];
    g = [
      g,
      aw.maintainer({
        id: "ddrMaint",
        x: 1500,
        y: 106,
        w: 300,
        clip: "ddrClip",
        evidence: {
          kind: "markdown",
          title: "Real hand-off to people",
          file: ".github/workflows/design-decision-gate.md",
          first: 358,
          lines: [
            "<summary>📋 What to do next</summary>",
            "",
            "1. **Review the draft ADR** committed to your branch — it was generated from the PR diff",
            "2. **Complete the missing sections** — add context the AI couldn't infer, refine the decision rationale, and list real alternatives you considered",
            "3. **Commit the finalized ADR** to `docs/adr/` on your branch",
            "4. **Reference the ADR in this PR body** by adding a line such as:",
            "   > ADR: [ADR-{NNNN}: {Title}](docs/adr/{NNNN}-{title}.md)",
            "",
            "Once an ADR is linked in the PR body, this gate will re-run and verify the implementation matches the decision.",
          ],
          mark: [360, 361, 362],
          note: "The gate's comment hands the draft to people, who review, complete and commit the ADR before the merge.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/design-decision-gate.md?plain=1#L358-L366",
        },
      }),
    ];
    g = [
      g,
      aw.box({
        id: "ddrDocs",
        x: 990,
        y: 630,
        icon: "file",
        evidence: {
          kind: "markdown",
          title: "Real ADR store",
          file: ".github/agents/adr-writer.agent.md",
          first: 17,
          lines: ["## Storage Convention", "", "`docs/adr/NNNN-kebab-case-title.md` — `NNNN` is zero-padded 4 digits, lowercase kebab-case title, hyphens only.", "", "Example: `docs/adr/0001-use-postgresql-for-primary-storage.md`"],
          mark: [19],
          note: "The ADR writer agent the gate builds on keeps every record as a Markdown file in docs/adr.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/agents/adr-writer.agent.md?plain=1#L17-L21",
        },
      }),
    ];
    g = [g, svgElement("text", { class: "ddr-lbl", x: "990", y: "584" }, "docs/adr")];
    g = [
      g,
      aw.agent({
        id: "ddrNext",
        x: 120,
        y: 630,
        w: 330,
        label: "Next agent",
        engine: "copilot",
        evidence: {
          kind: "markdown",
          title: "Real ADR reader",
          file: ".github/workflows/pr-specification-reviewer.md",
          first: 216,
          lines: [
            "**Synchronize:** Propose replacements only when the PR's explicit design/ADR or change rationale,",
            "implementation, and relevant test expectations agree on an intentional change,",
            "and it preserves existing mandatory/security guarantees. A PR description alone",
            "is insufficient. Compatible additions and demonstrably stale informative text",
            "are eligible; unapproved breaking changes or security-policy changes are not.",
          ],
          mark: [216],
          note: "A later agent, PR Specification Reviewer, reads the ADR's rationale before it changes a specification.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-specification-reviewer.md?plain=1#L216-L220",
        },
      }),
    ];
    g = [g, svgElement("circle", { class: "fm-dot sdd-dot", r: "9" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg mra-svg sdd-svg dh-svg ddr-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".sdd-dot");
    const cues = aw.cues({ svg, dot, pop: k => sfx.pop(k) });
    let start = 0,
      len = 0;
    const on = (id, cls = "on") => $(id).classList.add(cls);
    const begin = () => {
      svg.querySelectorAll(".on, .hot, .ok, .gone").forEach(x => x.classList.remove("on", "hot", "ok", "gone"));
      dot.style.opacity = 0;
      const { at, flight } = cues.clear();
      at(200, () => (on("ddrLane0"), on("ddrPR"), on("ddrPRl"), on("ddrP0"), sfx.key(0.6)));
      [0, 1, 2, 3, 4].forEach(j => at(400 + j * 230, () => (on(`ddrL0_${j}`), sfx.key(0.5))));
      at(1600, () => (on("ddrP0", "ok"), sfx.pop(2)));
      flight(1900, "ddrE0", 600, "#ab7df8", 3);
      at(2500, () => (on("ddrLane1"), on("ddrAgent"), on("ddrP1"), sfx.key(0.8)));
      [0, 1, 2, 3, 4, 5, 6].forEach(j => at(2700 + j * 230, () => (on(`ddrL1_${j}`), sfx.key(0.5))));
      flight(4400, "ddrE1", 600, "#ab7df8", 5);
      at(5000, () => (on("ddrLane2"), on("ddrMaint"), on("ddrP2"), sfx.review()));
      [0, 1, 2, 3, 4].forEach(j => at(5200 + j * 300, () => (on(`ddrL2_${j}`), sfx.key(0.5))));
      at(6000, () => on("ddrL2_2", "gone"));
      at(6900, () => (on("ddrL2_5"), on("ddrP2", "ok"), sfx.pop(8)));
      flight(7200, "ddrE2", 1500, "#3fb950", 7);
      at(8700, () => (on("ddrDocs"), on("ddrP1", "ok"), sfx.pop(9)));
      flight(9300, "ddrE3", 1200, "#ab7df8", 10);
      at(10500, () => (on("ddrNext"), sfx.key(0.8)));
      len = 14000;
    };
    // measured: ADR files on gh-aw main by month first added (snapshot 16 Nov 2026; November is partial)
    const MONTHS = [
      ["Apr", 101],
      ["May", 94],
      ["Jun", 108],
      ["Jul", 174],
      ["Aug", 151],
      ["Sep", 90],
      ["Oct", 197],
      ["Nov", 65],
    ];
    const TW = 470,
      MAX = Math.max(...MONTHS.map(m => m[1]));
    let tl = [svgElement("text", { class: "t", x: "0", y: "16" }, "980 ADRS ON MAIN · BY MONTH"), svgElement("line", { class: "ax", x1: "0", y1: "96", x2: String(TW), y2: "96" })];
    MONTHS.forEach(([m, v], i) => {
      const x = 14 + i * 58,
        hh = (v * 54) / MAX;
      tl = [tl, svgElement("rect", { class: String(i === MONTHS.length - 1 ? "h" : ""), style: "--i:" + String(i), x: String(x), y: String(96 - hh), width: "36", height: String(hh), rx: "2" })];
      tl = [tl, [svgElement("text", { class: "v", x: String(x + 18), y: String(90 - hh) }, v), svgElement("text", { class: "m", x: String(x + 18), y: "118" }, m)]];
    });
    const tlSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    tlSvg.setAttribute("class", "dhm-tl ddm-tl");
    tlSvg.setAttribute("width", TW);
    tlSvg.setAttribute("height", 122);
    tlSvg.replaceChildren(...deckChildren(tl));
    const ddm = h(
      "div",
      { class: "dhm" },
      h("div", { class: "dhm-k" }, kpi("980", "ADRs", "in docs/adr"), kpi("163", "added in", "the last 30 days"), kpi("582", "drafted by", "the ADR agent", "g"), kpi("82%", "still", "Status: Draft", "r")),
      tlSvg
    );
    return {
      group: "process",
      under: "prr",
      notes:
        "What: The pull request, decision record, review and next agent in the flow are an illustrative example. When a pull request is ready for review and carries a design decision with no linked architecture decision record (ADR), the Design Decision Gate drafts one: context, decision, alternatives and consequences. The author and a maintainer finish it, and it merges with the code. Measured on gh-aw main, snapshot 16 November 2026: 980 ADR files since 11 April 2026, 163 in the last 30 days, 582 with the drafting agent's footer; 799 still say Draft.\nWhy: Agents and people later read ADRs to learn why code was built that way. Limitation: drafts merge but are rarely finalised.\nWhen: Use it when design reasoning tends to vanish into pull request threads.",
      enter() {
        start = 0;
      },
      tick(t) {
        if (!start) {
          start = t;
          begin();
        }
        let u = t - start;
        if (u > len) {
          start = t;
          u = 0;
          begin();
        }
        cues.play(u);
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Pull requests that need a decision get a drafted ADR; later agents read it to learn why"), h("h2", {}, letters("Decide · Draft · "), letters("Record", "l-grad"))),
        svg,
        ddm,
        h("div", { class: "dhm-cap" }, "MEASURED · snapshot 16 Nov 2026 · ADRs on main 11 Apr–16 Nov 2026 (219 d) · flow illustrative")
      ),
    };
  },
});
