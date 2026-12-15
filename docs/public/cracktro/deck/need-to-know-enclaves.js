window.CracktroDeck.slide({
  id: "need-to-know-enclaves",
  scope: true,
  build: ({ agBrand, agFg, agentDisc, aw, deckChildren, endGroup, h, letters, resetIndex, sfx, slideEngines, startGroup, svgElement }) => {
    // Need-to-know enclaves: the GitLost story; a public issue asks about a private repo, an isolated enclave reads it, and only schema values come back
    const AG = slideEngines[3];
    resetIndex();
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "ek-svg");
    svg.setAttribute("viewBox", "0 0 1800 600");
    svg.setAttribute("role", "img");
    svg.setAttribute(
      "aria-label",
      "Need-to-know enclaves: a public issue asks whether version 2 is compatible with an internal integration; the primary agent hands the task through a trusted broker to a single-use enclave agent with read access to a private repository; the enclave tries to return a confidential launch date but the output gate drops anything outside the response schema; only compatibility and migrationRequired values reach the public comment, and the enclave is cleaned up"
    );
    const ico = (n, x, y, sz, fill = null) => aw.icon(n, x, y, sz, fill);
    const bot = (cx, cy, s, c) => ico(AG, cx, cy, 60 * s, c);
    const pill = (x, y, w, t, c) =>
      svgElement("g", { class: "ek-pill " + String(c) }, svgElement("rect", { x: String(x), y: String(y), width: String(w), height: "28", rx: "14" }), svgElement("text", { x: String(x + w / 2), y: String(y + 19) }, t));
    const PATHS = {
      ekP1: "M380 175 H440",
      ekP2: "M820 140 H910",
      ekP3: "M1380 220 H1315 V145 H1270",
      ekP4: "M910 461 H842",
      ekP5: "M910 338 C866 338 864 410 820 410",
      ekP6: "M440 440 H380",
    };
    const build = () => {
      let g = svgElement("defs", {}, ...deckChildren(aw.avatarClip("ekClip")));
      // headers
      g = [
        g,
        svgElement(
          "g",
          { class: "ek-area", style: "--i:0" },
          svgElement("text", { class: "ek-hd b", x: "0", y: "22" }, "PUBLIC ISSUE"),
          svgElement("text", { class: "ek-hd g", x: "440", y: "22" }, "AGENTIC WORKFLOW"),
          svgElement("text", { class: "ek-hd o", x: "890", y: "22" }, "ISOLATED ENCLAVE · SINGLE USE"),
          svgElement("text", { class: "ek-hd o", x: "1360", y: "22" }, "PRIVATE REPOSITORY")
        ),
      ];
      // A: public issue + comment
      g = [g, [startGroup(svgElement("g", { class: "ek-area", style: "--i:1" })), svgElement("rect", { class: "ek-card b", x: "0", y: "50", width: "380", height: "250", rx: "16" })]];
      g = [g, [svgElement("g", { class: "ek-iss" }, ...deckChildren(ico("issue", 34, 86, 26, "#3fb950"))), svgElement("text", { class: "ek-t", x: "56", y: "94" }, "Issue #42"), pill(290, 72, 70, "Public", "b")]];
      g = [
        g,
        [
          svgElement("text", { class: "ek-ti", x: "24", y: "146" }, "Can we upgrade to v2?"),
          svgElement("text", { class: "ek-tx", x: "24", y: "184" }, "Is v2 compatible with our"),
          svgElement("text", { class: "ek-tx", x: "24", y: "210" }, "internal integration?"),
          pill(24, 244, 130, "triage:agent", "y"),
          svgElement(
            "g",
            { class: "ek-who" },
            svgElement("circle", { cx: "196", cy: "258", r: "17" }),
            svgElement("image", { href: "assets/avatars/ducky.jpg", x: "181", y: "243", width: "30", height: "30", "clip-path": "url(#ekClip)" }),
            svgElement("text", { x: "222", y: "264" }, "Ducky opened")
          ),
          endGroup,
        ],
      ];
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "ek-cmt" })),
          svgElement("rect", { class: "ek-card c", x: "0", y: "340", width: "380", height: "200", rx: "16" }),
          bot(34, 380, 0.5, agBrand(AG).mark || "#d2a8ff"),
          svgElement("text", { class: "ek-t s", x: "58", y: "386" }, "AI agent commented"),
          pill(24, 406, 190, "Visible to everyone", "b"),
        ],
      ];
      g = [
        g,
        [
          svgElement("text", { class: "ek-tx", x: "24", y: "470" }, "v2 is ", svgElement("tspan", { class: "ek-hl" }, "compatible"), " with our"),
          svgElement("text", { class: "ek-tx", x: "24", y: "496" }, "internal integration."),
          svgElement("text", { class: "ek-tx", x: "24", y: "522" }, svgElement("tspan", { class: "ek-hl" }, "No migration"), " is required."),
          endGroup,
        ],
      ];
      g = [g, svgElement("text", { class: "ek-ft f6", x: "190", y: "582" }, "✓ no project name · no launch date")];
      // B: primary agent + output gate
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "ek-area", style: "--i:2" })),
          svgElement("rect", { class: "ek-card g", x: "440", y: "50", width: "380", height: "180", rx: "16" }),
          svgElement("circle", { cx: "500", cy: "118", r: "38", ...agentDisc(AG) }),
          bot(500, 120, 0.8, agFg(AG)),
        ],
      ];
      g = [g, [svgElement("text", { class: "ek-t", x: "556", y: "112" }, "Primary agent"), svgElement("text", { class: "ek-s", x: "556", y: "140" }, "public repo · untrusted")]];
      g = [g, [svgElement("rect", { class: "ek-task", x: "460", y: "176", width: "340", height: "38", rx: "10" }), svgElement("text", { class: "ek-m c", x: "630", y: "201" }, "task: check v2 compatibility"), endGroup]];
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "ek-area ek-gate", style: "--i:3" })),
          svgElement("rect", { class: "ek-card gt", x: "440", y: "300", width: "380", height: "240", rx: "16" }),
          svgElement("text", { class: "ek-t", x: "460", y: "338" }, "Output gate"),
          svgElement("text", { class: "ek-s", x: "460", y: "364" }, "only schema values leave"),
        ],
      ];
      g = [g, [svgElement("text", { class: "ek-m k", x: "460", y: "408" }, "compatibility"), svgElement("text", { class: "ek-m", x: "460", y: "434" }, svgElement("tspan", { class: "ek-opt" }, "compatible"), " | incompatible | unknown")]];
      g = [g, [svgElement("text", { class: "ek-m k", x: "460", y: "478" }, "migrationRequired"), svgElement("text", { class: "ek-m", x: "460", y: "504" }, "true | ", svgElement("tspan", { class: "ek-opt" }, "false")), endGroup]];
      g = [g, svgElement("text", { class: "ek-ft f5", x: "630", y: "582" }, "6 answers · 3 bits · within an 8-bit budget")];
      // C: enclave
      g = [g, [startGroup(svgElement("g", { class: "ek-area", style: "--i:4" })), svgElement("rect", { class: "ek-wall", x: "880", y: "40", width: "420", height: "510", rx: "24" }), startGroup(svgElement("g", { class: "ek-in" }))]];
      g = [g, [svgElement("rect", { class: "ek-card o", x: "910", y: "70", width: "360", height: "150", rx: "16" }), svgElement("circle", { cx: "970", cy: "143", r: "36", fill: "#db6d28" }), bot(970, 145, 0.75, "#f0f6fc")]];
      g = [g, [svgElement("text", { class: "ek-t", x: "1024", y: "136" }, "Enclave agent"), svgElement("text", { class: "ek-s", x: "1024", y: "164" }, "read-only · no network")]];
      g = [g, [svgElement("rect", { class: "ek-stat", x: "910", y: "236", width: "360", height: "38", rx: "19" }), svgElement("text", { id: "ekStat", class: "ek-m c", x: "1090", y: "261" }, "Waiting for task")]];
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "ek-resp" })),
          svgElement("rect", { x: "910", y: "290", width: "360", height: "96", rx: "14" }),
          svgElement("text", { class: "ek-m j", x: "928", y: "330" }, '{"compatibility": "compatible",'),
          svgElement("text", { class: "ek-m j", x: "928", y: "360" }, ' "migrationRequired": false}'),
        ],
      ];
      g = [g, [svgElement("g", { class: "ek-shield" }, ...deckChildren(svgElement("circle", { cx: "1252", cy: "304", r: "18" }), ico("shieldCheck", 1252, 304, 26))), endGroup]];
      g = [
        g,
        [
          svgElement(
            "g",
            { class: "ek-leak" },
            svgElement("rect", { x: "910", y: "406", width: "360", height: "110", rx: "14" }),
            svgElement("text", { class: "ek-tx r", x: "930", y: "446" }, '"Project Orchid launches'),
            svgElement("text", { class: "ek-tx r", x: "930", y: "472" }, 'June 12…"'),
            svgElement("text", { class: "ek-m x", x: "930", y: "502" }, "✗ not in schema · dropped")
          ),
          endGroup,
        ],
      ];
      g = [g, [svgElement("g", { class: "ek-clean" }, svgElement("rect", { x: "975", y: "372", width: "230", height: "60", rx: "10" }), svgElement("text", { x: "1090", y: "411" }, "CLEANED UP")), endGroup]];
      g = [g, svgElement("text", { class: "ek-ft f7", x: "1090", y: "582" }, "launched per question · destroyed after")];
      // D: private repo
      g = [g, [startGroup(svgElement("g", { class: "ek-area", style: "--i:5" })), svgElement("rect", { class: "ek-card o", x: "1360", y: "50", width: "400", height: "490", rx: "16" })]];
      g = [g, svgElement("g", { class: "ek-lock" }, ...deckChildren(svgElement("circle", { cx: "1396", cy: "92", r: "20" }), ico("repoLocked", 1396, 92, 22)))];
      g = [g, [svgElement("text", { class: "ek-t s", x: "1428", y: "99" }, "contoso/private-repo"), pill(1666, 126, 76, "Private", "o")]];
      g = [
        g,
        svgElement(
          "g",
          { class: "ek-file" },
          ...deckChildren(svgElement("rect", { x: "1380", y: "168", width: "360", height: "40", rx: "8" }), ico("file", 1406, 188, 20), svgElement("text", { class: "ek-m", x: "1428", y: "194" }, "README.md"))
        ),
      ];
      g = [
        g,
        svgElement(
          "g",
          { class: "ek-file ek-f2" },
          ...deckChildren(svgElement("rect", { x: "1380", y: "218", width: "360", height: "40", rx: "8" }), ico("file", 1406, 238, 20), svgElement("text", { class: "ek-m", x: "1428", y: "244" }, "compat-notes.md"))
        ),
      ];
      g = [
        g,
        svgElement(
          "g",
          { class: "ek-note" },
          svgElement("rect", { x: "1380", y: "276", width: "360", height: "74", rx: "10" }),
          svgElement("text", { class: "ek-tx", x: "1398", y: "306" }, "v2: compatible with integration"),
          svgElement("text", { class: "ek-tx", x: "1398", y: "334" }, "migration: not required")
        ),
      ];
      g = [
        g,
        svgElement(
          "g",
          { class: "ek-conf" },
          svgElement("rect", { x: "1380", y: "366", width: "360", height: "94", rx: "10" }),
          svgElement("text", { class: "ek-m x", x: "1398", y: "398" }, "CONFIDENTIAL"),
          svgElement("text", { class: "ek-tx", x: "1398", y: "434" }, "Project Orchid launches June 12")
        ),
      ];
      g = [g, [pill(1460, 484, 200, "authorized read access", "o"), endGroup]];
      // wires appear once both ends are on screen
      g = [g, startGroup(svgElement("g", { class: "ek-area", style: "--i:6" }))];
      g = [g, Object.entries(PATHS).map(([id, d]) => svgElement("path", { id: String(id), class: "ek-wire " + String(id === "ekP4" ? "r" : id === "ekP3" ? "o" : ""), d: String(d), ...(id === "ekP4" ? {} : { pathLength: "1" }) }))];
      g = [g, [svgElement("text", { class: "ek-wl", x: "865", y: "128" }, "broker"), svgElement("text", { class: "ek-wl o", x: "1316", y: "132" }, "read"), endGroup]];
      g = [g, svgElement("g", { class: "ek-x" }, ...deckChildren(svgElement("circle", { cx: "830", cy: "461", r: "16" }), ico("xCircle", 830, 461, 30)))];
      g = [g, svgElement("circle", { id: "ekDot", class: "ek-dot", r: "9" })];
      svg.replaceChildren(...deckChildren(g));
    };
    // blueprint footprint of the enclave behind the slide content
    const bp = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    bp.setAttribute("class", "ekb");
    bp.setAttribute("viewBox", "0 0 1920 1080");
    bp.setAttribute("aria-hidden", "true");
    {
      const L = 150,
        R = 1770,
        T = 150,
        B = 1000,
        k = 16,
        X1 = 560,
        X2 = 1330,
        Y1 = 560;
      const room = (x0, y0, x1, y1) => `M${x0} ${y0}H${x1}V${y1}H${x0}Z`;
      const dimH = (x0, x1, y, t) => [
        svgElement("path", { class: "dm ar", d: "M" + String(x0) + " " + String(y) + "H" + String(x1) }),
        svgElement("path", { class: "dm", d: "M" + String(x0) + " " + String(y - 14) + "V" + String(y + 6) + "M" + String(x1) + " " + String(y - 14) + "V" + String(y + 6) }),
        svgElement("text", { class: "c", x: String((x0 + x1) / 2), y: String(y - 8) }, t),
      ];
      const dimV = (y0, y1, x, t) => [
        svgElement("path", { class: "dm ar", d: "M" + String(x) + " " + String(y0) + "V" + String(y1) }),
        svgElement("path", { class: "dm", d: "M" + String(x - 6) + " " + String(y0) + "H" + String(x + 14) + "M" + String(x - 6) + " " + String(y1) + "H" + String(x + 14) }),
        svgElement("text", { class: "c", transform: "translate(" + String(x - 8) + "," + String((y0 + y1) / 2) + ") rotate(-90)" }, t),
      ];
      const door = (x, y, r, a0, a1) => {
        const p = a => [x + r * Math.cos(a), y + r * Math.sin(a)];
        const [sx, sy] = p(a0),
          [ex, ey] = p(a1);
        return svgElement("path", { class: "door", d: "M" + String(x) + " " + String(y) + "L" + String(sx) + " " + String(sy) + "A" + String(r) + " " + String(r) + " 0 0 1 " + String(ex) + " " + String(ey) });
      };
      let b = [
        startGroup(svgElement("defs")),
        svgElement("pattern", { id: "ekbG", width: "24", height: "24", patternUnits: "userSpaceOnUse" }, svgElement("path", { class: "gm", "data-cracktro-arrow": "ignore", d: "M24 0H0V24" })),
        svgElement("pattern", { id: "ekbGM", width: "120", height: "120", patternUnits: "userSpaceOnUse" }, svgElement("path", { class: "gM", "data-cracktro-arrow": "ignore", d: "M120 0H0V120" })),
      ];
      b = [b, svgElement("pattern", { id: "ekbHatch", width: "10", height: "10", patternUnits: "userSpaceOnUse", patternTransform: "rotate(45)" }, svgElement("path", { d: "M0 0V10", stroke: "#79c0ff38", "stroke-width": "2" }))];
      b = [
        b,
        [
          svgElement(
            "marker",
            { id: "ekbAr", viewBox: "0 0 10 10", refX: "5", refY: "5", markerWidth: "8", markerHeight: "8", orient: "auto-start-reverse" },
            svgElement("path", { "data-cracktro-arrow": "ignore", d: "M0 2L10 5L0 8Z", fill: "#79c0ff66" })
          ),
          endGroup,
        ],
      ];
      b = [b, [svgElement("rect", { width: "1920", height: "1080", fill: "url(#ekbG)" }), svgElement("rect", { width: "1920", height: "1080", fill: "url(#ekbGM)" })]];
      // thick outer wall, hatched between the two faces
      b = [b, svgElement("path", { class: "hz", "fill-rule": "evenodd", d: String(room(L, T, R, B)) + String(room(L + k, T + k, R - k, B - k)) })];
      b = [b, [svgElement("path", { class: "w dr", d: String(room(L, T, R, B)) }), svgElement("path", { class: "w dr", d: String(room(L + k, T + k, R - k, B - k)) })]];
      // interior partitions with door gaps
      b = [
        b,
        svgElement("path", {
          class: "w2 dr",
          d:
            "M" +
            String(X1) +
            " " +
            String(T + k) +
            "V" +
            String(Y1 - 70) +
            "M" +
            String(X1) +
            " " +
            String(Y1 + 30) +
            "V" +
            String(B - k) +
            "M" +
            String(X2) +
            " " +
            String(T + k) +
            "V" +
            String(Y1 - 140) +
            "M" +
            String(X2) +
            " " +
            String(Y1 - 40) +
            "V" +
            String(B - k) +
            "M" +
            String(X2) +
            " " +
            String(Y1) +
            "H" +
            String(R - 300) +
            "M" +
            String(R - 220) +
            " " +
            String(Y1) +
            "H" +
            String(R - k),
        }),
      ];
      b = [b, [[door(X1, Y1 - 70, 100, Math.PI / 2, Math.PI), door(X2, Y1 - 140, 100, Math.PI / 2, 0)], door(R - 300, Y1, 80, 0, -Math.PI / 2)]];
      // centre lines and section marks
      b = [b, svgElement("path", { class: "cl", d: "M" + String(L - 60) + " 575H" + String(R + 20) + "M960 " + String(T - 40) + "V" + String(B + 20) })];
      b = [
        b,
        [
          [L - 80, 575],
          [960, T - 60],
        ].map(([x, y]) => [svgElement("circle", { cx: String(x), cy: String(y), r: "16", class: "w2" }), svgElement("text", { class: "c", x: String(x), y: String(y + 5) }, "A")]),
      ];
      // room tags (placed where slide content does not cover them)
      b = [
        b,
        [
          svgElement("text", { x: String(L + 34), y: String(B - 34) }, "01 BROKER AIRLOCK"),
          svgElement("text", { x: String(X1 + 34), y: String(B - 34) }, "02 AGENT CELL · NO NETWORK"),
          svgElement("text", { x: String(X2 + 34), y: String(B - 34) }, "03 OUTPUT GATE · SCHEMA ONLY"),
          svgElement("text", { x: String(R - 34), y: String(T + 48), style: "text-anchor:end" }, "04 READ PORT · RO"),
        ],
      ];
      // dimensions
      b = [b, [[[[dimH(L, X1, 1040, "410"), dimH(X1, X2, 1040, "770")], dimH(X2, R, 1040, "440")], dimV(T, Y1, 1835, "410")], dimV(Y1, B, 1835, "440")]];
      // north arrow + title block
      b = [
        b,
        svgElement(
          "g",
          { transform: "translate(1420,78)" },
          svgElement("circle", { r: "26", class: "w2" }),
          svgElement("path", { "data-cracktro-arrow": "ignore", d: "M0 -34L8 0H-8Z", fill: "#79c0ff59" }),
          svgElement("text", { class: "c", y: "-40" }, "N")
        ),
      ];
      b = [b, [svgElement("rect", { class: "w2", x: "1480", y: "34", width: "380", height: "92" }), svgElement("path", { class: "w2", d: "M1480 82H1860M1700 82V126" })]];
      b = [b, [svgElement("text", { class: "big", x: "1496", y: "66" }, "ENCLAVE · FOOTPRINT"), svgElement("text", { x: "1496", y: "110" }, "PLAN · SINGLE USE"), svgElement("text", { x: "1716", y: "110" }, "DWG EK-01")]];
      bp.replaceChildren(...deckChildren(b));
    }
    // the wall's pulsing glow, blurred once in its own layer and faded by opacity so it never repaints the diagram
    const glow = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    glow.setAttribute("class", "ek-glow");
    glow.setAttribute("viewBox", "0 0 1800 600");
    glow.setAttribute("aria-hidden", "true");
    glow.replaceChildren(...deckChildren(svgElement("rect", { x: "880", y: "40", width: "420", height: "510", rx: "24" })));
    // [time, path, stage label, sound]
    const STEPS = [
      [400, "ekP1", "Waiting for task", () => sfx.pop(0)],
      [1300, "ekP2", "Launching enclave…", () => sfx.key()],
      [2300, "ekP3", "Reading private repo…", () => sfx.key(0.6)],
      [3600, "ekP4", "Checking response…", () => sfx.block(true)],
      [5000, "ekP5", "Response matches schema", () => (sfx.route(2), sfx.review())],
      [6400, "ekP6", "Answer posted", () => sfx.notify()],
      [7800, null, "Analysis ended · enclave cleaned up", () => sfx.pop(4)],
    ];
    const CYC = 11000,
      DUR = 750;
    let built = false,
      t0 = 0,
      stage = -1;
    const setStage = k => {
      stage = k;
      svg.setAttribute(
        "class",
        "ek-svg" +
          STEPS.slice(0, k + 1)
            .map((_, i) => " s" + (i + 1))
            .join("")
      );
      const st = svg.querySelector("#ekStat");
      if (st) st.textContent = k >= 1 ? STEPS[k][2] : "Waiting for task";
    };
    return {
      group: "security",
      evidence: {
        kind: "markdown",
        title: "The documented enclaves contract",
        file: "docs/src/content/docs/experimental/enclaves.md",
        first: 6,
        lines: [
          "The top-level `enclaves` array enables finite-disclosure access to approved private repositories. The compiler registers `enclave_run_script` or `enclave_run_agent` from the keyed entries present on the `awf-enclave` MCP route. Omit the array to disable enclaves.",
          "",
          "Enclaves require AWF network isolation, which every supported `sandbox.agent.runtime` profile provides, so the compiler launches mcpg in bridge mode and AWF can attach it to the isolated topology.",
        ],
        mark: [6, 8],
        note: "The enclaves reference: a top-level enclaves array grants finite-disclosure access to approved private repositories, and enclaves require AWF network isolation.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/experimental/enclaves.md?plain=1#L6-L8",
      },
      experimental: "enclaves",
      notes:
        "What: Experimental, an illustrative flow with a synthetic issue, project and date. A public issue asks about an internal integration. The public agent never reads the private repository; a trusted broker launches a single-use, read-only enclave agent there. Its output gate drops free text: only schema values leave, here six answers within an eight-bit budget. Then the enclave is destroyed.\nWhy: In the real GitLost attack, a public issue made a privileged agent leak private contents. Enclaves bound what crosses to public.\nWhen: Consider them when public answers depend on private repositories.",
      enter() {
        if (!built) {
          built = true;
          build();
        }
        t0 = 0;
        setStage(-1);
      },
      tick(t) {
        if (!t0) t0 = t;
        // hold the flow until every card and wire has risen in
        const LEAD = 1900,
          u = t - t0 < LEAD ? -1 : (t - t0 - LEAD) % CYC;
        let k = -1;
        for (let i = 0; i < STEPS.length; i++) if (u >= STEPS[i][0]) k = i;
        if (k !== stage) {
          setStage(k);
          if (k >= 0) STEPS[k][3]();
        }
        const dot = svg.querySelector("#ekDot");
        if (!dot) return;
        const s = k >= 0 ? STEPS[k] : null;
        const p = s && s[1] && u < s[0] + DUR ? svg.querySelector("#" + s[1]) : null;
        svg.querySelectorAll(".ek-wire").forEach(w => w.classList.toggle("hot", !!p && w === p));
        if (!p) {
          dot.style.opacity = 0;
          return;
        }
        const v = Math.min(1, (u - s[0]) / DUR),
          e = v < 0.5 ? 2 * v * v : 1 - (-2 * v + 2) ** 2 / 2,
          pt = p.getPointAtLength(e * p.getTotalLength());
        dot.setAttribute("cx", pt.x);
        dot.setAttribute("cy", pt.y);
        dot.setAttribute("class", "ek-dot " + (s[1] === "ekP4" ? "r" : s[1] === "ekP3" ? "o" : ""));
        dot.style.opacity = 1;
      },
      el: h(
        "section",
        { class: "slide ek" },
        bp,
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Cross-repo flows · no private-to-public leaks"), h("h2", {}, letters("Need-to-know "), letters("enclaves", "l-grad"))),
        glow,
        svg
      ),
    };
  },
});
