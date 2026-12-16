window.CracktroDeck.slide({
  id: "azure-intelligence-connectors",
  scope: true,
  build: ({ deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Azure Intelligence Connectors: one credential story: a stored AZURE_CLIENT_SECRET route versus Microsoft Entra workload
    // identity federation, which trades the run's GitHub OIDC token for a short-lived Azure token on a trusted host; then coverage
    resetIndex();
    const NS = "http://www.w3.org/2000/svg";
    const ARIA = [
      "Illustrative flow. The stored-secret route: a long-lived AZURE_CLIENT_SECRET is injected into the workflow run, which calls the Azure service with it.",
      "Illustrative flow. Instead the run, granted id-token: write, gets a GitHub OIDC token whose issuer is GitHub Actions, whose subject names the exact repository and ref, and whose audience is api://AzureADTokenExchange.",
      "Illustrative flow. On a trusted host outside the agent sandbox, Microsoft Entra ID checks the issuer, the exact subject and the audience, then issues a short-lived Azure token scoped to the service. No Azure secret is stored.",
      "Illustrative flow. Federated today: Azure OpenAI, Azure AI Gateway models and MCP servers, and the Azure Monitor federated reader. Stored token by default: Web IQ, Foundry IQ, Azure DevOps and the Azure MCP server. A failed exchange fails closed.",
    ];
    const sv = document.createElementNS(NS, "svg");
    sv.setAttribute("class", "azc-sv");
    sv.setAttribute("viewBox", "0 0 1700 560");
    sv.setAttribute("role", "img");
    // data-on: first step lit; data-off: step it dims again; data-d: reveal delay (s) when arriving at step 2
    const card = (x, y, w, hh, title, rows, on, extra = {}) => [
      [
        [
          [startGroup(svgElement("g", { class: "hot", "data-on": String(on), ...extra })), svgElement("rect", { class: "bx", x: String(x), y: String(y), width: String(w), height: String(hh), rx: "14" })],
          svgElement("text", { class: "t", x: String(x + 22), y: String(y + 40) }, title),
        ],
        rows.map(([k, v], i) => svgElement("text", { x: String(x + 22), y: String(y + 80 + i * 32) }, k ? `${k}  ` : "", svgElement("tspan", { class: "v" }, v))),
      ],
      endGroup,
    ];
    const wire = (d, on, delay) => svgElement("path", { class: "azc-w", pathLength: "1", d: String(d), "data-w": String(on), "data-d": String(delay) });
    const check = (y, label, d) => svgElement("g", { class: "azc-ck", "data-ck": String(d) }, svgElement("text", { class: "m", x: "764", y: String(y) }, "✓"), svgElement("text", { class: "v", x: "794", y: String(y) }, label));
    sv.replaceChildren(
      ...deckChildren([
        [
          [
            [
              [
                [
                  [
                    [
                      [
                        [
                          [
                            [
                              [
                                [
                                  [
                                    [
                                      [
                                        [
                                          [
                                            [
                                              [svgElement("rect", { class: "azc-fr", x: "270", y: "16", width: "1150", height: "262", rx: "18", "data-fr": "" }), svgElement("circle", { class: "azc-pk", r: "8", cx: "220", cy: "160" })],
                                              svgElement("g", { "data-on": "2", "data-d": "0.15" }, svgElement("text", { class: "k", x: "292", y: "50", style: "fill:#79c0ff" }, "trusted host · exchange runs outside the agent sandbox")),
                                            ],
                                            svgElement(
                                              "g",
                                              { "data-on": "0" },
                                              svgElement("rect", { class: "bx", x: "0", y: "70", width: "220", height: "450", rx: "14" }),
                                              svgElement("text", { class: "t", x: "110", y: "292", "text-anchor": "middle" }, "Workflow run"),
                                              svgElement("text", { x: "110", y: "322", "text-anchor": "middle" }, "agent job")
                                            ),
                                          ],
                                          svgElement("g", { "data-on": "1" }, svgElement("text", { class: "k", x: "110", y: "128", "text-anchor": "middle", style: "fill:#79c0ff" }, "id-token: write")),
                                        ],
                                        svgElement(
                                          "g",
                                          { "data-on": "0" },
                                          svgElement("rect", { class: "bx", x: "1450", y: "70", width: "250", height: "450", rx: "14" }),
                                          svgElement("text", { class: "t", x: "1575", y: "292", "text-anchor": "middle" }, "Azure service"),
                                          svgElement("text", { x: "1575", y: "322", "text-anchor": "middle" }, "model · data · tools")
                                        ),
                                      ],
                                      card(
                                        300,
                                        75,
                                        380,
                                        170,
                                        "GitHub OIDC token",
                                        [
                                          ["iss", "GitHub Actions"],
                                          ["sub", "repo:…:ref (exact)"],
                                          ["aud", "api://AzureADTokenExchange"],
                                        ],
                                        1
                                      ),
                                    ],
                                    svgElement(
                                      "g",
                                      { class: "hot", "data-on": "2" },
                                      svgElement("rect", { class: "bx", x: "740", y: "75", width: "330", height: "170", rx: "14" }),
                                      svgElement("text", { class: "t", x: "762", y: "115" }, "Microsoft Entra ID")
                                    ),
                                  ],
                                  check(158, "issuer", 0.4),
                                ],
                                check(190, "exact subject", 0.75),
                              ],
                              check(222, "audience", 1.1),
                            ],
                            card(
                              1120,
                              75,
                              270,
                              170,
                              "Azure token",
                              [
                                ["", "short-lived"],
                                ["", "scope …/.default"],
                              ],
                              2,
                              { "data-d": "1.6" }
                            ),
                          ],
                          wire("M220 160 H300", 1, 0),
                        ],
                        wire("M680 160 H740", 2, 0.1),
                      ],
                      wire("M1070 160 H1120", 2, 1.35),
                    ],
                    wire("M1390 160 H1450", 2, 1.8),
                  ],
                  [svgElement("path", { class: "azc-s", d: "M220 440 H300", "data-s": "" }), svgElement("path", { class: "azc-s", d: "M680 440 H1450", "data-s": "" })],
                ],
                svgElement("text", { class: "k", x: "1080", y: "424", "text-anchor": "middle", "data-s": "" }, "stored-secret route"),
              ],
              [
                startGroup(svgElement("g", { "data-on": "0", "data-off": "1" })),
                svgElement("rect", { class: "bx", x: "300", y: "365", width: "380", height: "150", rx: "14" }),
                svgElement("text", { class: "t", x: "322", y: "405" }, "Stored client secret"),
              ],
            ],
            [svgElement("text", { class: "v", x: "322", y: "445" }, "AZURE_CLIENT_SECRET"), svgElement("text", { x: "322", y: "477" }, "long-lived · handed to the run"), endGroup],
          ],
          [startGroup(svgElement("g", { class: "azc-x", "data-x": "" })), svgElement("line", { x1: "318", y1: "380", x2: "662", y2: "500" }), svgElement("line", { x1: "318", y1: "500", x2: "662", y2: "380" })],
        ],
        [
          svgElement("g", { transform: "rotate(-6 490 440)" }, svgElement("rect", { x: "340", y: "416", width: "300", height: "48", rx: "8" }), svgElement("text", { x: "490", y: "447", "text-anchor": "middle" }, "NO STORED SECRET")),
          endGroup,
        ],
      ])
    );
    const $$ = sel => [...sv.querySelectorAll(sel)];
    const pk = sv.querySelector(".azc-pk");
    const chip = (t, st) => h("span", { class: st ? "azc-c st" : "azc-c" }, t);
    const cov = h(
      "div",
      { class: "azc-cov", "aria-hidden": "true" },
      h("div", {}, h("b", { class: "f" }, "Federated"), chip("Azure OpenAI"), chip("AI Gateway models + MCP ⚗"), chip("Monitor federated reader ⚗")),
      h("div", {}, h("b", {}, "Stored token by default"), chip("Web IQ ⚗", 1), chip("Foundry IQ ⚗", 1), chip("Azure DevOps ⚗", 1), chip("Azure MCP server", 1)),
      h("i", {}, "⚗ experimental · no fallback: a failed exchange fails closed, never reverts to a stored key · illustrative")
    );
    let step = 0,
      t0 = 0;
    const set = (n, animate) => {
      step = n;
      const slow = animate && n === 2 && !CracktroDeck.reducedMotion();
      const delay = (el, d) => (el.style.transitionDelay = slow ? `${d}s` : "0s");
      for (const g of $$("[data-on]")) {
        const on = n >= +g.dataset.on && (g.dataset.off == null || n < +g.dataset.off);
        delay(g, on ? +(g.dataset.d || (g.dataset.on === "2" ? 0.15 : 0)) : 0);
        g.classList.toggle("on", on);
      }
      for (const w of $$("[data-w]")) {
        const on = n >= +w.dataset.w;
        delay(w, on ? +w.dataset.d : 0);
        w.classList.toggle("on", on);
      }
      for (const c of $$("[data-ck]")) {
        delay(c, n >= 2 ? +c.dataset.ck : 0);
        c.classList.toggle("on", n >= 2);
      }
      for (const s of $$("[data-s]")) {
        s.classList.toggle("on", n === 0);
        s.style.opacity = n === 0 ? 1 : 0.26;
      }
      const fr = sv.querySelector("[data-fr]");
      delay(fr, 0.15);
      fr.classList.toggle("on", n >= 2);
      const x = sv.querySelector("[data-x]");
      delay(x, 2.3);
      x.classList.toggle("on", n >= 2);
      cov.classList.toggle("on", n >= 3);
      pk.style.opacity = 0;
      t0 = 0;
      sv.setAttribute("aria-label", ARIA[n]);
    };
    const el = h(
      "section",
      { class: "slide azc" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Enterprise · Azure · illustrative flow"), h("h2", { class: "azc-h" }, letters("Entra trades OIDC "), letters("for Azure tokens", "l-grad"))),
      sv,
      cov,
      h("p", { "aria-live": "polite", style: { position: "absolute", width: "1px", height: "1px", overflow: "hidden", clip: "rect(0 0 0 0)", margin: "0" } })
    );
    const live = el.lastChild;
    set(0);
    return {
      id: "azure-intelligence-connectors",
      group: "enterprise",
      under: "connectors",
      evidence: {
        kind: "yaml",
        title: "A real engine on Azure with no stored key",
        file: ".github/workflows/smoke-azure-codex.md",
        first: 14,
        lines: [
          "engine:",
          "  id: codex",
          "  auth:",
          "    type: github-oidc",
          "    provider: azure",
          "    azure-tenant-id: ${{ vars.AZURE_TENANT_ID }}",
          "    azure-client-id: ${{ vars.AZURE_CLIENT_ID }}",
          "    azure-scope: ${{ vars.AI_GATEWAY_SCOPE }}",
        ],
        mark: [16, 17],
        note: "This repository's Azure Codex smoke test authenticates inference with the run's GitHub OIDC token federated to Microsoft Entra, using only variables for tenant, client and scope.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/smoke-azure-codex.md?plain=1#L14-L21",
      },
      notes:
        "What: An illustrative flow. Step 1 shows the old way: a long-lived Azure client secret stored in the repository and injected into the run. Steps 2 and 3 show workload identity federation: the run's GitHub OIDC token goes to Microsoft Entra ID, which checks issuer, exact subject and audience and returns a short-lived Azure token. Step 4 shows which Azure connectors federate today and which still use a stored token by default.\nWhy: A stored secret can leak and stays valid until someone rotates it. With federation there is nothing to steal: the exchange runs on a trusted host outside the agent, only the job that needs it gets id-token: write, and a failed exchange fails closed instead of falling back to a stored key.\nWhen: Use when your models, knowledge or work tracking live in Azure. Prefer federated routes; Web IQ, Foundry IQ, Azure DevOps and the Azure MCP server still need a stored token by default. Caveat: ⚗ marks experimental connectors, and gh-aw publishes no Azure roadmap.",
      enter(dir) {
        set(dir < 0 ? ARIA.length - 1 : 0);
        live.textContent = "";
      },
      tick(t) {
        if (step < 2 || CracktroDeck.reducedMotion()) return;
        if (!t0) t0 = t;
        const e = (t - t0) / 1000 - 2.4;
        if (e < 0) return;
        const p = (e % 2.2) / 2.2;
        pk.setAttribute("cx", 220 + p * 1230);
        pk.style.opacity = p < 0.08 ? p / 0.08 : p > 0.9 ? (1 - p) / 0.1 : 1;
      },
      steps: () => [step, ARIA.length - 1],
      onNext() {
        if (step >= ARIA.length - 1) return false;
        set(step + 1, true);
        live.textContent = ARIA[step];
        sfx.step();
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        set(step - 1);
        live.textContent = ARIA[step];
        sfx.step();
        return true;
      },
      el,
    };
  },
});
