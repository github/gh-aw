window.CracktroDeck.slide({
  id: "distributed-tracing",
  scope: true,
  build: ({ endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, xStage, xSvg }) => {
    // Distributed tracing: a synthetic triage run dispatches fixes to two other repositories; aw_context carries the
    // trace id, parent span and episode, each child records its caller's hop, a rerun becomes a new hop, and gh-aw.aic
    // from every hop adds up to one number
    resetIndex();
    const BLUE = "#4493f8",
      SKY = "#79c0ff",
      ORANGE = "#ffa657",
      ODARK = "#db6d28";
    let g = [];
    // repository lanes
    [
      [120, "octo-org/ops", "triage.lock.yml", 0],
      [290, "octo-org/api", "fix.lock.yml", 2],
      [462, "octo-org/web", "fix.lock.yml", 2],
    ].forEach(([y, repo, wf, s]) => (g = [g, svgElement("g", { "data-s": String(s) }, svgElement("text", { class: "t", x: "0", y: String(y - 4) }, repo), svgElement("text", { x: "0", y: String(y + 26) }, wf))]));
    [205, 375].forEach(y => (g = [g, svgElement("path", { d: "M0 " + String(y) + " H1262", style: "stroke:#30363d;stroke-width:1.5" })]));
    // step 5: the episode that groups every hop
    g = [
      g,
      svgElement(
        "g",
        { "data-s": "5", style: "--hc:" + String(BLUE) },
        svgElement("rect", { x: "262", y: "36", width: "1000", height: "596", rx: "18", fill: String(BLUE) + "0a", stroke: String(BLUE), "stroke-width": "2", "stroke-dasharray": "12 10" }),
        svgElement("text", { class: "k", x: "1242", y: "68", "text-anchor": "end", style: "fill:" + String(BLUE) }, "episode 8812-1")
      ),
    ];
    // hop bars: [x, y, width, colour, label, aic, step]
    const bar = (x, y, w, c, label, aic, s) =>
      svgElement(
        "g",
        { "data-s": String(s), style: "--hc:" + String(c) },
        svgElement("rect", { x: String(x), y: String(y), width: String(w), height: "64", rx: "10", fill: "#161b22", stroke: String(c), "stroke-width": "2.5" }),
        svgElement("rect", { x: String(x), y: String(y), width: String(w), height: "64", rx: "10", fill: String(c) + "22" }),
        svgElement("text", { class: "m", x: String(x + 16), y: String(y + 39) }, label),
        svgElement("text", { class: "m", x: String(x + w), y: String(y - 12), "text-anchor": "end", style: "fill:" + String(c) }, "aic ", aic)
      );
    // step 0: the root run starts the trace
    g = [g, bar(290, 88, 410, BLUE, "hop 8812-1 · root", "3.4", 0)];
    g = [g, svgElement("g", { "data-s": "0", style: "--hc:" + String(BLUE) }, svgElement("text", { class: "m", x: "290", y: "182", style: "fill:" + String(BLUE) }, "trace 4bf9…e2c1"))];
    // step 1: dispatch_workflow carries aw_context to two other repositories
    g = [g, svgElement("path", { class: "ln dash", "data-s": "1", "data-p": "2", "data-c": String(BLUE), d: "M700 120 C736 120 724 290 760 290", style: "stroke:" + String(BLUE) })];
    g = [g, svgElement("path", { class: "ln dash", "data-s": "1", "data-p": "2", "data-c": String(BLUE), d: "M700 120 C744 120 716 462 760 462", style: "stroke:" + String(BLUE) })];
    g = [
      g,
      svgElement(
        "g",
        { "data-s": "1", style: "--hc:" + String(BLUE) },
        svgElement("text", { class: "m", x: "780", y: "160", style: "fill:" + String(BLUE) }, "dispatch_workflow → aw_context"),
        svgElement("text", { x: "780", y: "188" }, "trace id · parent span · episode")
      ),
    ];
    // step 2: each child continues the trace and names its caller's hop
    g = [g, bar(760, 258, 420, SKY, "hop 9034-1", "2.1", 2)];
    g = [g, svgElement("g", { "data-s": "2" }, svgElement("text", { x: "760", y: "350" }, "↳ parent 8812-1"))];
    g = [g, bar(760, 430, 220, SKY, "hop 9035-1", "1.8", 2)];
    g = [g, svgElement("g", { "data-s": "2", "data-e": "3" }, svgElement("text", { x: "760", y: "522" }, "↳ parent 8812-1"))];
    // step 3: attempt 1 times out
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "3", style: "--hc:" + String(ODARK) },
        svgElement("rect", { x: "760", y: "430", width: "220", height: "64", rx: "10", fill: "#1c140e", stroke: String(ODARK), "stroke-width": "2.5", "stroke-dasharray": "10 7" }),
        svgElement("text", { class: "m", x: "776", y: "469", style: "fill:" + String(ORANGE) }, "hop 9035-1"),
        svgElement("text", { x: "760", y: "522" }, "↳ parent 8812-1"),
        svgElement(
          "g",
          { transform: "rotate(-5 870 578)" },
          svgElement("rect", { x: "770", y: "552", width: "200", height: "52", rx: "8", fill: "#0d1117", stroke: String(ODARK), "stroke-width": "3", "stroke-dasharray": "10 6" }),
          svgElement("text", { class: "k", x: "870", y: "585", "text-anchor": "middle", style: "fill:" + String(ORANGE) + ";font-size:19px" }, "✗ timed out")
        )
      ),
    ];
    // step 4: the rerun is attempt 2, a new hop under the same caller
    g = [g, svgElement("path", { class: "ln", "data-s": "4", "data-p": "4", "data-c": String(SKY), d: "M980 462 H1030", style: "stroke:" + String(SKY) })];
    g = [g, bar(1030, 430, 220, SKY, "rerun · 9035-2", "1.2", 4)];
    g = [g, svgElement("g", { "data-s": "4" }, svgElement("text", { x: "1030", y: "522" }, "↳ parent 8812-1"), svgElement("text", { x: "1030", y: "548" }, "attempt 2"))];
    // steps 6–7: gh-aw.aic from every hop rolls up to one number
    const R = 1300;
    g = [
      g,
      [
        startGroup(svgElement("g", { "data-s": "6", style: "--hc:" + String(BLUE) })),
        svgElement("rect", { class: "card", x: String(R), y: "36", width: "400", height: "596", rx: "16", style: "stroke:" + String(BLUE) + ";stroke-width:2" }),
        svgElement("text", { class: "k", x: String(R + 28), y: "78", style: "fill:" + String(BLUE) }, "gh-aw.aic by hop"),
      ],
    ];
    [
      ["8812-1 · ops", "3.4", "#e6edf3"],
      ["9034-1 · api", "2.1", "#e6edf3"],
      ["9035-1 · web ✗", "1.8", ORANGE],
      ["9035-2 · web ↻", "1.2", "#e6edf3"],
    ].forEach(
      ([k, v, c], i) =>
        (g = [
          g,
          [
            svgElement("text", { class: "m", x: String(R + 28), y: String(128 + i * 40), style: "fill:" + String(c) }, k),
            svgElement("text", { class: "m", x: String(R + 372), y: String(128 + i * 40), "text-anchor": "end", style: "fill:" + String(c) }, v),
          ],
        ])
    );
    g = [g, [svgElement("path", { d: "M" + String(R + 28) + " 270 H" + String(R + 372), style: "stroke:#3d444d;stroke-width:1.5" }), endGroup]];
    [
      [700, 76, 122],
      [1180, 246, 162],
      [980, 418, 202],
      [1250, 418, 242],
    ].forEach(
      ([x, y, ty]) =>
        (g = [
          g,
          svgElement("path", {
            "data-p": "6",
            "data-c": String(BLUE),
            d: "M" + String(x) + " " + String(y) + " C" + String(x + 60) + " " + String(y - 40) + " " + String(R - 40) + " " + String(ty) + " " + String(R + 20) + " " + String(ty - 6),
            fill: "none",
            stroke: "none",
          }),
        ])
    );
    g = [
      g,
      svgElement(
        "g",
        { "data-s": "7", style: "--hc:" + String(BLUE) },
        svgElement("text", { class: "big", x: String(R + 24), y: "388" }, "8.5"),
        svgElement("text", { class: "t", x: String(R + 186), y: "388" }, "aic"),
        svgElement("text", { class: "m", x: String(R + 28), y: "442", style: "fill:#f0f6fc" }, "one trace · 4 hops"),
        svgElement("text", { x: String(R + 28), y: "476" }, "3 repositories, 1 rerun"),
        svgElement("text", { x: String(R + 28), y: "540" }, "missing cost is unknown,"),
        svgElement("text", { x: String(R + 28), y: "566" }, "never zero")
      ),
    ];
    const svg = xSvg(g);
    svg.setAttribute("role", "img");
    svg.setAttribute(
      "aria-label",
      "Illustrative trace across three repositories. A synthetic triage run in octo-org/ops, hop 8812-1, starts trace 4bf9…e2c1 and dispatches fix workflows to octo-org/api and octo-org/web; aw_context carries the trace id, parent span and episode. Each child records parent hop 8812-1. The web run times out on attempt 1; its rerun is attempt 2, a new hop 9035-2 with the same parent, inside episode 8812-1. The gh-aw.aic values of the four hops, 3.4, 2.1, 1.8 and 1.2, add up to 8.5 AI credits; missing cost is unknown, never zero."
    );
    const stage = xStage(svg, 8, 1100, 5200, k => (k === 3 ? sfx.block(true) : k === 1 || k === 4 ? sfx.route(k === 1 ? 1 : 2) : sfx.pop(k)));
    const el = h(
      "section",
      { class: "slide dtr" },
      h(
        "div",
        { class: "slide-head" },
        h("div", { class: "kicker" }, "ILLUSTRATIVE · synthetic trace"),
        h("h2", {}, letters("One trace id", "l-grad"), letters(" follows a task "), h("br"), letters("across three repositories and a rerun"))
      ),
      svg,
      h(
        "div",
        { class: "xcap" },
        h("b", {}, "Carried by dispatch:"),
        h("span", {}, "trace id"),
        h("span", {}, "parent span"),
        h("span", {}, "episode id"),
        h("b", {}, "Recorded per hop:"),
        h("span", {}, "hop.id = run-attempt"),
        h("span", {}, "hop.parent_id"),
        h("span", {}, "gh-aw.aic")
      )
    );
    return {
      id: "distributed-tracing",
      group: "enterprise",
      evidence: {
        kind: "markdown",
        title: "Episode and hop attributes",
        file: "docs/src/content/docs/reference/open-telemetry-attributes.mdx",
        first: 238,
        lines: [
          "    <tr><td><code>gh-aw.episode.id</code></td><td>Episode identifier used to roll up related runs.</td></tr>",
          "    <tr><td><code>gh-aw.episode.kind</code></td><td>Episode kind such as <code>run</code> or <code>workflow_call</code>.</td></tr>",
          "    <tr><td><code>gh-aw.hop.id</code></td><td>Current hop identifier within an episode.</td></tr>",
          "    <tr><td><code>gh-aw.hop.parent_id</code></td><td>Immediate caller's hop identifier when nested; omitted for root hops.</td></tr>",
          "    <tr><td><code>gh-aw.workflow_call.id</code></td><td>Current workflow-call hop identifier.</td></tr>",
          "    <tr><td><code>gh-aw.workflow_call.parent_id</code></td><td>Legacy alias of <code>gh-aw.hop.parent_id</code>.</td></tr>",
          "    <tr><td><code>gh-aw.origin.event</code></td><td>Original triggering event for the root execution.</td></tr>",
          "    <tr><td><code>gh-aw.root.repo</code></td><td>Root repository for the episode.</td></tr>",
        ],
        mark: [238, 240, 241],
        note: "The OpenTelemetry attributes reference records one episode id across hops, a hop id per run attempt and the immediate caller's hop as its parent.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/reference/open-telemetry-attributes.mdx?plain=1#L238-L245",
      },
      notes:
        "What: An illustrative, synthetic trace; run ids, hop ids and credits are made up. Every job in a run shares one trace id. When the triage run's dispatch_workflow safe output starts fix workflows in two other repositories (cross-repository dispatch needs allowed-repos), the aw_context input carries the trace id, the dispatching job's setup span id and the episode id, so each child's spans join the same trace and nest under that span. Each hop id is the run id plus its run attempt, and gh-aw.hop.parent_id names the immediate caller. Rerunning the timed-out web run reuses its inputs, so attempt 2 is a new hop with the same parent, in the same episode. Each cost-owning job records gh-aw.aic once; summing it over the trace gives one number.\nWhy: Multi-repository agent work otherwise looks like unrelated runs, and per-run dashboards miss the rerun. Caveat: correlation uses the shared trace id and episode attributes, not OTLP span links; deduplicate mirrored spans by trace and span id, and treat missing cost as unknown, not zero.\nWhen: Once workflows dispatch other workflows, especially across repositories.",
      enter: () => stage.enter(),
      tick: t => stage.tick(t),
      still: () => stage.still(),
      el,
    };
  },
});
