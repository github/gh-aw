window.CracktroDeck.slide({
  id: "deliver-accept-attribute",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement, valueIcon }) => {
    // Deliver · Accept · Attribute: one Schema Feature Coverage pull request on its GitHub timeline, from delivery and a person's merge, through daily windows around the merge and files that stayed, to +5 attributed fields
    resetIndex();
    // measured: refresh/from-delivery-to-value.mjs (window "Sep 28"), the pull request itself and gh aw audit --adoption; times UTC
    const CASE = {
      title: "[schema-coverage] feat: add schema coverage demos for uncovered fields",
      labels: ["automation", "schema-coverage"],
      diff: [150, 0, 5],
      delivered: "2026-09-28T07:08",
      accepted: "2026-09-28T16:37",
      parent: [63, 68],
      // daily at the merge time: 7 before, then day 0 (the merge commit) to day 6
      samples: [
        [63, 68],
        [63, 68],
        [63, 68],
        [63, 68],
        [63, 68],
        [63, 68],
        [63, 68],
        [68, 68],
        [68, 68],
        [68, 68],
        [68, 68],
        [68, 69],
        [69, 69],
        [69, 69],
      ],
      // first-parent commits on main to the window end, files of the merge, files touched
      survival: [257, 5, 0],
      through: "2026-10-05T16:37",
    };
    const NS = "http://www.w3.org/2000/svg",
      day = s => `${new Date(s + "Z").getUTCDate()} ${new Date(s + "Z").toLocaleDateString("en", { month: "short", timeZone: "UTC" })}`,
      gain = CASE.samples[7][0] - CASE.parent[0],
      missing = ([c, n]) => n - c;
    const badge = h("span", { class: "vg-badge" }),
      sub = h("span", {});
    const pr = h(
      "div",
      { class: "vg-card daa-pr", "--i": 0 },
      h("h3", {}, CASE.title),
      h(
        "p",
        {},
        badge,
        sub,
        CASE.labels.map(l => h("span", { class: "vg-lbl" }, l)),
        h("span", { class: "vg-diff" }, h("b", { class: "add" }, `+${CASE.diff[0]}`), " ", h("b", { class: "del" }, `−${CASE.diff[1]}`), ` · ${CASE.diff[2]} files`)
      )
    );
    const mona = document.createElementNS(NS, "svg");
    mona.setAttribute("viewBox", "0 0 46 46");
    mona.setAttribute("class", "av");
    mona.replaceChildren(...deckChildren(svgElement("image", { href: "assets/avatars/mona.jpg", width: "46", height: "46" })));
    // [dot class, icon, what happened, step, step colour, detail]
    const EV = [
      ["open", valueIcon("pr"), `github-actions[bot] opened it · ${day(CASE.delivered)}, ${CASE.delivered.slice(11)}`, "Delivered", "#3fb950", `${CASE.diff[2]} demo files for uncovered fields`],
      ["merged", mona, `mona merged it · ${CASE.accepted.slice(11)}`, "Accepted", "#d2a8ff", "a person's decision, in gh-aw's native record"],
      ["", valueIcon("calendar"), "Two windows open at the merge", "Measured", "#79c0ff", "7 days before and 7 days after, once a day"],
      ["ok", valueIcon("shield"), `Its ${CASE.survival[1]} files stayed untouched`, "Kept", "#79c0ff", `${CASE.survival[0]} commits to main, through ${day(CASE.through)}`],
      ["gold", "✦", `+${gain} fields attributed`, "Value", "#e3b341", `${CASE.parent.join("/")} → ${CASE.samples[7].join("/")} covered at the merge`],
    ];
    const evs = EV.map(([k, icon, b, step, c, s]) => h("div", { class: "vg-ev", "--c": c }, h("div", { class: "vg-dot " + k }, icon), h("div", {}, h("b", {}, b), h("span", {}, h("strong", {}, step), " · ", s))));
    const sq = CASE.samples.map(v => h("div", { class: "daa-sq " + (missing(v) ? "miss" : "full") }, String(missing(v))));
    const mg = h("div", { class: "daa-mg" }),
      wins = [h("span", {}, "7 days before"), h("span", {}, "7 days after")];
    const SPARK = [
      [-260, -70],
      [-200, -120],
      [-90, -140],
      [40, -150],
      [170, -130],
      [270, -80],
      [290, 20],
      [-280, 30],
      [-150, 90],
      [150, 95],
    ];
    const tada = h(
      "div",
      { class: "daa-tada" },
      h("i", {}, "ATTRIBUTED VALUE"),
      h("b", {}, `+${gain} fields`),
      h("span", {}, "earned by this pull request · event-aligned, not the sole cause"),
      SPARK.map(([dx, dy], k) => h("span", { class: "daa-sp", "--dx": dx + "px", "--dy": dy + "px", "--k": k }, "✦"))
    );
    const days = h(
      "div",
      { class: "daa-days", "--i": 2 },
      h("i", {}, "Schema fields still missing an example · daily"),
      h("div", { class: "daa-wins" }, wins),
      h("div", { class: "daa-strip" }, sq.slice(0, 7), mg, sq.slice(7)),
      h("div", { class: "daa-legend" }, h("span", {}, "sampled at the merge time"), h("span", {}, h("b", {}, "│"), " merge = acceptance")),
      tada
    );
    const el = h(
      "section",
      { class: "slide" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "How we determine value · one pull request, end to end"), h("h2", { class: "pf-h" }, letters("Deliver · Accept · "), letters("Attribute", "l-grad"))),
      h("div", { class: "daa-ex" }, "excerpt", h("b", {}, `${day(CASE.accepted.slice(0, 10) + "T00:00")} ± 7 days`), "↓ full record"),
      pr,
      h("div", { class: "daa-tl", "--i": 1 }, evs),
      days,
      h("div", { class: "vg-cap" }, `MEASURED · gh-aw, replayed 17 Nov 2026 · one Schema Feature Coverage pull request, ${day(CASE.delivered)} 2026, UTC · the maintainer is shown as Mona · textual check, not correctness`)
    );
    const EV_AT = [700, 1700, 2900, 6900, 7600],
      MERGE = 2300,
      B0 = 3200,
      A0 = 4000,
      STEP = 380,
      END = 8200;
    let t0 = 0,
      now = 0,
      quiet = false,
      seen = new Set(),
      merged = null;
    // true when cond holds; plays snd the first time, unless the presenter skipped ahead
    const past = (cond, id, snd) => {
      if (cond && !seen.has(id)) {
        seen.add(id);
        if (!quiet && snd) snd();
      }
      return cond;
    };
    const paint = e => {
      evs.forEach((node, i) =>
        node.classList.toggle(
          "on",
          past(e >= EV_AT[i], "e" + i, () => (i === 4 ? sfx.compile() : sfx.pop(i * 2)))
        )
      );
      const m = past(e >= MERGE, "merge", () => sfx.review());
      if (m !== merged) {
        merged = m;
        badge.classList.toggle("merged", m);
        badge.replaceChildren(valueIcon(m ? "merge" : "pr"), m ? "Merged" : "Open");
        sub.replaceChildren(h("b", {}, m ? "mona" : "github-actions[bot]"), m ? " merged 1 commit into " : " wants to merge 1 commit into ", h("b", {}, "main"));
      }
      wins.forEach(w => w.classList.toggle("on", e >= EV_AT[2]));
      mg.classList.toggle("on", e >= EV_AT[2]);
      sq.forEach((node, j) => {
        const at = j < 7 ? B0 + (6 - j) * 90 : A0 + (j - 7) * STEP;
        node.classList.toggle("on", past(e >= at, "q" + j, j < 7 ? (j === 6 ? () => sfx.key() : null) : () => sfx.key(0.6)));
      });
      tada.classList.toggle("on", e >= EV_AT[4]);
    };
    return {
      group: "engineering",
      experimental: "operational value",
      under: "value",
      notes:
        "What: One real Schema Feature Coverage pull request on its GitHub timeline, measured by a retrospective replay (snapshot 17 November 2026); the maintainer is shown as Mona, which is illustrative. On 28 September 2026 at 07:08 UTC a safe output opened it with five demo files (delivery); at 16:37 a maintainer merged it, which gh-aw's native adoption record classifies as an explicit human decision (acceptance). Daily samples seven days before and after count schema fields still missing an example: five before; 63 of 68 covered at the exact first parent, 68 of 68 at the merge. A later one-day gap came from a new schema field: everyone's work, not credited here.\nWhy: Credit needs gates: none of 257 commits on main up to 5 October touched its files, and no other merge of the workflow fell within seven days, so it earns five fields.\nWhen: Apply such gates before crediting any workflow. This is event-aligned, not exclusive causation; the check is textual presence, not working examples, fewer defects or saved hours.",
      enter() {
        t0 = 0;
        quiet = false;
        seen = new Set();
        merged = null;
        el.classList.add("vg-now");
        paint(0);
        void el.offsetWidth;
        el.classList.remove("vg-now");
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
