window.CracktroDeck.slide({
  id: "delight",
  scope: true,
  build: ({ aw, deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Delight: a daily UX agent bakes at most one fortune-cookie issue a day; three batches show how its issue template evolved, from broad plans to grouped one-file tasks to one cookie issue that carries the report and its tasks. Each cookie is one real issue (cracked = closed by a merged Copilot PR, dashed = closed unfixed, outline = open), mined from gh-aw's issues, discussions and merged PRs
    resetIndex();
    const VW = 1800,
      VH = 530,
      CW = 500,
      GAP = 150;
    // measured: one batch per issue-template generation; title and body skeleton from a real issue of that generation (titles shortened); cookies = its issues in filing order (m merged by a Copilot PR, x closed without a merged PR, o open)
    const GEN = [
      {
        tag: "GEN 1 · JAN 2026",
        title: ["[plan] Transform README into", "an inviting front door"],
        labels: ["plan", "delight"],
        body: ["## Objective", "## Context", "## Approach", "## Files to Review"],
        scope: "a whole surface per issue",
        ck: "xxxx",
        out: "4 issues · none closed by a PR",
      },
      {
        tag: "GEN 2 · MAR–OCT 2026",
        title: ["Improve compile command help", "text: clarify what gets produced"],
        labels: ["delight", "cookie"],
        body: ["> sub-issue of Delight · Issue Group", "### Current Experience", "### Solution", "### File to Modify", "### Success Criteria", "> 📊 footer · ◷ history"],
        scope: "one file · report in a discussion",
        ck: "mmmmmmxxxxxxx",
        out: "13 tasks · 6 merged · 7 expired",
      },
      {
        tag: "GEN 3 · SINCE 29 NOV 2026",
        title: ["[delight] UX review: setup guide", "toolset gap and scheduled runs"],
        labels: ["delight", "cookie"],
        body: ["### Executive Summary", "### 🎯 Actionable Tasks", "  ▸ <details> Task 1 · one file", "    - [ ] ⚠️ → ✅", "> 📊 footer · engine · AIC · history"],
        scope: "report + 1–2 one-file tasks inside",
        ck: "mmmmo",
        out: "5 issues · 4 merged · 1 open",
      },
    ];
    // measured: gen-3 slips, one per cookie: [filed, merged closing PR title (shortened), hours issue → merge, +lines, −lines, files changed]; the last issue is still open
    const SLIP = [
      ["30 NOV", ["Complete Dependabot setup and", "label scheduled runs"], "10", 19, 3, 4],
      ["1 DEC", ["Clarify release-notes triggers", "and schedule-seed help"], "7.5", 16, 2, 3],
      ["2 DEC", ["Clarify Agy credentials and", "stabilize job validation errors"], "6.5", 74, 9, 5],
      ["3 DEC", ["Harden threat verdict checks", "and clarify connector help"], "3", 5, 4, 2],
      ["4 DEC", ["Not cracked yet: no merged PR,", "so it goes stale after 2 days"]],
    ];
    const LESSON = [
      ["one file", "per task"],
      ["report +", "tasks in", "one issue"],
    ];
    const HALF = "M0 -9 C-6 -17 -20 -17 -24 -3 C-26 5 -16 11 0 11 Z";
    const cookie = (cx, cy, st, id) =>
      svgElement(
        "g",
        { class: "dlt-ck " + String(st), transform: "translate(" + String(cx) + " " + String(cy) + ") scale(.82)", ...(id == null ? {} : { "data-ck": String(id) }) },
        svgElement("circle", { class: "dlt-ring", r: "31" }),
        svgElement("rect", { class: "dlt-slp", x: "-17", y: "-1", width: "34", height: "7", rx: "1.5" }),
        svgElement("path", { class: "dlt-l", d: String(HALF) }),
        svgElement("path", { class: "dlt-r", d: String(HALF), transform: "scale(-1 1)" })
      );
    let g = [];
    GEN.forEach((c, i) => {
      const x = i * (CW + GAP);
      let s = [svgElement("rect", { class: "dlt-card", x: String(x), y: "0", width: String(CW), height: String(VH), rx: "16" }), svgElement("text", { class: "dlt-tag", x: String(x + 24), y: "40" }, c.tag)];
      s = [s, svgElement("g", { class: "dlt-ico" }, svgElement("circle", { cx: String(x + 36), cy: "84", r: "12" }), svgElement("circle", { cx: String(x + 36), cy: "84", r: "3" }))];
      c.title.forEach((t, k) => (s = [s, svgElement("text", { class: "dlt-title", x: String(x + 60), y: String(92 + k * 30) }, t)]));
      let lx = x + 60;
      for (const l of c.labels) {
        const w = 22 + l.length * 10.5;
        s = [
          s,
          svgElement("g", { class: "dlt-lab" + String(l === "cookie" ? " ck" : "") }, svgElement("rect", { x: String(lx), y: "140", width: String(w), height: "28", rx: "14" }), svgElement("text", { x: String(lx + w / 2), y: "160" }, l)),
        ];
        lx += w + 8;
      }
      s = [s, svgElement("line", { class: "dlt-hr", x1: String(x + 24), y1: "186", x2: String(x + CW - 24), y2: "186" })];
      c.body.forEach((b, k) => (s = [s, svgElement("text", { class: "dlt-body" + String(b.startsWith(">") ? " ft" : ""), x: String(x + 28), y: String(216 + k * 26) }, b)]));
      s = [s, [svgElement("rect", { class: "dlt-tray", x: String(x + 20), y: "366", width: String(CW - 40), height: "118", rx: "14" }), svgElement("text", { class: "dlt-scope", x: String(x + 36), y: "390" }, c.scope)]];
      const n = c.ck.length,
        rows = n > 7 ? 2 : 1;
      [...c.ck].forEach((st, j) => {
        const r = rows === 2 && j >= Math.ceil(n / 2) ? 1 : 0,
          inRow = rows === 2 ? (r ? n - Math.ceil(n / 2) : Math.ceil(n / 2)) : n,
          col = r ? j - Math.ceil(n / 2) : j;
        s = [s, cookie(x + CW / 2 + (col - (inRow - 1) / 2) * 62, rows === 2 ? 420 + r * 40 : 436, st, i === 2 ? j : null)];
      });
      s = [s, svgElement("text", { class: "dlt-out", x: String(x + 28), y: "514" }, c.out)];
      g = [g, svgElement("g", { class: "dlt-gen", id: "dltGen" + String(i) }, ...deckChildren(s))];
      if (i < LESSON.length) {
        const ax = x + CW + 18,
          mx = ax + (GAP - 36) / 2;
        let a = [
          svgElement("path", { d: "M" + String(ax) + " 280 H" + String(ax + GAP - 44), "marker-end": "url(#dltA)" }),
          LESSON[i].map((l, k) => svgElement("text", { x: String(mx), y: String(200 + k * 24 - (LESSON[i].length - 2) * 12) }, l)),
        ];
        if (i === 1)
          a = [
            a,
            svgElement(
              "g",
              { class: "dlt-gap" },
              svgElement("text", { x: String(mx), y: "336" }, "Oct–Nov"),
              svgElement("text", { class: "big", x: String(mx), y: "372" }, "21"),
              svgElement("text", { x: String(mx), y: "398" }, "reports,"),
              svgElement("text", { x: String(mx), y: "422" }, "0 cookies")
            ),
          ];
        g = [g, svgElement("g", { class: "dlt-step", id: "dltStep" + String(i) }, ...deckChildren(a))];
      }
    });
    // the slip a cracked gen-3 cookie reveals; it covers the gen-3 template body once every batch is out
    const SX = 2 * (CW + GAP) + 18;
    g = [
      g,
      svgElement(
        "g",
        { class: "dlt-slip", id: "dltSlip" },
        svgElement("rect", { x: String(SX), y: "196", width: String(CW - 36), height: "158", rx: "4" }),
        svgElement("text", { class: "dlt-sk", x: String(SX + 22), y: "228" }),
        svgElement("text", { class: "dlt-st", x: String(SX + 22), y: "264" }),
        svgElement("text", { class: "dlt-st", x: String(SX + 22), y: "294" }),
        svgElement("text", { class: "dlt-sm", x: String(SX + 22), y: "332" })
      ),
    ];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "dlt-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.setAttribute("role", "img");
    svg.setAttribute(
      "aria-label",
      "Three batches of fortune-cookie issues filed by Delight, one cookie per issue. January: 4 broad plan issues with Objective, Context, Approach and Files to Review sections, all closed without a pull request. March to October: 13 one-file task issues grouped under a parent while the report lived in a discussion, 6 closed by merged Copilot pull requests and 7 expired unfixed. October to November: 21 discussion reports and no task issues. Since 29 November: 5 cookie issues that hold the report and one or two one-file tasks; 4 closed by merged Copilot pull requests in 3 to 10 hours, each touching 2 to 5 files, and 1 still open"
    );
    svg.replaceChildren(...deckChildren([svgElement("defs", {}, ...deckChildren(aw.arrow("dltA", "#79c0ff"))), g]));
    const slip = svg.querySelector("#dltSlip"),
      [sk, st1, st2, sm] = slip.querySelectorAll("text"),
      cks = [...svg.querySelectorAll("[data-ck]")];
    let sel = -1;
    const crack = j => {
      sel = j;
      cks.forEach((c, i) => c.classList.toggle("sel", i === j));
      slip.classList.toggle("on", j >= 0);
      if (j < 0) return;
      const [d, [a, b], hrs, add, del, files] = SLIP[j];
      sk.textContent = hrs ? `FILED ${d} · MERGED IN ${hrs} H` : `FILED ${d} · STILL OPEN`;
      st1.textContent = a;
      st2.textContent = b;
      sm.textContent = hrs ? `task: one file · fix: +${add} −${del} in ${files} files` : "expires after 2 days unless a PR merges";
    };
    // one Show evidence button per node: Delight's schedule, Issue Monster, the Copilot hand-off, the cookie issue, the three template generations and the two lessons between them
    const [evDaily, evMonster, evCopilot, evCookie, evGen1, evGen2, evGen3, evRule, evInside] = [
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real daily schedule",
        file: ".github/workflows/delight.md",
        first: 2,
        lines: ["on:", "  schedule:", "  - cron: daily", "  workflow_dispatch: null"],
        mark: [4],
        note: "Delight runs once a day on a schedule, and can also be started by hand.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L2-L5",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real Issue Monster query",
        file: ".github/workflows/issue-monster.md",
        first: 146,
        lines: [
          '            // Search for open issues with "cookie" label and without excluded labels',
          '            // The "cookie" label indicates issues that are approved work queue items from automated workflows',
          '            const query = `is:issue is:open repo:${owner}/${repo} label:cookie -label:"${excludeLabels.join(\'" -label:"\')}"`;',
        ],
        mark: [148],
        note: "Issue Monster searches for open issues labelled cookie, the approved work queue from automated workflows.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L146-L148",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real Copilot hand-off",
        file: ".github/workflows/issue-monster.md",
        first: 546,
        lines: ["safe-outputs:", "  assign-to-agent:", "    name: copilot", "    allowed: [copilot]", "    required-labels: [cookie]", "    max: 3"],
        mark: [548, 550],
        note: "Issue Monster may only assign Copilot, and only to cookie-labelled issues.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L546-L551",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real cookie safe output",
        file: ".github/workflows/delight.md",
        first: 25,
        lines: ["safe-outputs:", "  create-issue:", '    title-prefix: "[delight] "', "    expires: 2d", "    labels:", "    - delight", "    - cookie", "    max: 1"],
        mark: [28, 31, 32],
        note: "At most one cookie-labelled issue per run, and it expires after two days.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L25-L32",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real plan prefix",
        file: ".github/workflows/plan.md",
        first: 32,
        lines: ["safe-outputs:", "  create-issue:", "    expires: 2d", '    title-prefix: "[plan] "', "    labels: [plan, ai-generated, cookie]"],
        mark: [35],
        note: "The [plan] title prefix of generation 1 is the one the Plan Command's create-issue output applies to the planning issues it files.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/plan.md?plain=1#L32-L36",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real one-file task template",
        file: ".github/workflows/delight.md",
        first: 452,
        lines: [
          "#### Task 1: [Title] - Improve [Specific File]",
          "",
          "**File to Modify**: `[exact/path/to/single/file.ext]`",
          "",
          "**Current Experience**",
          "",
          "[Description of current state with specific line references or examples from this ONE file]",
        ],
        mark: [454, 456],
        note: "Generation 2's File to Modify and Current Experience headings live on in today's per-task template.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L452-L458",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real one-issue report",
        file: ".github/workflows/delight.md",
        first: 510,
        lines: ["### Step 6: Create Issue", "", "Create one issue with the complete report and actionable tasks using the `create_issue` safe output. The configured safe output applies the `delight` and `cookie` labels."],
        mark: [512],
        note: "Each run files one issue that carries the complete report and its tasks.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L510-L512",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real one-file rule",
        file: ".github/workflows/delight.md",
        first: 504,
        lines: ["**CRITICAL CONSTRAINTS**:", "- Each task MUST affect only ONE file", "- Specify the exact file path clearly", "- No tasks that require changes across multiple files", "- Maximum 2 tasks per run to maintain focus"],
        mark: [505],
        note: "Each task must name exactly one file, with at most two tasks per run.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L504-L508",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real tasks inside the report",
        file: ".github/workflows/delight.md",
        first: 443,
        lines: [
          "For the **top 1-2 highest-impact improvement opportunities**, create actionable tasks that affect **ONLY ONE FILE**.",
          "",
          'Add an "Actionable Tasks" section to the report with this format:',
          "",
          "```markdown",
          "### 🎯 Actionable Tasks",
        ],
        mark: [445, 448],
        note: "The actionable tasks are a section of the report itself, not separate issues.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L443-L448",
      }),
    ];
    const evGen = [evGen1, evGen2, evGen3],
      evLesson = [evRule, evInside];
    for (const b of [evDaily, evMonster, evCopilot, evCookie]) b.style.verticalAlign = "middle";
    const at = (b, left, top) => (Object.assign(b.style, { position: "absolute", left: `${left}px`, top: `${top}px`, zIndex: 5 }), b);
    const LEG = [
      ["m", "closed by a merged Copilot PR"],
      ["x", "closed unfixed · expired after 2 days"],
      ["o", "still open"],
    ];
    const key = h(
      "div",
      { class: "dlt-key" },
      h("div", { class: "dlt-kh" }, "1 cookie a day ", evDaily, " · Issue Monster ", evMonster, " hands it to Copilot"),
      ...LEG.map(([st, t], i) => {
        const row = h("div", { class: "dlt-kr" }, h("span", {}, t), [evCopilot, evCookie][i]);
        row.prepend(...deckChildren(svgElement("svg", { viewBox: "-32 -24 64 44", width: "46", height: "32" }, svgElement("g", { class: "done" }, ...deckChildren(cookie(0, 0, st))))));
        return row;
      })
    );
    const STATS = [
      [6, "/13", "gen 2 tasks merged"],
      [21, "", "Oct–Nov reports, no tasks filed"],
      [4, "/5", "gen 3 merged · 1 still open"],
      [7, " h", "gen 3 median issue to merge"],
    ];
    const nums = STATS.map(([, sfx]) => h("div", { class: "ct-num" }, "0" + sfx));
    const stats = h("div", { class: "ct-stats" }, ...STATS.map(([, , lab], i) => h("div", { class: "ct-stat", style: "--a:#79c0ff;--b:#79c0ff" }, nums[i], h("div", { class: "ct-lab" }, lab))));
    const count = f => nums.forEach((n, i) => (n.textContent = Math.round(STATS[i][0] * f) + STATS[i][1]));
    // k = batches shown (GEN.length lights them all, GEN.length + 1 cracks a gen-3 cookie); a batch's cookies settle (crack or go stale) BAKE ms after it appears
    const STEP = 3600,
      BAKE = 1400,
      LAST = GEN.length + 1;
    let t0 = 0,
      ts = 0,
      now = 0,
      k = -1,
      man = 0;
    const show = (n, quiet = false) => {
      if (n === k) return;
      if (!quiet && n > k && n > 0) sfx.pop(n);
      k = n;
      ts = now;
      GEN.forEach((_, i) => {
        const el = svg.querySelector("#dltGen" + i);
        el.classList.toggle("on", i <= n);
        el.classList.toggle("cur", i === n || n >= GEN.length);
        el.classList.toggle("done", i < n || CracktroDeck.reducedMotion());
      });
      LESSON.forEach((_, i) => svg.querySelector("#dltStep" + i).classList.toggle("on", i < n));
      crack(n >= LAST ? Math.max(0, sel) : -1);
    };
    svg.addEventListener("click", e => {
      const c = e.target.closest("[data-ck]");
      if (!c || k < GEN.length) return;
      man = 1;
      if (k < LAST) show(LAST);
      crack(+c.dataset.ck);
    });
    return {
      group: "process",
      under: "improvers",
      notes:
        "What: Delight is a daily agent that samples a few user-facing touchpoints (docs pages, CLI help, workflow messages, validation errors) and may file at most one issue per run, labelled cookie and expiring after two days; Issue Monster hands cookie issues to Copilot. Each fortune cookie on the slide is one real issue: cracked with its slip showing = closed by a merged Copilot pull request, dashed and whole = closed without one, plain outline = still open. Measured on gh-aw, snapshot 5 December 2026. January: 4 broad plan issues; all closed, none by a pull request. March to October: 13 one-file task issues grouped under a parent while the report lived in a discussion; Copilot merged 6, and 7 expired as not planned. 20 October to 29 November: 21 discussion reports and no task issues. Since 29 November: one cookie issue holds the report and one or two one-file tasks; 4 of the 5 closed through merged Copilot pull requests, 3 to 10 hours after filing (median 7), and the one filed on 4 December is still open. After the last batch, click a gen 3 cookie to crack it.\nWhy: The issue is the agent's interface to Copilot and reviewers: small scope, context and a checklist in one place turned findings into merges. Caveats: 5 issues in 5 days is a small sample; expiry closes unfixed issues as not planned, which is not a rejection; and each task names one file, yet the merged fixes touched 2 to 5 files. Titles are shortened.\nWhen: Use it when an audit agent's findings stall; read how its issues close and reshape the template.",
      enter(dir) {
        t0 = 0;
        k = -1;
        man = dir < 0 ? 1 : 0;
        sel = -1;
        show(man ? LAST : 0, true);
        count(man);
      },
      tick(t) {
        now = t;
        if (CracktroDeck.reducedMotion()) {
          if (!man && k < GEN.length) show(GEN.length);
          count(1);
          return;
        }
        if (!t0) t0 = ts = t;
        const e = t - t0;
        count(man && k === LAST ? 1 : Math.min(1, Math.max(0, (e - 600) / 2200)));
        if (!man) show(Math.min(LAST, Math.floor(e / STEP)));
        if (k >= 0 && k < GEN.length && t - ts > BAKE) svg.querySelector("#dltGen" + k).classList.add("done");
      },
      steps: () => [k, LAST],
      onNext() {
        if (k >= LAST) return false;
        man = 1;
        show(k + 1);
        return true;
      },
      onPrev() {
        if (k <= 0) return false;
        man = 1;
        show(k - 1);
        return true;
      },
      el: h(
        "section",
        { class: "slide dlt" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Sweat the small stuff · one cookie a day"), h("h2", {}, letters("Delight", "l-grad"))),
        key,
        svg,
        evGen.map((b, i) => at(b, 512 + i * (CW + GAP), 300)),
        evLesson.map((b, i) => at(b, 617 + i * (CW + GAP), 405)),
        stats,
        h("div", { class: "ct-src" }, "measured · gh-aw delight issues Jan–4 Dec 2026, discussions 20 Oct–29 Nov and Copilot PRs · snapshot 5 Dec 2026")
      ),
    };
  },
});
