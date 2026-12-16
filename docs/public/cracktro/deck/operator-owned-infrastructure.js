window.CracktroDeck.slide({
  id: "operator-owned-infrastructure",
  scope: true,
  build: ({ endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, xSvg }) => {
    // Every job runs on your runners, and the compiler enforces it: runs-on alone moves only the agent job, so five
    // generated jobs stay GitHub-hosted; require_self_hosted_runners fails the compile and names them; runs-on-slim and
    // the detection runner move all six; then the first-class runner shapes (rootless, ARC DinD, Node, mirrors)
    resetIndex();
    const B = "#79c0ff",
      O = "#ffa657",
      LAST = 3,
      SH = "[self-hosted, linux, x64]";
    // [job, default runner, moved at step]: real gh aw compile output for an issue-triggered workflow with a safe output
    const JOBS = [
      ["pre_activation", "ubuntu-slim", 2],
      ["activation", "ubuntu-slim", 2],
      ["agent", "ubuntu-latest", 0],
      ["detection", "ubuntu-latest", 2],
      ["safe_outputs", "ubuntu-slim", 2],
      ["conclusion", "ubuntu-slim", 2],
    ];
    const SHAPES = [
      ["runner.installation: rootless", "native Linux without sudo"],
      ["runner.topology: arc-dind", "ARC with Docker-in-Docker"],
      ["actions/setup-node", "added for non-standard runners"],
      ["container_pins · action_pin_prefixes", "air-gapped mirrors"],
    ];
    let g = [];
    // the workflow: runs-on first, then the framework and detection runners
    g = [g, [svgElement("rect", { class: "card", x: "0", y: "0", width: "820", height: "248", rx: "14" }), svgElement("text", { class: "k", x: "24", y: "34" }, "illustrative · .github/workflows/triage.md")]];
    g = [g, svgElement("text", { class: "m", x: "24", y: "78" }, "runs-on: ", svgElement("tspan", { style: "fill:" + String(B) }, SH), svgElement("tspan", { style: "fill:#9198a1" }, "  # agent job"))];
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "2", style: "--hc:" + String(B) },
        svgElement("text", { class: "m", x: "24", y: "114" }, "runs-on-slim: ", svgElement("tspan", { style: "fill:" + String(B) }, SH), svgElement("tspan", { style: "fill:#9198a1" }, "  # framework jobs")),
        svgElement("text", { class: "m", x: "24", y: "150" }, "safe-outputs:"),
        svgElement("text", { class: "m", x: "56", y: "182" }, "threat-detection:"),
        svgElement("text", { class: "m", x: "88", y: "214" }, "runs-on: ", svgElement("tspan", { style: "fill:" + String(B) }, SH), svgElement("tspan", { style: "fill:#9198a1" }, "  # detection job"))
      ),
    ];
    // the policy: nothing, then enforcement
    g = [g, [svgElement("rect", { class: "card", x: "0", y: "266", width: "820", height: "90", rx: "14" }), svgElement("text", { class: "k", x: "24", y: "298" }, ".github/workflows/aw.json")]];
    g = [g, svgElement("text", { class: "m x", "data-s": "0", "data-e": "1", x: "24", y: "334" }, "{ }  ", svgElement("tspan", { style: "fill:#9198a1" }, "// nothing checks where the other jobs run"))];
    g = [g, svgElement("text", { class: "m x", "data-s": "1", x: "24", y: "334", style: "--hc:" + String(B) }, '{ "require_self_hosted_runners": ', svgElement("tspan", { style: "fill:" + String(B) }, "true"), " }")];
    // the compiler's verdict
    g = [g, [svgElement("rect", { class: "card", x: "0", y: "374", width: "820", height: "326", rx: "14" }), svgElement("text", { class: "k", x: "24", y: "408" }, "$ gh aw compile")]];
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "0", "data-e": "1" },
        svgElement("text", { class: "m", x: "24", y: "450", style: "fill:" + String(B) }, "✓ Compiled 1 workflow: 1 succeeded"),
        svgElement("text", { class: "m", x: "24", y: "482", style: "fill:#9198a1" }, "# five jobs quietly stay on GitHub-hosted runners")
      ),
    ];
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "x", "data-s": "1", "data-e": "2", style: "--hc:" + String(O) })),
        svgElement("text", { class: "m", x: "24", y: "450", style: "fill:" + String(O) }, "✗ self-hosted runner enforcement is enabled, but every"),
        svgElement("text", { class: "m", x: "48", y: "478", style: "fill:" + String(O) }, "generated job must select a self-hosted runner:"),
      ],
    ];
    JOBS.filter(j => j[2])
      .map(j => j.slice(0, 2))
      .sort(([a], [b]) => a.localeCompare(b))
      .forEach(([n, r], i) => (g = [g, svgElement("text", { class: "oin-e", x: "24", y: String(520 + i * 32) }, '- job "', n, '" uses runner labels [', r, "]")]));
    g = [g, endGroup];
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "2", style: "--hc:" + String(B) },
        svgElement("text", { class: "m", x: "24", y: "450", style: "fill:" + String(B) }, "✓ Compiled 1 workflow: 1 succeeded"),
        svgElement("text", { class: "m", x: "24", y: "482", style: "fill:#9198a1" }, "# every generated job selects a self-hosted runner")
      ),
    ];
    g = [g, [startGroup(svgElement("g", { class: "x", "data-s": "3", style: "--hc:" + String(B) })), svgElement("text", { class: "k", x: "24", y: "532", style: "fill:" + String(B) }, "first class on your runners")]];
    SHAPES.forEach(
      ([k, v], i) =>
        (g = [
          g,
          [svgElement("text", { class: "m", x: "24", y: String(572 + i * 34) }, svgElement("tspan", { style: "fill:" + String(B) }, k)), svgElement("text", { class: "m", x: "430", y: String(572 + i * 34), style: "fill:#9198a1" }, v)],
        ])
    );
    g = [g, endGroup];
    // the runner board: GitHub-hosted on the left, your runners on the right; each generated job moves across
    g = [g, [svgElement("rect", { class: "oin-hz", x: "880", y: "0", width: "380", height: "500", rx: "20" }), svgElement("text", { class: "k", x: "904", y: "34", style: "fill:" + String(O) }, "GitHub-hosted")]];
    g = [g, [svgElement("rect", { class: "oin-wall", x: "1300", y: "0", width: "400", height: "500", rx: "20" }), svgElement("text", { class: "k", x: "1324", y: "34", style: "fill:" + String(B) }, "your runners")]];
    JOBS.forEach(([n, r], i) => {
      const y = 58 + i * 72;
      g = [
        g,
        svgElement(
          "g",
          { class: "oin-job", style: "transition-delay:" + String(i * 80) + "ms" },
          svgElement("rect", { x: "892", y: String(y), width: "356", height: "56", rx: "12" }),
          svgElement("text", { class: "oin-jn", x: "910", y: String(y + 35) }, n),
          svgElement("text", { class: "oin-jr oin-ho", x: "1232", y: String(y + 35), "text-anchor": "end" }, "✗ ", r),
          svgElement("text", { class: "oin-jr oin-yo", x: "1232", y: String(y + 35), "text-anchor": "end" }, "✓ self-hosted")
        ),
      ];
    });
    // the count that must reach zero
    g = [g, [svgElement("rect", { class: "card", x: "880", y: "524", width: "820", height: "176", rx: "14" }), svgElement("text", { class: "big oin-n", x: "912", y: "650" }, "5")]];
    g = [g, [svgElement("text", { class: "t", x: "1030", y: "598" }, "jobs on GitHub-hosted runners"), svgElement("text", { class: "m oin-why", x: "1030", y: "642" })]];
    const svg = xSvg(g);
    svg.classList.add("oin-sv");
    svg.setAttribute("role", "img");
    const ARIA = [
      "Illustrative workflow; the job names and compiler output are real. runs-on: [self-hosted, linux, x64] moves only the agent job onto your runners. pre_activation, activation, detection, safe_outputs and conclusion stay on GitHub-hosted ubuntu-slim or ubuntu-latest runners, and the compile succeeds without noticing: 5 jobs on GitHub-hosted runners.",
      "aw.json require_self_hosted_runners: true makes gh aw compile fail. Self-hosted runner enforcement is enabled, and the error lists all five jobs that use GitHub-hosted runner labels.",
      "runs-on-slim moves the framework jobs and safe-outputs.threat-detection.runs-on moves the detection job: all six jobs select a self-hosted runner, 0 remain on GitHub-hosted runners, and the compile passes.",
      "Self-hosted runners are first class: runner.installation: rootless installs without sudo on native Linux, runner.topology: arc-dind supports Actions Runner Controller with Docker-in-Docker, the compiler adds actions/setup-node for non-standard runners, and container_pins and action_pin_prefixes point air-gapped runners at your mirrors. You still own Linux runners with Docker and a clean host per job.",
    ];
    const WHY = [
      [O, "✗ runs-on moves only the agent job"],
      [O, "✗ the compile fails and names all five"],
      [B, "✓ all six jobs on your runners · compile passes"],
    ];
    const parts = [...svg.querySelectorAll("[data-s]")];
    const jobs = [...svg.querySelectorAll(".oin-job")].map((el, i) => ({ el, at: JOBS[i][2] }));
    const num = svg.querySelector(".oin-n"),
      why = svg.querySelector(".oin-why"),
      wall = svg.querySelector(".oin-wall"),
      hz = svg.querySelector(".oin-hz");
    const legend = h(
      "div",
      { class: "xcap oin-cap" },
      h("b", {}, "Read it:"),
      h("span", {}, "✗ dashed · GitHub-hosted runner"),
      h("span", {}, "✓ solid · your self-hosted runner"),
      h("span", {}, "illustrative workflow · real compiler output")
    );
    const owns = h("div", { class: "xcap oin-cap" }, h("b", {}, "You still own:"), h("span", {}, "Linux runners with Docker"), h("span", {}, "a clean, isolated host per job"), h("span", {}, "graders and drive memory stay GitHub-hosted"));
    let cur = 0;
    const show = k => {
      cur = k;
      parts.forEach(q => {
        const s = +q.dataset.s,
          e = q.dataset.e === undefined ? Infinity : +q.dataset.e;
        q.classList.toggle("on", s <= k && k < e);
        q.classList.toggle("now", s === k && k > 0);
      });
      jobs.forEach(j => {
        j.el.classList.toggle("yo", k >= j.at);
        j.el.classList.toggle("bad", k === 1 && k < j.at);
      });
      const n = jobs.filter(j => k < j.at).length;
      num.textContent = n;
      num.style.fill = n ? O : B;
      const [c, w] = WHY[Math.min(k, 2)];
      why.textContent = w;
      why.style.fill = c;
      wall.classList.toggle("hold", k >= 2);
      hz.classList.toggle("empty", k >= 2);
      legend.hidden = k >= LAST;
      owns.hidden = k < LAST;
      svg.setAttribute("aria-label", ARIA.slice(0, k + 1).join(" "));
    };
    const step = d => {
      const k = cur + d;
      if (k < 0 || k > LAST) return false;
      show(k);
      if (d > 0) k === 1 ? sfx.review() : k === LAST ? sfx.pop(k) : sfx.compile();
      return true;
    };
    const el = h(
      "section",
      { class: "slide oin" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Self-hosted runners"), h("h2", {}, letters("Every job runs on your runners, "), h("br"), letters("and the compiler enforces it", "l-grad"))),
      svg,
      legend,
      owns
    );
    return {
      group: "enterprise",
      id: "operator-owned-infrastructure",
      evidence: {
        kind: "markdown",
        title: "Documented self-hosted runner enforcement",
        file: "docs/src/content/docs/reference/self-hosted-runners.md",
        first: 15,
        lines: [
          "To enforce self-hosted runners for every generated job, set `require_self_hosted_runners` in `.github/workflows/aw.json` or pass `--require-self-hosted-runners` for a one-off compile:",
          "",
          '```json title=".github/workflows/aw.json"',
          "{",
          '  "require_self_hosted_runners": true',
          "}",
          "```",
          "",
          "The compiler checks all generated jobs, including framework and safe-output jobs. Each must use the `self-hosted` label or a runner group. The `GH_AW_REQUIRE_SELF_HOSTED_RUNNERS=true` compiler environment variable also enables this enforcement.",
        ],
        mark: [19, 23],
        note: "The self-hosted runners reference: require_self_hosted_runners makes gh aw compile check every generated job, framework and safe-output jobs included, and fail unless each selects the self-hosted label or a runner group.",
        href: "https://github.com/github/gh-aw/blob/35a5c7d9b3196830ad3e5d90b2d5c83f30b6d949/docs/src/content/docs/reference/self-hosted-runners.md?plain=1#L15-L23",
      },
      notes:
        "What: Illustrative workflow; the job names and the compiler error are real gh aw compile output. runs-on picks the runner for the agent job only. A compiled workflow also has pre_activation, activation, detection, safe_outputs and conclusion jobs, which default to GitHub-hosted ubuntu-slim or ubuntu-latest. runs-on-slim moves the framework jobs, safe-outputs.threat-detection.runs-on the detection job, safe-outputs.runs-on the safe-output jobs, and aw.json maintenance.runs_on the maintenance workflow. require_self_hosted_runners in .github/workflows/aw.json, or --require-self-hosted-runners, fails the compile unless every generated job selects the self-hosted label or a runner group.\nWhy: Organisations that must keep compute inside their boundary need every job there, not just the agent, and a policy the compiler checks instead of a convention. Self-hosted runners are first class: rootless Copilot CLI installs without sudo, runner.topology: arc-dind for Actions Runner Controller (ARC) with Docker-in-Docker, an automatic actions/setup-node step on non-standard runners, and aw.json container_pins and action_pin_prefixes for air-gapped mirrors.\nWhen: Use it when hosted runners are not allowed. Runners must be Linux with Docker; macOS and Windows are unsupported. Labels and enforcement route jobs but do not prove a clean host: provisioning and isolation stay yours. The custom graders and drive-memory jobs always use GitHub-hosted runners, so they cannot pass enforcement, and ARC and GitHub Enterprise Server (GHES) end to end remain unconfirmed.",
      enter(dir) {
        show(dir < 0 ? LAST : 0);
      },
      steps: () => [cur, LAST],
      onNext() {
        return step(1);
      },
      onPrev() {
        return step(-1);
      },
      still() {
        show(LAST);
      },
      el,
    };
  },
});
