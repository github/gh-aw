window.CracktroDeck.slide({
  id: "spec-model-test",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, highlightSvg, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Spec → Model → Test: spec requirements become TLA+ invariants; TLC explores every state, a broken mutant must fail, a witness trace becomes a conformance test, and a surprise changes the spec first
    resetIndex();
    const VW = 1800,
      VH = 680;
    // invariant, mutant and witness names are gh-aw's real work-queue TLA+ names; the excerpt itself is abridged
    const REQ = [
      ["R1", "A committed Completion", "MUST stay durable."],
      ["R2", "One Claim MUST win", "each Work, at most."],
      ["R3", "Effects MUST follow", "authorization."],
      ["R4", "Claims SHOULD take the", "oldest Work, not FIFO."],
    ];
    const CODE = [
      "---- MODULE WorkQueue ----",
      'Broken == "none"',
      "Next == Dispatch \\/ Worker",
      "\\* R1",
      "TerminalPersistence ==",
      "  \\A w : Done(w) \\subseteq log",
      "\\* R2",
      "SingleEffectiveClaim ==",
      "  \\A w : Cardinality(Win(w)) <= 1",
      "\\* R3",
      "EffectSoundness ==",
      "  effects \\subseteq authorized",
      "\\* witness: must be reachable",
      "NoOutOfOrderClaim == FIFO",
      "====",
    ];
    const INV_LINES = [3, 4, 5, 6, 7, 8, 9, 10, 11],
      BAD_LINES = [3, 4, 5],
      WIT_LINES = [12, 13];
    const hl = line =>
      line.startsWith("\\*")
        ? svgElement("tspan", { class: "c" }, line)
        : line.match(/"[^"]*"|==|\\\/|\/\\|\\A|\\E|\\in|=>|<=|~|-{4}|={4}|[^"=\\/~<-]+|./g).map((tok, k, all) => {
            if (tok[0] === '"') return svgElement("tspan", { class: "s", ...(tok === '"none"' ? { id: "fvBroken" } : {}) }, tok);
            if (/^(==|\\\/|\/\\|\\A|\\E|\\in|=>|<=|~|-{4}|={4})$/.test(tok)) return svgElement("tspan", { class: "k" }, tok);
            if (!k && line[0] !== " " && all[1] === "==") return svgElement("tspan", { class: "n" }, tok);
            return tok;
          });
    // a small, deterministic state graph explored breadth-first
    let seed = 11;
    const rnd = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
    const SIZES = [1, 2, 3, 4, 5, 6, 6, 5],
      NODES = [],
      GEDGES = [];
    SIZES.forEach((n, L) => {
      const prev = NODES.filter(q => q.L === L - 1);
      for (let j = 0; j < n; j++) {
        const q = { L, j, id: NODES.length, x: 896 + L * 58, y: 340 + (j - (n - 1) / 2) * 64 + (L ? (rnd() - 0.5) * 18 : 0) };
        if (L) {
          const pi = n > 1 ? Math.round((j * (prev.length - 1)) / (n - 1)) : 0,
            ai = Math.min(prev.length - 1, Math.max(0, pi + (rnd() < 0.5 ? -1 : 1)));
          q.p = prev[pi].id;
          GEDGES.push([q.p, q.id]);
          if (ai !== pi && rnd() < 0.6) GEDGES.push([prev[ai].id, q.id]);
        }
        NODES.push(q);
      }
    });
    const pathTo = id => {
      const p = [];
      for (let q = NODES[id]; q; q = q.p === undefined ? null : NODES[q.p]) p.unshift(q.id);
      return p;
    };
    const BAD = pathTo(NODES.find(q => q.L === 5 && q.j === 1).id),
      WIT = pathTo(NODES.find(q => q.L === 6 && q.j === 4).id);
    let g = svgElement("defs", {}, ...deckChildren(aw.arrow("fvP", "#ab7df8")));
    g = [
      g,
      aw.lanes(
        [
          [0, 400, "SPEC"],
          [400, 860, "MODEL"],
          [860, 1340, "CHECK"],
          [1340, 1800, "TEST"],
        ],
        { id: "fvLane", width: VW, height: VH - 64 }
      ),
    ];
    g = [g, [svgElement("rect", { class: "fv-card", x: "16", y: "80", width: "368", height: "520", rx: "16" }), svgElement("text", { class: "fv-t", x: "38", y: "116" }, "SPEC · WORK QUEUE")]];
    REQ.forEach(([id, a, b], i) => {
      const y = 170 + i * 104;
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "fv-req" + String(i === 3 ? " fv-new" : ""), id: "fvR" + String(i) })),
          svgElement("rect", { x: "28", y: String(y - 34), width: "344", height: "90", rx: "10" }),
          svgElement("text", { class: "fv-id", x: "44", y: String(y) }, id),
        ],
      ];
      if (i === 3) g = [g, svgElement("text", { class: "fv-tag", x: "44", y: String(y + 32) }, "NEW")];
      const kw = s => highlightSvg(s, /\b(MUST|SHOULD)\b/g, () => "m");
      g = [g, [svgElement("text", { class: "fv-rq", x: "96", y: String(y) }, ...deckChildren(kw(a))), svgElement("text", { class: "fv-rq", x: "96", y: String(y + 32) }, ...deckChildren(kw(b))), endGroup]];
    });
    g = [g, [svgElement("rect", { class: "fv-card", x: "416", y: "80", width: "428", height: "520", rx: "16" }), svgElement("text", { class: "fv-t", x: "438", y: "116" }, "WORKQUEUE.TLA")]];
    CODE.forEach((line, i) => {
      const y = 160 + i * 29;
      g = [
        g,
        svgElement("g", { class: "fv-code", id: "fvL" + String(i) }, svgElement("rect", { x: "426", y: String(y - 21), width: "408", height: "28", rx: "5" }), svgElement("text", { x: "440", y: String(y) }, ...deckChildren(hl(line)))),
      ];
    });
    g = [g, [svgElement("text", { class: "fv-count", id: "fvCount", x: "1100", y: "100" }), svgElement("text", { class: "fv-stat", id: "fvStat", x: "1100", y: "594" })]];
    for (const [a, b] of GEDGES) g = [g, svgElement("line", { class: "fv-e", id: "fvE" + String(a) + "_" + String(b), x1: String(NODES[a].x), y1: String(NODES[a].y), x2: String(NODES[b].x), y2: String(NODES[b].y) })];
    for (const q of NODES) g = [g, svgElement("circle", { class: "fv-n", id: "fvN" + String(q.id), cx: String(q.x), cy: String(q.y), r: "9" })];
    g = [g, svgElement("circle", { class: "fm-dot fv-dot", r: "8", fill: "#79c0ff" })];
    const card = (id, k, y, hgt, head, lines) =>
      svgElement(
        "g",
        { class: "fv-res " + String(k), id: String(id) },
        ...deckChildren(
          svgElement("rect", { class: "fv-card", x: "1360", y: String(y), width: "424", height: String(hgt), rx: "16" }),
          svgElement("text", { class: "fv-rh", x: "1382", y: String(y + 36) }, head),
          lines.map(([cls, txt, dy]) => svgElement("text", { class: String(cls), x: "1382", y: String(y + dy) }, txt))
        )
      );
    g = [
      g,
      card("fvA", "g", 80, 150, "DAILY TLC · FairDAGGitHub", [
        ["fv-rt", "✓ Safety · 1,055,182 states", 80],
        ["fv-rs", "11 Nov · depth 20 · 16 min 33 s", 118],
      ]),
    ];
    g = [
      g,
      card("fvB", "r", 246, 150, "MUTANT · BrokenCAS", [
        ["fv-rt", "✗ TerminalPersistence fails", 80],
        ["fv-rs", "735 states · 7 Oct record", 118],
      ]),
    ];
    g = [
      g,
      card("fvC", "b", 412, 188, "WITNESS → CONFORMANCE TEST", [
        ["fv-tr", "NoOutOfOrderClaim fails:", 74],
        ["fv-tr", "newer Work claimed first", 102],
      ]),
    ];
    [
      ["fvGo", 1382, "Go engine"],
      ["fvJs", 1580, "JS engine"],
    ].forEach(([id, x, t]) => {
      g = [g, svgElement("g", { class: "fv-chip", id: String(id) }, svgElement("rect", { x: String(x), y: "542", width: "150", height: "40", rx: "20" }), svgElement("text", { x: String(x + 75), y: "569" }, t, " ✓"))];
    });
    g = [
      g,
      [
        svgElement("path", { class: "fm-wire p", id: "fvBack", d: "M1572 600 V636 H200 V608", "marker-end": "url(#fvP)" }),
        svgElement("text", { class: "mra-l", x: "886", y: "668", "text-anchor": "middle" }, "a surprising trace changes the spec first · then the model · then the code"),
      ],
    ];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg fv-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dot = svg.querySelector(".fv-dot"),
      nEl = NODES.map(q => $("fvN" + q.id)),
      eEl = GEDGES.map(([a, b]) => $(`fvE${a}_${b}`)),
      lEl = CODE.map((_, i) => $("fvL" + i)),
      rEl = REQ.map((_, i) => $("fvR" + i)),
      laneEl = [0, 1, 2, 3].map(i => $("fvLane" + i)),
      count = $("fvCount"),
      stat = $("fvStat"),
      broken = $("fvBroken");
    const onPath = (path, a, b) => {
      const i = path.indexOf(a);
      return i >= 0 && path[i + 1] === b;
    };
    const ease = aw.ease;
    // phase starts (ms into the cycle)
    const T = { model: 600, check: 2600, mutant: 6000, witness: 9400, back: 13200 },
      EXPLORE = 2600,
      FOUND = 1300,
      SEEK = 800,
      WSTEP = 300,
      CYC = 16200;
    let t0 = 0,
      cyc = -1,
      fired = new Set(),
      shown = 0,
      lastCount = "",
      lastStat = "";
    const once = k => !fired.has(k) && fired.add(k);
    const setText = (el, s, cls, prev) => {
      if (s === prev) return prev;
      el.textContent = s;
      el.setAttribute("class", el.id === "fvStat" ? "fv-stat " + cls : "fv-count");
      return s;
    };
    // Show evidence beside every flow node: spec, model, check, the three result cards and both engines
    const evSpec = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real work-queue guarantees",
      file: "docs/src/content/docs/specs/work-queue-specification.md",
      first: 477,
      lines: [
        "## 21. Guarantees and non-guarantees",
        "",
        "The protocol guarantees that replay is deterministic, that a Work has at most one open Claim, that only the run bound to a Dispatch can complete its Claims, that pool concurrency is never exceeded by planned Dispatches, and that every Work settles within `max_attempts` Claims once scheduling and maintenance run.",
        "",
        "It does not guarantee exactly-once effects (effects are at-least-once across attempts), that a launched run starts, that observations reflect the current state of an Issue or pull request, or that repository writers do not rewrite the queue branch. Fairness is limited to priority order and FIFO order within a priority, inside one pool; nothing is guaranteed across pools.",
      ],
      mark: [479, 481],
      note: "The work queue specification states its requirements: at most one open Claim per Work, and only priority-then-FIFO fairness inside a pool.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/work-queue-specification.md?plain=1#L477-L481",
    });
    const evModel = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real TLA+ model setup",
      file: ".github/aw/tla.md",
      first: 32,
      lines: ["## Establish the model", "", "- Read the model README, `.tla` module, `.cfg` configuration, and evidence matrix.", "- State finite constants, invariants, fairness assumptions, and temporal", "  properties."],
      mark: [34, 35],
      note: "The TLA+ guidance has agents read the .tla module and state its invariants before any check runs.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/tla.md?plain=1#L32-L36",
    });
    const evCheck = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real bounded TLC check",
      file: ".github/aw/tla.md",
      first: 38,
      lines: [
        "## Run bounded checks",
        "",
        "Prefer the model's wrapper. For direct TLC execution, read **Run direct TLC",
        "checks** after the prefix marker. Set time, memory, and worker limits; reserve",
        "time for evidence and use a fresh results directory.",
        "",
        "Record model/config hashes, checked properties, and state counts. Distinguish an",
        "exhausted finite search, a property violation, timeout, parse error, missing",
        "tool, and unfinished exploration. A partial search is never a pass.",
      ],
      mark: [44, 45, 46],
      note: "TLC runs within set limits, records state counts and never reports a partial search as a pass.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/tla.md?plain=1#L38-L46",
    });
    const evDaily = CracktroDeck.evidence({
      kind: "yaml",
      title: "Real daily TLC workflow",
      file: ".github/workflows/daily-work-queue-formal-verification.md",
      first: 2,
      lines: [
        "name: Daily Work Queue Formal Verification",
        "engine:",
        "  id: copilot",
        "  copilot-sdk: true",
        "description: Collect bounded TLC evidence for the work queue v4 model (WorkQueueV4) and prepare an artifact handoff for later agents.",
        "intent: Give maintainers and analysis agents reproducible evidence about unresolved work-queue formal verification without treating partial searches as proofs.",
        "on:",
        "  schedule: daily",
        "  workflow_dispatch:",
      ],
      mark: [2, 6, 9],
      note: "A daily workflow runs TLC on the work queue model and hands the bounded evidence to later agents.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-work-queue-formal-verification.md?plain=1#L2-L10",
    });
    const evMutant = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real negative controls",
      file: ".github/aw/tla.md",
      first: 48,
      lines: [
        "## Preserve and report evidence",
        "",
        "- Preserve counterexamples and minimize the action trace without weakening",
        "  invariants, removing fairness, or excluding troublesome states to make TLC pass.",
        "- Separate intentional negative controls and reachability witnesses from genuine",
        "  property violations. Determine whether a violation is a model error,",
        "  implementation defect, or architectural gap before reporting it.",
      ],
      mark: [50, 52, 53],
      note: "Deliberately broken models are negative controls whose counterexamples are kept apart from genuine violations.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/tla.md?plain=1#L48-L54",
    });
    const evWitness = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real traces become tests",
      file: ".github/workflows/daily-tlc-test-expert.md",
      first: 174,
      lines: [
        "## 3. Extract and maintain implementation unit tests",
        "",
        "Compare the selected invariants, boundary conditions, and action traces with",
        "existing tests of the mapped implementation. Reuse and extend the existing",
        "suite rather than creating duplicate tests. Add a small number of deterministic",
        "regressions for missing safety properties, error paths, transition ordering,",
        "and concrete counterexamples that translate to implementation behavior.",
      ],
      mark: [176, 180],
      note: "The daily TLC test expert turns invariants, action traces and counterexamples into implementation tests.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-tlc-test-expert.md?plain=1#L174-L180",
    });
    const evGo = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real Go and JS engines",
      file: "docs/src/content/docs/specs/work-queue-specification.md",
      first: 13,
      lines: [
        "The key words MUST, MUST NOT, SHOULD, and MAY are used as described in RFC 2119. The reference implementations are `actions/setup/js/work_queue_replay.cjs` (JavaScript) and `pkg/workqueue` (Go); both MUST accept and reject the same ledgers with the same error codes.",
        "",
        "## 1. Design principles",
        "",
        "1. **One append-only ledger.** Queue state is the replay of `work-queue.jsonl`. No other store is authoritative.",
      ],
      mark: [13],
      note: "The work queue has a Go and a JavaScript reference implementation, and both must accept and reject the same ledgers.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/work-queue-specification.md?plain=1#L13-L17",
    });
    const evJs = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real shared conformance fixtures",
      file: "docs/src/content/docs/specs/work-queue-specification.md",
      first: 466,
      lines: [
        "| `selection.json` | Priority-then-FIFO scheduling decisions |",
        "| `canonical-prefix.json` | Every ledger prefix: projection summary, rejection code, and next plan; the `continuation` ledger adds accepted and rejected handoffs, an assignment, and checkpoint restoration |",
        "",
        "`actions/setup/js/work_queue_conformance_fixtures.json` adds codec and replay cases consumed by both test suites.",
        "",
        "Producer backoff ([section 10.1](#101-producer-backoff)) is evaluated only in JavaScript and does not affect replay. `work_queue_backoff.test.cjs` and `check_work_queue_backoff.test.cjs` cover its windows, levels, and fail-open rule; `TestDoubleSchedule` (`pkg/parser`) covers the doubled schedules.",
      ],
      mark: [466, 469],
      note: "Shared conformance fixtures, including the priority-then-FIFO decisions, are consumed by both the Go and JavaScript test suites.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/work-queue-specification.md?plain=1#L466-L471",
    });
    [
      [evSpec, "spec"],
      [evModel, "model"],
      [evCheck, "check"],
      [evDaily, "daily"],
      [evMutant, "mutant"],
      [evWitness, "witness"],
      [evGo, "go"],
      [evJs, "js"],
    ].forEach(([b, k]) => b.classList.add("smt-evb", k));
    return {
      group: "process",
      under: "specs",
      notes:
        "What: Measured from gh-aw's specs/work-queue folder, 2 October to 14 November 2026, snapshot 14 November: 16 TLA+ modules, 218 TLC model-checker configurations, 99 deliberately broken mutants, 55 witnesses, 35 merged pull requests. On 11 November FairDAGGitHub exhausted 1,055,182 states with safety holding, while QueueOrdering was still running after 4 hours 40 minutes, reported as not established, not as a pass. Mutants must fail and witnesses must be reachable; one witness is why ordering is oldest-first best effort, not strict FIFO. The requirement wording, abridged excerpt and state graph are illustrative; names are real.\nWhy: Within configured bounds, model checking explores interleavings tests may miss. Bounded checks are strong evidence, not a proof.\nWhen: Use it for concurrency-heavy core logic.",
      enter() {
        t0 = 0;
        cyc = -1;
      },
      tick(t) {
        if (!t0) t0 = t;
        const e = t - t0,
          c = Math.floor(e / CYC),
          u = e % CYC;
        if (c !== cyc) {
          cyc = c;
          fired = new Set();
          shown = 0;
          lastCount = lastStat = "";
          count.textContent = stat.textContent = "";
        }
        const ph = u < T.check ? 0 : u < T.mutant ? 1 : u < T.witness ? 2 : 3,
          d1 = u - T.check,
          d2 = u - T.mutant,
          d3 = u - T.witness,
          passed = ph === 1 && d1 >= EXPLORE + 200,
          found = ph === 2 && d2 >= FOUND,
          wk = ph === 3 ? Math.floor((d3 - SEEK) / WSTEP) : -1;
        // nodes: breadth-first reveal, then the counterexample or the witness path
        let vis = 0;
        NODES.forEach((q, i) => {
          const on = ph === 1 ? d1 >= q.L * 300 + q.j * 40 : ph === 2 ? q.L <= 5 && d2 >= q.L * 170 + q.j * 25 : ph === 3 ? d3 >= q.L * 60 : false,
            wi = WIT.indexOf(q.id);
          vis += on;
          const el = nEl[i];
          el.classList.toggle("on", on);
          el.classList.toggle("ok", passed && on);
          el.classList.toggle("bad", found && BAD.includes(q.id));
          el.classList.toggle("wit", wi >= 0 && wk >= wi);
        });
        GEDGES.forEach(([a, b], i) => {
          const el = eEl[i];
          el.classList.toggle("on", nEl[b].classList.contains("on"));
          el.classList.toggle("bad", found && onPath(BAD, a, b));
          el.classList.toggle("wit", onPath(WIT, a, b) && wk >= WIT.indexOf(b) - 1);
        });
        if ((ph === 1 || ph === 2) && vis > shown) sfx.route(2);
        shown = vis;
        // code and spec highlights
        lEl.forEach((el, i) => {
          el.classList.toggle("on", u >= T.model + i * 120);
          el.classList.toggle("ok", passed && INV_LINES.includes(i));
          el.classList.toggle("bad", (ph === 2 && i === 1) || (found && BAD_LINES.includes(i)));
          el.classList.toggle("wit", ph === 3 && WIT_LINES.includes(i));
          if (u >= T.model + i * 120 && once("l" + i)) sfx.key(0.7);
        });
        broken.textContent = ph === 2 ? '"cas"' : '"none"';
        rEl.forEach((el, i) => {
          el.classList.toggle("on", i < 3 ? u >= 200 : u >= T.back + 600);
          el.classList.toggle("ok", passed && i < 3);
          el.classList.toggle("bad", found && i === 0);
        });
        laneEl.forEach((el, i) => el.classList.toggle("on", u >= [0, T.model, T.check, T.check + EXPLORE][i]));
        // counters: measured TLC distinct-state counts (FairDAGGitHub, BrokenCAS, WeakOrderingWitness)
        if (ph === 1) {
          const f = Math.min(1, d1 / EXPLORE);
          lastCount = setText(count, `${window.CracktroMeasurements.format({ value: Math.round(1055182 * f * f) })} distinct states · depth ${Math.min(20, 1 + Math.floor(f * 20))}`, "", lastCount);
          lastStat = setText(stat, passed ? "✓ Safety holds · exhausted" : "exploring every state…", passed ? "ok" : "", lastStat);
        } else if (ph === 2) {
          const f = Math.min(1, d2 / FOUND);
          lastCount = setText(count, `${window.CracktroMeasurements.format({ value: Math.round(735 * f) })} distinct states`, "", lastCount);
          lastStat = setText(stat, found ? "✗ TerminalPersistence violated" : "re-checking BrokenCAS…", found ? "bad" : "", lastStat);
        } else if (ph === 3) {
          lastCount = setText(count, d3 < SEEK ? "negating FIFO…" : "756 distinct states · 1 trace", "", lastCount);
          lastStat = setText(stat, d3 < SEEK + 6 * WSTEP ? "→ looking for a witness…" : "→ out-of-order Claim reached", d3 < SEEK ? "" : "wit", lastStat);
        }
        $("fvA").classList.toggle("on", u >= T.check + EXPLORE + 200);
        $("fvB").classList.toggle("on", u >= T.mutant + FOUND + 700);
        $("fvC").classList.toggle("on", u >= T.witness + SEEK + 6 * WSTEP + 200);
        $("fvGo").classList.toggle("on", u >= T.witness + SEEK + 6 * WSTEP + 900);
        $("fvJs").classList.toggle("on", u >= T.witness + SEEK + 6 * WSTEP + 1300);
        $("fvBack").classList.toggle("hot", u >= T.back);
        if (passed && once("ok")) sfx.compile();
        if (found && once("bad")) sfx.bug();
        if (u >= T.mutant + FOUND + 700 && once("B")) sfx.pop(2);
        if (wk >= 0 && wk < 6 && once("w" + wk)) sfx.pop(wk);
        if (u >= T.witness + SEEK + 6 * WSTEP + 200 && once("C")) sfx.notify(false);
        if (u >= T.witness + SEEK + 6 * WSTEP + 900 && once("go")) sfx.pop(5);
        if (u >= T.witness + SEEK + 6 * WSTEP + 1300 && once("js")) sfx.pop(6);
        if (u >= T.back + 600 && once("back")) sfx.review();
        // the witness trace walks its path
        if (ph === 3 && wk >= 0 && wk < WIT.length - 1) {
          const a = NODES[WIT[wk]],
            b = NODES[WIT[wk + 1]],
            f = ease(((d3 - SEEK) % WSTEP) / WSTEP);
          dot.style.opacity = 1;
          dot.setAttribute("cx", a.x + (b.x - a.x) * f);
          dot.setAttribute("cy", a.y + (b.y - a.y) * f);
        } else dot.style.opacity = 0;
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Formal methods turn the spec into tests"), h("h2", {}, letters("Spec · Model · "), letters("Test", "l-grad"))),
        h(
          "div",
          { class: "smt-led" },
          h("div", { class: "smt-h" }, "MEASURED · 2 Oct – 14 Nov 2026 (43 days)"),
          h(
            "div",
            { class: "smt-k" },
            ...[
              ["16", "TLA+ modules"],
              ["218", "TLC configs"],
              ["99", "mutants"],
              ["55", "witnesses"],
            ].map(([n, l]) => h("div", {}, h("b", {}, n), h("span", {}, l)))
          ),
          h("div", { class: "smt-run" }, h("i", { class: "o" }, "◔"), "11 Nov · QueueOrdering open: 178.9M states, 4 h 40 m"),
          h("div", { class: "smt-run" }, h("i", { class: "g" }, "✓"), "2 Oct – 14 Nov · 35 merged PRs changed the spec"),
          h("div", { class: "smt-cap" }, "specs/work-queue · TLC 7 Oct, 11 Nov · flow illustrative")
        ),
        svg,
        evSpec,
        evModel,
        evCheck,
        evDaily,
        evMutant,
        evWitness,
        evGo,
        evJs
      ),
    };
  },
});
