window.CracktroDeck.slide({
  id: "cost-guardrails",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // Cost guardrails: an event burst hits execution controls (user-rate-limit cancels one run, concurrency queues one); run A passes the
    // daily check at activation, spends AI credits, gets budget notices and hard-stops at max-ai-credits; queued run B is then blocked at
    // activation by the rolling 24 h max-daily-ai-credits budget; finally an admission authority approves run D with an allowance and denies run E
    resetIndex();
    const RUNW = 804,
      RUNMAX = 600,
      DAYMAX = 1250,
      DAYCAP = 1000,
      EARLIER = 540;
    const kx = v => (v / RUNMAX) * RUNW,
      kd = v => (v / DAYMAX) * RUNW;
    const TX = { trig: [110, 70, 30], pre: 460, adm: 750, act: 1140, agent: 1530 };
    // [id, left, width, colour, job, gate, settings, when it applies]
    const NODES = [
      ["trig", 0, 140, "#8b949e", "on:", "Events", "issues", null],
      ["pre", 190, 340, "#d29922", "pre_activation", "Execution controls", "user-rate-limit · concurrency", "every event · before start"],
      ["adm", 580, 340, "#d29922", "admission · optional", "Admission", "on.admission · OIDC", "central · before activation"],
      ["act", 970, 340, "#d29922", "activation", "Daily budget", "max-daily-ai-credits", "rolling 24 h · before start"],
      ["agent", 1360, 340, "#d29922", "agent", "Per-run limits", "max-ai-credits · max-turns · timeout", "during the run · hard stop"],
    ];
    const node = {};
    const nodeEls = NODES.map(([id, x, w, c, job, title, tags, when]) => {
      const st = h("i", {});
      const el = h("div", { class: "cg-node", "--c": c, style: { left: `${x}px`, width: `${w}px` } }, h("small", {}, job), h("b", {}, title), h("span", {}, tags), when ? h("em", {}, when) : null, st);
      node[id] = { el, st };
      return el;
    });
    const nset = (id, cls = "", text = "") => {
      node[id].el.className = `cg-node ${cls}`;
      node[id].st.textContent = text;
    };
    const tok = {};
    const tokEls = ["A", "B", "C", "D", "E"].map(id => {
      const lab = h("u", {});
      const el = h("div", { class: "cg-tok" }, id, lab);
      tok[id] = { el, lab };
      return el;
    });
    const put = (id, x, ms = 900) => {
      const s = tok[id].el.style;
      s.transitionDuration = `${ms}ms, .4s, .3s, .3s`;
      s.left = `${x}px`;
      s.opacity = "1";
    };
    const mark = (id, cls = "", text = "") => {
      tok[id].el.className = `cg-tok ${cls}`;
      tok[id].lab.textContent = text;
    };
    const hide = id => (tok[id].el.style.opacity = "0");
    const authResp = h("i", {});
    const auth = h("div", { class: "cg-auth off" }, h("b", {}, "Admission authority"), h("small", {}, "org policy · OIDC identity"), authResp);
    const alink = h("div", { class: "cg-alink off" });
    const authSet = (cls, text) => {
      auth.className = `cg-auth ${cls}`;
      alink.className = `cg-alink ${cls}`;
      authResp.textContent = text;
    };
    const pipe = h("div", { class: "cg-pipe" }, h("div", { class: "cg-lane" }), auth, alink, nodeEls, tokEls);

    const MODES = [
      ["OPTIMIZE", "#d29922", "Spend less per run", "schedule · steps · routing"],
      ["BUDGET", "#d29922", "Cap what runs may spend", "per run · per 24 h · per event"],
      ["ADMIT", "#d29922", "Decide if a run may start", "central authority"],
    ];
    const modes = MODES.map(([b, c, s, d]) => h("div", { class: "cg-mode", "--c": c }, h("b", {}, b), h("span", {}, s), h("small", {}, d)));
    const mode = i => modes.forEach((m, j) => m.classList.toggle("on", j === i));

    const K = "#ff7b72",
      V = "#a5d6ff",
      O = "#ffa657",
      G = "#7ee787",
      C = "#8b949e";
    const CODE = [
      [["on:", K]],
      [["  issues:", K]],
      [
        ["    types: ", K],
        ["[opened]", V],
      ],
      [
        ["  admission: ", K],
        ["true", O],
        ["         # opt-in · URL set by org", C],
      ],
      [["user-rate-limit:", K]],
      [
        ["  max-runs-per-window: ", K],
        ["3", O],
        ["   # per user · 60 min", C],
      ],
      [["concurrency:", K]],
      [
        ["  group: ", K],
        ["issue-triage", G],
        ["   # one run at a time", C],
      ],
      [
        ["max-ai-credits: ", K],
        ["500", O],
        ["         # per run · default 1,000", C],
      ],
      [
        ["max-turns: ", K],
        ["30", O],
      ],
      [
        ["timeout-minutes: ", K],
        ["20", O],
        ["        # agent step · default 20", C],
      ],
      [
        ["max-daily-ai-credits: ", K],
        ["1000", O],
        ["  # 24 h · default 5,000", C],
      ],
    ];
    const rows = CODE.map((parts, i) =>
      h(
        "div",
        { class: "cg-row" },
        h("span", { class: "no" }, String(i + 1)),
        h(
          "span",
          {},
          parts.map(([x, c]) => h("span", { style: { color: c } }, x))
        )
      )
    );
    const hot = (lines, c) =>
      rows.forEach((r, i) => {
        r.classList.toggle("hot", lines.includes(i + 1));
        r.style.setProperty("--c", c);
      });
    const ed = h("div", { class: "cg-ed" }, h("div", { class: "cg-tab" }, "⬇ issue-triage.md", h("b", {}, "front matter")), h("div", { class: "cg-code" }, rows));

    const rid = h("span", {}, "RUN —"),
      num = h("b", {}, "0"),
      capTxt = h("small", {}, "/ 500 AIC"),
      flag = h("em", {});
    const fill = h("div", { class: "fill" }),
      zone = h("div", { class: "zone" }),
      capM = h("div", { class: "cap" });
    const capKey = h("span", { class: "c" }, "max-ai-credits hard stop");
    const segA = h("div", { class: "seg", "--c": "#d29922" }, "A"),
      segD = h("div", { class: "seg", "--c": "#4493f8" }, "D");
    const dcap = h("div", { class: "dcap", style: { left: `${kd(DAYCAP)}px` } });
    const dayV = h("b", {});
    const statB = h("b", {}),
      statT = h("span", {});
    const status = h("div", { class: "cg-status" }, statB, statT);
    const say = (c, b, t) => {
      status.style.setProperty("--c", c);
      statB.textContent = b;
      statT.textContent = t;
      status.classList.remove("pop");
      void status.offsetWidth;
      status.classList.add("pop");
    };
    const meter = h(
      "div",
      { class: "cg-meter" },
      h("i", {}, "AI credits · illustrative"),
      h("div", { class: "cg-run" }, rid, num, capTxt, flag),
      h("div", { class: "cg-bar" }, zone, fill, capM),
      h("div", { class: "cg-key" }, h("span", { class: "z" }, "budget notices to the agent"), capKey),
      h("div", { class: "cg-day" }, h("span", {}, "Rolling 24 h · this workflow"), dayV),
      h("div", { class: "cg-dbar" }, h("div", { class: "seg", "--c": "#6e7681", style: { width: `${kd(EARLIER)}px` } }, "earlier runs"), segA, segD, dcap),
      status
    );

    let cur = null,
      cap = 500,
      aim = 0,
      rate = 0.2,
      shown = 0,
      rstate = "idle",
      allowance = false,
      spent = { A: 0, D: 0 },
      quiet = false,
      stage = 0,
      tS = 0,
      last = 0,
      q = [];
    const snd = f => quiet || f();
    const setCap = v => {
      cap = v;
      capTxt.textContent = `/ ${v} AIC`;
      capM.style.left = `${kx(v)}px`;
      zone.style.left = `${kx(v * 0.8)}px`;
      zone.style.width = `${kx(v * 0.2)}px`;
    };
    const run = (id, c = 500) => {
      if (cur in spent) spent[cur] = aim;
      cur = id;
      rid.textContent = `RUN ${id}`;
      setCap(c);
      aim = shown = 0;
      rstate = "idle";
      allowance = false;
    };
    const rise = (to, r) => {
      aim = to;
      rate = r;
      rstate = "run";
    };
    const draw = () => {
      num.textContent = window.CracktroMeasurements.format({ value: Math.round(shown) });
      num.classList.toggle("stop", rstate === "stop");
      fill.style.width = `${kx(Math.min(shown, RUNMAX))}px`;
      if (cur in spent) spent[cur] = shown;
      const total = EARLIER + spent.A + spent.D;
      segA.style.width = `${kd(spent.A)}px`;
      segD.style.width = `${kd(spent.D)}px`;
      dayV.textContent = `${window.CracktroMeasurements.format({ value: Math.round(total) })} / 1,000 AIC`;
      dayV.classList.toggle("over", total > DAYCAP);
      dcap.classList.toggle("over", total > DAYCAP);
      const f =
        rstate === "stop" ? ["stop", "HARD STOP"] : rstate === "skip" ? ["skip", "AGENT SKIPPED"] : rstate === "run" && shown >= cap * 0.8 && !allowance ? ["warn", "BUDGET NOTICE"] : allowance ? ["allow", `ALLOWANCE ${cap}`] : ["", ""];
      flag.className = f[0];
      flag.textContent = f[1];
    };
    const reset = () => {
      Object.keys(tok).forEach(id => {
        mark(id);
        tok[id].el.style.opacity = "0";
        tok[id].el.style.left = `${TX.trig[0]}px`;
      });
      NODES.forEach(([id]) => nset(id));
      authSet("off", "no URL");
      hot([], C);
      mode(1);
      cur = null;
      rid.textContent = "RUN —";
      setCap(500);
      capKey.textContent = "max-ai-credits hard stop";
      aim = shown = 0;
      rstate = "idle";
      allowance = false;
      spent = { A: 0, D: 0 };
      say("#3d444d", "", "");
    };
    // Each step is a list of [ms after the step starts, action]; going back replays earlier steps instantly.
    const ACTS = [
      [
        [
          0,
          () => {
            mode(1);
            hot([5, 6, 7, 8], "#d29922");
            ["A", "B", "C"].forEach((id, i) => put(id, TX.trig[i], 0));
            say("#d29922", "EVENTS", "Three issues open at once. Every event meets the execution controls first.");
          },
        ],
        [
          300,
          () => {
            put("A", TX.pre);
            put("B", TX.pre - 100);
            put("C", TX.pre - 200);
            nset("pre", "on");
          },
        ],
        [
          1300,
          () => {
            nset("pre", "pass", "3 events → 1 run");
            mark("A", "ok");
            mark("B", "q", "queued");
            mark("C", "x", "rate-limited");
            say("#d29922", "THROTTLE", "user-rate-limit cancels the excess run; concurrency queues the next one behind run A.");
            snd(() => sfx.block(true));
          },
        ],
      ],
      [
        [
          0,
          () => {
            hot([12], "#d29922");
            hide("C");
            put("A", TX.adm);
            nset("adm", "skip", "skipped · no URL");
          },
        ],
        [1000, () => put("A", TX.act, 800)],
        [
          1800,
          () => {
            nset("act", "pass", "540 ≤ 1,000 ✓");
            say("#d29922", "CHECKED", "Before activation, this workflow's last 24 h total 540 of 1,000 AIC: run A may start.");
            snd(() => sfx.pop(2));
          },
        ],
        [
          2500,
          () => {
            put("A", TX.agent, 700);
            nset("agent", "on");
            run("A");
          },
        ],
        [
          3100,
          () => {
            rise(380, 0.3);
            say("#4493f8", "RUNNING", "Run A's agent spends AI credits against its 500 AIC per-run cap.");
          },
        ],
      ],
      [
        [
          0,
          () => {
            hot([9], "#d29922");
            rise(470, 0.07);
          },
        ],
        [
          400,
          () => {
            say("#d29922", "NOTICE", "As spend nears max-ai-credits, the firewall sends the agent budget notices.");
            snd(() => sfx.notify(false));
          },
        ],
      ],
      [
        [
          0,
          () => {
            hot([9, 10, 11], "#db6d28");
            rise(500, 0.04);
          },
        ],
        [
          800,
          () => {
            aim = shown = spent.A = 500;
            rstate = "stop";
            nset("agent", "stop", "hard stop");
            mark("A", "x", "stopped");
            say("#db6d28", "HARD STOP", "Run A ends at 500 AIC. max-turns and timeout-minutes cut a run off the same way.");
            snd(() => sfx.block(false));
          },
        ],
      ],
      [
        [
          0,
          () => {
            hot([12], "#d29922");
            hide("A");
            mark("B", "ok");
            nset("agent");
            nset("act");
            run("B");
            put("B", TX.adm, 1100);
          },
        ],
        [1200, () => put("B", TX.act, 800)],
        [
          2100,
          () => {
            nset("act", "stop", "1,040 > 1,000");
            nset("agent", "skip", "skipped · 0 AIC");
            mark("B", "x", "blocked");
            rstate = "skip";
            say("#db6d28", "BLOCKED", "Run B never starts: the rolling 24 h total is over max-daily-ai-credits, so no AI credits are spent.");
            snd(() => sfx.block(false));
          },
        ],
      ],
      [
        [
          0,
          () => {
            mode(2);
            hot([4], "#d29922");
            hide("B");
            ["pre", "adm", "act", "agent"].forEach(id => nset(id));
            authSet("on", "URL set");
            mark("D");
            put("D", TX.trig[0], 0);
            say("#d29922", "ADMISSION", "The org points opted-in workflows at a central admission authority.");
          },
        ],
        [
          500,
          () => {
            put("D", TX.pre, 800);
            nset("pre", "on");
          },
        ],
        [
          1300,
          () => {
            put("D", TX.adm, 800);
            nset("adm", "on");
          },
        ],
        [
          2100,
          () => {
            authSet("ask", "OIDC ↑");
            snd(() => sfx.pop(4));
          },
        ],
        [
          2700,
          () => {
            authSet("ok", "200 · 250 AIC");
            nset("adm", "pass", "approved");
            mark("D", "ok");
            say("#4493f8", "APPROVED", "Approved before activation with a 250 AIC allowance that replaces max-ai-credits; the daily check is superseded.");
            snd(() => sfx.review());
          },
        ],
        [
          3300,
          () => {
            put("D", TX.act, 700);
            nset("act", "skip", "superseded");
          },
        ],
        [
          4000,
          () => {
            put("D", TX.agent, 700);
            nset("agent", "on allow", "allowance 250");
            run("D", 250);
            allowance = true;
            capKey.textContent = "allowance hard stop";
            rise(180, 0.2);
          },
        ],
      ],
      [
        [
          0,
          () => {
            mark("E");
            put("E", TX.trig[0], 0);
          },
        ],
        [400, () => put("E", TX.pre, 800)],
        [
          1200,
          () => {
            put("E", TX.adm, 800);
            nset("adm", "on");
          },
        ],
        [2000, () => authSet("ask", "OIDC ↑")],
        [
          2600,
          () => {
            authSet("deny", "403 · denied");
            nset("adm", "stop", "denied");
            mark("E", "x", "denied");
            say("#db6d28", "DENIED", "Denied runs never activate. On an outage, ignore (the default) keeps local guardrails; block stops.");
            snd(() => sfx.bug());
          },
        ],
      ],
    ];
    // Show evidence: real execution controls and a daily budget, placed below the mode cards (the top-right slot holds them)
    const evb = CracktroDeck.evidence({
      kind: "yaml",
      title: "Real execution controls and a daily budget",
      file: ".github/workflows/ai-moderator.md",
      first: 23,
      lines: [
        "max-daily-ai-credits: 10000",
        "user-rate-limit:",
        "  max-runs-per-window: 5",
        "  window: 60",
        "concurrency:",
        '  group: "gh-aw-${{ github.workflow }}-${{ github.event.issue.number || github.event.pull_request.number }}"',
        "  cancel-in-progress: false",
      ],
      mark: [23, 24, 27],
      note: "user-rate-limit (5 runs per user per 60 minutes) and concurrency throttle a burst of events, and max-daily-ai-credits is the daily budget that blocks further runs.",
      href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/ai-moderator.md?plain=1#L23-L29",
    });
    evb.classList.add("cg-evb");
    const DUR = ACTS.map(a => a[a.length - 1][0] + 3600);
    const root = h(
      "section",
      { class: "slide cg" },
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Stop runaway agents"), h("h2", {}, letters("Cost "), letters("guardrails", "l-grad"))),
      h("div", { class: "cg-modes" }, modes),
      evb,
      pipe,
      ed,
      meter,
      h(
        "p",
        { class: "cg-foot" },
        "Illustrative, synthetic numbers. Defaults: 1,000 AIC/run, 5,000 AIC/workflow/24 h, 20 min agent step; negative values disable. The daily check skips manual, command, workflow_call and repository_dispatch runs."
      )
    );
    const begin = s => {
      stage = s;
      tS = CracktroDeck.now();
      q = ACTS[s].slice();
    };
    const jump = s => {
      root.classList.add("cg-now");
      reset();
      quiet = true;
      for (let k = 0; k < s; k++) ACTS[k].forEach(([, f]) => f());
      quiet = false;
      shown = aim;
      draw();
      void root.offsetWidth;
      root.classList.remove("cg-now");
      begin(s);
    };
    const flush = () => {
      quiet = true;
      q.forEach(([, f]) => f());
      quiet = false;
      q = [];
    };
    return {
      group: "cost",
      experimental: "user-rate-limit",
      notes:
        "What: Illustrative, synthetic runs passing three layers. Execution controls: experimental user-rate-limit, concurrency, and outputs that don't trigger more workflows. A daily budget, max-daily-ai-credits, skips the agent once the rolling 24-hour total is exceeded, except manual dispatch, slash or label command, workflow_call and repository_dispatch runs. Per-run stops: max-ai-credits, max-turns, timeout-minutes; defaults are 1,000 AIC per run, 5,000 per workflow per day, 20 minutes.\nWhy: Guardrails bound what a loop or misbehaving agent can spend.\nWhen: Tighten defaults for frequent triggers. Optional OpenID Connect (OIDC) admission is cooperative, not a hard spending cap.",
      enter(dir) {
        last = 0;
        jump(dir < 0 ? ACTS.length - 1 : 0);
        if (dir < 0) flush();
      },
      steps: () => [stage, ACTS.length - 1],
      onNext() {
        if (stage < ACTS.length - 1) {
          flush();
          begin(stage + 1);
          return true;
        }
        return false;
      },
      onPrev() {
        if (stage > 0) {
          jump(stage - 1);
          return true;
        }
        return false;
      },
      tick(t) {
        const now = CracktroDeck.now();
        while (q.length && now - tS >= q[0][0]) q.shift()[1]();
        const dt = last ? Math.min(50, t - last) : 16;
        last = t;
        if (shown < aim) shown = Math.min(aim, shown + rate * dt);
        draw();
        if (stage < ACTS.length - 1 && !q.length && now - tS > DUR[stage]) {
          begin(stage + 1);
          sfx.step(1);
        }
      },
      el: root,
    };
  },
});
