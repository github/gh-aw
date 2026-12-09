/* global CracktroSim */
// Illustrative prices, not billing data: cache reads cost 0.1×, cache writes 1.25×, uncached input 1×.
(() => {
  const turns = 20;
  const segments = [4, 10, 4]; // system prompt, tool list, task instructions (k tokens)
  const growth = 6; // conversation tokens appended per turn
  const READ = 0.1;
  const WRITE = 1.25;

  function run(volatile) {
    const prefix = segments.slice(0, volatile).reduce((a, b) => a + b, 0);
    const cached = [];
    const uncached = [];
    let withCache = 0;
    let withoutCache = 0;
    let previous = 0;
    for (let turn = 1; turn <= turns; turn++) {
      const size = segments.reduce((a, b) => a + b, 0) + growth * turn;
      const hit = turn === 1 ? 0 : volatile >= segments.length ? previous : prefix;
      cached.push(hit);
      uncached.push(size - hit);
      withCache += hit * READ + (size - hit) * WRITE;
      withoutCache += size;
      previous = size;
    }
    const read = cached.reduce((a, b) => a + b, 0);
    return {
      cached,
      uncached,
      withCache: Math.round(withCache),
      withoutCache,
      hitRate: Math.round((100 * read) / (read + uncached.reduce((a, b) => a + b, 0))),
    };
  }

  CracktroSim.simulator({
    service: "ghaw.sim.v1.PromptCache",
    model: "event-driven",
    capabilities: { deterministic: true },
    types: {
      Input: { volatile: [1, "uint32"] },
      State: {
        withCache: [1, "uint32"],
        withoutCache: [2, "uint32"],
        hitRate: [3, "uint32"],
        cached: [4, "uint32", "repeated"],
        uncached: [5, "uint32", "repeated"],
      },
    },
    input: "Input",
    // 0 system prompt, 1 tool list, 2 task instructions, 3 nowhere (append-only prompt).
    inputs: { volatile: { label: "Timestamp position", min: 0, max: segments.length, default: 0 } },
    state: "State",
    init: () => ({}),
    step: () => false,
    onInput(state, { volatile }) {
      Object.assign(state, run(volatile));
    },
    publicState: state => state,
  });
})();
