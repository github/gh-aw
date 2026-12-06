const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const { createHash } = require("node:crypto");
const fs = require("node:fs/promises");
const os = require("node:os");
const path = require("node:path");
const { setTimeout: delay } = require("node:timers/promises");
const { pathToFileURL } = require("node:url");
const { gunzipSync } = require("node:zlib");
const { collectLspEvidence, startLspEvidenceSession } = require("./lsp_client.cjs");
const { sandboxCommand } = require("./lsp_structural_analysis.cjs");
const { diffStructuralSnapshots } = require("./lsp_structural_diff.cjs");
const typescriptPin = require("../typescript-lsp/package.json").dependencies["typescript-language-server"];

const realServers = [
  {
    languageId: "go",
    variable: "GH_AW_TEST_GOPLS",
    version: /\bgopls\s+v0\.24\.0(?![.\w+-])/,
    args: [],
    versionArg: "version",
    file: "sample.go",
    before: "package sample\n\nfunc keep(value int) int {\n\treturn value + 1\n}\n",
    addition: "\nfunc privateFixtureSymbol(value int) int {\n\treturn keep(value) * 2\n}\n",
  },
  {
    languageId: "typescript",
    variable: "GH_AW_TEST_TYPESCRIPT_LSP",
    version: typescriptPin,
    args: ["--stdio"],
    versionArg: "--version",
    file: "sample.ts",
    before: "export function keep(value: number): number {\n  return value + 1;\n}\n",
    addition: "\nexport function privateFixtureSymbol(value: number): number {\n  return keep(value) * 2;\n}\n",
  },
  {
    languageId: "javascript",
    variable: "GH_AW_TEST_TYPESCRIPT_LSP",
    version: typescriptPin,
    args: ["--stdio"],
    versionArg: "--version",
    file: "sample.js",
    before: "export function keep(value) {\n  return value + 1;\n}\n",
    addition: "\nexport function privateFixtureSymbol(value) {\n  return keep(value) * 2;\n}\n",
  },
  {
    languageId: "yaml",
    variable: "GH_AW_TEST_YAML_LSP",
    version: "1.15.0",
    packageVersion: true,
    args: ["--stdio"],
    file: "sample.yaml",
    before: "keep:\n  value: 1\n",
    addition: "privateFixtureSymbol:\n  value: 2\n",
  },
  {
    // The compiled native install uses the runner's rustup toolchain.
    languageId: "rust",
    variable: "GH_AW_TEST_RUST_ANALYZER",
    version: /^rust-analyzer \d+\.\d+\.\d+ \(/,
    args: [],
    versionArg: "--version",
    file: "sample.rs",
    before: "pub fn keep(value: i32) -> i32 {\n    value + 1\n}\n",
    addition: "\npub fn privateFixtureSymbol(value: i32) -> i32 {\n    keep(value) * 2\n}\n",
  },
  ...[".py", ".pyi"].map(extension => ({
    languageId: "python",
    variable: "GH_AW_TEST_PYRIGHT_LSP",
    version: "pyright 1.1.399",
    versionCommand: "pyright",
    args: ["--stdio"],
    versionArg: "--version",
    file: `sample${extension}`,
    before: extension === ".py" ? "def keep(value: int) -> int:\n    return value + 1\n" : "def keep(value: int) -> int: ...\n",
    addition: extension === ".py" ? "\ndef privateFixtureSymbol(value: int) -> int:\n    return keep(value) * 2\n" : "\ndef privateFixtureSymbol(value: int) -> int: ...\n",
  })),
];

// CI sets GH_AW_LSP_INTEGRATION_REQUIRED to a comma-separated language list so missing provisioning fails instead of skipping.
const requiredLanguages = new Set(
  (process.env.GH_AW_LSP_INTEGRATION_REQUIRED ?? "")
    .split(",")
    .map(value => value.trim())
    .filter(Boolean)
);
const unprovisioned = (language, value) => !value && !requiredLanguages.has(language);

// Vitest discovers this file normally; provisioned servers can also be tested without npm dependencies.
function integrationTest(name, run, timeout, skip = false) {
  if (typeof globalThis.it === "function") {
    (skip ? globalThis.it.skip : globalThis.it)(name, run, timeout);
  } else {
    require("node:test").it(name, { skip, timeout }, run);
  }
}

async function withWorkspace(run, languageId) {
  const root = await fs.mkdtemp(path.join(await fs.realpath(os.tmpdir()), "gh-aw-lsp-integration-"));
  try {
    const cwd = path.join(root, "workspace");
    const home = path.join(root, "home");
    await Promise.all([fs.mkdir(cwd), fs.mkdir(home)]);
    const env = {
      PATH: process.env.PATH,
      HOME: home,
      XDG_CONFIG_HOME: home,
      APPDATA: home,
      TMPDIR: root,
      NODE_DISABLE_COMPILE_CACHE: "1",
      GOENV: "off",
      GOPATH: path.join(home, "go"),
      GOCACHE: path.join(home, "go-build"),
      GOPROXY: "off",
      GOSUMDB: "off",
      GOTOOLCHAIN: "local",
      GOWORK: "off",
    };
    if (languageId === "go") {
      // Opt out in the isolated config so gopls cannot leave a telemetry sidecar writing during cleanup.
      const config = process.platform === "darwin" ? path.join(home, "Library", "Application Support") : home;
      const telemetry = path.join(config, "go", "telemetry");
      await fs.mkdir(telemetry, { recursive: true });
      await fs.writeFile(path.join(telemetry, "mode"), "off\n");
    }
    return await run({ cwd, env });
  } finally {
    await fs.rm(root, { recursive: true, force: true });
  }
}

async function collectSnapshot(server, command, text) {
  return withWorkspace(async ({ cwd, env }) => {
    const uri = pathToFileURL(path.join(cwd, server.file)).href;
    const python = server.languageId === "python";
    const launch = python
      ? { command: "/usr/bin/env", prefix: ["PATH=/nonexistent", process.execPath, command], env: { HOME: env.HOME, TMPDIR: env.TMPDIR, NODE_DISABLE_COMPILE_CACHE: env.NODE_DISABLE_COMPILE_CACHE } }
      : { command, prefix: [], env };
    const evidence = await collectLspEvidence({
      command: launch.command,
      args: [...launch.prefix, ...server.args],
      cwd,
      env: { ...launch.env, ...server.env },
      uri,
      languageId: server.languageId,
      text,
      timeoutMs: server.timeoutMs ?? (python ? 6000 : 12000),
    });
    assert.deepEqual(await fs.readdir(cwd), [], "analysis should read the document overlay, not need a checkout or write a file");
    return { ...evidence, text };
  }, server.languageId);
}

function assertReplay(changes) {
  const recorded = JSON.stringify(changes);
  const result = diffStructuralSnapshots(changes);
  assert.equal(result.version, 1);
  assert.equal(JSON.stringify(changes), recorded, "diffing should not mutate the recorded snapshots");
  assert.equal(JSON.stringify(diffStructuralSnapshots(JSON.parse(recorded))), JSON.stringify(result), "JSON replay must reproduce the exact report bytes");
  return result;
}

for (const server of realServers) {
  const command = process.env[server.variable];
  integrationTest(
    `${server.languageId === "python" ? server.file : server.languageId}: analyzes isolated didOpen snapshots with the pinned server and replays the resulting diff`,
    async () => {
      assert(path.isAbsolute(command), `${server.variable} must be an absolute executable path`);
      const version = await withWorkspace(async ({ cwd, env }) => {
        if (server.packageVersion) {
          const manifest = path.resolve(path.dirname(await fs.realpath(command)), "../package.json");
          return JSON.parse(await fs.readFile(manifest, "utf8")).version;
        }
        if (server.versionCommand) {
          const args = [path.join(path.dirname(command), server.versionCommand), server.versionArg];
          return execFileSync(process.execPath, args, { cwd, env, encoding: "utf8", timeout: 5000 }).trim();
        }
        const launch = { command, prefix: [], env };
        return execFileSync(launch.command, [...launch.prefix, server.versionArg], { cwd, env: { ...launch.env, ...server.env }, encoding: "utf8", timeout: 5000 }).trim();
      }, server.languageId);
      if (typeof server.version === "string") assert.equal(version, server.version);
      else assert.match(version, server.version);

      const before = await collectSnapshot(server, command, server.before);
      const after = await collectSnapshot(server, command, server.before + server.addition);
      assert.equal(before.coverage.symbols, "collected");
      assert.equal(after.coverage.symbols, "collected");
      assert(
        before.symbols.some(symbol => symbol.name === "keep"),
        "base snapshot must have real LSP symbol evidence"
      );
      assert(!before.symbols.some(symbol => symbol.name === "privateFixtureSymbol"));
      assert(
        after.symbols.some(symbol => symbol.name === "privateFixtureSymbol"),
        "head snapshot must see the added function through didOpen"
      );

      const report = assertReplay([{ path: `private-fixture-path/${server.file}`, languageId: server.languageId, before, after }]);
      assert.equal(report.observations.length, 1);
      const [observation] = report.observations;
      assert.equal(observation.change, "modified");
      assert.equal(observation.mode, "structural");
      assert.match(observation.fingerprint, /^s1:[0-9a-f]{64}$/);
      const addition = observation.edits.find(edit => edit.operation === "added" && edit.evidence.includes("symbols"));
      assert(addition, "the new function must produce a symbol-backed addition");
      assert.match(addition.fingerprint, /^s1:[0-9a-f]{64}$/);
      assert.doesNotMatch(JSON.stringify(report), /privateFixtureSymbol|private-fixture-path|return keep/);
    },
    30000,
    unprovisioned(server.languageId, command)
  );
}

const rustArchive = process.env.GH_AW_TEST_RUST_ANALYZER_ARCHIVE;
integrationTest(
  "rust: produces symbol-backed edits in the production offline sandbox",
  async () => {
    assert(path.isAbsolute(rustArchive), "GH_AW_TEST_RUST_ANALYZER_ARCHIVE must be an absolute path");
    const pins = await fs.readFile(path.join(__dirname, "../../../pkg/workflow/lsp_mcp_rust.go"), "utf8");
    const digest = pins.match(/\brustLSPSHA256\s*=\s*"([a-f0-9]{64})"/u)?.[1];
    assert(digest, "could not locate the pinned rust-analyzer digest");
    const archive = await fs.readFile(rustArchive);
    assert.equal(createHash("sha256").update(archive).digest("hex"), digest, "expected the pinned rust-analyzer x86_64 Linux GNU release archive");
    assert.equal(`${process.platform}/${process.arch}`, "linux/x64", "Rust acceptance requires the production runner platform");
    const compiler = await fs.readFile(path.join(__dirname, "../../../pkg/workflow/lsp_mcp.go"), "utf8");
    const image = compiler.match(/\bisolatedLSPImage\s*=\s*"([^"]+@sha256:[a-f0-9]{64})"/u)?.[1];
    assert(image, "could not locate the pinned structural analysis image");

    await withWorkspace(async ({ cwd: runnerTemp }) => {
      const tools = path.join(runnerTemp, "gh-aw/lsp-analysis/bin");
      await fs.mkdir(tools, { recursive: true });
      await fs.mkdir(path.join(runnerTemp, "gh-aw/engine-cli/typescript-lsp"), { recursive: true });
      await fs.writeFile(path.join(tools, "rust-analyzer"), gunzipSync(archive, { maxOutputLength: 128 * 1024 * 1024 }), { mode: 0o755 });

      const command = "/usr/bin/docker";
      const env = { PATH: "/usr/bin:/bin", HOME: "/nonexistent", DOCKER_HOST: "unix:///var/run/docker.sock" };
      const sandbox = (executable, args) => sandboxCommand(runnerTemp, "", image, executable, args);
      execFileSync(command, sandbox("/bin/sh", ["-ec", "! command -v cargo && ! command -v rustc && ! command -v rustup"]), { cwd: "/", env, timeout: 10000 });
      const collectRust = async text => ({
        ...(await collectLspEvidence({
          command,
          args: sandbox("/tools/bin/rust-analyzer", []),
          cwd: "/",
          env,
          uri: "file:///tmp/document.rs",
          languageId: "rust",
          text,
          timeoutMs: 6000,
        })),
        text,
      });
      const base = "pub fn keep(value: i32) -> i32 {\n    value + 1\n}\n";
      const before = await collectRust(base);
      const after = await collectRust(base + "\nfn privateFixtureSymbol(value: i32) -> i32 {\n    keep(value) * 2\n}\n");
      assert.equal(before.coverage.symbols, "collected");
      assert.equal(after.coverage.symbols, "collected");
      assert.deepEqual(
        before.symbols.map(symbol => symbol.name),
        ["keep"]
      );
      assert(
        after.symbols.some(symbol => symbol.name === "privateFixtureSymbol"),
        "didOpen must expose the added Rust function"
      );

      const report = assertReplay([{ path: "private-fixture-path/sample.rs", languageId: "rust", before, after }]);
      const [observation] = report.observations;
      assert.equal(observation.mode, "structural");
      assert(
        observation.edits.some(edit => edit.operation === "added" && edit.evidence.includes("symbols")),
        "the new function must produce a symbol-backed addition"
      );
      assert.doesNotMatch(JSON.stringify(report), /privateFixtureSymbol|private-fixture-path|keep\(value\)/u);
    });
  },
  30000,
  unprovisioned("rust", rustArchive)
);

const javaCommand = process.env.GH_AW_TEST_JAVA_LSP;
integrationTest(
  "java: collects standalone JDT LS symbols and replays the resulting diff",
  async () => {
    assert(path.isAbsolute(javaCommand), "GH_AW_TEST_JAVA_LSP must point to the installed gh-aw-jdtls executable");
    const collectJava = text =>
      withWorkspace(async ({ cwd, env }) => {
        const document = path.join(cwd, "Sample.java");
        // JDT LS needs a readable file URI even though the source is supplied via didOpen.
        await fs.writeFile(document, "", { mode: 0o400 });
        const uri = pathToFileURL(document).href;
        const evidence = await collectLspEvidence({ command: javaCommand, args: [], cwd, env, uri, languageId: "java", text, timeoutMs: 12000 });
        assert.equal(await fs.readFile(document, "utf8"), "");
        assert.deepEqual(await fs.readdir(cwd), ["Sample.java"]);
        return { ...evidence, text, uri };
      });

    const body = "package sample;\n\nclass Sample {\n  int keep() { return 1; }\n";
    const before = await collectJava(`${body}}\n`);
    const after = await collectJava(`${body}  int privateFixtureSymbol() { return keep() * 2; }\n}\n`);
    for (const side of [before, after]) assert.equal(side.coverage.symbols, "collected");
    const methodNames = side => side.symbols.find(symbol => symbol.name === "Sample")?.children?.map(symbol => symbol.name);
    assert.deepEqual(methodNames(before), ["keep()"]);
    assert.deepEqual(methodNames(after), ["keep()", "privateFixtureSymbol()"]);

    const report = assertReplay([{ path: "private-fixture-path/Sample.java", languageId: "java", before, after }]);
    assert.equal(report.coverage.symbols.available, 2);
    assert(report.observations[0].edits.some(edit => edit.operation === "added" && edit.evidence.includes("symbols")));
    assert.doesNotMatch(JSON.stringify(report), /privateFixtureSymbol|private-fixture-path|return keep/);
  },
  30000,
  unprovisioned("java", javaCommand)
);

const marksman = process.env.GH_AW_TEST_MARKSMAN;
integrationTest(
  "markdown: collects headings from isolated Markdown overlays and replays the symbol-backed edit",
  async () => {
    assert(path.isAbsolute(marksman), "GH_AW_TEST_MARKSMAN must be an absolute executable path");
    const env = { DOTNET_SYSTEM_GLOBALIZATION_INVARIANT: "1" };
    const version = await withWorkspace(({ cwd, env: workspaceEnv }) => execFileSync(marksman, ["--version"], { cwd, env: { ...workspaceEnv, ...env }, encoding: "utf8", timeout: 5000 }).trim());
    assert.equal(version, "2026-02-08");
    const base = "# Existing section\n\n[External link](https://example.invalid/article)\n\n```bash\n# not a heading\n```\n";
    const head = base + "\n## Private fixture heading\n\nNew section text.\n";
    for (const extension of [".md", ".markdown"]) {
      const server = { file: `document${extension}`, languageId: "markdown", args: ["server"], env, timeoutMs: 6000 };
      const before = await collectSnapshot(server, marksman, base);
      const after = await collectSnapshot(server, marksman, head);
      assert.equal(before.coverage.symbols, "collected");
      assert.equal(after.coverage.symbols, "collected");
      assert.deepEqual(
        before.symbols.map(symbol => symbol.name),
        ["Existing section"]
      );
      assert.deepEqual(
        after.symbols.map(symbol => symbol.name),
        ["Existing section"]
      );
      assert.deepEqual(
        after.symbols[0].children.map(symbol => symbol.name),
        ["Private fixture heading"]
      );
      assert.equal(after.coverage.selectionRanges, "unsupported");

      const report = assertReplay([{ path: server.file, languageId: server.languageId, before, after }]);
      assert.equal(report.observations.length, 1);
      const [observation] = report.observations;
      assert.equal(observation.change, "modified");
      assert.equal(observation.mode, "structural");
      assert(observation.edits.some(edit => edit.operation === "added" && edit.evidence.includes("symbols")));
      assert.doesNotMatch(JSON.stringify(report), /Private fixture heading|Existing section|example\.invalid|New section text/);
    }
  },
  30000,
  unprovisioned("markdown", marksman)
);

const protocolFixture = path.join(__dirname, "fixtures", "lsp_structural_diff_server.cjs");
const fixtureText = "const localFixture = 1;\n";

integrationTest(
  "typescript: reuses separate before and after sessions for TypeScript and JavaScript",
  async () => {
    const command = process.env.GH_AW_TEST_TYPESCRIPT_LSP;
    assert(command && path.isAbsolute(command));
    await withWorkspace(async ({ cwd, env }) => {
      const args = ["--stdio"];
      const before = startLspEvidenceSession({ command, args, cwd, env });
      const after = startLspEvidenceSession({ command, args, cwd, env });
      try {
        for (const [index, [languageId, extension]] of [
          ["typescript", "ts"],
          ["javascript", "js"],
          ["typescript", "ts"],
        ].entries()) {
          const uri = pathToFileURL(path.join(cwd, `document-${index}.${extension}`)).href;
          for (const [session, side] of [
            [before, "before"],
            [after, "after"],
          ]) {
            const name = `${side}Only${index}`;
            const evidence = await session.collect({ uri, languageId, text: `export function ${name}() { return 1; }\n`, timeoutMs: 6000 });
            assert.equal(evidence.coverage.symbols, "collected");
            assert.deepEqual(
              evidence.symbols.map(symbol => symbol.name),
              [name]
            );
            assert(session.alive());
          }
        }
      } finally {
        await Promise.all([before.close(), after.close()]);
      }
    });
  },
  25000,
  unprovisioned("typescript", process.env.GH_AW_TEST_TYPESCRIPT_LSP)
);

async function collectFixture(mode, timeoutMs, run) {
  return withWorkspace(async ({ cwd, env }) => {
    const uri = pathToFileURL(path.join(cwd, "fixture.ts")).href;
    const result = await collectLspEvidence({ command: process.execPath, args: [protocolFixture, mode], cwd, env, uri, languageId: "typescript", text: fixtureText, timeoutMs });
    await run(result, cwd);
  });
}

async function assertServerStopped(cwd) {
  const pid = Number(await fs.readFile(path.join(cwd, "server.pid"), "utf8"));
  for (let attempts = 0; attempts < 40; attempts++) {
    try {
      process.kill(pid, 0);
    } catch (error) {
      if (error.code === "ESRCH") return;
      throw error;
    }
    await delay(25);
  }
  assert.fail("LSP subprocess remained alive after evidence collection returned");
}

for (const mode of ["oversized", "malformed", "stall"]) {
  integrationTest(
    `${mode} LSP session: stops the subprocess and replays an explicit textual fallback`,
    async () => {
      const start = performance.now();
      await collectFixture(mode, mode === "stall" ? 1500 : 6000, async (evidence, cwd) => {
        assert(performance.now() - start < 4000, `${mode} server must be stopped promptly, not allowed to run until the test timeout`);
        assert.deepEqual(evidence.coverage, { symbols: "error", semanticTokens: "error", selectionRanges: "error", references: "error" });
        const before = { ...evidence, text: fixtureText };
        const after = { ...evidence, text: "const localFixture = 2;\n" };
        const report = assertReplay([{ path: "fixture.ts", languageId: "typescript", before, after }]);
        assert.equal(report.observations.length, 1);
        assert.equal(report.observations[0].mode, "textual");
        assert.deepEqual(report.observations[0].edits[0].evidence, []);
        assert.equal(report.coverage.symbols.missing, 2);
        await assertServerStopped(cwd);
      });
    },
    8000
  );
}

integrationTest(
  "rejects a server-initiated workspace edit but still collects document symbols",
  async () => {
    await collectFixture("request", 3000, async (evidence, cwd) => {
      assert.equal(evidence.coverage.symbols, "collected");
      assert.deepEqual(
        evidence.symbols.map(symbol => symbol.name),
        ["localFixture"]
      );
      assert.deepEqual(await fs.readdir(cwd), ["server.pid"]);
      await assertServerStopped(cwd);
    });
  },
  8000
);
