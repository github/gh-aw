window.CracktroDeck.slide({
  id: "centralized-campaigns",
  scope: true,
  build: ({ aw, font, h, letters, octicon, resetIndex }) => {
    // 11. Central Agentic Ops: one control repo promotes a campaign (Repo Assist v2, illustrative) through a staged
    // rollout. Step 0 review: nothing runs. Step 1 limited live: one pilot repo per enrolled org. Step 2 scheduled live
    // (Peak): every enrolled repo turns green while the unenrolled @labs org is skipped. Deterministic, no random runs.
    resetIndex();
    const ACC = "#56d4dd",
      GREEN = "#3fb950",
      LAST = 2,
      DUR = 900;
    const ladder = [
      ["Review", "Repo Assist v2 waits in the control repo as a reviewed manifest. Nothing runs yet."],
      ["Limited live", "Dispatch is capped: one pilot repo in each enrolled org."],
      ["Scheduled live", "Every enrolled repo, on the campaign's schedule. @labs is not enrolled, so it is skipped."],
    ];
    const rungs = ladder.map(([b, s], i) => h("div", { class: "cao-step" }, h("i", {}, `0${i + 1}`), h("b", {}, b), h("span", {}, s)));
    const CW = 1180,
      CH = 690;
    const cv = h("canvas", { class: "cao-canvas", width: CW * 2, height: CH * 2 });
    const ctx = cv.getContext("2d");
    // The control repo lists its registered ops, one row per campaign installed from the catalog and tracked by a
    // manifest under .github/aw/campaigns/. The host org owns the repo; an enterprise account owns no repos itself.
    const C = { x: 590, y: 345 };
    const ICON = 16,
      GEAR = 24;
    const campaigns = [
      { name: "Dependabot", v: 3 },
      { name: "Repo Assist", v: 2, focus: true },
      { name: "ESLint Factory", v: 1 },
      { name: "EU CRA", v: 1 },
    ];
    const CA = 124,
      CHD = 40,
      ROW_H = 32,
      CR = 10,
      CHH = (CHD + 8 + campaigns.length * ROW_H) / 2;
    const cx0 = C.x - CA,
      cy0 = C.y - CHH;
    campaigns.forEach((k, i) => (k.y = cy0 + CHD + 4 + ROW_H * (i + 0.5)));
    const PX = 26,
      PT = 30,
      PB = 26;
    const edge = (ang, a, top, bottom, r) => {
      const c = Math.abs(Math.cos(ang)),
        s = Math.abs(Math.sin(ang)),
        H = Math.sin(ang) < 0 ? top : bottom;
      let d = Math.min(c > 1e-9 ? a / c : Infinity, s > 1e-9 ? H / s : Infinity);
      if (d * c > a - r && d * s > H - r) {
        const qx = a - r,
          qy = H - r,
          p = c * qx + s * qy;
        d = p + Math.sqrt(p * p - (qx * qx + qy * qy - r * r));
      }
      return d;
    };
    const RY = 212,
      RX = 1.6 * RY;
    const BW = 196,
      ROWS = [0, -44, 44];
    const orgs = [
      { name: "web", n: 9, side: -1, row: -1 },
      { name: "data", n: 8, side: -1, row: 0 },
      { name: "labs", n: 5, side: -1, row: 1, off: true },
      { name: "mobile", n: 8, side: 1, row: -1 },
      { name: "payments", n: 9, side: 1, row: 0 },
      { name: "infra", n: 8, side: 1, row: 1 },
    ];
    const halfW = dy => RX * Math.sqrt(Math.max(0, 1 - (dy / RY) ** 2));
    const repos = [];
    for (const o of orgs) {
      o.y = C.y + o.row * 200;
      o.y0 = o.y - 72;
      o.y1 = o.y + 72;
      o.heat = 0;
      o.reps = [];
      o.cols = [];
      const near = o.row ? Math.min(Math.abs(o.y0 - C.y), Math.abs(o.y1 - C.y)) : 0;
      o.inner = C.x + o.side * (halfW(near) + 14);
      o.outer = o.inner + o.side * BW;
      o.x = o.inner + o.side * 28;
      for (let j = 0; j < o.n; j++) {
        const c = (j / 3) | 0,
          p = { o, x: o.x + o.side * (52 + c * 44), y: o.y + ROWS[j % 3], state: 0, t: 0 };
        const col = (o.cols[c] ??= { x: p.x, y0: p.y, y1: p.y });
        col.y0 = Math.min(col.y0, p.y);
        col.y1 = Math.max(col.y1, p.y);
        o.reps.push(p);
        if (!o.off) repos.push(p);
      }
      o.a = Math.atan2(o.y - C.y, o.x - C.x);
      o.cos = Math.cos(o.a);
      o.sin = Math.sin(o.a);
      o.dist = Math.hypot(o.x - C.x, o.y - C.y);
      const r = edge(o.a, CA, CHH, CHH, CR);
      o.tap = [C.x + o.cos * r, C.y + o.sin * r];
    }
    const P = (o, r) => [C.x + o.cos * r, C.y + o.sin * r];
    const path = pts => {
      const cum = [0];
      for (let i = 1; i < pts.length; i++) cum.push(cum[i - 1] + Math.hypot(pts[i][0] - pts[i - 1][0], pts[i][1] - pts[i - 1][1]));
      return { pts, cum, L: cum[cum.length - 1] };
    };
    const route = p => {
      const o = p.o,
        r = path([o.tap, [o.x, o.y], [p.x, o.y], [p.x, p.y]]);
      r.dOrg = r.cum[1];
      return r;
    };
    const at = (r, d) => {
      d = Math.max(0, Math.min(r.L, d));
      let i = 1;
      while (i < r.pts.length - 1 && r.cum[i] < d) i++;
      const [ax, ay] = r.pts[i - 1],
        [bx, by] = r.pts[i],
        f = (d - r.cum[i - 1]) / (r.cum[i] - r.cum[i - 1] || 1);
      return [ax + (bx - ax) * f, ay + (by - ay) * f];
    };
    const trace = (r, d0, d1) => {
      ctx.beginPath();
      ctx.moveTo(...at(r, d0));
      for (let i = 1; i < r.pts.length - 1; i++) if (r.cum[i] > d0 && r.cum[i] < d1) ctx.lineTo(...r.pts[i]);
      ctx.lineTo(...at(r, d1));
      ctx.stroke();
    };
    // Limited live targets the first repo of each enrolled org; scheduled live fills every cluster in parallel.
    orgs.forEach((o, i) =>
      o.reps.forEach((p, j) => {
        p.r = route(p);
        p.go = o.off ? Infinity : j ? 2 : 1;
        p.delay = j ? (j - 1) * 110 + i * 25 : i * 90;
      })
    );
    const TOTAL = repos.length;
    const ease = aw.ease;
    const box = (g, x0, y0, x1, y1, o) => {
      const r = o.r ?? 18,
        lx = x0 + 22;
      g.font = `600 16px ${font("mono")}`;
      let w = g.measureText(o.main).width + (o.icon ? 22 : 0);
      if (o.sub) {
        g.font = `500 14px ${font("mono")}`;
        w += 10 + g.measureText(o.sub).width;
      }
      if (o.fill) {
        g.fillStyle = o.fill;
        g.beginPath();
        g.roundRect(x0, y0, x1 - x0, y1 - y0, r);
        g.fill();
      }
      g.strokeStyle = o.stroke;
      g.lineWidth = 1.5;
      g.setLineDash(o.dash || []);
      g.beginPath();
      g.moveTo(lx + w + 8, y0);
      g.arcTo(x1, y0, x1, y1, r);
      g.arcTo(x1, y1, x0, y1, r);
      g.arcTo(x0, y1, x0, y0, r);
      g.arcTo(x0, y0, x1, y0, r);
      g.lineTo(lx - 8, y0);
      g.stroke();
      g.setLineDash([]);
      let x = lx;
      if (o.icon) {
        octicon(g, o.icon, x + 8, y0, ICON, o.col);
        x += 22;
      }
      g.textAlign = "left";
      g.font = `600 16px ${font("mono")}`;
      g.fillStyle = o.col;
      g.fillText(o.main, x, y0);
      if (o.sub) {
        x += g.measureText(o.main).width + 10;
        g.font = `500 14px ${font("mono")}`;
        g.fillStyle = "#6e7681";
        g.fillText(o.sub, x, y0);
      }
    };
    // Boxes, labels, org wiring and the unenrolled spoke never change, so they are drawn once into an offscreen layer
    // (redrawn after web fonts load, since the labels are measured).
    let bg = null;
    document.fonts?.ready.then(() => (bg = null));
    const background = () => {
      const c = document.createElement("canvas");
      c.width = cv.width;
      c.height = cv.height;
      const g = c.getContext("2d");
      g.setTransform(2, 0, 0, 2, 0, 0);
      g.textBaseline = "middle";
      g.lineCap = "round";
      g.lineJoin = "round";
      box(g, 12, 14, CW - 12, CH - 14, { r: 26, main: "enterprise", icon: "globe-16", col: "#9198a1", stroke: "#ffffff26", fill: "#0d1117f0" });
      box(g, cx0 - PX, cy0 - PT, C.x + CA + PX, C.y + CHH + PB, {
        main: "@platform",
        sub: "host org",
        icon: "organization-16",
        dash: [4, 6],
        col: "#e6edf3",
        stroke: "#ffffff2a",
        fill: "#ffffff06",
      });
      for (const o of orgs) {
        box(g, Math.min(o.inner, o.outer), o.y0, Math.max(o.inner, o.outer), o.y1, {
          main: `@${o.name}`,
          sub: o.off ? "not enrolled" : "",
          dash: [4, 6],
          col: o.off ? "#6e7681" : "#e6edf3",
          stroke: o.off ? "#ffffff14" : "#ffffff2a",
          fill: o.off ? "#ffffff03" : "#ffffff06",
        });
        if (o.off) {
          const r0 = edge(o.a, CA + PX, CHH + PT, CHH + PB, 18) + 14;
          g.strokeStyle = "#ffffff24";
          g.lineWidth = 2;
          g.setLineDash([3, 5]);
          g.beginPath();
          g.moveTo(...P(o, o.dist - 15));
          g.lineTo(...P(o, r0 + 11));
          g.stroke();
          g.setLineDash([]);
          octicon(g, "circle-slash-16", ...P(o, r0), ICON, "#6e7681");
        }
        g.globalAlpha = o.off ? 0.45 : 1;
        g.strokeStyle = "#ffffff30";
        g.lineWidth = 1.5;
        g.beginPath();
        g.moveTo(o.x, o.y);
        g.lineTo(o.cols[o.cols.length - 1].x, o.y);
        for (const c of o.cols) {
          g.moveTo(c.x, c.y0);
          g.lineTo(c.x, c.y1);
        }
        g.stroke();
        g.globalAlpha = 1;
      }
      return c;
    };
    // cur is the rollout stage; el is ms since that stage began (Infinity paints it finished).
    let cur = 0,
      el = Infinity,
      t0 = null;
    const prog = p => (p.go < cur ? 1 : p.go > cur ? 0 : Math.max(0, Math.min(1, (el - p.delay) / DUR)));
    const draw = () => {
      ctx.setTransform(2, 0, 0, 2, 0, 0);
      ctx.clearRect(0, 0, CW, CH);
      ctx.textBaseline = "middle";
      ctx.lineCap = "round";
      ctx.lineJoin = "round";
      ctx.drawImage((bg ??= background()), 0, 0, CW, CH);
      let done = 0;
      for (const o of orgs) {
        o.f = 0;
        o.live = false;
        for (const p of o.reps) {
          p.u = prog(p);
          if (p.u >= 1) o.f++;
          if (p.u > 0) o.live = true;
        }
        if (!o.off) done += o.f;
        o.f /= o.n;
      }
      for (const o of orgs)
        if (!o.off) {
          ctx.strokeStyle = o.live ? ACC : "#8b949e";
          ctx.globalAlpha = o.live ? 0.7 : 0.35;
          ctx.lineWidth = 2;
          ctx.setLineDash(o.live ? [] : [4, 6]);
          ctx.beginPath();
          ctx.moveTo(...o.tap);
          ctx.lineTo(...P(o, o.dist - 15));
          ctx.stroke();
          ctx.setLineDash([]);
        }
      // Workers travel under the nodes so their dots and trails never cover an icon.
      for (const o of orgs)
        for (const p of o.reps) {
          if (p.u <= 0 || p.u >= 1) continue;
          const d = p.r.L * ease(p.u),
            a = Math.min(1, d / 10);
          ctx.strokeStyle = ACC;
          ctx.globalAlpha = 0.55 * a;
          ctx.lineWidth = 3;
          trace(p.r, d - 34, d);
          const [x, y] = at(p.r, d);
          ctx.globalAlpha = a;
          ctx.fillStyle = ACC;
          ctx.beginPath();
          ctx.arc(x, y, 4, 0, 7);
          ctx.fill();
        }
      for (const o of orgs) {
        ctx.globalAlpha = o.off ? 0.45 : 1;
        for (const p of o.reps) {
          const col = p.u >= 1 ? GREEN : null;
          ctx.fillStyle = col ? "#3fb95022" : "#0d1117";
          ctx.strokeStyle = col || "#30363d";
          ctx.lineWidth = 1.5;
          ctx.beginPath();
          ctx.roundRect(p.x - 13, p.y - 13, 26, 26, 6);
          ctx.fill();
          ctx.stroke();
          octicon(ctx, "repo-16", p.x, p.y, ICON, col || "#6e7681");
        }
        const full = !o.off && o.f >= 1;
        ctx.fillStyle = "#161b22";
        ctx.strokeStyle = full ? GREEN : o.off ? "#484f58" : o.live ? "#e6edf3" : "#8b949e";
        ctx.lineWidth = full ? 2.5 : 1.5;
        ctx.beginPath();
        ctx.roundRect(o.x - 15, o.y - 15, 30, 30, 8);
        ctx.fill();
        ctx.stroke();
        octicon(ctx, "organization-16", o.x, o.y, ICON, full ? GREEN : o.off ? "#6e7681" : "#e6edf3");
      }
      ctx.globalAlpha = 1;
      const cardW = 2 * CA,
        cardH = 2 * CHH,
        hy = cy0 + CHD / 2;
      ctx.fillStyle = "#0d1117";
      ctx.beginPath();
      ctx.roundRect(cx0, cy0, cardW, cardH, CR);
      ctx.fill();
      ctx.save();
      ctx.clip();
      ctx.fillStyle = "#161b22";
      ctx.fillRect(cx0, cy0, cardW, CHD);
      for (const k of campaigns)
        if (k.focus) {
          ctx.fillStyle = ACC;
          ctx.globalAlpha = 0.16;
          ctx.fillRect(cx0, k.y - ROW_H / 2, cardW, ROW_H);
          ctx.globalAlpha = 1;
          ctx.beginPath();
          ctx.roundRect(cx0 + 4, k.y - 10, 3, 20, 1.5);
          ctx.fill();
        }
      ctx.restore();
      ctx.strokeStyle = "#30363d";
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.moveTo(cx0, cy0 + CHD);
      ctx.lineTo(cx0 + cardW, cy0 + CHD);
      ctx.stroke();
      ctx.strokeStyle = "#8b949e";
      ctx.lineWidth = 1.5;
      ctx.beginPath();
      ctx.roundRect(cx0, cy0, cardW, cardH, CR);
      ctx.stroke();
      octicon(ctx, "repo-16", cx0 + 20, hy, ICON, "#e6edf3");
      ctx.textAlign = "left";
      ctx.font = `600 16px ${font("mono")}`;
      ctx.fillStyle = "#e6edf3";
      ctx.fillText("control repo", cx0 + 36, hy);
      octicon(ctx, "gear-24", cx0 + cardW - 24, hy, GEAR, "#c9d1d9");
      for (const k of campaigns) {
        const vx = cx0 + cardW - 14,
          vt = `v${k.v}`;
        octicon(ctx, "workflow-16", cx0 + 20, k.y, ICON, k.focus ? ACC : "#6e7681");
        ctx.textAlign = "left";
        ctx.font = `${k.focus ? 600 : 500} 16px ${font("mono")}`;
        ctx.fillStyle = k.focus ? "#f0f6fc" : "#9198a1";
        ctx.fillText(k.name, cx0 + 36, k.y + 1);
        ctx.font = `600 13px ${font("mono")}`;
        const vw = ctx.measureText(vt).width;
        if (k.focus) {
          ctx.fillStyle = ACC;
          ctx.beginPath();
          ctx.roundRect(vx - vw - 7, k.y - 9, vw + 14, 18, 9);
          ctx.fill();
        }
        ctx.textAlign = "right";
        ctx.fillStyle = k.focus ? "#0d1117" : "#6e7681";
        ctx.fillText(vt, vx, k.y + 1);
      }
      ctx.textAlign = "center";
      ctx.font = `800 40px ${font("display")}`;
      ctx.fillStyle = done >= TOTAL ? GREEN : done ? "#e6edf3" : "#6e7681";
      const sy = C.y + RY + 30;
      ctx.fillText(`${done} / ${TOTAL}`, C.x, sy);
      ctx.font = `500 15px ${font("mono")}`;
      ctx.fillStyle = "#9198a1";
      ctx.fillText("enrolled repos on Repo Assist v2", C.x, sy + 34);
    };
    const SAY = [
      "Review: Repo Assist v2 is highlighted in the control repo; every repo in the five enrolled orgs is still grey and @labs is marked not enrolled. 0 of 42 repos.",
      "Limited live: workers travel along each enrolled org's spoke to one pilot repo, which turns green. 5 of 42 repos.",
      "Scheduled live: workers fill every enrolled cluster until all five orgs turn green; @labs stays grey. 42 of 42 repos.",
    ];
    let anim = false;
    const show = (s, animate) => {
      cur = s;
      anim = animate && !CracktroDeck.reducedMotion();
      el = anim ? 0 : Infinity;
      t0 = null;
      rungs.forEach((r, i) => {
        r.classList.toggle("on", i === s);
        r.classList.toggle("done", i < s);
      });
      draw();
    };
    return {
      group: "cao",
      notes:
        "What: An illustrative fleet, not operational data; gh cao, Central Agentic Ops, is a GitHub Next research prototype whose interfaces may change. A control repository governs reviewed campaign manifests, such as Repo Assist v2. A new version starts in review, where nothing runs, moves to limited live with dispatch capped to one pilot repo per enrolled org, then to scheduled live across every enrolled repo. @labs is not enrolled, so it is never touched; results stay in the target repositories.\nWhy: One reviewed place to promote a change across many organisations in stages, so a bad version stops at a handful of pilots instead of the whole fleet.\nWhen: Relevant when one change must reach many organisations with controlled risk; the next slide opens a campaign to show how it picks one target per worker.",
      enter(dir) {
        show(dir < 0 ? LAST : 0, false);
      },
      steps: () => [cur, LAST],
      onNext() {
        if (cur >= LAST) return false;
        show(cur + 1, true);
        return true;
      },
      onPrev() {
        if (cur <= 0) return false;
        show(cur - 1, false);
        return true;
      },
      describe: k => SAY[Math.max(0, Math.min(LAST, k))],
      still() {
        show(LAST, false);
      },
      tick(t) {
        if (!anim) return;
        t0 ??= t;
        el = t - t0;
        if (el > 1300 + DUR) {
          anim = false;
          el = Infinity;
        }
        draw();
      },
      el: h(
        "section",
        { class: "slide cc", "--lg": ACC },
        h(
          "div",
          { class: "slide-head" },
          h("div", { class: "kicker" }, "gh cao · campaigns", h("span", { class: "sx-tag" }, "RESEARCH PROTOTYPE · ILLUSTRATIVE FLEET")),
          h("h2", {}, letters("One control repo rolls each campaign out "), letters("to every enrolled org", "l-grad"))
        ),
        h("div", { class: "cao-steps" }, rungs),
        cv
      ),
    };
  },
});
