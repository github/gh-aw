window.CracktroDeck.slide({
  id: "turn-intent-into-value",
  scope: true,
  build: ({ h, letters, resetIndex, sfx, valueIcon }) => {
    // Turn Intent into Value: Turn Intent to Workflows's cards again, on gh-aw's Schema Feature Coverage workflow: a design agent extracts only the phrases that define value from its Markdown and turns them into one deterministic value function, frozen before any results
    resetIndex();
    // the pieces that define value: [chip, colour, how the agent reads it]
    const PIECE = {
      g: ["GOAL", "#3fb950", "100% of schema fields covered"],
      p: ["WHAT COUNTS", "#79c0ff", "every top-level schema field"],
      c: ["HOW TO CHECK", "#d2a8ff", "a field: line in Markdown"],
      d: ["WHAT IT SHIPS", "#e3b341", "pull requests, followed to merge"],
    };
    const ORDER = ["g", "p", "c", "d"];
    // condensed from .github/workflows/schema-feature-coverage.md: [text, colour, piece]
    const MD = [
      [["---", "#656c76"]],
      [
        ["on: ", "#ff7b72"],
        ["weekly", "#a5d6ff"],
      ],
      [["safe-outputs:", "#ff7b72"]],
      [
        ["  ", "#7ee787"],
        ["create-pull-request", "#7ee787", "d"],
        [":", "#7ee787"],
      ],
      [["---", "#656c76"]],
      [
        ["Ensure ", "#f0f6fc"],
        ["100% coverage", "#f0f6fc", "g"],
        [" of schema features.", "#f0f6fc"],
      ],
      [
        ["Every top-level property", "#f0f6fc", "p"],
        [" in the main", "#f0f6fc"],
      ],
      [["JSON schema should appear in at least", "#f0f6fc"]],
      [["one workflow file:", "#f0f6fc"]],
      [
        ["  grep -rl ", "#d1d7e0"],
        ['"^${field}:"', "#a5d6ff", "c"],
        [" …", "#d1d7e0"],
      ],
      [["For each uncovered field, add a demo", "#f0f6fc"]],
      [["and open a pull request.", "#f0f6fc"]],
    ];
    const marks = {};
    const pre = h(
      "pre",
      {},
      MD.flatMap((line, i) => [...line.map(([s, c, k]) => (k ? (marks[k] = h("mark", { class: "tiv-hl", "--c": PIECE[k][1], style: { color: c } }, s)) : h("span", { style: { color: c } }, s))), i < MD.length - 1 ? "\n" : null])
    );
    const md = h("div", { class: "pf-card pf-md tiv-md" }, h("div", { class: "cap" }, "01 · Workflow"), h("div", { class: "file" }, "📄 .github/workflows/schema-feature-coverage.md"), pre);
    const slots = ORDER.map(k => h("div", { class: "tiv-slot", "--c": PIECE[k][1] }, h("em", {}, PIECE[k][0]), h("span", {}, PIECE[k][2])));
    const ai = h(
      "div",
      { class: "pf-card tiv-ai" },
      h("div", { class: "cap" }, "02 · Design agent"),
      h("div", { class: "tiv-who" }, h("div", { class: "tiv-orb" }, valueIcon("copilot")), h("div", {}, h("b", {}, "Value design agent"), h("code", {}, "/add-operational-value"))),
      slots
    );
    // the frozen function the measured slides replay: [text, colour, piece it encodes] runs per line
    const CODE = [
      [["// Schema Feature Coverage · value v1", "#8b949e"]],
      [
        ["export const ", "#ff7b72"],
        ["follows = ", "#e6edf3"],
        ['"create-pull-request"', "#a5d6ff", "d"],
        [";", "#e6edf3"],
      ],
      [
        ["export function ", "#ff7b72"],
        ["value", "#d2a8ff"],
        ["(commit) {", "#e6edf3"],
      ],
      [
        ["  const ", "#ff7b72"],
        ["fields = ", "#e6edf3"],
        ["schemaFields(commit)", "#e6edf3", "p"],
        [";", "#e6edf3"],
      ],
      [
        ["  if ", "#ff7b72"],
        ["(!fields.length) ", "#e6edf3"],
        ["return null", "#ff7b72"],
        ["; ", "#e6edf3"],
        ["// unknown, not 0", "#8b949e"],
      ],
      [
        ["  const ", "#ff7b72"],
        ["docs = workflowMarkdown(commit);", "#e6edf3"],
      ],
      [
        ["  const ", "#ff7b72"],
        ["covered = fields.filter(f =>", "#e6edf3"],
      ],
      [
        ["    ", "#e6edf3"],
        ["docs.hasLine(`${f}:`)", "#e6edf3", "c"],
        [");", "#e6edf3"],
      ],
      [
        ["  return ", "#ff7b72"],
        ["covered.length / fields.length", "#e6edf3", "g"],
        [";", "#e6edf3"],
      ],
      [["}", "#e6edf3"]],
    ];
    const CHARS = CODE.reduce((n, line) => n + line.reduce((m, [s]) => m + s.length, 0) + 1, 0);
    const code = h("pre", {});
    const go = h("div", { class: "tiv-go" }, "🔒 frozen before any results", h("span", {}, "deterministic: same commit, same number"));
    const fn = h("div", { class: "pf-card tiv-fn" }, h("div", { class: "cap" }, "03 · Value function"), h("div", { class: "file" }, "⚙ value function · v1"), code, go);
    const links = [h("div", { class: "pf-link", style: { left: "690px", width: "60px" }, "--a": "#4493f8", "--b": "#ab7df8" }), h("div", { class: "pf-link", style: { left: "1130px", width: "60px" }, "--a": "#ab7df8", "--b": "#56d4dd" })];
    const tags = [
      h("div", { class: "pf-tag", style: { left: "240px" } }, h("em", {}, "Your words"), "the Markdown you already wrote"),
      h("div", { class: "pf-tag", style: { left: "740px", width: "400px" } }, h("em", {}, "Extract what defines value"), "the rest stays behind"),
      h("div", { class: "pf-tag", style: { left: "1280px", width: "440px" } }, h("em", {}, "Frozen first"), "reviewed before any history is replayed"),
    ];
    const ghosts = ORDER.map(k => h("div", { class: "tiv-ghost", "--c": PIECE[k][1] }, marks[k].textContent));
    const el = h(
      "section",
      { class: "slide" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "How we determine value"), h("h2", { class: "pf-h" }, letters("Turn Intent into "), letters("Value", "l-grad"))),
      links,
      tags,
      md,
      ai,
      fn,
      ghosts,
      h("div", { class: "tiv-cap" }, "ILLUSTRATIVE · Markdown condensed from gh-aw's schema-feature-coverage.md · /add-operational-value is a gh cao skill, a research prototype")
    );
    // each piece is highlighted at EXTRACT, leaves 250 ms later and lands in its slot FLY ms after that
    const EXTRACT = [1900, 2700, 3500, 4300],
      FLY = 750,
      TYPE0 = 5700,
      TYPE1 = 8100,
      FROZEN = 8500,
      END = 9100;
    let t0 = 0,
      now = 0,
      quiet = false,
      seen = new Set(),
      typed = -1,
      geo = null;
    // true when cond holds; plays snd the first time, unless the presenter skipped ahead
    const past = (cond, id, snd) => {
      if (cond && !seen.has(id)) {
        seen.add(id);
        if (!quiet && snd) snd();
      }
      return cond;
    };
    const type = k => {
      if (k === typed) return;
      typed = k;
      code.replaceChildren();
      let left = k;
      for (const line of CODE) {
        for (const [s, c, p] of line) {
          if (left <= 0) break;
          const part = s.slice(0, left);
          left -= part.length;
          code.append(p ? h("span", { class: "tiv-tok", "--c": PIECE[p][1], style: { color: c } }, part) : h("span", { style: { color: c } }, part));
        }
        if (left <= 0) break;
        code.append("\n");
        left--;
      }
      if (k > 0 && k < CHARS) code.append(h("span", { class: "pf-caret" }));
    };
    // stage position of a node: offsets ignore the cards' entrance transforms and the stage scale
    const off = n => {
      let x = 0,
        y = 0;
      for (; n && n !== el; n = n.offsetParent) {
        x += n.offsetLeft;
        y += n.offsetTop;
      }
      return [x, y];
    };
    const locate = () => ORDER.map((k, i) => [off(marks[k]), off(slots[i].lastElementChild)]);
    const paint = e => {
      const on = (node, cond) => node.classList.toggle("on", cond);
      on(
        md,
        past(e >= 300, "md", () => sfx.pop(0))
      );
      on(tags[0], e >= 700);
      on(links[0], e >= 1000);
      on(
        ai,
        past(e >= 1200, "ai", () => sfx.pop(2))
      );
      md.classList.toggle("dim", e >= EXTRACT[0]);
      if (e >= EXTRACT[0] + 250 && !geo) geo = locate();
      ORDER.forEach((k, i) => {
        on(
          marks[k],
          past(e >= EXTRACT[i], "m" + i, () => sfx.key())
        );
        const t = (e - EXTRACT[i] - 250) / FLY,
          g = ghosts[i];
        if (!geo || t <= 0 || t >= 1) g.style.opacity = "0";
        else {
          const [[ax, ay], [zx, zy]] = geo[i],
            u = t < 0.5 ? 2 * t * t : 1 - (2 - 2 * t) ** 2 / 2,
            arc = Math.sin(Math.PI * u);
          g.style.opacity = "1";
          g.style.transform = `translate(${(ax + (zx - ax) * u).toFixed(1)}px, ${(ay + (zy - ay) * u - 90 * arc).toFixed(1)}px) scale(${(1 + 0.12 * arc).toFixed(3)})`;
        }
        on(
          slots[i],
          past(e >= EXTRACT[i] + 250 + FLY, "s" + i, () => sfx.pop(3 + i))
        );
      });
      on(tags[1], e >= EXTRACT[0] + 250 + FLY);
      ai.classList.toggle("busy", e >= EXTRACT[3] + 250 + FLY && e < TYPE1);
      ai.classList.toggle("done", e >= TYPE1);
      on(links[1], e >= TYPE0 - 500);
      on(
        fn,
        past(e >= TYPE0 - 300, "fn", () => sfx.pop(6))
      );
      type(Math.round(CHARS * Math.min(1, Math.max(0, (e - TYPE0) / (TYPE1 - TYPE0)))));
      const frozen = past(e >= FROZEN, "frozen", () => sfx.review());
      fn.classList.toggle("frozen", frozen);
      on(go, frozen);
      on(tags[2], frozen);
    };
    return {
      group: "engineering",
      evidence: {
        kind: "pull",
        title: "The real workflow's deterministic check",
        file: "PR #63949 · [schema-coverage] feat: add schema coverage demos for uncovered fields",
        outcome: "Merged",
        first: 5,
        lines: [
          "**Why**: The schema feature coverage checker found uncovered fields that did not appear in existing workflows or schema demos.",
          "",
          "**What**: Adds one demo per uncovered field:",
          "- `schema-demos/schema-demo-excluded-env.md`",
          "- `schema-demos/schema-demo-intent.md`",
          "- `schema-demos/schema-demo-plugins.md`",
          "- `schema-demos/schema-demo-runner.md`",
          "- `schema-demos/schema-demo-threat-detection-suppress.md`",
        ],
        mark: [5],
        note: "Schema Feature Coverage Checker opened this pull request; a maintainer merged it.",
        href: "https://github.com/github/gh-aw/pull/63949",
        source: {
          kind: "yaml",
          file: ".github/workflows/schema-feature-coverage.md",
          first: 54,
          lines: [
            "## Step 1: Extract All Schema Fields (Deterministic)",
            "",
            "Run this exact command to obtain the complete sorted list of top-level properties:",
            "",
            "```bash",
            "jq -r '.properties | keys[]' pkg/parser/schemas/main_workflow_schema.json | sort",
            "```",
          ],
          mark: [54, 59],
          note: "The workflow itself spells out the deterministic field list that defines what counts toward 100% schema coverage.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/schema-feature-coverage.md?plain=1#L54-L60",
        },
      },
      experimental: "operational value",
      key: "value",
      notes:
        "What: An illustrative, condensed run on gh-aw's real Schema Feature Coverage workflow. The add-operational-value skill from gh cao, a research prototype, keeps only what defines value: the goal (100 percent coverage), the population (top-level schema properties), the check and the output (pull requests, followed to merge).\nWhy: The result is a deterministic value function: same commit, same number. An empty population counts as unknown, not zero, and the function is frozen before any results are seen.\nWhen: Define value this way before you measure outcomes.",
      enter() {
        t0 = 0;
        quiet = false;
        seen = new Set();
        geo = null;
        el.classList.add("tiv-now");
        paint(0);
        void el.offsetWidth;
        el.classList.remove("tiv-now");
      },
      steps: () => [!t0 || now - t0 >= END ? 1 : 0, 1],
      onNext() {
        if (!t0 || now - t0 >= END) return false;
        t0 = now - END;
        quiet = true;
        paint(END);
        quiet = false;
        return true;
      },
      tick(t) {
        if (!t0) t0 = t;
        now = t;
        paint(t - t0);
      },
      el,
    };
  },
});
