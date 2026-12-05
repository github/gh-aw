// Talk content for the cracktro runtime (runtime.js): the agentic workflows of public dotnet/* repositories.
// Data: refresh/mine.mjs + refresh/parse.py -> data/inventory.json -> refresh/fleet.mjs writes FLEET below;
// refresh/evidence-gen.mjs writes EVIDENCE from pinned sources. Never edit the two generated lines by hand.
// Keep the slide list (cracktro/slides.md: Id, Summary, Keywords, Captions) in step with every slide here.
(() => {
  const TITLE = "Agents on .NET";
  const W = 1920,
    H = 1080;

  // ---------- data ----------
  // FLEET.repos[]: { r: repo, prs, iss, mrg, aws: [id, cluster, runs, triggers, safe outputs, sampled done, ok, skipped] }
  // @fleet-begin
  const FLEET = {
    snapshot: "2026-12-05",
    since: "2026-11-04",
    repos: [
      {
        r: "maui",
        prs: 148,
        iss: 122,
        mrg: 121,
        aws: [
          ["agentic-labeler", "triage", 1258, "issue manual pr", "add-labels", 100, 28, 0],
          ["aw-actions-update", "upkeep", 5, "manual schedule", "create-pull-request", 5, 0, 0],
          ["aw-version-update", "upkeep", 5, "manual schedule", "create-issue", 5, 5, 0],
          ["ci-status-fix-net11", "ci", 0, "manual", "create-pull-request push-to-pull-request-branch add-comment update-pull-request mark-pull-request-as-ready-for-review add-labels", 0, 0, 0],
          ["ci-status-fix", "ci", 0, "manual", "create-pull-request push-to-pull-request-branch add-comment update-pull-request mark-pull-request-as-ready-for-review add-labels", 0, 0, 0],
          ["ci-status-main", "ci", 0, "manual schedule", "", 0, 0, 0],
          ["ci-status-net11", "ci", 0, "manual", "", 0, 0, 0],
          ["copilot-evaluate-tests", "review", 2500, "command manual", "add-comment", 100, 0, 100],
          ["copilot-review-expert", "review", 2500, "issue manual", "create-pull-request-review-comment submit-pull-request-review", 100, 98, 0],
          ["copilot-review-run-tests-mai", "review", 489, "manual", "", 99, 98, 0],
          ["copilot-review-run-tests", "review", 2500, "command manual", "", 100, 52, 34],
          ["daily-leak-hunter", "fix", 63, "manual schedule", "create-issue", 63, 39, 0],
          ["daily-repo-status", "upkeep", 32, "manual schedule", "create-issue", 32, 30, 0],
          ["issue-duplicate-detector", "triage", 245, "issue manual", "add-comment", 100, 1, 0],
          ["issue-trace-regression", "triage", 2500, "command", "add-comment", 100, 0, 100],
          ["issue-triage", "triage", 2500, "command manual", "add-labels remove-labels add-comment", 100, 100, 0],
          ["leak-fixer", "fix", 63, "manual schedule", "create-pull-request push-to-pull-request-branch add-comment", 63, 59, 0],
          ["maui-expert-autopilot-opus", "fix", 458, "manual", "", 100, 99, 0],
          ["maui-expert-autopilot", "fix", 2500, "command manual", "push-to-pull-request-branch create-pull-request add-comment reply-to-pull-request-review-comment resolve-pull-request-review-thread", 100, 99, 0],
          ["regression-corpus-scanner", "fix", 4, "manual schedule", "create-pull-request", 4, 4, 0],
        ],
      },
      {
        r: "sdk",
        prs: 3,
        iss: 121,
        mrg: 2,
        aws: [
          ["add-tactics-template-on-comment", "triage", 1032, "command", "update-pull-request", 100, 0, 100],
          ["build-failure-analysis-command", "ci", 1035, "command", "add-comment create-pull-request-review-comment", 100, 0, 100],
          ["build-failure-analysis", "ci", 2500, "ci manual", "", 100, 1, 95],
          ["ci-quality-monitor", "ci", 2500, "ci manual pr schedule", "create-issue", 100, 42, 53],
          ["issue-monster-assigner", "fix", 41, "manual", "assign-to-agent", 41, 38, 0],
          ["issue-monster", "fix", 43, "manual schedule", "dispatch-workflow add-comment remove-labels add-labels", 43, 43, 0],
          ["issue-triage", "triage", 127, "issue manual", "add-labels remove-labels assign-to-user add-comment", 100, 89, 0],
          ["parallel-safety-audit-command", "review", 1032, "command", "", 100, 0, 100],
          ["resource-lock-refactoring", "fix", 31, "manual schedule", "create-pull-request", 31, 20, 0],
          ["stale-reference-interpret", "triage", 0, "", "", 0, 0, 0],
        ],
      },
      {
        r: "aspnetcore",
        prs: 100,
        iss: 213,
        mrg: 37,
        aws: [
          ["browsertesting-deps-update", "upkeep", 1, "manual schedule", "create-pull-request add-comment", 1, 1, 0],
          ["community-pr-issue-check", "review", 795, "label pr", "add-comment", 100, 9, 81],
          ["cswin32-update", "upkeep", 1, "manual schedule", "create-pull-request add-comment", 1, 1, 0],
          ["issue-triage-agent", "triage", 238, "issue manual", "set-issue-type add-labels remove-labels add-comment", 100, 90, 0],
          ["pr-attention-pulse", "triage", 33, "manual schedule", "update-issue", 33, 30, 0],
          ["pr-docs-check", "review", 376, "manual", "", 100, 54, 17],
          ["pull-request-review", "review", 2500, "command", "add-comment create-pull-request-review-comment submit-pull-request-review", 100, 15, 85],
          ["test-quarantine", "ci", 15, "manual schedule", "create-pull-request add-comment add-labels", 15, 12, 0],
        ],
      },
      {
        r: "roslyn",
        prs: 0,
        iss: 3,
        mrg: 0,
        aws: [
          ["ai-artifact-audit", "review", 4, "manual schedule", "create-issue", 4, 2, 0],
          ["ai-issue-repro", "triage", 172, "issue label", "add-comment", 100, 0, 97],
          ["build-failure-analysis-command", "ci", 1126, "issue", "", 100, 0, 99],
          ["build-failure-analysis", "ci", 2500, "ci manual", "", 100, 6, 94],
        ],
      },
      {
        r: "fsharp",
        prs: 9,
        iss: 8,
        mrg: 4,
        aws: [
          ["agentic-state-machine", "triage", 5, "manual schedule", "create-pull-request", 5, 0, 0],
          ["aw-auto-update", "upkeep", 0, "manual", "create-agent-session", 0, 0, 0],
          ["build-failure-analysis-command", "ci", 525, "command", "add-comment push-to-pull-request-branch create-pull-request-review-comment", 100, 0, 100],
          ["build-failure-analysis", "ci", 2500, "ci manual", "add-comment push-to-pull-request-branch create-pull-request-review-comment", 100, 0, 100],
          ["labelops-flake-fix", "fix", 0, "manual", "create-pull-request add-comment create-issue", 0, 0, 0],
          ["labelops-pr-maintenance", "triage", 249, "manual schedule", "add-comment push-to-pull-request-branch add-labels dispatch-workflow", 100, 12, 0],
          ["labelops-pr-security-scan", "review", 0, "pr schedule", "add-labels add-comment", 0, 0, 0],
          ["msbuild-quality-review", "review", 5, "manual schedule", "create-issue create-pull-request", 5, 0, 0],
          ["regression-pr-shepherd", "triage", 187, "manual schedule", "add-comment push-to-pull-request-branch remove-labels", 100, 9, 0],
          ["regression-triage", "triage", 95, "issue label", "add-labels", 95, 40, 55],
          ["repo-assist-scheduled", "fix", 63, "manual schedule", "add-comment create-pull-request push-to-pull-request-branch create-issue update-issue add-labels remove-labels", 63, 3, 0],
        ],
      },
      {
        r: "arcade",
        prs: 0,
        iss: 5,
        mrg: 0,
        aws: [
          ["build-failure-analysis-command", "ci", 103, "command", "add-comment create-pull-request-review-comment", 100, 0, 95],
          ["build-failure-analysis", "ci", 2500, "ci manual", "add-comment create-pull-request-review-comment", 100, 5, 92],
          ["update-default-versions", "upkeep", 5, "schedule", "create-pull-request", 5, 0, 0],
        ],
      },
      {
        r: "macios",
        prs: 0,
        iss: 0,
        mrg: 0,
        aws: [
          ["ci-postmortem", "ci", 0, "manual", "create-issue add-comment update-issue", 0, 0, 0],
          ["code-radiator", "ci", 0, "manual schedule", "create-pull-request add-comment add-labels merge-pull-request push-to-pull-request-branch update-pull-request close-pull-request create-issue", 0, 0, 0],
          ["macios-reviewer", "review", 2500, "command", "create-pull-request-review-comment submit-pull-request-review", 100, 0, 100],
        ],
      },
      {
        r: "runtime",
        prs: 1,
        iss: 30,
        mrg: 1,
        aws: [
          ["breaking-change-doc", "upkeep", 2000, "manual pr", "add-comment", 100, 0, 88],
          ["ci-failure-fix", "ci", 23, "manual schedule", "create-pull-request add-comment", 23, 13, 0],
          ["ci-failure-scan-feedback", "ci", 3, "manual schedule", "create-issue update-issue", 3, 0, 0],
          ["ci-failure-scan", "ci", 63, "manual schedule", "create-issue", 63, 38, 0],
          ["closed-issue-reference-check", "triage", 5, "manual schedule", "add-comment", 5, 0, 0],
          ["holistic-review", "review", 0, "manual", "create-pull-request-review-comment submit-pull-request-review", 0, 0, 0],
        ],
      },
      {
        r: "android",
        prs: 161,
        iss: 15,
        mrg: 134,
        aws: [
          ["android-reviewer", "review", 1384, "command", "create-pull-request-review-comment submit-pull-request-review", 100, 13, 86],
          ["nightly-fix-finder", "fix", 33, "manual pr schedule", "create-pull-request", 33, 32, 0],
          ["skill-runner", "fix", 8, "manual pr schedule", "create-pull-request create-issue", 8, 5, 0],
        ],
      },
      {
        r: "msbuild",
        prs: 28,
        iss: 54,
        mrg: 23,
        aws: [
          ["close-stale-prs", "upkeep", 4, "manual schedule", "close-pull-request add-comment", 4, 0, 0],
          ["dreaming", "fix", 4, "manual schedule", "create-pull-request", 4, 1, 0],
          ["flaky-test-detector", "ci", 31, "manual schedule", "create-issue add-comment create-pull-request", 31, 17, 0],
          ["flaky-test-fixer", "fix", 31, "manual schedule", "add-comment create-pull-request", 31, 12, 0],
          ["review-on-open", "review", 180, "pr", "", 100, 30, 20],
          ["review", "review", 375, "command", "", 100, 0, 96],
        ],
      },
      { r: "SqlClient", prs: 0, iss: 18, mrg: 0, aws: [["issue-triage", "triage", 535, "issue", "add-comment", 100, 3, 97]] },
      {
        r: "maui-labs",
        prs: 47,
        iss: 36,
        mrg: 24,
        aws: [
          ["ai-docs-audit", "upkeep", 4, "manual schedule", "create-pull-request create-issue", 4, 0, 0],
          ["pr-docs-check", "review", 51, "manual pr", "create-issue", 51, 0, 18],
          ["review-on-open", "review", 79, "pr", "", 79, 59, 17],
          ["review", "review", 76, "command manual", "", 76, 0, 75],
        ],
      },
      { r: "wpf", prs: 0, iss: 0, mrg: 0, aws: [["issue-triage", "triage", 182, "issue manual", "", 100, 0, 100]] },
      {
        r: "skills",
        prs: 0,
        iss: 11,
        mrg: 0,
        aws: [
          ["devops-health-check", "upkeep", 34, "manual schedule", "", 34, 27, 0],
          ["devops-health-groom", "upkeep", 31, "manual schedule", "", 31, 21, 0],
          ["devops-health-investigate", "triage", 0, "manual", "", 0, 0, 0],
          ["issue-investigate", "triage", 2, "issue label", "add-comment create-pull-request add-labels", 2, 0, 2],
          ["issue-triage", "triage", 9, "issue manual", "add-labels update-issue add-comment", 9, 5, 0],
          ["markdown-linter", "upkeep", 23, "manual schedule", "create-issue", 23, 18, 0],
          ["pr-malicious-scan", "review", 0, "manual", "create-code-scanning-alert add-comment add-labels", 0, 0, 0],
          ["weekly-eval-insights", "upkeep", 8, "manual schedule", "", 8, 4, 0],
        ],
      },
      { r: "xharness", prs: 0, iss: 25, mrg: 0, aws: [["runtime-failure-observer", "ci", 63, "manual schedule", "create-pull-request add-comment", 63, 5, 0]] },
      { r: "Open-XML-SDK", prs: 0, iss: 0, mrg: 0, aws: [["dependabot-pr-bundler", "upkeep", 31, "manual schedule", "create-pull-request create-issue", 31, 0, 0]] },
      { r: "docs-maui", prs: 0, iss: 0, mrg: 0, aws: [["docs-from-code", "upkeep", 12, "issue manual", "create-pull-request add-comment", 12, 0, 12]] },
      { r: "maintenance-packages", prs: 0, iss: 0, mrg: 0, aws: [["version-maintenance", "upkeep", 7, "manual schedule", "create-pull-request", 7, 0, 0]] },
      {
        r: "core",
        prs: 2,
        iss: 11,
        mrg: 0,
        aws: [
          ["api-diff-worker", "fix", 0, "manual", "create-pull-request push-to-pull-request-branch update-pull-request mark-pull-request-as-ready-for-review", 0, 0, 0],
          ["release-notes", "upkeep", 0, "manual schedule", "create-pull-request push-to-pull-request-branch add-comment", 0, 0, 0],
        ],
      },
      { r: "extensions", prs: 0, iss: 0, mrg: 0, aws: [["meai-otel-genai-worker", "fix", 0, "manual", "create-pull-request push-to-pull-request-branch update-pull-request add-comment mark-pull-request-as-ready-for-review", 0, 0, 0]] },
      { r: "source-build", prs: 0, iss: 0, mrg: 0, aws: [["triage", "triage", 0, "manual schedule", "add-comment", 0, 0, 0]] },
    ],
  };
  // @fleet-end
  // @evidence-begin
  const EVIDENCE = {
    triage: {
      kind: "yaml",
      title: "Labels come from an allowlist",
      file: "dotnet/maui · .github/workflows/issue-triage.md",
      lines: [
        "  add-labels:",
        "    max: 10",
        "    target: ${{ github.event.issue.number || inputs.issue_number }}",
        "    pull-requests: false",
        "    allowed: &triage-labels",
        '      - "area-*"',
        '      - "platform/*"',
        '      - "version/*"',
        '      - "layout-*"',
        '      - "collectionview-*"',
        '      - "feature-blazor-*"',
        '      - "testing-*"',
        '      - "regressed-in-*"',
        '      - "p/*"',
        '      - "backport/*"',
        '      - "fixed-in-*"',
      ],
      first: 230,
      mark: [230, 231, 234],
      note: "The triage agent can add at most ten labels, and only ones matching these patterns.",
      href: "https://github.com/dotnet/maui/blob/f16eb7980531458370d47585f94719ad74e45708/.github/workflows/issue-triage.md?plain=1#L230-L245",
    },
    review: {
      kind: "yaml",
      title: "One comment, PR write only in the output job",
      file: "dotnet/aspnetcore · .github/workflows/pull-request-review.md",
      lines: [
        "safe-outputs:",
        "  # Use the built-in token, not an ambient PAT. Configurable reporting stays disabled.",
        "  # gh-aw grants PR write to output/conclusion jobs, never the agent, and no issue write.",
        "  # Its detector tracking helper can still attempt issue writes on warning/failure.",
        "  github-token: ${{ secrets.GITHUB_TOKEN }}",
        "  needs: [freeze_pr_head, verify_live_head]",
        "  staged: false",
        "  activation-comments: false",
        "  footer: false",
        "  report-incomplete:",
        "    create-issue: false",
        "  report-failed-jobs: false",
        "  report-failure-as-issue: false",
        "  noop:",
        "    report-as-issue: false",
        "  missing-tool:",
        "    create-issue: false",
        "  missing-data:",
        "    create-issue: false",
        "  add-comment:",
        "    max: 1",
        "    target: triggering",
      ],
      first: 124,
      mark: [126, 129, 143, 144],
      note: "The reviewer never holds write access; the output job posts at most one comment on the triggering PR.",
      href: "https://github.com/dotnet/aspnetcore/blob/2f4d08a81d3dee954507f39b067fe7f89234f661/.github/workflows/pull-request-review.md?plain=1#L124-L145",
    },
    ci: {
      kind: "yaml",
      title: "Wake on a finished check, run only with a binlog",
      file: "dotnet/fsharp · .github/workflows/build-failure-analysis.md",
      lines: [
        "on:",
        "  check_run:",
        "    types: [completed]",
        "  roles: all",
        "  workflow_dispatch:",
        "    inputs:",
        "      ado-build-id:",
        '        description: "Azure DevOps build id to analyze (dnceng-public/public)."',
        "        required: true",
        "        type: string",
        "      pr-number:",
        '        description: "PR number to receive the analysis."',
        "        required: true",
        "        type: string",
        "  needs: [fetch-binlog]",
        "",
        "if: needs.fetch-binlog.outputs.binlog-found == 'true'",
      ],
      first: 9,
      mark: [10, 11, 23, 25],
      note: "A completed check run wakes the workflow; the agent only starts when a pre-step found a build log to read.",
      href: "https://github.com/dotnet/fsharp/blob/7f7651df68cf859ee6befaf0a5509285ee01eb6a/.github/workflows/build-failure-analysis.md?plain=1#L9-L25",
    },
    fix: {
      kind: "yaml",
      title: "Only proven leaks become issues",
      file: "dotnet/maui · .github/workflows/daily-leak-hunter.md",
      lines: [
        "safe-outputs:",
        "  create-issue:",
        "    # No auto title-prefix: the agent writes the FULL title, starting with the mode tag —",
        '    # The agent writes the FULL title, starting with the tag "[leak-scan] ". Up to `max`',
        "    # issues per run — one per DISTINCT empirically-confirmed leak (sweep all focus areas).",
        '    # ONLY proven leaks — never a coverage-gap / "missing test" proposal.',
        '    labels: [agentic-workflows, "perf/memory-leak 💦"]',
        '    allowed-labels: [agentic-workflows, "perf/memory-leak 💦"]',
        "    max: 8",
        "  noop:",
        "    report-as-issue: false",
      ],
      first: 82,
      mark: [85, 87, 90],
      note: "Each run files up to eight [leak-scan] issues, one per empirically confirmed leak, for the companion fixer.",
      href: "https://github.com/dotnet/maui/blob/cfdbf9195f0480689482dbc511ba83fd151718f7/.github/workflows/daily-leak-hunter.md?plain=1#L82-L92",
    },
    upkeep: {
      kind: "yaml",
      title: "Steady state is noop",
      file: "dotnet/maui · .github/workflows/aw-version-update.md",
      lines: [
        "  noop:",
        "    report-as-issue: false",
        "  create-issue:",
        '    title-prefix: "[Auto Update] "',
        "    labels: [dependencies, agentic-workflows]",
        "    max: 1",
        "---",
        "",
        "# Agentic Workflow Version Auto-Update — Detection",
        "",
        "You detect whether the gh-aw infrastructure has a pending framework upgrade and, if so, file **one** tracking issue asking a maintainer to perform the upgrade locally. **You never commit, push, comment, open PRs, or create agent sessions.** Your only allowed safe outputs are `noop` (the normal/expected steady state) and `create-issue`.",
      ],
      first: 100,
      mark: [100, 103, 105, 110],
      note: "Most weeks the detector does nothing; an available gh-aw upgrade files exactly one tracking issue for a maintainer.",
      href: "https://github.com/dotnet/maui/blob/bc0c25b046d8a868bf36a309dced228de912498b/.github/workflows/aw-version-update.md?plain=1#L100-L110",
    },
  };
  // @evidence-end
  const AWS = FLEET.repos.flatMap(r => r.aws.map(a => ({ repo: r.r, id: a[0], cl: a[1], runs: a[2], trig: a[3] ? a[3].split(" ") : [], safe: a[4] ? a[4].split(" ") : [], done: a[5], ok: a[6], skip: a[7] })));
  const CAP = 2500; // the runs API reports at most this many per workflow in the window
  const sum = (xs, f) => xs.reduce((s, x) => s + f(x), 0);
  const fmt = n => n.toLocaleString("en-US");
  const runsLabel = n => (n >= CAP ? "≥" + fmt(CAP) : fmt(n));
  const CLUSTERS = [
    ["triage", "Triage", "#6da7ff"],
    ["review", "Review", "#e666cc"],
    ["ci", "CI failures", "#f7b548"],
    ["fix", "Fixers", "#53ceda"],
    ["upkeep", "Upkeep", "#f87482"],
  ];
  const count = (pred, xs = AWS) => xs.filter(pred).length;
  const STATS = {
    aws: AWS.length,
    repos: FLEET.repos.length,
    active: count(a => a.runs > 0),
    dormant: count(a => a.runs === 0),
    runs: sum(AWS, a => a.runs),
    capped: count(a => a.runs >= CAP),
    done: sum(AWS, a => a.done),
    ok: sum(AWS, a => a.ok),
    skip: sum(AWS, a => a.skip),
    prs: sum(FLEET.repos, r => r.prs),
    iss: sum(FLEET.repos, r => r.iss),
    mrg: sum(FLEET.repos, r => r.mrg),
  };
  const TRIGGERS = [
    ["manual", "workflow_dispatch"],
    ["schedule", "schedule"],
    ["command", "slash command"],
    ["issue", "issues / comments"],
    ["pr", "pull_request"],
    ["ci", "check / workflow_run"],
    ["label", "label command"],
  ].map(([k, l]) => [l, count(a => a.trig.includes(k))]);
  const SAFE = Object.entries(AWS.reduce((m, a) => (a.safe.forEach(s => (m[s] = (m[s] || 0) + 1)), m), {})).sort((a, b) => b[1] - a[1]);

  // ---------- styles ----------
  // Prefix: dn-. Families come from TYPE as var(--sans), var(--display) and var(--mono).
  const css = `
    .dn { --ac: #9780e5; color: #e6edf3; font: 400 32px/1.4 var(--sans); box-sizing: border-box;
      padding: 96px 130px 150px; display: grid; grid-template-rows: auto 1fr; gap: 40px; }
    .dn *, .dn *::before, .dn *::after { box-sizing: border-box; }
    .dn.triage { --ac: #6da7ff; } .dn.review { --ac: #e666cc; } .dn.ci { --ac: #f7b548; } .dn.fix { --ac: #53ceda; } .dn.upkeep { --ac: #f87482; }
    .dn.outcomes { --ac: #6da7ff; }
    .dn-h { display: grid; gap: 16px; align-content: start; }
    .dn-h .kicker { color: #9198a1; }
    .dn h2 { margin: 0; font: 700 80px/1.04 var(--display); font-variation-settings: "wght" 700, "wdth" var(--wdth); color: #f0f6fc; }
    .dn h2 em { font-style: normal; color: var(--ac); }
    .dn-lede { margin: 0; max-width: 1500px; font-size: 32px; color: #c9d1d9; }
    .dn-note { margin: 0; font: 400 22px/1.4 var(--mono); color: #8b949e; }
    .dn [data-at] { transition: opacity .45s ease, transform .45s cubic-bezier(.2,.9,.2,1); }
    .dn [data-at]:not(.on) { opacity: .14; transform: translateY(10px); }
    @media (prefers-reduced-motion: reduce) { .dn [data-at] { transition: none; } .dn [data-at]:not(.on) { transform: none; } }

    /* title */
    .dn-title { display: grid; grid-template-rows: none; place-content: center; justify-items: center; text-align: center; gap: 30px; padding: 60px 120px 140px; overflow: hidden; }
    .dn-title h1 { position: relative; margin: 0; font: 800 150px/1.04 var(--display); color: #f0f6fc; --lg: #9780e5; }
    .dn-title .kicker { position: relative; color: #b9aaee; }
    .dn-title p { position: relative; margin: 0; max-width: 1400px; font-size: 38px; color: #c9d1d9; }
    .dn-title .dn-note { position: relative; }
    .dn-orbit { position: absolute; inset: 0; pointer-events: none; opacity: .5; }
    .dn-orbit i { position: absolute; left: 50%; top: 46%; width: var(--s); height: var(--s); margin: calc(var(--s) / -2); border-radius: 50%;
      border: 2px dashed #512bd455; animation: dn-spin calc(40s + var(--n) * 14s) linear infinite; animation-direction: var(--d); }
    .dn-orbit i::after { content: ""; position: absolute; left: 50%; top: -8px; width: 14px; height: 14px; border-radius: 50%; background: #9780e5; box-shadow: 0 0 18px #9780e5; }
    @keyframes dn-spin { to { transform: rotate(360deg); } }
    @media (prefers-reduced-motion: reduce) { .dn-orbit i { animation: none; } }

    /* KPI strip and bars */
    .dn-kpis { display: grid; grid-template-columns: repeat(5, 1fr); gap: 22px; }
    .dn-kpi { padding: 26px 28px; border-radius: 20px; background: #151b23e0; border: 1px solid #30363d; display: grid; gap: 8px; }
    .dn-kpi b { font: 800 76px/1 var(--display); color: #f0f6fc; font-variant-numeric: tabular-nums; }
    .dn-kpi span { font: 500 20px/1.3 var(--mono); letter-spacing: .08em; text-transform: uppercase; color: var(--ac); }
    .dn-kpi small { font-size: 22px; color: #9198a1; }
    .dn-bars { display: grid; gap: 12px; }
    .dn-bar { display: grid; grid-template-columns: 420px 1fr 90px; gap: 20px; align-items: center; font: 400 24px/1.2 var(--mono); color: #c9d1d9; }
    .dn-bar i { display: block; height: 26px; border-radius: 6px; background: var(--ac); width: calc(var(--v) * 100%); transform-origin: left; }
    .dn-bar.dim i { background: #3d444d; }
    .dn-bar b { color: #f0f6fc; font-weight: 600; text-align: right; }
    .active .dn-bar i { animation: dn-grow .9s cubic-bezier(.2,.9,.2,1) both; animation-delay: calc(var(--k) * 60ms + .2s); }
    @keyframes dn-grow { from { transform: scaleX(0); } }
    .dn-cols { display: grid; grid-template-columns: 1fr 1fr; gap: 56px; align-items: start; }
    .dn-card { background: #151b23e0; border: 1px solid #30363d; border-radius: 22px; padding: 26px 32px; display: grid; gap: 16px; align-content: start; }
    .dn-card h3 { margin: 0; font: 700 30px/1.2 var(--display); color: #f0f6fc; }
    .dn-lbl { font: 500 20px/1 var(--mono); letter-spacing: .1em; text-transform: uppercase; color: var(--ac); }

    /* inventory grid */
    .dn-inv { display: grid; gap: 14px; align-content: start; }
    .dn-irow { display: grid; grid-template-columns: 200px 1fr 140px; gap: 20px; align-items: center; }
    .dn-irow > span { font: 500 24px/1 var(--mono); color: var(--c); }
    .dn-irow > em { font: 400 22px/1 var(--mono); color: #8b949e; font-style: normal; text-align: right; }
    .dn-tiles { display: flex; flex-wrap: wrap; gap: 6px; }
    .dn-tile { width: 52px; height: 64px; border-radius: 10px; background: color-mix(in srgb, var(--c) calc(var(--o) * 100%), #161b22);
      border: 2px solid transparent; display: grid; place-items: center; font: 600 15px/1 var(--mono); color: #0d1117; transition: opacity .4s, border-color .4s, background .4s; }
    .dn-tile.zero { background: transparent; border: 2px dashed #3d444d; color: #6e7681; }
    [data-step="1"] .dn-tile:not(.zero) { opacity: .18; }
    [data-step="1"] .dn-tile.zero { border-color: #ffa657; color: #ffa657; }
    [data-step="2"] .dn-tile:not(.cap) { opacity: .18; }
    [data-step="2"] .dn-tile.cap { border-color: #f0f6fc; }
    .dn-legend { display: flex; gap: 34px; font: 400 22px/1 var(--mono); color: #8b949e; }
    .dn-legend span { display: inline-flex; gap: 10px; align-items: center; }
    .dn-legend i { width: 22px; height: 22px; border-radius: 5px; background: #79c0ff; }
    .dn-legend i.z { background: transparent; border: 2px dashed #ffa657; }

    /* activation funnel */
    .dn-stack { display: flex; height: 120px; border-radius: 16px; overflow: hidden; border: 1px solid #30363d; }
    .dn-stack > div { width: calc(var(--v) * 100%); display: grid; place-items: center; font: 700 36px/1 var(--display); color: #0d1117; transition: opacity .45s; }
    .dn-stack .ok { background: #4493f8; } .dn-stack .sk { background: repeating-linear-gradient(135deg, #3d444d 0 16px, #30363d 16px 32px); color: #f0f6fc; } .dn-stack .ot { background: #db6d28; }
    .dn-gate[data-step="0"] .dn-stack > div:not(.ok) { opacity: .15; }
    .dn-gate[data-step="1"] .dn-stack .ot { opacity: .15; }
    .dn-keys { display: grid; grid-template-columns: repeat(3, 1fr); gap: 24px; }

    /* cluster hero: flow + roster */
    .dn-hero { display: grid; grid-template-columns: 1.08fr 1fr; gap: 48px; min-height: 0; }
    .dn-flow { display: grid; gap: 14px; align-content: start; counter-reset: dn; }
    .dn-node { position: relative; display: grid; grid-template-columns: 58px 1fr; gap: 20px; align-items: center; padding: 16px 22px; border-radius: 16px;
      background: #151b23e0; border: 1px solid #30363d; }
    .dn-node::before { counter-increment: dn; content: counter(dn); display: grid; place-items: center; width: 52px; height: 52px; border-radius: 50%;
      border: 2px solid var(--ac); color: var(--ac); font: 700 26px/1 var(--mono); }
    .dn-node b { display: block; font: 700 28px/1.2 var(--display); color: #f0f6fc; }
    .dn-node small { display: block; font: 400 22px/1.35 var(--mono); color: #9198a1; margin-top: 4px; }
    .dn-node.human::before { content: "✋"; border-style: dashed; font-size: 24px; }
    .dn-node.on { border-color: color-mix(in srgb, var(--ac) 55%, #30363d); }
    .dn-roster { display: grid; gap: 10px; align-content: start; }
    .dn-rrow { display: grid; grid-template-columns: 1fr 210px 130px; gap: 14px; align-items: center; font: 400 22px/1.2 var(--mono); color: #c9d1d9; }
    .dn-rrow span:first-child { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
    .dn-rrow span:first-child i { font-style: normal; color: #8b949e; }
    .dn-rrow .dn-rb { height: 18px; border-radius: 5px; background: var(--ac); width: calc(var(--v) * 100%); }
    .dn-rrow .dn-rb.zero { background: none; border: 1px dashed #6e7681; width: 100%; }
    .dn-rrow b { text-align: right; color: #f0f6fc; font-weight: 600; }

    /* outcomes: per repo footers */
    .dn-res { display: grid; gap: 10px; }
    .dn-rr { display: grid; grid-template-columns: 220px 1fr; gap: 20px; align-items: center; font: 400 22px/1 var(--mono); color: #c9d1d9; }
    .dn-rr > div { display: grid; gap: 4px; }
    .dn-rr i { display: block; height: 14px; border-radius: 4px; width: calc(var(--v) * 100%); }
    .dn-rr i.p { background: #4493f8; } .dn-rr i.m { background: #79c0ff; height: 8px; } .dn-rr i.s { background: #db6d28; }
    .dn-rr[data-at]:not(.on) { opacity: .14; }
    .dn-res[data-step="1"] .dn-rr i.p, .dn-res[data-step="1"] .dn-rr i.s { opacity: .2; }

    /* finale */
    .dn-dorm { display: flex; flex-wrap: wrap; gap: 10px; }
    .dn-dorm span { padding: 6px 14px; border-radius: 999px; border: 1px dashed #ffa657; font: 400 20px/1.3 var(--mono); color: #c9d1d9; }
    .dn-dorm span i { font-style: normal; color: #8b949e; }
    .dn-link { font: 500 28px/1.3 var(--mono); color: #b9aaee; }
  `;

  // ---------- slides ----------
  const slides = ({ h, letters, resetIndex }) => {
    const out = [];
    const head = (kicker, title, lede) => h("header", { class: "dn-h" }, h("div", { class: "kicker" }, kicker), h("h2", {}, ...[].concat(title)), lede ? h("p", { class: "dn-lede" }, ...[].concat(lede)) : null);
    const em = t => h("em", {}, t);
    const at = (n, el) => (el.setAttribute("data-at", String(n)), el);
    // In-slide steps: → walks 0..n before the slide changes; ⌘/Alt+→ skips them.
    const steps = (el, n) => {
      let i = 0;
      const paint = () => {
        el.dataset.step = String(i);
        el.querySelectorAll("[data-at]").forEach(x => x.classList.toggle("on", Number(x.getAttribute("data-at")) <= i));
      };
      paint();
      return {
        enter(dir) {
          i = dir < 0 ? n : 0;
          paint();
        },
        onNext() {
          if (i >= n) return false;
          i++;
          paint();
          return true;
        },
        onPrev() {
          if (i <= 0) return false;
          i--;
          paint();
          return true;
        },
      };
    };
    const bar = (label, v, max, k, cls = "") => h("div", { class: "dn-bar " + cls, "--v": v / max, "--k": k }, h("span", {}, label), h("i", {}), h("b", {}, fmt(v)));
    const snap = `public dotnet/* · ${FLEET.since} → ${FLEET.snapshot}`;

    // Title: the thesis
    {
      resetIndex();
      out.push({
        id: "title",
        group: "intro",
        notes: `What: A tour of the agentic workflows that public dotnet repositories run today, measured from their own workflow files and run history (${snap}).\nWhy: The fleet shows which jobs teams hand to agents first, and how they keep agents on a short leash.\nWhen: Open with the thesis, then press → for the numbers.`,
        el: h(
          "section",
          { class: "slide dn dn-title" },
          h(
            "div",
            { class: "dn-orbit", "aria-hidden": "true" },
            [0, 1, 2].map(n => h("i", { "--n": n, "--s": 520 + n * 300 + "px", "--d": n % 2 ? "reverse" : "normal" }))
          ),
          h("div", { class: "kicker" }, "GITHUB AGENTIC WORKFLOWS · DOTNET"),
          h("h1", {}, letters(TITLE, "l-grad")),
          h("p", {}, "Agents keep .NET's busiest repos triaged, reviewed and green, while maintainers keep the decisions."),
          h("div", { class: "dn-note" }, snap)
        ),
      });
    }

    // Fleet: the measured strip
    {
      const max = TRIGGERS[0][1];
      const el = h(
        "section",
        { class: "slide dn" },
        head("The fleet · measured", ["A fleet, not a ", em("pilot")], `${STATS.aws} agentic workflows across ${STATS.repos} public dotnet repositories, all on the Copilot engine.`),
        h(
          "div",
          { class: "dn-cols", style: { gridTemplateColumns: "1fr", gap: "40px" } },
          h(
            "div",
            { class: "dn-kpis" },
            [
              [STATS.aws, "workflows", "compiled .lock.yml"],
              [STATS.repos, "repositories", "public, active"],
              [STATS.active, "ran this month", `${STATS.dormant} dormant`],
              ["≥" + Math.floor(STATS.runs / 1000) + "k", "runs", `${STATS.capped} hit the ${fmt(CAP)} cap`],
              [Math.round((100 * STATS.skip) / STATS.done) + "%", "skipped", "by the activation gate"],
            ].map(([v, l, s], k) => at(k > 2 ? 1 : 0, h("div", { class: "dn-kpi" }, h("span", {}, l), h("b", {}, String(v)), h("small", {}, s))))
          ),
          at(
            2,
            h(
              "div",
              { class: "dn-bars" },
              h("div", { class: "dn-lbl" }, "How they wake up (a workflow can have several triggers)"),
              TRIGGERS.map(([l, v], k) => bar(l, v, max, k, k ? "dim" : ""))
            )
          )
        )
      );
      out.push({
        id: "fleet",
        group: "intro",
        notes: `What: ${STATS.aws} workflows in ${STATS.repos} repositories; ${STATS.active} ran in the 30-day window. Runs are a floor: the API caps each workflow at ${fmt(CAP)}, and ${STATS.capped} hit it.\nWhy: Almost every workflow keeps a manual trigger, so maintainers can always rerun or dry-run it by hand.\nWhen: Step to reveal runs, then the trigger mix.`,
        el,
        ...steps(el, 2),
      });
    }

    // Inventory: every workflow as a tile, rows by cluster
    {
      const max = Math.log10(CAP + 1);
      const rows = CLUSTERS.map(([k, label, c]) => {
        const xs = AWS.filter(a => a.cl === k).sort((a, b) => b.runs - a.runs);
        return h(
          "div",
          { class: "dn-irow", "--c": c },
          h("span", {}, label),
          h(
            "div",
            { class: "dn-tiles" },
            xs.map(a =>
              h("div", { class: "dn-tile" + (a.runs ? "" : " zero") + (a.runs >= CAP ? " cap" : ""), "--o": 0.25 + (0.75 * Math.log10(a.runs + 1)) / max, title: `${a.repo}/${a.id}: ${runsLabel(a.runs)} runs` }, a.repo.slice(0, 2))
            )
          ),
          h("em", {}, `${xs.length} · ${new Set(xs.map(a => a.repo)).size} repos`)
        );
      });
      const el = h(
        "section",
        { class: "slide dn" },
        head("Inventory", ["Five jobs, ", em("96 workflows")], "Each tile is one workflow, labelled with its repo; brighter tiles ran more often this month."),
        h(
          "div",
          { class: "dn-inv" },
          rows,
          h(
            "div",
            { class: "dn-legend" },
            h("span", {}, h("i", {}), "ran (brightness = runs, log scale)"),
            h("span", {}, h("i", { class: "z" }), `dormant: no runs in the window (${STATS.dormant})`),
            h("span", {}, `white ring: ≥${fmt(CAP)} runs (${STATS.capped})`)
          )
        )
      );
      out.push({
        id: "inventory",
        group: "intro",
        notes: `What: All ${STATS.aws} workflows, grouped into five jobs by name and purpose: triage, review, CI failures, fixers and upkeep. Clustering is our reading of names and descriptions, not a label the repos use.\nWhy: The jobs are evenly spread; no single use case dominates the fleet.\nWhen: Step once to isolate the ${STATS.dormant} dormant workflows, again for the ${STATS.capped} busiest.`,
        el: el,
        ...steps(el.querySelector(".dn-inv"), 2),
      });
    }

    // Activation gate: half of sampled runs stop before the agent starts
    {
      const other = STATS.done - STATS.ok - STATS.skip;
      const pct = v => Math.round((100 * v) / STATS.done) + "%";
      const gate = h(
        "div",
        { class: "dn-gate", style: { display: "grid", gap: "36px" } },
        h(
          "div",
          { class: "dn-stack" },
          h("div", { class: "ok", "--v": STATS.ok / STATS.done }, pct(STATS.ok)),
          h("div", { class: "sk", "--v": STATS.skip / STATS.done }, pct(STATS.skip)),
          h("div", { class: "ot", "--v": other / STATS.done }, pct(other))
        ),
        h(
          "div",
          { class: "dn-keys" },
          h("div", { class: "dn-card" }, h("div", { class: "dn-lbl", style: { color: "#4493f8" } }, "■ succeeded"), h("h3", {}, fmt(STATS.ok) + " runs"), h("p", { class: "dn-note" }, "The agent ran and the output job finished.")),
          at(
            1,
            h(
              "div",
              { class: "dn-card" },
              h("div", { class: "dn-lbl", style: { color: "#c9d1d9" } }, "▨ skipped"),
              h("h3", {}, fmt(STATS.skip) + " runs"),
              h("p", { class: "dn-note" }, "Woken by a comment, label or check, then stopped by role, command or condition checks. No agent, no tokens.")
            )
          ),
          at(
            2,
            h(
              "div",
              { class: "dn-card" },
              h("div", { class: "dn-lbl", style: { color: "#ffa657" } }, "▲ failed or cancelled"),
              h("h3", {}, fmt(other) + " runs"),
              h("p", { class: "dn-note" }, "Any other conclusion: failure, cancellation or timeout.")
            )
          )
        ),
        h("p", { class: "dn-note" }, `Sample: up to 100 most recent completed runs per workflow (${fmt(STATS.done)} runs), ${snap}.`)
      );
      const el = h(
        "section",
        { class: "slide dn outcomes" },
        head("The activation gate", ["Half the runs ", em("never wake the agent")], "Event triggers fire on every comment and check; a cheap gate decides whether the agent is needed."),
        gate
      );
      out.push({
        id: "activation-gate",
        group: "intro",
        notes: `What: Of ${fmt(STATS.done)} sampled completed runs, ${pct(STATS.skip)} were skipped before the agent job, ${pct(STATS.ok)} succeeded and ${pct(other)} failed or were cancelled.\nWhy: Slash commands and check_run triggers wake a workflow constantly; the pre-activation job filters them without spending inference.\nWhen: Read a high skip rate as a working gate, not waste.`,
        el,
        ...steps(gate, 2),
      });
    }

    // Cluster heroes: a stepped flow from one pinned workflow, plus the cluster roster measured from the fleet
    const hero = (id, cl, kicker, title, lede, flow, notes) => {
      const xs = AWS.filter(a => a.cl === cl).sort((a, b) => b.runs - a.runs);
      const top = xs.slice(0, 11);
      const max = Math.log10(CAP + 1);
      const roster = h(
        "div",
        { class: "dn-roster" },
        h("div", { class: "dn-lbl" }, `${xs.length} workflows in ${new Set(xs.map(a => a.repo)).size} repos · runs this month`),
        top.map(a => h("div", { class: "dn-rrow" }, h("span", {}, h("i", {}, a.repo + "/"), a.id), h("div", { class: "dn-rb" + (a.runs ? "" : " zero"), "--v": Math.log10(a.runs + 1) / max }), h("b", {}, runsLabel(a.runs)))),
        xs.length > top.length ? h("div", { class: "dn-note" }, `+${xs.length - top.length} more`) : null
      );
      const fl = h(
        "div",
        { class: "dn-flow" },
        flow.map(([b, s, human], k) => at(k, h("div", { class: "dn-node" + (human ? " human" : "") }, h("div", {}, h("b", {}, b), h("small", {}, s)))))
      );
      const el = h("section", { class: "slide dn " + cl }, head(kicker, title, lede), h("div", { class: "dn-hero" }, fl, roster));
      out.push({ id, group: cl, notes, el, evidence: EVIDENCE[cl], ...steps(fl, flow.length - 1) });
    };

    hero(
      "triage-hero",
      "triage",
      "Triage · dotnet/maui issue-triage",
      ["Labels in, ", em("guesswork out")],
      "A maintainer types /issue; the agent proposes labels from a fixed allowlist.",
      [
        ["/issue on an issue", "slash_command · roles: admin, maintain, write"],
        ["Pick a token from the pool", "shared pat_pool import · copilot-pat-pool environment"],
        ["Agent reads the issue", "issues: read · contents: read"],
        ["add-labels, at most 10", "allowed: area-*, platform/*, version/*, p/* …"],
        ["Maintainer keeps or edits the labels", "labels are a proposal, not a verdict", true],
      ],
      "What: maui's issue-triage runs on a maintainer's /issue comment, reads the issue and adds up to ten labels matching an allowlist. Other repos (aspnetcore, sdk, wpf, SqlClient, skills) run their own triage agents; aspnetcore also sets the issue type.\nWhy: Triage is high-volume, low-risk and reversible, which makes it the most common first agent.\nWhen: Step through the flow; open Show evidence for the allowlist."
    );

    hero(
      "review-hero",
      "review",
      "Review · dotnet/aspnetcore pull-request-review",
      ["A second reader, ", em("never a merger")],
      "/review on a pull request; the agent reads the frozen head and posts one review.",
      [
        ["/review on a pull request", "slash_command · pull_request_comment only"],
        ["Freeze and verify the PR head", "needs: freeze_pr_head, verify_live_head"],
        ["Agent reviews with read-only access", "PR write lives in the output job, never the agent"],
        ["One comment on the triggering PR", "add-comment max: 1 · footer: false"],
        ["A human decides and merges", "review informs; it does not approve", true],
      ],
      "What: aspnetcore's reviewer runs on a /review comment, pins the PR head, reviews read-only and posts one comment. macios, android, msbuild, maui and maui-labs run reviewers too; several also check docs or test coverage.\nWhy: Review agents add a fast first pass without taking merge rights.\nWhen: Step through, then open Show evidence for the output limits."
    );

    hero(
      "ci-hero",
      "ci",
      "CI failures · build-failure-analysis",
      ["Red builds ", em("explain themselves")],
      "One workflow, shared from dotnet/skills, runs in fsharp, roslyn, sdk and arcade.",
      [
        ["A check run completes", "check_run: completed · or dispatch with a build id"],
        ["Fetch the binlog first", "needs: fetch-binlog · skip when no log is found"],
        ["Agent reads the build log", "MSBuild binlog from Azure DevOps public builds"],
        ["Comment the diagnosis on the PR", "what failed, where, and the likely cause"],
        ["Author fixes or reruns", "the agent explains; the author acts", true],
      ],
      "What: build-failure-analysis wakes on every completed check run, fetches the MSBuild binlog and, only when one exists, asks the agent to explain the failure on the pull request. runtime runs a separate 12-hour scanner that files Known Build Error issues and hands them to ci-failure-fix.\nWhy: Most check runs pass, so the binlog gate keeps the agent off the hot path.\nWhen: Step through; Show evidence has the trigger and the gate."
    );

    hero(
      "fix-hero",
      "fix",
      "Fixers · dotnet/maui daily-leak-hunter → leak-fixer",
      ["Hunt, file, ", em("then fix")],
      "Two workflows split detection from repair; an issue is the hand-off.",
      [
        ["Every 12 hours, hunt for leaks", "schedule: every 12h"],
        ["File only proven leaks", "create-issue · [leak-scan] title · max: 8"],
        ["leak-fixer picks the oldest issue", "a second schedule, its own permissions"],
        ["Draft a fix pull request", "create-pull-request from the agent's patch"],
        ["Maintainer reviews the fix", "every change still goes through review", true],
      ],
      "What: maui's leak hunter files an issue per empirically confirmed memory leak; a separate leak-fixer turns the oldest one into a pull request. msbuild pairs flaky-test-detector with flaky-test-fixer, sdk's issue-monster assigns issues to an agent, and android's nightly-fix-finder opens fixes.\nWhy: Splitting find from fix keeps each workflow's permissions small and leaves an auditable issue between them.\nWhen: Step through; Show evidence for the proven-only rule."
    );

    hero(
      "upkeep-hero",
      "upkeep",
      "Upkeep · dotnet/maui aw-version-update",
      ["Boring on ", em("purpose")],
      "Weekly detectors that usually do nothing, and say so.",
      [
        ["Weekly schedule", "schedule: weekly · workflow_dispatch"],
        ["Check for a gh-aw upgrade", "read-only tools · gh, git, jq"],
        ["Nothing to do: noop", "the expected steady state"],
        ["Upgrade available: one issue", "create-issue · [Auto Update] · max: 1"],
        ["Maintainer upgrades locally", "the agent never commits or pushes", true],
      ],
      "What: maui's aw-version-update checks weekly for a gh-aw upgrade and files at most one tracking issue. Upkeep across the fleet includes dependency bumps (aspnetcore, Open-XML-SDK, arcade), version maintenance, docs from code and repo health reports.\nWhy: Upkeep agents keep the agent fleet itself current with very little risk.\nWhen: Step through; Show evidence for the noop default."
    );

    // Guardrails: what the fleet lets agents write
    {
      const top = SAFE.slice(0, 10);
      const rare = SAFE.filter(([, v]) => v === 1).map(([k]) => k);
      const merge = (SAFE.find(([k]) => k === "merge-pull-request") || [0, 0])[1];
      const el = h(
        "section",
        { class: "slide dn outcomes" },
        head("Guardrails · safe outputs", ["Comment often, ", em("merge almost never")], "Agents never write directly; each workflow declares the few outputs a separate job may apply."),
        h(
          "div",
          { class: "dn-cols" },
          h(
            "div",
            { class: "dn-bars" },
            h("div", { class: "dn-lbl" }, "Workflows declaring each safe output"),
            top.map(([k, v], i) => bar(k, v, top[0][1], i, i > 3 ? "dim" : ""))
          ),
          at(
            1,
            h(
              "div",
              { class: "dn-card" },
              h("div", { class: "dn-lbl", style: { color: "#ffa657" } }, "▲ the rare ones"),
              h("h3", {}, `merge-pull-request: ${merge} of ${STATS.aws}`),
              h("p", { class: "dn-note" }, `Declared by exactly one workflow each: ${rare.join(", ")}.`)
            )
          )
        )
      );
      out.push({
        id: "guardrails",
        group: "outcomes",
        notes: `What: Counts of workflows declaring each safe output. Comments, pull requests, issues and labels dominate; only ${merge} workflow can merge a pull request.\nWhy: Safe outputs are the contract: the agent proposes, a separate job with narrow permissions applies at most the declared outputs.\nWhen: Step to the long tail of rare outputs.`,
        el,
        ...steps(el, 1),
      });
    }

    // Results: footers on pull requests and issues
    {
      const all = FLEET.repos.filter(r => r.prs + r.iss > 0).sort((a, b) => b.prs + b.iss - (a.prs + a.iss));
      const rs = all.slice(0, 9);
      const max = Math.max(...rs.map(r => Math.max(r.prs, r.iss)));
      const res = h(
        "div",
        { class: "dn-res" },
        h(
          "div",
          { class: "dn-legend" },
          h("span", {}, h("i", { style: { background: "#4493f8" } }), "pull requests"),
          h("span", {}, h("i", { style: { background: "#79c0ff", height: "8px" } }), "merged"),
          h("span", {}, h("i", { style: { background: "#db6d28" } }), "issues")
        ),
        rs.map(r =>
          h(
            "div",
            { class: "dn-rr" },
            h("span", {}, r.r),
            h("div", {}, h("i", { class: "p", "--v": r.prs / max, title: `${r.prs} PRs` }), h("i", { class: "m", "--v": r.mrg / max, title: `${r.mrg} merged` }), h("i", { class: "s", "--v": r.iss / max, title: `${r.iss} issues` }))
          )
        ),
        all.length > rs.length ? h("p", { class: "dn-note" }, `+${all.length - rs.length} more repositories with smaller footprints.`) : null,
        h("p", { class: "dn-note" }, `Counts PRs and issues whose body or comments carry a gh-aw workflow footer, so they include human PRs an agent commented on. ${snap}.`)
      );
      const el = h(
        "section",
        { class: "slide dn outcomes" },
        head("Results · footprints", [em(fmt(STATS.mrg)), " merged PRs an agent touched"], `${fmt(STATS.prs)} pull requests and ${fmt(STATS.iss)} issues carry an agentic workflow footer this month.`),
        res
      );
      out.push({
        id: "results",
        group: "outcomes",
        notes: `What: ${fmt(STATS.prs)} pull requests (${fmt(STATS.mrg)} merged) and ${fmt(STATS.iss)} issues carry a gh-aw footer in their body or comments. maui and android lead on merged pull requests; aspnetcore and sdk on issues.\nWhy: Footers make agent work traceable. The search matches comments too, so read these as PRs and issues an agent wrote or commented on, not agent-authored work.\nWhen: Step to see merged pull requests alone.`,
        el,
        ...steps(res, 1),
      });
    }

    // Finale: what is next
    {
      const dorm = AWS.filter(a => a.runs === 0);
      out.push({
        id: "finale",
        group: "finale",
        notes: `What: ${dorm.length} workflows did not run in the window: new, manual-only, or waiting on a dependency. The pattern to copy is the one above: narrow triggers, a cheap gate, one or two safe outputs, and a human at the end.\nWhy: The fleet grew repo by repo; shared workflows such as build-failure-analysis show the next step is reuse.\nWhen: Close here; the docs link is the place to start.`,
        el: h(
          "section",
          { class: "slide dn" },
          head("What's next", ["Copy the ", em("pattern")], "Narrow trigger → cheap gate → read-only agent → one or two safe outputs → a human decides."),
          h(
            "div",
            { class: "dn-cols" },
            h(
              "div",
              { class: "dn-card" },
              h("div", { class: "dn-lbl", style: { color: "#ffa657" } }, `Dormant this month (${dorm.length})`),
              h(
                "div",
                { class: "dn-dorm" },
                dorm.map(a => h("span", {}, h("i", {}, a.repo + "/"), a.id))
              )
            ),
            h(
              "div",
              { class: "dn-card" },
              h("div", { class: "dn-lbl" }, "Start here"),
              h("h3", {}, "GitHub Agentic Workflows"),
              h("div", { class: "dn-link" }, "github.github.com/gh-aw/introduction/overview/"),
              h("p", { class: "dn-note" }, "Reuse before you write: build-failure-analysis already runs in four dotnet repos.")
            )
          )
        ),
      });
    }
    return out;
  };

  // ---------- sound: the runtime synth (M to mute; starts muted) ----------
  const arp = (note, vol = 0.05) => [{ voice: "bell", note, every: 0.1, vol }];
  const sound = window.CracktroDeck.synth({
    muted: true,
    music: {
      intro: [...arp([57, 60, 64, 69]), { voice: "pad", note: [45, 52, 60], dur: 2.6, vol: 0.03 }],
      triage: arp([60, 64, 67, 71]),
      review: arp([62, 65, 69, 72]),
      ci: arp([55, 58, 62, 65]),
      fix: arp([64, 67, 71, 74]),
      upkeep: arp([59, 62, 66, 69], 0.04),
      outcomes: [...arp([57, 61, 64, 68]), { voice: "pad", note: [45, 52, 57], dur: 2, vol: 0.025 }],
      finale: [...arp([57, 60, 64, 72], 0.06), { voice: "pad", note: [45, 52, 60, 69], dur: 3, vol: 0.035 }],
    },
    sounds: {},
  });

  // ---------- band themes ----------
  const RAD = Math.PI / 180;
  const band = (base, pal, grid, accent, music, ang, cell, prog) => ({ base, pal, grid, ang: ang * RAD, cell, accent, music, prog });
  // Brand ramps sniffed from the product landing page (data/brand.json): purple, blue, magenta, yellow, cyan, flamingo.
  const PURPLE = [
    [8, 4, 21],
    ["#311a7f", "#201155", "#180d40", "#4122aa"],
    [151, 128, 229, 0.03, 0.08],
    ["#9780e5", "#7455dd", "#dcd5f6", "#512bd4"],
  ];
  const BLUE = [
    [1, 11, 26],
    ["#042b66", "#03204d", "#021633", "#074199"],
    [109, 167, 255, 0.03, 0.08],
    ["#6da7ff", "#3c89ff", "#cee2ff", "#0b6cff"],
  ];
  const THEME = {
    intro: band(...PURPLE, "intro", 15, 40, [0]),
    triage: band(...BLUE, "triage", 0, 32, [0, 2, 5, 7]),
    review: band([21, 0, 17], ["#560044", "#400033", "#2b0022", "#800066"], [230, 102, 204, 0.03, 0.08], ["#e666cc", "#de33bb", "#f7ccee", "#ab0088"], "review", 30, 28, [0, 3, 5]),
    ci: band([25, 17, 4], ["#70511d", "#5a4016", "#432f0f", "#9d722c"], [247, 181, 72, 0.03, 0.075], ["#f7b548", "#f9c46d", "#fde9c8", "#ca943a"], "ci", -20, 36, [0, 5, 3]),
    fix: band([4, 19, 21], ["#104e54", "#0c3a3f", "#08272a", "#18747d"], [83, 206, 218, 0.03, 0.075], ["#53ceda", "#28c2d1", "#d4f3f6", "#209ba7"], "fix", 15, 40, [0, 4, 7]),
    upkeep: band([26, 5, 7], ["#5f1a21", "#491218", "#340a0e", "#74222b"], [248, 116, 130, 0.03, 0.075], ["#f87482", "#f65163", "#fddce0", "#cb4150"], "upkeep", -30, 44, [0, 3]),
    outcomes: band(...BLUE, "outcomes", 0, 30, [0, 2]),
    finale: band(...PURPLE, "finale", -15, 40, [0]),
  };

  // ---------- bands ----------
  const BANDS = {
    triage: ["Triage", "Labels, types and duplicates from a slash command", "triage"],
    review: ["Review", "A second reader on every pull request", "review"],
    ci: ["CI failures", "Explain red builds where authors look", "ci-failures"],
    fix: ["Fixers", "Find with one workflow, fix with another", "fixers"],
    upkeep: ["Upkeep", "Weekly chores that usually do nothing", "upkeep"],
    outcomes: ["Outcomes", "What agents may write, and what they wrote", "outcomes"],
  };
  const TOURS = {
    short: { title: "Five-minute tour", summary: "Thesis, fleet, two heroes and the results", slides: ["title", "fleet", "triage-hero", "ci-hero", "results", "finale"] },
    full: { title: "Full tour", summary: "Every band in order", bands: ["intro", "triage", "review", "ci", "fix", "upkeep", "outcomes", "finale"] },
  };

  // ---------- start ----------
  const TYPE = {
    sans: '"Mona Sans", -apple-system, "Segoe UI", sans-serif',
    mono: '"Monaspace Neon", ui-monospace, Menlo, monospace',
    display: '"Space Grotesk", "Mona Sans", -apple-system, "Segoe UI", sans-serif',
    width: 100,
    faces: [
      { family: "Space Grotesk", src: 'url("fonts/SpaceGroteskVF.ttf") format("truetype")', weight: "300 700", display: "block" },
      { family: "Mona Sans", src: 'url("fonts/MonaSansVF.woff2") format("woff2")', weight: "200 900", stretch: "100% 125%", display: "block" },
      { family: "Monaspace Neon", src: 'url("fonts/MonaspaceNeonVF.woff") format("woff")', weight: "200 800", display: "block" },
    ],
  };
  const SKINS = {
    dotnet: {
      title: ".NET",
      summary: "the product's purple, dots, still glows and a soft sine synth",
      dark: { pattern: "dots", glow: 0.6, drift: 0, cell: 34 },
      tokens: { "--ui-accent": "#9780e5" },
      sound: { wave: "sine", echo: 0.5 },
    },
    night: { title: "Night", summary: "brand bands with drifting glows and a grid", tokens: { "--ui-accent": "#9780e5" } },
    projector: {
      title: "Projector",
      summary: "neutral canvas, quiet dots and Mona Sans for washed-out rooms",
      dark: { base: [13, 17, 23], pal: ["#161b22", "#1c2128", "#21262d", "#30363d"], pattern: "dots", glow: 0.5, drift: 0, cell: 36 },
      tokens: { "--ui-accent": "#79c0ff" },
      type: { display: '"Mona Sans", -apple-system, "Segoe UI", sans-serif', weight: 500 },
      sound: { wave: "sine", echo: 0.4 },
    },
  };
  window.CracktroDeck.create({
    width: W,
    height: H,
    css,
    slides,
    themes: THEME,
    bands: BANDS,
    tours: TOURS,
    last: "finale",
    sound,
    type: TYPE,
    skins: SKINS,
    captions: window.CracktroCaptions,
    voice: window.CracktroVoice,
  });
})();
