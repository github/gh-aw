window.CracktroDeck.slide({
  id: "agent-is-a-loop",
  scope: true,
  build: ({ deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // An Agent Is a Loop: a stepped, simulated run of the foundational engine loop (one bash tool) with prompt caching and an illustrative cost ledger
    resetIndex();
    const VW = 1700,
      VH = 740;
    // Illustrative prices per 1M tokens; real prices vary by provider and model.
    const RATE = { c: 0.3, u: 3, o: 15 };
    let hit = true,
      verbose = true,
      step = 0;
    const LAST = 10;
    const tokOf = i => [1800, 40, 60, verbose ? 6000 : 600, 50, 300, 220][i];
    const ROWS = [
      ["system", () => "system prompt + tool definition: bash(command)"],
      ["user", () => "Why does CI fail?"],
      ["assistant", () => (verbose ? "calls bash: go test ./..." : "calls bash: go test ./... | grep -A3 FAIL")],
      ["tool", () => (verbose ? "bash result: the full test log (verbose)" : "bash result: only the FAIL lines (filtered)")],
      ["assistant", () => "calls bash: go test -run TestParse ./parser"],
      ["tool", () => "bash result: parse_test.go:42: want 3, got 2"],
      ["assistant", () => "final answer: the parser drops the last field"],
    ];
    // per step: visible rows, current request (0 = none yet), whether its reply has arrived, highlighted loop lines, dot paths
    const VIS = [2, 2, 3, 3, 4, 4, 5, 6, 6, 7, 7];
    const REQ = [0, 1, 1, 1, 1, 2, 2, 2, 3, 3, 3];
    const GOT = [0, 0, 1, 1, 1, 0, 1, 1, 0, 1, 1];
    const HOT = [[0], [2], [3], [5], [6], [2], [3], [5, 6], [2], [3, 4], []];
    const FLY = [["toC"], ["send"], ["back"], ["toE"], ["toC"], ["send"], ["back"], ["toE", "toC"], ["send"], ["back"], []];
    const IN_END = [0, 2, 4, 6],
      OUT_ROW = [0, 2, 4, 6];
    const sum = n => Array.from({ length: n }, (_, i) => tokOf(i)).reduce((a, b) => a + b, 0);
    const bill = (r, got) => {
      const c = hit && r > 1 ? sum(IN_END[r - 1]) : 0,
        u = sum(IN_END[r]) - c,
        o = got ? tokOf(OUT_ROW[r]) : 0;
      return { c, u, o, cost: (c * RATE.c + u * RATE.u + o * RATE.o) / 1e6, cold: ((c + u) * RATE.u + o * RATE.o) / 1e6 };
    };
    const n = v => window.CracktroMeasurements.format({ value: v });
    const usd = v => "$" + v.toFixed(4);

    const CODE = ["msgs = [system, user]", "loop:", "  reply = llm(msgs, tools=[bash])", "  msgs.append(reply)", "  if no tool call: break", "  out = bash(reply.command)", "  msgs.append(tool_result(out))"];
    let g = svgElement(
      "defs",
      {},
      svgElement(
        "pattern",
        { id: "agl-hatch", patternUnits: "userSpaceOnUse", width: "10", height: "10", patternTransform: "rotate(45)" },
        svgElement("rect", { width: "10", height: "10", fill: "#4493f833" }),
        svgElement("line", { x1: "0", y1: "0", x2: "0", y2: "10", stroke: "#79c0ff", "stroke-width": "4" })
      )
    );
    // three regions: local engine, conversation, cloud LLM
    g = [g, [svgElement("rect", { class: "agl-zone", x: "0", y: "0", width: "400", height: "560", rx: "18" }), svgElement("text", { class: "agl-zt", x: "22", y: "34" }, "AGENT ENGINE · LOCAL")]];
    g = [g, [svgElement("rect", { class: "agl-zone", x: "460", y: "0", width: "580", height: "560", rx: "18" }), svgElement("text", { class: "agl-zt", x: "482", y: "34" }, "CONVERSATION · RESENT EVERY REQUEST")]];
    g = [g, [svgElement("rect", { class: "agl-zone agl-llm", x: "1110", y: "0", width: "590", height: "180", rx: "18" }), svgElement("text", { class: "agl-zt", x: "1132", y: "34" }, "LLM · CLOUD")]];
    g = [g, svgElement("path", { class: "agl-cloud", d: "M1172 128h-14a22 22 0 0 1 0-44 30 30 0 0 1 56-10 24 24 0 0 1 34 22 16 16 0 0 1-2 32z" })];
    g = [g, [svgElement("text", { class: "agl-st", x: "1280", y: "92" }, "idle"), svgElement("text", { class: "agl-sub", x: "1280", y: "128" }, "stateless: it sees only what each request sends")]];
    CODE.forEach(
      (l, i) =>
        (g = [g, svgElement("g", { class: "agl-cl" }, svgElement("rect", { x: "12", y: String(54 + i * 36), width: "376", height: "32", rx: "6" }), svgElement("text", { x: "24", y: String(76 + i * 36), "xml:space": "preserve" }, l))])
    );
    g = [g, [svgElement("rect", { class: "agl-tool", x: "22", y: "318", width: "356", height: "40", rx: "20" }), svgElement("text", { class: "agl-tt", x: "200", y: "345" }, "only tool: bash(command)")]];
    g = [g, svgElement("rect", { class: "agl-term", x: "22", y: "374", width: "356", height: "170", rx: "10" })];
    for (let i = 0; i < 5; i++) g = [g, svgElement("text", { class: "agl-tl", x: "36", y: String(404 + i * 30) })];
    ROWS.forEach((_, i) => {
      const y = 50 + i * 72;
      g = [
        g,
        svgElement(
          "g",
          { class: "agl-row", transform: "translate(480," + String(y) + ")" },
          svgElement("rect", { class: "bg", width: "540", height: "64", rx: "10" }),
          svgElement("rect", { class: "sw", width: "12", height: "64", rx: "4" }),
          svgElement("text", { class: "ro", x: "28", y: "26" }),
          svgElement("text", { class: "tx", x: "28", y: "52" }),
          svgElement("text", { class: "tk", x: "526", y: "26" })
        ),
      ];
    });
    // request strip: this request's input split into cached and uncached, then generated output
    g = [g, [startGroup(svgElement("g", { class: "agl-strip" })), svgElement("text", { class: "agl-zt", x: "0", y: "602" }, "THIS REQUEST"), svgElement("text", { class: "agl-rq", x: "1040", y: "602" })]];
    g = [
      g,
      [
        svgElement("rect", { class: "agl-track", x: "0", y: "620", width: "1040", height: "44", rx: "8" }),
        svgElement("rect", { class: "sg c", y: "620", height: "44" }),
        svgElement("rect", { class: "sg u", y: "620", height: "44" }),
        svgElement("rect", { class: "sg o", y: "620", height: "44" }),
      ],
    ];
    g = [
      g,
      [
        svgElement(
          "text",
          { class: "agl-lg", x: "0", y: "700" },
          svgElement("tspan", { class: "c" }, "▧ cached input"),
          svgElement("tspan", { class: "u", dx: "28" }, "■ uncached input"),
          svgElement("tspan", { class: "o", dx: "28" }, "▭ output"),
          svgElement("tspan", { class: "m", dx: "28" }, "bar width = tokens")
        ),
        endGroup,
      ],
    ];
    const WIRES = {
      send: "M1040 240 C1076 240 1074 92 1110 92",
      back: "M1110 140 C1080 140 1070 330 1040 330",
      toE: "M460 300 C432 300 424 338 400 338",
      toC: "M400 120 C430 120 436 150 460 150",
    };
    Object.entries(WIRES).forEach(([k, d]) => (g = [g, svgElement("path", { class: "agl-w agl-w-" + String(k), d: String(d) })]));
    g = [g, svgElement("circle", { class: "agl-dot", r: "9", cx: "0", cy: "0" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "agl-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.setAttribute("role", "img");
    svg.setAttribute("aria-label", "Simulated agent loop: a local engine, a conversation that grows each turn, and a cloud LLM, with the current request split into cached input, uncached input and output tokens.");
    svg.replaceChildren(...deckChildren(g));
    const $ = s => svg.querySelector(s),
      $$ = s => [...svg.querySelectorAll(s)];
    const rows = $$(".agl-row"),
      codeLines = $$(".agl-cl"),
      termLines = $$(".agl-tl"),
      segs = { c: $(".sg.c"), u: $(".sg.u"), o: $(".sg.o") },
      wires = Object.fromEntries(Object.keys(WIRES).map(k => [k, $(`.agl-w-${k}`)])),
      dot = $(".agl-dot"),
      status = $(".agl-st"),
      rqLabel = $(".agl-rq"),
      llm = $(".agl-llm"),
      strip = $(".agl-strip");

    const cell = cls => h("td", { class: cls });
    const led = {};
    const lrow = (k, label, rate) => {
      led[k] = { t: cell("n"), c: cell("n") };
      return h("tr", { class: "k-" + k }, h("th", { scope: "row" }, h("i", { class: "sw", "aria-hidden": "true" }), label), h("td", { class: "n r" }, rate), led[k].t, led[k].c);
    };
    const reqCost = cell("n"),
      coldCost = cell("n"),
      totCost = cell("n"),
      reqName = h("th", { scope: "row", colspan: "3" });
    const lesson = h("p", { class: "agl-ls", "aria-live": "polite" });
    const hitBtn = h("button", { class: "agl-btn", type: "button", "aria-keyshortcuts": "H", title: "Assume a cache hit or a miss (H)", onclick: () => toggle("hit") });
    const logBtn = h("button", { class: "agl-btn", type: "button", "aria-keyshortcuts": "L", title: "Verbose or filtered bash output (L)", onclick: () => toggle("log") });
    const ledger = h(
      "div",
      { class: "agl-led", role: "region", "aria-label": "Cost ledger, illustrative pricing" },
      h("div", { class: "agl-lh" }, h("b", {}, "Cost ledger"), h("span", {}, "illustrative · USD per 1M tokens")),
      h(
        "table",
        { class: "agl-tb" },
        h("thead", {}, h("tr", {}, h("th", {}, ""), h("th", { class: "r" }, "rate"), h("th", { class: "r" }, "tokens"), h("th", { class: "r" }, "cost"))),
        h(
          "tbody",
          {},
          lrow("c", "Cached input", "$0.30"),
          lrow("u", "Uncached input", "$3.00"),
          lrow("o", "Output", "$15.00"),
          h("tr", { class: "k-req" }, reqName, reqCost),
          h("tr", { class: "k-cold" }, h("th", { scope: "row", colspan: "3" }, "same request if the cache misses"), coldCost),
          h("tr", { class: "k-tot" }, h("th", { scope: "row", colspan: "3" }, "Session total"), totCost)
        )
      ),
      h("div", { class: "agl-tg" }, hitBtn, logBtn),
      lesson
    );
    const caveat = h(
      "div",
      { class: "agl-cav" },
      h("b", {}, "Foundations only."),
      " Modern agent engines go far beyond this loop:",
      h("div", { class: "agl-chips" }, ...["context management", "compaction", "permissions", "hooks", "recovery", "subagents", "orchestration"].map(t => h("span", {}, t)))
    );

    const TERM = () =>
      step < 3
        ? ["$ _", "waiting for a tool call…"]
        : step < 7
          ? verbose
            ? ["$ go test ./...", "ok    ./cli       1.2s", "ok    ./workflow  3.4s", "--- FAIL: TestParse", "… hundreds more lines → 6,000 tok"]
            : ["$ go test ./... | grep -A3 FAIL", "--- FAIL: TestParse", "parse_test.go:42: want 3, got 2", "→ 600 tok"]
          : ["$ go test -run TestParse ./parser", "=== RUN   TestParse", "parse_test.go:42: want 3, got 2", "--- FAIL: TestParse", "→ 300 tok"];
    const LESSON = r => {
      const b = r ? bill(r, GOT[step]) : null,
        log = n(tokOf(3));
      return [
        "The engine builds the conversation locally. Nothing has been sent yet.",
        "Request 1 is cold: nothing is cached yet, so every input token bills at the full rate. The tool definitions travel with every request.",
        "The reply is a bash tool call, not an answer. Output tokens cost the most per token.",
        "Bash runs here, on the local machine. The model never executes anything itself.",
        verbose ? `The verbose log adds ${log} tokens that every later request resends.` : `Filtered output adds only ${log} tokens to every later request.`,
        hit ? "If the prefix matches exactly and the cache entry is still live, it bills at the cached rate; only the new tail pays full price." : "Cache miss: the whole conversation bills at the full input rate again.",
        "Another tool call, so the loop goes round again.",
        "Second round: run bash locally and append the result.",
        `Each request resends everything. With no cache hit this one costs ${usd(b ? b.cold : 0)}. Hits are likely, never guaranteed.`,
        "No tool call this time: the loop ends with the final answer.",
        "Shorter tool output shrinks every later request; caching discounts the repeated prefix when it hits.",
      ][step];
    };
    const STATUS = r =>
      [
        "idle",
        `reading ${n(sum(IN_END[r]))} tokens…`,
        "replied: a bash tool call",
        "idle: awaiting next request",
        "idle: awaiting next request",
        `reading ${n(sum(IN_END[r]))} tokens…`,
        "replied: a bash tool call",
        "idle: awaiting next request",
        `reading ${n(sum(IN_END[r]))} tokens…`,
        "final answer: no tool call",
        "final answer: no tool call",
      ][step];
    const TAG = { c: "cached", u: "uncached input", o: "output", p: "not sent yet", d: "draft" };

    let fly = [],
      fly0 = 0;
    const render = instant => {
      const r = REQ[step],
        got = GOT[step],
        b = r ? bill(r, got) : { c: 0, u: 0, o: 0, cost: 0, cold: 0 },
        cEnd = hit && r > 1 ? IN_END[r - 1] : 0;
      rows.forEach((el, i) => {
        const st = i >= VIS[step] ? "" : !r ? "d" : i < cEnd ? "c" : i < IN_END[r] ? "u" : i === OUT_ROW[r] && got ? "o" : "p";
        el.setAttribute("class", `agl-row${st ? " on s-" + st : ""}`);
        el.querySelector(".ro").textContent = ROWS[i][0].toUpperCase();
        el.querySelector(".tx").textContent = ROWS[i][1]();
        el.querySelector(".tk").replaceChildren(...deckChildren([TAG[st] ? svgElement("tspan", { class: "tg" }, TAG[st], " · ") : "", n(tokOf(i)), " tok"]));
      });
      codeLines.forEach((el, i) => el.classList.toggle("hot", HOT[step].includes(i)));
      TERM().forEach((t, i) => (termLines[i].textContent = t));
      for (let i = TERM().length; i < termLines.length; i++) termLines[i].textContent = "";
      const px = 1040 / 8470;
      let x = 0;
      for (const k of ["c", "u", "o"]) {
        const w = b[k] * px;
        if (k === "o" && w) x += 8;
        segs[k].setAttribute("x", x);
        segs[k].setAttribute("width", w);
        x += w;
      }
      rqLabel.textContent = r ? `request ${r} of 3 · ${n(b.c)} cached · ${n(b.u)} uncached · ${got ? n(b.o) : "…"} output` : "nothing sent yet";
      status.textContent = STATUS(r);
      llm.classList.toggle("on", [1, 5, 8].includes(step));
      for (const k of ["c", "u", "o"]) {
        led[k].t.textContent = r ? n(b[k]) : "—";
        led[k].c.textContent = r && (k !== "o" || got) ? usd((b[k] * RATE[k]) / 1e6) : "—";
      }
      reqName.textContent = r ? `Request ${r} of 3${got ? "" : " (reply pending)"}` : "Request";
      reqCost.textContent = r ? usd(b.cost) : "—";
      coldCost.textContent = r ? usd(b.cold) : "—";
      let tot = b.cost;
      for (let k = 1; k < r; k++) tot += bill(k, 1).cost;
      totCost.textContent = usd(tot);
      hitBtn.setAttribute("aria-pressed", String(hit));
      hitBtn.replaceChildren(...deckChildren([h("kbd", {}, "H"), " cache: ", hit ? "hit" : "miss"]));
      logBtn.setAttribute("aria-pressed", String(verbose));
      logBtn.replaceChildren(...deckChildren([h("kbd", {}, "L"), " output: ", verbose ? "verbose" : "filtered"]));
      lesson.textContent = LESSON(r);
      caveat.classList.toggle("on", step === LAST);
      strip.classList.toggle("off", step === LAST);
      Object.values(wires).forEach(w => w.classList.remove("hot"));
      fly = instant || CracktroDeck.reducedMotion() ? [] : FLY[step];
      fly0 = CracktroDeck.now();
      dot.style.opacity = 0;
      if (!fly.length) FLY[step].forEach(k => wires[k].classList.add("hot"));
    };
    const toggle = which => {
      if (which === "hit") hit = !hit;
      else verbose = !verbose;
      sfx.pop(which === "hit" ? 3 : 5);
      render(true);
    };
    const go = (s, instant) => {
      step = s;
      render(instant);
    };
    return {
      group: "engineering",
      id: "agent-is-a-loop",
      notes:
        "What: A simulated run of the foundational agent loop with one tool, bash. The local engine sends the conversation plus tool definitions to a stateless cloud LLM, runs each bash call locally, appends the result and resends, until a reply has no tool call. Prices are illustrative.\nWhy: Every request resends the whole history, so a verbose tool result is paid again on each later turn. Prompt caching bills a matching prefix at a lower rate when it hits; hits are never guaranteed, and some providers charge extra to write the cache.\nWhen: Use it before cost or context discussions. Press H to flip cache hit or miss and L for verbose or filtered output; real engines add context management, compaction, permissions, hooks, recovery and subagents.",
      enter(dir) {
        hit = true;
        verbose = true;
        go(dir < 0 ? LAST : 0, dir < 0);
      },
      steps: () => [step, LAST],
      onNext() {
        if (step >= LAST) return false;
        go(step + 1);
        sfx.step();
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        go(step - 1, true);
        return true;
      },
      onKey(e) {
        if (e.repeat) return false;
        const k = e.key.toLowerCase();
        if (k !== "h" && k !== "l") return false;
        toggle(k === "h" ? "hit" : "log");
        return true;
      },
      tick(t) {
        if (!fly.length) return;
        const D = 650,
          e = t - fly0,
          i = Math.floor(e / D);
        Object.values(wires).forEach(w => w.classList.remove("hot"));
        if (i >= fly.length) {
          fly.forEach(k => wires[k].classList.add("hot"));
          fly = [];
          dot.style.opacity = 0;
          return;
        }
        const w = wires[fly[i]],
          f = Math.min(1, (e - i * D) / (D * 0.85)),
          q = w.getPointAtLength(w.getTotalLength() * (f < 0.5 ? 2 * f * f : 1 - (-2 * f + 2) ** 2 / 2));
        w.classList.add("hot");
        dot.style.opacity = 1;
        dot.setAttribute("cx", q.x);
        dot.setAttribute("cy", q.y);
      },
      el: h(
        "section",
        { class: "slide agl" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Simulated run · one tool: bash · illustrative pricing"), h("h2", {}, letters("An Agent Is "), letters("a Loop", "l-grad"))),
        svg,
        ledger,
        caveat
      ),
    };
  },
});
