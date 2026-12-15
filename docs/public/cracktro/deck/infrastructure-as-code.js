window.CracktroDeck.slide({
  id: "infrastructure-as-code",
  scope: true,
  build: ({ deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Infrastructure as code: Code ↔ consequence split staged as a transform pipeline. A synthetic triage.md on the left;
    // each press lights one frontmatter block and the excerpt the compiler writes for it in triage.lock.yml (real
    // compiler output, excerpted): an ordinary trigger, read-only agent permissions, the AWF firewall step and a separate
    // safe_outputs write job. The last press lights the lock file's whole job chain: plain Actions YAML, committed with
    // its source.
    resetIndex();
    const B = "#79c0ff",
      LAST = 4;
    const sp = s => s.replace(/ /g, "\u00a0");
    // [source line, row it compiles into]
    const SRC = [
      ["---"],
      ["on:", 0],
      ["  issues:", 0],
      ["    types: [opened]", 0],
      ["permissions:", 1],
      ["  contents: read", 1],
      ["  issues: read", 1],
      ["engine: copilot"],
      ["network:", 2],
      ["  allowed: [defaults, node]", 2],
      ["safe-outputs:", 3],
      ["  add-comment:", 3],
      ["---"],
      ["# Triage new issues"],
      ["Read the issue, then post one comment."],
    ];
    // [lock excerpt lines, consequence title, consequence detail lines, jobs it lights]
    const ROWS = [
      [["on:", "  issues:", "    types:", "      - opened"], "An ordinary Actions trigger", ["same events, same Actions tab,", "same run logs"], []],
      [["permissions: {}", "  agent:", "    permissions:", "      contents: read", "      issues: read"], "The agent job can only read", ["every job starts from {} and", "gets only the scopes it declares"], ["agent"]],
      [
        ["  agent:", "    - name: Execute GitHub Copilot CLI", "        printf … allowDomains … npmjs.org …", "        awf --config awf-config.json -- …"],
        "The agent runs inside a firewall",
        ["an ordinary step in the agent job;", "only listed domains get out"],
        ["agent"],
      ],
      [["  safe_outputs:", "    needs: [activation, agent, detection]", "    permissions:", "      issues: write"], "Writes happen in a separate job", ["it runs only after threat", "detection passes"], ["detection", "safe_outputs"]],
    ];
    const JOBS = ["pre_activation", "activation", "agent", "detection", "safe_outputs", "conclusion"];
    const sy = i => 92 + i * 39;
    const RX = 780,
      RW = 920,
      ry = k => 118 + k * 146,
      RH = 134;
    let g = svgElement(
      "defs",
      {},
      svgElement("marker", { id: "iac-ah", viewBox: "0 0 10 10", refX: "8", refY: "5", markerWidth: "7", markerHeight: "7", orient: "auto" }, svgElement("path", { "data-cracktro-arrow": "ignore", d: "M0 0L10 5L0 10z", fill: String(B) }))
    );
    // the source you write
    g = [g, [svgElement("rect", { class: "card iac-src", x: "0", y: "0", width: "620", height: "700", rx: "14" }), svgElement("text", { class: "k", x: "24", y: "38" }, "triage.md · you write")]];
    ROWS.forEach((_, k) => {
      const ls = SRC.map((r, i) => (r[1] === k ? i : -1)).filter(i => i >= 0);
      g = [
        g,
        svgElement("rect", {
          class: "iac-hl x",
          "data-s": String(k),
          "data-e": String(k + 1),
          x: "12",
          y: String(sy(ls[0]) - 26),
          width: "596",
          height: String((ls.length - 1) * 39 + 36),
          rx: "8",
          style: "--hc:" + String(B) + ";fill:" + String(B) + "1f;stroke:" + String(B),
        }),
      ];
    });
    SRC.forEach(([t], i) => {
      const c = t.startsWith("#") ? "#f0f6fc" : i > 12 ? "#9198a1" : null;
      g = [g, svgElement("text", { class: "iac-s", x: "28", y: String(sy(i)), ...(c ? { style: "fill:" + String(c) } : {}) }, sp(t))];
    });
    // the compile step and the lock file it writes
    g = [
      g,
      [
        svgElement("text", { class: "k", x: "700", y: "64", "text-anchor": "middle", style: "fill:" + String(B) }, "gh aw"),
        svgElement("text", { class: "k", x: "700", y: "86", "text-anchor": "middle", style: "fill:" + String(B) }, "compile"),
      ],
    ];
    g = [g, [svgElement("rect", { class: "card iac-lock", x: String(RX), y: "0", width: String(RW), height: "100", rx: "14" }), svgElement("text", { class: "k", x: String(RX + 24), y: "38" }, "triage.lock.yml · the compiler writes")]];
    g = [g, svgElement("text", { class: "k x", "data-s": String(LAST), x: String(RX + RW - 24), y: "38", "text-anchor": "end", style: "fill:" + String(B) + ";--hc:" + String(B) }, "6 plain Actions jobs")];
    let jx = RX + 24;
    const pills = JOBS.map((j, i) => {
      const w = j.length * 9 + 26;
      if (i) g = [g, svgElement("text", { class: "iac-ch", x: String(jx - 9), y: "79", "text-anchor": "middle" }, "›")];
      g = [
        g,
        svgElement(
          "g",
          { class: "iac-job", "data-job": String(j) },
          svgElement("rect", { x: String(jx), y: "56", width: String(w), height: "32", rx: "16" }),
          svgElement("text", { x: String(jx + w / 2), y: "78", "text-anchor": "middle" }, j)
        ),
      ];
      jx += w + 18;
      return j;
    });
    ROWS.forEach(([lock, title, detail], k) => {
      const y = ry(k),
        ls = SRC.map((r, i) => (r[1] === k ? i : -1)).filter(i => i >= 0),
        sm = sy(ls[0]) - 26 + ((ls.length - 1) * 39 + 36) / 2,
        lh = lock.length > 4 ? 22 : 25;
      g = [
        g,
        svgElement("path", {
          class: "ln iac-wire x",
          "data-s": String(k),
          pathLength: "1",
          d: "M612 " + String(sm) + " C700 " + String(sm) + " 690 " + String(y + RH / 2) + " " + String(RX - 6) + " " + String(y + RH / 2),
          "marker-end": "url(#iac-ah)",
          style: "stroke:" + String(B) + ";--hc:" + String(B),
        }),
      ];
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "x", "data-s": String(k), style: "--hc:" + String(B) })),
          svgElement("rect", { class: "iac-row", x: String(RX), y: String(y), width: String(RW), height: String(RH), rx: "14", style: "stroke:" + String(B) }),
        ],
      ];
      lock.forEach((t, i) => (g = [g, svgElement("text", { class: "iac-c", x: String(RX + 22), y: String(y + 32 + i * lh) }, sp(t))]));
      g = [g, svgElement("path", { d: "M" + String(RX + 478) + " " + String(y + 20) + " V" + String(y + RH - 20), style: "stroke:#3d444d;stroke-width:1.5" })];
      g = [g, svgElement("text", { class: "t", x: String(RX + 500), y: String(y + 50) }, title)];
      detail.forEach((t, i) => (g = [g, svgElement("text", { class: "iac-d", x: String(RX + 500), y: String(y + 84 + i * 24) }, t)]));
      g = [g, endGroup];
    });
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "xsv iac-sv");
    svg.setAttribute("viewBox", "0 0 1700 700");
    svg.setAttribute("role", "img");
    svg.replaceChildren(...deckChildren(g));
    const ARIA = [
      "Illustrative workflow triage.md; the lock lines are real compiler output, excerpted. The on: issues, types opened trigger compiles to the same on: block in triage.lock.yml: an ordinary Actions trigger with the same events, Actions tab and run logs.",
      "permissions contents read and issues read compile to permissions: {} for the workflow and read-only permissions on the agent job: every job starts from nothing and gets only the scopes it declares.",
      "network allowed defaults and node compiles to an awf-config.json allow list and an Execute GitHub Copilot CLI step that runs the agent through the AWF firewall: an ordinary step in the agent job, and only listed domains get out.",
      "safe-outputs add-comment compiles to a separate safe_outputs job with issues: write that needs the agent and detection jobs, so writes run only after threat detection passes.",
      "The lock file is six plain Actions jobs: pre_activation, activation, agent, detection, safe_outputs and conclusion. Commit triage.md and triage.lock.yml together; review the YAML in a pull request, and it runs wherever your Actions run.",
    ];
    const parts = [...svg.querySelectorAll("[data-s]")];
    const jobs = [...svg.querySelectorAll(".iac-job")];
    const lockCard = svg.querySelector(".iac-lock");
    const cap = h("div", { class: "xcap iac-cap" }, h("b", {}, "Commit both files"), h("span", {}, "review the YAML in a pull request"), h("span", {}, "run it wherever your Actions run"));
    let cur = 0;
    const show = k => {
      cur = k;
      parts.forEach(q => {
        const s = +q.dataset.s,
          e = q.dataset.e === undefined ? Infinity : +q.dataset.e;
        q.classList.toggle("on", s <= k && k < e);
        q.classList.toggle("now", s === k);
      });
      const lit = k >= LAST ? JOBS : ROWS[k][3];
      jobs.forEach(j => j.classList.toggle("on", lit.includes(j.dataset.job)));
      lockCard.classList.toggle("on", k >= LAST);
      cap.classList.toggle("on", k >= LAST);
      svg.setAttribute("aria-label", ARIA.slice(0, k + 1).join(" "));
    };
    const step = d => {
      const k = cur + d;
      if (k < 0 || k > LAST) return false;
      show(k);
      if (d > 0) k === LAST ? sfx.pop(k) : sfx.compile();
      return true;
    };
    const el = h(
      "section",
      { class: "slide iac" },
      h(
        "div",
        { class: "slide-head" },
        h("div", { class: "kicker" }, "Infrastructure as code", h("span", { class: "sx-tag" }, "ILLUSTRATIVE · REAL COMPILER OUTPUT")),
        h("h2", {}, letters("Agentic workflows compile to plain Actions, "), h("br"), letters("so everything you run Actions on still applies", "l-grad"))
      ),
      svg,
      cap
    );
    show(0);
    return {
      group: "enterprise",
      id: "infrastructure-as-code",
      evidence: {
        kind: "yaml",
        title: "A real lock file: the write job",
        file: ".github/workflows/daily-assign-issue-to-user.lock.yml",
        first: 2544,
        lines: [
          "  safe_outputs:",
          "    name: safe_outputs",
          "    needs:",
          "      - activation",
          "      - agent",
          "      - detection",
          "    if: (!cancelled()) && needs.agent.result != 'skipped' && needs.detection.result == 'success'",
          "    runs-on: ubuntu-slim",
          "    # Permissions for the safe_outputs job (workflow permissions default to none).",
          "    permissions:",
          "      issues: write # Create or update issues and comments.",
        ],
        mark: [2550, 2554],
        note: "This repository's daily-assign-issue-to-user workflow declares an assign-to-user safe output; its committed lock file compiles that into an ordinary safe_outputs job that waits for threat detection and alone holds issues: write.",
        href: "https://github.com/github/gh-aw/blob/77d4eda69671e9c55efa179a80e12a62771b3da3/.github/workflows/daily-assign-issue-to-user.lock.yml?plain=1#L2544-L2554",
      },
      notes:
        "What: An illustrative workflow, triage.md, compiled by gh aw compile into triage.lock.yml; the lock lines are real compiler output, excerpted. The trigger stays an ordinary on: block. permissions become read-only scopes on the agent job, with permissions: {} as the workflow default. network.allowed becomes an AWF firewall config and the step that runs the agent through it. safe-outputs becomes a separate safe_outputs job that alone can write, after threat detection.\nWhy: The result is six plain Actions jobs in a committed YAML file, so reviews, runners, policies, environments, rulesets, secrets and logs apply as for any other workflow; the next slides show those controls. Caveat: the agent still needs model access, and the lock file must be recompiled when its source changes.\nWhen: Whenever someone asks what an agentic workflow really runs: open the lock file.",
      el,
      enter(dir) {
        show(dir < 0 ? LAST : 0);
      },
      onNext: () => step(1),
      onPrev: () => step(-1),
      steps: () => [cur, LAST],
      still() {
        show(LAST);
      },
    };
  },
});
