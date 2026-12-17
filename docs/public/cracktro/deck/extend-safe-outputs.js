window.CracktroDeck.slide({
  id: "extend-safe-outputs",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // Extend safe outputs: the agent's side stays flat (one typed call, threat detection, no write credentials) while the far side climbs a staircase from built-in handler to safe script to safe job with your secrets
    resetIndex();
    const SX = [680, 1060, 1440],
      SH = [300, 420, 540];
    // [kicker, name, what it can reach, credential chip, key chip?, YAML lines, agent's typed call, result]
    const STEPS = [
      ["01 · BUILT IN", "Built-in handler", "GitHub writes gh-aw maintains", "🔒 gh-aw's scoped token", false, ["# safe-outputs", "create-issue: { max: 1 }"], 'create_issue({ title: "Flaky" })', "✓ issue opened"],
      ["02 · SCRIPT", "Safe script", "Your logic, once per call", "∅ no secrets", false, ["# safe-outputs.scripts", "post-status:", "  script: core.info(…)"], 'post_status({ state: "green" })', "✓ { success: true }"],
      [
        "03 · JOB",
        "Safe job",
        "Any system, any steps",
        "🔑 secrets.HOOK",
        true,
        ["# safe-outputs.jobs", "notify-chat:", "  env:", "    HOOK: ${{ secrets.HOOK }}", "  steps: [ notify ]"],
        'notify_chat({ message: "Fixed" })',
        "✓ chat notified",
      ],
    ];
    const yl = line => {
      const m = /^(\s*)([A-Za-z_-]+):(.*)$/.exec(line);
      if (!m) return h("div", { class: "s" }, line);
      const rest = m[3].includes("secrets.") ? [" ", h("em", {}, m[3].trim())] : [m[3]];
      return h("div", {}, m[1], h("b", {}, m[2]), ":", ...rest);
    };
    const stairs = STEPS.map(([k, name, sub, cred, key, code, , result], i) =>
      h(
        "div",
        { class: "sx-st", style: { left: `${SX[i]}px`, height: `${SH[i]}px` } },
        h("i", {}, k),
        h("h3", {}, name),
        h("div", { class: "sub" }, sub),
        h("div", { class: key ? "sx-cred key" : "sx-cred" }, cred),
        h("div", { class: "sx-code" }, code.map(yl)),
        h("div", { class: "sx-res" }, result)
      )
    );
    const pills = STEPS.map(([, , , , , , call], i) => h("div", { class: "sx-pill", style: { left: `${SX[i] - 110}px` } }, call.replace(/\(.*$/, "(…)"), h("span", {}, "✓ detection")));
    const typed = h("span", { class: "cur" });
    const el = h(
      "section",
      { class: "slide sx" },
      h(
        "div",
        { class: "slide-head" },
        h("div", { class: "kicker" }, "Safe outputs · extend", h("span", { class: "sx-tag" }, "ILLUSTRATIVE · SYNTHETIC CALLS")),
        h("h2", { class: "sx-h" }, letters("Extend writes without "), h("br"), letters("handing the agent "), letters("a token", "l-grad"))
      ),
      h(
        "div",
        { class: "sx-box" },
        h("i", {}, "AGENT · SANDBOX", h("span", {}, "🔒 read-only")),
        h("div", { class: "sx-term" }, h("span", { class: "p" }, "›"), typed),
        h("div", { class: "sx-zero" }, h("b", {}, "0"), h("span", {}, "write credentials", h("br"), "the agent holds")),
        h("div", { class: "sub" }, "It can only call a typed tool. Every write runs on the far side of the boundary.")
      ),
      h("div", { class: "sx-wall" }, h("span", {}, "threat", h("br"), "detection")),
      h("div", { class: "sx-reach" }, "Reach climbs on the far side ↗", h("small", {}, "GitHub writes → your logic → any system, with secrets")),
      stairs,
      h("div", { class: "sx-floor" }, h("span", {}, "AGENT SIDE · FLAT", h("br"), "one typed call per write"), pills),
      h("div", { class: "sx-foot" }, "Reach grows on the far side; the agent's side never changes: ", h("b", {}, "one typed call"), ", ", h("b", {}, "threat detection"), ", ", h("b", {}, "zero write credentials"), ".")
    );
    // step 0 establishes the sandbox; 1-3 light one stair each (3 is the peak: secrets, still 0 in the sandbox); 4 releases
    const LAST = 4,
      DT = 3400,
      TYPE = 900;
    let step = 0,
      tAt = 0,
      hold = false,
      nTyped = -1,
      now = 0;
    const show = (k, instant) => {
      step = k;
      tAt = now;
      nTyped = instant ? 1e9 : -1;
      stairs.forEach((s, i) => {
        s.classList.toggle("on", k > i);
        s.classList.toggle("hot", k === i + 1 || (k === LAST && i === 2));
      });
      pills.forEach((p, i) => p.classList.toggle("on", k > i));
      el.classList.toggle("p-peak", k === 3);
      el.classList.toggle("p-end", k === LAST);
      const call = k >= 1 ? STEPS[Math.min(k, 3) - 1][6] : "";
      typed.textContent = instant || k === LAST ? call : "";
      if (!instant && k >= 1 && k <= 3) sfx.pop(3 + k);
      if (!instant && k === 3) sfx.compile();
      if (!instant && k === LAST) sfx.review();
    };
    return {
      under: "safe-outputs",
      id: "extend-safe-outputs",
      group: "security",
      evidence: {
        kind: "yaml",
        title: "A real custom safe job",
        file: ".github/workflows/daily-choice-test.md",
        first: 40,
        lines: ["safe-outputs:", "  staged: true", "  jobs:", "    test_environment:", "      name: test_environment", '      description: "A test job with choice input"', "      runs-on: ubuntu-latest", "      inputs:"],
        mark: [42, 43, 47],
        note: "A safe job under safe-outputs.jobs becomes a typed tool with its own inputs; its Actions job runs outside the sandbox, here staged as a preview.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-choice-test.md?plain=1#L40-L47",
      },
      notes:
        "What: An illustrative run with synthetic calls. The sandboxed agent holds no write credentials; every declared write is a typed MCP tool call that passes threat detection before anything is applied. On the far side of that boundary, reach climbs in three steps. Built-in handlers such as create-issue, add-comment or add-labels write with gh-aw's scoped GitHub token. safe-outputs.scripts adds inline JavaScript that runs in-process in the consolidated safe-outputs job, once per tool call, without repository secrets. safe-outputs.jobs adds a full Actions job with its own runner, steps and secrets, here a chat webhook; it runs once per workflow run and reads every call from $GH_AW_AGENT_OUTPUT. safe-outputs.actions, not shown, wraps a public GitHub Action as a tool and sits beside jobs.\nWhy: Teams can extend what agents may change, such as chat notifications or external systems, without giving the agent a token. The staircase only grows on the job side; the agent's side stays one typed call, threat detection and zero write credentials.\nWhen: Prefer a built-in type; use a script for light per-call logic without secrets, and a job when the write needs secrets or a custom runner.",
      enter(dir) {
        hold = false;
        show(dir < 0 || CracktroDeck.reducedMotion() ? LAST : 0, true);
        if (dir >= 0 && !CracktroDeck.reducedMotion()) typed.textContent = "";
        tAt = 0;
      },
      steps: () => [step, LAST],
      onNext() {
        if (step >= LAST) return false;
        show(step + 1);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        hold = true;
        show(step - 1, true);
        return true;
      },
      still() {
        show(LAST, true);
      },
      tick(t) {
        now = t;
        if (!tAt) tAt = t;
        const e = t - tAt;
        if (!hold && step < LAST && e >= DT) return show(step + 1);
        if (step < 1 || step > 3 || nTyped >= 1e9) return;
        const call = STEPS[step - 1][6],
          n = Math.min(call.length, Math.floor((e / TYPE) * call.length));
        if (n !== nTyped) {
          if (n > nTyped && n % 3 === 0) sfx.key(0.7);
          nTyped = n;
          typed.textContent = call.slice(0, n);
        }
      },
      el,
    };
  },
});
