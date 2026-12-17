window.CracktroDeck.slide({
  id: "findings-that-land",
  scope: true,
  build: ({ h, kpi, letters }) => {
    // Findings that land: eight docs auditors file issues; the findings handed to Copilot are mostly fixed by merged PRs, the unassigned ones mostly expire
    // [workflow, fixed, filed, % assigned to Copilot, evidence]; ranked by fixed share. Measured: refresh/findings-that-land.md
    const AUD = [
      [
        "enterprise-docs-audit",
        4,
        4,
        100,
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Enterprise docs audit issues",
          file: ".github/workflows/enterprise-docs-audit.md",
          first: 39,
          lines: ["  create-issue:", '    title-prefix: "[enterprise-docs] "', '    labels: [cookie, "backlog:docs"]', "    allowed-labels: [cookie]", "    max: 3", "    expires: 2d", "    deduplicate-by-title: true"],
          mark: [40, 44],
          note: "Enterprise Docs Audit files at most three confirmed gaps per run under the [enterprise-docs] prefix the table counts.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/enterprise-docs-audit.md?plain=1#L39-L45",
        }),
      ],
      [
        "spec-librarian",
        44,
        69,
        75,
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Spec librarian issues",
          file: ".github/workflows/spec-librarian.md",
          first: 36,
          lines: [
            "  create-issue:",
            "    assignees: copilot",
            "    close-older-issues: true",
            "    expires: 3d",
            "    labels:",
            "    - pkg-specifications",
            "    - review",
            "    - automation",
            "    max: 1",
            '    title-prefix: "[spec-librarian] "',
          ],
          mark: [37, 45],
          note: "Package Specification Librarian files one [spec-librarian] issue a day and assigns it to Copilot when it is created.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/spec-librarian.md?plain=1#L36-L45",
        }),
      ],
      [
        "multi-device-docs-tester",
        39,
        61,
        75,
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Multi-device docs issues",
          file: ".github/workflows/daily-multi-device-docs-tester.md",
          first: 59,
          lines: ["imports:", "  - uses: shared/daily-audit-base.md", "    with:", '      title-prefix: "[multi-device-docs] "', "      expires: 3d"],
          mark: [62, 63],
          note: "Multi-Device Docs Tester files its findings through the shared daily audit base, which sets its issue title prefix and expiry.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L59-L63",
        }),
      ],
      [
        "cli-consistency-checker",
        168,
        287,
        70,
        CracktroDeck.evidence({
          kind: "yaml",
          title: "CLI checker issue output",
          file: ".github/workflows/cli-consistency-checker.md",
          first: 82,
          lines: ["safe-outputs:", "  request-continuation:", "    max: 1", "  create-issue:", "    expires: 2d", '    title-prefix: "[cli-consistency] "', "    labels: [automation, cli, documentation, cookie]", "    max: 1"],
          mark: [85, 87],
          note: "CLI Consistency Checker files one [cli-consistency] issue per weekday run, the largest stream in the table.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/cli-consistency-checker.md?plain=1#L82-L89",
        }),
      ],
      [
        "doc-healer",
        13,
        29,
        69,
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Doc healer issues",
          file: ".github/workflows/daily-doc-healer.md",
          first: 25,
          lines: ["  create-issue:", "    assignees:", "    - copilot", "    expires: 3d", "    labels:", "    - documentation", "    - automation", '    title-prefix: "[doc-healer] "'],
          mark: [26, 27, 32],
          note: "Daily Documentation Healer assigns each [doc-healer] issue it files to Copilot.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-doc-healer.md?plain=1#L25-L32",
        }),
      ],
      [
        "spec-coverage-kiro",
        4,
        42,
        0,
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Spec coverage report issue",
          file: ".github/workflows/daily-spec-coverage-kiro.md",
          first: 39,
          lines: [
            "  create-issue:",
            "    expires: 2d",
            '    title-prefix: "[spec-coverage] "',
            '    labels: [automation, documentation, "backlog:reports"]',
            "    max: 1",
            "    close-older-issues: true",
            "    close-older-key: daily-spec-coverage-kiro",
          ],
          mark: [40, 41, 44],
          note: "Daily Spec Coverage Review files an unassigned rolling report that the next run closes and that expires after two days.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-spec-coverage-kiro.md?plain=1#L39-L45",
        }),
      ],
      [
        "github-docs-seo-optimizer",
        1,
        87,
        0,
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Docs SEO report issue",
          file: ".github/workflows/daily-github-docs-seo-optimizer.md",
          first: 31,
          lines: ["  create-issue:", '    title-prefix: "[github-docs-seo] "', '    labels: [documentation, automation, "backlog:docs"]', "    close-older-issues: true", "    expires: 7d", "    max: 1"],
          mark: [32, 34, 35],
          note: "Daily GitHub Docs SEO Optimizer files one unassigned report a day, closes the older one and lets each expire after seven days.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-github-docs-seo-optimizer.md?plain=1#L31-L36",
        }),
      ],
      [
        "designer-drift-audit",
        0,
        4,
        0,
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Designer drift draft PR",
          file: ".github/workflows/designer-drift-audit.md",
          first: 34,
          lines: ["  create-pull-request:", '    title-prefix: "[designer-drift] "', '    labels: ["drift-audit", "automated"]', "    max: 1", "    draft: true"],
          mark: [34, 35],
          note: "Designer Drift Audit now previews a draft pull request instead of filing issues, so its four measured issues predate this configuration.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/designer-drift-audit.md?plain=1#L34-L38",
        }),
      ],
    ];
    const pct = (a, b) => Math.round((100 * a) / b);
    const table = h(
      "div",
      { class: "ftl-t" },
      h("div", { class: "ftl-r hd" }, h("span", {}, "auditor"), h("span", {}, "fixed by a merged PR"), h("span", {}, "%"), h("span", {}, "of"), h("span", {}, "→ Copilot"), h("span", {})),
      AUD.map(([n, f, t, c, ev], i) => {
        const p = pct(f, t);
        ev.classList.add("ftl-evb");
        return h(
          "div",
          { class: "ftl-r" + (i && !c && AUD[i - 1][3] ? " cut" : "") },
          h("span", {}, n),
          h("div", { class: "ftl-bar" }, h("b", { "--w": p + "%", "--i": i })),
          h("span", { class: "p " + (c ? "g" : "x") }, p + "%"),
          h("span", { class: "n" }, f + "/" + t),
          h("span", { class: "c" + (c ? "" : " z") }, c + "%"),
          ev
        );
      })
    );
    const card = (cls, i, tag, title, who, why, state, ev) => {
      ev.classList.add("ftl-evb");
      return h(
        "div",
        { class: "ftl-card " + cls, "--i": i },
        h("div", { class: "ftl-ill" }, tag),
        h("h4", {}, title),
        h("p", { class: cls === "x" ? "no" : "" }, "Assignee: ", h("b", {}, who)),
        h("p", {}, why),
        h("span", { class: "s" }, state),
        ev
      );
    };
    const cards = h(
      "div",
      { class: "ftl-cards" },
      card(
        "g",
        0,
        "illustrative · finding",
        "[cli-consistency] compile --help lists a flag the docs never mention",
        "Copilot",
        "One defect, its evidence, a fix anyone can check",
        "PR merged · 4 h",
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Checkable finding format",
          file: ".github/workflows/cli-consistency-checker.md",
          first: 138,
          lines: [
            "Create one consolidated issue:",
            "- **Title**: `CLI Consistency Issues - [Date]`",
            "- **Body must include**:",
            "  - Summary and severity breakdown (`high`/`medium`/`low`)",
            "  - Grouped findings by category",
            "  - For each finding: affected commands, exact quoted CLI output, expected vs actual, suggested fix, priority",
            "  - Inspection metadata (commands inspected, date, method)",
          ],
          mark: [143],
          note: "Each CLI finding carries the quoted output, expected versus actual and a suggested fix, which is what makes it checkable once handed to Copilot.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/cli-consistency-checker.md?plain=1#L138-L144",
        })
      ),
      card(
        "x",
        1,
        "illustrative · report",
        "[github-docs-seo] Daily report: 12 pages to improve",
        "none",
        "Tomorrow's report replaces it; it expires in 7 days",
        "Closed as not planned",
        CracktroDeck.evidence({
          kind: "markdown",
          title: "One daily SEO report",
          file: ".github/workflows/daily-github-docs-seo-optimizer.md",
          first: 57,
          lines: [
            "1. A custom Copilot SDK TypeScript driver already generated exactly 10 realistic requests and ran 10 isolated baseline Copilot evaluation sessions before this reporting session began.",
            "2. Use only the driver-supplied structured dataset that appears later in this prompt. Do not call `automation-request-generator`, `baseline-copilot-evaluator`, or any replacement tool. Do not generate new requests or rerun evaluations.",
            "3. Preserve every evaluator result, including its ranked options and documentation pages.",
            "4. Analyze the complete result set. Do not inspect the workspace, discover tools, or add facts not supported by the provided evaluator outputs.",
            "5. Use only configured safe-output reporting tools in this final session to create exactly one issue containing the report and documentation update plan.",
          ],
          mark: [61],
          note: "The SEO optimizer bundles a whole day's analysis into exactly one report issue, with no single defect for an assignee to fix.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-github-docs-seo-optimizer.md?plain=1#L57-L61",
        })
      )
    );
    const ftm = h(
      "div",
      { class: "dhm" },
      h(
        "div",
        { class: "dhm-k" },
        kpi("583", "findings filed", "by 8 docs auditors"),
        kpi("273", "fixed by", ["merged PRs", h("br"), h("i", {}, "255 by Copilot")]),
        kpi("79%", "fixed when", ["assigned to Copilot", h("br"), h("i", {}, "256 of 323")], "g"),
        kpi("7%", "fixed when", ["left unassigned", h("br"), h("i", {}, "17 of 260")], "r")
      )
    );
    return {
      group: "process",
      under: "docs",
      notes:
        "What: A measured table from gh-aw, snapshot 15 November 2026: every issue filed by eight docs-auditing workflows, matched by title prefix, 12 November 2025 to 15 November 2026, excluding failure reports. 583 filed, 273 closed by merged pull requests, 255 of those by Copilot. Findings assigned to Copilot were fixed 79 percent of the time (256 of 323); unassigned ones 7 percent (17 of 260). The two issue cards are an illustrative example.\nWhy: The hand-off, not the auditor, separates findings that land from those that don't. This is correlation, not proof: maintainers assign the findings worth fixing, and some unassigned reports expire by design.\nWhen: When you build an auditor, file one checkable defect per issue and route it to an agent that can fix it.",
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Eight agents audit the docs; the findings handed to Copilot get fixed"), h("h2", {}, letters("Findings "), letters("that land", "l-grad"))),
        table,
        cards,
        ftm,
        h("div", { class: "dhm-cap" }, "MEASURED · snapshot 15 Nov 2026 · issues 12 Nov 2025–15 Nov 2026 (368 d) · cards illustrative")
      ),
    };
  },
});
