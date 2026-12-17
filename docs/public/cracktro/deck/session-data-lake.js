window.CracktroDeck.slide({
  id: "session-data-lake",
  scope: true,
  build: ({ aw, h, letters, resetIndex, sfx }) => {
    // Session data lake: an illustrative boundary map in four steps. Twelve runs each write one unified session
    // (aw_session.jsonl); an opt-in gate drops repos that never opted in and redacts secrets; survivors land as a new
    // immutable Parquet generation published by one pointer flip, while the old generation stays untouched; at the Peak a
    // session tries to reach the dashboard store and stops at the wall: there is no automatic join (gh cao research prototype)
    resetIndex();
    const NS = "http://www.w3.org/2000/svg";
    const s = (tag, attrs = {}, text) => {
      const e = document.createElementNS(NS, tag);
      for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
      if (text != null) e.textContent = text;
      return e;
    };
    const DROP = [2, 7, 10],
      RED = [1, 5, 9],
      N = 12,
      KEPT = N - DROP.length;
    const svg = s("svg", { class: "lake-svg", viewBox: "0 0 1700 540", role: "img" });
    const zone = (x, w, t, sub, extra = "") => {
      const g = s("g", { class: `lake-zone ${extra}` });
      g.append(s("rect", { x, y: 20, width: w, height: 450, rx: 20 }), s("text", { x: x + w / 2, y: 70, class: "lake-t" }, t), s("text", { x: x + w / 2, y: 102, class: "lake-s" }, sub));
      svg.append(g);
      return g;
    };
    const zA = zone(20, 360, "Runs", "aw_session.jsonl each");
    const zB = zone(450, 310, "Gate", "opt-in · redact");
    zB.append(s("rect", { x: 528, y: 132, width: 16, height: 316, rx: 8, class: "lake-bar" }));
    const zC = zone(830, 430, "Immutable generation", "Parquet · write once");
    const slot = q => [1080 + (q % 3) * 48 + 20, 160 + Math.floor(q / 3) * 52 + 20];
    for (let q = 0; q < 9; q++) {
      zC.append(s("rect", { x: 870 + (q % 3) * 48, y: 160 + Math.floor(q / 3) * 52, width: 40, height: 40, rx: 6, class: "lake-slot old" }));
      zC.append(s("rect", { x: 1080 + (q % 3) * 48, y: 160 + Math.floor(q / 3) * 52, width: 40, height: 40, rx: 6, class: "lake-slot" }));
    }
    const g42 = s("text", { x: 938, y: 340, class: "lake-gl" }, "gen 42 · sealed");
    const g43 = s("text", { x: 1148, y: 340, class: "lake-gl" }, "gen 43");
    const ptr = s("text", { x: 1045, y: 410, class: "lake-ptr" }, "");
    zC.append(g42, g43, ptr);
    const zD = zone(1400, 290, "Dashboards", "separate store", "dash");
    [70, 120, 92].forEach((hh, i) => zD.append(s("rect", { x: 1480 + i * 50, y: 330 - hh, width: 32, height: hh, rx: 4, class: "lake-dbar" })));
    zD.append(s("text", { x: 1545, y: 400, class: "lake-s" }, "minimized run"), s("text", { x: 1545, y: 426, class: "lake-s" }, "records only"));
    const wall = s("line", { x1: 1330, y1: 20, x2: 1330, y2: 470, class: "lake-wall" });
    const xm = s("text", { x: 1330, y: 245, class: "lake-xm" }, "✕");
    const xl = s("text", { x: 1330, y: 510, class: "lake-x" }, "no automatic join");
    const ghost = s("circle", { r: 18, cx: 1240, cy: 245, class: "lake-ghost" });
    svg.append(wall, ghost, xm, xl);
    const cnt = [200, 605, 1045].map(x => {
      const e = s("text", { x, y: 510, class: "lake-n" }, "");
      svg.append(e);
      return e;
    });
    const dots = [];
    for (let i = 0; i < N; i++) {
      const g = s("g", { class: "lake-dot" }),
        mk = s("text", { x: 0, y: 0 }, "");
      g.append(s("circle", { r: 16, cx: 0, cy: 0 }), mk);
      svg.append(g);
      const d = DROP.indexOf(i),
        q = i - DROP.filter(j => j < i).length;
      dots.push({ g, mk, i, drop: d >= 0, red: RED.includes(i), d, q, x: 0, y: 0, from: [0, 0], set: false });
    }
    const pos = (p, k) => {
      if (k === 0) return [110 + (p.i % 3) * 90, 170 + Math.floor(p.i / 3) * 80];
      if (p.drop) return [486, 200 + p.d * 90];
      if (k === 1) return [690, 152 + p.q * 36];
      return slot(p.q);
    };
    const look = (p, k) => {
      const cls = k >= 1 && p.drop ? "drop" : k >= 1 && p.red ? "red" : "";
      p.g.setAttribute("class", `lake-dot ${cls}`);
      p.mk.textContent = cls === "drop" ? "✕" : cls === "red" ? "▒" : "";
    };
    const place = (p, x, y) => {
      p.x = x;
      p.y = y;
      p.g.setAttribute("transform", `translate(${x} ${y})`);
    };
    const MSG = [
      "Every run writes one session file, and none leaves by default",
      "Only opted-in repos pass the gate, and secrets are redacted on the way",
      "Survivors land as a new immutable generation, published by one pointer flip",
      "Sessions land redacted and immutable, walled off from the dashboards",
    ];
    const ARIA = [
      "Illustrative: 12 runs, each with one session file, none collected yet.",
      "Illustrative: the gate drops 3 sessions from repos that did not opt in and redacts secrets in 3 more; 9 pass.",
      "Illustrative: the 9 sessions become generation 43, a new immutable Parquet generation; the pointer flips from 42 to 43 and generation 42 is untouched.",
      "Illustrative: a session heading for the dashboard store stops at the wall; there is no automatic join between the lake and the dashboard store.",
    ];
    const CNT = [
      ["12 session files", "", ""],
      ["12 session files", "3 dropped · 3 redacted", ""],
      ["12 session files", "3 dropped · 3 redacted", "9 sessions · gen 43"],
      ["12 session files", "3 dropped · 3 redacted", "9 sessions · gen 43"],
    ];
    const LAST = 3;
    const msg = h("div", { class: "lake-msg" }, "");
    const el = h(
      "section",
      { class: "slide lake", "--lg": "#56d4dd" },
      h(
        "div",
        { class: "slide-head" },
        h("div", { class: "kicker" }, "gh cao · research prototype · session data lake"),
        h("h2", {}, letters("Sessions land redacted and immutable, "), h("br"), letters("walled off from the dashboards", "l-grad"))
      ),
      msg,
      h("div", { class: "lake-wrap" }, svg),
      h("div", { class: "lake-foot" }, h("b", {}, "ILLUSTRATIVE"), h("span", {}, "12 simulated runs · synthetic counts"), h("span", {}, "capture default off"), h("span", {}, "separately approved"))
    );
    const ease = aw.ease;
    let step = 0,
      t1 = null,
      busy = false;
    const frame = u => {
      let pending = false;
      dots.forEach((p, n) => {
        const [tx, ty] = pos(p, Math.min(step, 2)),
          v = Math.min(1, Math.max(0, (u - n * 70) / 900)),
          e = ease(v);
        if (v < 1) pending = true;
        place(p, p.from[0] + (tx - p.from[0]) * e, p.from[1] + (ty - p.from[1]) * e);
        look(p, v >= 0.6 ? step : step - 1);
      });
      const live = step === 2 && pending;
      ptr.textContent = step < 2 ? "readers → gen 42" : live ? "writing gen 43…" : "readers → gen 43";
      g43.textContent = step < 2 ? "gen 43" : live ? "gen 43 · writing" : "gen 43 · sealed";
      g42.setAttribute("class", `lake-gl${step < 2 || live ? " cur" : ""}`);
      g43.setAttribute("class", `lake-gl${step >= 2 && !live ? " cur" : ""}`);
      if (step === LAST) {
        const w = Math.min(1, u / 1400),
          x = w < 0.55 ? 1240 + 66 * ease(w / 0.55) : 1306 - 36 * ease((w - 0.55) / 0.45);
        ghost.setAttribute("cx", x);
        el.classList.toggle("hit", w >= 0.5);
        if (w < 1) pending = true;
      } else el.classList.remove("hit");
      return pending;
    };
    const show = (k, instant) => {
      step = Math.max(0, Math.min(LAST, k));
      const inst = !!instant || CracktroDeck.reducedMotion();
      dots.forEach(p => {
        if (inst || !p.set) {
          p.set = true;
          p.from = pos(p, Math.min(step, 2));
        } else p.from = [p.x, p.y];
      });
      [zA, zB, zC].forEach((z, i) => {
        z.classList.toggle("on", step >= i);
        z.classList.toggle("now", step === i);
      });
      zD.classList.toggle("on", step === LAST);
      el.classList.toggle("peak", step === LAST);
      cnt.forEach((c, i) => (c.textContent = CNT[step][i]));
      svg.setAttribute("aria-label", ARIA[step]);
      msg.textContent = MSG[step];
      msg.classList.remove("in");
      if (!inst) {
        void msg.offsetWidth;
        msg.classList.add("in");
      }
      t1 = null;
      busy = frame(inst ? Infinity : 0);
      if (inst) return;
      if (step === LAST) sfx.notify(false);
      else if (step) sfx.pop(step * 2);
    };
    return {
      id: "session-data-lake",
      group: "cao",
      evidence: {
        kind: "markdown",
        title: "The specified redaction boundary",
        file: "docs/src/content/docs/specs/unified-agent-session-specification.md",
        first: 515,
        lines: [
          "**T-UAS-060 — Publication boundary.** Both persisted canonical agent events and",
          "the unified session MUST apply the artifact secret/add-mask policy before JSON",
          "serialization. Redaction MUST process decoded string values, including native",
          "IDs and nested structured payloads, without mutating internal traces. Private",
          "correlation-key exemptions used by display renderers MUST NOT exempt persisted",
          "artifact fields. Registered masks from agent stdio MUST apply even when a native",
          "session file is preferred.",
        ],
        mark: [515, 516, 517],
        note: "The data lake itself is a research prototype; this excerpt shows the redaction rule the unified session specification sets for persisted session artifacts before JSON serialization.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/specs/unified-agent-session-specification.md?plain=1#L515-L521",
      },
      notes:
        "What: An illustrative, simulated flow with synthetic counts; gh cao is a research prototype. Each gh-aw run writes one unified session file of prompts, tool calls and tokens. Capture is off by default and separately approved. A gate drops repositories that never opted in and redacts secrets; the rest land as a new immutable Parquet generation, published by one pointer flip so readers only ever see complete snapshots. The Peak is the wall: the dashboard store stays separate, with no automatic join.\nWhy: Fleet questions need session detail, but sessions are sensitive, so collection is opt-in, minimized and kept apart from everyday dashboards.\nWhen: Consider it when aggregate metrics can't explain agent behaviour.",
      enter(dir) {
        dots.forEach(p => (p.set = false));
        show(dir < 0 ? LAST : 0, true);
      },
      steps: () => [step, LAST],
      still() {
        dots.forEach(p => (p.set = false));
        show(LAST, true);
      },
      onNext() {
        if (busy) {
          busy = frame(Infinity);
          return true;
        }
        if (step >= LAST) return false;
        show(step + 1);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        show(step - 1, true);
        return true;
      },
      tick(t) {
        if (!busy) return;
        if (t1 === null) t1 = t;
        busy = frame(t - t1);
      },
      el,
    };
  },
});
