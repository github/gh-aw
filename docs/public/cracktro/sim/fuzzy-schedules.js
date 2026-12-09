/* global CracktroSim */
// Illustrative comparison: jobs are identical; only their arrival times change.
(() => {
  const runs = 12;
  const duration = 4;

  function waitingByMinute(slots, staggered) {
    const finish = Array(runs * duration + 1).fill(0);
    const history = [];
    let busy = 0;
    let waiting = 0;
    for (let minute = 0; minute < finish.length; minute++) {
      busy -= finish[minute];
      waiting += staggered ? Number(minute < runs) : minute === 0 ? runs : 0;
      const start = Math.min(waiting, slots - busy);
      if (start) finish[minute + duration] = start;
      waiting -= start;
      busy += start;
      history.push(waiting);
    }
    return history;
  }

  CracktroSim.simulator({
    service: "ghaw.sim.v1.FuzzySchedules",
    model: "event-driven",
    capabilities: { deterministic: true },
    types: {
      Input: { slots: [1, "uint32"] },
      State: { runs: [1, "uint32"], duration: [2, "uint32"], fixed: [3, "uint32", "repeated"], staggered: [4, "uint32", "repeated"] },
    },
    input: "Input",
    inputs: { slots: { label: "Runner slots", min: 1, max: runs, default: duration } },
    state: "State",
    init: () => ({ runs, duration }),
    // Each input simulates both complete timelines; there is no wall-clock loop.
    step: () => false,
    onInput(state, { slots }) {
      state.fixed = waitingByMinute(slots, false);
      state.staggered = waitingByMinute(slots, true);
    },
    publicState: state => state,
  });
})();
