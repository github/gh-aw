window.CracktroDeck.slide({
  id: "explore-reuse-lint",
  scope: true,
  build: ({ aw, deckChildren, h, letters, resetIndex, sfx, svgElement, withPrompt }) => {
    // Explore → Reuse → Lint: Sergo's daily run reads its strategy cache, spends half its effort reusing what found patterns before and half on untried corners, until the model's pattern space is exhausted; every pattern found becomes a linter
    resetIndex();
    const VW = 1800,
      VH = 600;
    const ico = aw.icon;
    // illustrative pattern space: [strategy family, targets where a pattern worth a linter hides (x), the linters those patterns yield]
    const ROWS = [
      ["symbols", "...xx..x..", ["largefunc", "excessivefuncparams", "seenmapbool"]],
      ["types", "xx......x.", ["errortypeassertion", "sortslice", "slicemakezerolength"]],
      ["call graph", "..xxx....x", ["ctxbackground", "nilctxpassed", "httpnoctx", "execcommandwithoutcontext"]],
      ["diagnostics", "xx....xx..", ["closeerrorunchecked", "ignoredlocalerror", "bufioscannererunchecked", "fprintferrorunchecked"]],
      ["refactor", ".....xxx..", ["deferinloop", "manualmutexunlock", "fileclosenotdeferred"]],
      ["AST shapes", ".xx...xx..", ["regexpcompileinfunction", "lenstringzero", "splitindexzero", "fmterrorfnoverbs"]],
    ];
    const NR = ROWS.length,
      NC = 10,
      ALL = NR * NC;
    // plan every day up front (seeded, so each loop is the same): [mode, row, col, hit, linter, score]
    const DAYS = (() => {
      let seed = 302;
      const rnd = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
      const seen = ROWS.map(() => Array(NC).fill(false)),
        hits = ROWS.map(() => []),
        tries = Array(NR).fill(0),
        out = [];
      const free = r => [...Array(NC).keys()].filter(c => !seen[r][c]);
      const take = (mode, r, c) => {
        seen[r][c] = true;
        tries[r]++;
        const hit = ROWS[r][1][c] === "x",
          lint = hit ? ROWS[r][2][hits[r].length] : "";
        if (hit) hits[r].push(c);
        return [mode, r, c, hit, lint, hit ? 7 + ((r + c) % 3) : 1 + ((r + c) % 3)];
      };
      for (;;) {
        const day = [],
          open = [...Array(NR).keys()].filter(r => free(r).length);
        if (!open.length) break;
        // reuse: a strategy that already found something, adapted to the untried target closest to one of its hits (best score breaks ties)
        const near = (r, c) => Math.min(...hits[r].map(h => Math.abs(h - c))),
          rate = r => hits[r].length / tries[r],
          best = open
            .filter(r => hits[r].length)
            .flatMap(r => free(r).map(c => [r, c]))
            .sort(([ra, ca], [rb, cb]) => near(ra, ca) - near(rb, cb) || rate(rb) - rate(ra) || ra - rb)[0];
        if (best) day.push(take("reuse", ...best));
        // explore: the least-tried strategy, at a random untried target
        while (day.length < 2) {
          const left = [...Array(NR).keys()].filter(r => free(r).length);
          if (!left.length) break;
          const r = left.sort((a, b) => tries[a] - tries[b] || rnd() - 0.5)[0],
            f = free(r);
          day.push(take("explore", r, f[Math.floor(rnd() * f.length)]));
        }
        out.push(day);
      }
      return out;
    })();
    const GX = 690,
      GY = 168,
      CW = 61,
      CH = 60,
      CS = 50,
      LOGY = 160,
      LOGH = 36,
      MAXLOG = 12,
      LINTY = 160,
      LINTH = 36,
      MAXLINT = 12;
    const cell = (r, c) => [GX + c * CW + CS / 2, GY + r * CH + CS / 2];
    let g = svgElement("defs", {}, "\n      ", svgElement("linearGradient", { id: "exrGrad" }, svgElement("stop", { offset: "0", "stop-color": "#1f6feb" }), svgElement("stop", { offset: "1", "stop-color": "#79c0ff" })));
    g = [g, svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(VW), height: "60" })];
    const EXR_BOX = [
      [50, 108],
      [680, 112],
      [1410, 108],
    ];
    [
      [0, 440, "CACHE"],
      [440, 1360, "PATTERN SPACE"],
      [1360, VW, "LINTERS"],
    ].forEach(([x0, x1, t]) => {
      g = [g, svgElement("text", { class: "fm-lane-t mra-lane on", x: String((x0 + x1) / 2), y: "40" }, t)];
      if (x0) g = [g, svgElement("line", { class: "fm-div", x1: String(x0), y1: "0", x2: String(x0), y2: String(VH) })];
    });
    g = [
      g,
      [
        svgElement("rect", { class: "exr-card", x: "16", y: "78", width: "408", height: String(VH - 88), rx: "16" }),
        svgElement("text", { class: "exr-card-t", x: "80", y: "116" }, "sergo-strategies.jsonl"),
        svgElement("g", { class: "exr-log", id: "exrLog" }),
      ],
    ];
    g = [
      g,
      [
        svgElement("rect", { class: "exr-card", x: "1376", y: "78", width: "408", height: String(VH - 88), rx: "16" }),
        svgElement("text", { class: "exr-card-t", x: "1440", y: "116" }, "pkg/linters"),
        svgElement("text", { class: "exr-n", id: "exrN", x: "1764", y: "117" }, "0"),
        svgElement("g", { class: "exr-lint-l", id: "exrLint" }),
      ],
    ];
    g = [g, svgElement("g", { id: "exrBeams" })];
    // each lane's node: a half-size output box beside its heading, with the real workflow lines behind it
    const laneBox = ([x, y], icon, { evidence }) =>
      svgElement("g", { transform: "translate(" + String(x) + " " + String(y) + ") scale(.5) translate(" + String(-x) + " " + String(-y) + ")" }, ...deckChildren(aw.box({ x, y, icon, cls: "on", evidence })));
    g = [
      g,
      laneBox(EXR_BOX[0], "file", {
        evidence: {
          kind: "markdown",
          title: "Real Sergo strategy log",
          file: ".github/workflows/sergo.md",
          first: 137,
          lines: [
            "8) Track success and update cache.",
            "- Compute success score (0-10) using findings quality, coverage, and task quality.",
            "- Append run summary to `sergo-strategies.jsonl`.",
            "- Update aggregate stats in `sergo-stats.json`.",
          ],
          mark: [138, 139],
          note: "Every run scores itself and appends its strategy to sergo-strategies.jsonl, the cache the next run reads.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/sergo.md?plain=1#L137-L140",
        },
      }),
    ];
    g = [
      g,
      laneBox(EXR_BOX[1], "repo", {
        evidence: {
          kind: "markdown",
          title: "Real Sergo analysis step",
          file: ".github/workflows/sergo.md",
          first: 121,
          lines: [
            "5) Execute analysis and collect evidence.",
            "- Use Serena tools systematically and cross-validate findings.",
            "- Gather repository context: Go file count, package structure, dependency snapshot, largest files.",
            "- For each finding capture: issue type, location, evidence, impact, and recommendation.",
          ],
          mark: [122, 124],
          note: "Sergo searches the repository's Go code with Serena tools and records each finding with its location and evidence.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/sergo.md?plain=1#L121-L124",
        },
      }),
    ];
    g = [
      g,
      laneBox(EXR_BOX[2], "pr", {
        evidence: {
          kind: "yaml",
          title: "Real Sergo fix PRs",
          file: ".github/workflows/sergo.md",
          first: 28,
          lines: ["safe-outputs:", "  create-pull-request:", "    exclude-lock-yml: true", "    expires: 7d", "    labels:", "    - sergo", "    - cookie", "    max: 3"],
          mark: [29, 33],
          note: "Findings land as up to three sergo-labelled pull requests a day, through the create-pull-request safe output.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/sergo.md?plain=1#L28-L35",
        },
      }),
    ];
    g = [
      g,
      aw.agent({
        id: "nSergo",
        x: 500,
        y: 112,
        w: 150,
        label: "Sergo",
        cls: "on",
        evidence: {
          kind: "markdown",
          title: "Real strategy split",
          file: ".github/workflows/sergo.md",
          first: 111,
          lines: [
            "3) Select strategy using a strict 50/50 split.",
            "- 50% cached reuse: prefer proven strategies with high success and stale recency.",
            "- 50% new exploration: use underused Serena tools, novel combinations, or new target areas.",
            "- Document strategy name, tools, targets, success criteria, and rationale.",
          ],
          mark: [111, 112, 113],
          note: "Sergo splits each run evenly between reusing proven cached strategies and exploring new ones.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/sergo.md?plain=1#L111-L114",
        },
      }),
    ];
    g = [
      g,
      svgElement(
        "text",
        { class: "exr-leg", x: "714", y: "120" },
        svgElement("tspan", { fill: "#c297ff" }, "◆ reuse 50%"),
        svgElement("tspan", { dx: "28", fill: "#3fb950" }, "◆ explore 50%"),
        svgElement("tspan", { dx: "28", fill: "#79c0ff" }, "◆ pattern")
      ),
    ];
    g = [g, svgElement("text", { class: "exr-day", id: "exrDay", x: String(GX + NC * CW - 11), y: "122" })];
    ROWS.forEach(([lab], r) => {
      g = [g, svgElement("text", { class: "exr-rl", id: "exrRl" + String(r), x: String(GX - 16), y: String(GY + r * CH + CS / 2 + 7) }, lab)];
      for (let c = 0; c < NC; c++) g = [g, svgElement("rect", { class: "exr-cell", id: "exrC" + String(r) + "_" + String(c), x: String(GX + c * CW), y: String(GY + r * CH), width: String(CS), height: String(CS), rx: "10" })];
    });
    const BW = NC * CW - 11;
    g = [
      g,
      [
        svgElement("rect", { class: "exr-bar", x: String(GX), y: String(GY + NR * CH + 14), width: String(BW), height: "10", rx: "5" }),
        svgElement("rect", { class: "exr-fill", id: "exrFill", x: String(GX), y: String(GY + NR * CH + 14), width: "0", height: "10", rx: "5" }),
      ],
    ];
    g = [
      g,
      [
        svgElement("text", { class: "exr-cov", id: "exrCov", x: String(GX), y: String(GY + NR * CH + 54) }),
        svgElement("text", { class: "exr-done", id: "exrDone", x: String(GX + BW), y: String(GY + NR * CH + 54) }, "exhaustive ✓ every target tried"),
      ],
    ];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg exr-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.setAttribute("role", "img");
    svg.setAttribute(
      "aria-label",
      "Explore, reuse, lint: each day Sergo reads its strategy cache, reuses its best strategy on a nearby target and explores an untried one, logs the result, and turns every pattern it finds into a linter until the whole pattern space has been tried"
    );
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    // measured: findings per run by month from sergo-stats.json in the memory/sergo branch (no runs were cached in August)
    const FPR = [
        ["May", 8.3],
        ["Jun", 5.9],
        ["Jul", 5.8],
        ["Aug", 0],
        ["Sep", 4.5],
        ["Oct", 3.3],
        ["Nov", 3.7],
      ],
      // measured: Sergo's own merged PRs, day offsets from 28 Oct 2026; v = from the cached paren_unwrap_gap strategy, x = closed unmerged
      PRS = [
        [0, "x"],
        [2, "o"],
        [3, "v"],
        [4, "v"],
        [5, "v"],
        [6, "v"],
        [6, "v"],
        [7, "v"],
        [8, "v"],
        [9, "v"],
        [9, "o"],
        [10, "v"],
        [11, "v"],
        [12, "v"],
        [14, "v"],
        [15, "v"],
        [16, "o"],
        [17, "o"],
      ],
      // measured: real strategy-cache entries, shortened
      CACHE = [
        ["11-05", "paren_unwrap_gap", "paren ancestor gap"],
        ["11-08", "paren_unwrap_gap", "labeled loops skipped"],
        ["11-13", "builtin name match", "Universe guard gap"],
      ],
      STATS = [
        ["128", "runs · 667 findings", "6 May – 14 Nov"],
        ["287", "issues filed", "16 Apr – 29 Oct"],
        ["164", "fix PRs merged", "16 Apr – 30 Oct"],
        ["17", "own PRs merged", "28 Oct – 14 Nov"],
      ];
    let m = svgElement("text", { class: "exm-t", x: "0", y: "16" }, "FINDINGS PER RUN · 6 MAY – 14 NOV");
    FPR.forEach(([mo, v], i) => {
      const x = 8 + i * 58,
        bh = v * 12;
      if (v)
        m = [
          m,
          [
            svgElement("rect", { class: "exm-b", style: "animation-delay:" + String(0.2 + i * 0.08) + "s", x: String(x), y: String(150 - bh), width: "40", height: String(bh), rx: "4" }),
            svgElement("text", { class: "exm-bv", x: String(x + 20), y: String(143 - bh) }, v),
          ],
        ];
      else m = [m, svgElement("text", { class: "exm-bv", x: String(x + 20), y: "143", fill: "#6e7681" }, "·")];
      m = [m, svgElement("text", { class: "exm-bm", x: String(x + 20), y: "174" }, mo)];
    });
    m = [m, [svgElement("text", { class: "exm-t", x: "470", y: "16" }, "ONE CACHED VEIN · ", svgElement("tspan", { class: "v" }, "paren_unwrap_gap")), svgElement("line", { class: "exm-ax", x1: "476", y1: "84", x2: "996", y2: "84" })]];
    const seen = {};
    PRS.forEach(([d, k], i) => {
      const n = (seen[d] = (seen[d] || 0) + 1);
      m = [m, svgElement("circle", { class: "exm-d " + String(k === "v" ? "" : k), style: "animation-delay:" + String(0.3 + i * 0.06) + "s", cx: String(480 + d * 30), cy: String(84 - n * 20 + 4), r: "8" })];
    });
    m = [
      m,
      [
        svgElement("text", { class: "exm-k", x: "476", y: "106" }, "28 Oct"),
        svgElement("text", { class: "exm-k", x: "996", y: "106", "text-anchor": "end" }, "14 Nov"),
        svgElement("text", { class: "exm-k", x: "736", y: "106", "text-anchor": "middle" }, svgElement("tspan", { fill: "#3fb950" }, "● 13 merged from the vein"), "  ● 4 other  ○ closed"),
      ],
    ];
    CACHE.forEach(([d, c, n], i) => {
      m = [m, svgElement("text", { class: "exm-l", x: "476", y: String(134 + i * 21) }, d, " ", svgElement("tspan", { class: "c" }, "cached: ", c), " + ", svgElement("tspan", { class: "n" }, "new: ", n))];
    });
    STATS.forEach(([n, k, w], i) => {
      const x = 1040 + (i % 2) * 200,
        y = 40 + Math.floor(i / 2) * 84;
      m = [
        m,
        [
          svgElement("text", { class: "exm-n", x: String(x), y: String(y) }, n),
          svgElement("text", { class: "exm-k", x: String(x), y: String(y + 20) }, k),
          svgElement("text", { class: "exm-k", x: String(x), y: String(y + 38), fill: "#6e7681" }, w),
        ],
      ];
    });
    m = [m, svgElement("text", { class: "exm-cap", x: "0", y: "204" }, "MEASURED · Sergo repo memory + gh-aw issues/PRs labelled sergo · 16 Apr – 14 Nov 2026 (213 days), snapshot 14 Nov 2026 · grid is illustrative")];
    const meas = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    meas.setAttribute("class", "exm-svg");
    meas.setAttribute("viewBox", "0 0 1400 210");
    meas.setAttribute("role", "img");
    meas.setAttribute(
      "aria-label",
      "Measured: Sergo's findings per run fell from 8.3 in May to 3.3 in October 2026; one cached strategy, paren_unwrap_gap, was reused for 13 merged pull requests between 31 October and 12 November; 128 runs, 667 findings, 287 issues, 164 merged fix pull requests"
    );
    meas.replaceChildren(...deckChildren(m));
    const $ = id => svg.querySelector("#" + id),
      NS = "http://www.w3.org/2000/svg";
    const mk = (cls, html) => {
      const el = document.createElementNS(NS, "g");
      el.setAttribute("class", cls);
      el.replaceChildren(...deckChildren(html));
      return el;
    };
    const beam = (d, col) => {
      const b = document.createElementNS(NS, "path");
      b.setAttribute("class", "mra-beam");
      b.setAttribute("stroke", col);
      b.setAttribute("d", d);
      $("exrBeams").appendChild(b);
      setTimeout(() => b.remove(), 1400);
    };
    let log = [],
      lints = [],
      tried = 0,
      found = 0;
    const flow = (rows, y0, step, newestFirst) =>
      rows.forEach((r, k) => {
        r.style.transform = `translateY(${y0 + (newestFirst ? rows.length - 1 - k : k) * step}px)`;
      });
    const coverage = () => {
      $("exrFill").setAttribute("width", (BW * tried) / ALL);
      $("exrCov").textContent = `tried ${tried}/${ALL} · patterns ${found}`;
      $("exrN").textContent = found;
    };
    // three beats per day: read the cache, aim both halves, reveal and record
    const beat = (d, s) => {
      const day = DAYS[d];
      if (s === 0) {
        svg.querySelectorAll(".exr-rl.on").forEach(x => x.classList.remove("on"));
        $("exrDay").textContent = "day " + String(d + 1).padStart(2, "0");
        const y = log.length ? LOGY + (log.length - 1) * LOGH - 6 : 140;
        beam(`M424 ${y} C460 ${y}, 440 112, 466 112`, "#ab7df8");
        $("nSergo").classList.remove("blink");
        void $("nSergo").getBBox();
        $("nSergo").classList.add("blink");
        return;
      }
      if (s === 1) {
        day.forEach(([mode, r, c], i) => {
          const [x, y] = cell(r, c);
          $(`exrC${r}_${c}`).classList.add(mode === "reuse" ? "r" : "e");
          $("exrRl" + r).classList.add("on");
          beam(`M${520 + i * 20} 146 C${540 + i * 20} ${y - 40}, ${x - 80} ${y}, ${x - CS / 2 - 4} ${y}`, mode === "reuse" ? "#ab7df8" : "#3fb950");
        });
        sfx.pop(d);
        return;
      }
      day.forEach(([mode, r, c, hit, lint, score]) => {
        const el = $(`exrC${r}_${c}`);
        el.classList.remove("r", "e");
        el.classList.add(hit ? "hit" : "miss");
        tried++;
        const row = mk("mra-row new", [
          svgElement("text", { x: "36", y: "0" }, "d", String(d + 1).padStart(2, "0")),
          svgElement("text", { class: String(mode === "reuse" ? "m-r" : "m-e"), x: "94", y: "0" }, mode),
          svgElement("text", { class: "s", x: "194", y: "0" }, ROWS[r][0]),
          svgElement("text", { class: String(hit ? "hit" : ""), x: "404", y: "0", "text-anchor": "end" }, "★", score),
        ]);
        $("exrLog").appendChild(row);
        log.push(row);
        if (log.length > MAXLOG) log.shift().remove();
        if (!hit) return;
        found++;
        const [x, y] = cell(r, c);
        beam(`M${x} ${y} C${x + 220} ${y}, 1300 ${LINTY - 6}, 1384 ${LINTY - 6}`, "#79c0ff");
        lints.forEach(l => l.classList.remove("hot"));
        const li = mk("mra-row new exr-lint hot", svgElement("text", { x: "1400", y: "0" }, "+ ", lint));
        $("exrLint").appendChild(li);
        lints.push(li);
        if (lints.length > MAXLINT) lints.shift().remove();
        sfx.notify(false);
      });
      flow(log, LOGY, LOGH, false);
      flow(lints, LINTY, LINTH, true);
      coverage();
      if (d === DAYS.length - 1) $("exrDone").classList.add("on");
    };
    const DAY = 1500,
      BEATS = [0, 300, 800],
      START = 700,
      HOLD = 4000,
      END = START + DAYS.length * DAY,
      CYC = END + HOLD;
    let t0 = 0,
      cyc = -1,
      done = 0;
    const reset = () => {
      svg.querySelectorAll(".r, .e, .hit, .miss, .on:not(.fm-task):not(.fm-out):not(.mra-lane)").forEach(x => x.classList.remove("r", "e", "hit", "miss", "on"));
      $("exrLog").replaceChildren();
      $("exrLint").replaceChildren();
      $("exrBeams").replaceChildren();
      $("exrDay").textContent = "";
      log = [];
      lints = [];
      tried = found = done = 0;
      coverage();
    };
    return withPrompt({
      group: "process",
      under: "dreaming",
      notes:
        "What: The animation and pattern grid are illustrative and synthetic, showing the idea behind early Sergo, gh-aw's daily Go analysis agent. Each run reads a strategy cache, a JSONL log of past strategies and scores, then spends half its effort reusing what worked and half exploring something untried. Repeated findings become deterministic linters. The bottom strip is measured from Sergo's repo memory and labelled sergo issues and pull requests, 16 April to 14 November 2026: 128 cached runs, 667 findings, falling from 8.3 per run in May to 3.3 in October, with no runs cached in August; 287 issues, 164 merged fix pull requests, and 17 merged pull requests Sergo opened itself, 13 from one cached strategy. Cache lines are real but shortened.\nWhy: Memory turns independent coin tosses into a systematic search that doesn't repeat itself.\nWhen: Use it for open-ended analysis that should cover new ground each run.",
      enter() {
        t0 = 0;
        cyc = -1;
        reset();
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
        if (u < START) return;
        const v = Math.min(u, END - 1) - START,
          d = Math.floor(v / DAY),
          target = d * 3 + BEATS.filter(b => v % DAY >= b).length;
        while (done < target) {
          beat(Math.floor(done / 3), done % 3);
          done++;
        }
      },
      el: h(
        "section",
        { class: "slide exr" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Exhaust the model's patterns · cache what worked, reuse it, explore the rest"), h("h2", {}, letters("Explore · Reuse · "), letters("Lint", "l-grad"))),
        svg,
        meas
      ),
    });
  },
});
