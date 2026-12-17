window.CracktroDeck.slide({
  id: "choose-your-own-workflow",
  scope: true,
  build: ({ deckChildren, h, svgElement }) => {
    // Choose your own workflow: a gamebook cover for the wizard (W): seven chapters on a trail, then a ready-to-run prompt
    const CH = [
      ["I", "Prologue"],
      ["II", "Quest"],
      ["III", "Hour"],
      ["IV", "Mark"],
      ["V", "Pack"],
      ["VI", "Companion"],
      ["✦", "The end"],
    ];
    const pts = CH.map((_, i) => [60 + i * 230, i % 2 ? 120 : 50]);
    let d = `M${pts[0][0]} ${pts[0][1]}`;
    for (let i = 1; i < pts.length; i++) {
      const [ax, ay] = pts[i - 1],
        [bx, by] = pts[i],
        mx = (ax + bx) / 2;
      d += ` C${mx} ${ay} ${mx} ${by} ${bx} ${by}`;
    }
    const trail = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    trail.setAttribute("class", "cyo-trail");
    trail.setAttribute("viewBox", "0 0 1500 190");
    trail.setAttribute("aria-hidden", "true");
    trail.replaceChildren(
      ...deckChildren([
        [
          svgElement("path", { d: String(d), pathLength: "1" }),
          CH.map(([n, lb], i) =>
            svgElement(
              "g",
              { class: "n" + String(i === CH.length - 1 ? " end" : ""), style: "--i:" + String(i) },
              svgElement("circle", { cx: String(pts[i][0]), cy: String(pts[i][1]), r: "28" }),
              svgElement("text", { x: String(pts[i][0]), y: String(pts[i][1]) }, n),
              svgElement("text", { class: "lb", x: String(pts[i][0]), y: String(pts[i][1] + (i % 2 ? 58 : -54)) }, lb)
            )
          ),
        ],
        svgElement("circle", { class: "hero", r: "11", cx: String(pts[0][0]), cy: String(pts[0][1]) }),
      ])
    );
    const path = trail.querySelector("path"),
      hero = trail.querySelector(".hero");
    const open = () => document.querySelector('button[aria-keyshortcuts="W"]')?.click();
    const go = h("button", { class: "cyo-go", type: "button", title: "Open the wizard (W)", onclick: e => (e.stopPropagation(), open()) }, "Open the book", h("kbd", {}, "W"));
    const root = h(
      "div",
      { class: "cyo" },
      ["tl", "tr", "bl", "br"].map(c => h("i", { class: `cyo-c ${c}`, "aria-hidden": "true" })),
      h("div", { class: "cyo-book", "aria-hidden": "true" }, h("i"), h("i"), h("i")),
      h("p", { class: "cyo-k" }, "A GitHub Agentic Workflows adventure"),
      h("h1", {}, h("span", { class: "line" }, "Choose your own"), h("span", { class: "line" }, "workflow")),
      h("p", { class: "cyo-l" }, "Pick a quest, the hour it wakes, what it may write and the agent at its side. The last page is a prompt that builds the workflow."),
      trail,
      go
    );
    let t0 = 0,
      len = 0;
    return {
      group: "adventure",
      id: "choose-your-own-workflow",
      notes:
        "What: The workflow wizard as a gamebook: seven short chapters choose a goal, a pattern, a trigger, the outputs it may write, extras and the engine, then the last page is a prompt that asks your agent to build the workflow.\nWhy: A blank page is the hardest part of a first workflow; the wizard turns patterns seen across many repositories into a few choices, each with sensible guardrails already set.\nWhen: Press W or Enter here, or the book button in the toolbar, at the end of a talk or whenever someone asks where to start. Copy the prompt into an agent in the repository you want to automate.",
      enter() {
        root.classList.remove("go");
        void root.offsetWidth;
        root.classList.add("go");
        t0 = 0;
        len = len || path.getTotalLength();
      },
      tick(t) {
        if (!t0) t0 = t;
        if (!len) len = path.getTotalLength();
        const e = (t - t0) / 1000;
        // the hero walks the trail once it is drawn, then rests at the end and sets out again
        const f = e < 2.6 ? 0 : Math.min(1, ((e - 2.6) % 7) / 5);
        const p = path.getPointAtLength(len * (f < 0.5 ? 2 * f * f : 1 - (-2 * f + 2) ** 2 / 2));
        hero.setAttribute("cx", p.x);
        hero.setAttribute("cy", p.y);
      },
      onKey(e) {
        if (e.key !== "Enter" || e.metaKey || e.ctrlKey || e.altKey) return false;
        open();
        return true;
      },
      el: h("section", { class: "slide" }, root),
    };
  },
});
