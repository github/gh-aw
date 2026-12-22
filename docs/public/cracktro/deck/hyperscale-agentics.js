window.CracktroDeck.slide({
  id: "hyperscale-agentics",
  scope: true,
  build: ({ aw, font, h, letters, resetIndex }) => {
    // Hyperscale Agentics: an illustrative fleet of 128,701 repositories as a unit chart (1 square ≈ 87 repos). Step 0: one
    // highlighted square is all a person can watch. Step 1: runs report into three stores (one muted strip). Steps 2–4: the
    // gh cao loop cards arrive one at a time (drift found, fix campaign ripples from the control repo, cost per wave falls).
    // Step 5 (Peak): Value. Every KPI is synthetic and tagged ILLUSTRATIVE. Deterministic: no random draws, no wall time.
    resetIndex();
    const CW = 1700,
      CH = 740,
      GW = 740,
      GH = 520,
      GY = 140,
      LANE = 718,
      LX = 1060,
      GX = 370,
      DPR = 1.25,
      CELL = 16,
      COLS = Math.floor(GW / CELL),
      ROWS = Math.floor(GH / CELL),
      SPEED = 0.36,
      LAST = 5,
      FLEET = 128701;
    const ACC = "#56d4dd",
      AMBER = "#d29922",
      GREEN = "#3fb950";
    const PER = FLEET / (COLS * ROWS);
    const hash = (i, j) => {
      const x = Math.sin(i * 127.1 + j * 311.7) * 43758.5453;
      return x - Math.floor(x);
    };
    const caoI = COLS >> 1,
      caoJ = ROWS >> 1,
      caoX = caoI * CELL,
      caoY = GY + caoJ * CELL;
    const isCao = (i, j) => i >= caoI - 1 && i < caoI + 1 && j >= caoJ - 1 && j < caoJ + 1;
    // synthetic fleet state per square: about one in seven drifts; a few stragglers survive the fix campaign
    const cells = [];
    for (let i = 0; i < COLS; i++)
      for (let j = 0; j < ROWS; j++) {
        if (isCao(i, j)) continue;
        const x = i * CELL + CELL / 2,
          y = GY + j * CELL + CELL / 2,
          drift = hash(i, j) < 0.15;
        cells.push({ i, j, x, y, drift, stay: drift && hash(j + 7, i + 3) < 0.08, dly: hash(i + 11, j + 5) * 900, dist: Math.hypot(x - caoX, y - caoY) });
      }
    const drifted = cells.filter(c => c.drift).length,
      stays = cells.filter(c => c.stay).length;
    const approx = n => `≈${window.CracktroMeasurements.format({ value: Math.round(n / 100) * 100 })}`;
    const DRIFT = approx(drifted * PER),
      FIXED = approx((drifted - stays) * PER),
      HEALTHY = `${Math.round((1 - stays / cells.length) * 100)}%`;
    const WAVES = [0.92, 0.81, 0.71, 0.62];
    const CUT = `−${Math.round((1 - WAVES[WAVES.length - 1] / WAVES[0]) * 100)}%`;
    const WATCH = { i: 7, j: 5 };
    const STORES = [
      ["OpenTelemetry", "traces · metrics · logs"],
      ["Ops database", "runs · campaigns · budgets"],
      ["Session data lake", "aw_session.jsonl → Parquet"],
    ];
    const storeY = STORES.map((_, k) => GY + ((k + 0.5) * GH) / STORES.length);
    const tag = () => h("em", { class: "hyp-ill" }, "ILLUSTRATIVE");
    const cv = h("canvas", { class: "hyp-cv", width: CW * DPR, height: CH * DPR, style: "--i:1" });
    const ctx = cv.getContext("2d");
    const strip = h("div", { class: "hyp-strip" }, h("i", {}, "every run reports into"), ...STORES.map(([b, s]) => h("div", {}, h("b", {}, b), h("span", {}, s))));
    const card = (n, name, kpi, sub, ...extra) => h("div", { class: "hyp-out", style: `--n:${n}` }, h("header", {}, h("b", {}, name), h("strong", {}, kpi), tag()), h("span", {}, sub), ...extra);
    const bars = WAVES.map((v, k) => h("i", { style: `--h:${v * 100}%;--k:${k}` }, h("span", {}, v.toFixed(2))));
    const outs = [
      card(0, "Monitoring", `${DRIFT} drifted`, "one query over the stores finds the drift"),
      card(1, "Evolution", `${FIXED} fixed`, "a fix campaign ripples out from the control repo"),
      card(2, "Cost control", "under budget", "AI Credits per repo, wave by wave", h("div", { class: "hyp-spark" }, ...bars)),
      h(
        "div",
        { class: "hyp-val", style: "--n:3" },
        h("header", {}, h("b", {}, "Value"), tag()),
        h("div", {}, "healthy repositories", h("strong", {}, HEALTHY)),
        h("div", {}, "repositories fixed", h("strong", {}, FIXED)),
        h("div", {}, "cost per fix", h("strong", {}, CUT))
      ),
    ];
    const el = h(
      "section",
      { class: "slide hyp", "--lg": ACC },
      h(
        "div",
        { class: "slide-head" },
        h("div", { class: "kicker" }, "gh cao · agentic workflows at fleet scale", h("span", { class: "sx-tag" }, "RESEARCH PROTOTYPE · ILLUSTRATIVE FLEET")),
        h("h2", {}, letters("At 128,701 repos you can't watch runs, "), letters("only aggregates", "l-grad"))
      ),
      h("div", { class: "hyp-scale", style: "--i:0" }, h("b", {}, window.CracktroMeasurements.format({ value: FLEET })), h("span", {}, "repositories running agents"), tag()),
      cv,
      h("div", { class: "hyp-per" }, `1 square ≈ ${Math.round(PER)} repositories · amber outline = drifted`),
      strip,
      h("div", { class: "hyp-outs" }, ...outs)
    );
    const mono = () => font("mono");
    const ease = aw.ease;
    // cur is the step; ms is time since that step began (Infinity paints it finished)
    let cur = 0,
      ms = Infinity,
      t0 = null,
      anim = false;
    const draw = () => {
      ctx.setTransform(DPR, 0, 0, DPR, 0, 0);
      ctx.clearRect(0, 0, CW, CH);
      ctx.textBaseline = "alphabetic";
      const sz = CELL - 4,
        off = 2,
        front = cur === 3 ? ms * SPEED : cur > 3 ? Infinity : -1;
      for (const c of cells) {
        if (cur === 0 && ms < c.i * 25) continue;
        const shown = cur > 2 || (cur === 2 && ms >= c.dly),
          fixed = c.drift && !c.stay && front >= c.dist,
          bad = c.drift && shown && !fixed,
          ring = cur === 3 && c.dist <= front && front - c.dist < 60;
        const x = c.i * CELL + off,
          y = GY + c.j * CELL + off;
        ctx.fillStyle = ring ? ACC : fixed ? "#2a8f99" : bad ? "#3d2c0a" : "#1d4c56";
        ctx.fillRect(x, y, sz, sz);
        if (bad) {
          ctx.strokeStyle = AMBER;
          ctx.lineWidth = 2;
          ctx.strokeRect(x + 1, y + 1, sz - 2, sz - 2);
        }
      }
      // the CAO control repository fills a 2x2 block in the middle of the fleet
      const cs = 2 * CELL - 6;
      ctx.fillStyle = cur === 3 && ms < 700 ? ACC : "#f0f6fc";
      ctx.beginPath();
      ctx.roundRect(caoX - cs / 2, caoY - cs / 2, cs, cs, 4);
      ctx.fill();
      ctx.font = `700 13px ${mono()}`;
      const ct = "cao",
        ctw = ctx.measureText(ct).width;
      ctx.fillStyle = "#0d1117cc";
      ctx.fillRect(caoX - ctw / 2 - 4, caoY - cs / 2 - 24, ctw + 8, 17);
      ctx.fillStyle = "#f0f6fc";
      ctx.fillText(ct, caoX - ctw / 2, caoY - cs / 2 - 11);
      // step 0: the one square a person can actually watch
      if (cur === 0) {
        const a = Math.min(1, Math.max(0, (ms - 1200) / 400));
        const wx = WATCH.i * CELL,
          wy = GY + WATCH.j * CELL;
        ctx.globalAlpha = a;
        ctx.fillStyle = "#f0f6fc";
        ctx.fillRect(wx + off, wy + off, sz, sz);
        ctx.strokeStyle = "#f0f6fc";
        ctx.lineWidth = 2;
        ctx.strokeRect(wx - 4, wy - 4, CELL + 8, CELL + 8);
        ctx.beginPath();
        ctx.moveTo(wx + CELL + 4, wy + CELL / 2);
        ctx.lineTo(wx + CELL + 40, wy + CELL / 2);
        ctx.stroke();
        const txt = `the runs you can watch: 1 of ${window.CracktroMeasurements.format({ value: FLEET })} repos`;
        ctx.font = `600 17px ${mono()}`;
        const tw = ctx.measureText(txt).width;
        ctx.fillStyle = "#0d1117e6";
        ctx.fillRect(wx + CELL + 44, wy - 6, tw + 16, 30);
        ctx.fillStyle = "#f0f6fc";
        ctx.fillText(txt, wx + CELL + 52, wy + 15);
        ctx.globalAlpha = 1;
      }
      // step 1+: runs report into the stores; packets travel once, then faint guides remain
      if (cur >= 1) {
        ctx.strokeStyle = "#3d444d";
        ctx.lineWidth = 2;
        ctx.setLineDash([3, 7]);
        for (const y of storeY) {
          ctx.beginPath();
          ctx.moveTo(GW + 8, y);
          ctx.lineTo(790, y);
          ctx.stroke();
        }
        ctx.setLineDash([]);
      }
      if (cur === 1 && ms < 2600)
        for (let n = 0; n < 120; n++) {
          const c = cells[Math.floor(hash(n, 3) * cells.length)],
            v = (ms - n * 14) / 1000;
          if (v <= 0 || v >= 1) continue;
          const k = n % 3,
            e = ease(v),
            x = c.x + (790 - c.x) * e,
            y = c.y + (storeY[k] - c.y) * (1 - (1 - v) ** 2);
          ctx.fillStyle = ACC;
          ctx.globalAlpha = 0.35 + 0.65 * v;
          ctx.beginPath();
          ctx.arc(x, y, 2.5 + v * 2, 0, Math.PI * 2);
          ctx.fill();
          ctx.globalAlpha = 1;
        }
      // step 3+: the feedback lane from the Evolution card back into the control repository
      if (cur >= 3) {
        const ey = 191;
        ctx.strokeStyle = "#56d4dd88";
        ctx.lineWidth = 3;
        ctx.setLineDash([10, 10]);
        ctx.lineDashOffset = cur === 3 && ms < 1500 ? -(ms / 30) % 20 : 0;
        ctx.beginPath();
        ctx.moveTo(1090, ey);
        ctx.lineTo(LX, ey);
        ctx.lineTo(LX, LANE);
        ctx.lineTo(GX, LANE);
        ctx.lineTo(GX, GY + GH + 14);
        ctx.stroke();
        ctx.setLineDash([]);
        ctx.lineDashOffset = 0;
        ctx.fillStyle = ACC;
        ctx.beginPath();
        ctx.moveTo(GX, GY + GH + 4);
        ctx.lineTo(GX - 9, GY + GH + 18);
        ctx.lineTo(GX + 9, GY + GH + 18);
        ctx.fill();
        ctx.font = `600 16px ${mono()}`;
        ctx.fillText("↺ the control repo sends a fix campaign back into the fleet", GX + 24, LANE - 14);
      }
    };
    const SAY = [
      `A unit chart of an illustrative fleet: ${window.CracktroMeasurements.format({ value: FLEET })} repositories, one square for about ${Math.round(PER)}. One square is highlighted: the runs a person can watch.`,
      "Packets flow from the squares into a muted strip of three stores: OpenTelemetry, an ops database and a session data lake.",
      `Monitoring arrives: one query over the stores outlines drifted squares in amber, ${DRIFT} repositories.`,
      `Evolution arrives: a fix campaign ripples out from the control repository and turns most amber squares teal, ${FIXED} fixed.`,
      `Cost control arrives: four campaign waves under a budget line, each costing fewer AI Credits per repository, from ${WAVES[0]} to ${WAVES[WAVES.length - 1]}.`,
      `Value, the Peak: ${HEALTHY} healthy repositories, ${FIXED} fixed, cost per fix ${CUT}. All illustrative.`,
    ];
    const show = (s, animate) => {
      cur = s;
      anim = animate && !CracktroDeck.reducedMotion();
      ms = anim ? 0 : Infinity;
      t0 = null;
      el.classList.toggle("still", !anim);
      strip.classList.toggle("on", s >= 1);
      outs.forEach((o, k) => o.classList.toggle("on", s >= k + 2));
      draw();
    };
    return {
      group: "cao",
      evidence: {
        kind: "yaml",
        title: "A real shared OTLP import",
        file: ".github/workflows/shared/otlp.md",
        first: 6,
        lines: [
          "observability:",
          "  otlp:",
          "    endpoint:",
          "      - url: ${{ secrets.GH_AW_OTEL_SENTRY_ENDPOINT }}",
          "        headers:",
          "          Authorization: ${{ secrets.GH_AW_OTEL_SENTRY_AUTHORIZATION }}",
          "      - url: ${{ secrets.GH_AW_OTEL_GRAFANA_ENDPOINT }}",
          "        headers:",
          "          Authorization: ${{ secrets.GH_AW_OTEL_GRAFANA_AUTHORIZATION }}",
        ],
        mark: [6, 9, 12],
        note: "The telemetry leg already ships: this shared import sends each importing workflow's spans to two OTLP backends, with endpoints and headers kept in secrets; the operations database and lake remain a prototype.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/shared/otlp.md?plain=1#L6-L14",
      },
      notes:
        "What: Illustrative and synthetic: the fleet size, drift, fixes, costs and percentages are invented; gh cao, Central Agentic Ops, is a GitHub Next research prototype. Each square stands for about 87 of 128,701 repositories, and the one highlighted square is all a person can watch. Runs report into OpenTelemetry, an operations database and a session data lake. Press → to add the loop one card at a time: monitoring finds drift with one query, evolution sends a fix campaign from the control repository, cost control keeps each wave under budget, and value closes it.\nWhy: At fleet scale nobody reads individual runs; you manage from aggregates. Only the OpenTelemetry export ships today, shown under Show evidence.\nWhen: Think this way once you operate agents across many organisations; the next slide shows how one campaign rolls out.",
      enter(dir) {
        show(dir < 0 ? LAST : 0, dir >= 0);
      },
      steps: () => [cur, LAST],
      onNext() {
        if (cur >= LAST) return false;
        show(cur + 1, true);
        return true;
      },
      onPrev() {
        if (cur <= 0) return false;
        show(cur - 1, false);
        return true;
      },
      describe: k => SAY[Math.max(0, Math.min(LAST, k))],
      still() {
        show(LAST, false);
      },
      tick(t) {
        if (!anim) return;
        t0 ??= t;
        ms = t - t0;
        if (ms > 2800) {
          anim = false;
          ms = Infinity;
        }
        draw();
      },
      el,
    };
  },
});
