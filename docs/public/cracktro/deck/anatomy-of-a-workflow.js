window.CracktroDeck.slide({
  id: "anatomy-of-a-workflow",
  scope: true,
  build: ({ OCTI, deckChildren, h, letters, resetIndex, sfx, svgElement }) => {
    // Anatomy of a workflow: one synthetic .md dissected into front matter, schedule, tools, steps, safe outputs and prompt
    resetIndex();
    const YAML = [
      "---",
      "on:",
      "  schedule: daily on weekdays",
      "tools:",
      "  github:",
      "    toolsets: [issues]",
      "  repo-memory:",
      "    branch-name: memory/docs-audit",
      "permissions: read-all",
      "steps:",
      "  - run: npm ci",
      "  - run: npm run lint -- --json > lint.json",
      "safe-outputs:",
      "  create-issue:",
      '    title-prefix: "[audit] "',
      "    max: 1",
      "---",
    ];
    const C = { fm: "#d1d7e0", sch: "#4493f8", tl: "#4493f8", st: "#4493f8", so: "#3fb950", pr: "#ab7df8" };
    const tok = (k, text) => h("span", { class: `an-tok an-tok-${k}`, "--c": C[k], style: { color: C[k] } }, text);
    const yamlLine = l => {
      if (l === "---") return [h("span", { style: { color: "#656c76" } }, l)];
      const [, ind, key, val] = l.match(/^(\s*(?:- )?)([\w-]+:)(.*)$/);
      return [ind, h("span", { style: { color: ind ? "#7ee787" : "#ff7b72" } }, key), h("span", { style: { color: "#a5d6ff" } }, val)];
    };
    const BODY = [
      [h("span", { style: { color: "#79c0ff", fontWeight: 700 } }, "# Docs audit")],
      ["Triage ", tok("st", "lint.json"), ". Skip findings already in"],
      [tok("tl", "memory"), " or ", tok("tl", "open issues"), ", then file"],
      [tok("so", "one issue"), " with a checklist of fixes."],
    ];
    const lines = [...YAML.map(yamlLine), ...BODY].map(kids => h("div", { class: "an-ln" }, kids));
    const LH = 30,
      CODE_TOP = 345;
    const CALLS = [
      ["sch", [2, 3], "Schedule", "on: schedule", "Fuzzy schedule in plain words; the compiler scatters it to a concrete cron."],
      ["tl", [4, 8], "Tools", "tools:", ["Read-only GitHub toolsets, plus ", h("code", {}, "repo-memory"), ": a git branch the agent keeps notes in across runs."]],
      ["st", [10, 12], "Steps", "deterministic", ["Plain shell runs before the agent and leaves ", h("code", {}, "lint.json"), " in the workspace."]],
      ["so", [13, 16], "Safe outputs", "max: 1", "The agent stays read-only. It can only request one issue; a separate job writes it."],
      ["pr", [18, 21], "Prompt", "markdown body", "Everything below the front matter is the agent prompt: plain-English instructions it follows on every run."],
    ];
    const CALL_TOP = [295, 440, 585, 730, 875];
    const bands = CALLS.map(([k, [a, b]]) => h("div", { class: "an-band", "--c": C[k], style: { top: `${18 + (a - 1) * LH}px`, height: `${(b - a + 1) * LH}px` } }));
    const calls = CALLS.map(([k, , title, chip, text], i) =>
      h("div", { class: "an-call", "--c": C[k], style: { top: `${CALL_TOP[i]}px` } }, h("div", { class: "an-num" }, String(i + 1).padStart(2, "0")), h("h3", {}, title, h("code", {}, chip)), h("p", {}, text))
    );
    const brace = (k, [a, b], label) => h("div", { class: "an-brace", "--c": C[k], style: { top: `${CODE_TOP + (a - 1) * LH + 2}px`, height: `${(b - a + 1) * LH - 4}px` } }, h("span", {}, label));
    const braces = [brace("fm", [1, 17], "Front matter"), brace("pr", [18, 21], "Prompt")];
    const botSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    botSvg.setAttribute("viewBox", "0 0 24 24");
    const bot = h("div", { class: "an-bot", "--c": C.pr, style: { top: `${18 + 17 * LH}px` } }, botSvg, "Agent prompt");
    const lockSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    lockSvg.setAttribute("viewBox", "0 0 24 24");
    lockSvg.replaceChildren(...deckChildren(svgElement("path", { d: "M12 1.5 3 5v6.5c0 5.2 3.8 9.6 9 11 5.2-1.4 9-5.8 9-11V5L12 1.5Zm0 6a2.5 2.5 0 0 1 1.25 4.67V15.5h-2.5v-3.33A2.5 2.5 0 0 1 12 7.5Z" })));
    const lock = h("div", { class: "an-bot", "--c": C.fm, style: { top: "18px" } }, lockSvg, "Deterministic security config");
    const cc = h("div", { class: "an-cc" }, h("div", { class: "term" }, h("b", {}, "$ "), "gh aw compile"), h("div", { class: "arr" }), h("div", { class: "lockf" }, "🔒 docs-audit.lock.yml", h("small", {}, "hardened Actions YAML")));
    const wires = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    wires.setAttribute("class", "an-wires");
    wires.setAttribute("viewBox", "0 0 1920 1080");
    wires.replaceChildren(
      ...deckChildren(
        CALLS.map(([k, [a, b]], i) => {
          const ry = CODE_TOP + (a - 1) * LH + ((b - a + 1) * LH) / 2,
            cy = CALL_TOP[i] + 63;
          return [
            svgElement("path", { style: "--c:" + String(C[k]), d: "M 984 " + String(ry) + " H 1050 C 1095 " + String(ry) + " 1095 " + String(cy) + " 1140 " + String(cy) }),
            svgElement("circle", { style: "--c:" + String(C[k]), cx: "984", cy: String(ry), r: "6" }),
          ];
        })
      )
    );
    const paths = [...wires.querySelectorAll("path")],
      dots = [...wires.querySelectorAll("circle")];
    const toks = { tl: [...lines[19].querySelectorAll(".an-tok-tl")], st: [lines[18].querySelector(".an-tok-st")], so: [lines[20].querySelector(".an-tok-so")] };
    // reveal order: front matter brace, then each callout (the prompt callout also brings the body brace)
    const REVEAL = 0.6,
      GAP = 1,
      CYCLE = REVEAL + GAP * 6,
      HOT = 2.4;
    let t0,
      offset = 0,
      seen = -1,
      held = false;
    const lit = (idx, on) => {
      if (idx === 0) {
        [braces[0], lock, cc].forEach(e => e.classList.toggle("on", on));
        [0, 8, 16].forEach(n => lines[n].classList.toggle("on", on));
        return;
      }
      const [, [a, b]] = CALLS[idx - 1];
      for (let n = a - 1; n < b; n++) lines[n].classList.toggle("on", on);
      [bands, calls, paths, dots].forEach(list => list[idx - 1].classList.toggle("on", on));
      if (idx === 5) [braces[1], bot].forEach(e => e.classList.toggle("on", on));
    };
    const reset = () => {
      seen = -1;
      [bot, lock, cc].forEach(e => e.classList.remove("on", "hot"));
      [...lines, ...bands, ...calls, ...paths, ...dots, ...braces, ...Object.values(toks).flat()].forEach(e => e.classList.remove("on", "hot"));
    };
    const paint = (e, quiet = false) => {
      const n = Math.min(5, Math.floor((e - REVEAL) / GAP));
      while (seen < n) {
        seen++;
        lit(seen, true);
        if (!quiet) sfx.pop(seen * 2);
      }
      const hot = e >= CYCLE ? Math.floor((e - CYCLE) / HOT) % 6 : -1;
      braces[0].classList.toggle("hot", hot === 0);
      lock.classList.toggle("hot", hot === 0);
      cc.classList.toggle("hot", hot === 0);
      braces[1].classList.toggle("hot", hot === 5);
      bot.classList.toggle("hot", hot === 5);
      [bands, calls, paths].forEach(list => list.forEach((el, i) => el.classList.toggle("hot", hot === i + 1)));
      ["tl", "st", "so"].forEach((k, i) => toks[k].forEach(el => el.classList.toggle("hot", hot === i + 2)));
    };
    return {
      group: "platform",
      evidence: {
        kind: "yaml",
        title: "A real workflow: front matter, then prompt",
        file: ".github/workflows/dev.md",
        first: 21,
        lines: [
          "timeout-minutes: 5",
          "evals:",
          "  - id: auto_inference_completed",
          "    question: Did the agent call noop exactly once with message AUTO_MODEL_OK without performing any other task?",
          "---",
          "",
          "# Auto Model Smoke Test",
          "",
          "Call the `noop` safe-output tool exactly once with message `AUTO_MODEL_OK`.",
          "Do not inspect the repository, run commands, or perform any other task.",
        ],
        mark: [22, 25, 29],
        note: "Front matter between the --- fences configures the run, here with an eval, and the Markdown body after them is the agent's prompt.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/dev.md?plain=1#L21-L30",
      },
      key: "anatomy",
      notes:
        "What: A synthetic docs-audit workflow dissected. Front matter between the --- fences declares triggers, permissions, tools such as repo-memory (a git branch for notes), pre-agent steps and allowed writes; the Markdown body is the agent's prompt. gh aw compile turns it into a hardened lock file, and daily on weekdays becomes a concrete, scattered cron.\nWhy: Security configuration stays deterministic and independent of the model. The read-only agent can only request one issue, which a separate job validates and writes.\nWhen: Read this before writing your first workflow.",
      enter(dir) {
        t0 = undefined;
        offset = dir < 0 ? CYCLE : 0;
        held = false;
        if (!botSvg.firstChild) botSvg.replaceChildren(...deckChildren(OCTI.copilot.map(d => svgElement("path", { d: String(d) }))));
        reset();
        if (offset) paint(offset, true);
      },
      steps: () => [seen >= 5 ? 1 : 0, 1],
      onNext() {
        if (seen >= 5) return false;
        t0 = undefined;
        offset = CYCLE;
        held = false;
        paint(offset);
        return true;
      },
      onPrev() {
        if (seen < 5) return false;
        held = true;
        reset();
        return true;
      },
      tick(t) {
        if (held) return;
        t0 ??= t;
        paint(offset + (t - t0) / 1000);
      },
      el: h(
        "section",
        { class: "slide an" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Agent as code"), h("h2", { class: "pf-h" }, letters("Anatomy of a "), letters("workflow", "l-grad"))),
        h("div", { class: "an-file" }, h("div", { class: "file" }, "📄 .github/workflows/docs-audit.md"), h("div", { class: "an-code" }, bands, lines, lock, bot)),
        braces,
        wires,
        calls,
        cc
      ),
    };
  },
});
