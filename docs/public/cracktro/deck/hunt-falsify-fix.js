window.CracktroDeck.slide({
  id: "hunt-falsify-fix",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, kpi, letters, resetIndex, sfx, startGroup, svgElement, withPrompt }) => {
    // Hunt · Falsify · Fix: a deterministic job scopes 40 risk-ranked files a day, a sandboxed agent runs the vulnhunt skill and falsifies every candidate, the survivor becomes one issue that Copilot fixes; the measured strip covers gh-aw's daily VulnHunter scan
    resetIndex();
    const VW = 2160,
      VH = 680,
      PY = 170,
      PH = 290,
      IX = 1476,
      IW = 330,
      FX = 1830,
      FW = 310,
      CX = 745,
      CW = 150,
      CH = 40;
    const ico = aw.icon;
    // wraps custom markup in an evidence node: the runtime's button attributes and a dashed halo [x, y, w, h, rx] behind it
    const evg = ({ evidence }, [hx, hy, hw, hh, hr], inner) => {
      const el = aw.agent({ x: 0, y: 0, evidence });
      el.setAttribute("class", "fm-tooltip fm-evidence");
      el.replaceChildren(...deckChildren([svgElement("rect", { class: "fm-halo", x: String(hx), y: String(hy), width: String(hw), height: String(hh), rx: String(hr) }), inner]));
      return el;
    };
    const agent = (id, c, y, w, label, icon, fill, cls, ev) => {
      const x = c - (w - 34) / 2;
      return evg(
        ev,
        [x - 48, y - 48, w + 62, 96, 48],
        svgElement(
          "g",
          { class: "fm-task", id: String(id) },
          ...deckChildren(
            svgElement("g", { class: "fm-pill " + String(cls) }, svgElement("rect", { x: String(x), y: String(y - 25), width: String(w), height: "50", rx: "25" }), svgElement("text", { x: String(x + 18 + w / 2), y: String(y + 8) }, label)),
            "\n      ",
            svgElement("circle", { cx: String(x), cy: String(y), r: "34", fill: String(fill) }),
            ico(icon, x, y + 1, icon === "copilot" ? 38 : 30)
          )
        )
      );
    };
    // the deterministic scoping job, top to bottom; each bar opens the bundle-job lines that do it
    const FUNNEL = [
      [
        640,
        "repo snapshot · git archive",
        {
          evidence: {
            kind: "yaml",
            title: "Real repo snapshot",
            file: ".github/workflows/daily-vulnhunter-scan.md",
            first: 52,
            lines: [
              "          # Snapshot the repository, then keep only scannable, non-generated source.",
              '          git archive --format=tar HEAD | tar -xf - -C "$REPO_ROOT"',
              '          find "$REPO_ROOT" -type f \\',
              "            ! \\( -name '*.go' -o -name '*.cjs' -o -name '*.js' -o -name '*.ts' -o -name '*.sh' \\) \\",
              "            -delete",
            ],
            mark: [53],
            note: "A deterministic bundle job snapshots the repository with git archive and keeps only Go, JavaScript, TypeScript and shell files.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L52-L56",
          },
        },
      ],
      [
        560,
        "source only · no tests",
        {
          evidence: {
            kind: "yaml",
            title: "Real source-only filter",
            file: ".github/workflows/daily-vulnhunter-scan.md",
            first: 57,
            lines: [
              '          find "$REPO_ROOT" -type f \\',
              "            \\( -name '*_test.go' -o -name '*.test.cjs' -o -name '*.test.js' -o -name '*.test.ts' \\) \\",
              "            -delete",
              '          find "$REPO_ROOT" -type d -empty -delete',
            ],
            mark: [58],
            note: "Test files and empty directories are deleted, so the agent scans production source only.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L57-L60",
          },
        },
      ],
      [
        480,
        "risk-ranked · exec · http · tokens",
        {
          evidence: {
            kind: "yaml",
            title: "Real risk ranking",
            file: ".github/workflows/daily-vulnhunter-scan.md",
            first: 63,
            lines: [
              '          HITS="$RUNNER_TEMP/vulnhunter-hits.tsv"',
              '          : > "$HITS"',
              "          add_hits() {",
              '            (cd "$REPO_ROOT" || return; grep -rlE "$2" . 2>/dev/null || true) \\',
              "              | sed 's|^\\./||' \\",
              '              | awk -v w="$1" \'{print w"\\t"$0}\' >> "$HITS"',
              "          }",
              "          add_hits 5 'exec\\.Command|exec\\.CommandContext|child_process|execSync|spawnSync'",
              "          add_hits 4 'http\\.NewRequest|http\\.Get|http\\.Post|url\\.Parse|fetch\\('",
              "          add_hits 4 'Authorization|GITHUB_TOKEN|[Bb]earer |_API_KEY|\\.Token'",
            ],
            mark: [70, 71, 72],
            note: "Files are ranked by weighted hits for subprocess calls, HTTP requests and tokens, so the riskiest code comes first.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L63-L72",
          },
        },
      ],
      [
        400,
        "20 core + 20 rotating",
        {
          evidence: {
            kind: "yaml",
            title: "Real bounded scan scope",
            file: ".github/workflows/daily-vulnhunter-scan.md",
            first: 80,
            lines: [
              "          # Bounded per-run scope: the highest-risk core plus a window that rotates",
              "          # daily through the remainder, so coverage accumulates across runs.",
              "          CORE=20",
              "          ROTATING=20",
              "          DAY=$((10#$(date -u +%j)))",
            ],
            mark: [82, 83],
            note: "Each run is bounded to the 20 highest-risk files plus a 20-file window.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L80-L84",
          },
        },
      ],
    ];
    // illustrative candidates; GATE[cycle parity][row] = gate that falsifies it (3 = survives)
    const CAND = ["git argv", "fetch URL", "env token", "zip args", "run expr"];
    const GATES = [
      [952, "reachable?"],
      [1122, "attacker input?"],
      [1292, "new capability?"],
    ];
    const KILL = [
      [1, 0, 3, 2, 0],
      [1, 0, 2, 2, 0],
    ];
    const CY = i => 200 + i * 54,
      SURV = 2;
    const PANELS = [
      [
        IX,
        IW,
        "[vulnhunter]",
        "ISSUE",
        [
          ["fail", "CWE-88 arg injection"],
          ["", "imported ref → git argv"],
          ["pass", "✓ reachable"],
          ["pass", "✓ attacker input"],
          ["pass", "✓ new capability"],
        ],
      ],
      [
        FX,
        FW,
        "fix argv injection",
        "PR",
        [
          ["fn", "remote_fetch.go"],
          ["", "- args = [ref]"],
          ["add", "+ args = [--, ref]"],
          ["add", "+ regression test"],
          ["pass", "✓ merged"],
        ],
      ],
    ];
    // [edge id, path, color, label, lx, ly]
    const EDGES = [
      ["hffE0", "M664 502 H690 V106 H908", "p", "40 files in scope", 800, 90],
      ["hffE1", `M1424 ${CY(SURV) + CH / 2} H${IX - 8}`, "p", "", 0, 0],
      ["hffE2", `M${IX + IW / 2} ${PY - 8} V106 H${1985 - 83 - 42}`, "p", "assign", 1700, 90],
      ["hffE3", `M1985 ${PY + PH + 4} V606`, "b", "review", 2050, 556],
      ["hffE4", "M1886 638 H300 V532", "g", "merged · tomorrow the window rotates", 1100, 624],
    ];
    let g = svgElement("defs", {}, ...deckChildren(aw.avatarClip("hffClip"), "\n      ", aw.arrows("hff"), "\n      ", aw.arrow("hffG", "#3fb950")));
    g = [
      g,
      aw.lanes(
        [
          [0, 720, "SCOPE · DETERMINISTIC"],
          [720, 1440, "HUNT · FALSIFY · SANDBOXED"],
          [1440, VW, "FIX · COPILOT"],
        ],
        { id: "hffLane", width: VW, height: VH - 90 }
      ),
    ];
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "yaml",
            title: "Real daily schedule",
            file: ".github/workflows/daily-vulnhunter-scan.md",
            first: 6,
            lines: ["on:", "  schedule: daily", "  workflow_dispatch:"],
            mark: [7],
            note: "The workflow runs once a day on a schedule, and can also be started by hand.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L6-L8",
          },
        },
        [14, 80, 146, 52, 26],
        svgElement("g", { class: "rpa-day" }, ...deckChildren(ico("calendar", 40, 106, 26, "#ab7df8"), svgElement("text", { id: "hffDay", x: "62", y: "115" }, "DAY 1")))
      ),
    ];
    FUNNEL.forEach(
      ([w, t, ev], i) =>
        (g = [
          g,
          evg(
            ev,
            [360 - w / 2 - 6, 144 + i * 72, w + 12, 68, 14],
            svgElement(
              "g",
              { class: "hff-bar", id: "hffF" + String(i) },
              svgElement("rect", { x: String(360 - w / 2), y: String(150 + i * 72), width: String(w), height: "56", rx: "10" }),
              svgElement("text", { x: "360", y: String(185 + i * 72) }, t)
            )
          ),
        ])
    );
    // 20 core files, then a ranked tail where a 20-file window rotates daily
    let tape = [svgElement("text", { class: "hff-sl", x: "60", y: "470" }, "core"), svgElement("text", { class: "hff-sl", x: "304", y: "470" }, "rotating window →")];
    for (let i = 0; i < 20; i++) tape = [tape, svgElement("rect", { class: "hff-cell core", x: String(60 + i * 11), y: "482", width: "8", height: "40", rx: "2" })];
    for (let i = 0; i < 40; i++) tape = [tape, svgElement("rect", { class: "hff-cell tail", "data-i": String(i), x: String(300 + i * 9), y: "482", width: "6", height: "40", rx: "2" })];
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "yaml",
            title: "Real rotating window",
            file: ".github/workflows/daily-vulnhunter-scan.md",
            first: 86,
            lines: [
              "          TAIL_COUNT=$((TOTAL - CORE))",
              "          {",
              '            head -n "$CORE" "$RANKED"',
              '            if [ "$TAIL_COUNT" -gt "$ROTATING" ]; then',
              "              OFFSET=$(( (DAY * ROTATING) % TAIL_COUNT ))",
              '              tail -n +"$((CORE + 1))" "$RANKED" \\',
              '                | awk -v off="$OFFSET" -v n="$ROTATING" -v total="$TAIL_COUNT" \\',
              "                    'NR > off && NR <= off + n { print } off + n > total && NR <= off + n - total { print }'",
            ],
            mark: [88, 90],
            note: "The core is always scanned; the offset moves the window through the ranked tail each day, so coverage accumulates across runs.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L86-L93",
          },
        },
        [44, 444, 626, 92, 18],
        tape
      ),
    ];
    let gates = [];
    GATES.forEach(
      ([x, t], i) =>
        (gates = [
          gates,
          svgElement(
            "g",
            { class: "hff-gate", id: "hffG" + String(i) },
            svgElement("line", { x1: String(x), y1: String(i % 2 ? 160 : 186), x2: String(x), y2: String(CY(4) + CH + 14) }),
            svgElement("text", { x: String(x), y: String(i % 2 ? 152 : 178) }, t)
          ),
        ])
    );
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "markdown",
            title: "Real falsification step",
            file: ".github/workflows/daily-vulnhunter-scan.md",
            first: 185,
            lines: [
              "5. Apply the injection phase to the candidates, falsify every candidate finding with the",
              "   verification phase, and save confirmed findings to `/tmp/gh-aw/agent/vulnhunter/out/`.",
              "",
              "## Reporting Rules",
              "",
              "- Only report findings that survive VulnHunter's falsification/disproof process.",
            ],
            mark: [185, 190],
            note: "Every candidate finding goes through VulnHunter's verification phase, and only survivors may be reported.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L185-L190",
          },
        },
        [884, 134, 492, 344, 24],
        gates
      ),
    ];
    CAND.forEach(
      (t, i) =>
        (g = [
          g,
          svgElement(
            "g",
            { class: "hff-cand", id: "hffC" + String(i) },
            svgElement("rect", { x: "0", y: String(CY(i)), width: String(CW), height: String(CH), rx: "20" }),
            svgElement("text", { x: String(CW / 2), y: String(CY(i) + 27) }, t),
            svgElement("text", { class: "x", x: String(CW + 22), y: String(CY(i) + 28) }, "✕")
          ),
        ])
    );
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "markdown",
            title: "Real noop rule",
            file: ".github/workflows/daily-vulnhunter-scan.md",
            first: 191,
            lines: [
              "- Do not report speculative, low-confidence, or test-only issues.",
              "- If there are no verified exploitable findings, call `noop` with a short explanation.",
              "- If there are verified findings, create exactly one issue summarizing up to the 3 highest-confidence vulnerabilities.",
            ],
            mark: [192],
            note: "With no verified exploitable finding, the run ends with a noop instead of an issue.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L191-L193",
          },
        },
        [892, 512, 376, 40, 20],
        svgElement("text", { class: "sdd-stamp hff-noop", id: "hffNoop", x: "1080", y: "540", "text-anchor": "middle" }, "noop · no candidate survived")
      ),
    ];
    g = [g, svgElement("text", { class: "hff-sl hff-nobs", x: "1080", y: "592" }, "illustrative leads · real rejected leads stay in the sandbox, not observable")];
    const sp = s => s.replace(/ /g, "\u00a0");
    const PEV = [
      {
        evidence: {
          kind: "issue",
          title: "Real VulnHunter issue",
          file: "Issue #47940",
          outcome: "Fixed by Copilot · PR #47957 merged",
          first: 7,
          lines: [
            "**Type:** Argument injection into `git` subprocess (CWE-88) → arbitrary file write / DoS",
            "**Severity:** Medium (High in token-less CI / unauthenticated contexts, where the fallback path is the norm)",
            "",
            "### Affected code",
            "- `pkg/parser/remote_download_file.go`",
            '  - `downloadFileViaGit` L321: `exec.CommandContext(ctx, "git", "archive", "--remote="+repoURL, ref, path)`',
            '  - `downloadFileViaGitClone` L408: `exec.CommandContext(ctx, "git", "-C", tmpDir, "checkout", ref)`',
            "- `pkg/parser/remote_resolve_sha.go`",
          ],
          mark: [7],
          note: "Daily VulnHunter Scan opened this issue; Copilot fixed it in a merged pull request (#47957).",
          href: "https://github.com/github/gh-aw/issues/47940",
          source: {
            kind: "yaml",
            file: ".github/workflows/daily-vulnhunter-scan.md",
            first: 133,
            lines: ["safe-outputs:", "  create-issue:", '    title-prefix: "[vulnhunter] "', "    labels: [security, vulnhunter, cookie]", "    close-older-issues: true", "    max: 1"],
            mark: [135, 136, 138],
            note: "Survivors become at most one issue a run, prefixed [vulnhunter] and labelled cookie.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L133-L138",
          },
        },
      },
      {
        evidence: {
          kind: "pull",
          title: "Real Copilot fix",
          file: "PR #47957",
          outcome: "Merged",
          first: 3,
          lines: ["## Changes", "", "- **`pkg/gitutil/gitutil.go`** — two new shared guards:", "  - `ValidateGitRef`: rejects empty, leading-`-`, and `..`-containing refs", "  - `ValidateGitPath`: rejects empty and leading-`-` paths"],
          mark: [6, 7],
          note: "The Copilot coding agent fixed #47940 in this merged pull request, adding argument guards for git refs and paths.",
          href: "https://github.com/github/gh-aw/pull/47957",
        },
      },
    ];
    PANELS.forEach(([x, w, file, tag, lines], i) => {
      let p = [
        startGroup(svgElement("g", { class: "sdd-panel", id: "hffP" + String(i) })),
        svgElement("rect", { class: "sdd-card", x: String(x), y: String(PY), width: String(w), height: String(PH), rx: "16" }),
        "\n        ",
        svgElement("line", { class: "sdd-hd", x1: String(x), y1: String(PY + 50), x2: String(x + w), y2: String(PY + 50) }),
        "\n        ",
        svgElement("text", { class: "sdd-file", x: String(x + 20), y: String(PY + 33) }, file),
        svgElement("text", { class: "sdd-tag", x: String(x + w - 20), y: String(PY + 32) }, tag),
      ];
      lines.forEach(([c, s], j) => (p = [p, svgElement("text", { class: "sdd-ln " + String(c), id: "hffL" + String(i) + "_" + String(j), x: String(x + 20), y: String(PY + 88 + j * 42) }, sp(s))]));
      g = [g, evg(PEV[i], [x - 10, PY - 10, w + 20, PH + 20, 24], [p, endGroup])];
    });
    for (const [id, d, c, lab, lx, ly] of EDGES) {
      g = [g, svgElement("path", { class: "fm-wire " + String(c), id: String(id), d: String(d), "marker-end": "url(#hff" + String(c.toUpperCase()) + ")" })];
      if (lab) g = [g, svgElement("text", { class: "mra-l " + String(c), x: String(lx), y: String(ly), "text-anchor": "middle" }, lab)];
    }
    g = [
      g,
      agent("hffHunter", 1080, 106, 290, "VulnHunter", "shieldCheck", "#8957e5", "", {
        evidence: {
          kind: "markdown",
          title: "Real VulnHunter prompt",
          file: ".github/workflows/daily-vulnhunter-scan.md",
          first: 164,
          lines: [
            "The bundle job already did the reconnaissance deterministically: the snapshot contains",
            "source files only, and `scope/candidates.txt` holds the pre-ranked, budget-sized scan",
            "scope for this run. Work inside that scope — you must finish within the run's AI credit",
            "budget, so spend it on analysis, not on exploring the repository.",
          ],
          mark: [164, 165],
          note: "The bundle job already did the reconnaissance, so the agent spends its budget only on the pre-ranked scope.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L164-L167",
        },
      }),
    ];
    g = [
      g,
      agent("hffCopilot", 1985, 106, 200, "Copilot", "copilot", "#238636", "g", {
        evidence: {
          kind: "yaml",
          title: "Real Copilot assignment",
          file: ".github/workflows/issue-monster.md",
          first: 547,
          lines: ["  assign-to-agent:", "    name: copilot", "    allowed: [copilot]", "    required-labels: [cookie]", "    max: 3"],
          mark: [548, 550],
          note: "Issue Monster assigns cookie-labelled issues, such as VulnHunter reports, to the Copilot coding agent.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L547-L551",
        },
      }),
    ];
    g = [
      g,
      evg(
        {
          evidence: {
            kind: "markdown",
            title: "Real maintainer review",
            file: "docs/src/content/docs/patterns/research-plan-assign-ops.md",
            first: 99,
            lines: [
              "For multi-issue plans, assignments can run in parallel—Copilot works independently on each issue and opens separate PRs.",
              "",
              "### Phase 4: Merge",
              "",
              "Copilot's pull request is reviewed by a human maintainer. The maintainer checks correctness, runs tests, and merges. The tracking issue created in Phase 2 closes automatically when all sub-issues are resolved.",
            ],
            mark: [103],
            note: "A human maintainer reviews, tests and merges each Copilot pull request.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L99-L103",
          },
        },
        [1874, 596, 273, 80, 40],
        svgElement(
          "g",
          { class: "fm-task", id: "hffDev" },
          svgElement("g", { class: "fm-pill b" }, svgElement("rect", { x: "1920", y: "613", width: "215", height: "50", rx: "25" }), svgElement("text", { x: String(1920 + 18 + 107), y: "646" }, "Maintainer")),
          "\n      ",
          svgElement("circle", { cx: "1920", cy: "638", r: "34", fill: "#0d1117", stroke: "#4493f8", "stroke-width": "3" }),
          svgElement("image", { href: "assets/avatars/mona.jpg", x: String(1920 - 31), y: String(638 - 31), width: "62", height: "62", "clip-path": "url(#hffClip)" })
        )
      ),
    ];
    g = [g, svgElement("circle", { class: "fm-dot sdd-dot", r: "9" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg mra-svg sdd-svg dh-svg hff-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".sdd-dot");
    const cues = aw.cues({ svg, dot, pop: k => sfx.pop(k) });
    const ease = aw.ease;
    // falsification: every live candidate walks right; a candidate stops at the gate that falsifies it
    const HUNT = 5600,
      WALK = 3600,
      X1 = 1270;
    const stopX = k => (k < 3 ? GATES[k][0] - CW - 8 : X1);
    let cs = 0,
      cyc = -1,
      len = 0,
      dead = [];
    const on = (id, cls = "on") => $(id).classList.add(cls);
    const off = (id, cls = "on") => $(id).classList.remove(cls);
    const script = c => {
      const { at, flight } = cues.clear();
      const kill = KILL[c % 2];
      at(150, () => (on("hffLane0"), sfx.key(0.6)));
      FUNNEL.forEach((_, i) => at(400 + i * 380, () => (on(`hffF${i}`), sfx.key(0.7))));
      at(2000, () => (svg.querySelectorAll(".hff-cell.core").forEach(r => r.classList.add("on")), sfx.pop(2)));
      at(2300, () => {
        const w = (c * 10) % 30;
        svg.querySelectorAll(".hff-cell.tail").forEach(r => r.classList.toggle("on", +r.dataset.i >= w && +r.dataset.i < w + 20));
        sfx.pop(3);
      });
      flight(2700, "hffE0", 1100, "#ab7df8", 4);
      at(3800, () => (on("hffLane1"), on("hffHunter"), sfx.key(0.8)));
      CAND.forEach((_, i) => at(4100 + i * 220, () => (on(`hffC${i}`), sfx.key(0.5))));
      at(HUNT - 100, () => svg.querySelectorAll(".hff-gate").forEach(x => x.classList.add("on")));
      if (kill[SURV] < 3) {
        at(HUNT + WALK + 300, () => (on("hffNoop"), sfx.review()));
        return HUNT + WALK + 3000;
      }
      at(HUNT + WALK, () => (on(`hffC${SURV}`, "hit"), sfx.notify()));
      flight(HUNT + WALK + 200, "hffE1", 300, "#ab7df8", 5);
      const T = HUNT + WALK + 500;
      at(T, () => (on("hffLane2"), on("hffP0"), off(`hffC${SURV}`)));
      PANELS[0][4].forEach((_, j) => at(T + 200 + j * 220, () => (on(`hffL0_${j}`), sfx.key(0.5))));
      at(T + 1400, () => (on("hffP0", "bad"), sfx.pop(6)));
      flight(T + 1600, "hffE2", 700, "#ab7df8", 6);
      at(T + 2300, () => (on("hffCopilot"), on("hffP1"), sfx.key(0.8)));
      [0, 1, 2, 3].forEach(j => at(T + 2500 + j * 300, () => (on(`hffL1_${j}`), sfx.key(0.5))));
      at(T + 3200, () => on("hffL1_1", "gone"));
      flight(T + 3800, "hffE3", 450, "#4493f8", 7);
      at(T + 4250, () => (on("hffDev"), sfx.review()));
      at(T + 4800, () => (on("hffL1_4"), on("hffP1", "ok"), off("hffP0", "bad"), on("hffP0", "ok"), sfx.pop(8)));
      flight(T + 5100, "hffE4", 1600, "#3fb950", 7);
      return T + 7400;
    };
    const reset = c => {
      svg.querySelectorAll(".on, .hot, .ok, .bad, .gone, .hit, .dead").forEach(x => x.classList.remove("on", "hot", "ok", "bad", "gone", "hit", "dead"));
      CAND.forEach((_, i) => $(`hffC${i}`).setAttribute("transform", `translate(${CX},0)`));
      $("hffDay").textContent = `DAY ${c + 1}`;
      dot.style.opacity = 0;
      dead = [];
      len = script(c);
    };
    // measured shift ledger: one square per day from the first run (21 Jul 2026) to the last day with a run before the snapshot (4 Dec 2026)
    // FIND = [day, kind, CWE] for every "[vulnhunter] " issue: f = closed by a merged fix PR, r = fixed by a related merged PR, s = superseded
    // FAIL = days on which every run failed
    const D0 = Date.UTC(2026, 6, 21),
      DAYS = 137,
      FILL = 2600;
    const FIND = [
      [1, "s", 88],
      [4, "f", 88],
      [5, "s", 88],
      [6, "f", 214],
      [11, "f", 88],
      [14, "f", 918],
      [21, "f", 346],
      [41, "f", 74],
      [49, "f", 88],
      [77, "r", 94],
      [105, "f", 94],
      [117, "f", 88],
    ];
    const FAIL = [0, 16, 30, 31, 35, 43, 53, 57, 59, 60, 61, 62, 121];
    const counts = Array(DAYS).fill(0);
    FIND.forEach(([d]) => (counts[d] = 1));
    const act = aw.activity({ start: "2026-07-21", counts, cell: 13, gap: 3, colors: ["#262c36", "#4493f8", "#4493f8", "#4493f8", "#4493f8"], caption: "one square per day", unit: "reports" });
    act.el.classList.add("hff-ac");
    const cells = act.el.querySelectorAll(".ac-c");
    const fmt = d => new Date(D0 + d * 864e5).toLocaleDateString("en-GB", { day: "numeric", month: "short", timeZone: "UTC" });
    const FATE = { f: "fixed by a merged Copilot PR", r: "fixed by a related merged Copilot PR", s: "superseded by the next report" };
    cells.forEach((c, d) => c.appendChild(document.createElementNS("http://www.w3.org/2000/svg", "title")).append(`${fmt(d)} · ${FAIL.includes(d) ? "run failed" : "quiet: nothing survived"}`));
    FIND.forEach(([d, k, cwe]) => {
      cells[d].classList.add(k === "s" ? "sup" : "fix");
      if (cwe === 88) cells[d].classList.add("c88");
      cells[d].querySelector("title").textContent = `${fmt(d)} · CWE-${cwe} · ${FATE[k]}`;
    });
    FAIL.forEach(d => counts[d] || cells[d].classList.add("fail"));
    const dots = FIND.filter(f => f[2] === 88).map(([d]) => {
      const c = document.createElementNS("http://www.w3.org/2000/svg", "circle");
      c.setAttribute("class", "hff-88");
      c.setAttribute("cx", +cells[d].getAttribute("x") + 6.5);
      c.setAttribute("cy", +cells[d].getAttribute("y") + 6.5);
      c.setAttribute("r", 3);
      cells[d].parentNode.appendChild(c);
      return [d, c];
    });
    let ft = null;
    const fill = t => {
      if (ft == null) ft = t;
      const d = Math.min(DAYS - 1, Math.floor(((t - ft) / FILL) * DAYS) - 1);
      act.show(D0 + d * 864e5);
      dots.forEach(([k, c]) => c.classList.toggle("on", k <= d));
    };
    const lg = (cls, t) => h("span", {}, h("i", { class: cls }), t);
    const strip = h(
      "div",
      { class: "dhm hff-m" },
      h(
        "div",
        { class: "dhm-k" },
        kpi("10", "fixed by", ["merged PRs", h("br"), h("i", {}, "all by Copilot")], "g"),
        kpi("9.6 h", "median", "issue → merge"),
        kpi("6", "CWE-88", ["argument injection", h("br"), h("i", {}, "first week → latest")]),
        kpi("126/141", "runs", ["succeeded", h("br"), h("i", {}, "15 green in a row")])
      ),
      act.el,
      h("div", { class: "hff-lg" }, h("b", {}, "Most days nothing survives"), lg("fix", "fixed"), lg("sup", "superseded"), lg("c88", "CWE-88"), lg("fail", "run failed"), lg("q", "quiet"))
    );
    return withPrompt({
      group: "process",
      under: "improvers",
      notes:
        "What: A daily vulnerability hunt on gh-aw using the vulnhunt skill from capitalone/VulnHunter. A deterministic job picks the 20 riskiest files plus a rotating 20-file window. The agent hunts injection-class bugs, then tries to falsify each candidate: reachable, attacker-controlled, a real new capability? Survivors become at most one issue a day for Copilot to fix with a test; otherwise the run ends quietly. The files, candidates, verdicts and fix in the loop are illustrative: rejected leads stay in the sandbox, so how many the disproof step threw away is not observable.\nWhy: Quiet is the normal result. Measured, snapshot 5 December 2026: the grid has one square per day from 21 July to 4 December; 12 report issues in 141 runs, none since 15 November. Ten were fixed by merged Copilot pull requests, median 9.6 hours; two in the first week were superseded by the next day's report, not fixed. Six name CWE-88 argument injection first, from the first week to the latest: fixes close cases, and the class keeps returning. 126 of 141 runs succeeded, the last 15 in a row; dashed squares are days when every run failed.\nWhen: Use it to spread a security review across a codebase over time without a daily stream of unverified leads.",
      enter() {
        cyc = -1;
        ft = null;
      },
      tick(t) {
        fill(t);
        if (cyc < 0 || t - cs >= len) {
          cs = t;
          reset(++cyc);
        }
        const u = t - cs,
          kill = KILL[cyc % 2];
        cues.play(u);
        if (u >= HUNT) {
          const x = CX + (X1 - CX) * ease(Math.min(1, (u - HUNT) / WALK));
          CAND.forEach((_, i) => {
            const s = stopX(kill[i]),
              cx = Math.min(x, s);
            $(`hffC${i}`).setAttribute("transform", `translate(${cx},0)`);
            if (kill[i] < 3 && x >= s && !dead[i]) {
              dead[i] = 1;
              on(`hffC${i}`, "dead");
              on(`hffG${kill[i]}`, "hit");
              sfx.block(false);
            }
          });
        }
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Daily capitalone/VulnHunter hunt: most days nothing survives; Copilot fixes what does"), h("h2", {}, letters("Hunt · Falsify · "), letters("Fix", "l-grad"))),
        svg,
        strip,
        h("div", { class: "dhm-cap" }, "MEASURED · snapshot 5 Dec 2026 · runs 21 Jul–4 Dec 2026 (137 d) · loop illustrative")
      ),
    });
  },
});
