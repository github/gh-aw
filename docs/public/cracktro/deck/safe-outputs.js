window.CracktroDeck.slide({
  id: "safe-outputs",
  scope: true,
  build: ({ OCTI, agAvatar, agFg, deckChildren, h, letters, resetIndex, sfx, slideEngines, svgElement }) => {
    // Safe outputs: the boxed agent can't create an issue, so it proposes create-issue; threat detection scans it; a separate job writes it
    const AG = slideEngines[2];
    resetIndex();
    const BX = [0, 490, 980];
    const CMD = 'gh issue create -t "Flaky test"';
    const typed = h("span", { class: "cur" });
    const status = h("span", { class: "st" }, "proposed");
    const card = h(
      "div",
      { class: "so-card" },
      h("div", { class: "so-beam" }),
      h("div", { class: "t" }, h("span", { class: "so-ico", "data-ico": "issue", "data-fill": "#f0f6fc" }), h("span", {}, h("span", { class: "pfx" }, "[flaky] "), "Flaky test in cart")),
      h("div", { class: "lb" }, h("span", {}, "bug"), h("span", {}, "agentic")),
      status
    );
    const checks = ["Prompt injection", "Secret leaks", "Malicious links", "Harmful code"].map(x => h("li", {}, x));
    const boxes = [
      h(
        "div",
        { class: "so-box so-b0", "--c": "#a371f7", "--i": 0, style: { left: `${BX[0]}px`, borderStyle: "dashed", borderWidth: "3px" } },
        h("div", { class: "so-cage" }),
        h(
          "div",
          { class: "so-shake" },
          h("i", {}, "01 · AGENT · SANDBOXED"),
          h("h3", {}, "Agent job"),
          h("div", { class: "so-who" }, h("span", { class: "so-av", style: agAvatar(AG) }, h("span", { class: "so-ico", "data-ico": AG, "data-fill": agFg(AG) })), "Agent", h("span", { class: "so-perm" }, "🔒 read-only")),
          h("div", { class: "so-term" }, h("div", {}, "$ ", typed), h("div", { class: "l2" }, "✕ 403 · token is read-only"), h("div", { class: "l3" }, "→ safe output: create_issue"))
        )
      ),
      h(
        "div",
        { class: "so-box so-b1", "--c": "#8b949e", "--i": 1, style: { left: `${BX[1]}px` } },
        h("i", {}, "02 · DETECT · ISOLATED"),
        h("h3", {}, "Threat detection"),
        h("div", { class: "so-who" }, h("span", { class: "so-av det" }, h("span", { class: "so-ico", "data-ico": AG })), "Detection agent", h("span", { class: "so-perm" }, "no tools")),
        h("ul", { class: "so-checks" }, checks)
      ),
      h(
        "div",
        { class: "so-box so-b2", "--c": "#4493f8", "--i": 2, style: { left: `${BX[2]}px` } },
        h("i", {}, "03 · WRITE · SCOPED"),
        h("h3", {}, "Safe output job"),
        h("div", { class: "so-note" }, "Holds ", h("code", {}, "issues: write"), ", applies only declared outputs")
      ),
    ];
    // [phase class, ms into the cycle]
    const P = [
      ["p-type", 600],
      ["p-deny", 2000],
      ["p-safe", 3100],
      ["p-to1", 4100],
      ["p-scan", 5100],
      ["p-pass", 7300],
      ["p-to2", 8100],
      ["p-run", 9100],
      ["p-done", 10600],
    ];
    const at = Object.fromEntries(P),
      CYC = 14000,
      CHECK0 = 5500,
      CHECKDT = 420;
    // [indent, key, value, note, row class]: real safe-outputs options from the workflow schema
    const YAML = [
      [0, "safe-outputs", "", "declared writes only"],
      [1, "create-issue", "", "a typed tool, not a token", "y-ci"],
      [2, "title-prefix", '"[flaky] "', "job prepends it", "y-ap"],
      [2, "labels", "[bug, agentic]", "job attaches them", "y-ap"],
      [2, "max", "3", "≤ 3 issues per run", "y-ap"],
      [2, "close-older-issues", "true", "retires stale ones"],
      [1, "add-comment", "", "another declared type"],
      [2, "target", "triggering", "this issue or PR only"],
      [2, "hide-older-comments", "true", "minimizes old ones"],
    ];
    const yaml = h(
      "div",
      { class: "so-y" },
      h("div", { class: "cm-h" }, h("b", {}, "triage.md"), "FRONT MATTER"),
      YAML.map(([n, k, v, note, cls]) => h("div", { class: `so-yr ${cls || ""}` }, h("code", {}, "  ".repeat(n), h("b", {}, k), ":", v ? ` ${v}` : ""), h("span", {}, note)))
    );
    const el = h(
      "section",
      { class: "slide so" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Agents propose, jobs write"), h("h2", {}, letters("Safe "), letters("outputs", "l-grad"))),
      yaml,
      h(
        "div",
        { class: "so-flow" },
        boxes,
        [0, 1].map(i => h("div", { class: "so-arrow", "--i": i, style: { left: `${BX[i] + 420}px` } }, "→")),
        [0, 1].map(i => h("div", { class: "so-call", "--i": i, style: { left: `${BX[i] + 420}px` } }, i ? "verdict" : "create-issue")),
        card
      )
    );
    let t0 = 0,
      cyc = -1,
      seen = new Set(),
      nTyped = -1,
      iconsDrawn = false;
    const place = (i, instant) => {
      if (instant) card.style.transition = "none";
      card.style.left = `${BX[i] + 20}px`;
      if (instant) {
        void card.offsetWidth;
        card.style.transition = "";
      }
    };
    const fire = (name, fn) => {
      if (seen.has(name)) return;
      seen.add(name);
      fn();
    };
    return {
      key: "safe-outputs",
      group: "security",
      evidence: {
        kind: "issue",
        title: "Real safe-outputs: declared writes, with limits",
        file: "Issue #67839 · [refactor] pkg/workqueue: 2 duplicate helpers + 1 outlier file",
        outcome: "Fixed by Copilot · PR #67992 merged",
        first: 18,
        lines: [
          "28 files inspected, grouped by sub-feature:",
          "- **Codec/serialization**: `codec.go` (Parse, Serialize, Canonical, ValidateCommit, ...)",
          "- **Settings parsing**: `settings.go`, `settings_parse.go`, `settings_issues.go`",
          "- **Policy/validation**: `policy.go`, `request.go`, `graph.go`, `resource_scope.go`",
          "- **Delivery**: `delivery.go`, `delivery_contract.go`, `delivery_host.go`",
          "- **Provisioning**: `provisioning.go`, `provisioning_deployment.go`",
          "- **Lifecycle/replay**: `lifecycle.go`, `replay.go`, `selection.go`, `checkpoint.go`, `compaction.go`",
          "- **Branch/identity/evidence**: `branch.go`, `identity.go`, `evidence.go`, `issues.go`, `dependencies.go`",
        ],
        mark: [19],
        note: "Semantic Function Refactoring opened this issue; Copilot fixed it in a merged pull request (#67992).",
        href: "https://github.com/github/gh-aw/issues/67839",
        source: {
          kind: "yaml",
          file: ".github/workflows/semantic-function-refactor.md",
          first: 25,
          lines: [
            "safe-outputs:",
            "  close-issue:",
            '    required-title-prefix: "[refactor] "',
            '    target: "*"',
            "    max: 10",
            "  create-issue:",
            "    expires: 2d",
            '    title-prefix: "[refactor] "',
            "    labels: [refactoring, code-quality, automated-analysis, scooby-snack]",
            "    max: 1",
          ],
          mark: [27, 28, 29, 32, 33, 34],
          note: "Each write the agent may propose is declared here, with its max, labels, title-prefix and target; nothing else is applied.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/semantic-function-refactor.md?plain=1#L25-L34",
        },
      },
      notes:
        "What: An illustrative run with a synthetic issue. Front matter declares safe-outputs: create-issue with title-prefix, labels and max: 3, plus add-comment limited by target: triggering. The read-only agent's direct write is refused, so it proposes the issue through the typed create_issue tool. An isolated threat-detection job with no tools checks the proposal; only on a clean verdict does a separate job with issues: write create it, adding the declared prefix and labels.\nWhy: Model output never mutates the repository directly; the YAML, not the prompt, fixes which types, how many (max), where (target) and what extras (labels, title-prefix) a run may write. Options such as close-older-issues and hide-older-comments keep reruns tidy.\nWhen: Declare a safe output for every repository write an agent needs: issues, comments, pull requests, labels. Start with low max values and widen them deliberately.",
      enter() {
        if (!iconsDrawn) {
          iconsDrawn = true;
          el.querySelectorAll(".so-ico").forEach(s => {
            s.replaceChildren(...deckChildren(svgElement("svg", { viewBox: "0 0 24 24", fill: String(s.dataset.fill || "#f0f6fc") }, ...deckChildren(OCTI[s.dataset.ico].map(d => svgElement("path", { d: String(d) }))))));
          });
        }
        t0 = 0;
        cyc = -1;
      },
      tick(t) {
        if (!t0) t0 = t;
        const e = t - t0,
          c = Math.floor(e / CYC),
          u = e % CYC;
        if (c !== cyc) {
          cyc = c;
          seen = new Set();
          nTyped = -1;
          P.forEach(([cls]) => el.classList.remove(cls));
          checks.forEach(li => li.classList.remove("ok"));
          boxes.forEach(b => b.classList.remove("hot"));
          status.textContent = "proposed";
          place(0, true);
        }
        for (const [cls, ms] of P) el.classList.toggle(cls, u >= ms);
        const n = Math.max(0, Math.min(CMD.length, Math.floor(((u - at["p-type"]) / (at["p-deny"] - at["p-type"] - 200)) * CMD.length)));
        if (n !== nTyped) {
          if (n > nTyped && nTyped >= 0 && u >= at["p-type"]) sfx.key(0.7);
          nTyped = n;
          typed.textContent = CMD.slice(0, n);
        }
        boxes[0].classList.toggle("hot", u >= at["p-type"] && u < at["p-to1"]);
        boxes[1].classList.toggle("hot", u >= at["p-to1"] && u < at["p-to2"]);
        boxes[2].classList.toggle("hot", u >= at["p-to2"]);
        card.classList.toggle("moving", (u >= at["p-to1"] && u < at["p-to1"] + 900) || (u >= at["p-to2"] && u < at["p-to2"] + 900));
        if (u >= at["p-deny"]) fire("deny", () => sfx.step(-1));
        if (u >= at["p-safe"]) fire("safe", () => sfx.pop(2));
        if (u >= at["p-to1"])
          fire("to1", () => {
            place(1);
            sfx.pop(3);
          });
        if (u >= at["p-scan"]) fire("scan", () => (status.textContent = "scanning…"));
        checks.forEach((li, i) => {
          if (u >= CHECK0 + i * CHECKDT)
            fire("c" + i, () => {
              li.classList.add("ok");
              sfx.pop(4 + i);
            });
        });
        if (u >= at["p-pass"])
          fire("pass", () => {
            status.textContent = "✓ no threats";
            sfx.review();
          });
        if (u >= at["p-to2"])
          fire("to2", () => {
            place(2);
            sfx.pop(5);
          });
        if (u >= at["p-run"]) fire("run", () => sfx.compile());
        if (u >= at["p-done"])
          fire("done", () => {
            status.textContent = "● open · #42";
            sfx.notify(false);
          });
      },
      el,
    };
  },
});
