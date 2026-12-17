window.CracktroDeck.slide({
  id: "stop-manually-translating-intent-into-code",
  scope: true,
  build: ({ aw, resetIndex }) => {
    // The factory mindset: engineer processes, not code
    resetIndex();
    return aw.concept({
      group: "mindset",
      notes:
        "What: A concept slide: the problem, manually translating intent into code, and the answer, engineering processes that produce trusted features.\nWhy: When agents write much of the code, leverage moves to the process around them: recurring maintenance, documentation, testing and review that run without someone hand-holding each change.\nWhen: Adopt this framing once a task recurs: design the factory and let the factory build the software. The next band shows concrete processes.",
      kicker: "The factory mindset",
      problem: "Stop manually translating intent into code.",
      answer: "Engineer processes that create trusted features.",
      visual: aw.tiles(),
    });
  },
});
