window.CracktroDeck.slide({
  id: "workflow-maintenance",
  scope: true,
  build: ({ aw, h, letters, resetIndex, sfx }) => {
    // Workflow Maintenance: one gh aw upgrade --create-pull-request runs four stages (refresh setup, codemods, action pins, compile with the safe-update check against the lock's gh-aw-manifest) into one reviewable pull request; with --org the same pass opens one pull request per repository; synthetic repository and organization
    resetIndex();
    const F = {
      skill: ".github/skills/agentic-workflows/SKILL.md",
      setup: ".github/workflows/copilot-setup-steps.yml",
      triage: ".github/workflows/triage.md",
      docs: ".github/workflows/daily-docs.md",
      pins: ".github/aw/actions-lock.json",
      tlock: ".github/workflows/triage.lock.yml",
      dlock: ".github/workflows/daily-docs.lock.yml",
    };
    // the four stages gh aw upgrade runs, in order (pkg/cli/upgrade_command.go)
    const STAGES = [
      { t: "Refresh setup", what: "dispatcher skill and Copilot setup steps follow the new CLI", alias: "like gh aw init", files: [F.skill, F.setup] },
      { t: "Apply codemods", what: "deprecated front matter rewritten in every workflow", alias: "= gh aw fix --write", files: [F.triage, F.docs] },
      { t: "Refresh action pins", what: "action SHAs re-resolved and pinned", alias: "--no-actions skips", files: [F.pins] },
      { t: "Recompile", what: "lock files regenerated; new secrets or actions vs the lock's manifest need --approve", alias: "= gh aw compile", files: [F.tlock, F.dlock] },
    ];
    const SAY = [
      "One command upgrades a repository. Press Space to watch what it does.",
      "Stage 1 refreshes the dispatcher skill and the Copilot setup steps.",
      "Stage 2 applies codemods: deprecated front matter is rewritten, as gh aw fix --write would.",
      "Stage 3 refreshes the action pins in actions-lock.json.",
      "Stage 4 recompiles every lock file and checks it against the old lock's manifest: nothing new to approve.",
      "Everything lands in one pull request with a summary and release highlights. You review it and merge.",
      "With --org, the same pass opens one pull request in every repository that has agentic workflows.",
    ];
    const N = SAY.length - 1;
    const REPOS = ["api", "web", "docs", "infra", "mobile", "billing", "search", "cli"];

    const cmd = h("div", { class: "wm-cmd" }, h("b", {}, "$ "), h("span", { class: "wm-cmd-t" }, "gh aw upgrade --create-pull-request"), h("small", {}, "SYNTHETIC REPO · acme/app"));
    const cmdT = cmd.querySelector(".wm-cmd-t");

    const cards = STAGES.map((s, i) =>
      h("div", { class: "wm-st", role: "listitem" }, h("i", { class: "wm-n" }, String(i + 1)), h("div", {}, h("b", {}, s.t), h("p", {}, s.what)), h("code", {}, s.alias), h("span", { class: "wm-ok", "aria-hidden": "true" }, "✓"))
    );
    const stages = h("div", { class: "wm-stages", role: "list", "aria-label": "The four stages gh aw upgrade runs" }, cards);

    const rows = [];
    STAGES.forEach((s, i) =>
      s.files.forEach(f => {
        const r = h("div", { class: "wm-f" }, h("i", {}, String(i + 1)), h("span", {}, f), h("em", {}, "Modified"));
        rows.push({ r, stage: i + 1 });
      })
    );
    const state = h("span", { class: "wm-state" }, "Draft");
    const check = h("div", { class: "wm-chk" }, h("b", { "aria-hidden": "true" }, "⛨"), h("span", {}, "Safe update: no new secrets, no new actions, no pull_request_target"));
    const notes = h("div", { class: "wm-hl" }, h("b", {}, "Release highlights"), h("span", {}, "what changed in this gh-aw release, from its notes"));
    const prIc = h("span", { class: "wm-pr-ic", "aria-hidden": "true" }, aw.iconSvg("pr", "currentColor"));
    const pr = h(
      "div",
      { class: "wm-pr" },
      h("div", { class: "wm-pr-h" }, prIc, h("b", {}, "Upgrade agentic workflows (gh aw vX.Y.Z)"), state),
      h("div", { class: "wm-pr-b" }, h("code", {}, "upgrade-agentic-workflows"), " → ", h("code", {}, "main")),
      h("div", { class: "wm-pr-s" }, "Changed workflows and artifacts"),
      h(
        "div",
        { class: "wm-fs", role: "list", "aria-label": "Files the upgrade changed, by stage" },
        rows.map(x => (x.r.setAttribute("role", "listitem"), x.r))
      ),
      check,
      notes
    );

    const tiles = REPOS.map(n => h("div", { class: "wm-rp" }, h("b", {}, "acme/" + n), h("span", {}, "Upgrade agentic workflows"), h("em", {}, "PR open")));
    const org = h(
      "div",
      { class: "wm-org", "aria-label": "Synthetic organization: one upgrade pull request per repository" },
      h("div", { class: "wm-org-h" }, "acme", h("small", {}, "SYNTHETIC ORG · REPOS WITH AGENTIC WORKFLOWS")),
      h("div", { class: "wm-grid" }, tiles),
      h("p", { class: "wm-org-f" }, "Each pull request carries its own summary and safe-update check; each repository reviews its own.")
    );

    const say = h("p", { class: "wm-say", "aria-live": "polite" }, SAY[0]);

    const el = h(
      "section",
      { class: "slide wm" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Workflow maintenance · versioned software, not disposable prompts"), h("h2", { class: "wm-h" }, letters("One command, "), letters("one pull request", "l-grad"))),
      cmd,
      stages,
      org,
      pr,
      say
    );

    const HOLD = 3400,
      START = 1600;
    let step = 0,
      at = 0,
      now = 0,
      auto = true;
    const go = (s, quiet) => {
      step = s;
      at = now;
      cards.forEach((c, i) => {
        c.classList.toggle("on", i === s - 1 && s <= 4);
        c.classList.toggle("done", s >= 5 || i < s - 1);
      });
      rows.forEach(({ r, stage }) => {
        r.classList.toggle("in", stage <= s);
        r.classList.toggle("now", stage === s);
      });
      check.classList.toggle("in", s >= 4);
      notes.classList.toggle("in", s >= 5);
      state.textContent = s >= 5 ? "Open" : s ? "Building…" : "Draft";
      state.classList.toggle("open", s >= 5);
      el.classList.toggle("org", s >= 6);
      cmdT.textContent = s >= 6 ? "gh aw upgrade --org acme --create-pull-request" : "gh aw upgrade --create-pull-request";
      cmd.lastChild.textContent = s >= 6 ? "SYNTHETIC ORG · acme" : "SYNTHETIC REPO · acme/app";
      say.textContent = SAY[s];
      el.classList.toggle("fin", s === N);
      if (quiet) return;
      if (s === N) sfx.notify(false);
      else if (s) sfx.pop(Math.min(12, s * 2));
    };

    return {
      id: "workflow-maintenance",
      group: "engineering",
      under: "imports",
      notes:
        "What: A simulated upgrade of a synthetic repository and organization. gh aw upgrade refreshes the dispatcher skill and Copilot setup steps, applies codemods (like gh aw fix --write), refreshes action pins in actions-lock.json and recompiles every lock file. While compiling, safe-update enforcement compares secrets, actions and triggers with the manifest in the old lock file; anything new needs --approve. --create-pull-request puts the result in one pull request with a summary and the release highlights; --auto-merge can merge it. --org repeats the pass in every repository with agentic workflows. Shared workflows with a source: field update separately, with gh aw update and a three-way merge.\nWhy: Workflows are versioned software. An upgrade is a diff a person reviews, not a migration project.\nWhen: After each gh-aw release, per repository or across an organization.",
      enter(dir) {
        now = 0;
        auto = dir > 0;
        go(dir < 0 ? N : 0, true);
      },
      steps: () => [step, N],
      onNext() {
        auto = false;
        if (step >= N) return false;
        go(step + 1);
        return true;
      },
      onPrev() {
        auto = false;
        if (step <= 0) return false;
        go(step - 1);
        return true;
      },
      tick(t) {
        if (!now) at = t;
        now = t;
        if (auto && step < N && t - at > (step ? HOLD : START)) go(step + 1);
      },
      el,
    };
  },
});
