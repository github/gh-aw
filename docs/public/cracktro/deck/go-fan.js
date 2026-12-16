window.CracktroDeck.slide({
  id: "go-fan",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, withPrompt }) => {
    // Go Fan: a daily agent picks the next Go dependency, studies its README, releases and changelog, compares them with how the repo uses it and files a review; Copilot ships the fix. Counts and pull request titles are mined from gh-aw's history
    resetIndex();
    const VW = 1800,
      VH = 600;
    const agent = (id, x, y, w, label, o) => aw.agent({ id, x, y, w, label, ...o });
    const dev = (id, x, y, w, label, o) => aw.developer({ id, x, y, w, label, cls: "mra-dev", clip: "gfClip", ...o });
    const box = (id, x, y, icon, cap = [], o) => [aw.box({ id, x, y, icon, ...o }), cap.map((l, k) => svgElement("text", { class: "gf-cap", x: String(x), y: String(y + 64 + k * 20) }, l))];
    // evidence buttons for the custom card and chip nodes, placed beside them in slide pixels (svg left 150, top 282, scale 0.9)
    const evAt = (b, x, y) => (Object.assign(b.style, { position: "absolute", left: x + "px", top: y + "px", zIndex: 5 }), b);
    const chip = (cx, y, w, icon, label) => aw.chip({ cx, y, w, icon, label });
    // Verified review issues and the merged pull requests that closed them (titles shortened).
    const REAL = [
      ["go-sdk", 51038, 51193, "Fix silent pagination truncation in inspect", 339, 103],
      ["testify", 47248, 47252, "assert.Contains(err.Error()) → ErrorContains", 703, 631],
      ["lipgloss", 42929, 42945, "Honor NO_COLOR across Lip Gloss v2 output", 205, 56],
      ["bubbletea", 43153, 43171, "Bump bubbletea v2.0.7 → v2.0.8", 10, 10],
      ["huh", 44690, 44698, "Treat ErrUserAborted as a graceful exit", 51, 1],
    ];
    const repo = "https://github.com/github/gh-aw";
    // [edge id, path, color, label, lx, ly, anchor]; g = schedule, p = agents, b = maintainer
    const EDGES = [
      ["e0", "M100 170 H132", "g", [], 0, 0, "start"],
      ["e1", "M484 170 H552", "p", ["next"], 518, 142, "middle"],
      ["e2", "M700 196 V298", "p", ["reads what's new"], 716, 256, "start"],
      ["e3", "M795 358 V438", "p", ["compares with", "our usage"], 811, 392, "start"],
      ["e4", "M927 470 H1130 V210", "p", ["files a", "review issue"], 1146, 300, "start"],
      ["e5", "M1168 170 H1252", "b", ["assigns"], 1210, 142, "middle"],
      ["e6", "M1466 170 H1580", "p", ["opens PR"], 1523, 142, "middle"],
      ["e7", "M1620 206 V362", "b", ["reviews"], 1636, 290, "start"],
      ["e8", "M1584 400 H1398", "b", ["merges"], 1491, 380, "middle"],
    ];
    const SEQ = [
      ["e0", "nMod", 800],
      ["e1", "nFan"],
      ["e2", "nUp", 1200],
      ["e3", "nOurs", 1200],
      ["e4", "nIssue"],
      ["e5", "nCopilot"],
      ["e6", "nPR"],
      ["e7", "nDev"],
      ["e8", "nMerge"],
    ];
    const LANE = { nSched: 0, nMod: 0, nFan: 1, nUp: 1, nOurs: 1, nIssue: 2, nCopilot: 2, nPR: 2, nDev: 2, nMerge: 2 };
    const MK = { g: ["gfG", "#3fb950"], b: ["gfB", "#4493f8"], p: ["gfP", "#ab7df8"] };
    let g = [startGroup(svgElement("defs")), aw.avatarClip("gfClip")];
    for (const [id, col] of Object.values(MK)) g = [g, aw.arrow(id, col)];
    g = [g, endGroup];
    g = [
      g,
      aw.lanes(
        [
          [0, 520, "PICK"],
          [520, 1060, "LEARN"],
          [1060, VW, "SHIP"],
        ],
        { id: "gfLane", width: VW, height: VH - 50 }
      ),
    ];
    g = [g, aw.edges(EDGES, { marker: c => MK[c][0] })];
    g = [
      g,
      box("nSched", 64, 170, "calendar", ["weekdays"], {
        evidence: {
          kind: "yaml",
          title: "Real weekday schedule",
          file: ".github/workflows/go-fan.md",
          first: 2,
          lines: ["on:", "  schedule:", "  - cron: daily around 7:00 on weekdays", "  workflow_dispatch: null"],
          mark: [4],
          note: "Go Fan wakes every weekday morning on a fuzzy schedule and can also be started by hand.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L2-L5",
        },
      }),
    ];
    const evMod = evAt(
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real go.mod pick",
        file: ".github/workflows/go-fan.md",
        first: 101,
        lines: [
          "Each day, you will:",
          "1. Extract all **direct** Go dependencies from `go.mod`",
          "2. Fetch repository metadata for each dependency to get last update timestamps when available",
          "3. Sort dependencies by last update time (most recent first)",
          "4. Pick the next unreviewed module using round-robin with priority for recently updated ones",
        ],
        mark: [102, 105],
        note: "Each run reads the direct dependencies in go.mod and picks the next one it has not reviewed, recently updated ones first.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L101-L105",
      }),
      409,
      651
    );
    g = [
      g,
      [
        startGroup(svgElement("g", { id: "nMod" })),
        svgElement("rect", { class: "gf-card", x: "136", y: "82", width: "344", height: "318", rx: "16" }),
        svgElement("text", { class: "gf-card-t", x: "156", y: "118" }, "GO.MOD DEPS"),
        svgElement("text", { class: "gf-card-t", x: "458", y: "118", "text-anchor": "end" }, "EVIDENCE"),
      ],
    ];
    REAL.forEach(([m, issue, pr], i) => {
      const y = 162 + i * 50;
      g = [
        g,
        svgElement(
          "g",
          { class: "gf-row", id: "gfRow" + String(i) },
          svgElement("rect", { x: "146", y: String(y - 22), width: "324", height: "44", rx: "10" }),
          svgElement("text", { x: "166", y: String(y + 7) }, m),
          svgElement(
            "a",
            { href: String(repo) + "/issues/" + String(issue), target: "_blank", rel: "noopener", "aria-label": String(m) + " review issue " + String(issue) },
            svgElement("text", { x: "345", y: String(y + 7), "text-decoration": "underline" }, "issue")
          ),
          svgElement(
            "a",
            { href: String(repo) + "/pull/" + String(pr), target: "_blank", rel: "noopener", "aria-label": String(m) + " merged pull request " + String(pr) },
            svgElement("text", { x: "430", y: String(y + 7), "text-decoration": "underline" }, "PR")
          )
        ),
      ];
    });
    g = [g, endGroup];
    g = [
      g,
      agent("nFan", 590, 170, 190, "Go Fan", {
        evidence: {
          kind: "yaml",
          title: "Real Go Fan workflow",
          file: ".github/workflows/go-fan.md",
          first: 29,
          lines: [
            'description: "Daily Go module usage reviewer - analyzes direct dependencies prioritizing recently updated ones"',
            "emoji: 🐹",
            "model: router/economy",
            "engine:",
            "  id: claude",
            "  model-provider: github",
            "name: Go Fan",
          ],
          mark: [29, 35],
          note: "Go Fan is a gh-aw workflow whose agent reviews how the repository uses its direct Go dependencies.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L29-L35",
        },
      }),
    ];
    g = [g, svgElement("g", { class: "fm-out gf-chip", id: "nUp" }, ...deckChildren(chip(640, 330, 140, "repo", "README"), chip(795, 330, 150, "tag", "releases"), chip(955, 330, 160, "tasklist", "changelog")))];
    const evUp = evAt(
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real upstream research",
        file: ".github/workflows/go-fan.md",
        first: 195,
        lines: [
          "### 3.1 GitHub Repository",
          "Use GitHub tools to explore the module's repository:",
          "- Read the README for recommended usage patterns",
          "- Check recent releases and changelog for new features",
          "- Look at popular usage examples in issues/discussions",
        ],
        mark: [197, 198],
        note: "The agent reads the module's README, recent releases and changelog to learn what is new.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L195-L199",
      }),
      1108,
      561
    );
    g = [g, svgElement("g", { class: "fm-out gf-chip", id: "nOurs" }, ...deckChildren(chip(795, 470, 264, "repo", "how we use it")))];
    const evOurs = evAt(
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real usage analysis",
        file: ".github/workflows/go-fan.md",
        first: 221,
        lines: [
          "### 4.1 Find All Imports",
          "```bash",
          "grep -r 'import' --include='*.go' | grep \"<module_path>\"",
          "```",
          "",
          "### 4.2 Analyze Usage Patterns",
          "With Serena, analyze:",
          "- How the module is imported and used",
          "- Which APIs are utilized",
        ],
        mark: [223, 228],
        note: "It then finds every import of the module and analyzes how this repository actually uses it.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L221-L229",
      }),
      690,
      687
    );
    g = [
      g,
      [
        [
          box("nIssue", 1130, 170, "issue", [], {
            evidence: {
              kind: "issue",
              title: "Real Go Fan review recommendations",
              file: "Issue #45415 body",
              first: 38,
              lines: [
                "## Recommendations",
                "1. (Quick) Use `GetVersion()` for the inspector client `Implementation.Version`.",
                "2. (Quick) Replace emoji `Icon.Source` values with `(redacted) URIs, or remove `Icons`.",
                '3. (Medium) Pilot structured output (`Out`) on one JSON-emitting tool (e.g. `audit-diff`) and fix the misleading "reserved slot" comment.',
                "4. (Medium) Add `ServerOptions.KeepAlive` for the HTTP server path.",
                "5. (Later) Track `v1.7.0` stable for the streamable body-size limit and conformance-tested behavior.",
              ],
              mark: [39, 40, 41],
              note: "Go Fan's review of the MCP Go SDK ends with concrete recommendations ranked by effort, quick wins first, ready to hand to Copilot.",
              href: "https://github.com/github/gh-aw/issues/45415",
              outcome: "Closed by a merged pull request",
              source: {
                kind: "yaml",
                file: ".github/workflows/go-fan.md",
                first: 19,
                lines: ["imports:", "- uses: shared/daily-issue-base.md", "  with:", "    expires: 1d", "    labels:", "    - automation", "    - scooby-snack", '    title-prefix: "[go-fan] "'],
                mark: [20, 26],
                note: "Go Fan imports the shared daily-issue output, so each run may file one issue titled [go-fan].",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L19-L26",
              },
            },
          }),
          agent("nCopilot", 1290, 170, 170, "Copilot", {
            evidence: {
              kind: "comment",
              title: "Real Copilot assignment",
              file: "Comment on issue #45415",
              first: 1,
              lines: [
                "🍪 **Issue Monster selected this for Copilot**",
                "",
                "I've identified this issue as a good candidate for automated resolution and requested assignment to the Copilot coding agent.",
                "",
                "If assignment succeeds, the Copilot coding agent will analyze the issue and create a pull request with the fix.",
              ],
              mark: [3, 5],
              note: "This review was handed to Copilot by Issue Monster; maintainers can also assign a review issue by hand.",
              href: "https://github.com/github/gh-aw/issues/45415#issuecomment-4968544314",
            },
          }),
        ],
        box("nPR", 1620, 170, "pr", [], {
          evidence: {
            kind: "pull",
            title: "Real Copilot pull request",
            file: "Pull request #45450 body",
            first: 1,
            lines: [
              "The MCP SDK review surfaced two small protocol-alignment gaps in `gh-aw`: the inspector client reported a hardcoded version, and MCP tool icons used raw emoji instead of URI-backed icon sources. This change aligns the MCP metadata we emit with the SDK/spec while preserving current UX.",
              "",
              "- **Inspector client identity**",
              "  - Replace the hardcoded `gh-aw-inspector` version with `GetVersion()`.",
            ],
            mark: [1, 4],
            note: "Copilot's pull request implements the review's first quick win and closes issue #45415.",
            href: "https://github.com/github/gh-aw/pull/45450",
            outcome: "Merged",
          },
        }),
      ],
    ];
    g = [
      g,
      [
        dev("nDev", 1620, 400, 200, "Maintainer", {
          evidence: {
            kind: "markdown",
            title: "Real human review",
            file: "docs/src/content/docs/gallery/dependency-analysis.md",
            first: 21,
            lines: [
              "The workflow saves a detailed module summary under `scratchpad/mods/` and creates a `[go-fan]` issue. The issue identifies current usage, relevant upstream changes, best-practice gaps, and prioritized opportunities for simplification, improved error handling, configuration, testing, or performance.",
              "",
              "Review the recommendations before implementing them. For a structured handoff from research to planning, assignment, and human review, use the [ResearchPlanAssignOps pattern](/gh-aw/patterns/research-plan-assign-ops/).",
            ],
            mark: [23],
            note: "The Go Fan docs keep a person in the loop: maintainers review the recommendations and the resulting changes.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/gallery/dependency-analysis.md?plain=1#L21-L23",
          },
        }),
        box("nMerge", 1360, 400, "merge", [], {
          evidence: {
            kind: "pull",
            title: "Real merged fix",
            file: "Pull request #42945 body",
            first: 1,
            lines: [
              "Lip Gloss v2 no longer auto-detects terminal capabilities, so styled output can emit ANSI even when users request no color and can over-target truecolor on limited terminals. This change routes styled write paths through `colorprofile.Writer` and applies the small follow-up cleanups identified in the module review.",
              "",
              "- **Output-path colorprofile integration (console + logger)**",
              "  - Added a shared `stderrWriter()` wrapper in `pkg/console` backed by `colorprofile.NewWriter(os.Stderr, os.Environ())` (with wasm passthrough stub).",
            ],
            mark: [1],
            note: "A maintainer merged Copilot's fix for Go Fan's Lip Gloss review (#42929), the example the still frame shows.",
            href: "https://github.com/github/gh-aw/pull/42945",
            outcome: "Merged",
          },
        }),
      ],
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "gf-ship", id: "gfShip" },
        svgElement(
          "text",
          { class: "gf-ship-m", x: "1214", y: "482" },
          svgElement("tspan", { id: "gfShipM" }),
          " · ",
          svgElement("tspan", { class: "gf-add", id: "gfShipA" }),
          " ",
          svgElement("tspan", { class: "gf-del", id: "gfShipD" }),
          " · merged"
        ),
        svgElement("text", { class: "gf-ship-t", x: "1214", y: "522", id: "gfShipT" })
      ),
    ];
    g = [g, svgElement("circle", { class: "fm-dot mra-dot", r: "8" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg gf-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.setAttribute("role", "group");
    svg.setAttribute(
      "aria-label",
      "Go Fan loop: every weekday an agent picks the next Go dependency, reads its README, releases and changelog, compares them with how the repository uses it, and files a review issue that Copilot turns into a merged pull request"
    );
    svg.style.setProperty("--c", "#3fb950");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id);
    const pick = c => {
      const i = c % REAL.length,
        [m, , , title, add, del] = REAL[i];
      svg.querySelectorAll(".gf-row.pick").forEach(r => r.classList.remove("pick"));
      $("gfRow" + i).classList.add("pick");
      $("gfShipM").textContent = m;
      $("gfShipA").textContent = "+" + add;
      $("gfShipD").textContent = "−" + del;
      $("gfShipT").textContent = title;
    };
    // animations off: the whole loop at once, on the lipgloss review the caption links
    const still = () => {
      svg.querySelectorAll(".fm-wire.hot").forEach(w => w.classList.remove("hot"));
      ["nSched", ...SEQ.map(s => s[1])].forEach(flow.light);
      pick(2);
      $("gfShip").classList.add("on");
      svg.querySelector(".fm-dot").style.opacity = 0;
    };
    const flow = aw.process({
      svg,
      seq: SEQ,
      start: 700,
      step: 1000,
      hold: 1800,
      first: "nSched",
      lane: LANE,
      lanePrefix: "gfLane",
      clear: ["on", "hot", "pick"],
      colour: p => MK[p.classList[1]][1],
      pop: n => sfx.pop(n),
      still,
      onArrive: (k, nid, c) => {
        if (nid === "nMod") pick(c);
        if (nid === "nPR") $("gfShip").classList.add("on");
      },
    });
    return withPrompt({
      group: "process",
      under: "improvers",
      notes:
        "What: The loop is illustrative. Each weekday Go Fan reads go.mod, picks the next direct dependency it has not reviewed, studies the README, release notes and changelog, and compares them with how the code uses it. It files one review issue; maintainers assign actionable ones to Copilot. Each of the five examples links to the review issue and the merged pull request that closed it. Pull request titles are shortened.\nWhy: Dependabot bumps versions; Go Fan explains what changed and how to use it.\nWhen: Use it for dependencies you rely on heavily but rarely reread.",
      enter() {
        flow.reset();
      },
      tick: flow.tick,
      el: h(
        "section",
        { class: "slide gf" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Learn your libraries · keep up with every release"), h("h2", {}, letters("Go "), letters("Fan", "l-grad"))),
        svg,
        evMod,
        evUp,
        evOurs,
        h("div", { class: "ct-src" }, "Five examples from gh-aw: each row links to the Go Fan review and the merged pull request that closed it.")
      ),
    });
  },
});
