window.CracktroDeck.slide({
  id: "repo-commands",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // Repo Commands: one front matter line, on: /review, unfolds step by step into what the compiler writes (events,
    // first-word guard, role check, activation) while a synthetic thread narrows three comments to one run; label_command closes
    resetIndex();
    const LAST = 5;
    let stage = 0;
    const ROWS = [
      ["EVENTS", "issues · issue_comment · pull_request · pull_request_review_comment · discussion · discussion_comment", "every comment wakes the workflow"],
      ["GUARD", h("code", {}, "if: startsWith(github.event.comment.body, '/review ')"), "the command must be the first word"],
      ["ROLES", "admin · maintainer · write", "everyone else stops before the agent"],
      ["ACTIVATION", "👀 reaction · status comment · run link", "the thread shows that the run started"],
    ];
    const rows = ROWS.map(([k, v, why]) => h("div", { class: "rcx-row" }, h("b", {}, k), h("div", {}, v, h("em", {}, why))));
    const code = h(
      "div",
      { class: "rcx-code" },
      h("div", { class: "rcx-tab" }, "📄 .github/workflows/review.md"),
      h("div", { class: "rcx-line" }, h("span", { class: "k" }, "on: "), h("span", { class: "v" }, "/review")),
      h("div", { class: "rcx-arrow" }, "↓ GH AW COMPILE WRITES"),
      rows
    );
    const avatar = who => h("img", { class: "rcx-av", src: who === "ducky" ? "assets/avatars/ducky.jpg" : "assets/avatars/mona.jpg", alt: "" });
    const msg = (face, body, tag) =>
      h("div", { class: "rcx-msg" }, face, h("div", { class: "b" }, h("div", { class: "t" }, body), h("div", { class: "rcx-meta" }, h("span", { class: "rcx-ev" }, "issue_comment"), h("span", { class: "rcx-tag" }, tag))));
    const bot = (mark, ...body) => h("div", { class: "rcx-msg bot" }, h("div", { class: "rcx-gear", "aria-hidden": "true" }, mark), h("div", { class: "b" }, ...body));
    const mA = msg(avatar("mona"), ["Looks good, maybe ", h("b", {}, "/review"), " later?"], "skipped · not the first word");
    const mB = msg(avatar("ducky"), h("b", {}, "/review"), "skipped · read role");
    const mC = msg(avatar("mona"), [h("b", {}, "/review"), " focus on the cache layer"], "admitted · run starts");
    const react = h("div", { class: "rcx-react" }, "👀 1");
    const started = bot("⚙", "Agent started · ", h("u", {}, "view run"));
    const posted = bot("✓", "Review posted · comment ", h("b", {}, "/review"), " to run again");
    const TALLY = ["3 COMMENTS", "3 EVENTS", "2 STILL MATCH", "1 ADMITTED", "1 RUN", "3 COMMENTS · 1 RUN"];
    const tally = h("span", { class: "rcx-tally" });
    const thread = h("div", { class: "rcx-thread" }, h("div", { class: "rcx-th" }, h("span", {}, "ILLUSTRATIVE · SYNTHETIC THREAD"), tally), mA, mB, mC, react, started, posted);
    const foot = h("div", { class: "rcx-foot" }, "Same shape for ", h("code", {}, "label_command: deploy"), ": the label is removed when the run starts, so applying it again re-runs.");
    const show = s => {
      stage = s;
      rows.forEach((r, i) => (r.classList.toggle("on", s > i), r.classList.toggle("hl", s === i + 1)));
      code.classList.toggle("on", s >= 1);
      code.classList.toggle("all", s >= LAST);
      thread.classList.toggle("on", s >= 1);
      [mA, mB].forEach((m, i) => (m.classList.toggle("out", s >= i + 2), m.classList.toggle("hl", s === i + 2)));
      mC.classList.toggle("win", s >= 4);
      [react, started].forEach(e => e.classList.toggle("on", s >= 4));
      [posted, foot].forEach(e => e.classList.toggle("on", s >= LAST));
      tally.textContent = TALLY[s];
    };
    return {
      id: "repo-commands",
      group: "process",
      evidence: {
        kind: "issue",
        title: "Real slash and label commands",
        file: "Issue #21087 · [cloclo] fix: normalize report formatting - replace h2 headers with h3 in output templates",
        outcome: "Fixed by Copilot · PR #21106 merged",
        first: 33,
        lines: [
          "- `weekly-safe-outputs-spec-review.md` — Script Updates & Testing Details",
          "- `daily-testify-uber-super-expert.md` — Areas for Improvement, Implementation Guidelines",
          "- `daily-function-namer.md` — Agentic Implementation Plan",
          "- `daily-safe-output-optimizer.md` — Error Analysis Details",
          "- `daily-doc-healer.md` — DDUw Improvement Suggestions",
          "- `daily-doc-updater.md` — Detailed Changes & References",
          "- `daily-workflow-updater.md` — Actions Updated (full list)",
          "- `daily-safe-outputs-conformance.md` — Detailed Results & Actions, Current vs Expected Behavior",
        ],
        mark: [33],
        note: "/cloclo opened this issue; Copilot fixed it in a merged pull request (#21106).",
        href: "https://github.com/github/gh-aw/issues/21087",
        source: {
          kind: "yaml",
          file: ".github/workflows/cloclo.md",
          first: 4,
          lines: ["on:", "  slash_command:", "    name: cloclo", "    strategy: centralized", "  label_command:", "    name: cloclo", "    strategy: decentralized"],
          mark: [5, 6, 8, 9],
          note: "One slash_command and one label_command entry; the compiler expands them into the real issue, comment, pull request and discussion events.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/cloclo.md?plain=1#L4-L10",
        },
      },
      key: "commands",
      notes:
        "What: An illustrative example with a synthetic thread. Actions has no slash-command event, so gh-aw expands one line, on: /review, into the real issue, comment, pull request and discussion triggers, an if: guard that needs /review as the first word, a role check (admin, maintainer or write by default) and an eyes reaction with a status comment. Step through: three comments become three events, the guard drops the mid-sentence mention, the role check drops a read-only commenter, and one run starts. label_command works the same way and removes its label when the run starts, so applying it again re-runs.\nWhy: One line replaces a hand-written event matrix and its guards, prevents accidental runs and shows feedback in the thread.\nWhen: Use commands when people should pull an agent into a conversation on demand. For a quieter thread, status-comment: failure-only keeps the reaction and posts a short run link only if an accepted command run fails; status-comment: false turns the comment off.",
      enter(dir) {
        show(dir < 0 ? LAST : 0);
      },
      steps: () => [stage, LAST],
      onNext() {
        if (stage >= LAST) return false;
        show(stage + 1);
        sfx.pop(stage * 2);
        return true;
      },
      onPrev() {
        if (stage <= 0) return false;
        show(stage - 1);
        return true;
      },
      still() {
        show(LAST);
      },
      el: h(
        "section",
        { class: "slide rcx" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Repo commands · ChatOps · LabelOps"), h("h2", {}, letters("Slash commands compile "), h("br"), letters("into guarded triggers", "l-grad"))),
        code,
        thread,
        foot
      ),
    };
  },
});
