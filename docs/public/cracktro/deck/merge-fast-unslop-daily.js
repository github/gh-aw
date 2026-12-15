window.CracktroDeck.slide({
  id: "merge-fast-unslop-daily",
  scope: true,
  build: ({ aw, deckChildren, h, letters, resetIndex, sfx, slideEngines, svgElement, withPrompt }) => {
    // Merge fast, unslop daily: three slow pull requests polished through many nit rounds (each still merging slop) vs many fast pull requests, agentic reviewers and background improvers that eat the slop
    const AG = slideEngines[12];
    resetIndex();
    const ico = aw.icon;
    const CYC = 12800,
      A_N = 3,
      A_SPAN = 3800,
      A_AT = k => 200 + k * A_SPAN,
      A_X = k => 440 + k * 440,
      NITS = [
        "nit: rename this",
        "nit: typo",
        "nit: extract helper",
        "nit: blank line",
        "nit: reword comment",
        "nit: early return",
        "nit: sort imports",
        "nit: one more test",
        "nit: naming again",
        "nit: inline this",
        "nit: fix wording",
        "nit: lgtm, but…",
      ],
      ROUND = (A_SPAN - 400) / (NITS.length / A_N),
      B_N = 30,
      B_AT = i => 300 + i * 290,
      B_X = i => 50 + i * 48,
      SWEEPS = [3600, 7200, 10200],
      SWEEP_D = 1200,
      LA = 230,
      LB = 560;
    // measured on gh-aw (snapshot 14 Nov 2026): merged clean-up PRs per improver, all time, by title prefix
    const UNSLOP = [
      ["jsweep", 144],
      ["dead-code-remover", 117],
      ["code-simplifier", 89],
      ["tidy", 66],
      ["daily-file-diet", 7],
      ["duplicate-code-detector", 4],
    ];
    // measured: merged PRs per UTC day, 15 Oct to 13 Nov 2026, and how many of them came from the improvers above
    const DAY_ALL = [31, 77, 25, 31, 42, 41, 51, 49, 17, 36, 41, 24, 35, 12, 26, 32, 28, 38, 38, 69, 72, 37, 37, 64, 63, 60, 46, 63, 31, 47],
      DAY_UN = [1, 1, 2, 1, 1, 1, 1, 1, 1, 1, 2, 0, 1, 0, 3, 0, 1, 2, 1, 1, 1, 1, 0, 2, 2, 1, 1, 1, 1, 0];
    const panel = document.createElement("div");
    panel.className = "mfu-panel";
    panel.replaceChildren(
      ...deckChildren([
        h("div", { class: "mfu-k" }, "measured · merged PRs · 30 days"),
        h("div", { class: "mfu-win" }, "15 Oct – 13 Nov 2026 · snapshot 14 Nov 2026"),
        "\n      ",
        h("div", { class: "mfu-big" }, "1,263 ", h("small", {}, "PRs merged · 42/day")),
        "\n      ",
        h("div", { class: "mfu-row" }, "median ", h("b", {}, "166"), " lines · ", h("b", {}, "1h54m"), " to merge"),
        "\n      ",
        svgElement(
          "svg",
          { viewBox: "0 0 350 64" },
          ...deckChildren(
            DAY_ALL.map((v, i) => [
              svgElement("rect", { class: "mfu-bar", style: "--d:" + String(0.3 + i * 0.03) + "s", x: String(i * 11.7), y: String(50 - v * 0.6), width: "9", height: String(v * 0.6), rx: "2" }),
              DAY_UN[i] ? svgElement("circle", { class: "mfu-dot", style: "--d:" + String(1.3 + i * 0.03) + "s", cx: String(i * 11.7 + 4.5), cy: "58", r: String(2.5 + DAY_UN[i]) }) : "",
            ])
          )
        ),
        "\n      ",
        h("div", { class: "mfu-leg" }, h("i"), "unslop PRs merged on 25 of 30 days"),
      ])
    );
    // a couple of synthetic slop specks per fast commit
    const SPECKS = Array.from({ length: B_N }, (_, i) =>
      i % 3 === 1
        ? [[0, -24]]
        : [
            [-10, -22],
            [10, -26],
          ]
    );
    let g = [
      svgElement("line", { class: "us-main", x1: "0", y1: String(LA), x2: "1500", y2: String(LA) }),
      svgElement("text", { class: "us-mainl", x: "0", y: String(LA + 38) }, "main"),
      "\n      ",
      svgElement("line", { class: "us-main", x1: "0", y1: String(LB), x2: "1500", y2: String(LB) }),
      svgElement("text", { class: "us-mainl", x: "0", y: String(LB + 38) }, "main"),
      "\n      ",
      svgElement("line", { class: "us-div", x1: "0", y1: "300", x2: "1700", y2: "300" }),
      "\n      ",
      svgElement("text", { class: "us-lane", x: "0", y: "34" }, "Slow · polished · nit after nit"),
      "\n      ",
      svgElement("text", { class: "us-lane good", x: "0", y: "356" }, "Fast · good enough · unslopped in the background"),
      svgElement("text", { class: "us-diff", x: "1500", y: "356", "text-anchor": "end" }, "each ", svgElement("tspan", { class: "add" }, "+40"), " ", svgElement("tspan", { class: "del" }, "−8")),
      "\n      ",
      Array.from({ length: A_N }, (_, k) => [
        svgElement("circle", { class: "us-commit", id: "usA" + String(k), cx: String(A_X(k)), cy: String(LA), r: "26" }),
        svgElement("circle", { class: "us-slop", id: "usAS" + String(k), cx: String(A_X(k) + 26), cy: String(LA - 34), r: "11" }),
      ]),
      "\n      ",
      svgElement(
        "g",
        { id: "usCard" },
        svgElement("g", { class: "us-nit", id: "usNit" }, svgElement("rect", { x: "0", y: "-80", width: "290", height: "44", rx: "10" }), svgElement("text", { id: "usNitT", x: "16", y: "-50" })),
        "\n        ",
        svgElement(
          "g",
          { class: "us-card" },
          ...deckChildren(
            svgElement("rect", { class: "c", x: "0", y: "-20", width: "350", height: "104", rx: "14" }),
            ico("pr", 36, 32, 34, "#9198a1"),
            svgElement("text", { id: "usPrN", x: "68", y: "14" }, "PR #1"),
            svgElement("text", { class: "us-round", id: "usRound", x: "68", y: "42" }, "round 0"),
            svgElement("text", { class: "us-diff", x: "68", y: "70" }, svgElement("tspan", { class: "add" }, "+1,240"), " ", svgElement("tspan", { class: "del" }, "−380"), " · 46 files"),
            svgElement("circle", { cx: "334", cy: "-6", r: "8", fill: "#d29922" })
          )
        )
      ),
    ];
    for (let i = 0; i < B_N; i++) {
      const x = B_X(i);
      g = [
        g,
        svgElement(
          "g",
          { transform: "translate(" + String(x - 20) + "," + String(LB - 112) + ")" },
          svgElement("g", { class: "us-pr", id: "usP" + String(i) }, ...deckChildren(svgElement("rect", { x: "0", y: "0", width: "40", height: "40", rx: "8" }), ico("pr", 20, 20, 22, "#e6edf3"), aw.badge({ x: 38, y: 2, r: 9, dy: 0 })))
        ),
      ];
      g = [g, svgElement("circle", { class: "us-commit", id: "usC" + String(i), cx: String(x), cy: String(LB), r: "11" })];
      SPECKS[i].forEach(([dx, dy], j) => (g = [g, svgElement("circle", { class: "us-slop", id: "usS" + String(i) + "_" + String(j), cx: String(x + dx), cy: String(LB + dy), r: "5" })]));
    }
    g = [
      g,
      [
        svgElement("g", { class: "us-chomp", id: "usChomp" }, ...deckChildren(aw.badge({ x: 0, y: LB, r: 30, engine: AG }), svgElement("text", { x: "0", y: String(LB - 44) }, "daily improvers"))),
        "\n      ",
        svgElement("text", { class: "us-bots", x: "0", y: String(LB + 100) }, ...deckChildren(UNSLOP.map(([n, c]) => [n, " ", svgElement("tspan", { class: "n" }, c)]).flatMap((nodes, i) => (i ? [" · ", nodes] : [nodes])))),
        "\n      ",
        svgElement("text", { class: "us-meas", x: "0", y: String(LB + 132) }, "MEASURED · improver PRs, all time · 26 Sep 2025 – 12 Nov 2026 · 427 merged, +34,691 −44,700 · lanes illustrative"),
        "\n      ",
        svgElement("text", { class: "us-num", id: "usNA", x: "1620", y: String(LA - 50) }, "0%"),
        svgElement("text", { class: "us-cap", x: "1620", y: String(LA - 16) }, "of feature"),
        svgElement("text", { class: "us-cap", id: "usMA", x: "1620", y: String(LA + 16) }),
        svgElement("text", { class: "us-cap bad", id: "usCA", x: "1620", y: String(LA + 44) }),
        "\n      ",
        svgElement("text", { class: "us-num", id: "usNB", x: "1620", y: String(LB - 50) }, "0%"),
        svgElement("text", { class: "us-cap", x: "1620", y: String(LB - 16) }, "of feature"),
        svgElement("text", { class: "us-cap", id: "usMB", x: "1620", y: String(LB + 16) }),
        svgElement("text", { class: "us-cap ok", id: "usCB", x: "1620", y: String(LB + 44) }),
      ],
    ];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "us-svg");
    svg.setAttribute("viewBox", "0 0 1700 660");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id);
    const card = $("usCard"),
      nit = $("usNit"),
      nitT = $("usNitT"),
      round = $("usRound"),
      prN = $("usPrN"),
      chomp = $("usChomp");
    const ease = aw.ease;
    let t0 = 0,
      cyc = -1,
      fired = new Set();
    const once = (k, fn) => fired.has(k) || (fired.add(k), fn());
    return withPrompt({
      group: "process",
      notes:
        "What: Two illustrative, synthetic lanes. On top, big pull requests go through round after round of nits; only three merge and the feature is forty percent done. Below, small pull requests pass agentic review and merge quickly, so the feature ships in slices. The top-right panel is measured on gh-aw, 15 October to 13 November 2026: 1,263 merged pull requests, about 42 a day, median 166 lines and 1 hour 54 minutes to merge; improver pull requests merged on 25 of those 30 days. The bottom counts are all-time clean-up pull requests by title prefix, 26 September 2025 to 12 November 2026: 427 merged, +34,691 −44,700 lines. Both are a 14 November 2026 snapshot.\nWhy: You trade per-pull-request perfection for throughput, and background improvers clean up the slop that gets through.\nWhen: Use it when checks and reviewers are strong and reverting a small change is cheap.",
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
          fired = new Set();
        }
        // lane A: three big pull requests, each crawling through nit rounds before it merges, and each still merging some slop
        const k = Math.min(A_N - 1, Math.max(0, Math.floor((u - 200) / A_SPAN))),
          v = u - A_AT(k),
          per = NITS.length / A_N,
          r = Math.min(per, Math.floor(Math.max(0, v) / ROUND) + 1),
          f = (Math.max(0, v) % ROUND) / ROUND,
          review = v < A_SPAN - 400,
          x0 = k ? A_X(k - 1) + 30 : 20;
        let m = 0;
        for (let j = 0; j < A_N; j++) {
          const on = u >= A_AT(j) + A_SPAN - 200;
          $("usA" + j).classList.toggle("on", on);
          $("usAS" + j).classList.toggle("on", on);
          if (on) (m++, once("am" + j, () => sfx.notify(false)));
        }
        card.setAttribute("transform", `translate(${x0 + (A_X(k) - 200 - x0) * ease(Math.min(1, Math.max(0, v) / (A_SPAN - 400)))},${LA - 140})`);
        card.style.opacity = v < 0 || u >= A_AT(k) + A_SPAN - 200 ? 0 : 1;
        prN.textContent = `PR #${k + 1}`;
        round.textContent = `round ${r}`;
        nitT.textContent = NITS[k * per + r - 1];
        nit.style.opacity = !review || v < 0 ? 0 : f < 0.12 ? f / 0.12 : f > 0.85 ? (1 - f) / 0.15 : 1;
        if (review && v >= 0) once(`n${k}_${r}`, () => sfx.key(0.5));
        $("usNA").textContent = `${Math.round((m * 40) / A_N)}%`;
        $("usMA").textContent = `${m} PR${m === 1 ? "" : "s"} merged`;
        $("usCA").textContent = `${m} slop left`;
        // lane B: a fast pull request every beat, reviewed by agents and merged; sweeps eat what slipped through
        let n = 0,
          eaten = 0,
          cx = -1;
        for (const s of SWEEPS) {
          if (u < s) continue;
          const last = SPECKS.reduce((m, _, i) => (B_AT(i) + 500 <= s ? i : m), -1),
            end = B_X(last) + 40,
            p = Math.min(1, (u - s) / SWEEP_D);
          if (p < 1) cx = end * ease(p);
          once("s" + s, () => sfx.review());
        }
        for (let i = 0; i < B_N; i++) {
          const at = B_AT(i),
            x = B_X(i),
            on = u >= at + 500;
          $("usP" + i).classList.toggle("on", u >= at && u < at + 520);
          $("usC" + i).classList.toggle("on", on);
          if (on) (n++, once("b" + i, () => sfx.pop(i)));
          let clean = on;
          SPECKS[i].forEach((_, j) => {
            const sp = $(`usS${i}_${j}`),
              gone = SWEEPS.some(s => u >= s && at + 500 <= s && (u >= s + SWEEP_D || x <= cx));
            sp.classList.toggle("on", on);
            sp.classList.toggle("eaten", gone);
            if (gone) eaten++;
            else clean = false;
          });
          $("usC" + i).classList.toggle("clean", clean);
        }
        chomp.classList.toggle("on", cx >= 0);
        if (cx >= 0) chomp.setAttribute("transform", `translate(${cx},0)`);
        $("usNB").textContent = `${Math.round((n / B_N) * 100)}%`;
        $("usMB").textContent = `${n} PR${n === 1 ? "" : "s"} merged`;
        $("usCB").textContent = `${eaten} slop eaten`;
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Fast PRs · agentic reviewers · background improvers"), h("h2", {}, letters("Merge fast, "), letters("unslop daily", "l-grad"))),
        panel,
        svg
      ),
    });
  },
});
