window.CracktroDeck.slide({
  id: "agentic-sbom",
  scope: true,
  build: ({ deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, xSvg }) => {
    // SBOM and AgBOM: gh aw compile --sbom writes a lock-bound CycloneDX 1.7 workflow SBOM of what each lock revision declares
    // (unresolved parts stay marked); a full single-run gh aw audit exports a native ACS Inspect AgBOM of what one run used,
    // linked by BOM-Link to the SBOM of the lock that ran (never HEAD) after a UAS checkpoint check (integrity only); SSDF evidence
    resetIndex();
    let g = [];
    const B = "#79c0ff",
      O = "#ffa657",
      G = "#656c76",
      LAST = 4,
      RY = 70;
    // lock history rail: r1, r2 (compiled with --sbom), the audited run, r3 = HEAD
    g = [g, svgElement("text", { class: "k", x: "0", y: "20", style: "fill:#9198a1" }, "scan.lock.yml history")];
    g = [g, [svgElement("path", { class: "ln", d: "M0 " + String(RY) + " H1680", style: "stroke:#3d444d" }), svgElement("text", { x: "1700", y: String(RY + 6), "text-anchor": "end" }, "time →")]];
    g = [g, svgElement("g", { "data-s": "0" }, svgElement("circle", { cx: "110", cy: String(RY), r: "10", fill: String(G) }), svgElement("text", { x: "110", y: String(RY + 36), "text-anchor": "middle" }, "r1"))];
    g = [
      g,
      svgElement(
        "g",
        { "data-s": "0", style: "--hc:" + String(B) },
        svgElement("circle", { cx: "430", cy: String(RY), r: "13", fill: "#0d1117", stroke: String(B), "stroke-width": "4" }),
        svgElement("text", { class: "m", x: "430", y: String(RY + 36), "text-anchor": "middle", style: "fill:" + String(B) }, "r2 · compiled --sbom"),
        svgElement("path", { class: "ln", d: "M430 " + String(RY + 46) + " V140", style: "stroke:" + String(B) })
      ),
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "2", style: "--hc:" + String(B) },
        svgElement("rect", { x: "690", y: String(RY - 11), width: "22", height: "22", rx: "3", transform: "rotate(45 701 " + String(RY) + ")", fill: String(B) }),
        svgElement("text", { class: "m", x: "700", y: String(RY + 36), "text-anchor": "middle" }, "run on r2")
      ),
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "2", style: "--hc:" + String(O) },
        svgElement("circle", { cx: "1000", cy: String(RY), r: "10", fill: String(G) }),
        svgElement("path", { d: "M986 " + String(RY - 14) + " l28 28 M1014 " + String(RY - 14) + " l-28 28", stroke: String(O), "stroke-width": "4" }),
        svgElement("text", { x: "1000", y: String(RY - 26), "text-anchor": "middle" }, "r3 · HEAD · current checkout"),
        svgElement("text", { x: "1000", y: String(RY + 36), "text-anchor": "middle", style: "fill:" + String(O) }, "✗ audit never reads HEAD")
      ),
    ];
    // BOM-Link from the run AgBOM back to the SBOM of the lock that ran
    g = [g, svgElement("path", { class: "ln asb-lk x", "data-s": "2", pathLength: "1", d: "M1420 138 C1420 40 900 -40 446 " + String(RY - 8), style: "stroke:" + String(B) + ";--hc:" + String(B) })];
    g = [g, svgElement("text", { class: "m x", "data-s": "2", x: "1150", y: "4", "text-anchor": "middle", style: "fill:" + String(B) + ";--hc:" + String(B) }, "sbom_ref · BOM-Link, when history is recoverable")];
    // workflow SBOM of r2: one cell per declared component
    g = [
      g,
      svgElement(
        "g",
        { "data-s": "0", style: "--hc:" + String(B) },
        svgElement("rect", { class: "card", x: "0", y: "140", width: "1080", height: "470", rx: "16", style: "stroke:" + String(B) + ";stroke-width:2" }),
        svgElement("text", { class: "k", x: "24", y: "178", style: "fill:" + String(B) }, "workflow SBOM · CycloneDX 1.7 · declared"),
        svgElement("text", { class: "t", x: "24", y: "214" }, "scan.lock.cdx.json"),
        svgElement("text", { class: "m", x: "1056", y: "178", "text-anchor": "end", style: "fill:" + String(B) }, "✓ bound to r2 lock SHA-256")
      ),
    ];
    const ROWS = [
      ["actions", 4, -1, "not in AgBOM"],
      ["containers", 3, -2, "1 gateway digest observed"],
      ["engine", 1, -2, "version observed"],
      ["MCP servers", 2, 2, "2 used"],
      ["MCP tools", 12, 3, "3 of 12 used"],
      ["skills", 2, 1, "1 used · partial"],
      ["unresolved", 2, 0, ""],
    ];
    ROWS.forEach(([kind, n, used, note], i) => {
      const y = 246 + i * 46,
        un = kind === "unresolved",
        c = un ? O : B;
      let cells = [],
        fill = [];
      for (let j = 0; j < n; j++) {
        const x = 200 + j * 44;
        cells = [
          cells,
          un
            ? [
                svgElement("rect", { x: String(x), y: String(y), width: "32", height: "32", rx: "6", fill: "none", stroke: String(O), "stroke-width": "2", "stroke-dasharray": "5 4" }),
                svgElement("text", { x: String(x + 16), y: String(y + 23), "text-anchor": "middle", style: "fill:" + String(O) + ";font-weight:700" }, "?"),
              ]
            : svgElement("rect", { x: String(x), y: String(y), width: "32", height: "32", rx: "6", fill: "none", stroke: String(B), "stroke-width": "2" }),
        ];
        if (j < used) fill = [fill, svgElement("rect", { x: String(x + 5), y: String(y + 5), width: "22", height: "22", rx: "3", fill: String(B) })];
        else if (used === -2 && j === 0) fill = [fill, svgElement("circle", { cx: String(x + 16), cy: String(y + 16), r: "8", fill: "none", stroke: String(B), "stroke-width": "3" })];
        else if (used === -1)
          fill = [
            fill,
            [
              svgElement("rect", { x: String(x), y: String(y), width: "32", height: "32", rx: "6", fill: "#0d1117", stroke: String(G), "stroke-width": "2" }),
              svgElement("path", { d: "M" + String(x + 8) + " " + String(y + 16) + " H" + String(x + 24), stroke: String(G), "stroke-width": "2" }),
            ],
          ];
      }
      const s = un ? 1 : 0;
      g = [g, svgElement("g", { ...(un ? { class: "x" } : {}), "data-s": String(s), style: "--hc:" + String(c) }, ...deckChildren(svgElement("text", { class: "m", x: "24", y: String(y + 23), style: "fill:" + String(c) }, kind), cells))];
      if (un) g = [g, svgElement("text", { class: "m x", "data-s": "1", x: "1056", y: String(y + 23), "text-anchor": "end", style: "fill:" + String(O) + ";--hc:" + String(O) }, "kept explicit, never guessed")];
      else {
        g = [g, svgElement("text", { class: "x", "data-s": "0", "data-e": "3", x: "1056", y: String(y + 23), "text-anchor": "end" }, n, " declared")];
        if (fill) g = [g, svgElement("g", { class: "x", "data-s": "3", style: "--hc:" + String(B) }, ...deckChildren(fill))];
        g = [
          g,
          svgElement("text", { class: String(used === 3 && n === 12 ? "t" : used < 0 ? "" : "m") + " x", "data-s": "3", x: "1056", y: String(y + 24), "text-anchor": "end", ...(used !== -1 ? { style: "fill:" + String(B) } : {}) }, note),
        ];
      }
    });
    g = [
      g,
      svgElement(
        "text",
        { x: "24", y: "594", class: "x", "data-s": "3" },
        svgElement("tspan", { style: "fill:" + String(B) }, "■"),
        " used (x-gh-aw.usage)  ",
        svgElement("tspan", { style: "fill:" + String(B) }, "○"),
        " runtime observation  □ no use observed, not proof of absence"
      ),
    ];
    g = [g, svgElement("text", { class: "k", x: "1056", y: "214", "text-anchor": "end", style: "fill:#9198a1" }, "illustrative components")];
    // run AgBOM: native ACS Inspect JSON, not CycloneDX
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "x", "data-s": "2", style: "--hc:" + String(B) })),
        svgElement("rect", { class: "card", x: "1140", y: "140", width: "560", height: "470", rx: "16", style: "stroke:" + String(B) + ";stroke-width:2" }),
        svgElement("text", { class: "k", x: "1164", y: "178", style: "fill:" + String(B) }, "run AgBOM · ACS Inspect"),
        svgElement("text", { class: "t", x: "1164", y: "214" }, "run.obom.agbom.json"),
      ],
    ];
    [
      ["gh aw audit <run>", ""],
      ["full single-run audit", ""],
      ["sbom_ref → r2 SBOM", B],
      ["lock_sha256 ✓ r2", B],
    ].forEach(([l, c], j) => (g = [g, svgElement("text", { class: "m", x: "1164", y: String(266 + j * 38), ...(c ? { style: "fill:" + String(c) } : {}) }, l)]));
    g = [g, endGroup];
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "3", style: "--hc:" + String(B) },
        svgElement("text", { class: "m", x: "1164", y: String(266 + 4 * 38), style: "fill:" + String(B) }, "x-gh-aw.usage"),
        svgElement("path", { class: "ln", d: "M1150 " + String(246 + 4 * 46 + 16) + " H1092", style: "stroke:" + String(B) }),
        svgElement("path", { d: "M1092 " + String(246 + 4 * 46 + 8) + " l-12 8 12 8z", fill: String(B) })
      ),
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "4", style: "--hc:" + String(B) },
        svgElement("rect", { x: "1160", y: "476", width: "520", height: "114", rx: "12", fill: String(B) + "14", stroke: String(B), "stroke-width": "2" }),
        svgElement("text", { class: "k", x: "1180", y: "510", style: "fill:" + String(B) }, "UAS checkpoint ✓ verified"),
        svgElement("text", { class: "m", x: "1180", y: "544" }, "bytes match: integrity,"),
        svgElement("text", { class: "m", x: "1180", y: "574" }, "not identity or attestation")
      ),
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "4", style: "--hc:" + String(O) },
        svgElement("rect", { x: "0", y: "634", width: "1700", height: "60", rx: "14", fill: String(O) + "14", stroke: String(O), "stroke-width": "2", "stroke-dasharray": "10 8" }),
        svgElement("text", { class: "k", x: "24", y: "670", style: "fill:" + String(O) }, "✗ limits"),
        svgElement("text", { class: "m", x: "150", y: "671" }, "SSDF PS.3.2 · PO.3.3 evidence · not signed provenance · no ACS profile or SSDF conformance claim")
      ),
    ];
    const svg = xSvg(g);
    svg.setAttribute("role", "img");
    const ARIA = [
      "Illustrative lock history with revisions r1 and r2. The workflow SBOM of r2, scan.lock.cdx.json in CycloneDX 1.7, is bound to the r2 lock hash and lists one cell per declared component: 4 actions, 3 containers, 1 engine, 2 MCP servers, 12 MCP tools and 2 skills.",
      "Two unresolved entries appear as dashed question-mark cells, kept explicit rather than guessed.",
      "A run happens on r2, then HEAD moves to r3. A full single-run audit writes run.obom.agbom.json, a native ACS Inspect AgBOM whose sbom_ref BOM-Link points back to the r2 SBOM; HEAD is struck out because audit never reads the current checkout.",
      "The AgBOM usage fills the cells the run used on the same grid: both MCP servers, 1 of 2 skills and only 3 of 12 MCP tools. The gateway container digest and the engine version appear as runtime observations, not usage, and actions are not tracked by the AgBOM. Unfilled cells mean no use observed, not proof of absence.",
      "The UAS checkpoint is verified, meaning the bytes match: integrity, not identity or attestation. The inventories are SSDF PS.3.2 and PO.3.3 evidence, with no ACS profile or SSDF conformance claim.",
    ];
    const parts = [...svg.querySelectorAll("[data-s]")];
    let cur = 0;
    const show = k => {
      cur = k;
      parts.forEach(q => {
        const s = +q.dataset.s,
          e = q.dataset.e === undefined ? Infinity : +q.dataset.e;
        q.classList.toggle("on", s <= k && k < e);
        q.classList.toggle("now", s === k && k > 0);
      });
      svg.setAttribute("aria-label", ARIA.slice(0, k + 1).join(" "));
    };
    const step = d => {
      const k = cur + d;
      if (k < 0 || k > LAST) return false;
      show(k);
      if (d > 0) k === 1 ? sfx.block(false) : k === LAST ? sfx.block(true) : sfx.pop(k);
      return true;
    };
    const el = h(
      "section",
      { class: "slide asb" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Declared at compile · used at run · pinned to the lock that ran"), h("h2", {}, letters("SBOM and "), letters("AgBOM", "l-grad"))),
      svg,
      h(
        "div",
        { class: "xcap" },
        h("b", {}, "Opt in:"),
        h("span", {}, "gh aw compile --sbom"),
        h("span", {}, "gh aw audit <run>"),
        h("span", {}, "CycloneDX 1.7 SBOM"),
        h("span", {}, "ACS Inspect AgBOM"),
        h("span", {}, "NIST SSDF evidence")
      )
    );
    return {
      group: "enterprise",
      evidence: {
        kind: "markdown",
        title: "The documented SSDF toolchain inventories",
        file: "docs/src/content/docs/reference/ssdf.md",
        first: 91,
        lines: [
          "gh-aw generates machine-readable inventories of the agentic toolchain in",
          "CycloneDX 1.7 JSON. These support toolchain evidence (PO.3.3), release integrity",
          "information (PS.2.1), component provenance (PS.3.2), and component maintenance",
          "(PW.4.1, PW.4.4); they are not SBOMs for the software an agent produces.",
          "",
          "| Inventory | Command and output | Evidence |",
          "|---|---|---|",
          "| Workflow SBOM | [`gh aw compile --sbom`](/gh-aw/reference/compilation-process/#cyclonedx-workflow-inventories) writes `<workflow>.lock.cdx.json` beside the lock file. | Declared actions, containers, runtimes, compiler, engines, models, imports, skills, plugins, and MCP servers where available. Deterministic output binds the exact lock-file SHA-256 and workflow body hash; validation detects stale companions. |",
          "| Operational BOM (OBOM) | A full single-run [`gh aw audit RUN_ID`](/gh-aw/reference/audit/#operational-inventories) writes `run.obom.agbom.json` in the audit output directory. | Native ACS AgBOM runtime inventory, usage, and UAS checkpoint integrity. The execution extension references the historical CycloneDX workflow SBOM when recoverable. |",
        ],
        mark: [92, 98, 99],
        note: "The SSDF reference: compile writes a CycloneDX 1.7 workflow SBOM bound to the lock, while a full single-run audit writes a native ACS AgBOM with UAS checkpoint integrity that references the historical SBOM when recoverable.",
        href: "https://github.com/github/gh-aw/blob/7487bb645b50708dd784c99a8919f6c27752f02c/docs/src/content/docs/reference/ssdf.md?plain=1#L91-L99",
      },
      id: "agentic-sbom",
      notes:
        "What: Illustrative components and run. One lock history, one grid. gh aw compile --sbom (opt-in) writes a deterministic CycloneDX 1.7 software bill of materials (SBOM), scan.lock.cdx.json, beside the lock: one cell per declared action, container, engine, MCP server, tool and skill, bound to that lock's SHA-256, with unresolved parts kept explicit, never guessed. Later HEAD moves on. A full single-run gh aw audit then writes run.obom.agbom.json, a native ACS Inspect agentic bill of materials (AgBOM), not CycloneDX. When that history is recoverable, its sbom_ref BOM-Link and lock_sha256 point to the SBOM of the historical lock that ran, never the current checkout; if that history is gone the AgBOM says it is incomplete. Its usage marks the same grid: here only 3 of 12 declared MCP tools; the gateway digest and engine version are runtime observations, not usage, and actions are not in the AgBOM. Why: the gap between declared and used is what a reviewer trims. An empty cell means no use observed, not proof of absence, and skill and tool records are partial. Before export, audit checks the UAS checkpoint on the original session bytes: verified means digest, version and event count match, integrity, not identity or attestation; missing is unverified, invalid blocks export. When: commit the .lock.cdx.json for review, keep audit AgBOMs as NIST SSDF evidence (PS.3.2, PO.3.3); never claim signed provenance, an ACS profile or SSDF conformance.",
      enter(dir) {
        show(dir < 0 ? LAST : 0);
      },
      steps: () => [cur, LAST],
      onNext() {
        return step(1);
      },
      onPrev() {
        return step(-1);
      },
      still() {
        show(LAST);
      },
      el,
    };
  },
});
