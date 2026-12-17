window.CracktroDeck.slide({
  id: "agents-trigger-agents",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, slideEngines, startGroup, svgElement }) => {
    // Agents Trigger Agents: a triage agent dispatches a fix agent through the dispatch-workflow safe output with typed inputs, the fix run's completion triggers a verify agent through workflow_run, and each agent works inside its own run boundary
    const AG = slideEngines[19];
    resetIndex();
    const VW = 1620,
      VH = 620;
    const ico = aw.icon;
    let g = svgElement("defs", {}, ...deckChildren(aw.arrow("attP", "#ab7df8")));
    // [x, run, agent, trigger, what it does, safe output]
    const RUNS = [
      [0, "RUN 301", "TRIAGE AGENT", "on: issues opened", "classify #88", "dispatch_workflow"],
      [590, "RUN 302", "FIX AGENT", "on: workflow_dispatch", "patch the flaky test", "create_pull_request"],
      [1180, "RUN 303", "VERIFY AGENT", "on: workflow_run", "re-check PR #91", "add_comment"],
    ];
    RUNS.forEach(([x, run, name, on, act, out], i) => {
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "sfl-box att-run", id: "attR" + String(i) })),
          svgElement("rect", { class: "att-edge", x: String(x), y: "170", width: "440", height: "270", rx: "18" }),
          svgElement("rect", { class: "sfl-card", x: String(x + 14), y: "196", width: "412", height: "230", rx: "14" }),
        ],
      ];
      g = [g, svgElement("text", { class: "att-tag", x: String(x + 16), y: "160" }, run, " · own job · own token · own firewall")];
      g = [g, [aw.badge({ x: x + 62, y: 244, r: 26, engine: AG }), svgElement("text", { class: "aex-t", x: String(x + 102), y: "252" }, name)]];
      g = [g, svgElement("g", { class: "aex-row", id: "attR" + String(i) + "a" }, svgElement("text", { class: "aex-c k", x: String(x + 34), y: "306" }, on))];
      g = [g, svgElement("g", { class: "aex-row", id: "attR" + String(i) + "b" }, svgElement("text", { class: "aex-c", x: String(x + 34), y: "338" }, act))];
      g = [
        g,
        svgElement(
          "g",
          { class: "aex-chip", id: "attR" + String(i) + "c", style: "--c:#79c0ff" },
          svgElement("rect", { x: String(x + 34), y: "358", width: "300", height: "44", rx: "10" }),
          svgElement("text", { class: "aex-c", x: String(x + 50), y: "386" }, out)
        ),
      ];
      g = [g, [svgElement("text", { class: "aex-st", id: "attR" + String(i) + "s", x: String(x + 412), y: "386", "text-anchor": "end" }), endGroup]];
    });
    // hand-offs between the runs: typed inputs forward, a completion signal next
    const HAND = [
      ["attH0", 515, "TYPED INPUTS", ["issue: 88", "tracker_id: t-7", "hint: retry race"]],
      ["attH1", 1105, "COMPLETION SIGNAL", ["workflow_run", "conclusion: success", "artifact = data"]],
    ];
    HAND.forEach(([id, cx, t, lines]) => {
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "aex-chip", id: String(id), style: "--c:#ab7df8" })),
          svgElement("rect", { x: String(cx - 150), y: "0", width: "300", height: "130", rx: "14" }),
          svgElement("text", { class: "sfl-title", x: String(cx - 132), y: "30" }, t),
        ],
      ];
      lines.forEach((l, j) => (g = [g, svgElement("text", { class: "aex-c", x: String(cx - 132), y: String(62 + j * 26) }, l)]));
      g = [g, endGroup];
    });
    // the safe-output configuration that authorizes the dispatch
    const SO = [
      [0, "safe-outputs:", " k"],
      [1, "dispatch-workflow:", ""],
      [2, "workflows: [fix-agent]", ""],
      [2, "max: 1", ""],
    ];
    g = [g, [startGroup(svgElement("g", { class: "sfl-box on", id: "attS" })), svgElement("rect", { class: "sfl-card", x: "0", y: "474", width: "1620", height: "140", rx: "14" })]];
    SO.forEach(([ind, t, c], i) => (g = [g, svgElement("text", { class: "aex-c" + String(c), x: String(24 + ind * 22), y: String(506 + i * 26) }, t)]));
    g = [g, [svgElement("text", { class: "aex-c", x: "560", y: "510" }, "allowlisted target · validated at compile time"), svgElement("text", { class: "aex-c", x: "560", y: "540" }, "each dispatch is a new run with its own boundary")]];
    g = [
      g,
      [
        svgElement("text", { class: "aex-c", x: "560", y: "570" }, "results pass as structured data, never as instructions"),
        svgElement("text", { class: "aex-d", x: "1600", y: "598", "text-anchor": "end" }, "call-workflow: compile-time fan-out inside one run"),
        endGroup,
      ],
    ];
    const WIRES = [
      ["attW0", "M440 305 L590 305"],
      ["attW1", "M1030 305 L1180 305"],
    ];
    for (const [id, d] of WIRES) g = [g, svgElement("path", { class: "fm-wire p", id: String(id), d: String(d), "marker-end": "url(#attP)" })];
    g = [g, svgElement("circle", { class: "fm-dot att-dot", r: "8", fill: "#ab7df8" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg aex-svg att-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".att-dot");
    const ease = aw.ease;
    const setT = (id, t, c = "") => {
      const x = $(id);
      x.textContent = t;
      x.setAttribute("class", "aex-st" + (c ? " " + c : ""));
    };
    // each run: [start, trigger row, action row, safe output, done]
    const T = i => 600 + i * 4200;
    const FLY = [
      ["attW0", T(0) + 2700, T(1) - 200, "attH0"],
      ["attW1", T(1) + 2700, T(2) - 200, "attH1"],
    ];
    const CYC = T(3) + 2000;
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
      svg.querySelectorAll(".on, .done").forEach(x => x.classList.remove("on", "done"));
      $("attS").classList.add("on");
      RUNS.forEach((_, i) => setT(`attR${i}s`, ""));
      dot.style.opacity = 0;
    };
    return {
      group: "engineering",
      evidence: {
        kind: "yaml",
        title: "A real dispatch to a worker agent",
        file: ".github/workflows/code-scanning-dispatcher.md",
        first: 45,
        lines: ["safe-outputs:", "  github-token: ${{ secrets.GITHUB_TOKEN }}", "  dispatch-workflow:", "    workflows: [code-scanning-fixer-worker]", "    target-ref: ${{ github.event.repository.default_branch }}", "    max: 1"],
        mark: [47, 48],
        note: "The dispatcher agent may start one code-scanning-fixer-worker run on the default branch through the dispatch-workflow safe output.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/code-scanning-dispatcher.md?plain=1#L45-L50",
      },
      notes:
        "What: An illustrative chain with synthetic numbers. A triage agent requests a fix through the dispatch_workflow safe output; the target is allowlisted, dispatches are capped, and a trusted job makes the call with typed inputs. The fix agent runs separately with its own token, permissions and firewall, and its completion lets a verify agent proceed.\nWhy: Small agents with narrow permissions are easier to secure and audit than one doing everything. Upstream data is untrusted, never instructions.\nWhen: Chain agents when steps need different permissions or models; use call-workflow to fan out within one run.",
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
        for (let i = 0; i < 3; i++) {
          const a = T(i);
          if (u >= a)
            fire("r" + i, () => {
              $("attR" + i).classList.add("on");
              $(`attR${i}a`).classList.add("on");
              setT(`attR${i}s`, "running", "b");
              sfx.pop(i);
            });
          if (u >= a + 900)
            fire("b" + i, () => {
              $(`attR${i}b`).classList.add("on");
              sfx.key(0.6);
            });
          if (u >= a + 1900)
            fire("c" + i, () => {
              $(`attR${i}c`).classList.add("on");
              sfx.key(0.8);
            });
          if (u >= a + 2500)
            fire("d" + i, () => {
              $("attR" + i).classList.add("done");
              setT(`attR${i}s`, "✓ done", "ok");
              if (i === 2) sfx.compile();
              else sfx.notify(false);
            });
        }
        svg.querySelectorAll(".fm-wire.hot").forEach(w => w.classList.remove("hot"));
        dot.style.opacity = 0;
        FLY.forEach(([wid, a, b, hid], k) => {
          if (u >= a - 400) fire("h" + k, () => $(hid).classList.add("on"));
          if (u >= a && u < b) {
            const p = $(wid),
              q = p.getPointAtLength(p.getTotalLength() * ease((u - a) / (b - a)));
            p.classList.add("hot");
            dot.style.opacity = 1;
            dot.setAttribute("cx", q.x);
            dot.setAttribute("cy", q.y);
          }
        });
      },
      el: h(
        "section",
        { class: "slide att" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "dispatch-workflow · typed inputs · workflow_run · call-workflow"), h("h2", {}, letters("Agents "), letters("Trigger Agents", "l-grad"))),
        svg,
        h("div", { class: "aex-foot" }, h("b", {}, "Hand off explicitly"), " · every agent in its own run, every dispatch through a safe output")
      ),
    };
  },
});
