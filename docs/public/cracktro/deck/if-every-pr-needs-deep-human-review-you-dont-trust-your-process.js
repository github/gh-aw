window.CracktroDeck.slide({
  id: "if-every-pr-needs-deep-human-review-you-dont-trust-your-process",
  scope: true,
  build: ({ aw, resetIndex, sfx }) => {
    // Trust the process: deep human review on every PR means the process is not trusted
    resetIndex();
    return aw.concept({
      group: "trust",
      notes:
        "What: An illustrative race: a one-hour human review on the left lands one change, while a thirty-second skim on the right lands dozens, because checks, agent reviewers, tests and safe outputs already did the deep work.\nWhy: If every pull request needs a deep human review, you do not trust your process, and adding reviewers does not scale. Improve the process until a skim is enough.\nWhen: Ask this when review becomes your bottleneck: which checks would let you skim this change with confidence?",
      layout: "center",
      kicker: "Trust the process",
      problem: "If every PR needs deep human review, you don\u2019t trust your process.",
      visual: aw.race({
        slow: { label: "1h review", ms: 7200 },
        fast: { label: "30sec skim", ms: 400 },
        onFast: n => n % 3 || sfx.pop(n % 8),
        onSlow: () => sfx.step(),
      }),
      answer: ["Improve your process.", "Accelerate your factory."],
      mascot: "assets/avatars/mona-full.png",
    });
  },
});
