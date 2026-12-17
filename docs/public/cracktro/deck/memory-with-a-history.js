window.CracktroDeck.slide({
  id: "memory-with-a-history",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // Memory with a History: a swimlane over two runs: the ledger's append-only branch is replayed into a read-only SQLite projection, the agent queries it and queues a change, the trusted push_ledger_changes job validates and appends it, and the next run replays the longer history and sees the change
    resetIndex();
    const SAY = [
      "A ledger keeps append-only JSONL records on its own git branch.",
      "Each run, trusted code replays them into a read-only SQLite projection.",
      "The agent queries SQL and can only request a change: the write is queued, not visible this run.",
      "After the run, the trusted push_ledger_changes job validates the request and appends it.",
      "The next run replays the longer history and sees the change. Nothing was rewritten.",
    ];
    const N = SAY.length - 1;
    const REC = [
      ['"insert"', '"F-1"', '"open"'],
      ['"insert"', '"F-2"', '"open"'],
      ['"update"', '"F-1"', '"triaged"'],
      ['"update"', '"F-2"', '"fixed"'],
    ];
    const rec = (r, i, cls) => h("div", { class: "mhs-rec " + (cls || "") }, h("u", {}, String(i + 1)), "{", h("em", {}, '"op"'), ":" + r[0] + ",", h("em", {}, '"id"'), ":" + r[1] + ",", h("em", {}, '"status"'), ":", h("b", {}, r[2]), "}");
    const branch = n =>
      h(
        "div",
        { class: "mhs-jl" },
        REC.slice(0, n).map((r, i) => rec(r, i, i === 3 ? "new" : ""))
      );
    const db = rows =>
      h(
        "div",
        { class: "mhs-db" },
        h("div", { class: "hd" }, h("span", {}, "key"), h("span", {}, "status")),
        rows.map(([k, v, cls]) => h("div", { class: cls || "" }, h("span", {}, k), h("span", {}, v))),
        h("small", {}, "ledger.db · rebuilt from the branch this run")
      );
    const call = (tool, arg, res, cls) => h("div", { class: "mhs-call " + (cls || "") }, h("code", {}, tool), h("span", {}, arg), h("i", {}, res));
    const chips = list =>
      h(
        "div",
        { class: "mhs-chips" },
        list.map(([t, c]) => h("span", { class: c || "" }, t))
      );
    const lane = (name, sub) => h("div", { class: "mhs-lane" }, h("b", {}, name), h("small", {}, sub));
    const cell = (kids, r, c) => h("div", { class: "mhs-cell", style: { gridRow: r, gridColumn: c } }, kids);
    const A = [
      cell(branch(3), 2, 2),
      cell(
        db([
          ["F-1", "triaged"],
          ["F-2", "open"],
        ]),
        3,
        2
      ),
      cell([call("ledger_query", "status of F-2", "open"), call("ledger_append", "update F-2 → fixed", "queued · not in this run's db", "q")], 4, 2),
      cell(chips([["schema ✓"], ["reconcile with branch ✓"], ["append record 4", "hot"], ["push ✓"]]), 5, 2),
    ];
    const B = [
      cell(branch(4), 2, 4),
      cell(
        db([
          ["F-1", "triaged"],
          ["F-2", "fixed", "new"],
        ]),
        3,
        4
      ),
      cell([call("ledger_query", "status of F-2", "fixed ✓", "ok"), h("div", { class: "mhs-note" }, "sees last run's write · history intact")], 4, 4),
      cell(chips([["nothing queued", "dim"]]), 5, 4),
    ];
    const hand = h("div", { class: "mhs-hand", style: { gridRow: "2 / 6", gridColumn: 3 } }, h("i", { class: "v" }), h("i", { class: "b" }), h("i", { class: "t" }));
    const grid = h(
      "div",
      { class: "mhs-grid" },
      h("div", { class: "mhs-run", style: { gridColumn: 2 } }, h("b", {}, "RUN 41"), h("small", {}, "scheduled triage")),
      h("div", { class: "mhs-run", style: { gridColumn: 4 } }, h("b", {}, "RUN 42"), h("small", {}, "the next schedule")),
      h("div", { class: "mhs-lanes" }, lane("ledgers/findings", "git branch · append-only"), lane("SQLite projection", "read-only to the agent"), lane("agent", "no write token"), lane("push_ledger_changes", "trusted job · after the run")),
      A,
      hand,
      B
    );
    const say = h("p", { class: "mhs-say", "aria-live": "polite" }, SAY[0]);
    const el = h(
      "section",
      { class: "slide mhs" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Memory with a history · tools.ledger"), h("h2", { class: "mhs-h" }, letters("Agents query, "), letters("trusted jobs append", "l-grad"))),
      grid,
      say
    );

    const HOLD = 3400,
      START = 1600;
    let step = 0,
      at = 0,
      now = 0,
      auto = true;
    const go = (s, quiet) => {
      step = s;
      at = now;
      A.forEach((c, i) => {
        c.classList.toggle("in", s >= i);
        c.classList.toggle("on", s === i);
      });
      B.forEach(c => c.classList.toggle("in", s === N));
      grid.querySelectorAll(".mhs-lane").forEach((l, i) => l.classList.toggle("on", s === i || s === N));
      hand.classList.toggle("in", s >= 3);
      grid.classList.toggle("r2", s === N);
      say.textContent = SAY[s];
      el.classList.toggle("fin", s === N);
      if (quiet) return;
      if (s === N) sfx.notify(false);
      else if (s) sfx.pop(Math.min(12, s * 3));
    };

    return {
      id: "memory-with-a-history",
      group: "engineering",
      under: "memory",
      evidence: {
        kind: "yaml",
        title: "A real ledger table",
        file: ".github/workflows/audit-workflows.md",
        first: 40,
        lines: ["  ledger:", "    audit-history:", "      type: table", "      key: run_id", "      schema:", "        type: object"],
        mark: [40, 41, 42, 43],
        note: "The audit-history ledger is a table keyed by run_id with a schema that the trusted job validates before appending.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/audit-workflows.md?plain=1#L40-L45",
      },
      notes:
        "What: Illustrative: synthetic findings over two runs. A tools.ledger ledger stores immutable JSONL records on its own ledgers/<name> branch. Trusted preparation replays them into a disposable, read-only SQLite database (/tmp/gh-aw/ledgers/<name>/ledger.db) that the agent queries with ledger_query. The agent requests changes through safe-output tools (ledger_append, ledger_map_put, ledger_note_add); writes are deferred, so they are not visible in the same run. The trusted push_ledger_changes job validates them against the schema, reconciles with the latest branch and pushes. Agentic Maintenance compacts segments losslessly; nothing rewrites history.\nWhy: Files keep only the latest state; a ledger keeps every change, so the agent can ask what happened, not just what is, and cannot forge or erase history.\nWhen: Use a ledger for findings, decisions, processed sets and counters that many runs build on; use repo-memory for free-form files.",
      enter(dir) {
        now = 0;
        auto = dir > 0;
        go(dir < 0 ? N : 0, true);
      },
      steps: () => [step, N],
      onNext() {
        auto = false;
        if (step >= N) return false;
        go(step + 1);
        return true;
      },
      onPrev() {
        auto = false;
        if (step <= 0) return false;
        go(step - 1);
        return true;
      },
      tick(t) {
        if (!now) at = t;
        now = t;
        if (auto && step < N && t - at > (step ? HOLD : START)) go(step + 1);
      },
      el,
    };
  },
});
