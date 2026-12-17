window.CracktroDeck.slide({
  id: "chaos-pr-bundle-fuzzer",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, kpi, letters, resetIndex, sfx, startGroup, svgElement, withPrompt }) => {
    // Chaos PR Bundle Fuzzer: a weekly agent picks a persona and an under-tested git strategy from its cache-memory ledger, commits a tiny sandboxed change and requests one draft test PR, so odd git shapes exercise the Patch to PR packaging; measured strip of its test PRs
    resetIndex();
    const VW = 1800,
      VH = 560;
    const PERSONAS = ["cautious maintainer", "rushed intern", "refactor zealot", "docs tidy bot", "flaky fixer"];
    const STRATS = ["single commit", "two commits", "amend", "staged subset", "minor rename", "line-ending variant", "multi-parent merge", "octopus merge", "diverged history"];
    const CHIPS = ["single", "two commits", "amend", "staged", "rename", "CRLF", "merge", "octopus", "diverged"];
    const INIT = [2, 2, 0, 1, 1, 0, 1, 0, 0];
    // illustrative runs: persona, strategy index, branch, edited file, package, PR title, graph nodes [id, x, y, label, cls, amends], edges
    const RUNS = [
      {
        p: 2,
        s: 7,
        br: "chaos/zealot-octopus",
        file: "tmp/chaos/fanout.md   +3 −0",
        pkg: "git bundle · 4 commits · octopus merge",
        title: "[chaos-test] octopus merge · refactor zealot",
        nodes: [
          ["b0", 620, 230, "base", "base"],
          ["a", 790, 150, "a"],
          ["b", 790, 230, "b"],
          ["c", 790, 310, "c"],
          ["m", 980, 230, "merge ×3", "m"],
        ],
        edges: [
          ["b0", "a"],
          ["b0", "b"],
          ["b0", "c"],
          ["a", "m"],
          ["b", "m"],
          ["c", "m"],
        ],
      },
      {
        p: 1,
        s: 2,
        br: "chaos/intern-amend",
        file: "scratchpad/chaos/notes.md   +2 −1",
        pkg: "git bundle · 1 commit · amended",
        title: "[chaos-test] amend · rushed intern",
        nodes: [
          ["b0", 620, 230, "base", "base"],
          ["c1", 820, 230, "c1"],
          ["c2", 820, 140, "c1′ amend", "", "c1"],
        ],
        edges: [
          ["b0", "c1"],
          ["b0", "c2"],
        ],
      },
      {
        p: 3,
        s: 5,
        br: "chaos/tidy-crlf",
        file: "tests/chaos/eol.txt   +2 −2",
        pkg: "git bundle · 2 commits · CRLF bytes",
        title: "[chaos-test] line endings · docs tidy bot",
        nodes: [
          ["b0", 620, 230, "base", "base"],
          ["c1", 800, 230, "add eol.txt"],
          ["c2", 980, 230, "LF → CRLF"],
        ],
        edges: [
          ["b0", "c1"],
          ["c1", "c2"],
        ],
      },
      {
        p: 0,
        s: 8,
        br: "chaos/cautious-diverged",
        file: "tmp/chaos/ledger.md   +4 −1",
        pkg: "git bundle · 2 commits · 1 merge",
        title: "[chaos-test] diverged · cautious maintainer",
        nodes: [
          ["b0", 620, 230, "base", "base"],
          ["c1", 790, 150, "chaos"],
          ["m1", 790, 310, "main moved"],
          ["r", 980, 230, "reconcile", "m"],
        ],
        edges: [
          ["b0", "c1"],
          ["b0", "m1"],
          ["c1", "r"],
          ["m1", "r"],
        ],
      },
    ];
    const SI = [7, 2, 5, 8];
    const CHECKS = [
      ["detection", "threat scan"],
      ["allowed-files", "tmp/chaos/** · 2 more"],
      ["excluded-files", ".github/workflows/**"],
      ["protected-files", "blocked"],
    ];
    let g = svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(VW), height: "50" });
    [
      [0, 540, "PICK · CACHE-MEMORY"],
      [540, 1220, "GIT · SANDBOX"],
      [1220, 1800, "SAFE OUTPUT"],
    ].forEach(([x0, x1, t]) => {
      g = [g, svgElement("text", { class: "fm-lane-t", x: String((x0 + x1) / 2), y: "33" }, t)];
      if (x0) g = [g, svgElement("line", { class: "fm-div", x1: String(x0), y1: "0", x2: String(x0), y2: String(VH) })];
    });
    g = [g, svgElement("text", { class: "cpf-run", id: "cpfRun", x: "40", y: "92" })];
    [
      ["PERSONA", "cpfP", 142],
      ["STRATEGY", "cpfS", 248],
    ].forEach(([l, id, y]) => {
      g = [
        g,
        [
          svgElement("text", { class: "cpf-lbl", x: "40", y: String(y - 12) }, l),
          svgElement("g", { class: "cpf-reel", id: String(id) }, svgElement("rect", { x: "40", y: String(y), width: "460", height: "62", rx: "10" }), svgElement("text", { x: "270", y: String(y + 41) })),
        ],
      ];
    });
    g = [g, svgElement("text", { class: "cpf-lbl", x: "40", y: "350" }, "LEDGER · UNDER-TESTED FIRST")];
    CHIPS.forEach((n, i) => {
      const x = 40 + (i % 3) * 155,
        y = 364 + Math.floor(i / 3) * 60;
      g = [
        g,
        svgElement(
          "g",
          { class: "cpf-chip", id: "cpfC" + String(i) },
          svgElement("rect", { x: String(x), y: String(y), width: "145", height: "48", rx: "8" }),
          svgElement("text", { x: String(x + 12), y: String(y + 30) }, n),
          svgElement("text", { class: "n", x: String(x + 133), y: String(y + 30) })
        ),
      ];
    });
    g = [g, svgElement("text", { class: "cpf-br", id: "cpfBr", x: "880", y: "92" }, "git switch -c ", svgElement("tspan"))];
    const curve = ([x1, y1], [x2, y2]) => (y1 === y2 ? `M${x1} ${y1}L${x2} ${y2}` : `M${x1} ${y1}C${(x1 + x2) / 2} ${y1} ${(x1 + x2) / 2} ${y2} ${x2} ${y2}`);
    RUNS.forEach((r, k) => {
      const at = Object.fromEntries(r.nodes.map(([id, x, y]) => [id, [x, y]]));
      g = [g, startGroup(svgElement("g", { class: "cpf-g", id: "cpfG" + String(k) }))];
      r.edges.forEach(([a, b]) => (g = [g, svgElement("path", { class: "cpf-ge", id: "cpfE" + String(k) + "_" + String(a) + "_" + String(b), d: String(curve(at[a], at[b])) })]));
      r.nodes.forEach(
        ([id, x, y, l, cls = ""]) =>
          (g = [
            g,
            svgElement(
              "g",
              { class: "cpf-gn " + String(cls), id: "cpfN" + String(k) + "_" + String(id) },
              svgElement("circle", { cx: String(x), cy: String(y), r: String(cls === "m" ? 22 : 18) }),
              svgElement("text", { x: String(x), y: String(y + 46) }, l)
            ),
          ])
      );
      g = [g, endGroup];
    });
    [
      ["cpfF", 372, "EDIT · ALLOWED PATH ONLY"],
      ["cpfK", 456, "PACKAGE"],
    ].forEach(
      ([id, y, k]) =>
        (g = [
          g,
          svgElement(
            "g",
            { class: "cpf-box", id: String(id) },
            svgElement("rect", { x: "580", y: String(y), width: "600", height: "64", rx: "10" }),
            svgElement("text", { class: "k", x: "600", y: String(y + 24) }, k),
            svgElement("text", { class: "v", x: "600", y: String(y + 50) })
          ),
        ])
    );
    g = [g, svgElement("path", { class: "cpf-w", id: "cpfW", d: "M1180 488L1205 488Q1210 488 1210 483L1210 122Q1210 117 1215 117L1240 117" })];
    CHECKS.forEach(([n, v], i) => {
      const y = 96 + i * 52;
      g = [
        g,
        svgElement(
          "g",
          { class: "cpf-ck", id: "cpfX" + String(i) },
          svgElement("rect", { x: "1240", y: String(y), width: "530", height: "42", rx: "8" }),
          svgElement("text", { x: "1256", y: String(y + 27) }, n),
          svgElement("text", { x: "1420", y: String(y + 27), style: "fill:#9198a1" }, v),
          svgElement("text", { class: "v", x: "1754", y: String(y + 28) }, "✓")
        ),
      ];
    });
    let bx = 1260,
      badges = [];
    [
      ["draft", ""],
      ["test-in-progress", "a"],
      ["expires 4h", ""],
    ].forEach(([t, c]) => {
      const w = t.length * 8.6 + 22;
      badges = [badges, svgElement("g", { class: "b " + String(c) }, svgElement("rect", { x: String(bx), y: "440", width: String(w), height: "26", rx: "13" }), svgElement("text", { x: String(bx + w / 2), y: "458" }, t))];
      bx += w + 10;
    });
    g = [
      g,
      svgElement(
        "g",
        { class: "cpf-pr", id: "cpfPR" },
        ...deckChildren(
          svgElement("rect", { x: "1240", y: "330", width: "530", height: "150", rx: "12" }),
          svgElement("text", { class: "s", x: "1260", y: "360" }, "PULL REQUEST · ONE PER RUN"),
          svgElement("text", { class: "t", id: "cpfPRt", x: "1260", y: "394" }),
          svgElement("text", { class: "s", id: "cpfPRb", x: "1260", y: "424" }),
          badges
        )
      ),
    ];
    g = [g, svgElement("text", { class: "cpf-nt", id: "cpfNt", x: "1240", y: "514" }, "next run closes it · close-older-pull-requests")];
    g = [g, svgElement("text", { class: "cpf-lbl", x: "1240", y: "550" }, "↑ RUNS THE PATCH TO PR CHECKS")];
    g = [g, svgElement("circle", { class: "cpf-dot", r: "9", cx: "-50", cy: "-50", style: "opacity:0" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "cpf-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".cpf-dot"),
      wire = $("cpfW"),
      reelP = $("cpfP"),
      reelS = $("cpfS");
    const ease = aw.ease;
    let counts = INIT.slice(),
      cyc = -1,
      cs = 0,
      len = 0,
      ev = [],
      evI = 0,
      fly = -1,
      spinP = -1,
      spinS = -1;
    const chips = () => {
      const lo = Math.min(...counts);
      counts.forEach((n, i) => {
        $(`cpfC${i}`).classList.toggle("low", n === lo);
        $(`cpfC${i}`).querySelector(".n").textContent = n;
      });
    };
    const reset = c => {
      const k = c % RUNS.length,
        r = RUNS[k];
      if (!k) counts = INIT.slice();
      svg.querySelectorAll(".on, .hit, .ghost").forEach(x => x.classList.remove("on", "hit", "ghost"));
      $(`cpfG${k}`).classList.add("on");
      $("cpfRun").textContent = `WEEK ${k + 1} · ONE RUN`;
      $("cpfBr").querySelector("tspan").textContent = r.br;
      $("cpfF").querySelector(".v").textContent = r.file;
      $("cpfK").querySelector(".v").textContent = r.pkg;
      $("cpfPRt").textContent = r.title;
      $("cpfPRb").textContent = `${r.br} → main`;
      reelP.classList.add("spin");
      reelS.classList.add("spin");
      chips();
      dot.style.opacity = 0;
      fly = spinP = spinS = -1;
      ev = [];
      evI = 0;
      const at = (ms, fn) => ev.push([ms, fn]);
      at(900, () => (reelP.classList.replace("spin", "on"), (reelP.querySelector("text").textContent = PERSONAS[r.p]), sfx.key()));
      at(1500, () => (reelS.classList.replace("spin", "on"), (reelS.querySelector("text").textContent = STRATS[r.s]), $(`cpfC${SI[k]}`).classList.add("on"), sfx.key()));
      at(1800, () => (counts[SI[k]]++, chips(), sfx.pop(3)));
      at(2100, () => ($("cpfBr").classList.add("on"), sfx.pop(4)));
      r.nodes.forEach(([id, , , , , amends], i) =>
        at(2400 + i * 400, () => {
          $(`cpfN${k}_${id}`).classList.add("on");
          r.edges.forEach(([a, b]) => b === id && $(`cpfE${k}_${a}_${b}`).classList.add("on"));
          if (amends) $(`cpfN${k}_${amends}`).classList.add("ghost");
          sfx.pop(5 + i);
        })
      );
      const G = 2400 + r.nodes.length * 400;
      at(G + 200, () => ($("cpfF").classList.add("on"), sfx.pop(9)));
      at(G + 700, () => ($("cpfK").classList.add("on"), sfx.pop(10)));
      at(G + 1000, () => (fly = G + 1000));
      at(G + 1800, () => ((fly = -1), (dot.style.opacity = 0)));
      CHECKS.forEach((_, j) => at(G + 1800 + j * 360, () => ($(`cpfX${j}`).classList.add("on"), sfx.pop(j + 2))));
      const C = G + 1800 + CHECKS.length * 360;
      at(C + 200, () => ($("cpfPR").classList.add("on", "hit"), sfx.notify(false)));
      at(C + 900, () => $("cpfNt").classList.add("on"));
      return C + 3200;
    };
    // measured: "[chaos-test]" PRs on chaos/ branches; strategy mentions in title or branch (a PR can name several)
    const MIX = [
      ["amend", 149],
      ["staged", 140],
      ["two", 138],
      ["CRLF", 113],
      ["rename", 98],
      ["single", 45],
      ["diverge", 34],
      ["octopus", 30],
      ["merge", 24],
    ];
    const TW = 560,
      BW = 40,
      PITCH = TW / MIX.length;
    let tl = [svgElement("text", { class: "t", x: "0", y: "16" }, "STRATEGY MENTIONS · A PR CAN NAME SEVERAL"), svgElement("line", { class: "ax", x1: "0", y1: "112", x2: String(TW), y2: "112" })];
    MIX.forEach(([l, n], i) => {
      const x = i * PITCH + (PITCH - BW) / 2,
        hh = (n / 149) * 70;
      tl = [
        tl,
        [
          svgElement("rect", { class: String(n < 50 ? "lo" : ""), style: "--i:" + String(i), x: String(x), y: String(112 - hh), width: String(BW), height: String(hh), rx: "2" }),
          svgElement("text", { class: "v", x: String(x + BW / 2), y: String(106 - hh) }, n),
          svgElement("text", { class: "m", x: String(x + BW / 2), y: "130" }, l),
        ],
      ];
    });
    const tlSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    tlSvg.setAttribute("class", "dhm-tl");
    tlSvg.setAttribute("width", TW);
    tlSvg.setAttribute("height", 136);
    tlSvg.replaceChildren(...deckChildren(tl));
    const strip = h(
      "div",
      { class: "dhm cpf-m" },
      h("div", { class: "dhm-k" }, kpi("507", "test PRs", "in 200 days"), kpi("0", "merged", "by design"), kpi("1 file", "median", "5 lines changed"), kpi("423 → 84", "PRs while", ["every 4 h → weekly"])),
      tlSvg
    );
    // Show evidence beside every flow node: [button, x, y] in SVG units (the SVG sits 1:1 at stage 60, 290)
    const EVB = [
      [
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Chaos weekly schedule",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 3,
          lines: ['name: "Chaos PR Bundle Fuzzer"', "description: Stress-tests safe-output create-pull-request git patch/bundle handling with randomized small-change personas", "on:", '  schedule: "every 7 days"', "  workflow_dispatch:"],
          mark: [6],
          note: "The run counter is weekly because the workflow is scheduled every 7 days, with a manual dispatch as well.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L3-L7",
        }),
        290,
        66,
      ],
      [
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Chaos persona role",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 61,
          lines: [
            "# Chaos PR Bundle Fuzzer",
            "",
            "You are a chaos-testing agent focused on safe-output `create_pull_request` robustness for git patch/bundle packaging.",
            "",
            "## Goal",
            "",
            'Generate one randomized "agent persona" that performs a small change scenario, runs git operations, and requests a test PR.',
          ],
          mark: [63, 67],
          note: "The prompt makes the agent a chaos tester that plays one randomized persona per run; the persona names on the reel are the prompt's own examples.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L61-L67",
        }),
        502,
        155,
      ],
      [
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Chaos strategy pick",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 85,
          lines: [
            "1. Load previous ledger if present.",
            "2. Select one randomized persona (examples: cautious maintainer, rushed intern, refactor zealot, docs tidy bot, flaky fixer) and one strategy (single commit, two commits, amend, staged subset, minor rename, line-ending variant, multi-parent merge commit, octopus merge, diverged history reconciliation).",
            "3. Prefer strategies that were under-tested in previous runs while balancing simple and complex strategy categories across runs.",
          ],
          mark: [86, 87],
          note: "Each run picks one of nine git strategies, preferring those the ledger shows as under-tested.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L85-L87",
        }),
        502,
        261,
      ],
      [
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Chaos strategy ledger",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 79,
          lines: ["## Randomized Persona Selection", "", "Use cache-memory to keep a rolling strategy ledger across runs at `/tmp/gh-aw/cache-memory/chaos-pr-bundle-fuzzer.json`.", "", "For each run:"],
          mark: [81],
          note: "The ledger is a JSON file in cache-memory that survives across runs; the counts on the chips are illustrative.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L79-L83",
        }),
        502,
        364,
      ],
      [
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Chaos branch rule",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 71,
          lines: [
            "1. Request exactly **one PR per run** when safe test changes can be produced.",
            "2. Every PR branch name must start with `chaos/`.",
            "3. Every PR body must include this exact sentence (plain text, no markdown formatting):",
          ],
          mark: [72],
          note: "Every test branch must start with chaos/, so the branch names on the slide all share that prefix.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L71-L73",
        }),
        542,
        66,
      ],
      [
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Chaos git operations",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 95,
          lines: [
            "3. Execute git operations to exercise bundling behavior (for example: branch create, add, commit, optional amend or second commit).",
            "4. Verify changed files are still within allowed scope.",
            "5. Record the selected scenario and summary stats in cache-memory before requesting the PR; the request records an intent, not confirmation that a PR was created.",
          ],
          mark: [95],
          note: "The agent shapes the commit graph with real git operations to exercise bundling; the graphs drawn here are illustrative.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L95-L97",
        }),
        542,
        212,
      ],
      [
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Chaos sandboxed edits",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 91,
          lines: ["For the selected persona:", "", "1. Create a scenario-specific branch that starts with `chaos/`.", "2. Apply only small file edits under `tmp/chaos/**`, `scratchpad/chaos/**`, or `tests/chaos/**`."],
          mark: [94],
          note: "Edits stay small and under three chaos paths only.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L91-L94",
        }),
        542,
        386,
      ],
      [
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Bundle transport docs",
          file: "docs/src/content/docs/reference/safe-outputs-pull-requests.md",
          first: 161,
          lines: [
            "### How it works",
            "",
            "The agent's commits are packaged as a **git bundle** and uploaded as an Actions artifact. A separate, permission-controlled `safe_outputs` job then:",
            "",
            "1. Checks out the target repository at the base branch (shallow, depth 1), and fetches any additional `fetch:` refs declared in `checkout:` for that repository.",
          ],
          mark: [163],
          note: "The agent's commits travel as a git bundle to a separate safe_outputs job; that packaging is what the fuzzer stresses.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/safe-outputs-pull-requests.md?plain=1#L161-L165",
        }),
        542,
        470,
      ],
      [
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Chaos threat detection",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 48,
          lines: ["  - shared/graders.md", "features:", "  gh-aw-detection: true"],
          mark: [50],
          note: "Threat detection is switched on, so each bundle is scanned before the safe-outputs job applies it.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L48-L50",
        }),
        1774,
        99,
      ],
      [
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Chaos allowed files",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 36,
          lines: ["    allowed-files:", '      - "tmp/chaos/**"', '      - "scratchpad/chaos/**"', '      - "tests/chaos/**"'],
          mark: [36],
          note: "allowed-files limits the patch to the three chaos paths.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L36-L39",
        }),
        1774,
        151,
      ],
      [
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Chaos excluded files",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 40,
          lines: ["    excluded-files:", '      - ".github/workflows/**"', "    protected-files: blocked"],
          mark: [40, 41],
          note: "excluded-files drops any change under .github/workflows before the patch is applied.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L40-L42",
        }),
        1774,
        203,
      ],
      [
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Chaos protected files",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 42,
          lines: ["    protected-files: blocked", "  noop:", "timeout-minutes: 30"],
          mark: [42],
          note: "protected-files: blocked refuses the pull request outright if a protected file changed.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L42-L44",
        }),
        1774,
        255,
      ],
      [
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Chaos test PR config",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 25,
          lines: [
            "safe-outputs:",
            "  create-pull-request:",
            '    title-prefix: "[chaos-test] "',
            "    preserve-branch-name: true",
            "    recreate-ref: true",
            "    labels: [test-in-progress]",
            "    draft: true",
            "    max: 1",
            "    expires: 4h",
          ],
          mark: [27, 30, 31, 33],
          note: "One draft pull request per run, titled [chaos-test], labelled test-in-progress and expiring after 4 hours.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L25-L33",
        }),
        1774,
        387,
      ],
      [
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Chaos close older PRs",
          file: ".github/workflows/chaos-pr-bundle-fuzzer.md",
          first: 33,
          lines: ["    expires: 4h", '    if-no-changes: "ignore"', "    close-older-pull-requests: true"],
          mark: [35],
          note: "close-older-pull-requests closes the previous run's test pull request when the next one opens.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L33-L35",
        }),
        1774,
        494,
      ],
    ];
    const evbs = EVB.map(([b, x, y]) => (Object.assign(b.style, { position: "absolute", left: 60 + x + "px", top: 290 + y + "px", zIndex: 5 }), b));
    return withPrompt({
      id: "chaos-pr-bundle-fuzzer",
      group: "data",
      under: "patch-to-pr",
      notes:
        "What: An illustrative loop of the Chaos PR Bundle Fuzzer; the personas, branches, files and four runs are synthetic. Once a week an agent picks a persona and one git strategy, preferring strategies its cache-memory ledger has tried least. It commits a tiny change under a chaos path and requests one draft test pull request through create-pull-request, so the bundle passes the same detection and file-policy checks as Patch to PR.\nWhy: Odd git shapes, such as amends, octopus merges, CRLF bytes and diverged history, are where packaging breaks; a fuzzer meets them before a real agent does. Measured, snapshot 4 December 2026: 507 test pull requests from 15 May to 1 December, none merged by design, median one file and five lines; 423 came while it ran every 4 hours, 84 after the switch to weekly.\nWhen: Use the pattern when a safe output must handle inputs you cannot enumerate.",
      enter() {
        cyc = -1;
      },
      tick(t) {
        if (cyc < 0 || t - cs >= len) {
          cs = t;
          len = reset(++cyc);
        }
        const u = t - cs;
        while (evI < ev.length && ev[evI][0] <= u) ev[evI++][1]();
        if (u < 900) {
          const i = Math.floor(u / 70) % PERSONAS.length;
          if (i !== spinP) reelP.querySelector("text").textContent = PERSONAS[(spinP = i)];
        }
        if (u < 1500) {
          const i = Math.floor(u / 60) % STRATS.length;
          if (i !== spinS) reelS.querySelector("text").textContent = STRATS[(spinS = i)];
        }
        if (fly < 0) return;
        const q = wire.getPointAtLength(wire.getTotalLength() * ease(Math.min(1, (u - fly) / 800)));
        dot.style.opacity = 1;
        dot.setAttribute("cx", q.x);
        dot.setAttribute("cy", q.y);
      },
      el: h(
        "section",
        { class: "slide", "--lg": "#79c0ff" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "A weekly chaos agent feeds create-pull-request odd git shapes"), h("h2", {}, letters("Chaos PR Bundle "), letters("Fuzzer", "l-grad"))),
        svg,
        ...evbs,
        strip,
        h("div", { class: "dhm-cap cpf-cap" }, "MEASURED · snapshot 4 Dec 2026 · test PRs 15 May–1 Dec 2026 (200 d) · loop illustrative")
      ),
    });
  },
});
