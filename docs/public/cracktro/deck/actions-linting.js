window.CracktroDeck.slide({
  id: "actions-linting",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // Actions Linting: valid YAML still hides workflow threats; gh aw lint parses workflows and names each threat and its fix
    resetIndex();
    const SVGNS = "http://www.w3.org/2000/svg";
    // rule rows in the runner: [threat ID, rule, fix from its diagnostic]
    const RULES = [
      ["CTR-001", "permission-scope", "least-privilege permissions"],
      ["CTR-002", "action-pin", "pin to a commit SHA"],
      ["CTR-006", "template-injection", "bind via env, quote it"],
    ];
    // synthetic files; hits[k] is the line rule k flags (real gh aw lint output on these files)
    const FILES = [
      {
        name: "triage.md",
        tag: "AGENTIC WORKFLOW · YAML ✓",
        x: 110,
        lines: ["---", "on: issues", "permissions: write-all", "steps:", "  - uses: actions/checkout@v4", '  - run: echo "${{ github.event.issue.title }}"', "---", "Triage the issue."],
        hits: [2, 4, 5],
        diag: [
          ["e", "permissions"],
          ["e", "steps[0].uses"],
          ["e", "steps[1].run"],
        ],
      },
      {
        name: "release.yml",
        tag: "GITHUB ACTIONS · YAML ✓",
        x: 1210,
        lines: ["on: issues", "permissions: write-all", "jobs:", "  triage:", "    runs-on: ubuntu-latest", "    steps:", "      - uses: actions/checkout@v4", '      - run: echo "${{ github.event.issue.title }}"'],
        hits: [1, 6, 7],
        diag: [
          ["w", "permissions"],
          ["w", "jobs.triage.steps[0].uses"],
          ["e", "jobs.triage.steps[1].run"],
        ],
      },
    ];
    const lineY = i => 370 + i * 30,
      ruleY = k => 421 + k * 56,
      rowY = k => 723 + k * 56;
    const lineEls = [],
      rowEls = [];
    const files = FILES.map((f, s) => {
      lineEls[s] = f.lines.map(l => h("div", { class: "awl-l" }, l));
      return h("div", { class: "awl-file", style: `left:${f.x}px`, "--i": s * 2 }, h("div", { class: "cm-tab" }, f.name, h("span", { class: "sv" }, f.tag)), h("div", { class: "awl-code" }, lineEls[s]));
    });
    const outs = FILES.map((f, s) => {
      rowEls[s] = f.diag.map(([sev, at], k) =>
        h("div", { class: `awl-row ${sev}`, "--dx": s ? "40px" : "-40px" }, h("b", {}, sev === "e" ? "✗" : "⚠"), h("em", {}, sev === "e" ? "error" : "warning"), h("span", {}, `${RULES[k][0]} ${RULES[k][1]}`, h("small", {}, `at ${at}`)))
      );
      return h("div", { class: "awl-out", style: `left:${f.x}px`, "--i": s * 2 + 1 }, h("div", { class: "cm-tab" }, `${f.name} findings`, h("span", { class: "sv" }, "AST PATHS")), h("div", { style: "padding:8px 0" }, rowEls[s]));
    });
    const ruleEls = RULES.map(([id, name]) => h("div", { class: "awl-rule" }, h("i", {}, id), name));
    const run = h(
      "div",
      { class: "awl-run", "--i": 1 },
      h("div", { class: "cm-tab" }, "$ gh aw lint", h("span", { class: "sv" }, "READ-ONLY")),
      h("div", { class: "awl-ast" }, h("span", {}, "◂ AW AST"), h("span", {}, "ACTIONS AST ▸")),
      ruleEls,
      h("div", { class: "awl-more" }, "+ every other rule, same pass")
    );
    const svg = document.createElementNS(SVGNS, "svg");
    svg.setAttribute("class", "awl-wire");
    svg.setAttribute("viewBox", "0 0 1920 1080");
    svg.setAttribute("aria-hidden", "true");
    const path = (d, cls) => {
      const p = document.createElementNS(SVGNS, "path");
      p.setAttribute("d", d);
      if (cls) p.setAttribute("class", cls);
      svg.append(p);
      return p;
    };
    const curve = (x1, y1, x2, y2) => `M${x1},${y1} C${(x1 + x2) / 2},${y1} ${(x1 + x2) / 2},${y2} ${x2},${y2}`;
    const parseWires = [path(curve(710, 430, 760, 368)), path(curve(1210, 430, 1160, 368))];
    const ruleWires = RULES.map((_, k) => [path(curve(760, ruleY(k), 710, lineY(FILES[0].hits[k]))), path(curve(1160, ruleY(k), 1210, lineY(FILES[1].hits[k])))]);
    const bridges = RULES.map((_, k) => path(`M710,${rowY(k)} L1210,${rowY(k)}`, "br"));
    const eqs = RULES.map(([, , fix], k) => h("div", { class: "awl-eq", style: `top:${rowY(k)}px` }, `fix: ${fix}`));
    const say = h("div", { class: "awl-say" }, "Valid YAML, three supply-chain threats, three fixes", h("small", {}, "Rules know permissions, action refs and untrusted expressions; each finding names a threat ID and an AST path"));
    const sec = h(
      "section",
      { class: "slide awl", role: "img" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Static analysis · gh aw lint"), h("h2", {}, letters("A linter that knows "), letters("workflows", "l-grad"))),
      h("div", { class: "awl-tag" }, "ILLUSTRATIVE · SYNTHETIC FILES · REAL LINT OUTPUT"),
      files,
      run,
      outs,
      svg,
      eqs,
      say
    );
    const LABEL = [
      "Illustrative: a synthetic agentic workflow, triage.md, and a synthetic GitHub Actions file, release.yml, are both valid YAML. Each grants write-all, uses actions/checkout@v4 and echoes the issue title. One gh aw lint runner sits between them.",
      "gh aw lint parses each file as a workflow, not just as YAML: an AW syntax tree and an Actions syntax tree with permissions, steps and expressions.",
      "Three workflow rules fire in turn: permission-scope CTR-001, action-pin CTR-002 and template-injection CTR-006 flag the matching lines in both files, and each adds a diagnostic with its AST path.",
      "Peak: valid YAML, three supply-chain threats, three fixes: least-privilege permissions, pin to a commit SHA, and bind the expression through env and quote it. In plain Actions the permission and pin findings are warnings; agentic workflows make them errors.",
    ];
    const STEP = 0.9;
    let st = 0,
      fired = 0,
      t0 = 0,
      skip = false;
    // draw step `s` with `n` rules fired; `hot` is the rule just fired (-1 none)
    const draw = (s, n, hot) => {
      sec.classList.toggle("parsed", s >= 1);
      sec.classList.toggle("peak", s >= 3);
      parseWires.forEach(w => w.classList.toggle("on", s === 1));
      RULES.forEach((_, k) => {
        const on = k < n,
          h1 = k === hot;
        ruleEls[k].classList.toggle("on", on);
        ruleEls[k].classList.toggle("hot", h1);
        ruleWires[k].forEach(w => w.classList.toggle("on", h1));
        FILES.forEach((f, i) => {
          const l = lineEls[i][f.hits[k]];
          l.classList.toggle("hit", on);
          l.classList.toggle("hot", h1);
          rowEls[i][k].classList.toggle("on", on);
          rowEls[i][k].classList.toggle("hot", h1);
        });
        bridges[k].classList.toggle("on", s >= 3);
        eqs[k].classList.toggle("on", s >= 3);
      });
      sec.setAttribute("aria-label", LABEL[Math.min(s, 3)]);
    };
    const go = s => {
      st = s;
      fired = s >= 3 ? RULES.length : 0;
      t0 = 0;
      skip = s === 2 && CracktroDeck.reducedMotion();
      draw(st, fired, -1);
    };
    go(0);
    return {
      id: "actions-linting",
      group: "security",
      under: "supply-chain",
      notes:
        "What: gh aw lint is a linter built for workflow files. It parses agentic workflow Markdown and GitHub Actions YAML as workflows, with permissions, steps and expressions, and runs read-only rules over them without recompiling. Both files here are valid YAML, yet permission-scope (CTR-001), action-pin (CTR-002) and template-injection (CTR-006) each find a supply-chain threat and name the fix. Both files are synthetic; the diagnostics are from a real gh aw lint run on them.\nWhy: A YAML check only proves the file parses. The risks live in workflow meaning: write-all tokens, mutable action tags, an issue title pasted into shell. Each finding carries a rule, a compiler threat ID where one exists, a severity and an AST path, never secret values. Agentic workflows are strict: the pin and permission findings are errors there and warnings in plain Actions.\nWhen: Run gh aw lint in CI and before review, on agentic and hand-written workflows alike. Error findings fail gh aw compile; add --actionlint, --zizmor or --poutine to compile for the external scanners.",
      enter(dir) {
        go(dir < 0 ? 3 : 0);
      },
      steps: () => [st, LABEL.length - 1],
      onNext() {
        if (st === 2 && fired < RULES.length) {
          skip = true;
          return true;
        }
        if (st >= 3) return false;
        go(st + 1);
        return true;
      },
      onPrev() {
        if (st <= 0) return false;
        go(st - 1);
        return true;
      },
      still() {
        go(3);
      },
      tick(t) {
        if (st !== 2 || fired >= RULES.length + 1) return;
        if (!t0) t0 = t;
        const n = skip ? RULES.length + 1 : Math.min(RULES.length + 1, Math.floor(((t - t0) / 1000 - 0.3) / STEP) + 1);
        if (n <= fired) return;
        fired = n;
        if (n <= RULES.length) sfx.pop(n * 2);
        draw(2, Math.min(n, RULES.length), n <= RULES.length ? n - 1 : -1);
        if (n > RULES.length) fired = RULES.length + 1;
      },
      el: sec,
    };
  },
});
