window.CracktroDeck.slide({
  id: "cli-vs-mcp",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, highlightSvg, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // CLI vs MCP: a fat MCP call like list_code_scanning_alerts dumps every field of every alert into the context; with gh-proxy and cli-proxy the agent discovers CLIs with --help, writes the response to a file and pipes out only the answer
    resetIndex();
    const VW = 1620,
      VH = 684;
    // synthetic list_code_scanning_alerts response: one alert of many, every field into context
    const CALL = '→ list_code_scanning_alerts {"state":"open"}';
    const WALL = [
      '← [{"number":1284,"state":"open","created_at":"…",',
      '    "url":"…","html_url":"…","instances_url":"…",',
      '    "rule":{"id":"js/sql-injection","severity":"error",',
      '      "security_severity_level":"high","name":"…",',
      '      "description":"Database query built from user-…",',
      '      "tags":["security","external/cwe/cwe-089"]},',
      '    "tool":{"name":"CodeQL","guid":null,"version":"…"},',
      '    "most_recent_instance":{"ref":"refs/heads/main",',
      '      "analysis_key":"…","environment":"{}","state":"open",',
      '      "commit_sha":"…","classifications":[],',
      '      "message":{"text":"This query depends on a user-…"},',
      '      "location":{"path":"src/db.js","start_line":42,',
      '        "end_line":42,"start_column":9,"end_column":31}}},',
      '   {"number":1283,"state":"open", … × every alert',
      "→ page 2 · page 3 · … every page into context",
    ];
    const BINS = [
      ["gh", "gh-proxy · pre-authenticated, no MCP"],
      ["safeoutputs", "cli-proxy · via the MCP gateway"],
      ["docs-search", "cli-proxy · via the MCP gateway"],
    ];
    // discover with --help, write the response to a file, pipe out only the answer
    const SHELL = [
      ["cmd", "$ gh help | grep api"],
      ["", "  api:  Make an authenticated GitHub API request"],
      ["cmd", "$ gh api --help | grep paginate"],
      ["", "  --paginate   fetch all pages of results"],
      ["cmd", "$ gh api --paginate \\"],
      ["cmd", "  repos/{owner}/{repo}/code-scanning/alerts > alerts.json"],
      ["ok", "✓ every alert, every page on disk · 0 lines in context"],
      ["cmd", "$ jq -r '.[].rule.severity' alerts.json | sort | uniq -c"],
      ["", "     12 error"],
      ["", "     85 warning"],
      ["cmd", "$ jq -r '.[].most_recent_instance.location.path' \\"],
      ["cmd", "  alerts.json | sort | uniq -c | sort -rn | head -2"],
      ["", "      9 src/db.js"],
      ["", "      3 src/api/user.js"],
    ];
    let g = svgElement("defs", {}, ...deckChildren(aw.arrow("cvmG", "#db6d28"), "\n      ", aw.arrow("cvmC", "#4493f8")));
    g = [
      g,
      aw.lanes(
        [
          [0, 600, "MCP · RESPONSE INTO CONTEXT"],
          [600, 1020, "FRONT MATTER"],
          [1020, VW, "BASH · DISCOVER · FILES · PIPES"],
        ],
        { id: "cvmLane", width: VW, height: VH }
      ),
    ];
    g = [g, svgElement("path", { class: "fm-wire", id: "cvmW0", d: "M584 450 C 606 450, 594 230, 614 230", stroke: "#db6d28", "marker-end": "url(#cvmG)" })];
    g = [g, svgElement("path", { class: "fm-wire", id: "cvmW1", d: "M1004 400 C 1026 400, 1014 180, 1034 180", stroke: "#4493f8", "marker-end": "url(#cvmC)" })];
    // what ends up in the context: qualitative, synthetic
    const ctx = (x, id, col, txt) => [
      [startGroup(svgElement("g", { class: "cvm-ctx", id: String(id) })), svgElement("text", { class: "cvm-k", x: String(x + 16), y: "572" }, "IN CONTEXT")],
      [svgElement("rect", { x: String(x + 16), y: "582", width: "536", height: "38", rx: "8", stroke: String(col) }), svgElement("text", { x: String(x + 32), y: "607", fill: String(col) }, txt), endGroup],
    ];
    // MCP: one fat call; the whole response, every page, goes straight into the context
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "sfl-box", id: "cvmMcp" })),
        svgElement("rect", { class: "sfl-card", x: "16", y: "76", width: "568", height: "556", rx: "12" }),
        svgElement("text", { class: "sfl-title", x: "32", y: "104" }, "agent context · github: local"),
      ],
    ];
    g = [g, svgElement("text", { class: "cvm-k", x: "32", y: "136" }, "TOOL CALL")];
    g = [g, svgElement("g", { class: "cvm-ln", id: "cvmC0" }, svgElement("text", { class: "cmd", x: "32", y: "162" }, CALL))];
    g = [g, svgElement("text", { class: "cvm-k", x: "32", y: "196" }, "RESPONSE · STRAIGHT INTO CONTEXT")];
    WALL.forEach((t, i) => (g = [g, svgElement("g", { class: "cvm-ln cvm-js", id: "cvmT" + String(i) }, svgElement("text", { class: String(i === WALL.length - 1 ? "ed" : ""), x: "32", y: String(222 + i * 22) }, t))]));
    g = [g, [ctx(16, "cvmXm", "#db6d28", "every field of every alert, every page"), endGroup]];
    // front matter: two lines move GitHub reads to gh and mount every MCP server as a CLI
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "sfl-box", id: "cvmFm" })),
        svgElement("rect", { class: "sfl-card", x: "616", y: "76", width: "388", height: "556", rx: "12" }),
        svgElement("text", { class: "sfl-title", x: "632", y: "104" }, ".github/workflows/triage.md"),
      ],
    ];
    g = [g, [svgElement("rect", { class: "cvm-hl", id: "cvmH0", x: "626", y: "186", width: "368", height: "30", rx: "6" }), svgElement("rect", { class: "cvm-hl", id: "cvmH1", x: "626", y: "218", width: "368", height: "30", rx: "6" })]];
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "cvm-yaml" })),
        svgElement("text", { x: "636", y: "142" }, svgElement("tspan", { class: "k" }, "tools:")),
        svgElement("text", { x: "636", y: "174" }, svgElement("tspan", { class: "k" }, "  github:")),
      ],
    ];
    g = [g, svgElement("text", { x: "636", y: "208" }, svgElement("tspan", { class: "k" }, "    mode: "), svgElement("tspan", { class: "v", id: "cvmV0" }, "local"))];
    g = [g, [svgElement("text", { x: "636", y: "240" }, svgElement("tspan", { class: "k" }, "  cli-proxy: "), svgElement("tspan", { class: "v", id: "cvmV1" }, "false")), endGroup]];
    g = [g, svgElement("text", { class: "cvm-k", x: "632", y: "292" }, "ON PATH · SAME SERVERS")];
    BINS.forEach(([n, d], i) => {
      const y = 306 + i * 64;
      g = [
        g,
        svgElement(
          "g",
          { class: "cvm-bin", id: "cvmB" + String(i) },
          svgElement("rect", { x: "632", y: String(y), width: "356", height: "54", rx: "8" }),
          svgElement("text", { class: "n", x: "648", y: String(y + 24) }, n),
          svgElement("text", { class: "d", x: "648", y: String(y + 44) }, d)
        ),
      ];
    });
    g = [g, [svgElement("g", { class: "dto-big", id: "cvmBig" }, svgElement("text", { x: "810", y: "560" }, "--help"), svgElement("text", { class: "dto-cap", x: "810", y: "600" }, "CLIs describe themselves")), endGroup]];
    // bash: the agent discovers the CLI, writes the response to a file and pipes out only the answer
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "sfl-box", id: "cvmCli" })),
        svgElement("rect", { class: "sfl-card", x: "1036", y: "76", width: "568", height: "556", rx: "12" }),
        svgElement("text", { class: "sfl-title", x: "1052", y: "104" }, "agent shell · gh-proxy + cli-proxy"),
      ],
    ];
    g = [g, svgElement("text", { class: "cvm-k", x: "1052", y: "136" }, "PROMPT · ONE LINE PER CLI")];
    g = [g, svgElement("g", { class: "cvm-ln", id: "cvmP" }, svgElement("text", { x: "1052", y: "162" }, "gh · safeoutputs · docs-search · run ", svgElement("tspan", { class: "cmd" }, "--help")))];
    g = [g, svgElement("text", { class: "cvm-k", x: "1052", y: "196" }, "SHELL · DISCOVER → FILE → PIPES")];
    // highlight files and pipe stages
    const pipe = t => highlightSvg(t, /(> )?[\w-]+\.json|\b(jq|head|sort|uniq|grep)\b|(?<= )\|(?= )/g, token => (token.endsWith(".json") ? "fl" : "jq"));
    SHELL.forEach(([c, t], i) => (g = [g, svgElement("g", { class: "cvm-ln", id: "cvmS" + String(i) }, svgElement("text", { class: String(c), x: "1052", y: String(222 + i * 24) }, ...deckChildren(pipe(t))))]));
    g = [g, [ctx(1036, "cvmXc", "#4493f8", "two help lines · two counts · two paths"), endGroup]];
    g = [
      g,
      svgElement(
        "text",
        { class: "cvm-k cvm-cap", x: String(VW / 2), y: "672" },
        "MEASURED, schemas only · 1 workflow, MCP → gh-proxy, 15 runs/side, 23 Aug – 3 Sep 2026 · first request 16.7k → 12.8k tokens, whole run ≈ same · snapshot 17 Nov 2026"
      ),
    ];
    g = [g, svgElement("circle", { class: "fm-dot mra-dot", r: "8" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg ao-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".mra-dot");
    const ease = aw.ease;
    const clamp = u => Math.min(1, Math.max(0, u));
    // phases: [start ms, duration ms]
    const P = { CALL: [400, 500], SCH: [1100, 3000], W0: [4400, 700], FLIP: [5100, 700], BIN: [5800, 1200], W1: [7100, 700], SH: [7800, 3600], BIG: [11600, 1] };
    const CYC = 15600;
    let t0 = 0,
      cyc = -1,
      done = new Set();
    const once = (k, fn) => {
      if (!done.has(k)) {
        done.add(k);
        fn();
      }
    };
    const reveal = (ids, f, snd) =>
      ids.forEach((id, i) => {
        if (f >= (i + 0.2) / ids.length && !$(id).classList.contains("on")) {
          $(id).classList.add("on");
          if (snd) snd(i);
        }
      });
    const reset = () => {
      svg.querySelectorAll(".on, .hot, .gone").forEach(x => x.classList.remove("on", "hot", "gone"));
      $("cvmV0").textContent = "local";
      $("cvmV1").textContent = "false";
      done = new Set();
      $("cvmLane0").classList.add("on");
      $("cvmMcp").classList.add("on");
    };
    const wire = (id, f) => {
      const path = $(id),
        n = path.getTotalLength(),
        q = path.getPointAtLength(n * ease(Math.min(1, f / 0.85)));
      path.classList.add("hot");
      dot.style.opacity = 1;
      dot.setAttribute("cx", q.x);
      dot.setAttribute("cy", q.y);
      dot.setAttribute("fill", id === "cvmW0" ? "#db6d28" : "#4493f8");
    };
    const shellIds = ["cvmP", ...SHELL.map((_, i) => "cvmS" + i)];
    return {
      group: "cost",
      evidence: {
        kind: "yaml",
        title: "Real gh-proxy and cli-proxy tools",
        file: ".github/workflows/org-health-report.md",
        first: 18,
        lines: ["tools:", "  cli-proxy: true", "  github:", "    mode: gh-proxy"],
        mark: [19, 21],
        note: "mode: gh-proxy gives the agent a pre-authenticated gh CLI, and cli-proxy: true exposes MCP servers as shell commands, so responses can be filtered with jq in bash.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/org-health-report.md?plain=1#L18-L21",
      },
      notes:
        "What: An illustrative flow with synthetic alerts, files and paths. Through the GitHub MCP server, listing code scanning alerts pours every full JSON object, page after page, into the agent's context. Two front-matter lines change the surface: tools.github.mode: gh-proxy gives the agent a pre-authenticated gh CLI, and tools.cli-proxy: true exposes other MCP servers as commands that still pass through the MCP gateway. The agent saves responses to a file and keeps only the answer with jq, sort and head.\nWhy: Data grows on disk, not in context, under the same policies. The caption is the only measured figure, and covers tool schemas only: one gh-aw workflow, same model, 15 runs per side, 23 August to 3 September 2026, median first request 16,690 to 12,766 tokens, whole-run tokens and credits within a few percent. A confounded 21-workflow switch ranged from minus 78 to plus 123 percent, so no run-level claim. Snapshot 17 November 2026.\nWhen: Use it for large API responses; both modes need bash.",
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
        const ph = k => clamp((u - P[k][0]) / P[k][1]);
        svg.querySelectorAll(".fm-wire.hot").forEach(w => w.classList.remove("hot"));
        dot.style.opacity = 0;
        // one fat call
        if (u >= P.CALL[0]) once("call", () => (sfx.key(), $("cvmC0").classList.add("on")));
        // its whole response floods the context
        if (u >= P.SCH[0]) {
          reveal(
            WALL.map((_, i) => "cvmT" + i),
            ph("SCH"),
            i => i % 3 === 0 && sfx.pop(i / 3)
          );
          if (ph("SCH") >= 1) $("cvmXm").classList.add("on");
        }
        if (u >= P.W0[0] && u < P.FLIP[0]) wire("cvmW0", ph("W0"));
        // two front matter lines flip the surface
        if (u >= P.FLIP[0])
          once("flip", () => {
            $("cvmLane1").classList.add("on");
            $("cvmFm").classList.add("on");
            $("cvmV0").textContent = "gh-proxy";
            $("cvmV1").textContent = "true";
            ["cvmV0", "cvmV1", "cvmH0", "cvmH1"].forEach(id => $(id).classList.add("on"));
            svg.querySelectorAll("#cvmMcp .cvm-ln").forEach(x => x.classList.add("gone"));
            sfx.compile();
          });
        if (u >= P.BIN[0])
          reveal(
            BINS.map((_, i) => "cvmB" + i),
            ph("BIN"),
            i => sfx.pop(4 + i)
          );
        if (u >= P.W1[0] && u < P.SH[0]) wire("cvmW1", ph("W1"));
        // discover with --help, write the file, pipe out the answer
        if (u >= P.SH[0]) {
          once("sh", () => {
            $("cvmLane2").classList.add("on");
            $("cvmCli").classList.add("on");
          });
          const f = ph("SH");
          reveal(shellIds, f, i => i % 2 === 0 && sfx.pop(i / 2));
          if (f >= 1) $("cvmXc").classList.add("on");
        }
        if (u >= P.BIG[0])
          once("big", () => {
            $("cvmBig").classList.add("on");
            sfx.pop(7);
          });
      },
      el: h(
        "section",
        { class: "slide cvm" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "gh-proxy + cli-proxy · bash, files and pipes, not context"), h("h2", {}, letters("CLI "), letters("vs ", "l-out"), letters("MCP", "l-grad"))),
        svg
      ),
    };
  },
});
