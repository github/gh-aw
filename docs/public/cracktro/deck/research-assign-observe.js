window.CracktroDeck.slide({
  id: "research-assign-observe",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Research → Assign → Observe: production telemetry (OpenTelemetry) feeds the next round of research
    resetIndex();
    const VW = 1700,
      VH = 680;
    const ico = aw.icon;
    const agent = (id, x, y, w, label, evidence) => aw.agent({ id, x, y, w, label, evidence });
    const dev = (id, x, y, evidence) => aw.developer({ id, x, y, avatar: "ducky", cls: "mra-dev", clip: "raoClip", evidence });
    const box = (id, x, y, icon, evidence) => aw.box({ id, x, y, icon, evidence });
    // [edge id, path, color, label, lx, ly, anchor]
    const EDGES = [
      ["q0", "M856 140 H352", "p", ["queries telemetry"], 600, 122, "middle"],
      ["e0", "M170 168 V312", "p", ["researches", "the repository"], 192, 236, "start"],
      ["e1", "M170 388 V522", "p", ["creates", "issues"], 192, 450, "start"],
      ["e2", "M208 560 H472", "p", ["picked up by"], 340, 544, "middle"],
      ["e3", "M738 560 H842", "p", ["assigns to", "Copilot"], 790, 502, "middle"],
      ["e4", "M1056 560 H1122", "p", ["PR"], 1089, 544, "middle"],
      ["e5", "M1160 526 V474 H880 V522", "b", ["iterates"], 1020, 464, "middle"],
      ["e6", "M1366 560 H1582", "b", ["review &", "merge"], 1474, 520, "middle"],
      ["e7", "M1620 524 V418", "b", ["deploy", "to prod"], 1600, 466, "end"],
    ];
    const SEQ = [
      ["q0", "nResearch"],
      ["e0", "nRepo"],
      ["e1", "nIssues"],
      ["e2", "nMonster"],
      ["e3", "nCopilot"],
      ["e4", "nDev"],
      ["e5", "nCopilot"],
      ["e6", "nMerge"],
      ["e7", "nProd"],
    ];
    const LANE = { nResearch: 0, nRepo: 0, nIssues: 0, nMonster: 1, nCopilot: 2, nDev: 2, nMerge: 2, nProd: 2 };
    // Simulated production fleet; every number below is generated in the browser.
    const SRV = [
      ["prod-1", "us-east-1", 1240, 80],
      ["prod-2", "eu-west-1", 880, 195],
      ["prod-3", "ap-south-1", 610, 310],
    ];
    const CX = 858,
      CR = 1190,
      PX = 1290,
      PW = 400,
      N = 48,
      ROUTES = [
        ["POST", "/checkout", 0.45],
        ["GET", "/cart", 0.25],
        ["GET", "/search", 0.2],
        ["GET", "/healthz", 0.1],
      ];
    const KIND = [
      ["#ab7df8", 0.6],
      ["#3fb950", 0.25],
      ["#d29922", 0.15],
    ];
    let g = svgElement("defs", {}, ...deckChildren(aw.avatarClip("raoClip"), "\n      ", aw.arrows("rao")));
    g = [
      g,
      aw.lanes(
        [
          [0, 440, "RESEARCH"],
          [440, 820, "ASSIGN"],
          [820, VW, "OBSERVE"],
        ],
        { id: "raoLane", width: VW, height: VH }
      ),
    ];
    g = [g, aw.edges(EDGES, { prefix: "rao" })];
    // OTLP export wires from each server to the collector
    const wire = i => [PX - 2, SRV[i][3] + 50, CR + 2, 150 + i * 70];
    SRV.forEach((_, i) => {
      const [x0, y0, x1, y1] = wire(i);
      g = [g, svgElement("path", { class: "fm-wire p", d: "M" + String(x0) + " " + String(y0) + " C1240 " + String(y0) + " 1240 " + String(y1) + " " + String(x1) + " " + String(y1), style: "opacity:.3" })];
    });
    g = [g, svgElement("text", { class: "mra-l", x: "1240", y: "446", "text-anchor": "middle" }, svgElement("tspan", { x: "1240" }, "OTLP"), svgElement("tspan", { x: "1240", dy: "24" }, "export"))];
    // the collector: live counters, a span stream, and the fleet p95 against its SLO
    g = [
      g,
      [
        startGroup(svgElement("g", { id: "nCollector" })),
        svgElement("rect", { class: "rao-card on", x: String(CX), y: "80", width: String(CR - CX), height: "340", rx: "14", style: "--rc:#ab7df8" }),
        "\n      ",
        svgElement("circle", { cx: String(CX + 22), cy: "108", r: "10", fill: "none", stroke: "#f5a800", "stroke-width": "3" }),
        svgElement("circle", { cx: String(CX + 22), cy: "108", r: "4", fill: "#4f62ad" }),
        "\n      ",
        svgElement("text", { class: "rao-h", x: String(CX + 42), y: "116" }, "OTel Collector"),
        "\n      ",
        svgElement("circle", { class: "rao-led", cx: String(CX + 24), cy: "136", r: "4", fill: "#3fb950" }),
        svgElement("text", { class: "rao-sub", x: String(CX + 36), y: "141" }, "otlp/grpc :4317 · receiving"),
      ],
    ];
    [
      ["spans/s", 20],
      ["metrics/s", 130],
      ["logs/s", 240],
    ].forEach(([k, x], i) => (g = [g, [svgElement("text", { class: "rao-k", x: String(CX + x), y: "174" }, k), svgElement("text", { class: "rao-v", id: "raoCnt" + String(i), x: String(CX + x), y: "196" }, "0")]]));
    g = [g, svgElement("line", { class: "fm-div", x1: String(CX + 14), y1: "210", x2: String(CR - 14), y2: "210" })];
    for (let i = 0; i < 5; i++) g = [g, svgElement("text", { class: "rao-span", id: "raoSpan" + String(i), x: String(CX + 20), y: String(234 + i * 22) })];
    g = [
      g,
      [
        svgElement("line", { class: "fm-div", x1: String(CX + 14), y1: "336", x2: String(CR - 14), y2: "336" }),
        "\n      ",
        svgElement("text", { class: "rao-k", x: String(CX + 20), y: "356" }, "p95 latency · fleet"),
        svgElement("text", { class: "rao-breach", id: "raoBreach", x: String(CR - 18), y: "356", "text-anchor": "end" }, "⚠ SLO breach"),
        "\n      ",
        svgElement("line", { class: "rao-slo", x1: String(CX + 20), y1: "385", x2: String(CR - 18), y2: "385" }),
        svgElement("polyline", { class: "rao-spark", id: "raoAgg", points: "" }),
        endGroup,
      ],
    ];
    // production servers
    g = [g, startGroup(svgElement("g", { class: "rao-prod", id: "nProd" }))];
    SRV.forEach(([name, region, , Y], i) => {
      g = [
        g,
        [
          svgElement("rect", { class: "rao-card on", id: "raoCard" + String(i), x: String(PX), y: String(Y), width: String(PW), height: "100", rx: "14" }),
          "\n        ",
          svgElement("rect", { x: String(PX + 14), y: String(Y + 18), width: "44", height: "64", rx: "5", fill: "#161b22", stroke: "#3d444d", "stroke-width": "1.5" }),
        ],
      ];
      for (let s = 0; s < 3; s++)
        g = [
          g,
          [
            svgElement("rect", { x: String(PX + 19), y: String(Y + 24 + s * 19), width: "34", height: "14", rx: "2", fill: "#0d1117", stroke: "#30363d" }),
            svgElement("circle", { class: "rao-led", cx: String(PX + 47), cy: String(Y + 31 + s * 19), r: "2.5", fill: "#3fb950", style: "animation-delay:" + String(-(i * 3 + s) * 0.37) + "s" }),
          ],
        ];
      g = [
        g,
        [
          svgElement("text", { class: "rao-h", x: String(PX + 72), y: String(Y + 36) }, name),
          svgElement("text", { class: "rao-sub", id: "raoVer" + String(i), x: String(PX + 158), y: String(Y + 35) }, "v1.4.2"),
          "\n        ",
          svgElement("text", { class: "rao-sub", x: String(PX + 72), y: String(Y + 58) }, region, " · err ", svgElement("tspan", { id: "raoErr" + String(i) }, "0%")),
          "\n        ",
          svgElement("text", { class: "rao-v", id: "raoRps" + String(i), x: String(PX + PW - 16), y: String(Y + 32), "text-anchor": "end" }),
          "\n        ",
          svgElement("text", { class: "rao-v", id: "raoP95" + String(i), x: String(PX + PW - 16), y: String(Y + 56), "text-anchor": "end" }),
          "\n        ",
          svgElement("polyline", { class: "rao-spark", id: "raoSpark" + String(i), points: "" }),
        ],
      ];
    });
    g = [g, endGroup];
    // Measured (gh-aw, 13 Mar to 25 Oct 2026): daily-cli-performance "[performance] Regression in ..." issues,
    // their Copilot assignment, Issue Monster picks and the merged fixes that closed them. Hours = issue opened → fix merged.
    const RX = 446,
      RW = 402,
      FUNNEL = [
        [116, "regression issues filed", ""],
        [101, "assigned to Copilot", ""],
        [72, "picked by Issue Monster", " m"],
        [62, "fixes merged", ""],
      ],
      FIXES = [
        ["21 Mar", "CompileComplex", "+40%", "2.9 h"],
        ["25 Apr", "Validation", "+276%", "5.1 h"],
        ["03 May", "CompileMCP", "+77%", "1.5 h"],
        ["29 Jul", "CompileMCP", "+279%", "6.3 h"],
        ["25 Oct", "ExtractWorkflowName", "+131%", "2.9 h"],
      ];
    g = [
      g,
      [
        startGroup(svgElement("g", { id: "robPanel" })),
        svgElement("rect", { class: "rob-card", x: String(RX), y: "166", width: String(RW), height: "306", rx: "14" }),
        "\n      ",
        svgElement("text", { class: "rob-h", x: String(RX + 16), y: "190" }, "MEASURED · CLI PERFORMANCE"),
        "\n      ",
        svgElement("text", { class: "rob-s", x: String(RX + 16), y: "210" }, "regression issues filed 13 Mar – 25 Oct 2026"),
      ],
    ];
    FUNNEL.forEach(([n, l, m], i) => {
      const y = 224 + i * 27;
      g = [
        g,
        [
          svgElement("rect", { class: "rob-bar" + String(m), x: String(RX + 12), y: String(y), width: String(((RW - 24) * n) / 116), height: "22", rx: "4" }),
          "\n        ",
          svgElement("text", { class: "rob-l", x: String(RX + 20), y: String(y + 16) }, l),
          svgElement("text", { class: "rob-n", x: String(RX + RW - 18), y: String(y + 17) }, n),
        ],
      ];
    });
    g = [
      g,
      [
        svgElement("text", { class: "rob-s", x: String(RX + 16), y: "350" }, "median 6.8 h to merged fix · 55 of 62 < 1 day"),
        "\n      ",
        svgElement("line", { class: "fm-div", x1: String(RX + 12), y1: "362", x2: String(RX + RW - 12), y2: "362" }),
      ],
    ];
    FIXES.forEach(([d, b, p, hrs], i) => {
      const y = 382 + i * 19;
      g = [
        g,
        svgElement(
          "g",
          { class: "rob-row", id: "robFix" + String(i) },
          svgElement("rect", { x: String(RX + 8), y: String(y - 14), width: String(RW - 16), height: "19", rx: "4" }),
          "\n        ",
          svgElement("text", { x: String(RX + 16), y: String(y) }, d, "  ", b),
          svgElement("text", { class: "p", x: String(RX + RW - 78), y: String(y), "text-anchor": "end" }, p),
          "\n        ",
          svgElement("text", { class: "f", x: String(RX + RW - 16), y: String(y), "text-anchor": "end" }, "✓ ", hrs)
        ),
      ];
    });
    g = [g, [endGroup, svgElement("text", { class: "rob-cap", x: String(VW / 2), y: "634" }, "Measured · issues filed 13 Mar – 25 Oct 2026 · 101 daily benchmarks 5 Apr – 13 Nov · snapshot 14 Nov 2026 · fleet and spans simulated")]];
    g = [
      g,
      agent("nResearch", 90, 140, 250, "Deep Research", {
        kind: "markdown",
        title: "Real deep research agent",
        file: ".github/workflows/copilot-cli-deep-research.md",
        first: 82,
        lines: [
          "# Copilot CLI Deep Research Agent",
          "",
          "You are a research agent tasked with performing a comprehensive analysis of GitHub Copilot CLI (the agentic coding agent) usage in this repository. Your goal is to identify missed opportunities, unused features, and potential optimizations.",
        ],
        mark: [84],
        note: "The deep research workflow's prompt casts its agent as a researcher that studies this repository and finds missed opportunities.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/copilot-cli-deep-research.md?plain=1#L82-L84",
      }),
    ];
    g = [
      g,
      box("nRepo", 170, 350, "repo", {
        kind: "yaml",
        title: "Real repository read tools",
        file: ".github/workflows/copilot-cli-deep-research.md",
        first: 38,
        lines: [
          "tools:",
          "  bash:",
          '  - "*"',
          '  - find .github -name "*.md"',
          "  - find .github -type f -exec cat {} +",
          '  - find pkg -name "copilot*.go"',
          "  - cat pkg/workflow/copilot*.go",
          "  - grep -r *",
          "  - git log --oneline",
          "  - git diff",
        ],
        mark: [41, 44, 46],
        note: "The researcher reads the repository itself: its workflow files, the Copilot engine sources and the git history.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/copilot-cli-deep-research.md?plain=1#L38-L47",
      }),
    ];
    g = [
      g,
      box("nIssues", 170, 560, "issue", {
        kind: "yaml",
        title: "Real research issue output",
        file: ".github/workflows/copilot-cli-deep-research.md",
        first: 22,
        lines: ["safe-outputs:", "  create-issue:", "    close-older-issues: true", "    expires: 1d", "    max: 1", '    title-prefix: "[copilot-cli-research] "'],
        mark: [23, 27],
        note: "The research ends in at most one issue a day, created through the create-issue safe output.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/copilot-cli-deep-research.md?plain=1#L22-L27",
      }),
    ];
    g = [
      g,
      agent("nMonster", 510, 560, 220, "Issue Monster", {
        kind: "yaml",
        title: "Real Issue Monster definition",
        file: ".github/workflows/issue-monster.md",
        first: 2,
        lines: ['emoji: "👾"', "name: Issue Monster", "description: The Cookie Monster of issues - assigns Copilot to resolve up to three independent issues"],
        mark: [3, 4],
        note: "Issue Monster is a real workflow whose job is to pick open issues and hand them to Copilot.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L2-L4",
      }),
    ];
    g = [
      g,
      agent("nCopilot", 880, 560, 170, "Copilot", {
        kind: "markdown",
        title: "Real Copilot assignment",
        file: ".github/workflows/issue-monster.md",
        first: 727,
        lines: [
          "For each selected issue, use the `assign_to_agent` tool from the `safeoutputs` MCP server:",
          "",
          "```",
          'safeoutputs/assign_to_agent(issue_number=<issue_number>, agent="copilot")',
          "```",
          "",
          "Pass the selected issue's number as the `issue_number` input and `copilot` as the `agent`. Request assignment for each issue at most once per run.",
        ],
        mark: [730, 733],
        note: "Issue Monster assigns each picked issue to Copilot with the assign_to_agent safe-output tool.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L727-L733",
      }),
    ];
    g = [
      g,
      dev("nDev", 1160, 560, {
        kind: "markdown",
        title: "Real human PR review",
        file: "docs/src/content/docs/reference/compliance-patterns.md",
        first: 14,
        lines: [
          "An agentic workflow can research a problem and publish its findings and proposed",
          "implementation through [`create-issue`](/gh-aw/reference/safe-outputs/).",
          "A human reviews the proposal and assigns the issue to a coding agent. The coding",
          "agent creates a pull request, which a separate human reviews under the",
          "repository's change-management rules.",
        ],
        mark: [16, 17],
        note: "The coding agent's pull request goes to a human reviewer, as the docs' research-to-implementation pattern requires.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/compliance-patterns.md?plain=1#L14-L18",
      }),
    ];
    g = [
      g,
      box("nMerge", 1620, 560, "merge", {
        kind: "markdown",
        title: "Real review and merge",
        file: "docs/src/content/docs/patterns/research-plan-assign-ops.md",
        first: 101,
        lines: [
          "### Phase 4: Merge",
          "",
          "Copilot's pull request is reviewed by a human maintainer. The maintainer checks correctness, runs tests, and merges. The tracking issue created in Phase 2 closes automatically when all sub-issues are resolved.",
        ],
        mark: [103],
        note: "In ResearchPlanAssignOps a maintainer reviews, tests and merges Copilot's pull request.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L101-L103",
      }),
    ];
    g = [g, [svgElement("g", { id: "raoPkts" }), svgElement("circle", { class: "fm-dot mra-dot", r: "8" })]];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg rpa-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id);
    // Evidence buttons for the custom collector and fleet nodes, placed in SVG units (.rpa-svg: left 150, top 300, 1620 px wide)
    const evAt = (b, x, y) => (Object.assign(b.style, { position: "absolute", left: `${150 + (x * 1620) / VW}px`, top: `${300 + (y * 1620) / VW}px`, zIndex: 5 }), b);
    const pkts = [];
    for (let i = 0; i < 28; i++) {
      const c = document.createElementNS("http://www.w3.org/2000/svg", "circle");
      c.setAttribute("class", "rao-pkt");
      c.setAttribute("r", "4.5");
      $("raoPkts").appendChild(c);
      pkts.push({ el: c, t: -1 });
    }
    const pick = list => {
      let r = Math.random();
      for (const item of list) if ((r -= item[item.length - 1]) <= 0) return item;
      return list[0];
    };
    const hex = () =>
      Math.floor(Math.random() * 65536)
        .toString(16)
        .padStart(4, "0");
    const fmt = n => window.CracktroMeasurements.format({ value: Math.round(n) });
    let t0 = 0,
      deployed = false,
      lastSample = 0,
      lastPkt = 0,
      tick = 0,
      p95 = SRV.map(() => 450),
      hist = SRV.map((_, i) => Array.from({ length: N }, () => 430 + i * 35 + (Math.random() - 0.5) * 50)),
      agg = Array.from({ length: N }, () => 465 + (Math.random() - 0.5) * 30),
      spans = [];
    const deploy = () => {
      deployed = true;
      SRV.forEach((_, i) => ($("raoVer" + i).textContent = "v1.4.3"));
    };
    const spark = (el, data, x0, x1, yb, h) => el.setAttribute("points", data.map((v, j) => `${(x0 + ((x1 - x0) * j) / (N - 1)).toFixed(1)},${(yb - (Math.min(v, 600) / 600) * h).toFixed(1)}`).join(" "));
    const sample = () => {
      tick++;
      let rpsSum = 0;
      SRV.forEach(([, , base, Y], i) => {
        const target = deployed ? 165 + i * 14 : 430 + i * 35;
        p95[i] += (target - p95[i]) * 0.09 + (Math.random() - 0.5) * target * 0.12;
        hist[i].push(p95[i]);
        if (hist[i].length > N) hist[i].shift();
        const rps = base * (1 + 0.08 * Math.sin(tick / 9 + i) + (Math.random() - 0.5) * 0.06),
          err = Math.max(0, (p95[i] > 300 ? 1.8 : 0.2) + (Math.random() - 0.5) * 0.3),
          warn = p95[i] > 300;
        rpsSum += rps;
        $("raoRps" + i).textContent = `${fmt(rps)} rps`;
        const pe = $("raoP95" + i);
        pe.textContent = `p95 ${Math.round(p95[i])}ms`;
        pe.setAttribute("class", "rao-v " + (warn ? "warn" : "ok"));
        const ee = $("raoErr" + i);
        ee.textContent = `${err.toFixed(1)}%`;
        ee.setAttribute("class", warn ? "warn" : "ok");
        $("raoCard" + i).style.setProperty("--rc", warn ? "#d29922" : "#3fb950");
        const sp = $("raoSpark" + i);
        sp.setAttribute("stroke", warn ? "#d29922" : "#3fb950");
        spark(sp, hist[i], PX + 72, PX + PW - 16, Y + 92, 22);
      });
      const a = p95.reduce((s, v) => s + v, 0) / p95.length;
      agg.push(a);
      if (agg.length > N) agg.shift();
      const ag = $("raoAgg");
      ag.setAttribute("stroke", a > 300 ? "#d29922" : "#3fb950");
      spark(ag, agg, CX + 20, CR - 18, 410, 50);
      $("raoBreach").style.opacity = a > 300 ? 1 : 0;
      $("raoCnt0").textContent = fmt(rpsSum * 3.2);
      $("raoCnt1").textContent = fmt(420 + Math.random() * 40);
      $("raoCnt2").textContent = fmt(rpsSum * 0.6 + (a > 300 ? 300 : 0));
      if (tick % 2) {
        const i = Math.floor(Math.random() * SRV.length),
          [m, route] = pick(ROUTES),
          ms = route === "/checkout" ? p95[i] * (0.55 + Math.random() * 0.5) : 12 + Math.random() * 70;
        spans.unshift([hex(), SRV[i][0], m, route, ms]);
        spans.length = Math.min(spans.length, 5);
        spans.forEach(([id, service, method, path, time], k) =>
          $("raoSpan" + k).replaceChildren(svgElement("tspan", { class: "id" }, id), ` ${service}  ${method} ${path}  `, svgElement("tspan", { class: time > 300 ? "warn" : "ok" }, `${Math.round(time)}ms`))
        );
      }
    };
    const pump = (t, dt) => {
      if (t - lastPkt > 110) {
        lastPkt = t;
        const p = pkts.find(q => q.t < 0);
        if (p) {
          p.t = 0;
          p.w = wire(Math.floor(Math.random() * SRV.length));
          p.el.setAttribute("fill", pick(KIND)[0]);
        }
      }
      for (const p of pkts) {
        if (p.t < 0) continue;
        p.t += dt / 750;
        if (p.t >= 1) {
          p.t = -1;
          p.el.style.opacity = 0;
          continue;
        }
        const [x0, y0, x1, y1] = p.w,
          u = p.t,
          v = 1 - u,
          x = v * v * v * x0 + 3 * v * u * (v * 1240 + u * 1240) + u * u * u * x1,
          y = v * v * v * y0 + 3 * v * u * (v * y0 + u * y1) + u * u * u * y1;
        p.el.setAttribute("cx", x.toFixed(1));
        p.el.setAttribute("cy", y.toFixed(1));
        p.el.style.opacity = 1;
      }
    };
    let prevT = 0;
    const flow = aw.process({
      svg,
      seq: SEQ,
      start: 1600,
      step: 1050,
      hold: 4600,
      lane: LANE,
      lanePrefix: "raoLane",
      clear: ["hot"],
      pop: k => sfx.pop(k),
      onCycle() {
        svg.querySelectorAll(".fm-task.on, .fm-out.on, .mra-lane.on, .rao-prod.on").forEach(x => x.classList.remove("on"));
        $("raoLane2").classList.add("on");
        deployed = false;
        SRV.forEach((_, i) => ($("raoVer" + i).textContent = "v1.4.2"));
      },
      onRest(done) {
        if (!done) return;
        if (!deployed) deploy();
        flow.light(SEQ.map(s => s[1]));
      },
      onArrive: (k, nid) => nid === "nProd" && deploy(),
    });
    return {
      group: "process",
      under: "improvers",
      notes:
        "What: The green panel is measured from gh-aw's daily-cli-performance workflow, snapshot 14 November 2026. It benchmarks the compiler daily, keeping 101 snapshots in repo memory from 5 April to 13 November, and files regression issues; from 13 March to 25 October: 116 filed, 101 assigned to Copilot, 72 picked by Issue Monster, 62 closed by merged fixes, median 6.8 hours. The five rows are real regressions. The production fleet, telemetry and loop above are simulated: a research agent reads OpenTelemetry data, sees a latency objective breached and files issues for Copilot.\nWhy: An agent that observes results after each fix closes the loop instead of only reporting problems.\nWhen: Use it where you have a repeatable measurement, such as benchmarks or service-level objectives, that the next run can recheck.",
      enter() {
        t0 = prevT = lastSample = lastPkt = 0;
        flow.reset();
      },
      tick(t) {
        if (!t0) t0 = prevT = t;
        const fi = Math.floor((t - t0) / 1800) % FIXES.length;
        FIXES.forEach((_, i) => $("robFix" + i).classList.toggle("pick", i === fi));
        const dt = Math.min(100, t - prevT);
        prevT = t;
        if (t - lastSample > 220) {
          lastSample = t;
          sample();
        }
        pump(t, dt);
        flow.tick(t);
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Agentic feedback loop"), h("h2", {}, letters("Research · Assign · "), letters("Observe", "l-grad"))),
        svg,
        evAt(
          CracktroDeck.evidence({
            kind: "yaml",
            title: "Real OTLP export",
            file: ".github/workflows/shared/otlp.md",
            first: 6,
            lines: [
              "observability:",
              "  otlp:",
              "    endpoint:",
              "      - url: ${{ secrets.GH_AW_OTEL_SENTRY_ENDPOINT }}",
              "        headers:",
              "          Authorization: ${{ secrets.GH_AW_OTEL_SENTRY_AUTHORIZATION }}",
              "      - url: ${{ secrets.GH_AW_OTEL_GRAFANA_ENDPOINT }}",
              "        headers:",
              "          Authorization: ${{ secrets.GH_AW_OTEL_GRAFANA_AUTHORIZATION }}",
            ],
            mark: [7, 8],
            note: "The shared OTLP import, which the deep research workflow imports, exports each run's telemetry to Sentry and Grafana; the collector card's numbers are simulated.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/shared/otlp.md?plain=1#L6-L14",
          }),
          1144,
          88
        ),
        evAt(
          CracktroDeck.evidence({
            kind: "yaml",
            title: "Real benchmark history",
            file: ".github/workflows/daily-cli-performance.md",
            first: 45,
            lines: [
              "tools:",
              "  cli-proxy: true",
              "  repo-memory:",
              "    branch-name: memory/cli-performance",
              '    description: "Historical CLI compilation performance benchmark results"',
              '    file-glob: ["*.json", "*.jsonl", "*.txt"]',
              "    max-file-size: 131072  # 128KB — bounded to limit context size",
            ],
            mark: [47, 48, 49],
            note: "The measured loop observes the CLI itself: daily-cli-performance keeps its benchmark history in repo memory; the server fleet drawn here is simulated.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-cli-performance.md?plain=1#L45-L51",
          }),
          1648,
          424
        )
      ),
    };
  },
});
