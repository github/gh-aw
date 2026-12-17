window.CracktroDeck.slide({
  id: "work-queue-modeled",
  scope: true,
  build: ({ aw, h, letters, resetIndex, sfx, svgElement }) => {
    // Work queue, modeled: a scenario console on the work queue's compare-and-swap. Two workers read the same head of the
    // refs/heads/work-queue log and both want w1; the up-to-date write lands, the stale one is rejected, replays and claims w2.
    // Then the mutant BrokenCAS skips the base check and the stale write erases w1's Completion: TerminalPersistence fails.
    // The scenario is illustrative; invariant and mutant names are real (specs/work-queue; BrokenCAS is a v3-model mutant in Git history)
    resetIndex();
    const VW = 1800,
      VH = 690;
    const s = svgElement;
    // a local engine sequence, so the deck-wide slideEngines[25] order is unchanged
    const pickWorker = aw.pickEngine(0x7151);
    const engA = pickWorker(),
      engB = pickWorker();
    const at = (el, step) => {
      el.dataset.at = step;
      return el;
    };
    const txt = (x, y, cls, label, extra) => s("text", { x, y, class: cls, ...extra }, label);
    const line = (x1, y1, x2, y2, cls) => s("line", { x1, y1, x2, y2, class: cls });
    const wire = (d, cls, marker) => s("path", { d, class: `wqm-w ${cls}`, "marker-end": `url(#${marker})` });
    const commit = (x, y, id, label, cls) => s("g", { class: `wqm-cm ${cls || ""}` }, s("circle", { cx: x, cy: y, r: 30 }), txt(x, y + 7, "wqm-cid", id), txt(x, y + 62, "wqm-clab", label));
    const panel = (x, y, w, hh, title, sub, cls) => s("g", { class: `wqm-pan ${cls || ""}` }, s("rect", { x, y, width: w, height: hh, rx: 16 }), txt(x + 24, y + 38, "wqm-pt", title), txt(x + 24, y + 66, "wqm-ps", sub));

    const svg = s(
      "svg",
      {
        class: "fm-svg wqm-svg",
        viewBox: `0 0 ${VW} ${VH}`,
        role: "img",
        "aria-label": "Two workers race to write the work queue's git log; compare-and-swap rejects the stale write, and the BrokenCAS mutant that skips the check loses a completed fact",
      },
      s("defs", {}, aw.arrow("wqmB", "#4493f8", 6), aw.arrow("wqmO", "#ffa657", 6))
    );
    const add = (...els) => els.forEach(el => svg.append(el));

    // workers
    const workerA = aw.agent({ id: "wqmA", x: 80, y: 130, w: 190, label: "worker A", engine: engA });
    const workerB = aw.agent({ id: "wqmBw", x: 80, y: 300, w: 190, label: "worker B", engine: engB });
    add(txt(40, 36, "wqm-pt", "WORKERS"), workerA, workerB, txt(50, 196, "wqm-snapl", "read head c1"), at(txt(50, 366, "wqm-snapl", "read head c1"), -3), at(txt(50, 366, "wqm-snapl", "replayed to c2"), 3));

    // real lane: the log on refs/heads/work-queue
    add(panel(330, 0, 1080, 400, "REAL · refs/heads/work-queue", "a write lands only if its base is still the head"));
    const Y = 200,
      CX = [450, 640, 830, 1020, 1210];
    add(line(CX[0] + 30, Y, CX[1] - 30, Y, "wqm-link"));
    add(at(line(CX[1] + 30, Y, CX[2] - 30, Y, "wqm-link"), 1), at(line(CX[2] + 30, Y, CX[3] - 30, Y, "wqm-link"), 3), at(line(CX[3] + 30, Y, CX[4] - 30, Y, "wqm-link"), 3));
    add(commit(CX[0], Y, "c0", "submit w1"), commit(CX[1], Y, "c1", "submit w2"));
    add(at(commit(CX[2], Y, "c2", "claim w1 · A", "cb"), 1), at(commit(CX[3], Y, "c3", "claim w2 · B", "cb"), 3), at(commit(CX[4], Y, "c4", "complete w1 · A", "cb"), 3));
    // the head marker, one per range of steps
    const heads = [
      [CX[1], 0, 0],
      [CX[2], 1, 2],
      [CX[4], 3, 4],
    ].map(([x, from, to]) => {
      const g = s("g", { class: "wqm-head" }, txt(x, Y - 48, "wqm-hl", "HEAD ▾"));
      add(g);
      return [g, from, to];
    });
    // step 1: A's write, based on c1, lands
    add(at(wire(`M290 128 C 500 132 700 132 ${CX[2] - 20} ${Y - 26}`, "cb", "wqmB"), 1), at(txt(540, 116, "wqm-tag cb", "base c1 = head → CAS ✓"), 1));
    // step 2: B's write, also based on c1, is rejected
    add(
      at(wire(`M290 300 C 520 340 680 336 ${CX[2] - 34} 336`, "co", "wqmO"), 2),
      at(s("g", { class: "wqm-ghost" }, s("circle", { cx: CX[2], cy: 336, r: 26 }), txt(CX[2], 343, "wqm-cid co", "✗")), 2),
      at(txt(CX[2] + 42, 330, "wqm-tag co", "claim w1 · B: base c1 ≠ head c2", { "text-anchor": "start" }), 2),
      at(txt(CX[2] + 42, 358, "wqm-tag co", "CAS ✗ stale, rejected", { "text-anchor": "start" }), 2)
    );
    // step 3: B replays c2, sees w1 claimed and claims w2; A completes w1
    add(at(txt(1000, 112, "wqm-tag cb", "B replays c2 → w1 taken → claims w2"), 3));
    add(
      at(
        s(
          "g",
          { class: "wqm-verdict ok" },
          s("rect", { x: 1440, y: 0, width: 360, height: 400, rx: 16 }),
          txt(1466, 40, "wqm-vh", "REAL · OUTCOME"),
          txt(1466, 110, "wqm-vt", "w1: one claim,"),
          txt(1466, 146, "wqm-vt", "completed once"),
          txt(1466, 222, "wqm-vi", "OneOpenClaimPerWork ✓"),
          txt(1466, 256, "wqm-vi", "NoReopenCompleted ✓"),
          txt(1466, 310, "wqm-vs", "the stale write replayed;"),
          txt(1466, 338, "wqm-vs", "nothing was overwritten")
        ),
        3
      ),
      aw.box({
        id: "wqmCas",
        x: 1350,
        y: 52,
        icon: "repo",
        evidence: {
          kind: "markdown",
          title: "One log, serialized by compare-and-swap",
          file: "specs/work-queue/README.md",
          first: 21,
          lines: ["Each action is one ledger commit. Commits are serialized by compare-and-swap", "on `refs/heads/work-queue`, so the interleaving of actions is the log order."],
          mark: [21, 22],
          note: "Every queue action is one commit, and a commit lands only if the branch head is still the base it was computed from.",
          href: "https://github.com/github/gh-aw/blob/cd23057907b20a8525aef8ff4ffddf7ca44190f6/specs/work-queue/README.md?plain=1#L21-L22",
        },
      })
    );

    // mutant lane: BrokenCAS drops the base check
    const M = 550;
    add(
      at(
        s(
          "g",
          { class: "wqm-mut" },
          panel(330, 430, 1080, 260, "MUTANT · BrokenCAS", "the same race with the base check skipped", "bad"),
          line(CX[0] + 30, M, CX[1] - 30, M, "wqm-link"),
          line(CX[1] + 30, M, CX[2] - 30, M, "wqm-link bad"),
          commit(CX[0], M, "c0", "submit w1"),
          commit(CX[1], M, "c1", "submit w2"),
          commit(CX[2], M, "B′", "claim w1 · B (stale)", "co"),
          wire(`M290 336 C 420 470 640 460 ${CX[2] - 26} ${M - 24}`, "co", "wqmO"),
          s(
            "g",
            { class: "wqm-lost" },
            s("rect", { x: 960, y: M - 40, width: 410, height: 80, rx: 12 }),
            txt(1165, M - 6, "wqm-lt", "c2 · c3 · c4"),
            txt(1165, M + 24, "wqm-ls", "overwritten, incl. complete w1"),
            line(1080, M - 13, 1250, M - 13, "wqm-strike")
          ),
          s(
            "g",
            { class: "wqm-verdict bad" },
            s("rect", { x: 1440, y: 430, width: 360, height: 260, rx: 16 }),
            txt(1466, 468, "wqm-vh", "MODEL CHECKER"),
            txt(1466, 522, "wqm-vt", "TerminalPersistence ✗"),
            txt(1466, 566, "wqm-vs", "a committed Completion"),
            txt(1466, 592, "wqm-vs", "must stay durable:"),
            txt(1466, 618, "wqm-vs", "the mutant is caught"),
            txt(1466, 668, "wqm-vm", "mutant of the v3 model")
          ),
          aw.box({
            id: "wqmMut",
            x: 1350,
            y: 474,
            icon: "xCircle",
            evidence: {
              kind: "markdown",
              title: "The mutant that must fail (v3 model)",
              file: "specs/work-queue/README.md",
              first: 1645,
              lines: ["| `BrokenCAS.cfg` | Bypass the branch-version check and overwrite with a stale snapshot; `TerminalPersistence` fails. |"],
              mark: [1645],
              note: "BrokenCAS removes exactly the check this slide shows; the model checker has to report TerminalPersistence failing, or the model has no teeth.",
              href: "https://github.com/github/gh-aw/blob/219e660c534def0401aa4e069c79d7b7cf954146/specs/work-queue/README.md?plain=1#L1645-L1645",
            },
          })
        ),
        4
      )
    );

    const CONSOLE = [
      "Both workers read head c1 and want w1, the oldest Work.",
      "A writes with base c1. The head is still c1, so compare-and-swap accepts it as c2.",
      "B writes with base c1, but the head is now c2: compare-and-swap rejects the stale write.",
      "B replays c2, sees w1 claimed and claims w2 instead; A completes w1. Nothing is overwritten.",
      "Mutant BrokenCAS skips the base check: B's stale write lands and w1's Completion vanishes. The model checker must catch it.",
    ];
    const N = CONSOLE.length - 1;
    const conStep = h("span", { class: "wqm-con-n" }, "");
    const conText = h("span", { class: "wqm-con-t" }, "");
    const con = h("div", { class: "wqm-con" }, h("span", { class: "wqm-ill" }, "ILLUSTRATIVE"), conStep, conText);
    const marked = [...svg.querySelectorAll("[data-at]")].map(el => [el, +el.dataset.at]);
    let step = 0;
    const render = () => {
      for (const [el, a] of marked) el.classList.toggle("on", a < 0 ? step < -a : step >= a);
      for (const [g, from, to] of heads) g.classList.toggle("on", step >= from && step <= to);
      workerA.classList.toggle("on", step !== 2 && step !== 4);
      workerB.classList.toggle("on", step !== 1);
      conStep.textContent = `${step + 1}/${N + 1}`;
      conText.textContent = CONSOLE[step];
    };
    const SFX = [null, () => sfx.pop(2), () => sfx.block(), () => sfx.compile(), () => sfx.bug()];
    render();
    return {
      id: "work-queue-modeled",
      group: "process",
      under: "specs",
      notes:
        "What: An illustrative race on the work queue's git log. Two workers read head c1 and both want w1. A's write, based on c1, lands as c2; B's write, also based on c1, is rejected because the head moved. B replays c2, sees w1 taken and claims w2. Then the mutant BrokenCAS, from the earlier v3 model, skips the base check: B's stale write overwrites c2 to c4, w1's Completion disappears, and the model checker reports TerminalPersistence failing.\nWhy: Compare-and-swap on one branch lets many workflow runs share a queue without a server, and a mutant proves the model would notice if that check went missing.\nWhen: Use it when agents coordinate through Git; pair the protocol with mutants that must fail.",
      enter(dir) {
        step = dir < 0 ? N : 0;
        render();
      },
      steps() {
        return [step, N];
      },
      onNext() {
        if (step >= N) return false;
        step++;
        render();
        SFX[step]();
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        step--;
        render();
        return true;
      },
      still() {
        step = N;
        render();
      },
      describe(k) {
        return CONSOLE[Math.max(0, Math.min(N, k))];
      },
      el: h(
        "section",
        { class: "slide wqm" },
        h(
          "div",
          { class: "slide-head" },
          h("div", { class: "kicker" }, "Compare-and-swap on one branch, and the mutant that proves it matters"),
          h("h2", {}, letters("Two workers, one git log:"), h("br"), letters("only the up-to-date claim can win", "l-grad"))
        ),
        svg,
        con
      ),
    };
  },
});
