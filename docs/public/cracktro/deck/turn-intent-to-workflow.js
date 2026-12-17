window.CracktroDeck.slide({
  id: "turn-intent-to-workflow",
  scope: true,
  build: ({ h, letters, resetIndex, sfx, svgElement }) => {
    // Turn Intent to Workflows: prompt → markdown → issue (from the gh-aw hero)
    resetIndex();
    const PROMPT = "Create a daily agent that removes code duplication";
    const MD = [
      ["---", "#656c76"],
      ["on: ", "#ff7b72", "daily", "#a5d6ff"],
      ["safe-outputs:", "#ff7b72"],
      ["  create-pull-request:", "#7ee787"],
      ["---", "#656c76"],
      ["Find duplicated code. Extract a", "#f0f6fc"],
      ["shared helper and keep tests green.", "#f0f6fc"],
    ];
    const MDLEN = MD.reduce((n, l) => n + l[0].length + (l[2] || "").length + 1, 0);
    const msg = h("div", { class: "msg" }),
      reply = h("div", { class: "reply" }, "✓ Added ", h("code", {}, "daily-dedup.md"), " and opened a pull request.");
    const pre = h("pre", {}),
      ypre = h("pre", {});
    // what gh aw compile emits: a hardened, pinned GitHub Actions workflow
    const YML = [
      ["name: Daily Dedup", "#f0f6fc"],
      ["on:", "#ff7b72"],
      ["  schedule:", "#ff7b72"],
      ['    - cron: "13 8 * * *"', "#a5d6ff"],
      ["permissions: read-all", "#7ee787"],
      ["jobs:", "#ff7b72"],
      ["  agent:", "#7ee787"],
      ["   steps:", "#ff7b72"],
      ["    - uses: checkout@08eba0b", "#d1d7e0"],
      ["    - uses: awf@4f2c91e", "#d1d7e0"],
      ["  safe_outputs:", "#7ee787"],
      ["    needs: [agent, threat]", "#d1d7e0"],
      ["    # … 900 more lines", "#656c76"],
    ];
    const go = h("div", { class: "go" }, "⚙ Go compiler · md → yml", h("span", {}, "deterministic: same .md, same .lock.yml"));
    const n1 = h("b", {}, "0"),
      n2 = h("b", {}, "0"),
      n3 = h("b", {}, "0");
    const lis = [h("li", {}, n1, " duplicate blocks found"), h("li", {}, h("b", {}, "+", n2), " / ", h("b", {}, "−", n3), " lines"), h("li", {}, h("b", {}, "✓"), " all tests pass")];
    const cards = [
      h("div", { class: "pf-card pf-prompt" }, h("div", { class: "cap" }, "01 · Prompt"), h("div", { class: "sb" }, "9:41", h("span", {}, "▂▄▆ ▮")), h("div", { class: "you" }, "Copilot"), msg, reply),
      h("div", { class: "pf-card pf-md" }, h("div", { class: "cap" }, "02 · Markdown"), h("div", { class: "file" }, "📄 .github/workflows/daily-dedup.md"), pre),
      h("div", { class: "pf-card pf-yml" }, h("div", { class: "cap" }, "03 · Lock file"), h("div", { class: "file" }, "⚙ daily-dedup.lock.yml"), ypre, go),
      h("div", { class: "pf-card pf-issue" }, h("div", { class: "cap" }, "04 · Pull request"), h("h4", {}, "Extract shared parser helper ", h("small", {}, "#241"), h("span", { class: "open" }, "⇄ Open")), h("ul", {}, lis)),
    ];
    const links = [
      h("div", { class: "pf-link", style: { left: "530px", width: "40px", "--a": "#ab7df8", "--b": "#4493f8" } }),
      h("div", { class: "pf-link", style: { left: "1050px", width: "40px", "--a": "#4493f8", "--b": "#9198a1" } }),
      h("div", { class: "pf-link", style: { left: "1390px", width: "40px", "--a": "#9198a1", "--b": "#3fb950" } }),
    ];
    const tags = [
      h("div", { class: "pf-tag", style: { left: "390px" } }, h("em", {}, "Copilot writes it"), "plain markdown + frontmatter"),
      h("div", { class: "pf-tag", style: { left: "910px" } }, h("em", {}, "gh aw compile"), "deterministic Go · md → yml"),
      h("div", { class: "pf-tag", style: { left: "1250px" } }, h("em", {}, "Next morning, 08:00"), "runs in GitHub Actions"),
    ];
    const caret = () => h("span", { class: "pf-caret" });
    const RC = 2 * Math.PI * 40,
      ttaT = h("b", {}, "0:00"),
      ttaRing = svgElement("circle", { class: "fg", cx: 48, cy: 48, r: 40, "stroke-dasharray": RC, "stroke-dashoffset": RC }),
      ttaSvg = svgElement("svg", { viewBox: "0 0 96 96" }, svgElement("circle", { class: "bg", cx: 48, cy: 48, r: 40 }), ttaRing);
    const tta = h("div", { class: "pf-tta" }, ttaSvg, h("div", {}, h("i", {}, "Time to agent"), ttaT));
    let t0 = null,
      now = 0,
      start = 0,
      snd = { p: 0, m: -2, go: false, card: [] };
    // → / space fast-forwards to the next stage: prompt sent, markdown written, lock file compiled, pull request done
    const MD_END = 4.2 + MDLEN / 45,
      YML_END = MD_END + 0.8 + YML.length / 22,
      STAGES = [3.2, MD_END + 0.5, YML_END + 0.5, YML_END + 2.6];
    const elapsed = () => (t0 === null ? start : (now - t0) / 1000);
    const seek = seconds => {
      if (t0 === null) start = seconds;
      else t0 = now - seconds * 1000;
    };
    const renderMd = k => {
      pre.replaceChildren();
      for (const [a, ca, b, cb] of MD) {
        if (k <= 0) break;
        const sa = a.slice(0, k);
        k -= sa.length;
        pre.append(h("span", { style: { color: ca } }, sa));
        if (b && k > 0) {
          const sb = b.slice(0, k);
          k -= sb.length;
          pre.append(h("span", { style: { color: cb } }, sb));
        }
        if (k > 0) {
          pre.append("\n");
          k--;
        }
      }
      pre.append(caret());
    };
    return {
      group: "platform",
      evidence: {
        kind: "yaml",
        title: "A real compiled lock file header",
        file: ".github/workflows/go-fan.lock.yml",
        first: 20,
        lines: ["# To update this file, edit the corresponding .md file and run:", "#   gh aw compile", "# Not all edits will cause changes to this file."],
        mark: [20, 21],
        note: "Every lock file gh aw compile writes says where it came from: edit the Markdown workflow, then recompile; the YAML itself is generated.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/go-fan.lock.yml?plain=1#L20-L22",
      },
      id: "turn-intent-to-workflow",
      key: "intent",
      notes:
        "What: A plain-language request to a coding agent becomes a Markdown workflow. gh aw compile, a deterministic Go compiler with no AI involved, turns it into a hardened .lock.yml with pinned actions, a firewall and safe-output jobs; a later run opens a pull request removing duplicated code. This mirrors the gh-aw home page.\nWhy: Same Markdown in, same YAML out, so the result is reviewable and diffable like any other code.\nWhen: Start here when you can describe a recurring job clearly; the animation's one-minute path is illustrative, not a setup guarantee.",
      enter(dir) {
        t0 = null;
        start = dir < 0 ? STAGES.at(-1) : 0;
        snd = { p: 0, m: -2, go: false, card: [] };
        [...cards, ...links, ...tags, reply, go, ...lis].forEach(e => e.classList.remove("on"));
        msg.replaceChildren(caret());
        pre.replaceChildren();
        ypre.replaceChildren();
      },
      steps() {
        return [STAGES.filter(s => s <= elapsed() + 0.05).length, STAGES.length];
      },
      onNext() {
        const next = STAGES.find(s => s > elapsed() + 0.05);
        if (next === undefined) return false;
        seek(next);
        return true;
      },
      onPrev() {
        const step = STAGES.filter(s => s <= elapsed() + 0.05).length;
        if (!step) return false;
        seek(STAGES[step - 2] ?? 0);
        pre.replaceChildren();
        return true;
      },
      tick(t) {
        if (t0 === null) t0 = t - start * 1000;
        now = t;
        const e = (t - t0) / 1000,
          on = (el, at) => el.classList.toggle("on", e >= at);
        on(cards[0], 0.3);
        const pk = Math.max(0, Math.min(PROMPT.length, Math.floor((e - 0.8) * 30)));
        if (pk > snd.p) {
          if (PROMPT[pk - 1] !== " ") sfx.key();
          snd.p = pk;
        }
        msg.replaceChildren(PROMPT.slice(0, pk), caret());
        on(reply, 3.2);
        on(links[0], 3.6);
        on(tags[0], 3.8);
        on(cards[1], 3.8);
        if (e >= 4.2) {
          const mk = Math.floor((e - 4.2) * 45);
          renderMd(mk);
          if (mk < MDLEN && mk >= snd.m + 2) {
            snd.m = mk;
            sfx.key(0.6);
          }
        }
        const mdEnd = MD_END;
        on(links[1], mdEnd + 0.3);
        on(tags[1], mdEnd + 0.5);
        on(cards[2], mdEnd + 0.5);
        const yk = Math.max(0, Math.min(YML.length, Math.floor((e - mdEnd - 0.8) * 22))); // compiles in a blink
        if (ypre.childElementCount !== yk) ypre.replaceChildren(...YML.slice(0, yk).flatMap(([l, c]) => [h("span", { style: { color: c } }, l), "\n"]));
        const ymlEnd = YML_END;
        on(go, ymlEnd + 0.1);
        if (go.classList.contains("on") && !snd.go) {
          snd.go = true;
          sfx.compile();
        }
        cards.forEach((c, i) => {
          const v = c.classList.contains("on");
          if (v && !snd.card[i]) sfx.pop(i * 2);
          snd.card[i] = v;
        });
        on(links[2], ymlEnd + 0.5);
        on(tags[2], ymlEnd + 0.7);
        on(cards[3], ymlEnd + 0.8);
        lis.forEach((li, i) => on(li, ymlEnd + 1.3 + i * 0.35));
        const c = Math.min(1, Math.max(0, (e - ymlEnd - 1.3) / 1.2)),
          ez = 1 - (1 - c) ** 3;
        const tu = Math.min(1, Math.max(0, (e - 0.3) / (ymlEnd + 0.5))),
          sec = Math.round(60 * tu);
        ttaT.textContent = `${Math.floor(sec / 60)}:${String(sec % 60).padStart(2, "0")}`;
        ttaRing.setAttribute("stroke-dashoffset", RC * (1 - tu));
        tta.classList.toggle("done", tu >= 1);
        n1.textContent = Math.round(4 * ez);
        n2.textContent = Math.round(38 * ez);
        n3.textContent = Math.round(212 * ez);
      },
      el: h(
        "section",
        { class: "slide pfx" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "How it works"), h("h2", { class: "pf-h" }, letters("Turn Intent to "), letters("Workflows", "l-grad"))),
        tta,
        links,
        tags,
        cards
      ),
    };
  },
});
