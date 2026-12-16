window.CracktroDeck.slide({
  id: "multi-device-tester",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, kpi, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Multi-device tester: a daily agent opens the docs on phone, tablet and desktop viewports, files what breaks as one severity report, Copilot fixes it and the next run re-tests
    resetIndex();
    const VW = 2160,
      VH = 680,
      PY = 168,
      PH = 372,
      AY = 300,
      RX = 1280,
      RW = 360,
      FX = 1760,
      FW = 370;
    const ico = aw.icon;
    // wraps custom markup in an evidence node: the runtime's button attributes and a dashed halo [x, y, w, h, rx] behind it
    const evg = ({ evidence }, [hx, hy, hw, hh, hr], inner) => {
      const el = aw.agent({ x: 0, y: 0, evidence });
      el.setAttribute("class", "fm-tooltip fm-evidence");
      el.replaceChildren(...deckChildren([svgElement("rect", { class: "fm-halo", x: String(hx), y: String(hy), width: String(hw), height: String(hh), rx: String(hr) }), inner]));
      return el;
    };
    const agent = (id, c, y, w, label, cls, ev) => {
      const x = c - (w - 34) / 2;
      return evg(
        ev,
        [x - 42, y - 42, w + 56, 84, 42],
        svgElement(
          "g",
          { class: "fm-task", id: String(id) },
          ...deckChildren(
            svgElement("g", { class: "fm-pill " + String(cls) }, svgElement("rect", { x: String(x), y: String(y - 25), width: String(w), height: "50", rx: "25" }), svgElement("text", { x: String(x + 18 + w / 2), y: String(y + 8) }, label)),
            "\n      ",
            svgElement("circle", { cx: String(x), cy: String(y), r: "34", fill: String(cls ? "#238636" : "#8957e5") }),
            ico("copilot", x, y + 1, 38)
          )
        )
      );
    };
    // illustrative viewports: [x, y, w, h, label, card columns, card rows, nav, evidence]; the tablet's header links overflow
    const DEV = [
      [
        70,
        170,
        170,
        350,
        "phone · 390×844",
        1,
        3,
        "burger",
        {
          evidence: {
            kind: "markdown",
            title: "Real phone viewports",
            file: ".github/workflows/daily-multi-device-docs-tester.md",
            first: 189,
            lines: ["## Step 2: Device Configuration", "", "Test these device types based on input `${{ inputs.devices }}`:", "", "**Mobile:** iPhone 12 (390x844), iPhone 12 Pro Max (428x926), Pixel 5 (393x851), Galaxy S21 (360x800)"],
            mark: [193],
            note: "The tester's prompt lists four phone viewports, starting with the iPhone 12 at 390×844.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L189-L193",
          },
        },
      ],
      [
        300,
        170,
        270,
        350,
        "tablet · 768×1024",
        2,
        2,
        "overflow",
        {
          evidence: {
            kind: "markdown",
            title: "Real tablet viewports",
            file: ".github/workflows/daily-multi-device-docs-tester.md",
            first: 191,
            lines: [
              "Test these device types based on input `${{ inputs.devices }}`:",
              "",
              "**Mobile:** iPhone 12 (390x844), iPhone 12 Pro Max (428x926), Pixel 5 (393x851), Galaxy S21 (360x800)",
              "**Tablet:** iPad (768x1024), iPad Pro 11 (834x1194), iPad Pro 12.9 (1024x1366)",
            ],
            mark: [194],
            note: "Three tablet viewports follow, starting with the iPad at 768×1024.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L191-L194",
          },
        },
      ],
      [
        650,
        170,
        560,
        315,
        "desktop · 1920×1080",
        3,
        2,
        "links",
        {
          evidence: {
            kind: "markdown",
            title: "Real desktop viewports",
            file: ".github/workflows/daily-multi-device-docs-tester.md",
            first: 193,
            lines: [
              "**Mobile:** iPhone 12 (390x844), iPhone 12 Pro Max (428x926), Pixel 5 (393x851), Galaxy S21 (360x800)",
              "**Tablet:** iPad (768x1024), iPad Pro 11 (834x1194), iPad Pro 12.9 (1024x1366)",
              "**Desktop:** HD (1366x768), FHD (1920x1080), 4K (2560x1440)",
            ],
            mark: [195],
            note: "Three desktop viewports, including FHD at 1920×1080, bring the matrix to ten.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L193-L195",
          },
        },
      ],
    ];
    const page = ([x, y, w, h, , cols, rows, nav]) => {
      const sx = x + 8,
        sy = y + 8,
        sw = w - 16,
        sh = h - 16;
      let s = [
        svgElement("rect", { class: "mdt-hdr", x: String(sx), y: String(sy), width: String(sw), height: "28", rx: "4" }),
        svgElement("rect", { class: "mdt-logo", x: String(sx + 10), y: String(sy + 7), width: "14", height: "14", rx: "3" }),
      ];
      const burger = cls => [8, 14, 20].map(d => svgElement("line", { class: "mdt-burger " + String(cls), x1: String(sx + sw - 30), x2: String(sx + sw - 12), y1: String(sy + d), y2: String(sy + d) }));
      if (nav === "burger") s = [s, burger("")];
      if (nav === "links") for (let i = 0; i < 4; i++) s = [s, svgElement("rect", { class: "mdt-nav", x: String(sx + sw - 12 - 36 - i * 44), y: String(sy + 10), width: "36", height: "8", rx: "4" })];
      if (nav === "overflow") {
        for (let i = 0; i < 4; i++) s = [s, svgElement("rect", { class: "mdt-nav" + String(450 + i * 44 + 36 > x + w ? " ov" : ""), x: String(450 + i * 44), y: String(sy + 10), width: "36", height: "8", rx: "4" })];
        s = [s, [burger("alt"), svgElement("rect", { class: "mdt-ov", id: "mdtOv", x: String(x + w - 12), y: String(sy + 2), width: String(450 + 4 * 44 - 8 - (x + w) + 18), height: "24", rx: "4" })]];
      }
      s = [s, svgElement("rect", { class: "mdt-hero", x: String(sx + 12), y: String(sy + 46), width: String(sw * 0.6), height: "14", rx: "4" })];
      s = [
        s,
        [
          svgElement("rect", { class: "mdt-txt", x: String(sx + 12), y: String(sy + 70), width: String(sw * 0.8), height: "7", rx: "3" }),
          svgElement("rect", { class: "mdt-txt", x: String(sx + 12), y: String(sy + 84), width: String(sw * 0.5), height: "7", rx: "3" }),
        ],
      ];
      const cy = sy + 106,
        gap = 10,
        cw = (sw - 24 - gap * (cols - 1)) / cols,
        ch = (sh - 106 - 12 - gap * (rows - 1)) / rows;
      for (let r = 0; r < rows; r++) for (let c = 0; c < cols; c++) s = [s, svgElement("rect", { class: "mdt-card", x: String(sx + 12 + c * (cw + gap)), y: String(cy + r * (ch + gap)), width: String(cw), height: String(ch), rx: "6" })];
      return s;
    };
    // an illustrative, simplified report and fix
    const PANELS = [
      [
        RX,
        RW,
        "docs report",
        "ISSUE",
        [
          ["h", "### Results"],
          ["pass", "● Passed: 9 devices"],
          ["fail", "● Critical: 1"],
          ["", "tablet 768×1024:"],
          ["", "  header links spill"],
          ["", "  48px past the edge"],
          ["fn", "→ assign to Copilot"],
        ],
        {
          evidence: {
            kind: "yaml",
            title: "Real report issue",
            file: ".github/workflows/daily-multi-device-docs-tester.md",
            first: 49,
            lines: ["  create-issue:", "    expires: 2d", "    labels: [cookie]"],
            mark: [49, 51],
            note: "The tester files its report through create-issue; it expires after two days and carries the cookie label that queues it for Copilot.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L49-L51",
          },
        },
      ],
      [
        FX,
        FW,
        "fix tablet header",
        "PR",
        [
          ["fn", "custom.css"],
          ["", "  hamburger below"],
          ["", "- max-width: 767px"],
          ["add", "+ max-width: 1023px"],
          ["fn", "mobile-responsive.spec"],
          ["add", "+ no overflow at 768"],
          ["pass", "✓ merged"],
        ],
        {
          evidence: {
            kind: "markdown",
            title: "Real Copilot fix PR",
            file: "docs/src/content/docs/patterns/research-plan-assign-ops.md",
            first: 94,
            lines: [
              "When an issue is labeled `plan` and has no assignee,",
              "assign it to Copilot and add a comment indicating",
              "automated assignment.",
              "```",
              "",
              "For multi-issue plans, assignments can run in parallel—Copilot works independently on each issue and opens separate PRs.",
            ],
            mark: [99],
            note: "Once an issue is assigned to Copilot, it works on it independently and opens a pull request with the fix.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L94-L99",
          },
        },
      ],
    ];
    // [edge id, path, color, label, lx, ly]
    const EDGES = [
      ["mdtE0", "M124 106 H345", "p", ["daily"], 236, 90],
      ["mdtE1", `M693 106 H${RX + RW / 2} V${PY - 8}`, "p", ["findings by severity"], 1010, 90],
      ["mdtE2", `M${RX + RW + 6} ${AY} H${FX - 8}`, "p", ["assign"], 1700, AY - 22],
      ["mdtE3", `M1800 ${PY + PH + 4} V609`, "p", ["review"], 1858, 586],
      ["mdtE4", "M1764 645 H435 V572", "g", ["merged · next run re-tests"], 1360, 631],
    ];
    let g = svgElement("defs", {}, ...deckChildren(aw.avatarClip("mdtClip"), "\n      ", aw.arrow("mdtP", "#ab7df8"), "\n      ", aw.arrow("mdtG", "#3fb950")));
    g = [
      g,
      aw.lanes(
        [
          [0, 1250, "BROWSE · 10 VIEWPORTS"],
          [1250, 1700, "REPORT"],
          [1700, VW, "FIX"],
        ],
        { id: "mdtLane", width: VW, height: VH - 90 }
      ),
    ];
    DEV.forEach((d, i) => {
      const [x, y, w, h, label, , , , ev] = d;
      let s = [startGroup(svgElement("g", { class: "mdt-dev", id: "mdtD" + String(i) })), svgElement("rect", { class: "mdt-frame", x: String(x), y: String(y), width: String(w), height: String(h), rx: String(i === 2 ? 10 : 22) })];
      if (i === 2)
        s = [
          s,
          [
            svgElement("rect", { class: "mdt-stand", x: String(x + w / 2 - 20), y: String(y + h), width: "40", height: "24" }),
            svgElement("rect", { class: "mdt-stand", x: String(x + w / 2 - 80), y: String(y + h + 24), width: "160", height: "8", rx: "4" }),
          ],
        ];
      s = [s, [page(d), svgElement("text", { class: "mdt-lbl", x: String(x + w / 2), y: "550" }, label)]];
      s = [s, svgElement("g", { class: "mdt-b g", id: "mdtOk" + String(i) }, svgElement("circle", { cx: String(x + w), cy: String(y), r: "20" }), svgElement("text", { x: String(x + w), y: String(y + 8) }, "✓"))];
      if (i === 1) s = [s, svgElement("g", { class: "mdt-b r", id: "mdtBad1" }, svgElement("circle", { cx: String(x + w), cy: String(y), r: "20" }), svgElement("text", { x: String(x + w), y: String(y + 8) }, "✗"))];
      g = [g, evg(ev, [x - 12, y - 21, w + 36, 583 - y, 16], [s, endGroup])];
    });
    g = [g, svgElement("rect", { class: "sdd-scan", id: "mdtScan", x: "0", y: "0", width: "0", height: "5", rx: "2" })];
    g = [g, svgElement("text", { class: "sdd-stamp g", id: "mdtStamp", x: "930", y: "606", "text-anchor": "middle" }, "noop · 10 of 10 devices passed")];
    const sp = s => s.replace(/ /g, "\u00a0");
    PANELS.forEach(([x, w, file, tag, lines, ev], i) => {
      let s = [
        startGroup(svgElement("g", { class: "sdd-panel", id: "mdtP" + String(i) })),
        svgElement("rect", { class: "sdd-card", x: String(x), y: String(PY), width: String(w), height: String(PH), rx: "16" }),
        "\n        ",
        svgElement("line", { class: "sdd-hd", x1: String(x), y1: String(PY + 50), x2: String(x + w), y2: String(PY + 50) }),
        "\n        ",
        svgElement("text", { class: "sdd-file", x: String(x + 22), y: String(PY + 33) }, file),
        svgElement("text", { class: "sdd-tag", x: String(x + w - 22), y: String(PY + 32) }, tag),
      ];
      lines.forEach(([c, t], j) => (s = [s, svgElement("text", { class: "sdd-ln " + String(c), id: "mdtL" + String(i) + "_" + String(j), x: String(x + 22), y: String(PY + 88 + j * 40) }, sp(t))]));
      g = [g, evg(ev, [x - 8, PY - 8, w + 16, PH + 16, 22], [s, endGroup])];
    });
    for (const [id, d, c, lab, lx, ly] of EDGES) {
      g = [g, svgElement("path", { class: "fm-wire " + String(c), id: String(id), d: String(d), "marker-end": "url(#mdt" + String(c === "g" ? "G" : "P") + ")" })];
      g = [g, svgElement("text", { class: "mra-l " + String(c), x: String(lx), y: String(ly), "text-anchor": "middle" }, lab[0])];
    }
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "yaml",
            title: "Real tester schedule",
            file: ".github/workflows/daily-multi-device-docs-tester.md",
            first: 6,
            lines: [
              "on:",
              "  schedule: daily",
              "  workflow_dispatch:",
              "    inputs:",
              "      devices:",
              "        description: 'Device types to test (comma-separated: mobile,tablet,desktop)'",
              "        required: false",
              "        default: 'mobile,tablet,desktop'",
            ],
            mark: [7, 13],
            note: "The docs tester runs daily and defaults to mobile, tablet and desktop devices.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L6-L13",
          },
        },
        [48, 66, 80, 80, 40],
        svgElement("g", { class: "fm-task", id: "mdtSched" }, ...deckChildren(aw.badge({ x: 88, y: 106, r: 32, icon: "calendar", size: 30 })))
      ),
    ];
    g = [
      g,
      [
        agent("mdtTester", 520, 106, 300, "Multi-Device Tester", "", {
          evidence: {
            kind: "markdown",
            title: "Real tester mission",
            file: ".github/workflows/daily-multi-device-docs-tester.md",
            first: 157,
            lines: [
              "## Your Mission",
              "",
              "Start the documentation preview server and perform comprehensive multi-device testing. Test layout responsiveness, accessibility, interactive elements, and visual rendering across all device types. Use a single Playwright browser instance for efficiency.",
            ],
            mark: [159],
            note: "The agent starts the docs preview server and drives one Playwright browser across every device type.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L157-L159",
          },
        }),
        agent("mdtCopilot", 1960, 106, 200, "Copilot", "g", {
          evidence: {
            kind: "yaml",
            title: "Real cookie hand-off",
            file: ".github/workflows/issue-monster.md",
            first: 547,
            lines: ["  assign-to-agent:", "    name: copilot", "    allowed: [copilot]", "    required-labels: [cookie]"],
            mark: [547, 550],
            note: "Issue Monster assigns cookie-labelled issues, such as the tester's report, to the Copilot coding agent.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L547-L550",
          },
        }),
      ],
    ];
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "markdown",
            title: "Real developer review",
            file: "docs/src/content/docs/patterns/research-plan-assign-ops.md",
            first: 103,
            lines: [
              "Copilot's pull request is reviewed by a human maintainer. The maintainer checks correctness, runs tests, and merges. The tracking issue created in Phase 2 closes automatically when all sub-issues are resolved.",
              "",
              "## End-to-End Example",
              "",
              'A typical `go-fan` cycle spans two days: Monday morning the workflow creates an issue such as *"[go-fan] Go Module Review: spf13/cobra"* with recommendations like adopting `SetContext` and moving shared setup into `PersistentPreRunE`. That afternoon a developer runs `/plan`, which creates a `[plan] cobra improvements` tracking issue plus three sub-issues (context propagation, `PersistentPreRunE` refactor, and cancellation tests) and assigns the first two to Copilot. By Tuesday, the developer reviews the resulting PRs, requests any needed tweaks, and merges them; the tracking issue closes automatically once the sub-issues are resolved.',
            ],
            mark: [103, 107],
            note: "A person reviews Copilot's pull request, checks it and merges it.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L103-L107",
          },
        },
        [1760, 606, 262, 74, 37],
        svgElement(
          "g",
          { class: "fm-task", id: "mdtDev" },
          svgElement("g", { class: "fm-pill b" }, svgElement("rect", { x: "1800", y: "620", width: "210", height: "50", rx: "25" }), svgElement("text", { x: String(1800 + 18 + 105), y: "653" }, "Developer")),
          "\n      ",
          svgElement("circle", { cx: "1800", cy: "645", r: "34", fill: "#0d1117", stroke: "#4493f8", "stroke-width": "3" }),
          svgElement("image", { href: "assets/avatars/ducky.jpg", x: "1769", y: "614", width: "62", height: "62", "clip-path": "url(#mdtClip)" })
        )
      ),
    ];
    g = [g, svgElement("circle", { class: "fm-dot sdd-dot", r: "9" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg mra-svg sdd-svg dh-svg mdt-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".sdd-dot"),
      scan = $("mdtScan");
    const cues = aw.cues({ svg, dot, pop: k => sfx.pop(k) });
    const CYC = 18000;
    let t0 = 0,
      cyc = -1,
      scanning = null;
    const on = (id, cls = "on") => $(id).classList.add(cls);
    const off = (id, cls = "on") => $(id).classList.remove(cls);
    const script = () => {
      const { at, flight } = cues.clear();
      at(200, () => (on("mdtLane0"), on("mdtSched")));
      flight(500, "mdtE0", 500, "#ab7df8", 0);
      at(1000, () => (on("mdtTester"), sfx.key(0.6)));
      DEV.forEach((_, i) => {
        const s = 1300 + i * 1000;
        at(s, () => (on(`mdtD${i}`), (scanning = { i, start: s })));
        at(s + 900, () => {
          scanning = null;
          scan.style.opacity = 0;
          if (i === 1) {
            on("mdtD1", "bad");
            on("mdtOv");
            on("mdtBad1");
            sfx.omen();
          } else {
            on(`mdtD${i}`, "ok");
            on(`mdtOk${i}`);
            sfx.pop(2 + i);
          }
        });
      });
      flight(4500, "mdtE1", 1100, "#ab7df8", 5);
      at(5600, () => (on("mdtLane1"), on("mdtP0")));
      [0, 1, 2, 3, 4, 5, 6].forEach(j => at(5800 + j * 230, () => (on(`mdtL0_${j}`), sfx.key(0.5))));
      at(7500, () => (on("mdtP0", "bad"), sfx.notify()));
      flight(7800, "mdtE2", 600, "#ab7df8", 6);
      at(8400, () => (on("mdtLane2"), on("mdtCopilot"), on("mdtP1"), sfx.key(0.8)));
      [0, 1, 2, 3, 4, 5].forEach(j => at(8700 + j * 300, () => (on(`mdtL1_${j}`), sfx.key(0.5))));
      at(9500, () => on("mdtL1_2", "gone"));
      flight(10400, "mdtE3", 500, "#ab7df8", 7);
      at(10900, () => (on("mdtDev"), sfx.review()));
      at(11600, () => (on("mdtL1_6"), on("mdtP1", "ok"), sfx.pop(8)));
      flight(11900, "mdtE4", 1700, "#3fb950", 7);
      at(13600, () => (on("mdtD1", "fixed"), off("mdtD1", "bad"), off("mdtBad1"), on("mdtOk1"), on("mdtD1", "ok"), off("mdtP0", "bad"), on("mdtP0", "ok"), sfx.pop(9)));
      at(14100, () => (on("mdtStamp"), sfx.pop(8)));
    };
    // measured: every "🔍 Multi-Device Docs Testing Report" issue by day since 7 Dec 2025, coloured by how it closed;
    // s = merged PR changed the docs site, t = merged PR changed the tester workflow, o = merged PR elsewhere, x = no merged PR
    const REPORTS = [
      [0, "t"],
      [14, "t"],
      [15, "x"],
      [24, "s"],
      [36, "s"],
      [48, "x"],
      [51, "s"],
      [78, "x"],
      [78, "x"],
      [98, "s"],
      [101, "s"],
      [102, "s"],
      [103, "x"],
      [104, "o"],
      [105, "s"],
      [106, "s"],
      [107, "s"],
      [108, "s"],
      [109, "s"],
      [112, "x"],
      [113, "s"],
      [116, "s"],
      [119, "s"],
      [130, "s"],
      [134, "s"],
      [135, "s"],
      [136, "x"],
      [137, "s"],
      [138, "s"],
      [139, "s"],
      [140, "s"],
      [141, "s"],
      [152, "x"],
      [193, "x"],
      [197, "x"],
      [199, "x"],
      [200, "x"],
      [209, "t"],
      [211, "x"],
      [217, "s"],
      [218, "t"],
      [219, "t"],
      [222, "t"],
      [230, "t"],
      [241, "x"],
      [243, "s"],
      [244, "o"],
      [245, "t"],
      [258, "s"],
      [267, "x"],
      [279, "x"],
      [287, "x"],
      [292, "x"],
      [296, "x"],
      [324, "x"],
      [328, "s"],
      [329, "x"],
      [331, "s"],
      [335, "t"],
      [337, "x"],
      [343, "s"],
    ];
    const CL = { s: ["s", 50], t: ["p", 36], o: ["o", 30], x: ["x", 16] };
    const TW = 540,
      TX = d => 10 + (d * (TW - 20)) / 346;
    let tl = [
      svgElement("text", { class: "t", x: "0", y: "16" }, "61 REPORTS · ", svgElement("tspan", { class: "s" }, "28 SITE"), " · ", svgElement("tspan", { class: "p" }, "9 TESTER"), " · 2 OTHER FIXES"),
      svgElement("line", { class: "ax", x1: "0", y1: "96", x2: String(TW), y2: "96" }),
    ];
    REPORTS.forEach(([d, s], i) => {
      const [cls, hh] = CL[s];
      tl = [tl, svgElement("rect", { class: String(cls), style: "--i:" + String(i), x: String(TX(d) - 2), y: String(96 - hh), width: "4", height: String(hh), rx: "1" })];
    });
    [
      [25, "Jan"],
      [84, "Mar"],
      [145, "May"],
      [206, "Jul"],
      [268, "Sep"],
      [329, "Nov"],
    ].forEach(([d, m]) => (tl = [tl, svgElement("text", { class: "m", x: String(TX(d)), y: "118" }, m)]));
    const tlSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    tlSvg.setAttribute("class", "dhm-tl mdm-tl");
    tlSvg.setAttribute("width", TW);
    tlSvg.setAttribute("height", 122);
    tlSvg.replaceChildren(...deckChildren(tl));
    const mdm = h(
      "div",
      { class: "dhm" },
      h("div", { class: "dhm-k" }, kpi("61", "daily reports", "filed"), kpi("39", "fixed by", ["merged PRs", h("br"), h("i", {}, "35 by Copilot")]), kpi("28", "docs site", "fixes", "g"), kpi("6.5 h", "median", "report → merge")),
      tlSvg
    );
    const reset = () => {
      svg.querySelectorAll(".on, .hot, .ok, .bad, .gone, .fixed").forEach(x => x.classList.remove("on", "hot", "ok", "bad", "gone", "fixed"));
      scan.style.opacity = 0;
      dot.style.opacity = 0;
      scanning = null;
      script();
    };
    return {
      group: "process",
      under: "docs",
      notes:
        "What: The devices, report, fix and review in the loop are an illustrative example. Daily, gh-aw's Multi-Device Docs Tester builds the docs, starts a preview server in the sandbox and drives a browser with Playwright across ten phone, tablet and desktop viewports, checking layout, accessibility and navigation. It calls noop if all passes, or files one report grouped by severity; reports expire after two days. Measured, snapshot 15 November 2026: 61 reports from 7 December 2025, 343 days; 39 closed by merged pull requests, 35 by Copilot, 28 fixing the site and 9 the tester; median 6.5 hours from report to merge; 19 expired unaddressed.\nWhy: Responsive breakage is easy to miss in desktop review.\nWhen: Use it for user-facing sites viewed on many devices.",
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
        if (scanning) {
          const [x, y, w, hh] = DEV[scanning.i],
            f = Math.min(1, (u - scanning.start) / 900);
          scan.style.opacity = 1;
          scan.setAttribute("x", x + 8);
          scan.setAttribute("width", w - 16);
          scan.setAttribute("y", y + 8 + f * (hh - 24));
        }
      },
      el: h(
        "section",
        { class: "slide" },
        h(
          "div",
          { class: "slide-head" },
          h("div", { class: "kicker" }, "Every day an agent opens the docs on phones, tablets and desktops, and Copilot fixes what breaks"),
          h("h2", {}, letters("Multi-device "), letters("tester", "l-grad"))
        ),
        svg,
        mdm,
        h("div", { class: "dhm-cap" }, "MEASURED · snapshot 15 Nov 2026 · reports 7 Dec 2025–15 Nov 2026 (343 d) · loop illustrative")
      ),
    };
  },
});
