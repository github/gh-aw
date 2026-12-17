window.CracktroDeck.slide({
  id: "repo-assist",
  scope: true,
  build: ({ aw, deckChildren, h, letters, resetIndex, sfx, slideEngines, svgElement }) => {
    // Repo Assist: the maintenance loop next to its backlog burndown
    const AG_RA = slideEngines[6];
    const ico = aw.icon;
    const LOOPS = [
      {
        key: "Repo Assist",
        sub: "auto maintenance loop",
        c: "#3fb950",
        pick: "Select 2 tasks",
        // evidence per node: the scheduled pick, then [task label, output icon, task node, output node], then the maintainer
        sched: {
          evidence: {
            kind: "markdown",
            title: "Real scheduled task pick",
            file: "docs/src/content/docs/gallery/maintaining-repos.md",
            first: 16,
            lines: [
              "## How Repo Assist Works",
              "",
              "On each scheduled run, Repo Assist reads live repository data and selects three tasks using weights that change with the backlog. A repository with many unlabeled issues receives more labeling and investigation work. As the backlog clears, the workflow spends more time on engineering investments, testing, performance, documentation, and forward-looking improvements.",
            ],
            mark: [18],
            note: "Each scheduled run picks a few tasks with weights that follow the backlog; the documented default is three, the slide shows two.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/gallery/maintaining-repos.md?plain=1#L16-L18",
          },
        },
        tasks: [
          [
            "Issue labelling",
            "tag",
            {
              evidence: {
                kind: "markdown",
                title: "Real labelling task",
                file: ".github/aw/maintainer.md",
                first: 93,
                lines: [
                  "| Task family | Expected behavior | Important bound |",
                  "|---|---|---|",
                  "| Label and triage | Apply only existing, allowlisted labels with high confidence; remove clearly incorrect labels | Cursor through untriaged items |",
                ],
                mark: [95],
                note: "The maintenance guidance distilled from Repo Assist defines labelling as applying only allowlisted labels with high confidence.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L93-L95",
              },
            },
            {
              evidence: {
                kind: "markdown",
                title: "Real label allowlist",
                file: ".github/aw/maintainer.md",
                first: 131,
                lines: [
                  "- Set conservative `max` values on every safe output.",
                  "- Limit stale pull request nudges separately and remember each nudge.",
                  "- Restrict labels to a repository-specific allowlist.",
                  "- Use a stable title prefix or label to identify workflow-owned issues and pull requests.",
                ],
                mark: [133],
                note: "Labels the agent applies come from a repository-specific allowlist, capped like every other safe output.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L131-L134",
              },
            },
          ],
          [
            "Issue investigation",
            "comment",
            {
              evidence: {
                kind: "markdown",
                title: "Real investigation task",
                file: ".github/aw/maintainer.md",
                first: 96,
                lines: [
                  "| Investigate and respond | Work oldest-first, prioritizing items without a useful prior response | Comment only with substantive findings |",
                  "| Fix actionable issues | Implement a minimal fix and add a regression test when practical | Skip duplicate or uncertain attempts |",
                  "| Engineering investment | Improve dependencies, CI, tooling, SDKs, or build configuration | Require clear benefit and validation |",
                ],
                mark: [96],
                note: "Investigation works oldest-first through issues that have no useful response yet.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L96-L98",
              },
            },
            {
              evidence: {
                kind: "markdown",
                title: "Real substantive comment",
                file: ".github/aw/maintainer.md",
                first: 13,
                lines: [
                  "- Prefer a small, valuable action over broad cleanup.",
                  "- Stay silent on an individual issue or pull request unless there is something accurate and actionable to add.",
                  "- Treat a whole-run `noop` as exceptional: inspect the bounded work queue and recorded follow-ups before concluding that no useful work exists.",
                  "- Never merge the workflow's own pull requests. Leave acceptance to maintainers.",
                ],
                mark: [14],
                note: "An investigation comment is posted only when it has something accurate and actionable to add.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L13-L16",
              },
            },
          ],
          [
            "Stale PR nudges",
            "comment",
            {
              evidence: {
                kind: "markdown",
                title: "Real stale PR task",
                file: ".github/aw/maintainer.md",
                first: 99,
                lines: [
                  "| Code and documentation quality | Remove dead code, reduce duplication, clarify APIs, or close documentation gaps | Select only obvious, low-risk improvements |",
                  "| Maintain owned pull requests | Repair failures caused by the workflow and resolve merge conflicts | Push only to branches identified as workflow-owned |",
                  "| Follow up on stale pull requests | Offer help when a contributor is blocking progress | Never nudge when maintainers owe the response |",
                ],
                mark: [101],
                note: "The stale pull request task offers help when the contributor is blocking, never when maintainers owe the response.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L99-L101",
              },
            },
            {
              evidence: {
                kind: "markdown",
                title: "Real stale PR nudge",
                file: ".github/aw/maintainer.md",
                first: 126,
                lines: [
                  "Apply limits at several layers:",
                  "",
                  "- Use a pre-activation check to skip scheduled runs when too many workflow-owned pull requests are already open.",
                  "- Use workflow concurrency to prevent overlapping maintenance runs.",
                  "- Cap selected tasks and candidate items per run.",
                  "- Set conservative `max` values on every safe output.",
                  "- Limit stale pull request nudges separately and remember each nudge.",
                ],
                mark: [132],
                note: "Nudge comments on stale pull requests have their own limit and are remembered so the same pull request is not nudged twice.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L126-L132",
              },
            },
          ],
          [
            "Perf improvements",
            "pr",
            {
              evidence: {
                kind: "markdown",
                title: "Real performance task",
                file: ".github/aw/maintainer.md",
                first: 102,
                lines: [
                  "| Performance | Remove measurable waste or improve algorithms, caching, memory, or startup | Benchmark where practical |",
                  "| Testing | Add missing behavioral coverage or improve flaky, slow, or brittle tests | Do not optimize for coverage numbers alone |",
                  "| Move the repository forward | Continue a feature, difficult investigation, plan, or proposal | Resume recorded work before starting more |",
                ],
                mark: [102],
                note: "Performance work removes measurable waste and is benchmarked where practical.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L102-L104",
              },
            },
            {
              evidence: {
                kind: "markdown",
                title: "Real draft PR rule",
                file: ".github/aw/maintainer.md",
                first: 142,
                lines: ["Recommended safeguards include:", "", "- create all pull requests as drafts", "- constrain `create-pull-request.allowed-files` whenever the task scope is predictable"],
                mark: [144],
                note: "Every pull request the agent opens is a draft, so a maintainer decides whether it is ready.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L142-L145",
              },
            },
          ],
          [
            "Testing improvements",
            "pr",
            {
              evidence: {
                kind: "markdown",
                title: "Real testing task",
                file: ".github/aw/maintainer.md",
                first: 103,
                lines: [
                  "| Testing | Add missing behavioral coverage or improve flaky, slow, or brittle tests | Do not optimize for coverage numbers alone |",
                  "| Move the repository forward | Continue a feature, difficult investigation, plan, or proposal | Resume recorded work before starting more |",
                  "| Maintainer report | Update a durable summary of actions and decisions needed | Report only current, actionable information |",
                ],
                mark: [103],
                note: "Testing work adds missing behavioral coverage or fixes flaky tests, not coverage numbers.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L103-L105",
              },
            },
            {
              evidence: {
                kind: "markdown",
                title: "Real validated draft PR",
                file: ".github/aw/maintainer.md",
                first: 160,
                lines: [
                  "Before creating a pull request:",
                  "",
                  "1. inspect repository instructions and contribution requirements",
                  "2. implement the smallest focused change",
                  "3. format, lint, build, and test with existing project commands",
                  "4. add or update tests when behavior changes",
                  "5. scan the changed files for secrets and review the diff",
                  "6. create a draft pull request that explains the problem, rationale, trade-offs, related issue, and test status",
                ],
                mark: [164, 167],
                note: "A testing pull request is opened as a draft only after the project's own build and tests pass.",
                href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L160-L167",
              },
            },
          ],
        ],
        maint: {
          evidence: {
            kind: "markdown",
            title: "Real maintainer review",
            file: "docs/src/content/docs/gallery/maintaining-repos.md",
            first: 24,
            lines: [
              "## What Maintainers Still Own",
              "",
              "Repo Assist supports repository maintenance; it does not replace maintainership. Maintainers still set project direction, define contribution and coding policies, review proposed changes, decide what to merge or release, and respond where human context or judgment is required. Add repository-specific instructions to `AGENTS.md` so coding runs follow the project's build, test, style, and contribution conventions.",
              "",
              "The workflow favors small changes, avoids breaking public APIs, and discusses new dependencies before adding them, but those are operating guidelines rather than a guarantee that every suggestion is correct. Review its comments and draft pull requests as contributor work, and use the monthly activity issue to decide whether its schedule and permissions match the repository's review capacity.",
            ],
            mark: [26, 28],
            note: "Maintainers review every comment and draft pull request as contributor work and decide what merges.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/gallery/maintaining-repos.md?plain=1#L24-L28",
          },
        },
      },
    ];
    const VW = 1100,
      VH = 640,
      TY = [130, 230, 330, 430, 530],
      SY = 330,
      MX = 930,
      MY = 330,
      OX = 790;
    const svgFor = (L, p) => {
      let g = svgElement("defs", {}, ...deckChildren(aw.arrows(`${p}Arr`), "\n        ", aw.avatarClip(`${p}Clip`)));
      g = [g, svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(VW), height: "60" })];
      [
        [0, 250, "SCHEDULE"],
        [250, 770, "ACT"],
        [770, VW, "REVIEW"],
      ].forEach(([x0, x1, t]) => {
        g = [g, svgElement("text", { class: "fm-lane-t", x: String((x0 + x1) / 2), y: "40" }, t)];
        if (x0) g = [g, svgElement("line", { class: "fm-div", x1: String(x0), y1: "0", x2: String(x0), y2: String(VH) })];
      });
      g = [g, [svgElement("path", { class: "fm-wire p", d: "M240 " + String(SY) + " H272" }), svgElement("path", { class: "fm-wire p", d: "M272 " + String(TY[0]) + " V" + String(TY[4]) })]];
      TY.forEach((y, i) => {
        const [, , tEv, oEv] = L.tasks[i];
        g = [
          g,
          svgElement("path", {
            class: "fm-wire p",
            id: "fmIn" + String(i),
            d: "M240 " + String(SY) + " H272 V" + String(y) + " H" + String(300 - 4),
            "marker-end": "url(#" + String(p) + "ArrP)",
            style: "opacity:" + String(y === SY ? 1 : 0),
          }),
        ];
        g = [g, svgElement("path", { class: "fm-wire p", d: "M272 " + String(y) + " H296", "marker-end": "url(#" + String(p) + "ArrP)" })];
        g = [g, svgElement("path", { class: "fm-wire p", id: "fmOut" + String(i), d: "M610 " + String(y) + " H" + String(OX - 9), "marker-end": "url(#" + String(p) + "ArrP)" })];
        g = [
          g,
          svgElement("path", { class: "fm-wire b", id: "fmRev" + String(i), d: "M" + String(OX + 65) + " " + String(y) + " H" + String(OX + 72) + " V" + String(MY) + " H" + String(MX - 38), "marker-end": "url(#" + String(p) + "ArrB)" }),
        ];
        g = [g, aw.agent({ id: `fmTask${i}`, x: 320, y, w: 290, label: L.tasks[i][0], engine: AG_RA, evidence: tEv.evidence })];
        g = [g, aw.box({ id: `fmOutI${i}`, x: OX + 29, y, icon: L.tasks[i][1], evidence: oEv.evidence })];
      });
      g = [g, svgElement("path", { class: "fm-wire b", id: "fmLoop", d: "M" + String(MX) + " " + String(MY + 34) + " V" + String(VH - 20) + " H52 V" + String(SY + 36), "marker-end": "url(#" + String(p) + "ArrB)" })];
      g = [g, aw.agent({ x: 40, y: SY, w: 200, label: L.pick, engine: AG_RA, cls: "fm-sched", evidence: L.sched.evidence })];
      g = [
        g,
        svgElement(
          "g",
          { class: "fm-watch" },
          ...deckChildren(ico("stopwatch", 150, 530, 64, "#f0f6fc"), svgElement("line", { id: "fmHand", x1: "150", y1: "532", x2: "150", y2: "512", stroke: "#f0f6fc", "stroke-width": "4", "stroke-linecap": "round" }))
        ),
      ];
      g = [g, aw.maintainer({ x: MX, y: MY, w: 172, cls: "fm-maint", clip: `${p}Clip`, evidence: L.maint.evidence })];
      g = [g, [svgElement("circle", { class: "fm-dot", r: "7" }), svgElement("circle", { class: "fm-dot", r: "7" })]];
      return g;
    };
    // Repo Assist backlog burndown: an approximate, illustrative redraw of open issues
    // (% of the count on adoption day) across F# open-source repositories.
    const makeBurndown = svg => {
      let s = 7;
      const rnd = () => ((s = (s * 16807) % 2147483647) - 1) / 2147483646;
      const D0 = -90,
        D1 = 80;
      // [level before adoption, settled level after, decay days, dashed]
      const SPEC = [
        [100, 3, 5, 0],
        [102, 2, 3, 0],
        [98, 12, 8, 0],
        [100, 15, 10, 0],
        [101, 20, 5, 0],
        [116, 32, 14, 0],
        [82, 13, 12, 0],
        [99, 26, 18, 0],
        [103, 8, 3, 0],
        [100, 30, 22, 0],
        [97, 18, 9, 0],
        [101, 86, 70, 1],
        [100, 76, 40, 1],
        [99, 62, 30, 1],
      ];
      const series = SPEC.map(([lv, tg, tau, dash]) => {
        const pts = [];
        let v = lv;
        for (let d = D0; d <= D1; d++) {
          if (d < -6) {
            if (rnd() < 0.12) v = lv + (rnd() - 0.5) * 8;
          } else if (d <= 0) v = lv + ((100 - lv) * (d + 6)) / 6;
          else if (rnd() < 0.3) v = Math.max(0, tg + (100 - tg) * Math.exp(-d / tau) + (rnd() - 0.4) * (dash ? 6 : 14));
          pts.push(v);
        }
        return { pts, dash };
      });
      const med = series[0].pts.map((_, i) => {
        const col = series.map(x => x.pts[i]).sort((a, b) => a - b);
        return (col[6] + col[7]) / 2;
      });
      const X0 = 110,
        X1 = 1010,
        YT = 140,
        YB = 560;
      const x = d => X0 + ((d - D0) / (D1 - D0)) * (X1 - X0),
        y = p => YB - (p / 120) * (YB - YT),
        XA = x(0);
      const path = pts =>
        "M" +
        pts
          .map((p, i) => `${x(D0 + i).toFixed(1)} ${y(p).toFixed(1)}`)
          .join("H")
          .replace(/H([\d.]+) ([\d.]+)/g, (_, a, b) => `H${a}V${b}`);
      const medY = d => y(med[Math.min(med.length - 1, Math.max(0, Math.floor(d - D0)))]);
      const drop = Math.round(100 - med[med.length - 1]);
      const svgFor = () => {
        let g = svgElement("defs", {}, "\n          ", svgElement("clipPath", { id: "bdClip" }, svgElement("rect", { id: "bdClipR", x: "0", y: "0", width: String(X0), height: String(VH) })));
        g = [g, svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(VW), height: "60" })];
        g = [g, [svgElement("text", { class: "fm-lane-t", x: String((X0 + XA) / 2), y: "40" }, "BEFORE"), svgElement("text", { class: "fm-lane-t", x: String((XA + X1) / 2), y: "40" }, "WITH REPO ASSIST")]];
        for (let p = 0; p <= 120; p += 20)
          g = [g, [svgElement("line", { class: "bd-grid", x1: String(X0), y1: String(y(p)), x2: String(X1), y2: String(y(p)) }), svgElement("text", { class: "bd-yl", x: String(X0 - 14), y: String(y(p) + 6) }, p, "%")]];
        for (let d = -80; d <= 80; d += 20) g = [g, svgElement("text", { class: "bd-xl", x: String(x(d)), y: String(YB + 34) }, d)];
        g = [g, svgElement("text", { class: "bd-at", x: String((X0 + X1) / 2), y: String(YB + 72) }, "days before / after adoption · open issues as % of count on adoption day")];
        g = [
          g,
          svgElement(
            "g",
            { "clip-path": "url(#bdClip)" },
            ...deckChildren(
              series.map(sr => svgElement("path", { class: "bd-line" + String(sr.dash ? " d" : ""), d: String(path(sr.pts)) })),
              svgElement("path", { class: "bd-med", d: String(path(med)) })
            )
          ),
        ];
        g = [g, svgElement("line", { id: "bdHead", class: "bd-head", x1: String(X0), y1: String(YT - 10), x2: String(X0), y2: String(YB) })];
        g = [g, svgElement("line", { id: "bdAdopt", class: "bd-adopt", x1: String(XA), y1: String(YT - 30), x2: String(XA), y2: String(YB), pathLength: "1" })];
        g = [
          g,
          svgElement(
            "g",
            { id: "bdPill", class: "bd-pill" },
            ...deckChildren(
              svgElement("rect", { x: String(XA - 120), y: String(YT - 62), width: "240", height: "48", rx: "24" }),
              ico("calendar", XA - 82, YT - 38, 26),
              svgElement("text", { x: String(XA + 18), y: String(YT - 30) }, "Adoption day")
            )
          ),
        ];
        g = [g, svgElement("g", { id: "bdBot", class: "bd-bot" }, ...deckChildren(aw.badge({ x: 0, y: 0, r: 22, engine: AG_RA })))];
        g = [
          g,
          svgElement(
            "g",
            { id: "bdRes", class: "bd-res" },
            svgElement("text", { x: String(X1 + 34), y: String(y(med[med.length - 1]) + 2) }, "−", drop, "%"),
            svgElement("text", { class: "s", x: String(X1 + 36), y: String(y(med[med.length - 1]) + 26) }, "median")
          ),
        ];
        g = [g, svgElement("text", { class: "bd-note", x: String((X0 + X1) / 2), y: String(YB + 100) }, "illustrative redraw · F# open-source repositories")];
        return g;
      };
      const ease = u => 1 - (1 - Math.min(1, Math.max(0, u))) ** 3;
      let fx = [];
      // v: ms since the burndown phase started
      const tick = v => {
        const sweep = v < 2400 ? X0 + (XA - X0) * ease(v / 2400) : v < 3200 ? XA : XA + (X1 - XA) * ease((v - 3200) / 5600);
        svg.querySelector("#bdClipR").setAttribute("width", sweep);
        const head = svg.querySelector("#bdHead");
        head.setAttribute("x1", sweep);
        head.setAttribute("x2", sweep);
        head.style.opacity = v < 8800 ? 1 : 0;
        svg.querySelector("#bdAdopt").style.strokeDashoffset = 1 - ease((v - 2400) / 600);
        svg.querySelector("#bdPill").classList.toggle("on", v >= 2700);
        const bot = svg.querySelector("#bdBot");
        bot.classList.toggle("on", v >= 3000);
        const d = D0 + ((sweep - X0) / (X1 - X0)) * (D1 - D0);
        bot.setAttribute("transform", `translate(${sweep},${medY(d)})`);
        svg.querySelector("#bdRes").classList.toggle("on", v >= 8800);
        if (v >= 2700 && !fx[0]) ((fx[0] = 1), sfx.pop(0));
        if (v >= 8800 && !fx[1]) ((fx[1] = 1), sfx.review());
      };
      return { svgFor, tick, reset: () => (fx = []) };
    };
    const newSvg = cls => {
      const el = document.createElementNS("http://www.w3.org/2000/svg", "svg");
      el.setAttribute("class", cls);
      el.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
      return el;
    };
    // An animated SCHEDULE → ACT → REVIEW swimlane cycling through the given LOOPS, two cycles each.
    let flowSeq = 0;
    const makeFlow = (svg, cap, loops) => {
      const idp = `fm${++flowSeq}`;
      const capB = h("b", {}, ""),
        capS = h("span", {}, "");
      cap.append(capB, capS);
      let mode = -1,
        cyc = -1,
        picks = [],
        t0 = 0,
        lastPh = [];
      const setMode = m => {
        mode = m;
        const L = LOOPS[loops[m]];
        svg.replaceChildren(...deckChildren(svgFor(L, idp)));
        svg.style.setProperty("--c", L.c);
        capB.textContent = L.key;
        capB.style.color = L.c;
        capS.textContent = " · " + L.sub;
        cap.classList.remove("swap");
        void cap.offsetWidth;
        cap.classList.add("swap");
      };
      const at = (id, u) => {
        const p = svg.querySelector("#" + id),
          n = p.getTotalLength(),
          q = p.getPointAtLength(n * Math.min(1, Math.max(0, u)));
        return q;
      };
      const ease = aw.ease;
      const CYCLE = 6200;
      const step = t => {
        if (!t0) t0 = t;
        const e = t - t0,
          c = Math.floor(e / CYCLE),
          u = e % CYCLE;
        const m = Math.floor(c / 2) % loops.length;
        if (m !== mode) setMode(m);
        if (c !== cyc) {
          cyc = c;
          lastPh = [];
          const all = [0, 1, 2, 3, 4].sort(() => Math.random() - 0.5);
          picks = all.slice(0, 2).sort();
          svg.querySelectorAll(".on").forEach(x => x.classList.remove("on"));
        }
        const hand = svg.querySelector("#fmHand"),
          ang = ((e / 1000) * 120 * Math.PI) / 180;
        hand.setAttribute("x2", 150 + 20 * Math.sin(ang));
        hand.setAttribute("y2", 532 - 20 * Math.cos(ang));
        const dots = svg.querySelectorAll(".fm-dot");
        svg.querySelector(".fm-sched").classList.toggle("on", u < 1700);
        picks.forEach((i, k) => {
          const d = dots[k];
          let pt = null,
            blue = false;
          if (u > 500 && u < 1700) {
            pt = at(`fmIn${i}`, ease((u - 500) / 1200));
            svg.querySelector(`#fmIn${i}`).style.opacity = 1;
          } else if (u >= 1700 && u < 2900) {
            svg.querySelector(`#fmTask${i}`).classList.add("on");
            pt = at(`fmOut${i}`, ease((u - 1700) / 1200));
          } else if (u >= 2900 && u < 4100) {
            svg.querySelector(`#fmOutI${i}`).classList.add("on");
            pt = at(`fmRev${i}`, ease((u - 2900) / 1200));
            blue = true;
          } else if (u >= 4100 && u < 5600 && k === 0) {
            svg.querySelector(".fm-maint").classList.add("on");
            pt = at("fmLoop", ease((u - 4100) / 1500));
            blue = true;
          }
          if (u >= 4100) svg.querySelector(".fm-maint").classList.add("on");
          if (pt && d.style.opacity !== "1") sfx.pop(i + 2 * k);
          // a blip each time the dot reaches a box: task, output, maintainer, back to schedule
          const ph = u < 1700 ? 0 : u < 2900 ? 1 : u < 4100 ? 2 : u < 5600 ? 3 : 4;
          if (ph > (lastPh[k] ?? ph) && (k === 0 || ph < 3)) ph === 3 ? sfx.review() : sfx.pop(ph * 2 + k + 1);
          lastPh[k] = ph;
          d.style.opacity = pt ? 1 : 0;
          if (pt) {
            d.setAttribute("cx", pt.x);
            d.setAttribute("cy", pt.y);
            d.setAttribute("fill", blue ? "#4493f8" : "#ab7df8");
          }
        });
      };
      return {
        reset() {
          t0 = 0;
          mode = cyc = -1;
        },
        step,
      };
    };
    const raCap = h("div", { class: "fm-cap ra-cap-flow" });
    const raSvg = newSvg("fm-svg ra-flow");
    const raFlow = makeFlow(raSvg, raCap, [0]);
    const bdSvg = newSvg("fm-svg ra-chart");
    const bd = makeBurndown(bdSvg);
    const BD_PERIOD = 15000;
    let bdT0 = 0,
      bdRun = -1;
    resetIndex();
    return {
      group: "process",
      under: "improvers",
      notes:
        "What: The Repo Assist loop: on a schedule an agent picks a couple of maintenance tasks, such as triaging issues or proposing test improvements, and a maintainer reviews every result. The chart is an approximate, illustrative redraw of open-issue counts in F# open-source repositories, as a percentage of adoption day; it is not exact data.\nWhy: Small, regular help adds up while maintainers keep the final say. Flat backlogs before adoption and burndown after show an association, not proof of a single cause.\nWhen: Try it where the backlog grows faster than you can triage.",
      enter() {
        raFlow.reset();
        bdT0 = 0;
        bdRun = -1;
      },
      tick(t) {
        raFlow.step(t);
        if (!bdT0) bdT0 = t;
        const run = Math.floor((t - bdT0) / BD_PERIOD);
        if (run !== bdRun) {
          bdRun = run;
          bdSvg.replaceChildren(...deckChildren(bd.svgFor()));
          bd.reset();
        }
        bd.tick((t - bdT0) % BD_PERIOD);
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "A teammate on every repo"), h("h2", {}, letters("Repo "), letters("Assist", "l-grad"))),
        raCap,
        raSvg,
        h("div", { class: "fm-cap ra-cap-chart" }, h("b", { style: "color:#3fb950" }, "Backlog burndown"), h("span", {}, " · open issues after adoption")),
        bdSvg
      ),
    };
  },
});
