window.CracktroDeck.slide({
  id: "agents-that-debug-agents",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // Agents that debug agents: an agent calls the agentic-workflows MCP server to trace one synthetic run: logs finds it among the workflow's runs, audit reads its unified session and names the missing tool, the agent fixes the front matter and recompiles, and audit-diff on the next run confirms the fix
    resetIndex();
    // the calls the agent makes, one per step (pkg/cli/mcp_tools_privileged.go, mcp_tools_readonly.go)
    const CALL = ["", 'logs { workflow_name: "triage", count: 6 }', 'audit { run_id: "1842" }', 'audit { run_id: "1842" }', 'compile { workflows: ["triage.md"] }', 'audit-diff { base_run_id: "1842", compare_run_ids: ["1851"] }'];
    const SAY = [
      "A triage run stopped short overnight. Ask any agent to find out why.",
      "logs lists the workflow's recent runs: one of six did not finish.",
      "audit opens that run's session: bash refused jq, and the agent reported a missing tool.",
      "audit names the cause and the fix: Tools Not Available, so add jq to the workflow's tools.",
      "The agent adds jq to the bash allow-list and recompiles the lock file.",
      "audit-diff on the next run confirms it: jq ran, nothing is missing, and the run finished.",
    ];
    const N = SAY.length - 1;
    // synthetic runs: [id, engine, ok, duration]
    const RUNS = [
      ["1837", "copilot", 1, "3m 52s"],
      ["1838", "copilot", 1, "4m 10s"],
      ["1839", "claude", 1, "3m 41s"],
      ["1840", "copilot", 1, "4m 02s"],
      ["1841", "codex", 1, "3m 58s"],
      ["1842", "copilot", 0, "2m 19s"],
    ];
    // one run's unified session: [time, kind, text, state]
    const EV = [
      ["00:08", "model", "read issue #412 and plan", ""],
      ["00:27", "tool", "github · issue_read", "ok"],
      ["00:44", "tool", "bash · cat payload.json", "ok"],
      ["01:02", "tool", "bash · jq '.labels' payload.json", "ko"],
      ["01:06", "output", 'report_missing_tool { tool: "jq" }', "ko"],
      ["01:11", "output", "report_incomplete", "ko"],
    ];
    // Show evidence beside each flow node, in on-screen order: agent, MCP server, logs, audit, key finding, recommendation, front matter fix, compile, audit-diff
    const EVB = [
      CracktroDeck.evidence({
        kind: "issue",
        title: "A real agent that debugs agents",
        file: "Issue #51034 · [aw-failures] Rebuild scanned container images — critical CVEs have failed the security…",
        outcome: "Fixed by Copilot · PR #51083 merged",
        first: 25,
        lines: [
          "2. Bump the `tar` npm dependency in context7/memory to ≥7.5.19.",
          "3. Re-run the scan after rebuild and confirm all `*_Critical.txt` outputs are empty before relying on the gate again.",
          "",
          "### Success criteria",
          "- Daily Container Image Security Scan passes with 0 critical findings across all 7 images on the next scheduled run.",
          "- No new critical CVEs reappear for at least 5 consecutive daily runs after the rebuild.",
          "",
          "cc parent tracking: #48898",
        ],
        mark: [25],
        note: "[aw] Failure Investigator (6h) opened this issue; Copilot fixed it in a merged pull request (#51083).",
        href: "https://github.com/github/gh-aw/issues/51034",
        source: {
          kind: "markdown",
          file: ".github/workflows/aw-failure-investigator.md",
          first: 380,
          lines: [
            "## Mission",
            "",
            "1. Find recent failures from agentic workflows in the last 6 hours.",
            "2. Correlate findings with currently open `agentic-workflows` issues.",
            "3. Perform large-scale failure analysis using logs + audit + audit-diff.",
          ],
          mark: [384],
          note: "This workflow's mission analyses other workflows' failures with the agentic-workflows MCP logs, audit and audit-diff tools.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L380-L384",
        },
      }),
      CracktroDeck.evidence({
        kind: "yaml",
        title: "Real agentic-workflows tool",
        file: ".github/workflows/shared/meta-analysis-base.md",
        first: 17,
        lines: ["tools:", "  cli-proxy: true", "  agentic-workflows:", "  github:", "    mode: gh-proxy", "    toolsets: ${{ github.aw.import-inputs.toolsets }}", "---"],
        mark: [19],
        note: "Workflows that analyse other workflows import this base, which mounts gh aw mcp-server as the agentic-workflows tool.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/shared/meta-analysis-base.md?plain=1#L17-L23",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real logs tool",
        file: "docs/src/content/docs/reference/gh-aw-as-mcp-server.md",
        first: 130,
        lines: [
          "| Tool | Purpose | Key options | Returns |",
          "| --- | --- | --- | --- |",
          "| `status` | Show workflow and compiled-file status. | `pattern`, `jq` | JSON array with `workflow`, `agent`, `compiled`, `status`, `time_remaining`. |",
          "| `health` | Read workflow health, success rates, execution trends, and revision-aware recovery evidence. | `workflow_name`, `days`, `start_date`, `end_date`, `threshold`, `repo`, `logs_dir` | JSON summary for all workflows or a detailed report for one workflow. |",
          "| `compile` | Compile Markdown workflows to GitHub Actions YAML with optional static analysis. | `workflows`, `strict`, `fix`, `zizmor`, `poutine`, `actionlint`, `grant`, `jq` | JSON array with `workflow`, `valid`, `errors`, `warnings`, `compiled_file`. |",
          "| `logs` | Download and analyze workflow logs with timeout and token guardrails. | `workflow_name`, `count`, `start_date`, `end_date`, `engine`, `firewall`, `no_firewall`, `branch`, `after_run_id`, `before_run_id`, `artifacts`, `timeout`, `max_tokens`, `jq` | JSON envelope with the collected report's `file_path` and collection state; continuation parameters are included when available. |",
        ],
        mark: [135],
        note: "The MCP logs tool takes a workflow_name and a count, the call the agent makes to list the workflow's recent runs.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/gh-aw-as-mcp-server.md?plain=1#L130-L135",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real audit call",
        file: ".github/workflows/aw-failure-investigator.md",
        first: 413,
        lines: [
          "### 2) Deepen evidence for untracked clusters",
          "",
          "Use the `cluster-evidence-extractor` agent for untracked P0 and P1 clusters identified in step 1 (at most 3 clusters). The agent prefers pre-fetched `truncated_error_logs` and only calls `audit` for clusters whose logs are too sparse — capping total `audit` MCP calls at 2 across all clusters.",
        ],
        mark: [415],
        note: "The failure investigator audits a failed run through the MCP audit tool when its logs alone do not explain the failure.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L413-L415",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real report-missing-tool output",
        file: "docs/src/content/docs/reference/safe-outputs.md",
        first: 1626,
        lines: [
          "### Missing Tool Reporting (`report-missing-tool:`)",
          "",
          "Enabled by default. Automatically detects and reports tools lacking permissions or unavailable functionality.",
          "",
          "```yaml wrap",
          "safe-outputs:",
          "  create-issue:                  # report-missing-tool enabled automatically",
          "  report-missing-tool: false     # explicitly disable",
          "```",
        ],
        mark: [1628],
        note: "Every workflow can call report_missing_tool, so a refused jq lands in the session as a missing-tool finding.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/safe-outputs.md?plain=1#L1626-L1634",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real audit Key Findings",
        file: "docs/src/content/docs/reference/audit.md",
        first: 236,
        lines: [
          "gh aw audit 12345 12346 --json                 # JSON for CI integration",
          "gh aw audit 12345 12346 --group --json         # Grouped findings as JSON",
          "```",
          "",
          "**Single-run report sections**: Overview, Comparison, Task/Domain, Behavior Fingerprint, Agentic Assessments, Metrics, Model Routing, Friction, Key Findings, Recommendations, Observability Insights, Performance Metrics, Engine Config, Prompt Analysis, Session Analysis, Safe Output Summary, MCP Server Health, Jobs, Downloaded Files, Missing Tools, Missing Data, Noops, MCP Failures, Gateway Steering Events, Firewall Analysis, Policy Analysis, Redacted Domains, Errors, Warnings, Tool Usage, MCP Tool Usage, Created Items, Graders, Evals.",
        ],
        mark: [240],
        note: "A single-run audit report carries Key Findings, Recommendations and Missing Tools sections, which the agent reads.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/audit.md?plain=1#L236-L240",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real bash allow-list",
        file: "docs/src/content/docs/reference/tools.md",
        first: 49,
        lines: [
          "### Bash Tool (`bash:`)",
          "",
          "Enables shell command execution in the workspace. Defaults to safe commands (`echo`, `printf`, `ls`, `pwd`, `cat`, `head`, `tail`, `grep`, `wc`, `sort`, `uniq`, `date`, `yq`).",
          "",
          "```yaml wrap",
          "tools:",
          "  bash:                              # Default safe commands",
          "  bash: []                           # Disable all commands",
          '  bash: ["echo", "ls", "git status"] # Specific commands only',
          '  bash: [":*"]                       # All commands (use with caution)',
          "```",
        ],
        mark: [51, 57],
        note: "jq is not a default safe command, so the fix lists it in the workflow's tools.bash allow-list.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/tools.md?plain=1#L49-L59",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real MCP compile",
        file: "docs/src/content/docs/guides/repo-factory.md",
        first: 264,
        lines: [
          "Keep routine Dreamer access read-only. By default, MCP `compile` validates with",
          "`--no-emit --no-check-update --read-only`. Emitting lock files, applying fixes,",
          "dry-run compilation, and external scanners require explicit write-tool opt-in.",
        ],
        mark: [264, 265],
        note: "MCP compile validates by default; writing the recompiled lock file needs the server's explicit write-tool opt-in.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/guides/repo-factory.md?plain=1#L264-L266",
      }),
      CracktroDeck.evidence({
        kind: "markdown",
        title: "Real audit-diff comparison",
        file: ".github/workflows/aw-failure-investigator.md",
        first: 417,
        lines: [
          "### 3) Compare behavior with `audit-diff`",
          "",
          "Use `agentic-workflows` MCP `audit-diff` to compare **the single highest-severity cluster only** (1 comparison maximum):",
          "- failed run vs nearest successful run of the same workflow, or",
          "- failed run vs prior failed run to detect drift",
          "",
          "Identify regressions and deltas (metrics/tooling/firewall/MCP behavior) that support fix recommendations.",
        ],
        mark: [419, 420],
        note: "The failure investigator compares a failed run with the nearest successful one through the MCP audit-diff tool.",
        href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L417-L423",
      }),
    ];
    // an evidence button pinned to the right of a card's caption row
    const eh = (cap, i) => h("div", { class: "dbg-eh" }, cap, EVB[i]);

    const callT = h("span", { class: "dbg-call-t" }, "");
    const bar = h("div", { class: "dbg-bar" }, h("b", {}, "agent ›"), EVB[0], callT, h("small", {}, "gh aw mcp-server · SYNTHETIC RUNS"), EVB[1]);

    const panel = (n, name, sub, evb, ...kids) => h("div", { class: "dbg-p" }, h("div", { class: "dbg-ph" }, h("i", {}, String(n)), h("b", {}, name), h("small", {}, sub), evb), ...kids);

    const runRows = RUNS.map(([id, eng, ok, dur]) =>
      h("div", { class: "dbg-run" + (ok ? "" : " bad"), role: "listitem" }, h("b", {}, "#" + id), h("span", {}, eng), h("em", {}, dur), h("i", { "aria-label": ok ? "completed" : "incomplete" }, ok ? "✓" : "✕"))
    );
    const p1 = panel(1, "logs", "triage · last 6 runs", EVB[2], h("div", { class: "dbg-runs", role: "list" }, runRows), h("p", { class: "dbg-foot" }, "Every engine's runs, one schema."));

    const evRows = EV.map(([tm, k, t, st]) =>
      h("div", { class: "dbg-ev " + st, role: "listitem" }, h("em", {}, tm), h("span", { class: "dbg-k" }, k), h("span", {}, t), h("i", { "aria-hidden": "true" }, st === "ok" ? "✓" : st === "ko" ? "✕" : ""))
    );
    const find = h(
      "div",
      { class: "dbg-find" },
      h("div", {}, eh(h("small", {}, "KEY FINDING"), 4), h("b", {}, "Tools Not Available"), h("span", {}, "Missing tools: jq")),
      h("div", {}, eh(h("small", {}, "RECOMMENDATION"), 5), h("b", {}, "Add missing tools to workflow configuration"))
    );
    const p2 = panel(2, "audit", "run #1842 · unified session", EVB[3], h("div", { class: "dbg-evs", role: "list" }, evRows), find);

    const diff = h(
      "pre",
      { class: "dbg-diff", "aria-label": "Front matter change in triage.md" },
      h("span", { class: "dbg-fn dbg-eh" }, ".github/workflows/triage.md", EVB[6]),
      h("span", {}, " tools:"),
      h("span", {}, "   bash:"),
      h("span", { class: "del" }, '-    ["cat", "grep"]'),
      h("span", { class: "add" }, '+    ["cat", "grep", "jq"]')
    );
    const comp = h("div", { class: "dbg-ok" }, h("i", {}, "✓"), h("span", {}, "compiled triage.lock.yml"), EVB[7]);
    const cmp = h(
      "div",
      { class: "dbg-cmp" },
      eh(h("small", {}, "AUDIT-DIFF · #1842 → #1851"), 8),
      ...[
        ["bash · jq", "denied", "ran"],
        ["missing tools", "1", "0"],
        ["run", "incomplete", "finished"],
      ].map(([k, a, b]) => h("div", {}, h("span", {}, k), h("s", {}, a), h("b", {}, "→ " + b)))
    );
    const p3 = panel(3, "fix", "front matter · recompile · verify", null, diff, comp, cmp);

    const panels = h("div", { class: "dbg-ps" }, p1, p2, p3);
    const say = h("p", { class: "dbg-say", "aria-live": "polite" }, SAY[0]);
    const el = h(
      "section",
      { class: "slide dbg" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Agents that debug agents · the agentic-workflows MCP server"), h("h2", { class: "dbg-h" }, letters("An agent traces a run "), letters("to its fix", "l-grad"))),
      bar,
      panels,
      say
    );

    const HOLD = 3600,
      START = 1600;
    let step = 0,
      at = 0,
      now = 0,
      auto = true;
    const go = (s, quiet) => {
      step = s;
      at = now;
      [p1, p2, p3].forEach((p, i) => {
        const n = i === 0 ? 1 : i === 1 ? 2 : 4;
        p.classList.toggle("in", s >= n);
        p.classList.toggle("on", s >= n && (i === 0 ? s === 1 : i === 1 ? s === 2 || s === 3 : s >= 4));
      });
      runRows[5].classList.toggle("hot", s >= 1);
      el.classList.toggle("drill", s >= 2);
      evRows.forEach(r => r.classList.toggle("in", s >= 2));
      find.classList.toggle("in", s >= 3);
      diff.classList.toggle("in", s >= 4);
      comp.classList.toggle("in", s >= 4);
      cmp.classList.toggle("in", s >= 5);
      callT.textContent = CALL[s] || "find out why triage run #1842 stopped";
      bar.classList.toggle("idle", !s);
      say.textContent = SAY[s];
      el.classList.toggle("fin", s === N);
      if (quiet) return;
      if (s === N) sfx.notify(false);
      else if (s) sfx.pop(Math.min(12, s * 2));
    };

    return {
      id: "agents-that-debug-agents",
      group: "engineering",
      under: "uas",
      notes:
        "What: Illustrative: synthetic runs, timings and session events. gh aw mcp-server exposes the CLI as MCP tools to any agent (Copilot, Claude, Codex; IDE, terminal or a workflow). logs lists a workflow's runs, audit reads one run's unified session and returns key findings and recommendations (here Tools Not Available, from report_missing_tool), compile recompiles after the fix, and audit-diff compares the failed run with the next one.\nWhy: The agent reads the evidence and proposes the change, so nobody scrolls raw logs; the fix is a one-line front matter edit a person reviews.\nWhen: When a run fails, stops short or costs more than expected; aw-failure-investigator runs the same loop on a schedule.",
      enter(dir) {
        now = 0;
        auto = dir > 0;
        go(dir < 0 ? N : 0, true);
      },
      steps: () => [step, N],
      onNext() {
        auto = false;
        if (step >= N) return false;
        go(step + 1);
        return true;
      },
      onPrev() {
        auto = false;
        if (step <= 0) return false;
        go(step - 1);
        return true;
      },
      tick(t) {
        if (!now) at = t;
        now = t;
        if (auto && step < N && t - at > (step ? HOLD : START)) go(step + 1);
      },
      el,
    };
  },
});
