window.CracktroDeck.slide({
  id: "inlined-skills-and-agents",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Inlined Skills & Agents: split a monolithic prompt into a short plan, deferred skills and focused agents on smaller models
    resetIndex();
    const VW = 1620,
      VH = 648;
    const clamp = u => Math.max(0, Math.min(1, u));
    const ease = aw.ease;
    // synthetic issue-triage prompt: [role, monolith label, inlined label, height in the monolith, y once inlined]
    const BLK = [
      ["core", "Plan · read the issue, decide, report", "plan · read, decide, report", 52, 112],
      ["skill", "Label taxonomy · every label explained", "## skill: `labels`", 92, 228],
      ["skill", "Triage checklist · bug, feature, question", "## skill: `triage-rules`", 84, 288],
      ["skill", "Report template · sections and tone", "## skill: `report-template`", 76, 348],
      ["agent", "Summarize every linked pull request", "## agent: `summarizer`", 76, 464],
      ["agent", "Search for duplicate issues", "## agent: `dedup`", 68, 524],
    ];
    const TAG = { core: "ALWAYS", skill: "ON DEMAND", agent: "SMALL MODEL" },
      HOT = { core: "ALWAYS", skill: "LOADED", agent: "RUNNING" };
    // Loaded skills remain in the main context; delegated jobs have separate contexts.
    const TURNS = [
      [[0], 0],
      [[0, 2], 0],
      [[4], 1],
      [[5], 1],
      [[0, 2, 1], 0],
      [[0, 2, 1, 3], 0],
    ];
    const AX = 36,
      AW = 448,
      BX = 556,
      BW = 488,
      BH = 48,
      AY = [];
    BLK.reduce((y, b) => (AY.push(y), y + b[3] + 6), 122);
    const S = 180 / BLK.reduce((s, b) => s + b[3], 0),
      barX = i => 1130 + i * 78,
      BASE = [300, 588];
    let g = svgElement(
      "defs",
      {},
      svgElement(
        "pattern",
        { id: "isaH", width: "8", height: "8", patternUnits: "userSpaceOnUse", patternTransform: "rotate(45)" },
        svgElement("rect", { width: "8", height: "8", fill: "#db6d2840" }),
        svgElement("rect", { width: "3", height: "8", fill: "#ffa657" })
      )
    );
    g = [g, svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(VW), height: "60" })];
    [
      [0, 520, "MONOLITHIC PROMPT"],
      [520, 1080, "INLINED SKILLS & AGENTS"],
      [1080, VW, "CONTEXT PER TURN"],
    ].forEach(([x0, x1, t], i) => {
      g = [g, svgElement("text", { class: "fm-lane-t mra-lane", id: "isaLane" + String(i), x: String((x0 + x1) / 2), y: "40" }, t)];
      if (x0) g = [g, svgElement("line", { class: "fm-div", x1: String(x0), y1: "0", x2: String(x0), y2: String(VH) })];
    });
    // the monolith: one file, every section in context on every turn
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "isa-box isa-mono", id: "isaMono" })),
        svgElement("rect", { class: "isa-card", x: "16", y: "76", width: "488", height: "560", rx: "12" }),
        svgElement("text", { class: "isa-t", x: "32", y: "104" }, "issue-triage.md"),
        svgElement("text", { class: "isa-chip", x: "488", y: "104" }, "model: large"),
      ],
    ];
    BLK.forEach((b, i) => (g = [g, svgElement("rect", { class: "isa-gh", x: String(AX), y: String(AY[i]), width: String(AW), height: String(b[3]), rx: "8" })]));
    g = [g, [svgElement("text", { class: "isa-cap", x: "260", y: "624" }, "all of it · in context · every turn"), endGroup]];
    // the same file, inlined: a short plan, skills on demand, agents on a smaller model
    [
      ["core", 76, 100, "PROMPT · ALWAYS LOADED"],
      ["skill", 192, 220, "## skill: · BODY LOADS WHEN INVOKED"],
      ["agent", 428, 160, "## agent: · OWN CONTEXT · SMALLER MODEL"],
    ].forEach(
      ([r, y, ht, t]) => (g = [g, svgElement("g", { class: "isa-sec " + String(r) }, svgElement("rect", { x: "540", y: String(y), width: "520", height: String(ht), rx: "10" }), svgElement("text", { x: "556", y: String(y + 24) }, t))])
    );
    g = [g, svgElement("text", { class: "isa-cap", x: "800", y: "624" }, "one Markdown file · blocks extracted at runtime")];
    BLK.forEach(([r, a, b, ht], i) => {
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "isa-blk " + String(r), id: "isaB" + String(i), transform: "translate(" + String(AX) + " " + String(AY[i]) + ")" })),
          svgElement("rect", { class: "b", x: "0", y: "0", width: String(AW), height: String(ht), rx: "8" }),
        ],
      ];
      for (let j = 0; 44 + j * 12 < ht - 6; j++) g = [g, svgElement("rect", { class: "ln", x: "16", y: String(40 + j * 12), width: String(Math.round((AW - 32) * (0.55 + ((i * 3 + j * 5) % 9) / 22))), height: "5", rx: "2.5" })];
      g = [
        g,
        [svgElement("text", { class: "n a", x: "16", y: "30" }, a), svgElement("text", { class: "n b", x: "16", y: "30", opacity: "0" }, b), svgElement("text", { class: "tg", x: String(BW - 16), y: "30", opacity: "0" }, TAG[r]), endGroup],
      ];
    });
    // context per turn: the whole prompt on a large model, then core plus what each turn needs
    [
      [76, 270, "BEFORE · whole prompt, every turn"],
      [362, 274, "AFTER · defer skills, delegate jobs"],
    ].forEach(
      ([y, ht, t]) =>
        (g = [
          g,
          svgElement("g", { class: "isa-box" }, svgElement("rect", { class: "isa-card", x: "1100", y: String(y), width: "504", height: String(ht), rx: "12" }), svgElement("text", { class: "isa-t", x: "1116", y: String(y + 28) }, t)),
        ])
    );
    const stack = (blocks, base, sm) => {
      let y = base,
        s = [];
      blocks.forEach(k => {
        const ht = BLK[k][3] * S;
        y -= ht;
        s = [s, svgElement("rect", { class: "isa-seg " + String(BLK[k][0]) + String(sm ? " sm" : ""), x: "0", y: String(y.toFixed(1)), width: "50", height: String(ht.toFixed(1)) })];
      });
      return s;
    };
    TURNS.forEach(([blocks, sm], i) => {
      const x = barX(i);
      g = [
        g,
        svgElement(
          "g",
          { class: "isa-bar bef", id: "isaPb" + String(i), transform: "translate(" + String(x) + " " + String(BASE[0]) + ") scale(1 0)" },
          svgElement("g", { transform: "translate(0 " + String(-BASE[0]) + ")" }, ...deckChildren(stack([0, 1, 2, 3, 4, 5], BASE[0], 0)))
        ),
      ];
      g = [g, svgElement("text", { class: "isa-ml bef", id: "isaMb" + String(i), x: String(x + 25), y: String(BASE[0] + 24) }, "large")];
      g = [g, svgElement("rect", { class: "isa-ghost", x: String(x), y: String(BASE[1] - 180), width: "50", height: "180" })];
      g = [
        g,
        svgElement(
          "g",
          { class: "isa-bar aft", id: "isaPa" + String(i), transform: "translate(" + String(x) + " " + String(BASE[1]) + ") scale(1 0)" },
          svgElement("g", { transform: "translate(0 " + String(-BASE[1]) + ")" }, ...deckChildren(stack(blocks, BASE[1], sm)))
        ),
      ];
      g = [g, svgElement("text", { class: "isa-ml aft" + String(sm ? " sm" : ""), id: "isaMa" + String(i), x: String(x + 25), y: String(BASE[1] + 24) }, sm ? "small" : "large")];
    });
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "isa-take", id: "isaTake" })),
        svgElement("rect", { x: "28", y: "260", width: "464", height: "216", rx: "12", fill: "#0d1117" }),
        svgElement("text", { class: "b", x: "260", y: "318" }, "Less upfront context."),
        svgElement("text", { class: "b", x: "260", y: "358" }, "Right-sized models."),
      ],
    ];
    g = [g, [svgElement("text", { class: "s", x: "260", y: "412", fill: "#79c0ff" }, "skills load when needed"), svgElement("text", { class: "s", x: "260", y: "442", fill: "#ffa657" }, "small models handle narrow jobs"), endGroup]];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg ao-svg isa-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id);
    const blks = BLK.map((_, i) => {
      const el = $("isaB" + i);
      return { el, rect: el.querySelector("rect.b"), lines: el.querySelectorAll(".ln"), a: el.querySelector(".n.a"), b: el.querySelector(".n.b"), tg: el.querySelector(".tg") };
    });
    const bef = TURNS.map((_, i) => [$("isaPb" + i), $("isaMb" + i)]),
      aft = TURNS.map((_, i) => [$("isaPa" + i), $("isaMa" + i)]);
    const grow = ([bar, label], i, f, base) => {
      bar.setAttribute("transform", `translate(${barX(i)} ${base}) scale(1 ${f.toFixed(3)})`);
      label.classList.toggle("on", f > 0.5);
    };
    // step 0: the monolith on every turn; 1: the same file inlined; 2: one run, turn by turn
    const SPLIT = 1300,
      T_AFT = 900,
      T_TURN = 800;
    let step = 0,
      at = null,
      last = 0,
      q = 0,
      instant = false,
      played = new Set();
    const once = (k, fn) => {
      if (!played.has(k)) {
        played.add(k);
        fn();
      }
    };
    // Measured on gh-aw; refresh/inlined-skills-agents.mjs reproduces this snapshot.
    const EXAMPLES = [
      ["code-simplifier", 4, 2, "Haiku 4.5", 28, 30],
      ["pr-code-quality-reviewer", 1, 1, "model: small", 948, 1093],
      ["github-mcp-tools-report", 1, 2, "model: small", 6, 6],
    ];
    const measured = h(
      "div",
      { class: "isa-measured", role: "region", "aria-label": "Measured inline skills and agents usage on gh-aw" },
      h("div", { class: "isa-inventory" }, h("b", {}, "41 / 291 AWs"), h("p", {}, "with inline blocks"), h("p", {}, "21 skills · 62 agents"), h("p", {}, h("em", {}, "5 workflows use both"))),
      EXAMPLES.map(([name, skills, agents, model, succeeded, total]) =>
        h(
          "div",
          { class: "isa-example" },
          h("h3", {}, name),
          h("p", {}, h("span", { class: "skills" }, `${skills} skill${skills === 1 ? "" : "s"}`), " · ", h("span", { class: "agents" }, `${agents} agent${agents === 1 ? "" : "s"}`)),
          h("p", {}, model),
          h("b", { class: "runs" }, `${window.CracktroMeasurements.format({ value: succeeded })} / ${window.CracktroMeasurements.format({ value: total })}`, " ", h("small", {}, "runs succeeded"))
        )
      )
    );
    return {
      group: "cost",
      evidence: {
        kind: "issue",
        title: "A real inline agent on a smaller model",
        file: "Issue #53026 · [code-simplifier] Simplify purity_scan.go: extract resolveObj and ensureDir helpers",
        outcome: "Fixed by Copilot · PR #53036 merged",
        first: 18,
        lines: [
          "No public interfaces, signatures, or behavior changed — these are pure DRY extractions of identical inline blocks.",
          "",
          "## Validation",
          "",
          "- `go vet ./...` (in `.github/scripts/purelock`): passes with no findings.",
          "- `gofmt -l`: no formatting issues.",
          '- No existing unit tests for this standalone script package (`go test ./...` reports "no test files").',
        ],
        mark: [18],
        note: "Code Simplifier opened this issue; Copilot fixed it in a merged pull request (#53036).",
        href: "https://github.com/github/gh-aw/issues/53026",
        source: {
          kind: "yaml",
          file: ".github/workflows/code-simplifier.md",
          first: 288,
          lines: ["## agent: `simplification-scout`", "---", "description: Extractive scout that proposes low-risk simplification opportunities per file", "model: claude-haiku-4.5", "---"],
          mark: [288, 291],
          note: "An ## agent: block in the workflow's own Markdown runs a narrow scouting job on a smaller model; the same file defers language standards to ## skill: blocks.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/code-simplifier.md?plain=1#L288-L292",
        },
      },
      notes:
        "What: The diagram is illustrative and synthetic: one Markdown workflow split without new files. The main prompt stays a short plan; long checklists and templates move into ## skill: blocks the agent loads only when needed; narrow jobs move into ## agent: blocks with their own context and, if you choose, a smaller model. Bars show instruction context only, not billing or measured savings; a loaded skill stays in the conversation. The strip is measured on gh-aw main, snapshot 17 November 2026: 41 of 291 top-level non-smoke workflow files declare inline blocks (13 skills, 33 agents, 5 both), shared imports excluded. The three named workflows' runs succeeded 28 of 30, 948 of 1,093 and 6 of 6 from 18 October to 16 November 2026: whole-workflow results, not invocation counts or savings evidence.\nWhy: Deferred detail cuts upfront context; real cost depends on pricing, caching and delegation overhead.\nWhen: Split when one prompt mixes a plan with long reference material or side jobs.",
      enter(dir) {
        step = dir < 0 ? 2 : 0;
        instant = dir < 0;
        q = instant ? 1 : 0;
        at = null;
        last = 0;
        played = new Set();
      },
      steps: () => [step, 2],
      onNext() {
        if (step >= 2) return false;
        step++;
        instant = false;
        at = null;
        if (step === 1) sfx.compile();
        return true;
      },
      onPrev() {
        if (!step) return false;
        step--;
        instant = true;
        at = null;
        return true;
      },
      tick(t) {
        if (at === null) at = t;
        const dt = last ? Math.min(50, t - last) : 0,
          e = t - at;
        last = t;
        svg.classList.toggle("s1", step >= 1);
        svg.classList.toggle("s2", step >= 2);
        $("isaMono").classList.toggle("on", step === 0);
        $("isaLane0").classList.toggle("on", step === 0);
        $("isaLane1").classList.toggle("on", step >= 1);
        $("isaLane2").classList.add("on");
        // the blocks glide between the monolith and their inlined sections
        q = clamp(q + ((step >= 1 ? 1 : -1) * dt) / SPLIT);
        blks.forEach((b, i) => {
          const p = ease(clamp((q * SPLIT - i * 90) / (SPLIT - 5 * 90))),
            x = AX + (BX - AX) * p,
            y = AY[i] + (BLK[i][4] - AY[i]) * p;
          b.el.setAttribute("transform", `translate(${x.toFixed(1)} ${y.toFixed(1)})`);
          b.rect.setAttribute("width", (AW + (BW - AW) * p).toFixed(1));
          b.rect.setAttribute("height", (BLK[i][3] + (BH - BLK[i][3]) * p).toFixed(1));
          const fade = clamp(1 - p * 2);
          b.lines.forEach(l => l.setAttribute("opacity", fade));
          b.a.setAttribute("opacity", clamp(1 - p * 1.6));
          b.b.setAttribute("opacity", clamp(p * 1.6 - 0.6));
          b.tg.setAttribute("opacity", clamp(p * 1.6 - 0.6));
        });
        // before: the whole prompt rides along on every turn
        bef.forEach((x, i) => {
          const f = step >= 1 || instant ? 1 : ease(clamp((e - 300 - i * 450) / 350));
          grow(x, i, f, BASE[0]);
          if (f > 0 && !instant && step === 0) once("b" + i, () => sfx.pop(i));
        });
        // after: separate sub-agent contexts, with skills accumulating in the main conversation
        const k = step === 2 && !instant ? Math.floor((e - T_AFT) / T_TURN) : -1;
        aft.forEach((x, i) => {
          const f = step < 2 ? 0 : instant ? 1 : ease(clamp((e - T_AFT - i * T_TURN) / 400));
          grow(x, i, f, BASE[1]);
          if (f > 0 && !instant) once("a" + i, () => sfx.pop(2 + i));
        });
        const hot = new Set(k >= 0 && k < TURNS.length ? TURNS[k][0] : []);
        blks.forEach((b, i) => {
          const on = hot.has(i);
          if (b.el.classList.contains("hot") !== on) {
            b.el.classList.toggle("hot", on);
            b.tg.textContent = (on ? HOT : TAG)[BLK[i][0]];
          }
        });
        const take = step === 2 && (instant || e >= T_AFT + TURNS.length * T_TURN);
        if (take && !$("isaTake").classList.contains("on") && !instant) sfx.key();
        $("isaTake").classList.toggle("on", take);
      },
      el: h(
        "section",
        { class: "slide isa" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Progressive disclosure · right-sized models"), h("h2", {}, letters("Inlined", "l-grad"), " ", letters("Skills & Agents"))),
        svg,
        measured,
        h(
          "p",
          { class: "isa-caption" },
          "MEASURED · runs 18 Oct–16 Nov 2026 UTC (30 d) · source snapshot 17 Nov · direct declarations; smoke tests & imports excluded",
          h("br"),
          "Workflow success ≠ skill invocation or measured savings · diagram illustrative"
        )
      ),
    };
  },
});
