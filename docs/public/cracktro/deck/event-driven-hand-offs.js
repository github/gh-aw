window.CracktroDeck.slide({
  id: "event-driven-hand-offs",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, slideEngines, startGroup, svgElement }) => {
    // Event-driven Hand-offs: trigger → agent → output → human patterns, then the Repo Assist loop
    const AG = slideEngines[5];
    resetIndex();
    const ico = aw.icon;
    // Patterns: [name, trigger, colour, nodes, measured]; node = [kind (e event, a agent, h human), icon, label]
    // measured = [count, what, exemplar workflow, pattern total]: gh-aw, 15 Oct to 14 Nov 2026 (Actions runs, issue search,
    // workflow triggers in .github/workflows, smoke tests excluded)
    const HAP = [
      [
        "IssueOps",
        "on: issues opened",
        "#79c0ff",
        [
          ["e", "issue", "Issue opened"],
          ["a", AG, "Triage"],
          ["e", "comment", "Comment"],
          ["h", "person", "Maintainer"],
        ],
        ["366", "triage runs", "auto-triage-issues", "1 of 3 issue workflows"],
      ],
      [
        "DailyOps",
        "on: schedule",
        "#79c0ff",
        [
          ["e", "calendar", "Schedule"],
          ["a", AG, "Daily scan"],
          ["e", "issue", "Issue"],
        ],
        ["30", "issues · 16 done", "daily-cli-tools-tester", "1 of 194 scheduled"],
      ],
      [
        "ReviewOps",
        "on: ready for review",
        "#79c0ff",
        [
          ["e", "pr", "Ready for review"],
          ["a", AG, "Code review"],
          ["e", "comment", "Comments"],
          ["h", "person", "Maintainer"],
        ],
        ["906", "PRs reviewed", "pr-code-quality-reviewer", "1 of 8 review workflows"],
      ],
      [
        "LabelOps",
        "on: label added",
        "#79c0ff",
        [
          ["e", "tag", "Label added"],
          ["a", AG, "Investigate"],
          ["e", "comment", "Comment"],
          ["h", "person", "Maintainer"],
        ],
        ["9", "PRs labelled", "changeset", "1 of 6 label workflows"],
      ],
    ];
    const HVW = 1700,
      HVH = 625,
      HCX = [340, 630, 920, 1210],
      HPW = 210,
      HMX = 1456,
      HY = [130, 260, 390, 520];
    const hapSvgFor = () => {
      let g = svgElement("defs", {}, ...deckChildren("\n        ", aw.arrows("hapArr")));
      g = [g, [svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(HVW), height: "60", rx: "10" }), svgElement("text", { class: "fm-lane-t hap-lt", x: "24", y: "40" }, "PATTERN")]];
      ["TRIGGER", "AGENT", "OUTPUT", "HUMAN"].forEach((t, k) => {
        g = [g, svgElement("text", { class: "fm-lane-t", x: String(HCX[k] + HPW / 2 - 10), y: "40" }, t)];
      });
      g = [
        g,
        [
          svgElement("line", { class: "fm-div", x1: String(HMX - 22), y1: "0", x2: String(HMX - 22), y2: String(HY[3] + 54) }),
          svgElement("text", { class: "fm-lane-t hap-lt", x: String(HMX), y: "40" }, "MEASURED", svgElement("tspan", { class: "hap-lw", dx: "12" }, "30 DAYS")),
        ],
      ];
      g = [g, svgElement("text", { class: "hap-cap", x: String(HVW / 2), y: String(HVH - 8) }, 'measured on gh-aw · 15 Oct – 14 Nov 2026 (30 days) · "1 of N": workflow files, snapshot 14 Nov 2026 · flows illustrative')];
      HAP.forEach(([name, sub, c, nodes, [num, what, wf, of]], r) => {
        const y = HY[r];
        g = [g, startGroup(svgElement("g", { class: "hap-r", style: "--c:" + String(c) + ";animation-delay:" + String(0.6 + r * 0.15) + "s" }))];
        g = [g, svgElement("rect", { class: "hap-row", x: "0", y: String(y - 54), width: String(HVW), height: "108", rx: "18" })];
        g = [g, [svgElement("text", { class: "hap-name", x: "28", y: String(y - 2), fill: String(c) }, name), svgElement("text", { class: "hap-sub", x: "28", y: String(y + 30) }, sub)]];
        nodes.forEach(([kind], k) => {
          if (k === nodes.length - 1) return;
          const b = nodes[k + 1][0] === "h";
          g = [
            g,
            svgElement("path", {
              class: "fm-wire " + String(b ? "b" : "p"),
              id: "hapE" + String(r) + "_" + String(k),
              d: "M" + String(HCX[k] + HPW) + " " + String(y) + " H" + String(HCX[k + 1] - 40),
              "marker-end": "url(#hapArr" + String(b ? "B" : "P") + ")",
            }),
          ];
        });
        nodes.forEach(([kind, icon, label], k) => {
          const x = HCX[k];
          const disc = kind === "a" ? aw.badge({ x, y, r: 32, engine: icon }) : [svgElement("circle", { class: "hap-disc " + String(kind), cx: String(x), cy: String(y), r: "32" }), ico(icon, x, y, kind === "h" ? 38 : 30)];
          g = [
            g,
            svgElement(
              "g",
              { class: "hap-node", id: "hapN" + String(r) + "_" + String(k) },
              ...deckChildren(
                svgElement(
                  "g",
                  { class: "fm-pill" + String(kind === "h" ? " b" : kind === "e" ? " g" : "") },
                  svgElement("rect", { x: String(x), y: String(y - 25), width: String(HPW), height: "50", rx: "25" }),
                  svgElement("text", { x: String(x + 16 + HPW / 2), y: String(y + 8) }, label)
                ),
                disc
              )
            ),
          ];
        });
        g = [
          g,
          svgElement(
            "g",
            { class: "hap-m", id: "hapM" + String(r) },
            svgElement("text", { x: String(HMX), y: String(y - 6) }, svgElement("tspan", { class: "hap-mn", fill: String(c) }, num), svgElement("tspan", { class: "hap-mw", dx: "10" }, what)),
            svgElement("text", { class: "hap-mf", x: String(HMX), y: String(y + 20) }, wf),
            svgElement("text", { class: "hap-mo", x: String(HMX), y: String(y + 42) }, of)
          ),
        ];
        g = [g, [svgElement("circle", { class: "fm-dot", id: "hapD" + String(r), r: "7" }), endGroup]];
      });
      return g;
    };
    const hapSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    hapSvg.setAttribute("class", "hap-svg");
    hapSvg.setAttribute("viewBox", `0 0 ${HVW} ${HVH}`);
    hapSvg.replaceChildren(...deckChildren(hapSvgFor()));
    // Rows start one after another; each step lights a node, then a dot travels the next edge.
    const HSTEP = 850,
      HROW = 1300,
      HCYCLE = 3 * HROW + 4 * HSTEP + 2600;
    let hT0 = 0,
      hCyc = -1,
      hLit = [];
    const hEase = u => (u < 0.5 ? 2 * u * u : 1 - (-2 * u + 2) ** 2 / 2);
    const hapStep = t => {
      if (!hT0) hT0 = t;
      const e = t - hT0,
        c = Math.floor(e / HCYCLE),
        u = e % HCYCLE;
      if (c !== hCyc) {
        hCyc = c;
        hLit = HAP.map(() => -1);
        hapSvg.querySelectorAll(".on, .hot").forEach(x => x.classList.remove("on", "hot"));
      }
      HAP.forEach(([, , col, nodes], r) => {
        const v = u - r * HROW,
          n = nodes.length,
          dot = hapSvg.querySelector(`#hapD${r}`);
        const k = v < 0 ? -1 : Math.min(n - 1, Math.floor(v / HSTEP));
        while (hLit[r] < k) {
          const j = ++hLit[r],
            kind = nodes[j][0];
          hapSvg.querySelector(`#hapN${r}_${j}`).classList.add("on");
          if (j === n - 1) hapSvg.querySelector(`#hapM${r}`).classList.add("on");
          if (kind === "h") sfx.review();
          else if (kind === "a") sfx.pop(1);
          else sfx.notify(j === 0);
        }
        let pt = null;
        if (k >= 0 && k < n - 1) {
          const f = ((v - k * HSTEP) / HSTEP - 0.3) / 0.7;
          if (f > 0) {
            const p = hapSvg.querySelector(`#hapE${r}_${k}`);
            p.classList.add("hot");
            pt = p.getPointAtLength(p.getTotalLength() * hEase(Math.min(1, f)));
          }
        }
        dot.style.opacity = pt ? 1 : 0;
        if (pt) {
          dot.setAttribute("cx", pt.x);
          dot.setAttribute("cy", pt.y);
          dot.setAttribute("fill", col);
          dot.style.color = col;
        }
      });
    };
    return {
      group: "process",
      notes:
        "What: Four hand-off patterns between people and agents, each wired to a GitHub event: IssueOps (issue opened, agent triages), DailyOps (schedule, agent files an issue), ReviewOps (ready for review, agent comments) and LabelOps (label added, agent investigates). The flows are illustrative, with synthetic labels. The right column is measured on gh-aw, 15 October to 14 November 2026: 366 auto-triage-issues runs, 30 daily-cli-tools-tester issues (16 completed), 906 pull requests reviewed by pr-code-quality-reviewer and 9 changeset label runs. Workflow counts per trigger are a 14 November 2026 snapshot, smoke tests excluded.\nWhy: An event gives each hand-off a clear start and a person to hand back to.\nWhen: Pick the event that already marks the moment someone wants help.",
      enter() {
        hT0 = 0;
        hCyc = -1;
      },
      tick(t) {
        hapStep(t);
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Patterns · measured on gh-aw"), h("h2", {}, letters("Event-driven "), letters("Hand-offs", "l-grad"))),
        h("div", { class: "fm-quote hap-quote" }, "Build the ", h("em", {}, "factory"), " that works for you."),
        hapSvg
      ),
    };
  },
});
