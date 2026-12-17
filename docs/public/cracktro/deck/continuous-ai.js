window.CracktroDeck.slide({
  id: "continuous-ai",
  scope: true,
  build: ({ glyph, h, letters, resetIndex }) => {
    // Continuous AI: GitHub Next's definition of the category, its CI/CD lineage, eight example workloads and their shared traits
    resetIndex();
    // Primer Octicons 24px paths (© GitHub, Inc., MIT license); the shared OCTI table is CracktroDeck.aw.icons.
    const CAI_ICON = {
      book: [
        "M0 3.75A.75.75 0 0 1 .75 3h7.497c1.566 0 2.945.8 3.751 2.014A4.495 4.495 0 0 1 15.75 3h7.5a.75.75 0 0 1 .75.75v15.063a.752.752 0 0 1-.755.75l-7.682-.052a3 3 0 0 0-2.142.878l-.89.891a.75.75 0 0 1-1.061 0l-.902-.901a2.996 2.996 0 0 0-2.121-.879H.75a.75.75 0 0 1-.75-.75Zm12.75 15.232a4.503 4.503 0 0 1 2.823-.971l6.927.047V4.5h-6.75a3 3 0 0 0-3 3ZM11.247 7.497a3 3 0 0 0-3-2.997H1.5V18h6.947c1.018 0 2.006.346 2.803.98Z",
      ],
      sparkle: [
        "M11.296 1.924c.24-.656 1.168-.656 1.408 0l.717 1.958a11.25 11.25 0 0 0 6.697 6.697l1.958.717c.657.24.657 1.168 0 1.408l-1.958.717a11.25 11.25 0 0 0-6.697 6.697l-.717 1.958c-.24.657-1.168.657-1.408 0l-.717-1.958a11.25 11.25 0 0 0-6.697-6.697l-1.958-.717c-.656-.24-.656-1.168 0-1.408l1.958-.717a11.25 11.25 0 0 0 6.697-6.697l.717-1.958Z",
      ],
      tag: [
        "M7.75 6.5a1.25 1.25 0 1 0 0 2.5 1.25 1.25 0 0 0 0-2.5Z",
        "M2.5 1h8.44a1.5 1.5 0 0 1 1.06.44l10.25 10.25a1.5 1.5 0 0 1 0 2.12l-8.44 8.44a1.5 1.5 0 0 1-2.12 0L1.44 12A1.497 1.497 0 0 1 1 10.94V2.5A1.5 1.5 0 0 1 2.5 1Zm0 1.5v8.44l10.25 10.25 8.44-8.44L10.94 2.5Z",
      ],
      note: [
        "M0 4.75C0 3.784.784 3 1.75 3h20.5c.966 0 1.75.784 1.75 1.75v14.5A1.75 1.75 0 0 1 22.25 21H1.75A1.75 1.75 0 0 1 0 19.25Zm1.75-.25a.25.25 0 0 0-.25.25v14.5c0 .138.112.25.25.25h20.5a.25.25 0 0 0 .25-.25V4.75a.25.25 0 0 0-.25-.25Z",
        "M5 8.75A.75.75 0 0 1 5.75 8h11.5a.75.75 0 0 1 0 1.5H5.75A.75.75 0 0 1 5 8.75Zm0 4a.75.75 0 0 1 .75-.75h5.5a.75.75 0 0 1 0 1.5h-5.5a.75.75 0 0 1-.75-.75Z",
      ],
      alert: [
        "M13 17.5a1 1 0 1 1-2 0 1 1 0 0 1 2 0Zm-.25-8.25a.75.75 0 0 0-1.5 0v4.5a.75.75 0 0 0 1.5 0v-4.5Z",
        "M9.836 3.244c.963-1.665 3.365-1.665 4.328 0l8.967 15.504c.963 1.667-.24 3.752-2.165 3.752H3.034c-1.926 0-3.128-2.085-2.165-3.752Zm3.03.751a1.002 1.002 0 0 0-1.732 0L2.168 19.499A1.002 1.002 0 0 0 3.034 21h17.932a1.002 1.002 0 0 0 .866-1.5L12.866 3.994Z",
      ],
      shield: [
        "M16.53 9.78a.75.75 0 0 0-1.06-1.06L11 13.19l-1.97-1.97a.75.75 0 0 0-1.06 1.06l2.5 2.5a.75.75 0 0 0 1.06 0l5-5Z",
        "m12.54.637 8.25 2.675A1.75 1.75 0 0 1 22 4.976V10c0 6.19-3.771 10.704-9.401 12.83a1.704 1.704 0 0 1-1.198 0C5.77 20.705 2 16.19 2 10V4.976c0-.758.489-1.43 1.21-1.664L11.46.637a1.748 1.748 0 0 1 1.08 0Zm-.617 1.426-8.25 2.676a.249.249 0 0 0-.173.237V10c0 5.46 3.28 9.483 8.43 11.426a.199.199 0 0 0 .14 0C17.22 19.483 20.5 15.461 20.5 10V4.976a.25.25 0 0 0-.173-.237l-8.25-2.676a.253.253 0 0 0-.154 0Z",
      ],
      heart: [
        "m12 20.703.343.667a.748.748 0 0 1-.686 0l-.003-.002-.007-.003-.025-.013a31.138 31.138 0 0 1-5.233-3.576C3.8 15.573 1 12.332 1 8.514v-.001C1 5.053 3.829 2.5 6.736 2.5 9.03 2.5 10.881 3.726 12 5.605 13.12 3.726 14.97 2.5 17.264 2.5 20.17 2.5 23 5.052 23 8.514c0 3.818-2.801 7.06-5.389 9.262a31.148 31.148 0 0 1-5.233 3.576l-.025.013-.007.003-.002.001ZM6.736 4C4.657 4 2.5 5.88 2.5 8.514c0 3.107 2.324 5.96 4.861 8.12a29.655 29.655 0 0 0 4.566 3.175l.073.041.073-.04c.271-.153.661-.38 1.13-.674.94-.588 2.19-1.441 3.436-2.502 2.537-2.16 4.861-5.013 4.861-8.12C21.5 5.88 19.343 4 17.264 4c-2.106 0-3.801 1.389-4.553 3.643a.751.751 0 0 1-1.422 0C10.537 5.389 8.841 4 6.736 4Z",
      ],
      a11y: [
        "M13.974 8.114a3.573 3.573 0 1 0-3.947 0c-.302.21-.57.467-.79.762H3.708a.75.75 0 1 0 0 1.5h4.885a2.93 2.93 0 0 0-.026.188l-.814 7.267-.499 4.142a.75.75 0 1 0 1.49.18l.42-3.486h5.67l.42 3.485a.75.75 0 0 0 1.49-.18l-.5-4.142-.813-7.266a3.502 3.502 0 0 0-.026-.188h4.885a.75.75 0 1 0 0-1.5h-5.527a3.466 3.466 0 0 0-.79-.762Zm.099-2.979a2.073 2.073 0 1 1-4.146 0 2.073 2.073 0 0 1 4.146 0Zm-.131 5.596.72 6.436H9.338l.72-6.436a1.954 1.954 0 0 1 3.884 0Z",
      ],
      people: [
        "M3.5 8a5.5 5.5 0 1 1 8.596 4.547 9.005 9.005 0 0 1 5.9 8.18.751.751 0 0 1-1.5.045 7.5 7.5 0 0 0-14.993 0 .75.75 0 0 1-1.499-.044 9.005 9.005 0 0 1 5.9-8.181A5.496 5.496 0 0 1 3.5 8ZM9 4a4 4 0 1 0 0 8 4 4 0 0 0 0-8Zm8.29 4c-.148 0-.292.01-.434.03a.75.75 0 1 1-.212-1.484 4.53 4.53 0 0 1 3.38 8.097 6.69 6.69 0 0 1 3.956 6.107.75.75 0 0 1-1.5 0 5.193 5.193 0 0 0-3.696-4.972l-.534-.16v-1.676l.41-.209A3.03 3.03 0 0 0 17.29 8Z",
      ],
      sliders: [
        "M11 18.25a.75.75 0 0 1 .75-.75h8.5a.75.75 0 0 1 0 1.5h-8.5a.75.75 0 0 1-.75-.75Zm-8-12a.75.75 0 0 1 .75-.75h7.5a.75.75 0 0 1 0 1.5h-7.5A.75.75 0 0 1 3 6.25Zm13 6a.75.75 0 0 1 .75-.75h3.5a.75.75 0 0 1 0 1.5h-3.5a.75.75 0 0 1-.75-.75ZM8.75 16a.75.75 0 0 1 .75.75v3a.75.75 0 0 1-1.5 0v-3a.75.75 0 0 1 .75-.75Z",
        "M3 18.25a.75.75 0 0 1 .75-.75h4.5a.75.75 0 0 1 0 1.5h-4.5a.75.75 0 0 1-.75-.75Zm0-6a.75.75 0 0 1 .75-.75h8.5a.75.75 0 0 1 0 1.5h-8.5a.75.75 0 0 1-.75-.75ZM16.75 10a.75.75 0 0 1 .75.75v3a.75.75 0 0 1-1.5 0v-3a.75.75 0 0 1 .75-.75ZM14 6.25a.75.75 0 0 1 .75-.75h5.5a.75.75 0 0 1 0 1.5h-5.5a.75.75 0 0 1-.75-.75ZM11.25 4a.75.75 0 0 1 .75.75v3a.75.75 0 0 1-1.5 0v-3a.75.75 0 0 1 .75-.75Z",
      ],
    };
    const caiIcon = n => glyph(CAI_ICON[n], { "aria-hidden": "true" });
    // [name, icon, colour, illustrative trigger]
    const CAI = [
      ["Documentation", "book", "#3fb950", "on: push · main"],
      ["Code Improvement", "sparkle", "#3fb950", "on: schedule · daily"],
      ["Triage", "tag", "#3fb950", "on: issues · opened"],
      ["Summarization", "note", "#3fb950", "on: schedule · weekly"],
      ["Fault Analysis", "alert", "#3fb950", "on: workflow_run · failure"],
      ["Quality", "shield", "#3fb950", "on: pull_request"],
      ["Team Motivation", "heart", "#3fb950", "on: release · published"],
      ["Accessibility", "a11y", "#3fb950", "on: pull_request · docs/**"],
    ];
    const TRAITS = ["automatable", "repetitive", "collaborative", "integrated", "auditable", "many variants", "event-triggered"];
    const caiCards = CAI.map(([name, icon, c, on], i) => h("div", { class: "cai-card", "--c": c, "--i": i }, caiIcon(icon), h("b", {}, name), h("code", {}, on)));
    const CAI_STEP = 1700,
      CAI_START = 1800;
    let caiT0 = 0,
      caiHot = -1;
    return {
      group: "platform",
      under: "continuous-ai",
      enter() {
        caiT0 = CracktroDeck.now();
        caiHot = -1;
        caiCards.forEach(c => c.classList.remove("hot"));
      },
      tick() {
        const u = CracktroDeck.now() - caiT0 - CAI_START,
          k = u < 0 ? -1 : Math.floor(u / CAI_STEP) % caiCards.length;
        if (k === caiHot) return;
        if (caiHot >= 0) caiCards[caiHot].classList.remove("hot");
        if (k >= 0) caiCards[k].classList.add("hot");
        caiHot = k;
      },
      notes:
        "What: Eight example workloads from GitHub Next's Continuous AI project page, such as documentation, triage, fault analysis and accessibility. The triggers on each card are illustrative, not from the page.\nWhy: Continuous AI, named after CI/CD, is a category, not a GitHub product: automated AI that supports team collaboration on any platform. It targets collective impact over individual speed, keeps teams in control of models and invocation, and is mostly scripted, agent-like work with human oversight.\nWhen: Look for repetitive, auditable, event-triggered team chores; gh-aw builds them on GitHub Actions.",
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "cai-head" }, h("div", { class: "kicker" }, "GitHub Next · a category, not a product"), h("h2", {}, letters("Continuous AI", "l-grad"))),
        h(
          "div",
          { class: "cai-line" },
          h("div", { class: "cai-step", "--i": 0 }, h("b", {}, "CI"), h("span", {}, "integrate")),
          h("div", { class: "cai-arr", "--i": 1 }, "→"),
          h("div", { class: "cai-step", "--i": 2 }, h("b", {}, "CD"), h("span", {}, "deploy")),
          h("div", { class: "cai-arr", "--i": 3 }, "→"),
          h("div", { class: "cai-step now", "--i": 4 }, h("b", {}, "Continuous AI"), h("span", {}, "collaborate"))
        ),
        h("div", { class: "cai-years" }, "a 30+ year story, like CI/CD"),
        h("div", { class: "cai-def" }, h("p", {}, "Any use of ", h("b", {}, "automated AI"), " to support ", h("b", {}, "software collaboration"), ".")),
        h("div", { class: "cai-grid" }, caiCards),
        h(
          "div",
          { class: "cai-traits" },
          h("span", {}, "What they share"),
          TRAITS.map((t, i) => h("em", { "--i": i }, t))
        ),
        h("div", { class: "cai-foot" }, h("div", { "--i": 0 }, caiIcon("people"), "For the team, not the individual"), h("div", { "--i": 1 }, caiIcon("sliders"), "Teams stay in control"))
      ),
    };
  },
});
