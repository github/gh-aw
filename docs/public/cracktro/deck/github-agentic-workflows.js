window.CracktroDeck.slide({
  id: "github-agentic-workflows",
  scope: true,
  build: ({ h, letters, resetIndex }) => {
    // Title
    resetIndex();
    return {
      group: "intro",
      notes:
        "What: The title slide: GitHub Agentic Workflows (gh-aw), coding agents that run inside GitHub Actions, written as Markdown files and fenced by guardrails.\nWhy: Teams already trust Actions for CI/CD; gh-aw reuses that runner, permission model and audit trail instead of introducing a separate agent platform.\nWhen: Use it as the frame for the talk: everything that follows covers how a workflow is written, how it is kept safe, what it costs and what it delivers.",
      el: h("section", { class: "slide" }, h("div", { class: "title-wrap" }, h("h1", { class: "title" }, letters("GitHub"), letters("Agentic", "l-grad"), letters("Workflows", "l-out")))),
    };
  },
});
