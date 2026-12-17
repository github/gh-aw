window.CracktroDeck.slide({
  id: "patch-to-pr",
  scope: true,
  build: ({ aw, deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Patch to PR: the create-pull-request state machine; the agent packages a bundle or patch, detection scans it, the safe outputs job checks file policy, names a branch, applies (retrying at the original base), pushes signed commits through GraphQL and opens the PR, falling back to issues when it cannot
    resetIndex();
    const VW = 1800,
      VH = 680;
    // [id, kind (b box, d decision, t terminal), x, y, w, line1, line2, tone]
    const NODES = [
      ["c0", "b", 80, 330, 130, "agent", "commits"],
      ["d1", "d", 240, 330, 150, "changes?", "excluded-files"],
      ["t1", "t", 240, 560, 190, "no changes", "if-no-changes", "o"],
      ["bun", "b", 415, 210, 150, "git bundle", "default"],
      ["am", "b", 415, 450, 150, "format-patch", "patch-format: am"],
      ["det", "d", 595, 330, 150, "threat?", "detection job"],
      ["t2", "t", 595, 560, 170, "✗ stop", "nothing written", "r"],
      ["pol", "d", 790, 330, 150, "files ok?", "protected-files"],
      ["t4", "t", 790, 130, 200, "fallback-to-issue", "→ review issue", "o"],
      ["t5", "t", 790, 560, 200, "✗ blocked", "or max-patch-size", "r"],
      ["br", "b", 960, 330, 140, "branch", "+ hex suffix"],
      ["ap", "d", 1145, 330, 150, "applies?", "am --3way"],
      ["rb", "b", 1145, 520, 150, "retry at", "original base"],
      ["t6", "t", 960, 600, 150, "✗ failed", "to apply", "r"],
      ["sg", "d", 1405, 330, 150, "signed?", "signed-commits"],
      ["gq", "b", 1405, 190, 210, "GraphQL commit", "✓ Verified"],
      ["t7", "t", 1405, 86, 240, "✗ merge · submodule", "no unsigned fallback", "r"],
      ["gp", "b", 1405, 470, 190, "git push", "unsigned"],
      ["pr", "d", 1600, 330, 90, "PR?", ""],
      ["done", "t", 1725, 330, 140, "PR open", "draft · labels", "g"],
      ["t8", "t", 1695, 500, 200, "issue instead", "fallback-as-issue", "o"],
    ];
    const N = Object.fromEntries(NODES.map(([id, k, x, y, w]) => [id, { k, x, y, w, h: id === "t7" ? 52 : k === "d" ? 72 : k === "t" ? 60 : 64 }]));
    const R = id => [N[id].x + N[id].w / 2, N[id].y],
      L = id => [N[id].x - N[id].w / 2, N[id].y],
      T = id => [N[id].x, N[id].y - N[id].h / 2],
      B = id => [N[id].x, N[id].y + N[id].h / 2];
    // [from, to, points, label, lx, ly, anchor]
    const EDGES = [
      ["c0", "d1", [R("c0"), L("d1")]],
      ["d1", "t1", [B("d1"), T("t1")], "none", 250, 450],
      ["d1", "bun", [R("d1"), [327, 330], [327, 210], L("bun")]],
      ["d1", "am", [R("d1"), [327, 330], [327, 450], L("am")]],
      ["bun", "det", [R("bun"), [505, 210], [505, 330], L("det")]],
      ["am", "det", [R("am"), [505, 450], [505, 330], L("det")]],
      ["det", "t2", [B("det"), T("t2")], "flagged", 605, 460],
      ["det", "pol", [R("det"), L("pol")], "clean", 692, 316, "middle"],
      ["pol", "t4", [T("pol"), B("t4")], "fallback", 800, 235],
      ["pol", "t5", [B("pol"), T("t5")], "blocked", 800, 460],
      ["pol", "br", [R("pol"), L("br")]],
      ["br", "ap", [R("br"), L("ap")]],
      ["ap", "rb", [B("ap"), T("rb")], "conflict", 1155, 440],
      ["rb", "t6", [L("rb"), [960, 520], T("t6")]],
      ["rb", "sg", [R("rb"), [1305, 520], [1305, 330], L("sg")]],
      ["ap", "sg", [R("ap"), L("sg")], "re-check", 1262, 316, "middle"],
      ["sg", "gq", [T("sg"), B("gq")], "true", 1395, 265, "end"],
      ["sg", "gp", [B("sg"), T("gp")], "false", 1395, 400, "end"],
      ["gq", "t7", [T("gq"), B("t7")]],
      [
        "gq",
        "gp",
        [
          [1495, 222],
          [1495, 438],
        ],
        "GraphQL error",
        1488,
        428,
        "end",
      ],
      ["gq", "pr", [R("gq"), [1540, 190], [1540, 330], L("pr")]],
      ["gp", "pr", [R("gp"), [1540, 470], [1540, 330], L("pr")]],
      ["pr", "done", [R("pr"), L("done")]],
      ["pr", "t8", [B("pr"), [1600, 470]], "denied", 1610, 420],
    ];
    const PRE = ["c0", "d1", "bun", "det", "pol", "br", "ap", "sg", "gq"];
    // [title, path, result, tone]
    const RUNS = [
      ["Happy path, signed", [...PRE, "pr", "done"], "● PR open · ✓ Verified commits", "g"],
      ["Agent edits a protected file", ["c0", "d1", "am", "det", "pol", "t4"], "→ review issue instead of a PR", "o"],
      ["Base moved, patch conflicts", ["c0", "d1", "bun", "det", "pol", "br", "ap", "rb", "sg", "gq", "pr", "done"], "● PR on the original base", "g"],
      ["Bundle carries a merge commit", [...PRE, "t7"], "✗ refuses an unsigned push", "r"],
      ["GraphQL unavailable", [...PRE, "gp", "pr", "done"], "● PR open · plain git push", "g"],
      ["Actions may not open PRs", [...PRE, "pr", "t8"], "→ fallback issue, compare link", "o"],
    ];
    const pts = p => p.map(([x, y], i) => `${i ? "L" : "M"}${x} ${y}`).join(" ");
    let g = svgElement("defs", {}, ...deckChildren(aw.arrow("cprA", "#6e7681", 6)));
    g = [g, svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(VW), height: "50" })];
    [
      [0, 500, "AGENT · PACKAGE"],
      [500, 690, "DETECT"],
      [690, 1310, "SAFE OUTPUTS · APPLY"],
      [1310, 1800, "PUSH · OPEN"],
    ].forEach(([x0, x1, t]) => {
      g = [g, svgElement("text", { class: "fm-lane-t", x: String((x0 + x1) / 2), y: "33" }, t)];
      if (x0) g = [g, svgElement("line", { class: "fm-div", x1: String(x0), y1: "0", x2: String(x0), y2: String(VH - 20) })];
    });
    EDGES.forEach(([a, b, p, lab, lx, ly, anc]) => {
      g = [g, svgElement("path", { class: "cpr-e", id: "cprE_" + String(a) + "_" + String(b), d: String(pts(p)), "marker-end": "url(#cprA)" })];
      if (lab) g = [g, svgElement("text", { class: "cpr-el", x: String(lx), y: String(ly), "text-anchor": String(anc || "start") }, lab)];
    });
    NODES.forEach(([id, k, x, y, w, a, b, tone]) => {
      const hh = N[id].h;
      const shape =
        k === "d"
          ? svgElement("polygon", {
              points:
                String(x - w / 2) +
                "," +
                String(y) +
                " " +
                String(x - w / 2 + 18) +
                "," +
                String(y - hh / 2) +
                " " +
                String(x + w / 2 - 18) +
                "," +
                String(y - hh / 2) +
                " " +
                String(x + w / 2) +
                "," +
                String(y) +
                " " +
                String(x + w / 2 - 18) +
                "," +
                String(y + hh / 2) +
                " " +
                String(x - w / 2 + 18) +
                "," +
                String(y + hh / 2),
            })
          : svgElement("rect", { x: String(x - w / 2), y: String(y - hh / 2), width: String(w), height: String(hh), rx: String(k === "t" ? 30 : 12) });
      g = [
        g,
        svgElement(
          "g",
          { class: "cpr-n " + String(k) + String(tone ? " " + tone : ""), id: "cprN_" + String(id) },
          ...deckChildren(shape, svgElement("text", { class: "cpr-a", x: String(x), y: String(b ? y - 2 : y + 7) }, a), b ? svgElement("text", { class: "cpr-b", x: String(x), y: String(y + 19) }, b) : "")
        ),
      ];
    });
    g = [g, [svgElement("text", { class: "cpr-k", x: "960", y: "392" }, "preserve-branch-name"), svgElement("text", { class: "cpr-k", x: "960", y: "410" }, "recreate-ref")]];
    g = [g, svgElement("circle", { class: "cpr-dot", r: "9", cx: "-50", cy: "-50", style: "opacity:0" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "cpr-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#79c0ff");
    svg.replaceChildren(...deckChildren(g));
    const nEl = Object.fromEntries(NODES.map(([id]) => [id, svg.querySelector("#cprN_" + id)])),
      eEl = Object.fromEntries(EDGES.map(([a, b]) => [`${a}>${b}`, svg.querySelector(`#cprE_${a}_${b}`)])),
      dot = svg.querySelector(".cpr-dot");
    const runT = h("i", {}),
      runB = h("b", {}),
      runR = h("span", {});
    // Show evidence: the real create-pull-request config behind the file-policy branches, bundled (no fetch) and pinned
    const evb = CracktroDeck.evidence({
      kind: "yaml",
      title: "A real create-pull-request config",
      file: ".github/workflows/cloclo.md",
      first: 49,
      lines: [
        "safe-outputs:",
        "  create-pull-request:",
        "    draft: true",
        '    title-prefix: "[cloclo] "',
        "    labels: [automation, cloclo]",
        "    excluded-files:",
        '      - ".github/workflows/*.lock.yml"',
        "    protected-files: fallback-to-issue",
      ],
      mark: [54, 55, 56],
      note: "excluded-files drops compiled lock files before the patch is built; protected-files: fallback-to-issue turns a protected edit into a review issue instead of a pull request (run 2).",
      href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/cloclo.md?plain=1#L49-L56",
    });
    evb.classList.add("cpr-evb");
    const cap = h("div", { class: "cpr-cap" }, runT, runB, runR);
    const INTRO = 500,
      HOP = 360,
      HOLD = 2600,
      DUR = RUNS.map(([, p]) => INTRO + (p.length - 1) * HOP + HOLD),
      CYC = DUR.reduce((a, b) => a + b, 0);
    let t0 = 0,
      cur = -1,
      reached = -1,
      lenCache = new Map();
    const len = el => {
      if (!lenCache.has(el)) lenCache.set(el, el.getTotalLength());
      return lenCache.get(el);
    };
    const start = i => {
      cur = i;
      reached = -1;
      svg.querySelectorAll(".on, .hit").forEach(x => x.classList.remove("on", "hit"));
      const [title, , result, tone] = RUNS[i];
      runT.textContent = `RUN ${i + 1} / ${RUNS.length}`;
      runB.textContent = title;
      runR.textContent = result;
      runR.className = tone;
      // the protected-file run is where the config decides the outcome: cue the evidence button there
      evb.classList.toggle("cue", i === 1);
      svg.dataset.run = String(i);
      svg.dataset.step = "-1";
      cap.classList.remove("swap");
      void cap.offsetWidth;
      cap.classList.add("swap");
    };
    return {
      group: "data",
      key: "patch-to-pr",
      notes:
        "What: An approximate, illustrative decision diagram of gh-aw's create-pull-request safe output; the six runs are synthetic. The agent only commits locally. Its changes travel as a bundle or patch; detection scans them, then the safe-outputs job checks file policy and size, applies the patch (retrying at the original base on conflict), replays signed commits so they show Verified, and opens the pull request, or an issue if Actions may not. Show evidence (lit during run 2) pauses the diagram over a real, pinned create-pull-request config whose excluded-files and protected-files lines drive those policy branches.\nWhy: Every step between agent and pull request is a checked policy, not agent discretion.\nWhen: Read it when tuning create-pull-request or debugging a missing pull request.",
      enter() {
        t0 = 0;
        cur = -1;
      },
      tick(t) {
        if (!t0) t0 = t;
        let u = (t - t0) % CYC,
          i = 0;
        while (u >= DUR[i]) u -= DUR[i++];
        if (i !== cur) start(i);
        const [, path, , tone] = RUNS[i];
        if (u < INTRO) {
          dot.style.opacity = 0;
          return;
        }
        const k = Math.floor((u - INTRO) / HOP),
          f = ((u - INTRO) % HOP) / HOP;
        const at = Math.min(k, path.length - 1);
        while (reached < at) {
          reached++;
          svg.dataset.step = String(reached);
          const id = path[reached];
          nEl[id].classList.add("on");
          if (reached) eEl[`${path[reached - 1]}>${id}`].classList.add("on");
          if (reached === path.length - 1) {
            nEl[id].classList.add("hit");
            runR.classList.add("on");
            if (tone === "g") sfx.notify(false);
            else if (tone === "r") sfx.bug();
            else sfx.pop(6);
          } else sfx.pop(reached);
        }
        if (k < path.length - 1) {
          const e = eEl[`${path[k]}>${path[k + 1]}`],
            p = e.getPointAtLength(len(e) * (f < 0.5 ? 2 * f * f : 1 - (-2 * f + 2) ** 2 / 2));
          dot.style.opacity = 1;
          dot.setAttribute("cx", p.x);
          dot.setAttribute("cy", p.y);
        } else dot.style.opacity = 0;
      },
      el: h("section", { class: "slide", "--lg": "#79c0ff" }, h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "create-pull-request, decoded"), h("h2", {}, letters("Patch to "), letters("PR", "l-grad"))), cap, svg, evb),
    };
  },
});
