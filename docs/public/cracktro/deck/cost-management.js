window.CracktroDeck.slide({
  id: "cost-management",
  scope: true,
  build: ({ font, h, letters, resetIndex, sfx }) => {
    // Cost management: guard, measure, optimize (+ model routing)
    resetIndex();
    const STEPS = [
      { id: "on", n: 1, label: "Scheduling", c: "#d29922", aic: 700, bar: "weekly" },
      { id: "steps", n: 2, label: "Deterministic", c: "#d29922", aic: 420, bar: "steps" },
      { id: "cost", n: 2, label: "Cost guard", c: "#d29922", aic: 420, bar: "caps" },
      { id: "agent", n: 5, label: "Sub-agent", c: "#d29922", aic: 160, bar: "haiku" },
      { id: "router", n: 1, label: "Model routing", c: "#ab7df8", aic: 110, bar: "routed" },
    ];
    const BASE = 2800;
    const K = "#ff7b72",
      V = "#a5d6ff",
      G = "#7ee787",
      D = "#656c76",
      T = "#f0f6fc",
      C = "#8b949e",
      O = "#ffa657";
    const linesFor = s => {
      const L = [
        { t: [["---", D]] },
        {
          id: "on",
          t: [
            ["on: ", K],
            [s >= 1 ? "weekly" : "daily", V, "v"],
          ],
          k: s >= 1 ? "on2" : "on1",
        },
        { t: [["tools:", K]] },
        {
          t: [
            ["  github: ", K],
            ["pull_requests", G],
          ],
        },
        { t: [["safe-outputs:", K]] },
        { t: [["  create-issue:", K]] },
      ];
      if (s >= 2)
        L.push(
          {
            id: "steps",
            t: [
              ["steps: ", K],
              ["# deterministic compute", C],
            ],
          },
          {
            t: [
              ["  - run: ", K],
              ["gh pr list --json title,body > prs.json", G],
            ],
          }
        );
      if (s >= 3)
        L.push(
          {
            id: "cost",
            t: [
              ["max-ai-credits: ", K],
              ["500", O],
            ],
          },
          {
            t: [
              ["max-daily-ai-credits: ", K],
              ["1000", O],
            ],
          }
        );
      if (s >= 5)
        L.push({
          id: "router",
          t: [
            ["model: ", K],
            ["router", V],
          ],
        });
      L.push({ t: [["---", D]] }, { t: [["# Daily PR Summary", T]] }, { t: [["", T]], k: "b1" });
      if (s >= 4)
        L.push(
          {
            t: [
              ["(1) Summarize each PR in prs.json with the ", T],
              ["`pr-summary`", O],
              [" subagent", T],
            ],
          },
          { t: [["(2) Create executive summary from PR summaries into an issue", T]] },
          ...(s >= 5 ? [] : [{ t: [["", T]], k: "b2" }]),
          {
            id: "agent",
            t: [
              ["## agent: ", T],
              ["`pr-summary`", O],
            ],
          },
          { t: [["---", D]], k: "d3" },
          {
            t: [
              ["models: ", K],
              ["haiku", V],
            ],
          },
          { t: [["---", D]], k: "d4" },
          { t: [["Create an executive summary of the PR.", T]] }
        );
      else L.push({ t: [["Create an issue with the executive summary of the activity", T]] }, { t: [["in the repo yesterday.", T]] });
      return L;
    };
    const code = h("div", { class: "cm-code" });
    const ed = h("div", { class: "cm-ed" }, h("div", { class: "cm-tab" }, "⬇ daily-pr-summary.md", h("span", {}, "×"), h("b", { class: "sv" }, "")), h("div", { class: "cm-crumb" }, ".github › workflows › daily-pr-summary.md"), code);
    const sv = ed.querySelector(".sv");
    let seen = new Set();
    const render = s => {
      const L = linesFor(s),
        rows = {},
        now = new Set();
      code.replaceChildren();
      L.forEach((l, i) => {
        const key = l.k || l.t.map(x => x[0]).join("");
        now.add(key);
        const tx = h(
          "span",
          { class: "tx" },
          l.t.map(([x, c, cls]) => h("span", { class: cls || "", style: { color: c } }, x))
        );
        const row = h("div", { class: `cm-row${seen.size && !seen.has(key) ? (l.id === "on" ? " chg" : " new") : ""}` }, h("span", { class: "no" }, String(i + 1)), tx);
        if (seen.size && !seen.has(key)) row.querySelector(".tx").style.animationDelay = `${(i % 6) * 40}ms`;
        code.append(row);
        if (l.id) rows[l.id] = { i, tx };
      });
      seen = now;
      STEPS.slice(0, s).forEach((st, j) => {
        const r = rows[st.id];
        if (!r) return;
        let w = 0;
        for (let k = r.i; k < r.i + st.n; k++) w = Math.max(w, code.children[k].querySelector(".tx").offsetWidth);
        const hot = j === s - 1 ? " hot" : "";
        code.append(h("div", { class: `cm-hl${hot}`, "--c": st.c, style: { top: `${8 + r.i * 28}px`, height: `${st.n * 28}px`, width: `${w + 30}px` } }));
        code.append(h("div", { class: `cm-pill${hot}`, "--c": st.c, style: { left: "740px", top: `${8 + r.i * 28 - 9}px` } }, h("b", {}, String(j + 1).padStart(2, "0")), st.label));
      });
      sv.textContent = s ? `${s} / ${STEPS.length} optimizations` : "baseline";
    };
    const num = h("b", {}, "2,800"),
      delta = h("em", {}, "−96%");
    const chips = [
      ["Guard", "#d29922"],
      ["Measure", "#d29922"],
      ["Optimize", "#d29922"],
    ].map(([x, c]) => h("span", { "--c": c }, x));
    const BARS = [{ bar: "daily", c: "#8b949e", aic: BASE }, ...STEPS];
    const bars = BARS.map(b => h("div", { class: "cm-bar", "--c": b.c }, h("span", {}, window.CracktroMeasurements.format({ value: b.aic })), h("div", {}), h("small", {}, b.bar)));
    const guard = h("div", { class: "cm-guard" }, "🛡", h("span", {}, "Hard caps: 500 AIC / run · 1,000 AIC / day"));
    const meter = h(
      "div",
      { class: "cm-meter" },
      h("div", { class: "cm-gmo" }, chips),
      h("i", {}, "AI credits per week · illustrative"),
      h("div", { class: "cm-big" }, num, h("small", {}, "AIC"), delta),
      h("div", { class: "cm-bars" }, bars),
      guard
    );
    const cv = h("canvas", { width: 1260, height: 568 }),
      ctx = cv.getContext("2d");
    const route = h("div", { class: "cm-route" }, cv, h("i", {}, "model: router"));
    const MODELS = [
      ["robust", "#e2c5ff", 15, 70, "costly failures"],
      ["balanced", "#bc8cff", 3, 150, "general work"],
      ["economy", "#8957e5", 1, 230, "triage, summaries"],
    ];
    const AX = 60,
      AY = 150,
      RX = 230,
      EX = 430;
    let step = 0,
      t0 = 0,
      tStep = 0,
      last = 0,
      spawn = 0,
      shown = BASE,
      pk = [],
      hist = [];
    const pick = () => {
      const r = Math.random();
      if (step >= 5) return r < 0.12 ? 0 : r < 0.4 ? 1 : 2;
      if (step >= 4) return r < 0.35 ? 0 : 2;
      return 0;
    };
    const setStep = s => {
      step = s;
      tStep = CracktroDeck.now();
      hist = [];
      render(s);
      bars.forEach((b, i) => {
        b.classList.toggle("on", i <= s);
        b.querySelector("div").style.height = i <= s ? `${Math.max(4, 96 * Math.sqrt(BARS[i].aic / BASE))}px` : "0";
      });
      chips[0].classList.toggle("on", s >= 3);
      chips[1].classList.add("on");
      chips[2].classList.toggle("on", s >= 1);
      guard.classList.toggle("on", s >= 3);
      delta.classList.toggle("on", s >= STEPS.length);
      route.classList.toggle("on", s >= 5);
    };
    const drawRoute = (t, dt) => {
      ctx.setTransform(2, 0, 0, 2, 0, 0);
      ctx.clearRect(0, 0, 630, 284);
      const routed = step >= 5;
      if (t - spawn > 140) {
        spawn = t;
        const m = pick();
        pk.push({ m, p: 0, sp: 0.0009 + Math.random() * 0.0004 });
        hist.push(m);
        if (hist.length > 60) hist.shift();
      }
      ctx.lineWidth = 2;
      MODELS.forEach(([, c, , y], i) => {
        ctx.strokeStyle = c + (routed || (step >= 4 && i !== 1) || i === 0 ? "88" : "22");
        ctx.setLineDash([5, 7]);
        ctx.lineDashOffset = -t / 30;
        ctx.beginPath();
        ctx.moveTo(RX, AY);
        ctx.bezierCurveTo(RX + 90, AY, EX - 90, y, EX, y);
        ctx.stroke();
      });
      ctx.setLineDash([]);
      ctx.strokeStyle = "#ffffff30";
      ctx.beginPath();
      ctx.moveTo(AX + 26, AY);
      ctx.lineTo(RX - 22, AY);
      ctx.stroke();
      ctx.fillStyle = "#8957e5";
      ctx.shadowColor = "#ab7df8";
      ctx.shadowBlur = 20;
      ctx.beginPath();
      ctx.arc(AX, AY, 24, 0, 7);
      ctx.fill();
      ctx.shadowBlur = 0;
      ctx.fillStyle = "#f0f6fc";
      ctx.font = `700 14px ${font("mono")}`;
      ctx.textAlign = "center";
      ctx.fillText("agent", AX, AY + 46);
      ctx.save();
      ctx.translate(RX, AY);
      ctx.rotate(Math.PI / 4 + (routed ? t / 900 : 0));
      ctx.fillStyle = routed ? "#ab7df8" : "#30363d";
      ctx.shadowColor = "#ab7df8";
      ctx.shadowBlur = routed ? 26 + 10 * Math.sin(t / 200) : 0;
      ctx.fillRect(-16, -16, 32, 32);
      ctx.restore();
      ctx.shadowBlur = 0;
      ctx.fillStyle = routed ? "#d2a8ff" : "#656c76";
      ctx.fillText(routed ? "mode: auto" : "fixed model", RX, AY + 46);
      const cnt = [0, 0, 0];
      hist.forEach(m => cnt[m]++);
      MODELS.forEach(([name, c, price, y, bar], i) => {
        const share = hist.length ? cnt[i] / hist.length : 0;
        ctx.fillStyle = c;
        ctx.shadowColor = c;
        ctx.shadowBlur = share > 0.05 ? 18 : 0;
        ctx.beginPath();
        ctx.arc(EX, y, 10, 0, 7);
        ctx.fill();
        ctx.shadowBlur = 0;
        ctx.textAlign = "left";
        ctx.fillStyle = "#f0f6fc";
        ctx.font = `700 15px ${font("mono")}`;
        ctx.fillText(`router/${name}`, EX + 22, y - 6);
        ctx.fillStyle = "#9198a1";
        ctx.font = `500 12px ${font("mono")}`;
        ctx.fillText(bar, EX + 22, y + 12);
        ctx.fillStyle = c;
        ctx.fillText(`${"$".repeat(price > 10 ? 3 : price > 1 ? 2 : 1)} · ${Math.round(share * 100)}% of runs`, EX + 22, y + 28);
      });
      for (const q of pk) {
        const was = q.p;
        q.p += dt * q.sp;
        if (was < 0.4 && q.p >= 0.4) sfx.route(q.m);
        const [, c, , y] = MODELS[q.m];
        let x, yy;
        if (q.p < 0.4) {
          const u = q.p / 0.4;
          x = AX + 26 + (RX - AX - 26) * u;
          yy = AY;
        } else {
          const u = (q.p - 0.4) / 0.6,
            a = 1 - u;
          x = a ** 3 * RX + 3 * a * a * u * (RX + 90) + 3 * a * u * u * (EX - 90) + u ** 3 * EX;
          yy = a ** 3 * AY + 3 * a * a * u * AY + 3 * a * u * u * y + u ** 3 * y;
        }
        ctx.fillStyle = q.p < 0.4 ? "#f0f6fc" : c;
        ctx.shadowColor = ctx.fillStyle;
        ctx.shadowBlur = 12;
        ctx.beginPath();
        ctx.arc(x, yy, q.m === 0 ? 6 : q.m === 1 ? 4.5 : 3.5, 0, 7);
        ctx.fill();
      }
      ctx.shadowBlur = 0;
      pk = pk.filter(q => q.p < 1);
    };
    return {
      group: "cost",
      evidence: {
        kind: "yaml",
        title: "Real cost levers in one frontmatter",
        file: ".github/workflows/example-workflow-analyzer.md",
        first: 6,
        lines: [
          "  schedule: weekly on monday around 09:00",
          "  workflow_dispatch:",
          "permissions:",
          "  contents: read",
          "  issues: read",
          "  pull-requests: read",
          "  actions: read",
          "  copilot-requests: write",
          "max-ai-credits: 250",
          "model: router/economy",
        ],
        mark: [6, 14, 15],
        note: "A weekly schedule, a 250 AI-credit cap per run and model: router/economy are three of the slide's levers in one workflow's frontmatter.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/example-workflow-analyzer.md?plain=1#L6-L15",
      },
      key: "context-economics",
      notes:
        "What: Five illustrative ways to cut the cost of a daily pull request summary, stepped with Space: run weekly; fetch data in a plain gh step; cap spend with AI-credit limits and optional central admission; fan work out to a sub-agent on a smaller model; and choose a model per run with model: router. AIC means AI credits; about 2,800 to 110 AIC a week is illustrative, not usage or billing data.\nWhy: Every run costs credits; frequency, input, limits and model each trade against freshness or quality.\nWhen: Walk through these in order before you tune prompts.",
      enter(dir) {
        t0 = last = spawn = 0;
        pk = [];
        hist = [];
        seen = new Set();
        const entry = dir < 0 ? STEPS.length : 0;
        shown = entry ? STEPS[entry - 1].aic : BASE;
        setStep(entry);
      },
      steps: () => [step, STEPS.length],
      onNext() {
        if (step < STEPS.length) {
          setStep(step + 1);
          return true;
        }
        return false;
      },
      onPrev() {
        if (step > 0) {
          setStep(step - 1);
          return true;
        }
        return false;
      },
      tick(t) {
        if (!t0) t0 = t;
        const dt = last ? Math.min(50, t - last) : 16;
        last = t;
        if (step < STEPS.length && t - t0 > 2600 && CracktroDeck.now() - tStep > 3000) {
          setStep(step + 1);
          sfx.step(1);
        }
        const target = step ? STEPS[step - 1].aic : BASE;
        shown += (target - shown) * Math.min(1, dt / 220);
        num.textContent = window.CracktroMeasurements.format({ value: Math.round(shown) });
        num.style.color = step >= STEPS.length ? "#3fb950" : "";
        drawRoute(t, dt);
      },
      el: h("section", { class: "slide cm" }, h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Guard · measure · optimize"), h("h2", {}, letters("Cost "), letters("management", "l-grad"))), ed, meter, route),
    };
  },
});
