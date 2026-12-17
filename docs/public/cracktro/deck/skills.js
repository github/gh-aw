window.CracktroDeck.slide({
  id: "skills",
  scope: true,
  build: ({ aw, h, letters, resetIndex, sfx }) => {
    // Skills: a pull request marked ready for review calls the Matt Pocock Skills Reviewer; its five commit-pinned skills install on demand for that run, the unified agent session (UAS) records skill.inventory, skill.invoked and the review comment as events exported to OpenTelemetry, and the next agent fixes the comment; one purple wire joins the skill.invoked event to the comment it produced
    resetIndex();
    const SK = ["diagnosing-bugs", "tdd", "improve-codebase-architecture", "grill-with-docs", "codebase-design"];
    const TRACE = 1; // tdd
    const LAST = 3;
    // Show evidence beside each flow node, in DOM order: the pull request timeline, then the session trace
    const EVB = [
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real skills-reviewer trigger",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 29,
        lines: ['"on":', "  pull_request:", "    paths-ignore:", '    - "*.md"', "    - docs/**", "    - .changeset/**", "    - scratchpad/**", "    types:", "    - ready_for_review", "  slash_command:"],
        mark: [36, 37],
        note: "Marking a pull request ready for review starts the reviewer; a slash command in a comment calls it again.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L29-L38",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real run-started message",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 60,
        lines: [
          "  messages:",
          '    footer: "> 🧠 *Reviewed using Matt Pocock\'s skills by [{workflow_name}]({run_url})*{ai_credits_suffix}{history_link}"',
          "    run-failure: 🧠 [{workflow_name}]({run_url}) {status} during the skills-based review.",
          "    run-started: 🧠 [{workflow_name}]({run_url}) is reviewing this {event_type} using Matt Pocock's engineering skills...",
          "    run-success: 🧠 [{workflow_name}]({run_url}) has completed the skills-based review. ✅",
        ],
        mark: [63],
        note: "When a run starts, the reviewer posts this message on the pull request, so people see it is reviewing.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L60-L64",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real skill-prefixed review comment",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 254,
        lines: [
          "```bash",
          'printf \'%s\' \'{"path":"path/to/file.ts","line":42,"pull_request_number":123,"body":"**[/tdd]** Specific issue and fix."}\' | safeoutputs create_pull_request_review_comment .',
          "```",
          "",
          "Encode apostrophes in JSON strings as `\\u0027`; use valid JSON escapes for newlines and other control characters, never shell double quotes. Prefix the brief visible finding with the relevant skill name, use a `<details>` block for longer examples, and end with `@copilot please address this.` Keep at most 10 high-impact comments.",
        ],
        mark: [255, 258],
        note: "Each finding is an inline review comment that names its skill and ends by asking @copilot to address it.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L254-L258",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real @copilot mention allowlist",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 57,
        lines: ["  mentions:", "    allowed:", '    - "@copilot"'],
        mark: [59],
        note: "The mentions allowlist keeps @copilot live in the comment, so it hands the fix to the Copilot coding agent.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L57-L59",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real follow-up contract",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 86,
        lines: ["## Completion Contract", "", "A completed review is successful with `APPROVE`, `COMMENT`, or `REQUEST_CHANGES`. Author changes requested by the review are follow-up work, not an incomplete review."],
        mark: [88],
        note: "Fixing what the review asks for is follow-up work for the author or the next agent, who then resolves the conversation.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L86-L88",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real commit-pinned skills",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 66,
        lines: [
          "    max: 1",
          "skills:",
          "- mattpocock/skills/diagnosing-bugs@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d",
          "- mattpocock/skills/tdd@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d",
          "- mattpocock/skills/improve-codebase-architecture@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d",
          "- mattpocock/skills/grill-with-docs@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d",
          "- mattpocock/skills/codebase-design@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d",
        ],
        mark: [67, 69],
        note: "The workflow declares five skills, each pinned to a commit; the activation job installs them for this run only.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L66-L72",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real skill.inventory event",
        file: "docs/src/content/docs/specs/unified-agent-session-specification.md",
        first: 1080,
        lines: [
          "| `subagent.request` | A sub-agent inference observation with `agentId`, `invocationId`, model, and the available input, output, cache-read, and cache-write token counts. It provides the per-request evidence used to correlate proxy accounting. |",
          "| `prompt.system`, `prompt.user` | Split activation prompt file contents with source provenance, when available; omitted from default summaries. |",
          "| `skill.inventory`, `skill.conflict` | Activation inventory of available skills and deterministic exact-name/scope conflicts from `skill_inventory.json`. Similar names are not automatically conflicts; conflict reports are advisory and do not assert which skill an engine selected. Absent inventory means unavailable evidence, not an empty installation. |",
        ],
        mark: [1082],
        note: "The unified agent session records the installed skills as a skill.inventory event from skill_inventory.json.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/unified-agent-session-specification.md?plain=1#L1080-L1082",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real Copilot engine",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 9,
        lines: ["model: router/economy", "engine:", "  id: copilot", "  copilot-sdk: true", "  max-continuations: 6"],
        mark: [11],
        note: "The agent job runs the Copilot engine, which reviews the diff with the installed skills.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L9-L13",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real skill.invoked event",
        file: "docs/src/content/docs/specs/unified-agent-session-specification.md",
        first: 1083,
        lines: [
          "| `skill.invoked`, `skill.context_delivered_ref` | Native agent observations of selected skill and delivered context reference, respectively. Only explicit engine observations establish usage; skill contents and unrecognized payload fields are excluded from the unified projection. Engines without such events have unknown usage, not zero usage. |",
          "| `mcp.rpc.request`, `mcp.rpc.response` | MCPG `REQUEST`/`RESPONSE` or `rpc_request`/`rpc_response`, with flat RPC metadata and error code/message. An agent-phase `mcp-logs/rpc-messages.jsonl` response with direction `IN`, a nonempty server ID, and structured error code `-32006` records `integrityBelowMinimum: true` and retains only the error code, not its message or details. The observation does not establish why a task was incomplete; missing observations do not prove that no denial occurred. |",
          "| `mcp.difc.filtered`, `mcp.guard.blocked` | DIFC and guard-policy diagnostics; no inferred successful tool outcome. |",
        ],
        mark: [1083],
        note: "A skill.invoked event records the skill the agent actually selected, observed by the engine, not inferred.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/unified-agent-session-specification.md?plain=1#L1083-L1085",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real review-comment safe output",
        file: ".github/workflows/mattpocock-skills-reviewer.md",
        first: 49,
        lines: ["safe-outputs:", "  request-continuation:", "    max: 1", "  add-comment:", "    hide-older-comments: true", "    max: 1", "  create-pull-request-review-comment:", "    max: 10"],
        mark: [55, 56],
        note: "Review comments are a declared safe output, recorded in the session as a safe_output.result event.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L49-L56",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real OpenTelemetry session logs",
        file: "docs/src/content/docs/reference/compiler-enterprise-environment-controls.md",
        first: 152,
        lines: [
          "Each retained event is a structured log body with `type`, `data`, optional",
          "`timestamp`, and provenance. Filter on the `gh-aw.session.event_type` log",
          "attribute or the `gh-aw.session` instrumentation scope. Records carry the",
          "existing trace/span IDs when valid, so vendors can correlate session metadata",
          "with traces. Resource attributes report the compact format version, included",
          "and omitted event counts, oversized source lines, and truncation.",
        ],
        mark: [153],
        note: "Each session event is exported as an OpenTelemetry log record you can filter on gh-aw.session.event_type.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/compiler-enterprise-environment-controls.md?plain=1#L152-L157",
      }),
    ];
    const ic = n => h("i", {}, aw.iconSvg(n, "currentColor"));
    const ev = (icon, evb, ...kids) => h("div", { class: "skl-ev" }, ic(icon), h("span", {}, ...kids), evb);
    const e1 = ev("pr", EVB[0], h("b", {}, "Marked ready for review"));
    const e2 = ev("comment", EVB[1], "🧠 ", h("b", {}, "Matt Pocock Skills Reviewer"), " is reviewing this pull request…");
    const cmP = h("p", {}, h("s", {}, "[/tdd]"), "The empty-input fix has no regression test; add one that fails without it. ", h("u", {}, "@copilot please address this."));
    const card = h(
      "div",
      { class: "skl-rv" },
      h("div", { class: "skl-rvh" }, h("i", {}, "REQUEST_CHANGES"), "pkg/timeutil/parse.go · line 42", h("em", {}, "✓ resolved"), EVB[2]),
      h("div", { class: "skl-diff" }, h("div", { class: "del" }, '-   if s == "" { return Window{}, nil }'), h("div", { class: "add" }, '+   if s == "" { return Window{}, ErrEmpty }')),
      cmP
    );
    const e3 = ev("branch", EVB[3], h("b", {}, "Copilot"), " pushed 1 commit ", h("code", {}, "test: empty window returns ErrEmpty"));
    const e4 = ev("check", EVB[4], h("b", {}, "Conversation resolved"));
    e4.classList.add("ok");
    const paneP = h("div", { class: "skl-pane skl-pr" }, h("div", { class: "skl-tab" }, "fix: empty window returns ErrEmpty", h("span", {}, "pull request")), h("div", { class: "skl-tl" }, e1, e2, card, e3, e4));

    const row = (...kids) => h("div", { class: "skl-row" }, ...kids);
    const skRows = SK.map(n => row("  ↓ ", h("b", {}, n.padEnd(31)), h("u", {}, "@4ae2317")));
    const inv = row(h("em", {}, "skill.inventory"), "     5 skills · sha256 digests", EVB[6]);
    const act = h("div", { class: "skl-sec" }, h("div", { class: "skl-job" }, "activation job · this run only"), row(h("s", {}, "$ gh skill install mattpocock/skills --pin"), EVB[5]), skRows, inv);
    const invoked = row(h("em", {}, "skill.invoked"), "       ", h("b", {}, "tdd"), EVB[8]);
    const out = row(h("em", {}, "safe_output.result"), "  ", h("s", {}, "create_pull_request_review_comment"), EVB[9]);
    const agt = h("div", { class: "skl-sec" }, h("div", { class: "skl-job" }, "agent job · copilot", EVB[7]), invoked, out);
    const paneT = h(
      "div",
      { class: "skl-pane skl-tr" },
      h("div", { class: "skl-tab" }, "mattpocock-skills-reviewer", h("span", {}, "session trace · UAS")),
      act,
      agt,
      h("div", { class: "skl-foot" }, "each event → an OpenTelemetry log record · ", h("b", {}, "gh-aw.session.event_type"), EVB[10])
    );
    const labs = [
      [110, "1", "the pull request"],
      [1070, "2", "the session behind it"],
    ].map(([x, n, t]) => h("div", { class: "skl-lab", style: { left: `${x}px` } }, h("b", {}, n), t));
    const NS = "http://www.w3.org/2000/svg";
    const sv = (tag, attrs) => {
      const e = document.createElementNS(NS, tag);
      for (const k in attrs) e.setAttribute(k, attrs[k]);
      return e;
    };
    const wire = sv("path", { class: "skl-w", pathLength: 1 }),
      ports = [0, 1].map(() => sv("circle", { class: "skl-port", r: 7 })),
      dot = sv("circle", { class: "skl-dot", r: 6 });
    const svg = sv("svg", { class: "skl-svg", viewBox: "0 0 1920 1080", "aria-hidden": "true" });
    [wire, ...ports, dot].forEach(e => svg.appendChild(e));
    const el = h(
      "section",
      { class: "slide skl" },
      h(
        "div",
        { class: "slide-head" },
        h("div", { class: "kicker" }, "Matt Pocock Skills Reviewer · real workflow · synthetic pull request"),
        h("h2", {}, letters("Skills install on demand "), h("br"), letters("and show up in the session", "l-grad"))
      ),
      labs,
      paneP,
      paneT,
      svg
    );

    // wire anchors come from the laid-out rows (offsets are in unscaled stage pixels)
    let geo = null;
    const at = n => {
      let x = 0,
        y = 0;
      for (let e = n; e && e !== el; e = e.offsetParent) ((x += e.offsetLeft), (y += e.offsetTop));
      return [x, y];
    };
    const measure = () => {
      if (geo || !el.offsetWidth) return;
      const tx = at(paneT)[0],
        ty = at(invoked)[1] + invoked.offsetHeight / 2,
        cx = at(paneP)[0] + paneP.offsetWidth,
        cy = at(cmP)[1] + 26;
      wire.setAttribute("d", `M${tx} ${ty} C${tx - 34} ${ty} ${cx + 34} ${cy} ${cx} ${cy}`);
      [
        [tx, ty],
        [cx, cy],
      ].forEach(([x, y], i) => (ports[i].setAttribute("cx", x), ports[i].setAttribute("cy", y)));
      geo = wire.getTotalLength();
    };

    let st = 0,
      t0 = 0;
    const show = (n, instant) => {
      st = n;
      measure();
      if (instant) el.classList.add("skl-nt");
      [paneT, labs[1]].forEach(e => e.classList.toggle("dim", n < 1));
      act.classList.toggle("off", n < 1);
      agt.classList.toggle("off", n < 2);
      card.classList.toggle("off", n < 2);
      card.classList.toggle("hot", n >= 2);
      card.classList.toggle("done", n >= 3);
      [e3, e4].forEach(e => e.classList.toggle("off", n < 3));
      skRows.forEach((r, i) => r.classList.toggle("hot", n >= 2 && i === TRACE));
      invoked.classList.toggle("hot", n >= 2);
      wire.classList.toggle("on", n >= 2);
      ports.forEach(p => p.classList.toggle("on", n >= 2));
      dot.classList.remove("on");
      t0 = 0;
      if (instant) (void el.offsetWidth, el.classList.remove("skl-nt"));
      else if (n === 1) sfx.compile();
      else if (n === 2) (sfx.route(1), sfx.review());
      else if (n === 3) (sfx.pop(5), sfx.notify(false));
    };
    return {
      id: "skills",
      group: "engineering",
      key: "skills",
      notes:
        "What: gh-aw's real Matt Pocock Skills Reviewer workflow, using skills from the public mattpocock/skills repository; the pull request, diff, comment and fix are synthetic (illustrative). A skill is a folder with a SKILL.md that teaches an agent one practice. Marking a pull request ready for review calls the reviewer. Its activation job installs the five skills it declares on demand, each pinned to a commit with gh skill install --pin, for that run only. The unified agent session (UAS) records them: skill.inventory lists what was installed, skill.invoked shows the skill the agent actually used, and safe_output.result records the review comment it produced. Each event is exported to OpenTelemetry as a log record. Then the next agent, here Copilot, or a human fixes the comment and resolves it.\nWhy: Know-how arrives only when a review needs it, at a reviewed version, and the session shows which skill was used, not just which were installed, next to the output it produced.\nWhen: Use skills to bring a practice such as test-driven development into reviews, and query their events in your OpenTelemetry backend to see which skills are used.",
      enter(dir) {
        show(dir < 0 ? LAST : 0, true);
      },
      steps: () => [st, LAST],
      onNext() {
        if (st >= LAST) return false;
        show(st + 1, CracktroDeck.reducedMotion());
        return true;
      },
      onPrev() {
        if (st <= 0) return false;
        show(st - 1, true);
        return true;
      },
      still() {
        show(LAST, true);
      },
      tick(t) {
        if (!geo) {
          measure();
          if (geo) show(st, true);
        }
        if (st < 2 || !geo || CracktroDeck.reducedMotion()) return;
        if (!t0) t0 = t;
        // after the wire finishes drawing, a dot runs from the skill.invoked event to the comment every 3.2 s
        const u = (t - t0 - 900) % 3200;
        if (u < 0 || u > 1400) return void dot.classList.remove("on");
        const p = wire.getPointAtLength(geo * aw.ease(u / 1400));
        dot.setAttribute("cx", p.x);
        dot.setAttribute("cy", p.y);
        dot.classList.add("on");
      },
      el,
    };
  },
});
