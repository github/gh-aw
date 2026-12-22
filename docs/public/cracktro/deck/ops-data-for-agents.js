window.CracktroDeck.slide({
  id: "ops-data-for-agents",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // Ops data for Agents: an agent asks the gh cao read-only MCP server (cao_query, a constrained Dashboard Language query: no SQL, no scripts) for the ten costliest workflows; the ranked bars peak on one workflow that burns nearly twice the next, and its smell points to one optimizer pull request (illustrative, research prototype)
    resetIndex();
    const ROWS = [
      ["issue-triage", "payments-api", 4820],
      ["ci-doctor", "platform-web", 2610],
      ["repo-assist", "mobile-app", 2140],
      ["daily-report", "data-etl", 1880],
      ["plan-review", "infra-tf", 1560],
      ["docs-sync", "platform-docs", 1310],
      ["pr-review", "payments-web", 1120],
      ["dep-bump", "mobile-app", 940],
      ["release-notes", "platform-web", 780],
      ["label-sync", "data-etl", 610],
    ];
    const MAX = ROWS[0][2],
      TRACK = 620,
      AFTER = 2650;
    const px = v => `${Math.round((TRACK * v) / MAX)}px`;
    const fmt = v => window.CracktroMeasurements.format({ value: v });
    const rows = ROWS.map(([w, r, v], i) =>
      h(
        "div",
        { class: i ? "oql-row" : "oql-row top", "--i": i },
        h("div", { class: "oql-name" }, h("b", {}, w), h("span", {}, r)),
        h("div", { class: "oql-track", "--w": px(v) }, h("i", {}), h("b", {}, fmt(v)), i ? null : h("div", { class: "oql-ghost", style: `left:0;width:${px(AFTER)}` }))
      )
    );
    const ask = h(
      "div",
      { class: "oql-ask" },
      h("div", { class: "oql-lbl" }, "THE AGENT ASKS"),
      h("div", { class: "oql-q" }, "Which workflows cost the most this week?"),
      h("pre", {}, h("span", {}, "from: "), "usage\n", h("span", {}, "sum: "), "aic ", h("span", {}, "by"), " workflow\n", h("span", {}, "order: "), "desc\n", h("span", {}, "limit: "), "10"),
      h("div", { class: "oql-call" }, "cao_query", h("span", {}, "→"), h("em", {}, "gh cao mcp · read-only · loopback")),
      h("div", { class: "oql-back" }, "← 10 rows · complete · 6 min fresh"),
      h("div", { class: "oql-call" }, h("em", {}, "no SQL"), h("em", {}, "no scripts"), h("em", {}, "deterministic"))
    );
    const chart = h(
      "div",
      { class: "oql-chart", role: "img" },
      h("div", { class: "oql-head" }, h("span", {}, "AI CREDITS · LAST 7 DAYS · TOP 10 WORKFLOWS"), h("b", {}, "ILLUSTRATIVE")),
      h("div", { class: "oql-rows" }, rows),
      h("div", { class: "oql-note" }, h("b", {}, "1.8× the next"), h("span", {}, "issue-triage · 4,820 AIC"), h("span", {}, "27% of the top-10 spend")),
      h("div", { class: "oql-fix" }, h("i", {}, "AUDIT SMELL"), h("b", {}, "model downgrade available"), h("span", {}, "→ 1 optimizer pull request"), h("span", {}, "dashed: ≈ 2,650 AIC after"))
    );
    const ARIA = [
      "Empty bar chart of AI Credits by workflow, waiting for the agent's query.",
      "Ten workflows ranked by AI Credits over 7 days, from issue-triage at 4,820 down to label-sync at 610. Illustrative data.",
      "issue-triage leads at 4,820 AI Credits, 1.8 times ci-doctor at 2,610 and 27% of the top-10 spend. Illustrative data.",
      "issue-triage carries a model downgrade smell; one optimizer pull request projects about 2,650 AI Credits after the fix. Illustrative data.",
    ];
    const el = h(
      "section",
      { class: "slide oql s0", "--lg": "#56d4dd" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "gh cao · research prototype · ops data for agents"), h("h2", {}, letters("Agents find your costliest workflow "), h("br"), letters("in one read-only query", "l-grad"))),
      ask,
      chart,
      h("div", { class: "oql-cap" }, h("b", {}, "ILLUSTRATIVE"), " · synthetic workflows and AI Credits · gh cao is a research prototype")
    );
    const LAST = 3;
    let step = 0;
    const show = (s, quiet) => {
      step = s;
      for (let i = 0; i <= LAST; i++) el.classList.toggle("s" + i, i === s);
      chart.setAttribute("aria-label", ARIA[s]);
      if (quiet || CracktroDeck.reducedMotion()) return;
      if (s === 2) sfx.notify(false);
      else sfx.pop(s * 2);
    };
    return {
      id: "ops-data-for-agents",
      group: "cao",
      evidence: {
        kind: "issue",
        title: "Real optimizer: one costly workflow per weekday",
        file: "Issue #66609 · [agentic-token-optimizer] PR Code Quality Reviewer: cap tool-loop rebuilds and fix…",
        outcome: "Fixed by Copilot · PR #66647 merged",
        first: 39,
        lines: [
          "#### 4. Skip the Step 6 memory write for trivial reviews (est. 1–3 AIC/run)",
          "- **Evidence:** every run emits a `comment_memory` write. Run §37633639661 produced only that output.",
          "- **Action:** write continuity memory only when `comment_count > 0`.",
          "",
          "**Estimated savings:** about 35 AIC/run (about 50% of the 4 runs that consumed AIC), conservatively 20–35 AIC/run.",
          "",
          "### Structural optimizations",
          "None recommended. The workflow already has an inline `grumpy-coder` sub-agent (`model: small`), and there is no duplicated setup prefix.",
        ],
        mark: [40],
        note: "Agentic Workflow AIC Usage Optimizer opened this issue; Copilot fixed it in a merged pull request (#66647).",
        href: "https://github.com/github/gh-aw/issues/66609",
        source: {
          kind: "yaml",
          file: ".github/workflows/agentic-token-optimizer.md",
          first: 2,
          lines: [
            "description: Daily optimizer that identifies a high-AIC agentic workflow, audits its runs, and recommends efficiency improvements including inline sub-agent refactors when warranted",
            "on:",
            "  schedule:",
            '    - cron: "daily around 14:00 on weekdays"',
            "  workflow_dispatch:",
          ],
          mark: [2, 5],
          note: "gh-aw's own token optimizer picks a high-AIC workflow from its run data each weekday and recommends fixes; the Dashboard Language and gh cao MCP server on the slide are the illustrative research prototype.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/agentic-token-optimizer.md?plain=1#L2-L6",
        },
      },
      notes:
        "What: An illustrative chart with synthetic workflow names and AI Credit numbers; gh cao is a research prototype. An agent sends one Dashboard Language query (a small YAML language with no SQL, scripts or network access) to a read-only, loopback MCP server and gets the ten costliest workflows back, with completeness and freshness metadata. The top bar is the story: one workflow costs nearly twice the next, and its audit smell points to a single fix.\nWhy: Spend is rarely spread evenly; ranking the fleet shows where one change pays most, without giving agents database access.\nWhen: Use it when an agent should choose what to optimise from fleet data before opening pull requests.",
      enter(dir) {
        show(dir < 0 ? LAST : 0, true);
      },
      steps: () => [step, LAST],
      still() {
        show(LAST, true);
      },
      onNext() {
        if (step >= LAST) return false;
        show(step + 1);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        show(step - 1);
        return true;
      },
      el,
    };
  },
});
