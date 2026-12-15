window.CracktroDeck.slide({
  id: "scan-fix-learn",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Scan → Fix → Learn: the .NET runtime team's CI health loop; a scanner files Known Build Errors, a fixer attempts fixes, a feedback agent tunes both prompts
    resetIndex();
    const VW = 1700,
      VH = 680;
    const ico = aw.icon;
    const agent = (id, x, y, w, label, evidence) => aw.agent({ id, x, y, w, label, evidence });
    const maint = (id, x, y, avatar, evidence) => aw.maintainer({ id, x, y, avatar, cls: "mra-dev", clip: "sflClip", evidence });
    const box = (id, x, y, icon, evidence) => aw.box({ id, x, y, icon, evidence });
    // synthetic outer-loop pipelines; one fails per cycle, and the fixer's outcome rotates with it
    const PIPES = ["stress · jit", "stress · gc", "pgo", "outer-loop", "arm64", "wasm"];
    const FAIL = [1, 3, 4],
      KIND = ["test hang", "assertion failure", "build break"];
    const ROW0 = 284,
      ROWH = 26;
    let pipes = [
      startGroup(svgElement("g", { class: "sfl-box", id: "sflPipes" })),
      svgElement("rect", { class: "sfl-card", x: "24", y: "220", width: "460", height: "232", rx: "12" }),
      svgElement("text", { class: "sfl-title", x: "40", y: "246" }, "OUTER-LOOP PIPELINES"),
    ];
    PIPES.forEach(
      (p, i) =>
        (pipes = [
          pipes,
          svgElement("g", { class: "sfl-row sfl-pipe", "data-y": String(ROW0 + i * ROWH) }, svgElement("text", { x: "40", y: String(ROW0 + i * ROWH) }, p), svgElement("circle", { cx: "462", cy: String(ROW0 + i * ROWH - 6), r: "7" })),
        ])
    );
    pipes = [pipes, svgElement("text", { class: "sfl-badge", id: "sflBadge", x: "40", y: "440" })];
    pipes = [
      pipes,
      [svgElement("g", { class: "sfl-scan", id: "sflBeam" }, svgElement("rect", { x: "24", y: "-28", width: "460", height: "28", fill: "url(#sflBeamG)" }), svgElement("line", { x1: "24", y1: "0", x2: "484", y2: "0" })), endGroup],
    ];
    const RUB = [
      ["ok", "✓ signature is specific"],
      ["ok", "✓ known-error data is valid"],
      ["ok", "✓ fixed, never muted"],
      ["ko", "✗ owner pinged wrongly"],
      ["ed", "+ prompt edit proposed"],
    ];
    let rubric = [
      startGroup(svgElement("g", { class: "sfl-box", id: "sflRubric" })),
      svgElement("rect", { class: "sfl-card", x: "1316", y: "270", width: "364", height: "190", rx: "12" }),
      svgElement("text", { class: "sfl-title", x: "1332", y: "296" }, "KPI TRACKER · RUBRIC"),
    ];
    RUB.forEach(([c, t], i) => (rubric = [rubric, svgElement("g", { class: "sfl-row sfl-rub" }, svgElement("text", { class: String(c), x: "1332", y: String(330 + i * 27) }, t))]));
    rubric = [rubric, endGroup];
    const scanPipes = (f, c) => {
      const s = $("sflBeam"),
        y = 262 + Math.min(1, f / 0.75) * 166;
      s.setAttribute("transform", `translate(0,${y})`);
      s.style.opacity = f < 0.85 ? 1 : Math.max(0, 1 - (f - 0.85) / 0.15);
      svg.querySelectorAll(".sfl-pipe").forEach(r => r.classList.toggle("seen", +r.dataset.y <= y));
      if (ROW0 + FAIL[c % 3] * ROWH <= y && !$("sflBadge").classList.contains("on")) {
        $("sflBadge").classList.add("on");
        sfx.pop(5);
      }
    };
    const readRubric = f => svg.querySelectorAll(".sfl-rub").forEach((r, i) => r.classList.toggle("seen", f >= (i + 0.5) / (RUB.length + 0.5)));
    // [edge id, path, color, label, lx, ly, anchor, extra label class]
    const EDGES = [
      ["sflE0", "M110 174 V212", "p", ["scans failing runs"], 132, 200, "start"],
      ["sflE1", "M492 340 H596", "p", ["files Known", "Build Error"], 640, 404, "middle"],
      ["sflE2", "M640 304 V140 H818", "p", ["picks up", "open errors"], 662, 222, "start"],
      ["sflO0", "M860 174 V274 H760 V320", "p", ["small and build-validated:", "draft fix PR"], 880, 222, "start", "sfl-ol"],
      ["sflO1", "M860 174 V274 H900 V320", "p", ["plausible, unverified:", "help-wanted PR"], 880, 222, "start", "sfl-ol"],
      ["sflO2", "M860 174 V274 H1040 V320", "p", ["no code change possible:", "root-cause comment"], 880, 222, "start", "sfl-ol"],
      ["sflR0", "M760 394 V470 H860 V542", "b", ["maintainer", "reviews"], 840, 500, "end", "sfl-ol"],
      ["sflR1", "M900 394 V470 H860 V542", "b", ["maintainer", "reviews"], 840, 500, "end", "sfl-ol"],
      ["sflR2", "M1040 394 V470 H860 V542", "b", ["maintainer", "reviews"], 840, 500, "end", "sfl-ol"],
      ["sflE3", "M1072 580 H1190 V140 H1214", "b", ["reactions & reviews"], 1140, 622, "middle"],
      ["sflE4", "M1252 174 V292", "p", ["scores both", "against rubrics"], 1274, 222, "start"],
      ["sflE5", "M1252 366 V542", "p", ["proposes", "prompt edits"], 1274, 494, "start"],
      ["sflE6", "M1464 580 H1640 V655 H10 V140 H72", "b day", ["sharper prompts · the loop runs again"], 700, 642, "middle"],
    ];
    // the token's journey: [edge, node lit on arrival, duration]; SCAN and RUBRIC are in-place steps, {o} is this cycle's outcome
    const SEQ = [
      ["sflE0", "sflPipes"],
      ["SCAN", "sflPipes", 2600],
      ["sflE1", "sflKbe"],
      ["sflE2", "sflFixer"],
      ["sflO{o}", "sflOut{o}"],
      ["sflR{o}", "sflDev"],
      ["sflE3", "sflFeed"],
      ["sflE4", "sflKpi"],
      ["RUBRIC", "sflRubric", 2400],
      ["sflE5", "sflDev2"],
      ["sflE6", "sflScan", 1800],
    ];
    const LANE = { sflScan: 0, sflPipes: 0, sflKbe: 1, sflFixer: 1, sflOut0: 1, sflOut1: 1, sflOut2: 1, sflDev: 1, sflFeed: 2, sflKpi: 2, sflRubric: 2, sflDev2: 2 };
    let g = svgElement(
      "defs",
      {},
      ...deckChildren(
        aw.avatarClip("sflClip"),
        "\n      ",
        aw.arrow("sflP", "#ab7df8"),
        "\n      ",
        svgElement(
          "linearGradient",
          { id: "sflBeamG", x1: "0", y1: "0", x2: "0", y2: "1" },
          svgElement("stop", { offset: "0", "stop-color": "#ab7df8", "stop-opacity": "0" }),
          svgElement("stop", { offset: "1", "stop-color": "#ab7df8", "stop-opacity": ".35" })
        ),
        "\n      ",
        aw.arrow("sflB", "#4493f8")
      )
    );
    g = [
      g,
      aw.lanes(
        [
          [0, 520, "SCAN · EVERY 12H"],
          [520, 1160, "FIX · WEEKDAYS"],
          [1160, VW, "LEARN · BI-WEEKLY"],
        ],
        { id: "sflLane", width: VW, height: VH }
      ),
    ];
    g = [g, aw.edges(EDGES, { prefix: "sfl" })];
    g = [
      g,
      agent("sflScan", 110, 140, 230, "CI Scanner", {
        kind: "markdown",
        title: "Real CI failure investigator",
        file: "docs/src/content/docs/gallery/ci-failure-investigation.md",
        first: 1,
        lines: [
          "---",
          "title: Automated CI failure investigation",
          "description: Use CI Doctor as a gh-aw example that diagnoses failed GitHub Actions runs and opens actionable reports automatically.",
          "---",
          "",
          "CI failure investigation with GitHub Agentic Workflows means starting an agent after a failed GitHub Actions workflow so it can inspect failed jobs and logs, correlate the failure with repository changes, and report the likely root cause with suggested next steps. The AI-generated diagnosis may be incorrect; verify it against the logs and relevant code before acting on suggested fixes.",
        ],
        mark: [3, 6],
        note: "gh-aw's CI Doctor sample plays the scanner's part: it reads failed Actions runs and reports the likely root cause.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/gallery/ci-failure-investigation.md?plain=1#L1-L6",
      }),
    ];
    g = [
      g,
      [
        pipes,
        box("sflKbe", 640, 340, "issue", {
          kind: "markdown",
          title: "Real known-incident key",
          file: ".github/aw/workflow-patterns.md",
          first: 51,
          lines: [
            "Incident duplicate-suppression pattern:",
            "",
            "- derive a stable incident key from the monitored workflow and failure signal (for example `<workflow-name>#<head-sha>#<failed-job-name>`)",
            "- search open issues by title-prefix/label/key before creating a new issue",
            "- create via `safe-outputs.create-issue` only when no matching open incident exists",
          ],
          mark: [53, 55],
          note: "gh-aw's incident pattern keys each failure signature and files an issue only when no matching one is open, like a Known Build Error.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/workflow-patterns.md?plain=1#L51-L55",
        }),
      ],
    ];
    g = [
      g,
      agent("sflFixer", 860, 140, 200, "CI Fixer", {
        kind: "yaml",
        title: "Real hourly CI fixer",
        file: ".github/workflows/avenger.md",
        first: 1,
        lines: [
          "---",
          "private: true",
          'emoji: "🦸"',
          "name: Avenger",
          "description: Hourly CI fixer — merges origin/main, applies targeted CI fixes, and creates a PR for fixable issues. Skips if CI is passing.",
          "on:",
          "  schedule:",
          '    - cron: "23 * * * *"  # Every hour at minute 23 (offset to avoid thundering herd)',
          "  workflow_dispatch:",
        ],
        mark: [4, 5],
        note: "Avenger is gh-aw's own CI fixer: when CI fails on main it applies a targeted fix and opens a pull request.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/avenger.md?plain=1#L1-L9",
      }),
    ];
    g = [
      g,
      box("sflOut0", 760, 360, "pr", {
        kind: "yaml",
        title: "Real draft fix PR",
        file: ".github/workflows/avenger.md",
        first: 166,
        lines: [
          "safe-outputs:",
          "  create-pull-request:",
          "    draft: true",
          '    title-prefix: "[avenger] "',
          "    labels: [automated, ci-fix]",
          '    fallback-labels: ["backlog:engineering-quality", automated, ci-fix]',
          "    protected-files: fallback-to-issue",
        ],
        mark: [167, 168],
        note: "Avenger's fixes arrive only as draft pull requests labelled ci-fix for a maintainer to review.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/avenger.md?plain=1#L166-L172",
      }),
    ];
    g = [
      g,
      box("sflOut1", 900, 360, "pr", {
        kind: "markdown",
        title: "Real unverified-fix rule",
        file: ".github/aw/maintainer.md",
        first: 167,
        lines: [
          "6. create a draft pull request that explains the problem, rationale, trade-offs, related issue, and test status",
          "",
          "Do not create a pull request when the change causes validation failures. If an unrelated infrastructure failure prevents validation, document the exact limitation rather than claiming success. For performance work, include measurements or clearly state why measurement was not practical.",
        ],
        mark: [169],
        note: "When validation cannot run, the pull request must state the exact limitation instead of claiming success.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L167-L169",
      }),
    ];
    g = [
      g,
      box("sflOut2", 1040, 360, "comment", {
        kind: "markdown",
        title: "Real diagnosis comment",
        file: "docs/src/content/docs/gallery/ci-failure-investigation.md",
        first: 26,
        lines: [
          "## Workflow source",
          "",
          "<!-- agentics-workflow: ci-doctor.md -->",
          "",
          "The agent has read-only access to Actions and repository content. Issue creation and comments are safe outputs, so gh-aw validates them before publishing.",
        ],
        mark: [30],
        note: "The CI Doctor sample posts its diagnosis through issue and comment safe outputs that gh-aw validates first.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/gallery/ci-failure-investigation.md?plain=1#L26-L30",
      }),
    ];
    g = [g, svgElement("text", { class: "sfl-rule", x: "1150", y: "520", "text-anchor": "end" }, "✕ never disables a test")];
    g = [
      g,
      maint("sflDev", 860, 580, "mona", {
        kind: "markdown",
        title: "Real human review rule",
        file: ".github/aw/responsible-ai.md",
        first: 139,
        lines: [
          "Verify that claims of authorization and review are enforced, not merely",
          "present in a prompt or comment. A draft PR supports human review but is not",
          "proof that review occurred. Do not auto-merge fixes, rewrite historical",
          "evidence, or silently resolve a policy disagreement.",
        ],
        mark: [140, 141],
        note: "A draft pull request asks for human review; agents must not auto-merge their own fixes.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/responsible-ai.md?plain=1#L139-L142",
      }),
    ];
    g = [
      g,
      agent("sflFeed", 1252, 140, 210, "Feedback", {
        kind: "markdown",
        title: "Real prompt-healing agent",
        file: ".github/workflows/daily-doc-healer.md",
        first: 97,
        lines: [
          "# Daily Documentation Healer",
          "",
          "You are a self-healing documentation agent that acts as a companion to the Daily Documentation Updater (DDUw). Your mission is to detect documentation issues that DDUw missed, fix them, and improve DDUw's rules so the same gaps don't recur.",
          "",
          "## Your Mission",
          "",
          "1. **Detect documentation gaps** by finding recently closed documentation issues (within the last 7 days) that DDUw did not address.",
          "2. **Cross-reference** those issues against recent code changes to confirm they represent real gaps.",
          "3. **Fix confirmed gaps** by proposing documentation updates via a pull request.",
          "4. **Improve DDUw** by identifying root causes and suggesting rule improvements to `.github/workflows/daily-doc-updater.md`.",
        ],
        mark: [99, 106],
        note: "Daily Documentation Healer finds what another agent missed and suggests rule edits to that agent's prompt.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-doc-healer.md?plain=1#L97-L106",
      }),
    ];
    g = [
      g,
      box("sflKpi", 1252, 330, "issue", {
        kind: "yaml",
        title: "Real improvement issues",
        file: ".github/workflows/agent-performance-analyzer.md",
        first: 35,
        lines: ["safe-outputs:", "  create-issue:", "    expires: 2d", "    max: 5", "    group: true", "    labels: [cookie]", "    planning-status: Backlog", "    allowed-statuses: [Backlog]"],
        mark: [36],
        note: "Agent Performance Analyzer files grouped improvement issues for agents that underperform.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-performance-analyzer.md?plain=1#L35-L42",
      }),
    ];
    g = [
      g,
      [
        rubric,
        maint("sflDev2", 1252, 580, "mona", {
          kind: "markdown",
          title: "Real maintainer tuning",
          file: ".github/aw/maintainer.md",
          first: 205,
          lines: [
            "- useful comments versus ignored or corrected comments",
            "- pull request acceptance, closure, and rework rates",
            "- validation failures and time to repair owned pull requests",
            "- open workflow-owned pull request pressure",
            "- maintainer actions requested and time outstanding",
            "- token use, runtime, and output volume by task family",
            "",
            "Tune deterministic weights, eligibility checks, cadence, and caps before expanding the prompt. Remove task families that consistently create low-value output. Add repository-specific tasks only when they have a measurable outcome and a clear human review path.",
          ],
          mark: [205, 212],
          note: "Maintainers read which outputs were ignored or reworked and tune the workflow before expanding its prompt.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L205-L212",
        }),
      ],
    ];
    g = [g, svgElement("g", { class: "rpa-day" }, ...deckChildren(ico("calendar", 30, 92, 26, "#ab7df8"), svgElement("text", { id: "sflCycle", x: "52", y: "101" }, "CYCLE 1")))];
    g = [g, svgElement("circle", { class: "fm-dot mra-dot", r: "8" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg sfl-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id);
    const flow = aw.process({
      svg,
      seq: SEQ,
      step: 1050,
      hold: 900,
      first: "sflScan",
      lane: LANE,
      lanePrefix: "sflLane",
      clear: ["on", "hot", "seen"],
      // {o} picks this cycle's outcome
      resolve: (id, c) => id.replace("{o}", c % 3),
      pop: k => sfx.pop(k),
      onCycle(c) {
        const o = c % 3;
        $("sflCycle").textContent = `CYCLE ${c + 1}`;
        svg.querySelectorAll(".sfl-pipe").forEach((r, i) => r.classList.toggle("bad", i === FAIL[o]));
        $("sflBadge").textContent = `✕ ${PIPES[FAIL[o]]}: ${KIND[o]}`;
        $("sflBeam").style.opacity = 0;
      },
      stages: { SCAN: (f, k, c) => scanPipes(f, c), RUBRIC: f => readRubric(f) },
    });
    // measured: the public .NET runtime repo's three CI workflows, 5 May to 14 Nov 2026 (scanner issues per month; Nov is partial)
    const KBE_MONTHS = [
      ["May", 65],
      ["Jun", 56],
      ["Jul", 36],
      ["Aug", 54],
      ["Sep", 71],
      ["Oct", 4],
      ["Nov", 19],
    ];
    const KPIS = [
      ["305", "issues filed", "270 closed"],
      ["22", "fixer PRs", "5 merged"],
      ["12", "prompt edits", "merged"],
      ["882", "workflow runs", "3 workflows"],
    ];
    // stage px = 150 + x * 0.953, 300 + y * 0.953 (svg box 1620x648 for viewBox 1700x680)
    const at = (b, left, top) => (Object.assign(b.style, { position: "absolute", left: `${left}px`, top: `${top}px`, zIndex: 5 }), b);
    const pipesEv = at(
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real CI status check",
        file: ".github/workflows/avenger.md",
        first: 64,
        lines: [
          "      - name: Check last CI workflow run status on main branch",
          "        id: ci_check",
          "        env:",
          "          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}",
          "          EVENT_NAME: ${{ github.event_name }}",
          "        run: |",
          "          LAST_RUN=$(gh run list --workflow=ci.yml --branch=main --limit 50 --json conclusion,status,databaseId \\",
          '            | jq -r \'[.[] | select(.status == "completed" and (.conclusion == "success" or .conclusion == "failure"))] | .[0]\')',
        ],
        mark: [64, 70],
        note: "Before the agent runs, a plain step reads the latest completed CI run on main to see whether it failed.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/avenger.md?plain=1#L64-L71",
      }),
      575,
      517
    );
    const rubricEv = at(
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real quality rubric",
        file: ".github/workflows/agent-performance-analyzer.md",
        first: 203,
        lines: [
          "### 1. Agent Output Quality Analysis",
          "",
          "**Analyze safe output quality:**",
          "- Review issues, PRs, and comments created by agents",
          "- Assess quality dimensions:",
          "  - **Clarity:** Are outputs clear and well-structured?",
          "  - **Accuracy:** Do outputs solve the intended problem?",
          "  - **Completeness:** Are all required elements present?",
          "  - **Relevance:** Are outputs on-topic and appropriate?",
          "  - **Actionability:** Can humans effectively act on the outputs?",
        ],
        mark: [207],
        note: "The analyzer scores every agent's issues, pull requests and comments against the same five quality dimensions.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-performance-analyzer.md?plain=1#L203-L212",
      }),
      1722,
      565
    );
    const measured = h(
      "div",
      { class: "sfm" },
      h("div", { class: "sfm-t" }, "MEASURED · .NET RUNTIME · 5 MAY – 14 NOV 2026 · 193 DAYS"),
      h("div", { class: "sfm-k" }, ...KPIS.map(([n, l, s]) => h("div", {}, h("b", {}, n), l, h("br"), h("em", {}, s)))),
      h("div", { class: "sfm-m" }, ...KBE_MONTHS.map(([m, n]) => h("div", {}, h("i", { style: `height:${Math.max(2, Math.round((n / 71) * 24))}px` }), m))),
      h("div", { class: "sfm-c" }, "totals over the window · bars: issues/month · snapshot 14 Nov · flow illustrative")
    );
    return {
      group: "process",
      under: "dreaming",
      notes:
        "What: A simplified rendering of the public .NET runtime repository's three CI-health workflows; pipelines, failures and rubric results in the loop are synthetic. Every twelve hours a scanner files Known Build Error issues with exact error signatures, never touching code. On weekdays a fixer attempts real fixes as draft or help-wanted pull requests and never mutes tests. Every two weeks a feedback workflow scores both against rubrics and proposes prompt edits that humans apply. Measured, 5 May to 14 November 2026: 305 scan issues, 270 closed; 22 fix pull requests, 5 merged; 12 merged prompt-edit pull requests; 882 runs.\nWhy: Separating detection, fixing and learning keeps each agent narrow and lets maintainer reactions improve the prompts.\nWhen: Use it for flaky or failing CI in a large repository.",
      enter: flow.reset,
      tick: flow.tick,
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Continuous CI health · as built by the .NET runtime team"), h("h2", {}, letters("Scan · Fix · "), letters("Learn", "l-grad"))),
        svg,
        pipesEv,
        rubricEv,
        measured
      ),
    };
  },
});
