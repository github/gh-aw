window.CracktroDeck.slide({
  id: "budget-steering",
  scope: true,
  build: ({ OCTI, agBrand, aw, deckChildren, glyph, h, letters, resetIndex, sfx, slideEngines, svgElement }) => {
    // Budget steering: every model request passes the firewall's API proxy, which prices it; past 80% and 90% of max-ai-credits it appends a
    // notice to the end of the agent's next request, the notice lands at the bottom of the conversation, the budget meter turns amber then orange,
    // and the agent submits through a safe output before the hard stop
    const AG = slideEngines[16];
    resetIndex();
    const CAP = 500,
      START = 0,
      FH = 888;
    // positions inside the 950×700 monitor; the conversation sits to its right
    const IN = [930, 430],
      SCAN = [370, 430],
      TAIL = [370, 492],
      UP = [370, 150],
      R0 = [600, 52],
      R1 = [930, 52];
    const LAMPS = [
      [80, 262, "#e3b341"],
      [90, 380, "#db6d28"],
      [95, 498, "#db6d28"],
      [99, 616, "#db6d28"],
    ];
    const ico = (n, x, y, sz, fill = null) => aw.icon(n, x, y, sz, fill);
    const sparkle = (x, y, r, fill) =>
      svgElement("path", { transform: "translate(" + String(x) + "," + String(y) + ") scale(" + String(r / 14) + ")", fill: String(fill), d: "M0,-14 C1.5,-4 4,-1.5 14,0 C4,1.5 1.5,4 0,14 C-1.5,4 -4,1.5 -14,0 C-4,-1.5 -1.5,-4 0,-14Z" });
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 950 700");
    svg.replaceChildren(
      ...deckChildren([
        [
          [
            [
              [
                [
                  [
                    svgElement(
                      "defs",
                      {},
                      svgElement(
                        "marker",
                        { id: "bstArr", viewBox: "0 0 10 10", refX: "7", refY: "5", markerWidth: "6", markerHeight: "6", orient: "auto" },
                        svgElement("path", { "data-cracktro-arrow": "ignore", d: "M0,0 L10,5 L0,10 z", fill: "#c9d1d9" })
                      )
                    ),
                    svgElement("path", { class: "bst-wire", d: "M944,430 H712", "marker-end": "url(#bstArr)" }),
                  ],
                  svgElement("path", { class: "bst-wire", d: "M370,224 V112", "marker-end": "url(#bstArr)" }),
                ],
                svgElement("path", { class: "bst-wire", d: "M540,52 H944", "marker-end": "url(#bstArr)" }),
              ],
              [svgElement("text", { class: "bst-wl", x: "826", y: "412" }, "request"), svgElement("text", { class: "bst-wl", x: "826", y: "34" }, "reply")],
            ],
            [svgElement("rect", { class: "bst-model", x: "210", y: "4", width: "320", height: "96", rx: "18" }), sparkle(290, 52, 18, "#d2a8ff"), svgElement("text", { class: "bst-mn", x: "322", y: "63" }, "Model")],
          ],
          [svgElement("rect", { class: "bst-px", x: "40", y: "230", width: "660", height: "410", rx: "28" }), ico("shieldCheck", 92, 284, 38, "#e3b341"), svgElement("text", { class: "bst-pn", x: "126", y: "295" }, "AWF API proxy")],
        ],
        svgElement("rect", { class: "bst-bay", x: "240", y: "362", width: "260", height: "136", rx: "16" }),
      ])
    );
    const stat = h("b", { class: "bst-st" }, "forward");
    const lamps = LAMPS.map(([p, x, c]) => h("span", { class: "bst-lamp", "--c": c, style: { left: `${x}px` } }, `${p}%`));
    const pk = h("div", { class: "bst-pk" }, h("i", {}), h("i", {}), h("i", {}), h("i", {}), h("b", {}, "+ notice"));
    const rp = h("div", { class: "bst-rp" }, h("i", {}), h("i", {}));
    const chip = h("div", { class: "bst-chip" }, "⚠ notice");
    const costEl = h("div", { class: "bst-cost" });
    const aud = h("p", { class: "bst-aud" }, "every notice → unified session → ", h("b", {}, "gh aw audit"));
    const mon = h("div", { class: "bst-mon" }, svg, h("i", { class: "bst-beam" }), stat, h("span", { class: "bst-la" }, "notice at"), lamps, chip, pk, rp, costEl, aud);
    const fly = h("div", { class: "bst-fly" }, "⚠ notice");

    const M = (kind, role, ...body) => h("div", { class: `bst-m ${kind}` }, role ? h("small", {}, role) : null, h("div", {}, ...body));
    const msgs = h("div", { class: "bst-msgs" });
    const pin = h("div", { class: "bst-pin" });
    const ff = h("em", { class: "bst-ff" }, "▶▶ fast-forward");
    const cvIco = glyph(OCTI[AG], { style: { fill: agBrand(AG).mark || "#f0f6fc" } });
    const cv = h("div", { class: "bst-cv" }, h("div", { class: "bst-ch" }, cvIco, h("b", {}, "agent"), h("span", {}, "conversation"), ff), pin, msgs);
    const noticeMsg = (used, fit) =>
      h(
        "div",
        { class: "bst-m nt" },
        h("div", { class: "bst-nh" }, h("b", {}, "⚠ AWF AI CREDIT WARNING"), h("em", {}, "added by the proxy")),
        h("p", { class: "big" }, h("b", {}, `${used} / ${CAP}`), " AI credits used"),
        h("p", {}, `about ${fit} more requests fit`),
        h("p", { class: "d1" }, "Stop and submit what you have.")
      );

    // the budget: one word over a bar that fills and turns amber past 80% and red past 90%
    const fill = h("div", { class: "bst-fill" });
    const meter = h("div", { class: "bst-mt" }, h("b", {}, "Budget"), h("div", { class: "bst-tr" }, fill));

    let quiet = false,
      aim = START,
      shown = START,
      lastNotice = null;
    const snd = f => quiet || f();
    const xy = ([x, y], dx = 0, dy = 0) => `translate(${x + dx}px, ${y + dy}px) translate(-50%, -50%)`;
    const at = (el, p, ms, dx, dy) => {
      el.style.transitionDuration = quiet ? "0ms, 0ms" : `${ms}ms, 300ms`;
      el.style.transform = xy(p, dx, dy);
    };
    const show = (el, on) => (el.style.opacity = on ? "1" : "0");
    const restart = (el, cls) => {
      el.classList.remove(cls);
      if (quiet) return;
      void el.offsetWidth;
      el.classList.add(cls);
    };
    const add = (el, to = msgs) => {
      el.classList.add("in");
      if (quiet) el.classList.add("q");
      to.append(el);
      while (msgs.children.length > 10) msgs.firstElementChild.remove();
      return el;
    };
    const setStat = on => {
      stat.textContent = on ? "+ notice" : "forward";
      stat.classList.toggle("on", on);
    };
    const draw = () => {
      fill.style.height = `${(shown / CAP) * FH}px`;
      meter.style.setProperty("--c", shown >= CAP * 0.9 ? "#db6d28" : shown >= CAP * 0.8 ? "#e3b341" : "#8b949e");
      meter.classList.toggle("r", shown >= CAP * 0.9);
      // a threshold lamp lights only when the meter itself crosses it
      LAMPS.forEach(([p], i) => {
        const on = shown >= (CAP * p) / 100;
        if (on && !lamps[i].classList.contains("on")) snd(() => sfx.notify(false));
        lamps[i].classList.toggle("on", on);
      });
    };

    // One model round trip as [ms, action] pairs: the request leaves the conversation, the proxy prices it and appends any pending
    // notice to its end (the same notice drops into the bottom of the conversation), then the model replies and the conversation grows.
    const turn = ({ cost, notice, replies }) => {
      const a = [];
      let t = 0;
      a.push([
        t,
        () => {
          if (lastNotice) lastNotice.classList.add("done");
          pk.classList.remove("n");
          at(pk, IN, 0);
          show(pk, true);
          snd(() => sfx.route(2));
        },
      ]);
      a.push([(t += 60), () => at(pk, SCAN, 900)]);
      // pricing: the beam reads the request and its AI credits go on the meter (after any notice, which quotes the meter as it stands)
      const price = () => {
        restart(mon, "scan");
        costEl.textContent = `+${cost} AIC`;
        restart(costEl, "go");
        aim += cost;
        snd(() => sfx.pop(1));
      };
      t += 900;
      if (notice) {
        // the notice springs from the threshold lamp that was crossed and lands on the end of this request
        const i = LAMPS.findIndex(l => l[0] === notice[2]);
        a.push([
          t,
          () => {
            at(chip, [LAMPS[i][1], 588], 0);
            show(chip, true);
          },
        ]);
        a.push([(t += 40), () => at(chip, TAIL, 550)]);
        a.push([
          (t += 550),
          () => {
            pk.classList.add("n");
            show(chip, false);
            setStat(true);
            fly.style.transitionDuration = "0ms, 0ms";
            fly.style.transform = xy(TAIL, 110, 290);
            show(fly, !quiet);
            void fly.offsetWidth;
            at(fly, [1405, 940], 700);
            snd(() => sfx.block(true));
          },
        ]);
        a.push([
          (t += 700),
          () => {
            show(fly, false);
            lastNotice = add(noticeMsg(...notice));
          },
        ]);
        a.push([(t += 900), price]);
        t += 900;
      } else {
        a.push([t, price]);
        t += 900;
      }
      a.push([t, () => at(pk, UP, 800)]);
      a.push([
        (t += 800),
        () => {
          show(pk, false);
          setStat(false);
          restart(mon, "hit");
        },
      ]);
      a.push([
        (t += 200),
        () => {
          at(rp, R0, 0);
          show(rp, true);
        },
      ]);
      a.push([(t += 40), () => at(rp, R1, 700)]);
      replies.forEach((r, i) =>
        a.push([
          (t += i ? 650 : 720),
          () => {
            if (!i) show(rp, false);
            add(r());
            snd(() => sfx.key(1));
          },
        ])
      );
      return { a, len: t + 900 };
    };
    // A time-lapsed round trip for the fast-forward: no pricing float, the meter just climbs
    const fastTurn = (cost, ...replies) => {
      const a = [];
      let t = 0;
      a.push([
        t,
        () => {
          at(pk, IN, 0);
          show(pk, true);
        },
      ]);
      a.push([(t += 40), () => at(pk, SCAN, 240)]);
      a.push([
        (t += 240),
        () => {
          restart(mon, "scan");
          aim += cost;
        },
      ]);
      a.push([(t += 60), () => at(pk, UP, 200)]);
      a.push([
        (t += 200),
        () => {
          show(pk, false);
          restart(mon, "hit");
          at(rp, R0, 0);
          show(rp, true);
        },
      ]);
      a.push([(t += 40), () => at(rp, R1, 200)]);
      replies.forEach(([kind, role, text], i) =>
        a.push([
          (t += i ? 110 : 200),
          () => {
            if (!i) show(rp, false);
            add(M(kind, role, text));
            snd(() => sfx.key(0.6));
          },
        ])
      );
      return { a, len: t + 60 };
    };
    const act = (ms, f) => ({ a: [[0, f]], len: ms });
    const chain = (...turns) => {
      const out = [];
      let off = 0;
      for (const { a, len } of turns) {
        a.forEach(([ms, f]) => out.push([off + ms, f]));
        off += len;
      }
      return out;
    };
    const FAST = [
      [30, "→ bash  go test ./pkg/retry/", "FAIL TestRetry (0.31s)"],
      [40, "→ read  pkg/retry/retry.go", "func Do(ctx, fn, attempts int) error {…"],
      [50, '→ grep  -rn "retry.Do(" pkg/', "11 call sites in pkg/sync, pkg/fetch, …"],
      [60, "→ read  pkg/retry/retry_test.go", "func TestRetry(t *testing.T) {…"],
      [66, "→ bash  go test -race ./pkg/retry/", "FAIL · race on attempt counter"],
      [70, "→ edit  pkg/retry/retry.go", "ok"],
      [78, "→ bash  go test -run TestRetry -count=20 ./pkg/retry/", "--- FAIL: TestRetry (0.31s) timeout after 3 attempts"],
    ];
    const STEPS = [
      chain(
        act(1600, () => {}),
        act(600, () => add(M("sys", "system", "You are the workflow agent. Fix the flaky TestRetry and open a pull request."), pin)),
        act(900, () => add(M("usr", "user", "TestRetry fails about one run in ten."), pin)),
        act(0, () => ff.classList.add("on")),
        ...FAST.map(([cost, call, out]) => fastTurn(cost, ["ast", "assistant", call], ["tool", "tool", out])),
        act(900, () => ff.classList.remove("on")),
        turn({ cost: 8, replies: [() => M("ast", "assistant", "→ edit  pkg/retry/retry.go: back off between attempts"), () => M("tool", "tool", "ok")] })
      ),
      chain(
        turn({
          cost: 16,
          notice: [402, 12, 80],
          replies: [() => M("ast say", "assistant", "Finishing this step, then opening the pull request."), () => M("tool", "tool", "ok  pkg/retry  212.4s · 0 of 200 runs failed")],
        })
      ),
      chain(
        turn({ cost: 34, replies: [() => M("ast", "assistant", "→ bash  git diff --stat"), () => M("tool", "tool", "pkg/retry/retry.go | 12 ++++++------")] }),
        turn({
          cost: 16,
          notice: [452, 3, 90],
          replies: [
            () => {
              snd(() => sfx.review());
              return M("ok", "assistant", "→ create_pull_request", h("b", {}, "Fix TestRetry timeout under load"), h("em", {}, "safe output ✓"));
            },
          ],
        })
      ),
      [[300, () => aud.classList.add("on")]],
    ];
    const HOLD = [2500, 6500, 5000, 7000];

    let stage = 0,
      tS = 0,
      last = 0,
      holdEnd = false,
      done = null,
      fadeAt = null,
      q = [];
    const reset = () => {
      aim = shown = START;
      lastNotice = null;
      msgs.replaceChildren();
      pin.replaceChildren();
      ff.classList.remove("on");
      lamps.forEach(l => l.classList.remove("on"));
      [pk, rp, chip, fly].forEach(el => show(el, false));
      pk.classList.remove("n");
      setStat(false);
      aud.classList.remove("on");
      mon.classList.remove("scan", "hit");
      costEl.classList.remove("go");
      draw();
    };
    const begin = s => {
      stage = s;
      tS = CracktroDeck.now();
      q = STEPS[s].slice();
      done = null;
    };
    const evb = CracktroDeck.evidence({
      kind: "yaml",
      title: "The real token-steering setting",
      file: "docs/src/content/docs/reference/frontmatter-full.md",
      first: 2937,
      lines: [
        "    # Enable or disable AWF budget notices, which warn the agent when the run's AI",
        "    # credits or time are nearly spent. Notices are on by default; set to false to",
        "    # turn them off. Steering never changes the provider or model.",
        "    # (optional)",
        "    token-steering: true",
      ],
      mark: [2937, 2938, 2941],
      note: "The full front matter reference documents sandbox.agent.token-steering: AWF budget notices that warn the agent when AI credits or time are nearly spent, on by default.",
      href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/reference/frontmatter-full.md?plain=1#L2937-L2941",
    });
    evb.classList.add("bst-evb");
    const root = h(
      "section",
      { class: "slide bst" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Warn the agent before the hard stop"), h("h2", {}, letters("Budget "), letters("steering", "l-grad"))),
      mon,
      cv,
      meter,
      fly,
      evb,
      h("p", { class: "bst-foot" }, "Illustrative: synthetic run and numbers. Notices are on by default; sandbox.agent.token-steering: false turns them off.")
    );
    const jump = s => {
      root.classList.add("bst-now");
      root.classList.remove("bst-out");
      fadeAt = null;
      quiet = true;
      reset();
      for (let k = 0; k < s; k++) STEPS[k].forEach(([, f]) => f());
      shown = aim;
      draw();
      quiet = false;
      void root.offsetWidth;
      root.classList.remove("bst-now");
      begin(s);
    };
    const flush = () => {
      quiet = true;
      q.forEach(([, f]) => f());
      quiet = false;
      q = [];
    };
    return {
      group: "cost",
      notes:
        "What: An illustrative run with a synthetic conversation, fast-forwarded near its budget. Agents cannot see their budget, so the firewall's API proxy, which prices each model request, appends a short notice after the latest tool result at 80, 90, 95 and 99 percent of the credit or time limit. Here the agent opens its pull request after the second notice.\nWhy: A run cut off without warning loses work; notices after tool results keep the prompt cache hitting.\nWhen: Leave it on, the default. Steering never changes the model or raises the budget.",
      enter(dir) {
        last = 0;
        holdEnd = dir < 0;
        jump(holdEnd ? STEPS.length - 1 : 0);
        if (holdEnd) flush();
      },
      steps: () => [stage, STEPS.length - 1],
      onNext() {
        if (stage < STEPS.length - 1) {
          flush();
          begin(stage + 1);
          return true;
        }
        return false;
      },
      onPrev() {
        if (stage > 0) {
          jump(stage - 1);
          return true;
        }
        return false;
      },
      tick(t) {
        const now = CracktroDeck.now();
        while (q.length && now - tS >= q[0][0]) q.shift()[1]();
        const dt = last ? Math.min(50, t - last) : 16;
        last = t;
        if (shown < aim) {
          shown = Math.min(aim, shown + Math.max(0.03 * dt, ((aim - shown) * dt) / 260));
          draw();
        }
        if (!q.length && done === null) done = now;
        if (stage < STEPS.length - 1 && done !== null && now - done > HOLD[stage]) {
          begin(stage + 1);
          sfx.step(1);
        } else if (stage === STEPS.length - 1 && !holdEnd && done !== null && now - done > HOLD[stage]) {
          // loop: fade the finished run out, then start again from an empty session and an empty budget
          if (fadeAt === null) {
            fadeAt = now;
            root.classList.add("bst-out");
          } else if (now - fadeAt > 700) {
            jump(0);
          }
        }
      },
      el: root,
    };
  },
});
