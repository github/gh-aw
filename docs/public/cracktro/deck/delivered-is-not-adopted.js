window.CracktroDeck.slide({
  id: "delivered-is-not-adopted",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Delivered is not adopted: every retained gh-aw delivery in the Metrics Collector's lifecycle ledger, flowing from DELIVERED to its adoption state; only the thin ribbon a person accepted counts toward value
    resetIndex();
    // measured: metrics/lifecycle.json totals (refresh/delivered-is-not-adopted.md)
    const DELIVERED = 5250,
      PR = [103, 142];
    // [key, count, kind, step it appears, label, note]; top to bottom
    const ROWS = [
      ["human", 164, "yes", 4, "accepted by a person", "the only adoption value counts"],
      ["bot", 11, "sys", 1, "bot merge or legacy rule", "3 bot merges · 8 legacy records"],
      ["delivery", 2972, "sys", 1, "accepted at delivery", "comments, reviews, labels: no person"],
      ["na", 842, "sys", 1, "not applicable", "ledger, memory, coverage uploads"],
      ["pending", 65, "wait", 2, "pending", "still open, awaiting a decision"],
      ["unknown", 717, "wait", 2, "unknown", "no evidence yet: not a zero"],
      ["rejected", 479, "no", 3, "rejected", "closed, unmerged or reversed"],
    ];
    const pct = n => ((n * 100) / DELIVERED).toFixed(1) + "%";
    const sum = s => ROWS.filter(r => r[3] === s).reduce((a, r) => a + r[1], 0);
    const fmt = n => n.toLocaleString("en-US");
    const CALL = [
      ["", fmt(DELIVERED), "", "outputs a safe output actually applied", "requests, previews, skips and failures never count as delivered"],
      ["", fmt(sum(1)), pct(sum(1)), "adopted with no person asked", "delivery itself was the decision, or bookkeeping"],
      ["", fmt(sum(2)), pct(sum(2)), "no answer yet", "missing evidence is unknown, never zero"],
      ["no", fmt(sum(3)), pct(sum(3)), "rejected", "closed without merge, not planned or reversed"],
      ["yes", fmt(ROWS[0][1]), pct(ROWS[0][1]), "adopted by a person: the only outputs value counts", `pull requests: ${PR[0]} of ${PR[1]} merged by a person`],
    ];
    const LAST = CALL.length - 1;
    // geometry (SVG units = stage px): source bar at x 0..44, targets at x 860..884, labels from x 904
    const TOP = 80,
      H = 540,
      GAP = 20,
      SX = 44,
      TX = 860,
      k = (H - GAP * (ROWS.length - 1)) / DELIVERED;
    let sy = TOP,
      ty = TOP;
    const geo = ROWS.map(r => {
      const sh = (r[1] * H) / DELIVERED,
        th = Math.max(3, r[1] * k);
      const g = { s0: sy, s1: sy + sh, t0: ty, t1: ty + th };
      sy += sh;
      ty += th + GAP;
      return g;
    });
    // labels: start at each node's centre, then push apart (70 px) and pull back above the floor
    const ly = geo.map(g => (g.t0 + g.t1) / 2);
    for (let i = 1; i < ly.length; i++) ly[i] = Math.max(ly[i], ly[i - 1] + 70);
    ly[ly.length - 1] = Math.min(ly[ly.length - 1], 626);
    for (let i = ly.length - 2; i >= 0; i--) ly[i] = Math.min(ly[i], ly[i + 1] - 70);
    const MX = (SX + TX) / 2;
    const ribbon = g => `M${SX} ${g.s0} C${MX} ${g.s0} ${MX} ${g.t0} ${TX} ${g.t0} L${TX} ${g.t1} C${MX} ${g.t1} ${MX} ${g.s1} ${SX} ${g.s1}Z`;
    const GLYPH = { yes: "✓", no: "✕", wait: "?", sys: "·" };
    const svg = svgElement(
      "svg",
      { class: "dna-svg", viewBox: "0 0 1320 680", role: "img", "aria-labelledby": "dna-alt" },
      ...deckChildren(
        "\n      ",
        svgElement("title", { id: "dna-alt" }, "Measured: ", fmt(DELIVERED), " delivered outputs flowing to their adoption state. ", ROWS.map(r => `${r[4]} ${fmt(r[1])}`).join(", "), "."),
        "\n      ",
        svgElement(
          "defs",
          {},
          svgElement(
            "pattern",
            { id: "dna-hatch", width: "10", height: "10", patternUnits: "userSpaceOnUse", patternTransform: "rotate(45)" },
            svgElement("rect", { width: "10", height: "10", fill: "#d1d7e0", "fill-opacity": ".14" }),
            svgElement("rect", { width: "4", height: "10", fill: "#d1d7e0", "fill-opacity": ".5" })
          )
        ),
        "\n      ",
        svgElement(
          "g",
          { class: "dna-src" },
          ...deckChildren(
            "\n        ",
            svgElement("text", { class: "n", x: "0", y: "50" }, fmt(DELIVERED)),
            svgElement("text", { class: "u", x: String(fmt(DELIVERED).length * 31 + 14), y: "48" }, "delivered"),
            "\n        ",
            ROWS.map((r, i) => svgElement("rect", { class: "k-" + String(r[2]), x: "0", y: String(geo[i].s0), width: String(SX), height: String(geo[i].s1 - geo[i].s0 + 0.5) })),
            "\n        ",
            svgElement("text", { class: "x", x: "0", y: String(TOP + H + 40) }, "requests · staged previews · failed handlers: not delivered"),
            "\n      "
          )
        ),
        "\n      ",
        ROWS.map((r, i) => svgElement("path", { class: "dna-r k-" + String(r[2]), "data-s": String(r[3]), style: "--d:" + String((i % 3) * 0.08) + "s", d: String(ribbon(geo[i])) })),
        "\n      ",
        ROWS.map((r, i) => svgElement("rect", { class: "dna-node k-" + String(r[2]), "data-s": String(r[3]), x: String(TX), y: String(geo[i].t0), width: "24", height: String(geo[i].t1 - geo[i].t0), rx: "2" })),
        "\n      ",
        ROWS.map((r, i) => {
          const c = (geo[i].t0 + geo[i].t1) / 2;
          return svgElement(
            "g",
            { class: "dna-lab k-" + String(r[2]), "data-s": String(r[3]) },
            svgElement("path", { d: "M" + String(TX + 28) + " " + String(c) + " C" + String(TX + 40) + " " + String(c) + " " + String(TX + 36) + " " + String(ly[i] - 6) + " " + String(TX + 48) + " " + String(ly[i] - 6) }),
            "\n          ",
            svgElement("text", { x: String(TX + 54), y: String(ly[i]) }, svgElement("tspan", { class: "g" }, GLYPH[r[2]]), svgElement("tspan", { class: "n", dx: "10" }, fmt(r[1])), svgElement("tspan", { class: "w", dx: "12" }, r[4])),
            "\n          ",
            svgElement("text", { class: "t", x: String(TX + 84), y: String(ly[i] + 24) }, r[5])
          );
        }),
        "\n    "
      )
    );
    const wrap = h("div", {});
    wrap.replaceChildren(...deckChildren(svg));
    const call = h("div", { class: "dna-call", "aria-live": "polite" });
    let step = 0;
    const sec = h("section", { class: "slide dna", "aria-label": "Delivered is not adopted: every retained delivery by adoption state" });
    function apply() {
      sec.dataset.step = String(step);
      for (const n of sec.querySelectorAll("[data-s]")) n.classList.toggle("on", +n.dataset.s <= step);
      const [kind, big, share, line, sub] = CALL[step];
      call.className = "dna-call" + (kind ? " " + kind : "");
      const kids = [h("b", {}, big, ...(share ? [h("small", {}, share)] : [])), h("p", {}, line), h("p", { class: "s" }, sub)];
      if (step === LAST) kids.push(h("code", {}, "gh aw logs --adoption --json"));
      call.replaceChildren(...kids);
    }
    sec.append(
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Delivery & adoption · every gh-aw workflow"), h("h2", {}, letters("Delivered is not adopted", "l-grad"))),
      wrap.firstElementChild,
      call,
      h("p", { class: "dna-foot" }, h("b", {}, "Measured"), " · gh-aw retained deliveries 17 Nov – 3 Dec 2026 · snapshot 7 Dec 2026 · ", h("code", {}, "metrics/lifecycle.json"), " · partial coverage: 841 runs unavailable")
    );
    return {
      id: "delivered-is-not-adopted",
      group: "engineering",
      evidence: {
        kind: "markdown",
        title: "Only a person's adoption counts toward value",
        file: "docs/src/content/docs/reference/delivery-adoption.md",
        first: 85,
        lines: [
          "Other registered publications, mutations, and delegations can explicitly adopt",
          "at delivery when their rule permits it. Such records carry",
          '`acceptance_kind: "fallback_delivery"` and `human_verified: false`; they are not',
          "human approvals. Supported effect adapters can subsequently observe retention or",
          "reversal. Other proposal types retain pending/unobserved coverage until their",
          "provider adapter is implemented.",
          "",
          "Summaries separate `accepted_human`, `accepted_automation`, and",
          "`accepted_delivery_fallback`. Value attribution counts only `explicit_human`",
          "adoption.",
        ],
        mark: [92, 93],
        note: "Delivery and adoption are separate facts; of every accepted kind, only a person's explicit decision feeds attributed value.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/reference/delivery-adoption.md?plain=1#L85-L94",
      },
      notes:
        "What: Every output gh-aw's own workflows delivered and still retain, 5,250 between 17 Nov and 3 Dec 2026, followed to its adoption state in the Metrics Collector's lifecycle ledger (snapshot 7 Dec 2026). Delivery means a safe output was actually applied; adoption is a separate decision under a versioned rule per output type.\nWhy: 2,972 were accepted at delivery (comments, reviews, labels, assignments), 842 are bookkeeping, 11 were bot merges or legacy records, 782 are pending or have no evidence yet, 479 were rejected and 164 (3.1%) were accepted by a person; pull requests did best, 103 of 142 merged by a person. Value attribution counts only that human yes.\nWhen: Measure your own fleet with gh aw logs --adoption --json before claiming value. Coverage is partial: 841 runs had unavailable evidence, so unknown is not zero.",
      el: sec,
      enter(dir) {
        step = dir < 0 ? LAST : 0;
        apply();
        // restart the grow animation each visit
        for (const r of sec.querySelectorAll(".dna-r")) {
          r.style.animation = "none";
          void r.getBoundingClientRect();
          r.style.animation = "";
        }
      },
      steps: () => [step, LAST],
      onNext() {
        if (step >= LAST) return false;
        step++;
        apply();
        sfx.pop(step * 2);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        step--;
        apply();
        return true;
      },
    };
  },
});
