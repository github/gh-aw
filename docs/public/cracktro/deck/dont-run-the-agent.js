window.CracktroDeck.slide({
  id: "dont-run-the-agent",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, slideEngines, startGroup, svgElement }) => {
    // Don’t Run the Agent: a stream of workflow events meets cheap deterministic gates first (triggers, if:, search checks, on.steps, custom jobs, a noop short-circuit) and a model-based skip-if-decision gate last; each gate routes one event to SKIP and one survivor reaches the AI engine
    const AG = slideEngines[17];
    resetIndex();
    const VW = 1620,
      VH = 620,
      PY = 250,
      RY = 70;
    const ico = aw.icon;
    // [title, code line 1, code line 2, when it runs, cost, cost colour, what a skip saves]
    const GATES = [
      ["TRIGGERS", "on: types", "branches · paths", "GitHub · pre-run", "free", "#79c0ff", "no run"],
      ["IF:", "if: !draft", "agent.if · needs", "job expression", "no runner", "#79c0ff", "jobs skipped"],
      ["SEARCH", "skip-if-match", "skip-if-no-match", "pre-activation", "search API", "#79c0ff", "no agent job"],
      ["ON.STEPS", "on.steps:", "id → _result", "pre-activation", "1 step", "#79c0ff", "no agent job"],
      ["CUSTOM JOB", "jobs: filter:", "should-run", "before activation", "+1 runner job", "#79c0ff", "no agent job"],
      ["NOOP", "pre-agent-steps", "→ noop record", "agent job start", "runner · 0 AIC", "#79c0ff", "no inference"],
      ["DECISION", "skip-if-decision", "LLM: useful?", "before each call", "model decision", "#d2a8ff", "deny → skip"],
    ];
    const GX = i => 170 + i * 186,
      EX = 1400;
    let g = svgElement(
      "defs",
      {},
      svgElement(
        "linearGradient",
        { id: "draCost", x1: "0", x2: "1" },
        svgElement("stop", { offset: "0", "stop-color": "#a5d6ff" }),
        svgElement("stop", { offset: ".6", "stop-color": "#4493f8" }),
        svgElement("stop", { offset: "1", "stop-color": "#ab7df8" })
      )
    );
    // SKIP rail along the top, the pipeline through the gates, and the event source on the left
    g = [g, [svgElement("text", { class: "dra-skipt", x: "0", y: String(RY + 8) }, "SKIP"), svgElement("line", { class: "dra-rail", x1: "74", y1: String(RY), x2: String(GX(6) + 40), y2: String(RY) })]];
    g = [
      g,
      [
        svgElement("line", { class: "dra-pipe", x1: "30", y1: String(PY), x2: String(EX), y2: String(PY) }),
        svgElement("circle", { class: "dra-src", cx: "30", cy: String(PY), r: "14" }),
        svgElement("text", { class: "aex-d", x: "30", y: String(PY + 44), "text-anchor": "middle" }, "events"),
      ],
    ];
    GATES.forEach(([t, c1, c2, when, cost, col, out], i) => {
      const x = GX(i);
      g = [g, startGroup(svgElement("g", { class: "dra-gate", id: "draG" + String(i), style: "--c:" + String(col) }))];
      g = [
        g,
        [
          svgElement("line", { class: "dra-up", x1: String(x), y1: String(PY - 48), x2: String(x), y2: String(RY + 10) }),
          svgElement("text", { class: "dra-out", x: String(x), y: String(RY - 22) }, out),
          svgElement("circle", { class: "dra-park", cx: String(x), cy: String(RY), r: "9" }),
        ],
      ];
      g = [g, svgElement("rect", { class: "dra-bar", x: String(x - 8), y: String(PY - 48), width: "16", height: "96", rx: "5" })];
      g = [g, [startGroup(svgElement("g", { class: "dra-card" })), svgElement("rect", { class: "sfl-card", x: String(x - 86), y: "336", width: "172", height: "186", rx: "14" })]];
      g = [g, svgElement("text", { class: "aex-t", x: String(x - 72), y: "368" }, i + 1, " ", t)];
      g = [g, [svgElement("text", { class: "aex-c", x: String(x - 72), y: "400" }, c1), svgElement("text", { class: "aex-c", x: String(x - 72), y: "424" }, c2)]];
      g = [g, svgElement("text", { class: "aex-d", x: String(x - 72), y: "456" }, when)];
      g = [g, [svgElement("rect", { class: "dra-pill", x: String(x - 74), y: "474", width: "148", height: "32", rx: "16" }), svgElement("text", { class: "dra-cost", x: String(x), y: "496" }, cost), endGroup]];
      if (i === 6) g = [g, svgElement("text", { class: "dra-exp", x: String(x), y: "328" }, "EXPERIMENTAL")];
      g = [g, endGroup];
    });
    // the AI engine at the end of the pipeline, and the optional central admission service
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "sfl-box dra-eng", id: "draE" })),
        svgElement("rect", { class: "sfl-card", x: String(EX), y: "150", width: "220", height: "190", rx: "16" }),
        aw.badge({ x: EX + 110, y: 206, r: 32, engine: AG, size: 38 }),
      ],
    ];
    g = [
      g,
      [
        svgElement("text", { class: "aex-t", x: String(EX + 110), y: "276", "text-anchor": "middle" }, "AI ENGINE"),
        svgElement("text", { class: "aex-d", x: String(EX + 110), y: "304", "text-anchor": "middle" }, "allow · unknown"),
        svgElement("text", { class: "aex-d", x: String(EX + 110), y: "324", "text-anchor": "middle" }, "→ run as planned"),
        endGroup,
      ],
    ];
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "dra-adm", id: "draA" })),
        svgElement("rect", { x: String(EX), y: "372", width: "220", height: "150", rx: "14" }),
        svgElement("text", { class: "dra-exp", x: String(EX + 110), y: "400" }, "OPTIONAL"),
      ],
    ];
    g = [
      g,
      [
        svgElement("text", { class: "aex-c", x: String(EX + 18), y: "430" }, "on.admission"),
        svgElement("text", { class: "aex-d", x: String(EX + 18), y: "456" }, "central service"),
        svgElement("text", { class: "aex-d", x: String(EX + 18), y: "476" }, "may deny activation"),
        svgElement("text", { class: "aex-c k", x: String(EX + 18), y: "506" }, "→ Cost management"),
        endGroup,
      ],
    ];
    // cost gradient: cheap deterministic filters first, model decisions last
    g = [g, svgElement("rect", { x: String(GX(0) - 86), y: "548", width: String(GX(6) - GX(0) + 172), height: "8", rx: "4", fill: "url(#draCost)" })];
    g = [
      g,
      [
        svgElement("text", { class: "aex-d", x: String(GX(0) - 86), y: "586" }, "cheap · deterministic · first"),
        svgElement("text", { class: "aex-d", x: String(GX(6) + 86), y: "586", "text-anchor": "end" }, "model-based · only when necessary"),
      ],
    ];
    g = [g, svgElement("circle", { class: "dra-tok", r: "11" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg aex-svg dra-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      tok = svg.querySelector(".dra-tok");
    const ease = aw.ease;
    // event k is stopped by gate k; event 7 survives every gate and reaches the engine
    const START = k => 700 + k * 2300,
      RUN = x => 380 + x * 0.85,
      UP = 520,
      CYC = START(7) + RUN(EX) + 4200;
    let t0 = 0,
      cyc = -1,
      seen = new Set();
    const fire = (name, fn) => {
      if (seen.has(name)) return;
      seen.add(name);
      fn();
    };
    const reset = () => {
      seen = new Set();
      svg.querySelectorAll(".on, .shut").forEach(x => x.classList.remove("on", "shut"));
      tok.style.opacity = 0;
    };
    return {
      group: "engineering",
      evidence: {
        kind: "issue",
        title: "A real cheap gate before the agent",
        file: "Issue #55615 · [trajectory-grader] Implement recurrence-determinism",
        outcome: "Fixed by Copilot · PR #55620 merged",
        first: 22,
        lines: [
          "## Required IR fields",
          "",
          "Per the [canonical Trajectory IR](../blob/main/.github/workflows/shared/graders/trajectory-ir.md):",
          "- `states[].id` (canonical state id)",
          "- `states[].firstEventIndex` (for chronological ordering)",
          "- `events[].index` (to map firstEventIndex to execution order)",
          "",
          "Falls back gracefully (`applicable`-style not-applicable message) when fewer than 4 canonical state visits are available.",
        ],
        mark: [24],
        note: "Daily Trajectory Grader Implementer opened this issue; Copilot fixed it in a merged pull request (#55620).",
        href: "https://github.com/github/gh-aw/issues/55615",
        source: {
          kind: "yaml",
          file: ".github/workflows/daily-trajectory-grader-implementer.md",
          first: 9,
          lines: ["on:", "  schedule: every 30 minutes", "  workflow_dispatch:", "  skip-if-match: 'is:open in:title \"[trajectory-grader]\"'"],
          mark: [12],
          note: "It wakes every 30 minutes, but the skip-if-match search skips the run before any agent starts while its issue is still open.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-trajectory-grader-implementer.md?plain=1#L9-L12",
        },
      },
      experimental: "skip-if-decision",
      notes:
        "What: An illustrative pipeline with synthetic events, not measured runs: seven gates from cheapest to most expensive. Triggers and actor rules stop scheduling or pre-activation; if: conditions skip jobs; skip-if-match runs searches; on.steps and a custom filter job compute eligibility; a noop record exits the agent before inference, after its runner started. Last, experimental skip-if-decision asks up to 64 model questions. Any deny skips that invocation; model errors and timeouts abstain as unknown, so the gate proceeds rather than failing closed. Optional central admission, on.admission, is covered on the Cost management slide.\nWhy: The cheapest agent call is the one you never make, and each gate saves something different: no run, no runner, no agent job or no inference.\nWhen: Put deterministic gates first and model decisions last. A skipped agent is not necessarily a skipped Actions run.",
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
        tok.style.opacity = 0;
        for (let k = 0; k <= 7; k++) {
          const X = k < 7 ? GX(k) : EX,
            a = START(k),
            b = a + RUN(X),
            d = k < 7 ? b + UP : b;
          if (u >= a && u < d) {
            tok.style.opacity = 1;
            let x = X,
              y = PY;
            if (u < b) x = 30 + (X - 30) * ease((u - a) / (b - a));
            else y = PY - (PY - RY) * ease((u - b) / UP);
            tok.setAttribute("cx", x);
            tok.setAttribute("cy", y);
            tok.style.fill = k < 7 && u >= b ? "#ffa657" : "#f0f6fc";
          }
          if (u >= a) fire("s" + k, () => sfx.key(0.6));
          if (k < 7 && u >= b)
            fire("g" + k, () => {
              $("draG" + k).classList.add("on", "shut");
              sfx.block();
            });
          if (k < 7 && u >= d)
            fire("p" + k, () => {
              $("draG" + k).classList.remove("shut");
              svg.querySelectorAll(`#draG${k} .dra-park, #draG${k} .dra-out`).forEach(x => x.classList.add("on"));
              sfx.pop(k);
            });
          if (k === 7 && u >= b)
            fire("eng", () => {
              $("draE").classList.add("on");
              $("draA").classList.add("on");
              sfx.compile();
            });
        }
      },
      el: h(
        "section",
        { class: "slide dra" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "triggers · if: · skip-if · on.steps · jobs · noop · skip-if-decision"), h("h2", {}, letters("Don’t Run "), letters("the Agent", "l-grad"))),
        svg,
        h("div", { class: "aex-foot" }, h("b", {}, "The cheapest agent call is the one you never make"), " · a skipped agent ≠ a skipped Actions run")
      ),
    };
  },
});
