const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const fs = require("node:fs/promises");
const os = require("node:os");
const path = require("node:path");
const { setTimeout: delay } = require("node:timers/promises");
const { pathToFileURL } = require("node:url");
const { collectLspEvidence } = require("./lsp_client.cjs");
const { diffStructuralSnapshots } = require("./lsp_structural_diff.cjs");
const typescriptPin = require("../typescript-lsp/package.json").dependencies["typescript-language-server"];

const realServers = [
  {
    languageId: "go",
    variable: "GH_AW_TEST_GOPLS",
    version: /\bgopls\s+v0\.18\.1(?![.\w+-])/,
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
];

// Vitest discovers this file normally; provisioned servers can also be tested without npm dependencies.
function integrationTest(name, run, timeout, skip = false) {
  if (typeof globalThis.it === "function") {
    (skip ? globalThis.it.skip : globalThis.it)(name, run, timeout);
  } else {
    require("node:test").it(name, { skip, timeout }, run);
  }
}

async function withWorkspace(run) {
  const root = await fs.mkdtemp(path.join(await fs.realpath(os.tmpdir()), "gh-aw-lsp-integration-"));
  try {
    const cwd = path.join(root, "workspace");
    const home = path.join(root, "home");
    await Promise.all([fs.mkdir(cwd), fs.mkdir(home)]);
    const env = {
      PATH: process.env.PATH,
      HOME: home,
      TMPDIR: root,
      GOENV: "off",
      GOPATH: path.join(home, "go"),
      GOCACHE: path.join(home, "go-build"),
      GOPROXY: "off",
      GOSUMDB: "off",
      GOTOOLCHAIN: "local",
      GOWORK: "off",
    };
    return await run({ cwd, env });
  } finally {
    await fs.rm(root, { recursive: true, force: true });
  }
}

async function collectSnapshot(server, command, text) {
  return withWorkspace(async ({ cwd, env }) => {
    const uri = pathToFileURL(path.join(cwd, server.file)).href;
    const evidence = await collectLspEvidence({ command, args: server.args, cwd, env, uri, languageId: server.languageId, text, timeoutMs: 12000 });
    assert.deepEqual(await fs.readdir(cwd), [], "analysis should read the document overlay, not need a checkout or write a file");
    return { ...evidence, text };
  });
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
    `${server.languageId}: analyzes isolated didOpen snapshots with the pinned server and replays the resulting diff`,
    async () => {
      assert(path.isAbsolute(command), `${server.variable} must be an absolute executable path`);
      const version = await withWorkspace(({ cwd, env }) => execFileSync(command, [server.versionArg], { cwd, env, encoding: "utf8", timeout: 5000 }).trim());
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
    !command
  );
}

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
  !javaCommand
);

const protocolFixture = path.join(__dirname, "fixtures", "lsp_structural_diff_server.cjs");
const fixtureText = "const localFixture = 1;\n";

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
