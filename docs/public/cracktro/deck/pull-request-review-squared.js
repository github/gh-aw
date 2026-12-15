window.CracktroDeck.slide({
  id: "pull-request-review-squared",
  scope: true,
  build: ({ aw, deckChildren, h, letters, resetIndex, sfx, slideEngines, svgElement, withPrompt }) => {
    // PR Review²: the classic review gains a ready-for-review step that starts agentic reviewers and a Sous Chef loop before a human merges
    const AG = slideEngines[9];
    resetIndex();
    const VW = 1700,
      VH = 830;
    const ico = aw.icon;
    const agent = (id, x, y, w, label, o = {}) => aw.agent({ id, x, y, w, label, engine: label === "Copilot" ? "copilot" : AG, ...o });
    // measured on gh-aw merged PRs, 15 Oct to 13 Nov 2026; [edge that lights it, value, label lines]
    const STATS = [
      ["p1", "938", ["of 1,263 PRs merged", "in 30 days checked"]],
      ["p1", "1,337", ["agentic reviews", "submitted"]],
      ["p2", "1,612", ["inline review", "threads opened"]],
      ["p3", "517", ["Sous Chef nudges", "on 336 PRs"]],
      ["p4", "965", ["Copilot fix commits", "on 305 PRs"]],
      ["p6", "1.8 h", ["median ready", "for review → merge"]],
    ];
    const human = (id, x, y, w, label, avatar = "mona", o = {}) => aw.developer({ id, x, y, w, label, avatar, cls: "mra-dev", clip: "prqClip", ...o });
    const box = (id, x, y, icon, o = {}) => aw.box({ id, x, y, icon, ...o });
    const REV = ["nRevA", "nRevB", "nRevC"];
    // [edge id, path, color, label, lx, ly, anchor]; fan-out/fan-in wires (no label) light with their main edge
    const EDGES = [
      ["classic", "M90 374 V640 H1460 V598", "classic", ["classic review: straight to a human"], 760, 626, "middle"],
      ["p0", "M90 174 V302", "b", ["opens draft", "pull request"], 112, 236, "start"],
      ["p1", "M126 340 H462", "b", ["ready for", "review"], 250, 300, "middle"],
      ["p1a", "M400 340 V220 H462", "b"],
      ["p1b", "M400 340 V460 H462", "b"],
      ["p2", "M790 340 H860 V140 H1042", "p", ["review comments"], 950, 122, "middle"],
      ["p2a", "M790 220 H860", "p"],
      ["p2b", "M790 460 H860 V340", "p"],
      ["p3", "M1080 174 V522", "p", ["nudges", "@copilot"], 1102, 330, "start"],
      ["p4", "M1042 560 H500 V498", "p", ["pushes fixes · re-review"], 770, 544, "middle"],
      ["p5", "M1322 140 H1460 V302", "p", ["threads", "resolved"], 1482, 206, "start"],
      ["p6", "M1460 374 V522", "b", ["reviews &", "merges"], 1482, 438, "start"],
    ];
    const FAN = { p1: ["p1a", "p1b"], p2: ["p2a", "p2b"] };
    // [edge, node(s) lit on arrival]
    const SEQ = [
      ["p0", "nPRq"],
      ["p1", REV],
      ["p2", "nChef"],
      ["p3", "nCopilotq"],
      ["p4", REV],
      ["p2", "nChef"],
      ["p3", "nCopilotq"],
      ["p4", REV],
      ["p2", "nChef"],
      ["p5", "nMaint"],
      ["p6", "nMergeq"],
    ];
    // open threads shown once the step at that index arrives
    const THREADS = { 1: 3, 4: 1, 7: 0 };
    const LANE = { nAuthor: 0, nPRq: 0, nRevA: 1, nRevB: 1, nRevC: 1, nChef: 1, nCopilotq: 1, nMaint: 2, nMergeq: 2 };
    let g = svgElement("defs", {}, ...deckChildren("\n        ", aw.arrows("prq"), "\n        ", aw.avatarClip("prqClip"), "\n        ", aw.arrow("prqG", "#9198a1")));
    g = [
      g,
      aw.lanes(
        [
          [0, 380, "AUTHOR"],
          [380, 1340, "REVIEW²"],
          [1340, VW, "MERGE"],
        ],
        { id: "prqLane", width: VW, height: 664 }
      ),
    ];
    g = [
      g,
      [
        svgElement("rect", { class: "prq-card", x: "0", y: "680", width: String(VW), height: "150", rx: "16" }),
        svgElement("text", { class: "prq-cap", x: "24", y: "716" }, "MEASURED · only PRs merged 15 Oct – 13 Nov 2026 (30 days), snapshot 14 Nov · flow above is illustrative"),
      ],
    ];
    STATS.forEach(([, v, lab], i) => {
      const x = 24 + i * 280;
      g = [
        g,
        svgElement(
          "g",
          { class: "prq-stat", id: "prqS" + String(i) },
          ...deckChildren(
            svgElement("text", { class: "prq-v", x: String(x), y: "768" }, v),
            lab.map((l, k) => svgElement("text", { class: "prq-sl", x: String(x), y: String(794 + k * 24) }, l))
          )
        ),
      ];
    });
    // the review-comment fan-in wires (p2a, p2b) join p2 without an arrowhead
    g = [g, aw.edges(EDGES, { marker: (c, id) => (id === "p2a" || id === "p2b" ? "" : "prq" + (c === "p" ? "P" : c === "b" ? "B" : "G")) })];
    g = [
      g,
      human("nAuthor", 90, 140, 200, "Developer", "ducky", {
        evidence: {
          kind: "markdown",
          title: "Real draft-to-ready rule",
          file: ".github/aw/triggers.md",
          first: 57,
          lines: [
            "### Reviewer Workflows: Prefer `ready_for_review`",
            "",
            "For reviewer workflows, trigger on `pull_request` with `types: [ready_for_review]` so review starts when a draft becomes reviewable instead of on every push. Add `opened`, `synchronize`, and `reopened` only when the workflow is a required check or must review every new commit. Pair with a `slash_command` for manual re-review. See [pr-reviewer.md](pr-reviewer.md).",
          ],
          mark: [59],
          note: "The author works in a draft; review starts only when they mark it ready, not on every push.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/triggers.md?plain=1#L57-L59",
        },
      }),
    ];
    g = [
      g,
      box("nPRq", 90, 340, "pr", {
        evidence: {
          kind: "markdown",
          title: "Real reviewer trigger model",
          file: ".github/aw/pr-reviewer.md",
          first: 12,
          lines: [
            "on:",
            "  pull_request:",
            "    types: [ready_for_review]",
            "  slash_command:",
            "    strategy: centralized",
            "    name: review",
            "    events: [pull_request_comment, pull_request_review_comment]",
            "```",
            "",
            "`ready_for_review` starts review when drafts become reviewable. Centralized routing handles both PR comments and review comments via one entrypoint.",
          ],
          mark: [14, 21],
          note: "Marking the pull request ready for review is the event every reviewer workflow listens for.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/pr-reviewer.md?plain=1#L12-L21",
        },
      }),
    ];
    g = [
      g,
      agent("nRevA", 500, 220, 290, "Matt Pocock skills", {
        evidence: {
          kind: "yaml",
          title: "Real skills reviewer",
          file: ".github/workflows/mattpocock-skills-reviewer.md",
          first: 67,
          lines: [
            "skills:",
            "- mattpocock/skills/diagnosing-bugs@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d",
            "- mattpocock/skills/tdd@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d",
            "- mattpocock/skills/improve-codebase-architecture@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d",
            "- mattpocock/skills/grill-with-docs@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d",
            "- mattpocock/skills/codebase-design@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d",
          ],
          mark: [67],
          note: "This reviewer, also started by ready for review, loads five pinned engineering skills to judge the change.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L67-L72",
        },
      }),
    ];
    g = [
      g,
      agent("nRevB", 500, 340, 290, "Code quality", {
        evidence: {
          kind: "review",
          title: "Real ready-for-review trigger",
          file: "Review comment on PR #85096 · Garbage collect stale repository branches",
          outcome: "Resolved · PR merged",
          first: 1,
          lines: [
            "**High: Run the cleanup script from the pinned default-branch checkout.** This step executes `./scripts/delete-old-copilot-branches.sh` from the first checkout, which is the workflow dispatch ref, while the job has `contents: write` and can delete branches. A maintainer can dispatch a modified branch and thereby run an unreviewed cleanup implementation; checking out `.branch-gc-default` only pins the configuration used for validation, not the code that performs deletion. Invoke the script from the default-branch checkout (or assert the workflow ref is the default branch) before granting this job write access.",
          ],
          mark: [1],
          note: "PR Code Quality Reviewer left this review comment; the thread was resolved and the pull request merged.",
          href: "https://github.com/github/gh-aw/pull/85096#discussion_r4818089394",
          source: {
            kind: "yaml",
            file: ".github/workflows/pr-code-quality-reviewer.md",
            first: 6,
            lines: ["on:", "  pull_request:", "    types: [ready_for_review]", "    paths-ignore:", "      - '*.md'", "      - 'docs/**'", "      - '.changeset/**'", "      - 'scratchpad/**'"],
            mark: [7, 8],
            note: "The code quality reviewer starts when a pull request is marked ready for review, skipping docs-only and changeset-only changes.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-code-quality-reviewer.md?plain=1#L6-L13",
          },
        },
      }),
    ];
    g = [
      g,
      agent("nRevC", 500, 460, 290, "Test quality", {
        evidence: {
          kind: "yaml",
          title: "Real test quality reviewer",
          file: ".github/workflows/test-quality-sentinel.md",
          first: 4,
          lines: [
            "name: Test Quality Sentinel",
            "description: Analyzes test quality beyond code coverage percentages on every PR, detecting implementation-detail tests, happy-path-only tests, test inflation, and duplication",
            "on:",
            "  pull_request:",
            "    types: [ready_for_review]",
          ],
          mark: [5, 8],
          note: "Test Quality Sentinel reviews the tests of each pull request once it is marked ready for review.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/test-quality-sentinel.md?plain=1#L4-L8",
        },
      }),
    ];
    g = [
      g,
      agent("nChef", 1080, 140, 242, "PR Sous Chef", {
        evidence: {
          kind: "yaml",
          title: "Real Sous Chef schedule",
          file: ".github/workflows/pr-sous-chef.md",
          first: 9,
          lines: [
            "on:",
            "  schedule: every 5m",
            "  workflow_dispatch:",
            "  slash_command:",
            "    strategy: centralized",
            "    name: [souschef, cook]",
            "    events: [pull_request_comment]",
            '  skip-if-no-match: "is:pr is:open -is:draft -author:app/dependabot -author:app/renovate -label:broccoli"',
          ],
          mark: [10, 16],
          note: "PR Sous Chef wakes every five minutes and only runs when open, non-draft pull requests exist.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L9-L16",
        },
      }),
    ];
    g = [
      g,
      agent("nCopilotq", 1080, 560, 200, "Copilot", {
        evidence: {
          kind: "yaml",
          title: "Real Copilot fix brief",
          file: ".github/workflows/pr-sous-chef.md",
          first: 154,
          lines: [
            "      Update the branch with make merge-main, address only the listed unanswered",
            "      feedback and concrete blockers, reply to each listed review thread and resolve",
            "      it when addressed. Ignore feedback already answered or resolved.",
            "      Stop when only human review or CI remains. Do not merge or trigger CI.",
          ],
          mark: [154, 155],
          note: "The assigned Copilot coding agent fixes the open review threads, resolves them and stops before merging.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L154-L157",
        },
      }),
    ];
    g = [
      g,
      human("nMaint", 1460, 340, 220, "Developer", undefined, {
        evidence: {
          kind: "markdown",
          title: "Real maintainer hand-off",
          file: ".github/workflows/pr-sous-chef.md",
          first: 199,
          lines: [
            "Move open non-draft PRs toward maintainer investigation by removing concrete",
            "blockers, not by repeatedly asking agents to inspect unchanged PRs. Do not merge,",
            "edit code, run formatters, or trigger CI. All writes use safe outputs.",
          ],
          mark: [199, 200],
          note: "The agents clear blockers so a maintainer can review; the merge decision stays with that person.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L199-L201",
        },
      }),
    ];
    g = [
      g,
      box("nMergeq", 1460, 560, "merge", {
        evidence: {
          kind: "yaml",
          title: "Real no-approve verdicts",
          file: ".github/workflows/pr-code-quality-reviewer.md",
          first: 91,
          lines: ["safe-outputs:", "  create-pull-request-review-comment:", "    max: 10", "  submit-pull-request-review:", "    max: 1", "    require-fresh-snapshot: true", "    allowed-events: [COMMENT, REQUEST_CHANGES]"],
          mark: [97],
          note: "Agentic reviewers can comment or request changes but never approve, so only a human can approve and merge.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-code-quality-reviewer.md?plain=1#L91-L97",
        },
      }),
    ];
    g = [g, svgElement("text", { class: "prq-thr", id: "prqThr", x: "968", y: "356" })];
    g = [g, svgElement("circle", { class: "fm-dot mra-dot", r: "8" })];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg rpa-svg prq-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.style.setProperty("--c", "#ab7df8");
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      thr = $("prqThr");
    const threads = k => {
      let n = null;
      for (let j = 0; j <= k; j++) if (j in THREADS) n = THREADS[j];
      thr.classList.toggle("show", n !== null);
      thr.classList.toggle("ok", n === 0);
      thr.textContent = n === null ? "" : n === 0 ? "✓ 0 open threads" : `${n} open thread${n > 1 ? "s" : ""}`;
    };
    const flow = aw.process({
      svg,
      seq: SEQ,
      start: 900,
      step: 1050,
      hold: 1800,
      first: "nAuthor",
      lane: LANE,
      lanePrefix: "prqLane",
      pop: n => sfx.pop(n),
      onCycle: () => thr.classList.remove("show", "ok"),
      onRest: done => done && STATS.forEach((_, i) => $("prqS" + i).classList.add("on")),
      // fan wires light with their main edge; a stat lights once the step it measures has arrived
      onMove: (k, f, arrived) => {
        for (const w of FAN[SEQ[k][0]] || []) $(w).classList.add("hot");
        threads(arrived ? k : k - 1);
        const done = SEQ.slice(0, arrived ? k + 1 : k).map(x => x[0]);
        STATS.forEach(([se], i) => $("prqS" + i).classList.toggle("on", done.includes(se)));
      },
    });
    return withPrompt({
      group: "process",
      id: "pull-request-review-squared",
      key: "prr",
      notes:
        "What: The classic author-to-reviewer flow gains one step: marking a pull request ready for review starts agentic reviewers (skills, code quality, test quality). PR Sous Chef nudges Copilot to fix unresolved threads, which starts another round until they are resolved; a human still reviews and merges. The flow is illustrative and its open-thread counter synthetic. The bottom strip is measured only on gh-aw pull requests merged 15 October to 13 November 2026 (snapshot 14 November): 938 of 1,263 checked, 1,337 reviews, 1,612 threads, 517 nudges, 965 Copilot fix commits, median 1.8 hours from ready to merge. Reviewers are identified by workflow footers; this is one repository, not a controlled comparison.\nWhy: The human reviewer sees a cleaner pull request.\nWhen: Add this once pull requests arrive faster than reviewers can comfortably read them.",
      enter() {
        flow.reset();
      },
      tick: flow.tick,
      el: h("section", { class: "slide" }, h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Ready for review · agentic reviewers · PR Sous Chef"), h("h2", {}, letters("Pull Request "), letters("Review²", "l-grad"))), svg),
    });
  },
});
