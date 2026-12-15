window.CracktroDeck.slide({
  id: "workflows-evolve",
  scope: true,
  build: ({ deckChildren, h, resetIndex, sfx, svgElement }) => {
    // Workflows evolve. Runs select.: go-fan grows from a prompt to a workflow, then mutates through audited runs (guide style, biology metaphor, measured git history; main line after Turn Intent to Workflows)
    resetIndex();
    const GENES = [
      ["deps", "any", "recent first"],
      ["strict", "false", "true"],
      ["imports", "reporting", "go-source-analysis"],
      ["cache", "implicit", "state.json"],
      ["output", "discussion", "issue"],
      ["network", "required", "fallback"],
      ["experiment", "\u2014", "A/B + graders"],
      ["model", "default", "router/economy"],
    ];
    const genes = GENES.map(([k, a]) => {
      const v = h("span", { class: "v" }, a);
      return { el: h("div", {}, h("span", { class: "k" }, k + ": "), v), v };
    });
    const MUT = [
      ["Dec 2025", "Selection", "Review recently updated deps first"],
      ["Dec 2025", "Immunity", "Strict mode and firewall"],
      ["Apr 2026", "Gene transfer", "Shared Go analysis import"],
      ["May 2026", "Repair", "Explicit cache path, no false alerts"],
      ["May 2026", "Mutation", "Report as an issue, not a discussion"],
      ["Aug 2026", "Adaptation", "Fall back when network tools are blocked"],
      ["Oct 2026", "Variants", "A/B experiment, graders and an eval"],
      ["Nov 2026", "Metabolism", "Economy model routing"],
    ];
    const rows = MUT.map(([d, b, s], i) => h("div", { class: "gd-box gde-row", style: { top: `${64 + i * 64}px` } }, h("time", {}, d), h("b", {}, b.toUpperCase()), h("span", {}, s)));
    const RING = [
      ["Run", "environment", 1465, 100],
      ["Audit", "fitness", 1569, 290],
      ["Mutate", "edit \u00b7 compile", 1361, 290],
    ];
    const nodes = RING.map(([a, b, x, y]) => h("div", { class: "gd-box gde-node", style: { left: `${x - 85}px`, top: `${y - 31}px` } }, a, h("span", {}, b.toUpperCase())));
    const genNo = h("b", {}, "G1"),
      genLab = h("span", {}, "generation"),
      mid = h("div", { class: "gde-mid" }, genNo, genLab);
    const board = h(
      "div",
      { class: "gd-board" },
      h("div", { class: "gd-lab", style: { left: "40px", top: "26px" } }, "G0 \u00b7 prompt"),
      h("div", { class: "gd-box gde-cell" }, h("q", {}, "Every weekday, review one Go dependency and suggest improvements.")),
      h("div", { class: "gd-lab", style: { left: "40px", top: "228px" } }, "G1 \u2192 genome \u00b7 go-fan.md"),
      h(
        "div",
        { class: "gd-box gde-gen" },
        genes.map(g => g.el)
      ),
      h("div", { class: "gd-lab", style: { left: "470px", top: "26px" } }, "Lineage \u00b7 8 of 42 commits"),
      rows,
      h("div", { class: "gd-lab", style: { left: "1276px", top: "26px" } }, "Selection"),
      nodes,
      mid,
      h("div", { class: "gd-lab", style: { left: "1276px", top: "382px" } }, "Fitness today"),
      h(
        "div",
        { class: "gd-box gde-fit" },
        h("div", {}, h("b", {}, "graders"), " steps \u00b7 tool failures"),
        h("div", {}, h("b", {}, "eval"), " review completeness"),
        h("div", {}, h("b", {}, "A/B"), " control vs candidate"),
        h("div", {}, h("b", {}, "min"), " 20 runs per variant")
      )
    );
    board
      .querySelector(".gde-cell")
      .prepend(
        ...deckChildren(
          svgElement(
            "svg",
            { viewBox: "0 0 86 86" },
            svgElement("ellipse", { cx: "43", cy: "43", rx: "38", ry: "34", fill: "#0d2a52", stroke: "#4493f8", "stroke-width": "3" }),
            svgElement("circle", { cx: "50", cy: "38", r: "12", fill: "#4493f8", opacity: ".85" }),
            svgElement("circle", { cx: "24", cy: "52", r: "4", fill: "#79c0ff" }),
            svgElement("circle", { cx: "34", cy: "64", r: "3", fill: "#79c0ff" }),
            svgElement("circle", { cx: "62", cy: "62", r: "3.5", fill: "#79c0ff" })
          )
        )
      );
    board.prepend(
      ...deckChildren(
        svgElement(
          "svg",
          { viewBox: "0 0 1700 600" },
          svgElement("line", { x1: "452", y1: "91", x2: "452", y2: "539", class: "gd-wire" }),
          svgElement("circle", { cx: "1465", cy: "230", r: "120", class: "gd-wire" }),
          svgElement("g", { class: "gde-spin" }, svgElement("circle", { cx: "1465", cy: "110", r: "11", class: "gdl-dot" }))
        )
      )
    );
    const spin = board.querySelector(".gde-spin");
    const PH = 760,
      HOLD = 3400;
    let t0 = 0,
      last = 0,
      k = -1,
      turn = 0,
      still = false;
    const reset = () => {
      k = -1;
      rows.forEach(r => r.classList.remove("on", "done"));
      genes.forEach((g, i) => {
        g.el.classList.remove("mut", "now");
        g.v.textContent = GENES[i][1];
      });
      nodes.forEach(n => n.classList.remove("on"));
      mid.classList.remove("ok");
      genNo.textContent = "G1";
      genLab.textContent = "generation";
    };
    // cumulative state for step n (generation n/3, phase n%3), so a stalled frame that skips steps still lands complete
    const show = n => {
      const gen = Math.floor(n / 3),
        ph = n % 3;
      genes.forEach((g, i) => {
        const mut = i < gen || (i === gen && ph === 2),
          v = GENES[i][mut ? 2 : 1];
        if (g.v.textContent !== v) g.v.textContent = v;
        g.el.classList.toggle("mut", mut);
        g.el.classList.toggle("now", i === gen && ph === 2);
      });
      rows.forEach((r, i) => {
        r.classList.toggle("done", i < gen || (i === gen && ph === 2));
        r.classList.toggle("on", i === gen && ph < 2);
      });
      nodes.forEach((x, i) => x.classList.toggle("on", i === ph));
      genNo.textContent = `G${gen + 1}`;
      // advance the ring forward to the phase node, never more than one full turn
      turn += ((n - k - 1) % 3) + 1;
      spin.style.transition = "";
      spin.style.transform = `rotate(${turn * 120 - 120}deg)`;
      k = n;
    };
    return {
      group: "platform",
      evidence: {
        kind: "issue",
        title: "Real evals and an A/B experiment",
        file: "Issue #35160 · [go-fan] Go Module Review: google/jsonschema-go",
        outcome: "Fixed by Copilot · PR #35217 merged",
        first: 21,
        lines: [
          "- `eb36139` (2025-12-11) — `PropertyOrder` added; `For` populates it automatically from struct field order.",
          "- `5c63758` (2025-12-05) — `ApplyDefaults` no longer supported on structs.",
          "",
          "#### Best Practices Observed in the Library",
          "- Use `jsonschema:` tag for descriptions — required for LLM-friendly tool schemas.",
          "- For custom JSON-shape Go types, prefer `ForOptions.TypeSchemas` over post-hoc mutation of the result schema.",
          "- For complex schemas with `$ref`, call `Resolve()` once and then `Validate()` repeatedly — the resolved form caches `$ref` lookups.",
          "- `PropertyOrder` is now intrinsic to struct-inferred schemas; do not rely on map ordering elsewhere.",
        ],
        mark: [21],
        note: "Go Fan opened this issue; Copilot fixed it in a merged pull request (#35217).",
        href: "https://github.com/github/gh-aw/issues/35160",
        source: {
          kind: "yaml",
          file: ".github/workflows/go-fan.md",
          first: 43,
          lines: [
            "evals:",
            "  - id: module_review_completeness",
            '    question: "Did the agent produce a complete module review — covering the module\'s overview, current project usage, research findings, and at least one improvement opportunity — saved to scratchpad/mods/<module>.md, plus a matching issue?"',
            "",
            "experiments:",
            "  prompt_tightening_v1:",
            "    variants: [control, candidate]",
          ],
          mark: [44, 47, 49],
          note: "Go Fan grades each run with an eval question and splits runs between control and candidate prompt variants, so measured runs pick the next edit.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/go-fan.md?plain=1#L43-L49",
        },
      },
      id: "workflows-evolve",
      experimental: "experiments \u00b7 graders",
      notes:
        "What: Go Fan, a daily workflow that reviews one Go dependency, began as a prompt, became a small Markdown workflow in Nov 2025, and changed through 42 commits by 17 Nov 2026; eight are shown. The prompt wording and the loop are an illustrative simplification.\nWhy: The first version only has to run. Each run is a fitness test: audits, graders and evals show what failed or cost too much, and a small Markdown edit fixes it.\nWhen: Ship a simple workflow early, then let audits of real runs choose the next change.",
      enter() {
        t0 = last = 0;
        turn = 0;
        still = false;
        spin.style.transition = "none";
        spin.style.transform = "rotate(0deg)";
        reset();
      },
      tick(t) {
        // animations off: the final generation at once
        if (CracktroDeck.reducedMotion()) {
          if (!still) {
            still = true;
            show(MUT.length * 3 - 1);
            spin.style.transition = "none";
            nodes.forEach(x => x.classList.remove("on"));
            mid.classList.add("ok");
            genNo.textContent = "today";
            genLab.textContent = "still evolving";
          }
          return;
        }
        if (still) {
          still = false;
          t0 = 0;
          reset();
        }
        if (!t0) t0 = t + 1000;
        if (t - last < 110) return;
        last = t;
        const e = t - t0;
        if (e < 0) return;
        const n = Math.floor(e / PH);
        if (n === k) return;
        const gen = Math.floor(n / 3),
          ph = n % 3;
        if (gen >= MUT.length) {
          if (e < MUT.length * 3 * PH + HOLD) {
            if (k < MUT.length * 3) {
              if (k < MUT.length * 3 - 1) show(MUT.length * 3 - 1);
              nodes.forEach(x => x.classList.remove("on"));
              mid.classList.add("ok");
              genNo.textContent = "today";
              genLab.textContent = "still evolving";
              sfx.compile();
            }
            k = n;
            return;
          }
          t0 = t + 600;
          reset();
          return;
        }
        show(n);
        if (ph === 0) sfx.pop(gen % 5);
        else if (ph === 1) sfx.step();
        else sfx.review();
      },
      el: h(
        "section",
        { class: "slide gd gde" },
        h(
          "div",
          { class: "gd-head" },
          h("div", { class: "kicker" }, "Go Fan \u00b7 evolving an agentic workflow"),
          h("h2", {}, "Workflows evolve. ", h("em", {}, "Runs select.")),
          h("p", {}, "A prompt is the first cell, the first workflow a simple organism. Every run is a fitness test; every audit finding becomes a small mutation to the Markdown.")
        ),
        board,
        h("div", { class: "gd-cap" }, "MEASURED · go-fan.md git history 29 Nov 2025\u201317 Nov 2026 (8 of 42 commits) · snapshot 2 Dec 2026 · prompt and loop illustrative")
      ),
    };
  },
});
