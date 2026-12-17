window.CracktroDeck.slide({
  id: "dreaming",
  scope: true,
  build: ({ aw, deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Dreaming (mine → cluster → design): a nightly agent mines the activity between people and agents (review threads, sessions, reopened issues, failed runs, token spend) and turns recurring patterns into new workflows, tighter prompts, linters and skills; the examples below are gh-aw's own dreams
    resetIndex();
    const ico = aw.icon;
    const CX = 900,
      CY = 240,
      CR = 116;
    // illustrative, synthetic activity: [icon, ring colour, text]; people in blue, agents in purple
    const ACT = [
      ["person", "#4493f8", "review: “use slices.SortFunc” ×12"],
      ["copilot", "#8957e5", "session: 40 turns to fix one test"],
      ["issue", "#9198a1", "issue reopened: same flaky test"],
      ["comment", "#4493f8", "“@copilot add the permission” ×7"],
      ["xCircle", "#f85149", "run failed: same lint, 9th time"],
      ["stopwatch", "#9198a1", "agent run: 2.1M tokens, one diff"],
    ];
    // mined patterns (synthetic)
    const PAT = [
      [680, "repeated nit"],
      [900, "recurring failure"],
      [1120, "wasted turns"],
    ];
    // designs the dream proposes: [icon, title, detail]
    const OUT = [
      ["shieldCheck", "New linter", "analyzer: prefer slices.SortFunc"],
      ["file", "New agentic workflow", "flaky-test-quarantine.md"],
      ["stopwatch", "Optimized prompt", "fewer turns, fewer tokens"],
      ["tasklist", "Sharper skill", "permissions guidance for agents"],
    ];
    const RY = i => 92 + i * 66,
      OY = i => 76 + i * 112;
    let g = [svgElement("text", { class: "drm-lane", x: "250", y: "30" }, "ACTIVITY"), svgElement("text", { class: "drm-lane", x: String(CX), y: "30" }, "DREAM"), svgElement("text", { class: "drm-lane", x: "1530", y: "30" }, "DESIGN")];
    ACT.forEach(([ic, col, txt], i) => {
      const y = RY(i);
      g = [g, svgElement("path", { class: "drm-w", id: "drmIn" + String(i), pathLength: "1", d: "M520 " + String(y) + " C640 " + String(y) + ", 680 " + String(CY) + ", " + String(CX - CR - 6) + " " + String(CY) })];
      g = [
        g,
        svgElement(
          "g",
          { class: "drm-r", id: "drmR" + String(i) },
          ...deckChildren(svgElement("circle", { cx: "40", cy: String(y), r: "24", fill: "#0d1117", stroke: String(col), "stroke-width": "2.5" }), ico(ic, 40, y, 26, col), svgElement("text", { x: "78", y: String(y + 8) }, txt))
        ),
      ];
    });
    OUT.forEach(([, ,], i) => {
      const y = OY(i) + 44;
      g = [g, svgElement("path", { class: "drm-w g", id: "drmOut" + String(i), pathLength: "1", d: "M" + String(CX + CR + 6) + " " + String(CY) + " C1140 " + String(CY) + ", 1170 " + String(y) + ", 1262 " + String(y) })];
    });
    g = [
      g,
      svgElement(
        "g",
        { id: "drmCore" },
        ...deckChildren(
          svgElement("circle", { class: "drm-core", cx: String(CX), cy: String(CY), r: String(CR) }),
          ico("copilot", CX, CY + 6, 96, "#d2a8ff"),
          "\n      ",
          svgElement("circle", { cx: String(CX + 58), cy: String(CY - 62), r: "24", fill: "#d2a8ff" }),
          svgElement("circle", { cx: String(CX + 70), cy: String(CY - 72), r: "21", fill: "#161b22" }),
          "\n      ",
          svgElement("text", { class: "drm-z", x: String(CX + 82), y: String(CY - 96) }, "z"),
          svgElement("text", { class: "drm-z b", x: String(CX + 98), y: String(CY - 120) }, "z"),
          svgElement("text", { class: "drm-z c", x: String(CX + 114), y: String(CY - 144) }, "Z")
        )
      ),
    ];
    [
      [760, 120, 0],
      [1040, 108, 0.7],
      [742, 330, 1.3],
      [1062, 352, 0.4],
      [830, 90, 1.9],
      [985, 390, 1.1],
    ].forEach(([x, y, d]) => (g = [g, svgElement("circle", { class: "drm-star", cx: String(x), cy: String(y), r: "3.5", style: "animation-delay:" + String(d) + "s" })]));
    g = [g, svgElement("text", { class: "drm-cap", x: String(CX), y: String(CY + CR + 34) }, "nightly: mine · cluster · design")];
    PAT.forEach(
      ([x, txt], i) => (g = [g, svgElement("g", { class: "drm-t", id: "drmT" + String(i) }, svgElement("rect", { x: String(x - 100), y: "410", width: "200", height: "44", rx: "22" }), svgElement("text", { x: String(x), y: "438" }, txt))])
    );
    OUT.forEach(([ic, ttl, sub], i) => {
      const y = OY(i);
      g = [
        g,
        svgElement(
          "g",
          { class: "drm-c", id: "drmC" + String(i) },
          ...deckChildren(
            svgElement("rect", { x: "1270", y: String(y), width: "520", height: "88", rx: "16" }),
            ico(ic, 1316, y + 44, 30, "#3fb950"),
            svgElement("text", { class: "ttl", x: "1354", y: String(y + 38) }, ttl),
            svgElement("text", { class: "sub", x: "1354", y: String(y + 68) }, sub)
          )
        ),
      ];
    });
    g = [
      g,
      [
        svgElement("path", { class: "drm-loop", id: "drmLoop", d: "M1530 524 V536 H250 V" + String(RY(5) + 30) }),
        svgElement("text", { class: "drm-lt", id: "drmLt", x: String(CX), y: "526" }, "tomorrow, people and agents work with what the dream designed"),
      ],
    ];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "drm-svg");
    svg.setAttribute("viewBox", "0 0 1800 566");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id);
    // [ms into the cycle, element ids to light, sound]
    const CYC = 11500;
    const STEPS = [
      ...ACT.map((_, i) => [300 + i * 520, [`drmR${i}`], () => sfx.pop(i)]),
      ...ACT.map((_, i) => [600 + i * 520, [`drmIn${i}`], null]),
      [1000, ["drmCore"], null],
      ...PAT.map((_, i) => [3900 + i * 650, [`drmT${i}`], () => sfx.key(0.7)]),
      ...OUT.map((_, i) => [6000 + i * 650, [`drmOut${i}`, `drmC${i}`], () => sfx.pop(i + 2)]),
      [8900, ["drmLoop", "drmLt"], () => sfx.notify(false)],
    ];
    let t0 = 0,
      cyc = -1,
      done = new Set();
    const reset = () => {
      svg.querySelectorAll(".on").forEach(x => x.classList.remove("on"));
      svg.classList.remove("drm-hot");
      done = new Set();
    };
    const drmEv = [
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real review mining",
        file: ".github/workflows/linter-miner.md",
        first: 220,
        lines: ["Look for:", '- Review comments mentioning specific Go constructs (e.g. "forgot defer", "ignored error", "nil check", "context not passed")', "- Bug reports that could have been caught by a linter"],
        mark: [221],
        note: "Linter Miner reads review comments that keep correcting the same Go construct.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L220-L222",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real session insights",
        file: ".github/workflows/copilot-session-insights.md",
        first: 3,
        lines: [
          "name: Copilot Session Insights",
          "description: Analyzes GitHub Copilot coding agent sessions to provide detailed insights on usage patterns, success rates, and performance metrics",
          "on:",
          "  schedule:",
          "    # Daily at 8:00 AM Pacific Time (16:00 UTC)",
          "    - cron: daily",
        ],
        mark: [4],
        note: "Copilot Session Insights analyzes coding agent sessions daily for usage patterns, success rates and performance.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/copilot-session-insights.md?plain=1#L3-L8",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real issue clustering",
        file: ".github/workflows/aw-issue-clustering.md",
        first: 2,
        lines: [
          "name: AW Essential Issue Clustering",
          "description: Reclusters AW-generated issues using discussions and deep reports into a ranked, assignable essential ten",
          "intent: Reduce operator effort by turning recurring AW findings into coherent assignments and closing resolved AW sources without touching human-authored work.",
          "on:",
          "  schedule: daily",
          "  workflow_dispatch:",
        ],
        mark: [4],
        note: "AW Essential Issue Clustering turns recurring AW-generated issues into coherent assignments every day.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-issue-clustering.md?plain=1#L2-L7",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real PR conversation mining",
        file: ".github/workflows/copilot-pr-nlp-analysis.md",
        first: 3,
        lines: [
          "name: Copilot PR Conversation NLP Analysis",
          "description: Performs natural language processing analysis on Copilot PR conversations to extract insights and patterns from user interactions",
          "on:",
          "  schedule:",
          "    # ~10 AM UTC, weekdays only (scattered to avoid thundering herd)",
          '    - cron: "daily around 10:00 on weekdays"',
        ],
        mark: [4],
        note: "Copilot PR Conversation NLP Analysis mines the conversations people have with Copilot on pull requests.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/copilot-pr-nlp-analysis.md?plain=1#L3-L8",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real failed-run mining",
        file: ".github/workflows/aw-failure-investigator.md",
        first: 380,
        lines: [
          "## Mission",
          "",
          "1. Find recent failures from agentic workflows in the last 6 hours.",
          "2. Correlate findings with currently open `agentic-workflows` issues.",
          "3. Perform large-scale failure analysis using logs + audit + audit-diff.",
          "4. When repeated failures are already tracked by an open `agentic-workflows` issue, do not open a new issue for them — close the new duplicate source failure issues and associate them with the existing issue. Close fixed/stale issues first, then create only the minimum necessary linked fix sub-issues for genuinely uncovered failures, and close every source failure issue represented by a consolidated issue.",
        ],
        mark: [382, 385],
        note: "AW Failure Investigator collects recent failed runs and folds repeated failures into existing tracking issues.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L380-L385",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real token audit",
        file: ".github/workflows/agentic-token-audit.md",
        first: 117,
        lines: [
          "You are the Agentic Workflow Auditor — a workflow that tracks daily AI Credit (AIC) spend and token consumption across all agentic workflows in this repository and maintains a historical record for trend analysis.",
          "",
          "## Mission",
          "",
          "1. Parse the pre-downloaded agentic workflow logs and compute per-workflow AIC spend and token usage metrics.",
        ],
        mark: [117, 121],
        note: "The Agentic Workflow Auditor records per-workflow AI credit and token spend every day.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agentic-token-audit.md?plain=1#L117-L121",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real dreaming workflow",
        file: ".github/workflows/weekly-git-simulator-dreaming.md",
        first: 3,
        lines: [
          "name: Weekly Git Simulator Dreaming",
          "description: Consolidate recorded git simulator observations into bounded, evidence-backed lessons without rewriting simulator progress",
          "intent: Help the git simulator recognize recurring configuration boundaries without relying on stale or unsupported strategy notes.",
          "on:",
          "  schedule: weekly",
          "  workflow_dispatch:",
        ],
        mark: [3, 5, 7],
        note: "gh-aw runs a scheduled dreaming workflow that consolidates recorded observations into evidence-backed lessons.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/weekly-git-simulator-dreaming.md?plain=1#L3-L8",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real repeated-pattern hunt",
        file: ".github/workflows/linter-miner.md",
        first: 222,
        lines: ["- Bug reports that could have been caught by a linter", "- Discussions about code quality, linting, or static analysis", "- Repeating patterns mentioned across multiple threads"],
        mark: [224],
        note: "Linter Miner looks for patterns that repeat across multiple threads before proposing a linter.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L222-L224",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real failure clusters",
        file: ".github/workflows/aw-failure-investigator.md",
        first: 403,
        lines: [
          "Use the `failure-classifier` agent, passing the full `failures` array (including `truncated_error_logs`) from the prefetch payload.",
          "It returns compact JSON with severity-ranked clusters (id, severity, representative_run_id, comparator_run_id, workflows, error_signature).",
          "",
          "Then use the `issue-matcher` agent, passing the cluster summaries and `existing_tracking_issues` from the prefetch payload.",
          "It returns which clusters are already tracked (matched) and which are new gaps.",
        ],
        mark: [404],
        note: "Failed runs are clustered by error signature and matched against already tracked clusters.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L403-L407",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real turns analysis",
        file: ".github/workflows/agentic-token-optimizer.md",
        first: 195,
        lines: [
          "1. Select one workflow using repo-memory and pre-aggregated data.",
          "2. Analyze AIC, tokens, turns, errors, tool usage patterns, and prompt structure across multiple runs.",
          "3. Propose safe, high-impact optimizations with evidence, including inline sub-agent refactors only when they are a clear fit.",
        ],
        mark: [196],
        note: "The Agentic Workflow Optimizer analyzes tokens and turns across runs to find wasted work.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agentic-token-optimizer.md?plain=1#L195-L197",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real linter PR output",
        file: ".github/workflows/linter-miner.md",
        first: 72,
        lines: [
          "safe-outputs:",
          "  create-pull-request:",
          '    title-prefix: "[linter-miner] "',
          "    labels: [automation, go-linters, cookie]",
          '    fallback-labels: ["backlog:engineering-quality", automation, go-linters, cookie]',
          "    reviewers: [copilot]",
          "    draft: true",
        ],
        mark: [73, 78],
        note: "Linter Miner proposes each new analyzer as a draft pull request that people review.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L72-L78",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real workflow opportunities",
        file: ".github/workflows/repo-audit-analyzer.md",
        first: 346,
        lines: [
          "## Phase 4: Identify Agentic Workflow Opportunities",
          "",
          "Based on the analysis, identify specific opportunities for agentic workflows:",
          "",
          "### 4.1 Daily Improver Opportunities",
          "",
          "Patterns that suggest daily/scheduled improvements:",
        ],
        mark: [346, 348],
        note: "The Repository Audit analyzer turns patterns it finds into proposed agentic workflows.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/repo-audit-analyzer.md?plain=1#L346-L352",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real prompt efficiency check",
        file: ".github/workflows/agentic-token-optimizer.md",
        first: 256,
        lines: [
          "| Area | Required checks | Output |",
          "|---|---|---|",
          "| Tool usage | Compare configured tools from workflow source vs observed usage across multiple runs | Keep / Consider removing / Remove |",
          "| AI credit spend | Evaluate AIC, token totals, cache efficiency, turns | Top spend drivers |",
          "| Reliability | Repeated errors, warnings, retries, missing tools | AIC waste from failures |",
          "| Prompt efficiency | Redundant instructions, overlong sections, avoidable iteration | Prompt reduction opportunities |",
        ],
        mark: [261],
        note: "The optimizer checks prompts for redundant instructions and avoidable iteration and proposes reductions.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agentic-token-optimizer.md?plain=1#L256-L261",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real skill evolution",
        file: ".github/workflows/evoskill-evolver.md",
        first: 3,
        lines: [
          'emoji: "🧬"',
          "name: EvoSkill Evolver",
          "description: Evolves repository agent skills from workflow failures using held-out validation and Pareto-style selection",
          "on:",
          "  schedule:",
          '    - cron: "tri-weekly"',
          "  workflow_dispatch:",
        ],
        mark: [5],
        note: "EvoSkill Evolver evolves repository agent skills from workflow failures on a schedule.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/evoskill-evolver.md?plain=1#L3-L9",
      }),
    ];
    // one Show evidence button beside each flow node, in stage px (the SVG sits at 60,300 at 1:1): activity rows, the dreaming core, mined patterns, designs
    const DRM_AT = [...ACT.map((_, i) => [24, 300 + RY(i) - 18]), [60 + CX - 18, 370], ...PAT.map(([x]) => [60 + x - 18, 762]), ...OUT.map((_, i) => [1802, 300 + OY(i) + 26])];
    drmEv.forEach((b, i) => Object.assign(b.style, { position: "absolute", left: `${DRM_AT[i][0]}px`, top: `${DRM_AT[i][1]}px`, zIndex: 5 }));
    return {
      group: "process",
      key: "dreaming",
      notes:
        "What: An illustrative diagram with synthetic activity and proposals. People and agents leave review threads, sessions, reopened issues, failed runs and token spend. At night a dreaming agent clusters what recurs, such as a nit made twelve times, and proposes a fix as a pull request: a linter, workflow, tighter prompt or sharper skill. Real examples follow.\nWhy: Repeated corrections waste human and model effort; durable fixes remove them, and people review each proposal.\nWhen: Use it once the same corrections keep reappearing in your history.",
      enter() {
        t0 = 0;
        cyc = -1;
        reset();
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
        STEPS.forEach(([at, ids, snd], k) => {
          if (u < at || done.has(k)) return;
          done.add(k);
          ids.forEach(id => (id === "drmCore" ? svg.classList.add("drm-hot") : $(id).classList.add("on")));
          if (snd) snd();
        });
      },
      el: h(
        "section",
        { class: "slide drm" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Mining human ↔ agent activity to design agentic workflows"), h("h2", {}, letters("Dreaming", "l-grad"))),
        svg,
        ...drmEv,
        h("div", { class: "drm-ex" }, "dreams we run ↓", h("b", {}, "Mine · Refine · Apply"), h("b", {}, "Explore · Reuse · Lint"), h("b", {}, "Scan · Fix · Learn")),
        h("div", { class: "ct-src" }, "illustrative · synthetic activity, patterns and designs")
      ),
    };
  },
});
