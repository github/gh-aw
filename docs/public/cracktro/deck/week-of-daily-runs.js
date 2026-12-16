window.CracktroDeck.slide({
  id: "week-of-daily-runs",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Week of daily runs: measured heat map of every daily-schedule workflow by weekday and compiled UTC hour; 00–01 empty, 02–05 busiest, weekends lighter
    resetIndex();
    const VW = 1620,
      VH = 620;
    // MEASURED: runs per weekday (Mon..Sun) and UTC hour of gh-aw's 144 workflows whose schedule starts with `daily`, snapshot 17 Nov 2026 (refresh/week-of-daily-runs.sh)
    const WD = [0, 0, 8, 13, 8, 17, 4, 7, 9, 7, 7, 11, 6, 5, 11, 6, 0, 3, 5, 3, 6, 1, 3, 4],
      WE = [0, 0, 7, 11, 8, 15, 4, 5, 7, 6, 4, 7, 4, 2, 4, 4, 0, 3, 5, 3, 6, 1, 1, 4];
    const GRID = [WD, WD, WD, WD, WD, WE, WE],
      DAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"],
      W = 144,
      WKD = 33;
    const MAX = Math.max(...GRID.flat()),
      RUNS = GRID.flat().reduce((a, b) => a + b, 0),
      TOT = GRID.map(r => r.reduce((a, b) => a + b, 0)),
      top = WD.indexOf(MAX);
    const X0 = 80,
      Y0 = 70,
      CW = 52,
      RH = 56,
      cx = hr => X0 + hr * CW,
      ry = d => Y0 + d * RH;
    let g = svgElement(
      "defs",
      {},
      svgElement(
        "pattern",
        { id: "fzwHatch", width: "8", height: "8", patternUnits: "userSpaceOnUse", patternTransform: "rotate(45)" },
        svgElement("rect", { width: "8", height: "8", fill: "#db6d2814" }),
        svgElement("line", { x1: "0", y1: "0", x2: "0", y2: "8", stroke: "#db6d28", "stroke-width": "2", opacity: ".55" })
      )
    );
    g = [g, [svgElement("text", { class: "fzw-lbl", x: "0", y: "16" }, W, " DAILY WORKFLOWS · RUNS BY WEEKDAY AND UTC HOUR"), svgElement("text", { class: "fzw-lbl", x: String(VW), y: "16", "text-anchor": "end" }, "RUNS / DAY")]];
    GRID.forEach((row, d) => {
      g = [g, svgElement("text", { class: "fzw-day" + String(d > 4 ? " we" : ""), x: String(X0 - 14), y: String(ry(d) + RH / 2 + 6) }, DAYS[d])];
      row.forEach((v, hr) => {
        const a = v ? 0.12 + 0.88 * (v / MAX) : 0;
        g = [
          g,
          svgElement(
            "g",
            { class: "fzw-c" + String(v / MAX > 0.55 ? " hi" : ""), "data-h": String(hr) },
            ...deckChildren(
              svgElement("rect", { x: String(cx(hr) + 2), y: String(ry(d) + 2), width: String(CW - 4), height: String(RH - 4), rx: "6", fill: String(v ? `rgba(68,147,248,${a.toFixed(2)})` : "#0d1117") }),
              v ? svgElement("text", { x: String(cx(hr) + CW / 2), y: String(ry(d) + RH / 2 + 6) }, v) : ""
            )
          ),
        ];
      });
      g = [
        g,
        svgElement(
          "g",
          { class: "fzw-sum" + String(d > 4 ? " we" : "") },
          svgElement("rect", { x: String(VW - 210), y: String(ry(d) + 14), width: "0", height: String(RH - 28), rx: "4" }),
          svgElement("text", { x: String(VW - 200), y: String(ry(d) + RH / 2 + 6) }, "0")
        ),
      ];
    });
    const GB = ry(7);
    for (let hr = 0; hr < 24; hr += 3) g = [g, svgElement("text", { class: "fzw-hr", x: String(cx(hr) + CW / 2), y: String(GB + 24) }, String(hr).padStart(2, "0"))];
    g = [g, svgElement("text", { class: "fzw-hr", x: String(cx(23) + CW / 2), y: String(GB + 24) }, "UTC")];
    // fuzzy windows from schedule_fuzzy_scatter.go: 00–01 never chosen, 02–05 weighted ×3
    g = [
      g,
      svgElement(
        "g",
        { class: "fzw-band no" },
        svgElement("rect", { x: String(cx(0) + 1), y: String(Y0), width: String(2 * CW - 2), height: String(7 * RH), rx: "6" }),
        svgElement("text", { x: String(cx(1)), y: String(Y0 - 12) }, "00–01 never")
      ),
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "fzw-band best" },
        svgElement("rect", { x: String(cx(2)), y: String(Y0 - 2), width: String(4 * CW), height: String(7 * RH + 4), rx: "8" }),
        svgElement("text", { x: String(cx(4)), y: String(Y0 - 12) }, "02–05 preferred ×3")
      ),
    ];
    g = [g, svgElement("g", { class: "fzw-top" }, svgElement("rect", { x: String(cx(top) - 1), y: String(ry(0) - 1), width: String(CW + 2), height: String(5 * RH + 2), rx: "8" }))];
    g = [g, svgElement("g", { class: "fzw-ph" }, svgElement("rect", { x: String(X0), y: String(Y0 - 4), width: String(CW), height: String(7 * RH + 8), rx: "8" }), svgElement("text", { x: String(X0 + CW / 2), y: String(Y0 - 12) }, "00"))];
    g = [
      g,
      svgElement(
        "g",
        { class: "fzw-key" },
        svgElement("text", { class: "b", x: "0", y: String(GB + 74) }, RUNS, " runs a week · busiest hour ", String(top).padStart(2, "0"), " UTC: ", MAX, " runs · 0 at 00–01 UTC"),
        svgElement("text", { x: "0", y: String(GB + 104) }, "weekends: ", TOT[0], " → ", TOT[5], " runs a day · ", WKD, " workflows say daily on weekdays · lighter blue = fewer runs, blank = none")
      ),
    ];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg aex-svg fzw-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    // a playhead steps one UTC hour at a time: that column switches on and every day's total bar and counter advance by the same hour
    const STEP = 110,
      LEAD = 450,
      POST = 320,
      BMAX = Math.max(...TOT),
      cols = [...Array(24)].map((_, hr) => [...svg.querySelectorAll(`.fzw-c[data-h="${hr}"]`)]),
      sums = [...svg.querySelectorAll(".fzw-sum")].map(s => [s.querySelector("rect"), s.querySelector("text")]),
      ph = svg.querySelector(".fzw-ph"),
      phText = ph.querySelector("text"),
      cap = h("div", { class: "fzw-cap" }, `MEASURED · gh-aw .github/workflows · snapshot 17 Nov 2026 · ${W} workflows with a daily schedule (plain, on weekdays, around) · first compiled cron · UTC`),
      after = [".fzw-band.no", ".fzw-band.best", ".fzw-top", ".fzw-key"].map(s => svg.querySelector(s)).concat(cap);
    let t0 = 0,
      shown = -1,
      revealed = 0;
    const setHour = hr => {
      cols.forEach((c, i) => c.forEach(e => (e.classList.toggle("on", i <= hr), e.classList.toggle("now", i === hr))));
      GRID.forEach((row, d) => {
        const n = row.slice(0, hr + 1).reduce((a, b) => a + b, 0),
          bw = (n / BMAX) * 150;
        sums[d][0].setAttribute("width", bw);
        sums[d][1].setAttribute("x", VW - 200 + bw);
        sums[d][1].textContent = n;
      });
      ph.setAttribute("transform", `translate(${Math.max(hr, 0) * CW} 0)`);
      phText.textContent = String(Math.max(hr, 0)).padStart(2, "0");
      ph.classList.toggle("on", hr >= 0 && hr < 24);
      shown = hr;
    };
    const reveal = k => (after.forEach((e, i) => e.classList.toggle("on", i < k)), (revealed = k));
    return {
      group: "engineering",
      under: "schedules",
      enter(dir) {
        t0 = 0;
        if (dir < 0) (setHour(23), cols[23].forEach(e => e.classList.remove("now")), ph.classList.remove("on"), reveal(after.length), (shown = 24));
        else (setHour(-1), reveal(0));
      },
      tick(t) {
        if (shown >= 24 && revealed >= after.length) return;
        if (!t0) t0 = t;
        const s = t - t0 - LEAD,
          hr = Math.min(24, Math.floor(s / STEP));
        if (hr > shown && hr >= 0) {
          if (hr < 24) (setHour(hr), sfx.key(0.5));
          else (cols[23].forEach(e => e.classList.remove("now")), ph.classList.remove("on"), (shown = 24));
        }
        if (shown >= 24) {
          const k = Math.min(after.length, 1 + Math.floor((s - 24 * STEP) / POST));
          if (k > revealed) (reveal(k), sfx.step());
        }
      },
      notes: `What: Measured on gh-aw, snapshot 17 November 2026: the ${W} workflows whose schedule starts with daily, placed by compiled cron on a grid of weekday by UTC hour. Each cell counts runs, ${RUNS} a week.\nWhy: It shows fuzzy scheduling at fleet scale: no runs at 00 or 01 UTC, and the busiest hour is ${String(top).padStart(2, "0")} UTC with ${MAX} weekday runs, because quiet hours are weighted three times. Weekends drop from ${TOT[0]} to ${TOT[5]} runs a day because ${WKD} workflows run on weekdays only. No cell carries more than ${MAX} of ${W}.\nWhen: Use a grid like this to check your own fleet's load before you add another daily workflow.`,
      el: h(
        "section",
        { class: "slide fzw" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "schedule: daily · 7 days × 24 UTC hours · measured"), h("h2", {}, letters("Week of "), letters("daily runs", "l-grad"))),
        svg,
        h("div", { class: "aex-foot" }, h("b", {}, "No midnight, no stampede"), ` · ${W} daily workflows · at most ${MAX} in any hour · 00–01 UTC empty`),
        cap
      ),
    };
  },
});
