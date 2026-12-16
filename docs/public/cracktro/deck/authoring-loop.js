window.CracktroDeck.slide({
  id: "authoring-loop",
  scope: true,
  build: ({ deckChildren, h, resetIndex, sfx, svgElement }) => {
    // The compiler corrects the agent.: the agent writes workflow Markdown, gh aw compile answers with precise fixes, repeat until a lock file (guide style)
    resetIndex();
    const SRC = [
      [["---", "d"]],
      [["on:", "k"]],
      [["  issues:", "k"]],
      [
        ["    types: ", "k"],
        ["[opened]", "v"],
      ],
      [["permissions:", "k"]],
      [
        ["  contents: ", "k"],
        ["read", "v"],
      ],
      [
        ["  issues: ", "k"],
        ["write", "v"],
      ],
      [["safe-output:", "k"]],
      [["  add-labels:", "k"]],
      [["---", "d"]],
      [["Label each new issue by area.", ""]],
    ];
    const span = ([s, c]) => h("span", c ? { class: c } : {}, s);
    const lines = SRC.map((l, i) => h("div", { "data-n": String(i + 1) }, l.map(span)));
    const PERM = 6,
      SAFE = 7;
    const setLine = (i, parts) => lines[i].replaceChildren(...parts.map(span));
    // ring: three nodes clockwise from the top; a dot turns clockwise to the active node
    const CX = 360,
      CY = 290,
      R = 196;
    const wrap = h("div");
    wrap.replaceChildren(
      ...deckChildren(
        svgElement(
          "svg",
          { viewBox: "0 0 1700 600" },
          svgElement("circle", { class: "gd-wire", cx: String(CX), cy: String(CY), r: String(R) }),
          svgElement("g", { class: "gdl-spin" }, svgElement("circle", { class: "gdl-dot", cx: String(CX), cy: String(CY - R), r: "12" }))
        )
      )
    );
    const spin = wrap.querySelector("g");
    const node = (label, sub, x, y) => h("div", { class: "gd-box gdl-node", style: { left: `${x - 118}px`, top: `${y - 38}px` } }, label, h("span", {}, sub));
    const nodes = [node("Agent edits", "workflow .md", CX, CY - R), node("gh aw compile", "schema · strict", CX + R * 0.866, CY + R / 2), node("Agent reads", "did you mean …", CX - R * 0.866, CY + R / 2)];
    const big = h("b"),
      small = h("span"),
      mid = h("div", { class: "gdl-mid" }, big, small);
    const t1 = h("p"),
      t2 = h("p");
    const term = h("div", { class: "gdl-term" }, t1, t2);
    const say = (a, b, cls, sign) => {
      t1.textContent = a;
      t2.replaceChildren(...(sign ? [h("span", { class: cls }, sign + " ")] : []), b);
    };
    const E1 = "triage.md:8:1: error: Unknown property: safe-output. Did you mean 'safe-outputs'?";
    const E2 = "triage.md:1:1: error: strict mode: write permission 'issues: write' is not allowed for security reasons. Use 'safe-outputs.create-issue', \u2026 to perform write operations safely.";
    // [ring node, round, typing?, apply()]
    const PH = [
      [0, 1, 2200, () => say("agent \u203a writing .github/workflows/triage.md", "")],
      [1, 1, 1500, () => say("$ gh aw compile triage", "compiling\u2026")],
      [2, 1, 2100, () => ((lines[SAFE].className = "bad"), say("$ gh aw compile triage", E1, "gd-bad", "\u2717"))],
      [0, 2, 1700, () => (setLine(SAFE, [["safe-outputs:", "k"]]), (lines[SAFE].className = "fix"), say("agent \u203a applying the compiler\u2019s hint", "line 8 \u2192 safe-outputs:"))],
      [1, 2, 1500, () => ((lines[SAFE].className = ""), say("$ gh aw compile triage", "compiling\u2026"))],
      [2, 2, 2600, () => ((lines[PERM].className = "bad"), say("$ gh aw compile triage", E2, "gd-bad", "\u2717"))],
      [
        0,
        3,
        1700,
        () => (
          setLine(PERM, [
            ["  issues: ", "k"],
            ["read", "v"],
          ]),
          (lines[PERM].className = "fix"),
          say("agent \u203a writes go through safe outputs", "line 7 \u2192 issues: read")
        ),
      ],
      [1, 3, 1500, () => ((lines[PERM].className = ""), say("$ gh aw compile triage", "compiling\u2026"))],
      [1, 3, 4200, () => say("$ gh aw compile triage", "Compiled 1 workflow: 1 succeeded \u2192 triage.lock.yml", "gd-ok", "\u2713")],
    ];
    const START = PH.map((_, i) => PH.slice(0, i).reduce((a, p) => a + p[2], 0));
    const TOTAL = START.at(-1) + PH.at(-1)[2];
    let t0 = 0,
      last = 0,
      k = -1,
      rot = -40,
      shown = 0;
    const reset = () => {
      lines.forEach((l, i) => ((l.className = "hid"), setLine(i, SRC[i])));
      spin.style.transition = "none";
      rot = -40;
      spin.style.transform = `rotate(${rot}deg)`;
      shown = 0;
    };
    return {
      group: "platform",
      under: "intent",
      id: "authoring-loop",
      notes:
        "What: An illustrative authoring loop with real, abridged compiler messages for a synthetic issue-triage workflow. The agent writes the Markdown; gh aw compile rejects an unknown property with a did-you-mean hint, then a direct write permission under strict mode, which the compiler reports at the file level as 1:1; the third round compiles to a lock file.\nWhy: The compiler is a deterministic reviewer. Precise, actionable errors let the agent correct itself in seconds, and only validated, hardened workflows reach the lock file.\nWhen: Let the agent run gh aw compile after every edit and feed it the errors; review the Markdown once it compiles cleanly.",
      enter() {
        t0 = last = 0;
        k = -1;
        reset();
        nodes.forEach(n => n.classList.remove("on"));
        mid.className = "gdl-mid";
        big.textContent = "1";
        small.textContent = "round";
        say("", "");
      },
      tick(t) {
        if (!t0) t0 = t + 1000;
        if (t - last < 110) return;
        last = t;
        const e = t - t0;
        if (e < 0) return;
        const p = e % TOTAL;
        let n = PH.length - 1;
        while (START[n] > p) n--;
        if (n < k) (reset(), (k = -1));
        if (n === 0) {
          const v = Math.min(SRC.length, Math.ceil(((p - START[0]) / (PH[0][2] - 400)) * SRC.length));
          for (; shown < v; shown++) ((lines[shown].className = ""), sfx.key(0.5));
        }
        if (n === k) return;
        if (n > 0) for (; shown < SRC.length; shown++) lines[shown].className = "";
        // a hidden tab can skip phases: replay them so the source always matches the current phase
        for (let j = k + 1; j < n; j++) PH[j][3]();
        k = n;
        const [at, round] = PH[n];
        nodes.forEach((el, i) => el.classList.toggle("on", i === at));
        // the dot rests just before the active node (boxes would hide it on the node) and only moves clockwise
        rot += (((at * 120 - 40 - rot) % 360) + 360) % 360;
        spin.style.transition = "";
        spin.style.transform = `rotate(${rot}deg)`;
        const done = n === PH.length - 1;
        mid.className = done ? "gdl-mid ok" : "gdl-mid";
        big.textContent = done ? "\u2713 lock" : String(round);
        small.textContent = done ? "triage.lock.yml" : "round";
        PH[n][3]();
        if (at === 2) sfx.bug();
        else if (done) sfx.compile();
        else if (at === 1) sfx.step();
      },
      el: h(
        "section",
        { class: "slide gd gdl" },
        h(
          "div",
          { class: "gd-head" },
          h("div", { class: "kicker" }, "/agentic-workflows · authoring loop"),
          h("h2", {}, "The compiler ", h("em", {}, "corrects the agent.")),
          h("p", {}, "The agent writes workflow Markdown, ", h("code", {}, "gh aw compile"), " rejects what is wrong with a precise fix, and the agent applies it until a lock file compiles.")
        ),
        h(
          "div",
          { class: "gd-board" },
          wrap.firstChild,
          nodes,
          mid,
          h("div", { class: "gd-lab", style: { left: "40px", top: "524px", width: "420px", lineHeight: "1.5" } }, "start \u203a /agentic-workflows", h("br"), "\u201clabel new issues by area\u201d"),
          h("div", { class: "gdl-file" }, h("div", { class: "gdl-tab" }, h("b", {}, "triage.md"), ".github/workflows/"), h("div", { class: "gdl-src" }, lines), term)
        ),
        h("div", { class: "gd-cap" }, "Illustrative run · real gh aw compile messages (abridged) for a synthetic triage.md · three rounds to a lock file")
      ),
    };
  },
});
