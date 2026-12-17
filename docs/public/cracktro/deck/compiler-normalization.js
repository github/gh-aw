window.CracktroDeck.slide({
  id: "compiler-normalization",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // Compiler normalization: agent-written workflow markdown with unsafe patterns, rewritten by gh aw compile into a hardened lock file
    resetIndex();
    const TOP = 296,
      ROW = 23,
      PAD = 44 + 12;
    const MD = [
      "---",
      "on:",
      "  issues:",
      "    types: [opened]",
      "permissions:",
      "  contents: write",
      "steps:",
      "  - uses: actions/checkout@v4",
      "    with:",
      "      persist-credentials: false",
      '  - run: echo "Title ${{ github.event.issue.title }}"',
      "jobs:",
      "  notify:",
      "    needs: agent",
      "    if: always()",
      "    runs-on: ubuntu-latest",
      "---",
      "Triage issue #${{ github.event.issue.number }}:",
      "${{ github.event.issue.title }}",
    ];
    const LOCK = [
      "jobs:",
      "  activation:",
      "    steps:",
      "      - name: Create prompt",
      "        env:",
      "          GH_AW_GITHUB_EVENT_ISSUE_TITLE: ${{ github.event.issue.title }}",
      "  agent:",
      "    steps:",
      "      - uses: actions/checkout@11d5960",
      "        with:",
      "          persist-credentials: false",
      "      - env:",
      "          GH_AW_GITHUB_EVENT_ISSUE_TITLE: ${{ github.event.issue.title }}",
      '        run: echo "Title $GH_AW_GITHUB_EVENT_ISSUE_TITLE"',
      "  notify:",
      "    needs: [agent, detection]",
      "    if: \"${{ needs.detection.result == 'success'",
      "      && needs.detection.outputs.detection_success == 'true'",
      '      && (always()) }}"',
    ];
    // each rewrite: unsafe lines in the markdown → normalized lines in the lock file; sub names the gh aw lint rule that flags the draft
    const FIXES = [
      { md: [7], lock: [8], title: "Tag → commit SHA", sub: "action-pin · CTR-002" },
      { md: [10], lock: [12, 13], title: "${{ }} in run → env var", sub: "template-injection · CTR-006" },
      { md: [17, 18], lock: [5], title: "${{ }} in prompt → data", sub: "compiler binding · no lint rule" },
      { md: [13, 14], lock: [15, 16, 17, 18], title: "always() → detection gate", sub: "custom-job-detection · CTR-005" },
      // not rewritten: the compiler rejects write permissions on the agent job
      { md: [5], lock: [], reject: true, title: "contents: write → rejected", sub: "compile error · use safe-outputs" },
    ];
    const tint = (s, prose) => {
      if (s === "---") return h("span", { class: "ch-c" }, s);
      if (prose) return h("span", { class: "ch-p" }, s);
      const m = s.match(/^(\s*(?:- )?)([\w-]+)(:)(.*)$/);
      return m ? [m[1], h("span", { class: "ch-k" }, m[2]), m[3], h("span", { class: "ch-v" }, m[4])] : h("span", { class: "ch-v" }, s);
    };
    const mark = (lines, side) =>
      FIXES.forEach((f, i) =>
        f[side].forEach((n, j) => {
          lines[n].classList.add(side === "md" ? "bad" : "fix");
          lines[n].dataset.k = i;
          if (!j) lines[n].append(h("i", { class: "nz-m" }, (side === "md" ? "⚠ " : "✓ ") + String(i + 1).padStart(2, "0")));
        })
      );
    const mdLines = MD.map((s, i) => h("div", { class: "nz-l" }, tint(s, i > 16)));
    const lockLines = LOCK.map(s => h("div", { class: "nz-l" }, tint(s)));
    mark(mdLines, "md");
    mark(lockLines, "lock");
    const chips = FIXES.map((f, i) => h("div", { class: "nz-chip" + (f.reject ? " rej" : ""), "--i": i }, h("i", {}, (f.reject ? "✗ " : "") + String(i + 1).padStart(2, "0")), h("b", {}, f.title), h("span", {}, f.sub)));
    const rej = h("div", { class: "nz-rej", style: { top: `${TOP + PAD + 5 * ROW - 20}px` } }, h("b", {}, "✗ REJECTED"), h("span", {}, "use safe-outputs"));
    const wire = document.createElementNS("http://www.w3.org/2000/svg", "path");
    const dots = [0, 1].map(() => document.createElementNS("http://www.w3.org/2000/svg", "circle"));
    dots.forEach(d => d.setAttribute("r", "6"));
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "nz-wire");
    svg.setAttribute("viewBox", "0 0 1920 1080");
    svg.append(wire, ...dots);
    const y = n => TOP + PAD + n * ROW + ROW / 2;
    const X1 = 780,
      X2 = 1010;
    const REVEAL = 1.6,
      GAP = 2.4,
      HOT = 2.6;
    let t0,
      offset = 0,
      seen = 0,
      held = false,
      hot = -2;
    const focus = k => {
      if (k === hot) return;
      hot = k;
      [...mdLines, ...lockLines].forEach(l => l.classList.toggle("hot", l.dataset.k === String(k)));
      chips.forEach((c, i) => c.classList.toggle("hot", i === k));
      rej.classList.toggle("hot", !!FIXES[k]?.reject);
      svg.classList.toggle("on", k >= 0 && !FIXES[k].reject);
      if (k < 0 || FIXES[k].reject) return;
      const a = y(FIXES[k].md[0]),
        b = y(FIXES[k].lock[0]);
      wire.setAttribute("d", `M${X1},${a} C${X1 + 120},${a} ${X2 - 120},${b} ${X2},${b}`);
      dots[0].setAttribute("cx", X1);
      dots[0].setAttribute("cy", a);
      dots[1].setAttribute("cx", X2);
      dots[1].setAttribute("cy", b);
      svg.classList.remove("run");
      void svg.getBoundingClientRect();
      svg.classList.add("run");
    };
    const fix = (k, on) => {
      [...mdLines, ...lockLines].forEach(l => l.dataset.k === String(k) && l.classList.toggle("on", on));
      chips[k].classList.toggle("on", on);
      if (FIXES[k].reject) rej.classList.toggle("on", on);
    };
    const reveal = (n, quiet = false) => {
      while (seen < n) {
        fix(seen, true);
        if (!quiet) sfx.pop(FIXES[seen].reject ? 0 : seen * 2 + 4);
        seen++;
      }
      focus(seen - 1);
    };
    return {
      group: "security",
      under: "supply-chain",
      notes:
        "What: A synthetic workflow as a coding agent might write it, beside an excerpt of what gh aw compile emits. gh aw lint flags three rules in the draft: action-pin, template-injection and custom-job-detection. The compiler pins the action to a commit SHA (shortened here), binds the issue title as environment data in the shell and the prompt, and gates the custom job on threat detection. contents: write is not rewritten: compilation fails and points to safe outputs.\nWhy: Agents copy common but unsafe patterns. Lint names them and the compiler fixes or blocks them, so the lock file passes lint and actionlint.\nWhen: Let agents draft workflows, run gh aw lint, then review the lock file diff.",
      enter(dir) {
        t0 = undefined;
        offset = 0;
        seen = 0;
        held = dir < 0;
        hot = -2;
        FIXES.forEach((_, k) => fix(k, false));
        reveal(held ? FIXES.length : 0, true);
      },
      steps: () => [seen, FIXES.length],
      onNext() {
        if (seen >= FIXES.length) return false;
        t0 = undefined;
        offset = REVEAL + seen * GAP;
        reveal(seen + 1);
        return true;
      },
      onPrev() {
        if (!seen) return false;
        held = true;
        fix(--seen, false);
        focus(seen - 1);
        return true;
      },
      tick(t) {
        if (held) return;
        t0 ??= t;
        const e = offset + (t - t0) / 1000;
        const n = Math.max(0, Math.min(FIXES.length, Math.floor((e - REVEAL) / GAP) + 1));
        if (n > seen) reveal(n);
        const done = REVEAL + FIXES.length * GAP;
        if (seen === FIXES.length && e >= done) focus(Math.floor((e - done) / HOT) % FIXES.length);
      },
      el: h(
        "section",
        { class: "slide nz" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Agent-written, compiler-hardened"), h("h2", {}, letters("Compiler "), letters("normalization", "l-grad"))),
        h("div", { class: "nz-file md", "--c": "#ffa657", "--i": 0 }, h("div", { class: "cm-tab" }, "triage.md", h("span", { class: "sv" }, "AGENT-WRITTEN · LINT ✗ 3")), h("div", { class: "nz-code" }, mdLines)),
        h("div", { class: "nz-cmd" }, h("span", {}, h("b", {}, "$"), " gh aw compile"), h("em", {}, "→")),
        h("div", { class: "nz-file lock", "--c": "#79c0ff", "--i": 1 }, h("div", { class: "cm-tab" }, "triage.lock.yml", h("span", { class: "sv" }, "EXCERPT · LINT ✓ CLEAN")), h("div", { class: "nz-code" }, lockLines)),
        svg,
        rej,
        h("div", { class: "nz-chips" }, chips)
      ),
    };
  },
});
