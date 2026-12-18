window.CracktroDeck.slide({
  id: "runner-queue-simulation",
  scope: true,
  build: ({ h, letters, resetIndex, svgElement }) => {
    resetIndex();
    // Illustrative model on Cracktro's discrete-event pipeline worker: identical four-minute runs pass a
    // release stage (all at once, or one per minute) into a shared pool of runner slots.
    const RUNS = 12;
    const DURATION = 4;
    const MINUTES = RUNS * DURATION;
    const MIN_SLOTS = 1;
    const DEFAULT_SLOTS = 4;
    const slots = h("input", { id: "fzs-slots", type: "range", min: MIN_SLOTS, max: RUNS, step: 1, value: DEFAULT_SLOTS, "aria-describedby": "fzs-assumptions", disabled: "" });
    const capacity = h("b", { class: "fzs-sim-capacity", "aria-hidden": "true" }, "–");
    const assumptions = h("p", { id: "fzs-assumptions", class: "fzs-sim-assumptions" });
    const stops = Array.from({ length: RUNS - MIN_SLOTS + 1 }, (_, i) => h("span", {}, String(MIN_SLOTS + i)));
    const ticks = h("div", { class: "fzs-sim-ticks", "aria-hidden": "true" }, ...stops);
    const status = h("p", { class: "fzs-sim-status", role: "status" });
    const queueCard = (title, description) => {
      const peak = h("output", { "aria-label": `${title} peak waiting`, "aria-live": "off" }, "–");
      const path = svgElement("path", {});
      const labels = svgElement("g", {});
      const chart = svgElement("svg", { class: "fzs-sim-chart", viewBox: "0 0 700 264", "aria-hidden": "true" }, labels, path);
      return {
        el: h("div", { class: "fzs-sim-card" }, h("header", {}, h("div", {}, h("h3", {}, title), h("p", {}, description)), h("div", { class: "fzs-sim-peak" }, peak, "peak waiting")), chart),
        draw(history, runs, minutes) {
          const x = t => 55 + (620 * t) / minutes;
          const y = n => 204 - (168 * n) / runs;
          if (!labels.hasChildNodes()) {
            for (const fraction of [0, 1 / 3, 2 / 3, 1]) {
              const n = Math.round(runs * fraction);
              labels.append(svgElement("line", { x1: x(0), x2: x(minutes), y1: y(n), y2: y(n) }), svgElement("text", { x: 42, y: y(n) + 6, "text-anchor": "end" }, n));
            }
            for (const fraction of [0, 1 / 4, 1 / 2, 3 / 4, 1]) {
              const t = Math.round(minutes * fraction);
              labels.append(svgElement("text", { x: x(t), y: 228, "text-anchor": "middle" }, t));
            }
            labels.append(svgElement("text", { x: 0, y: 18 }, "Runs waiting"), svgElement("text", { x: 365, y: 255, "text-anchor": "middle" }, "Elapsed minutes"));
          }
          path.setAttribute("d", history.map((n, t) => (t ? `H${x(t)}V${y(n)}` : `M${x(0)} ${y(n)}`)).join(" "));
          peak.textContent = String(Math.max(...history));
        },
      };
    };
    const fixed = queueCard("Fixed schedule", "All runs arrive at once");
    const staggered = queueCard("Staggered schedule", "One run arrives each minute");
    const comparison = h("div", { class: "fzs-sim-cards", hidden: "" }, fixed.el, staggered.el);
    const simulationView = h(
      "div",
      { class: "fzs-sim", role: "region", "aria-label": "Runner queue simulation" },
      h("div", { class: "fzs-sim-control" }, h("div", {}, h("label", { for: "fzs-slots" }, "Runner slots"), h("p", { "aria-hidden": "true" }, "Drag or use arrow keys")), h("div", {}, slots, ticks), capacity),
      h("div", { class: "fzs-sim-feedback" }, status, assumptions),
      comparison
    );
    const pipeline = releaseWorkers => ({
      ...window.CracktroSim?.pipeline({
        stages: [
          { name: "Release", serviceTime: 1, workers: releaseWorkers },
          { name: "Runners", serviceTime: DURATION, workers: DEFAULT_SLOTS },
        ],
      }),
      delivery: { mode: "queue" },
    });
    const runnersWaiting = state => state.stages[1].queued;
    // Seeks one model to an exact minute and resolves with the snapshot published there.
    const at = (sim, time) => {
      let off;
      const snapshot = new Promise(resolve => {
        off = sim.subscribe(s => {
          if (s.runId === sim.runId && s.position.time === time) resolve(s.state);
        });
      });
      return sim
        .seek({ time })
        .then(() => snapshot)
        .finally(() => off());
    };
    const reducedMotion = () => window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    let live = null;
    let run = 0;
    let selectedStop;
    const fail = error => {
      live = null;
      run++;
      console.error("Fuzzy schedules simulation:", error);
      slots.disabled = true;
      comparison.hidden = true;
      assumptions.textContent = "";
      status.textContent = "Could not load the runner simulation. Reload this slide to try again. If you’re using a local preview, restart its server before reloading.";
    };
    const play = async count => {
      const sims = live;
      if (!sims) return;
      const token = ++run;
      capacity.textContent = String(count);
      slots.style.setProperty("--fzs-fill", String((count - MIN_SLOTS) / (RUNS - MIN_SLOTS)));
      selectedStop?.classList.remove("on");
      selectedStop = stops[count - MIN_SLOTS];
      selectedStop.classList.add("on");
      const history = { fixed: [], staggered: [] };
      try {
        for (const sim of [sims.fixed, sims.staggered]) {
          await sim.reset();
          await sim.call("SetWorkers", { name: "Runners", workers: count });
          await sim.call("Inject", { count: RUNS });
        }
        if (token !== run) return;
        status.textContent = "Simulating both schedules…";
        comparison.hidden = false;
        // The release stage hands runs over from minute 1, so minute m of the chart is model time m + 1.
        for (let minute = 0; minute <= MINUTES; minute++) {
          const [a, b] = await Promise.all([at(sims.fixed, minute + 1), at(sims.staggered, minute + 1)]);
          if (token !== run) return;
          history.fixed.push(runnersWaiting(a));
          history.staggered.push(runnersWaiting(b));
          fixed.draw(history.fixed, RUNS, MINUTES);
          staggered.draw(history.staggered, RUNS, MINUTES);
          if (!reducedMotion()) await new Promise(resolve => setTimeout(resolve, 90));
          if (token !== run) return;
        }
      } catch (error) {
        if (token === run && live === sims) fail(error);
        return;
      }
      status.textContent = history.staggered.some(Boolean) ? "Both schedules queue." : history.fixed.some(Boolean) ? "Only the fixed schedule queues." : "Neither schedule queues.";
    };
    slots.addEventListener("input", () => play(Number(slots.value)));
    const reset = () => {
      live = null;
      run++;
      slots.disabled = true;
      comparison.hidden = true;
      capacity.textContent = "–";
      assumptions.textContent = "";
      slots.value = String(DEFAULT_SLOTS);
      slots.style.removeProperty("--fzs-fill");
      selectedStop?.classList.remove("on");
      selectedStop = undefined;
      status.textContent = "Loading runner simulation…";
    };
    const slide = {
      id: "runner-queue-simulation",
      group: "engineering",
      under: "schedules",
      notes:
        "What: An illustrative comparison, not runner telemetry. Twelve four-minute runs arrive all at once or one per minute; both schedules have the same number of runner slots.\nWhy: At four slots the fixed schedule queues eight runs, while staggered runs start immediately. Staggering changes when work arrives, not how much work the runners do.\nWhen: Lower capacity to three slots. Both schedules now queue, but staggering keeps the peak smaller. Use fuzzy schedules to spread bursts, not as a substitute for capacity. The queues come from Cracktro's discrete-event pipeline worker, stepped minute by minute.",
      enter: reset,
      leave: reset,
      el: h(
        "section",
        { class: "slide fzs fzs-simulation" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Illustrative simulation · not runner telemetry"), h("h2", {}, letters("Staggering "), letters("cuts the queue", "l-grad"))),
        simulationView
      ),
    };
    if (!window.CracktroSim) return slide;
    return window.CracktroSim.attach(slide, {
      autostart: false,
      sims: { fixed: { ...pipeline(RUNS), onError: error => live && fail(error) }, staggered: { ...pipeline(1), onError: error => live && fail(error) } },
      async ready(sims) {
        try {
          await Promise.all([sims.fixed, sims.staggered].map(sim => sim.ready ?? Promise.reject(sim.error)));
        } catch (error) {
          fail(error);
          return;
        }
        live = sims;
        assumptions.textContent = `${RUNS} runs per schedule · ${DURATION} minutes each`;
        slots.disabled = false;
        play(Number(slots.value));
      },
    });
  },
});
