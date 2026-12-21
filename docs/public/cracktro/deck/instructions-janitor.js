window.CracktroDeck.slide({
  id: "instructions-janitor",
  scope: true,
  build: ({ deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, withPrompt }) => {
    // Instructions Janitor: a daily workflow keeps .github/aw instruction contracts inside the first 7,500 bytes, dedupes topics and splits long files; measured byte offsets from its latest run and its pull-request history
    resetIndex();
    // [file, byte where the contract ended before → after the 30 Nov 2026 run]
    const FILES = [
      ["safe-outputs-runtime", 27097, 2305],
      ["debug-playbook", 24175, 4191],
      ["safe-outputs-management", 21894, 575],
      ["memory", 21565, 3918],
      ["otel", 17239, 6744],
      ["maintainer", 15928, 6939],
      ["debug-security-review", 13980, 7467],
      ["skills", 8244, 7376],
    ];
    // [value, suffix, label] counters for the latest run
    const RUN = [
      [27, " → 0", "files past 7,500 bytes"],
      [2, " → 0", "files over 400 lines, split"],
      [106, " / 106", "files pass the prefix check"],
    ];
    const STEPS = [
      "read changes since the latest release",
      "measure bytes and lines per file",
      "pack rules and routes above the marker",
      "move duplicates to one home plus a link",
      "split files over 400 lines",
      "open an [instructions] pull request",
    ];
    // merged [instructions] pull requests per month, Oct 2025 – Nov 2026
    const MONTH = [2, 7, 20, 9, 15, 22, 21, 22, 20, 24, 19, 12, 24, 10];
    // [month index, label, text-anchor]
    const MS = [
      [7, "topic files", "middle"],
      [13, "byte contract", "end"],
    ];
    // [value, label]
    const TOT = [
      ["238", "pull requests opened"],
      ["227", "merged · 11 closed"],
      ["+5,133 −2,794", "lines merged"],
      ["12", "median lines per PR"],
    ];
    const BX = 440,
      BW = 800,
      MAXB = 28000,
      bx = b => BX + (b / MAXB) * BW,
      fmt = n => window.CracktroMeasurements.format({ value: n });
    let g = [svgElement("rect", { class: "ij-card", x: "0", y: "0", width: "1700", height: "360", rx: "16" }), svgElement("text", { class: "ij-h", x: "24", y: "34" }, "WHERE EACH CONTRACT ENDS · BYTES INTO THE FILE · LATEST RUN")];
    g = [g, [svgElement("line", { class: "ij-lim c", x1: String(bx(7500)), y1: "62", x2: String(bx(7500)), y2: "340" }), svgElement("line", { class: "ij-lim x", x1: String(bx(8000)), y1: "62", x2: String(bx(8000)), y2: "340" })]];
    g = [g, [svgElement("text", { class: "ij-lt c", x: String(bx(7500) - 10), y: "56", "text-anchor": "end" }, "7,500 contract"), svgElement("text", { class: "ij-lt x", x: String(bx(8000) + 10), y: "56" }, "8,000 read by Copilot CLI")]];
    FILES.forEach(([f, b, a], i) => {
      const y = 92 + i * 32;
      g = [
        g,
        [
          svgElement("text", { class: "ij-f", x: "24", y: String(y) }, f, ".md"),
          svgElement("text", { class: "ij-n", x: String(BX - 16), y: String(y), "text-anchor": "end" }, svgElement("tspan", {}, fmt(b)), " → ", svgElement("tspan", { fill: "#79c0ff", "font-weight": "700" }, fmt(a))),
        ],
      ];
      g = [
        g,
        [
          svgElement("rect", { class: "ij-old", x: String(BX), y: String(y - 15), width: String((bx(b) - BX).toFixed(1)), height: "18", rx: "3" }),
          svgElement("rect", { class: "ij-bar", id: "ijB" + String(i), x: String(BX), y: String(y - 15), width: String((bx(b) - BX).toFixed(1)), height: "18", rx: "3" }),
        ],
      ];
    });
    g = [g, svgElement("text", { class: "ij-ax", x: String(BX), y: "352" }, "dashed: before the run · solid: after")];
    g = [g, svgElement("line", { class: "ij-base", x1: "1262", y1: "28", x2: "1262", y2: "332" })];
    RUN.forEach(([, , lab], i) => (g = [g, [svgElement("text", { class: "ij-v", id: "ijR" + String(i), x: "1296", y: String(100 + i * 100) }, "0"), svgElement("text", { class: "ij-l", x: "1296", y: String(128 + i * 100) }, lab)]]));

    g = [
      g,
      [
        startGroup(svgElement("g", { class: "ij-low" })),
        svgElement("rect", { class: "ij-card", x: "0", y: "380", width: "620", height: "360", rx: "16" }),
        svgElement("text", { class: "ij-h", x: "24", y: "414" }, "EVERY DAY"),
        svgElement("text", { class: "ij-tag", x: "596", y: "414", "text-anchor": "end" }, "ILLUSTRATIVE"),
      ],
    ];
    g = [g, svgElement("rect", { class: "ij-hl", id: "ijHl", x: "14", y: "430", width: "592", height: "40", rx: "8" })];
    STEPS.forEach((s, i) => {
      const y = 457 + i * 44;
      g = [g, [svgElement("text", { class: "ij-sn", id: "ijN" + String(i), x: "30", y: String(y) }, i + 1), svgElement("text", { class: "ij-st", id: "ijS" + String(i), x: "60", y: String(y) }, s)]];
    });
    g = [g, svgElement("text", { class: "ij-ax", x: "24", y: "726" }, "nothing to fix: no pull request")];

    g = [g, [svgElement("rect", { class: "ij-card", x: "640", y: "380", width: "560", height: "360", rx: "16" }), svgElement("text", { class: "ij-h", x: "664", y: "414" }, "MERGED PULL REQUESTS PER MONTH")]];
    const MX = 672,
      MSTEP = 500 / MONTH.length,
      MBASE = 690,
      MSC = 190 / Math.max(...MONTH);
    MS.forEach(([i, lab, an]) => {
      const x = MX + i * MSTEP + MSTEP / 2;
      g = [
        g,
        svgElement(
          "g",
          { class: "ij-ms" },
          svgElement("line", { x1: String(x.toFixed(1)), y1: "456", x2: String(x.toFixed(1)), y2: String(MBASE) }),
          svgElement("text", { x: String((an === "end" ? x + 6 : x).toFixed(1)), y: "448", "text-anchor": String(an) }, lab)
        ),
      ];
    });
    MONTH.forEach((n, i) => {
      const hh = n * MSC;
      g = [
        g,
        svgElement("rect", {
          class: "ij-mb",
          style: "transition-delay:" + String((i * 0.05).toFixed(2)) + "s",
          x: String((MX + i * MSTEP + 4).toFixed(1)),
          y: String((MBASE - hh).toFixed(1)),
          width: String((MSTEP - 8).toFixed(1)),
          height: String(hh.toFixed(1)),
          rx: "2",
        }),
      ];
    });
    g = [g, svgElement("line", { class: "ij-base", x1: String(MX), y1: String(MBASE), x2: String(MX + 500), y2: String(MBASE) })];
    [
      [0, "Oct 2025", "start"],
      [MONTH.length, "Nov 2026", "end"],
    ].forEach(([i, m, an]) => (g = [g, svgElement("text", { class: "ij-ax", x: String(MX + i * MSTEP), y: String(MBASE + 26), "text-anchor": String(an) }, m)]));

    g = [g, [svgElement("rect", { class: "ij-card", x: "1220", y: "380", width: "480", height: "360", rx: "16" }), svgElement("text", { class: "ij-h", x: "1244", y: "414" }, "ALL RUNS")]];
    TOT.forEach(([v, lab], i) => (g = [g, [svgElement("text", { class: "ij-v s", x: "1244", y: String(470 + i * 76) }, v), svgElement("text", { class: "ij-l", x: "1244", y: String(494 + i * 76) }, lab)]]));
    g = [g, [endGroup, svgElement("text", { class: "ij-cap", x: "0", y: "776" }, "MEASURED · workflow PRs 24 Oct 2025 – 30 Nov 2026 · bytes from the 30 Nov run · snapshot 3 Dec 2026 · daily loop illustrative")]];

    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "ij-svg");
    svg.setAttribute("viewBox", "0 0 1700 790");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      bars = FILES.map((_, i) => $("ijB" + i)),
      run = RUN.map((_, i) => $("ijR" + i)),
      hl = $("ijHl"),
      sn = STEPS.map((_, i) => $("ijN" + i)),
      st = STEPS.map((_, i) => $("ijS" + i));
    const el = h(
      "section",
      { class: "slide ij" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Daily workflow · keeps .github/aw instructions readable in the first 8,000 bytes"), h("h2", {}, letters("Instructions Janitor", "l-grad"))),
      svg
    );
    // evidence beside each node of the daily loop: trigger, the six steps, then the no-op outcome (stage px = svg + 110, 258)
    const ijEv = [
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real daily janitor trigger",
        file: ".github/workflows/instructions-janitor.md",
        first: 3,
        lines: ["on:", "  schedule: daily", "  workflow_dispatch: null"],
        mark: [4],
        note: "The workflow runs on a daily schedule and can also be dispatched by hand.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L3-L5",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real release change audit",
        file: ".github/workflows/instructions-janitor.md",
        first: 114,
        lines: [
          "### 1. Release and change audit",
          "",
          "- find the latest release tag",
          "- run a single bounded history pass:",
          "  ```bash",
          '  git log --since=<release-date> --name-only --pretty=format:"%h %s" -- docs/ .github/aw/',
          "  ```",
          "- if there are relevant changes, run one batched diff to review all affected content at once:",
          "  ```bash",
          "  git diff <release-tag>..HEAD -- docs/ .github/aw/",
        ],
        mark: [116, 119],
        note: "Each run finds the latest release and reviews one bounded history pass of docs and instruction changes since then.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L114-L123",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real byte and line count",
        file: ".github/workflows/instructions-janitor.md",
        first: 128,
        lines: ["### 2. Byte-budget and size audit", "", "Run:", "", "```bash", "wc -l .github/aw/*.md", "wc -c .github/aw/*.md", "python3 scripts/check-instruction-prefixes.py .github/aw/*.md", "```"],
        mark: [133, 134, 135],
        note: "The run measures every instruction file's lines and bytes and runs the prefix checker.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L128-L136",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real prefix-end marker rule",
        file: ".github/workflows/instructions-janitor.md",
        first: 138,
        lines: [
          "Rules:",
          "",
          "- Prefer complete files under 7,500 bytes. Longer references need a self-contained",
          "  contract ending with `<!-- instruction-prefix-end -->` by byte 7,500;",
          "  required detail must have a conditional loading link before that marker.",
          "- Read each changed file's exact first 8,000 bytes separately. Check whether an",
          "  agent can choose the task route, obey constraints, verify output and stop",
          "  safely without an undiscoverable tail. Repair missing rules, not just length.",
        ],
        mark: [140, 141],
        note: "Longer files must end a self-contained contract at the prefix-end marker by byte 7,500.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L138-L145",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real duplicate consolidation",
        file: ".github/workflows/instructions-janitor.md",
        first: 157,
        lines: [
          "",
          "- file structure and recompilation rules",
          "- single-job architectural constraints",
          "- safe-output security posture",
          "- long trigger-selection tutorials copied into multiple prompts",
          "",
          "When duplication is found:",
          "",
          "- move the shared rule into one focused file",
          "- replace copies with a short reference",
        ],
        mark: [165, 166],
        note: "Repeated guidance moves into one focused file and the copies become short references.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L157-L166",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real 400-line split rule",
        file: ".github/workflows/instructions-janitor.md",
        first: 146,
        lines: [
          "- The script checks structure/bytes, not semantic completeness. A nonzero exit",
          "  identifies violations to repair; report unreadable files as audit blockers.",
          "- Any file over `400` lines must also be split or rewritten before completion.",
          "- if a file is close to the limit, prefer extracting a dedicated sub-file before adding more content",
          "- keep index files short and route detail to sub-files",
          "",
        ],
        mark: [148],
        note: "Any instruction file over 400 lines must be split or rewritten before the run completes.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L146-L151",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real [instructions] pull request",
        file: ".github/workflows/instructions-janitor.md",
        first: 19,
        lines: [
          "safe-outputs:",
          "  create-pull-request:",
          "    allowed-files:",
          "    - .github/aw/**",
          "    labels:",
          "    - documentation",
          "    - automation",
          "    - instructions",
          "    protected-files: allowed",
          '    title-prefix: "[instructions] "',
        ],
        mark: [20, 28],
        note: "The only write is a pull request limited to .github/aw files, titled with the [instructions] prefix.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L19-L28",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real no-op when clean",
        file: ".github/workflows/instructions-janitor.md",
        first: 191,
        lines: [
          "## PR Expectations",
          "",
          "If you made changes, open a PR titled:",
          "",
          "`[instructions] Sync instruction files with release X.Y.Z`",
          "",
          "Call native `create_pull_request` once with the title and body as argument fields after completing the edits and checks. Follow its generated patch/commit instructions; do not push a branch or use `gh pr create`. If no edits are needed after the required audits, call native `noop` with the audit result before finishing.",
        ],
        mark: [197],
        note: "When the audits find nothing to change, the agent calls noop instead of opening a pull request.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L191-L197",
      }),
    ];
    const at = (b, left, top) => (Object.assign(b.style, { position: "absolute", left: `${left}px`, top: `${top}px`, zIndex: 5 }), b);
    at(ijEv[0], 280, 648);
    STEPS.forEach((_, i) => at(ijEv[i + 1], 676, 690 + i * 44));
    at(ijEv[7], 676, 958);
    ijEv.forEach(b => el.append(b));
    // ms: bars start shrinking, shrink length, lower cards appear, loop step length
    const FIX_AT = 900,
      FIX = 2400,
      LOW_AT = 2000,
      STEP_MS = 1100;
    let t0 = 0,
      done = -1,
      low = false,
      step = -1;
    const set = p => {
      const e = 1 - (1 - p) ** 3;
      FILES.forEach(([, b, a], i) => {
        const v = b + (a - b) * e;
        bars[i].setAttribute("width", (bx(v) - BX).toFixed(1));
        const ok = v <= 7500;
        bars[i].classList.toggle("ok", ok);
        if (ok && i > done) {
          done = i;
          sfx.pop(i);
        }
      });
      run.forEach((r, i) => {
        const [n, suf] = RUN[i];
        r.textContent = i < 2 ? (p >= 1 ? n + suf : String(n)) : Math.round(n * e) + suf;
      });
    };
    const show = k => {
      hl.style.transform = `translateY(${k * 44}px)`;
      sn.forEach((s, i) => s.classList.toggle("on", i === k));
      st.forEach((s, i) => s.classList.toggle("on", i === k));
    };
    return withPrompt({
      group: "engineering",
      notes:
        "What: Instructions Janitor is a daily agentic workflow that tidies the instruction files under .github/aw. Copilot CLI may read only the first 8,000 bytes of a prompt file, so each file keeps its contract, meaning the objective, rules, routes and stop conditions, in the first 7,500 bytes, ending at a marker. The bars are measured from its 30 November 2026 run: 27 contracts ended past the cut, and afterwards all 106 files passed the prefix check. The six-step loop is illustrative. Since October 2025 it opened 238 pull requests and maintainers merged 227, a median of 12 changed lines each.\nWhy: Instructions drift and grow; past the cut, an agent silently loses rules.\nWhen: Use a janitor like this when agents read long guidance files you maintain by hand.",
      enter() {
        t0 = 0;
        done = -1;
        low = false;
        step = -1;
        svg.classList.remove("ij-in");
        set(0);
        show(0);
      },
      tick(t) {
        if (!t0) t0 = t;
        const e = t - t0;
        set(Math.min(1, Math.max(0, (e - FIX_AT) / FIX)));
        if (!low && e >= LOW_AT) {
          low = true;
          svg.classList.add("ij-in");
          sfx.compile();
        }
        const k = low ? Math.floor((e - LOW_AT) / STEP_MS) % STEPS.length : 0;
        if (k !== step) {
          step = k;
          show(k);
        }
      },
      el,
    });
  },
});
