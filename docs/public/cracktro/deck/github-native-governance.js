window.CracktroDeck.slide({
  id: "github-native-governance",
  scope: true,
  build: ({ endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, xSvg }) => {
    // Agentic jobs answer to the same rules as any other job: an illustrative lock file on the left, four gates on the
    // right. Each step lights one lock line and the gate it meets (Actions policy, gh aw env variables, a protected
    // environment, a branch ruleset); the last step fills an ordinary job's lane: the same three enforced gates, and the
    // variables are the only gh-aw addition, and only a cooperative default.
    resetIndex();
    const B = "#79c0ff",
      O = "#ffa657",
      G = "#9198a1",
      LAST = 4;
    // [lock line, gate row it meets]: lines are real compiler output; the workflow and environment name are illustrative
    const CODE = [
      ["jobs:"],
      ["  agent:"],
      ["    steps:"],
      ["      - name: Checkout repository"],
      ["        uses: actions/checkout@3d3c42e… # v7.0.1", 0],
      ["      - name: Execute GitHub Copilot CLI"],
      ["        env:"],
      ["          GH_AW_MAX_AI_CREDITS: ${{ vars.GH_AW_DEFAULT_MAX_AI_CREDITS || '1000' }}", 1],
      ["  safe_outputs:"],
      ["    environment: protected-write-secrets", 2],
      ["    steps:"],
      ["      - name: Process Safe Outputs", 3],
    ];
    // [kicker, title, detail, enforced, agentic mark, ordinary-job mark]
    const GATES = [
      ["Actions policy · enterprise / org / repo", "Only allowed, SHA-pinned actions run", "every uses: is SHA-pinned", true, "✓", "✓"],
      ["GH_AW_* variables · gh aw env", "Org defaults: AI-credit budget, capabilities", "~ cooperative: frontmatter still wins", false, "~", "—"],
      ["Protected environment", "Required reviewers hold the write job", "branch policy · its secrets", true, "⏸", "✓"],
      ["Branch ruleset", "The pull request into main needs checks", "required review · compile check", true, "✓", "✓"],
    ];
    const RY = [50, 205, 360, 515],
      RH = 140,
      CA = 1505,
      CB = 1635;
    const ly = i => 84 + i * 52;
    let g = [];
    // the lock file
    g = [g, [svgElement("rect", { class: "card", x: "0", y: "0", width: "840", height: "700", rx: "14" }), svgElement("text", { class: "k", x: "24", y: "34" }, ".github/workflows/triage.lock.yml")]];
    CODE.forEach(([t, k], i) => {
      if (k !== undefined) {
        const c = GATES[k][3] ? B : O;
        g = [g, svgElement("rect", { class: "gng-hl x", "data-s": String(k), x: "12", y: String(ly(i) - 26), width: "816", height: "36", rx: "8", style: "--hc:" + String(c) + ";fill:" + String(c) + "1f;stroke:" + String(c) })];
      }
      g = [g, svgElement("text", { class: "gng-c", x: "24", y: String(ly(i)), ...(t.trim().startsWith("#") ? { style: "fill:" + String(G) } : {}) }, t.replace(/ /g, "\u00a0"))];
    });
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "3", style: "--hc:" + String(B) },
        svgElement("rect", { class: "gng-pill", x: "560", y: String(ly(CODE.length - 1) - 22), width: "250", height: "28", rx: "14" }),
        svgElement("text", { class: "gng-note", x: "685", y: String(ly(CODE.length - 1) - 3), "text-anchor": "middle" }, "→ opens a PR into main")
      ),
    ];
    // the gates
    g = [g, [svgElement("text", { class: "k", x: "924", y: "30" }, "gate"), svgElement("text", { class: "k gng-lh", x: String(CA), y: "30", "text-anchor": "middle", style: "fill:" + String(B) }, "agentic job")]];
    g = [g, svgElement("text", { class: "k gng-lh x", "data-s": "4", x: String(CB), y: "30", "text-anchor": "middle", style: "fill:#e6edf3" }, "any other job")];
    GATES.forEach(([k, t, d, enf, a, o], i) => {
      const y = RY[i],
        c = enf ? B : O,
        src = ly(CODE.findIndex(r => r[1] === i)) - 8;
      g = [
        g,
        svgElement("path", {
          class: "ln x" + String(enf ? "" : " dash"),
          "data-s": String(i),
          style: "stroke:" + String(c) + ";--hc:" + String(c),
          d: "M840 " + String(src) + " C870 " + String(src) + " 870 " + String(y + RH / 2) + " 900 " + String(y + RH / 2),
        }),
      ];
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "gng-row" + String(enf ? "" : " coop"), "data-s": String(i), style: "--hc:" + String(c) })),
          svgElement("rect", { class: "gng-gate", x: "900", y: String(y), width: "800", height: String(RH), rx: "14", style: "stroke:" + String(c) }),
        ],
      ];
      g = [
        g,
        [
          svgElement("text", { class: "k", x: "924", y: String(y + 36), style: "fill:" + String(c) }, k),
          svgElement("text", { class: "t", x: "924", y: String(y + 74) }, t),
          svgElement("text", { class: "gng-d", x: "924", y: String(y + 108) }, d),
        ],
      ];
      g = [g, svgElement("rect", { class: "gng-cell", x: String(CA - 55), y: String(y + 20), width: "110", height: String(RH - 40), rx: "12" })];
      if (a === "⏸")
        g = [
          g,
          [
            svgElement("text", { class: "gng-mk gng-hold", x: String(CA), y: String(y + 70), "text-anchor": "middle", style: "fill:" + String(O) }, "⏸"),
            svgElement("text", { class: "gng-mk gng-pass", x: String(CA), y: String(y + 70), "text-anchor": "middle", style: "fill:" + String(B) }, "✓"),
            svgElement("text", { class: "gng-mt gng-hold", x: String(CA), y: String(y + 100), "text-anchor": "middle" }, "review"),
            svgElement("text", { class: "gng-mt gng-pass", x: String(CA), y: String(y + 100), "text-anchor": "middle" }, "approved"),
          ],
        ];
      else
        g = [
          g,
          [
            svgElement("text", { class: "gng-mk", x: String(CA), y: String(y + 70), "text-anchor": "middle", style: "fill:" + String(c) }, a),
            svgElement("text", { class: "gng-mt", x: String(CA), y: String(y + 100), "text-anchor": "middle" }, enf ? "enforced" : "guides"),
          ],
        ];
      g = [g, endGroup];
      g = [
        g,
        svgElement(
          "g",
          { class: "x", "data-s": "4", style: "--hc:" + String(B) },
          svgElement("rect", { class: "gng-cell", x: String(CB - 55), y: String(y + 20), width: "110", height: String(RH - 40), rx: "12" }),
          svgElement("text", { class: "gng-mk", x: String(CB), y: String(y + 70), "text-anchor": "middle", style: "fill:" + String(enf ? B : G) }, o),
          svgElement("text", { class: "gng-mt", x: String(CB), y: String(y + 100), "text-anchor": "middle" }, enf ? "enforced" : "gh-aw only")
        ),
      ];
    });
    g = [g, svgElement("rect", { class: "gng-tok", x: String(CA - 62), y: String(RY[0] + 13), width: "124", height: String(RH - 26), rx: "16" })];
    g = [g, svgElement("text", { class: "gng-same x", "data-s": "4", x: "1300", y: "690", "text-anchor": "middle", style: "--hc:" + String(B) }, "same three enforced gates · the variables only add a default")];
    const svg = xSvg(g);
    svg.classList.add("gng-sv");
    svg.setAttribute("role", "img");
    const ARIA = [
      "Illustrative workflow; the lock lines are real compiler output. Gate 1, Actions policy: every action in the lock file, such as actions/checkout, is pinned to a full commit SHA, and your enterprise, organisation or repository allowed-actions policy checks it like any other job. Enforced.",
      "Gate 2, GH_AW_* variables: the agent job reads GH_AW_MAX_AI_CREDITS from the organisation variable GH_AW_DEFAULT_MAX_AI_CREDITS, set with gh aw env, and falls back to 1000. A cooperative default: workflow frontmatter still wins.",
      "Gate 3, protected environment: the safe_outputs job that writes to the repository runs in the protected-write-secrets environment, so it waits for required reviewers, then continues once approved.",
      "Gate 4, branch ruleset: the pull request the safe outputs open into main needs the ruleset's required checks and review before it can merge.",
      "Any other job meets the same three enforced gates: Actions policy, protected environment and branch ruleset. The GH_AW_* variables apply only to agentic jobs and only as a default.",
    ];
    const parts = [...svg.querySelectorAll("[data-s]")];
    const tok = svg.querySelector(".gng-tok");
    const legend = h("div", { class: "xcap gng-cap" }, h("b", {}, "Read it:"), h("span", {}, "✓ solid · enforced"), h("span", {}, "~ dashed · cooperative default"));
    let cur = 0;
    const show = k => {
      cur = k;
      parts.forEach(q => {
        const s = +q.dataset.s,
          e = q.dataset.e === undefined ? Infinity : +q.dataset.e;
        q.classList.toggle("on", s <= k && k < e);
        q.classList.toggle("now", s === k);
      });
      tok.style.transform = `translateY(${RY[Math.min(k, 3)] - RY[0]}px)`;
      tok.classList.toggle("done", k >= LAST);
      svg.setAttribute("aria-label", ARIA.slice(0, k + 1).join(" "));
    };
    const step = d => {
      const k = cur + d;
      if (k < 0 || k > LAST) return false;
      show(k);
      if (d > 0) k === 2 ? sfx.review() : k === LAST ? sfx.pop(k) : sfx.compile();
      return true;
    };
    const el = h(
      "section",
      { class: "slide gng" },
      h(
        "div",
        { class: "slide-head" },
        h("div", { class: "kicker" }, "Governance stays in GitHub", h("span", { class: "sx-tag" }, "ILLUSTRATIVE · REAL LOCK LINES")),
        h("h2", {}, letters("Agentic jobs answer to "), h("br"), letters("the same rules as any other job", "l-grad"))
      ),
      svg,
      legend
    );
    show(0);
    return {
      group: "enterprise",
      id: "github-native-governance",
      evidence: {
        kind: "yaml",
        title: "A real job held by a protected environment",
        file: ".github/workflows/release.md",
        first: 584,
        lines: ["    runs-on: ubuntu-latest", "    environment: gh-aw-actions-release", "    steps:", "      - name: Await manual approval", '        run: echo "Manual approval received. Continuing release."'],
        mark: [585, 587],
        note: "This repository's release workflow holds its sync_actions job on the gh-aw-actions-release environment, so the release continues only after that environment's manual approval.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/release.md?plain=1#L584-L588",
      },
      notes:
        "What: An illustrative lock file (synthetic workflow, real compiler lines) meets four gates. Actions policy checks every SHA-pinned action. gh aw env sets GH_AW_DEFAULT_* variables at enterprise, organisation or repository scope, and GH_AW_POLICY_* variables can switch capabilities off. A protected environment holds the safe_outputs write job for required reviewers. A branch ruleset requires checks, such as a central compile check, before the pull request merges.\nWhy: Agentic jobs are ordinary Actions jobs, so the controls you already trust apply unchanged. The variables are cooperative defaults: frontmatter wins and a repository can override them. An environment without protection rules adds no review.\nWhen: Set defaults centrally for convenience; rely on Actions policies, environments and rulesets for anything you must enforce.",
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
