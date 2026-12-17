window.CracktroDeck.slide({
  id: "connectors",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Connectors: a declaration lists everything a service offers; a workflow imports it and selects a few reads and one write; only that selection reaches the run
    resetIndex();
    // [label, kind] where kind 1 = selected by the workflow, "+" = collapsed remainder
    const PV = [
      {
        id: "linear",
        name: "Linear",
        host: "api.linear.app",
        c: "#e6edf3",
        trig: [["issue-created"], ["+6 more", "+"]],
        tools: [
          ["get-issue", 1],
          ["list-comments", 1],
          ["+27 more", "+"],
        ],
        safe: [["add-comment", 1], ["create-issue"], ["+6 more", "+"]],
        sel: "[get-issue, list-comments]",
        reads: ["get-issue", "list-comments"],
        fx: "add-comment",
      },
      {
        id: "jira",
        name: "Jira",
        host: "<site>.atlassian.net",
        c: "#e6edf3",
        trig: [["issue-created"], ["+6 more", "+"]],
        tools: [["getJiraIssue", 1], ["get-issue-remote-links"], ["+ MCP readers", "+"]],
        safe: [["add-comment", 1], ["add-label"], ["+4 more", "+"]],
        sel: "{personal: [getJiraIssue]}",
        reads: ["getJiraIssue"],
        fx: "add-comment",
      },
      {
        id: "azure-devops",
        name: "Azure DevOps",
        host: "dev.azure.com",
        c: "#e6edf3",
        trig: [["work-item-created"], ["+7 more", "+"]],
        tools: [["get-work-item-description", 1], ["get-work-item"], ["+10 more", "+"]],
        safe: [["comment-on-work-item", 1], ["create-work-item"], ["+21 more", "+"]],
        sel: "[get-work-item-description]",
        reads: ["get-work-item-description"],
        fx: "comment-on-work-item",
      },
      {
        id: "gitlab",
        name: "GitLab",
        host: "gitlab.com · self-managed",
        c: "#e6edf3",
        trig: [["merge-request-opened"], ["pipeline-updated"]],
        tools: [["get-merge-request", 1], ["get-pipeline"]],
        safe: [["add-merge-request-note", 1]],
        sel: "[get-merge-request]",
        reads: ["get-merge-request"],
        fx: "add-merge-request-note",
      },
    ];
    const CATALOG = ["Linear", "Jira", "Azure DevOps", "Slack", "Teams", "Confluence", "Sentry", "ServiceNow", "GitLab", "PagerDuty", "Datadog", "Zendesk", "Notion", "Asana"];
    const K = "#ff7b72",
      D = "#656c76",
      T = "#f0f6fc",
      V = "#a5d6ff";
    const R = "var(--r)",
      Wr = "var(--w)";

    // declaration card
    const cardFile = h("em");
    const body = h("div", { class: "cn-body" });
    const card = h("div", { class: "cn-card" }, h("div", { class: "cn-tab" }, "connectors/", cardFile, ".md"), body);
    let pick = 0;
    const chips = (list, k) =>
      h(
        "div",
        { class: "cn-chips" },
        list.map(([l, s]) => h("span", { class: `cn-chip ${k}${s === 1 ? " pick" : ""}${s === "+" ? " more" : ""}`, "--i": s === 1 ? pick++ : 0 }, l))
      );
    const sec = (label, ...kids) => h("div", { class: "cn-sec" }, h("small", {}, label), ...kids);
    const buildCard = p => {
      pick = 0;
      cardFile.textContent = p.id;
      body.replaceChildren(
        sec("endpoint", h("div", { class: "cn-host" }, p.host)),
        // reader secret serves the reads, writer secret only the safe-outputs job
        sec("credentials", h("div", { class: "cn-chips" }, h("span", { class: "cn-chip r pick", "--i": 0 }, "reader"), h("span", { class: "cn-chip w pick", "--i": 3 }, "writer"))),
        sec("triggers · not selected", chips(p.trig, "")),
        sec("tools · read", chips(p.tools, "r")),
        sec("safe-outputs · write", chips(p.safe, "w"))
      );
      body.classList.remove("swap");
      void body.offsetWidth;
      body.classList.add("swap");
    };

    // workflow editor: five slots retype per provider
    const slot = k => h("span", { class: "cn-v", "--k": k });
    const S = [slot("var(--pc)"), slot(R), slot(R), slot(Wr), slot(Wr)];
    const LINES = [
      [["---", D]],
      [
        ["on: ", K],
        ["workflow_dispatch", V],
      ],
      [["imports:", K]],
      [["  - ", K], [".github/workflows/connectors/", V], S[0], [".md", V]],
      [["tools:", K]],
      [["  ", K], S[1], [": ", K], S[2]],
      [["safe-outputs:", K]],
      [
        ["  staged: ", K],
        ["true", V],
      ],
      [["  ", K], S[3], ["-", K], S[4], [":", K]],
      [["---", D]],
      [["# Intake handoff", T]],
      [["Read the approved item. Propose one update.", T]],
    ];
    const HOT = { 3: "var(--pc)", 5: R, 8: Wr };
    const rows = LINES.map((parts, i) =>
      h(
        "div",
        { class: "cn-row" + (HOT[i] ? " hot" : ""), "--k": HOT[i] || "transparent" },
        h("span", { class: "no" }, String(i + 1)),
        h(
          "span",
          {},
          parts.map(p => (p instanceof Node ? p : h("span", { style: { color: p[1] } }, p[0])))
        )
      )
    );
    const ed = h("div", { class: "cn-ed" }, h("div", { class: "cn-tab" }, "intake.md", h("span", {}, "SYNTHETIC")), h("div", { class: "cn-code" }, rows));
    const target = p => [p.id, p.id, p.sel, p.id, p.fx];

    // run time: provider ← reads ← agent → proposal → safe-outputs job → write → provider
    const rt = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    rt.setAttribute("class", "cn-rt");
    rt.setAttribute("viewBox", "0 0 450 520");
    rt.replaceChildren(
      ...deckChildren([
        "\n      ",
        svgElement("path", { class: "e r", id: "cnRead", d: "M150 100 C150 190 98 210 98 300" }),
        "\n      ",
        svgElement("path", { class: "e p", id: "cnProp", d: "M195 410 H255" }),
        "\n      ",
        svgElement("path", { class: "e w", id: "cnWrite", d: "M352 300 C352 210 300 190 300 100" }),
        "\n      ",
        svgElement("rect", { class: "box pv", x: "70", y: "0", width: "310", height: "100", rx: "18", style: "--k:var(--pc)" }),
        "\n      ",
        svgElement("text", { class: "t pvt", x: "225", y: "46", "text-anchor": "middle" }),
        "\n      ",
        svgElement("text", { class: "s", x: "225", y: "76", "text-anchor": "middle" }),
        "\n      ",
        svgElement("text", { class: "m", x: "20", y: "196", style: "fill:var(--r)" }, "read"),
        "\n      ",
        svgElement("text", { class: "m", x: "430", y: "196", "text-anchor": "end", style: "fill:var(--w)" }, "write"),
        "\n      ",
        svgElement("text", { class: "m", x: "225", y: "438", "text-anchor": "middle", style: "fill:#9198a1;font-size:12px" }, "propose"),
        "\n      ",
        svgElement("rect", { class: "box ag", x: "0", y: "300", width: "195", height: "220", rx: "18", style: "--k:var(--r)" }),
        "\n      ",
        svgElement("text", { class: "t", x: "20", y: "340" }, "Agent"),
        "\n      ",
        svgElement("text", { class: "s", x: "20", y: "366" }, "sandbox"),
        "\n      ",
        svgElement("text", { class: "m tl", x: "20", y: "404", style: "fill:var(--r)" }),
        "\n      ",
        svgElement("text", { class: "m tl", x: "20", y: "430", style: "fill:var(--r)" }),
        "\n      ",
        svgElement("text", { class: "s cnt", x: "20", y: "472" }),
        "\n      ",
        svgElement("text", { class: "s", x: "20", y: "500" }, "no writer secret"),
        "\n      ",
        svgElement("rect", { class: "box so", x: "255", y: "300", width: "195", height: "220", rx: "18", style: "--k:var(--w)" }),
        "\n      ",
        svgElement("text", { class: "t", x: "275", y: "340" }, "Safe outputs"),
        "\n      ",
        svgElement("text", { class: "s", x: "275", y: "366" }, "separate job"),
        "\n      ",
        svgElement("text", { class: "m fx", x: "275", y: "404", style: "fill:var(--w)" }),
        "\n      ",
        svgElement("text", { class: "m fx", x: "275", y: "430", style: "fill:var(--w)" }),
        "\n      ",
        svgElement("text", { class: "s", x: "275", y: "472" }, "writer secret"),
        "\n      ",
        svgElement("text", { class: "s", x: "275", y: "500", style: "fill:var(--w)" }, "staged · max 1"),
        "\n      ",
        svgElement("circle", { class: "pk", r: "9", style: "fill:var(--r);filter:drop-shadow(0 0 8px color-mix(in srgb, var(--r) 33%, transparent))" }),
        "\n      ",
        svgElement("circle", { class: "pk", r: "9", style: "fill:#f0f6fc;filter:drop-shadow(0 0 8px #f0f6fc55)" }),
        "\n      ",
        svgElement("circle", { class: "pk", r: "9", style: "fill:var(--w);filter:drop-shadow(0 0 8px color-mix(in srgb, var(--w) 33%, transparent))" }),
      ])
    );
    const [pvName, pvHost] = rt.querySelectorAll("text");
    const toolEls = rt.querySelectorAll(".tl"),
      fxEls = rt.querySelectorAll(".fx"),
      cnt = rt.querySelector(".cnt"),
      boxes = rt.querySelectorAll(".box"),
      pks = rt.querySelectorAll(".pk"),
      paths = ["cnRead", "cnProp", "cnWrite"].map(id => rt.querySelector("#" + id));
    // fit a mono label into a box by shrinking its font (about 0.66em per glyph)
    const fitText = (t, s, w = 160) => {
      t.textContent = s;
      t.style.fontSize = `${Math.min(16, Math.max(11, w / (s.length * 0.66)))}px`;
    };
    // a single long name wraps over both lines at its last hyphen that keeps the head short
    const wrap = names => {
      if (names.length > 1 || names[0].length <= 15) return names;
      const n = names[0],
        i = n.lastIndexOf("-", 14);
      return [n.slice(0, i + 1), n.slice(i + 1)];
    };
    const buildRt = p => {
      pvName.textContent = p.name;
      pvHost.textContent = p.host;
      const tl = wrap(p.reads);
      toolEls.forEach((t, i) => fitText(t, tl[i] || ""));
      cnt.textContent = `${p.reads.length} reader${p.reads.length > 1 ? "s" : ""} exposed`;
      fitText(fxEls[0], p.id + "-");
      fitText(fxEls[1], p.fx);
    };

    const cols = [
      [110, "1", "Declare once", "endpoint · credentials · capabilities", ".2s"],
      [600, "2", "Select per workflow", "importing alone grants nothing", ".3s"],
      [1360, "3", "Expose only the selection", "reads in the sandbox · writes in a job", ".4s"],
    ].map(([x, n, t, s, d]) => h("div", { class: "cn-col", "--d": d, style: { left: `${x}px` } }, h("b", {}, h("i", {}, n), t), h("span", {}, s)));
    const cat = CATALOG.map(n => h("span", { class: "cn-p" }, n));
    const el = h(
      "section",
      { class: "slide cn" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Bring any service in · one reviewable YAML contract"), h("h2", {}, letters("Connectors", "l-grad"))),
      cols,
      card,
      ed,
      rt,
      h("div", { class: "cn-cat" }, h("small", {}, "14 declarations"), cat)
    );

    let cur = 0,
      phase = "hold",
      since = 0,
      holdAt = 0,
      typed = [],
      lens = null;
    const setProvider = i => {
      cur = i;
      const p = PV[i];
      el.style.setProperty("--pc", p.c);
      buildCard(p);
      buildRt(p);
      cat.forEach(c => c.classList.toggle("on", c.textContent === p.name));
    };
    const paint = () => S.forEach((s, i) => (s.textContent = typed[i]));
    const SEG = [
      [300, 1300],
      [1600, 2300],
      [2600, 3700],
    ];
    const HOLD = 5200;
    const packets = t => {
      lens ??= paths.map(p => p.getTotalLength());
      const e = phase === "hold" ? t - holdAt : -1;
      SEG.forEach(([a, b], i) => {
        const u = (e - a) / (b - a),
          on = u >= 0 && u <= 1;
        pks[i].style.opacity = on ? 1 : 0;
        if (on) {
          const pt = paths[i].getPointAtLength(u * lens[i]);
          pks[i].setAttribute("cx", pt.x);
          pks[i].setAttribute("cy", pt.y);
        }
      });
      // light the box a packet just reached: agent after the read, job after the proposal, provider after the write
      const near = at => e >= at && e < at + 700;
      boxes[1].classList.toggle("hot", near(SEG[0][1]));
      boxes[2].classList.toggle("hot", near(SEG[1][1]));
      boxes[0].classList.toggle("hot", near(SEG[2][1]));
    };
    const reset = () => {
      phase = "hold";
      since = holdAt = 0;
      setProvider(0);
      typed = target(PV[0]);
      paint();
      packets(0);
      card.classList.add("lit");
    };
    const still = () => {
      phase = "hold";
      typed = target(PV[cur]);
      paint();
      packets(holdAt);
      card.classList.add("lit");
    };
    return {
      group: "enterprise",
      key: "connectors",
      experimental: "connectors",
      evidence: {
        kind: "yaml",
        title: "A real workflow importing a connector",
        file: ".github/workflows/smoke-issues.md",
        first: 19,
        lines: ['  - uses: ".github/workflows/connectors/linear.md"', "    with:", "      writer-secret: LINEAR_API_KEY", "      create-team-secret: LINEAR_TEAM_ID", '      create-project-slug: "810f57a7e383"'],
        mark: [19, 21],
        note: "This repository's issues smoke test imports the Linear connector and passes its own inputs, such as the writer secret's name; its safe-outputs then list only the writes it needs.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/smoke-issues.md?plain=1#L19-L23",
      },
      notes:
        "What: Experimental: a synthetic workflow and illustrative request flow; capability names come from real declarations. A connector is a Markdown file declaring one service's endpoint, separate reader and writer secret names, grants, triggers, read tools and writes. A workflow imports it and selects only what it needs; importing alone grants nothing.\nWhy: The agent sees only the chosen readers and holds no writer secret; a separate safe-outputs job performs the write, here staged as a preview.\nWhen: Use one when a workflow must work with a tracker outside GitHub, such as Jira, Linear or GitLab.",
      enter: reset,
      still,
      tick(t) {
        if (!since) since = holdAt = t;
        const e = t - since;
        if (phase === "hold" && e > HOLD) {
          phase = "del";
          since = t;
          card.classList.remove("lit");
        } else if (phase === "del" && e > 14) {
          since = t;
          const i = typed.findLastIndex(s => s.length);
          if (i >= 0) typed[i] = typed[i].slice(0, -1);
          else {
            phase = "type";
            setProvider((cur + 1) % PV.length);
            sfx.pop(cur * 2);
          }
          paint();
        } else if (phase === "type" && e > 40) {
          since = t;
          const goal = target(PV[cur]),
            i = typed.findIndex((s, j) => s !== goal[j]);
          if (i >= 0) {
            typed[i] = goal[i].slice(0, typed[i].length + 1);
            sfx.key(0.6);
          } else {
            phase = "hold";
            holdAt = t;
            card.classList.add("lit");
          }
          paint();
        }
        packets(t);
      },
      el,
    };
  },
});
