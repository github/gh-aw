window.CracktroDeck.slide({
  id: "experiments-graders-and-evals",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // A/B test the agent. Guardrails can veto the winner.: an illustrative A/B test; runs split between two prompt variants, a grader scores every run, the concise prompt wins the primary metric, and a tool-failure guardrail rejects it
    resetIndex();
    // illustrative, synthetic runs per variant: LLM requests (grader:execution-step-count), failed tool calls (grader:tool-failure-count), eval:explained answers
    const VAR = [
      {
        v: "A",
        name: "detailed",
        role: "control",
        c: "var(--a)",
        req: [27, 29, 30, 31, 31, 32, 33, 33, 34, 34, 35, 35, 36, 36, 37, 38, 39, 40, 42, 45],
        fail: [3, 2, 2, 1, 3, 2, 1, 2, 4, 2, 1, 3, 2, 2, 1, 3, 2, 1, 2, 1],
        yes: 19,
        first: [0, 1, 2],
      },
      {
        v: "B",
        name: "concise",
        role: "candidate",
        c: "var(--b)",
        req: [14, 15, 17, 18, 19, 19, 20, 20, 21, 21, 22, 22, 23, 23, 24, 25, 26, 28, 30, 33],
        fail: [11, 10, 9, 9, 8, 8, 7, 7, 7, 6, 6, 5, 5, 4, 4, 4, 3, 3, 2, 2],
        yes: 18,
        first: [19, 18, 17],
      },
    ];
    const N = 20,
      FAIL = 5,
      EXPL = 0.9,
      LO = 10,
      PX = 17,
      X0 = 360,
      DOT = 32,
      BASE = [212, 392],
      LAST = 3;
    const CODE = [
      [["graders", "k"], [":"]],
      [["  "], ["execution-step-count", "k"], [": {}"]],
      [["  "], ["tool-failure-count", "k"], [": {}"]],
      [["evals", "k"], [":"]],
      [["  - "], ["id", "k"], [": "], ["explained", "s"]],
      [["    "], ["question", "k"], [": Does the PR explain the fix?"]],
      [["experiments", "k"], [":"]],
      [["  "], ["prompt_style", "k"], [":"]],
      [["    "], ["variants", "k"], [": [detailed, concise]"]],
      [["    "], ["metric", "k"], [": "], ["grader:execution-step-count", "s"]],
      [["    "], ["guardrail_metrics", "k"], [":"]],
      [["      - "], ["name", "k"], [": "], ["eval:explained", "s"]],
      [["        "], ["threshold", "k"], [": "], ['">=0.90"', "s"]],
      [["      - "], ["name", "k"], [": "], ["grader:tool-failure-count", "s"]],
      [["        "], ["threshold", "k"], [": "], ['"<=5"', "s"]],
      [["    "], ["min_samples", "k"], [": "], ["20", "n"]],
      [["    "], ["analysis_type", "k"], [": mann_whitney"]],
      [["---"]],
      [["Write a "], ["${{ experiments.prompt_style }}", "s"], [" fix."]],
    ];
    // frontmatter lines each step acts on: assign, collect, compare, guard
    const LIT = [
      [6, 7, 8, 17, 18],
      [0, 1, 9, 15],
      [9, 16],
      [2, 3, 4, 5, 10, 11, 12, 13, 14],
    ];
    const lines = CODE.map(parts =>
      h(
        "span",
        {},
        parts.map(([s, k]) => (k ? h("span", { class: `xp-${k}` }, s) : s))
      )
    );
    const code = h("div", { class: "xp-code" }, h("div", { class: "xp-file" }, "fix-bot.md"), h("pre", {}, lines));

    const mean = a => a.reduce((s, x) => s + x, 0) / a.length;
    const { position: xOf } = window.CracktroPlot.linear([LO, LO + 1], [X0, X0 + PX]);
    // two-sided Mann–Whitney U with tie correction (normal approximation), as the analyzer computes it
    const erf = x => {
      const s = Math.sign(x),
        a = Math.abs(x),
        k = 1 / (1 + 0.3275911 * a);
      return s * (1 - ((((1.061405429 * k - 1.453152027) * k + 1.421413741) * k - 0.284496736) * k + 0.254829592) * k * Math.exp(-a * a));
    };
    const mannWhitney = (c, v) => {
      const r = [...c.map(x => [x, 0]), ...v.map(x => [x, 1])].sort((p, q) => p[0] - q[0]);
      let sum = 0,
        tie = 0;
      for (let s = 0; s < r.length;) {
        let e = s + 1;
        while (e < r.length && r[e][0] === r[s][0]) e++;
        for (let i = s; i < e; i++) if (r[i][1]) sum += (s + 1 + e) / 2;
        tie += (e - s) ** 3 - (e - s);
        s = e;
      }
      const n1 = c.length,
        n2 = v.length,
        n = n1 + n2,
        z = (sum - (n2 * (n2 + 1)) / 2 - (n1 * n2) / 2) / Math.sqrt(((n1 * n2) / 12) * (n + 1 - tie / (n * (n - 1))));
      return 1 - erf(Math.abs(z) / Math.SQRT2);
    };
    const M = VAR.map(d => mean(d.req)),
      F = VAR.map(d => mean(d.fail)),
      E = VAR.map(d => d.yes / N),
      P = mannWhitney(VAR[0].req, VAR[1].req),
      REL = (M[1] - M[0]) / M[0];

    // arrival order: least-used assignment alternates the variants; each variant's own order is a fixed shuffle
    const order = d => [...d.first, ...Array.from({ length: N }, (_, i) => (i * 7) % N).filter(i => !d.first.includes(i))];
    const runs = [];
    const stack = [{}, {}];
    const ord = VAR.map(order);
    for (let i = 0; i < N; i++)
      VAR.forEach((d, v) => {
        const k = ord[v][i],
          val = d.req[k],
          bin = Math.floor(val / 2),
          s = (stack[v][bin] = (stack[v][bin] || 0) + 1) - 1,
          x = xOf(bin * 2 + 1),
          bad = d.fail[k] > FAIL;
        const el = h("i", { class: `xp-dot${bad ? " bad" : ""}`, "--c": d.c, style: { left: `${x - 15}px`, top: `${BASE[v] - (s + 1) * DOT + 2}px` } });
        runs.push({ el, v, val });
      });

    // the A/B split: every run leaves one source and is routed down variant A's or B's branch
    const SRC = [134, 239],
      END = [
        [398, 197],
        [398, 377],
      ];
    const branch = v => `M${SRC[0]} ${SRC[1]} C ${SRC[0] + 110} ${SRC[1]}, ${END[v][0] - 150} ${END[v][1]}, ${END[v][0]} ${END[v][1]}`;
    const split = h("div", { class: "xp-split" });
    split.replaceChildren(
      ...deckChildren(
        svgElement(
          "svg",
          { width: "420", height: "420", viewBox: "0 0 420 420" },
          ...deckChildren(
            VAR.map((d, v) => [
              svgElement("path", { d: String(branch(v)), stroke: String(d.c) }),
              svgElement("path", { class: "xp-ah", d: "M" + String(END[v][0]) + " " + String(END[v][1] - 7) + " l12 7 -12 7z", style: "fill: " + String(d.c) }),
            ])
          )
        )
      )
    );
    const srcN = h("b");
    const src = h("div", { class: "xp-src" }, srcN, " runs");
    const toks = VAR.map((d, v) => {
      const t = h("i", { class: "xp-tok", "--c": d.c });
      t.style.offsetPath = `path("${branch(v)}")`;
      return t;
    });
    const share = VAR.map((d, v) => h("span", { class: "xp-share", "--c": d.c, style: { top: `${v ? 336 : 168}px` } }, "50%"));
    const pill = h("span", { class: "xp-pill" });
    const mu = VAR.map((d, v) => {
      const val = h("em");
      return { el: h("div", { class: "xp-mu", "--c": d.c, style: { top: `${BASE[v] - 136}px` } }), val };
    });
    const rowLab = VAR.map((d, v) => h("div", { class: "xp-lab", "data-v": d.v, "--c": d.c, style: { top: `${BASE[v] - 128}px` } }, h("b", {}, d.name), h("small", {}, d.role), h("small", { class: "xp-mean" }, "mean ", mu[v].val)));
    const ticks = [10, 20, 30, 40, 50].map(v => h("span", { style: { left: `${xOf(v)}px` } }, String(v)));
    const dArrow = h("div", { class: "xp-d", style: { left: `${xOf(M[1])}px`, width: `${xOf(M[0]) - xOf(M[1])}px` } });
    const dLab = h("div", { class: "xp-dl", style: { left: `${xOf(M[0]) + 8}px` } }, h("b", {}, `${Math.round(REL * 100)}%`.replace("-", "−"), " requests"), h("br"), `Mann–Whitney p ${P < 0.001 ? "< 0.001" : `= ${P.toFixed(3)}`}`);
    const chart = h(
      "div",
      { class: "xp-ch" },
      h("div", { class: "xp-an-h" }, h("span", {}, "gh aw experiments analyze fix-bot"), pill),
      split,
      src,
      share,
      toks,
      rowLab,
      mu.map(m => m.el),
      runs.map(r => r.el),
      dArrow,
      dLab,
      h("div", { class: "xp-ax" }, ticks),
      h("div", { class: "xp-axl" }, "LLM requests per run · ", h("b", {}, "grader:execution-step-count"), " · fewer is better")
    );

    const ok = pass => h("em", { class: pass ? "ok" : "ko" }, pass ? "✓" : "✗");
    const GR = [
      ["eval:explained", "≥ 0.90 YES", E.map(e => [e.toFixed(2), e >= EXPL])],
      ["grader:tool-failure-count", "≤ 5 per run, mean", F.map(f => [f.toFixed(1), f <= FAIL])],
    ];
    const verdict = h("div", { class: "xp-dec" }, h("span", { class: "xp-pro" }, "B WINS"), h("b", {}), h("small", {}));
    const guard = h(
      "div",
      { class: "xp-gr" },
      h("div", { class: "xp-gh" }, h("span", {}, "mandatory guardrails"), ...VAR.map(d => h("span", { "data-v": d.v, "--c": d.c }, d.name))),
      GR.map(([name, rule, vals]) => h("div", { class: "xp-gl" }, h("span", {}, h("b", {}, name), h("small", {}, rule)), ...vals.map(([t, pass]) => h("span", { class: `xp-gv${pass ? "" : " fail"}` }, t, ok(pass))))),
      verdict
    );
    const key = h(
      "div",
      { class: "xp-key" },
      h("span", {}, h("i", { class: "xp-dot", "--c": "#d1d7e0" }), "one run, scored by a grader"),
      h("span", {}, h("i", { class: "xp-kmu" }), "variant mean, live as runs land"),
      h("span", { class: "xp-kbad" }, h("i", { class: "xp-dot bad", "--c": "var(--b)" }), "run with more than 5 failed tool calls"),
      h("span", { class: "xp-ill" }, "ILLUSTRATIVE · synthetic runs")
    );
    const sec = h(
      "section",
      { class: "slide xp" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "How do we know a change made it better?"), h("h2", {}, letters("A/B test the agent. "), letters("Guardrails can veto the winner.", "l-grad"))),
      code,
      chart,
      guard,
      key
    );

    let st = 0,
      landed = 0,
      t0 = 0;
    const counts = () => [0, 1].map(v => runs.slice(0, landed).filter(r => r.v === v).length);
    const paint = () => {
      const n = counts();
      const ready = Math.min(...n) >= N;
      pill.textContent = ready ? `READY ${N}/${N}` : `COLLECTING ${Math.min(...n)}/${N}`;
      srcN.textContent = String(landed);
      pill.classList.toggle("ready", ready);
      mu.forEach((m, v) => {
        const got = runs.slice(0, landed).filter(r => r.v === v);
        m.el.classList.toggle("on", got.length > 0);
        m.val.textContent = "–";
        if (!got.length) return;
        const a = mean(got.map(r => r.val));
        m.el.style.left = `${xOf(a)}px`;
        m.val.textContent = a.toFixed(1);
      });
      const [, b, sm] = verdict.children;
      if (st >= LAST) ((b.textContent = "REJECT"), (sm.textContent = "guardrail_failed"));
      else if (st === 2) ((b.textContent = ""), (sm.textContent = "PROMOTE, on the metric alone"));
      else if (ready) ((b.textContent = "?"), (sm.textContent = "ready to decide"));
      else ((b.textContent = "EXTEND"), (sm.textContent = "insufficient_samples"));
    };
    const land = (i, quiet) => {
      runs[i].el.classList.add("in");
      if (quiet) return;
      toks[runs[i].v].animate(
        [
          { offsetDistance: "0%", opacity: 1 },
          { offsetDistance: "100%", opacity: 1 },
        ],
        { duration: 260, easing: "ease-in" }
      );
      if (i % 2 === 0 && i < 12) sfx.pop(runs[i].v ? 5 : 1);
    };
    const show = (k, instant) => {
      st = k;
      sec.dataset.step = String(k);
      sec.classList.toggle("inst", !!instant);
      lines.forEach((l, i) => l.classList.toggle("on", LIT[k].includes(i)));
      runs.forEach(r => r.el.classList.remove("in"));
      landed = k === 0 || (k === 1 && !instant) ? 0 : runs.length;
      for (let i = 0; i < landed; i++) land(i, true);
      t0 = 0;
      paint();
    };

    return {
      id: "experiments-graders-and-evals",
      group: "engineering",
      evidence: {
        kind: "issue",
        title: "A real experiment scored by a grader",
        file: "Issue #53332 · [go-fan] Go Module Review: stretchr/testify",
        outcome: "Fixed by Copilot · PR #53425 merged",
        first: 16,
        lines: [
          "- `assert.IsIncreasing`/`IsDecreasing` etc. can return `false` without failing (useful for compound checks)",
          "- `assert.PanicsWithError` now reports the actual error message on failure",
          "- `assert.NotSubset` failure messages use `%#v` instead of `%q`",
          "- Long objects are now truncated in failure messages (avoids huge diffs flooding CI logs)",
          "- `suite`: fixed a panic when `SetupTest` calls `t.Skip()` with stats handling enabled",
          "- `mock.Mock.Return` (old API) confirmed removed — not relevant, this repo doesn't use `mock`",
          "",
          "None of these new APIs (`IsIncreasing`, `IsNotType`, `PanicsWithError`) are currently used in gh-aw.",
        ],
        mark: [16],
        note: "Go Fan opened this issue; Copilot fixed it in a merged pull request (#53425).",
        href: "https://github.com/github/gh-aw/issues/53332",
        source: {
          kind: "yaml",
          file: ".github/workflows/go-fan.md",
          first: 52,
          lines: [
            '    metric: "grader:execution-step-count"',
            "    guardrail_metrics:",
            '      - name: "eval:module_review_completeness"',
            '        threshold: ">=0.90"',
            '      - name: "grader:tool-failure-count"',
            '        threshold: "<=5"',
            "    min_samples: 20",
          ],
          mark: [52, 54],
          note: "go-fan's prompt_tightening_v1 experiment compares its variants on a grader metric, with an eval and a grader as guardrails.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/go-fan.md?plain=1#L52-L58",
        },
      },
      key: "experiments",
      experimental: "experiments · graders",
      notes:
        "What: Experimental, an illustrative, synthetic A/B test that mirrors go-fan's real experiment configuration: version A, a detailed prompt, against version B, a concise one, twenty runs each. Activation splits the traffic by assigning each run the least-used variant; the deterministic grader execution-step-count counts its LLM requests without calling a model, so each dot is one run. gh aw experiments analyze waits for min_samples, then a Mann–Whitney test calls B the winner: about a third cheaper. Mandatory guardrails then get a vote: the eval still finds 90% of pull requests explained, but concise averages six failed tool calls against a limit of five, and its cheapest runs are the ones whose tools failed. A failed mandatory guardrail overrides the primary win: REJECT, guardrail_failed.\nWhy: A change can win the metric you watch by breaking one you did not; guardrails turn that into a recorded rejection instead of a regression. The analyzer only recommends: promotion stays a reviewed change.\nWhen: Use it before rolling out a prompt or model change to a busy workflow; pick the primary metric for the goal and guard what must not get worse.",
      enter(dir) {
        show(dir < 0 ? LAST : 0, dir < 0 || CracktroDeck.reducedMotion());
      },
      steps: () => [st, LAST],
      onNext() {
        if (st >= LAST) return false;
        // finish an unfinished collection first, so a press never skips the runs
        if (st === 1 && landed < runs.length) {
          show(1, true);
          return true;
        }
        show(st + 1, CracktroDeck.reducedMotion());
        if (st === 2) sfx.compile();
        if (st === LAST) sfx.review();
        return true;
      },
      onPrev() {
        if (st <= 0) return false;
        show(st - 1, true);
        return true;
      },
      still() {
        show(LAST, true);
      },
      tick(t) {
        if (st !== 1 || landed >= runs.length) return;
        if (!t0) t0 = t;
        // runs land slowly enough to follow the first few, then speed up
        const e = t - t0;
        const due = e < 1800 ? Math.floor(e / 300) : 6 + Math.floor((e - 1800) / 90);
        let moved = false;
        while (landed < Math.min(runs.length, due + 1)) (land(landed, false), landed++, (moved = true));
        if (moved) {
          paint();
          if (landed === runs.length) sfx.touch();
        }
      },
      el: sec,
    };
  },
});
