window.CracktroDeck.slide({
  id: "for-pms",
  scope: true,
  build: ({ OCTI, glyph, h, letters, resetIndex, sfx }) => {
    // For PMs: two clickable PM processes (feature intake, launch readiness) from the public chrizbo/agentics-beyond-code repo (MIT): habit → agent → artifact → human, with a synthetic artifact
    resetIndex();
    const icon = n => glyph(OCTI[n]);
    const COLS = ["#d29922", "#ab7df8", "#3fb950", "#4493f8"];
    const KINDS = ["HABIT", "AGENT", "ARTIFACT", "HUMAN"];
    // steps: [title, detail, icon] × 4; doc lines: [mark, label, value, cls]
    const PROCS = [
      {
        tab: ["Feature intake", "a Slack reaction becomes a scored issue"],
        steps: [
          ["React 📥 in Slack", "on any message · no form", "comment"],
          ["intake-triage", "scores it against strategy.md", "copilot"],
          ["Scored intake issue", "RICE · Kano · strategy fit", "issue"],
          ["PM decides", "accept · ask for more · park", "person"],
        ],
        doc: ["issue", "Intake: bulk export for workspace admins", "opened by the agent"],
        lines: [
          ["→", "Source", "Slack · #customer-feedback · 3 reactions", ""],
          ["R", "Reach", "~340 admins / quarter", ""],
          ["I", "Impact · Confidence", "2 (high) · 80%", ""],
          ["E", "Effort", "3 person-weeks", ""],
          ["=", "RICE score", "181 · top 10% of the backlog", "hl"],
          ["✓", "Kano · strategy fit", "Performance · pillar 2, admin self-serve", "ok"],
        ],
        idea: ["Your habits are already triggers", "Nobody fills in a form. The emoji the team already uses is the trigger; the agent does the paperwork and the PM keeps the decision."],
      },
      {
        tab: ["Launch readiness", "every Monday, against the policy"],
        steps: [
          ["Monday morning", "every launch in flight", "calendar"],
          ["launch-readiness", "reads launch-ready.md", "copilot"],
          ["Readiness report", "blockers · risk · sign-offs", "tasklist"],
          ["DRI unblocks", "chases the one missing sign-off", "person"],
        ],
        doc: ["tasklist", "Readiness: bulk export · GA in 2 weeks", "posted Monday"],
        lines: [
          ["✓", "Docs", "published to staging", "ok"],
          ["✓", "Security review", "approved", "ok"],
          ["!", "Support runbook", "draft · no owner yet", "warn"],
          ["✗", "Legal sign-off", "missing · blocks GA", "bad"],
          ["✓", "Metrics dashboard", "live", "ok"],
          ["=", "Overall risk", "medium · 1 blocker, 1 at risk", "hl"],
        ],
        idea: ["Process as code", "The launch-ready policy is a Markdown file in the repo. Change the policy in a pull request and next Monday's check follows it."],
      },
    ];
    const tabs = PROCS.map((p, i) =>
      h(
        "button",
        { class: "pm-tab", type: "button", "aria-pressed": "false", "aria-keyshortcuts": "Space Backspace", title: `${p.tab[0]} (Space/Backspace switch process)`, onclick: () => (pick(i), sfx.step()) },
        h("i", {}, String(i + 1)),
        h("div", {}, h("b", {}, p.tab[0]), h("em", {}, p.tab[1]))
      )
    );
    const stepEls = KINDS.map((k, i) => h("div", { class: `pm-st k${i}`, "--c": COLS[i] }, h("small", {}, h("span", {}), k), h("b", {}), h("em", {})));
    const docIco = h("span", {}),
      docT = h("div", {}),
      docS = h("span", { class: "pm-when" }),
      docLines = h("div", {});
    const ideaB = h("b", {}),
      ideaP = h("p", {});
    const STEP = 650;
    let sel = 0,
      t0 = 0,
      shown = -1;
    function pick(i) {
      sel = i;
      const p = PROCS[i];
      tabs.forEach((t, j) => (t.classList.toggle("on", j === i), t.setAttribute("aria-pressed", String(j === i))));
      stepEls.forEach((el, j) => {
        const [b, em, ic] = p.steps[j];
        el.classList.remove("lit");
        el.querySelector("small span").replaceWith(h("span", {}, icon(ic)));
        el.querySelector("b").textContent = b;
        el.querySelector("em").textContent = em;
      });
      docIco.replaceChildren(icon(p.doc[0]));
      docT.textContent = p.doc[1];
      docS.textContent = p.doc[2];
      docLines.replaceChildren(...p.lines.map(([m, l, v, c]) => h("div", { class: `pm-ln ${c}` }, h("i", {}, m), h("b", {}, l), h("span", {}, v))));
      ideaB.textContent = p.idea[0];
      ideaP.textContent = p.idea[1];
      t0 = 0;
      shown = -1;
    }
    return {
      group: "process",
      notes:
        "What: Two processes from the public, MIT-licensed chrizbo/agentics-beyond-code repository of gh-aw workflows for product managers; names, inputs and outputs come from it, and issue and report contents are synthetic. Click a process or press right to switch. Feature intake turns a Slack emoji reaction into a scored issue the PM decides on; launch readiness checks launches weekly against a Markdown policy.\nWhy: Agentic workflows suit non-code work too: existing habits become triggers, and the process is written as code.\nWhen: Use it when product decisions follow a repeatable routine ending in a human decision.",
      enter(dir) {
        pick(dir < 0 ? 1 : 0);
      },
      steps: () => [sel === 0 ? 0 : 1, 1],
      onNext() {
        if (sel === 0) return (pick(1), sfx.step(), true);
      },
      onPrev() {
        if (sel === 1) return (pick(0), sfx.step(), true);
      },
      tick(t) {
        if (!t0) t0 = t;
        const n = Math.floor((t - t0 - 500) / STEP);
        if (n < 0 || n === shown || n > 4 + PROCS[sel].lines.length) return;
        shown = n;
        if (n < 4) (stepEls[n].classList.add("lit"), sfx.pop(n));
        else if (n > 4) docLines.children[n - 5]?.classList.add("on");
      },
      el: h(
        "section",
        { class: "slide pm" },
        h(
          "div",
          { class: "slide-head" },
          h("div", { class: "kicker" }, "Agentics beyond code · patterns from ", h("a", { class: "pm-src", href: "https://github.com/chrizbo/agentics-beyond-code", target: "_blank", rel: "noopener" }, "chrizbo/agentics-beyond-code")),
          h("h2", {}, letters("For "), letters("PMs", "l-grad"))
        ),
        h("div", { class: "pm-tabs" }, ...tabs),
        h("div", { class: "pm-flow" }, ...stepEls),
        h("div", { class: "pm-doc" }, h("div", { class: "pm-doc-h" }, docIco, docT, docS), docLines),
        h("div", { class: "pm-idea" }, h("small", {}, "THE IDEA · FROM THE REPO"), ideaB, ideaP),
        h("div", { class: "pm-cap" }, "Workflows and ideas from chrizbo/agentics-beyond-code (MIT) · issue and report contents synthetic")
      ),
    };
  },
});
