window.CracktroDeck.slide({
  id: "bring-your-own-key",
  scope: true,
  build: ({ deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Bring your own key: one workflow, six separable layers (orchestration, engine, model, provider endpoint, credential, billing);
    // four compiler-verified configs show where the credential is configured, that only the AWF API proxy holds it, and who pays for inference
    resetIndex();
    const K = "#79c0ff",
      G = "#a5d6ff";
    const LAYERS = ["Orchestration", "Agent engine", "Model", "Provider · endpoint", "Credential", "Inference billing"];
    const ORCH = ["triage.md → triage.lock.yml", "gh aw compile · one GitHub Actions job"];
    // Each example compiles with `gh aw compile --strict`; line tags name the layers a line sets.
    const CFG = [
      {
        tab: ["GitHub", "copilot-requests"],
        lines: [
          ["on: issues", [0]],
          ["model: sonnet", [2]],
          ["permissions:", []],
          ["  contents: read", []],
          ["  copilot-requests: write", [4, 5]],
          ["engine: copilot", [1, 3]],
        ],
        cmd: "",
        ly: [
          ["copilot", "Copilot CLI"],
          ["sonnet", "alias resolved from the live model catalog"],
          ["GitHub Copilot inference", "model-provider: github (the default)"],
          ["github.token", "copilot-requests: write · no PAT stored"],
          ["Your organization · AI Credits", "org policy allows Copilot CLI billed to the org"],
        ],
        src: ["GitHub token", "copilot-requests"],
        px: "holds the token",
        dst: ["Copilot API", "model-provider: github"],
        where: ["the workflow permissions", "the org Copilot billing policy"],
      },
      {
        tab: ["Anthropic", "ANTHROPIC_API_KEY"],
        lines: [
          ["on: issues", [0]],
          ["model: sonnet", [2]],
          ["engine:", []],
          ["  id: claude", [1]],
          ["  model-provider: anthropic", [3]],
        ],
        cmd: "$ gh aw secrets set ANTHROPIC_API_KEY",
        ly: [
          ["claude", "Claude Code"],
          ["sonnet", "alias resolved from the live model catalog"],
          ["Anthropic API", "model-provider: anthropic"],
          ["secrets.ANTHROPIC_API_KEY", "a repository Actions secret"],
          ["Your Anthropic account", "the account that issued the key"],
        ],
        src: ["Repo secret", "ANTHROPIC_API_KEY"],
        px: "holds the key",
        dst: ["Anthropic API", "your account"],
        where: ["repository Actions secrets", "your Anthropic Console"],
      },
      {
        tab: ["Router", "OpenAI-compatible"],
        lines: [
          ["on: issues", [0]],
          ["engine:", []],
          ["  id: copilot", [1]],
          ["  model: gpt-5.4", [2]],
          ["  env:", []],
          ["    COPILOT_PROVIDER_BASE_URL: https://myrouter.example.com/v1", [3]],
          ["    COPILOT_PROVIDER_API_KEY: ${{ secrets.MYROUTER_API_KEY }}", [4, 5]],
          ["    COPILOT_PROVIDER_WIRE_MODEL: team-default", [2]],
        ],
        cmd: "$ gh aw secrets set MYROUTER_API_KEY",
        ly: [
          ["copilot · BYOK mode", "on when COPILOT_PROVIDER_BASE_URL is set"],
          ["gpt-5.4", "sent to the router as its alias team-default"],
          ["myrouter (fictitious)", "any OpenAI-compatible gateway or server"],
          ["secrets.MYROUTER_API_KEY", "BASE_URL, API_KEY, BEARER_TOKEN may be secrets"],
          ["Whoever runs the router", "and the upstream accounts it calls"],
        ],
        src: ["Repo secrets", "MYROUTER_API_KEY"],
        px: "holds the key",
        dst: ["myrouter", "literal host · auto-allowed"],
        where: ["repository Actions secrets", "your myrouter gateway"],
      },
      {
        tab: ["Keyless", "OIDC · Anthropic"],
        lines: [
          ["on: issues", [0]],
          ["permissions:", []],
          ["  id-token: write", [4]],
          ["engine:", []],
          ["  id: claude", [1]],
          ["  auth:", [4]],
          ["    type: github-oidc", [4]],
          ["    provider: anthropic", [3]],
          ["    federation-rule-id: ${{ vars.ANTHROPIC_FEDERATION_RULE_ID }}", [4]],
          ["    organization-id: ${{ vars.ANTHROPIC_ORGANIZATION_ID }}", [5]],
          ["    service-account-id: ${{ vars.ANTHROPIC_SERVICE_ACCOUNT_ID }}", [4, 5]],
          ["    workspace-id: ${{ vars.ANTHROPIC_WORKSPACE_ID }}", [5]],
        ],
        cmd: "",
        ly: [
          ["claude", "Claude Code"],
          ["engine default", "add model: to pin one"],
          ["Anthropic API", "provider: anthropic"],
          ["GitHub OIDC → short-lived token", "id-token: write · no stored key"],
          ["Your Anthropic organization", "the federated service account"],
        ],
        src: ["GitHub OIDC", "id-token: write"],
        px: "trades OIDC for a short-lived token",
        dst: ["Anthropic API", "your organization"],
        where: ["repository Actions variables", "an Anthropic federation rule"],
      },
    ];
    const yaml = s => {
      const m = /^(\s*)([\w-]+:)( ?)(.*)$/.exec(s);
      if (!m) return [h("span", { style: { color: G } }, s)];
      const [, ind, k, sp, v] = m;
      return [ind, h("span", { style: { color: K } }, k), sp, v ? h("span", v.includes("${{") ? { class: "byok-ref" } : { style: { color: G } }, v) : ""].filter(Boolean);
    };
    let cfg = 0,
      rev = 0,
      built = -1,
      lineEls = [];
    const tabs = CFG.map((c, i) =>
      h(
        "button",
        { class: "byok-tab", type: "button", "aria-pressed": "false", "aria-keyshortcuts": "Space Backspace", title: `${c.tab[0]}: ${c.tab[1]} (Space/Backspace step through providers)`, onclick: () => (pick(i), sfx.step()) },
        h("i", {}, String(i + 1)),
        h("div", {}, h("b", {}, c.tab[0]), h("em", {}, c.tab[1]))
      )
    );
    const code = h("div", { class: "byok-code" });
    const cmd = h("div", { class: "byok-cmd" });
    const rows = LAYERS.map((name, i) => {
      const b = h("b"),
        em = h("em");
      return { el: h("div", { class: "byok-ly" }, h("i", {}, String(i + 1)), h("small", {}, name), h("div", {}, b, em)), b, em };
    });
    const node = (cls, x) => {
      const b = h("b"),
        em = h("em");
      return { el: h("div", { class: "byok-nd" + cls, style: { left: `${x}px` } }, b, em), b, em };
    };
    const nSrc = node("", 0),
      nJob = node("", 213),
      nPx = node(" px", 426),
      nDst = node("", 639);
    nJob.b.textContent = "Actions job";
    nJob.em.textContent = "AWF step env only";
    nPx.b.textContent = "AWF API proxy";
    const pay = h("div", { class: "byok-pay" });
    const path = h(
      "div",
      { class: "byok-path", role: "img", "aria-label": "Credential path: source, Actions job, AWF API proxy, provider. The agent container gets no real credential." },
      nSrc.el,
      nJob.el,
      nPx.el,
      nDst.el,
      h("div", { class: "byok-ag" }, h("b", {}, "Agent container"), h("em", {}, "✕ no real credential · calls go via the proxy")),
      pay
    );
    path.prepend(
      ...deckChildren([
        [
          startGroup(svgElement("svg", { viewBox: "0 0 820 210", width: "820", height: "210", "aria-hidden": "true" })),
          [180, 393, 606].map(x => [
            svgElement("path", { class: "flow", d: "M" + String(x + 2) + " 43 H" + String(x + 30) }),
            svgElement("path", { class: "flow", style: "stroke-dasharray:none", d: "M" + String(x + 22) + " 35 L" + String(x + 31) + " 43 L" + String(x + 22) + " 51" }),
          ]),
        ],
        [svgElement("path", { class: "deny", d: "M516 126 V92" }), svgElement("path", { class: "deny", style: "stroke-dasharray:none", d: "M508 100 L516 90 L524 100" }), endGroup],
      ])
    );
    const el = h(
      "section",
      { class: "slide byok" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "BYOK · engine.env · engine.auth · AWF API proxy · who pays"), h("h2", {}, letters("Bring your own "), letters("key", "l-grad"))),
      h("div", { class: "byok-tabs", role: "group", "aria-label": "Provider examples" }, tabs),
      h("div", { class: "byok-ed" }, h("div", { class: "byok-bar" }, "triage.md", h("span", {}, "SYNTHETIC")), code, cmd),
      h("div", { class: "byok-note" }, "Synthetic workflows · each compiles with gh aw compile --strict", h("br"), "Secrets shown only as references, never values"),
      h(
        "div",
        { class: "byok-layers" },
        rows.map(r => r.el)
      ),
      path,
      h("div", { class: "byok-tag" }, "Your ", h("em", {}, "key"), ", your ", h("em", {}, "endpoint"), ", your ", h("em", {}, "bill"), ". The agent never holds the credential.")
    );
    function render() {
      const c = CFG[cfg];
      const focus = cfg === 0 ? [rev] : [3, 4];
      const hot = l => l <= rev && focus.includes(l);
      tabs.forEach((t, j) => (t.classList.toggle("on", j === cfg), t.setAttribute("aria-pressed", String(j === cfg))));
      if (built !== cfg) {
        built = cfg;
        lineEls = c.lines.map(([s, ls], i) => [h("div", { class: "byok-ln" }, h("span", { class: "no" }, String(i + 1)), h("span", {}, yaml(s))), ls]);
        code.replaceChildren(...lineEls.map(([e]) => e));
        cmd.textContent = c.cmd;
        nSrc.b.textContent = c.src[0];
        nSrc.em.textContent = c.src[1];
        nPx.em.textContent = c.px;
        nDst.b.textContent = c.dst[0];
        nDst.em.textContent = c.dst[1];
        pay.replaceChildren("Configured in: ", h("b", {}, c.where[0]), " + ", h("b", {}, c.where[1]), h("br"), "Actions minutes: the repository owner");
      }
      lineEls.forEach(([e, ls]) => e.classList.toggle("hot", ls.some(hot)));
      cmd.classList.toggle("hot", hot(4));
      rows.forEach((r, j) => {
        const [v, sub] = j ? c.ly[j - 1] : ORCH;
        r.b.textContent = v;
        r.em.textContent = sub;
        r.el.classList.toggle("on", j <= rev);
        r.el.classList.toggle("hot", hot(j));
      });
      el.classList.toggle("path", rev >= 4);
      el.classList.toggle("paid", rev >= 5);
    }
    function pick(i) {
      cfg = i;
      rev = 5;
      render();
    }
    return {
      group: "engineering",
      evidence: {
        kind: "yaml",
        title: "A real bring-your-own-key provider",
        file: ".github/workflows/smoke-copilot-aoai-apikey.md",
        first: 26,
        lines: ["engine:", "  id: copilot", "  max-continuations: 2", "  bare: true", "  env:", "    COPILOT_PROVIDER_BASE_URL: ${{ secrets.FOUNDRY_OPENAI_ENDPOINT }}", "    COPILOT_PROVIDER_API_KEY: ${{ secrets.FOUNDRY_API_KEY }}"],
        mark: [31, 32],
        note: "The provider endpoint and API key come from repository secrets, so the account behind that key pays for inference.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/smoke-copilot-aoai-apikey.md?plain=1#L26-L32",
      },
      under: "providers",
      notes:
        "What: Four synthetic triage workflows, each compiled with gh aw compile --strict, split one run into six layers: workflow, engine, model, provider endpoint, credential and billing. Press right to reveal each layer, then switch providers. The Router tab uses myrouter, a fictitious vendor-neutral OpenAI-compatible gateway on the reserved example.com domain; a literal base URL is added to the AWF allow-list automatically. Credentials live in repository secrets, variables or OIDC; the AWF API proxy holds them, never the agent container.\nWhy: You can use your own provider account and keep the same guardrails.\nWhen: Use BYOK when policy, data residency or an existing contract decides who serves and pays for inference.",
      enter(dir) {
        cfg = dir < 0 ? CFG.length - 1 : 0;
        rev = dir < 0 ? 5 : 0;
        built = -1;
        render();
      },
      // rev 0..5 on the first config, then one step per further config
      steps: () => [cfg === 0 ? rev : 5 + cfg, 5 + CFG.length - 1],
      onNext() {
        if (cfg === 0 && rev < 5) rev++;
        else if (cfg < CFG.length - 1) cfg++;
        else return false;
        render();
        sfx.step();
        return true;
      },
      onPrev() {
        if (cfg > 0) cfg--;
        else if (rev > 0) rev--;
        else return false;
        render();
        sfx.step();
        return true;
      },
      el,
    };
  },
});
