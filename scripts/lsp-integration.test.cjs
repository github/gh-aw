"use strict";

const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { PassThrough, Writable } = require("node:stream");
const test = require("node:test");

const {
  LANGUAGES,
  assertReport,
  assertStructuralReport,
  checkMcpReplay,
  decodeScalar,
  dockerArgs,
  extractMcpServer,
  forwardLspDiagnostics,
  parseJobEnv,
  parseSteps,
  readCommandFile,
  rpcClient,
  selectForEvent,
  selectLanguages,
  shellCommand,
  stateDir,
  testNamePattern,
} = require("./lsp-integration.cjs");

const ALL = Object.keys(LANGUAGES);
const MCP = ALL.filter(language => LANGUAGES[language].mcp);

test("every supported language exercises MCP, and C# exercises structural but not native LSP", () => {
  assert.deepEqual(ALL, ["go", "typescript", "javascript", "python", "yaml", "markdown", "java", "rust", "csharp"]);
  assert.deepEqual(MCP, ALL);
  assert.deepEqual(LANGUAGES.csharp.prefixes, []);
  assert.equal(LANGUAGES.csharp.structural, true);
});

test("shared LSP runtime, client, compiler, and CI changes select every language", () => {
  for (const file of [
    "actions/setup/js/lsp_client.cjs",
    "actions/setup/js/lsp_structural_diff.cjs",
    "actions/setup/js/lsp_snapshot_capture.cjs",
    "actions/setup/js/fixtures/lsp_sample.json",
    "actions/setup/js/package-lock.json",
    "pkg/workflow/lsp_pins.go",
    "pkg/workflow/compiler_lsp_structural_diffs.go",
    "pkg/constants/version_constants.go",
    "scripts/lsp-integration.cjs",
    ".github/workflows/cgo.yml",
  ]) {
    assert.deepEqual(selectLanguages([file]), ALL, file);
  }
});

test("language-specific changes narrow the selection", () => {
  assert.deepEqual(selectLanguages(["pkg/workflow/lsp_mcp.go"]), MCP);
  assert.deepEqual(selectLanguages(["actions/setup/js/mcp_logger.cjs"]), MCP);
  assert.deepEqual(selectLanguages(["actions/setup/js/lsp_mcp_go.cjs"]), ["go"]);
  assert.deepEqual(selectLanguages(["actions/setup/typescript-lsp/package-lock.json"]), ["typescript", "javascript"]);
  assert.deepEqual(selectLanguages(["actions/setup/js/lsp_mcp_yaml.cjs"]), ["yaml"]);
  assert.deepEqual(selectLanguages(["pkg/workflow/lsp_mcp_backends.go"]), ["yaml", "markdown"]);
  assert.deepEqual(selectLanguages(["pkg/workflow/lsp_markdown.go"]), ["markdown"]);
  assert.deepEqual(selectLanguages(["actions/setup/js/lsp_mcp_python_guard.cjs"]), ["python"]);
  assert.deepEqual(selectLanguages(["pkg/workflow/lsp_mcp_rust.go"]), ["rust"]);
  assert.deepEqual(selectLanguages(["actions/setup/js/lsp_mcp_csharp.cjs"]), ["csharp"]);
  assert.deepEqual(selectLanguages(["pkg/workflow/lsp_mcp_csharp.go"]), ["csharp"]);
  assert.deepEqual(selectLanguages(["actions/setup/sh/install_java_lsp.sh"]), ["java"]);
  assert.deepEqual(selectLanguages(["pkg/workflow/lsp_mcp_rust.go"]), ["rust"]);
  assert.deepEqual(selectLanguages(["actions/setup/sh/release_integrity.sh"]), ["typescript", "javascript", "yaml", "java"]);
});

test("Go tests and unrelated files select no LSP job", () => {
  assert.deepEqual(selectLanguages(["pkg/workflow/lsp_pins_test.go", "pkg/workflow/compiler.go", "docs/src/content/docs/index.md", "actions/setup/js/safe_outputs.cjs", "scripts/ci-front-door.cjs"]), []);
});

test("events without a reliable pull-request diff select every language", () => {
  assert.deepEqual(
    selectForEvent({ GITHUB_EVENT_NAME: "push" }, () => {
      throw new Error("unused");
    }),
    ALL
  );
  assert.deepEqual(
    selectForEvent({ GITHUB_EVENT_NAME: "pull_request" }, () => {
      throw new Error("shallow");
    }),
    ALL
  );
  assert.deepEqual(
    selectForEvent({ GITHUB_EVENT_NAME: "pull_request" }, args => {
      assert.deepEqual(args, ["diff", "--name-only", "HEAD^", "HEAD"]);
      return "README.md\nactions/setup/js/lsp_mcp_go.cjs\n";
    }),
    ["go"]
  );
});

const LOCK = `jobs:
  agent:
    runs-on: ubuntu-latest
    env:
      PATH: /usr/bin:/bin
      EMPTY: ''
    steps:
      - name: Setup Go
        uses: actions/setup-go@0123 # v6
        with:
          go-version: '1.27.4'
      # comment
      - name: Install Go LSP dependencies
        run: | # zizmor: ignore[github-env]
          go install golang.org/x/tools/gopls@v0.24.0

          echo "done"
        env:
          QUOTED: "a: b"
          SCRIPT: |
            line one
            line two
  other:
    steps:
      - name: Other
        run: echo other
`;

test("parseSteps reads the compiler rendering and parseJobEnv reads job env", () => {
  const steps = parseSteps(LOCK, "agent");
  assert.equal(steps.length, 2);
  assert.equal(steps[0].uses, "actions/setup-go@0123");
  assert.deepEqual(steps[0].with, { "go-version": "1.27.4" });
  assert.equal(steps[1].run, 'go install golang.org/x/tools/gopls@v0.24.0\n\necho "done"\n');
  assert.deepEqual(steps[1].env, { QUOTED: "a: b", SCRIPT: "line one\nline two\n" });
  assert.deepEqual(parseJobEnv(LOCK, "agent"), { PATH: "/usr/bin:/bin", EMPTY: "" });
});

test("parseSteps fails closed on renderings it does not understand", () => {
  assert.throws(() => parseSteps(LOCK.replace("        uses:", "        services:"), "agent"), /Unsupported step key/);
  assert.throws(() => parseSteps(LOCK.replace("        with:", "        with: {}"), "agent"), /Unsupported inline mapping/);
  assert.throws(() => parseSteps(LOCK, "missing"), /no missing job/);
  assert.throws(() => decodeScalar("[a]"), /Unsupported YAML scalar/);
  assert.throws(() => decodeScalar('"open'), /Unterminated/);
  assert.equal(decodeScalar("'it''s'"), "it's");
  assert.equal(decodeScalar("plain # trailing"), "plain");
});

test("extractMcpServer restores gateway variables escaped for the heredoc", () => {
  const lock = `cat << GH_AW_MCP_CONFIG
{ "mcpServers": { "lsp": { "container": "img", "mounts": ["\\\${GH_AW_MCP_ENV_RUNNER_TEMP}/x:/x:ro"], "note": "brace } in string" }, "next": {} } }
GH_AW_MCP_CONFIG`;
  assert.deepEqual(extractMcpServer(lock, "lsp"), { container: "img", mounts: ["${GH_AW_MCP_ENV_RUNNER_TEMP}/x:/x:ro"], note: "brace } in string" });
  assert.throws(() => extractMcpServer(lock, "absent"), /no absent MCP server/);
});

test("dockerArgs expands gateway variables and rejects unresolved ones", () => {
  const server = { container: "img@sha256:abc", entrypoint: "node", entrypointArgs: ["${GH_AW_MCP_ENV_RUNNER_TEMP}/server.cjs"], mounts: ["${GH_AW_MCP_ENV_GITHUB_WORKSPACE}:/w:ro"], args: ["--network", "none"] };
  assert.deepEqual(dockerArgs(server, { GH_AW_MCP_ENV_RUNNER_TEMP: "/rt", GH_AW_MCP_ENV_GITHUB_WORKSPACE: "/ws" }), ["run", "--rm", "-i", "--network", "none", "-v", "/ws:/w:ro", "--entrypoint", "node", "img@sha256:abc", "/rt/server.cjs"]);
  assert.throws(() => dockerArgs(server, { GH_AW_MCP_ENV_RUNNER_TEMP: "/rt" }), /Unresolved gateway variable GH_AW_MCP_ENV_GITHUB_WORKSPACE/);
  assert.deepEqual(dockerArgs(server, { GH_AW_MCP_ENV_RUNNER_TEMP: "/rt", GH_AW_MCP_ENV_GITHUB_WORKSPACE: "/ws" }, true).slice(3, 7), ["--env", "DEBUG=lsp:workspace", "--network", "none"]);
});

test("the replay only forwards complete allowlisted stderr records, with a fixed cap", () => {
  const stderr = new PassThrough();
  let logged = "";
  forwardLspDiagnostics(
    stderr,
    new Writable({
      write(chunk, _encoding, callback) {
        logged += chunk;
        callback();
      },
    })
  );
  const event = '[2026-01-01T00:00:00.000Z] [lsp:workspace] {"phase":"workspace_symbol","outcome":"rpc_error"}';
  const sentinel = "secret-token file:///private/source.ts query_Name";
  stderr.write(`${sentinel}\n${event.slice(0, 22)}`);
  stderr.write(event.slice(22) + "\n");
  stderr.write(`${event.slice(0, -1)},"query":"${sentinel}"}\n`);
  stderr.write(`${"x".repeat(4096)}${event}\n`);
  stderr.write(`${event}\0\n`);
  stderr.write(`${event}\r\n`);
  stderr.write(`${event.replace("rpc_error", "unknown")}\n`);
  assert.equal(logged, event + "\n");
  stderr.end((event + "\n").repeat(80) + sentinel);
  assert.equal(logged, (event + "\n").repeat(64));
});

function replayLanguageServer(mode) {
  const sentinel = `secret-token ${process.env.PRIVATE_VALUE}`;
  let pending = Buffer.alloc(0);
  process.stderr.write(`${sentinel}\n`);
  process.stdin.on("data", chunk => {
    pending = Buffer.concat([pending, chunk]);
    for (;;) {
      const headerEnd = pending.indexOf("\r\n\r\n");
      if (headerEnd < 0) break;
      const start = headerEnd + 4;
      const length = Number(pending.toString("ascii", 0, headerEnd).split(":")[1]);
      if (pending.length < start + length) break;
      const { id, method, params } = JSON.parse(pending.subarray(start, start + length));
      pending = pending.subarray(start + length);
      let response;
      if (method === "initialize") response = { result: { capabilities: { workspaceSymbolProvider: true } } };
      if (method === "workspace/symbol") {
        if (mode === "timeout") continue;
        if (mode === "exit") process.exit(7);
        response = { error: { code: -32603, message: sentinel, data: params } };
      }
      if (method === "shutdown") response = { result: null };
      if (method === "exit") process.exit(0);
      if (response) {
        const payload = Buffer.from(JSON.stringify({ jsonrpc: "2.0", id, ...response }));
        process.stdout.write(Buffer.concat([Buffer.from(`Content-Length: ${payload.length}\r\n\r\n`), payload]));
      }
    }
  });
}

async function replayMcpServer({ clientPath, serverPath, workspace, source, lsp }) {
  const { pathToFileURL } = require("node:url");
  const { createSymbolSession, serve } = require(serverPath);
  const { emitLspDiagnostic, openLspProject } = require(clientPath);
  emitLspDiagnostic("workspace_symbol", source.text);
  const range = { start: { line: 0, character: 0 }, end: { line: 0, character: 1 } };
  const session = createSymbolSession([source], async () => ["Greeter", "greet"].map(name => ({ name, kind: 12, range, selectionRange: range })), {
    workspace,
    openProject: async () => ({
      project: await openLspProject({ command: process.execPath, args: ["-e", lsp], rootUri: pathToFileURL(workspace).href, timeoutMs: 500, env: { PRIVATE_VALUE: source.text } }),
      anchors: [source.path],
    }),
    backends: [{ name: "typescript", extensions: { ".js": "javascript", ".ts": "typescript" }, ready: async () => true }],
  });
  try {
    await serve(session);
  } finally {
    await session.close();
  }
}

for (const [language, mode, enabled] of [
  ["javascript", "rpc_error", true],
  ["typescript", "timeout", true],
  ["typescript", "exit", true],
  ["javascript", "rpc_error", false],
]) {
  test(`${language} MCP replay: ${mode} with diagnostics ${enabled ? "on" : "off"}`, async t => {
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-replay-private-"));
    t.after(() => fs.rmSync(workspace, { recursive: true, force: true }));
    const source = { path: `src/a.${language === "javascript" ? "js" : "ts"}`, languageId: language, text: "Private Source Symbol token file:///private/path" };
    fs.mkdirSync(path.join(workspace, "src"));
    fs.writeFileSync(path.join(workspace, source.path), source.text);
    const options = {
      clientPath: require.resolve("../actions/setup/js/lsp_client.cjs"),
      serverPath: require.resolve("../actions/setup/js/lsp_mcp_server.cjs"),
      workspace,
      source,
      lsp: `(${replayLanguageServer.toString()})(${JSON.stringify(mode)})`,
    };
    const child = spawn(process.execPath, ["-e", `(${replayMcpServer.toString()})(${JSON.stringify(options)})`], { env: { DEBUG: enabled ? "lsp:workspace" : "" } });
    const done = once(child, "close");
    let raw = "";
    let logged = "";
    child.stderr.on("data", chunk => {
      raw += chunk;
    });
    forwardLspDiagnostics(
      child.stderr,
      new Writable({
        write(chunk, _encoding, callback) {
          logged += chunk;
          callback();
        },
      })
    );
    try {
      await assert.rejects(checkMcpReplay(rpcClient(child, enabled), language, ["list_symbols", "get_symbol", "find_symbol", "find_references"], enabled), {
        message: enabled ? "MCP find_symbol failed" : "MCP find_symbol failed: Language server could not find workspace symbols",
      });
    } finally {
      child.stdin.end();
      assert.deepEqual(await done, [0, null]);
    }
    assert.equal(raw, logged);
    if (!enabled) return assert.equal(logged, "");
    const events = logged
      .trim()
      .split("\n")
      .map(line => JSON.parse(line.slice(line.indexOf("{"))));
    assert.deepEqual(events.slice(0, 4), [
      { phase: "workspace_start", outcome: "started" },
      { phase: "initialize", outcome: "started" },
      { phase: "workspace_start", outcome: "ready" },
      { phase: "workspace_symbol", outcome: "started" },
    ]);
    if (mode === "exit") {
      assert.ok(events.some(event => event.phase === "server" && event.outcome === "exit_nonzero"));
    } else {
      assert.deepEqual(events.slice(4), [{ phase: "workspace_symbol", outcome: mode }, ...(mode === "timeout" ? [{ phase: "server", outcome: "client_killed" }] : [])]);
    }
  });
}

test("shellCommand mirrors GitHub Actions shell templates", () => {
  assert.deepEqual(shellCommand("bash", "/s.sh"), { command: "bash", args: ["--noprofile", "--norc", "-eo", "pipefail", "/s.sh"] });
  assert.deepEqual(shellCommand("bash -e {0}", "/s.sh"), { command: "bash", args: ["-e", "/s.sh"] });
});

test("LSP steps reuse private state and reject shared directories and links", t => {
  const parent = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-state-"));
  const previous = process.env.GH_AW_LSP_INTEGRATION_STATE;
  t.after(() => {
    if (previous === undefined) delete process.env.GH_AW_LSP_INTEGRATION_STATE;
    else process.env.GH_AW_LSP_INTEGRATION_STATE = previous;
    fs.rmSync(parent, { recursive: true, force: true });
  });
  const base = path.join(parent, "state");
  process.env.GH_AW_LSP_INTEGRATION_STATE = base;
  fs.writeFileSync(path.join(stateDir("fixtures"), "cached"), "ok", { flag: "wx", mode: 0o600 });
  assert.equal(fs.statSync(base).mode & 0o077, 0);
  fs.symlinkSync(parent, path.join(parent, "alias"));
  process.env.GH_AW_LSP_INTEGRATION_STATE = path.join(parent, "alias", "state");
  assert.equal(fs.readFileSync(path.join(stateDir("fixtures"), "cached"), "utf8"), "ok");
  fs.symlinkSync(parent, path.join(base, "work"));
  assert.throws(() => stateDir("work"), /private directory/);
  fs.chmodSync(base, 0o755);
  assert.throws(() => stateDir("fixtures"), /private directory/);
  fs.symlinkSync(parent, `${base}.link`);
  process.env.GH_AW_LSP_INTEGRATION_STATE = `${base}.link/`;
  assert.throws(() => stateDir(), /private directory/);
  fs.chmodSync(parent, 0o777);
  process.env.GH_AW_LSP_INTEGRATION_STATE = path.join(parent, "new");
  assert.throws(() => stateDir(), /Unsafe LSP integration state parent/);
});

test("readCommandFile parses plain and heredoc GITHUB_ENV entries", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-integration-"));
  const file = path.join(dir, "env");
  fs.writeFileSync(file, "A=1\nB<<EOF\nx\ny=z\nEOF\nC=a=b\n");
  assert.deepEqual(readCommandFile(file), [
    ["A", "1"],
    ["B", "x\ny=z"],
    ["C", "a=b"],
  ]);
  assert.deepEqual(readCommandFile(path.join(dir, "missing")), []);
  fs.rmSync(dir, { recursive: true, force: true });
});

test("assertReport requires a passing real-server test per prefix and rejects skips", () => {
  const report = (/** @type {[string, string][]} */ ...results) => ({ testResults: [{ assertionResults: results.map(([title, status]) => ({ title, status })) }] });
  assert.equal(assertReport(report(["go: a", "passed"], ["go mcp: b", "passed"], ["python: c", "skipped"]), ["go: ", "go mcp: "]), 2);
  assert.throws(() => assertReport(report(["go: a", "passed"], ["go mcp: b", "skipped"]), ["go: ", "go mcp: "]), /go mcp: b: skipped/);
  assert.throws(() => assertReport(report(["go: a", "passed"]), ["go: ", "go mcp: "]), /no tests matched "go mcp: "/);
});

test("assertStructuralReport requires a complete symbol-backed added edit", () => {
  const good = {
    status: "complete",
    summary: { structuralFiles: 1 },
    observations: [{ mode: "structural", edits: [{ operation: "added", evidence: ["symbols"] }] }],
    coverage: Object.fromEntries(["symbols", "semanticTokens", "selectionRanges", "references"].map(feature => [feature, { available: 2 }])),
  };
  assert.doesNotThrow(() => assertStructuralReport(good, "typescript"));
  assert.throws(() => assertStructuralReport({ ...good, status: "degraded" }), /status is degraded/);
  assert.throws(() => assertStructuralReport({ ...good, observations: [{ mode: "structural", edits: [{ operation: "added", evidence: ["text"] }] }] }), /no symbol-backed added edit/);
  assert.throws(() => assertStructuralReport({ ...good, summary: { structuralFiles: 0 }, observations: [] }), /no structural files[\s\S]*no structural observation/);
});

test("accepts known unsupported capabilities without allowing missing or partial evidence", () => {
  const partial = {
    status: "partial",
    summary: { structuralFiles: 1 },
    observations: [{ mode: "structural", edits: [{ operation: "added", evidence: ["symbols"] }] }],
    coverage: { symbols: { available: 2 }, semanticTokens: { unsupported: 2 }, selectionRanges: { available: 2 }, references: { unsupported: 2 } },
  };
  assert.doesNotThrow(() => assertStructuralReport(partial, "csharp"));
  assert.doesNotThrow(() => assertStructuralReport(partial, "yaml"));
  assert.throws(() => assertStructuralReport({ ...partial, coverage: { ...partial.coverage, semanticTokens: { unsupported: 1, missing: 1 } } }, "csharp"), /semanticTokens must be unsupported/);
  assert.throws(() => assertStructuralReport({ ...partial, coverage: { ...partial.coverage, symbols: { available: 1, partial: 1 } } }, "yaml"), /symbols must be available/);
  assert.throws(() => assertStructuralReport(partial, "typescript"), /status is partial, expected complete/);
});

test("testNamePattern matches nested describe titles but not other languages", () => {
  const pattern = new RegExp(testNamePattern(LANGUAGES.yaml.prefixes));
  assert.match("pinned yaml-language-server yaml mcp: serves document symbols", pattern);
  assert.match("yaml: analyzes isolated didOpen snapshots", pattern);
  assert.doesNotMatch("YAML LSP MCP backend declares workspace symbol search", pattern);
  const typescript = new RegExp(testNamePattern(LANGUAGES.typescript.prefixes));
  assert.doesNotMatch("javascript: analyzes isolated didOpen snapshots", typescript);
});
