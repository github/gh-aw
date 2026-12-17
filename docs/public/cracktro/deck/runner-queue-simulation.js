window.CracktroDeck.slide({
  id: "runner-queue-simulation",
  scope: true,
  build: ({ h, letters, resetIndex, svgElement }) => {
    resetIndex();
    const slots = h("input", { id: "fzs-slots", type: "range", "aria-describedby": "fzs-assumptions", disabled: "" });
    const capacity = h("b", { class: "fzs-sim-capacity", "aria-hidden": "true" }, "–");
    const assumptions = h("p", { id: "fzs-assumptions", class: "fzs-sim-assumptions" });
    const ticks = h("div", { class: "fzs-sim-ticks", "aria-hidden": "true" });
    const status = h("p", { class: "fzs-sim-status", role: "status" });
    const queueCard = (title, description) => {
      const peak = h("output", { "aria-label": `${title} peak waiting`, "aria-live": "off" }, "–");
      const path = svgElement("path", {});
      const labels = svgElement("g", {});
      const chart = svgElement("svg", { class: "fzs-sim-chart", viewBox: "0 0 700 264", "aria-hidden": "true" }, labels, path);
      return {
        el: h("div", { class: "fzs-sim-card" }, h("header", {}, h("div", {}, h("h3", {}, title), h("p", {}, description)), h("div", { class: "fzs-sim-peak" }, peak, "peak waiting")), chart),
        draw(history, runs) {
          const minutes = history.length - 1;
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
    let sim = null;
    let unwireSlots = null;
    const stopSimulation = () => {
      const current = sim;
      sim = null;
      unwireSlots?.();
      unwireSlots = null;
      slots.disabled = true;
      current?.close();
    };
    const startSimulation = async () => {
      stopSimulation();
      comparison.hidden = true;
      capacity.textContent = "–";
      assumptions.textContent = "";
      ticks.replaceChildren();
      slots.style.removeProperty("--fzs-fill");
      status.textContent = "Loading runner simulation…";
      const fail = error => {
        stopSimulation();
        console.error("Fuzzy schedules simulation:", error);
        status.textContent = "Could not load the runner simulation. Reload this slide to try again. If you’re using a local preview, restart its server before reloading.";
        assumptions.textContent = "";
        comparison.hidden = true;
      };
      let current;
      try {
        current = window.CracktroSim.create({
          slide: "runner-queue-simulation",
          name: "runners",
          model: new URL("./sim/fuzzy-schedules.js", window.location.href).href,
          onError: error => {
            if (sim === current) fail(error);
          },
        });
        sim = current;
        await current.ready;
        if (sim !== current) return;
        unwireSlots = current.control(slots, "slots");
        const min = Number(slots.min);
        const max = Number(slots.max);
        const stops = Array.from({ length: max - min + 1 }, (_, i) => h("span", {}, String(min + i)));
        ticks.replaceChildren(...stops);
        let selectedStop;
        current.onFrame(snapshot => {
          if (sim !== current) return;
          if (snapshot.error) {
            fail(snapshot.error);
            return;
          }
          const { runs, duration, fixed: syncQueue, staggered: spreadQueue } = snapshot.state;
          const count = snapshot.inputs.slots;
          capacity.textContent = String(count);
          slots.style.setProperty("--fzs-fill", String((count - min) / (max - min)));
          selectedStop?.classList.remove("on");
          selectedStop = stops[count - min];
          selectedStop.classList.add("on");
          if (!assumptions.textContent) assumptions.textContent = `${runs} runs per schedule · ${duration} minutes each`;
          fixed.draw(syncQueue, runs);
          staggered.draw(spreadQueue, runs);
          comparison.hidden = false;
          slots.disabled = false;
          const result = spreadQueue.some(Boolean) ? "Both schedules queue." : syncQueue.some(Boolean) ? "Only the fixed schedule queues." : "Neither schedule queues.";
          if (status.textContent !== result) status.textContent = result;
        });
      } catch (error) {
        if (!current || sim === current) fail(error);
      }
    };
    return {
      id: "runner-queue-simulation",
      group: "engineering",
      under: "schedules",
      notes:
        "What: An illustrative comparison, not runner telemetry. Twelve four-minute runs arrive all at once or one per minute; both schedules have the same number of runner slots.\nWhy: At four slots the fixed schedule queues eight runs, while staggered runs start immediately. Staggering changes when work arrives, not how much work the runners do.\nWhen: Lower capacity to three slots. Both schedules now queue, but staggering keeps the peak smaller. Use fuzzy schedules to spread bursts, not as a substitute for capacity.",
      enter: startSimulation,
      leave: stopSimulation,
      el: h(
        "section",
        { class: "slide fzs fzs-simulation" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Illustrative simulation · not runner telemetry"), h("h2", {}, letters("Staggering "), letters("cuts the queue", "l-grad"))),
        simulationView
      ),
    };
  },
});
