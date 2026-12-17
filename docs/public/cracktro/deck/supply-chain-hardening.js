window.CracktroDeck.slide({
  id: "supply-chain-hardening",
  scope: true,
  build: ({ h, letters, resetIndex }) => {
    // Supply chain hardening: gh aw compile rewrites a short authored triage.md into a much longer hardened lock file; wires show each authored line growing into the protective jobs it compiles to (role check, sandboxed read-only agent, threat detection the author never wrote, the only job that writes)
    resetIndex();
    const LAST = 4,
      MX = 620, // right edge of the authored card
      LX = 900, // left edge of the lock file
      LT = 330, // lock file top
      ROW = 34, // authored line height
      MT = 419; // centre of the first authored line
    // authored lines; `at` is the step whose wire starts at the line
    const src = [["---"], ["on:", 1], ["  issues: [opened]"], ["permissions:", 2], ["  issues: read"], ["tools:", 2], ["  github: [issues, labels]"], ["safe-outputs:", 3], ["  add-labels: { max: 5 }"], ["---"], ["Label each new issue."]];
    const lines = src.map(([text, at], i) => {
      const k = /^([\w-]+)(:.*)$/.exec(text);
      return { at, y: MT + i * ROW, el: h("div", { class: "ch-ln" + (i === src.length - 1 ? " ch-pr" : "") }, ...(k ? [h("b", {}, k[1]), k[2]] : [text])) };
    });
    // the compiled jobs, top to bottom in run order; `from` lists the authored lines that compile into the job
    const jobs = [
      { name: "pre_activation · activation", note: "runs first", top: 390, ht: 84, at: 1, from: [1], chips: ["role check: admin · maintainer · write", "lock matches its .md"] },
      { name: "agent", note: "needs: activation", top: 486, ht: 120, at: 2, from: [3, 5], chips: ["read-only repository token", "AWF network firewall", "MCP gateway for tools", "secrets cleaned and redacted"] },
      { name: "detection", note: "needs: agent", top: 618, ht: 84, at: 3, from: [], add: true, chips: ["scans the agent's output for threats", "in its own firewall"] },
      { name: "safe_outputs", note: "needs: detection passed", top: 714, ht: 84, at: 3, from: [7], chips: ["the only job that writes", "typed requests, capped: max 5"] },
    ];
    for (const j of jobs)
      j.el = h(
        "div",
        { class: "ch-job", style: `top:${j.top - LT}px;height:${j.ht}px` },
        h("div", { class: "ch-jh" }, h("b", {}, j.name), j.add ? h("em", {}, "+ added · you never wrote this") : null, h("span", {}, j.note)),
        h("div", { class: "ch-chips" }, ...j.chips.map(c => h("span", {}, c)))
      );
    const wires = jobs.flatMap(j => j.from.map(i => ({ at: j.at, y0: lines[i].y, y1: j.top + j.ht / 2 })));
    const strip = h("div", { class: "ch-strip", style: `top:${810 - LT}px` }, h("b", {}, "rewritten throughout:"), " every action pinned to a commit SHA · ${{ }} moved into env vars");
    const lockBox = h("div", { class: "ch-lock" }, h("div", { class: "cm-tab" }, "triage.lock.yml", h("span", { class: "sv" }, "COMPILED")), h("div", { class: "ch-empty" }, "not compiled yet"), ...jobs.map(j => j.el), strip);
    const md = h("div", { class: "ch-md" }, h("div", { class: "cm-tab" }, "triage.md", h("span", { class: "sv" }, "AUTHORED")), h("div", { class: "ch-src" }, ...lines.map(l => l.el)));
    const cmd = h("div", { class: "ch-cmd" }, h("b", {}, "$"), " gh aw compile");
    const msg = h(
      "div",
      { class: "ch-msg" },
      h("p", {}, "You write the intent; ", h("em", {}, "the compiler writes the protection"), "."),
      h("small", {}, "+ AW lint and static threat checks run first: fail one and no lock is written · gh aw lint runs them alone · ↓ below: both on one workflow")
    );
    const cv = h("canvas", { class: "ch-cv", width: 1920, height: 1080 });
    const ctx = cv.getContext("2d");
    let step = 0;
    const toggle = (el, cls, on) => (on ? el.classList.add(cls) : el.classList.remove(cls));
    // the travelling pulse glow is baked once; canvas shadows re-blur their bounds on every draw
    const bake = (w, hh, paint) => {
      const c = document.createElement("canvas");
      c.width = w;
      c.height = hh;
      paint(c.getContext("2d"));
      return c;
    };
    let pulse;
    const sprite = () =>
      pulse ||
      (pulse = bake(28, 28, c => {
        const g = c.createRadialGradient(14, 14, 0, 14, 14, 14);
        g.addColorStop(0, "#cae8ff");
        g.addColorStop(0.35, "#79c0ffcc");
        g.addColorStop(1, "#4493f800");
        c.fillStyle = g;
        c.fillRect(0, 0, 28, 28);
      }));
    const point = (w, u) => {
      // cubic from the authored line to the job, horizontal at both ends
      const mx = (MX + LX) / 2,
        v = 1 - u;
      return [v * v * v * MX + 3 * v * v * u * mx + 3 * v * u * u * mx + u * u * u * LX, v * v * v * w.y0 + 3 * v * v * u * w.y0 + 3 * v * u * u * w.y1 + u * u * u * w.y1];
    };
    const draw = t => {
      ctx.clearRect(0, 0, 1920, 1080);
      const img = sprite();
      for (const w of wires) {
        if (step < w.at) continue;
        ctx.strokeStyle = "#4493f888";
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.moveTo(MX, w.y0);
        ctx.bezierCurveTo((MX + LX) / 2, w.y0, (MX + LX) / 2, w.y1, LX, w.y1);
        ctx.stroke();
        for (let k = 0; k < 3; k++) {
          const [x, y] = point(w, (t / 1600 + k / 3 + w.y0 / 997) % 1);
          ctx.drawImage(img, x - 14, y - 14);
        }
      }
    };
    const set = s => {
      step = s;
      toggle(cmd, "on", s >= 1);
      toggle(lockBox, "on", s >= 1);
      for (let k = 1; k <= LAST; k++) toggle(lockBox, "s" + k, s === k);
      for (const l of lines) if (l.at) toggle(l.el, "on", s >= l.at);
      for (const j of jobs) toggle(j.el, "on", s >= j.at);
      toggle(strip, "on", s >= LAST);
      toggle(msg, "on", s >= LAST);
    };
    return {
      id: "supply-chain-hardening",
      group: "security",
      key: "supply-chain",
      notes:
        "What: You write a short Markdown workflow; gh aw compile rewrites it into a much longer lock file and adds the protection you did not write. The trigger compiles into a role check (admin, maintainer or write by default) and a check that the lock still matches its .md; permissions and tools compile into an agent job with a read-only repository token, the AWF network firewall, an MCP gateway in front of its tools, and credentials cleaned and secrets redacted from logs; a detection job the author never wrote scans the agent's output for threats; safe-outputs compile into the only job that writes, which runs only if detection passed. Every action is pinned to a commit SHA and untrusted expressions move into env vars. The Markdown is a shortened example; the job and step names come from real compiled lock files in this repository.\nWhy: Hardening happens on every compile, so authors get it without having to know or write it. The built-in AW lint and the compiler's static threat checks (CTR rules) run first, and a workflow that fails one is never compiled, so the unsafe version never runs.\nWhen: Every compile. Strict mode is the default; gh aw lint runs the lint on its own, --no-lint skips it, and --actionlint, --zizmor and --poutine add extra scanners.",
      enter(dir) {
        set(dir < 0 ? LAST : 0);
      },
      steps: () => [step, LAST],
      onNext() {
        if (step >= LAST) return false;
        set(step + 1);
        return true;
      },
      onPrev() {
        if (step <= 0) return false;
        set(step - 1);
        return true;
      },
      tick(t) {
        draw(t);
      },
      still() {
        set(LAST);
        draw(700);
      },
      el: h(
        "section",
        { class: "slide ch-slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Compile time · before any run"), h("h2", {}, letters("Your Markdown is rewritten "), h("br"), letters("into "), letters("a hardened workflow", "l-grad"))),
        md,
        cmd,
        lockBox,
        cv,
        msg
      ),
    };
  },
});
