window.CracktroDeck.slide({
  id: "model-checked",
  scope: true,
  build: ({ aw, deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Model-checked: the compiled workflow becomes a TLA+ model; TLC checks every schedule against security invariants, a seeded fault must break exactly one, a witness proves a validated write is still reachable, and both traces replay as a transition diagram
    resetIndex();
    const VW = 1800,
      VH = 700,
      CYC = 17400,
      T = { check: 2800, fault: 6800, wit: 11000, loop: 14400 },
      FOUND = T.fault + 2300,
      WSEEN = T.wit + 2900;
    const K = (...keys) => {
      const active = keys.filter(Boolean);
      return active.length ? { "data-k": active.join(",") } : {};
    };
    // job, invariant and fault names are real (specs/workflow-security/CompiledWorkflow.tla); glosses are simplified
    // lanes are the compiled jobs; the rows replay the checker's representative traces (specs/workflow-security/examples.json)
    const LANES = [
      ["ACTIVATION", "contents: read"],
      ["AGENT", "engine token"],
      ["DETECTION", "no tools"],
      ["SAFE OUTPUTS", "app token"],
    ];
    const LX = [8, 172, 336, 500];
    const TRACE = [
      [0, "Init"],
      [0, "Start"],
      [0, "Activate"],
      [0, "Finish"],
      [1, "Start"],
      [1, "Checkout:main"],
      [1, "Checkout:private_dependency"],
      [1, "CheckoutComplete"],
      [1, "Git:diff:main"],
      [1, "ToolCall:inference"],
      [1, "AgentRequest"],
      [1, "Fail"],
      [2, "Start"],
      [2, "Consume"],
      [2, "Detect"],
      [2, "Finish"],
      [3, "Start"],
      [3, "Validate"],
      [3, "MintAppToken"],
      [3, "PrepareEffect:issue"],
      [3, "Execute"],
    ];
    const DETECT = 14,
      PTS = TRACE.map(([l], i) => ({ x: LX[l] + 12, y: 146 + i * 20 }));
    const stepK = i => [`ok:${T.check + 300 + i * 60}:${T.fault}`, `bad:${T.fault + 300 + i * 90}:${T.wit}`, `wit:${T.wit + 400 + i * 110}:${CYC}`];
    const INV = [
      ["JobIsolation", "the agent holds no write grant"],
      ["DetectionGate", "every write passed threat detection"],
      ["ValidatedEffects", "only safe outputs write, validated"],
      ["ArtifactProvenance", "the request came from this run's agent"],
      ["SecretConfinement", "the agent sees only its engine token"],
      ["TokenLifetime", "the write token is revoked after use"],
      ["NetworkPolicy", "egress stays on the allowlist"],
      ["PrivateSinkPolicy", "private data stays out of public sinks"],
    ];
    // a small, deterministic state graph explored breadth-first
    let seed = 7;
    const rnd = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
    const SIZES = [1, 2, 3, 4, 5, 5, 4, 3, 2],
      NODES = [],
      GEDGES = [];
    SIZES.forEach((n, L) => {
      const prev = NODES.filter(q => q.L === L - 1);
      for (let j = 0; j < n; j++) {
        const q = { L, j, id: NODES.length, x: 1218 + L * 70, y: 212 + (j - (n - 1) / 2) * 40 + (L ? (rnd() - 0.5) * 14 : 0) };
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
    const BAD = pathTo(NODES.find(q => q.L === 6 && q.j === 1).id),
      WIT = pathTo(NODES.find(q => q.L === 8 && q.j === 1).id);
    const linked = (path, a, b) => {
      const i = path.indexOf(a);
      return i >= 0 && path[i + 1] === b;
    };
    const onK = q => [`on:${T.check + q.L * 250 + q.j * 30}:${T.fault}`, q.L <= 6 && `on:${T.fault + 300 + q.L * 230 + q.j * 20}:${T.wit}`, `on:${T.wit + 200 + q.L * 50}:${CYC}`, `ok:${T.check + 2500}:${T.fault}`];
    const witAt = id => T.wit + 900 + WIT.indexOf(id) * 230;
    const mk = c => aw.arrow(`tso${c}`, { B: "#4493f8", O: "#ffa657", P: "#ab7df8" }[c], 6);
    let g = svgElement("defs", {}, ...deckChildren(mk("B"), mk("O"), mk("P")));
    g = [g, svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(VW), height: "60" })];
    [
      [0, 700, "COMPILED WORKFLOW", 0],
      [700, 1180, "TLA+ INVARIANTS", 300],
      [1180, 1800, "TLC MODEL CHECKER", T.check],
    ].forEach(([x0, x1, t, at]) => {
      g = [g, svgElement("text", { class: "fm-lane-t mra-lane", ...K(`on:${at}`), x: String((x0 + x1) / 2), y: "40" }, t)];
      if (x0) g = [g, svgElement("line", { class: "fm-div", x1: String(x0), y1: "0", x2: String(x0), y2: "640" })];
    });
    // one model-checked trace as a transition diagram: a row per state, a lane per job
    LANES.forEach(([n, perm], l) => {
      const x = LX[l];
      g = [g, svgElement("line", { class: "tso-lg", x1: String(x + 12), y1: "128", x2: String(x + 12), y2: "556" })];
      g = [
        g,
        svgElement(
          "g",
          { class: "tso-lh", ...K(`on:${200 + l * 600}`) },
          svgElement("rect", { x: String(x), y: "72", width: "156", height: "50", rx: "10" }),
          svgElement("text", { class: "tso-ln", x: String(x + 12), y: "94" }, n),
          svgElement("text", { class: "tso-lp", x: String(x + 12), y: "114" }, perm)
        ),
      ];
    });
    TRACE.forEach(([l, ev], i) => {
      const p = PTS[i],
        at = `on:${200 + l * 600}`;
      const q = PTS[i - 1];
      if (i) g = [g, svgElement("path", { class: "tso-te", ...K(at, ...stepK(i)), d: "M" + String(q.x) + " " + String(q.y) + String(q.x === p.x ? "" : ` V${q.y + 11} H${p.x}`) + " V" + String(p.y) })];
      if (i === DETECT) {
        g = [g, svgElement("text", { class: "tso-rl", ...K(`${at}:${T.fault + 300}`, `ok:${T.check + 300 + i * 60}:${T.fault}`), x: String(p.x + 14), y: String(p.y + 5) }, "Detect:verdict")];
        g = [g, svgElement("text", { class: "tso-sw tso-rl bad", ...K(`on:${T.fault + 300}:${T.wit}`), x: String(p.x + 14), y: String(p.y + 5) }, "Detect:deny")];
        g = [g, svgElement("text", { class: "tso-sw tso-rl wit", ...K(`on:${T.wit}:${CYC}`), x: String(p.x + 14), y: String(p.y + 5) }, "Detect:pass")];
        g = [g, svgElement("text", { class: "tso-sw tso-mk co", ...K(`on:${T.fault + 300 + i * 90}:${T.wit}`), x: String(LX[3]), y: String(p.y + 5) }, "← fault ignores it")];
      } else g = [g, svgElement("text", { class: "tso-rl", ...K(at, ...stepK(i)), x: String(p.x + 14), y: String(p.y + 5) }, ev)];
    });
    PTS.forEach((p, i) => (g = [g, svgElement("circle", { class: "tso-td", ...K(`on:${200 + TRACE[i][0] * 600}`, ...stepK(i)), cx: String(p.x), cy: String(p.y), r: "6" })]));
    const last = PTS[PTS.length - 1];
    g = [g, svgElement("text", { class: "tso-sw tso-mk co", ...K(`on:${FOUND}:${T.wit}`), x: String(last.x + 84), y: String(last.y + 5) }, "✗ unchecked")];
    g = [g, svgElement("text", { class: "tso-sw tso-mk cp", ...K(`on:${WSEEN}:${CYC}`), x: String(last.x + 84), y: String(last.y + 5) }, "◆ validated")];
    g = [g, svgElement("circle", { class: "tso-dot", id: "tsoDot", r: "8" })];
    g = [
      g,
      svgElement(
        "g",
        { class: "tso-k", ...K(`bad:${T.fault + 300}:${T.wit}`, `wit:${T.wit}:${CYC}`) },
        svgElement("rect", { x: "40", y: "572", width: "640", height: "54", rx: "12" }),
        svgElement("text", { x: "62", y: "607" }, svgElement("tspan", { class: "n" }, "Fault"), " =")
      ),
    ];
    g = [g, svgElement("text", { class: "tso-sw tso-kv cb", ...K(`on:0:${T.fault + 300}`, `on:${T.wit}:${CYC}`), x: "176", y: "607" }, '"none"')];
    g = [g, svgElement("text", { class: "tso-sw tso-kv co", ...K(`on:${T.fault + 300}:${T.wit}`), x: "176", y: "607" }, '"skip-detection"')];
    [
      ["secure profile", "", `on:0:${T.fault + 300}`],
      ["negative control", "co", `on:${T.fault + 300}:${T.wit}`],
      ["witness run", "cp", `on:${T.wit}:${CYC}`],
    ].forEach(([txt, cls, k]) => (g = [g, svgElement("text", { class: "tso-sw tso-fl " + String(cls), ...K(k), x: "664", y: "605" }, txt)]));
    // invariants of the model
    g = [g, [svgElement("rect", { class: "tso-card", x: "720", y: "80", width: "440", height: "560", rx: "16" }), svgElement("text", { class: "fv-t", x: "742", y: "116" }, "COMPILEDWORKFLOW.TLA")]];
    INV.forEach(([n, d], i) => {
      const y = 158 + i * 60,
        ok = [`ok:${T.check + 500 + i * 240}:${T.fault}`, `ok:${T.wit + 400}:${CYC}`],
        bad = i === 1 ? [`bad:${FOUND}:${T.wit}`] : [];
      g = [
        g,
        svgElement(
          "g",
          { class: "tso-inv", ...K(`on:${300 + i * 110}`, ...ok, ...bad) },
          svgElement("rect", { x: "730", y: String(y - 30), width: "420", height: "56", rx: "10" }),
          svgElement("text", { class: "tso-in", x: "748", y: String(y - 3) }, n),
          svgElement("text", { class: "tso-ig", x: "748", y: String(y + 19) }, d)
        ),
      ];
      g = [g, svgElement("text", { class: "tso-sw tso-gl cb", ...K(...ok.map(s => s.replace("ok", "on"))), x: "1138", y: String(y + 6) }, "✓")];
      if (bad.length) g = [g, svgElement("text", { class: "tso-sw tso-gl co", ...K(`on:${FOUND}:${T.wit}`), x: "1138", y: String(y + 6) }, "✗")];
    });
    // TLC: breadth-first exploration, a counterexample and a witness
    for (const [a, b] of GEDGES) {
      const q = NODES[b];
      g = [
        g,
        svgElement("line", { class: "tso-e", ...K(...onK(q), linked(BAD, a, b) && `bad:${FOUND}:${T.wit}`, linked(WIT, a, b) && `wit:${witAt(b)}:${CYC}`), x1: String(NODES[a].x), y1: String(NODES[a].y), x2: String(q.x), y2: String(q.y) }),
      ];
    }
    for (const q of NODES) g = [g, svgElement("circle", { class: "tso-n", ...K(...onK(q), BAD.includes(q.id) && `bad:${FOUND}:${T.wit}`, WIT.includes(q.id) && `wit:${witAt(q.id)}:${CYC}`), cx: String(q.x), cy: String(q.y), r: "9" })];
    const bn = NODES[BAD[BAD.length - 1]],
      wn = NODES[WIT[WIT.length - 1]];
    g = [g, svgElement("text", { class: "tso-sw tso-gl co", ...K(`on:${FOUND}:${T.wit}`), x: String(bn.x + 30), y: String(bn.y + 8) }, "✗")];
    g = [g, svgElement("text", { class: "tso-sw tso-gl cp", ...K(`on:${WSEEN}:${CYC}`), x: String(wn.x + 2), y: String(wn.y - 16) }, "◆")];
    [
      ["exploring every schedule…", "", T.check, T.check + 2500],
      ["✓ state space exhausted · exit 0", "cb", T.check + 2500, T.fault],
      ["seeded fault · re-checking…", "", T.fault + 300, FOUND],
      ["✗ counterexample · exit 12, as expected", "co", FOUND, T.wit],
      ["is a validated write reachable?", "", T.wit + 200, WSEEN],
      ["◆ witness reached · NoSuccessfulWrite fails", "cp", WSEEN, CYC],
    ].forEach(([txt, cls, a, b]) => (g = [g, svgElement("text", { class: "tso-sw tso-cnt " + String(cls), ...K(`on:${a}:${b}`), x: "1495", y: "98" }, txt)]));
    g = [g, svgElement("text", { class: "tso-sw tso-tr co", ...K(`on:${FOUND}:${T.wit}`), x: "1495", y: "332" }, "← counterexample trace · 21 states · Detect:deny")];
    g = [g, svgElement("text", { class: "tso-sw tso-tr cp", ...K(`on:${WSEEN}:${CYC}`), x: "1495", y: "332" }, "← witness trace · 21 states · Detect:pass")];
    [
      ["b", 356, "cb", "SECURE PROFILE · exit 0", "✓ every invariant, every schedule", T.check + 2700],
      ["o", 448, "co", "NEGATIVE CONTROL · skip-detection", "✗ DetectionGate breaks, as it must", T.fault + 2800],
      ["p", 540, "cp", "WITNESS · NoSuccessfulWrite", "◆ a validated write is still reachable", T.wit + 3200],
    ].forEach(([k, y, c, head, txt, at]) => {
      g = [
        g,
        svgElement(
          "g",
          { class: "tso-res " + String(k), ...K(`on:${at}:${CYC}`) },
          svgElement("rect", { x: "1200", y: String(y), width: "588", height: "84", rx: "14" }),
          svgElement("text", { class: "tso-rh " + String(c), x: "1222", y: String(y + 32) }, head),
          svgElement("text", { class: "tso-rt", x: "1222", y: String(y + 66) }, txt)
        ),
      ];
    });
    g = [
      g,
      [
        svgElement("path", { class: "fm-wire p", ...K(`hot:${T.loop}:${CYC}`), d: "M1494 624 V660 H360 V632", "marker-end": "url(#tsoP)" }),
        svgElement("text", { class: "mra-l", x: "927", y: "692", "text-anchor": "middle" }, "daily agent: rotate one trust boundary · refine the model · seed a new fault · file credible gaps"),
      ],
    ];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg tso-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const items = [...svg.querySelectorAll("[data-k]")].map(el => ({
      el,
      ks: el.dataset.k.split(",").map(s => {
        const [c, a, b] = s.split(":");
        return [c, +a, b === undefined ? Infinity : +b];
      }),
      st: {},
    }));
    const apply = u => {
      for (const it of items) {
        const want = {};
        for (const [c, a, b] of it.ks) want[c] = want[c] || (u >= a && u < b);
        for (const c in want) if (it.st[c] !== want[c]) it.el.classList.toggle(c, (it.st[c] = want[c]));
      }
    };
    const dot = svg.querySelector("#tsoDot");
    // move the trace head between consecutive states
    const head = (u, start, step, wit) => {
      const f = (u - start) / step;
      if (f < 0 || f > PTS.length - 1) return false;
      const i = Math.floor(f),
        r = f - i,
        a = PTS[i],
        b = PTS[Math.min(PTS.length - 1, i + 1)];
      dot.setAttribute("cx", a.x + (b.x - a.x) * r);
      dot.setAttribute("cy", a.y + (b.y - a.y) * r);
      dot.classList.toggle("wit", wit);
      return true;
    };
    const EV = [
      [200, () => sfx.pop(0)],
      [800, () => sfx.pop(1)],
      [1400, () => sfx.pop(2)],
      [2000, () => sfx.pop(3)],
      [2500, () => sfx.notify(false)],
      [T.check, () => sfx.route(2)],
      [T.check + 2500, () => sfx.compile()],
      [T.fault + 300, () => sfx.key(0.7)],
      [T.fault + 300 + DETECT * 90, () => sfx.block()],
      [FOUND, () => sfx.bug()],
      [WSEEN, () => sfx.pop(5)],
      [T.loop, () => sfx.review()],
    ];
    let t0 = 0,
      cyc = -1,
      fired = new Set();
    return {
      group: "security",
      evidence: {
        kind: "yaml",
        title: "A real daily model check",
        file: ".github/workflows/daily-workflow-security-model.md",
        first: 6,
        lines: ["description: Model-check and refine the compiled-workflow TLA+ security architecture, preserving concrete counterexamples.", "on:", "  schedule: daily", "  workflow_dispatch:"],
        mark: [6, 8],
        note: "This workflow model-checks the compiled-workflow TLA+ security architecture every day and keeps concrete counterexamples.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-workflow-security-model.md?plain=1#L6-L9",
      },
      notes:
        "What: A bounded TLA+ model (a formal specification language) of the activation, agent, threat-detection and safe-output jobs. The TLC model checker explores every modeled interleaving within the configured bounds, including failures and hostile inputs, against invariants such as DetectionGate. A counterexample and a witness differ in one event, Detect:deny versus Detect:pass. Names are real; layout and timing are illustrative.\nWhy: Seeded faults must fail, so a model that checks nothing cannot pass.\nWhen: Cite it for job-ordering assurance. A bounded model is evidence, not a proof; a synthetic counterexample is not a product vulnerability.",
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
        }
        apply(u);
        EV.forEach(([at, fn], i) => {
          if (u >= at && !fired.has(i)) {
            fired.add(i);
            fn();
          }
        });
        dot.style.opacity = head(u, T.fault + 300, 90, false) || head(u, T.wit + 400, 110, true) ? 1 : 0;
      },
      el: h(
        "section",
        { class: "slide tso" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "TLA+ and TLC check every schedule of the compiled workflow"), h("h2", {}, letters("Model-"), letters("checked", "l-grad"))),
        svg
      ),
    };
  },
});
