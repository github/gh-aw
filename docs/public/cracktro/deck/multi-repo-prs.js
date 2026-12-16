window.CracktroDeck.slide({
  id: "multi-repo-prs",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, xStage, xSvg }) => {
    // Multi-repo PRs: one run checks out two repositories with a read-only GitHub App, the agent edits both without a
    // token, and the safe-outputs job uses a second, write-capable App to open one pull request in each repository
    resetIndex();
    const BLUE = "#4493f8",
      BLUE2 = "#79c0ff",
      ORANGE = "#db6d28",
      ORANGE2 = "#ffa657";
    const ico = (n, x, y, sz, fill = null) => aw.icon(n, x, y, sz, fill);
    // abbreviated front matter: [text, role (r read · w write · p pull requests · "" none)]; "..." marks omitted details
    const YAML = [
      ["checkout:", ""],
      ["  - repository: octo-org/api", "r"],
      ["    github-app: ...", "r"],
      ["  - ...", "r"],
      ["safe-outputs:", ""],
      ["  github-app: ...", "w"],
      ["  create-pull-request:", "p"],
      ["    allowed-repos: [...]", "p"],
      ["    max: 2", "p"],
    ];
    const ROLE = { r: [BLUE, 1, 3], w: [ORANGE, 4, 6], p: ["#ab7df8", 3, 5] };
    const LH = 36,
      CY = 145,
      TOP = CY + 88;
    const yamlLine = (l, y) => {
      const m = l.match(/^(\s*(?:- )?)([\w-]+:)(.*)$/);
      if (!m) return svgElement("text", { class: "mrp-c", x: "34", y: String(y), "xml:space": "preserve", style: "fill:#9198a1" }, l.replace(/ /g, "\u00a0"));
      const [, ind, key, val] = m;
      return svgElement(
        "text",
        { class: "mrp-c", x: "34", y: String(y), "xml:space": "preserve" },
        ind.replace(/ /g, "\u00a0"),
        svgElement("tspan", { style: "fill:" + String(ind ? "#7ee787" : "#d2a8ff") }, key),
        svgElement("tspan", { style: "fill:" + String(val.includes("...") ? "#9198a1" : "#a5d6ff") }, val)
      );
    };
    let g = [];
    // abbreviated front matter card with role bars and step highlights
    g = [
      g,
      [
        svgElement("rect", { class: "card", x: "0", y: String(CY), width: "480", height: "410", rx: "16" }),
        svgElement("text", { class: "k", x: "24", y: String(CY + 34) }, "workflow.md · front matter"),
        svgElement("line", { x1: "0", y1: String(CY + 50), x2: "480", y2: String(CY + 50), stroke: "#3d444d" }),
      ],
    ];
    YAML.forEach(([l, r], i) => {
      const y = TOP + i * LH;
      if (r) {
        const [c, s, e] = ROLE[r];
        g = [g, svgElement("rect", { x: "14", y: String(y - 25), width: "4", height: String(LH), fill: String(c) })];
        g = [g, svgElement("rect", { class: "x", "data-s": String(s), "data-e": String(e), x: "18", y: String(y - 25), width: "448", height: String(LH), fill: String(c) + "26" })];
      }
      g = [g, yamlLine(l, y)];
    });
    g = [
      g,
      [
        svgElement("text", { x: "456", y: String(TOP + 2 * LH), "text-anchor": "end", style: "fill:" + String(BLUE2) + ";font-size:14px" }, "READ APP"),
        svgElement("text", { x: "456", y: String(TOP + 5 * LH), "text-anchor": "end", style: "fill:" + String(ORANGE2) + ";font-size:14px" }, "WRITE APP"),
      ],
    ];
    // the two GitHub Apps
    const app = (y, c, c2, title, lines) => [
      [
        [
          startGroup(svgElement("g", { "data-s": "0", style: "--hc:" + String(c) })),
          svgElement("rect", { class: "card", x: "530", y: String(y), width: "300", height: "300", rx: "14", style: "stroke:" + String(c) + ";stroke-width:2" }),
          ico("key", 572, y + 46, 34, c2),
          svgElement("text", { class: "k", x: "604", y: String(y + 52), style: "fill:" + String(c2) }, "GitHub App"),
          svgElement("text", { class: "mrp-t", x: "554", y: String(y + 124) }, title),
        ],
        lines.map((l, j) => svgElement("text", { class: "mrp-m", x: "554", y: String(y + 186 + j * 40) }, l)),
      ],
      endGroup,
    ];
    g = [g, app(0, BLUE, BLUE2, "Read App", ["read-only token", "checkouts + tools"])];
    g = [g, app(400, ORANGE, ORANGE2, "Write App", ["write token", "safe outputs only"])];
    // agent job: one checkout per repository and a token-free agent
    g = [
      g,
      [
        startGroup(svgElement("g", { "data-s": "1", style: "--hc:" + String(BLUE) })),
        svgElement("rect", { class: "card", x: "880", y: "0", width: "820", height: "300", rx: "14", style: "stroke:" + String(BLUE) }),
        svgElement("text", { class: "k", x: "904", y: "36", style: "fill:" + String(BLUE2) }, "agent job · read token"),
      ],
    ];
    [60, 176].forEach(
      (y, i) =>
        (g = [
          g,
          [
            svgElement("rect", { x: "904", y: String(y), width: "330", height: "96", rx: "10", fill: "#0d1117", stroke: String(BLUE) + "88" }),
            ico("repo", 942, y + 48, 30, BLUE2),
            svgElement("text", { class: "mrp-m", x: "974", y: String(y + 56) }, "octo-org/", i ? "web" : "api"),
          ],
        ])
    );
    g = [g, endGroup];
    g = [
      g,
      svgElement(
        "g",
        { "data-s": "2", style: "--hc:#f0f6fc" },
        ...deckChildren(
          svgElement("rect", { x: "1295", y: "60", width: "386", height: "212", rx: "10", fill: "#0d1117", stroke: "#9198a1", "stroke-dasharray": "8 6" }),
          ico("lock", 1334, 112, 34, "#f0f6fc"),
          svgElement("text", { class: "mrp-t", x: "1370", y: "124", style: "font-size:30px" }, "Sandboxed agent"),
          svgElement("text", { class: "mrp-m", x: "1320", y: "186", style: "fill:#f0f6fc" }, "holds no token"),
          svgElement("text", { x: "1320", y: "232", style: "font-size:19px" }, "edits both checkouts")
        )
      ),
    ];
    g = [
      g,
      svgElement(
        "g",
        { "data-s": "3", style: "--hc:#ab7df8" },
        svgElement("rect", { x: "1318", y: "326", width: "340", height: "48", rx: "10", fill: "#ab7df822", stroke: "#ab7df8" }),
        svgElement("text", { x: "1488", y: "357", "text-anchor": "middle", style: "fill:#d2a8ff;font-size:19px" }, "2 × create_pull_request")
      ),
    ];
    // safe-outputs job: one pull request per repository
    g = [
      g,
      svgElement(
        "g",
        { "data-s": "4", style: "--hc:" + String(ORANGE) },
        svgElement("rect", { class: "card", x: "880", y: "400", width: "820", height: "300", rx: "14", style: "stroke:" + String(ORANGE) }),
        svgElement("text", { class: "k", x: "904", y: "436", style: "fill:" + String(ORANGE2) }, "safe-outputs job · write token")
      ),
    ];
    [
      [904, "api", 4],
      [1300, "web", 5],
    ].forEach(
      ([x, r, s]) =>
        (g = [
          g,
          svgElement(
            "g",
            { "data-s": String(s), style: "--hc:" + String(ORANGE) },
            ...deckChildren(
              svgElement("rect", { x: String(x), y: "490", width: "376", height: "186", rx: "10", fill: "#0d1117", stroke: String(ORANGE) }),
              ico("pr", x + 40, 534, 34, ORANGE2),
              svgElement("text", { class: "mrp-t", x: String(x + 74), y: "546", style: "font-size:28px" }, "Pull request"),
              svgElement("text", { class: "mrp-m", x: String(x + 24), y: "604" }, "octo-org/", r),
              svgElement("text", { x: String(x + 24), y: "646", style: "fill:" + String(ORANGE2) + ";font-size:19px" }, "opened by Write App")
            )
          ),
        ])
    );
    // wiring and packets
    g = [
      g,
      [
        svgElement("path", { class: "ln", d: "M830 108 H904 M830 224 H904 M1234 108 H1295 M1234 224 H1295" }),
        svgElement("path", { class: "ln dash", d: "M1488 272 V400" }),
        svgElement("path", { class: "ln", d: "M830 462 H1488 M1092 462 V490 M1488 462 V490" }),
      ],
    ];
    g = [g, [svgElement("path", { "data-p": "1", "data-c": String(BLUE2), d: "M830 108 H904", fill: "none" }), svgElement("path", { "data-p": "1", "data-c": String(BLUE2), d: "M830 224 H904", fill: "none" })]];
    g = [g, [svgElement("path", { "data-p": "2", "data-c": "#f0f6fc", d: "M1234 108 H1295", fill: "none" }), svgElement("path", { "data-p": "2", "data-c": "#f0f6fc", d: "M1234 224 H1295", fill: "none" })]];
    g = [g, svgElement("path", { "data-p": "3", "data-c": "#d2a8ff", d: "M1488 272 V326", fill: "none" })];
    g = [g, svgElement("path", { "data-p": "4", "data-c": String(ORANGE2), d: "M830 462 H1092 V490", fill: "none" })];
    g = [g, svgElement("path", { "data-p": "5", "data-c": String(ORANGE2), d: "M830 462 H1488 V490", fill: "none" })];
    const svg = xSvg(g);
    const N = 6,
      EVERY = 1300,
      HOLD = 4600;
    const stage = xStage(svg, N, EVERY, HOLD, k => sfx.pop(k));
    const el = h(
      "section",
      { class: "slide gap" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "One run · two repositories · two GitHub Apps"), h("h2", {}, letters("Multi-repo "), letters("PRs", "l-grad"))),
      svg,
      h("div", { class: "xcap" }, h("b", {}, "Split the keys:"), h("span", {}, "Read App → checkouts"), h("span", {}, "agent holds no token"), h("span", {}, "Write App → safe outputs"), h("span", {}, "one PR per repo"))
    );
    return {
      group: "enterprise",
      notes:
        "What: A synthetic, illustrative run editing two repositories. A read-only GitHub App checks out api and web; credentials are scrubbed before the sandboxed agent starts, so it edits both holding no token and emits two capped create_pull_request requests. After threat detection, the safe-outputs job mints a token from a second, write-capable App and opens one pull request per repository.\nWhy: Cross-repository changes can tempt teams to place a broad token inside the agent; separate read and write Apps keep keys out and writes in one audited job.\nWhen: Use it when a change must land in several repositories.",
      enter() {
        stage.enter();
      },
      tick(t) {
        stage.tick(t);
      },
      still: () => stage.still(),
      el,
    };
  },
});
