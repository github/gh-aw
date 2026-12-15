window.CracktroDeck.slide({
  id: "opentelemetry",
  scope: true,
  build: ({ endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, xSvg }) => {
    // OpenTelemetry: synthetic runs record spans locally; one frontmatter block, then one organisation default, streams
    // them over OTLP/HTTP into the collector you run, where credits are charted and alerted on; an outage never fails a run
    resetIndex();
    const BLUE = "#4493f8",
      ORANGE = "#ffa657",
      GREY = "#656c76";
    // [workflow, step it starts exporting (Infinity: never), config source once exporting, AI credits]
    const RUNS = [
      ["triage.lock.yml", 1, "frontmatter endpoint", 3.4],
      ["docs-fixer.lock.yml", 2, "org default", 9.6],
      ["ci-doctor.lock.yml", 2, "org default", 2.2],
      ["release-notes.lock.yml", Infinity, "otlp: false · opted out", 0],
    ];
    const rowY = i => 150 + i * 106,
      CX = 940,
      CY = 300,
      EDGE = 900;
    const CONFIG = [
      ["no observability config", "spans stay in the run, mirrored to otel.jsonl"],
      ["triage.md · observability.otlp.endpoint", "url and Authorization header from secrets"],
      ["org GH_AW_DEFAULT_OTLP_ENDPOINT + GH_AW_DEFAULT_OTLP_HEADERS", "every workflow without its own config · otlp: false opts out"],
      ["collector unreachable", "export error logged · otel.jsonl kept · run conclusion unchanged"],
    ];
    const SAY = [
      "Every run already records spans, but they stay inside the run.",
      "One frontmatter block sends a workflow's traces to your collector.",
      "One organization default turns it on for every workflow that hasn't opted out.",
      "Collector down? The export fails quietly and the run still succeeds.",
    ];
    const ALT = [
      "Illustrative: four workflow runs record spans locally in otel.jsonl; nothing leaves GitHub Actions.",
      "Illustrative: triage sets an OTLP endpoint in frontmatter, so only its spans cross into your collector, which charts 3.4 AI credits.",
      "Illustrative: an organization default endpoint streams every workflow except one that opted out; your collector charts credits and alerts on docs-fixer at 9.6, over a threshold of 8.",
      "Illustrative: your collector is unreachable; spans stop at your boundary, the export error is logged, and every run still shows succeeded.",
    ];
    let g = svgElement("text", { class: "k", x: "1700", y: "14", "text-anchor": "end" }, "illustrative · synthetic runs and credits");
    // GitHub Actions side
    g = [g, [svgElement("rect", { class: "card", x: "0", y: "40", width: "640", height: "520", rx: "16" }), svgElement("text", { class: "k", x: "28", y: "80", style: "fill:" + String(BLUE) }, "github actions · your runs")]];
    RUNS.forEach(([name], i) => {
      const y = rowY(i);
      g = [g, [startGroup(svgElement("g", { class: "otx-row", "data-i": String(i) })), svgElement("rect", { class: "card", x: "20", y: String(y - 44), width: "600", height: "88", rx: "12" })]];
      g = [g, svgElement("text", { class: "m", x: "44", y: String(y - 8), style: "fill:#f0f6fc" }, name)];
      g = [g, [svgElement("text", { class: "otx-ok", x: "44", y: String(y + 24) }, "✓ succeeded"), svgElement("text", { class: "otx-src", x: "200", y: String(y + 24) })]];
      g = [
        g,
        [
          svgElement("path", { class: "ln otx-loc", d: "M392 " + String(y) + " H466" }),
          svgElement("rect", { class: "otx-chip", x: "466", y: String(y - 20), width: "138", height: "40", rx: "8" }),
          svgElement("text", { class: "otx-chipt", x: "535", y: String(y + 6), "text-anchor": "middle" }, "otel.jsonl"),
          endGroup,
        ],
      ];
    });
    // your boundary: collector, chart and alert
    g = [
      g,
      [svgElement("rect", { class: "card otx-mine", x: String(EDGE), y: "40", width: "800", height: "520", rx: "16" }), svgElement("text", { class: "k", x: String(EDGE + 28), y: "80", style: "fill:" + String(BLUE) }, "your boundary")],
    ];
    RUNS.forEach((_, i) => {
      const y = rowY(i);
      g = [g, svgElement("path", { class: "ln otx-way", "data-i": String(i), d: "M604 " + String(y) + " C760 " + String(y) + " 780 " + String(CY) + " " + String(CX) + " " + String(CY) })];
    });
    g = [g, svgElement("text", { class: "otx-wire", x: String(EDGE - 20), y: "580", "text-anchor": "end" }, "OTLP/HTTP · JSON")];
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "otx-col" })),
        svgElement("rect", { class: "otx-colb", x: String(CX), y: String(CY - 80), width: "300", height: "160", rx: "14" }),
        svgElement("text", { class: "t", x: String(CX + 24), y: String(CY - 30) }, "your collector"),
        svgElement("text", { x: String(CX + 24), y: String(CY + 2) }, "OTLP receiver"),
      ],
    ];
    g = [
      g,
      [
        svgElement("text", { class: "otx-v m", "data-f": "1", "data-t": "3", x: String(CX + 24), y: String(CY + 50) }, "headers ••••• masked"),
        svgElement("text", { class: "otx-v otx-down", "data-f": "3", x: String(CX + 24), y: String(CY + 50) }, "✗ unreachable"),
        endGroup,
      ],
    ];
    g = [g, [svgElement("path", { class: "ln otx-out", d: "M" + String(CX + 300) + " " + String(CY) + " H1262 V190 H1288" }), svgElement("path", { class: "ln otx-out", d: "M1262 " + String(CY) + " V425 H1288" })]];
    // AI credits per workflow, in your backend
    const BX = 1450,
      PER = 200 / 12,
      LIM = BX + 8 * PER;
    g = [g, [svgElement("rect", { class: "card", x: "1288", y: "70", width: "392", height: "262", rx: "14" }), svgElement("text", { class: "k", x: "1312", y: "106", style: "fill:" + String(BLUE) }, "ai credits per run")]];
    g = [
      g,
      svgElement(
        "g",
        { class: "otx-v", "data-f": "2" },
        svgElement("path", { class: "ln dash", d: "M" + String(LIM) + " 122 V316", style: "stroke:" + String(ORANGE) + ";stroke-width:2" }),
        svgElement("text", { x: String(LIM), y: "106", "text-anchor": "middle", style: "fill:" + String(ORANGE) + ";font-size:14px" }, "alert ≥ 8")
      ),
    ];
    RUNS.forEach(([name, from, , aic], i) => {
      const y = 150 + i * 44,
        short = name.replace(".lock.yml", "");
      g = [g, svgElement("text", { x: "1312", y: String(y + 6), style: "font-size:15px" }, short)];
      if (from === Infinity) g = [g, svgElement("text", { class: "otx-v", "data-f": "2", x: String(BX), y: String(y + 6), style: "font-size:15px" }, "not exported")];
      else
        g = [
          g,
          svgElement(
            "g",
            { class: "otx-v", "data-f": String(from) },
            svgElement("rect", { class: "otx-bar", x: String(BX), y: String(y - 12), width: String(aic * PER), height: "22", rx: "4", fill: String(aic > 8 ? ORANGE : BLUE) }),
            svgElement("text", { class: "m", x: String(BX + aic * PER + 8), y: String(y + 6), style: "font-size:15px" }, aic)
          ),
        ];
    });
    g = [g, svgElement("text", { class: "otx-v", "data-t": "1", x: String(BX), y: "156", style: "font-size:15px" }, "no data yet")];
    g = [g, svgElement("rect", { class: "card otx-alert", x: "1288", y: "370", width: "392", height: "110", rx: "14" })];
    g = [g, svgElement("text", { class: "otx-v", "data-t": "2", x: "1312", y: "432", style: "font-size:15px" }, "alerts · none yet")];
    g = [
      g,
      svgElement(
        "g",
        { class: "otx-v", "data-f": "2" },
        svgElement("text", { class: "m", x: "1312", y: "414", style: "fill:" + String(ORANGE) + ";font-weight:700" }, "▲ alert · docs-fixer"),
        svgElement("text", { x: "1312", y: "448" }, "9.6 credits in one run, over 8")
      ),
    ];
    // config in force at this step
    g = [g, [svgElement("rect", { class: "card", x: "0", y: "596", width: "1700", height: "96", rx: "14" }), svgElement("text", { class: "k", x: "28", y: "632", style: "fill:" + String(BLUE) }, "config")]];
    g = [g, [svgElement("text", { class: "m otx-cfg", x: "28", y: "670", style: "fill:#f0f6fc" }), svgElement("text", { class: "otx-cfg2", x: "1672", y: "670", "text-anchor": "end" })]];
    const svg = xSvg(g);
    svg.setAttribute("role", "img");
    // marks where an outage stops each exporting run's packets: the edge of your boundary
    const ways = [...svg.querySelectorAll(".otx-way")].map(p => {
      const i = +p.dataset.i;
      return { p, i, len: 0, cut: 0, dots: [0, 1, 2].map(() => svg.appendChild(document.createElementNS("http://www.w3.org/2000/svg", "circle"))) };
    });
    const locs = [...svg.querySelectorAll(".otx-loc")].map((p, i) => ({ p, i, len: 0, dot: svg.appendChild(document.createElementNS("http://www.w3.org/2000/svg", "circle")) }));
    [...ways.flatMap(w => w.dots), ...locs.map(l => l.dot)].forEach(c => {
      c.setAttribute("r", 8);
      c.setAttribute("class", "otx-pk");
    });
    const xs = RUNS.map((_, i) =>
      svg.appendChild(
        Object.assign(document.createElementNS("http://www.w3.org/2000/svg", "text"), {
          textContent: "✗",
        })
      )
    );
    xs.forEach(x => {
      x.setAttribute("class", "otx-x");
      x.setAttribute("text-anchor", "middle");
    });
    const rows = [...svg.querySelectorAll(".otx-row")],
      vis = [...svg.querySelectorAll(".otx-v")],
      cfg = svg.querySelector(".otx-cfg"),
      cfg2 = svg.querySelector(".otx-cfg2"),
      say = h("p", { class: "otx-say" });
    let step = 0;
    const exporting = (i, k) => k >= RUNS[i][1];
    const set = k => {
      step = k;
      el.dataset.step = k;
      vis.forEach(v => {
        const f = v.dataset.f === undefined ? 0 : +v.dataset.f,
          t = v.dataset.t === undefined ? Infinity : +v.dataset.t;
        v.classList.toggle("on", f <= k && k < t);
      });
      rows.forEach((r, i) => {
        const live = exporting(i, k),
          out = RUNS[i][1] === Infinity && k >= 2;
        r.classList.toggle("live", live);
        r.querySelector(".otx-src").textContent = live ? (k === 3 ? "· export failed · logged" : `· ${RUNS[i][2]}`) : out ? `· ${RUNS[i][2]}` : "· local only";
      });
      ways.forEach(w => {
        const live = exporting(w.i, k);
        w.p.classList.toggle("live", live && k < 3);
        w.p.classList.toggle("cut", live && k === 3);
        xs[w.i].style.opacity = live && k === 3 ? 1 : 0;
      });
      cfg.textContent = CONFIG[k][0];
      cfg2.textContent = CONFIG[k][1];
      say.textContent = SAY[k];
      svg.setAttribute("aria-label", ALT[k]);
      if (CracktroDeck.reducedMotion() || !el.classList.contains("active")) clear();
    };
    const clear = () => [...ways.flatMap(w => w.dots), ...locs.map(l => l.dot)].forEach(c => (c.style.opacity = 0));
    const at = (o, u) => {
      o.len ||= o.p.getTotalLength();
      return o.p.getPointAtLength(u * o.len);
    };
    const el = h(
      "section",
      { class: "slide otx" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Observability · OpenTelemetry"), h("h2", {}, letters("Your traces go to "), letters("your collector", "l-grad"))),
      svg,
      say
    );
    let t0 = 0;
    return {
      id: "opentelemetry",
      group: "enterprise",
      evidence: {
        kind: "markdown",
        title: "Documented organisation-wide OTLP defaults",
        file: "docs/src/content/docs/reference/open-telemetry.mdx",
        first: 101,
        lines: [
          "### Organization-wide defaults",
          "",
          "When a workflow does not configure `observability.otlp` (in its own frontmatter or through an import), the compiler falls back to a default OTLP configuration read from the GitHub Actions environment:",
          "",
          "| Name | Kind | Purpose |",
          "| --- | --- | --- |",
          "| `GH_AW_DEFAULT_OTLP_ENDPOINT` | Secret or variable | OTLP endpoint URL used when no endpoint is configured in frontmatter |",
          "| `GH_AW_DEFAULT_OTLP_HEADERS` | Secret | Exporter headers (`key=value` pairs, comma-separated) sent to that endpoint |",
          "",
          "Because these values are resolved at run time, setting defaults at the repository or organization level enables telemetry for agentic workflows that have not opted out.",
        ],
        mark: [103, 107, 110],
        note: "The OpenTelemetry reference: with GH_AW_DEFAULT_OTLP_* set at repository or organisation level, workflows without their own observability.otlp still export telemetry.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/reference/open-telemetry.mdx?plain=1#L101-L110",
      },
      notes:
        "What: An illustrative, stepped diagram with synthetic runs and credits. Every run records spans locally (otel.jsonl). An observability.otlp endpoint in one workflow's frontmatter streams its spans over OTLP/HTTP (the OpenTelemetry Protocol) to a collector you run; an organisation default, GH_AW_DEFAULT_OTLP_ENDPOINT plus GH_AW_DEFAULT_OTLP_HEADERS, covers every workflow without its own config, and otlp: false opts out. Header secrets are masked.\nWhy: Agent spans carry AI credits (gh-aw.aic), so your own backend can chart cost per workflow and alert on spikes. A collector outage never fails a run; a default endpoint without headers fails the agent job visibly. Defaults are cooperative, not locked policy.\nWhen: Set the organisation default before you scale past a handful of workflows.",
      el,
      enter(dir) {
        t0 = 0;
        set(dir < 0 ? 3 : 0);
      },
      steps: () => [step, 3],
      onNext() {
        if (step >= 3) return false;
        set(step + 1);
        sfx.pop(step);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        set(step - 1);
        return true;
      },
      still() {
        set(3);
        clear();
      },
      tick(t) {
        if (CracktroDeck.reducedMotion()) return;
        if (!t0) t0 = t;
        const e = t - t0,
          P = 2100;
        locs.forEach(l => {
          const u = ((e + l.i * 530) % 1400) / 1400,
            pt = at(l, u);
          l.dot.setAttribute("cx", pt.x);
          l.dot.setAttribute("cy", pt.y);
          l.dot.style.opacity = u < 0.85 ? 0.7 : 0;
          l.dot.style.fill = "#9198a1";
        });
        ways.forEach(w => {
          const live = exporting(w.i, step);
          if (live && !w.cut) {
            w.len ||= w.p.getTotalLength();
            let a = 0;
            while (a < w.len && w.p.getPointAtLength(a).x < EDGE) a += 4;
            w.cut = a / w.len;
            const pt = w.p.getPointAtLength(a);
            xs[w.i].setAttribute("x", pt.x);
            xs[w.i].setAttribute("y", pt.y + 10);
          }
          w.dots.forEach((c, j) => {
            if (!live) return (c.style.opacity = 0);
            let u = ((e + w.i * 370 + (j * P) / 3) % P) / P;
            const down = step === 3;
            if (down && u > w.cut) return (c.style.opacity = 0);
            const pt = at(w, u);
            c.setAttribute("cx", pt.x);
            c.setAttribute("cy", pt.y);
            c.style.fill = down ? ORANGE : BLUE;
            c.style.opacity = down ? Math.max(0, 1 - (u / w.cut) ** 4) : 1;
          });
        });
      },
    };
  },
});
