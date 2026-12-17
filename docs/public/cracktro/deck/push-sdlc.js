window.CracktroDeck.slide({
  id: "push-sdlc",
  scope: true,
  build: ({ OCTI, deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Push SDLC: a sprint task arrives with its own Squad (designer, frontend, accessibility and scribe agents); the squad deploys into the developer's repository as files, pairs with them in their own session, then steps back and leaves its decisions behind
    resetIndex();
    const svgIco = (n, sz = 24) => svgElement("svg", { viewBox: "0 0 " + String(sz) + " " + String(sz), "aria-hidden": "true" }, ...deckChildren(OCTI[n].map(d => svgElement("path", { d: String(d) }))));
    // [initial, role, what it does on this task, colour, ring position, label dy]
    const SQUAD = [
      ["D", "Designer", "picks tokens and contrast", "#d2a8ff", [170, 70], -46],
      ["F", "Frontend", "builds the toggle", "#ab7df8", [300, 230], 58],
      ["A", "A11y", "checks screen readers", "#bc8cff", [170, 390], 58],
      ["S", "Scribe", "records the decisions", "#e2c5ff", [40, 230], 58],
    ];
    const DEV = [170, 230];
    // [task, owner index (4 = developer), file it touches]
    const TODO = [
      ["Dark colour tokens", 0, "src/theme/dark.ts"],
      ["Settings toggle", 1, "src/ui/ThemeToggle.tsx"],
      ["Contrast 4.5:1 + labels", 2, "tests/a11y.test.ts"],
      ["Decision: use OS theme", 3, ".squad/decisions.md"],
      ["Try on device & ship", 4, null],
    ];
    const ownerColor = o => (o === 4 ? "#f0f6fc" : SQUAD[o][3]);
    const ownerName = o => (o === 4 ? "you" : SQUAD[o][1].toLowerCase());
    const members = SQUAD.map(([n, r, d, c]) => h("div", { class: "psd-m", "--c": c }, h("em", {}, n), h("b", {}, r), h("span", {}, d)));
    const stIco = h("span", { class: "psd-st" }, "assigned to you");
    stIco.prepend(...deckChildren(svgIco("tasklist")));
    const task = h(
      "div",
      { class: "psd-task" },
      stIco,
      h("h3", {}, "Dark mode for the settings screen"),
      h("div", { class: "psd-lb" }, h("span", {}, "sprint 14"), h("span", {}, "mobile"), h("span", {}, "ui")),
      h("div", { class: "psd-sq" }, h("i", {}, "github/squad · ", h("b", {}, "theme-crew")), members)
    );
    const arrow = h("div", { class: "psd-arrow" }, "deploy");
    arrow.append(...deckChildren([svgElement("svg", { viewBox: "0 0 150 40" }, svgElement("path", { d: "M4 20 H136 M120 6 L140 20 L120 34" })), h("small", {}, ".squad/")]));
    const pkg = h("div", { class: "psd-pkg" }, "squad");
    const FILES = [
      ["src/", 0],
      ["tests/", 0],
      [".squad/team.md", 1],
      [".squad/agents/designer.md", 1],
      [".squad/agents/frontend.md", 1],
      [".squad/agents/a11y.md", 1],
      [".squad/agents/scribe.md", 1],
      [".squad/decisions.md", 1],
      ["src/theme/dark.ts", 2],
      ["src/ui/ThemeToggle.tsx", 2],
      ["tests/a11y.test.ts", 2],
    ];
    const files = FILES.map(([f, k]) => h("div", { class: "psd-f" + (k === 1 ? " sq" : k === 2 ? " new" : "") }, f));
    const fileOf = name => files[FILES.findIndex(([f]) => f === name)];
    const sqFiles = files.filter((_, i) => FILES[i][1] === 1);
    const newFiles = files.filter((_, i) => FILES[i][1] === 2);
    const rhState = h("span", {}, "no squad");
    const rh = h("div", { class: "psd-rh" }, "mobile-app", rhState);
    rh.prepend(...deckChildren(svgIco("repo")));
    const ring = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    ring.setAttribute("class", "psd-ring");
    ring.setAttribute("viewBox", "0 0 340 450");
    ring.replaceChildren(
      ...deckChildren([
        [
          SQUAD.map(([, , , c, [x, y]], i) => svgElement("line", { class: "psd-ln", "data-i": String(i), style: "--c:" + String(c), x1: String(DEV[0]), y1: String(DEV[1]), x2: String(x), y2: String(y) })),
          SQUAD.map(([n, r, , c, [x, y], dy], i) =>
            svgElement(
              "g",
              { class: "psd-ag", "data-i": String(i), style: "--c:" + String(c) },
              svgElement("circle", { cx: String(x), cy: String(y), r: "32" }),
              svgElement("text", { class: "psd-in", x: String(x), y: String(y + 10) }, n),
              svgElement("text", { x: String(x), y: String(y + dy) }, r)
            )
          ),
        ],
        [
          svgElement("defs", {}, svgElement("clipPath", { id: "psdClip" }, svgElement("circle", { cx: String(DEV[0]), cy: String(DEV[1]), r: "37" }))),
          svgElement(
            "g",
            { class: "psd-dev", style: "--c:#f0f6fc" },
            svgElement("circle", { cx: String(DEV[0]), cy: String(DEV[1]), r: "40" }),
            svgElement("image", { href: "assets/avatars/mona.jpg", x: String(DEV[0] - 37), y: String(DEV[1] - 37), width: "74", height: "74", "clip-path": "url(#psdClip)" })
          ),
        ],
      ])
    );
    const lines = [...ring.querySelectorAll(".psd-ln")];
    const agents = [...ring.querySelectorAll(".psd-ag")];
    const dev = ring.querySelector(".psd-dev");
    const todos = TODO.map(([t, o]) => h("div", { class: "psd-t", "--c": ownerColor(o) }, h("s"), h("b", {}, t), h("span", {}, ownerName(o))));
    const pr = h("div", { class: "psd-pr" }, h("span", {}, "build"));
    pr.prepend(...deckChildren(svgIco("tag")));
    const prText = pr.lastChild;
    const repo = h("div", { class: "psd-repo" }, rh, h("div", { class: "psd-files" }, files), ring, h("div", { class: "psd-todo" }, h("i", {}, "Task plan"), todos), pr);
    const STEP = 1500,
      T_WORK = 4300,
      T_CLOSE = T_WORK + TODO.length * STEP + 200,
      T_DONE = T_CLOSE + 900,
      LOOP = T_DONE + 2800;
    const fly = () => {
      pkg.style.transition = "none";
      Object.assign(pkg.style, { left: "380px", top: "760px", opacity: "1", transform: "scale(.6)" });
      void pkg.offsetWidth;
      pkg.style.transition = "left .8s cubic-bezier(.5,0,.2,1), top .8s cubic-bezier(.5,0,.2,1), transform .8s, opacity .3s .8s";
      Object.assign(pkg.style, { left: "990px", top: "570px", opacity: "0", transform: "scale(1)" });
    };
    const reset = () => {
      members.forEach(m => m.classList.remove("on"));
      task.classList.remove("closed");
      stIco.lastChild.textContent = "assigned to you";
      arrow.classList.remove("on");
      pkg.style.transition = "none";
      pkg.style.opacity = "0";
      files.forEach(f => f.classList.remove("in", "hot", "gone", "kept"));
      newFiles.forEach(f => (f.style.display = "none"));
      rhState.textContent = "no squad";
      rhState.classList.remove("on");
      for (const e of [...lines, ...agents]) e.classList.remove("up", "on", "out");
      dev.classList.remove("on");
      todos.forEach(t => t.classList.remove("doing", "done"));
      pr.classList.remove("draft", "merged");
      prText.textContent = "build";
    };
    const work = k => {
      const [, o, f] = TODO[k];
      lines.forEach((l, i) => l.classList.toggle("on", i === o));
      agents.forEach((a, i) => a.classList.toggle("on", i === o));
      dev.classList.toggle("on", o === 4);
      todos.forEach((t, i) => t.classList.toggle("doing", i === k));
      files.forEach(x => x.classList.remove("hot"));
      if (f) {
        const el = fileOf(f);
        el.style.display = "";
        el.classList.add("in", "hot");
      }
      if (o === 4) sfx.review();
      else sfx.pop(k * 2);
    };
    const done = k => {
      todos[k].classList.remove("doing");
      todos[k].classList.add("done");
      if (k === 1) {
        pr.classList.add("draft");
        prText.textContent = "preview build · dark mode";
      }
      if (k === TODO.length - 1) {
        pr.classList.add("merged");
        prText.textContent = "shipped · app v2.4";
        sfx.notify(false);
      }
    };
    const EV = [
      ...members.map((m, i) => [500 + i * 260, () => (m.classList.add("on"), sfx.pop(i))]),
      [1700, () => (arrow.classList.add("on"), fly())],
      [2400, () => ((rhState.textContent = "squad deploying…"), rhState.classList.add("on"))],
      ...sqFiles.map((f, i) => [2400 + i * 200, () => (f.classList.add("in"), sfx.key(0.8))]),
      [3700, () => ((rhState.textContent = "squad · 4 agents"), [...lines, ...agents].forEach(e => e.classList.add("up")), sfx.pop(6))],
      ...TODO.flatMap((_, k) => [
        [T_WORK + k * STEP, () => work(k)],
        [T_WORK + k * STEP + 1100, () => done(k)],
      ]),
      [
        T_CLOSE,
        () => {
          for (const e of [...lines, ...agents]) e.classList.remove("on");
          dev.classList.remove("on");
          files.forEach(x => x.classList.remove("hot"));
          task.classList.add("closed");
          stIco.lastChild.textContent = "done";
        },
      ],
      [
        T_DONE,
        () => {
          for (const e of [...lines, ...agents]) e.classList.add("out");
          lines.forEach(l => l.classList.remove("up"));
          sqFiles.forEach(f => f.classList.add(f.textContent === ".squad/decisions.md" ? "kept" : "gone"));
          rhState.textContent = "task done · decisions kept";
          rhState.classList.remove("on");
          sfx.pop(0);
        },
      ],
    ].sort((a, b) => a[0] - b[0]);
    let t0 = 0,
      ev = 0;
    return {
      group: "process",
      notes:
        "What: A synthetic task, repository and squad with illustrative animation. A dark-mode task arrives with a Squad from the open-source github/squad project: human-led AI agents for design, frontend, accessibility and record keeping, stored as plain files under .squad. The squad pairs with the developer, shown as Mona, in their own session, not as a workflow.\nWhy: Instead of developers hunting for tools and experts, the task brings its helpers; the developer stays in charge, and decisions remain in the repository.\nWhen: Consider it for tasks that repeatedly need the same specialist checks.",
      enter() {
        t0 = 0;
        ev = 0;
        reset();
      },
      // the task done, the squad gone and its decisions kept
      still() {
        reset();
        for (ev = 0; ev < EV.length;) EV[ev++][1]();
      },
      tick(t) {
        if (!t0) t0 = t;
        let e = t - t0;
        if (e > LOOP) {
          t0 = t;
          e = 0;
          ev = 0;
          reset();
        }
        while (ev < EV.length && EV[ev][0] <= e) EV[ev++][1]();
      },
      el: h(
        "section",
        { class: "slide psd" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Illustrative · the task ships with its team"), h("h2", {}, letters("Push "), letters("SDLC", "l-grad"))),
        h("div", { class: "psd-tag" }, "Pull: you hunt for tools, docs and experts. ", h("b", {}, "Push: the task arrives with a squad that boosts your process.")),
        task,
        arrow,
        repo,
        pkg
      ),
    };
  },
});
