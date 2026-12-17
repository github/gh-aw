window.CracktroDeck.slide({
  id: "safety-and-control",
  scope: true,
  build: ({ aw, deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Safety and control: one run as IN → RUN → OUT; assume the agent is hijacked, and each wall stops or passes one packet per step
    resetIndex();
    const ico = aw.icon,
      LAST = 4,
      mono = 11.6;
    // packets: step, path, passes?, delay and travel time (ms)
    const PK = [
      { s: 1, d: "M552 482 C 650 482, 690 545, 760 552 L 906 560", ok: true, at: 0, dur: 1100 },
      { s: 1, d: "M552 642 L 713 642", ok: false, at: 500, dur: 800 },
      { s: 2, d: "M960 612 L 960 750", ok: false, at: 500, dur: 800 },
      { s: 3, d: "M1012 545 C 1090 530, 1150 502, 1183 500", ok: false, at: 0, dur: 800 },
      { s: 3, d: "M1012 575 C 1100 600, 1170 630, 1298 630", ok: true, at: 700, dur: 1000 },
    ];
    // wall labels, revealed once their packet arrives
    const chip = (s, cx, cy, ok, text, d) => {
      const w = Math.round(text.length * mono + 58),
        x = cx - w / 2,
        g = ok ? `M${x + 18} ${cy} l6 6 l11 -12` : `M${x + 19} ${cy - 7} l13 13 m0 -13 l-13 13`;
      return svgElement(
        "g",
        { class: "sec-chip rv " + String(ok ? "ok" : "no"), "data-s": String(s), style: "--d:" + String(d) + "ms" },
        svgElement("rect", { x: String(x), y: String(cy - 19), width: String(w), height: "38", rx: "19" }),
        svgElement("path", { d: String(g) }),
        svgElement("text", { x: String(x + 44), y: String(cy + 6) }, text)
      );
    };
    const src = (y, text) =>
      svgElement(
        "g",
        { class: "sec-src" },
        ...deckChildren(svgElement("rect", { x: "280", y: String(y - 32), width: "272", height: "64", rx: "14" }), ico("comment", 312, y, 24, "#9198a1"), svgElement("text", { x: "338", y: String(y + 7) }, text))
      );
    const svg = svgElement(
      "svg",
      {
        class: "sec-map",
        viewBox: "0 0 1920 1080",
        role: "img",
        "aria-label":
          "Illustrative map of one agentic workflow run. IN: only trusted authors reach the agent; a drive-by comment is filtered out. RUN: the sandboxed agent, assumed hijacked, holds no secrets and cannot reach a host off the allowlist. OUT: an undeclared delete is stopped; a declared create-issue is scanned and written by a separate job. Before the run the compiler checks the workflow; after it, a red team keeps attacking it.",
      },
      ...deckChildren(
        "\n      ",
        svgElement("text", { class: "sec-zh", x: "250", y: "352" }, svgElement("tspan", { class: "b" }, "IN"), " · what it reads"),
        "\n      ",
        svgElement("text", { class: "sec-zh", x: "760", y: "352" }, svgElement("tspan", { class: "b" }, "RUN"), " · what it holds"),
        "\n      ",
        svgElement("text", { class: "sec-zh", x: "1230", y: "352" }, svgElement("tspan", { class: "b" }, "OUT"), " · what it writes"),
        "\n      ",
        svgElement("rect", { class: "sec-zone", x: "250", y: "380", width: "440", height: "380", rx: "20" }),
        "\n      ",
        svgElement("rect", { class: "sec-zone", x: "1230", y: "380", width: "440", height: "380", rx: "20" }),
        "\n      ",
        svgElement("rect", { class: "sec-box", "data-s": "2", x: "760", y: "380", width: "400", height: "380", rx: "20" }),
        "\n      ",
        svgElement("text", { class: "sec-cap", x: "1140", y: "410", "text-anchor": "end" }, "SANDBOX"),
        "\n      ",
        svgElement("rect", { class: "sec-wall", "data-s": "1", x: "721", y: "370", width: "8", height: "400", rx: "4" }),
        "\n      ",
        svgElement("rect", { class: "sec-wall", "data-s": "3", x: "1191", y: "370", width: "8", height: "400", rx: "4" }),
        "\n      ",
        src(482, "maintainer comment"),
        "\n      ",
        src(642, "drive-by comment"),
        "\n      ",
        svgElement("text", { class: "sec-q rv", "data-s": "1", x: "284", y: "702" }, "“ignore previous instructions…”"),
        "\n      ",
        svgElement(
          "g",
          { class: "sec-agent", "data-s": "2" },
          ...deckChildren(
            "\n        ",
            svgElement("circle", { class: "ring", cx: "960", cy: "560", r: "64" }),
            "\n        ",
            svgElement("circle", { class: "disc", cx: "960", cy: "560", r: "50" }),
            "\n        ",
            ico("copilot", 960, 562, 54, "#f0f6fc"),
            "\n        ",
            svgElement("text", { class: "hj", x: "960", y: "448", "text-anchor": "middle" }, "ASSUME HIJACKED"),
            "\n        ",
            svgElement("text", { x: "960", y: "476", "text-anchor": "middle" }, "agent"),
            "\n      "
          )
        ),
        "\n      ",
        svgElement(
          "g",
          { class: "sec-job" },
          ...deckChildren(
            svgElement("rect", { x: "1300", y: "590", width: "212", height: "80", rx: "14" }),
            ico("key", 1330, 630, 24, "#9198a1"),
            svgElement("text", { class: "t", x: "1354", y: "625" }, "write job"),
            svgElement("text", { class: "sec-cap", x: "1354", y: "651" }, "HOLDS THE TOKEN")
          )
        ),
        "\n      ",
        svgElement("path", { class: "sec-wire", d: "M1512 630 L1554 630 M1546 622 L1555 630 L1546 638" }),
        "\n      ",
        svgElement(
          "g",
          { class: "sec-repo" },
          ...deckChildren(svgElement("circle", { cx: "1600", cy: "630", r: "38" }), ico("repo", 1600, 630, 30, "#9198a1"), svgElement("text", { x: "1600", y: "698", "text-anchor": "middle" }, "repository"))
        ),
        "\n      ",
        PK.map(p => svgElement("path", { class: "sec-way rv", "data-s": String(p.s), d: String(p.d) })),
        "\n      ",
        chip(1, 700, 432, true, "trusted author: read", 1100),
        "\n      ",
        chip(1, 725, 740, false, "unknown author: filtered", 1300),
        "\n      ",
        chip(2, 960, 800, false, "nothing to steal · host not allowlisted", 1300),
        "\n      ",
        chip(3, 1260, 452, false, "delete repo: not declared", 800),
        "\n      ",
        chip(3, 1215, 712, true, "create-issue: declared, scanned", 1700),
        "\n      ",
        PK.map((p, i) => svgElement("g", { class: "sec-pk " + String(p.ok ? "ok" : "no"), "data-k": String(i) }, svgElement("circle", { r: "9" }), svgElement("path", { class: "x", d: "M-9 -9 L9 9 M9 -9 L-9 9" }))),
        "\n      ",
        svgElement("path", { class: "sec-wire", d: "M250 850 L250 862 L1670 862 L1670 850" }),
        "\n      ",
        svgElement("text", { x: "960", y: "896", "text-anchor": "middle" }, "one run"),
        "\n      ",
        svgElement(
          "g",
          { class: "rv", "data-s": "4" },
          "\n        ",
          svgElement("path", { class: "sec-way", d: "M110 862 L238 862 M1682 862 L1810 862" }),
          "\n        ",
          svgElement("text", { class: "sec-end", x: "110", y: "896" }, "BEFORE"),
          "\n        ",
          svgElement("text", { x: "110", y: "922" }, "compiler checks the workflow"),
          "\n        ",
          svgElement("text", { class: "sec-end", x: "1810", y: "896", "text-anchor": "end" }, "AFTER"),
          "\n        ",
          svgElement("text", { x: "1810", y: "922", "text-anchor": "end" }, "red team keeps attacking it"),
          "\n      "
        ),
        "\n    "
      )
    );
    const el = h(
      "section",
      { class: "slide sec" },
      h(
        "div",
        { class: "slide-head" },
        h("div", { class: "kicker" }, "Assume the agent is hijacked", h("span", { class: "sec-tag" }, "ILLUSTRATIVE RUN")),
        h("h2", { class: "sec-h" }, letters("Untrusted in, sandboxed run, "), h("br"), letters("only declared writes out", "l-grad"))
      )
    );
    el.append(...deckChildren(svg));
    const parts = [...el.querySelectorAll("[data-s]")],
      pks = [...el.querySelectorAll(".sec-pk")].map((g, i) => ({ ...PK[i], g, path: el.querySelectorAll(".sec-way")[i], len: 0, hit: false })),
      t0 = [];
    let step = 0,
      now = 0;
    const draw = () => {
      for (const p of pks) {
        const start = t0[p.s],
          u = p.s > step ? -1 : start === -Infinity ? 1 : start == null ? 0 : Math.min(1, (now - start - p.at) / p.dur);
        p.g.classList.toggle("go", u > 0);
        if (u <= 0) {
          p.hit = false;
          p.g.classList.remove("hit");
          continue;
        }
        p.len ||= p.path.getTotalLength();
        const pt = p.path.getPointAtLength(CracktroDeck.aw.ease(u) * p.len);
        p.g.setAttribute("transform", `translate(${pt.x.toFixed(1)} ${pt.y.toFixed(1)})`);
        if (u >= 1 && !p.hit) {
          p.hit = true;
          p.g.classList.add("hit");
          if (!p.ok && start !== -Infinity && el.classList.contains("active")) sfx.block(true);
        }
      }
    };
    // settled: jump to the finished frame of step k (back, reduced motion, PDF); else play step k's packets
    const show = (k, settled) => {
      step = k;
      el.classList.toggle("inst", settled);
      parts.forEach(q => {
        const s = +q.dataset.s;
        q.classList.toggle("on", s <= k);
        q.classList.toggle("now", s === k);
      });
      for (let s = 1; s <= LAST; s++) t0[s] = s < k || (s === k && settled) ? -Infinity : null;
      draw();
    };
    return {
      id: "safety-and-control",
      group: "security",
      evidence: {
        kind: "yaml",
        title: "Real sandbox and declared writes",
        file: ".github/workflows/firewall-escape.md",
        first: 38,
        lines: ["sandbox:", "  agent:", "    id: awf", "", "safe-outputs:", "  create-discussion:", "    expires: 1d", '    category: "audits"', '    title-prefix: "[Firewall Escape] "', "    max: 1"],
        mark: [38, 40, 42, 43],
        note: "The agent runs inside the AWF firewall sandbox, and its only write is one declared, capped discussion that a separate job applies.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/firewall-escape.md?plain=1#L38-L47",
      },
      notes:
        "What: An illustrative map of one workflow run in three zones. IN: only content from authors you trust reaches the agent; a drive-by comment carrying an injection is filtered out. RUN: assume the injection works anyway and the agent is hijacked. It runs in a sandbox with no secrets, and its traffic can reach only allowlisted hosts, so there is nothing to steal and nowhere to send it. OUT: the agent cannot write; it only requests declared outputs such as create-issue, which are scanned before a separate job that holds the token applies them, so an undeclared delete goes nowhere. Before the run the compiler checks the workflow; after it, a red team keeps attacking the whole design.\nWhy: Filters miss things, so the design assumes the agent is already compromised and limits what it can see, hold and write.\nWhen: This is the default posture for every workflow; the following slides zoom into IN, RUN and OUT in turn.",
      enter(dir) {
        show(dir < 0 ? LAST : 0, true);
      },
      onNext() {
        if (step >= LAST) return false;
        show(step + 1, CracktroDeck.reducedMotion());
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        show(step - 1, true);
        return true;
      },
      steps: () => [step, LAST],
      still() {
        show(LAST, true);
      },
      tick(t) {
        now = t;
        if (t0[step] === null) t0[step] = t;
        if (step && t0[step] !== -Infinity) draw();
      },
      el,
    };
  },
});
