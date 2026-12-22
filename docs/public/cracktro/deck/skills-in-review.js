window.CracktroDeck.slide({
  id: "skills-in-review",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // Skills in review: did the skills reviewer's comments matter? Measured outcomes of 7,696 skill-tagged inline comments on gh-aw's own pull requests, built in steps to the 46% that got a reply, a code change after, or a resolved thread
    resetIndex();
    // [tag, colour, comments, retired after the 29–30 Jun switch to pinned skills: front matter]
    const TAGS = [
      ["tdd", "#d2a8ff", 3220],
      ["codebase-design", "#79c0ff", 1370],
      ["diagnosing-bugs", "#ffa657", 1168],
      ["grill-with-docs", "#ab7df8", 694],
      ["zoom-out", "#1f6feb", 475, 1],
      ["diagnose", "#db6d28", 458, 1],
      ["improve-codebase-architecture", "#a5d6ff", 262],
      ["other", "#656c76", 49],
    ];
    // comments per week (Monday start, from 4 May) in TAGS order
    const WEEKS = [
      [16, 0, 0, 1, 7, 4, 2, 0],
      [111, 0, 0, 14, 30, 25, 11, 0],
      [159, 0, 0, 25, 82, 61, 21, 0],
      [125, 0, 0, 35, 44, 40, 25, 0],
      [158, 0, 0, 47, 61, 70, 35, 1],
      [176, 0, 0, 65, 62, 59, 31, 0],
      [191, 0, 0, 53, 65, 85, 31, 0],
      [259, 0, 0, 69, 93, 103, 57, 2],
      [310, 161, 78, 86, 31, 11, 30, 3],
      [147, 74, 75, 29, 0, 0, 1, 1],
      [126, 88, 42, 9, 0, 0, 0, 4],
      [127, 81, 77, 9, 0, 0, 0, 0],
      [126, 77, 74, 11, 0, 0, 0, 1],
      [168, 76, 74, 11, 0, 0, 0, 2],
      [116, 70, 48, 7, 0, 0, 1, 0],
      [154, 101, 94, 10, 0, 0, 1, 4],
      [108, 73, 55, 9, 0, 0, 2, 0],
      [18, 11, 16, 4, 0, 0, 0, 0],
      [32, 25, 28, 6, 0, 0, 0, 0],
      [16, 18, 17, 2, 0, 0, 0, 0],
      [27, 19, 32, 5, 0, 0, 0, 1],
      [59, 62, 39, 16, 0, 0, 0, 0],
      [42, 87, 52, 14, 0, 0, 1, 0],
      [71, 85, 82, 22, 0, 0, 5, 2],
      [50, 66, 39, 16, 0, 0, 4, 1],
      [44, 38, 31, 10, 0, 0, 2, 2],
      [157, 73, 106, 54, 0, 0, 1, 19],
      [122, 84, 109, 55, 0, 0, 1, 6],
      [5, 1, 0, 0, 0, 0, 0, 0],
    ];
    // what happened next, per comment thread; a comment can show several signals, so rows overlap
    const N = 7696,
      ACTED = 3540,
      COPILOT = 1956;
    const NEXT = [
      ["any reply", 2423],
      ["code changed after", 2071],
      ["thread resolved", 1081],
    ];
    // [days after 4 May, label]: the 29–30 Jun switch to pinned skills: front matter
    const PIN = [57, "skills pinned"];
    const MONTHS = [
      [0, "May"],
      [28, "Jun"],
      [58, "Jul"],
      [89, "Aug"],
      [120, "Sep"],
      [150, "Oct"],
      [181, "Nov"],
    ];
    // [reviews, reviewed PRs, new PRs in the window]
    const TOT = [3954, 3877, 11961];
    // reviewer run sessions 6–15 Nov 2026 and how many of them fired skill.invoked
    const OTEL = [419, 1];
    const NS = "http://www.w3.org/2000/svg",
      fmt = n => window.CracktroMeasurements.format({ value: n }),
      pct = n => Math.round((n / N) * 100),
      sv = (tag, attrs, text) => {
        const e = document.createElementNS(NS, tag);
        for (const k in attrs) e.setAttribute(k, attrs[k]);
        if (text != null) e.textContent = text;
        return e;
      },
      add = (p, ...kids) => (kids.forEach(k => p.appendChild(k)), p);
    const svg = sv("svg", { class: "sir-svg", viewBox: "0 0 1700 790", role: "img" });

    // 1 · the population: 100 squares, one per percent of comments, filled in reading order at the Peak
    const LIT = pct(ACTED);
    add(
      svg,
      sv("rect", { class: "sir-card", x: 0, y: 0, width: 690, height: 740, rx: 16 }),
      sv("text", { class: "sir-h", x: 24, y: 40 }, `${fmt(N)} SKILL-TAGGED COMMENTS`),
      sv("text", { class: "sir-ax", x: 24, y: 64 }, "1 square = 1% of inline review comments")
    );
    for (let i = 0; i < 100; i++)
      svg.appendChild(sv("rect", { class: `sir-cell${i < LIT ? " hit" : ""}`, x: 34 + (i % 10) * 62, y: 82 + Math.floor(i / 10) * 62, width: 54, height: 54, rx: 6, style: `transition-delay:${(i < LIT ? i * 0.018 : 0).toFixed(3)}s` }));
    add(svg, sv("text", { class: "sir-k sir-f2", x: 34, y: 726 }, `${LIT} in 100 got a follow-up · ${100 - LIT} got none visible`));

    // 2 · the signals, on one shared 0–100% scale
    const LX = 734,
      BX = 1004,
      BW = 500;
    add(
      svg,
      sv("rect", { class: "sir-card", x: 710, y: 0, width: 990, height: 440, rx: 16 }),
      sv("text", { class: "sir-h", x: LX, y: 40 }, "WHAT HAPPENED NEXT · SHARE OF ALL COMMENTS"),
      sv("text", { class: "sir-q sir-f0", x: LX, y: 230 }, "Did anyone act on them?")
    );
    NEXT.forEach(([lab, n], i) => {
      const y = 104 + i * 80,
        w = (n / N) * BW;
      add(
        svg,
        sv("text", { class: "sir-k sir-f1", x: LX, y }, lab),
        sv("rect", { class: "sir-trk sir-f1", x: BX, y: y - 18, width: BW, height: 24, rx: 4 }),
        sv("rect", { class: "sir-bar sir-b1", x: BX, y: y - 18, width: w.toFixed(1), height: 24, rx: 4, style: `transition-delay:${(i * 0.15).toFixed(2)}s` }),
        sv("text", { class: "sir-n sir-f1", x: (BX + w + 14).toFixed(1), y }, `${pct(n)}% · ${fmt(n)}`)
      );
      if (!i)
        add(
          svg,
          sv("rect", { class: "sir-bar sir-cop sir-b1", x: BX, y: y - 18, width: ((COPILOT / N) * BW).toFixed(1), height: 24, rx: 4 }),
          sv("text", { class: "sir-ax sir-f1", x: BX, y: y + 30 }, `${pct(COPILOT)}% · ${fmt(COPILOT)} had a Copilot reply · each comment asks @copilot`)
        );
    });
    const PY = 380,
      pw = (ACTED / N) * BW;
    add(
      svg,
      sv("text", { class: "sir-ax sir-f1", x: LX, y: 318 }, "rows overlap: one comment can show several signals"),
      sv("line", { class: "sir-base sir-f2", x1: LX, y1: 340, x2: 1676, y2: 340 }),
      sv("text", { class: "sir-k sir-pk sir-f2", x: LX, y: PY }, "at least one"),
      sv("rect", { class: "sir-trk sir-f2", x: BX, y: PY - 22, width: BW, height: 30, rx: 4 }),
      sv("rect", { class: "sir-bar sir-acc sir-b2", x: BX, y: PY - 22, width: pw.toFixed(1), height: 30, rx: 4 }),
      sv("text", { class: "sir-pv sir-f2", x: (BX + pw + 16).toFixed(1), y: PY + 6 }, `${LIT}% · ${fmt(ACTED)}`)
    );

    // 3 · muted context: why the comments are countable, and why telemetry is not the usage signal
    const CX = 734,
      CW = 600,
      BASE = 690,
      STEP = CW / WEEKS.length,
      wk = WEEKS.map(w => w.reduce((a, b) => a + b, 0)),
      SC = 130 / Math.max(...wk),
      dx = d => CX + (d / 7) * STEP,
      ctx = sv("g", { class: "sir-f3" });
    add(svg, sv("rect", { class: "sir-card", x: 710, y: 460, width: 990, height: 280, rx: 16 }), sv("text", { class: "sir-h", x: CX, y: 498 }, "CONTEXT · COMMENTS PER WEEK, EACH TAGGED WITH ITS SKILL"), ctx);
    wk.forEach((n, i) => ctx.appendChild(sv("rect", { class: "sir-wk", x: (CX + i * STEP + 2).toFixed(1), y: (BASE - n * SC).toFixed(1), width: (STEP - 4).toFixed(1), height: (n * SC).toFixed(1) })));
    add(ctx, sv("line", { class: "sir-base", x1: CX, y1: BASE, x2: CX + CW, y2: BASE }));
    MONTHS.forEach(([d, m]) => ctx.appendChild(sv("text", { class: "sir-ax", x: dx(d) + 2, y: BASE + 24 }, m)));
    add(
      ctx,
      sv("line", { class: "sir-pin", x1: dx(PIN[0]), y1: 524, x2: dx(PIN[0]), y2: BASE }),
      sv("text", { class: "sir-ax", x: dx(PIN[0]) + 8, y: 536 }, PIN[1]),
      sv("text", { class: "sir-k", x: 1370, y: 560 }, `top tag /${TAGS[0][0]}`),
      sv("text", { class: "sir-n", x: 1370, y: 588 }, `${fmt(TAGS[0][2])} comments`),
      sv("text", { class: "sir-k", x: 1370, y: 636 }, "skill.invoked"),
      sv("text", { class: "sir-n", x: 1370, y: 664 }, `${OTEL[1]} of ${OTEL[0]} runs`),
      sv("text", { class: "sir-ax", x: 1370, y: 692 }, "the tag, not telemetry,"),
      sv("text", { class: "sir-ax", x: 1370, y: 714 }, "is the usage signal")
    );
    svg.appendChild(sv("text", { class: "sir-cap", x: 0, y: 776 }, `MEASURED · ${fmt(N)} inline comments in ${fmt(TOT[0])} reviews on ${fmt(TOT[1])} of ${fmt(TOT[2])} gh-aw PRs created 4 May – 15 Nov 2026 · snapshot 16 Nov 2026`));
    // Show evidence beside the parts it supports: the trigger and comment tag, the @copilot ask, the counted reviews and the telemetry note
    const EV = {
      head: CracktroDeck.evidence({
        kind: "yaml",
        title: "Skills reviewer trigger",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 30,
        lines: ["  pull_request:", "    paths-ignore:", '    - "*.md"', "    - docs/**", "    - .changeset/**", "    - scratchpad/**", "    types:", "    - ready_for_review"],
        mark: [36, 37],
        note: "The reviewer runs when a pull request is marked ready for review, so the weekly bars count comments from those runs.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L30-L37",
      }),
      tag: CracktroDeck.evidence({
        kind: "markdown",
        title: "Skill-tagged inline comment",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 252,
        lines: [
          "Use `safeoutputs` from bash, not as a native tool. For each inline comment, include `pull_request_number` and send a JSON payload on stdin. The command shape is:",
          "",
          "```bash",
          'printf \'%s\' \'{"path":"path/to/file.ts","line":42,"pull_request_number":123,"body":"**[/tdd]** Specific issue and fix."}\' | safeoutputs create_pull_request_review_comment .',
        ],
        mark: [255],
        note: "Each inline comment starts with its skill tag, so comments can be counted by skill.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L252-L255",
      }),
      next: CracktroDeck.evidence({
        kind: "markdown",
        title: "Comments ask @copilot",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 256,
        lines: [
          "```",
          "",
          "Encode apostrophes in JSON strings as `\\u0027`; use valid JSON escapes for newlines and other control characters, never shell double quotes. Prefix the brief visible finding with the relevant skill name, use a `<details>` block for longer examples, and end with `@copilot please address this.` Keep at most 10 high-impact comments.",
        ],
        mark: [258],
        note: "Each comment ends by asking @copilot to address it, which is why Copilot replies so often.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L256-L258",
      }),
      ms5: CracktroDeck.evidence({
        kind: "markdown",
        title: "Skill inventory and invoked events",
        file: "docs/src/content/docs/specs/acs-agbom-implementation-specification.md",
        first: 156,
        lines: [
          '| Capabilities and knowledge | Manifest MCP configuration can supply a declared capability. Firewall inventory can indicate available or explicitly unavailable inference providers. Successful agent `history.retrieval` records use of the `session-history` knowledge source (`source_type: "other"`). | Declared or available capabilities can be native; request-only inference metadata stays partial or supplemental. History retrieval does not inventory arbitrary knowledge providers, data, or schemas. |',
          "| Memory | Declared cache memory, named historical manifest memories, and memory-origin `memory.push` observations. | Native placement requires a known store type and evidenced session scope in this projection. A cache store type alone or a push does not establish scope, contents, or complete coverage. |",
          "| Skills | Historical manifest declarations; `skill.inventory` with source, scope, and available SHA-256 of `SKILL.md`; agent `skill.invoked` for use. | Always partial with current evidence. The `SKILL.md` digest is not the ACS digest of the complete loadable artifact. No definition body is exported. |",
        ],
        mark: [158],
        note: "Each run records installed skills as skill.inventory and skill tool use as skill.invoked.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/acs-agbom-implementation-specification.md?plain=1#L156-L158",
      }),
      tot: CracktroDeck.evidence({
        kind: "yaml",
        title: "Reviewer footer and outputs",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 60,
        lines: [
          "  messages:",
          '    footer: "> 🧠 *Reviewed using Matt Pocock\'s skills by [{workflow_name}]({run_url})*{ai_credits_suffix}{history_link}"',
          "    run-failure: 🧠 [{workflow_name}]({run_url}) {status} during the skills-based review.",
          "    run-started: 🧠 [{workflow_name}]({run_url}) is reviewing this {event_type} using Matt Pocock's engineering skills...",
          "    run-success: 🧠 [{workflow_name}]({run_url}) has completed the skills-based review. ✅",
          "  submit-pull-request-review:",
          "    max: 1",
        ],
        mark: [61, 65],
        note: "Every review carries this footer and is one submitted review, which is how reviews were counted.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L60-L66",
      }),
      otel: CracktroDeck.evidence({
        kind: "yaml",
        title: "Sentry and Grafana exporters",
        file: ".github/workflows/shared/otlp.md",
        first: 6,
        lines: [
          "observability:",
          "  otlp:",
          "    endpoint:",
          "      - url: ${{ secrets.GH_AW_OTEL_SENTRY_ENDPOINT }}",
          "        headers:",
          "          Authorization: ${{ secrets.GH_AW_OTEL_SENTRY_AUTHORIZATION }}",
          "      - url: ${{ secrets.GH_AW_OTEL_GRAFANA_ENDPOINT }}",
          "        headers:",
        ],
        mark: [7, 9, 12],
        note: "The reviewer imports shared/otlp.md, which sends every run's telemetry to Sentry and Grafana.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/shared/otlp.md?plain=1#L6-L13",
      }),
    };
    // [key, x, y, first step shown] in SVG units; the SVG sits at 110,258 at 1:1 scale
    const EVAT = [
      ["head", 596, 14, 0],
      ["tag", 640, 14, 0],
      ["next", 1660, 76, 1],
      ["ms5", 1616, 470, 3],
      ["otel", 1660, 470, 3],
      ["tot", 1660, 752, 0],
    ];
    const evbs = EVAT.map(([k, x, y, s]) => {
      const b = EV[k];
      b.classList.add("sir-evb");
      if (s) b.classList.add(`sir-e${s}`);
      b.style.left = 110 + x + "px";
      b.style.top = 258 + y + "px";
      return b;
    });
    const el = h(
      "section",
      { class: "slide sir" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Skills reviewer · did its comments matter? · gh-aw's own pull requests"), h("h2", {}, letters("Nearly half of skill-tagged review comments got a follow-up", "l-grad"))),
      svg,
      ...evbs
    );
    const LAST = 3,
      ARIA = [
        `${fmt(N)} skill-tagged inline review comments from the skills reviewer, shown as 100 squares, one per percent.`,
        `Of all comments, ${pct(2423)}% got a reply (${pct(COPILOT)}% a Copilot reply), the code changed after ${pct(2071)}%, and ${pct(1081)}% of threads were resolved. The signals overlap.`,
        `${LIT}% of comments, ${fmt(ACTED)} of ${fmt(N)}, got at least one follow-up: a reply, a code change after, or a resolved thread. ${100 - LIT}% got none visible.`,
        `Context: comments per week from May to November, each tagged with its skill; /${TAGS[0][0]} leads with ${fmt(TAGS[0][2])}. The skill.invoked event fired in ${OTEL[1]} of ${OTEL[0]} runs, so the tag is the usage signal.`,
      ];
    let step = 0;
    const show = (k, instant) => {
      step = Math.max(0, Math.min(LAST, k));
      const inst = !!instant || CracktroDeck.reducedMotion();
      el.classList.toggle("sir-now", inst);
      for (let s = 1; s <= LAST; s++) el.classList.toggle(`s${s}`, step >= s);
      svg.setAttribute("aria-label", ARIA[step]);
      if (inst) return;
      if (step === 2) sfx.notify(false);
      else if (step) sfx.pop(step * 2);
    };
    return {
      id: "skills-in-review",
      group: "engineering",
      under: "skills",
      notes:
        "What: Measured outcomes of the skills reviewer's 7,696 skill-tagged inline comments on gh-aw's own pull requests created 4 May to 15 November 2026, snapshot 16 November, from 3,954 reviews on 3,877 of 11,961 pull requests. 31 percent got a reply, 25 percent a Copilot reply because every comment asks @copilot, the code changed after 27 percent and 14 percent were resolved. The Peak: 46 percent, 3,540 comments, got at least one follow-up.\nWhy: Because every comment carries its skill tag, a reviewer's impact is countable. A code change after a comment is not proof the comment caused it, and skill.invoked fired in only 1 of 419 runs, so the tag, not telemetry, is the usage signal.\nWhen: Tag agent outputs whenever you need to know which guidance drove them and whether anyone acted.",
      enter(dir) {
        show(dir < 0 ? LAST : 0, true);
      },
      steps: () => [step, LAST],
      describe: s => ARIA[s],
      still() {
        show(LAST, true);
      },
      onNext() {
        if (step >= LAST) return false;
        show(step + 1);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        show(step - 1, true);
        return true;
      },
      el,
    };
  },
});
