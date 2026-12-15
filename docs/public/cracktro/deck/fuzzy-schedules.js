window.CracktroDeck.slide({
  id: "fuzzy-schedules",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, startGroup, svgElement }) => {
    // Fuzzy schedules: 111 daily workflows pinned to 0 0 * * * spike in one minute, then scatter to their measured hashed times (hours 00–01 skipped, 02–05 preferred, quarter-hour minutes avoided); All You Can Eat wakes every 30 minutes and skips while its one plate is open
    resetIndex();
    const VW = 1620,
      VH = 620;
    const ico = aw.icon;
    // MEASURED: compiled UTC hour and minute of gh-aw's 111 `daily` / `daily on weekdays` workflows, snapshot 17 Nov 2026 (refresh/fuzzy-schedules.sh)
    const HOURS = [0, 0, 7, 13, 8, 17, 4, 3, 7, 4, 3, 6, 3, 2, 4, 5, 0, 3, 5, 3, 6, 1, 3, 4];
    const MINS = [0, 0, 0, 0, 0, 2, 4, 7, 3, 4, 0, 6, 0, 0, 0, 0, 0, 0, 0, 5, 5, 6, 1, 5, 4, 2, 8, 0, 0, 0, 0, 0, 0, 0, 1, 3, 4, 5, 5, 4, 5, 5, 0, 0, 0, 0, 0, 0, 0, 4, 3, 4, 1, 2, 3, 0, 0, 0, 0, 0];
    const N = HOURS.reduce((a, b) => a + b, 0);
    const X0 = 30,
      CW = 34,
      AX = 470,
      MW = 13.6,
      MB = 580,
      cx = hr => X0 + hr * CW + CW / 2;
    // spike: every dot in the 00:00 column; fuzzy: each dot in its measured hour column
    const SPOT = [],
      FPOT = [];
    HOURS.forEach((n, hr) => {
      for (let j = 0; j < n; j++) FPOT.push([cx(hr) + (j % 2 ? 6.5 : -6.5), AX - 9 - Math.floor(j / 2) * 13]);
    });
    for (let k = 0; k < N; k++) SPOT.push([cx(0) + ((k % 3) - 1) * 10, AX - 8 - Math.floor(k / 3) * 10]);
    let g = svgElement(
      "defs",
      {},
      ...deckChildren(
        svgElement(
          "pattern",
          { id: "fzsHatch", width: "8", height: "8", patternUnits: "userSpaceOnUse", patternTransform: "rotate(45)" },
          svgElement("rect", { width: "8", height: "8", fill: "#db6d2814" }),
          svgElement("line", { x1: "0", y1: "0", x2: "0", y2: "8", stroke: "#db6d28", "stroke-width": "2", opacity: ".55" })
        ),
        "\n      ",
        aw.avatarClip("fzsClip")
      )
    );
    // left: the schedule line, its mode, and the hash that picks a stable time
    g = [g, svgElement("text", { class: "fzs-lbl", x: "0", y: "16" }, "SCHEDULE · ", N, " DAILY WORKFLOWS")];
    g = [g, [svgElement("text", { class: "fzs-code fix", x: "0", y: "58" }, 'schedule: "0 0 * * *"'), svgElement("text", { class: "fzs-code fuz", x: "0", y: "58" }, "schedule: daily")]];
    g = [g, [svgElement("text", { class: "fzs-mode fix", x: "846", y: "56" }, "FIXED · one minute for all"), svgElement("text", { class: "fzs-mode fuz", x: "846", y: "56" }, "FUZZY · hashed per workflow")]];
    g = [g, svgElement("text", { class: "fzs-hash", x: "0", y: "98" }, "hash(owner/repo/.github/workflows/x.md) → 04:37 UTC · stable")];
    // fuzzy windows: 00–01 never chosen, 02–05 weighted ×3
    g = [
      g,
      svgElement(
        "g",
        { class: "fzs-band no" },
        svgElement("rect", { x: String(X0), y: "128", width: String(2 * CW), height: String(AX - 124), rx: "6" }),
        svgElement("text", { x: String(X0 + CW), y: "150" }, "00–01"),
        svgElement("text", { x: String(X0 + CW), y: "168" }, "skipped")
      ),
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "fzs-band best" },
        svgElement("rect", { x: String(X0 + 2 * CW), y: "128", width: String(4 * CW), height: String(AX - 124), rx: "6" }),
        svgElement("text", { x: String(X0 + 4 * CW), y: "150" }, "02–05 UTC"),
        svgElement("text", { x: String(X0 + 4 * CW), y: "168" }, "preferred ×3")
      ),
    ];
    // more syntaxes, each with a real compiled cron from a gh-aw lock file; every friendly form scatters, only a raw cron stays fixed
    const SYN = [
      ["every 30 minutes", "27/30 * * * *", "start minute"],
      ["hourly", "24 */1 * * *", "minute"],
      ["every 6h", "25 */6 * * *", "minute"],
      ["daily on weekdays", "11 14 * * 1-5", "time · Mon–Fri"],
      ["daily around 10:00", "22 10 * * *", "±1 h window"],
      ["weekly on monday", "22 3 * * 1", "time"],
      ["every 7 days", "53 20 */7 * *", "time · day step"],
    ];
    g = [g, [startGroup(svgElement("g", { class: "fzs-syn" })), svgElement("text", { class: "h", x: "290", y: "150" }, "MORE SYNTAX → COMPILED"), svgElement("text", { class: "h t", x: "846", y: "150" }, "SCATTERED")]];
    SYN.forEach(([src, cron, what, fix], i) => {
      const y = 178 + i * 25;
      g = [
        g,
        svgElement(
          "g",
          { ...(fix ? { class: "fix" } : {}) },
          svgElement("text", { class: "s", x: "290", y: String(y) }, src),
          svgElement("text", { class: "a", x: "474", y: String(y) }, "→"),
          svgElement("text", { x: "498", y: String(y) }, cron),
          svgElement("text", { class: "t", x: "846", y: String(y) }, what)
        ),
      ];
    });
    g = [g, endGroup];
    g = [g, svgElement("line", { class: "fzs-axis", x1: String(X0), y1: String(AX + 4), x2: String(X0 + 24 * CW), y2: String(AX + 4) })];
    for (let hr = 0; hr < 24; hr += 3) g = [g, svgElement("text", { class: "fzs-hr", x: String(cx(hr)), y: "494" }, String(hr).padStart(2, "0"))];
    g = [g, svgElement("text", { class: "fzs-hr", x: String(X0 + 24 * CW), y: "494", "text-anchor": "end" }, "UTC hour")];
    HOURS.forEach((n, hr) => {
      if (n) g = [g, svgElement("text", { class: "fzs-n", x: String(cx(hr)), y: String(AX - 9 - (Math.ceil(n / 2) - 1) * 13 - 14) }, n)];
    });
    for (let k = 0; k < N; k++) g = [g, svgElement("circle", { class: "fzs-dot", r: "4.5", cx: String(SPOT[k][0]), cy: String(SPOT[k][1]), opacity: "0" })];
    g = [
      g,
      svgElement(
        "g",
        { class: "fzs-spike", id: "fzsS" },
        svgElement("line", { x1: String(cx(0) + 20), y1: "104", x2: "104", y2: "104" }),
        svgElement("text", { x: "112", y: "110" }, N, " runs · 00:00 UTC · the same minute"),
        svgElement("text", { class: "d", x: "112", y: "136" }, "→ token-API bursts · rate limits · queued runners")
      ),
    ];
    // minute ruler: avoided zones hatched, measured minutes as bars
    g = [g, [startGroup(svgElement("g", { class: "fzs-min" })), svgElement("text", { x: String(X0 + 24 * CW), y: "520", "text-anchor": "end" }, "minute · hatched = avoided: hour edges · US :15 :45 · EU :30")]];
    for (const [a, b] of [
      [0, 4],
      [12, 18],
      [27, 33],
      [42, 48],
      [55, 59],
    ])
      g = [g, svgElement("rect", { class: "no", x: String(X0 + a * MW), y: "530", width: String((b - a + 1) * MW), height: String(MB - 530), rx: "3" })];
    MINS.forEach((n, m) => {
      if (n) g = [g, svgElement("rect", { class: "b", x: String(X0 + m * MW + 2), y: String(MB - n * 6), width: String(MW - 4), height: String(n * 6), rx: "2" })];
    });
    g = [g, svgElement("line", { class: "fzs-axis", x1: String(X0), y1: String(MB + 2), x2: String(X0 + 60 * MW), y2: String(MB + 2) })];
    for (const m of [0, 15, 30, 45]) g = [g, svgElement("text", { x: String(X0 + m * MW + MW / 2), y: "602", "text-anchor": "middle" }, ":", String(m).padStart(2, "0"))];
    g = [g, endGroup];
    // right: the All You Can Eat loop
    const RX = 950,
      CH = 10.8;
    g = [g, svgElement("text", { class: "fzs-lbl", x: String(RX), y: "16" }, "ALL YOU CAN EAT · ONE PLATE AT A TIME")];
    g = [g, svgElement("rect", { class: "fzs-card", x: String(RX - 20), y: "34", width: "670", height: "184", rx: "14" })];
    const Y = [
      [0, svgElement("tspan", { class: "k" }, "on:")],
      [2, [svgElement("tspan", { class: "k" }, "schedule:"), " every 30 minutes"]],
      [2, [svgElement("tspan", { class: "k" }, "skip-if-match:"), " ", svgElement("tspan", { class: "s" }, "'is:issue is:open")]],
      [4, svgElement("tspan", { class: "s" }, '"gh-aw-workflow-id: ideas" in:body\'')],
      [0, svgElement("tspan", { class: "k" }, "safe-outputs:")],
      [2, [svgElement("tspan", { class: "k" }, "create-issue:"), " { ", svgElement("tspan", { class: "h" }, "max: 1"), ", ", svgElement("tspan", { class: "h" }, "expires: 7"), " }"]],
    ];
    Y.forEach(([ind, s], i) => (g = [g, svgElement("text", { class: "fzs-yaml", x: String(RX + ind * CH), y: String(66 + i * 27) }, s)]));
    g = [
      g,
      svgElement(
        "g",
        { class: "fzs-plate", id: "fzsP" },
        svgElement("rect", { x: String(RX - 20), y: "248", width: "590", height: "92", rx: "12" }),
        svgElement("g", { id: "fzsPi" }),
        svgElement("text", { class: "fzs-pt", id: "fzsPt", x: String(RX + 30), y: "286" }),
        svgElement("text", { class: "fzs-ps", id: "fzsPs", x: String(RX + 30), y: "318" })
      ),
    ];
    g = [
      g,
      svgElement(
        "g",
        { class: "fzs-mona", id: "fzsM" },
        svgElement("circle", { cx: "1572", cy: "294", r: "30", fill: "#0d1117", stroke: "#4493f8", "stroke-width": "3" }),
        svgElement("image", { href: "assets/avatars/mona.jpg", x: "1545", y: "267", width: "54", height: "54", "clip-path": "url(#fzsClip)" })
      ),
    ];
    g = [g, svgElement("text", { class: "fzs-learn", id: "fzsL", x: String(RX - 20), y: "374" })];
    // timeline: a tick every 30 minutes; runs only when no plate is open
    const TX = i => RX + 10 + i * 56,
      TY = 440;
    g = [g, [svgElement("text", { class: "aex-d", x: String(RX - 20), y: String(TY - 30) }, "every 30 min"), svgElement("line", { class: "fzs-line", x1: String(RX - 20), y1: String(TY), x2: "1610", y2: String(TY) })]];
    for (let i = 0; i < 12; i++) g = [g, svgElement("g", { class: "fzs-tick", id: "fzsT" + String(i) }, svgElement("circle", { cx: String(TX(i)), cy: String(TY), r: "12" }), svgElement("text", { x: String(TX(i)), y: String(TY + 34) }))];
    g = [
      g,
      svgElement("text", { class: "aex-c", x: String(RX - 20), y: "530" }, svgElement("tspan", { fill: "#79c0ff" }, "● run"), " → serve one plate · ", svgElement("tspan", { fill: "#9198a1" }, "◌ skip"), " → pre-activation, 0 tokens"),
    ];
    g = [g, svgElement("text", { class: "aex-c", x: String(RX - 20), y: "560" }, svgElement("tspan", { fill: "#ab7df8" }, "completed"), " → more like it · ", svgElement("tspan", { fill: "#9198a1" }, "not planned"), " → never again")];
    g = [g, svgElement("text", { class: "aex-c", x: String(RX - 20), y: "590" }, svgElement("tspan", { class: "h", fill: "#ffa657" }, "expires: 7"), " → a forgotten plate never stalls the loop")];
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "fm-svg aex-svg fzs-svg");
    svg.setAttribute("viewBox", `0 0 ${VW} ${VH}`);
    svg.replaceChildren(...deckChildren(g));
    const $ = id => svg.querySelector("#" + id),
      dots = [...svg.querySelectorAll(".fzs-dot")];
    const ease = u => (u < 0.5 ? 2 * u * u : 1 - (-2 * u + 2) ** 2 / 2),
      clamp = u => Math.max(0, Math.min(1, u));
    // [title, run tick, close tick, outcome]; illustrative plates served one at a time
    const PLATES = [
      ["Cache search results", 0, 2, "done"],
      ["Retry every fetch three times", 3, 6, "np"],
      ["Split the 2,000-line parser", 7, 9, "done"],
      ["Index docs headings", 10, 99, ""],
    ];
    const LEARN = { done: "", np: "learned · cache-memory: no blanket retries" };
    const T = i => 800 + i * 1050,
      CLOSE = i => T(i) + 500,
      FUZ = 4200,
      CYC = 15000;
    let t0 = 0,
      cyc = -1,
      seen = new Set(),
      shown = -1;
    const fire = (name, fn) => {
      if (seen.has(name)) return;
      seen.add(name);
      fn();
    };
    const reset = () => {
      seen = new Set();
      shown = -1;
      svg.classList.remove("fuz");
      svg.querySelectorAll(".on, .run, .skip, .now, .done").forEach(x => x.classList.remove("on", "run", "skip", "now", "done"));
      svg.querySelectorAll(".fzs-tick text").forEach(x => (x.textContent = ""));
    };
    return {
      group: "engineering",
      evidence: {
        kind: "pull",
        title: "A real fuzzy daily schedule",
        file: "PR #83891 · [aw-lint-rule] Add hardcoded-container-credentials lint rule",
        outcome: "Merged",
        first: 1,
        lines: [
          "What changed",
          "- Added a new AST rule that rejects literal username and password values in container and service credentials blocks.",
          "- Registered the rule in the default lint runner and documented it in the built-in rule list.",
          "- Added contract coverage for positive and negative cases to exercise both AW and Actions AST inputs.",
          "",
          "Why this matters",
          "- Container registry credentials embedded directly in workflow config can be copied into logs, snapshots, or downstream automation.",
          "- The rule enforces the safer pattern of referencing secrets or environment-backed values rather than hardcoded literals.",
        ],
        mark: [2],
        note: "Actions and AW Lint Rule Minter opened this pull request; a maintainer merged it.",
        href: "https://github.com/github/gh-aw/pull/83891",
        source: {
          kind: "yaml",
          file: ".github/workflows/actions-aw-lint-rule-minter.md",
          first: 5,
          lines: ["on:", "  schedule: daily", "  workflow_dispatch:", "  skip-if-match: 'is:pr is:open in:title \"[aw-lint-rule]\"'"],
          mark: [6, 8],
          note: "schedule: daily compiles to a stable, scattered time for this workflow; skip-if-match skips the run while its last pull request is still open.",
          href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/actions-aw-lint-rule-minter.md?plain=1#L5-L8",
        },
      },
      key: "schedules",
      notes:
        "What: Left, measured on gh-aw, snapshot 17 November 2026: the compiled UTC hour and minute of the 111 workflows written as daily or daily on weekdays. The midnight spike is illustrative: the same workflows if all were pinned to 0 0 * * *. The table shows real compiled crons from gh-aw lock files. Right, an illustrative All You Can Eat loop with synthetic issues: a 30-minute schedule plus skip-if-match serves one issue at a time, Mona closes it, and the close reason steers the next one.\nWhy: Fixed crons collide, bursting APIs and rate limits. A fuzzy schedule hashes the repository and workflow path to a stable hour and minute that avoids 00 and 01 UTC, favours 02 to 05 UTC and dodges quarter-hour peaks: 45 of 111 land in 02 to 05, none at 00 or 01, 98 distinct times.\nWhen: Write daily, weekly or daily around 14:00 instead of a raw cron, unless a run must happen at an exact time.",
      enter() {
        t0 = 0;
        cyc = -1;
      },
      tick(t) {
        if (!t0) t0 = t;
        const e = t - t0,
          c = Math.floor(e / CYC),
          u = e % CYC;
        if (c !== cyc) {
          cyc = c;
          reset();
        }
        // left: drop into the spike, then fly to the hashed hours
        const fz = u >= FUZ;
        for (let k = 0; k < N; k++) {
          const d = dots[k];
          if (!fz) {
            const p = clamp((u - k * 5) / 300);
            d.setAttribute("cx", SPOT[k][0]);
            d.setAttribute("cy", SPOT[k][1] - (1 - ease(p)) * 60);
            d.setAttribute("opacity", p);
          } else {
            const p = ease(clamp((u - FUZ - k * 8) / 900));
            d.setAttribute("cx", SPOT[k][0] + (FPOT[k][0] - SPOT[k][0]) * p);
            d.setAttribute("cy", SPOT[k][1] + (FPOT[k][1] - SPOT[k][1]) * p);
            d.setAttribute("opacity", 1);
          }
        }
        if (u >= 1200)
          fire("spike", () => {
            $("fzsS").classList.add("on");
            sfx.block();
          });
        if (fz)
          fire("fuz", () => {
            svg.classList.add("fuz");
            sfx.compile();
          });
        // right: ticks run only when no plate is open
        let open = -1,
          last = -1;
        for (let i = 0; i < 12; i++) {
          if (u < T(i)) break;
          last = i;
          const p = PLATES.findIndex(([, r]) => r === i);
          const el = $("fzsT" + i);
          if (!el.classList.contains("run") && !el.classList.contains("skip")) {
            el.classList.add(p >= 0 ? "run" : "skip");
            el.querySelector("text").textContent = p >= 0 ? "run" : "skip";
            fire("t" + i, () => (p >= 0 ? sfx.key(0.6) : sfx.step()));
          }
          if (p >= 0) open = p;
        }
        svg.querySelectorAll(".fzs-tick.now").forEach(x => x.classList.remove("now"));
        if (last >= 0) $("fzsT" + last).classList.add("now");
        if (open >= 0) {
          const [title, , cl, out] = PLATES[open];
          const closed = u >= CLOSE(cl);
          const st = closed ? out : "open";
          const key = open + st;
          if (shown !== key) {
            shown = key;
            const P = $("fzsP"),
              col = { open: "#79c0ff", done: "#ab7df8", np: "#9198a1" }[st];
            P.classList.add("on");
            P.classList.toggle("done", closed);
            P.style.setProperty("--c", col);
            $("fzsPi").replaceChildren(...deckChildren(ico(st === "np" ? "xCircle" : "issue", RX + 4, 294, 26, col)));
            $("fzsPt").textContent = "[ideas] " + title;
            $("fzsPs").textContent = { open: "open · the next ticks skip", done: "closed · completed → serve more like it", np: "closed · not planned → never again" }[st];
            $("fzsM").classList.toggle("on", closed);
            if (closed) {
              const L = $("fzsL");
              if (LEARN[out]) {
                L.textContent = LEARN[out];
                L.classList.add("on");
              }
              sfx.pop(open);
            }
          }
        }
      },
      el: h(
        "section",
        { class: "slide fzs" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "schedule: daily · hashed scatter · skip-if-match · All You Can Eat"), h("h2", {}, letters("Fuzzy "), letters("schedules", "l-grad"))),
        svg,
        h("div", { class: "aex-foot" }, h("b", {}, "Spread the load, serve on demand"), " · daily → a stable hashed time · skip-if-match → one open plate"),
        h("div", { class: "fzs-cap" }, `MEASURED · gh-aw .github/workflows · snapshot 17 Nov 2026 · ${N} fuzzy daily workflows by compiled UTC hour and minute · spike and plates illustrative`)
      ),
    };
  },
});
