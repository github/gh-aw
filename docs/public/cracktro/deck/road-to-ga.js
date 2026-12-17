window.CracktroDeck.slide({
  id: "road-to-ga",
  scope: true,
  build: ({ aw, h, letters, resetIndex, sfx }) => {
    // Road to GA: measured gh-aw milestones from git tags on a scrolling aw.history timeline, stepped event by event
    resetIndex();
    const C = { tag: "#4493f8", ship: "#79c0ff", big: "#d2a8ff" };
    const bar = h("i");
    // Measured: commits on main per day (git log --first-parent), 12 Aug 2025 to 28 Oct 2026; refresh/road-to-ga.md
    const act = aw.activity({
      start: "2025-08-12",
      counts:
        "22,16,22,17,0,0,6,6,9,7,6,39,0,1,7,3,2,2,2,12,12,6,10,12,15,10,16,9,2,24,28,18,2,6,29,36,25,13,4,6,15,14,7,6,18,30,17,7,5,13,27,27,24,13,6,31,36,42,40,39,90,35,18,44,43,37,57,25,24,43,20,66,39,39,2,43,32,24,35,46,46,15,22,32,76,42,57,23,15,10,18,42,40,38,56,43,23,40,24,23,33,41,23,26,38,44,36,27,29,12,30,37,59,38,56,35,32,42,55,33,52,52,36,27,25,43,53,41,60,53,39,39,61,42,41,28,70,31,24,45,50,53,76,53,46,44,59,56,47,37,38,41,40,39,53,36,41,54,60,34,34,50,78,73,52,40,32,52,77,57,1,41,54,49,54,72,67,40,48,40,76,53,39,62,71,100,72,34,51,53,49,42,76,74,48,70,34,0,0,11,69,20,0,11,29,27,30,26,36,29,28,41,41,43,35,45,40,44,51,43,59,40,43,80,68,66,26,17,32,37,41,48,46,67,68,63,44,57,53,48,37,37,48,23,53,72,65,68,45,43,40,68,71,50,54,48,46,32,49,44,70,59,70,42,75,56,63,74,48,67,41,34,58,80,67,57,75,66,53,71,79,60,28,30,51,38,54,45,75,47,56,45,37,12,0,27,69,55,86,98,70,62,50,46,36,39,21,18,66,45,55,40,38,46,49,29,64,41,79,31,64,83,82,30,56,37,53,65,39,40,39,41,40,38,8,38,51,79,49,23,56,51,51,52,70,54,26,59,22,37,80,63,61,31,46,72,100,95,79,61,83,35,41,51,60,4,32,34,91,64,72,67,46,52,105,84,72,88,28,39,52,35,52,17,11,32,31,25,32,40,9,19,17,53,34,38,18,17,21,18,17,13,2,1,0,34,38,24,16,14,13,1,19,28,14,33,65,45,43,43,37,61,61,38,52,52,51,73,60,58,55,23,36,38,59,44,54,10,52,32,28,30,14"
          .split(",")
          .map(Number),
      caption: "Commits to main per day",
      unit: "commits",
    });
    /** @type {any} */
    let hist = null;
    hist = aw.history({
      width: 1920,
      height: 640,
      events: [
        { date: "2025-08-12", title: "First commit", sub: "on main", color: C.ship },
        { date: "2025-08-13", title: "v0.0.21", sub: "first tagged release", color: C.tag },
        { date: "2025-09-11", title: "Docs site", sub: "Astro Starlight docs", color: C.ship },
        { date: "2025-09-29", title: "v0.10.0", color: C.tag },
        { date: "2025-10-12", title: "v0.20.0", color: C.tag },
        { date: "2025-11-18", title: "v0.30.0", color: C.tag },
        { date: "2026-02-02", title: "v0.40.0", color: C.tag },
        { date: "2026-02-13", title: "Technical preview", color: C.big, big: true },
        { date: "2026-02-23", title: "v0.50.0", color: C.tag },
        { date: "2026-06-11", title: "Public preview", color: C.big, big: true },
        { date: "2026-10-26", title: "v1.0.0", sub: "first major release", color: C.tag },
        { date: "2026-10-28", title: "GA · Universe", sub: "generally available", color: C.big, big: true },
      ],
      onEvent: (e, i) => (e.big ? sfx.notify() : sfx.pop(i)),
      onProgress: (u, date) => {
        bar.style.transform = `scaleX(${u.toFixed(4)})`;
        act.show(!u && !(hist?.at() >= 0) ? 0 : date);
      },
    });
    return {
      group: "data",
      notes:
        "What: Measured: gh-aw milestones from git on main (first commit, dates of the v0.0.21 to v1.0.0 version tags, 549 v* tags in all) and the preview and GA announcements, 12 August 2025 to 28 October 2026. Gaps are compressed, so distance is not proportional to time. The green grid is commits on main per day (first parent, 18,045 in all), shaded in quartiles like GitHub's contribution graph, and fills as the date moves.\nWhy: It shows the cadence: tens of releases between each milestone, and work almost every day, shipped in the open.\nWhen: Step with the right arrow or Space; A plays it, period jumps to GA.",
      enter(dir) {
        hist.reset(dir);
      },
      tick(t) {
        hist.tick(t);
      },
      steps: () => hist.steps(),
      onNext: () => hist.next(),
      onPrev: () => hist.prev(),
      onKey: e => hist.key(e),
      el: h(
        "section",
        { class: "slide", "--lg": "#79c0ff" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Measured · gh-aw git tags, Aug 2025 – Oct 2026"), h("h2", {}, letters("Road to "), letters("GA", "l-grad"))),
        h("div", { class: "rtg-vis" }, hist.el),
        h("div", { class: "rtg-act" }, act.el),
        h("div", { class: "rtg-bar" }, bar),
        h("div", { class: "rtg-foot" }, h("span", {}, "Source: git log on main and 549 v* version tags; gaps compressed"), h("span", {}, h("kbd", {}, "→"), " step  ", h("kbd", {}, "A"), " play  ", h("kbd", {}, "."), " finish"))
      ),
    };
  },
});
