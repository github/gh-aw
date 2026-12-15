window.CracktroDeck.slide({
  id: "deterministic-ops",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // DeterministicOps: in every run of an (illustrative) daily summary the same 24 data-gathering turns come before any reasoning;
    // gh aw audit flags them as Partially Reducible To Deterministic, they move into steps: commands that write a file the agent
    // reads, the dial turns from 100% to 29% agentic, and the next run's tokens fall from 412k to 118k
    resetIndex();
    const VW = 1620,
      VH = 648;
    // illustrative numbers, kept consistent: 34 agent turns, 24 only gather data (audit: int((1 - 10/34) * 100) = 70%)
    const TURNS = 34,
      FETCH = 24,
      TOK0 = 412,
      TOK1 = 118,
      AG0 = 100,
      AG1 = 29,
      BW = 440,
      AW = Math.round((BW * TOK1) / TOK0);
    const RUNS = ["#1801", "#1802", "#1803", "#1828", "#1829", "#1830"];
    // the prompt, line by line: [prompt line, command it always became, moves to steps:, prompt line once data is pre-fetched]
    const PLAN = [
      ["“list yesterday’s merged PRs”", "gh pr list --state merged", 1],
      ["“fetch each one’s title and changes”", "gh pr view $N --json title,files", 1],
      ["“group them by label”", "jq 'group_by(.labels[0])'", 1],
      ["“list each area’s PRs by size”", "jq -f areas.jq > areas.json", 1],
      ["“read the diffs, pick highlights”", "", 0, "“read areas.json, pick highlights”"],
      ["“post the summary as a discussion”", "", 0],
    ];
    const FINDS = [
      ["dto-f1", "⚠ Partially Reducible To Deterministic"],
      ["dto-f2", "≈70% of turns only gather data"],
      ["dto-f3", "same calls · same order · 30/30 runs"],
    ];
    const rowY = r => 140 + r * 42,
      barX = j => 96 + j * 12,
      fetchH = j => 8 + ((j * 7) % 11),
      thinkH = (j, r) => 10 + ((j * 37 + r * 11) % 17),
      detY = i => 180 + i * 38,
      agY = i => 396 + i * 38,
      agMY = i => 480 + i * 38;
    let g = svgElement("defs", {}, ...deckChildren(aw.arrow("dtoG", "#d29922"), aw.arrow("dtoB", "#4493f8")));
    g = [
      g,
      aw.lanes(
        [
          [0, 560, "RUN HISTORY"],
          [560, 1100, "WORKFLOW"],
          [1100, VW, "NEXT RUN"],
        ],
        { id: "dtoLane", width: VW, height: VH }
      ),
    ];
    g = [g, svgElement("path", { class: "fm-wire", id: "dtoW0", d: "M544 520 C 570 520, 564 220, 590 220", stroke: "#d29922", "marker-end": "url(#dtoG)" })];
    g = [g, svgElement("path", { class: "fm-wire b", id: "dtoW1", d: "M1068 220 C 1096 220, 1092 280, 1118 280", "marker-end": "url(#dtoB)" })];
    // history: one bar per agent turn; the data-gathering turns have the same shape in every run, the reasoning does not
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "sfl-box", id: "dtoHist" })),
        svgElement("rect", { class: "sfl-card", x: "16", y: "76", width: "528", height: "334", rx: "12" }),
        svgElement("text", { class: "sfl-title", x: "32", y: "104" }, "daily-pr-summary · 6 of 30 runs"),
        svgElement("g", { class: "dto-tag" }, svgElement("rect", { x: "400", y: "86", width: "128", height: "26", rx: "13" }), svgElement("text", { x: "464", y: "104" }, "ILLUSTRATIVE")),
      ],
    ];
    g = [g, svgElement("rect", { class: "dto-band", id: "dtoBand", x: "88", y: "116", width: "300", height: "250", rx: "8" })];
    RUNS.forEach((id, r) => {
      const y = rowY(r);
      g = [g, svgElement("text", { class: "dto-id", x: "30", y: String(y + 8) }, id)];
      for (let j = 0; j < TURNS; j++) {
        const ht = j < FETCH ? fetchH(j) : thinkH(j, r);
        g = [g, svgElement("rect", { class: "dto-b", "data-j": String(j), x: String(barX(j)), y: String(y + 10 - ht), width: "8", height: String(ht), rx: "1.5" })];
      }
    });
    g = [g, svgElement("text", { class: "dto-lab dto-pop", id: "dtoL0", x: "298", y: "394", fill: "#c297ff" }, "34 agent turns per run · all agentic")];
    g = [g, svgElement("text", { class: "dto-lab dto-pop", id: "dtoL1", x: "238", y: "394", fill: "#e3b341" }, "same 24 calls · every run")];
    g = [g, [svgElement("text", { class: "dto-lab dto-pop", id: "dtoL2", x: "446", y: "394", fill: "#c297ff" }, "reasoning"), endGroup]];
    // audit reads the history and names the pattern
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "dto-pop", id: "dtoAuditP" })),
        startGroup(svgElement("g", { class: "sfl-box", id: "dtoAudit" })),
        svgElement("rect", { class: "sfl-card", x: "16", y: "426", width: "528", height: "206", rx: "12" }),
        svgElement("text", { class: "sfl-title", x: "32", y: "454" }, "gh aw audit · 30 runs"),
      ],
    ];
    FINDS.forEach(([c, t], i) => (g = [g, svgElement("text", { class: String(c) + " dto-pop", id: "dtoF" + String(i), x: "32", y: String(500 + i * 40) }, t)]));
    g = [g, [svgElement("text", { class: "dto-f3 dto-pop", id: "dtoF3", x: "32", y: "612", fill: "#79c0ff" }, "→ move data fetching to steps:"), endGroup, endGroup]];
    // the workflow: deterministic steps: on top, the agent's prompt below
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "sfl-box", id: "dtoWf" })),
        svgElement("rect", { class: "sfl-card", x: "576", y: "76", width: "508", height: "556", rx: "12" }),
        svgElement("text", { class: "sfl-title", x: "592", y: "104" }, "daily-pr-summary.md"),
      ],
    ];
    g = [g, svgElement("g", { class: "dto-sec det", id: "dtoDet" }, svgElement("rect", { x: "592", y: "120", width: "476", height: "200", rx: "10" }), svgElement("text", { x: "608", y: "144" }, "steps: · deterministic · 0 tokens"))];
    g = [
      g,
      svgElement("g", { class: "dto-sec ag", id: "dtoAg" }, svgElement("rect", { x: "592", y: "336", width: "476", height: "282", rx: "10" }), svgElement("text", { id: "dtoAgT", x: "608", y: "360" }, "prompt · agent runs every line")),
    ];
    // the file steps: leave for the agent
    g = [
      g,
      svgElement(
        "g",
        { class: "dto-file", id: "dtoFile" },
        svgElement("rect", { x: "606", y: "378", width: "448", height: "62", rx: "8" }),
        svgElement("text", { class: "fp", x: "620", y: "402" }, "/tmp/gh-aw/agent/areas.json"),
        svgElement("text", { class: "tg", x: "1042", y: "401" }, "FILE"),
        svgElement("text", { class: "fj", x: "620", y: "428" }, '{"cli": [{"pr": 1912, "title": "…"}, …], …}')
      ),
    ];
    PLAN.forEach(([p, c], i) => {
      g = [
        g,
        svgElement(
          "g",
          { class: "dto-row", id: "dtoP" + String(i), style: "transform: translate(0px, " + String(agY(i)) + "px)" },
          svgElement("rect", { x: "606", y: "-20", width: "448", height: "32", rx: "6" }),
          svgElement("text", { class: "p", x: "620", y: "2" }, p),
          svgElement("text", { class: "c", x: "620", y: "2" }, c),
          svgElement("text", { class: "tg", x: "1042", y: "1" }, "AGENT")
        ),
      ];
    });
    g = [g, endGroup];
    // the next run: same inputs, fewer tokens, on one shared scale from zero
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "sfl-box", id: "dtoRes" })),
        svgElement("rect", { class: "sfl-card", x: "1116", y: "76", width: "488", height: "556", rx: "12" }),
        svgElement("text", { class: "sfl-title", x: "1132", y: "104" }, "tokens per run"),
      ],
    ];
    g = [g, svgElement("g", { class: "dto-tag" }, svgElement("rect", { x: "1462", y: "86", width: "128", height: "26", rx: "13" }), svgElement("text", { x: "1526", y: "104" }, "ILLUSTRATIVE"))];
    g = [g, [svgElement("text", { class: "dto-mlab", x: "1136", y: "160" }, "before · every line agentic"), svgElement("text", { class: "dto-mv", x: "1584", y: "160", "text-anchor": "end" }, TOK0, "k")]];
    g = [g, svgElement("rect", { x: "1136", y: "174", width: String(BW), height: "30", rx: "6", fill: "#8957e5" })];
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "dto-pop", id: "dtoAfterRow" })),
        svgElement("text", { class: "dto-mlab", x: "1136", y: "256" }, "after · steps: + agent"),
        svgElement("text", { class: "dto-q", id: "dtoAfterV", x: "1584", y: "256", "text-anchor": "end" }, "?"),
      ],
    ];
    g = [g, svgElement("rect", { x: "1136", y: "270", width: String(BW), height: "30", rx: "6", fill: "#ffffff0d" })];
    g = [g, svgElement("rect", { class: "dto-pop", id: "dtoSaved", x: String(1136 + AW), y: "270", width: String(BW - AW), height: "30", rx: "6", fill: "#d2992214", stroke: "#d29922", "stroke-width": "2", "stroke-dasharray": "6 5" })];
    g = [g, [svgElement("rect", { id: "dtoAfter", x: "1136", y: "270", width: "0", height: "30", rx: "6", fill: "#8957e5" }), endGroup]];
    g = [
      g,
      [startGroup(svgElement("g", { class: "dto-pop", id: "dtoPeak" })), svgElement("text", { class: "dto-pk", x: "1360", y: "440" }, "−71%"), svgElement("text", { class: "dto-pc", x: "1360", y: "482" }, "fewer tokens · same inputs")],
    ];
    g = [g, [svgElement("text", { class: "dto-turns", x: "1360", y: "560" }, "34 → 10 agent turns"), endGroup, endGroup]];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg ao-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    // dial: share of each run that is still agentic, 100% (left) to fully deterministic (right)
    const DX = 310,
      DY = 168,
      DR = 150,
      rot = v => `rotate(${(-180 * v) / 100} ${DX} ${DY})`;
    let dg = svgElement(
      "defs",
      {},
      svgElement(
        "linearGradient",
        { id: "dtoDialG", gradientUnits: "userSpaceOnUse", x1: String(DX - DR), y1: "0", x2: String(DX + DR), y2: "0" },
        svgElement("stop", { offset: "0", "stop-color": "#ab7df8" }),
        svgElement("stop", { offset: "1", "stop-color": "#4493f8" })
      )
    );
    dg = [dg, svgElement("path", { d: "M" + String(DX - DR) + " " + String(DY) + " A" + String(DR) + " " + String(DR) + " 0 0 1 " + String(DX + DR) + " " + String(DY), fill: "none", stroke: "url(#dtoDialG)", "stroke-width": "22" })];
    for (let k = 0; k <= 10; k++) {
      const a = Math.PI * (k / 10),
        mj = k % 5 === 0,
        r0 = DR - 11,
        r1 = DR + (mj ? 11 : 4);
      dg = [dg, svgElement("line", { class: "tk" + String(mj ? " mj" : ""), x1: String(DX + r0 * Math.cos(a)), y1: String(DY - r0 * Math.sin(a)), x2: String(DX + r1 * Math.cos(a)), y2: String(DY - r1 * Math.sin(a)) })];
    }
    dg = [dg, svgElement("line", { class: "gh", id: "dtoGhost", x1: String(DX), y1: String(DY), x2: String(DX + DR - 20), y2: String(DY), stroke: "#c297ff", "stroke-width": "4", "stroke-dasharray": "6 6", transform: String(rot(AG0)) })];
    dg = [
      dg,
      [
        svgElement("line", { id: "dtoNeedle", x1: String(DX), y1: String(DY), x2: String(DX + DR - 20), y2: String(DY), stroke: "#f0f6fc", "stroke-width": "5", "stroke-linecap": "round", transform: String(rot(AG0)) }),
        svgElement("circle", { cx: String(DX), cy: String(DY), r: "11", fill: "#f0f6fc" }),
        svgElement("circle", { cx: String(DX), cy: String(DY), r: "4", fill: "#0d1117" }),
      ],
    ];
    dg = [dg, [svgElement("text", { class: "end", x: String(DX - DR), y: String(DY + 34), fill: "#c297ff" }, "100% AGENTIC"), svgElement("text", { class: "sub", x: String(DX - DR), y: String(DY + 54) }, "the prompt does it all")]];
    dg = [dg, [svgElement("text", { class: "end", x: String(DX + DR), y: String(DY + 34), fill: "#79c0ff" }, "DETERMINISTIC"), svgElement("text", { class: "sub", x: String(DX + DR), y: String(DY + 54) }, "steps: only · 0 tokens")]];
    dg = [dg, [svgElement("text", { class: "rv", id: "dtoDialV", x: String(DX), y: String(DY + 56) }, AG0, "%"), svgElement("text", { class: "rl", x: String(DX), y: String(DY + 78) }, "AGENTIC")]];
    const dial = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    dial.setAttribute("class", "dto-dial");
    dial.setAttribute("viewBox", "0 0 620 250");
    dial.setAttribute("role", "img");
    dial.setAttribute("aria-label", "Dial from 100% agentic to deterministic");
    dial.replaceChildren(...deckChildren(dg));
    const $ = id => svg.querySelector("#" + id);
    const bars = [...svg.querySelectorAll(".dto-b")].map(el => ({ el, j: +el.dataset.j }));
    const ease = aw.ease,
      clamp = x => Math.max(0, Math.min(1, x)),
      at = (e, [s, d]) => clamp((e - s) / d);
    // beats: 0 the history, 1 audit flags the repeated prefix, 2 it moves into steps:, 3 the next run (the Peak)
    const B = [0, 2600, 6000, 9800],
      END = 11400,
      LOOP = END + 6000,
      SETTLED = [B[1] - 200, B[2] - 200, B[3] - 200, END];
    const SCAN = [300, 2000],
      SWEEP = [2700, 900],
      FIND = [3800, 4250, 4700, 5150],
      MOVE = [6000, 2000],
      ASK = 8200,
      GROW = [9900, 1200];
    const DESC = [
      "Six of thirty illustrative runs of a daily PR summary: 34 agent turns each, every prompt line run by the agent. The dial reads 100% agentic; a run costs 412k tokens.",
      "The first 24 turns are the same data-gathering calls in every run. gh aw audit flags the workflow as Partially Reducible To Deterministic: about 70% of turns only gather data.",
      "Four prompt lines become commands in steps: that write /tmp/gh-aw/agent/areas.json; the prompt keeps only the judgement, and the dial turns from 100% to 29% agentic.",
      "The next run: tokens fall from 412k to 118k, 71% fewer with the same PR data reaching the agent, and agent turns from 34 to 10. All numbers are illustrative.",
    ];
    const setDial = v => {
      dial.querySelector("#dtoNeedle").setAttribute("transform", rot(v));
      dial.querySelector("#dtoDialV").textContent = `${Math.round(v)}%`;
    };
    const place = moved => {
      let a = 0,
        d = 0;
      PLAN.forEach(([p, , det, alt], i) => {
        const row = $("dtoP" + i),
          y = moved && det ? detY(d++) : moved ? agMY(a++) : agY(i);
        row.style.transform = `translate(0px, ${y}px)`;
        row.classList.toggle("det", moved && !!det);
        row.querySelector(".tg").textContent = moved && det ? "STEPS:" : "AGENT";
        if (alt) row.querySelector(".p").textContent = moved ? alt : p;
      });
      $("dtoAgT").textContent = moved ? "prompt · agent reasons only" : "prompt · agent runs every line";
      $("dtoFile").classList.toggle("on", moved);
    };
    const on = (el, cls, v) => el.classList.toggle(cls, !!v);
    let s0 = 0,
      fadeAt = 0,
      loops = 0,
      shown = {};
    const render = (e0, quiet) => {
      const beat = B.filter(b => b <= Math.max(0, e0)).length - 1,
        e = CracktroDeck.reducedMotion() ? SETTLED[beat] : Math.max(0, e0);
      // scan the history column by column, then sweep the repeated prefix amber in every run at once
      const cols = Math.ceil(at(e, SCAN) * TURNS),
        rep = Math.ceil(at(e, SWEEP) * FETCH);
      if (cols !== shown.cols || rep !== shown.rep) {
        shown.cols = cols;
        shown.rep = rep;
        bars.forEach(b => {
          on(b.el, "seen", b.j < cols);
          on(b.el, "rep", b.j < rep);
        });
      }
      on($("dtoL0"), "on", cols >= TURNS && e < SWEEP[0]);
      on($("dtoL1"), "on", e >= SWEEP[0]);
      on($("dtoL2"), "on", e >= SWEEP[0]);
      on($("dtoBand"), "on", rep >= FETCH);
      on($("dtoAuditP"), "on", e >= FIND[0] - 200);
      FIND.forEach((t, i) => on($("dtoF" + i), "on", e >= t));
      const moved = e >= MOVE[0];
      PLAN.forEach(([, det], i) => on($("dtoP" + i), "hot", det && e >= FIND[3] && !moved));
      on($("dtoW0"), "hot", e >= FIND[3]);
      if (moved !== shown.moved) {
        shown.moved = moved;
        place(moved);
      }
      setDial(AG0 - (AG0 - AG1) * ease(at(e, MOVE)));
      on(dial.querySelector("#dtoGhost"), "on", moved);
      on($("dtoDet"), "on", moved);
      on($("dtoAg"), "on", moved);
      on($("dtoAfterRow"), "on", e >= ASK);
      on($("dtoW1"), "hot", e >= ASK);
      // the after bar grows from zero on the same scale as the before bar; its label counts with it
      const k = ease(at(e, GROW)),
        v = $("dtoAfterV");
      $("dtoAfter").setAttribute("width", (AW * k).toFixed(1));
      v.textContent = e < GROW[0] ? "?" : `${Math.round(TOK1 * k)}k`;
      v.setAttribute("class", e < GROW[0] ? "dto-q" : "dto-mv");
      const peak = e >= GROW[0] + GROW[1];
      on($("dtoSaved"), "on", peak);
      on($("dtoPeak"), "on", peak);
      // one lane and one card in focus per beat
      const focus = [["dtoHist"], ["dtoHist", "dtoAudit"], ["dtoWf"], ["dtoRes"]][beat];
      ["dtoHist", "dtoAudit", "dtoWf", "dtoRes"].forEach(id => on($(id), "on", focus.includes(id)));
      [0, 1, 2].forEach(i => on($("dtoLane" + i), "on", i === [0, 0, 1, 2][beat]));
      if (beat !== shown.beat) {
        if (!quiet && shown.beat !== undefined && beat > shown.beat) [null, () => sfx.key(), () => sfx.compile(), () => sfx.pop(7)][beat]();
        shown.beat = beat;
        svg.setAttribute("aria-label", DESC[beat]);
      }
    };
    // shows the story at T ms at once, its clock then running from there
    const seek = (T, now) => {
      s0 = now - T;
      fadeAt = 0;
      shown = {};
      sec.classList.remove("dto-out");
      sec.classList.add("dto-snap");
      render(T, true);
      void sec.offsetWidth;
      sec.classList.remove("dto-snap");
    };
    // Show evidence: a real deterministic data step, placed left of the dial (the top-right slot would cover its arc)
    const evb = CracktroDeck.evidence({
      kind: "yaml",
      title: "A real deterministic data step",
      file: ".github/workflows/workflow-health-manager.md",
      first: 42,
      lines: [
        "steps:",
        "  - name: Build Inventory",
        "    env:",
        "      GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}",
        "    run: |",
        "      set -euo pipefail",
        "      mkdir -p /tmp/gh-aw/agent",
        "      # Run compilation validation and capture output",
        "      gh aw compile --validate > /tmp/gh-aw/agent/compile-validate.txt 2>&1 || true",
      ],
      mark: [42, 50],
      note: "A plain step runs gh aw compile --validate once and writes the result to a file, and the prompt tells the agent to read that file instead of re-running it.",
      href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/workflow-health-manager.md?plain=1#L42-L50",
    });
    evb.classList.add("dto-evb");
    const sec = h(
      "section",
      { class: "slide dto" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Deterministic ops · gh aw audit → steps:"), h("h2", {}, letters("Move repeated fetches"), h("br"), letters("out of the prompt, into steps:", "l-grad"))),
      dial,
      evb,
      svg
    );
    svg.setAttribute("role", "img");
    return {
      id: "deterministic-ops",
      group: "cost",
      notes:
        "What: Illustrative and synthetic throughout. Each bar is one agent turn of a daily PR summary; the first 24 turns are the same data-gathering calls in every run. gh aw audit flags this as Partially Reducible To Deterministic (about 70% of turns only gather data). Those four prompt lines become commands in steps: that write /tmp/gh-aw/agent/areas.json, the prompt keeps the judgement, the dial turns from 100% to 29% agentic and the next run drops from 412k to 118k tokens.\nWhy: Data gathering that never changes needs no model; steps cost no tokens and always give the same answer.\nWhen: Start agentic, then turn the dial wherever run history shows the work is always the same.",
      enter(dir) {
        loops = 0;
        // forward: from the start, once the slide has slid in; back from the next slide: the outcome
        if (dir < 0) seek(END, CracktroDeck.now());
        else seek(0, CracktroDeck.now() + 600);
      },
      steps() {
        const e = Math.max(0, CracktroDeck.now() - s0);
        return [B.filter(b => b <= e + 300).length - 1, B.length - 1];
      },
      describe: step => DESC[step],
      onNext() {
        const now = CracktroDeck.now(),
          e = Math.max(0, now - s0),
          next = B.find(b => b > e + 300);
        if (next === undefined) return false;
        seek(next, now);
        return true;
      },
      onPrev() {
        const now = CracktroDeck.now(),
          e = now - s0;
        let k = B.length - 1;
        while (k > 0 && B[k] > e) k--;
        // back to the start of this beat, or to the previous beat when this one has only just begun
        const to = e - B[k] > 1500 ? B[k] : B[k - 1];
        if (to === undefined) return false;
        seek(to, now);
        return true;
      },
      still() {
        seek(END, CracktroDeck.now());
      },
      tick(t) {
        const e = t - s0;
        // with motion off, or once the last allowed loop has played, the story rests on its final frame
        if (e < LOOP || CracktroDeck.reducedMotion() || loops + 1 >= CracktroDeck.animationLoops()) {
          render(e, false);
          return;
        }
        if (!fadeAt) {
          fadeAt = t;
          sec.classList.add("dto-out");
        } else if (t - fadeAt > 450) {
          loops++;
          seek(0, t + 400);
        }
      },
      el: sec,
    };
  },
});
