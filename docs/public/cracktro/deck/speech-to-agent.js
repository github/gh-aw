window.CracktroDeck.slide({
  id: "speech-to-agent",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement, withPrompt }) => {
    // Speech To Agent (speak → map → grep): a DICTATION.md glossary turns misheard speech-to-text into the exact identifiers agents can grep; a namer agent renames APIs to be findable and a dictation agent adds the new names to the glossary
    resetIndex();
    const VW = 1800,
      VH = 620;
    const ico = aw.icon;
    const agent = (id, x, y, w, label, evidence) => aw.agent({ id, x, y, w, label, evidence });
    // illustrative: misheard speech-to-text, the glossary identifier it maps to, and synthetic grep counts
    const EX = [
      ["cash memory", "cache-memory", 214, 31],
      ["depend a bot", "Dependabot", 57, 12],
      ["fire wall", "firewall", 163, 27],
      ["A W dot Y M L", "aw.yml", 42, 9],
    ];
    // synthetic renames: [old, new, how it is spoken, glossary identifier]
    const REN = [
      ["procSO()", "parseSafeOutputs()", "parse safe outputs", "parseSafeOutputs"],
      ["doCfg()", "loadConfig()", "load config", "loadConfig"],
      ["hndl()", "handleComment()", "handle comment", "handleComment"],
      ["chk()", "checkPermissions()", "check permissions", "checkPermissions"],
    ];
    // [edge id, path, color, label, lx, ly, anchor]; b = the speaker, p = agents, g = keeping names and glossary in sync
    const EDGES = [
      ["e0", "M106 190 H142", "b", [], 0, 0, "start"],
      ["e1", "M476 190 H556", "b", ["maps"], 516, 162, "middle"],
      ["e2", "M1112 190 H1198", "p", ["prompt"], 1155, 162, "middle"],
      ["e3", "M1236 226 V272", "p", ["greps"], 1252, 256, "start"],
      ["e4", "M1290 422 V502", "g", ["rename for", "findability"], 1306, 452, "start"],
      ["e5", "M1254 540 H1094", "g", ["proposes"], 1174, 512, "middle"],
      ["e6", "M698 540 H488", "g", ["new name"], 593, 512, "middle"],
      ["e7", "M200 504 V390", "g", ["opens PR"], 216, 456, "start"],
      ["e8", "M454 350 H556", "g", ["merges"], 505, 322, "middle"],
    ];
    const SEQ = [
      ["e0", "nRaw", 900],
      ["e1", "nDict"],
      ["e2", "nAgent"],
      ["e3", "nGrep", 1200],
      ["e4", "nNamer", 1200],
      ["e5", "nRen"],
      ["e6", "nDP"],
      ["e7", "nMaint", 1200],
      ["e8", "dgNew", 1200],
    ];
    const LANE = { nMic: 0, nRaw: 0, nMaint: 0, nDict: 1, nAgent: 2, nGrep: 2 };
    const MK = { g: ["dgG", "#3fb950"], b: ["dgB", "#4493f8"], p: ["dgP", "#ab7df8"] };
    let g = startGroup(svgElement("defs"));
    for (const [id, col] of Object.values(MK)) g = [g, aw.arrow(id, col)];
    g = [g, endGroup];
    g = [
      g,
      aw.lanes(
        [
          [0, 520, "SPEAK"],
          [520, 1150, "MAP"],
          [1150, VW, "GREP"],
        ],
        { id: "dgLane", width: VW, height: 430 }
      ),
    ];
    g = [g, [svgElement("rect", { class: "dg-band", x: "0", y: "470", width: String(VW), height: "150" }), svgElement("text", { class: "fm-lane-t", x: "1680", y: "546" }, "KEEP IN SYNC")]];
    g = [g, aw.edges(EDGES, { marker: c => MK[c][0] })];
    g = [
      g,
      svgElement(
        "g",
        { class: "dg-mic", id: "nMic" },
        svgElement("circle", { class: "dg-ring", cx: "70", cy: "190", r: "34" }),
        svgElement("circle", { cx: "70", cy: "190", r: "34", fill: "#1f6feb" }),
        svgElement("rect", { x: "62", y: "170", width: "16", height: "26", rx: "8", fill: "#f0f6fc" }),
        svgElement("path", { d: "M57 190a13 13 0 0 0 26 0M70 203v9M63 212h14", fill: "none", stroke: "#f0f6fc", "stroke-width": "3", "stroke-linecap": "round" })
      ),
    ];
    g = [g, svgElement("text", { class: "dg-cap", x: "70", y: "254" }, "voice")];
    g = [
      g,
      svgElement(
        "g",
        { class: "fm-out", id: "nRaw" },
        svgElement("rect", { x: "146", y: "120", width: "328", height: "142", rx: "14" }),
        svgElement("text", { class: "dg-hd", x: "166", y: "156" }, "SPEECH-TO-TEXT"),
        svgElement("text", { class: "dg-raw", x: "166", y: "206", id: "dgRaw" }),
        svgElement("text", { class: "dg-miss", x: "166", y: "242" }, "grep → 0 matches")
      ),
    ];
    g = [
      g,
      [
        startGroup(svgElement("g", { class: "dg-dict", id: "nDict" })),
        svgElement("rect", { class: "dg-card", x: "560", y: "84", width: "550", height: "326", rx: "16" }),
        ico("tasklist", 590, 116, 22, "#9198a1"),
        svgElement("text", { class: "dg-hd", x: "610", y: "122" }, "DICTATION.md"),
        svgElement("text", { class: "dg-hd", x: "1090", y: "122", "text-anchor": "end" }, "SPOKEN → CODE"),
      ],
    ];
    const row = (cls, id, y, spoken, ident, sid = {}, iid = {}) =>
      svgElement(
        "g",
        { class: String(cls), id: String(id) },
        svgElement("rect", { x: "570", y: String(y - 22), width: "530", height: "44", rx: "10" }),
        svgElement("text", { x: "590", y: String(y + 7), ...sid }, spoken),
        svgElement("text", { x: "870", y: String(y + 7), "text-anchor": "middle" }, "→"),
        svgElement("text", { class: "dg-id", x: "894", y: String(y + 7), ...iid }, ident)
      );
    EX.forEach(([s, id], i) => (g = [g, row("dg-row", "dgRow" + i, 168 + i * 50, `"${s}"`, id)]));
    g = [g, [row("dg-new", "dgNew", 372, "", "", { id: "dgNewS" }, { id: "dgNewI" }), endGroup]];
    g = [
      g,
      agent("nAgent", 1236, 190, 160, "Agent", {
        kind: "markdown",
        title: "Real agent dictation",
        file: "docs/src/content/docs/reference/custom-agent-for-aw.mdx",
        first: 104,
        lines: [
          "## Dictating Agentic Workflows",
          "",
          'When creating agentic workflows using speech-to-text (dictation), you may encounter terminology mismatches and formatting issues common to voice recognition systems. To help correct these issues, use the [dictation instructions prompt](https://raw.githubusercontent.com/github/gh-aw/main/DICTATION.md) or <CopyEntireFileButton filePath="https://raw.githubusercontent.com/github/gh-aw/main/DICTATION.md" label="Copy dictation instructions" />.',
          "",
          'This prompt corrects terminology (e.g., "ghaw" → "gh-aw"), removes filler words, and transforms dictated sentences into clear, imperative task descriptions. Load it into your AI assistant before or after dictating to improve accuracy.',
        ],
        mark: [108],
        note: "The agent loads the dictation instructions, so dictated words reach it as the project's exact terms.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/custom-agent-for-aw.mdx?plain=1#L104-L108",
      }),
    ];
    g = [g, svgElement("text", { class: "dg-ident", id: "dgIdent", x: "1424", y: "198" }, svgElement("tspan", { class: "dg-k" }, "uses "), svgElement("tspan", { id: "dgIdentV" }))];
    g = [
      g,
      svgElement(
        "g",
        { class: "fm-out dg-term", id: "nGrep" },
        ...deckChildren(
          svgElement("rect", { class: "dg-tb", x: "1180", y: "276", width: "600", height: "144", rx: "14" }),
          ["#f85149", "#d29922", "#3fb950"].map((c, k) => svgElement("circle", { cx: String(1204 + k * 22), cy: "298", r: "6", fill: String(c) })),
          svgElement("text", { class: "dg-hd", x: "1272", y: "304" }, "bash"),
          svgElement("text", { class: "dg-cmd dg-tl", x: "1204", y: "352", id: "dgCmd" }),
          svgElement("text", { class: "dg-hit dg-tl", x: "1204", y: "396", id: "dgHit" })
        )
      ),
    ];
    g = [
      g,
      [
        agent("nNamer", 1290, 540, 250, "Function Namer", {
          kind: "yaml",
          title: "Real function namer",
          file: ".github/workflows/daily-function-namer.md",
          first: 4,
          lines: [
            "name: Daily Go Function Namer",
            "description: Analyzes one Go package per day with Serena and implements validated internal function renames in a bounded draft PR, rotating packages via cache-memory",
            "intent: Improve Go function discoverability for coding agents without changing behavior or duplicating existing work.",
            "on:",
            "  schedule: daily",
            "  workflow_dispatch:",
          ],
          mark: [6, 8],
          note: "A daily workflow renames Go functions so coding agents can find them.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-function-namer.md?plain=1#L4-L9",
        }),
        svgElement("text", { class: "dg-cap", x: "1290", y: "604" }, "daily"),
      ],
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "fm-out dg-chip", id: "nRen" },
        svgElement("rect", { x: "700", y: "512", width: "390", height: "56", rx: "14" }),
        svgElement("text", { x: "895", y: "548" }, svgElement("tspan", { class: "dg-old", id: "dgOld" }), " → ", svgElement("tspan", { class: "dg-nn", id: "dgNN" }))
      ),
    ];
    g = [
      g,
      [
        agent("nDP", 200, 540, 280, "Dictation Prompt", {
          kind: "yaml",
          title: "Real dictation prompt",
          file: ".github/workflows/dictation-prompt.md",
          first: 4,
          lines: [
            "name: Dictation Prompt Generator",
            "description: Generates optimized prompts for voice dictation and speech-to-text workflows",
            "on:",
            "  workflow_dispatch:",
            "  schedule:",
            '    - cron: "weekly on sunday around 6:00"  # ~6 AM UTC on Sundays (scattered)',
          ],
          mark: [4, 9],
          note: "A weekly workflow regenerates the dictation prompt.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/dictation-prompt.md?plain=1#L4-L9",
        }),
        svgElement("text", { class: "dg-cap", x: "200", y: "604" }, "weekly"),
      ],
    ];
    g = [
      g,
      aw.maintainer({
        id: "nMaint",
        x: 200,
        y: 350,
        w: 250,
        cls: "mra-dev",
        evidence: {
          kind: "markdown",
          title: "Real approval gate",
          file: "docs/src/content/docs/reference/frontmatter-full.md",
          first: 11127,
          lines: [
            "    # Enable auto-merge for the pull request. Accepts true/false, an explicit merge",
            "    # method (squash, merge, rebase), or a GitHub Actions expression resolving to any",
            "    # of those values. When enabled, the PR will be automatically merged once all",
            "    # required checks pass and required approvals are met. Auto-merge is withheld and",
            "    # independent review is required when protected-file changes trigger the",
          ],
          mark: [11129, 11130],
          note: "The dictation workflow sets auto-merge, so its pull request merges only once a maintainer's required approval is met.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/frontmatter-full.md?plain=1#L11127-L11131",
        },
      }),
    ];
    g = [g, svgElement("circle", { class: "fm-dot mra-dot", r: "8" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg dg-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.setAttribute("role", "img");
    svg.setAttribute(
      "aria-label",
      "Speech To Agent: a misheard speech-to-text phrase is mapped by the DICTATION.md glossary to the exact identifier, the agent greps it and finds matches; a daily namer agent proposes clearer API names, a weekly dictation agent opens a pull request adding them to the glossary, and the maintainer reviews and merges it"
    );
    svg.style.setProperty("--c", "#4493f8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id);
    // Show evidence for the custom SVG nodes: each button is centred at viewBox (x, y) of the .dg-svg box (left 110px, top 280px, 1700/1800 scale)
    const place = (b, x, y) => {
      b.classList.add("ct-evb");
      b.style.left = `${Math.round(110 + (x * 1700) / 1800 - 16)}px`;
      b.style.top = `${Math.round(280 + (y * 1700) / 1800 - 16)}px`;
      return b;
    };
    const micEv = place(
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real dictation how-to",
        file: "docs/src/content/docs/setup/working-with-workflows.mdx",
        first: 59,
        lines: [
          "## Creating Workflows by Dictation",
          "",
          'When creating workflows with speech-to-text, use the [dictation instructions](https://raw.githubusercontent.com/github/gh-aw/main/DICTATION.md) to correct terminology and formatting. <CopyEntireFileButton filePath="https://raw.githubusercontent.com/github/gh-aw/main/DICTATION.md" label="Copy dictation instructions" />',
          "",
          "The prompt normalizes terms such as “ghaw” to “gh-aw” and “work flow” to “workflow,” removes filler words, and turns conversational input into an imperative task description. Load it into the assistant before or after dictating.",
        ],
        mark: [59, 61],
        note: "The docs tell you to create workflows by voice, with speech-to-text.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/setup/working-with-workflows.mdx?plain=1#L59-L63",
      }),
      104,
      150
    );
    const rawEv = place(
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real misheard terms",
        file: ".github/aw/agentic-chat.md",
        first: 92,
        lines: [
          "## Terminology",
          "",
          "Use gh-aw terms (see dictation instructions):",
          '- "agentic" (not "agent-ick"/"agent-tick")',
          '- "workflow" (not "work flow")',
          '- "frontmatter" (not "front matter")',
          '- "gh-aw" (not "ghaw"/"G H A W")',
          '- Hyphenated: "safe-outputs", "cache-memory", "max-turns"',
        ],
        mark: [95, 98, 99],
        note: "Speech-to-text writes words such as agent-ick, work flow or G H A W where the code says agentic, workflow and gh-aw.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/agentic-chat.md?plain=1#L92-L99",
      }),
      446,
      148
    );
    const dictEv = place(
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real glossary spec",
        file: ".github/workflows/dictation-prompt.md",
        first: 133,
        lines: [
          "Create `DICTATION.md` with:",
          "- Frontmatter with name and description fields",
          "- Title: Dictation Instructions",
          "- Technical Context: Brief description of gh-aw",
          "- Project Glossary: 256 terms, alphabetically sorted, one per line",
          "- Fix Speech-to-Text Errors: Common misrecognitions → correct terms",
          "- Clean Up and Improve Text: Instructions for removing filler words and improving clarity",
        ],
        mark: [137, 138],
        note: "DICTATION.md holds the project glossary and maps common misrecognitions to the correct terms.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/dictation-prompt.md?plain=1#L133-L139",
      }),
      1110,
      84
    );
    const newEv = place(
      CracktroDeck.evidence({
        kind: "pull",
        title: "Real dictation brief",
        file: "PR #21059 · [docs] Update dictation skill instructions",
        outcome: "Merged",
        first: 11,
        lines: [
          "- `staged-mode` — Preview execution mode",
          "- `concurrency-group` — Job concurrency control",
          "- `link-sub-issue` — Sub-issue linking",
          "- `NDJSON`, `SARIF` — File formats used in workflows",
          "- `guard-policy`, `min-integrity` — GitHub MCP guard policies",
          "- `activation-job`, `agent-job` — Job type terminology",
          "- `auto-close`, `trial-ops`, `spec-ops`, `task-ops`, `chat-ops` — Workflow patterns",
          "- `ANTHROPIC_BASE_URL`, `OPENAI_BASE_URL`, `api-target` — Custom API endpoints",
        ],
        mark: [11],
        note: "Dictation Prompt Generator opened this pull request adding new terms to the glossary; a maintainer merged it.",
        href: "https://github.com/github/gh-aw/pull/21059",
        source: {
          kind: "markdown",
          file: ".github/workflows/dictation-prompt.md",
          first: 71,
          lines: [
            "Create a concise dictation instruction file at `DICTATION.md` that:",
            "1. Contains a glossary of exactly 256 project-specific terms extracted from documentation",
            "2. Provides instructions for fixing speech-to-text errors (ambiguous terms, spacing, hyphenation)",
          ],
          mark: [72, 73],
          note: "A weekly workflow regenerates DICTATION.md with a 256-term glossary and rules for fixing speech-to-text errors.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/dictation-prompt.md?plain=1#L71-L73",
        },
      }),
      1144,
      372
    );
    const grepEv = place(
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real reference search",
        file: ".github/workflows/daily-function-namer.md",
        first: 105,
        lines: [
          "- Require Serena semantic evidence for the declaration and every reference.",
          "  Search repository-wide, including tests, for textual references, build tags,",
          "  reflection, string-based lookup, and generated callers. Skip uncertain",
          "  references/constraints, collisions, or out-of-scope callers.",
        ],
        mark: [106],
        note: "Agents find code by searching the repository for an identifier's exact textual references.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-function-namer.md?plain=1#L105-L108",
      }),
      1752,
      300
    );
    const renEv = place(
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real rename rule",
        file: ".github/workflows/daily-function-namer.md",
        first: 142,
        lines: [
          "Prefer clear verb+noun names discoverable from a task description. Look for",
          "generic verbs, obscure abbreviations, implementation details, or mismatched",
          "behavior. Reject stylistic swaps like `makeConfig` to `createConfig`.",
        ],
        mark: [142, 143],
        note: "The namer replaces obscure abbreviations with verb+noun names you can say and an agent can find.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-function-namer.md?plain=1#L142-L144",
      }),
      1074,
      498
    );
    const fill = c => {
      const [s, id, n, f] = EX[c % EX.length],
        [old, nn, rs, ri] = REN[c % REN.length];
      $("dgRaw").textContent = `"${s}"`;
      $("dgIdentV").textContent = id;
      $("dgCmd").textContent = `$ grep -rn "${id}" .`;
      $("dgHit").textContent = `✓ ${n} matches in ${f} files`;
      $("dgOld").textContent = old;
      $("dgNN").textContent = nn;
      $("dgNewS").textContent = `+ "${rs}"`;
      $("dgNewI").textContent = ri;
    };
    const flow = aw.process({
      svg,
      seq: SEQ,
      start: 900,
      step: 1000,
      hold: 2000,
      first: "nMic",
      lane: LANE,
      lanePrefix: "dgLane",
      clear: ["on", "hot", "pick"],
      colour: p => MK[p.classList[1]][1],
      pop: n => sfx.pop(n),
      onCycle: fill,
      onLight: (id, c) => {
        if (id === "nDict") $("dgRow" + (c % EX.length)).classList.add("pick");
        if (id === "nAgent") $("dgIdent").classList.add("on");
      },
    });
    return withPrompt({
      group: "process",
      notes:
        "What: Illustrative: phrases come from gh-aw's real DICTATION.md, but grep counts and renames are synthetic, and the maintainer is the Mona avatar. Speech-to-text writes cash memory for cache-memory, so grep finds nothing. DICTATION.md, pasted into your dictation app, maps spoken forms to exact identifiers. A daily agent proposes speakable function names, and a weekly one adds new terms by pull request for the maintainer to review.\nWhy: Agents search exact tokens; dictation produces words. A shared glossary bridges them.\nWhen: Use it if you prompt agents by voice in a codebase full of compound identifiers.",
      enter() {
        flow.reset();
      },
      tick: flow.tick,
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Dictate to agents · say the word, hit the symbol"), h("h2", {}, letters("Speech To "), letters("Agent", "l-grad"))),
        svg,
        micEv,
        rawEv,
        dictEv,
        newEv,
        grepEv,
        renEv,
        h("div", { class: "sdd-chips" }, h("b", {}, "in gh-aw"), ...["DICTATION.md", "dictation-prompt", "daily-function-namer"].map(n => h("span", {}, n)))
      ),
    });
  },
});
