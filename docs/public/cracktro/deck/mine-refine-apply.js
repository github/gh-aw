window.CracktroDeck.slide({
  id: "mine-refine-apply",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, withPrompt }) => {
    // Mine → Refine → Apply: Linter Miner turns recurring patterns into analyzers, review refines them, LintMonster applies them across the repo. Feed events and counts are mined from gh-aw's history
    resetIndex();
    const RX = 460,
      VW = 1700 + RX,
      VH = 680,
      MINX = RX + 120,
      MINY = 140;
    const ico = aw.icon;
    const agent = (id, x, y, w, label, evidence) => aw.agent({ id, x, y, w, label, evidence });
    const dev = (id, x, y, evidence) => aw.maintainer({ id, x, y, cls: "mra-dev", clip: "mraClip", evidence });
    const box = (id, x, y, icon, evidence) => aw.box({ id, x, y, icon, evidence });
    // [edge id, path, color, label, lx, ly, anchor]
    const EDGES = [
      ["e0", "M200 168 V292", "p", ["mines issues,", "discussions & code"], 222, 222, "start"],
      ["e1", "M200 372 V500", "p", ["opens draft", "analyzer PR"], 222, 430, "start"],
      ["e2", "M238 540 H606", "p", ["analyzer + tests"], 420, 524, "middle"],
      ["e3", "M640 506 V372", "b", ["review", "threads"], 662, 436, "start"],
      ["e4", "M640 304 V140 H762", "b", ["@copilot"], 662, 222, "start"],
      ["e5", "M920 168 V300", "p", ["pushes", "fixes"], 942, 222, "start"],
      ["e6", "M958 338 H1100 V140 H1258", "p", ["merged"], 1029, 318, "middle"],
      ["e7", "M1300 168 V292", "p", ["scans daily, files", "finding issues"], 1322, 222, "start"],
      ["e8", "M1300 372 V500", "b", ["assigned"], 1322, 442, "start"],
      ["e9", "M1504 540 H1584", "b", ["cleanup PR", "merged"], 1544, 594, "middle"],
      ["e10", "M1624 506 V140 H1540", "p", ["rescans", "daily"], 1606, 330, "end"],
    ];
    // the token's journey: [edge, node lit on arrival]
    const SEQ = [
      ["e0", "nComment"],
      ["e1", "nPR1"],
      ["e2", "nDev1"],
      ["e3", "nIssue"],
      ["e4", "nRefiner"],
      ["e5", "nPR2"],
      ["e6", "nMonster"],
      ["e7", "nPR3"],
      ["e8", "nDev2"],
      ["e9", "nMerge"],
      ["e10", "nMonster"],
    ];
    const LANE = { nComment: 0, nPR1: 0, nDev1: 1, nIssue: 1, nPR2: 1, nRefiner: 1, nMonster: 2, nPR3: 2, nDev2: 2, nMerge: 2 };
    const evMiner = {
      evidence: {
        kind: "yaml",
        title: "Real Linter Miner trigger",
        file: ".github/workflows/linter-miner.md",
        first: 2,
        lines: [
          "name: Linter Miner",
          "description: Daily workflow that mines GitHub Discussions, issues, and the Go codebase to identify new custom linter ideas and generates them as pull requests in pkg/linters",
          "on:",
          "  schedule: daily",
          "  workflow_dispatch:",
        ],
        mark: [2, 5],
        note: "Linter Miner is a daily workflow that mines discussions, issues and Go code for new linter ideas.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L2-L6",
      },
    }.evidence;
    const evBrief = {
      evidence: {
        kind: "issue",
        title: "Real mining brief",
        file: "Issue #49601 · [linter-miner] Add walkfuncerrshadow linter: detect err-shadowing in filepath.Walk…",
        outcome: "Fixed by Copilot · PR #49633 merged",
        first: 19,
        lines: [
          "Scanning `pkg/` and `cmd/` (excluding `_test.go` files) found this exact pattern in at least 9 places, including:",
          "",
          "- `pkg/cli/logs_download.go:192`, `:505`",
          "- `pkg/cli/compile_watch.go:82`",
          "- `pkg/cli/trial_support.go:58`",
          "- `pkg/cli/remove_command.go:222`, `:342`, `:370`",
          "- `pkg/cli/dependency_graph.go:66`",
          "- `pkg/cli/logs_metrics.go:187`, `:680`",
        ],
        mark: [19],
        note: "Linter Miner opened this issue; Copilot fixed it in a merged pull request (#49633).",
        href: "https://github.com/github/gh-aw/issues/49601",
        source: {
          kind: "yaml",
          file: ".github/workflows/linter-miner.md",
          first: 220,
          lines: [
            "Look for:",
            '- Review comments mentioning specific Go constructs (e.g. "forgot defer", "ignored error", "nil check", "context not passed")',
            "- Bug reports that could have been caught by a linter",
            "- Discussions about code quality, linting, or static analysis",
            "- Repeating patterns mentioned across multiple threads",
          ],
          mark: [221, 224],
          note: "Linter Miner searches recent discussions and issues for recurring review corrections that a Go linter could catch.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L220-L224",
        },
      },
    }.evidence;
    const evPR1 = {
      evidence: {
        kind: "yaml",
        title: "Real analyzer draft PR",
        file: ".github/workflows/linter-miner.md",
        first: 73,
        lines: [
          "  create-pull-request:",
          '    title-prefix: "[linter-miner] "',
          "    labels: [automation, go-linters, cookie]",
          '    fallback-labels: ["backlog:engineering-quality", automation, go-linters, cookie]',
          "    reviewers: [copilot]",
          "    draft: true",
          "    expires: 7d",
        ],
        mark: [73, 78],
        note: "Linter Miner opens each analyzer as a draft pull request with Copilot requested as reviewer.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L73-L79",
      },
    }.evidence;
    const evDev1 = {
      evidence: {
        kind: "markdown",
        title: "Real analyzer review",
        file: ".github/workflows/linter-miner.md",
        first: 94,
        lines: [
          "**Every day**, your job is to:",
          "",
          "1. **Mine** GitHub Discussions, issues, and the existing Go source for recurring error patterns, anti-patterns, or code smells that a static linter could catch automatically.",
          "2. **Research** the existing `pkg/linters/` packages (especially `largefunc`) to understand coding conventions.",
          "3. **Devise** one new linter idea that is not already implemented.",
          "4. **Implement** the linter by creating a new sub-package under `pkg/linters/<name>/` and registering it in `cmd/linters/main.go`.",
          "5. **Open a PR** with the implementation so a human can review it.",
        ],
        mark: [100],
        note: "Linter Miner hands each new analyzer to a human through a pull request for review.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L94-L100",
      },
    }.evidence;
    const evThreads = {
      evidence: {
        kind: "markdown",
        title: "Real review-thread list",
        file: ".github/workflows/pr-sous-chef.md",
        first: 287,
        lines: [
          "   This command is read-only: it generates",
          "   a precise numbered list of unanswered reviews (static action, file/line and",
          "   comment links), failing checks, and the branch-update instruction (`make merge-main`).",
          "   Review prose is intentionally omitted from the assignment; do not add it back.",
        ],
        mark: [288, 289],
        note: "PR Sous Chef turns unanswered review threads and failing checks into a numbered work list.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L287-L290",
      },
    }.evidence;
    const evRefiner = {
      evidence: {
        kind: "markdown",
        title: "Real @copilot fix request",
        file: ".github/workflows/pr-sous-chef.md",
        first: 274,
        lines: [
          "   The comment must start with the literal `@copilot` mention to trigger the",
          "   Copilot agent; do not turn it into a Markdown link or prepend any text or marker.",
          "   The safe-output mentions allowlist preserves this trigger instead of escaping it.",
          "   Only after posting that work summary, call `assign_to_agent` with that number",
          "   as `pull_number` and `copilot` as `agent`. Do not refresh between these two",
        ],
        mark: [274, 278],
        note: "PR Sous Chef posts an @copilot comment and assigns Copilot to address the remaining review feedback.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L274-L278",
      },
    }.evidence;
    const evPR2 = {
      evidence: {
        kind: "markdown",
        title: "Real CI fix follow-up",
        file: ".github/workflows/pr-sous-chef.md",
        first: 301,
        lines: [
          "   Post `ci_follow_ups[0].body` and `ci_follow_ups[0].data` exactly via",
          "   `add_comment` on its `pr_number`, passing data as its separate field.",
          "   An empty `ci_follow_ups` means do nothing. The follow-up must start with the",
          "   literal `@copilot` mention, not a Markdown link, with no preceding text or marker.",
          "   Ask Copilot to address the remaining CI failures on the existing PR branch.",
        ],
        mark: [305],
        note: "Copilot pushes further fixes to the same pull request branch until its checks pass.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L301-L305",
      },
    }.evidence;
    const evMonster = {
      evidence: {
        kind: "yaml",
        title: "Real LintMonster trigger",
        file: ".github/workflows/lint-monster.md",
        first: 4,
        lines: ["name: LintMonster", "description: Daily workflow that runs custom linters, groups findings, and opens up to three validated remediation pull requests", "on:", "  schedule: daily", "  workflow_dispatch:"],
        mark: [4, 7],
        note: "LintMonster runs daily and applies the merged custom linters to the whole repository.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/lint-monster.md?plain=1#L4-L8",
      },
    }.evidence;
    const evFindings = {
      evidence: {
        kind: "markdown",
        title: "Real lint categories",
        file: ".github/workflows/lint-monster.md",
        first: 138,
        lines: [
          "3. Group current diagnostics into **at most three stable finding categories**, independent of counts, run dates, or subsystem/path prefixes:",
          "   - `indexing`: direct slice/string indexing and bounds checks; title `Guard direct slice and string indexing`.",
          "   - `ignored-results`: unchecked/ignored errors and discarded return or type-assertion results; title `Handle ignored errors and discarded results`.",
          "   - `function-length`: all `largefunc` / long-function / function-length findings in `pkg/workflow` and `pkg/cli`; title `function-length refactoring`.",
        ],
        mark: [138],
        note: "LintMonster groups diagnostics into stable categories and keeps one tracking issue per category.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/lint-monster.md?plain=1#L138-L141",
      },
    }.evidence;
    const evDev2 = {
      evidence: {
        kind: "markdown",
        title: "Real cleanup assignment",
        file: "docs/src/content/docs/blog/2026-06-26-custom-linters-sergo-linter-miner-and-lintmonster.md",
        first: 124,
        lines: ["operates later in the loop. It runs", "`make golint-custom`, groups findings by root cause,", "creates or updates issues, and can assign up to three", "Copilot agent sessions to fix them."],
        mark: [126, 127],
        note: "LintMonster creates or updates finding issues and assigns Copilot agent sessions to fix them.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/blog/2026-06-26-custom-linters-sergo-linter-miner-and-lintmonster.md?plain=1#L124-L127",
      },
    }.evidence;
    const evMerge = {
      evidence: {
        kind: "markdown",
        title: "Real cleanup merges",
        file: "docs/src/content/docs/blog/2026-06-26-custom-linters-sergo-linter-miner-and-lintmonster.md",
        first: 147,
        lines: [
          "This is what makes the custom linter suite operational",
          "instead of decorative. Rules only matter if they change",
          "the repository. LintMonster is the workflow that turns",
          "diagnostics into queues, slices, assignments, and merged",
          "cleanup work.",
        ],
        mark: [150, 151],
        note: "LintMonster's findings end as merged cleanup pull requests that change the repository.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/blog/2026-06-26-custom-linters-sergo-linter-miner-and-lintmonster.md?plain=1#L147-L151",
      },
    }.evidence;
    let g = svgElement("defs", {}, ...deckChildren(aw.avatarClip("mraClip"), "\n      ", aw.arrows("mra")));
    g = [g, svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(VW), height: "60" })];
    g = [
      g,
      [
        svgElement("text", { class: "fm-lane-t mra-lane on", x: String(RX / 2), y: "40" }, "MINED FROM GH-AW"),
        svgElement("line", { class: "fm-div", x1: String(RX), y1: "0", x2: String(RX), y2: String(VH) }),
        "\n      ",
        svgElement("clipPath", { id: "mraFeedClip" }, svgElement("rect", { x: "16", y: "164", width: String(RX - 32), height: String(VH - 172) })),
        "\n      ",
        svgElement("rect", { class: "mra-repo", x: "16", y: "78", width: String(RX - 32), height: String(VH - 82), rx: "16" }),
        "\n      ",
        svgElement("text", { class: "mra-repo-t", x: "38", y: "114" }, "▣ gh-aw · May–Nov 2026"),
        "\n      ",
        svgElement("g", { id: "mraBeams" }),
        svgElement("g", { id: "mraFeed", "clip-path": "url(#mraFeedClip)" }),
        "\n      ",
        svgElement("text", { class: "mra-seen", id: "mraSeen", x: String(MINX - 34), y: "92" }),
        "\n      ",
        startGroup(svgElement("g", { transform: "translate(" + String(RX) + ",0)" })),
      ],
    ];
    [
      [0, 520, "MINE"],
      [520, 1140, "REFINE"],
      [1140, 1700, "APPLY"],
    ].forEach(([x0, x1, t], i) => {
      g = [g, svgElement("text", { class: "fm-lane-t mra-lane", id: "lane" + String(i), x: String((x0 + x1) / 2), y: "40" }, t)];
      if (x0) g = [g, svgElement("line", { class: "fm-div", x1: String(x0), y1: "0", x2: String(x0), y2: String(VH) })];
    });
    for (const [id, d, c, lab, lx, ly, an] of EDGES) {
      g = [g, svgElement("path", { class: "fm-wire " + String(c), id: String(id), d: String(d), "marker-end": "url(#mra" + String(c === "p" ? "P" : "B") + ")" })];
      g = [g, svgElement("text", { class: "mra-l " + String(c), x: String(lx), y: String(ly), "text-anchor": String(an) }, ...deckChildren(lab.map((l, k) => svgElement("tspan", { x: String(lx), dy: String(k ? 26 : 0) }, l))))];
    }
    g = [g, [[agent("nMiner", 120, 140, 230, "Linter Miner", evMiner), agent("nRefiner", 800, 140, 200, "Copilot", evRefiner)], agent("nMonster", 1300, 140, 236, "LintMonster", evMonster)]];
    g = [
      g,
      [
        [[[[box("nComment", 200, 332, "discussion", evBrief), box("nPR1", 200, 540, "pr", evPR1)], box("nIssue", 640, 338, "comment", evThreads)], box("nPR2", 920, 338, "pr", evPR2)], box("nPR3", 1300, 332, "issue", evFindings)],
        box("nMerge", 1624, 540, "merge", evMerge),
      ],
    ];
    g = [g, [dev("nDev1", 640, 540, evDev1), agent("nDev2", 1300, 540, 200, "Copilot", evDev2)]];
    g = [g, [svgElement("circle", { class: "fm-dot mra-dot", r: "8" }), endGroup]];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg mra-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.setAttribute("role", "img");
    svg.setAttribute(
      "aria-label",
      "Linter Miner mines issues, discussions and code and opens a draft analyzer pull request; review threads and Copilot fixes refine it until it merges; LintMonster then scans daily, files finding issues, and Copilot cleanup pull requests apply the rule across the repository"
    );
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".mra-dot");
    const ease = aw.ease;
    const STEP = 1050,
      START = 900,
      HOLD = 2600,
      CYC = START + SEQ.length * STEP + HOLD;
    let t0 = 0,
      cyc = -1,
      popK = -1;
    // measured on gh-aw: [kind, date, text, analyzer ordinal]; m = analyzer merged from a Linter Miner PR, i = LintMonster finding issue, c = Copilot cleanup PR merged
    const FEED = [
      ["m", "15 May", "osexitinlibrary", 1],
      ["m", "17 May", "ctxbackground", 3],
      ["m", "18 May", "errstringmatch", 4],
      ["i", "24 May", "28 panics in library code"],
      ["c", "24 May", "18 library panics removed"],
      ["m", "8 Jun", "sortslice", 18],
      ["c", "9 Jun", "sort.Slice → slices.SortFunc"],
      ["m", "14 Jun", "errorfwrapv", 23],
      ["m", "13 Jul", "ioutildeprecated", 37],
      ["c", "21 Jul", "33 long functions → 0"],
      ["m", "21 Sep", "unchecked-slice-index", 52],
      ["i", "4 Oct", "3,561 unchecked errors"],
      ["m", "13 Oct", "goroutineresourceleak", 59],
      ["c", "25 Oct", "slice indexing guarded"],
      ["m", "11 Nov", "ignoredlocalerror", 65],
    ];
    const WHO = { m: "linter miner", i: "lintmonster", c: "copilot" };
    const feed = $("mraFeed"),
      beams = $("mraBeams"),
      seen = $("mraSeen"),
      ROWH = 84,
      FBOT = VH - 52;
    let rows = [],
      fi = 0,
      lastAdd = 0;
    const addRow = instant => {
      const [kind, date, msg, nth] = FEED[fi++ % FEED.length],
        el = document.createElementNS("http://www.w3.org/2000/svg", "g");
      if (!instant) sfx.notify(kind !== "m");
      const body = kind === "m" ? ["+ ", svgElement("tspan", { class: "pat" }, msg)] : msg;
      el.setAttribute("class", "mra-row " + kind + (instant ? "" : " new"));
      el.replaceChildren(
        ...deckChildren([
          kind === "m"
            ? aw.badge({ x: 58, y: 0, r: 26 })
            : kind === "i"
              ? [svgElement("circle", { cx: "58", cy: "0", r: "26", fill: "#0d1117", stroke: "#ab7df8", "stroke-width": "2" }), ico("issue", 58, 0, 28, "#c297ff")]
              : [svgElement("circle", { cx: "58", cy: "0", r: "26", fill: "#0d1117", stroke: "#3fb950", "stroke-width": "2" }), ico("merge", 58, 0, 26, "#3fb950")],
          [svgElement("text", { class: "mra-who", x: "96", y: "-8" }, WHO[kind], " · ", date), svgElement("text", { class: "mra-msg", x: "96", y: "20" }, ...deckChildren(body))],
        ])
      );
      feed.appendChild(el);
      rows.push(el);
      rows.forEach((r, k) => {
        r.style.transform = `translateY(${FBOT - (rows.length - 1 - k) * ROWH}px)`;
      });
      if (rows.length > 8) rows.shift().remove();
      if (instant) return;
      const y = FBOT,
        col = kind === "m" ? "#d29922" : kind === "i" ? "#ab7df8" : "#3fb950";
      const b = document.createElementNS("http://www.w3.org/2000/svg", "path");
      b.setAttribute("class", "mra-beam");
      b.setAttribute("stroke", col);
      b.setAttribute("d", `M${RX - 20} ${y} C${RX + 30} ${y}, ${MINX - 60} ${MINY + 140}, ${MINX - 8} ${MINY + 36}`);
      beams.appendChild(b);
      setTimeout(() => b.remove(), 1400);
      $("nMiner").classList.remove("blink");
      void $("nMiner").getBBox();
      $("nMiner").classList.add("blink");
      if (nth) {
        seen.textContent = `analyzer #${nth} of 65`;
        seen.classList.remove("pop");
        void seen.getBBox();
        seen.classList.add("pop");
      }
    };
    const reset = () => {
      svg.querySelectorAll(".on, .hot").forEach(x => x.classList.remove("on", "hot"));
      $("nMiner").classList.add("on");
      $("lane0").classList.add("on");
    };
    // measured on gh-aw, 15 May to 11 November 2026
    const STATS = [
      [65, "analyzers merged from 73 Linter Miner PRs", "#79c0ff", "#79c0ff"],
      [376, "reviews refining them before merge", "#79c0ff", "#79c0ff"],
      [235, "LintMonster finding issues filed", "#79c0ff", "#79c0ff"],
      [92, "Copilot cleanup PRs merged · 54,128 lines", "#79c0ff", "#79c0ff"],
    ];
    const nums = STATS.map(() => h("div", { class: "ct-num" }, "0"));
    const stats = h("div", { class: "ct-stats" }, ...STATS.map(([, lab, a, b], i) => h("div", { class: "ct-stat", style: `--a:${a};--b:${b}` }, nums[i], h("div", { class: "ct-lab" }, lab))));
    return withPrompt({
      group: "process",
      under: "dreaming",
      notes:
        "What: The loop is illustrative of three gh-aw workflows; the feed and numbers are mined from gh-aw history, 15 May to 11 November 2026. Linter Miner finds one uncaught pattern a day and opens a Go analyzer pull request: 73 opened, 65 merged, most after review fixes. LintMonster runs merged analyzers daily and keeps one tracking issue per category, 235 so far; 92 merged Copilot pull requests closed them, changing 54,128 lines. For example, sortslice merged on 8 June and the next day every sort.Slice call moved to slices.SortFunc.\nWhy: Human review corrections become deterministic checks, so no model is needed to catch them again.\nWhen: Use it when reviewers keep flagging the same code pattern.",
      enter() {
        t0 = 0;
        cyc = -1;
        lastAdd = 0;
        seen.textContent = "";
        feed.replaceChildren();
        beams.replaceChildren();
        rows = [];
        fi = 0;
        nums.forEach(n => (n.textContent = "0"));
        for (let i = 0; i < 5; i++) addRow(true);
      },
      tick(t) {
        if (!t0) t0 = t;
        const e = t - t0,
          c = Math.floor(e / CYC),
          u = e % CYC,
          fn = ease(Math.min(1, Math.max(0, (e - 600) / 2200)));
        nums.forEach((n, i) => (n.textContent = window.CracktroMeasurements.format({ value: Math.round(STATS[i][0] * fn) })));
        if (c !== cyc) {
          cyc = c;
          reset();
          popK = -1;
        }
        if (t - lastAdd > 1500) {
          lastAdd = t;
          addRow(false);
        }
        const k = Math.floor((u - START) / STEP),
          f = ((u - START) % STEP) / STEP;
        svg.querySelectorAll(".fm-wire.hot").forEach(w => w.classList.remove("hot"));
        if (u < START || k >= SEQ.length) {
          dot.style.opacity = 0;
          return;
        }
        const [eid, nid] = SEQ[k],
          p = $(eid),
          n = p.getTotalLength(),
          q = p.getPointAtLength(n * ease(Math.min(1, f / 0.8)));
        p.classList.add("hot");
        if (dot.style.opacity !== "1") sfx.pop(0);
        dot.style.opacity = 1;
        dot.setAttribute("cx", q.x);
        dot.setAttribute("cy", q.y);
        dot.setAttribute("fill", p.classList.contains("b") ? "#4493f8" : "#ab7df8");
        for (let j = 0; j < k; j++) {
          $(SEQ[j][1]).classList.add("on");
          $("lane" + LANE[SEQ[j][1]]).classList.add("on");
        }
        if (f >= 0.8) {
          if (popK !== k) {
            popK = k;
            sfx.pop(k);
          }
          $(nid).classList.add("on");
          $("lane" + LANE[nid]).classList.add("on");
        }
      },
      el: h(
        "section",
        { class: "slide mra" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Harvesting developer interventions into linters"), h("h2", {}, letters("Mine · Refine · "), letters("Apply", "l-grad"))),
        svg,
        stats,
        h("div", { class: "ct-src" }, "mined from gh-aw [linter-miner] PRs, [lint-monster] issues and the PRs that closed them · May–Nov 2026")
      ),
    });
  },
});
