window.CracktroDeck.slide({
  id: "github-app-permissions",
  scope: true,
  build: ({ endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, xSvg }) => {
    // Every gate must agree before an agent's request becomes a write: five illustrative requests from one run each travel
    // one ring deeper: App installation, token repositories, token permissions (agent read-only), declared safe outputs;
    // only the last reaches the core, where the safe-outputs job writes it with a token revoked at job end
    resetIndex();
    const B = "#79c0ff",
      O = "#ffa657",
      LAST = 5;
    // scope rings, outer to inner: [label, refusal tag]
    const RINGS = [
      ["GitHub App installation · selected repos", "✗ refused"],
      ["token repositories: · api", "✗ refused"],
      ["token permissions: · agent read-only", "✗ refused"],
      ["safe-outputs: · type · max", "✗ refused"],
    ];
    // [actor, illustrative request, verdict, stop y inside the rings]
    const REQS = [
      ["agent", "read octo-org/billing", "✗ App not installed on billing", 124],
      ["agent", "read octo-org/web", "✗ token minted for api only", 246],
      ["agent", "push a commit to api", "✗ agent token is read-only", 368],
      ["safe output", "create_issue in api", "✗ create-issue not declared", 490],
      ["safe output", "add_comment on api #12", "✓ written by the safe_outputs job", 440],
    ];
    const rx = i => 760 + i * 70,
      ry = i => i * 56;
    let g = [];
    RINGS.forEach(([l, tag], i) => {
      g = [g, [startGroup(svgElement("g", { class: "gpr-r", "data-r": String(i) })), svgElement("rect", { class: "gpr-ring", x: String(rx(i)), y: String(ry(i)), width: String(940 - i * 140), height: String(700 - i * 112), rx: "22" })]];
      g = [g, [svgElement("text", { class: "k gpr-rl", x: String(rx(i) + 20), y: String(ry(i) + 36) }, i + 1, " · ", l, svgElement("tspan", { class: "gpr-tag", dx: "14" }, tag)), endGroup]];
    });
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "gpr-r gpr-core", "data-r": "4" })),
        svgElement("rect", { class: "gpr-ring", x: "1040", y: "224", width: "380", height: "252", rx: "22" }),
        svgElement("text", { class: "k gpr-rl", x: "1062", y: "262" }, "the write", svgElement("tspan", { class: "gpr-tag", dx: "14" }, "✓ every ring agreed")),
      ],
    ];
    g = [
      g,
      [
        svgElement(
          "g",
          { class: "gpr-cw" },
          svgElement("text", { class: "gpr-rq", x: "1062", y: "340", style: "fill:" + String(B) }, "comment posted · api #12"),
          svgElement("text", { class: "m", x: "1100", y: "420" }, "safe_outputs job writes"),
          svgElement("text", { class: "m", x: "1100", y: "450" }, "token revoked at job end")
        ),
        endGroup,
      ],
    ];
    // the request console
    g = [g, [svgElement("rect", { class: "card", x: "0", y: "0", width: "700", height: "700", rx: "16" }), svgElement("text", { class: "k", x: "28", y: "40", style: "fill:" + String(B) }, "one run · five requests")]];
    REQS.forEach(([who, rq, v, ty], j) => {
      const y = 92 + j * 122,
        c = j < 4 ? O : B,
        sy = y + 32,
        stop = j < 4 ? rx(j) - 20 : 1072;
      const d = sy === ty ? `M700 ${sy} H${stop}` : `M700 ${sy} C750 ${sy} 740 ${ty} 790 ${ty} H${stop}`;
      g = [
        g,
        svgElement(
          "g",
          { class: "gpr-row x", "data-s": String(j + 1), style: "--hc:" + String(c) },
          svgElement("text", { class: "k", x: "28", y: String(y) }, j + 1, " · ", who),
          svgElement("text", { class: "gpr-rq", x: "28", y: String(y + 34) }, rq),
          svgElement("text", { class: "gpr-v", x: "28", y: String(y + 66), style: "fill:" + String(c) }, v)
        ),
      ];
      g = [
        g,
        svgElement(
          "g",
          { class: "gpr-pk x", "data-s": String(j + 1) },
          svgElement("path", { class: "gpr-ln", pathLength: "1", d: String(d), stroke: String(c) }),
          svgElement("circle", { class: "gpr-dot", cx: String(stop), cy: String(ty), r: "10", fill: String(c) })
        ),
      ];
    });
    const svg = xSvg(g);
    svg.setAttribute("role", "img");
    const ARIA = [
      "Illustrative run in a made-up organisation, octo-org; the gates are real gh-aw behaviour. A request becomes a write only inside four nested rings: the GitHub App installation, the token's repositories, the token's permissions, with the agent job read-only, and the declared safe outputs with their target and max count.",
      "Request 1, the agent reads octo-org/billing: refused at ring 1, the App is not installed on billing.",
      "Request 2, the agent reads octo-org/web: refused at ring 2, the token was minted for api only.",
      "Request 3, the agent pushes a commit to api: refused at ring 3, the agent token is read-only and the compiler rejects write permissions on the agent job.",
      "Request 4, a create_issue safe output in api: refused at ring 4, create-issue is not declared in safe-outputs.",
      "Request 5, an add_comment safe output on api #12: every ring agrees, the safe_outputs job writes it, and its token is revoked at job end.",
    ];
    const parts = [...svg.querySelectorAll("[data-s]")],
      rings = [...svg.querySelectorAll(".gpr-r")];
    let cur = 0;
    const show = k => {
      cur = k;
      parts.forEach(q => {
        const s = +q.dataset.s;
        q.classList.toggle("on", s <= k);
        q.classList.toggle("now", s === k);
      });
      rings.forEach((r, i) => {
        const hit = i === 4 ? k >= LAST : k === i + 1;
        r.classList.toggle("hit", hit);
        r.querySelector(".gpr-ring").classList.toggle("hit", hit);
        r.querySelector(".gpr-rl").classList.toggle("hit", hit);
      });
      svg.setAttribute("aria-label", ARIA.slice(0, k + 1).join(" "));
    };
    const step = d => {
      const k = cur + d;
      if (k < 0 || k > LAST) return false;
      show(k);
      if (d > 0) k === LAST ? sfx.pop(k) : sfx.block(true);
      return true;
    };
    const el = h(
      "section",
      { class: "slide gpr" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "ILLUSTRATIVE · one GitHub App, five requests"), h("h2", {}, letters("Every gate must agree before "), h("br"), letters("an agent's request becomes a write", "l-grad"))),
      svg,
      h("div", { class: "xcap" }, h("b", {}, "Read it:"), h("span", {}, "✗ orange · solid ring · refused there"), h("span", {}, "✓ blue · reached the write"), h("span", {}, "made-up org · real gh-aw gates"))
    );
    return {
      group: "enterprise",
      id: "github-app-permissions",
      evidence: {
        kind: "yaml",
        title: "A real shared GitHub App import",
        file: ".github/workflows/shared/app-config.md",
        first: 1,
        lines: ["---", "safe-outputs:", "  github-app:", "    client-id: ${{ vars.APP_ID }}", "    private-key: ${{ secrets.APP_PRIVATE_KEY }}", "---"],
        mark: [2, 3],
        note: "This shared import sets safe-outputs.github-app, so the importing workflow's safe-output jobs mint a GitHub App installation token from these credentials and use it for their writes.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/shared/app-config.md?plain=1#L1-L6",
      },
      notes:
        "What: An illustrative run in a made-up organisation (octo-org); the requests are synthetic, the gates are real gh-aw behaviour. A GitHub App reaches only the repositories it is installed on. gh-aw mints a short-lived installation token per job: github-app repositories: limits it (default: the current repository; [\"*\"] for the whole installation), and its permission-* inputs come from the job's permissions:, so the agent's token is read-only; the compiler rejects write permissions on the agent job. Writes happen only in the safe-outputs job, for declared output types, within target-repo or allowed-repos and each type's max count, with a token scoped to that operation and revoked at job end.\nWhy: Every ring narrows the one outside it, so a write needs all of them to agree: installation, token repositories, token permissions and the safe-outputs policy. A personal access token is one wide ring that lives until someone rotates it.\nWhen: Use a GitHub App whenever a workflow reaches beyond its own repository or you want no long-lived tokens. assign-to-agent still needs a personal access token.",
      enter(dir) {
        show(dir < 0 ? LAST : 0);
      },
      onNext() {
        return step(1);
      },
      onPrev() {
        return step(-1);
      },
      steps() {
        return [cur, LAST];
      },
      still() {
        show(LAST);
      },
      el,
    };
  },
});
