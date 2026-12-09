/* global CracktroSim */
// Illustrative prices, not billing data: the small model costs 0.25× the large one; caches are per model.
(() => {
  const turns = 24;
  const base = 30; // system prompt, tools and task (k tokens)
  const growth = 5; // tokens appended per turn
  const handoff = 6; // summary passed to a fresh session
  const SMALL = 0.25;
  const READ = 0.1;
  const WRITE = 1.25;

  // One cached turn: the previous context is read from cache and the new tokens are written to it.
  const turn = (size, previous) => previous * READ + (size - previous) * WRITE;
  const round = values => values.map(v => Math.round(v));

  function run(at) {
    const stay = [];
    const swap = [];
    const fresh = [];
    let a = 0;
    let b = 0;
    let c = 0;
    for (let t = 1; t <= turns; t++) {
      const size = base + growth * (t - 1);
      const big = turn(size, t > 1 ? size - growth : 0);
      a += big;
      if (t < at) {
        b += big;
        c += big;
      } else {
        // The small model has never seen this prefix, so the switch turn writes the whole context again.
        b += SMALL * (t === at ? turn(size, 0) : big);
        const k = t - at;
        const small = base + handoff + growth * k;
        c += SMALL * turn(small, k ? small - growth : 0);
      }
      stay.push(a);
      swap.push(b);
      fresh.push(c);
    }
    return { stay: round(stay), swap: round(swap), fresh: round(fresh) };
  }

  CracktroSim.simulator({
    service: "ghaw.sim.v1.ModelSwitch",
    model: "event-driven",
    capabilities: { deterministic: true },
    types: {
      Input: { at: [1, "uint32"] },
      State: {
        scale: [1, "uint32"],
        stay: [2, "uint32", "repeated"],
        swap: [3, "uint32", "repeated"],
        fresh: [4, "uint32", "repeated"],
      },
    },
    input: "Input",
    inputs: { at: { label: "Switch at turn", min: 2, max: turns, default: 23 } },
    state: "State",
    init: () => ({ scale: Math.max(...Array.from({ length: turns - 1 }, (_, i) => Math.max(...run(i + 2).swap))) }),
    step: () => false,
    onInput(state, { at }) {
      Object.assign(state, run(at));
    },
    publicState: state => state,
  });
})();
