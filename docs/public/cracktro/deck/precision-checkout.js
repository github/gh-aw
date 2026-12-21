window.CracktroDeck.slide({
  id: "precision-checkout",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Precision checkout: a synthetic monorepo narrowed step by step with fetch-depth, sparse-checkout, ref/fetch and a second path; metrics are simulated; ends with the sparse and shallow caveats
    resetIndex();
    // [path, files, tag, in sparse patterns]; the counts are synthetic
    const ROWS = [
      ["./ (root files)", 14, "", true],
      [".github/", 42, "", true],
      ["assets/", 4000, "LFS pointers", false],
      ["docs/", 6100, "", false],
      ["infra/", 2600, "", false],
      ["packages/api/", 1810, "", true],
      ["packages/billing/", 3300, "", false],
      ["packages/mobile/", 7100, "", false],
      ["packages/search/", 2900, "", false],
      ["packages/shared/", 640, "", true],
      ["packages/web/", 9400, "", false],
      ["services/ingest/", 4200, "", false],
      ["services/worker/", 3800, "", false],
      ["tools/", 2300, "", false],
      ["vendor/", 0, "submodule off", false],
    ];
    const X2 = ["libs/config/policies/", 60, "2nd repo"];
    const fmt = n => window.CracktroMeasurements.format({ value: n });
    const row = ([p, c, t], cls = "") => h("div", { class: `pck-row ${cls}` }, h("span", { class: "p" }, p), t ? h("span", { class: "t" }, t) : null, h("span", { class: "c" }, c ? fmt(c) : "—"), h("span", { class: "m" }));
    const rows = ROWS.map(r => row(r));
    const x2 = row(X2, "x2 in");
    const count = h("b", {});
    const tree = h("div", { class: "pck-tree", "--i": 0, role: "group", "aria-label": "Synthetic monorepo tree" }, h("i", {}, "MONOREPO · SYNTHETIC"), h("div", { class: "n" }, count, " files in the working tree"), rows, x2);

    // Git history: HEAD lane (x 70) branched from main (x 210) at the merge base
    const NS = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(NS, "svg");
    svg.setAttribute("viewBox", "0 0 296 488");
    svg.setAttribute("aria-hidden", "true");
    svg.replaceChildren(
      ...deckChildren([
        [
          [
            svgElement("path", { class: "ln", d: "M210 60V440M70 60V180C70 230 210 210 210 262" }),
            [svgElement("text", { class: "hd", x: "70", y: "22", "text-anchor": "middle" }, "HEAD"), svgElement("text", { x: "210", y: "22", "text-anchor": "middle" }, "main")],
          ],
          [svgElement("line", { class: "bd", x1: "20", y1: "92", x2: "276", y2: "92" }), svgElement("text", { class: "bdl", x: "140", y: "114", "text-anchor": "middle" }, "depth 1")],
        ],
        svgElement("text", { class: "bdl mb", x: "140", y: "300", "text-anchor": "middle" }, "merge-base ✕"),
      ])
    );
    const dot = (x, y, cls) => {
      const c = document.createElementNS(NS, "circle");
      c.setAttribute("cx", x);
      c.setAttribute("cy", y);
      c.setAttribute("r", 11);
      c.setAttribute("class", cls);
      svg.append(c);
      return c;
    };
    const headTip = dot(70, 60, "a"),
      headOld = [120, 180].map(y => dot(70, y, "a")),
      mainTip = dot(210, 60, "b"),
      mainOld = [130, 200, 262, 320, 380, 440].map(y => dot(210, y, "b"));
    const headLbl = svg.querySelector(".hd"),
      bound = svg.querySelectorAll(".bd, .bdl:not(.mb)"),
      mbLbl = svg.querySelector(".mb");
    const hist = h("div", { class: "pck-hist", "--i": 1, role: "img", "aria-label": "Git history: fetched versus not fetched commits" }, h("i", {}, "GIT HISTORY"), svg, h("div", { class: "lg" }, h("b", {}, "●"), " fetched  ○ not fetched"));

    // checkout: YAML per step; "+" marks a line new at that step
    const SPARSE = ["    sparse-checkout: |", "      .github/", "      packages/api/", "      packages/shared/"];
    const YAML = [
      ["checkout:", "+  - fetch-depth: 0        # every commit"],
      ["checkout:", "+  - fetch-depth: 1        # tip only, the default"],
      ["checkout:", "  - fetch-depth: 1", ...SPARSE.map(l => "+" + l)],
      ["checkout:", "+  - ref: release/v2       # branch, tag or SHA", "    fetch-depth: 1", '+    fetch: ["main"]      # same depth', ...SPARSE],
      [
        "checkout:",
        "  - ref: release/v2",
        "    fetch-depth: 1",
        '    fetch: ["main"]',
        ...SPARSE,
        "+  - repository: acme/platform-config",
        "+    path: libs/config",
        "+    sparse-checkout: |",
        "+      policies/",
        "+    github-token: ${{ secrets.CROSS_REPO_PAT }}",
      ],
    ];
    const hl = line => {
      const isNew = line[0] === "+",
        s = isNew ? line.slice(1) : line,
        [code, cm] = s.split(/(?=#)/),
        m = code.match(/^(\s*(?:- )?)([\w-]+:)(.*)$/);
      if (s === "---") return h("span", { class: "fm" }, s);
      return h("span", { class: isNew ? "new" : "" }, m ? [m[1], h("b", { class: "k" }, m[2]), m[3]] : code, cm ? h("b", { class: "cm" }, cm) : null);
    };
    const code = h("pre", { class: "pck-code" });
    const NOTES = [
      [h("b", {}, "Full clone."), " ", h("code", {}, "fetch-depth: 0"), " fetches every commit of every branch and puts all 48k files in front of the agent."],
      [h("b", {}, "Shallow."), " ", h("code", {}, "fetch-depth: 1"), ", the default, fetches only the tip commit: far fewer bytes, but history stops at the boundary."],
      [h("b", {}, "Sparse."), " Patterns narrow the working tree, not the download. gh-aw keeps full blobs, no blobless partial clone, because the agent has no credentials for lazy fetches."],
      [h("b", {}, "Refs."), " ", h("code", {}, "ref"), " picks the branch, tag or SHA; ", h("code", {}, "fetch"), " adds refs now, at the same depth, because the agent cannot fetch later."],
      [
        h("b", {}, "Paths."),
        " A second entry clones another repo into its own ",
        h("code", {}, "path"),
        ". Submodules and LFS stay off unless set; see also ",
        h("code", {}, "current"),
        ", ",
        h("code", {}, "github-app"),
        ", ",
        h("code", {}, "checkout: false"),
        ".",
      ],
      "",
    ];
    const note = h("div", { class: "pck-note", "aria-live": "polite" });
    const cav = h(
      "div",
      { class: "pck-cav" },
      h(
        "div",
        {},
        h("b", {}, "Sparse is not a security boundary"),
        "Excluded files are still objects in ",
        h("code", {}, ".git"),
        "; any process can read them with ",
        h("code", {}, "git show"),
        ". Limit access with permissions and safe outputs."
      ),
      h(
        "div",
        {},
        h("b", {}, "Shallow history changes Git"),
        h("code", {}, "log"),
        ", ",
        h("code", {}, "blame"),
        " and ",
        h("code", {}, "merge-base"),
        " stop at the boundary, and the agent cannot unshallow. Need full diffs or push-to-pull-request-branch? Use ",
        h("code", {}, "fetch-depth: 0"),
        "."
      )
    );
    const STEPS = ["Full clone", "Shallow", "Sparse", "Refs", "Paths", "Caveats"];
    const tabs = STEPS.map((name, i) =>
      h("button", { type: "button", "aria-pressed": "false", "aria-keyshortcuts": "Space Backspace", title: `${name} (Space/Backspace step through)`, onclick: () => i !== step && (set(i), sfx.step()) }, `${i + 1} ${name.split(" ")[0]}`)
    );
    const yaml = h("div", { class: "pck-yaml", "--i": 2 }, h("i", {}, "WORKFLOW FRONTMATTER"), h("div", { class: "pck-tabs", role: "group", "aria-label": "Checkout steps" }, tabs), code, note, cav);

    // simulated metrics per step: checkout seconds, transferred MB, workspace MB (working tree + .git)
    const SIM = [
      [96, 2100, 3400],
      [31, 610, 1750],
      [27, 610, 720],
      [29, 660, 760],
      [33, 690, 790],
      [33, 690, 790],
    ];
    const ALL = ROWS.reduce((a, r) => a + r[1], 0),
      SPARSE_N = ROWS.reduce((a, r) => a + (r[3] ? r[1] : 0), 0),
      FILES = [ALL, ALL, SPARSE_N, SPARSE_N, SPARSE_N + X2[1], SPARSE_N + X2[1]];
    const mb = v => (v >= 1000 ? `${(v / 1000).toFixed(1)} GB` : `${v} MB`);
    const METRICS = [
      ["checkout time", i => `${SIM[i][0]} s`, i => SIM[i][0] / SIM[0][0]],
      ["transferred", i => mb(SIM[i][1]), i => SIM[i][1] / SIM[0][1]],
      ["workspace size", i => mb(SIM[i][2]), i => SIM[i][2] / SIM[0][2]],
      ["agent context", i => `${fmt(FILES[i])} files`, i => FILES[i] / ALL],
    ].map(([name, val, frac]) => {
      const v = h("b", {}),
        bar = h("s", {}),
        f = h("div", { class: "f" });
      return { el: h("div", { class: "pck-m" }, h("div", { class: "h" }, h("span", {}, name), v), h("div", { class: "bar" }, bar), f), v, bar, f, val, frac };
    });
    const met = h(
      "div",
      { class: "pck-met", "--i": 3, "aria-live": "polite" },
      h("i", {}, "SIMULATED · NOT MEASURED"),
      METRICS.map(m => m.el)
    );

    const el = h(
      "section",
      { class: "slide pck" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Fetch what the task needs · nothing more"), h("h2", {}, letters("Precision "), letters("checkout", "l-grad"))),
      tree,
      hist,
      yaml,
      met
    );
    let step = 0;
    const set = i => {
      step = i;
      const sparse = i >= 2,
        refs = i >= 3;
      tabs.forEach((b, j) => b.setAttribute("aria-pressed", String(j === i)));
      code.replaceChildren(...["---", ...YAML[Math.min(i, 4)], "---"].map(hl));
      note.replaceChildren(...deckChildren(NOTES[i]));
      el.classList.toggle("cav", i === 5);
      count.textContent = fmt(FILES[i]);
      rows.forEach((r, j) => {
        const inc = ROWS[j][3];
        r.classList.toggle("in", sparse && inc);
        r.classList.toggle("out", sparse && !inc);
        r.querySelector(".m").textContent = sparse ? (inc ? "in" : "out") : "";
      });
      x2.classList.toggle("on", i >= 4);
      x2.querySelector(".m").textContent = "in";
      headLbl.textContent = refs ? "release/v2" : "HEAD";
      headTip.classList.remove("gone");
      [...headOld, ...mainOld].forEach(c => c.classList.toggle("gone", i >= 1));
      mainTip.classList.toggle("gone", i >= 1 && !refs);
      bound.forEach(b => b.classList.toggle("on", i >= 1));
      mbLbl.classList.toggle("on", i === 5);
      METRICS.forEach(m => {
        const fr = m.frac(i);
        m.v.textContent = m.val(i);
        m.bar.style.transform = `scaleX(${Math.max(fr, 0.01)})`;
        m.f.textContent = i ? `${Math.round(fr * 100)}% of full clone` : "full clone baseline";
      });
    };
    set(0);
    return {
      group: "engineering",
      evidence: {
        kind: "yaml",
        title: "A real sparse checkout",
        file: ".github/workflows/pr-sous-chef.md",
        first: 31,
        lines: ["checkout:", "  sparse-checkout: |", "    scripts", "    actions", "    .github/scripts"],
        mark: [31, 32],
        note: "Only the scripts, actions and .github/scripts directories are checked out for this agent.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/pr-sous-chef.md?plain=1#L31-L35",
      },
      under: "index",
      id: "precision-checkout",
      notes:
        "What: An illustrative monorepo with synthetic file counts and simulated timings, narrowed one Space at a time: fetch-depth, sparse-checkout patterns, ref plus fetch, then a second repository at its own path.\nWhy: Every extra file and commit costs checkout time and agent context. gh-aw keeps full blobs, since the agent has no credentials to fetch later.\nWhen: Use it for large repos. Sparse checkout is not a security boundary, and shallow history limits log, blame and merge-base.",
      enter(dir) {
        set(dir < 0 ? STEPS.length - 1 : 0);
      },
      steps: () => [step, STEPS.length - 1],
      onNext() {
        if (step < STEPS.length - 1) {
          set(step + 1);
          sfx.step();
          return true;
        }
        return false;
      },
      onPrev() {
        if (step > 0) {
          set(step - 1);
          sfx.step(-1);
          return true;
        }
        return false;
      },
      el,
    };
  },
});
