window.CracktroDeck.slide({
  id: "responsible-ai",
  scope: true,
  build: ({ glyph, h, letters, resetIndex, sfx, svgElement }) => {
    // Responsible AI: a router hub; six principles wire through the workflow owner to controls that owner can audit,
    // while the agent only proposes into that hub and has no direct write, so people stay accountable
    resetIndex();
    const ICON = {
      law: [
        "M12.75 2.75V4.5h1.975c.351 0 .694.106.984.303l1.697 1.154c.041.028.09.043.14.043h4.102a.75.75 0 0 1 0 1.5H20.07l3.366 7.68a.749.749 0 0 1-.23.896c-.1.074-.203.143-.31.206a6.296 6.296 0 0 1-.79.399 7.349 7.349 0 0 1-2.856.569 7.343 7.343 0 0 1-2.855-.568 6.205 6.205 0 0 1-.79-.4 3.205 3.205 0 0 1-.307-.202l-.005-.004a.749.749 0 0 1-.23-.896l3.368-7.68h-.886c-.351 0-.694-.106-.984-.303l-1.697-1.154a.246.246 0 0 0-.14-.043H12.75v14.5h4.487a.75.75 0 0 1 0 1.5H6.763a.75.75 0 0 1 0-1.5h4.487V6H9.275a.249.249 0 0 0-.14.043L7.439 7.197c-.29.197-.633.303-.984.303h-.886l3.368 7.68a.75.75 0 0 1-.209.878c-.08.065-.16.126-.31.223a6.077 6.077 0 0 1-.792.433 6.924 6.924 0 0 1-2.876.62 6.913 6.913 0 0 1-2.876-.62 6.077 6.077 0 0 1-.792-.433 3.483 3.483 0 0 1-.309-.221.762.762 0 0 1-.21-.88L3.93 7.5H2.353a.75.75 0 0 1 0-1.5h4.102c.05 0 .099-.015.141-.043l1.695-1.154c.29-.198.634-.303.985-.303h1.974V2.75a.75.75 0 0 1 1.5 0ZM2.193 15.198a5.414 5.414 0 0 0 2.557.635 5.414 5.414 0 0 0 2.557-.635L4.75 9.368Zm14.51-.024c.082.04.174.083.275.126.53.223 1.305.45 2.272.45a5.847 5.847 0 0 0 2.547-.576L19.25 9.367Z",
      ],
      shield: [
        "M16.53 9.78a.75.75 0 0 0-1.06-1.06L11 13.19l-1.97-1.97a.75.75 0 0 0-1.06 1.06l2.5 2.5a.75.75 0 0 0 1.06 0l5-5Z",
        "m12.54.637 8.25 2.675A1.75 1.75 0 0 1 22 4.976V10c0 6.19-3.771 10.704-9.401 12.83a1.704 1.704 0 0 1-1.198 0C5.77 20.705 2 16.19 2 10V4.976c0-.758.489-1.43 1.21-1.664L11.46.637a1.748 1.748 0 0 1 1.08 0Zm-.617 1.426-8.25 2.676a.249.249 0 0 0-.173.237V10c0 5.46 3.28 9.483 8.43 11.426a.199.199 0 0 0 .14 0C17.22 19.483 20.5 15.461 20.5 10V4.976a.25.25 0 0 0-.173-.237l-8.25-2.676a.253.253 0 0 0-.154 0Z",
      ],
      lock: [
        "M6 9V7.25C6 3.845 8.503 1 12 1s6 2.845 6 6.25V9h.5a2.5 2.5 0 0 1 2.5 2.5v8a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 19.5v-8A2.5 2.5 0 0 1 5.5 9Zm-1.5 2.5v8a1 1 0 0 0 1 1h13a1 1 0 0 0 1-1v-8a1 1 0 0 0-1-1h-13a1 1 0 0 0-1 1Zm3-4.25V9h9V7.25c0-2.67-1.922-4.75-4.5-4.75-2.578 0-4.5 2.08-4.5 4.75Z",
      ],
      people: [
        "M3.5 8a5.5 5.5 0 1 1 8.596 4.547 9.005 9.005 0 0 1 5.9 8.18.751.751 0 0 1-1.5.045 7.5 7.5 0 0 0-14.993 0 .75.75 0 0 1-1.499-.044 9.005 9.005 0 0 1 5.9-8.181A5.496 5.496 0 0 1 3.5 8ZM9 4a4 4 0 1 0 0 8 4 4 0 0 0 0-8Zm8.29 4c-.148 0-.292.01-.434.03a.75.75 0 1 1-.212-1.484 4.53 4.53 0 0 1 3.38 8.097 6.69 6.69 0 0 1 3.956 6.107.75.75 0 0 1-1.5 0 5.193 5.193 0 0 0-3.696-4.972l-.534-.16v-1.676l.41-.209A3.03 3.03 0 0 0 17.29 8Z",
      ],
      eye: [
        "M15.5 12a3.5 3.5 0 1 1-7 0 3.5 3.5 0 0 1 7 0Z",
        "M12 3.5c3.432 0 6.124 1.534 8.054 3.241 1.926 1.703 3.132 3.61 3.616 4.46a1.6 1.6 0 0 1 0 1.598c-.484.85-1.69 2.757-3.616 4.461-1.929 1.706-4.622 3.24-8.054 3.24-3.432 0-6.124-1.534-8.054-3.24C2.02 15.558.814 13.65.33 12.8a1.6 1.6 0 0 1 0-1.598c.484-.85 1.69-2.757 3.616-4.462C5.875 5.034 8.568 3.5 12 3.5ZM1.633 11.945a.115.115 0 0 0-.017.055c.001.02.006.039.017.056.441.774 1.551 2.527 3.307 4.08C6.691 17.685 9.045 19 12 19c2.955 0 5.31-1.315 7.06-2.864 1.756-1.553 2.866-3.306 3.307-4.08a.111.111 0 0 0 .017-.056.111.111 0 0 0-.017-.056c-.441-.773-1.551-2.527-3.307-4.08C17.309 6.315 14.955 5 12 5 9.045 5 6.69 6.314 4.94 7.865c-1.756 1.552-2.866 3.306-3.307 4.08Z",
      ],
      person: ["M12 2.5a5.5 5.5 0 0 1 3.096 10.047 9.005 9.005 0 0 1 5.9 8.181.75.75 0 1 1-1.499.044 7.5 7.5 0 0 0-14.993 0 .75.75 0 0 1-1.5-.045 9.005 9.005 0 0 1 5.9-8.18A5.5 5.5 0 0 1 12 2.5ZM8 8a4 4 0 1 0 8 0 4 4 0 0 0-8 0Z"],
    };
    // [principle, icon, admin-auditable controls]
    const RAI = [
      ["Fairness", "law", ["instructions in a PR", "staged: true"]],
      ["Reliability & safety", "shield", ["threat detection", "max: 1"]],
      ["Privacy & security", "lock", ["read-only token", "min-integrity"]],
      ["Inclusiveness", "people", ["plain Markdown", "any engine"]],
      ["Transparency", "eye", ["AI-generated footer", "gh aw audit"]],
      ["Accountability", "person", ["on.manual-approval", "on.roles"]],
    ];
    const N = 3;
    const HX = 960,
      HY = 584,
      HR = 90;
    const rowY = i => 384 + i * 80;
    const routes = RAI.map((_, i) => {
      const y = rowY(i);
      return svgElement("g", { class: "rai-rt", "data-i": i, "--i": i }, svgElement("path", { d: `M584 ${y} C760 ${y} 760 ${HY} ${HX - HR - 6} ${HY}` }), svgElement("path", { d: `M${HX + HR + 6} ${HY} C1160 ${HY} 1160 ${y} 1336 ${y}` }));
    });
    const fig = h(
      "div",
      { class: "rai-fig" },
      svgElement(
        "svg",
        { viewBox: "0 0 1920 1080", "aria-hidden": "true" },
        routes,
        svgElement(
          "g",
          { class: "rai-hub" },
          svgElement("circle", { cx: HX, cy: HY, r: HR }),
          svgElement("clipPath", { id: "raiClip" }, svgElement("circle", { cx: HX, cy: HY, r: HR - 8 })),
          svgElement("image", { class: "rai-hub-i", href: "assets/avatars/ducky.jpg", x: HX - HR + 8, y: HY - HR + 8, width: 2 * (HR - 8), height: 2 * (HR - 8), "clip-path": "url(#raiClip)" }),
          svgElement("text", { class: "rai-hub-n", x: HX, y: HY - HR - 52 }, "Workflow owner"),
          svgElement("text", { class: "rai-hub-r", x: HX, y: HY - HR - 20 }, "reviews · approves · audits")
        ),
        svgElement(
          "g",
          { class: "rai-ag" },
          svgElement("path", { class: "rai-prop", d: `M${HX} 850 L${HX} ${HY + HR + 16}` }),
          svgElement("polygon", { points: `${HX - 9},${HY + HR + 24} ${HX},${HY + HR + 8} ${HX + 9},${HY + HR + 24}` }),
          svgElement("text", { class: "rai-prop-t", x: HX + 18, y: 780 }, "proposes"),
          svgElement("rect", { x: HX - 120, y: 850, width: 240, height: 60, rx: 14 }),
          svgElement("text", { class: "rai-ag-n", x: HX, y: 890 }, "Agent"),
          svgElement("path", { class: "rai-no", d: `M${HX + 120} 880 L1300 880` }),
          svgElement("path", { class: "rai-x", d: "M1304 868 L1328 892 M1328 868 L1304 892" }),
          svgElement("text", { class: "rai-no-t", x: HX + 140, y: 864 }, "no direct write")
        )
      )
    );
    let s = 0,
      sel = -1;
    const left = RAI.map(([name, ic], i) =>
      h(
        "button",
        {
          class: "rai-p",
          type: "button",
          style: `top:${rowY(i) - 32}px`,
          "--i": i,
          "aria-pressed": "false",
          title: `${name}: highlight its route`,
          onclick: () => (pick(sel === i ? -1 : i), sfx.step()),
        },
        glyph(ICON[ic], { "aria-hidden": "true" }),
        h("span", {}, name)
      )
    );
    const right = RAI.map(([, , ctl], i) =>
      h(
        "div",
        { class: "rai-c", style: `top:${rowY(i) - 32}px`, "--i": i },
        ctl.map(c => h("code", {}, c))
      )
    );
    const el = h(
      "section",
      { class: "slide rai" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Responsible AI, owned by people"), h("h2", {}, letters("People stay accountable: "), h("br"), letters("the agent only proposes", "l-grad"))),
      h("div", { class: "rai-lab rai-lab-l" }, "PRINCIPLE"),
      h("div", { class: "rai-lab rai-lab-r" }, "CONTROL THE OWNER CAN AUDIT"),
      fig,
      left,
      right,
      h("div", { class: "rai-foot" }, h("b", {}, "Safeguards, not guarantees"), " · nothing certifies an output is accurate or fair; owners trial, review and monitor")
    );
    const routeEls = [...fig.querySelectorAll(".rai-rt")];
    const pick = n => {
      sel = n;
      el.classList.toggle("pick", n >= 0);
      routeEls.forEach((g, i) => g.classList.toggle("on", i === n));
      left.forEach((b, i) => {
        b.classList.toggle("on", i === n);
        b.setAttribute("aria-pressed", String(i === n));
      });
      right.forEach((r, i) => r.classList.toggle("on", i === n));
    };
    const show = n => {
      s = n;
      el.classList.toggle("lit", s >= 1);
      el.classList.toggle("agent", s >= 2);
      el.classList.toggle("own", s >= 3);
    };
    return {
      id: "responsible-ai",
      group: "security",
      evidence: {
        kind: "issue",
        title: "A real staged, screened workflow",
        file: "Issue #44185 · Designer Drift AuditDesigner Drift Report — 2026-07-08",
        outcome: "Fixed by Copilot · PR #44209 merged",
        first: 11,
        lines: [
          "- **Missing from**: `SKILL.md` (Safe Output Mapping table)",
          "- **Details**: `dismiss-pull-request-review` is a registered safe output type but has no entry in the designer Safe Output Mapping table",
          '- **Suggested fix**: Add a row to the Safe Output Mapping table: `"dismiss a PR review"` → `dismiss-pull-request-review`',
          "",
          "#### Missing Network Ecosystem Identifiers (15)",
          "- **Source**: `.github/aw/network.md` (Ecosystem Identifiers table)",
          "- **Missing from**: `SKILL.md` (Network Mapping table)",
          "- **Details**: The following identifiers exist in `network.md` but have no designer mapping entry:",
        ],
        mark: [11],
        note: "Designer Drift Audit opened this issue; Copilot fixed it in a merged pull request (#44209).",
        href: "https://github.com/github/gh-aw/issues/44185",
        source: {
          kind: "yaml",
          file: ".github/workflows/designer-drift-audit.md",
          first: 20,
          lines: ["safe-outputs:", "  # Keep preview-only until independent review is enforced for protected instructions.", "  staged: true", "  threat-detection:", "    report-as-issue: false"],
          mark: [22, 23],
          note: "Staged mode keeps this workflow's writes preview-only while owners review it, and threat detection still screens each proposal.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/designer-drift-audit.md?plain=1#L20-L24",
        },
      },
      notes:
        "What: The six Microsoft Responsible AI principles, each wired through the workflow owner to a control that owner can read and audit: reviewed instructions and staged mode, threat detection and write limits, a read-only token and min-integrity, plain Markdown on any engine, AI-generated footers and gh aw audit, manual approval and role gates. Space steps: routes, the agent, the owner. Click a principle to trace its route.\nWhy: The security band assumes the agent is compromised, so someone must answer for what it does. The agent only proposes through safe outputs; it has no write path of its own, so every outcome traces to a person who owns the config and approves impactful writes. These are safeguards, not guarantees: a safe output does not mean a person approved it, and nothing certifies accuracy or fairness.\nWhen: Before rollout, name each workflow's owner, trial it with staged: true on representative inputs, and gate impactful writes with manual-approval environments or required reviews.",
      enter(dir) {
        pick(-1);
        show(dir < 0 ? N : 0);
      },
      steps: () => [s, N],
      onNext() {
        if (s < N) {
          show(s + 1);
          sfx.step();
          return true;
        }
        return false;
      },
      onPrev() {
        if (s > 0) {
          show(s - 1);
          sfx.step();
          return true;
        }
        return false;
      },
      el,
    };
  },
});
