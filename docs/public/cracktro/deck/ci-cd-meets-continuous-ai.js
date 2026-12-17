window.CracktroDeck.slide({
  id: "ci-cd-meets-continuous-ai",
  scope: true,
  build: ({ DOCS_URL, deckChildren, h, letters, resetIndex, svgElement }) => {
    // Built on GitHub Actions
    resetIndex();
    const ga = "GITHUB ACTIONS ✦ AGENTIC WORKFLOWS ✦ ";
    // One repository's Actions tab: a CI run (build, test, deploy) opens up and an agent step is inserted into the same pipeline.
    // [title, subtitle, file, trigger, result, jobs: [card, name, detail, ms, agentic, log lines]]
    const GA_RUNS = [
      [
        "CI",
        "build · test · deploy",
        "ci.yml",
        "on: push",
        "✓ All checks passed",
        [
          [0, "build", "npm run build", 1300, 0, ["Checked out acme/app@main", "> app@1.4.0 build", "Compiling 248 modules…", "✓ Built dist/ in 3.1s"]],
          [2, "test", "npm test", 1300, 0, ["PASS  src/api.test.ts", "PASS  src/ui.test.ts", "Tests: 132 passed, 132 total"]],
          [3, "deploy", "upload artifact", 900, 0, ["Uploading dist.zip (1.2 MB)", "✓ Artifact uploaded"]],
        ],
      ],
      [
        "Issue triage",
        "agentic workflow",
        "triage.md → triage.lock.yml",
        "on: issues",
        "✓ Issue #42 triaged",
        [
          [0, "activation", "role · sanitize", 1100, 0, ["Event: issues.opened #42", "Actor has triage role ✓", "Sanitized issue body → prompt"]],
          [1, "agent", "copilot · sandbox", 2600, 1, ["Firewall: 3 allowed domains", "Reading issue #42…", "Searching related code…", "Proposal: label bug + comment", "Wrote safe outputs (read-only token)"]],
          [2, "detection", "threat scan", 1200, 0, ["Scanning agent output…", "No prompt injection found", "No secrets found ✓"]],
          [3, "safe-outputs", "label · comment", 1100, 0, ["add_labels: bug", "add_comment on #42", "✓ Posted with scoped write token"]],
        ],
      ],
    ];
    // card x in the CI layout (agent card absent) and in the agentic layout
    const GA_XA = [272, 385, 497, 722],
      GA_XB = [160, 385, 610, 835],
      GA_W = 200,
      GA_Y = 268,
      GA_CY = GA_Y + 60;
    const gaSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    gaSvg.setAttribute("class", "ga-svg");
    gaSvg.setAttribute("viewBox", "0 0 1080 732");
    gaSvg.setAttribute("role", "img");
    gaSvg.setAttribute("aria-label", "Illustrative repository Actions tab: an agent step is inserted into a build, test and deploy workflow, turning it into an agentic workflow with activation, agent, detection and safe-outputs jobs");
    gaSvg.replaceChildren(
      ...deckChildren([
        "\n      ",
        svgElement("rect", { x: "0", y: "0", width: "1080", height: "732", fill: "#0d1117" }),
        "\n      ",
        svgElement("path", { d: "M40 40h16v24h-16z M44 46h8 M44 52h8", stroke: "#9198a1", "stroke-width": "2", fill: "none" }),
        "\n      ",
        svgElement(
          "text",
          { x: "72", y: "60", class: "ga-mono", "font-size": "26" },
          svgElement("tspan", { fill: "#4493f8" }, "acme"),
          svgElement("tspan", { fill: "#9198a1" }, " / "),
          svgElement("tspan", { fill: "#4493f8", "font-weight": "700" }, "app")
        ),
        "\n      ",
        svgElement(
          "g",
          { "font-size": "20" },
          "\n        ",
          svgElement("text", { x: "40", y: "118", fill: "#9198a1" }, "‹› Code"),
          svgElement("text", { x: "150", y: "118", fill: "#9198a1" }, "Issues"),
          "\n        ",
          svgElement("text", { x: "240", y: "118", fill: "#9198a1" }, "Pull requests"),
          svgElement("text", { x: "400", y: "118", fill: "#f0f6fc", "font-weight": "700" }, "▶ Actions"),
          "\n      "
        ),
        "\n      ",
        svgElement("rect", { x: "392", y: "134", width: "114", height: "4", rx: "2", fill: "#f78166" }),
        "\n      ",
        svgElement("line", { x1: "0", y1: "138", x2: "1080", y2: "138", stroke: "#3d444d" }),
        "\n      ",
        svgElement(
          "g",
          { class: "ga-head" },
          "\n        ",
          svgElement("circle", { class: "ga-hdot", cx: "52", cy: "190", r: "10" }),
          "\n        ",
          svgElement("text", { x: "74", y: "199", "font-size": "30", "font-weight": "700", class: "ga-title" }),
          "\n        ",
          svgElement("text", { x: "74", y: "232", "font-size": "18", class: "ga-mono ga-file", fill: "#9198a1" }),
          "\n        ",
          svgElement("text", { x: "1040", y: "199", "font-size": "18", "text-anchor": "end", class: "ga-mono ga-note", fill: "#ab7df8" }, "same runner · same logs · same checks"),
          "\n      "
        ),
        "\n      ",
        svgElement("circle", { cx: "96", cy: String(GA_CY), r: "34", fill: "#151b23", stroke: "#3d444d", "stroke-width": "2" }),
        "\n      ",
        svgElement("text", { x: "96", y: String(GA_CY + 8), "font-size": "22", "text-anchor": "middle", fill: "#9198a1" }, "⚡"),
        "\n      ",
        svgElement("text", { x: "96", y: String(GA_Y + 128), "font-size": "17", "text-anchor": "middle", class: "ga-mono ga-on", fill: "#9198a1" }),
        "\n      ",
        [0, 1, 2, 3, 4].map(() => svgElement("line", { class: "ga-edge", y1: String(GA_CY), y2: String(GA_CY) })),
        "\n      ",
        [0, 1, 2, 3].map(() =>
          svgElement(
            "g",
            { class: "ga-card" },
            "\n          ",
            svgElement("text", { class: "ga-tag", x: String(GA_W / 2), y: String(GA_Y - 16), "text-anchor": "middle", "font-size": "18", "font-weight": "700" }, "✦ AGENTIC STEP"),
            "\n          ",
            svgElement("rect", { class: "box", x: "0", y: String(GA_Y), width: String(GA_W), height: "120", rx: "12" }),
            "\n          ",
            svgElement("circle", { class: "ring", cx: "28", cy: String(GA_Y + 34), r: "11" }),
            "\n          ",
            svgElement("path", { class: "chk", d: "M22 " + String(GA_Y + 34) + "l4 4 8-8", fill: "none", stroke: "#fff", "stroke-width": "3", "stroke-linecap": "round", "stroke-linejoin": "round" }),
            "\n          ",
            svgElement(
              "g",
              { class: "lbl" },
              "\n            ",
              svgElement("text", { class: "nm", x: "50", y: String(GA_Y + 42), "font-size": "22", "font-weight": "700" }),
              "\n            ",
              svgElement("text", { class: "sub ga-mono", x: "20", y: String(GA_Y + 90), "font-size": "16", fill: "#9198a1" }),
              "\n          "
            ),
            "\n        "
          )
        ),
        "\n      ",
        svgElement("rect", { x: "40", y: "452", width: "1000", height: "244", rx: "10", fill: "#010409", stroke: "#3d444d" }),
        "\n      ",
        svgElement("text", { x: "64", y: "488", "font-size": "20", "font-weight": "700", class: "ga-mono ga-logh" }),
        "\n      ",
        svgElement("line", { x1: "40", y1: "504", x2: "1040", y2: "504", stroke: "#21262d" }),
        "\n      ",
        [0, 1, 2, 3, 4, 5].map(i => svgElement("text", { class: "ga-mono ga-ln", x: "64", y: String(540 + i * 28), "font-size": "18" })),
      ])
    );
    const gq = s => gaSvg.querySelector(s),
      gqa = s => [...gaSvg.querySelectorAll(s)];
    const gaGlow = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    gaGlow.setAttribute("class", "ga-glow");
    gaGlow.setAttribute("viewBox", "0 0 1080 732");
    gaGlow.setAttribute("aria-hidden", "true");
    gaGlow.replaceChildren(
      ...deckChildren([
        svgElement(
          "mask",
          { id: "gaGlowM", maskUnits: "userSpaceOnUse", x: "-80", y: String(GA_Y - 80), width: String(GA_W + 160), height: "280" },
          svgElement("rect", { x: "-80", y: String(GA_Y - 80), width: String(GA_W + 160), height: "280", fill: "#fff" }),
          svgElement("rect", { x: "0", y: String(GA_Y), width: String(GA_W), height: "120", rx: "12", fill: "#000" })
        ),
        "\n      ",
        svgElement("g", {}, svgElement("g", { mask: "url(#gaGlowM)" }, svgElement("rect", { x: "0", y: String(GA_Y), width: String(GA_W), height: "120", rx: "12" }))),
      ])
    );
    const gaGlowG = gaGlow.querySelector("g");
    const gaCards = gqa(".ga-card"),
      gaEdges = gqa(".ga-edge"),
      gaLines = gqa(".ga-ln");
    gaCards[1].classList.add("ag");
    let gaT0 = 0,
      gaPhase = -1,
      gaKey = "",
      gaM = -1;
    const gaLabel = p => {
      const [title, sub, file, on, , jobs] = GA_RUNS[p];
      gaPhase = p;
      gaKey = "";
      gaSvg.classList.toggle("ga-aw", p === 1);
      gq(".ga-title").textContent = `${title} · ${sub}`;
      gq(".ga-file").textContent = file;
      gq(".ga-on").textContent = on;
      for (const [c, nm, sub2] of jobs) {
        gaCards[c].querySelector(".nm").textContent = nm;
        gaCards[c].querySelector(".sub").textContent = sub2;
      }
    };
    const gaEase = x => (x <= 0 ? 0 : x >= 1 ? 1 : x * x * (3 - 2 * x));
    // m: 0 = CI layout, 1 = agentic layout. The pipeline opens up, then the agent card drops into the gap.
    const gaLayout = m => {
      if (m === gaM) return;
      gaM = m;
      const s = gaEase(m / 0.55),
        a = gaEase((m - 0.4) / 0.6),
        x = GA_XA.map((xa, i) => xa + (GA_XB[i] - xa) * s),
        r = i => x[i] + GA_W;
      gaCards.forEach((c, i) => c.setAttribute("transform", `translate(${x[i]} ${i === 1 ? (1 - a) * -190 : 0})`));
      gaCards[1].style.opacity = a;
      // label cross-fade for cards that change role
      const lo = Math.abs(2 * Math.min(1, Math.max(0, (m - 0.15) / 0.7)) - 1);
      for (const i of [0, 2, 3]) gaCards[i].querySelector(".lbl").style.opacity = m > 0 && m < 1 ? lo : 1;
      // [x1, x2, opacity]: trigger→first, first→test (CI bridge), first→agent, agent→detection, test→last
      [
        [130, x[0], 1],
        [r(0), x[2], 1 - a],
        [r(0), x[1], a],
        [r(1), x[2], a],
        [r(2), x[3], 1],
      ].forEach(([x1, x2, o], i) => {
        gaEdges[i].setAttribute("x1", x1);
        gaEdges[i].setAttribute("x2", x2);
        gaEdges[i].style.opacity = o;
      });
    };
    // e: ms into the run of phase p (Infinity = finished, -1 = queued)
    const gaRender = (p, e) => {
      const jobs = GA_RUNS[p][5];
      let s = 0,
        cur = -1;
      const log = [],
        st = [0, 0, 0, 0];
      for (const [c, nm, , ms, ag, lines] of jobs) {
        const a = s;
        s += ms;
        if (e < a) continue;
        const n = e >= s ? lines.length : Math.min(lines.length, 1 + Math.floor(((e - a) / ms) * lines.length));
        log.push(...lines.slice(0, n).map(l => [nm, l]));
        if (e < s) ((st[c] = 1), (cur = [nm, ag]));
        else st[c] = 2;
      }
      const done = e >= s;
      const key = `${p}|${st.join("")}|${log.length}|${done}`;
      if (key === gaKey) return;
      gaKey = key;
      gaCards.forEach((c, i) => {
        c.classList.toggle("run", st[i] === 1);
        c.classList.toggle("ok", st[i] === 2);
      });
      // the agent card only runs in the settled agentic layout, so its glow takes the card's position once as it starts
      if (st[1] === 1 && !gaGlow.classList.contains("run")) gaGlowG.setAttribute("transform", gaCards[1].getAttribute("transform"));
      gaGlow.classList.toggle("run", st[1] === 1);
      const started = e >= 0;
      [started, st[0] === 2, st[0] === 2, st[1] === 2, st[2] === 2].forEach((on, i) => gaEdges[i].classList.toggle("on", on));
      gaSvg.classList.toggle("ga-done", done);
      gaSvg.classList.toggle("ga-running", started && !done);
      const lh = gq(".ga-logh");
      lh.textContent = done ? GA_RUNS[p][4] : cur ? `▾ ${cur[0]}` : "Queued…";
      lh.setAttribute("fill", done ? "#3fb950" : cur && cur[1] ? "#ab7df8" : "#f0f6fc");
      const tail = log.slice(-gaLines.length);
      gaLines.forEach((t, i) => {
        const l = tail[i];
        t.textContent = l ? `${l[0].padEnd(13)}${l[1]}` : "";
        t.setAttribute("fill", l && i === tail.length - 1 && !done ? "#f0f6fc" : "#9198a1");
      });
    };
    const GA_START = 1600,
      GA_HOLD = [1800, 2600],
      GA_MORPH = 1600;
    const gaLen = p => GA_RUNS[p][5].reduce((a, j) => a + j[3], 0) + GA_HOLD[p];
    return {
      group: "platform",
      evidence: {
        kind: "yaml",
        title: "A real agent job in a compiled lock file",
        file: ".github/workflows/go-fan.lock.yml",
        first: 580,
        lines: [
          "  agent:",
          "    name: agent",
          "    needs: activation",
          "    if: >",
          "      needs.activation.outputs.daily_ai_credits_exceeded != 'true' && needs.activation.outputs.daily_ai_credits_guardrail_status != 'quota_blocked'",
          "    runs-on: ubuntu-latest",
          "    # Permissions for the agent job (workflow permissions default to none).",
          "    permissions:",
          "      contents: read",
        ],
        mark: [580, 582, 585],
        note: "In a compiled lock file the agent is an ordinary Actions job: it waits for the activation job and runs on a standard ubuntu-latest runner with read-only permissions.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/go-fan.lock.yml?plain=1#L580-L588",
      },
      key: "continuous-ai",
      enter() {
        gaT0 = CracktroDeck.now();
        gaM = -1;
        gaSvg.classList.remove("ga-flip");
        gaLabel(0);
        gaLayout(0);
        gaRender(0, -1);
      },
      tick() {
        const u = CracktroDeck.now() - gaT0 - GA_START,
          A = gaLen(0),
          B = gaLen(1),
          cyc = A + B + 2 * GA_MORPH;
        if (u < 0) return gaRender(0, -1);
        const c = u % cyc;
        let p = 0,
          e = c,
          m = 0;
        if (c >= A && c < A + GA_MORPH) {
          m = (c - A) / GA_MORPH;
          p = m < 0.5 ? 0 : 1;
          e = p ? -1 : Infinity;
        } else if (c >= A + GA_MORPH && c < A + GA_MORPH + B) ((p = 1), (e = c - A - GA_MORPH), (m = 1));
        else if (c >= A + GA_MORPH + B) {
          m = 1 - (c - A - GA_MORPH - B) / GA_MORPH;
          p = m >= 0.5 ? 1 : 0;
          e = p ? Infinity : -1;
        }
        if (p !== gaPhase) gaLabel(p);
        gaSvg.classList.toggle("ga-flip", m > 0 && m < 1);
        gaLayout(m);
        gaRender(p, e);
      },
      notes:
        "What: An illustrative, synthetic Actions run, not a real repository: a familiar build, test and deploy pipeline, then the same pipeline with an agentic stage inserted: activation, agent, threat detection and safe outputs (the jobs that apply an agent's proposed writes).\nWhy: The agent shares the runner, logs and checks you already operate, so you can reuse existing operations and audit trails.\nWhen: Choose this when a task needs judgement but belongs in an existing pipeline. See the public documentation for setup and availability.",
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "ga-bg" }, h("div", {}, ga + ga), h("div", {}, ga + ga)),
        h("div", { class: "ga-copy" }, h("div", { class: "badge" }, "● GITHUB ACTIONS"), h("h2", {}, letters("CI/CD meets"), h("br"), letters("Continuous AI", "l-grad"))),
        h(
          "div",
          { class: "shot-wrap" },
          h(
            "div",
            { class: "shot" },
            h("div", { class: "bar" }, h("i", { style: { background: "#3d444d" } }), h("i", { style: { background: "#3d444d" } }), h("i", { style: { background: "#3d444d" } }), h("div", { class: "url" }, DOCS_URL.replace("https://", ""))),
            gaSvg,
            gaGlow,
            h("div", { class: "glare" })
          )
        )
      ),
    };
  },
});
