window.CracktroDeck.slide({
  id: "workflow-editor",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // 13 lines you write. 2,428 you don't.: the AW factory's editor slide. A live workflow editor from the first frame: predict the lock size, see it to scale, break one letter; Compile runs the gh-aw WASM build (loaded only on intent)
    resetIndex();
    const SAMPLE = "---\nengine: copilot\non:\n  issues:\n    types: [opened]\npermissions:\n  contents: read\n  issues: read\nsafe-outputs:\n  add-labels:\n    allowed: [bug, docs, question]\n---\nLabel each new issue by area.";
    const TYPO = SAMPLE.replace("engine: copilot", "engine: copliot");
    // captured from gh aw compile (dev build at 0164652) on this exact file and on the typo
    const LOCK = 2428;
    const JOBS = ["pre_activation", "activation", "agent", "detection", "safe_outputs", "conclusion"];
    const OK = ["\u2713 .github/workflows/triage.md (170.6 KB)", "\u2713 Compiled 1 workflow: 1 succeeded, 0 warnings"];
    const ERR = ["\u2717 triage.md:2:1: error: invalid engine: copliot.", "Valid engines are: agy, claude, codex, copilot, gemini, pi.\nDid you mean: copilot?"];
    const LAST = 2,
      W = 740;
    let st = 0,
      gen = 0,
      mine = null,
      bad = -1,
      comp = null,
      busy = false;
    const ta = h("textarea", {
      class: "wfe-ta",
      spellcheck: false,
      autocomplete: "off",
      autocapitalize: "off",
      "aria-label": "Workflow Markdown editor; the compiler loads when you edit or press Compile; press Escape to return to the slides",
    });
    const hl = h("pre", { class: "wfe-hl", "aria-hidden": "true" });
    const gut = h("div", { class: "wfe-gut", "aria-hidden": "true" });
    const presets = [
      [h("button", { class: "wfe-btn", type: "button", "aria-pressed": "false" }, "Clean"), SAMPLE, 1],
      [h("button", { class: "wfe-btn", type: "button", "aria-pressed": "false" }, "Typo"), TYPO, LAST],
    ];
    const run = h("button", { class: "wfe-btn wfe-run", type: "button" }, "\u25b6 Compile");
    const stx = h("span", {}, "compiler not loaded \u00b7 loads on your first edit or Compile");
    const stat = h("div", { class: "wfe-st", "aria-live": "polite" }, h("i"), stx, h("span", { class: "sp" }, "Esc \u203a slides"));
    const lab = h("span", { class: "wfe-lab" }),
      big = h("b", { class: "wfe-big" }),
      sub = h("p", { class: "wfe-sub" });
    const srcF = h("div", { class: "wfe-fill src" }),
      lockF = h("div", { class: "wfe-fill" }),
      lockT = h("div", { class: "wfe-trk" }, lockF),
      srcN = h("b"),
      lockN = h("b"),
      lockR = h("span");
    const jobs = h("div", { class: "wfe-jobs" });
    const t1 = h("p"),
      t2 = h("p");
    const term = h("div", { class: "wfe-term", "aria-live": "polite" }, t1, t2);
    const fmt = n => window.CracktroMeasurements.format({ value: n });
    const lines = () => ta.value.split("\n").length;
    const paint = () => {
      const src = ta.value.split("\n");
      let fm = 0;
      hl.replaceChildren(
        ...src.map((l, i) => {
          const d = h("div", i === bad ? { class: "bad" } : {});
          if (l.trim() === "---" && fm < 2) (fm++, d.append(h("span", { class: "d" }, l)));
          else if (fm === 1 && /^\s*[\w-]+:/.test(l)) {
            const m = l.match(/^(\s*[\w-]+:)(.*)$/);
            d.append(h("span", { class: "k" }, m[1]), h("span", { class: "v" }, m[2]));
          } else d.append(l || " ");
          return d;
        })
      );
      gut.replaceChildren(...src.map((_, i) => h("span", i === bad ? { class: "bad" } : {}, String(i + 1))));
      for (const [b, text] of presets) b.setAttribute("aria-pressed", String(ta.value === text));
      sync();
    };
    const sync = () => {
      hl.scrollTop = ta.scrollTop;
      hl.scrollLeft = ta.scrollLeft;
      gut.style.transform = `translateY(${-ta.scrollTop}px)`;
    };
    const say = (a, b, cls, sign) => {
      t1.replaceChildren(...(sign ? [h("span", { class: cls }, sign + " ")] : []), a);
      t2.textContent = b;
    };
    const read = (l, b, s, cls) => {
      lab.textContent = l;
      big.textContent = b;
      big.className = "wfe-big" + (cls ? " " + cls : "");
      sub.textContent = s;
    };
    const chips = (names, cls) => {
      jobs.replaceChildren(...names.map(n => h("span", {}, n)));
      jobs.className = "wfe-jobs" + (cls ? " " + cls : "");
    };
    // one shared scale: bar length is line count; the 13-line source keeps a 4px minimum so it stays visible
    const bars = (s, l, ghost) => {
      const m = Math.max(LOCK, s, l || 0);
      srcF.style.width = Math.max(4, (s / m) * W) + "px";
      lockF.style.width = l ? Math.max(4, (l / m) * W) + "px" : "0px";
      lockF.classList.toggle("ghost", !!ghost);
      lockT.classList.toggle("dash", !l);
      srcN.textContent = fmt(s) + (s === 1 ? " line" : " lines");
      lockN.textContent = l ? fmt(l) + " lines" : "? lines";
      lockR.textContent = !l ? "your guess" : ghost ? "not written \u00b7 compile failed" : "\u00d7" + Math.round(l / s) + " \u00b7 generated";
    };
    const status = (cls, text) => {
      stat.className = "wfe-st" + (cls ? " " + cls : "");
      stx.textContent = text;
    };
    const yours = () => (read("your edit \u00b7 not compiled yet", "?", "Press Compile (or Ctrl+Enter) to build it in this tab."), bars(lines(), 0), chips([]), say("$ gh aw compile triage", ""));
    const show = k => {
      st = k;
      gen++;
      ta.value = k === LAST && mine != null ? mine : k === LAST ? TYPO : SAMPLE;
      bad = ta.value === TYPO ? 1 : -1;
      ta.scrollTop = ta.scrollLeft = 0;
      paint();
      if (k === 0) (read("predict", "?", "13 lines of Markdown in. How many lines of YAML out?"), bars(13, 0), chips([]), say("$ gh aw compile triage", ""));
      else if (k === 1) (read("captured \u00b7 gh aw compile at 0164652", "2,428", "lines of YAML \u00b7 170.6 KB \u00b7 6 jobs", "ok"), bars(13, LOCK), chips(JOBS, "on"), say(OK[0].slice(2), OK[1], "ok", "\u2713"));
      else if (ta.value === TYPO) (read("captured \u00b7 one letter changed", "line 2", "One typo, located to the line. No lock file is written.", "bad"), bars(13, LOCK, true), chips([]), say(ERR[0].slice(2), ERR[1], "bad", "\u2717"));
      else yours();
    };
    // the gh-aw WASM compiler is fetched only on intent (focus, typing or Compile), once, then reused
    const load = () =>
      (comp ??= (async () => {
        const base = document.baseURI;
        const mod = await import("../wasm/compiler-loader.js");
        const c = mod.createWorkerCompiler({ workerUrl: new URL("../wasm/compiler-worker.js", base).href });
        try {
          await c.ready;
        } catch (e) {
          c.terminate();
          throw e;
        }
        return c;
      })().catch(e => {
        comp = null;
        throw e;
      }));
    const fallback = e => {
      status("bad", "compiler not available");
      read("live \u00b7 unavailable", "\u2014", "The compiler did not load in this preview. Build it with make build-wasm.", "bad");
      say("compiler not available", String(e?.message || e).slice(0, 220), "bad", "\u2717");
    };
    const warm = () => {
      if (comp) return;
      status("ld", "loading gh-aw (WebAssembly) \u2026 one download, then every compile stays in this tab");
      load().then(
        () => status("ok", "compiler ready \u00b7 Compile or Ctrl+Enter"),
        e => fallback(e)
      );
    };
    const compile = async () => {
      if (busy) return;
      const g = gen;
      busy = run.disabled = true;
      if (!comp) warm();
      say("compiling in this tab\u2026", "");
      try {
        const c = await load();
        const t = performance.now();
        const r = await c.compile(ta.value);
        const ms = Math.round(performance.now() - t);
        if (g !== gen) return;
        const warns = (r.warnings || []).map(w => (w && w.message) || String(w));
        if (r.error) {
          const msg = String(r.error);
          const at = msg.match(/:(\d+):(\d+): error/);
          const ln = at ? +at[1] - 1 : -1;
          bad = ln >= 0 && ln < lines() ? ln : -1;
          paint();
          read("live \u00b7 error in " + ms + " ms", at ? "line " + at[1] : "error", "the same compiler, in this tab", "bad");
          bars(lines(), LOCK, true);
          chips([]);
          const [head, ...rest] = msg.split("\n").filter(s => s.trim() && !/^\s*\d+ \||^\s*\^/.test(s));
          say(head.replace(/^.*?:\d+:\d+: /, ""), rest.slice(0, 3).join("\n"), "bad", "\u2717");
          sfx.bug();
        } else {
          bad = -1;
          paint();
          const y = r.yaml || "";
          const after = y.slice(y.search(/^jobs:\s*$/m));
          const names = [...after.matchAll(/^ {2}([\w-]+):\s*$/gm)].map(m => m[1]);
          const kb = (new TextEncoder().encode(y).length / 1024).toFixed(1);
          const n = y.split("\n").length;
          read("live \u00b7 compiled in " + ms + " ms", fmt(n), `lines of YAML \u00b7 ${kb} KB \u00b7 ${names.length} jobs \u00b7 browser build skips network checks`, "ok");
          bars(lines(), n);
          chips(names, "on");
          say(`compiled in this tab \u00b7 ${warns.length} warning${warns.length === 1 ? "" : "s"}`, warns[0] ? warns[0].slice(0, 200) : "", "ok", "\u2713");
          sfx.compile();
        }
      } catch (e) {
        if (g === gen) fallback(e);
      } finally {
        busy = run.disabled = false;
      }
    };
    // keys typed in the editor never reach the deck; Escape hands them back
    for (const t of ["keydown", "keyup", "keypress"])
      ta.addEventListener(t, e => {
        e.stopPropagation();
        if (t !== "keydown") return;
        if (e.key === "Escape") (e.preventDefault(), ta.blur());
        else if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) (e.preventDefault(), compile());
        else if (e.key === "Tab" && !e.shiftKey) (e.preventDefault(), ta.setRangeText("  ", ta.selectionStart, ta.selectionEnd, "end"), ta.dispatchEvent(new Event("input")));
      });
    const btns = [...presets.map(p => p[0]), run];
    for (const b of btns)
      for (const t of ["keydown", "keyup"])
        b.addEventListener(t, e => {
          if (e.key === "Enter" || e.key === " ") e.stopPropagation();
          else if (e.key === "Escape") b.blur();
        });
    ta.addEventListener("focus", warm);
    ta.addEventListener("input", () => {
      mine = ta.value;
      bad = -1;
      gen++;
      paint();
      yours();
      warm();
    });
    ta.addEventListener("scroll", sync);
    run.addEventListener("click", compile);
    // presets restore a captured frame without loading anything
    for (const [b, , k] of presets)
      b.addEventListener("click", () => {
        mine = null;
        show(k);
        sfx.step();
      });
    const panel = h("div", { class: "wfe-ed" }, h("div", { class: "wfe-bar" }, h("b", {}, "triage.md"), ".github/workflows/", h("span", { class: "sp" }), ...presets.map(p => p[0]), run), h("div", { class: "wfe-code" }, gut, hl, ta), stat);
    for (const t of ["pointerdown", "click", "touchstart", "touchend", "wheel"]) panel.addEventListener(t, e => e.stopPropagation(), t.startsWith("touch") || t === "wheel" ? { passive: true } : undefined);
    const row = (name, n, note, trk) => h("div", { class: "wfe-row" }, h("div", { class: "wfe-rl" }, h("span", {}, name + " \u00b7 ", n), note), trk);
    return {
      id: "workflow-editor",
      group: "data",
      notes:
        "What: A live editor holding a synthetic 13-line triage workflow. Steps one and two replay output captured from gh aw compile (dev build at 0164652): a 2,428-line, 170.6 KB lock file with six jobs, drawn to scale; copliot on line 2 fails with a located did-you-mean. Compile runs that same gh-aw compiler as WebAssembly in a Web Worker, downloaded only when you edit or press Compile.\nWhy: The hardening in every factory lock file is generated, not hand-written. The browser build skips network checks such as action pin resolution, so live numbers can differ slightly.\nWhen: Try frontmatter here; run gh aw compile locally before committing.",
      enter(dir) {
        show(dir < 0 ? LAST : 0);
      },
      leave() {
        if (panel.contains(document.activeElement)) document.activeElement.blur();
      },
      steps: () => [st, LAST],
      onNext() {
        if (st >= LAST) return false;
        show(st + 1);
        if (st === 1) sfx.compile();
        else sfx.bug();
        return true;
      },
      onPrev() {
        if (st <= 0) return false;
        show(st - 1);
        sfx.step();
        return true;
      },
      still() {
        show(LAST);
      },
      el: h(
        "section",
        { class: "slide", "--lg": "#bc8cff" },
        h(
          "div",
          { class: "slide-head" },
          h("div", { class: "kicker" }, "your tab runs the factory's compiler \u00b7 gh aw compile as WebAssembly, loaded when you edit"),
          h("h2", { class: "wfe-h" }, letters("13 lines you write. "), letters("2,428 you don't.", "l-grad"))
        ),
        panel,
        h("div", { class: "wfe-out" }, lab, big, sub, h("div", { class: "wfe-bars" }, row("triage.md", srcN, h("span", {}, "you write"), h("div", { class: "wfe-trk" }, srcF)), row("triage.lock.yml", lockN, lockR, lockT)), jobs, term),
        h("div", { class: "dhm-cap wfe-cap" }, "ILLUSTRATIVE \u00b7 synthetic triage.md \u00b7 steps captured from gh aw compile at 0164652 \u00b7 Compile runs live, loaded on demand")
      ),
    };
  },
});
