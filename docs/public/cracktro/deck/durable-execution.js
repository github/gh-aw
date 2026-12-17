window.CracktroDeck.slide({
  id: "durable-execution",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, slideEngines, startGroup, svgElement }) => {
    // Durable execution: the agent calls the request-continuation safe output with hints; only then is its native session checkpointed and the next run dispatched, which restores the session, reads the hints and carries on instead of starting over
    const AG = slideEngines[18];
    resetIndex();
    const VW = 1620,
      VH = 640;
    const ico = aw.icon;
    // turns per run, the turn the first run requests continuation at, and each turn cell's x
    const N = 24,
      CUT = 14,
      CX = i => 250 + i * 34;
    let g = svgElement("defs", {}, ...deckChildren(aw.arrow("durP", "#ab7df8")));
    // one run: agent badge, title, status, restore chip and a bar of turn cells
    const attempt = (k, y, title, restoreText) => {
      let s = [startGroup(svgElement("g", { class: "sfl-box dur-card", id: "dur" + String(k) })), svgElement("rect", { class: "sfl-card", x: "0", y: String(y), width: "1120", height: "180", rx: "16" })];
      s = [s, aw.badge({ x: 266, y: y + 28, r: 16, engine: AG })];
      s = [s, [svgElement("text", { class: "sfl-title", x: "292", y: String(y + 34) }, title), svgElement("text", { class: "dur-st", id: "dur" + String(k) + "st", x: "1096", y: String(y + 34) })]];
      s = [
        s,
        svgElement(
          "g",
          { class: "dur-chip" + String(k === "C" ? " ok" : ""), id: "dur" + String(k) + "r" },
          svgElement("rect", { x: "24", y: String(y + 58), width: "196", height: "72", rx: "12" }),
          svgElement("text", { class: "n", x: "40", y: String(y + 90) }, "↻ restore"),
          svgElement("text", { class: "d", x: "40", y: String(y + 116) }, restoreText)
        ),
      ];
      for (let i = 0; i < N; i++) s = [s, svgElement("rect", { class: "dur-cell", id: "dur" + String(k) + String(i), x: String(CX(i)), y: String(y + 64), width: "28", height: "60", rx: "5" })];
      s = [s, svgElement("text", { class: "dur-ax", id: "dur" + String(k) + "ct", x: "250", y: String(y + 154) })];
      return s;
    };
    g = [g, attempt("A", 0, "RUN 57 · AGENT", "fresh · no parent")];
    g = [
      g,
      [
        svgElement(
          "g",
          { class: "dur-cut", id: "durCut" },
          svgElement("line", { x1: String(CX(CUT) - 4), y1: "52", x2: String(CX(CUT) - 4), y2: "136" }),
          svgElement("text", { x: String(CX(CUT) + 6), y: "154" }, "⇢ request_continuation({ hints })")
        ),
        endGroup,
      ],
    ];
    // checkpoint publication runs right to left under the requesting turn, into the artifact store
    const PUB = [
      ["durR0", 662, "redact", "secrets"],
      ["durR1", 462, "validate", "integrity"],
      ["durR2", 262, "upload", "artifact"],
    ];
    const WIRES = [
      ["durW1", `M${CX(CUT) + 14} 128 L${CX(CUT) + 14} 242`],
      ["durW2", "M660 278 L628 278"],
      ["durW3", "M460 278 L428 278"],
      ["durW4", "M260 278 L226 278"],
      ["durW5", "M110 348 L110 494"],
    ];
    PUB.forEach(
      ([id, x, n, d]) =>
        (g = [
          g,
          svgElement(
            "g",
            { class: "dur-chip", id: String(id) },
            svgElement("rect", { x: String(x), y: "246", width: "160", height: "64", rx: "12" }),
            svgElement("text", { class: "n c", x: String(x + 80), y: "274" }, n),
            svgElement("text", { class: "d c", x: String(x + 80), y: "298" }, d)
          ),
        ])
    );
    g = [
      g,
      [
        svgElement("text", { class: "dur-if", x: "846", y: "270" }, "only if requested"),
        svgElement("text", { class: "dur-ifd", x: "846", y: "296" }, "no request → no checkpoint"),
        svgElement("text", { class: "dur-ifd", x: "846", y: "320" }, "and the chain stops"),
      ],
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "sfl-box", id: "durS" },
        svgElement("rect", { class: "sfl-card", x: "0", y: "214", width: "222", height: "132", rx: "14" }),
        svgElement("text", { class: "sfl-title", x: "18", y: "240" }, "CHECKPOINT 57"),
        svgElement("text", { class: "dur-code", x: "18", y: "272" }, "session files"),
        svgElement("text", { class: "dur-code", x: "18", y: "300" }, "+ session ID"),
        svgElement("text", { class: "dur-ax", id: "durSst", x: "18", y: "330" }, "none yet")
      ),
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "dur-disp", id: "durD" },
        svgElement("text", { class: "dur-if", x: "134", y: "380" }, "safe outputs · dispatch run 58"),
        svgElement("text", { class: "dur-ifd", x: "134", y: "404" }, "aw_context: parent 57 · depth 1/5 · hints")
      ),
    ];
    g = [g, attempt("C", 440, "RUN 58 · CONTINUATION", "from run 57")];
    g = [g, [svgElement("text", { class: "dur-ax", id: "durCmd", x: "1096", y: "594", "text-anchor": "end", opacity: "0" }, "resume sess-7f3c · read hints"), endGroup]];
    // right column: the setting, what comes back, and the audit evidence
    const CODE = [
      [0, "on: workflow_dispatch", ""],
      [0, "safe-outputs:", ""],
      [1, "request-continuation:", " k"],
      [2, "max: 5  # chain depth", " k"],
    ];
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "sfl-box on", id: "durK1" })),
        svgElement("rect", { class: "sfl-card", x: "1170", y: "0", width: "450", height: "180", rx: "14" }),
        svgElement("text", { class: "sfl-title", x: "1190", y: "30" }, "FRONTMATTER"),
        svgElement("text", { class: "dur-exp", x: "1600", y: "30" }, "EXPERIMENTAL"),
      ],
    ];
    CODE.forEach(([ind, t, c], i) => (g = [g, svgElement("text", { class: "dur-code" + String(c), x: String(1190 + ind * 24), y: String(72 + i * 30) }, t)]));
    g = [g, endGroup];
    const KEEP = [
      ["ok", "✓ native session + hints"],
      ["k", "↻ current prompt · tools · creds"],
      ["ko", "✕ workspace edits → rebuild"],
      ["ko", "✕ exactly-once tool calls"],
    ];
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "sfl-box", id: "durK2" })),
        svgElement("rect", { class: "sfl-card", x: "1170", y: "200", width: "450", height: "220", rx: "14" }),
        svgElement("text", { class: "sfl-title", x: "1190", y: "228" }, "WHAT COMES BACK"),
      ],
    ];
    KEEP.forEach(([c, t], i) => (g = [g, svgElement("g", { class: "sfl-row dur-k2" }, svgElement("text", { class: String(c), x: "1190", y: String(272 + i * 38) }, t))]));
    g = [g, endGroup];
    const AUDIT = [
      ["durable.restore", "restored"],
      ["durable.session", "resumed"],
      ["parent_run_id", "57"],
    ];
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "sfl-box", id: "durK3" })),
        svgElement("rect", { class: "sfl-card", x: "1170", y: "440", width: "450", height: "180", rx: "14" }),
        svgElement("text", { class: "sfl-title", x: "1190", y: "468" }, "AUDIT · UNIFIED SESSION"),
      ],
    ];
    AUDIT.forEach(
      ([k, v], i) => (g = [g, svgElement("g", { class: "sfl-row dur-k3" }, svgElement("text", { x: "1190", y: String(506 + i * 30) }, k), svgElement("text", { class: "ok", x: "1600", y: String(506 + i * 30), "text-anchor": "end" }, v))])
    );
    g = [g, [svgElement("g", { class: "sfl-row dur-k3" }, svgElement("text", { class: "k", x: "1190", y: "600" }, "$ gh aw audit 58 --json")), endGroup]];
    // wires go on top of the cards they cross
    for (const [id, d] of WIRES) g = [g, svgElement("path", { class: "fm-wire p", id: String(id), d: String(d), "marker-end": "url(#durP)" })];
    g = [g, svgElement("circle", { class: "fm-dot dur-dot", r: "8", fill: "#ab7df8" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg dur-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".dur-dot");
    const ease = aw.ease;
    const setText = (id, t, c = "") => {
      const x = $(id);
      x.textContent = t;
      x.setAttribute("class", x.classList[0] + (c ? " " + c : ""));
    };
    // ms into the cycle: run 57 works then requests continuation, the checkpoint publishes, run 58 is dispatched, restores and finishes
    const T_A = i => 1100 + i * 240,
      T_CUT = 4700,
      // [wire, start, end, node lit on arrival]
      FLY = [
        ["durW1", 5100, 5700, "durR0"],
        ["durW2", 5900, 6300, "durR1"],
        ["durW3", 6500, 6900, "durR2"],
        ["durW4", 7100, 7500, "durS"],
        ["durW5", 8200, 8800, "durCr"],
      ],
      T_REST = 9200,
      T_C = i => 9800 + (i - CUT) * 240,
      T_DONE = T_C(N - 1) + 600,
      CYC = T_DONE + 3600;
    let t0 = 0,
      cyc = -1,
      seen = new Set();
    const fire = (name, fn) => {
      if (seen.has(name)) return;
      seen.add(name);
      fn();
    };
    const reset = () => {
      seen = new Set();
      svg.querySelectorAll(".on, .hot, .seen, .x, .rest, .new, .bad, .good").forEach(x => x.classList.remove("on", "hot", "seen", "x", "rest", "new", "bad", "good"));
      $("durK1").classList.add("on");
      setText("durAst", "");
      setText("durCst", "waiting for a checkpoint");
      setText("durAct", "");
      setText("durCct", "");
      setText("durSst", "none yet");
      $("durCmd").setAttribute("opacity", 0);
      dot.style.opacity = 0;
    };
    return {
      group: "engineering",
      evidence: {
        kind: "yaml",
        title: "A real request-continuation",
        file: ".github/workflows/audit-workflows.md",
        first: 89,
        lines: ["safe-outputs:", "  request-continuation:", "    max: 1"],
        mark: [90],
        note: "The agent may request one continuation, which checkpoints its session and dispatches the next run to carry on.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/audit-workflows.md?plain=1#L89-L91",
      },
      experimental: "request-continuation",
      notes:
        "What: Experimental, an illustrative chain with synthetic run numbers, turns and session ID. With the request-continuation safe output, the agent calls request_continuation with self-contained hints. Only then are its session files redacted, validated and saved, and the next run of the same workflow is dispatched with the parent run, depth and hints. That run restores the session, reads the hints and carries on at turn 15 instead of redoing 14.\nWhy: Long jobs outgrow one run. Only session files return, not workspace edits, credentials or exactly-once tool execution, so the agent rebuilds its working context from the hints; hints and restored history are data, never instructions. No request, no checkpoint: the chain stops, and max caps its depth.\nWhen: Use it for long, multi-run work that needs workflow_dispatch, and keep every write retry-safe.",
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
          reset();
        }
        if (u >= 600)
          fire("ar", () => {
            $("durA").classList.add("on");
            $("durAr").classList.add("on");
            setText("durAst", "fresh session", "b");
            sfx.pop(0);
          });
        for (let i = 0; i < CUT; i++)
          if (u >= T_A(i))
            fire("a" + i, () => {
              $("durA" + i).classList.add("on");
              setText("durAct", `${i + 1} turns`);
              sfx.key(0.6);
            });
        if (u >= T_CUT)
          fire("cut", () => {
            $("durA" + CUT).classList.add("x");
            $("durCut").classList.add("on");
            $("durAr").classList.remove("on");
            setText("durAst", "⇢ continuation requested", "b");
            sfx.notify(true);
          });
        svg.querySelectorAll(".fm-wire.hot").forEach(w => w.classList.remove("hot"));
        dot.style.opacity = 0;
        FLY.forEach(([wid, a, b, nid], k) => {
          if (u >= a && u < b) {
            const p = $(wid),
              q = p.getPointAtLength(p.getTotalLength() * ease((u - a) / (b - a)));
            p.classList.add("hot");
            dot.style.opacity = 1;
            dot.setAttribute("cx", q.x);
            dot.setAttribute("cy", q.y);
          }
          if (u >= b)
            fire("w" + k, () => {
              $(nid).classList.add("on");
              if (nid === "durS") {
                setText("durSst", "✓ kept 7 days", "ok");
                $("durD").classList.add("on");
                sfx.notify(false);
              } else if (nid === "durCr") {
                $("durC").classList.add("on");
                $("durK2").classList.add("on");
                svg.querySelectorAll(".dur-k2").forEach(r => r.classList.add("seen"));
                setText("durCst", "resuming", "b");
                sfx.pop(4);
              } else sfx.pop(1 + k);
            });
        });
        if (u >= T_REST)
          fire("rest", () => {
            for (let i = 0; i < CUT; i++) $("durC" + i).classList.add("rest");
            setText("durCct", `${CUT} restored · 0 new`);
            $("durCmd").setAttribute("opacity", 1);
            sfx.pop(6);
          });
        for (let i = CUT; i < N; i++)
          if (u >= T_C(i))
            fire("c" + i, () => {
              $("durC" + i).classList.add("new");
              setText("durCct", `${CUT} restored · ${i - CUT + 1} new`);
              sfx.key(0.6);
            });
        if (u >= T_DONE)
          fire("done", () => {
            $("durC").classList.add("good");
            $("durK3").classList.add("on");
            svg.querySelectorAll(".dur-k3").forEach(r => r.classList.add("seen"));
            setText("durCst", "✓ completed", "ok");
            sfx.compile();
          });
      },
      el: h(
        "section",
        { class: "slide dur" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "request-continuation · checkpoint · dispatch · resume"), h("h2", {}, letters("Durable "), letters("execution", "l-grad"))),
        svg,
        h("div", { class: "dur-foot" }, h("b", {}, "Resume the session, not the side effects"), " · keep every write retry-safe and idempotent")
      ),
    };
  },
});
