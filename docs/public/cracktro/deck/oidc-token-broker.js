window.CracktroDeck.slide({
  id: "oidc-token-broker",
  scope: true,
  build: ({ deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, xStage, xSvg }) => {
    // OIDC token broker (experimental, deployment-owned): a job presents GitHub's OIDC token, the broker checks it against
    // its enrollment policy and returns a short-lived credential that is invalidated after the job; failure never falls back
    resetIndex();
    let g = [];
    const card = (x, y, w, ht, c, s, k, title, lines) =>
      svgElement(
        "g",
        { "data-s": String(s), style: "--hc:" + String(c) },
        ...deckChildren(
          svgElement("rect", { class: "card", x: String(x), y: String(y), width: String(w), height: String(ht), rx: "16", style: "stroke:" + String(c) + ";stroke-width:2" }),
          svgElement("text", { class: "k", x: String(x + 24), y: String(y + 38), style: "fill:" + String(c) }, k),
          title ? svgElement("text", { class: "t", x: String(x + 24), y: String(y + 76) }, title) : "",
          lines.map((l, j) => svgElement("text", { class: "m", x: String(x + 24), y: String(y + (title ? 116 : 80) + j * 34), "xml:space": "preserve" }, l))
        )
      );
    g = [g, card(0, 60, 320, 300, "#79c0ff", 0, "threat-detection job", "opts in", ["token-broker:", "  copilot-request: true", "permissions:", "  id-token: write"])];
    g = [g, card(400, 60, 360, 300, "#79c0ff", 1, "GitHub OIDC token", "", ["iss  GitHub Actions", "aud  the broker URL", "repo octo-org/api", "workflow scan.lock.yml", "run  id · attempt", "exp  minutes"])];
    g = [
      g,
      svgElement(
        "g",
        { "data-s": "2", style: "--hc:#4493f8" },
        svgElement("rect", { class: "card", x: "840", y: "40", width: "440", height: "340", rx: "16", style: "stroke:#4493f8;stroke-width:2.5" }),
        svgElement("text", { class: "k", x: "864", y: "78", style: "fill:#4493f8" }, "token broker · you run it"),
        svgElement("text", { x: "864", y: "108" }, "GH_AW_TOKEN_BROKER_URL")
      ),
    ];
    ["GitHub signature", "issuer", "expiry", "audience = broker URL", "repo · workflow · run enrolled"].forEach((l, j) => {
      g = [g, svgElement("g", { class: "x", "data-s": String(2 + j), style: "--hc:#79c0ff" }, svgElement("text", { class: "m", x: "864", y: String(160 + j * 44) }, svgElement("tspan", { style: "fill:#79c0ff;font-weight:700" }, "✓ "), l))];
    });
    g = [
      g,
      [
        startGroup(svgElement("g", { "data-s": "7", style: "--hc:#79c0ff" })),
        svgElement("rect", { class: "card", x: "1360", y: "60", width: "340", height: "300", rx: "16", style: "stroke:#79c0ff;stroke-width:2" }),
        svgElement("text", { class: "k", x: "1384", y: "98", style: "fill:#79c0ff" }, "short-lived credential"),
        svgElement("text", { class: "t", x: "1384", y: "136" }, "copilot-request"),
        svgElement("text", { class: "m", x: "1384", y: "176" }, "inference for this job"),
      ],
    ];
    g = [
      g,
      [
        svgElement("rect", { x: "1384", y: "206", width: "292", height: "10", rx: "5", fill: "#30363d" }),
        svgElement("rect", { class: "ttl", x: "1384", y: "206", width: "292", height: "10", rx: "5", fill: "#79c0ff" }),
        svgElement("text", { x: "1384", y: "244", style: "font-size:14px" }, "expires in minutes"),
        endGroup,
      ],
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "x", "data-s": "8", style: "--hc:#9198a1" },
        svgElement("text", { class: "m", x: "1384", y: "300", style: "fill:#9198a1" }, "post-step: invalidate"),
        svgElement("text", { x: "1384", y: "330", style: "font-size:14px" }, "scoped to the verified job")
      ),
    ];
    g = [g, svgElement("path", { class: "ln", "data-s": "1", "data-p": "1", "data-c": "#79c0ff", d: "M320 210 H400", style: "stroke:#79c0ff" })];
    g = [g, svgElement("path", { class: "ln", "data-s": "2", "data-p": "2", "data-c": "#79c0ff", d: "M760 210 H840", style: "stroke:#79c0ff" })];
    g = [g, svgElement("path", { class: "ln", "data-s": "7", "data-p": "7", "data-c": "#79c0ff", d: "M1280 210 H1360", style: "stroke:#79c0ff" })];
    // the refused path: no fallback
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "x", "data-s": "9", style: "--hc:#ffa657" })),
        svgElement("rect", { x: "0", y: "420", width: "1700", height: "110", rx: "16", fill: "#ffa65714", stroke: "#ffa657", "stroke-width": "2", "stroke-dasharray": "10 8" }),
      ],
    ];
    g = [
      g,
      [
        svgElement("text", { class: "k", x: "28", y: "460", style: "fill:#ffa657" }, "refused"),
        svgElement("text", { class: "m", x: "28", y: "500" }, "workflow not enrolled"),
        svgElement("path", { class: "ln", d: "M330 492 H420", style: "stroke:#ffa657" }),
        svgElement("text", { class: "m", x: "440", y: "500", style: "fill:#ffa657" }, "✗ no credential"),
        svgElement("path", { class: "ln", d: "M640 492 H730", style: "stroke:#ffa657" }),
        svgElement("text", { class: "m", x: "750", y: "500" }, "job fails · never falls back to a PAT, App token or GITHUB_TOKEN"),
        endGroup,
      ],
    ];
    // where it works today
    g = [g, [startGroup(svgElement("g", { "data-s": "0" })), svgElement("text", { class: "k", x: "0", y: "600" }, "brokered inference today")]];
    [
      ["✓ threat-detection job", "#79c0ff", 0],
      ["✓ evals job", "#79c0ff", 330],
      ["✗ main agent · awaits a renewable AWF provider", "#ffa657", 560],
    ].forEach(
      ([t, c, x]) =>
        (g = [
          g,
          [
            svgElement("rect", { x: String(x), y: "622", width: String(t.length * 10.4 + 36), height: "48", rx: "24", fill: "#161b22", stroke: String(c) }),
            svgElement("text", { class: "m", x: String(x + 18), y: "653", style: "fill:" + String(c) }, t),
          ],
        ])
    );
    g = [g, endGroup];
    const svg = xSvg(g);
    const bar = svg.querySelector(".ttl");
    const N = 10,
      EVERY = 800;
    const stage = xStage(svg, N, EVERY, 4600, k => (k === 9 ? sfx.block(true) : k >= 2 && k <= 6 ? sfx.key(0.8) : sfx.pop(k)));
    const el = h(
      "section",
      { class: "slide otb" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Brokered credentials · no stored secret"), h("h2", {}, letters("OIDC "), letters("token broker", "l-grad"))),
      svg,
      h("div", { class: "xcap" }, h("b", {}, "You run the broker:"), h("span", {}, "org or repo variable"), h("span", {}, "explicit opt-in per workflow"), h("span", {}, "id-token: write"))
    );
    return {
      group: "enterprise",
      evidence: {
        kind: "markdown",
        title: "The documented broker exchange",
        file: "docs/src/content/docs/experimental/token-broker.md",
        first: 54,
        lines: [
          "    Job->>OIDC: Request identity with broker URL as audience",
          "    OIDC-->>Job: Signed OIDC JWT",
          "    Job->>Broker: POST token_type and oidc_token",
          "    Note over Broker: Verify identity and authorize<br/>execution and capability",
          "    Broker->>API: Issue credential under enrolled policy",
          "    API-->>Broker: Credential and expiry",
          "    Broker-->>Job: token and expires_at",
          "    Job->>API: Use credential for authorized operations",
        ],
        mark: [54, 57, 60],
        note: "The documented exchange: the job sends a signed OIDC token with the broker as audience; the broker verifies and authorizes it, then returns a credential with its expiry.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/experimental/token-broker.md?plain=1#L54-L61",
      },
      experimental: "deployment-owned broker",
      notes:
        "What: Experimental, with synthetic claims and illustrative timing. A job presents GitHub's OpenID Connect (OIDC) token to a broker you deploy; it verifies signature, issuer, expiry and run claims, then returns a short-lived credential, revoked in a post-step. gh-aw ships the client; workflows opt in with token-broker.\nWhy: Per-job credentials bound to verified identity replace stored secrets. Any failure fails the job, with no fallback.\nWhen: Consider it if you can run a broker. It covers threat-detection and evals inference only; main-agent inference stays blocked until the firewall gains a renewable credential provider.",
      enter() {
        stage.enter();
        bar.style.transform = "scaleX(1)";
      },
      tick(t) {
        const e = stage.tick(t),
          u = (e - 7 * EVERY) / (2 * EVERY + 4600);
        bar.style.transform = `scaleX(${u < 0 ? 1 : Math.max(0.04, 1 - u)})`;
      },
      still() {
        stage.still();
        bar.style.transform = "scaleX(1)";
      },
      el,
    };
  },
});
