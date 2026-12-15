window.CracktroDeck.slide({
  id: "imports-and-reuse",
  scope: true,
  build: ({ aw, h, letters, resetIndex, sfx }) => {
    // Imports & reuse: compose workflows from shared parts; review once, reuse everywhere. Packets carry three reviewed shared parts through gh aw compile into five synthetic workflows, filling each one's declared imports; a new workflow is three import lines that reuse the same parts with its own with: inputs; one reviewed edit reaches all six importers, whose locks stay stale until recompiled
    resetIndex();
    // [file, frontmatter line (step < 3), frontmatter line after the edit]
    const COMPS = [
      ["shared/safe-outputs.md", "add-comment: { max: 1 }", "add-comment: { hide-older-comments: true }"],
      ["shared/network.md", "network: { allowed: [defaults, go] }"],
      ["shared/mcp/serena.md", "import-schema: { languages: array }"],
    ];
    const CY = [75, 270, 465];
    // [workflow, imports as [part index, chip label, has with: inputs], lock hash]; the last row is the new workflow
    const WFS = [
      [
        "triage.md",
        [
          [0, "safe-outputs"],
          [1, "network"],
        ],
        "3f9a",
      ],
      [
        "docs-healer.md",
        [
          [0, "safe-outputs"],
          [1, "network"],
        ],
        "b71c",
      ],
      ["release-notes.md", [[0, "safe-outputs"]], "08de"],
      [
        "dep-audit.md",
        [
          [0, "safe-outputs"],
          [1, "network"],
          [2, "serena · go", 1],
        ],
        "e45b",
      ],
      ["weekly-digest.md", [[0, "safe-outputs"]], "5ac2"],
      [
        "py-lint.md",
        [
          [0, "safe-outputs"],
          [1, "network"],
          [2, "serena · python", 1],
        ],
        "9d21",
      ],
    ];
    const N = WFS.length - 1;
    const WX = 940,
      WY = i => 40 + i * 92,
      GATE = 720;
    const RULES = ["tools · deep merge", "network · union", "safe-outputs · once each", "mcp-servers · first wins", "with: · typed inputs", "owner/repo/…@ref · pinned", "hash covers imports"];
    const RULES_ON = [[], [0, 1, 2, 3], [4], [6]];
    const LOGS = [
      ["3 shared parts · no on: · each reviewed once", ""],
      ["5 workflows composed from 3 parts · 9 imports, 0 copies", ""],
      ["py-lint.md: 3 import lines · serena reused with languages: [python]", ""],
      ["1 reviewed edit reaches 6 workflows · locks stale until recompiled", "Who keeps them current?"],
    ];
    const LAST = 3;

    const comps = COMPS.map(([name, line], i) => {
      const code = h("code", {}, line);
      const stamp = h("span", { class: "imp-st" }, "✓ REVIEWED");
      const c = h("div", { class: "imp-c", "--i": i, style: { top: `${CY[i] - 75}px` } }, h("div", {}, h("b", {}, name), stamp), h("small", {}, "no on: · never compiled alone"), code);
      c.code = code;
      c.stamp = stamp;
      return c;
    });
    const rows = WFS.map(([name, imps], i) => {
      const lk = h("span", { class: "imp-lk" }, "not compiled");
      const chips = imps.map(([, label, w]) => h("span", { class: w ? "w" : "" }, label));
      const r = h("div", { class: `imp-w${i === N ? " imp-new" : ""}`, "--i": i, style: { top: `${WY(i) - 38}px` } }, h("b", {}, name), h("p", {}, chips), lk);
      r.lk = lk;
      r.chips = chips;
      return r;
    });

    const NS = "http://www.w3.org/2000/svg";
    const svgEl = (tag, attrs) => {
      const e = document.createElementNS(NS, tag);
      for (const k in attrs) e.setAttribute(k, attrs[k]);
      return e;
    };
    const svg = svgEl("svg", { class: "imp-svg", viewBox: "0 0 1700 600", width: 1700, height: 600 });
    const curve = (y1, y2) => `M460 ${y1} C ${GATE} ${y1} ${GATE} ${y2} ${WX} ${y2}`;
    const wires = [];
    WFS.forEach(([, imps], j) => imps.forEach(([k], n) => wires.push({ k, j, n, p: svg.appendChild(svgEl("path", { class: "imp-wire", d: curve(CY[k], WY(j)) })) })));
    svg.appendChild(svgEl("line", { class: "imp-gate", x1: GATE, y1: 0, x2: GATE, y2: 548 }));
    const dots = svg.appendChild(svgEl("g", {}));
    const gateTag = h("div", { class: "imp-gt" }, h("b", {}, "gh aw compile"), h("span", {}, "merge by field rule · hash into the lock"));

    const log = h("div", { class: "imp-log" }, h("b", {}, ""), h("i", {}, ""));
    const rules = RULES.map(r => h("span", {}, r));
    const el = h(
      "section",
      { class: "slide imp", role: "img" },
      h(
        "div",
        { class: "slide-head" },
        h("div", { class: "kicker" }, "Imports & reuse · composition", h("span", { class: "imp-tag" }, "ILLUSTRATIVE · SYNTHETIC WORKFLOWS")),
        h("h2", { class: "imp-h" }, h("span", { class: "line" }, letters("Compose workflows from shared parts: ")), h("br"), h("span", { class: "line" }, letters("review once, ", ""), letters("reuse everywhere", "l-grad")))
      ),
      h("div", { class: "imp-body" }, svg, gateTag, comps, rows),
      log,
      h("div", { class: "imp-rules" }, h("small", {}, "How parts compose"), rules)
    );
    const ARIA = [
      "Three shared parts without triggers, each marked reviewed; five workflows declare which parts they import and are not yet compiled.",
      "Compilation fills each workflow with the reviewed parts it imports: nine imports, no copies, each lock with its own hash.",
      "A new workflow, py-lint.md, is three import lines; it reuses serena.md with languages python where dep-audit.md uses go.",
      "One reviewed edit to shared/safe-outputs.md reaches all six importing workflows; their locks stay stale until recompiled.",
    ];

    let step = 0,
      t0 = 0,
      packets = [];
    const setLock = (r, st, hash) => {
      r.dataset.st = st;
      r.lk.textContent = st === "ok" ? `✓ sha256:${hash}…` : st === "stale" ? "⟳ STALE · recompile" : "not compiled";
    };
    const composedAt = j => (j === N ? 2 : 1);
    // final state of a step, with no packets in flight
    const draw = st => {
      el.dataset.step = st;
      comps.forEach((c, i) => {
        const edited = st >= 3 && i === 0;
        c.classList.toggle("edited", edited);
        c.code.textContent = edited ? COMPS[0][2] : COMPS[i][1];
        c.stamp.textContent = edited ? "✎ RE-REVIEWED" : "✓ REVIEWED";
      });
      rows.forEach((r, j) => {
        const on = st >= composedAt(j);
        r.classList.toggle("show", j < N || st >= 2);
        r.chips.forEach(c => c.classList.toggle("on", on));
        setLock(r, !on ? "none" : st === 3 ? "stale" : "ok", WFS[j][2]);
      });
      el.classList.toggle("imp-with", st === 2);
      wires.forEach(w => w.p.setAttribute("class", `imp-wire${w.j === N && st < 2 ? " off" : ""}${st >= composedAt(w.j) ? " on" : ""}${st === 3 && w.k === 0 ? " stale" : ""}`));
      rules.forEach((r, i) => r.classList.toggle("on", RULES_ON[st].includes(i)));
      log.firstChild.textContent = LOGS[st][0];
      log.lastChild.textContent = LOGS[st][1];
      el.setAttribute("aria-label", ARIA[st]);
    };
    const clear = () => {
      packets = [];
      dots.textContent = "";
    };
    const packet = (path, at, cls, arrive) => {
      const c = dots.appendChild(svgEl("circle", { r: 9, class: `imp-pk ${cls}`, cx: -50, cy: -50 }));
      packets.push({ path, at, dur: 1100, c, arrive, len: path.getTotalLength(), done: false });
    };
    // a part lands in a workflow: its wire lights, its chip fills, and the last import seals the lock
    const land = (w, i) => {
      w.p.setAttribute("class", "imp-wire on");
      rows[w.j].chips[w.n].classList.add("on");
      if (w.n === WFS[w.j][1].length - 1) setLock(rows[w.j], "ok", WFS[w.j][2]);
      sfx.pop(i % 8);
    };
    // animate the transition into step st: show the previous state, then let packets deliver the new one
    const play = st => {
      clear();
      draw(st - 1);
      el.dataset.step = st;
      log.firstChild.textContent = LOGS[st][0];
      log.lastChild.textContent = "";
      rules.forEach((r, i) => r.classList.toggle("on", RULES_ON[st].includes(i)));
      if (st === 1) {
        sfx.compile();
        wires.filter(w => w.j < N).forEach((w, i) => packet(w.p, 150 + w.j * 260 + w.k * 90, "", () => land(w, i)));
      } else if (st === 2) {
        rows[N].classList.add("show");
        el.classList.add("imp-with");
        wires
          .filter(w => w.j === N)
          .forEach((w, i) => {
            w.p.setAttribute("class", "imp-wire");
            packet(w.p, 350 + i * 220, w.k === 2 ? "alt" : "", () => land(w, i + 3));
          });
      } else if (st === 3) {
        comps[0].classList.add("edited");
        comps[0].code.textContent = COMPS[0][2];
        comps[0].stamp.textContent = "✎ RE-REVIEWED";
        sfx.review();
        wires
          .filter(w => w.k === 0)
          .forEach((w, i) =>
            packet(w.p, 700 + i * 160, "stale", () => {
              w.p.setAttribute("class", "imp-wire on stale");
              setLock(rows[w.j], "stale");
              sfx.key(0.6);
            })
          );
      }
      t0 = -1;
    };
    const finish = () => {
      clear();
      t0 = 0;
      draw(step);
      if (step === LAST) log.lastChild.textContent = LOGS[LAST][1];
    };
    const go = (st, animate) => {
      step = st;
      if (animate && st > 0 && !CracktroDeck.reducedMotion()) play(st);
      else finish();
    };
    return {
      group: "engineering",
      evidence: {
        kind: "issue",
        title: "Real imports with inputs",
        file: "Issue #27191 · [doc-healer] DDUw improvement: spec-librarian fix PRs (Copilot) omit issue references,…",
        outcome: "Fixed by Copilot · PR #27192 merged",
        first: 9,
        lines: [
          "DDUw's step 1c then:",
          '1. Finds #27110 as a "closed as completed" documentation issue.',
          "2. Searches for a `[docs]`-labeled PR referencing it — not found.",
          "3. Searches for any merged PR with `closes #27110` / `fixes #27110` / `resolves #27110` — not found (Copilot's PR didn't include this).",
          '4. Proceeds to "normal Step 2 flow" — reads `pkg/constants/README.md`, confirms the 6 constants are now documented.',
          "5. Correctly skips the issue, but only after unnecessary file reads.",
          "",
          "This pattern repeated for multiple spec-librarian issues this week:",
        ],
        mark: [10],
        note: "Daily Documentation Healer opened this issue; Copilot fixed it in a merged pull request (#27192).",
        href: "https://github.com/github/gh-aw/issues/27191",
        source: {
          kind: "yaml",
          file: ".github/workflows/daily-doc-healer.md",
          first: 16,
          lines: ["imports:", "- shared/pr-safe-output-defaults.md", "- uses: shared/daily-audit-base.md", "  with:", "    expires: 3d", '    title-prefix: "[doc-healer] "', "- shared/otlp.md", "- shared/reporting.md"],
          mark: [17, 18, 19],
          note: "Shared components are imported by path, and daily-audit-base.md takes with: inputs; the compiler merges them into this workflow.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-doc-healer.md?plain=1#L16-L23",
        },
      },
      id: "imports-and-reuse",
      key: "imports",
      notes:
        "What: An illustrative example with synthetic workflows and hashes. A Markdown file without an on: trigger is a shared part: validated, never compiled alone. A workflow is composed by listing the parts it imports: by path, with typed with: inputs, or from another repository at a pinned ref. Compiling merges each field by its own rule (tools deep-merge, network unions, safe outputs once each, the first MCP server wins) into the workflow's lock, and the lock's hash covers every import. A new workflow can be a few import lines that reuse the same parts with its own inputs. Editing a part reaches every importer at its next compile; until then their locks are stale.\nWhy: Composition replaces copy-paste: safe outputs, network rules and tools are reviewed once and reused everywhere, so a fix lands in one file instead of many.\nWhen: Extract a part once two workflows need the same setup; give it an import-schema when callers need variations; recompile importers after changing it.",
      enter(dir) {
        go(dir < 0 ? LAST : 0, false);
      },
      steps: () => [step, LAST],
      onNext() {
        if (t0) {
          finish();
          return true;
        }
        if (step >= LAST) return false;
        go(step + 1, true);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        go(step - 1, false);
        return true;
      },
      still() {
        go(LAST, false);
      },
      tick(t) {
        if (!t0) return;
        if (t0 < 0) t0 = t;
        const e = t - t0;
        let live = 0;
        for (const k of packets) {
          if (k.done) continue;
          const u = (e - k.at) / k.dur;
          if (u < 0) {
            live++;
            continue;
          }
          if (u >= 1) {
            k.done = true;
            k.c.remove();
            k.arrive();
            continue;
          }
          live++;
          const pt = k.path.getPointAtLength(k.len * aw.ease(u));
          k.c.setAttribute("cx", pt.x);
          k.c.setAttribute("cy", pt.y);
        }
        if (!live) {
          finish();
          if (step === LAST) sfx.notify(false);
        }
      },
      el,
    };
  },
});
