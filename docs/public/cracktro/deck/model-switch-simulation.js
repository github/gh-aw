window.CracktroDeck.slide({
  id: "model-switch-simulation",
  scope: true,
  build: ({ contextSimulation, svgElement }) => {
    // Context economics: three illustrative simulations under Cost management. A stateless model re-reads its context every turn,
    // a prompt cache bills only the unchanged prefix at a discount, and a cache belongs to one model, so a mid-session switch re-reads everything.
    const { card, plot, line, tag, hbars, ctxSlide } = contextSimulation;
    const growth = card("Cumulative cost", "Three ways to finish the session", "switch vs stay");
    const total = card("Cost at turn 50", "Relative to 1k fresh large-model tokens", "handoff");
    const options = {
      id: "model-switch-simulation",
      file: "model-switch",
      input: "at",
      label: "Switch at turn",
      hint: "Move cheaper work to the small model",
      kicker: "Illustrative simulation · illustrative prices",
      title: ["Switching models ", "re-reads the context"],
      region: "Model switch simulation",
      notes:
        "What: An illustrative simulation with illustrative prices, not billing data. A 50-turn session on a large model either stays, switches the same session to a model a quarter of the price, or hands a short summary to a fresh small-model session.\nWhy: A prompt cache belongs to one model. The small model has never seen the prefix, so the switch turn re-reads and re-writes the whole context; late in a session that spike costs more than the turns it saves.\nWhen: Ask the room whether a cheaper model saves money two turns from the end. Then drag the switch earlier: the cheaper model wins once enough turns remain, and a fresh session with a handoff is cheapest because it starts small.",
      cards: [growth, total],
      render(state, at, assumptions) {
        const { scale, stay, swap, fresh } = state;
        if (!assumptions.textContent) assumptions.textContent = "Small model 0.25× · cache read 0.1× · write 1.25×";
        const a = plot(growth.g, stay.length, scale, "cost units");
        growth.g.append(
          svgElement("line", { class: "limit", x1: a.x(at), x2: a.x(at), y1: a.y(0), y2: a.y(a.max) }),
          line(stay, a, "cool"),
          line(swap, a, "warm"),
          line(fresh, a, "handoff"),
          svgElement("text", { class: "limit", x: a.x(at) - 8, y: 60, "text-anchor": "end" }, "switch")
        );
        const end = stay.length - 1;
        const diff = swap[end] - stay[end];
        growth.stat.textContent = `${diff > 0 ? "+" : ""}${Math.round((100 * diff) / stay[end])}%`;
        hbars(
          total.g,
          [
            { label: "Stay large", value: stay[end], cls: "cool" },
            { label: "Switch", value: swap[end], cls: "warm" },
            { label: "Handoff", value: fresh[end], cls: "handoff" },
          ],
          scale
        );
        total.stat.textContent = window.CracktroMeasurements.format({ value: fresh[end] });
        return diff > 0 ? "Switching late costs more than staying." : `Switching saves ${Math.round((-100 * diff) / stay[end])}% · a fresh handoff saves ${Math.round(100 - (100 * fresh[end]) / stay[end])}%.`;
      },
    };
    return { group: "cost", under: "context-economics", notes: options.notes, ...ctxSlide(options) };
  },
});
