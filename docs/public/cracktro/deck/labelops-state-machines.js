window.CracktroDeck.slide({
  id: "labelops-state-machines",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, slideEngines, startGroup, svgElement }) => {
    // LabelOps state machines: labels are states on the issue; label commands let triage-role people move a state,
    // and replace-label with allowed-transitions limits each agent to the edges it owns
    resetIndex();
    const AG = slideEngines[7];
    const VW = 1100,
      VH = 600,
      NW = 290,
      NH = 62;
    const NODES = {
      new: [145, 110],
      triaged: [545, 110],
      planned: [955, 110],
      info: [545, 320],
      progress: [955, 320],
      done: [955, 520],
    };
    const NAME = { new: "state:new", triaged: "state:triaged", planned: "state:planned", info: "state:needs-info", progress: "state:in-progress", done: "state:done" };
    // [id, path, kind (a agent · h human · x rejected), label, lx, ly, anchor]
    const EDGES = [
      ["e0", `M${145 + NW / 2} 110 H${545 - NW / 2 - 6}`, "a", "triage agent", 345, 62, "middle"],
      ["e1", `M515 ${110 + NH / 2} V${320 - NH / 2 - 6}`, "a", "needs a repro", 501, 222, "end"],
      ["e2", `M575 ${320 - NH / 2} V${110 + NH / 2 + 6}`, "a", "reply checked", 589, 222, "start"],
      ["e3", `M${545 + NW / 2} 110 H${955 - NW / 2 - 6}`, "h", "🏷 plan", 750, 62, "middle"],
      ["e4", `M955 ${110 + NH / 2} V${320 - NH / 2 - 6}`, "h", "🏷 implement", 971, 222, "start"],
      ["e5", `M955 ${320 + NH / 2} V${520 - NH / 2 - 6}`, "h", "PR merged", 971, 432, "start"],
      ["x0", `M145 ${110 + NH / 2} V520 H${955 - NW / 2 - 6}`, "x", "agent asks new → done", 165, 500, "start"],
    ];
    // [edge, node lit on arrival, who (a agent · d Ducky · m Mona), caption]
    const SEQ = [
      [null, "new", "a", "An issue is opened and gets state:new"],
      ["e0", "triaged", "a", "Triage agent · replace-label state:new → state:triaged"],
      ["e1", "info", "a", "Triage agent · no reproduction yet → state:needs-info"],
      ["e2", "triaged", "a", "Reporter replies · triage agent moves it back → state:triaged"],
      ["x0", null, "a", "An agent asks for state:new → state:done · not an allowed transition, rejected"],
      ["e3", "planned", "d", "Ducky (triage role) applies plan · label removed · planner agent → state:planned"],
      ["e4", "progress", "d", "Ducky (triage role) applies implement · Copilot is assigned → state:in-progress"],
      ["e5", "done", "m", "Mona (maintainer) merges the pull request → state:done"],
    ];
    const ico = aw.icon;
    let g = svgElement("defs", {}, ...deckChildren("\n        ", aw.arrows("lsmArr"), "\n        ", aw.arrow("lsmArrO", "#db6d28"), "\n        ", aw.avatarClip("lsmClip")));
    EDGES.forEach(([id, d, k, text, lx, ly, anchor]) => {
      g = [g, svgElement("path", { class: "lsm-e " + String(k), id: "lsm_" + String(id), d: String(d), "marker-end": "url(#lsmArr" + String(k === "a" ? "P" : k === "h" ? "B" : "O") + ")" })];
      g = [g, svgElement("text", { class: "lsm-el " + String(k), id: "lsm_" + String(id) + "t", x: String(lx), y: String(ly), "text-anchor": String(anchor) }, text)];
    });
    g = [
      g,
      svgElement(
        "g",
        { class: "lsm-no", id: "lsmNo" },
        svgElement("circle", { cx: "560", cy: "520", r: "24" }),
        svgElement("path", { d: "M550 510l20 20M570 510l-20 20" }),
        svgElement("text", { x: "560", y: "580" }, "not an allowed transition")
      ),
    ];
    Object.entries(NODES).forEach(([k, [x, y]]) => {
      g = [
        g,
        svgElement(
          "g",
          { class: "lsm-n", id: "lsm_" + String(k) },
          ...deckChildren(
            svgElement("rect", { x: String(x - NW / 2), y: String(y - NH / 2), width: String(NW), height: String(NH), rx: String(NH / 2) }),
            ico("tag", x - NW / 2 + 30, y, 24),
            svgElement("text", { x: String(x + 20), y: String(y + 8) }, NAME[k])
          )
        ),
      ];
    });
    g = [g, [startGroup(svgElement("g", { class: "lsm-who", id: "lsmWho" })), svgElement("g", { class: "a" }, ...deckChildren(aw.badge({ x: 0, y: 0, r: 28, engine: AG, size: 30 })))]];
    g = [
      g,
      svgElement(
        "g",
        { class: "d" },
        svgElement("circle", { r: "28", cx: "0", cy: "0", class: "ring" }),
        svgElement("image", { href: "assets/avatars/ducky.jpg", x: "-25", y: "-25", width: "50", height: "50", "clip-path": "url(#lsmClip)" })
      ),
    ];
    g = [
      g,
      [
        svgElement(
          "g",
          { class: "m" },
          svgElement("circle", { r: "28", cx: "0", cy: "0", class: "ring" }),
          svgElement("image", { href: "assets/avatars/mona.jpg", x: "-25", y: "-25", width: "50", height: "50", "clip-path": "url(#lsmClip)" })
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
      ["  ", "label_command: ", "plan"],
      ["  ", "roles: ", "[admin, maintainer, write, triage]"],
      ["", "safe-outputs:", ""],
      ["  ", "replace-label:", ""],
      ["    ", "allowed-transitions:", ""],
      ["      - ", "from: ", "state:triaged"],
      ["        ", "to: ", "state:planned"],
    ];
    const fm = h(
      "div",
      { class: "lsm-card", "--c": "#ab7df8", "--i": 0, "--y": "270px" },
      h("i", {}, "PLAN.MD · ONE EDGE PER WORKFLOW"),
      h(
        "div",
        { class: "rcm-fm" },
        FM.map(([ind, key, val]) => h("div", {}, ind, h("span", { class: "k" }, key), val ? h("span", { class: "v" }, val) : null))
      )
    );
    const TRIAGE = [
      ["✓", "y", "Can apply and remove labels", "so it can drive every human edge"],
      ["✕", "n", "Cannot push, merge or change settings", "no code or admin access to hand out"],
      ["✓", "y", "Read-only accounts cannot label", "drive-by users cannot fire a command"],
    ];
    const triage = h(
      "div",
      { class: "lsm-card", "--c": "#4493f8", "--i": 1, "--y": "610px" },
      h("i", {}, "TRIAGE ROLE IS ENOUGH"),
      TRIAGE.map(([m, k, b, s]) => h("div", { class: `lsm-t ${k}` }, h("span", { class: "m" }, m), h("div", {}, h("b", {}, b), h("span", {}, s))))
    );
    const WINS = [
      ["State on the issue", "visible, searchable and filterable on boards"],
      ["Bounded agents", "replace-label moves only along declared edges"],
      ["Small workflows", "each edge is one label command or one agent"],
    ];
    const wins = h(
      "div",
      { class: "rcm-wins lsm-wins" },
      WINS.map(([b, s], i) => h("div", { "--i": i }, h("b", {}, b), h("span", {}, s)))
    );
    const STEP = 2200,
      START = 900,
      CYCLE = START + SEQ.length * STEP + 2600;
    const who = svg.querySelector("#lsmWho"),
      no = svg.querySelector("#lsmNo");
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
      who.setAttribute("class", `lsm-who ${k}`);
    };
    return {
      group: "process",
      under: "commands",
      notes:
        "What: An illustrative process with synthetic labels; Ducky stands in for a community helper with the triage role and Mona for a maintainer. Each issue carries one state label. The replace-label safe output swaps states, and allowed-transitions restricts agents to declared edges, so new to done is rejected.\nWhy: State stays visible to people, boards and searches. Roles default to admin, maintainer and write, so this workflow adds triage to on.roles, letting helpers act without push or merge access.\nWhen: Choose this for multi-stage processes mixing human and agent steps, with one workflow per edge.",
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
        const [edge, node, k, text] = SEQ[s],
          f = (u - START - s * STEP) / STEP;
        if (s !== seen) {
          for (let j = seen + 1; j < s; j++) {
            const [pe, pn] = SEQ[j];
            if (pe) svg.querySelector(`#lsm_${pe}`).classList.add("seen");
            if (pn) svg.querySelector(`#lsm_${pn}`).classList.add("seen");
          }
          svg.querySelectorAll(".lsm-n.on, .lsm-e.hot, .lsm-el.hot").forEach(x => {
            x.classList.remove("on", "hot");
            x.classList.add("seen");
          });
          no.classList.remove("on");
          seen = s;
          cap.textContent = text;
          cap.className = `lsm-cap on ${edge && edge[0] === "x" ? "x" : k === "a" ? "a" : "h"}`;
          if (edge) {
            svg.querySelector(`#lsm_${edge}`).classList.add("hot");
            svg.querySelector(`#lsm_${edge}t`).classList.add("hot");
          }
          if (k === "a") sfx.pop(s);
          else sfx.review();
        }
        if (!edge) {
          svg.querySelector(`#lsm_${node}`).classList.add("on");
          place(NODES[node][0], NODES[node][1] - 72, k);
          return;
        }
        const p = svg.querySelector(`#lsm_${edge}`),
          rej = edge[0] === "x",
          len = p.getTotalLength(),
          stop = rej ? len * 0.66 : Math.max(0, len - 34),
          pt = p.getPointAtLength(stop * ease(Math.min(1, Math.max(0, (f - 0.1) / 0.6))));
        place(pt.x, pt.y, k);
        if (f > 0.72) {
          if (rej) {
            if (!no.classList.contains("on")) (no.classList.add("on"), sfx.step(-1));
          } else svg.querySelector(`#lsm_${node}`).classList.add("on");
        }
      },
      el: h(
        "section",
        { class: "slide lsm" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "LabelOps · replace-label · triage role"), h("h2", {}, letters("LabelOps "), letters("state machines", "l-grad"))),
        h("div", { class: "lsm-board" }, svg, cap),
        fm,
        triage,
        wins
      ),
    };
  },
});
