window.CracktroDeck.slide({
  id: "query-ask-grow",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, withPrompt }) => {
    // Query → Ask → Grow: how OpenTelemetry was built; an expert DevOps agent read live spans through the Sentry and Grafana MCP servers, asked whether they held enough data, and filed one gap a day
    resetIndex();
    const VW = 1700,
      VH = 680;
    const ico = aw.icon;
    const box = (id, x, y, icon, o = {}) => aw.box({ id, x, y, icon, evidence: o.evidence });
    const agent = (id, x, y, name, sub, o = {}) => [
      aw.agent({ id, x, y, evidence: o.evidence }),
      [svgElement("text", { class: "rao-h", x: String(x), y: String(y + 66), "text-anchor": "middle" }, name), sub ? svgElement("text", { class: "rao-sub", x: String(x), y: String(y + 90), "text-anchor": "middle" }, sub) : ""],
    ];
    // [attribute, DevOps question it unblocks, already visible in Grafana before the fix]
    const ROWS = [
      ["service.version", "Which release broke it?", 0],
      ["github.run_id", "Which run emitted this span?", 0],
      ["exception events", "Why did this run fail?", 0],
      ["gh-aw.job.agent span", "How slow is the AI step?", 0],
      ["gen_ai.usage.*", "What did this run cost?", 0],
      ["deployment.environment", "Is staging or prod failing?", 1],
    ];
    // Measured: every [otel-advisor] / [grafana-otel-advisor] issue, as day offset from 5 Apr 2026,
    // s = Sentry advisor, g = Grafana advisor, m = closed by a merged PR, x = closed as not planned.
    const DAYS = (
      "0sm 0sm 0sm 0sm 0sm 0sm 0sm 0sm 0sm 1sm 2sm 4sm 5sm 6sm 7sm 7sm 8sm 9sm 10sm 11sm 12sm 14sm 15sm 16sm 17sm 18sm 19sm 20sm 21sm 22sx " +
      "23sm 24sm 27sm 28sm 29sx 29gm 29gm 30gm 30gx 30sm 31gm 31sx 31sm 32sx 33gm 33sm 34gm 34sm 35gm 35sm 36gx 36sx 37gx 37sm 38gm 38sm " +
      "40gx 40sm 41gm 41sm 42gm 42sm 43gm 43sm 44gm 44sm 45gx 45sx 45sx 45sx 47sm 48sm 49sm 50sm 51sm 52sx 53sx 54sx 55sx 56sx 57sx 58sx " +
      "59sx 60sx 61sx 62sx 63sx 64sx 65sx"
    )
      .split(" ")
      .map(s => [+s.slice(0, -2), s.at(-2), s.at(-1)]);
    // [edge id, path, color, label, lx, ly, anchor]
    const EDGES = [
      ["qS", "M472 175 C540 175 540 222 602 226", "p", ["Sentry MCP"], 538, 150, "middle"],
      ["qG", "M472 300 C540 300 540 248 602 244", "o", ["Grafana MCP"], 548, 372, "middle"],
      ["eAsk", "M676 235 H736", "p", ["asks"], 706, 218, "middle"],
      ["eIssue", "M1182 235 H1264", "p", ["files", "1 issue"], 1223, 192, "middle"],
      ["eAssign", "M1340 235 H1418", "p", ["assigns"], 1380, 218, "middle"],
      ["ePR", "M1492 235 H1580", "b", ["PR"], 1536, 218, "middle"],
      ["eExp", "M1620 271 V412 H245 V396", "b", ["merged · the next run exports richer spans over OTLP"], 930, 400, "middle"],
    ];
    const STEPS = ["qS", "eAsk", "eIssue", "eAssign", "ePR", "eExp"];
    const LANE = [0, 1, 2, 2, 2, 2];
    let g = svgElement("defs", {}, ...deckChildren("\n      ", aw.arrow("otgP", "#ab7df8"), "\n      ", aw.arrow("otgO", "#f0883e"), "\n      ", aw.arrow("otgB", "#4493f8")));
    g = [g, svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(VW), height: "60" })];
    [
      [0, 700, "QUERY"],
      [700, 1220, "ASK"],
      [1220, VW, "GROW"],
    ].forEach(([x0, x1, t], i) => {
      g = [g, svgElement("text", { class: "fm-lane-t mra-lane", id: "otgLane" + String(i), x: String((x0 + x1) / 2), y: "40" }, t)];
      if (x0) g = [g, svgElement("line", { class: "fm-div", x1: String(x0), y1: "0", x2: String(x0), y2: "428" })];
    });
    for (const [id, d, c, lab, lx, ly, an] of EDGES) {
      g = [g, svgElement("path", { class: "fm-wire " + String(c), id: String(id), d: String(d), "marker-end": "url(#otg" + String(c.toUpperCase()) + ")" })];
      g = [g, svgElement("text", { class: "mra-l " + String(c), x: String(lx), y: String(ly), "text-anchor": String(an) }, ...deckChildren(lab.map((l, k) => svgElement("tspan", { x: String(lx), dy: String(k ? 26 : 0) }, l))))];
    }
    // live spans as the two backends see them
    g = [
      g,
      [
        startGroup(svgElement("g", { id: "otgTable" })),
        svgElement("rect", { class: "rao-card on", x: "20", y: "80", width: "452", height: "312", rx: "14", style: "--rc:#ab7df8" }),
        "\n      ",
        svgElement("text", { class: "rao-h", x: "40", y: "114" }, "live gh-aw spans"),
        "\n      ",
        svgElement("text", { class: "rao-k", x: "40", y: "146" }, "attribute"),
        svgElement("text", { class: "rao-k", x: "350", y: "146", "text-anchor": "middle" }, "Sentry"),
        svgElement("text", { class: "rao-k", x: "430", y: "146", "text-anchor": "middle" }, "Grafana"),
      ],
    ];
    ROWS.forEach(([a], i) => {
      const y = 186 + i * 36;
      g = [
        g,
        [
          svgElement("rect", { class: "otg-row", id: "otgRow" + String(i), x: "30", y: String(y - 24), width: "432", height: "34", rx: "6" }),
          "\n        ",
          svgElement("text", { class: "otg-a", x: "40", y: String(y) }, a),
          svgElement("text", { class: "otg-c", id: "otgS" + String(i), x: "350", y: String(y) }),
          svgElement("text", { class: "otg-c", id: "otgG" + String(i), x: "430", y: String(y) }),
        ],
      ];
    });
    g = [g, endGroup];
    g = [
      g,
      agent("otgAdv", 640, 235, "OTel Advisor", "DevOps expert", {
        evidence: {
          kind: "markdown",
          title: "Real OTel advisor",
          file: ".github/workflows/daily-otel-instrumentation-advisor.md",
          first: 35,
          lines: [
            "  - shared/mcp/sentry.md",
            "  - shared/mcp/grafana.md",
            "  - shared/otel-queries.md",
            "  - shared/otlp.md",
            "---",
            "",
            "# Daily OTel Instrumentation Advisor",
            "",
            "You are a senior DevOps engineer specializing in observability and OpenTelemetry (OTel) instrumentation. Your job is to review the JavaScript OpenTelemetry instrumentation in this repository, identify the **single most impactful improvement**, and create a GitHub issue with a concrete implementation plan.",
          ],
          mark: [35, 36, 43],
          note: "The retired advisor imported the Sentry and Grafana MCP servers and was prompted as a senior DevOps engineer hunting the single most impactful gap.",
          href: "https://github.com/github/gh-aw/blob/60f2c075c10ca57d2a6111b285228b24d516480d/.github/workflows/daily-otel-instrumentation-advisor.md?plain=1#L35-L43",
        },
      }),
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "fm-task", id: "otgAsk" },
        svgElement("rect", { class: "rao-card on", id: "otgAskCard", x: "740", y: "120", width: "442", height: "230", rx: "14", style: "--rc:#d29922" }),
        "\n      ",
        svgElement("text", { class: "rao-k", x: "762", y: "160" }, "can these spans answer:"),
        "\n      ",
        svgElement("text", { class: "otg-q", id: "otgQ", x: "762", y: "206" }),
        "\n      ",
        svgElement("line", { class: "fm-div", x1: "756", y1: "230", x2: "1166", y2: "230" }),
        "\n      ",
        svgElement("text", { class: "otg-v", id: "otgV", x: "762", y: "274" }),
        "\n      ",
        svgElement("text", { class: "otg-m", id: "otgM", x: "762", y: "310" })
      ),
    ];
    g = [
      g,
      [
        [
          box("otgIssue", 1304, 235, "issue", {
            evidence: {
              kind: "yaml",
              title: "Real one-issue output",
              file: ".github/workflows/daily-otel-instrumentation-advisor.md",
              first: 20,
              lines: ["safe-outputs:", "  create-issue:", "    expires: 7d", '    title-prefix: "[otel-advisor] "', "    labels: [observability, developer-experience, automated-analysis]", "    max: 1", "    close-older-issues: true"],
              mark: [21, 25, 26],
              note: "Each daily run could file at most one [otel-advisor] issue and closed the older ones, so the backlog grew one gap at a time.",
              href: "https://github.com/github/gh-aw/blob/60f2c075c10ca57d2a6111b285228b24d516480d/.github/workflows/daily-otel-instrumentation-advisor.md?plain=1#L20-L26",
            },
          }),
          agent("otgCop", 1456, 235, "Copilot", "", {
            evidence: {
              kind: "pull",
              title: "Real Copilot pull request",
              file: "Pull request #32340 · OTel: emit `gen_ai.system` on setup and conclusion spans",
              outcome: "Merged · closes advisor issue #32327",
              first: 11,
              lines: [
                "- **Why is this valuable?**",
                "  - Enables provider-scoped lifecycle analytics (e.g., failure rate and p95 setup→conclusion latency) without losing non-agent span visibility.",
                "  - Aligns span attribution with OTel GenAI semantic conventions across all key job lifecycle spans.",
                "",
                "- **Implementation approach:**",
                "  - Reused existing `ENGINE_TO_SYSTEM_MAP` mapping in `send_otlp_span.cjs`.",
              ],
              mark: [12, 16],
              note: "A maintainer assigned the [otel-advisor] issue to Copilot, which shipped gen_ai.system on setup and conclusion spans in this merged pull request.",
              href: "https://github.com/github/gh-aw/pull/32340",
              source: {
                kind: "markdown",
                file: ".github/workflows/daily-otel-instrumentation-advisor.md",
                first: 178,
                lines: [
                  "- [ ] Identify the file(s) to modify",
                  "- [ ] Add the attribute / fix the behavior (reference the code snippet above)",
                  "- [ ] Update the corresponding test file (`*.test.cjs`) to assert the new attribute",
                  "- [ ] Run `make test-unit` (or `cd actions/setup/js && npx vitest run`) to confirm tests pass",
                  "- [ ] Run `make fmt` to ensure formatting",
                  "- [ ] Open a PR referencing this issue",
                ],
                mark: [179, 180, 183],
                note: "Every advisor issue ended with this checklist, ready for Copilot to add the attribute, test it and open a pull request.",
                href: "https://github.com/github/gh-aw/blob/60f2c075c10ca57d2a6111b285228b24d516480d/.github/workflows/daily-otel-instrumentation-advisor.md?plain=1#L178-L183",
              },
            },
          }),
        ],
        box("otgMerge", 1620, 235, "merge", {
          evidence: {
            kind: "markdown",
            title: "Real OTLP span export",
            file: ".github/aw/otel.md",
            first: 13,
            lines: [
              "gh-aw exports traces over OTLP/HTTP. Built-in spans identify job setup and conclusion; agent execution can have a dedicated agent span. Other spans may describe admission checks, work-queue operations, or tool calls. Span names and attributes are useful for grouping, but are not a promise that every workflow or engine emits every span.",
              "",
              "Conclusion spans can include `exception` events. When grader or evaluation data is available, spans can include `grader.result` and `eval.result` events. Session logs are an opt-in signal using the `gh-aw.session` scope; they are not included by default. gh-aw emits OTLP metrics only when `GH_AW_OTEL_METRICS` is `true`; the compiled workflow defaults it to `true` through `vars.GH_AW_OTEL_METRICS`. Metrics are exported to `/v1/metrics` and mirrored to `/tmp/gh-aw/otel-metrics.jsonl`. See [Metrics](#metrics).",
              "",
              "## Identity and measurements",
              "",
              "Resource attributes identify the service and workflow run, for example `service.name`, `service.version`, `github.repository`, `github.run_id`, `github.run_attempt`, and `github.workflow_ref`. Span attributes describe the job and measurements. Common families include:",
            ],
            mark: [13, 15, 19],
            note: "Merged fixes land in gh-aw's OTLP export, whose setup, agent and conclusion spans carry resource attributes such as service.version and github.run_id.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/otel.md?plain=1#L13-L19",
          },
        }),
      ],
    ];
    // measured timeline of the advisors' issues
    const X0 = 300,
      X1 = 1660,
      BY = 650,
      dx = (X1 - X0) / 65,
      seen = {};
    g = [
      g,
      [
        svgElement("line", { class: "fm-div", x1: "0", y1: "430", x2: String(VW), y2: "430" }),
        "\n      ",
        svgElement("text", { class: "rao-h", x: "20", y: "470" }, "Grown one gap a day"),
        svgElement("text", { class: "rao-sub", x: "20", y: "494" }, "measured · gh-aw issues"),
        "\n      ",
        svgElement("text", { class: "otg-n", id: "otgN", x: "20", y: "552" }, "0"),
        svgElement("text", { class: "rao-sub", id: "otgNl", x: "90", y: "552" }, "issues"),
        "\n      ",
        svgElement("circle", { class: "otg-d s on", cx: "28", cy: "578", r: "6" }),
        svgElement("text", { class: "rao-sub", x: "42", y: "583" }, "Sentry advisor"),
        "\n      ",
        svgElement("circle", { class: "otg-d g on", cx: "28", cy: "602", r: "6" }),
        svgElement("text", { class: "rao-sub", x: "42", y: "607" }, "Grafana advisor"),
        "\n      ",
        svgElement("circle", { class: "otg-d s x on", cx: "28", cy: "626", r: "6" }),
        svgElement("text", { class: "rao-sub", x: "42", y: "631" }, "not planned"),
        "\n      ",
        svgElement("text", { class: "rao-sub", x: "20", y: "660" }, "62 fixed by merged PRs"),
        "\n      ",
        svgElement("line", { class: "otg-mark", x1: String(X0 + 29 * dx), y1: "480", x2: String(X0 + 29 * dx), y2: String(BY + 8) }),
        "\n      ",
        svgElement("text", { class: "otg-ax", x: String(X0 + 29 * dx + 8), y: "476" }, "4 May · Grafana advisor joins"),
        "\n      ",
        svgElement("line", { class: "otg-mark", x1: String(X0 + 52 * dx - dx / 2), y1: "480", x2: String(X0 + 52 * dx - dx / 2), y2: String(BY + 8) }),
        "\n      ",
        svgElement("text", { class: "otg-ax", x: String(X1), y: "476", "text-anchor": "end" }, "findings stop landing · retired 9 Jun"),
        "\n      ",
        svgElement("text", { class: "otg-ax", x: String(X0), y: "476" }, "5 Apr · Sentry advisor starts"),
        "\n      ",
        svgElement("line", { class: "fm-div", x1: String(X0 - 10), y1: String(BY + 10), x2: String(X1 + 10), y2: String(BY + 10) }),
        "\n      ",
        svgElement("text", { class: "otg-ax", x: String(X0), y: "676", "text-anchor": "middle" }, "Apr"),
        svgElement("text", { class: "otg-ax", x: String(X0 + 26 * dx), y: "676", "text-anchor": "middle" }, "May"),
        svgElement("text", { class: "otg-ax", x: String(X0 + 57 * dx), y: "676", "text-anchor": "middle" }, "Jun"),
      ],
    ];
    DAYS.forEach(([d, who, how], i) => {
      const k = (seen[d] = (seen[d] || 0) + 1) - 1;
      g = [g, svgElement("circle", { class: "otg-d " + String(who) + String(how === "x" ? " x" : ""), id: "otgD" + String(i), cx: String((X0 + d * dx).toFixed(1)), cy: String(BY - k * 14), r: "5.5" })];
    });
    g = [g, [svgElement("circle", { class: "fm-dot otg-dot", r: "8" }), svgElement("circle", { class: "fm-dot otg-dot", r: "8" })]];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg rpa-svg otg-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    // Show evidence for the custom SVG nodes: the live-span table and the ask card
    const tableEv = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real live-span sampler",
      file: ".github/workflows/daily-otel-instrumentation-advisor.md",
      first: 260,
      lines: [
        "You receive no arguments. Sample live telemetry from the last 24 hours and report attribute presence — do not recommend changes.",
        "",
        "1. **Sentry**: call `find_organizations`, then `find_projects`, then `search_events` with `dataset: spans` (fall back to `dataset: transactions` if empty). Take one `trace_id` and call `get_trace_details`.",
        "2. **Grafana**: use `list_datasources`, `tempo_traceql-search`, then `tempo_get-trace` on one trace ID.",
        "",
        "For each backend, return a markdown table with one row per attribute — `service.version`, `github.repository`, `github.event_name`, `github.run_id`, `deployment.environment` — and a Present/Absent column. Include the sampled `trace_id` and span `name`. If a backend returned no data, state whether it looks like ingestion delay, auth/config, or query limits. Report findings only.",
      ],
      mark: [262, 263, 265],
      note: "A sampler sub-agent queried live gh-aw spans through the Sentry and Grafana MCP servers and returned a per-backend attribute presence table.",
      href: "https://github.com/github/gh-aw/blob/60f2c075c10ca57d2a6111b285228b24d516480d/.github/workflows/daily-otel-instrumentation-advisor.md?plain=1#L260-L265",
    });
    tableEv.classList.add("ct-evb", "otg-evb-table");
    const askEv = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real DevOps questions",
      file: ".github/workflows/daily-otel-instrumentation-advisor.md",
      first: 83,
      lines: [
        "Using your expertise in OTel and DevOps observability, evaluate the instrumentation across these dimensions — and cross-reference each point against the **live Sentry and Grafana OTel data** collected in Step 2:",
        "",
        "1. **Span coverage** — Are all meaningful job phases instrumented (setup, agent execution, safe-outputs, conclusion)?",
        "2. **Attribute richness** — Do spans carry enough attributes to answer operational questions (engine type, workflow name, run ID, trigger event, conclusion status)?",
        "3. **Resource attributes** — Are standard OTel resource attributes populated (`service.version`, `deployment.environment`, `github.repository`, `github.run_id`)?",
        "4. **Error observability** — When a job fails, does the span carry the failure reason, not just the status code?",
      ],
      mark: [83, 86, 88],
      note: "The advisor asked whether the live spans could answer operational questions, such as why a job failed, before naming a gap.",
      href: "https://github.com/github/gh-aw/blob/60f2c075c10ca57d2a6111b285228b24d516480d/.github/workflows/daily-otel-instrumentation-advisor.md?plain=1#L83-L88",
    });
    askEv.classList.add("ct-evb", "otg-evb-ask");
    const $ = id => svg.querySelector("#" + id),
      [dotA, dotB] = svg.querySelectorAll(".otg-dot"),
      ease = u => (u < 0.5 ? 2 * u * u : 1 - (-2 * u + 2) ** 2 / 2);
    const STEP = 820,
      START = 900,
      R = ROWS.length,
      TOTAL = R * STEPS.length + 2,
      HOLD = 4200,
      CYC = START + TOTAL * STEP + HOLD;
    let t0 = 0,
      cyc = -1,
      popK = -1,
      shown = 0;
    const cell = (el, ok, flip) => {
      el.textContent = ok ? "✓" : "✗";
      el.setAttribute("class", `otg-c ${ok ? "yes" : "no"}`);
      if (flip) {
        void el.getBBox();
        el.classList.add("flip");
      }
    };
    const reset = () => {
      svg.querySelectorAll(".fm-task.on, .fm-out.on, .mra-lane.on, .otg-row.hot, .otg-d.on[id]").forEach(x => x.classList.remove("on", "hot"));
      ROWS.forEach(([, , gr], i) => {
        cell($("otgS" + i), 0);
        cell($("otgG" + i), gr);
      });
      $("otgQ").textContent = "waiting for spans…";
      $("otgV").textContent = $("otgM").textContent = "";
      shown = 0;
      $("otgN").textContent = "0";
    };
    const ask = r => {
      const done = r >= R,
        [a, q, gr] = ROWS[Math.min(r, R - 1)];
      $("otgQ").textContent = done ? "Can we run DevOps on this?" : q;
      $("otgV").textContent = done ? "✓ enough data" : "✗ not enough data";
      $("otgV").setAttribute("class", `otg-v ${done ? "yes" : "no"}`);
      $("otgM").textContent = done ? "every question above is answerable" : `missing${gr ? " in Sentry" : ""}: ${a}`;
      $("otgAskCard").style.setProperty("--rc", done ? "#3fb950" : "#d29922");
    };
    const arrive = (r, s) => {
      $("otgLane" + LANE[s]).classList.add("on");
      if (s === 0) {
        $("otgAdv").classList.add("on");
        svg.querySelectorAll(".otg-row.hot").forEach(x => x.classList.remove("hot"));
        if (r < R) $("otgRow" + r).classList.add("hot");
        ["otgIssue", "otgCop", "otgMerge"].forEach(id => $(id).classList.remove("on"));
      } else if (s === 1) {
        $("otgAsk").classList.add("on");
        ask(r);
        sfx.notify(r >= R);
      } else if (s === 2) $("otgIssue").classList.add("on");
      else if (s === 3) $("otgCop").classList.add("on");
      else if (s === 4) $("otgMerge").classList.add("on");
      else {
        cell($("otgS" + r), 1, 1);
        if (!ROWS[r][2]) cell($("otgG" + r), 1, 1);
        sfx.review();
      }
    };
    const grow = n => {
      for (; shown < n; shown++) $("otgD" + shown).classList.add("on");
      $("otgN").textContent = shown;
    };
    const move = (dot, p, f, col) => {
      const q = p.getPointAtLength(p.getTotalLength() * ease(Math.min(1, f / 0.8)));
      dot.style.opacity = 1;
      dot.setAttribute("cx", q.x);
      dot.setAttribute("cy", q.y);
      dot.setAttribute("fill", col);
      dot.style.color = col;
    };
    return withPrompt({
      group: "process",
      under: "improvers",
      notes:
        "What: The loop is illustrative; the timeline is measured from gh-aw's issues. After OpenTelemetry Protocol (OTLP) export landed on 4 April 2026, a daily OTel Instrumentation Advisor read gh-aw spans through the Sentry MCP server, and from 4 May a second through Grafana. Each run asked whether spans could answer operational questions, such as why a run failed or what it cost, and filed the single biggest gap as one issue for Copilot. Measured: 89 issues, 5 April to 9 June 2026; 62 closed by merged pull requests, 25 not planned.\nWhy: This feature grower pattern builds a feature in small, reviewable increments driven by real data. The advisors were retired once findings stopped landing.\nWhen: Use it when a feature's gaps show up in data an agent can query.",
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
          popK = -1;
          reset();
        }
        svg.querySelectorAll(".fm-wire.hot").forEach(w => w.classList.remove("hot"));
        const k = Math.floor((u - START) / STEP),
          f = ((u - START) % STEP) / STEP;
        grow(Math.round(DAYS.length * Math.max(0, Math.min(1, (u - START) / ((R * STEPS.length - 1) * STEP)))));
        if (u < START || k >= TOTAL) {
          dotA.style.opacity = dotB.style.opacity = 0;
          return;
        }
        const r = Math.floor(k / STEPS.length),
          s = k % STEPS.length,
          p = $(STEPS[s]);
        p.classList.add("hot");
        if (dotA.style.opacity !== "1") sfx.pop(0);
        move(dotA, p, f, s === 0 ? "#ab7df8" : p.classList.contains("b") ? "#4493f8" : "#ab7df8");
        if (s === 0) {
          $("qG").classList.add("hot");
          move(dotB, $("qG"), f, "#f0883e");
        } else dotB.style.opacity = 0;
        if (f >= 0.8 && popK !== k) {
          popK = k;
          sfx.pop(k);
          arrive(r, s);
        }
      },
      el: h("section", { class: "slide" }, h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "How OpenTelemetry was built"), h("h2", {}, letters("Query · Ask · "), letters("Grow", "l-grad"))), svg, tableEv, askEv),
    });
  },
});
