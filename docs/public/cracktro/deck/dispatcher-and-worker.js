window.CracktroDeck.slide({
  id: "dispatcher-and-worker",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Dispatcher & worker: in the illustrative EU CRA campaign the dispatcher ranks repos and hands exactly one target_repo
    // to each worker; shared control.md wraps both, so the worker prompt sheds targeting, tokens, caps and format and keeps only its mission
    resetIndex();
    const REPOS = [
      ["payments/api", 0.94],
      ["platform/web", 0.81],
      ["mobile/app", 0.68],
      ["data/pipeline", 0.55],
      ["infra/terraform", 0.2],
      ["docs/site", 0.1],
    ];
    const ADMIT = 4,
      ROW0 = 512,
      ROW = 58,
      WK0 = 340,
      WKH = 112,
      WKG = 134;
    const rowY = i => ROW0 + i * ROW + ROW / 2;
    const wkY = i => WK0 + i * WKG + WKH / 2;
    const role = r => h("span", { class: "dw-role" }, r);
    const disp = h(
      "div",
      { class: "dw-card dw-disp" },
      h("div", { class: "dw-file" }, "eu-cra-compliance.md", role("orchestrator")),
      h("div", { class: "dw-mission" }, "Rank repos by product signals. ", h("b", {}, "Never audit.")),
      h("div", { class: "dw-hd" }, h("span", {}, "org repos"), h("span", {}, "signal")),
      REPOS.map(([name, w], k) => h("div", { class: `dw-row${k >= ADMIT ? " skip" : ""}` }, h("span", {}, name), h("div", { class: "dw-bar" }, h("i", { "--w": `${w * 100}%`, "--k": k })), h("em", {}, k >= ADMIT ? "skip" : "→")))
    );
    const workers = REPOS.slice(0, ADMIT).map(([name], i) =>
      h("div", { class: "dw-card dw-wk", style: { top: `${WK0 + i * WKG}px` } }, h("div", { class: "dw-file" }, "sbom-auditor", role("worker")), h("div", { class: "dw-tgt" }, "target_repo", h("b", {}, name), h("small", {}, "→ 1 issue")))
    );
    const NS = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(NS, "svg");
    svg.setAttribute("class", "dw-svg");
    svg.setAttribute("viewBox", "0 0 1920 1080");
    const x0 = 590,
      x1 = 860;
    svg.replaceChildren(
      ...deckChildren([
        [
          [
            svgElement("rect", { class: "dw-bd", x: "100", y: "318", width: "1720", height: "694", rx: "24" }),
            workers.map((_, i) =>
              svgElement("path", { class: "dw-w", d: "M " + String(x0) + " " + String(rowY(i)) + " C " + String(x0 + 130) + " " + String(rowY(i)) + " " + String(x1 - 130) + " " + String(wkY(i)) + " " + String(x1) + " " + String(wkY(i)) })
            ),
          ],
          svgElement("path", { class: "dw-lk", d: "M 1300 " + String(wkY(0)) + " L 1360 " + String(wkY(0)) }),
        ],
        workers.map(() => svgElement("circle", { class: "dw-pk", r: "8", cx: String(x0), cy: "0" })),
      ])
    );
    const paths = [...svg.querySelectorAll(".dw-w")],
      packets = [...svg.querySelectorAll(".dw-pk")];
    const CUT = [
      ["Find the right repo.", "→ dispatcher"],
      ["Token and scopes.", "→ control"],
      ["Stay under caps.", "→ control"],
      ["Report format.", "→ control"],
    ];
    const prompt = h(
      "div",
      { class: "dw-card dw-pr" },
      h("div", { class: "dw-file" }, "worker prompt", h("b", {}, "payments/api")),
      h("div", { class: "dw-ph" }, "# EU CRA / Supply Chain"),
      CUT.map(([text, to], k) => h("div", { class: "dw-pl cut", "--k": k }, h("span", {}, text), h("em", {}, to))),
      h("div", { class: "dw-pm" }, "mission · all that stays"),
      h("div", { class: "dw-pl keep" }, "Audit the SBOM and provenance evidence."),
      h("div", { class: "dw-pl keep" }, "File one issue. Never claim compliance.")
    );
    const ctl = h(
      "div",
      { class: "dw-ctl" },
      h("b", {}, "imports shared/control.md"),
      ["admission", "credentials", "write caps", "report format"].map(c => h("span", {}, c)),
      h("i", {}, "one reviewed file · role picks the job")
    );
    const root = h(
      "section",
      { class: "slide dw", "--lg": "#56d4dd" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "gh cao · campaign anatomy · EU CRA"), h("h2", {}, letters("One dispatcher, one repo per worker, "), letters("one mission per prompt", "l-grad"))),
      h("div", { class: "dw-ill" }, "Illustrative · fictitious repos"),
      svg,
      disp,
      workers,
      h("div", { class: "dw-more" }, "+5 more CRA workers · dispatch max 48"),
      prompt,
      ctl
    );
    const LAST = 3,
      FLY = 0.8,
      STAGGER = 0.22;
    let step = 0,
      ts = 0,
      landed = 0,
      plen = [];
    const show = n => {
      step = n;
      ts = 0;
      for (let k = 1; k <= LAST; k++) root.classList.toggle(`s${k}`, n >= k);
      if (n !== 1) landed = n > 1 ? ADMIT : 0;
      workers.forEach((w, i) => w.classList.toggle("on", i < landed));
    };
    const place = (i, p) => {
      if (!plen[i]) plen[i] = paths[i].getTotalLength();
      const pt = paths[i].getPointAtLength(p * plen[i]);
      packets[i].setAttribute("cx", pt.x);
      packets[i].setAttribute("cy", pt.y);
    };
    return {
      id: "dispatcher-and-worker",
      group: "cao",
      evidence: {
        kind: "yaml",
        title: "Real dispatcher: only the listed worker, once per run",
        file: ".github/workflows/code-scanning-dispatcher.md",
        first: 45,
        lines: ["safe-outputs:", "  github-token: ${{ secrets.GITHUB_TOKEN }}", "  dispatch-workflow:", "    workflows: [code-scanning-fixer-worker]", "    target-ref: ${{ github.event.repository.default_branch }}", "    max: 1"],
        mark: [47, 48, 50],
        note: "gh-aw's own code scanning dispatcher may dispatch only its listed worker, at most once per run; the cross-repository EU CRA campaign fan-out on the slide is the illustrative gh cao prototype.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/code-scanning-dispatcher.md?plain=1#L45-L50",
      },
      notes:
        "What: An illustrative EU CRA campaign from gh cao, a research prototype whose interfaces may change; repo names are fictitious. The dispatcher ranks repositories and admits only the strongest, then dispatches each worker with exactly one target repository. Both files import the same shared control component, so the worker prompt drops targeting, tokens, write caps and report format and keeps only its mission.\nWhy: Admission, credentials, caps and reporting live in one reviewed file, so campaign authors write short prompts and cannot widen authority; one repo per run keeps every issue traceable.\nWhen: Use this shape when one campaign fans out over many repositories. Show evidence opens gh-aw's real dispatcher, which may dispatch only its listed worker.",
      enter(dir) {
        root.classList.remove("still");
        show(dir < 0 ? LAST : 0);
        packets.forEach((_, i) => place(i, 0));
      },
      steps: () => [step, LAST],
      onNext() {
        if (step >= LAST) return false;
        show(step + 1);
        sfx.pop(step * 2);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        show(step - 1);
        return true;
      },
      // the message step: every worker holds its repo and the prompt is down to its mission
      still() {
        root.classList.add("still");
        show(LAST);
        packets.forEach((_, i) => place(i, 1));
      },
      tick(t) {
        if (step < 1) return;
        if (!ts) ts = t;
        const e = (t - ts) / 1000;
        if (CracktroDeck.reducedMotion()) {
          if (landed < ADMIT) ((landed = ADMIT), workers.forEach(w => w.classList.add("on")));
          packets.forEach((_, i) => place(i, 1));
          return;
        }
        const first = landed < ADMIT;
        packets.forEach((_, i) => {
          const p = first ? Math.max(0, Math.min(1, (e - i * STAGGER) / FLY)) : (e * 0.6 + i * 0.25) % 1;
          place(i, p);
          if (first && p >= 1 && i === landed) {
            workers[i].classList.add("on");
            sfx.pop(i);
            if (++landed === ADMIT) ts = t;
          }
        });
      },
      el: root,
    };
  },
});
