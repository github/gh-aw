window.CracktroDeck.slide({
  id: "sandboxed-steps",
  scope: true,
  build: ({ h, letters, sfx }) => {
    // Sandboxed Steps: experimental sandboxed run steps; two run: steps each get their own AWF sandbox and egress policy
    // (python ecosystem only, allowed: [] deny-all with a memory cap); simulated requests pass or are refused
    const YAML = [
      "steps:",
      "  - name: Install dependencies",
      "    run: pip install -r requirements.txt",
      "    network:",
      "      allowed: [python]",
      "  - name: Process data",
      "    run: python3 analyze.py",
      "    network:",
      "      allowed: []        # deny all egress",
      "    sandbox:",
      "      memory: 4g",
    ];
    // each step: YAML line range, sandbox card, simulated requests [host, allowed?, reason]
    const STEPS = [
      {
        lines: [1, 4],
        name: "Install dependencies",
        cmd: "pip install -r requirements.txt",
        policy: "allowed: [python]",
        reqs: [
          ["pypi.org", true, "python ecosystem"],
          ["files.pythonhosted.org", true, "python ecosystem"],
          ["github.com", false, "not in allowed"],
        ],
        hint: "Install: only the python ecosystem is reachable, so PyPI answers and github.com is refused.",
      },
      {
        lines: [5, 10],
        name: "Process data",
        cmd: "python3 analyze.py",
        policy: "allowed: [] · memory: 4g",
        reqs: [
          ["pypi.org", false, "allowed: [] denies all"],
          ["api.example.com", false, "allowed: [] denies all"],
          ["github.com", false, "allowed: [] denies all"],
        ],
        hint: "Process: an empty allowed list denies all egress, and the container memory is capped at 4g.",
      },
    ];
    const LAST = STEPS.length + 1;
    const INTRO = "Each run: step gets its own AWF sandbox and egress policy. Press → to run step 1.";
    const tint = s => {
      const m = s.match(/^(\s*(?:- )?)([\w-]+)(:)(.*?)(\s+#.*)?$/);
      if (!m) return h("span", { class: "sbx-v" }, s);
      return [m[1], h("span", { class: "sbx-k" }, m[2]), m[3], h("span", { class: "sbx-v" }, m[4]), m[5] ? h("span", { class: "sbx-c" }, m[5]) : null];
    };
    const yLines = YAML.map(s => h("div", { class: "sbx-l" }, tint(s)));
    const hint = h("p", { class: "sbx-hint", "aria-live": "polite" }, INTRO);
    let p = 0;
    const lanes = STEPS.map((st, i) =>
      h(
        "div",
        {
          class: "sbx-lane",
          role: "button",
          tabindex: "0",
          "aria-label": `Show step ${i + 1}: ${st.name}, ${st.policy}`,
          onclick: e => (e.stopPropagation(), show(i + 1)),
          style: { top: `${296 + i * 240}px` },
        },
        h("div", { class: "sbx-box" }, h("i", {}, h("b", {}, String(i + 1)), "AWF SANDBOX"), h("strong", {}, st.name), h("code", {}, "$ " + st.cmd), h("span", { class: "sbx-pol" }, st.policy)),
        h("div", { class: "sbx-gate", "aria-hidden": "true" }),
        h(
          "ul",
          { class: "sbx-rqs" },
          st.reqs.map(([host, ok, why], r) =>
            h(
              "li",
              { class: "sbx-rq " + (ok ? "ok" : "no"), "--r": r, "aria-label": `${host}: ${ok ? "allowed" : "blocked"}, ${why}` },
              h("span", { class: "sbx-trk", "aria-hidden": "true" }),
              h("span", { class: "sbx-chip" }, h("b", {}, host), h("em", {}, ok ? "✓ ALLOWED" : "✕ BLOCKED"), h("small", {}, why))
            )
          )
        )
      )
    );
    const cards = [
      ["RESTRICTS", "Egress per step via allowed and blocked lists, plus a memory cap. Top-level network: is not inherited."],
      ["DOES NOT ISOLATE", "The workspace and /tmp/gh-aw stay writable; secrets you pass stay visible to the script."],
      ["SUPPORTED", "run: steps on Linux with Docker · bash, sh, python or a literal {0} template · sequential only · AWF v0.29.15+"],
      ["EXPERIMENTAL", "Not yet a security boundary for untrusted code; sandbox mounts are disabled for now."],
    ].map(([t, b], i) => h("div", { class: "sbx-card", "--i": i }, h("i", {}, t), h("span", {}, b)));
    const bounds = h(
      "div",
      { class: "sbx-bounds", role: "list", "aria-label": "Sandbox boundaries" },
      cards.map(c => (c.setAttribute("role", "listitem"), c))
    );
    const el = h(
      "section",
      { class: "slide sbx" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Least privilege · beyond the agent"), h("h2", { class: "sbx-h" }, letters("Sandboxed "), letters("Steps", "l-grad"))),
      h("div", { class: "sbx-src" }, "gh-aw PR #83551 · docs: reference/steps-jobs · reference/network"),
      h("div", { class: "sbx-yaml" }, h("div", { class: "cm-tab" }, "workflow.md", h("span", { class: "sv" }, "FRONTMATTER · STEPS")), h("div", { class: "sbx-code" }, yLines)),
      h("div", { class: "sbx-sim" }, "SIMULATED REQUESTS · ILLUSTRATIVE HOSTS"),
      lanes,
      hint,
      bounds
    );
    function show(n) {
      p = Math.max(0, Math.min(LAST, n));
      lanes.forEach((l, i) => {
        l.classList.toggle("on", p > i);
        l.classList.toggle("hot", p === i + 1);
        l.setAttribute("aria-pressed", String(p === i + 1));
      });
      const hot = STEPS[p - 1];
      yLines.forEach((l, j) => {
        l.classList.toggle("hot", !!hot && j >= hot.lines[0] && j <= hot.lines[1]);
        l.classList.toggle("dim", !!hot && (j < hot.lines[0] || j > hot.lines[1]) && j > 0);
      });
      el.classList.toggle("p-end", p === LAST);
      hint.textContent = p === LAST ? "Boundaries: what the step sandbox restricts, and what it does not." : hot ? hot.hint : INTRO;
    }
    return {
      group: "security",
      under: "zero-secret-agents",
      experimental: "sandboxed run steps",
      notes:
        "What: Two run: steps from one synthetic workflow, each in its own AWF sandbox (the Agent Workflow Firewall) with its own network policy. Install reaches only the python ecosystem; processing sets allowed: [] so all egress is denied, with a memory cap. Policies can also list blocked hosts, which win over a matching wildcard. The requests are simulated.\nWhy: Install and build scripts run third-party code too, so least privilege should not stop at the agent. It limits network egress only: the workspace stays writable, passed secrets stay visible, and while experimental it is not a security boundary for untrusted code.\nWhen: Use it for install, build or upload steps that need one registry or API, and declare each step's policy explicitly. Steps run with bash, sh or python, or a single-line custom shell template such as perl {0}; pwsh, powershell and cmd are rejected, as is the arc-dind runner topology.",
      enter(dir) {
        show(dir < 0 ? LAST : 0);
      },
      steps: () => [p, LAST],
      onNext() {
        if (p >= LAST) return false;
        show(p + 1);
        sfx.pop(p * 2 + 2);
        return true;
      },
      onPrev() {
        if (p <= 0) return false;
        show(p - 1);
        return true;
      },
      el,
    };
  },
});
