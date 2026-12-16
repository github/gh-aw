window.CracktroDeck.slide({
  id: "finale",
  scope: true,
  build: ({ h, resetIndex }) => {
    // Finale: one control repo dispatching work to hundreds of repos, each running a few agentic processes
    resetIndex();
    const cv = h("canvas", { class: "finale-canvas", width: 1920, height: 1080 });
    const ctx = cv.getContext("2d");
    const nf = new Intl.NumberFormat("en-US");
    const cRuns = h("b", {}, "0");
    const SX = 960,
      SY = 540,
      NR = 420,
      GA = Math.PI * (3 - Math.sqrt(5));
    const PROC = ["#5fed83", "#8cf2a6", "#bfffd1", "#0fbf3e", "#3fb950", "#c9d1d9"];
    const repos = [],
      links = [];
    for (let i = 0; i < NR; i++) {
      let near = null;
      const f = Math.sqrt((i + 6) / (NR + 6)) * (0.9 + Math.random() * 0.2),
        a = i * GA + (Math.random() - 0.5) * 0.5;
      let x = SX + Math.cos(a) * f * 1010 + (Math.random() - 0.5) * 70,
        y = SY + Math.sin(a) * f * 600 + (Math.random() - 0.5) * 50;
      if (repos.length > 8 && Math.random() < 0.22) {
        // some repos huddle near a neighbor, like an org
        const o = repos[(Math.random() * repos.length) | 0],
          ang = Math.random() * 7,
          rr = 14 + Math.random() * 22;
        x = o.x + Math.cos(ang) * rr;
        y = o.y + Math.sin(ang) * rr;
        near = o;
      }
      if (x < 24 || x > 1896 || y < 24 || y > 1056) continue;
      const k = 2 + ((Math.random() * 3) | 0),
        sz = 4 + Math.random() ** 1.6 * 5;
      repos.push({
        x,
        y,
        sz,
        d: 0,
        glow: 0,
        busy: 0,
        back: 0,
        procs: Array.from({ length: k }, (_, j) => ({ c: PROC[(Math.random() * PROC.length) | 0], a: (j / k) * Math.PI * 2, r: sz + 4 + j * 2.4, s: (0.6 + Math.random() * 0.8) * (Math.random() < 0.5 ? -1 : 1) })),
      });
      if (near) links.push([near, repos[repos.length - 1]]);
    }
    let pk = [],
      peer = [],
      peerT = 0,
      t0 = 0,
      last = 0,
      spawn = 0,
      runs = 0,
      hubFlash = 0,
      CX = SX,
      CY = SY,
      placed = false;
    // The control repo is the dot of the (dotless) "ı" in "GitHub": measure where the glyph landed.
    const iDot = h("span", {}, "ı");
    const mctx = document.createElement("canvas").getContext("2d");
    const place = () => {
      if (!iDot.offsetWidth) return;
      const cs = getComputedStyle(iDot),
        fs = parseFloat(cs.fontSize);
      mctx.font = `700 ${fs}px ${cs.fontFamily}`;
      const m = mctx.measureText("ı");
      // ink of the dotless i stem, relative to the span's origin and baseline
      const left = iDot.offsetLeft - m.actualBoundingBoxLeft,
        right = iDot.offsetLeft + m.actualBoundingBoxRight;
      const base = iDot.offsetTop + (iDot.offsetHeight + m.fontBoundingBoxAscent - m.fontBoundingBoxDescent) / 2;
      const stemTop = base - m.actualBoundingBoxAscent;
      CX = (left + right) / 2;
      CY = stemTop - fs * 0.045 - 24;
      let mx = 0;
      for (const r of repos) {
        r.d = Math.hypot(r.x - CX, (r.y - CY) * 1.6);
        mx = Math.max(mx, r.d);
      }
      for (const r of repos) r.d /= mx;
      placed = true;
    };
    document.fonts?.ready.then(() => {
      placed = false;
    });
    const curve = (ax, ay, bx, by, f, bend) => {
      const mx = (ax + bx) / 2 - (by - ay) * bend,
        my = (ay + by) / 2 + (bx - ax) * bend,
        u = 1 - f;
      return [u * u * ax + 2 * u * f * mx + f * f * bx, u * u * ay + 2 * u * f * my + f * f * by];
    };
    return {
      group: "finale",
      id: "finale",
      notes:
        "What: An illustrative pattern: a control repository, the dot over the i in GitHub, coordinates small agentic processes across repositories and receives their proposed results as issues and pull requests. Every repository and run count is simulated, not production data or a roadmap.\nWhy: It closes the talk with the core idea: processes, not prompts, each engineered, guarded and measured. That's GitHub Agentic Workflows.\nWhen: Take this away as the shape to aim for: start with one guarded process, measure it, then add the next.",
      enter() {
        t0 = last = spawn = peerT = 0;
        pk = [];
        peer = [];
        runs = 0;
        placed = false;
        repos.forEach(r => {
          r.glow = r.busy = r.back = 0;
        });
        cRuns.textContent = "0";
      },
      tick(t) {
        if (!placed) {
          place();
          if (!placed) return;
        }
        if (!t0) {
          t0 = last = t;
        }
        const e = (t - t0) / 1000,
          dt = Math.min(0.05, (t - last) / 1000);
        last = t;
        const reveal = Math.min(1, e / 2.6);
        if (e > 1.2 && t - spawn > 28) {
          spawn = t;
          const r = repos[(Math.random() * repos.length) | 0];
          if (r.d < reveal * 1.15) pk.push({ r, k: 0, out: true, sp: 0.55 + Math.random() * 0.35, bend: (Math.random() - 0.5) * 0.5, c: PROC[(Math.random() * PROC.length) | 0] });
          hubFlash = 1;
        }
        ctx.clearRect(0, 0, 1920, 1080);
        hubFlash = Math.max(0, hubFlash - dt * 2);
        // faint spokes from control to busy repos
        ctx.lineWidth = 1;
        for (const r of repos) {
          r.glow = Math.max(0, r.glow - dt * 0.8);
          if (r.busy > 0) {
            r.busy -= dt;
            if (r.busy <= 0 && r.back) {
              pk.push({ r, k: 0, out: false, sp: 0.7, bend: -0.18, c: "#3fb950" });
              r.back = 0;
            }
          }
          if (r.glow > 0.05) {
            ctx.globalAlpha = r.glow * 0.12;
            ctx.strokeStyle = "#5fed83";
            ctx.beginPath();
            ctx.moveTo(CX, CY);
            ctx.lineTo(r.x, r.y);
            ctx.stroke();
          }
        }
        // clustered repos run agentic workflows between each other, no control repo needed
        if (e > 2 && t - peerT > 90 && links.length) {
          peerT = t;
          const [a, b] = links[(Math.random() * links.length) | 0];
          peer.push(Math.random() < 0.5 ? { a, b, k: 0, c: PROC[(Math.random() * PROC.length) | 0] } : { a: b, b: a, k: 0, c: PROC[(Math.random() * PROC.length) | 0] });
        }
        ctx.lineWidth = 1;
        ctx.strokeStyle = "#8b949e";
        for (const [a, b] of links) {
          const v = Math.min(1, Math.max(0, (reveal * 1.15 - Math.max(a.d, b.d)) * 6));
          if (v <= 0) continue;
          ctx.globalAlpha = v * (0.16 + Math.max(a.glow, b.glow) * 0.3);
          ctx.beginPath();
          ctx.moveTo(a.x, a.y);
          ctx.lineTo(b.x, b.y);
          ctx.stroke();
        }
        peer = peer.filter(q => {
          q.k += dt * 1.3;
          if (q.k >= 1) {
            q.b.glow = Math.max(q.b.glow, 0.6);
            return false;
          }
          const f = q.k * q.k * (3 - 2 * q.k),
            x = q.a.x + (q.b.x - q.a.x) * f,
            y = q.a.y + (q.b.y - q.a.y) * f;
          ctx.globalAlpha = 0.95;
          ctx.fillStyle = q.c;
          ctx.beginPath();
          ctx.arc(x, y, 1.8, 0, 7);
          ctx.fill();
          ctx.globalAlpha = 0.25;
          ctx.beginPath();
          ctx.arc(x, y, 4.5, 0, 7);
          ctx.fill();
          return true;
        });
        // repos and their orbiting processes
        for (const r of repos) {
          const v = Math.max(0, Math.min(1, (reveal * 1.15 - r.d) * 6));
          if (v <= 0) continue;
          const boost = 1 + r.glow * 5;
          for (const p of r.procs) {
            p.a += dt * p.s * boost;
            const px = r.x + Math.cos(p.a) * p.r * v,
              py = r.y + Math.sin(p.a) * p.r * v;
            ctx.globalAlpha = v * (0.45 + r.glow * 0.55);
            ctx.fillStyle = p.c;
            ctx.beginPath();
            ctx.arc(px, py, 1.6 + r.glow, 0, 7);
            ctx.fill();
          }
          ctx.globalAlpha = v * (0.55 + r.glow * 0.45);
          ctx.fillStyle = r.glow > 0.1 ? "#f0f6fc" : "#8b949e";
          if (r.glow > 0.1) {
            ctx.shadowColor = "#5fed83";
            ctx.shadowBlur = 14 * r.glow;
          }
          ctx.fillRect(r.x - r.sz / 2, r.y - r.sz / 2, r.sz, r.sz);
          ctx.shadowBlur = 0;
        }
        // work packets: out from control (colored by process), results back (green)
        pk = pk.filter(q => {
          q.k += dt * q.sp;
          if (q.k >= 1) {
            if (q.out) {
              q.r.glow = 1;
              q.r.busy = 0.8 + Math.random() * 1.4;
              q.r.back = 1;
            } else {
              runs++;
              hubFlash = 1;
            }
            return false;
          }
          const [ax, ay, bx, by] = q.out ? [CX, CY, q.r.x, q.r.y] : [q.r.x, q.r.y, CX, CY];
          const f = q.k * q.k * (3 - 2 * q.k),
            [x, y] = curve(ax, ay, bx, by, f, q.bend);
          const [x0, y0] = curve(ax, ay, bx, by, Math.max(0, f - 0.06), q.bend);
          ctx.globalAlpha = 0.55;
          ctx.strokeStyle = q.c;
          ctx.lineWidth = 1.5;
          ctx.beginPath();
          ctx.moveTo(x0, y0);
          ctx.lineTo(x, y);
          ctx.stroke();
          ctx.globalAlpha = 1;
          ctx.fillStyle = q.c;
          ctx.beginPath();
          ctx.arc(x, y, 2.4, 0, 7);
          ctx.fill();
          return true;
        });
        // the central control repo
        const pulse = 0.5 + 0.5 * Math.sin(e * 2.2);
        for (let k = 0; k < 3; k++) {
          const ph = (e * 0.5 + k / 3) % 1;
          ctx.globalAlpha = (1 - ph) * 0.35 * reveal;
          ctx.strokeStyle = "#5fed83";
          ctx.lineWidth = 2;
          ctx.beginPath();
          ctx.arc(CX, CY, 30 + ph * 220, 0, 7);
          ctx.stroke();
        }
        ctx.globalAlpha = reveal;
        ctx.shadowColor = "#0fbf3e";
        ctx.shadowBlur = 40 + 30 * Math.max(pulse * 0.5, hubFlash);
        ctx.fillStyle = "#0fbf3e";
        ctx.beginPath();
        ctx.arc(CX, CY, 24 + hubFlash * 3, 0, 7);
        ctx.fill();
        ctx.shadowBlur = 0;
        ctx.fillStyle = "#0d1117";
        ctx.fillRect(CX - 8, CY - 9, 16, 18);
        ctx.fillStyle = "#5fed83";
        ctx.fillRect(CX - 5, CY - 6, 10, 2);
        ctx.fillRect(CX - 5, CY - 1, 10, 2);
        ctx.fillRect(CX - 5, CY + 4, 6, 2);
        ctx.globalAlpha = 1;
        cRuns.textContent = nf.format(runs);
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "fin-bg" }, h("h1", {}, "G", iDot, "tHub Agentic Workflows"), h("h1", {}, "Build the factory that works for you")),
        cv,
        h("div", { class: "fin-cap" }, "Illustrative  ·  ", h("b", {}, "1"), " control repo  ·  ", h("b", {}, `${repos.length}`), " repos  ·  ", cRuns, " runs")
      ),
    };
  },
});
