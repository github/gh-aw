window.CracktroDeck.slide({
  id: "token-efficiency-is-security",
  scope: true,
  build: ({ aw, deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Token efficiency is security: an illustrative U-shaped curve of token waste against agent privileges; the audit → optimize loop hops a workflow from too permissive past too restrictive to least privilege, then two measured results from one gh-aw workflow change appear and the slide closes on "Optimize cost. Shrink the attack surface."
    resetIndex();
    const VW = 1700,
      VH = 660;
    // illustrative waste curve: privilege p in [0,1], least privilege at PMIN; steeper on the restrictive side
    const PMIN = 0.45,
      X0 = 100,
      XW = 880,
      Y0 = 520,
      YH = 400;
    const waste = p => 0.06 + 0.64 * (p < PMIN ? ((PMIN - p) / PMIN) ** 2 : ((p - PMIN) / (1 - PMIN)) ** 2);
    const px = p => X0 + p * XW,
      py = p => Y0 - waste(p) * YH;
    let curve = "";
    for (let i = 0; i <= 80; i++) curve += `${i ? "L" : "M"}${px(i / 80).toFixed(1)} ${py(i / 80).toFixed(1)}`;
    // the loop's stops on the curve and what each audit finds and optimization changes (illustrative)
    const P = [0.94, 0.72, 0.28, 0.52, PMIN];
    const FIX = [
      ["audit: unused tools · excess context", "optimize: narrow the toolsets"],
      ["audit: idle domain · oversized model", "optimize: drop domain · right-size model"],
      ["audit: blocked call · retries · workaround", "optimize: allow the one domain it needs"],
      ["audit: payloads filtered in context", "optimize: filter in a deterministic step"],
    ];
    const RC = [546, 168],
      RR = 62,
      RLEN = 2 * Math.PI * RR;
    const NODES = [
      ["run", -90, 0, -26, "middle"],
      ["audit", 20, 18, 30, "start"],
      ["optimize", 160, -18, 30, "end"],
    ];
    const DRAW = 900,
      L0 = 1700,
      ITER = 1750,
      LEND = L0 + FIX.length * ITER,
      EX1 = LEND + 700,
      EX2 = EX1 + 1800,
      MSG = EX2 + 1900,
      CYC = MSG + 5200;
    let g = [
      svgElement("rect", { class: "sfl-card", x: "0", y: "0", width: "1020", height: "600", rx: "14" }),
      svgElement("text", { class: "tes-ill", x: "24", y: "36" }, "ILLUSTRATIVE CURVE · NOT MEASURED"),
      svgElement("text", { class: "sfl-title", x: "996", y: "36", "text-anchor": "end" }, "AUDIT → OPTIMIZE · LOOP"),
    ];
    g = [
      g,
      [
        svgElement("rect", { class: "tes-zone", id: "tesZl", x: String(X0), y: "64", width: String(px(0.27) - X0), height: String(Y0 - 64), rx: "8" }),
        svgElement("rect", { class: "tes-zone", id: "tesZr", x: String(px(0.7)), y: "64", width: String(px(1) - px(0.7)), height: String(Y0 - 64), rx: "8" }),
        svgElement("rect", { class: "tes-zone ok", id: "tesZm", x: String(px(0.39)), y: "340", width: String(px(0.51) - px(0.39)), height: String(Y0 - 340), rx: "8" }),
      ],
    ];
    g = [
      g,
      [
        svgElement("line", { class: "tes-ax", x1: String(X0 - 20), y1: "64", x2: String(X0 - 20), y2: String(Y0 + 10) }),
        svgElement("line", { class: "tes-ax", x1: String(X0 - 20), y1: String(Y0 + 10), x2: String(px(1) + 10), y2: String(Y0 + 10) }),
      ],
    ];
    g = [
      g,
      [
        svgElement("text", { class: "tes-axl", transform: "translate(" + String(X0 - 34) + "," + String(Y0 - 10) + ") rotate(-90)" }, "TOKEN WASTE →"),
        svgElement("text", { class: "tes-axl", x: String(X0), y: String(Y0 + 40) }, "fewer"),
        svgElement("text", { class: "tes-axl", x: String(px(1)), y: String(Y0 + 40), "text-anchor": "end" }, "more"),
        svgElement("text", { class: "tes-axl", x: String(px(0.5)), y: String(Y0 + 40), "text-anchor": "middle" }, "AGENT PRIVILEGES →"),
      ],
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "tes-zt", id: "tesTl" },
        ...deckChildren(
          svgElement("text", { class: "tes-zh", x: String(X0 + 16), y: "98" }, "TOO RESTRICTIVE"),
          ["✕ blocked calls", "↻ retries", "… workarounds"].map((t, i) => svgElement("text", { class: "tes-zi", x: String(X0 + 16), y: String(130 + i * 28) }, t))
        )
      ),
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "tes-zt", id: "tesTr" },
        ...deckChildren(
          svgElement("text", { class: "tes-zh", x: String(px(1) - 16), y: "98", "text-anchor": "end" }, "TOO PERMISSIVE"),
          ["+ unused tools", "+ excessive context", "+ unnecessary authority"].map((t, i) => svgElement("text", { class: "tes-zi", x: String(px(1) - 16), y: String(130 + i * 28), "text-anchor": "end" }, t))
        )
      ),
    ];
    g = [g, svgElement("g", { class: "tes-zt", id: "tesTm" }, svgElement("text", { class: "tes-zh ok", x: String(px(PMIN)), y: String(Y0 + 70), "text-anchor": "middle" }, "▲ RIGHT-SIZED · LEAST PRIVILEGE · MINIMUM WASTE"))];
    g = [g, svgElement("path", { class: "tes-curve", id: "tesCurve", d: String(curve) })];
    g = [g, P.map((p, i) => svgElement("circle", { class: "tes-ghost", id: "tesG" + String(i), cx: String(px(p).toFixed(1)), cy: String(py(p).toFixed(1)), r: "9", opacity: "0" }))];
    // the feedback loop, drawn in the bowl of the U
    g = [
      g,
      [
        svgElement("circle", { class: "tes-ring", cx: String(RC[0]), cy: String(RC[1]), r: String(RR) }),
        svgElement("circle", { class: "tes-arc", id: "tesArc", cx: String(RC[0]), cy: String(RC[1]), r: String(RR), transform: "rotate(-90 " + String(RC[0]) + " " + String(RC[1]) + ")", "stroke-dasharray": "0 " + String(RLEN) }),
      ],
    ];
    NODES.forEach(([t, a, dx, dy, an], i) => {
      const x = RC[0] + RR * Math.cos((a * Math.PI) / 180),
        y = RC[1] + RR * Math.sin((a * Math.PI) / 180);
      g = [
        g,
        svgElement(
          "g",
          { class: "tes-node", id: "tesN" + String(i) },
          svgElement("circle", { cx: String(x.toFixed(1)), cy: String(y.toFixed(1)), r: "11" }),
          svgElement("text", { x: String((x + dx).toFixed(1)), y: String((y + dy).toFixed(1)), "text-anchor": String(an) }, t)
        ),
      ];
    });
    g = [g, [svgElement("text", { class: "tes-it", id: "tesIt", x: String(RC[0]), y: String(RC[1] + 2) }), svgElement("text", { class: "tes-its", x: String(RC[0]), y: String(RC[1] + 26) }, "ITERATION")]];
    g = [g, svgElement("rect", { class: "sfl-card tes-fb", id: "tesFb", x: String(RC[0] - 300), y: String(RC[1] + 92), width: "600", height: "72", rx: "10", opacity: "0" })];
    g = [g, [svgElement("text", { class: "tes-f a", id: "tesF0", x: String(RC[0]), y: String(RC[1] + 120) }), svgElement("text", { class: "tes-f", id: "tesF1", x: String(RC[0]), y: String(RC[1] + 148) })]];
    g = [g, svgElement("circle", { class: "tes-dot", id: "tesDot", r: "15", opacity: "0" })];
    // measured results: one change to gh-aw's Auto-Triage Issues (gh aw logs usage; compiled lock files), snapshot 2 Dec 2026
    const ex = (id, y, tag, big, unit, d, s, extra = "") =>
      svgElement(
        "g",
        { class: "tes-ex", id: String(id) },
        ...deckChildren(
          svgElement("rect", { class: "sfl-card", x: "1060", y: String(y), width: "640", height: "278", rx: "14" }),
          svgElement("text", { class: "tes-tag", x: "1084", y: String(y + 36) }, tag),
          svgElement("text", { class: "tes-big", id: String(id) + "N", x: "1082", y: String(y + 124) }, big),
          svgElement("text", { class: "tes-unit", id: String(id) + "U", x: "1084", y: String(y + 124) }, unit),
          svgElement("text", { class: "tes-d", x: "1084", y: String(y + 166) }, d),
          s.map((t, i) => svgElement("text", { class: "tes-s", x: "1084", y: String(y + 200 + i * 26) }, t)),
          " ",
          extra
        )
      );
    g = [g, ex("tesE1", 0, "MEASURED · AUTO-TRIAGE ISSUES · gh aw logs", "1,894 → 219", "", "AI Credits per week", ["7 days before vs 10–16 Nov 2026 · 44 vs 48 runs", "pinned model → cost-optimized model routing"])];
    const cut = (x, y, w, t) => svgElement("g", { class: "tes-cut" }, svgElement("rect", { x: String(x), y: String(y - 22), width: String(w), height: "32", rx: "6" }), svgElement("text", { x: String(x + 12), y: String(y) }, t));
    g = [
      g,
      ex(
        "tesE2",
        300,
        "VERIFIED · SAME CHANGE · COMPILED LOCK FILE",
        "16 → 0",
        "",
        "OpenAI secret references",
        [],
        [[cut(1084, 300 + 214, 186, "✕ OPENAI_API_KEY"), cut(1282, 300 + 214, 178, "✕ CODEX_API_KEY")], cut(1084, 300 + 254, 300, "✕ api.openai.com egress")]
      ),
    ];
    g = [g, svgElement("text", { class: "tes-src", x: "1060", y: String(VH - 22) }, "Source: gh-aw’s own runs and lock files · snapshot 2 Dec 2026")];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "tes-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id);
    const path = $("tesCurve"),
      dot = $("tesDot"),
      arc = $("tesArc");
    let plen = 0;
    const msg = h("div", { class: "tes-msg" }, "Optimize cost. ", h("b", {}, "Shrink the attack surface."));
    const ease = aw.ease;
    const clamp = u => Math.max(0, Math.min(1, u));
    const fmt = n => window.CracktroMeasurements.format({ value: Math.round(n) });
    const set = (el, k, v) => el.getAttribute(k) !== String(v) && el.setAttribute(k, v);
    const text = (el, v) => el.textContent !== v && (el.textContent = v);
    let t0 = null,
      last = 0,
      cyc = 0,
      start = 0,
      seen = new Set();
    // one-shot sounds per cycle, keyed by event name
    const once = (k, fn) => {
      if (seen.has(k)) return;
      seen.add(k);
      fn();
    };
    const paint = e => {
      if (!plen) {
        plen = path.getTotalLength();
        path.style.strokeDasharray = `${plen} ${plen}`;
      }
      path.style.strokeDashoffset = plen * (1 - ease(clamp(e / DRAW)));
      $("tesZl").classList.toggle("on", e > DRAW - 200);
      $("tesTl").classList.toggle("on", e > DRAW - 200);
      $("tesZr").classList.toggle("on", e > DRAW + 200);
      $("tesTr").classList.toggle("on", e > DRAW + 200);
      const ok = e >= LEND;
      $("tesZm").classList.toggle("on", ok);
      $("tesTm").classList.toggle("on", ok);
      // loop: i = iteration, u = progress within it; the ring sweeps run → audit → optimize, then the dot hops
      let p = P[0],
        lift = 0,
        i = -1,
        u = 0;
      if (e >= L0 && !ok) {
        i = Math.floor((e - L0) / ITER);
        u = (e - L0 - i * ITER) / ITER;
        const hop = ease(clamp((u - 0.55) / 0.4));
        p = P[i] + (P[i + 1] - P[i]) * hop;
        lift = Math.sin(Math.PI * hop) * 70;
        once("i" + i, () => sfx.pop(i * 2));
      } else if (ok) p = PMIN;
      set(dot, "opacity", e > DRAW ? 1 : 0);
      set(dot, "cx", px(p).toFixed(1));
      set(dot, "cy", (py(p) - lift).toFixed(1));
      dot.classList.toggle("ok", ok);
      P.forEach((_, k) => set($("tesG" + k), "opacity", e > DRAW && (k < i || (k === i && u > 0.55) || (ok && k < P.length - 1)) ? 0.8 : 0));
      const sweep = i >= 0 ? clamp(u / 0.5) : ok ? 1 : 0;
      set(arc, "stroke-dasharray", `${(RLEN * sweep).toFixed(1)} ${RLEN}`);
      NODES.forEach((_, k) => $("tesN" + k).classList.toggle("on", ok || (i >= 0 && sweep >= k / 3)));
      text($("tesIt"), i >= 0 ? `${i + 1}/${FIX.length}` : ok ? "✓" : "");
      const f0 = $("tesF0"),
        f1 = $("tesF1");
      set($("tesFb"), "opacity", (i >= 0 && sweep >= 1 / 3) || ok ? 1 : 0);
      if (i >= 0) {
        text(f0, sweep >= 1 / 3 ? FIX[i][0] : "");
        text(f1, sweep >= 2 / 3 ? FIX[i][1] : "");
        set(f0, "class", "tes-f a");
      } else if (ok) {
        text(f0, "✓ least privilege reached");
        text(f1, "fewer tokens · tools · secrets");
        set(f0, "class", "tes-f ok");
        once("ok", () => sfx.pop(9));
      } else {
        text(f0, "");
        text(f1, "");
      }
      // reported results count in
      const k1 = clamp((e - EX1) / 900),
        k2 = clamp((e - EX2) / 1100);
      $("tesE1").classList.toggle("on", e >= EX1);
      $("tesE2").classList.toggle("on", e >= EX2);
      text($("tesE1N"), `1,894 → ${fmt(1894 - 1675 * ease(k1))}`);
      text($("tesE2N"), `16 → ${Math.round(16 * (1 - ease(k2)))}`);
      if (e >= EX1) once("e1", () => sfx.pop(10));
      if (e >= EX2) once("e2", () => sfx.pop(12));
      msg.classList.toggle("on", e >= MSG);
      if (e >= MSG) once("msg", () => sfx.pop(14));
    };
    return {
      group: "cost",
      evidence: {
        kind: "yaml",
        title: "Real routing on the GitHub provider",
        file: ".github/workflows/auto-triage-issues.md",
        first: 19,
        lines: ["model: router/economy", "model-routing:", "  learning: observe", "engine:", "  id: codex", "  model-provider: github"],
        mark: [19, 24],
        note: "Auto-Triage Issues keeps the Codex engine but routes it through GitHub's model provider with model: router/economy, so its lock file needs no OpenAI secret.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/auto-triage-issues.md?plain=1#L19-L24",
      },
      id: "token-efficiency-is-security",
      notes:
        "What: The U-shaped curve, its zones and the loop's findings are illustrative, not measured: token waste is high when a workflow's privileges are too restrictive (blocked calls, retries, workarounds) and when they are too permissive (unused tools, excessive context, unnecessary authority), and lowest at least privilege. Each audit-and-optimize iteration moves the workflow toward that minimum. The two blue cards are measured, not illustrative, from one change to gh-aw's own Auto-Triage Issues workflow (snapshot 2 Dec 2026): on 2 Nov 2026 it replaced a pinned OpenAI model with cost-optimized model routing. `gh aw logs` usage shows 1,894 AI Credits in the 7 days before the switch (44 runs) and 219 in 10 to 16 Nov (48 runs, of which 5 failed runs had no usage artifact), about 88% lower; the first week after the switch (621) mixed gpt-5.6-sol and gpt-5.6-luna runs before routing settled on gpt-6.1-terra on 8 Nov. The compiled lock file went from 16 OpenAI secret references (8 OPENAI_API_KEY, 8 CODEX_API_KEY) to none, and api.openai.com left its network allowlist. The idea follows GitHub Next's \"Token efficiency is security\" (November 2026); its published figures (about 96% on idle days; an estimated 5,200 to 150 AI Credits per week) are not shown: the July runs behind the first are past artifact retention, and this workflow's logged usage gives the figures above instead.\nWhy: Excess and missing privileges both show up in the logs as token waste, so optimizing for cost also moves a workflow toward least privilege.\nWhen: Run the audit-and-optimize loop on your most expensive workflows and review every removed tool, domain and secret as an attack-surface win.",
      enter(dir) {
        t0 = null;
        start = dir < 0 ? MSG + 700 : 0;
        cyc = 0;
        seen = new Set();
      },
      tick(t) {
        last = t;
        if (t0 === null) t0 = t - start;
        const c = Math.floor((t - t0) / CYC);
        if (c !== cyc) {
          cyc = c;
          seen = new Set();
        }
        paint((t - t0) % CYC);
      },
      steps: () => [(t0 === null ? start : (last - t0) % CYC) >= MSG ? 1 : 0, 1],
      onNext() {
        if (t0 === null || (last - t0) % CYC >= MSG) return false;
        t0 = last - cyc * CYC - MSG - 700;
        seen = new Set(["i0", "i1", "i2", "i3", "ok", "e1", "e2"]);
        return true;
      },
      onPrev() {
        if (t0 === null ? start < MSG : (last - t0) % CYC < MSG) return false;
        if (t0 === null) start = 0;
        else t0 = last - cyc * CYC;
        seen.clear();
        return true;
      },
      el: h(
        "section",
        { class: "slide tes" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Measured on gh-aw · audit and optimize toward least privilege"), h("h2", {}, letters("Token efficiency "), letters("is security", "l-grad"))),
        svg,
        msg
      ),
    };
  },
});
