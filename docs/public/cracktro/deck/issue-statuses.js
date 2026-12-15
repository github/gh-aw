window.CracktroDeck.slide({
  id: "issue-statuses",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, slideEngines, startGroup, svgElement }) => {
    // Issue statuses: native statuses are the issue's own state machine; GitHub advances them on assignment and linked
    // pull requests, agents move them only through create-issue planning-status and set-issue-status, and closing is opt-in
    resetIndex();
    const AG = slideEngines[8];
    const VW = 1100,
      VH = 600,
      NW = 200,
      NH = 74;
    const NODES = {
      backlog: [140, 150, "Backlog", "backlog"],
      todo: [410, 150, "Todo", "planned"],
      progress: [690, 150, "In progress", "started"],
      review: [960, 150, "In review", "started"],
      duplicate: [410, 480, "Duplicate", "duplicate"],
      notplanned: [690, 480, "Not planned", "not_planned"],
      done: [960, 480, "Done", "completed"],
    };
    // Status glyphs, after GitHub's: dashed backlog, empty planned, half and three-quarter started, checked, slashed, doubled
    const glyph = (cat, x, y) => {
      const ring = svgElement("circle", {
        cx: x,
        cy: y,
        r: 11,
        fill: "none",
        stroke: "currentColor",
        "stroke-width": 2.4,
        ...(cat === "backlog" ? { "stroke-dasharray": "3.4 3" } : {}),
      });
      if (cat === "backlog" || cat === "planned") return ring;
      if (cat === "started") return [ring, svgElement("path", { d: `M${x} ${y - 6.5}A6.5 6.5 0 0 1 ${x} ${y + 6.5}Z`, fill: "currentColor" })];
      if (cat === "review") return [ring, svgElement("path", { d: `M${x} ${y - 6.5}A6.5 6.5 0 1 1 ${x - 6.5} ${y}L${x} ${y}Z`, fill: "currentColor" })];
      if (cat === "completed")
        return [
          svgElement("circle", { cx: x, cy: y, r: 12, fill: "currentColor" }),
          svgElement("path", { d: `M${x - 5.5} ${y}l3.8 3.8 7-7.3`, fill: "none", stroke: "#0d1117", "stroke-width": 2.6, "stroke-linecap": "round", "stroke-linejoin": "round" }),
        ];
      if (cat === "not_planned") return [ring, svgElement("path", { d: `M${x - 7.5} ${y + 7.5}L${x + 7.5} ${y - 7.5}`, stroke: "currentColor", "stroke-width": 2.4 })];
      return [ring, svgElement("path", { d: `M${x - 5.5} ${y - 3}H${x + 5.5}M${x - 5.5} ${y + 3}H${x + 5.5}`, stroke: "currentColor", "stroke-width": 2.4, "stroke-linecap": "round" })];
    };
    // [id, path, kind (a agent safe output · g GitHub automatic · x rejected), label, lx, ly, anchor]
    const EDGES = [
      ["e0", `M${140 + NW / 2} 150 H${410 - NW / 2 - 6}`, "a", "set-issue-status", 275, 95, "middle"],
      ["e1", `M${410 + NW / 2} 150 H${690 - NW / 2 - 6}`, "g", "assign Copilot", 550, 95, "middle"],
      ["e2", `M${690 + NW / 2} 150 H${960 - NW / 2 - 6}`, "g", "PR ready", 825, 95, "middle"],
      ["x0", `M920 ${150 + NH / 2} V${480 - NH / 2 - 6}`, "x", "agent: Done", 905, 262, "end"],
      ["e3", `M1000 ${150 + NH / 2} V${480 - NH / 2 - 6}`, "g", "PR merged", 1016, 320, "start"],
    ];
    // [edge, node lit on arrival, who (a agent · g GitHub · m Mona), caption, status_changed trigger]
    const SEQ = [
      [null, "backlog", "a", "Research agent · create-issue with planning-status: Backlog"],
      ["e0", "todo", "a", "Triage agent · set-issue-status Todo · on its allowed list"],
      ["e1", "progress", "g", "Copilot is assigned · GitHub moves the issue to In progress"],
      [null, "progress", "a", "status_changed · category started · a planner workflow wakes", 1],
      ["e2", "review", "g", "A ready pull request is linked · GitHub moves it to In review"],
      ["x0", null, "a", "An agent asks for Done · closing needs allow-close, rejected"],
      ["e3", "done", "m", "Mona (maintainer) merges the pull request · the issue closes as Done"],
    ];
    const ico = aw.icon;
    let g = svgElement("defs", {}, ...deckChildren("\n        ", aw.arrows("istArr"), "\n        ", aw.arrow("istArrO", "#db6d28"), "\n        ", aw.avatarClip("istClip")));
    g = [g, [svgElement("text", { class: "ist-zone", x: "30", y: "40" }, "OPEN"), svgElement("path", { class: "ist-div", d: "M0 330 H1100" }), svgElement("text", { class: "ist-zone", x: "30", y: "375" }, "CLOSED")]];
    EDGES.forEach(([id, d, k, text, lx, ly, anchor]) => {
      g = [g, svgElement("path", { class: "ist-e " + String(k), id: "ist_" + String(id), d: String(d), "marker-end": "url(#istArr" + String(k === "a" ? "P" : k === "g" ? "B" : "O") + ")" })];
      g = [g, svgElement("text", { class: "ist-el " + String(k), id: "ist_" + String(id) + "t", x: String(lx), y: String(ly), "text-anchor": String(anchor) }, text)];
    });
    g = [g, svgElement("g", { class: "ist-trg", id: "istTrg" }, svgElement("rect", { x: "470", y: "232", width: "270", height: "38", rx: "19" }), svgElement("text", { x: "605", y: "257" }, "⚡ status_changed"))];
    g = [
      g,
      svgElement("g", { class: "ist-no", id: "istNo" }, svgElement("circle", { cx: "920", cy: "345", r: "22" }), svgElement("path", { d: "M911 336l18 18M929 336l-18 18" }), svgElement("text", { x: "898", y: "410" }, "allow-close: false")),
    ];
    Object.entries(NODES).forEach(([k, [x, y, name, cat]]) => {
      g = [
        g,
        svgElement(
          "g",
          { class: "ist-n", id: "ist_" + String(k) },
          svgElement("rect", { x: String(x - NW / 2), y: String(y - NH / 2), width: String(NW), height: String(NH), rx: "16" }),
          svgElement("g", { class: "ist-g" }, ...deckChildren(glyph(k === "review" ? "review" : cat, x - NW / 2 + 28, y))),
          svgElement("text", { class: "nm", x: String(x + 14), y: String(y - 2) }, name),
          svgElement("text", { class: "ct", x: String(x + 14), y: String(y + 22) }, cat)
        ),
      ];
    });
    g = [g, svgElement("text", { class: "ist-note", x: "410", y: "545" }, "needs duplicate_of")];
    g = [g, [startGroup(svgElement("g", { class: "ist-who", id: "istWho" })), svgElement("g", { class: "a" }, ...deckChildren(aw.badge({ x: 0, y: 0, r: 28, engine: AG, size: 30 })))]];
    g = [g, svgElement("g", { class: "g" }, ...deckChildren(svgElement("circle", { r: "28", cx: "0", cy: "0", class: "ring" }), ico("github", 0, 0, 32)))];
    g = [
      g,
      [
        svgElement(
          "g",
          { class: "m" },
          svgElement("circle", { r: "28", cx: "0", cy: "0", class: "ring" }),
          svgElement("image", { href: "assets/avatars/mona.jpg", x: "-25", y: "-25", width: "50", height: "50", "clip-path": "url(#istClip)" })
        ),
        endGroup,
      ],
    ];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "lsm-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const cap = h("div", { class: "lsm-cap" });
    const FM = [
      ["", "on:", ""],
      ["  ", "issues:", ""],
      ["    ", "types: ", "[status_changed]"],
      ["    ", "status-categories: ", "[started]"],
      ["", "safe-outputs:", ""],
      ["  ", "set-issue-status:", ""],
      ["    ", "allowed: ", "[Todo, In progress]"],
      ["    ", "allow-close: ", "false"],
    ];
    const fm = h(
      "div",
      { class: "lsm-card", "--c": "#ab7df8", "--i": 0, "--y": "270px" },
      h("i", {}, "PLANNER.MD · WAKES ON A TRANSITION"),
      h(
        "div",
        { class: "rcm-fm" },
        FM.map(([ind, key, val]) => h("div", {}, ind, h("span", { class: "k" }, key), val ? h("span", { class: "v" }, val) : null))
      )
    );
    const OUTS = [
      ["create-issue: planning-status", "files new issues into an open status"],
      ["set-issue-status: allowed", "moves existing issues only to listed statuses"],
      ["allow-close · allow-reopen", "crossing open ↔ closed is opt-in"],
      ["duplicate_of", "Duplicate names the original, verified first"],
    ];
    const outs = h(
      "div",
      { class: "lsm-card", "--c": "#4493f8", "--i": 1, "--y": "596px" },
      h("i", {}, "SAFE OUTPUTS FOR STATUS"),
      OUTS.map(([b, s]) => h("div", { class: "ist-o" }, h("b", {}, b), h("span", {}, s)))
    );
    const WINS = [
      ["One status", "on the issue, in search and synced projects"],
      ["GitHub moves it", "on assignment and linked PRs"],
      ["Bounded agents", "only allowed statuses, closing opt-in"],
    ];
    const wins = h(
      "div",
      { class: "rcm-wins lsm-wins" },
      WINS.map(([b, s], i) => h("div", { "--i": i }, h("b", {}, b), h("span", {}, s)))
    );
    const STEP = 2200,
      START = 900,
      CYCLE = START + SEQ.length * STEP + 2600;
    const who = svg.querySelector("#istWho"),
      no = svg.querySelector("#istNo"),
      trg = svg.querySelector("#istTrg");
    const ease = aw.ease;
    let t0 = 0,
      cyc = -1,
      seen = -1,
      skip = false;
    const reset = () => {
      svg.querySelectorAll(".on, .hot, .seen").forEach(e => e.classList.remove("on", "hot", "seen"));
      who.style.opacity = 0;
      cap.textContent = "";
      cap.className = "lsm-cap";
      seen = -1;
    };
    const place = (x, y, k) => {
      who.style.opacity = 1;
      who.setAttribute("transform", `translate(${x},${y})`);
      who.setAttribute("class", `ist-who ${k}`);
    };
    return {
      group: "process",
      evidence: {
        kind: "yaml",
        title: "Real status safe output",
        file: ".github/workflows/auto-triage-issues.md",
        first: 89,
        lines: ["  set-issue-status:", '    target: "*"', "    allowed: [Backlog]", "    max: 10"],
        mark: [89, 91],
        note: "Auto-triage may set an issue's project status, but only to the allowed Backlog value and on at most 10 issues per run.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/auto-triage-issues.md?plain=1#L89-L92",
      },
      under: "commands",
      notes:
        "What: An illustrative lifecycle of a synthetic issue; Mona stands in for a maintainer. GitHub's native issue statuses (public preview) give each issue one status in a category: Backlog, Todo, In progress and In review keep it open; Done, Not planned and Duplicate close it. GitHub advances the status itself when a person or Copilot is assigned or a pull request is linked. Agents change it only through safe outputs: create-issue sets an initial open status with planning-status (limited by allowed-statuses), and set-issue-status moves existing issues to statuses on its allowed list. Closing needs allow-close, reopening needs allow-reopen, and Duplicate needs duplicate_of, which is verified. The issues trigger accepts status_changed, filtered by status-categories or status-ids before the agent starts.\nWhy: Status is native to the issue, its search and synced project boards, so people, GitHub and agents share one state machine without label conventions, and an agent cannot close work it was not allowed to close.\nWhen: Use statuses where the repository has the preview; keep LabelOps state machines for custom states. Select explicit issue types, because an unrestricted issues trigger also wakes on every automatic status change.",
      enter() {
        t0 = 0;
        cyc = -1;
        skip = false;
        reset();
      },
      steps: () => [seen + 1, SEQ.length],
      onNext() {
        if (seen >= SEQ.length - 1) return false;
        skip = true;
        return true;
      },
      tick(t) {
        if (!t0) t0 = t;
        if (skip) {
          skip = false;
          const u = (t - t0) % CYCLE;
          const k = Math.max(0, Math.floor((u - START) / STEP) + 1);
          t0 -= Math.max(0, START + k * STEP - u);
        }
        const e = t - t0,
          c = Math.floor(e / CYCLE),
          u = e % CYCLE;
        if (c !== cyc) {
          cyc = c;
          reset();
        }
        const s = Math.min(SEQ.length - 1, Math.floor((u - START) / STEP));
        if (s < 0) return;
        const [edge, node, k, text, fires] = SEQ[s],
          f = (u - START - s * STEP) / STEP;
        if (s !== seen) {
          for (let j = seen + 1; j < s; j++) {
            const [pe, pn] = SEQ[j];
            if (pe) svg.querySelector(`#ist_${pe}`).classList.add("seen");
            if (pn) svg.querySelector(`#ist_${pn}`).classList.add("seen");
          }
          svg.querySelectorAll(".ist-n.on, .ist-e.hot, .ist-el.hot").forEach(x => {
            x.classList.remove("on", "hot");
            x.classList.add("seen");
          });
          no.classList.remove("on");
          trg.classList.toggle("on", !!fires);
          seen = s;
          cap.textContent = text;
          cap.className = `lsm-cap on ${edge && edge[0] === "x" ? "x" : k === "a" ? "a" : "h"}`;
          if (edge) {
            svg.querySelector(`#ist_${edge}`).classList.add("hot");
            svg.querySelector(`#ist_${edge}t`).classList.add("hot");
          }
          if (k === "a") sfx.pop(s);
          else sfx.review();
        }
        if (!edge) {
          svg.querySelector(`#ist_${node}`).classList.add("on");
          place(NODES[node][0], NODES[node][1] - 72, k);
          return;
        }
        const p = svg.querySelector(`#ist_${edge}`),
          rej = edge[0] === "x",
          len = p.getTotalLength(),
          stop = rej ? len * 0.39 : Math.max(0, len - 34),
          pt = p.getPointAtLength(stop * ease(Math.min(1, Math.max(0, (f - 0.1) / 0.6))));
        place(pt.x, pt.y, k);
        if (f > 0.72) {
          if (rej) {
            if (!no.classList.contains("on")) (no.classList.add("on"), sfx.step(-1));
          } else svg.querySelector(`#ist_${node}`).classList.add("on");
        }
      },
      el: h(
        "section",
        { class: "slide ist" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Native issue statuses · public preview · safe outputs"), h("h2", {}, letters("Issue "), letters("statuses", "l-grad"))),
        h("div", { class: "lsm-board" }, svg, cap),
        fm,
        outs,
        wins
      ),
    };
  },
});
