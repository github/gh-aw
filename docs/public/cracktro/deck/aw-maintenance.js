window.CracktroDeck.slide({
  id: "aw-maintenance",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // AW maintenance: in an illustrative gh cao fleet, 23 of 40 repos need care; four maintenance loops (version update, integrity drift, failure clustering, token optimization) each sweep their share back to healthy, one step at a time, until all 40 are healthy
    resetIndex();
    const ORGS = ["@platform", "@payments", "@mobile", "@data", "@infra"];
    const NAMES = ["web", "api", "docs", "cli", "sdk", "ops", "auth", "ui"];
    const TOTAL = ORGS.length * NAMES.length;
    const LOOPS = [
      {
        n: 10,
        tag: "v1.8",
        ok: "v1.9",
        name: "gh cao update",
        what: "Bump gh-aw-version in cao.json · recompile every lock · ship one atomic revision",
        res: "+10 healthy · one revision",
        msg: "One version bump recompiles 10 repos in a single revision",
      },
      {
        n: 4,
        tag: "drift",
        ok: "lock",
        name: "Integrity drift",
        what: "Compare each lock file with its source · flag and recompile what drifted",
        res: "+4 healthy · locks match source",
        msg: "A drift check puts 4 stray lock files back in sync",
      },
      { n: 4, tag: "fail", ok: "issue", name: "Failure investigator", what: "Cluster failed runs by signature · one issue per root cause", res: "+4 healthy · 4 failures, 1 issue", msg: "4 failing repos fold into one root-cause issue" },
      { n: 5, tag: "heavy", ok: "lean", name: "Token optimizer", what: "Audit spend · propose a smaller model or fewer turns", res: "+5 healthy · smaller model, fewer turns", msg: "A token audit trims the 5 heaviest workflows" },
    ];
    const BAD = LOOPS.reduce((a, l) => a + l.n, 0);
    const MSG = [`${BAD} of ${TOTAL} repos have quietly drifted out of shape`, ...LOOPS.map(l => l.msg), `Four loops bring all ${TOTAL} repos back to healthy`];
    const LAST = MSG.length - 1;
    const rows = LOOPS.map((l, i) => h("div", { class: "mnt-loop" }, h("i", {}, String(i + 1).padStart(2, "0")), h("b", {}, l.name), h("span", {}, l.what), h("em", {}, l.res)));
    const tiles = [];
    const grid = h(
      "div",
      { class: "mnt-grid", role: "img" },
      ORGS.map(o =>
        h(
          "div",
          { class: "mnt-row" },
          h("span", { class: "mnt-org" }, o),
          NAMES.map(n => {
            const tag = h("em", {}, "");
            const el = h("div", { class: "mnt-tile" }, h("b", {}, n), tag);
            tiles.push({ el, tag, loop: -1, j: 0, st: "" });
            return el;
          })
        )
      )
    );
    // deterministic spread of the problems, so every showing (and screenshot) tells the same story
    {
      let s = 11;
      const rnd = () => (s = (s * 16807) % 2147483647) / 2147483647;
      const idx = tiles.map((_, i) => i);
      for (let i = idx.length - 1; i > 0; i--) {
        const j = Math.floor(rnd() * (i + 1));
        [idx[i], idx[j]] = [idx[j], idx[i]];
      }
      let k = 0;
      LOOPS.forEach((l, L) =>
        idx
          .slice(k, (k += l.n))
          .sort((a, b) => a - b)
          .forEach((t, j) => Object.assign(tiles[t], { loop: L, j }))
      );
    }
    const healthy = h("b", {}, "0");
    const ver = h("b", {}, "v1.8");
    const msg = h("div", { class: "mnt-msg" }, "");
    const fleet = h(
      "div",
      { class: "mnt-fleet" },
      h("div", { class: "mnt-tag" }, "ILLUSTRATIVE · simulated fleet · 5 orgs × 8 repos"),
      h("div", { class: "mnt-top" }, healthy, h("span", {}, `/ ${TOTAL} healthy`), h("span", { class: "mnt-ver" }, "cao.json gh-aw-version ", ver)),
      grid,
      h("div", { class: "mnt-key" }, h("span", { class: "k-bad" }, "needs care"), h("span", { class: "k-fix" }, "fixed by a loop"), h("span", {}, "already healthy"))
    );
    const el = h(
      "section",
      { class: "slide mnt", "--lg": "#56d4dd" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "gh cao · keep the fleet current"), h("h2", {}, letters("AW "), letters("maintenance", "l-grad"))),
      msg,
      h("div", { class: "mnt-loops" }, rows),
      fleet
    );
    let step = 0,
      t1 = null,
      inst = true,
      busy = false;
    const paint = (p, fixed) => {
      const st = p.loop < 0 ? "ok" : fixed ? "fixed" : "bad";
      if (p.st === st) return false;
      p.st = st;
      p.el.className = `mnt-tile ${st}`;
      p.tag.textContent = st === "ok" ? "✓" : st === "fixed" ? `✓ ${LOOPS[p.loop].ok}` : LOOPS[p.loop].tag;
      return true;
    };
    const render = u => {
      let ok = 0,
        pending = false;
      for (const p of tiles) {
        const L = p.loop,
          at = 450 + p.j * (1300 / (LOOPS[L]?.n || 1)),
          fixed = L < 0 || L < step - 1 || step === LAST || (L === step - 1 && u >= at);
        if (L === step - 1 && !fixed) pending = true;
        if (paint(p, fixed) && fixed && !inst) {
          p.el.classList.remove("fix");
          void p.el.offsetWidth;
          p.el.classList.add("fix");
          sfx.pop(L * 2 + p.j);
        }
        if (fixed) ok++;
      }
      healthy.textContent = String(ok);
      grid.setAttribute("aria-label", `Illustrative fleet: ${ok} of ${TOTAL} repositories healthy${ok < TOTAL ? `, ${TOTAL - ok} need care` : ""}`);
      return pending;
    };
    const show = (s, instant) => {
      step = Math.max(0, Math.min(LAST, s));
      t1 = null;
      inst = !!instant || CracktroDeck.reducedMotion();
      el.classList.toggle("peak", step === LAST);
      rows.forEach((r, i) => {
        r.classList.toggle("on", step === i + 1);
        r.classList.toggle("done", step > i + 1);
      });
      msg.textContent = MSG[step];
      msg.classList.remove("in");
      if (!inst) {
        void msg.offsetWidth;
        msg.classList.add("in");
      }
      ver.textContent = step >= 1 ? "v1.9" : "v1.8";
      ver.classList.toggle("on", step >= 1);
      busy = render(inst ? Infinity : 0);
      if (step === LAST && !inst) sfx.compile();
    };
    return {
      group: "cao",
      evidence: {
        kind: "issue",
        title: "Real failure triage: duplicates folded into one issue",
        file: "Issue #52195 · [aw-failures] [P1] Daily BYOK Ollama Test — local Ollama backend returns 503 on real…",
        outcome: "Fixed by Copilot · PR #52197 merged",
        first: 9,
        lines: [
          "2. Make the readiness check send a real (non-trivial) prompt through the same proxy path the CLI uses, not just a lightweight health ping.",
          "3. If resource-constrained, reduce the model size or add 503-specific retry-with-backoff before failing the step.",
          "",
          "**Success criteria:** Daily BYOK Ollama Test completes 3 consecutive scheduled runs without a 503 during real inference.",
          "",
          "**Analyzed run IDs:** 31542632254 (audit). Parent: #52061.",
          "Related to #52061",
        ],
        mark: [12],
        note: "[aw] Failure Investigator (6h) opened this issue; Copilot fixed it in a merged pull request (#52197).",
        href: "https://github.com/github/gh-aw/issues/52195",
        source: {
          kind: "yaml",
          file: ".github/workflows/aw-failure-investigator.md",
          first: 50,
          lines: ["  close-issue:", '    target: "*"', "    required-labels: [agentic-workflows]", '    required-title-prefix: "[aw]"', "    state-reason: duplicate", "    max: 100"],
          mark: [50, 53, 54],
          note: "gh-aw's own failure investigator closes repeated [aw] failure issues as duplicates of the open tracking issue, so each root cause stays one issue; the fleet and its other loops on the slide are the illustrative gh cao prototype.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/aw-failure-investigator.md?plain=1#L50-L55",
        },
      },
      notes:
        "What: An illustrative, simulated fleet with synthetic org and repo names and counts; gh cao is a research prototype. 23 of 40 repos start in dashed orange, tagged with why they need care: an old gh-aw version, a lock file drifted from its Markdown, failing runs, or heavy token use. Each step runs one loop and its tiles turn teal: one atomic version bump and recompile, a drift check, a failure investigator that files one issue per root cause, and a token optimizer. The last step lands all 40 healthy.\nWhy: Dozens of workflows decay quietly, and hand-editing lock files in every repository doesn't scale.\nWhen: Consider it once you maintain agentic workflows in many repositories.",
      enter(dir) {
        show(dir < 0 ? LAST : 0, true);
      },
      steps: () => [step, LAST],
      onNext() {
        if (busy) {
          inst = true;
          busy = render(Infinity);
          return true;
        }
        if (step >= LAST) return false;
        show(step + 1);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        show(step - 1, true);
        return true;
      },
      tick(t) {
        if (!busy) return;
        if (t1 === null) t1 = t;
        busy = render(t - t1);
      },
      el,
    };
  },
});
