window.CracktroDeck.slide({
  id: "agentic-workflows-router",
  scope: true,
  build: ({ deckChildren, h, resetIndex, sfx, svgElement }) => {
    // Ask once. The agent picks the guide.: /agentic-workflows routes each request to one focused guide (guide style)
    resetIndex();
    const ROUTES = [
      ["Create", "create-agentic-workflow.md", "Create a workflow that labels new issues by area"],
      ["Update", "update-agentic-workflow.md", "Run my triage workflow weekly instead of daily"],
      ["Debug", "debug-agentic-workflow.md", "Why did last night\u2019s triage run fail?"],
      ["Optimize", "token-optimization.md", "My workflow is too expensive. Cut its tokens."],
      ["Upgrade", "upgrade-agentic-workflows.md", "Upgrade my workflows to the latest gh-aw"],
      ["Report", "report.md", "Post a weekly report of stale pull requests"],
      ["Share", "create-shared-agentic-workflow.md", "Share this MCP server setup across workflows"],
    ];
    const STEPS = ["understand intent", "pick a route", "load the guide", "follow it"];
    const Y = i => 30 + i * 78;
    const wrap = h("div");
    wrap.replaceChildren(
      ...deckChildren(
        svgElement(
          "svg",
          { viewBox: "0 0 1700 600" },
          ...deckChildren(
            svgElement("path", { class: "gd-wire", d: "M570 265 H660" }),
            ROUTES.map((_, i) => svgElement("path", { class: "gd-wire", d: "M1000 265 C1044 265 1036 " + String(Y(i) + 32) + " 1080 " + String(Y(i) + 32) }))
          )
        )
      )
    );
    const [inWire, ...outWires] = wrap.querySelectorAll("path");
    const text = h("span");
    const hub = h("div", { class: "gd-box gdr-hub" }, h("b", {}, "/agentic-workflows"), h("span", {}, "dispatcher agent"));
    const steps = STEPS.map((s, i) => h("div", {}, h("b", {}, String(i + 1)), s));
    const rows = ROUTES.map(([n, f], i) => h("div", { class: "gd-box gdr-route", style: { top: `${Y(i)}px` } }, h("b", {}, n), h("code", {}, f)));
    const CYC = 4300;
    let t0 = 0,
      last = 0,
      st = -2;
    const show = (i, s) => {
      hub.classList.toggle("on", s >= 0);
      inWire.classList.toggle("on", s === 0);
      steps.forEach((el, k) => el.classList.toggle("on", k === s));
      rows.forEach((el, k) => el.classList.toggle("on", k === i && s >= 1));
      outWires.forEach((el, k) => el.classList.toggle("on", k === i && s >= 1));
    };
    return {
      group: "platform",
      evidence: {
        kind: "markdown",
        title: "The real routing agent",
        file: ".github/agents/agentic-workflows.md",
        first: 1,
        lines: [
          "---",
          "name: Agentic Workflows",
          "description: Routes GitHub Agentic Workflows tasks to focused authoring, debugging, and reference guidance.",
          "disable-model-invocation: true",
          "---",
          "",
          "# GitHub Agentic Workflows Agent",
          "",
          "Dispatch gh-aw tasks to the matching prompt or reference. Load only what the task",
          "needs; follow its instructions and the target repository's `.github/aw/instructions.md`",
        ],
        mark: [3, 9],
        note: "The repository's agentic-workflows agent is a router: it dispatches each gh-aw task to the matching prompt or reference and loads only what that task needs.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/agents/agentic-workflows.md?plain=1#L1-L10",
      },
      under: "intent",
      id: "agentic-workflows-router",
      notes:
        "What: The /agentic-workflows agent is a router, not one giant prompt: it reads the request, picks a route such as create, update, debug, optimize, upgrade, report or share, loads that guide from .github/aw/ and follows it. The requests shown are illustrative.\nWhy: Each guide stays small and focused, so the agent carries the rules for this job instead of every rule at once, and people get one entry point for the whole workflow lifecycle.\nWhen: Start every workflow task with /agentic-workflows and say what you want in plain words; name the workflow or the failing run when you have one.",
      enter() {
        t0 = last = 0;
        st = -2;
        text.textContent = "";
        show(-1, -1);
      },
      tick(t) {
        if (!t0) t0 = t + 900;
        if (t - last < 110) return;
        last = t;
        const e = t - t0;
        if (e < 0) return;
        const i = Math.floor(e / CYC) % ROUTES.length,
          p = e % CYC;
        const ask = ROUTES[i][2];
        const s = p < 1500 ? -1 : p < 2150 ? 0 : p < 2850 ? 1 : p < 3550 ? 2 : 3;
        const want = ask.slice(0, s < 0 ? Math.ceil((p / 1400) * ask.length) : ask.length);
        if (text.textContent !== want) {
          text.textContent = want;
          if (s < 0) sfx.key(0.6);
        }
        const k = i * 8 + s;
        if (k !== st) {
          st = k;
          show(i, s);
          if (s === 1) sfx.route(1);
          if (s === 3) sfx.pop(i);
        }
      },
      el: h(
        "section",
        { class: "slide gd gdr" },
        h(
          "div",
          { class: "gd-head" },
          h("div", { class: "kicker" }, "/agentic-workflows · how to use it"),
          h("h2", {}, "Ask once. ", h("em", {}, "The agent picks the guide.")),
          h("p", {}, h("code", {}, "/agentic-workflows"), " is a router: it reads your intent, loads the matching guide from ", h("code", {}, ".github/aw/"), " and follows it step by step.")
        ),
        h(
          "div",
          { class: "gd-board" },
          wrap.firstChild,
          h("div", { class: "gd-lab", style: { left: "50px", top: "100px" } }, "You ask"),
          h("div", { class: "gdr-ask" }, text, h("i")),
          h("div", { class: "gd-lab", style: { left: "660px", top: "122px" } }, "Router"),
          hub,
          h("div", { class: "gdr-steps" }, steps),
          rows
        ),
        h("div", { class: "gd-cap" }, "Illustrative requests · routes from the agentic-workflows agent · also: analyze runs, patterns, CLI, Dependabot, coverage")
      ),
    };
  },
});
