window.CracktroDeck.slide({
  id: "spec-driven-testing",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, highlightSvg, letters, resetIndex, sfx, startGroup, svgElement, withPrompt }) => {
    // Spec-driven testing: a human states intent, the W3C spec writer formalizes it with RFC 2119 keywords, an agent extracts the spec from each code change, a librarian keeps specs consistent, and an enforcer turns the spec into tests that guard the next change
    resetIndex();
    const VW = 2160,
      VH = 680,
      PY = 168,
      PH = 372,
      PW = 540,
      PX = [40, 810, 1580],
      AY = 300;
    const agent = (id, c, y, w, label, evidence) => {
      const x = c - (w - 34) / 2;
      return aw.agent({ id, x, y, w, label, evidence });
    };
    // an illustrative excerpt of gh-aw's own ctxutil package: the change, its README.md spec and the spec-derived tests
    const PANELS = [
      [
        "pkg/ctxutil/ctxutil.go",
        "PR DIFF",
        [
          ["add", "+ // OrBackground returns ctx, or"],
          ["add", "+ // context.Background() when nil."],
          ["add", "+ func OrBackground(ctx context.Context)"],
          ["add", "+         context.Context {"],
          ["add", "+     if ctx == nil {"],
          ["add", "+         return context.Background()"],
          ["add", "+     }"],
          ["add", "+     return ctx"],
          ["add", "+ }"],
        ],
      ],
      [
        "pkg/ctxutil/README.md",
        "SPEC",
        [
          ["h", "# ctxutil Package"],
          ["q", "> W3C style · RFC 2119 keywords"],
          ["api", "## OrBackground(ctx) ctx"],
          ["", "- MUST return context.Background()"],
          ["", "    when ctx is nil"],
          ["", "- MUST return ctx unchanged"],
          ["", "    otherwise"],
          ["", "- MUST NOT drop values or cancel"],
        ],
      ],
      [
        "pkg/ctxutil/spec_test.go",
        "FROM SPEC",
        [
          ["fn", "func TestSpec_PublicAPI_OrBackground"],
          ["", "  nil ctx → context.Background()"],
          ["", "  non-nil ctx returned unchanged"],
          ["", "  preserves context values"],
          ["", "  preserves cancellation"],
          ["q", ""],
          ["q", "$ go test ./pkg/ctxutil"],
          ["pass", "ok    pkg/ctxutil   0.01s"],
        ],
      ],
    ];
    // [edge id, path, color, label, lx, ly, anchor]
    const EDGES = [
      ["sddE1", `M${PX[0] + PW + 6} ${AY} H${PX[1] - 8}`, "p", ["extract from", "every PR diff"], 695, AY - 56, "middle"],
      ["sddE2", `M${PX[1] + PW + 6} ${AY} H${PX[2] - 8}`, "p", ["tests from the", "spec, not source"], 1465, AY - 56, "middle"],
      ["sddE3", `M${PX[2] + PW / 2} ${PY + PH + 4} V618 H${PX[0] + PW / 2} V${PY + PH + 10}`, "g", ["spec tests guard the next change"], 1080, 656, "middle"],
      ["sddE4", "M1104 106 H1120", "p", [], 0, 0, "middle"],
    ];
    let g = svgElement("defs", {}, ...deckChildren("\n      ", aw.arrow("sddP", "#ab7df8"), "\n      ", aw.arrow("sddG", "#3fb950")));
    g = [
      g,
      aw.lanes(
        [
          [0, 695, "EXTRACT"],
          [695, 1465, "SPECIFY"],
          [1465, VW, "ENFORCE"],
        ],
        { id: "sddLane", width: VW, height: VH - 90 }
      ),
    ];
    const sp = s => s.replace(/ /g, "\u00a0");
    PANELS.forEach(([file, tag, lines], i) => {
      const x = PX[i];
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "sdd-panel", id: "sddP" + String(i) })),
          svgElement("rect", { class: "sdd-card", x: String(x), y: String(PY), width: String(PW), height: String(PH), rx: "16" }),
          "\n        ",
          svgElement("line", { class: "sdd-hd", x1: String(x), y1: String(PY + 50), x2: String(x + PW), y2: String(PY + 50) }),
          "\n        ",
          svgElement("text", { class: "sdd-file", x: String(x + 22), y: String(PY + 33) }, file),
          svgElement("text", { class: "sdd-tag", x: String(x + PW - 22), y: String(PY + 32) }, tag),
        ],
      ];
      lines.forEach(([c, s], j) => {
        const y = PY + 88 + j * 32;
        g = [g, svgElement("text", { class: "sdd-ln " + String(c), id: "sddL" + String(i) + "_" + String(j), x: String(x + 24), y: String(y) }, ...deckChildren(highlightSvg(sp(s), /MUST(\u00a0NOT)?/g, () => "kw")))];
        if (i === 2 && j >= 1 && j <= 4) g = [g, svgElement("text", { class: "sdd-ck", id: "sddCk" + String(j), x: String(x + PW - 26), y: String(y + 1) }, "✓")];
      });
      g = [g, endGroup];
    });
    g = [g, svgElement("rect", { class: "sdd-scan", id: "sddScan", x: String(PX[1] + 4), y: String(PY + 56), width: String(PW - 8), height: "5", rx: "2" })];
    for (const [id, d, c, lab, lx, ly, an] of EDGES) {
      g = [g, svgElement("path", { class: "fm-wire " + String(c), id: String(id), d: String(d), "marker-end": "url(#sdd" + String(c === "g" ? "G" : "P") + ")" })];
      if (lab.length)
        g = [g, svgElement("text", { class: "mra-l " + String(c), x: String(lx), y: String(ly), "text-anchor": String(an) }, ...deckChildren(lab.map((l, k) => svgElement("tspan", { x: String(lx), dy: String(k ? 26 : 0) }, l))))];
    }
    g = [
      g,
      agent("sddExtractor", PX[0] + PW / 2, 106, 240, "Spec Extractor", {
        kind: "yaml",
        title: "Real spec extractor",
        file: ".github/workflows/spec-extractor.md",
        first: 157,
        lines: [
          "  create-pull-request:",
          "    expires: 3d",
          '    title-prefix: "[spec-extractor] "',
          "    labels: [pkg-specifications, documentation, automation]",
          "    draft: false",
          "    protected-files:",
          "      exclude:",
          "        - README.md    # this workflow writes pkg/*/README.md specification files",
        ],
        mark: [157, 159, 164],
        note: "Spec Extractor opens pull requests that write each package's README.md specification from its code.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/spec-extractor.md?plain=1#L157-L164",
      }),
    ];
    g = [
      g,
      agent("sddWriter", 1271, 106, 260, "W3C Spec Writer", {
        kind: "markdown",
        title: "Real W3C spec writer",
        file: ".github/agents/w3c-specification-writer.agent.md",
        first: 7,
        lines: [
          "# W3C Specification Writer",
          "",
          "You are an AI technical specification writer that produces formal, standards-grade",
          "specifications following W3C conventions.",
          "",
          "Read `.github/aw/specification-writer.md` and follow it exactly: it defines the required",
          "structure, RFC 2119 requirement rules, conformance and compliance testing,",
          "semantic versioning, update procedure, quality gate and template. Use",
          "`.github/aw/verification.md` to choose formal companions (TypeSpec, Lean, TLA+,",
          "Koka) for the specification.",
        ],
        mark: [9, 13],
        note: "The W3C Specification Writer agent turns intent into formal requirements with RFC 2119 keywords.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/agents/w3c-specification-writer.agent.md?plain=1#L7-L16",
      }),
    ];
    g = [
      g,
      agent("sddEnforcer", PX[2] + PW / 2, 106, 240, "Spec Enforcer", {
        kind: "yaml",
        title: "Real spec enforcer",
        file: ".github/workflows/spec-enforcer.md",
        first: 27,
        lines: [
          "safe-outputs:",
          "  create-pull-request:",
          "    expires: 3d",
          "    labels:",
          "    - pkg-specifications",
          "    - testing",
          "    - automation",
          '    title-prefix: "[spec-enforcer] "',
          "  upload-code-coverage:",
          "description: Generates and maintains specification-driven test suites for each Go package, relying on README.md specifications rather than source code",
        ],
        mark: [28, 34, 36],
        note: "Spec Enforcer opens pull requests with test suites generated from each Go package's README.md specification rather than its source code.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/spec-enforcer.md?plain=1#L27-L36",
      }),
    ];
    // the spec librarian audits every package spec daily for drift and conflicts
    g = [
      g,
      agent("sddLibrarian", PX[1] + PW / 2, PY + PH, 380, "Spec Librarian ✓ no drift", {
        kind: "markdown",
        title: "Real spec librarian",
        file: ".github/workflows/spec-librarian.md",
        first: 70,
        lines: [
          "# Package Specification Librarian",
          "",
          "You are the Package Specification Librarian — a meticulous documentation auditor that reviews all package README.md specifications daily to detect inconsistencies, staleness, missing specifications, and cross-package conflicts.",
        ],
        mark: [72],
        note: "Spec Librarian audits every package specification daily for staleness and cross-package conflicts.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/spec-librarian.md?plain=1#L70-L72",
      }),
    ];
    // the human states intent in plain natural language; the W3C Specification Writer agent turns it into RFC 2119 requirements
    g = [
      g,
      aw.maintainer({
        id: "sddHuman",
        x: 740,
        y: 106,
        w: 360,
        label: "“nil should just work”",
        cls: "sdd-human",
        evidence: {
          kind: "yaml",
          title: "Real change request",
          file: "docs/src/content/docs/patterns/spec-ops.md",
          first: 34,
          lines: ["name: Update MCP Gateway Spec", "on:", "  workflow_dispatch:", "    inputs:", "      change_description:", "        description: 'What needs to change in the spec?'", "        required: true", "        type: string"],
          mark: [38, 39],
          note: "A person states the change in plain words, and the spec-writer workflow takes it as its change request.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/spec-ops.md?plain=1#L34-L41",
        },
      }),
    ];
    g = [g, svgElement("circle", { class: "fm-dot sdd-dot", r: "9" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg mra-svg sdd-svg sdm-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".sdd-dot"),
      scan = $("sddScan");
    // measured on gh-aw (snapshot 14 Nov 2026): merged PRs / issues by workflow title prefix, and TestSpec_ functions in pkg/**spec_test.go on main at the start of each month
    const SDM_STATS = [
      ["spec-extractor", "83", "README spec PRs merged"],
      ["spec-enforcer", "69", "test PRs · +12,731 lines"],
      ["spec-librarian", ["68", h("i", {}, "→38")], "audits → merged fixes"],
      ["safe-outputs-spec-review", "22", "weekly spec PRs merged"],
    ];
    const SDM_TESTS = [
      [0, 0],
      [30, 225],
      [61, 297],
      [91, 355],
      [122, 374],
      [153, 386],
      [183, 386],
      [214, 377],
      [227, 415],
    ];
    const sdmX = d => 6 + (d / 227) * 200,
      sdmY = v => 64 - (v / 415) * 50,
      sdmPts = SDM_TESTS.map(([d, v]) => `${sdmX(d).toFixed(1)},${sdmY(v).toFixed(1)}`);
    const spark = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    spark.setAttribute("class", "sdm-spark");
    spark.setAttribute("viewBox", "0 0 250 80");
    spark.replaceChildren(
      ...deckChildren([
        [
          [svgElement("path", { class: "ar", d: "M" + String(sdmPts.join(" L")) + " L" + String(sdmX(227)) + ",64 L" + String(sdmX(0)) + ",64Z" }), svgElement("path", { class: "ln", pathLength: "1", d: "M" + String(sdmPts.join(" L")) })],
          [svgElement("circle", { class: "pt", cx: String(sdmX(227)), cy: String(sdmY(415)), r: "5" }), svgElement("text", { class: "hi", x: "250", y: String(sdmY(415) + 6) }, "415")],
        ],
        [svgElement("text", { x: String(sdmX(0)), y: "80" }, "Apr"), svgElement("text", { x: String(sdmX(122)), y: "80", "text-anchor": "middle" }, "Aug"), svgElement("text", { x: String(sdmX(227)), y: "80", "text-anchor": "end" }, "Nov")],
      ])
    );
    const sdmStrip = h(
      "div",
      { class: "sdm-strip" },
      ...SDM_STATS.map(([w, n, l]) => {
        const num = h("div", { class: "sdm-n" }, n);
        return h("div", { class: "sdm-c" }, h("div", { class: "sdm-w" }, w), num, h("div", { class: "sdm-l" }, l));
      }),
      h("div", { class: "sdm-c" }, h("div", { class: "sdm-w" }, "TestSpec_ in pkg/"), h("div", { class: "sdm-n" }, "0 → 415"), h("div", { class: "sdm-l" }, "48 spec_test.go"), spark)
    );
    const cues = aw.cues({ svg, dot, pop: k => sfx.pop(k) });
    const CYC = 15500;
    let t0 = 0,
      cyc = -1,
      scanAt = 0;
    const on = (id, cls = "on") => $(id).classList.add(cls);
    const script = () => {
      const { at, flight } = cues.clear();
      at(300, () => (on("sddLane0"), on("sddP0")));
      PANELS[0][2].forEach((_, j) => at(500 + j * 190, () => (on(`sddL0_${j}`), sfx.key(0.6))));
      at(2400, () => on("sddExtractor"));
      flight(2600, "sddE1", 1000, "#ab7df8", 1);
      at(3300, () => (on("sddLane1"), on("sddHuman"), sfx.key(0.7)));
      at(3600, () => (on("sddWriter"), on("sddE4"), on("sddP1")));
      PANELS[1][2].forEach((_, j) => at(3700 + j * 200, () => (on(`sddL1_${j}`), sfx.key(0.5))));
      at(5500, () => (scanAt = 5500));
      at(6800, () => ((scanAt = 0), (scan.style.opacity = 0), on("sddLibrarian"), sfx.pop(3)));
      at(7200, () => on("sddEnforcer"));
      flight(7300, "sddE2", 1000, "#ab7df8", 4);
      at(8300, () => (on("sddLane2"), on("sddP2"), on("sddL2_0"), sfx.key(0.6)));
      [1, 2, 3, 4].forEach((j, k) => {
        at(8500 + k * 380, () => (on(`sddL2_${j}`), sfx.key(0.5)));
        at(8750 + k * 380, () => (on(`sddCk${j}`), sfx.pop(5 + k)));
      });
      at(10200, () => (on("sddL2_5"), on("sddL2_6"), sfx.key(0.6)));
      at(10600, () => (on("sddL2_7"), on("sddP2", "ok")));
      flight(10900, "sddE3", 1500, "#3fb950", 8);
      at(12400, () => (on("sddP0", "ok"), on("sddP1", "ok"), sfx.review()));
    };
    const reset = () => {
      svg.querySelectorAll(".on, .hot, .ok").forEach(x => x.classList.remove("on", "hot", "ok"));
      scan.style.opacity = 0;
      dot.style.opacity = 0;
      scanAt = 0;
      script();
    };
    return withPrompt({
      group: "process",
      key: "specs",
      notes:
        "What: The code, spec and test excerpt is an illustrative view of gh-aw's ctxutil package. A maintainer states intent; a specification-writer agent turns it into normative MUST and MUST NOT text. Agents update package README specs from each diff, audit specs daily for staleness and conflicts, and write tests from the README rather than the source, so tests check the contract. Measured, 30 March to 14 November 2026: 83 merged spec-extractor pull requests, 69 merged spec-enforcer pull requests adding 12,731 lines of tests, 68 audit issues leading to 38 merged fixes, 22 spec-review pull requests; TestSpec functions grew from 0 to 415. Counts match title prefixes and git history.\nWhy: Specifications stop rotting when agents keep them current.\nWhen: Use it for packages whose contracts other code depends on.",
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
        cues.play(u);
        if (scanAt) {
          const f = Math.min(1, (u - scanAt) / 1300);
          scan.style.opacity = 1;
          scan.setAttribute("y", PY + 56 + f * (PH - 66));
        }
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Humans state intent, agents write the RFC spec, test it and extract it from every change"), h("h2", {}, letters("Spec-driven "), letters("testing", "l-grad"))),
        svg,
        sdmStrip,
        h("div", { class: "sdm-cap" }, h("b", {}, "MEASURED "), "all-time · 30 Mar – 14 Nov 2026 (229 days) · snapshot 14 Nov 2026 · PRs/issues by title prefix ·         flow illustrative")
      ),
    });
  },
});
