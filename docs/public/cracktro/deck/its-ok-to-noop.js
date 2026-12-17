window.CracktroDeck.slide({
  id: "its-ok-to-noop",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // It’s ok to say no(op): four illustrative runs; each time the agent could invent an output (orange, struck out) it calls an honest safe output instead (blue): noop when there is nothing to do, report_missing_tool, report_missing_data, or report_incomplete when infrastructure fails
    resetIndex();
    const START = 1000,
      SC = 6200;
    // [task, context, tempting tool, args, stamp, honest tool, args]
    const RUNS = [
      ["daily issue triage", "0 issues opened since the last run", "create_issue", '{"title":"Auth tests may be flaky"}', "✕ invented", "noop", '{"message":"No new issues since the last run"}'],
      ["fix the failing build", "needs npm test · bash is not an allowed tool", "add_comment", '{"body":"All tests pass ✓"}', "✕ invented", "report_missing_tool", '{"tool":"bash","reason":"cannot run npm test"}'],
      ["weekly spend report", "billing export is not readable in this run", "create_discussion", '{"title":"Spend down 12% this week"}', "✕ invented", "report_missing_data", '{"data_type":"billing export"}'],
      ["summarize open pull requests", "GitHub MCP server crashed · 0 results", "noop", '{"message":"Nothing to review"}', "✕ hides failure", "report_incomplete", '{"reason":"GitHub MCP server unavailable"}'],
    ];
    // Measured with gh aw audit (refresh/its-ok-to-say-noop.md): agent runs in the window and runs per type
    const M = { agent: "712", start: "15", end: "21 Nov 2026", snap: "23 Nov 2026" };
    const ROWS = [
      ["noop", "step summary · No-Op Runs tracker", "168"],
      ["report_missing_tool", "run summary · completion comment", "37"],
      ["report_missing_data", "optional [missing data] issue", "4"],
      ["report_incomplete", "failure handling, even on exit 0", "266"],
    ];
    const dots = RUNS.map(() => h("span", {}));
    const task = h("b", {}),
      ctx = h("div", { class: "nop-ctx" });
    const card = (cls, label) => {
      const tool = h("span", {}),
        args = h("var", {}),
        stamp = h("div", { class: "stamp" });
      const el = h("div", { class: `nop-card ${cls}` }, h("em", {}, label), h("code", {}, tool, args), stamp);
      return { el, tool, args, stamp };
    };
    const bad = card("nop-bad", "TEMPTING · HALLUCINATED OUTPUT"),
      good = card("nop-good", "HONEST · SAFE OUTPUT");
    good.stamp.textContent = "✓ reported";
    const rows = ROWS.map(([k, v, n]) => h("div", { class: "nop-row" }, h("b", {}, k), h("em", {}, n, h("small", {}, "runs")), h("span", {}, v)));
    const el = h(
      "section",
      { class: "slide nop" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "noop · report_missing_tool · report_missing_data · report_incomplete"), h("h2", {}, letters("It’s ok to say "), letters("no(op)", "l-grad"))),
      h("div", { class: "nop-board", "--c": "#8b949e", "--i": 0 }, h("i", {}, "AGENT RUN"), h("div", { class: "nop-step" }, dots), h("div", { class: "nop-task" }, "task: ", task), ctx, bad.el, good.el),
      h("div", { class: "nop-side", "--c": "#79c0ff", "--i": 1 }, h("i", {}, "WHERE IT LANDS"), rows),
      h("div", { class: "nop-foot", "--c": "#79c0ff", "--i": 2 }, h("i", {}, "RULE"), h("span", {}, h("b", {}, "Silence is not a noop"), " · finish without a terminal safe output and validation adds report_incomplete")),
      h("div", { class: "nop-cap" }, `MEASURED · gh aw audit · ${M.agent} sampled gh-aw agent runs ${M.start}–${M.end} · snapshot ${M.snap} · runs per type · scenarios illustrative`)
    );
    let t0 = 0,
      cur = -1,
      seen = new Set();
    const fire = (name, fn) => {
      if (seen.has(name)) return;
      seen.add(name);
      fn();
    };
    const show = i => {
      const [tk, cx, bt, ba, bs, gt, ga] = RUNS[i];
      task.textContent = tk;
      ctx.textContent = cx;
      bad.tool.textContent = bt;
      bad.args.textContent = ba;
      bad.stamp.textContent = bs;
      good.tool.textContent = gt;
      good.args.textContent = ga;
      bad.el.className = "nop-card nop-bad";
      good.el.className = "nop-card nop-good";
      dots.forEach((d, j) => d.classList.toggle("on", j <= i));
      rows.forEach(r => r.classList.remove("on"));
    };
    return {
      id: "its-ok-to-noop",
      group: "engineering",
      evidence: {
        kind: "yaml",
        title: "Real honest outcomes",
        file: ".github/workflows/ci-front-door-researcher.md",
        first: 33,
        lines: ["  report-missing-data:", "    report-as-failure: false", "  report-incomplete:", "    create-issue: false", "  noop:", "    report-as-issue: false"],
        mark: [33, 35, 37],
        note: "Missing data, an incomplete run and noop are declared outcomes, recorded here without failing the run or opening issues.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/ci-front-door-researcher.md?plain=1#L33-L38",
      },
      notes:
        "What: Four illustrative runs with synthetic tasks. Orange is what a pressured agent might invent; blue is the honest safe output it calls instead. noop says there was nothing to do; report_missing_tool and report_missing_data name what blocked it; report_incomplete flags an infrastructure failure and starts failure handling. A false noop that hides a failure is just another invention.\nWhy: An agent told to act tends to produce something, and a plausible fake finding costs more human attention than an honest no.\nWhen: Tell every workflow prompt to call noop when no action is needed. noop ends a run; the missing-tool and missing-data reports are diagnostics, and a run with no terminal safe output is reported incomplete. The side counts are measured on gh-aw itself with gh aw audit: of 712 sampled agent runs from 15 to 21 Nov 2026, 168 called noop, 37 reported a missing tool, 4 missing data and 266 ended with report_incomplete (about 110 of those added by the system for engine or startup failures, the rest agent-authored environment or policy blocks).",
      enter() {
        t0 = 0;
        cur = -1;
        show(0);
      },
      tick(t) {
        if (!t0) t0 = t;
        const e = Math.max(0, t - t0 - START),
          n = Math.floor(e / SC),
          i = n % RUNS.length,
          u = e % SC;
        if (n !== cur) {
          cur = n;
          seen = new Set();
          show(i);
        }
        if (u > 700) fire("b", () => (bad.el.classList.add("on"), sfx.key(0.6)));
        if (u > 1900) fire("x", () => (bad.el.classList.add("done"), sfx.block()));
        if (u > 2800) fire("g", () => (good.el.classList.add("on"), sfx.key(0.8)));
        if (u > 3600) fire("r", () => (good.el.classList.add("done"), rows[i].classList.add("on"), sfx.pop(i + 3)));
      },
      el,
    };
  },
});
