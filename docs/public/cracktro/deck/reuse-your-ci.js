window.CracktroDeck.slide({
  id: "reuse-your-ci",
  scope: true,
  build: ({ h, letters, resetIndex, sfx, svgElement }) => {
    // Reuse your CI: a boundary map of one compiled run. Eight pieces a platform team already owns (compute, identity,
    // integration) wire into a plain Actions run and light up group by group; the agent sandbox is the only new box.
    // The workflow, names and wiring are illustrative.
    resetIndex();
    const CW_C = { run: "var(--cw-ink)", cmp: "var(--cw-cmp)", id: "var(--cw-id)", int: "var(--cw-int)" };
    const CW_ORDER = ["run", "cmp", "id", "int"];
    const CW_LAST = 4;
    const CW_PERIOD = 1700;
    // [group, left, top, width, title, code]
    const CW_CARDS = [
      ["cmp", 620, 330, 330, "Runners", "runs-on: self-hosted"],
      ["cmp", 970, 330, 330, "Environment", "environment: production"],
      ["id", 110, 330, 430, "Microsoft Entra ID", "azure/login · OIDC"],
      ["id", 110, 470, 430, "HashiCorp Vault", "hashicorp/vault-action"],
      ["id", 110, 610, 430, "GitHub App token", "create-github-app-token"],
      ["int", 1380, 330, 430, "Marketplace action", "actions/setup-node@v4"],
      ["int", 1380, 470, 430, "Custom deploy job", "needs: detection"],
      ["int", 1380, 610, 430, "Reusable workflow", "uses: …/chatops.yml"],
    ];
    // [group, polyline in stage px]: the run's job lane, then each piece's wire into the job that uses it
    const CW_WIRES = [
      [
        "run",
        [
          [641, 532],
          [641, 878],
        ],
      ],
      [
        "cmp",
        [
          [785, 426],
          [785, 450],
          [641, 450],
          [641, 532],
        ],
      ],
      [
        "cmp",
        [
          [1040, 426],
          [1040, 530],
        ],
      ],
      [
        "id",
        [
          [540, 378],
          [590, 378],
          [590, 653],
          [677, 653],
        ],
      ],
      [
        "id",
        [
          [540, 518],
          [590, 518],
          [590, 653],
          [677, 653],
        ],
      ],
      [
        "id",
        [
          [540, 658],
          [590, 658],
          [590, 653],
          [677, 653],
        ],
      ],
      [
        "int",
        [
          [1380, 378],
          [1330, 378],
          [1330, 653],
          [1259, 653],
        ],
      ],
      [
        "int",
        [
          [1276, 799],
          [1352, 799],
          [1352, 518],
          [1380, 518],
        ],
      ],
      [
        "int",
        [
          [1810, 518],
          [1846, 518],
          [1846, 658],
          [1810, 658],
        ],
      ],
    ];
    const cwCards = CW_CARDS.map(([g, x, y, w, title, code]) => ({
      g,
      el: h("div", { class: "cwa-card", "--c": CW_C[g], style: { left: `${x}px`, top: `${y}px`, width: `${w}px` } }, h("i", { "aria-hidden": "true" }, "✓"), h("h3", {}, title), h("code", {}, code)),
    }));
    const cwLabels = [
      ["cmp", 620, "Compute"],
      ["id", 110, "Identity"],
      ["int", 1380, "Integration"],
    ].map(([g, x, t]) => ({ g, el: h("div", { class: "cwa-g", "--c": CW_C[g], style: { left: `${x}px` } }, t, g === "cmp" ? h("small", {}, "self-hosted needs Linux + Docker") : null) }));
    const cwSvg = svgElement("svg", { class: "cwa-svg", viewBox: "0 0 1920 1080", "aria-hidden": "true" });
    const cwWires = CW_WIRES.map(([g, pts], k) => {
      const seg = pts.slice(1).map((p, i) => Math.hypot(p[0] - pts[i][0], p[1] - pts[i][1]));
      const w = {
        g,
        pts,
        seg,
        len: seg.reduce((a, b) => a + b, 0),
        off: (k % 3) * 0.22,
        path: svgElement("path", { class: g === "run" ? "cwa-w lane" : "cwa-w", "--c": CW_C[g], d: "M" + pts.map(p => p.join(" ")).join(" L") }),
        halo: svgElement("circle", { class: "cwa-p halo", "--c": CW_C[g], r: 13 }),
        dot: svgElement("circle", { class: "cwa-p", "--c": CW_C[g], r: 6 }),
      };
      cwSvg.append(w.path);
      return w;
    });
    cwWires.forEach(w => cwSvg.append(w.halo, w.dot));
    const cwPoint = (w, f) => {
      let d = f * w.len;
      for (let i = 0; i < w.seg.length; i++) {
        if (d <= w.seg[i] || i === w.seg.length - 1) {
          const u = w.seg[i] ? Math.min(1, d / w.seg[i]) : 0,
            a = w.pts[i],
            b = w.pts[i + 1];
          return [a[0] + (b[0] - a[0]) * u, a[1] + (b[1] - a[1]) * u];
        }
        d -= w.seg[i];
      }
      return w.pts[0];
    };
    const cwStepsBox = h("div", { class: "cwa-steps", "--c": CW_C.id }, "your steps · outside the sandbox");
    const cwRun = h(
      "div",
      { class: "cwa-run" },
      h("div", { class: "file" }, "📄 preview-review.lock.yml", h("span", {}, "generated Actions")),
      h("div", { class: "cwa-spine" }),
      h("div", { class: "cwa-job", style: { top: "58px", height: "46px" } }, "activation", h("em", {}, "waits for reviewers")),
      h("div", { class: "cwa-job", style: { top: "114px", height: "180px" } }, "agent", cwStepsBox, h("div", { class: "cwa-sb" }, "🔒 agent sandbox", h("span", {}, "network firewall"))),
      h("div", { class: "cwa-job", style: { top: "304px", height: "46px" } }, "detection", h("em", {}, "threat scan")),
      h("div", { class: "cwa-job", style: { top: "360px", height: "46px" } }, "safe outputs", h("em", {}, "review comment"))
    );
    const cwNoteId = h("p", { class: "cwa-note", "--c": CW_C.id, style: { left: "110px" } }, h("b", {}, "Your steps:"), " standard Actions security, as today");
    const cwNoteInt = h("p", { class: "cwa-note", "--c": CW_C.int, style: { left: "1380px" } }, h("b", {}, "After detection:"), " ordinary Actions jobs");
    const cwTally = h("div", { class: "cwa-tally" }, h("span", {}, h("b", {}, "✓ 8"), " pieces you already run, unchanged"), h("span", { class: "nw" }, h("b", {}, "+ 1"), " new box: the agent sandbox"));
    const cwEl = h(
      "section",
      { class: "slide cwa" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Illustrative · one compiled run"), h("h2", {}, letters("Eight pieces carry over, "), letters("only the sandbox is new", "l-grad"))),
      cwLabels.map(l => l.el),
      cwCards.map(c => c.el),
      cwRun,
      cwSvg,
      cwNoteId,
      cwNoteInt,
      cwTally
    );
    let cwStep = 0,
      cwT0 = 0,
      cwStill = false;
    const cwHide = () => cwWires.forEach(w => (w.dot.style.visibility = w.halo.style.visibility = "hidden"));
    const cwShow = k => {
      cwStep = k;
      cwT0 = 0;
      const lit = g => CW_ORDER.indexOf(g) <= k;
      for (const x of [...cwCards, ...cwLabels]) x.el.classList.toggle("on", lit(x.g));
      for (const w of cwWires) w.path.classList.toggle("on", lit(w.g));
      cwStepsBox.classList.toggle("on", k >= 2);
      cwNoteId.classList.toggle("on", k >= 2);
      cwNoteInt.classList.toggle("on", k >= 3);
      cwEl.classList.toggle("peak", k === CW_LAST);
      cwHide();
    };
    return {
      group: "platform",
      evidence: {
        kind: "yaml",
        title: "A real custom Actions job",
        file: ".github/workflows/ace-editor.md",
        first: 21,
        lines: [
          "jobs:",
          "  post_ace_link:",
          "    runs-on: ubuntu-latest",
          "    needs: [activation]",
          "    permissions:",
          "      pull-requests: write",
          "      issues: write",
          "    steps:",
          "      - name: Post ACE editor session link",
          "        uses: actions/github-script@v9.0.0",
        ],
        mark: [21, 23, 24, 30],
        note: "A custom job runs on its own Actions runner after activation, with its own write permissions and a marketplace action, outside the agent's sandbox.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/ace-editor.md?plain=1#L21-L30",
      },
      id: "reuse-your-ci",
      under: "anatomy",
      notes:
        "What: An illustrative boundary map of one compiled run; the workflow, names and wiring are synthetic. Press → to light each group in turn: compute (self-hosted runners and the production environment's reviewers), identity (Microsoft Entra ID and HashiCorp Vault through OpenID Connect (OIDC), and a GitHub App token), then integration (a marketplace action, a custom deploy job after detection and a reusable workflow call).\nWhy: gh aw compile turns the Markdown into a plain GitHub Actions lock file. Your steps and jobs are ordinary Actions steps and jobs: they run outside the agent's firewall sandbox with standard Actions security, so the only new box is the sandbox itself.\nWhen: Use this with platform and security teams that already run runners, vaults and approvals and must keep them.",
      enter(dir) {
        cwStill = false;
        cwShow(dir < 0 ? CW_LAST : 0);
      },
      steps: () => [cwStep, CW_LAST],
      onNext() {
        if (cwStep >= CW_LAST) return false;
        cwShow(cwStep + 1);
        sfx.pop(cwStep * 2);
        return true;
      },
      onPrev() {
        if (cwStep <= 0) return false;
        cwShow(cwStep - 1);
        return true;
      },
      still() {
        cwStill = true;
        cwShow(CW_LAST);
      },
      tick(t) {
        if (cwStill || CracktroDeck.reducedMotion()) return;
        if (!cwT0) cwT0 = t;
        const e = t - cwT0,
          live = e < CracktroDeck.animationLoops() * CW_PERIOD;
        for (const w of cwWires) {
          const on = live && (cwStep === CW_LAST || w.g === CW_ORDER[cwStep]);
          w.dot.style.visibility = w.halo.style.visibility = on ? "visible" : "hidden";
          if (!on) continue;
          const u = (e / CW_PERIOD + w.off) % 1,
            [x, y] = cwPoint(w, u < 0.5 ? 2 * u * u : 1 - (-2 * u + 2) ** 2 / 2);
          for (const c of [w.dot, w.halo]) (c.setAttribute("cx", x), c.setAttribute("cy", y));
        }
      },
      el: cwEl,
    };
  },
});
