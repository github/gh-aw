window.CracktroDeck.slide({
  id: "unified-agent-session",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, highlightSvg, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Unified Agent Session: every engine writes one record: aw_session.jsonl, one provenance-tagged, redacted event per line; audit, graders and agents each read the lines they need
    resetIndex();
    const ENGS = ["copilot", "claude", "codex", "pi"];
    // synthetic lines: [provenance component, event type, data (*** marks a redacted secret)]
    const LINES = [
      ["collector", "session.format", '{"version":1}'],
      ["workflow", "workflow.info", '{"engineId":"copilot","triggerType":"issues"}'],
      ["agent", "assistant.message", '{"content":"Triage the new issue."}'],
      ["agent", "tool.execution_start", '{"input":"GH_TOKEN=*** gh issue view 7"}'],
      ["mcp", "mcp.tool_call", '{"toolName":"issue_read","durationMs":212}'],
      ["firewall", "firewall.http_access", '{"host":"pypi.org","status":200}'],
      ["agent", "tool.execution_complete", '{"exitCode":0,"durationMs":1840}'],
      ["safe_output", "safe_output.result", '{"type":"add_labels","status":"success"}'],
    ];
    // readers, each lit on its own step: [name, command, illustrative output, lines read]
    const READERS = [
      ["Audit", "gh aw audit <run>", "→ run.obom.agbom.json", [1, 4, 5, 7]],
      ["Graders", "built-in · no model calls", "→ tool success 2/2", [3, 4, 6]],
      ["Agents", "MCP: logs · audit · audit-diff", "→ reads every line", [0, 1, 2, 3, 4, 5, 6, 7]],
    ];
    const N = 5,
      AN = 3, // the line the anatomy step opens
      rowY = i => 92 + i * 46,
      rdY = r => 20 + r * 196;
    const dataSvg = d => highlightSvg(d, /\*{3}/g, () => "sec");
    let g = [];
    READERS.forEach(([, , , rows], r) =>
      rows.forEach(i => {
        const y1 = rowY(i) - 6,
          y2 = rdY(r) + 84;
        g = [g, svgElement("path", { class: "uas-w", "data-r": String(r), d: "M1050 " + String(y1) + " C 1100 " + String(y1) + ", 1090 " + String(y2) + ", 1140 " + String(y2) })];
      })
    );
    g = [
      g,
      [
        svgElement("rect", { class: "uas-card", x: "0", y: "0", width: "1060", height: "600", rx: "14" }),
        svgElement("text", { class: "uas-ttl", x: "24", y: "38" }, "usage/aw_session.jsonl · 1 line = 1 event"),
        svgElement("text", { class: "uas-ill", x: "1036", y: "38" }, "ILLUSTRATIVE RUN"),
      ],
    ];
    LINES.forEach(([cp, ty, dt], i) => {
      const y = rowY(i),
        eng = cp === "agent" ? ENGS.map((a, j) => svgElement("g", { class: "uas-eng", "data-e": String(j) }, ...deckChildren(aw.badge({ x: 206, y: y - 6, r: 13, engine: a, size: 16, dy: 0 })))) : "";
      g = [
        g,
        svgElement(
          "g",
          { class: "uas-ln", "data-i": String(i) },
          ...deckChildren(
            svgElement("rect", { x: "10", y: String(y - 30), width: "1040", height: "42", rx: "6" }),
            svgElement("text", { class: "ix", x: "42", y: String(y) }, i),
            svgElement("text", { class: "cp", x: "58", y: String(y) }, cp),
            eng,
            svgElement("text", { class: "ty", x: "232", y: String(y) }, ty),
            svgElement("text", { class: "dt", x: "528", y: String(y) }, ...deckChildren(dataSvg(dt)))
          )
        ),
      ];
    });
    // step 1 pane: the same lines from any engine
    g = [g, [startGroup(svgElement("g", { class: "uas-pane", id: "uasEngs" })), svgElement("text", { class: "lbl", x: "24", y: "482" }, "SAME LINES · ANY ENGINE")]];
    ENGS.forEach((a, j) => {
      const x = 120 + j * 230;
      g = [
        g,
        [
          svgElement("circle", { class: "ring", "data-e": String(j), cx: String(x), cy: "532", r: "27" }),
          aw.badge({ x, y: 532, r: 22, engine: a }),
          svgElement("text", { class: "nm", "data-e": String(j), x: String(x), y: "584" }, aw.name(a)),
        ],
      ];
    });
    g = [g, endGroup];
    // step 2 pane: anatomy of one line
    g = [g, [startGroup(svgElement("g", { class: "uas-pane", id: "uasAnat" })), svgElement("text", { class: "lbl", x: "24", y: "482" }, "ONE LINE, LINE ", AN)]];
    g = [
      g,
      [
        svgElement("text", { x: "24", y: "526" }, '{"type":"tool.execution_start",'),
        svgElement("text", { x: "24", y: "562" }, '"data":{"input":"GH_TOKEN=', svgElement("tspan", { class: "sec" }, "***"), ' gh issue view 7"},'),
        svgElement("text", { x: "24", y: "592" }, '"provenance":{"component":"agent","phase":"agent","index":', AN, "}}"),
      ],
    ];
    g = [g, [svgElement("path", { class: "brk", d: "M690 508 v10 M690 513 h16" }), svgElement("text", { class: "lbl", x: "716", y: "520" }, "TYPE · what happened")]];
    g = [g, [svgElement("path", { class: "brk", d: "M690 550 v10 M690 555 h16" }), svgElement("text", { class: "lbl", x: "716", y: "562" }, "DATA · secret redacted")]];
    g = [g, [svgElement("path", { class: "brk", d: "M720 580 v10 M720 585 h16" }), svgElement("text", { class: "lbl", x: "746", y: "592" }, "PROVENANCE · its source"), endGroup]];
    READERS.forEach(([nm, cmd, out], r) => {
      const y = rdY(r);
      g = [
        g,
        svgElement(
          "g",
          { class: "uas-rd", "data-r": String(r) },
          svgElement("rect", { class: "uas-card", x: "1140", y: String(y), width: "560", height: "168", rx: "12" }),
          svgElement("text", { class: "nm", x: "1168", y: String(y + 50) }, nm),
          svgElement("text", { class: "cmd", x: "1168", y: String(y + 94) }, cmd),
          svgElement("text", { class: "out", x: "1168", y: String(y + 134) }, out)
        ),
      ];
    });
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "uas-svg");
    svg.setAttribute("viewBox", "0 0 1700 600");
    svg.setAttribute("role", "img");
    svg.setAttribute(
      "aria-label",
      "Illustrative usage/aw_session.jsonl: eight event lines, each tagged with its source (collector, workflow, agent, mcp, firewall, safe_output), one with a redacted token; the same lines come from Copilot, Claude, Codex or Pi. Audit reads the workflow, MCP, firewall and safe-output lines; graders read the tool lines; agents read every line."
    );
    svg.replaceChildren(...deckChildren(g));
    const all = sel => [...svg.querySelectorAll(sel)];
    const lines = all(".uas-ln"),
      engs = all(".uas-eng"),
      rings = all(".uas-pane .ring"),
      names = all(".uas-pane .nm"),
      wires = all(".uas-w"),
      rds = all(".uas-rd"),
      paneE = svg.querySelector("#uasEngs"),
      paneA = svg.querySelector("#uasAnat"),
      infoDt = lines[1].querySelector(".dt");
    const SAY = [
      "One run, one file: every source appends a line.",
      "Copilot, Claude, Codex or Pi: the same lines.",
      "Each line: what happened, from which source, secrets masked.",
      "Audit reads its lines into an agent bill of materials.",
      "Graders score their lines without calling a model.",
      "Can an agent read that record to fix itself?",
    ];
    const say = h("p", { class: "uas-say", "aria-live": "polite" }, SAY[0]);
    const el = h(
      "section",
      { class: "slide uas" },
      h(
        "div",
        { class: "slide-head" },
        h("div", { class: "kicker" }, "Unified agent session · one file per run", h("span", { class: "uas-tag" }, "ILLUSTRATIVE")),
        h("h2", { class: "uas-h" }, letters("Every engine writes "), letters("one record ", "l-grad"), h("br"), letters("that audit, graders and agents all read"))
      ),
      svg,
      say
    );
    const useEngine = j => {
      engs.forEach(x => x.classList.toggle("on", +x.dataset.e === j));
      rings.forEach(x => x.classList.toggle("on", +x.dataset.e === j));
      names.forEach(x => x.classList.toggle("on", +x.dataset.e === j));
      infoDt.textContent = `{"engineId":"${ENGS[j]}","triggerType":"issues"}`;
    };
    const HOLD = [4600, 4400, 4400, 3600, 3600],
      ROW0 = 400,
      ROW = 320,
      SPIN = 900;
    let step = 0,
      at = 0,
      now = 0,
      auto = true,
      shown = 0,
      eng = 0,
      instant = false;
    const showRows = n => {
      shown = n;
      lines.forEach((l, i) => l.classList.toggle("in", i < n));
    };
    const go = (s, quiet) => {
      step = s;
      at = now;
      const r = s - 3;
      if (s > 0 || instant) showRows(LINES.length);
      if (s !== 1) useEngine(0);
      paneE.classList.toggle("on", s === 1);
      paneA.classList.toggle("on", s === 2);
      const reads = r >= 0 ? READERS[r][3] : null;
      lines.forEach((l, i) => {
        l.classList.toggle("hot", s === 2 ? i === AN : !!reads && reads.includes(i) && r < 2);
        l.classList.toggle("dim", (s === 2 && i !== AN) || (!!reads && !reads.includes(i)));
      });
      wires.forEach(w => w.classList.toggle("on", +w.dataset.r === r));
      rds.forEach((d, k) => (d.classList.toggle("in", s >= 3), d.classList.toggle("on", k === r)));
      say.textContent = SAY[s];
      el.classList.toggle("fin", s === N);
      if (quiet) return;
      if (s === N) sfx.notify(false);
      else if (s) sfx.pop(Math.min(12, s * 2));
    };
    return {
      id: "unified-agent-session",
      group: "engineering",
      experimental: "graders",
      key: "uas",
      notes:
        "What: Illustrative, synthetic run. The unified agent session (UAS) is one JSON Lines file per run, usage/aw_session.jsonl: a format header, then time-ordered events from the engine, the Model Context Protocol (MCP) gateway, the Agent Workflow Firewall (AWF), safe outputs and workflow jobs. Each line carries a type, its essential data and a provenance tag naming its source; registered secrets are redacted before the file is written. Copilot, Claude, Codex, Pi and other engines map to the same event vocabulary.\nWhy: One record serves every reader. gh aw audit turns it into an OWASP Agent Control Standard (ACS) agent bill of materials (AgBOM) linked to the compiled software bill of materials (SBOM); experimental built-in graders score it without model calls; audit --search finds evidence in it; agents read it through the agentic-workflows MCP server's logs, audit and audit-diff tools.\nWhen: Open it whenever you audit, grade, search or compare runs, whichever engine ran them.",
      enter(dir) {
        now = 0;
        auto = dir > 0;
        instant = dir < 0 || CracktroDeck.reducedMotion();
        showRows(instant ? LINES.length : 0);
        eng = 0;
        go(dir < 0 ? N : 0, true);
      },
      steps: () => [step, N],
      onNext() {
        auto = false;
        if (step >= N) return false;
        go(step + 1);
        return true;
      },
      onPrev() {
        auto = false;
        if (step <= 0) return false;
        go(step - 1);
        return true;
      },
      still() {
        instant = true;
        go(N, true);
      },
      tick(t) {
        if (!now) at = t;
        now = t;
        const e = t - at;
        if (step === 0 && shown < LINES.length) {
          const n = Math.max(0, Math.min(LINES.length, Math.floor((e - ROW0) / ROW) + 1));
          if (n > shown) (showRows(n), sfx.key());
        }
        if (step === 1 && !CracktroDeck.reducedMotion()) {
          const j = Math.floor(e / SPIN) % ENGS.length;
          if (j !== eng) ((eng = j), useEngine(j), sfx.pop(4 + j));
        }
        if (auto && step < N && e > HOLD[step]) go(step + 1);
      },
      el,
    };
  },
});
