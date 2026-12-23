window.CracktroDeck.slide({
  id: "adaptive-routing",
  scope: true,
  build: ({ deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Adaptive routing: the router hands a workflow its top three models, then each run, one column each, goes to one of them.
    // Every run is graded and updates that model's success rate; failures with outside causes are excused. The workflow
    // starts on the router's first pick, tries the cheapest back to back and switches once it keeps passing; when that
    // model fails, it tries the next cheapest, which
    // takes over the same way. Below, the running total cost against always using the router's first pick. All illustrative.
    resetIndex();
    // the router's top three for this workflow, in its order; static routing always uses the first. cost is per run, in $
    const MODELS = [
      { key: "S", name: "Sol 6.1", effort: "medium", cost: 3, pitch: 0 },
      { key: "T", name: "Terra 6.1", effort: "medium", cost: 2, pitch: 1 },
      { key: "H", name: "Haiku 5.5", effort: "high", cost: 1, pitch: 2 },
    ];
    // one letter per run: the key of the model that served it, lowercase when the run failed
    const RUNS = "SHHHHHhTTTTT";
    // the router hands out its picks one at a time; then the first pick goes into use and the chart appears
    const EMIT = [1200, 2300, 3400],
      SETTLE = 4800;
    // slow on purpose: each run is routed, judged, gets its verdict, sends it to its model's card, then the success rate updates
    const INTRO = 9200,
      RUN = 2900,
      P_JUDGE = 800,
      P_VERDICT = 1500,
      P_FLY = 1800,
      FLY = 1000,
      P_LEARN = 2800,
      SEG = 600,
      HOLD = 7000;
    // extra beats after the runs where something changes
    const PAUSE = { 0: 1600, 2: 2000, 6: 3000, 8: 2400 };
    const START = [];
    for (let i = 0, t = INTRO; i < RUNS.length; i++) {
      START.push(t);
      t += RUN + (PAUSE[i] || 0);
    }
    const before = i => START[i] - 1100,
      after = i => START[i] + P_LEARN + 700,
      END = START[RUNS.length - 1] + P_LEARN + 900,
      LOOP = END + HOLD;
    // [from, model in use, model being tried]: a cheaper pick is tried on back-to-back runs and takes over once it keeps passing
    const ROLES = [
      [0, "", ""],
      [SETTLE, "S", ""],
      [before(1), "S", "H"],
      [after(2), "H", ""],
      [after(6), "H", "T"],
      [after(8), "T", ""],
    ];
    const CAPTIONS = [
      [0, "The router picks its top three models for this workflow."],
      [SETTLE, "Each workflow learns its cheapest reliable model from its own runs."],
      [START[0] - 600, "Every run is judged and updates that model's success rate."],
      [before(1), "First, it tries the cheapest pick, Haiku."],
      [after(2), "Haiku keeps passing, so it takes over."],
      [after(6), "Then Haiku fails, so it tries the next cheapest, Terra."],
      [after(8), "Terra keeps passing, so it takes over."],
      [END, "The cheapest model that still works, chosen run by run."],
    ];
    // Space and Backspace jump between these beats, each landing just before its change plays: both takeovers and the final
    // comparison included, so stepping never leaves the slide before the outcome
    const BEATS = [0, START[0] - 600, before(1), after(2) - 1000, START[6] - 600, after(8) - 1000, END - 600];

    // stage geometry: the router (y is its centre), the pick cards and below them the rest of the router's ranking on the left,
    // one lane column per run with the time arrow above, the chart below
    const COLS = RUNS.length,
      ROUTER = { x: 110, w: 112, y: 606 },
      CARD = { x: 330, w: 440 },
      ROW = [396, 512, 628],
      GHOST = { y: 744, h: 64 },
      // the router's wires leave its right edge this far apart, in rank order, the rest of its ranking last
      PORT = 22,
      // verdicts land at the right end of a card's success meter (.ar-card's left padding plus .ar-meter's width)
      METER_END = CARD.x + 34 + 190,
      X0 = 884,
      CW = 62,
      BASE = 985,
      CH = 170,
      VMAX = 40,
      XB = X0 + CW * COLS + 38;
    const colX = i => X0 + CW * i + CW / 2,
      y = v => BASE - (v / VMAX) * CH,
      laneOf = run => MODELS.findIndex(m => m.key === run.toUpperCase()),
      failed = run => run !== run.toUpperCase(),
      reduced = () => CracktroDeck.reducedMotion();
    const latest = (list, e) => {
      let hit = list[0];
      for (const item of list) if (item[0] <= e) hit = item;
      return hit;
    };
    // a run's tile at time t after it started
    const phaseOf = (i, t) => {
      if (t < 0) return "";
      if (t < P_JUDGE) return "run";
      if (t < P_VERDICT) return "judge";
      return failed(RUNS[i]) ? "bad" : "ok";
    };
    // the running total cost after each run, [adaptive, static]; a failed run costs as much as a passing one
    let costA = 0,
      costS = 0;
    const TOTALS = [...RUNS].map(run => [(costA += MODELS[laneOf(run)].cost), (costS += MODELS[0].cost)]);
    const [lastA, lastS] = TOTALS[COLS - 1];
    // a model's success rate on this workflow at time e: its passing runs out of its judged runs so far, or null while untried.
    // The real selector smooths this with an optimistic prior; the plain rate keeps a failure visibly lowering the bar.
    const successRate = (m, e) => {
      let won = 0,
        lost = 0;
      for (let i = 0; i < COLS && START[i] + P_LEARN <= e; i++) {
        if (laneOf(RUNS[i]) !== m) continue;
        if (failed(RUNS[i])) lost++;
        else won++;
      }
      return won + lost ? won / (won + lost) : null;
    };

    const GLYPHS = [
      svgElement(
        "svg",
        { class: "j", viewBox: "0 0 24 24" },
        svgElement("path", { d: "M12 4v15M8 19h8M4.5 7h15M4.5 7 2 13M4.5 7 7 13M19.5 7 17 13M19.5 7 22 13" }),
        svgElement("path", { class: "pan", d: "M1.5 13h6a3 3 0 0 1-6 0ZM16.5 13h6a3 3 0 0 1-6 0Z" })
      ),
      [
        svgElement("svg", { class: "v", viewBox: "0 0 24 24" }, svgElement("path", { "data-cracktro-arrow": "ignore", d: "M5 12.5l4.6 4.6L19 7.5" })),
        svgElement("svg", { class: "x", viewBox: "0 0 24 24" }, svgElement("path", { d: "M7 7l10 10M17 7L7 17" })),
      ],
    ];
    const router = h("div", { class: "ar-router", style: { left: `${ROUTER.x}px`, top: `${ROUTER.y - 46}px` } }, "Router");
    // one wire from the router to each pick's card, drawn as that pick flies out, and a faint one to the rest of its ranking
    const wirePath = (rank, y1) => {
      const x0 = ROUTER.x + ROUTER.w,
        y0 = ROUTER.y + (rank - 1.5) * PORT,
        mid = (x0 + CARD.x) / 2;
      return `M${x0} ${y0}C${mid} ${y0} ${mid} ${y1} ${CARD.x} ${y1}`;
    };
    const wireLayer = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    wireLayer.setAttribute("class", "ar-wires");
    wireLayer.setAttribute("viewBox", "0 0 1920 1080");
    wireLayer.replaceChildren(
      ...deckChildren([
        [ROW.map((top, m) => svgElement("path", { class: "ar-wire pre", pathLength: "1", d: String(wirePath(m, top + 50)) })), svgElement("path", { class: "ar-ghost-wire", d: String(wirePath(3, GHOST.y + GHOST.h / 2)) })],
        svgElement("rect", { class: "ar-ghost-box", x: String(CARD.x + 1), y: String(GHOST.y + 1), width: String(CARD.w - 2), height: String(GHOST.h - 2), rx: "15", pathLength: "64" }),
      ])
    );
    const wires = [...wireLayer.querySelectorAll(".ar-wire")];
    // the rest of the router's ranking: never among the picks, so they never get a run
    const ghost = h(
      "div",
      { class: "ar-ghost", style: { left: `${CARD.x}px`, top: `${GHOST.y}px` } },
      ["Opus 5.5", "Sonnet 5.5", "Luna 6", "…"].map(name => h("span", {}, name))
    );
    const lanes = ROW.map(top => h("i", { class: "ar-lane pre", style: { left: `${X0 - 14}px`, top: `${top + 12}px`, width: `${CW * COLS + 28}px` } }));
    const tiles = [...RUNS].map((run, i) => {
      const tile = h("b", { class: "ar-tile", style: { left: `${colX(i) - 27}px`, top: `${ROW[laneOf(run)] + 23}px` } });
      tile.replaceChildren(...deckChildren(GLYPHS));
      return tile;
    });
    // one card per pick, numbered in the router's order and flown out of the router: model, reasoning effort, price, then its
    // learned success rate; --dx and --dy put it back inside the router until its turn
    const cards = MODELS.map((model, m) => {
      const fill = h("i"),
        rate = h("b");
      const el = h(
        "div",
        {
          class: "ar-card pre",
          style: { left: `${CARD.x}px`, top: `${ROW[m]}px` },
          "--dx": `${ROUTER.x + ROUTER.w / 2 - CARD.x - CARD.w / 2}px`,
          "--dy": `${ROUTER.y - ROW[m] - 50}px`,
        },
        h("i", { class: "ar-rank" }, `${m + 1}`),
        h("b", {}, model.name),
        h("small", {}, model.effort),
        h("em", {}, "$".repeat(model.cost)),
        h("div", { class: "ar-meter" }, fill),
        h("span", { class: "ar-pct" }, rate, h("small", {}, "success"))
      );
      return { el, fill, rate };
    });
    const pills = [
      ["use", "In use"],
      ["try", "Trying"],
    ].map(([cls, text]) => ({ el: h("div", { class: `ar-pill ${cls} off` }, text) }));
    // moves a role pill to a model's card, or hides it; a hidden pill reappears in place instead of sliding from its old card
    const place = (p, letter) => {
      if (p.at === letter) return;
      const was = p.at;
      p.at = letter;
      if (!letter) {
        p.el.classList.add("off");
        return;
      }
      const to = `translateY(${ROW[laneOf(letter)] + 14}px)`;
      if (!was) {
        p.el.style.transition = "none";
        p.el.style.transform = to;
        void p.el.offsetWidth;
        p.el.style.transition = "";
      } else p.el.style.transform = to;
      p.el.classList.remove("off");
    };
    const chart = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    chart.setAttribute("class", "ar-chart pre");
    chart.setAttribute("viewBox", "0 0 1920 1080");
    const ticks = [0, 10, 20, 30, 40].map(v => [svgElement("path", { class: "ar-axis", d: "M" + String(X0 - 24) + " " + String(y(v)) + "h10" }), svgElement("text", { class: "ar-tick", x: String(X0 - 32), y: String(y(v)) }, "$", v)]);
    // the time arrow over the lanes, after its label (mono, so the label's width is known)
    const TIME_Y = ROW[0] - 14,
      T0 = X0 - 14,
      T1 = X0 + CW * COLS + 14;
    // the key, in the plot's top-left corner: neither running total gets that high in the first runs
    const KX = X0 + 18,
      KY = y(VMAX) + 10;
    chart.replaceChildren(
      ...deckChildren([
        [
          [
            [
              [
                [
                  [
                    svgElement(
                      "g",
                      { class: "ar-time" },
                      svgElement("text", { x: String(T0), y: String(TIME_Y) }, "RUNS OVER TIME"),
                      svgElement("path", {
                        d: "M" + String(T0 + 190) + " " + String(TIME_Y) + "H" + String(T1) + "M" + String(T1 - 10) + " " + String(TIME_Y - 6) + "L" + String(T1) + " " + String(TIME_Y) + "L" + String(T1 - 10) + " " + String(TIME_Y + 6),
                      })
                    ),
                    [
                      svgElement("path", { class: "ar-axis", d: "M" + String(X0 - 14) + " " + String(y(VMAX)) + "V" + String(BASE) + "H" + String(X0 + CW * COLS) }),
                      ticks,
                      svgElement("text", { class: "ar-ytitle", x: String(X0 - 14), y: String(y(VMAX) - 24) }, "TOTAL COST"),
                    ],
                  ],
                  [startGroup(svgElement("g", { class: "ar-key" })), svgElement("path", { class: "a", d: "M" + String(KX) + " " + String(KY) + "h48" }), svgElement("text", { x: String(KX + 62), y: String(KY) }, "Adaptive routing")],
                ],
                [svgElement("path", { class: "s", d: "M" + String(KX) + " " + String(KY + 32) + "h48" }), svgElement("text", { x: String(KX + 62), y: String(KY + 32) }, "Static routing, always ", MODELS[0].name), endGroup],
              ],
              [svgElement("text", { class: "ar-runs", x: String(X0 + CW * COLS), y: String(BASE + 36) }, "RUNS →"), svgElement("path", { class: "ar-ls" }), svgElement("path", { class: "ar-la" })],
            ],
            svgElement("g", { class: "ar-ends" }, svgElement("circle", { class: "s", r: "6" }), svgElement("circle", { class: "a", r: "8" }), svgElement("text", { class: "s" }), svgElement("text", { class: "a" })),
          ],
          [
            startGroup(svgElement("g", { class: "ar-delta" })),
            svgElement("path", { d: "M" + String(XB) + " " + String(y(lastS)) + "h12V" + String(y(lastA)) + "h-12" }),
            svgElement("text", { x: String(XB + 28), y: String((y(lastA) + y(lastS)) / 2 - 8) }, "−", Math.round((1 - lastA / lastS) * 100), "%"),
          ],
        ],
        [svgElement("text", { class: "u", x: String(XB + 30), y: String((y(lastA) + y(lastS)) / 2 + 30) }, "COST"), endGroup],
      ])
    );
    const lineS = chart.querySelector(".ar-ls"),
      lineA = chart.querySelector(".ar-la"),
      ends = chart.querySelector(".ar-ends"),
      [dotS, dotA] = ends.querySelectorAll("circle"),
      [valS, valA] = ends.querySelectorAll("text"),
      delta = chart.querySelector(".ar-delta");
    const fly = h("i", { class: "ar-fly" }),
      cap = h("div", { class: "ar-cap" });
    const board = h(
      "div",
      { class: "ar-board" },
      h(
        "div",
        { class: "ar-in" },
        cap,
        wireLayer,
        router,
        ghost,
        lanes,
        chart,
        cards.map(c => c.el),
        pills.map(p => p.el),
        tiles,
        fly
      )
    );
    const sec = h("section", { class: "slide ar" }, h("div", { class: "slide-head" }, h("h2", {}, letters("Adaptive "), letters("routing", "l-grad"))), board);

    // s0 is when the story's clock started; shown caches what is on screen, so render writes only what changed
    let s0 = 0,
      fadeAt = 0,
      shown = { tiles: [] };
    const say = text => {
      cap.textContent = text;
      cap.classList.remove("in");
      void cap.offsetWidth;
      cap.classList.add("in");
    };
    // both running totals up to run n, its newest segment u of the way drawn in
    const draw = (n, u) => {
      ends.classList.toggle("on", n > 0);
      if (!n) {
        lineA.setAttribute("d", "");
        lineS.setAttribute("d", "");
        return;
      }
      const pt = i => (i < 0 ? [X0, BASE, BASE] : [colX(i), y(TOTALS[i][0]), y(TOTALS[i][1])]),
        [px, pa, ps] = pt(n - 2),
        [cx, ca, cs] = pt(n - 1),
        k = 1 - (1 - u) ** 3,
        x = px + (cx - px) * k,
        ya = pa + (ca - pa) * k,
        ys = ps + (cs - ps) * k;
      const path = (j, end) => {
        const landed = TOTALS.slice(0, n - 1).map((_, i) => `L${colX(i)} ${pt(i)[j].toFixed(1)}`);
        return `M${X0} ${BASE}${landed.join("")}L${x.toFixed(1)} ${end.toFixed(1)}`;
      };
      lineA.setAttribute("d", path(1, ya));
      lineS.setAttribute("d", path(2, ys));
      // each total's label sits beside its point, the pair nudged apart around their midpoint when the points are close
      const aboveA = ya <= ys,
        mid = (ya + ys) / 2,
        close = Math.abs(ya - ys) < 28;
      [
        [dotA, valA, ya, aboveA, TOTALS[n - 1][0]],
        [dotS, valS, ys, !aboveA, TOTALS[n - 1][1]],
      ].forEach(([dot, val, vy, up, total]) => {
        dot.setAttribute("cx", x.toFixed(1));
        dot.setAttribute("cy", vy.toFixed(1));
        val.setAttribute("x", (x + 16).toFixed(1));
        val.setAttribute("y", ((close ? mid + (up ? -14 : 14) : vy) + 8).toFixed(1));
        val.textContent = `$${total}`;
      });
    };
    // the whole slide at e ms into the story; quiet skips the sounds (jumps between beats)
    const render = (e, quiet) => {
      e = Math.max(0, e);
      const rm = reduced(),
        caption = latest(CAPTIONS, e);
      if (caption !== shown.caption) {
        shown.caption = caption;
        say(caption[1]);
      }
      // the router hands out its picks one at a time, then the chart appears
      const emitted = EMIT.filter(t => t <= e).length;
      if (emitted !== shown.emitted) {
        if (!quiet && emitted > shown.emitted) sfx.pop(emitted * 2);
        shown.emitted = emitted;
        cards.forEach((c, m) => [c.el, lanes[m], wires[m]].forEach(el => el.classList.toggle("pre", m >= emitted)));
      }
      const settled = e >= SETTLE;
      if (settled !== shown.settled) {
        shown.settled = settled;
        chart.classList.toggle("pre", !settled);
      }
      const roles = latest(ROLES, e);
      if (roles !== shown.roles) {
        const was = shown.roles,
          [, inUse, trying] = roles;
        shown.roles = roles;
        [inUse, trying].forEach((key, k) => place(pills[k], key));
        cards.forEach((c, m) => c.el.classList.toggle("current", MODELS[m].key === inUse));
        if (!quiet && was && was[1] && inUse !== was[1]) sfx.review();
      }
      // each run: the router lights the wire to the model it routes to, the run's tile is judged, then the result travels to that card
      let hot = EMIT.findIndex(t => e >= t && e < t + 900),
        flight = -1;
      tiles.forEach((tile, i) => {
        const t = e - START[i],
          phase = phaseOf(i, t);
        if (phase !== shown.tiles[i]) {
          const live = !quiet && shown.tiles[i] === "judge";
          shown.tiles[i] = phase;
          tile.className = phase ? `ar-tile ${phase}` : "ar-tile";
          if (live && phase === "bad") sfx.bug();
          else if (live) sfx.route(MODELS[laneOf(RUNS[i])].pitch);
        }
        if (t >= 0 && t < 900) hot = laneOf(RUNS[i]);
        if (t >= P_FLY && t < P_FLY + FLY && !rm) flight = i;
      });
      if (hot !== shown.hot) {
        if (shown.hot >= 0) [cards[shown.hot].el, wires[shown.hot]].forEach(el => el.classList.remove("go"));
        shown.hot = hot;
        if (hot >= 0) [cards[hot].el, wires[hot]].forEach(el => el.classList.add("go"));
        router.classList.toggle("go", hot >= 0);
      }
      if (flight !== shown.flight) {
        shown.flight = flight;
        fly.className = flight < 0 ? "ar-fly" : `ar-fly ${failed(RUNS[flight]) ? "bad" : "ok"}`;
      }
      if (flight >= 0) {
        const m = laneOf(RUNS[flight]),
          u = (e - START[flight] - P_FLY) / FLY,
          k = u < 0.5 ? 4 * u ** 3 : 1 - (2 - 2 * u) ** 3 / 2;
        fly.style.transform = `translate(${colX(flight) + (METER_END - colX(flight)) * k}px, ${ROW[m] + 50 + 23 * k}px)`;
      }
      cards.forEach((c, m) => {
        const p = successRate(m, e);
        if (p === c.value) return;
        c.value = p;
        c.el.classList.toggle("unknown", p === null);
        c.fill.style.transform = `scaleX(${p ?? 0})`;
        c.rate.textContent = p === null ? "untried" : `${Math.round(p * 100)}%`;
      });
      let n = 0;
      while (n < COLS && START[n] + P_VERDICT <= e) n++;
      const u = n && !rm ? Math.min(1, (e - START[n - 1] - P_VERDICT) / SEG) : 1;
      if (n !== shown.n || u !== shown.u) {
        shown.n = n;
        shown.u = u;
        draw(n, u);
      }
      const done = e >= END;
      if (done !== shown.done) {
        shown.done = done;
        delta.classList.toggle("on", done);
        if (done && !quiet) sfx.mr.saved();
      }
    };
    // shows the story at T ms at once, its clock then running from there
    const seek = (T, now) => {
      s0 = now - T;
      fadeAt = 0;
      shown = { tiles: [] };
      cards.forEach(c => (c.value = undefined));
      [router, ...wires, ...cards.map(c => c.el)].forEach(el => el.classList.remove("go"));
      pills.forEach(p => (p.at = undefined));
      board.classList.remove("out");
      board.classList.add("snap");
      render(T, true);
      void board.offsetWidth;
      board.classList.remove("snap");
    };
    return {
      id: "adaptive-routing",
      group: "cost",
      evidence: {
        kind: "pull",
        title: "Real adaptive routing, switched on",
        file: "PR #85208 · [test-parallel] Parallelize safe CLI tests",
        outcome: "Merged",
        first: 3,
        lines: [
          "- Added `t.Parallel()` to 10 remaining eligible top-level tests and 15 eligible table-driven subtests in the selected batch.",
          "- Kept `TestSpec_PublicAPI_SetVersionInfo` sequential because it mutates package-level version state.",
          "- Selected batch 425 of 926 for run 1352. The completed-analysis cursor remains `pkg/workflow/parse_claude_json_array_buffer_test.go`.",
          "",
          "### Validation",
          "",
          "- `make fmt` passed.",
          "- `go test -race -timeout=30m -json ./pkg/cli` passed with no failure events.",
        ],
        mark: [3],
        note: "Daily Go Test Parallelizer opened this pull request; a maintainer merged it.",
        href: "https://github.com/github/gh-aw/pull/85208",
        source: {
          kind: "yaml",
          file: ".github/workflows/daily-go-test-parallelizer.md",
          first: 14,
          lines: ["model: router/economy", "model-routing:", "  learning: true", "engine:"],
          mark: [15, 16],
          note: "learning: true under model-routing makes this routed workflow learn from its own judged runs which of the router's picks to use; learning: observe only records.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-go-test-parallelizer.md?plain=1#L14-L17",
        },
      },
      notes:
        "What: With learning: true under model-routing, the router's top three picks for a workflow compete on its own runs; the faded box stands for the rest of its ranking, which never gets a run. Time runs left to right, one column per run of the workflow. Every run is graded and updates that model's success rate on this workflow: a pass counts only if it really completed the task, and a failure counts against the model only when its run records (such as hitting a call or credit limit) or the routing judge show it was within the model's control. Failures with outside causes are excused, and runs the judge cannot settle stay uncounted. The workflow starts on the router's first pick and tries a cheaper pick on back-to-back runs, which takes over once its record, weighed against its price, earns it. When the model in use fails, another pick (here the next cheapest) gets tried the same way and takes over once it keeps passing, so the workflow keeps saving without repeating the failure. The chart compares total cost with always using the router's first pick. Models, efforts, prices, simplified success rates, trial lengths and runs are illustrative.\nWhy: The router is right on average, but one workflow may succeed on a cheaper model, and models change.\nWhen: Use it on repeated, routed workflows. Start with learning: observe, which changes no run, and check gh aw routing status.",
      enter(dir) {
        // forward: from the start, once the slide has slid in; back from the next slide: the outcome. Times use the deck's
        // slide clock, which tick also gets, so a tour parked and resumed keeps the story where it was
        if (dir < 0) seek(END, CracktroDeck.now());
        else seek(0, CracktroDeck.now() + 600);
      },
      steps() {
        const e = Math.max(0, CracktroDeck.now() - s0);
        return [BEATS.filter(b => b <= e + 300).length - 1, BEATS.length - 1];
      },
      onNext() {
        // during the short lead-in after entering, the story clock is still below zero
        const now = CracktroDeck.now(),
          e = Math.max(0, now - s0),
          next = BEATS.find(b => b > e + 300);
        if (next === undefined) return false;
        seek(next, now);
        return true;
      },
      onPrev() {
        const now = CracktroDeck.now(),
          e = now - s0;
        let k = BEATS.length - 1;
        while (k > 0 && BEATS[k] > e) k--;
        // back to the start of this beat, or to the previous beat when this one has only just begun
        const to = e - BEATS[k] > 1500 ? BEATS[k] : BEATS[k - 1];
        if (to === undefined) return false;
        seek(to, now);
        return true;
      },
      still() {
        seek(END, CracktroDeck.now());
      },
      tick(t) {
        const e = t - s0;
        if (e < LOOP) {
          render(e, false);
          return;
        }
        // the story is over: fade out, then start again from the top
        if (!fadeAt) {
          fadeAt = t;
          board.classList.add("out");
        } else if (t - fadeAt > 450) seek(0, t + 400);
      },
      el: sec,
    };
  },
});
