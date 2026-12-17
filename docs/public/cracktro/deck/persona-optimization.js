window.CracktroDeck.slide({
  id: "persona-optimization",
  scope: true,
  build: ({ deckChildren, h, resetIndex, sfx, svgElement }) => {
    // Personas test the guide. Agent fixes it.: Agent Persona Explorer scores /agentic-workflows answers and probes the 8,000-byte prefix (guide style, measured)
    resetIndex();
    const PERSONAS = ["Backend Engineer", "Frontend Developer", "DevOps Engineer", "QA Tester", "Product Manager", "Program Manager", "Designer", "Legal / Compliance", "Information Worker"];
    const PERSON = "M12 2.5a5.5 5.5 0 0 1 3.096 10.047 9.005 9.005 0 0 1 5.9 8.181.75.75 0 1 1-1.499.044 7.5 7.5 0 0 0-14.993 0 .75.75 0 0 1-1.5-.045 9.005 9.005 0 0 1 5.9-8.18A5.5 5.5 0 0 1 12 2.5ZM8 8a4 4 0 1 0 8 0 4 4 0 0 0-8 0Z";
    const chips = PERSONAS.map((p, i) => {
      const c = h("div", { class: "gd-box gdp-chip", style: { top: `${60 + i * 58}px` } }, p);
      c.prepend(...deckChildren(svgElement("svg", { viewBox: "0 0 24 24" }, svgElement("path", { d: String(PERSON) }))));
      return c;
    });
    const STEPS = [
      ["Role-play", "A persona asks /agentic-workflows for a workflow"],
      ["Score", "trigger, tools, security, clarity, completeness"],
      ["Probe", "Ask again with only the first 8,000 bytes"],
      ["Report", "A daily issue lists weak or lost rules"],
      ["Fix", "An agent moves lost rules up; the next run re-scores"],
    ];
    const steps = STEPS.map(([a, b], i) => h("div", { class: "gd-box gdp-step", style: { top: `${60 + i * 104}px` } }, h("b", {}, String(i + 1)), h("strong", {}, a), h("span", {}, b)));
    const KPI = [
      [133, "persona reports"],
      [25, "fixed by merged PRs, 22 by Copilot"],
      [23, "PRs changed agent guidance"],
      [0, "personas \u00d7 score dimensions", "9\u00d75"],
    ];
    const vals = KPI.map(([v, , s]) => h("b", {}, s || "0"));
    const kpis = KPI.map(([, l], i) => h("div", { class: "gd-box gdp-kpi", style: { left: `${1110 + (i % 2) * 286}px`, top: `${60 + Math.floor(i / 2) * 166}px` } }, vals[i], h("span", {}, l)));
    const STEP = 1150;
    let t0 = 0,
      last = 0,
      k = -1;
    const chipEv = [
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real persona: Backend Engineer",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 105,
        lines: ["", "1. **Backend Engineer** - Works with APIs, databases, deployment automation", "2. **Frontend Developer** - Focuses on UI testing, build processes, deployment previews"],
        mark: [106],
        note: "Backend Engineer is persona 1 of the 9 in the workflow's Full Persona Pool, which each daily run rotates through.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L105-L107",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real persona: Frontend Developer",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 106,
        lines: [
          "1. **Backend Engineer** - Works with APIs, databases, deployment automation",
          "2. **Frontend Developer** - Focuses on UI testing, build processes, deployment previews",
          "3. **DevOps Engineer** - Manages CI/CD pipelines, infrastructure, monitoring",
        ],
        mark: [107],
        note: "Frontend Developer is persona 2 of the 9 in the workflow's Full Persona Pool, which each daily run rotates through.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L106-L108",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real persona: DevOps Engineer",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 107,
        lines: [
          "2. **Frontend Developer** - Focuses on UI testing, build processes, deployment previews",
          "3. **DevOps Engineer** - Manages CI/CD pipelines, infrastructure, monitoring",
          "4. **QA Tester** - Automates testing, bug reporting, test coverage analysis",
        ],
        mark: [108],
        note: "DevOps Engineer is persona 3 of the 9 in the workflow's Full Persona Pool, which each daily run rotates through.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L107-L109",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real persona: QA Tester",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 108,
        lines: [
          "3. **DevOps Engineer** - Manages CI/CD pipelines, infrastructure, monitoring",
          "4. **QA Tester** - Automates testing, bug reporting, test coverage analysis",
          "5. **Product Manager** - Tracks product features, reviews metrics, coordinates releases",
        ],
        mark: [109],
        note: "QA Tester is persona 4 of the 9 in the workflow's Full Persona Pool, which each daily run rotates through.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L108-L110",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real persona: Product Manager",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 109,
        lines: [
          "4. **QA Tester** - Automates testing, bug reporting, test coverage analysis",
          "5. **Product Manager** - Tracks product features, reviews metrics, coordinates releases",
          "6. **Program Manager** - Coordinates cross-team milestones, schedules, and dependency tracking",
        ],
        mark: [110],
        note: "Product Manager is persona 5 of the 9 in the workflow's Full Persona Pool, which each daily run rotates through.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L109-L111",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real persona: Program Manager",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 110,
        lines: [
          "5. **Product Manager** - Tracks product features, reviews metrics, coordinates releases",
          "6. **Program Manager** - Coordinates cross-team milestones, schedules, and dependency tracking",
          "7. **Designer** - Manages design systems, accessibility checks, visual asset reviews",
        ],
        mark: [111],
        note: "Program Manager is persona 6 of the 9 in the workflow's Full Persona Pool, which each daily run rotates through.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L110-L112",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real persona: Designer",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 111,
        lines: [
          "6. **Program Manager** - Coordinates cross-team milestones, schedules, and dependency tracking",
          "7. **Designer** - Manages design systems, accessibility checks, visual asset reviews",
          "8. **Legal / Compliance** - Tracks license compliance, policy files, and security disclosures",
        ],
        mark: [112],
        note: "Designer is persona 7 of the 9 in the workflow's Full Persona Pool, which each daily run rotates through.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L111-L113",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real persona: Legal / Compliance",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 112,
        lines: [
          "7. **Designer** - Manages design systems, accessibility checks, visual asset reviews",
          "8. **Legal / Compliance** - Tracks license compliance, policy files, and security disclosures",
          "9. **Information Worker** - Manages documentation, knowledge bases, meeting notes, and internal wikis",
        ],
        mark: [113],
        note: "Legal / Compliance is persona 8 of the 9 in the workflow's Full Persona Pool, which each daily run rotates through.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L112-L114",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real persona: Information Worker",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 113,
        lines: ["8. **Legal / Compliance** - Tracks license compliance, policy files, and security disclosures", "9. **Information Worker** - Manages documentation, knowledge bases, meeting notes, and internal wikis", ""],
        mark: [114],
        note: "Information Worker is persona 9 of the 9 in the workflow's Full Persona Pool, which each daily run rotates through.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L113-L115",
      }),
    ];
    const loopEv = CracktroDeck.evidence({
      kind: "yaml",
      title: "Real daily trigger",
      file: ".github/workflows/agent-persona-explorer.md",
      first: 4,
      lines: ["description: Explores agentic-workflows skill behavior by generating software personas and analyzing responses to common automation tasks", "on: daily", "max-daily-ai-credits: 10000", "model: router/economy"],
      mark: [5],
      note: "on: daily runs Agent Persona Explorer once a day, under a daily AI-credit budget.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L4-L7",
    });
    const stepEv = [
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real persona-evaluator call",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 217,
        lines: [
          "{{#if experiments.skill_sub_agent_strategy_prefix_v1 == 'batch' }}",
          "Invoke the Pi `persona-evaluator` sub-agent with the `subagent` tool once for all 3-4 selected scenarios. Require one recommendation per scenario, and then record and score each response using the structured template above.",
          "{{#else}}",
          "Invoke the Pi `persona-evaluator` sub-agent with the `subagent` tool once per selected scenario, presenting it as a request from that persona. Record and score each response using the structured template above.",
          "{{/if}}",
        ],
        mark: [220],
        note: "Each scenario goes to an isolated persona-evaluator sub-agent, presented as a request from that persona.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L217-L221",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real five score dimensions",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 202,
        lines: ['  "scores": {', '    "trigger_appropriateness": null,', '    "tool_selection_accuracy": null,', '    "security_practices": null,', '    "prompt_clarity": null,', '    "completeness": null', "  },"],
        mark: [203, 205, 207],
        note: "Every answer is scored on trigger, tools, security, prompt clarity and completeness.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L202-L208",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real prefix probe",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 248,
        lines: [
          "Use one successfully evaluated scenario as the full-guidance baseline; request",
          "one additional, fresh isolated `persona-evaluator` invocation with",
          "`guidance_mode: prefix_8000` and the identical scenario. Pass no full-response",
          "rationale, ambient `AGENTS.md` content, skill inventories or shared conversation",
          "history. Do not add a scenario or alter the four initial baseline tasks. If none",
          "succeeded, report the probe unavailable without scores.",
        ],
        mark: [249, 250],
        note: "One scenario is asked again with only the first 8,000 bytes of guidance, holding everything else fixed.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L248-L253",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real report issue output",
        file: ".github/workflows/agent-persona-explorer.md",
        first: 47,
        lines: ["safe-outputs:", "  create-issue:", '    title-prefix: "Skill Persona Exploration - "', '    labels: ["agent-research", "scooby-snack", "backlog:reports"]', "    max: 1", "    close-older-issues: true", "    expires: 2d"],
        mark: [48, 49],
        note: "The run publishes its findings as one daily issue through the create-issue safe output.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L47-L53",
      }),
      CracktroDeck.evidence({
        kind: "issue",
        title: "Real persona and prefix evals",
        file: "Issue #48034 · Agent Persona Exploration - 2026-07-25",
        outcome: "Fixed by Copilot · PR #48093 merged",
        first: 8,
        lines: [
          "- Non-technical persona requests mapped cleanly to documented `schedule` and scoped `pull_request` patterns.",
          "- The strongest responses consistently specified report windows, path scoping, dedup keys, and explicit `noop` rules.",
          "- Security posture was consistently strong: read-only agent permissions and GitHub writes routed through safe outputs.",
          "- Compliance scenarios were especially well covered, including duplicate suppression before escalation.",
          "- Ambiguity appeared mainly when a scenario could be either PR-driven or scheduled, reducing completeness.",
          "",
          "### Top Patterns",
          "1. Most common triggers: `pull_request` with tight `paths:` filters, and `schedule` plus `workflow_dispatch` for digests.",
        ],
        mark: [8],
        note: "Agent Persona Explorer opened this issue; Copilot fixed it in a merged pull request (#48093).",
        href: "https://github.com/github/gh-aw/issues/48034",
        source: {
          kind: "yaml",
          file: ".github/workflows/agent-persona-explorer.md",
          first: 64,
          lines: [
            "evals:",
            "  - id: personas_generated",
            "    question: Did the agent generate software personas for exploring custom agent behavior?",
            "  - id: analysis_produced",
            "    question: Was an analysis produced comparing agent responses across different automation tasks?",
            "  - id: prefix_comprehension",
            "    question: Did the agent compare one identical persona scenario under full and first-8000-UTF-8-byte guidance, record missing constraints/routes and quality deltas separately from invocation failures, and recommend density improvements supported by evidence?",
          ],
          mark: [65, 69],
          note: "Each daily run is graded on whether it generated personas and compared answers from the full guide with answers from only its first 8,000 bytes.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/agent-persona-explorer.md?plain=1#L64-L70",
        },
      }),
    ];
    const barEv = CracktroDeck.evidence({
      kind: "markdown",
      title: "Real 8,000-byte budget",
      file: ".github/workflows/agent-persona-explorer.md",
      first: 83,
      lines: [
        "- Test information availability as well as response quality. Copilot CLI",
        "  prompt-file queries may expose only the first **8,000 UTF-8 bytes**.",
        "  Run the [paired prefix probe](#paired-prefix-probe) on one selected scenario,",
        "  holding task, persona, model and scoring rubric fixed.",
        "- Inspect whether objective, constraints, task routes, verification and stop",
        "  conditions fit within **7,500 bytes including frontmatter**. Prefer short",
        "  grammatical imperatives and precise terms; never reward lost safety,",
        "  ambiguous shorthand or lower bytes at the expense of correct behavior.",
      ],
      mark: [84, 88],
      note: "Prompt-file queries may expose only the first 8,000 UTF-8 bytes, so the guide's critical rules must fit in its first 7,500.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L83-L90",
    });
    const at = (b, left, top) => (Object.assign(b.style, { position: "absolute", left: `${left}px`, top: `${top}px`, zIndex: 5 }), b);
    return {
      group: "platform",
      under: "intent",
      id: "persona-optimization",
      notes:
        "What: Agent Persona Explorer, a daily workflow, role-plays a persona such as a backend engineer, a designer or a compliance lead, asks /agentic-workflows for a workflow, scores the answer on five dimensions and asks again with only the first 8,000 bytes of the agent file. Measured on 15 Nov 2026: 133 reports in total from 8 Jun to 15 Nov 2026, 25 closed by merged pull requests, 22 of them by Copilot and 23 changing agent guidance; the agent file is 17,035 bytes. The persona order and the loop are an illustrative, simplified example.\nWhy: People phrase the same need in many ways. Personas catch guidance that works for only one kind of user, and the prefix probe catches rules a truncated prompt loses.\nWhen: Use persona evaluation when one agent serves many kinds of users, and keep its most important rules in the first bytes.",
      enter() {
        t0 = last = 0;
        k = -1;
        chips.forEach(c => c.classList.remove("on"));
        steps.forEach(s => s.classList.remove("on"));
        KPI.forEach(([v, , s], i) => s || (vals[i].textContent = "0"));
      },
      tick(t) {
        if (!t0) t0 = t + 900;
        if (t - last < 110) return;
        last = t;
        const e = t - t0;
        if (e < 0) return;
        const f = Math.min(1, e / 1400),
          ease = 1 - (1 - f) ** 3;
        KPI.forEach(([v, , s], i) => s || (vals[i].textContent = String(Math.round(v * ease))));
        const n = Math.floor(e / STEP);
        if (n === k) return;
        k = n;
        const s = n % STEPS.length,
          p = Math.floor(n / STEPS.length) % PERSONAS.length;
        chips.forEach((c, i) => c.classList.toggle("on", i === p));
        steps.forEach((el, i) => el.classList.toggle("on", i === s));
        if (s === 4) sfx.review();
        else sfx.pop(s);
      },
      el: h(
        "section",
        { class: "slide gd gdp" },
        h(
          "div",
          { class: "gd-head" },
          h("div", { class: "kicker" }, "Agent Persona Explorer · optimizing /agentic-workflows"),
          h("h2", {}, "Personas test the guide. ", h("em", {}, "Agent fixes it.")),
          h("p", {}, "Every day a persona asks ", h("code", {}, "/agentic-workflows"), " for a workflow; the answer is scored and probed against the first 8,000 bytes, and gaps become issues.")
        ),
        h(
          "div",
          { class: "gd-board" },
          h("div", { class: "gd-lab", style: { left: "40px", top: "26px" } }, "9 personas"),
          chips,
          h("div", { class: "gd-lab", style: { left: "460px", top: "26px" } }, "Daily loop"),
          steps,
          h("div", { class: "gd-lab", style: { left: "1110px", top: "26px" } }, "Measured"),
          kpis,
          h("div", { class: "gd-lab", style: { left: "1110px", top: "410px" } }, "agentic-workflows agent file"),
          h("div", { class: "gdp-bar" }, h("i")),
          h("div", { class: "gdp-bl", style: { left: "1110px", width: "556px", display: "flex", justifyContent: "space-between" } }, h("span", {}, "first 8,000 B probed"), h("span", {}, "17,035 B")),
          chipEv.map((b, i) => at(b, 412, 65 + i * 58)),
          at(loopEv, 604, 12),
          stepEv.map((b, i) => at(b, 1067, 86 + i * 104)),
          at(barEv, 1630, 400)
        ),
        h("div", { class: "gd-cap" }, "MEASURED · snapshot 15 Nov 2026 · reports 8 Jun\u201315 Nov 2026 (160 d) · personas and loop illustrative")
      ),
    };
  },
});
