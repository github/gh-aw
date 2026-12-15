window.CracktroDeck.slide({
  id: "ephemerals",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Ephemerals: safe outputs expire so human attention does not; one day playhead replays 21 illustrative days without an end (19 open items) and with close-older, deduplicate, expires, hide-older and stop-after (4 open), landing on the gap
    resetIndex();
    const DAYS = 21,
      DW = 32,
      TX = 350,
      START = 600,
      DAY = 230,
      STOP = 18,
      LAST = 2;
    // lanes: [safe output or trigger, front matter, colour]
    const LANES = [
      ["create-issue", "close-older-issues: true", "#79c0ff"],
      ["create-issue", "deduplicate-by-title: 1", "#a5d6ff"],
      ["create-discussion", "expires: 3", "#79c0ff"],
      ["add-comment", "hide-older-comments: true", "#a5d6ff"],
      ["create-pull-request", "expires: 14", "#79c0ff"],
      ["on: daily", `stop-after: +${STOP}d`, "#a5d6ff"],
    ];
    // items: [lane, start day, end day (null = still open), end kind, label, cleanup line]
    const ITEMS = [
      [0, 0, 7, "rep", "weekly report #31", "#38 closes #31 · not planned"],
      [0, 7, 14, "rep", "weekly report #38", "#45 closes #38 · not planned"],
      [0, 14, null, "", "weekly report #45"],
      [1, 3, null, "", "flaky test: cart"],
      [1, 10, 10.5, "dup", "flaky test: carts", "duplicate title dropped · distance 1"],
      [1, 16, 16.5, "dup", "Flaky test: cart", "duplicate title dropped · exact"],
      [4, 2, 16, "exp", "draft: bump deps", "draft PR closed · 14 days"],
      [4, 17, null, "", "draft: bump deps"],
      ...[1, 5, 9, 13, 17].map(d => [2, d, d + 3, "exp", "status", "discussion closed · OUTDATED"]),
      ...[2, 6, 10, 12, 16, 19].map((d, i, a) => [3, d, a[i + 1] ?? null, a[i + 1] ? "hid" : "", "💬", "older comment hidden · outdated"]),
    ];
    const made = d => ITEMS.filter(([, s]) => s <= d).length,
      open = d => ITEMS.filter(([, s, e, k]) => s <= d && k !== "dup" && (e === null || d < e)).length;
    const TOTAL = made(DAYS),
      LEFT = open(DAYS);
    const stack = {};
    const lanes = LANES.map(([k, f, c], i) => h("div", { class: "eph-lane", "--c": c, style: { top: `${84 + i * 74}px` } }, h("div", { class: "k" }, k), h("div", { class: "f" }, f)));
    const bars = ITEMS.map(([ln, s, , , label]) => {
      const b = h("div", { class: "eph-bar", style: { left: `${TX + s * DW}px` } }, label);
      b.k = stack[ln] = (stack[ln] ?? -1) + 1;
      lanes[ln].append(b);
      return b;
    });
    const runs = Array.from({ length: DAYS }, (_, d) => {
      const r = h("div", { class: "eph-run", style: { left: `${TX + d * DW + 9}px` } });
      lanes[5].append(r);
      return r;
    });
    const stop = h("div", { class: "eph-stop", style: { left: `${TX + STOP * DW + 4}px` } }, "■ stopped");
    lanes[5].append(stop);
    const now = h("div", { class: "eph-now" }),
      dayNo = h("span", {}, "0"),
      mode = h("div", { class: "eph-mode raw" }, "WITHOUT AN END");
    const board = h(
      "div",
      { class: "eph-board", "--c": "#8b949e", "--i": 0 },
      h("i", {}, "SAFE OUTPUTS · DAY ", dayNo, " / 21"),
      mode,
      h(
        "div",
        { class: "eph-axis" },
        [0, 7, 14, 21].map(d => h("span", { style: { left: `${d * DW}px` } }, `day ${d}`))
      ),
      lanes,
      now
    );
    // chart: open items asking for attention, without (orange, dashed) and with (blue, solid)
    const X0 = 40,
      X1 = 384,
      Y0 = 20,
      Y1 = 220,
      cx = d => X0 + ((X1 - X0) * d) / DAYS,
      cy = v => Y1 - ((Y1 - Y0) * v) / 20;
    const path = f => {
      let d = `M${cx(0)} ${cy(f(0))}`;
      for (let x = 0.05; x <= DAYS + 1e-9; x += 0.05) d += ` L${cx(x).toFixed(1)} ${cy(f(x)).toFixed(1)}`;
      return d;
    };
    let g = svgElement(
      "defs",
      {},
      svgElement("clipPath", { id: "eph-cw" }, svgElement("rect", { x: "0", y: "0", width: "0", height: "250" })),
      svgElement("clipPath", { id: "eph-ce" }, svgElement("rect", { x: "0", y: "0", width: "0", height: "250" }))
    );
    [0, 10, 20].forEach(
      v => (g = [g, [svgElement("line", { class: "grid", x1: String(X0), x2: String(X1), y1: String(cy(v)), y2: String(cy(v)) }), svgElement("text", { x: String(X0 - 10), y: String(cy(v) + 5), "text-anchor": "end" }, v)]])
    );
    [0, 7, 14, 21].forEach(d => (g = [g, svgElement("text", { x: String(cx(d)), y: "246", "text-anchor": "middle" }, d)]));
    g = [g, svgElement("g", { "clip-path": "url(#eph-cw)" }, svgElement("path", { d: String(path(made)), fill: "none", stroke: "#db6d28", "stroke-width": "4", "stroke-dasharray": "9 6" }))];
    g = [g, svgElement("g", { "clip-path": "url(#eph-ce)" }, svgElement("path", { d: String(path(open)), fill: "none", stroke: "#79c0ff", "stroke-width": "5", "stroke-linejoin": "round" }))];
    g = [g, svgElement("line", { class: "cur", x1: "0", x2: "0", y1: String(Y0 - 8), y2: String(Y1), stroke: "#f0f6fc", "stroke-opacity": ".55", "stroke-width": "2" })];
    const gx = X1 + 16;
    g = [
      g,
      svgElement(
        "g",
        { class: "eph-gap" },
        svgElement("path", { d: "M" + String(gx - 6) + " " + String(cy(TOTAL)) + " H" + String(gx) + " V" + String(cy(LEFT)) + " H" + String(gx - 6), fill: "none", stroke: "#f0f6fc", "stroke-width": "2" }),
        svgElement("text", { x: String(gx + 10), y: String((cy(TOTAL) + cy(LEFT)) / 2 - 2) }, TOTAL - LEFT, " fewer"),
        svgElement("text", { class: "s", x: String(gx + 10), y: String((cy(TOTAL) + cy(LEFT)) / 2 + 20) }, "never wait"),
        svgElement("text", { class: "s", x: String(gx + 10), y: String((cy(TOTAL) + cy(LEFT)) / 2 + 38) }, "on a human")
      ),
    ];
    const chart = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    chart.setAttribute("class", "eph-chart");
    chart.setAttribute("viewBox", "0 0 500 250");
    chart.setAttribute("aria-hidden", "true");
    chart.replaceChildren(...deckChildren(g));
    const [clipW, clipE] = chart.querySelectorAll("clipPath rect"),
      cur = chart.querySelector(".cur");
    const without = h("b", { "--sc": "#ffa657" }, "0"),
      withE = h("b", { "--sc": "#79c0ff" }, "–");
    const log = h("div", { class: "eph-log" }, "\u00a0");
    const side = h(
      "div",
      { class: "eph-side", "--c": "#79c0ff", "--i": 1 },
      h("i", {}, "OPEN ITEMS ASKING FOR ATTENTION"),
      h("div", { class: "eph-stat raw", "--sc": "#db6d28" }, h("span", {}, "without an end"), without),
      h("div", { class: "eph-stat", "--sc": "#79c0ff" }, h("span", {}, "with ephemerals"), withE),
      chart,
      log
    );
    const el = h(
      "section",
      { class: "slide eph", role: "img" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Ephemerals · who cleans up after agents?"), h("h2", {}, letters("Safe outputs expire "), h("br"), letters("so "), letters("human attention does not", "l-grad"))),
      board,
      side,
      h(
        "div",
        { class: "eph-foot", "--c": "#79c0ff", "--i": 2 },
        h("i", {}, "MARKER"),
        h("span", {}, "- [", h("b", {}, "x"), "] expires <!-- gh-aw-expires: … --> · uncheck to keep it"),
        h("span", { class: "tag" }, "ILLUSTRATIVE · SYNTHETIC DATA")
      )
    );
    const LABELS = [
      `Illustrative, synthetic data: twenty-one days of agent safe outputs without an end; ${TOTAL} items stay open asking for human attention.`,
      `Illustrative, synthetic data: the same twenty-one days with close-older, deduplicate-by-title, expires, hide-older-comments and stop-after; ${LEFT} items stay open.`,
      `Illustrative, synthetic data: ${TOTAL} open items without an end against ${LEFT} with ephemerals; ${TOTAL - LEFT} fewer items ever wait on a human.`,
    ];
    let step = 0,
      t0 = 0,
      fired = new Set();
    // draw one frame: step 0 replays the days without an end, steps 1 and 2 with ephemerals; live = play sounds
    const draw = (st, day, live) => {
      const raw = st === 0;
      const fire = (key, fn) => live && !fired.has(key) && (fired.add(key), fn());
      ITEMS.forEach(([, s, end, kind, label, line], i) => {
        const b = bars[i];
        if (day < s) return (b.className = "eph-bar");
        const done = !raw && end !== null && day >= end;
        b.className = `eph-bar on${raw ? " raw" : ""}${done ? " " + kind : ""}`;
        if (kind === "dup") b.textContent = done ? "✕ duplicate" : label;
        b.style.top = raw ? `${25 - b.k * 4}px` : kind === "dup" ? "9px" : "";
        b.style.zIndex = raw || kind === "dup" ? b.k + 1 : "";
        b.style.width = !raw && kind === "dup" ? `${4.5 * DW}px` : `${Math.max(DW * 0.8, ((done ? end : day) - s) * DW)}px`;
        fire("c" + i, () => sfx.pop(i % 8));
        if (done)
          fire("e" + i, () => {
            log.textContent = line;
            kind === "exp" || kind === "dup" ? sfx.step(-1) : sfx.key(0.7);
          });
      });
      runs.forEach((r, d) => (r.className = `eph-run${day >= d && (raw || d < STOP) ? " on" : ""}${raw ? " raw" : ""}`));
      stop.classList.toggle("on", !raw && day >= STOP);
      if (!raw && day >= STOP)
        fire("stop", () => {
          log.textContent = "daily schedule stopped · stop-after";
          sfx.notify(false);
        });
      if (!live && !raw) log.textContent = day >= DAYS ? `${LEFT} still open · ${TOTAL - LEFT} closed, dropped or hidden` : "\u00a0";
      if (raw) log.textContent = day >= DAYS ? `${TOTAL} still open · nobody cleans up` : "\u00a0";
      mode.className = `eph-mode ${raw ? "raw" : "with"}`;
      mode.textContent = raw ? "WITHOUT AN END" : "WITH EPHEMERALS";
      dayNo.textContent = Math.floor(day);
      now.style.left = `${378 + day * DW}px`;
      const x = cx(day);
      clipW.setAttribute("width", raw ? x + 4 : cx(st === LAST ? DAYS : day) + 4);
      clipE.setAttribute("width", raw ? 0 : x + 4);
      cur.setAttribute("x1", x);
      cur.setAttribute("x2", x);
      without.textContent = made(day);
      withE.textContent = raw ? "–" : open(day);
      el.classList.toggle("eph-final", st === LAST);
      el.setAttribute("aria-label", LABELS[st]);
    };
    const go = (st, animate) => {
      step = st;
      fired = new Set();
      t0 = animate && st < LAST && !CracktroDeck.reducedMotion() ? -1 : 0;
      draw(st, t0 ? 0 : DAYS, false);
      if (st === LAST) sfx.review();
    };
    return {
      group: "engineering",
      id: "ephemerals",
      evidence: {
        kind: "yaml",
        title: "Real outputs that carry their own end",
        file: ".github/workflows/daily-news.md",
        first: 65,
        lines: ["  create-discussion:", "    expires: 3d", '    category: "daily-news"', "    max: 1", "    close-older-discussions: true"],
        mark: [66, 69],
        note: "expires closes the discussion after three days, and close-older-discussions closes the previous report when a new one is posted.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-news.md?plain=1#L65-L69",
      },
      notes:
        "What: Three illustrative weeks with synthetic issues, replayed twice on one day playhead. Without an end, the nineteen items agents write all stay open. With ephemerals only four do: close-older-issues replaces the last report, deduplicate-by-title drops repeats, expires adds a checked expiry marker that the generated agentics-maintenance workflow honours, hide-older-comments minimizes rather than deletes, and stop-after ends a schedule at a deadline.\nWhy: Agents write tirelessly, and human attention is a repository's scarcest resource. The counts are synthetic, not measured; the settings are real front matter.\nWhen: Give every recurring output an end; uncheck the marker to keep an item, and keep maintenance enabled or expires does nothing.",
      enter(dir) {
        go(dir < 0 ? LAST : 0, dir >= 0);
      },
      steps: () => [step, LAST],
      onNext() {
        if (step >= LAST) return false;
        if (t0) {
          t0 = 0;
          draw(step, DAYS, false);
          return true;
        }
        go(step + 1, true);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        go(step - 1, false);
        return true;
      },
      still() {
        go(LAST, false);
      },
      tick(t) {
        if (!t0) return;
        if (t0 < 0) t0 = t;
        const day = Math.max(0, Math.min(DAYS, (t - t0 - START) / DAY));
        draw(step, day, true);
        if (day >= DAYS) {
          t0 = 0;
          draw(step, DAYS, false);
          sfx.notify(step === 0);
        }
      },
      el,
    };
  },
});
