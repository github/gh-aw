window.CracktroDeck.slide({
  id: "continuous-web-accessibility",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Continuous Web Accessibility: the daily multi-device docs tester reports accessibility findings on the docs website; Copilot ships one small fix at a time. The timeline, categories and latest check are mined from gh-aw's merged pull requests and report issues
    resetIndex();
    // measured: merged pull requests that closed a `🔍 Multi-Device Docs Testing Report` issue with an accessibility fix to the docs site, 13 Jan to 3 Dec 2026 (snapshot 4 Dec 2026)
    // [merged, PR, lane, fix, before, after, success criteria (mapped from the PR description), regression re-fix]
    const FIX = [
      ["2026-01-13", 9784, 0, "Mobile touch targets", "15–16 controls under 44 px on phones", "44 × 44 px minimum", "2.5.5 AAA"],
      ["2026-01-27", 12075, 1, "Header landmark and skip-link focus", "header links outside a named nav", "nav aria-label · visible skip-link focus", "1.3.1 A · 2.4.1 A"],
      ["2026-03-15", 21019, 3, "Search results announced", "result updates silent", 'aria-live="polite" region', "4.1.3 AA"],
      ["2026-03-23", 22463, 1, "Skip link component", "attribute-selector CSS hack", "“Skip to main content” link", "2.4.1 A"],
      ["2026-03-25", 22891, 0, "Footer and theme-toggle targets", "19 px tall", "44 px tall", "2.5.5 AAA"],
      ["2026-04-02", 24099, 3, "Copy buttons named", "title attribute only", "aria-label on every copy button", "4.1.2 A"],
      ["2026-04-16", 26660, 3, "Labelled table cards and videos", "unlabelled mobile cells and videos", "data-label at build time · video titles", "1.3.1 A · 4.1.2 A"],
      ["2026-04-20", 27342, 4, "Video fallback link text", "“here”", "“Download {title}” · caption track", "2.4.4 A · 1.2.2 A"],
      ["2026-04-21", 27583, 5, "High contrast and forced colours", "no prefers-contrast handling", "stronger focus · forced-colors rules", "1.4.11 AA · 2.4.7 AA"],
      ["2026-04-26", 28618, 1, "Skip-link target", "#_top", "#main-content", "2.4.1 A"],
      ["2026-04-27", 28786, 0, "Mobile table-cell targets", "24 px", "44 px · regression test", "2.5.5 AAA"],
      ["2026-07-13", 45224, 1, "Skip-link target restored", "home-page target missing", "#starlight__main · regression test", "2.4.1 A", 1],
      ["2026-08-22", 54748, 3, "Logo home link named", "no name on mobile", 'aria-label · decorative alt=""', "4.1.2 A · 2.4.4 A"],
      ["2026-10-31", 73533, 4, "Decorative logos hidden", "logo SVGs announced", "hidden from assistive tech", "1.1.1 A"],
      ["2026-11-04", 74795, 2, "One page-level heading", "several visible <h1>", "one <h1> · hero <h2>", "1.3.1 A"],
      ["2026-11-15", 78010, 2, "Hero title promoted", "hero title not the <h1>", "hero title is the <h1>", "1.3.1 A", 1],
      ["2026-12-03", 83759, 2, "One page-level heading again", "multiple <h1>", "one <h1> · alternates <h2>", "1.3.1 A", 1],
    ];
    // [category, success criteria, levels]
    const LANES = [
      ["Touch targets", "2.5.5 Target Size", "AAA"],
      ["Skip link & landmarks", "2.4.1 Bypass Blocks · 1.3.1", "A"],
      ["Headings", "1.3.1 Info and Relationships", "A"],
      ["Names, labels & status", "4.1.2 · 4.1.3", "A · AA"],
      ["Images & media", "1.1.1 · 1.2.2 · 2.4.4", "A"],
      ["Contrast & focus", "1.4.11 · 2.4.7", "AA"],
    ];
    // illustrative loop; each detail names the real mechanism of `daily-multi-device-docs-tester`
    const LOOP = [
      ["Inspect", "Playwright on the built docs, ten viewports"],
      ["Detect & prioritize", "one report: critical · warning · passed"],
      ["Fix", "assigned to Copilot: one focused PR"],
      ["Validate", "docs build, Playwright checks, review"],
      ["Show before → after", "the PR quotes the finding and the change"],
      ["Repeat", "tomorrow's run catches regressions"],
    ];
    // one Show evidence button per loop step, in LOOP order
    const LOOP_EV = [
      CracktroDeck.evidence({
        kind: "issue",
        title: "Real accessibility audit step",
        file: "Issue #51530 · 🔍 Multi-Device Docs Testing Report - 2026-08-09",
        outcome: "Fixed by Copilot · PR #51540 merged",
        first: 27,
        lines: [
          "- iPhone 12 (390x844): Layout rendered correctly, no overflow, landmarks present, warning on nav click timeout.",
          "- iPhone 12 Pro Max (428x926): Layout rendered correctly, no overflow, landmarks present, warning on nav click timeout.",
          "- Pixel 5 (393x851): Layout rendered correctly, no overflow, landmarks present, warning on nav click timeout.",
          "- Galaxy S21 (360x800): Layout rendered correctly, no overflow, landmarks present, warning on nav click timeout.",
          "",
          "#### Tablet Devices",
          "- iPad (768x1024): Layout rendered correctly, no overflow, landmarks present, warning on nav click timeout.",
          "- iPad Pro 11 (834x1194): Layout rendered correctly, no overflow, landmarks present, warning on nav click timeout.",
        ],
        mark: [27],
        note: "Multi-Device Docs Tester inspected each viewport and filed this report; Copilot fixed it in a merged pull request (#51540).",
        href: "https://github.com/github/gh-aw/issues/51530",
        source: {
          kind: "yaml",
          file: ".github/workflows/daily-multi-device-docs-tester.md",
          first: 233,
          lines: [
            "For each device viewport, use playwright-cli to:",
            '- Open browser with `--config "${{ github.workspace }}/.playwright/cli.config.json"` once per run',
            "- Set viewport size and navigate to `http://localhost:4321/gh-aw/`",
            "- Take screenshots and run accessibility audits",
            "- Test interactions (navigation, search, buttons)",
            "- Check for layout issues (overflow, truncation, broken layouts)",
          ],
          mark: [235, 236],
          note: "For each device viewport, the docs tester takes screenshots and runs accessibility audits.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L233-L238",
        },
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real severity triage",
        file: ".github/workflows/daily-multi-device-docs-tester.md",
        first: 246,
        lines: [
          "## Step 4: Analyze Results",
          "",
          "Organize findings by severity:",
          "- 🔴 **Critical**: Blocks functionality or major accessibility issues",
          "- 🟡 **Warning**: Minor issues or potential problems",
          "- 🟢 **Passed**: Everything working as expected",
        ],
        mark: [249, 250, 251],
        note: "The tester sorts every finding into critical, warning or passed before it files one report.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L246-L251",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real Copilot hand-off",
        file: ".github/workflows/issue-monster.md",
        first: 599,
        lines: [
          "**Filtering Applied:**",
          '- ✅ Only open issues **with "cookie" label** (indicating approved work queue items from automated workflows)',
          "- ✅ Excluded issues with labels: wontfix, duplicate, invalid, question, discussion, needs-discussion, blocked, on-hold, waiting-for-feedback, needs-more-info, no-bot, no-campaign, copilot-retry-blocked",
          "- ✅ Excluded issues with campaign labels (campaign:*) - these are managed by campaign orchestrators",
        ],
        mark: [600],
        note: "The docs tester labels its reports cookie, and Issue Monster hands open cookie issues to the Copilot coding agent.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L599-L602",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real docs build on PRs",
        file: ".github/workflows/docs.yml",
        first: 11,
        lines: ["  pull_request:", "    paths:", "      - 'docs/**'", "      - '!docs/adr/**'", "      - '.github/scripts/prepare_cracktro.mjs'", "      - '.github/workflows/docs.yml'"],
        mark: [11, 13],
        note: "Every pull request that touches the docs site rebuilds it in CI before a maintainer reviews and merges.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/docs.yml?plain=1#L11-L16",
      }),
      CracktroDeck.evidence({
        kind: "pull",
        title: "Real before → after PR",
        file: "PR #83759 body · Use a single page-level heading on the landing page",
        outcome: "Merged 3 Dec 2026 · fixes #83715",
        first: 1,
        lines: [
          "The landing page had multiple `h1` elements across its hero variants, which can make screen-reader heading navigation less clear. Keep one page-level `h1` and use `h2` for alternate hero titles.",
          "",
          "- **Heading hierarchy:** Change alternate hero titles to `h2`; retain the default hero as the sole `h1`.",
          "- **Regression coverage:** Assert the landing page has one `h1` and two alternate `h2`s.",
        ],
        mark: [1, 3],
        note: "Copilot's pull request quotes the report's finding (multiple h1) and states the change (one h1, alternates h2).",
        href: "https://github.com/github/gh-aw/pull/83759",
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real daily schedule",
        file: ".github/workflows/daily-multi-device-docs-tester.md",
        first: 6,
        lines: ["on:", "  schedule: daily", "  workflow_dispatch:"],
        mark: [7],
        note: "schedule: daily reruns the tester every day, so a regression shows up in the next report.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L6-L8",
      }),
    ];
    const MON = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
    const Y0 = Date.UTC(2026, 0, 1),
      YD = Date.UTC(2027, 0, 1) - Y0;
    const pos = d => (Date.parse(d + "T00:00:00Z") - Y0) / YD;
    const day = d => {
      const [y, m, n] = d.split("-");
      return `${+n} ${MON[m - 1]} ${y}`;
    };
    const rows = LOOP.map(([t, d], i) => h("li", { class: "a11y-step" }, h("span", { class: "a11y-n", "aria-hidden": "true" }, String(i + 1)), h("div", {}, h("b", {}, t), h("span", {}, d)), LOOP_EV[i]));
    const loop = h(
      "div",
      { class: "a11y-loop", role: "group", "aria-label": "Daily accessibility loop, illustrative" },
      h("div", { class: "a11y-t" }, h("span", {}, "DAILY LOOP"), h("span", { class: "a11y-ill" }, "ILLUSTRATIVE")),
      h("ol", {}, ...rows)
    );
    const tiers = h(
      "div",
      { class: "a11y-tiers", role: "list", "aria-label": "Automated checks, tested criteria and conformance are different claims" },
      h("div", { class: "a11y-tier", role: "listitem" }, h("b", {}, "✓ AUTOMATED CHECKS"), h("span", {}, "agent Playwright checklist, not an axe or Lighthouse score")),
      h("div", { class: "a11y-tier", role: "listitem" }, h("b", {}, "✓ WCAG CRITERIA TOUCHED"), h("span", {}, "10 criteria: 6 A · 3 AA · 1 AAA, mapped from PR text")),
      h("div", { class: "a11y-tier no", role: "listitem" }, h("b", {}, "✕ FORMAL CONFORMANCE"), h("span", {}, "not claimed: needs a manual audit with assistive tech"))
    );
    const dots = [];
    const lanes = LANES.map(([name, sc, lv], li) => {
      const track = h("div", { class: "a11y-track" });
      const n = FIX.filter(f => f[2] === li).length;
      const lane = h("div", { class: "a11y-lane", role: "listitem" }, h("div", { class: "a11y-cat" }, h("b", {}, name), h("span", {}, sc, " ", h("i", {}, lv))), track, h("div", { class: "a11y-cnt", "aria-label": `${n} fixes` }, String(n)));
      FIX.forEach((f, i) => {
        if (f[2] !== li) return;
        const b = h("button", {
          class: "a11y-dot" + (f[7] ? " re" : ""),
          type: "button",
          style: `left:${(pos(f[0]) * 100).toFixed(2)}%;--i:${i}`,
          "aria-label": `PR ${f[1]}, merged ${day(f[0])}: ${f[3]}${f[7] ? ", re-fix after a regression" : ""}`,
        });
        b.addEventListener("click", () => card(i));
        b.addEventListener("focus", () => card(i));
        dots.push(b);
        track.append(b);
      });
      return lane;
    });
    let path = "M0 100",
      cum = 0;
    for (const f of FIX) {
      const x = (pos(f[0]) * 1000).toFixed(1);
      path += ` H${x} V${(100 - (++cum / FIX.length) * 92).toFixed(1)}`;
    }
    path += " H1000";
    const cumSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    cumSvg.setAttribute("class", "a11y-cum");
    cumSvg.setAttribute("viewBox", "0 0 1000 100");
    cumSvg.setAttribute("preserveAspectRatio", "none");
    cumSvg.setAttribute("aria-hidden", "true");
    cumSvg.replaceChildren(...deckChildren([svgElement("path", { class: "a11y-area", d: String(path) + " V100 Z" }), svgElement("path", { class: "a11y-line", d: String(path), pathLength: "1" })]));
    const tl = h(
      "div",
      { class: "a11y-tl" },
      h("div", { class: "a11y-t" }, h("span", {}, "MEASURED · ", FIX.length, " ACCESSIBILITY FIXES MERGED · 2026"), h("span", { class: "a11y-key" }, h("i", { class: "k" }), "fix ", h("i", { class: "k re" }), "↺ re-fix after a regression")),
      h("div", { class: "a11y-lanes", role: "list", "aria-label": "Accessibility fixes by category and merge date. Focus a dot for its before and after" }, ...lanes),
      h("div", { class: "a11y-axis", "aria-hidden": "true" }, h("div", {}), h("div", { class: "a11y-mon" }, ...MON.map(m => h("span", {}, m))), h("div", {})),
      h("div", { class: "a11y-cumrow" }, h("div", { class: "a11y-cumt" }, h("b", {}, "0 → ", String(FIX.length)), h("span", {}, "cumulative fixes, not a compliance score")), cumSvg, h("div", {}))
    );
    const cMeta = h("div", { class: "a11y-meta" }),
      cTitle = h("div", { class: "a11y-ft" }),
      cBefore = h("s", {}),
      cAfter = h("span", {});
    const cardEl = h(
      "div",
      { class: "a11y-card", role: "status", "aria-live": "polite" },
      cMeta,
      cTitle,
      h("div", { class: "a11y-ba" }, h("div", { class: "a11y-b" }, h("b", {}, "BEFORE"), cBefore), h("div", { class: "a11y-arrow", "aria-hidden": "true" }, "→"), h("div", { class: "a11y-a" }, h("b", {}, "AFTER"), cAfter))
    );
    const last = h(
      "div",
      { class: "a11y-last" },
      h("div", { class: "a11y-t" }, h("span", {}, "LATEST AUTOMATED CHECK · 3 DEC 2026")),
      h("div", { class: "a11y-big" }, "10 / 10 ", h("span", {}, "viewports passed")),
      h("div", { class: "a11y-lw" }, "0 critical · 1 warning: multiple <h1>"),
      h("div", { class: "a11y-lf" }, "fixed the same day in PR #83759"),
      h("div", { class: "a11y-lx" }, 'all tested controls named · decorative SVGs alt=""')
    );
    let cur = -1;
    function card(i) {
      cur = i;
      const [d, pr, li, fix, before, after, sc, re] = FIX[i];
      cMeta.textContent = `PR #${pr} · ${day(d)} · ${LANES[li][0]} · ${sc}${re ? " · ↺\u00a0re\u2011fix" : ""}`;
      cTitle.textContent = fix;
      cBefore.textContent = before;
      cAfter.textContent = after;
      dots.forEach(b => b.classList.toggle("sel", b.getAttribute("aria-label").startsWith(`PR ${pr},`)));
    }
    const el = h(
      "section",
      { class: "slide a11y" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Daily improver · the gh-aw docs website · WCAG"), h("h2", {}, letters("Continuous Web "), letters("Accessibility", "l-grad"))),
      loop,
      tiers,
      tl,
      cardEl,
      last,
      h("div", { class: "a11y-src" }, "MEASURED · merged PRs closing Multi-Device Docs Testing Report issues · 13 Jan–3 Dec 2026 · snapshot 4 Dec 2026 · loop illustrative · .github/workflows/daily-multi-device-docs-tester.md")
    );
    const STEPS = 8,
      PICK = { 5: 9, 6: 9, 7: 11, 8: 16 };
    let st = 0;
    const show = s => {
      st = s;
      rows.forEach((r, i) => {
        r.classList.toggle("on", s >= 1 && (s >= 6 || i < s));
        r.classList.toggle("hot", s >= 1 && s <= 6 && i === s - 1);
      });
      el.classList.toggle("ba", s >= 5);
      el.classList.toggle("tl", s >= 6);
      el.classList.toggle("re", s === 7);
      el.classList.toggle("la", s >= 8);
      for (const b of dots) b.tabIndex = s >= 6 ? 0 : -1;
      card(PICK[s] ?? 9);
    };
    return {
      group: "process",
      under: "improvers",
      notes:
        "What: The loop on the left is illustrative. Every day the Multi-Device Docs Tester builds the docs site, drives Playwright across ten phone, tablet and desktop viewports and files one severity report with accessibility findings; Copilot fixes it and a maintainer merges. Press → to walk the loop. The timeline is measured: 17 merged accessibility fixes that closed those reports, 13 Jan to 3 Dec 2026, by category; success criteria are mapped from the pull request descriptions. The skip link and the page heading regressed and were fixed again. Reports are agent checklists, not axe or Lighthouse scores, so there is no score trend; the line counts fixes. The latest report, 3 Dec 2026, passed all ten viewports with one warning, multiple h1, fixed that day.\nWhy: Accessibility drifts as a site changes; a daily check catches drift while the fix is still one small, reviewable pull request.\nWhen: Point it at any site with a preview build. Automated checks do not establish WCAG conformance, so keep manual audits with assistive technology.",
      enter(dir) {
        show(dir < 0 ? STEPS : 0);
      },
      steps: () => [st, STEPS],
      onNext() {
        if (st >= STEPS) return false;
        show(st + 1);
        sfx.pop(st);
        return true;
      },
      onPrev() {
        if (st <= 0) return false;
        show(st - 1);
        return true;
      },
      el,
    };
  },
});
