window.CracktroDeck.slide({
  id: "context-window-simulation",
  scope: true,
  build: ({ contextSimulation, svgElement }) => {
    // Context economics: three illustrative simulations under Cost management. A stateless model re-reads its context every turn,
    // a prompt cache bills only the unchanged prefix at a discount, and a cache belongs to one model, so a mid-session switch re-reads everything.
    const { card, plot, line, tag, ctxSlide } = contextSimulation;
    const perTurn = card("Context sent each turn", "The whole history, every turn", "compactions");
    const total = card("Billed input", "Re-read tokens versus new tokens", "billed");
    const options = {
      id: "context-window-simulation",
      file: "context-window",
      input: "tool",
      label: "Tool output per turn",
      hint: "k tokens · drag or use arrow keys",
      kicker: "Illustrative simulation · not usage data",
      title: ["Every turn ", "re-reads the context"],
      region: "Context window simulation",
      notes:
        "What: An illustrative simulation, not usage data. A 20-turn agent session starts with 12k tokens of system prompt, tools and task, then adds the selected tool output every turn against a 128k context window.\nWhy: The model is stateless, so every turn sends the whole history again. Billed input grows with the square of the turns, and at 8k per turn it is about seven times the tokens ever written; when the window fills, compaction throws detail away.\nWhen: Ask the room to predict the bill before you drag. Lower the tool output to 2k and the bill falls by more than half; trim tool output and keep sessions short before buying a bigger window.",
      cards: [perTurn, total],
      render(state, tool, assumptions) {
        const { window: limit, scale, compactions, context, fresh, billed } = state;
        if (!assumptions.textContent) assumptions.textContent = `20 turns · 12k start · ${limit}k window`;
        const a = plot(perTurn.g, context.length, 140, "k tokens sent");
        context.forEach((v, i) => perTurn.g.append(svgElement("rect", { class: v < context[i - 1] ? "fresh" : "sent", x: a.x(i + 1) - a.w * 0.35, y: a.y(v), width: a.w * 0.7, height: a.y(0) - a.y(v) })));
        const cut = context.findIndex((v, i) => v < context[i - 1]);
        if (cut > 0) perTurn.g.append(svgElement("text", { class: "handoff", x: a.x(cut + 1), y: a.y(Math.max(...context.slice(cut, cut + 5))) - 14, "text-anchor": "start" }, "compacted"));
        perTurn.g.append(svgElement("line", { class: "limit", x1: 70, x2: 670, y1: a.y(limit), y2: a.y(limit) }), svgElement("text", { class: "limit", x: 670, y: a.y(limit) - 8, "text-anchor": "end" }, `${limit}k window`));
        perTurn.stat.textContent = String(compactions);
        const b = plot(total.g, billed.length, scale, "k tokens, cumulative");
        total.g.append(line(billed, b, "warm"), line(fresh, b, "cool"), tag(billed, b, "warm", "billed"), tag(fresh, b, "cool", "new", -8));
        total.stat.textContent = k(billed[billed.length - 1]);
        const ratio = billed[billed.length - 1] / fresh[fresh.length - 1];
        return `Billed input is ${ratio.toFixed(1)}× the new tokens${compactions ? ` · the window filled ${compactions === 1 ? "once" : `${compactions} times`}` : ""}.`;
      },
    };
    return { group: "cost", under: "context-economics", notes: options.notes, ...ctxSlide(options) };
  },
});
