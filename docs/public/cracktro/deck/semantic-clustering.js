window.CracktroDeck.slide({
  id: "semantic-clustering",
  scope: true,
  build: ({ aw, deckChildren, h, highlightSvg, letters, resetIndex, sfx, svgElement, withPrompt }) => {
    // Semantic clustering: gh-aw's Semantic Function Refactoring report of 7 May 2026 found no copies, but grouping functions by intent exposed code filed in the wrong place; Copilot moved it the same day
    resetIndex();
    const VW = 1800,
      VH = 680,
      AX = 1100,
      AY = 500;
    const KC = ["#d29922", "#79c0ff"],
      INTENT = ["YAML generation", "validation"];
    // real signatures named in the report (pkg/workflow)
    const CARDS = [
      ["env.go", 0, ["func writeYAMLEnv(", "  b *strings.Builder,", "  indent, key, value string)"], "writeYAMLEnv"],
      ["env.go", 0, ["func formatYAMLEnv(", "  indent, key, value string,", ") string"], "formatYAMLEnv"],
      ["env.go", 0, ["func writeHeadersToYAML(", "  yaml *strings.Builder,", "  headers map[string]string,", "  indent string)"], "writeHeadersToYAML"],
      ["model_identifier.go", 1, ["func ValidateEffortParam(", "  value string) error", "// low | medium | high"], "ValidateEffortParam"],
      ["model_identifier.go", 1, ["func ValidateTemperatureParam(", "  value string) error", "// range [0.0, 2.0]"], "ValidateTemperatureParam"],
      ["model_identifier.go", 1, ["func ValidateKnownParams(", "  params map[string]string,", ") error"], "ValidateKnownParams"],
      ["action_sha_checker.go", 1, ["ValidateActionSHAsInLockFile(", "  lockFilePath string,", "  cache *ActionCache,", "  verbose bool) error"], "ValidateActionSHAsInLockFile"],
      ["engine_helpers.go", 1, ["EngineHasValidateSecretStep(", "  engine CodingAgentEngine,", "  data *WorkflowData) bool"], "EngineHasValidateSecretStep"],
    ];
    const CL = [
      { cx: 1645, cy: 280, r: 150, ly: 116, ys: [-48, 0, 48], to: "→ yaml_env_helpers.go" },
      { cx: 1310, cy: 280, r: 175, ly: 91, ys: [-100, -50, 0, 50, 100], to: "→ *_validation.go" },
    ];
    const ico = aw.icon;
    const code = line =>
      line.startsWith("//")
        ? svgElement("tspan", { class: "c" }, line)
        : highlightSvg(
            line.replace(/^ +/, s => "\u00a0".repeat(s.length)),
            /\b(func|return)\b/g,
            () => "k"
          );
    const pos = CARDS.map((_, i) => [10 + (i % 4) * 270, 80 + Math.floor(i / 4) * 190]);
    const seen = [0, 0];
    const target = CARDS.map(([, k]) => [CL[k].cx, CL[k].cy + CL[k].ys[seen[k]++]]);
    let g = [
      svgElement("rect", { class: "fm-lane", x: "0", y: "0", width: String(VW), height: "60" }),
      "\n      ",
      svgElement("text", { class: "fm-lane-t", x: "545", y: "40" }, "CODE · BY FILE"),
      svgElement("text", { class: "fm-lane-t", x: "1455", y: "40" }, "CODE · BY INTENT"),
      "\n      ",
      svgElement("line", { class: "fm-div", x1: String(AX), y1: "0", x2: String(AX), y2: String(AY - 50) }),
    ];
    CARDS.forEach(([file, k, lines], i) => {
      const [x, y] = pos[i];
      g = [
        g,
        svgElement(
          "g",
          { class: "sd-card", id: "sdCard" + String(i), style: "--k:" + String(KC[k]) },
          ...deckChildren(
            svgElement("rect", { x: String(x), y: String(y), width: "258", height: "170", rx: "12" }),
            "\n        ",
            svgElement("text", { class: "sd-file", x: String(x + 12), y: String(y + 26) }, file),
            "\n        ",
            lines.map((l, j) => svgElement("text", { class: "sd-code", x: String(x + 12), y: String(y + 52 + j * 20) }, ...deckChildren(code(l)))),
            "\n        ",
            svgElement("line", { class: "sd-sep", x1: String(x), y1: String(y + 128), x2: String(x + 258), y2: String(y + 128) }),
            "\n        ",
            svgElement("text", { class: "sd-intent", x: String(x + 12), y: String(y + 156) }, "intent · ", INTENT[k])
          )
        ),
      ];
    });
    g = [
      g,
      [
        svgElement("line", { class: "sd-scan", id: "sdScan", x1: "0", y1: "70", x2: "0", y2: "450" }),
        "\n      ",
        svgElement(
          "g",
          { class: "sd-static" },
          svgElement("rect", { x: "10", y: "470", width: "950", height: "180", rx: "14" }),
          "\n        ",
          svgElement("text", { class: "sd-static-t", x: "34", y: "506" }, "LOOKING FOR COPIES · pkg/ · 762 FILES · 3,727 FUNCTIONS"),
          "\n        ",
          svgElement("text", { class: "sd-cmd", x: "34", y: "550" }, "file names say: env, model identifier, sha checker, engine"),
          "\n        ",
          svgElement(
            "g",
            { class: "sd-res", id: "sdRes" },
            svgElement("text", { x: "34", y: "598" }, "0 true duplicates"),
            "\n        ",
            svgElement("text", { class: "sd-out-s", x: "34", y: "632" }, "nothing is copied, yet some functions live in the wrong file")
          )
        ),
        "\n      ",
        svgElement("text", { class: "sd-cap", x: "10", y: "676" }, "Real report from gh-aw's Semantic Function Refactoring workflow, 7 May 2026, and the PR that closed it"),
      ],
    ];
    CL.forEach(({ cx, cy, r, ly, to }, k) => {
      g = [
        g,
        svgElement(
          "g",
          { class: "sd-cl", id: "sdCl" + String(k), style: "--k:" + String(KC[k]) },
          svgElement("circle", { cx: String(cx), cy: String(cy), r: String(r) }),
          svgElement("text", { x: String(cx), y: String(ly) }, INTENT[k]),
          svgElement("text", { class: "sd-to", x: String(cx), y: String(cy + r + 30) }, to)
        ),
      ];
    });
    CARDS.forEach(([, k, , fn], i) => {
      g = [g, svgElement("g", { class: "sd-chip", id: "sdChip" + String(i), style: "--k:" + String(KC[k]) }, svgElement("rect", { x: "-135", y: "-18", width: "270", height: "36", rx: "18" }), svgElement("text", { x: "0", y: "5" }, fn))];
    });
    g = [
      g,
      [
        svgElement("g", { id: "sdBeams" }),
        svgElement("g", { id: "nSdAgent" }),
        "\n      ",
        svgElement(
          "g",
          { class: "sd-out", id: "sdOut" },
          svgElement("rect", { x: "1240", y: "555", width: "550", height: "112", rx: "14" }),
          "\n        ",
          svgElement("text", { class: "sd-out-m", x: "1262", y: "587" }, "[refactor] #30711 → PR #30770 · MERGED"),
          "\n        ",
          svgElement("text", { class: "sd-out-t", x: "1262", y: "623" }, "Rename env.go, move 5 validators"),
          "\n        ",
          svgElement("text", { class: "sd-out-s", x: "1262", y: "653" }, svgElement("tspan", { fill: "#3fb950" }, "+149"), " ", svgElement("tspan", { fill: "#f85149" }, "−142"), " · 8 files · same day")
        ),
      ],
    ];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg sd-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const agentEl = svg.querySelector("#nSdAgent");
    const agentMarkup = aw.agent({
      x: AX,
      y: AY,
      evidence: {
        kind: "yaml",
        title: "Real refactoring agent",
        file: ".github/workflows/semantic-function-refactor.md",
        first: 3,
        lines: [
          "name: Semantic Function Refactoring",
          "description: Analyzes a bounded rotating Go function slice daily and suggests verified semantic refactorings",
          "on:",
          "  workflow_dispatch:",
          "  schedule: daily around 02:17 # Preserve the daily early-UTC window with fuzzy timing",
        ],
        mark: [3, 4, 7],
        note: "Semantic Function Refactoring is a daily workflow that reads a slice of Go functions and suggests refactorings.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L3-L7",
      },
    });
    agentEl.replaceChildren(
      ...deckChildren([agentMarkup, svgElement("text", { class: "sd-agent-t", x: String(AX), y: String(AY + 62) }, "Semantic Function"), svgElement("text", { class: "sd-agent-t", x: String(AX), y: String(AY + 86) }, "Refactoring")])
    );
    // evidence buttons beside the HTML-free SVG nodes; the SVG sits at stage (60, 290) in 1:1 units
    const evAt = (x, y, btn) => h("div", { style: { position: "absolute", left: `${60 + x}px`, top: `${290 + y}px`, zIndex: 5 } }, btn);
    const evButtons = [
      evAt(
        670,
        12,
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Real function packet",
          file: ".github/workflows/semantic-function-refactor.md",
          first: 82,
          lines: [
            "Read `/tmp/gh-aw/agent/semantic-function-refactor/analysis.json` once using native",
            "`Read` (or the exact permitted `cat` command). The activation step uses Go's AST",
            "to inventory non-test functions and methods under `pkg/` (excluding `testdata`",
            "fixtures and symlinks), then partitions them",
            "into per-package slices, interleaved fairly into one deterministic rotation.",
          ],
          mark: [83, 84],
          note: "The code cards stand for the function packet: a Go AST inventory of non-test functions under pkg/, listed file by file.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L82-L86",
        })
      ),
      evAt(
        910,
        482,
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Real duplicate rule",
          file: ".github/workflows/semantic-function-refactor.md",
          first: 134,
          lines: [
            "Compare bodies for nontrivial duplicate logic, or identify a clear mismatch",
            "between a function's purpose and its file's feature. Similar names alone, routine",
            "Go idioms, helpers under five lines and speculative generics are not findings.",
          ],
          mark: [134, 136],
          note: "Only nontrivial duplicate logic counts as a copy, so similar names alone are not findings.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L134-L136",
        })
      ),
      evAt(
        1380,
        68,
        CracktroDeck.evidence({
          kind: "pull",
          title: "Real validator moves",
          file: "Pull request #30770 · refactor: reorganize misplaced functions per semantic clustering analysis",
          outcome: "Merged",
          first: 7,
          lines: [
            "- **`model_identifier.go` → `model_alias_validation.go`** — Moved `ValidateEffortParam`, `ValidateTemperatureParam`, and `ValidateKnownParams`. These are business-rule validators (not parser machinery) and belong alongside the rest of MAF alias validation. Moved `math`/`strconv` imports accordingly.",
            "",
            "- **`action_sha_checker.go` → `lock_validation.go`** — Moved `ValidateActionSHAsInLockFile`. It's a user-facing validation orchestrator that calls into the checker helpers; it belongs next to `ValidateLockSchemaCompatibility`. Updated imports in both files.",
            "",
            "- **`engine_helpers.go` → `engine_validation.go`** — Moved `EngineHasValidateSecretStep`. It's a 3-line validation predicate, not a generation helper; it belongs with the other 8 engine validators.",
          ],
          mark: [7, 9, 11],
          note: "Copilot's merged pull request moved the five validators from three unrelated files into *_validation.go files.",
          href: "https://github.com/github/gh-aw/pull/30770",
        })
      ),
      evAt(
        1740,
        92,
        CracktroDeck.evidence({
          kind: "issue",
          title: "Real YAML outlier",
          file: "Issue #30711 · [refactor] Semantic Function Clustering Analysis: Outlier Functions and File Organization Improvements",
          outcome: "Closed · fixed by Copilot PR #30770 (merged)",
          first: 11,
          lines: [
            "#### 1. `env.go` — Misnamed File (YAML Utilities, Not Environment Config)",
            "",
            "**File:** `pkg/workflow/env.go` (54 lines, 3 functions)",
            "",
            "`env.go` contains only YAML-generation helper functions — nothing related to environment variables or configuration:",
          ],
          mark: [11, 15],
          note: "Semantic Function Refactoring grouped env.go's three helpers by intent as YAML generation, not environment config.",
          href: "https://github.com/github/gh-aw/issues/30711",
          source: {
            kind: "markdown",
            file: ".github/workflows/semantic-function-refactor.md",
            first: 133,
            lines: [
              "Group the supplied functions by naming, receiver/data types and purpose.",
              "Compare bodies for nontrivial duplicate logic, or identify a clear mismatch",
              "between a function's purpose and its file's feature. Similar names alone, routine",
              "Go idioms, helpers under five lines and speculative generics are not findings.",
            ],
            mark: [133, 134, 135],
            note: "The refactoring agent groups functions by naming, types and purpose, and flags a function whose purpose does not match its file.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L133-L136",
          },
        })
      ),
      evAt(
        1742,
        563,
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Real refactor issue output",
          file: ".github/workflows/semantic-function-refactor.md",
          first: 32,
          lines: ["  create-issue:", "    expires: 2d", '    title-prefix: "[refactor] "', "    labels: [refactoring, code-quality, automated-analysis, scooby-snack]", "    max: 1"],
          mark: [32, 34],
          note: "The workflow's only report is one [refactor] issue a day, which Copilot then turned into the merged pull request.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L32-L36",
        })
      ),
    ];
    const $ = id => svg.querySelector("#" + id),
      scan = $("sdScan"),
      beams = $("sdBeams");
    const chipAt = (i, [x, y]) => ($("sdChip" + i).style.transform = `translate(${x}px,${y}px)`);
    const read = i => {
      const [x, y] = pos[i],
        cx = x + 129,
        cy = y + 85;
      $("sdCard" + i).classList.add("read");
      agentEl.classList.add("on");
      agentEl.classList.remove("blink");
      void agentEl.getBBox();
      agentEl.classList.add("blink");
      const b = document.createElementNS("http://www.w3.org/2000/svg", "path");
      b.setAttribute("class", "mra-beam");
      b.setAttribute("stroke", KC[CARDS[i][1]]);
      b.setAttribute("d", `M${AX - 30} ${AY - 10} C${AX - 120} ${AY - 40}, ${cx} ${cy + 140}, ${cx} ${cy + 40}`);
      beams.appendChild(b);
      setTimeout(() => b.remove(), 1400);
      sfx.pop(i);
    };
    const cluster = () => {
      [0, 1].forEach(k => $("sdCl" + k).classList.add("on"));
      CARDS.forEach((_, i) => {
        const c = $("sdChip" + i);
        c.style.transitionDelay = `${i * 0.09}s`;
        c.classList.add("on");
        chipAt(i, target[i]);
      });
      sfx.notify(false);
    };
    const EVENTS = [[2050, () => ($("sdRes").classList.add("on"), sfx.bug())], ...CARDS.map((_, i) => [2600 + i * 480, () => read(i)]), [6900, cluster], [8700, () => ($("sdOut").classList.add("on"), sfx.review())]];
    const CYC = 12500;
    let t0 = 0,
      cyc = -1,
      fired = 0;
    const reset = () => {
      svg.querySelectorAll(".read, .on, .blink").forEach(x => x.classList.remove("read", "on", "blink"));
      beams.replaceChildren();
      CARDS.forEach((_, i) => {
        const c = $("sdChip" + i),
          [x, y] = pos[i];
        c.classList.add("snap");
        c.style.transitionDelay = "0s";
        chipAt(i, [x + 129, y + 85]);
        void c.getBBox();
        c.classList.remove("snap");
      });
      fired = 0;
    };
    return withPrompt({
      group: "process",
      under: "improvers",
      notes:
        "What: A real report from gh-aw's Semantic Function Refactoring workflow, issue 30711 of 7 May 2026; the scan, beams and chip animation are illustrative. Instead of matching text, the agent read what each function is for and grouped 3,727 functions across 762 Go files by intent, using Serena language-server analysis. It found no true duplicates, but misplaced code: env.go held only YAML helpers, and five validators sat in unrelated files. Copilot's pull request 30770 merged the same day, moving them.\nWhy: Text-based duplicate detectors miss code that is in the wrong place rather than copied.\nWhen: Use it for package structure clean-up. The workflow now reviews a small rotating slice of functions each day.",
      enter() {
        t0 = 0;
        cyc = -1;
      },
      tick(t) {
        if (!t0) t0 = t;
        const e = t - t0,
          c = Math.floor(e / CYC),
          u = e % CYC;
        if (c !== cyc) {
          cyc = c;
          reset();
        }
        const s = (u - 400) / 1600;
        scan.style.opacity = s > 0 && s < 1 ? 1 : 0;
        if (s > 0 && s < 1) {
          const x = 1080 * s;
          scan.setAttribute("x1", x);
          scan.setAttribute("x2", x);
        }
        while (fired < EVENTS.length && u >= EVENTS[fired][0]) EVENTS[fired++][1]();
      },
      el: h("section", { class: "slide" }, h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Cluster code by intent, not by file name"), h("h2", {}, letters("Semantic "), letters("clustering", "l-grad"))), svg, ...evButtons),
    });
  },
});
