/* global CracktroSim */
// Illustrative model, not usage data: a stateless model re-reads the whole conversation on every turn.
(() => {
  const turns = 20;
  const base = 12; // system prompt, tools and task, in thousands of tokens
  const limit = 128;
  const summary = 16; // context left after a forced compaction

  function run(tool) {
    const context = [];
    const fresh = [];
    const billed = [];
    let size = base;
    let written = base;
    let total = 0;
    let compactions = 0;
    for (let turn = 1; turn <= turns; turn++) {
      size += tool;
      written += tool;
      if (size > limit) {
        size = summary + tool;
        compactions++;
      }
      total += size;
      context.push(size);
      fresh.push(written);
      billed.push(total);
    }
    return { context, fresh, billed, compactions };
  }

  CracktroSim.simulator({
    service: "ghaw.sim.v1.ContextWindow",
    model: "event-driven",
    capabilities: { deterministic: true },
    types: {
      Input: { tool: [1, "uint32"] },
      State: {
        window: [1, "uint32"],
        scale: [2, "uint32"],
        compactions: [3, "uint32"],
        context: [4, "uint32", "repeated"],
        fresh: [5, "uint32", "repeated"],
        billed: [6, "uint32", "repeated"],
      },
    },
    input: "Input",
    inputs: { tool: { label: "Tool output per turn (k tokens)", min: 1, max: 16, default: 8 } },
    state: "State",
    init: () => ({ window: limit, scale: Math.max(...Array.from({ length: 16 }, (_, i) => run(i + 1).billed[turns - 1])) }),
    // Each input simulates the complete session; there is no wall-clock loop.
    step: () => false,
    onInput(state, { tool }) {
      Object.assign(state, run(tool));
    },
    publicState: state => state,
  });
})();
