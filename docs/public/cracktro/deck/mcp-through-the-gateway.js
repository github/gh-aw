window.CracktroDeck.slide({
  id: "mcp-through-the-gateway",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // MCP through the gateway: front matter declares MCP servers; the sandboxed agent reaches them only through the MCP gateway, which exposes only allowed tools,
    // drops items below min-integrity, injects each server's secret on the host and logs every call for gh aw audit; writes go to the safeoutputs server as proposals
    resetIndex();
    const K = "#79c0ff",
      G = "#a5d6ff",
      D = "#656c76";
    const LINES = [
      [["---", D]],
      [["tools:", K]],
      [["  github:", K]],
      [
        ["    toolsets: ", K],
        ["[issues]", G],
      ],
      [
        ["    min-integrity: ", K],
        ["approved", G],
      ],
      [["mcp-servers:", K]],
      [["  notion:", K]],
      [
        ["    container: ", K],
        ["mcp/notion", G],
      ],
      [["    env:", K]],
      [
        ["      NOTION_TOKEN: ", K],
        ["${{ secrets.NOTION_TOKEN }}", G],
      ],
      [
        ["    allowed: ", K],
        ["[search_pages]", G],
      ],
      [["safe-outputs:", K]],
      [["  add-comment:", K]],
      [["---", D]],
    ];
    const rows = LINES.map((parts, i) =>
      h(
        "div",
        { class: "mgw-row" },
        h("span", { class: "no" }, String(i + 1)),
        h(
          "span",
          {},
          parts.map(p => h("span", { style: { color: p[1] } }, p[0]))
        )
      )
    );
    const LAYERS = [
      ["allowed tools", "only listed tools exist"],
      ["integrity filter", "drops low-integrity data"],
      ["secrets on host", "adds each server's key"],
      ["every call logged", "read by gh aw audit"],
    ];
    const layers = LAYERS.map(([b, s]) => h("div", { class: "mgw-ly" }, h("b", {}, b), h("span", {}, s)));
    const SERVERS = [
      ["READ-ONLY", "github", "issues toolset"],
      ["CONTAINER", "notion", "1 allowed tool"],
      ["BUILT-IN", "safeoutputs", "writes → proposals"],
    ];
    const SY = [385, 590, 795];
    const cards = SERVERS.map(([k, n, s], i) => h("div", { class: "mgw-srv", "--i": i, style: { top: `${SY[i] - 75}px` } }, h("i", {}, k), h("b", {}, n), h("span", {}, s)));
    const pkLabel = h("span");
    const pkKey = h("em", {}, "+ key");
    const pk = h("div", { class: "mgw-pk" }, pkLabel);
    const slot = h("div", { class: "mgw-slot" }, "EVERY CALL STOPS HERE");
    const logLines = h("div");
    // Each call: target server, request, response (and the response after the integrity filter), the front-matter rows it relies on and its log line.
    const CALLS = [
      { srv: 0, req: "list_issues", res: "12 issues", res2: "10 issues", rows: [2, 3, 4], log: "github · list_issues → 10 issues (2 below approved dropped)" },
      { srv: 1, req: "search_pages", res: "3 pages", key: true, rows: [6, 7, 8, 9, 10], log: "notion · search_pages → 3 pages (key added by the gateway)" },
      { srv: 1, req: "delete_page", block: true, rows: [10], log: "notion · delete_page → rejected: not in allowed" },
      { srv: 2, req: "add_comment", res: "proposal", rows: [11, 12], log: "safeoutputs · add_comment → proposal for the safe-outputs job" },
    ];
    const AX = 1000,
      AY = 590,
      GX = 1285,
      GY = 814,
      SX = 1510;
    const DUR = c => (c.block ? 2400 : 4100);
    const ease = u => u * u * (3 - 2 * u);
    const lerp = (a, b, u) => a + (b - a) * ease(Math.max(0, Math.min(1, u)));
    const stateOf = (c, e) => {
      const sy = SY[c.srv];
      const st = { x: AX, y: AY, op: 1, cls: "", label: c.req, key: false, ly: [], card: -1 };
      st.y = GY;
      if (e < 600) [st.x, st.y, st.op] = [lerp(AX, GX, e / 600), lerp(AY, GY, e / 600), Math.min(1, e / 200)];
      else if (c.block) {
        st.x = GX;
        st.ly = [0];
        if (e >= 1000) {
          st.cls = "no";
          st.y = GY + lerp(0, 50, (e - 1000) / 700);
          st.op = Math.max(0, 1 - (e - 1000) / 700);
          st.ly = [0, 3];
        }
      } else if (e < 1100) [st.x, st.ly, st.key] = [GX, c.key && e > 850 ? [0, 2] : [0], c.key && e > 850];
      else if (e < 1600) [st.x, st.y, st.key] = [lerp(GX, SX, (e - 1100) / 500), lerp(GY, sy, (e - 1100) / 500), !!c.key];
      else if (e < 2100) {
        [st.x, st.y, st.card] = [SX, sy, c.srv];
        if (e >= 1850) [st.cls, st.label] = ["res", c.res];
        else st.key = !!c.key;
      } else {
        [st.cls, st.label] = ["res", c.res];
        if (e < 2600) [st.x, st.y] = [lerp(SX, GX, (e - 2100) / 500), lerp(sy, GY, (e - 2100) / 500)];
        else if (e < 3000) {
          st.x = GX;
          if (c.res2) [st.ly, st.label] = [[1], e >= 2800 ? c.res2 : c.res];
        } else {
          st.label = c.res2 || c.res;
          [st.x, st.y] = [lerp(GX, AX, (e - 3000) / 600), lerp(GY, AY, (e - 3000) / 600)];
          if (e >= 3600) [st.ly, st.op] = [[3], Math.max(0, 1 - (e - 3600) / 300)];
        }
      }
      return st;
    };
    let t0 = 0,
      ci = 0,
      cs = 0,
      fired = {},
      prev = {};
    const log = c => {
      if (logLines.children.length >= 2) logLines.firstChild.remove();
      logLines.append(h("div", { class: `mgw-ln ${c.block ? "no" : "ok"}` }, h("u", {}, c.block ? "✕" : "✓"), c.log));
    };
    const apply = st => {
      pk.style.transform = `translate(${st.x}px, ${st.y}px) translate(-50%, -50%)`;
      pk.style.opacity = st.op;
      if (prev.cls !== st.cls) pk.className = "mgw-pk" + (st.cls ? " " + st.cls : "");
      if (prev.label !== st.label) pkLabel.textContent = st.label;
      if (prev.key !== st.key) st.key ? pk.append(pkKey) : pkKey.remove();
      const ly = st.ly.join();
      if (prev.ly !== ly) layers.forEach((l, i) => l.classList.toggle("on", st.ly.includes(i)));
      if (prev.card !== st.card) cards.forEach((c, i) => c.classList.toggle("on", i === st.card));
      const busy = st.op > 0.1 && Math.abs(st.x - GX) < 160 && Math.abs(st.y - GY) < 40;
      if (prev.busy !== busy) slot.classList.toggle("busy", busy);
      prev = { cls: st.cls, label: st.label, key: st.key, ly, card: st.card, busy };
    };
    const hot = c => rows.forEach((r, i) => r.classList.toggle("hot", c.rows.includes(i)));
    return {
      group: "engineering",
      evidence: {
        kind: "yaml",
        title: "A real MCP server with an integrity floor",
        file: ".github/workflows/auto-triage-issues.md",
        first: 36,
        lines: ["tools:", "  cli-proxy: true", "  github:", "    mode: local", "    toolsets:", "      - issues", "    min-integrity: approved"],
        mark: [38, 42],
        note: "The GitHub MCP server is declared under tools, and min-integrity: approved drops lower-integrity items before the agent sees them.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/auto-triage-issues.md?plain=1#L36-L42",
      },
      notes:
        "What: An illustrative workflow declares three MCP servers in front matter: the built-in GitHub server with the issues toolset and min-integrity, a containerized Notion server with one allowed tool and its secret, and safe outputs, which reach the agent as the safeoutputs server. The calls, counts and log lines are synthetic.\nWhy: The agent never talks to an MCP server directly. It sees one endpoint, the MCP gateway on the host, which exposes only the allowed tools, drops items below the integrity level, adds each server's secret outside the sandbox and logs every call; writes only become proposals that a separate job applies.\nWhen: Add tools under tools: or mcp-servers:, keep custom servers read-only with an allowed list, check them with gh aw mcp inspect, and read MCP tool usage and failures after a run with gh aw audit.",
      enter() {
        t0 = ci = cs = 0;
        fired = {};
        prev = {};
        logLines.replaceChildren();
        pk.style.opacity = 0;
        hot({ rows: [] });
        layers.forEach(l => l.classList.remove("on"));
        cards.forEach(c => c.classList.remove("on"));
      },
      tick(t) {
        if (!t0) t0 = t + 1400;
        if (t < t0) return;
        let c = CALLS[ci],
          e = t - t0 - cs;
        // after a long pause (hidden tab) skip to the current call instead of replaying every missed one
        if (e > 3 * DUR(c)) {
          cs = t - t0;
          e = 0;
          fired = {};
        }
        if (e >= DUR(c)) {
          if (!fired.log) log(c);
          cs += DUR(c);
          ci = (ci + 1) % CALLS.length;
          fired = {};
          c = CALLS[ci];
          e = t - t0 - cs;
        }
        if (!fired.start) {
          fired.start = 1;
          hot(c);
          sfx.key(0.7);
        }
        if (!c.block && e >= 1600 && !fired.srv) {
          fired.srv = 1;
          sfx.pop(c.srv * 2);
        }
        if (c.block && e >= 1000 && !fired.no) {
          fired.no = 1;
          sfx.step();
        }
        if (e >= (c.block ? 1100 : 3600) && !fired.log) {
          fired.log = 1;
          log(c);
        }
        apply(stateOf(c, e));
      },
      el: h(
        "section",
        { class: "slide mgw" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Model Context Protocol · every tool call through one gateway"), h("h2", {}, letters("MCP through the "), letters("gateway", "l-grad"))),
        h("div", { class: "mgw-ed" }, h("div", { class: "mgw-tab" }, "triage.md", h("span", {}, "SYNTHETIC")), h("div", { class: "mgw-code" }, rows)),
        h("div", { class: "mgw-sb" }, h("b", {}, "SANDBOX"), h("div", { class: "mgw-ag" }, h("div", {}, h("strong", {}, "agent"), h("small", {}, "ONE MCP ENDPOINT"))), h("span", {}, "0 secrets", h("br"), "no direct server access")),
        h("div", { class: "mgw-gw" }, h("b", {}, "MCP GATEWAY"), h("i", {}, "on the host, outside the sandbox"), layers, slot),
        cards,
        pk,
        h("div", { class: "mgw-log" }, h("b", {}, "GATEWAY LOG → GH AW AUDIT · MCP TOOL USAGE"), logLines)
      ),
    };
  },
});
