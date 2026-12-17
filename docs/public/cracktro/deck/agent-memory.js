window.CracktroDeck.slide({
  id: "agent-memory",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // Agent memory: pick a store by how long state must live: cache-memory (Actions cache, evicted after 7 idle days), comment-memory (a managed comment on one issue or PR) or repo-memory (a git branch with no expiry); in every store the agent edits a local copy and a separate step saves it after the run
    resetIndex();
    const SAY = [
      "Every run starts empty: when the job ends, its workspace is gone.",
      "cache-memory keeps scratch state in the Actions cache until it sits idle for seven days.",
      "comment-memory keeps notes in one managed comment, beside the issue or pull request they are about.",
      "repo-memory commits files to a git branch: no expiry, full history, readable by other workflows.",
      "Same contract everywhere: the agent edits a local copy, and a separate step saves it after the run.",
    ];
    const N = SAY.length - 1;
    // [name, bar label, bar width %, tail class, store, scope, good for, saved by, front matter]
    const STORES = [
      ["cache-memory", "evicted after 7 idle days", 50, "fade", "GitHub Actions cache", "one workflow · per branch", "scratch, API caches, todo lists", "cache save step, after the run", ["cache-memory: true"]],
      ["comment-memory", "lives on the issue or PR", 75, "", "a managed issue or PR comment", "one issue or pull request", "review history, follow-ups", "comment_memory safe output", ["comment-memory:", "  target: triggering"]],
      ["repo-memory", "no expiry · git history", 100, "far", "git branch memory/<id>", "any workflow naming the branch", "metrics, trends, long-lived notes", "push_repo_memory job", ["repo-memory:", "  branch-name: memory/metrics"]],
    ];
    const bar = (name, label, w, tail, cls) => h("div", { class: "mlt-row " + cls }, h("b", {}, name), h("div", { class: "mlt-track" }, h("div", { class: "mlt-bar " + tail, style: { width: w + "%" } }, h("span", {}, label))));
    const none = bar("no memory", "ends with the run", 25, "", "base in");
    const bars = STORES.map(([n, l, w, tail]) => bar(n, l, w, tail, ""));
    const chart = h(
      "div",
      { class: "mlt-chart" },
      h("div", { class: "mlt-ax" }, h("span", {}, "HOW LONG STATE SURVIVES"), h("span", {}, "one run"), h("span", {}, "days"), h("span", {}, "the thread"), h("span", {}, "forever →")),
      none,
      bars
    );
    const field = (k, v) => h("div", { class: "mlt-f" }, h("small", {}, k), h("span", {}, v));
    const saved = STORES.map(s => field("SAVED BY", s[7]));
    const cards = STORES.map(([n, , , , store, scope, good, , fm], i) =>
      h("div", { class: "mlt-card" }, h("div", { class: "mlt-ch" }, h("b", {}, n), h("small", {}, store)), field("SCOPE", scope), field("GOOD FOR", good), saved[i], h("pre", { class: "mlt-fm" }, ...fm.map(x => h("span", {}, x))))
    );
    const contract = h(
      "div",
      { class: "mlt-k" },
      h("span", {}, h("i", {}, "↓"), "restored before the agent starts"),
      h("span", {}, h("i", {}, "✎"), "the agent edits a local copy, with no write token"),
      h("span", {}, h("i", {}, "↑"), "saved by a separate step after the run"),
      h("span", { class: "nx" }, "queryable history → ledger, next")
    );
    const say = h("p", { class: "mlt-say", "aria-live": "polite" }, SAY[0]);
    const el = h(
      "section",
      { class: "slide mlt" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Agent memory · cache, comment and repo memory"), h("h2", { class: "mlt-h" }, letters("Pick memory by "), letters("lifetime", "l-grad"))),
      chart,
      h("div", { class: "mlt-cards" }, cards),
      contract,
      say
    );

    const HOLD = 3400,
      START = 1600;
    let step = 0,
      at = 0,
      now = 0,
      auto = true;
    const go = (s, quiet) => {
      step = s;
      at = now;
      bars.forEach((b, i) => {
        b.classList.toggle("in", s > i);
        b.classList.toggle("on", s === i + 1);
      });
      cards.forEach((c, i) => {
        c.classList.toggle("in", s > i);
        c.classList.toggle("on", s === i + 1);
      });
      saved.forEach(x => x.classList.toggle("hot", s === N));
      contract.classList.toggle("in", s === N);
      none.classList.toggle("on", s === 0);
      say.textContent = SAY[s];
      el.classList.toggle("fin", s === N);
      if (quiet) return;
      if (s === N) sfx.notify(false);
      else if (s) sfx.pop(Math.min(12, s * 3));
    };

    return {
      id: "agent-memory",
      group: "engineering",
      key: "memory",
      evidence: {
        kind: "yaml",
        title: "Real cache and repository memory",
        file: ".github/workflows/firewall-escape.md",
        first: 59,
        lines: [
          "  cache-memory: true",
          "  repo-memory:",
          "    branch-name: memory/firewall-escape",
          '    description: "Persistent storage for firewall escape attempt history and strategies"',
          "    max-file-size: 524288  # 512KB",
          "    max-file-count: 50",
        ],
        mark: [59, 60, 61],
        note: "cache-memory and repo-memory are restored read-only before the agent starts; trusted jobs persist them afterwards, repo-memory on its own branch.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/firewall-escape.md?plain=1#L59-L64",
      },
      notes:
        "What: Illustrative: the lifetime axis is ordinal, not to scale. Three stores in tools: cache-memory uses the GitHub Actions cache (workflow-scoped key, branch-scoped restore, evicted after 7 idle days, 10 GB per repository); comment-memory keeps files in one managed comment on the triggering issue or pull request and syncs them back through the comment_memory safe output; repo-memory commits files to a memory/<id> branch with no expiry, pushed by the push_repo_memory job; cache saves run after the agent (in the update_cache_memory job when threat detection is on). The agent edits a local copy; it never holds a write token for the store.\nWhy: Agents start every run empty; choose the store by how long state must live and who else must read it. Restored memory is untrusted data, never instructions.\nWhen: cache for scratch and resumable progress, comment-memory for context beside one thread, repo-memory for metrics and history other workflows share. Queryable, append-only history is a ledger (next slide).",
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
