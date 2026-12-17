window.CracktroDeck.slide({
  id: "issue-monster",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, kpi, letters, resetIndex, sfx, startGroup, svgElement, withPrompt }) => {
    // Issue Monster: other agents file cookie issues, a 15-minute scheduler gates cheaply before any agent starts, filters and scores the queue, and Issue Monster assigns up to three to Copilot; the measured strip covers gh-aw's Issue Monster
    resetIndex();
    const VW = 2160,
      VH = 680,
      QX = 270,
      QW = 410,
      QY = 90,
      PX = 1470,
      PW = 660,
      PY = 190;
    const ico = aw.icon;
    // wraps custom markup in an evidence node: the runtime's button attributes and a dashed halo [x, y, w, h, rx] behind it
    const evg = ({ evidence }, [hx, hy, hw, hh, hr], inner) => {
      const el = aw.agent({ x: 0, y: 0, evidence });
      el.setAttribute("class", "fm-tooltip fm-evidence");
      el.replaceChildren(...deckChildren([svgElement("rect", { class: "fm-halo", x: String(hx), y: String(hy), width: String(hw), height: String(hh), rx: String(hr) }), inner]));
      return el;
    };
    const agent = (id, c, y, w, label, icon, fill, cls, ev) => {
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
            svgElement("circle", { cx: String(x), cy: String(y), r: "34", fill: String(fill) }),
            ico(icon, x, y + 1, icon === "copilot" ? 38 : 30)
          )
        )
      );
    };
    // measured: the five title prefixes that fed the most picks; each pill opens the workflow's safe output that sets the prefix
    const SRC = [
      {
        t: "[deep-report]",
        evidence: {
          kind: "yaml",
          title: "Real deep-report issues",
          file: ".github/workflows/deep-report.md",
          first: 60,
          lines: [
            "  create-issue:",
            "    expires: 2d",
            '    title-prefix: "[deep-report] "',
            "    deduplicate-by-title: 28",
            "    labels: [automation, improvement, quick-win, cookie, code-quality, task-mining]",
            "    deduplicate-by-labels: [automation, improvement, quick-win, cookie, code-quality, task-mining]",
            "    max: 7",
          ],
          mark: [62, 64],
          note: "Deep Report files up to seven [deep-report] issues per run, each labelled cookie for Issue Monster.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/deep-report.md?plain=1#L60-L66",
        },
      },
      {
        t: "[aw-failures]",
        evidence: {
          kind: "yaml",
          title: "Real aw-failures issues",
          file: ".github/workflows/aw-failure-investigator.md",
          first: 44,
          lines: ["  create-issue:", "    expires: 7d", '    title-prefix: "[aw-failures] "', "    labels: [agentic-workflows, automation, scooby-snack]", "    max: 2", "    group: true"],
          mark: [46, 47],
          note: "The failure investigator titles its issues [aw-failures]; at this commit it labels them scooby-snack rather than cookie.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L44-L49",
        },
      },
      {
        t: "[lint-monster]",
        evidence: {
          kind: "yaml",
          title: "Real lint-monster outputs",
          file: ".github/workflows/lint-monster.md",
          first: 73,
          lines: [
            "safe-outputs:",
            "  create-pull-request:",
            "    exclude-lock-yml: true",
            '    title-prefix: "[lint-monster] "',
            "    labels: [automation, lint, cookie]",
            "    max: 3",
            "  close-issue:",
            "    max: 10",
            "    required-labels: [automation, lint, cookie]",
          ],
          mark: [76, 77, 81],
          note: "Lint Monster titles its output [lint-monster] and manages issues labelled automation, lint and cookie.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/lint-monster.md?plain=1#L73-L81",
        },
      },
      {
        t: "[refactor]",
        evidence: {
          kind: "yaml",
          title: "Real refactor issues",
          file: ".github/workflows/semantic-function-refactor.md",
          first: 32,
          lines: ["  create-issue:", "    expires: 2d", '    title-prefix: "[refactor] "', "    labels: [refactoring, code-quality, automated-analysis, scooby-snack]", "    max: 1"],
          mark: [34, 35],
          note: "Semantic function refactor files one [refactor] issue per run; at this commit it labels it scooby-snack rather than cookie.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L32-L36",
        },
      },
      {
        t: "[cli-consistency]",
        evidence: {
          kind: "yaml",
          title: "Real cli-consistency issues",
          file: ".github/workflows/cli-consistency-checker.md",
          first: 85,
          lines: ["  create-issue:", "    expires: 2d", '    title-prefix: "[cli-consistency] "', "    labels: [automation, cli, documentation, cookie]", "    max: 1"],
          mark: [87, 88],
          note: "The CLI consistency checker files one [cli-consistency] issue per run, labelled cookie.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/cli-consistency-checker.md?plain=1#L85-L89",
        },
      },
    ];
    // illustrative queue; fate 0 = survives the filters
    const Q = [
      ["bug · cache key clash", 0],
      ["refactor · split utils", "superseded"],
      ["docs · --json help", 0],
      ["bug · retry on 502", "has PR"],
      ["quick-win · unused arg", 0],
      ["lint · shadowed err", "assigned"],
      ["perf · slow compile", 0],
      ["bug · flaky retry", "retry 2/2"],
    ];
    const GATES = [
      [
        "open Copilot PRs < 5",
        "3 open",
        "5 open",
        {
          evidence: {
            kind: "yaml",
            title: "Real open pull request gate",
            file: ".github/workflows/issue-monster.md",
            first: 11,
            lines: ["  skip-if-match:", '    query: "is:pr is:open author:app/copilot-swe-agent -label:broccoli"', "    max: 5", '  skip-if-no-match: "is:issue is:open"'],
            mark: [12, 13],
            note: "Pre-activation skips the run while five open Copilot pull requests already exist.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L11-L14",
          },
        },
      ],
      [
        "build · test · lint green",
        "green",
        "red",
        {
          evidence: {
            kind: "yaml",
            title: "Real green build gate",
            file: ".github/workflows/issue-monster.md",
            first: 15,
            lines: ["  skip-if-check-failing:", "    include:", "      - build", "      - test", "      - lint-go", "      - lint-js", "    allow-pending: true"],
            mark: [15, 17, 18],
            note: "Pre-activation skips the run while the build, test or lint checks are failing.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L15-L21",
          },
        },
      ],
      [
        "no 429 in the last hour",
        "clear",
        "429",
        {
          evidence: {
            kind: "markdown",
            title: "Real rate limit gate",
            file: ".github/workflows/issue-monster.md",
            first: 594,
            lines: [
              "**Rate Limiting Protection:**",
              "- 🛡️ **Checks for rate-limited PRs in the last hour** before scheduling new work",
              "- If rate limiting is detected in recent Copilot PRs, the workflow skips all assignments to prevent further API issues",
              '- Looks for patterns: "rate limit", "API rate limit", "secondary rate limit", "abuse detection", "429", "too many requests"',
            ],
            mark: [595, 597],
            note: "A rate limit or 429 on a Copilot pull request from the last hour stops all assignments.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L594-L597",
          },
        },
      ],
    ];
    // gate that blocks each tick of a cycle; 3 = all pass
    const BLOCK = [0, 0, 1, 3];
    const RANK = [
      ["cache key clash", 92],
      ["docs · --json help", 75],
      ["quick-win · unused arg", 70],
      ["perf · slow compile", 48],
    ];
    const PR = [
      ["fn", "cache key clash", "✓ merged", "g"],
      ["fn", "docs · --json help", "✓ merged", "g"],
      ["fn", "quick-win · unused arg", "✕ closed", ""],
      ["q", "closed unmerged → retry 1/2", "", ""],
      ["q", "2 closed → topic retry-blocked", "", ""],
    ];
    const RY = k => 384 + k * 44;
    // [edge id, path, color, label, lx, ly]
    const EDGES = [
      ["qgaE0", `M${QX + QW + 8} 300 H724 V${RY(0) - 6} H748`, "p", "", 0, 0],
      ["qgaE1", `M1392 ${RY(1) - 6} H1414 V106 H1478`, "p", "", 0, 0],
      ["qgaE2", "M1782 106 H1863", "p", "assign ×3", 1822, 168],
      ["qgaE3", `M1800 ${PY + 308} V612 H${QX + QW / 2} V${QY + 438}`, "g", "merged · next tick in 15 min", 1140, 600],
    ];
    let g = svgElement("defs", {}, ...deckChildren(aw.arrow("qgaP", "#ab7df8"), "\n      ", aw.arrow("qgaG", "#3fb950")));
    g = [
      g,
      aw.lanes(
        [
          [0, 700, "QUEUE · COOKIE ISSUES"],
          [700, 1440, "GATE · EVERY 15 MIN"],
          [1440, VW, "ASSIGN · COPILOT"],
        ],
        { id: "qgaLane", width: VW, height: VH - 90 }
      ),
    ];
    SRC.forEach(({ t, ...ev }, i) => {
      const y = 126 + i * 84;
      g = [
        g,
        evg(
          ev,
          [10, y - 30, 244, 60, 30],
          svgElement("g", { class: "qga-src", id: "qgaS" + String(i) }, svgElement("rect", { x: "20", y: String(y - 22), width: "224", height: "44", rx: "22" }), svgElement("text", { x: "132", y: String(y + 6) }, t))
        ),
      ];
      g = [g, svgElement("path", { class: "fm-wire p", d: "M246 " + String(y) + " H" + String(QX - 6), "marker-end": "url(#qgaP)" })];
    });
    let qm = [
      startGroup(svgElement("g", { class: "sdd-panel", id: "qgaQ" })),
      svgElement("rect", { class: "sdd-card", x: String(QX), y: String(QY), width: String(QW), height: "430", rx: "16" }),
      "\n      ",
      svgElement("line", { class: "sdd-hd", x1: String(QX), y1: String(QY + 50), x2: String(QX + QW), y2: String(QY + 50) }),
      "\n      ",
      svgElement("text", { class: "sdd-file", x: String(QX + 20), y: String(QY + 33) }, "label:cookie"),
      svgElement("text", { class: "sdd-tag", x: String(QX + QW - 20), y: String(QY + 32) }, "QUEUE"),
    ];
    const sp = s => s.replace(/ /g, "\u00a0");
    Q.forEach(([t, f], j) => {
      qm = [qm, svgElement("text", { class: "sdd-ln", id: "qgaQ" + String(j), x: String(QX + 20), y: String(QY + 88 + j * 42) }, sp(t))];
      if (f) qm = [qm, svgElement("text", { class: "qga-fate", id: "qgaF" + String(j), x: String(QX + QW - 16), y: String(QY + 87 + j * 42) }, f)];
    });
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "yaml",
            title: "Real cookie queue",
            file: ".github/workflows/issue-monster.md",
            first: 146,
            lines: [
              '            // Search for open issues with "cookie" label and without excluded labels',
              '            // The "cookie" label indicates issues that are approved work queue items from automated workflows',
              '            const query = `is:issue is:open repo:${owner}/${repo} label:cookie -label:"${excludeLabels.join(\'" -label:"\')}"`;',
              "            core.info(`Searching: ${query}`);",
            ],
            mark: [147, 148],
            note: "The pre-activation script reads its queue from open issues labelled cookie, the work other workflows file.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L146-L149",
          },
        },
        [QX - 10, QY - 10, QW + 20, 450, 22],
        [qm, endGroup]
      ),
    ];
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "yaml",
            title: "Real 15-minute schedule",
            file: ".github/workflows/issue-monster.md",
            first: 8,
            lines: ["on:", "  workflow_dispatch:", "  schedule: every 15m"],
            mark: [10],
            note: "Issue Monster wakes every 15 minutes, and can also be run by hand.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L8-L10",
          },
        },
        [718, 82, 156, 48, 24],
        svgElement("g", { class: "rpa-day" }, ...deckChildren(ico("stopwatch", 740, 106, 26, "#ab7df8"), svgElement("text", { id: "qgaTick", x: "762", y: "115" }, "TICK 1")))
      ),
    ];
    GATES.forEach(([t, , , ev], i) => {
      const y = 140 + i * 68;
      g = [
        g,
        evg(
          ev,
          [750, y - 6, 640, 64, 14],
          svgElement(
            "g",
            { class: "qga-gate", id: "qgaG" + String(i) },
            svgElement("rect", { x: "760", y: String(y), width: "620", height: "52", rx: "10" }),
            svgElement("text", { x: "782", y: String(y + 33) }, t),
            svgElement("text", { class: "v", id: "qgaV" + String(i), x: "1360", y: String(y + 33) })
          )
        ),
      ];
    });
    g = [g, svgElement("text", { class: "sdd-stamp qga-skip", id: "qgaSkip", x: "1070", y: "440" }, "skip · the agent never starts")];
    let rm = svgElement("text", { class: "hff-sl qga-row", id: "qgaRankT", x: "760", y: String(RY(0) - 32) }, "filter · score: bug +40 · docs +35 · age");
    RANK.forEach(([t, s], k) => {
      const y = RY(k);
      rm = [
        rm,
        svgElement(
          "g",
          { class: "qga-row", id: "qgaR" + String(k) },
          svgElement("text", { x: "760", y: String(y) }, sp(t)),
          svgElement("rect", { x: "1060", y: String(y - 18), width: String(s * 2.6), height: "22", rx: "4" }),
          svgElement("text", { class: "n", x: "1380", y: String(y) }, s)
        ),
      ];
    });
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "yaml",
            title: "Real issue scoring",
            file: ".github/workflows/issue-monster.md",
            first: 414,
            lines: [
              "                if (issueLabels.includes('bug')) {",
              "                  score += 40;",
              "                }",
              "                if (issueLabels.includes('security')) {",
              "                  score += 45;",
              "                }",
              "                if (issueLabels.includes('documentation')) {",
              "                  score += 35;",
              "                }",
            ],
            mark: [414, 415, 420, 421],
            note: "The script scores surviving issues by label, bug +40 and documentation +35, before the agent sees them.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L414-L422",
          },
        },
        [748, 332, 664, RY(3) + 14 - 332, 14],
        rm
      ),
    ];
    let pm = [
      startGroup(svgElement("g", { class: "sdd-panel", id: "qgaP" })),
      svgElement("rect", { class: "sdd-card", x: String(PX), y: String(PY), width: String(PW), height: "308", rx: "16" }),
      "\n      ",
      svgElement("line", { class: "sdd-hd", x1: String(PX), y1: String(PY + 50), x2: String(PX + PW), y2: String(PY + 50) }),
      "\n      ",
      svgElement("text", { class: "sdd-file", x: String(PX + 20), y: String(PY + 33) }, "Copilot pull requests"),
      svgElement("text", { class: "sdd-tag", x: String(PX + PW - 20), y: String(PY + 32) }, "PR"),
    ];
    PR.forEach(([c, t, s, sc], j) => {
      const y = PY + 88 + j * 44;
      pm = [pm, svgElement("text", { class: "sdd-ln " + String(c), id: "qgaL" + String(j), x: String(PX + 20), y: String(y) }, sp(t))];
      if (s) pm = [pm, svgElement("text", { class: "qga-fate " + String(sc), id: "qgaT" + String(j), x: String(PX + PW - 20), y: String(y) }, s)];
    });
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "yaml",
            title: "Real retry block",
            file: ".github/workflows/issue-monster.md",
            first: 390,
            lines: [
              "                // Block topics that Copilot already attempted twice or more without a merge.",
              "                // These require human review before another agent session is spent.",
              "                const retryBlock = findRetryBlock(issue.title);",
              "                if (retryBlock) {",
              "                  core.warning(`🛑 Skipping #${issue.number}: retry-blocked topic — ${retryBlock.count} prior Copilot PR(s) closed without merging (#${retryBlock.prs.join(', #')}). Human review required.`);",
              "                  retryBlockedIssues.push({ number: issue.number, count: retryBlock.count, prs: retryBlock.prs });",
              "                  return false;",
              "                }",
            ],
            mark: [390, 391, 394],
            note: "Copilot pull requests closed without merging count against a topic; after two, the topic waits for human review.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L390-L397",
          },
        },
        [PX - 8, PY - 6, PW + 16, 322, 20],
        [pm, endGroup]
      ),
    ];
    for (const [id, d, c, lab, lx, ly] of EDGES) {
      g = [g, svgElement("path", { class: "fm-wire " + String(c), id: String(id), d: String(d), "marker-end": "url(#qga" + String(c.toUpperCase()) + ")" })];
      if (lab) g = [g, svgElement("text", { class: "mra-l " + String(c), x: String(lx), y: String(ly), "text-anchor": "middle" }, lab)];
    }
    g = [
      g,
      agent("qgaIM", 1630, 106, 250, "Issue Monster", "issue", "#8957e5", "", {
        evidence: {
          kind: "markdown",
          title: "Real Issue Monster prompt",
          file: ".github/workflows/issue-monster.md",
          first: 570,
          lines: [
            "# Issue Monster 🍪",
            "",
            "You are the **Issue Monster** - the Cookie Monster of issues! You love eating (resolving) issues by assigning them to the Copilot coding agent for resolution.",
            "",
            "## Your Mission",
            "",
            "Find up to three issues that need work and assign the Copilot coding agent once per issue to fix them. You work methodically, processing up to three separate issues every 15 minutes, ensuring they are completely different in topic to avoid conflicts.",
          ],
          mark: [572, 576],
          note: "The agent prompt asks for up to three unrelated issues per run, each handed to the Copilot coding agent.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L570-L576",
        },
      }),
    ];
    g = [
      g,
      agent("qgaCop", 1990, 106, 200, "Copilot", "copilot", "#238636", "g", {
        evidence: {
          kind: "comment",
          title: "Real assign-to-agent gate",
          file: "Comment on #73121 · [static-analysis] Suppress RGS-018 false positive on checksum-verified Agy install",
          outcome: "Fixed by Copilot · PR #74712 merged",
          first: 1,
          lines: [
            "🍪 **Issue Monster selected this for Copilot**",
            "",
            "I've identified this issue as a good candidate for automated resolution and requested assignment to the Copilot coding agent.",
            "",
            "If assignment succeeds, the Copilot coding agent will analyze the issue and create a pull request with the fix.",
            "",
            "Om nom nom\\! 🍪",
          ],
          mark: [1],
          note: "Issue Monster posted this comment; Copilot later fixed the issue in a merged pull request (#74712).",
          href: "https://github.com/github/gh-aw/issues/73121#issuecomment-6564988519",
          source: {
            kind: "yaml",
            file: ".github/workflows/issue-monster.md",
            first: 546,
            lines: ["safe-outputs:", "  assign-to-agent:", "    name: copilot", "    allowed: [copilot]", "    required-labels: [cookie]", "    max: 3", '    target: "*"'],
            mark: [547, 550, 551],
            note: "Issue Monster hands at most three cookie-labelled issues per run to Copilot.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L546-L552",
          },
        },
      }),
    ];
    g = [g, svgElement("circle", { class: "fm-dot sdd-dot", r: "9" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg mra-svg sdd-svg dh-svg qga-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".sdd-dot");
    const cues = aw.cues({ svg, dot, pop: k => sfx.pop(k) });
    const on = (id, cls = "on") => $(id).classList.add(cls);
    const off = (id, cls = "on") => $(id).classList.remove(cls);
    const SKIP = 1700;
    let cs = 0,
      cyc = -1,
      len = 0;
    const clearGates = () =>
      GATES.forEach((_, i) => {
        off(`qgaG${i}`, "ok");
        off(`qgaG${i}`, "no");
        $(`qgaV${i}`).textContent = "";
      });
    const script = c => {
      const { at, flight } = cues.clear();
      at(100, () => (on("qgaLane0"), on("qgaQ"), sfx.key(0.6)));
      SRC.forEach((_, i) => at(200 + i * 160, () => (on(`qgaS${i}`), on(`qgaQ${i}`), sfx.key(0.5))));
      Q.forEach((_, j) => j >= SRC.length && at(1000 + (j - SRC.length) * 160, () => on(`qgaQ${j}`)));
      // the cheap ticks: one gate blocks and no agent runs
      BLOCK.forEach((b, k) => {
        const T = 1500 + k * SKIP;
        at(T, () => {
          clearGates();
          off("qgaSkip");
          on("qgaLane1");
          $("qgaTick").textContent = `TICK ${c * BLOCK.length + k + 1}`;
          sfx.key(0.7);
        });
        GATES.forEach(([, okV, noV], i) => {
          if (i > b) return;
          at(T + 200 + i * 220, () => {
            const bad = i === b;
            on(`qgaG${i}`, bad ? "no" : "ok");
            $(`qgaV${i}`).textContent = bad ? `✕ ${noV}` : `✓ ${okV}`;
            bad ? sfx.block(false) : sfx.key(0.5);
          });
        });
        if (b < 3) at(T + 300 + b * 220, () => (on("qgaSkip"), sfx.pop(2)));
      });
      // the tick that passes: filter, score, assign
      const T = 1500 + (BLOCK.length - 1) * SKIP + 1000;
      at(T, () => (on("qgaQ", "ok"), sfx.notify()));
      Q.forEach(([, f], j) => f && at(T + 200 + j * 120, () => (on(`qgaQ${j}`, "gone"), on(`qgaF${j}`), sfx.block(false))));
      flight(T + 1300, "qgaE0", 600, "#ab7df8", 3);
      at(T + 1900, () => on("qgaRankT"));
      RANK.forEach((_, k) => at(T + 2000 + k * 220, () => (on(`qgaR${k}`), sfx.key(0.6))));
      at(T + 3000, () => ([0, 1, 2].forEach(k => on(`qgaR${k}`, "hit")), sfx.pop(4)));
      flight(T + 3300, "qgaE1", 800, "#ab7df8", 5);
      at(T + 4100, () => (on("qgaLane2"), on("qgaIM"), sfx.key(0.8)));
      flight(T + 4500, "qgaE2", 400, "#ab7df8", 6);
      at(T + 4900, () => (on("qgaCop"), on("qgaP"), sfx.key(0.8)));
      [0, 1, 2].forEach(j => at(T + 5100 + j * 260, () => (on(`qgaL${j}`), sfx.key(0.5))));
      [0, 1, 2].forEach(j =>
        at(T + 6100 + j * 450, () => {
          on(`qgaT${j}`);
          if (PR[j][3]) sfx.pop(6 + j);
          else (on(`qgaL${j}`, "fail"), sfx.block(false));
        })
      );
      at(T + 7600, () => (on("qgaL3"), sfx.key(0.5)));
      at(T + 8200, () => (on("qgaL4"), on("qgaP", "ok"), sfx.review()));
      flight(T + 8700, "qgaE3", 1700, "#3fb950", 7);
      return T + 11000;
    };
    const reset = c => {
      svg.querySelectorAll(".on, .hot, .ok, .no, .gone, .hit, .fail").forEach(x => x.classList.remove("on", "hot", "ok", "no", "gone", "hit", "fail"));
      clearGates();
      $("qgaTick").textContent = `TICK ${c * BLOCK.length + 1}`;
      dot.style.opacity = 0;
      len = script(c);
    };
    // measured: picks and picks closed by a merged Copilot PR, grouped by the issue's creation month (Apr–Nov 2026)
    const MONTHS = [
      ["Apr", 55, 39],
      ["May", 378, 260],
      ["Jun", 398, 58],
      ["Jul", 584, 387],
      ["Aug", 755, 534],
      ["Sep", 132, 4],
      ["Oct", 173, 27],
      ["Nov", 155, 107],
    ];
    const TW = 460,
      GW = TW / MONTHS.length,
      BH = v => (v * 76) / 755;
    let tl = [svgElement("text", { class: "t", x: "0", y: "16" }, "PICKED · ", svgElement("tspan", { class: "u" }, "MERGED BY COPILOT"), " · BY MONTH"), svgElement("line", { class: "ax", x1: "0", y1: "102", x2: String(TW), y2: "102" })];
    MONTHS.forEach(([m, p, u], i) => {
      const x = i * GW + GW / 2;
      tl = [
        tl,
        [
          svgElement("rect", { class: "p", style: "--i:" + String(2 * i), x: String(x - 19), y: String(102 - BH(p)), width: "18", height: String(BH(p)), rx: "1" }),
          svgElement("rect", { class: "u", style: "--i:" + String(2 * i + 1), x: String(x + 1), y: String(102 - BH(u)), width: "18", height: String(BH(u)), rx: "1" }),
        ],
      ];
      tl = [tl, svgElement("text", { class: "m", x: String(x), y: "122" }, m)];
    });
    // Sep–Oct: the assign-to-agent token had expired, so picks got no Copilot PR
    const k0 = 5 * GW + 4,
      k1 = 7 * GW - 4;
    tl = [tl, [svgElement("path", { class: "k", d: "M" + String(k0) + " 80V72H" + String(k1) + "V80" }), svgElement("text", { class: "kt", x: String((k0 + k1) / 2), y: "64" }, "token expired")]];
    const tlSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    tlSvg.setAttribute("class", "dhm-tl hff-tl qga-tl");
    tlSvg.setAttribute("width", TW);
    tlSvg.setAttribute("height", 126);
    tlSvg.replaceChildren(...deckChildren(tl));
    const strip = h(
      "div",
      { class: "dhm qga-m" },
      h(
        "div",
        { class: "dhm-k" },
        kpi("2,630", "picked", "issues assigned"),
        kpi("1,416", "fixed by", ["merged PRs", h("br"), h("i", {}, "Copilot · 54%")], "g"),
        kpi("8.1 h", "median", "issue → merge"),
        kpi("1,126", "merged", "within a day"),
        kpi("92%", "runs", ["skip the agent", h("br"), h("i", {}, "567 of 615 · 7 d")])
      ),
      tlSvg
    );
    return withPrompt({
      group: "process",
      under: "prr",
      notes:
        "What: Issue Monster drains the cookie label, a queue of follow-ups filed by other workflows, every 15 minutes. The animated queue, scores and gates are illustrative. Cheap pre-activation gates check open Copilot pull requests, green builds and recent rate limits; a script filters and scores issues; only then does an agent pick up to three and assign them to Copilot.\nWhy: Deterministic gates avoid paying for an agent when nothing can proceed. Measured strip, snapshot 16 November 2026: from 19 April, 2,630 picks; 1,416 (54 percent) closed by merged Copilot pull requests, median 8.1 hours. 567 of 615 runs, 9 to 15 November, stopped before the agent. The maintainer attributed the September–October dip to an expired assign-to-agent token that was not refreshed; the gates don't check it.\nWhen: Use it to turn a backlog label into steady, capped work.",
      enter() {
        cyc = -1;
      },
      tick(t) {
        if (cyc < 0 || t - cs >= len) {
          cs = t;
          reset(++cyc);
        }
        const u = t - cs;
        cues.play(u);
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Issue Monster loves cookie issues"), h("h2", {}, letters("Issue "), letters("Monster", "l-grad"))),
        svg,
        strip,
        h("div", { class: "dhm-cap" }, "MEASURED · snapshot 16 Nov 2026 · picks 19 Apr–16 Nov 2026 (211 d) · by issue month · runs 9–15 Nov · loop illustrative")
      ),
    });
  },
});
