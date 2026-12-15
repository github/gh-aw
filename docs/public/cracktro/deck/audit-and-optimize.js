window.CracktroDeck.slide({
  id: "audit-and-optimize",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, slideEngines, startGroup, svgElement }) => {
    // Audit & Optimize: a health agent flags a failed run, which is audited through the agentic-workflows skill; the unified session is analyzed, the workflow is tuned and the next run is cheaper
    const AG = slideEngines[20];
    resetIndex();
    const VW = 1700,
      VH = 680;
    const ico = aw.icon;
    const agent = (id, x, y, w, label, evidence) => aw.agent({ id, x, y, w, label, engine: label === "Copilot" ? "copilot" : AG, evidence });
    const dev = (id, x, y, evidence) => aw.developer({ id, x, y, avatar: "ducky", cls: "mra-dev", clip: "aoClip", evidence });
    const box = (id, x, y, icon, evidence) => aw.box({ id, x, y, icon, evidence });
    // synthetic run metrics: [label, before, after, format]
    const MET = [
      ["turns", 41, 17, v => `${Math.round(v)}`],
      ["tokens", 412, 138, v => `${Math.round(v)}k`],
      ["tool calls", 96, 22, v => `${Math.round(v)}`],
      ["denied", 3, 0, v => `${Math.round(v)}`],
    ];
    // what the scheduled health agent sees across the repository's workflows: [name, score, ok]
    const HEALTH = [
      ["daily-report", 97, 1],
      ["pr-review", 94, 1],
      ["issue-triage", 58, 0],
      ["docs-sync", 91, 1],
    ];
    let run = [
      startGroup(svgElement("g", { class: "sfl-box ao-run", id: "aoRun" })),
      svgElement("rect", { class: "sfl-card", x: "24", y: "90", width: "332", height: "298", rx: "12" }),
      svgElement("text", { class: "sfl-title", x: "40", y: "116" }, "HEALTH · ", HEALTH.length, " WORKFLOWS"),
    ];
    HEALTH.forEach(([n, sc, ok], i) => {
      const y = 146 + i * 26;
      run = [
        run,
        svgElement(
          "g",
          { class: "ao-hrow" + String(ok ? "" : " ao-pick"), ...(ok ? {} : { id: "aoPick" }) },
          svgElement("rect", { x: "32", y: String(y - 19), width: "316", height: "26", rx: "5" }),
          svgElement("text", { class: "ao-k", x: "40", y: String(y) }, n),
          svgElement("text", { class: "ao-sc " + String(ok ? "ok" : "ko"), x: "338", y: String(y) }, ok ? "✓" : "✕", " ", sc)
        ),
      ];
    });
    run = [
      run,
      [svgElement("line", { class: "ao-axis", x1: "40", y1: String(146 + HEALTH.length * 26 - 10), x2: "338", y2: String(146 + HEALTH.length * 26 - 10) }), svgElement("text", { class: "ao-stat", id: "aoStat", x: "40", y: "262" })],
    ];
    MET.forEach(([k], i) => (run = [run, [svgElement("text", { class: "ao-k", x: "40", y: String(292 + i * 26) }, k), svgElement("text", { class: "ao-v", id: "aoV" + String(i), x: "338", y: String(292 + i * 26) })]]));
    run = [run, [endGroup, svgElement("text", { class: "ao-delta", id: "aoDelta", x: "40", y: "418" }, "−66% tokens · −59% turns")]];
    // what the audit downloads, typed into the terminal
    const TERM = [
      ["cmd", "$ gh aw audit 1842"],
      ["dl", "↓ agent logs · firewall log"],
      ["dl", "↓ token usage · tool calls"],
      ["dl", "↓ aw_session.jsonl (unified)"],
      ["ok", "✓ 214 events · 41 turns"],
      ["ko", "✕ conclusion: failure"],
    ];
    let term = [
      startGroup(svgElement("g", { class: "sfl-box", id: "aoTerm" })),
      svgElement("rect", { class: "sfl-card", x: "398", y: "90", width: "404", height: "300", rx: "12" }),
      svgElement("text", { class: "sfl-title", x: "414", y: "116" }, "AUDIT · RUN 1842"),
    ];
    TERM.forEach(([c, t], i) => (term = [term, svgElement("g", { class: "sfl-row ao-term" }, svgElement("text", { class: String(c), x: "414", y: String(158 + i * 36) }, t))]));
    term = [term, endGroup];
    // the unified session: one bar per turn (height = tokens); r repeated search, x firewall denial, f oversized read, t tool, m model
    const REP = [8, 11, 14, 17, 20, 23, 26, 29, 33],
      DEN = [12, 27, 35],
      BIG = [31, 36, 38],
      NB = 41,
      BX = 858,
      BW = 380 / NB,
      BASE = 256;
    const KIND = [...Array(NB)].map((_, i) => (REP.includes(i) ? "r" : DEN.includes(i) ? "x" : BIG.includes(i) ? "f" : i % 2 ? "t" : "m"));
    const HT = KIND.map((k, i) => (k === "f" ? 100 : k === "x" ? 22 : k === "r" ? 34 : 14 + ((i * 37) % 23) + (i >= 30 ? 36 : 0)));
    const FIND = [
      ["ed", "r", n => `⚠ ${n}× identical issue search`],
      ["ko", "x", n => `✕ ${n} fetches denied by firewall`],
      ["ed", "f", n => `⚠ ${n} files > 20 KB read whole`],
      ["ed", "late", () => "⚠ 61% of tokens after turn 30"],
    ];
    let sess = [
      startGroup(svgElement("g", { class: "sfl-box", id: "aoSess" })),
      svgElement("rect", { class: "sfl-card", x: "838", y: "90", width: "420", height: "380", rx: "12" }),
      svgElement("text", { class: "sfl-title", x: "854", y: "116" }, "UNIFIED SESSION · aw_session.jsonl"),
    ];
    sess = [sess, svgElement("rect", { class: "rpa-dup", id: "aoLate", x: String(BX + 30 * BW - 3), y: "132", width: String(11 * BW + 4), height: String(BASE - 128), rx: "6" })];
    KIND.forEach((k, i) => (sess = [sess, svgElement("rect", { class: "ao-bar " + String(k), x: String((BX + i * BW).toFixed(1)), y: String(BASE - HT[i]), width: String((BW - 3).toFixed(1)), height: String(HT[i]), rx: "2" })]));
    sess = [sess, svgElement("line", { class: "ao-axis", x1: String(BX - 4), y1: String(BASE + 2), x2: String(BX + 384), y2: String(BASE + 2) })];
    [
      ["#8957e5", "model"],
      ["#1f6feb", "tool"],
      ["#db6d28", "denied"],
      ["#d29922", "waste"],
    ].forEach(([c, t], i) => (sess = [sess, svgElement("text", { class: "ao-leg", x: String(BX + i * 98), y: String(BASE + 28), fill: String(c) }, "■ ", svgElement("tspan", { fill: "#9198a1" }, t))]));
    FIND.forEach(([c], i) => (sess = [sess, svgElement("g", { class: "sfl-row ao-find" }, svgElement("text", { class: String(c), id: "aoF" + String(i), x: "854", y: String(330 + i * 34) }))]));
    sess = [
      sess,
      [
        svgElement(
          "g",
          { class: "sfl-scan", id: "aoBeam" },
          svgElement("rect", { x: "-28", y: "128", width: "28", height: String(BASE - 124), fill: "url(#aoBeamG)" }),
          svgElement("line", { x1: "0", y1: "128", x2: "0", y2: String(BASE + 4) })
        ),
        endGroup,
      ],
    ];
    // the fix, as a diff of the workflow markdown
    const DIFF = [
      ["ctx", "  tools:"],
      ["ctx", "    github: { toolsets: [issues] }"],
      ["add", "+   web-fetch:"],
      ["add", "+ network:"],
      ["add", "+   allowed: [docs.contoso.com]"],
      ["add", "+ cache-memory: true"],
      ["ctx", "  ---"],
      ["add", "+ Search once, then reuse the results."],
      ["ok", "✓ gh aw compile · lock refreshed"],
    ];
    let diff = [
      startGroup(svgElement("g", { class: "sfl-box ao-diff", id: "aoDiff" })),
      svgElement("rect", { class: "sfl-card", x: "1288", y: "90", width: "404", height: "330", rx: "12" }),
      svgElement("text", { class: "sfl-title", x: "1304", y: "116" }, "issue-triage.md"),
    ];
    DIFF.forEach(
      ([c, t], i) =>
        (diff = [
          diff,
          svgElement(
            "g",
            { class: "sfl-row ao-dl " + String(c) },
            svgElement("rect", { x: "1296", y: String(134 + i * 30), width: "388", height: "28", rx: "4", fill: "none" }),
            svgElement("text", { x: "1304", y: String(154 + i * 30) }, t)
          ),
        ])
    );
    diff = [diff, endGroup];
    // [edge id, path, color, label, lx, ly, anchor]
    const EDGES = [
      ["aoE0", "M90 400 V542", "p", ["on schedule · gh aw health", "picks issue-triage"], 112, 446, "start"],
      ["aoE1", "M292 580 H410", "p", ["/agentic-workflows", "debug run 1842"], 340, 522, "middle"],
      ["aoE2", "M450 544 V396", "p", ["audit"], 472, 478, "start"],
      ["aoE3", "M804 240 H834", "p"],
      ["aoE4", "M1260 240 H1284", "p"],
      ["aoE5", "M1330 424 V542", "p", ["opens PR"], 1352, 490, "start"],
      ["aoE7", "M1368 580 H1402", "b", ["✓ approves"], 1500, 534, "middle"],
      ["aoE6", "M1440 616 V652 H8 V200 H20", "b day", ["merged · health keeps watching the next runs"], 760, 640, "middle"],
    ];
    // the token's journey: [edge, node lit on arrival, duration]; TYPE, SCAN, DIFF and RERUN are in-place steps
    const SEQ = [
      ["aoE0", "aoHealth"],
      ["aoE1", "aoCop"],
      ["aoE2", "aoTerm"],
      ["TYPE", "aoTerm", 2200],
      ["aoE3", "aoSess", 700],
      ["SCAN", "aoSess", 3400],
      ["aoE4", "aoDiff", 700],
      ["DIFF", "aoDiff", 2600],
      ["aoE5", "aoPR"],
      ["aoE7", "aoDev", 900],
      ["aoE6", "aoRun", 1800],
      ["RERUN", "aoRun", 2200],
    ];
    const LANE = { aoRun: 0, aoHealth: 0, aoCop: 1, aoTerm: 1, aoSess: 2, aoDiff: 3, aoPR: 3, aoDev: 3 };
    let g = svgElement(
      "defs",
      {},
      ...deckChildren(
        aw.avatarClip("aoClip"),
        "\n      ",
        aw.arrow("aoP", "#ab7df8"),
        "\n      ",
        svgElement(
          "linearGradient",
          { id: "aoBeamG", x1: "0", y1: "0", x2: "1", y2: "0" },
          svgElement("stop", { offset: "0", "stop-color": "#ab7df8", "stop-opacity": "0" }),
          svgElement("stop", { offset: "1", "stop-color": "#ab7df8", "stop-opacity": ".35" })
        ),
        "\n      ",
        aw.arrow("aoB", "#4493f8")
      )
    );
    g = [
      g,
      aw.lanes(
        [
          [0, 380, "HEALTH"],
          [380, 820, "AUDIT"],
          [820, 1270, "AGENT · ANALYZE"],
          [1270, VW, "AGENT · OPTIMIZE · FIX"],
        ],
        { id: "aoLane", width: VW, height: VH }
      ),
    ];
    g = [g, aw.edges(EDGES, { prefix: "ao" })];
    g = [g, [[[run, term], sess], diff]];
    const badge = (x, y) => svgElement("g", { class: "ao-badge" }, ...deckChildren(aw.badge({ x, y, r: 17, engine: AG, size: 20 })));
    g = [g, [badge(1232, 444), badge(1666, 394)]];

    g = [
      g,
      [
        [
          [
            agent("aoHealth", 90, 580, 170, "health", {
              kind: "yaml",
              title: "Real workflow health manager",
              file: ".github/workflows/workflow-health-manager.md",
              first: 2,
              lines: [
                'emoji: "🏥"',
                "description: Meta-orchestrator for monitoring and managing health of all agentic workflows in the repository",
                "on: daily",
                "permissions:",
                "  contents: read",
                "  issues: read",
                "  pull-requests: read",
                "  actions: read",
                "engine:",
                "  id: copilot",
              ],
              mark: [3, 4],
              note: "gh-aw's own health manager runs on a daily schedule, with read-only permissions, to monitor every agentic workflow in the repository.",
              href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/workflow-health-manager.md?plain=1#L2-L11",
            }),
            agent("aoCop", 450, 580, 290, "agentic-workflows", {
              kind: "markdown",
              title: "Real audit-first optimizer route",
              file: ".github/aw/optimize-agentic-workflow.md",
              first: 40,
              lines: [
                "## Fast Path: Run URL Provided",
                "",
                "If the user gives a GitHub Actions run URL:",
                "",
                "1. Extract the run ID",
                "2. Run `gh aw audit <run-id> --json`",
                "3. Inspect `agent_usage.aic`, `agent_usage.input_tokens`, `agent_usage.output_tokens`, `agent_usage.cache_read_tokens`",
                "4. Identify the most expensive phases before asking additional questions",
              ],
              mark: [45, 47],
              note: "The agentic-workflows optimizer route starts from a run: it audits the run first and reads its token usage before suggesting anything.",
              href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/optimize-agentic-workflow.md?plain=1#L40-L47",
            }),
          ],
          box("aoPR", 1330, 580, "pr", {
            kind: "issue",
            title: "A real audit-and-optimize agent",
            file: "Issue #42631 · [q] feat(uk-ai-resilience): create up to 2 issues for high-priority findings",
            outcome: "Fixed by Copilot · PR #42636 merged",
            first: 7,
            lines: [
              "- **Added `safe-outputs.create-issue`** config:",
              "  - `max: 2` — caps issue creation at 2 per run",
              '  - `labels: ["security", "high-priority", "ai-generated"]` — appropriate labels for surfaced findings',
              '  - `title-prefix: "[uk-ai-resilience] "` — namespaces issues to this workflow',
              "- **Added `issues` toolset** — enables the agent to check for duplicate open issues before creating new ones",
              "- **Added Phase 6 — Create Issues for High-Priority Items** — instructs the agent to:",
              "  - Select the top 2 Tier B/C/D findings by priority (Tier C/D first, then `critical`/`high` remediation priority)",
              "  - Deduplicate against existing open issues before creating",
            ],
            mark: [7],
            note: "Q opened this issue; Copilot fixed it in a merged pull request (#42636).",
            href: "https://github.com/github/gh-aw/issues/42631",
            source: {
              kind: "yaml",
              file: ".github/workflows/q.md",
              first: 65,
              lines: [
                "When invoked with the `/q` command in an issue, pull request, or discussion comment, analyze the current GitHub context and improve the target agentic workflows by:",
                "",
                "1. **Investigating workflow performance** using live logs and audits",
                "2. **Identifying missing tools** and permission issues",
                "3. **Detecting inefficiencies** through excessive repetitive MCP calls",
                "4. **Extracting common patterns** and generating reusable workflow steps",
                "5. **Creating a pull request** with optimized workflow configurations",
              ],
              mark: [67, 69, 71],
              note: "Q audits live logs and runs, flags excessive repetitive MCP calls and opens a pull request with the optimized workflow.",
              href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/q.md?plain=1#L65-L71",
            },
          }),
        ],
        dev("aoDev", 1440, 580, {
          kind: "markdown",
          title: "Real human review before merge",
          file: "docs/src/content/docs/introduction/how-they-work.mdx",
          first: 63,
          lines: [
            "Supported agent jobs run with minimal permissions and no write access by default. Configured safe outputs are processed in separate jobs before changes are applied, and critical actions can require human approval. Custom jobs and explicitly relaxed controls form separate trust boundaries. For details and exceptions, see the [GitHub Agentic Workflows security architecture](/gh-aw/introduction/architecture/).",
            "",
            "## Best Practices",
            "",
            "Start simple and iterate with clear, specific instructions. Test workflows using `gh aw compile --watch` and `gh aw run`, monitor costs with `gh aw logs`, and review AI-generated content before merging. Use [`safe outputs`](/gh-aw/reference/safe-outputs/) (pre-approved GitHub operations) for controlled creation of issues, comments, and PRs.",
          ],
          mark: [63, 67],
          note: "The agent cannot write directly: its pull request is a proposal that a person reviews before merging.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/introduction/how-they-work.mdx?plain=1#L63-L67",
        }),
      ],
    ];
    g = [g, svgElement("g", { class: "ao-badge" }, ...deckChildren(svgElement("circle", { cx: "62", cy: "548", r: "17", fill: "#0d1117", stroke: "#ab7df8", "stroke-width": "2" }), ico("calendar", 62, 548, 18, "#ab7df8")))];
    g = [g, svgElement("circle", { class: "fm-dot mra-dot", r: "8" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg ao-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      bars = [...svg.querySelectorAll(".ao-bar")],
      finds = [...svg.querySelectorAll(".ao-find")];
    // Show evidence for the illustrative cards: each button sits at the top right of its card (SVG units scaled to the .ao-svg box)
    const cardEv = (b, right, y = 96) => {
      Object.assign(b.style, { position: "absolute", left: `${150 + ((right - 10) * 1620) / VW}px`, top: `${300 + (y * 648) / VH}px`, transform: "translateX(-100%)", zIndex: 5 });
      return b;
    };
    const cardEvs = [
      cardEv(
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Real health tiers",
          file: ".github/workflows/workflow-health-manager.md",
          first: 129,
          lines: [
            "- For workflows included in execution-rate scoring (using activated runs only for command- and",
            "  mention-triggered workflows), assign tiers from the same execution metrics for every dashboard:",
            "  - Inactive: executed = 0",
            "  - Low-sample: executed = 1",
            "  - Healthy: executed >= 2 and success rate >= 80%",
            "  - Warning: executed >= 2 and success rate >= 60% but < 80%",
            "  - Critical: executed >= 2 and success rate < 60%",
          ],
          mark: [133, 135],
          note: "The health manager scores each workflow by its run success rate, so a workflow below 60% is flagged critical.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/workflow-health-manager.md?plain=1#L129-L135",
        }),
        356
      ),
      cardEv(
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Real gh aw audit",
          file: "docs/src/content/docs/reference/audit.md",
          first: 8,
          lines: [
            "The `gh aw audit` commands download workflow run artifacts and logs, analyze MCP tool usage and network behavior, and produce structured reports suited for security reviews, debugging, and feeding to AI agents.",
            "",
            "## `gh aw audit <run-id-or-url> [<run-id-or-url>...]`",
            "",
            "Audit one or more workflow runs. When a single run is provided, a detailed Markdown report is generated. When two or more runs are provided, the first is used as the base (reference) run and the remaining runs are compared against it, producing a diff report. Add `--group` to aggregate findings instead of diffing runs.",
          ],
          mark: [8],
          note: "gh aw audit downloads a run's artifacts and logs and analyzes its tool usage and network behavior for an agent to read.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/audit.md?plain=1#L8-L12",
        }),
        802
      ),
      cardEv(
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Real cost-driver checks",
          file: ".github/aw/optimize-agentic-workflow.md",
          first: 55,
          lines: [
            "Priority checks:",
            "1. Which tool calls dominated token usage? (`token-usage.jsonl`)",
            "2. Is the prompt front-loading large payloads that could be fetched on demand?",
            "3. Are there large file reads (> 20 KB) via `get_file_contents` that could be replaced with `grep`/`glob`/`view_range`? These are the most common cause of late-session token spikes.",
            "4. Are there repetitive extraction steps that sub-agents could handle cheaply?",
            "5. Does the frontier model handle tasks that a small model could do?",
          ],
          mark: [56, 58],
          note: "The optimizer looks for the tool calls that dominate token usage and for whole-file reads over 20 KB, the usual cause of late-session spikes.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/optimize-agentic-workflow.md?plain=1#L55-L60",
        }),
        1258,
        310
      ),
      cardEv(
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Real edit-and-recompile steps",
          file: ".github/aw/optimize-agentic-workflow.md",
          first: 114,
          lines: [
            "## Editing Workflow",
            "",
            "1. Edit `.github/workflows/<workflow-name>.md`",
            "2. Recompile: `gh aw compile <workflow-name>`",
            "3. Commit both the source and the generated `.lock.yml`",
            "4. Report the estimated savings and link to the PR or commit",
          ],
          mark: [116, 117],
          note: "The fix edits the workflow markdown, recompiles its lock file and reports the savings with the pull request.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/optimize-agentic-workflow.md?plain=1#L114-L119",
        }),
        1692
      ),
    ];
    let typed = 0,
      done = 0;
    const setRun = (f, state) => {
      const r = $("aoRun");
      r.classList.toggle("bad", state === "bad");
      r.classList.toggle("good", state === "good");
      const st = $("aoStat");
      st.textContent = state === "bad" ? "issue-triage #1842 · ✕" : state === "good" ? "issue-triage #1843 · ✓" : "issue-triage #1843 · ◌";
      st.setAttribute("class", "ao-stat" + (state === "bad" ? " ko" : state === "good" ? " ok" : ""));
      MET.forEach(([, a, b, fmt], i) => ($("aoV" + i).textContent = fmt(a + (b - a) * f)));
    };
    const reveal = (rows, f) => rows.forEach((r, i) => r.classList.toggle("seen", f >= (i + 0.4) / rows.length));
    // typing rows click a key each time another one appears
    const keys = sel => {
      const n = svg.querySelectorAll(sel).length;
      if (n !== typed) {
        typed = n;
        if (n) sfx.key();
      }
    };
    const scan = f => {
      const b = $("aoBeam"),
        x = BX + Math.min(1, f / 0.8) * (NB * BW + 4),
        n = Math.floor((x - BX) / BW);
      b.setAttribute("transform", `translate(${x},0)`);
      b.style.opacity = f < 0.85 ? 1 : Math.max(0, 1 - (f - 0.85) / 0.15);
      bars.forEach((r, i) => r.classList.toggle("seen", i < n));
      FIND.forEach(([, k, txt], i) => {
        const c = k === "late" ? +(n >= NB) : KIND.slice(0, n).filter(x => x === k).length;
        if (!c) return;
        const el = $("aoF" + i),
          s = txt(c);
        if (el.textContent !== s) el.textContent = s;
        if (!finds[i].classList.contains("seen")) {
          finds[i].classList.add("seen");
          sfx.pop(4 + i);
        }
        if (k === "late") $("aoLate").classList.add("on");
      });
    };
    const flow = aw.process({
      svg,
      seq: SEQ,
      step: 1050,
      hold: 2400,
      first: "aoRun",
      lane: LANE,
      lanePrefix: "aoLane",
      clear: ["on", "hot", "seen"],
      pop: k => sfx.pop(k),
      onLight: id => id === "aoHealth" && $("aoPick").classList.add("on"),
      onCycle() {
        FIND.forEach((_, i) => ($("aoF" + i).textContent = ""));
        $("aoBeam").style.opacity = 0;
        setRun(0, "bad");
        typed = 0;
        done = 0;
      },
      stages: {
        TYPE: f => (reveal([...svg.querySelectorAll(".ao-term")], f / 0.9), keys(".ao-term.seen")),
        SCAN: f => scan(f),
        DIFF: f => (reveal([...svg.querySelectorAll(".ao-dl")], f / 0.9), keys(".ao-dl.seen")),
        RERUN(f) {
          setRun(Math.min(1, Math.max(0, (f - 0.15) / 0.6)), f < 0.8 ? "run" : "good");
          if (f >= 0.8 && !done) {
            done = 1;
            $("aoDelta").classList.add("on");
            sfx.pop(9);
          }
        },
      },
    });
    return {
      group: "cost",
      notes:
        "What: Every run, number, finding and diff here is illustrative and synthetic. A scheduled health agent spots a regressed triage workflow and hands it to Copilot. Copilot runs gh aw audit, which gathers logs, firewall records, token usage and the session timeline, finds repeated calls and oversized reads, edits the workflow and recompiles. A developer approves the pull request.\nWhy: Failures and cost regressions surface without anyone watching dashboards, and a human still approves every fix.\nWhen: Add this once you run more workflows than you can check by hand.",
      enter: flow.reset,
      tick: flow.tick,
      el: h(
        "section",
        { class: "slide ao" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Health spots it · an agent fixes it · a developer approves"), h("h2", {}, letters("Audit & "), letters("Optimize", "l-grad"))),
        svg,
        ...cardEvs
      ),
    };
  },
});
